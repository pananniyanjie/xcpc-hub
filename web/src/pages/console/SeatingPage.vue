<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { NInputNumber, NModal, NSelect } from 'naive-ui'
import { Download, Hand, RefreshCw, Shuffle, Undo2, UserPlus, X } from 'lucide-vue-next'
import { downloadXlsx } from '@/app/ui/download'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import RoomMap from '@/components/RoomMap.vue'

/**
 * 05 §12 排座：
 * - 支持自动排座方案预览（空余机位分层随机均匀打散，不挤在末尾）与 10 分钟内一键撤销；
 * - 备用机数量与“机房与机位”中的 status='spare' 双向同步；
 * - 支持在“当前排座”下直接给单个未排座选手/队伍手动排座、单独换座/互换、移出机位或切换备用机状态。
 */
interface Seat {
  seat_id: string
  room_id: string
  room_name: string
  room_enabled?: boolean
  seat_code: string
  row_idx: number
  col_idx: number
  pos_x: number
  pos_y: number
  status: string
  team_id: string
  team_name: string
  organization: string
}
interface Entry {
  seat_id: string
  seat_code: string
  room_id: string
  row_idx: number
  col_idx: number
  pos_x: number
  pos_y: number
  team_id: string
  team_name: string
  org_key: string
  org_name: string
  is_star: boolean
  class_name?: string
  gender?: string
}
interface UnassignedTeam {
  team_id: string
  team_name: string
  organization: string
  class_name: string
  is_star: boolean
}

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const canAssign = computed(() => session.hasPerm('seat.assign'))
const canManual = computed(() => session.hasPerm('seat.assign') || session.hasPerm('seat.swap'))

const seats = ref<Seat[]>([])
const unassignedTeams = ref<UnassignedTeam[]>([])
const undoUntil = ref('')
const spareSyncedOnce = ref(false)

const rooms = computed(() => {
  const m = new Map<string, { id: string; name: string; normal: number; spare: number }>()
  for (const s of seats.value) {
    if (s.room_enabled === false) continue
    const r = m.get(s.room_id) || { id: s.room_id, name: s.room_name, normal: 0, spare: 0 }
    if (s.status === 'normal') r.normal++
    else if (s.status === 'spare') r.spare++
    m.set(s.room_id, r)
  }
  return [...m.values()].sort((a, b) => a.name.localeCompare(b.name, 'zh'))
})

/* ---------- 策略 ---------- */
const opt = reactive({
  strategy: 'disperse_school',
  rooms: [] as string[],
  spare: 0,
  star: 'mix',
  gap: 1,
  separateBy: ['school'] as string[],
})

async function load() {
  if (!cid.value) return
  const [seatList, unList] = await Promise.all([
    api.get<Seat[]>(base('/seats')).catch(() => []),
    api.get<UnassignedTeam[]>(base('/seats/unassigned')).catch(() => []),
  ])
  seats.value = seatList || []
  unassignedTeams.value = unList || []
  if (canAssign.value) {
    undoUntil.value = (await api.get<{ undo_expires_at: string }>(base('/seats/undo')).catch(() => ({ undo_expires_at: '' }))).undo_expires_at
  }
  if (!roomSel.value || !rooms.value.some((r) => r.id === roomSel.value)) {
    roomSel.value = rooms.value[0]?.id || ''
  }
  if (!opt.rooms.length) {
    opt.rooms = rooms.value.map((r) => r.id)
  } else {
    opt.rooms = opt.rooms.filter((id) => rooms.value.some((r) => r.id === id))
  }
  if (!spareSyncedOnce.value && rooms.value.length > 0) {
    opt.spare = rooms.value[0].spare
    spareSyncedOnce.value = true
  }
}

const SEPARATE = [{ v: 'school', t: '同校' }, { v: 'class', t: '同班' }, { v: 'gender', t: '同性别' }]
function toggleSep(v: string) {
  opt.separateBy = opt.separateBy.includes(v) ? opt.separateBy.filter((x) => x !== v) : [...opt.separateBy, v]
  if (!opt.separateBy.length) opt.separateBy = ['school']
}
const STRATEGIES = computed(() => [
  { v: 'disperse_school', t: '分散排座', d: `按平面图上的实际距离，让同校 / 同班 / 同性别的${terms.value.entry}相互隔开，空座随机均匀打散` },
  { v: 'order', t: '按编号顺序', d: `按${terms.value.entry}编号依次排，空余机位均匀打散` },
  { v: 'group_school', t: '按学校集中', d: `同校${terms.value.entry}坐在一起` },
])
function toggleRoom(id: string) {
  opt.rooms = opt.rooms.includes(id) ? opt.rooms.filter((x) => x !== id) : [...opt.rooms, id]
}

const capacity = computed(() =>
  rooms.value
    .filter((r) => opt.rooms.includes(r.id))
    .reduce((a, r) => a + Math.max(0, r.normal + r.spare - (opt.spare || 0)), 0),
)

