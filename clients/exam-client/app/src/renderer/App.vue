<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import QRCode from 'qrcode'
import SeatRegistrationOverlay from './SeatRegistrationOverlay.vue'
import uacIconUrl from './assets/uac-icon.png'

const state = ref<any>({
  demo_mode: false,
  free_mode: false,
  allow_window_controls: true,
  can_request_exit: true,
  is_maximized: false,
  client_id: 'pc_local',
  primary_ip: '',
  server_base: 'http://127.0.0.1:8080',
  current_stage: 'PRE_LOCKED',
  calibrated_now_ms: Date.now(),
  clock_offset_ms: 0,
  ws_connected: false,
  ws_last_error: { message: '', at: 0 } as { message: string; at: number },
  guard_status: { connected: false, enforced: false, apply_failed: false, learning: false, backend: 'unavailable', policy_version: 0, blocked: 0 },
  self_learning_active: false,
  active_broadcast: null,
  proctor_notice: null,
  displaced_notice: '',
  stage_message: '',
  proctor_lock: null as { reason: string; at: number } | null,
  bootstrap: null
})

// Local demo/runtime overrides for UI visibility & feature toggles (inherits server client_ui_config)
const localUiOverride = ref<Partial<{
  show_avatar: boolean
  show_qr: boolean
  show_contestant_info: boolean
  enable_overview: boolean
  enable_statements: boolean
  enable_print: boolean
  enable_helpdesk: boolean
  default_home_url: string
  theme: 'light' | 'dark'
}>>({})

const uiCfg = computed(() => {
  const srv = state.value.bootstrap?.client_ui_config || {}
  return {
    show_avatar: localUiOverride.value.show_avatar ?? (srv.show_avatar !== false),
    show_qr: localUiOverride.value.show_qr ?? (srv.show_qr !== false),
    show_contestant_info: localUiOverride.value.show_contestant_info ?? (srv.show_contestant_info !== false),
    enable_overview: localUiOverride.value.enable_overview ?? Boolean(srv.enable_overview),
    enable_statements: localUiOverride.value.enable_statements ?? Boolean(srv.enable_statements),
    enable_print: localUiOverride.value.enable_print ?? (srv.enable_print !== false),
    enable_helpdesk: localUiOverride.value.enable_helpdesk ?? (srv.enable_helpdesk !== false),
    default_home_url: (localUiOverride.value.default_home_url ?? String(srv.default_home_url || '')).trim(),
    theme: localUiOverride.value.theme ?? (srv.theme === 'dark' ? 'dark' : 'light')
  }
})

const showSideDossier = computed(() => uiCfg.value.show_avatar || uiCfg.value.show_contestant_info)
const hasTopCandidateHero = computed(() => uiCfg.value.show_avatar || uiCfg.value.show_contestant_info)

const qrDataUrl = ref('')
const noticeReadSec = ref(10)
const noticeAgreed = ref(false)
const verifyStudentNo = ref('')
const verifyName = ref('')
const statusMsg = ref('')

// Clean single-view panel state: 'oj' is the clean browser; other tools live in the top-right dropdown menu (no tabs)
type WorkspacePanel = 'oj' | 'overview' | 'pdf' | 'print' | 'help'
const activePanel = ref<WorkspacePanel>('oj')
const webviewInitialUrl = ref('')
const displayedUrl = ref('')
const canGoBack = ref(false)
const canGoForward = ref(false)
const isPageLoading = ref(false)
const webviewRef = ref<any>(null)

// Popovers, dropdown & confirmation dialogs
const showToolsMenu = ref(false)
const showQrPopover = ref(false)
const showPrintModal = ref(false)
const showHelpModal = ref(false)
const showPinModal = ref(false)
const adminPinInput = ref('')
const adminPinField = ref<HTMLInputElement | null>(null)
const adminPinVerified = ref(false)
const adminPinChecking = ref(false)
const pinError = ref('')
let pinDialogSequence = 0
const showExitConfirm = ref(false)
const EXIT_CONFIRM_PHRASE = '退出考试'
const exitConfirmInput = ref('')
const exitErrorMsg = ref('')
const canConfirmExit = computed(() => exitConfirmInput.value.trim() === EXIT_CONFIRM_PHRASE)
const bannerImgFailed = ref(false)
const blockedRedirectHint = ref('')
let blockedHintTimer: ReturnType<typeof setTimeout> | null = null

// Print & Helpdesk enhanced states (Doc 15 §1.3 & prototype/client-exam.html)
const printInputTab = ref<'paste' | 'file'>('paste')
const printFilename = ref('main.cpp')
const printLang = ref('C++')
const printCode = ref('')
const printUsedPages = ref(0)
const printJobStage = ref<0 | 1 | 2 | 3 | 4>(0)
// 配额与已用页数以服务器为准（device-status）；服务器不可达时退回赛事打印规则
const serverPrintMax = ref(0)
const printQuotaMax = computed(() =>
  serverPrintMax.value || Number(state.value.bootstrap?.contest?.print_config?.max_team_pages || 0) || 50
)
const printEstimatedPages = computed(() => Math.max(1, Math.ceil((printCode.value.split('\n').length || 1) / 50)))
const isOverPrintQuota = computed(() => printUsedPages.value + printEstimatedPages.value > printQuotaMax.value)

const helpCategory = ref('HARDWARE_FAULT')
const helpText = ref('')
const activeHelpTicket = ref<{ id: string; category: string; createdAt: string } | null>(null)
const urgentLockSec = ref(0)
let urgentTimer: ReturnType<typeof setInterval> | null = null
const noticeDialog = ref<HTMLElement | null>(null)
const noticeConfirmButton = ref<HTMLButtonElement | null>(null)

const popupNotice = computed(() => {
  if (state.value.proctor_lock) return null
  const broadcast = state.value.active_broadcast
  if (broadcast?.level === 'URGENT') {
    return { key: `broadcast:${broadcast.id ?? `${broadcast.title}\n${broadcast.content}`}`, ...broadcast }
  }
  const notice = state.value.proctor_notice
  return notice ? { key: `proctor:${notice.id}`, proctorId: notice.id, ...notice } : null
})

const api = (window as any).xcpcExamBridge

function resolveServerUrl(raw: unknown): string {
  const s = typeof raw === 'string' ? raw.trim() : ''
  if (!s) return ''
  if (/^(https?:|data:|blob:)/i.test(s)) return s
  const base = String(state.value.server_base || 'http://127.0.0.1:8080').replace(/\/+$/, '')
  if (s.startsWith('/')) return `${base}${s}`
  return `${base}/${s}`
}

const contestName = computed(() => state.value.bootstrap?.contest?.name || 'XCPC 程序设计竞赛')
const bannerUrl = computed(() => resolveServerUrl(state.value.bootstrap?.contest?.banner_url))
const statementPdfUrl = computed(() => resolveServerUrl(state.value.bootstrap?.contest?.statement_pdf_url))
watch(bannerUrl, () => { bannerImgFailed.value = false })
const controlMode = computed(() => state.value.bootstrap?.contest?.control_mode || 'AUTO')
const seatCode = computed(() => state.value.bootstrap?.seat_binding?.seat_code || '待登记')
const roomName = computed(() => state.value.bootstrap?.seat_binding?.room_name || '未分配机房')
const teamName = computed(() => state.value.bootstrap?.seat_binding?.team_name || '')
const examNo = computed(() => state.value.bootstrap?.seat_binding?.exam_no || state.value.bootstrap?.seat_binding?.team_id || '')
const studentNo = computed(() => state.value.bootstrap?.seat_binding?.student_no || '')
const isIndividual = computed(() => state.value.bootstrap?.contest?.participation_mode === 'individual')
const participantTerms = computed(() => isIndividual.value
  ? { unassigned: '待分配选手', verifyName: '姓名' }
  : { unassigned: '待分配队伍', verifyName: '姓名或队名' })
const contestantName = computed(() => state.value.bootstrap?.seat_binding?.contestant_name || teamName.value || participantTerms.value.unassigned)
const showTeamName = computed(() => !isIndividual.value && Boolean(teamName.value && teamName.value !== contestantName.value))
const gender = computed(() => state.value.bootstrap?.seat_binding?.gender || '')
const orgName = computed(() => state.value.bootstrap?.seat_binding?.organization || '')
const className = computed(() => state.value.bootstrap?.seat_binding?.class_name || '')
const ojUsername = computed(() => state.value.bootstrap?.seat_binding?.oj_username || '')
const avatarUrl = computed(() => resolveServerUrl(state.value.bootstrap?.seat_binding?.avatar_url))
const avatarInitial = computed(() => (teamName.value || 'X').trim().slice(0, 1).toUpperCase())

const isBrowserWorkspace = computed(
  () => state.value.current_stage === 'RUNNING' || state.value.current_stage === 'FREE_MODE'
)

const activePanelTitle = computed(() => {
  switch (activePanel.value) {
    case 'overview': return '考场概览'
    case 'pdf': return '电子题面'
    case 'print': return '代码打印'
    case 'help': return '呼叫监考'
    default: return '评测系统'
  }
})

