<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NInput } from 'naive-ui'
import { Snowflake } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useScoreboardEntries } from '@/app/api/scoreboardEntries'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import BalloonDot from '@/components/BalloonDot.vue'
import FilterChips from '@/components/FilterChips.vue'
import EmptyState from '@/components/EmptyState.vue'

const contest = useContestStore()
const { terms } = useTerms()
const { entryName, organizationName } = useScoreboardEntries()

const groupFilter = ref('all')
const keyword = ref('')
const rows = ref<any[]>([])
const loadError = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const isFrozen = computed(() => contest.currentStage === 'FROZEN')

const chips = computed(() => [
  { value: 'all', label: '总榜' },
  { value: 'formal', label: '正式参赛' },
  { value: 'star', label: terms.value.starTag },
  { value: 'girl', label: terms.value.girlTag },
  { value: 'freshman', label: terms.value.freshmanTag },
])

const filteredRows = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return rows.value.filter((r) => {
    if (groupFilter.value !== 'all') {
      const groups: string[] = r.group_ids || r.group_codes || []
      if (groups.length && !groups.includes(groupFilter.value)) return false
    }
    if (!q) return true
    return (
      String(r.team_name || r.name || entryName(r.team_id)).toLowerCase().includes(q) ||
      String(r.organization_name || r.org_name || organizationName(r.team_id)).toLowerCase().includes(q)
    )
  })
})

async function loadBoard() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<any>(`/api/contests/${encodeURIComponent(cid)}/scoreboard`)
    loadError.value = false
    rows.value = Array.isArray(res?.rows) ? res.rows : Array.isArray(res) ? res : []
  } catch {
    loadError.value = true
    rows.value = []
  }
}

watch(() => contest.currentContestId, loadBoard, { immediate: true })
onMounted(() => {
  pollTimer = setInterval(loadBoard, 8000)
})
onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<template>
  <div class="pub-board">
    <div class="board-head">
      <div>
        <h1>{{ contest.currentContest?.name || '实时榜单' }}</h1>
      </div>
      <div class="right-filters">
        <FilterChips v-model="groupFilter" :options="chips" query-key="view" />
        <NInput class="w-[200px]!" v-model:value="keyword" placeholder="如浙江大学" aria-label="搜索榜单" clearable />
      </div>
    </div>

    <div v-if="isFrozen" class="frozen-banner">
      <Snowflake :size="16" />
      <span>已封榜。封榜后的新提交以「?」显示，最终排名将在颁奖时揭晓。</span>
    </div>

    <div v-if="filteredRows.length === 0" class="xh-card">
      <EmptyState v-if="loadError" title="榜单加载失败" description="请检查网络后重试。" action-label="刷新榜单" @action="loadBoard" />
      <EmptyState v-else-if="rows.length" title="未找到结果" description="请调整关键词或组别。" />
      <EmptyState v-else title="暂无排名" description="开赛并产生评测结果后，这里会显示排名。" />
    </div>

    <div v-else class="xh-card table-wrap">
      <table>
        <thead>
          <tr>
            <th class="w-[68px]!">名次</th>
            <th>{{ terms.entryName }}</th>
            <th>所属院校</th>
            <th class="w-[78px]! text-center">解题</th>
            <th class="w-[88px]! text-right">总罚时</th>
            <th class="text-center" v-for="p in contest.problems" :key="p.id">
              <BalloonDot :label="p.label || p.id" :color="p.color" :size="20" />
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(r, idx) in filteredRows" :key="r.team_id || idx">
            <td class="mono bold">{{ r.rank ?? idx + 1 }}</td>
            <td class="bold">{{ r.team_name || r.name || entryName(r.team_id) || '—' }}</td>
            <td>{{ r.organization_name || r.org_name || organizationName(r.team_id) || '—' }}</td>
            <td class="mono bold text-center">{{ r.score?.num_solved ?? r.num_solved ?? 0 }}</td>
            <td class="mono text-right">{{ r.score?.total_time ?? r.total_time ?? 0 }}</td>
            <td v-for="p in contest.problems" :key="p.id" class="p-td">
              <span
                class="cell-box"
                :class="{
                  ac: (r.problems || []).find((x: any) => x.problem_id === p.id)?.solved,
                  pend: (r.problems || []).find((x: any) => x.problem_id === p.id)?.num_pending > 0,
                  wa:
                    !(r.problems || []).find((x: any) => x.problem_id === p.id)?.solved &&
                    (r.problems || []).find((x: any) => x.problem_id === p.id)?.num_judged > 0,
                }"
              >
                <template v-if="(r.problems || []).find((x: any) => x.problem_id === p.id)?.solved">
                  +{{ (r.problems || []).find((x: any) => x.problem_id === p.id)?.num_judged > 1 ? (r.problems || []).find((x: any) => x.problem_id === p.id).num_judged - 1 : '' }}
                </template>
                <template v-else-if="(r.problems || []).find((x: any) => x.problem_id === p.id)?.num_pending > 0">?</template>
                <template v-else-if="(r.problems || []).find((x: any) => x.problem_id === p.id)?.num_judged > 0">
                  -{{ (r.problems || []).find((x: any) => x.problem_id === p.id).num_judged }}
                </template>
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.pub-board { display: flex; flex-direction: column; gap: 16px; }
.board-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.board-head h1 { margin: 0; font-size: 22px; font-weight: 800; }
.right-filters { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }

.frozen-banner {
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--frozen-soft);
  border: 1px solid rgba(59, 130, 246, 0.3);
  color: #1d4ed8;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
.table-wrap { overflow-x: auto; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th, td { padding: 10px 10px; border-bottom: 1px solid var(--line); text-align: left; }
th { background: var(--bg-subtle); color: var(--fg-3); font-weight: 600; }
.bold { font-weight: 700; }
.p-td { text-align: center; padding: 6px 4px; }
.cell-box {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 36px;
  height: 26px;
  border-radius: 6px;
  font-family: var(--font-mono);
  font-size: 12px;
  font-weight: 700;
}
.cell-box.ac { background: var(--ok-soft); color: #0f7a53; }
.cell-box.pend { background: var(--frozen-soft); color: #1d4ed8; }
.cell-box.wa { background: var(--danger-soft); color: var(--danger); }
</style>
