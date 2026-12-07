<script setup lang="ts">
/**
 * 气球派送（原型 prototype/console-balloons.html）
 * 指标卡（待打印 / 待派送 / 平均送达 / 超时）；按题目汇总待派送气球；各机房打印站暂停与恢复补打；
 * 任务表分页签 + 搜索 + 机房/题目/派送人筛选，按等待时长排序；改派、重打、标记送达（可撤销）；
 * 派送设置（签收方式、超时阈值）放入抽屉；小票模板为位图拖拽编辑器（服务器渲染，打印站原样输出）。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { useRoute, useRouter } from 'vue-router'
import {
  NButton, NCheckbox, NCheckboxGroup, NDrawer, NDrawerContent, NInput, NInputNumber, NModal, NPopover, NSwitch,
} from 'naive-ui'
import { Settings, FileText, Download, Search, X, ChevronDown, Pause, Play } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useOverviewStore } from '@/app/stores/overview'
import { useToast } from '@/app/ui/toast'
import { downloadCsvAsXlsx } from '@/app/ui/download'
import PageHeader from '@/components/ui/PageHeader.vue'
import StatCard from '@/components/ui/StatCard.vue'
import BalloonDot from '@/components/BalloonDot.vue'
import PrintTemplateEditor from '@/components/PrintTemplateEditor.vue'

interface Task {
  id: string
  problem_label: string
  rgb: string
  color_name: string
  room_id: string
  room_name: string
  seat_code: string
  team_id: string
  team_name: string
  org_name: string
  is_first_blood: boolean
  status: 'PENDING' | 'PRINTED' | 'CLAIMED' | 'DELIVERED'
  rider_id: string
  reprint_count: number
  created_at: string
  printed_at: string
  delivered_at: string
}
interface Station {
  room_id: string
  room_name: string
  paused: boolean
  backlog: number
  printers: { client_id: string; online: boolean; paper_out: boolean; paused: boolean; queue: number }[]
}
interface Rider { username: string; display_name: string; scope: string; busy: number }

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const { terms } = useTerms()
const session = useSessionStore()
const realtime = useRealtimeStore()
const overview = useOverviewStore()

const cid = computed(() => contest.currentContestId)
const canManage = computed(() => session.hasPerm('balloon.manage'))
const canDeliver = computed(() => session.hasPerm('balloon.deliver'))

/* ---------------- 数据 ---------------- */
const tasks = ref<Task[]>([])
const stations = ref<Station[]>([])
const board = ref({ timeout: 10, signoff: 'MANUAL_SIGN', contestPaused: false, avg: -1, prevAvg: -1 })
const loaded = ref(false)
const now = ref(contest.calibratedNowMs)

