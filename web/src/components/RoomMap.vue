<script setup lang="ts" generic="T extends { pos_x?: number; pos_y?: number }">
/**
 * 机房平面图（支持双向等比自适应、拖拽平移与滚轮/按钮缩放复位）：
 * 按“机房与机位”中保存的真实坐标摆放机位与场景元素（讲台、门、过道、柱子、文字、图片），
 * 机位内容由默认插槽渲染，供监考中心、排座、公众寻座、赛场大屏与指挥大屏统一复用。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { Maximize2, Minus, Plus } from 'lucide-vue-next'
import type { RoomMapElement } from '@/app/stores/contest'

const props = withDefaults(defineProps<{
  seats: T[]
  elements?: RoomMapElement[]
  /** 机位尺寸（与编辑器一致） */
  seatW?: number
  seatH?: number
  /** 自适应时的最大放大倍数，避免机位很少时过大 */
  maxScale?: number
  /** 固定视口高度（大屏/寻座用）；不传则按宽高比自适应并受 maxHeight 约束 */
  height?: number
  /** 未传固定 height 时的最大高度，防止窄长机房溢出屏幕 */
  maxHeight?: number
  /** 充满父级定高容器（适用于赛场大屏、指挥大屏的弹性卡片） */
  fill?: boolean
  /** 是否允许拖拽平移与缩放控件 */
  interactive?: boolean
  dark?: boolean
  keyOf: (s: T) => string
}>(), {
  elements: () => [],
  seatW: 96,
  seatH: 60,
  maxScale: 1.35,
  maxHeight: 620,
  fill: false,
  interactive: true,
  dark: false,
})

const host = ref<HTMLElement | null>(null)
const hostW = ref(800)
const hostH = ref(0)
const userZoom = ref(1)
const pan = reactive({ x: 0, y: 0 })
const dragging = ref<{ sx: number; sy: number; px: number; py: number; active: boolean } | null>(null)

function measureHost() {
  if (!host.value) return
  const w = host.value.clientWidth
  const h = host.value.clientHeight
  if (w > 0) hostW.value = w
  if (h > 0) hostH.value = h
}

let ro: ResizeObserver | null = null
onMounted(() => {
  measureHost()
  nextTick(measureHost)
  if (host.value && typeof ResizeObserver !== 'undefined') {
    ro = new ResizeObserver(measureHost)
    ro.observe(host.value)
  }
})
onBeforeUnmount(() => ro?.disconnect())

const bounds = computed(() => {
  const xs: number[] = []
  const ys: number[] = []
  const xe: number[] = []
  const ye: number[] = []
  for (const s of props.seats) {
    const sx = Number(s.pos_x) || 0
    const sy = Number(s.pos_y) || 0
    xs.push(sx)
    ys.push(sy)
    xe.push(sx + props.seatW)
    ye.push(sy + props.seatH)
  }
  for (const e of props.elements) {
    const ex = Number(e.x) || 0
    const ey = Number(e.y) || 0
    const ew = Number(e.w) || 40
    const eh = Number(e.h) || 40
    xs.push(ex)
    ys.push(ey)
    xe.push(ex + ew)
    ye.push(ey + eh)
  }
  if (!xs.length) return { x0: 0, y0: 0, w: 400, h: 260 }
  const pad = 20
  const x0 = Math.min(...xs) - pad
  const y0 = Math.min(...ys) - pad
  return {
    x0,
    y0,
    w: Math.max(120, Math.max(...xe) + pad - x0),
    h: Math.max(100, Math.max(...ye) + pad - y0),
  }
})

const viewportHeight = computed(() => {
  if (props.fill) return Math.max(100, hostH.value || 240)
  if (props.height && props.height > 0) return props.height
  const byWidthScale = Math.max(0.12, Math.min(props.maxScale, hostW.value / bounds.value.w))
  const naturalH = Math.round(bounds.value.h * byWidthScale)
  return Math.max(200, Math.min(props.maxHeight, naturalH + 12))
})

