import test from 'node:test'
import assert from 'node:assert/strict'
import * as crypto from 'node:crypto'
import * as fs from 'node:fs'
import * as net from 'node:net'
import * as os from 'node:os'
import * as path from 'node:path'
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const { LocalConfigStore } = require('../dist-electron/main/local_config_store.js')
const { GuardIPCClient } = require('../dist-electron/main/guard_ipc.js')
const { observeCookieSession, computeSessionFingerprint } = require('../dist-electron/main/cookie_audit.js')
const { isVirtualOrInvalidNic, resolveLabMachineIdentity } = require('../dist-electron/main/machine_identity.js')
const {
  attachSecureBrowserGuards,
  evaluateUrlAllowlist,
  isDevToolsShortcut,
  checkAccountConsistency
} = require('../dist-electron/main/secure_browser.js')
const { signReleaseManifest, verifySignedUpdate } = require('../dist-electron/main/updater.js')
const {
  createRegistrationNavState,
  getPageInfo,
  handleRegistrationKey
} = require('../dist-electron/main/registration_nav.js')
const { evaluateProcessAgainstRules } = require('../dist-electron/main/runtime_monitor.js')
const { buildMihomoConfigYaml, evaluateHostAgainstPolicy } = require('../dist-electron/main/mihomo_manager.js')
const { evaluateDomIdentityMatch } = require('../dist-electron/main/dom_identity.js')

test('Offline-First Exam Continuity Invariant: local cache survives server outage and never locks active student', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'xcpc-exam-test-'))
  const store = new LocalConfigStore(tmpDir)

  const sampleBundle = {
    offline_continuity_invariant: true,
    server_time_ms: 1764489600000,
    local_clock_offset_ms: 0,
    ntp_udp_addr: '127.0.0.1:1123',
    contest: {
      id: 'yuying2026',
      name: '正式赛',
      exam_mode: 'offline_ide',
      start_time: '2026-11-30T13:00:00.000+08:00',
      duration_sec: 14400,
      freeze_duration_sec: 3600,
      exam_stage: 'COUNTDOWN_LOCKED',
      banner_url: '',
      statement_pdf_url: '',
      notice_markdown: 'rules',
      verify_fields: ['student_no']
    },
    seat_binding: {
      seat_id: 'seat_302_001',
      seat_code: '302-001',
      room_id: 'room_302',
      room_name: '302',
      team_id: 'T001',
      team_name: '陈旌',
      organization: '育英',
      class_name: '25信安',
      checkin_stage: 'COUNTDOWN_LOCKED',
      oj_username: 'team001'
    },
    device_screen_qr: 'XCPC1:DEV:2026:pc01:AAAA:12345678',
    security_policy: { contest_id: 'yuying2026', room_id: 'room_302', rules: [] }
  }

  store.saveBootstrap(sampleBundle)
  const loaded = store.loadBootstrap()
  assert.ok(loaded)
  assert.equal(loaded.seat_binding.seat_code, '302-001')

  // Active RUNNING student stays RUNNING mid-contest even if central server crashes
  const midContestMs = Date.parse('2026-11-30T13:30:00.000+08:00')
  assert.equal(store.resolveResilientStage('RUNNING', loaded, midContestMs), 'RUNNING')

  // Checked-in student in COUNTDOWN_LOCKED auto-unlocks at start_time even if central server is temporarily unreachable
  const afterStartMs = Date.parse('2026-11-30T13:00:05.000+08:00')
  assert.equal(store.resolveResilientStage('COUNTDOWN_LOCKED', loaded, afterStartMs), 'RUNNING')

  // Offline events remain queued until the server acknowledges them.
  store.appendOfflineEvent({ type: 'WATCH_EVENT', detail: 'cmd.exe' })
  await store.flushOfflineEvents(async (items) => {
    assert.equal(items.length, 1)
    assert.equal(items[0].type, 'WATCH_EVENT')
  })
})

