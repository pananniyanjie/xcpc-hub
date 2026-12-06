<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { NModal, NCheckbox, NCheckboxGroup } from 'naive-ui'
import { Video, Minus, Maximize2, X, Grid2x2, Columns2, Square } from 'lucide-vue-next'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { useContestStore } from '@/app/stores/contest'
import NvrPlayer from './NvrPlayer.vue'

const dock = useVideoDockStore()
const contest = useContestStore()

const checkedOverflow = ref<string[]>([])

// 窗口位置与大小：可拖动标题栏移动、拖动右下角调整大小；在本机浏览器里记住（存不了也不影响使用）
const POS_KEY = 'xh-video-dock-rect'
const MIN_W = 360
const dockEl = ref<HTMLElement | null>(null)
const rect = ref<{ x: number; y: number; w: number } | null>(loadRect())
const moving = ref(false)

function loadRect(): { x: number; y: number; w: number } | null {
  try {
    const v = JSON.parse(localStorage.getItem(POS_KEY) || 'null')
    if (v && typeof v.x === 'number' && typeof v.y === 'number' && typeof v.w === 'number') return v
  } catch {
    /* 忽略 */
  }
  return null
}
function saveRect() {
  try {
    if (rect.value) localStorage.setItem(POS_KEY, JSON.stringify(rect.value))
  } catch {
    /* 忽略 */
  }
}
function clampRect(r: { x: number; y: number; w: number }) {
  const vw = window.innerWidth
  const vh = window.innerHeight
  const w = Math.min(Math.max(MIN_W, r.w), vw - 16)
  const h = dockEl.value?.offsetHeight || 200
  return {
    w,
    x: Math.min(Math.max(8, r.x), Math.max(8, vw - w - 8)),
    y: Math.min(Math.max(8, r.y), Math.max(8, vh - Math.min(h, 120)))
  }
}
const dockStyle = computed(() =>
  rect.value
    ? { left: `${rect.value.x}px`, top: `${rect.value.y}px`, right: 'auto', bottom: 'auto', width: `${rect.value.w}px` }
    : {}
)
function currentRect() {
  const b = dockEl.value?.getBoundingClientRect()
  return b ? { x: b.left, y: b.top, w: b.width } : { x: 20, y: 20, w: 680 }
}

