import { ChildProcess, spawn } from 'node:child_process'
import { createHash, timingSafeEqual } from 'node:crypto'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as https from 'node:https'
import * as os from 'node:os'
import * as path from 'node:path'
import { app, BrowserWindow, desktopCapturer, globalShortcut, ipcMain, Menu, screen, session, type WebContents } from 'electron'
import { BootstrapBundle, LocalConfigStore, NetworkPolicy, RegistrationSeatsSnapshot } from './local_config_store'
import { EdgeHLSRecorder } from './hls_recorder'
import { EnvironmentBaselineCollector } from './self_learning'
import { LabMachineIdentity, resolveLabMachineIdentity } from './machine_identity'
import {
  attachSecureBrowserGuards,
  type BlockedNavigationEvent,
  type BrowserEnforceMode,
  type SecureBrowserGuardHandle
} from './secure_browser'
import { GuardIPCClient, GuardStatus } from './guard_ipc'
import { ControlWSClient, ControlWSCommand, DEFER_RESULT } from './control_ws_client'
import { RuntimeProctorMonitor } from './runtime_monitor'
import { EXAM_SESSION_PARTITION, isAuthOrSessionCookie, observeCookieSession } from './cookie_audit'
import { isPolicyActivelyBlocking, MihomoSupervisor } from './mihomo_manager'
import { buildDomExtractionScript, evaluateDomIdentityMatch } from './dom_identity'

// Safe Demo Mode: windowed with title bar, never fullscreen/alwaysOnTop, never locks OS firewall, easy Ctrl+Shift+Q / Alt+F4 / X exit
const isDemoMode = process.argv.includes('--demo') || process.env.XCPC_DEMO_MODE === '1'

// 防止重复启动：同一台机器只允许一个考试客户端实例（重复启动会出现两个控制通道、两路录屏）。
// 第二个实例直接退出，并把已运行的窗口唤到前台。
// 退出码 43 告诉启动器“已有实例在运行”，启动器不会把它当作崩溃反复拉起。
const ALREADY_RUNNING_EXIT_CODE = 43
if (!app.requestSingleInstanceLock()) {
  app.exit(ALREADY_RUNNING_EXIT_CODE)
  process.exit(ALREADY_RUNNING_EXIT_CODE)
}
app.on('second-instance', () => {
  if (!mainWindow || mainWindow.isDestroyed()) return
  if (mainWindow.isMinimized()) mainWindow.restore()
  mainWindow.show()
  mainWindow.focus()
})

// OMS-inspired GPU software rendering fallback for legacy university computer labs
if (process.argv.includes('--software-gpu') || process.env.XCPC_SOFTWARE_GPU === '1') {
  app.disableHardwareAcceleration()
}

const serverBase = (process.env.XCPC_SERVER_URL || 'http://127.0.0.1:8080').replace(/\/+$/, '')
// 启动器会传 XCPC_CONTEST_ID；直接运行客户端时向服务器查询当前赛事，不再回落到写死的演示赛事
let contestId = process.env.XCPC_CONTEST_ID || ''

async function discoverContestId(): Promise<string> {
  const list = (await fetchJSON(`${serverBase}/api/v1/contests`)) as Array<Record<string, any>>
  if (!Array.isArray(list) || list.length === 0) return ''
  const now = Date.now()
  const span = (c: Record<string, any>) => {
    const st = Date.parse(String(c.start_time || ''))
    return Number.isFinite(st) ? [st, st + Number(c.duration_sec || 0) * 1000] : [NaN, NaN]
  }
  const running = list.find((c) => { const [s, e] = span(c); return s <= now && now <= e })
  if (running) return String(running.id)
  const upcoming = list
    .filter((c) => span(c)[0] > now)
    .sort((a, b) => span(a)[0] - span(b)[0])[0]
  return String((upcoming || list[0]).id || '')
}
let machineIdentity: LabMachineIdentity = {
  clientId: process.env.XCPC_CLIENT_ID || `pc_${os.hostname()}`,
  machineFp: '',
  primaryIp: '',
  primaryMac: '',
  subnetCidr: '',
  adapterName: '',
  hostname: os.hostname()
}
const dataRoot = path.join(os.homedir(), '.xcpc-exam-client')

const configStore = new LocalConfigStore(path.join(dataRoot, 'config'))
const hlsRecorder = new EdgeHLSRecorder(path.join(dataRoot, 'hls_video'))
const learningCollector = new EnvironmentBaselineCollector()
const guardIPC = new GuardIPCClient(undefined, !isDemoMode)
const mihomoSupervisor = new MihomoSupervisor(dataRoot, Number(process.env.XCPC_MIHOMO_PORT || 19532), !isDemoMode)
let guardChild: ChildProcess | null = null
let lastAppliedSessionProxyKey = ''
const reportedDomMismatches = new Set<string>()

let mainWindow: any = null
let contestBrowserWindow: any = null
let controlWS: ControlWSClient | null = null
let runtimeMonitor: RuntimeProctorMonitor | null = null

let currentStage = 'PRE_LOCKED'
/** 求助 / 打印状态有变化时加一，渲染进程据此立即刷新 device-status */
let deviceStatusRev = 0

// 本机检录进度（到位 → 须知 → 身份核验 → 等待开赛）。8 秒一次的同步不能把选手已走到的检录步骤退回第一页：
// 机位未绑定队伍时进度只在本机；同步请求与推进请求交错时，旧的同步结果也可能晚到。
// 只有服务器上的检录阶段真的发生变化（监考人工调整）或本机换了队伍/机位时，才以服务器为准。
const CHECKIN_ORDER = ['PRE_LOCKED', 'ARRIVAL_CHECKIN', 'NOTICE_READING', 'IDENTITY_VERIFY', 'COUNTDOWN_LOCKED']
let localCheckinProgress = ''
let lastServerCheckinKey = ''
let lastServerCheckinStage = ''

function checkinRank(stage: string): number {
  return CHECKIN_ORDER.indexOf(stage)
}

/** 用本机检录进度修正服务器推算的阶段：只在两者都处于检录流程、且本机更靠后时生效。 */
function applyLocalCheckinProgress(serverStage: string, b: BootstrapBundle): string {
  const sb = b.seat_binding as any
  const key = `${sb?.seat_id || ''}|${sb?.team_id || ''}`
  const serverCheckin = String(sb?.checkin_stage || '')
  if (key !== lastServerCheckinKey || serverCheckin !== lastServerCheckinStage) {
    // 换机位/换队伍，或服务器上的检录阶段被改动：以服务器为准
    if (lastServerCheckinKey !== '' || lastServerCheckinStage !== '') localCheckinProgress = ''
    lastServerCheckinKey = key
    lastServerCheckinStage = serverCheckin
  }
  const local = checkinRank(localCheckinProgress)
  const server = checkinRank(serverStage)
  if (local < 0 || server < 0) return serverStage
  return local > server ? localCheckinProgress : serverStage
}
let bootstrap: BootstrapBundle | null = configStore.loadBootstrap()
const savedClockOffsetMs = bootstrap?.local_server_base === serverBase ? bootstrap.local_clock_offset_ms : undefined
let clockOffsetMs = savedClockOffsetMs || 0
let clockCalibrated = Number.isFinite(savedClockOffsetMs)
let cookieSessionState = configStore.loadCookieSession()
let refreshCookieAudit: ((force?: boolean) => void) | undefined
let adminPinReadSequence = 0
let latestAdminPin: { contestId: string; sequence: number; pin: string } | null = null

function rememberAdminPin(contest: string, sequence: number, value: unknown): string {
  if (latestAdminPin?.contestId === contest && latestAdminPin.sequence > sequence) return latestAdminPin.pin
  const pin = typeof value === 'string' ? value.trim() : ''
  latestAdminPin = { contestId: contest, sequence, pin }
  return pin
}

let activeBroadcast: { id?: string; title: string; content: string; level: string } | null = null
const proctorNotices: { id: number; title: string; content: string; level: string }[] = []
let nextProctorNoticeId = 0

function showProctorNotice(title: string, content: string, level: string): void {
  proctorNotices.push({ id: ++nextProctorNoticeId, title, content, level })
  pushStateToRenderer()
  if (proctorLock || !mainWindow || mainWindow.isDestroyed()) return
  if (mainWindow.isMinimized()) mainWindow.restore()
  mainWindow.show()
  mainWindow.moveTop()
}

/** 广播回执：收到时上报“已送达”，选手点击确认后上报“已确认”（控制台“广播与澄清”的送达 / 确认列） */
function reportBroadcastReceipt(id: string | undefined, stage: 'delivered' | 'acked') {
  if (!id) return
  const cid = bootstrap?.contest?.id || contestId
  fetchJSON(`${serverBase}/api/v1/contests/${cid}/broadcasts/${encodeURIComponent(id)}/ack`, 'POST', {
    client_id: machineIdentity.clientId,
    team_id: bootstrap?.seat_binding?.team_id || '',
    stage
  }).catch(() => undefined)
}
let displacedNotice = ''
// 赛程控制下发的锁屏提示（如全场暂停原因），切换到其他阶段时清空
let stageMessage = ''
// 监考员远程锁屏（监考中心「锁屏」）：遮挡答题界面，比赛计时不暂停；解除锁屏后恢复
let proctorLock: { reason: string; at: number } | null = null
let hlsUrl = ''
let allowQuit = false

function isFreeMode(): boolean {
  return (bootstrap?.contest?.control_mode || '').toUpperCase() === 'FREE' || currentStage === 'FREE_MODE'
}

function focusRegistrationWindowNow(): void {
  if (!mainWindow || mainWindow.isDestroyed() || proctorLock) return
  if (mainWindow.isMinimized()) mainWindow.restore()
  mainWindow.show()
  mainWindow.moveTop()
  mainWindow.focus()
  mainWindow.webContents?.focus()
  mainWindow.webContents?.send('exam:focus-registration')
}

function scheduleRegistrationFocusBurst(): void {
  focusRegistrationWindowNow()
  setTimeout(() => {
    if (currentStage === 'SEAT_REGISTRATION') focusRegistrationWindowNow()
  }, 120)
  setTimeout(() => {
    if (currentStage === 'SEAT_REGISTRATION') focusRegistrationWindowNow()
  }, 380)
}