test('Offline events retain their observation and key across failed uploads and send in acknowledged batches', async (t) => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'xcpc-offline-events-'))
  t.after(() => {
    fs.rmSync(path.join(tmpDir, 'offline_events.ndjson'), { force: true })
    fs.rmSync(path.join(tmpDir, 'offline_events.ndjson.tmp'), { force: true })
    fs.rmdirSync(tmpDir)
  })
  const observation = {
    alert_type: 'COOKIE_SESSION_LOGGED_OUT',
    detail: { message: 'logged out' },
    observed_at: '2026-11-30T05:30:00.000Z',
    observed_contest_id: 'contest',
    observed_team_id: 'team',
    observed_seat_id: 'seat'
  }
  const store = new LocalConfigStore(tmpDir)
  store.appendOfflineEvent(observation)
  let attempted
  await assert.rejects(store.flushOfflineEvents(async ([item]) => {
    attempted = item
    throw new Error('connection lost')
  }), /connection lost/)

  const restarted = new LocalConfigStore(tmpDir)
  const batches = []
  await restarted.flushOfflineEvents(async (items) => {
    batches.push(items)
    if (batches.length === 1) {
      // Events can arrive during an in-flight request.
      await Promise.resolve()
      for (let i = 0; i < 501; ++i) restarted.appendOfflineEvent({ type: 'WATCH_EVENT' })
    }
  })
  assert.deepEqual(batches.map((items) => items.length), [1, 500, 1])
  assert.ok(attempted.event_key)
  assert.deepEqual(batches[0][0], { ...observation, event_key: attempted.event_key, cached_at: attempted.cached_at })
  await restarted.flushOfflineEvents(async () => assert.fail('acknowledged events must stay removed'))
})

test('Lab Machine Identity: filters cloned virtual NICs and produces restore-card invariant MAC+IP fingerprint', async () => {
  assert.equal(isVirtualOrInvalidNic('VMware Network Adapter VMnet8', '00:50:56:c0:00:08', false), true)
  assert.equal(isVirtualOrInvalidNic('vEthernet (WSL)', '00:15:5d:12:34:56', false), true)
  assert.equal(isVirtualOrInvalidNic('Ethernet', 'a4:bb:6d:12:34:56', false), false)

  const mockIfaces = {
    'VMware Network Adapter VMnet1': [
      { address: '192.168.184.1', netmask: '255.255.255.0', family: 'IPv4', mac: '00:50:56:c0:00:01', internal: false, cidr: '192.168.184.1/24' }
    ],
    'Ethernet': [
      { address: '10.30.2.15', netmask: '255.255.255.0', family: 'IPv4', mac: 'a4:bb:6d:12:34:56', internal: false, cidr: '10.30.2.15/24' }
    ]
  }

  const id1 = await resolveLabMachineIdentity('http://127.0.0.1:8080', mockIfaces)
  const id2 = await resolveLabMachineIdentity('http://127.0.0.1:8080', mockIfaces)

  assert.equal(id1.primaryMac, 'a4:bb:6d:12:34:56')
  assert.equal(id1.primaryIp, '10.30.2.15')
  assert.equal(id1.subnetCidr, '10.30.2.0/24')
  assert.equal(id1.machineFp, id2.machineFp)
  assert.equal(id1.clientId, id2.clientId)

  // Different physical seat PC must produce distinct identity even with cloned OS image
  const seat2Ifaces = {
    'Ethernet': [
      { address: '10.30.2.16', netmask: '255.255.255.0', family: 'IPv4', mac: 'a4:bb:6d:12:34:57', internal: false, cidr: '10.30.2.16/24' }
    ]
  }
  const seat2 = await resolveLabMachineIdentity('http://127.0.0.1:8080', seat2Ifaces)
  assert.notEqual(seat2.machineFp, id1.machineFp)
  assert.notEqual(seat2.clientId, id1.clientId)
})

