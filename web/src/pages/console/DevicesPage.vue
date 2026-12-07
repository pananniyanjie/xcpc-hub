<script setup lang="ts">
/**
 * 设备管理（原型 prototype/console-devices.html）
 * 指标卡可点击筛选；按类型分页签；搜索 + 机房/状态/版本/网络策略筛选（与 URL 同步，支持 ?status=offline）；
 * 每 5 秒自动刷新；勾选后底部批量操作条（下发指令 / 查看画面 / 导出）；点击行打开设备详情。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NCheckbox, NCheckboxGroup, NDrawer, NDrawerContent, NInput, NPopconfirm, NPopover } from 'naive-ui'
import {
  Download, History, Search, X, ChevronDown, Video, Send, ArrowLeftRight, Monitor, Printer, Tv, Smartphone, LayoutDashboard,
} from 'lucide-vue-next'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { COMMAND_ACTION_LABELS, COMMAND_RECEIPT_LABELS, DEVICE_TYPE_LABELS, STAGE_LABELS } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import { downloadCsvAsXlsx } from '@/app/ui/download'
import PageHeader from '@/components/ui/PageHeader.vue'
import StatCard from '@/components/ui/StatCard.vue'
import CommandWizard, { type CommandTargetDevice } from '@/components/CommandWizard.vue'
import CommandReceipt from '@/components/CommandReceipt.vue'

interface Device {
  client_id: string
  client_type: string
  name: string
  ip_addr: string
  room_id: string
  room_name: string
  seat_id: string
  seat_code: string
  team_id: string
  team_name: string
  org_name: string
  version: string
  outdated: boolean
  online: boolean
  policy_state: 'applied' | 'stale' | 'off' | 'unknown' | 'na'
  policy_version: number
  expected_policy_version: number
  blocked_count: number
  telemetry: Record<string, any>
  last_seen_at: string
}
interface RecentCmd { command_id: string; action: string; issued_by: string; status: string; message: string; created_at: string }
interface CmdHistory { id: string; action: string; issued_by: string; total_count: number; ok_count: number; fail_count: number; wait_count: number; created_at: string }

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const dock = useVideoDockStore()
const { terms } = useTerms()

const canCommand = computed(() => session.hasPerm('device.command.basic') || session.hasPerm('device.command.danger') || session.hasPerm('screen.control'))
const cid = computed(() => contest.currentContestId)

/* ---------------- 数据 ---------------- */
const devices = ref<Device[]>([])
const latest = ref<Record<string, string>>({})
const policyVersion = ref(0)
const loaded = ref(false)
const failed = ref(false)
const now = ref(Date.now())

async function load() {
  if (!cid.value) return
  try {
    const res = await api.get<{ devices: Device[]; latest_version: Record<string, string>; policy_version: number; server_time: string }>(
      `/api/v1/contests/${encodeURIComponent(cid.value)}/devices/board`,
    )
    devices.value = res.devices || []
    latest.value = res.latest_version || {}
    policyVersion.value = res.policy_version || 0
    failed.value = false
    const ids = new Set(devices.value.map((d) => d.client_id))
    selected.value = selected.value.filter((id) => ids.has(id))
  } catch (err: any) {
    if (!loaded.value) toast.error(err?.message || '无法加载设备列表')
    failed.value = true
  } finally {
    loaded.value = true
    now.value = Date.now()
  }
}

/* ---------------- 分类与筛选 ---------------- */
type TabKey = 'all' | 'exam' | 'printer' | 'screen' | 'command' | 'mobile'
const TABS: { key: TabKey; label: string; types: string[] }[] = [
  { key: 'all', label: '全部', types: [] },
  { key: 'exam', label: '考试机', types: ['exam'] },
  { key: 'printer', label: '打印站', types: ['balloon_printer', 'code_printer'] },
  { key: 'screen', label: '赛场大屏', types: ['screen', 'presentation'] },
  { key: 'command', label: '指挥屏', types: ['command'] },
  { key: 'mobile', label: '移动设备', types: ['rider'] },
]
const TYPE_ICON: Record<string, Component> = {
  exam: Monitor, balloon_printer: Printer, code_printer: Printer, screen: Tv, presentation: Tv, command: LayoutDashboard, rider: Smartphone,
}
const POLICY_LABEL: Record<string, string> = { applied: '已生效', stale: '版本落后', off: '未生效', unknown: '未知', na: '—' }

const qs = (k: string) => (typeof route.query[k] === 'string' ? (route.query[k] as string) : '')
const list = (k: string) => qs(k).split(',').filter(Boolean)
const tab = ref<TabKey>((TABS.find((t) => t.key === qs('type'))?.key) || 'all')
const keyword = ref(qs('q'))
const fRooms = ref<string[]>(list('room'))
const fStatus = ref<string[]>(list('status'))
const fVersion = ref<string[]>(list('version'))
const fPolicy = ref<string[]>(list('policy'))

