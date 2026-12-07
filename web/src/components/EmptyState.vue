<script setup lang="ts">
import type { Component } from 'vue'
import { NButton } from 'naive-ui'
import { Inbox } from 'lucide-vue-next'

/** 空状态（原型 .empty） */
defineProps<{ icon?: Component; title: string; description?: string; actionLabel?: string }>()
const emit = defineEmits<{ (e: 'action'): void }>()
</script>

<template>
  <div class="px-6 py-12 text-center text-ink-3">
    <div class="mx-auto mb-3 grid size-14 place-items-center rounded-xl bg-gray-100 text-ink-4">
      <component :is="icon || Inbox" :size="26" />
    </div>
    <h4 class="m-0 mb-1 text-[15px] font-medium text-ink-1">{{ title }}</h4>
    <p v-if="description" class="mx-auto mb-4 max-w-[380px]! text-[13px]">{{ description }}</p>
    <div v-if="actionLabel || $slots.default" class="flex justify-center gap-2">
      <slot>
        <NButton type="primary" @click="emit('action')">{{ actionLabel }}</NButton>
      </slot>
    </div>
  </div>
</template>
