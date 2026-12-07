<script setup lang="ts">
/**
 * 赛况总览（原型 prototype/console-overview.html，设计 05 §1）
 * 只回答「现在是否正常、哪里需要我」：比赛日视图 / 赛前就绪清单 两种视图。
 * 数据来源：GET /contests/{cid}/overview、GET /contests/{cid}/readiness（均为真实数据，不做前端兜底编造）。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NButton, NInput, NTooltip, useDialog } from 'naive-ui'
import {
  Users, Code2, Send, Monitor, Megaphone, Tv, ArrowRight, ShieldAlert, Hand, WifiOff,
  Printer, Check, X, AlertTriangle, RefreshCw, CircleDashed, Info, Video,
} from 'lucide-vue-next'
import { h } from 'vue'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useOverviewStore } from '@/app/stores/overview'
import type { OverviewRoom, OverviewTodo, SeatState } from '@/app/stores/overview'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { useTerms } from '@/app/i18n/useTerms'
import { judgementLabel, formatRelativeTime, formatDurationClock } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import StatCard from '@/components/ui/StatCard.vue'
import Segmented from '@/components/ui/Segmented.vue'
import StagePill from '@/components/StagePill.vue'
import StatusDot from '@/components/StatusDot.vue'
import BalloonDot from '@/components/BalloonDot.vue'
import EmptyState from '@/components/EmptyState.vue'
import QuickBroadcastModal from '@/components/QuickBroadcastModal.vue'

interface ReadinessItem {
  key: string
  title: string
  status: 'done' | 'fail' | 'warn' | 'todo'
  summary: string
  owner?: string
  action_label?: string
  action_route?: string
  /** 有值时按钮直接调用该接口（相对 /contests/{cid}），如“指令通道”检测 */
  action_api?: string
}

const router = useRouter()
const dialog = useDialog()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const overview = useOverviewStore()
const dock = useVideoDockStore()
const { terms } = useTerms()

const view = ref<'live' | 'ready'>('live')
const ov = computed(() => overview.data)
const readiness = ref<ReadinessItem[]>([])
const loading = computed(() => overview.loading || readinessLoading.value)
const readinessLoading = ref(false)
const showBroadcast = ref(false)
const broadcastRoom = ref<string | undefined>(undefined)
let offWs: (() => void) | null = null
let readinessTimer: ReturnType<typeof setTimeout> | null = null

const isPrepStage = computed(() => ['PREP', 'FREE_MODE', 'SEAT_REGISTRATION', 'PRE_LOCKED'].includes(contest.currentStage))
const m = computed(() => ov.value.metrics || {})

async function loadReadiness() {
  const cid = contest.currentContestId
  if (!cid) return
  readinessLoading.value = true
  try {
    const r = await api.get<{ items?: ReadinessItem[] }>(`/api/v1/contests/${encodeURIComponent(cid)}/readiness`)
    if (cid === contest.currentContestId) readiness.value = r.items || []
  } catch {
    // 保留上一次结果
  } finally {
    readinessLoading.value = false
  }
}

function loadData() {
  overview.load()
  loadReadiness()
}

watch(
  () => contest.currentContestId,
  () => {
    view.value = isPrepStage.value ? 'ready' : 'live'
    readiness.value = []
    loadReadiness()
  },
  { immediate: true },
)
onMounted(() => {
  // 总览数据由共享 store 统一刷新；就绪清单只在赛前视图可见时随事件刷新
  offWs = realtime.on('*', () => {
    if (view.value !== 'ready' || readinessTimer) return
    readinessTimer = setTimeout(() => {
      readinessTimer = null
      loadReadiness()
    }, 3000)
  })
})
onBeforeUnmount(() => {
  offWs?.()
  if (readinessTimer) clearTimeout(readinessTimer)
})

