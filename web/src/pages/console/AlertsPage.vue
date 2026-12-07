<script setup lang="ts">
/**
 * 告警研判（原型 prototype/console-alerts.html，设计 06 §3）
 * 左列表右详情：证据（录像、截图、原始字段）与研判按钮同屏。
 * 监考员只做初判（关注 / 忽略 / 提醒选手），确认违规属于终判，仅有 alert.verdict 权限的账号可见。
 * 快捷键：J/K 上下切换，W 关注，D 忽略，Enter 打开档案。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NCheckbox, NCheckboxGroup, NInput, NModal, NPopover, NSelect, NTooltip } from 'naive-ui'
import {
  Sliders, Download, Video, User, Eye, XCircle, MessageSquare, Ban, HelpCircle, Info, Filter, X, RotateCcw, Image as ImageIcon,
} from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useOverviewStore } from '@/app/stores/overview'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { useTerms } from '@/app/i18n/useTerms'
import { PENALTY_VERDICT_LABELS, formatRelativeTime } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { downloadCsvAsXlsx } from '@/app/ui/download'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import NvrPlayer from '@/components/NvrPlayer.vue'
import EmptyState from '@/components/EmptyState.vue'

interface AlertItem {
  id: string
  room_id: string
  room_name: string
  seat_code: string
  team_id: string
  team_name: string
  org_name: string
  device_id: string
  severity: string
  alert_type: string
  title: string
  detail: Record<string, any> | null
  screenshot_url: string
  video_offset_sec: number
  hit_count: number
  status: 'OPEN' | 'ACKNOWLEDGED' | 'CONFIRMED_CHEAT' | 'DISMISSED'
  handled_by: string
  triage_note: string
  ignore_reason: string
  verdict_action: string
  verdict_reason: string
  verdict_by: string
  verdict_at: string
  created_at: string
  updated_at: string
}
type TabKey = 'OPEN' | 'ACKNOWLEDGED' | 'CONFIRMED_CHEAT' | 'DISMISSED'

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const overview = useOverviewStore()
const dock = useVideoDockStore()
const { terms } = useTerms()

const TYPE_LABELS: Record<string, string> = {
  REMOTE_LOGIN: '远程登录',
  DEVICE_ONLINE: '设备上线',
  ABNORMAL_OFFLINE: '设备离线',
  COOKIE_SESSION_LOGGED_OUT: '退出评测系统',
  COOKIE_SESSION_SWAPPED: '疑似换号',
  ACCOUNT_MISMATCH: '账号不符',
  BROWSER_POLICY_BLOCKED: '白名单拦截',
  NETWORK_POLICY_BLOCKED: '网络拦截',
  BLOCK_PROCESS: '未登记程序',
  WATCH_EVENT: '窗口与输入行为',
  USB_STORAGE: '外接设备',
  RNDIS_TETHER: '网络访问',
  MULTI_MONITOR: '外接显示器',
  BULK_PASTE: '大段粘贴',
  NETWORK: '网络访问',
  SUBMIT_SOURCE: '提交来源异常',
}
const typeLabel = (t: string) => TYPE_LABELS[t] || t || '其他'
const isHigh = (a: AlertItem) => a.severity === 'CRITICAL' || a.severity === 'HIGH'
const isInfo = (a: AlertItem) => a.severity === 'INFO' || a.severity === 'LOW'
const levelOf = (a: AlertItem) => (isHigh(a) ? 'high' : isInfo(a) ? 'info' : 'warn')
const LEVEL_CN: Record<string, string> = { high: '高危', warn: '可疑', info: '提示' }

const alerts = ref<AlertItem[]>([])
const loaded = ref(false)
const tab = ref<TabKey>('OPEN')
const activeId = ref('')
const fLevel = ref<string[]>(['high', 'warn', 'info'])
const fRooms = ref<string[]>([])
const fTypes = ref<string[]>([])
const busy = ref(false)
const listEl = ref<HTMLElement | null>(null)
let offWs: (() => void) | null = null

const canTriage = computed(() => session.hasPerm('alert.triage'))
const canVerdict = computed(() => session.hasPerm('alert.verdict'))
const canRevoke = computed(() => session.hasPerm('contest.edit'))

/* ---------------- 数据 ---------------- */
async function loadAlerts() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<{ alerts: AlertItem[] }>(`/api/v1/contests/${encodeURIComponent(cid)}/proctor/alerts/board`)
    alerts.value = res.alerts || []
  } catch (err: any) {
    if (!loaded.value) toast.error(err?.message || '告警加载失败')
  } finally {
    loaded.value = true
  }
}

