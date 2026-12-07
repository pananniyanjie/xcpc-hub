<script setup lang="ts">
/**
 * 赛场大屏（原型 prototype/screen-venue.html）。画布 1920×1080 由 ScreenLayout 等比缩放。
 * 场景：倒计时 / 实时榜单 / 封榜 / 滚榜 / 颁奖 / 寻座。场景来源优先级：控制台配对下发 > URL ?scene= > 比赛阶段。
 * 数据全部来自 GET /api/v1/contests/{cid}/screen/venue（公众视角：隐藏队伍不出现，封榜后的提交以“?”表示）。
 * 滚榜与颁奖由控制台播控（大屏没有按钮）：滚榜画面取 /screen/resolver（只含已揭晓的结果），颁奖取 /screen/ceremony 的当前批次；
 * 控制台每次操作都会更新版本号，大屏通过轮询（或预览时的实时通道）拿到新版本后立即刷新。
 * 加入屏组的大屏按“大屏播控”的节目单轮播（一血墙 / 统计 / 公告 / 赞助商 / 素材），并叠加插播与紧急广播。
 */
import { computed, inject, nextTick, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { useRoute } from 'vue-router'
import { Award, Megaphone } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore, type RoomMapElement } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { formatNumber } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import RoomMap from '@/components/RoomMap.vue'
import BalloonMapScene from './BalloonMapScene.vue'

interface Problem { id: string; label: string; name: string; rgb: string; color_name: string }
interface Cell { solved: boolean; first: boolean; time: number; tries: number; pending: number }
interface Row { rank: number; team_id: string; name: string; org: string; solved: number; penalty: number; cells: Cell[]; org_short?: string; logo_url?: string }
interface FirstBlood { problem_id: string; team_id: string; team_name: string; org: string; minute: number }
interface Highlight { id: string; kind: string; team_id: string; team_name: string; org: string; problem_id?: string; label?: string; rgb?: string; count?: number; prev_team_name?: string; minute: number }
interface FeedItem {
  id: string; team_name: string; org: string; problem_id: string; label: string; rgb: string; minute: number; sec?: number
  status?: 'JUDGING' | 'AC' | 'REJECTED' | 'FROZEN'; verdict?: string; progress?: number; first_blood: boolean
}
interface VenueRoomSeat { id: string; seat_code: string; pos_x: number; pos_y: number; status: string; team_name?: string; org?: string }
interface VenueRoom {
  id: string; name: string; floor: string; seat_count: number; assigned_count: number
  vector_elements?: RoomMapElement[] | null; seats?: VenueRoomSeat[]
}
interface VenueData {
  participation_mode?: string
  contest: {
    name: string; formal_name: string; location: string; start_time: string; duration_sec: number; freeze_duration_sec: number
    exam_stage: string; frozen: boolean; team_count: number; offline_team_count: number; checked_in: number; room_count: number
    banner_url?: string
  }
  rooms?: VenueRoom[]
  problems: Problem[]
  rows: Row[]
  first_bloods: FirstBlood[]
  feed: FeedItem[]
  highlights?: Highlight[]
  notices: string[]
  source?: { value: string; name: string; calc: 'separate' | 'merged' }
}

const route = useRoute()
const contest = useContestStore()
const realtime = useRealtimeStore()
const { terms } = useTerms(() => data.value?.participation_mode)
const pairedScene = inject<Ref<string>>('screenPairedScene', ref(''))
const particlesEnabled = inject<Ref<boolean>>('screenParticlesEnabled', ref(true))
const screenEffects = inject<Ref<Record<string, boolean>>>('screenEffects', ref({}))
const ceremonyRev = inject<Ref<string>>('screenCeremonyRev', ref(''))
const screenMessage = inject<Ref<{ id: string; title?: string; content: string } | null>>('screenMessage', ref(null))
interface ScreenAsset { id: string; kind: string; name: string; url: string; text: string; duration: number; sponsor_tier: string }
const control = inject<Ref<{ showing?: { scene: string; asset?: ScreenAsset }; insert?: { mode: string; asset: ScreenAsset } | null; replay?: { replay_id: string; highlight: Highlight; until?: number } | null; emergency?: string; sponsors?: ScreenAsset[]; group?: { events?: Record<string, boolean>; data_source?: string; event_calc?: string; theme_style?: string } } | null>>('screenControl', ref(null))
const injectedThemeStyle = inject<Ref<'classic' | 'icpc_live'>>('screenThemeStyle', ref('classic'))
const injectedReplay = inject<Ref<{ replay_id: string; highlight: Highlight; until?: number } | null>>('screenReplay', ref(null))
const themeStyle = computed<'classic' | 'icpc_live'>(() => {
  if (route.query.style === 'icpc_live') return 'icpc_live'
  if (route.query.style === 'classic') return 'classic'
  const gStyle = control.value?.group?.theme_style || injectedThemeStyle.value
  return gStyle === 'icpc_live' ? 'icpc_live' : 'classic'
})
/** 数据来源与事件计算方式：屏组设置；地址栏 ?src= &calc= 可覆盖（未分组大屏、预览用） */
const srcParams = computed(() => {
  const q = route.query
  const src = typeof q.src === 'string' ? q.src : control.value?.group?.data_source || ''
  const calc = typeof q.calc === 'string' ? q.calc : control.value?.group?.event_calc || 'separate'
  return { src, calc: calc === 'merged' ? 'merged' : 'separate' }
})
const srcQuery = computed(() => (srcParams.value.src ? `?src=${encodeURIComponent(srcParams.value.src)}&calc=${srcParams.value.calc}` : ''))
/** 控制台“特效”开关；未设置时默认开启。一血动画同时受屏组“自动事件”开关控制 */
const fx = (k: string) => screenEffects.value?.[k] !== false && control.value?.group?.events?.[k] !== false
const showAsset = computed(() => control.value?.showing?.asset || null)
const insert = computed(() => control.value?.insert || null)
const emergency = computed(() => control.value?.emergency || '')
const sponsorTiers = computed(() => {
  const list = control.value?.sponsors || []
  return [
    { key: 'title', label: '冠名赞助', items: list.filter((a) => a.sponsor_tier === 'title') },
    { key: 'gold', label: '金牌赞助', items: list.filter((a) => a.sponsor_tier === 'gold') },
    { key: 'silver', label: '银牌赞助', items: list.filter((a) => a.sponsor_tier !== 'title' && a.sponsor_tier !== 'gold') },
  ].filter((t) => t.items.length)
})

const data = ref<VenueData | null>(null)
const broadcast = ref<{ title?: string; content?: string } | null>(null)
const banner = computed(() => screenMessage.value || broadcast.value)
// 机房列表随大屏数据下发（大屏设备未登录，读不到控制台的机房列表）
const venueRooms = computed(() => data.value?.rooms || [])
const seatRoomIdx = ref(0)
let seatRoomSwitchAt = 0
const activeSeatRoom = computed<VenueRoom | null>(() => {
  if (!venueRooms.value.length) return null
  return venueRooms.value[seatRoomIdx.value % venueRooms.value.length]
})
function selectSeatRoom(i: number) {
  seatRoomIdx.value = i
  seatRoomSwitchAt = Date.now()
}
interface CerTeam { team_id: string; name: string; org: string; rank: number; seat_code: string; photo_url: string; crops: Record<string, { x: number; y: number; w: number; h: number }>; logo_url: string; avatar_url: string; members: string[]; org_short?: string; banner_url?: string }
interface ResolverData {
  step: number; total: number; finished: boolean; problems: Problem[]; rows: (Row & { settled: boolean })[]; cursor: number; rev: string
  last?: { kind: 'reveal' | 'settle'; team_id: string; prob?: number; solved?: boolean; award?: { citations: string[]; tier: string; team: CerTeam } }
}
const rs = ref<ResolverData | null>(null)
const cer = ref<{ count: number; index: number; visual_mode: string; batch?: { citation: string; tier: string; part: number; parts: number; teams: CerTeam[] } } | null>(null)
const cid = computed(() => contest.currentContestId)

/* ---------------- 时间 ---------------- */
const now = computed(() => contest.calibratedNowMs)
const startMs = computed(() => (data.value?.contest.start_time ? Date.parse(data.value.contest.start_time) : NaN))
const endMs = computed(() => startMs.value + (data.value?.contest.duration_sec || 0) * 1000)
const beforeStart = computed(() => Number.isNaN(startMs.value) || now.value < startMs.value)
const ended = computed(() => !beforeStart.value && now.value >= endMs.value)
const fmtClock = (sec: number) => [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60].map((v) => String(Math.max(0, v)).padStart(2, '0')).join(':')
const toStartSec = computed(() => (Number.isNaN(startMs.value) ? 0 : Math.max(0, Math.floor((startMs.value - now.value) / 1000))))
const remainSec = computed(() => Math.max(0, Math.floor((endMs.value - now.value) / 1000)))
const wallClock = computed(() => new Date(now.value).toLocaleTimeString('zh-CN', { hour12: false }))
const startText = computed(() => {
  if (Number.isNaN(startMs.value)) return '开赛时间待定'
  const d = new Date(startMs.value)
  return `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')} 开始`
})
const hoursText = (sec: number) => (sec % 3600 === 0 ? `${sec / 3600} 小时` : `${Math.round(sec / 60)} 分钟`)

/* ---------------- 场景 ---------------- */
type Scene = 'countdown' | 'board' | 'frozen' | 'resolver' | 'ceremony' | 'seat_map' | 'balloon_map' | 'fb_wall' | 'stats' | 'notice' | 'sponsor' | 'asset'
const scene = computed<Scene>(() => {
  const forced = pairedScene.value || (typeof route.query.scene === 'string' ? route.query.scene : '')
  const map: Record<string, Scene> = {
    countdown: 'countdown', idle: 'countdown', scoreboard: 'board', board: 'board', frozen: 'frozen',
    resolver: 'resolver', ceremony: 'ceremony', seat_map: 'seat_map', balloon_map: 'balloon_map',
    fb_wall: 'fb_wall', stats: 'stats', notice: 'notice', sponsor: 'sponsor', asset: 'asset',
  }
  if (forced && map[forced]) return map[forced]
  const st = data.value?.contest.exam_stage || contest.currentStage
  if (st === 'SEAT_REGISTRATION' || st === 'ARRIVAL_CHECKIN') return 'seat_map'
  if (beforeStart.value || ['PRE_LOCKED', 'NOTICE_READING', 'IDENTITY_VERIFY', 'COUNTDOWN_LOCKED'].includes(st)) return 'countdown'
  if (data.value?.contest.frozen) return 'frozen'
  return 'board'
})
const isFrozen = computed(() => scene.value === 'frozen' || (scene.value === 'resolver' && !!data.value?.contest.frozen))
const stagePill = computed(() => {
  if (scene.value === 'countdown') return { text: '即将开始', cls: '' }
  if (scene.value === 'resolver') return { text: '揭榜中', cls: 'frozen' }
  if (data.value?.contest.exam_stage === 'PAUSED_LOCKED') return { text: '已暂停', cls: 'paused' }
  if (ended.value) return { text: '已结束', cls: 'frozen' }
  if (isFrozen.value) return { text: '已封榜', cls: 'frozen' }
  return { text: '进行中', cls: '' }
})
const clockLabel = computed(() => (scene.value === 'countdown' ? '距离开赛' : ended.value || scene.value === 'resolver' ? '比赛已结束' : '比赛剩余时间'))
const clockValue = computed(() => (scene.value === 'countdown' ? fmtClock(toStartSec.value) : ended.value || scene.value === 'resolver' ? '00:00:00' : fmtClock(remainSec.value)))

