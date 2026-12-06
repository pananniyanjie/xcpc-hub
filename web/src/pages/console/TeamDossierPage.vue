<script setup lang="ts">
/**
 * 队伍档案（原型 prototype/console-team.html）
 * 头部：队名、告警标签、队员、机位 / 设备 / 检录 / 排名 / 通过罚时；发消息、锁屏、换座、更多。
 * 页签：概览 / 实时画面 / 行为时间线 / 答题情况 / 设备与网络 / 工单与沟通 / 操作记录，全部来自后端档案与时间线接口。
 */
import { computed, h, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NDropdown, NInput, NModal } from 'naive-ui'
import type { DropdownOption } from 'naive-ui'
import {
  AlertTriangle, Eye, Check, X, Clock, Hand, Flag, Bookmark, Wrench, MessageSquare, Lock, Unlock, ArrowLeftRight,
  MoreHorizontal, Download, Unlink, ChevronRight, Plus, ExternalLink, Video,
} from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useOverviewStore } from '@/app/stores/overview'
import { useVideoDockStore } from '@/app/stores/videoDock'
import { useTerms } from '@/app/i18n/useTerms'
import {
  ALERT_STATUS_LABELS, COMMAND_ACTION_LABELS, COMMAND_RECEIPT_LABELS, JUDGEMENT_LABELS, PENALTY_VERDICT_LABELS, STAGE_LABELS,
  TICKET_CATEGORY_LABELS, TICKET_STATUS_LABELS,
} from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { downloadFile } from '@/app/ui/download'
import StatCard from '@/components/ui/StatCard.vue'
import Segmented from '@/components/ui/Segmented.vue'
import NvrPlayer from '@/components/NvrPlayer.vue'
import BalloonDot from '@/components/BalloonDot.vue'
import CommandWizard, { type CommandTargetDevice } from '@/components/CommandWizard.vue'
import CommandReceipt from '@/components/CommandReceipt.vue'

interface Member { id: string; student_no: string; name: string; gender: string; role: string }
interface ProbDef { id: string; label: string; name: string; rgb: string; color_name: string }
interface ProbCell { problem_id: string; num_judged: number; num_pending: number; solved: boolean; time?: number; first_to_solve?: boolean }
interface Submission { id: string; problem_id: string; problem_label: string; language: string; submit_time: string; contest_time: string; result: string; client_ip: string }
interface AlertRow {
  id: string; severity: string; alert_type: string; title: string; detail: Record<string, any> | null; screenshot_url: string
  hit_count: number; status: string; handled_by: string; triage_note: string; ignore_reason: string; verdict_action: string; verdict_reason: string; created_at: string
}
interface TicketRow { id: string; category: string; message: string; status: string; assignee: string; accepted_at: string; resolved_at: string; resolution: string; created_at: string }
interface CommandRow { command_id: string; action: string; params: Record<string, any> | null; issued_by: string; status: string; message: string; created_at: string }
interface NoteRow { id: string; offset_sec: number; content: string; created_by: string; created_at: string }
interface OpRow { id: string; actor_name: string; actor_roles: string; action: string; detail: string; risk_level: string; created_at: string }
interface Dossier {
  team: {
    id: string; name: string; icpc_id: string; org_name: string; department_name: string; class_name: string; coach_name: string
    checkin_stage: string; checked_in_at: string; oj_username: string; participation_way: string; is_star: boolean; is_girl_team: boolean
    is_freshman: boolean; disqualified: boolean; verdict_status: string; verdict_reason: string; open_high_alerts: number
  }
  seat: { seat_id: string; seat_code: string; room_id: string; room_name: string }
  score: { rank: number; num_solved: number; total_time: number; problems: ProbCell[] | null; team_count: number; frozen: boolean }
  problems: ProbDef[]
  members: Member[] | null
  submissions: Submission[] | null
  device: { client_id: string; name: string; ip_addr: string; version: string; status: string; telemetry: Record<string, any> | null; last_seen_at: string; online?: boolean } | null
  commands: CommandRow[]
  alerts: AlertRow[] | null
  tickets: TicketRow[] | null
  notes: NoteRow[]
  operations: OpRow[] | null
  server_time: string
}
interface TimelineEvent { id: string; kind: string; time: string; offset_sec: number; tone: string; title: string; subtitle: string; [k: string]: any }
interface RecWindow { id: string; from_time: string; to_time: string; from_offset_sec: number; to_offset_sec: number; status: string; keep_forever?: boolean; expires_at?: string }

const route = useRoute()
const router = useRouter()
const toast = useToast()
const contest = useContestStore()
const session = useSessionStore()
const realtime = useRealtimeStore()
const overview = useOverviewStore()
const dock = useVideoDockStore()
const { isIndividual, terms } = useTerms()

const cid = computed(() => contest.currentContestId)
const teamId = computed(() => String(route.params.id || ''))
const canCommand = computed(() => session.hasPerm('device.command.basic'))
const canSwap = computed(() => session.hasPerm('seat.swap'))
const canTriage = computed(() => session.hasPerm('alert.triage'))
const canVerdict = computed(() => session.hasPerm('alert.verdict'))
const canExportVideo = computed(() => session.hasPerm('dossier.video'))
const canDeleteVideo = computed(() => session.hasPerm('contest.edit'))

/* ---------------- 数据 ---------------- */
const d = ref<Dossier | null>(null)
const events = ref<TimelineEvent[]>([])
const recWindows = ref<RecWindow[]>([])
const devDetail = ref<{ latest_version: string; device: { outdated: boolean; policy_state: string; policy_version: number; expected_policy_version: number } } | null>(null)
const loadError = ref('')
const syncedAt = ref('')

const base = computed(() => `/api/v1/contests/${encodeURIComponent(cid.value)}/teams/${encodeURIComponent(teamId.value)}`)
async function load() {
  if (!cid.value || !teamId.value) return
  try {
    const [dRes, tRes] = await Promise.all([
      api.get<Dossier>(`${base.value}/dossier`),
      api.get<{ events: TimelineEvent[] | null; recording_windows: RecWindow[] | null }>(`${base.value}/timeline`).catch(() => null),
    ])
    d.value = dRes
    events.value = tRes?.events || []
    recWindows.value = tRes?.recording_windows || []
    loadError.value = ''
    syncedAt.value = clock(dRes.server_time || new Date().toISOString())
    if (!dRes.device?.client_id) devDetail.value = null
    else if (session.hasPerm('device.view')) {
      api.get<any>(`/api/v1/contests/${encodeURIComponent(cid.value)}/devices/${encodeURIComponent(dRes.device.client_id)}`)
        .then((r) => (devDetail.value = r))
        .catch(() => (devDetail.value = null))
    }
  } catch (err: any) {
    loadError.value = err?.message || '档案加载失败'
  }
}
let reloadTimer: ReturnType<typeof setTimeout> | null = null
function scheduleLoad(ms = 600) {
  if (reloadTimer) clearTimeout(reloadTimer)
  reloadTimer = setTimeout(load, ms)
}

/* ---------------- 派生 ---------------- */
const team = computed(() => d.value?.team)
const seat = computed(() => d.value?.seat)
const members = computed(() => d.value?.members || [])
const alerts = computed(() => d.value?.alerts || [])
const tickets = computed(() => d.value?.tickets || [])
const subs = computed(() => d.value?.submissions || [])
const device = computed(() => d.value?.device || null)
const tele = computed(() => device.value?.telemetry || {})
const nowMs = computed(() => contest.calibratedNowMs)
const deviceOnline = computed(() => {
  const dv = device.value
  if (!dv) return false
  if (typeof dv.online === 'boolean') return dv.online
  if (dv.status !== 'online') return false
  const t = Date.parse(dv.last_seen_at)
  return Number.isNaN(t) || nowMs.value - t < 15_000
})
const openHigh = computed(() => alerts.value.filter((a) => a.status === 'OPEN' && isHigh(a)).length)
const isHigh = (a: { severity: string }) => a.severity === 'CRITICAL' || a.severity === 'HIGH'
const avatarText = computed(() => (team.value?.org_name || team.value?.name || '队').replace(/大学|学院|学校/g, '').slice(0, 2))
const groupTags = computed(() => {
  const t = team.value
  if (!t) return []
  const list: { text: string; cls: string }[] = []
  if (t.verdict_status === 'disqualified') list.push({ text: '已取消比赛资格', cls: 'tag-danger' })
  else if (t.verdict_status && t.verdict_status !== 'normal' && t.verdict_status !== 'revoked') list.push({ text: PENALTY_VERDICT_LABELS[t.verdict_status] || t.verdict_status, cls: 'tag-warn' })
  list.push({ text: t.is_star ? terms.value.starTag : terms.value.formalTag, cls: '' })
  if (t.is_girl_team) list.push({ text: terms.value.girlTag, cls: 'tag-info' })
  if (t.is_freshman) list.push({ text: terms.value.freshmanTag, cls: 'tag-info' })
  if (t.participation_way === 'online') list.push({ text: '线上参赛', cls: 'tag-info' })
  return list
})
const subLine = computed(() => {
  const t = team.value
  if (!t) return ''
  return [t.org_name, t.icpc_id ? `${terms.value.entryName}编号 ${t.icpc_id}` : '', t.coach_name ? `教练 ${t.coach_name}` : ''].filter(Boolean).join(' · ')
})

