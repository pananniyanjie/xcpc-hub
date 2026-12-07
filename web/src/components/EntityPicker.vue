<script setup lang="ts">
import { computed } from 'vue'
import { NSelect } from 'naive-ui'

export interface EntityOption {
  value: string
  label: string
  sublabel?: string
}

const props = defineProps<{
  modelValue: string | string[] | null
  options: EntityOption[]
  multiple?: boolean
  placeholder?: string
  clearable?: boolean
  disabled?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: any): void
}>()

const selectOptions = computed(() =>
  (props.options || []).map((o) => ({
    value: o.value,
    label: o.sublabel ? `${o.label} · ${o.sublabel}` : o.label,
  }))
)
</script>

<template>
  <NSelect
    :value="modelValue as any"
    :options="selectOptions"
    :multiple="multiple"
    :clearable="clearable ?? true"
    :disabled="disabled"
    filterable
    :placeholder="placeholder || '搜索并选择…'"
    @update:value="(v) => emit('update:modelValue', v)"
  />
</template>
