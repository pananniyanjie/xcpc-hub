<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { NModal } from 'naive-ui'
import { Video, MessageSquare, Camera, Lock, ArrowLeftRight, BellOff } from 'lucide-vue-next'
import { STAGE_LABELS } from '@/app/i18n/enums'
import { useVideoDockStore } from '@/app/stores/videoDock'
import BulkBar from './BulkBar.vue'
import FilterChips from './FilterChips.vue'

export interface SeatWallItem {
  seat_id: string
  seat_code?: string
  room_id?: string
  row?: number
  col?: number
  state: 'normal' | 'warn' | 'danger' | 'offline' | 'empty' | 'spare'
  seat_type?: 'normal' | 'spare' | 'broken'
  team_id?: string
  team_name?: string
  org_name?: string
  exam_stage?: string
  alert_count?: number
  critical_count?: number
  ticket_open?: boolean
  online?: boolean
  cpu_pct?: number
  mem_pct?: number
  last_seen?: string
  last_event?: string
  client_id?: string
}

const props = defineProps<{
  seats: SeatWallItem[]
  cols?: number
  compact?: boolean
}>()

const emit = defineEmits<{
  (e: 'inspect', seat: SeatWallItem): void
  (e: 'command', payload: { seats: SeatWallItem[]; presetAction?: string }): void
  (e: 'swap-spare', payload: { fromSeat: SeatWallItem; toSpareSeat: SeatWallItem }): void
}>()

const videoDock = useVideoDockStore()

const statusFilter = ref('all')
const selectedIds = ref<string[]>([])
const lastClickedIndex = ref<number>(-1)
const muteBlinkUntil = ref<number>(0)
const nowTick = ref<number>(Date.now())

// Hover popover (300ms delay per Doc 06 §2.2)
const hoveredSeat = ref<SeatWallItem | null>(null)
const hoverPos = ref({ x: 0, y: 0 })
let hoverTimer: ReturnType<typeof setTimeout> | null = null

// Context menu
const ctxSeat = ref<SeatWallItem | null>(null)
const ctxPos = ref({ x: 0, y: 0 })

// Hot-swap spare modal (Doc 09 §9)
const showSwapModal = ref(false)
const swapSource = ref<SeatWallItem | null>(null)
const pickedSpareId = ref('')

// Marquee drag selection
const wallRef = ref<HTMLElement | null>(null)
const dragging = ref(false)
const dragBox = ref({ x1: 0, y1: 0, x2: 0, y2: 0 })

let tickInterval: ReturnType<typeof setInterval> | null = null

const blinkMuted = computed(() => muteBlinkUntil.value > nowTick.value)

const chipOptions = computed(() => {
  const all = props.seats || []
  return [
    { value: 'all', label: '全部机位', count: all.length },
    { value: 'danger', label: '高危', count: all.filter((s) => s.state === 'danger').length, tone: 'danger' as const },
    { value: 'warn', label: '可疑 / 求助', count: all.filter((s) => s.state === 'warn' || s.ticket_open).length, tone: 'warn' as const },
    { value: 'offline', label: '离线', count: all.filter((s) => s.state === 'offline').length },
    { value: 'normal', label: '正常', count: all.filter((s) => s.state === 'normal').length, tone: 'ok' as const },
    { value: 'spare', label: '备用机', count: all.filter((s) => s.state === 'spare' || s.seat_type === 'spare').length },
  ]
})

const filteredSeats = computed(() => {
  const list = props.seats || []
  if (statusFilter.value === 'all') return list
  if (statusFilter.value === 'warn') return list.filter((s) => s.state === 'warn' || s.ticket_open)
  if (statusFilter.value === 'spare') return list.filter((s) => s.state === 'spare' || s.seat_type === 'spare')
  return list.filter((s) => s.state === statusFilter.value)
})

const spareCandidates = computed(() =>
  (props.seats || []).filter((s) => (s.state === 'spare' || s.seat_type === 'spare') && !s.team_id)
)

