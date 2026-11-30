<script setup lang="ts">
import { EIGHT_WAY_BLACK_OUTLINE } from '@xcpc/shared'

withDefaults(
  defineProps<{
    label: string
    rgb?: string
    colorName?: string
    count?: number | string
    size?: 'sm' | 'md' | 'lg'
  }>(),
  {
    rgb: '#3B82F6',
    colorName: '',
    size: 'md',
  }
)
</script>

<template>
  <span
    class="balloon-pill"
    :class="`balloon-${size}`"
    :style="{
      backgroundColor: rgb || '#3B82F6',
      textShadow: EIGHT_WAY_BLACK_OUTLINE,
    }"
    :title="colorName ? `${label} (${colorName})` : label"
  >
    <svg class="balloon-svg" viewBox="0 0 24 28" aria-hidden="true">
      <ellipse cx="12" cy="11" rx="8.5" ry="9.8" fill="rgba(255,255,255,0.26)" stroke="#000" stroke-width="1.6" />
      <ellipse cx="9" cy="7.5" rx="2.3" ry="3.4" fill="rgba(255,255,255,0.55)" />
      <path d="M10.5 21 L13.5 21 L12 23.5 Z" fill="#000" />
      <path d="M12 23.2 Q14 25.5 11.5 27.5" stroke="#000" stroke-width="1.4" fill="none" />
    </svg>
    <span class="balloon-label">{{ label }}</span>
    <span v-if="count !== undefined && count !== ''" class="balloon-count">×{{ count }}</span>
  </span>
</template>

<style scoped>
.balloon-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  color: #ffffff;
  font-weight: 900;
  letter-spacing: 0.03em;
  border: 2px solid #0f172a;
  border-radius: 999px;
  box-shadow: inset 0 2px 3px rgba(255, 255, 255, 0.35), 0 1px 2px rgba(0, 0, 0, 0.25);
  user-select: none;
  line-height: 1;
}

.balloon-sm {
  padding: 3px 8px;
  font-size: 12px;
}
.balloon-sm .balloon-svg {
  width: 13px;
  height: 15px;
}

.balloon-md {
  padding: 5px 11px;
  font-size: 14px;
}
.balloon-md .balloon-svg {
  width: 16px;
  height: 18px;
}

.balloon-lg {
  padding: 7px 15px;
  font-size: 17px;
}
.balloon-lg .balloon-svg {
  width: 20px;
  height: 23px;
}

.balloon-count {
  font-size: 0.92em;
  padding-left: 2px;
}
</style>
