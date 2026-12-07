<script setup lang="ts">
import { computed } from 'vue'
import { Minus, Plus } from 'lucide-vue-next'

/**
 * Human-friendly Hour + Minute Duration Input (Doc 04 §7.2 & G-05).
 * modelValue is total seconds; users never type raw seconds or HH:MM:SS strings.
 */
const props = defineProps<{
  modelValue: number
  stepMinutes?: number
  minSeconds?: number
  maxSeconds?: number
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: number): void
}>()

const stepMin = computed(() => props.stepMinutes || 15)
const hours = computed(() => Math.floor(Math.max(0, props.modelValue || 0) / 3600))
const minutes = computed(() => Math.round((Math.max(0, props.modelValue || 0) % 3600) / 60))

function clampAndEmit(totalSec: number) {
  const minS = props.minSeconds ?? 0
  const maxS = props.maxSeconds ?? 86400 * 3
  emit('update:modelValue', Math.min(maxS, Math.max(minS, Math.round(totalSec))))
}

function setHours(val: number) {
  const h = Math.max(0, Math.floor(Number.isNaN(val) ? 0 : val))
  clampAndEmit(h * 3600 + minutes.value * 60)
}

function setMinutes(val: number) {
  const m = Math.max(0, Math.floor(Number.isNaN(val) ? 0 : val))
  clampAndEmit(hours.value * 3600 + m * 60)
}

function stepBy(deltaMin: number) {
  clampAndEmit((props.modelValue || 0) + deltaMin * 60)
}
</script>

<template>
  <div class="xh-duration-input">
    <button type="button" class="step-btn" title="减少时长" @click="stepBy(-stepMin)">
      <Minus :size="14" />
    </button>

    <label class="num-group">
      <input
        type="number"
        min="0"
        max="72"
        :value="hours"
        @input="setHours(Number(($event.target as HTMLInputElement).value))"
      />
      <span class="unit">小时</span>
    </label>

    <label class="num-group">
      <input
        type="number"
        min="0"
        max="59"
        :step="stepMin"
        :value="minutes"
        @input="setMinutes(Number(($event.target as HTMLInputElement).value))"
      />
      <span class="unit">分钟</span>
    </label>

    <button type="button" class="step-btn" title="增加时长" @click="stepBy(stepMin)">
      <Plus :size="14" />
    </button>
  </div>
</template>

<style scoped>
.xh-duration-input {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 6px;
  background: var(--bg-surface);
  border: 1px solid var(--line);
  border-radius: 8px;
  height: 34px;
}
.step-btn {
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: 1px solid var(--line);
  background: var(--bg-subtle);
  color: var(--fg-2);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.step-btn:hover {
  background: var(--bg-hover);
  color: var(--fg-1);
}
.num-group {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.num-group input {
  width: 44px;
  border: none;
  outline: none;
  text-align: right;
  font-family: var(--font-mono);
  font-size: 13.5px;
  font-weight: 600;
  color: var(--fg-1);
  background: transparent;
}
.unit {
  font-size: 12px;
  color: var(--fg-3);
}
</style>