function normalizeHomeUrl(raw: string): string {
  const s = (raw || '').trim()
  if (!s) return ''
  if (/^https?:\/\//i.test(s)) return s
  if (s.startsWith('/')) return resolveServerUrl(s)
  return `https://${s}`
}

const defaultOjUrl = computed(() => {
  const customHome = normalizeHomeUrl(uiCfg.value.default_home_url)
  if (customHome) return customHome
  const urls: string[] = state.value.bootstrap?.network_policy?.allowed_urls || []
  const domains: string[] = state.value.bootstrap?.network_policy?.allowed_domains || []
  if (urls.length > 0) return urls[0].replace(/\/\*$/, '/')
  if (domains.length > 0) return `https://${domains[0].replace(/^\*\./, '')}`
  return `${state.value.server_base || 'http://127.0.0.1:8080'}/portal`
})

const firewallBadgeText = computed(() => {
  const gs = state.value.guard_status
  if (state.value.demo_mode) return '演示模式 · 网络不限'
  if (state.value.free_mode || controlMode.value === 'FREE') return '准备期 · 网络不限'
  if (state.value.self_learning_active || gs?.learning) return '环境学习中（控制中心已开启）'
  const polMode = String(state.value.bootstrap?.network_policy?.enforce_mode || 'MANDATORY').toUpperCase()
  if (polMode === 'DISABLED') return '网络策略不限制'
  if (polMode === 'AUDIT_ONLY') return '网络访问仅记录'
  if (!gs?.connected || gs.backend === 'unavailable') return '网络管控初始化中'
  if (gs.apply_failed) return '防火墙规则应用受阻'
  if (gs?.enforced) {
    if (gs.backend === 'dual_firewall_mihomo') return '防火墙与代理双保险生效'
    if (String(gs.backend || '').startsWith('mihomo')) return 'Mihomo 代理白名单生效'
    return '系统防火墙白名单生效'
  }
  return '网络访问受控就绪'
})

const canUseWindowControls = computed(() =>
  !state.value.proctor_lock &&
  Boolean(
    state.value.allow_window_controls ||
      state.value.demo_mode ||
      state.value.free_mode ||
      controlMode.value === 'FREE' ||
      state.value.current_stage === 'RUNNING'
  )
)

const canRequestExit = computed(() =>
  !state.value.proctor_lock && state.value.can_request_exit !== false
)

const countdownText = computed(() => {
  const st = state.value.bootstrap?.contest?.start_time
  const dur = (state.value.bootstrap?.contest?.duration_sec || 14400) * 1000
  const now = state.value.calibrated_now_ms || Date.now()
  if (!st) return '00:00:00'
  const startMs = Date.parse(st)
  const diffSec = state.value.current_stage === 'RUNNING'
    ? Math.max(0, Math.floor((startMs + dur - now) / 1000))
    : Math.max(0, Math.floor((startMs - now) / 1000))
  const h = String(Math.floor(diffSec / 3600)).padStart(2, '0')
  const m = String(Math.floor((diffSec % 3600) / 60)).padStart(2, '0')
  const s = String(diffSec % 60).padStart(2, '0')
  return `${h}:${m}:${s}`
})

// Auto-return to OJ browser if admin disables overview, statements, print, or helpdesk while student is viewing them
watch(
  () => [uiCfg.value.enable_overview, uiCfg.value.enable_statements, uiCfg.value.enable_print, uiCfg.value.enable_helpdesk],
  ([enOverview, enStmt, enPrint, enHelp]) => {
    if (activePanel.value === 'overview' && !enOverview) activePanel.value = 'oj'
    if (activePanel.value === 'pdf' && !enStmt) activePanel.value = 'oj'
    if (!enPrint) {
      if (activePanel.value === 'print') activePanel.value = 'oj'
      showPrintModal.value = false
    }
    if (!enHelp) {
      if (activePanel.value === 'help') activePanel.value = 'oj'
      showHelpModal.value = false
    }
  }
)

watch(
  () => state.value.proctor_lock,
  (locked) => {
    if (locked) {
      showExitConfirm.value = false
      exitConfirmInput.value = ''
      showPinModal.value = false
      showToolsMenu.value = false
    }
  }
)

watch(defaultOjUrl, (nextUrl, prevUrl) => {
  const fallbackPortal = `${state.value.server_base || 'http://127.0.0.1:8080'}/portal`
  if (nextUrl && (!webviewInitialUrl.value || webviewInitialUrl.value === fallbackPortal || webviewInitialUrl.value === prevUrl)) {
    webviewInitialUrl.value = nextUrl
    displayedUrl.value = nextUrl
    if (webviewRef.value?.loadURL && isBrowserWorkspace.value) {
      webviewRef.value.loadURL(nextUrl).catch(() => {})
    }
  }
})

// Real-time sync between <webview> and read-only address bar + navigation buttons
let cleanupWebviewListeners: (() => void) | null = null

function syncNavState(wv: any, explicitUrl?: string) {
  if (!wv) return
  try {
    const liveUrl = explicitUrl || (typeof wv.getURL === 'function' ? wv.getURL() : '')
    if (liveUrl) displayedUrl.value = liveUrl
    canGoBack.value = typeof wv.canGoBack === 'function' ? Boolean(wv.canGoBack()) : false
    canGoForward.value = typeof wv.canGoForward === 'function' ? Boolean(wv.canGoForward()) : false
  } catch {
    // webview not yet attached to guest
  }
}

watch(
  webviewRef,
  (wv) => {
    if (cleanupWebviewListeners) {
      cleanupWebviewListeners()
      cleanupWebviewListeners = null
    }
    if (!wv) return

    const onNavigate = (e: any) => syncNavState(wv, e?.url)
    const onNavigateInPage = (e: any) => syncNavState(wv, e?.url)
    const onStartLoading = () => { isPageLoading.value = true }
    const onStopLoading = () => {
      isPageLoading.value = false
      syncNavState(wv)
    }
    const onDomReady = () => syncNavState(wv)
    const onFailLoad = () => {
      isPageLoading.value = false
      syncNavState(wv)
    }

    wv.addEventListener('did-navigate', onNavigate)
    wv.addEventListener('did-navigate-in-page', onNavigateInPage)
    wv.addEventListener('did-start-loading', onStartLoading)
    wv.addEventListener('did-stop-loading', onStopLoading)
    wv.addEventListener('dom-ready', onDomReady)
    wv.addEventListener('did-fail-load', onFailLoad)

    cleanupWebviewListeners = () => {
      wv.removeEventListener('did-navigate', onNavigate)
      wv.removeEventListener('did-navigate-in-page', onNavigateInPage)
      wv.removeEventListener('did-start-loading', onStartLoading)
      wv.removeEventListener('did-stop-loading', onStopLoading)
      wv.removeEventListener('dom-ready', onDomReady)
      wv.removeEventListener('did-fail-load', onFailLoad)
    }
  },
  { flush: 'post' }
)

async function renderQR() {
  const payload = state.value.bootstrap?.device_screen_qr || `XCPC1:DEV:INIT:${state.value.client_id}:0000:00000000`
  qrDataUrl.value = await QRCode.toDataURL(payload, { width: 200, margin: 1 })
}

function minimizeWindow() { api?.winMinimize?.() }
function toggleMaximizeWindow() { api?.winToggleMaximize?.() }
function requestCloseWindow() {
  if (!canRequestExit.value) return
  showToolsMenu.value = false
  exitConfirmInput.value = ''
  exitErrorMsg.value = ''
  showExitConfirm.value = true
}
function cancelExitConfirm() {
  exitConfirmInput.value = ''
  exitErrorMsg.value = ''
  showExitConfirm.value = false
}
async function confirmExitExam() {
  if (!canConfirmExit.value || !canRequestExit.value) return
  const res = await api?.confirmQuit?.()
  if (res && res.ok === false && res.error) {
    exitErrorMsg.value = String(res.error)
  }
}

function openPanel(panel: WorkspacePanel) {
  showToolsMenu.value = false
  if (panel === 'print') {
    if (!uiCfg.value.enable_print) return
    statusMsg.value = ''
    showPrintModal.value = true
    return
  }
  if (panel === 'help') {
    if (!uiCfg.value.enable_helpdesk) return
    statusMsg.value = ''
    showHelpModal.value = true
    return
  }
  activePanel.value = panel
}

function onPrintFileChosen(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file) return
  printFilename.value = file.name
  const reader = new FileReader()
  reader.onload = () => {
    printCode.value = String(reader.result || '')
  }
  reader.readAsText(file)
}

function openLocalSettings() {
  showPinModal.value = true
  nextTick(() => adminPinField.value?.focus())
}

function closeLocalSettings() {
  pinDialogSequence++
  showPinModal.value = false
  adminPinInput.value = ''
  adminPinVerified.value = false
  adminPinChecking.value = false
  pinError.value = ''
}

async function verifyAdminPin() {
  if (adminPinChecking.value) return
  const enteredPin = adminPinInput.value.trim()
  if (!enteredPin) {
    pinError.value = '请输入当前赛事的维护口令。'
    return
  }
  const sequence = pinDialogSequence
  adminPinChecking.value = true
  pinError.value = ''
  try {
    const result = await api.verifyAdminPin(enteredPin)
    if (sequence !== pinDialogSequence) return
    adminPinVerified.value = result.verified === true
    pinError.value = result.error || ''
  } catch {
    if (sequence === pinDialogSequence) pinError.value = '暂时无法验证维护口令，请重试。'
  } finally {
    if (sequence === pinDialogSequence) {
      adminPinChecking.value = false
      adminPinInput.value = ''
      if (!adminPinVerified.value) nextTick(() => adminPinField.value?.focus())
    }
  }
}

function toggleQrFromMenu() {
  showToolsMenu.value = false
  showQrPopover.value = !showQrPopover.value
}

function toggleThemeFromMenu() {
  localUiOverride.value.theme = uiCfg.value.theme === 'light' ? 'dark' : 'light'
  showToolsMenu.value = false
}

function ojGoHome() {
  const target = defaultOjUrl.value
  displayedUrl.value = target
  if (webviewRef.value?.loadURL) {
    webviewRef.value.loadURL(target).catch(() => {})
  } else {
    webviewInitialUrl.value = target
  }
}
function ojGoBack() {
  if (webviewRef.value?.canGoBack?.()) webviewRef.value.goBack()
}
function ojGoForward() {
  if (webviewRef.value?.canGoForward?.()) webviewRef.value.goForward()
}
function ojReload() {
  if (isPageLoading.value && webviewRef.value?.stop) {
    webviewRef.value.stop()
  } else {
    webviewRef.value?.reload?.()
  }
}

async function claimRegistrationSeat(seatId: string) {
  try {
    const res = await api?.claimRegistrationSeat(seatId)
    if (res?.state) state.value = res.state
    await renderQR()
  } catch {
    statusMsg.value = '机位登记失败，请重试'
  }
}

async function dismissBroadcast() {
  if (api) state.value = await api.dismissBroadcast()
  else state.value.active_broadcast = null
}

async function confirmPopupNotice() {
  const notice = popupNotice.value
  if (!notice || urgentLockSec.value > 0) return
  if (notice.proctorId !== undefined) await api?.ackProctorNotice(notice.proctorId)
  else await dismissBroadcast()
}

