<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NDrawer, NDrawerContent, NModal, NSelect, NSwitch } from 'naive-ui'
import { Check, ChevronDown, ChevronRight, ChevronUp, ExternalLink, GripVertical, Layers, Megaphone, Pause, Play, Plus, RefreshCw, Trash2, Upload, X } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useToast } from '@/app/ui/toast'
import { formatNumber } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import ScreenThumb from '@/components/ScreenThumb.vue'

/**
 * 原型 console-screens.html（大屏播控）。
 * 每个屏组按赛程阶段自动执行节目单（服务端按墙上时钟计算当前项，同组大屏同步轮播）；
 * 导播先预览再“切出”，切出后屏组进入“手动中”，可一键回到自动。优先级：紧急广播 > 插播 > 手动切出 > 节目单。
 * 滚榜与颁奖仍在“滚榜与颁奖”页播控，下发后优先于节目单。
 */
interface Asset { id: string; kind: string; name: string; url: string; text: string; size: number; duration: number; sponsor_tier: string; created_at: string }
interface RdItem { scene: string; asset_id?: string; dur: number }
interface Showing { scene: string; asset?: Asset; idx: number; total: number; until: number }
interface Group {
  id: string; name: string; visibility: string; mode: string; paused: boolean; rundown: Record<string, RdItem[]>; events: Record<string, boolean>
  data_source?: string; event_calc?: string; theme_style?: 'classic' | 'icpc_live'; source_name?: string
  showing: Showing; insert: { mode: string; until: number; asset: Asset } | null; screens: number; online: number
}
interface HighlightEvent {
  id: string; kind: string; team_id: string; team_name: string; org: string; problem_id?: string; label?: string; rgb?: string; count?: number; prev_team_name?: string; minute: number
}
interface Screen { id: string; name: string; screen_type: string; group_id: string; current_scene: string; resolution: string; last_seen_at: string; online: boolean; showing: Showing }

const route = useRoute()
const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const toast = useToast()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const STAGES: { key: string; label: string }[] = [
  { key: 'idle', label: '筹备 / 待机' }, { key: 'checkin', label: '检录' }, { key: 'countdown', label: '开赛前 10 分钟' },
  { key: 'running', label: '进行中' }, { key: 'frozen', label: '已封榜' }, { key: 'ended', label: '已结束' },
]
const STAGE_NAME = Object.fromEntries(STAGES.map((s) => [s.key, s.label]))
const SCENES = [
  { k: 'seat_map', n: '寻座地图' }, { k: 'countdown', n: '开赛倒计时' }, { k: 'scoreboard', n: '实时榜单' }, { k: 'frozen', n: '封榜画面' },
  { k: 'balloon_map', n: '机位气球图' }, { k: 'fb_wall', n: '一血墙' }, { k: 'stats', n: '题目统计' }, { k: 'notice', n: '公告' }, { k: 'sponsor', n: '赞助商墙' }, { k: 'asset', n: '素材 / 宣传片' },
]
const AUTO_EVENTS = [
  { k: 'first_blood', n: '一血', d: '某题全场第一个通过' },
  { k: 'first_solve', n: '破零', d: '通过第一道题（角标提示）' },
  { k: 'multi_kill', n: '三杀 / 四杀 / 五杀', d: '连续通过 3、4、5 道新题，中间没有错误提交' },
  { k: 'ak', n: 'AK', d: '通过全部题目' },
  { k: 'persist', n: '坚持不懈', d: '同一题提交到第 10、20、30、40、50 次以上才通过' },
  { k: 'take_lead', n: '遥遥领先', d: '超过原第一名登顶榜首' },
  { k: 'balloon_map', n: '机位气球图动画', d: '机位气球图上的升空 / 胀破动画' },
]
const NAME: Record<string, string> = { ...Object.fromEntries(SCENES.map((s) => [s.k, s.n])), idle: '待机画面', resolver: '滚榜揭晓', ceremony: '颁奖典礼', command: '指挥大屏', external_resolver: '外部滚榜' }
const KIND_LABEL: Record<string, string> = { kv: '主视觉', poster: '海报', sponsor: '赞助商', video: '宣传片', notice: '公告' }
const TIER_LABEL: Record<string, string> = { title: '冠名', gold: '金牌', silver: '银牌' }
const INS_MODE: Record<string, string> = { full: '全屏', pip: '画中画', ticker: '底部横幅' }

const stage = ref('idle')
const groups = ref<Group[]>([])
const screens = ref<Screen[]>([])
const assets = ref<Asset[]>([])
const highlights = ref<HighlightEvent[]>([])
const emergency = ref('')
const loaded = ref(false)
const assetById = computed(() => new Map(assets.value.map((a) => [a.id, a])))

async function load() {
  if (!cid.value) return
  try {
    const r = await api.get<any>(base('/screen-control'))
    stage.value = r.stage
    groups.value = r.groups || []
    screens.value = r.screens || []
    assets.value = r.assets || []
    highlights.value = [...(r.highlights || [])].reverse()
    emergency.value = r.emergency || ''
    if (!selected.value.length || !selected.value.every((id) => groups.value.some((g) => g.id === id))) {
      selected.value = groups.value.length ? [groups.value[0].id] : []
    }
    if (!rdGroup.value || !groups.value.some((g) => g.id === rdGroup.value)) rdGroup.value = groups.value[0]?.id || ''
    loaded.value = true
  } catch (e: any) {
    toast.error(e?.message || '读取播控状态失败')
  }
}
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => { if (!document.hidden) load() }, 3000)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => { clearInterval(timer); window.removeEventListener('keydown', onKey) })

/* ---------- 标签 ---------- */
type Tab = 'console' | 'rundown' | 'assets' | 'devices'
const tab = ref<Tab>(['console', 'rundown', 'assets', 'devices'].includes(route.query.tab as string) ? (route.query.tab as Tab) : 'console')
watch(tab, (t) => router.replace({ query: { ...route.query, tab: t === 'console' ? undefined : t } }))

async function act(body: Record<string, unknown>, okMsg?: string) {
  try {
    await api.post(base('/screen-groups/action'), body)
    if (okMsg) toast.ok(okMsg)
    await load()
    return true
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
    return false
  }
}

/* ---------- 播控台 ---------- */
const selected = ref<string[]>([])
const selGroups = computed(() => groups.value.filter((g) => selected.value.includes(g.id)))
const first = computed(() => selGroups.value[0] || null)
function clickGroup(g: Group, ev: MouseEvent) {
  if (ev.ctrlKey || ev.metaKey || ev.shiftKey) {
    if (selected.value.includes(g.id)) {
      if (selected.value.length > 1) selected.value = selected.value.filter((x) => x !== g.id)
    } else selected.value = [...selected.value, g.id]
  } else selected.value = [g.id]
}
function modeText(g: Group) {
  const sh = g.showing
  if (sh.scene === 'resolver' || sh.scene === 'ceremony') return { cls: 'mode-manual', dot: '滚榜 / 颁奖', txt: NAME[sh.scene] }
  if (g.mode === 'manual') return { cls: 'mode-manual', dot: '手动中', txt: sceneName(sh) }
  const rot = sh.total > 1 ? ` ${sh.idx + 1}/${sh.total}` : ''
  return { cls: 'mode-auto', dot: '自动', txt: `${STAGE_NAME[stage.value]} · ${sceneName(sh)}${rot}${g.paused ? ' · 已暂停轮播' : ''}` }
}
const sceneName = (sh: { scene: string; asset?: Asset | null }) => (sh.scene === 'asset' && sh.asset ? sh.asset.name : NAME[sh.scene] || sh.scene)

