<script setup lang="ts" generic="T extends { pos_x?: number; pos_y?: number }">
/**
 * 机房平面图（只读）：按“机房与机位”中保存的真实坐标摆放机位与场景元素（讲台、门、过道、柱子、文字、图片），
 * 整体等比缩放到容器宽度。机位内容由默认插槽渲染，供监考中心、排座、大屏等复用。
 */
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { RoomMapElement } from '@/app/stores/contest'

const props = withDefaults(defineProps<{
  seats: T[]
  elements?: RoomMapElement[]
  /** 机位尺寸（与编辑器一致） */
  seatW?: number
  seatH?: number
  /** 最大放大倍数，避免机位很少时过大 */
  maxScale?: number
  /** 固定高度（大屏用）；不传则按宽度自适应高度 */
  height?: number
  dark?: boolean
  keyOf: (s: T) => string
}>(), { elements: () => [], seatW: 96, seatH: 60, maxScale: 1.4, dark: false })

const host = ref<HTMLElement | null>(null)
const hostW = ref(800)
let ro: ResizeObserver | null = null
onMounted(() => {
  if (!host.value) return
  hostW.value = host.value.clientWidth
  ro = new ResizeObserver(() => { if (host.value) hostW.value = host.value.clientWidth })
  ro.observe(host.value)
})
onBeforeUnmount(() => ro?.disconnect())

const bounds = computed(() => {
  const xs: number[] = []
  const ys: number[] = []
  const xe: number[] = []
  const ye: number[] = []
  for (const s of props.seats) {
    xs.push(s.pos_x || 0); ys.push(s.pos_y || 0); xe.push((s.pos_x || 0) + props.seatW); ye.push((s.pos_y || 0) + props.seatH)
  }
  for (const e of props.elements) {
    xs.push(e.x); ys.push(e.y); xe.push(e.x + e.w); ye.push(e.y + e.h)
  }
  if (!xs.length) return { x0: 0, y0: 0, w: 1, h: 1 }
  const pad = 16
  const x0 = Math.min(...xs) - pad
  const y0 = Math.min(...ys) - pad
  return { x0, y0, w: Math.max(...xe) + pad - x0, h: Math.max(...ye) + pad - y0 }
})
const scale = computed(() => {
  const byW = hostW.value / bounds.value.w
  const s = props.height ? Math.min(byW, props.height / bounds.value.h) : byW
  return Math.max(0.1, Math.min(props.maxScale, s))
})
const boxStyle = computed(() => ({ width: `${bounds.value.w * scale.value}px`, height: `${bounds.value.h * scale.value}px` }))
const stageStyle = computed(() => ({ width: `${bounds.value.w}px`, height: `${bounds.value.h}px`, transform: `scale(${scale.value})` }))
const at = (x: number, y: number, w: number, h: number) => ({ left: `${x - bounds.value.x0}px`, top: `${y - bounds.value.y0}px`, width: `${w}px`, height: `${h}px` })
</script>

<template>
  <div ref="host" class="room-map" :class="{ dark }" :style="height ? { height: `${height}px` } : undefined">
    <div class="box" :style="boxStyle">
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
    </div>
  </div>
</template>

<style scoped>
.room-map { width: 100%; display: flex; justify-content: center; align-items: flex-start; overflow: hidden; }
.box { position: relative; flex-shrink: 0; }
.stage { position: absolute; left: 0; top: 0; transform-origin: 0 0; }
.el { position: absolute; border-radius: 4px; display: grid; place-items: center; font-size: 13px; color: var(--text-2); overflow: hidden; }
.el.podium { background: var(--gray-200); border: 1px solid var(--gray-300); }
.el.door { background: var(--ok-bg); border: 1px solid var(--ok-border); }
.el.aisle { background: repeating-linear-gradient(45deg, var(--gray-50), var(--gray-50) 6px, var(--gray-100) 6px, var(--gray-100) 12px); border: 1px dashed var(--gray-300); }
.el.pillar { background: var(--gray-400); }
.el.text { white-space: nowrap; color: var(--text-1); }
.el.image img { width: 100%; height: 100%; object-fit: contain; }
.seat-slot { position: absolute; }
.dark .el { color: rgba(255, 255, 255, .7); }
.dark .el.podium { background: rgba(255, 255, 255, .08); border-color: rgba(255, 255, 255, .18); }
.dark .el.door { background: rgba(18, 183, 106, .15); border-color: rgba(18, 183, 106, .4); }
.dark .el.aisle { background: repeating-linear-gradient(45deg, rgba(255,255,255,.03), rgba(255,255,255,.03) 6px, rgba(255,255,255,.07) 6px, rgba(255,255,255,.07) 12px); border-color: rgba(255,255,255,.15); }
.dark .el.pillar { background: rgba(255, 255, 255, .25); }
.dark .el.text { color: #fff; }
</style>