watch(
  () => popupNotice.value?.key,
  () => {
    if (urgentTimer) {
      clearInterval(urgentTimer)
      urgentTimer = null
    }
    noticeDialog.value?.focus()
    if (popupNotice.value?.level === 'URGENT') {
      urgentLockSec.value = 3
      urgentTimer = setInterval(() => {
        urgentLockSec.value--
        if (urgentLockSec.value === 0 && urgentTimer) {
          clearInterval(urgentTimer)
          urgentTimer = null
        }
      }, 1000)
    } else {
      urgentLockSec.value = 0
    }
  },
  { flush: 'post' }
)

async function moveStage(nextStage: string, inputs?: Record<string, string>) {
  statusMsg.value = ''
  try {
    if (api) state.value = await api.advanceCheckin(nextStage, inputs)
    else state.value.current_stage = nextStage
    if (nextStage === 'NOTICE_READING') {
      noticeReadSec.value = 5
      const timer = setInterval(() => {
        if (noticeReadSec.value > 0) noticeReadSec.value--
        else clearInterval(timer)
      }, 1000)
    }
  } catch {
    statusMsg.value = nextStage === 'COUNTDOWN_LOCKED'
      ? '身份核验失败，请核对信息后重试'
      : '无法继续检录，请重试或联系监考'
  }
}

async function submitPrint() {
  if (!printCode.value.trim() || isOverPrintQuota.value) return
  try {
    const pages = printEstimatedPages.value
    await api?.submitCodePrint({ filename: printFilename.value, language: printLang.value, source_code: printCode.value })
    printUsedPages.value += pages
    printCode.value = ''
    printJobStage.value = 2
    statusMsg.value = '已提交打印，等待出纸'
    void refreshDeviceStatus()
  } catch (e: any) {
    // 服务器的拒绝原因（超出页数、冷却中等）直接显示给选手
    statusMsg.value = e?.message ? `打印提交失败：${String(e.message).replace(/^.*Error:\s*/, '')}` : '打印提交失败，请稍后重试'
  }
}

const hm = (iso: string) => {
  const t = Date.parse(iso)
  return Number.isNaN(t) ? '' : new Date(t).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
}

// 服务器打印任务状态 → 步骤条
const PRINT_STAGE: Record<string, 0 | 1 | 2 | 3 | 4> = { QUEUED: 2, PRINTED: 3, DELIVERED: 4 }

async function refreshDeviceStatus() {
  if (!api?.getDeviceStatus) return
  try {
    const st = await api.getDeviceStatus()
    if (!st) return
    const p = st.print || {}
    if (Number(p.max_team_pages) > 0) serverPrintMax.value = Number(p.max_team_pages)
    printUsedPages.value = Number(p.used_pages) || 0
    const latest = Array.isArray(p.jobs) ? p.jobs[0] : null
    printJobStage.value = latest ? PRINT_STAGE[String(latest.status)] ?? 0 : 0
    const t = st.active_ticket
    activeHelpTicket.value = t ? { id: String(t.id), category: String(t.category || ''), createdAt: hm(String(t.created_at || '')) } : null
  } catch {
    // 离线：保留当前显示
  }
}

async function submitHelp() {
  try {
    const res = await api?.requestHelpdesk({ category: helpCategory.value, message: helpText.value })
    activeHelpTicket.value = {
      id: String(res?.ticket_id || ''),
      category: helpCategory.value,
      createdAt: new Date().toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
    }
    helpText.value = ''
    showHelpModal.value = false
  } catch {
    statusMsg.value = '求助提交失败，请举手示意监考员'
  }
}

async function cancelActiveHelp() {
  const t = activeHelpTicket.value
  if (!t) return
  if (!t.id) {
    activeHelpTicket.value = null
    return
  }
  try {
    await api?.cancelHelpdesk(t.id)
    activeHelpTicket.value = null
  } catch {
    statusMsg.value = '取消求助失败，请稍后重试或举手示意监考员'
  }
}

async function demoSwitchStage(stage: string) {
  if (api?.demoSetStage) {
    state.value = await api.demoSetStage(stage)
    await renderQR()
  }
}

function onGlobalClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target?.closest('.tools-menu-wrap')) {
    showToolsMenu.value = false
  }
}

let clockTimer: ReturnType<typeof setInterval> | null = null

// 打印任务状态、求助是否已被处理：每 15 秒与服务器同步一次（打开打印 / 求助面板时立即同步）
let deviceStatusTimer: ReturnType<typeof setInterval> | null = null
watch(activePanel, (p) => {
  if (p === 'print' || p === 'help') void refreshDeviceStatus()
})
// 求助被接单 / 处理、监考回复时主进程会递增该值，立即刷新，不等 15 秒
watch(() => (state.value as any).device_status_rev, () => void refreshDeviceStatus())

onMounted(async () => {
  deviceStatusTimer = setInterval(() => void refreshDeviceStatus(), 15000)
  void refreshDeviceStatus()
  window.addEventListener('click', onGlobalClick)
  if (api) {
    api.onRequestLocalSettings(openLocalSettings)
    state.value = await api.getState()
    api.onStateUpdated((next: any) => {
      state.value = next
      if (!webviewInitialUrl.value) {
        webviewInitialUrl.value = defaultOjUrl.value
        displayedUrl.value = defaultOjUrl.value
      }
      renderQR()
    })
    api.onRequestExitConfirm?.(() => {
      if (!canRequestExit.value) return
      exitConfirmInput.value = ''
      exitErrorMsg.value = ''
      showExitConfirm.value = true
    })
    api.onNavigationBlocked?.((info: any) => {
      const target = String(info?.fallback_url || defaultOjUrl.value || '').trim()
      if (target) {
        displayedUrl.value = target
        const wv = webviewRef.value
        if (wv?.loadURL) {
          let cur = ''
          try { cur = typeof wv.getURL === 'function' ? String(wv.getURL() || '') : '' } catch { cur = '' }
          if (!cur || cur === 'about:blank' || cur.startsWith('chrome-error://')) {
            wv.loadURL(target).catch(() => {})
          }
        } else {
          webviewInitialUrl.value = target
        }
      }
      const label = info?.recovered_to === 'previous' ? '上一页' : '默认主页'
      blockedRedirectHint.value = `已拦截白名单外网页访问，自动跳转回${label}`
      if (blockedHintTimer) clearTimeout(blockedHintTimer)
      blockedHintTimer = setTimeout(() => {
        blockedRedirectHint.value = ''
        blockedHintTimer = null
      }, 4500)
    })
  }
  webviewInitialUrl.value = defaultOjUrl.value
  displayedUrl.value = defaultOjUrl.value
  await renderQR()
  clockTimer = setInterval(() => { state.value.calibrated_now_ms += 1000 }, 1000)
})

onBeforeUnmount(() => {
  window.removeEventListener('click', onGlobalClick)
  if (cleanupWebviewListeners) cleanupWebviewListeners()
  if (clockTimer) clearInterval(clockTimer)
  if (urgentTimer) clearInterval(urgentTimer)
  if (deviceStatusTimer) clearInterval(deviceStatusTimer)
  if (blockedHintTimer) clearTimeout(blockedHintTimer)
})
</script>