/* ---------------- 阶段时间轴 ---------------- */
const timeline = computed(() => {
  const startMs = ov.value.start_time ? Date.parse(ov.value.start_time) : NaN
  const dur = ov.value.duration_sec || 0
  if (Number.isNaN(startMs) || dur <= 0) return null
  const frz = ov.value.freeze_duration_sec || 0
  const endMs = startMs + dur * 1000
  const freezeMs = frz > 0 ? endMs - frz * 1000 : null
  const now = contest.calibratedNowMs
  // 已进入检录时，时间轴从检录时刻开始（原型：检录 → 开赛 → 封榜 → 结束）；检录早于开赛 3 小时以上不画，避免挤压
  const checkinRaw = ov.value.checkin_at ? Date.parse(ov.value.checkin_at) : NaN
  const checkinMs = !Number.isNaN(checkinRaw) && checkinRaw < startMs && startMs - checkinRaw < 3 * 3600_000 ? checkinRaw : null
  const axisStart = checkinMs ?? startMs
  const pct = (t: number) => Math.max(0, Math.min(100, ((t - axisStart) / (endMs - axisStart)) * 100))
  const hhmm = (t: number) => {
    const d = new Date(t)
    return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  }
  const nodes = [
    ...(checkinMs ? [{ label: '检录', time: hhmm(checkinMs), left: 0, passed: true }] : []),
    { label: '开赛', time: hhmm(startMs), left: pct(startMs), passed: now >= startMs },
    ...(freezeMs ? [{ label: '封榜', time: hhmm(freezeMs), left: pct(freezeMs), passed: now >= freezeMs }] : []),
    { label: '结束', time: hhmm(endMs), left: 100, passed: now >= endMs },
  ]
  const toFreeze = freezeMs && now < freezeMs ? Math.floor((freezeMs - now) / 1000) : null
  const toEnd = now < endMs ? Math.floor((endMs - Math.max(now, startMs)) / 1000) : 0
  const toStart = now < startMs ? Math.floor((startMs - now) / 1000) : null
  let nextStep = ''
  if (toStart !== null) nextStep = `${hhmm(startMs)} 开赛`
  else if (freezeMs && now < freezeMs) nextStep = `${hhmm(freezeMs)} 封榜`
  else if (now < endMs) nextStep = `${hhmm(endMs)} 结束`
  return {
    nodes,
    nowPct: pct(now),
    nowLabel: hhmm(now),
    freezePct: freezeMs ? pct(freezeMs) : null,
    toFreeze,
    toEnd,
    toStart,
    nextStep,
    started: now >= axisStart,
  }
})

const autoMode = computed(() => (ov.value.control_mode || 'AUTO') === 'AUTO')

/* ---------------- 待办 ---------------- */
const TODO_ICON: Record<string, Component> = {
  alert: ShieldAlert,
  ticket: Hand,
  balloon: Send,
  printer: Printer,
  device: WifiOff,
}
const todos = computed(() => ov.value.todos || [])
const busyTodo = ref('')
function todoMeta(t: OverviewTodo): string {
  return [t.seat_code, t.team_name, t.detail, t.created_at ? formatRelativeTime(t.created_at, contest.calibratedNowMs) : '']
    .filter(Boolean)
    .join(' · ')
}
function canViewFeed(t: OverviewTodo) {
  return t.kind === 'alert' && !!t.seat_code && session.hasPerm(['proctor.wall', 'alert.view'])
}
/** 告警待办：在右下角悬浮画面窗中打开该机位直播，无需离开总览 */
function viewFeed(t: OverviewTodo) {
  dock.openSeat({
    seatId: t.seat_code!,
    roomId: t.room_id,
    teamId: t.team_id,
    teamName: t.team_name,
    severity: t.tone === 'danger' ? 'danger' : 'warn',
  })
}
/** 工单待办：就地接单，可在提示中撤销；其余待办跳转到对应页面处理 */
async function runTodo(t: OverviewTodo) {
  const cid = contest.currentContestId
  if (t.kind === 'ticket' && cid && session.hasPerm('ticket.handle')) {
    const base = `/api/v1/contests/${encodeURIComponent(cid)}/helpdesk/${encodeURIComponent(t.id)}`
    busyTodo.value = t.id
    try {
      await api.post(`${base}/accept`, {})
      toast.ok(`已接单：${t.seat_code || ''} ${t.title}`.trim(), async () => {
        try {
          await api.post(`${base}/release`, {})
          toast.info('已撤销接单，工单退回待处理')
        } catch (err: any) {
          toast.error(err?.message || '撤销失败')
        }
        overview.load()
      })
      overview.load()
    } catch (err: any) {
      toast.error(err?.message || '接单失败，请重试')
    } finally {
      busyTodo.value = ''
    }
    return
  }
  go(t.action_route)
}
const readyBusy = ref('')
async function runReadyAction(it: ReadinessItem) {
  if (!it.action_api) {
    go(it.action_route)
    return
  }
  const cid = contest.currentContestId
  if (!cid || readyBusy.value) return
  readyBusy.value = it.key
  try {
    const res = await api.post<{ targets?: number }>(`/api/v1/contests/${encodeURIComponent(cid)}${it.action_api}`, {})
    toast.ok(`已向 ${res?.targets ?? 0} 台考试机下发检测指令，约 30 秒内出结果`)
    await loadReadiness()
    // 回执陆续到达，稍后再刷新两次
    setTimeout(loadReadiness, 8000)
    setTimeout(loadReadiness, 32000)
  } catch (err: any) {
    toast.error(err?.message || '检测失败，请重试')
  } finally {
    readyBusy.value = ''
  }
}
function openBroadcast(roomId?: string) {
  broadcastRoom.value = roomId
  showBroadcast.value = true
}

