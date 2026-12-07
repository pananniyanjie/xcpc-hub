<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type HlsType from 'hls.js'
import { Camera, Maximize2, Pause, Play, Radio, RotateCcw, SkipBack, SkipForward, VideoOff, Volume2, VolumeX } from 'lucide-vue-next'
import { api } from '@/app/api/client'

/**
 * 监控式播放器（06 §5.4）。
 * - 实时画面：考试机按需出站推流到服务器，服务器生成直播列表（教练视角带延迟）。
 * - 回放：只有事件录像会上传到服务器（事件前 10 分钟回溯 + 事件后持续录制）；时间轴上蓝色段是服务器上确实有画面的时间段，
 *   红 / 黄标记是告警时刻。点击蓝色段内任意位置回放该时刻；其他时间段没有录像（整场录像只保存在考试机本机）。
 */
interface Recording { id: string; trigger_type: string; status: string; start: string; end: string; has_media: boolean; media_start?: string; media_end?: string; watch_url?: string; events?: { time: string; summary: string }[] }
interface EventPin { id: string; severity: string; label: string; at: string }
interface LiveDesc {
  watch_hls_url: string
  delay_sec: number
  watermark: string
  device_status: string
  unavailable_reason?: string
  role_mode: string
  server_now: string
  contest_start: string
  recordings: Recording[] | null
  events: EventPin[] | null
}

const props = defineProps<{
  contestId: string
  seatId: string
  teamName?: string
  compact?: boolean
  /** 打开后定位到的时刻（ISO），如告警发生时间 */
  initialAt?: string
  enableHotkeys?: boolean
}>()
const emit = defineEmits<{ (e: 'screenshot', seatId: string): void }>()

const videoEl = ref<HTMLVideoElement | null>(null)
const containerEl = ref<HTMLElement | null>(null)
let hls: HlsType | null = null
// hls.js 体积较大，只在真正播放时加载（17 M-03）
let HlsLib: typeof HlsType | null = null
let attachSeq = 0
async function loadHls(): Promise<typeof HlsType> {
  if (!HlsLib) HlsLib = (await import('hls.js/light')).default
  return HlsLib
}

const desc = ref<LiveDesc | null>(null)
const clockSkew = ref(0) // 服务器时间 - 本机时间
const nowMs = ref(Date.now())
const loading = ref(false)
const error = ref('')
const waiting = ref('') // 非致命提示：等待推流等
const notice = ref('') // 操作提示：该时间点没有录像等
const mode = ref<'live' | 'replay'>('live')
const replayRec = ref<Recording | null>(null)
const replayPos = ref(0) // 回放中的绝对时间（毫秒）
const isPlaying = ref(true)
const muted = ref(true)
const videoReady = ref(false)
const zoom = ref<'full' | '1h' | '10m'>('1h')
const hoverPct = ref<number | null>(null)
let liveIssuedAt = 0
let retryTimer: ReturnType<typeof setTimeout> | null = null
let noticeTimer: ReturnType<typeof setTimeout> | null = null

const serverNow = () => Date.now() + clockSkew.value
const ms = (iso?: string) => (iso ? Date.parse(iso) || 0 : 0)
const clockText = (t: number) => (t ? new Date(t).toLocaleTimeString('zh-CN', { hour12: false }) : '')

const windows = computed(() =>
  (desc.value?.recordings || [])
    .filter((r) => r.has_media && r.watch_url && r.media_start && r.media_end)
    .map((r) => ({ rec: r, start: ms(r.media_start), end: ms(r.media_end) }))
)
const pins = computed(() => (desc.value?.events || []).map((e) => ({ ...e, t: ms(e.at) })).filter((e) => e.t > 0).sort((a, b) => a.t - b.t))
const playheadMs = computed(() => (mode.value === 'live' ? nowMs.value - (desc.value?.delay_sec || 0) * 1000 : replayPos.value))

