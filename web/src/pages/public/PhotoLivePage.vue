<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { NInput, NSelect } from 'naive-ui'
import { Camera, ChevronLeft, ChevronRight, Download, RefreshCw, Search, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useTerms } from '@/app/i18n/useTerms'

interface LivePhoto {
  id: string
  photo_url: string
  tag: string
  team_name?: string
  org_name?: string
  seat_code?: string
  room_name?: string
  published_at: string
  created_at: string
}

interface PhotoLiveResp {
  enabled: boolean
  title: string
  subtitle: string
  allow_download?: boolean
  show_team_info?: boolean
  contest_name: string
  banner_url?: string
  location?: string
  start_time?: string
  participation_mode?: string
  total: number
  rooms: string[]
  photos: LivePhoto[]
}

const route = useRoute()
const contest = useContestStore()
const realtime = useRealtimeStore()
const data = ref<PhotoLiveResp | null>(null)
const loading = ref(false)
const kw = ref('')
const tagFilter = ref('all')
const roomFilter = ref('all')
const viewerIdx = ref(-1)
const { terms } = useTerms(() => data.value?.participation_mode)

const TAG_LABELS: Record<string, string> = {
  all: '全部画面',
  desk: '赛中实况',
  freeze_focus: '封榜时刻',
  ceremony: '颁奖典礼',
  activity: '赛事花絮',
}

const cid = computed(() => (typeof route.query.contest_id === 'string' && route.query.contest_id) || contest.currentContestId)

async function load(silent = false) {
  if (!cid.value) return
  if (!silent) loading.value = true
  try {
    data.value = await api.get<PhotoLiveResp>(`/api/v1/contests/${encodeURIComponent(cid.value)}/photo-live`)
  } catch {
    // 保留上一帧数据
  } finally {
    loading.value = false
  }
}

const filteredPhotos = computed(() => {
  const list = data.value?.photos || []
  const k = kw.value.trim().toLowerCase()
  return list.filter((p) => {
    if (tagFilter.value !== 'all' && p.tag !== tagFilter.value) return false
    if (roomFilter.value !== 'all' && (p.room_name || '') !== roomFilter.value) return false
    if (k && ![p.team_name, p.org_name, p.seat_code, p.room_name].some((s) => (s || '').toLowerCase().includes(k))) return false
    return true
  })
})

const roomOpts = computed(() => [
  { value: 'all', label: '全部机房' },
  ...(data.value?.rooms || []).map((r) => ({ value: r, label: r })),
])

const activePhoto = computed(() =>
  viewerIdx.value >= 0 && viewerIdx.value < filteredPhotos.value.length ? filteredPhotos.value[viewerIdx.value] : null,
)

