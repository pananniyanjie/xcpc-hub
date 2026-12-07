<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronDown, RefreshCw, Star } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import BalloonDot from '@/components/BalloonDot.vue'

/** 原型 mobile.html ② 派送任务：按题色计数、按等待时间排序；点卡片进入送达定位页。 */
const LATE_MIN = 8

const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()

const tab = ref<'mine' | 'all' | 'done'>('all')
const roomFilter = ref('')
const problemFilter = ref('')
const roomSheet = ref(false)
const tasks = ref<any[]>([])
const loadState = ref<'loading' | 'ready' | 'error'>('loading')
const busyId = ref('')
let offWs: (() => void) | null = null

const isMine = (t: any) => t.status === 'CLAIMED' && t.rider_id === session.displayName
const takenByOther = (t: any) => t.status === 'CLAIMED' && t.rider_id && t.rider_id !== session.displayName

const roomOptions = computed(() => {
  const m = new Map<string, string>()
  for (const t of tasks.value) if (t.room_id) m.set(t.room_id, t.room_name || t.room_id)
  return [...m.entries()].map(([id, name]) => ({ id, name }))
})
const scopeLabel = computed(() => {
  if (roomFilter.value) return `${roomOptions.value.find((r) => r.id === roomFilter.value)?.name || roomFilter.value} 机房`
  const names = roomOptions.value.map((r) => r.name)
  if (!names.length) return '我的机房'
  return names.length > 2 ? `${names.slice(0, 2).join('、')} 等 ${names.length} 个机房` : `${names.join('、')} 机房`
})

const inRoom = computed(() => tasks.value.filter((t) => !roomFilter.value || t.room_id === roomFilter.value))
const pending = computed(() => inRoom.value.filter((t) => t.status !== 'DELIVERED'))
const mine = computed(() => pending.value.filter(isMine))
const delivered = computed(() => inRoom.value.filter((t) => t.status === 'DELIVERED'))

/** 题色计数（当前视图的待送任务） */
const colorBar = computed(() => {
  const base = tab.value === 'mine' ? mine.value : pending.value
  const m = new Map<string, { label: string; color: string; n: number }>()
  for (const t of base) {
    const label = t.problem_label || t.problem_id || '?'
    const cur = m.get(label) || { label, color: t.rgb || '', n: 0 }
    cur.n++
    m.set(label, cur)
  }
  return [...m.values()].sort((a, b) => a.label.localeCompare(b.label))
})

const list = computed(() => {
  let base = tab.value === 'done' ? delivered.value : tab.value === 'mine' ? mine.value : pending.value
  if (problemFilter.value && tab.value !== 'done') base = base.filter((t) => (t.problem_label || t.problem_id) === problemFilter.value)
  if (tab.value === 'done') {
    return [...base].sort((a, b) => (Date.parse(b.delivered_at) || 0) - (Date.parse(a.delivered_at) || 0))
  }
  // 我领取的置顶，其余按等待时间（最早的在前）
  return [...base].sort((a, b) => Number(isMine(b)) - Number(isMine(a)) || (Date.parse(a.created_at) || 0) - (Date.parse(b.created_at) || 0))
})

function waitMin(t: any) {
  const ms = contest.calibratedNowMs - (Date.parse(t.created_at) || contest.calibratedNowMs)
  return Math.max(0, Math.floor(ms / 60000))
}
function waitText(t: any) {
  const m = waitMin(t)
  return m < 1 ? '刚刚' : `${m} 分钟`
}
function deliveredText(t: any) {
  const d = Date.parse(t.delivered_at)
  if (!d) return '已送达'
  const m = Math.max(0, Math.floor((contest.calibratedNowMs - d) / 60000))
  return m < 1 ? '刚刚送达' : `${m} 分钟前送达`
}

async function loadTasks() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/balloons`)
    tasks.value = Array.isArray(res) ? res : []
    loadState.value = 'ready'
  } catch {
    loadState.value = 'error'
  }
}

async function claim(t: any) {
  if (busyId.value) return
  busyId.value = t.id
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/claim`, {})
    t.status = 'CLAIMED'
    t.rider_id = session.displayName
    toast.ok(`已领取 ${t.seat_code || ''}，请尽快送达`)
  } catch (err: any) {
    toast.error(err?.message || '领取失败，请重试')
    loadTasks()
  } finally {
    busyId.value = ''
  }
}

function pickProblem(label: string) {
  problemFilter.value = problemFilter.value === label ? '' : label
}

watch(() => contest.currentContestId, loadTasks, { immediate: true })
watch(tab, () => { problemFilter.value = '' })
onMounted(() => {
  offWs = realtime.on('balloon', loadTasks)
})
onBeforeUnmount(() => offWs?.())
</script>

