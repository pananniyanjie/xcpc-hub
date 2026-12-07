<script setup lang="ts">
import { useRouter } from 'vue-router'
import { ShieldOff, ArrowLeft } from 'lucide-vue-next'
import { useSessionStore } from '@/app/stores/session'

const router = useRouter()
const session = useSessionStore()

function goHome() {
  router.push(session.isAuthenticated ? session.defaultHome : '/')
}
</script>

<template>
  <div class="xh-forbidden-page">
    <div class="card">
      <div class="icon-box">
        <ShieldOff :size="28" />
      </div>
      <h1>无权访问</h1>
      <p>你的账号没有访问权限。请联系赛事管理员授权。</p>
      <div class="meta" v-if="session.isAuthenticated">
        当前账号 {{ session.displayName }}（{{ session.roleSummary }}）
      </div>
      <div class="actions">
        <button type="button" class="xh-btn xh-btn-primary" @click="goHome">
          <ArrowLeft :size="16" />
          <span>返回首页</span>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.xh-forbidden-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-canvas);
  padding: 24px;
}
.card {
  max-width: 420px;
  width: 100%;
  background: var(--bg-surface);
  border: 1px solid var(--line);
  border-radius: 16px;
  padding: 32px 28px;
  text-align: center;
  box-shadow: var(--shadow-md);
}
.icon-box {
  width: 56px;
  height: 56px;
  border-radius: 14px;
  background: var(--danger-soft);
  color: var(--danger);
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0 auto 16px;
}
h1 {
  margin: 0 0 8px;
  font-size: 18px;
  font-weight: 700;
  color: var(--fg-1);
}
p {
  margin: 0 0 14px;
  font-size: 13.5px;
  color: var(--fg-2);
  line-height: 1.6;
}
.meta {
  font-size: 12px;
  color: var(--fg-3);
  background: var(--bg-subtle);
  padding: 6px 10px;
  border-radius: 8px;
  margin-bottom: 20px;
}
.actions {
  display: flex;
  justify-content: center;
}
</style>
