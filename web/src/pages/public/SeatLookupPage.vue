<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { NInput } from 'naive-ui'
import { MapPin } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import EmptyState from '@/components/EmptyState.vue'

const contest = useContestStore()
const { terms, isIndividual } = useTerms()
const lookupKeys = computed(() => (isIndividual.value ? '姓名、学号' : `姓名、学号、${terms.value.entryName}`))

const query = ref('')
const teams = ref<any[]>([])
const loadError = ref(false)
let currentSearch = 0

const matches = computed(() => teams.value)
const tooShort = computed(() => [...query.value.trim()].length < 2)

async function loadSeats() {
  const cid = contest.currentContestId
  if (!cid) return
  const search = ++currentSearch
  const keyword = query.value.trim()
  // 公开寻座至少 2 个字，避免枚举全部队伍
  if ([...keyword].length < 2) {
    teams.value = []
    loadError.value = false
    return
  }
  try {
    const res = await api.get<any[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats/locate?q=${encodeURIComponent(keyword)}`)
    if (search !== currentSearch || keyword !== query.value.trim()) return
    loadError.value = false
    teams.value = (Array.isArray(res) ? res : []).map((r: any) => ({
      id: r.team_id,
      name: r.display_name || r.team_name,
      organization_name: r.organization || r.class_name,
      seat_id: r.seat_code,
      room_name: r.room_name,
    }))
  } catch {
    if (search !== currentSearch || keyword !== query.value.trim()) return
    loadError.value = true
    teams.value = []
  }
}

watch(() => contest.currentContestId, loadSeats, { immediate: true })
let searchTimer: ReturnType<typeof setTimeout> | null = null
watch(query, () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(loadSeats, 250)
})
onMounted(loadSeats)
</script>

<template>
  <div class="seat-lookup">
    <div class="search-hero xh-card">
      <h1>寻座导航</h1>
      <p>输入{{ isIndividual ? terms.entryName : terms.entryName + '、' + terms.members + '姓名' }}或座位号。</p>
      <NInput class="max-w-[520px]!" v-model:value="query" size="large" :placeholder="`${lookupKeys}或座位号`" clearable />
    </div>

    <div v-if="matches.length === 0" class="xh-card">
      <EmptyState v-if="tooShort" title="输入关键字开始查询" :description="`至少输入 2 个字，例如${lookupKeys}或座位号。`" />
      <EmptyState v-else-if="loadError" title="座位查询失败" description="请检查网络后重试，或向现场报到台咨询。" action-label="重新查询" @action="loadSeats" />
      <EmptyState v-else title="未找到座位" description="请核对查询信息，或向现场报到台咨询。" />
    </div>

    <div v-else class="res-grid">
      <div v-for="t in matches" :key="t.id" class="xh-card s-card">
        <div class="seat-badge mono">
          <MapPin :size="15" />
          <span>{{ t.seat_id || '待分配' }}</span>
        </div>
        <div class="t-name">{{ t.name || t.team_name }}</div>
        <div class="t-org">{{ t.organization_name || t.org_name || '参赛单位' }}</div>
        <div v-if="t.room_name" class="t-room">{{ t.room_name }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.seat-lookup { display: flex; flex-direction: column; gap: 18px; }
.search-hero { padding: 26px; display: flex; flex-direction: column; align-items: center; text-align: center; gap: 10px; }
.search-hero h1 { margin: 0; font-size: 22px; font-weight: 800; }
.search-hero p { margin: 0 0 6px; font-size: 13.5px; color: var(--fg-3); }
.res-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
.s-card { padding: 16px 18px; display: flex; flex-direction: column; gap: 6px; }
.seat-badge {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 10px;
  border-radius: 999px;
  background: var(--brand-soft);
  color: var(--brand);
  font-size: 14px;
  font-weight: 800;
}
.t-name { font-size: 15px; font-weight: 700; margin-top: 4px; }
.t-org { font-size: 13px; color: var(--fg-2); }
.t-room { font-size: 12px; color: var(--fg-3); }
</style>