const syncingSpare = ref(false)
async function syncSparesToRooms(silent = false) {
  if (!opt.rooms.length) return
  syncingSpare.value = true
  try {
    const res = await api.post<{ changed: number }>(base('/seats/sync-spares'), {
      room_ids: opt.rooms,
      spare_per_room: Number(opt.spare) || 0,
    })
    await load()
    await contest.refreshRooms()
    if (!silent) {
      toast.ok(`已同步备用机设置到机房平面图（每机房 ${opt.spare || 0} 台，更新 ${res.changed || 0} 个机位）`)
    }
  } catch (e: any) {
    if (!silent) toast.error(e?.message || '同步备用机失败')
  } finally {
    syncingSpare.value = false
  }
}

/* ---------- 方案 ---------- */
const plan = ref<{ id: string; entries: Entry[]; unassigned: number; existing: number; edited: boolean } | null>(null)
const busy = ref(false)
async function generate() {
  if (!opt.rooms.length) return toast.warn('请至少选择一个机房')
  busy.value = true
  try {
    await syncSparesToRooms(true)
    const r = await api.post<any>(base('/seats/plan'), {
      strategy: opt.strategy,
      room_ids: opt.rooms,
      spare_per_room: Number(opt.spare) || 0,
      star_placement: opt.star,
      gap: opt.gap,
      separate_by: opt.separateBy,
    })
    plan.value = { id: r.plan_id, entries: r.assignments || [], unassigned: r.stats?.unassigned_count || 0, existing: r.stats?.existing_count || 0, edited: false }
    swapMode.value = false
    picked.value = ''
    if (!plan.value.entries.length) toast.warn(`没有生成任何排座：请检查机房机位和线下${terms.value.entries}`)
    else if (plan.value.unassigned) toast.warn(`机位不足，还有 ${terms.value.entryCount(plan.value.unassigned)}没有机位`)
  } catch (e: any) {
    toast.error(e?.message || '生成方案失败')
  } finally {
    busy.value = false
  }
}

/* 当前显示：方案预览（有方案时）或现有排座 */
const roomSel = ref('')
interface Cell {
  seat_id: string
  seat_code: string
  row: number
  col: number
  pos_x: number
  pos_y: number
  status: string
  team_id: string
  team_name: string
  org: string
  star: boolean
}
const cells = computed<Cell[]>(() => {
  const byId = new Map((plan.value?.entries || []).map((e) => [e.seat_id, e]))
  return seats.value.filter((s) => s.room_id === roomSel.value).map((s) => {
    if (plan.value) {
      const e = byId.get(s.seat_id)
      return { seat_id: s.seat_id, seat_code: s.seat_code, row: s.row_idx, col: s.col_idx, pos_x: s.pos_x, pos_y: s.pos_y, status: s.status, team_id: e?.team_id || '', team_name: e?.team_name || '', org: e?.org_name || '', star: !!e?.is_star }
    }
    return { seat_id: s.seat_id, seat_code: s.seat_code, row: s.row_idx, col: s.col_idx, pos_x: s.pos_x, pos_y: s.pos_y, status: s.status, team_id: s.team_id, team_name: s.team_name, org: s.organization, star: false }
  })
})
const grid = computed(() => {
  const rs = cells.value.map((c) => c.row)
  const cs = cells.value.map((c) => c.col)
  const r0 = Math.min(...rs, 0)
  const c0 = Math.min(...cs, 0)
  return { r0, c0, rows: Math.max(...rs, 0) - r0 + 1, cols: Math.max(...cs, 0) - c0 + 1 }
})
const ORG_COLORS = ['#3370ff', '#12b76a', '#f79009', '#7a5af8', '#ee46bc', '#06aed4', '#f04438', '#669f2a', '#b54708', '#2e90fa', '#9e77ed', '#dd2590']
const orgColor = (org: string) => {
  let h = 0
  for (const ch of org || '?') h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return ORG_COLORS[h % ORG_COLORS.length]
}
const legend = computed(() => {
  const m = new Map<string, number>()
  for (const c of cells.value) if (c.team_id) m.set(c.org || '未填写学校', (m.get(c.org || '未填写学校') || 0) + 1)
  return [...m.entries()].sort((a, b) => b[1] - a[1])
})

