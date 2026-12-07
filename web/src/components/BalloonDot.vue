<script setup lang="ts">
import { computed } from 'vue'

/** 气球色块（原型 .balloon）：题目颜色圆点 + 题号。题目未配置颜色时按题号取默认色。 */
const DEFAULT_PALETTE = ['#f04438', '#f79009', '#fac515', '#12b76a', '#2e90fa', '#7a5af8', '#ee46bc', '#06aed4', '#a15c07', '#84cc16', '#6366f1', '#14b8a6']

const props = defineProps<{ label: string; color?: string; size?: number; title?: string }>()

const bg = computed(() => {
  if (props.color && props.color.trim()) return props.color
  const code = (props.label || 'A').charCodeAt(0) - 65
  const n = DEFAULT_PALETTE.length
  return DEFAULT_PALETTE[((code % n) + n) % n]
})
const px = computed(() => props.size || 26)
</script>

<template>
  <!-- 尺寸与颜色是数据驱动的，必须用行内样式 -->
  <span
    class="balloon-dot"
    :style="{ backgroundColor: bg, width: `${px}px`, height: `${px}px`, fontSize: `${Math.max(11, Math.round(px * 0.5))}px` }"
    :title="title || `题目 ${label}`"
  >{{ label }}</span>
</template>

<style scoped>
.balloon-dot {
  display: inline-grid;
  place-items: center;
  flex: none;
  border-radius: 50%;
  color: #fff;
  font-weight: 700;
  /* 浅色气球（白/黄）上也能看清题号：黑描边文字 + 深色外圈 */
  box-shadow: inset 0 -2px 0 rgba(0, 0, 0, 0.15), 0 0 0 1.5px rgba(16, 24, 40, 0.85);
  text-shadow: 0 0 2px rgba(0, 0, 0, 0.9), 0 0 1px #000;
  user-select: none;
}
</style>
