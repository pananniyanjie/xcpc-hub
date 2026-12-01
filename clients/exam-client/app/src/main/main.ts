import * as http from 'node:http'
import * as https from 'node:https'
import * as os from 'node:os'
import * as path from 'node:path'
import { BootstrapBundle, LocalConfigStore, NetworkPolicy, RegistrationSeatsSnapshot } from './local_config_store'
import { EdgeHLSRecorder } from './hls_recorder'
import { EnvironmentBaselineCollector } from './self_learning'
import { LabMachineIdentity, resolveLabMachineIdentity } from './machine_identity'
import { attachSecureBrowserGuards } from './secure_browser'
import { GuardIPCClient } from './guard_ipc'
import { ControlWSClient, ControlWSCommand } from './control_ws_client'
import { RuntimeProctorMonitor } from './runtime_monitor'

declare const require: NodeRequire
const { app, BrowserWindow, ipcMain, screen } = require('electron')

// OMS-inspired GPU software rendering fallback for legacy university computer labs
if (process.argv.includes('--software-gpu') || process.env.XCPC_SOFTWARE_GPU === '1') {
  app.disableHardwareAcceleration()
}

const serverBase = process.env.XCPC_SERVER_URL || 'http://127.0.0.1:8080'
const contestId = process.env.XCPC_CONTEST_ID || 'yuying2026'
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
const guardIPC = new GuardIPCClient()

let mainWindow: any = null
let contestBrowserWindow: any = null
let controlWS: ControlWSClient | null = null
let runtimeMonitor: RuntimeProctorMonitor | null = null

let currentStage = 'PRE_LOCKED'
let clockOffsetMs = 0
let bootstrap: BootstrapBundle | null = configStore.loadBootstrap()
let activeBroadcast: { title: string; content: string; level: string } | null = null
let displacedNotice = ''
let hlsUrl = ''

