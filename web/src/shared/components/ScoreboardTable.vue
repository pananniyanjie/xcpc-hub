<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import type {
  ProblemItem,
  ScoreboardPayload,
  ScoreboardRow,
  CLICSTeamItem,
} from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import BalloonBadge from './BalloonBadge.vue'

const props = withDefaults(
  defineProps<{
    contestId: string
    dark?: boolean
    compact?: boolean
    limitRows?: number
    autoRefreshMs?: number
  }>(),
  {
    dark: false,
    compact: false,
    limitRows: 0,
    autoRefreshMs: 8000,
  }
)

const loading = ref(false)
const searchQuery = ref('')
const groupFilter = ref('all')
const problems = ref<ProblemItem[]>([])
const teamsMap = ref<Record<string, CLICSTeamItem>>({})
const orgsMap = ref<Record<string, string>>({})
const scoreboard = ref<ScoreboardPayload | null>(null)
const lastUpdated = ref('')

let refreshTimer: number | null = null

const isFrozen = computed(() => {
  const st = scoreboard.value?.state
  return Boolean(st?.frozen && !st?.thawed)
})

const problemSolveCounts = computed(() => {
  const counts: Record<string, { solved: number; pending: number }> = {}
  for (const p of problems.value) {
    counts[p.id] = { solved: 0, pending: 0 }
  }
  for (const row of scoreboard.value?.rows || []) {
    for (const c of row.problems || []) {
      if (!counts[c.problem_id]) counts[c.problem_id] = { solved: 0, pending: 0 }
      if (c.solved) counts[c.problem_id].solved++
      if (c.num_pending > 0) counts[c.problem_id].pending += c.num_pending
    }
  }
  return counts
})

const filteredRows = computed<ScoreboardRow[]>(() => {
  const rows = scoreboard.value?.rows || []
  const q = searchQuery.value.trim().toLowerCase()
  const out = rows.filter((r) => {
    const tm = teamsMap.value[r.team_id]
    if (groupFilter.value === 'official' && tm?.group_ids?.includes('observers')) {
      return false
    }
    if (groupFilter.value === 'girls' && !tm?.group_ids?.includes('girls')) {
      return false
    }
    if (!q) return true
    const orgName = tm?.organization_id ? orgsMap.value[tm.organization_id] || '' : ''
    const hay = `${r.team_id} ${tm?.name || ''} ${tm?.display_name || ''} ${tm?.label || ''} ${orgName}`.toLowerCase()
    return hay.includes(q)
  })
  return props.limitRows > 0 ? out.slice(0, props.limitRows) : out
})

async function fetchAll() {
  if (!props.contestId) return
  loading.value = true
  try {
    const cid = encodeURIComponent(props.contestId)
    const [sb, probs, tms, orgs] = await Promise.all([
      apiFetch<ScoreboardPayload>(`/api/contests/${cid}/scoreboard`),
      apiFetch<ProblemItem[]>(`/api/contests/${cid}/problems`),
      apiFetch<CLICSTeamItem[]>(`/api/contests/${cid}/teams`),
      apiFetch<Array<{ id: string; name: string }>>(`/api/contests/${cid}/organizations`).catch(
        () => []
      ),
    ])
    scoreboard.value = sb
    problems.value = Array.isArray(probs) ? probs : []
    const tMap: Record<string, CLICSTeamItem> = {}
    for (const t of Array.isArray(tms) ? tms : []) {
      tMap[t.id] = t
    }
    teamsMap.value = tMap

    const oMap: Record<string, string> = {}
    for (const o of Array.isArray(orgs) ? orgs : []) {
      oMap[o.id] = o.name
    }
    orgsMap.value = oMap
    lastUpdated.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
  } catch {
    // keep stale data if offline
  } finally {
    loading.value = false
  }
}

function getCell(row: ScoreboardRow, probId: string) {
  return row.problems?.find((c) => c.problem_id === probId)
}

function formatCellMain(row: ScoreboardRow, probId: string): string {
  const c = getCell(row, probId)
  if (!c) return ''
  if (c.solved) {
    const extra = Math.max(0, c.num_judged - 1)
    return extra > 0 ? `+${extra}` : '+'
  }
  if (c.num_pending > 0) {
    return c.num_judged > 0 ? `? ${c.num_judged}+${c.num_pending}` : `? ${c.num_pending}`
  }
  if (c.num_judged > 0) {
    return `-${c.num_judged}`
  }
  return ''
}

watch(
  () => props.contestId,
  () => {
    void fetchAll()
  }
)

onMounted(() => {
  void fetchAll()
  if (props.autoRefreshMs > 0) {
    refreshTimer = window.setInterval(() => {
      void fetchAll()
    }, props.autoRefreshMs)
  }
})