<template>
  <div class="oms-shell" :data-theme="uiCfg.theme">
    <!-- 1. OMS SINGLE-LINE CANDIDATE INFO STRIP (Fixed Left "UAC 考试客户端" Icon + Single-Line Candidate Info) -->
    <header
      class="oms-topbar"
      :class="{ 'no-drag': !canUseWindowControls }"
    >
      <div class="top-left">
        <!-- Fixed Left Client Brand Icon Area -->
        <div class="uac-brand-fixed">
          <img :src="uacIconUrl" class="uac-brand-icon" alt="UAC 考试客户端" />
          <span class="uac-brand-name">UAC 考试客户端</span>
        </div>

        <span class="top-v-sep"></span>

        <!-- Single-Line Prominent OMS Candidate Info Strip (No Avatar; Exact Order: 考号 团队名 学校 姓名 性别 学号 座位号) -->
        <div v-if="uiCfg.show_contestant_info" class="top-candidate-strip">
          <span v-if="examNo" class="hero-field">
            <span class="hf-label">考号</span>
            <strong class="hf-val mono">{{ examNo }}</strong>
          </span>
          <span v-if="showTeamName" class="hero-field">
            <span class="hf-label">队名</span>
            <strong class="hf-val">{{ teamName }}</strong>
          </span>
          <span v-if="orgName" class="hero-field">
            <span class="hf-label">学校</span>
            <strong class="hf-val">{{ orgName }}</strong>
          </span>
          <span class="hero-field">
            <span class="hf-label">姓名</span>
            <strong class="hf-val hero-name-em">{{ contestantName }}</strong>
          </span>
          <span v-if="gender" class="hero-field">
            <span class="hf-label">性别</span>
            <strong class="hf-val">{{ gender }}</strong>
          </span>
          <span v-if="studentNo" class="hero-field">
            <span class="hf-label">学号</span>
            <strong class="hf-val mono">{{ studentNo }}</strong>
          </span>
          <span class="hero-seat-badge">机位 {{ seatCode }}</span>
        </div>

        <div v-else class="top-brand-only">
          <span class="contest-title-inline">{{ contestName }}</span>
        </div>
      </div>

      <div class="top-right">
        <span
          v-if="state.current_stage === 'RUNNING' || state.current_stage === 'COUNTDOWN_LOCKED'"
          class="top-timer"
        >
          {{ state.current_stage === 'RUNNING' ? '剩余时间' : '开赛倒计时' }} {{ countdownText }}
        </span>

        <!-- Top-Right Dropdown Menu for Secondary Features (No Tabs Occupied!) -->
        <div v-if="isBrowserWorkspace" class="tools-menu-wrap">
          <button
            class="tools-menu-btn"
            :class="{ open: showToolsMenu }"
            @click.stop="showToolsMenu = !showToolsMenu"
          >
            ☰ 更多 <span class="caret">▾</span>
          </button>

          <div v-if="showToolsMenu" class="tools-dropdown" @click.stop>
            <button
              v-if="activePanel !== 'oj'"
              class="menu-item highlight"
              @click="openPanel('oj')"
            >
              返回评测
            </button>
            <button
              v-if="uiCfg.enable_overview"
              class="menu-item"
              :class="{ active: activePanel === 'overview' }"
              @click="openPanel('overview')"
            >
              考场概览
            </button>
            <button
              v-if="uiCfg.enable_statements"
              class="menu-item"
              :class="{ active: activePanel === 'pdf' }"
              @click="openPanel('pdf')"
            >
              电子题面
            </button>
            <button
              v-if="uiCfg.enable_print"
              class="menu-item"
              @click="openPanel('print')"
            >
              代码打印（剩余 {{ Math.max(0, printQuotaMax - printUsedPages) }} 页）
            </button>
            <button
              v-if="uiCfg.enable_helpdesk"
              class="menu-item"
              @click="openPanel('help')"
            >
              呼叫监考
            </button>
            <button
              v-if="uiCfg.show_qr"
              class="menu-item"
              @click="toggleQrFromMenu"
            >
              机位核验二维码
            </button>
            <div class="menu-divider"></div>
            <button class="menu-item" @click="toggleThemeFromMenu">
              {{ uiCfg.theme === 'light' ? '切换深色' : '切换浅色' }}
            </button>
          </div>
        </div>

        <!-- Standard Browser Window Controls (Minimize/Maximize in FREE/Demo/RUNNING; Close on ALL pages except remote proctor lock) -->
        <template v-if="canUseWindowControls">
          <button class="win-ctrl" title="最小化" @click="minimizeWindow">—</button>
          <button class="win-ctrl" :title="state.is_maximized ? '还原' : '最大化'" @click="toggleMaximizeWindow">
            {{ state.is_maximized ? '❐' : '□' }}
          </button>
        </template>
        <span v-else class="lock-chip">{{ state.proctor_lock ? '监考锁屏' : '已锁屏' }}</span>
        <button v-if="canRequestExit" class="win-ctrl win-close" title="退出考试" @click="requestCloseWindow">✕</button>
      </div>
    </header>

    <!-- QR Code Popup Modal (Triggered by Floating Button or Top-Right Menu) -->
    <div v-if="showQrPopover && uiCfg.show_qr" class="modal-mask" @click.self="showQrPopover = false">
      <div class="qr-modal-box">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:14px;">
          <strong style="font-size:18px;">机位核验码</strong>
          <button class="close-x" @click="showQrPopover = false">✕</button>
        </div>
        <img v-if="qrDataUrl" :src="qrDataUrl" class="qr-modal-img" alt="机位二维码" />
        <div style="font-size:17px;font-weight:900;color:var(--accent);margin-top:12px;">{{ roomName }} · {{ seatCode }}</div>
        <div style="font-size:13px;color:var(--muted);margin-top:4px;">工作人员可扫码核验机位或换机</div>
      </div>
    </div>

    <!-- Disconnect Yellow Strip (Doc 15 §1.4) -->
    <div v-if="!state.ws_connected && !state.demo_mode" class="disconnect-strip">
      <span>已与服务器断开，正在重连。你可以继续在本机作答</span>
    </div>

    <!-- Helpdesk Waiting Strip (Doc 15 §1.3) -->
    <div v-if="activeHelpTicket" class="help-waiting-strip">
      <span>已呼叫监考（{{ activeHelpTicket.createdAt }}），请在机位 {{ seatCode }} 等候</span>
      <button class="bcast-ok" @click="cancelActiveHelp">取消求助</button>
    </div>

    <!-- Normal / Warning Broadcast Strip -->
    <div v-if="state.active_broadcast && state.active_broadcast.level !== 'URGENT'" class="broadcast-bar">
      <div><strong>{{ state.active_broadcast.title }}：</strong>{{ state.active_broadcast.content }}</div>
      <button class="bcast-ok" @click="dismissBroadcast">知道了</button>
    </div>

    <!-- 监考员远程锁屏：遮挡全部操作，计时不暂停，只能由监考员解除 -->
    <div v-if="state.proctor_lock" class="modal-mask proctor-lock-mask">
      <div class="urgent-bcast-modal">
        <div class="ub-tag">屏幕已锁定</div>
        <h2>监考员已锁定本机屏幕</h2>
        <div class="ub-body">{{ state.proctor_lock.reason }}</div>
        <div class="ub-foot" style="justify-content:flex-start;opacity:.75;font-size:13px">比赛计时不暂停，请在座位上等待监考员。</div>
      </div>
    </div>

    <div
      v-if="popupNotice"
      :key="popupNotice.key"
      ref="noticeDialog"
      class="modal-mask notice-mask"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="notice-title"
      aria-describedby="notice-content"
      tabindex="-1"
      @keydown.stop
      @keydown.tab.prevent="noticeConfirmButton?.focus()"
    >
      <div class="urgent-bcast-modal">
        <div v-if="popupNotice.level === 'URGENT' && popupNotice.title !== '紧急通知'" class="ub-tag">紧急通知</div>
        <h2 id="notice-title">{{ popupNotice.title || '紧急通知' }}</h2>
        <div id="notice-content" class="ub-body">{{ popupNotice.content }}</div>
        <div class="ub-foot">
          <button ref="noticeConfirmButton" class="btn-danger" :disabled="urgentLockSec > 0" @click="confirmPopupNotice">
            {{ urgentLockSec > 0 ? `请阅读通知（${urgentLockSec} 秒）` : '我知道了' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 2. MAIN WORKSPACE -->
    <div class="oms-main">
      <!-- A. SEAT REGISTRATION OVERLAY -->
      <SeatRegistrationOverlay
        v-if="state.current_stage === 'SEAT_REGISTRATION'"
        :contest-name="contestName"
        :client-id="state.client_id"
        :primary-ip="state.primary_ip"
        :qr-data-url="qrDataUrl"
        :show-qr="uiCfg.show_qr"
        :seat-binding="state.bootstrap?.seat_binding"
        :registration-seats="state.bootstrap?.registration_seats"
        :displaced-notice="state.displaced_notice"
        @claim="claimRegistrationSeat"
        @open-settings="openLocalSettings"
      />

      <!-- B. OMS CLEAN BROWSER WORKSPACE (RUNNING / FREE_MODE, ZERO TABS) -->
      <template v-else-if="isBrowserWorkspace">
        <!-- Main OJ Browser View (kept alive with v-show so student never loses editor state) -->
        <div v-show="activePanel === 'oj'" class="pane-col">
          <!-- Browser Navigation Bar with Explicit Chinese Labels + Read-only Real-time URL -->
          <div class="oms-navbar">
            <button
              class="nav-btn"
              :disabled="!canGoBack"
              title="返回上一页"
              @click="ojGoBack"
            >
              ← 上一页
            </button>
            <button
              class="nav-btn"
              :disabled="!canGoForward"
              title="前进到下一页"
              @click="ojGoForward"
            >
              → 下一页
            </button>
            <button
              class="nav-btn"
              :title="isPageLoading ? '停止加载' : '刷新当前网页'"
              @click="ojReload"
            >
              {{ isPageLoading ? '✕ 停止' : '↻ 刷新' }}
            </button>
            <button
              class="nav-btn home-btn"
              title="回到竞赛评测主页"
              @click="ojGoHome"
            >
              ⌂ 主页
            </button>

            <div class="url-readonly-wrap" title="当前网页地址（只读）">
              <span class="url-lock-ic">{{ isPageLoading ? '加载中' : '只读' }}</span>
              <input
                :value="displayedUrl || defaultOjUrl"
                readonly
                tabindex="-1"
                class="oms-url-readonly"
                aria-label="当前网页地址（只读）"
              />
              <span v-if="blockedRedirectHint" class="nav-blocked-pill">{{ blockedRedirectHint }}</span>
            </div>
          </div>

          <div class="wv-box">
            <!-- Send new-window requests to the main process for same-page navigation. -->
            <webview
              ref="webviewRef"
              partition="persist:uac_exam_browser"
              :src="webviewInitialUrl || defaultOjUrl"
              class="wv-el"
              allowpopups
            ></webview>
          </div>
        </div>

        <!-- Secondary Tool Panels (opened from Top-Right Dropdown Menu) -->
        <div v-if="activePanel !== 'oj'" class="pane-col">
          <div class="subpanel-bar">
            <button class="nav-btn home-btn" @click="activePanel = 'oj'">← 返回评测</button>
            <strong class="subpanel-title">{{ activePanelTitle }}</strong>
          </div>

          <!-- Panel: Overview (only when enabled in Admin) -->
          <div v-if="activePanel === 'overview' && uiCfg.enable_overview" class="pane-scroll">
            <div class="oms-grid" :class="{ single: !showSideDossier }">
              <section class="oms-card">
                <span class="mode-pill">
                  {{ state.current_stage === 'FREE_MODE' ? '准备期' : '进行中' }}
                </span>
                <h2 class="card-h2">{{ contestName }}</h2>
                <div v-if="state.current_stage === 'RUNNING'" class="oms-big-clock">{{ countdownText }}</div>
                <p class="muted-p">
                  点击右上角「最小化」可使用本机编辑器。打印代码或呼叫监考请打开「更多」。
                </p>
                <div style="display:flex;gap:10px;margin-top:16px;flex-wrap:wrap;">
                  <button class="btn-blue" @click="activePanel = 'oj'">返回评测</button>
                  <button v-if="uiCfg.enable_statements" class="btn-outline" @click="activePanel = 'pdf'">查看题面</button>
                  <button v-if="uiCfg.enable_print" class="btn-outline" @click="openPanel('print')">打印代码</button>
                </div>
              </section>

              <aside v-if="showSideDossier" class="oms-card dossier-card">
                <div v-if="uiCfg.show_avatar" class="dossier-avatar-wrap">
                  <img v-if="avatarUrl" :src="avatarUrl" class="dossier-avatar" alt="选手头像" />
                  <div v-else class="dossier-avatar fallback">{{ avatarInitial }}</div>
                </div>
                <div v-if="uiCfg.show_contestant_info" class="dossier-info">
                  <div class="dossier-name">{{ contestantName }}</div>
                  <div class="dossier-kv-list">
                    <div class="dossier-kv"><span>考号</span><strong class="mono">{{ examNo || '—' }}</strong></div>
                    <div v-if="showTeamName" class="dossier-kv"><span>队名</span><strong>{{ teamName }}</strong></div>
                    <div class="dossier-kv"><span>学校</span><strong>{{ orgName || '—' }}</strong></div>
                    <div class="dossier-kv"><span>姓名</span><strong>{{ contestantName }}</strong></div>
                    <div class="dossier-kv"><span>性别</span><strong>{{ gender || '—' }}</strong></div>
                  </div>
                </div>
              </aside>
            </div>
          </div>

          <!-- Panel: PDF Statements (only when enabled in Admin) -->
          <div v-else-if="activePanel === 'pdf' && uiCfg.enable_statements" class="pane-scroll" style="display:flex;flex-direction:column;">
            <iframe
              v-if="statementPdfUrl"
              :src="statementPdfUrl"
              style="flex:1;width:100%;border:1px solid var(--border);border-radius:10px;background:#fff;"
            ></iframe>
            <div v-else class="oms-card" style="text-align:center;padding:48px;color:var(--muted);">
              暂无电子题面，请查阅纸质题册或返回评测系统。
            </div>
          </div>

          <!-- Panel: Print -->
          <div v-else-if="activePanel === 'print'" class="pane-scroll">
            <div class="oms-card" style="max-width:780px;margin:0 auto;">
              <h3 style="margin-top:0;">代码打印</h3>
              <div style="display:flex;gap:10px;margin-bottom:10px;">
                <input v-model="printFilename" class="oms-input" style="flex:1;" aria-label="文件名" placeholder="例如 main.cpp" />
                <select v-model="printLang" class="oms-input" style="width:140px;">
                  <option>C++</option><option>C</option><option>Java</option><option>Python</option>
                </select>
              </div>
              <textarea v-model="printCode" rows="12" class="oms-input mono" style="width:100%;box-sizing:border-box;" placeholder="在此粘贴需要打印的源代码..."></textarea>
              <div style="display:flex;align-items:center;gap:12px;margin-top:12px;">
                <button class="btn-blue" @click="submitPrint">提交打印</button>
                <span v-if="statusMsg" style="color:#059669;font-size:13px;">{{ statusMsg }}</span>
              </div>
            </div>
          </div>

          <!-- Panel: Helpdesk -->
          <div v-else-if="activePanel === 'help'" class="pane-scroll">
            <div class="oms-card" style="max-width:600px;margin:0 auto;">
              <h3 style="margin-top:0;">呼叫监考</h3>
              <select v-model="helpCategory" class="oms-input" style="width:100%;margin-bottom:10px;">
                <option value="IDENTITY_ISSUE">机位或身份信息有误</option>
                <option value="HARDWARE_FAULT">设备故障</option>
                <option value="PAPER_PEN">需要草稿纸或文具</option>
              </select>
              <textarea v-model="helpText" rows="5" class="oms-input" style="width:100%;box-sizing:border-box;" placeholder="补充说明（选填）"></textarea>
              <div style="display:flex;align-items:center;gap:12px;margin-top:12px;">
                <button class="btn-blue" @click="submitHelp">提交求助</button>
                <span v-if="statusMsg" style="color:#059669;font-size:13px;">{{ statusMsg }}</span>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- C. OMS LOCK / CHECK-IN / COUNTDOWN STAGE (Banner-Integrated + Floating Top-Right QR Button) -->
      <div v-else class="pane-scroll lock-stage-wrap">
        <!-- Floating Top-Right QR Trigger Button -->
        <button
          v-if="uiCfg.show_qr"
          class="floating-qr-btn"
          title="点击查看本机核验二维码"
          @click="showQrPopover = true"
        >
          机位核验二维码
        </button>

        <div class="lock-stage">
          <!-- Integrated Banner Header (Custom Banner Image or Ceremonial Default Gradient Banner) -->
          <div class="oms-banner-hero" :class="{ 'has-img': Boolean(bannerUrl && !bannerImgFailed) }">
            <img v-if="bannerUrl && !bannerImgFailed" :src="bannerUrl" :alt="contestName" class="banner-hero-img" @error="bannerImgFailed = true" />
            <div class="banner-hero-overlay">
              <span class="banner-badge">{{ roomName }} · {{ controlMode === 'AUTO' ? '按时间表自动' : controlMode === 'FREE' ? '准备期' : '手动推进' }}</span>
              <div class="banner-contest-title">{{ contestName }}</div>
            </div>
          </div>

          <div class="oms-grid" :class="{ single: !showSideDossier }">
            <!-- Left Primary Stage Card (Enlarged Microsoft YaHei / SimHei Typography) -->
            <section class="oms-card stage-main-card">
              <template v-if="state.current_stage === 'PRE_LOCKED' || state.current_stage === 'ARRIVAL_CHECKIN'">
                <div class="step-label">{{ state.current_stage === 'PRE_LOCKED' ? '待检录' : '到位检录' }}</div>
                <h1 class="stage-seat-hero">{{ seatCode }}</h1>
                <p class="stage-body-text">
                  {{ controlMode === 'AUTO' ? '请核对选手信息和机位号后确认到位。完成检录后，赛事将按时间表开始。' : '请核对选手信息和机位号后确认到位。' }}
                </p>
                <button class="btn-blue xl" @click="moveStage('NOTICE_READING')">确认到位</button>
              </template>

              <template v-else-if="state.current_stage === 'NOTICE_READING'">
                <h2 class="stage-h2">阅读须知</h2>
                <pre class="notice-pre">{{ state.bootstrap?.contest?.notice_markdown || '请遵守赛场纪律，诚信参赛。' }}</pre>
                <label class="stage-agree-label">
                  <input type="checkbox" v-model="noticeAgreed" /> 我已阅读并同意遵守赛事规则
                </label>
                <button class="btn-blue xl" :disabled="!noticeAgreed || noticeReadSec > 0" @click="moveStage('IDENTITY_VERIFY')">
                  {{ noticeReadSec > 0 ? `请阅读（${noticeReadSec} 秒）` : '核验身份' }}
                </button>
              </template>

              <template v-else-if="state.current_stage === 'IDENTITY_VERIFY'">
                <h2 class="stage-h2">身份核验</h2>
                <div style="display:grid;gap:14px;max-width:460px;margin:18px 0;">
                  <input v-model="verifyStudentNo" class="oms-input stage-input" aria-label="学号或准考证号" placeholder="学号或准考证号" />
                  <input v-model="verifyName" class="oms-input stage-input" :aria-label="participantTerms.verifyName" :placeholder="participantTerms.verifyName" />
                </div>
                <div v-if="statusMsg" style="color:#dc2626;margin-bottom:12px;font-size:15px;font-weight:700;">{{ statusMsg }}</div>
                <button class="btn-blue xl" @click="moveStage('COUNTDOWN_LOCKED', { student_no: verifyStudentNo, name: verifyName })">
                  提交核验
                </button>
              </template>

              <template v-else>
                <div style="text-align:center;padding:22px 0;">
                  <div class="step-label" :style="{ color: state.current_stage === 'PAUSED_LOCKED' ? '#dc2626' : '#059669' }">
                    {{ state.current_stage === 'ENDED_LOCKED' ? '已结束' : state.current_stage === 'PAUSED_LOCKED' ? (state.stage_message || '已暂停，请等待监考通知') : '即将开始' }}
                  </div>
                  <div class="oms-big-clock hero">{{ countdownText }}</div>
                  <div class="stage-countdown-sub">{{ contestName }}</div>

                  <div v-if="state.current_stage === 'COUNTDOWN_LOCKED'" class="countdown-tips-grid">
                    <div class="tip-card"><strong>检查键盘鼠标</strong><span>设备有故障时，请联系监考</span></div>
                    <div class="tip-card"><strong>准备答题</strong><span>开赛后可最小化窗口，使用本机编辑器</span></div>
                    <div class="tip-card"><strong>打印和求助</strong><span>打印代码或呼叫监考请打开「更多」</span></div>
                  </div>

                  <div v-else-if="state.current_stage === 'ENDED_LOCKED'" class="ended-notice-box">
                    请保管好证件和随身物品，按监考指引离场。请保持考试机开机。
                  </div>
                </div>
              </template>
            </section>

            <!-- Right Configurable OMS Candidate Dossier Card (No Duplicate Seat Code; Enlarged Name; No StudentNo/Seat Row) -->
            <aside v-if="showSideDossier" class="oms-card dossier-card">
              <div v-if="uiCfg.show_avatar" class="dossier-avatar-wrap">
                <img v-if="avatarUrl" :src="avatarUrl" class="dossier-avatar" alt="选手头像" />
                <div v-else class="dossier-avatar fallback">{{ avatarInitial }}</div>
              </div>
              <div v-if="uiCfg.show_contestant_info" class="dossier-info">
                <div class="dossier-name">{{ contestantName }}</div>
                <div class="dossier-kv-list">
                  <div class="dossier-kv"><span>考号</span><strong class="mono">{{ examNo || '—' }}</strong></div>
                  <div v-if="showTeamName" class="dossier-kv"><span>队名</span><strong>{{ teamName }}</strong></div>
                  <div class="dossier-kv"><span>学校</span><strong>{{ orgName || '—' }}</strong></div>
                  <div class="dossier-kv"><span>姓名</span><strong>{{ contestantName }}</strong></div>
                  <div class="dossier-kv"><span>性别</span><strong>{{ gender || '—' }}</strong></div>
                </div>
              </div>
            </aside>
          </div>
        </div>
      </div>
    </div>

    <!-- 3. SLIM OMS STATUS FOOTER (26px) -->
    <footer class="oms-footer">
      <span>{{ state.ws_connected ? '已连接服务器' : '正在重连' }} · {{ firewallBadgeText }}</span>
    </footer>

    <!-- DEMO MODE FLOATING SWITCHER (with live Avatar / QR / Info / Overview / Statements / Theme toggles!) -->
    <div v-if="state.demo_mode" class="demo-bar">
      <strong style="color:#f59e0b;">演示模式</strong>
      <button @click="demoSwitchStage('FREE_MODE')">自由</button>
      <button @click="demoSwitchStage('SEAT_REGISTRATION')">登记</button>
      <button @click="demoSwitchStage('PRE_LOCKED')">检录</button>
      <button @click="demoSwitchStage('COUNTDOWN_LOCKED')">倒计时</button>
      <button @click="demoSwitchStage('RUNNING')">答题浏览器</button>
      <span class="demo-sep">|</span>
      <label><input type="checkbox" :checked="uiCfg.show_avatar" @change="localUiOverride.show_avatar = ($event.target as HTMLInputElement).checked" />头像</label>
      <label><input type="checkbox" :checked="uiCfg.show_qr" @change="localUiOverride.show_qr = ($event.target as HTMLInputElement).checked" />二维码</label>
      <label><input type="checkbox" :checked="uiCfg.show_contestant_info" @change="localUiOverride.show_contestant_info = ($event.target as HTMLInputElement).checked" />选手信息</label>
      <label><input type="checkbox" :checked="uiCfg.enable_overview" @change="localUiOverride.enable_overview = ($event.target as HTMLInputElement).checked" />概览</label>
      <label><input type="checkbox" :checked="uiCfg.enable_statements" @change="localUiOverride.enable_statements = ($event.target as HTMLInputElement).checked" />题面</label>
      <button @click="localUiOverride.theme = uiCfg.theme === 'light' ? 'dark' : 'light'">
        {{ uiCfg.theme === 'light' ? '深色' : '浅色' }}
      </button>
    </div>

    <!-- MODAL: CODE PRINT DIALOG (Doc 15 §1.3 & prototype/client-exam.html) -->
    <div v-if="showPrintModal" class="modal-mask" @click.self="showPrintModal = false">
      <div class="dialog-card">
        <div class="dlg-head">
          <strong>代码打印</strong>
          <button class="close-x" @click="showPrintModal = false">✕</button>
        </div>

        <div class="quota-box">
          <div class="q-top">
            <span>已用 {{ printUsedPages }} / {{ printQuotaMax }} 页</span>
            <span :class="{ danger: isOverPrintQuota }">本次预计 {{ printEstimatedPages }} 页</span>
          </div>
          <div class="q-track">
            <div class="q-fill" :style="{ width: `${Math.min(100, Math.round((printUsedPages / Math.max(1, printQuotaMax)) * 100))}%` }" />
          </div>
        </div>

        <div class="tab-pills">
          <button :class="{ active: printInputTab === 'paste' }" @click="printInputTab = 'paste'">粘贴源代码</button>
          <button :class="{ active: printInputTab === 'file' }" @click="printInputTab = 'file'">选择文件</button>
        </div>

        <div v-if="printInputTab === 'file'" class="file-drop">
          <input type="file" accept=".c,.cpp,.cc,.cxx,.java,.py,.txt" @change="onPrintFileChosen" />
        </div>

        <div style="display:flex;gap:10px;margin:10px 0;">
          <input v-model="printFilename" class="oms-input" style="flex:1;" aria-label="文件名" placeholder="例如 main.cpp" />
          <select v-model="printLang" class="oms-input" style="width:130px;">
            <option>C++</option><option>C</option><option>Java</option><option>Python</option>
          </select>
        </div>
        <textarea v-model="printCode" rows="9" class="oms-input mono" style="width:100%;box-sizing:border-box;" placeholder="在此粘贴需要打印的源代码…"></textarea>

        <div v-if="printJobStage > 0" class="step-status">
          <span :class="{ done: printJobStage >= 1 }">已提交</span> →
          <span :class="{ done: printJobStage >= 2 }">排队中</span> →
          <span :class="{ done: printJobStage >= 3 }">已打印</span> →
          <span :class="{ done: printJobStage >= 4 }">已送到机位</span>
        </div>

        <div class="dlg-foot">
          <span v-if="isOverPrintQuota" style="color:#dc2626;font-size:12.5px;">超出页数上限，请减少打印内容</span>
          <span v-else-if="statusMsg" style="color:#059669;font-size:12.5px;">{{ statusMsg }}</span>
          <div style="flex:1" />
          <button class="btn-outline" @click="showPrintModal = false">关闭</button>
          <button class="btn-blue" :disabled="!printCode.trim() || isOverPrintQuota" @click="submitPrint">提交打印</button>
        </div>
      </div>
    </div>

    <!-- MODAL: 4-CARD HELPDESK CALL DIALOG (Doc 15 §1.3 & prototype/client-exam.html) -->
    <div v-if="showHelpModal" class="modal-mask" @click.self="showHelpModal = false">
      <div class="dialog-card" style="width:520px;">
        <div class="dlg-head">
          <strong>呼叫监考</strong>
          <button class="close-x" @click="showHelpModal = false">✕</button>
        </div>
        <div class="help-cards-grid">
          <button type="button" class="hc-item" :class="{ picked: helpCategory === 'HARDWARE_FAULT' }" @click="helpCategory = 'HARDWARE_FAULT'">
            <strong>设备故障</strong>
            <span>死机、断网、屏幕异常或申请换机</span>
          </button>
          <button type="button" class="hc-item" :class="{ picked: helpCategory === 'PERIPHERAL_SWAP' }" @click="helpCategory = 'PERIPHERAL_SWAP'">
            <strong>更换外设</strong>
            <span>按键失灵、鼠标卡顿申请更换</span>
          </button>
          <button type="button" class="hc-item" :class="{ picked: helpCategory === 'PAPER_PEN' }" @click="helpCategory = 'PAPER_PEN'">
            <strong>申领文具</strong>
            <span>补充空白草稿纸或签字笔</span>
          </button>
          <button type="button" class="hc-item" :class="{ picked: helpCategory === 'LEAVE_SEAT' }" @click="helpCategory = 'LEAVE_SEAT'">
            <strong>离座或核验</strong>
            <span>洗手间离座登记或信息核对</span>
          </button>
        </div>
        <textarea v-model="helpText" rows="3" class="oms-input" style="width:100%;box-sizing:border-box;margin-top:10px;" placeholder="补充说明（选填）"></textarea>
        <div class="dlg-foot">
          <button class="btn-outline" @click="showHelpModal = false">取消</button>
          <button class="btn-blue" @click="submitHelp">提交求助</button>
        </div>
      </div>
    </div>

    <!-- MODAL: CTRL+ALT+S ADMIN PIN SETTINGS (Doc 15 §1.5) -->
    <div v-if="showPinModal" class="modal-mask" @click.self="closeLocalSettings" @keydown.esc.stop="closeLocalSettings">
      <div class="dialog-card" style="width:420px;">
        <div class="dlg-head">
          <strong>本机设置</strong>
          <button class="close-x" @click="closeLocalSettings">✕</button>
        </div>
        <template v-if="!adminPinVerified">
          <p class="muted-p" style="margin:0 0 10px;font-size:13px;">输入维护口令后查看本机连接设置。</p>
          <input ref="adminPinField" v-model="adminPinInput" :disabled="adminPinChecking" type="password" class="oms-input" style="width:100%;box-sizing:border-box;" placeholder="输入维护口令" @keydown.enter="verifyAdminPin" @input="pinError = ''" />
          <div v-if="pinError" role="alert" style="color:#dc2626;font-size:13px;margin-top:8px;">{{ pinError }}</div>
          <div class="dlg-foot">
            <button class="btn-outline" @click="closeLocalSettings">取消</button>
            <button class="btn-blue" :disabled="adminPinChecking" @click="verifyAdminPin">{{ adminPinChecking ? '正在验证…' : '验证口令' }}</button>
          </div>
        </template>
        <template v-else>
          <div style="font-size:13px;display:flex;flex-direction:column;gap:8px;">
            <div>中心服务器：<strong class="mono">{{ state.server_base }}</strong>（{{ state.ws_connected ? '已连接' : '未连接' }}）</div>
            <div v-if="!state.ws_connected && state.ws_last_error?.message" style="color:#b42318;">最近错误：{{ state.ws_last_error.message }}<span v-if="state.ws_last_error.at" class="mono">（{{ new Date(state.ws_last_error.at).toLocaleTimeString() }}）</span></div>
            <div>本机标识：<strong class="mono">{{ state.client_id }}</strong></div>
            <div>绑定机位：<strong class="mono">{{ roomName }} · {{ seatCode }}</strong></div>
            <div>网络管控：<strong>{{ firewallBadgeText }}</strong></div>
          </div>
          <div class="dlg-foot">
            <button class="btn-blue" @click="closeLocalSettings">完成</button>
          </div>
        </template>
      </div>
    </div>

    <!-- SECONDARY EXIT CONFIRMATION DIALOG (Requires typing confirmation text) -->
    <div v-if="showExitConfirm" class="modal-mask">
      <div class="confirm-box">
        <h3 style="margin:0 0 8px;">退出考试？</h3>
        <p class="muted-p" style="margin:0 0 12px;">
          退出后，本机将与赛事服务器断开。你可以最小化窗口，继续使用本机编辑器。
        </p>
        <div class="exit-phrase-box">
          <label class="exit-phrase-label">
            输入 <strong class="exit-phrase-code">{{ EXIT_CONFIRM_PHRASE }}</strong> 确认退出。
          </label>
          <input
            v-model="exitConfirmInput"
            class="oms-input"
            style="width:100%;box-sizing:border-box;margin-top:6px;"
            :placeholder="EXIT_CONFIRM_PHRASE"
            autocomplete="off"
            @keydown.enter="confirmExitExam"
          />
          <div v-if="exitErrorMsg" style="color:#dc2626;font-size:12.5px;margin-top:6px;">{{ exitErrorMsg }}</div>
        </div>
        <div style="display:flex;justify-content:flex-end;gap:10px;margin-top:16px;">
          <button class="btn-outline" @click="cancelExitConfirm">取消</button>
          <button class="btn-danger" :disabled="!canConfirmExit" @click="confirmExitExam">退出考试</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* OMS Eye-Friendly Light Theme (Default) */
.oms-shell {
  --bg: #f1f5f9;
  --chrome: #e2e8f0;
  --surface: #ffffff;
  --surface-alt: #f8fafc;
  --border: #cbd5e1;
  --text: #0f172a;
  --muted: #475569;
  --accent: #2563eb;
  --accent-soft: #dbeafe;
  height: 100vh;
  width: 100vw;
  display: flex;
  flex-direction: column;
  background: var(--bg);
  color: var(--text);
  overflow: hidden;
}

.oms-shell[data-theme='dark'] {
  --bg: #0b1120;
  --chrome: #0f172a;
  --surface: #1e293b;
  --surface-alt: #0f172a;
  --border: #334155;
  --text: #f8fafc;
  --muted: #94a3b8;
  --accent: #3b82f6;
  --accent-soft: rgba(59, 130, 246, 0.22);
}

/* 1. OMS SINGLE-LINE CANDIDATE INFO STRIP (First glance = candidate info) */
.oms-topbar {
  height: 50px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-left: 14px;
  background: var(--chrome);
  border-bottom: 1px solid var(--border);
  -webkit-app-region: drag;
}
.oms-topbar.no-drag {
  -webkit-app-region: no-drag;
}

.top-left,
.top-right {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 100%;
  min-width: 0;
}
.top-left {
  flex: 1;
  overflow: hidden;
}

.uac-brand-fixed {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
}
.uac-brand-icon {
  width: 28px;
  height: 28px;
  border-radius: 6px;
  object-fit: contain;
  display: block;
  flex-shrink: 0;
}
.uac-brand-name {
  font-size: 15px;
  font-weight: 900;
  color: var(--text);
  letter-spacing: 0.4px;
  white-space: nowrap;
}
.top-v-sep {
  width: 1px;
  height: 22px;
  background: var(--border);
  flex-shrink: 0;
}

.top-brand-only {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.oms-logo {
  background: var(--accent);
  color: #fff;
  font-weight: 900;
  font-size: 12px;
  padding: 4px 8px;
  border-radius: 6px;
  letter-spacing: 0.8px;
}

.contest-title-inline {
  font-size: 16px;
  font-weight: 800;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* Single-Line Prominent Candidate Info Strip */
.top-avatar-wrap {
  flex-shrink: 0;
}
.top-avatar {
  width: 36px;
  height: 36px;
  border-radius: 8px;
  object-fit: cover;
  border: 2px solid var(--accent);
  display: block;
}
.top-avatar.fallback {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--accent);
  color: #fff;
  font-size: 17px;
  font-weight: 900;
}

.top-candidate-strip {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  -webkit-app-region: no-drag;
}
.hero-field {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  flex-shrink: 0;
}
.hf-label {
  font-size: 12.5px;
  font-weight: 700;
  color: var(--muted);
}
.hf-val {
  font-size: 16px;
  font-weight: 800;
  color: var(--text);
}
.hf-val.hero-name-em {
  font-size: 18px;
  font-weight: 900;
}
.hero-seat-badge {
  font-family: 'Microsoft YaHei', 'SimHei', monospace;
  font-size: 16px;
  font-weight: 900;
  background: var(--accent);
  color: #fff;
  padding: 3px 11px;
  border-radius: 6px;
  letter-spacing: 0.5px;
  flex-shrink: 0;
}
.hero-team-name {
  font-size: 20px;
  font-weight: 900;
  color: var(--text);
  flex-shrink: 0;
  max-width: 340px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hero-meta-inline {
  font-size: 14px;
  font-weight: 600;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}
.hero-info-chip {
  font-size: 13.5px;
  font-weight: 800;
  color: var(--text);
  background: var(--surface);
  border: 1px solid var(--border);
  padding: 2px 9px;
  border-radius: 6px;
  flex-shrink: 0;
}
.hero-oj-tag {
  font-family: monospace;
  font-size: 13px;
  font-weight: 700;
  color: var(--accent);
  background: var(--accent-soft);
  padding: 2px 8px;
  border-radius: 5px;
  flex-shrink: 0;
}

.top-timer {
  font-family: monospace;
  font-size: 15px;
  font-weight: 900;
  color: var(--accent);
  background: var(--surface);
  border: 1px solid var(--border);
  padding: 4px 10px;
  border-radius: 8px;
  white-space: nowrap;
}

/* Top-Right Dropdown Menu (Clean, No Tabs Occupied) */
.tools-menu-wrap {
  position: relative;
  -webkit-app-region: no-drag;
}
.tools-menu-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px;
  border-radius: 7px;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text);
  font-size: 13px;
  font-weight: 700;
  cursor: pointer;
}
.tools-menu-btn:hover,
.tools-menu-btn.open {
  border-color: var(--accent);
  color: var(--accent);
}
.tools-menu-btn .caret {
  font-size: 11px;
  opacity: 0.75;
}

.tools-dropdown {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  width: 210px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 6px;
  box-shadow: 0 14px 32px rgba(15, 23, 42, 0.2);
  z-index: 2000;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.menu-item {
  width: 100%;
  text-align: left;
  border: 0;
  background: transparent;
  color: var(--text);
  padding: 9px 10px;
  border-radius: 7px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}
.menu-item:hover {
  background: var(--surface-alt);
  color: var(--accent);
}
.menu-item.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 800;
}
.menu-item.highlight {
  background: var(--accent);
  color: #fff;
  font-weight: 800;
}
.menu-divider {
  height: 1px;
  background: var(--border);
  margin: 4px 6px;
}

.win-ctrl {
  -webkit-app-region: no-drag;
  width: 44px;
  height: 100%;
  border: 0;
  background: transparent;
  color: var(--text);
  font-size: 14px;
  cursor: pointer;
}
.win-ctrl:hover {
  background: rgba(100, 116, 139, 0.2);
}
.win-ctrl.win-close:hover {
  background: #e11d48;
  color: #fff;
}

.lock-chip {
  margin-right: 12px;
  font-size: 12px;
  font-weight: 700;
  padding: 3px 9px;
  border-radius: 999px;
  background: #fee2e2;
  color: #991b1b;
}

.qr-popover {
  position: fixed;
  top: 64px;
  right: 150px;
  z-index: 2100;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 12px;
  text-align: center;
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.22);
}
.close-x {
  border: 0;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  font-size: 14px;
}

.broadcast-bar {
  flex-shrink: 0;
  background: #d97706;
  color: #fff;
  padding: 7px 16px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
}
.bcast-ok {
  border: 0;
  background: rgba(0, 0, 0, 0.25);
  color: #fff;
  padding: 3px 10px;
  border-radius: 6px;
  cursor: pointer;
}

.oms-main {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.pane-col {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

/* 2. BROWSER NAVIGATION BAR (Chinese Labels + Read-only Real-time URL) */
.oms-navbar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 14px;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}

.nav-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 30px;
  padding: 0 11px;
  border: 1px solid var(--border);
  background: var(--surface-alt);
  color: var(--text);
  border-radius: 6px;
  font-size: 12.5px;
  font-weight: 700;
  cursor: pointer;
  white-space: nowrap;
}
.nav-btn:hover:not(:disabled) {
  border-color: var(--accent);
  color: var(--accent);
  background: var(--surface);
}
.nav-btn:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}
.nav-btn.home-btn {
  background: var(--accent-soft);
  border-color: transparent;
  color: var(--accent);
}
.nav-btn.home-btn:hover {
  background: var(--accent);
  color: #fff;
}

