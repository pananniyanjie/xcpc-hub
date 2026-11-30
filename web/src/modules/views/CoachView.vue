<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import {
  CHECKIN_STAGES,
  getCheckinStep,
  getCheckinLabel,
} from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import { appState, notify } from '@/shared/store'

interface CoachTeamRow {
  team_id: string
  team_name: string
  checkin_stage: string
  room_name: string
  seat_code: string
  photo_url: string
  rank: number
  score: { num_solved?: number; total_time?: number } | null
  desktop_hls: string
}

const orgId = ref(appState.session?.org_id || 'all')
const orgOptions = ref<Array<{ id: string; name: string }>>([])
const teams = ref<CoachTeamRow[]>([])
const loading = ref(false)
const previewTeam = ref<CoachTeamRow | null>(null)

const checkedInCount = computed(
  () => teams.value.filter((t) => getCheckinStep(t.checkin_stage) >= 5).length
)

const bestRank = computed(() => {
  const ranks = teams.value.map((t) => t.rank).filter((r) => r > 0)
  return ranks.length > 0 ? Math.min(...ranks) : 0
})

const totalSolved = computed(() =>
  teams.value.reduce((acc, t) => acc + Number(t.score?.num_solved || 0), 0)
)

const excelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'teams') : '#'
)

function buildStreamUrl(hlsPath: string): string {
  const tok = encodeURIComponent(getEffectiveStaffToken())
  return `${hlsPath}${hlsPath.includes('?') ? '&' : '?'}token=${tok}`
}

async function fetchCoachData() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  try {
    const [orgs, view] = await Promise.all([
      apiFetch<Array<{ id: string; name: string }>>(
        `/api/contests/${encodeURIComponent(cid)}/organizations`
      ).catch(() => []),
      apiFetch<{ contest_id: string; org_id: string; teams: CoachTeamRow[] }>(
        `/api/v1/views/coach/${encodeURIComponent(cid)}/${encodeURIComponent(orgId.value || 'all')}`
      ),
    ])
    orgOptions.value = Array.isArray(orgs) ? orgs : []
    teams.value = Array.isArray(view.teams) ? view.teams : []
  } catch (err: any) {
    notify(`加载教练视图失败: ${err.message}`, 'error')
  } finally {
    loading.value = false
  }
}

function downloadCoachTranscriptCSV() {
  const header = ['排名', '队伍ID', '队伍名称', '机房', '机位号', '7步检录状态', '解题数', '总罚时']
  const rows = teams.value.map((t) => [
    String(t.rank || '-'),
    t.team_id,
    `"${(t.team_name || '').replace(/"/g, '""')}"`,
    t.room_name || '-',
    t.seat_code || '-',
    getCheckinLabel(t.checkin_stage),
    String(t.score?.num_solved ?? 0),
    String(t.score?.total_time ?? 0),
  ])
  const csv = '\uFEFF' + [header.join(','), ...rows.map((r) => r.join(','))].join('\n')
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `coach_transcript_${appState.currentContestId}_${orgId.value}.csv`
  a.click()
  URL.revokeObjectURL(url)
  notify('本校代表队实时成绩单已导出', 'success')
}

watch([() => appState.currentContestId, orgId], () => {
  void fetchCoachData()
})

onMounted(() => {
  void fetchCoachData()
})
</script>

