<script setup lang="ts">
/** 列表分页条：每页条数切换（20 / 50 / 200）、上一页 / 下一页、跳页 */
import { computed, ref, watch } from 'vue'
import { NSelect } from 'naive-ui'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import { PAGE_SIZES } from '@/app/ui/usePager'

const props = withDefaults(defineProps<{ page: number; size: number; total: number; sizes?: number[] }>(), { sizes: () => PAGE_SIZES })
const emit = defineEmits<{ (e: 'update:page', v: number): void; (e: 'update:size', v: number): void }>()
const pages = computed(() => Math.max(1, Math.ceil(props.total / props.size)))
const sizeOptions = computed(() => props.sizes.map((n) => ({ value: n, label: `${n} 条/页` })))
const jump = ref(String(props.page))
watch(() => props.page, (v) => { jump.value = String(v) })
function go(p: number) {
  const n = Math.min(pages.value, Math.max(1, Math.round(p) || 1))
  jump.value = String(n)
  if (n !== props.page) emit('update:page', n)
}
</script>

<template>
  <div class="flex items-center gap-2">
    <NSelect :value="size" size="small" class="w-[112px]!" :options="sizeOptions" aria-label="每页条数" @update:value="(v: number) => emit('update:size', v)" />
    <button type="button" class="btn btn-sm" :disabled="page <= 1" aria-label="上一页" @click="go(page - 1)"><ChevronLeft :size="15" /></button>
    <span class="flex items-center gap-1 text-[13px]">
      <input v-model="jump" class="input num h-[28px]! w-[48px]! px-1! text-center" aria-label="页码" @keydown.enter="go(Number(jump))" @blur="go(Number(jump))" />
      <span class="num text-ink-3">/ {{ pages }}</span>
    </span>
    <button type="button" class="btn btn-sm" :disabled="page >= pages" aria-label="下一页" @click="go(page + 1)"><ChevronRight :size="15" /></button>
  </div>
</template>