/* ---------------- 页签 ---------------- */
type TabKey = 'overview' | 'live' | 'timeline' | 'answers' | 'device' | 'tickets' | 'audit'
const TAB_KEYS: TabKey[] = ['overview', 'live', 'timeline', 'answers', 'device', 'tickets', 'audit']
const qTab = typeof route.query.tab === 'string' && (TAB_KEYS as string[]).includes(route.query.tab) ? (route.query.tab as TabKey) : ''
const tab = ref<TabKey>(qTab || 'overview')
let tabDecided = !!qTab
watch(d, (v) => {
  if (!tabDecided && v) {
    tabDecided = true
    if ((v.team.open_high_alerts || 0) > 0) tab.value = 'timeline'
  }
})
watch(tab, (v) => router.replace({ query: { ...route.query, tab: v } }))
const commLog = computed(() => {
  const list: { key: string; time: string; tone: string; title: string; meta: string; cmdId?: string }[] = []
  tickets.value.forEach((t) => {
    const took = t.resolved_at && t.accepted_at ? Math.max(1, Math.round((Date.parse(t.resolved_at) - Date.parse(t.created_at)) / 60000)) : 0
    list.push({
      key: `tk:${t.id}`,
      time: t.created_at,
      tone: t.status === 'RESOLVED' ? 'ok' : 'warn',
      title: `工单：${t.message || TICKET_CATEGORY_LABELS[t.category] || '求助'} · ${TICKET_STATUS_LABELS[t.status] || t.status}`,
      meta: [t.assignee ? `处理人 ${t.assignee}` : '尚未接单', took ? `用时 ${took} 分钟` : '', t.resolution].filter(Boolean).join(' · '),
    })
  })
  ;(d.value?.commands || []).forEach((c) => {
    const p = c.params || {}
    const content = c.action === 'SEND_MESSAGE' ? `：“${p.content || p.message || ''}”` : c.action === 'LOCK_SCREEN' && p.reason ? `：“${p.reason}”` : ''
    list.push({
      key: `cmd:${c.command_id}`,
      time: c.created_at,
      tone: c.status === 'FAILED' ? 'danger' : c.status === 'EXECUTED' ? 'info' : '',
      title: `${c.issued_by} ${COMMAND_ACTION_LABELS[c.action] || '下发指令'}${content}`,
      meta: [COMMAND_RECEIPT_LABELS[c.status] || c.status, c.message].filter(Boolean).join(' · '),
      cmdId: c.command_id,
    })
  })
  return list.sort((a, b) => b.time.localeCompare(a.time))
})
const tabs = computed(() => [
  { key: 'overview' as TabKey, label: '概览' },
  { key: 'live' as TabKey, label: '实时画面' },
  { key: 'timeline' as TabKey, label: '行为时间线', count: events.value.length },
  { key: 'answers' as TabKey, label: '答题情况' },
  { key: 'device' as TabKey, label: '设备与网络' },
  { key: 'tickets' as TabKey, label: '工单与沟通', count: commLog.value.length },
  { key: 'audit' as TabKey, label: '操作记录' },
])

