<script setup lang="ts">
/**
 * 监考中心（原型 prototype/console-proctor.html）
 * 机房切换 + 状态芯片（点击后其余机位变暗）+ 平面图 / 紧凑网格；
 * 机位墙：单击选中、Ctrl/Shift 多选、空白处拖动框选、双击直接看画面、Esc 取消；悬停气泡卡；
 * 右侧事件 / 工单栏（点击闪烁定位机位，内联查看画面 / 研判 / 接单）；
 * 底部批量条：查看画面 / 发消息 / 锁屏 / 更多；支持 ?room= ?seat=（定位）与 &swap=1（换到备用机）。
 */
import { computed, h, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NDropdown, NInput, NModal } from 'naive-ui'
import type { DropdownOption } from 'naive-ui'
import {
  Video, MessageSquare, Lock, MoreHorizontal, X, Map as MapIcon, LayoutGrid, Unlock, RefreshCw,
  ArrowLeftRight, User, Terminal, History,
} from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useVideoDockStore, type DockedSeatStream } from '@/app/stores/videoDock'
import { useOverviewStore } from '@/app/stores/overview'
import { STAGE_LABELS, TICKET_CATEGORY_LABELS } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import CommandWizard, { type CommandTargetDevice } from '@/components/CommandWizard.vue'
import CommandReceipt from '@/components/CommandReceipt.vue'
import RoomMap from '@/components/RoomMap.vue'

type WallState = 'normal' | 'warn' | 'danger' | 'offline' | 'empty' | 'spare'
interface Seat {
  seat_id: string
  room_id: string
  seat_code: string
  row_idx: number
  col_idx: number
  pos_x?: number
  pos_y?: number
  seat_status: string
  wall_state: WallState
  badges: string[]
  team_id: string
  team_name: string
  org_name: string
  checkin_stage: string
  solved: number
  client_id: string
  ip_addr: string
  online: boolean
  last_seen_at: string
  recent_events: string[] | null
}
interface AlertItem {
  id: string
  room_id: string
  room_name: string
  seat_code: string
  team_id: string
  team_name: string
  severity: string
  alert_type: string
  title: string
  hit_count: number
  status: string
  created_at: string
}
interface Ticket {
  id: string
  room_id: string
  room_name: string
  seat_code: string
  team_id: string
  team_name: string
  category: string
  message: string
  status: 'OPEN' | 'CLAIMED' | 'RESOLVED'
  assignee: string
  created_at: string
}

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const dock = useVideoDockStore()
const overview = useOverviewStore()
const { terms } = useTerms()

const cid = computed(() => contest.currentContestId)
// 发消息/锁屏/解锁/刷新配置属于基础指令；只有高危指令权限的账号在“更多指令”中操作
const canCommand = computed(() => session.hasPerm('device.command.basic'))
const canWizard = computed(() => canCommand.value || session.hasPerm('device.command.danger'))
const canViewAlerts = computed(() => session.hasPerm('alert.view'))
const canViewTickets = computed(() => session.hasPerm('ticket.view'))
const canSwap = computed(() => session.hasPerm('seat.swap'))
const canHandle = computed(() => session.hasPerm('ticket.handle'))

/* ---------------- 数据 ---------------- */
const seats = ref<Seat[]>([])
const alerts = ref<AlertItem[]>([])
const tickets = ref<Ticket[]>([])
const loaded = ref(false)