function applyWindowModeForStage(stage: string): void {
  if (!mainWindow || mainWindow.isDestroyed()) return
  // 锁屏期间阶段切换不得解除置顶
  if (proctorLock && !isDemoMode) {
    enforceProctorLockWindows()
    return
  }
  const primary = screen.getPrimaryDisplay()
  const wa = primary.workAreaSize

  // Special mode SEAT_REGISTRATION: ALWAYS activate window, bring to front, focus, and go fullscreen
  // (so volunteers can immediately use ↑/↓/Space without touching the mouse, even if window was minimized!)
  if (stage === 'SEAT_REGISTRATION' && !isDemoMode) {
    if (mainWindow.isMinimized()) mainWindow.restore()
    mainWindow.show()
    mainWindow.setAlwaysOnTop(true, 'screen-saver')
    mainWindow.setFullScreen(true)
    scheduleRegistrationFocusBurst()
    return
  }

  // FREE mode (other than SEAT_REGISTRATION), Demo mode, and RUNNING exam browser:
  // allow moving, minimizing, maximizing, and closing with confirmation.
  if (isDemoMode || isFreeMode() || stage === 'RUNNING') {
    mainWindow.setKiosk(false)
    mainWindow.setFullScreen(false)
    mainWindow.setAlwaysOnTop(false)
    mainWindow.setMovable(true)
    mainWindow.setResizable(true)
    mainWindow.setMinimizable(true)
    mainWindow.setMaximizable(true)
    const b = mainWindow.getBounds()
    if (b.height < 600 || b.width < 960) {
      const w = Math.min(1360, wa.width - 40)
      const h = Math.min(860, wa.height - 40)
      mainWindow.setBounds({
        x: Math.max(0, Math.round((wa.width - w) / 2)),
        y: Math.max(0, Math.round((wa.height - h) / 2)),
        width: w,
        height: h
      })
    }
    if (stage === 'SEAT_REGISTRATION') {
      scheduleRegistrationFocusBurst()
    }
    return
  }

  // Normal mode lock stages (AUTO / MANUAL): fullscreen locked, activate & focus
  if (mainWindow.isMinimized()) mainWindow.restore()
  mainWindow.show()
  mainWindow.setMovable(false)
  mainWindow.setMinimizable(false)
  mainWindow.setAlwaysOnTop(true, 'screen-saver')
  mainWindow.setFullScreen(true)
  mainWindow.focus()
}

let cachedDeviceToken: string | null = null
function deviceToken(): string {
  if (cachedDeviceToken === null) cachedDeviceToken = configStore.loadDeviceToken()
  return cachedDeviceToken
}

class HttpResponseError extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
  }
}

async function fetchJSON(url: string, method = 'GET', body?: unknown): Promise<any> {
  return new Promise((resolve, reject) => {
    const u = new URL(url)
    const isHttps = u.protocol === 'https:'
    const client = isHttps ? https : http
    const payload = body ? JSON.stringify(body) : undefined
    const req = client.request(
      {
        hostname: u.hostname,
        port: u.port || (isHttps ? 443 : 80),
        path: u.pathname + u.search,
        method,
        timeout: 4500,
        headers: {
          'Content-Type': 'application/json',
          // 设备凭据（服务器首次签发后保存在本机），视频上传、检录推进等设备接口据此确认身份
          ...(deviceToken() ? { 'X-Device-Token': deviceToken() } : {}),
          ...(payload ? { 'Content-Length': Buffer.byteLength(payload) } : {})
        }
      },
      (res) => {
        let raw = ''
        res.on('error', reject)
        res.on('data', (chunk) => (raw += chunk))
        res.on('end', () => {
          try {
            const parsed = JSON.parse(raw)
            if (res.statusCode && res.statusCode >= 400) {
              reject(new HttpResponseError(res.statusCode, parsed?.error || `HTTP ${res.statusCode}`))
            } else {
              resolve(parsed)
            }
          } catch (e) {
            reject(res.statusCode && res.statusCode >= 400
              ? new HttpResponseError(res.statusCode, `HTTP ${res.statusCode}`)
              : e)
          }
        })
      }
    )
    req.on('error', reject)
    req.on('timeout', () => {
      req.destroy()
      reject(new Error('timeout'))
    })
    if (payload) req.write(payload)
    req.end()
  })
}

async function verifyExamAdminPin(value: unknown): Promise<{ verified: boolean; error?: string }> {
  const entered = typeof value === 'string' ? value.trim() : ''
  if (!entered) return { verified: false, error: '请输入当前赛事的维护口令。' }

  let cid = contestId
  if (!cid) {
    try {
      cid = await discoverContestId()
    } catch {
      if (bootstrap?.local_server_base === serverBase) cid = bootstrap.contest.id
    }
  }
  if (!cid) return { verified: false, error: '尚未获取当前赛事，请先连接服务器。' }

  let expected = ''
  let expectedSha = (bootstrap?.maintenance_pin_sha256 || '').trim().toLowerCase()
  const sequence = ++adminPinReadSequence
  try {
    // Refresh contest settings without triggering device registration or a window-mode change.
    const fresh: BootstrapBundle = await fetchJSON(`${serverBase}/api/v1/contests/${encodeURIComponent(cid)}/client-bootstrap`)
    if (fresh?.contest?.id !== cid) {
      return { verified: false, error: '未能读取当前赛事的维护口令，请核对服务器和赛事。' }
    }
    expected = rememberAdminPin(cid, sequence, fresh.client_admin_pin)
    if (typeof fresh.maintenance_pin_sha256 === 'string' && fresh.maintenance_pin_sha256.trim()) {
      expectedSha = fresh.maintenance_pin_sha256.trim().toLowerCase()
    }
    if (bootstrap?.local_server_base === serverBase && bootstrap.contest.id === cid) {
      if (bootstrap.client_admin_pin !== expected || bootstrap.maintenance_pin_sha256 !== expectedSha) {
        bootstrap.client_admin_pin = expected
        bootstrap.maintenance_pin_sha256 = expectedSha
        configStore.saveBootstrap(bootstrap)
      }
    }
    if (!expected && !expectedSha) return { verified: false, error: '当前赛事尚未提供维护口令，请核对后台维护密码设置。' }
  } catch (error) {
    if ((error instanceof HttpResponseError && error.status < 500) || error instanceof SyntaxError) {
      return { verified: false, error: '服务器未能验证当前维护口令，请核对服务器和赛事。' }
    }
    expected = latestAdminPin?.contestId === cid
      ? latestAdminPin.pin
      : (bootstrap?.local_server_base === serverBase && bootstrap.contest.id === cid ? bootstrap.client_admin_pin || '' : '')
    if (!expected && !expectedSha) {
      return { verified: false, error: '服务器暂时不可用，本机还没有维护口令缓存。' }
    }
  }

  if (expected) {
    const supplied = Buffer.from(entered)
    const saved = Buffer.from(expected)
    if (supplied.length === saved.length && timingSafeEqual(supplied, saved)) return { verified: true }
  }
  if (expectedSha) {
    const suppliedSha = createHash('sha256').update(`xcpc-maint-v1:${entered}`, 'utf-8').digest('hex')
    if (suppliedSha === expectedSha) return { verified: true }
  }
  return { verified: false, error: '维护口令有误，请重新输入。' }
}

function flushOfflineEvents(): Promise<void> {
  const activeCid = contestId || getCookieAuditContext()?.contestId
  if (!activeCid || !deviceToken()) return Promise.resolve()
  return configStore.flushOfflineEvents(async (queued) => {
    const items = queued.map((e) => {
      const detail = e.detail && typeof e.detail === 'object' && !Array.isArray(e.detail)
        ? e.detail as Record<string, unknown>
        : { message: String(e.detail || e.url || e.reason || '') }
      return {
        event_key: e.event_key,
        alert_type: String(e.alert_type || e.type || 'CLIENT_EVENT'),
        severity: String(e.severity || 'MEDIUM'),
        title: String(e.title || detail.message || '客户端监控事件'),
        detail,
        video_offset_sec: Number(e.video_offset_sec || 0),
        observed_at: e.observed_at,
        observed_team_id: e.observed_team_id,
        observed_seat_id: e.observed_seat_id,
        observed_contest_id: e.observed_contest_id
      }
    })
    const result = await fetchJSON(`${serverBase}/api/v1/contests/${encodeURIComponent(activeCid)}/proctor/offline-flush`, 'POST', {
      client_id: machineIdentity.clientId,
      items
    })
    if (result?.received !== items.length) throw new Error('离线事件批次未完整确认')
  })
}

async function flushOfflineAndGuardAlerts(): Promise<void> {
  try {
    const guardEvs = await guardIPC.drainAuditEvents()
    const mihomoEvs = mihomoSupervisor.drainAuditEvents()
    for (const ev of [...guardEvs, ...mihomoEvs]) {
      configStore.appendOfflineEvent({
        alert_type: ev.type || 'NETWORK_POLICY_BLOCKED',
        severity: 'HIGH',
        detail: `${ev.target || ''} (${ev.reason || 'blocked'})`,
        video_offset_sec: hlsRecorder.currentOffsetSec()
      })
    }
    await flushOfflineEvents()
  } catch {
    // Keep silent if server is temporarily unreachable
  }
}

function findGuardServiceBinary(): string | null {
  const exe = process.platform === 'win32' ? 'xcpc-guard-svc.exe' : 'xcpc-guard-svc'
  const candidates: string[] = []
  if (process.env.XCPC_GUARD_BIN) candidates.push(process.env.XCPC_GUARD_BIN)
  if (typeof (process as any).resourcesPath === 'string') {
    candidates.push(path.join((process as any).resourcesPath, 'bin', exe))
    candidates.push(path.join((process as any).resourcesPath, exe))
  }
  candidates.push(
    path.join(path.dirname(process.execPath), exe),
    path.join(path.dirname(process.execPath), 'bin', exe),
    path.resolve(__dirname, '../../bin', exe),
    path.resolve(__dirname, '../../../guard-service/target/release', exe)
  )
  for (const c of candidates) {
    if (c && fs.existsSync(c)) return c
  }
  return null
}

async function ensureGuardServiceRunning(): Promise<void> {
  if (isDemoMode) return
  const ping = await guardIPC.sendCommand('STATUS', 500)
  if (ping && guardIPC.getStatus().connected) return
  if (guardChild && guardChild.exitCode === null) return

  const bin = findGuardServiceBinary()
  if (!bin) return
  try {
    const child = spawn(bin, ['--apply-os'], {
      stdio: 'ignore',
      windowsHide: true,
      env: {
        ...process.env,
        XCPC_GUARD_BACKUP_PATH: path.join(dataRoot, 'guard_state_backup.json')
      }
    })
    child.on('exit', () => {
      if (guardChild === child) guardChild = null
    })
    guardChild = child
    await new Promise((r) => setTimeout(r, 320))
    await guardIPC.sendCommand('STATUS', 700)
  } catch {
    guardChild = null
  }
}

