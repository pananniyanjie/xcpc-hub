<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  Bell,
  Camera,
  LayoutGrid,
  ListTodo,
  MessageSquare,
  RefreshCw,
  ScanLine,
  ShieldCheck,
  Trophy,
  User,
  Users,
  WifiOff,
} from 'lucide-vue-next'
import { useSessionStore } from '@/app/stores/session'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useTerms } from '@/app/i18n/useTerms'
import '@/app/theme/mobile.css'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const contest = useContestStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()
const { terms } = useTerms()

let wakeLockSentinel: any = null

async function acquireWakeLock() {
  try {
    if ('wakeLock' in navigator && document.visibilityState === 'visible') {
      wakeLockSentinel = await (navigator as any).wakeLock.request('screen')
    }
  } catch {
    // Supported gracefully when denied
  }
}

onMounted(() => {
  contest.refreshContests()
  contest.syncServerClock()
  realtime.connect()
  acquireWakeLock()
  document.addEventListener('visibilitychange', acquireWakeLock)
})

onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', acquireWakeLock)
  wakeLockSentinel?.release?.().catch?.(() => {})
})

const isCoachOnly = computed(() =>
  session.hasPerm('coach.view') &&
  !session.hasPerm(['balloon.deliver', 'print.view', 'proctor.wall', 'photo.upload', 'overview.view']),
)

/** “任务”栏指向当前账号的主要工作页（多角色时按优先级取第一个） */
const taskTab = computed(() => {
  if (session.hasPerm('balloon.deliver')) return { path: '/m/runner', label: '任务', icon: ListTodo }
  if (session.hasPerm('proctor.wall')) return { path: '/m/proctor', label: '机房', icon: ShieldCheck }
  if (session.hasPerm('photo.upload')) return { path: '/m/photo', label: '拍摄', icon: Camera }
  if (session.hasPerm('overview.view')) return { path: '/m/overview', label: '赛况', icon: Activity }
  return { path: '/m', label: '任务', icon: ListTodo }
})

function isActive(path: string) {
  if (path === '/m') return route.path === '/m'
  return route.path.startsWith(path)
}
</script>

<template>
  <div class="xh-mobile-shell">
    <div v-if="!realtime.connected && realtime.everConnected" class="reconnect-strip">
      <WifiOff :size="14" />
      <span>连接已断开，正在重连</span>
    </div>
    <button
      v-if="notify.pendingSyncCount > 0"
      type="button"
      class="sync-strip"
      :disabled="notify.syncingOffline"
      @click="notify.flushOfflineQueue()"
    >
      <RefreshCw :size="13" :class="{ spin: notify.syncingOffline }" />
      <span>有 {{ notify.pendingSyncCount }} 条操作待同步，点击立即同步</span>
    </button>

    <main class="m-main">
      <RouterView />
    </main>

    <nav class="m-tabbar" aria-label="移动端主导航">
      <template v-if="isCoachOnly">
        <button type="button" class="t" :class="{ active: isActive('/m/coach') }" @click="router.push('/m/coach')">
          <Users :size="22" /><span>{{ terms.entry }}</span>
        </button>
        <button type="button" class="t" @click="router.push('/board')">
          <Trophy :size="22" /><span>榜单</span>
        </button>
      </template>
      <template v-else>
        <button type="button" class="t" :class="{ active: taskTab.path !== '/m' && isActive(taskTab.path) }" @click="router.push(taskTab.path)">
          <component :is="taskTab.icon" :size="22" /><span>{{ taskTab.label }}</span>
        </button>
        <button type="button" class="t" :class="{ active: isActive('/m/inbox') }" @click="router.push('/m/inbox')">
          <MessageSquare :size="22" /><span>消息</span>
          <i v-if="notify.unreadCount > 0" class="dot">{{ notify.unreadCount > 99 ? '99+' : notify.unreadCount }}</i>
        </button>
      </template>

      <button type="button" class="t" aria-label="扫码" @click="router.push('/m/scan')">
        <span class="scan-fab" :class="{ active: isActive('/m/scan') }"><ScanLine :size="26" /></span>
      </button>

      <button v-if="isCoachOnly" type="button" class="t" :class="{ active: isActive('/m/inbox') }" @click="router.push('/m/inbox')">
        <Bell :size="22" /><span>通知</span>
        <i v-if="notify.unreadCount > 0" class="dot">{{ notify.unreadCount > 99 ? '99+' : notify.unreadCount }}</i>
      </button>
      <button v-else type="button" class="t" :class="{ active: isActive('/m') }" @click="router.push('/m')">
        <LayoutGrid :size="22" /><span>工作台</span>
      </button>

      <button type="button" class="t" :class="{ active: isActive('/m/me') }" @click="router.push('/m/me')">
        <User :size="22" /><span>我的</span>
      </button>
    </nav>
  </div>
</template>

<style scoped>
.xh-mobile-shell {
  min-height: 100dvh;
  max-width: 540px;
  margin: 0 auto;
  background: var(--bg-app);
  display: flex;
  flex-direction: column;
  box-shadow: 0 0 0 1px var(--border);
}
.reconnect-strip {
  background: #fef3c7;
  color: #92400e;
  font-size: 12px;
  padding: 6px 12px;
  display: flex;
  align-items: center;
  gap: 6px;
}
.sync-strip {
  display: flex;
  align-items: center;
  gap: 6px;
  border: 0;
  background: var(--warn-bg);
  color: #b54708;
  font-size: 12px;
  font-weight: 600;
  padding: 7px 12px;
  text-align: left;
  cursor: pointer;
}
.spin { animation: xh-spin 1s linear infinite; }
@keyframes xh-spin { to { transform: rotate(360deg); } }

.m-main {
  flex: 1;
  padding-bottom: calc(76px + env(safe-area-inset-bottom, 0px));
}
.m-tabbar {
  position: fixed;
  bottom: 0;
  left: 50%;
  transform: translateX(-50%);
  width: 100%;
  max-width: 540px;
  height: calc(60px + env(safe-area-inset-bottom, 0px));
  padding-bottom: env(safe-area-inset-bottom, 0px);
  background: rgba(255, 255, 255, 0.96);
  backdrop-filter: blur(8px);
  border-top: 1px solid var(--border);
  display: flex;
  z-index: 30;
}
.t {
  flex: 1;
  border: 0;
  background: transparent;
  color: var(--text-3);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  font-size: 11px;
  position: relative;
  cursor: pointer;
}
.t.active { color: var(--brand-500); }
.scan-fab {
  width: 52px;
  height: 52px;
  border-radius: 50%;
  background: var(--brand-500);
  color: #fff;
  display: grid;
  place-items: center;
  margin-top: -26px;
  box-shadow: 0 6px 16px rgba(51, 112, 255, 0.4);
}
.scan-fab.active { background: var(--brand-600); }
.dot {
  position: absolute;
  top: 6px;
  left: 54%;
  min-width: 16px;
  height: 16px;
  border-radius: 8px;
  background: var(--danger);
  color: #fff;
  font-size: 10px;
  font-style: normal;
  line-height: 16px;
  text-align: center;
  padding: 0 4px;
  box-sizing: border-box;
}
</style>