watch([tab, keyword, fRooms, fStatus, fVersion, fPolicy], () => {
  const q: Record<string, string> = {}
  if (tab.value !== 'all') q.type = tab.value
  if (keyword.value.trim()) q.q = keyword.value.trim()
  if (fRooms.value.length) q.room = fRooms.value.join(',')
  if (fStatus.value.length) q.status = fStatus.value.join(',')
  if (fVersion.value.length) q.version = fVersion.value.join(',')
  if (fPolicy.value.length) q.policy = fPolicy.value.join(',')
  router.replace({ query: q })
})

const inTab = (d: Device, k: TabKey) => k === 'all' || TABS.find((t) => t.key === k)!.types.includes(d.client_type)
const tabCount = (k: TabKey) => devices.value.filter((d) => inTab(d, k)).length
const policyBad = (d: Device) => d.client_type === 'exam' && d.online && (d.policy_state === 'stale' || d.policy_state === 'off')

const roomOptions = computed(() => {
  const m = new Map<string, string>()
  for (const d of devices.value) if (d.room_id) m.set(d.room_id, d.room_name || d.room_id)
  return [...m.entries()].map(([value, label]) => ({ value, label })).sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
})
const roomLabel = computed(() => {
  if (!fRooms.value.length) return '机房'
  const names = fRooms.value.map((id) => roomOptions.value.find((r) => r.value === id)?.label || id)
  return `机房：${names.slice(0, 2).join('、')}${names.length > 2 ? ` 等 ${names.length} 个` : ''}`
})
const STATUS_OPTS = [{ value: 'online', label: '在线' }, { value: 'offline', label: '离线' }]
const VERSION_OPTS = [{ value: 'latest', label: '最新版本' }, { value: 'outdated', label: '版本落后' }]
const POLICY_OPTS = [
  { value: 'applied', label: '已生效' }, { value: 'stale', label: '版本落后' }, { value: 'off', label: '未生效' }, { value: 'unknown', label: '未知' },
]
const chipFilters = computed(() => [
  { name: '状态', model: fStatus, opts: STATUS_OPTS },
  { name: '版本', model: fVersion, opts: VERSION_OPTS },
  { name: '网络策略', model: fPolicy, opts: POLICY_OPTS },
])
const chipLabel = (name: string, vals: string[], opts: { value: string; label: string }[]) =>
  vals.length ? `${name}：${vals.map((v) => opts.find((o) => o.value === v)?.label || v).join('、')}` : name

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return devices.value.filter((d) => {
    if (!inTab(d, tab.value)) return false
    if (fRooms.value.length && !fRooms.value.includes(d.room_id)) return false
    if (fStatus.value.length && !fStatus.value.includes(d.online ? 'online' : 'offline')) return false
    if (fVersion.value.length && !fVersion.value.includes(d.outdated ? 'outdated' : 'latest')) return false
    if (fPolicy.value.length && !fPolicy.value.includes(d.policy_state)) return false
    if (kw) {
      const hay = [d.client_id, d.name, d.seat_code, d.ip_addr, d.team_name, d.org_name, d.room_name].join(' ').toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})
const { page: pgPage, size: pgSize, paged: pgRows } = usePager(filtered, 'devices')
const hasFilter = computed(() => !!(keyword.value || fRooms.value.length || fStatus.value.length || fVersion.value.length || fPolicy.value.length || tab.value !== 'all'))
function clearFilters() {
  keyword.value = ''
  fRooms.value = []
  fStatus.value = []
  fVersion.value = []
  fPolicy.value = []
  tab.value = 'all'
}

/* ---------------- 指标 ---------------- */
const stats = computed(() => {
  const all = devices.value
  const off = all.filter((d) => !d.online)
  const offExam = off.filter((d) => d.client_type === 'exam').length
  const offPrinter = off.filter((d) => d.client_type.endsWith('printer')).length
  return {
    total: all.length,
    online: all.length - off.length,
    offline: off.length,
    offDetail: [offExam ? `考试机 ${offExam} 台` : '', offPrinter ? `打印站 ${offPrinter} 台` : '', off.length - offExam - offPrinter > 0 ? `其他 ${off.length - offExam - offPrinter} 台` : '']
      .filter(Boolean).join('，'),
    outdated: all.filter((d) => d.outdated).length,
    policyBad: all.filter(policyBad).length,
  }
})
function focusStat(kind: 'online' | 'offline' | 'outdated' | 'policy') {
  clearFilters()
  if (kind === 'online') fStatus.value = ['online']
  if (kind === 'offline') fStatus.value = ['offline']
  if (kind === 'outdated') fVersion.value = ['outdated']
  if (kind === 'policy') {
    tab.value = 'exam'
    fStatus.value = ['online']
    fPolicy.value = ['stale', 'off']
  }
}

/* ---------------- 展示辅助 ---------------- */
function ago(iso: string) {
  const t = Date.parse(iso)
  if (!iso || Number.isNaN(t)) return '—'
  const s = Math.max(0, Math.floor((now.value - t) / 1000))
  if (s < 60) return `${s} 秒前`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  if (s < 86400) return `${Math.floor(s / 3600)} 小时前`
  return new Date(t).toLocaleString('zh-CN', { hour12: false })
}
const typeLabel = (t: string) => DEVICE_TYPE_LABELS[t] || '设备'
const devTitle = (d: Device) => d.seat_code || d.name || d.client_id
const devSub = (d: Device) =>
  d.team_name ? [d.team_name, d.org_name].filter(Boolean).join(' · ') : d.seat_code ? `${typeLabel(d.client_type)} · 未分配${terms.value.entry}` : `${typeLabel(d.client_type)}${d.name && d.name !== devTitle(d) ? ` · ${d.name}` : ''}`
/** 录屏健康度（考试端心跳 telemetry.video）：进程在运行且 60 秒内有新分片为正常 */
function videoCell(d: Device): { cls: string; text: string; tip: string } {
  if (d.client_type !== 'exam') return { cls: '', text: '', tip: '' }
  if (!d.online) return { cls: '', text: '离线', tip: '' }
  const v = d.telemetry?.video
  if (!v) return { cls: 'warn', text: '未上报', tip: '客户端版本过旧，未上报录屏状态' }
  const age = typeof v.last_segment_age_sec === 'number' ? v.last_segment_age_sec : null
  if (!v.recording) return { cls: 'danger', text: '未录屏', tip: v.error || '录屏进程未运行' }
  if (age === null || age > 60) return { cls: 'danger', text: '分片中断', tip: age === null ? '尚未产生录像分片' : `已 ${age} 秒没有新分片` }
  const cacheMin = Math.floor((v.cache_sec || 0) / 60)
  return { cls: 'ok', text: '正常', tip: `最近分片 ${age} 秒前 · 本地缓存 ${cacheMin} 分钟${v.push_kbps ? ` · 上行 ${v.push_kbps} kbps` : ''}` }
}
function policyCell(d: Device): { cls: string; text: string } {
  switch (d.policy_state) {
    case 'applied': return { cls: 'ok', text: `v${d.policy_version} 已生效` }
    case 'stale': return { cls: 'warn', text: `v${d.policy_version} → v${d.expected_policy_version} 待更新` }
    case 'off': return { cls: 'danger', text: '未生效' }
    case 'unknown': return { cls: '', text: '未知' }
    default: return { cls: '', text: '' }
  }
}

/* ---------------- 选择与批量操作 ---------------- */
const selected = ref<string[]>([])
const allChecked = computed(() => pgRows.value.length > 0 && pgRows.value.every((d) => selected.value.includes(d.client_id)))
const someChecked = computed(() => !allChecked.value && pgRows.value.some((d) => selected.value.includes(d.client_id)))
function toggleAll(v: boolean) {
  const ids = pgRows.value.map((d) => d.client_id)
  selected.value = v ? [...new Set([...selected.value, ...ids])] : selected.value.filter((id) => !ids.includes(id))
}
function toggleOne(id: string, v: boolean) {
  selected.value = v ? [...selected.value, id] : selected.value.filter((x) => x !== id)
}
const selectedDevices = computed(() => devices.value.filter((d) => selected.value.includes(d.client_id)))
const watchable = (d: Device) => d.client_type === 'exam' && !!d.seat_code

const wizardIds = ref<string[]>([])
const presetAction = ref('')
const showWizard = ref(false)
const wizardTargets = computed<CommandTargetDevice[]>(() =>
  devices.value
    .filter((d) => wizardIds.value.includes(d.client_id))
    .map((d) => ({ id: d.client_id, seat_id: d.seat_code, name: d.name || d.client_id, device_type: d.client_type, online: d.online, room_name: d.room_name, room_id: d.room_id })),
)
function openWizard(ids: string[], preset = '') {
  if (!ids.length) return
  wizardIds.value = ids
  presetAction.value = preset
  showWizard.value = true
}

function viewScreens(list: Device[]) {
  const items = list.filter(watchable).map((d) => ({
    seatId: d.seat_code, roomId: d.room_id, teamId: d.team_id, teamName: d.team_name, orgName: d.org_name,
    severity: (d.online ? 'normal' : 'offline') as 'normal' | 'offline',
  }))
  if (!items.length) return toast.warn('所选设备中没有绑定机位的考试机')
  if (items.length === 1) dock.openSeat(items[0])
  else dock.openBatch(items)
  if (items.length < list.length) toast.info(`已打开 ${items.length} 台考试机的画面，其余设备不支持实时画面`)
}

async function exportCsv(ids: string[] = []) {
  try {
    const q = ids.length ? `?ids=${encodeURIComponent(ids.join(','))}` : ''
    await downloadCsvAsXlsx(
      `/api/v1/contests/${encodeURIComponent(cid.value)}/devices.csv${q}`,
      `设备清单-${contest.currentContest?.name || ''}${ids.length ? `-${ids.length}台` : ''}.xlsx`,
      { sheet: '设备清单', contestId: cid.value },
    )
  } catch (err: any) {
    toast.error(err?.message || '导出失败')
  }
}

/* ---------------- 回执与指令记录 ---------------- */
const showReceipt = ref(false)
const receiptId = ref('')
function openReceipt(id: string) {
  receiptId.value = id
  showReceipt.value = true
}
const showHistory = ref(false)
const history = ref<CmdHistory[]>([])
const historyLoading = ref(false)
async function openHistory() {
  showHistory.value = true
  historyLoading.value = true
  try {
    const res = await api.get<CmdHistory[]>(`/api/v1/devices/commands?contest_id=${encodeURIComponent(cid.value)}`)
    history.value = res || []
  } catch (err: any) {
    toast.error(err?.message || '无法加载指令记录')
  } finally {
    historyLoading.value = false
  }
}

/* ---------------- 设备详情 ---------------- */
const detail = ref<{ device: Device; latest_version: string; recent_commands: RecentCmd[]; checkin_stage: string } | null>(null)
const detailId = ref('')
async function loadDetail(id: string) {
  try {
    detail.value = await api.get(`/api/v1/contests/${encodeURIComponent(cid.value)}/devices/${encodeURIComponent(id)}`)
  } catch (err: any) {
    toast.error(err?.message || '无法加载设备详情')
    detailId.value = ''
  }
}
function openDetail(d: Device) {
  detailId.value = d.client_id
  detail.value = null
  loadDetail(d.client_id)
}
const dd = computed(() => detail.value?.device || devices.value.find((d) => d.client_id === detailId.value) || null)
const tele = computed(() => (dd.value?.telemetry || {}) as Record<string, any>)
const CHECKIN_LABEL: Record<string, { text: string; cls: string }> = {
  PRE_LOCKED: { text: '未检录', cls: 'tag-idle' },
  CHECKED_IN: { text: '已检录', cls: 'tag-info' },
  SEATED: { text: '已入座', cls: 'tag-info' },
  RUNNING: { text: '比赛中', cls: 'tag-ok' },
}
/* 设备凭据（考试端首次连接时签发；重装系统或凭据丢失后需要重置，否则无法上传录像） */
const canResetCredential = computed(() => session.hasPerm('device.command.danger'))
async function resetCredential(id: string) {
  try {
    await api.post(`/api/v1/devices/${encodeURIComponent(id)}/credential/reset`, {})
    toast.ok('已重置，考试端下次连接时会重新获得凭据')
  } catch (err: any) {
    toast.error(err?.message || '重置失败')
  }
}
const cmdTone = (s: string) => (s === 'EXECUTED' ? 'ok' : s === 'FAILED' ? 'danger' : s === 'WAITING_ONLINE' ? 'warn' : 'info')
const clock = (iso: string) => (iso ? new Date(iso).toLocaleTimeString('zh-CN', { hour12: false }) : '')

/* ---------------- 自动刷新 ---------------- */
let timer: ReturnType<typeof setInterval> | null = null
let tick: ReturnType<typeof setInterval> | null = null
let offWs: (() => void) | null = null
watch(cid, () => { loaded.value = false; selected.value = []; load() })
onMounted(() => {
  load()
  timer = setInterval(() => { if (!document.hidden) load() }, 5000)
  tick = setInterval(() => { now.value = Date.now() }, 1000)
  offWs = realtime.on('device', () => load())
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
  if (tick) clearInterval(tick)
  offWs?.()
})
</script>

<template>
  <div class="page">
    <PageHeader title="设备管理" crumb="赛中运行">
      <template #actions>
        <NButton :disabled="!devices.length" @click="exportCsv()">
          <template #icon><Download :size="16" /></template>导出清单
        </NButton>
        <NButton @click="openHistory">
          <template #icon><History :size="16" /></template>指令记录
        </NButton>
      </template>
    </PageHeader>

    <div class="mb-4 grid grid-cols-2 gap-4 xl:grid-cols-4">
      <StatCard
        label="在线"
        :value="stats.online"
        :unit="`/ ${stats.total}`"
        :progress="stats.total ? (stats.online / stats.total) * 100 : 0"
        progress-tone="ok"
        @click="focusStat('online')"
      />
      <StatCard label="离线" :value="stats.offline" :tone="stats.offline ? 'danger' : 'default'" @click="focusStat('offline')">
        <template #foot>{{ stats.offline ? `其中${stats.offDetail}` : '全部设备在线' }}</template>
      </StatCard>
      <StatCard label="版本落后" :value="stats.outdated" :tone="stats.outdated ? 'warn' : 'default'" @click="focusStat('outdated')">
        <template #foot>当前版本 {{ latest.exam || '—' }}{{ stats.outdated ? ' · 点击查看' : '' }}</template>
      </StatCard>
      <StatCard label="网络策略未生效" :value="stats.policyBad" :tone="stats.policyBad ? 'danger' : 'default'" @click="focusStat('policy')">
        <template #foot>策略版本 v{{ policyVersion || '—' }}<template v-if="session.hasPerm('policy.view')"> · <a href="javascript:void 0" @click.stop="router.push('/console/policy')">查看策略</a></template></template>
      </StatCard>
    </div>

    <div class="card">
      <div class="tabs" role="tablist">
        <button
          v-for="t in TABS"
          :key="t.key"
          type="button"
          role="tab"
          class="tab"
          :class="{ active: tab === t.key }"
          :aria-selected="tab === t.key"
          @click="tab = t.key"
        >
          {{ t.label }} <span class="count">{{ tabCount(t.key) }}</span>
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2 px-4 py-3">
        <NInput class="w-[260px]!" v-model:value="keyword" clearable :placeholder="`搜索设备名、机位、IP、${terms.entry}`">
          <template #prefix><Search :size="15" class="text-ink-4" /></template>
        </NInput>
        <NPopover trigger="click" placement="bottom-start">
          <template #trigger>
            <button type="button" class="filter-chip" :class="{ applied: fRooms.length }">
              {{ roomLabel }}<X v-if="fRooms.length" :size="13" @click.stop="fRooms = []" /><ChevronDown v-else :size="13" />
            </button>
          </template>
          <NCheckboxGroup v-model:value="fRooms">
            <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1">
              <NCheckbox v-for="r in roomOptions" :key="r.value" :value="r.value" :label="r.label" />
              <span v-if="!roomOptions.length" class="text-xs text-ink-3">暂无机房</span>
            </div>
          </NCheckboxGroup>
        </NPopover>
        <NPopover v-for="f in chipFilters" :key="f.name" trigger="click" placement="bottom-start">
          <template #trigger>
            <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
              {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
            </button>
          </template>
          <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
            <div class="flex flex-col gap-2 py-1">
              <NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" />
            </div>
          </NCheckboxGroup>
        </NPopover>
        <button v-if="hasFilter" type="button" class="btn btn-text btn-sm" @click="clearFilters">清除筛选</button>
        <div class="flex-1" />
        <span class="text-[13px] text-ink-3">共 {{ filtered.length }} 台 · 每 5 秒自动刷新</span>
      </div>

      <div class="overflow-x-auto">
        <table class="table">
          <thead>
            <tr>
              <th class="w-10"><NCheckbox :checked="allChecked" :indeterminate="someChecked" :disabled="!filtered.length" @update:checked="toggleAll" /></th>
              <th>设备</th>
              <th>机房</th>
              <th>IP 地址</th>
              <th>版本</th>
              <th>网络策略</th>
              <th>录屏</th>
              <th>最后心跳</th>
              <th class="w-24" />
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="d in pgRows"
              :key="d.client_id"
              class="cursor-pointer"
              :class="{ 'row-selected': selected.includes(d.client_id) }"
              tabindex="0"
              @click="openDetail(d)"
              @keydown.enter="openDetail(d)"
            >
              <td @click.stop><NCheckbox :checked="selected.includes(d.client_id)" @update:checked="(v: boolean) => toggleOne(d.client_id, v)" /></td>
              <td>
                <div class="flex items-center gap-3">
                  <span class="status" :class="{ ok: d.online }" :aria-label="d.online ? '在线' : '离线'" />
                  <div class="min-w-0">
                    <div class="flex items-center gap-1.5 font-medium">
                      <component :is="TYPE_ICON[d.client_type] || Monitor" v-if="d.client_type !== 'exam'" :size="14" class="text-ink-3" />
                      <span :class="{ num: !!d.seat_code }">{{ devTitle(d) }}</span>
                    </div>
                    <div class="truncate text-xs text-ink-3">{{ devSub(d) }}</div>
                  </div>
                </div>
              </td>
              <td>{{ d.room_name || (d.room_id ? d.room_id : '未分配') }}</td>
              <td class="mono">{{ d.ip_addr || '—' }}</td>
              <td>
                <span v-if="d.outdated" class="tag tag-warn" :title="`最新版本 ${latest[d.client_type]}`">{{ d.version }} · 落后</span>
                <span v-else class="text-ink-3">{{ d.version || '—' }}</span>
              </td>
              <td>
                <span v-if="policyCell(d).text" class="status" :class="policyCell(d).cls">{{ policyCell(d).text }}</span>
                <span v-else class="text-ink-4">—</span>
              </td>
              <td>
                <span v-if="videoCell(d).text && videoCell(d).cls" class="status" :class="videoCell(d).cls" :title="videoCell(d).tip">{{ videoCell(d).text }}</span>
                <span v-else class="text-ink-4">{{ videoCell(d).text || '—' }}</span>
              </td>
              <td :class="d.online ? 'text-ink-3' : 'text-danger'">{{ ago(d.last_seen_at) }}</td>
              <td class="whitespace-nowrap text-right" @click.stop>
                <button v-if="watchable(d)" type="button" class="btn btn-text btn-sm" title="查看画面" aria-label="查看画面" @click="viewScreens([d])">
                  <Video :size="15" />
                </button>
                <button v-if="canCommand" type="button" class="btn btn-text btn-sm" title="下发指令" aria-label="下发指令" @click="openWizard([d.client_id])">
                  <Send :size="15" />
                </button>
              </td>
            </tr>
            <tr v-if="!filtered.length">
              <td colspan="9" class="py-12 text-center text-[13px] text-ink-3">
                <template v-if="!loaded">正在加载设备…</template>
                <template v-else-if="failed && !devices.length">无法加载设备列表 · <a href="javascript:void 0" @click="load">重试</a></template>
                <template v-else-if="!devices.length">还没有设备连接。在考试机上安装客户端后，设备会自动出现在这里。</template>
                <template v-else>没有符合条件的设备 · <a href="javascript:void 0" @click="clearFilters">清除筛选</a></template>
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

    <!-- 批量操作条 -->
    <Transition name="bulk">
      <div v-if="selected.length" class="bulk-bar" role="region" aria-label="批量操作">
        <span>已选 <b class="num">{{ selected.length }}</b> 台</span>
        <span class="sep" />
        <NButton v-if="canCommand" type="primary" size="small" @click="openWizard(selected)">
          <template #icon><Send :size="14" /></template>下发指令
        </NButton>
        <NButton size="small" @click="viewScreens(selectedDevices)">
          <template #icon><Video :size="14" /></template>查看画面
        </NButton>
        <NButton size="small" @click="exportCsv(selected)">
          <template #icon><Download :size="14" /></template>导出
        </NButton>
        <button type="button" class="btn btn-text btn-sm" title="取消选择" aria-label="取消选择" @click="selected = []"><X :size="15" /></button>
      </div>
    </Transition>

    <CommandWizard
      v-model:show="showWizard"
      :targets="wizardTargets"
      :contest-id="cid"
      :preset-action="presetAction"
      @dispatched="(id: string) => { openReceipt(id); load(); if (detailId) loadDetail(detailId) }"
    />
    <CommandReceipt v-model:show="showReceipt" :command-id="receiptId" />

    <!-- 指令记录 -->
    <NDrawer v-model:show="showHistory" width="min(520px, 100vw)" placement="right">
      <NDrawerContent title="指令记录" closable body-content-style="padding: 0" :native-scrollbar="false">
        <button
          v-for="c in history"
          :key="c.id"
          type="button"
          class="hist-row"
          @click="openReceipt(c.id)"
        >
          <div class="min-w-0 flex-1">
            <div class="font-medium">{{ COMMAND_ACTION_LABELS[c.action] || '设备指令' }}</div>
            <div class="text-xs text-ink-3">{{ new Date(c.created_at).toLocaleString('zh-CN', { hour12: false }) }} · {{ c.issued_by }}</div>
          </div>
          <div class="text-right text-xs">
            <div class="num">{{ c.ok_count }} / {{ c.total_count }}</div>
            <div v-if="c.fail_count" class="text-danger">失败 {{ c.fail_count }}</div>
            <div v-else-if="c.wait_count" class="text-ink-3">等待上线 {{ c.wait_count }}</div>
          </div>
        </button>
        <div v-if="!history.length" class="py-10 text-center text-[13px] text-ink-3">{{ historyLoading ? '正在加载…' : '还没有下发过指令' }}</div>
      </NDrawerContent>
    </NDrawer>

    <!-- 设备详情 -->
    <NDrawer :show="!!detailId" width="min(540px, 100vw)" placement="right" @update:show="(v: boolean) => !v && (detailId = '')">
      <NDrawerContent v-if="dd" closable body-content-style="padding: 0" :native-scrollbar="false">
        <template #header>
          <div class="flex items-center gap-3">
            <span class="grid size-9 place-items-center rounded-lg bg-gray-100 text-ink-2">
              <component :is="TYPE_ICON[dd.client_type] || Monitor" :size="18" />
            </span>
            <div>
              <div class="text-[15px] font-semibold">{{ devTitle(dd) }} {{ typeLabel(dd.client_type) }}</div>
              <div class="mt-0.5 flex items-center gap-1.5 text-xs font-normal">
                <span class="status" :class="{ ok: dd.online }">{{ dd.online ? '在线' : '离线' }}</span>
                <span class="text-ink-3">· 心跳 {{ ago(dd.last_seen_at) }}</span>
              </div>
            </div>
          </div>
        </template>
        <div class="flex items-center gap-2 border-b border-line px-5 py-3">
          <NButton v-if="watchable(dd)" type="primary" size="small" @click="viewScreens([dd])">
            <template #icon><Video :size="14" /></template>查看画面
          </NButton>
          <NButton v-if="canCommand" size="small" @click="openWizard([dd.client_id])">
            <template #icon><Send :size="14" /></template>下发指令
          </NButton>
          <NButton
            v-if="dd.seat_code && session.hasPerm('seat.swap')"
            size="small"
            @click="router.push({ path: '/console/proctor', query: { room: dd.room_id, seat: dd.seat_code, swap: '1' } })"
          >
            <template #icon><ArrowLeftRight :size="14" /></template>换座
          </NButton>
        </div>
        <div class="flex flex-col gap-5 px-5 py-4">
          <section>
            <div class="section-title">绑定信息</div>
            <dl class="desc-list">
              <dt>机位</dt>
              <dd>{{ [dd.room_name, dd.seat_code].filter(Boolean).join(' · ') || '未绑定' }}</dd>
              <template v-if="dd.client_type === 'exam'">
                <dt>{{ terms.entry }}</dt>
                <dd>
                  <template v-if="dd.team_id">
                    <RouterLink v-if="session.hasPerm('dossier.view')" :to="`/console/teams/${encodeURIComponent(dd.team_id)}`">{{ dd.team_name }}</RouterLink><span v-else>{{ dd.team_name }}</span>
                    <span v-if="dd.org_name" class="text-ink-3"> · {{ dd.org_name }}</span>
                  </template>
                  <span v-else class="text-ink-3">未分配</span>
                </dd>
                <template v-if="detail?.checkin_stage">
                  <dt>检录</dt>
                  <dd><span class="tag" :class="CHECKIN_LABEL[detail.checkin_stage]?.cls || 'tag-idle'">{{ CHECKIN_LABEL[detail.checkin_stage]?.text || detail.checkin_stage }}</span></dd>
                </template>
              </template>
            </dl>
          </section>
          <section>
            <div class="section-title">设备</div>
            <dl class="desc-list">
              <dt>设备名</dt><dd class="mono break-all">{{ dd.name || dd.client_id }}</dd>
              <dt>设备标识</dt><dd class="mono break-all">{{ dd.client_id }}</dd>
              <dt>IP 地址</dt><dd class="mono">{{ dd.ip_addr || '—' }}</dd>
              <dt>客户端</dt>
              <dd>
                {{ dd.version || '—' }}
                <span v-if="dd.outdated" class="tag tag-warn ml-1">落后 · 最新 {{ latest[dd.client_type] }}</span>
                <span v-else-if="dd.version" class="tag tag-ok ml-1">最新</span>
              </dd>
              <template v-if="dd.client_type === 'exam'">
                <dt>网络策略</dt>
                <dd>
                  <span class="status" :class="policyCell(dd).cls">{{ policyCell(dd).text || POLICY_LABEL[dd.policy_state] }}</span>
                  <span v-if="tele.firewall_backend" class="text-ink-3"> · {{ tele.firewall_backend }}</span>
                  <span v-if="dd.blocked_count" class="text-ink-3"> · 已拦截 {{ dd.blocked_count }} 次</span>
                </dd>
              </template>
            </dl>
          </section>
          <section v-if="dd.client_type === 'exam' && Object.keys(tele).length">
            <div class="section-title">运行状态</div>
            <div class="grid grid-cols-3 gap-2.5">
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">客户端阶段</div>
                <div class="mt-0.5 text-[15px] font-semibold">{{ STAGE_LABELS[tele.stage] || tele.stage || '—' }}</div>
              </div>
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">拦截次数</div>
                <div class="num mt-0.5 text-xl font-semibold">{{ tele.network_blocked_count ?? 0 }}</div>
              </div>
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">防护自愈</div>
                <div class="num mt-0.5 text-xl font-semibold">{{ tele.tamper_heals ?? 0 }}<small class="ml-0.5 text-xs font-normal text-ink-3">次</small></div>
              </div>
            </div>
            <div class="mt-2.5 grid grid-cols-3 gap-2.5">
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">录屏</div>
                <div class="mt-0.5 text-[15px] font-semibold">
                  <span class="status" :class="videoCell(dd).cls" :title="videoCell(dd).tip">{{ videoCell(dd).text || '—' }}</span>
                </div>
              </div>
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">最近分片 / 本地缓存</div>
                <div class="num mt-0.5 text-[15px] font-semibold">
                  {{ typeof tele.video?.last_segment_age_sec === 'number' ? `${tele.video.last_segment_age_sec} 秒前` : '—' }}
                  <small class="text-xs font-normal text-ink-3"> / {{ tele.video ? Math.floor((tele.video.cache_sec || 0) / 60) : '—' }} 分钟</small>
                </div>
              </div>
              <div class="card px-3 py-2.5">
                <div class="text-xs text-ink-3">上行码率（近 60 秒）</div>
                <div class="num mt-0.5 text-[15px] font-semibold">{{ tele.video?.push_kbps ?? 0 }}<small class="ml-0.5 text-xs font-normal text-ink-3">kbps</small></div>
              </div>
            </div>
            <div v-if="videoCell(dd).cls === 'danger'" class="mt-2 text-xs text-danger">{{ videoCell(dd).tip }}</div>
          </section>
          <section>
            <div class="section-title">最近指令</div>
            <div v-if="!detail" class="text-[13px] text-ink-3">加载中…</div>
            <div v-else-if="!detail.recent_commands.length" class="text-[13px] text-ink-3">尚未向此设备下发过指令</div>
            <div v-else class="timeline">
              <button
                v-for="c in detail.recent_commands"
                :key="c.command_id"
                type="button"
                class="tl-item"
                :class="cmdTone(c.status)"
                @click="openReceipt(c.command_id)"
              >
                <div class="text-xs text-ink-3 num">{{ clock(c.created_at) }}</div>
                <div class="text-[13px]">{{ COMMAND_ACTION_LABELS[c.action] || '设备指令' }} · {{ COMMAND_RECEIPT_LABELS[c.status] || c.status }}</div>
                <div class="text-xs text-ink-3">{{ c.issued_by }}<template v-if="c.message"> · {{ c.message }}</template></div>
              </button>
            </div>
          </section>
          <section v-if="dd.client_type === 'exam' && canResetCredential">
            <div class="section-title">设备凭据</div>
            <p class="mb-2 text-[13px] text-ink-3">考试端首次连接时由服务器签发，用于上传录像和检录。重装系统后录像上传失败时，重置凭据并重启考试端。</p>
            <NPopconfirm positive-text="重置" negative-text="取消" @positive-click="resetCredential(dd.client_id)">
              <template #trigger><button type="button" class="btn btn-sm">重置设备凭据</button></template>
              重置后，第一台以该设备编号连接的机器会获得新凭据。请在这台考试机即将重启时再重置。确定重置？
            </NPopconfirm>
          </section>
        </div>
      </NDrawerContent>
    </NDrawer>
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
.row-selected td { background: var(--brand-50) !important; }
.section-title { font-size: 13px; font-weight: 600; color: var(--text-2); margin-bottom: 10px; }
.bulk-bar {
  position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); z-index: 30;
  display: flex; align-items: center; gap: 10px; padding: 8px 10px 8px 16px;
  background: var(--gray-900); color: #fff; border-radius: var(--radius-lg); box-shadow: var(--shadow-xl); font-size: 14px;
}
.bulk-bar .sep { width: 1px; height: 18px; background: rgba(255, 255, 255, 0.2); }
.bulk-bar .btn-text { color: #d0d5dd; }
.bulk-bar .btn-text:hover { background: rgba(255, 255, 255, 0.1); color: #fff; }
.bulk-enter-active, .bulk-leave-active { transition: opacity 0.16s, transform 0.16s; }
.bulk-enter-from, .bulk-leave-to { opacity: 0; transform: translate(-50%, 8px); }
.hist-row {
  display: flex; width: 100%; align-items: center; gap: 12px; padding: 12px 20px; border: 0; border-bottom: 1px solid var(--gray-100);
  background: transparent; text-align: left; cursor: pointer; color: var(--text-1); font-size: 14px;
}
.hist-row:hover { background: var(--gray-25); }
.timeline { display: flex; flex-direction: column; }
.tl-item {
  position: relative; padding: 0 0 14px 18px; border: 0; background: transparent; text-align: left; cursor: pointer; color: var(--text-1);
}
.tl-item::before { content: ""; position: absolute; left: 0; top: 6px; width: 8px; height: 8px; border-radius: 50%; background: var(--brand-500); }
.tl-item::after { content: ""; position: absolute; left: 3.5px; top: 16px; bottom: 0; width: 1px; background: var(--border); }
.tl-item:last-child::after { display: none; }
.tl-item.ok::before { background: var(--ok); }
.tl-item.danger::before { background: var(--danger); }
.tl-item.warn::before { background: var(--warn); }
.tl-item:hover > div:nth-child(2) { color: var(--brand-600); }
</style>