const metrics = computed(() => {
  const list = plan.value?.entries || seats.value.filter((s) => s.team_id).map((s) => ({ room_id: s.room_id, pos_x: s.pos_x, pos_y: s.pos_y, org_key: s.organization } as any))
  const pitch = new Map<string, number>()
  const byRoom = new Map<string, Seat[]>()
  for (const s of seats.value) byRoom.set(s.room_id, [...(byRoom.get(s.room_id) || []), s])
  for (const [rid, ss] of byRoom) {
    const nn = ss
      .map((a) => Math.min(...ss.filter((b) => b !== a).map((b) => Math.hypot(a.pos_x - b.pos_x, a.pos_y - b.pos_y)).filter((d) => d > 0)))
      .filter(Number.isFinite)
      .sort((x, y) => x - y)
    pitch.set(rid, nn[Math.floor(nn.length / 2)] || 1)
  }
  let adj = 0
  let min = Infinity
  const byRoomOrg = new Map<string, Entry[]>()
  for (const e of list) {
    if (!e.org_key) continue
    const k = `${e.room_id}|${e.org_key}`
    byRoomOrg.set(k, [...(byRoomOrg.get(k) || []), e])
  }
  for (const g of byRoomOrg.values()) {
    const p = pitch.get(g[0].room_id) || 1
    for (let i = 0; i < g.length; i++) for (let j = i + 1; j < g.length; j++) {
      const d = Math.hypot(g[i].pos_x - g[j].pos_x, g[i].pos_y - g[j].pos_y) / p
      if (d < min) min = d
      if (d < 1.75) adj++
    }
  }
  return { adj, min: min === Infinity ? 0 : Math.round(min * 10) / 10, assigned: list.length }
})
const curRoomEls = computed(() => contest.rooms.find((r) => r.id === roomSel.value)?.vector_elements || [])
const hasCoords = computed(() => cells.value.some((c) => c.pos_x > 0 || c.pos_y > 0))

/* 手动调整：方案预览内调整 OR 当前排座实时拖动/点击互换 + 单独手动排座弹窗 */
const swapMode = ref(false)
const picked = ref('')
const dragFrom = ref('')

async function swapSeats(a: string, b: string) {
  if (a === b) return
  if (plan.value) {
    const ea = plan.value.entries.find((e) => e.seat_id === a)
    const eb = plan.value.entries.find((e) => e.seat_id === b)
    const sa = seats.value.find((s) => s.seat_id === a)
    const sb = seats.value.find((s) => s.seat_id === b)
    if (!sa || !sb || sb.status !== 'normal' || sa.status !== 'normal') return toast.warn('只能调整到正常机位')
    const move = (e: Entry, s: Seat) => Object.assign(e, { seat_id: s.seat_id, seat_code: s.seat_code, room_id: s.room_id, row_idx: s.row_idx, col_idx: s.col_idx, pos_x: s.pos_x, pos_y: s.pos_y })
    if (ea) move(ea, sb)
    if (eb) move(eb, sa)
    plan.value.edited = true
    return
  }
  if (!canManual.value) return
  const sa = seats.value.find((s) => s.seat_id === a)
  const sb = seats.value.find((s) => s.seat_id === b)
  if (!sa || !sb || ['broken', 'disabled'].includes(sa.status) || ['broken', 'disabled'].includes(sb.status)) {
    return toast.warn('不能移动到故障或停用机位')
  }
  try {
    await api.post(base('/seats/manual'), { action: 'swap', seat_a: a, seat_b: b })
    toast.ok(`已完成换座：${sa.seat_code} ↔ ${sb.seat_code}`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '换座失败')
  }
}

/* ---------- 单人/单队手动排座与换座弹窗 ---------- */
const manualModal = reactive({
  open: false,
  busy: false,
  seatId: '',
  teamId: '',
  swapTargetSeatId: '',
})

const selectedManualSeat = computed(() => seats.value.find((s) => s.seat_id === manualModal.seatId) || null)
const allTeamSeatMap = computed(() => {
  const m = new Map<string, Seat>()
  for (const s of seats.value) if (s.team_id) m.set(s.team_id, s)
  return m
})
const manualTeamOptions = computed(() => {
  const unOpts = unassignedTeams.value.map((t) => ({
    value: t.team_id,
    label: `[未排座] ${t.team_name}${t.organization ? ` · ${t.organization}` : ''}`,
  }))
  const seatedOpts = seats.value
    .filter((s) => s.team_id && s.seat_id !== manualModal.seatId)
    .map((s) => ({
      value: s.team_id,
      label: `[已排 ${s.seat_code}] ${s.team_name}${s.organization ? ` · ${s.organization}` : ''}`,
    }))
  return [...unOpts, ...seatedOpts]
})
const manualSeatOptions = computed(() =>
  seats.value
    .filter((s) => s.room_enabled !== false && !['broken', 'disabled'].includes(s.status))
    .map((s) => ({
      value: s.seat_id,
      label: `${s.room_name} · ${s.seat_code}${s.team_name ? `（当前：${s.team_name}）` : s.status === 'spare' ? '（备用机 · 空）' : '（空机位）'}`,
    })),
)

function openManualModal(opts?: { seatId?: string; teamId?: string }) {
  if (!canManual.value) return
  manualModal.seatId = opts?.seatId || seats.value.find((s) => s.room_id === roomSel.value && !s.team_id && s.status === 'normal')?.seat_id || seats.value[0]?.seat_id || ''
  manualModal.teamId = opts?.teamId || ''
  manualModal.swapTargetSeatId = ''
  manualModal.open = true
}

