<script setup lang="ts">
/** 标签输入（原型 .chips）：回车 / 逗号 / 粘贴多行添加，逐项校验，格式不对的项标红保留，方便就地改正。 */
import { ref } from 'vue'
import { Check, X } from 'lucide-vue-next'

const props = defineProps<{ placeholder?: string; validate?: (v: string) => boolean; disabled?: boolean }>()
const model = defineModel<string[]>({ required: true })
const draft = ref('')

function add(raw: string) {
  const parts = raw.split(/[\n,，;；\s]+/).map((s) => s.trim()).filter(Boolean)
  if (!parts.length) return
  const next = [...model.value]
  for (const p of parts) if (!next.includes(p)) next.push(p)
  model.value = next
  draft.value = ''
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' || e.key === ',' || e.key === '，') {
    e.preventDefault()
    add(draft.value)
  } else if (e.key === 'Backspace' && !draft.value && model.value.length) {
    model.value = model.value.slice(0, -1)
  }
}
function onPaste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text') || ''
  if (/[\n,，;；]/.test(text)) {
    e.preventDefault()
    add(draft.value + text)
  }
}
/** 点击标签把它放回输入框修改 */
function edit(i: number) {
  if (props.disabled) return
  draft.value = model.value[i]
  model.value = model.value.filter((_, j) => j !== i)
}
const ok = (v: string) => !props.validate || props.validate(v)
</script>

<template>
  <div class="chips" :class="{ disabled }" @click="($refs.inp as HTMLInputElement | undefined)?.focus()">
    <span v-for="(v, i) in model" :key="v" class="chip" :class="{ bad: !ok(v), ok: validate && ok(v) }" :title="ok(v) ? '点击修改' : '格式不正确，点击修改'" @click.stop="edit(i)">
      <Check v-if="validate && ok(v)" :size="13" class="ic" />{{ v }}
      <button v-if="!disabled" type="button" class="x" aria-label="移除" @click.stop="model = model.filter((_, j) => j !== i)"><X :size="13" /></button>
    </span>
    <input v-if="!disabled" ref="inp" v-model="draft" :placeholder="model.length ? '' : placeholder" @keydown="onKey" @paste="onPaste" @blur="add(draft)" />
  </div>
</template>

<style scoped>
.chips { display: flex; flex-wrap: wrap; gap: 6px; padding: 6px 8px; min-height: 40px; border: 1px solid var(--border-strong); border-radius: var(--radius-md); background: #fff; align-items: center; cursor: text; }
.chips:focus-within { border-color: var(--brand-500); box-shadow: 0 0 0 3px var(--brand-100); }
.chips.disabled { background: var(--gray-25); cursor: default; }
.chip { display: inline-flex; align-items: center; gap: 4px; height: 26px; padding: 0 4px 0 10px; border-radius: 6px; background: var(--gray-100); font-family: var(--font-mono); font-size: 12.5px; cursor: pointer; }
.chip .ic { color: var(--ok); }
.chip .x { width: 18px; height: 18px; display: grid; place-items: center; border: 0; background: transparent; border-radius: 4px; cursor: pointer; color: var(--text-3); padding: 0; }
.chip .x:hover { background: var(--gray-200); color: var(--text-1); }
.chip.bad { background: var(--danger-bg); color: #b42318; box-shadow: 0 0 0 1px var(--danger-border) inset; }
.chips input { border: 0; outline: none; flex: 1; min-width: 160px; font: inherit; font-size: 13px; height: 26px; background: transparent; }
</style>