const preview = ref('')
const previewAsset = ref<string | null>(null)
const previewAssetObj = computed(() => (previewAsset.value ? assetById.value.get(previewAsset.value) || null : null))
const assetOptions = computed(() => assets.value.filter((a) => a.kind !== 'sponsor').map((a) => ({ label: `${KIND_LABEL[a.kind]} · ${a.name}${a.kind === 'video' && a.duration ? `（${fmtDur(a.duration)}）` : ''}`, value: a.id })))
function pick(k: string) {
  if (k === 'asset' && !assetOptions.value.length) return toast.info('素材库还没有可播放的素材，请先在“素材库”上传')
  preview.value = k
  if (k === 'asset' && !previewAsset.value) previewAsset.value = assetOptions.value[0]?.value || null
}
async function take() {
  if (!selGroups.value.length) return toast.info('先选择屏组')
  if (!preview.value) return toast.info('先选择一个场景')
  if (preview.value === 'asset' && !previewAsset.value) return toast.info('请选择要切出的素材')
  await act({ group_ids: selected.value, action: 'take', scene: preview.value, asset_id: preview.value === 'asset' ? previewAsset.value : '' },
    `已切出：${preview.value === 'asset' ? previewAssetObj.value?.name : NAME[preview.value]}`)
}
const backAuto = (ids: string[], msg = '已回到自动') => act({ group_ids: ids, action: 'auto' }, msg)
const allAuto = () => act({ group_ids: [], action: 'auto' }, '全部屏组已回到自动')
const togglePause = () => {
  const g = first.value
  if (!g) return
  if (g.mode === 'manual') return toast.info('该屏组处于手动接管，轮播已暂停；回到自动后再操作')
  act({ group_ids: selected.value, action: g.paused ? 'resume' : 'pause' }, g.paused ? '已继续轮播' : '已暂停轮播')
}
const nextItem = () => act({ group_ids: selected.value.filter((id) => groups.value.find((g) => g.id === id)?.mode === 'auto'), action: 'next' })
const rotItems = computed(() => {
  const g = first.value
  if (!g) return []
  return (g.rundown[stage.value] || []).map((it) => ({ ...it, name: it.scene === 'asset' ? assetById.value.get(it.asset_id || '')?.name || '素材已删除' : NAME[it.scene] || it.scene }))
})
const remain = ref(0)
const tick = setInterval(() => {
  const u = first.value?.showing.until || 0
  remain.value = u ? Math.max(0, Math.round(u - Date.now() / 1000)) : 0
}, 1000)
onBeforeUnmount(() => clearInterval(tick))

/* 插播 */
const ins = reactive({ asset: null as string | null, mode: 'full' as 'full' | 'pip' | 'ticker', dur: '30' })
const insAssetObj = computed(() => (ins.asset ? assetById.value.get(ins.asset) || null : null))
const insOptions = computed(() => assets.value.filter((a) => (ins.mode === 'ticker' ? a.kind === 'notice' : a.kind !== 'sponsor')).map((a) => ({ label: `${KIND_LABEL[a.kind]} · ${a.name}`, value: a.id })))
watch(() => ins.mode, () => { if (ins.asset && !insOptions.value.some((o) => o.value === ins.asset)) ins.asset = null })
const INS_DURS = computed(() => [{ value: '15', label: '15 秒' }, { value: '30', label: '30 秒' }, { value: '60', label: '60 秒' }, ...(insAssetObj.value?.kind === 'video' ? [{ value: '0', label: '播完' }] : [])])
watch(insAssetObj, (a) => { if (ins.dur === '0' && a?.kind !== 'video') ins.dur = '30' })
async function doInsert() {
  if (!selGroups.value.length) return toast.info('先选择屏组')
  if (!ins.asset) return toast.info('请选择插播素材')
  await act({ group_ids: selected.value, action: 'insert', asset_id: ins.asset, mode: ins.mode, seconds: Number(ins.dur) }, '插播开始，结束后回到节目单')
}
const clearInsert = () => act({ group_ids: selected.value, action: 'clear_insert' }, '已撤下插播')

const HL_KIND_LABEL: Record<string, string> = {
  first_blood: '一血',
  first_solve: '破零',
  multi_kill: '连杀',
  ak: '全场全解 (AK)',
  persist: '坚持不懈',
  take_lead: '登顶榜首',
}
function hlSummary(h: HighlightEvent) {
  const kind = HL_KIND_LABEL[h.kind] || h.kind
  const prob = h.label ? ` · ${h.label} 题` : ''
  const cnt = h.kind === 'multi_kill' && h.count ? `（${h.count} 连）` : ''
  return `[${kind}${cnt}] ${h.team_name}${prob} · 第 ${h.minute} 分钟`
}
async function replayHighlight(h: HighlightEvent) {
  if (!selGroups.value.length) return toast.info('请先选择要重播的屏组')
  await act({ group_ids: selected.value, action: 'replay_event', highlight_id: h.id, highlight: h }, `已向所选屏组下发重播：${hlSummary(h)}`)
}
async function setGroupTheme(gid: string, style: string) {
  try {
    await api.put(base(`/screen-groups/${gid}`), { theme_style: style })
    toast.ok(style === 'icpc_live' ? '已切换为 ICPC-Live 赛事转播样式' : '已切换为经典科技样式')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '切换样式失败')
  }
}
const insState = computed(() => {
  const i = first.value?.insert
  if (!i) return '正在插播：无'
  const left = Math.max(0, Math.round(i.until - Date.now() / 1000))
  return `正在插播：${i.asset.name} · ${INS_MODE[i.mode] || i.mode} · 剩余 ${left} 秒`
})

