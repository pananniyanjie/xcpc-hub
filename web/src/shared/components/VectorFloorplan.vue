<script setup lang="ts">
import { ref, computed } from 'vue'
import type { SeatItem, VectorElement } from '@xcpc/shared'
import { getCheckinStep } from '@xcpc/shared'

const props = withDefaults(
  defineProps<{
    roomName?: string
    widthPx?: number
    heightPx?: number
    vectorElements?: VectorElement[]
    seats?: SeatItem[]
    highlightSeatCode?: string
    highlightPos?: { x: number; y: number; label?: string } | null
    alertSeats?: string[]
    mode?: 'locate' | 'proctor' | 'editor' | 'screen'
    editable?: boolean
    dark?: boolean
  }>(),
  {
    roomName: '竞赛机房平面图',
    widthPx: 1060,
    heightPx: 680,
    vectorElements: () => [],
    seats: () => [],
    highlightSeatCode: '',
    highlightPos: null,
    alertSeats: () => [],
    mode: 'locate',
    editable: false,
    dark: false,
  }
)

const emit = defineEmits<{
  (e: 'select-seat', seat: SeatItem): void
  (e: 'update-seat-pos', payload: { seat_id: string; pos_x: number; pos_y: number }): void
  (e: 'update-element-pos', payload: { index: number; x: number; y: number }): void
}>()

const svgRef = ref<SVGSVGElement | null>(null)
const dragTarget = ref<
  | { kind: 'seat'; seatId: string; offsetX: number; offsetY: number }
  | { kind: 'elem'; index: number; offsetX: number; offsetY: number }
  | null
>(null)

const viewBoxWidth = computed(() => Math.max(640, props.widthPx || 1060))
const viewBoxHeight = computed(() => Math.max(420, props.heightPx || 680))

const targetBeacon = computed(() => {
  if (props.highlightSeatCode) {
    const matched = props.seats.find(
      (s) => s.seat_code.toLowerCase() === props.highlightSeatCode.toLowerCase()
    )
    if (matched) {
      return {
        x: matched.pos_x,
        y: matched.pos_y,
        label: `${matched.seat_code} ${matched.team_name || ''}`.trim(),
      }
    }
  }
  if (props.highlightPos && (props.highlightPos.x > 0 || props.highlightPos.y > 0)) {
    return {
      x: props.highlightPos.x,
      y: props.highlightPos.y,
      label: props.highlightPos.label || props.highlightSeatCode || '目标机位',
    }
  }
  return null
})

function seatColors(seat: SeatItem) {
  const isTarget =
    props.highlightSeatCode &&
    seat.seat_code.toLowerCase() === props.highlightSeatCode.toLowerCase()
  const hasAlert = props.alertSeats.includes(seat.seat_code)

  if (isTarget) {
    return { fill: '#f59e0b', stroke: '#b45309', text: '#0f172a' }
  }
  if (hasAlert) {
    return { fill: '#ef4444', stroke: '#991b1b', text: '#ffffff' }
  }
  if (seat.status === 'broken') {
    return { fill: '#475569', stroke: '#1e293b', text: '#cbd5e1' }
  }
  if (seat.status === 'spare') {
    return { fill: '#0ea5e9', stroke: '#0369a1', text: '#ffffff' }
  }

  if (props.mode === 'proctor') {
    const step = getCheckinStep(seat.checkin_stage)
    if (seat.device_status === 'online' && step >= 5) {
      return { fill: '#10b981', stroke: '#047857', text: '#ffffff' }
    }
    if (seat.device_status === 'online') {
      return { fill: '#3b82f6', stroke: '#1d4ed8', text: '#ffffff' }
    }
    if (seat.team_id) {
      return { fill: '#f97316', stroke: '#c2410c', text: '#ffffff' }
    }
    return props.dark
      ? { fill: '#1e293b', stroke: '#334155', text: '#94a3b8' }
      : { fill: '#f1f5f9', stroke: '#cbd5e1', text: '#64748b' }
  }

  if (seat.team_id) {
    return props.dark
      ? { fill: '#1d4ed8', stroke: '#60a5fa', text: '#f8fafc' }
      : { fill: '#dbeafe', stroke: '#2563eb', text: '#1e3a8a' }
  }

  return props.dark
    ? { fill: '#1e293b', stroke: '#475569', text: '#94a3b8' }
    : { fill: '#f8fafc', stroke: '#cbd5e1', text: '#475569' }
}

function clientToSvgPoint(evt: PointerEvent): { x: number; y: number } {
  const svg = svgRef.value
  if (!svg) return { x: 0, y: 0 }
  const rect = svg.getBoundingClientRect()
  const scaleX = viewBoxWidth.value / Math.max(1, rect.width)
  const scaleY = viewBoxHeight.value / Math.max(1, rect.height)
  return {
    x: Math.round((evt.clientX - rect.left) * scaleX),
    y: Math.round((evt.clientY - rect.top) * scaleY),
  }
}

