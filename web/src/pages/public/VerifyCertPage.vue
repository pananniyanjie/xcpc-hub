<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { NInput } from 'naive-ui'
import { BadgeCheck, ShieldAlert } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { formatDateTimeCN } from '@/app/i18n/enums'

const route = useRoute()

const code = ref((route.query.code as string) || '')
const cert = ref<any | null>(null)
const errorMsg = ref('')
const loading = ref(false)
const isRevoked = computed(() => cert.value?.revoked === true || cert.value?.status === 'revoked' || cert.value?.authentic === false)

async function verifyNow() {
  if (!code.value.trim()) return
  loading.value = true
  errorMsg.value = ''
  cert.value = null
  try {
    cert.value = await api.get<any>(`/api/v1/verify/certificate/${encodeURIComponent(code.value.trim())}`)
  } catch (err: any) {
    errorMsg.value = err?.status === 404
      ? '未找到证书，请核对编号后重试。'
      : err?.message || '证书核验失败，请稍后重试。'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  if (code.value) verifyNow()
})
</script>

<template>
  <div class="verify-page">
    <div class="xh-card v-box">
      <h2>证书核验</h2>
      <p>输入证书右下角的编号。</p>
      <div class="s-row">
        <NInput v-model:value="code" size="large" aria-label="证书编号" @keydown.enter="verifyNow" />
        <button type="button" class="xh-btn xh-btn-primary" :disabled="loading" @click="verifyNow">
          {{ loading ? '核验中…' : '核验证书' }}
        </button>
      </div>

      <div v-if="errorMsg" class="res-box invalid">
        <ShieldAlert :size="24" />
        <div>
          <strong>核验失败</strong>
          <p>{{ errorMsg }}</p>
        </div>
      </div>

      <div v-if="cert" class="res-box" :class="isRevoked ? 'invalid' : 'valid'">
        <ShieldAlert v-if="isRevoked" :size="28" />
        <BadgeCheck v-else :size="28" />
        <div class="meta">
          <strong>{{ isRevoked ? '证书已撤销' : '证书有效' }}</strong>
          <div class="kv"><span>证书编号</span><span class="mono">{{ cert.code }}</span></div>
          <div v-if="cert.contest_name" class="kv"><span>赛事</span><span>{{ cert.contest_name }}</span></div>
          <div class="kv"><span>获奖者</span><span>{{ cert.recipient_name || cert.team_name }}</span></div>
          <div class="kv"><span>院校</span><span>{{ cert.organization || cert.org_name || '—' }}</span></div>
          <div class="kv"><span>奖项</span><strong>{{ cert.citation || cert.award_name || cert.medal || '—' }}</strong></div>
          <div class="kv"><span>签发日期</span><span>{{ formatDateTimeCN(cert.issued_at || cert.created_at) }}</span></div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.verify-page { max-width: 640px; margin: 0 auto; }
.v-box { padding: 28px; display: flex; flex-direction: column; gap: 14px; }
.v-box h2 { margin: 0; font-size: 20px; font-weight: 800; }
.v-box p { margin: -6px 0 4px; font-size: 13px; color: var(--fg-3); }
.s-row { display: flex; gap: 8px; }
.res-box {
  margin-top: 8px;
  padding: 18px;
  border-radius: 12px;
  display: flex;
  align-items: flex-start;
  gap: 14px;
}
.res-box.valid { background: #f0fdf4; border: 1px solid rgba(22, 163, 112, 0.35); color: #065f46; }
.res-box.invalid { background: #fef2f2; border: 1px solid rgba(220, 38, 38, 0.35); color: #991b1b; }
.meta { flex: 1; display: flex; flex-direction: column; gap: 6px; font-size: 13.5px; }
.kv { display: flex; gap: 8px; color: var(--fg-1); }
.kv span:first-child { color: var(--fg-3); width: 82px; }
</style>
