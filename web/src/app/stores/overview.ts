import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from './contest'
import { useRealtimeStore } from './realtime'
import { useSessionStore } from './session'

export interface OverviewTodo {
  id: string
  kind: 'alert' | 'ticket' | 'balloon' | 'printer' | 'device' | string
  tone: 'danger' | 'warn' | 'idle' | string
  badge: string
  title: string
  detail?: string
  seat_code?: string
  team_name?: string
  team_id?: string
  room_id?: string
  severity?: string
  category?: string
  created_at?: string
  action_label?: string
  action_route?: string
}
export type SeatState = 'danger' | 'warn' | 'offline' | 'normal' | 'empty' | 'spare'
export interface OverviewRoom {
  room_id: string
  room_name: string
  seat_count: number
  online_count: number
  danger_count: number
  warn_count: number
  ticket_count: number
  print_paused: boolean
  seats?: { seat_code: string; state: SeatState }[]
}
export interface OverviewJudgement {
  submission_id: string
  submit_time: string
  seat_code: string
  team_name: string
  problem_label: string
  problem_rgb: string
  judgement_type: string
  is_first_blood: boolean
}
export interface OverviewUpstream {
  type?: string
  running?: boolean
  pending_judge?: number
  events_synced?: number
  last_error?: string
  last_sync_at?: string
  lag_sec?: number
}
export interface OverviewData {
  start_time?: string
  duration_sec?: number
  freeze_duration_sec?: number
  control_mode?: string
  checkin_at?: string
  metrics?: Record<string, number>
  todos?: OverviewTodo[]
  rooms?: OverviewRoom[]
  recent_judgements?: OverviewJudgement[]
  absent_seats?: string[]
  upstream?: OverviewUpstream
  system?: { ntp_status?: any; db_healthy?: boolean; online_printers?: number; total_printers?: number }
}

/**
 * 赛况总览数据（GET /contests/{cid}/overview）的共享缓存。
 * 控制台外壳用它显示侧栏告警 / 工单计数，总览页用它渲染全部卡片，二者始终一致。
 * 实时事件很密集，合并为最多每 2 秒刷新一次。
 */
export const useOverviewStore = defineStore('overview', () => {
  const contest = useContestStore()
  const session = useSessionStore()
  const realtime = useRealtimeStore()

  const data = ref<OverviewData>({})
  const loading = ref(false)
  const loadedFor = ref('')
  /** 本次刷新中新出现的评测记录，用于插入高亮 */
  const freshJudgements = ref<Set<string>>(new Set())
  let seenJudgements = new Set<string>()
  let timer: ReturnType<typeof setTimeout> | null = null
  let started = false

  const metrics = computed(() => data.value.metrics || {})

  async function load() {
    const cid = contest.currentContestId
    if (!cid || !session.hasPerm('overview.view')) return
    loading.value = true
    try {
      const res = await api.get<OverviewData>(`/api/v1/contests/${encodeURIComponent(cid)}/overview`)
      if (cid !== contest.currentContestId) return
      const ids = (res.recent_judgements || []).map((j) => j.submission_id)
      // 首次加载不高亮；之后新出现的记录高亮 2.4 秒
      const fresh = loadedFor.value === cid ? ids.filter((id) => !seenJudgements.has(id)) : []
      seenJudgements = new Set(ids)
      freshJudgements.value = new Set(fresh)
      if (fresh.length) setTimeout(() => (freshJudgements.value = new Set()), 2400)
      data.value = res
      loadedFor.value = cid
    } catch {
      // 保留上一次数据；网络断开时顶部横幅已提示
    } finally {
      loading.value = false
    }
  }

  function scheduleReload(delay = 2000) {
    if (timer) return
    timer = setTimeout(() => {
      timer = null
      load()
    }, delay)
  }

  /** 由控制台外壳调用一次：随赛事切换重新加载，并监听实时事件 */
  function start() {
    if (started) return
    started = true
    watch(
      () => contest.currentContestId,
      (cid) => {
        if (cid !== loadedFor.value) data.value = {}
        load()
      },
      { immediate: true },
    )
    realtime.on('*', () => scheduleReload())
  }

  return { data, metrics, loading, freshJudgements, load, scheduleReload, start }
})