function onSeatPointerDown(evt: PointerEvent, seat: SeatItem) {
  emit('select-seat', seat)
  if (!props.editable) return
  evt.stopPropagation()
  const pt = clientToSvgPoint(evt)
  dragTarget.value = {
    kind: 'seat',
    seatId: seat.seat_id,
    offsetX: pt.x - seat.pos_x,
    offsetY: pt.y - seat.pos_y,
  }
  ;(evt.currentTarget as Element)?.setPointerCapture?.(evt.pointerId)
}

function onElemPointerDown(evt: PointerEvent, index: number, el: VectorElement) {
  if (!props.editable) return
  evt.stopPropagation()
  const pt = clientToSvgPoint(evt)
  dragTarget.value = {
    kind: 'elem',
    index,
    offsetX: pt.x - el.x,
    offsetY: pt.y - el.y,
  }
  ;(evt.currentTarget as Element)?.setPointerCapture?.(evt.pointerId)
}

function onSvgPointerMove(evt: PointerEvent) {
  if (!props.editable || !dragTarget.value) return
  const pt = clientToSvgPoint(evt)
  const snap = (v: number) => Math.max(20, Math.round(v / 5) * 5)
  if (dragTarget.value.kind === 'seat') {
    emit('update-seat-pos', {
      seat_id: dragTarget.value.seatId,
      pos_x: Math.min(viewBoxWidth.value - 50, snap(pt.x - dragTarget.value.offsetX)),
      pos_y: Math.min(viewBoxHeight.value - 40, snap(pt.y - dragTarget.value.offsetY)),
    })
  } else {
    emit('update-element-pos', {
      index: dragTarget.value.index,
      x: Math.min(viewBoxWidth.value - 60, snap(pt.x - dragTarget.value.offsetX)),
      y: Math.min(viewBoxHeight.value - 30, snap(pt.y - dragTarget.value.offsetY)),
    })
  }
}

function onSvgPointerUp() {
  dragTarget.value = null
}
</script>

