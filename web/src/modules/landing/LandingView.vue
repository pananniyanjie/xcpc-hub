<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { appState, currentContest } from '@/shared/store'

const navigation = [
  { label: '赛事门户', to: '/portal' },
  { label: '管理后台', to: '/admin' },
  { label: '下载中心', to: '/downloads' },
  { label: '大屏', to: '/#screens' },
  { label: '角色入口', to: '/#roles' },
  { label: '参数信息', to: '/#parameters' },
]

const contestStages = [
  { name: '赛前', title: '报名、排座与签到', description: '创建赛事，导入队伍，编排机位并部署考试终端。' },
  { name: '赛中', title: '判题、监考与后勤', description: '同步实时榜单，处置监考告警，调度气球和代码打印。' },
  { name: '赛后', title: '滚榜、颁奖与证书', description: '展示最终成绩、安排颁奖顺序并签发可核验的证书。' },
]

const entryGroups = [
  {
    id: 'entries',
    title: '常用入口',
    entries: [
      { title: '赛事门户', description: '报名、查找机位、查看公开榜单和核验证书。', to: '/portal' },
      { title: '管理后台', description: '维护赛事、机房、设备和后勤任务。', to: '/admin' },
      { title: '下载中心', description: '获取统一启动器、角色客户端和赛务工具。', to: '/downloads' },
      { title: 'API 文档', description: '查看接口定义和调试赛务请求。', href: '/api/docs' },
    ],
  },
  {
    id: 'screens',
    title: '大屏与直播',
    entries: [
      { title: '赛场大屏', description: '播放赛场态势、实时榜单、滚榜和颁奖画面。', to: '/screen' },
      { title: '指挥大屏', description: '轮播竞赛、系统和监考视图，高危告警自动聚焦。', to: '/screen/command' },
      { title: 'OBS 透明叠加', description: '将透明赛场画面添加为 OBS 浏览器源。', to: '/screen?mode=obs' },
    ],
  },
  {
    id: 'roles',
    title: '角色入口',
    entries: [
      { title: '参赛队伍', description: '赛程、座位、打印与队伍公告。', to: '/team' },
      { title: '带队教练', description: '本校队伍的赛况和排名。', to: '/coach' },
      { title: '监考巡考', description: '查看告警、回放和求助工单。', to: '/proctor' },
      { title: '志愿者', description: '扫码签收和派送气球。', to: '/rider' },
      { title: '摄影', description: '查看冲奖清单并上传赛事照片。', to: '/photo' },
    ],
  },
]

const { origin, host, protocol } = window.location
const controlUrl = `${protocol === 'https:' ? 'wss:' : 'ws:'}//${host}/api/v1/control/ws`
const contestApiPath = computed(() => currentContest.value
  ? `/api/contests/${encodeURIComponent(currentContest.value.id)}`
  : '/api/contests')
const ntpPort = computed(() => {
  const address = appState.ntpStatus?.listen_udp_addr
  if (address === 'disabled') return '已禁用'
  const port = typeof address === 'string' ? address.match(/:(\d+)$/)?.[1] : undefined
  return port && port !== '0' ? `UDP ${port}` : '暂未读取'
})

function scrollToTop() {
  const behavior = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth'
  window.scrollTo({ top: 0, behavior })
}
</script>