const range = computed(() => {
  const end = nowMs.value
  const starts = [ms(desc.value?.contest_start), ...windows.value.map((w) => w.start), ...pins.value.map((p) => p.t)].filter((t) => t > 0 && t < end)
  const fullStart = starts.length ? Math.min(...starts) : end - 3600_000
  if (zoom.value === 'full') return { start: Math.min(fullStart, end - 600_000), end }
  const span = zoom.value === '1h' ? 3600_000 : 600_000
  const center = mode.value === 'live' ? end : playheadMs.value
  const e = Math.min(end, Math.max(center + span * 0.25, fullStart + span))
  return { start: e - span, end: e }
})
const pct = (t: number) => {
  const { start, end } = range.value
  return Math.min(100, Math.max(0, ((t - start) / Math.max(1, end - start)) * 100))
}
const windowStyles = computed(() =>
  windows.value
    .filter((w) => w.end > range.value.start && w.start < range.value.end)
    .map((w) => ({ id: w.rec.id, left: `${pct(w.start)}%`, width: `${Math.max(0.6, pct(w.end) - pct(w.start))}%`, title: `录像 ${clockText(w.start)} – ${clockText(w.end)}` }))
)
const pinStyles = computed(() =>
  pins.value
    .filter((p) => p.t >= range.value.start && p.t <= range.value.end)
    .map((p) => ({ ...p, left: `${pct(p.t)}%`, sev: p.severity === 'CRITICAL' || p.severity === 'HIGH' ? 'danger' : 'warn' }))
)
const hoverText = computed(() => {
  if (hoverPct.value === null) return ''
  const { start, end } = range.value
  return clockText(start + ((end - start) * hoverPct.value) / 100)
})

function showNotice(text: string) {
  notice.value = text
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => (notice.value = ''), 4000)
}

function destroyHls() {
  if (hls) {
    hls.destroy()
    hls = null
  }
}

async function attach(url: string, onReady?: () => void, live = false) {
  destroyHls()
  videoReady.value = false
  error.value = ''
  const seq = ++attachSeq
  const Hls = await loadHls()
  if (seq !== attachSeq) return // 加载期间又切换了画面
  const el = videoEl.value
  if (!el || !url) return
  if (Hls.isSupported()) {
    hls = new Hls(live ? { liveSyncDurationCount: 2, manifestLoadingMaxRetry: 0 } : {})
    hls.loadSource(url)
    hls.attachMedia(el)
    hls.on(Hls.Events.MANIFEST_PARSED, () => {
      waiting.value = ''
      onReady?.()
      if (isPlaying.value) el.play().catch(() => {})
    })
    hls.on(Hls.Events.ERROR, (_e, data) => {
      if (!data.fatal) return
      const status = (data.response as any)?.code
      if (live && (status === 404 || data.details === Hls.ErrorDetails.MANIFEST_LOAD_ERROR)) {
        // 画面尚未推到服务器：考试机收到请求后几秒内开始推流，稍后重试
        waiting.value = desc.value?.unavailable_reason || (desc.value?.device_status === 'online' ? '正在等待考试机推送画面…' : '考试机离线，暂无实时画面')
        destroyHls()
        if (retryTimer) clearTimeout(retryTimer)
        retryTimer = setTimeout(() => mode.value === 'live' && attach(url, onReady, true), 3000)
        return
      }
      if (status === 403) error.value = (data.response as any)?.text?.includes('COACH') ? '主办方已关闭画面查看或当前时段未开放' : '没有查看权限'
      else error.value = '无法播放画面，请稍后重试'
    })
  } else {
    el.src = url
    el.addEventListener('loadedmetadata', () => onReady?.(), { once: true })
    if (isPlaying.value) el.play().catch(() => {})
  }
}

async function load(reattachLive = false) {
  if (!props.contestId || !props.seatId) return
  loading.value = !desc.value
  try {
    const d = await api.get<LiveDesc>(`/api/v1/contests/${encodeURIComponent(props.contestId)}/live/${encodeURIComponent(props.seatId)}`)
    if (d.server_now) clockSkew.value = ms(d.server_now) - Date.now()
    desc.value = d
    error.value = ''
    if (mode.value === 'live' && (reattachLive || !hls)) {
      liveIssuedAt = Date.now()
      attach(d.watch_hls_url, undefined, true)
    }
  } catch (e: any) {
    error.value = e?.message || '暂无可用画面'
  } finally {
    loading.value = false
  }
}

function backToLive() {
  mode.value = 'live'
  replayRec.value = null
  isPlaying.value = true
  if (desc.value) {
    liveIssuedAt = Date.now()
    attach(desc.value.watch_hls_url, undefined, true)
  }
}

/** 定位到某个绝对时刻：在录像段内则回放，接近当前时刻回到实时，否则说明没有录像。 */
function seekTo(t: number) {
  const liveEdge = serverNow() - (desc.value?.delay_sec || 0) * 1000
  if (t >= liveEdge - 3000) {
    backToLive()
    return
  }
  const w = windows.value.find((x) => t >= x.start && t <= x.end)
  if (!w) {
    showNotice(`${clockText(t)} 没有录像：只有告警或手动录制前后的画面会上传到服务器`)
    return
  }
  mode.value = 'replay'
  replayPos.value = t
  const offset = (t - w.start) / 1000
  const el = videoEl.value
  if (replayRec.value?.id === w.rec.id && el) {
    el.currentTime = offset
    return
  }
  replayRec.value = w.rec
  attach(w.rec.watch_url!, () => {
    if (videoEl.value) videoEl.value.currentTime = offset
  })
}

