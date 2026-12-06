<script setup lang="ts">
/**
 * 赛程控制（原型 prototype/console-schedule.html）
 * 时间轴显示计划与实际时间；当前阶段卡片含倒计时与“下一步”；自动模式下推进按钮禁用（切到手动后可用）；
 * 运行方式三选一立即生效；按机房暂停/恢复/延时；全场暂停需输入“暂停”确认；延时用预设时长并预览新的结束时间。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NButton, NInput, NModal, NSelect, NSwitch, NInputNumber } from 'naive-ui'
import {
  Clock, Pause, Play, ArrowRight, MapPin, Users, Timer, Activity, Lock, Flag, Unlock, Check, AlertTriangle, Info,
} from 'lucide-vue-next'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { STAGE_LABELS } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

interface RoomRow {
  room_id: string; name: string; seats: number; devices: number; online: number; paused: boolean; paused_at: string
  extra_minutes: number; ext_reason: string; ext_at: string
}
interface LogRow {
  id: string; room_id: string; room_name: string; actor: string; from_stage: string; to_stage: string
  action_desc: string; reason: string; delivered_summary: string; created_at: string
}
interface Board {
  stage: string; control_mode: 'AUTO' | 'MANUAL' | 'FREE'; plan: { start?: string; end?: string; freeze?: string }
  entered: Record<string, string>; rooms: RoomRow[]; logs: LogRow[]
  exam_total: number; exam_online: number; exam_bound: number; seat_total: number; screen_online: number
}

const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const cid = computed(() => contest.currentContestId)
const canControl = computed(() => session.hasPerm('schedule.control'))
const canEmergency = computed(() => session.hasPerm('schedule.emergency'))

const board = ref<Board | null>(null)
async function load() {
  if (!cid.value) return
  try {
    board.value = await api.get<Board>(`/api/v1/contests/${encodeURIComponent(cid.value)}/schedule/board`)
  } catch (err: any) {
    if (!board.value) toast.error(err?.message || '无法加载赛程')
  }
}
async function refreshAll() {
  await Promise.all([load(), contest.refreshContests()])
}

/* ---------------- 时间轴 ---------------- */
const stage = computed(() => board.value?.stage || contest.currentStage)
const isPaused = computed(() => stage.value === 'PAUSED_LOCKED')
const isRegistering = computed(() => stage.value === 'SEAT_REGISTRATION')
const mode = computed(() => board.value?.control_mode || 'AUTO')
const now = computed(() => contest.calibratedNowMs)

interface Node { key: string; name: string; icon: Component; stages: string[]; plan: string; auto: boolean }
const PIPE = ['PRE_LOCKED', 'ARRIVAL_CHECKIN', 'IDENTITY_VERIFY', 'NOTICE_READING', 'COUNTDOWN_LOCKED', 'RUNNING', 'FROZEN', 'ENDED_LOCKED', 'THAWED']
const fmtTime = (iso?: string, withDate = false) => {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const t = d.toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit' })
  const sameDay = new Date(now.value).toDateString() === d.toDateString()
  return withDate || !sameDay ? `${d.getMonth() + 1}月${d.getDate()}日 ${t}` : t
}
const nodes = computed<Node[]>(() => {
  const p = board.value?.plan || {}
  return [
    { key: 'prep', name: '赛前准备', icon: MapPin, stages: ['PRE_LOCKED', 'SEAT_REGISTRATION'], plan: '', auto: false },
    { key: 'checkin', name: '检录', icon: Users, stages: ['ARRIVAL_CHECKIN', 'IDENTITY_VERIFY', 'NOTICE_READING'], plan: '', auto: false },
    { key: 'countdown', name: '开赛倒计时', icon: Timer, stages: ['COUNTDOWN_LOCKED'], plan: '', auto: false },
    { key: 'running', name: '比赛进行中', icon: Activity, stages: ['RUNNING'], plan: p.start ? `${fmtTime(p.start)} – ${fmtTime(p.end)}` : '未设置开赛时间', auto: true },
    { key: 'frozen', name: '封榜', icon: Lock, stages: ['FROZEN'], plan: p.freeze ? fmtTime(p.freeze) : '不封榜', auto: true },
    { key: 'ended', name: '结束收卷', icon: Flag, stages: ['ENDED_LOCKED'], plan: fmtTime(p.end), auto: true },
    { key: 'thawed', name: '解除封榜', icon: Unlock, stages: ['THAWED'], plan: '', auto: false },
  ]
})
// 自动模式下封榜不改变阶段码（RUNNING + 已到封榜时间），按时间推断
const frozenByTime = computed(() => {
  const f = board.value?.plan.freeze
  return stage.value === 'RUNNING' && !!f && now.value >= Date.parse(f)
})
const effStage = computed(() => (isPaused.value ? lastPausedFrom.value : frozenByTime.value ? 'FROZEN' : stage.value))
const lastPausedFrom = computed(() => board.value?.logs.find((l) => l.to_stage === 'PAUSED_LOCKED' && !l.room_id)?.from_stage || 'RUNNING')
const curNodeIdx = computed(() => {
  const i = nodes.value.findIndex((n) => n.stages.includes(effStage.value))
  return i < 0 ? 0 : i
})
function nodeActual(n: Node, i: number): { text: string; late?: boolean } {
  const ent = n.stages.map((s) => board.value?.entered[s]).filter(Boolean).sort()[0]
  if (i < curNodeIdx.value) return { text: ent ? `已完成 · ${fmtTime(ent)}` : '已完成' }
  if (i === curNodeIdx.value) {
    if (isPaused.value) return { text: '已暂停', late: true }
    if (n.key === 'running' && board.value?.plan.start) return { text: `已进行 ${clock(Math.max(0, now.value - Date.parse(board.value.entered.RUNNING || board.value.plan.start)) / 1000)}` }
    return { text: ent ? `已开始 · ${fmtTime(ent)}` : '进行中' }
  }
  return { text: n.auto && mode.value === 'AUTO' ? '自动' : '手动' }
}
const progressPct = computed(() => {
  const n = nodes.value.length - 1
  let frac = 0
  if (curNodeIdx.value === 3 && board.value?.plan.start && board.value.plan.end) {
    const s = Date.parse(board.value.plan.start)
    const e = Date.parse(board.value.plan.freeze || board.value.plan.end)
    frac = Math.min(0.95, Math.max(0, (now.value - s) / Math.max(1, e - s)))
  }
  return ((curNodeIdx.value + frac) / n) * 100
})
function clock(sec: number) {
  sec = Math.max(0, Math.floor(sec))
  return [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60].map((v) => String(v).padStart(2, '0')).join(':')
}

