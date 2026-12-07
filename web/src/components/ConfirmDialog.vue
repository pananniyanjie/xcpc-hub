<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { NModal, NInput } from 'naive-ui'
import { AlertTriangle, ShieldAlert } from 'lucide-vue-next'

const props = defineProps<{
  show: boolean
  title: string
  description?: string
  scopeSummary?: string
  risk?: 'medium' | 'high'
  confirmKeyword?: string
  useHoldToConfirm?: boolean
  confirmText?: string
  cancelText?: string
  loading?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:show', v: boolean): void
  (e: 'confirm'): void
}>()

const typedKeyword = ref('')
const holdProgress = ref(0)
let holdTimer: ReturnType<typeof setInterval> | null = null

const expectedWord = computed(() => props.confirmKeyword || '确认')

const canSubmit = computed(() => {
  if (props.loading) return false
  if (props.risk === 'high' && !props.useHoldToConfirm) {
    return typedKeyword.value.trim() === expectedWord.value
  }
  return true
})

watch(
  () => props.show,
  (val) => {
    if (val) {
      typedKeyword.value = ''
      stopHold()
    }
  }
)

function startHold() {
  if (props.loading) return
  stopHold()
  const startedAt = Date.now()
  holdTimer = setInterval(() => {
    const pct = Math.min(100, ((Date.now() - startedAt) / 2000) * 100)
    holdProgress.value = pct
    if (pct >= 100) {
      stopHold()
      emit('confirm')
    }
  }, 40)
}

function stopHold() {
  if (holdTimer) {
    clearInterval(holdTimer)
    holdTimer = null
  }
  holdProgress.value = 0
}

onBeforeUnmount(() => stopHold())
</script>

<template>
  <NModal :show="show" @update:show="(v) => emit('update:show', v)">
    <div class="xh-confirm-card" role="dialog" aria-modal="true">
      <div class="head">
        <div class="icon-badge" :class="risk === 'high' ? 'is-high' : 'is-med'">
          <ShieldAlert v-if="risk === 'high'" :size="20" />
          <AlertTriangle v-else :size="20" />
        </div>
        <div>
          <h3 class="title">{{ title }}</h3>
          <p v-if="description" class="desc">{{ description }}</p>
        </div>
      </div>

      <div v-if="scopeSummary" class="scope-box">
        <span class="scope-label">影响范围</span>
        <span class="scope-val">{{ scopeSummary }}</span>
      </div>

      <slot />

      <div v-if="risk === 'high' && !useHoldToConfirm" class="keyword-box">
        <label class="kw-label">
          请输入 <strong>{{ expectedWord }}</strong> 以继续执行
        </label>
        <NInput v-model:value="typedKeyword" :placeholder="`输入“${expectedWord}”`" />
      </div>

      <div class="foot">
        <button type="button" class="xh-btn" :disabled="loading" @click="emit('update:show', false)">
          {{ cancelText || '取消' }}
        </button>

        <button
          v-if="risk === 'high' && useHoldToConfirm"
          type="button"
          class="xh-btn xh-btn-danger hold-btn"
          :disabled="loading"
          @mousedown="startHold"
          @mouseup="stopHold"
          @mouseleave="stopHold"
          @touchstart.prevent="startHold"
          @touchend="stopHold"
        >
          <span class="hold-fill" :style="{ width: `${holdProgress}%` }" />
          <span class="hold-text">{{ loading ? '执行中…' : confirmText || '按住 2 秒确认' }}</span>
        </button>

        <button
          v-else
          type="button"
          class="xh-btn"
          :class="risk === 'high' ? 'xh-btn-danger' : 'xh-btn-primary'"
          :disabled="!canSubmit"
          @click="emit('confirm')"
        >
          {{ loading ? '处理中…' : confirmText || '确认执行' }}
        </button>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.xh-confirm-card {
  width: min(460px, 92vw);
  background: var(--bg-surface);
  border-radius: 14px;
  border: 1px solid var(--line);
  box-shadow: var(--shadow-lg);
  padding: 22px 24px 18px;
}
.head {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}
.icon-badge {
  width: 38px;
  height: 38px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.icon-badge.is-med { background: var(--warn-soft); color: var(--warn); }
.icon-badge.is-high { background: var(--danger-soft); color: var(--danger); }
.title {
  margin: 0 0 4px;
  font-size: 16px;
  font-weight: 600;
  color: var(--fg-1);
}
.desc {
  margin: 0;
  font-size: 13px;
  color: var(--fg-2);
  line-height: 1.55;
}
.scope-box {
  margin-top: 14px;
  padding: 10px 12px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  border-radius: 8px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  font-size: 13px;
}
.scope-label { color: var(--fg-3); }
.scope-val { font-weight: 600; color: var(--fg-1); }
.keyword-box {
  margin-top: 14px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.kw-label { font-size: 13px; color: var(--fg-2); }
.kw-label strong { color: var(--danger); font-family: var(--font-mono); }
.foot {
  margin-top: 20px;
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
.hold-btn {
  position: relative;
  overflow: hidden;
  user-select: none;
}
.hold-fill {
  position: absolute;
  inset: 0 auto 0 0;
  background: rgba(0, 0, 0, 0.24);
  transition: width 0.04s linear;
}
.hold-text { position: relative; z-index: 1; }
</style>
