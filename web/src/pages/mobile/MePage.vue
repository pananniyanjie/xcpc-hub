<script setup lang="ts">
import { useRouter } from 'vue-router'
import { NSwitch } from 'naive-ui'
import { LogOut, RefreshCw } from 'lucide-vue-next'
import { useSessionStore } from '@/app/stores/session'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'

const router = useRouter()
const session = useSessionStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()

function doLogout() {
  session.logout()
  realtime.disconnect()
  router.push('/login')
}
</script>

<template>
  <div>
  <div class="m-header"><h1>我的</h1></div>
  <div class="me-page m-pad">
    <div class="m-card profile-card">
      <div class="avatar">{{ session.displayName.slice(0, 1) }}</div>
      <div>
        <div class="name">{{ session.displayName }}</div>
        <div class="sub">{{ session.profile?.username }} · {{ session.roleSummary }}</div>
      </div>
    </div>

    <div class="m-card sec-card">
      <div class="row">
        <span>提示音</span>
        <NSwitch :value="notify.soundEnabled" @update:value="(v) => notify.setSoundEnabled(v)" />
      </div>
      <div class="row">
        <span>待同步 {{ notify.pendingSyncCount }} 条</span>
        <button type="button" class="btn btn-sm" :disabled="notify.pendingSyncCount === 0" @click="notify.flushOfflineQueue()">
          <RefreshCw :size="12" /> 同步记录
        </button>
      </div>
    </div>

    <button type="button" class="btn btn-danger-ghost m-btn logout-btn" @click="doLogout">
      <LogOut :size="15" />
      <span>退出登录</span>
    </button>
  </div>
  </div>
</template>

<style scoped>
.me-page { display: flex; flex-direction: column; gap: 12px; }
.me-page > .m-card { margin-bottom: 0; }
.profile-card { padding: 16px; display: flex; align-items: center; gap: 12px; }
.avatar {
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: var(--brand-100);
  color: var(--brand-700);
  font-size: 18px;
  font-weight: 800;
  display: flex;
  align-items: center;
  justify-content: center;
}
.name { font-size: 16px; font-weight: 700; }
.sub { font-size: 12.5px; color: var(--text-3); margin-top: 2px; }
.sec-card { padding: 6px 16px; }
.row { display: flex; justify-content: space-between; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--gray-100); font-size: 13.5px; }
.row:last-child { border-bottom: none; }
.sm { height: 26px; padding: 0 8px; font-size: 12px; }
.logout-btn { width: 100%; justify-content: center; height: 42px; }
</style>