function fmtTime(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

function stepViewer(delta: number) {
  if (!filteredPhotos.value.length) return
  viewerIdx.value = (viewerIdx.value + delta + filteredPhotos.value.length) % filteredPhotos.value.length
}

function onKeydown(ev: KeyboardEvent) {
  if (viewerIdx.value < 0) return
  if (ev.key === 'Escape') viewerIdx.value = -1
  else if (ev.key === 'ArrowLeft') stepViewer(-1)
  else if (ev.key === 'ArrowRight') stepViewer(1)
}

let pollTimer: ReturnType<typeof setInterval> | null = null
let offRealtime: (() => void) | null = null

watch(cid, () => load(), { immediate: true })

onMounted(() => {
  realtime.connect()
  offRealtime = realtime.on('photo_live', () => load(true))
  pollTimer = setInterval(() => {
    if (!document.hidden) load(true)
  }, 15000)
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  if (offRealtime) offRealtime()
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="live-page">
    <div class="hero" :class="{ 'has-banner': !!data?.banner_url }">
      <div v-if="data?.banner_url" class="hero-bg" :style="{ backgroundImage: `url(${data.banner_url})` }" />
      <div class="hero-inner">
        <div class="live-badge">
          <span class="dot" :class="{ on: data?.enabled }" />
          <span>{{ data?.enabled ? '照片直播进行中' : '照片直播暂未开启' }}</span>
        </div>
        <h1>{{ data?.title || `${contest.currentContest?.name || '赛事'} · 照片直播` }}</h1>
        <p v-if="data?.subtitle" class="sub">{{ data.subtitle }}</p>
        <div class="meta-row">
          <span v-if="data?.location">{{ data.location }}</span>
          <span v-if="data?.enabled">已实时发布 <b class="num">{{ data.total }}</b> 张精彩瞬间</span>
          <button type="button" class="refresh-btn" :disabled="loading" @click="load()">
            <RefreshCw :size="14" :class="{ spin: loading }" />刷新动态
          </button>
        </div>
      </div>
    </div>

    <div v-if="!data?.enabled" class="card empty-box">
      <Camera :size="36" class="mx-auto mb-3 text-ink-4" />
      <div class="text-[16px] font-medium text-ink-1">本场赛事暂未开启照片直播</div>
      <div class="mt-1 text-[13px] text-ink-3">摄影组发布现场照片并开启直播后，页面将实时呈现赛场精彩画面。</div>
    </div>

    <template v-else>
      <div class="toolbar">
        <div class="tag-pills">
          <button
            v-for="(label, key) in TAG_LABELS"
            :key="key"
            type="button"
            class="pill"
            :class="{ active: tagFilter === key }"
            @click="tagFilter = key"
          >{{ label }}</button>
        </div>
        <div class="filters">
          <NSelect v-if="roomOpts.length > 1" v-model:value="roomFilter" class="w-[150px]!" size="small" :options="roomOpts" />
          <NInput v-model:value="kw" class="w-[240px]!" size="small" clearable :placeholder="`搜索${terms.entryName}、学校、机位号`">
            <template #prefix><Search :size="14" class="text-ink-4" /></template>
          </NInput>
        </div>
      </div>

      <div v-if="!filteredPhotos.length" class="card empty-box">
        <Camera :size="32" class="mx-auto mb-2 text-ink-4" />
        <div class="text-[14px] text-ink-3">{{ data.photos.length ? '没有匹配筛选条件的照片' : '摄影师正在前方拍摄，精彩照片即将上墙…' }}</div>
      </div>

      <div v-else class="masonry">
        <div
          v-for="(p, idx) in filteredPhotos"
          :key="p.id"
          class="shot-card"
          role="button"
          tabindex="0"
          @click="viewerIdx = idx"
          @keydown.enter.prevent="viewerIdx = idx"
        >
          <div class="img-wrap">
            <img :src="p.photo_url" :alt="p.team_name || TAG_LABELS[p.tag] || '现场照片'" loading="lazy" />
            <span class="tag-chip">{{ TAG_LABELS[p.tag] || '现场' }}</span>
          </div>
          <div class="shot-foot">
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium text-ink-1">
                {{ p.team_name || TAG_LABELS[p.tag] || '赛场瞬间' }}
              </div>
              <div class="truncate text-xs text-ink-3">
                <template v-if="p.org_name">{{ p.org_name }}</template>
                <template v-if="p.seat_code">{{ p.org_name ? ' · ' : '' }}<span class="mono">{{ p.seat_code }}</span></template>
                <template v-if="p.room_name"> · {{ p.room_name }}</template>
              </div>
            </div>
            <span class="num shrink-0 text-xs text-ink-4">{{ fmtTime(p.published_at || p.created_at) }}</span>
          </div>
        </div>
      </div>
    </template>

    <!-- 全屏灯箱预览 -->
    <div v-if="activePhoto" class="lightbox" @click.self="viewerIdx = -1">
      <button type="button" class="lb-close" aria-label="关闭预览" @click="viewerIdx = -1"><X :size="24" /></button>
      <button v-if="filteredPhotos.length > 1" type="button" class="lb-nav prev" aria-label="上一张" @click="stepViewer(-1)"><ChevronLeft :size="28" /></button>
      <button v-if="filteredPhotos.length > 1" type="button" class="lb-nav next" aria-label="下一张" @click="stepViewer(1)"><ChevronRight :size="28" /></button>

      <div class="lb-stage">
        <img :src="activePhoto.photo_url" :alt="activePhoto.team_name || '现场照片'" />
      </div>

      <div class="lb-bar">
        <div class="min-w-0">
          <div class="truncate text-[15px] font-semibold text-white">
            {{ activePhoto.team_name || TAG_LABELS[activePhoto.tag] || '赛场精彩瞬间' }}
          </div>
          <div class="truncate text-xs text-slate-300">
            <template v-if="activePhoto.org_name">{{ activePhoto.org_name }} · </template>
            <template v-if="activePhoto.seat_code">{{ activePhoto.seat_code }} · </template>
            <span>{{ fmtTime(activePhoto.published_at || activePhoto.created_at) }}</span>
            <span class="ml-2 num">（{{ viewerIdx + 1 }} / {{ filteredPhotos.length }}）</span>
          </div>
        </div>
        <a
          v-if="data?.allow_download !== false"
          :href="activePhoto.photo_url"
          :download="`${activePhoto.seat_code || activePhoto.team_name || activePhoto.id}.jpg`"
          class="lb-dl"
        >
          <Download :size="15" />下载原图
        </a>
      </div>
    </div>
  </div>
</template>

<style scoped>
.live-page { display: flex; flex-direction: column; gap: 20px; }
.hero {
  position: relative; overflow: hidden; border-radius: 16px;
  background: linear-gradient(135deg, #0f172a 0%, #1e293b 60%, #0f2942 100%);
  color: #f8fafc; padding: 36px 32px;
}
.hero-bg {
  position: absolute; inset: 0; background-size: cover; background-position: center;
  filter: blur(22px) brightness(0.35) saturate(1.15); transform: scale(1.08);
}
.hero-inner { position: relative; z-index: 1; max-width: 780px; }
.live-badge {
  display: inline-flex; align-items: center; gap: 8px; height: 28px; padding: 0 12px;
  border-radius: 999px; background: rgba(15, 23, 42, 0.65); border: 1px solid rgba(148, 163, 184, 0.3);
  font-size: 12.5px; color: #e2e8f0; margin-bottom: 12px;
}
.live-badge .dot { width: 8px; height: 8px; border-radius: 50%; background: #94a3b8; }
.live-badge .dot.on { background: #22c55e; box-shadow: 0 0 10px #22c55e; }
.hero h1 { margin: 0; font-size: 28px; font-weight: 700; letter-spacing: 0.02em; }
.hero .sub { margin: 8px 0 0; font-size: 14.5px; color: #cbd5e1; }
.meta-row { margin-top: 16px; display: flex; flex-wrap: wrap; align-items: center; gap: 16px; font-size: 13px; color: #cbd5e1; }
.refresh-btn {
  display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 12px;
  border-radius: 8px; border: 1px solid rgba(255, 255, 255, 0.22); background: rgba(255, 255, 255, 0.1);
  color: #fff; font-size: 12.5px; cursor: pointer;
}
.refresh-btn:hover { background: rgba(255, 255, 255, 0.18); }
.spin { animation: spin 0.9s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }

.toolbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; }
.tag-pills { display: flex; flex-wrap: wrap; gap: 6px; }
.pill {
  height: 32px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--border);
  background: var(--bg-surface); color: var(--text-2); font-size: 13px; cursor: pointer;
}
.pill.active { background: var(--brand-600); border-color: var(--brand-600); color: #fff; font-weight: 500; }
.filters { display: flex; flex-wrap: wrap; items: center; gap: 8px; }
.empty-box { padding: 56px 24px; text-align: center; }

.masonry {
  columns: 3 300px;
  column-gap: 16px;
}
.shot-card {
  break-inside: avoid; margin-bottom: 16px; border-radius: 12px; overflow: hidden;
  border: 1px solid var(--border); background: var(--bg-surface); cursor: pointer;
  transition: transform 0.16s, box-shadow 0.16s;
}
.shot-card:hover { transform: translateY(-2px); box-shadow: var(--shadow-md); }
.img-wrap { position: relative; background: var(--gray-100); }
.img-wrap img { display: block; width: 100%; height: auto; object-fit: cover; }
.tag-chip {
  position: absolute; right: 8px; top: 8px; padding: 2px 8px; border-radius: 6px;
  background: rgba(15, 23, 42, 0.68); color: #f8fafc; font-size: 11px; backdrop-filter: blur(4px);
}
.shot-foot { padding: 10px 12px; display: flex; align-items: center; justify-content: space-between; gap: 8px; }

.lightbox {
  position: fixed; inset: 0; z-index: 90; background: rgba(6, 11, 22, 0.94);
  display: flex; flex-direction: column; justify-content: space-between; padding: 20px 24px;
}
.lb-close {
  position: absolute; right: 20px; top: 18px; z-index: 5; width: 42px; height: 42px;
  border-radius: 50%; border: 0; background: rgba(255, 255, 255, 0.12); color: #fff;
  display: grid; place-items: center; cursor: pointer;
}
.lb-nav {
  position: absolute; top: 50%; transform: translateY(-50%); z-index: 5; width: 46px; height: 46px;
  border-radius: 50%; border: 0; background: rgba(255, 255, 255, 0.14); color: #fff;
  display: grid; place-items: center; cursor: pointer;
}
.lb-nav.prev { left: 20px; }
.lb-nav.next { right: 20px; }
.lb-stage { flex: 1; min-height: 0; display: grid; place-items: center; padding: 28px 56px; }
.lb-stage img { max-width: 100%; max-height: 78vh; object-fit: contain; border-radius: 8px; }
.lb-bar {
  display: flex; align-items: center; justify-content: space-between; gap: 16px;
  max-width: 980px; width: 100%; margin: 0 auto; padding: 12px 18px;
  border-radius: 12px; background: rgba(30, 41, 59, 0.8); border: 1px solid rgba(148, 163, 184, 0.25);
}
.lb-dl {
  display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 16px;
  border-radius: 8px; background: #2563eb; color: #fff; font-size: 13.5px; font-weight: 500; text-decoration: none;
}
@media (max-width: 680px) {
  .hero { padding: 24px 20px; }
  .hero h1 { font-size: 22px; }
  .lb-stage { padding: 12px 0; }
}
</style>