const selectedSeats = computed(() => (props.seats || []).filter((s) => selectedIds.value.includes(s.seat_id)))

function stateText(s: SeatWallItem): string {
  if (s.state === 'danger') return '高危告警'
  if (s.state === 'warn') return '可疑关注'
  if (s.state === 'offline') return '连接离线'
  if (s.state === 'spare' || s.seat_type === 'spare') return '备用空闲'
  if (s.state === 'empty') return '未入座'
  return '运行正常'
}

function onCardClick(seat: SeatWallItem, idx: number, ev: MouseEvent) {
  ctxSeat.value = null
  if (ev.shiftKey && lastClickedIndex.value >= 0) {
    const a = Math.min(lastClickedIndex.value, idx)
    const b = Math.max(lastClickedIndex.value, idx)
    const rangeIds = filteredSeats.value.slice(a, b + 1).map((s) => s.seat_id)
    selectedIds.value = Array.from(new Set([...selectedIds.value, ...rangeIds]))
    return
  }
  if (ev.ctrlKey || ev.metaKey) {
    if (selectedIds.value.includes(seat.seat_id)) {
      selectedIds.value = selectedIds.value.filter((id) => id !== seat.seat_id)
    } else {
      selectedIds.value = [...selectedIds.value, seat.seat_id]
    }
    lastClickedIndex.value = idx
    return
  }
  lastClickedIndex.value = idx
  emit('inspect', seat)
}

function onCardEnter(seat: SeatWallItem, ev: MouseEvent) {
  if (props.compact) return
  if (hoverTimer) clearTimeout(hoverTimer)
  const rect = (ev.currentTarget as HTMLElement).getBoundingClientRect()
  hoverTimer = setTimeout(() => {
    hoveredSeat.value = seat
    hoverPos.value = {
      x: Math.min(window.innerWidth - 290, rect.left),
      y: Math.max(12, rect.top - 132),
    }
  }, 300)
}

function onCardLeave() {
  if (hoverTimer) clearTimeout(hoverTimer)
  hoveredSeat.value = null
}

function onCardContext(seat: SeatWallItem, ev: MouseEvent) {
  ev.preventDefault()
  hoveredSeat.value = null
  ctxSeat.value = seat
  ctxPos.value = {
    x: Math.min(window.innerWidth - 200, ev.clientX),
    y: Math.min(window.innerHeight - 220, ev.clientY),
  }
}

function openVideoFor(list: SeatWallItem[]) {
  videoDock.openBatch(
    list.map((s) => ({
      seatId: s.seat_id,
      roomId: s.room_id,
      teamId: s.team_id,
      teamName: s.team_name,
      orgName: s.org_name,
      severity: s.state === 'danger' ? 'danger' : s.state === 'warn' ? 'warn' : 'normal',
    }))
  )
}

function triggerSwapModal(seat: SeatWallItem) {
  ctxSeat.value = null
  swapSource.value = seat
  pickedSpareId.value = spareCandidates.value[0]?.seat_id || ''
  showSwapModal.value = true
}

function confirmSwap() {
  if (!swapSource.value || !pickedSpareId.value) return
  const target = spareCandidates.value.find((c) => c.seat_id === pickedSpareId.value)
  if (!target) return
  emit('swap-spare', { fromSeat: swapSource.value, toSpareSeat: target })
  showSwapModal.value = false
}

function onWallMouseDown(ev: MouseEvent) {
  if (ev.button !== 0) return
  if ((ev.target as HTMLElement).closest('.seat-card')) return
  ctxSeat.value = null
  const rect = wallRef.value?.getBoundingClientRect()
  if (!rect) return
  const x = ev.clientX - rect.left
  const y = ev.clientY - rect.top
  dragBox.value = { x1: x, y1: y, x2: x, y2: y }
  dragging.value = true
}

