<script setup lang="ts">
import { onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

export interface FilterChipOption {
  value: string
  label: string
  count?: number
  tone?: 'default' | 'ok' | 'warn' | 'danger' | 'info'
}

const props = defineProps<{
  modelValue: string
  options: FilterChipOption[]
  queryKey?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
}>()

const route = useRoute()
const router = useRouter()

onMounted(() => {
  if (props.queryKey) {
    const qVal = route.query[props.queryKey]
    if (typeof qVal === 'string' && props.options.some((o) => o.value === qVal)) {
      emit('update:modelValue', qVal)
    }
  }
})

watch(
  () => props.modelValue,
  (val) => {
    if (!props.queryKey) return
    const nextQuery = { ...route.query }
    if (!val || val === 'all') {
      delete nextQuery[props.queryKey]
    } else {
      nextQuery[props.queryKey] = val
    }
    router.replace({ query: nextQuery }).catch(() => {})
  }
)
</script>

<template>
  <div class="xh-filter-chips" role="tablist">
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      role="tab"
      :aria-selected="modelValue === opt.value"
      class="chip"
      :class="[`tone-${opt.tone || 'default'}`, { 'is-active': modelValue === opt.value }]"
      @click="emit('update:modelValue', opt.value)"
    >
      <span>{{ opt.label }}</span>
      <span v-if="opt.count !== undefined" class="cnt">{{ opt.count }}</span>
    </button>
  </div>
</template>

<style scoped>
.xh-filter-chips {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid var(--line);
  background: var(--bg-surface);
  color: var(--fg-2);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.14s ease;
}
.chip:hover {
  border-color: var(--line-strong);
  color: var(--fg-1);
}
.chip.is-active {
  background: var(--brand-soft);
  border-color: rgba(37, 99, 235, 0.36);
  color: var(--brand);
  font-weight: 600;
}
.chip.tone-danger.is-active {
  background: var(--danger-soft);
  border-color: rgba(220, 38, 38, 0.35);
  color: var(--danger);
}
.chip.tone-warn.is-active {
  background: var(--warn-soft);
  border-color: rgba(217, 119, 6, 0.35);
  color: #b45309;
}
.cnt {
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}
.chip.is-active .cnt {
  background: rgba(37, 99, 235, 0.14);
}
</style>
