<script setup lang="ts">
/** 页头：面包屑分组 + 标题 + 右侧操作区（原型 .page-header） */
defineProps<{ title: string; crumb?: string }>()
</script>

<template>
  <div class="mb-5 flex flex-wrap items-end justify-between gap-4">
    <div class="min-w-0">
      <div v-if="crumb" class="mb-1 text-[13px] text-ink-3">{{ crumb }}</div>
      <div class="flex items-center gap-2.5">
        <h1 class="m-0 text-xl leading-7 font-semibold text-ink-1">{{ title }}</h1>
        <slot name="title-extra" />
      </div>
    </div>
    <div v-if="$slots.actions" class="flex flex-wrap items-center gap-2">
      <slot name="actions" />
    </div>
  </div>
</template>