async function load() {
  if (!cid.value) return
  try {
    const res = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid.value)}/balloons/board`)
    tasks.value = res.tasks || []
    stations.value = res.stations || []
    board.value = {
      timeout: res.timeout_min || 10,
      signoff: res.signoff_mode || 'MANUAL_SIGN',
      contestPaused: !!res.contest_paused,
      avg: res.avg_delivery_sec ?? -1,
      prevAvg: res.prev_avg_sec ?? -1,
    }
  } catch (err: any) {
    if (!loaded.value) toast.error(err?.message || '无法加载气球任务')
  } finally {
    loaded.value = true
    now.value = contest.calibratedNowMs
  }
}
let reloadTimer: ReturnType<typeof setTimeout> | null = null
function scheduleLoad() {
  if (reloadTimer) return
  reloadTimer = setTimeout(() => { reloadTimer = null; load() }, 400)
}

/* ---------------- 派生 ---------------- */
const waitMin = (t: Task) => Math.max(0, Math.floor((now.value - Date.parse(t.created_at)) / 60000))
const isOverdue = (t: Task) => t.status !== 'DELIVERED' && waitMin(t) >= board.value.timeout
const pending = computed(() => tasks.value.filter((t) => t.status === 'PENDING'))
const toDeliver = computed(() => tasks.value.filter((t) => t.status === 'PRINTED' || t.status === 'CLAIMED'))
const delivered = computed(() => tasks.value.filter((t) => t.status === 'DELIVERED'))
const overdueCount = computed(() => tasks.value.filter(isOverdue).length)
const pausedBacklog = computed(() => stations.value.filter((s) => s.paused && s.backlog > 0))

const colorSummary = computed(() => {
  const m = new Map<string, { label: string; rgb: string; color: string; n: number }>()
  for (const t of toDeliver.value) {
    const e = m.get(t.problem_label) || { label: t.problem_label, rgb: t.rgb, color: t.color_name, n: 0 }
    e.n++
    m.set(t.problem_label, e)
  }
  return [...m.values()].sort((a, b) => a.label.localeCompare(b.label))
})

function fmtDur(sec: number) {
  if (sec < 0) return { m: '—', s: '' }
  return { m: String(Math.floor(sec / 60)), s: String(sec % 60) }
}
const avgCmp = computed(() => {
  const { avg, prevAvg } = board.value
  if (avg < 0 || prevAvg < 0 || avg === prevAvg) return null
  const d = Math.abs(avg - prevAvg)
  return { faster: avg < prevAvg, text: d >= 60 ? `${Math.floor(d / 60)} 分 ${d % 60} 秒` : `${d} 秒` }
})

/* ---------------- 筛选 ---------------- */
type TabKey = 'deliver' | 'print' | 'done'
const qs = (k: string) => (typeof route.query[k] === 'string' ? (route.query[k] as string) : '')
const tab = ref<TabKey>((['deliver', 'print', 'done'] as const).find((k) => k === qs('tab')) || 'deliver')
const onlyOverdue = ref(qs('filter') === 'overdue')
const keyword = ref('')
const fRooms = ref<string[]>([])
const fProblems = ref<string[]>([])
const fRiders = ref<string[]>([])
watch([tab, onlyOverdue], () => {
  const q: Record<string, string> = {}
  if (tab.value !== 'deliver') q.tab = tab.value
  if (onlyOverdue.value) q.filter = 'overdue'
  router.replace({ query: q })
})

const roomOptions = computed(() => {
  const m = new Map<string, string>()
  for (const t of tasks.value) if (t.room_id) m.set(t.room_id, t.room_name || t.room_id)
  return [...m.entries()].map(([value, label]) => ({ value, label }))
})
const problemOptions = computed(() => [...new Set(tasks.value.map((t) => t.problem_label))].sort().map((p) => ({ value: p, label: `题目 ${p}` })))
const riderOptions = computed(() => [...new Set(tasks.value.map((t) => t.rider_id).filter(Boolean))].sort().map((r) => ({ value: r, label: r })))
const chipFilters = computed(() => [
  { name: '机房', model: fRooms, opts: roomOptions.value },
  { name: '题目', model: fProblems, opts: problemOptions.value },
  { name: '派送人', model: fRiders, opts: riderOptions.value },
])
const chipLabel = (name: string, vals: string[], opts: { value: string; label: string }[]) =>
  vals.length ? `${name}：${vals.map((v) => opts.find((o) => o.value === v)?.label || v).join('、')}` : name

const filtered = computed(() => {
  const base = tab.value === 'deliver' ? toDeliver.value : tab.value === 'print' ? pending.value : delivered.value
  const kw = keyword.value.trim().toLowerCase()
  const list = base.filter((t) => {
    if (onlyOverdue.value && !isOverdue(t)) return false
    if (fRooms.value.length && !fRooms.value.includes(t.room_id)) return false
    if (fProblems.value.length && !fProblems.value.includes(t.problem_label)) return false
    if (fRiders.value.length && !fRiders.value.includes(t.rider_id)) return false
    if (kw && ![t.seat_code, t.team_name, t.org_name].join(' ').toLowerCase().includes(kw)) return false
    return true
  })
  return tab.value === 'done'
    ? list.sort((a, b) => b.delivered_at.localeCompare(a.delivered_at))
    : list.sort((a, b) => a.created_at.localeCompare(b.created_at))
})
const { page: pgPage, size: pgSize, paged: pgRows } = usePager(filtered, 'balloons')
function showOverdue() {
  tab.value = pending.value.some(isOverdue) && !toDeliver.value.some(isOverdue) ? 'print' : 'deliver'
  onlyOverdue.value = true
}

/* ---------------- 任务操作 ---------------- */
async function markDelivered(t: Task) {
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/delivered`, {})
    const prev = t.status
    t.status = 'DELIVERED'
    t.delivered_at = new Date().toISOString()
    toast.ok(`${t.seat_code || t.team_name} 题目 ${t.problem_label} 已标记送达`, async () => {
      try {
        await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/undeliver`, {})
        t.status = prev
        toast.info('已撤销送达')
      } catch (err: any) {
        toast.error(err?.message || '撤销失败')
      }
      load()
      overview.scheduleReload(500)
    })
    overview.scheduleReload(500)
  } catch (err: any) {
    toast.error(err?.message || '操作失败')
  }
}
async function reprint(t: Task) {
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/reprint`, {})
    const st = stations.value.find((s) => s.room_id === t.room_id)
    toast.ok(`已发送重打${st ? `，${st.room_name} 打印站` : ''}`)
    load()
  } catch (err: any) {
    toast.error(err?.message || '重打失败')
  }
}
async function claim(t: Task) {
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/claim`, {})
    toast.ok('已领取该任务')
    load()
  } catch (err: any) {
    toast.error(err?.message || '领取失败')
  }
}

const assignTask = ref<Task | null>(null)
const riders = ref<Rider[]>([])
const assignTo = ref('')
async function openAssign(t: Task) {
  assignTask.value = t
  assignTo.value = ''
  riders.value = []
  try {
    const res = await api.get<{ riders: Rider[] }>(
      `/api/v1/contests/${encodeURIComponent(cid.value)}/balloons/riders?room_id=${encodeURIComponent(t.room_id)}`,
    )
    riders.value = (res.riders || []).filter((r) => r.display_name !== t.rider_id)
  } catch (err: any) {
    toast.error(err?.message || '无法加载派送人员')
  }
}
async function submitAssign(back = false) {
  const t = assignTask.value
  if (!t || (!back && !assignTo.value)) return
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(t.id)}/assign`, { rider: back ? '' : assignTo.value })
    toast.ok(back ? '已退回待领取' : `已改派给 ${assignTo.value}`)
    assignTask.value = null
    load()
  } catch (err: any) {
    toast.error(err?.message || '改派失败')
  }
}