const roomOptions = computed(() => {
  const m = new Map<string, string>()
  alerts.value.forEach((a) => a.room_id && m.set(a.room_id, a.room_name || a.room_id))
  return [...m].map(([value, label]) => ({ value, label }))
})
const typeOptions = computed(() => [...new Set(alerts.value.map((a) => a.alert_type))].map((t) => ({ value: t, label: typeLabel(t) })))

const afterFilters = computed(() =>
  alerts.value.filter((a) => {
    const lv = levelOf(a)
    if (fLevel.value.length && !fLevel.value.includes(lv)) return false
    if (fRooms.value.length && !fRooms.value.includes(a.room_id)) return false
    if (fTypes.value.length && !fTypes.value.includes(a.alert_type)) return false
    return true
  }),
)
const tabCount = (k: TabKey) => afterFilters.value.filter((a) => a.status === k).length
const list = computed(() => {
  const arr = afterFilters.value.filter((a) => a.status === tab.value)
  // 待研判：高危优先，其次时间倒序
  if (tab.value === 'OPEN') return [...arr].sort((x, y) => Number(isHigh(y)) - Number(isHigh(x)) || y.created_at.localeCompare(x.created_at))
  return arr
})
const current = computed(() => list.value.find((a) => a.id === activeId.value) || list.value[0] || null)
const roomFilterLabel = computed(() => {
  if (!fRooms.value.length) return '机房'
  const names = fRooms.value.map((id) => roomOptions.value.find((r) => r.value === id)?.label || id)
  return `机房：${names.slice(0, 2).join('、')}${names.length > 2 ? ` 等 ${names.length} 个` : ''}`
})
const levelLabel = computed(() =>
  fLevel.value.length === 3 || !fLevel.value.length ? '级别' : `级别：${fLevel.value.map((l) => LEVEL_CN[l]).join('、')}`,
)
const typeFilterLabel = computed(() => (fTypes.value.length ? `类型：${fTypes.value.map(typeLabel).join('、')}` : '类型'))

/** 同队其他事件（同一队伍或同一机位的其他告警），按时间倒序 */
const related = computed(() => {
  const a = current.value
  if (!a) return []
  return alerts.value
    .filter((x) => x.id !== a.id && ((a.team_id && x.team_id === a.team_id) || (a.seat_code && x.seat_code === a.seat_code)))
    .slice(0, 6)
})

/** 原始字段：detail_json 中的键值对（嵌套对象转为 JSON 文本） */
const FIELD_LABELS: Record<string, string> = {
  process: '程序', process_name: '程序', exe: '程序', url: '访问地址', host: '访问地址', domain: '访问地址',
  ip: 'IP', submit_ip: '提交 IP', device: '设备', device_name: '设备', count: '次数', frequency: '频率',
  window: '窗口', windows: '涉及窗口', signature: '签名', action: '系统处理', handled: '系统处理', rule: '规则',
  rule_name: '规则', problem: '题目', path: '路径', monitor_count: '显示器数量', chars: '字符数',
}
const detailFields = computed(() => {
  const d = current.value?.detail
  if (!d || typeof d !== 'object') return []
  return Object.entries(d)
    .filter(([, v]) => v !== '' && v !== null && v !== undefined)
    .map(([k, v]) => [FIELD_LABELS[k] || k, typeof v === 'object' ? JSON.stringify(v) : String(v)] as const)
})