/* ---------------- 榜单与匀速滚动（不翻页、不溢出容器） ---------------- */
const ROW_H = 54
const rows = computed<Row[]>(() => (scene.value === 'resolver' && rs.value ? rs.value.rows : data.value?.rows || []))
const problems = computed<Problem[]>(() => (scene.value === 'resolver' && rs.value ? rs.value.problems : data.value?.problems || []))
const spotIndex = computed(() => (scene.value === 'resolver' && rs.value ? rs.value.cursor : -1))
const revealKey = computed(() => (rs.value?.last?.kind === 'reveal' ? `${rs.value.last.team_id}:${rs.value.last.prob}` : ''))
const boardBodyEl = ref<HTMLElement | null>(null)
const boardBodyH = ref(540)
const scrollY = ref(0)
const scrollHover = ref(false)
const LOOP_GAP_H = 36
const singleListH = computed(() => rows.value.length * ROW_H)
const shouldAutoScroll = computed(() =>
  (scene.value === 'board' || scene.value === 'frozen') && singleListH.value > boardBodyH.value + 4,
)
const indexedRows = computed(() => rows.value.map((r, idx) => ({ ...r, idx })))
const resolverTranslateY = computed(() => {
  if (scene.value !== 'resolver' || spotIndex.value < 0) return 0
  const maxOff = Math.max(0, singleListH.value - boardBodyH.value)
  const target = spotIndex.value * ROW_H - boardBodyH.value * 0.45
  return Math.max(0, Math.min(maxOff, Math.round(target)))
})
const activeTranslateY = computed(() => (scene.value === 'resolver' ? resolverTranslateY.value : scrollY.value))
const boardSub = computed(() => {
  if (scene.value === 'resolver') return rs.value ? (rs.value.finished ? '揭晓完成 · 最终排名' : `按名次自下而上揭晓 · 第 ${rs.value.step} / ${rs.value.total} 步`) : '正在加载'
  if (isFrozen.value) return '封榜时数据 · 待定提交以 ? 表示'
  if (!rows.value.length) return '暂无榜单数据'
  return shouldAutoScroll.value
    ? `共 ${terms.value.entryCount(rows.value.length)} · 匀速循环滚动`
    : `共 ${terms.value.entryCount(rows.value.length)}`
})
const gridCols = computed(() => {
  const n = Math.max(1, problems.value.length)
  const pw = Math.min(58, Math.floor((1236 - 28 - 64 - 44 - 220 - 64 - 86) / n))
  return `64px 44px minmax(0,1fr) repeat(${n}, ${pw}px) 64px 86px`
})

// 学校头像：取学校名首字，颜色由名称散列得到（装饰，不代表任何数据）
const ORG_COLORS = ['#1e4fa3', '#b42318', '#0b6bcb', '#027a48', '#6941c6', '#c4320a', '#155eef', '#088ab2', '#b54708', '#344054']
function orgColor(name: string) {
  let h = 0
  for (const ch of name || '?') h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return ORG_COLORS[h % ORG_COLORS.length]
}
const orgChar = (name: string) => (name || '?').replace(/^(.{0,2}省|.{0,3}市)/, '').charAt(0) || '?'

function cellView(c: Cell) {
  if (c.solved) return { cls: c.first ? 'fb' : 'ac', main: String(c.time), sub: c.tries > 1 ? `+${c.tries - 1}` : '' }
  if (c.pending > 0) return { cls: isFrozen.value || scene.value === 'resolver' ? 'frz' : 'try', main: '?', sub: String(c.tries + c.pending) }
  if (c.tries > 0) return { cls: 'wa', main: `-${c.tries}`, sub: '' }
  return { cls: '', main: '', sub: '' }
}

function feedBadge(f: FeedItem): { text: string; cls: string; prog: number } {
  if (f.status === 'JUDGING') return { text: '评测中', cls: 'judging', prog: f.progress || 56 }
  if (f.status === 'FROZEN') return { text: '待定 ?', cls: 'frz', prog: 100 }
  if (f.first_blood) return { text: '一血', cls: 'fbt', prog: 100 }
  if (f.status === 'REJECTED') {
    const map: Record<string, string> = { WA: '答案错误', TLE: '超时', MLE: '超内存', RE: '运行错', CE: '编译错', OLE: '输出超限' }
    return { text: map[f.verdict || ''] || '未通过', cls: 'rj', prog: 100 }
  }
  return { text: '通过', cls: 'ok', prog: 100 }
}

/* 通过数变化的行闪烁 + 数字翻牌 */
const prevSolved = new Map<string, number>()
const flashIds = ref<Set<string>>(new Set())

/* ---------------- 一血 ---------------- */
const fbByProblem = computed(() => new Map((data.value?.first_bloods || []).map((f) => [f.problem_id, f])))
const newFbIds = ref<Set<string>>(new Set())
const fbCanvas = ref<HTMLCanvasElement | null>(null)
let knownFb: Set<string> | null = null

/* ---------------- 自动事件（一血 / 连杀 / AK / 坚持不懈 / 登顶 / 破零） ---------------- */
interface HlView { id: string; kind: string; a: string; en: string; b: string; c: string; color: string; colors: string[] }
const KILL: Record<number, { en: string; zh: string; color: string }> = {
  3: { en: 'TRIPLE KILL', zh: '三 杀', color: '#fb923c' },
  4: { en: 'QUADRA KILL', zh: '四 杀', color: '#f43f5e' },
  5: { en: 'PENTA KILL', zh: '五 杀', color: '#c084fc' },
}
function hlView(h: Highlight): HlView | null {
  const org = h.org ? ` · ${h.org}` : ''
  const pc = h.rgb || '#facc15'
  switch (h.kind) {
    case 'first_blood': return { id: h.id, kind: h.kind, en: 'FIRST BLOOD', a: '一 血', b: `${h.label} 题`, c: `${h.team_name}${org} · 第 ${h.minute} 分钟`, color: pc, colors: [pc, '#fde68a', '#fff'] }
    case 'multi_kill': {
      const k = KILL[h.count || 3] || KILL[3]
      return { id: h.id, kind: h.kind, en: k.en, a: k.zh, b: h.team_name, c: `连续通过 ${h.count} 题，中间没有错误提交${org}`, color: k.color, colors: [k.color, pc, '#fff'] }
    }
    case 'ak': return { id: h.id, kind: h.kind, en: 'ALL KILL', a: 'A K', b: h.team_name, c: `通过全部 ${h.count} 题 · 第 ${h.minute} 分钟${org}`, color: '#facc15', colors: ['#facc15', '#f97316', '#22e39a', '#38bdf8', '#c084fc', '#fff'] }
    case 'persist': return { id: h.id, kind: h.kind, en: 'NEVER GIVE UP', a: '坚持不懈', b: h.team_name, c: `${h.label} 题提交到第 ${h.count} 次以上，终于通过${org}`, color: '#22d3ee', colors: ['#22d3ee', pc, '#fff'] }
    case 'take_lead': return { id: h.id, kind: h.kind, en: 'NEW LEADER', a: '遥遥领先', b: h.team_name, c: `超越 ${h.prev_team_name || '原第一名'}，登顶榜首 · 已通过 ${h.count} 题`, color: '#facc15', colors: ['#facc15', '#fde68a', '#fff'] }
  }
  return null
}
const hlQueue: HlView[] = []
const hlNow = ref<HlView | null>(null)
const toasts = ref<{ id: string; text: string; color: string }[]>([])
let hlBusy = false
let hlRaf = 0
/** 可播放自动事件的场景（滚榜、颁奖、倒计时等正式环节不打断） */
const hlScene = computed(() => ['board', 'frozen', 'fb_wall', 'stats', 'balloon_map'].includes(scene.value))
function enqueueHighlights(list: Highlight[], force = false) {
  if (!force && (!particlesEnabled.value || !hlScene.value)) return
  for (const h of list) {
    if (!force && !fx(h.kind)) continue
    if (h.kind === 'first_solve') {
      const t = { id: `${h.id}-${force ? Date.now() : 0}`, text: `${h.team_name} 破零 · 通过 ${h.label} 题`, color: h.rgb || '#22e39a' }
      toasts.value = [...toasts.value.slice(-3), t]
      setTimeout(() => { toasts.value = toasts.value.filter((x) => x.id !== t.id) }, 4500)
      continue
    }
    const v = hlView(h)
    if (v) {
      if (force) v.id = `${v.id}-replay-${Date.now()}`
      hlQueue.push(v)
    }
  }
  // 积压过多时只保留最近的，避免回放或补数据时连播
  while (hlQueue.length > 6) hlQueue.shift()
  if (!hlBusy) nextHighlight()
}
function nextHighlight() {
  const v = hlQueue.shift()
  if (!v) { hlBusy = false; hlNow.value = null; return }
  hlBusy = true
  hlNow.value = v
  nextTick(() => runFireworks(v.colors, v.kind === 'ak' || v.kind === 'take_lead' ? 9 : 6))
  setTimeout(() => { hlNow.value = null; setTimeout(nextHighlight, 500) }, 6200)
}
/** 烟花：多轮升空后炸开，带拖尾 */
function runFireworks(colors: string[], bursts: number) {
  const cv = fbCanvas.value
  const ctx = cv?.getContext('2d')
  if (!cv || !ctx) return
  cancelAnimationFrame(hlRaf)
  type P = { x: number; y: number; vx: number; vy: number; life: number; decay: number; c: string; r: number; rocket?: boolean; ty?: number }
  const parts: P[] = []
  const t0 = performance.now()
  const launches = Array.from({ length: bursts }, (_, i) => ({ at: 150 + i * (4200 / bursts) + Math.random() * 200, done: false }))
  const step = (t: number) => {
    for (const l of launches) {
      if (!l.done && t - t0 >= l.at) {
        l.done = true
        const x = 260 + Math.random() * 1400
        parts.push({ x, y: 1080, vx: (Math.random() - 0.5) * 2, vy: -(16 + Math.random() * 5), life: 1, decay: 0, c: '#fff', r: 3, rocket: true, ty: 180 + Math.random() * 320 })
      }
    }
    // 拖尾：逐帧擦淡
    ctx.globalCompositeOperation = 'destination-out'
    ctx.fillStyle = 'rgba(0,0,0,0.22)'
    ctx.fillRect(0, 0, 1920, 1080)
    ctx.globalCompositeOperation = 'lighter'
    for (let i = parts.length - 1; i >= 0; i--) {
      const q = parts[i]
      q.x += q.vx; q.y += q.vy
      if (q.rocket) {
        q.vy += 0.18
        if (q.y <= (q.ty || 300) || q.vy >= -2) {
          parts.splice(i, 1)
          const c = colors[Math.floor(Math.random() * colors.length)]
          const n = 90 + Math.floor(Math.random() * 50)
          for (let k = 0; k < n; k++) {
            const a = (k / n) * Math.PI * 2
            const v = 3 + Math.random() * 6
            parts.push({ x: q.x, y: q.y, vx: Math.cos(a) * v, vy: Math.sin(a) * v, life: 1, decay: 0.008 + Math.random() * 0.01, c: Math.random() < 0.15 ? '#fff' : c, r: 2 + Math.random() * 2.5 })
          }
          continue
        }
      } else {
        q.vy += 0.07; q.vx *= 0.985; q.vy *= 0.985; q.life -= q.decay
        if (q.life <= 0) { parts.splice(i, 1); continue }
      }
      ctx.globalAlpha = Math.max(0, q.life)
      ctx.fillStyle = q.c
      ctx.beginPath(); ctx.arc(q.x, q.y, q.r, 0, 7); ctx.fill()
    }
    ctx.globalAlpha = 1
    ctx.globalCompositeOperation = 'source-over'
    if (parts.length || launches.some((l) => !l.done)) hlRaf = requestAnimationFrame(step)
    else ctx.clearRect(0, 0, 1920, 1080)
  }
  ctx.clearRect(0, 0, 1920, 1080)
  hlRaf = requestAnimationFrame(step)
}
let knownHl: Set<string> | null = null