test('Secure Browser Policy: enforces path-level allowlist and blocks escapes, spoofing, devtools & wrong account', () => {
  const cfg = {
    serverBase: 'http://10.30.2.1:8080',
    allowedPrefixes: ['https://acm.creative3605.com/contest/2026'],
    allowLocalFile: true
  }

  assert.equal(evaluateUrlAllowlist('http://10.30.2.1:8080/api/v1/time', cfg).allowed, true)
  assert.equal(evaluateUrlAllowlist('https://acm.creative3605.com/contest/2026/problem/A', cfg).allowed, true)
  assert.equal(evaluateUrlAllowlist('file:///C:/app/index.html', cfg).allowed, true)

  // Escape attempts must be blocked
  assert.equal(evaluateUrlAllowlist('https://acm.creative3605.com/contest/2026/../admin', cfg).allowed, false)
  assert.equal(evaluateUrlAllowlist('https://acm.creative3605.com.evil.com/contest/2026', cfg).allowed, false)
  assert.equal(evaluateUrlAllowlist('https://chatgpt.com/', cfg).allowed, false)
  assert.equal(evaluateUrlAllowlist('devtools://devtools/bundled/inspector.html', cfg).allowed, false)
  assert.equal(evaluateUrlAllowlist('javascript:alert(1)', cfg).allowed, false)

  // DevTools shortcuts blocked
  assert.equal(isDevToolsShortcut({ key: 'F12' }), true)
  assert.equal(isDevToolsShortcut({ key: 'I', control: true, shift: true }), true)
  assert.equal(isDevToolsShortcut({ key: 'c', control: true }), false)

  // Account consistency check
  assert.equal(checkAccountConsistency('team001', 'team001').ok, true)
  assert.equal(checkAccountConsistency('team001', 'team999').ok, false)
})

test('Secure Browser: opens allowed new-window requests in the source page', async () => {
  const config = {
    serverBase: 'http://10.30.2.1:8080',
    allowedPrefixes: ['https://oj.edu.cn/contest/2026'],
    openNewWindowsInPlace: true,
    allowLocalFile: false
  }
  const loaded = []
  const blocked = []
  const referrer = { url: 'https://oj.edu.cn/contest/2026', policy: 'strict-origin-when-cross-origin' }
  let currentURL = referrer.url
  let handleOpen
  const contents = {
    id: 1,
    setWindowOpenHandler: (handler) => { handleOpen = handler },
    on: () => {},
    once: () => {},
    session: { webRequest: { onBeforeRequest: () => {} } },
    getURL: () => currentURL,
    isDestroyed: () => false,
    loadURL: async (url, options) => {
      currentURL = url
      loaded.push([url, options])
    }
  }
  attachSecureBrowserGuards(contents, () => config, (url, reason) => blocked.push([url, reason]))

  const problem = `${referrer.url}/problem/A`
  const data = [{ type: 'rawData', bytes: Buffer.from('answer=42') }]
  const postBody = { contentType: 'application/x-www-form-urlencoded', data }
  assert.deepEqual(handleOpen({ url: problem, referrer }), { action: 'deny' })
  assert.deepEqual(handleOpen({ url: `${problem}/submit`, referrer, postBody }), { action: 'deny' })
  assert.deepEqual(handleOpen({ url: 'https://oj.edu.cn/admin', referrer }), { action: 'deny' })
  assert.deepEqual(handleOpen({ url: 'about:blank', referrer }), { action: 'deny' })

  config.openNewWindowsInPlace = false
  assert.deepEqual(handleOpen({ url: problem, referrer }), { action: 'deny' })
  await new Promise((resolve) => setImmediate(resolve))
  assert.deepEqual(loaded, [
    [problem, { httpReferrer: referrer }],
    [`${problem}/submit`, { httpReferrer: referrer, postData: data, extraHeaders: `Content-Type: ${postBody.contentType}` }]
  ])
  assert.deepEqual(blocked, [
    ['https://oj.edu.cn/admin', 'outside_allowlist'],
    ['about:blank', 'new_window_denied'],
    [problem, 'new_window_denied']
  ])
})