function clockOf(iso?: string) {
  if (!iso) return '—'
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  const d = new Date(t)
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((v) => String(v).padStart(2, '0')).join(':')
}
const ago = (iso: string) => formatRelativeTime(iso, contest.calibratedNowMs)
const doneTag = (a: AlertItem) =>
  a.status === 'ACKNOWLEDGED' ? '关注中' : a.status === 'DISMISSED' ? '已忽略' : a.status === 'CONFIRMED_CHEAT' ? '已确认' : ''

/* ---------------- 选择与定位 ---------------- */
function select(id: string) {
  activeId.value = id
  // 列表中的当前项滚动到可见
  requestAnimationFrame(() => listEl.value?.querySelector(`[data-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest' }))
}
function move(step: number) {
  const arr = list.value
  if (!arr.length) return
  const i = Math.max(0, arr.findIndex((a) => a.id === current.value?.id))
  select(arr[Math.min(arr.length - 1, Math.max(0, i + step))].id)
}
/** 处理完当前项后自动跳到下一条（原型 act()） */
function advanceFrom(id: string) {
  const arr = list.value
  const i = arr.findIndex((a) => a.id === id)
  const next = arr[i + 1] || arr[i - 1]
  activeId.value = next && next.id !== id ? next.id : ''
}

// 总览「研判」按钮跳转 ?id=xxx：切到对应标签页并选中
function applyRouteId() {
  const id = typeof route.query.id === 'string' ? route.query.id : ''
  if (!id) return
  const a = alerts.value.find((x) => x.id === id)
  if (!a) {
    toast.warn('未找到该告警：可能不在你负责的机房，或已超出最近 500 条')
    return
  }
  tab.value = a.status
  fLevel.value = ['high', 'warn', 'info']
  fRooms.value = []
  fTypes.value = []
  select(id)
}

/* ---------------- 初判 ---------------- */
const base = (id: string) =>
  `/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/proctor/alerts/${encodeURIComponent(id)}`

async function triage(action: 'watch' | 'dismiss') {
  const a = current.value
  if (!a || busy.value || !canTriage.value) return
  if (a.status === 'CONFIRMED_CHEAT') {
    toast.warn('已确认违规的告警不能再初判')
    return
  }
  busy.value = true
  try {
    await api.post(`${base(a.id)}/triage`, action === 'watch' ? { action: 'watch' } : { action: 'dismiss', ignore_reason: '误报' })
    const prevStatus = a.status
    a.status = action === 'watch' ? 'ACKNOWLEDGED' : 'DISMISSED'
    a.handled_by = session.displayName
    if (prevStatus === 'OPEN') advanceFrom(a.id)
    toast.ok(action === 'watch' ? `已标记关注：${a.seat_code}` : `已忽略为误报：${a.seat_code}`, async () => {
      try {
        await api.post(`${base(a.id)}/undo`, { restore_status: prevStatus })
        toast.info(prevStatus === 'ACKNOWLEDGED' ? '已撤回，告警回到关注中' : '已撤回，告警回到待研判')
      } catch (err: any) {
        toast.error(err?.message || '撤回失败')
      }
      loadAlerts()
      overview.scheduleReload(300)
    })
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '研判失败，请重试')
  } finally {
    busy.value = false
  }
}

async function remind() {
  const a = current.value
  if (!a) return
  try {
    await api.post(`${base(a.id)}/remind`, {})
    toast.ok(`已向 ${a.seat_code} 发送监考提醒`)
  } catch (err: any) {
    toast.error(err?.message || '提醒发送失败')
  }
}

function viewLive() {
  const a = current.value
  if (!a?.seat_code) return
  dock.openSeat({
    seatId: a.seat_code,
    roomId: a.room_id,
    teamId: a.team_id,
    teamName: a.team_name,
    orgName: a.org_name,
    severity: isHigh(a) ? 'danger' : 'warn',
  })
}
function openDossier() {
  const a = current.value
  if (a?.team_id) router.push(`/console/teams/${encodeURIComponent(a.team_id)}`)
}

/* ---------------- 终判：确认违规（输入队名确认） ---------------- */
const showVerdict = ref(false)
const verdictType = ref<'warning' | 'no_award' | 'disqualified'>('no_award')
const verdictReason = ref('')
const verdictConfirm = ref('')
const verdictTarget = computed(() => current.value?.team_name || current.value?.seat_code || '')
const verdictReady = computed(
  () => verdictReason.value.trim().length > 0 && verdictConfirm.value.trim() === verdictTarget.value,
)
function openVerdict() {
  verdictType.value = 'no_award'
  verdictReason.value = ''
  verdictConfirm.value = ''
  showVerdict.value = true
}
async function submitVerdict() {
  const a = current.value
  if (!a || !verdictReady.value) return
  busy.value = true
  try {
    await api.post(`${base(a.id)}/verdict`, { penalty: verdictType.value, reason: verdictReason.value.trim() })
    showVerdict.value = false
    a.status = 'CONFIRMED_CHEAT'
    a.verdict_action = verdictType.value
    advanceFrom(a.id)
    toast.ok(`已确认违规：${a.team_name || a.seat_code} · ${PENALTY_VERDICT_LABELS[verdictType.value]}`)
    loadAlerts()
    overview.scheduleReload(300)
  } catch (err: any) {
    toast.error(err?.message || '提交失败，请重试')
  } finally {
    busy.value = false
  }
}

/* 撤回终判（赛事主管） */
const showRevoke = ref(false)
const revokeReason = ref('')
async function submitRevoke() {
  const a = current.value
  if (!a || !revokeReason.value.trim()) return
  busy.value = true
  try {
    await api.post(`${base(a.id)}/revoke`, { reason: revokeReason.value.trim() })
    showRevoke.value = false
    revokeReason.value = ''
    toast.ok('已撤回违规裁定，告警转为关注中')
    await loadAlerts()
    tab.value = 'ACKNOWLEDGED'
    select(a.id)
  } catch (err: any) {
    toast.error(err?.message || '撤回失败')
  } finally {
    busy.value = false
  }
}

async function exportCsv() {
  try {
    await downloadCsvAsXlsx(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/proctor/alerts.csv`, `告警研判记录-${contest.currentContest?.name || ''}.xlsx`, { sheet: '告警研判记录', contestId: contest.currentContestId })
  } catch (err: any) {
    toast.error(err?.message || '导出失败')
  }
}

