<script setup lang="ts">
import { computed } from 'vue'
import { STAGE_LABELS, STAGE_TONES } from '@/app/i18n/enums'

/** 赛程阶段胶囊（原型 .stage-pill） */
const props = defineProps<{ stage?: string; size?: 'sm' | 'md' }>()

const label = computed(() => STAGE_LABELS[props.stage || 'PREP'] || '筹备中')
const tone = computed(() => STAGE_TONES[props.stage || 'PREP'] || 'prep')

const TONE_CLASS: Record<string, string> = {
  ok: 'bg-ok-bg text-ok-text',
  warn: 'bg-warn-bg text-warn-text',
  danger: 'bg-danger-bg text-danger-text',
  info: 'bg-info-bg text-info-text',
  frozen: 'bg-frozen-bg text-frozen-text',
  purple: 'bg-purple-bg text-purple-text',
  prep: 'bg-gray-100 text-ink-2',
}
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium whitespace-nowrap"
    :class="[TONE_CLASS[tone] || TONE_CLASS.prep, size === 'sm' ? 'h-5' : 'h-6']"
  >
    <i class="size-1.5 rounded-full bg-current" aria-hidden="true" />
    <span>{{ label }}</span>
  </span>
</template>
