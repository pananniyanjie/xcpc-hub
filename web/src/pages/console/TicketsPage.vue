<script setup lang="ts">
/**
 * 求助工单（原型 prototype/console-tickets.html）
 * 看板按状态分列；等待超 3 分钟橙色、超 8 分钟红色；完成时选择结果，可申请时间补偿。
 * 卡片「接单」可撤销；详情抽屉含实时画面、与选手沟通（快捷回复）与处理记录。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  NButton, NCheckbox, NCheckboxGroup, NDrawer, NDrawerContent, NInput, NInputNumber, NModal, NPopover, NSelect, NSwitch,
} from 'naive-ui'
import {
  Download, Plus, X, ChevronDown, Monitor, Mouse, LogOut, MessageSquare, IdCard, PenLine, Wrench, Check, Send, Play, Users, ArrowLeftRight,
} from 'lucide-vue-next'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useNotifyStore } from '@/app/stores/notify'
import { useOverviewStore } from '@/app/stores/overview'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { useTerms } from '@/app/i18n/useTerms'
import { TICKET_CATEGORY_LABELS } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { downloadXlsx } from '@/app/ui/download'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

interface Ticket {
  id: string
  room_id: string
  room_name: string
  seat_code: string
  team_id: string
  team_name: string
  org_name: string
  device_id: string
  category: string
  message: string
  status: 'OPEN' | 'CLAIMED' | 'RESOLVED'
  assignee: string
  resolution: string
  created_at: string
  accepted_at: string
  resolved_at: string
}
interface Msg { id: string; sender_role: string; sender_name: string; content: string; created_at: string }
interface Assignee { username: string; display_name: string; roles: string; scope: string; busy: number }

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const notify = useNotifyStore()
const overview = useOverviewStore()
const dock = useVideoDockStore()
const { terms } = useTerms()

const WARN_SEC = 3 * 60
const DANGER_SEC = 8 * 60
const CAT_META: Record<string, { icon: Component; cls: string }> = {
  HARDWARE_FAULT: { icon: Monitor, cls: 'cat-dev' },
  TECH_HELP: { icon: Wrench, cls: 'cat-dev' },
  PERIPHERAL_SWAP: { icon: Mouse, cls: 'cat-per' },
  IDENTITY_ISSUE: { icon: IdCard, cls: 'cat-per' },
  LEAVE_SEAT: { icon: LogOut, cls: 'cat-away' },
  PAPER_PEN: { icon: PenLine, cls: 'cat-other' },
  OTHER: { icon: MessageSquare, cls: 'cat-other' },
}
const catMeta = (c: string) => CAT_META[c] || CAT_META.OTHER
const catLabel = (c: string) => TICKET_CATEGORY_LABELS[c] || '其他'

const tickets = ref<Ticket[]>([])
const stats = ref({ today: 0, avg: 0 })
const loaded = ref(false)
const fRooms = ref<string[]>([])
const fCats = ref<string[]>([])
const onlyMine = ref(false)
const canHandle = computed(() => session.hasPerm('ticket.handle'))
const busyId = ref('')
let offWs: (() => void) | null = null

/* ---------------- 数据 ---------------- */
async function load() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<{ tickets: Ticket[]; today_count: number; avg_response_sec: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/helpdesk/board`,
    )
    tickets.value = res.tickets || []
    stats.value = { today: res.today_count || 0, avg: res.avg_response_sec || 0 }
    if (active.value) active.value = tickets.value.find((t) => t.id === active.value!.id) || active.value
  } catch (err: any) {
    if (!loaded.value) toast.error(err?.message || '工单加载失败')
  } finally {
    loaded.value = true
  }
}

const roomOptions = computed(() => {
  const m = new Map<string, string>()
  tickets.value.forEach((t) => t.room_id && m.set(t.room_id, t.room_name || t.room_id))
  return [...m].map(([value, label]) => ({ value, label }))
})
const catOptions = computed(() => [...new Set(tickets.value.map((t) => t.category))].map((c) => ({ value: c, label: catLabel(c) })))
const roomFilterLabel = computed(() => {
  if (!fRooms.value.length) return '机房'
  const names = fRooms.value.map((id) => roomOptions.value.find((r) => r.value === id)?.label || id)
  return `机房：${names.slice(0, 2).join('、')}${names.length > 2 ? ` 等 ${names.length} 个` : ''}`
})

const filtered = computed(() =>
  tickets.value.filter((t) => {
    if (fRooms.value.length && !fRooms.value.includes(t.room_id)) return false
    if (fCats.value.length && !fCats.value.includes(t.category)) return false
    // “只看我的”只作用于处理中/已完成；待接单的工单本就没有处理人，仍需全部可见
    if (onlyMine.value && t.status !== 'OPEN' && t.assignee !== session.displayName) return false
    return true
  }),
)
const TICKET_STATUS: Record<string, string> = { OPEN: '待接单', CLAIMED: '处理中', RESOLVED: '已完成' }
function exportTickets() {
  const fmt = (iso: string) => (iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '')
  downloadXlsx(`求助工单-${contest.currentContest?.short_code || ''}`, ['机房', '机位', terms.value.entryName, '学校', '类别', '内容', '状态', '处理人', '处理结果', '发起时间', '接单时间', '完成时间'],
    filtered.value.map((t) => [t.room_name, t.seat_code, t.team_name, t.org_name, TICKET_CATEGORY_LABELS[t.category] || t.category, t.message, TICKET_STATUS[t.status] || t.status, t.assignee, t.resolution, fmt(t.created_at), fmt(t.accepted_at), fmt(t.resolved_at)]),
    { sheet: '求助工单', contestId: contest.currentContestId })
    .then(() => toast.ok(`已导出 ${filtered.value.length} 条`))
    .catch((e: any) => toast.error(e?.message || '导出失败'))
}
const lanes = computed(() => {
  const open = filtered.value.filter((t) => t.status === 'OPEN').sort((a, b) => a.created_at.localeCompare(b.created_at))
  const doing = filtered.value.filter((t) => t.status === 'CLAIMED').sort((a, b) => a.created_at.localeCompare(b.created_at))
  const done = filtered.value.filter((t) => t.status === 'RESOLVED').sort((a, b) => (b.resolved_at || '').localeCompare(a.resolved_at || ''))
  return { open, doing, done }
})
const showAllDone = ref(false)

/* ---------------- 计时 ---------------- */
const nowMs = computed(() => contest.calibratedNowMs)
const sec = (iso?: string, until?: number) => {
  const t = iso ? Date.parse(iso) : NaN
  return Number.isNaN(t) ? 0 : Math.max(0, Math.floor(((until ?? nowMs.value) - t) / 1000))
}
const mmss = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
const waitSec = (t: Ticket) => sec(t.created_at)
const lateCls = (t: Ticket) => (t.status !== 'OPEN' ? '' : waitSec(t) >= DANGER_SEC ? 'late-danger' : waitSec(t) >= WARN_SEC ? 'late-warn' : '')
const waitCls = (t: Ticket) => (t.status !== 'OPEN' ? '' : waitSec(t) >= DANGER_SEC ? 'd' : waitSec(t) >= WARN_SEC ? 'w' : '')
const clockOf = (iso?: string, withSec = false) => {
  const t = iso ? Date.parse(iso) : NaN
  if (Number.isNaN(t)) return '—'
  const d = new Date(t)
  const parts = [d.getHours(), d.getMinutes(), ...(withSec ? [d.getSeconds()] : [])]
  return parts.map((v) => String(v).padStart(2, '0')).join(':')
}
const durText = (s: number) => (s >= 60 ? `${Math.floor(s / 60)} 分 ${String(s % 60).padStart(2, '0')} 秒` : `${s} 秒`)
const avgText = computed(() => (stats.value.avg ? durText(stats.value.avg) : '—'))

/* ---------------- 操作 ---------------- */
const base = (id: string) => `/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/helpdesk/${encodeURIComponent(id)}`

async function accept(t: Ticket) {
  busyId.value = t.id
  try {
    await api.post(`${base(t.id)}/accept`, {})
    t.status = 'CLAIMED'
    t.assignee = session.displayName
    t.accepted_at = new Date(nowMs.value).toISOString()
    toast.ok(`已接单 ${t.seat_code || ''}`.trim(), async () => {
      try {
        await api.post(`${base(t.id)}/release`, {})
        toast.info('已撤销接单')
      } catch (err: any) {
        toast.error(err?.message || '撤销失败')
      }
      load()
      overview.scheduleReload(300)
    })
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '接单失败，请重试')
  } finally {
    busyId.value = ''
  }
}

/* 转派 */
const showAssign = ref(false)
const assignTarget = ref<Ticket | null>(null)
const assignees = ref<Assignee[]>([])
const assignPick = ref('')
const assignLoading = ref(false)
async function openAssign(t: Ticket) {
  assignTarget.value = t
  assignPick.value = ''
  assignees.value = []
  showAssign.value = true
  assignLoading.value = true
  try {
    const res = await api.get<{ assignees: Assignee[] }>(`${base(t.id)}/assignees`)
    assignees.value = (res.assignees || []).filter((a) => a.display_name !== t.assignee)
    assignPick.value = assignees.value[0]?.display_name || ''
  } catch (err: any) {
    toast.error(err?.message || '读取人员失败')
  } finally {
    assignLoading.value = false
  }
}
async function submitAssign() {
  const t = assignTarget.value
  if (!t || !assignPick.value) return
  try {
    await api.post(`${base(t.id)}/transfer`, { assignee: assignPick.value })
    showAssign.value = false
    toast.ok(`已转派给 ${assignPick.value}`)
    load()
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '转派失败')
  }
}

/* 完成 */
const OUTCOMES = [
  { value: 'fixed', label: '已修复' },
  { value: 'replaced', label: '已更换设备' },
  { value: 'swapped', label: '已换座' },
  { value: 'none', label: '无需处理' },
]
const showDone = ref(false)
const doneTarget = ref<Ticket | null>(null)
const doneOutcome = ref('fixed')
const doneNote = ref('')
const doneComp = ref<'0' | '3' | '5' | 'custom'>('0')
const doneCompCustom = ref<number | null>(10)
const doneSubmitting = ref(false)
function openDone(t: Ticket) {
  doneTarget.value = t
  doneOutcome.value = t.category === 'LEAVE_SEAT' ? 'none' : 'fixed'
  doneNote.value = ''
  doneComp.value = '0'
  showDone.value = true
}
async function submitDone() {
  const t = doneTarget.value
  if (!t) return
  const minutes = doneComp.value === 'custom' ? Number(doneCompCustom.value || 0) : Number(doneComp.value)
  doneSubmitting.value = true
  try {
    await api.post(`${base(t.id)}/complete`, { outcome: doneOutcome.value, note: doneNote.value.trim(), compensation_minutes: minutes })
    showDone.value = false
    if (active.value?.id === t.id) active.value = null
    toast.ok(minutes > 0 ? `工单已完成，补偿 ${minutes} 分钟申请已记入处理结果与审计日志` : '工单已完成')
    load()
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '提交失败')
  } finally {
    doneSubmitting.value = false
  }
}

/* 代为登记 */
const showCreate = ref(false)
const createForm = ref({ seat: '', category: 'HARDWARE_FAULT', message: '' })
const seatOptions = ref<{ label: string; value: string; room_id: string; team_id: string; device_id: string }[]>([])
async function openCreate() {
  createForm.value = { seat: '', category: 'HARDWARE_FAULT', message: '' }
  showCreate.value = true
  if (!seatOptions.value.length) {
    try {
      const res = await api.get<any[]>(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/seats`)
      seatOptions.value = (res || [])
        .filter((s) => s.seat_code && session.allowsRoom(s.room_id))
        .map((s) => ({
          value: s.seat_code,
          label: `${s.seat_code}${s.team_name ? ` · ${s.team_name}` : ''}`,
          room_id: s.room_id,
          team_id: s.team_id || '',
          device_id: s.device_id || '',
        }))
    } catch {
      seatOptions.value = []
    }
  }
}
async function submitCreate() {
  const f = createForm.value
  const seat = seatOptions.value.find((s) => s.value === f.seat)
  if (!seat || !f.message.trim()) {
    toast.warn('请选择机位并填写求助内容')
    return
  }
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/helpdesk`, {
      seat_code: seat.value,
      room_id: seat.room_id,
      team_id: seat.team_id,
      device_id: seat.device_id,
      category: f.category,
      message: f.message.trim(),
    })
    showCreate.value = false
    toast.ok(`已为 ${seat.value} 登记求助`)
    load()
  } catch (err: any) {
    toast.error(err?.message || '登记失败')
  }
}

/* ---------------- 详情抽屉 ---------------- */
const active = ref<Ticket | null>(null)
const messages = ref<Msg[]>([])
const reply = ref('')
const chatEl = ref<HTMLElement | null>(null)
const QUICK_REPLIES = ['马上到', '请稍等', '已为你登记']
async function openTicket(t: Ticket) {
  active.value = t
  messages.value = []
  reply.value = ''
  await loadMessages()
}
async function loadMessages() {
  const t = active.value
  if (!t) return
  try {
    const res = await api.get<Msg[] | null>(`${base(t.id)}/messages`)
    messages.value = res || []
    nextTick(() => chatEl.value?.scrollTo({ top: chatEl.value.scrollHeight }))
  } catch {
    messages.value = []
  }
}
async function sendReply(text?: string) {
  const t = active.value
  const content = (text ?? reply.value).trim()
  if (!t || !content) return
  try {
    await api.post(`${base(t.id)}/messages`, { content })
    if (text === undefined) reply.value = ''
    await loadMessages()
  } catch (err: any) {
    toast.error(err?.message || '发送失败')
  }
}
/** 处理记录：由工单字段推导（发起 → 接单 → 完成），等待超时标红 */
const history = computed(() => {
  const t = active.value
  if (!t) return []
  const items: { time: string; tone: string; title: string; meta?: string }[] = [
    { time: clockOf(t.created_at, true), tone: 'warn', title: `${terms.value.entry}发起求助`, meta: catLabel(t.category) },
  ]
  const waited = t.accepted_at ? sec(t.created_at, Date.parse(t.accepted_at)) : waitSec(t)
  if (t.status === 'OPEN' && waited >= DANGER_SEC) items.push({ time: '—', tone: 'danger', title: `已等待 ${durText(waited)}，超过 8 分钟仍无人接单` })
  if (t.accepted_at) items.push({ time: clockOf(t.accepted_at, true), tone: 'info', title: `${t.assignee || '工作人员'} 接单`, meta: `响应 ${durText(waited)}` })
  if (t.status === 'RESOLVED') {
    items.push({
      time: clockOf(t.resolved_at, true),
      tone: 'ok',
      title: '处理完成',
      meta: [t.resolution, t.accepted_at && t.resolved_at ? `用时 ${durText(sec(t.accepted_at, Date.parse(t.resolved_at)))}` : ''].filter(Boolean).join(' · '),
    })
  }
  return items
})
function viewLive(t: Ticket) {
  if (!t.seat_code) return
  dock.openSeat({ seatId: t.seat_code, roomId: t.room_id, teamId: t.team_id, teamName: t.team_name, orgName: t.org_name, severity: 'warn' })
}

// 总览「接单」等入口跳转 ?id=xxx：打开对应工单
function applyRouteId() {
  const id = typeof route.query.id === 'string' ? route.query.id : ''
  const t = id && tickets.value.find((x) => x.id === id)
  if (t) openTicket(t)
}

watch(() => contest.currentContestId, async () => {
  tickets.value = []
  loaded.value = false
  await load()
  applyRouteId()
}, { immediate: true })
watch(() => route.query.id, applyRouteId)

let reloadTimer: ReturnType<typeof setTimeout> | null = null
onMounted(() => {
  offWs = realtime.on('ticket', (p: any) => {
    if (active.value && p?.id === active.value.id) loadMessages()
    if (reloadTimer) return
    reloadTimer = setTimeout(() => { reloadTimer = null; load() }, 500)
  })
})
onBeforeUnmount(() => {
  offWs?.()
  if (reloadTimer) clearTimeout(reloadTimer)
})
</script>

<template>
  <div class="page page-wide">
    <PageHeader title="求助工单" crumb="赛中运行">
      <template #actions>
        <span class="text-[13px] text-ink-3">
          平均响应 <b class="num font-medium text-ink-1">{{ avgText }}</b> · 今日 {{ stats.today }} 单
        </span>
        <NButton :disabled="!filtered.length" @click="exportTickets">
          <template #icon><Download :size="16" /></template>
          导出 Excel
        </NButton>
        <NButton v-if="canHandle" @click="openCreate">
          <template #icon><Plus :size="16" /></template>
          代为登记
        </NButton>
      </template>
    </PageHeader>

    <div class="mb-4 flex flex-wrap items-center gap-2">
      <NPopover trigger="click" placement="bottom-start">
        <template #trigger>
          <button type="button" class="filter-chip" :class="{ applied: fRooms.length }">
            {{ roomFilterLabel }}
            <X v-if="fRooms.length" :size="13" @click.stop="fRooms = []" />
            <ChevronDown v-else :size="13" />
          </button>
        </template>
        <NCheckboxGroup v-model:value="fRooms">
          <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1">
            <NCheckbox v-for="r in roomOptions" :key="r.value" :value="r.value" :label="r.label" />
            <span v-if="!roomOptions.length" class="text-xs text-ink-3">暂无机房</span>
          </div>
        </NCheckboxGroup>
      </NPopover>
      <NPopover trigger="click" placement="bottom-start">
        <template #trigger>
          <button type="button" class="filter-chip" :class="{ applied: fCats.length }">
            {{ fCats.length ? `类别：${fCats.map(catLabel).join('、')}` : '类别' }}
            <X v-if="fCats.length" :size="13" @click.stop="fCats = []" />
            <ChevronDown v-else :size="13" />
          </button>
        </template>
        <NCheckboxGroup v-model:value="fCats">
          <div class="flex flex-col gap-2 py-1">
            <NCheckbox v-for="o in catOptions" :key="o.value" :value="o.value" :label="o.label" />
            <span v-if="!catOptions.length" class="text-xs text-ink-3">暂无工单</span>
          </div>
        </NCheckboxGroup>
      </NPopover>
      <label class="ml-2 flex cursor-pointer items-center gap-2 text-[13px]">
        <NSwitch v-model:value="onlyMine" size="small" />只看我的
      </label>
      <div class="flex-1" />
      <label class="flex cursor-pointer items-center gap-2 text-[13px] text-ink-3">
        <NSwitch :value="notify.soundEnabled" size="small" @update:value="notify.setSoundEnabled" />新工单提示音
      </label>
    </div>

    <div class="board">
      <!-- 待接单 -->
      <div class="lane">
        <div class="lane-head"><span>待接单<span class="n">{{ lanes.open.length }}</span></span></div>
        <div v-if="loaded && !lanes.open.length" class="py-8 text-center text-[13px] text-ink-3">没有待接单的求助</div>
        <div v-for="t in lanes.open" :key="t.id" class="tk" :class="lateCls(t)" role="button" tabindex="0" @click="openTicket(t)" @keydown.enter="openTicket(t)">
          <div class="flex items-center gap-2">
            <span class="cat" :class="catMeta(t.category).cls"><component :is="catMeta(t.category).icon" :size="14" /></span>
            <span class="tk-seat">{{ t.seat_code || '现场' }}</span>
            <span class="text-xs text-ink-3">{{ catLabel(t.category) }}</span>
            <span class="flex-1" />
            <span class="wait num" :class="waitCls(t)" :title="`已等待 ${durText(waitSec(t))}`">{{ mmss(waitSec(t)) }}</span>
          </div>
          <div class="tk-msg">{{ t.message || '请求工作人员到场协助' }}</div>
          <div class="text-xs text-ink-3">{{ [t.team_name, t.org_name].filter(Boolean).join(' · ') || t.room_name }}</div>
          <div v-if="canHandle" class="mt-2.5 flex gap-1.5" @click.stop>
            <NButton type="primary" size="small" :loading="busyId === t.id" @click="accept(t)">接单</NButton>
            <NButton size="small" @click="openAssign(t)">转派</NButton>
          </div>
        </div>
      </div>

      <!-- 处理中 -->
      <div class="lane">
        <div class="lane-head"><span>处理中<span class="n">{{ lanes.doing.length }}</span></span></div>
        <div v-if="loaded && !lanes.doing.length" class="py-8 text-center text-[13px] text-ink-3">没有处理中的工单</div>
        <div v-for="t in lanes.doing" :key="t.id" class="tk" role="button" tabindex="0" @click="openTicket(t)" @keydown.enter="openTicket(t)">
          <div class="flex items-center gap-2">
            <span class="cat" :class="catMeta(t.category).cls"><component :is="catMeta(t.category).icon" :size="14" /></span>
            <span class="tk-seat">{{ t.seat_code || '现场' }}</span>
            <span class="text-xs text-ink-3">{{ catLabel(t.category) }}</span>
            <span class="flex-1" />
            <span class="wait num">{{ mmss(waitSec(t)) }}</span>
          </div>
          <div class="tk-msg">{{ t.message || '请求工作人员到场协助' }}</div>
          <div class="flex items-center gap-2 text-xs text-ink-3">
            <span class="grid size-[22px] place-items-center rounded-full bg-brand-100 text-[11px] font-medium text-brand-700">{{ (t.assignee || '?').slice(0, 1) }}</span>
            {{ t.assignee || '工作人员' }} 处理中<template v-if="t.accepted_at"> · {{ Math.max(1, Math.floor(sec(t.accepted_at) / 60)) }} 分钟</template>
          </div>
          <div v-if="canHandle" class="mt-2.5 flex gap-1.5" @click.stop>
            <NButton size="small" @click="openDone(t)">
              <template #icon><Check :size="14" /></template>
              完成
            </NButton>
            <NButton text size="small" @click="openAssign(t)">转派</NButton>
          </div>
        </div>
      </div>

      <!-- 已完成 -->
      <div class="lane">
        <div class="lane-head">
          <span>已完成<span class="n">{{ lanes.done.length }}</span></span>
          <NButton v-if="lanes.done.length > 8" text size="small" type="primary" @click="showAllDone = !showAllDone">
            {{ showAllDone ? '收起' : '查看全部' }}
          </NButton>
        </div>
        <div v-if="loaded && !lanes.done.length" class="py-8 text-center text-[13px] text-ink-3">暂无已完成工单</div>
        <div
          v-for="t in showAllDone ? lanes.done : lanes.done.slice(0, 8)"
          :key="t.id"
          class="tk opacity-85"
          role="button"
          tabindex="0"
          @click="openTicket(t)"
          @keydown.enter="openTicket(t)"
        >
          <div class="flex items-center gap-2">
            <span class="cat" :class="catMeta(t.category).cls"><component :is="catMeta(t.category).icon" :size="14" /></span>
            <span class="tk-seat">{{ t.seat_code || '现场' }}</span>
            <span class="text-xs text-ink-3">{{ catLabel(t.category) }}</span>
            <span class="flex-1" />
            <span class="status ok text-xs">{{ clockOf(t.resolved_at) }}</span>
          </div>
          <div class="tk-msg">{{ t.resolution || t.message }}</div>
          <div class="flex items-center gap-2 text-xs text-ink-3">
            <span class="grid size-[22px] place-items-center rounded-full bg-ok-bg text-[11px] font-medium text-ok-text">{{ (t.assignee || '?').slice(0, 1) }}</span>
            {{ t.assignee || '—' }}<template v-if="t.accepted_at && t.resolved_at"> · 用时 {{ durText(sec(t.accepted_at, Date.parse(t.resolved_at))) }}</template>
          </div>
        </div>
      </div>
    </div>

    <!-- 详情抽屉 -->
    <NDrawer :show="!!active" width="min(520px, 100vw)" placement="right" @update:show="(v: boolean) => !v && (active = null)">
      <NDrawerContent v-if="active" closable :native-scrollbar="false" body-content-style="padding: 16px 20px" footer-style="justify-content: space-between">
        <template #header>
          <div>
            <div class="flex items-center gap-2">
              <span class="tk-seat text-[17px]">{{ active.seat_code || '现场' }}</span>
              <span v-if="active.status === 'OPEN'" class="tag" :class="waitSec(active) >= DANGER_SEC ? 'tag-danger' : waitSec(active) >= WARN_SEC ? 'tag-warn' : 'tag-info'">
                等待 {{ mmss(waitSec(active)) }}
              </span>
              <span v-else-if="active.status === 'CLAIMED'" class="tag tag-info">{{ active.assignee }} 处理中</span>
              <span v-else class="tag tag-ok">已完成</span>
            </div>
            <div class="mt-0.5 text-[13px] font-normal text-ink-3">
              {{ [catLabel(active.category), active.team_name, active.org_name].filter(Boolean).join(' · ') }}
            </div>
          </div>
        </template>

        <div class="flex flex-col gap-4">
          <button type="button" class="video-entry" :disabled="!active.seat_code" @click="viewLive(active)">
            <span class="absolute top-2 left-2.5"><span class="tag tag-info">实时画面</span></span>
            <span class="grid size-12 place-items-center rounded-full bg-white/15"><Play :size="20" /></span>
          </button>
          <div class="flex gap-2">
            <NButton size="small" class="flex-1" :disabled="!active.team_id" @click="router.push(`/console/teams/${encodeURIComponent(active.team_id)}`)">
              <template #icon><Users :size="14" /></template>
              {{ terms.dossier }}
            </NButton>
            <NButton
              v-if="session.hasPerm('seat.swap')"
              size="small"
              class="flex-1"
              @click="router.push({ path: '/console/proctor', query: { room: active.room_id, seat: active.seat_code, swap: '1' } })"
            >
              <template #icon><ArrowLeftRight :size="14" /></template>
              换座
            </NButton>
          </div>

          <div>
            <div class="mb-2 text-sm font-semibold">与{{ terms.entry }}沟通</div>
            <div ref="chatEl" class="flex max-h-[260px]! flex-col gap-2.5 overflow-y-auto">
              <div class="bubble them">{{ active.message || '请求工作人员到场协助' }}<small>{{ clockOf(active.created_at) }} · {{ terms.entry }}</small></div>
              <div v-for="m in messages" :key="m.id" class="bubble" :class="m.sender_role === 'staff' ? 'me' : 'them'">
                {{ m.content }}<small>{{ clockOf(m.created_at) }} · {{ m.sender_name }}</small>
              </div>
            </div>
            <template v-if="active.status !== 'RESOLVED'">
              <div class="mt-3 flex gap-2">
                <NInput v-model:value="reply" placeholder="发送消息到考试端" @keydown.enter.prevent="sendReply()" />
                <NButton type="primary" :disabled="!reply.trim()" aria-label="发送" @click="sendReply()">
                  <template #icon><Send :size="16" /></template>
                </NButton>
              </div>
              <div class="mt-2 flex flex-wrap gap-1.5">
                <button v-for="q in QUICK_REPLIES" :key="q" type="button" class="filter-chip !h-[26px]" @click="sendReply(q)">{{ q }}</button>
              </div>
            </template>
          </div>

          <div>
            <div class="mb-2 text-sm font-semibold">处理记录</div>
            <div class="flex flex-col">
              <div v-for="(h, i) in history" :key="i" class="flex gap-3 pb-3 text-[13px]">
                <span class="mt-1.5 size-2 shrink-0 rounded-full" :class="{ 'bg-warn': h.tone === 'warn', 'bg-danger': h.tone === 'danger', 'bg-brand-500': h.tone === 'info', 'bg-ok': h.tone === 'ok' }" />
                <span class="min-w-0 flex-1">
                  <span class="num mr-2 text-xs text-ink-3">{{ h.time }}</span>{{ h.title }}
                  <span v-if="h.meta" class="block text-xs text-ink-3">{{ h.meta }}</span>
                </span>
              </div>
            </div>
          </div>
        </div>

        <template v-if="canHandle && active.status !== 'RESOLVED'" #footer>
          <NButton @click="openAssign(active)">转派</NButton>
          <NButton v-if="active.status === 'OPEN'" type="primary" :loading="busyId === active.id" @click="accept(active)">接单</NButton>
          <NButton v-else type="primary" @click="openDone(active)">
            <template #icon><Check :size="16" /></template>
            完成
          </NButton>
        </template>
      </NDrawerContent>
    </NDrawer>

    <!-- 转派 -->
    <NModal v-model:show="showAssign" preset="card" title="转派工单" :style="{ width: '440px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="mb-3 text-[13px] text-ink-3">{{ assignTarget?.seat_code }} · {{ catLabel(assignTarget?.category || '') }}</div>
      <div v-if="assignLoading" class="py-6 text-center text-[13px] text-ink-3">正在读取可转派人员…</div>
      <div v-else-if="!assignees.length" class="py-6 text-center text-[13px] text-ink-3">没有其他可接单的工作人员管辖该机房</div>
      <div v-else class="flex max-h-[320px]! flex-col gap-2 overflow-y-auto">
        <button
          v-for="a in assignees"
          :key="a.username"
          type="button"
          class="option-card"
          :class="{ active: assignPick === a.display_name }"
          @click="assignPick = a.display_name"
        >
          <span class="grid size-8 shrink-0 place-items-center rounded-full bg-brand-100 text-[13px] font-semibold text-brand-700">{{ a.display_name.slice(0, 1) }}</span>
          <span class="min-w-0 flex-1 text-left">
            <span class="block font-medium">{{ a.display_name }}</span>
            <span class="block truncate text-xs text-ink-3">{{ a.roles }} · {{ a.scope }} · {{ a.busy ? `处理中 ${a.busy} 单` : '空闲' }}</span>
          </span>
        </button>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showAssign = false">取消</NButton>
          <NButton type="primary" :disabled="!assignPick" @click="submitAssign">转派</NButton>
        </div>
      </template>
    </NModal>

    <!-- 完成 -->
    <NModal v-model:show="showDone" preset="card" title="完成工单" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="mb-4 text-[13px] text-ink-3">{{ doneTarget?.seat_code }} · {{ doneTarget?.message }}</div>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">处理结果</span>
          <div class="flex flex-wrap gap-2">
            <button v-for="o in OUTCOMES" :key="o.value" type="button" class="filter-chip" :class="{ applied: doneOutcome === o.value }" @click="doneOutcome = o.value">
              {{ o.label }}
            </button>
          </div>
        </div>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">说明</span>
          <NInput v-model:value="doneNote" type="textarea" :autosize="{ minRows: 2 }" :placeholder="`简要记录处理过程，会进入${terms.dossier}`" />
        </label>
        <div class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">补偿比赛时间</span>
          <div class="flex flex-wrap items-center gap-3">
            <Segmented
              v-model="doneComp"
              aria-label="补偿比赛时间"
              :options="[
                { value: '0', label: '不补偿' },
                { value: '3', label: '3 分钟' },
                { value: '5', label: '5 分钟' },
                { value: 'custom', label: '自定义' },
              ]"
            />
            <NInputNumber v-if="doneComp === 'custom'" v-model:value="doneCompCustom" :min="1" :max="60" size="small" class="w-[120px]!">
              <template #suffix>分钟</template>
            </NInputNumber>
          </div>
          <span class="text-xs text-ink-3">补偿申请会写入处理结果和审计日志，由赛事主管在“赛程控制”中执行延时后生效。</span>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showDone = false">取消</NButton>
          <NButton type="primary" :loading="doneSubmitting" @click="submitDone">完成</NButton>
        </div>
      </template>
    </NModal>

    <!-- 代为登记 -->
    <NModal v-model:show="showCreate" preset="card" title="代为登记求助" :style="{ width: '480px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="flex flex-col gap-4">
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">机位</span>
          <NSelect v-model:value="createForm.seat" filterable :options="seatOptions" :placeholder="`输入机位号或${terms.entryName}搜索`" />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">类别</span>
          <NSelect v-model:value="createForm.category" :options="Object.entries(TICKET_CATEGORY_LABELS).map(([value, label]) => ({ value, label }))" />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">求助内容</span>
          <NInput v-model:value="createForm.message" type="textarea" :autosize="{ minRows: 2 }" placeholder="例如：键盘失灵，部分按键无反应" />
        </label>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" @click="submitCreate">登记</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.board { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 16px; align-items: start; }
.lane { background: var(--gray-100); border-radius: var(--radius-lg); padding: 12px; min-height: 560px; }
.lane-head { display: flex; align-items: center; justify-content: space-between; padding: 2px 4px 12px; font-weight: 600; }
.lane-head .n { font-family: var(--font-num); font-weight: 500; color: var(--text-3); margin-left: 6px; }
.tk {
  background: #fff; border: 1px solid var(--border); border-radius: 10px; padding: 12px 14px; margin-bottom: 10px;
  cursor: pointer; transition: box-shadow 0.15s, transform 0.15s; position: relative; outline: none;
}
.tk:hover, .tk:focus-visible { box-shadow: var(--shadow-md); transform: translateY(-1px); }
.tk.late-warn { border-left: 3px solid var(--warn); }
.tk.late-danger { border-left: 3px solid var(--danger); }
.tk-seat { font-family: var(--font-num); font-weight: 600; font-size: 15px; }
.cat { width: 26px; height: 26px; border-radius: 7px; display: grid; place-items: center; flex: none; }
.cat-dev { background: var(--danger-bg); color: var(--danger); }
.cat-per { background: var(--info-bg); color: var(--brand-600); }
.cat-away { background: var(--warn-bg); color: #b54708; }
.cat-other { background: var(--gray-100); color: var(--text-2); }
.tk-msg { margin: 8px 0 10px; font-size: 13.5px; color: var(--text-1); }
.wait { font-size: 12px; color: var(--text-3); }
.wait.w { color: #b54708; font-weight: 600; }
.wait.d { color: var(--danger); font-weight: 600; }
.bubble { max-width: 80%; padding: 8px 12px; border-radius: 12px; font-size: 13.5px; }
.bubble.them { background: var(--gray-100); align-self: flex-start; border-top-left-radius: 4px; }
.bubble.me { background: var(--brand-500); color: #fff; align-self: flex-end; border-top-right-radius: 4px; }
.bubble small { display: block; font-size: 11px; opacity: 0.7; margin-top: 2px; }
.video-entry {
  border: 0; border-radius: 10px; background: #0b1220; aspect-ratio: 16 / 9; position: relative; overflow: hidden;
  display: grid; place-items: center; color: #e4e7ec; cursor: pointer; width: 100%;
}
.video-entry:disabled { cursor: not-allowed; opacity: 0.6; }

@media (max-width: 1100px) {
  .board { grid-template-columns: 1fr; }
  .lane { min-height: 0; }
}
</style>