const fitScale = computed(() => {
  const availW = Math.max(80, hostW.value - 12)
  const availH = Math.max(80, viewportHeight.value - 12)
  const s = Math.min(availW / bounds.value.w, availH / bounds.value.h)
  return Math.max(0.08, Math.min(props.maxScale, s))
})

const effectiveScale = computed(() => Math.max(0.08, Math.min(3.2, fitScale.value * userZoom.value)))

const stageStyle = computed(() => {
  const effH = viewportHeight.value
  const cx = (hostW.value - bounds.value.w * effectiveScale.value) / 2 + pan.x
  const cy = (effH - bounds.value.h * effectiveScale.value) / 2 + pan.y
  return {
    width: `${bounds.value.w}px`,
    height: `${bounds.value.h}px`,
    transform: `translate(${Math.round(cx)}px, ${Math.round(cy)}px) scale(${effectiveScale.value})`,
  }
})

const hostStyle = computed(() => (
  props.fill
    ? { height: '100%' }
    : { height: `${props.height && props.height > 0 ? props.height : viewportHeight.value}px` }
))

const at = (x: number, y: number, w: number, h: number) => ({
  left: `${(Number(x) || 0) - bounds.value.x0}px`,
  top: `${(Number(y) || 0) - bounds.value.y0}px`,
  width: `${w}px`,
  height: `${h}px`,
})

function resetView() {
  userZoom.value = 1
  pan.x = 0
  pan.y = 0
}

function stepZoom(delta: number) {
  userZoom.value = Math.max(0.4, Math.min(3, Math.round((userZoom.value + delta) * 100) / 100))
}

watch(() => props.seats.length, () => {
  nextTick(measureHost)
})

function onWheel(ev: WheelEvent) {
  if (!props.interactive) return
  if (ev.ctrlKey || ev.metaKey || props.height || props.fill || userZoom.value !== 1) {
    ev.preventDefault()
    const factor = ev.deltaY < 0 ? 1.12 : 0.89
    userZoom.value = Math.max(0.4, Math.min(3, Math.round(userZoom.value * factor * 100) / 100))
  }
}

function onPointerDown(ev: PointerEvent) {
  if (!props.interactive) return
  if (ev.button !== 0 && ev.button !== 1) return
  const target = ev.target as HTMLElement | null
  // 若点在可拖拽换座或按钮控件上且非中键/Shift，不劫持机位自身的点击与拖拽事件
  if (ev.button === 0 && !ev.shiftKey && target?.closest('.seat-slot [draggable="true"], .rm-zoom-bar, button, a')) {
    return
  }
  dragging.value = { sx: ev.clientX, sy: ev.clientY, px: pan.x, py: pan.y, active: false }
}

function onPointerMove(ev: PointerEvent) {
  const d = dragging.value
  if (!d) return
  const dx = ev.clientX - d.sx
  const dy = ev.clientY - d.sy
  if (!d.active && Math.hypot(dx, dy) < 5) return
  d.active = true
  pan.x = d.px + dx
  pan.y = d.py + dy
}

function onPointerUp() {
  dragging.value = null
}

const zoomPct = computed(() => Math.round(userZoom.value * 100))
</script>