.url-readonly-wrap {
  flex: 1;
  min-width: 0;
  height: 30px;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 0 12px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--surface-alt);
}
.nav-blocked-pill {
  flex-shrink: 0;
  font-size: 11.5px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 999px;
  background: #fef3c7;
  color: #92400e;
  border: 1px solid #fcd34d;
  white-space: nowrap;
}
.url-lock-ic {
  font-size: 12px;
  opacity: 0.75;
  flex-shrink: 0;
}
.oms-url-readonly {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--muted);
  font-family: monospace;
  font-size: 12.5px;
  cursor: default;
  user-select: all;
}

.subpanel-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 16px;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}
.subpanel-title {
  font-size: 14px;
  color: var(--text);
}

.wv-box {
  flex: 1;
  min-height: 0;
  display: flex;
  background: #fff;
}
.wv-el {
  flex: 1;
  width: 100%;
  height: 100%;
}

.pane-scroll {
  flex: 1;
  min-height: 0;
  padding: 24px 32px;
  overflow: auto;
  box-sizing: border-box;
}

.lock-stage-wrap {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: center;
}

.floating-qr-btn {
  position: fixed;
  top: 64px;
  right: 24px;
  z-index: 1600;
  background: var(--accent);
  color: #fff;
  border: 1px solid rgba(255, 255, 255, 0.28);
  padding: 9px 18px;
  border-radius: 999px;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  font-size: 14.5px;
  font-weight: 800;
  cursor: pointer;
  box-shadow: 0 8px 22px rgba(37, 99, 235, 0.32);
}
.floating-qr-btn:hover {
  filter: brightness(1.08);
}