<template>
  <div class="landing">
    <a class="skip-link" href="#landing-main">跳到主要内容</a>
    <header class="landing-header">
      <div class="landing-shell header-layout">
        <RouterLink class="landing-brand" to="/" aria-label="XCPC Hub 首页" @click="scrollToTop">
          <span class="brand-glyph" aria-hidden="true">&lt;/&gt;</span>
          <span>XCPC<span class="brand-hub"> Hub</span></span>
        </RouterLink>
        <nav class="landing-nav" aria-label="系统导航">
          <RouterLink v-for="entry in navigation" :key="entry.to" :to="entry.to">
            {{ entry.label }}
          </RouterLink>
        </nav>
        <RouterLink class="login-link" to="/login">
          {{ appState.session ? '切换账号' : '角色登录' }}
          <span aria-hidden="true">↗</span>
        </RouterLink>
      </div>
    </header>

    <main id="landing-main" tabindex="-1">
      <section class="landing-hero" aria-labelledby="landing-title">
        <div class="landing-shell hero-layout">
          <div class="hero-intro">
            <h1 id="landing-title"><span>XCPC</span> 竞赛协同平台</h1>
            <p>为 ICPC、CCPC 和校内程序设计竞赛提供统一的办赛入口，覆盖赛前准备、赛中指挥与赛后发布。</p>
            <div class="hero-actions">
              <RouterLink class="action-primary" to="/admin">进入管理后台 <span aria-hidden="true">→</span></RouterLink>
              <RouterLink class="action-secondary" to="/portal">打开赛事门户 <span aria-hidden="true">↗</span></RouterLink>
            </div>
          </div>

          <div class="workflow-panel">
            <h2>办赛流程</h2>
            <ol class="workflow-list">
              <li v-for="stage in contestStages" :key="stage.name">
                <span class="stage-name">{{ stage.name }}</span>
                <div>
                  <h3>{{ stage.title }}</h3>
                  <p>{{ stage.description }}</p>
                </div>
              </li>
            </ol>
          </div>
        </div>
      </section>

      <section
        v-for="group in entryGroups"
        :id="group.id"
        :key="group.id"
        class="landing-section"
        :class="`section-${group.id}`"
        :aria-labelledby="`${group.id}-title`"
      >
        <div class="landing-shell">
          <h2 :id="`${group.id}-title`">{{ group.title }}</h2>
          <div class="entry-grid">
            <component
              :is="entry.href ? 'a' : RouterLink"
              v-for="entry in group.entries"
              :key="entry.title"
              v-bind="entry.href ? { href: entry.href } : { to: entry.to }"
              class="entry-link"
            >
              <span class="entry-top">
                <span class="entry-title">{{ entry.title }}</span>
                <span class="entry-arrow" aria-hidden="true">↗</span>
              </span>
              <span class="entry-description">{{ entry.description }}</span>
            </component>
          </div>
        </div>
      </section>

      <section id="parameters" class="landing-section section-parameters" aria-labelledby="parameters-title">
        <div class="landing-shell parameters-layout">
          <div>
            <h2 id="parameters-title">连接参数</h2>
            <p class="parameters-description">为考试终端、大屏和 ICPC Tools 配置本系统的连接地址。</p>
            <a class="api-link" href="/api/docs">查看 API 文档 <span aria-hidden="true">↗</span></a>
          </div>
          <dl class="parameter-list">
            <div>
              <dt>Web 服务</dt>
              <dd><code>{{ origin }}</code></dd>
            </div>
            <div>
              <dt>CLICS 赛事源</dt>
              <dd><a :href="contestApiPath"><code>{{ origin }}{{ contestApiPath }}</code></a></dd>
            </div>
            <div>
              <dt>设备远控</dt>
              <dd><code>{{ controlUrl }}</code></dd>
            </div>
            <div>
              <dt>NTP 监听配置</dt>
              <dd><code>{{ ntpPort }}</code> <a class="clock-link" href="/api/v1/time">时钟状态 ↗</a></dd>
            </div>
          </dl>
        </div>
      </section>
    </main>

    <footer class="landing-footer">
      <div class="landing-shell footer-layout">
        <strong>XCPC Hub</strong>
        <RouterLink to="/" @click="scrollToTop">返回顶部 ↑</RouterLink>
      </div>
    </footer>
  </div>
</template>

<style scoped>
.landing {
  --landing-ink: #182344;
  --landing-muted: #4f5c77;
  --landing-accent: #344ac2;
  --landing-line: #dfe4f0;
  --landing-tint: #eff2ff;
  --landing-panel: #172654;
  min-height: 100vh;
  background: #fbfcff;
  color: var(--landing-ink);
}

.landing-shell {
  width: min(1200px, calc(100% - 64px));
  margin-inline: auto;
}

.skip-link {
  position: fixed;
  top: 12px;
  left: 12px;
  z-index: 502;
  padding: 10px 14px;
  border-radius: 6px;
  background: #fff;
  transform: translateY(-160%);
}

