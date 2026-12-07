<script setup lang="ts">
import { X } from 'lucide-vue-next'

defineProps<{
  count: number
  unit?: string
  summary?: string
}>()

const emit = defineEmits<{
  (e: 'clear'): void
}>()
</script>

<template>
  <Transition name="xh-bulk">
    <div v-if="count > 0" class="xh-bulk-bar" role="region" aria-label="批量操作栏">
      <div class="left">
        <span class="badge">{{ count }}</span>
        <span class="label">已选中 {{ count }} {{ unit || '项' }}</span>
        <span v-if="summary" class="summary">{{ summary }}</span>
      </div>
      <div class="actions">
        <slot />
        <button type="button" class="xh-btn xh-btn-ghost clear-btn" @click="emit('clear')">
          <X :size="15" />
          <span>取消选中</span>
        </button>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.xh-bulk-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 14px;
  background: #eff6ff;
  border: 1px solid rgba(37, 99, 235, 0.28);
  border-radius: 10px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.left {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--fg-1);
}
.badge {
  min-width: 22px;
  height: 22px;
  padding: 0 6px;
  border-radius: 6px;
  background: var(--brand);
  color: #fff;
  font-weight: 700;
  font-size: 12px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-variant-numeric: tabular-nums;
}
.label { font-weight: 600; }
.summary { color: var(--fg-3); font-size: 12px; }
.actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.clear-btn { font-size: 12px; padding: 4px 8px; }
.xh-bulk-enter-active, .xh-bulk-leave-active {
  transition: opacity 0.16s ease, transform 0.16s ease;
}
.xh-bulk-enter-from, .xh-bulk-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