async function applyExamSessionProxy(effectiveStage: string, np: NetworkPolicy | null): Promise<void> {
  if (isDemoMode) return
  try {
    const examSession = session.fromPartition(EXAM_SESSION_PARTITION)
    const blocking = isPolicyActivelyBlocking({
      stage: effectiveStage,
      learning: learningCollector.isRecording(),
      policy: np
    })
    const pref = np?.enforce_backend || 'auto'
    const gs = guardIPC.getStatus()
    const ms = mihomoSupervisor.getStatus()
    let hubHost = '127.0.0.1'
    try {
      hubHost = new URL(serverBase).hostname
    } catch {
      // ignore
    }
    if (!blocking) {
      const key = 'direct'
      if (lastAppliedSessionProxyKey !== key) {
        await examSession.setProxy({ mode: 'direct' })
        lastAppliedSessionProxyKey = key
      }
      return
    }
    const chosenProxy =
      pref === 'firewall' && gs.connected
        ? gs.proxy
        : ms.active
          ? ms.proxy_addr
          : gs.connected
            ? gs.proxy
            : ms.proxy_addr
    const bypass = `<local>;127.0.0.1;localhost;${hubHost}`
    const key = `proxy:${chosenProxy}|${bypass}`
    if (lastAppliedSessionProxyKey !== key) {
      await examSession.setProxy({
        proxyRules: `http=${chosenProxy};https=${chosenProxy}`,
        proxyBypassRules: bypass
      })
      lastAppliedSessionProxyKey = key
    }
  } catch {
    // Non-fatal
  }
}

function getCombinedGuardStatus(): GuardStatus {
  const gs = guardIPC.getStatus()
  const ms = mihomoSupervisor.getStatus()
  const np = effectiveNetworkPolicy()
  const pref = np?.enforce_backend || 'auto'
  const effectiveStage = isFreeMode() ? 'FREE_MODE' : currentStage
  const learning = learningCollector.isRecording() || gs.learning || ms.learning

  let enforced = false
  if (pref === 'firewall') {
    enforced = gs.enforced || ms.enforcing
  } else if (pref === 'mihomo') {
    enforced = ms.enforcing || gs.enforced
  } else {
    enforced = gs.enforced || ms.enforcing
  }

  let backend = 'unavailable'
  if (gs.enforced && ms.enforcing) {
    backend = 'dual_firewall_mihomo'
  } else if (gs.enforced) {
    backend = gs.backend
  } else if (ms.enforcing) {
    backend = gs.apply_failed ? `${ms.engine}_fallback` : ms.engine
  } else if (gs.connected && ms.active) {
    backend = 'dual_ready'
  } else if (gs.connected) {
    backend = gs.backend
  } else if (ms.active) {
    backend = ms.engine
  }

  return {
    connected: gs.connected || ms.active,
    stage: effectiveStage,
    enforced,
    apply_failed: Boolean(gs.apply_failed && !ms.enforcing),
    learning,
    policy_version: Math.max(gs.policy_version, ms.policy_version, Number(np?.policy_version || 1)),
    backend,
    proxy: pref === 'firewall' && gs.connected ? gs.proxy : ms.proxy_addr,
    blocked: gs.blocked + ms.blocked,
    allowed: gs.allowed + ms.allowed,
    tamper_heals: gs.tamper_heals + ms.tamper_heals
  }
}

async function syncGuardWithCurrentState(): Promise<void> {
  if (isDemoMode) return
  const effectiveStage = isFreeMode() ? 'FREE_MODE' : currentStage
  const np = effectiveNetworkPolicy()
  const pref = np?.enforce_backend || 'auto'

  // Scheme A: Privileged OS Firewall + SNI Gateway (when auto or firewall, or as backup)
  await ensureGuardServiceRunning()
  await guardIPC.syncHub(serverBase)
  if (guardIPC.getStatus().connected) {
    await guardIPC.syncStage(effectiveStage)
    await guardIPC.setLearningMode(learningCollector.isRecording())
    if (np) {
      await guardIPC.syncNetworkPolicy(np)
    }
  }

  // Scheme B: Mihomo Core / Embedded Proxy + HKCU System Proxy Backup
  const guardOwnsSystemProxy = pref !== 'mihomo' && guardIPC.getStatus().enforced
  await mihomoSupervisor.updateState({
    hubServerBase: serverBase,
    stage: effectiveStage,
    learning: learningCollector.isRecording(),
    policy: np,
    extraUrls: getAllowedUrlsForBrowser(),
    manageSystemProxy: !guardOwnsSystemProxy
  })

  await applyExamSessionProxy(effectiveStage, np)
}

/** 与服务器同步时间和启动信息；返回本次是否成功拿到服务器数据（失败时沿用本地缓存，保证考试连续）。 */
async function syncTimeAndBootstrap(): Promise<boolean> {
  let ok = false
  try {
    const t0 = Date.now()
    const timeRes = await fetchJSON(`${serverBase}/api/v1/time`)
    const serverTimeMs = Number(timeRes.server_time_ms)
    if (Number.isFinite(serverTimeMs)) {
      const rttHalf = Math.round((Date.now() - t0) / 2)
      clockOffsetMs = serverTimeMs - (t0 + rttHalf)
      clockCalibrated = true
    }

    if (!contestId) {
      contestId = await discoverContestId()
      if (!contestId) throw new Error('服务器上还没有赛事')
      console.log(`[exam] 未指定赛事，使用服务器当前赛事 ${contestId}`)
    }

    const q = new URLSearchParams({
      client_id: machineIdentity.clientId,
      machine_fp: machineIdentity.machineFp,
      mac: machineIdentity.primaryMac,
      ip: machineIdentity.primaryIp,
      subnet: machineIdentity.subnetCidr
    })
    const sequence = ++adminPinReadSequence
    const b = (await fetchJSON(
      `${serverBase}/api/v1/contests/${contestId}/client-bootstrap?${q.toString()}`
    )) as BootstrapBundle
    // 首次连接时服务器签发设备凭据（只返回一次），保存到本机
    const issued = (b as any).device_token
    if (typeof issued === 'string' && issued) {
      configStore.saveDeviceToken(issued)
      cachedDeviceToken = issued
    }
    delete (b as any).device_token
    b.local_clock_offset_ms = clockCalibrated ? clockOffsetMs : undefined
    b.local_server_base = serverBase
    b.client_admin_pin = rememberAdminPin(b.contest.id, sequence, b.client_admin_pin)
    bootstrap = b
    configStore.saveBootstrap(b)
    refreshCookieAudit?.()

    if (b.effective_stage) {
      currentStage = b.effective_stage
    } else if (
      b.contest.exam_stage === 'SEAT_REGISTRATION' ||
      b.contest.exam_stage === 'RUNNING' ||
      b.contest.exam_stage === 'PAUSED_LOCKED' ||
      b.contest.exam_stage === 'ENDED_LOCKED'
    ) {
      currentStage = b.contest.exam_stage
    } else if (b.seat_binding?.checkin_stage) {
      currentStage = b.seat_binding.checkin_stage
    } else {
      currentStage = b.contest.exam_stage || 'PRE_LOCKED'
    }
    currentStage = applyLocalCheckinProgress(currentStage, b)
    currentStage = configStore.resolveResilientStage(currentStage, b, Date.now())

    if (currentStage === 'RUNNING') await ensureRecording()

    ok = true
  } catch {
    // Offline-first continuity invariant: NEVER lock or interrupt an active exam if server crashes!
    currentStage = configStore.resolveResilientStage(currentStage, bootstrap, Date.now())
  }
  await syncGuardWithCurrentState()
  if (ok) await flushOfflineAndGuardAlerts()
  enforceActiveBrowserWhitelist()
  applyWindowModeForStage(currentStage)
  pushStateToRenderer()
  return ok
}

/** 开始本机录像（不开放本机端口；画面只按服务器要求出站推流）。hls_stream_url 上报为 push: 标记，表示本机正在录像、可推流。 */
let lastRecordRetryAt = 0
async function ensureRecording(): Promise<void> {
  // 录屏进程意外退出（或之前没启动成功）时重新启动，不能只看是否“启动过”
  if (hlsUrl && hlsRecorder.isAlive()) return
  if (hlsUrl && Date.now() - lastRecordRetryAt < 60_000) return
  lastRecordRetryAt = Date.now()
  const started = await hlsRecorder.start(5)
  hlsUrl = `push:${started.startedAtIso}`
  controlWS?.sendHelloNow()
}

function pushTarget() {
  return {
    serverBase,
    contestId: bootstrap?.contest?.id || contestId,
    clientId: machineIdentity.clientId,
    token: deviceToken() || undefined,
    clockOffsetMs
  }
}

/* ---------- 运维指令（B-01）：只有动作真正完成后才回报成功 ---------- */

// 临时放行：在有效期内把网址加入允许列表（浏览器与防护服务同时生效），到期自动撤销
const tempAllow = new Map<string, number>()
let tempAllowTimer: NodeJS.Timeout | null = null

function effectiveNetworkPolicy(): NetworkPolicy | null {
  const np = bootstrap?.network_policy
  if (!np) return null
  const now = Date.now()
  const extra = [...tempAllow.entries()].filter(([, until]) => until > now).map(([d]) => d)
  if (!extra.length) return np
  return { ...np, allowed_domains: [...new Set([...(np.allowed_domains || []), ...extra])] }
}

async function applyTempAllow(domains: string[], durationSec: number): Promise<string> {
  const clean = domains.map((x) => String(x).trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '')).filter((x) => /^(\*\.)?[a-z0-9.-]+$/.test(x))
  if (!clean.length) throw new Error('没有有效的网址')
  const sec = Math.min(Math.max(Number(durationSec) || 600, 60), 4 * 3600)
  const until = Date.now() + sec * 1000
  for (const dom of clean) tempAllow.set(dom, until)
  if (!isDemoMode) await syncGuardWithCurrentState()
  if (tempAllowTimer) clearInterval(tempAllowTimer)
  tempAllowTimer = setInterval(() => {
    const now = Date.now()
    let changed = false
    for (const [dom, t] of tempAllow) {
      if (t <= now) {
        tempAllow.delete(dom)
        changed = true
      }
    }
    if (changed && !isDemoMode) {
      syncGuardWithCurrentState().catch(() => {})
    }
    if (!tempAllow.size && tempAllowTimer) {
      clearInterval(tempAllowTimer)
      tempAllowTimer = null
    }
  }, 5000)
  return `已放行 ${clean.join('、')}，${Math.round(sec / 60)} 分钟后自动撤销`
}

async function captureAndUploadScreenshot(commandId: string): Promise<string> {
  const primary = screen.getPrimaryDisplay()
  const { width, height } = primary.size
  const sources = await desktopCapturer.getSources({ types: ['screen'], thumbnailSize: { width: Math.round(width * primary.scaleFactor), height: Math.round(height * primary.scaleFactor) } })
  const src = sources.find((x: any) => String(x.display_id) === String(primary.id)) || sources[0]
  if (!src) throw new Error('无法获取屏幕画面')
  const png: Buffer = src.thumbnail.toPNG()
  if (!png?.length) throw new Error('截图为空')
  const cid = bootstrap?.contest?.id || contestId
  const url = `${serverBase}/api/v1/media/screenshot/${encodeURIComponent(cid)}/${encodeURIComponent(machineIdentity.clientId)}?command_id=${encodeURIComponent(commandId)}`
  const res = await fetch(url, { method: 'POST', body: new Uint8Array(png), headers: { 'Content-Type': 'image/png', ...(deviceToken() ? { 'X-Device-Token': deviceToken() } : {}) } })
  if (!res.ok) {
    let msg = `上传失败（${res.status}）`
    try {
      msg = (await res.json()).error || msg
    } catch {
      // ignore
    }
    throw new Error(msg)
  }
  return '截图已上传'
}

