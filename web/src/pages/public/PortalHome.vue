<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowRight, Award, Calendar, MapPin, PenLine, Search, Trophy, Users } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useTerms } from '@/app/i18n/useTerms'
import { STAGE_LABELS } from '@/app/i18n/enums'

/** 原型 portal.html：赛事主视觉 + 倒计时与进度 + 四个入口 + 寻座（含平面图）+ 公告。只使用公开接口。 */
interface Portal {
  participation_mode?: string
  exam_stage: string
  team_count: number
  seats_published: boolean
  registration_open: boolean
  registration_reason?: string
  notices: Array<{ id: string; level: string; title: string; content: string; created_at: string }>
}
interface LocateHit {
  team_id: string
  team_name: string
  organization: string
  members: string[]
  seat_code: string
  room_id: string
  room_name: string
}
interface RoomMap { room_id: string; room_name: string; has_layout: boolean; seats: Array<{ code: string; row: number; col: number }> }

const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const { terms, isIndividual } = useTerms(() => portal.value?.participation_mode)
// 寻座可用的关键字：个人赛的“姓名”已包含选手名，不再重复列出
const lookupKeys = computed(() => (isIndividual.value ? ['姓名', '学号'] : ['姓名', '学号', terms.value.entryName]))

const portal = ref<Portal | null>(null)
const query = ref('')
const searching = ref(false)
const searchError = ref('')
const hits = ref<LocateHit[] | null>(null)
const picked = ref<LocateHit | null>(null)
const roomMap = ref<RoomMap | null>(null)
const seatSection = ref<HTMLElement | null>(null)

const c = computed(() => contest.currentContest)
const stage = computed(() => portal.value?.exam_stage || contest.currentStage)

const STEPS = ['报名', '排座', '检录', '比赛', '颁奖']
const stepNow = computed(() => {
  const st = stage.value
  if (['PREP', 'FREE_MODE', ''].includes(st)) return 0
  if (st === 'SEAT_REGISTRATION' || st === 'PRE_LOCKED') return 1
  if (['ARRIVAL_CHECKIN', 'IDENTITY_VERIFY', 'NOTICE_READING', 'COUNTDOWN_LOCKED'].includes(st)) return 2
  if (['RUNNING', 'FROZEN', 'PAUSED_LOCKED'].includes(st)) return 3
  return 4
})
const eyebrowTone = computed(() => (stepNow.value === 3 ? 'ok pulse' : stepNow.value === 2 ? 'info pulse' : ''))

const startMs = computed(() => Date.parse(c.value?.start_time || '') || 0)
const endMs = computed(() => (startMs.value ? startMs.value + (c.value?.duration_seconds || 0) * 1000 : 0))
const countdown = computed(() => {
  const now = contest.calibratedNowMs
  if (!startMs.value) return { label: '比赛时间待公布', parts: null as null | string[] }
  if (now < startMs.value) return { label: '距离比赛开始', parts: hms(startMs.value - now) }
  if (endMs.value && now < endMs.value && stepNow.value === 3) return { label: '距离比赛结束', parts: hms(endMs.value - now) }
  return { label: stepNow.value === 3 ? '比赛进行中' : '比赛已结束', parts: null }
})
function hms(ms: number) {
  const s = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(s / 3600)
  return [String(Math.min(h, 99)).padStart(2, '0'), String(Math.floor((s % 3600) / 60)).padStart(2, '0'), String(s % 60).padStart(2, '0')]
}
const dateText = computed(() => {
  if (!startMs.value) return ''
  const a = new Date(startMs.value)
  const hm = (d: Date) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  const head = `${a.getMonth() + 1} 月 ${a.getDate()} 日 ${hm(a)}`
  return endMs.value ? `${head} – ${hm(new Date(endMs.value))}` : head
})

const boardDesc = computed(() => (stepNow.value < 3 ? '比赛开始后实时更新' : stepNow.value === 3 ? (stage.value === 'FROZEN' ? '已封榜，揭榜后公布最终排名' : '实时更新中') : '查看最终排名'))