/* ---------------- 时间 ---------------- */
function clock(iso?: string) {
  const t = iso ? Date.parse(iso) : NaN
  if (Number.isNaN(t)) return '—'
  const x = new Date(t)
  return [x.getHours(), x.getMinutes(), x.getSeconds()].map((v) => String(v).padStart(2, '0')).join(':')
}
const hms = (sec: number) => {
  const s = Math.max(0, Math.round(sec))
  return [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map((v) => String(v).padStart(2, '0')).join(':')
}
/** 比赛相对时间：赛前显示“赛前 HH:MM” */
const relText = (offset: number) => (offset < 0 ? `赛前 ${hms(-offset).slice(0, 5)}` : hms(offset))

/* ---------------- 事件录像：导出 / 延长 / 停止 / 删除（06 §5.3） ---------------- */
const recBusy = ref('')
const recDate = (iso?: string) => (iso ? new Date(iso).toLocaleDateString('zh-CN') : '')
async function exportRec(w: RecWindow) {
  recBusy.value = w.id
  try {
    await downloadFile(`${base.value}/recordings/${encodeURIComponent(w.id)}/export`, `录像-${seat.value?.seat_code || ''}-${team.value?.name || teamId.value}.zip`)
  } catch (e: any) {
    toast.error(e?.message || '导出失败')
  } finally {
    recBusy.value = ''
  }
}
async function recAction(w: RecWindow, action: 'extend' | 'stop') {
  recBusy.value = w.id
  try {
    await api.post(`${base.value}/recordings/${encodeURIComponent(w.id)}`, action === 'extend' ? { action, extend_minutes: 10 } : { action })
    toast.ok(action === 'extend' ? '已继续录制 10 分钟' : '已停止录制')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  } finally {
    recBusy.value = ''
  }
}
const delRec = ref<RecWindow | null>(null)
const delReason = ref('')
async function submitDelRec() {
  if (!delRec.value) return
  if (!delReason.value.trim()) return toast.warn('请填写删除理由')
  recBusy.value = delRec.value.id
  try {
    await api.del(`${base.value}/recordings/${encodeURIComponent(delRec.value.id)}`, { body: JSON.stringify({ reason: delReason.value.trim() }) })
    toast.ok('录像已删除')
    delRec.value = null
    delReason.value = ''
    await load()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  } finally {
    recBusy.value = ''
  }
}
function relSec(contestTime: string) {
  const s = (contestTime || '').trim()
  if (!s) return 0
  const neg = s.startsWith('-')
  const parts = s.replace('-', '').split(':').map(Number)
  const v = parts.length === 3 ? parts[0] * 3600 + parts[1] * 60 + parts[2] : Number(s) || 0
  return neg ? -v : v
}
function ago(iso?: string) {
  const t = iso ? Date.parse(iso) : NaN
  if (Number.isNaN(t)) return '—'
  const s = Math.max(0, Math.floor((nowMs.value - t) / 1000))
  if (s < 60) return `${s} 秒前`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  return `${Math.floor(s / 3600)} 小时前`
}

/* ---------------- 行为时间线 ---------------- */
type EvFilter = 'all' | 'alert' | 'submission' | 'ticket' | 'other'
const evFilter = ref<EvFilter>('all')
const kindGroup = (k: string): EvFilter => (k === 'alert' || k === 'submission' || k === 'ticket' ? k : 'other')
const evCounts = computed(() => {
  const c: Record<EvFilter, number> = { all: events.value.length, alert: 0, submission: 0, ticket: 0, other: 0 }
  events.value.forEach((e) => c[kindGroup(e.kind)]++)
  return c
})
const EV_FILTERS: { key: EvFilter; label: string }[] = [
  { key: 'all', label: '全部' },
  { key: 'alert', label: '告警' },
  { key: 'submission', label: '提交' },
  { key: 'ticket', label: '工单' },
  { key: 'other', label: '检录与操作' },
]
const shownEvents = computed(() => (evFilter.value === 'all' ? events.value : events.value.filter((e) => kindGroup(e.kind) === evFilter.value)))
const activeEv = ref('')
const tlPlayer = ref<{ seekToIso: (iso: string, leadSec?: number) => void } | null>(null)
/** 点击时间线事件：展开详情，并把左侧画面定位到该时刻（有录像则回放，否则播放器内提示无录像） */
function onEventClick(e: TimelineEvent) {
  const opening = activeEv.value !== e.id
  activeEv.value = opening ? e.id : ''
  if (opening && e.time) tlPlayer.value?.seekToIso(e.time)
}
watch(events, (list) => {
  if (!activeEv.value) {
    const first = list.find((e) => e.kind === 'alert' && e.status === 'OPEN' && e.tone === 'danger')
    if (first) activeEv.value = first.id
  }
})
function evIcon(e: TimelineEvent): { icon: Component; bg: string; fg: string } {
  if (e.kind === 'alert') return e.tone === 'danger'
    ? { icon: AlertTriangle, bg: 'var(--danger-bg)', fg: 'var(--danger)' }
    : { icon: Eye, bg: 'var(--warn-bg)', fg: 'var(--warn)' }
  if (e.kind === 'submission') {
    if (e.result === 'AC') return { icon: Check, bg: 'var(--ok-bg)', fg: 'var(--ok)' }
    if (!e.result || e.result === 'PENDING') return { icon: Clock, bg: 'var(--warn-bg)', fg: 'var(--warn)' }
    return { icon: X, bg: 'var(--gray-100)', fg: 'var(--text-3)' }
  }
  if (e.kind === 'ticket') return { icon: Hand, bg: '#fef0c7', fg: '#b54708' }
  if (e.kind === 'checkin') return { icon: Flag, bg: 'var(--brand-50)', fg: 'var(--brand-600)' }
  if (e.kind === 'note') return { icon: Bookmark, bg: 'var(--brand-50)', fg: 'var(--brand-600)' }
  return { icon: Wrench, bg: '#f4ebff', fg: '#6941c6' }
}
function evTitle(e: TimelineEvent) {
  if (e.kind === 'submission') {
    const p = e.problem_label || ''
    return `${p} 题 · ${JUDGEMENT_LABELS[e.result] || (e.result ? '未通过' : '评测中')}`
  }
  return e.title
}
function evMeta(e: TimelineEvent) {
  if (e.kind === 'alert') return [e.subtitle, ALERT_STATUS_LABELS[e.status] || ''].filter(Boolean).join(' · ')
  if (e.kind === 'ticket') return TICKET_STATUS_LABELS[e.status] || e.subtitle
  return e.subtitle
}
const alertById = computed(() => new Map(alerts.value.map((a) => [a.id, a])))
const inRecording = (e: TimelineEvent) => recWindows.value.some((w) => e.offset_sec >= w.from_offset_sec && (!w.to_time || e.offset_sec <= w.to_offset_sec))
const DETAIL_LABELS: Record<string, string> = {
  process: '进程', process_name: '进程', exe: '进程', url: '访问地址', domain: '访问地址', host: '访问地址', device: '设备', drive: '设备',
  count: '次数', switches: '切换次数', window: '窗口', title: '窗口', rule: '规则', action: '处理',
}
const detailRows = (a?: AlertRow) =>
  Object.entries(a?.detail || {})
    .filter(([, v]) => v !== null && v !== '' && typeof v !== 'object')
    .slice(0, 6)
    .map(([k, v]) => ({ k: DETAIL_LABELS[k] || k, v: String(v) }))

/* 初判 / 违规 */
const alertBase = (id: string) => `/api/v1/contests/${encodeURIComponent(cid.value)}/proctor/alerts/${encodeURIComponent(id)}`
const busy = ref(false)
async function triage(a: AlertRow, action: 'watch' | 'dismiss') {
  if (busy.value) return
  busy.value = true
  const prevStatus = a.status
  try {
    await api.post(`${alertBase(a.id)}/triage`, action === 'watch' ? { action: 'watch' } : { action: 'dismiss', ignore_reason: '误报' })
    toast.ok(action === 'watch' ? '已标记持续关注' : '已忽略为误报', async () => {
      try {
        await api.post(`${alertBase(a.id)}/undo`, { restore_status: prevStatus })
        toast.info(prevStatus === 'ACKNOWLEDGED' ? '已撤回，告警回到关注中' : '已撤回，告警回到待研判')
      } catch (err: any) {
        toast.error(err?.message || '撤回失败')
      }
      load()
      overview.scheduleReload(300)
    })
    overview.scheduleReload(300)
    load()
  } catch (err: any) {
    toast.error(err?.message || '操作失败，请重试')
  } finally {
    busy.value = false
  }
}
const showVerdict = ref(false)
const verdictAlert = ref<AlertRow | null>(null)
const verdictType = ref<'warning' | 'no_award' | 'disqualified'>('no_award')
const verdictReason = ref('')
const verdictName = ref('')
const VERDICTS = [
  { value: 'warning' as const, title: '警告', desc: '保留成绩，记录在案' },
  { value: 'no_award' as const, title: '取消评奖资格', desc: '可继续比赛，不参与评奖与证书' },
  { value: 'disqualified' as const, title: '取消比赛资格', desc: `成绩从正式榜单移除，并永久保留${terms.value.thisEntry}录像` },
]
function openVerdict(a: AlertRow) {
  verdictAlert.value = a
  verdictType.value = 'no_award'
  verdictReason.value = ''
  verdictName.value = ''
  showVerdict.value = true
}
const verdictReady = computed(() => verdictReason.value.trim().length > 0 && verdictName.value.trim() === (team.value?.name || ''))
async function submitVerdict() {
  const a = verdictAlert.value
  if (!a || !verdictReady.value || busy.value) return
  busy.value = true
  try {
    await api.post(`${alertBase(a.id)}/verdict`, { penalty: verdictType.value, reason: verdictReason.value.trim() })
    toast.ok(`已确认违规：${PENALTY_VERDICT_LABELS[verdictType.value]}`)
    showVerdict.value = false
    overview.scheduleReload(300)
    load()
  } catch (err: any) {
    toast.error(err?.message || '提交失败，请重试')
  } finally {
    busy.value = false
  }
}

/* 标记 */
const showNote = ref(false)
const noteText = ref('')
const noteSaving = ref(false)
const contestOffsetNow = computed(() => {
  const st = Date.parse(contest.currentContest?.start_time || '')
  return Number.isNaN(st) ? 0 : Math.round((nowMs.value - st) / 1000)
})
async function saveNote() {
  const content = noteText.value.trim()
  if (!content) return
  noteSaving.value = true
  try {
    await api.post(`${base.value}/notes`, { content, offset_sec: Math.max(0, contestOffsetNow.value) })
    toast.ok('已添加标记')
    showNote.value = false
    noteText.value = ''
    load()
  } catch (err: any) {
    toast.error(err?.message || '保存失败，请重试')
  } finally {
    noteSaving.value = false
  }
}

/* ---------------- 答题情况 ---------------- */
const cells = computed(() => {
  const byId = new Map((d.value?.score.problems || []).map((c) => [c.problem_id, c]))
  return (d.value?.problems || []).map((p) => {
    const c = byId.get(p.id)
    const attempts = subs.value.filter((s) => s.problem_id === p.id && s.result !== 'CE').length
    let st: 'ac' | 'wa' | 'pend' | 'none' = 'none'
    let text = '未提交'
    if (c?.solved) {
      st = 'ac'
      text = `${hms((c.time || 0) * 60).slice(0, 5)}${c.num_judged > 1 ? ` · ${c.num_judged} 次` : ''}`
    } else if (c?.num_pending) {
      st = 'pend'
      text = '评测中'
    } else if (c?.num_judged || attempts) {
      st = 'wa'
      text = `${c?.num_judged || attempts} 次未通过`
    }
    return { p, st, fb: !!c?.first_to_solve, text }
  })
})
const pickedProb = ref('')
watch(cells, (list) => {
  if (!pickedProb.value || !list.some((c) => c.p.id === pickedProb.value)) {
    pickedProb.value = (list.find((c) => c.st === 'wa') || list.find((c) => c.st !== 'none') || list[0])?.p.id || ''
  }
})
const pickedLabel = computed(() => d.value?.problems.find((p) => p.id === pickedProb.value)?.label || '')
const pickedSubs = computed(() => subs.value.filter((s) => s.problem_id === pickedProb.value).sort((a, b) => b.submit_time.localeCompare(a.submit_time)))
const acRate = computed(() => {
  const judged = subs.value.filter((s) => s.result && s.result !== 'PENDING' && s.result !== 'CE')
  return judged.length ? Math.round((judged.filter((s) => s.result === 'AC').length / judged.length) * 100) : 0
})
const firstBloods = computed(() => cells.value.filter((c) => c.fb).map((c) => c.p.label))
const resultTone = (r: string) => (r === 'AC' ? 'ok' : !r || r === 'PENDING' ? 'warn' : 'danger')

/* ---------------- 概览 ---------------- */
const attention = computed(() => {
  const list: { key: string; cls: string; icon: Component; title: string; sub: string; action?: () => void; actionText?: string }[] = []
  alerts.value
    .filter((a) => a.status === 'OPEN' || a.status === 'ACKNOWLEDGED')
    .forEach((a) =>
      list.push({
        key: a.id,
        cls: isHigh(a) && a.status === 'OPEN' ? 'fail' : 'warn',
        icon: isHigh(a) ? AlertTriangle : Eye,
        title: `${a.title}${a.hit_count > 1 ? ` · 命中 ${a.hit_count} 次` : ''}`,
        sub: `${clock(a.created_at)} · ${ALERT_STATUS_LABELS[a.status] || a.status}${a.handled_by ? ` · ${a.handled_by}` : ''}`,
        action: () => {
          tab.value = 'timeline'
          evFilter.value = 'all'
          activeEv.value = a.id
        },
        actionText: a.status === 'OPEN' ? '去研判' : '查看',
      }),
    )
  tickets.value
    .filter((t) => t.status !== 'RESOLVED')
    .forEach((t) =>
      list.push({
        key: t.id,
        cls: 'warn',
        icon: Hand,
        title: `求助：${t.message || TICKET_CATEGORY_LABELS[t.category] || '其他'}`,
        sub: `${clock(t.created_at)} · ${TICKET_STATUS_LABELS[t.status] || t.status}${t.assignee ? ` · ${t.assignee}` : ''}`,
        action: () => router.push({ path: '/console/tickets', query: { id: t.id } }),
        actionText: '处理',
      }),
    )
  const t = team.value
  if (t) {
    const done = !!t.checked_in_at
    list.push({
      key: 'checkin',
      cls: done ? 'done' : 'todo',
      icon: done ? Check : Clock,
      title: done ? '检录已完成' : `检录进行中 · ${STAGE_LABELS[t.checkin_stage] || t.checkin_stage || '未开始'}`,
      sub: done ? `${clock(t.checked_in_at)} 身份核验通过` : '选手登录考试机后自动推进',
    })
  }
  return list
})

/* ---------------- 设备与网络 ---------------- */
const POLICY_TEXT: Record<string, { text: string; cls: string }> = {
  applied: { text: '已生效', cls: 'tag-ok' },
  stale: { text: '版本落后', cls: 'tag-warn' },
  off: { text: '未启用防护', cls: 'tag-danger' },
  unknown: { text: '未上报', cls: 'tag-idle' },
}

/* ---------------- 指令 ---------------- */
const lastCommandId = ref('')
const showReceipt = ref(false)
const receiptId = ref('')
async function dispatch(action: string, params: Record<string, unknown>, label: string, undo?: () => void) {
  const dv = device.value
  if (!dv?.client_id) {
    toast.warn(`${terms.value.thisEntry}机位还没有绑定考试机`)
    return false
  }
  try {
    const res = await api.post<{ command_id: string; queued_count: number }>('/api/v1/devices/commands', {
      contest_id: cid.value, action, device_ids: [dv.client_id], queue_offline: true, params,
    })
    lastCommandId.value = res.command_id || ''
    toast.ok(`已${label}${res.queued_count ? '（设备离线，上线后补发）' : ''}`, undo)
    scheduleLoad(1500)
    return true
  } catch (err: any) {
    toast.error(err?.message || '指令下发失败，请重试')
    return false
  }
}
const showMsg = ref(false)
const msgText = ref('')
const msgLevel = ref<'info' | 'warn' | 'urgent'>('info')
const sending = ref(false)
const QUICK = ['请关闭与比赛无关的程序', '监考员马上到你身边', '请保持安静', '请勿使用手机等电子设备']
function openMsg() {
  msgText.value = ''
  msgLevel.value = 'info'
  showMsg.value = true
}
async function sendMsg() {
  const content = msgText.value.trim()
  if (!content) return
  sending.value = true
  const ok = await dispatch('SEND_MESSAGE', { title: '监考通知', content, message: content, level: msgLevel.value }, '发送消息')
  sending.value = false
  if (ok) showMsg.value = false
}
const showLock = ref(false)
const lockReason = ref('监考员正在核实情况，请稍候')
async function submitLock() {
  sending.value = true
  const ok = await dispatch('LOCK_SCREEN', { reason: lockReason.value.trim() || '监考员正在核实情况，请稍候' }, '锁屏', () => {
    dispatch('UNLOCK_SCREEN', {}, '解除锁屏')
  })
  sending.value = false
  if (ok) showLock.value = false
}
const showWizard = ref(false)
const wizardPreset = ref<string | undefined>()
const wizardTargets = computed<CommandTargetDevice[]>(() =>
  device.value?.client_id
    ? [{ id: device.value.client_id, seat_id: seat.value?.seat_code, name: team.value?.name, device_type: 'exam', online: deviceOnline.value, room_name: seat.value?.room_name, room_id: seat.value?.room_id }]
    : [],
)
function openWizard(preset?: string) {
  if (!wizardTargets.value.length) return toast.warn(`${terms.value.thisEntry}机位还没有绑定考试机`)
  wizardPreset.value = preset
  showWizard.value = true
}
function goSwap() {
  const s = seat.value
  if (!s?.seat_code) return toast.warn(`该${terms.value.entryName}还没有分配机位`)
  router.push({ path: '/console/proctor', query: { room: s.room_id, seat: s.seat_code, swap: '1' } })
}
function exportPdf() {
  downloadFile(`${base.value}/dossier.pdf`, `${team.value?.name || teamId.value}-档案.pdf`)
}
const moreOptions = computed<DropdownOption[]>(() => {
  const icon = (c: Component) => () => h(c, { size: 15 })
  const opts: DropdownOption[] = []
  if (canCommand.value && device.value?.client_id) {
    opts.push({ key: 'unlock', label: '解除锁屏', icon: icon(Unlock) })
  }
  opts.push({ key: 'pdf', label: '导出档案', icon: icon(Download) })
  if (session.hasPerm('device.command.danger') && device.value?.client_id) {
    opts.push({ type: 'divider', key: 'd1' }, { key: 'unbind', label: '解绑设备…', icon: icon(Unlink), props: { style: 'color: var(--danger)' } })
  }
  return opts
})
function onMore(key: string) {
  if (key === 'unlock') dispatch('UNLOCK_SCREEN', {}, '解除锁屏')
  else if (key === 'unbind') openWizard('UNBIND_AND_LOCK')
  else if (key === 'pdf') exportPdf()
}
function openLive() {
  const s = seat.value
  if (!s?.seat_code) return toast.warn(`${terms.value.thisEntry}还没有分配机位`)
  dock.openSeat({ seatId: s.seat_code, roomId: s.room_id, teamId: teamId.value, teamName: team.value?.name, orgName: team.value?.org_name, severity: openHigh.value ? 'danger' : 'normal' })
}

/* ---------------- 生命周期 ---------------- */
const offs: (() => void)[] = []
let timer: ReturnType<typeof setInterval> | null = null
watch([cid, teamId], () => {
  d.value = null
  events.value = []
  activeEv.value = ''
  load()
}, { immediate: true })
onMounted(() => {
  offs.push(
    realtime.on('alert', () => scheduleLoad()),
    realtime.on('ticket', () => scheduleLoad()),
    realtime.on('device', () => scheduleLoad(2000)),
  )
  timer = setInterval(load, 20000)
})
onBeforeUnmount(() => {
  offs.forEach((f) => f())
  if (timer) clearInterval(timer)
  if (reloadTimer) clearTimeout(reloadTimer)
})
</script>

<template>
  <div>
    <div class="mb-3 flex items-center gap-1 text-[13px] text-ink-3">
      <RouterLink to="/console/teams" class="text-ink-3 hover:text-ink-1">{{ terms.teamsNav }}</RouterLink>
      <ChevronRight :size="14" />
      <span>{{ terms.dossier }}</span>
    </div>

    <div v-if="loadError && !d" class="card px-6 py-12 text-center">
      <div class="text-[15px] font-medium">{{ loadError }}</div>
      <div class="mt-3 flex justify-center gap-2">
        <NButton @click="load">重试</NButton>
        <NButton quaternary @click="router.push('/console/teams')">返回列表</NButton>
      </div>
    </div>
    <div v-else-if="!d" class="card px-6 py-12 text-center text-[13px] text-ink-3">正在加载档案…</div>

    <template v-else>
      <!-- 头部 -->
      <div class="card head-card">
        <div class="dossier-head">
          <div class="min-w-0">
            <div class="dh-title">
              <span class="avatar avatar-lg">{{ avatarText }}</span>
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <h1>{{ team!.name }}</h1>
                  <button v-if="openHigh" type="button" class="tag tag-danger cursor-pointer" @click="tab = 'timeline'; evFilter = 'alert'">
                    <AlertTriangle :size="12" />{{ openHigh }} 条高危待研判
                  </button>
                  <span v-for="g in groupTags" :key="g.text" class="tag" :class="g.cls">{{ g.text }}</span>
                </div>
                <div class="dh-sub">{{ subLine || '—' }}</div>
              </div>
            </div>
            <div v-if="!isIndividual && members.length" class="members">
              <div v-for="m in members" :key="m.id" class="member">
                <span class="avatar">{{ m.name.slice(0, 1) }}</span>
                <div>{{ m.name }}<small>{{ m.student_no || (m.role === 'coach' ? '教练' : '') }}</small></div>
              </div>
            </div>
            <div class="dh-facts">
              <div class="fact">
                <div class="k">机位</div>
                <div class="v">
                  <template v-if="seat?.seat_code"><span class="num">{{ seat.seat_code }}</span><span class="text-[13px] font-normal text-ink-3">{{ seat.room_name }}</span></template>
                  <span v-else class="text-ink-3">未分配</span>
                </div>
              </div>
              <div class="fact">
                <div class="k">设备</div>
                <div class="v">
                  <template v-if="device">
                    <span class="status" :class="{ ok: deviceOnline }">{{ deviceOnline ? '在线' : '离线' }}</span>
                    <span class="mono truncate text-xs font-normal text-ink-3">{{ device.name || device.client_id }}</span>
                  </template>
                  <span v-else class="text-ink-3">未绑定</span>
                </div>
              </div>
              <div class="fact">
                <div class="k">检录</div>
                <div class="v">{{ team!.checked_in_at ? '已完成' : STAGE_LABELS[team!.checkin_stage] || team!.checkin_stage || '未开始' }}</div>
              </div>
              <div class="fact">
                <div class="k">{{ d.score.frozen ? '当前排名（含封榜期，仅工作人员可见）' : '当前排名' }}</div>
                <div class="v num">
                  <template v-if="d.score.rank">#{{ d.score.rank }} <span class="text-xs font-normal text-ink-3">/ {{ d.score.team_count }}</span></template>
                  <span v-else class="text-ink-3">—</span>
                </div>
              </div>
              <div class="fact">
                <div class="k">通过 / 罚时</div>
                <div class="v num">{{ d.score.num_solved }} 题 <span class="text-ink-3">·</span> {{ d.score.total_time }}</div>
              </div>
            </div>
          </div>
          <div class="dh-actions">
            <div class="flex flex-wrap justify-end gap-2">
              <template v-if="canCommand">
                <NButton :disabled="!device" @click="openMsg"><template #icon><MessageSquare :size="15" /></template>发消息</NButton>
                <NButton :disabled="!device" @click="showLock = true"><template #icon><Lock :size="15" /></template>锁屏</NButton>
              </template>
              <NButton v-if="canSwap" :disabled="!seat?.seat_code" @click="goSwap"><template #icon><ArrowLeftRight :size="15" /></template>换座</NButton>
              <NDropdown trigger="click" placement="bottom-end" :options="moreOptions" @select="onMore">
                <NButton aria-label="更多操作"><template #icon><MoreHorizontal :size="15" /></template></NButton>
              </NDropdown>
            </div>
            <div class="flex items-center gap-2 text-xs text-ink-3">
              <button v-if="lastCommandId" type="button" class="link-btn" @click="receiptId = lastCommandId; showReceipt = true">最近指令回执</button>
              <span>最近同步 {{ syncedAt }}</span>
            </div>
          </div>
        </div>
        <div class="tabs" role="tablist">
          <button
            v-for="t in tabs"
            :key="t.key"
            type="button"
            role="tab"
            class="tab"
            :class="{ active: tab === t.key }"
            :aria-selected="tab === t.key"
            @click="tab = t.key"
          >
            {{ t.label }}<span v-if="t.count" class="count">{{ t.count }}</span>
          </button>
        </div>
      </div>

      <!-- 概览 -->
      <div v-if="tab === 'overview'" class="ov-grid mt-4">
        <div class="card">
          <div class="card-header"><h3>需要关注</h3></div>
          <div class="px-5">
            <div v-for="it in attention" :key="it.key" class="ci">
              <span class="ci-icon" :class="it.cls"><component :is="it.icon" :size="13" /></span>
              <div class="min-w-0 flex-1">{{ it.title }}<small>{{ it.sub }}</small></div>
              <NButton v-if="it.action" size="small" :type="it.cls === 'fail' ? 'primary' : 'default'" @click="it.action">{{ it.actionText }}</NButton>
            </div>
          </div>
          <div v-if="team!.verdict_status && team!.verdict_status !== 'normal'" class="alert alert-warn mx-5 mb-4">
            <span><strong>{{ PENALTY_VERDICT_LABELS[team!.verdict_status] || team!.verdict_status }}</strong>{{ team!.verdict_reason ? `：${team!.verdict_reason}` : '' }}</span>
          </div>
        </div>
        <div class="flex flex-col gap-4">
          <div class="card p-5">
            <h3 class="section-title">基本信息</h3>
            <dl class="desc-list">
              <dt>{{ terms.entryName }}编号</dt><dd class="mono">{{ team!.icpc_id || '—' }}</dd>
              <dt>参赛方式</dt><dd>{{ team!.participation_way === 'online' ? '线上' : '现场' }}</dd>
              <dt>组别</dt><dd>{{ groupTags.map((g) => g.text).join('、') }}</dd>
              <template v-if="team!.department_name || team!.class_name"><dt>院系 / 班级</dt><dd>{{ [team!.department_name, team!.class_name].filter(Boolean).join(' · ') }}</dd></template>
              <dt>评测账号</dt><dd class="mono">{{ team!.oj_username || '—' }}</dd>
              <dt>检录时间</dt><dd>{{ team!.checked_in_at ? new Date(team!.checked_in_at).toLocaleString('zh-CN', { hour12: false }) : '—' }}</dd>
            </dl>
          </div>
          <div class="card">
            <div class="card-header">
              <h3>标记 <span class="text-xs font-normal text-ink-3">{{ d.notes.length }}</span></h3>
              <NButton v-if="canTriage" size="small" @click="showNote = true"><template #icon><Plus :size="14" /></template>添加标记</NButton>
            </div>
            <div v-if="!d.notes.length" class="px-5 py-6 text-center text-[13px] text-ink-3">还没有标记</div>
            <div v-for="n in d.notes.slice(0, 6)" :key="n.id" class="note-row">
              <div class="text-[13px]">{{ n.content }}</div>
              <div class="text-xs text-ink-3">{{ n.created_by }} · 比赛时间 {{ relText(n.offset_sec) }}</div>
            </div>
          </div>
        </div>
      </div>

      <!-- 实时画面 -->
      <div v-else-if="tab === 'live'" class="live-grid mt-4">
        <NvrPlayer v-if="seat?.seat_code" :contest-id="cid" :seat-id="seat.seat_code" :team-name="team!.name" enable-hotkeys />
        <div v-else class="card px-6 py-16 text-center text-[13px] text-ink-3">该{{ terms.entryName }}还没有分配机位，无法查看画面</div>
        <div class="card p-5">
          <h3 class="section-title">画面源</h3>
          <div class="ci">
            <span class="status" :class="{ ok: deviceOnline }" />
            <div class="min-w-0 flex-1">考试机主屏幕<small>{{ device ? (deviceOnline ? `在线 · ${device.ip_addr || device.client_id}` : `离线 · 最后心跳 ${ago(device.last_seen_at)}`) : '未绑定考试机' }}</small></div>
          </div>
          <NButton class="mt-3" block :disabled="!seat?.seat_code" @click="openLive"><template #icon><Video :size="15" /></template>在浮动窗口中查看</NButton>
          <div class="alert alert-info mt-4"><span>有人观看时考试机才把画面推送到服务器；可在“行为时间线”查看、导出事件录像。</span></div>
        </div>
      </div>

      <!-- 行为时间线 -->
      <div v-else-if="tab === 'timeline'" class="tl-layout mt-4">
        <div class="flex min-w-0 flex-col gap-3">
          <NvrPlayer v-if="seat?.seat_code" ref="tlPlayer" :contest-id="cid" :seat-id="seat.seat_code" :team-name="team!.name" enable-hotkeys />
          <div v-else class="card px-6 py-16 text-center text-[13px] text-ink-3">未分配机位，无画面</div>
          <div class="card p-4">
            <div class="mb-2 flex items-center justify-between">
              <span class="text-[13px] font-medium">事件录像窗口</span>
              <span class="text-xs text-ink-3">告警触发时自动录制，向前回溯 10 分钟</span>
            </div>
            <div v-if="!recWindows.length" class="text-[13px] text-ink-3">暂无事件录像</div>
            <div v-for="w in recWindows" :key="w.id" class="flex flex-wrap items-center gap-3 py-1 text-[13px]">
              <span class="tag" :class="w.status === 'RECORDING' ? 'tag-danger' : 'tag-idle'">{{ w.status === 'RECORDING' ? '录制中' : '已完成' }}</span>
              <span class="num">{{ relText(w.from_offset_sec) }} – {{ w.to_time ? relText(w.to_offset_sec) : '进行中' }}</span>
              <span class="text-ink-3">{{ clock(w.from_time) }} 起</span>
              <span v-if="w.keep_forever" class="tag tag-warn" title="已确认违规，录像永久保留，直到赛事主管手动删除">永久保留</span>
              <span v-else-if="w.expires_at" class="text-xs text-ink-3">保留至 {{ recDate(w.expires_at) }}</span>
              <span class="ml-auto flex items-center gap-1">
                <template v-if="w.status === 'RECORDING' && canTriage">
                  <NButton size="tiny" quaternary :loading="recBusy === w.id" @click="recAction(w, 'extend')">继续录制 10 分钟</NButton>
                  <NButton size="tiny" quaternary :disabled="recBusy === w.id" @click="recAction(w, 'stop')">停止录制</NButton>
                </template>
                <NButton v-if="canExportVideo" size="tiny" quaternary :loading="recBusy === w.id" @click="exportRec(w)">导出</NButton>
                <NButton v-if="canDeleteVideo && w.status !== 'RECORDING'" size="tiny" quaternary type="error" @click="delRec = w; delReason = ''">删除</NButton>
              </span>
            </div>
          </div>
        </div>

        <div class="card ev-panel">
          <div class="card-header">
            <h3>事件</h3>
            <NButton v-if="canTriage" size="small" quaternary @click="showNote = true"><template #icon><Plus :size="14" /></template>添加标记</NButton>
          </div>
          <div class="flex flex-wrap gap-2 px-3 py-2.5">
            <button
              v-for="f in EV_FILTERS"
              :key="f.key"
              type="button"
              class="filter-chip"
              :class="{ applied: evFilter === f.key }"
              @click="evFilter = f.key"
            >
              {{ f.label }} <span class="n">{{ evCounts[f.key] }}</span>
            </button>
          </div>
          <div class="ev-scroll">
            <div v-if="!shownEvents.length" class="px-4 py-10 text-center text-[13px] text-ink-3">暂无事件</div>
            <div
              v-for="e in shownEvents"
              :key="`${e.kind}:${e.id}`"
              class="tev"
              :class="{ active: activeEv === e.id }"
              @click="onEventClick(e)"
            >
              <span class="ic" :style="{ background: evIcon(e).bg, color: evIcon(e).fg }"><component :is="evIcon(e).icon" :size="15" /></span>
              <div class="min-w-0 flex-1">
                <div class="flex items-start justify-between gap-2">
                  <span class="t">{{ evTitle(e) }}</span>
                  <span class="tm" :title="new Date(e.time).toLocaleString('zh-CN', { hour12: false })">{{ relText(e.offset_sec) }}</span>
                </div>
                <div class="m">{{ evMeta(e) }}<template v-if="inRecording(e)"> · 有录像</template></div>
                <!-- 告警证据与研判 -->
                <div v-if="activeEv === e.id && e.kind === 'alert' && alertById.get(e.id)" class="evidence" :class="{ warn: e.tone !== 'danger' }" @click.stop>
                  <img v-if="alertById.get(e.id)!.screenshot_url" :src="alertById.get(e.id)!.screenshot_url" alt="告警截图" class="shot" />
                  <dl class="desc-list">
                    <dt>发生时间</dt><dd class="num">{{ clock(e.time) }}</dd>
                    <template v-for="r in detailRows(alertById.get(e.id))" :key="r.k"><dt>{{ r.k }}</dt><dd class="mono break-all">{{ r.v }}</dd></template>
                    <dt>命中</dt><dd>{{ alertById.get(e.id)!.hit_count }} 次</dd>
                    <dt>状态</dt>
                    <dd>
                      {{ ALERT_STATUS_LABELS[alertById.get(e.id)!.status] || alertById.get(e.id)!.status }}
                      <template v-if="alertById.get(e.id)!.handled_by"> · {{ alertById.get(e.id)!.handled_by }}</template>
                      <template v-if="alertById.get(e.id)!.verdict_action"> · {{ PENALTY_VERDICT_LABELS[alertById.get(e.id)!.verdict_action] }}</template>
                    </dd>
                  </dl>
                  <div class="mt-3 flex flex-wrap gap-2">
                    <template v-if="alertById.get(e.id)!.status === 'OPEN' || alertById.get(e.id)!.status === 'ACKNOWLEDGED'">
                      <NButton v-if="canTriage" size="small" :disabled="busy" @click="triage(alertById.get(e.id)!, 'dismiss')">忽略误报</NButton>
                      <NButton v-if="canTriage && alertById.get(e.id)!.status === 'OPEN'" size="small" :disabled="busy" @click="triage(alertById.get(e.id)!, 'watch')">持续关注</NButton>
                      <NButton v-if="canVerdict" size="small" type="error" ghost @click="openVerdict(alertById.get(e.id)!)">确认违规</NButton>
                    </template>
                    <NButton size="small" quaternary @click="router.push({ path: '/console/alerts', query: { id: e.id } })">
                      <template #icon><ExternalLink :size="13" /></template>在告警研判中打开
                    </NButton>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 答题情况 -->
      <div v-else-if="tab === 'answers'" class="mt-4">
        <div class="mb-4 grid grid-cols-2 gap-4 lg:grid-cols-4">
          <StatCard label="通过" :value="d.score.num_solved" :unit="`/ ${d.problems.length} 题`" />
          <StatCard label="罚时" :value="d.score.total_time" unit="分钟" />
          <StatCard label="提交次数" :value="subs.length"><template #foot>通过率 {{ acRate }}%</template></StatCard>
          <StatCard label="一血" :value="firstBloods.length"><template #foot>{{ firstBloods.length ? `${firstBloods.join('、')} 题 · 全场首个通过` : '暂无' }}</template></StatCard>
        </div>
        <div class="card p-5">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <h3 class="section-title m-0">题目</h3>
            <div class="legend">
              <span><i class="border-[color:var(--ok-border)]! bg-[var(--ok-bg)]!" />已通过</span>
              <span><i class="border-[color:#fdb022]! bg-[var(--ok-bg)]!" />一血</span>
              <span><i class="border-[color:var(--danger-border)]! bg-[var(--danger-bg)]!" />尝试未通过</span>
              <span><i class="border-[color:var(--warn-border)]! bg-[var(--warn-bg)]!" />评测中</span>
            </div>
          </div>
          <div v-if="!cells.length" class="py-6 text-center text-[13px] text-ink-3">赛事还没有导入题目</div>
          <div class="matrix">
            <button
              v-for="c in cells"
              :key="c.p.id"
              type="button"
              class="pcell"
              :class="[c.st, { fb: c.fb, sel: pickedProb === c.p.id }]"
              :title="c.p.name"
              @click="pickedProb = c.p.id"
            >
              <div class="lbl"><BalloonDot :label="c.p.label" :color="c.p.rgb" :size="20" /></div>
              <div class="s">{{ c.text }}</div>
            </button>
          </div>
        </div>
        <div v-if="pickedProb" class="card mt-4">
          <div class="card-header"><h3>{{ pickedLabel }} 题 · 提交记录</h3></div>
          <div class="overflow-x-auto">
            <table class="table">
              <thead><tr><th>比赛时间</th><th>提交时刻</th><th>语言</th><th>结果</th><th>提交来源</th></tr></thead>
              <tbody>
                <tr v-for="s in pickedSubs" :key="s.id">
                  <td class="num">{{ relText(relSec(s.contest_time)) }}</td>
                  <td class="num">{{ clock(s.submit_time) }}</td>
                  <td>{{ s.language || '—' }}</td>
                  <td><span class="status" :class="resultTone(s.result)">{{ JUDGEMENT_LABELS[s.result] || (s.result ? '未通过' : '评测中') }}</span></td>
                  <td class="mono">{{ s.client_ip || '—' }}</td>
                </tr>
                <tr v-if="!pickedSubs.length"><td colspan="5" class="py-6 text-center text-[13px] text-ink-3">该题暂无提交</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- 设备与网络 -->
      <div v-else-if="tab === 'device'" class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div class="card p-5">
          <h3 class="section-title">设备</h3>
          <dl v-if="device" class="desc-list">
            <dt>设备名</dt><dd class="mono break-all">{{ device.name || device.client_id }}</dd>
            <dt>设备标识</dt><dd class="mono break-all">{{ device.client_id }}</dd>
            <dt>IP 地址</dt><dd class="mono">{{ device.ip_addr || '—' }}</dd>
            <dt>客户端版本</dt>
            <dd>
              {{ device.version || '—' }}
              <span v-if="devDetail?.device.outdated" class="tag tag-warn ml-1">落后 · 最新 {{ devDetail.latest_version }}</span>
              <span v-else-if="devDetail && device.version" class="tag tag-ok ml-1">最新</span>
            </dd>
            <dt>客户端阶段</dt><dd>{{ STAGE_LABELS[tele.stage] || tele.stage || '—' }}</dd>
            <dt>防护自愈</dt><dd>{{ tele.tamper_heals ?? 0 }} 次</dd>
            <dt>最后心跳</dt><dd><span class="status" :class="{ ok: deviceOnline }">{{ ago(device.last_seen_at) }}</span></dd>
          </dl>
          <div v-else class="py-6 text-center text-[13px] text-ink-3">机位还没有绑定考试机</div>
        </div>
        <div class="card p-5">
          <h3 class="section-title">网络访问</h3>
          <dl v-if="device" class="desc-list">
            <dt>策略</dt>
            <dd>
              <template v-if="tele.network_policy_version">第 {{ tele.network_policy_version }} 版</template>
              <template v-else>未上报</template>
              <span v-if="devDetail && POLICY_TEXT[devDetail.device.policy_state]" class="tag ml-1" :class="POLICY_TEXT[devDetail.device.policy_state].cls">
                {{ POLICY_TEXT[devDetail.device.policy_state].text }}<template v-if="devDetail.device.policy_state === 'stale'"> · 应为第 {{ devDetail.device.expected_policy_version }} 版</template>
              </span>
            </dd>
            <dt>防护方式</dt><dd>{{ tele.firewall_backend || '—' }}<template v-if="tele.firewall_enforced === false"> · 未启用</template></dd>
            <dt>已拦截</dt><dd>本场共 {{ tele.network_blocked_count ?? 0 }} 次</dd>
          </dl>
          <div v-else class="py-6 text-center text-[13px] text-ink-3">—</div>
        </div>
      </div>

      <!-- 工单与沟通 -->
      <div v-else-if="tab === 'tickets'" class="card mt-4 p-5">
        <div v-if="!commLog.length" class="py-8 text-center text-[13px] text-ink-3">还没有工单或发给{{ terms.thisEntry }}的消息</div>
        <div v-else class="timeline">
          <div v-for="it in commLog" :key="it.key" class="tl-item" :class="it.tone">
            <div class="tl-time">{{ new Date(it.time).toLocaleString('zh-CN', { hour12: false }) }}</div>
            <div class="tl-title">{{ it.title }}</div>
            <div class="tl-meta">
              {{ it.meta }}
              <button v-if="it.cmdId" type="button" class="link-btn ml-1" @click="receiptId = it.cmdId!; showReceipt = true">回执</button>
            </div>
          </div>
        </div>
      </div>

      <!-- 操作记录 -->
      <div v-else-if="tab === 'audit'" class="card mt-4">
        <div class="overflow-x-auto">
          <table class="table">
            <thead><tr><th>时间</th><th>操作人</th><th>操作</th><th>详情</th></tr></thead>
            <tbody>
              <tr v-for="o in d.operations || []" :key="o.id">
                <td class="num whitespace-nowrap">{{ new Date(o.created_at).toLocaleString('zh-CN', { hour12: false }) }}</td>
                <td class="whitespace-nowrap">{{ o.actor_name }}<span v-if="o.actor_roles" class="text-ink-3">（{{ o.actor_roles }}）</span></td>
                <td>
                  {{ o.action }}
                  <span v-if="o.risk_level === 'high'" class="tag tag-danger ml-1">高危</span>
                  <span v-else-if="o.risk_level === 'medium'" class="tag tag-warn ml-1">中</span>
                </td>
                <td class="text-ink-3">{{ o.detail }}</td>
              </tr>
              <tr v-if="!(d.operations || []).length"><td colspan="4" class="py-8 text-center text-[13px] text-ink-3">还没有针对该{{ terms.entryName }}的操作记录</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 发消息 -->
    <NModal v-model:show="showMsg" preset="card" :title="`给“${team?.name || ''}”发消息`" :style="{ width: '540px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="-mt-2 mb-4 text-[13px] text-ink-3">显示在 {{ seat?.seat_code || `${terms.thisEntry}考试机` }} 的屏幕上</div>
      <div class="flex flex-col gap-4">
        <div class="flex flex-wrap gap-2">
          <button v-for="q in QUICK" :key="q" type="button" class="filter-chip" :class="{ applied: msgText === q }" @click="msgText = q">{{ q }}</button>
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">级别</label>
          <Segmented v-model="msgLevel" :options="[{ value: 'info', label: '普通' }, { value: 'warn', label: '重要' }, { value: 'urgent', label: '紧急' }]" />
        </div>
        <NInput v-model:value="msgText" type="textarea" :autosize="{ minRows: 3, maxRows: 6 }" maxlength="200" show-count placeholder="消息内容" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showMsg = false">取消</NButton>
          <NButton type="primary" :disabled="!msgText.trim()" :loading="sending" @click="sendMsg">发送</NButton>
        </div>
      </template>
    </NModal>

    <!-- 锁屏 -->
    <NModal v-model:show="showLock" preset="card" :style="{ width: '440px' }" :bordered="false" :segmented="{ footer: true }">
      <template #header>
        <div>
          <div class="text-base font-semibold">锁定 {{ seat?.seat_code || `${terms.thisEntry}考试机` }} 的屏幕？</div>
          <div class="mt-1 text-[13px] font-normal text-ink-3">选手将无法操作，比赛计时不暂停。可随时在“更多 → 解除锁屏”中解除。</div>
        </div>
      </template>
      <div class="flex flex-col gap-1.5">
        <label class="text-[13px] font-medium">锁屏提示（选手可见）</label>
        <NInput v-model:value="lockReason" maxlength="60" @keydown.enter="submitLock" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showLock = false">取消</NButton>
          <NButton type="primary" :loading="sending" @click="submitLock">锁屏</NButton>
        </div>
      </template>
    </NModal>

    <!-- 删除录像（赛事主管） -->
    <NModal :show="!!delRec" preset="card" :style="{ width: '460px' }" :bordered="false" :segmented="{ footer: true }" @update:show="(v: boolean) => { if (!v) delRec = null }">
      <template #header>
        <div>
          <div class="text-base font-semibold">删除这段录像？</div>
          <div class="mt-1 text-[13px] font-normal text-ink-3">
            {{ delRec?.keep_forever ? '这是已确认违规的永久保留录像。' : '' }}删除后无法恢复，操作会写入操作日志。
          </div>
        </div>
      </template>
      <div class="flex flex-col gap-1.5">
        <label class="text-[13px] font-medium">删除理由</label>
        <NInput v-model:value="delReason" maxlength="100" placeholder="如：申诉已结案" @keydown.enter="submitDelRec" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="delRec = null">取消</NButton>
          <NButton type="error" :loading="!!delRec && recBusy === delRec.id" @click="submitDelRec">删除</NButton>
        </div>
      </template>
    </NModal>

    <!-- 确认违规 -->
    <NModal v-model:show="showVerdict" preset="card" :style="{ width: '560px' }" :bordered="false" :segmented="{ footer: true }">
      <template #header>
        <div>
          <div class="text-base font-semibold">确认“{{ team?.name }}”违规？</div>
          <div class="mt-1 text-[13px] font-normal text-ink-3">处理结果写入比赛日志并通知赛事主管；取消资格时评奖与证书同步更新。</div>
        </div>
      </template>
      <div class="flex flex-col gap-4">
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">依据的事件</label>
          <div class="tag tag-danger h-auto py-1.5 whitespace-normal">
            {{ clock(verdictAlert?.created_at) }} {{ verdictAlert?.title }} · 命中 {{ verdictAlert?.hit_count }} 次
          </div>
        </div>
        <div class="flex flex-col gap-2">
          <label class="text-[13px] font-medium">处理结果 <span class="text-danger">*</span></label>
          <button
            v-for="v in VERDICTS"
            :key="v.value"
            type="button"
            class="option-card"
            :class="{ active: verdictType === v.value }"
            @click="verdictType = v.value"
          >
            <div class="text-left"><div class="font-medium">{{ v.title }}</div><div class="text-xs text-ink-3">{{ v.desc }}</div></div>
          </button>
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">理由 <span class="text-danger">*</span></label>
          <NInput v-model:value="verdictReason" type="textarea" :autosize="{ minRows: 3 }" placeholder="说明违规事实，将展示给赛事主管与申诉复核人员" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label class="text-[13px] font-medium">输入{{ terms.entryName }}名“{{ team?.name }}”以确认</label>
          <NInput v-model:value="verdictName" />
        </div>
      </div>
      <template #footer>
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs text-ink-3">确认人：{{ session.displayName }}</span>
          <div class="flex gap-2">
            <NButton @click="showVerdict = false">取消</NButton>
            <NButton type="error" :disabled="!verdictReady" :loading="busy" @click="submitVerdict">确认违规</NButton>
          </div>
        </div>
      </template>
    </NModal>

    <!-- 添加标记 -->
    <NModal v-model:show="showNote" preset="card" title="添加标记" :style="{ width: '460px' }" :bordered="false" :segmented="{ footer: true }">
      <div class="-mt-2 mb-3 text-[13px] text-ink-3">记录在比赛时间 {{ relText(Math.max(0, contestOffsetNow)) }}，所有可查看档案的工作人员可见。</div>
      <NInput v-model:value="noteText" type="textarea" :autosize="{ minRows: 3 }" maxlength="300" show-count placeholder="例如：巡场核实，选手已关闭无关程序" />
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showNote = false">取消</NButton>
          <NButton type="primary" :disabled="!noteText.trim()" :loading="noteSaving" @click="saveNote">保存</NButton>
        </div>
      </template>
    </NModal>

    <CommandWizard
      v-model:show="showWizard"
      :targets="wizardTargets"
      :contest-id="cid"
      :preset-action="wizardPreset"
      @dispatched="(id: string) => { lastCommandId = id; receiptId = id; showReceipt = true; scheduleLoad(1500) }"
    />
    <CommandReceipt v-model:show="showReceipt" :command-id="receiptId" />
  </div>
</template>

<style scoped>
.head-card { border-radius: var(--radius-lg); }
.dossier-head { padding: 20px 24px; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 20px; }
@media (max-width: 1000px) { .dossier-head { grid-template-columns: minmax(0, 1fr); } }
.dh-title { display: flex; align-items: center; gap: 12px; }
.dh-title h1 { margin: 0; font-size: 22px; font-weight: 600; }
.dh-sub { color: var(--text-3); margin-top: 4px; font-size: 14px; }
.avatar {
  width: 32px; height: 32px; border-radius: 50%; display: inline-grid; place-items: center; flex: none;
  background: var(--brand-50); color: var(--brand-700); font-size: 13px; font-weight: 600;
}
.avatar-lg { width: 52px; height: 52px; border-radius: 12px; font-size: 16px; }
.members { display: flex; gap: 20px; margin-top: 16px; flex-wrap: wrap; }
.member { display: flex; align-items: center; gap: 10px; font-size: 14px; }
.member small { display: block; color: var(--text-3); font-size: 12px; font-family: var(--font-mono); }
.dh-facts { display: flex; margin-top: 18px; border: 1px solid var(--border); border-radius: var(--radius-lg); overflow: hidden; flex-wrap: wrap; }
.fact { flex: 1 1 140px; padding: 10px 16px; border-right: 1px solid var(--border); min-width: 0; }
.fact:last-child { border-right: 0; }
.fact .k { font-size: 12px; color: var(--text-3); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fact .v { font-size: 15px; font-weight: 500; margin-top: 2px; display: flex; align-items: center; gap: 6px; white-space: nowrap; min-width: 0; }
.fact .v.num { font-size: 18px; }
.dh-actions { display: flex; flex-direction: column; align-items: flex-end; justify-content: space-between; gap: 12px; }
.link-btn { border: 0; background: transparent; padding: 0; color: var(--brand-600); cursor: pointer; font-size: 12px; }
.link-btn:hover { text-decoration: underline; }

.tabs { display: flex; gap: 24px; padding: 0 24px; border-top: 1px solid var(--border); overflow-x: auto; }
.tab {
  border: 0; background: transparent; padding: 12px 0; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent;
  margin-bottom: -1px; display: flex; gap: 6px; align-items: center; font-size: 14px; white-space: nowrap;
}
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-size: 12px; font-family: var(--font-num); color: var(--text-3); background: var(--gray-100); padding: 0 6px; border-radius: 8px; }

.section-title { font-size: 14px; font-weight: 600; margin: 0 0 12px; }
.ov-grid { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 16px; align-items: start; }
.live-grid { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 16px; align-items: start; }
.tl-layout { display: grid; grid-template-columns: minmax(0, 1fr) 420px; gap: 16px; align-items: start; }
@media (max-width: 1200px) { .ov-grid, .live-grid, .tl-layout { grid-template-columns: minmax(0, 1fr); } }
.ci { display: flex; align-items: center; gap: 12px; padding: 12px 0; border-bottom: 1px solid var(--gray-100); font-size: 14px; }
.ci:last-child { border-bottom: 0; }
.ci small { display: block; color: var(--text-3); font-size: 12px; }
.note-row { padding: 10px 20px; border-bottom: 1px solid var(--gray-100); }
.note-row:last-child { border-bottom: 0; }

.ev-scroll { max-height: 620px; overflow-y: auto; border-top: 1px solid var(--gray-100); }
.filter-chip .n { font-family: var(--font-num); color: var(--text-4); margin-left: 2px; }
.tev { display: flex; gap: 12px; padding: 12px 16px; border-bottom: 1px solid var(--gray-100); cursor: pointer; }
.tev:hover { background: var(--gray-25); }
.tev.active { background: var(--brand-50); }
.tev .ic { width: 28px; height: 28px; border-radius: 8px; display: grid; place-items: center; flex: none; }
.tev .t { font-size: 14px; min-width: 0; }
.tev .m { font-size: 12px; color: var(--text-3); margin-top: 2px; }
.tev .tm { font-family: var(--font-num); font-size: 12px; color: var(--text-3); white-space: nowrap; }
.evidence { margin-top: 10px; padding: 12px; border-radius: var(--radius-md); background: var(--bg-surface); border: 1px solid var(--danger-border); cursor: default; }
.evidence.warn { border-color: var(--warn-border); }
.evidence .shot { width: 100%; max-height: 180px; object-fit: contain; border-radius: 6px; background: #0f172a; margin-bottom: 10px; }
.evidence .desc-list { grid-template-columns: 72px 1fr; font-size: 13px; gap: 6px 8px; }

.matrix { display: grid; grid-template-columns: repeat(auto-fill, minmax(84px, 1fr)); gap: 8px; }
.pcell { border: 1px solid var(--border); border-radius: var(--radius-md); padding: 10px; cursor: pointer; text-align: center; background: var(--bg-surface); }
.pcell:hover { box-shadow: var(--shadow-md); }
.pcell .lbl { display: flex; justify-content: center; }
.pcell .s { font-size: 12px; margin-top: 4px; font-family: var(--font-num); color: var(--text-4); }
.pcell.ac { background: var(--ok-bg); border-color: var(--ok-border); }
.pcell.ac .s { color: #067647; }
.pcell.fb { box-shadow: 0 0 0 2px #fdb022 inset; }
.pcell.wa { background: var(--danger-bg); border-color: var(--danger-border); }
.pcell.wa .s { color: #b42318; }
.pcell.pend { background: var(--warn-bg); border-color: var(--warn-border); }
.pcell.pend .s { color: #b54708; }
.pcell.sel { outline: 2px solid var(--brand-500); outline-offset: 1px; }

.timeline { position: relative; padding-left: 20px; }
.timeline::before { content: ""; position: absolute; left: 6px; top: 6px; bottom: 6px; width: 2px; background: var(--gray-100); }
.tl-item { position: relative; padding: 0 0 18px 12px; }
.tl-item::before { content: ""; position: absolute; left: -19px; top: 5px; width: 10px; height: 10px; border-radius: 50%; background: var(--bg-surface); border: 2px solid var(--gray-300); }
.tl-item.ok::before { border-color: var(--ok); }
.tl-item.warn::before { border-color: var(--warn); background: var(--warn); }
.tl-item.danger::before { border-color: var(--danger); background: var(--danger); }
.tl-item.info::before { border-color: var(--brand-500); }
.tl-time { font-family: var(--font-num); font-size: 12px; color: var(--text-3); }
.tl-title { font-size: 14px; margin-top: 2px; }
.tl-meta { font-size: 12px; color: var(--text-3); margin-top: 2px; }
</style>