async function submitManualAssign() {
  if (!manualModal.seatId || !manualModal.teamId) {
    toast.warn(`请选择机位和${terms.value.entry}`)
    return
  }
  manualModal.busy = true
  try {
    const existingSeat = allTeamSeatMap.value.get(manualModal.teamId)
    const targetSeat = selectedManualSeat.value
    if (existingSeat && targetSeat?.team_id) {
      await api.post(base('/seats/manual'), { action: 'swap', seat_a: existingSeat.seat_id, seat_b: manualModal.seatId })
      toast.ok(`已将双方机位互换（${existingSeat.seat_code} ↔ ${targetSeat.seat_code}）`)
    } else {
      await api.post(base('/seats/manual'), { action: 'assign', team_id: manualModal.teamId, seat_id: manualModal.seatId })
      toast.ok(`已排入机位 ${targetSeat?.seat_code || ''}`)
    }
    manualModal.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '手动排座失败')
  } finally {
    manualModal.busy = false
  }
}

async function submitManualSwap() {
  if (!manualModal.seatId || !manualModal.swapTargetSeatId) {
    toast.warn('请选择要换往的目标机位')
    return
  }
  manualModal.busy = true
  try {
    await api.post(base('/seats/manual'), { action: 'swap', seat_a: manualModal.seatId, seat_b: manualModal.swapTargetSeatId })
    toast.ok('已完成手动换座')
    manualModal.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '换座失败')
  } finally {
    manualModal.busy = false
  }
}

async function submitManualUnassign() {
  const s = selectedManualSeat.value
  if (!s?.team_id) return
  if (!window.confirm(`确定将「${s.team_name}」从机位 ${s.seat_code} 移出吗？`)) return
  manualModal.busy = true
  try {
    await api.post(base('/seats/manual'), { action: 'unassign', seat_id: s.seat_id })
    toast.ok(`已清空机位 ${s.seat_code}`)
    manualModal.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '移出机位失败')
  } finally {
    manualModal.busy = false
  }
}

async function toggleSeatSpareInModal() {
  const s = selectedManualSeat.value
  if (!s) return
  const nextStatus = s.status === 'spare' ? 'normal' : 'spare'
  manualModal.busy = true
  try {
    await api.post(base('/seats/manual'), { action: 'set_status', seat_id: s.seat_id, status: nextStatus })
    toast.ok(nextStatus === 'spare' ? `已将 ${s.seat_code} 设为备用机` : `已将 ${s.seat_code} 恢复为正常机位`)
    await load()
    await contest.refreshRooms()
  } catch (e: any) {
    toast.error(e?.message || '修改状态失败')
  } finally {
    manualModal.busy = false
  }
}

function clickCell(c: Cell) {
  if (swapMode.value) {
    if (['broken', 'disabled'].includes(c.status)) return
    if (plan.value && c.status !== 'normal') return
    if (!picked.value) {
      if (!c.team_id) return
      picked.value = c.seat_id
      return
    }
    void swapSeats(picked.value, c.seat_id)
    picked.value = ''
    return
  }
  if (!plan.value && canManual.value && !['broken', 'disabled'].includes(c.status)) {
    openManualModal({ seatId: c.seat_id })
  }
}

function onDrop(c: Cell) {
  if (dragFrom.value) void swapSeats(dragFrom.value, c.seat_id)
  dragFrom.value = ''
}

/* 应用 / 撤销 */
const confirmApply = ref(false)
async function apply() {
  if (!plan.value) return
  busy.value = true
  try {
    const r = await api.post<{ applied_count: number; undo_expires_at: string }>(base(`/seats/plan/${encodeURIComponent(plan.value.id)}/apply`), {
      assignments: plan.value.entries.map((e) => ({ seat_id: e.seat_id, team_id: e.team_id })),
    })
    toast.ok(`已应用：${terms.value.entryCount(r.applied_count)}完成排座，已打印的桌签等物料需要重新打印`)
    undoUntil.value = r.undo_expires_at
    plan.value = null
    confirmApply.value = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '应用失败')
  } finally {
    busy.value = false
  }
}
const now = ref(Date.now())
const tick = setInterval(() => { now.value = Date.now() }, 1000)
onBeforeUnmount(() => clearInterval(tick))
const undoLeft = computed(() => (undoUntil.value ? Math.max(0, Math.floor((Date.parse(undoUntil.value) - now.value) / 1000)) : 0))
const confirmUndo = ref(false)
async function undo() {
  try {
    const r = await api.post<{ restored_count: number }>(base('/seats/undo'), {})
    toast.ok(`已撤销，恢复为之前的 ${r.restored_count} 条排座`)
    undoUntil.value = ''
    confirmUndo.value = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '撤销失败')
  }
}
const existingCount = computed(() => seats.value.filter((s) => s.team_id).length)
const SEAT_STATUS: Record<string, string> = { normal: '正常', spare: '备用', broken: '故障', disabled: '停用' }
function exportSeats() {
  const byId = new Map((plan.value?.entries || []).map((e) => [e.seat_id, e]))
  const rows = seats.value.map((s) => {
    const e = plan.value ? byId.get(s.seat_id) : null
    return [s.room_name, s.seat_code, SEAT_STATUS[s.status] || s.status, plan.value ? e?.team_name || '' : s.team_name, plan.value ? e?.org_name || '' : s.organization]
  })
  downloadXlsx(`${plan.value ? '排座方案预览' : '机位表'}-${contest.currentContest?.short_code || ''}`, ['机房', '机位', '机位状态', terms.value.entryName, '学校'], rows, { sheet: plan.value ? '排座方案预览' : '机位表', contestId: cid.value })
    .then(() => toast.ok(`已导出 ${rows.length} 个机位`))
    .catch((e: any) => toast.error(e?.message || '导出失败'))
}
watch(cid, () => { plan.value = null; opt.rooms = []; spareSyncedOnce.value = false; load() }, { immediate: true })
</script>