/* ---------------- 当前阶段卡片 ---------------- */
const nextStage = computed(() => {
  // 自动模式下到点封榜时阶段仍是 RUNNING，按“已封榜”计算下一步，避免出现“推进到封榜”
  const cur = stage.value === 'SEAT_REGISTRATION' ? 'PRE_LOCKED' : stage.value === 'RUNNING' && frozenByTime.value ? 'FROZEN' : stage.value
  const i = PIPE.indexOf(cur)
  return i >= 0 && i + 1 < PIPE.length ? PIPE[i + 1] : ''
})
const stageName = (s: string) => STAGE_LABELS[s] || s
const countdown = computed<{ label: string; sec: number } | null>(() => {
  const p = board.value?.plan
  if (!p?.start) return null
  const t = now.value
  const s = Date.parse(p.start)
  const f = p.freeze ? Date.parse(p.freeze) : 0
  const e = Date.parse(p.end || '')
  if (t < s) return { label: '距离开赛', sec: (s - t) / 1000 }
  if (f && t < f) return { label: '距离封榜', sec: (f - t) / 1000 }
  if (t < e) return { label: '距离结束', sec: (e - t) / 1000 }
  return null
})
const nextHint = computed(() => {
  if (isPaused.value) return { title: '恢复比赛', desc: '恢复后回到暂停前的阶段，暂停时长自动顺延到结束时间' }
  if (!nextStage.value) return { title: '赛程已全部完成', desc: '' }
  const n = stageName(nextStage.value)
  const p = board.value?.plan
  let when = mode.value === 'AUTO' ? '' : '，需手动推进'
  if (mode.value === 'AUTO') {
    if (nextStage.value === 'RUNNING' && p?.start) when = `，计划 ${fmtTime(p.start)} 自动执行`
    else if (nextStage.value === 'FROZEN' && p?.freeze) when = `，计划 ${fmtTime(p.freeze)} 自动执行`
    else if (nextStage.value === 'ENDED_LOCKED' && p?.end) when = `，计划 ${fmtTime(p.end)} 自动执行`
    else when = '，此步骤需切换为手动推进'
  }
  const DESC: Record<string, string> = {
    ARRIVAL_CHECKIN: '考试机显示检录界面，选手到场签到',
    COUNTDOWN_LOCKED: '考试机进入开赛倒计时锁屏',
    RUNNING: '考试机解锁，比赛计时开始',
    FROZEN: '封榜后公开榜单与大屏停止更新，内部榜单不受影响',
    ENDED_LOCKED: '考试机锁屏收卷，选手停止作答',
    THAWED: '解除封榜，公开榜单显示最终结果',
  }
  return { title: n, when, desc: DESC[nextStage.value] || '' }
})
const advanceDisabledReason = computed(() => {
  if (!canControl.value) return '没有推进赛程的权限'
  if (isPaused.value) return '比赛暂停中'
  if (!nextStage.value) return '已是最后阶段'
  if (mode.value === 'AUTO') return '自动模式下按时间表执行'
  if (mode.value === 'FREE') return '自由模式下不推进阶段'
  return ''
})