test('Guard IPC distinguishes an application failure from a disconnected guard', async () => {
  const backend = 'wfp_advfw+sni_gateway'
  const replies = [
    { ok: true, backend, enforced: true, apply_failed: false },
    { ok: true, backend, enforced: false, apply_failed: true },
    null
  ]
  const server = net.createServer((socket) => {
    socket.once('data', () => {
      const reply = replies.shift()
      socket.end(reply ? `${JSON.stringify(reply)}\n` : undefined)
    })
  })
  await new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', resolve)
  })
  try {
    const guard = new GuardIPCClient(`127.0.0.1:${server.address().port}`)
    await guard.sendCommand('STATUS')
    assert.equal(guard.getStatus().enforced, true)
    await guard.sendCommand('STATUS')
    assert.equal(guard.getStatus().connected, true)
    assert.equal(guard.getStatus().apply_failed, true)
    await guard.sendCommand('STATUS')
    assert.equal(guard.getStatus().connected, false)
    assert.equal(guard.getStatus().enforced, false)
    assert.equal(guard.getStatus().apply_failed, false)
    assert.equal(guard.getStatus().backend, 'unavailable')
  } finally {
    await new Promise((resolve) => server.close(resolve))
  }
})

test('Signed Auto-Updater: verifies HMAC signature, anti-downgrade, and SHA-256 payload integrity', () => {
  const key = 'xcpc-release-signing-key-2026'
  const payload = Buffer.from('xcpc-exam-client-v2.1.0-bundle-bytes')
  const sha = crypto.createHash('sha256').update(payload).digest('hex')

  const validManifest = signReleaseManifest(
    {
      channel: 'stable',
      version: '2.1.0',
      artifact_sha256: sha,
      size_bytes: payload.length,
      download_url: 'http://10.30.2.1:8080/api/v1/p2p/manifests/exam-client',
      issued_at: '2026-11-30T12:00:00Z'
    },
    key
  )

  assert.equal(verifySignedUpdate(validManifest, payload, '2.0.0', key).valid, true)

  // Tampered signature rejected
  const badSig = { ...validManifest, signature_hex: '0'.repeat(64) }
  assert.equal(verifySignedUpdate(badSig, payload, '2.0.0', key).valid, false)

  // Downgrade rejected
  assert.equal(verifySignedUpdate(validManifest, payload, '2.2.0', key).reason, 'downgrade_rejected')

  // Corrupted payload rejected
  const tamperedPayload = Buffer.from('xcpc-exam-client-v2.1.0-bundle-TAMPR')
  assert.equal(verifySignedUpdate(validManifest, tamperedPayload, '2.0.0', key).reason, 'payload_sha256_mismatch')
})

test('Fullscreen Seat Registration Navigation: vertical list Up/Down, Left/Right pagination, Tab switch & Space/Enter confirm', () => {
  const unbound = Array.from({ length: 15 }, (_, i) => ({ seat_id: `s${i + 1}`, seat_code: `A-${i + 1}` }))
  const bound = [{ seat_id: 'b1', seat_code: 'B-1' }]

  let nav = createRegistrationNavState(12)
  assert.equal(nav.activeTab, 'unbound')
  assert.equal(nav.selectedIndex, 0)

  // ArrowDown moves to next seat
  let r = handleRegistrationKey('ArrowDown', nav, unbound, bound)
  nav = r.state
  assert.equal(nav.selectedIndex, 1)

  // ArrowUp wraps back to 0 then to last item (14)
  r = handleRegistrationKey('ArrowUp', nav, unbound, bound)
  nav = r.state
  assert.equal(nav.selectedIndex, 0)
  r = handleRegistrationKey('ArrowUp', nav, unbound, bound)
  nav = r.state
  assert.equal(nav.selectedIndex, 14)
  assert.equal(getPageInfo(unbound, nav).pageIndex, 1)

  // ArrowLeft flips back to page 0
  r = handleRegistrationKey('ArrowLeft', nav, unbound, bound)
  nav = r.state
  assert.equal(r.action, 'page')
  assert.equal(nav.selectedIndex, 0)

  // ArrowRight flips to page 1 (index 12)
  r = handleRegistrationKey('ArrowRight', nav, unbound, bound)
  nav = r.state
  assert.equal(nav.selectedIndex, 12)

  // Space confirms highlighted seat A-13
  r = handleRegistrationKey(' ', nav, unbound, bound)
  assert.equal(r.action, 'confirm')
  assert.equal(r.confirmedItem.seat_code, 'A-13')

  // Tab switches to bound tab and Enter confirms B-1
  r = handleRegistrationKey('Tab', nav, unbound, bound)
  nav = r.state
  assert.equal(nav.activeTab, 'bound')
  assert.equal(nav.selectedIndex, 0)
  r = handleRegistrationKey('Enter', nav, unbound, bound)
  assert.equal(r.action, 'confirm')
  assert.equal(r.confirmedItem.seat_code, 'B-1')
})