function onWindowMouseMove(ev: MouseEvent) {
  if (!dragging.value || !wallRef.value) return
  const rect = wallRef.value.getBoundingClientRect()
  dragBox.value.x2 = ev.clientX - rect.left
  dragBox.value.y2 = ev.clientY - rect.top
}

function onWindowMouseUp() {
  if (!dragging.value || !wallRef.value) return
  dragging.value = false
  const dx = Math.abs(dragBox.value.x2 - dragBox.value.x1)
  const dy = Math.abs(dragBox.value.y2 - dragBox.value.y1)
  if (dx < 6 && dy < 6) return

  const wallRect = wallRef.value.getBoundingClientRect()
  const left = Math.min(dragBox.value.x1, dragBox.value.x2)
  const right = Math.max(dragBox.value.x1, dragBox.value.x2)
  const top = Math.min(dragBox.value.y1, dragBox.value.y2)
  const bottom = Math.max(dragBox.value.y1, dragBox.value.y2)

  const cards = wallRef.value.querySelectorAll<HTMLElement>('.seat-card[data-seat-id]')
  const hit: string[] = []
  cards.forEach((el) => {
    const r = el.getBoundingClientRect()
    const elLeft = r.left - wallRect.left
    const elRight = r.right - wallRect.left
    const elTop = r.top - wallRect.top
    const elBottom = r.bottom - wallRect.top
    if (elRight >= left && elLeft <= right && elBottom >= top && elTop <= bottom) {
      const id = el.dataset.seatId
      if (id) hit.push(id)
    }
  })
  selectedIds.value = hit
}

function onKeydown(ev: KeyboardEvent) {
  const tag = (ev.target as HTMLElement)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return
  if (ev.key === 'Escape') {
    selectedIds.value = []
    ctxSeat.value = null
  } else if ((ev.key === 'v' || ev.key === 'V') && selectedSeats.value.length > 0) {
    ev.preventDefault()
    openVideoFor(selectedSeats.value)
  }
}

onMounted(() => {
  window.addEventListener('mousemove', onWindowMouseMove)
  window.addEventListener('mouseup', onWindowMouseUp)
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('click', () => {
    ctxSeat.value = null
  })
  tickInterval = setInterval(() => {
    nowTick.value = Date.now()
  }, 2000)
})

onBeforeUnmount(() => {
  window.removeEventListener('mousemove', onWindowMouseMove)
  window.removeEventListener('mouseup', onWindowMouseUp)
  window.removeEventListener('keydown', onKeydown)
  if (tickInterval) clearInterval(tickInterval)
  if (hoverTimer) clearTimeout(hoverTimer)
})
</script>

