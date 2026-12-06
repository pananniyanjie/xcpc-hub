<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { NInputNumber, NModal } from 'naive-ui'
import { Download, Hand, RefreshCw, Shuffle, Undo2 } from 'lucide-vue-next'
import { downloadXlsx } from '@/app/ui/download'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import RoomMap from '@/components/RoomMap.vue'

/**
 * 05 §12 排座。生成方案不会立即生效：先预览（可拖动互换），再“应用方案”（覆盖现有排座），应用后 10 分钟内可撤销。
 * 只排“线下参赛”的队伍；机位状态为“正常”的才参与（备用机、故障机不分配）。
 */
interface Seat { seat_id: string; room_id: string; room_name: string; seat_code: string; row_idx: number; col_idx: number; pos_x: number; pos_y: number; status: string; team_id: string; team_name: string; organization: string }
interface Entry { seat_id: string; seat_code: string; room_id: string; row_idx: number; col_idx: number; pos_x: number; pos_y: number; team_id: string; team_name: string; org_key: string; org_name: string; is_star: boolean; class_name?: string; gender?: string }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const canAssign = computed(() => session.hasPerm('seat.assign'))

const seats = ref<Seat[]>([])
const undoUntil = ref('')
async function load() {
  if (!cid.value) return
  seats.value = (await api.get<Seat[]>(base('/seats')).catch(() => [])) || []
  if (canAssign.value) undoUntil.value = (await api.get<{ undo_expires_at: string }>(base('/seats/undo')).catch(() => ({ undo_expires_at: '' }))).undo_expires_at
  if (!roomSel.value || !rooms.value.some((r) => r.id === roomSel.value)) roomSel.value = rooms.value[0]?.id || ''
  if (!opt.rooms.length) opt.rooms = rooms.value.map((r) => r.id)
}

const rooms = computed(() => {
  const m = new Map<string, { id: string; name: string; normal: number }>()
  for (const s of seats.value) {
    const r = m.get(s.room_id) || { id: s.room_id, name: s.room_name, normal: 0 }
    if (s.status === 'normal') r.normal++
    m.set(s.room_id, r)
  }
  return [...m.values()].sort((a, b) => a.name.localeCompare(b.name, 'zh'))
})

/* ---------- 策略 ---------- */
const opt = reactive({ strategy: 'disperse_school', rooms: [] as string[], spare: 2, star: 'mix', gap: 1, separateBy: ['school'] as string[] })
const SEPARATE = [{ v: 'school', t: '同校' }, { v: 'class', t: '同班' }, { v: 'gender', t: '同性别' }]
function toggleSep(v: string) {
  opt.separateBy = opt.separateBy.includes(v) ? opt.separateBy.filter((x) => x !== v) : [...opt.separateBy, v]
  if (!opt.separateBy.length) opt.separateBy = ['school']
}
const STRATEGIES = computed(() => [
  { v: 'disperse_school', t: '分散排座', d: `按平面图上的实际距离，让同校 / 同班 / 同性别的${terms.value.entry}相互隔开` },
  { v: 'order', t: '按编号顺序', d: `按${terms.value.entry}编号依次排` },
  { v: 'group_school', t: '按学校集中', d: `同校${terms.value.entry}坐在一起` },
])
function toggleRoom(id: string) {
  opt.rooms = opt.rooms.includes(id) ? opt.rooms.filter((x) => x !== id) : [...opt.rooms, id]
}
const capacity = computed(() => rooms.value.filter((r) => opt.rooms.includes(r.id)).reduce((a, r) => a + Math.max(0, r.normal - opt.spare), 0))

