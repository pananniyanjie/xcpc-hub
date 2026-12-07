<script setup lang="ts">
import { screenHeaders } from '@/app/api/screenAuth'
/**
 * 指挥大屏（原型 prototype/screen-command.html）。画布 1920×1080 由 ScreenLayout 等比缩放。
 * 三栏：左 检录 / 提交趋势 / 气球与打印；中 场馆态势（机位点阵）；右 告警与求助 / 最新事件 / 终端与服务。
 * 新的高危告警出现时进入“高危聚焦”：红框呼吸 + 顶部告警条 + 对应机房放大，7 秒后恢复。
 * 数据来自 GET /api/v1/contests/{cid}/screen/command：已配对的指挥大屏凭大屏凭据访问；否则需登录工作人员账号（按机房范围过滤）。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/app/api/client'
import { useContestStore, type RoomMapElement } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { formatNumber } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import RoomMap from '@/components/RoomMap.vue'

interface SeatDot { code: string; state: string; row: number; col: number; pos_x: number; pos_y: number; team_name?: string }
interface RoomView { id: string; name: string; vector_elements?: RoomMapElement[] | null; seats: SeatDot[] | null; danger: number; warn: number }
interface EventItem { kind: 'alert' | 'ticket'; level: string; title: string; seat_code: string; team_name: string; status: string; at: string; id: string }
interface Station { room_id: string; room_name: string; paused: boolean; paper_out: boolean; online: number; total: number }
interface CmdData {
  participation_mode?: string
  contest: { name: string; formal_name: string; start_time: string; duration_sec: number; freeze_duration_sec: number; exam_stage: string; frozen: boolean }
  checkin: { offline_teams: number; checked_in: number; absent: number; teams: number; with_ac: number; zero_solved: number }
  trend: { buckets: { min: number; sub: number; ac: number }[]; total_sub: number; total_ac: number }
  logistics: { balloon_total: number; balloon_done: number; balloon_avg_sec: number; print_total: number; print_done: number; print_avg_sec: number; stations: Station[] }
  venue: { rooms: RoomView[]; summary: Record<string, number> }
  alerts: { danger: number; warn: number; tickets: number; events: EventItem[]; focus: EventItem | null; focus_list?: EventItem[] }
  system: {
    exam_online: number; exam_total: number; printer_online: number; printer_total: number; screen_online: number; screen_total: number
    live_feeds: number; uptime_sec: number; db_ok: boolean; db_ms: number
    upstream: { type: string; running: boolean; lag_sec?: number; last_error?: string }; ntp_offset_ms: number; ntp_upstream_online: boolean
  }
}

const route = useRoute()
const contest = useContestStore()
const realtime = useRealtimeStore()
const { terms } = useTerms(() => data.value?.participation_mode)
const data = ref<CmdData | null>(null)
const authError = ref('')
const loadFailed = ref(false)
const cid = computed(() => contest.currentContestId)

async function load() {
  if (!cid.value) return
  try {
    // 已配对的指挥大屏凭大屏凭据访问；未配对时使用本机登录的工作人员账号
    const res = await api.get<CmdData>(`/api/v1/contests/${encodeURIComponent(cid.value)}/screen/command`, { headers: screenHeaders() })
    authError.value = ''
    loadFailed.value = false
    checkFocus(res)
    data.value = res
  } catch (err: any) {
    if (err?.status === 401 || err?.status === 403) authError.value = err.status === 401 ? '请在控制台“大屏播控”中配对本屏，或在本机登录工作人员账号' : '当前账号没有查看指挥大屏的权限'
    else loadFailed.value = true
  }
}

/* ---------------- 时间 ---------------- */
const now = computed(() => contest.calibratedNowMs)
const startMs = computed(() => (data.value?.contest.start_time ? Date.parse(data.value.contest.start_time) : NaN))
const endMs = computed(() => startMs.value + (data.value?.contest.duration_sec || 0) * 1000)
const freezeMs = computed(() => endMs.value - (data.value?.contest.freeze_duration_sec || 0) * 1000)
const fmt = (sec: number) => [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60].map((v) => String(Math.max(0, v)).padStart(2, '0')).join(':')
const started = computed(() => !Number.isNaN(startMs.value) && now.value >= startMs.value)
const remainText = computed(() => (Number.isNaN(startMs.value) ? '--:--:--' : started.value ? fmt(Math.floor((endMs.value - now.value) / 1000)) : fmt(Math.floor((startMs.value - now.value) / 1000))))
const freezeText = computed(() => {
  if (!data.value?.contest.freeze_duration_sec || Number.isNaN(startMs.value)) return '—'
  if (data.value.contest.frozen || now.value >= freezeMs.value) return '已封榜'
  return fmt(Math.floor((freezeMs.value - now.value) / 1000))
})
const wallClock = computed(() => new Date(now.value).toLocaleTimeString('zh-CN', { hour12: false }))
const STAGE_TEXT: Record<string, string> = {
  PRE_LOCKED: '赛前', SEAT_REGISTRATION: '机位登记', ARRIVAL_CHECKIN: '检录中', NOTICE_READING: '阅读须知', IDENTITY_VERIFY: '身份核验',
  COUNTDOWN_LOCKED: '开赛倒计时', RUNNING: '进行中', FROZEN: '已封榜', PAUSED_LOCKED: '已暂停', ENDED_LOCKED: '已结束',
}
const stageChip = computed(() => {
  const st = data.value?.contest.exam_stage || ''
  const text = data.value?.contest.frozen && st === 'RUNNING' ? '已封榜' : STAGE_TEXT[st] || st || '—'
  const cls = st === 'PAUSED_LOCKED' ? 'warn' : st === 'ENDED_LOCKED' || data.value?.contest.frozen ? 'info' : ''
  return { text, cls }
})
const upstreamChip = computed(() => {
  const u = data.value?.system.upstream
  if (!u || u.type === 'manual') return { text: '手动录入', cls: 'info' }
  if (!u.running) return { text: '未运行', cls: 'warn' }
  if (u.last_error) return { text: '同步异常', cls: 'danger' }
  return { text: u.lag_sec != null ? `同步正常 · ${u.lag_sec}s 前` : '同步正常', cls: u.lag_sec != null && u.lag_sec > 30 ? 'warn' : '' }
})
const ntpChip = computed(() => {
  const s = data.value?.system
  if (!s) return { text: '—', cls: 'info' }
  if (!s.ntp_upstream_online) return { text: '本地时钟', cls: 'warn' }
  const off = Math.abs(s.ntp_offset_ms)
  return { text: off < 5 ? '偏差 < 5ms' : `偏差 ${Math.round(off)}ms`, cls: off > 50 ? 'warn' : '' }
})

