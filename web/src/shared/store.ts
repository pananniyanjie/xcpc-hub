import { reactive, computed } from 'vue'
import type { AuthSession, ContestAdminItem } from '@xcpc/shared'
import { apiFetch, SESSION_STORAGE_KEY } from './api'

export interface ToastItem {
  id: number
  type: 'info' | 'success' | 'warn' | 'error'
  text: string
}

const CONTEST_STORAGE_KEY = 'xcpc_hub_active_contest_v2'

function loadInitialSession(): AuthSession | null {
  try {
    const raw = localStorage.getItem(SESSION_STORAGE_KEY)
    return raw ? (JSON.parse(raw) as AuthSession) : null
  } catch {
    return null
  }
}

export const appState = reactive({
  session: loadInitialSession() as AuthSession | null,
  contests: [] as ContestAdminItem[],
  currentContestId: localStorage.getItem(CONTEST_STORAGE_KEY) || '',
  ntpOffsetMs: 0,
  ntpStatus: null as Record<string, any> | null,
  nowMs: Date.now(),
  loadingContests: false,
  toasts: [] as ToastItem[],
})

let toastSeq = 1
let clockTimer: number | null = null

export function notify(text: string, type: ToastItem['type'] = 'info') {
  const id = toastSeq++
  appState.toasts.push({ id, type, text })
  setTimeout(() => {
    const idx = appState.toasts.findIndex((t) => t.id === id)
    if (idx >= 0) appState.toasts.splice(idx, 1)
  }, 4200)
}

export const currentContest = computed<ContestAdminItem | null>(() => {
  return (
    appState.contests.find((c) => c.id === appState.currentContestId) ||
    appState.contests[0] ||
    null
  )
})

export const calibratedNowMs = computed(() => appState.nowMs + appState.ntpOffsetMs)

export function setCurrentContestId(cid: string) {
  appState.currentContestId = cid
  localStorage.setItem(CONTEST_STORAGE_KEY, cid)
}

export function saveAuthSession(sess: AuthSession | null) {
  appState.session = sess
  if (sess) {
    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(sess))
    if (sess.contest_id) {
      setCurrentContestId(sess.contest_id)
    }
  } else {
    localStorage.removeItem(SESSION_STORAGE_KEY)
  }
}

export async function syncServerTime() {
  try {
    const t0 = Date.now()
    const res = await apiFetch<{
      server_time_ms: number
      server_time_iso: string
      ntp_status: Record<string, any>
    }>('/api/v1/time')
    const t1 = Date.now()
    const rttHalf = Math.round((t1 - t0) / 2)
    appState.ntpOffsetMs = res.server_time_ms + rttHalf - t1
    appState.ntpStatus = res.ntp_status || null
  } catch {
    // Offline fallback uses local clock smoothly
  }
}

export async function loadContests() {
  appState.loadingContests = true
  try {
    const list = await apiFetch<ContestAdminItem[]>('/api/v1/contests')
    appState.contests = Array.isArray(list) ? list : []
    if (
      appState.contests.length > 0 &&
      !appState.contests.some((c) => c.id === appState.currentContestId)
    ) {
      setCurrentContestId(appState.contests[0].id)
    }
  } catch {
    // Fallback to public CLICS /api/contests if needed
    try {
      const pub = await apiFetch<any[]>('/api/contests')
      if (Array.isArray(pub) && pub.length > 0) {
        appState.contests = pub.map((c) => ({
          id: c.id,
          short_code: c.id.slice(-6),
          name: c.name,
          mode: 'multi_school',
          exam_mode: 'offline_ide',
          upstream_type: 'zjyycoj',
          start_time: c.start_time || '',
          duration_sec: 14400,
          freeze_duration_sec: 3600,
          penalty_minutes: c.penalty_time || 20,
          exam_stage: 'RUNNING',
          balloon_signoff_mode: 'MANUAL_SIGN',
          balloon_print_paused: false,
          resolver_visual_mode: 'BADGE_AND_PHOTO',
          banner_url: '',
          statement_pdf_url: '',
        }))
        if (!appState.currentContestId) {
          setCurrentContestId(appState.contests[0].id)
        }
      }
    } catch {
      // ignore
    }
  } finally {
    appState.loadingContests = false
  }
}

export function initGlobalRuntime() {
  if (clockTimer !== null) return
  clockTimer = window.setInterval(() => {
    appState.nowMs = Date.now()
  }, 500)
  void syncServerTime()
  void loadContests()
  window.setInterval(() => {
    void syncServerTime()
  }, 30000)
}