/* ---------------- 机房卡 ---------------- */
const rooms = computed(() => ov.value.rooms || [])
function roomTone(r: OverviewRoom): { tone: 'ok' | 'warn' | 'danger'; label: string } {
  if (r.danger_count > 0) return { tone: 'danger', label: '高危' }
  if (r.warn_count > 0 || r.ticket_count > 0 || r.online_count < r.seat_count || r.print_paused) return { tone: 'warn', label: '关注' }
  return { tone: 'ok', label: '正常' }
}
/** 机位点阵：逐机位真实状态（接口 rooms[].seats，与监考中心座位墙同一套判定） */
const DOT_CLASS: Record<SeatState, string> = {
  danger: 'animate-seat-blink bg-danger',
  warn: 'bg-warn',
  offline: 'bg-gray-300',
  normal: 'bg-ok opacity-55',
  empty: 'bg-gray-100',
  spare: 'bg-gray-100',
}
const DOT_LABEL: Record<SeatState, string> = {
  danger: '高危', warn: '关注', offline: '离线', normal: '正常', empty: '空位', spare: '备用',
}

/* ---------------- 签到 ---------------- */
const absentText = computed(() => {
  const list = ov.value.absent_seats || []
  const missing = (m.value.total_teams ?? 0) - (m.value.checked_in ?? 0)
  if (!list.length) return ''
  return list.slice(0, 3).join('、') + (missing > 3 ? ` 等 ${missing} ${terms.value.unitSuffix}` : '')
})

/* ---------------- 实时评测：新记录置顶并短暂高亮 ---------------- */
const judgements = computed(() => (ov.value.recent_judgements || []).slice(0, 9))
function verdictClass(j: string) {
  if (j === 'AC') return 'text-ok-text'
  if (j === 'PENDING') return 'text-ink-3'
  if (j === 'TLE' || j === 'MLE' || j === 'OLE') return 'text-warn-text'
  return 'text-danger-text'
}
function clockOf(iso: string) {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return '—'
  const d = new Date(t)
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((v) => String(v).padStart(2, '0')).join(':')
}

/* ---------------- 系统 / 评测同步 ---------------- */
const sys = computed(() => ov.value.system || {})
const up = computed(() => ov.value.upstream || {})
const UPSTREAM_LABEL: Record<string, string> = {
  zjyycoj: 'ZJYYCOJ',
  domjudge: 'DOMjudge',
  replay: '回放数据',
  manual: '未对接（手动）',
}
const upstreamState = computed<{ tone: 'ok' | 'warn' | 'danger' | 'muted'; label: string }>(() => {
  const u = up.value
  if (!u.type || u.type === 'manual') return { tone: 'muted', label: '未对接' }
  if (u.last_error) return { tone: 'danger', label: '同步异常' }
  if (!u.running) return { tone: 'warn', label: '未运行' }
  if ((u.lag_sec ?? 0) > 30) return { tone: 'warn', label: '延迟偏高' }
  return { tone: 'ok', label: '同步正常' }
})
const lastSyncText = computed(() => {
  const t = up.value.last_sync_at
  if (!t) return '尚未同步'
  const sec = Math.max(0, Math.round((contest.calibratedNowMs - Date.parse(t)) / 1000))
  if (Number.isNaN(sec)) return '—'
  return sec < 60 ? `${sec} 秒前` : formatRelativeTime(t, contest.calibratedNowMs)
})