/** 平面图：有行列布局时按行列摆放 */
const grid = computed(() => {
  const m = roomMap.value
  if (!m || !m.has_layout || !m.seats.length) return null
  const rows = Math.max(...m.seats.map((s) => s.row)) + 1
  const cols = Math.max(...m.seats.map((s) => s.col)) + 1
  const at = new Map(m.seats.map((s) => [`${s.row}_${s.col}`, s]))
  const cells: Array<{ key: string; code?: string }> = []
  for (let r = 0; r < rows; r++) for (let col = 0; col < cols; col++) cells.push({ key: `${r}_${col}`, code: at.get(`${r}_${col}`)?.code })
  return { cols, cells }
})
const shortCode = (code: string) => (code.includes('-') ? code.split('-').pop() : code) || code
const pickedPos = computed(() => {
  const m = roomMap.value
  const s = m?.seats.find((x) => x.code === picked.value?.seat_code)
  if (!s || !grid.value) return ''
  return `第 ${s.row + 1} 排，左数第 ${s.col + 1} 位`
})

async function loadPortal() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    portal.value = await api.get<Portal>(`/api/v1/contests/${encodeURIComponent(cid)}/portal`)
  } catch {
    portal.value = null
  }
}

async function search() {
  const cid = contest.currentContestId
  const q = query.value.trim()
  if (!cid) return
  if ([...q].length < 2) {
    searchError.value = '请至少输入 2 个字'
    return
  }
  searching.value = true
  searchError.value = ''
  try {
    const res = await api.get<LocateHit[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats/locate?q=${encodeURIComponent(q)}`)
    hits.value = Array.isArray(res) ? res : []
    const first = hits.value.find((h) => h.seat_code) || null
    pick(first)
  } catch (err: any) {
    searchError.value = err?.message || '查询失败，请稍后重试'
  } finally {
    searching.value = false
  }
}

async function pick(h: LocateHit | null) {
  picked.value = h
  if (!h?.room_id) {
    roomMap.value = null
    return
  }
  if (roomMap.value?.room_id === h.room_id) return
  try {
    roomMap.value = await api.get<RoomMap>(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/rooms/${encodeURIComponent(h.room_id)}/map`)
  } catch {
    roomMap.value = null
  }
}

function goSeat() {
  seatSection.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}