test('Secure Browser Domain Allowlist & Self-Learning Passthrough + Runtime Process Monitor Rules', () => {
  const cfg = {
    serverBase: 'http://10.30.2.1:8080',
    allowedPrefixes: ['https://acm.edu.cn/contest/2026'],
    allowedDomains: ['*.cdn-oj.edu.cn', 'docs.cppreference.com'],
    learningPassthrough: false
  }
  assert.equal(evaluateUrlAllowlist('https://static.cdn-oj.edu.cn/app.js', cfg).allowed, true)
  assert.equal(evaluateUrlAllowlist('https://docs.cppreference.com/w/cpp', cfg).allowed, true)
  assert.equal(evaluateUrlAllowlist('https://evil.com/leak', cfg).allowed, false)

  // Self-learning passthrough allows normal HTTP/HTTPS traffic
  assert.equal(evaluateUrlAllowlist('https://evil.com/leak', { ...cfg, learningPassthrough: true }).allowed, true)

  // Runtime monitor evaluates IGNORE / WATCH / BLOCK
  const rules = [
    { category: 'PROCESS', pattern: 'code.exe', match_type: 'exact', action: 'IGNORE' },
    { category: 'PROCESS', pattern: 'wechat', match_type: 'contains', action: 'BLOCK' },
    { category: 'PROCESS', pattern: 'powershell', match_type: 'prefix', action: 'WATCH' }
  ]
  assert.equal(evaluateProcessAgainstRules('code.exe', rules)?.action, 'IGNORE')
  assert.equal(evaluateProcessAgainstRules('WeChatAppEx.exe', rules)?.action, 'BLOCK')
  assert.equal(evaluateProcessAgainstRules('powershell.exe', rules)?.action, 'WATCH')
  assert.equal(evaluateProcessAgainstRules('notepad.exe', rules), null)
})

test('Control Modes (FREE / AUTO / MANUAL): automatic stage inference from schedule & student login', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'xcpc-auto-mode-'))
  const store = new LocalConfigStore(tmpDir)
  const startIso = '2026-12-01T13:00:00.000+08:00'
  const startMs = Date.parse(startIso)

  const makeBundle = (control_mode, exam_stage = 'PRE_LOCKED') => ({
    offline_continuity_invariant: true,
    server_time_ms: startMs,
    local_clock_offset_ms: 0,
    ntp_udp_addr: '127.0.0.1:1123',
    contest: {
      id: 'auto2026',
      name: '全自动测试赛',
      exam_mode: 'offline_ide',
      control_mode,
      start_time: startIso,
      duration_sec: 7200,
      freeze_duration_sec: 1800,
      exam_stage,
      banner_url: '/banner.png',
      statement_pdf_url: '',
      notice_markdown: 'rules',
      verify_fields: ['student_no']
    },
    seat_binding: null,
    device_screen_qr: 'XCPC1:DEV:2026:pc01:AAAA:12345678',
    security_policy: { contest_id: 'auto2026', room_id: 'r1', rules: [] }
  })

  // 1. FREE mode -> always FREE_MODE unless special mode
  assert.equal(store.resolveResilientStage('PRE_LOCKED', makeBundle('FREE'), startMs - 60000), 'FREE_MODE')
  assert.equal(store.resolveResilientStage('PRE_LOCKED', makeBundle('FREE', 'SEAT_REGISTRATION'), startMs - 60000), 'SEAT_REGISTRATION')

  // 2. AUTO mode: before start -> PRE_LOCKED (Banner+Seat); after login -> COUNTDOWN_LOCKED; at start -> RUNNING; at end -> ENDED_LOCKED
  const autoBundle = makeBundle('AUTO')
  assert.equal(store.resolveResilientStage('PRE_LOCKED', autoBundle, startMs - 60000), 'PRE_LOCKED')
  assert.equal(store.resolveResilientStage('COUNTDOWN_LOCKED', autoBundle, startMs - 60000), 'COUNTDOWN_LOCKED')
  assert.equal(store.resolveResilientStage('COUNTDOWN_LOCKED', autoBundle, startMs + 1000), 'RUNNING')
  assert.equal(store.resolveResilientStage('RUNNING', autoBundle, startMs + 7200 * 1000 + 1000), 'ENDED_LOCKED')
})