<template>
  <main class="container coach-page">
    <section class="card coach-top">
      <div>
        <span class="badge badge-emerald">高校带队教练工作台 (/coach)</span>
        <h1 style="margin: 6px 0 2px; font-size: 22px">本校代表队 7 步检录、实时成绩与桌面流巡视</h1>
        <p class="card-subtitle">实时追踪参赛队员到位签到进度、解题排名、现场实拍照片与远程 HLS 桌面监控流</p>
      </div>
      <div class="coach-controls">
        <select v-model="orgId" class="select" style="width: 220px">
          <option value="all">查看全部参赛院校 (All Orgs)</option>
          <option v-for="o in orgOptions" :key="o.id" :value="o.id">{{ o.name }} ({{ o.id }})</option>
        </select>
        <button class="btn btn-emerald" @click="downloadCoachTranscriptCSV">
          📥 导出本校成绩单 (.csv)
        </button>
        <a :href="excelUrl" class="btn btn-primary" target="_blank">
          📊 导出全量队伍 (.xlsx)
        </a>
        <button class="btn btn-ghost" @click="fetchCoachData">
          {{ loading ? '同步中...' : '刷新' }}
        </button>
      </div>
    </section>

    <!-- KPI Row -->
    <div class="grid-4">
      <div class="kpi-card">
        <span class="kpi-label">代表队总数</span>
        <span class="kpi-value">{{ teams.length }}</span>
      </div>
      <div class="kpi-card">
        <span class="kpi-label">已完成 7 步检录就绪</span>
        <span class="kpi-value" style="color: #059669">{{ checkedInCount }} / {{ teams.length }}</span>
      </div>
      <div class="kpi-card">
        <span class="kpi-label">本校最优实时排名</span>
        <span class="kpi-value" style="color: #2563eb">{{ bestRank ? `#${bestRank}` : '—' }}</span>
      </div>
      <div class="kpi-card">
        <span class="kpi-label">累计通过题数 (AC)</span>
        <span class="kpi-value">{{ totalSolved }}</span>
      </div>
    </div>

    <!-- Teams Table -->
    <section class="card">
      <div class="card-header">
        <h2 class="card-title">本校参赛队伍全景状态表</h2>
        <div class="stage-legend">
          <span v-for="st in CHECKIN_STAGES" :key="st.code" class="badge badge-slate">
            {{ st.label }}
          </span>
        </div>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>实时排名</th>
              <th>队伍信息</th>
              <th>机房与机位号</th>
              <th>7 步签到状态进度</th>
              <th>解题 / 罚时</th>
              <th>现场实拍照片</th>
              <th>远程桌面流</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="teams.length === 0">
              <td colspan="7" style="text-align: center; padding: 28px; color: #64748b">
                当前筛选下暂无参赛队伍记录
              </td>
            </tr>
            <tr v-for="tm in teams" :key="tm.team_id">
              <td class="tabular">
                <strong style="font-size: 16px">#{{ tm.rank || '—' }}</strong>
              </td>
              <td>
                <div style="font-weight: 700">{{ tm.team_name }}</div>
                <div class="mono" style="font-size: 11.5px; color: #64748b">{{ tm.team_id }}</div>
              </td>
              <td class="mono">
                <span v-if="tm.seat_code" class="badge badge-blue">
                  {{ tm.room_name }} · {{ tm.seat_code }}
                </span>
                <span v-else class="badge badge-slate">待排座</span>
              </td>
              <td>
                <div class="step-track">
                  <span
                    v-for="n in 7"
                    :key="n"
                    class="step-dot"
                    :class="{ done: n <= getCheckinStep(tm.checkin_stage) }"
                  ></span>
                </div>
                <div class="step-text">{{ getCheckinLabel(tm.checkin_stage) }}</div>
              </td>
              <td class="tabular">
                <strong>{{ tm.score?.num_solved ?? 0 }} 题</strong>
                <span style="color: #64748b"> / {{ tm.score?.total_time ?? 0 }}m</span>
              </td>
              <td>
                <img
                  v-if="tm.photo_url"
                  :src="tm.photo_url"
                  class="site-thumb"
                  alt="现场照"
                />
                <span v-else style="font-size: 12px; color: #94a3b8">待摄影师上传</span>
              </td>
              <td>
                <button class="btn btn-dark btn-sm" @click="previewTeam = tm">
                  📺 预览桌面 HLS 流
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Desktop HLS Stream Modal -->
    <div v-if="previewTeam" class="modal-backdrop" @click.self="previewTeam = null">
      <div class="modal-panel" style="max-width: 780px">
        <div class="card-header">
          <div>
            <span class="badge badge-blue">边缘考试客户端 HLS 桌面直播流网关</span>
            <h3 class="card-title" style="margin-top: 4px">
              {{ previewTeam.team_name }} ({{ previewTeam.room_name }} {{ previewTeam.seat_code }})
            </h3>
          </div>
          <button class="btn btn-ghost btn-sm" @click="previewTeam = null">关闭预览</button>
        </div>

        <div class="hls-player-box">
          <video
            controls
            autoplay
            muted
            class="hls-video"
            :src="buildStreamUrl(previewTeam.desktop_hls)"
          ></video>
          <div class="hls-url-bar mono">
            流网关地址: {{ previewTeam.desktop_hls }} (支持 VLC / ICPC Live v3 / Safari 原生或边缘推流接入)
          </div>
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.coach-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.coach-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.coach-controls {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.stage-legend {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.step-track {
  display: flex;
  gap: 4px;
  margin-bottom: 4px;
}

.step-dot {
  width: 18px;
  height: 6px;
  border-radius: 3px;
  background: #e2e8f0;
}

.step-dot.done {
  background: #10b981;
}

.step-text {
  font-size: 12px;
  font-weight: 600;
  color: #065f46;
}

.site-thumb {
  width: 68px;
  height: 44px;
  object-fit: cover;
  border-radius: 6px;
  border: 1px solid var(--border-light);
}

.hls-player-box {
  background: #020617;
  border-radius: 12px;
  overflow: hidden;
}

.hls-video {
  width: 100%;
  aspect-ratio: 16 / 9;
  background: #0f172a;
  display: block;
}

.hls-url-bar {
  padding: 10px 14px;
  font-size: 12px;
  color: #94a3b8;
  border-top: 1px solid #1e293b;
}
</style>