async function loadSeats() {
  if (!cid.value) return
  try {
    const res = await api.get<{ seats: Seat[] }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/seat-states`)
    seats.value = (res.seats || []).map((s) => ({ ...s, badges: s.badges || [], recent_events: s.recent_events || [] }))
  } catch (err: any) {
    if (!loaded.value) toast.error(err?.message || '机位状态加载失败')
  } finally {
    loaded.value = true
  }
}
async function loadAlerts() {
  if (!cid.value || !canViewAlerts.value) return
  try {
    const res = await api.get<{ alerts: AlertItem[] }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/proctor/alerts/board`)
    alerts.value = res.alerts || []
  } catch {
    alerts.value = []
  }
}
async function loadTickets() {
  if (!cid.value || !canViewTickets.value) return
  try {
    const res = await api.get<{ tickets: Ticket[] }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/helpdesk/board`)
    tickets.value = res.tickets || []
  } catch {
    tickets.value = []
  }
}
const loadAll = () => Promise.all([loadSeats(), loadAlerts(), loadTickets()])

/* ---------------- 机房 / 筛选 ---------------- */
const roomName = (id: string) => contest.rooms.find((r) => r.id === id)?.name || id
const roomEls = (id: string) => contest.rooms.find((r) => r.id === id)?.vector_elements || []
/** 机房在“机房与机位”中摆放过机位（坐标不全为 0）时，平面图按真实位置显示 */
const hasCoords = (list: Seat[]) => list.length > 0 && list.some((s) => (s.pos_x || 0) > 0 || (s.pos_y || 0) > 0)
const roomsWithSeats = computed(() => {
  const ids = [...new Set(seats.value.map((s) => s.room_id))].filter((id) => session.allowsRoom(id))
  return ids.map((id) => ({ id, name: roomName(id) })).sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
})
const room = ref<string>(typeof route.query.room === 'string' ? route.query.room : '')
const roomOptions = computed(() => [
  ...roomsWithSeats.value.map((r) => ({ value: r.id, label: r.name })),
  ...(roomsWithSeats.value.length > 1 ? [{ value: 'all', label: '全部' }] : []),
])
watch(roomsWithSeats, (list) => {
  if (!list.length) return
  if (!room.value || (room.value !== 'all' && !list.some((r) => r.id === room.value))) room.value = list[0].id
}, { immediate: true })
watch(room, (v) => {
  if (v && route.query.room !== v) router.replace({ query: { ...route.query, room: v } })
})

const scopeText = computed(() => {
  const p = session.profile
  const scopes = p?.room_scopes || []
  if (!p || p.has_wildcard || !scopes.length || scopes.includes('all') || scopes.includes('*')) return '全部机房'
  return scopes.map(roomName).join('、')
})

const visible = computed(() => seats.value.filter((s) => session.allowsRoom(s.room_id) && (room.value === 'all' || s.room_id === room.value)))
const counts = computed(() => {
  const c: Record<WallState, number> = { normal: 0, warn: 0, danger: 0, offline: 0, empty: 0, spare: 0 }
  visible.value.forEach((s) => c[s.wall_state]++)
  return c
})
const onlineCount = computed(() => visible.value.filter((s) => s.team_id && s.online).length)
const CHIPS: { key: WallState; label: string; dot: string }[] = [
  { key: 'normal', label: '正常', dot: 'background:var(--ok)' },
  { key: 'warn', label: '关注', dot: 'background:var(--warn)' },
  { key: 'danger', label: '高危', dot: 'background:var(--danger)' },
  { key: 'offline', label: '离线', dot: 'background:var(--idle)' },
  { key: 'empty', label: '未使用', dot: 'border:1.5px dashed var(--gray-400);width:9px;height:9px' },
  { key: 'spare', label: '备用', dot: 'border:1.5px dashed var(--brand-200);background:var(--brand-50);width:9px;height:9px' },
]
const chip = ref<WallState | ''>('')
const view = ref<'plan' | 'compact'>('plan')
const remainText = computed(() => (contest.remainingSeconds > 0 && !contest.isBeforeStart ? contest.countdownText : ''))

/* ---------------- 平面布局 ---------------- */
interface Block {
  roomId: string
  name: string
  template: string
  rows: { label: string; row: number }[]
  cells: { seat: Seat; row: number; col: number }[]
  seats: Seat[]
  useMap: boolean
  total: number
  online: number
}
const blocks = computed<Block[]>(() => {
  const byRoom = new Map<string, Seat[]>()
  visible.value.forEach((s) => {
    const list = byRoom.get(s.room_id) || []
    list.push(s)
    byRoom.set(s.room_id, list)
  })
  const out: Block[] = []
  for (const [roomId, list] of byRoom) {
    const uniq = new Set(list.map((s) => `${s.row_idx}-${s.col_idx}`))
    const hasPos = uniq.size === list.length && list.some((s) => s.row_idx || s.col_idx)
    let cells: Block['cells'] = []
    let colKeys: number[] = []
    let rowKeys: number[] = []
    if (hasPos) {
      rowKeys = [...new Set(list.map((s) => s.row_idx))].sort((a, b) => a - b)
      const cols = list.map((s) => s.col_idx)
      const minC = Math.min(...cols)
      const maxC = Math.max(...cols)
      colKeys = Array.from({ length: maxC - minC + 1 }, (_, i) => minC + i)
      cells = list.map((s) => ({ seat: s, row: rowKeys.indexOf(s.row_idx) + 1, col: s.col_idx - minC + 2 }))
    } else {
      const sorted = [...list].sort((a, b) => a.seat_code.localeCompare(b.seat_code, 'zh-CN', { numeric: true }))
      const per = 8
      colKeys = Array.from({ length: Math.min(per, sorted.length) }, (_, i) => i)
      rowKeys = Array.from({ length: Math.ceil(sorted.length / per) }, (_, i) => i)
      cells = sorted.map((s, i) => ({ seat: s, row: Math.floor(i / per) + 1, col: (i % per) + 2 }))
    }
    const usedCols = new Set(cells.map((c) => c.col))
    const template = ['28px', ...colKeys.map((_, i) => (usedCols.has(i + 2) ? 'minmax(0, 1fr)' : '20px'))].join(' ')
    cells.sort((a, b) => a.row - b.row || a.col - b.col)
    out.push({
      roomId,
      name: roomName(roomId),
      template,
      rows: rowKeys.map((_, i) => ({ label: `${i + 1} 排`, row: i + 1 })),
      cells,
      seats: list,
      useMap: view.value === 'plan' && hasCoords(list),
      total: list.filter((s) => s.wall_state !== 'empty' || s.team_id).length,
      online: list.filter((s) => s.team_id && s.online).length,
    })
  }
  return out.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
})
const order = computed(() => blocks.value.flatMap((b) => b.cells.map((c) => c.seat)))
const seatByKey = computed(() => new Map(seats.value.map((s) => [s.seat_id, s])))
const selectable = (s: Seat) => !!s.team_id && s.wall_state !== 'empty' && s.wall_state !== 'spare'
const seatCls = (s: Seat) => ({
  warn: s.wall_state === 'warn',
  danger: s.wall_state === 'danger',
  offline: s.wall_state === 'offline',
  'empty-seat': s.wall_state === 'empty',
  spare: s.wall_state === 'spare',
  selected: sel.value.has(s.seat_id),
  match: chip.value !== '' && s.wall_state === chip.value,
  flash: flashKey.value === s.seat_id,
})
const shortCode = (code: string) => {
  const m = code.match(/(\d+)$/)
  return m && code.length > 4 ? m[1] : code
}
const BADGE_CLS: Record<string, string> = { 危: 't-danger', 疑: 't-sus', 工: 't-ticket' }

/* ---------------- 选择 ---------------- */
const sel = ref<Set<string>>(new Set())
let lastKey = ''
const selectedSeats = computed(() => [...sel.value].map((k) => seatByKey.value.get(k)).filter((s): s is Seat => !!s))
function setSel(keys: Iterable<string>) {
  sel.value = new Set(keys)
}
function clearSel() {
  setSel([])
}
function onSeatClick(s: Seat, ev: MouseEvent) {
  if (!selectable(s)) return
  const next = new Set(sel.value)
  if (ev.shiftKey && lastKey) {
    const keys = order.value.map((x) => x.seat_id)
    const a = keys.indexOf(lastKey)
    const b = keys.indexOf(s.seat_id)
    if (a >= 0 && b >= 0) {
      for (let i = Math.min(a, b); i <= Math.max(a, b); i++) if (selectable(order.value[i])) next.add(keys[i])
    }
  } else if (ev.ctrlKey || ev.metaKey) {
    if (next.has(s.seat_id)) next.delete(s.seat_id)
    else next.add(s.seat_id)
  } else {
    next.clear()
    next.add(s.seat_id)
  }
  lastKey = s.seat_id
  setSel(next)
}
function onSeatDbl(s: Seat) {
  if (!selectable(s)) return
  setSel([s.seat_id])
  openVideo([s])
}
// 选中的机位刷新后已不可选（解绑、换座）时移除
watch(seats, () => {
  const keep = [...sel.value].filter((k) => {
    const s = seatByKey.value.get(k)
    return s && selectable(s)
  })
  if (keep.length !== sel.value.size) setSel(keep)
})

/* 框选 */
const mapEl = ref<HTMLElement | null>(null)
const mq = reactive({ on: false, x0: 0, y0: 0, l: 0, t: 0, w: 0, h: 0, add: false })
function onMapDown(ev: MouseEvent) {
  if (ev.button !== 0 || (ev.target as HTMLElement).closest('.seat') || !mapEl.value) return
  const r = mapEl.value.getBoundingClientRect()
  Object.assign(mq, { on: true, x0: ev.clientX - r.left, y0: ev.clientY - r.top, l: ev.clientX - r.left, t: ev.clientY - r.top, w: 0, h: 0, add: ev.ctrlKey || ev.shiftKey || ev.metaKey })
  hover.value = null
  ev.preventDefault()
}
function onWinMove(ev: MouseEvent) {
  if (!mq.on || !mapEl.value) return
  const r = mapEl.value.getBoundingClientRect()
  const x = ev.clientX - r.left
  const y = ev.clientY - r.top
  Object.assign(mq, { l: Math.min(x, mq.x0), t: Math.min(y, mq.y0), w: Math.abs(x - mq.x0), h: Math.abs(y - mq.y0) })
}
function onWinUp() {
  if (!mq.on || !mapEl.value) return
  mq.on = false
  const r = mapEl.value.getBoundingClientRect()
  const box = { left: r.left + mq.l, top: r.top + mq.t, right: r.left + mq.l + mq.w, bottom: r.top + mq.t + mq.h }
  const next = new Set(mq.add ? sel.value : [])
  if (mq.w > 6 || mq.h > 6) {
    mapEl.value.querySelectorAll<HTMLElement>('.seat[data-key]').forEach((el) => {
      const b = el.getBoundingClientRect()
      const hit = b.left < box.right && b.right > box.left && b.top < box.bottom && b.bottom > box.top
      const s = seatByKey.value.get(el.dataset.key || '')
      if (hit && s && selectable(s)) next.add(s.seat_id)
    })
  }
  setSel(next)
}
const anyModal = computed(() => showMsg.value || showLock.value || showSwap.value || showWizard.value || showReceipt.value)
function onKey(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && !anyModal.value) clearSel()
}

/* 悬停气泡 */
const hover = ref<{ seat: Seat; x: number; y: number } | null>(null)
function onSeatHover(s: Seat, ev: MouseEvent) {
  if (mq.on || s.wall_state === 'empty') {
    hover.value = null
    return
  }
  hover.value = { seat: s, x: Math.min(ev.clientX + 16, window.innerWidth - 280), y: Math.min(ev.clientY + 16, window.innerHeight - 230) }
}
const POP_STATUS: Record<WallState, { cls: string; text: string }> = {
  normal: { cls: 'ok', text: '在线' },
  warn: { cls: 'warn', text: '需关注' },
  danger: { cls: 'danger pulse', text: '高危待研判' },
  offline: { cls: '', text: '离线' },
  empty: { cls: '', text: '未使用' },
  spare: { cls: 'info', text: '备用机位' },
}

/* 闪烁定位 */
const flashKey = ref('')
async function flashSeat(roomId: string, code: string) {
  const s = seats.value.find((x) => x.seat_code === code && (!roomId || x.room_id === roomId)) || seats.value.find((x) => x.seat_code === code)
  if (!s) return null
  if (room.value !== 'all' && room.value !== s.room_id) room.value = s.room_id
  flashKey.value = ''
  await nextTick()
  flashKey.value = s.seat_id
  await nextTick()
  mapEl.value?.querySelector(`.seat[data-key="${CSS.escape(s.seat_id)}"]`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  setTimeout(() => {
    if (flashKey.value === s.seat_id) flashKey.value = ''
  }, 1900)
  return s
}

/* ---------------- 侧栏 事件 / 工单 ---------------- */
const side = ref<'ev' | 'tk'>('ev')
const activeItem = ref('')
const inScope = (roomId: string) => session.allowsRoom(roomId) && (room.value === 'all' || roomId === room.value)
const isHigh = (a: AlertItem) => a.severity === 'CRITICAL' || a.severity === 'HIGH'
interface EvRow { key: string; lv: 'danger' | 'warn' | 'idle'; title: string; meta: string; time: string; roomId: string; seatCode: string; teamName: string; alertId?: string }
const ALERT_TYPE: Record<string, string> = {
  REMOTE_LOGIN: '远程登录', DEVICE_ONLINE: '设备上线', ABNORMAL_OFFLINE: '设备离线',
  COOKIE_SESSION_LOGGED_OUT: '退出评测系统', COOKIE_SESSION_SWAPPED: '疑似换号',
  ACCOUNT_MISMATCH: '账号不符', BROWSER_POLICY_BLOCKED: '白名单拦截', NETWORK_POLICY_BLOCKED: '网络拦截',
  BLOCK_PROCESS: '未登记程序', WATCH_EVENT: '窗口与输入行为', USB_STORAGE: '外接设备',
  RNDIS_TETHER: '网络访问', MULTI_MONITOR: '外接显示器', BULK_PASTE: '大段粘贴', NETWORK: '网络访问', SUBMIT_SOURCE: '提交来源异常',
}
const evPinned = computed<EvRow[]>(() =>
  alerts.value
    .filter((a) => a.status === 'OPEN' && isHigh(a) && inScope(a.room_id))
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
    .map(alertRow),
)
const evRecent = computed<EvRow[]>(() => {
  const list: EvRow[] = alerts.value
    .filter((a) => (a.status === 'OPEN' || a.status === 'ACKNOWLEDGED') && !(a.status === 'OPEN' && isHigh(a)) && inScope(a.room_id))
    .map(alertRow)
  visible.value
    .filter((s) => s.wall_state === 'offline')
    .forEach((s) =>
      list.push({
        key: `off:${s.seat_id}`,
        lv: 'idle',
        title: '设备离线',
        meta: s.last_seen_at ? `最后心跳 ${ago(s.last_seen_at)}` : '从未上线',
        time: s.last_seen_at,
        roomId: s.room_id,
        seatCode: s.seat_code,
        teamName: s.team_name,
      }),
    )
  return list.sort((a, b) => (b.time || '').localeCompare(a.time || '')).slice(0, 40)
})
function alertRow(a: AlertItem): EvRow {
  const extra = [ALERT_TYPE[a.alert_type] || '', a.hit_count > 1 ? `命中 ${a.hit_count} 次` : '', a.status === 'ACKNOWLEDGED' ? '关注中' : '']
  return {
    key: `al:${a.id}`,
    lv: isHigh(a) ? 'danger' : 'warn',
    title: a.title,
    meta: extra.filter(Boolean).join(' · '),
    time: a.created_at,
    roomId: a.room_id,
    seatCode: a.seat_code,
    teamName: a.team_name,
    alertId: a.id,
  }
}
const tkList = computed(() =>
  tickets.value
    .filter((t) => t.status !== 'RESOLVED' && inScope(t.room_id))
    .sort((a, b) => (a.status === b.status ? a.created_at.localeCompare(b.created_at) : a.status === 'OPEN' ? -1 : 1)),
)
const evCount = computed(() => evPinned.value.length + evRecent.value.length)
const LV_COLOR = { danger: 'var(--danger)', warn: 'var(--warn)', idle: 'var(--idle)' }

function clickItem(key: string, roomId: string, code: string) {
  activeItem.value = key
  if (code) flashSeat(roomId, code)
}
function seatOf(roomId: string, code: string) {
  return seats.value.find((s) => s.seat_code === code && s.room_id === roomId) || seats.value.find((s) => s.seat_code === code)
}
function videoFor(roomId: string, code: string, teamName = '') {
  const s = seatOf(roomId, code)
  if (s) openVideo([s])
  else dock.openSeat({ seatId: code, roomId, teamName, severity: 'warn' })
}
const ticketBusy = ref('')
async function acceptTicket(t: Ticket) {
  ticketBusy.value = t.id
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid.value)}/helpdesk/${encodeURIComponent(t.id)}/accept`, {})
    toast.ok(`已接单，请前往 ${t.seat_code || t.room_name}`, async () => {
      try {
        await api.post(`/api/v1/contests/${encodeURIComponent(cid.value)}/helpdesk/${encodeURIComponent(t.id)}/release`, {})
        toast.info('已撤销接单')
      } catch (err: any) {
        toast.error(err?.message || '撤销失败')
      }
      loadTickets()
      overview.scheduleReload(300)
    })
    t.status = 'CLAIMED'
    t.assignee = session.displayName
    overview.scheduleReload(300)
    loadTickets()
  } catch (err: any) {
    toast.error(err?.message || '接单失败，请重试')
  } finally {
    ticketBusy.value = ''
  }
}