.qr-modal-box {
  background: var(--surface);
  color: var(--text);
  border: 2px solid var(--accent);
  border-radius: 16px;
  padding: 24px 28px;
  text-align: center;
  min-width: 300px;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.35);
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
}
.qr-modal-img {
  width: 220px;
  height: 220px;
  background: #fff;
  padding: 8px;
  border-radius: 12px;
  border: 1px solid var(--border);
}

.lock-stage {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 20px;
  max-width: 1180px;
  width: 100%;
  margin: 0 auto;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
}

.oms-banner-hero {
  position: relative;
  border-radius: 16px;
  overflow: hidden;
  border: 1px solid var(--border);
  background: linear-gradient(125deg, #1d4ed8 0%, #2563eb 52%, #0284c7 100%);
  min-height: 112px;
  display: flex;
  align-items: flex-end;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.09);
}
.oms-banner-hero.has-img {
  min-height: 176px;
}
.banner-hero-img {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.banner-hero-overlay {
  position: relative;
  z-index: 1;
  width: 100%;
  padding: 18px 28px;
  background: linear-gradient(to top, rgba(15, 23, 42, 0.72), rgba(15, 23, 42, 0.12));
  color: #ffffff;
}
.oms-banner-hero:not(.has-img) .banner-hero-overlay {
  background: transparent;
}
.banner-badge {
  display: inline-block;
  font-size: 13px;
  font-weight: 800;
  padding: 3px 12px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.22);
  color: #ffffff;
  margin-bottom: 6px;
  letter-spacing: 0.5px;
}
.banner-contest-title {
  font-size: 28px;
  font-weight: 900;
  letter-spacing: 0.6px;
  line-height: 1.25;
  text-shadow: 0 2px 10px rgba(0, 0, 0, 0.25);
}