function runShutdown(args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    if (process.platform !== 'win32') {
      reject(new Error('仅支持 Windows 考试机'))
      return
    }
    const child = spawn('shutdown', args, { windowsHide: true })
    child.on('error', (e) => reject(new Error(`无法执行系统指令：${e.message}`)))
    child.on('exit', (code) => (code === 0 ? resolve() : reject(new Error(`系统拒绝执行（代码 ${code}），考试端可能没有关机权限`))))
  })
}

// ---------- 监考锁屏（B-01）：遮罩只在主窗口内，受控浏览器是独立窗口，必须一并处理 ----------
let browserHiddenByLock = false

// 锁屏状态落盘：结束进程后被启动器拉起，锁屏仍然有效，只能由监考员解除
function proctorLockPath(): string {
  return path.join(app.getPath('userData'), 'proctor_lock.json')
}
function persistProctorLock(): void {
  try {
    if (proctorLock) fs.writeFileSync(proctorLockPath(), JSON.stringify(proctorLock))
    else if (fs.existsSync(proctorLockPath())) fs.unlinkSync(proctorLockPath())
  } catch {
    // ignore
  }
}
function restoreProctorLock(): void {
  try {
    const v = JSON.parse(fs.readFileSync(proctorLockPath(), 'utf-8'))
    if (v && typeof v.reason === 'string') proctorLock = { reason: v.reason, at: Number(v.at) || Date.now() }
  } catch {
    // 没有锁屏记录
  }
}

function enforceProctorLockWindows(): void {
  if (contestBrowserWindow && !contestBrowserWindow.isDestroyed() && contestBrowserWindow.isVisible()) {
    contestBrowserWindow.hide()
    browserHiddenByLock = true
  }
  if (!mainWindow || mainWindow.isDestroyed()) return
  if (mainWindow.isMinimized()) mainWindow.restore()
  mainWindow.show()
  if (!isDemoMode) mainWindow.setAlwaysOnTop(true, 'screen-saver')
  mainWindow.focus()
}

function releaseProctorLockWindows(): void {
  applyWindowModeForStage(currentStage)
  if (browserHiddenByLock && contestBrowserWindow && !contestBrowserWindow.isDestroyed()) {
    contestBrowserWindow.show()
  }
  browserHiddenByLock = false
}

// ---------- 重启客户端：重启后重新连上服务器时才回报成功 ----------
function pendingRestartPath(): string {
  return path.join(app.getPath('userData'), 'pending_restart.json')
}

function flushPendingRestartReceipt(): void {
  const p = pendingRestartPath()
  let rec: { msg_id?: string; action?: string; at?: number; from_version?: string } | null = null
  try {
    rec = JSON.parse(fs.readFileSync(p, 'utf-8'))
  } catch {
    return
  }
  // 等 HELLO 被服务器处理后再回报（服务器按 HELLO 识别设备）
  setTimeout(() => {
    if (!rec?.msg_id || !controlWS) return
    if (Date.now() - Number(rec.at || 0) > 10 * 60 * 1000) {
      try { fs.unlinkSync(p) } catch { /* ignore */ }
      return
    }
    const secs = Math.max(1, Math.round((Date.now() - Number(rec.at || Date.now())) / 1000))
    let note = `客户端已重启并重新连上服务器（用时 ${secs} 秒）`
    if (rec.action === 'FORCE_UPDATE') {
      const now = app.getVersion()
      note = rec.from_version && rec.from_version !== now
        ? `已更新：${rec.from_version} → ${now}（用时 ${secs} 秒）`
        : `已重启，版本仍为 ${now}（服务器上没有更新的版本）`
    }
    if (controlWS.sendCommandResult(rec.msg_id, rec.action || 'RESTART_CLIENT', true, note)) {
      try { fs.unlinkSync(p) } catch { /* ignore */ }
    }
  }, 1500)
}

async function handleControlCommand(cmd: ControlWSCommand): Promise<string | void> {
  const action = cmd.action || ''
  const payload = cmd.payload || {}
  const commandId = cmd.msg_id || cmd.cmd_id || ''

  if (action === 'SCREENSHOT') {
    return captureAndUploadScreenshot(commandId)
  }
  if (action === 'TEMP_ALLOW_DOMAIN') {
    return applyTempAllow(Array.isArray(payload.domains) ? payload.domains : [], Number(payload.duration_sec))
  }
  if (action === 'RESTART_CLIENT') {
    // 不在重启前回报成功：记下指令编号，重启后重新连上服务器时再回报（验收 B-01）。
    // 答题浏览器使用持久会话，登录状态保留。
    if (!commandId) throw new Error('缺少指令编号')
    fs.writeFileSync(pendingRestartPath(), JSON.stringify({ msg_id: commandId, action, at: Date.now() }))
    setTimeout(() => {
      allowQuit = true
      app.relaunch()
      app.exit(0)
    }, 800)
    return DEFER_RESULT
  }
  if (action === 'FORCE_UPDATE') {
    // 由启动器拉取服务器最新版本：本进程以非正常退出码退出，启动器看门狗会重新同步清单并启动新版本。
    // 重新连上服务器后再回报更新结果。
    if (isDemoMode) throw new Error('演示模式不执行更新')
    if (!launcherPid || !isPidRunning(launcherPid)) throw new Error('本机不是由启动器启动的，无法自动更新，请到场手动更新')
    if (!commandId) throw new Error('缺少指令编号')
    fs.writeFileSync(pendingRestartPath(), JSON.stringify({ msg_id: commandId, action, at: Date.now(), from_version: app.getVersion() }))
    setTimeout(() => {
      allowQuit = true
      app.exit(75)
    }, 800)
    return DEFER_RESULT
  }
  if (action === 'REBOOT_OS' || action === 'SHUTDOWN_OS') {
    if (isDemoMode) throw new Error('演示模式不执行重启或关机')
    const reboot = action === 'REBOOT_OS'
    // 系统确认接受指令后才回报成功；15 秒延迟让回执先送达
    await runShutdown([reboot ? '/r' : '/s', '/t', '15', '/c', reboot ? '监考员远程重启本机' : '监考员远程关闭本机'])
    return reboot ? '系统将在 15 秒后重启' : '系统将在 15 秒后关机'
  }

  if (action === 'SET_CONTROL_MODE' && typeof payload.control_mode === 'string') {
    if (bootstrap?.contest) {
      bootstrap.contest.control_mode = payload.control_mode as 'FREE' | 'AUTO' | 'MANUAL'
      if (typeof payload.stage === 'string' && payload.stage) {
        bootstrap.contest.exam_stage = payload.stage
      }
      configStore.saveBootstrap(bootstrap)
    }
    await syncTimeAndBootstrap()
    return
  }

  if (action === 'SET_EXAM_STAGE' && typeof payload.stage === 'string') {
    currentStage = payload.stage
    stageMessage = typeof payload.message === 'string' ? payload.message : ''
    if (bootstrap?.contest) {
      bootstrap.contest.exam_stage = payload.stage
      configStore.saveBootstrap(bootstrap)
    }
    if (currentStage === 'SEAT_REGISTRATION') {
      displacedNotice = ''
      await syncTimeAndBootstrap()
      return
    }
    if (currentStage === 'RUNNING') await ensureRecording()
    await syncGuardWithCurrentState()
    applyWindowModeForStage(currentStage)
    pushStateToRenderer()
  } else if (action === 'REGISTRATION_SEATS_UPDATED') {
    if (bootstrap) {
      bootstrap.registration_seats = payload as RegistrationSeatsSnapshot
      configStore.saveBootstrap(bootstrap)
    }
    pushStateToRenderer()
  } else if (action === 'SEAT_RELEASED') {
    const oldSeat = payload.seat_code || bootstrap?.seat_binding?.seat_code || ''
    displacedNotice = `机位 ${oldSeat} 已由另一台考试机登记，请重新选择机位。`
    if (bootstrap) {
      bootstrap.seat_binding = null
      configStore.saveBootstrap(bootstrap)
    }
    refreshCookieAudit?.()
    pushStateToRenderer()
  } else if (action === 'UNBIND_AND_LOCK') {
    if (bootstrap) {
      bootstrap.seat_binding = null
      configStore.saveBootstrap(bootstrap)
    }
    refreshCookieAudit?.()
    currentStage = 'PRE_LOCKED'
    await syncGuardWithCurrentState()
    applyWindowModeForStage(currentStage)
    pushStateToRenderer()
  } else if (action === 'HOT_TAKEOVER_SEAT') {
    const previousScope = getCookieAuditContext()?.scope
    if ((await syncTimeAndBootstrap()) && getCookieAuditContext()?.scope === previousScope) {
      cookieSessionState = null
      refreshCookieAudit?.(true)
      try {
        configStore.saveCookieSession(null)
      } catch {
        // Continue the seat takeover even if the audit cache is unavailable.
      }
    }
  } else if (action === 'UPDATE_NETWORK_POLICY') {
    // 全场策略按赛事范围推送，但本机房可能单独设置过策略：优先重新拉取启动信息，以服务器算出的本机房生效策略为准
    try {
      if ((await syncTimeAndBootstrap()) && bootstrap?.network_policy) {
        await syncGuardWithCurrentState()
        enforceActiveBrowserWhitelist()
        pushStateToRenderer()
        return '已按本机房生效策略更新'
      }
    } catch {
      /* 拉取失败时退回使用推送内容 */
    }
    const np = payload as NetworkPolicy
    if (bootstrap) {
      bootstrap.network_policy = np
      configStore.saveBootstrap(bootstrap)
    }
    await syncGuardWithCurrentState()
    enforceActiveBrowserWhitelist()
    pushStateToRenderer()
  } else if (action === 'REQUEST_LIVE_PUSH') {
    // 有人在看本机画面：在有效期内持续上传新分片（每次有人请求画面都会续期）
    await ensureRecording()
    hlsRecorder.startPush(pushTarget(), Number(payload.ttl_sec) || 90)
  } else if (action === 'START_STREAM_AND_BACKFILL') {
    // 事件录制：先上传事件前的缓存分片（回溯），同时持续推流到录制结束
    await ensureRecording()
    const recId = String(payload.recording_id || '')
    if (!recId) throw new Error('缺少录像编号')
    const fromMs = Date.parse(String(payload.backfill_from || '')) || Date.now() - 10 * 60 * 1000
    hlsRecorder.enqueueBackfill(pushTarget(), recId, fromMs - clockOffsetMs)
    hlsRecorder.startPush(pushTarget(), Number(payload.duration_sec) || 300)
  } else if (action === 'UPDATE_SECURITY_POLICY') {
    await syncTimeAndBootstrap()
  } else if (action === 'SHOW_BROADCAST') {
    activeBroadcast = {
      id: payload.id ? String(payload.id) : undefined,
      title: String(payload.title || '赛事通知'),
      content: String(payload.content || payload.message || ''),
      // 控制台两处入口的级别写法不同（info/warn/urgent 与 INFO/WARN/URGENT），统一为大写
      level: String(payload.level || 'info').toUpperCase()
    }
    reportBroadcastReceipt(activeBroadcast.id, 'delivered')
    pushStateToRenderer()
  } else if (action === 'LOCK_SCREEN') {
    proctorLock = { reason: String(payload.reason || '监考员正在核实情况，请稍候'), at: Date.now() }
    persistProctorLock()
    enforceProctorLockWindows()
    pushStateToRenderer()
    return '已锁屏（受控浏览器已隐藏）'
  } else if (action === 'UNLOCK_SCREEN') {
    proctorLock = null
    persistProctorLock()
    releaseProctorLockWindows()
    pushStateToRenderer()
    return '已解除锁屏'
  } else if (action === 'STAFF_MESSAGE' || action === 'SEND_MESSAGE') {
    if (action === 'STAFF_MESSAGE') deviceStatusRev++
    showProctorNotice(
      String(payload.title || '监考提醒'),
      String(payload.content || payload.message || ''),
      String(payload.level || 'info').toUpperCase()
    )
    return '已送达监考提醒'
  } else if (action === 'TICKET_UPDATE') {
    activeBroadcast = {
      title: String(payload.title || '求助进度'),
      content: String(payload.content || payload.message || ''),
      level: 'INFO'
    }
    deviceStatusRev++
    pushStateToRenderer()
    return `已显示求助进度：${String(payload.status || '')}`
  } else if (action === 'RELOAD_BOOTSTRAP') {
    // 扫码绑定 / 改绑后服务器要求重新拉取启动信息（机位、队伍以服务器为准）
    await syncTimeAndBootstrap()
    return '已重新读取机位信息'
  } else if (action === 'REFRESH_CONFIG' || action === 'EXTEND_TIME') {
    // 延时：重新拉取 bootstrap，服务端返回的 duration_sec 已包含全场延时与本机房延时
    await syncTimeAndBootstrap()
  } else if (action === 'UPDATE_STATEMENT_PDF' && typeof payload.statement_pdf_url === 'string') {
    if (bootstrap?.contest) {
      bootstrap.contest.statement_pdf_url = payload.statement_pdf_url
      configStore.saveBootstrap(bootstrap)
    }
    pushStateToRenderer()
  } else if (action === 'UPDATE_CLIENT_UI_CONFIG') {
    if (bootstrap) {
      bootstrap.client_ui_config = {
        show_avatar: payload.show_avatar !== false,
        show_qr: payload.show_qr !== false,
        show_contestant_info: payload.show_contestant_info !== false,
        enable_overview: Boolean(payload.enable_overview),
        enable_statements: Boolean(payload.enable_statements),
        enable_print: payload.enable_print !== false,
        enable_helpdesk: payload.enable_helpdesk !== false,
        default_home_url: typeof payload.default_home_url === 'string' ? payload.default_home_url.trim() : '',
        theme: payload.theme === 'dark' ? 'dark' : 'light'
      }
      configStore.saveBootstrap(bootstrap)
    }
    await syncGuardWithCurrentState()
    pushStateToRenderer()
  } else if (action === 'UPDATE_MAINTENANCE_PIN') {
    const sha = typeof payload.sha256 === 'string' ? payload.sha256.trim().toLowerCase() : ''
    if (sha) {
      latestAdminPin = null
      if (bootstrap) {
        delete bootstrap.client_admin_pin
        bootstrap.maintenance_pin_sha256 = sha
        configStore.saveBootstrap(bootstrap)
      }
    }
    return '已同步全局维护口令'
  } else if (action === 'START_SELF_LEARNING') {
    if (!learningCollector.isRecording()) {
      learningCollector.startRecording([os.homedir(), os.tmpdir()])
    }
    await syncGuardWithCurrentState()
    pushStateToRenderer()
    controlWS?.sendHelloNow()
    return '已开启本机环境学习'
  } else if (action === 'STOP_SELF_LEARNING') {
    const items = learningCollector.isRecording() ? await learningCollector.stopAndExport() : []
    const guardDomains = await guardIPC.drainLearnedDomains()
    const mihomoDomains = mihomoSupervisor.drainLearnedDomains()
    for (const dom of new Set([...guardDomains, ...mihomoDomains])) {
      items.push({
        category: 'WEB',
        fingerprint: dom,
        display_value: dom,
        signer_or_parent: 'guard_proxy_passthrough_capture',
        sha256: ''
      })
    }
    await syncGuardWithCurrentState()
    const activeCid = bootstrap?.contest?.id || contestId
    let uploaded = items.length
    if (activeCid && items.length > 0) {
      const res = await fetchJSON(`${serverBase}/api/v1/contests/${encodeURIComponent(activeCid)}/learning/samples`, 'POST', {
        room_id: bootstrap?.seat_binding?.room_id || '',
        client_id: machineIdentity.clientId,
        items
      })
      uploaded = Number(res?.merged ?? items.length)
    }
    pushStateToRenderer()
    controlWS?.sendHelloNow()
    return `已结束环境学习并上传 ${uploaded} 条样本`
  } else {
    // 未实现的指令必须如实回报失败，控制台回执才不会出现“假成功”（验收报告 B-01）
    throw new Error('考试机不支持此指令，请选择其他指令')
  }
}