function applyWindowModeForStage(stage: string): void {
  if (!mainWindow || mainWindow.isDestroyed()) return
  const primary = screen.getPrimaryDisplay()
  if (stage === 'RUNNING' && bootstrap?.contest.exam_mode === 'offline_ide') {
    // Floating top status bar allowing local VSCode / CLion / Dev-C++ usage
    mainWindow.setKiosk(false)
    mainWindow.setFullScreen(false)
    mainWindow.setAlwaysOnTop(true, 'screen-saver')
    mainWindow.setBounds({ x: 0, y: 0, width: primary.workAreaSize.width, height: 56 })
  } else {
    // Full-screen lock / SEAT_REGISTRATION / check-in / countdown / web-locked / ended state
    mainWindow.setAlwaysOnTop(true, 'screen-saver')
    mainWindow.setFullScreen(true)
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
          ...(payload ? { 'Content-Length': Buffer.byteLength(payload) } : {})
        }
      },
      (res) => {
        let raw = ''
        res.on('data', (chunk) => (raw += chunk))
        res.on('end', () => {
          try {
            const parsed = JSON.parse(raw)
            if (res.statusCode && res.statusCode >= 400) {
              reject(new Error(parsed.error || `HTTP ${res.statusCode}`))
            } else {
              resolve(parsed)
            }
          } catch (e) {
            reject(e)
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

async function flushOfflineAndGuardAlerts(): Promise<void> {
  try {
    const guardEvs = await guardIPC.drainAuditEvents()
    for (const ev of guardEvs) {
      configStore.appendOfflineEvent({
        alert_type: ev.type || 'NETWORK_POLICY_BLOCKED',
        severity: 'HIGH',
        detail: `${ev.target || ''} (${ev.reason || 'blocked'})`,
        video_offset_sec: hlsRecorder.currentOffsetSec()
      })
    }
    const queued = configStore.drainOfflineEvents()
    if (queued.length === 0) return
    await fetchJSON(`${serverBase}/api/v1/contests/${contestId}/proctor/offline-flush`, 'POST', {
      device_id: machineIdentity.clientId,
      room_id: bootstrap?.seat_binding?.room_id || '',
      seat_code: bootstrap?.seat_binding?.seat_code || '',
      team_id: bootstrap?.seat_binding?.team_id || '',
      events: queued.map((e) => ({
        alert_type: String(e.alert_type || e.type || 'CLIENT_EVENT'),
        severity: String(e.severity || 'MEDIUM'),
        detail: String(e.detail || e.url || e.reason || ''),
        video_offset_sec: Number(e.video_offset_sec || 0)
      }))
    })
  } catch {
    // Keep silent if server is temporarily unreachable
  }
}

async function syncGuardWithCurrentState(): Promise<void> {
  await guardIPC.syncHub(serverBase)
  await guardIPC.syncStage(currentStage)
  const hlsPort = hlsRecorder.getListenPort()
  if (hlsPort > 0) {
    await guardIPC.syncHlsPort(hlsPort)
  }
  if (bootstrap?.network_policy) {
    await guardIPC.syncNetworkPolicy(bootstrap.network_policy)
  }
}

async function syncTimeAndBootstrap(): Promise<void> {
  try {
    const t0 = Date.now()
    const timeRes = await fetchJSON(`${serverBase}/api/v1/time`)
    const rttHalf = Math.round((Date.now() - t0) / 2)
    clockOffsetMs = Number(timeRes.server_time_ms) - (t0 + rttHalf)

    const q = new URLSearchParams({
      client_id: machineIdentity.clientId,
      machine_fp: machineIdentity.machineFp,
      mac: machineIdentity.primaryMac,
      ip: machineIdentity.primaryIp,
      subnet: machineIdentity.subnetCidr
    })
    const b = (await fetchJSON(
      `${serverBase}/api/v1/contests/${contestId}/client-bootstrap?${q.toString()}`
    )) as BootstrapBundle
    b.local_clock_offset_ms = clockOffsetMs
    bootstrap = b
    configStore.saveBootstrap(b)

    if (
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

    if (currentStage === 'RUNNING' && !hlsUrl) {
      const started = await hlsRecorder.start(5, machineIdentity.primaryIp || '127.0.0.1')
      hlsUrl = started.hlsUrl
      await guardIPC.syncHlsPort(started.listenPort)
      controlWS?.sendHelloNow()
    }

    await syncGuardWithCurrentState()
    await flushOfflineAndGuardAlerts()
  } catch {
    // Offline-first continuity invariant: NEVER lock or interrupt an active exam if server crashes!
    currentStage = configStore.resolveResilientStage(currentStage, bootstrap, Date.now())
  }
  applyWindowModeForStage(currentStage)
  pushStateToRenderer()
}

async function handleControlCommand(cmd: ControlWSCommand): Promise<void> {
  const action = cmd.action || ''
  const payload = cmd.payload || {}

  if (action === 'SET_EXAM_STAGE' && typeof payload.stage === 'string') {
    currentStage = payload.stage
    if (bootstrap?.contest) {
      bootstrap.contest.exam_stage = payload.stage
      configStore.saveBootstrap(bootstrap)
    }
    if (currentStage === 'SEAT_REGISTRATION') {
      displacedNotice = ''
      await syncTimeAndBootstrap()
      return
    }
    if (currentStage === 'RUNNING' && !hlsUrl) {
      const started = await hlsRecorder.start(5, machineIdentity.primaryIp || '127.0.0.1')
      hlsUrl = started.hlsUrl
      await guardIPC.syncHlsPort(started.listenPort)
      controlWS?.sendHelloNow()
    }
    await guardIPC.syncStage(currentStage)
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
    displacedNotice = `本机原座位 ${oldSeat} 已被其他机器重新登记接管，已自动释放，请重新选择机位！`
    if (bootstrap) {
      bootstrap.seat_binding = null
      configStore.saveBootstrap(bootstrap)
    }
    pushStateToRenderer()
  } else if (action === 'UNBIND_AND_LOCK') {
    if (bootstrap) {
      bootstrap.seat_binding = null
      configStore.saveBootstrap(bootstrap)
    }
    currentStage = 'PRE_LOCKED'
    await guardIPC.syncStage(currentStage)
    applyWindowModeForStage(currentStage)
    pushStateToRenderer()
  } else if (action === 'HOT_TAKEOVER_SEAT') {
    await syncTimeAndBootstrap()
  } else if (action === 'UPDATE_NETWORK_POLICY') {
    const np = payload as NetworkPolicy
    if (bootstrap) {
      bootstrap.network_policy = np
      configStore.saveBootstrap(bootstrap)
    }
    await guardIPC.syncNetworkPolicy(np)
    pushStateToRenderer()
  } else if (action === 'UPDATE_SECURITY_POLICY') {
    await syncTimeAndBootstrap()
  } else if (action === 'SHOW_BROADCAST') {
    activeBroadcast = {
      title: String(payload.title || '考场广播通知'),
      content: String(payload.content || ''),
      level: String(payload.level || 'info')
    }
    pushStateToRenderer()
  } else if (action === 'UPDATE_STATEMENT_PDF' && typeof payload.statement_pdf_url === 'string') {
    if (bootstrap?.contest) {
      bootstrap.contest.statement_pdf_url = payload.statement_pdf_url
      configStore.saveBootstrap(bootstrap)
    }
    pushStateToRenderer()
  }
}

function buildRendererState() {
  return {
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
    guard_status: guardIPC.getStatus(),
    self_learning_active: learningCollector.isRecording(),
    active_broadcast: activeBroadcast,
    displaced_notice: displacedNotice,
    bootstrap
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
  return Array.from(new Set([...envUrls, ...policyUrls]))
}

function getAllowedDomainsForBrowser(): string[] {
  return bootstrap?.network_policy?.allowed_domains || []
}

function openControlledContestBrowser(targetUrl?: string): void {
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
    title: 'XCPC 受控竞赛浏览器',
    webPreferences: {
      contextIsolation: true,
      nodeIntegration: false,
      devTools: false
    }
  })

  attachSecureBrowserGuards(
    contestBrowserWindow.webContents,
    () => ({
      serverBase,
      allowedPrefixes: getAllowedUrlsForBrowser(),
      allowedDomains: getAllowedDomainsForBrowser(),
      learningPassthrough: learningCollector.isRecording(),
      allowLocalFile: false,
      expectedOjUsername: bootstrap?.seat_binding?.oj_username || ''
    }),
    (url, reason) => {
      configStore.appendOfflineEvent({
        alert_type: 'BROWSER_POLICY_BLOCKED',
        severity: 'HIGH',
        detail: `${url} (${reason})`,
        video_offset_sec: hlsRecorder.currentOffsetSec()
      })
    },
    (url) => {
      learningCollector.recordVisitedUrl(url)
    }
  )

  contestBrowserWindow.on('closed', () => {
    contestBrowserWindow = null
  })
  contestBrowserWindow.loadURL(initialUrl).catch(() => {})
}

function registerIpcHandlers(): void {
  ipcMain.handle('exam:get-state', () => buildRendererState())

  ipcMain.handle('exam:refresh-bootstrap', async () => {
    await syncTimeAndBootstrap()
    return buildRendererState()
  })

  ipcMain.handle('exam:dismiss-broadcast', () => {
    activeBroadcast = null
    pushStateToRenderer()
    return buildRendererState()
  })

  ipcMain.handle('exam:claim-registration-seat', async (_ev: unknown, seatId: string) => {
    const res = await fetchJSON(`${serverBase}/api/v1/contests/${contestId}/registration/claim`, 'POST', {
      seat_id: seatId,
      device_id: machineIdentity.clientId,
      machine_fp: machineIdentity.machineFp,
      mac_addr: machineIdentity.primaryMac,
      ip_addr: machineIdentity.primaryIp,
      subnet_cidr: machineIdentity.subnetCidr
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
    if (teamId) {
      await fetchJSON(`${serverBase}/api/v1/contests/${contestId}/checkin/advance`, 'POST', {
        team_id: teamId,
        target_stage: targetStage,
        verify_inputs: verifyInputs
      })
    }
    currentStage = targetStage
    await guardIPC.syncStage(currentStage)
    applyWindowModeForStage(currentStage)
    pushStateToRenderer()
    return buildRendererState()
  })

  ipcMain.handle('exam:submit-print', async (_ev: unknown, payload: { filename: string; language: string; source_code: string }) => {
    const teamId = bootstrap?.seat_binding?.team_id || ''
    return fetchJSON(`${serverBase}/api/v1/contests/${contestId}/prints`, 'POST', {
      team_id: teamId,
      ...payload
    })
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

  ipcMain.handle('exam:toggle-learning', async (_ev: unknown, superPassword: string) => {
    if (!learningCollector.isRecording()) {
      await fetchJSON(`${serverBase}/api/v1/proctor/verify-super-pass`, 'POST', { password: superPassword })
      await guardIPC.setLearningMode(true)
      learningCollector.startRecording([os.homedir(), os.tmpdir()])
      pushStateToRenderer()
      return { recording: true, uploaded: 0 }
    } else {
      const items = await learningCollector.stopAndExport()
      const learnedDomains = await guardIPC.drainLearnedDomains()
      for (const dom of learnedDomains) {
        items.push({
          category: 'WEB',
          fingerprint: dom,
          display_value: dom,
          signer_or_parent: 'guard_proxy_passthrough_capture',
          sha256: ''
        })
      }
      await guardIPC.setLearningMode(false)
      const res = await fetchJSON(`${serverBase}/api/v1/contests/${contestId}/learning/samples`, 'POST', {
        room_id: bootstrap?.seat_binding?.room_id || '',
        items
      })
      pushStateToRenderer()
      return { recording: false, uploaded: res.merged || items.length }
    }
  })
}

app.whenReady().then(async () => {
  if (!process.env.XCPC_CLIENT_ID) {
    machineIdentity = await resolveLabMachineIdentity(serverBase)
  }
  registerIpcHandlers()
  mainWindow = new BrowserWindow({
    width: 1280,
    height: 800,
    frame: false,
    alwaysOnTop: true,
    webPreferences: {
      preload: path.join(__dirname, '../preload/index.js'),
      contextIsolation: true,
      nodeIntegration: false,
      devTools: false
    }
  })

  attachSecureBrowserGuards(
    mainWindow.webContents,
    () => ({
      serverBase,
      allowedPrefixes: getAllowedUrlsForBrowser(),
      allowedDomains: getAllowedDomainsForBrowser(),
      learningPassthrough: learningCollector.isRecording(),
      allowLocalFile: true,
      expectedOjUsername: bootstrap?.seat_binding?.oj_username || ''
    }),
    (url, reason) => {
      configStore.appendOfflineEvent({
        alert_type: 'BROWSER_POLICY_BLOCKED',
        severity: 'HIGH',
        detail: `${url} (${reason})`,
        video_offset_sec: hlsRecorder.currentOffsetSec()
      })
    },
    (url) => {
      learningCollector.recordVisitedUrl(url)
    }
  )

  controlWS = new ControlWSClient({
    serverBase,
    getHelloPayload: () => ({
      client_id: machineIdentity.clientId,
      role: 'exam_client',
      contest_id: contestId,
      room_id: bootstrap?.seat_binding?.room_id || '',
      seat_code: bootstrap?.seat_binding?.seat_code || '',
      ip_addr: machineIdentity.primaryIp,
      hls_stream_url: hlsUrl,
      os: `${os.platform()}-${os.release()}`,
      app_version: '2.1.0',
      policy_version: bootstrap?.network_policy?.policy_version || 0
    }),
    getTelemetryPayload: () => {
      const gs = guardIPC.getStatus()
      return {
        client_id: machineIdentity.clientId,
        contest_id: contestId,
        stage: currentStage,
        hls_stream_url: hlsUrl,
        firewall_enforced: gs.enforced,
        firewall_backend: gs.backend,
        network_policy_version: gs.policy_version,
        network_blocked_count: gs.blocked,
        tamper_heals: gs.tamper_heals,
        self_learning_active: learningCollector.isRecording()
      }
    },
    onCommand: handleControlCommand,
    onConnectionChange: () => pushStateToRenderer()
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

  setInterval(() => {
    syncTimeAndBootstrap().catch(() => {})
  }, 8000)
})

app.on('before-quit', () => {
  runtimeMonitor?.stop()
  controlWS?.stop()
  hlsRecorder.stop()
})