.skip-link:focus {
  transform: none;
}

.landing a:focus-visible {
  outline: 3px solid var(--landing-accent);
  outline-offset: 4px;
}

.landing-header {
  position: sticky;
  top: 0;
  z-index: 100;
  border-bottom: 1px solid var(--landing-line);
  background: #fbfcff;
}

.header-layout {
  display: grid;
  grid-template-columns: auto 1fr auto;
  align-items: center;
  gap: 24px;
  min-height: 72px;
}

.landing-brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--landing-ink);
  font-size: 20px;
  font-weight: 850;
  letter-spacing: -0.04em;
  white-space: nowrap;
}

.brand-glyph {
  display: grid;
  width: 37px;
  height: 37px;
  place-items: center;
  border-radius: 10px;
  background: var(--landing-accent);
  color: #fff;
  font: 700 13px 'IBM Plex Mono', Consolas, monospace;
  letter-spacing: -0.08em;
}

.brand-hub {
  color: var(--landing-accent);
}

.landing-nav {
  display: flex;
  justify-content: center;
  flex-wrap: wrap;
  gap: 8px clamp(12px, 2.2vw, 32px);
}

.landing-nav a,
.login-link {
  color: var(--landing-ink);
  font-size: 14px;
  font-weight: 650;
  white-space: nowrap;
}

.landing-nav a:hover,
.login-link:hover {
  color: var(--landing-accent);
}

.login-link {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 8px 12px;
  border: 1px solid var(--landing-line);
  border-radius: 8px;
  background: #fff;
}

.landing-hero {
  background: linear-gradient(120deg, #fafbff 24%, var(--landing-tint) 100%);
  border-bottom: 1px solid var(--landing-line);
}

.hero-layout {
  display: grid;
  grid-template-columns: 1.03fr 1fr;
  align-items: center;
  gap: clamp(28px, 5vw, 76px);
  padding-block: clamp(44px, 6.6vw, 92px);
}

.hero-intro h1 {
  margin: 0;
  font-size: clamp(40px, 5.25vw, 76px);
  line-height: 1.12;
  letter-spacing: -0.075em;
  font-weight: 850;
}

.hero-intro h1 span {
  display: block;
  color: var(--landing-accent);
  font-family: 'Geist', 'Inter', system-ui, sans-serif;
  letter-spacing: -0.075em;
}

.hero-intro p {
  max-width: 32em;
  margin: 21px 0 0;
  color: var(--landing-muted);
  font-size: clamp(15px, 1.6vw, 18px);
  line-height: 1.85;
}

.hero-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 28px;
}

.hero-actions a {
  display: inline-flex;
  align-items: center;
  gap: 16px;
  padding: 10px 14px;
  border: 1px solid transparent;
  border-radius: 8px;
  font-size: 14px;
  font-weight: 700;
}

.hero-actions .action-primary {
  color: #fff;
  background: var(--landing-accent);
}

.hero-actions .action-primary:hover {
  background: #25399e;
}

.hero-actions .action-secondary {
  color: var(--landing-ink);
  border-color: #ced6ed;
  background: #fff;
}

.hero-actions .action-secondary:hover {
  border-color: var(--landing-accent);
}

