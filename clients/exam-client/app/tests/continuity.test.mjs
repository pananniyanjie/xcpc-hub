import test from 'node:test'
import assert from 'node:assert/strict'
import * as crypto from 'node:crypto'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { createRequire } from 'node:module'

const require = createRequire(import.meta.url)
const { LocalConfigStore } = require('../dist-electron/main/local_config_store.js')
const { isVirtualOrInvalidNic, resolveLabMachineIdentity } = require('../dist-electron/main/machine_identity.js')
const {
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

test('Offline-First Exam Continuity Invariant: local cache survives server outage and never locks active student', () => {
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

  // Active RUNNING student stays RUNNING even if central server crashes
  assert.equal(store.resolveResilientStage('RUNNING', loaded, Date.now()), 'RUNNING')

  // Checked-in student in COUNTDOWN_LOCKED auto-unlocks at start_time even if central server is temporarily unreachable
  const afterStartMs = Date.parse('2026-11-30T13:00:05.000+08:00')
  assert.equal(store.resolveResilientStage('COUNTDOWN_LOCKED', loaded, afterStartMs), 'RUNNING')

  // Offline events queue & drain cleanly upon reconnect
  store.appendOfflineEvent({ type: 'WATCH_EVENT', detail: 'cmd.exe' })
  const drained = store.drainOfflineEvents()
  assert.equal(drained.length, 1)
  assert.equal(drained[0].type, 'WATCH_EVENT')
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