.oms-grid {
  display: grid;
  grid-template-columns: 1.9fr 1fr;
  gap: 24px;
  align-items: stretch;
}
.oms-grid.single {
  grid-template-columns: 1fr;
  max-width: 840px;
  margin: 0 auto;
  width: 100%;
}

.oms-card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 16px;
  padding: 28px 32px;
  box-shadow: 0 4px 16px rgba(15, 23, 42, 0.06);
}

.stage-main-card {
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  display: flex;
  flex-direction: column;
  justify-content: center;
}

.mode-pill {
  display: inline-block;
  padding: 4px 10px;
  border-radius: 999px;
  background: #dbeafe;
  color: #1d4ed8;
  font-size: 12px;
  font-weight: 800;
}

.step-label {
  font-size: 17px;
  font-weight: 900;
  color: var(--accent);
  margin-bottom: 8px;
  letter-spacing: 0.4px;
}
.card-h2 {
  margin: 8px 0 12px;
  font-size: 24px;
}
.stage-h2 {
  margin: 6px 0 14px;
  font-size: 32px;
  font-weight: 900;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  color: var(--text);
}
.stage-seat-hero {
  margin: 4px 0 16px;
  font-size: 88px;
  font-weight: 950;
  font-family: 'Microsoft YaHei', 'SimHei', monospace;
  color: var(--accent);
  line-height: 1.05;
  letter-spacing: 2px;
}
.stage-body-text {
  color: var(--muted);
  font-size: 18px;
  line-height: 1.75;
  font-weight: 500;
  margin: 0 0 26px;
}
.stage-agree-label {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 18px 0;
  cursor: pointer;
  font-size: 17px;
  font-weight: 700;
}
.stage-input {
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  font-size: 17px;
  padding: 12px 16px;
}
.stage-countdown-sub {
  font-size: 22px;
  font-weight: 800;
  color: var(--muted);
  margin-top: 6px;
}
.oms-big-clock {
  font-family: monospace;
  font-size: 48px;
  font-weight: 900;
  color: var(--accent);
  letter-spacing: 3px;
  margin: 8px 0;
}
.oms-big-clock.hero {
  font-size: 92px;
  margin: 18px 0;
}
.muted-p {
  color: var(--muted);
  line-height: 1.65;
  font-size: 15px;
}

