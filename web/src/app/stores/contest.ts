import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, getStoredToken } from '@/app/api/client'
import { formatDurationClock } from '@/app/i18n/enums'

export interface ContestItem {
  id: string
  name: string
  formal_name?: string
  short_name?: string
  subtitle?: string
  organizer?: string
  venue_name?: string
  start_time?: string
  duration?: string
  duration_seconds?: number
  scoreboard_freeze_duration?: string
  freeze_seconds?: number
  penalty_time?: number
  exam_stage?: string
  control_mode?: string
  participation_mode?: 'team' | 'individual'
  max_members_per_team?: number
  min_members_per_team?: number
  exam_target_url?: string
  print_quota_pages?: number
  balloon_signoff_mode?: string
  balloon_print_paused?: boolean
  coach_live_enabled?: boolean
  coach_live_period?: string
  coach_live_delay_sec?: number
  coach_live_audio?: boolean
  coach_live_max_streams?: number
  resolver_visual_mode?: string
  banner_url?: string
  problems?: ProblemItem[]
  [key: string]: any
}

export interface ProblemItem {
  id: string
  label: string
  name?: string
  title?: string
  color?: string
  rgb?: string
  ordinal?: number
  test_data_count?: number
}

export interface RoomItem {
  id: string
  name: string
  building?: string
  floor?: string
  rows?: number
  cols?: number
  seat_count?: number
  normal_count?: number
  spare_count?: number
  broken_count?: number
  layout_json?: any
  /** 平面图场景元素（讲台、门、过道、文字、图片等） */
  vector_elements?: RoomMapElement[]
  width_px?: number
  height_px?: number
}

export interface RoomMapElement { id: string; type: string; x: number; y: number; w: number; h: number; label?: string; src?: string; size?: number; color?: string }

function parseDurationToSec(dur?: string, fallbackSec?: number): number {
  if (typeof fallbackSec === 'number' && fallbackSec > 0) return fallbackSec
  if (!dur) return 18000
  const parts = dur.split(':').map((n) => Number(n))
  if (parts.length === 3 && parts.every((n) => !Number.isNaN(n))) {
    return parts[0] * 3600 + parts[1] * 60 + Math.floor(parts[2])
  }
  const hMatch = dur.match(/(\d+)h/)
  const mMatch = dur.match(/(\d+)m/)
  const sMatch = dur.match(/(\d+)s/)
  if (hMatch || mMatch || sMatch) {
    return (
      (hMatch ? Number(hMatch[1]) * 3600 : 0) +
      (mMatch ? Number(mMatch[1]) * 60 : 0) +
      (sMatch ? Number(sMatch[1]) : 0)
    )
  }
  return 18000
}