function seekBy(deltaSec: number) {
  seekTo(playheadMs.value + deltaSec * 1000)
}

function togglePlay() {
  isPlaying.value = !isPlaying.value
  const el = videoEl.value
  if (!el) return
  if (isPlaying.value) el.play().catch(() => {})
  else el.pause()
}

function jumpEvent(dir: -1 | 1) {
  const list = pins.value
  if (!list.length) return
  const cur = playheadMs.value
  const target = dir < 0 ? [...list].reverse().find((p) => p.t < cur - 2000) || list[0] : list.find((p) => p.t > cur + 2000) || list[list.length - 1]
  seekTo(target.t - 5000)
}

function onTimelineClick(ev: MouseEvent) {
  const rect = (ev.currentTarget as HTMLElement).getBoundingClientRect()
  const p = Math.min(1, Math.max(0, (ev.clientX - rect.left) / rect.width))
  const { start, end } = range.value
  seekTo(start + (end - start) * p)
}
function onTimelineMove(ev: MouseEvent) {
  const rect = (ev.currentTarget as HTMLElement).getBoundingClientRect()
  hoverPct.value = Math.min(100, Math.max(0, ((ev.clientX - rect.left) / rect.width) * 100))
}
function onTimeUpdate() {
  const el = videoEl.value
  if (mode.value === 'replay' && el && replayRec.value?.media_start) {
    replayPos.value = ms(replayRec.value.media_start) + el.currentTime * 1000
  }
}
function requestFullscreen() {
  containerEl.value?.requestFullscreen?.().catch?.(() => {})
}

function onKeydown(ev: KeyboardEvent) {
  if (!props.enableHotkeys) return
  const tag = (ev.target as HTMLElement)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return
  const map: Record<string, () => void> = {
    Space: togglePlay,
    F1: () => seekBy(-5),
    F2: () => seekBy(-15),
    F3: () => seekBy(-30),
    ArrowLeft: () => seekBy(-5),
    ArrowRight: () => seekBy(5),
    KeyL: backToLive,
    BracketLeft: () => jumpEvent(-1),
    BracketRight: () => jumpEvent(1),
  }
  const fn = map[ev.code] || map[ev.key]
  if (fn) {
    ev.preventDefault()
    fn()
  }
}

let tick: ReturnType<typeof setInterval> | null = null
let refresh: ReturnType<typeof setInterval> | null = null
watch(
  () => [props.contestId, props.seatId],
  async () => {
    mode.value = 'live'
    replayRec.value = null
    desc.value = null
    destroyHls()
    await load(true)
    if (props.initialAt) seekTo(ms(props.initialAt) - 5000)
  },
  { immediate: true }
)
onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  tick = setInterval(() => (nowMs.value = serverNow()), 1000)
  // 每分钟刷新录像段；观看凭证 10 分钟有效，8 分钟时更换直播地址
  refresh = setInterval(() => load(mode.value === 'live' && Date.now() - liveIssuedAt > 8 * 60_000), 60_000)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  if (tick) clearInterval(tick)
  if (refresh) clearInterval(refresh)
  if (retryTimer) clearTimeout(retryTimer)
  if (noticeTimer) clearTimeout(noticeTimer)
  destroyHls()
})

/** 供外部（如队伍档案时间线）定位到某事件时刻，提前 5 秒开始回放 */
function seekToIso(iso: string, leadSec = 5) {
  const t = ms(iso)
  if (t) seekTo(t - leadSec * 1000)
}
defineExpose({ seekToIso })
</script>

