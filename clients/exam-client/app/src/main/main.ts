import * as http from 'node:http'
import * as os from 'node:os'
import * as path from 'node:path'
import { BootstrapBundle, LocalConfigStore } from './local_config_store'
import { EdgeHLSRecorder } from './hls_recorder'
import { EnvironmentBaselineCollector } from './self_learning'
import { LabMachineIdentity, resolveLabMachineIdentity } from './machine_identity'
import { attachSecureBrowserGuards } from './secure_browser'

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

let mainWindow: any = null
let currentStage = 'PRE_LOCKED'
let clockOffsetMs = 0
let bootstrap: BootstrapBundle | null = configStore.loadBootstrap()
let activeBroadcast: { title: string; content: string; level: string } | null = null
let hlsUrl = ''

function applyWindowModeForStage(stage: string): void {
  if (!mainWindow) return
  const primary = screen.getPrimaryDisplay()
  if (stage === 'RUNNING' && bootstrap?.contest.exam_mode === 'offline_ide') {
    // Floating top status bar allowing local VSCode / CLion / Dev-C++ usage
    mainWindow.setKiosk(false)
    mainWindow.setFullScreen(false)
    mainWindow.setAlwaysOnTop(true, 'screen-saver')
    mainWindow.setBounds({ x: 0, y: 0, width: primary.workAreaSize.width, height: 56 })
  } else {
    // Full-screen pre-exam lock / check-in / countdown / web-locked / ended state
    mainWindow.setAlwaysOnTop(true, 'screen-saver')
    mainWindow.setFullScreen(true)
  }
}

async function fetchJSON(url: string, method = 'GET', body?: unknown): Promise<any> {
  return new Promise((resolve, reject) => {
    const u = new URL(url)
    const payload = body ? JSON.stringify(body) : undefined
    const req = http.request(
      {
        hostname: u.hostname,
        port: u.port || 80,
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

    if (b.contest.exam_stage === 'RUNNING' || b.contest.exam_stage === 'PAUSED_LOCKED' || b.contest.exam_stage === 'ENDED_LOCKED') {
      currentStage = b.contest.exam_stage
    } else if (b.seat_binding?.checkin_stage) {
      currentStage = b.seat_binding.checkin_stage
    }

    if (currentStage === 'RUNNING' && !hlsUrl) {
      const started = await hlsRecorder.start(5)
      hlsUrl = started.hlsUrl
    }
  } catch {
    // Offline-first continuity invariant: NEVER lock or interrupt an active exam if server crashes!
    currentStage = configStore.resolveResilientStage(currentStage, bootstrap, Date.now())
  }
  applyWindowModeForStage(currentStage)
  pushStateToRenderer()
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
    self_learning_active: learningCollector.isRecording(),
    active_broadcast: activeBroadcast,
    bootstrap
  }
}

function pushStateToRenderer(): void {
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.webContents.send('exam:state-updated', buildRendererState())
  }
}

function registerIpcHandlers(): void {
  ipcMain.handle('exam:get-state', () => buildRendererState())

  ipcMain.handle('exam:refresh-bootstrap', async () => {
    await syncTimeAndBootstrap()
    return buildRendererState()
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
      learningCollector.startRecording([os.homedir(), os.tmpdir()])
      pushStateToRenderer()
      return { recording: true, uploaded: 0 }
    } else {
      const items = await learningCollector.stopAndExport()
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
      allowedPrefixes: (process.env.XCPC_ALLOWED_URLS || '').split(',').map((s) => s.trim()).filter(Boolean),
      allowLocalFile: true,
      expectedOjUsername: bootstrap?.seat_binding?.oj_username || ''
    }),
    (url, reason) => {
      configStore.appendOfflineEvent({ type: 'BROWSER_POLICY_BLOCKED', url, reason, at: Date.now() })
    },
    (url) => {
      learningCollector.recordVisitedUrl(url)
    }
  )

  const indexHtml = path.join(__dirname, '../../dist-renderer/index.html')
  await mainWindow.loadFile(indexHtml)
  await syncTimeAndBootstrap()

  setInterval(() => {
    syncTimeAndBootstrap().catch(() => {})
  }, 8000)
})

app.on('before-quit', () => {
  hlsRecorder.stop()
})
