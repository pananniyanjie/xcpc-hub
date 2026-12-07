<script setup lang="ts">
import type { Component } from 'vue'

/** 指标卡（原型 .card.stat）：标签 + 大号数字 + 可选进度条 + 脚注 */
defineProps<{
  label: string
  icon?: Component
  value: string | number
  unit?: string
  /** 数值着色：warn / danger 时数字变色 */
  tone?: 'default' | 'warn' | 'danger'
  /** 0–100，提供时显示进度条 */
  progress?: number
  progressTone?: 'brand' | 'ok' | 'warn' | 'danger'
}>()
defineEmits<{ click: [] }>()
</script>

<template>
  <button
    type="button"
    class="card block w-full cursor-pointer px-5 py-4 text-left transition-colors hover:border-brand-200 focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-brand-100"
    @click="$emit('click')"
  >
    <div class="flex items-center gap-1.5 text-[13px] text-ink-3">
      <component :is="icon" v-if="icon" :size="14" />
      <span>{{ label }}</span>
    </div>
    <div
      class="num mt-1 text-[28px] leading-9 font-semibold"
      :class="tone === 'warn' ? 'text-warn-text' : tone === 'danger' ? 'text-danger-text' : 'text-ink-1'"
    >
      {{ value }}<small v-if="unit" class="ml-1 text-sm font-normal text-ink-3">{{ unit }}</small>
    </div>
    <div v-if="progress !== undefined" class="progress mt-2" :class="progressTone">
      <i :style="{ width: `${Math.max(0, Math.min(100, progress))}%` }" />
    </div>
    <div v-if="$slots.foot" class="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs text-ink-3">
      <slot name="foot" />
    </div>
  </button>
</template>