.workflow-panel {
  padding: clamp(22px, 3.2vw, 40px);
  border: 1px solid #34497c;
  border-radius: 20px;
  background: radial-gradient(circle at top right, #2e4596 0%, transparent 62%), var(--landing-panel);
  box-shadow: 0 18px 44px #182e6b28;
  color: #fff;
}

.workflow-panel h2 {
  margin: 0 0 17px;
  font-size: 18px;
  letter-spacing: 0.035em;
}

.workflow-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.workflow-list li {
  position: relative;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: start;
  gap: 16px;
  padding-block: 14px;
  border-top: 1px solid #f5f8ff35;
}

.workflow-list li:last-child {
  padding-bottom: 0;
}

.stage-name {
  padding: 5px 10px;
  border: 1px solid #93a7f39c;
  border-radius: 6px;
  background: #7894fb22;
  color: #e1e8ff;
  font-size: 13px;
  font-weight: 700;
}

.workflow-list h3 {
  margin: 0;
  font-size: 16px;
}

.workflow-list p {
  margin: 3px 0 0;
  color: #cad5f3;
  font-size: 14px;
  line-height: 1.65;
}

.landing-section {
  padding-block: clamp(34px, 4.4vw, 60px);
  scroll-margin-top: 72px;
  border-bottom: 1px solid var(--landing-line);
}

.landing-section h2 {
  margin: 0 0 18px;
  font-size: clamp(22px, 2.5vw, 30px);
  letter-spacing: -0.045em;
}

.entry-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.section-screens {
  background: #f2f5ff;
}

.section-screens .entry-grid {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.section-roles .entry-grid {
  grid-template-columns: repeat(5, minmax(0, 1fr));
}

.entry-link {
  display: grid;
  align-content: start;
  gap: 7px;
  padding: 16px;
  border: 1px solid var(--landing-line);
  border-radius: 12px;
  background: #fff;
  color: var(--landing-ink);
  transition: border-color 150ms ease, box-shadow 150ms ease;
}

.entry-link:hover {
  border-color: #adb9ea;
  box-shadow: 0 5px 18px #223d7c10;
}

.entry-top {
  display: flex;
  justify-content: space-between;
  align-items: start;
  gap: 8px;
}

.entry-title {
  font-size: 16px;
  font-weight: 750;
}

.entry-arrow,
.api-link,
.clock-link {
  color: var(--landing-accent);
  font-weight: 700;
}

.entry-description,
.parameters-description,
.footer-layout {
  color: var(--landing-muted);
  font-size: 14px;
  line-height: 1.7;
}

.parameters-layout {
  display: grid;
  grid-template-columns: minmax(190px, 0.55fr) minmax(0, 1fr);
  gap: 24px 48px;
  align-items: start;
}

.parameters-layout h2 {
  margin-bottom: 8px;
}

.parameters-description {
  max-width: 25em;
  margin: 0 0 14px;
}

.api-link {
  font-size: 14px;
}

.parameter-list {
  margin: 0;
  padding: 4px 16px;
  border: 1px solid var(--landing-line);
  border-radius: 12px;
  background: #fff;
}

.parameter-list > div {
  display: grid;
  grid-template-columns: 108px minmax(0, 1fr);
  gap: 6px 10px;
  align-items: baseline;
  padding-block: 12px;
}

.parameter-list > div + div {
  border-top: 1px solid var(--landing-line);
}

.parameter-list dt {
  font-size: 14px;
  font-weight: 700;
}

.parameter-list dd {
  margin: 0;
  color: var(--landing-muted);
  overflow-wrap: anywhere;
}

.parameter-list code {
  font: 13px/1.6 'IBM Plex Mono', Consolas, 'Microsoft YaHei', monospace;
}

.parameter-list a:hover,
.api-link:hover {
  text-decoration: underline;
}

.clock-link {
  margin-inline-start: 8px;
  font-size: 13px;
  white-space: nowrap;
}

.footer-layout {
  display: flex;
  justify-content: space-between;
  align-items: center;
  min-height: 66px;
}

.footer-layout a {
  color: var(--landing-ink);
  font-size: 13px;
}

@media (max-width: 900px) {
  .landing-shell {
    width: calc(100% - 40px);
  }

  .header-layout {
    gap: 16px;
  }

  .entry-grid,
  .section-roles .entry-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 690px) {
  .landing-header {
    position: static;
  }

  .header-layout {
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 14px 8px;
    padding-block: 12px;
  }

  .landing-nav {
    grid-row: 2;
    grid-column: 1 / -1;
    justify-content: space-between;
    gap: 8px 10px;
  }

  .landing-nav a {
    font-size: 12px;
  }

  .hero-layout,
  .parameters-layout {
    grid-template-columns: minmax(0, 1fr);
  }

  .hero-layout {
    gap: 28px;
  }

  .landing-section {
    scroll-margin-top: 12px;
  }

  .section-screens .entry-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 380px) {
  .parameter-list > div {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (prefers-reduced-motion: reduce) {
  .entry-link {
    transition: none;
  }
}
</style>