test('Cookie session audit establishes a baseline, detects both directions of a swap and records logout once', () => {
  let state = null
  const observe = (cookies, scope = 'contest/seat/team') => {
    const current = observeCookieSession(cookies, scope, state)
    state = current.state
    return current.event
  }
  assert.equal(observe([
    { name: 'theme', value: 'light', domain: 'oj.edu.cn' },
    { name: 'XSRF-TOKEN', value: 'csrf', domain: 'oj.edu.cn', httpOnly: true }
  ]), null)

  const loginA = [{ name: 'PHPSESSID', value: 'session-secret-a', domain: 'oj.edu.cn', httpOnly: true }]
  const loginB = [{ name: 'PHPSESSID', value: 'session-secret-b', domain: 'oj.edu.cn', httpOnly: true }]
  const baseline = observe(loginA)
  assert.equal(baseline.alert_type, 'COOKIE_SESSION_ESTABLISHED')
  assert.equal(baseline.detail.session_hash, computeSessionFingerprint(loginA).sessionHash)
  assert.ok(!JSON.stringify(baseline).includes(loginA[0].value))
  assert.equal(observe(loginA), null)

  const swap = observe(loginB)
  assert.equal(swap.alert_type, 'COOKIE_SESSION_SWAPPED')
  assert.equal(swap.detail.previous_hash, baseline.detail.session_hash)
  assert.match(swap.detail.message, /疑似换号/)
  const back = observe(loginA)
  assert.equal(back.alert_type, 'COOKIE_SESSION_SWAPPED')
  assert.equal(back.detail.previous_hash, swap.detail.session_hash)
  assert.equal(observe([]).alert_type, 'COOKIE_SESSION_LOGGED_OUT')
  assert.equal(observe([]), null)
  assert.equal(observe(loginB).alert_type, 'COOKIE_SESSION_SWAPPED')

  assert.equal(observe(loginB, 'contest/new-seat/team').alert_type, 'COOKIE_SESSION_ESTABLISHED')
})