/* ---------------- 打印站 ---------------- */
const pauseTarget = ref<Station | null>(null)
async function setPaused(st: Station, paused: boolean) {
  try {
    const res = await api.post<{ resumed_flushed: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/balloons/pause`, {
      room_id: st.room_id,
      paused,
    })
    toast.ok(paused ? `${st.room_name} 打印站已暂停，新小票将排队等待` : `已恢复，按通过顺序补打 ${res.resumed_flushed} 张`)
    pauseTarget.value = null
    load()
  } catch (err: any) {
    toast.error(err?.message || '操作失败')
  }
}
async function resumeAll() {
  try {
    const res = await api.post<{ resumed_flushed: number }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/balloons/pause`, { paused: false })
    toast.ok(`全场打印已恢复，补打 ${res.resumed_flushed} 张`)
    await contest.refreshContests()
    load()
  } catch (err: any) {
    toast.error(err?.message || '操作失败')
  }
}
function stationState(st: Station): { cls: string; text: string } {
  if (st.paused) return { cls: 'warn', text: '已暂停' }
  if (!st.printers.length) return { cls: '', text: '未连接打印机' }
  if (st.printers.some((p) => p.paper_out)) return { cls: 'danger', text: '缺纸' }
  if (!st.printers.some((p) => p.online)) return { cls: '', text: '离线' }
  return st.backlog || st.printers.some((p) => p.queue > 0) ? { cls: 'ok', text: '打印中' } : { cls: 'ok', text: '空闲' }
}
const stationsOnline = computed(() => stations.value.filter((s) => s.printers.some((p) => p.online)).length)

