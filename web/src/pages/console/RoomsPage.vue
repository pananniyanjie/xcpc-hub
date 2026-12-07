<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { NDropdown, NInputNumber, NModal } from 'naive-ui'
import {
  ArrowLeft, ArrowRight, ChevronDown, Download, ExternalLink, Info, Layers, List, Maximize, Minus, MousePointer2, Move, Plus, Trash2, Upload, X,
} from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 原型 console-rooms.html：机房列表 + 自由画布（拖动、框选、对齐、等距、编号、场景元素、撤销重做）+ 属性面板 + 底部保存栏。
 * 数据来自 GET/PUT /api/v1/rooms/{rid}/vector；所有修改先暂存，保存时一次提交。
 */
type SeatStatus = 'normal' | 'spare' | 'broken' | 'disabled'
interface Seat { id: string; code: string; x: number; y: number; status: SeatStatus; ip: string }
interface El { id: string; type: 'podium' | 'door' | 'aisle' | 'pillar' | 'text' | 'image'; x: number; y: number; w: number; h: number; label: string; src?: string; size?: number; color?: string }
interface Layout { name: string; floor: number; enabled: boolean; seats: Seat[]; els: El[] }
interface RoomRow { id: string; name: string; floor_z: number; enabled?: boolean; seat_count?: number; online_count?: number; assigned_count?: number; spare_count?: number; disabled_count?: number; broken_count?: number }
interface SeatInfo { seat_id: string; team_id: string; team_name: string; organization: string; device_status: string }

const SW = 96
const SH = 60
const GRID = 8
const STATUS_LABEL: Record<SeatStatus, string> = { normal: '正常', spare: '备用', broken: '故障', disabled: '停用' }
const EL_DEFAULT: Record<El['type'], { w: number; h: number; label: string }> = {
  podium: { w: 280, h: 40, label: '讲台 · 监考席' },
  door: { w: 28, h: 70, label: '门' },
  aisle: { w: 40, h: 320, label: '过道' },
  pillar: { w: 40, h: 40, label: '柱子' },
  text: { w: 200, h: 40, label: '文字' },
  image: { w: 200, h: 140, label: '图片' },
}
const EL_TYPES = ['podium', 'door', 'aisle', 'pillar', 'text', 'image']

const contest = useContestStore()
const session = useSessionStore()
const { terms } = useTerms()
const toast = useToast()
const canEdit = computed(() => session.hasPerm('room.edit'))
const scopeQ = () => (contest.currentContestId ? `?contest_id=${encodeURIComponent(contest.currentContestId)}` : '')

/* ---------- 机房列表 ---------- */
const rooms = ref<RoomRow[]>([])
const activeId = ref('')
async function loadRooms() {
  try {
    const list = await api.get<RoomRow[]>(`/api/v1/rooms${scopeQ()}`)
    rooms.value = (Array.isArray(list) ? list : []).filter((r) => session.allowsRoom(r.id))
    if (!rooms.value.some((r) => r.id === activeId.value)) activeId.value = rooms.value[0]?.id || ''
  } catch (e: any) {
    toast.error(e?.message || '读取机房失败')
  }
}

/* ---------- 布局与历史 ---------- */
const cur = ref<Layout | null>(null)
const base = ref<Layout | null>(null)
const meta = reactive({ width: 1200, height: 800, rows: 8, cols: 8 })
const seatInfo = ref<Record<string, SeatInfo>>({})
const loading = ref(false)
const history = ref<string[]>([])
const future = ref<string[]>([])
const clone = (l: Layout): Layout => JSON.parse(JSON.stringify(l))
function commit() {
  if (!cur.value) return
  history.value.push(JSON.stringify(cur.value))
  if (history.value.length > 100) history.value.shift()
  future.value = []
}
/** 在修改前调用：记录当前状态到撤销栈 */
function snapshot() {
  commit()
}
function undo() {
  const prev = history.value.pop()
  if (!prev || !cur.value) return
  future.value.push(JSON.stringify(cur.value))
  cur.value = JSON.parse(prev)
  pruneSelection()
}
function redo() {
  const next = future.value.pop()
  if (!next || !cur.value) return
  history.value.push(JSON.stringify(cur.value))
  cur.value = JSON.parse(next)
  pruneSelection()
}