test('Cookie session fingerprint survives a client restart and a token refresh with the same account', (t) => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'xcpc-cookie-session-'))
  t.after(() => {
    fs.rmSync(path.join(tmpDir, 'cookie_session.json'), { force: true })
    fs.rmdirSync(tmpDir)
  })
  const scope = 'server/contest/seat/team'
  const cookie = (name, value) => ({ name, value, domain: 'oj.edu.cn' })
  const login = [cookie('user_id', 'contestant-a'), cookie('access_token', 'secret-a')]
  const renewed = [login[0], cookie('access_token', 'secret-b')]

  const store = new LocalConfigStore(tmpDir)
  const first = observeCookieSession(login, scope, null)
  assert.equal(first.event.alert_type, 'COOKIE_SESSION_ESTABLISHED')
  store.saveCookieSession(first.state)
  assert.ok(!fs.readFileSync(path.join(tmpDir, 'cookie_session.json'), 'utf-8').includes('contestant-a'))

  const restarted = new LocalConfigStore(tmpDir)
  const refresh = observeCookieSession(renewed, scope, restarted.loadCookieSession())
  assert.equal(refresh.event, null)
  assert.notEqual(refresh.state.sessionHash, first.state.sessionHash)
  const signout = observeCookieSession([login[0]], scope, refresh.state)
  assert.equal(signout.event.alert_type, 'COOKIE_SESSION_LOGGED_OUT')
  const relogin = observeCookieSession(renewed, scope, signout.state)
  assert.equal(relogin.event, null)

  const changeAccount = observeCookieSession([cookie('user_id', 'contestant-b'), renewed[1]], scope, relogin.state)
  assert.equal(changeAccount.event.alert_type, 'COOKIE_SESSION_SWAPPED')
  assert.equal(observeCookieSession([renewed[1]], scope, changeAccount.state).event.alert_type, 'COOKIE_SESSION_LOGGED_OUT')
})

test('Mihomo Dual-Backup Policy: generates strict MATCH,REJECT YAML and relaxes cleanly during learning', () => {
  const policy = {
    enforce_mode: 'MANDATORY',
    enforce_backend: 'auto',
    allowed_domains: ['acm.creative3605.com', '*.icpc.global'],
    allowed_urls: ['https://oj.edu.cn/contest/*'],
    allowed_cidrs: ['10.0.0.0/8'],
    policy_version: 3
  }
  const yaml = buildMihomoConfigYaml({
    listenPort: 19532,
    hubHost: '192.168.1.10',
    stage: 'PRE_LOCKED',
    learning: false,
    policy
  })
  assert.match(yaml, /mixed-port: 19532/)
  assert.match(yaml, /DOMAIN,acm\.creative3605\.com,DIRECT/)
  assert.match(yaml, /DOMAIN-SUFFIX,icpc\.global,DIRECT/)
  assert.match(yaml, /DOMAIN,oj\.edu\.cn,DIRECT/)
  assert.match(yaml, /MATCH,REJECT/)

  assert.equal(evaluateHostAgainstPolicy('oj.edu.cn:443', { hubHost: '192.168.1.10', stage: 'RUNNING', learning: false, policy }).allowed, true)
  assert.equal(evaluateHostAgainstPolicy('chatgpt.com:443', { hubHost: '192.168.1.10', stage: 'RUNNING', learning: false, policy }).allowed, false)

  const learnYaml = buildMihomoConfigYaml({
    listenPort: 19532,
    hubHost: '192.168.1.10',
    stage: 'RUNNING',
    learning: true,
    policy
  })
  assert.match(learnYaml, /MATCH,DIRECT/)
})

test('DOM Identity Matching: recognizes bound team/member/OJ account and flags mismatched logins', () => {
  const binding = {
    oj_username: 'team_302_01',
    contestant_name: '张三 / 李四',
    team_name: '星辰大海队',
    student_no: '20250101 / 20250102'
  }
  // Unauthenticated generic labels do not raise false mismatches
  assert.equal(evaluateDomIdentityMatch(binding, { enabled: true }, [{ selector: '.navbar-user', text: '登录' }]).mismatch, false)

  // Matching member name or OJ username succeeds
  assert.equal(evaluateDomIdentityMatch(binding, { enabled: true }, [{ selector: '.navbar-user', text: '欢迎，李四' }]).matched, true)
  assert.equal(evaluateDomIdentityMatch(binding, { enabled: true }, [{ selector: '.user-name', text: 'team_302_01' }]).matched, true)

  // Another student's account triggers mismatch
  const bad = evaluateDomIdentityMatch(binding, { enabled: true }, [{ selector: '.navbar-user', text: 'team_302_99 (王五)' }])
  assert.equal(bad.mismatch, true)
  assert.equal(bad.observedText, 'team_302_99 (王五)')
})
