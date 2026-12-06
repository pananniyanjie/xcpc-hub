<script setup lang="ts">
/** 状态点 + 文本（原型 .status）。颜色语义全系统统一：正常 / 关注 / 高危 / 离线。 */
defineProps<{
  tone?: 'ok' | 'warn' | 'danger' | 'info' | 'frozen' | 'prep' | 'purple' | 'muted'
  label: string
  pulse?: boolean
}>()

const DOT: Record<string, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-danger',
  info: 'bg-brand-500',
  frozen: 'bg-frozen',
  purple: 'bg-purple',
  prep: 'bg-idle',
  muted: 'bg-idle',
}
</script>

<template>
  <span class="inline-flex items-center gap-1.5 text-[13px] whitespace-nowrap text-ink-1">
    <i
      class="size-2 shrink-0 rounded-full"
      :class="[DOT[tone || 'muted'], { 'animate-pulse-dot': pulse }]"
      aria-hidden="true"
    />
    <span :class="tone === 'danger' ? 'font-medium text-danger-text' : tone === 'warn' ? 'text-warn-text' : ''">{{ label }}</span>
  </span>
</template>