/* ---------------- 推进 ---------------- */
const showAdvance = ref(false)
const advReason = ref('')
const advForce = ref(false)
const submitting = ref(false)
const advancePlanNote = computed(() => {
  const p = board.value?.plan
  const map: Record<string, string | undefined> = { RUNNING: p?.start, FROZEN: p?.freeze, ENDED_LOCKED: p?.end }
  const at = map[nextStage.value]
  if (!at) return ''
  const diff = Math.round((Date.parse(at) - now.value) / 60000)
  if (Math.abs(diff) < 1) return `计划时间为 ${fmtTime(at)}。`
  return diff > 0
    ? `计划时间为 ${fmtTime(at)}，现在提前 ${diff >= 60 ? `${Math.floor(diff / 60)} 小时 ` : ''}${diff % 60} 分钟执行。`
    : `计划时间为 ${fmtTime(at)}，已晚于计划 ${-diff} 分钟。`
})
function openAdvance() {
  advReason.value = ''
  advForce.value = false
  showAdvance.value = true
}
async function submitAdvance() {
  if (!advReason.value.trim()) return toast.warn('请填写原因')
  submitting.value = true
  try {
    const res = await api.post<{ delivered: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/stage/next`, {
      reason: advReason.value.trim(),
      force: advForce.value,
    })
    toast.ok(`已进入“${stageName(nextStage.value)}”，已通知 ${res.delivered} 台设备`)
    showAdvance.value = false
    await refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '推进失败')
  } finally {
    submitting.value = false
  }
}

/* ---------------- 运行方式 ---------------- */
const MODES = [
  { value: 'AUTO', title: '按时间表自动运行', desc: '到达计划时间自动开赛、封榜、结束。正式比赛推荐。' },
  { value: 'MANUAL', title: '手动推进', desc: '暂停时间表，由主管确认每一步。用于开赛推迟或现场突发情况。' },
  { value: 'FREE', title: '准备期自由模式', desc: '考试机不锁屏，可自由上下线。仅用于赛前装机调试。' },
] as const
async function setMode(m: 'AUTO' | 'MANUAL' | 'FREE') {
  if (m === mode.value || !canControl.value) return
  try {
    await api.put(`/api/v1/contests/${encodeURIComponent(cid.value)}/schedule/mode`, { control_mode: m })
    if (board.value) board.value.control_mode = m
    toast[m === 'AUTO' ? 'ok' : 'warn'](m === 'MANUAL' ? '已切换为手动推进，时间表暂停' : m === 'FREE' ? '已切换为准备期自由模式' : '已恢复按时间表自动运行')
    refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '切换失败')
  }
}

/* ---------------- 暂停 / 恢复 ---------------- */
const showPause = ref(false)
const pauseRoom = ref<RoomRow | null>(null)
const PAUSE_REASONS = ['评测系统故障', '机房断电或断网', '题目数据需要修正', '其他']
const pauseReason = ref(PAUSE_REASONS[0])
const pauseOther = ref('')
const pauseMsg = ref('比赛暂停中，请保持安静，等待工作人员通知。')
const pauseConfirm = ref('')
function openPause(room: RoomRow | null = null) {
  pauseRoom.value = room
  pauseReason.value = PAUSE_REASONS[0]
  pauseOther.value = ''
  pauseConfirm.value = ''
  showPause.value = true
}
const pauseReady = computed(() => pauseConfirm.value.trim() === '暂停' && (pauseReason.value !== '其他' || pauseOther.value.trim()))
async function submitPause() {
  if (!pauseReady.value) return
  submitting.value = true
  const reason = pauseReason.value === '其他' ? pauseOther.value.trim() : pauseReason.value
  try {
    const res = await api.post<{ delivered: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/stage/pause`, {
      room_id: pauseRoom.value?.room_id || '',
      reason,
      message: pauseMsg.value.trim(),
    })
    toast.warn(pauseRoom.value ? `${pauseRoom.value.name} 已暂停，已通知 ${res.delivered} 台考试机` : `全场已暂停，已通知 ${res.delivered} 台设备`)
    showPause.value = false
    await refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '暂停失败')
  } finally {
    submitting.value = false
  }
}
async function resume(room: RoomRow | null = null) {
  submitting.value = true
  try {
    const res = await api.post<{ delivered: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/stage/resume`, {
      room_id: room?.room_id || '',
      reason: '恢复比赛',
    })
    toast.ok(room ? `${room.name} 已恢复` : `比赛已恢复，已通知 ${res.delivered} 台设备`)
    await refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '恢复失败')
  } finally {
    submitting.value = false
  }
}

/* ---------------- 延长 ---------------- */
const showExtend = ref(false)
const extScope = ref('')
const extMin = ref<number | 'custom'>(10)
const extCustom = ref<number | null>(20)
const extReason = ref('')
function openExtend(room: RoomRow | null = null) {
  extScope.value = room?.room_id || ''
  extMin.value = 10
  extReason.value = ''
  showExtend.value = true
}
const extMinutes = computed(() => (extMin.value === 'custom' ? extCustom.value || 0 : extMin.value))
const scopeOptions = computed(() => [{ value: '', label: '全场' }, ...(board.value?.rooms || []).map((r) => ({ value: r.room_id, label: r.name }))])
const extPreview = computed(() => {
  const p = board.value?.plan
  if (!p?.end) return null
  const room = board.value?.rooms.find((r) => r.room_id === extScope.value)
  const base = Date.parse(p.end) + (room ? room.extra_minutes * 60000 : 0)
  const add = extMinutes.value * 60000
  return {
    from: fmtTime(new Date(base).toISOString()),
    to: fmtTime(new Date(base + add).toISOString()),
    freeze: p.freeze && !room ? fmtTime(new Date(Date.parse(p.freeze) + add).toISOString()) : '',
  }
})
async function submitExtend() {
  if (extMinutes.value <= 0 || extMinutes.value > 240) return toast.warn('延长时长需在 1 ~ 240 分钟之间')
  if (!extReason.value.trim()) return toast.warn('请填写原因')
  submitting.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid.value)}/stage/extend`, {
      minutes: extMinutes.value,
      room_id: extScope.value,
      reason: extReason.value.trim(),
    })
    toast.ok(extScope.value ? `已为 ${scopeOptions.value.find((o) => o.value === extScope.value)?.label} 延长 ${extMinutes.value} 分钟` : `已延长比赛，结束时间改为 ${extPreview.value?.to || ''}`)
    showExtend.value = false
    await refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '延长失败')
  } finally {
    submitting.value = false
  }
}