/* ---------------- 快捷键 ---------------- */
function onKeydown(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null
  if (t?.closest('input,textarea,[contenteditable="true"]') || document.querySelector('.n-modal-mask')) return
  if (e.ctrlKey || e.metaKey || e.altKey) return
  const k = e.key.toLowerCase()
  if (k === 'j') { e.preventDefault(); move(1) }
  else if (k === 'k') { e.preventDefault(); move(-1) }
  else if (k === 'w') { e.preventDefault(); triage('watch') }
  else if (k === 'd') { e.preventDefault(); triage('dismiss') }
  else if (e.key === 'Enter' && current.value?.team_id) { e.preventDefault(); openDossier() }
}

watch(() => contest.currentContestId, async () => {
  alerts.value = []
  loaded.value = false
  await loadAlerts()
  applyRouteId()
}, { immediate: true })
watch(() => route.query.id, applyRouteId)

let reloadTimer: ReturnType<typeof setTimeout> | null = null
onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  offWs = realtime.on('alert', () => {
    if (reloadTimer) return
    reloadTimer = setTimeout(() => { reloadTimer = null; loadAlerts() }, 600)
  })
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  offWs?.()
  if (reloadTimer) clearTimeout(reloadTimer)
})
</script>

<template>
  <div class="page">
    <PageHeader title="告警研判" crumb="赛中运行">
      <template #actions>
        <NButton v-if="session.hasPerm('policy.view')" @click="router.push('/console/policy')">
          <template #icon><Sliders :size="16" /></template>
          监控规则
        </NButton>
        <NButton @click="exportCsv">
          <template #icon><Download :size="16" /></template>
          导出
        </NButton>
      </template>
    </PageHeader>

    <div class="al-layout">
      <!-- 左：列表 -->
      <div class="card flex flex-col overflow-hidden">
        <div class="border-b border-line px-4">
          <Segmented
            v-model="tab"
            class="my-2.5"
            aria-label="研判状态"
            :options="[
              { value: 'OPEN', label: `待研判 ${tabCount('OPEN')}` },
              { value: 'ACKNOWLEDGED', label: `关注中 ${tabCount('ACKNOWLEDGED')}` },
              { value: 'CONFIRMED_CHEAT', label: '已确认' },
              { value: 'DISMISSED', label: '已忽略' },
            ]"
          />
        </div>
        <div class="flex flex-wrap gap-2 border-b border-gray-100 px-4 py-2.5">
          <NPopover trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: fLevel.length > 0 && fLevel.length < 3 }">
                <Filter :size="13" />{{ levelLabel }}
              </button>
            </template>
            <NCheckboxGroup v-model:value="fLevel">
              <div class="flex flex-col gap-2 py-1">
                <NCheckbox value="high" label="高危" />
                <NCheckbox value="warn" label="可疑" />
                <NCheckbox value="info" label="提示" />
              </div>
            </NCheckboxGroup>
          </NPopover>
          <NPopover trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: fRooms.length }">
                {{ roomFilterLabel }}
                <X v-if="fRooms.length" :size="13" @click.stop="fRooms = []" />
              </button>
            </template>
            <NCheckboxGroup v-model:value="fRooms">
              <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1">
                <NCheckbox v-for="r in roomOptions" :key="r.value" :value="r.value" :label="r.label" />
                <span v-if="!roomOptions.length" class="text-xs text-ink-3">暂无机房</span>
              </div>
            </NCheckboxGroup>
          </NPopover>
          <NPopover trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: fTypes.length }">
                <span class="max-w-[160px]! truncate">{{ typeFilterLabel }}</span>
                <X v-if="fTypes.length" :size="13" @click.stop="fTypes = []" />
              </button>
            </template>
            <NCheckboxGroup v-model:value="fTypes">
              <div class="flex flex-col gap-2 py-1">
                <NCheckbox v-for="o in typeOptions" :key="o.value" :value="o.value" :label="o.label" />
                <span v-if="!typeOptions.length" class="text-xs text-ink-3">暂无告警类型</span>
              </div>
            </NCheckboxGroup>
          </NPopover>
        </div>

        <div ref="listEl" class="al-list">
          <div v-if="!loaded" class="py-10 text-center text-[13px] text-ink-3">正在加载…</div>
          <div v-else-if="!list.length" class="py-10 text-center text-[13px] text-ink-3">
            {{ tab === 'OPEN' ? '没有待研判的告警' : '当前筛选下没有告警' }}
          </div>
          <button
            v-for="a in list"
            :key="a.id"
            type="button"
            class="al-item"
            :data-id="a.id"
            :class="{ active: current?.id === a.id, done: tab === 'OPEN' && a.status !== 'OPEN' }"
            @click="select(a.id)"
          >
            <span class="w-1 shrink-0 rounded-sm" :class="isHigh(a) ? 'bg-danger' : isInfo(a) ? 'bg-brand-500' : 'bg-warn'" />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm font-medium">{{ a.title }}</span>
              <span class="mt-0.5 block truncate text-xs text-ink-3">
                <b class="num font-medium text-ink-2">{{ a.seat_code || '未知机位' }}</b> · {{ a.team_name || '未关联' + terms.entry }}
              </span>
            </span>
            <span class="flex shrink-0 flex-col items-end gap-1 text-xs text-ink-3">
              <span>{{ ago(a.created_at) }}</span>
              <span v-if="tab === 'OPEN' && a.status !== 'OPEN'" class="tag tag-idle">{{ doneTag(a) }}</span>
              <span v-else-if="a.hit_count > 1" class="tag" :class="isHigh(a) ? 'tag-danger' : 'tag-warn'">{{ a.hit_count }} 次</span>
            </span>
          </button>
        </div>
        <div class="flex flex-wrap gap-3.5 border-t border-line px-4 py-2.5 text-xs text-ink-3">
          <span><kbd>J</kbd>/<kbd>K</kbd> 上下切换</span>
          <span v-if="canTriage"><kbd>W</kbd> 关注</span>
          <span v-if="canTriage"><kbd>D</kbd> 忽略</span>
          <span><kbd>Enter</kbd> 打开档案</span>
        </div>
      </div>

      <!-- 右：详情 -->
      <div class="card min-w-0">
        <EmptyState
          v-if="!current"
          class="py-16"
          :title="loaded ? '没有需要查看的告警' : '正在加载…'"
          description="新告警会实时出现在左侧列表。"
        />
        <template v-else>
          <div class="border-b border-line px-6 py-5">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2 text-[13px]">
                  <span class="tag" :class="isHigh(current) ? 'tag-solid-danger' : isInfo(current) ? 'tag-info' : 'tag-warn'">{{ LEVEL_CN[levelOf(current)] }}</span>
                  <span class="mono text-ink-3">{{ current.id }}</span>
                  <span class="text-ink-3">· {{ typeLabel(current.alert_type) }}</span>
                  <span v-if="current.status !== 'OPEN'" class="tag tag-idle">{{ doneTag(current) }}<template v-if="current.handled_by"> · {{ current.handled_by }}</template></span>
                </div>
                <h2 class="mt-2 text-lg font-semibold">{{ current.title }}</h2>
                <div class="mt-2 text-[13px] text-ink-3">
                  <b class="num font-medium text-ink-1">{{ current.seat_code || '未知机位' }}</b>
                  <template v-if="current.team_name"> · {{ current.team_name }}</template>
                  <template v-if="current.org_name"> · {{ current.org_name }}</template>
                  · 首次 {{ clockOf(current.created_at) }} · 命中 {{ current.hit_count }} 次
                </div>
              </div>
              <div class="flex gap-2">
                <NButton :disabled="!current.seat_code" @click="viewLive">
                  <template #icon><Video :size="16" /></template>
                  查看实时画面
                </NButton>
                <NButton :disabled="!current.team_id" @click="openDossier">
                  <template #icon><User :size="16" /></template>
                  打开{{ terms.dossier }}
                </NButton>
              </div>
            </div>
          </div>

          <div class="det-body">
            <div class="min-w-0">
              <NvrPlayer
                v-if="current.seat_code"
                :key="current.id"
                :contest-id="contest.currentContestId"
                :seat-id="current.seat_code"
                :team-name="current.team_name"
                :initial-at="current.created_at"
              />
              <div v-if="current.screenshot_url" class="mt-3">
                <a :href="current.screenshot_url" target="_blank" rel="noopener" class="shot group">
                  <img :src="current.screenshot_url" alt="告警时刻截图" class="h-full w-full object-cover" />
                  <span class="absolute bottom-1 left-1.5 flex items-center gap-1 text-[11px] text-white [text-shadow:0_1px_2px_#000]">
                    <ImageIcon :size="11" />{{ clockOf(current.created_at) }}
                  </span>
                </a>
              </div>

              <h3 class="mt-6 mb-3 text-[15px] font-semibold">详情</h3>
              <dl v-if="detailFields.length" class="desc-list grid-cols-[88px_1fr]!">
                <template v-for="[k, v] in detailFields" :key="k">
                  <dt>{{ k }}</dt>
                  <dd class="break-all">{{ v }}</dd>
                </template>
              </dl>
              <div v-else class="text-[13px] text-ink-3">该告警没有附带原始字段</div>

              <template v-if="current.triage_note || current.ignore_reason || current.verdict_reason">
                <h3 class="mt-6 mb-3 text-[15px] font-semibold">研判记录</h3>
                <dl class="desc-list grid-cols-[88px_1fr]!">
                  <template v-if="current.triage_note"><dt>初判备注</dt><dd>{{ current.triage_note }}</dd></template>
                  <template v-if="current.ignore_reason"><dt>忽略原因</dt><dd>{{ current.ignore_reason }}</dd></template>
                  <template v-if="current.verdict_action">
                    <dt>终判结果</dt>
                    <dd>{{ PENALTY_VERDICT_LABELS[current.verdict_action] || current.verdict_action }}<template v-if="current.verdict_by"> · {{ current.verdict_by }}</template></dd>
                  </template>
                  <template v-if="current.verdict_reason"><dt>理由</dt><dd>{{ current.verdict_reason }}</dd></template>
                </dl>
              </template>

              <h3 class="mt-6 mb-3 text-[15px] font-semibold">同队其他事件</h3>
              <div v-if="related.length" class="flex flex-col">
                <button
                  v-for="r in related"
                  :key="r.id"
                  type="button"
                  class="flex items-center gap-3 rounded-md px-2 py-1.5 text-left text-[13px] hover:bg-hover"
                  @click="tab = r.status; select(r.id)"
                >
                  <span class="num w-12 shrink-0 text-ink-3">{{ clockOf(r.created_at).slice(0, 5) }}</span>
                  <span class="size-2 shrink-0 rounded-full" :class="isHigh(r) ? 'bg-danger' : isInfo(r) ? 'bg-brand-500' : 'bg-warn'" />
                  <span class="min-w-0 flex-1 truncate">{{ r.title }}</span>
                  <span v-if="r.status !== 'OPEN'" class="shrink-0 text-xs text-ink-3">{{ doneTag(r) }}</span>
                </button>
              </div>
              <div v-else class="text-[13px] text-ink-3">本场暂无其他事件</div>
            </div>

            <div>
              <div class="judge">
                <h4>初判</h4>
                <p>监考员根据画面和证据判断是否需要继续关注</p>
                <div v-if="canTriage" class="flex flex-col gap-2">
                  <NButton block :disabled="busy || current.status === 'CONFIRMED_CHEAT'" @click="triage('watch')">
                    <template #icon><Eye :size="16" /></template>
                    <span class="flex-1 text-left">标记关注</span><kbd class="ml-auto">W</kbd>
                  </NButton>
                  <NButton block :disabled="busy || current.status === 'CONFIRMED_CHEAT'" @click="triage('dismiss')">
                    <template #icon><XCircle :size="16" /></template>
                    <span class="flex-1 text-left">忽略误报</span><kbd class="ml-auto">D</kbd>
                  </NButton>
                  <NButton block :disabled="!current.seat_code" @click="remind">
                    <template #icon><MessageSquare :size="16" /></template>
                    <span class="flex-1 text-left">提醒选手</span>
                  </NButton>
                </div>
                <div v-else class="text-xs text-ink-3">当前账号没有初判权限</div>
              </div>

              <div class="judge final">
                <h4>
                  终判
                  <NTooltip>
                    <template #trigger><HelpCircle :size="14" class="text-ink-3" /></template>
                    确认违规会影响评奖与比赛资格，仅纪律裁判和赛事主管可操作。
                  </NTooltip>
                </h4>
                <p>当前账号：{{ session.displayName }}（{{ session.roleSummary }}）</p>
                <template v-if="current.status === 'CONFIRMED_CHEAT'">
                  <div class="mb-2 text-[13px] font-medium text-danger-text">
                    已确认违规 · {{ PENALTY_VERDICT_LABELS[current.verdict_action] || current.verdict_action }}
                  </div>
                  <NButton v-if="canRevoke" block @click="revokeReason = ''; showRevoke = true">
                    <template #icon><RotateCcw :size="16" /></template>
                    撤回裁定
                  </NButton>
                </template>
                <NButton v-else-if="canVerdict" block type="error" ghost :disabled="busy" @click="openVerdict">
                  <template #icon><Ban :size="16" /></template>
                  确认违规
                </NButton>
                <NButton v-else-if="canTriage" block :disabled="busy || current.status === 'ACKNOWLEDGED'" @click="triage('watch')">
                  <template #icon><Eye :size="16" /></template>
                  {{ current.status === 'ACKNOWLEDGED' ? '已上报裁判' : '上报裁判（标记关注）' }}
                </NButton>
              </div>

              <div class="alert alert-info mt-4 text-xs">
                <Info :size="14" class="mt-px shrink-0" />
                <span>研判结果会同步到监考中心的机位颜色和{{ terms.dossier }}。</span>
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>

    <!-- 确认违规 -->
    <NModal v-model:show="showVerdict" preset="card" title="确认违规" :style="{ width: '520px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="mb-4 text-[13px] text-ink-3">
        {{ current?.seat_code }} · {{ current?.team_name }}，依据 {{ current?.id }} {{ current?.title }}
      </div>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">处理结果 <span class="text-danger">*</span></span>
          <Segmented
            v-model="verdictType"
            aria-label="处理结果"
            :options="[
              { value: 'warning', label: '警告' },
              { value: 'no_award', label: '取消评奖资格' },
              { value: 'disqualified', label: '取消比赛资格' },
            ]"
          />
          <span class="text-xs text-ink-3">
            {{ verdictType === 'disqualified' ? `取消比赛资格会从正式榜单移除，并永久保留${terms.thisEntry}录像。` : verdictType === 'no_award' ? '保留参赛记录与名次，但不参与评奖。' : '仅记录警告，不影响成绩与评奖。' }}
          </span>
        </div>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">理由 <span class="text-danger">*</span></span>
          <NInput v-model:value="verdictReason" type="textarea" :autosize="{ minRows: 3 }" placeholder="说明违规事实，将展示给赛事主管与申诉复核人员" />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">输入{{ terms.entry }}名以确认</span>
          <NInput v-model:value="verdictConfirm" :placeholder="`输入“${verdictTarget}”`" />
        </label>
      </div>
      <template #footer>
        <div class="flex items-center justify-between gap-3">
          <span class="text-xs text-ink-3">确认后写入比赛日志，可由赛事主管撤回</span>
          <div class="flex gap-2">
            <NButton @click="showVerdict = false">取消</NButton>
            <NButton type="error" :disabled="!verdictReady" :loading="busy" @click="submitVerdict">确认违规</NButton>
          </div>
        </div>
      </template>
    </NModal>

    <!-- 撤回终判 -->
    <NModal v-model:show="showRevoke" preset="card" title="撤回违规裁定" :style="{ width: '460px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="mb-3 text-[13px] text-ink-3">撤回后恢复该{{ terms.entry }}的参赛与评奖资格，告警转为「关注中」。</div>
      <NInput v-model:value="revokeReason" type="textarea" :autosize="{ minRows: 2 }" placeholder="撤回理由（必填，记入操作日志）" />
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showRevoke = false">取消</NButton>
          <NButton type="primary" :disabled="!revokeReason.trim()" :loading="busy" @click="submitRevoke">撤回裁定</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.al-layout { display: grid; grid-template-columns: 400px minmax(0, 1fr); gap: 16px; align-items: start; }