let dragStop: (() => void) | null = null
function track(onMove: (dx: number, dy: number) => void, ev: PointerEvent) {
  const sx = ev.clientX
  const sy = ev.clientY
  moving.value = true
  const move = (e: PointerEvent) => onMove(e.clientX - sx, e.clientY - sy)
  const up = () => {
    moving.value = false
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    dragStop = null
    saveRect()
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
  dragStop = up
}
function startMove(ev: PointerEvent) {
  if (ev.button !== 0 || (ev.target as HTMLElement).closest('button')) return
  const base = currentRect()
  track((dx, dy) => (rect.value = clampRect({ x: base.x + dx, y: base.y + dy, w: base.w })), ev)
}
function startResize(ev: PointerEvent) {
  const base = currentRect()
  track((dx) => (rect.value = clampRect({ x: base.x, y: base.y, w: base.w + dx })), ev)
}
function onWindowResize() {
  if (rect.value) rect.value = clampRect(rect.value)
}
window.addEventListener('resize', onWindowResize)
onBeforeUnmount(() => {
  dragStop?.()
  window.removeEventListener('resize', onWindowResize)
})

watch(
  () => dock.showOverflowModal,
  (open) => {
    if (open) {
      checkedOverflow.value = dock.pendingOverflowCandidates.slice(0, 4).map((c) => c.seatId)
    }
  }
)
</script>

<template>
  <div v-if="dock.streams.length > 0" ref="dockEl" class="xh-video-dock" :class="{ 'is-min': dock.minimized, 'is-moving': moving }" :style="dockStyle">
    <div class="dock-head" title="拖动标题栏移动窗口" @pointerdown="startMove">
      <div class="title">
        <Video :size="15" />
        <span>实时调阅窗（{{ dock.streams.length }} / 4 路）</span>
      </div>
      <div class="head-actions">
        <template v-if="!dock.minimized">
          <button type="button" class="h-btn" :class="{ active: dock.layout === '1' }" title="单画面" @click="dock.layout = '1'">
            <Square :size="13" />
          </button>
          <button type="button" class="h-btn" :class="{ active: dock.layout === '1x2' }" title="双画面并排" @click="dock.layout = '1x2'">
            <Columns2 :size="13" />
          </button>
          <button type="button" class="h-btn" :class="{ active: dock.layout === '2x2' }" title="四宫格" @click="dock.layout = '2x2'">
            <Grid2x2 :size="13" />
          </button>
        </template>
        <button type="button" class="h-btn" :title="dock.minimized ? '展开' : '最小化'" @click="dock.minimized = !dock.minimized">
          <Maximize2 v-if="dock.minimized" :size="13" />
          <Minus v-else :size="13" />
        </button>
        <button type="button" class="h-btn danger" title="全部关闭" @click="dock.closeAll()">
          <X :size="14" />
        </button>
      </div>
    </div>

    <div v-show="!dock.minimized" class="dock-grid" :class="`grid-${dock.layout}`">
      <div
        v-for="item in dock.streams"
        :key="item.seatId"
        class="stream-tile"
        :class="{ 'is-danger': item.severity === 'danger' }"
      >
        <button type="button" class="tile-close" title="关闭该路画面" @click="dock.closeSeat(item.seatId)">
          <X :size="12" />
        </button>
        <NvrPlayer
          :contest-id="contest.currentContestId"
          :seat-id="item.seatId"
          :team-name="item.teamName"
          compact
        />
      </div>
    </div>
    <div v-show="!dock.minimized" class="dock-resize" title="拖动调整大小" @pointerdown.stop.prevent="startResize" />
  </div>

  <!-- >4 seats overflow picker (Doc 06 §2.4) -->
  <NModal v-model:show="dock.showOverflowModal">
    <div class="dock-modal">
      <h3>最多同时调阅 4 路画面</h3>
      <p>你框选了 {{ dock.pendingOverflowCandidates.length }} 个机位，系统已优先勾选异常机位，请保留最多 4 个：</p>
      <NCheckboxGroup v-model:value="checkedOverflow" :max="4">
        <div class="cand-list">
          <label v-for="c in dock.pendingOverflowCandidates" :key="c.seatId" class="cand-row">
            <NCheckbox :value="c.seatId" />
            <span class="mono">{{ c.seatId }}</span>
            <span>{{ c.teamName || '未入座' }}</span>
            <span v-if="c.severity === 'danger'" class="sev danger">高危</span>
            <span v-else-if="c.severity === 'warn'" class="sev warn">可疑</span>
          </label>
        </div>
      </NCheckboxGroup>
      <div class="m-foot">
        <button type="button" class="xh-btn" @click="dock.showOverflowModal = false">取消</button>
        <button
          type="button"
          class="xh-btn xh-btn-primary"
          :disabled="checkedOverflow.length === 0"
          @click="dock.confirmOverflowSelection(checkedOverflow)"
        >
          调阅所选（{{ checkedOverflow.length }} 路）
        </button>
      </div>
    </div>
  </NModal>

  <!-- Replace 1 of 4 streams modal -->
  <NModal v-model:show="dock.showReplaceModal">
    <div class="dock-modal">
      <h3>调阅窗口已满（4 / 4）</h3>
      <p>请选择要替换为 <strong>{{ dock.pendingReplaceTarget?.seatId }}</strong> 的现有画面：</p>
      <div class="cand-list">
        <button
          v-for="(s, idx) in dock.streams"
          :key="s.seatId"
          type="button"
          class="replace-row"
          @click="dock.replaceStreamAt(idx)"
        >
          <span>替换窗口 {{ idx + 1 }}：<strong>{{ s.seatId }}</strong> {{ s.teamName || '' }}</span>
          <span class="rep-act">替换此路</span>
        </button>
      </div>
      <div class="m-foot">
        <button type="button" class="xh-btn" @click="dock.showReplaceModal = false">取消</button>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.xh-video-dock {
  position: fixed;
  right: 20px;
  bottom: 20px;
  z-index: 60;
  width: min(680px, 92vw);
  background: #0b1220;
  border: 1px solid #334155;
  border-radius: 12px;
  box-shadow: 0 20px 44px rgba(2, 6, 23, 0.55);
  overflow: hidden;
}
.xh-video-dock.is-min {
  width: 280px !important;
}
.xh-video-dock.is-moving {
  user-select: none;
}
.dock-resize {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 18px;
  height: 18px;
  cursor: nwse-resize;
  z-index: 6;
  background: linear-gradient(135deg, transparent 50%, #475569 50%, #475569 60%, transparent 60%, transparent 72%, #475569 72%, #475569 82%, transparent 82%);
}
.dock-head {
  height: 36px;
  padding: 0 12px;
  background: #0f172a;
  border-bottom: 1px solid #1e293b;
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: #e2e8f0;
  font-size: 12.5px;
  font-weight: 600;
  cursor: move;
  touch-action: none;
}
.title {
  display: flex;
  align-items: center;
  gap: 6px;
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}
.h-btn {
  width: 24px;
  height: 24px;
  border-radius: 5px;
  border: none;
  background: transparent;
  color: #94a3b8;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.h-btn:hover, .h-btn.active {
  background: #1e293b;
  color: #fff;
}
.h-btn.danger:hover {
  background: rgba(239, 68, 68, 0.2);
  color: #f87171;
}
.dock-grid {
  max-height: calc(100vh - 90px);
  overflow-y: auto;
  padding: 8px;
  display: grid;
  gap: 8px;
}
.grid-1 { grid-template-columns: 1fr; }
.grid-1x2 { grid-template-columns: 1fr 1fr; }
.grid-2x2 { grid-template-columns: 1fr 1fr; }
.stream-tile {
  position: relative;
  border-radius: 10px;
}
.stream-tile.is-danger {
  box-shadow: 0 0 0 2px #ef4444;
}
.tile-close {
  position: absolute;
  top: 6px;
  right: 6px;
  z-index: 5;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: none;
  background: rgba(15, 23, 42, 0.8);
  color: #cbd5e1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.tile-close:hover { background: #ef4444; color: #fff; }
.dock-modal {
  width: min(460px, 92vw);
  background: var(--bg-surface);
  border-radius: 14px;
  padding: 20px 22px;
  border: 1px solid var(--line);
}
.dock-modal h3 { margin: 0 0 6px; font-size: 16px; }
.dock-modal p { margin: 0 0 12px; font-size: 13px; color: var(--fg-2); }
.cand-list {
  max-height: 260px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.cand-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  font-size: 13px;
  cursor: pointer;
}
.sev {
  margin-left: auto;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
}
.sev.danger { background: var(--danger-soft); color: var(--danger); }
.sev.warn { background: var(--warn-soft); color: #b45309; }
.replace-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--bg-subtle);
  cursor: pointer;
  font-size: 13px;
}
.replace-row:hover {
  border-color: var(--brand);
  background: var(--brand-soft);
}
.rep-act { color: var(--brand); font-weight: 600; font-size: 12px; }
.m-foot {
  margin-top: 16px;
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
