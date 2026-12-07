<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { NCheckbox, NCheckboxGroup, NInput, NModal, NPopover, NSelect } from 'naive-ui'
import { ChevronDown, Download, History, Info, Pencil, Play, Plus, Search, Send, Square, Trash2, Upload, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import ChipInput from '@/components/ui/ChipInput.vue'
import BulkBar from '@/components/BulkBar.vue'

/**
 * 原型 console-policy.html：网络访问 / 行为监控 / 考试端界面 / 环境学习。
 * 网络访问与考试端界面先暂存，底部保存栏一次推送；监控规则与学习标注每次修改立即推送到考试端。
 */
type Action = 'IGNORE' | 'WATCH' | 'BLOCK'
type Cat = 'PROCESS' | 'WEB' | 'FILE'
interface DomCheckDraft { enabled: boolean; selectors: string[]; match_fields: string[] }
interface NetDraft { enforce_mode: string; enforce_backend: string; allowed_domains: string[]; allowed_urls: string[]; allowed_cidrs: string[]; dom_check: DomCheckDraft }
interface Rule { id: string; room_id: string; category: Cat; pattern: string; match_type: string; action: Action; severity: string; note: string; updated_at: string; seen_devices: number }
interface Sample { id: string; room_id: string; category: Cat; fingerprint: string; display_value: string; signer_or_parent: string; hit_count: number; device_count: number; tag_status: 'UNTAGGED' | Action; last_seen_at: string }
interface Room { id: string; name: string; seat_count?: number }
interface HistoryRow { id: string; room_id: string; room_name: string; kind: string; version: number; summary: string; actor: string; created_at: string }

const ACTION_LABEL: Record<Action, string> = { IGNORE: '忽略', WATCH: '关注', BLOCK: '阻止' }
const ACTION_OPTS = (['IGNORE', 'WATCH', 'BLOCK'] as Action[]).map((v) => ({ value: v, label: ACTION_LABEL[v] }))
const CAT_LABEL: Record<Cat, string> = { PROCESS: '程序', WEB: '网站', FILE: '文件' }
const MATCH_LABEL: Record<string, string> = { exact: '完全相同', prefix: '开头相同', contains: '包含' }
const SEV_LABEL: Record<string, string> = { high: '高危', medium: '中', low: '低' }
const SEV_TAG: Record<string, string> = { high: 'tag-danger', medium: 'tag-warn', low: 'tag-info' }
const KIND_LABEL: Record<string, string> = { network: '网络访问', rules: '行为监控', ui: '考试端界面', learning: '环境学习' }
const MODES = [
  { v: 'MANDATORY', t: '严格白名单', d: '只允许访问下方列出的网站' },
  { v: 'AUDIT_ONLY', t: '仅记录', d: '不拦截，记录所有访问供事后核查' },
  { v: 'DISABLED', t: '不限制', d: '适合装机调试，正式比赛请勿使用' },
]
const BACKEND_MODES = [
  { v: 'auto', t: '双套互备（推荐）', d: 'Windows 防火墙快照强启 + Mihomo 强制代理同时互备接管' },
  { v: 'firewall', t: '优先系统防火墙', d: '优先使用系统防火墙拦截，权限受阻时自动回退代理内核' },
  { v: 'mihomo', t: '优先 Mihomo 代理', d: '优先通过本地 Mihomo 规则核心与浏览器强制代理管控' },
]
const DEFAULT_SELECTORS = ['[data-oj-user]', '[data-user-name]', '.navbar-user', '.header-user', '.user-name', '.username', '.current-user', '.profile-name', '.account-name', '#user-menu']

const contest = useContestStore()
const { terms, isIndividual } = useTerms()
const session = useSessionStore()
const toast = useToast()
const canEdit = computed(() => session.hasPerm('policy.edit'))
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const fmtTime = (s: string) => {
  const d = new Date(s)
  return isNaN(d.getTime()) ? '' : `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

const tab = ref<'net' | 'mon' | 'ui' | 'learn'>('net')
const rooms = ref<Room[]>([])
const roomName = (id: string) => (id ? rooms.value.find((r) => r.id === id)?.name || id : '全部机房')

/* ================= 网络访问 ================= */
const scope = ref<'all' | 'room'>('all')
const scopeRoom = ref('')
const scopeRoomId = computed(() => (scope.value === 'room' ? scopeRoom.value : ''))
const overview = ref<any>(null)
const netBase = ref<NetDraft | null>(null)
const net = reactive<NetDraft>({
  enforce_mode: 'MANDATORY',
  enforce_backend: 'auto',
  allowed_domains: [],
  allowed_urls: [],
  allowed_cidrs: [],
  dom_check: { enabled: true, selectors: [...DEFAULT_SELECTORS], match_fields: ['oj_username', 'contestant_name', 'team_name', 'student_no'] },
})

const DOMAIN_RE = /^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:\d{1,5})?$/i
const URL_RE = /^(https?:\/\/)?(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+(:\d{1,5})?\/\S*$/i
function validDomain(v: string) {
  return DOMAIN_RE.test(v.replace(/^https?:\/\//i, '').replace(/\/$/, '')) && !/^https?:\/\//i.test(v)
}
function validCidr(v: string) {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(\/(\d{1,2}))?$/.exec(v)
  if (!m) return false
  if ([m[1], m[2], m[3], m[4]].some((x) => Number(x) > 255)) return false
  return m[6] === undefined || Number(m[6]) <= 32
}
const badNet = computed(() => [
  ...net.allowed_domains.filter((v) => !validDomain(v)).map((v) => ['网站', v]),
  ...net.allowed_urls.filter((v) => !URL_RE.test(v)).map((v) => ['路径', v]),
  ...net.allowed_cidrs.filter((v) => !validCidr(v)).map((v) => ['内网地址', v]),
])
const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((v, i) => v === b[i])
const netDirty = computed(() => {
  const b = netBase.value
  if (!b) return false
  return (
    b.enforce_mode !== net.enforce_mode ||
    b.enforce_backend !== net.enforce_backend ||
    b.dom_check.enabled !== net.dom_check.enabled ||
    !sameList(b.dom_check.selectors, net.dom_check.selectors) ||
    !sameList(b.allowed_domains, net.allowed_domains) ||
    !sameList(b.allowed_urls, net.allowed_urls) ||
    !sameList(b.allowed_cidrs, net.allowed_cidrs)
  )
})

async function loadOverview() {
  if (!cid.value) return
  const q = scopeRoomId.value ? `?room_id=${encodeURIComponent(scopeRoomId.value)}` : ''
  try {
    const ov = await api.get<any>(base(`/policy/overview${q}`))
    overview.value = ov
    const p = ov.network || {}
    const dc = p.dom_check || {}
    const d: NetDraft = {
      enforce_mode: p.enforce_mode || 'MANDATORY',
      enforce_backend: p.enforce_backend || 'auto',
      allowed_domains: [...(p.allowed_domains || [])],
      allowed_urls: [...(p.allowed_urls || [])],
      allowed_cidrs: [...(p.allowed_cidrs || [])],
      dom_check: {
        enabled: dc.enabled !== false,
        selectors: Array.isArray(dc.selectors) && dc.selectors.length ? [...dc.selectors] : [...DEFAULT_SELECTORS],
        match_fields: Array.isArray(dc.match_fields) && dc.match_fields.length ? [...dc.match_fields] : ['oj_username', 'contestant_name', 'team_name', 'student_no'],
      },
    }
    netBase.value = JSON.parse(JSON.stringify(d))
    Object.assign(net, JSON.parse(JSON.stringify(d)))
  } catch (e: any) {
    toast.error(e?.message || '读取策略失败')
  }
}
async function switchScope(apply: () => void) {
  if (netDirty.value && !window.confirm('网络访问有未推送的修改，切换范围会放弃这些修改，继续吗？')) return
  apply()
  await loadOverview()
}
const scopeModel = computed({
  get: () => scope.value,
  set: (v: 'all' | 'room') => switchScope(() => {
    scope.value = v
    if (v === 'room' && !scopeRoom.value) scopeRoom.value = rooms.value[0]?.id || ''
  }),
})
const scopeRoomModel = computed({ get: () => scopeRoom.value, set: (v: string) => switchScope(() => (scopeRoom.value = v)) })
const push = computed(() => overview.value?.push || { total: 0, applied: 0 })
const pushPct = computed(() => (push.value.total ? Math.round((push.value.applied / push.value.total) * 1000) / 10 : 0))
const devicesLink = computed(() => {
  const q = new URLSearchParams({ type: 'exam', policy: 'stale,off,unknown' })
  if (scopeRoomId.value) q.set('room', scopeRoomId.value)
  return `/console/devices?${q}`
})
const STATE_LABEL: Record<string, string> = { stale: '版本落后', off: '未开启防火墙', unknown: '离线或未上报' }

async function removeRoomOverride() {
  if (!window.confirm(`${roomName(scopeRoomId.value)} 将不再单独设置，改用全部机房的网络策略，并立即推送。继续吗？`)) return
  try {
    const r = await api.del<any>(base(`/network-policy?room_id=${encodeURIComponent(scopeRoomId.value)}`))
    toast.ok(`已恢复使用全部机房策略，已发送到 ${r.delivered_devices ?? 0} 台在线设备`)
    await Promise.all([loadOverview(), loadHistory()])
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}

/* ================= 考试端界面 ================= */
const UI_KEYS = ['show_contestant_info', 'show_avatar', 'show_qr', 'enable_statements', 'enable_overview', 'enable_print', 'enable_helpdesk', 'default_home_url', 'theme'] as const
type UiCfg = {
  show_contestant_info: boolean
  show_avatar: boolean
  show_qr: boolean
  enable_statements: boolean
  enable_overview: boolean
  enable_print: boolean
  enable_helpdesk: boolean
  default_home_url: string
  theme: 'light' | 'dark'
}
const uiBase = ref<UiCfg | null>(null)
const ui = reactive<UiCfg>({
  show_contestant_info: true,
  show_avatar: true,
  show_qr: true,
  enable_statements: false,
  enable_overview: false,
  enable_print: true,
  enable_helpdesk: true,
  default_home_url: '',
  theme: 'light',
})
function loadUi() {
  const c = (contest.currentContest as any)?.client_ui_config || {}
  const v: UiCfg = {
    show_contestant_info: c.show_contestant_info !== false,
    show_avatar: c.show_avatar !== false,
    show_qr: c.show_qr !== false,
    enable_statements: !!c.enable_statements,
    enable_overview: !!c.enable_overview,
    enable_print: c.enable_print !== false,
    enable_helpdesk: c.enable_helpdesk !== false,
    default_home_url: String(c.default_home_url || ''),
    theme: c.theme === 'dark' ? 'dark' : 'light',
  }
  uiBase.value = { ...v }
  Object.assign(ui, v)
}
const uiDirty = computed(() => !!uiBase.value && UI_KEYS.some((k) => uiBase.value![k] !== ui[k]))
const UI_SHOW = computed(() => [
  { k: 'show_contestant_info', t: `机位号、${terms.value.entryName}与学校` },
  { k: 'show_avatar', t: isIndividual.value ? '选手照片' : `${terms.value.members}照片` },
  { k: 'show_qr', t: '机位二维码' },
] as const)
const UI_FEAT = [
  { k: 'enable_print', t: '代码打印', d: '关闭后考试端隐藏代码打印入口' },
  { k: 'enable_helpdesk', t: '呼叫监考', d: '关闭后考试端隐藏呼叫监考入口' },
  { k: 'enable_statements', t: '电子题面', d: '题面 PDF 在“赛事设置”中上传' },
  { k: 'enable_overview', t: '本机房概览' },
] as const

/* ================= 保存栏 ================= */
const saving = ref(false)
const changeCount = computed(() => (netDirty.value ? 1 : 0) + (uiDirty.value ? 1 : 0))
function discard() {
  if (netBase.value) Object.assign(net, JSON.parse(JSON.stringify(netBase.value)))
  if (uiBase.value) Object.assign(ui, uiBase.value)
}
async function saveAll() {
  if (badNet.value.length) {
    tab.value = 'net'
    toast.error(`有 ${badNet.value.length} 项格式不正确，请先改正`)
    return
  }
  if (netDirty.value && net.enforce_mode === 'DISABLED' && !window.confirm('“不限制”会放行所有访问，正式比赛请勿使用。确定推送吗？')) return
  saving.value = true
  const msgs: string[] = []
  try {
    if (netDirty.value) {
      const r = await api.put<any>(base('/network-policy'), { room_id: scopeRoomId.value, ...net })
      msgs.push(`网络策略 v${r.policy?.policy_version} 已推送到 ${r.delivered_devices ?? 0} 台在线设备`)
    }
    if (uiDirty.value) {
      const patch: Record<string, unknown> = {}
      for (const k of UI_KEYS) if (uiBase.value![k] !== ui[k]) patch[k] = ui[k]
      await api.put(base(), { client_ui_config: patch })
      msgs.push('考试端界面设置已推送')
      await contest.refreshContests()
      loadUi()
    }
    toast.ok(msgs.join('；'))
    await Promise.all([loadOverview(), loadHistory()])
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}
const beforeUnload = (e: BeforeUnloadEvent) => {
  if (changeCount.value) e.preventDefault()
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
onBeforeRouteLeave(() => !changeCount.value || window.confirm('有未推送的修改，离开会丢失，继续吗？'))

/* ================= 行为监控 ================= */
const rules = ref<Rule[]>([])
const ruleKw = ref('')
const fCat = ref<string[]>([])
const fAct = ref<string[]>([])
const shownRules = computed(() => {
  const kw = ruleKw.value.trim().toLowerCase()
  return rules.value.filter((r) =>
    (!kw || r.pattern.toLowerCase().includes(kw) || r.note.toLowerCase().includes(kw)) &&
    (!fCat.value.length || fCat.value.includes(r.category)) &&
    (!fAct.value.length || fAct.value.includes(r.action)))
})
async function loadRules() {
  if (!cid.value) return
  try {
    rules.value = await api.get<Rule[]>(base('/policy/rules'))
  } catch (e: any) {
    toast.error(e?.message || '读取规则失败')
  }
}
const ruleModal = ref(false)
const ruleErr = ref('')
const ruleForm = reactive({ id: '', room_id: '', category: 'PROCESS' as Cat, match_type: 'exact', pattern: '', action: 'BLOCK' as Action, severity: 'high', note: '' })
function openRule(r?: Rule) {
  ruleErr.value = ''
  Object.assign(ruleForm, r
    ? { id: r.id, room_id: r.room_id, category: r.category, match_type: r.match_type, pattern: r.pattern, action: r.action, severity: r.severity || 'medium', note: r.note }
    : { id: '', room_id: '', category: 'PROCESS', match_type: 'exact', pattern: '', action: 'BLOCK', severity: 'high', note: '' })
  ruleModal.value = true
}
async function putRule(body: Record<string, unknown>, id: string) {
  return id ? api.put<any>(base(`/policy/rules/${encodeURIComponent(id)}`), body) : api.post<any>(base('/policy/rules'), body)
}
async function saveRule() {
  if (!ruleForm.pattern.trim()) {
    ruleErr.value = '请填写匹配内容'
    return
  }
  try {
    const r = await putRule({ ...ruleForm, severity: ruleForm.action === 'IGNORE' ? '' : ruleForm.severity }, ruleForm.id)
    ruleModal.value = false
    toast.ok(`规则已保存，已推送到 ${r.delivered_devices ?? 0} 台在线设备`)
    await Promise.all([loadRules(), loadHistory()])
  } catch (e: any) {
    ruleErr.value = e?.message || '保存失败'
  }
}
async function setRuleAction(r: Rule, a: Action) {
  if (r.action === a) return
  const prev = r.action
  r.action = a
  try {
    await putRule({ room_id: r.room_id, category: r.category, match_type: r.match_type, pattern: r.pattern, action: a, severity: a === 'IGNORE' ? '' : r.severity || 'medium', note: r.note }, r.id)
    toast.ok(`“${r.note || r.pattern}”改为${ACTION_LABEL[a]}，已推送`)
    await Promise.all([loadRules(), loadHistory()])
  } catch (e: any) {
    r.action = prev
    toast.error(e?.message || '修改失败')
  }
}
async function deleteRule(r: Rule) {
  if (!window.confirm(`删除规则“${r.note || r.pattern}”？删除后立即推送到考试端。`)) return
  try {
    await api.del(base(`/policy/rules/${encodeURIComponent(r.id)}`))
    toast.ok('规则已删除')
    await Promise.all([loadRules(), loadHistory()])
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* ================= 环境学习 ================= */
const samples = ref<Sample[]>([])
const learnView = ref<'pending' | 'done'>('pending')
const lCat = ref<string[]>([])
const lRoom = ref<string[]>([])
const picked = ref<string[]>([])
async function loadSamples() {
  if (!cid.value) return
  try {
    samples.value = await api.get<Sample[]>(base('/learning/samples'))
  } catch (e: any) {
    toast.error(e?.message || '读取学习结果失败')
  }
}
const pendingCount = computed(() => samples.value.filter((s) => s.tag_status === 'UNTAGGED').length)
const shownSamples = computed(() => samples.value.filter((s) =>
  (learnView.value === 'pending' ? s.tag_status === 'UNTAGGED' : s.tag_status !== 'UNTAGGED') &&
  (!lCat.value.length || lCat.value.includes(s.category)) &&
  (!lRoom.value.length || lRoom.value.includes(s.room_id))))
const maxDevices = computed(() => Math.max(1, ...samples.value.map((s) => s.device_count || 0)))
const lastSeen = computed(() => samples.value.reduce((m, s) => (s.last_seen_at > m ? s.last_seen_at : m), ''))

/** 建议：按名称识别常见的远程控制、聊天、AI 网站、虚拟机；只在少数机器上出现的项建议关注；其余忽略。仅供参考。 */
const BLOCK_WORDS: [string, string][] = [
  ['sunlogin', '远程控制'], ['todesk', '远程控制'], ['teamviewer', '远程控制'], ['anydesk', '远程控制'], ['rustdesk', '远程控制'], ['vnc', '远程控制'], ['radmin', '远程控制'], ['向日葵', '远程控制'],
  ['wechat', '即时通讯'], ['weixin', '即时通讯'], ['qq.exe', '即时通讯'], ['tim.exe', '即时通讯'], ['dingtalk', '即时通讯'], ['feishu', '即时通讯'], ['lark', '即时通讯'], ['telegram', '即时通讯'], ['discord', '即时通讯'],
  ['chatgpt', 'AI 问答'], ['openai', 'AI 问答'], ['claude.ai', 'AI 问答'], ['gemini', 'AI 问答'], ['deepseek', 'AI 问答'], ['kimi', 'AI 问答'], ['doubao', 'AI 问答'], ['tongyi', 'AI 问答'], ['yiyan', 'AI 问答'], ['copilot', 'AI 问答'],
  ['vmware', '虚拟机'], ['virtualbox', '虚拟机'], ['vboxsvc', '虚拟机'], ['qemu', '虚拟机'],
]
function suggest(s: Sample): { action: Action; why: string } {
  const text = `${s.fingerprint} ${s.display_value} ${s.signer_or_parent}`.toLowerCase()
  const hit = BLOCK_WORDS.find(([w]) => text.includes(w))
  if (hit) return { action: 'BLOCK', why: `名称像${hit[1]}软件或网站` }
  if (s.category === 'FILE') return { action: 'WATCH', why: '考试机上新出现的文件' }
  if (maxDevices.value >= 5 && s.device_count / maxDevices.value < 0.1) return { action: 'WATCH', why: `只在 ${s.device_count} 台机器上出现` }
  return { action: 'IGNORE', why: '大多数机器上都有' }
}
async function tag(ids: string[], action: Action) {
  if (!ids.length) return
  try {
    const r = await api.post<any>(base('/learning/tag'), { sample_ids: ids, action })
    toast.ok(`${r.tagged} 项已设为${ACTION_LABEL[action]}，已推送到考试端`)
    picked.value = picked.value.filter((id) => !ids.includes(id))
    await Promise.all([loadSamples(), loadRules(), loadHistory(), loadOverview()])
  } catch (e: any) {
    toast.error(e?.message || '处理失败')
  }
}
async function applySuggestions() {
  const list = shownSamples.value.filter((s) => s.tag_status === 'UNTAGGED')
  if (!list.length) return
  const groups: Record<Action, string[]> = { IGNORE: [], WATCH: [], BLOCK: [] }
  for (const s of list) groups[suggest(s).action].push(s.id)
  const desc = (Object.keys(groups) as Action[]).filter((a) => groups[a].length).map((a) => `${ACTION_LABEL[a]} ${groups[a].length} 项`).join('、')
  if (!window.confirm(`按建议处理当前列表中的 ${list.length} 项：${desc}。继续吗？`)) return
  for (const a of Object.keys(groups) as Action[]) if (groups[a].length) await tag(groups[a], a)
}
const allPicked = computed({
  get: () => shownSamples.value.length > 0 && shownSamples.value.every((s) => picked.value.includes(s.id)),
  set: (v: boolean) => (picked.value = v ? shownSamples.value.map((s) => s.id) : []),
})
watch([learnView, lCat, lRoom], () => (picked.value = []))

/* ================= 版本记录 ================= */
const history = ref<HistoryRow[]>([])
const historyOpen = ref(false)
async function loadHistory() {
  if (!cid.value) return
  try {
    history.value = await api.get<HistoryRow[]>(base('/policy/history'))
  } catch {
    history.value = []
  }
}

/* ================= 加载 ================= */
async function loadRooms() {
  try {
    const list = await api.get<Room[]>(`/api/v1/rooms?contest_id=${encodeURIComponent(cid.value)}`)
    rooms.value = (Array.isArray(list) ? list : []).filter((r) => session.allowsRoom(r.id))
  } catch {
    rooms.value = []
  }
}
/* ================= 网络策略方案 ================= */
interface NetPreset extends NetDraft { id: string; name: string; updated_by: string; updated_at: string }
const presets = ref<NetPreset[]>([])
const presetBusy = ref('')
const presetModal = reactive({ show: false, name: '', id: '' })
async function loadPresets() {
  try {
    presets.value = (await api.get<NetPreset[]>(base('/network-policy/presets'))) || []
  } catch {
    presets.value = []
  }
}
function openSavePreset(p?: NetPreset) {
  presetModal.id = p?.id || ''
  presetModal.name = p?.name || ''
  presetModal.show = true
}
async function savePreset() {
  const name = presetModal.name.trim()
  if (!name) {
    toast.warn('请填写方案名称')
    return
  }
  if (badNet.value.length) {
    toast.warn('当前设置中有格式不正确的项，请先修正')
    return
  }
  presetBusy.value = 'save'
  try {
    const body = { name, ...net }
    if (presetModal.id) await api.put(base(`/network-policy/presets/${encodeURIComponent(presetModal.id)}`), body)
    else await api.post(base('/network-policy/presets'), body)
    presetModal.show = false
    toast.ok(`已保存方案“${name}”`)
    await loadPresets()
  } catch (e: any) {
    toast.error(e?.message || '保存失败，请重试')
  } finally {
    presetBusy.value = ''
  }
}
async function applyPreset(p: NetPreset) {
  const target = scopeRoomId.value ? roomName(scopeRoomId.value) : '全部机房'
  const warn = p.enforce_mode === 'DISABLED' ? '\n注意：该方案为“不限制”，会放行所有访问。' : ''
  if (!window.confirm(`将${target}的网络策略切换为方案“${p.name}”，并立即推送到考试机。${warn}\n继续吗？`)) return
  presetBusy.value = p.id
  try {
    const r = await api.post<any>(base(`/network-policy/presets/${encodeURIComponent(p.id)}/apply`), { room_ids: scopeRoomId.value ? [scopeRoomId.value] : [] })
    toast.ok(`已切换为“${p.name}”，已推送到 ${r?.delivered_devices ?? 0} 台在线考试机`)
    await Promise.all([loadOverview(), loadHistory()])
  } catch (e: any) {
    toast.error(e?.message || '切换失败，请重试')
  } finally {
    presetBusy.value = ''
  }
}
function loadPresetIntoDraft(p: NetPreset) {
  net.enforce_mode = p.enforce_mode
  net.allowed_domains = [...(p.allowed_domains || [])]
  net.allowed_urls = [...(p.allowed_urls || [])]
  net.allowed_cidrs = [...(p.allowed_cidrs || [])]
  toast.info(`已载入方案“${p.name}”，修改后点底部“保存并推送”生效`)
}
async function deletePreset(p: NetPreset) {
  if (!window.confirm(`删除方案“${p.name}”？已推送到考试机的策略不受影响。`)) return
  presetBusy.value = p.id
  try {
    await api.del(base(`/network-policy/presets/${encodeURIComponent(p.id)}`))
    await loadPresets()
  } catch (e: any) {
    toast.error(e?.message || '删除失败，请重试')
  } finally {
    presetBusy.value = ''
  }
}

/* ================= 环境学习统一控制 & 策略导入导出 ================= */
const learnScopeRoom = ref('')
const learnBusy = ref(false)
async function controlLearning(action: 'start' | 'stop') {
  if (!cid.value || learnBusy.value) return
  const targetText = learnScopeRoom.value ? roomName(learnScopeRoom.value) : '全部机房'
  if (action === 'start' && !window.confirm(`确定对「${targetText}」在线考试机开启环境学习吗？学习期间将临时放行外部访问以采集样本。`)) return
  learnBusy.value = true
  try {
    const res = await api.post<any>(base('/learning/control'), { action, room_id: learnScopeRoom.value })
    toast.ok(action === 'start'
      ? `已向 ${res.delivered_devices ?? 0} 台在线考试机下发开启环境学习指令`
      : `已向 ${res.delivered_devices ?? 0} 台在线考试机下发结束学习指令，样本将自动回收`)
    setTimeout(() => { void Promise.all([loadOverview(), loadSamples(), loadHistory()]) }, 1200)
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  } finally {
    learnBusy.value = false
  }
}

const policyFileInput = ref<HTMLInputElement | null>(null)
const policyIOBusy = ref(false)
async function exportPolicyBundle() {
  if (!cid.value || policyIOBusy.value) return
  policyIOBusy.value = true
  try {
    const q = scopeRoomId.value ? `?room_id=${encodeURIComponent(scopeRoomId.value)}` : ''
    const data = await api.get<any>(base(`/policy/export${q}`))
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `考试端策略-${contest.currentContest?.short_code || cid.value}${scopeRoomId.value ? `-${roomName(scopeRoomId.value)}` : ''}.json`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    toast.ok('已导出考试端完整策略包（含网络白名单、监控规则与界面设置）')
  } catch (e: any) {
    toast.error(e?.message || '导出策略失败')
  } finally {
    policyIOBusy.value = false
  }
}
async function onPickPolicyFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f || !cid.value) return
  policyIOBusy.value = true
  try {
    const parsed = JSON.parse(await f.text())
    if (!parsed || (!parsed.network_policy && !parsed.rules && !parsed.client_ui_config)) {
      throw new Error('不是有效的考试端策略文件')
    }
    const targetLabel = scopeRoomId.value ? roomName(scopeRoomId.value) : '全部机房'
    if (!window.confirm(`确定将「${f.name}」导入到「${targetLabel}」并立即推送到在线考试机吗？`)) return
    const res = await api.post<any>(base('/policy/import'), {
      room_id: scopeRoomId.value,
      network_policy: parsed.network_policy,
      rules: parsed.rules || [],
      client_ui_config: parsed.client_ui_config || undefined,
    })
    toast.ok(`策略导入成功（规则 ${res.imported_rules ?? 0} 条，已推送 ${res.delivered_devices ?? 0} 台在线设备）`)
    await contest.refreshContests()
    await loadAll()
  } catch (e: any) {
    toast.error(e instanceof SyntaxError ? 'JSON 文件格式错误' : e?.message || '导入策略失败')
  } finally {
    policyIOBusy.value = false
  }
}

async function loadAll() {
  if (!cid.value) return
  loadUi()
  await loadRooms()
  await Promise.all([loadOverview(), loadRules(), loadSamples(), loadHistory(), loadPresets()])
}
watch(cid, loadAll, { immediate: true })

const roomOpts = computed(() => rooms.value.map((r) => ({ value: r.id, label: r.name })))
const chipLabel = (name: string, sel: string[], opts: { value: string; label: string }[]) =>
  sel.length ? `${name}：${sel.length === 1 ? opts.find((o) => o.value === sel[0])?.label || sel[0] : `${sel.length} 项`}` : name
const catOpts: { value: Cat; label: string }[] = (Object.keys(CAT_LABEL) as Cat[]).map((v) => ({ value: v, label: CAT_LABEL[v] }))
const actOpts = ACTION_OPTS
const ruleFilters = [
  { name: '类型', model: fCat, opts: catOpts },
  { name: '处理方式', model: fAct, opts: actOpts },
]
const learnFilters = computed(() => [
  { name: '类型', model: lCat, opts: catOpts },
  { name: '机房', model: lRoom, opts: [...new Set(samples.value.map((s) => s.room_id))].map((id) => ({ value: id, label: id ? roomName(id) : '未分机房' })) },
])
</script>

<template>
  <div class="page">
    <PageHeader title="考试端策略" crumb="赛前准备">
      <template #actions>
        <span v-if="overview?.last_push" class="text-[13px] text-ink-3">
          当前版本 <span class="num">v{{ overview.last_push.version }}</span> · {{ fmtTime(overview.last_push.at) }} 由 {{ overview.last_push.actor }} 推送
        </span>
        <span v-else-if="overview && !overview.network_saved" class="text-[13px] text-ink-3">网络访问策略尚未推送过</span>
        <input ref="policyFileInput" type="file" accept=".json,application/json" class="hidden" @change="onPickPolicyFile" />
        <button type="button" class="btn" :disabled="!cid || policyIOBusy" @click="exportPolicyBundle"><Download :size="15" />导出策略</button>
        <button v-if="canEdit" type="button" class="btn" :disabled="!cid || policyIOBusy" @click="policyFileInput?.click()"><Upload :size="15" />导入策略</button>
        <button type="button" class="btn" @click="historyOpen = true"><History :size="15" />版本记录</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <div v-else class="card">
      <div class="tabs" role="tablist">
        <button v-for="t in ([['net', '网络访问', null], ['mon', '行为监控', rules.length], ['ui', '考试端界面', null], ['learn', '环境学习', pendingCount]] as const)"
          :key="t[0]" type="button" role="tab" class="tab" :class="{ active: tab === t[0] }" :aria-selected="tab === t[0]" @click="tab = t[0]">
          {{ t[1] }}<span v-if="t[2] !== null" class="count">{{ t[2] }}</span>
        </button>
      </div>

      <!-- 网络访问 -->
      <div v-show="tab === 'net'" class="card-body">
        <div v-if="overview && !overview.network_saved && scope === 'all'" class="alert alert-info mb-4">
          <Info :size="16" />这场赛事还没有推送过网络访问策略，下面是系统默认值，考试端目前按默认值执行。确认后点“保存并推送”。
        </div>
        <div class="form-row">
          <div class="label">生效范围</div>
          <div class="flex flex-col gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <Segmented v-model="scopeModel" :options="[{ value: 'all', label: '全部机房' }, { value: 'room', label: '指定机房' }]" aria-label="生效范围" />
              <NSelect class="w-[200px]!" v-if="scope === 'room'" v-model:value="scopeRoomModel" :options="roomOpts" placeholder="选择机房" size="small" />
            </div>
            <span v-if="scope === 'room' && scopeRoomId" class="hint">
              <template v-if="overview?.room_override">{{ roomName(scopeRoomId) }} 使用单独的设置。<button v-if="canEdit" type="button" class="btn-text" @click="removeRoomOverride">改回使用全部机房策略</button></template>
              <template v-else>{{ roomName(scopeRoomId) }} 目前使用全部机房的策略；在这里修改并推送后，该机房改用单独的设置。</template>
            </span>
            <span v-else-if="overview?.override_rooms?.length" class="hint">{{ overview.override_rooms.map(roomName).join('、') }} 使用单独的设置，不受这里影响。</span>
            <span class="hint">考试端与平台自身的通信始终放行，无需添加。</span>
          </div>
        </div>
        <div class="form-row">
          <div class="label">策略方案<small>一键切换</small></div>
          <div class="flex flex-col gap-2">
            <div v-if="presets.length" class="flex flex-col gap-1.5">
              <div v-for="p in presets" :key="p.id" class="preset-row">
                <div class="min-w-0 flex-1">
                  <span class="font-medium">{{ p.name }}</span>
                  <span class="ml-2 text-[13px] text-ink-3">{{ MODES.find((m) => m.v === p.enforce_mode)?.t || p.enforce_mode }} · {{ p.allowed_domains?.length || 0 }} 个网站</span>
                </div>
                <template v-if="canEdit">
                  <button type="button" class="btn btn-sm" :disabled="!!presetBusy" @click="applyPreset(p)">
                    <Send :size="13" />切换到{{ scopeRoomId ? roomName(scopeRoomId) : '全部机房' }}
                  </button>
                  <button type="button" class="btn btn-text btn-sm" @click="loadPresetIntoDraft(p)">载入编辑</button>
                  <button type="button" class="btn btn-text btn-sm" title="用当前设置覆盖该方案" @click="openSavePreset(p)"><Pencil :size="13" /></button>
                  <button type="button" class="btn btn-text btn-sm" title="删除方案" :disabled="presetBusy === p.id" @click="deletePreset(p)"><Trash2 :size="13" /></button>
                </template>
              </div>
            </div>
            <span v-else class="hint">还没有方案。可把下方设置存为“热身赛”“正式比赛”等方案，比赛中一键切换，也可在指令向导中按机房切换。</span>
            <div v-if="canEdit"><button type="button" class="btn btn-sm" @click="openSavePreset()"><Plus :size="13" />把当前设置存为方案</button></div>
          </div>
        </div>
        <div class="form-row">
          <div class="label">执行方式</div>
          <div class="grid grid-cols-3 gap-2.5 max-[900px]:grid-cols-1">
            <button v-for="m in MODES" :key="m.v" type="button" class="option-card" :class="{ active: net.enforce_mode === m.v }" :disabled="!canEdit" @click="net.enforce_mode = m.v">
              <span class="radio" /><span class="text-left"><span class="block font-medium">{{ m.t }}</span><span class="block text-[13px] text-ink-3">{{ m.d }}</span></span>
            </button>
          </div>
        </div>
        <div class="form-row">
          <div class="label">管控内核<small>防火墙与代理双保险</small></div>
          <div class="grid grid-cols-3 gap-2.5 max-[900px]:grid-cols-1">
            <button v-for="bm in BACKEND_MODES" :key="bm.v" type="button" class="option-card" :class="{ active: net.enforce_backend === bm.v }" :disabled="!canEdit" @click="net.enforce_backend = bm.v">
              <span class="radio" /><span class="text-left"><span class="block font-medium">{{ bm.t }}</span><span class="block text-[13px] text-ink-3">{{ bm.d }}</span></span>
            </button>
          </div>
        </div>
        <div class="form-row">
          <div class="label">允许访问的网站<small>支持 *.example.com</small></div>
          <div class="field">
            <ChipInput v-model="net.allowed_domains" :validate="validDomain" :disabled="!canEdit" placeholder="输入网址后回车，或粘贴多行" />
            <span v-if="badNet.some((b) => b[0] === '网站')" class="error">
              {{ badNet.filter((b) => b[0] === '网站').length }} 项格式不正确：{{ badNet.filter((b) => b[0] === '网站').map((b) => b[1]).join('、') }}（只填域名，不带 http:// 和路径）
            </span>
          </div>
        </div>
        <div class="form-row">
          <div class="label">只允许特定路径<small>可选</small></div>
          <div class="field">
            <ChipInput v-model="net.allowed_urls" :validate="(v) => URL_RE.test(v)" :disabled="!canEdit" placeholder="如 docs.python.org/3/" />
            <span v-if="badNet.some((b) => b[0] === '路径')" class="error">格式不正确：{{ badNet.filter((b) => b[0] === '路径').map((b) => b[1]).join('、') }}（需要包含域名和路径）</span>
            <span v-else class="hint">填写后，该网站只能访问这些路径之下的页面。</span>
          </div>
        </div>
        <div class="form-row">
          <div class="label">允许的内网地址<small>可选</small></div>
          <div class="field">
            <ChipInput v-model="net.allowed_cidrs" :validate="validCidr" :disabled="!canEdit" placeholder="如 10.30.2.10 或 10.30.2.0/24" />
            <span v-if="badNet.some((b) => b[0] === '内网地址')" class="error">格式不正确：{{ badNet.filter((b) => b[0] === '内网地址').map((b) => b[1]).join('、') }}</span>
          </div>
        </div>
        <div class="form-row">
          <div class="label">账号一致性核验<small>页面元素姓名匹配</small></div>
          <div class="flex flex-col gap-2">
            <label class="check">
              <input v-model="net.dom_check.enabled" type="checkbox" :disabled="!canEdit" />
              自动提取评测页面登录用户信息并与机位绑定选手/OJ账号比对（检录前仅记录，检录后不一致立即告警）
            </label>
            <div v-if="net.dom_check.enabled" class="field">
              <ChipInput v-model="net.dom_check.selectors" :disabled="!canEdit" placeholder="输入页面用户名称元素的 CSS 选择器后回车，如 .navbar-user" />
              <span class="hint">考试端加载网页后只读匹配以上选择器中的姓名、名称、学号或评测账号，不修改原网页内容。</span>
            </div>
          </div>
        </div>
        <div class="form-row">
          <div class="label">上次推送结果</div>
          <div v-if="!push.total" class="pt-1.5 text-[13px] text-ink-3">{{ scopeRoomId ? '该机房' : '本赛事' }}还没有考试机登记。</div>
          <div v-else>
            <div class="flex flex-wrap items-center gap-2">
              <span class="status" :class="push.applied === push.total ? 'ok' : 'warn'">已生效 <b class="num">{{ push.applied }}</b> / {{ push.total }} 台</span>
              <RouterLink v-if="push.applied < push.total" :to="devicesLink">查看 {{ push.total - push.applied }} 台未生效</RouterLink>
            </div>
            <div class="progress mt-2 max-w-[360px]!" :class="push.applied === push.total ? 'ok' : 'warn'"><i :style="{ width: pushPct + '%' }" /></div>
            <div v-if="overview?.failing?.length" class="mt-2 text-xs text-ink-3">
              {{ overview.failing.slice(0, 5).map((f: any) => `${f.seat_code || f.client_id}（${STATE_LABEL[f.state] || f.state}）`).join('、') }}{{ overview.failing.length > 5 ? ` 等 ${overview.failing.length} 台` : '' }}。离线设备上线后会自动更新。
            </div>
          </div>
        </div>
      </div>

      <!-- 行为监控 -->
      <div v-show="tab === 'mon'">
        <div class="toolbar">
          <NInput class="w-[240px]!" v-model:value="ruleKw" clearable placeholder="搜索规则">
            <template #prefix><Search :size="15" class="text-ink-4" /></template>
          </NInput>
          <NPopover v-for="f in ruleFilters" :key="f.name" trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
                {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
              </button>
            </template>
            <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
              <div class="flex flex-col gap-2 py-1"><NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" /></div>
            </NCheckboxGroup>
          </NPopover>
          <div class="grow" />
          <button v-if="canEdit" type="button" class="btn btn-primary btn-sm" @click="openRule()"><Plus :size="14" />新建规则</button>
        </div>
        <div class="alert alert-info mx-4 mb-3">
          <Info :size="16" />考试端目前只按“程序”类规则检查运行中的进程；“网站”“文件”类规则会保存并下发，但考试端暂不据此拦截，网站请用“网络访问”白名单控制。规则修改后立即推送。
        </div>
        <table class="table">
          <thead><tr><th>规则</th><th>类型</th><th>范围</th><th>处理方式</th><th>告警级别</th><th>学习时出现在</th><th class="cell-actions" /></tr></thead>
          <tbody>
            <tr v-for="r in shownRules" :key="r.id">
              <td>
                <div class="primary-text">{{ r.note || r.pattern }}</div>
                <div class="secondary-text mono">{{ MATCH_LABEL[r.match_type] || r.match_type }}：{{ r.pattern }}</div>
              </td>
              <td>{{ CAT_LABEL[r.category] || r.category }}</td>
              <td>{{ roomName(r.room_id) }}</td>
              <td>
                <div class="segmented seg-sm">
                  <button v-for="a in ACTION_OPTS" :key="a.value" type="button" :class="[a.value.toLowerCase(), { active: r.action === a.value }]" :disabled="!canEdit" @click="setRuleAction(r, a.value)">{{ a.label }}</button>
                </div>
              </td>
              <td><span v-if="r.severity" class="tag" :class="SEV_TAG[r.severity]">{{ SEV_LABEL[r.severity] }}</span><span v-else class="tag tag-idle">—</span></td>
              <td class="num">{{ r.seen_devices ? `${r.seen_devices} 台` : '—' }}</td>
              <td class="cell-actions">
                <template v-if="canEdit">
                  <button type="button" class="icon-btn" title="编辑" @click="openRule(r)"><Pencil :size="14" /></button>
                  <button type="button" class="icon-btn" title="删除" @click="deleteRule(r)"><Trash2 :size="14" /></button>
                </template>
              </td>
            </tr>
            <tr v-if="!shownRules.length"><td colspan="7" class="py-8 text-center text-ink-3">{{ rules.length ? '没有符合条件的规则' : '还没有监控规则。可以新建，或在“环境学习”中把收集到的项目设为关注 / 阻止。' }}</td></tr>
          </tbody>
        </table>
      </div>

      <!-- 考试端界面 -->
      <div v-show="tab === 'ui'" class="card-body">
        <div class="grid gap-8 grid-cols-[minmax(0,_1fr)_420px]!">
          <div>
            <div class="form-row">
              <div class="label">顶栏显示</div>
              <div class="flex flex-col gap-2.5 pt-1.5">
                <label v-for="o in UI_SHOW" :key="o.k" class="check"><input v-model="ui[o.k]" type="checkbox" :disabled="!canEdit" />{{ o.t }}</label>
              </div>
            </div>
            <div class="form-row">
              <div class="label">选手可用功能</div>
              <div class="flex flex-col gap-2.5 pt-1.5">
                <label v-for="o in UI_FEAT" :key="o.k" class="check"><input v-model="ui[o.k]" type="checkbox" :disabled="!canEdit" />{{ o.t }}<span v-if="'d' in o" class="text-xs text-ink-3">{{ o.d }}</span></label>
              </div>
            </div>
            <div class="form-row">
              <div class="label">默认主页地址</div>
              <div class="field">
                <input v-model="ui.default_home_url" class="input mono" :disabled="!canEdit" placeholder="如 https://acm.creative3605.com/contest/1001（留空则取网络白名单首个地址）" />
                <span class="hint">考试端打开时默认加载该地址，点击浏览器工具栏「主页」按钮也会跳转至此地址。</span>
              </div>
            </div>
            <div class="form-row">
              <div class="label">主题</div>
              <Segmented v-model="ui.theme" :options="[{ value: 'light', label: '浅色' }, { value: 'dark', label: '深色' }]" aria-label="主题" />
            </div>
            <div class="form-row">
              <div class="label" />
              <span class="hint">以上是考试端目前支持的设置，保存后推送到所有在线考试机。与“赛事设置 · 考试端界面”是同一份配置。</span>
            </div>
          </div>
          <div>
            <div class="mb-2 text-[13px] font-medium text-ink-2">预览</div>
            <div class="ui-preview" :class="{ dark: ui.theme === 'dark' }">
              <div class="bar">
                <span v-if="ui.show_contestant_info" class="seatno">机位号</span>
                <span v-if="ui.show_contestant_info">{{ terms.entryName }} · 学校</span>
                <span v-if="ui.show_avatar" class="avatars"><i /><i /><i /></span>
                <span class="grow" />
                <span v-if="ui.enable_statements" class="tag">题面</span>
                <span v-if="ui.enable_overview" class="tag">机房概览</span>
                <span v-if="ui.show_qr" class="qr" title="机位二维码" />
              </div>
              <div class="content">评测系统页面</div>
            </div>
          </div>
        </div>
      </div>

      <!-- 环境学习 -->
      <div v-show="tab === 'learn'">
        <div class="card-body border-b border-line">
          <div class="flex flex-wrap items-center gap-6">
            <div class="min-w-0 grow">
              <div class="font-semibold">环境学习（控制中心统一开启与结束）</div>
              <div class="mt-0.5 text-[13px] text-ink-3">赛前由控制中心统一开启干净样机的环境学习，自动收集正常出现的程序、网站和文件；考试端不再提供手动开启学习入口。</div>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span v-if="overview?.learning_active_devices" class="status warn">学习中 <b class="num">{{ overview.learning_active_devices }}</b> 台</span>
              <span v-else-if="samples.length" class="status info">已收集 <b class="num">{{ samples.length }}</b> 项 · 最近上传 {{ fmtTime(lastSeen) }}</span>
              <span v-else class="status">还没有学习结果</span>
              <template v-if="canEdit">
                <NSelect class="w-[160px]!" v-model:value="learnScopeRoom" :options="[{ value: '', label: '全部机房' }, ...roomOpts]" size="small" />
                <button type="button" class="btn btn-primary btn-sm" :disabled="learnBusy" @click="controlLearning('start')"><Play :size="14" />开启环境学习</button>
                <button type="button" class="btn btn-sm" :disabled="learnBusy" @click="controlLearning('stop')"><Square :size="14" />结束学习并回收</button>
              </template>
            </div>
          </div>
        </div>
        <div class="toolbar">
          <Segmented v-model="learnView" :options="[{ value: 'pending', label: `待处理 ${pendingCount}` }, { value: 'done', label: `已处理 ${samples.length - pendingCount}` }]" aria-label="处理状态" />
          <NPopover v-for="f in learnFilters" :key="f.name" trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
                {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
              </button>
            </template>
            <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
              <div class="flex flex-col gap-2 py-1"><NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" /></div>
            </NCheckboxGroup>
          </NPopover>
          <div class="grow" />
          <button v-if="canEdit && learnView === 'pending'" type="button" class="btn btn-sm" :disabled="!shownSamples.length" @click="applySuggestions">全部按建议处理</button>
        </div>
        <table class="table">
          <thead>
            <tr>
              <th class="cell-check"><input v-model="allPicked" type="checkbox" :disabled="!canEdit" aria-label="全选" /></th>
              <th>名称</th><th>类型</th><th>机房</th><th>出现在</th><th>建议</th><th class="cell-actions">处理方式</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in shownSamples" :key="s.id">
              <td class="cell-check"><input v-model="picked" type="checkbox" :value="s.id" :disabled="!canEdit" /></td>
              <td>
                <div class="primary-text">{{ s.display_value || s.fingerprint }}</div>
                <div class="secondary-text mono">{{ s.fingerprint }}{{ s.signer_or_parent ? ` · ${s.category === 'WEB' ? '由 ' + s.signer_or_parent + ' 访问' : s.signer_or_parent}` : '' }}</div>
              </td>
              <td>{{ CAT_LABEL[s.category] || s.category }}</td>
              <td>{{ s.room_id ? roomName(s.room_id) : '—' }}</td>
              <td class="num">{{ s.device_count }} 台</td>
              <td><span class="tag" :class="{ IGNORE: 'tag-ok', WATCH: 'tag-warn', BLOCK: 'tag-danger' }[suggest(s).action]" :title="suggest(s).why">{{ ACTION_LABEL[suggest(s).action] }}</span></td>
              <td class="cell-actions">
                <div class="segmented seg-sm">
                  <button v-for="a in ACTION_OPTS" :key="a.value" type="button" :class="[a.value.toLowerCase(), { active: s.tag_status === a.value }]" :disabled="!canEdit" @click="tag([s.id], a.value)">{{ a.label }}</button>
                </div>
              </td>
            </tr>
            <tr v-if="!shownSamples.length"><td colspan="7" class="py-8 text-center text-ink-3">{{ learnView === 'pending' ? (samples.length ? '没有待处理的项目' : '还没有学习结果') : '还没有处理过的项目' }}</td></tr>
          </tbody>
        </table>
        <div class="px-4 py-3 text-xs text-ink-3">“建议”根据名称和出现的机器数量给出，仅供参考，请逐项确认。</div>
      </div>
    </div>

    <div v-if="changeCount" class="save-bar">
      <span class="status warn">有 {{ changeCount }} 项未推送的修改：{{ [netDirty ? `网络访问（${roomName(scopeRoomId)}）` : '', uiDirty ? '考试端界面' : ''].filter(Boolean).join('、') }}</span>
      <div class="grow" />
      <button type="button" class="btn" :disabled="saving" @click="discard">放弃修改</button>
      <button v-if="canEdit" type="button" class="btn btn-primary" :disabled="saving" @click="saveAll"><Send :size="15" />{{ saving ? '推送中…' : '保存并推送' }}</button>
    </div>

    <BulkBar :count="picked.length" @clear="picked = []">
      <button v-for="a in ACTION_OPTS" :key="a.value" type="button" class="btn btn-sm" @click="tag([...picked], a.value)">设为{{ a.label }}</button>
    </BulkBar>

    <!-- 规则编辑 -->
    <NModal v-model:show="ruleModal">
      <div class="modal-box">
        <div class="modal-head">
          <div><h3>{{ ruleForm.id ? '编辑规则' : '新建规则' }}</h3><p>保存后立即推送到对应范围内的考试机。</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="ruleModal = false"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <div class="form-grid">
            <div class="field span-2"><label>规则名称</label><input v-model="ruleForm.note" class="input" placeholder="如 远程控制软件（选填，不填则显示匹配内容）" /></div>
            <div class="field">
              <label>类型</label>
              <Segmented v-model="ruleForm.category" :options="catOpts" aria-label="类型" />
            </div>
            <div class="field">
              <label>生效范围</label>
              <NSelect v-model:value="ruleForm.room_id" :options="[{ value: '', label: '全部机房' }, ...roomOpts]" />
            </div>
            <div class="field">
              <label>匹配方式</label>
              <NSelect v-model:value="ruleForm.match_type" :options="Object.entries(MATCH_LABEL).map(([value, label]) => ({ value, label }))" />
            </div>
            <div class="field">
              <label class="req">匹配内容</label>
              <input v-model="ruleForm.pattern" class="input mono" :class="{ 'input-error': ruleErr && !ruleForm.pattern.trim() }" :placeholder="ruleForm.category === 'PROCESS' ? '如 sunloginclient.exe' : ruleForm.category === 'WEB' ? '如 chatgpt.com' : '如 E:\\templates\\'" />
            </div>
            <div class="field">
              <label>处理方式</label>
              <Segmented v-model="ruleForm.action" :options="ACTION_OPTS" aria-label="处理方式" />
            </div>
            <div v-if="ruleForm.action !== 'IGNORE'" class="field">
              <label>告警级别</label>
              <Segmented v-model="ruleForm.severity" :options="[{ value: 'high', label: '高危' }, { value: 'medium', label: '中' }, { value: 'low', label: '低' }]" aria-label="告警级别" />
            </div>
            <div class="field span-2">
              <span class="hint">程序名不区分大小写。{{ ruleForm.category !== 'PROCESS' ? '注意：考试端暂不按网站、文件类规则拦截。' : '' }}</span>
              <span v-if="ruleErr" class="error">{{ ruleErr }}</span>
            </div>
          </div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="ruleModal = false">取消</button><button type="button" class="btn btn-primary" @click="saveRule">保存并推送</button></div></div>
      </div>
    </NModal>

    <!-- 版本记录 -->
    <NModal v-model:show="historyOpen">
      <div class="modal-box lg">
        <div class="modal-head">
          <div><h3>版本记录</h3><p>考试端策略的每次推送，最近 200 条。</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="historyOpen = false"><X :size="16" /></button>
        </div>
        <div class="modal-body max-h-[60vh]! overflow-y-auto p-0">
          <table class="table">
            <thead><tr><th>时间</th><th>内容</th><th>范围</th><th>说明</th><th>操作人</th></tr></thead>
            <tbody>
              <tr v-for="h in history" :key="h.id">
                <td class="num whitespace-nowrap">{{ fmtTime(h.created_at) }}</td>
                <td class="whitespace-nowrap">{{ KIND_LABEL[h.kind] || h.kind }}<span v-if="h.kind === 'network' && h.version" class="num text-ink-3"> v{{ h.version }}</span></td>
                <td class="whitespace-nowrap">{{ h.room_id ? h.room_name : '全部机房' }}</td>
                <td>{{ h.summary }}</td>
                <td class="whitespace-nowrap">{{ h.actor }}</td>
              </tr>
              <tr v-if="!history.length"><td colspan="5" class="py-8 text-center text-ink-3">还没有推送记录</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </NModal>

    <!-- 保存策略方案 -->
    <NModal v-model:show="presetModal.show">
      <div class="modal-box">
        <div class="modal-head">
          <div>
            <h3>{{ presetModal.id ? '覆盖策略方案' : '存为策略方案' }}</h3>
            <p>保存当前页面上的执行方式与白名单（{{ MODES.find((m) => m.v === net.enforce_mode)?.t }} · {{ net.allowed_domains.length }} 个网站）。保存不会推送到考试机。</p>
          </div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="presetModal.show = false"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <NInput v-model:value="presetModal.name" maxlength="30" placeholder="如：热身赛、正式比赛、装机调试" @keydown.enter="savePreset" />
        </div>
        <div class="modal-foot">
          <div class="right">
            <button type="button" class="btn" @click="presetModal.show = false">取消</button>
            <button type="button" class="btn btn-primary" :disabled="presetBusy === 'save'" @click="savePreset">保存方案</button>
          </div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.preset-row { display: flex; align-items: center; gap: 6px; padding: 8px 12px; border: 1px solid var(--border); border-radius: 8px; flex-wrap: wrap; }
.tabs { display: flex; gap: 4px; padding: 0 16px; border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab { border: 0; background: transparent; padding: 12px 10px; font-size: 14px; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px; white-space: nowrap; }
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-family: var(--font-num); font-size: 12px; color: var(--text-3); margin-left: 4px; }
.form-row { display: grid; grid-template-columns: 180px minmax(0, 1fr); gap: 16px; padding: 14px 0; border-bottom: 1px solid var(--border); }
.form-row:last-child { border-bottom: 0; }
.form-row .label { font-size: 14px; font-weight: 500; color: var(--text-1); padding-top: 6px; }
.form-row .label small { display: block; font-size: 12px; font-weight: 400; color: var(--text-3); margin-top: 2px; }
.field .error { font-size: 12px; color: var(--danger); }
.hint { font-size: 12px; color: var(--text-3); }
.option-card .radio { width: 16px; height: 16px; border-radius: 50%; border: 1.5px solid var(--gray-300); flex: none; margin-top: 2px; box-sizing: border-box; }
.option-card.active .radio { border: 5px solid var(--brand-500); }
.option-card:disabled { cursor: default; }
.check { display: inline-flex; align-items: center; gap: 8px; font-size: 14px; color: var(--text-1); cursor: pointer; }
.seg-sm button { height: 24px; padding: 0 10px; font-size: 12px; }
.seg-sm button.active.ignore { color: var(--text-2); }
.seg-sm button.active.watch { color: var(--warn); }
.seg-sm button.active.block { color: var(--danger); }
.btn-text { border: 0; background: transparent; color: var(--brand-600); cursor: pointer; padding: 0; font-size: 12px; }
.alert { display: flex; align-items: flex-start; gap: 8px; }
.ui-preview { border-radius: 10px; border: 1px solid var(--border); overflow: hidden; background: var(--gray-50); }
.ui-preview .bar { height: 40px; background: var(--bg-surface); border-bottom: 1px solid var(--border); display: flex; align-items: center; padding: 0 14px; gap: 10px; font-size: 13px; }
.ui-preview .seatno { font-family: var(--font-num); font-weight: 600; font-size: 15px; }
.ui-preview .avatars { display: inline-flex; }
.ui-preview .avatars i { width: 20px; height: 20px; border-radius: 50%; background: var(--gray-200); border: 2px solid var(--bg-surface); margin-left: -6px; }
.ui-preview .qr { width: 24px; height: 24px; border-radius: 4px; background: repeating-linear-gradient(45deg, var(--gray-700) 0 3px, var(--bg-surface) 3px 6px); }
.ui-preview .content { height: 200px; display: grid; place-items: center; color: var(--text-4); font-size: 13px; }
.ui-preview.dark { background: var(--gray-900); border-color: var(--gray-700); }
.ui-preview.dark .bar { background: var(--gray-800); border-color: var(--gray-700); color: var(--gray-100); }
.ui-preview.dark .content { color: var(--gray-400); }
.save-bar { position: sticky; bottom: 16px; margin-top: 16px; display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 20px; border-radius: 12px; background: var(--gray-900); color: #fff; box-shadow: var(--shadow-xl); z-index: 5; }
.save-bar .btn { background: rgba(255, 255, 255, 0.08); border-color: rgba(255, 255, 255, 0.16); color: #fff; }
.save-bar .btn-primary { background: var(--brand-500); border-color: var(--brand-500); }
@media (max-width: 1100px) {
  .form-row { grid-template-columns: 1fr; gap: 8px; }
  .card-body > .grid { grid-template-columns: 1fr !important; }
}
</style>
