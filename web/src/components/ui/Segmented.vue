<script setup lang="ts" generic="T extends string">
/** 分段切换（原型 .segmented）。键盘可用：作为 radiogroup，左右方向键切换。 */
const props = defineProps<{ options: { value: T; label: string }[]; ariaLabel?: string }>()
const model = defineModel<T>({ required: true })

function onKey(ev: KeyboardEvent) {
  if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return
  const idx = props.options.findIndex((o) => o.value === model.value)
  const next = (idx + (ev.key === 'ArrowRight' ? 1 : -1) + props.options.length) % props.options.length
  model.value = props.options[next].value
  ev.preventDefault()
}
</script>

<template>
  <div class="segmented" role="radiogroup" :aria-label="ariaLabel" @keydown="onKey">
    <button
      v-for="o in options"
      :key="o.value"
      type="button"
      role="radio"
      :aria-checked="model === o.value"
      :tabindex="model === o.value ? 0 : -1"
      :class="{ active: model === o.value }"
      @click="model = o.value"
    >
      {{ o.label }}
    </button>
  </div>
</template>