<template>
  <div
    ref="host"
    class="room-map"
    :class="{ dark, interactive, grabbing: dragging?.active }"
    :style="hostStyle"
    @wheel="onWheel"
    @pointerdown="onPointerDown"
    @pointermove="onPointerMove"
    @pointerup="onPointerUp"
    @pointercancel="onPointerUp"
    @pointerleave="onPointerUp"
  >
    <div class="stage" :style="stageStyle">
      <div v-for="e in elements" :key="e.id" class="el" :class="e.type" :style="at(e.x, e.y, e.w, e.h)">
        <img v-if="e.type === 'image' && e.src" :src="e.src" :alt="e.label || ''" draggable="false" />
        <span v-else-if="e.type === 'text'" :style="{ fontSize: `${e.size || 18}px`, color: e.color || undefined }">{{ e.label }}</span>
        <span v-else-if="e.type === 'podium'">{{ e.label }}</span>
      </div>
      <div v-for="s in seats" :key="keyOf(s)" class="seat-slot" :style="at(s.pos_x || 0, s.pos_y || 0, seatW, seatH)">
        <slot :seat="s" />
      </div>
    </div>

    <div v-if="interactive && seats.length > 0" class="rm-zoom-bar" @pointerdown.stop>
      <button type="button" class="rm-zbtn" title="缩小" @click="stepZoom(-0.15)"><Minus :size="13" /></button>
      <span class="rm-zpct" title="当前视图缩放比例">{{ zoomPct }}%</span>
      <button type="button" class="rm-zbtn" title="放大" @click="stepZoom(0.15)"><Plus :size="13" /></button>
      <button type="button" class="rm-zbtn" title="复位居中" @click="resetView"><Maximize2 :size="13" /></button>
    </div>
  </div>
</template>

<style scoped>
.room-map {
  position: relative;
  width: 100%;
  overflow: hidden;
  user-select: none;
  border-radius: 8px;
}
.room-map.interactive {
  cursor: grab;
  touch-action: none;
}
.room-map.grabbing {
  cursor: grabbing;
}
.stage {
  position: absolute;
  left: 0;
  top: 0;
  transform-origin: 0 0;
  will-change: transform;
}
.el {
  position: absolute;
  border-radius: 4px;
  display: grid;
  place-items: center;
  font-size: 13px;
  color: var(--text-2);
  overflow: hidden;
  pointer-events: none;
}
.el.podium { background: var(--gray-200); border: 1px solid var(--gray-300); }
.el.door { background: var(--ok-bg); border: 1px solid var(--ok-border); }
.el.aisle { background: repeating-linear-gradient(45deg, var(--gray-50), var(--gray-50) 6px, var(--gray-100) 6px, var(--gray-100) 12px); border: 1px dashed var(--gray-300); }
.el.pillar { background: var(--gray-400); }
.el.text { white-space: nowrap; color: var(--text-1); }
.el.image img { width: 100%; height: 100%; object-fit: contain; }
.seat-slot { position: absolute; }

.rm-zoom-bar {
  position: absolute;
  right: 10px;
  bottom: 10px;
  z-index: 8;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px 5px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid var(--border);
  box-shadow: 0 2px 8px rgba(16, 24, 40, 0.08);
  backdrop-filter: blur(6px);
}
.rm-zbtn {
  width: 24px;
  height: 24px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--text-2);
  display: inline-grid;
  place-items: center;
  cursor: pointer;
}
.rm-zbtn:hover { background: rgba(15, 23, 42, 0.07); }
.rm-zpct {
  min-width: 38px;
  text-align: center;
  font-size: 11.5px;
  font-family: var(--font-num);
  color: var(--text-2);
}
.dark .rm-zoom-bar {
  background: rgba(15, 23, 42, 0.84);
  border-color: rgba(255, 255, 255, 0.16);
}
.dark .rm-zbtn,
.dark .rm-zpct {
  color: rgba(248, 250, 252, 0.88);
}
.dark .rm-zbtn:hover { background: rgba(255, 255, 255, 0.12); }

.dark .el { color: rgba(255, 255, 255, .75); }
.dark .el.podium { background: rgba(255, 255, 255, .09); border-color: rgba(255, 255, 255, .22); }
.dark .el.door { background: rgba(18, 183, 106, .18); border-color: rgba(18, 183, 106, .45); }
.dark .el.aisle { background: repeating-linear-gradient(45deg, rgba(255,255,255,.03), rgba(255,255,255,.03) 6px, rgba(255,255,255,.07) 6px, rgba(255,255,255,.07) 12px); border-color: rgba(255,255,255,.15); }
.dark .el.pillar { background: rgba(255, 255, 255, .25); }
.dark .el.text { color: #fff; }
</style>
