<script setup lang="ts">
import { ref } from 'vue'
import { X } from 'lucide-vue-next'

const props = defineProps<{
  modelValue: string[]
  placeholder?: string
  validate?: (tag: string) => string | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: string[]): void
}>()

const draft = ref('')
const errorMsg = ref('')

function commitDraft(raw: string) {
  const parts = raw
    .split(/[\n,，;；\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (!parts.length) return

  const next = [...(props.modelValue || [])]
  for (const p of parts) {
    if (props.validate) {
      const err = props.validate(p)
      if (err) {
        errorMsg.value = err
        return
      }
    }
    if (!next.includes(p)) {
      next.push(p)
    }
  }
  errorMsg.value = ''
  draft.value = ''
  emit('update:modelValue', next)
}

function onKeydown(ev: KeyboardEvent) {
  if (ev.key === 'Enter' || ev.key === ',') {
    ev.preventDefault()
    commitDraft(draft.value)
  } else if (ev.key === 'Backspace' && !draft.value && props.modelValue?.length) {
    const next = props.modelValue.slice(0, -1)
    emit('update:modelValue', next)
  }
}

function onPaste(ev: ClipboardEvent) {
  const text = ev.clipboardData?.getData('text') || ''
  if (text.includes('\n') || text.includes(',') || text.includes(' ')) {
    ev.preventDefault()
    commitDraft(text)
  }
}

function removeTag(idx: number) {
  const next = [...(props.modelValue || [])]
  next.splice(idx, 1)
  emit('update:modelValue', next)
}
</script>

<template>
  <div class="xh-tag-input-wrap">
    <div class="xh-tag-box">
      <span v-for="(tag, idx) in modelValue" :key="tag + idx" class="tag">
        <span class="txt">{{ tag }}</span>
        <button type="button" class="rm" title="移除" @click="removeTag(idx)">
          <X :size="12" />
        </button>
      </span>
      <input
        v-model="draft"
        type="text"
        class="inp"
        :placeholder="modelValue?.length ? '继续添加…' : placeholder || '输入后按回车添加，支持多行粘贴'"
        @keydown="onKeydown"
        @paste="onPaste"
        @blur="commitDraft(draft)"
      />
    </div>
    <div v-if="errorMsg" class="err">{{ errorMsg }}</div>
  </div>
</template>

<style scoped>
.xh-tag-input-wrap { display: flex; flex-direction: column; gap: 4px; }
.xh-tag-box {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-height: 38px;
  padding: 5px 8px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--bg-surface);
}
.xh-tag-box:focus-within {
  border-color: var(--brand);
  box-shadow: 0 0 0 3px var(--brand-soft);
}
.tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 6px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  font-size: 12.5px;
  font-family: var(--font-mono);
  color: var(--fg-1);
}
.rm {
  border: none;
  background: transparent;
  color: var(--fg-3);
  cursor: pointer;
  padding: 0;
  display: inline-flex;
}
.rm:hover { color: var(--danger); }
.inp {
  flex: 1;
  min-width: 150px;
  border: none;
  outline: none;
  background: transparent;
  font-size: 13px;
  color: var(--fg-1);
}
.err {
  font-size: 12px;
  color: var(--danger);
}
</style>