function buildRendererState() {
  const free = isFreeMode()
  const rendererBootstrap = bootstrap && { ...bootstrap }
  if (rendererBootstrap) delete rendererBootstrap.client_admin_pin
  return {
    demo_mode: isDemoMode,
    free_mode: free,
    allow_window_controls: isDemoMode || free || currentStage === 'RUNNING',
    can_request_exit: !proctorLock,
    is_maximized: mainWindow && !mainWindow.isDestroyed() ? mainWindow.isMaximized() : false,
    client_id: machineIdentity.clientId,
    machine_fp: machineIdentity.machineFp,
    primary_ip: machineIdentity.primaryIp,
    primary_mac: machineIdentity.primaryMac,
    server_base: serverBase,
    current_stage: currentStage,
    calibrated_now_ms: Date.now() + clockOffsetMs,
    clock_offset_ms: clockOffsetMs,
    hls_url: hlsUrl,
    ws_connected: controlWS?.isConnected() || false,
    ws_last_error: controlWS?.getLastError() || { message: '', at: 0 },
    guard_status: getCombinedGuardStatus(),
    self_learning_active: learningCollector.isRecording(),
    active_broadcast: activeBroadcast,
    proctor_notice: proctorNotices[0] ?? null,
    displaced_notice: displacedNotice,
    device_status_rev: deviceStatusRev,
    stage_message: stageMessage,
    proctor_lock: proctorLock,
    bootstrap: rendererBootstrap
  }
}

function pushStateToRenderer(): void {
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.webContents.send('exam:state-updated', buildRendererState())
  }
}

function getAllowedUrlsForBrowser(): string[] {
  const envUrls = (process.env.XCPC_ALLOWED_URLS || '').split(',').map((s) => s.trim()).filter(Boolean)
  const policyUrls = bootstrap?.network_policy?.allowed_urls || []
  const homeUrl = (bootstrap?.client_ui_config?.default_home_url || '').trim()
  const homeUrls = /^https?:\/\//i.test(homeUrl) ? [homeUrl] : []
  return Array.from(new Set([...homeUrls, ...envUrls, ...policyUrls]))
}

function getAllowedDomainsForBrowser(): string[] {
  return effectiveNetworkPolicy()?.allowed_domains || []
}

function resolveBrowserEnforceMode(): BrowserEnforceMode {
  const raw = String(effectiveNetworkPolicy()?.enforce_mode || 'MANDATORY').trim().toUpperCase()
  if (raw === 'DISABLED') return 'DISABLED'
  if (raw === 'AUDIT_ONLY') return 'AUDIT_ONLY'
  return 'MANDATORY'
}