<template>
  <div>
    <div class="m-header">
      <div class="row-between">
        <h1>气球派送</h1>
        <button type="button" class="scope" :disabled="roomOptions.length < 2" @click="roomSheet = true">
          {{ scopeLabel }} <ChevronDown v-if="roomOptions.length > 1" :size="14" />
        </button>
      </div>
      <div class="m-segment mt-3">
        <button type="button" :class="{ active: tab === 'mine' }" @click="tab = 'mine'">我领取的 · {{ mine.length }}</button>
        <button type="button" :class="{ active: tab === 'all' }" @click="tab = 'all'">全部待送 · {{ pending.length }}</button>
      </div>
    </div>

    <div class="m-pad">
      <div v-if="tab !== 'done' && colorBar.length" class="color-bar">
        <button
          v-for="c in colorBar"
          :key="c.label"
          type="button"
          class="cb"
          :class="{ on: problemFilter === c.label, dim: problemFilter && problemFilter !== c.label }"
          @click="pickProblem(c.label)"
        >
          <BalloonDot :label="c.label" :color="c.color" :size="26" />{{ c.n }}
        </button>
      </div>

      <div class="m-section-title">
        <span v-if="tab === 'done'">已送达记录</span>
        <span v-else>{{ problemFilter ? `${problemFilter} 题 · ` : '' }}按等待时间排序</span>
        <span class="flex items-center gap-3">
          <button v-if="tab === 'done'" type="button" class="link" @click="tab = 'all'">返回待送</button>
          <button v-else type="button" class="link" @click="tab = 'done'">已送达 {{ delivered.length }}</button>
          <button type="button" class="link" aria-label="刷新" @click="loadTasks"><RefreshCw :size="14" /></button>
        </span>
      </div>

      <div v-if="!list.length" class="m-card m-empty">
        <template v-if="loadState === 'loading'">正在加载任务…</template>
        <template v-else-if="loadState === 'error'">
          任务加载失败，请检查网络。
          <div class="mt-3"><button type="button" class="btn btn-sm" @click="loadTasks">重新加载</button></div>
        </template>
        <template v-else-if="tab === 'done'">暂无送达记录</template>
        <template v-else-if="tab === 'mine'">你还没有领取任务，去“全部待送”领取</template>
        <template v-else>{{ tasks.length ? '所有气球都已送达 🎉' : '暂无派送任务' }}</template>
      </div>

      <div
        v-for="t in list"
        :key="t.id"
        class="m-card task"
        :class="{ late: tab !== 'done' && waitMin(t) >= LATE_MIN, claimed: isMine(t) }"
        role="button"
        tabindex="0"
        @click="router.push(`/m/balloon/${t.id}`)"
        @keydown.enter="router.push(`/m/balloon/${t.id}`)"
      >
        <BalloonDot :label="t.problem_label || t.problem_id || '?'" :color="t.rgb" :size="40" />
        <div class="grow">
          <div class="seatno">
            {{ t.seat_code || '待排座' }}
            <span v-if="t.is_first_blood" class="fb"><Star :size="11" />一血</span>
          </div>
          <div class="meta truncate">{{ t.team_name || '—' }}<template v-if="t.organization"> · {{ t.organization }}</template></div>
          <div v-if="t.fail_reason && t.status !== 'DELIVERED'" class="meta text-danger">上次未送达：{{ t.fail_reason }}</div>
        </div>
        <div class="text-right shrink-0">
          <template v-if="tab === 'done'">
            <div class="meta">{{ deliveredText(t) }}</div>
          </template>
          <template v-else>
            <div class="wait">{{ waitText(t) }}</div>
            <div v-if="isMine(t)" class="meta">我已领取</div>
            <div v-else-if="takenByOther(t)" class="meta">{{ t.rider_id }} 派送中</div>
            <button
              v-else-if="session.hasPerm('balloon.deliver')"
              type="button"
              class="btn btn-sm mt-2"
              :disabled="busyId === t.id"
              @click.stop="claim(t)"
            >领取</button>
          </template>
        </div>
      </div>
    </div>

    <template v-if="roomSheet">
      <div class="m-sheet-mask" @click="roomSheet = false" />
      <div class="m-sheet">
        <div class="grabber" />
        <div class="mb-2 text-[15px] font-semibold">选择机房</div>
        <button type="button" class="room-opt" :class="{ on: !roomFilter }" @click="roomFilter = ''; roomSheet = false">全部机房</button>
        <button
          v-for="r in roomOptions"
          :key="r.id"
          type="button"
          class="room-opt"
          :class="{ on: roomFilter === r.id }"
          @click="roomFilter = r.id; roomSheet = false"
        >{{ r.name }} 机房</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.color-bar { display: flex; gap: 8px; overflow-x: auto; padding: 2px 2px 4px; scrollbar-width: none; }
.color-bar .cb {
  flex: none; display: flex; align-items: center; gap: 6px; background: #fff; border-radius: 18px; padding: 4px 10px 4px 4px;
  box-shadow: var(--shadow-xs); font-family: var(--font-num); font-weight: 600; border: 1.5px solid transparent; cursor: pointer; color: var(--text-1);
}
.color-bar .cb.on { border-color: var(--brand-500); }
.color-bar .cb.dim { opacity: .5; }
.task { display: flex; gap: 12px; align-items: center; cursor: pointer; }
.task .seatno { font-family: var(--font-num); font-size: 24px; font-weight: 700; letter-spacing: -.01em; color: var(--text-1); display: flex; align-items: center; gap: 6px; }
.task .meta { font-size: 12px; color: var(--text-3); }
.task .wait { font-family: var(--font-num); font-size: 13px; color: var(--text-1); }
.task.late .wait { color: var(--danger); font-weight: 600; }
.claimed { border-left: 3px solid var(--brand-500); }
.room-opt { display: block; width: 100%; text-align: left; border: 0; background: none; padding: 12px 4px; font-size: 15px; border-bottom: 1px solid var(--gray-100); color: var(--text-1); cursor: pointer; }
.room-opt.on { color: var(--brand-500); font-weight: 600; }
</style>