<template>
  <div class="floorplan-shell" :class="{ 'is-dark': dark }">
    <div class="floorplan-toolbar">
      <div class="floorplan-title">
        <span class="room-dot"></span>
        <strong>{{ roomName }}</strong>
        <span class="dim-tag">{{ viewBoxWidth }}×{{ viewBoxHeight }} SVG 矢量平面</span>
      </div>
      <div class="floorplan-legend">
        <template v-if="mode === 'proctor'">
          <span class="leg"><i style="background:#10b981"></i>在线已就绪</span>
          <span class="leg"><i style="background:#3b82f6"></i>在线检录中</span>
          <span class="leg"><i style="background:#f97316"></i>离线/未上线</span>
          <span class="leg"><i style="background:#ef4444"></i>违规告警</span>
        </template>
        <template v-else>
          <span class="leg"><i style="background:#3b82f6"></i>已排座机位</span>
          <span class="leg"><i style="background:#0ea5e9"></i>热备机(Spare)</span>
          <span class="leg"><i style="background:#475569"></i>故障停用</span>
          <span class="leg"><i style="background:#f59e0b"></i>闪烁高亮定位</span>
        </template>
      </div>
    </div>

    <div class="svg-viewport">
      <svg
        ref="svgRef"
        class="floorplan-svg"
        :viewBox="`0 0 ${viewBoxWidth} ${viewBoxHeight}`"
        @pointermove="onSvgPointerMove"
        @pointerup="onSvgPointerUp"
        @pointerleave="onSvgPointerUp"
      >
        <defs>
          <pattern id="fpGrid" width="50" height="50" patternUnits="userSpaceOnUse">
            <path
              d="M 50 0 L 0 0 0 50"
              fill="none"
              :stroke="dark ? 'rgba(148,163,184,0.1)' : 'rgba(148,163,184,0.22)'"
              stroke-width="1"
            />
          </pattern>
        </defs>

        <!-- Room Background & Grid -->
        <rect
          x="4"
          y="4"
          :width="viewBoxWidth - 8"
          :height="viewBoxHeight - 8"
          rx="14"
          :fill="dark ? '#0f172a' : '#ffffff'"
          :stroke="dark ? '#334155' : '#94a3b8'"
          stroke-width="2"
        />
        <rect
          x="6"
          y="6"
          :width="viewBoxWidth - 12"
          :height="viewBoxHeight - 12"
          rx="12"
          fill="url(#fpGrid)"
        />

        <!-- Vector Architectural Elements (Podium, Doors, Aisles) -->
        <g
          v-for="(el, idx) in vectorElements"
          :key="`el_${idx}`"
          :transform="`translate(${el.x}, ${el.y})`"
          :class="{ 'draggable-node': editable }"
          @pointerdown="onElemPointerDown($event, idx, el)"
        >
          <rect
            :width="el.w || 160"
            :height="el.h || 42"
            rx="8"
            :fill="
              el.type === 'podium'
                ? dark
                  ? '#312e81'
                  : '#e0e7ff'
                : el.type === 'door'
                  ? dark
                    ? '#064e3b'
                    : '#d1fae5'
                  : dark
                    ? '#1e293b'
                    : '#f1f5f9'
            "
            :stroke="
              el.type === 'podium'
                ? '#6366f1'
                : el.type === 'door'
                  ? '#10b981'
                  : '#64748b'
            "
            stroke-width="2"
            stroke-dasharray="4 2"
          />
          <text
            :x="(el.w || 160) / 2"
            :y="(el.h || 42) / 2 + 5"
            text-anchor="middle"
            font-size="13"
            font-weight="700"
            :fill="dark ? '#e2e8f0' : '#1e293b'"
          >
            {{ el.label || (el.type === 'podium' ? '讲台' : '入口') }}
          </text>
        </g>

        <!-- Seats -->
        <g
          v-for="seat in seats"
          :key="seat.seat_id"
          :transform="`translate(${seat.pos_x}, ${seat.pos_y})`"
          class="seat-node"
          :class="{ 'draggable-node': editable }"
          @pointerdown="onSeatPointerDown($event, seat)"
        >
          <rect
            x="-42"
            y="-26"
            width="84"
            height="52"
            rx="9"
            :fill="seatColors(seat).fill"
            :stroke="seatColors(seat).stroke"
            stroke-width="2.2"
          />
          <text
            x="0"
            y="-6"
            text-anchor="middle"
            font-size="13"
            font-weight="800"
            :fill="seatColors(seat).text"
          >
            {{ seat.seat_code }}
          </text>
          <text
            x="0"
            y="12"
            text-anchor="middle"
            font-size="10.5"
            font-weight="600"
            :fill="seatColors(seat).text"
          >
            {{
              seat.team_name
                ? seat.team_name.slice(0, 7)
                : seat.status === 'spare'
                  ? '备用机'
                  : seat.status === 'broken'
                    ? '故障停用'
                    : '空闲'
            }}
          </text>
          <circle
            v-if="seat.device_status === 'online'"
            cx="33"
            cy="-17"
            r="4.2"
            fill="#22c55e"
            stroke="#fff"
            stroke-width="1"
          />
        </g>

        <!-- Animated Flashing Radar Highlight Beacon -->
        <g
          v-if="targetBeacon"
          :transform="`translate(${targetBeacon.x}, ${targetBeacon.y})`"
          pointer-events="none"
        >
          <circle cx="0" cy="0" r="38" class="pulse-ring ring-1" />
          <circle cx="0" cy="0" r="38" class="pulse-ring ring-2" />
          <rect
            x="-46"
            y="-30"
            width="92"
            height="60"
            rx="11"
            fill="rgba(245, 158, 11, 0.2)"
            stroke="#f59e0b"
            stroke-width="3.5"
          />
          <!-- Callout Pin -->
          <g transform="translate(0, -48)">
            <rect
              x="-82"
              y="-24"
              width="164"
              height="26"
              rx="13"
              fill="#f59e0b"
              stroke="#0f172a"
              stroke-width="2"
            />
            <text
              x="0"
              y="-7"
              text-anchor="middle"
              font-size="12"
              font-weight="900"
              fill="#0f172a"
            >
              ★ {{ targetBeacon.label.slice(0, 14) }}
            </text>
          </g>
        </g>
      </svg>
    </div>
  </div>
</template>

<style scoped>
.floorplan-shell {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
  background: #f8fafc;
  padding: 12px;
}

.floorplan-shell.is-dark {
  background: #0b1120;
  border-color: #1e293b;
  color: #f8fafc;
}

.floorplan-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
  flex-wrap: wrap;
}

.floorplan-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
}

.room-dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: #2563eb;
}

.dim-tag {
  font-size: 11px;
  color: var(--text-muted);
  background: rgba(148, 163, 184, 0.16);
  padding: 2px 7px;
  border-radius: 99px;
}

.floorplan-legend {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  font-size: 12px;
}

.leg {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.leg i {
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 3px;
}

.svg-viewport {
  width: 100%;
  overflow: auto;
}

.floorplan-svg {
  width: 100%;
  height: auto;
  max-height: 620px;
  display: block;
  user-select: none;
}

.seat-node {
  cursor: pointer;
  transition: filter 0.12s;
}
.seat-node:hover {
  filter: brightness(1.06);
}

.draggable-node {
  cursor: grab;
}
.draggable-node:active {
  cursor: grabbing;
}

.pulse-ring {
  fill: none;
  stroke: #f59e0b;
  stroke-width: 3.5;
  transform-box: fill-box;
  transform-origin: center;
  animation: svg-beacon 1.6s infinite ease-out;
}

.pulse-ring.ring-2 {
  animation-delay: 0.75s;
  stroke: #ef4444;
}

@keyframes svg-beacon {
  0% {
    transform: scale(0.75);
    opacity: 1;
  }
  100% {
    transform: scale(1.95);
    opacity: 0;
  }
}
</style>
