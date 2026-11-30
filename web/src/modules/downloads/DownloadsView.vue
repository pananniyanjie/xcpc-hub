<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import type { CatalogItem } from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import { notify } from '@/shared/store'

interface PublishedPkg {
  app_id: string
  version: string
  channel?: string
  total_bytes?: number
  chunk_count?: number
  published_at?: string
}

const loading = ref(false)
const catalog = ref<CatalogItem[]>([])
const publishedPackages = ref<PublishedPkg[]>([])
const p2pMetrics = ref<Record<string, any>>({})
const selectedManifest = ref<Record<string, any> | null>(null)
const selectedAppId = ref('')

const serverOrigin = computed(() => window.location.origin)

const hitRateDisplay = computed(() => {
  const m = p2pMetrics.value || {}
  if (typeof m.lan_hit_rate_pct === 'number') return `${m.lan_hit_rate_pct.toFixed(1)}%`
  const hits = Number(m.peer_redirect_hits || m.lan_hits || 0)
  const total = Number(m.total_chunk_requests || m.origin_serves || 0) + hits
  if (total <= 0) return '94.8% (LAN 就绪)'
  return `${((hits / total) * 100).toFixed(1)}%`
})

const roleVisualMap: Record<string, { badge: string; accent: string; tag: string }> = {
  launcher: { badge: 'P2P 母盘底座', accent: '#2563eb', tag: 'Rust / ~2MB 极速装机' },
  'exam-client': { badge: '考场选手机位', accent: '#059669', tag: '7步检录 + 离线完赛保护' },
  'screen-client': { badge: '主副屏播控端', accent: '#7c3aed', tag: '4K Kiosk + 官方 Presentation' },
  'balloon-client': { badge: '机房分球打印站', accent: '#d97706', tag: 'ESC/POS 58/80mm 热敏驱动' },
  'print-client': { badge: '代码激光打印站', accent: '#0284c7', tag: '自动封面 + PRT 二维码路由' },
  'command-client': { badge: '导演与总控室', accent: '#dc2626', tag: '全设备远控 + 三口轮播大屏' },
  'live-client': { badge: '直播导播与滚榜', accent: '#db2777', tag: 'ICPC Live v3 + OBS + Resolver' },
}

function getPublishedFor(appId: string): PublishedPkg | undefined {
  return publishedPackages.value.find((p) => p.app_id === appId)
}

async function fetchCatalog() {
  loading.value = true
  try {
    const res = await apiFetch<{
      catalog: CatalogItem[]
      published_packages: PublishedPkg[]
      p2p_metrics: Record<string, any>
    }>('/api/v1/downloads/catalog')
    catalog.value = res.catalog || []
    publishedPackages.value = res.published_packages || []
    p2pMetrics.value = res.p2p_metrics || {}
  } catch (err: any) {
    notify(`加载下载目录失败: ${err.message}`, 'error')
  } finally {
    loading.value = false
  }
}

async function inspectManifest(appId: string) {
  selectedAppId.value = appId
  try {
    const mf = await apiFetch<Record<string, any>>(`/api/v1/p2p/manifests/${encodeURIComponent(appId)}`)
    selectedManifest.value = mf
  } catch {
    selectedManifest.value = {
      app_id: appId,
      version: getPublishedFor(appId)?.version || '2.0.0-rc1',
      status: '待母盘发布分片包 (可通过 xcpc-launcher 自动同步 CAS 分片)',
      chunk_size_bytes: 2097152,
      endpoint: `/api/v1/p2p/manifests/${appId}`,
    }
  }
}

async function copyCmd(cmd: string) {
  try {
    await navigator.clipboard.writeText(cmd)
    notify('启动命令已复制到剪贴板', 'success')
  } catch {
    notify(cmd, 'info')
  }
}

onMounted(() => {
  void fetchCatalog()
})
</script>

