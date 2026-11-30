<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  appState,
  calibratedNowMs,
  setCurrentContestId,
  saveAuthSession,
  notify,
} from '@/shared/store'

const route = useRoute()
const router = useRouter()

const showNavbar = computed(() =>
  route.matched.length > 0 && !route.meta.hideNavbar && !route.path.startsWith('/screen')
)

const clockStr = computed(() => {
  return new Date(calibratedNowMs.value).toLocaleTimeString('zh-CN', { hour12: false })
})

function onContestChange(ev: Event) {
  const val = (ev.target as HTMLSelectElement).value
  setCurrentContestId(val)
}

function handleLogout() {
  saveAuthSession(null)
  notify('已退出登录状态', 'info')
  void router.push('/login')
}
</script>

<template>
  <header v-if="showNavbar" class="top-navbar">
    <div class="nav-inner">
      <div class="brand-group">
        <router-link to="/" class="brand-link">
          <span class="brand-mark">XCPC</span>
          <div class="brand-txt">
            <strong>XCPC-Hub 协同中枢</strong>
            <span>Single-Binary Contest OS</span>
          </div>
        </router-link>

        <div class="contest-picker">
          <select
            class="contest-select"
            :value="appState.currentContestId"
            @change="onContestChange"
          >
            <option v-if="appState.contests.length === 0" value="">暂无赛事 (请进后台创建)</option>
            <option v-for="c in appState.contests" :key="c.id" :value="c.id">
              {{ c.name }} [{{ c.exam_stage }}]
            </option>
          </select>
        </div>
      </div>

      <nav class="nav-links">
        <router-link to="/portal" class="nav-item">公众门户</router-link>
        <router-link to="/downloads" class="nav-item">下载中心(P2P)</router-link>
        <router-link to="/#parameters" class="nav-item">参数信息</router-link>
        <router-link to="/team" class="nav-item">团队端</router-link>
        <router-link to="/coach" class="nav-item">教练端</router-link>
        <router-link to="/proctor" class="nav-item">监考端</router-link>
        <router-link to="/photo" class="nav-item">摄影中心</router-link>
        <router-link to="/rider" class="nav-item">骑手扫码</router-link>
        <router-link to="/screen" class="nav-item">赛场大屏</router-link>
        <router-link to="/screen/command" class="nav-item">三口指挥屏</router-link>
        <router-link to="/admin" class="nav-item nav-item-accent">赛务总控后台</router-link>
      </nav>

      <div class="nav-right">
        <div class="ntp-pill tabular" title="两级 NTP 校准服务器标准时间">
          <span class="ntp-dot"></span>
          <span>NTP {{ clockStr }}</span>
        </div>

        <template v-if="appState.session">
          <div class="user-chip">
            <span class="role-tag">{{ appState.session.role }}</span>
            <span>{{ appState.session.display_name || appState.session.username }}</span>
            <button class="logout-btn" title="切换账号 / 退出" @click="handleLogout">退出</button>
          </div>
        </template>
        <router-link v-else to="/login" class="btn btn-sm btn-primary">角色登录</router-link>
      </div>
    </div>
  </header>

  <!-- Global Toast Stack -->
  <div class="toast-stack">
    <div
      v-for="t in appState.toasts"
      :key="t.id"
      class="toast-item"
      :class="`toast-${t.type}`"
    >
      {{ t.text }}
    </div>
  </div>
</template>

<style scoped>
.top-navbar {
  background: #0f172a;
  color: #f8fafc;
  border-bottom: 1px solid #1e293b;
  position: sticky;
  top: 0;
  z-index: 500;
}

.nav-inner {
  max-width: 1520px;
  margin: 0 auto;
  padding: 9px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.brand-group {
  display: flex;
  align-items: center;
  gap: 14px;
}

.brand-link {
  display: flex;
  align-items: center;
  gap: 9px;
  color: #f8fafc;
  text-decoration: none;
}

.brand-mark {
  background: linear-gradient(135deg, #2563eb, #4f46e5);
  color: #fff;
  font-weight: 900;
  font-size: 13px;
  padding: 6px 9px;
  border-radius: 8px;
  letter-spacing: 0.04em;
}

.brand-txt {
  display: flex;
  flex-direction: column;
  line-height: 1.15;
}

.brand-txt strong {
  font-size: 14px;
}

.brand-txt span {
  font-size: 10.5px;
  color: #94a3b8;
}

.contest-select {
  background: #1e293b;
  color: #f8fafc;
  border: 1px solid #334155;
  border-radius: 6px;
  padding: 5px 10px;
  font-size: 12.5px;
  font-weight: 600;
  max-width: 240px;
}

.nav-links {
  display: flex;
  align-items: center;
  gap: 3px;
  flex-wrap: wrap;
}

.nav-item {
  color: #cbd5e1;
  font-size: 12.5px;
  font-weight: 600;
  padding: 6px 9px;
  border-radius: 6px;
  transition: background 0.15s, color 0.15s;
}

.nav-item:hover {
  background: #1e293b;
  color: #ffffff;
}

.nav-item.router-link-exact-active {
  background: #2563eb;
  color: #ffffff;
}

.nav-item-accent {
  border: 1px solid #3b82f6;
  color: #93c5fd;
}

.nav-right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.ntp-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: #1e293b;
  border: 1px solid #334155;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  color: #e2e8f0;
}

.ntp-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #10b981;
  box-shadow: 0 0 6px #10b981;
}

.user-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  background: #1e293b;
  border: 1px solid #334155;
  padding: 3px 8px;
  border-radius: 8px;
  font-size: 12px;
}

.role-tag {
  background: #3b82f6;
  color: #fff;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 4px;
  text-transform: uppercase;
  font-size: 10.5px;
}

.logout-btn {
  background: transparent;
  border: 0;
  color: #fca5a5;
  cursor: pointer;
  font-size: 12px;
  padding: 2px 4px;
}

.toast-stack {
  position: fixed;
  right: 20px;
  bottom: 20px;
  z-index: 1200;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 380px;
}

.toast-item {
  padding: 11px 16px;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 600;
  color: #fff;
  box-shadow: var(--shadow-md);
}

.toast-info {
  background: #1e293b;
}
.toast-success {
  background: #059669;
}
.toast-warn {
  background: #d97706;
}
.toast-error {
  background: #dc2626;
}
</style>