async function loadRoom() {
  sel.value = new Set()
  cur.value = null
  base.value = null
  history.value = []
  future.value = []
  if (!activeId.value) return
  loading.value = true
  const rid = activeId.value
  try {
    const [v, seats] = await Promise.all([
      api.get<any>(`/api/v1/rooms/${encodeURIComponent(rid)}/vector${scopeQ()}`),
      contest.currentContestId ? api.get<SeatInfo[]>(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/seats?room_id=${encodeURIComponent(rid)}`).catch(() => []) : Promise.resolve([]),
    ])
    if (rid !== activeId.value) return
    const room = rooms.value.find((r) => r.id === rid)
    const els: El[] = (Array.isArray(v.vector_elements) ? v.vector_elements : []).map((e: any, i: number) => ({
      id: e.id || `el_${i}_${Math.random().toString(36).slice(2, 7)}`,
      type: (EL_TYPES.includes(e.type) ? e.type : 'podium') as El['type'],
      x: Number(e.x) || 0, y: Number(e.y) || 0, w: Number(e.w) || 40, h: Number(e.h) || 40, label: e.label || '',
      ...(e.type === 'image' ? { src: String(e.src || '') } : {}),
      ...(e.type === 'text' ? { size: Number(e.size) || 18, color: String(e.color || '') } : {}),
    }))
    const layout: Layout = {
      name: room?.name || rid,
      floor: room?.floor_z || 1,
      enabled: v.enabled !== false && room?.enabled !== false,
      seats: (v.seats || []).map((s: any) => ({ id: s.id, code: s.seat_code, x: Number(s.pos_x) || 0, y: Number(s.pos_y) || 0, status: s.status || 'normal', ip: s.bound_ip || '' })),
      els,
    }
    Object.assign(meta, { width: v.width_px || 1200, height: v.height_px || 800, rows: v.rows_hint || 8, cols: v.cols_hint || 8 })
    const info: Record<string, SeatInfo> = {}
    for (const s of seats || []) info[s.seat_id] = s
    seatInfo.value = info
    cur.value = layout
    base.value = clone(layout)
    await nextTick()
    fit()
  } catch (e: any) {
    toast.error(e?.message || '平面图加载失败')
  } finally {
    loading.value = false
  }
}

/* ---------- 改动 ---------- */
const changes = computed(() => {
  const c = cur.value
  const b = base.value
  if (!c || !b) return { count: 0, text: '' }
  const bm = new Map(b.seats.map((s) => [s.id, s]))
  const cm = new Map(c.seats.map((s) => [s.id, s]))
  let moved = 0, recoded = 0, status = 0, ip = 0
  for (const s of c.seats) {
    const o = bm.get(s.id)
    if (!o) continue
    if (o.x !== s.x || o.y !== s.y) moved++
    if (o.code !== s.code) recoded++
    if (o.status !== s.status) status++
    if (o.ip !== s.ip) ip++
  }
  const added = c.seats.filter((s) => !bm.has(s.id)).length
  const removed = b.seats.filter((s) => !cm.has(s.id)).length
  const elChanged = JSON.stringify(c.els) !== JSON.stringify(b.els) ? 1 : 0
  const roomChanged = c.name !== b.name || c.floor !== b.floor || c.enabled !== b.enabled ? 1 : 0
  const parts = [
    moved && `移动 ${moved} 个机位`, recoded && `修改 ${recoded} 个机位号`, status && `${status} 个机位状态`, ip && `${ip} 个绑定 IP`,
    added && `新增 ${added} 个机位`, removed && `删除 ${removed} 个机位`, elChanged && '场景元素', roomChanged && '机房信息',
  ].filter(Boolean)
  return { count: moved + recoded + status + ip + added + removed + elChanged + roomChanged, text: parts.join('，'), removed: b.seats.filter((s) => !cm.has(s.id)).map((s) => s.id) }
})
const dirty = computed(() => changes.value.count > 0)
function discard() {
  if (!base.value) return
  cur.value = clone(base.value)
  history.value = []
  future.value = []
  sel.value = new Set()
  toast.info('已放弃修改')
}

/** 按坐标推算行列（同一行 y 相差不超过半个机位高度） */
function gridOf(seats: Seat[], by: 'row' | 'col') {
  const key = (s: Seat) => (by === 'row' ? s.y : s.x)
  const tol = by === 'row' ? SH / 2 : SW / 2
  const sorted = [...seats].sort((a, b) => key(a) - key(b))
  const lines: Seat[][] = []
  for (const s of sorted) {
    const last = lines[lines.length - 1]
    if (last && Math.abs(key(s) - key(last[0])) <= tol) last.push(s)
    else lines.push([s])
  }
  lines.forEach((l) => l.sort((a, b) => (by === 'row' ? a.x - b.x : a.y - b.y)))
  return lines
}
const saving = ref(false)
async function save() {
  const c = cur.value
  if (!c || saving.value) return
  const codes = c.seats.map((s) => s.code.trim())
  if (codes.some((x) => !x) || new Set(codes).size !== codes.length) {
    toast.warn('机位号不能为空或重复')
    return
  }
  const bad = c.seats.find((s) => s.ip && !/^(\d{1,3}\.){3}\d{1,3}$/.test(s.ip.trim()))
  if (bad) {
    toast.warn(`机位 ${bad.code} 的 IP 格式不正确`)
    return
  }
  const removed = changes.value.removed || []
  if (removed.length && !window.confirm(`保存后将删除 ${removed.length} 个机位，无法撤销。确定保存？`)) return
  const rowOf = new Map<string, [number, number]>()
  gridOf(c.seats, 'row').forEach((line, r) => line.forEach((s, ci) => rowOf.set(s.id, [r, ci])))
  const baseIP = new Map((base.value?.seats || []).map((s) => [s.id, s.ip]))
  const maxX = Math.max(meta.width, ...c.seats.map((s) => s.x + SW + 40), ...c.els.map((e) => e.x + e.w + 40))
  const maxY = Math.max(meta.height, ...c.seats.map((s) => s.y + SH + 40), ...c.els.map((e) => e.y + e.h + 40))
  saving.value = true
  try {
    await api.put(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/vector${scopeQ()}`, {
      name: c.name.trim() !== base.value?.name ? c.name.trim() : undefined,
      floor_z: c.floor !== base.value?.floor ? c.floor : undefined,
      enabled: c.enabled !== base.value?.enabled ? c.enabled : undefined,
      width_px: Math.ceil(maxX),
      height_px: Math.ceil(maxY),
      rows_hint: gridOf(c.seats, 'row').length || meta.rows,
      cols_hint: Math.max(1, ...gridOf(c.seats, 'row').map((l) => l.length)),
      vector_elements: c.els.map(({ id, type, x, y, w, h, label, src, size, color }) => ({ id, type, x, y, w, h, label, ...(type === 'image' ? { src } : {}), ...(type === 'text' ? { size, color } : {}) })),
      seats: c.seats.map((s) => ({
        id: s.id, seat_code: s.code.trim(), row_idx: rowOf.get(s.id)?.[0] ?? 0, col_idx: rowOf.get(s.id)?.[1] ?? 0,
        pos_x: Math.round(s.x), pos_y: Math.round(s.y), status: s.status,
        bound_ip: baseIP.get(s.id) === s.ip.trim() ? undefined : s.ip.trim(),
      })),
      delete_seat_ids: removed,
    })
    toast.ok(`已保存 ${c.name} 平面图`)
    await loadRooms()
    await contest.refreshRooms()
    await loadRoom()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

/* ---------- 选择 ---------- */
const sel = ref<Set<string>>(new Set())
const selSeats = computed(() => (cur.value?.seats || []).filter((s) => sel.value.has(`s:${s.id}`)))
const selEls = computed(() => (cur.value?.els || []).filter((e) => sel.value.has(`e:${e.id}`)))
function pruneSelection() {
  const keys = new Set([...(cur.value?.seats || []).map((s) => `s:${s.id}`), ...(cur.value?.els || []).map((e) => `e:${e.id}`)])
  sel.value = new Set([...sel.value].filter((k) => keys.has(k)))
}
function clickItem(key: string, ev: MouseEvent) {
  const next = new Set(ev.shiftKey || ev.metaKey || ev.ctrlKey ? sel.value : [])
  if ((ev.shiftKey || ev.metaKey || ev.ctrlKey) && next.has(key)) next.delete(key)
  else next.add(key)
  sel.value = next
}

/* ---------- 画布：缩放、平移、拖动、框选 ---------- */
const tool = ref<'select' | 'pan'>('select')
const spaceDown = ref(false)
const zoom = ref(1)
const pan = reactive({ x: 0, y: 0 })
const canvasEl = ref<HTMLElement | null>(null)
const stageSize = computed(() => {
  const c = cur.value
  if (!c) return { w: meta.width, h: meta.height }
  return {
    w: Math.max(meta.width, ...c.seats.map((s) => s.x + SW + 60), ...c.els.map((e) => e.x + e.w + 60)),
    h: Math.max(meta.height, ...c.seats.map((s) => s.y + SH + 60), ...c.els.map((e) => e.y + e.h + 60)),
  }
})
function setZoom(z: number) {
  zoom.value = Math.min(2, Math.max(0.25, Math.round(z * 100) / 100))
}
function fit() {
  const el = canvasEl.value
  if (!el) return
  const z = Math.min((el.clientWidth - 48) / stageSize.value.w, (el.clientHeight - 48) / stageSize.value.h, 1.2)
  setZoom(z)
  pan.x = Math.max(24, (el.clientWidth - stageSize.value.w * zoom.value) / 2)
  pan.y = 24
}
function onWheel(ev: WheelEvent) {
  if (!ev.ctrlKey && !ev.metaKey) {
    pan.x -= ev.deltaX
    pan.y -= ev.deltaY
    return
  }
  ev.preventDefault()
  setZoom(zoom.value * (ev.deltaY < 0 ? 1.1 : 0.9))
}
const toStage = (ev: PointerEvent) => {
  const r = canvasEl.value!.getBoundingClientRect()
  return { x: (ev.clientX - r.left - pan.x) / zoom.value, y: (ev.clientY - r.top - pan.y) / zoom.value }
}
type Drag =
  | { kind: 'pan'; sx: number; sy: number; px: number; py: number }
  | { kind: 'move'; sx: number; sy: number; orig: Map<string, { x: number; y: number }>; moved: boolean }
  | { kind: 'box'; x0: number; y0: number; x1: number; y1: number; additive: boolean }
const drag = ref<Drag | null>(null)
const snap = (v: number) => Math.round(v / GRID) * GRID
function onCanvasDown(ev: PointerEvent) {
  if (ev.button !== 0 && ev.button !== 1) return
  ;(ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId)
  if (tool.value === 'pan' || spaceDown.value || ev.button === 1) {
    drag.value = { kind: 'pan', sx: ev.clientX, sy: ev.clientY, px: pan.x, py: pan.y }
    return
  }
  const p = toStage(ev)
  if (!ev.shiftKey) sel.value = new Set()
  drag.value = { kind: 'box', x0: p.x, y0: p.y, x1: p.x, y1: p.y, additive: ev.shiftKey }
}
function onItemDown(key: string, ev: PointerEvent) {
  if (tool.value === 'pan' || spaceDown.value || ev.button !== 0) return
  ev.stopPropagation()
  if (!sel.value.has(key)) clickItem(key, ev)
  else if (ev.shiftKey) {
    clickItem(key, ev)
    return
  }
  if (!canEdit.value || !cur.value) return
  canvasEl.value?.setPointerCapture(ev.pointerId)
  const orig = new Map<string, { x: number; y: number }>()
  for (const s of selSeats.value) orig.set(`s:${s.id}`, { x: s.x, y: s.y })
  for (const e of selEls.value) orig.set(`e:${e.id}`, { x: e.x, y: e.y })
  drag.value = { kind: 'move', sx: ev.clientX, sy: ev.clientY, orig, moved: false }
}
function onPointerMove(ev: PointerEvent) {
  const d = drag.value
  if (!d) return
  if (d.kind === 'pan') {
    pan.x = d.px + ev.clientX - d.sx
    pan.y = d.py + ev.clientY - d.sy
  } else if (d.kind === 'box') {
    const p = toStage(ev)
    d.x1 = p.x
    d.y1 = p.y
  } else if (cur.value) {
    const dx = (ev.clientX - d.sx) / zoom.value
    const dy = (ev.clientY - d.sy) / zoom.value
    if (!d.moved && Math.abs(dx) + Math.abs(dy) < 3) return
    if (!d.moved) {
      snapshot()
      d.moved = true
    }
    for (const s of cur.value.seats) {
      const o = d.orig.get(`s:${s.id}`)
      if (o) { s.x = Math.max(0, snap(o.x + dx)); s.y = Math.max(0, snap(o.y + dy)) }
    }
    for (const e of cur.value.els) {
      const o = d.orig.get(`e:${e.id}`)
      if (o) { e.x = Math.max(0, snap(o.x + dx)); e.y = Math.max(0, snap(o.y + dy)) }
    }
  }
}
function onPointerUp() {
  const d = drag.value
  drag.value = null
  if (d?.kind === 'box' && cur.value) {
    const [x0, x1] = [Math.min(d.x0, d.x1), Math.max(d.x0, d.x1)]
    const [y0, y1] = [Math.min(d.y0, d.y1), Math.max(d.y0, d.y1)]
    if (x1 - x0 < 4 && y1 - y0 < 4) return
    const next = new Set(d.additive ? sel.value : [])
    for (const s of cur.value.seats) if (s.x < x1 && s.x + SW > x0 && s.y < y1 && s.y + SH > y0) next.add(`s:${s.id}`)
    sel.value = next
  }
}
const boxStyle = computed(() => {
  const d = drag.value
  if (d?.kind !== 'box') return null
  return { left: `${Math.min(d.x0, d.x1)}px`, top: `${Math.min(d.y0, d.y1)}px`, width: `${Math.abs(d.x1 - d.x0)}px`, height: `${Math.abs(d.y1 - d.y0)}px` }
})

/* ---------- 编辑操作 ---------- */
const prefix = computed(() => {
  const codes = (cur.value?.seats || []).map((s) => s.code)
  const m = codes.map((c) => /^(.*?)(\d+)$/.exec(c)?.[1] ?? '').filter(Boolean)
  return m.length ? m.sort((a, b) => m.filter((x) => x === b).length - m.filter((x) => x === a).length)[0] : ''
})
function nextCode() {
  const used = new Set((cur.value?.seats || []).map((s) => s.code))
  const nums = (cur.value?.seats || []).map((s) => Number(/(\d+)$/.exec(s.code)?.[1] || 0))
  const pad = Math.max(3, ...(cur.value?.seats || []).map((s) => /(\d+)$/.exec(s.code)?.[1].length || 0))
  let n = Math.max(0, ...nums) + 1
  while (used.has(`${prefix.value}${String(n).padStart(pad, '0')}`)) n++
  return `${prefix.value}${String(n).padStart(pad, '0')}`
}
function addSeat() {
  if (!cur.value) return
  snapshot()
  const last = [...cur.value.seats].sort((a, b) => b.y - a.y || b.x - a.x)[0]
  const x = last ? last.x + 112 : 40
  const y = last ? last.y : 80
  const el = canvasEl.value
  const vx = el ? (el.clientWidth / 2 - pan.x) / zoom.value : x
  const fitsRight = last && x + SW < stageSize.value.w
  const s: Seat = { id: `seat_${activeId.value}_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`, code: nextCode(), x: snap(fitsRight ? x : vx), y: snap(fitsRight ? y : last ? last.y + 104 : 80), status: 'normal', ip: '' }
  cur.value.seats.push(s)
  sel.value = new Set([`s:${s.id}`])
}
const imgInput = ref<HTMLInputElement | null>(null)
async function onPickImage(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!f || !cur.value) return
  const fd = new FormData()
  fd.append('file', f)
  try {
    const r = await apiRequest<{ url: string }>(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/images${scopeQ()}`, { method: 'POST', body: fd })
    // 按图片原始比例放置
    const ratio = await new Promise<number>((res) => { const im = new Image(); im.onload = () => res(im.naturalHeight / Math.max(1, im.naturalWidth)); im.onerror = () => res(0.7); im.src = r.url })
    addEl('image', { src: r.url, label: f.name.replace(/\.[^.]+$/, ''), h: Math.round(200 * ratio) || 140 })
  } catch (e: any) {
    toast.error(e?.message || '图片上传失败')
  }
}
function addEl(type: El['type'], extra: Partial<El> = {}) {
  if (!cur.value) return
  if (type === 'image' && !extra.src) {
    imgInput.value?.click()
    return
  }
  snapshot()
  const d = EL_DEFAULT[type]
  const el = canvasEl.value
  const cx = el ? (el.clientWidth / 2 - pan.x) / zoom.value : 200
  const cy = el ? (el.clientHeight / 2 - pan.y) / zoom.value : 200
  const e: El = { id: `el_${Date.now().toString(36)}`, type, x: snap(Math.max(0, cx - d.w / 2)), y: snap(Math.max(0, cy - d.h / 2)), w: d.w, h: d.h, label: d.label, ...(type === 'text' ? { size: 18, color: '' } : {}), ...extra }
  cur.value.els.push(e)
  sel.value = new Set([`e:${e.id}`])
}
const elMenu = [
  { key: 'podium', label: '讲台 / 监考席' }, { key: 'door', label: '门' }, { key: 'aisle', label: '过道' }, { key: 'pillar', label: '柱子' },
  { key: 'text', label: '文字' }, { key: 'image', label: '图片…' },
]
function removeSelected() {
  if (!cur.value || !sel.value.size) return
  const occupied = selSeats.value.filter((s) => seatInfo.value[s.id]?.team_id)
  if (occupied.length) {
    toast.warn(`${occupied.map((s) => s.code).join('、')} 已排座，请先在“排座”中移走${terms.value.entry}`)
    return
  }
  snapshot()
  cur.value.seats = cur.value.seats.filter((s) => !sel.value.has(`s:${s.id}`))
  cur.value.els = cur.value.els.filter((e) => !sel.value.has(`e:${e.id}`))
  sel.value = new Set()
}
function align(kind: 'left' | 'top' | 'h' | 'v') {
  const items = [...selSeats.value, ...selEls.value]
  if (items.length < 2) {
    toast.info('请至少选择 2 个对象')
    return
  }
  snapshot()
  if (kind === 'left') {
    const m = Math.min(...items.map((i) => i.x))
    items.forEach((i) => (i.x = m))
  } else if (kind === 'top') {
    const m = Math.min(...items.map((i) => i.y))
    items.forEach((i) => (i.y = m))
  } else {
    const k = kind === 'h' ? 'x' : 'y'
    const sorted = [...items].sort((a, b) => a[k] - b[k])
    const first = sorted[0][k]
    const step = (sorted[sorted.length - 1][k] - first) / (sorted.length - 1)
    sorted.forEach((i, idx) => (i[k] = snap(first + step * idx)))
  }
}
function setStatus(st: SeatStatus) {
  if (!selSeats.value.length) return
  snapshot()
  selSeats.value.forEach((s) => (s.status = st))
}
function selectAllSeats() {
  sel.value = new Set((cur.value?.seats || []).map((s) => `s:${s.id}`))
}

/* ---------- 批量编号 ---------- */
const rn = reactive({ order: 'row' as 'row' | 'col', snake: true, prefix: '', start: 1, pad: 3, skipInput: '', skip: [] as number[] })
watch(() => selSeats.value.length > 1, (multi) => {
  if (!multi) return
  rn.prefix = prefix.value
  const nums = selSeats.value.map((s) => Number(/(\d+)$/.exec(s.code)?.[1] || 0)).filter(Boolean)
  rn.start = nums.length ? Math.min(...nums) : 1
  rn.pad = Math.max(2, ...selSeats.value.map((s) => /(\d+)$/.exec(s.code)?.[1].length || 3))
})
function addSkip() {
  const n = Number(rn.skipInput.trim())
  if (Number.isInteger(n) && n > 0 && !rn.skip.includes(n)) rn.skip.push(n)
  rn.skipInput = ''
}
const renumberPlan = computed(() => {
  const lines = gridOf(selSeats.value, rn.order)
  const ordered = lines.flatMap((l, i) => (rn.snake && i % 2 ? [...l].reverse() : l))
  const out: Array<{ seat: Seat; code: string }> = []
  let n = Math.max(0, Number(rn.start) || 1)
  let skipped = 0
  for (const s of ordered) {
    while (rn.skip.includes(n)) { n++; skipped++ }
    out.push({ seat: s, code: `${rn.prefix}${String(n).padStart(rn.pad, '0')}` })
    n++
  }
  return { out, skipped }
})
const renumberConflict = computed(() => {
  const selIds = new Set(selSeats.value.map((s) => s.id))
  const others = new Set((cur.value?.seats || []).filter((s) => !selIds.has(s.id)).map((s) => s.code))
  return renumberPlan.value.out.filter((p) => others.has(p.code)).map((p) => p.code)
})
function applyRenumber() {
  if (renumberConflict.value.length) {
    toast.warn(`与本机房其他机位重复：${renumberConflict.value.slice(0, 3).join('、')}`)
    return
  }
  snapshot()
  renumberPlan.value.out.forEach((p) => (p.seat.code = p.code))
  toast.ok(`已重新编号 ${renumberPlan.value.out.length} 个机位，保存后生效`)
}

/* ---------- 键盘 ---------- */
function onKey(ev: KeyboardEvent) {
  const t = ev.target as HTMLElement
  if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)) return
  if (!cur.value) return
  const mod = ev.ctrlKey || ev.metaKey
  if (ev.code === 'Space') { spaceDown.value = ev.type === 'keydown'; ev.preventDefault(); return }
  if (ev.type !== 'keydown') return
  if (mod && ev.key.toLowerCase() === 'z') { ev.preventDefault(); ev.shiftKey ? redo() : undo() }
  else if (mod && ev.key.toLowerCase() === 'y') { ev.preventDefault(); redo() }
  else if (mod && ev.key.toLowerCase() === 'a') { ev.preventDefault(); selectAllSeats() }
  else if (mod && ev.key.toLowerCase() === 's') { ev.preventDefault(); if (dirty.value) save() }
  else if ((ev.key === 'Delete' || ev.key === 'Backspace') && canEdit.value) { ev.preventDefault(); removeSelected() }
  else if (ev.key === 'Escape') sel.value = new Set()
  else if (ev.key.toLowerCase() === 'v') tool.value = 'select'
  else if (ev.key.toLowerCase() === 'h') tool.value = 'pan'
  else if (ev.key.startsWith('Arrow') && sel.value.size && canEdit.value) {
    ev.preventDefault()
    const step = ev.shiftKey ? GRID * 4 : GRID
    const dx = ev.key === 'ArrowLeft' ? -step : ev.key === 'ArrowRight' ? step : 0
    const dy = ev.key === 'ArrowUp' ? -step : ev.key === 'ArrowDown' ? step : 0
    snapshot()
    ;[...selSeats.value, ...selEls.value].forEach((i) => { i.x = Math.max(0, i.x + dx); i.y = Math.max(0, i.y + dy) })
  }
}

/* ---------- 切换机房与离开保护 ---------- */
function pickRoom(id: string) {
  if (id === activeId.value) return
  if (dirty.value && !window.confirm('当前机房有未保存的修改，切换后将丢失。确定切换？')) return
  activeId.value = id
}
function beforeUnload(e: BeforeUnloadEvent) {
  if (dirty.value) { e.preventDefault(); e.returnValue = '' }
}
onBeforeRouteLeave(() => !dirty.value || window.confirm(`有 ${changes.value.count} 处未保存的修改，确定离开吗？`))
onMounted(() => {
  window.addEventListener('keydown', onKey)
  window.addEventListener('keyup', onKey)
  window.addEventListener('beforeunload', beforeUnload)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKey)
  window.removeEventListener('keyup', onKey)
  window.removeEventListener('beforeunload', beforeUnload)
})
watch(() => contest.currentContestId, loadRooms, { immediate: true })
watch(activeId, loadRoom)

/* ---------- 新建机房 ---------- */
const nr = reactive({ open: false, busy: false, name: '', floor: 1, rows: 5, cols: 8, dir: 'horizontal' as 'horizontal' | 'vertical', snake: true, prefix: '', start: 1, pad: 3, ipPrefix: '', ipStart: 101 })
function openNew() {
  Object.assign(nr, { open: true, busy: false, name: '', floor: 1, rows: 5, cols: 8, dir: 'horizontal', snake: true, prefix: '', start: 1, pad: 3, ipPrefix: '', ipStart: 101 })
}
const preview = computed(() => {
  const g: number[][] = Array.from({ length: nr.rows }, () => Array(nr.cols).fill(0))
  let k = Number(nr.start) || 1
  if (nr.dir === 'horizontal') {
    for (let r = 0; r < nr.rows; r++) for (let j = 0; j < nr.cols; j++) g[r][nr.snake && r % 2 ? nr.cols - 1 - j : j] = k++
  } else {
    for (let c = 0; c < nr.cols; c++) for (let j = 0; j < nr.rows; j++) g[nr.snake && c % 2 ? nr.rows - 1 - j : j][c] = k++
  }
  return g.flat()
})
const fmtCode = (n: number) => `${nr.prefix}${String(n).padStart(nr.pad, '0')}`
async function createRoom() {
  if (!nr.name.trim()) {
    toast.warn('请填写机房名称')
    return
  }
  if (nr.ipPrefix && !/^(\d{1,3}\.){3}$/.test(nr.ipPrefix.trim())) {
    toast.warn('IP 前缀格式应类似 192.168.36.')
    return
  }
  nr.busy = true
  const id = `room_${Date.now().toString(36)}`
  try {
    const r = await api.post<any>(`/api/v1/rooms/vector-batch${scopeQ()}`, {
      room_id: id, room_name: nr.name.trim(), floor_z: nr.floor, rows: nr.rows, cols: nr.cols, prefix: nr.prefix.trim(),
      direction: nr.dir, start_num: nr.start, pad_digits: nr.pad, snake_order: nr.snake,
      ip_prefix: nr.ipPrefix.trim(), ip_start_host: nr.ipPrefix.trim() ? nr.ipStart : 0,
    })
    nr.open = false
    toast.ok(`已创建 ${nr.name.trim()}，共 ${r.seats_generated} 个机位`)
    await loadRooms()
    await contest.refreshRooms()
    if (!dirty.value) activeId.value = id
  } catch (e: any) {
    toast.error(e?.message || '创建失败')
  } finally {
    nr.busy = false
  }
}
async function deleteRoom() {
  const room = rooms.value.find((r) => r.id === activeId.value)
  if (!room || !window.confirm(`删除“${room.name}”及其全部 ${cur.value?.seats.length || 0} 个机位？
机房内的排座与设备绑定会一并解除，此操作不可恢复。`)) return
  try {
    const res = await api.del<{ unseated?: number; unbound_devices?: number }>(`/api/v1/rooms/${encodeURIComponent(room.id)}${scopeQ()}`)
    base.value = cur.value ? clone(cur.value) : null
    const extra = [res?.unseated ? `解除排座 ${res.unseated} 个` : '', res?.unbound_devices ? `解除设备绑定 ${res.unbound_devices} 台` : ''].filter(Boolean).join('、')
    toast.ok(`已删除“${room.name}”${extra ? `（${extra}）` : ''}`)
    activeId.value = ''
    await loadRooms()
    await contest.refreshRooms()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* ---------- 导出平面图（SVG） ---------- */
function exportSvg() {
  const c = cur.value
  if (!c) return
  const { w, h } = stageSize.value
  const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;')
  const els = c.els.map((e) => e.type === 'text'
    ? `<text x="${e.x + e.w / 2}" y="${e.y + e.h / 2 + (e.size || 18) / 3}" font-size="${e.size || 18}" text-anchor="middle" fill="${e.color || '#344054'}">${esc(e.label)}</text>`
    : e.type === 'image'
      ? `<image href="${location.origin}${e.src}" x="${e.x}" y="${e.y}" width="${e.w}" height="${e.h}" preserveAspectRatio="xMidYMid meet"/>`
      : `<rect x="${e.x}" y="${e.y}" width="${e.w}" height="${e.h}" rx="4" fill="${e.type === 'aisle' ? '#f2f4f7' : e.type === 'door' ? '#ecfdf3' : '#e4e7ec'}" stroke="#98a2b3"/>${e.type === 'podium' ? `<text x="${e.x + e.w / 2}" y="${e.y + e.h / 2 + 5}" font-size="14" text-anchor="middle" fill="#475467">${esc(e.label)}</text>` : ''}`).join('')
  const seats = c.seats.map((s) => `<rect x="${s.x}" y="${s.y}" width="${SW}" height="${SH}" rx="6" fill="${s.status === 'disabled' ? '#f2f4f7' : '#fff'}" stroke="${s.status === 'spare' ? '#f79009' : '#98a2b3'}"${s.status === 'spare' ? ' stroke-dasharray="4 3"' : ''}/><text x="${s.x + SW / 2}" y="${s.y + 26}" font-size="15" font-weight="600" text-anchor="middle" fill="#101828">${esc(s.code)}</text><text x="${s.x + SW / 2}" y="${s.y + 45}" font-size="11" text-anchor="middle" fill="#667085">${esc(seatInfo.value[s.id]?.team_name || (s.status !== 'normal' ? STATUS_LABEL[s.status] : s.ip))}</text>`).join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h + 40}" viewBox="0 0 ${w} ${h + 40}" font-family="sans-serif"><rect width="100%" height="100%" fill="#fff"/><text x="16" y="28" font-size="18" font-weight="600" fill="#101828">${esc(c.name)}（${c.seats.length} 个机位）</text><g transform="translate(0,40)">${els}${seats}</g></svg>`
  const url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${c.name}-平面图.svg`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function toggleRoomEnabled(nextEnabled: boolean) {
  if (!activeId.value || !canEdit.value) return
  try {
    await api.put(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/enabled${scopeQ()}`, { enabled: nextEnabled })
    if (cur.value) cur.value.enabled = nextEnabled
    if (base.value) base.value.enabled = nextEnabled
    toast.ok(nextEnabled ? '已启用该机房' : '已停用该机房（不参与排座、登记、寻座与大屏展示）')
    await loadRooms()
    await contest.refreshRooms()
  } catch (e: any) {
    toast.error(e?.message || '修改机房启用状态失败')
  }
}

/* ---------- 布局文件 & 机位-IP绑定 导出 / 导入 ---------- */
// 文件格式：{ format: 'xcpc-room-layout', version: 1, room, seats, elements }，图片以 data URL 内嵌，文件可单独拷贝到其他服务器使用。
const LAYOUT_FORMAT = 'xcpc-room-layout'
const exportMenu = [
  { key: 'layout', label: '布局文件（可导入其他机房 / 服务器）' },
  { key: 'bindings_csv', label: '机位-IP 绑定关系（CSV）' },
  { key: 'bindings_json', label: '机位-IP 绑定关系（JSON）' },
  { key: 'svg', label: '平面图（SVG 图片）' },
]
async function exportBindings(fmt: 'csv' | 'json') {
  if (!activeId.value) return
  try {
    const cname = cur.value?.name || activeId.value
    if (fmt === 'csv') {
      const q = contest.currentContestId ? `&contest_id=${encodeURIComponent(contest.currentContestId)}` : ''
      const blob = await api.download(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/bindings?format=csv${q}`)
      saveBlob(blob, `${cname}-机位IP绑定.csv`)
      toast.ok('已导出机位-IP 绑定表（CSV）')
    } else {
      const data = await api.get<any>(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/bindings${scopeQ()}`)
      saveBlob(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }), `${cname}-机位IP绑定.json`)
      toast.ok('已导出机位-IP 绑定表（JSON）')
    }
  } catch (e: any) {
    toast.error(e?.message || '导出绑定关系失败')
  }
}
const bindingInput = ref<HTMLInputElement | null>(null)
function pickBindingFile() {
  if (!activeId.value) return
  bindingInput.value?.click()
}
async function onPickBindings(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f || !activeId.value) return
  try {
    const text = (await f.text()).replace(/^\uFEFF/, '').trim()
    let items: Array<{ seat_code: string; bound_ip: string; bound_mac?: string; device_id?: string }> = []
    if (f.name.toLowerCase().endsWith('.json') || text.startsWith('{') || text.startsWith('[')) {
      const parsed = JSON.parse(text)
      const arr = Array.isArray(parsed) ? parsed : Array.isArray(parsed?.items) ? parsed.items : []
      items = arr.map((x: any) => ({
        seat_code: String(x.seat_code || x.code || '').trim(),
        bound_ip: String(x.bound_ip || x.ip || '').trim(),
        bound_mac: String(x.bound_mac || x.mac || '').trim(),
        device_id: String(x.device_id || '').trim(),
      }))
    } else {
      const lines = text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean)
      if (!lines.length) throw new Error('文件内容为空')
      const splitCsv = (line: string) => line.split(',').map((cell) => cell.trim().replace(/^"(.*)"$/, '$1'))
      const first = splitCsv(lines[0]).map((h) => h.toLowerCase())
      const hasHeader = first.some((h) => ['seat_code', '机位', '机位号', 'bound_ip', 'ip'].includes(h))
      const idxCode = hasHeader ? first.findIndex((h) => ['seat_code', 'code', '机位', '机位号'].includes(h)) : 0
      const idxIP = hasHeader ? first.findIndex((h) => ['bound_ip', 'ip', '绑定ip'].includes(h)) : 1
      const idxMAC = hasHeader ? first.findIndex((h) => ['bound_mac', 'mac'].includes(h)) : -1
      const idxDev = hasHeader ? first.findIndex((h) => ['device_id', 'client_id', '设备编号'].includes(h)) : -1
      for (const rowLine of lines.slice(hasHeader ? 1 : 0)) {
        const cols = splitCsv(rowLine)
        const seat_code = cols[idxCode >= 0 ? idxCode : 0] || ''
        const bound_ip = cols[idxIP >= 0 ? idxIP : 1] || ''
        if (!seat_code) continue
        items.push({
          seat_code,
          bound_ip,
          bound_mac: idxMAC >= 0 ? cols[idxMAC] || '' : '',
          device_id: idxDev >= 0 ? cols[idxDev] || '' : '',
        })
      }
    }
    if (!items.length) throw new Error('未识别到有效的机位绑定记录')
    const res = await api.post<any>(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/bindings${scopeQ()}`, { items })
    toast.ok(`已导入更新 ${res.updated ?? 0} 个机位绑定${res.skipped ? `（跳过 ${res.skipped} 个）` : ''}`)
    await loadRooms()
    await loadRoom()
  } catch (e: any) {
    toast.error(e?.message || '导入绑定关系失败')
  }
}
function onExportSelect(k: string) {
  if (k === 'svg') exportSvg()
  else if (k === 'bindings_csv') exportBindings('csv')
  else if (k === 'bindings_json') exportBindings('json')
  else exportLayout()
}
interface LayoutFile {
  format: string
  version: number
  exported_at?: string
  room?: { name?: string; floor?: number; width?: number; height?: number }
  seats: { code: string; x: number; y: number; status?: SeatStatus; ip?: string }[]
  elements: { type: El['type']; x: number; y: number; w: number; h: number; label?: string; size?: number; color?: string; image?: string }[]
}
function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const blobToDataURL = (b: Blob) => new Promise<string>((res, rej) => { const r = new FileReader(); r.onload = () => res(String(r.result)); r.onerror = () => rej(r.error); r.readAsDataURL(b) })
const exporting = ref(false)
async function exportLayout() {
  const c = cur.value
  if (!c || exporting.value) return
  exporting.value = true
  try {
    let missing = 0
    const elements: LayoutFile['elements'] = []
    for (const e of c.els) {
      const item: LayoutFile['elements'][number] = { type: e.type, x: Math.round(e.x), y: Math.round(e.y), w: Math.round(e.w), h: Math.round(e.h), label: e.label }
      if (e.type === 'text') Object.assign(item, { size: e.size, color: e.color })
      if (e.type === 'image') {
        try {
          item.image = await blobToDataURL(await api.download(e.src || ''))
        } catch {
          missing++
          continue
        }
      }
      elements.push(item)
    }
    const file: LayoutFile = {
      format: LAYOUT_FORMAT, version: 1, exported_at: new Date().toISOString(),
      room: { name: c.name, floor: c.floor, width: meta.width, height: meta.height },
      seats: c.seats.map((s) => ({ code: s.code.trim(), x: Math.round(s.x), y: Math.round(s.y), status: s.status, ip: s.ip.trim() })),
      elements,
    }
    saveBlob(new Blob([JSON.stringify(file, null, 1)], { type: 'application/json' }), `${c.name}-布局.json`)
    if (dirty.value) toast.warn('导出的是当前画布内容，其中有尚未保存的修改')
    else if (missing) toast.warn(`已导出，${missing} 张图片读取失败未包含在内`)
    else toast.ok(`已导出 ${c.name} 布局（${c.seats.length} 个机位）`)
  } finally {
    exporting.value = false
  }
}

const layoutInput = ref<HTMLInputElement | null>(null)
const importDlg = reactive({ show: false, busy: false, withIP: false, file: null as LayoutFile | null, fileName: '' })
const importStats = computed(() => {
  const f = importDlg.file
  const c = cur.value
  if (!f || !c) return { matched: 0, added: 0, removed: 0, images: 0 }
  const codes = new Set(f.seats.map((s) => s.code))
  const have = new Set(c.seats.map((s) => s.code.trim()))
  const matched = f.seats.filter((s) => have.has(s.code)).length
  return { matched, added: f.seats.length - matched, removed: c.seats.filter((s) => !codes.has(s.code.trim())).length, images: f.elements.filter((e) => e.type === 'image').length }
})
function pickLayoutFile() {
  if (!cur.value) return
  layoutInput.value?.click()
}
async function onPickLayout(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  try {
    if (f.size > 30 * 1024 * 1024) throw new Error('文件过大（超过 30MB）')
    const raw = JSON.parse(await f.text())
    importDlg.file = parseLayoutFile(raw)
    importDlg.fileName = f.name
    importDlg.withIP = false
    importDlg.show = true
  } catch (e: any) {
    toast.error(e instanceof SyntaxError ? '不是有效的布局文件（JSON 格式错误）' : e?.message || '读取布局文件失败')
  }
}
function parseLayoutFile(raw: any): LayoutFile {
  if (!raw || raw.format !== LAYOUT_FORMAT) throw new Error('不是机房布局文件，请选择从“导出布局文件”得到的 .json 文件')
  if (Number(raw.version) > 1) throw new Error('布局文件版本较新，请升级服务端后再导入')
  const num = (v: any, d = 0) => (Number.isFinite(Number(v)) ? Number(v) : d)
  const seats: LayoutFile['seats'] = (Array.isArray(raw.seats) ? raw.seats : []).map((s: any) => ({
    code: String(s?.code ?? '').trim(),
    x: Math.max(0, num(s?.x)), y: Math.max(0, num(s?.y)),
    status: (['normal', 'spare', 'broken', 'disabled'].includes(s?.status) ? s.status : 'normal') as SeatStatus,
    ip: String(s?.ip ?? '').trim(),
  }))
  const codes = seats.map((s) => s.code)
  if (codes.some((c) => !c)) throw new Error('布局文件中有机位号为空')
  if (new Set(codes).size !== codes.length) throw new Error('布局文件中有重复的机位号')
  const elements: LayoutFile['elements'] = (Array.isArray(raw.elements) ? raw.elements : [])
    .filter((e: any) => EL_TYPES.includes(e?.type) && (e.type !== 'image' || /^data:image\/(png|jpe?g|webp);base64,/.test(String(e.image || ''))))
    .map((e: any) => ({
      type: e.type, x: num(e.x), y: num(e.y), w: Math.max(4, num(e.w, 40)), h: Math.max(4, num(e.h, 40)), label: String(e.label ?? ''),
      ...(e.type === 'text' ? { size: num(e.size, 18), color: String(e.color || '') } : {}),
      ...(e.type === 'image' ? { image: String(e.image) } : {}),
    }))
  if (!seats.length && !elements.length) throw new Error('布局文件里没有机位或场景元素')
  return { format: LAYOUT_FORMAT, version: 1, room: raw.room, seats, elements }
}
async function applyImport() {
  const f = importDlg.file
  const c = cur.value
  if (!f || !c || importDlg.busy) return
  importDlg.busy = true
  try {
    // 图片重新上传到当前机房
    const els: El[] = []
    let failed = 0
    for (const [i, e] of f.elements.entries()) {
      const el: El = { id: `el_${Date.now().toString(36)}_${i}`, type: e.type, x: e.x, y: e.y, w: e.w, h: e.h, label: e.label || '' }
      if (e.type === 'text') Object.assign(el, { size: e.size || 18, color: e.color || '' })
      if (e.type === 'image') {
        try {
          const blob = await (await fetch(e.image || '')).blob()
          const ext = (blob.type.split('/')[1] || 'png').replace('jpeg', 'jpg')
          const fd = new FormData()
          fd.append('file', new File([blob], `${e.label || 'image'}.${ext}`, { type: blob.type }))
          const r = await apiRequest<{ url: string }>(`/api/v1/rooms/${encodeURIComponent(activeId.value)}/images${scopeQ()}`, { method: 'POST', body: fd })
          el.src = r.url
        } catch {
          failed++
          continue
        }
      }
      els.push(el)
    }
    // 机位按机位号对应：保留原机位编号（排座和设备绑定不受影响），文件里没有的机位在保存时删除
    snapshot()
    const byCode = new Map(c.seats.map((s) => [s.code.trim(), s]))
    const stamp = Date.now().toString(36)
    c.seats = f.seats.map((s, i) => {
      const old = byCode.get(s.code)
      return {
        id: old?.id || `seat_${activeId.value}_${stamp}${i.toString(36)}${Math.random().toString(36).slice(2, 4)}`,
        code: s.code, x: s.x, y: s.y, status: s.status || 'normal',
        ip: importDlg.withIP ? s.ip || '' : old?.ip || '',
      }
    })
    c.els = els
    sel.value = new Set()
    importDlg.show = false
    await nextTick()
    fit()
    toast.ok(`已导入 ${f.seats.length} 个机位、${els.length} 个场景元素，确认无误后点击“保存”${failed ? `（${failed} 张图片上传失败）` : ''}`)
  } finally {
    importDlg.busy = false
  }
}

function openPortal() {
  window.open('/', '_blank', 'noopener')
}

const room = computed(() => rooms.value.find((r) => r.id === activeId.value))
const single = computed(() => (selSeats.value.length === 1 && !selEls.value.length ? selSeats.value[0] : null))
const singleEl = computed(() => (selEls.value.length === 1 && !selSeats.value.length ? selEls.value[0] : null))
const statCounts = computed(() => {
  const s = cur.value?.seats || []
  return { total: s.length, spare: s.filter((x) => x.status === 'spare').length, disabled: s.filter((x) => x.status === 'disabled').length, broken: s.filter((x) => x.status === 'broken').length }
})
/** 属性面板输入框：首次修改时记录撤销点 */
let editKey = ''
function beforeEdit(key: string) {
  if (editKey !== key) { snapshot(); editKey = key }
}
watch(sel, () => (editKey = ''))
</script>

<template>
  <div class="page page-wide">
    <PageHeader title="机房与机位" crumb="赛前准备">
      <template #actions>
        <input ref="layoutInput" type="file" accept=".json,application/json" class="hidden" @change="onPickLayout" />
        <input ref="bindingInput" type="file" accept=".csv,.json,text/csv,application/json" class="hidden" @change="onPickBindings" />
        <button v-if="canEdit" type="button" class="btn" :disabled="!cur" title="导入机位号与 IP / 设备绑定关系（CSV 或 JSON）" @click="pickBindingFile"><Upload :size="16" />导入 IP 绑定</button>
        <button v-if="canEdit" type="button" class="btn" :disabled="!cur" title="从布局文件导入机位和场景元素到当前机房" @click="pickLayoutFile"><Upload :size="16" />导入布局</button>
        <NDropdown trigger="click" :options="exportMenu" @select="onExportSelect">
          <button type="button" class="btn" :disabled="!cur || exporting"><Download :size="16" />{{ exporting ? '导出中…' : '导出' }}<ChevronDown :size="14" /></button>
        </NDropdown>
        <button type="button" class="btn" @click="openPortal"><ExternalLink :size="16" />预览选手寻座效果</button>
      </template>
    </PageHeader>

    <div class="editor">
      <div class="room-list">
        <div class="head">机房 <button v-if="canEdit" type="button" class="btn btn-sm" @click="openNew"><Plus :size="14" />新建</button></div>
        <div v-if="!rooms.length" class="px-4 py-6 text-center text-[13px] text-ink-3">还没有机房{{ canEdit ? '，点击“新建”开始' : '' }}</div>
        <button v-for="r in rooms" :key="r.id" type="button" class="room-item" :class="{ active: r.id === activeId }" @click="pickRoom(r.id)">
          <div class="n">{{ r.name }}<span v-if="r.enabled === false" class="tag tag-idle text-[11px] px-1.5 py-0">已停用</span><span v-if="r.id === activeId && dirty" class="dirty" /></div>
          <div class="m">
            <span>{{ r.seat_count ?? 0 }} 个机位</span><span>在线 {{ r.online_count ?? 0 }}</span>
            <span v-if="contest.currentContestId && !(r.assigned_count ?? 0)" class="text-warn">未排座</span>
            <span v-else-if="contest.currentContestId">已排 {{ r.assigned_count }}</span>
          </div>
        </button>
      </div>

      <div class="canvas-col">
        <div class="tool-bar">
          <button type="button" class="tool" :class="{ active: tool === 'select' }" title="选择 (V)" @click="tool = 'select'"><MousePointer2 :size="16" /></button>
          <button type="button" class="tool" :class="{ active: tool === 'pan' }" title="平移 (H 或按住空格拖动)" @click="tool = 'pan'"><Move :size="16" /></button>
          <template v-if="canEdit">
            <span class="divider" />
            <button type="button" class="tool" :disabled="!cur" @click="addSeat"><Plus :size="16" />机位</button>
            <input ref="imgInput" type="file" accept="image/png,image/jpeg,image/webp" class="hidden" @change="onPickImage" />
            <NDropdown trigger="click" :options="elMenu" @select="(k: El['type']) => addEl(k)">
              <button type="button" class="tool" :disabled="!cur"><Layers :size="16" />场景元素<ChevronDown :size="14" /></button>
            </NDropdown>
            <span class="divider" />
            <button type="button" class="tool" title="左对齐" @click="align('left')">左对齐</button>
            <button type="button" class="tool" title="顶对齐" @click="align('top')">顶对齐</button>
            <button type="button" class="tool" title="横向等距" @click="align('h')">横向等距</button>
            <button type="button" class="tool" title="纵向等距" @click="align('v')">纵向等距</button>
            <span class="divider" />
            <button type="button" class="tool" title="全选机位后批量编号 (Ctrl+A)" :disabled="!cur" @click="selectAllSeats"><List :size="16" />编号</button>
            <button type="button" class="tool text-danger" :disabled="!sel.size" @click="removeSelected"><Trash2 :size="16" />删除</button>
            <span class="grow" />
            <button type="button" class="tool" title="撤销 Ctrl+Z" :disabled="!history.length" @click="undo"><ArrowLeft :size="16" /></button>
            <button type="button" class="tool" title="重做 Ctrl+Shift+Z" :disabled="!future.length" @click="redo"><ArrowRight :size="16" /></button>
          </template>
        </div>
        <div
          ref="canvasEl"
          class="canvas"
          :class="{ panning: tool === 'pan' || spaceDown, grabbing: drag?.kind === 'pan' }"
          @pointerdown="onCanvasDown"
          @pointermove="onPointerMove"
          @pointerup="onPointerUp"
          @pointercancel="onPointerUp"
          @wheel="onWheel"
        >
          <div v-if="loading" class="canvas-msg">正在加载平面图…</div>
          <div v-else-if="!cur" class="canvas-msg">{{ rooms.length ? '请选择机房' : '还没有机房' }}</div>
          <div v-else class="stage" :style="{ width: `${stageSize.w}px`, height: `${stageSize.h}px`, transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})` }">
            <div
              v-for="e in cur.els"
              :key="e.id"
              class="el"
              :class="[e.type, { sel: sel.has(`e:${e.id}`) }]"
              :style="{ left: `${e.x}px`, top: `${e.y}px`, width: `${e.w}px`, height: `${e.h}px` }"
              @pointerdown="onItemDown(`e:${e.id}`, $event)"
            ><img v-if="e.type === 'image' && e.src" :src="e.src" :alt="e.label" draggable="false" /><span v-else-if="e.type === 'text'" :style="{ fontSize: `${e.size || 18}px`, color: e.color || undefined }">{{ e.label }}</span><template v-else>{{ e.type === 'podium' ? e.label : '' }}</template></div>
            <div
              v-for="s in cur.seats"
              :key="s.id"
              class="s"
              :class="[s.status, { sel: sel.has(`s:${s.id}`), taken: seatInfo[s.id]?.team_id, online: seatInfo[s.id]?.device_status === 'online' }]"
              :style="{ left: `${s.x}px`, top: `${s.y}px` }"
              :title="seatInfo[s.id]?.team_name ? `${s.code} · ${seatInfo[s.id].team_name}` : s.code"
              @pointerdown="onItemDown(`s:${s.id}`, $event)"
            >
              <div class="c">{{ s.code }}</div>
              <div class="ip">{{ s.status !== 'normal' ? STATUS_LABEL[s.status] : seatInfo[s.id]?.team_name || s.ip || '未绑定 IP' }}</div>
            </div>
            <div v-if="boxStyle" class="marquee" :style="boxStyle" />
          </div>
          <div class="zoom" @pointerdown.stop>
            <button type="button" class="tool" aria-label="缩小" @click="setZoom(zoom - 0.1)"><Minus :size="15" /></button>
            <span class="num w-10 text-center text-[12px]">{{ Math.round(zoom * 100) }}%</span>
            <button type="button" class="tool" aria-label="放大" @click="setZoom(zoom + 0.1)"><Plus :size="15" /></button>
            <button type="button" class="tool" title="适应窗口" @click="fit"><Maximize :size="15" /></button>
          </div>
        </div>
      </div>

      <div class="props">
        <template v-if="!cur">
          <div class="ph">机房属性</div>
          <div class="pb text-[13px] text-ink-3">请选择机房</div>
        </template>
        <!-- 机房属性 -->
        <template v-else-if="!sel.size">
          <div class="ph">机房属性</div>
          <div class="pb">
            <div class="field"><label>名称</label><input :value="cur.name" class="input" :disabled="!canEdit" @focus="beforeEdit('room-name')" @input="cur.name = ($event.target as HTMLInputElement).value" /></div>
            <div class="field"><label>楼层</label><NInputNumber :value="cur.floor" :min="1" :max="99" :disabled="!canEdit" @update:value="(v) => { beforeEdit('room-floor'); cur!.floor = v || 1 }"><template #suffix>层</template></NInputNumber></div>
            <div class="field">
              <label>机房状态</label>
              <Segmented :model-value="cur.enabled ? 'on' : 'off'" :options="[{ value: 'on', label: '启用' }, { value: 'off', label: '停用' }]" aria-label="机房启用状态" @update:model-value="(v: string) => canEdit && toggleRoomEnabled(v === 'on')" />
              <span class="hint">停用后不参与排座、机位登记、公众寻座与赛场大屏展示</span>
            </div>
            <dl class="desc-list">
              <dt>机位</dt><dd>{{ statCounts.total }} 个<template v-if="statCounts.spare || statCounts.disabled || statCounts.broken">（{{ [statCounts.spare && `备用 ${statCounts.spare}`, statCounts.broken && `故障 ${statCounts.broken}`, statCounts.disabled && `停用 ${statCounts.disabled}`].filter(Boolean).join('，') }}）</template></dd>
              <dt>在线</dt><dd>{{ room?.online_count ?? 0 }} 台考试端</dd>
              <template v-if="contest.currentContestId"><dt>本赛事</dt><dd>已排座 {{ room?.assigned_count ?? 0 }}</dd></template>
            </dl>
            <div class="alert alert-info"><Info :size="16" /><div>点击机位编辑；Shift 点击或在画布拖框可多选；方向键微调位置；Ctrl+滚轮缩放。</div></div>
            <button v-if="canEdit" type="button" class="btn btn-danger-ghost btn-sm self-start" @click="deleteRoom"><Trash2 :size="14" />删除机房</button>
          </div>
        </template>
        <!-- 单个机位 -->
        <template v-else-if="single">
          <div class="ph">机位 {{ single.code }}<button type="button" class="icon-btn" aria-label="取消选择" @click="sel = new Set()"><X :size="16" /></button></div>
          <div class="pb">
            <div class="field"><label>机位号</label><input :value="single.code" class="input mono" :disabled="!canEdit" @focus="beforeEdit(`code-${single.id}`)" @input="single.code = ($event.target as HTMLInputElement).value" /></div>
            <div class="field">
              <label>状态</label>
              <Segmented :model-value="single.status" :options="(Object.keys(STATUS_LABEL) as SeatStatus[]).map((k) => ({ value: k, label: STATUS_LABEL[k] }))" aria-label="机位状态" @update:model-value="(v: SeatStatus) => canEdit && setStatus(v)" />
              <span class="hint">备用机位用于赛中换座；故障与停用的机位不参与排座</span>
            </div>
            <div class="field"><label>绑定 IP</label><input :value="single.ip" class="input mono" placeholder="留空则开机登记时自动绑定" :disabled="!canEdit" @focus="beforeEdit(`ip-${single.id}`)" @input="single.ip = ($event.target as HTMLInputElement).value" /></div>
            <div v-if="contest.currentContestId" class="field">
              <label>当前{{ terms.entry }}</label>
              <div v-if="seatInfo[single.id]?.team_id"><RouterLink :to="`/console/teams/${encodeURIComponent(seatInfo[single.id].team_id)}`">{{ seatInfo[single.id].team_name }}</RouterLink><span class="text-ink-3"> · {{ seatInfo[single.id].organization || '—' }}</span></div>
              <div v-else class="text-ink-3">未排座</div>
            </div>
            <div v-if="seatInfo[single.id]" class="text-[12px] text-ink-3">考试端：{{ seatInfo[single.id].device_status === 'online' ? '在线' : '离线' }}</div>
            <button v-if="canEdit" type="button" class="btn btn-danger-ghost" @click="removeSelected"><Trash2 :size="15" />删除机位</button>
          </div>
        </template>
        <!-- 单个场景元素 -->
        <template v-else-if="singleEl">
          <div class="ph">{{ elMenu.find((m) => m.key === singleEl!.type)?.label }}<button type="button" class="icon-btn" aria-label="取消选择" @click="sel = new Set()"><X :size="16" /></button></div>
          <div class="pb">
            <template v-if="singleEl.type === 'text'">
              <div class="form-grid">
                <div class="field"><label>字号</label><NInputNumber :value="singleEl.size || 18" :min="10" :max="120" :disabled="!canEdit" @update:value="(v) => { beforeEdit(`els-${singleEl!.id}`); singleEl!.size = v || 18 }" /></div>
                <div class="field"><label>颜色</label><input type="color" class="input h-[34px]! p-1!" :value="singleEl.color || '#344054'" :disabled="!canEdit" @focus="beforeEdit(`elc-${singleEl.id}`)" @input="singleEl.color = ($event.target as HTMLInputElement).value" /></div>
              </div>
            </template>
            <div v-if="singleEl.type === 'image'" class="field"><label>说明</label><input :value="singleEl.label" class="input" :disabled="!canEdit" @focus="beforeEdit(`el-${singleEl.id}`)" @input="singleEl.label = ($event.target as HTMLInputElement).value" /></div>
            <div v-if="singleEl.type === 'podium' || singleEl.type === 'text'" class="field"><label>文字</label><input :value="singleEl.label" class="input" :disabled="!canEdit" @focus="beforeEdit(`el-${singleEl.id}`)" @input="singleEl.label = ($event.target as HTMLInputElement).value" /></div>
            <div class="form-grid">
              <div class="field"><label>宽</label><NInputNumber :value="singleEl.w" :min="16" :max="2000" :step="8" :disabled="!canEdit" @update:value="(v) => { beforeEdit(`elw-${singleEl!.id}`); singleEl!.w = v || 16 }" /></div>
              <div class="field"><label>高</label><NInputNumber :value="singleEl.h" :min="16" :max="2000" :step="8" :disabled="!canEdit" @update:value="(v) => { beforeEdit(`elh-${singleEl!.id}`); singleEl!.h = v || 16 }" /></div>
            </div>
            <button v-if="canEdit" type="button" class="btn btn-danger-ghost" @click="removeSelected"><Trash2 :size="15" />删除</button>
          </div>
        </template>
        <!-- 多选 -->
        <template v-else>
          <div class="ph">已选 {{ selSeats.length }} 个机位<template v-if="selEls.length"> · {{ selEls.length }} 个元素</template><button type="button" class="btn btn-text btn-sm" @click="sel = new Set()">取消选择</button></div>
          <div class="pb">
            <div class="field"><label>对齐与分布</label><div class="grid grid-cols-2 gap-1.5"><button type="button" class="btn btn-sm" :disabled="!canEdit" @click="align('left')">左对齐</button><button type="button" class="btn btn-sm" :disabled="!canEdit" @click="align('top')">顶对齐</button><button type="button" class="btn btn-sm" :disabled="!canEdit" @click="align('h')">横向等距</button><button type="button" class="btn btn-sm" :disabled="!canEdit" @click="align('v')">纵向等距</button></div></div>
            <div v-if="selSeats.length" class="field"><label>状态</label><Segmented :model-value="selSeats.every((s) => s.status === selSeats[0].status) ? selSeats[0].status : ''" :options="(Object.keys(STATUS_LABEL) as SeatStatus[]).map((k) => ({ value: k, label: STATUS_LABEL[k] }))" aria-label="批量状态" @update:model-value="(v: string) => canEdit && v && setStatus(v as SeatStatus)" /></div>
            <div v-if="selSeats.length > 1 && canEdit" class="flex flex-col gap-4 border-t border-gray-200 pt-4">
              <div class="text-[14px] font-semibold">重新编号</div>
              <div class="field"><label>顺序</label><Segmented v-model="rn.order" :options="[{ value: 'row', label: '按行' }, { value: 'col', label: '按列' }]" aria-label="编号顺序" />
                <label class="mt-2 inline-flex items-center gap-2 text-[13px]"><input v-model="rn.snake" type="checkbox" />蛇形编号</label></div>
              <div class="form-grid gap-[12px]!">
                <div class="field"><label>前缀</label><input v-model="rn.prefix" class="input mono" /></div>
                <div class="field"><label>起始号</label><input v-model.number="rn.start" type="number" min="0" class="input num" /></div>
              </div>
              <div class="field"><label>补零位数</label><Segmented :model-value="String(rn.pad)" :options="[{ value: '2', label: '2 位' }, { value: '3', label: '3 位' }]" aria-label="补零" @update:model-value="(v: string) => (rn.pad = Number(v))" /></div>
              <div class="field">
                <label>跳过的号码</label>
                <div class="tag-input"><span v-for="(n, i) in rn.skip" :key="n" class="tag">{{ n }}<X :size="11" class="cursor-pointer" @click="rn.skip.splice(i, 1)" /></span><input v-model="rn.skipInput" placeholder="输入后回车" @keydown.enter.prevent="addSkip" /></div>
                <span class="hint">例如避开 4、14 等号码</span>
              </div>
              <div class="alert text-[12px]" :class="renumberConflict.length ? 'alert-warn' : 'alert-info'"><Info :size="15" />
                <div v-if="renumberConflict.length">与本机房其他机位重复：{{ renumberConflict.slice(0, 4).join('、') }}</div>
                <div v-else>将生成 {{ renumberPlan.out[0]?.code }} 至 {{ renumberPlan.out[renumberPlan.out.length - 1]?.code }}<template v-if="renumberPlan.skipped">，跳过 {{ renumberPlan.skipped }} 个号码</template></div>
              </div>
              <button type="button" class="btn btn-primary" @click="applyRenumber">应用编号</button>
            </div>
            <button v-if="canEdit" type="button" class="btn btn-danger-ghost" @click="removeSelected"><Trash2 :size="15" />删除所选</button>
          </div>
        </template>
      </div>
    </div>

    <div v-if="dirty" class="save-bar">
      <span class="dot" /><span>有 <b class="num">{{ changes.count }}</b> 处未保存的修改</span>
      <span class="text-[13px] text-ink-3">{{ changes.text }}</span>
      <span class="grow" />
      <button type="button" class="btn" :disabled="saving" @click="discard">放弃修改</button>
      <button type="button" class="btn btn-primary" :disabled="saving" @click="save">{{ saving ? '保存中…' : '保存' }}</button>
    </div>

    <!-- 新建机房 -->
    <NModal v-model:show="nr.open" :mask-closable="!nr.busy">
      <div class="modal-box lg">
        <div class="modal-head"><div><h3>新建机房</h3><p>按排列生成机位，生成后可在画布中拖动和调整</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="nr.open = false"><X :size="18" /></button></div>
        <div class="modal-body">
          <div class="grid gap-6 grid-cols-[minmax(0,_1fr)_280px]!">
            <div class="flex flex-col gap-4">
              <div class="form-grid">
                <div class="field"><label>机房名称 <span class="req">*</span></label><input v-model="nr.name" class="input" placeholder="例如：实训楼 306 机房" /></div>
                <div class="field"><label>楼层</label><NInputNumber v-model:value="nr.floor" :min="1" :max="99"><template #suffix>层</template></NInputNumber></div>
              </div>
              <div class="field">
                <label>排列</label>
                <div class="flex items-center gap-3">
                  <NInputNumber class="w-[110px]!" v-model:value="nr.rows" :min="1" :max="30" /><span class="text-ink-3">排 ×</span>
                  <NInputNumber class="w-[110px]!" v-model:value="nr.cols" :min="1" :max="30" /><span class="text-ink-3">列</span>
                  <span class="ml-auto text-ink-3">共 <b class="num text-ink-1">{{ (nr.rows || 0) * (nr.cols || 0) }}</b> 个机位</span>
                </div>
              </div>
              <div class="field">
                <label>编号顺序</label>
                <Segmented v-model="nr.dir" :options="[{ value: 'horizontal', label: '按行' }, { value: 'vertical', label: '按列' }]" aria-label="编号顺序" />
                <label class="mt-2 inline-flex items-center gap-2 text-[13px]"><input v-model="nr.snake" type="checkbox" />蛇形编号<span class="text-ink-3">（奇数行反向，便于巡视）</span></label>
              </div>
              <div class="form-grid">
                <div class="field"><label>机位号前缀（选填）</label><input v-model="nr.prefix" class="input mono" placeholder="留空则无前缀（如 001），或填 306-" /></div>
                <div class="field"><label>起始编号</label><div class="flex items-center gap-2"><NInputNumber class="w-[110px]!" v-model:value="nr.start" :min="0" /><Segmented :model-value="String(nr.pad)" :options="[{ value: '2', label: '补零 2 位' }, { value: '3', label: '3 位' }]" aria-label="补零" @update:model-value="(v: string) => (nr.pad = Number(v))" /></div></div>
              </div>
              <div class="field">
                <label>IP 地址规则</label>
                <div class="flex items-center gap-2"><input v-model="nr.ipPrefix" class="input mono w-[160px]!" placeholder="192.168.36." /><NInputNumber class="w-[100px]!" v-model:value="nr.ipStart" :min="1" :max="254" :disabled="!nr.ipPrefix" /><span class="text-[13px] text-ink-3">按编号顺序递增，可留空在开机时自动登记</span></div>
              </div>
            </div>
            <div>
              <div class="mb-2 text-[13px] font-medium text-ink-2">预览</div>
              <div class="mini-grid" :style="{ gridTemplateColumns: `repeat(${nr.cols || 1}, 1fr)` }">
                <div class="mini-podium" />
                <span v-for="(n, i) in preview" :key="i" :title="fmtCode(n)">{{ n }}</span>
              </div>
              <div class="mt-2 text-[12px] text-ink-3">上方为讲台方向 · 首个机位 {{ fmtCode(Number(nr.start) || 1) }}</div>
            </div>
          </div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="nr.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="nr.busy" @click="createRoom">{{ nr.busy ? '创建中…' : '创建机房' }}</button></div></div>
      </div>
    </NModal>

    <NModal v-model:show="importDlg.show" :mask-closable="!importDlg.busy">
      <div class="modal-box">
        <div class="modal-head"><div><h3>导入布局到“{{ cur?.name }}”</h3><p>{{ importDlg.fileName }}<template v-if="importDlg.file?.room?.name"> · 来自“{{ importDlg.file.room.name }}”</template></p></div><button type="button" class="icon-btn" aria-label="关闭" :disabled="importDlg.busy" @click="importDlg.show = false"><X :size="18" /></button></div>
        <div class="modal-body flex flex-col gap-3 text-[13.5px]">
          <div>将用文件中的 <b class="num">{{ importDlg.file?.seats.length ?? 0 }}</b> 个机位和 <b class="num">{{ importDlg.file?.elements.length ?? 0 }}</b> 个场景元素替换当前画布：</div>
          <ul class="ml-5 list-disc text-ink-2">
            <li>机位号相同的 <b class="num">{{ importStats.matched }}</b> 个机位只更新位置和状态，已有的排座和设备绑定保留</li>
            <li v-if="importStats.added">新增 <b class="num">{{ importStats.added }}</b> 个机位</li>
            <li v-if="importStats.removed" class="text-danger">当前有 <b class="num">{{ importStats.removed }}</b> 个机位不在文件中，保存时会删除（其排座和设备绑定一并解除）</li>
            <li v-if="importStats.images">{{ importStats.images }} 张图片会重新上传到本机房</li>
          </ul>
          <label class="inline-flex items-center gap-2"><input v-model="importDlg.withIP" type="checkbox" />同时导入绑定 IP<span class="text-ink-3">（仅在同一机房的机器上恢复时勾选）</span></label>
          <div class="text-ink-3">导入后不会立即生效：可在画布上检查、撤销，确认后点击“保存”。</div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" :disabled="importDlg.busy" @click="importDlg.show = false">取消</button><button type="button" class="btn btn-primary" :disabled="importDlg.busy" @click="applyImport">{{ importDlg.busy ? '导入中…' : '导入到画布' }}</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.editor { display: grid; grid-template-columns: 220px minmax(0, 1fr) 300px; height: calc(100vh - 170px); min-height: 560px; border: 1px solid var(--border); border-radius: var(--radius-lg); background: #fff; overflow: hidden; }
.room-list { border-right: 1px solid var(--border); overflow: auto; }
.room-list .head { display: flex; align-items: center; justify-content: space-between; padding: 12px 14px; font-weight: 600; font-size: 14px; border-bottom: 1px solid var(--border); }
.room-item { display: block; width: 100%; text-align: left; border: 0; border-left: 3px solid transparent; background: none; padding: 10px 14px; cursor: pointer; font: inherit; color: var(--text-1); }
.room-item:hover { background: var(--gray-25); }
.room-item.active { background: var(--brand-50); border-left-color: var(--brand-500); }
.room-item .n { font-size: 14px; font-weight: 500; display: flex; align-items: center; gap: 6px; }
.room-item .m { display: flex; gap: 10px; font-size: 12px; color: var(--text-3); margin-top: 2px; flex-wrap: wrap; }
.dirty { width: 6px; height: 6px; border-radius: 50%; background: var(--warn); }
.canvas-col { display: flex; flex-direction: column; min-width: 0; }
.tool-bar { display: flex; align-items: center; gap: 4px; padding: 6px 10px; border-bottom: 1px solid var(--border); flex-wrap: wrap; }
.tool { height: 30px; min-width: 30px; padding: 0 8px; display: inline-flex; align-items: center; justify-content: center; gap: 4px; border: 0; border-radius: 6px; background: none; color: var(--text-2); font-size: 13px; cursor: pointer; white-space: nowrap; }
.tool:hover:not(:disabled) { background: var(--bg-hover); color: var(--text-1); }
.tool.active { background: var(--brand-50); color: var(--brand-600); }
.tool:disabled { opacity: .4; cursor: default; }
.divider { width: 1px; height: 18px; background: var(--border); margin: 0 4px; }
.canvas { position: relative; flex: 1; overflow: hidden; background-color: var(--gray-50); background-image: radial-gradient(var(--gray-200) 1px, transparent 1px); background-size: 16px 16px; touch-action: none; user-select: none; }
.canvas.panning { cursor: grab; }
.canvas.grabbing { cursor: grabbing; }
.canvas-msg { position: absolute; inset: 0; display: grid; place-items: center; color: var(--text-3); font-size: 14px; }
.stage { position: absolute; left: 0; top: 0; transform-origin: 0 0; background: #fff; box-shadow: var(--shadow-sm); border-radius: 8px; }
.el { position: absolute; border-radius: 4px; display: grid; place-items: center; font-size: 13px; color: var(--text-2); cursor: move; }
.el.podium { background: var(--gray-200); border: 1px solid var(--gray-300); }
.el.door { background: var(--ok-bg); border: 1px solid var(--ok-border); }
.el.aisle { background: repeating-linear-gradient(45deg, var(--gray-50), var(--gray-50) 6px, var(--gray-100) 6px, var(--gray-100) 12px); border: 1px dashed var(--gray-300); }
.el.pillar { background: var(--gray-400); }
.el.text { background: transparent; border: 1px dashed transparent; white-space: nowrap; overflow: hidden; }
.el.text:hover { border-color: var(--gray-300); }
.el.image { background: transparent; overflow: hidden; }
.el.image img { width: 100%; height: 100%; object-fit: contain; pointer-events: none; }
.el.sel { outline: 2px solid var(--brand-500); outline-offset: 2px; }
.s { position: absolute; width: 96px; height: 60px; box-sizing: border-box; border: 1.5px solid var(--gray-300); border-radius: 8px; background: #fff; display: flex; flex-direction: column; align-items: center; justify-content: center; cursor: move; transition: box-shadow .1s; }
.s:hover { border-color: var(--brand-200); }
.s .c { font-family: var(--font-num); font-weight: 600; font-size: 14px; color: var(--text-1); }
.s .ip { font-size: 11px; color: var(--text-3); max-width: 88px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.s.taken { background: var(--brand-50); }
.s.online::after { content: ""; position: absolute; top: 5px; right: 5px; width: 6px; height: 6px; border-radius: 50%; background: var(--ok); }
.s.spare { border-style: dashed; border-color: var(--warn); }
.s.broken { background: var(--danger-bg); border-color: var(--danger-border); }
.s.disabled { background: var(--gray-100); border-color: var(--gray-200); }
.s.disabled .c { color: var(--text-4); }
.s.sel { border-color: var(--brand-500); box-shadow: 0 0 0 3px var(--brand-100); }
.marquee { position: absolute; border: 1px solid var(--brand-500); background: rgba(51, 112, 255, .08); pointer-events: none; }
.zoom { position: absolute; right: 12px; bottom: 12px; display: flex; align-items: center; gap: 2px; padding: 3px; background: #fff; border: 1px solid var(--border); border-radius: 8px; box-shadow: var(--shadow-sm); }
.props { border-left: 1px solid var(--border); overflow: auto; }
.props .ph { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 12px 16px; font-weight: 600; font-size: 14px; border-bottom: 1px solid var(--border); }
.props .pb { display: flex; flex-direction: column; gap: 16px; padding: 16px; }
.tag-input { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; min-height: 34px; padding: 4px 8px; border: 1px solid var(--border-strong); border-radius: var(--radius-md); }
.tag-input input { flex: 1; min-width: 80px; border: 0; outline: none; font: inherit; font-size: 13px; }
.save-bar { position: sticky; bottom: 16px; margin-top: 16px; display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 20px; border-radius: 12px; background: #fff; border: 1px solid var(--border); box-shadow: var(--shadow-xl); z-index: 5; font-size: 14px; }
.save-bar .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--warn); }
.mini-grid { display: grid; gap: 3px; padding: 10px; border: 1px solid var(--border); border-radius: 8px; background: var(--bg-subtle); }
.mini-grid span { font-size: 10px; font-family: var(--font-num); text-align: center; background: #fff; border: 1px solid var(--gray-200); border-radius: 3px; padding: 2px 0; }
.mini-podium { grid-column: 1 / -1; height: 10px; border-radius: 3px; background: var(--gray-300); margin-bottom: 4px; }
</style>