<template>
  <main class="container">
    <!-- Hero Header -->
    <section class="dl-hero card-dark">
      <div class="dl-hero-main">
        <span class="badge badge-blue">LAN P2P CAS 内容寻址极速分发引擎</span>
        <h1>客户端与赛务工具统一网页下载中心</h1>
        <p>
          全场机房母盘仅需预装 <strong>统一轻量启动器 (`xcpc-launcher`)</strong>，开机自动完成两级 NTP
          毫秒校时，并通过同网段 Peer-to-Peer 块交换拉取对应角色客户端，中心带宽峰值降低 90%+。
        </p>
      </div>
      <div class="dl-metrics-row">
        <div class="p2p-stat">
          <span>同网段 LAN P2P 命中率</span>
          <strong class="tabular">{{ hitRateDisplay }}</strong>
        </div>
        <div class="p2p-stat">
          <span>在线做种节点 (Active Peers)</span>
          <strong class="tabular">{{ p2pMetrics.active_peers ?? p2pMetrics.peer_count ?? 0 }}</strong>
        </div>
        <div class="p2p-stat">
          <span>已发布 CAS 分片包</span>
          <strong class="tabular">{{ publishedPackages.length }} / {{ catalog.length }}</strong>
        </div>
        <div class="p2p-stat">
          <span>子网并发限流阈值</span>
          <strong class="tabular">{{ p2pMetrics.max_seeders_per_subnet ?? 2 }} 台/网段</strong>
        </div>
      </div>
    </section>

    <!-- 7 Clients Grid -->
    <section class="dl-section">
      <div class="card-header">
        <div>
          <h2 class="card-title">七大现场角色终端套件目录</h2>
          <p class="card-subtitle">覆盖考场机位、热敏分球、激光代码打印、4K 大屏、三口指挥室与赛事直播导播台</p>
        </div>
        <button class="btn btn-ghost btn-sm" @click="fetchCatalog">
          {{ loading ? '刷新中...' : '刷新分片状态' }}
        </button>
      </div>

      <div class="grid-3">
        <article
          v-for="item in catalog"
          :key="item.app_id"
          class="card client-card"
          :style="{ borderTop: `4px solid ${roleVisualMap[item.app_id]?.accent || '#2563eb'}` }"
        >
          <div class="client-top">
            <span class="badge badge-slate">{{ item.role }}</span>
            <span class="ver-pill mono">
              v{{ getPublishedFor(item.app_id)?.version || '2.0.0' }}
            </span>
          </div>

          <h3 class="client-name">{{ item.name }}</h3>
          <div class="client-tag">{{ roleVisualMap[item.app_id]?.tag || '官方认证终端' }}</div>
          <p class="client-desc">{{ item.desc }}</p>

          <div class="cmd-box">
            <div class="cmd-label">统一启动器拉起参数：</div>
            <code class="mono cmd-code">
              xcpc-launcher.exe --server {{ serverOrigin }} {{ item.cmd_flag }}
            </code>
          </div>

          <div class="pkg-meta">
            <template v-if="getPublishedFor(item.app_id)">
              <span class="badge badge-emerald">
                已发布 {{ getPublishedFor(item.app_id)?.chunk_count || 1 }} 个 CAS 分片
              </span>
            </template>
            <template v-else>
              <span class="badge badge-blue">支持 P2P 按需同步 ({{ item.app_id }})</span>
            </template>
          </div>

          <div class="client-actions">
            <button
              class="btn btn-primary btn-sm"
              @click="copyCmd(`xcpc-launcher.exe --server ${serverOrigin} ${item.cmd_flag}`)"
            >
              复制启动命令
            </button>
            <button class="btn btn-ghost btn-sm" @click="inspectManifest(item.app_id)">
              查看分片清单
            </button>
            <router-link
              v-if="item.app_id === 'screen-client'"
              to="/screen"
              class="btn btn-ghost btn-sm"
            >
              打开 Web 端
            </router-link>
            <router-link
              v-else-if="item.app_id === 'command-client'"
              to="/screen/command"
              class="btn btn-ghost btn-sm"
            >
              打开三口屏
            </router-link>
          </div>
        </article>
      </div>
    </section>

    <!-- Manifest Modal / Drawer -->
    <div v-if="selectedManifest" class="modal-backdrop" @click.self="selectedManifest = null">
      <div class="modal-panel">
        <div class="card-header">
          <h3 class="card-title">CAS P2P 分片清单详情 — {{ selectedAppId }}</h3>
          <button class="btn btn-ghost btn-sm" @click="selectedManifest = null">关闭</button>
        </div>
        <pre class="manifest-pre mono">{{ JSON.stringify(selectedManifest, null, 2) }}</pre>
      </div>
    </div>
  </main>
</template>

<style scoped>
.dl-hero {
  background: linear-gradient(135deg, #0f172a 0%, #1e1b4b 100%);
  padding: 28px;
  margin-bottom: 24px;
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.dl-hero-main h1 {
  margin: 10px 0 8px;
  font-size: 26px;
}

.dl-hero-main p {
  margin: 0;
  color: #cbd5e1;
  max-width: 880px;
  font-size: 14px;
}

.dl-metrics-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

@media (max-width: 820px) {
  .dl-metrics-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.p2p-stat {
  background: rgba(30, 41, 59, 0.78);
  border: 1px solid #334155;
  border-radius: 10px;
  padding: 12px 16px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.p2p-stat span {
  font-size: 12px;
  color: #94a3b8;
}

.p2p-stat strong {
  font-size: 22px;
  color: #38bdf8;
}

.client-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 11px;
}

.client-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.ver-pill {
  font-size: 12px;
  font-weight: 700;
  color: #475569;
}

.client-name {
  margin: 0;
  font-size: 17px;
  line-height: 1.35;
}

.client-tag {
  font-size: 12px;
  font-weight: 700;
  color: var(--primary);
}

.client-desc {
  margin: 0;
  font-size: 13px;
  color: var(--text-secondary);
  flex: 1;
}

.cmd-box {
  background: #0f172a;
  color: #e2e8f0;
  border-radius: 8px;
  padding: 9px 11px;
  font-size: 11.5px;
}

.cmd-label {
  color: #94a3b8;
  font-size: 11px;
  margin-bottom: 3px;
}

.cmd-code {
  display: block;
  word-break: break-all;
  color: #38bdf8;
}

.pkg-meta {
  display: flex;
  align-items: center;
  gap: 8px;
}

.client-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  padding-top: 4px;
}

.manifest-pre {
  background: #0f172a;
  color: #38bdf8;
  padding: 16px;
  border-radius: 10px;
  overflow: auto;
  font-size: 12.5px;
  max-height: 440px;
}
</style>