<template>
  <div class="page">
    <PageHeader title="排座" crumb="赛前准备">
      <template #actions>
        <button v-if="canManual && !plan" type="button" class="btn btn-primary" :disabled="!seats.length" @click="openManualModal()">
          <UserPlus :size="15" />手动排座 / 换座
        </button>
        <button type="button" class="btn" :disabled="!seats.length" @click="exportSeats"><Download :size="15" />{{ plan ? '导出方案' : '导出机位表' }}</button>
        <button v-if="undoLeft > 0 && canAssign" type="button" class="btn" @click="confirmUndo = true"><Undo2 :size="15" />撤销本次排座（{{ Math.floor(undoLeft / 60) }}:{{ String(undoLeft % 60).padStart(2, '0') }}）</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <div v-else-if="!rooms.length" class="card card-body text-center text-ink-3">还没有已启用的机房和机位，请先在“机房与机位”中配置并启用机房。</div>
    <div v-else class="seat-layout">
      <!-- 策略与未排座名单 -->
      <div class="flex flex-col gap-4">
        <div class="card">
          <div class="card-header"><h3>批量排座策略</h3></div>
          <div class="card-body form">
            <div class="field">
              <label>排座方式</label>
              <div class="flex flex-col gap-2">
                <label v-for="s in STRATEGIES" :key="s.v" class="radio-card" :class="{ on: opt.strategy === s.v }">
                  <input v-model="opt.strategy" type="radio" :value="s.v" />
                  <div><b>{{ s.t }}</b><small>{{ s.d }}</small></div>
                </label>
              </div>
            </div>
            <div v-if="opt.strategy === 'disperse_school'" class="field">
              <label>分散条件</label>
              <div class="flex flex-wrap gap-1.5">
                <button v-for="o in SEPARATE" :key="o.v" type="button" class="room-chip" :class="{ on: opt.separateBy.includes(o.v) }" @click="toggleSep(o.v)">{{ o.t }}</button>
              </div>
              <div class="mt-2 flex items-center gap-2 text-[13px]">至少隔开
                <NInputNumber class="w-[90px]!" v-model:value="opt.gap" :min="1" :max="3" size="small" />个机位</div>
              <span class="hint">空余机位自动分层随机散开，不会堆积在末尾</span>
            </div>
            <div class="field">
              <label>机房范围</label>
              <div class="flex flex-wrap gap-1.5">
                <button v-for="r in rooms" :key="r.id" type="button" class="room-chip" :class="{ on: opt.rooms.includes(r.id) }" @click="toggleRoom(r.id)">
                  {{ r.name }}<small>正常{{ r.normal }}<template v-if="r.spare">·备{{ r.spare }}</template></small>
                </button>
              </div>
            </div>
            <div class="field">
              <label>保留备用机（与机房平面图同步）</label>
              <div class="flex items-center gap-2 flex-wrap">
                <span class="text-[13px] text-ink-3">每机房</span>
                <NInputNumber class="w-[96px]!" v-model:value="opt.spare" :min="0" :max="50" size="small" />
                <span class="text-[13px] text-ink-3">台</span>
                <button v-if="canAssign" type="button" class="btn btn-sm" :disabled="syncingSpare || !opt.rooms.length" @click="syncSparesToRooms(false)">
                  {{ syncingSpare ? '同步中…' : '同步到机房' }}
                </button>
              </div>
              <span class="hint">与“机房与机位”中的备用机状态双向同步；可用排座容量 {{ capacity }} 个机位</span>
            </div>
            <div class="field">
              <label>{{ terms.starTag }}安排</label>
              <div class="flex gap-4 text-[13px]">
                <label class="flex items-center gap-1.5"><input v-model="opt.star" type="radio" value="mix" />混排</label>
                <label class="flex items-center gap-1.5"><input v-model="opt.star" type="radio" value="separate" />单独区域</label>
              </div>
              <span v-if="opt.star === 'separate'" class="hint">{{ terms.starTag }}排在所选机房的最后几个机位</span>
            </div>
            <button v-if="canAssign" type="button" class="btn btn-primary w-full justify-center" :disabled="busy || !opt.rooms.length" @click="generate"><Shuffle :size="15" />{{ plan ? '重新生成' : '生成方案' }}</button>
          </div>
        </div>

        <!-- 待手动排座列表 -->
        <div v-if="!plan && unassignedTeams.length" class="card">
          <div class="card-header">
            <h3>未排座{{ terms.entries }}</h3>
            <span class="tag tag-warn">{{ unassignedTeams.length }}</span>
          </div>
          <div class="card-body max-h-[260px] overflow-y-auto flex flex-col gap-1.5 p-3!">
            <div v-for="u in unassignedTeams" :key="u.team_id" class="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border border-line text-[13px]">
              <div class="min-w-0">
                <div class="font-medium truncate">{{ u.team_name }}</div>
                <div class="text-xs text-ink-3 truncate">{{ u.organization || u.class_name || '参赛单位' }}</div>
              </div>
              <button v-if="canManual" type="button" class="btn btn-sm shrink-0" @click="openManualModal({ teamId: u.team_id })">排座</button>
            </div>
          </div>
        </div>
      </div>

      <!-- 预览 / 当前排座 -->
      <div class="card min-w-0">
        <div class="card-header">
          <h3>{{ plan ? '方案预览' : '当前排座' }}</h3>
          <span v-if="plan" class="tag tag-warn">未生效{{ plan.edited ? ' · 已手动调整' : '' }}</span>
          <span v-else-if="canManual" class="text-xs text-ink-3">点击任意机位可单独分配、换座或设为备用机</span>
          <div class="ml-auto flex flex-wrap gap-1">
            <button v-for="r in rooms" :key="r.id" type="button" class="room-tab" :class="{ on: roomSel === r.id }" @click="roomSel = r.id">{{ r.name }}</button>
          </div>
        </div>
        <div class="card-body">
          <RoomMap v-if="hasCoords" :seats="cells" :elements="curRoomEls" :key-of="(c: Cell) => c.seat_id" :max-scale="1.15" interactive>
            <template #default="{ seat: c }">
              <div
                class="seat map"
                :class="{
                  empty: !c.team_id && c.status === 'normal',
                  spare: !c.team_id && c.status === 'spare',
                  off: c.status === 'broken' || c.status === 'disabled',
                  picked: picked === c.seat_id,
                  swappable: swapMode || (!plan && canManual),
                  star: c.star,
                }"
                :style="c.team_id ? { background: orgColor(c.org), borderColor: orgColor(c.org) } : {}"
                :title="c.team_id ? `${c.seat_code} · ${c.team_name}${c.org ? `（${c.org}）` : ''}（点击管理机位）` : `${c.seat_code} · ${c.status === 'normal' ? '空机位（点击手动排座）' : c.status === 'spare' ? '备用机（点击管理）' : '不可用'}`"
                :draggable="Boolean(c.team_id && !['broken', 'disabled'].includes(c.status) && (plan || canManual))"
                @dragstart="dragFrom = c.seat_id" @dragover.prevent @drop="onDrop(c)" @click="clickCell(c)"
              >
                <b>{{ c.seat_code }}</b>
                <small>{{ c.team_id ? c.team_name || c.org : c.status === 'spare' ? '备用机' : '' }}</small>
              </div>
            </template>
          </RoomMap>
          <div v-if="!hasCoords" class="podium">讲台</div>
          <div v-if="!hasCoords" class="seat-grid" :style="{ gridTemplateColumns: `repeat(${grid.cols}, minmax(34px, 1fr))` }">
            <div
              v-for="c in cells" :key="c.seat_id" class="seat"
              :class="{
                empty: !c.team_id && c.status === 'normal',
                spare: !c.team_id && c.status === 'spare',
                off: c.status === 'broken' || c.status === 'disabled',
                picked: picked === c.seat_id,
                swappable: swapMode || (!plan && canManual),
                star: c.star,
              }"
              :style="{ gridRow: c.row - grid.r0 + 1, gridColumn: c.col - grid.c0 + 1, ...(c.team_id ? { background: orgColor(c.org), borderColor: orgColor(c.org) } : {}) }"
              :title="c.team_id ? `${c.seat_code} · ${c.team_name}` : `${c.seat_code} · ${c.status === 'spare' ? '备用机' : '空'}`"
              :draggable="Boolean(c.team_id && !['broken', 'disabled'].includes(c.status) && (plan || canManual))"
              @dragstart="dragFrom = c.seat_id" @dragover.prevent @drop="onDrop(c)" @click="clickCell(c)"
            >
              <span>{{ c.seat_code.split('-').pop() }}</span>
            </div>
          </div>

          <div v-if="legend.length" class="mt-4 flex flex-wrap gap-x-4 gap-y-1.5 text-xs text-ink-2">
            <span v-for="[org, n] in legend.slice(0, 16)" :key="org" class="flex items-center gap-1.5"><i class="dot" :style="{ background: orgColor(org) }" />{{ org }} {{ n }}</span>
            <span v-if="legend.length > 16" class="text-ink-3">等 {{ legend.length }} 所学校</span>
          </div>
          <div class="mt-4 flex flex-wrap items-center gap-x-6 gap-y-2 border-t border-line pt-3 text-[13px]">
            <span>已排 <b class="num">{{ metrics.assigned }}</b> 队</span>
            <span v-if="!plan && unassignedTeams.length" class="text-warn">待排 <b class="num">{{ unassignedTeams.length }}</b> 队</span>
            <span v-if="plan?.unassigned" class="text-danger">未排 <b class="num">{{ plan.unassigned }}</b> 队（机位不足）</span>
            <span>同校相邻 <b class="num" :class="{ 'text-danger': metrics.adj }">{{ metrics.adj }}</b> 对</span>
            <span title="1 = 紧挨着，2 = 中间隔一个机位">最小同校间距 <b class="num">{{ metrics.min || '—' }}</b>{{ metrics.min ? ' 个机位' : '' }}</span>
          </div>

          <div v-if="plan && canAssign" class="mt-4 flex flex-wrap items-center gap-2">
            <button type="button" class="btn" :disabled="busy" @click="generate"><RefreshCw :size="15" />重新生成</button>
            <button type="button" class="btn" :class="{ 'seg-on': swapMode }" @click="swapMode = !swapMode; picked = ''"><Hand :size="15" />{{ swapMode ? '完成调整' : '手动调整预览' }}</button>
            <span v-if="swapMode" class="text-xs text-ink-3">拖动{{ terms.entry }}到另一个机位互换，或依次点击两个机位</span>
            <button type="button" class="btn" :disabled="busy" @click="plan = null; swapMode = false; picked = ''">退出预览</button>
            <button type="button" class="btn btn-primary ml-auto" :disabled="busy || !plan.entries.length" @click="confirmApply = true">应用方案</button>
          </div>
          <div v-else-if="!plan && canManual" class="mt-4 flex flex-wrap items-center gap-2">
            <button type="button" class="btn" :class="{ 'seg-on': swapMode }" @click="swapMode = !swapMode; picked = ''">
              <Hand :size="15" />{{ swapMode ? '退出快速点选换座' : '快速点选两机位互换' }}
            </button>
            <button type="button" class="btn" @click="openManualModal()"><UserPlus :size="15" />指定{{ terms.entry }}排座 / 换座</button>
            <span class="text-xs text-ink-3">支持直接拖拽机位互换，或点击单个机位精准指派、换座、移出机位。</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 单人/单队手动排座与换座弹窗 -->
    <NModal v-model:show="manualModal.open" :mask-closable="!manualModal.busy">
      <div class="modal-box">
        <div class="modal-head">
          <div>
            <h3>手动排座与换座</h3>
            <p>单独给指定{{ terms.entry }}分配机位、调整互换或释放机位，立即生效并通知在线考试机。</p>
          </div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="manualModal.open = false"><X :size="16" /></button>
        </div>
        <div class="modal-body flex flex-col gap-4">
          <div class="field">
            <label>目标机位</label>
            <NSelect v-model:value="manualModal.seatId" filterable :options="manualSeatOptions" placeholder="搜索或选择机位号" />
          </div>

          <template v-if="selectedManualSeat?.team_id">
            <div class="p-3 rounded-lg bg-subtle border border-line text-[13px] flex items-center justify-between gap-3">
              <div>
                <div class="font-semibold">当前占用：{{ selectedManualSeat.team_name }}</div>
                <div class="text-xs text-ink-3 mt-0.5">{{ selectedManualSeat.organization || '参赛单位' }} · 机位 {{ selectedManualSeat.seat_code }}</div>
              </div>
              <button type="button" class="btn btn-danger-ghost btn-sm" :disabled="manualModal.busy" @click="submitManualUnassign">移出该机位</button>
            </div>
            <div class="field">
              <label>将其换往其他机位（若目标机位有人则自动互换）</label>
              <div class="flex gap-2">
                <NSelect class="flex-1" v-model:value="manualModal.swapTargetSeatId" filterable :options="manualSeatOptions.filter((o) => o.value !== manualModal.seatId)" placeholder="选择要换往的空机位或互换机位" />
                <button type="button" class="btn btn-primary shrink-0" :disabled="manualModal.busy || !manualModal.swapTargetSeatId" @click="submitManualSwap">执行换座</button>
              </div>
            </div>
          </template>

          <div class="field">
            <label>{{ selectedManualSeat?.team_id ? `改派其他${terms.entry}到此机位` : `选择要排入此机位的${terms.entry}` }}</label>
            <NSelect v-model:value="manualModal.teamId" filterable clearable :options="manualTeamOptions" :placeholder="`搜索未排座或已排座的${terms.entry}`" />
          </div>

          <div v-if="selectedManualSeat && !selectedManualSeat.team_id" class="flex items-center justify-between text-[13px] pt-1 border-t border-line">
            <span class="text-ink-3">当前机位状态：<b>{{ SEAT_STATUS[selectedManualSeat.status] || selectedManualSeat.status }}</b></span>
            <button type="button" class="btn btn-sm" :disabled="manualModal.busy" @click="toggleSeatSpareInModal">
              {{ selectedManualSeat.status === 'spare' ? '恢复为正常机位' : '设为备用机' }}
            </button>
          </div>
        </div>
        <div class="modal-foot">
          <div class="right">
            <button type="button" class="btn" :disabled="manualModal.busy" @click="manualModal.open = false">取消</button>
            <button type="button" class="btn btn-primary" :disabled="manualModal.busy || !manualModal.seatId || !manualModal.teamId" @click="submitManualAssign">
              {{ manualModal.busy ? '处理中…' : '确认排入该机位' }}
            </button>
          </div>
        </div>
      </div>
    </NModal>

    <NModal v-model:show="confirmApply">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>应用排座方案？</h3><p>将覆盖现有 {{ existingCount }} 个排座，为 {{ terms.entryCount(plan?.entries.length ?? 0) }}分配机位。已打印的桌签、门口名单需要重新打印。应用后 10 分钟内可撤销。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="confirmApply = false">取消</button><button type="button" class="btn btn-primary" :disabled="busy" @click="apply">应用方案</button></div></div>
      </div>
    </NModal>
    <NModal v-model:show="confirmUndo">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>撤销本次排座？</h3><p>恢复为应用方案之前的排座。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="confirmUndo = false">取消</button><button type="button" class="btn btn-danger" @click="undo">撤销排座</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.seat-layout { display: grid; grid-template-columns: 320px minmax(0, 1fr); gap: 16px; align-items: start; }