.al-list { max-height: calc(100vh - 290px); min-height: 240px; overflow-y: auto; }
.al-item {
  display: flex; gap: 12px; width: 100%; padding: 12px 16px; border: 0; border-bottom: 1px solid var(--gray-100);
  background: transparent; cursor: pointer; position: relative; text-align: left; color: var(--text-1);
}
.al-item:hover { background: var(--gray-25); }
.al-item.active { background: var(--brand-50); }
.al-item.active::after { content: ""; position: absolute; right: 0; top: 0; bottom: 0; width: 2px; background: var(--brand-500); }
.al-item.done { opacity: 0.6; }
.det-body { padding: 20px 24px; display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 24px; }
.shot { position: relative; display: block; width: 33%; aspect-ratio: 16 / 9; border-radius: 6px; overflow: hidden; background: #0f172a; cursor: zoom-in; }
.judge { border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 16px; }
.judge h4 { margin: 0 0 4px; font-size: 14px; font-weight: 600; display: flex; align-items: center; gap: 6px; }
.judge p { margin: 0 0 12px; font-size: 12px; color: var(--text-3); }
.judge + .judge { margin-top: 12px; }
.judge.final { border-color: var(--danger-border); background: #fffbfa; }

@media (max-width: 1280px) {
  .det-body { grid-template-columns: 1fr; }
}
@media (max-width: 1024px) {
  .al-layout { grid-template-columns: 1fr; }
}
</style>
