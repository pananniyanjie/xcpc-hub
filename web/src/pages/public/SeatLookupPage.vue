<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { NInput } from 'naive-ui'
import { MapPin } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import EmptyState from '@/components/EmptyState.vue'
import RoomMap from '@/components/RoomMap.vue'

interface LookupRoomSeat {
  seat_id: string
  seat_code: string
  row_idx: number
  col_idx: number
  pos_x: number
  pos_y: number
  status: string
}

interface LookupMatch {
  id: string
  name: string
  organization_name: string
  members: string[]
  seat_db_id: string
  seat_code: string
  room_id: string
  room_name: string
  vector_elements: any[]
  room_seats: LookupRoomSeat[]
}

const contest = useContestStore()
const { terms, isIndividual } = useTerms()
const lookupKeys = computed(() => (isIndividual.value ? '姓名、学号' : `姓名、学号、${terms.value.entryName}`))

const query = ref('')
const teams = ref<LookupMatch[]>([])
const activeTeamId = ref('')
const loadError = ref(false)
let currentSearch = 0

const matches = computed(() => teams.value)
const activeMatch = computed(() => matches.value.find((m) => m.id === activeTeamId.value) || matches.value[0] || null)
const tooShort = computed(() => [...query.value.trim()].length < 2)

async function loadSeats() {
  const cid = contest.currentContestId
  if (!cid) return
  const search = ++currentSearch
  const keyword = query.value.trim()
  if ([...keyword].length < 2) {
    teams.value = []
    activeTeamId.value = ''
    loadError.value = false
    return
  }
  try {
    const res = await api.get<any[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats/locate?q=${encodeURIComponent(keyword)}`)
    if (search !== currentSearch || keyword !== query.value.trim()) return
    loadError.value = false
    const list: LookupMatch[] = (Array.isArray(res) ? res : []).map((r: any) => ({
      id: String(r.team_id || ''),
      name: String(r.display_name || r.team_name || ''),
      organization_name: String(r.organization || r.class_name || ''),
      members: Array.isArray(r.members) ? r.members : [],
      seat_db_id: String(r.seat_id || ''),
      seat_code: String(r.seat_code || ''),
      room_id: String(r.room_id || ''),
      room_name: String(r.room_name || ''),
      vector_elements: Array.isArray(r.vector_elements) ? r.vector_elements : [],
      room_seats: Array.isArray(r.room_seats) ? r.room_seats : [],
    }))
    teams.value = list
    if (!list.some((x) => x.id === activeTeamId.value)) {
      activeTeamId.value = list[0]?.id || ''
    }
  } catch {
    if (search !== currentSearch || keyword !== query.value.trim()) return
    loadError.value = true
    teams.value = []
  }
}

const activeMapSeats = computed<LookupRoomSeat[]>(() => {
  const m = activeMatch.value
  if (!m || !m.room_seats.length) return []
  return m.room_seats.map((s, idx) => ({
    ...s,
    pos_x: s.pos_x || (s.col_idx ?? idx % 8) * 112 + 60,
    pos_y: s.pos_y || (s.row_idx ?? Math.floor(idx / 8)) * 78 + 90,
  }))
})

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
      <p>输入{{ isIndividual ? terms.entryName : terms.entryName + '、' + terms.members + '姓名' }}或座位号，查看机房平面图精确位置。</p>
      <NInput class="max-w-[520px]!" v-model:value="query" size="large" :placeholder="`${lookupKeys}或座位号`" clearable />
    </div>

    <div v-if="matches.length === 0" class="xh-card">
      <EmptyState v-if="tooShort" title="输入关键字开始查询" :description="`至少输入 2 个字，例如${lookupKeys}或座位号。`" />
      <EmptyState v-else-if="loadError" title="座位查询失败" description="请检查网络后重试，或向现场报到台咨询。" action-label="重新查询" @action="loadSeats" />
      <EmptyState v-else title="未找到座位" description="请核对查询信息，或向现场报到台咨询。" />
    </div>

    <template v-else>
      <div class="res-grid">
        <button
          v-for="t in matches"
          :key="t.id"
          type="button"
          class="xh-card s-card"
          :class="{ active: activeMatch?.id === t.id }"
          @click="activeTeamId = t.id"
        >
          <div class="seat-badge mono">
            <MapPin :size="15" />
            <span>{{ t.seat_code || '待分配' }}</span>
          </div>
          <div class="t-name">{{ t.name }}</div>
          <div class="t-org">{{ t.organization_name || '参赛单位' }}</div>
          <div v-if="t.members?.length" class="t-members">{{ t.members.join(' · ') }}</div>
          <div v-if="t.room_name" class="t-room">{{ t.room_name }}</div>
        </button>
      </div>

      <!-- 默认使用真实机房平面图展示位置（支持拖拽平移与缩放） -->
      <div v-if="activeMatch && activeMapSeats.length" class="xh-card floor-card">
        <div class="floor-head">
          <div>
            <div class="floor-title">{{ activeMatch.room_name }} · 机房平面位置图</div>
            <div class="floor-sub">
              目标座位：<strong class="mono text-brand">{{ activeMatch.seat_code }}</strong>（{{ activeMatch.name }}） · 可拖拽平移、滚轮缩放查看周边参照物
            </div>
          </div>
          <div class="floor-legend">
            <span><i class="lg-dot target" />您的座位</span>
            <span><i class="lg-dot normal" />其他机位</span>
            <span><i class="lg-dot spare" />备用机</span>
          </div>
        </div>
        <div class="floor-body">
          <RoomMap
            :seats="activeMapSeats"
            :elements="activeMatch.vector_elements"
            :key-of="(s: LookupRoomSeat) => s.seat_id"
            :height="480"
            :max-scale="1.25"
            interactive
          >
            <template #default="{ seat: s }">
              <div
                class="lookup-seat"
                :class="{
                  target: s.seat_id === activeMatch.seat_db_id || s.seat_code === activeMatch.seat_code,
                  spare: s.status === 'spare',
                  broken: s.status === 'broken',
                }"
              >
                <b class="mono">{{ s.seat_code }}</b>
                <small v-if="s.seat_id === activeMatch.seat_db_id || s.seat_code === activeMatch.seat_code">您的座位</small>
                <small v-else-if="s.status === 'spare'">备用</small>
              </div>
            </template>
          </RoomMap>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.seat-lookup { display: flex; flex-direction: column; gap: 18px; }
.search-hero { padding: 26px; display: flex; flex-direction: column; align-items: center; text-align: center; gap: 10px; }
.search-hero h1 { margin: 0; font-size: 22px; font-weight: 800; }
.search-hero p { margin: 0 0 6px; font-size: 13.5px; color: var(--fg-3); }
.res-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(250px, 1fr)); gap: 12px; }
.s-card {
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 5px;
  text-align: left;
  cursor: pointer;
  border: 1.5px solid var(--border);
  transition: border-color 0.15s, box-shadow 0.15s;
}
.s-card.active {
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.12);
}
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
.t-name { font-size: 15px; font-weight: 700; margin-top: 2px; color: var(--fg-1); }
.t-org { font-size: 13px; color: var(--fg-2); }
.t-members { font-size: 12px; color: var(--fg-3); }
.t-room { font-size: 12px; font-weight: 600; color: var(--brand); margin-top: 2px; }

.floor-card { padding: 18px 20px; display: flex; flex-direction: column; gap: 12px; }
.floor-head { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; }
.floor-title { font-size: 16px; font-weight: 700; color: var(--fg-1); }
.floor-sub { font-size: 13px; color: var(--fg-3); margin-top: 2px; }
.text-brand { color: var(--brand); }
.floor-legend { display: flex; align-items: center; gap: 14px; font-size: 12.5px; color: var(--fg-2); }
.floor-legend span { display: inline-flex; align-items: center; gap: 6px; }
.lg-dot { width: 12px; height: 12px; border-radius: 4px; display: inline-block; }
.lg-dot.target { background: #2563eb; }
.lg-dot.normal { background: #ffffff; border: 1.5px solid #98a2b3; }
.lg-dot.spare { background: #fffbeb; border: 1.5px dashed #f59e0b; }
.floor-body {
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--bg-subtle);
}

.lookup-seat {
  width: 100%;
  height: 100%;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1.5px solid #cbd5e1;
  background: #ffffff;
  color: #334155;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  font-size: 13px;
}
.lookup-seat small { font-size: 11px; color: #64748b; }
.lookup-seat.spare { border-style: dashed; border-color: #f59e0b; background: #fffbeb; }
.lookup-seat.broken { opacity: 0.45; background: #f1f5f9; }
.lookup-seat.target {
  background: #2563eb;
  border: 2.5px solid #1d4ed8;
  color: #ffffff;
  box-shadow: 0 0 0 5px rgba(37, 99, 235, 0.25), 0 8px 20px rgba(37, 99, 235, 0.35);
  transform: scale(1.06);
  z-index: 5;
}
.lookup-seat.target small { color: #dbeafe; font-weight: 700; }
</style>