/* ---------------- 时间 ---------------- */
const nowMs = computed(() => contest.calibratedNowMs)
function clock(iso?: string) {
  const t = iso ? Date.parse(iso) : NaN
  if (Number.isNaN(t)) return ''
  const d = new Date(t)
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((v) => String(v).padStart(2, '0')).join(':')
}
function ago(iso?: string) {
  const t = iso ? Date.parse(iso) : NaN
  if (Number.isNaN(t)) return '—'
  const s = Math.max(0, Math.floor((nowMs.value - t) / 1000))
  if (s < 60) return `${s} 秒前`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  return `${Math.floor(s / 3600)} 小时前`
}
const waitMin = (iso: string) => Math.max(0, Math.floor((nowMs.value - Date.parse(iso)) / 60000))

/* ---------------- 视频 ---------------- */
const sev = (s: Seat): DockedSeatStream['severity'] =>
  s.wall_state === 'danger' || s.wall_state === 'warn' || s.wall_state === 'offline' ? s.wall_state : 'normal'
function openVideo(list?: Seat[]) {
  const chosen = list || selectedSeats.value
  if (!chosen.length) {
    toast.warn('先在机位墙上选择 1–4 台机器')
    return
  }
  const items: DockedSeatStream[] = chosen.map((s) => ({
    seatId: s.seat_code, roomId: s.room_id, teamId: s.team_id, teamName: s.team_name, orgName: s.org_name, severity: sev(s),
  }))
  if (items.length === 1) dock.openSeat(items[0])
  else dock.openBatch(items)
}