/* ---------------- 机位登记 ---------------- */
const canToggleReg = computed(() => ['PRE_LOCKED', 'SEAT_REGISTRATION'].includes(stage.value))
const togglingReg = ref(false)
async function toggleRegistration(enabled: boolean) {
  togglingReg.value = true
  try {
    const res = await api.post<{ delivered: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/stage/registration`, { enabled })
    toast.ok(enabled ? `已开启机位登记，送达 ${res.delivered ?? 0} 台` : '已关闭机位登记')
    await refreshAll()
  } catch (err: any) {
    toast.error(err?.message || '切换失败')
  } finally {
    togglingReg.value = false
  }
}

/* ---------------- 记录 ---------------- */
function logTone(l: LogRow) {
  if (l.to_stage === 'PAUSED_LOCKED') return 'danger'
  if (/延长|延时/.test(l.action_desc)) return 'info'
  if (l.to_stage) return 'ok'
  return ''
}
function logTitle(l: LogRow) {
  if (l.to_stage && l.from_stage && l.action_desc.includes('→')) {
    const ENTER: Record<string, string> = {
      ARRIVAL_CHECKIN: '开始检录', IDENTITY_VERIFY: '进入身份核验', NOTICE_READING: '进入须知阅读', COUNTDOWN_LOCKED: '进入开赛倒计时',
      RUNNING: '比赛开始', FROZEN: '封榜', ENDED_LOCKED: '比赛结束', THAWED: '解除封榜', PRE_LOCKED: '回到赛前准备',
    }
    return ENTER[l.to_stage] || `进入${stageName(l.to_stage)}`
  }
  return l.action_desc
}
function logMeta(l: LogRow) {
  return [l.actor, l.reason ? `原因：${l.reason}` : '', l.delivered_summary ? l.delivered_summary.replace('送达', '已通知').replace('台', ' 台设备') : '']
    .filter(Boolean).join(' · ')
}

/* ---------------- 生命周期 ---------------- */
let offWs: (() => void) | null = null
let poll: ReturnType<typeof setInterval> | null = null
watch(cid, load)
onMounted(() => {
  load()
  offWs = realtime.on('stage', () => load())
  poll = setInterval(() => { if (!document.hidden) load() }, 10000)
})
onBeforeUnmount(() => {
  offWs?.()
  if (poll) clearInterval(poll)
})
</script>

<template>
  <div class="page">
    <PageHeader title="赛程控制" crumb="赛中运行">
      <template #actions>
        <NButton v-if="canControl" @click="openExtend()">
          <template #icon><Clock :size="16" /></template>延长比赛
        </NButton>
        <template v-if="canEmergency">
          <NButton v-if="isPaused" type="primary" :loading="submitting" @click="resume()">
            <template #icon><Play :size="16" /></template>恢复比赛
          </NButton>
          <button v-else type="button" class="btn btn-danger-ghost" @click="openPause()"><Pause :size="16" />全场暂停</button>
        </template>
      </template>
    </PageHeader>

    <div v-if="isPaused" class="alert alert-danger mb-4 items-center">
      <AlertTriangle :size="16" class="flex-none" />
      <div class="flex-1"><b>比赛已暂停。</b>全部考试机锁屏中，恢复后暂停时长自动顺延到结束时间。</div>
    </div>

    <div class="card">
      <div class="tl-wrap">
        <div class="tl" :style="{ gridTemplateColumns: `repeat(${nodes.length}, 1fr)` }">
          <div class="tl-line" />
          <div class="tl-prog" :style="{ width: `calc((100% - 100% / ${nodes.length}) * ${progressPct / 100})` }" />
          <div v-for="(n, i) in nodes" :key="n.key" class="stage" :class="{ done: i < curNodeIdx, current: i === curNodeIdx, paused: i === curNodeIdx && isPaused }">
            <div class="node">
              <Check v-if="i < curNodeIdx" :size="16" />
              <component :is="n.icon" v-else :size="16" />
            </div>
            <div class="name">{{ n.name }}</div>
            <div class="plan">{{ n.plan || '—' }}</div>
            <div class="actual" :class="{ late: nodeActual(n, i).late }">{{ nodeActual(n, i).text }}</div>
          </div>
        </div>
      </div>
      <div class="cur-card" :class="{ paused: isPaused }">
        <div class="flex flex-wrap items-center gap-6">
          <div>
            <div class="text-[13px] text-ink-3">当前阶段</div>
            <div class="mt-0.5 text-xl font-semibold">{{ isPaused ? '比赛暂停中' : frozenByTime ? '已封榜' : isRegistering ? '机位登记中' : stageName(stage) }}</div>
          </div>
          <div v-if="countdown">
            <div class="text-[13px] text-ink-3">{{ countdown.label }}</div>
            <div class="huge">{{ clock(countdown.sec) }}</div>
          </div>
          <div class="border-l border-line pl-6">
            <div class="text-[13px] text-ink-3">下一步</div>
            <div class="mt-0.5"><b class="font-medium">{{ nextHint.title }}</b>{{ nextHint.when }}</div>
            <div v-if="nextHint.desc" class="mt-0.5 text-xs text-ink-3">{{ nextHint.desc }}</div>
          </div>
        </div>
        <div class="text-right">
          <NButton
            v-if="isPaused"
            type="primary"
            size="large"
            :disabled="!canEmergency"
            :loading="submitting"
            @click="resume()"
          >
            <template #icon><Play :size="18" /></template>恢复比赛
          </NButton>
          <NButton v-else type="primary" size="large" :disabled="!!advanceDisabledReason" @click="openAdvance">
            <template #icon><ArrowRight :size="18" /></template>推进到{{ nextStage ? stageName(nextStage) : '下一阶段' }}
          </NButton>
          <div class="mt-1.5 text-xs text-ink-3">{{ isPaused ? '恢复后回到暂停前的阶段' : advanceDisabledReason || '手动模式：每一步需确认' }}</div>
        </div>
      </div>
    </div>

    <div class="mt-4 grid gap-4 xl:grid-cols-[minmax(0,1fr)_380px]">
      <div class="flex min-w-0 flex-col gap-4">
        <div class="card">
          <div class="card-header"><h2>运行方式</h2><span class="text-xs text-ink-3">切换后立即生效，并记入操作日志</span></div>
          <div class="card-body grid gap-3 lg:grid-cols-3">
            <button
              v-for="m in MODES"
              :key="m.value"
              type="button"
              class="option-card"
              :class="{ active: mode === m.value }"
              :disabled="!canControl"
              @click="setMode(m.value)"
            >
              <span class="radio" />
              <div class="text-left">
                <div class="font-medium">{{ m.title }}</div>
                <div class="mt-0.5 text-xs text-ink-3">{{ m.desc }}</div>
              </div>
            </button>
          </div>
        </div>

        <div class="card">
          <div class="card-header"><h2>按机房控制</h2><span class="text-xs text-ink-3">只影响所选机房，其他机房照常进行</span></div>
          <div class="overflow-x-auto">
            <table class="table">
              <thead><tr><th>机房</th><th>状态</th><th>在线</th><th>延时</th><th class="text-right">操作</th></tr></thead>
              <tbody>
                <tr v-for="r in board?.rooms || []" :key="r.room_id">
                  <td><div class="font-medium">{{ r.name }}</div><div class="text-xs text-ink-3">{{ r.seats }} 个机位</div></td>
                  <td>
                    <span v-if="isPaused || r.paused" class="status danger">已暂停</span>
                    <span v-else class="status ok">{{ frozenByTime ? '已封榜' : stageName(stage) }}</span>
                  </td>
                  <td class="num">{{ r.online }} / {{ r.devices }}</td>
                  <td>
                    <template v-if="r.extra_minutes">
                      <span class="tag tag-info">+{{ r.extra_minutes }} 分钟</span>
                      <div class="text-xs text-ink-3">{{ r.ext_reason }}<template v-if="r.ext_at"> · {{ fmtTime(r.ext_at) }}</template></div>
                    </template>
                    <span v-else class="text-ink-4">—</span>
                  </td>
                  <td class="whitespace-nowrap text-right">
                    <button v-if="canControl" type="button" class="btn btn-text btn-sm" @click="openExtend(r)">延时</button>
                    <template v-if="canEmergency && !isPaused">
                      <button v-if="r.paused" type="button" class="btn btn-text btn-sm" :disabled="submitting" @click="resume(r)">恢复</button>
                      <button v-else type="button" class="btn btn-text btn-sm" @click="openPause(r)">暂停</button>
                    </template>
                  </td>
                </tr>
                <tr v-if="!board?.rooms.length"><td colspan="5" class="py-8 text-center text-[13px] text-ink-3">还没有机房，请先在“机房”中创建</td></tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="card">
          <div class="card-header">
            <h2>阶段变更记录</h2>
            <button v-if="session.hasPerm('audit.view')" type="button" class="btn btn-text btn-sm" @click="router.push('/console/audit')">全部操作日志</button>
          </div>
          <div class="card-body">
            <div v-if="board?.logs.length" class="timeline">
              <div v-for="l in board.logs" :key="l.id" class="tl-item" :class="logTone(l)">
                <div class="tl-time">{{ fmtTime(l.created_at) }}<span class="num">:{{ String(new Date(l.created_at).getSeconds()).padStart(2, '0') }}</span></div>
                <div class="tl-title">{{ logTitle(l) }}</div>
                <div class="tl-meta">{{ logMeta(l) }}</div>
              </div>
            </div>
            <div v-else class="py-6 text-center text-[13px] text-ink-3">暂无赛程变更记录</div>
          </div>
        </div>
      </div>

      <div class="flex flex-col gap-4">
        <div class="card">
          <div class="card-header"><h2>紧急操作</h2></div>
          <div class="emg">
            <div class="emg-ic bg-danger-bg text-danger"><Pause :size="20" /></div>
            <div><div class="font-medium">全场暂停</div><div class="text-xs text-ink-3">所有考试机锁屏，计时冻结</div></div>
            <NButton v-if="isPaused" size="small" type="primary" :disabled="!canEmergency" @click="resume()">恢复</NButton>
            <button v-else type="button" class="btn btn-sm btn-danger-ghost" :disabled="!canEmergency" @click="openPause()">暂停</button>
          </div>
          <div class="emg">
            <div class="emg-ic bg-brand-50 text-brand-500"><Clock :size="20" /></div>
            <div><div class="font-medium">延长比赛</div><div class="text-xs text-ink-3">全场或指定机房补时</div></div>
            <NButton size="small" :disabled="!canControl" @click="openExtend()">延长</NButton>
          </div>
          <div class="emg">
            <div class="emg-ic bg-gray-100 text-ink-2"><MapPin :size="20" /></div>
            <div class="min-w-0">
              <div class="font-medium">机位登记模式</div>
              <div class="text-xs text-ink-3">考试机全屏显示登记界面，用于赛前绑定机位</div>
              <div class="mt-2 flex items-center gap-2 text-xs">
                <div class="progress flex-1"><i :style="{ width: `${board?.seat_total ? Math.min(100, (board.exam_bound / board.seat_total) * 100) : 0}%` }" /></div>
                <span class="num">{{ board?.exam_bound ?? 0 }} / {{ board?.seat_total ?? 0 }}</span>
              </div>
            </div>
            <NSwitch
              :value="isRegistering"
              :disabled="!canControl || !canToggleReg"
              :loading="togglingReg"
              :title="canToggleReg ? '' : '只能在检录开始前开启'"
              @update:value="toggleRegistration"
            />
          </div>
        </div>
        <div class="alert alert-info"><Info :size="16" class="flex-none" /><div>紧急操作会立即通知全部在线设备，并记录操作人与原因。离线设备上线后自动同步当前状态。</div></div>
      </div>
    </div>

    <!-- 推进确认 -->
    <NModal v-model:show="showAdvance" preset="card" :title="`推进到“${stageName(nextStage)}”？`" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <p v-if="advancePlanNote" class="mt-0 text-[13px] text-ink-3">{{ advancePlanNote }}</p>
      <div class="impact">
        <b class="font-medium">将会发生</b>
        <ul>
          <li v-if="nextHint.desc">{{ nextHint.desc }}</li>
          <li>{{ board?.exam_online ?? 0 }} 台在线考试机<template v-if="board?.screen_online">、{{ board.screen_online }} 块大屏</template>立即切换</li>
          <li v-if="(board?.exam_total ?? 0) > (board?.exam_online ?? 0)">{{ (board?.exam_total ?? 0) - (board?.exam_online ?? 0) }} 台离线考试机上线后自动同步</li>
        </ul>
      </div>
      <div class="mt-4 flex flex-col gap-1.5">
        <label class="text-[13px] font-medium">原因 <span class="text-danger">*</span></label>
        <NInput v-model:value="advReason" placeholder="例如：裁判长决定提前封榜" @keydown.enter="submitAdvance" />
        <span class="text-xs text-ink-3">记入操作日志。推进后无法撤销。</span>
      </div>
      <label v-if="nextStage === 'ARRIVAL_CHECKIN'" class="mt-3 flex items-center gap-2 text-[13px]">
        <NSwitch v-model:value="advForce" size="small" />就绪清单仍有阻塞项时强制开始
      </label>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showAdvance = false">取消</NButton>
          <NButton type="primary" :loading="submitting" :disabled="!advReason.trim()" @click="submitAdvance">推进到{{ stageName(nextStage) }}</NButton>
        </div>
      </template>
    </NModal>

    <!-- 暂停（高危） -->
    <NModal v-model:show="showPause" preset="card" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <template #header>
        <div class="flex items-start gap-3">
          <div class="emg-ic flex-none bg-danger-bg text-danger"><AlertTriangle :size="20" /></div>
          <div>
            <div class="text-base font-semibold">{{ pauseRoom ? `暂停 ${pauseRoom.name}？` : '全场暂停比赛？' }}</div>
            <div class="mt-1 text-[13px] font-normal text-ink-3">
              <template v-if="pauseRoom">{{ pauseRoom.name }} 的 {{ pauseRoom.online }} 台在线考试机将立即锁屏，其他机房照常进行。</template>
              <template v-else>全部 {{ board?.exam_online ?? 0 }} 台在线考试机将立即锁屏，计时暂停，选手无法提交。恢复后计时继续，暂停时长会记入比赛日志。</template>
            </div>
          </div>
        </div>
      </template>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">暂停原因 <span class="text-danger">*</span></label>
          <NSelect v-model:value="pauseReason" :options="PAUSE_REASONS.map((r) => ({ value: r, label: r }))" />
          <NInput v-if="pauseReason === '其他'" v-model:value="pauseOther" placeholder="请说明原因" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">锁屏提示（选手可见）</label>
          <NInput v-model:value="pauseMsg" maxlength="60" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">输入“暂停”以确认</label>
          <NInput class="w-[200px]!" v-model:value="pauseConfirm" placeholder="暂停" @keydown.enter="submitPause" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showPause = false">取消</NButton>
          <NButton type="error" :disabled="!pauseReady" :loading="submitting" @click="submitPause">暂停比赛</NButton>
        </div>
      </template>
    </NModal>

    <!-- 延长 -->
    <NModal v-model:show="showExtend" preset="card" title="延长比赛" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <p class="mt-0 text-[13px] text-ink-3">{{ extScope ? '仅该机房考试机的结束时间顺延。' : '结束时间和封榜时间同步顺延。' }}</p>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">范围</label>
          <Segmented v-if="scopeOptions.length <= 6" v-model="extScope" :options="scopeOptions" />
          <NSelect v-else v-model:value="extScope" :options="scopeOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">延长时长</label>
          <div class="grid grid-cols-4 gap-2">
            <button v-for="m in [5, 10, 15]" :key="m" type="button" class="chip-opt" :class="{ active: extMin === m }" @click="extMin = m">+{{ m }} 分钟</button>
            <button type="button" class="chip-opt" :class="{ active: extMin === 'custom' }" @click="extMin = 'custom'">自定义</button>
          </div>
          <NInputNumber class="w-[180px]!" v-if="extMin === 'custom'" v-model:value="extCustom" :min="1" :max="240">
            <template #suffix>分钟</template>
          </NInputNumber>
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">原因 <span class="text-danger">*</span></label>
          <NInput v-model:value="extReason" type="textarea" :rows="2" placeholder="例如：303 机房 09:28–09:31 断电" />
        </div>
        <div v-if="extPreview && extMinutes > 0" class="alert alert-info">
          <Info :size="16" class="flex-none" />
          <div>
            {{ extScope ? '该机房' : '' }}结束时间将由 <b>{{ extPreview.from }}</b> 改为 <b>{{ extPreview.to }}</b><template v-if="extPreview.freeze">，封榜时间改为 <b>{{ extPreview.freeze }}</b></template>。
          </div>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showExtend = false">取消</NButton>
          <NButton type="primary" :loading="submitting" @click="submitExtend">确认延长</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.tl-wrap { padding: 28px 28px 24px; overflow-x: auto; }
.tl { display: grid; position: relative; min-width: 720px; }
.tl-line, .tl-prog { position: absolute; top: 19px; height: 2px; left: calc(100% / 14); }
.tl-line { right: calc(100% / 14); background: var(--gray-200); }
.tl-prog { background: var(--brand-500); transition: width 0.4s; }
.stage { position: relative; text-align: center; padding: 0 6px; }
.stage .node {
  width: 40px; height: 40px; border-radius: 50%; margin: 0 auto 12px; display: grid; place-items: center; background: #fff;
  border: 2px solid var(--gray-300); color: var(--text-4); position: relative; z-index: 1;
}
.stage.done .node { background: var(--brand-500); border-color: var(--brand-500); color: #fff; }
.stage.current .node { border-color: var(--ok); color: var(--ok); box-shadow: 0 0 0 6px var(--ok-bg); }
.stage.paused .node { border-color: var(--danger); color: var(--danger); box-shadow: 0 0 0 6px var(--danger-bg); }
.stage .name { font-weight: 500; }
.stage.current .name { color: #067647; }
.stage.paused .name { color: var(--danger); }
.stage .plan { font-family: var(--font-num); font-size: 13px; color: var(--text-2); margin-top: 4px; }
.stage .actual { font-size: 12px; color: var(--text-3); margin-top: 2px; }
.stage .actual.late { color: #b54708; }
.cur-card {
  display: grid; grid-template-columns: 1fr auto; gap: 24px; align-items: center; padding: 22px 24px; border-top: 1px solid var(--border);
  background: linear-gradient(90deg, var(--ok-bg), #fff 60%); border-radius: 0 0 12px 12px;
}
.cur-card.paused { background: linear-gradient(90deg, var(--danger-bg), #fff 60%); }
.huge { font-family: var(--font-num); font-size: 44px; font-weight: 600; line-height: 1.1; letter-spacing: 0.02em; }
.emg { display: grid; grid-template-columns: 40px 1fr auto; gap: 14px; align-items: center; padding: 16px 20px; border-bottom: 1px solid var(--gray-100); }
.emg:last-child { border-bottom: 0; }
.emg-ic { width: 40px; height: 40px; border-radius: 10px; display: grid; place-items: center; }
.chip-opt {
  height: 40px; border: 1px solid var(--border-strong); border-radius: 8px; background: #fff; cursor: pointer;
  font-family: var(--font-num); font-size: 15px; color: var(--text-1);
}
.chip-opt.active { border-color: var(--brand-500); background: var(--brand-50); color: var(--brand-600); font-weight: 600; }
.impact { background: var(--bg-subtle); border: 1px solid var(--border); border-radius: 10px; padding: 12px 14px; }
.impact ul { margin: 6px 0 0; padding-left: 18px; color: var(--text-2); font-size: 13px; }
.impact li { margin: 4px 0; }
.option-card .radio {
  width: 16px; height: 16px; border-radius: 50%; border: 1.5px solid var(--gray-300); flex: none; margin-top: 2px; position: relative;
}
.option-card.active .radio { border-color: var(--brand-500); }
.option-card.active .radio::after { content: ""; position: absolute; inset: 3px; border-radius: 50%; background: var(--brand-500); }
.option-card:disabled { cursor: not-allowed; opacity: 0.6; }
.timeline { display: flex; flex-direction: column; }
.tl-item { position: relative; padding: 0 0 16px 20px; }
.tl-item::before { content: ""; position: absolute; left: 0; top: 6px; width: 9px; height: 9px; border-radius: 50%; background: var(--gray-300); }
.tl-item::after { content: ""; position: absolute; left: 4px; top: 18px; bottom: 0; width: 1px; background: var(--border); }
.tl-item:last-child::after { display: none; }
.tl-item.ok::before { background: var(--ok); }
.tl-item.info::before { background: var(--brand-500); }
.tl-item.danger::before { background: var(--danger); }
.tl-time { font-family: var(--font-num); font-size: 12px; color: var(--text-3); }
.tl-title { font-size: 14px; margin-top: 2px; }
.tl-meta { font-size: 12px; color: var(--text-3); margin-top: 2px; }
@media (max-width: 900px) {
  .cur-card { grid-template-columns: 1fr; }
  .cur-card > .text-right { text-align: left; }
}
</style>