@media (max-width: 1000px) { .seat-layout { grid-template-columns: 1fr; } }
.radio-card { display: flex; align-items: flex-start; gap: 8px; padding: 8px 10px; border: 1px solid var(--border); border-radius: 8px; cursor: pointer; }
.radio-card input { margin-top: 3px; }
.radio-card b { display: block; font-size: 13px; font-weight: 500; }
.radio-card small { font-size: 12px; color: var(--text-3); }
.radio-card.on { border-color: var(--brand-500); background: var(--brand-50); }
.room-chip { display: inline-flex; align-items: center; gap: 4px; height: 28px; padding: 0 10px; border-radius: 14px; border: 1px solid var(--border); background: var(--bg-surface); font-size: 13px; cursor: pointer; color: var(--text-2); }
.room-chip small { color: var(--text-4); font-family: var(--font-num); }
.room-chip.on { border-color: var(--brand-500); background: var(--brand-50); color: var(--brand-700); }
.room-tab { height: 26px; padding: 0 10px; border-radius: 6px; border: 0; background: transparent; font-size: 13px; color: var(--text-2); cursor: pointer; }
.room-tab.on { background: var(--brand-50); color: var(--brand-700); font-weight: 500; }
.podium { width: 40%; margin: 0 auto 14px; text-align: center; font-size: 12px; color: var(--text-3); background: var(--gray-100); border-radius: 6px; padding: 4px 0; }
.seat-grid { display: grid; gap: 6px; overflow-x: auto; padding-bottom: 4px; }
.seat { aspect-ratio: 1; min-width: 34px; border-radius: 6px; border: 1px solid; display: grid; place-items: center; font-size: 11px; font-family: var(--font-num); color: #fff; user-select: none; position: relative; }
.seat.empty { background: var(--bg-surface); border-color: var(--border-strong); color: var(--text-3); border-style: dashed; }
.seat.spare { background: #fffbeb; border-color: #f59e0b; color: #b45309; border-style: dashed; }
.seat.off { background: var(--gray-100); border-color: var(--border); color: var(--text-4); border-style: solid; }
.seat.swappable:not(.off) { cursor: pointer; }
.seat.picked { outline: 3px solid var(--text-1); outline-offset: 1px; }
.seat.map { width: 100%; height: 100%; aspect-ratio: auto; box-sizing: border-box; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px; padding: 0 4px; font-size: 13.5px; }
.seat.map small { font-size: 11px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; opacity: .92; font-family: var(--font-sans); }
.seat.star::after { content: "★"; position: absolute; top: -2px; right: 1px; font-size: 9px; }
.seg-on { border-color: var(--brand-500); color: var(--brand-600); background: var(--brand-50); }
.dot { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
</style>