onUnmounted(() => {
  if (refreshTimer !== null) clearInterval(refreshTimer)
})

defineExpose({ refresh: fetchAll })
</script>

<template>
  <div class="sb-wrapper" :class="{ 'sb-dark': dark }">
    <!-- Freeze Banner -->
    <div v-if="isFrozen" class="freeze-banner">
      <span class="freeze-icon">❄</span>
      <div>
        <strong>当前处于封榜冲刺阶段 (Scoreboard Frozen)</strong>
        <span>封榜期间新提交判题结果对外隐藏显示为「?」，悬念将在闭幕式滚榜揭晓！</span>
      </div>
    </div>

    <!-- Filter Bar -->
    <div v-if="!compact" class="sb-controls">
      <div class="sb-filters">
        <input
          v-model="searchQuery"
          class="input sb-search"
          placeholder="搜索学校 / 队名 / 机位号..."
        />
        <select v-model="groupFilter" class="select sb-group-select">
          <option value="all">全部参赛队伍 ({{ scoreboard?.rows?.length || 0 }})</option>
          <option value="official">正式评奖队伍</option>
          <option value="girls">女队组别 (Girls)</option>
        </select>
      </div>
      <div class="sb-meta">
        <span v-if="lastUpdated" class="sb-sync-time">同步于 {{ lastUpdated }}</span>
        <button class="btn btn-sm" :class="dark ? 'btn-dark' : 'btn-ghost'" @click="fetchAll">
          {{ loading ? '刷新中...' : '刷新榜单' }}
        </button>
      </div>
    </div>

    <div class="table-wrap sb-table-wrap">
      <table class="sb-table tabular">
        <thead>
          <tr>
            <th class="col-rank">排名</th>
            <th class="col-seat">机位</th>
            <th class="col-team">学校与参赛队伍</th>
            <th class="col-solved">解题</th>
            <th class="col-penalty">总罚时</th>
            <th v-for="prob in problems" :key="prob.id" class="col-prob">
              <div class="prob-th">
                <BalloonBadge
                  :label="prob.label"
                  :rgb="prob.rgb"
                  :color-name="prob.color"
                  size="sm"
                />
                <span class="prob-stat">
                  {{ problemSolveCounts[prob.id]?.solved || 0 }} AC
                </span>
              </div>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="filteredRows.length === 0">
            <td :colspan="5 + problems.length" class="sb-empty">
              暂无排行榜队伍数据（可在赛务后台导入队伍或启动评测流接入）
            </td>
          </tr>
          <tr v-for="row in filteredRows" :key="row.team_id">
            <td class="col-rank">
              <span
                class="rank-pill"
                :class="{
                  'rank-gold': row.rank === 1,
                  'rank-silver': row.rank === 2,
                  'rank-bronze': row.rank === 3,
                }"
              >
                {{ teamsMap[row.team_id]?.group_ids?.includes('observers') ? '*' : row.rank }}
              </span>
            </td>
            <td class="col-seat mono">
              {{ teamsMap[row.team_id]?.label || row.team_id }}
            </td>
            <td class="col-team">
              <div class="team-cell">
                <img
                  v-if="teamsMap[row.team_id]?.organization_id"
                  class="org-badge"
                  :src="`/api/v1/media/badge/${encodeURIComponent(contestId)}/${encodeURIComponent(teamsMap[row.team_id]!.organization_id!)}.svg`"
                  alt=""
                />
                <div class="team-texts">
                  <div class="team-main">
                    {{ teamsMap[row.team_id]?.display_name || teamsMap[row.team_id]?.name || row.team_id }}
                    <span
                      v-if="teamsMap[row.team_id]?.group_ids?.includes('observers')"
                      class="tag-star"
                    >
                      打星
                    </span>
                    <span
                      v-if="teamsMap[row.team_id]?.group_ids?.includes('girls')"
                      class="tag-girl"
                    >
                      女队
                    </span>
                  </div>
                  <div v-if="teamsMap[row.team_id]?.location?.description" class="team-sub">
                    {{ teamsMap[row.team_id]?.location?.description }}
                  </div>
                </div>
              </div>
            </td>
            <td class="col-solved">
              <strong>{{ row.score?.num_solved ?? 0 }}</strong>
            </td>
            <td class="col-penalty">{{ row.score?.total_time ?? 0 }}</td>
            <td v-for="prob in problems" :key="prob.id" class="col-prob">
              <div
                v-if="formatCellMain(row, prob.id)"
                class="verdict-cell"
                :class="{
                  'is-fb': getCell(row, prob.id)?.first_to_solve,
                  'is-ac': getCell(row, prob.id)?.solved && !getCell(row, prob.id)?.first_to_solve,
                  'is-pending':
                    !getCell(row, prob.id)?.solved && (getCell(row, prob.id)?.num_pending || 0) > 0,
                  'is-wa':
                    !getCell(row, prob.id)?.solved &&
                    (getCell(row, prob.id)?.num_pending || 0) === 0 &&
                    (getCell(row, prob.id)?.num_judged || 0) > 0,
                }"
              >
                <div class="v-main">{{ formatCellMain(row, prob.id) }}</div>
                <div v-if="getCell(row, prob.id)?.solved" class="v-time">
                  {{ getCell(row, prob.id)?.time }}m
                </div>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.sb-wrapper {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.freeze-banner {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 11px 16px;
  border-radius: var(--radius-md);
  background: linear-gradient(90deg, #0284c7, #1d4ed8);
  color: #ffffff;
  font-size: 13px;
  box-shadow: 0 4px 12px rgba(2, 132, 199, 0.25);
}

.freeze-banner strong {
  display: block;
  font-size: 14px;
}

.freeze-icon {
  font-size: 24px;
  line-height: 1;
}

.sb-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.sb-filters {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.sb-search {
  width: 240px;
}

.sb-group-select {
  width: 180px;
}

.sb-meta {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  color: var(--text-muted);
}

.sb-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}

.sb-table th {
  background: #f8fafc;
  padding: 8px 8px;
  border-bottom: 2px solid #cbd5e1;
  text-align: center;
}

.sb-table th.col-team {
  text-align: left;
}

.sb-table td {
  padding: 6px 8px;
  border-bottom: 1px solid #e2e8f0;
  text-align: center;
}

.sb-table td.col-team {
  text-align: left;
}

.sb-dark .sb-table-wrap {
  border-color: #1e293b;
}

.sb-dark .sb-table th {
  background: #0f172a;
  color: #cbd5e1;
  border-bottom-color: #334155;
}

.sb-dark .sb-table td {
  border-bottom-color: #1e293b;
  color: #f1f5f9;
}

.sb-dark .sb-search,
.sb-dark .sb-group-select {
  background: #0f172a;
  color: #f8fafc;
  border-color: #334155;
}

.col-rank {
  width: 58px;
}
.col-seat {
  width: 76px;
  font-size: 12px;
  font-weight: 700;
}
.col-solved {
  width: 58px;
  font-size: 15px;
}
.col-penalty {
  width: 68px;
  color: #64748b;
}
.sb-dark .col-penalty {
  color: #94a3b8;
}
.col-prob {
  min-width: 62px;
}

.prob-th {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
}

.prob-stat {
  font-size: 10.5px;
  font-weight: 600;
  color: #64748b;
}
.sb-dark .prob-stat {
  color: #94a3b8;
}

.rank-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 28px;
  height: 24px;
  border-radius: 6px;
  font-weight: 800;
}

.rank-gold {
  background: #fef08a;
  color: #854d0e;
  border: 1px solid #eab308;
}
.rank-silver {
  background: #e2e8f0;
  color: #1e293b;
  border: 1px solid #94a3b8;
}
.rank-bronze {
  background: #fed7aa;
  color: #9a3412;
  border: 1px solid #f97316;
}

.team-cell {
  display: flex;
  align-items: center;
  gap: 9px;
}

.org-badge {
  width: 28px;
  height: 28px;
  border-radius: 6px;
  flex-shrink: 0;
}

.team-main {
  font-weight: 700;
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.team-sub {
  font-size: 11px;
  color: #64748b;
}
.sb-dark .team-sub {
  color: #94a3b8;
}

.tag-star {
  font-size: 10px;
  background: #e2e8f0;
  color: #334155;
  padding: 1px 5px;
  border-radius: 4px;
}

.tag-girl {
  font-size: 10px;
  background: #fce7f3;
  color: #be185d;
  padding: 1px 5px;
  border-radius: 4px;
}

.verdict-cell {
  border-radius: 6px;
  padding: 4px 5px;
  line-height: 1.15;
  min-height: 36px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
}

.verdict-cell .v-main {
  font-weight: 800;
  font-size: 13px;
}

.verdict-cell .v-time {
  font-size: 10.5px;
  opacity: 0.9;
}

.is-fb {
  background: #047857;
  color: #ffffff;
  box-shadow: inset 0 0 0 1.5px #fde047;
}

.is-ac {
  background: #22c55e;
  color: #052e16;
}

.is-pending {
  background: #38bdf8;
  color: #082f49;
}

.is-wa {
  background: #fecaca;
  color: #7f1d1d;
}
.sb-dark .is-wa {
  background: #7f1d1d;
  color: #fecaca;
}

.sb-empty {
  padding: 32px !important;
  color: #64748b;
}
</style>