.notice-pre {
  white-space: pre-wrap;
  background: var(--surface-alt);
  border: 1px solid var(--border);
  padding: 18px 20px;
  border-radius: 10px;
  line-height: 1.8;
  font-size: 16.5px;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
}

.dossier-card {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 16px;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
}
.dossier-avatar {
  width: 96px;
  height: 96px;
  border-radius: 50%;
  object-fit: cover;
  border: 3px solid var(--accent);
}
.dossier-avatar.fallback {
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--accent);
  color: #fff;
  font-size: 40px;
  font-weight: 900;
}
.dossier-seat {
  font-family: monospace;
  font-size: 32px;
  font-weight: 900;
  color: var(--accent);
}
.dossier-name {
  font-size: 30px;
  font-weight: 900;
  line-height: 1.25;
  margin-top: 2px;
}
.dossier-info {
  width: 100%;
}
.dossier-kv-list {
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px dashed var(--border);
  display: flex;
  flex-direction: column;
  gap: 8px;
  text-align: left;
}
.dossier-kv {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  font-size: 15px;
}
.dossier-kv span {
  color: var(--muted);
  font-weight: 600;
  flex-shrink: 0;
}
.dossier-kv strong {
  color: var(--text);
  font-weight: 800;
  text-align: right;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dossier-meta {
  font-size: 15px;
  color: var(--muted);
  margin-top: 6px;
}
.dossier-oj {
  font-family: monospace;
  font-size: 14px;
  font-weight: 700;
  color: var(--accent);
  margin-top: 6px;
}
.dossier-qr {
  padding-top: 10px;
  border-top: 1px dashed var(--border);
  width: 100%;
}
.qr-img {
  width: 168px;
  height: 168px;
  background: #fff;
  padding: 6px;
  border-radius: 10px;
  border: 1px solid var(--border);
}
.qr-cap {
  font-size: 11.5px;
  color: var(--muted);
  margin-top: 6px;
}

.oms-input {
  padding: 9px 12px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--surface-alt);
  color: var(--text);
  font-size: 14px;
}
.mono { font-family: monospace; }

.btn-blue {
  background: var(--accent);
  color: #fff;
  border: 0;
  padding: 9px 18px;
  border-radius: 8px;
  font-weight: 700;
  font-size: 13.5px;
  cursor: pointer;
}
.btn-blue.lg { padding: 12px 26px; font-size: 15px; }
.btn-blue.xl {
  padding: 14px 30px;
  font-size: 18px;
  font-weight: 800;
  font-family: 'Microsoft YaHei', 'SimHei', sans-serif;
  border-radius: 10px;
  align-self: flex-start;
}
.btn-blue:disabled { opacity: 0.5; cursor: not-allowed; }

.btn-outline {
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--border);
  padding: 9px 16px;
  border-radius: 8px;
  font-weight: 700;
  font-size: 13.5px;
  cursor: pointer;
}
.btn-danger {
  background: #e11d48;
  color: #fff;
  border: 0;
  padding: 9px 18px;
  border-radius: 8px;
  font-weight: 700;
  cursor: pointer;
}
.btn-danger:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.exit-phrase-box {
  background: var(--surface-alt);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 10px 12px;
}
.exit-phrase-label {
  font-size: 13px;
  color: var(--text);
  display: block;
}
.exit-phrase-code {
  color: #e11d48;
  background: rgba(225, 29, 72, 0.1);
  padding: 1px 6px;
  border-radius: 4px;
}

.oms-footer {
  height: 26px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 14px;
  background: var(--chrome);
  border-top: 1px solid var(--border);
  font-size: 11.5px;
  color: var(--muted);
}

.demo-bar {
  position: fixed;
  bottom: 32px;
  right: 12px;
  z-index: 1500;
  background: rgba(15, 23, 42, 0.94);
  color: #fff;
  border: 1px solid #f59e0b;
  border-radius: 10px;
  padding: 6px 10px;
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  flex-wrap: wrap;
}
.demo-bar button {
  background: #334155;
  color: #fff;
  border: 0;
  padding: 3px 8px;
  border-radius: 5px;
  cursor: pointer;
}
.demo-bar label {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: pointer;
}
.demo-sep { color: #64748b; }

.modal-mask {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.65);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 2500;
}
.notice-mask { z-index: 2550; }
.notice-mask .ub-body { max-height: 55vh; overflow: auto; overflow-wrap: anywhere; }
.proctor-lock-mask { z-index: 2600; background: rgba(15, 23, 42, 0.92); }
.confirm-box {
  background: var(--surface);
  color: var(--text);
  border: 2px solid #e11d48;
  border-radius: 14px;
  padding: 22px 24px;
  width: 440px;
  max-width: 92vw;
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.35);
}

.disconnect-strip {
  flex-shrink: 0;
  background: #fef3c7;
  color: #92400e;
  border-bottom: 1px solid #fde68a;
  padding: 5px 16px;
  font-size: 12.5px;
  font-weight: 600;
  text-align: center;
}
.help-waiting-strip {
  flex-shrink: 0;
  background: #eff6ff;
  color: #1e40af;
  border-bottom: 1px solid #bfdbfe;
  padding: 6px 16px;
  font-size: 12.5px;
  font-weight: 600;
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.urgent-bcast-modal {
  width: min(560px, 92vw);
  background: var(--surface);
  color: var(--text);
  border: 2px solid #dc2626;
  border-radius: 16px;
  padding: 26px 28px;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.45);
}
.ub-tag {
  display: inline-block;
  padding: 3px 10px;
  border-radius: 999px;
  background: #fee2e2;
  color: #b91c1c;
  font-size: 12px;
  font-weight: 800;
  margin-bottom: 8px;
}
.urgent-bcast-modal h2 { margin: 0 0 10px; font-size: 20px; }
.ub-body {
  padding: 14px;
  border-radius: 10px;
  background: var(--surface-alt);
  border: 1px solid var(--border);
  font-size: 15px;
  line-height: 1.65;
  white-space: pre-wrap;
}
.ub-foot { margin-top: 18px; display: flex; justify-content: flex-end; }

.dialog-card {
  width: min(620px, 94vw);
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 20px 24px;
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.35);
}
.dlg-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px; font-size: 16px; }
.dlg-foot { margin-top: 14px; display: flex; align-items: center; justify-content: flex-end; gap: 10px; }

.quota-box {
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--surface-alt);
  border: 1px solid var(--border);
  margin-bottom: 10px;
}
.q-top { display: flex; justify-content: space-between; font-size: 12.5px; margin-bottom: 6px; font-weight: 600; }
.q-top .danger { color: #dc2626; }
.q-track { height: 6px; border-radius: 999px; background: var(--border); overflow: hidden; }
.q-fill { height: 100%; background: var(--accent); }

.tab-pills { display: inline-flex; gap: 6px; margin-bottom: 6px; }
.tab-pills button {
  border: 1px solid var(--border);
  background: var(--surface-alt);
  color: var(--text);
  padding: 5px 12px;
  border-radius: 6px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}
.tab-pills button.active { background: var(--accent); border-color: var(--accent); color: #fff; }
.file-drop { padding: 10px; border: 1px dashed var(--border); border-radius: 8px; margin-bottom: 6px; font-size: 12.5px; }
.step-status { margin-top: 10px; font-size: 12px; color: var(--muted); }
.step-status .done { color: #059669; font-weight: 700; }

.help-cards-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.hc-item {
  padding: 12px;
  border-radius: 10px;
  border: 1px solid var(--border);
  background: var(--surface-alt);
  color: var(--text);
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 4px;
  cursor: pointer;
}
.hc-item.picked { border-color: var(--accent); background: var(--accent-soft); }
.hc-item span { font-size: 12px; color: var(--muted); }

.countdown-tips-grid {
  margin-top: 22px;
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  text-align: left;
}
.tip-card {
  padding: 12px;
  border-radius: 10px;
  background: var(--surface-alt);
  border: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 13px;
}
.tip-card span { font-size: 12px; color: var(--muted); line-height: 1.45; }
.ended-notice-box {
  margin-top: 18px;
  padding: 14px 18px;
  border-radius: 10px;
  background: var(--surface-alt);
  border: 1px solid var(--border);
  font-size: 14px;
  color: var(--muted);
  line-height: 1.6;
}
</style>