/* ---------------- 导出 ---------------- */
async function exportCsv() {
  try {
    await downloadCsvAsXlsx(`/api/v1/contests/${encodeURIComponent(cid.value)}/balloons.csv`, `气球派送记录-${contest.currentContest?.name || ''}.xlsx`, { sheet: '气球派送记录', contestId: cid.value })
  } catch (err: any) {
    toast.error(err?.message || '导出失败')
  }
}

/* ---------------- 派送设置 ---------------- */
const showSettings = ref(false)
const sSignoff = ref('MANUAL_SIGN')
const sTimeout = ref<number | null>(10)
function openSettings() {
  sSignoff.value = board.value.signoff
  sTimeout.value = board.value.timeout
  showSettings.value = true
}
async function saveSettings() {
  try {
    await api.put(`/api/v1/contests/${encodeURIComponent(cid.value)}/balloons/settings`, {
      signoff_mode: sSignoff.value,
      timeout_min: sTimeout.value || 0,
    })
    toast.ok('派送设置已保存')
    showSettings.value = false
    load()
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '保存失败')
  }
}

/* ---------------- 小票模板（位图，拖拽编辑；服务器渲染后打印站原样输出） ---------------- */
const showTpl = ref(false)
function openTpl() {
  showTpl.value = true
}

const clock = (iso: string) => (iso ? new Date(iso).toLocaleTimeString('zh-CN', { hour12: false }) : '')

/* ---------------- 生命周期 ---------------- */
let tick: ReturnType<typeof setInterval> | null = null
let poll: ReturnType<typeof setInterval> | null = null
let offWs: (() => void) | null = null
watch(cid, () => { loaded.value = false; load() })
onMounted(() => {
  load()
  tick = setInterval(() => { now.value = contest.calibratedNowMs }, 15000)
  poll = setInterval(() => { if (!document.hidden) load() }, 15000)
  offWs = realtime.on('balloon', scheduleLoad)
})
onBeforeUnmount(() => {
  if (tick) clearInterval(tick)
  if (poll) clearInterval(poll)
  if (reloadTimer) clearTimeout(reloadTimer)
  offWs?.()
})
</script>