/* ---------------- 数据加载 ---------------- */
let loadSequence = 0
let displayedSequence = 0
async function load() {
  const contestId = cid.value
  const query = srcQuery.value
  if (!contestId) return
  const sequence = ++loadSequence
  try {
    const res = await api.get<VenueData>(`/api/v1/contests/${encodeURIComponent(contestId)}/screen/venue${query}`)
    if (contestId !== cid.value || query !== srcQuery.value || sequence < displayedSequence) return
    displayedSequence = sequence
    // 行闪烁：通过数增加
    const flashed = new Set<string>()
    for (const r of res.rows || []) {
      const prev = prevSolved.get(r.team_id)
      if (prev !== undefined && r.solved > prev) flashed.add(r.team_id)
      prevSolved.set(r.team_id, r.solved)
    }
    flashIds.value = fx('flip_num') ? flashed : new Set()
    // 新一血（一血墙高亮）与自动事件：首次加载只记录，不播放
    const ids = new Set((res.first_bloods || []).map((f) => f.problem_id))
    const hls = res.highlights || []
    if (knownFb) newFbIds.value = new Set((res.first_bloods || []).filter((f) => !knownFb!.has(f.problem_id)).map((f) => f.problem_id))
    data.value = res
    if (knownHl) enqueueHighlights(hls.filter((h) => !knownHl!.has(h.id)))
    knownFb = ids
    knownHl = new Set(hls.map((h) => h.id))
  } catch {
    // 网络抖动时保留上一次画面
  }
}
async function loadResolver() {
  if (!cid.value || scene.value !== 'resolver') return
  try {
    rs.value = await api.get<ResolverData>(`/api/v1/contests/${encodeURIComponent(cid.value)}/screen/resolver`)
  } catch {
    // 保留上一帧
  }
}
async function loadCeremony() {
  if (!cid.value || scene.value !== 'ceremony') return
  try {
    cer.value = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid.value)}/screen/ceremony`)
  } catch {
    // 保留上一帧
  }
}
/** 按裁剪框（图片宽高的 0–1 比例）显示主图；容器比例需与裁剪比例一致 */
function cropStyle(url: string, c?: { x: number; y: number; w: number; h: number }) {
  if (!c || (c.w >= 0.999 && c.h >= 0.999)) return { backgroundImage: `url(${url})`, backgroundSize: 'cover', backgroundPosition: 'center' }
  const px = c.w >= 0.999 ? 0 : (c.x / (1 - c.w)) * 100
  const py = c.h >= 0.999 ? 0 : (c.y / (1 - c.h)) * 100
  return { backgroundImage: `url(${url})`, backgroundSize: `${100 / c.w}% ${100 / c.h}%`, backgroundPosition: `${px}% ${py}%` }
}
const visual = computed(() => cer.value?.visual_mode || 'BADGE_AND_PHOTO')
const showPhoto = (t: CerTeam) => !!(t.photo_url || t.banner_url) && (visual.value === 'SITE_PHOTO' || visual.value === 'BADGE_AND_PHOTO')
/** 照片可选：缺照片时用赛事横幅图代替 */
const photoOf = (t: CerTeam, ratio: '4:3' | '16:9') => (t.photo_url ? cropStyle(t.photo_url, t.crops?.[ratio]) : { backgroundImage: `url(${t.banner_url})`, backgroundSize: 'cover', backgroundPosition: 'center' })
const showAvatar = (t: CerTeam) => visual.value === 'TEAM_AVATAR' && !!t.avatar_url
const TIER_COLOR: Record<string, string> = { GOLD: '#facc15', FIRST_PRIZE: '#facc15', CHAMPION: '#facc15', SILVER: '#e2e8f0', SECOND_PRIZE: '#e2e8f0', BRONZE: '#f59e0b', THIRD_PRIZE: '#f59e0b', HONORABLE: '#7dd3fc', t1: '#facc15', t2: '#e2e8f0', t3: '#f59e0b', hm: '#7dd3fc' }

/* ---------------- 背景粒子 ---------------- */
const ptCanvas = ref<HTMLCanvasElement | null>(null)
let ptRaf = 0
function startParticles() {
  const cv = ptCanvas.value
  const ctx = cv?.getContext('2d')
  if (!cv || !ctx) return
  const ps = Array.from({ length: 56 }, () => ({ x: Math.random() * 1920, y: Math.random() * 1080, r: Math.random() * 1.8 + 0.4, vx: (Math.random() - 0.5) * 0.25, vy: -Math.random() * 0.3 - 0.05, a: Math.random() }))
  let last = 0
  const draw = (t: number) => {
    ptRaf = requestAnimationFrame(draw)
    if (t - last < 33) return
    last = t
    ctx.clearRect(0, 0, 1920, 1080)
    if (!particlesEnabled.value || !fx('particles')) return
    for (const p of ps) {
      p.x += p.vx; p.y += p.vy; p.a += 0.02
      if (p.y < -10) { p.y = 1090; p.x = Math.random() * 1920 }
      ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, 7)
      ctx.fillStyle = `rgba(0,210,255,${0.25 + 0.35 * Math.abs(Math.sin(p.a))})`
      ctx.fill()
    }
    for (let i = 0; i < ps.length; i++) for (let j = i + 1; j < ps.length; j++) {
      const dx = ps[i].x - ps[j].x
      const dy = ps[i].y - ps[j].y
      const d = dx * dx + dy * dy
      if (d < 14000) {
        ctx.strokeStyle = `rgba(30,144,255,${0.12 * (1 - d / 14000)})`
        ctx.beginPath(); ctx.moveTo(ps[i].x, ps[i].y); ctx.lineTo(ps[j].x, ps[j].y); ctx.stroke()
      }
    }
  }
  ptRaf = requestAnimationFrame(draw)
}

let cerTimer: ReturnType<typeof setInterval> | null = null
let pollTimer: ReturnType<typeof setInterval> | null = null
let seatRotTimer: ReturnType<typeof setInterval> | null = null
let bcTimer: ReturnType<typeof setTimeout> | null = null
let scrollRaf = 0
let boardRo: ResizeObserver | null = null
const lastReplayId = ref('')
const offs: (() => void)[] = []

function measureBoardBody() {
  if (boardBodyEl.value && boardBodyEl.value.clientHeight > 80) {
    boardBodyH.value = boardBodyEl.value.clientHeight
  }
}

function startBoardScroll() {
  let prevTs = 0
  const step = (ts: number) => {
    scrollRaf = requestAnimationFrame(step)
    if (!prevTs) { prevTs = ts; return }
    const dt = Math.min(0.1, (ts - prevTs) / 1000)
    prevTs = ts
    measureBoardBody()
    if (!shouldAutoScroll.value) {
      scrollY.value = 0
      return
    }
    if (scrollHover.value) return
    const cycleH = singleListH.value + LOOP_GAP_H
    let next = scrollY.value + dt * 26 // 26 px/s 匀速平滑滚动
    if (next >= cycleH) next -= cycleH
    scrollY.value = next
  }
  scrollRaf = requestAnimationFrame(step)
}

watch(
  () => injectedReplay.value?.replay_id || control.value?.replay?.replay_id || '',
  (rid) => {
    if (!rid || rid === lastReplayId.value) return
    lastReplayId.value = rid
    const hl = injectedReplay.value?.highlight || control.value?.replay?.highlight
    if (hl) enqueueHighlights([hl], true)
  },
  { immediate: true },
)

watch(cid, () => {
  data.value = null
  knownFb = null
  knownHl = null
  prevSolved.clear()
  scrollY.value = 0
  load()
}, { immediate: true })
/* 切换数据来源 / 计算方式：重新加载，不把切换前后的差异当作新事件播放 */
watch(srcQuery, () => {
  knownFb = null
  knownHl = null
  prevSolved.clear()
  scrollY.value = 0
  load()
})
watch(scene, (s) => {
  scrollY.value = 0
  nextTick(measureBoardBody)
  if (s === 'resolver') loadResolver()
  if (s === 'ceremony') loadCeremony()
})
watch(ceremonyRev, () => { loadResolver(); loadCeremony() })

onMounted(() => {
  pollTimer = setInterval(load, 5000)
  // 兜底：预览窗口没有轮询版本号时，也能跟上控制台
  cerTimer = setInterval(() => { loadResolver(); loadCeremony() }, 4000)
  seatRotTimer = setInterval(() => {
    if (scene.value === 'seat_map' && venueRooms.value.length > 1 && Date.now() - seatRoomSwitchAt > 20000) {
      seatRoomIdx.value++
      seatRoomSwitchAt = Date.now()
    }
  }, 4000)
  startParticles()
  startBoardScroll()
  if (typeof ResizeObserver !== 'undefined') {
    boardRo = new ResizeObserver(measureBoardBody)
    if (boardBodyEl.value) boardRo.observe(boardBodyEl.value)
  }
  offs.push(
    realtime.on('screen', (payload, event) => {
      if (event?.contest_id === cid.value && payload?.event === 'contest_timing_updated') load()
    }),
    realtime.on('broadcast', (b: any) => {
      load()
      // 只有勾选了“同时显示在赛场大屏”的全场广播才在大屏上显示横幅
      if (!b?.screen) return
      broadcast.value = b
      if (bcTimer) clearTimeout(bcTimer)
      bcTimer = setTimeout(() => { broadcast.value = null }, 15000)
    }),
  )
})
onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  if (cerTimer) clearInterval(cerTimer)
  if (seatRotTimer) clearInterval(seatRotTimer)
  if (bcTimer) clearTimeout(bcTimer)
  boardRo?.disconnect()
  cancelAnimationFrame(ptRaf)
  cancelAnimationFrame(hlRaf)
  cancelAnimationFrame(scrollRaf)
  offs.forEach((f) => f())
})

/* ---------------- 统计 ---------------- */
const probStats = computed(() => {
  const rs0 = data.value?.rows || []
  return problems.value.map((p, j) => {
    let ac = 0
    let tried = 0
    let subs = 0
    for (const r of rs0) {
      const c = r.cells[j]
      if (!c) continue
      if (c.solved) ac++
      if (c.tries + c.pending > 0) tried++
      subs += c.tries + c.pending
    }
    return { ...p, ac, tried, subs }
  })
})
const statMax = computed(() => Math.max(1, ...probStats.value.map((p) => p.tried)))
const solveDist = computed(() => {
  const n = problems.value.length
  const counts = Array.from({ length: n + 1 }, () => 0)
  for (const r of data.value?.rows || []) counts[Math.min(n, r.solved)]++
  return counts
})
const distMax = computed(() => Math.max(1, ...solveDist.value))

const RING = 1759
const ringOffset = computed(() => RING * (1 - Math.min(1, toStartSec.value / 600)))
const contestTitle = computed(() => data.value?.contest.formal_name || data.value?.contest.name || contest.currentContest?.name || 'XCPC 程序设计竞赛')
</script>

<template>
  <div class="vs" :class="`theme-${themeStyle}`">
    <div v-if="data?.contest.banner_url" class="banner-backdrop" :style="{ backgroundImage: `url(${data.contest.banner_url})` }" />
    <div class="grid-bg" />
    <canvas ref="ptCanvas" class="particles" width="1920" height="1080" />

    <!-- 页头 -->
    <div class="hd">
      <div class="l">
        <div class="name">{{ contestTitle }}</div>
        <div class="sub">
          <span class="stage" :class="stagePill.cls">{{ stagePill.text }}</span>
          <span v-if="data?.contest.location">{{ data.contest.location }}</span>
          <span v-if="data">{{ terms.entryCount(formatNumber(data.contest.team_count)) }} · {{ problems.length }} 题</span>
          <span v-if="data?.source?.value" class="src-pill">{{ data.source.name }}<template v-if="data.source.calc === 'merged'"> · 全场排名</template></span>
        </div>
      </div>
      <div class="c">
        <div class="k">{{ clockLabel }}</div>
        <div class="t num glow">{{ clockValue }}</div>
      </div>
      <div class="r">
        <div class="k">北京时间</div>
        <div class="v num">{{ wallClock }}</div>
      </div>
    </div>
    <div class="hd-line" />

    <!-- 广播横幅 -->
    <div v-if="banner" class="bc">
      <Megaphone :size="24" /><strong>{{ banner.title || '赛务广播' }}</strong><span>{{ banner.content }}</span>
    </div>

    <!-- 倒计时 -->
    <div v-if="scene === 'countdown'" class="scene">
      <div class="cd">
        <div class="ring">
          <div class="orbit" />
          <svg viewBox="0 0 620 620">
            <defs>
              <linearGradient id="vs-rg" x1="0" x2="1"><stop offset="0" stop-color="#00d2ff" /><stop offset="1" stop-color="#1e90ff" /></linearGradient>
            </defs>
            <circle cx="310" cy="310" r="280" fill="none" stroke="rgba(64,158,255,.15)" stroke-width="18" />
            <circle
              cx="310" cy="310" r="280" fill="none" stroke="url(#vs-rg)" stroke-width="18" stroke-linecap="round"
              :stroke-dasharray="RING" :stroke-dashoffset="ringOffset" class="arc"
            />
          </svg>
          <div class="in">
            <div class="k">距离开赛</div>
            <div class="t num glow">{{ toStartSec >= 3600 ? fmtClock(toStartSec) : fmtClock(toStartSec).slice(3) }}</div>
            <div class="s">{{ startText }}</div>
          </div>
        </div>
        <div class="cd-info">
          <div v-if="data" class="it"><span>比赛时长</span><span class="num">{{ hoursText(data.contest.duration_sec) }}</span></div>
          <div v-if="data && data.contest.freeze_duration_sec > 0" class="it"><span>封榜</span><span class="num">最后 {{ hoursText(data.contest.freeze_duration_sec) }}</span></div>
          <div v-if="data" class="it">
            <span>{{ terms.entries }}</span>
            <span class="num">{{ formatNumber(data.contest.team_count) }} 支<template v-if="data.contest.room_count"> · {{ data.contest.room_count }} 个机房</template></span>
          </div>
          <div v-if="data && data.contest.offline_team_count" class="it">
            <span>已检录</span><span class="num ok">{{ data.contest.checked_in }} / {{ data.contest.offline_team_count }}</span>
          </div>
          <div class="panel notice">请选手在座位上等待，比赛开始后题目将自动解锁。如遇设备问题，请举手示意监考老师。</div><!-- copy-ok: 面向选手 -->
        </div>
      </div>
    </div>

    <!-- 寻座（默认使用机房平面布局，支持平移缩放与多机房轮播） -->
    <div v-else-if="scene === 'seat_map'" class="scene">
      <div class="panel seat-panel">
        <div class="ptitle">
          寻座指引
          <small v-if="activeSeatRoom">
            {{ activeSeatRoom.name }} · {{ activeSeatRoom.floor }} · {{ formatNumber(activeSeatRoom.assigned_count || activeSeatRoom.seat_count) }} 个机位 · 请按参赛证上的机位号入座
          </small>
          <small v-else>请按参赛证上的机位号入座</small>
          <div v-if="venueRooms.length > 1" class="rm-tabs">
            <button
              v-for="(rm, i) in venueRooms"
              :key="rm.id"
              type="button"
              class="rm-tab"
              :class="{ on: activeSeatRoom?.id === rm.id }"
              @click="selectSeatRoom(i)"
            >{{ rm.name }}</button>
          </div>
        </div>
        <div v-if="activeSeatRoom" class="seat-map-stage">
          <RoomMap
            :key="activeSeatRoom.id"
            :seats="activeSeatRoom.seats || []"
            :elements="activeSeatRoom.vector_elements || []"
            :key-of="(s: VenueRoomSeat) => s.id"
            :seat-w="96"
            :seat-h="60"
            :max-scale="2.0"
            fill
            dark
          >
            <template #default="{ seat }">
              <div class="vs-seat-node" :class="seat.status === 'spare' ? 'spare' : seat.team_name ? 'assigned' : 'empty'">
                <span class="sc num">{{ seat.seat_code }}</span>
                <span class="snm">{{ seat.team_name || (seat.status === 'spare' ? '备用机' : '空置') }}</span>
                <span v-if="seat.org" class="sorg">{{ seat.org }}</span>
              </div>
            </template>
          </RoomMap>
        </div>
        <div v-else class="empty">机房信息尚未配置</div>
      </div>
    </div>

    <!-- 机位气球图 -->
    <div v-else-if="scene === 'balloon_map'" class="scene">
      <BalloonMapScene :cid="cid" :src="srcParams.src" :enabled="particlesEnabled && fx('balloon_map')" />
    </div>

    <!-- 一血墙 -->
    <div v-else-if="scene === 'fb_wall'" class="scene">
      <div class="panel full">
        <div class="ptitle">一血墙<small>{{ fbByProblem.size }} / {{ problems.length }} 题已产生一血</small></div>
        <div class="fbx-grid" :class="`n${Math.min(problems.length, 15)}`">
          <div v-for="p in problems" :key="p.id" class="fbx" :class="{ none: !fbByProblem.get(p.id), new: newFbIds.has(p.id) }" :style="{ '--c': p.rgb }">
            <div class="bal" :style="{ background: p.rgb }">{{ p.label }}</div>
            <template v-if="fbByProblem.get(p.id)">
              <b>{{ fbByProblem.get(p.id)!.team_name }}</b>
              <small>{{ fbByProblem.get(p.id)!.org }}</small>
              <span class="num">第 {{ fbByProblem.get(p.id)!.minute }} 分钟</span>
            </template>
            <template v-else><small>暂无一血</small></template>
          </div>
        </div>
        <div v-if="!problems.length" class="empty">题目公布后显示</div>
      </div>
    </div>

    <div v-else-if="scene === 'stats'" class="scene">
      <div class="panel st-l">
        <div class="ptitle">各题通过情况<small>{{ isFrozen ? '封榜前数据' : '实时' }} · 绿色为通过队数，浅色为尝试队数</small></div>
        <div class="st-bars">
          <div v-for="p in probStats" :key="p.id" class="st-col">
            <div class="st-v num">{{ p.ac }}<small>/{{ p.tried }}</small></div>
            <div class="st-track">
              <div class="st-try" :style="{ height: `${(p.tried / statMax) * 100}%` }" />
              <div class="st-ac" :style="{ height: `${(p.ac / statMax) * 100}%` }" />
            </div>
            <div class="bal" :style="{ background: p.rgb }">{{ p.label }}</div>
          </div>
        </div>
        <div v-if="!problems.length" class="empty">题目公布后显示</div>
      </div>
      <div class="panel st-r">
        <div class="ptitle">通过题数分布<small>{{ terms.entryCount(formatNumber(data?.rows.length || 0)) }}</small></div>
        <div class="st-dist">
          <div v-for="(n, k) in solveDist" :key="k" class="st-d">
            <span class="k num">{{ k }} 题</span>
            <div class="bar"><i :style="{ width: `${(n / distMax) * 100}%` }" /></div>
            <span class="v num">{{ n }}</span>
          </div>
        </div>
      </div>
    </div>

    <div v-else-if="scene === 'notice'" class="scene">
      <div class="panel full notice-p">
        <div class="ptitle">赛场公告</div>
        <div v-if="showAsset?.kind === 'notice'" class="notice-big">{{ showAsset.text }}</div>
        <div v-else-if="data?.notices?.length" class="notice-list">
          <div v-for="(n, i) in data.notices" :key="i" class="notice-item"><Megaphone :size="28" />{{ n }}</div>
        </div>
        <div v-else class="empty">暂无公告</div>
      </div>
    </div>

    <div v-else-if="scene === 'sponsor'" class="scene">
      <div class="panel full">
        <div class="ptitle">鸣谢</div>
        <div class="sp-wall">
          <div v-for="t in sponsorTiers" :key="t.key" class="sp-tier" :class="t.key">
            <div class="sp-lb">{{ t.label }}</div>
            <div class="sp-row">
              <div v-for="a in t.items" :key="a.id" class="sp-it">
                <img v-if="a.url" :src="a.url" :alt="a.name" />
                <span v-else>{{ a.name }}</span>
              </div>
            </div>
          </div>
          <div v-if="!sponsorTiers.length" class="empty">尚未上传赞助商素材</div>
        </div>
      </div>
    </div>

    <div v-else-if="scene === 'asset'" class="scene">
      <div class="asset-stage">
        <video v-if="showAsset?.kind === 'video'" :key="showAsset.id" :src="showAsset.url" autoplay muted loop playsinline />
        <div v-else-if="showAsset?.kind === 'notice'" class="notice-big">{{ showAsset.text }}</div>
        <img v-else-if="showAsset?.url" :key="showAsset.id" :src="showAsset.url" :alt="showAsset.name" />
        <div v-else class="empty">素材不存在或已删除</div>
      </div>
    </div>

    <div v-else-if="scene === 'ceremony'" class="scene">
      <div class="cer">
        <div class="cer-badge" :style="{ color: TIER_COLOR[cer?.batch?.tier || ''] || '#facc15' }">
          <Award :size="34" /> {{ cer?.batch ? cer.batch.citation : '颁奖典礼' }}
          <small v-if="cer?.batch && cer.batch.parts > 1">第 {{ cer.batch.part }} / {{ cer.batch.parts }} 批</small>
        </div>
        <TransitionGroup v-if="cer?.batch" tag="div" name="aw" class="aw-grid" :class="`n${Math.min(cer.batch.teams.length, 6)}`">
          <div v-for="t in cer.batch.teams" :key="cer.index + t.team_id" class="panel aw-card">
            <div v-if="showPhoto(t)" class="aw-photo" :style="photoOf(t, '4:3')">
              <span v-if="visual === 'BADGE_AND_PHOTO' && t.logo_url" class="badge" :style="{ backgroundImage: `url(${t.logo_url})` }" />
            </div>
            <div v-else-if="showAvatar(t)" class="aw-photo" :style="{ backgroundImage: `url(${t.avatar_url})` }" />
            <div v-else-if="t.logo_url" class="aw-logo" :style="{ backgroundImage: `url(${t.logo_url})` }" />
            <div v-else-if="t.banner_url" class="aw-photo" :style="photoOf(t, '4:3')" />
            <div class="team">{{ t.name }}</div>
            <div class="org">{{ t.org_short || t.org }}<template v-if="t.rank"> · 第 {{ t.rank }} 名</template></div>
            <div v-if="t.members.length" class="mem">{{ t.members.join('　') }}</div>
          </div>
        </TransitionGroup>
        <div v-else class="empty">等待公布获奖名单</div>
      </div>
    </div>

    <!-- 榜单 / 封榜 / 滚榜 -->
    <div v-else class="scene board-scene">
      <div class="panel board">
        <div class="ptitle">{{ scene === 'resolver' ? '滚榜揭晓' : '实时榜单' }}<small>{{ boardSub }}</small></div>
        <div v-if="scene === 'resolver' && spotIndex >= 0" class="resolver-hint">正在揭晓 · 第 {{ rows[spotIndex]?.rank }} 名</div>
        <div v-else-if="scene === 'resolver' && rs?.finished" class="resolver-hint">揭晓完成</div>
        <div class="bt-head" :style="{ gridTemplateColumns: gridCols }">
          <span class="text-center">名次</span><span /><span class="pl-2.5">{{ terms.entry }}</span>
          <span v-for="p in problems" :key="p.id" class="p"><b :style="{ background: p.rgb }">{{ p.label }}</b></span>
          <span class="text-center">通过</span><span class="text-center">罚时</span>
        </div>
        <div ref="boardBodyEl" class="bt-body" @mouseenter="scrollHover = true" @mouseleave="scrollHover = false">
          <div v-if="rows.length" class="bt-scroll-track" :class="{ smooth: scene === 'resolver' }" :style="{ transform: `translate3d(0, -${activeTranslateY}px, 0)` }">
            <div
              v-for="r in indexedRows"
              :key="r.team_id"
              class="bt-row"
              :class="[
                r.rank <= 3 ? `g${r.rank}` : '',
                { flash: flashIds.has(r.team_id), spot: r.idx === spotIndex },
              ]"
              :style="{ gridTemplateColumns: gridCols }"
            >
              <span class="rk num">{{ r.rank }}</span>
              <span v-if="scene !== 'resolver'" class="logo" :style="{ background: orgColor(r.org) }">{{ orgChar(r.org) }}</span>
              <span v-else class="logo" :class="{ blank: !r.logo_url }" :style="r.logo_url ? { backgroundImage: `url(${r.logo_url})` } : {}" />
              <span class="tm"><b>{{ r.name }}</b><small>{{ r.org_short || r.org }}</small></span>
              <div v-for="(c, j) in r.cells" :key="j" class="cell" :class="[cellView(c).cls, { revealed: revealKey === `${r.team_id}:${j}` }]">
                {{ cellView(c).main }}<small v-if="cellView(c).sub">{{ cellView(c).sub }}</small>
              </div>
              <span class="sv num"><span :key="r.solved" :class="{ flip: flashIds.has(r.team_id) }">{{ r.solved }}</span></span>
              <span class="pn num">{{ r.penalty }}</span>
            </div>

            <!-- 无缝匀速循环副本 -->
            <template v-if="shouldAutoScroll">
              <div class="bt-loop-gap"><span>—— 循环显示完整榜单 ——</span></div>
              <div
                v-for="r in indexedRows"
                :key="`dup-${r.team_id}`"
                class="bt-row"
                :class="[r.rank <= 3 ? `g${r.rank}` : '']"
                :style="{ gridTemplateColumns: gridCols }"
              >
                <span class="rk num">{{ r.rank }}</span>
                <span class="logo" :style="{ background: orgColor(r.org) }">{{ orgChar(r.org) }}</span>
                <span class="tm"><b>{{ r.name }}</b><small>{{ r.org_short || r.org }}</small></span>
                <div v-for="(c, j) in r.cells" :key="j" class="cell" :class="[cellView(c).cls]">
                  {{ cellView(c).main }}<small v-if="cellView(c).sub">{{ cellView(c).sub }}</small>
                </div>
                <span class="sv num">{{ r.solved }}</span>
                <span class="pn num">{{ r.penalty }}</span>
              </div>
            </template>
          </div>
          <div v-else class="empty">比赛开始后显示榜单</div>
        </div>
      </div>

      <div class="side">
        <div class="panel feed">
          <div class="ptitle">实时评测队列<small>{{ isFrozen ? '封榜后隐藏评测结果' : '通过常驻 · 未通过自动挤出' }}</small></div>
          <div class="feed-list">
            <TransitionGroup name="push">
              <div v-for="f in data?.feed || []" :key="f.id" class="fd" :class="`st-${feedBadge(f).cls}`">
                <div class="fd-main">
                  <div class="bal" :style="{ background: f.rgb, '--c': f.rgb }">{{ f.label }}</div>
                  <div class="nm"><b>{{ f.team_name }}</b><small>{{ f.org }}</small></div>
                  <div class="rs" :class="feedBadge(f).cls">{{ feedBadge(f).text }}</div>
                  <div class="tmn num">{{ fmtClock(f.minute * 60).slice(0, 5) }}</div>
                </div>
                <div class="fd-prog">
                  <i :class="{ anim: f.status === 'JUDGING' }" :style="{ width: `${feedBadge(f).prog}%` }" />
                </div>
              </div>
            </TransitionGroup>
            <div v-if="!data?.feed?.length" class="empty sm">暂无评测记录</div>
          </div>
        </div>
      </div>

      <!-- 底部一血横向条 -->
      <div class="panel fb-strip">
        <div class="fb-strip-hd">
          <b>一血</b>
          <span class="num">{{ fbByProblem.size }}/{{ problems.length }}</span>
        </div>
        <div class="fb-strip-list">
          <div
            v-for="p in problems"
            :key="p.id"
            class="fb-pill"
            :class="{ none: !fbByProblem.get(p.id), new: newFbIds.has(p.id) }"
            :style="{ '--c': p.rgb }"
          >
            <span class="bal" :style="{ background: p.rgb }">{{ p.label }}</span>
            <div v-if="fbByProblem.get(p.id)" class="fb-meta">
              <b>{{ fbByProblem.get(p.id)!.team_name }}</b>
              <small class="num">{{ fbByProblem.get(p.id)!.minute }}′</small>
            </div>
            <span v-else class="fb-none">待产生</span>
          </div>
        </div>
      </div>

      <div v-if="isFrozen && scene === 'frozen'" class="frost" />
      <div v-if="isFrozen && scene === 'frozen'" class="ribbon">
        已封榜<template v-if="data?.contest.freeze_duration_sec"> · 最后 {{ hoursText(data.contest.freeze_duration_sec) }}榜单不再更新</template>
      </div>
    </div>

    <!-- 插播：全屏 / 画中画 / 底部横幅 -->
    <div v-if="insert && insert.mode === 'full'" class="ins-full">
      <video v-if="insert.asset.kind === 'video'" :key="insert.asset.id" :src="insert.asset.url" autoplay muted playsinline />
      <div v-else-if="insert.asset.kind === 'notice'" class="notice-big">{{ insert.asset.text }}</div>
      <img v-else :src="insert.asset.url" :alt="insert.asset.name" />
    </div>
    <div v-else-if="insert && insert.mode === 'pip'" class="ins-pip">
      <video v-if="insert.asset.kind === 'video'" :key="insert.asset.id" :src="insert.asset.url" autoplay muted playsinline />
      <div v-else-if="insert.asset.kind === 'notice'" class="notice-sm">{{ insert.asset.text }}</div>
      <img v-else :src="insert.asset.url" :alt="insert.asset.name" />
    </div>
    <div v-if="insert && insert.mode === 'ticker'" class="ticker ins">
      <div class="lb">插播</div>
      <div class="run"><div :key="insert.asset.id">{{ insert.asset.text }}</div></div>
    </div>

    <!-- 公告跑马灯：只展示控制台发布的全场广播，没有公告时不显示 -->
    <div v-else-if="data?.notices?.length" class="ticker">
      <div class="lb">公告</div>
      <div class="run"><div :key="data.notices.join('|')">{{ data.notices.join('　　·　　') }}</div></div>
    </div>

    <!-- 滚榜定格：获奖队伍展示 -->
    <Transition name="fade">
      <div v-if="scene === 'resolver' && rs?.last?.award" :key="rs.step" class="aw-overlay" :class="{ sweep: fx('medal_sweep') && ['t1', 't2', 't3'].includes(rs.last.award.tier) }" :style="{ '--tc': TIER_COLOR[rs.last.award.tier] || '#00d2ff' }">
        <div class="aw-box">
          <div v-if="rs.last.award.team.photo_url || rs.last.award.team.banner_url" class="ph" :style="photoOf(rs.last.award.team, '16:9')" />
          <div class="info">
            <div class="cits">{{ rs.last.award.citations.join(' · ') }}</div>
            <div class="nm">{{ rs.last.award.team.name }}</div>
            <div class="og">{{ rs.last.award.team.org }}<template v-if="rs.last.award.team.rank"> · 第 {{ rs.last.award.team.rank }} 名</template></div>
            <div v-if="rs.last.award.team.members.length" class="mb">{{ rs.last.award.team.members.join('　') }}</div>
          </div>
        </div>
      </div>
    </Transition>

    <!-- 一血特效 -->
    <!-- 紧急广播：覆盖全部公开屏组，优先级最高 -->
    <div v-if="emergency" class="emg">
      <div class="emg-k"><Megaphone :size="56" />紧急广播</div>
      <div class="emg-t">{{ emergency }}</div>
    </div>

    <!-- 自动事件特效（canvas 常驻，供烟花绘制） -->
    <div class="fb-fx">
      <canvas ref="fbCanvas" width="1920" height="1080" />
      <Transition name="hl">
        <div v-if="hlNow" :key="hlNow.id" class="hl" :class="hlNow.kind" :style="{ '--c': hlNow.color }">
          <div class="flare" />
          <div class="band" />
          <div class="band b2" />
          <div class="txt">
            <div class="en">{{ hlNow.en }}</div>
            <div class="a">{{ hlNow.a }}</div>
            <div class="b">{{ hlNow.b }}</div>
            <div class="c">{{ hlNow.c }}</div>
          </div>
        </div>
      </Transition>
    </div>
    <TransitionGroup name="toast" tag="div" class="hl-toasts">
      <div v-for="t in toasts" :key="t.id" class="hl-toast" :style="{ '--c': t.color }"><i />{{ t.text }}</div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.vs { position: absolute; inset: 0; color: #e6f1ff; overflow: hidden; }
.banner-backdrop {
  position: absolute; inset: 0; pointer-events: none; z-index: 0;
  background-size: cover; background-position: center;
  filter: blur(28px) brightness(0.32) saturate(1.18);
  transform: scale(1.08);
}
.grid-bg {
  position: absolute; inset: 0; pointer-events: none; z-index: 1;
  background-image: linear-gradient(rgba(56, 139, 253, 0.06) 1px, transparent 1px), linear-gradient(90deg, rgba(56, 139, 253, 0.06) 1px, transparent 1px);
  background-size: 40px 40px; animation: grid-move 30s linear infinite;
}
@keyframes grid-move { to { background-position: 0 40px, 40px 0; } }
.particles { position: absolute; inset: 0; pointer-events: none; z-index: 1; }
.num { font-family: var(--font-num); font-variant-numeric: tabular-nums; letter-spacing: 0.02em; }
.glow { color: #00d2ff; text-shadow: 0 0 24px rgba(0, 210, 255, 0.55); }
.ok { color: #22e39a; }
.empty { padding: 60px 0; text-align: center; color: #4d6a99; font-size: 20px; }
.empty.sm { font-size: 15px; padding: 40px 0; }

.panel { position: relative; background: rgba(8, 25, 56, 0.72); border: 1px solid rgba(64, 158, 255, 0.25); border-radius: 4px; box-shadow: inset 0 0 40px rgba(30, 144, 255, 0.06); }
.panel::before, .panel::after { content: ""; position: absolute; width: 18px; height: 18px; border: 2px solid #00d2ff; filter: drop-shadow(0 0 6px rgba(0, 210, 255, 0.7)); animation: corner 3s ease-in-out infinite; pointer-events: none; }
.panel::before { top: -1px; left: -1px; border-right: 0; border-bottom: 0; }
.panel::after { bottom: -1px; right: -1px; border-left: 0; border-top: 0; }
@keyframes corner { 50% { opacity: 0.45; } }
.ptitle { display: flex; align-items: center; gap: 10px; height: 44px; padding: 0 18px; font-size: 17px; font-weight: 600; letter-spacing: 0.04em; border-bottom: 1px solid rgba(64, 158, 255, 0.18); }
.ptitle::before { content: ""; width: 4px; height: 16px; background: #00d2ff; box-shadow: 0 0 10px #00d2ff; }
.ptitle small { margin-left: auto; font-size: 13px; font-weight: 400; color: #8fa8d0; letter-spacing: 0; }

/* 页头 */
.hd { position: absolute; left: 48px; right: 48px; top: 28px; height: 96px; display: flex; align-items: center; z-index: 5; }
.hd .l { flex: 1; min-width: 0; }
.hd-banner { height: 84px; max-width: 300px; margin-right: 20px; border-radius: 8px; object-fit: contain; flex-shrink: 0; }
.hd .name { font-size: 30px; font-weight: 700; letter-spacing: 0.06em; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.hd .sub { margin-top: 6px; display: flex; gap: 14px; align-items: center; font-size: 16px; color: #8fa8d0; }
.src-pill { display: inline-flex; align-items: center; height: 28px; padding: 0 14px; border-radius: 14px; border: 1px solid rgba(86, 164, 255, 0.55); color: #8cc4ff; background: rgba(86, 164, 255, 0.12); font-size: 15px; }
.stage { display: inline-flex; align-items: center; gap: 8px; height: 28px; padding: 0 14px; border-radius: 14px; border: 1px solid rgba(34, 227, 154, 0.5); color: #22e39a; background: rgba(34, 227, 154, 0.1); font-size: 15px; }
.stage::before { content: ""; width: 8px; height: 8px; border-radius: 50%; background: currentColor; box-shadow: 0 0 10px currentColor; animation: corner 1.6s infinite; }
.stage.frozen { color: #7dd3fc; border-color: rgba(125, 211, 252, 0.5); background: rgba(125, 211, 252, 0.1); }
.stage.paused { color: #ffb020; border-color: rgba(255, 176, 32, 0.5); background: rgba(255, 176, 32, 0.1); }
.hd .c { text-align: center; width: 520px; }
.hd .c .k { font-size: 15px; letter-spacing: 0.3em; color: #8fa8d0; }
.hd .c .t { font-size: 64px; font-weight: 700; line-height: 1; margin-top: 4px; }
.hd .r { flex: 1; text-align: right; }
.hd .r .k { font-size: 14px; color: #8fa8d0; }
.hd .r .v { font-size: 30px; }
.hd-line { position: absolute; left: 48px; right: 48px; top: 136px; height: 2px; background: linear-gradient(90deg, transparent, rgba(0, 210, 255, 0.6), transparent); }
.hd-line::after { content: ""; position: absolute; top: -1px; width: 160px; height: 4px; background: #00d2ff; filter: blur(2px); animation: sweep 4s linear infinite; }
@keyframes sweep { from { left: 0; } to { left: calc(100% - 160px); } }

.bc { position: absolute; left: 48px; right: 48px; top: 150px; z-index: 30; padding: 14px 24px; border-radius: 6px; background: rgba(217, 119, 6, 0.85); border: 1px solid rgba(251, 191, 36, 0.6); color: #fff7e6; font-size: 22px; display: flex; align-items: center; gap: 14px; }

.scene { position: absolute; left: 48px; right: 48px; top: 160px; bottom: 82px; z-index: 3; }
.hd-line { z-index: 4; }
.panel.full { position: absolute; inset: 0; display: flex; flex-direction: column; }

/* 一血墙 */
.fbx-grid { flex: 1; display: grid; grid-template-columns: repeat(5, 1fr); gap: 18px; padding: 24px; align-content: center; }
.fbx-grid.n1, .fbx-grid.n2, .fbx-grid.n3, .fbx-grid.n4 { grid-template-columns: repeat(4, 1fr); }
.fbx { position: relative; height: 210px; border-radius: 6px; padding: 20px 22px; display: flex; flex-direction: column; gap: 6px; background: rgba(8, 25, 56, 0.6); border: 1px solid color-mix(in srgb, var(--c) 55%, transparent); box-shadow: inset 0 0 30px color-mix(in srgb, var(--c) 18%, transparent); overflow: hidden; }
.fbx .bal { width: 46px; height: 46px; font-size: 22px; margin-bottom: 8px; }
.fbx b { font-size: 24px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fbx small { font-size: 16px; color: #8fa8d0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fbx span { margin-top: auto; color: #ffd166; font-size: 18px; }
.fbx.none { opacity: 0.45; border-color: rgba(64, 158, 255, 0.2); box-shadow: none; }
.fbx.new { animation: fbx-new 1.2s ease 3; }
@keyframes fbx-new { 50% { box-shadow: 0 0 40px var(--c); } }

/* 统计 */
.st-l { position: absolute; left: 0; top: 0; bottom: 0; width: 1200px; display: flex; flex-direction: column; }
.st-r { position: absolute; right: 0; top: 0; bottom: 0; width: 600px; display: flex; flex-direction: column; }
.st-bars { flex: 1; display: flex; gap: 12px; align-items: stretch; padding: 30px 30px 24px; }
.st-col { flex: 1; display: flex; flex-direction: column; align-items: center; gap: 10px; min-width: 0; }
.st-v { font-size: 26px; font-weight: 700; color: #6ff3bf; }
.st-v small { font-size: 15px; color: #8fa8d0; font-weight: 400; }
.st-track { position: relative; flex: 1; width: 100%; max-width: 56px; }
.st-try, .st-ac { position: absolute; left: 0; right: 0; bottom: 0; border-radius: 4px 4px 0 0; transition: height 0.8s var(--ease); }
.st-try { background: rgba(64, 158, 255, 0.22); }
.st-ac { background: linear-gradient(180deg, #22e39a, #0b8f5f); box-shadow: 0 0 16px rgba(34, 227, 154, 0.4); }
.st-dist { flex: 1; display: flex; flex-direction: column; justify-content: center; gap: 12px; padding: 24px 30px; }
.st-d { display: grid; grid-template-columns: 60px 1fr 60px; align-items: center; gap: 14px; font-size: 18px; }
.st-d .k { color: #8fa8d0; }
.st-d .v { text-align: right; }
.st-d .bar { height: 22px; background: rgba(64, 158, 255, 0.1); border-radius: 3px; overflow: hidden; }
.st-d .bar i { display: block; height: 100%; background: linear-gradient(90deg, #1e90ff, #00d2ff); transition: width 0.8s var(--ease); }

/* 公告 / 赞助 / 素材 */
.notice-big { flex: 1; display: grid; place-items: center; padding: 60px 120px; text-align: center; font-size: 64px; font-weight: 700; line-height: 1.45; white-space: pre-wrap; }
.notice-list { flex: 1; display: flex; flex-direction: column; justify-content: center; gap: 28px; padding: 40px 120px; }
.notice-item { display: flex; align-items: center; gap: 22px; font-size: 40px; line-height: 1.4; }
.notice-item svg { flex: none; color: #ffb020; }
.sp-wall { flex: 1; display: flex; flex-direction: column; justify-content: center; gap: 40px; padding: 30px 60px; }
.sp-lb { text-align: center; font-size: 18px; letter-spacing: 0.3em; color: #8fa8d0; margin-bottom: 18px; }
.sp-row { display: flex; flex-wrap: wrap; justify-content: center; gap: 28px; }
.sp-it { display: grid; place-items: center; background: rgba(255, 255, 255, 0.94); border-radius: 6px; color: #0b1a33; font-weight: 700; padding: 14px; }
.sp-it img { max-width: 100%; max-height: 100%; object-fit: contain; }
.sp-tier.title .sp-it { width: 640px; height: 220px; font-size: 44px; }
.sp-tier.gold .sp-it { width: 380px; height: 150px; font-size: 30px; }
.sp-tier.silver .sp-it { width: 260px; height: 100px; font-size: 22px; }
.asset-stage { position: absolute; inset: 0; display: grid; place-items: center; overflow: hidden; border-radius: 4px; background: rgba(0, 0, 0, 0.25); }
.asset-stage img, .asset-stage video { max-width: 100%; max-height: 100%; object-fit: contain; }
.ins-full { position: absolute; inset: 0; z-index: 40; display: grid; place-items: center; background: #020814; }
.ins-full img, .ins-full video { width: 100%; height: 100%; object-fit: contain; }
.ins-pip { position: absolute; right: 48px; bottom: 96px; width: 640px; height: 360px; z-index: 40; border-radius: 6px; overflow: hidden; border: 2px solid rgba(0, 210, 255, 0.6); box-shadow: 0 10px 40px rgba(0, 0, 0, 0.6); background: #020814; display: grid; place-items: center; }
.ins-pip img, .ins-pip video { width: 100%; height: 100%; object-fit: cover; }
.notice-sm { padding: 24px; font-size: 28px; font-weight: 600; text-align: center; line-height: 1.4; }
.ticker.ins .lb { background: linear-gradient(90deg, #d97706, #b45309); }
.emg { position: absolute; inset: 0; z-index: 80; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 40px; background: radial-gradient(circle at center, #7f1d1d, #2a0707); color: #fff; text-align: center; padding: 0 160px; }
.emg-k { display: flex; align-items: center; gap: 20px; font-size: 44px; letter-spacing: 0.4em; color: #fecaca; animation: corner 1.2s infinite; }
.emg-t { font-size: 76px; font-weight: 800; line-height: 1.35; white-space: pre-wrap; }

/* 榜单（禁止溢出 + 匀速平滑滚动 + 底部横向一血条 + ICPC-Live 队列） */
.board { position: absolute; left: 0; top: 0; bottom: 88px; width: 1236px; display: flex; flex-direction: column; overflow: hidden; }
.side { position: absolute; right: 0; top: 0; bottom: 88px; width: 564px; display: flex; flex-direction: column; gap: 20px; }
.bt-head, .bt-row { display: grid; align-items: center; padding: 0 14px; }
.bt-head { height: 40px; flex: none; font-size: 14px; color: #8fa8d0; border-bottom: 1px solid rgba(64, 158, 255, 0.18); }
.bt-head .p { text-align: center; }
.bt-head .p b { display: inline-block; width: 22px; height: 22px; border-radius: 50%; line-height: 22px; color: #fff; font-size: 12px; text-shadow: 0 0 2px #000; box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.6); }
.bt-body { position: relative; flex: 1; min-height: 0; overflow: hidden; }
.bt-scroll-track { will-change: transform; }
.bt-scroll-track.smooth { transition: transform 0.55s var(--ease); }
.bt-loop-gap { height: 36px; display: flex; align-items: center; justify-content: center; font-size: 12px; color: rgba(143, 168, 208, 0.65); letter-spacing: 0.2em; background: rgba(15, 23, 42, 0.45); border-bottom: 1px solid rgba(64, 158, 255, 0.12); }
.bt-row { height: 54px; border-bottom: 1px solid rgba(64, 158, 255, 0.08); position: relative; transition: transform 0.6s var(--ease), background 0.4s; }
.bt-row:nth-child(even) { background: rgba(30, 144, 255, 0.035); }
.bt-row .rk { font-size: 24px; font-weight: 700; text-align: center; }
.bt-row .logo { width: 34px; height: 34px; border-radius: 50%; display: grid; place-items: center; font-size: 14px; font-weight: 700; color: #fff; border: 1px solid rgba(255, 255, 255, 0.25); }
.bt-row .logo.blank { background: transparent; border-color: transparent; }
.bt-row .logo[style*='url'] { background-size: cover; background-position: center; background-color: #fff; }
.bt-row .tm { padding-left: 10px; min-width: 0; }
.bt-row .tm b { display: block; font-size: 18px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.bt-row .tm small { display: block; font-size: 13px; color: #8fa8d0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cell { width: calc(100% - 8px); max-width: 50px; height: 38px; margin: 0 auto; border-radius: 4px; display: flex; flex-direction: column; align-items: center; justify-content: center; font-family: var(--font-num); line-height: 1.1; font-size: 15px; }
.cell small { font-size: 11px; opacity: 0.8; }
.cell.ac { background: rgba(34, 227, 154, 0.18); border: 1px solid rgba(34, 227, 154, 0.55); color: #6ff3bf; }
.cell.fb { background: rgba(250, 204, 21, 0.2); border: 1.5px solid #facc15; color: #fde68a; box-shadow: 0 0 12px rgba(250, 204, 21, 0.45); }
.cell.try { background: rgba(255, 176, 32, 0.16); border: 1px solid rgba(255, 176, 32, 0.55); color: #ffd27a; }
.cell.wa { background: rgba(255, 77, 94, 0.14); border: 1px solid rgba(255, 77, 94, 0.45); color: #ff9aa4; }
.cell.frz { background: rgba(125, 211, 252, 0.14); border: 1px dashed rgba(125, 211, 252, 0.6); color: #bae6fd; }
.bt-row .sv { text-align: center; font-size: 26px; font-weight: 700; color: #00d2ff; text-shadow: 0 0 16px rgba(0, 210, 255, 0.5); }
.bt-row .pn { text-align: center; font-size: 18px; color: #cfe0ff; }
.bt-row.g1, .bt-row.g2, .bt-row.g3 { overflow: hidden; }
.bt-row.g1 { background: linear-gradient(90deg, rgba(234, 179, 8, 0.22), transparent 45%); }
.bt-row.g2 { background: linear-gradient(90deg, rgba(203, 213, 225, 0.18), transparent 45%); }
.bt-row.g3 { background: linear-gradient(90deg, rgba(217, 119, 6, 0.2), transparent 45%); }
.bt-row.g1 .rk { color: #facc15; }
.bt-row.g2 .rk { color: #e2e8f0; }
.bt-row.g3 .rk { color: #f59e0b; }
.bt-row.g1::after, .bt-row.g2::after, .bt-row.g3::after { content: ""; position: absolute; top: 0; bottom: 0; width: 120px; left: -160px; background: linear-gradient(100deg, transparent, rgba(255, 255, 255, 0.18), transparent); animation: shine 5s ease-in-out infinite; }
.bt-row.g2::after { animation-delay: 0.6s; }
.bt-row.g3::after { animation-delay: 1.2s; }
@keyframes shine { 0%, 60% { left: -160px; } 100% { left: 110%; } }
.bt-row.flash { animation: rowflash 1.6s ease-out; }
@keyframes rowflash { 0% { background: rgba(34, 227, 154, 0.45); } }
.flip { display: inline-block; animation: flip 0.5s ease-out; }
@keyframes flip { 0% { transform: rotateX(90deg); opacity: 0; } 100% { transform: none; opacity: 1; } }
.bt-row.spot { transform: scale(1.025); z-index: 4; background: rgba(30, 144, 255, 0.28) !important; box-shadow: 0 0 0 1px #00d2ff, 0 0 30px rgba(0, 210, 255, 0.45); }
.row-move { transition: transform 0.6s var(--ease); }
.row-enter-from, .row-leave-to { opacity: 0; }
.row-leave-active { position: absolute; left: 0; right: 0; }
.resolver-hint { position: absolute; left: 0; right: 0; top: -30px; text-align: center; font-size: 16px; color: #fde68a; letter-spacing: 0.3em; }

.feed { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: hidden; }
.feed-list { flex: 1; overflow: hidden; padding: 10px 14px; display: flex; flex-direction: column; gap: 8px; }
.fd { position: relative; border-radius: 6px; padding: 8px 10px 11px; background: rgba(15, 32, 66, 0.55); border: 1px solid rgba(64, 158, 255, 0.16); overflow: hidden; flex: none; }
.fd.st-fbt { border-color: rgba(250, 204, 21, 0.55); background: rgba(250, 204, 21, 0.08); }
.fd.st-ok { border-color: rgba(34, 227, 154, 0.38); }
.fd.st-judging { border-color: rgba(56, 189, 248, 0.5); background: rgba(14, 165, 233, 0.1); }
.fd.st-rj { border-color: rgba(248, 113, 113, 0.35); background: rgba(239, 68, 68, 0.07); opacity: 0.92; }
.fd-main { display: flex; align-items: center; gap: 12px; }
.push-enter-active { animation: push 0.45s var(--ease); }
.push-leave-active { transition: all 0.35s var(--ease); }
.push-leave-to { opacity: 0; transform: translateX(30px); }
@keyframes push { from { opacity: 0; transform: translateY(-18px); background: rgba(34, 227, 154, 0.25); } }
.bal { width: 30px; height: 30px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 14px; text-shadow: 0 0 2px #000; box-shadow: 0 0 0 1.5px rgba(0, 0, 0, 0.7); flex: none; }
.fd .bal { box-shadow: 0 0 0 1.5px rgba(0, 0, 0, 0.7), 0 0 14px var(--c); }
.fd .nm { flex: 1; min-width: 0; }
.fd .nm b { display: block; font-size: 16px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fd .nm small { display: block; color: #8fa8d0; font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fd .rs { font-size: 13px; font-weight: 700; padding: 2px 9px; border-radius: 999px; white-space: nowrap; }
.fd .rs.ok { color: #6ff3bf; background: rgba(34, 227, 154, 0.16); }
.fd .rs.fbt { color: #fde68a; background: rgba(250, 204, 21, 0.22); }
.fd .rs.judging { color: #7dd3fc; background: rgba(14, 165, 233, 0.22); }
.fd .rs.rj { color: #fca5a5; background: rgba(239, 68, 68, 0.18); }
.fd .rs.frz { color: #bae6fd; background: rgba(125, 211, 252, 0.16); }
.fd .tmn { font-size: 14px; color: #8fa8d0; width: 52px; text-align: right; flex: none; }
.fd-prog { position: absolute; left: 0; right: 0; bottom: 0; height: 3px; background: rgba(148, 163, 184, 0.14); overflow: hidden; }
.fd-prog i { display: block; height: 100%; background: #22e39a; transition: width 0.5s var(--ease); }
.fd.st-fbt .fd-prog i { background: linear-gradient(90deg, #facc15, #22e39a); }
.fd.st-rj .fd-prog i { background: #f87171; }
.fd.st-frz .fd-prog i { background: #7dd3fc; }
.fd-prog i.anim { background: linear-gradient(90deg, #0284c7, #38bdf8, #0284c7); background-size: 200% 100%; animation: prog-shimmer 1.2s linear infinite; }
@keyframes prog-shimmer { to { background-position: -200% 0; } }

/* 底部横向一血列表 */
.fb-strip { position: absolute; left: 0; right: 0; bottom: 0; height: 72px; display: flex; align-items: center; padding: 0 18px; gap: 16px; overflow: hidden; }
.fb-strip-hd { flex: none; display: flex; flex-direction: column; align-items: flex-start; padding-right: 16px; border-right: 1px solid rgba(64, 158, 255, 0.22); }
.fb-strip-hd b { font-size: 16px; font-weight: 700; color: #fde68a; letter-spacing: 0.08em; }
.fb-strip-hd span { font-size: 12px; color: #8fa8d0; }
.fb-strip-list { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; overflow-x: auto; scrollbar-width: none; }
.fb-strip-list::-webkit-scrollbar { display: none; }
.fb-pill { flex: 1 1 0; min-width: 112px; height: 48px; border-radius: 6px; padding: 0 10px; display: flex; align-items: center; gap: 8px; border: 1px solid rgba(250, 204, 21, 0.36); background: rgba(250, 204, 21, 0.08); overflow: hidden; }
.fb-pill .bal { width: 26px; height: 26px; font-size: 13px; }
.fb-pill .fb-meta { min-width: 0; flex: 1; line-height: 1.15; }
.fb-pill .fb-meta b { display: block; font-size: 13px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.fb-pill .fb-meta small { font-size: 11px; color: #fde68a; }
.fb-pill.none { border-style: dashed; border-color: rgba(64, 158, 255, 0.2); background: rgba(15, 23, 42, 0.35); opacity: 0.65; }
.fb-pill .fb-none { font-size: 12px; color: #64748b; white-space: nowrap; }
.fb-pill.new { animation: fbnew 2s ease-out; }
@keyframes fbnew { 0% { box-shadow: 0 0 0 0 rgba(250, 204, 21, 0.9); background: rgba(250, 204, 21, 0.5); } 100% { box-shadow: 0 0 0 18px rgba(250, 204, 21, 0); } }

.frost {
  position: absolute; inset: 0; pointer-events: none; z-index: 6; animation: fade 1.2s;
  background: radial-gradient(ellipse at 10% 0%, rgba(186, 230, 253, 0.28), transparent 40%), radial-gradient(ellipse at 90% 100%, rgba(186, 230, 253, 0.22), transparent 45%), repeating-linear-gradient(115deg, rgba(255, 255, 255, 0.025) 0 2px, transparent 2px 9px);
  box-shadow: inset 0 0 160px rgba(125, 211, 252, 0.35);
}
@keyframes fade { from { opacity: 0; } }
.ribbon { position: absolute; top: 0; left: 50%; transform: translateX(-50%); z-index: 7; padding: 10px 64px; font-size: 22px; letter-spacing: 0.5em; color: #e0f2fe; white-space: nowrap; background: linear-gradient(90deg, transparent, rgba(14, 165, 233, 0.75), transparent); border-bottom: 1px solid rgba(186, 230, 253, 0.6); text-shadow: 0 0 12px rgba(125, 211, 252, 0.9); animation: ribbon-in 0.8s var(--ease); }
@keyframes ribbon-in { from { transform: translate(-50%, -100%); } }

/* 跑马灯 */
.ticker { position: absolute; left: 48px; right: 48px; bottom: 24px; height: 44px; display: flex; align-items: center; overflow: hidden; z-index: 5; }
.ticker .lb { flex: none; height: 100%; display: flex; align-items: center; padding: 0 18px; background: linear-gradient(90deg, #1e90ff, #0050b3); font-weight: 600; letter-spacing: 0.1em; font-size: 16px; }
.ticker .run { flex: 1; overflow: hidden; height: 100%; border: 1px solid rgba(64, 158, 255, 0.25); border-left: 0; background: rgba(8, 25, 56, 0.7); }
.ticker .run div { white-space: nowrap; line-height: 42px; font-size: 17px; animation: tick 40s linear infinite; padding-left: 100%; display: inline-block; }
@keyframes tick { to { transform: translateX(-100%); } }

/* 一血特效 */
.fb-fx { position: absolute; inset: 0; z-index: 40; pointer-events: none; }
.fb-fx canvas { position: absolute; inset: 0; }
.hl { position: absolute; inset: 0; }
.hl .flare { position: absolute; inset: 0; background: radial-gradient(ellipse at 50% 48%, color-mix(in srgb, var(--c) 45%, transparent), transparent 60%); animation: flare 6.2s ease-out forwards; }
@keyframes flare { 0% { opacity: 0; } 8% { opacity: 1; } 75% { opacity: 0.7; } 100% { opacity: 0; } }
.hl .band { position: absolute; left: -40%; top: 380px; width: 180%; height: 260px; background: linear-gradient(90deg, transparent, var(--c) 45%, #fff 50%, var(--c) 55%, transparent); opacity: 0; transform: skewY(-6deg); animation: band 2.2s ease-out 0.1s; }
.hl .band.b2 { top: 470px; height: 120px; animation-delay: 1.4s; animation-duration: 2.6s; }
@keyframes band { 0% { transform: translateX(-60%) skewY(-6deg); opacity: 0; } 20% { opacity: 0.55; } 100% { transform: translateX(60%) skewY(-6deg); opacity: 0; } }
.hl .txt { position: absolute; left: 0; right: 0; top: 330px; text-align: center; animation: fbtxt 6.2s ease-out forwards; }
.hl .txt .en { font-size: 28px; font-weight: 800; letter-spacing: 0.5em; color: var(--c); text-shadow: 0 0 18px var(--c); animation: en-in 0.9s ease-out; }
.hl .txt .a { font-size: 120px; font-weight: 900; line-height: 1.1; letter-spacing: 0.12em; color: #fff; text-shadow: 0 0 24px var(--c), 0 0 60px var(--c), 0 6px 0 rgba(0, 0, 0, 0.45); animation: slam 0.8s cubic-bezier(.2, 1.6, .4, 1) both, pulse 1.6s 0.9s ease-in-out infinite; }
.hl .txt .b { font-size: 64px; font-weight: 800; margin-top: 10px; text-shadow: 0 0 30px rgba(0, 0, 0, 0.8), 0 0 40px var(--c); animation: rise-in 0.7s 0.45s ease-out both; }
.hl .txt .c { font-size: 28px; color: #e6f1ff; margin-top: 10px; animation: rise-in 0.7s 0.75s ease-out both; }
.hl.ak .txt .a, .hl.take_lead .txt .a { background: linear-gradient(90deg, #fde68a, #facc15, #fff, #facc15, #fde68a); background-size: 200% 100%; -webkit-background-clip: text; background-clip: text; color: transparent; text-shadow: none; filter: drop-shadow(0 0 24px rgba(250, 204, 21, 0.8)); animation: slam 0.8s cubic-bezier(.2, 1.6, .4, 1) both, gold 2s linear infinite; }
@keyframes slam { 0% { opacity: 0; transform: scale(2.6); } 60% { opacity: 1; transform: scale(0.94); } 100% { transform: scale(1); } }
@keyframes pulse { 50% { transform: scale(1.04); } }
@keyframes gold { to { background-position: -200% 0; } }
@keyframes en-in { from { letter-spacing: 1.6em; opacity: 0; } }
@keyframes rise-in { from { opacity: 0; transform: translateY(30px); } }
@keyframes fbtxt { 0% { opacity: 0; } 6% { opacity: 1; } 88% { opacity: 1; } 100% { opacity: 0; transform: scale(1.06); } }
.hl-enter-active, .hl-leave-active { transition: opacity 0.4s; }
.hl-enter-from, .hl-leave-to { opacity: 0; }
.hl-toasts { position: absolute; left: 40px; bottom: 120px; z-index: 39; display: flex; flex-direction: column; gap: 10px; pointer-events: none; }
.hl-toast { display: flex; align-items: center; gap: 12px; padding: 12px 22px; border-radius: 12px; background: rgba(4, 14, 36, 0.9); border: 1px solid var(--c); box-shadow: 0 0 24px color-mix(in srgb, var(--c) 50%, transparent); font-size: 24px; font-weight: 600; color: #fff; }
.hl-toast i { width: 18px; height: 22px; border-radius: 50% 50% 46% 46%; background: var(--c); animation: bob 1s ease-in-out infinite; }
@keyframes bob { 50% { transform: translateY(-5px); } }
.toast-enter-active { transition: all 0.5s cubic-bezier(.2, 1.4, .4, 1); }
.toast-leave-active { transition: all 0.4s; }
.toast-enter-from { opacity: 0; transform: translateX(-60px); }
.toast-leave-to { opacity: 0; transform: translateY(10px); }

/* 倒计时 */
.cd { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; gap: 120px; }
.ring { position: relative; width: 620px; height: 620px; }
.ring svg { position: absolute; inset: 0; transform: rotate(-90deg); }
.ring .arc { filter: drop-shadow(0 0 12px rgba(0, 210, 255, 0.7)); transition: stroke-dashoffset 1s linear; }
.ring .in { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; }
.ring .in .k { font-size: 22px; letter-spacing: 0.4em; color: #8fa8d0; }
.ring .in .t { font-size: 120px; font-weight: 700; line-height: 1.1; }
.ring .in .s { font-size: 18px; color: #8fa8d0; }
.ring .orbit { position: absolute; inset: -30px; border-radius: 50%; border: 1px dashed rgba(0, 210, 255, 0.25); animation: spin 40s linear infinite; }
.ring .orbit::after { content: ""; position: absolute; top: -5px; left: 50%; width: 10px; height: 10px; border-radius: 50%; background: #00d2ff; box-shadow: 0 0 16px #00d2ff; }
@keyframes spin { to { transform: rotate(360deg); } }
.cd-info { width: 620px; }
.cd-info .it { padding: 22px 0; border-bottom: 1px solid rgba(64, 158, 255, 0.15); display: flex; justify-content: space-between; align-items: baseline; font-size: 22px; }
.cd-info .it span:first-child { color: #8fa8d0; }
.cd-info .notice { margin-top: 28px; padding: 18px 22px; font-size: 19px; line-height: 1.8; }

/* 寻座平面图 / 颁奖 */
.seat-panel { position: absolute; inset: 0; display: flex; flex-direction: column; overflow: hidden; }
.rm-tabs { margin-left: 16px; display: flex; gap: 8px; }
.rm-tab { height: 28px; padding: 0 14px; border-radius: 999px; border: 1px solid rgba(0, 210, 255, 0.28); background: rgba(8, 25, 56, 0.65); color: #8fa8d0; font-size: 14px; cursor: pointer; }
.rm-tab.on { background: rgba(0, 210, 255, 0.22); border-color: #00d2ff; color: #fff; font-weight: 600; }
.seat-map-stage { flex: 1; min-height: 0; padding: 14px 18px; overflow: hidden; }
.vs-seat-node { width: 100%; height: 100%; border-radius: 7px; padding: 4px 6px; display: flex; flex-direction: column; justify-content: center; overflow: hidden; border: 1px solid rgba(64, 158, 255, 0.35); background: rgba(15, 38, 80, 0.86); }
.vs-seat-node.assigned { border-color: rgba(34, 227, 154, 0.58); background: rgba(12, 46, 72, 0.9); }
.vs-seat-node.spare { border-style: dashed; border-color: rgba(250, 204, 21, 0.55); background: rgba(250, 204, 21, 0.08); }
.vs-seat-node.empty { opacity: 0.6; }
.vs-seat-node .sc { font-size: 11px; font-weight: 700; color: #7dd3fc; line-height: 1.1; }
.vs-seat-node .snm { font-size: 12px; font-weight: 600; color: #f8fafc; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; margin-top: 1px; }
.vs-seat-node .sorg { font-size: 10px; color: #94a3b8; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

/* ICPC-Live 赛事转播样式 */
.vs.theme-icpc_live { background: #0b1120; color: #f8fafc; }
.vs.theme-icpc_live .grid-bg { opacity: 0.25; }
.vs.theme-icpc_live .panel {
  background: rgba(15, 23, 42, 0.9);
  border: 1px solid rgba(148, 163, 184, 0.22);
  border-radius: 10px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.42);
}
.vs.theme-icpc_live .panel::before,
.vs.theme-icpc_live .panel::after { display: none; }
.vs.theme-icpc_live .ptitle {
  background: rgba(30, 41, 59, 0.72);
  border-bottom-color: rgba(148, 163, 184, 0.2);
  text-transform: uppercase;
  letter-spacing: 0.06em;
}
.vs.theme-icpc_live .ptitle::before { background: #38bdf8; box-shadow: none; width: 5px; border-radius: 2px; }
.vs.theme-icpc_live .hd-line { background: rgba(148, 163, 184, 0.25); height: 1px; }
.vs.theme-icpc_live .hd-line::after { display: none; }
.vs.theme-icpc_live .glow { color: #f8fafc; text-shadow: none; }
.vs.theme-icpc_live .bt-head { background: rgba(15, 23, 42, 0.95); color: #cbd5e1; font-weight: 600; }
.vs.theme-icpc_live .bt-head .p b { border-radius: 4px; width: 32px; height: 24px; line-height: 24px; }
.vs.theme-icpc_live .bt-row { border-bottom-color: rgba(148, 163, 184, 0.12); }
.vs.theme-icpc_live .bt-row:nth-child(even) { background: rgba(30, 41, 59, 0.45); }
.vs.theme-icpc_live .bt-row .sv { color: #f8fafc; text-shadow: none; }
.vs.theme-icpc_live .cell { border-radius: 4px; font-weight: 700; max-width: 52px; }
.vs.theme-icpc_live .cell.ac { background: #15803d; border-color: #22c55e; color: #fff; }
.vs.theme-icpc_live .cell.fb { background: #047857; border: 2px solid #fde047; color: #fef08a; box-shadow: 0 0 10px rgba(250, 204, 21, 0.4); }
.vs.theme-icpc_live .cell.wa { background: #991b1b; border-color: #ef4444; color: #fee2e2; }
.vs.theme-icpc_live .cell.try { background: #b45309; border-color: #f59e0b; color: #fef3c7; }
.vs.theme-icpc_live .cell.frz { background: #0369a1; border-style: solid; border-color: #38bdf8; color: #e0f2fe; }
.vs.theme-icpc_live .fd { background: rgba(30, 41, 59, 0.85); border-radius: 8px; border-color: rgba(148, 163, 184, 0.22); }
.vs.theme-icpc_live .fd .bal { border-radius: 6px; width: 34px; box-shadow: none; }
.vs.theme-icpc_live .fb-pill { background: rgba(30, 41, 59, 0.8); border-radius: 8px; }
.vs.theme-icpc_live .fb-pill .bal { border-radius: 5px; }
.cer { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 32px; }
.cer-badge { display: inline-flex; align-items: center; gap: 14px; font-size: 44px; font-weight: 800; letter-spacing: 0.16em; text-shadow: 0 0 24px currentColor; }
.cer-badge small { font-size: 20px; font-weight: 400; letter-spacing: 0.1em; color: #8fa8d0; text-shadow: none; }
.aw-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 24px; width: 100%; }
.aw-grid.n1 { grid-template-columns: minmax(0, 640px); justify-content: center; }
.aw-grid.n2 { grid-template-columns: repeat(2, minmax(0, 600px)); justify-content: center; }
.aw-grid.n4 { grid-template-columns: repeat(4, 1fr); }
.aw-card { padding: 20px; text-align: center; display: flex; flex-direction: column; align-items: center; gap: 6px; }
.aw-photo { position: relative; width: 100%; aspect-ratio: 4 / 3; border-radius: 4px; background-color: rgba(30, 144, 255, 0.08); margin-bottom: 8px; }
.aw-photo .badge { position: absolute; right: 10px; bottom: 10px; width: 64px; height: 64px; border-radius: 50%; display: grid; place-items: center; font-size: 26px; font-weight: 700; color: #fff; background-size: cover; background-position: center; border: 2px solid rgba(255, 255, 255, 0.8); box-shadow: 0 4px 16px rgba(0, 0, 0, 0.5); }
.aw-logo { width: 160px; height: 160px; border-radius: 50%; display: grid; place-items: center; font-size: 64px; font-weight: 700; color: #fff; background-size: cover; background-position: center; border: 2px solid rgba(255, 255, 255, 0.4); margin: 12px 0; }
.aw-card .team { font-size: 30px; font-weight: 700; }
.aw-card .org { font-size: 18px; color: #8fa8d0; }
.aw-card .mem { font-size: 18px; color: #cfe0ff; }
.aw-enter-active { transition: all 0.6s var(--ease); }
.aw-enter-from { opacity: 0; transform: translateY(40px) scale(0.96); }
.aw-leave-active { display: none; }
.cell.revealed { animation: reveal 1.2s ease-out; }
.cell.revealed.ac, .cell.revealed.fb { box-shadow: 0 0 0 2px #22e39a, 0 0 24px rgba(34, 227, 154, 0.8); }
.cell.revealed.wa { box-shadow: 0 0 0 2px #ff4d5e, 0 0 24px rgba(255, 77, 94, 0.7); }
@keyframes reveal { 0% { transform: rotateY(90deg); } 60% { transform: rotateY(-10deg) scale(1.15); } 100% { transform: none; } }
.aw-overlay { position: absolute; left: 0; right: 0; bottom: 96px; z-index: 35; display: flex; justify-content: center; pointer-events: none; }
.aw-box { position: relative; display: flex; gap: 28px; align-items: center; padding: 20px 28px; min-width: 900px; max-width: 1500px; background: rgba(6, 20, 51, 0.94); border: 2px solid var(--tc); border-radius: 6px; box-shadow: 0 0 60px rgba(0, 0, 0, 0.6); overflow: hidden; }
.aw-box .ph { width: 480px; aspect-ratio: 16 / 9; border-radius: 4px; flex: none; }
.aw-box .cits { font-size: 30px; font-weight: 800; color: var(--tc); letter-spacing: 0.12em; text-shadow: 0 0 18px var(--tc); }
.aw-box .nm { font-size: 46px; font-weight: 800; margin-top: 6px; }
.aw-box .og { font-size: 22px; color: #8fa8d0; margin-top: 4px; }
.aw-box .mb { font-size: 22px; color: #cfe0ff; margin-top: 10px; }
.aw-overlay.sweep .aw-box::after { content: ""; position: absolute; top: 0; bottom: 0; width: 240px; left: -300px; background: linear-gradient(100deg, transparent, rgba(255, 255, 255, 0.35), transparent); animation: aw-sweep 1.6s ease-out 0.3s; }
@keyframes aw-sweep { to { left: 110%; } }
.fade-enter-active, .fade-leave-active { transition: opacity 0.5s, transform 0.5s; }
.fade-enter-from, .fade-leave-to { opacity: 0; transform: translateY(30px); }

@media (prefers-reduced-motion: reduce) {
  .grid-bg, .hd-line::after, .ring .orbit, .bt-row::after, .ticker .run div { animation: none !important; }
}
</style>