<template>
  <div class="xh-seat-wall-wrap">
    <div v-if="!compact" class="wall-toolbar">
      <FilterChips v-model="statusFilter" :options="chipOptions" query-key="seat_state" />

      <div class="wall-right">
        <span class="hint">按住 Ctrl 多选 · 空白处拖拽框选 · 按 V 调阅画面</span>
        <button
          type="button"
          class="xh-btn xh-btn-sm"
          :class="{ active: blinkMuted }"
          @click="muteBlinkUntil = blinkMuted ? 0 : Date.now() + 5 * 60 * 1000"
        >
          <BellOff :size="14" />
          <span>{{ blinkMuted ? '恢复高危闪烁' : '暂停闪烁 5 分钟' }}</span>
        </button>
      </div>
    </div>

    <BulkBar :count="selectedSeats.length" unit="个机位" @clear="selectedIds = []">
      <button type="button" class="xh-btn xh-btn-primary" @click="openVideoFor(selectedSeats)">
        <Video :size="14" />
        <span>调阅画面 (V)</span>
      </button>
      <button type="button" class="xh-btn" @click="emit('command', { seats: selectedSeats, presetAction: 'SEND_MESSAGE' })">
        <MessageSquare :size="14" />
        <span>发送消息</span>
      </button>
      <button type="button" class="xh-btn" @click="emit('command', { seats: selectedSeats, presetAction: 'LOCK_SCREEN' })">
        <Lock :size="14" />
        <span>批量指令</span>
      </button>
    </BulkBar>

    <div
      ref="wallRef"
      class="seat-grid"
      :class="{ 'is-compact': compact }"
      :style="{
        gridTemplateColumns: cols ? `repeat(${cols}, minmax(0, 1fr))` : 'repeat(auto-fill, minmax(126px, 1fr))',
      }"
      @mousedown="onWallMouseDown"
    >
      <div
        v-for="(seat, idx) in filteredSeats"
        :key="seat.seat_id"
        :data-seat-id="seat.seat_id"
        class="seat-card"
        :class="[
          `st-${seat.state}`,
          {
            'is-selected': selectedIds.includes(seat.seat_id),
            'blink-danger': seat.state === 'danger' && !blinkMuted,
          },
        ]"
        @click="onCardClick(seat, idx, $event)"
        @mouseenter="onCardEnter(seat, $event)"
        @mouseleave="onCardLeave"
        @contextmenu="onCardContext(seat, $event)"
      >
        <div class="card-top">
          <span class="seat-code mono">{{ seat.seat_code || seat.seat_id }}</span>
          <div class="badges">
            <span v-if="seat.state === 'danger'" class="b-tag danger">危</span>
            <span v-else-if="seat.state === 'warn'" class="b-tag warn">疑</span>
            <span v-if="seat.ticket_open" class="b-tag info">工</span>
          </div>
        </div>

        <div class="team-line" :title="seat.team_name">
          {{ seat.team_name || (seat.state === 'spare' || seat.seat_type === 'spare' ? '备用机位' : '未入座') }}
        </div>

        <div class="sub-line">
          <span class="st-dot" />
          <span>{{ stateText(seat) }}</span>
        </div>
      </div>

      <div
        v-if="dragging"
        class="marquee-rect"
        :style="{
          left: `${Math.min(dragBox.x1, dragBox.x2)}px`,
          top: `${Math.min(dragBox.y1, dragBox.y2)}px`,
          width: `${Math.abs(dragBox.x2 - dragBox.x1)}px`,
          height: `${Math.abs(dragBox.y2 - dragBox.y1)}px`,
        }"
      />
    </div>

    <!-- Hover Popover -->
    <Teleport to="body">
      <div
        v-if="hoveredSeat"
        class="xh-seat-popover"
        :style="{ left: `${hoverPos.x}px`, top: `${hoverPos.y}px` }"
      >
        <div class="pop-head">
          <strong class="mono">{{ hoveredSeat.seat_code || hoveredSeat.seat_id }}</strong>
          <span>{{ STAGE_LABELS[hoveredSeat.exam_stage || 'RUNNING'] || '进行中' }}</span>
        </div>
        <div class="pop-team">{{ hoveredSeat.team_name || '未绑定选手' }}</div>
        <div v-if="hoveredSeat.org_name" class="pop-org">{{ hoveredSeat.org_name }}</div>
        <div class="pop-metrics">
          <span>状态：{{ stateText(hoveredSeat) }}</span>
          <span v-if="hoveredSeat.cpu_pct !== undefined">处理器 {{ hoveredSeat.cpu_pct }}%</span>
          <span v-if="hoveredSeat.alert_count">告警 {{ hoveredSeat.alert_count }} 次</span>
        </div>
        <div v-if="hoveredSeat.last_event" class="pop-ev">{{ hoveredSeat.last_event }}</div>
      </div>

      <!-- Right-click Context Menu -->
      <div
        v-if="ctxSeat"
        class="xh-seat-ctxmenu"
        :style="{ left: `${ctxPos.x}px`, top: `${ctxPos.y}px` }"
        @click.stop
      >
        <button type="button" @click="openVideoFor([ctxSeat]); ctxSeat = null">
          <Video :size="14" />
          <span>调阅实时画面</span>
        </button>
        <button type="button" @click="emit('command', { seats: [ctxSeat], presetAction: 'SEND_MESSAGE' }); ctxSeat = null">
          <MessageSquare :size="14" />
          <span>发送提醒消息</span>
        </button>
        <button type="button" @click="emit('command', { seats: [ctxSeat], presetAction: 'SCREENSHOT' }); ctxSeat = null">
          <Camera :size="14" />
          <span>截取当前屏幕</span>
        </button>
        <button type="button" @click="emit('command', { seats: [ctxSeat], presetAction: 'LOCK_SCREEN' }); ctxSeat = null">
          <Lock :size="14" />
          <span>下发锁屏</span>
        </button>
        <button v-if="ctxSeat.team_id" type="button" @click="triggerSwapModal(ctxSeat)">
          <ArrowLeftRight :size="14" />
          <span>更换机位</span>
        </button>
      </div>
    </Teleport>

    <!-- Visual Floorplan Spare Hot-Swap Modal (Doc 09 §9) -->
    <NModal v-model:show="showSwapModal">
      <div class="swap-modal">
        <h3>更换机位</h3>
        <p>
          将 <strong>{{ swapSource?.seat_code || swapSource?.seat_id }}</strong>（{{ swapSource?.team_name }}）迁移至空闲备用机，原机位自动标记为故障停用并保留比赛进度：
        </p>
        <div v-if="spareCandidates.length === 0" class="no-spare">当前机房没有空闲备用机位。请到「机房与机位」设置备用机。</div>
        <div v-else class="spare-grid">
          <button
            v-for="sp in spareCandidates"
            :key="sp.seat_id"
            type="button"
            class="spare-card"
            :class="{ picked: pickedSpareId === sp.seat_id }"
            @click="pickedSpareId = sp.seat_id"
          >
            <span class="mono">{{ sp.seat_code || sp.seat_id }}</span>
            <span class="sub">{{ sp.online !== false ? '考试机在线' : '设备离线' }}</span>
          </button>
        </div>
        <div class="swap-foot">
          <button type="button" class="xh-btn" @click="showSwapModal = false">取消</button>
          <button type="button" class="xh-btn xh-btn-primary" :disabled="!pickedSpareId" @click="confirmSwap">
            确认迁移机位
          </button>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.xh-seat-wall-wrap { display: flex; flex-direction: column; gap: 12px; }
