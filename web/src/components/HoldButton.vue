<script setup lang="ts">
/**
 * 长按确认按钮（原型：移动端“送达”需长按，避免误触）。
 * 按住 holdMs 毫秒后触发 confirm；提前松手取消并提示。键盘（Enter/空格）直接触发，便于无障碍操作。
 */
import { onBeforeUnmount, ref } from 'vue'

const props = withDefaults(defineProps<{ holdMs?: number; disabled?: boolean; hint?: string }>(), {
  holdMs: 700,
  disabled: false,
  hint: '请按住不放以确认',
})
const emit = defineEmits<{ (e: 'confirm'): void }>()

const progress = ref(0)
const showHint = ref(false)
let raf = 0
let start = 0
let hintTimer: ReturnType<typeof setTimeout> | null = null
let fired = false

function tick() {
  progress.value = Math.min(1, (performance.now() - start) / props.holdMs)
  if (progress.value >= 1) {
    fired = true
    raf = 0
    navigator.vibrate?.(40)
    emit('confirm')
    setTimeout(() => (progress.value = 0), 200)
    return
  }
  raf = requestAnimationFrame(tick)
}

function down(e: PointerEvent) {
  if (props.disabled || (e.pointerType === 'mouse' && e.button !== 0)) return
  ;(e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
  fired = false
  showHint.value = false
  start = performance.now()
  cancelAnimationFrame(raf)
  raf = requestAnimationFrame(tick)
}

function up() {
  if (!raf) return
  cancelAnimationFrame(raf)
  raf = 0
  if (!fired) {
    progress.value = 0
    showHint.value = true
    if (hintTimer) clearTimeout(hintTimer)
    hintTimer = setTimeout(() => (showHint.value = false), 1800)
  }
}

function onClick(e: MouseEvent) {
  // detail === 0 表示由键盘触发的 click
  if (e.detail === 0 && !props.disabled) emit('confirm')
}

onBeforeUnmount(() => {
  cancelAnimationFrame(raf)
  if (hintTimer) clearTimeout(hintTimer)
})
</script>

<template>
  <button
    type="button"
    class="hold-btn"
    :disabled="disabled"
    @pointerdown="down"
    @pointerup="up"
    @pointercancel="up"
    @pointerleave="up"
    @contextmenu.prevent
    @click="onClick"
  >
    <span class="hold-fill" :style="{ transform: `scaleX(${progress})` }" />
    <span class="hold-label"><slot /></span>
    <span v-if="showHint" class="hold-hint">{{ hint }}</span>
  </button>
</template>

<style scoped>
.hold-btn { position: relative; overflow: hidden; touch-action: none; user-select: none; -webkit-user-select: none; -webkit-touch-callout: none; }
.hold-fill { position: absolute; inset: 0; background: currentColor; opacity: 0.22; transform-origin: left center; pointer-events: none; }
.hold-label { position: relative; display: inline-flex; align-items: center; justify-content: center; gap: inherit; }
.hold-hint { position: absolute; left: 50%; bottom: 2px; transform: translateX(-50%); font-size: 11px; opacity: 0.85; white-space: nowrap; pointer-events: none; }
</style>
