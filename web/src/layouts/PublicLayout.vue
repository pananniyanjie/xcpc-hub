<script setup lang="ts">
import { onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NSelect } from 'naive-ui'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'

const route = useRoute()
const router = useRouter()
const contest = useContestStore()
const session = useSessionStore()

onMounted(() => {
  contest.refreshContests()
  contest.syncServerClock()
})

const navItems = [
  { path: '/', label: '赛事主页' },
  { path: '/seat', label: '寻座' },
  { path: '/board', label: '榜单' },
  { path: '/photo-live', label: '照片直播' },
  { path: '/register', label: '报名' },
  { path: '/verify', label: '证书核验' },
]

function isActive(path: string) {
  if (path === '/') return route.path === '/'
  return route.path.startsWith(path)
}
</script>

<template>
  <div class="xh-public-shell">
    <header class="pub-header">
      <div class="pub-inner">
        <div class="brand" @click="router.push('/')">
          <img src="/brand/xcpc-logo.png" alt="XCPC Hub" class="logo" />
          <span class="bname">{{ contest.currentContest?.short_name || contest.currentContest?.name || 'XCPC Hub' }}</span>
        </div>

        <nav class="pub-nav" aria-label="公众门户导航">
          <button
            v-for="item in navItems"
            :key="item.path"
            type="button"
            class="nav-link"
            :class="{ active: isActive(item.path) }"
            @click="router.push(item.path)"
          >
            {{ item.label }}
          </button>
        </nav>

        <div class="pub-right">
          <NSelect class="w-[180px]!"
            v-if="contest.contests.length > 1"
            :value="contest.currentContestId"
            :options="contest.contests.map((c) => ({ value: c.id, label: c.short_name || c.name }))"
            size="small"

            @update:value="(v) => contest.setCurrentContest(v)"
          />
          <button
            v-if="session.isAuthenticated"
            type="button"
            class="staff"
            @click="router.push(session.defaultHome)"
          >进入工作台</button>
          <button v-else type="button" class="staff" @click="router.push('/login')">工作人员登录</button>
        </div>
      </div>
    </header>

    <main class="pub-main" :class="{ bleed: route.path === '/' }">
      <RouterView />
    </main>

    <footer class="pub-footer">
      <div class="foot-inner">
        <span>{{ contest.currentContest?.organizer || contest.currentContest?.formal_name || contest.currentContest?.name || 'XCPC 程序设计竞赛' }}</span>
        <span class="flex items-center gap-4">
          <button type="button" class="staff-link" @click="router.push('/downloads')">客户端下载</button>
          <button
            v-if="session.isAuthenticated"
            type="button"
            class="staff-link"
            @click="router.push(session.defaultHome)"
          >进入工作台（{{ session.displayName }}）</button>
          <button v-else type="button" class="staff-link" @click="router.push('/login')">工作人员登录</button>
        </span>
      </div>
    </footer>
  </div>
</template>

<style scoped>
.xh-public-shell { min-height: 100vh; display: flex; flex-direction: column; background: #fff; }
.pub-header {
  position: sticky; top: 0; z-index: 25; background: rgba(255, 255, 255, 0.88);
  backdrop-filter: blur(10px); border-bottom: 1px solid var(--border);
}
.pub-inner { max-width: 1160px; height: 60px; margin: 0 auto; padding: 0 24px; display: flex; align-items: center; gap: 32px; }
.brand { display: flex; align-items: center; gap: 10px; cursor: pointer; font-weight: 600; color: var(--text-1); white-space: nowrap; }
.logo { width: 30px; height: 30px; border-radius: 8px; object-fit: cover; }
.bname { font-size: 15px; max-width: 220px; overflow: hidden; text-overflow: ellipsis; }
.pub-nav { display: flex; align-items: center; gap: 24px; }
.nav-link { border: 0; background: transparent; padding: 0; font-size: 15px; color: var(--text-2); cursor: pointer; white-space: nowrap; }
.nav-link:hover { color: var(--text-1); }
.nav-link.active { color: var(--text-1); font-weight: 500; }
.pub-right { margin-left: auto; display: flex; align-items: center; gap: 12px; }
.staff { border: 0; background: none; font-size: 13px; color: var(--text-3); cursor: pointer; padding: 0; white-space: nowrap; }
.staff:hover { color: var(--brand-500); }
.pub-main { flex: 1; max-width: 1160px; width: 100%; margin: 0 auto; padding: 28px 24px 48px; box-sizing: border-box; }
.pub-main.bleed { max-width: none; padding: 0; }
.pub-footer { margin-top: 72px; padding: 32px 0 48px; border-top: 1px solid var(--border); color: var(--text-3); font-size: 13px; }
.foot-inner { max-width: 1160px; margin: 0 auto; padding: 0 24px; display: flex; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.staff-link { border: 0; background: transparent; color: var(--text-3); font-size: 13px; cursor: pointer; padding: 0; }
.staff-link:hover { color: var(--brand-500); }
@media (max-width: 860px) {
  .pub-nav { display: none; }
  .pub-inner { padding: 0 16px; gap: 12px; }
}
</style>