.wall-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.wall-right {
  display: flex;
  align-items: center;
  gap: 10px;
}
.hint { font-size: 12px; color: var(--fg-3); }
.xh-btn-sm { height: 30px; padding: 0 10px; font-size: 12px; }
.xh-btn-sm.active { background: var(--warn-soft); color: #b45309; border-color: rgba(217, 119, 6, 0.35); }

.seat-grid {
  position: relative;
  display: grid;
  gap: 8px;
  user-select: none;
  min-height: 180px;
}
.seat-grid.is-compact {
  grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)) !important;
  gap: 6px;
}
.seat-card {
  padding: 9px 10px;
  border-radius: 9px;
  border: 1px solid var(--line);
  background: var(--bg-surface);
  cursor: pointer;
  transition: border-color 0.12s ease, box-shadow 0.12s ease;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.seat-card:hover { border-color: var(--brand); }
.seat-card.is-selected {
  border-color: var(--brand);
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.25);
  background: #f5f9ff;
}
.seat-card.st-danger {
  border-color: rgba(220, 38, 38, 0.55);
  background: #fef2f2;
}
.seat-card.blink-danger {
  animation: xh-seat-danger-blink 1s ease-in-out infinite;
}
@keyframes xh-seat-danger-blink {
  0%, 100% { box-shadow: 0 0 0 0 rgba(220, 38, 38, 0.35); }
  50% { box-shadow: 0 0 0 3px rgba(220, 38, 38, 0.35); }
}
.seat-card.st-warn {
  border-color: rgba(217, 119, 6, 0.45);
  background: #fffbeb;
}
.seat-card.st-offline {
  border-style: dashed;
  background: #f8fafc;
  opacity: 0.82;
}
.seat-card.st-spare, .seat-card.st-empty {
  background: var(--bg-subtle);
  color: var(--fg-3);
}
.card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px;
}
.seat-code {
  font-size: 12px;
  font-weight: 700;
  color: var(--fg-1);
}
.badges { display: inline-flex; gap: 3px; }
.b-tag {
  width: 17px;
  height: 17px;
  border-radius: 4px;
  font-size: 10.5px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.b-tag.danger { background: var(--danger); color: #fff; }
.b-tag.warn { background: var(--warn); color: #fff; }
.b-tag.info { background: var(--info); color: #fff; }

.team-line {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--fg-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sub-line {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--fg-3);
}
.st-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ok);
}
.st-danger .st-dot { background: var(--danger); }
.st-warn .st-dot { background: var(--warn); }
.st-offline .st-dot { background: #94a3b8; }
.st-spare .st-dot, .st-empty .st-dot { background: #cbd5e1; }

.marquee-rect {
  position: absolute;
  border: 1px solid var(--brand);
  background: rgba(37, 99, 235, 0.12);
  border-radius: 4px;
  pointer-events: none;
}

.xh-seat-popover {
  position: fixed;
  z-index: 1000;
  width: 270px;
  background: #0f172a;
  color: #f8fafc;
  border-radius: 10px;
  padding: 10px 12px;
  box-shadow: 0 12px 28px rgba(15, 23, 42, 0.35);
  pointer-events: none;
  font-size: 12px;
}
.pop-head { display: flex; justify-content: space-between; color: #93c5fd; margin-bottom: 4px; }
.pop-team { font-weight: 600; font-size: 13px; margin-bottom: 2px; }
.pop-org { color: #94a3b8; margin-bottom: 6px; }
.pop-metrics { display: flex; gap: 10px; color: #cbd5e1; font-size: 11.5px; }
.pop-ev { margin-top: 6px; padding-top: 6px; border-top: 1px solid #1e293b; color: #fca5a5; }

.xh-seat-ctxmenu {
  position: fixed;
  z-index: 1010;
  width: 196px;
  background: var(--bg-surface);
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 5px;
  box-shadow: var(--shadow-lg);
  display: flex;
  flex-direction: column;
}
.xh-seat-ctxmenu button {
  border: none;
  background: transparent;
  padding: 8px 10px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--fg-1);
  cursor: pointer;
  text-align: left;
}
.xh-seat-ctxmenu button:hover { background: var(--bg-subtle); color: var(--brand); }

.swap-modal {
  width: min(500px, 92vw);
  background: var(--bg-surface);
  border-radius: 14px;
  padding: 20px 22px;
  border: 1px solid var(--line);
}
.swap-modal h3 { margin: 0 0 6px; font-size: 16px; }
.swap-modal p { margin: 0 0 14px; font-size: 13px; color: var(--fg-2); line-height: 1.55; }
.no-spare { padding: 20px; text-align: center; color: var(--fg-3); background: var(--bg-subtle); border-radius: 8px; font-size: 13px; }
.spare-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
  gap: 8px;
  max-height: 240px;
  overflow-y: auto;
}
.spare-card {
  padding: 10px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--bg-subtle);
  display: flex;
  flex-direction: column;
  gap: 4px;
  cursor: pointer;
  text-align: left;
}
.spare-card.picked {
  border-color: var(--brand);
  background: var(--brand-soft);
}
.spare-card .sub { font-size: 11px; color: var(--fg-3); }
.swap-foot { margin-top: 18px; display: flex; justify-content: flex-end; gap: 8px; }
</style>