function noticeTime(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

let offWs: (() => void) | null = null
watch(() => contest.currentContestId, () => {
  hits.value = null
  picked.value = null
  roomMap.value = null
  loadPortal()
}, { immediate: true })
watch(() => contest.currentStage, loadPortal)
onMounted(() => {
  offWs = realtime.on('broadcast', loadPortal)
})
onBeforeUnmount(() => offWs?.())
</script>

<template>
  <div>
    <div class="hero">
      <div class="wrap hero-grid">
        <div>
          <span class="eyebrow"><span class="status" :class="eyebrowTone" />{{ STAGE_LABELS[stage] || '筹备中' }}</span>
          <h1>{{ c?.formal_name || c?.name || 'XCPC 程序设计竞赛' }}</h1>
          <div class="meta">
            <span v-if="dateText"><Calendar :size="16" />{{ dateText }}</span>
            <span v-if="c?.venue_name"><MapPin :size="16" />{{ c.venue_name }}</span>
            <span v-if="portal"><Users :size="16" />{{ terms.entryCount(portal.team_count) }}</span>
          </div>
        </div>
        <div class="count">
          <div class="k">{{ countdown.label }}</div>
          <div v-if="countdown.parts" class="cd">
            <div><b>{{ countdown.parts[0] }}</b><small>时</small></div>
            <div><b>{{ countdown.parts[1] }}</b><small>分</small></div>
            <div><b>{{ countdown.parts[2] }}</b><small>秒</small></div>
          </div>
          <div v-else class="cd-text">{{ STAGE_LABELS[stage] || '' }}</div>
          <div class="tl">
            <div v-for="(s, i) in STEPS" :key="s" :class="{ done: i < stepNow, now: i === stepNow }">{{ s }}</div>
          </div>
        </div>
      </div>
    </div>

    <div class="wrap">
      <div class="entries">
        <button type="button" class="entry" @click="goSeat">
          <span class="ic bg-brand-50 text-brand-500"><MapPin :size="22" /></span>
          <h3>寻座</h3>
          <p>输入{{ lookupKeys.slice(0, -1).join('、') }}或{{ lookupKeys[lookupKeys.length - 1] }}，查看机房与座位</p>
          <span class="go">去查询<ArrowRight :size="14" /></span>
        </button>
        <button type="button" class="entry" @click="router.push('/board')">
          <span class="ic bg-ok-bg text-ok"><Trophy :size="22" /></span>
          <h3>榜单</h3>
          <p>{{ boardDesc }}</p>
          <span class="go">查看榜单<ArrowRight :size="14" /></span>
        </button>
        <button type="button" class="entry" :class="{ off: portal && !portal.registration_open }" :disabled="!!portal && !portal.registration_open" @click="router.push('/register')">
          <span class="ic" :class="portal && !portal.registration_open ? 'bg-gray-100 text-ink-3' : 'bg-warn-bg text-warn'"><PenLine :size="22" /></span>
          <h3>报名</h3>
          <p>{{ portal && !portal.registration_open ? (portal.registration_reason || '报名已关闭') : `填写${terms.entry}与学校信息` }}</p>
          <span class="go" :class="{ 'text-ink-4': portal && !portal.registration_open }">
            <template v-if="portal && !portal.registration_open">已关闭</template>
            <template v-else>去报名<ArrowRight :size="14" /></template>
          </span>
        </button>
        <button type="button" class="entry" @click="router.push('/verify')">
          <span class="ic bg-purple-bg text-purple"><Award :size="22" /></span>
          <h3>证书核验</h3>
          <p>输入证书编号或扫描二维码</p>
          <span class="go">去核验<ArrowRight :size="14" /></span>
        </button>
      </div>

      <section ref="seatSection" class="blk">
        <h2>寻座</h2>
        <p class="lead">支持{{ lookupKeys.join('、') }}或座位号。找到后按平面图前往座位。</p>
        <div v-if="portal && !portal.seats_published" class="alert alert-info">座位尚未公布，排座完成后可在此查询。</div>
        <div v-else class="seat-box">
          <div>
            <form class="search-big" @submit.prevent="search">
              <label class="input-icon grow">
                <Search :size="18" />
                <input v-model="query" class="big-input" :placeholder="`输入${lookupKeys.slice(0, -1).join('、')}或${lookupKeys[lookupKeys.length - 1]}`" aria-label="寻座关键字" />
              </label>
              <button type="submit" class="btn btn-primary big-btn" :disabled="searching">查询</button>
            </form>
            <div v-if="searchError" class="mt-3 text-[13px] text-danger">{{ searchError }}</div>
            <div class="res">
              <div v-if="hits && !hits.length" class="py-6 text-center text-[14px] text-ink-3">没有找到匹配的{{ terms.entry }}，请检查输入</div>
              <button
                v-for="h in hits || []"
                :key="h.team_id"
                type="button"
                class="r"
                :class="{ on: picked?.team_id === h.team_id }"
                @click="pick(h)"
              >
                <span class="row-between">
                  <span class="seat">{{ h.seat_code || '未排座' }}</span>
                  <span v-if="h.room_name" class="tag tag-info">{{ h.room_name }}</span>
                </span>
                <span class="mt-1 block font-medium text-ink-1">{{ h.team_name }}</span>
                <span class="block text-[13px] text-ink-3">{{ [(h.members || []).join(' · '), h.organization].filter(Boolean).join(' · ') }}</span>
              </button>
            </div>
          </div>

          <div class="map">
            <template v-if="picked && roomMap">
              <div class="mh">
                <b>{{ roomMap.room_name || picked.room_name }} 机房</b>
                <span class="text-[13px] text-ink-3">{{ pickedPos || picked.seat_code }}</span>
              </div>
              <template v-if="grid">
                <div class="podium">第 1 排</div>
                <div class="mg" :style="{ gridTemplateColumns: `repeat(${grid.cols}, 1fr)` }">
                  <span v-for="cell in grid.cells" :key="cell.key" class="s" :class="{ hit: cell.code && cell.code === picked.seat_code, void: !cell.code }">
                    {{ cell.code ? shortCode(cell.code) : '' }}
                  </span>
                </div>
              </template>
              <div v-else class="no-layout">
                <div class="text-[13px] text-ink-3">该机房未配置平面布局，请按桌签寻找</div>
                <div class="big-code">{{ picked.seat_code }}</div>
              </div>
            </template>
            <div v-else-if="picked && !picked.seat_code" class="no-layout"><div class="text-ink-3">该{{ terms.entry }}尚未分配座位</div></div>
            <div v-else class="no-layout"><div class="text-ink-3">查询后在这里显示机房平面图</div></div>
          </div>
        </div>
      </section>

      <section v-if="portal?.notices.length" class="blk">
        <h2>公告</h2>
        <p class="lead">比赛当天的重要通知会同时推送到考试机和赛场大屏。</p>
        <div class="news">
          <div v-for="n in portal.notices" :key="n.id" class="n">
            <time>{{ noticeTime(n.created_at) }}</time>
            <div>
              <b>{{ n.title || '赛务通知' }}</b>
              <div v-if="n.content && n.content !== n.title" class="mt-0.5 text-[14px] text-ink-3">{{ n.content }}</div>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.wrap { max-width: 1160px; margin: 0 auto; padding: 0 24px; }
.hero {
  position: relative; overflow: hidden; border-bottom: 1px solid var(--border);
  background: radial-gradient(ellipse at 80% -20%, #dbe7ff 0%, transparent 55%), radial-gradient(ellipse at 0% 120%, #e0f2fe 0%, transparent 50%), #f8faff;
}
.hero::before {
  content: ""; position: absolute; inset: 0;
  background-image: linear-gradient(rgba(51,112,255,.06) 1px, transparent 1px), linear-gradient(90deg, rgba(51,112,255,.06) 1px, transparent 1px);
  background-size: 32px 32px; mask-image: linear-gradient(180deg, #000, transparent);
}
.hero-grid { position: relative; display: grid; grid-template-columns: 1.3fr 1fr; gap: 48px; padding-top: 64px; padding-bottom: 64px; align-items: center; }
.eyebrow { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; color: var(--brand-600); background: #fff; border: 1px solid var(--brand-100); padding: 4px 12px; border-radius: 14px; }
.hero h1 { font-size: 44px; line-height: 1.2; margin: 18px 0 16px; font-weight: 700; letter-spacing: -.01em; color: var(--text-1); }
.meta { display: flex; flex-wrap: wrap; gap: 20px; color: var(--text-2); font-size: 15px; }
.meta span { display: inline-flex; align-items: center; gap: 6px; }
.count { background: #fff; border: 1px solid var(--border); border-radius: 20px; padding: 28px; box-shadow: var(--shadow-lg); }
.count .k { color: var(--text-3); font-size: 14px; }
.cd { display: flex; gap: 12px; margin-top: 14px; }
.cd div { flex: 1; text-align: center; background: var(--gray-50); border-radius: 12px; padding: 14px 0; }
.cd b { display: block; font-family: var(--font-num); font-size: 40px; line-height: 1; font-weight: 600; color: var(--text-1); font-variant-numeric: tabular-nums; }
.cd small { color: var(--text-3); font-size: 12px; }
.cd-text { margin-top: 14px; font-size: 28px; font-weight: 600; color: var(--text-1); }
.tl { margin-top: 20px; display: flex; justify-content: space-between; font-size: 13px; color: var(--text-3); position: relative; }
.tl::before { content: ""; position: absolute; left: 6px; right: 6px; top: 6px; height: 2px; background: var(--gray-200); }
.tl div { position: relative; text-align: center; padding-top: 18px; }
.tl div::before { content: ""; position: absolute; left: 50%; top: 1px; transform: translateX(-50%); width: 12px; height: 12px; border-radius: 50%; background: #fff; border: 2px solid var(--gray-300); box-sizing: border-box; }
.tl div.done::before { background: var(--brand-500); border-color: var(--brand-500); }
.tl div.now::before { border-color: var(--brand-500); box-shadow: 0 0 0 4px var(--brand-100); }
.tl div.now { color: var(--brand-600); font-weight: 500; }

.entries { display: grid; grid-template-columns: repeat(4, 1fr); gap: 16px; margin-top: -36px; position: relative; z-index: 2; }
.entry {
  background: #fff; border: 1px solid var(--border); border-radius: 16px; padding: 22px; box-shadow: var(--shadow-md); cursor: pointer;
  transition: transform .2s var(--ease), box-shadow .2s; text-align: left; font: inherit; color: inherit; display: block;
}
.entry:hover:not(:disabled) { transform: translateY(-3px); box-shadow: var(--shadow-xl); }
.entry .ic { width: 44px; height: 44px; border-radius: 12px; display: grid; place-items: center; }
.entry h3 { margin: 16px 0 4px; font-size: 17px; font-weight: 600; color: var(--text-1); }
.entry p { margin: 0; color: var(--text-3); font-size: 14px; }
.entry .go { margin-top: 14px; font-size: 14px; color: var(--brand-500); display: flex; align-items: center; gap: 4px; }
.entry.off { opacity: .6; cursor: not-allowed; }

.blk { padding: 56px 0 0; }
.blk h2 { font-size: 24px; margin: 0 0 6px; font-weight: 600; color: var(--text-1); }
.lead { color: var(--text-3); margin: 0 0 24px; }
.seat-box { display: grid; grid-template-columns: 380px 1fr; gap: 20px; }
.search-big { display: flex; gap: 8px; }
.input-icon { position: relative; display: flex; align-items: center; color: var(--text-4); }
.input-icon :deep(svg) { position: absolute; left: 13px; }
.big-input { width: 100%; height: 46px; font-size: 16px; border-radius: 12px; padding: 0 12px 0 40px; border: 1px solid var(--border-strong); outline: none; color: var(--text-1); box-sizing: border-box; }
.big-input:focus { border-color: var(--brand-500); box-shadow: 0 0 0 3px var(--brand-100); }
.big-btn { height: 46px; border-radius: 12px; padding: 0 22px; font-size: 15px; }
.res { margin-top: 14px; display: flex; flex-direction: column; gap: 10px; }
.res .r { border: 1px solid var(--border); border-radius: 12px; padding: 14px 16px; cursor: pointer; background: #fff; text-align: left; font: inherit; color: inherit; }
.res .r.on { border-color: var(--brand-500); background: var(--brand-50); box-shadow: 0 0 0 1px var(--brand-500) inset; }
.res .r .seat { font-family: var(--font-num); font-size: 26px; font-weight: 700; color: var(--brand-600); }
.map { position: relative; border: 1px solid var(--border); border-radius: 16px; background: var(--gray-25); padding: 24px; min-height: 420px; }
.mh { display: flex; justify-content: space-between; margin-bottom: 16px; color: var(--text-1); }
.podium { width: 260px; max-width: 80%; height: 28px; margin: 0 auto 22px; border-radius: 6px; background: var(--gray-200); color: var(--text-3); font-size: 12px; display: grid; place-items: center; }
.mg { display: grid; gap: 10px; }
.mg .s { height: 40px; border-radius: 6px; background: #fff; border: 1px solid var(--gray-200); font-family: var(--font-num); font-size: 12px; color: var(--text-4); display: grid; place-items: center; transition: all .4s; }
.mg .s.void { background: transparent; border-color: transparent; }
.mg .s.hit { background: var(--brand-500); border-color: var(--brand-500); color: #fff; font-weight: 600; transform: scale(1.12); animation: hit 1.6s infinite; }
@keyframes hit { 0% { box-shadow: 0 0 0 0 rgba(51,112,255,.55); } 100% { box-shadow: 0 0 0 18px rgba(51,112,255,0); } }
.no-layout { height: 100%; min-height: 370px; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; text-align: center; }
.big-code { font-family: var(--font-num); font-size: 48px; font-weight: 700; color: var(--brand-600); }
.news { border: 1px solid var(--border); border-radius: 16px; }
.news .n { display: flex; gap: 16px; padding: 18px 22px; border-bottom: 1px solid var(--gray-100); align-items: baseline; }
.news .n:last-child { border-bottom: 0; }
.news .n time { font-family: var(--font-num); color: var(--text-3); width: 96px; flex: none; font-size: 14px; }
.news .n b { font-weight: 500; color: var(--text-1); }
@media (max-width: 860px) {
  .wrap { padding: 0 16px; }
  .hero-grid { grid-template-columns: 1fr; padding-top: 36px; padding-bottom: 48px; gap: 28px; }
  .hero h1 { font-size: 30px; }
  .entries { grid-template-columns: 1fr 1fr; margin-top: 24px; }
  .seat-box { grid-template-columns: 1fr; }
  .mg { gap: 6px; }
  .map { min-height: 0; padding: 16px; }
  .no-layout { min-height: 180px; }
}
</style>