/* ---------------- 指令 ---------------- */
const lastCommandId = ref('')
const showReceipt = ref(false)
const receiptId = ref('')
function withDevice(list: Seat[]) {
  const ok = list.filter((s) => s.client_id)
  const skipped = list.length - ok.length
  return { ok, skipped }
}
async function dispatch(list: Seat[], action: string, params: Record<string, unknown>, label: string, undo?: () => void) {
  const { ok, skipped } = withDevice(list)
  if (!ok.length) {
    toast.warn('所选机位没有绑定考试机，无法下发')
    return false
  }
  try {
    const res = await api.post<{ command_id: string; online_sent: number; queued_count: number }>('/api/v1/devices/commands', {
      contest_id: cid.value,
      action,
      device_ids: ok.map((s) => s.client_id),
      queue_offline: true,
      params,
    })
    lastCommandId.value = res.command_id || ''
    const tail = [res.queued_count ? `${res.queued_count} 台离线，上线后补发` : '', skipped ? `${skipped} 个机位未绑定考试机已跳过` : '']
      .filter(Boolean)
      .join('；')
    toast.ok(`已向 ${ok.length} 台考试机${label}${tail ? `（${tail}）` : ''}`, undo)
    return true
  } catch (err: any) {
    toast.error(err?.message || '指令下发失败，请重试')
    return false
  }
}
function openReceipt(id: string) {
  receiptId.value = id
  showReceipt.value = true
}

/* 发消息 */
const QUICK = ['请保持安静', '请勿使用手机等电子设备', '监考员马上到你身边', '请关闭与比赛无关的程序']
const showMsg = ref(false)
const msgTargets = ref<Seat[]>([])
const msgTitle = ref('')
const msgLevel = ref<'info' | 'warn' | 'urgent'>('info')
const msgText = ref('')
const sending = ref(false)
function openMsg(list: Seat[], title: string) {
  if (!list.length) return toast.warn('先在机位墙上选择机位')
  msgTargets.value = list
  msgTitle.value = title
  msgLevel.value = 'info'
  msgText.value = ''
  showMsg.value = true
}
function msgRoom() {
  const list = visible.value.filter((s) => s.team_id && s.client_id)
  const where = room.value === 'all' ? '全部负责机房' : roomName(room.value)
  openMsg(list, `发送给 ${where} 的 ${list.length} 台考试机`)
}
async function sendMsg() {
  const content = msgText.value.trim()
  if (!content) return toast.warn('请填写消息内容')
  sending.value = true
  const ok = await dispatch(msgTargets.value, 'SEND_MESSAGE', { title: '监考通知', content, message: content, level: msgLevel.value }, '发送消息')
  sending.value = false
  if (ok) showMsg.value = false
}

/* 锁屏 */
const showLock = ref(false)
const lockTargets = ref<Seat[]>([])
const lockReason = ref('监考员正在核实情况，请稍候')
function openLock(list: Seat[]) {
  if (!list.length) return toast.warn('先在机位墙上选择机位')
  lockTargets.value = list
  lockReason.value = '监考员正在核实情况，请稍候'
  showLock.value = true
}
async function submitLock() {
  const list = [...lockTargets.value]
  sending.value = true
  const ok = await dispatch(list, 'LOCK_SCREEN', { reason: lockReason.value.trim() || '监考员正在核实情况，请稍候' }, '锁屏', () => {
    dispatch(list, 'UNLOCK_SCREEN', {}, '解除锁屏')
  })
  sending.value = false
  if (ok) showLock.value = false
}

/* 指令向导（更多指令） */
const showWizard = ref(false)
const wizardTargets = ref<CommandTargetDevice[]>([])
const wizardPreset = ref<string | undefined>()
function openWizard(list: Seat[], preset?: string) {
  const { ok, skipped } = withDevice(list)
  if (!ok.length) return toast.warn('所选机位没有绑定考试机，无法下发')
  if (skipped) toast.info(`${skipped} 个机位未绑定考试机，已跳过`)
  wizardTargets.value = ok.map((s) => ({
    id: s.client_id, seat_id: s.seat_code, name: s.team_name, device_type: 'exam', online: s.online, room_name: roomName(s.room_id), room_id: s.room_id,
  }))
  wizardPreset.value = preset
  showWizard.value = true
}