/* ---------------- 左栏 ---------------- */
const checkinPct = computed(() => {
  const c = data.value?.checkin
  return c && c.offline_teams ? (c.checked_in / c.offline_teams) * 100 : 0
})
const RING = 452
const durText = (sec: number) => (sec >= 60 ? `${Math.floor(sec / 60)} 分 ${sec % 60} 秒` : `${sec} 秒`)
const pct = (a: number, b: number) => (b ? Math.round((a / b) * 100) : 0)

// 趋势图（SVG）
const TW = 468
const TH = 230
const trendSvg = computed(() => {
  const b = data.value?.trend.buckets || []
  const pl = 36, pb = 24, pt = 10
  const maxV = Math.max(10, ...b.map((x) => x.sub))
  const nice = Math.ceil(maxV / 4 / 10) * 10 * 4 || 40
  const x = (i: number) => pl + (b.length > 1 ? (i / (b.length - 1)) * (TW - pl - 8) : (TW - pl - 8) / 2)
  const y = (v: number) => pt + (1 - v / nice) * (TH - pt - pb)
  const path = (k: 'sub' | 'ac') => b.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(v[k]).toFixed(1)}`).join('')
  const area = (k: 'sub' | 'ac') => (b.length ? `${path(k)}L${x(b.length - 1)},${y(0)}L${x(0)},${y(0)}Z` : '')
  const grid = [0, 1, 2, 3, 4].map((k) => ({ y: y((nice / 4) * k), label: String((nice / 4) * k) }))
  const step = Math.max(1, Math.ceil(b.length / 5))
  const xs = b.map((v, i) => ({ i, x: x(i), label: `${Math.floor(v.min / 60)}:${String(v.min % 60).padStart(2, '0')}` })).filter((t) => t.i % step === 0)
  const last = b.length ? { x: x(b.length - 1), y: y(b[b.length - 1].sub) } : null
  return { sub: path('sub'), ac: path('ac'), subArea: area('sub'), acArea: area('ac'), grid, xs, last, pl }
})

/* ---------------- 中栏：机房平面布局（支持缩放与平移） ---------------- */
const rooms = computed(() => data.value?.venue.rooms || [])
const focusRoom = ref('')
const dotCls = (st: string) => ({ warn: 'warn', danger: 'danger', offline: 'off', normal: '' } as Record<string, string>)[st] ?? 'spare'

/* ---------------- 高危聚焦（08 §3） ----------------
 * 有待处置的高危告警就保持聚焦；多条并存时按发生先后轮流聚焦，每条 8 秒，告警条显示“1 / 3”；
 * 最新数据中待处置数量为零时 3 秒内淡出；数据刷新失败不调用这里，保持上次状态。 */
const focus = ref<EventItem | null>(null)
const focusList = ref<EventItem[]>([])
const focusIdx = ref(0)
let focusRotateTimer: ReturnType<typeof setInterval> | null = null
let focusTimer: ReturnType<typeof setTimeout> | null = null
let lastRooms: RoomView[] = []

function showFocusAt(i: number) {
  const list = focusList.value
  if (!list.length) return
  focusIdx.value = ((i % list.length) + list.length) % list.length
  const f = list[focusIdx.value]
  focus.value = f
  focusRoom.value = lastRooms.find((r) => (r.seats || []).some((s) => s.code === f.seat_code))?.id || ''
}

function checkFocus(res: CmdData) {
  lastRooms = res.venue.rooms
  const list = res.alerts.focus_list ?? (res.alerts.focus ? [res.alerts.focus] : [])
  if (!list.length) {
    focusList.value = []
    if (focusRotateTimer) { clearInterval(focusRotateTimer); focusRotateTimer = null }
    if (focus.value && !focusTimer) {
      focusTimer = setTimeout(() => {
        focus.value = null
        focusRoom.value = ''
        focusTimer = null
      }, 1500)
    }
    return
  }
  if (focusTimer) { clearTimeout(focusTimer); focusTimer = null }
  const curId = focus.value?.id
  focusList.value = list
  const keep = curId ? list.findIndex((x) => x.id === curId) : -1
  showFocusAt(keep >= 0 ? keep : 0)
  if (!focusRotateTimer) focusRotateTimer = setInterval(() => showFocusAt(focusIdx.value + 1), 8000)
}

const clock = (iso: string) => {
  const t = Date.parse(iso)
  return Number.isNaN(t) ? '' : new Date(t).toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit' })
}
const TICKET_STATUS: Record<string, string> = { OPEN: '待接单', CLAIMED: '处理中', RESOLVED: '已办结' }
const uptimeText = computed(() => {
  const s = data.value?.system.uptime_sec || 0
  const h = Math.floor(s / 3600)
  return h ? `${h} 小时 ${Math.floor(s / 60) % 60} 分` : `${Math.floor(s / 60)} 分钟`
})

let pollTimer: ReturnType<typeof setInterval> | null = null
const offs: (() => void)[] = []
watch(cid, () => {
  data.value = null
  focusList.value = []
  focus.value = null
  focusRoom.value = ''
  load()
}, { immediate: true })
onMounted(() => {
  pollTimer = setInterval(load, 5000)
  offs.push(
    realtime.on('alert', () => load()),
    realtime.on('ticket', () => load()),
    realtime.on('device', () => load()),
    realtime.on('screen', (payload, event) => {
      if (event?.contest_id === cid.value && payload?.event === 'contest_timing_updated') load()
    }),
  )
})
onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  if (focusTimer) clearTimeout(focusTimer)
  if (focusRotateTimer) clearInterval(focusRotateTimer)
  offs.forEach((f) => f())
})
const loginHref = computed(() => `/login?redirect=${encodeURIComponent(route.fullPath)}`)
</script>

<template>
  <div class="cs" :class="{ focus: !!focus }">
    <div class="grid-bg" />
    <div class="focus-frame" />
    <div class="alarm-bar">
      <div class="tag0">高危告警<template v-if="focusList.length > 1">　{{ focusIdx + 1 }} / {{ focusList.length }}</template></div>
      <div class="run">
        <span v-if="focus" :key="focus.id">{{ focus.seat_code }}　{{ focus.team_name }}　{{ focus.title }}　　请所在机房监考员立即到场核查</span>
      </div>
    </div>

    <!-- 顶栏 -->
    <div class="top">
      <div class="grp">
        <div><div class="k">赛事阶段</div><span class="chip" :class="stageChip.cls">{{ stageChip.text }}</span></div>
        <div><div class="k">{{ started ? '比赛剩余' : '距离开赛' }}</div><div class="v num glow">{{ remainText }}</div></div>
        <div><div class="k">距封榜</div><div class="v num">{{ freezeText }}</div></div>
      </div>
      <div class="title">赛事指挥中心<small>{{ data?.contest.formal_name || data?.contest.name || contest.currentContest?.name || '' }}</small></div>
      <div class="grp right">
        <div><div class="k">评测系统</div><span class="chip" :class="upstreamChip.cls">{{ upstreamChip.text }}</span></div>
        <div><div class="k">时钟同步</div><span class="chip" :class="ntpChip.cls">{{ ntpChip.text }}</span></div>
        <div><div class="k">北京时间</div><div class="v num">{{ wallClock }}</div></div>
      </div>
    </div>

    <div v-if="authError" class="gate">
      <div class="panel gate-card">
        <div class="ptitle">无法显示指挥数据</div>
        <p>{{ authError }}。指挥大屏包含监考与设备信息，只对工作人员开放。</p>
        <a :href="loginHref" class="gate-btn">前往登录</a>
      </div>
    </div>

    <template v-else-if="data">
      <!-- 左 -->
      <div class="col c1">
        <div class="panel">
          <div class="ptitle">检录与参赛<small>{{ terms.entryCount(formatNumber(data.checkin.teams)) }}</small></div>
          <div class="ring-row">
            <div class="ring">
              <svg width="170" height="170" viewBox="0 0 170 170">
                <circle cx="85" cy="85" r="72" fill="none" stroke="rgba(64,158,255,.15)" stroke-width="14" />
                <circle
                  cx="85" cy="85" r="72" fill="none" stroke="#22e39a" stroke-width="14" stroke-linecap="round"
                  :stroke-dasharray="RING" :stroke-dashoffset="RING * (1 - checkinPct / 100)" class="ring-arc"
                />
              </svg>
              <div class="in"><div><b class="num">{{ checkinPct.toFixed(1) }}<span class="pct">%</span></b><small>已检录</small></div></div>
            </div>
            <div class="kv">
              <div><small>已检录</small><b class="num">{{ data.checkin.checked_in }}</b></div>
              <div><small>未到场</small><b class="num" :class="{ warn: data.checkin.absent }">{{ data.checkin.absent }}</b></div>
              <div><small>已有通过</small><b class="num">{{ data.checkin.with_ac }}</b></div>
              <div><small>零题{{ terms.entry }}</small><b class="num muted">{{ data.checkin.zero_solved }}</b></div>
            </div>
          </div>
        </div>
        <div class="panel">
          <div class="ptitle">提交趋势<small>每 10 分钟</small></div>
          <div class="legend2">
            <span><i class="lg-sub" />提交 <b class="num">{{ formatNumber(data.trend.total_sub) }}</b></span>
            <span><i class="lg-ac" />通过 <b class="num">{{ formatNumber(data.trend.total_ac) }}</b></span>
          </div>
          <div class="chart">
            <svg :width="TW" :height="TH">
              <defs>
                <linearGradient id="cs-ga" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#1e90ff" stop-opacity=".45" /><stop offset="1" stop-color="#1e90ff" stop-opacity="0" /></linearGradient>
                <linearGradient id="cs-gb" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#22e39a" stop-opacity=".35" /><stop offset="1" stop-color="#22e39a" stop-opacity="0" /></linearGradient>
              </defs>
              <g v-for="g in trendSvg.grid" :key="g.label">
                <line :x1="trendSvg.pl" :x2="TW - 8" :y1="g.y" :y2="g.y" stroke="rgba(64,158,255,.12)" />
                <text :x="trendSvg.pl - 8" :y="g.y + 4" fill="#4d6a99" font-size="11" text-anchor="end">{{ g.label }}</text>
              </g>
              <text v-for="t in trendSvg.xs" :key="t.i" :x="t.x" :y="TH - 6" fill="#4d6a99" font-size="11" text-anchor="middle">{{ t.label }}</text>
              <path :d="trendSvg.subArea" fill="url(#cs-ga)" />
              <path :d="trendSvg.acArea" fill="url(#cs-gb)" />
              <path :d="trendSvg.sub" fill="none" stroke="#1e90ff" stroke-width="2.5" class="glow-sub" />
              <path :d="trendSvg.ac" fill="none" stroke="#22e39a" stroke-width="2.5" class="glow-ac" />
              <circle v-if="trendSvg.last" :cx="trendSvg.last.x" :cy="trendSvg.last.y" r="5" fill="#00d2ff" class="pulse-dot" />
            </svg>
            <div v-if="!data.trend.total_sub" class="empty-over">暂无提交</div>
          </div>
        </div>
        <div class="panel grow">
          <div class="ptitle">气球与打印</div>
          <div class="thru">
            <div class="r">
              <div class="h"><span>气球派送</span><span class="num">{{ data.logistics.balloon_done }} / {{ data.logistics.balloon_total }}</span></div>
              <div class="bar"><i :style="{ width: `${pct(data.logistics.balloon_done, data.logistics.balloon_total)}%` }" /></div>
              <div class="sub">
                <span>待送 <b class="num" :class="{ warn: data.logistics.balloon_total - data.logistics.balloon_done }">{{ data.logistics.balloon_total - data.logistics.balloon_done }}</b></span>
                <span v-if="data.logistics.balloon_avg_sec">平均送达 <b class="num hi">{{ durText(data.logistics.balloon_avg_sec) }}</b></span>
              </div>
            </div>
            <div class="r">
              <div class="h"><span>代码打印</span><span class="num">{{ data.logistics.print_done }} / {{ data.logistics.print_total }}</span></div>
              <div class="bar"><i :style="{ width: `${pct(data.logistics.print_done, data.logistics.print_total)}%` }" /></div>
              <div class="sub">
                <span>排队 <b class="num hi">{{ data.logistics.print_total - data.logistics.print_done }}</b></span>
                <span v-if="data.logistics.print_avg_sec">平均出单 <b class="num hi">{{ durText(data.logistics.print_avg_sec) }}</b></span>
              </div>
            </div>
            <div v-for="st in data.logistics.stations.filter((x) => x.paused || x.paper_out || x.online < x.total)" :key="st.room_id" class="r">
              <div class="h">
                <span>{{ st.room_name }} 气球打印站</span>
                <span class="warn">{{ st.paper_out ? '缺纸' : '' }}{{ st.paper_out && st.paused ? '，' : '' }}{{ st.paused ? '已暂停出票' : '' }}{{ !st.paused && !st.paper_out ? `离线 ${st.total - st.online} 台` : '' }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 中 -->
      <div class="col c2">
        <div class="panel venue">
          <div class="ptitle">场馆态势<small>{{ rooms.length }} 个机房 · {{ rooms.reduce((n, r) => n + (r.seats?.length || 0), 0) }} 个机位</small></div>
          <div class="vsum">
            <div><b class="num ok">{{ data.venue.summary.normal }}</b><small>正常</small></div>
            <div><b class="num warn">{{ data.venue.summary.warn }}</b><small>关注</small></div>
            <div><b class="num danger">{{ data.venue.summary.danger }}</b><small>高危</small></div>
            <div><b class="num muted">{{ data.venue.summary.offline }}</b><small>离线</small></div>
            <div><b class="num idle">{{ data.venue.summary.idle }}</b><small>未使用</small></div>
          </div>
          <div class="rooms" :class="{ zoom: !!focusRoom, [`n${Math.min(rooms.length, 6)}`]: true }">
            <div v-for="r in rooms" :key="r.id" class="room" :class="{ hot: r.id === focusRoom }">
              <div class="rh">
                <span>{{ r.name }}</span>
                <small>
                  <span v-if="r.danger" class="danger">高危 {{ r.danger }}</span>
                  <span v-else-if="r.warn" class="warn">关注 {{ r.warn }}</span>
                  <span v-else class="ok">正常</span>　{{ r.seats?.length || 0 }} 机位
                </small>
              </div>
              <div class="room-map-wrap">
                <RoomMap
                  :seats="r.seats || []"
                  :elements="r.vector_elements || []"
                  :key-of="(s: SeatDot) => s.code"
                  :seat-w="96"
                  :seat-h="60"
                  :max-scale="1.8"
                  fill
                  dark
                >
                  <template #default="{ seat }">
                    <div class="cmd-seat" :class="dotCls(seat.state)" :title="`${seat.code}${seat.team_name ? ' · ' + seat.team_name : ''}`">
                      <span class="sc num">{{ seat.code }}</span>
                      <span v-if="seat.team_name" class="st-nm">{{ seat.team_name }}</span>
                    </div>
                  </template>
                </RoomMap>
              </div>
            </div>
            <div v-if="!rooms.length" class="empty">暂无机位数据</div>
          </div>
          <div class="vlegend">
            <span><i class="l-ok" />正常</span><span><i class="l-warn" />关注</span><span><i class="l-danger" />高危</span><span><i class="l-off" />离线</span><span><i class="l-spare" />未使用</span>
          </div>
        </div>
      </div>

      <!-- 右 -->
      <div class="col c3">
        <div class="panel">
          <div class="ptitle">告警与求助<small>待处理</small></div>
          <div class="sev">
            <div class="d"><b class="num">{{ data.alerts.danger }}</b><small>高危</small></div>
            <div class="w"><b class="num">{{ data.alerts.warn }}</b><small>关注</small></div>
            <div class="t"><b class="num">{{ data.alerts.tickets }}</b><small>求助工单</small></div>
          </div>
        </div>
        <div class="panel grow">
          <div class="ptitle">最新事件</div>
          <div class="ev">
            <div v-for="e in data.alerts.events" :key="e.kind + e.id" class="e">
              <span class="lv" :class="e.level === 'danger' ? 'd' : 'w'">{{ e.kind === 'ticket' ? '求助' : e.level === 'danger' ? '高危' : '关注' }}</span>
              <div class="x">
                <b>{{ e.title || '—' }}</b>
                <small>{{ e.seat_code || '—' }}<template v-if="e.team_name"> · {{ e.team_name }}</template><template v-if="e.kind === 'ticket'"> · {{ TICKET_STATUS[e.status] || e.status }}</template></small>
              </div>
              <span class="tm num">{{ clock(e.at) }}</span>
            </div>
            <div v-if="!data.alerts.events.length" class="empty sm">暂无事件</div>
          </div>
        </div>
        <div class="panel">
          <div class="ptitle">设备与服务</div>
          <div class="term">
            <div><b class="num">{{ data.system.exam_online }}<span class="of">/{{ data.system.exam_total }}</span></b><small>考试机</small></div>
            <div><b class="num">{{ data.system.printer_online }}<span class="of">/{{ data.system.printer_total }}</span></b><small>打印站</small></div>
            <div><b class="num">{{ data.system.screen_online }}<span class="of">/{{ data.system.screen_total }}</span></b><small>大屏</small></div>
          </div>
          <div class="sys">
            <div class="s"><span>实时画面</span><span :class="data.system.live_feeds ? 'ok' : 'muted'">{{ data.system.live_feeds }} 路可用</span></div>
            <div class="s"><span>服务运行</span><span class="num">{{ uptimeText }}</span></div>
            <div class="s"><span>数据库</span><span :class="data.system.db_ok ? 'ok' : 'danger'">{{ data.system.db_ok ? `正常 · 响应 ${data.system.db_ms.toFixed(1)}ms` : '异常' }}</span></div>
          </div>
        </div>
      </div>
    </template>

    <div v-else class="gate"><div class="muted big">{{ loadFailed ? '数据暂不可用，正在重试…' : '正在加载…' }}</div></div>
  </div>
</template>

<style scoped>
.cs { position: absolute; inset: 0; color: #e6f1ff; overflow: hidden; }
.grid-bg {
  position: absolute; inset: 0; pointer-events: none;
  background-image: linear-gradient(rgba(56, 139, 253, 0.06) 1px, transparent 1px), linear-gradient(90deg, rgba(56, 139, 253, 0.06) 1px, transparent 1px);
  background-size: 40px 40px; animation: grid-move 30s linear infinite;
}
@keyframes grid-move { to { background-position: 0 40px, 40px 0; } }
.num { font-family: var(--font-num); font-variant-numeric: tabular-nums; }
.glow { color: #00d2ff; text-shadow: 0 0 24px rgba(0, 210, 255, 0.55); }
.ok { color: #22e39a; }
.warn { color: #ffb020; }
.danger { color: #ff4d5e; }
.muted { color: #8fa8d0; }
.idle { color: #7fb4ff; }
.hi { color: #e6f1ff; }
.empty { padding: 40px 0; text-align: center; color: #4d6a99; font-size: 16px; grid-column: 1 / -1; }
.empty.sm { font-size: 14px; }

.panel { position: relative; background: rgba(8, 25, 56, 0.72); border: 1px solid rgba(64, 158, 255, 0.25); border-radius: 4px; box-shadow: inset 0 0 40px rgba(30, 144, 255, 0.06); }
.panel::before, .panel::after { content: ""; position: absolute; width: 18px; height: 18px; border: 2px solid #00d2ff; filter: drop-shadow(0 0 6px rgba(0, 210, 255, 0.7)); animation: corner 3s ease-in-out infinite; pointer-events: none; }
.panel::before { top: -1px; left: -1px; border-right: 0; border-bottom: 0; }
.panel::after { bottom: -1px; right: -1px; border-left: 0; border-top: 0; }
@keyframes corner { 50% { opacity: 0.45; } }
.panel.grow { flex: 1; min-height: 0; overflow: hidden; }
.ptitle { display: flex; align-items: center; gap: 10px; height: 44px; padding: 0 18px; font-size: 17px; font-weight: 600; letter-spacing: 0.04em; border-bottom: 1px solid rgba(64, 158, 255, 0.18); }
.ptitle::before { content: ""; width: 4px; height: 16px; background: #00d2ff; box-shadow: 0 0 10px #00d2ff; }
.ptitle small { margin-left: auto; font-size: 13px; font-weight: 400; color: #8fa8d0; letter-spacing: 0; }

.top { position: absolute; left: 32px; right: 32px; top: 20px; height: 68px; display: flex; align-items: center; gap: 28px; z-index: 5; transition: opacity 0.3s; }
.top .title { font-size: 30px; font-weight: 700; letter-spacing: 0.2em; padding: 0 40px; position: absolute; left: 50%; transform: translateX(-50%); top: 6px; text-align: center; white-space: nowrap; }
.top .title small { display: block; font-size: 14px; letter-spacing: 0.1em; color: #8fa8d0; font-weight: 400; margin-top: 2px; }
.top .title::before, .top .title::after { content: ""; position: absolute; top: 22px; width: 220px; height: 2px; background: linear-gradient(90deg, transparent, #00d2ff); }
.top .title::before { right: 100%; }
.top .title::after { left: 100%; transform: scaleX(-1); }
.top .grp { display: flex; gap: 22px; align-items: center; font-size: 15px; }
.top .grp .k { color: #8fa8d0; font-size: 13px; }
.top .grp .v { font-size: 22px; }
.top .right { margin-left: auto; }
.chip { display: inline-flex; align-items: center; gap: 6px; height: 26px; padding: 0 12px; border-radius: 13px; font-size: 14px; border: 1px solid rgba(34, 227, 154, 0.45); color: #22e39a; background: rgba(34, 227, 154, 0.08); white-space: nowrap; }
.chip::before { content: ""; width: 7px; height: 7px; border-radius: 50%; background: currentColor; box-shadow: 0 0 8px currentColor; }
.chip.warn { color: #ffb020; border-color: rgba(255, 176, 32, 0.45); background: rgba(255, 176, 32, 0.08); }
.chip.danger { color: #ff4d5e; border-color: rgba(255, 77, 94, 0.5); background: rgba(255, 77, 94, 0.08); }
.chip.info { color: #7dd3fc; border-color: rgba(125, 211, 252, 0.45); background: rgba(125, 211, 252, 0.08); }

.col { position: absolute; top: 104px; bottom: 24px; display: flex; flex-direction: column; gap: 20px; }
.c1 { left: 32px; width: 500px; }
.c2 { left: 556px; width: 808px; }
.c3 { right: 32px; width: 500px; }

.ring-row { display: flex; align-items: center; gap: 24px; padding: 18px 22px; }
.ring { position: relative; width: 170px; height: 170px; flex: none; }
.ring svg { transform: rotate(-90deg); }
.ring-arc { filter: drop-shadow(0 0 8px rgba(34, 227, 154, 0.7)); transition: stroke-dashoffset 0.8s; }
.ring .in { position: absolute; inset: 0; display: grid; place-items: center; text-align: center; }
.ring .in b { font-size: 40px; line-height: 1; }
.ring .in .pct { font-size: 20px; }
.ring .in small { display: block; color: #8fa8d0; font-size: 13px; margin-top: 4px; }
.kv { flex: 1; display: grid; grid-template-columns: 1fr 1fr; gap: 14px 10px; }
.kv div small { display: block; color: #8fa8d0; font-size: 13px; }
.kv div b { font-size: 28px; font-weight: 600; }
.chart { position: relative; padding: 10px 16px 6px; }
.empty-over { position: absolute; inset: 0; display: grid; place-items: center; color: #4d6a99; font-size: 14px; }
.glow-sub { filter: drop-shadow(0 0 6px #1e90ff); }
.glow-ac { filter: drop-shadow(0 0 6px #22e39a); }
.pulse-dot { animation: pulse 1.6s ease-in-out infinite; transform-box: fill-box; transform-origin: center; }
@keyframes pulse { 50% { transform: scale(1.6); } }
.legend2 { display: flex; gap: 18px; font-size: 13px; color: #8fa8d0; padding: 8px 22px 0; }
.legend2 b { color: #e6f1ff; }
.legend2 i { display: inline-block; width: 14px; height: 3px; border-radius: 2px; vertical-align: middle; margin-right: 6px; }
.lg-sub { background: #1e90ff; }
.lg-ac { background: #22e39a; }
.thru { padding: 16px 22px; display: flex; flex-direction: column; gap: 18px; }
.thru .r .h { display: flex; justify-content: space-between; font-size: 15px; margin-bottom: 8px; }
.thru .bar { height: 10px; border-radius: 5px; background: rgba(64, 158, 255, 0.14); overflow: hidden; position: relative; }
.thru .bar i { position: absolute; left: 0; top: 0; bottom: 0; border-radius: 5px; background: linear-gradient(90deg, #1e90ff, #00d2ff); box-shadow: 0 0 12px rgba(0, 210, 255, 0.6); transition: width 0.6s; }
.thru .sub { font-size: 13px; color: #8fa8d0; margin-top: 6px; display: flex; justify-content: space-between; }

.venue { flex: 1; display: flex; flex-direction: column; min-height: 0; }
.vsum { display: grid; grid-template-columns: repeat(5, 1fr); padding: 16px 22px 6px; gap: 10px; }
.vsum div { text-align: center; padding: 10px 0; border: 1px solid rgba(64, 158, 255, 0.16); background: rgba(30, 144, 255, 0.05); }
.vsum div b { display: block; font-size: 32px; font-weight: 600; }
.vsum div small { color: #8fa8d0; font-size: 13px; }
.rooms { flex: 1; min-height: 0; display: grid; grid-template-columns: 1fr 1fr; grid-auto-rows: 1fr; gap: 16px; padding: 16px 22px 22px; }
.rooms.n1 { grid-template-columns: 1fr; }
.rooms.n5, .rooms.n6 { grid-template-columns: 1fr 1fr 1fr; }
.rooms.zoom { grid-template-columns: 2.6fr 1fr; }
.rooms.zoom .room.hot { grid-row: 1 / span 3; border-color: #ff4d5e; box-shadow: 0 0 30px rgba(255, 77, 94, 0.35), inset 0 0 30px rgba(255, 77, 94, 0.1); }
.rooms.zoom .room.hot .dot { color: rgba(255, 255, 255, 0.85); }
.room { border: 1px solid rgba(64, 158, 255, 0.2); background: rgba(3, 10, 26, 0.5); padding: 12px 14px; display: flex; flex-direction: column; min-height: 0; transition: all 0.6s var(--ease); }
.room .rh { display: flex; justify-content: space-between; font-size: 16px; margin-bottom: 8px; flex: none; }
.room .rh small { color: #8fa8d0; font-size: 13px; }
.room-map-wrap { flex: 1; min-height: 0; position: relative; overflow: hidden; border-radius: 4px; }
.cmd-seat { width: 100%; height: 100%; border-radius: 6px; padding: 4px 6px; background: rgba(34, 227, 154, 0.35); border: 1px solid rgba(34, 227, 154, 0.72); box-shadow: 0 0 8px rgba(34, 227, 154, 0.25); display: flex; flex-direction: column; justify-content: center; overflow: hidden; }
.cmd-seat .sc { font-size: 12px; font-weight: 700; color: #e6f1ff; line-height: 1.15; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cmd-seat .st-nm { font-size: 11px; color: rgba(230, 241, 255, 0.85); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; margin-top: 2px; }
.cmd-seat.warn { background: rgba(255, 176, 32, 0.42); border-color: #ffb020; box-shadow: 0 0 12px rgba(255, 176, 32, 0.65); }
.cmd-seat.danger { background: rgba(255, 77, 94, 0.55); border-color: #ff4d5e; box-shadow: 0 0 16px rgba(255, 77, 94, 0.9); animation: blink 1s steps(2, start) infinite; }
.cmd-seat.off { background: rgba(143, 168, 208, 0.16); border-color: rgba(143, 168, 208, 0.35); box-shadow: none; }
.cmd-seat.spare { background: transparent; border: 1px dashed rgba(64, 158, 255, 0.55); box-shadow: none; }
@keyframes blink { 50% { opacity: 0.25; } }
.vlegend { display: flex; justify-content: center; gap: 22px; font-size: 13px; color: #8fa8d0; padding-bottom: 14px; }
.vlegend i { display: inline-block; width: 14px; height: 9px; border-radius: 2px; margin-right: 6px; vertical-align: middle; }
.l-ok { background: #22e39a; }
.l-warn { background: #ffb020; }
.l-danger { background: #ff4d5e; }
.l-off { background: rgba(143, 168, 208, 0.35); }
.l-spare { border: 1px dashed #409eff; }

.sev { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; padding: 16px 22px; }
.sev div { padding: 12px; border: 1px solid; text-align: center; }
.sev div b { display: block; font-size: 34px; font-weight: 600; line-height: 1.1; }
.sev div small { font-size: 13px; color: #8fa8d0; }
.sev .d { border-color: rgba(255, 77, 94, 0.5); background: rgba(255, 77, 94, 0.08); }
.sev .d b { color: #ff4d5e; text-shadow: 0 0 16px rgba(255, 77, 94, 0.6); }
.sev .w { border-color: rgba(255, 176, 32, 0.45); background: rgba(255, 176, 32, 0.06); }
.sev .w b { color: #ffb020; }
.sev .t { border-color: rgba(64, 158, 255, 0.35); background: rgba(30, 144, 255, 0.06); }
.sev .t b { color: #00d2ff; }
.ev { padding: 4px 22px 12px; }
.ev .e { display: flex; gap: 12px; padding: 11px 0; border-bottom: 1px solid rgba(64, 158, 255, 0.1); align-items: flex-start; }
.ev .e .lv { flex: none; width: 46px; height: 22px; border-radius: 3px; font-size: 12px; display: grid; place-items: center; margin-top: 1px; }
.ev .e .lv.d { background: #ff4d5e; color: #fff; }
.ev .e .lv.w { background: rgba(255, 176, 32, 0.2); color: #ffb020; border: 1px solid rgba(255, 176, 32, 0.5); }
.ev .e .x { flex: 1; min-width: 0; }
.ev .e .x b { display: block; font-size: 15px; font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.ev .e .x small { color: #8fa8d0; font-size: 13px; }
.ev .e .tm { color: #8fa8d0; font-size: 13px; }
.term { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; padding: 14px 22px 4px; }
.term div { text-align: center; }
.term div b { display: block; font-size: 26px; }
.term .of { color: #4d6a99; font-size: 16px; }
.term div small { font-size: 13px; color: #8fa8d0; }
.sys { padding: 14px 22px; display: flex; flex-direction: column; gap: 12px; }
.sys .s { display: flex; align-items: center; justify-content: space-between; font-size: 15px; }
.sys .s span:first-child { color: #8fa8d0; }

.focus-frame { position: absolute; inset: 0; pointer-events: none; z-index: 30; border: 3px solid transparent; transition: all 0.4s; }
.cs.focus .focus-frame { border-color: #ff4d5e; animation: breathe 1.4s ease-in-out infinite; }
@keyframes breathe { 0%, 100% { box-shadow: inset 0 0 40px rgba(255, 77, 94, 0.35); } 50% { box-shadow: inset 0 0 120px rgba(255, 77, 94, 0.6); } }
.alarm-bar { position: absolute; left: 0; right: 0; top: 0; height: 0; overflow: hidden; z-index: 31; background: linear-gradient(90deg, #a1121f, #ff4d5e, #a1121f); display: flex; align-items: center; transition: height 0.35s var(--ease); }
.cs.focus .alarm-bar { height: 56px; }
.alarm-bar .tag0 { flex: none; padding: 0 22px; font-size: 20px; font-weight: 700; letter-spacing: 0.2em; background: rgba(0, 0, 0, 0.25); height: 100%; display: flex; align-items: center; }
.alarm-bar .run { flex: 1; overflow: hidden; white-space: nowrap; }
.alarm-bar .run span { display: inline-block; padding-left: 100%; font-size: 22px; font-weight: 600; animation: tick2 10s linear infinite; }
@keyframes tick2 { to { transform: translateX(-100%); } }
.cs.focus .top { opacity: 0.35; }

.gate { position: absolute; left: 0; right: 0; top: 104px; bottom: 24px; display: grid; place-items: center; }
.gate-card { width: 640px; padding-bottom: 28px; text-align: center; }
.gate-card p { margin: 24px 32px; font-size: 18px; color: #cfe0ff; line-height: 1.7; }
.gate-btn { display: inline-flex; align-items: center; height: 44px; padding: 0 28px; background: #1e90ff; color: #fff; border-radius: 4px; font-size: 16px; text-decoration: none; }
.big { font-size: 22px; }

@media (prefers-reduced-motion: reduce) {
  .grid-bg, .dot.danger, .alarm-bar .run span, .cs.focus .focus-frame { animation: none !important; }
}
</style>