/* 紧急广播 */
const emg = reactive({ open: false, text: '' })
async function sendEmergency(clear = false) {
  if (!clear && !emg.text.trim()) return toast.warn('请填写紧急广播内容')
  try {
    await api.put(base('/screen-emergency'), { text: clear ? '' : emg.text.trim() })
    toast[clear ? 'ok' : 'warn'](clear ? '紧急广播已撤下，节目单从中断处继续' : '紧急广播已覆盖全部公开屏组')
    emg.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}

function anyModalOpen() { return emg.open || seg.open || up.open || grpModal.open || pair.open || ren.open || unpair.open || delAsset.open }
function onKey(ev: KeyboardEvent) {
  if (tab.value !== 'console' || anyModalOpen()) return
  const t = ev.target as HTMLElement | null
  if (t?.closest('input, textarea, select, [contenteditable], .n-base-selection')) return
  if (/^[1-9]$/.test(ev.key)) pick(SCENES[Number(ev.key) - 1].k)
  else if (ev.key === 'Enter') { ev.preventDefault(); take() }
  else if (ev.code === 'Space') { ev.preventDefault(); togglePause() }
  else if (ev.key === 'a' || ev.key === 'A') backAuto(selected.value)
}

/* ---------- 节目单 ---------- */
const rdGroup = ref('')
const rdG = computed(() => groups.value.find((g) => g.id === rdGroup.value) || null)
const groupOptions = computed(() => groups.value.map((g) => ({ label: `${g.name}（${g.visibility === 'public' ? '公开' : '内部'}）`, value: g.id })))
const itemName = (it: RdItem) => (it.scene === 'asset' ? assetById.value.get(it.asset_id || '')?.name || '素材已删除' : NAME[it.scene] || it.scene)
const durText = (it: RdItem, single: boolean) => (it.dur > 0 ? `${it.dur}s` : single ? '持续' : '播完')
function cycleText(items: RdItem[]) {
  if (items.length <= 1) return '—'
  const secs = items.reduce((a, it) => a + (it.dur || 0), 0)
  return items.some((it) => !it.dur) ? `${secs}s + 视频` : `${secs} 秒`
}
const DEFAULT_RD: Record<string, RdItem[]> = {
  idle: [{ scene: 'countdown', dur: 0 }],
  checkin: [{ scene: 'seat_map', dur: 30 }, { scene: 'countdown', dur: 15 }],
  countdown: [{ scene: 'countdown', dur: 0 }],
  running: [{ scene: 'scoreboard', dur: 60 }, { scene: 'fb_wall', dur: 15 }, { scene: 'stats', dur: 20 }],
  frozen: [{ scene: 'frozen', dur: 60 }, { scene: 'stats', dur: 20 }],
  ended: [{ scene: 'scoreboard', dur: 0 }],
}
async function saveRundown(rd: Record<string, RdItem[]>, msg: string) {
  if (!rdG.value) return false
  try {
    await api.put(base(`/screen-groups/${rdG.value.id}`), { rundown: rd })
    toast.ok(msg)
    await load()
    return true
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
    return false
  }
}
const resetConfirm = ref(false)
async function resetRundown() {
  if (await saveRundown(JSON.parse(JSON.stringify(DEFAULT_RD)), '已恢复默认节目单')) resetConfirm.value = false
}
/* 数据来源（分组与标签）与事件计算方式 */
interface SourceOpt { value: string; label: string; group: string; count: number }
const sources = ref<SourceOpt[]>([])
const sourcesLoading = ref(false)
let sourceRequest = 0
let sourceRefreshTimer: ReturnType<typeof setTimeout> | undefined
const CALC_OPTS = [{ value: 'separate', label: '单独计算' }, { value: 'merged', label: '合并计算' }]
const sourceOptions = computed(() => {
  const out: any[] = []
  const byGroup = new Map<string, any[]>()
  for (const s of sources.value) {
    const o = { value: s.value, label: s.value ? `${s.label}（${s.count}）` : s.label }
    if (!s.group) { out.push(o); continue }
    if (!byGroup.has(s.group)) byGroup.set(s.group, [])
    byGroup.get(s.group)!.push(o)
  }
  for (const [g, children] of byGroup) out.push({ type: 'group', label: g, key: g, children })
  return out
})
async function loadSources() {
  const contestId = cid.value
  if (!contestId) return
  const request = ++sourceRequest
  sourcesLoading.value = true
  try {
    const options = await api.get<SourceOpt[]>(base('/screen/sources'))
    if (request === sourceRequest && contestId === cid.value) sources.value = options
  } catch {
    if (request === sourceRequest && contestId === cid.value && !sources.value.length) {
      sources.value = [{ value: '', label: '全部', group: '', count: 0 }]
    }
  } finally {
    if (request === sourceRequest) sourcesLoading.value = false
  }
}
function refreshVisibleSources() {
  if (tab.value === 'rundown' && !document.hidden) void loadSources()
}
function scheduleSourceRefresh() {
  clearTimeout(sourceRefreshTimer)
  sourceRefreshTimer = setTimeout(refreshVisibleSources, 300)
}
async function setSource(body: { data_source?: string; event_calc?: string }) {
  if (!rdG.value) return
  try {
    await api.put(base(`/screen-groups/${rdG.value.id}`), body)
    toast.ok('已保存，大屏下一次刷新起生效')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}
async function setEvent(k: string, v: boolean) {
  if (!rdG.value) return
  try {
    await api.put(base(`/screen-groups/${rdG.value.id}`), { events: { [k]: v } })
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}

/* 节目段编辑 */
const seg = reactive({ open: false, stage: '', items: [] as RdItem[], dragIdx: -1 })
function editSeg(st: string) {
  if (!rdG.value) return
  seg.stage = st
  seg.items = JSON.parse(JSON.stringify(rdG.value.rundown[st] || []))
  seg.open = true
}
const sceneOptions = SCENES.map((s) => ({ label: s.n, value: s.k }))
const segAssetOptions = computed(() => assets.value.filter((a) => a.kind !== 'sponsor').map((a) => ({ label: `${KIND_LABEL[a.kind]} · ${a.name}`, value: a.id })))
function addSeg() { seg.items.push({ scene: 'scoreboard', dur: seg.items.length ? 20 : 0 }) }
function moveSeg(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= seg.items.length) return
  const [x] = seg.items.splice(i, 1)
  seg.items.splice(j, 0, x)
}
function onDrop(i: number) {
  if (seg.dragIdx < 0 || seg.dragIdx === i) return
  const [x] = seg.items.splice(seg.dragIdx, 1)
  seg.items.splice(i, 0, x)
  seg.dragIdx = -1
}
const segError = computed(() => {
  if (!seg.items.length) return '至少保留一个画面'
  for (const it of seg.items) {
    if (it.scene === 'asset' && !it.asset_id) return '请为“素材”项选择素材'
    if (it.dur < 0 || it.dur > 3600) return '停留时长应在 0–3600 秒'
  }
  if (seg.items.length > 1 && seg.items.some((it) => !it.dur && !(it.scene === 'asset' && assetById.value.get(it.asset_id || '')?.kind === 'video'))) return '多项轮播时每项都需要停留时长（视频可填 0 表示播完）'
  return ''
})
const segCycle = computed(() => (seg.items.length > 1 ? `循环一轮 ${cycleText(seg.items)}` : '单个画面，持续显示'))
async function saveSeg() {
  if (segError.value || !rdG.value) return
  const rd = JSON.parse(JSON.stringify(rdG.value.rundown)) as Record<string, RdItem[]>
  rd[seg.stage] = seg.items.map((it) => ({ scene: it.scene, asset_id: it.scene === 'asset' ? it.asset_id : undefined, dur: Number(it.dur) || 0 }))
  if (await saveRundown(rd, '节目段已保存，立即生效')) seg.open = false
}

/* ---------- 素材库 ---------- */
const assetFilter = ref('all')
const ASSET_FILTERS = [{ value: 'all', label: '全部' }, { value: 'kv', label: '主视觉' }, { value: 'sponsor', label: '赞助商' }, { value: 'poster', label: '海报' }, { value: 'video', label: '宣传片' }, { value: 'notice', label: '公告' }]
const shownAssets = computed(() => (assetFilter.value === 'all' ? assets.value : assets.value.filter((a) => a.kind === assetFilter.value)))
const sponsors = computed(() => assets.value.filter((a) => a.kind === 'sponsor'))
const sponsorTiers = computed(() => (['title', 'gold', 'silver'] as const).map((k) => ({ k, label: `${TIER_LABEL[k]}赞助`, items: sponsors.value.filter((a) => (a.sponsor_tier || 'silver') === k) })).filter((t) => t.items.length))
const fmtDur = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
const fmtSize = (b: number) => (b >= 1 << 20 ? `${(b / (1 << 20)).toFixed(1)} MB` : b ? `${Math.max(1, Math.round(b / 1024))} KB` : '')

const up = reactive({ open: false, kind: 'kv', name: '', text: '', tier: 'silver', file: null as File | null, duration: 0, busy: false })
const KIND_OPTIONS = [{ value: 'kv', label: '主视觉' }, { value: 'poster', label: '海报' }, { value: 'sponsor', label: '赞助商' }, { value: 'video', label: '宣传片' }, { value: 'notice', label: '公告' }]
const TIER_OPTIONS = [{ value: 'title', label: '冠名' }, { value: 'gold', label: '金牌' }, { value: 'silver', label: '银牌' }]
function openUpload() { Object.assign(up, { open: true, kind: assetFilter.value === 'all' ? 'kv' : assetFilter.value, name: '', text: '', tier: 'silver', file: null, duration: 0, busy: false }) }
function onFile(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0] || null
  up.file = f
  up.duration = 0
  if (f && up.kind === 'video') {
    // 视频时长由浏览器读取，用于“播完”和插播时长
    const v = document.createElement('video')
    v.preload = 'metadata'
    v.onloadedmetadata = () => { up.duration = Math.round(v.duration || 0); URL.revokeObjectURL(v.src) }
    v.src = URL.createObjectURL(f)
  }
}
const accept = computed(() => (up.kind === 'video' ? 'video/mp4,video/webm' : 'image/png,image/jpeg,image/webp,image/svg+xml'))
async function doUpload() {
  up.busy = true
  try {
    if (up.kind === 'notice') {
      if (!up.text.trim()) { toast.warn('请填写公告内容'); return }
      await api.post(base('/screen-assets'), { kind: 'notice', name: up.name.trim(), text: up.text.trim() })
    } else if (up.kind === 'sponsor' && !up.file) {
      if (!up.name.trim()) { toast.warn('请填写赞助商名称或上传 Logo'); return }
      await api.post(base('/screen-assets'), { kind: 'sponsor', name: up.name.trim(), sponsor_tier: up.tier })
    } else {
      if (!up.file) { toast.warn('请选择文件'); return }
      const fd = new FormData()
      fd.append('file', up.file)
      fd.append('kind', up.kind)
      fd.append('name', up.name.trim())
      fd.append('sponsor_tier', up.tier)
      fd.append('duration', String(up.duration))
      await apiRequest(base('/screen-assets'), { method: 'POST', body: fd, timeoutMs: 300000 })
    }
    toast.ok('素材已上传')
    up.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '上传失败')
  } finally {
    up.busy = false
  }
}
async function setTier(a: Asset, tier: string) {
  try {
    await api.put(base(`/screen-assets/${a.id}`), { sponsor_tier: tier })
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}
const delAsset = reactive({ open: false, a: null as Asset | null })
async function doDeleteAsset() {
  if (!delAsset.a) return
  try {
    await api.del(base(`/screen-assets/${delAsset.a.id}`))
    toast.ok('素材已删除')
    delAsset.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* ---------- 大屏设备 ---------- */
const onlineCount = computed(() => screens.value.filter((s) => s.online).length)
const venueGroupOptions = computed(() => [{ label: '不加入屏组（单屏场景）', value: '' }, ...groups.value.map((g) => ({ label: `${g.name}（${g.visibility === 'public' ? '公开' : '内部'}）`, value: g.id }))])
async function setScreenGroup(s: Screen, gid: string) {
  try {
    await api.put(base(`/screens/${s.id}`), { group_id: gid })
    toast.ok(gid ? `已加入“${groups.value.find((g) => g.id === gid)?.name}”` : '已移出屏组')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}
const groupName = (id: string) => groups.value.find((g) => g.id === id)?.name || ''
function lastSeen(s: Screen) {
  const t = new Date(s.last_seen_at).getTime()
  if (Number.isNaN(t)) return '从未连接'
  const m = Math.round((Date.now() - t) / 60000)
  return m < 1 ? '刚刚' : m < 60 ? `${m} 分钟前` : `${Math.round(m / 60)} 小时前`
}

/* 重命名：大屏 / 屏组 / 素材共用 */
const ren = reactive({ open: false, kind: '' as 'screen' | 'group' | 'asset', id: '', name: '', text: '' })
function openRename(kind: 'screen' | 'group' | 'asset', id: string, name: string, text = '') { Object.assign(ren, { open: true, kind, id, name, text }) }
async function doRename() {
  if (!ren.name.trim()) return toast.warn('请填写名称')
  try {
    if (ren.kind === 'screen') await api.put(base(`/screens/${ren.id}`), { name: ren.name.trim() })
    else if (ren.kind === 'group') await api.put(base(`/screen-groups/${ren.id}`), { name: ren.name.trim() })
    else await api.put(base(`/screen-assets/${ren.id}`), { name: ren.name.trim(), ...(assetById.value.get(ren.id)?.kind === 'notice' ? { text: ren.text } : {}) })
    toast.ok('已保存')
    ren.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}

/* 屏组管理 */
const grpModal = reactive({ open: false, delId: '' })
async function addGroup() {
  try {
    await api.post(base('/screen-groups'), { name: `屏组 ${groups.value.length + 1}`, visibility: 'public' })
    await load()
  } catch (e: any) {
    toast.error(e?.message || '新建失败')
  }
}
async function setVisibility(g: Group, v: string) {
  try {
    await api.put(base(`/screen-groups/${g.id}`), { visibility: v })
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}
async function deleteGroup(id: string) {
  try {
    await api.del(base(`/screen-groups/${id}`))
    toast.ok('屏组已删除，组内大屏改为单屏场景')
    grpModal.delId = ''
    await load()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* 解除配对 */
const unpair = reactive({ open: false, s: null as Screen | null })
async function doUnpair() {
  if (!unpair.s) return
  try {
    await api.del(`/api/v1/screens/${encodeURIComponent(unpair.s.id)}`)
    toast.ok(`已解除“${unpair.s.name}”的配对`)
    unpair.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '解除失败')
  }
}

/* 配对 */
const pair = reactive({ open: false, digits: ['', '', '', '', '', ''], name: '', group: '' as string, busy: false })
const digitEls = ref<HTMLInputElement[]>([])
function openPair() {
  Object.assign(pair, { open: true, digits: ['', '', '', '', '', ''], name: '', group: groups.value[0]?.id || '', busy: false })
  setTimeout(() => digitEls.value[0]?.focus(), 50)
}
function onDigit(i: number, ev: Event) {
  const v = (ev.target as HTMLInputElement).value.replace(/\D/g, '')
  if (v.length > 1) {
    v.slice(0, 6 - i).split('').forEach((ch, k) => { pair.digits[i + k] = ch })
    digitEls.value[Math.min(5, i + v.length)]?.focus()
    return
  }
  pair.digits[i] = v
  ;(ev.target as HTMLInputElement).value = v
  if (v && i < 5) digitEls.value[i + 1]?.focus()
}
function onDigitKey(i: number, ev: KeyboardEvent) {
  if (ev.key === 'Backspace' && !pair.digits[i] && i > 0) digitEls.value[i - 1]?.focus()
  if (ev.key === 'Enter') doPair()
}
const pairCode = computed(() => pair.digits.join(''))
async function doPair() {
  if (pairCode.value.length !== 6) return toast.warn('请输入大屏上显示的 6 位配对码')
  pair.busy = true
  try {
    const r = await api.post<{ id: string; name: string; current_scene: string }>('/api/v1/screens/pair', { pair_code: pairCode.value, contest_id: cid.value, name: pair.name.trim() || '赛场大屏' })
    if (pair.group && r.current_scene !== 'command') await api.put(base(`/screens/${r.id}`), { group_id: pair.group })
    toast.ok(`已配对：${r.name}`)
    pair.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '配对失败')
  } finally {
    pair.busy = false
  }
}
function previewScreen() {
  const group = tab.value === 'rundown' ? rdG.value : first.value
  const query = new URLSearchParams({ preview: '1', contest_id: cid.value, style: group?.theme_style || 'classic' })
  if (group?.data_source) {
    query.set('src', group.data_source)
    query.set('calc', group.event_calc || 'separate')
  }
  window.open(`/screen/venue?${query}`, '_blank', 'noopener')
}
// 放在最后：立即执行的侦听器会用到上面声明的状态
watch(cid, () => { selected.value = []; sources.value = []; load() }, { immediate: true })
watch([cid, tab], refreshVisibleSources, { immediate: true })
const stopScreenEvents = realtime.on('screen', (payload, event) => {
  if (event?.contest_id !== cid.value || payload?.event !== 'contest_timing_updated') return
  load()
  scheduleSourceRefresh()
})
const stopTeamEvents = realtime.on('teams', (_payload, event) => {
  if (event?.contest_id === cid.value && tab.value === 'rundown') scheduleSourceRefresh()
})
onMounted(() => document.addEventListener('visibilitychange', refreshVisibleSources))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', refreshVisibleSources)
  clearTimeout(sourceRefreshTimer)
  stopScreenEvents()
  stopTeamEvents()
})
</script>

<template>
  <div class="page">
    <PageHeader title="大屏播控" crumb="赛中运行">
      <template #actions>
        <span class="text-[13px] text-ink-3">赛程阶段 <span class="stage-pill">{{ STAGE_NAME[stage] }}</span></span>
        <button v-if="emergency" type="button" class="btn btn-danger" @click="sendEmergency(true)"><Megaphone :size="15" />撤下紧急广播</button>
        <button v-else type="button" class="btn btn-danger-ghost" :disabled="!cid" @click="emg.text = ''; emg.open = true"><Megaphone :size="15" />紧急广播</button>
        <button type="button" class="btn" :disabled="!groups.length" @click="allAuto"><RefreshCw :size="15" />全部回到自动</button>
        <button type="button" class="btn" :disabled="!cid" @click="previewScreen"><ExternalLink :size="15" />预览大屏</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div v-if="emergency" class="alert alert-danger mb-4">
        <Megaphone :size="16" />
        <div class="flex-1"><b>紧急广播中：</b>{{ emergency }}<div class="text-xs opacity-80">覆盖全部公开屏组；内部屏组不受影响。</div></div>
      </div>

      <div class="card">
        <div class="tabs" role="tablist">
          <button type="button" class="tab" :class="{ active: tab === 'console' }" @click="tab = 'console'">播控台</button>
          <button type="button" class="tab" :class="{ active: tab === 'rundown' }" @click="tab = 'rundown'">节目单</button>
          <button type="button" class="tab" :class="{ active: tab === 'assets' }" @click="tab = 'assets'">素材库<span class="count">{{ assets.length }}</span></button>
          <button type="button" class="tab" :class="{ active: tab === 'devices' }" @click="tab = 'devices'">大屏设备<span class="count">{{ screens.length }}</span></button>
        </div>

        <!-- ================= 播控台 ================= -->
        <div v-if="tab === 'console'" class="card-body">
          <div class="groups">
            <div v-for="g in groups" :key="g.id" class="grp" :class="{ sel: selected.includes(g.id), manual: g.mode === 'manual' }" role="checkbox" :aria-checked="selected.includes(g.id)" tabindex="0" @click="clickGroup(g, $event)" @keydown.enter.prevent="clickGroup(g, $event as any)">
              <div class="head">
                <span class="chk"><Check :size="12" /></span>
                <span class="name truncate">{{ g.name }}</span>
                <span class="vis-tag" :class="g.visibility === 'public' ? 'vis-pub' : 'vis-int'">{{ g.visibility === 'public' ? '公开' : '内部' }}</span>
                <span class="ml-auto text-xs text-ink-3">{{ g.online }}/{{ g.screens }} 块在线</span>
              </div>
              <div class="now">
                <span :class="modeText(g).cls">● {{ modeText(g).dot }}</span><span>· {{ modeText(g).txt }}</span>
                <button v-if="g.mode === 'manual'" type="button" class="btn btn-sm ml-auto" @click.stop="backAuto([g.id], `${g.name}已回到自动`)">回到自动</button>
              </div>
              <div class="thumb"><ScreenThumb :scene="g.showing.scene" :asset="g.showing.asset" :insert="g.insert" :emergency="g.visibility === 'public' ? emergency : ''" /></div>
            </div>
            <div v-if="loaded && !groups.length" class="py-8 text-center text-[13px] text-ink-3">没有屏组</div>
          </div>
          <div class="mt-2 text-xs text-ink-3">点击选择屏组，按住 Ctrl / Shift 多选。切出、插播、轮播控制作用于所选屏组。</div>

          <div class="switcher">
            <div class="mon pvw">
              <div class="bar"><b>预览</b><span>{{ preview ? (preview === 'asset' ? previewAssetObj?.name || '素材' : NAME[preview]) : '未选择 · 按数字键选择场景' }}</span></div>
              <ScreenThumb :scene="preview" :asset="preview === 'asset' ? previewAssetObj : null" />
            </div>
            <button type="button" class="take" :disabled="!preview || !selected.length" @click="take">切出<kbd>Enter</kbd></button>
            <div class="mon pgm">
              <div class="bar"><b>节目</b><span class="truncate">{{ selGroups.map((g) => g.name).join('、') }}<template v-if="first"> · {{ sceneName(first.showing) }}</template></span></div>
              <ScreenThumb v-if="first" :scene="first.showing.scene" :asset="first.showing.asset" :insert="first.insert" :emergency="first.visibility === 'public' ? emergency : ''" />
              <ScreenThumb v-else />
            </div>
          </div>

          <div class="mt-6 mb-2 flex flex-wrap items-center justify-between gap-2">
            <h3 class="section-title m-0">场景</h3>
            <span class="text-xs text-ink-3"><kbd>1</kbd>–<kbd>9</kbd> 选择 · <kbd>Enter</kbd> 切出 · <kbd>Space</kbd> 暂停轮播 · <kbd>A</kbd> 回到自动</span>
          </div>
          <div class="scenes">
            <div v-for="(s, i) in SCENES" :key="s.k" class="scene" :class="{ pv: preview === s.k }" role="button" tabindex="0" @click="pick(s.k)" @keydown.enter.prevent="pick(s.k)">
              <ScreenThumb :scene="s.k" :asset="s.k === 'asset' ? previewAssetObj : null" />
              <div class="nm"><span class="truncate">{{ s.n }}</span><kbd>{{ i + 1 }}</kbd></div>
            </div>
          </div>
          <div v-if="preview === 'asset'" class="mt-3 flex items-center gap-2">
            <span class="text-[13px] text-ink-3">切出素材</span>
            <NSelect class="w-[320px]!" v-model:value="previewAsset" :options="assetOptions" placeholder="选择素材" />
          </div>

          <div class="ops">
            <div class="card card-pad">
              <div class="flex items-center justify-between gap-2"><h3 class="section-title m-0">插播</h3><span class="text-xs text-ink-3">{{ insState }}</span></div>
              <div class="mt-3 flex flex-wrap items-center gap-2.5">
                <NSelect class="w-[240px]!" v-model:value="ins.asset" :options="insOptions" :placeholder="ins.mode === 'ticker' ? '选择文字公告' : '选择素材'" />
                <Segmented v-model="ins.mode" :options="[{ value: 'full', label: '全屏' }, { value: 'pip', label: '画中画' }, { value: 'ticker', label: '底部横幅' }]" aria-label="插播方式" />
                <Segmented v-model="ins.dur" :options="INS_DURS" aria-label="插播时长" />
                <button type="button" class="btn btn-primary" @click="doInsert"><Play :size="15" />插播</button>
                <button type="button" class="btn" :disabled="!first?.insert" @click="clearInsert">撤下</button>
              </div>
              <div class="mt-2 text-xs text-ink-3">插播到时自动结束，回到节目单原位置。底部横幅只能播放文字公告。优先级：紧急广播 &gt; 插播 &gt; 手动切出 &gt; 节目单。</div>
            </div>
            <div class="card card-pad">
              <div class="flex items-center justify-between gap-2"><h3 class="section-title m-0">轮播控制</h3><span class="text-xs text-ink-3">{{ first?.name }} · {{ STAGE_NAME[stage] }}</span></div>
              <div class="mt-3 flex flex-wrap items-center gap-2.5">
                <button type="button" class="btn" :disabled="!first || first.mode === 'manual' || rotItems.length < 2" @click="togglePause">
                  <template v-if="first?.paused"><Play :size="15" />继续轮播</template><template v-else><Pause :size="15" />暂停轮播</template>
                </button>
                <button type="button" class="btn" :disabled="!first || first.mode === 'manual' || rotItems.length < 2" @click="nextItem"><ChevronRight :size="15" />下一个</button>
                <span v-if="remain && first?.mode === 'auto' && !first.paused" class="text-[13px] text-ink-3">当前画面还剩 <span class="num">{{ remain }}</span> 秒</span>
              </div>
              <div class="mt-3 flex flex-wrap items-center gap-1.5 text-[13px]">
                <template v-for="(it, i) in rotItems" :key="i">
                  <span v-if="i" class="sep-arrow">→</span>
                  <span class="chip" :class="{ cur: first?.mode === 'auto' && i === first.showing.idx }">{{ it.name }} <span class="d">{{ durText(it, rotItems.length === 1) }}</span></span>
                </template>
              </div>
              <div v-if="first?.mode === 'manual'" class="mt-2 text-xs text-ink-3">该屏组处于手动接管，轮播已暂停。</div>
              <button type="button" class="btn btn-text btn-sm mt-1" @click="rdGroup = first?.id || ''; tab = 'rundown'">编辑节目单</button>
            </div>
          </div>

          <div class="ops mt-4">
            <div class="card card-pad">
              <div class="flex items-center justify-between gap-2">
                <h3 class="section-title m-0">高光事件重播</h3>
                <span class="text-xs text-ink-3">向所选屏组立即重播历史高光特效（{{ highlights.length }} 条）</span>
              </div>
              <div v-if="highlights.length" class="mt-3 max-h-[210px] overflow-y-auto divide-y divide-[var(--border)]">
                <div v-for="h in highlights.slice(0, 20)" :key="h.id" class="flex items-center justify-between gap-3 py-2 text-[13px]">
                  <div class="min-w-0 truncate">
                    <span class="font-medium text-ink-1">{{ hlSummary(h) }}</span>
                    <span v-if="h.org" class="ml-2 text-xs text-ink-3">{{ h.org }}</span>
                  </div>
                  <button type="button" class="btn btn-sm shrink-0" :disabled="!selected.length" @click="replayHighlight(h)">
                    <Play :size="13" />重播
                  </button>
                </div>
              </div>
              <div v-else class="mt-3 py-5 text-center text-xs text-ink-3">开赛产生一血、连杀、坚持不懈或登顶事件后，可在此一键重播</div>
            </div>
            <div class="card card-pad">
              <div class="flex items-center justify-between gap-2">
                <h3 class="section-title m-0">大屏视觉样式</h3>
                <span class="text-xs text-ink-3">{{ first?.name || '未选屏组' }}</span>
              </div>
              <div v-if="first" class="mt-3 flex flex-wrap items-center gap-3">
                <Segmented
                  :model-value="first.theme_style || 'classic'"
                  :options="[
                    { value: 'classic', label: '现有经典样式' },
                    { value: 'icpc_live', label: 'ICPC-Live 转播样式' },
                  ]"
                  aria-label="大屏视觉样式"
                  @update:model-value="(v: string) => setGroupTheme(first!.id, v)"
                />
              </div>
              <div class="mt-2 text-xs text-ink-3">支持在深空科技经典大屏与高对比度 ICPC-Live 赛事转播包装样式之间实时切换，所选屏组内大屏同步生效。</div>
            </div>
          </div>
        </div>

        <!-- ================= 节目单 ================= -->
        <div v-else-if="tab === 'rundown'" class="card-body">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2"><span class="text-ink-3">屏组</span><NSelect class="w-[240px]!" v-model:value="rdGroup" :options="groupOptions" /></div>
            <button type="button" class="btn" :disabled="!rdG" @click="resetConfirm = true">恢复默认</button>
          </div>
          <div v-if="rdG" class="card card-flush">
            <table class="table rundown">
              <thead><tr><th class="w-[170px]!">赛程阶段</th><th>节目段</th><th class="w-[130px]!">循环一轮</th><th class="w-[80px]!" /></tr></thead>
              <tbody>
                <tr v-for="st in STAGES" :key="st.key" :class="{ now: st.key === stage }">
                  <td class="primary-text">{{ st.label }} <span v-if="st.key === stage" class="tag tag-info">当前</span></td>
                  <td>
                    <div class="chips">
                      <template v-for="(it, i) in rdG.rundown[st.key] || []" :key="i">
                        <span v-if="i" class="sep-arrow">⇄</span>
                        <span class="chip">{{ itemName(it) }} <span class="d">{{ durText(it, (rdG.rundown[st.key] || []).length === 1) }}</span></span>
                      </template>
                      <span v-if="!(rdG.rundown[st.key] || []).length" class="text-ink-3">未设置</span>
                    </div>
                  </td>
                  <td class="num text-ink-3">{{ cycleText(rdG.rundown[st.key] || []) }}</td>
                  <td class="cell-actions"><button type="button" class="btn btn-text btn-sm" @click="editSeg(st.key)">编辑</button></td>
                </tr>
                <tr><td class="primary-text">闭幕式</td><td colspan="3" class="text-ink-3">由“滚榜与颁奖”页控制，下发后优先于节目单</td></tr>
              </tbody>
            </table>
          </div>
          <div v-if="rdG" class="card card-pad mt-4">
            <h3 class="section-title">视觉样式与数据来源（本屏组）</h3>
            <div class="flex flex-wrap items-center gap-6">
              <label class="flex items-center gap-2">大屏样式
                <Segmented
                  :model-value="rdG.theme_style || 'classic'"
                  :options="[
                    { value: 'classic', label: '现有经典样式' },
                    { value: 'icpc_live', label: 'ICPC-Live 转播样式' },
                  ]"
                  aria-label="大屏视觉样式"
                  @update:model-value="(v: string) => setGroupTheme(rdG!.id, v)"
                />
              </label>
              <label class="flex items-center gap-2">显示范围
                <NSelect class="w-[260px]!" :value="rdG.data_source || ''" :options="sourceOptions" :loading="sourcesLoading" filterable aria-label="数据来源" @update:show="(open: boolean) => { if (open) loadSources() }" @update:value="(v: string) => setSource({ data_source: v })" />
              </label>
              <label v-if="rdG.data_source" class="flex items-center gap-2">排名与事件
                <Segmented :model-value="rdG.event_calc || 'separate'" :options="CALC_OPTS" aria-label="事件计算方式" @update:model-value="(v: string) => setSource({ event_calc: v })" />
              </label>
              <span v-else class="text-xs text-ink-3">选择具体范围后可设置排名与事件的计算方式</span>
            </div>
            <div class="mt-2 text-xs text-ink-3">
              选项来自“分组与标签”页的分组值和范围。榜单、一血墙、评测流、自动事件和机位气球图只显示所选范围内的{{ terms.entryName }}。
              <b>单独计算</b>：排名、一血和自动事件只在所选范围内计算（如“线下第 1 名”“线下一血”）；<b>合并计算</b>：按全部{{ terms.entryName }}计算，只显示所选范围内的（排名为全场名次，一血仅在全场一血属于该范围时出现）。滚榜与颁奖不受影响。
            </div>
          </div>
          <div v-if="rdG" class="card card-pad mt-4">
            <h3 class="section-title">自动事件（本屏组）</h3>
            <div class="flex flex-wrap gap-7">
              <label v-for="ev in AUTO_EVENTS" :key="ev.k" class="flex items-center gap-2" :title="ev.d">{{ ev.n }} <NSwitch :value="rdG.events[ev.k] !== false" @update:value="(v: boolean) => setEvent(ev.k, v)" /></label>
              <label class="flex items-center gap-2">同步显示广播 <NSwitch :value="rdG.events.broadcast !== false" @update:value="(v: boolean) => setEvent('broadcast', v)" /></label>
            </div>
            <div class="mt-2 text-xs text-ink-3">事件只在实时榜单、封榜、一血墙、统计和机位气球图画面播放，滚榜、颁奖和倒计时不会被打断；破零以角标提示，其余为全屏烟花动画（约 6 秒，多个事件依次播放）。直播输出屏组建议关闭这些动画，交给转播包装处理。“同步显示广播”指“广播与澄清”页发到大屏渠道的广播；紧急广播不受此开关影响。</div>
          </div>
        </div>

        <!-- ================= 素材库 ================= -->
        <div v-else-if="tab === 'assets'" class="card-body">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <Segmented v-model="assetFilter" :options="ASSET_FILTERS" aria-label="素材类型" />
            <button type="button" class="btn btn-primary" @click="openUpload"><Upload :size="15" />上传素材</button>
          </div>
          <div class="assets">
            <div v-for="a in shownAssets" :key="a.id" class="asset">
              <div class="cov">
                <video v-if="a.kind === 'video'" :src="a.url" muted preload="metadata" />
                <div v-else-if="a.kind === 'notice'" class="ntc">{{ a.text }}</div>
                <img v-else-if="a.url" :src="a.url" :alt="a.name" />
                <div v-else class="ntc">{{ a.name }}</div>
                <span v-if="a.kind === 'video' && a.duration" class="dur">{{ fmtDur(a.duration) }}</span>
              </div>
              <div class="meta">
                <div class="flex items-center gap-1"><span class="flex-1 truncate font-medium">{{ a.name }}</span>
                  <button type="button" class="icon-btn" title="重命名" :aria-label="`重命名 ${a.name}`" @click="openRename('asset', a.id, a.name, a.text)"><Layers :size="14" /></button>
                  <button type="button" class="icon-btn" title="删除" :aria-label="`删除 ${a.name}`" @click="delAsset.a = a; delAsset.open = true"><Trash2 :size="14" /></button>
                </div>
                <div class="sub"><span>{{ KIND_LABEL[a.kind] }}<template v-if="a.kind === 'sponsor'"> · {{ TIER_LABEL[a.sponsor_tier] || '银牌' }}</template></span><span>{{ fmtSize(a.size) }}</span></div>
              </div>
            </div>
            <button type="button" class="drop" @click="openUpload"><div><Upload :size="20" class="mx-auto mb-1" />上传主视觉、海报、赞助商 Logo、宣传片或文字公告</div></button>
          </div>

          <div class="mt-6 grid gap-4 lg:grid-cols-2">
            <div class="card">
              <div class="card-header"><h3>赞助商墙</h3><span class="text-xs text-ink-3">按赞助级别自动排版</span></div>
              <div class="card-body">
                <table v-if="sponsors.length" class="table table-compact">
                  <thead><tr><th>赞助商</th><th>级别</th></tr></thead>
                  <tbody>
                    <tr v-for="a in sponsors" :key="a.id">
                      <td>{{ a.name }}<span v-if="!a.url" class="ml-1 text-xs text-ink-3">（无 Logo，显示名称）</span></td>
                      <td><Segmented :model-value="a.sponsor_tier || 'silver'" :options="TIER_OPTIONS" aria-label="赞助级别" @update:model-value="(v: string) => setTier(a, v)" /></td>
                    </tr>
                  </tbody>
                </table>
                <div v-else class="py-6 text-center text-[13px] text-ink-3">还没有赞助商。上传素材时选择“赞助商”类型。</div>
              </div>
            </div>
            <div class="card">
              <div class="card-header"><h3>预览</h3><span class="text-xs text-ink-3">1920×1080</span></div>
              <div class="card-body">
                <div class="wall">
                  <template v-for="t in sponsorTiers" :key="t.k">
                    <div class="lab">{{ t.label }}</div>
                    <div class="tier" :class="t.k">
                      <div v-for="a in t.items" :key="a.id" class="it"><img v-if="a.url" :src="a.url" :alt="a.name" /><span v-else>{{ a.name }}</span></div>
                    </div>
                  </template>
                  <div v-if="!sponsorTiers.length" class="lab text-center">暂无赞助商</div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- ================= 大屏设备 ================= -->
        <div v-else class="card-body">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2"><span class="status ok">在线 {{ onlineCount }}</span><span class="status">离线 {{ screens.length - onlineCount }}</span></div>
            <div class="flex gap-2">
              <button type="button" class="btn" @click="grpModal.open = true"><Layers :size="15" />屏组管理</button>
              <button type="button" class="btn btn-primary" @click="openPair"><Plus :size="15" />配对新大屏</button>
            </div>
          </div>
          <div class="card card-flush">
            <table class="table">
              <thead><tr><th>大屏</th><th>类型</th><th class="w-[240px]!">屏组</th><th>分辨率</th><th>状态</th><th>当前画面</th><th /></tr></thead>
              <tbody>
                <tr v-for="s in screens" :key="s.id">
                  <td class="primary-text">{{ s.name }}</td>
                  <td>{{ s.screen_type === 'command' ? '指挥大屏' : '赛场大屏' }}</td>
                  <td>
                    <span v-if="s.screen_type === 'command'" class="text-xs text-ink-3">指挥大屏固定显示指挥画面</span>
                    <NSelect v-else size="small" :value="s.group_id" :options="venueGroupOptions" @update:value="(v: string) => setScreenGroup(s, v)" />
                  </td>
                  <td class="num">{{ s.resolution || '—' }}</td>
                  <td><span class="status" :class="{ ok: s.online }">{{ s.online ? '在线' : '离线' }}</span><div v-if="!s.online" class="text-xs text-ink-3">{{ lastSeen(s) }}</div></td>
                  <td>{{ s.screen_type === 'command' ? '指挥大屏' : sceneName(s.showing) }}<div v-if="s.group_id" class="text-xs text-ink-3">{{ groupName(s.group_id) }}</div></td>
                  <td class="cell-actions">
                    <button type="button" class="btn btn-text btn-sm" @click="openRename('screen', s.id, s.name)">重命名</button>
                    <button type="button" class="btn btn-text btn-sm text-danger" @click="unpair.s = s; unpair.open = true">解除配对</button>
                  </td>
                </tr>
                <tr v-if="!screens.length"><td colspan="7" class="py-8 text-center text-ink-3">还没有配对的大屏。在大屏电脑上打开 <span class="mono">/screen/venue?pair=1</span>，再点击“配对新大屏”。</td></tr>
              </tbody>
            </table>
          </div>
          <div class="mt-2 text-xs text-ink-3">离线：超过 30 秒没有收到大屏的轮询。未加入屏组的大屏沿用“滚榜与颁奖”页下发的单屏场景。</div>
        </div>
      </div>
    </template>

    <!-- 紧急广播 -->
    <NModal v-model:show="emg.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>紧急广播</h3><p>立即覆盖全部公开屏组的画面，直到手动撤下。内部屏组不受影响。</p></div></div>
        <div class="modal-body"><div class="field"><label>广播内容</label><textarea v-model="emg.text" class="textarea" rows="4" placeholder="如：因 303 机房供电故障，全场比赛暂停，请选手停止操作并留在座位上。" /></div></div><!-- copy-ok: 面向选手的广播 -->
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="emg.open = false">取消</button><button type="button" class="btn btn-danger" :disabled="!emg.text.trim()" @click="sendEmergency()">立即广播</button></div></div>
      </div>
    </NModal>

    <!-- 节目段编辑 -->
    <NDrawer v-model:show="seg.open" width="min(820px, 100vw)" placement="right">
      <NDrawerContent :title="`编辑节目段 · ${rdG?.name || ''} · ${STAGE_NAME[seg.stage] || ''}`" closable>
        <div class="seg-grid">
          <div>
            <div class="mb-2 text-xs text-ink-3">拖动或用箭头调整顺序。停留时长填 0：单个画面表示持续显示，视频表示播完。</div>
            <div v-for="(it, i) in seg.items" :key="i" class="seg-item" :class="{ drag: seg.dragIdx === i }" draggable="true" @dragstart="seg.dragIdx = i" @dragend="seg.dragIdx = -1" @dragover.prevent @drop="onDrop(i)">
              <GripVertical :size="16" class="grip" />
              <div class="mini"><ScreenThumb :scene="it.scene" :asset="it.scene === 'asset' ? assetById.get(it.asset_id || '') : null" /></div>
              <div class="flex min-w-0 flex-1 flex-col gap-1.5">
                <NSelect v-model:value="it.scene" size="small" :options="sceneOptions" />
                <NSelect v-if="it.scene === 'asset'" v-model:value="it.asset_id" size="small" :options="segAssetOptions" placeholder="选择素材" />
              </div>
              <div class="flex items-center gap-1"><input v-model.number="it.dur" type="number" min="0" max="3600" class="input dur-in" :aria-label="`第 ${i + 1} 项停留秒数`" /><span class="text-xs text-ink-3">秒</span></div>
              <div class="flex flex-col">
                <button type="button" class="icon-btn" :disabled="i === 0" aria-label="上移" @click="moveSeg(i, -1)"><ChevronUp :size="14" /></button>
                <button type="button" class="icon-btn" :disabled="i === seg.items.length - 1" aria-label="下移" @click="moveSeg(i, 1)"><ChevronDown :size="14" /></button>
              </div>
              <button type="button" class="icon-btn" aria-label="移除" @click="seg.items.splice(i, 1)"><X :size="14" /></button>
            </div>
            <button type="button" class="btn btn-sm mt-2" @click="addSeg"><Plus :size="14" />添加场景或素材</button>
          </div>
          <div>
            <div class="mb-2 text-xs text-ink-3">画面顺序</div>
            <div class="flex flex-col gap-2">
              <div v-for="(it, i) in seg.items" :key="i" class="mon"><ScreenThumb :scene="it.scene" :asset="it.scene === 'asset' ? assetById.get(it.asset_id || '') : null" /></div>
            </div>
            <div class="mt-2 text-xs text-ink-3">{{ segCycle }}</div>
          </div>
        </div>
        <template #footer>
          <span v-if="segError" class="mr-auto text-xs text-danger">{{ segError }}</span>
          <button type="button" class="btn" @click="seg.open = false">取消</button>
          <button type="button" class="btn btn-primary ml-2" :disabled="!!segError" @click="saveSeg">保存</button>
        </template>
      </NDrawerContent>
    </NDrawer>

    <!-- 恢复默认 -->
    <NModal v-model:show="resetConfirm">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>恢复“{{ rdG?.name }}”的默认节目单？</h3><p>所有阶段的节目段都会被替换为默认设置。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="resetConfirm = false">取消</button><button type="button" class="btn btn-primary" @click="resetRundown">恢复默认</button></div></div>
      </div>
    </NModal>

    <!-- 上传素材 -->
    <NModal v-model:show="up.open">
      <div class="modal-box">
        <div class="modal-head"><div><h3>上传素材</h3><p>图片支持 PNG、JPG、WEBP、SVG（≤20 MB）；宣传片支持 MP4、WEBM（≤200 MB）。</p></div></div>
        <div class="modal-body form">
          <div class="field"><label>类型</label><Segmented v-model="up.kind" :options="KIND_OPTIONS" aria-label="素材类型" @update:model-value="up.file = null" /></div>
          <div class="field"><label>名称</label><input v-model="up.name" class="input" :placeholder="up.kind === 'sponsor' ? '赞助商名称' : '留空则使用文件名'" /></div>
          <div v-if="up.kind === 'notice'" class="field"><label>公告内容</label><textarea v-model="up.text" class="textarea" rows="3" placeholder="如：午餐将于 11:30 送达各机房" /></div>
          <template v-else>
            <div v-if="up.kind === 'sponsor'" class="field"><label>赞助级别</label><Segmented v-model="up.tier" :options="TIER_OPTIONS" aria-label="赞助级别" /></div>
            <div class="field">
              <label>{{ up.kind === 'sponsor' ? 'Logo（可选，不上传则显示名称）' : '文件' }}</label>
              <input :key="up.kind" type="file" :accept="accept" class="input" @change="onFile" />
              <span v-if="up.kind === 'video' && up.file" class="hint">{{ up.duration ? `时长 ${fmtDur(up.duration)}` : '正在读取时长…' }}</span>
            </div>
          </template>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="up.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="up.busy" @click="doUpload">{{ up.busy ? '上传中…' : '上传' }}</button></div></div>
      </div>
    </NModal>

    <!-- 删除素材 -->
    <NModal v-model:show="delAsset.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>删除“{{ delAsset.a?.name }}”？</h3><p>节目单或手动切出正在使用的素材不能删除。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="delAsset.open = false">取消</button><button type="button" class="btn btn-danger" @click="doDeleteAsset">删除</button></div></div>
      </div>
    </NModal>

    <!-- 重命名 -->
    <NModal v-model:show="ren.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>{{ ren.kind === 'screen' ? '重命名大屏' : ren.kind === 'group' ? '重命名屏组' : '编辑素材' }}</h3></div></div>
        <div class="modal-body form">
          <div class="field"><label>名称</label><input v-model="ren.name" class="input" @keydown.enter="doRename" /></div>
          <div v-if="ren.kind === 'asset' && assetById.get(ren.id)?.kind === 'notice'" class="field"><label>公告内容</label><textarea v-model="ren.text" class="textarea" rows="3" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="ren.open = false">取消</button><button type="button" class="btn btn-primary" @click="doRename">保存</button></div></div>
      </div>
    </NModal>

    <!-- 屏组管理 -->
    <NModal v-model:show="grpModal.open">
      <div class="modal-box lg">
        <div class="modal-head"><div><h3>屏组管理</h3><p>同一屏组的大屏同步执行节目单。紧急广播只覆盖公开屏组；内部屏组用于指挥中心等不对外的场合。</p></div></div>
        <div class="modal-body p-0">
          <table class="table">
            <thead><tr><th>屏组</th><th>可见级别</th><th>大屏</th><th /></tr></thead>
            <tbody>
              <tr v-for="g in groups" :key="g.id">
                <td class="primary-text">{{ g.name }}</td>
                <td><Segmented :model-value="g.visibility" :options="[{ value: 'public', label: '公开' }, { value: 'internal', label: '内部' }]" aria-label="可见级别" @update:model-value="(v: string) => setVisibility(g, v)" /></td>
                <td class="num">{{ g.screens }}</td>
                <td class="cell-actions">
                  <button type="button" class="btn btn-text btn-sm" @click="openRename('group', g.id, g.name)">重命名</button>
                  <template v-if="grpModal.delId === g.id">
                    <button type="button" class="btn btn-text btn-sm text-danger" @click="deleteGroup(g.id)">确认删除</button>
                    <button type="button" class="btn btn-text btn-sm" @click="grpModal.delId = ''">取消</button>
                  </template>
                  <button v-else type="button" class="btn btn-text btn-sm text-danger" :disabled="groups.length <= 1" @click="grpModal.delId = g.id">删除</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="modal-foot"><button type="button" class="btn btn-sm" @click="addGroup"><Plus :size="14" />新建屏组</button><div class="right"><button type="button" class="btn btn-primary" @click="grpModal.open = false">完成</button></div></div>
      </div>
    </NModal>

    <!-- 配对 -->
    <NModal v-model:show="pair.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>配对新大屏</h3><p>在大屏电脑上打开 <span class="mono">/screen/venue?pair=1</span>（指挥大屏为 <span class="mono">/screen/command?pair=1</span>），输入屏幕上的 6 位配对码。</p></div></div>
        <div class="modal-body form">
          <div class="code-in">
            <input v-for="(_, i) in pair.digits" :key="i" :ref="(el) => { if (el) digitEls[i] = el as HTMLInputElement }" :value="pair.digits[i]" inputmode="numeric" maxlength="6" :aria-label="`配对码第 ${i + 1} 位`" @input="onDigit(i, $event)" @keydown="onDigitKey(i, $event)" />
          </div>
          <div class="field"><label>大屏名称</label><input v-model="pair.name" class="input" placeholder="如：主会场右屏" /></div>
          <div class="field"><label>加入屏组</label><NSelect v-model:value="pair.group" :options="venueGroupOptions" /><span class="hint">配对后自动执行该屏组的节目单；指挥大屏不加入屏组</span></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="pair.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="pair.busy || pairCode.length !== 6" @click="doPair">配对</button></div></div>
      </div>
    </NModal>

    <!-- 解除配对 -->
    <NModal v-model:show="unpair.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>解除“{{ unpair.s?.name }}”的配对？</h3><p>该大屏会回到配对画面，需要重新输入配对码才能使用。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="unpair.open = false">取消</button><button type="button" class="btn btn-danger" @click="doUnpair">解除配对</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.stage-pill { display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 10px; border-radius: 12px; font-size: 12px; font-weight: 500; background: var(--ok-bg); color: var(--ok); margin-left: 4px; }
.stage-pill::before { content: ""; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.card-pad { padding: 16px; }
.card-flush { overflow: hidden; }
.section-title { font-size: 14px; font-weight: 600; color: var(--text-1); margin: 0 0 10px; }
.tabs { display: flex; gap: 4px; padding: 0 16px; border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab { border: 0; background: transparent; padding: 12px 10px; font-size: 14px; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px; white-space: nowrap; }
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-family: var(--font-num); font-size: 12px; color: var(--text-3); margin-left: 4px; }

.groups { display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 12px; }
.grp { background: var(--bg-surface); border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 12px; cursor: pointer; transition: all 0.15s var(--ease); }
.grp:hover { border-color: var(--brand-200); }
.grp.sel { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; background: var(--brand-50); }
.grp.manual { border-color: var(--warn); }
.grp.manual.sel { box-shadow: 0 0 0 1px var(--warn) inset; }
.grp .head { display: flex; align-items: center; gap: 8px; min-width: 0; }
.grp .head .name { font-weight: 600; }
.grp .chk { width: 16px; height: 16px; border-radius: 4px; border: 1px solid var(--border-strong); background: var(--bg-surface); display: grid; place-items: center; flex: none; color: transparent; }
.grp.sel .chk { background: var(--brand-500); border-color: var(--brand-500); color: #fff; }
.grp .now { font-size: 12px; color: var(--text-3); margin-top: 8px; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; min-height: 26px; }
.grp .thumb { margin-top: 10px; border-radius: 8px; overflow: hidden; }
.vis-tag { font-size: 11px; padding: 0 6px; height: 18px; border-radius: 4px; display: inline-flex; align-items: center; flex: none; }
.vis-pub { background: var(--ok-bg); color: var(--ok); }
.vis-int { background: var(--brand-50); color: var(--brand-700); }
.mode-auto { color: var(--ok); }
.mode-manual { color: var(--warn); font-weight: 500; }

.switcher { display: grid; grid-template-columns: 1fr 88px 1fr; gap: 12px; align-items: center; margin-top: 16px; }
.mon { background: #0b1220; border-radius: 12px; overflow: hidden; border: 3px solid #1d2939; }
.mon.pgm { border-color: #f04438; }
.mon.pvw { border-color: #12b76a; }
.mon .bar { display: flex; justify-content: space-between; align-items: center; gap: 8px; padding: 6px 10px; font-size: 12px; color: #d0d5dd; background: #101828; }
.mon .bar b { font-weight: 600; letter-spacing: 0.05em; flex: none; }
.mon.pgm .bar b { color: #fda29b; }
.mon.pvw .bar b { color: #75e0a7; }
.take { height: 88px; border-radius: 14px; border: 0; background: var(--danger); color: #fff; font-size: 16px; font-weight: 600; cursor: pointer; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px; box-shadow: 0 6px 16px rgba(240, 68, 56, 0.35); }
.take:hover:not([disabled]) { filter: brightness(0.92); }
.take[disabled] { background: var(--gray-300); box-shadow: none; cursor: not-allowed; }
.take kbd { background: rgba(255, 255, 255, 0.2); border-color: rgba(255, 255, 255, 0.35); color: #fff; }

.scenes { display: grid; grid-template-columns: repeat(9, minmax(0, 1fr)); gap: 10px; }
@media (max-width: 1280px) { .scenes { grid-template-columns: repeat(5, minmax(0, 1fr)); } }
.scene { border: 1px solid var(--border); border-radius: 10px; background: var(--bg-surface); cursor: pointer; overflow: hidden; transition: all 0.15s var(--ease); }
.scene:hover { border-color: var(--brand-200); transform: translateY(-1px); }
.scene.pv { border-color: #12b76a; box-shadow: 0 0 0 2px #12b76a55; }
.scene .nm { padding: 6px 8px; font-size: 12px; display: flex; align-items: center; justify-content: space-between; gap: 4px; }
.scene kbd { font-size: 10px; }

.ops { display: grid; grid-template-columns: 1.3fr 1fr; gap: 16px; margin-top: 16px; }
@media (max-width: 1100px) { .ops { grid-template-columns: 1fr; } }

.rundown .chips { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.chip { display: inline-flex; align-items: center; gap: 6px; height: 26px; padding: 0 10px; border-radius: 13px; background: var(--gray-100); font-size: 12px; }
.chip .d { color: var(--text-3); font-family: var(--font-num); }
.chip.cur { background: var(--brand-50); color: var(--brand-700); }
.sep-arrow { color: var(--text-4); font-size: 12px; }
.rundown tr.now td { background: var(--brand-50); }

.seg-grid { display: grid; grid-template-columns: 1fr 200px; gap: 20px; }
.seg-item { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid var(--border); border-radius: 10px; background: var(--bg-surface); margin-bottom: 8px; cursor: grab; }
.seg-item.drag { opacity: 0.4; }
.seg-item .grip { color: var(--text-4); flex: none; }
.seg-item .mini { width: 72px; border-radius: 4px; overflow: hidden; flex: none; }
.dur-in { width: 72px; }

.assets { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 14px; }
.asset { border: 1px solid var(--border); border-radius: 12px; overflow: hidden; background: var(--bg-surface); }
.asset .cov { aspect-ratio: 16 / 9; position: relative; background: #030a1a; display: grid; place-items: center; overflow: hidden; }
.asset .cov img, .asset .cov video { width: 100%; height: 100%; object-fit: contain; }
.asset .cov .ntc { padding: 12px; color: #e6f1ff; font-size: 14px; text-align: center; line-height: 1.4; display: -webkit-box; -webkit-line-clamp: 4; line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; }
.asset .cov .dur { position: absolute; right: 6px; bottom: 6px; background: rgba(0, 0, 0, 0.65); color: #fff; font-size: 11px; padding: 1px 6px; border-radius: 4px; font-family: var(--font-num); }
.asset .meta { padding: 10px 12px; font-size: 13px; }
.asset .meta .sub { color: var(--text-3); font-size: 12px; margin-top: 2px; display: flex; justify-content: space-between; }
.drop { border: 1.5px dashed var(--border-strong); border-radius: 12px; display: grid; place-items: center; text-align: center; color: var(--text-3); font-size: 13px; padding: 20px; min-height: 160px; background: var(--gray-25); cursor: pointer; }
.drop:hover { border-color: var(--brand-500); color: var(--brand-600); }
.wall { background: #030a1a; border-radius: 12px; padding: 20px; display: grid; gap: 12px; }
.wall .lab { font-size: 11px; color: #8fa8d0; letter-spacing: 0.1em; }
.wall .tier { display: flex; flex-wrap: wrap; gap: 10px; justify-content: center; }
.wall .it { display: grid; place-items: center; border-radius: 8px; background: rgba(255, 255, 255, 0.92); color: #0b1a33; font-weight: 600; padding: 6px; overflow: hidden; }
.wall .it img { max-width: 100%; max-height: 100%; object-fit: contain; }
.wall .tier.title .it { width: 60%; height: 70px; }
.wall .tier.gold .it { width: calc(50% - 5px); height: 46px; font-size: 13px; }
.wall .tier.silver .it { width: calc(25% - 8px); height: 32px; font-size: 12px; }

.code-in { display: flex; gap: 8px; justify-content: center; margin: 8px 0 4px; }
.code-in input { width: 48px; height: 56px; text-align: center; font-size: 24px; font-family: var(--font-num); border: 1px solid var(--border-strong); border-radius: 10px; outline: none; background: var(--bg-surface); color: var(--text-1); }
.code-in input:focus { border-color: var(--brand-500); box-shadow: 0 0 0 3px var(--brand-100); }
</style>