/* 换到备用机 */
const showSwap = ref(false)
const swapFrom = ref<Seat | null>(null)
const swapPick = ref('')
const swapping = ref(false)
const spareSeats = computed(() => {
  const from = swapFrom.value
  return seats.value
    .filter((s) => s.wall_state === 'spare' && !s.team_id && session.allowsRoom(s.room_id))
    .sort((a, b) => Number(b.room_id === from?.room_id) - Number(a.room_id === from?.room_id) || a.seat_code.localeCompare(b.seat_code, 'zh-CN', { numeric: true }))
})
function openSwap(s: Seat) {
  if (!s.team_id) return toast.warn(`该机位没有${terms.value.entry}，无需换机`)
  swapFrom.value = s
  swapPick.value = ''
  showSwap.value = true
}
async function submitSwap() {
  const from = swapFrom.value
  const to = spareSeats.value.find((s) => s.seat_id === swapPick.value)
  if (!from || !to) return
  swapping.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid.value)}/seats/hot-swap`, {
      team_id: from.team_id,
      new_seat_id: to.seat_id,
      // 带上备用座位的考试机：服务端据此改绑设备，并给旧机下发解绑锁屏、给新机下发接管
      new_device_id: to.client_id || undefined,
    })
    toast.ok(`${from.team_name} 已从 ${from.seat_code} 换到 ${to.seat_code}，气球与打印任务已改派到新机位`)
    showSwap.value = false
    clearSel()
    await loadSeats()
    flashSeat(to.room_id, to.seat_code)
  } catch (err: any) {
    toast.error(err?.message || '换机失败，请重试')
  } finally {
    swapping.value = false
  }
}

/* 更多菜单 */
const moreOptions = computed<DropdownOption[]>(() => {
  const one = selectedSeats.value.length === 1 ? selectedSeats.value[0] : null
  const icon = (c: any) => () => h(c, { size: 15 })
  const opts: DropdownOption[] = []
  if (canCommand.value) {
    opts.push(
      { key: 'unlock', label: '解除锁屏', icon: icon(Unlock) },
      { key: 'refresh', label: '刷新配置', icon: icon(RefreshCw) },
    )
  }
  if (one) {
    if (opts.length) opts.push({ type: 'divider', key: 'd1' })
    if (canSwap.value) opts.push({ key: 'swap', label: '换到备用机…', icon: icon(ArrowLeftRight) })
    opts.push({ key: 'dossier', label: `查看${terms.value.dossier}`, icon: icon(User) })
  }
  if (canWizard.value) {
    opts.push({ type: 'divider', key: 'd2' }, { key: 'wizard', label: '更多指令…', icon: icon(Terminal) })
  }
  return opts
})
function onMore(key: string) {
  const list = selectedSeats.value
  if (key === 'unlock') dispatch(list, 'UNLOCK_SCREEN', {}, '解除锁屏')
  else if (key === 'refresh') dispatch(list, 'REFRESH_CONFIG', {}, '刷新配置')
  else if (key === 'wizard') openWizard(list)
  else if (key === 'swap' && list[0]) openSwap(list[0])
  else if (key === 'dossier' && list[0]) router.push(`/console/teams/${encodeURIComponent(list[0].team_id)}`)
}

/* ---------------- 路由定位 ?seat= &swap=1 ---------------- */
let routeHandled = ''
async function applyRouteSeat() {
  const code = typeof route.query.seat === 'string' ? route.query.seat : ''
  if (!code || !seats.value.length) return
  const sig = `${route.query.room || ''}|${code}|${route.query.swap || ''}`
  if (routeHandled === sig) return
  routeHandled = sig
  const s = await flashSeat(typeof route.query.room === 'string' ? route.query.room : '', code)
  if (!s) {
    toast.warn(`没有找到机位 ${code}`)
    return
  }
  if (selectable(s)) setSel([s.seat_id])
  if (route.query.swap === '1') {
    if (canSwap.value) openSwap(s)
    else toast.warn('你没有换座权限')
  }
}
watch([seats, () => route.query.seat, () => route.query.swap], applyRouteSeat)

/* ---------------- 生命周期 ---------------- */
let timer: ReturnType<typeof setInterval> | null = null
const offs: (() => void)[] = []
watch(cid, () => {
  seats.value = []
  clearSel()
  loaded.value = false
  loadAll()
}, { immediate: true })
onMounted(() => {
  if (!contest.rooms.length) contest.refreshRooms()
  timer = setInterval(loadSeats, 5000)
  offs.push(
    realtime.on('alert', () => {
      loadAlerts()
      loadSeats()
    }),
    realtime.on('ticket', () => {
      loadTickets()
      loadSeats()
    }),
    realtime.on('device', () => loadSeats()),
  )
  window.addEventListener('mousemove', onWinMove)
  window.addEventListener('mouseup', onWinUp)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
  offs.forEach((off) => off())
  window.removeEventListener('mousemove', onWinMove)
  window.removeEventListener('mouseup', onWinUp)
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div>
    <PageHeader title="监考中心" crumb="赛中运行">
      <template #actions>
        <span class="text-[13px] text-ink-3">负责范围：{{ scopeText }}</span>
        <NButton v-if="lastCommandId" quaternary @click="openReceipt(lastCommandId)">
          <template #icon><History :size="15" /></template>最近指令回执
        </NButton>
        <NButton v-if="canCommand" :disabled="!visible.some((s) => s.team_id && s.client_id)" @click="msgRoom">
          <template #icon><MessageSquare :size="15" /></template>{{ room === 'all' ? '向全部机房发消息' : '向本机房发消息' }}
        </NButton>
        <NButton type="primary" @click="openVideo()">
          <template #icon><Video :size="15" /></template>查看画面
        </NButton>
      </template>
    </PageHeader>

    <!-- 工具条 -->
    <div class="card pc-toolbar">
      <Segmented v-if="roomOptions.length" v-model="room" :options="roomOptions" aria-label="机房" />
      <span v-if="roomOptions.length" class="vsep" />
      <div class="flex flex-wrap items-center gap-2">
        <template v-for="c in CHIPS" :key="c.key">
          <button
            v-if="c.key !== 'spare' || counts.spare"
            type="button"
            class="stat-chip"
            :class="{ active: chip === c.key }"
            :aria-pressed="chip === c.key"
            @click="chip = chip === c.key ? '' : c.key"
          >
            <i :style="c.dot" />{{ c.label }} <b>{{ counts[c.key] }}</b>
          </button>
        </template>
      </div>
      <div class="flex-1" />
      <div class="segmented" role="radiogroup" aria-label="视图">
        <button type="button" :class="{ active: view === 'plan' }" @click="view = 'plan'"><MapIcon :size="14" />平面图</button>
        <button type="button" :class="{ active: view === 'compact' }" @click="view = 'compact'"><LayoutGrid :size="14" />紧凑网格</button>
      </div>
    </div>

    <div class="pc-layout mt-4">
      <!-- 机位墙 -->
      <div class="card min-w-0">
        <div class="map-head">
          <div class="flex flex-wrap items-center gap-3">
            <h2>{{ room === 'all' ? '全部机房' : roomName(room) }}</h2>
            <span class="text-[13px] text-ink-3">
              {{ visible.filter((s) => s.team_id).length }} 个在用机位 · 在线 {{ onlineCount }}<template v-if="remainText"> · 比赛剩余 <span class="num">{{ remainText }}</span></template>
            </span>
          </div>
          <div class="legend">
            <span><i class="border-[color:var(--ok)]! bg-white" />正常</span>
            <span><i class="border-[color:var(--warn)]! bg-[var(--warn-bg)]!" />有工单 / 可疑</span>
            <span><i class="border-[color:var(--danger)]! bg-[var(--danger-bg)]!" />高危</span>
            <span><i class="border-[color:var(--gray-300)]! bg-[var(--gray-100)]!" />离线</span>
            <span><i class="border-dashed border-[color:var(--gray-300)]!" />未使用</span>
            <span><i class="border-dashed border-[color:var(--brand-200)]! bg-[var(--brand-50)]!" />备用</span>
          </div>
        </div>

        <div
          ref="mapEl"
          class="seat-map"
          :class="{ dim: chip !== '', compact: view === 'compact' }"
          @mousedown="onMapDown"
        >
          <div v-if="!loaded" class="py-16 text-center text-[13px] text-ink-3">正在加载机位…</div>
          <div v-else-if="!blocks.length" class="py-16 text-center text-[13px] text-ink-3">
            {{ seats.length ? '你负责的机房里还没有机位' : '还没有配置机位，请先在“机房与机位”中导入机位' }}
          </div>
          <section v-for="b in blocks" :key="b.roomId" class="room-block">
            <div v-if="room === 'all'" class="room-title">
              <b>{{ b.name }}</b><span class="text-ink-3"> · {{ b.total }} 个机位 · 在线 {{ b.online }}</span>
            </div>
            <RoomMap v-if="b.useMap" :seats="b.seats" :elements="roomEls(b.roomId)" :key-of="(s: Seat) => s.seat_id" :max-scale="1.1">
              <template #default="{ seat: ms }">
                <div
                  class="seat on-map"
                  :class="seatCls(ms)"
                  :data-key="ms.seat_id"
                  :aria-label="`${ms.seat_code} ${ms.team_name || ''}`"
                  @click="onSeatClick(ms, $event)"
                  @dblclick="onSeatDbl(ms)"
                  @mousemove="onSeatHover(ms, $event)"
                  @mouseleave="hover = null"
                >
                  <span class="code">{{ shortCode(ms.seat_code) }}</span>
                  <span class="team">{{ ms.wall_state === 'empty' ? '未使用' : ms.wall_state === 'spare' && !ms.team_id ? '备用' : ms.team_name }}</span>
                  <span v-if="ms.badges.length" class="ev">
                    <i v-for="bd in ms.badges" :key="bd" :class="BADGE_CLS[bd]">{{ bd }}</i>
                  </span>
                </div>
              </template>
            </RoomMap>
            <div v-if="!b.useMap" class="podium">讲台 · 监考席</div>
            <div v-if="!b.useMap" class="seat-grid-x" :style="{ gridTemplateColumns: b.template }">
              <div v-for="r in b.rows" :key="r.row" class="row-label" :style="{ gridRow: r.row, gridColumn: 1 }">{{ r.label }}</div>
              <div
                v-for="c in b.cells"
                :key="c.seat.seat_id"
                class="seat"
                :class="seatCls(c.seat)"
                :data-key="c.seat.seat_id"
                :style="{ gridRow: c.row, gridColumn: c.col }"
                :aria-label="`${c.seat.seat_code} ${c.seat.team_name || ''}`"
                @click="onSeatClick(c.seat, $event)"
                @dblclick="onSeatDbl(c.seat)"
                @mousemove="onSeatHover(c.seat, $event)"
                @mouseleave="hover = null"
              >
                <span class="code">{{ shortCode(c.seat.seat_code) }}</span>
                <span class="team">{{ c.seat.wall_state === 'empty' ? '未使用' : c.seat.wall_state === 'spare' && !c.seat.team_id ? '备用' : c.seat.team_name }}</span>
                <span v-if="c.seat.badges.length" class="ev">
                  <i v-for="bd in c.seat.badges" :key="bd" :class="BADGE_CLS[bd]">{{ bd }}</i>
                </span>
              </div>
            </div>
          </section>
          <div v-if="blocks.length" class="mt-3 flex flex-wrap gap-4 text-xs text-ink-3">
            <span><kbd>单击</kbd> 选中</span><span><kbd>Ctrl</kbd>/<kbd>Shift</kbd> + 单击 多选</span><span>空白处拖动 框选</span>
            <span><kbd>双击</kbd> 直接查看画面</span><span><kbd>Esc</kbd> 取消选择</span>
          </div>
          <div v-if="mq.on" class="marquee" :style="{ left: `${mq.l}px`, top: `${mq.t}px`, width: `${mq.w}px`, height: `${mq.h}px` }" />
        </div>
      </div>

      <!-- 侧栏 -->
      <aside class="card side">
        <div class="tabs" role="tablist">
          <button type="button" role="tab" class="tab" :class="{ active: side === 'ev' }" :aria-selected="side === 'ev'" @click="side = 'ev'">
            事件 <span class="count">{{ evCount }}</span>
          </button>
          <button type="button" role="tab" class="tab" :class="{ active: side === 'tk' }" :aria-selected="side === 'tk'" @click="side = 'tk'">
            工单 <span class="count">{{ tkList.length }}</span>
          </button>
        </div>

        <div v-if="side === 'ev'" class="ev-list">
          <template v-if="evPinned.length">
            <div class="pinned-label">待研判</div>
            <div
              v-for="e in evPinned"
              :key="e.key"
              class="ev-item"
              :class="{ active: activeItem === e.key }"
              @click="clickItem(e.key, e.roomId, e.seatCode)"
            >
              <span class="ev-bar" :style="{ background: LV_COLOR[e.lv] }" />
              <div class="min-w-0 flex-1">
                <div class="flex items-start justify-between gap-2"><span class="ttl">{{ e.title }}</span><span class="tl-time">{{ clock(e.time) }}</span></div>
                <div class="meta"><b class="num text-ink-2">{{ e.seatCode || '—' }}</b> · {{ e.teamName || `未知${terms.entry}` }}<template v-if="e.meta"> · {{ e.meta }}</template></div>
                <div class="acts">
                  <NButton size="tiny" :disabled="!e.seatCode" @click.stop="videoFor(e.roomId, e.seatCode, e.teamName)"><template #icon><Video :size="13" /></template>查看画面</NButton>
                  <NButton size="tiny" type="primary" @click.stop="router.push({ path: '/console/alerts', query: { id: e.alertId } })">研判</NButton>
                </div>
              </div>
            </div>
          </template>
          <div class="pinned-label">最近</div>
          <div
            v-for="e in evRecent"
            :key="e.key"
            class="ev-item"
            :class="{ active: activeItem === e.key }"
            @click="clickItem(e.key, e.roomId, e.seatCode)"
          >
            <span class="ev-bar" :style="{ background: LV_COLOR[e.lv] }" />
            <div class="min-w-0 flex-1">
              <div class="flex items-start justify-between gap-2"><span class="ttl">{{ e.title }}</span><span class="tl-time">{{ clock(e.time) }}</span></div>
              <div class="meta"><b class="num text-ink-2">{{ e.seatCode || '—' }}</b> · {{ e.teamName || `未知${terms.entry}` }}<template v-if="e.meta"> · {{ e.meta }}</template></div>
              <div class="acts">
                <NButton size="tiny" :disabled="!e.seatCode" @click.stop="videoFor(e.roomId, e.seatCode, e.teamName)"><template #icon><Video :size="13" /></template>查看画面</NButton>
                <NButton v-if="e.alertId" size="tiny" type="primary" @click.stop="router.push({ path: '/console/alerts', query: { id: e.alertId } })">研判</NButton>
                <NButton v-else size="tiny" @click.stop="router.push({ path: '/console/devices', query: { status: 'offline', q: e.seatCode } })">查看设备</NButton>
              </div>
            </div>
          </div>
          <div v-if="!evRecent.length" class="px-4 py-8 text-center text-[13px] text-ink-3">{{ evPinned.length ? '没有其他事件' : canViewAlerts ? '一切正常，暂无需要处理的事件' : '仅显示掉线机位；你没有查看告警的权限' }}</div>
        </div>

        <div v-else class="ev-list">
          <div
            v-for="t in tkList"
            :key="t.id"
            class="ev-item"
            :class="{ active: activeItem === `tk:${t.id}` }"
            @click="clickItem(`tk:${t.id}`, t.room_id, t.seat_code)"
          >
            <span class="ev-bar" :style="{ background: t.status === 'OPEN' ? 'var(--warn)' : 'var(--brand-500)' }" />
            <div class="min-w-0 flex-1">
              <div class="flex items-start justify-between gap-2">
                <span class="ttl">{{ t.message || TICKET_CATEGORY_LABELS[t.category] || '求助' }}</span>
                <span class="tl-time">{{ clock(t.created_at) }}</span>
              </div>
              <div class="meta">
                <b class="num text-ink-2">{{ t.seat_code || '—' }}</b> · {{ t.team_name || `未知${terms.entry}` }} · {{ TICKET_CATEGORY_LABELS[t.category] || '其他' }} ·
                <template v-if="t.status === 'OPEN'">等待 {{ waitMin(t.created_at) }} 分钟</template>
                <template v-else>{{ t.assignee }} 处理中</template>
              </div>
              <div class="acts">
                <NButton v-if="t.status === 'OPEN' && canHandle" size="tiny" type="primary" :loading="ticketBusy === t.id" @click.stop="acceptTicket(t)">接单</NButton>
                <NButton size="tiny" :disabled="!t.seat_code" @click.stop="videoFor(t.room_id, t.seat_code, t.team_name)"><template #icon><Video :size="13" /></template>查看画面</NButton>
                <NButton size="tiny" quaternary @click.stop="router.push({ path: '/console/tickets', query: { id: t.id } })">详情</NButton>
              </div>
            </div>
          </div>
          <div v-if="!tkList.length" class="px-4 py-8 text-center text-[13px] text-ink-3">{{ canViewTickets ? '暂无待处理的求助' : '你没有查看求助工单的权限' }}</div>
        </div>
      </aside>
    </div>

    <!-- 悬停气泡卡 -->
    <div v-if="hover" class="pop" :style="{ left: `${hover.x}px`, top: `${hover.y}px` }">
      <div class="hd">
        <b>{{ hover.seat.seat_code }}</b>
        <span class="status" :class="POP_STATUS[hover.seat.wall_state].cls">{{ POP_STATUS[hover.seat.wall_state].text }}</span>
      </div>
      <dl class="desc-list">
        <template v-if="hover.seat.team_id">
          <dt>{{ terms.entry }}</dt><dd>{{ hover.seat.team_name }}</dd>
          <dt>学校</dt><dd>{{ hover.seat.org_name || '—' }}</dd>
          <dt>检录</dt><dd>{{ STAGE_LABELS[hover.seat.checkin_stage] || (hover.seat.checkin_stage ? hover.seat.checkin_stage : '未检录') }}</dd>
          <dt>已过题</dt><dd class="num">{{ hover.seat.solved }}</dd>
        </template>
        <template v-else><dt>{{ terms.entry }}</dt><dd class="text-ink-3">未分配</dd></template>
        <dt>设备</dt>
        <dd>
          <template v-if="!hover.seat.client_id"><span class="text-ink-3">未绑定考试机</span></template>
          <template v-else-if="hover.seat.online">在线<span v-if="hover.seat.ip_addr" class="mono text-ink-3"> · {{ hover.seat.ip_addr }}</span></template>
          <template v-else>离线 · 最后心跳 {{ ago(hover.seat.last_seen_at) }}</template>
        </dd>
        <dt>最近事件</dt><dd>{{ hover.seat.recent_events?.[0] || '无异常' }}</dd>
      </dl>
      <div class="foot">{{ hover.seat.team_id ? '双击查看画面 · 右侧事件栏可研判' : hover.seat.wall_state === 'spare' ? '可在“更多 → 换到备用机”中使用' : `未分配${terms.entry}` }}</div>
    </div>

    <!-- 批量操作条 -->
    <Transition name="bulk">
      <div v-if="sel.size" class="bulk-bar" role="region" aria-label="批量操作">
        <span>已选 <b class="num">{{ sel.size }}</b> 台</span>
        <span class="sep" />
        <NButton type="primary" size="small" @click="openVideo()"><template #icon><Video :size="14" /></template>查看画面</NButton>
        <template v-if="canCommand">
          <NButton size="small" @click="openMsg(selectedSeats, `发送给已选的 ${selectedSeats.length} 台考试机`)"><template #icon><MessageSquare :size="14" /></template>发消息</NButton>
          <NButton size="small" @click="openLock(selectedSeats)"><template #icon><Lock :size="14" /></template>锁屏</NButton>
        </template>
        <NDropdown v-if="moreOptions.length" trigger="click" placement="top" :options="moreOptions" @select="onMore">
          <NButton size="small"><template #icon><MoreHorizontal :size="14" /></template>更多</NButton>
        </NDropdown>
        <button type="button" class="btn btn-text btn-sm" title="取消选择 (Esc)" aria-label="取消选择" @click="clearSel"><X :size="15" /></button>
      </div>
    </Transition>

    <!-- 发消息 -->
    <NModal v-model:show="showMsg" preset="card" title="发送消息" :style="{ width: '560px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="-mt-2 mb-4 text-[13px] text-ink-3">{{ msgTitle }}</div>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">常用消息</label>
          <div class="flex flex-wrap gap-2">
            <button v-for="q in QUICK" :key="q" type="button" class="filter-chip" :class="{ applied: msgText === q }" @click="msgText = q">{{ q }}</button>
          </div>
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">级别</label>
          <Segmented v-model="msgLevel" :options="[{ value: 'info', label: '普通' }, { value: 'warn', label: '重要' }, { value: 'urgent', label: '紧急' }]" />
          <span class="text-xs text-ink-3">
            {{ msgLevel === 'urgent' ? '选手屏幕弹出全屏通知，阅读 3 秒后才能关闭' : '显示在选手答题界面顶部，选手点击“知道了”关闭' }}
          </span>
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">内容 <span class="text-danger">*</span></label>
          <NInput v-model:value="msgText" type="textarea" :autosize="{ minRows: 3, maxRows: 6 }" maxlength="200" show-count placeholder="选手将在考试机屏幕上看到这条消息" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showMsg = false">取消</NButton>
          <NButton type="primary" :disabled="!msgText.trim()" :loading="sending" @click="sendMsg">发送</NButton>
        </div>
      </template>
    </NModal>

    <!-- 锁屏 -->
    <NModal v-model:show="showLock" preset="card" :style="{ width: '440px' }" :bordered="false" :segmented="{ footer: true }">
      <template #header>
        <div>
          <div class="text-base font-semibold">锁定 {{ lockTargets.length }} 台考试机的屏幕？</div>
          <div class="mt-1 text-[13px] font-normal text-ink-3">选手将无法操作，比赛计时不暂停。可随时在“更多 → 解除锁屏”中解除。</div>
        </div>
      </template>
      <div class="flex flex-col gap-1.5">
        <label class="text-[13px] font-medium">锁屏提示（选手可见）</label>
        <NInput v-model:value="lockReason" maxlength="60" @keydown.enter="submitLock" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showLock = false">取消</NButton>
          <NButton type="primary" :loading="sending" @click="submitLock">锁屏</NButton>
        </div>
      </template>
    </NModal>

    <!-- 换到备用机 -->
    <NModal v-model:show="showSwap" preset="card" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <template #header>
        <div>
          <div class="text-base font-semibold">为 {{ swapFrom?.team_name }} 换到备用机</div>
          <div class="mt-1 text-[13px] font-normal text-ink-3">
            当前机位 {{ swapFrom?.seat_code }}。换机后新机位接管{{ terms.entry }}登录状态，未送达的气球和打印任务会改派到新机位。
          </div>
        </div>
      </template>
      <div v-if="!spareSeats.length" class="py-6 text-center text-[13px] text-ink-3">你负责的机房里没有空闲的备用机位</div>
      <div v-else class="flex max-h-[360px]! flex-col gap-2 overflow-y-auto">
        <button
          v-for="s in spareSeats"
          :key="s.seat_id"
          type="button"
          class="option-card"
          :class="{ active: swapPick === s.seat_id }"
          @click="swapPick = s.seat_id"
        >
          <div class="flex w-full items-center gap-3">
            <b class="num">{{ s.seat_code }}</b>
            <span class="flex-1 text-[13px] text-ink-3">{{ roomName(s.room_id) }}<template v-if="s.room_id === swapFrom?.room_id"> · 同机房</template></span>
            <span v-if="!s.client_id" class="tag tag-warn">未绑定考试机</span>
            <span v-else class="status" :class="{ ok: s.online }">{{ s.online ? '在线' : '离线' }}</span>
          </div>
        </button>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showSwap = false">取消</NButton>
          <NButton type="primary" :disabled="!swapPick" :loading="swapping" @click="submitSwap">确认换机</NButton>
        </div>
      </template>
    </NModal>

    <CommandWizard
      v-model:show="showWizard"
      :targets="wizardTargets"
      :contest-id="cid"
      :preset-action="wizardPreset"
      @dispatched="(id: string) => { lastCommandId = id; openReceipt(id) }"
    />
    <CommandReceipt v-model:show="showReceipt" :command-id="receiptId" />
  </div>
</template>

<style scoped>
.pc-layout { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 16px; align-items: start; }
@media (max-width: 1200px) { .pc-layout { grid-template-columns: minmax(0, 1fr); } }
.pc-toolbar { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding: 12px 16px; }
.vsep { width: 1px; height: 20px; background: var(--border); }
.segmented button { display: inline-flex; align-items: center; gap: 4px; }
.stat-chip {
  display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 12px; border-radius: 15px;
  border: 1px solid var(--border); background: var(--bg-surface); font-size: 13px; color: var(--text-2); cursor: pointer;
}
.stat-chip b { font-family: var(--font-num); font-weight: 600; color: var(--text-1); }
.stat-chip i { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }
.stat-chip:hover { border-color: var(--gray-400); }
.stat-chip.active { border-color: var(--brand-500); background: var(--brand-50); color: var(--brand-700); }

.map-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; padding: 14px 20px; border-bottom: 1px solid var(--border); }
.map-head h2 { margin: 0; font-size: 15px; font-weight: 600; }
.seat-map {
  position: relative; margin: 16px 20px 20px; min-height: 420px; padding: 20px; user-select: none;
  background: var(--bg-subtle); border: 1px solid var(--border); border-radius: var(--radius-lg);
}
.room-block + .room-block { margin-top: 24px; padding-top: 20px; border-top: 1px dashed var(--gray-300); }
.room-title { font-size: 13px; margin-bottom: 10px; }
.podium {
  margin: 0 auto 16px; width: 280px; max-width: 100%; height: 30px; border-radius: 6px; background: var(--gray-200);
  color: var(--text-3); font-size: 12px; display: grid; place-items: center;
}
.seat-grid-x { display: grid; gap: 10px 8px; align-items: center; }
.row-label { font-size: 12px; color: var(--text-4); text-align: center; font-family: var(--font-num); }

.seat {
  position: relative; height: 58px; min-width: 0; border-radius: 8px; background: var(--bg-surface); border: 1.5px solid var(--ok-border);
  padding: 6px 8px; cursor: pointer; display: flex; flex-direction: column; justify-content: space-between;
  transition: transform 0.12s var(--ease), box-shadow 0.12s, opacity 0.15s; overflow: hidden;
}
.seat::before { content: ""; position: absolute; left: 0; top: 0; bottom: 0; width: 4px; background: var(--ok); }
.seat:hover { transform: translateY(-1px); box-shadow: var(--shadow-md); }
.seat.on-map { width: 100%; height: 100%; box-sizing: border-box; }
.seat .code { font-family: var(--font-num); font-weight: 600; font-size: 13px; padding-left: 4px; }
.seat .team { font-size: 11px; color: var(--text-3); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding-left: 4px; }
.seat .ev { position: absolute; top: 5px; right: 6px; display: flex; gap: 3px; }
.seat .ev i { width: 16px; height: 16px; border-radius: 4px; display: grid; place-items: center; font-style: normal; font-size: 10px; font-weight: 700; color: #fff; }
.seat .ev i.t-ticket { background: var(--warn); }
.seat .ev i.t-sus { background: #dc6803; }
.seat .ev i.t-danger { background: var(--danger); }
.seat.warn { border-color: var(--warn); background: var(--warn-bg); }
.seat.warn::before { background: var(--warn); }
.seat.danger { border-color: var(--danger); background: var(--danger-bg); animation: seat-blink 1s steps(2, start) infinite; }
.seat.danger::before { background: var(--danger); }
@keyframes seat-blink {
  0% { box-shadow: 0 0 0 0 rgba(240, 68, 56, 0); }
  50% { box-shadow: 0 0 0 4px rgba(240, 68, 56, 0.35); background: #fee4e2; }
  100% { box-shadow: 0 0 0 0 rgba(240, 68, 56, 0); }
}
.seat.offline { border-color: var(--gray-300); background: var(--gray-100); }
.seat.offline::before { background: var(--idle); }
.seat.offline .code { color: var(--text-3); }
.seat.empty-seat { border: 1.5px dashed var(--gray-300); background: transparent; cursor: default; }
.seat.empty-seat::before, .seat.spare::before { display: none; }
.seat.spare { border: 1.5px dashed var(--brand-200); background: var(--brand-50); cursor: default; }
.seat.empty-seat:hover, .seat.spare:hover { transform: none; box-shadow: none; }
.seat.selected { outline: 2px solid var(--brand-500); outline-offset: 2px; }
.seat.selected::after {
  content: ""; position: absolute; right: 5px; bottom: 5px; width: 14px; height: 14px; border-radius: 50%;
  background: var(--brand-500) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='white' stroke-width='3.5'%3E%3Cpath d='M20 6 9 17l-5-5'/%3E%3C/svg%3E") center/9px no-repeat;
}
.seat-map.dim .seat:not(.match) { opacity: 0.25; }
.seat.flash { animation: flash-sel 0.6s 3; }
@keyframes flash-sel { 50% { outline: 3px solid var(--brand-500); outline-offset: 3px; } }
.compact .seat { height: 40px; }
.compact .seat .team { display: none; }
.compact .seat-grid-x { row-gap: 6px; }
.marquee { position: absolute; border: 1px solid var(--brand-500); background: rgba(51, 112, 255, 0.08); pointer-events: none; z-index: 5; }

.pop {
  position: fixed; z-index: 60; width: 260px; background: var(--bg-surface); border: 1px solid var(--border); border-radius: var(--radius-lg);
  box-shadow: var(--shadow-xl); padding: 14px; pointer-events: none; font-size: 13px;
}
.pop .hd { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
.pop .hd b { font-family: var(--font-num); font-size: 15px; }
.pop .desc-list { grid-template-columns: 64px 1fr; gap: 6px 8px; font-size: 13px; }
.pop .foot { margin-top: 10px; padding-top: 8px; border-top: 1px solid var(--gray-100); color: var(--text-4); font-size: 12px; }

.side { position: sticky; top: 0; }
.tabs { display: flex; gap: 24px; padding: 0 16px; border-bottom: 1px solid var(--border); }
.tab {
  border: 0; background: transparent; padding: 12px 0; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent;
  margin-bottom: -1px; display: flex; gap: 6px; align-items: center; font-size: 14px;
}
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-size: 12px; font-family: var(--font-num); color: var(--text-3); background: var(--gray-100); padding: 0 6px; border-radius: 8px; }
.ev-list { max-height: calc(100vh - 250px); overflow-y: auto; }
.ev-item { display: flex; gap: 10px; padding: 12px 16px; border-bottom: 1px solid var(--gray-100); cursor: pointer; }
.ev-item:hover { background: var(--gray-25); }
.ev-item.active { background: var(--brand-50); }
.ev-bar { width: 3px; border-radius: 2px; flex: none; }
.ev-item .ttl { font-size: 14px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ev-item .meta { font-size: 12px; color: var(--text-3); margin-top: 2px; }
.ev-item .acts { display: none; gap: 6px; margin-top: 8px; flex-wrap: wrap; }
.ev-item.active .acts { display: flex; }
.pinned-label { font-size: 12px; color: var(--text-4); padding: 10px 16px 4px; }

.bulk-bar {
  position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); z-index: 30;
  display: flex; align-items: center; gap: 10px; padding: 8px 10px 8px 16px;
  background: var(--gray-900); color: #fff; border-radius: var(--radius-lg); box-shadow: var(--shadow-xl); font-size: 14px;
}
.bulk-bar .sep { width: 1px; height: 18px; background: rgba(255, 255, 255, 0.2); }
.bulk-bar .btn-text { color: #d0d5dd; }
.bulk-bar .btn-text:hover { background: rgba(255, 255, 255, 0.1); color: #fff; }
.bulk-enter-active, .bulk-leave-active { transition: opacity 0.16s, transform 0.16s; }
.bulk-enter-from, .bulk-leave-to { opacity: 0; transform: translate(-50%, 8px); }
</style>