/* ---------------- 就绪清单 ---------------- */
const readyDone = computed(() => readiness.value.filter((i) => i.status === 'done').length)
const readyFail = computed(() => readiness.value.filter((i) => i.status === 'fail').length)
const readyWarn = computed(() => readiness.value.filter((i) => i.status === 'warn' || i.status === 'todo').length)
const readyPct = computed(() => (readiness.value.length ? (readyDone.value / readiness.value.length) * 100 : 0))
const READY_ICON: Record<string, { cls: string; icon: Component }> = {
  done: { cls: 'done', icon: Check },
  fail: { cls: 'fail', icon: X },
  warn: { cls: 'warn', icon: AlertTriangle },
  todo: { cls: 'todo', icon: CircleDashed },
}
const startCountdown = computed(() => {
  const s = timeline.value?.toStart
  if (s == null) return ''
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const mm = Math.floor((s % 3600) / 60)
  return d > 0 ? `${d} 天 ${h} 小时` : h > 0 ? `${h} 小时 ${mm} 分钟` : `${mm} 分钟`
})

function go(path?: string) {
  if (path) router.push(path)
}

/**
 * 开始检录：二次确认后调用 POST /stage/next。
 * 按时间表自动运行时，服务器要求「强制执行 + 理由」，这里在确认框里直接填写理由。
 */