function normalizeConfiguredHomeUrl(raw?: string): string {
  const s = String(raw || '').trim()
  if (!s) return ''
  if (/^https?:\/\//i.test(s)) return s
  if (s.startsWith('/')) return `${serverBase}${s}`
  return `https://${s}`
}

function resolveDefaultHomeUrl(): string {
  const customHome = normalizeConfiguredHomeUrl(bootstrap?.client_ui_config?.default_home_url)
  if (customHome) return customHome
  const urls = bootstrap?.network_policy?.allowed_urls || []
  const domains = getAllowedDomainsForBrowser()
  if (urls.length > 0) return urls[0].replace(/\/\*$/, '/')
  if (domains.length > 0) return `https://${domains[0].replace(/^\*\./, '')}`
  return `${serverBase}/portal`
}

const activeBrowserGuards = new Set<SecureBrowserGuardHandle>()

function enforceActiveBrowserWhitelist(): void {
  for (const h of activeBrowserGuards) {
    try {
      h.enforceCurrentUrl()
    } catch {
      // ignore destroyed guest contents
    }
  }
}

function summarizeBlockedTarget(rawUrl: string): string {
  try {
    const u = new URL(rawUrl)
    const p = u.pathname && u.pathname !== '/' ? u.pathname : ''
    const shortPath = p.length > 32 ? `${p.slice(0, 32)}…` : p
    return `${u.host}${shortPath}`
  } catch {
    return String(rawUrl || '').slice(0, 64)
  }
}

function reportBlockedBrowserNavigation(url: string, reason: string, ev?: BlockedNavigationEvent): void {
  const mode = ev?.enforceMode || (resolveBrowserEnforceMode() === 'AUDIT_ONLY' ? 'AUDIT_ONLY' : 'MANDATORY')
  const blockedUrl = ev?.blockedUrl || url
  const fallbackUrl = ev?.fallbackUrl || ''
  const recoveredTo = ev?.recoveredTo || 'none'
  const shortTarget = summarizeBlockedTarget(blockedUrl)

  const title =
    mode === 'AUDIT_ONLY'
      ? `访问白名单外网页（仅记录）：${shortTarget}`
      : `访问白名单外网页已拦截：${shortTarget}`

  const message =
    mode === 'AUDIT_ONLY'
      ? `访问白名单外网页 ${blockedUrl}（仅记录模式，原因：${reason}）`
      : recoveredTo === 'previous' && fallbackUrl
        ? `尝试访问白名单外网页 ${blockedUrl}，已拦截并自动跳转回上一页 ${fallbackUrl}`
        : recoveredTo === 'home' && fallbackUrl
          ? `尝试访问白名单外网页 ${blockedUrl}，已拦截并自动跳转回默认主页 ${fallbackUrl}`
          : `尝试访问白名单外网页 ${blockedUrl}，已被浏览器白名单拦截（${reason}）`

  if (mode === 'MANDATORY' && fallbackUrl && mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.webContents.send('exam:navigation-blocked', {
      blocked_url: blockedUrl,
      fallback_url: fallbackUrl,
      recovered_to: recoveredTo,
      reason,
      message
    })
  }

  const nowIso = new Date(Date.now() + clockOffsetMs).toISOString()
  const ctx = getCookieAuditContext()
  const severity = mode === 'AUDIT_ONLY' ? 'WARN' : 'HIGH'
  const detail = {
    message,
    blocked_url: blockedUrl,
    fallback_url: fallbackUrl,
    recovered_to: recoveredTo,
    reason,
    enforce_mode: mode
  }
  const eventKey = `web_block_${createHash('sha256')
    .update(`${machineIdentity.clientId}|${blockedUrl}|${Math.floor(Date.now() / 2000)}`)
    .digest('hex')
    .slice(0, 24)}`

  const videoOffset = hlsRecorder.currentOffsetSec()
  configStore.appendOfflineEvent({
    event_key: eventKey,
    alert_type: 'BROWSER_POLICY_BLOCKED',
    severity,
    title,
    detail,
    video_offset_sec: videoOffset,
    observed_at: nowIso,
    observed_contest_id: ctx?.contestId || contestId,
    observed_team_id: ctx?.teamId || bootstrap?.seat_binding?.team_id || '',
    observed_seat_id: ctx?.seatId || bootstrap?.seat_binding?.seat_id || ''
  })

  if (deviceToken() && (contestId || ctx?.contestId)) {
    flushOfflineEvents().catch(() => {})
  } else {
    controlWS?.sendJSON({
      ver: 1,
      msg_id: eventKey,
      kind: 'EVENT',
      action: 'BROWSER_POLICY_BLOCKED',
      payload: {
        alert_type: 'BROWSER_POLICY_BLOCKED',
        severity,
        title,
        team_id: bootstrap?.seat_binding?.team_id || '',
        seat_code: bootstrap?.seat_binding?.seat_code || '',
        video_offset_sec: videoOffset,
        detail
      },
      ts: Date.now()
    })
  }
}

function registerGuardedWebContents(
  contents: WebContents,
  opts: { allowLocalFile: boolean; openNewWindowsInPlace?: boolean }
): void {
  const handle = attachSecureBrowserGuards(
    contents,
    () => ({
      serverBase,
      allowedPrefixes: getAllowedUrlsForBrowser(),
      allowedDomains: getAllowedDomainsForBrowser(),
      learningPassthrough: learningCollector.isRecording() || isFreeMode() || isDemoMode,
      enforceMode: resolveBrowserEnforceMode(),
      fallbackHomeUrl: resolveDefaultHomeUrl(),
      allowLocalFile: opts.allowLocalFile,
      openNewWindowsInPlace: opts.openNewWindowsInPlace,
      expectedOjUsername: bootstrap?.seat_binding?.oj_username || ''
    }),
    (url, reason, ev) => {
      reportBlockedBrowserNavigation(url, reason, ev)
    },
    (url) => {
      learningCollector.recordVisitedUrl(url)
    }
  )
  if (!opts.allowLocalFile) {
    activeBrowserGuards.add(handle)
    contents.once('destroyed', () => {
      activeBrowserGuards.delete(handle)
    })
  }
}

function resolveAppIconPath(): string | undefined {
  const candidates =
    process.platform === 'win32'
      ? [
          path.join(__dirname, '../../build/icon.ico'),
          path.join(__dirname, '../../build/icon.png')
        ]
      : [path.join(__dirname, '../../build/icon.png')]
  for (const p of candidates) {
    if (fs.existsSync(p)) return p
  }
  return undefined
}

function attachPageEditMenu(contents: WebContents): void {
  contents.on('context-menu', (_event, { editFlags, isEditable, frame, menuSourceType }) => {
    if (!isEditable && !editFlags.canCopy && !editFlags.canSelectAll) return

    const edit = (action: 'cut' | 'copy' | 'paste' | 'selectAll') => () => {
      if (!contents.isDestroyed()) contents[action]()
    }
    const menu = Menu.buildFromTemplate([
      { label: '剪切', enabled: editFlags.canCut, visible: isEditable, click: edit('cut') },
      { label: '复制', enabled: editFlags.canCopy, click: edit('copy') },
      { label: '粘贴', enabled: editFlags.canPaste, visible: isEditable, click: edit('paste') },
      { label: '全选', enabled: editFlags.canSelectAll, click: edit('selectAll') }
    ])
    const owner = BrowserWindow.fromWebContents(contents.hostWebContents ?? contents)
    menu.popup({ window: owner ?? undefined, frame: frame ?? undefined, sourceType: menuSourceType })
  })
}

function attachDomIdentityAudit(contents: WebContents): void {
  if (isDemoMode) return
  let timer: ReturnType<typeof setTimeout> | null = null
  const scheduleCheck = () => {
    if (timer) clearTimeout(timer)
    timer = setTimeout(async () => {
      try {
        if (contents.isDestroyed() || learningCollector.isRecording() || isFreeMode() || currentStage === 'SEAT_REGISTRATION') return
        const context = getCookieAuditContext()
        const sb = bootstrap?.seat_binding
        const domCfg = bootstrap?.network_policy?.dom_check
        if (!context || !sb?.team_id || domCfg?.enabled === false) return
        const liveUrl = contents.getURL()
        if (!/^https?:\/\//i.test(liveUrl)) return
        if (liveUrl.startsWith(serverBase) && !getAllowedUrlsForBrowser().some((u) => u.startsWith(serverBase))) return

        const script = buildDomExtractionScript(domCfg?.selectors)
        const candidates = await contents.executeJavaScript(script, true)
        if (!Array.isArray(candidates) || candidates.length === 0) return
        const decision = evaluateDomIdentityMatch(sb, domCfg, candidates)
        if (!decision.mismatch) return

        const dedupKey = `${context.scope}|${decision.observedText.toLowerCase()}`
        if (reportedDomMismatches.has(dedupKey)) return
        reportedDomMismatches.add(dedupKey)

        const observedAt = clockCalibrated ? new Date(Date.now() + clockOffsetMs).toISOString() : new Date().toISOString()
        configStore.appendOfflineEvent({
          event_key: `dom_mismatch_${createHash('sha256').update(dedupKey).digest('hex').slice(0, 24)}`,
          alert_type: 'ACCOUNT_MISMATCH',
          severity: 'HIGH',
          title: '网页登录账号与机位绑定选手不符',
          detail: {
            message: `页面检测到登录元素「${decision.observedText}」（${decision.selector}），与机位绑定选手「${sb.contestant_name || sb.team_name || sb.oj_username}」不一致`,
            observed_account: decision.observedText,
            selector: decision.selector,
            expected_oj_username: sb.oj_username || '',
            expected_name: sb.contestant_name || '',
            expected_team: sb.team_name || '',
            url: liveUrl
          },
          video_offset_sec: hlsRecorder.currentOffsetSec(),
          observed_at: observedAt,
          observed_contest_id: context.contestId,
          observed_team_id: context.teamId,
          observed_seat_id: context.seatId
        })
        flushOfflineEvents().catch(() => {})
      } catch {
        // Never interrupt exam page on DOM scrape failure
      }
    }, 900)
  }
  contents.on('did-stop-loading', scheduleCheck)
  contents.on('did-navigate-in-page', scheduleCheck)
}

function attachLocalSettingsShortcut(contents: WebContents): void {
  contents.on('before-input-event', (event, input) => {
    if (input.type !== 'keyDown' || !input.control || !input.alt || input.shift || input.meta) return
    if (input.code !== 'KeyS' && input.key.toLowerCase() !== 's') return
    event.preventDefault()
    if (input.isAutoRepeat || proctorLock || !mainWindow || mainWindow.isDestroyed()) return

    if (contents === contestBrowserWindow?.webContents) {
      if (mainWindow.isMinimized()) mainWindow.restore()
      mainWindow.show()
      mainWindow.focus()
    }
    mainWindow.webContents.send('exam:request-local-settings')
  })
}

function openControlledContestBrowser(targetUrl?: string): void {
  if (proctorLock) return // 锁屏期间不允许打开受控浏览器
  const allowedUrls = getAllowedUrlsForBrowser()
  const allowedDomains = getAllowedDomainsForBrowser()
  const initialUrl =
    (targetUrl && targetUrl.trim()) ||
    allowedUrls[0] ||
    (allowedDomains[0] ? `https://${allowedDomains[0].replace(/^\*\./, '')}` : serverBase)

  if (contestBrowserWindow && !contestBrowserWindow.isDestroyed()) {
    contestBrowserWindow.focus()
    if (targetUrl) contestBrowserWindow.loadURL(targetUrl).catch(() => {})
    return
  }

  contestBrowserWindow = new BrowserWindow({
    width: 1180,
    height: 760,
    title: 'UAC 考试客户端 · 受控浏览器',
    icon: resolveAppIconPath(),
    webPreferences: {
      partition: EXAM_SESSION_PARTITION,
      contextIsolation: true,
      nodeIntegration: false,
      devTools: false
    }
  })

  attachPageEditMenu(contestBrowserWindow.webContents)
  attachLocalSettingsShortcut(contestBrowserWindow.webContents)
  attachDomIdentityAudit(contestBrowserWindow.webContents)
  registerGuardedWebContents(contestBrowserWindow.webContents, {
    allowLocalFile: false,
    openNewWindowsInPlace: true
  })

  contestBrowserWindow.on('closed', () => {
    contestBrowserWindow = null
  })
  contestBrowserWindow.loadURL(initialUrl).catch(() => {})
}

const GRACEFUL_EXIT_CODE = 42
let launcherPid = Number(process.env.XCPC_LAUNCHER_PID || 0) || 0
const launcherExe = (process.env.XCPC_LAUNCHER_EXE || '').trim()
const launcherArgs: string[] = (() => {
  try {
    const parsed = JSON.parse(process.env.XCPC_LAUNCHER_ARGS_JSON || '[]')
    return Array.isArray(parsed) ? parsed.map(String) : []
  } catch {
    return []
  }
})()
const exitMarkerPath = (process.env.XCPC_EXIT_MARKER_PATH || '').trim()
let launcherWatchdogTimer: ReturnType<typeof setInterval> | null = null

function getCookieAuditContext() {
  if (bootstrap?.local_server_base !== serverBase || (contestId && bootstrap.contest.id !== contestId)) return null
  const cid = bootstrap.contest.id
  const seatId = bootstrap.seat_binding?.seat_id || ''
  const teamId = bootstrap.seat_binding?.team_id || ''
  const scope = JSON.stringify([serverBase, machineIdentity.clientId, cid, seatId, teamId])
  return { scope, contestId: cid, seatId, teamId }
}

function isPidRunning(pid: number): boolean {
  if (!pid || pid <= 0) return false
  try {
    process.kill(pid, 0)
    return true
  } catch (e: any) {
    return e?.code === 'EPERM'
  }
}

function startLauncherWatchdog(): void {
  if (isDemoMode || !launcherExe || launcherPid <= 0) return
  if (launcherWatchdogTimer) clearInterval(launcherWatchdogTimer)
  launcherWatchdogTimer = setInterval(() => {
    if (allowQuit || launcherPid <= 0) return
    if (!isPidRunning(launcherPid)) {
      try {
        const child = spawn(launcherExe, [...launcherArgs, '--attach-pid', String(process.pid)], {
          detached: true,
          stdio: 'ignore',
          windowsHide: true
        })
        child.unref()
        if (child.pid && child.pid > 0) {
          launcherPid = child.pid
        }
      } catch {
        // Ignore transient spawn errors; next tick will retry
      }
    }
  }, 2500)
}

function initPersistentCookieAudit(): void {
  if (isDemoMode) return
  try {
    const examSession = session.fromPartition(EXAM_SESSION_PARTITION)
    let auditDebounce: ReturnType<typeof setTimeout> | undefined
    let auditRevision = 0
    let lastScope: string | undefined

    const scheduleAudit = (delayMs: number) => {
      const context = getCookieAuditContext()
      const revision = ++auditRevision
      clearTimeout(auditDebounce)
      if (!context) return
      const observedAt = clockCalibrated ? new Date(Date.now() + clockOffsetMs).toISOString() : ''
      const videoOffsetSec = hlsRecorder.currentOffsetSec()
      auditDebounce = setTimeout(async () => {
        try {
          const cookies = await examSession.cookies.get({})
          if (revision !== auditRevision || getCookieAuditContext()?.scope !== context.scope) return
          const { state, event } = observeCookieSession(cookies, context.scope, cookieSessionState)
          if (event) {
            configStore.appendOfflineEvent({
              ...event,
              video_offset_sec: videoOffsetSec,
              observed_at: observedAt,
              observed_team_id: context.teamId,
              observed_seat_id: context.seatId,
              observed_contest_id: context.contestId
            })
            flushOfflineEvents().catch(() => {})
          }
          if (state !== cookieSessionState) {
            cookieSessionState = state
            configStore.saveCookieSession(state)
          }
        } catch {
          // Cookie audit failures must not interrupt the exam.
        }
      }, delayMs)
    }

    examSession.cookies.on('changed', (_event, cookie) => {
      if (isAuthOrSessionCookie(cookie)) scheduleAudit(1200)
    })

    refreshCookieAudit = (force = false) => {
      const scope = getCookieAuditContext()?.scope
      if (!force && scope === lastScope) return
      lastScope = scope
      scheduleAudit(0)
    }
    refreshCookieAudit()
  } catch {
    // Non-fatal
  }
}

async function performGracefulExamExit(): Promise<void> {
  allowQuit = true
  if (launcherWatchdogTimer) {
    clearInterval(launcherWatchdogTimer)
    launcherWatchdogTimer = null
  }
  try {
    await session.fromPartition(EXAM_SESSION_PARTITION).setProxy({ mode: 'system' })
    await session.fromPartition(EXAM_SESSION_PARTITION).cookies.flushStore()
  } catch {
    // Ignore cookie/proxy flush errors on exit
  }
  try {
    await mihomoSupervisor.stopAndRestore()
  } catch {
    // Ignore
  }
  try {
    await guardIPC.restore()
  } catch {
    // Ignore
  }
  if (guardChild) {
    try {
      guardChild.kill()
    } catch {
      // Ignore
    }
    guardChild = null
  }
  if (exitMarkerPath) {
    try {
      fs.mkdirSync(path.dirname(exitMarkerPath), { recursive: true })
      fs.writeFileSync(exitMarkerPath, `graceful_exit:${Date.now()}\n`, 'utf8')
    } catch {
      // Fallback relies on exit code 42
    }
  }
  app.exit(GRACEFUL_EXIT_CODE)
}

function registerIpcHandlers(): void {
  ipcMain.handle('exam:get-state', () => buildRendererState())
  ipcMain.handle('exam:verify-admin-pin', (_ev, pin: unknown) => verifyExamAdminPin(pin))

  ipcMain.handle('exam:quit-demo', async () => {
    await performGracefulExamExit()
    return { ok: true }
  })

  ipcMain.handle('exam:confirm-quit', async () => {
    if (proctorLock && !isDemoMode) {
      return { ok: false, error: '监考锁屏期间不允许退出考试' }
    }
    await performGracefulExamExit()
    return { ok: true }
  })

  ipcMain.handle('exam:win-minimize', () => {
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.minimize()
    }
    return { ok: true }
  })

  ipcMain.handle('exam:win-toggle-maximize', () => {
    if (mainWindow && !mainWindow.isDestroyed()) {
      if (mainWindow.isMaximized()) {
        mainWindow.unmaximize()
      } else {
        mainWindow.maximize()
      }
      pushStateToRenderer()
    }
    return { maximized: mainWindow?.isMaximized?.() || false }
  })

  ipcMain.handle('exam:set-modal-open', () => {
    return { ok: true }
  })

  ipcMain.handle('exam:demo-set-stage', (_ev: unknown, stage: string) => {
    if (!isDemoMode) return buildRendererState()
    currentStage = stage
    if (!bootstrap) {
      const startIso = new Date(Date.now() + 15 * 60 * 1000).toISOString()
      bootstrap = {
        offline_continuity_invariant: true,
        server_time_ms: Date.now(),
        ntp_udp_addr: '127.0.0.1:1123',
        contest: {
          id: contestId,
          name: '2026 XCPC 赛事演示',
          exam_mode: 'offline_ide',
          control_mode: 'AUTO',
          start_time: startIso,
          duration_sec: 14400,
          freeze_duration_sec: 3600,
          exam_stage: stage,
          banner_url: '',
          statement_pdf_url: '',
          notice_markdown: '1. 当前为安全演示模式，不会锁定桌面或防火墙。\n2. 随时可按 Ctrl+Shift+Q、Alt+F4 或点击右上角退出按钮关闭客户端。',
          verify_fields: ['student_no', 'name']
        },
        seat_binding: {
          seat_id: 'seat_302_001',
          seat_code: '302-001',
          room_id: 'room_302',
          room_name: '实训楼 302 机房',
          team_id: 'T001',
          team_name: '星辰大海队',
          exam_no: '20260302001',
          student_no: '2025010101',
          contestant_name: '张三',
          gender: '男',
          organization: '浙江育英职业技术学院',
          class_name: '25信安1班',
          checkin_stage: stage,
          oj_username: 'team_demo_001'
        },
        device_screen_qr: 'XCPC1:DEV:DEMO:pc_demo:0000:12345678',
        security_policy: { contest_id: contestId, room_id: 'room_302', rules: [] },
        registration_seats: {
          contest_id: contestId,
          total: 16,
          bound_count: 2,
          unbound: Array.from({ length: 14 }, (_, i) => ({
            seat_id: `seat_302_${String(i + 3).padStart(3, '0')}`,
            seat_code: `302-${String(i + 3).padStart(3, '0')}`,
            room_id: 'room_302',
            room_name: '实训楼 302 机房',
            is_bound: false,
            team_name: `演示队伍 #${i + 3}`,
            organization: '参赛院校',
            class_name: '25计科'
          })),
          bound: [
            { seat_id: 'seat_302_001', seat_code: '302-001', room_id: 'room_302', room_name: '实训楼 302 机房', is_bound: true, device_id: 'pc_demo_01', team_name: '演示代表队 (星辰大海)', organization: '浙江育英职业技术学院' },
            { seat_id: 'seat_302_002', seat_code: '302-002', room_id: 'room_302', room_name: '实训楼 302 机房', is_bound: true, device_id: 'pc_demo_02', team_name: 'AC自动机', organization: '杭州电子科技大学' }
          ]
        }
      }
    }
    if (stage === 'SEAT_REGISTRATION' && bootstrap) {
      bootstrap.seat_binding = null
    }
    pushStateToRenderer()
    return buildRendererState()
  })

  ipcMain.handle('exam:refresh-bootstrap', async () => {
    await syncTimeAndBootstrap()
    return buildRendererState()
  })

  ipcMain.handle('exam:dismiss-broadcast', () => {
    reportBroadcastReceipt(activeBroadcast?.id, 'acked')
    activeBroadcast = null
    pushStateToRenderer()
    return buildRendererState()
  })

  ipcMain.handle('exam:ack-proctor-notice', (_ev, id: number) => {
    if (!proctorLock && proctorNotices[0]?.id === id) {
      proctorNotices.shift()
      pushStateToRenderer()
    }
  })

  ipcMain.handle('exam:claim-registration-seat', async (_ev: unknown, seatId: string) => {
    const activeCid = bootstrap?.contest?.id || contestId
    const res = await fetchJSON(`${serverBase}/api/v1/contests/${activeCid}/registration/claim`, 'POST', {
      seat_id: seatId,
      client_id: machineIdentity.clientId,
      device_id: machineIdentity.clientId,
      machine_fp: machineIdentity.machineFp,
      mac: machineIdentity.primaryMac,
      ip: machineIdentity.primaryIp,
      subnet: machineIdentity.subnetCidr
    })
    displacedNotice = ''
    await syncTimeAndBootstrap()
    controlWS?.sendHelloNow()
    return { claim: res, state: buildRendererState() }
  })

  ipcMain.handle('exam:open-contest-browser', (_ev: unknown, url?: string) => {
    openControlledContestBrowser(url)
    return { ok: true }
  })

  ipcMain.handle('exam:advance-checkin', async (_ev: unknown, targetStage: string, verifyInputs: Record<string, string>) => {
    const teamId = bootstrap?.seat_binding?.team_id || ''
    let nextStage = targetStage
    if (teamId) {
      const res = await fetchJSON(`${serverBase}/api/v1/contests/${contestId}/checkin/advance`, 'POST', {
        team_id: teamId,
        target_stage: targetStage,
        verify_inputs: verifyInputs,
        client_id: machineIdentity.clientId
      })
      if (res?.checkin_stage) {
        nextStage = res.checkin_stage
      }
    }
    if (checkinRank(nextStage) >= 0) localCheckinProgress = nextStage
    currentStage = configStore.resolveResilientStage(nextStage, bootstrap, Date.now())
    if (currentStage === 'RUNNING') await ensureRecording()
    await syncGuardWithCurrentState()
    applyWindowModeForStage(currentStage)
    pushStateToRenderer()
    return buildRendererState()
  })

  ipcMain.handle('exam:submit-print', async (_ev: unknown, payload: { filename: string; language: string; source_code: string }) => {
    const teamId = bootstrap?.seat_binding?.team_id || ''
    return fetchJSON(`${serverBase}/api/v1/contests/${contestId}/prints`, 'POST', {
      team_id: teamId,
      client_id: machineIdentity.clientId,
      ...payload
    })
  })

  // 打印配额 / 已用页数 / 打印任务状态 / 本机未结束的求助，以服务器为准
  ipcMain.handle('exam:device-status', async () => {
    const cid = bootstrap?.contest?.id || contestId
    if (!cid) return null
    return fetchJSON(`${serverBase}/api/v1/contests/${encodeURIComponent(cid)}/device-status?client_id=${encodeURIComponent(machineIdentity.clientId)}`)
  })

  ipcMain.handle('exam:cancel-help', async (_ev: unknown, ticketId: string) => {
    const cid = bootstrap?.contest?.id || contestId
    return fetchJSON(
      `${serverBase}/api/v1/contests/${encodeURIComponent(cid)}/helpdesk/${encodeURIComponent(String(ticketId || ''))}/cancel?client_id=${encodeURIComponent(machineIdentity.clientId)}`,
      'POST',
      {}
    )
  })

  ipcMain.handle('exam:helpdesk', async (_ev: unknown, payload: { category: string; message: string }) => {
    return fetchJSON(`${serverBase}/api/v1/contests/${contestId}/helpdesk`, 'POST', {
      room_id: bootstrap?.seat_binding?.room_id || '',
      seat_code: bootstrap?.seat_binding?.seat_code || '',
      team_id: bootstrap?.seat_binding?.team_id || '',
      device_id: machineIdentity.clientId,
      ...payload
    })
  })
}

app.whenReady().then(async () => {
  if (!process.env.XCPC_CLIENT_ID) {
    machineIdentity = await resolveLabMachineIdentity(serverBase)
  }
  await mihomoSupervisor.start()
  await ensureGuardServiceRunning()
  initPersistentCookieAudit()
  startLauncherWatchdog()
  registerIpcHandlers()
  mainWindow = new BrowserWindow({
    width: 1360,
    height: 860,
    minWidth: 1024,
    minHeight: 680,
    title: isDemoMode ? 'UAC 考试客户端 [安全演示模式]' : 'UAC 考试客户端',
    icon: resolveAppIconPath(),
    frame: false,
    alwaysOnTop: false,
    resizable: true,
    minimizable: true,
    maximizable: true,
    webPreferences: {
      preload: path.join(__dirname, '../preload/index.js'),
      contextIsolation: true,
      nodeIntegration: false,
      webviewTag: true,
      devTools: isDemoMode
    }
  })

  // Intercept OS close (Alt+F4 / taskbar close):
  // - In FREE mode / Demo mode / RUNNING: show 2nd-step confirmation dialog
  // - In normal-mode lock screens: ignore close attempts
  // 锁屏期间不允许最小化或切走
  mainWindow.on('minimize', () => {
    if (proctorLock) setTimeout(enforceProctorLockWindows, 50)
  })
  mainWindow.on('blur', () => {
    if (proctorLock && !isDemoMode) setTimeout(enforceProctorLockWindows, 200)
  })
  mainWindow.on('close', (e: { preventDefault: () => void }) => {
    if (!allowQuit) {
      e.preventDefault()
      if (proctorLock && !isDemoMode) {
        enforceProctorLockWindows()
        return
      }
      if (mainWindow && !mainWindow.isDestroyed()) {
        mainWindow.webContents.send('exam:request-exit-confirm')
      }
    }
  })
  mainWindow.on('maximize', () => pushStateToRenderer())
  mainWindow.on('unmaximize', () => pushStateToRenderer())

  restoreProctorLock()
  mainWindow.webContents.once('did-finish-load', () => {
    if (proctorLock) enforceProctorLockWindows()
    else if (currentStage === 'SEAT_REGISTRATION') scheduleRegistrationFocusBurst()
  })

  // Configure navigation and editing for the embedded contest website.
  app.on('web-contents-created', (_ev, contents) => {
    if (contents.getType() === 'webview') {
      attachPageEditMenu(contents)
      attachLocalSettingsShortcut(contents)
      attachDomIdentityAudit(contents)
      registerGuardedWebContents(contents, {
        allowLocalFile: false,
        openNewWindowsInPlace: true
      })
    }
  })

  if (isDemoMode) {
    globalShortcut.register('CommandOrControl+Shift+Q', () => {
      allowQuit = true
      app.quit()
    })
  }

  attachPageEditMenu(mainWindow.webContents)
  attachLocalSettingsShortcut(mainWindow.webContents)
  registerGuardedWebContents(mainWindow.webContents, {
    allowLocalFile: true
  })

  controlWS = new ControlWSClient({
    serverBase,
    getHelloPayload: () => ({
      client_id: machineIdentity.clientId,
      client_type: 'exam',
      name: `考场终端 (${os.hostname()})`,
      machine_fp: machineIdentity.machineFp,
      subnet_cidr: machineIdentity.subnetCidr,
      contest_id: contestId,
      room_id: bootstrap?.seat_binding?.room_id || '',
      seat_id: bootstrap?.seat_binding?.seat_id || '',
      ip_addr: machineIdentity.primaryIp,
      hls_stream_url: hlsUrl,
      version: app.getVersion(),
      telemetry: (() => {
        const gs = getCombinedGuardStatus()
        return {
          stage: currentStage,
          firewall_enforced: gs.enforced,
          firewall_backend: gs.backend,
          firewall_apply_failed: gs.apply_failed,
          network_policy_version: gs.policy_version,
          network_blocked_count: gs.blocked,
          self_learning_active: learningCollector.isRecording(),
          video: hlsRecorder.healthStats()
        }
      })()
    }),
    getTelemetryPayload: () => {
      const gs = getCombinedGuardStatus()
      return {
        client_id: machineIdentity.clientId,
        contest_id: contestId,
        stage: currentStage,
        hls_stream_url: hlsUrl,
        firewall_enforced: gs.enforced,
        firewall_backend: gs.backend,
        firewall_apply_failed: gs.apply_failed,
        network_policy_version: gs.policy_version,
        network_blocked_count: gs.blocked,
        tamper_heals: gs.tamper_heals,
        self_learning_active: learningCollector.isRecording(),
        video: hlsRecorder.healthStats()
      }
    },
    onCommand: handleControlCommand,
    onConnectionChange: (connected: boolean) => {
      pushStateToRenderer()
      if (connected) flushPendingRestartReceipt()
    }
  })
  controlWS.start()

  runtimeMonitor = new RuntimeProctorMonitor(
    () => ({
      active: currentStage === 'RUNNING',
      learningActive: learningCollector.isRecording(),
      rules: bootstrap?.security_policy?.rules || [],
      videoOffsetSec: hlsRecorder.currentOffsetSec()
    }),
    (alert) => {
      configStore.appendOfflineEvent({ ...alert })
      flushOfflineAndGuardAlerts().catch(() => {})
    }
  )
  runtimeMonitor.start(6000)

  const indexHtml = path.join(__dirname, '../../dist-renderer/index.html')
  await mainWindow.loadFile(indexHtml)
  await syncTimeAndBootstrap()
  if (isDemoMode && !bootstrap) {
    // Seed rich local demo data if central server is not running
    currentStage = 'PRE_LOCKED'
    const startIso = new Date(Date.now() + 15 * 60 * 1000).toISOString()
    bootstrap = {
      offline_continuity_invariant: true,
      server_time_ms: Date.now(),
      ntp_udp_addr: '127.0.0.1:1123',
      contest: {
        id: contestId,
        name: '2026 XCPC 赛事演示',
        exam_mode: 'offline_ide',
        control_mode: 'AUTO',
        start_time: startIso,
        duration_sec: 14400,
        freeze_duration_sec: 3600,
        exam_stage: 'PRE_LOCKED',
        banner_url: '',
        statement_pdf_url: '',
        notice_markdown: '1. 当前为安全演示模式，窗口可随时关闭，不锁屏不锁防火墙。\n2. 按 Ctrl+Shift+Q、Alt+F4 或点击右上角【退出客户端】即可安全退出。',
        verify_fields: ['student_no', 'name']
      },
      seat_binding: {
        seat_id: 'seat_302_001',
        seat_code: '302-001',
        room_id: 'room_302',
        room_name: '实训楼 302 机房',
        team_id: 'T001',
        team_name: '星辰大海队',
        exam_no: '20260302001',
        student_no: '2025010101',
        contestant_name: '张三',
        gender: '男',
        organization: '浙江育英职业技术学院',
        class_name: '25信安1班',
        checkin_stage: 'PRE_LOCKED',
        oj_username: 'team_demo_001'
      },
      device_screen_qr: 'XCPC1:DEV:DEMO:pc_demo:0000:12345678',
      security_policy: { contest_id: contestId, room_id: 'room_302', rules: [] },
      registration_seats: {
        contest_id: contestId,
        total: 16,
        bound_count: 2,
        unbound: Array.from({ length: 14 }, (_, i) => ({
          seat_id: `seat_302_${String(i + 3).padStart(3, '0')}`,
          seat_code: `302-${String(i + 3).padStart(3, '0')}`,
          room_id: 'room_302',
          room_name: '实训楼 302 机房',
          is_bound: false,
          team_name: `演示队伍 #${i + 3}`,
          organization: '参赛院校',
          class_name: '25计科'
        })),
        bound: [
          { seat_id: 'seat_302_001', seat_code: '302-001', room_id: 'room_302', room_name: '实训楼 302 机房', is_bound: true, device_id: 'pc_demo_01', team_name: '演示代表队 (星辰大海)', organization: '浙江育英职业技术学院' },
          { seat_id: 'seat_302_002', seat_code: '302-002', room_id: 'room_302', room_name: '实训楼 302 机房', is_bound: true, device_id: 'pc_demo_02', team_name: 'AC自动机', organization: '杭州电子科技大学' }
        ]
      }
    }
    pushStateToRenderer()
  }

  // 1-second local auto-inference tick: in AUTO mode, unlocks the exact second countdown hits 0 (even offline!)
  setInterval(() => {
    if (!bootstrap) return
    const inferred = configStore.resolveResilientStage(currentStage, bootstrap, Date.now())
    if (inferred !== currentStage) {
      currentStage = inferred
      if (currentStage === 'RUNNING') ensureRecording().catch(() => {})
      syncGuardWithCurrentState().catch(() => {})
      applyWindowModeForStage(currentStage)
      pushStateToRenderer()
    }
  }, 1000)

  setInterval(() => {
    syncTimeAndBootstrap().catch(() => {})
  }, 8000)
})

app.on('before-quit', () => {
  runtimeMonitor?.stop()
  controlWS?.stop()
  hlsRecorder.stop()
  mihomoSupervisor.stopAndRestore().catch(() => {})
  guardIPC.restore().catch(() => {})
  if (guardChild) {
    try { guardChild.kill() } catch { /* ignore */ }
    guardChild = null
  }
})