<template>
  <div class="page">
    <PageHeader title="气球派送" crumb="赛中运行">
      <template #actions>
        <NButton v-if="canManage" @click="openSettings">
          <template #icon><Settings :size="16" /></template>派送设置
        </NButton>
        <NButton v-if="canManage" @click="openTpl">
          <template #icon><FileText :size="16" /></template>小票模板
        </NButton>
        <NButton :disabled="!tasks.length" @click="exportCsv">
          <template #icon><Download :size="16" /></template>导出
        </NButton>
      </template>
    </PageHeader>

    <div v-if="board.contestPaused" class="alert alert-warn mb-4 items-center">
      <Pause :size="16" class="flex-none" />
      <div class="flex-1">全场气球打印已暂停，新小票正在排队（{{ pending.length }} 张）。</div>
      <NButton v-if="canManage" size="small" type="primary" @click="resumeAll">恢复并补打</NButton>
    </div>

    <div class="mb-4 grid grid-cols-2 gap-4 xl:grid-cols-4">
      <StatCard label="待打印" :value="pending.length" @click="tab = 'print'; onlyOverdue = false">
        <template #foot>
          <template v-if="pausedBacklog.length">{{ pausedBacklog.map((s) => s.room_name).join('、') }} 打印站暂停中，积压 {{ pausedBacklog.reduce((n, s) => n + s.backlog, 0) }} 张</template>
          <template v-else>打印站正常出票</template>
        </template>
      </StatCard>
      <StatCard label="待派送" :value="toDeliver.length" @click="tab = 'deliver'; onlyOverdue = false">
        <template #foot>已领取 {{ toDeliver.filter((t) => t.status === 'CLAIMED').length }} · 未领取 {{ toDeliver.filter((t) => t.status === 'PRINTED').length }}</template>
      </StatCard>
      <StatCard label="平均送达时长" :value="fmtDur(board.avg).m" :unit="board.avg >= 0 ? `分 ${fmtDur(board.avg).s} 秒` : ''" @click="tab = 'done'; onlyOverdue = false">
        <template #foot>
          近 30 分钟<template v-if="avgCmp"> · 较上一时段 <span :class="avgCmp.faster ? 'text-ok-text' : 'text-danger-text'">{{ avgCmp.faster ? '快' : '慢' }} {{ avgCmp.text }}</span></template>
          <template v-else-if="board.avg < 0"> · 暂无送达记录</template>
        </template>
      </StatCard>
      <StatCard :label="`超过 ${board.timeout} 分钟未送达`" :value="overdueCount" :tone="overdueCount ? 'danger' : 'default'" @click="showOverdue">
        <template #foot>{{ overdueCount ? '点击只看超时' : '没有超时任务' }}</template>
      </StatCard>
    </div>

    <div class="mb-4 grid gap-4 xl:grid-cols-[minmax(0,1fr)_420px]">
      <div class="card">
        <div class="card-header"><h3>待派送气球</h3><span class="text-[13px] text-ink-3">按题目汇总，便于分球</span></div>
        <div class="card-body">
          <div v-if="colorSummary.length" class="flex flex-wrap gap-2.5">
            <button
              v-for="c in colorSummary"
              :key="c.label"
              type="button"
              class="color-cell"
              :class="{ active: fProblems.length === 1 && fProblems[0] === c.label }"
              :title="`只看题目 ${c.label}`"
              @click="fProblems = fProblems.length === 1 && fProblems[0] === c.label ? [] : [c.label]; tab = 'deliver'"
            >
              <BalloonDot :label="c.label" :color="c.rgb" :size="28" />
              <span class="num text-base font-semibold">{{ c.n }}</span>
              <small class="text-xs text-ink-3">{{ c.color }}</small>
            </button>
          </div>
          <div v-else class="py-4 text-center text-[13px] text-ink-3">当前没有待派送的气球</div>
        </div>
      </div>
      <div class="card">
        <div class="card-header"><h3>打印站</h3><span class="text-[13px] text-ink-3">{{ stationsOnline }} / {{ stations.length }} 在线</span></div>
        <div v-if="stations.length" class="grid grid-cols-2 gap-2.5 p-3">
          <div v-for="st in stations" :key="st.room_id" class="station card" :class="{ paused: st.paused }">
            <div class="flex items-center justify-between gap-2">
              <b class="truncate">{{ st.room_name }}</b>
              <span class="status" :class="stationState(st).cls">{{ stationState(st).text }}</span>
            </div>
            <div class="text-xs text-ink-3">
              {{ st.printers.length ? `打印机 ${st.printers.filter((p) => p.online).length}/${st.printers.length} 在线` : '尚无打印机' }}
              <template v-if="st.backlog"> · 积压 {{ st.backlog }} 张</template>
            </div>
            <template v-if="canManage">
              <NButton v-if="st.paused" size="small" type="primary" :disabled="board.contestPaused" @click="setPaused(st, false)">
                <template #icon><Play :size="14" /></template>{{ st.backlog ? `恢复并补打 ${st.backlog} 张` : '恢复打印' }}
              </NButton>
              <NButton v-else size="small" @click="pauseTarget = st">
                <template #icon><Pause :size="14" /></template>暂停
              </NButton>
            </template>
          </div>
        </div>
        <div v-else class="py-6 text-center text-[13px] text-ink-3">还没有打印站连接</div>
      </div>
    </div>

    <div class="card">
      <div class="tabs" role="tablist">
        <button v-for="t in ([['deliver', '待派送', toDeliver.length], ['print', '待打印', pending.length], ['done', '已送达', delivered.length]] as const)"
          :key="t[0]" type="button" role="tab" class="tab" :class="{ active: tab === t[0] }" :aria-selected="tab === t[0]" @click="tab = t[0]">
          {{ t[1] }} <span class="count">{{ t[2] }}</span>
        </button>
      </div>
      <div class="flex flex-wrap items-center gap-2 px-4 py-3">
        <NInput class="w-[240px]!" v-model:value="keyword" clearable :placeholder="`搜索机位、${terms.entryName}`">
          <template #prefix><Search :size="15" class="text-ink-4" /></template>
        </NInput>
        <NPopover v-for="f in chipFilters" :key="f.name" trigger="click" placement="bottom-start">
          <template #trigger>
            <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
              {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
            </button>
          </template>
          <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
            <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1">
              <NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" />
              <span v-if="!f.opts.length" class="text-xs text-ink-3">暂无可选项</span>
            </div>
          </NCheckboxGroup>
        </NPopover>
        <button v-if="onlyOverdue" type="button" class="filter-chip applied" @click="onlyOverdue = false">只看超时 <X :size="13" /></button>
        <div class="flex-1" />
        <span class="text-[13px] text-ink-3">{{ tab === 'done' ? '按送达时间倒序' : '按等待时长排序' }}</span>
      </div>
      <div class="overflow-x-auto">
        <table class="table">
          <thead>
            <tr>
              <th>题目</th><th>机位</th><th>{{ terms.entry }}</th><th>状态</th><th>派送人</th><th>{{ tab === 'done' ? '用时' : '等待' }}</th><th />
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in pgRows" :key="t.id">
              <td>
                <div class="flex items-center gap-2">
                  <BalloonDot :label="t.problem_label" :color="t.rgb" />
                  <span v-if="t.is_first_blood" class="fb">一血</span>
                </div>
              </td>
              <td class="num font-medium">{{ t.seat_code || '—' }}</td>
              <td>
                <div class="font-medium">{{ t.team_name || t.team_id }}</div>
                <div class="text-xs text-ink-3">{{ [t.org_name, t.room_name].filter(Boolean).join(' · ') }}</div>
              </td>
              <td>
                <span v-if="t.status === 'CLAIMED'" class="status info">派送中</span>
                <span v-else-if="t.status === 'PRINTED'" class="status warn">待领取</span>
                <span v-else-if="t.status === 'PENDING'" class="status">待打印</span>
                <span v-else class="status ok">已送达 {{ clock(t.delivered_at) }}</span>
                <span v-if="t.reprint_count" class="ml-1 text-xs text-ink-3">重打 {{ t.reprint_count }} 次</span>
              </td>
              <td class="text-[13px]">{{ t.rider_id || '—' }}</td>
              <td class="num" :class="{ overdue: isOverdue(t) }">
                <template v-if="t.status === 'DELIVERED'">{{ t.delivered_at ? Math.max(0, Math.round((Date.parse(t.delivered_at) - Date.parse(t.created_at)) / 60000)) : '—' }} 分钟</template>
                <template v-else>{{ waitMin(t) }} 分钟</template>
              </td>
              <td class="whitespace-nowrap text-right">
                <template v-if="t.status !== 'DELIVERED'">
                  <button v-if="canManage" type="button" class="btn btn-text btn-sm" @click="openAssign(t)">改派</button>
                  <button v-else-if="canDeliver && t.status === 'PRINTED'" type="button" class="btn btn-text btn-sm" @click="claim(t)">领取</button>
                  <button v-if="canDeliver || canManage" type="button" class="btn btn-text btn-sm" @click="reprint(t)">重打</button>
                  <button v-if="canDeliver" type="button" class="btn btn-sm" @click="markDelivered(t)">标记送达</button>
                </template>
                <button v-else-if="canDeliver || canManage" type="button" class="btn btn-text btn-sm" @click="reprint(t)">重打</button>
              </td>
            </tr>
            <tr v-if="!filtered.length">
              <td colspan="7" class="py-12 text-center text-[13px] text-ink-3">
                <template v-if="!loaded">正在加载…</template>
                <template v-else-if="!tasks.length">还没有气球任务。题目首次通过后，派送任务会出现在这里。</template>
                <template v-else>没有符合条件的任务</template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="filtered.length > 20" class="flex items-center justify-between border-t border-line px-4 py-3">
        <span class="text-[13px] text-ink-3">共 {{ filtered.length }} 条</span>
        <ListPager v-model:page="pgPage" v-model:size="pgSize" :total="filtered.length" />
      </div>
    </div>

    <!-- 暂停确认 -->
    <NModal :show="!!pauseTarget" preset="card" :title="`暂停 ${pauseTarget?.room_name || ''} 打印站？`" :style="{ width: '420px' }" :bordered="false"
      :segmented="{ footer: true }" @update:show="(v: boolean) => !v && (pauseTarget = null)">
      <p class="m-0 text-ink-2">暂停期间新的气球小票会排队等待，不会丢失。恢复后按题目通过的先后顺序补打。</p>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="pauseTarget = null">取消</NButton>
          <NButton type="primary" @click="pauseTarget && setPaused(pauseTarget, true)">暂停打印</NButton>
        </div>
      </template>
    </NModal>

    <!-- 改派 -->
    <NModal :show="!!assignTask" preset="card" title="改派任务" :style="{ width: '440px' }" :bordered="false" :segmented="{ footer: true }"
      @update:show="(v: boolean) => !v && (assignTask = null)">
      <p v-if="assignTask" class="mt-0 mb-3 text-[13px] text-ink-3">
        {{ assignTask.seat_code }} · 题目 {{ assignTask.problem_label }} · {{ assignTask.team_name }}
        <template v-if="assignTask.rider_id"> · 当前 {{ assignTask.rider_id }}</template>
      </p>
      <div class="flex max-h-[300px]! flex-col gap-2 overflow-y-auto">
        <button v-for="r in riders" :key="r.username" type="button" class="option-card" :class="{ active: assignTo === r.display_name }" @click="assignTo = r.display_name">
          <div class="min-w-0 flex-1">
            <div class="font-medium">{{ r.display_name }}</div>
            <div class="text-xs text-ink-3">{{ r.scope }}</div>
          </div>
          <span class="text-xs" :class="r.busy ? 'text-ink-3' : 'text-ok-text'">{{ r.busy ? `手上 ${r.busy} 个任务` : '空闲' }}</span>
        </button>
        <div v-if="!riders.length" class="py-6 text-center text-[13px] text-ink-3">没有可改派的派送人员（需要“领取与核销气球”权限并管辖该机房）</div>
      </div>
      <p class="mb-0 text-xs text-ink-3">对方的移动端任务列表会立即更新</p>
      <template #footer>
        <div class="flex items-center gap-2">
          <NButton v-if="assignTask?.status === 'CLAIMED'" quaternary @click="submitAssign(true)">退回待领取</NButton>
          <div class="flex-1" />
          <NButton @click="assignTask = null">取消</NButton>
          <NButton type="primary" :disabled="!assignTo" @click="submitAssign()">改派</NButton>
        </div>
      </template>
    </NModal>

    <!-- 派送设置 -->
    <NDrawer v-model:show="showSettings" width="min(520px, 100vw)" placement="right">
      <NDrawerContent title="派送设置" closable footer-style="justify-content: flex-end; gap: 8px">
        <div class="flex flex-col gap-5">
          <div class="flex flex-col gap-2">
            <label class="text-[13px] font-medium">签收方式</label>
            <button type="button" class="option-card" :class="{ active: sSignoff === 'MANUAL_SIGN' }" @click="sSignoff = 'MANUAL_SIGN'">
              <div><div class="font-medium">扫码签收</div><div class="text-xs text-ink-3">志愿者送到后扫描小票二维码完成。可统计送达时长，推荐使用。</div></div>
            </button>
            <button type="button" class="option-card" :class="{ active: sSignoff === 'AUTO_SIGN_ON_PRINT' }" @click="sSignoff = 'AUTO_SIGN_ON_PRINT'">
              <div><div class="font-medium">打印即完成</div><div class="text-xs text-ink-3">小票打印后自动视为送达。适合人手不足的校赛。</div></div>
            </button>
          </div>
          <div class="flex flex-col gap-2">
            <label class="text-[13px] font-medium">超时提醒</label>
            <div class="flex items-center gap-3">
              <NInputNumber class="w-[140px]!" v-model:value="sTimeout" :min="1" :max="120">
                <template #suffix>分钟</template>
              </NInputNumber>
              <span class="text-[13px] text-ink-3">超过后在列表中标红，并计入总览待办</span>
            </div>
          </div>
          <div class="text-xs text-ink-3">一血标记、二维码等打印内容在“小票模板”中设置。</div>
        </div>
        <template #footer>
          <NButton @click="showSettings = false">取消</NButton>
          <NButton type="primary" @click="saveSettings">保存</NButton>
        </template>
      </NDrawerContent>
    </NDrawer>

    <!-- 小票模板 -->
    <PrintTemplateEditor v-model:show="showTpl" :cid="cid" kind="receipt" :can-edit="canManage" @saved="toast.ok('打印站下一张小票起使用新模板')" />
  </div>
</template>

<style scoped>
.tabs { display: flex; gap: 4px; padding: 0 16px; border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab {
  border: 0; background: transparent; padding: 12px 10px; font-size: 14px; color: var(--text-2); cursor: pointer;
  border-bottom: 2px solid transparent; margin-bottom: -1px; white-space: nowrap;
}
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-family: var(--font-num); font-size: 12px; color: var(--text-3); margin-left: 4px; }
.station { padding: 12px 14px; display: flex; flex-direction: column; gap: 8px; }
.station.paused { background: var(--warn-bg); border-color: var(--warn-border); }
.color-cell {
  display: flex; align-items: center; gap: 8px; padding: 5px 12px 5px 5px; border: 1px solid var(--border); border-radius: 22px;
  background: #fff; cursor: pointer; color: var(--text-1);
}
.color-cell:hover { border-color: var(--brand-200); }
.color-cell.active { border-color: var(--brand-500); background: var(--brand-50); }
.fb { display: inline-flex; align-items: center; height: 20px; padding: 0 6px; border-radius: 4px; background: var(--gray-900); color: #fde68a; font-size: 11px; font-weight: 600; }
.overdue { color: var(--danger); font-weight: 500; }
.field { display: flex; flex-direction: column; gap: 6px; }
.field > label { font-size: 13px; font-weight: 500; }
.tpl-layout { display: grid; grid-template-columns: minmax(0, 1fr) 340px; height: 100%; }
.ticket { background: #fff; box-shadow: 0 2px 8px rgba(0, 0, 0, 0.12); padding: 14px 12px 18px; font-family: var(--font-mono); color: #111; position: relative; transition: width 0.2s; }
.ticket::after {
  content: ""; position: absolute; left: 0; right: 0; bottom: -6px; height: 6px;
  background: linear-gradient(-45deg, transparent 4px, #fff 0) 0 0 / 8px 6px, linear-gradient(45deg, transparent 4px, #fff 0) 0 0 / 8px 6px;
}
.ticket .center { text-align: center; }
.ticket .h { font-family: var(--font-sans); font-weight: 700; font-size: 15px; }
.ticket .sub { font-size: 11px; color: #444; }
.ticket .dash { border-top: 1px dashed #999; margin: 8px 0; }
.ticket .seat { font-family: var(--font-num); font-weight: 700; text-align: center; line-height: 1.1; }
.ticket .prob { display: flex; justify-content: center; align-items: center; gap: 8px; font-family: var(--font-sans); font-weight: 600; }
.ticket .inv { background: #111; color: #fff; text-align: center; font-weight: 700; padding: 2px 0; font-family: var(--font-sans); font-size: 12px; margin: 6px 0; }
.ticket .qr { width: 72px; height: 72px; margin: 6px auto; background: repeating-conic-gradient(#111 0 25%, #fff 0 50%) 0 0 / 9px 9px; }
.ticket .bar { height: 32px; margin: 6px 8px 0; background: repeating-linear-gradient(90deg, #111 0 2px, #fff 2px 3px, #111 3px 4px, #fff 4px 7px); }
.ticket .row-t { display: flex; justify-content: space-between; font-size: 11px; gap: 8px; }
</style>