function startCheckin() {
  const cid = contest.currentContestId
  if (!cid) return
  const reason = ref('')
  const needReason = autoMode.value
  const d = dialog.warning({
    title: '开始检录',
    content: () =>
      h('div', { class: 'flex flex-col gap-3' }, [
        h('div', `所有考试机将进入检录界面，${terms.value.entries}可以扫码签到。确认现在开始检录吗？`),
        needReason
          ? h('div', { class: 'flex flex-col gap-1.5' }, [
              h('span', { class: 'text-[13px] text-ink-3' }, '当前按时间表自动运行，提前手动开始需填写理由（记入操作日志）'),
              h(NInput, {
                value: reason.value,
                'onUpdate:value': (v: string) => (reason.value = v),
                placeholder: '例如：选手已全部到场，提前开始检录',
              }),
            ])
          : null,
      ]),
    positiveText: '开始检录',
    negativeText: '取消',
    onPositiveClick: async () => {
      if (needReason && !reason.value.trim()) {
        toast.warn('请填写提前开始的理由')
        return false
      }
      d.loading = true
      try {
        await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/stage/next`, {
          target_stage: 'ARRIVAL_CHECKIN',
          force: needReason,
          reason: reason.value.trim(),
        })
        contest.patchContestStage(cid, { exam_stage: 'ARRIVAL_CHECKIN' })
        toast.ok('已开始检录')
        view.value = 'live'
        loadData()
      } catch (err: any) {
        d.loading = false
        toast.error(err?.message || '开始检录失败')
        return false
      }
    },
  })
}
</script>

<template>
  <div class="page">
    <PageHeader title="赛况总览" crumb="赛中运行">
      <template #actions>
        <Segmented
          v-model="view"
          aria-label="视图切换"
          :options="[
            { value: 'live', label: '比赛日视图' },
            { value: 'ready', label: '赛前就绪清单' },
          ]"
        />
        <NButton v-if="session.hasPerm(['broadcast.send.room', 'broadcast.send.all'])" @click="openBroadcast()">
          <template #icon><Megaphone :size="16" /></template>
          发布广播
        </NButton>
        <NButton @click="go('/screen/command')">
          <template #icon><Tv :size="16" /></template>
          打开指挥大屏
        </NButton>
      </template>
    </PageHeader>

    <div v-if="!contest.currentContestId" class="card">
      <EmptyState title="还没有赛事" description="请先在「赛事设置」中创建赛事。" />
    </div>

    <!-- ==================== 比赛日视图 ==================== -->
    <div v-else-if="view === 'live'">
      <!-- 阶段时间轴 -->
      <div class="card px-6 py-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex items-center gap-4">
            <StagePill :stage="contest.currentStage" />
            <template v-if="timeline && timeline.toStart !== null">
              <div>
                <div class="text-[13px] text-ink-3">距离开赛</div>
                <div class="num text-[34px] leading-none font-semibold tracking-wide">{{ formatDurationClock(timeline.toStart) }}</div>
              </div>
            </template>
            <template v-else-if="timeline">
              <div v-if="timeline.toFreeze !== null">
                <div class="text-[13px] text-ink-3">距离封榜</div>
                <div class="num text-[34px] leading-none font-semibold tracking-wide">{{ formatDurationClock(timeline.toFreeze) }}</div>
              </div>
              <div v-if="timeline.toFreeze !== null" class="h-10 w-px bg-line" />
              <div>
                <div class="text-[13px] text-ink-3">比赛剩余</div>
                <div
                  class="num text-[34px] leading-none font-semibold tracking-wide"
                  :class="timeline.toFreeze !== null ? 'text-ink-2' : 'text-ink-1'"
                >{{ formatDurationClock(timeline.toEnd) }}</div>
              </div>
            </template>
            <div v-else class="text-[13px] text-ink-3">尚未设置开赛时间与比赛时长</div>
          </div>
          <div class="flex items-center gap-3">
            <span v-if="timeline?.nextStep" class="text-[13px] text-ink-3">
              {{ autoMode ? '自动按时间表运行' : '手动推进' }} · 下一步
              <b class="font-medium text-ink-1">{{ timeline.nextStep }}</b>
            </span>
            <NButton size="small" @click="go('/console/schedule')">
              赛程控制
              <template #icon><ArrowRight :size="14" /></template>
            </NButton>
          </div>
        </div>

        <div v-if="timeline" class="relative mx-2 mt-7 mb-[46px]! h-1.5 rounded-[3px] bg-gray-100">
          <div class="phase-done absolute inset-y-0 left-0 rounded-[3px]" :style="{ width: `${timeline.nowPct}%` }" />
          <div
            v-if="timeline.freezePct !== null"
            class="frozen-zone absolute inset-y-0 right-0 rounded-r-[3px]"
            :style="{ left: `${timeline.freezePct}%` }"
          />
          <div
            v-for="n in timeline.nodes"
            :key="n.label"
            class="phase-node"
            :class="{ passed: n.passed }"
            :style="{ left: `${n.left}%` }"
          >
            <b class="block font-medium text-ink-1">{{ n.label }}</b>
            <span class="num absolute top-11 left-1/2 -translate-x-1/2">{{ n.time }}</span>
          </div>
          <div v-if="timeline.started && timeline.nowPct < 100" class="now-marker" :style="{ left: `${timeline.nowPct}%` }">
            <span class="num">{{ timeline.nowLabel }}</span>
          </div>
        </div>
      </div>

      <!-- 指标 -->
      <div class="mt-4 grid grid-cols-2 gap-4 xl:grid-cols-4">
        <StatCard
          label="签到"
          :icon="Users"
          :value="m.checked_in ?? 0"
          :unit="`/ ${m.total_teams ?? 0} ${terms.unitSuffix}`"
          :progress="m.total_teams ? ((m.checked_in ?? 0) / m.total_teams) * 100 : 0"
          progress-tone="ok"
          @click="go('/console/teams')"
        >
          <template #foot>
            <span v-if="absentText" class="truncate" :title="(ov.absent_seats || []).join('、')">未到：{{ absentText }}</span>
            <span v-else-if="(m.total_teams ?? 0) > (m.checked_in ?? 0)">{{ (m.total_teams ?? 0) - (m.checked_in ?? 0) }} {{ terms.unitSuffix }}未到</span>
            <span v-else>全部到场</span>
            <span v-if="m.pending_approve">· {{ m.pending_approve }} {{ terms.unitSuffix }}待审核</span>
          </template>
        </StatCard>
        <StatCard
          label="提交 / 通过"
          :icon="Code2"
          :value="(m.total_submissions ?? 0).toLocaleString()"
          :unit="`/ ${(m.total_ac ?? 0).toLocaleString()}`"
          @click="go('/board')"
        >
          <template #foot>
            <StatusDot tone="ok" :label="`近 10 分钟 +${m.recent_10m_submissions ?? 0} 次提交`" />
          </template>
        </StatCard>
        <StatCard
          label="气球待送"
          :icon="Send"
          :value="m.pending_balloons ?? 0"
          unit="个"
          :tone="(m.longest_balloon_wait_sec ?? 0) > 600 ? 'warn' : 'default'"
          @click="go('/console/balloons')"
        >
          <template #foot>
            <StatusDot
              v-if="(m.pending_balloons ?? 0) > 0"
              :tone="(m.longest_balloon_wait_sec ?? 0) > 600 ? 'warn' : 'ok'"
              :label="`最长等待 ${Math.floor((m.longest_balloon_wait_sec ?? 0) / 60)} 分钟`"
            />
            <span v-else>当前无待送气球</span>
          </template>
        </StatCard>
        <StatCard
          label="设备在线"
          :icon="Monitor"
          :value="m.online_devices ?? 0"
          :unit="`/ ${m.total_devices ?? 0} 台`"
          @click="go('/console/devices')"
        >
          <template #foot>
            <StatusDot v-if="(m.offline_devices ?? 0) > 0" tone="danger" :label="`${m.offline_devices} 台离线`" />
            <StatusDot v-else tone="ok" label="全部在线" />
            <span>·</span>
            <span>打印站 {{ sys.online_printers ?? 0 }}/{{ sys.total_printers ?? 0 }}</span>
          </template>
        </StatCard>
      </div>

      <div class="mt-4 grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_360px]">
        <div class="flex min-w-0 flex-col gap-4">
          <!-- 需要处理 -->
          <div class="card">
            <div class="card-header">
              <h2 class="flex items-center gap-1.5">
                需要处理
                <span v-if="todos.length" class="tag tag-danger">{{ todos.length }}</span>
              </h2>
              <span class="text-xs text-ink-3">按紧急程度排序</span>
            </div>
            <div v-if="todos.length === 0" class="flex items-center gap-2 px-5 py-6 text-[13px] text-ink-3">
              <Check :size="16" class="text-ok" />
              当前没有需要处理的事项
            </div>
            <div
              v-for="t in todos"
              v-else
              :key="t.id"
              class="flex items-center gap-3 border-b border-gray-100 px-5 py-3 last:border-b-0 hover:bg-gray-25"
            >
              <div
                class="grid size-8 shrink-0 place-items-center rounded-md"
                :class="t.tone === 'danger' ? 'bg-danger-bg text-danger' : t.tone === 'warn' ? 'bg-warn-bg text-warn' : 'bg-idle-bg text-ink-3'"
              >
                <component :is="TODO_ICON[t.kind] || Info" :size="16" />
              </div>
              <div class="min-w-0 flex-1">
                <div class="truncate font-medium">{{ t.badge }} · {{ t.title }}</div>
                <div v-if="todoMeta(t)" class="truncate text-xs text-ink-3">{{ todoMeta(t) }}</div>
              </div>
              <div class="flex shrink-0 gap-2">
                <NButton v-if="canViewFeed(t)" size="small" @click="viewFeed(t)">
                  <template #icon><Video :size="14" /></template>
                  查看画面
                </NButton>
                <NButton
                  v-if="t.action_route"
                  size="small"
                  :type="t.tone === 'danger' ? 'primary' : 'default'"
                  :loading="busyTodo === t.id"
                  @click="runTodo(t)"
                >
                  {{ t.action_label || '处理' }}
                </NButton>
              </div>
            </div>
          </div>

          <!-- 机房状态 -->
          <div class="card">
            <div class="card-header">
              <h2>机房状态</h2>
              <div class="legend">
                <span><i class="border-ok bg-ok" />正常</span>
                <span><i class="border-warn bg-warn" />关注</span>
                <span><i class="border-danger bg-danger" />高危</span>
                <span><i class="border-gray-300 bg-gray-300" />离线</span>
              </div>
            </div>
            <div class="card-body">
              <div v-if="rooms.length === 0" class="py-6 text-center text-[13px] text-ink-3">
                还没有机房，请前往「机房与机位」创建。
              </div>
              <div v-else class="grid grid-cols-1 gap-4 sm:grid-cols-2 2xl:grid-cols-4">
                <button
                  v-for="r in rooms"
                  :key="r.room_id"
                  type="button"
                  class="card cursor-pointer px-[18px] py-4 text-left transition hover:border-brand-200 hover:shadow-md focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-brand-100"
                  @click="router.push({ path: '/console/proctor', query: { room: r.room_id } })"
                >
                  <div class="flex items-center justify-between gap-2">
                    <b class="truncate font-semibold">{{ r.room_name }}</b>
                    <StatusDot :tone="roomTone(r).tone" :label="roomTone(r).label" :pulse="roomTone(r).tone === 'danger'" />
                  </div>
                  <div class="my-3 grid grid-cols-12 gap-[3px]!">
                    <i
                      v-for="s in r.seats || []"
                      :key="s.seat_code"
                      class="h-2 rounded-[2px]"
                      :class="DOT_CLASS[s.state] || DOT_CLASS.normal"
                      :title="`${s.seat_code} · ${DOT_LABEL[s.state] || s.state}`"
                    />
                  </div>
                  <div class="flex gap-4 text-xs text-ink-3">
                    <span>在线<b class="num ml-1 text-sm font-semibold text-ink-1">{{ r.online_count }}/{{ r.seat_count }}</b></span>
                    <span>告警<b class="num ml-1 text-sm font-semibold" :class="r.danger_count + r.warn_count ? 'text-danger' : 'text-ink-1'">{{ r.danger_count + r.warn_count }}</b></span>
                    <span>工单<b class="num ml-1 text-sm font-semibold text-ink-1">{{ r.ticket_count }}</b></span>
                  </div>
                </button>
              </div>
            </div>
          </div>
        </div>

        <div class="flex min-w-0 flex-col gap-4">
          <!-- 评测系统同步（原型右栏第一张卡） -->
          <div class="card">
            <div class="card-header">
              <h3>评测系统同步</h3>
              <StatusDot :tone="upstreamState.tone" :label="upstreamState.label" :pulse="upstreamState.tone === 'danger'" />
            </div>
            <div class="card-body">
              <dl class="desc-list">
                <dt>来源</dt>
                <dd>{{ UPSTREAM_LABEL[up.type || 'manual'] || up.type }}</dd>
                <template v-if="up.type && up.type !== 'manual'">
                  <dt>最近同步</dt>
                  <dd>{{ lastSyncText }}</dd>
                  <dt>延迟</dt>
                  <dd class="num">{{ up.lag_sec != null ? `${up.lag_sec} 秒` : '—' }}</dd>
                  <dt>待评测</dt>
                  <dd class="num">{{ up.pending_judge ?? 0 }} 份</dd>
                </template>
                <template v-else>
                  <dt>说明</dt>
                  <dd class="text-ink-3">提交与评测结果需在「评测系统对接」中配置</dd>
                </template>
              </dl>
              <div v-if="up.last_error" class="alert alert-danger mt-3">
                <AlertTriangle :size="16" class="mt-px shrink-0" />
                <div class="min-w-0 break-all">{{ up.last_error }}</div>
              </div>
              <div class="mt-3 flex items-center justify-between border-t border-gray-100 pt-3 text-xs text-ink-3">
                <span>
                  数据库{{ sys.db_healthy === false ? '异常' : '正常' }} · 时钟{{ contest.clockSynced ? '已校准' : '未校准' }}
                </span>
                <NButton v-if="session.hasPerm('contest.edit')" text size="tiny" type="primary" @click="go('/console/upstream')">对接设置</NButton>
              </div>
            </div>
          </div>

          <!-- 实时评测 -->
          <div class="card overflow-hidden">
            <div class="card-header">
              <h3>实时评测</h3>
              <NButton text size="small" type="primary" @click="go('/screen/venue')">在大屏查看</NButton>
            </div>
            <div v-if="judgements.length === 0" class="px-5 py-6 text-center text-[13px] text-ink-3">
              暂无评测记录，比赛开始后将实时滚动展示
            </div>
            <table v-else class="table table-compact">
              <thead>
                <tr><th>时间</th><th>{{ terms.entry }}</th><th>题</th><th>结果</th></tr>
              </thead>
              <tbody>
                <tr
                  v-for="j in judgements"
                  :key="j.submission_id"
                  :class="{ 'feed-fresh': overview.freshJudgements.has(j.submission_id) }"
                >
                  <td class="num text-ink-3">{{ clockOf(j.submit_time) }}</td>
                  <td class="max-w-[120px]! truncate">{{ j.team_name }}</td>
                  <td><BalloonDot :label="j.problem_label" :color="j.problem_rgb" :size="22" /></td>
                  <td>
                    <span class="text-[13px] font-medium" :class="verdictClass(j.judgement_type)">{{ judgementLabel(j.judgement_type) }}</span>
                    <span v-if="j.is_first_blood" class="tag tag-warn ml-1">首杀</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>

    <!-- ==================== 赛前就绪清单 ==================== -->
    <div v-else>
      <div class="alert alert-info mb-4">
        <Info :size="16" class="mt-px shrink-0" />
        <div>比赛开始前，这里会显示开赛就绪检查。所有必需项完成后，赛程才能进入检录阶段。</div>
      </div>
      <div class="card">
        <div class="flex flex-wrap items-center gap-5 px-6 py-5">
          <div
            class="ready-ring grid size-[72px] shrink-0 place-items-center rounded-full"
            :style="{ '--p': `${readyPct}%` }"
          >
            <span class="num grid size-14 place-items-center rounded-full bg-surface text-[17px] font-semibold">
              {{ readyDone }}/{{ readiness.length }}
            </span>
          </div>
          <div class="min-w-0 flex-1">
            <div class="text-base font-semibold">
              {{ startCountdown ? `距离开赛 ${startCountdown}` : '开赛就绪检查' }}
            </div>
            <div class="mt-0.5 text-[13px] text-ink-3">
              <template v-if="readyFail || readyWarn">还有 {{ readyFail }} 项必需项、{{ readyWarn }} 项建议项未完成</template>
              <template v-else>所有检查项均已完成</template>
            </div>
          </div>
          <NButton :loading="loading" @click="loadData">
            <template #icon><RefreshCw :size="16" /></template>
            重新检查
          </NButton>
          <NTooltip :disabled="readyFail === 0 && contest.currentStage === 'PRE_LOCKED'">
            <template #trigger>
              <span>
                <NButton
                  v-if="session.hasPerm('schedule.control')"
                  type="primary"
                  :disabled="readyFail > 0 || contest.currentStage !== 'PRE_LOCKED'"
                  @click="startCheckin"
                >开始检录</NButton>
              </span>
            </template>
            {{ readyFail > 0 ? '完成全部必需项后可用' : '仅在「赛前锁定」阶段可开始检录' }}
          </NTooltip>
        </div>
        <div class="border-t border-line">
          <div
            v-for="it in readiness"
            :key="it.key"
            class="flex items-center gap-3 border-b border-gray-100 px-6 py-3.5 last:border-b-0"
          >
            <div class="ci-icon" :class="READY_ICON[it.status]?.cls">
              <component :is="READY_ICON[it.status]?.icon" :size="14" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="font-medium">{{ it.title }}</div>
              <div class="truncate text-xs text-ink-3">{{ it.summary }}</div>
            </div>
            <div class="hidden w-[110px]! shrink-0 text-[13px] text-ink-3 md:block">{{ it.owner || '' }}</div>
            <div class="w-[120px]! shrink-0 text-[13px]">
              <StatusDot v-if="it.status === 'done'" tone="ok" label="已完成" />
              <StatusDot v-else-if="it.status === 'fail'" tone="danger" label="未完成 · 必需" />
              <StatusDot v-else tone="warn" label="建议处理" />
            </div>
            <NButton
              size="small"
              :type="it.status === 'fail' ? 'primary' : 'default'"
              :loading="readyBusy === it.key"
              @click="runReadyAction(it)"
            >
              {{ it.action_api ? (it.status === 'done' ? '重新检测' : it.action_label || '开始检测') : it.status === 'done' ? '查看' : it.action_label || '去处理' }}
            </NButton>
          </div>
          <div v-if="readiness.length === 0" class="px-6 py-8 text-center text-[13px] text-ink-3">
            {{ readinessLoading ? '正在加载检查项…' : '暂无检查项' }}
          </div>
        </div>
      </div>
    </div>

    <QuickBroadcastModal v-model:show="showBroadcast" :room-id="broadcastRoom" />
  </div>
</template>

<style scoped>
/* 时间轴的节点、当前时刻标记与封榜斜纹区，Tailwind 写伪元素过于冗长，保留少量 CSS */
.phase-done { background: linear-gradient(90deg, var(--brand-500), var(--ok)); }
.frozen-zone { background: repeating-linear-gradient(45deg, #b9e6fe 0 6px, #e0f2fe 6px 12px); }
.phase-node {
  position: absolute; top: -26px; transform: translateX(-50%);
  text-align: center; font-size: 12px; color: var(--text-3); white-space: nowrap;
}
.phase-node::after {
  content: ""; position: absolute; left: 50%; top: 22px; width: 12px; height: 12px; margin-left: -6px;
  border-radius: 50%; background: #fff; border: 2px solid var(--gray-300);
}
.phase-node.passed::after { border-color: var(--brand-500); background: var(--brand-500); }
.now-marker { position: absolute; top: -8px; width: 2px; height: 22px; background: var(--ok); transform: translateX(-1px); }
.now-marker span {
  position: absolute; top: 24px; left: 50%; transform: translateX(-50%);
  background: var(--ok); color: #fff; font-size: 11px; padding: 1px 6px; border-radius: 4px; white-space: nowrap;
}
.ready-ring { background: conic-gradient(var(--brand-500) 0 var(--p), var(--gray-100) var(--p) 100%); }
/* 新评测记录插入时的高亮（原型 feed 新行 brand-50 渐隐） */
.feed-fresh td { animation: feed-in 2.4s var(--ease); }
@keyframes feed-in {
  0% { background: var(--brand-50); }
  100% { background: transparent; }
}
</style>