<template>
  <div ref="containerEl" class="xh-nvr-player" :class="{ 'is-compact': compact }">
    <div class="stage">
      <video ref="videoEl" class="video-el" :muted="muted" playsinline autoplay @loadeddata="videoReady = true" @timeupdate="onTimeUpdate" />

      <div v-if="!videoReady && !error" class="simulated-screen">
        <VideoOff :size="24" />
        <span>{{ loading ? '正在连接画面' : waiting || '正在加载画面…' }}</span>
      </div>
      <div v-if="error" class="err-mask">
        <VideoOff :size="24" />
        <span>{{ error }}</span>
      </div>

      <div class="top-badges">
        <span class="seat-tag">{{ seatId }} <template v-if="teamName">· {{ teamName }}</template></span>
        <span v-if="videoReady && !error" class="live-badge" :class="mode === 'live' ? 'on' : 'replay'">
          <i class="dot" />
          <span>{{ mode === 'live' ? ((desc?.delay_sec || 0) > 0 ? `画面延迟 ${desc?.delay_sec} 秒` : '实时画面') : `回放 ${clockText(replayPos)}` }}</span>
        </span>
      </div>
      <div v-if="notice" class="notice">{{ notice }}</div>

      <div v-if="desc?.watermark" class="watermark" aria-hidden="true">
        <span>{{ desc.watermark }}</span>
        <span>{{ desc.watermark }}</span>
      </div>
    </div>

    <div class="nvr-controls">
      <div class="timeline-bar" @click="onTimelineClick" @mousemove="onTimelineMove" @mouseleave="hoverPct = null">
        <div class="unrecorded-bg" />
        <div v-for="w in windowStyles" :key="w.id" class="recorded-seg" :style="{ left: w.left, width: w.width }" :title="w.title" />
        <span v-for="p in pinStyles" :key="p.id" class="event-pin" :class="`sev-${p.sev}`" :style="{ left: p.left }" :title="`${p.label}（${clockText(p.t)}）`" />
        <span class="playhead" :style="{ left: `${pct(playheadMs)}%` }" />
        <span class="live-edge" title="最新画面" />
        <div v-if="hoverPct !== null" class="hover-tip" :style="{ left: `${hoverPct}%` }">{{ hoverText }}</div>
      </div>

      <div class="ctrl-row">
        <div class="left-btns">
          <button type="button" class="ic-btn" :title="isPlaying ? '暂停（空格）' : '播放（空格）'" @click="togglePlay">
            <Pause v-if="isPlaying" :size="14" />
            <Play v-else :size="14" />
          </button>
          <button type="button" class="txt-btn" title="回看 5 秒 (F1)" @click="seekBy(-5)"><RotateCcw :size="12" /><span>-5s</span></button>
          <button v-if="!compact" type="button" class="txt-btn" title="回看 15 秒 (F2)" @click="seekBy(-15)">−15 秒</button>
          <button v-if="!compact" type="button" class="txt-btn" title="回看 30 秒 (F3)" @click="seekBy(-30)">−30 秒</button>
          <button v-if="!compact && pins.length" type="button" class="ic-btn" title="上一事件 ([)" @click="jumpEvent(-1)"><SkipBack :size="13" /></button>
          <button v-if="!compact && pins.length" type="button" class="ic-btn" title="下一事件 (])" @click="jumpEvent(1)"><SkipForward :size="13" /></button>
          <span v-if="!compact" class="legend"><i class="lg-rec" />有录像<i class="lg-ev" />告警</span>
        </div>
        <div class="right-btns">
          <div v-if="!compact" class="zoom-group">
            <button type="button" :class="{ active: zoom === 'full' }" @click="zoom = 'full'">整场</button>
            <button type="button" :class="{ active: zoom === '1h' }" @click="zoom = '1h'">1 小时</button>
            <button type="button" :class="{ active: zoom === '10m' }" @click="zoom = '10m'">10 分钟</button>
          </div>
          <button type="button" class="live-btn" :class="{ active: mode === 'live' }" title="回到实时画面 (L)" @click="backToLive"><Radio :size="12" /><span>回到实时</span></button>
          <button type="button" class="ic-btn" :title="muted ? '取消静音' : '静音'" @click="muted = !muted">
            <VolumeX v-if="muted" :size="14" />
            <Volume2 v-else :size="14" />
          </button>
          <button v-if="!compact" type="button" class="ic-btn" title="让考试机截取屏幕" @click="emit('screenshot', seatId)"><Camera :size="14" /></button>
          <button type="button" class="ic-btn" title="全屏查看" @click="requestFullscreen"><Maximize2 :size="14" /></button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.xh-nvr-player {
  background: #0b1220;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid #1e293b;
  color: #e2e8f0;
  display: flex;
  flex-direction: column;
}
.stage {
  position: relative;
  aspect-ratio: 16 / 9;
  background: #060a13;
  overflow: hidden;
}
.video-el, .frame-img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}
.simulated-screen {
  width: 100%;
  height: 100%;
  padding: 28px 14px 12px;
  background: linear-gradient(160deg, #0f172a 0%, #111827 100%);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #94a3b8;
  font-size: 12.5px;
}
.err-mask {
  position: absolute;
  inset: 0;
  background: rgba(9, 14, 26, 0.9);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 12.5px;
  color: #94a3b8;
}
.top-badges {
  position: absolute;
  top: 8px;
  left: 8px;
  right: 8px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  pointer-events: none;
}
.seat-tag {
  padding: 2px 8px;
  border-radius: 5px;
  background: rgba(15, 23, 42, 0.78);
  font-size: 11.5px;
  font-weight: 600;
  color: #f8fafc;
}
.live-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
}
.live-badge.on {
  background: rgba(22, 163, 112, 0.22);
  color: #34d399;
}
.live-badge.on .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #10b981;
}
.live-badge.replay {
  background: rgba(217, 119, 6, 0.25);
  color: #fbbf24;
}
.live-badge.replay .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #f59e0b;
}
.watermark {
  position: absolute;
  inset: 0;
  pointer-events: none;
  display: flex;
  align-items: center;
  justify-content: space-around;
  transform: rotate(-16deg);
  opacity: 0.18;
  font-size: 13px;
  font-family: var(--font-mono);
  color: #ffffff;
}
.nvr-controls {
  padding: 6px 10px 8px;
  background: #0f172a;
  border-top: 1px solid #1e293b;
}
.timeline-bar {
  position: relative;
  height: 12px;
  border-radius: 4px;
  overflow: visible;
  cursor: pointer;
  margin-bottom: 6px;
}
.unrecorded-bg {
  position: absolute;
  inset: 2px 0;
  border-radius: 3px;
  background: repeating-linear-gradient(
    -45deg,
    #1e293b,
    #1e293b 5px,
    #172033 5px,
    #172033 10px
  );
}
.recorded-seg {
  position: absolute;
  top: 2px;
  bottom: 2px;
  background: rgba(59, 130, 246, 0.72);
  border-radius: 3px;
}
.event-pin {
  position: absolute;
  top: 0;
  width: 4px;
  height: 12px;
  border-radius: 2px;
  transform: translateX(-50%);
}
.event-pin.sev-danger { background: #ef4444; }
.event-pin.sev-warn { background: #f59e0b; }
.event-pin.sev-info { background: #38bdf8; }
.playhead {
  position: absolute;
  top: -1px;
  width: 3px;
  height: 14px;
  background: #ffffff;
  border-radius: 2px;
  transform: translateX(-50%);
  box-shadow: 0 0 4px rgba(255, 255, 255, 0.8);
}
.live-edge {
  position: absolute;
  right: 0;
  top: 1px;
  width: 4px;
  height: 10px;
  border-radius: 2px;
  background: #10b981;
}
.hover-tip {
  position: absolute;
  bottom: 16px;
  transform: translateX(-50%);
  background: #020617;
  color: #f8fafc;
  font-family: var(--font-mono);
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 4px;
  pointer-events: none;
  white-space: nowrap;
}
.ctrl-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}
.left-btns, .right-btns {
  display: flex;
  align-items: center;
  gap: 4px;
}
.ic-btn, .txt-btn {
  border: 1px solid #334155;
  background: #1e293b;
  color: #cbd5e1;
  height: 24px;
  padding: 0 6px;
  border-radius: 5px;
  font-size: 11px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: pointer;
}
.ic-btn:hover, .txt-btn:hover {
  background: #334155;
  color: #fff;
}
.zoom-group {
  display: inline-flex;
  border: 1px solid #334155;
  border-radius: 5px;
  overflow: hidden;
}
.zoom-group button {
  border: none;
  background: #0f172a;
  color: #94a3b8;
  font-size: 11px;
  padding: 0 6px;
  height: 22px;
  cursor: pointer;
}
.zoom-group button.active {
  background: #2563eb;
  color: #fff;
}
.live-btn {
  border: 1px solid rgba(16, 185, 129, 0.35);
  background: rgba(16, 185, 129, 0.14);
  color: #34d399;
  height: 24px;
  padding: 0 8px;
  border-radius: 5px;
  font-size: 11px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}
.live-btn.active {
  opacity: 0.7;
}
.notice {
  position: absolute;
  left: 50%;
  bottom: 12px;
  transform: translateX(-50%);
  max-width: 90%;
  background: rgba(15, 23, 42, 0.88);
  color: #fde68a;
  font-size: 12px;
  padding: 6px 10px;
  border-radius: 6px;
  z-index: 3;
}
.legend {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 6px;
  font-size: 11px;
  color: #94a3b8;
}
.legend i {
  display: inline-block;
  width: 10px;
  height: 6px;
  border-radius: 2px;
  margin-left: 4px;
}
.lg-rec {
  background: #2563eb;
}
.lg-ev {
  background: #ef4444;
}
</style>