/* ---------- 方案 ---------- */
const plan = ref<{ id: string; entries: Entry[]; unassigned: number; existing: number; edited: boolean } | null>(null)
const busy = ref(false)
async function generate() {
  if (!opt.rooms.length) return toast.warn('请至少选择一个机房')
  busy.value = true
  try {
    const r = await api.post<any>(base('/seats/plan'), { strategy: opt.strategy, room_ids: opt.rooms, spare_per_room: opt.spare, star_placement: opt.star, gap: opt.gap, separate_by: opt.separateBy })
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
interface Cell { seat_id: string; seat_code: string; row: number; col: number; pos_x: number; pos_y: number; status: string; team_id: string; team_name: string; org: string; star: boolean }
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

/** 同校相邻对数（含斜对角）、最小同校间距：按平面图坐标计算，单位为机位，与服务端口径一致 */
const metrics = computed(() => {
  const list = plan.value?.entries || seats.value.filter((s) => s.team_id).map((s) => ({ room_id: s.room_id, pos_x: s.pos_x, pos_y: s.pos_y, org_key: s.organization } as any))
  // 每个机房的“1 个机位”= 机位最近邻距离的中位数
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

/* 手动调整：拖动或依次点击两个机位互换 */
const swapMode = ref(false)
const picked = ref('')
const dragFrom = ref('')
function swap(a: string, b: string) {
  if (!plan.value || a === b) return
  const ea = plan.value.entries.find((e) => e.seat_id === a)
  const eb = plan.value.entries.find((e) => e.seat_id === b)
  const sa = seats.value.find((s) => s.seat_id === a)
  const sb = seats.value.find((s) => s.seat_id === b)
  if (!sa || !sb || sb.status !== 'normal' || sa.status !== 'normal') return toast.warn('只能调整到正常机位')
  const move = (e: Entry, s: Seat) => Object.assign(e, { seat_id: s.seat_id, seat_code: s.seat_code, room_id: s.room_id, row_idx: s.row_idx, col_idx: s.col_idx, pos_x: s.pos_x, pos_y: s.pos_y })
  if (ea) move(ea, sb)
  if (eb) move(eb, sa)
  plan.value.edited = true
}
function clickCell(c: Cell) {
  if (!plan.value || !swapMode.value || c.status !== 'normal') return
  if (!picked.value) {
    if (!c.team_id) return
    picked.value = c.seat_id
    return
  }
  swap(picked.value, c.seat_id)
  picked.value = ''
}
function onDrop(c: Cell) {
  if (dragFrom.value) swap(dragFrom.value, c.seat_id)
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
/** 导出机位表：有方案预览时导出预览，否则导出当前排座 */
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
// 放在最后：immediate 回调会立即访问上面声明的 plan / opt（放在前面会触发暂时性死区错误，页面始终显示“没有机房”）
watch(cid, () => { plan.value = null; opt.rooms = []; load() }, { immediate: true })
</script>

<template>
  <div class="page">
    <PageHeader title="排座" crumb="赛前准备">
      <template #actions>
        <button type="button" class="btn" :disabled="!seats.length" @click="exportSeats"><Download :size="15" />{{ plan ? '导出方案' : '导出机位表' }}</button>
        <button v-if="undoLeft > 0 && canAssign" type="button" class="btn" @click="confirmUndo = true"><Undo2 :size="15" />撤销本次排座（{{ Math.floor(undoLeft / 60) }}:{{ String(undoLeft % 60).padStart(2, '0') }}）</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <div v-else-if="!rooms.length" class="card card-body text-center text-ink-3">还没有机房和机位，请先在“机房与机位”中配置。</div>
    <div v-else class="seat-layout">
      <!-- 策略 -->
      <div class="card">
        <div class="card-header"><h3>策略</h3></div>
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
            <span class="hint">优先保证同校；机位紧张时会尽量减少相邻，生成后看下方“同校相邻”统计</span>
          </div>
          <div class="field">
            <label>机房范围</label>
            <div class="flex flex-wrap gap-1.5">
              <button v-for="r in rooms" :key="r.id" type="button" class="room-chip" :class="{ on: opt.rooms.includes(r.id) }" @click="toggleRoom(r.id)">{{ r.name }}<small>{{ r.normal }}</small></button>
            </div>
          </div>
          <div class="field">
            <label>保留备用机</label>
            <div class="flex items-center gap-2"><span class="text-[13px] text-ink-3">每机房</span><NInputNumber class="w-[110px]!" v-model:value="opt.spare" :min="0" :max="50" size="small" /><span class="text-[13px] text-ink-3">台</span></div>
            <span class="hint">每个机房末尾的机位留空备用；可用 {{ capacity }} 个机位</span>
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

      <!-- 预览 -->
      <div class="card min-w-0">
        <div class="card-header">
          <h3>{{ plan ? '方案预览' : '当前排座' }}</h3>
          <span v-if="plan" class="tag tag-warn">未生效{{ plan.edited ? ' · 已手动调整' : '' }}</span>
          <div class="ml-auto flex flex-wrap gap-1">
            <button v-for="r in rooms" :key="r.id" type="button" class="room-tab" :class="{ on: roomSel === r.id }" @click="roomSel = r.id">{{ r.name }}</button>
          </div>
        </div>
        <div class="card-body">
          <RoomMap v-if="hasCoords" :seats="cells" :elements="curRoomEls" :key-of="(c: Cell) => c.seat_id" :max-scale="1">
            <template #default="{ seat: c }">
              <div
                class="seat map"
                :class="{ empty: !c.team_id, off: c.status !== 'normal', picked: picked === c.seat_id, swappable: plan && swapMode, star: c.star }"
                :style="c.team_id ? { background: orgColor(c.org), borderColor: orgColor(c.org) } : {}"
                :title="c.team_id ? `${c.seat_code} · ${c.team_name}${c.org ? `（${c.org}）` : ''}${c.star ? ' · 打星' : ''}` : `${c.seat_code} · ${c.status === 'normal' ? '空' : c.status === 'spare' ? '备用机' : '不可用'}`"
                :draggable="!!(plan && c.team_id && c.status === 'normal')"
                @dragstart="dragFrom = c.seat_id" @dragover.prevent @drop="onDrop(c)" @click="clickCell(c)"
              >
                <b>{{ c.seat_code }}</b><small>{{ c.team_id ? c.org || c.team_name : '' }}</small>
              </div>
            </template>
          </RoomMap>
          <div v-if="!hasCoords" class="podium">讲台</div>
          <div v-if="!hasCoords" class="seat-grid" :style="{ gridTemplateColumns: `repeat(${grid.cols}, minmax(34px, 1fr))` }">
            <div
              v-for="c in cells" :key="c.seat_id" class="seat"
              :class="{ empty: !c.team_id, off: c.status !== 'normal', picked: picked === c.seat_id, swappable: plan && swapMode, star: c.star }"
              :style="{ gridRow: c.row - grid.r0 + 1, gridColumn: c.col - grid.c0 + 1, ...(c.team_id ? { background: orgColor(c.org), borderColor: orgColor(c.org) } : {}) }"
              :title="c.team_id ? `${c.seat_code} · ${c.team_name}${c.org ? `（${c.org}）` : ''}${c.star ? ' · 打星' : ''}` : `${c.seat_code} · ${c.status === 'normal' ? '空' : c.status === 'spare' ? '备用机' : '不可用'}`"
              :draggable="!!(plan && c.team_id && c.status === 'normal')"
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
            <span v-if="plan?.unassigned" class="text-danger">未排 <b class="num">{{ plan.unassigned }}</b> 队（机位不足）</span>
            <span>同校相邻 <b class="num" :class="{ 'text-danger': metrics.adj }">{{ metrics.adj }}</b> 对</span>
            <span title="1 = 紧挨着，2 = 中间隔一个机位">最小同校间距 <b class="num">{{ metrics.min || '—' }}</b>{{ metrics.min ? ' 个机位' : '' }}</span>
          </div>
          <div v-if="plan && canAssign" class="mt-4 flex flex-wrap items-center gap-2">
            <button type="button" class="btn" :disabled="busy" @click="generate"><RefreshCw :size="15" />重新生成</button>
            <button type="button" class="btn" :class="{ 'seg-on': swapMode }" @click="swapMode = !swapMode; picked = ''"><Hand :size="15" />{{ swapMode ? '完成调整' : '手动调整' }}</button>
            <span v-if="swapMode" class="text-xs text-ink-3">拖动{{ terms.entry }}到另一个机位互换，或依次点击两个机位</span>
            <button type="button" class="btn btn-primary ml-auto" :disabled="busy || !plan.entries.length" @click="confirmApply = true">应用方案</button>
          </div>
          <div v-else-if="!plan" class="mt-3 text-xs text-ink-3">左侧生成方案后在这里预览；预览不会影响现有排座。</div>
        </div>
      </div>
    </div>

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
.seat-layout { display: grid; grid-template-columns: 300px minmax(0, 1fr); gap: 16px; align-items: start; }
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
.seat.off { background: var(--gray-100); border-color: var(--border); color: var(--text-4); border-style: solid; }
.seat.swappable:not(.off) { cursor: grab; }
.seat.picked { outline: 3px solid var(--text-1); outline-offset: 1px; }
.seat.map { width: 100%; height: 100%; aspect-ratio: auto; box-sizing: border-box; display: flex; flex-direction: column; gap: 2px; padding: 0 4px; font-size: 14px; }
.seat.map small { font-size: 11px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; opacity: .9; font-family: var(--font-sans); }
.seat.star::after { content: "★"; position: absolute; top: -2px; right: 1px; font-size: 9px; }
.seg-on { border-color: var(--brand-500); color: var(--brand-600); background: var(--brand-50); }
.dot { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
</style>