export const useContestStore = defineStore('contest', () => {
  const contests = ref<ContestItem[]>([])
  const currentContestId = ref<string>(localStorage.getItem('xcpc_contest_id') || '')
  const rooms = ref<RoomItem[]>([])
  const problems = ref<ProblemItem[]>([])
  const clockOffsetMs = ref<number>(0)
  const clockSynced = ref<boolean>(false)
  const nowTickMs = ref<number>(Date.now())
  const loading = ref<boolean>(false)

  let tickTimer: ReturnType<typeof setInterval> | null = null

  function startClockTicker() {
    if (tickTimer) return
    tickTimer = setInterval(() => {
      nowTickMs.value = Date.now() + clockOffsetMs.value
    }, 1000)
  }

  startClockTicker()

  const calibratedNowMs = computed(() => nowTickMs.value)

  const currentContest = computed<ContestItem | null>(() => {
    if (!contests.value.length) return null
    return contests.value.find((c) => c.id === currentContestId.value) || contests.value[0] || null
  })

  const currentStage = computed(() => currentContest.value?.exam_stage || 'PREP')

  const remainingSeconds = computed(() => {
    const c = currentContest.value
    if (!c || !c.start_time) return 0
    const startMs = Date.parse(c.start_time)
    if (Number.isNaN(startMs)) return 0
    const durSec = parseDurationToSec(c.duration, c.duration_seconds)
    const now = calibratedNowMs.value
    if (now < startMs) {
      return Math.max(0, Math.floor((startMs - now) / 1000))
    }
    const endMs = startMs + durSec * 1000
    return Math.max(0, Math.floor((endMs - now) / 1000))
  })

  const countdownText = computed(() => formatDurationClock(remainingSeconds.value))

  /** 距离封榜的秒数；未配置封榜、未开赛或已过封榜时刻时为 null */
  const freezeRemainingSeconds = computed<number | null>(() => {
    const c = currentContest.value
    if (!c || !c.start_time) return null
    const startMs = Date.parse(c.start_time)
    if (Number.isNaN(startMs)) return null
    const freezeSec = typeof c.freeze_seconds === 'number' && c.freeze_seconds > 0
      ? c.freeze_seconds
      : c.scoreboard_freeze_duration ? parseDurationToSec(c.scoreboard_freeze_duration, 0) : 0
    if (!freezeSec) return null
    const freezeAt = startMs + (parseDurationToSec(c.duration, c.duration_seconds) - freezeSec) * 1000
    const now = calibratedNowMs.value
    if (now < startMs || now >= freezeAt) return null
    return Math.floor((freezeAt - now) / 1000)
  })

  const isBeforeStart = computed(() => {
    const c = currentContest.value
    if (!c?.start_time) return true
    const startMs = Date.parse(c.start_time)
    return !Number.isNaN(startMs) && calibratedNowMs.value < startMs
  })

  async function syncServerClock() {
    try {
      const t0 = Date.now()
      const res = await api.get<{ server_time?: string; unix_ms?: number }>('/api/v1/time')
      const t1 = Date.now()
      const rttHalf = Math.round((t1 - t0) / 2)
      const srvMs = res.unix_ms || (res.server_time ? Date.parse(res.server_time) : t1)
      if (!Number.isNaN(srvMs)) {
        clockOffsetMs.value = srvMs + rttHalf - t1
        nowTickMs.value = Date.now() + clockOffsetMs.value
        clockSynced.value = true
      }
    } catch {
      clockSynced.value = false
    }
  }

  function applyServerClockMs(unixMs: number) {
    if (!unixMs || Number.isNaN(unixMs)) return
    clockOffsetMs.value = unixMs - Date.now()
    nowTickMs.value = unixMs
    clockSynced.value = true
  }

  async function refreshContests(): Promise<ContestItem[]> {
    loading.value = true
    try {
      const res = await api.get<ContestItem[] | { contests?: ContestItem[] }>('/api/v1/contests')
      // 后端字段为 duration_sec / freeze_duration_sec / location，这里统一成前端使用的名称
      const list = (Array.isArray(res) ? res : res.contests || []).map((c) => ({
        ...c,
        duration_seconds: c.duration_seconds ?? (typeof c.duration_sec === 'number' ? c.duration_sec : undefined),
        freeze_seconds: c.freeze_seconds ?? (typeof c.freeze_duration_sec === 'number' ? c.freeze_duration_sec : undefined),
        venue_name: c.venue_name || c.location || undefined,
        short_name: c.short_name || c.short_code || undefined,
        penalty_time: c.penalty_time ?? c.penalty_minutes,
      }))
      contests.value = list
      if (list.length > 0 && (!currentContestId.value || !list.some((c) => c.id === currentContestId.value))) {
        setCurrentContest(list[0].id)
      } else if (currentContestId.value) {
        await Promise.all([refreshRooms(), refreshProblems()])
      }
      return list
    } catch {
      return contests.value
    } finally {
      loading.value = false
    }
  }

  async function refreshRooms(): Promise<RoomItem[]> {
    // 机房列表需要登录；公开页面（门户、登录页、大屏）不请求，避免日志里一串 401
    if (!getStoredToken()) return rooms.value
    try {
      const cid = currentContestId.value
      const q = cid ? `?contest_id=${encodeURIComponent(cid)}` : ''
      const res = await api.get<RoomItem[] | { rooms?: RoomItem[] }>(`/api/v1/rooms${q}`)
      rooms.value = Array.isArray(res) ? res : res.rooms || []
      return rooms.value
    } catch {
      return rooms.value
    }
  }

  async function refreshProblems(): Promise<ProblemItem[]> {
    const cid = currentContestId.value
    if (!cid) return []
    try {
      const res = await api.get<ProblemItem[] | { problems?: ProblemItem[] }>(`/api/contests/${encodeURIComponent(cid)}/problems`)
      problems.value = Array.isArray(res) ? res : res.problems || []
      return problems.value
    } catch {
      return problems.value
    }
  }

  function setCurrentContest(id: string) {
    currentContestId.value = id
    if (id) {
      localStorage.setItem('xcpc_contest_id', id)
      refreshRooms()
      refreshProblems()
    }
  }

  function patchContestStage(contestId: string, patch: Partial<ContestItem>) {
    const idx = contests.value.findIndex((c) => c.id === contestId)
    if (idx >= 0) {
      contests.value[idx] = { ...contests.value[idx], ...patch }
    }
  }

  return {
    contests,
    currentContestId,
    currentContest,
    currentStage,
    rooms,
    problems,
    clockOffsetMs,
    clockSynced,
    calibratedNowMs,
    remainingSeconds,
    countdownText,
    freezeRemainingSeconds,
    isBeforeStart,
    loading,
    syncServerClock,
    applyServerClockMs,
    refreshContests,
    refreshRooms,
    refreshProblems,
    setCurrentContest,
    patchContestStage,
  }
})
