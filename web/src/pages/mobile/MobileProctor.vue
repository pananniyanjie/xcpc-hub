<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronDown, Hand, MessageSquare, Video } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { TICKET_CATEGORY_LABELS } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import NvrPlayer from '@/components/NvrPlayer.vue'

/** 原型 mobile.html ⑥ 监考 · 我的机房：汇总 + 机位墙 + 底部抽屉（事件、画面、消息、工单）。 */
interface Seat {
  seat_id: string
  room_id: string
  seat_code: string
  row_idx: number
  col_idx: number
  wall_state: string
  team_id: string
  team_name: string
  org_name: string
  client_id: string
  online: boolean
}

const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()

const seats = ref<Seat[]>([])
const loadState = ref<'loading' | 'ready' | 'error'>('loading')
const roomId = ref('')
const roomSheet = ref(false)
const active = ref<Seat | null>(null)
const showVideo = ref(false)
const msgOpen = ref(false)
const msgText = ref('')
const sending = ref(false)
const seatAlerts = ref<any[]>([])
const seatTickets = ref<any[]>([])

const STATE_CN: Record<string, string> = { danger: '高危', warn: '关注', normal: '正常', offline: '离线', empty: '空位', spare: '备用' }
const STATE_TAG: Record<string, string> = { danger: 'tag-danger', warn: 'tag-warn', normal: 'tag-ok', offline: 'tag-idle', empty: 'tag-idle', spare: 'tag-idle' }

const rooms = computed(() => {
  const ids = [...new Set(seats.value.map((s) => s.room_id).filter(Boolean))]
  return ids.map((id) => ({ id, name: contest.rooms.find((r) => r.id === id)?.name || id }))
})
const roomName = computed(() => rooms.value.find((r) => r.id === roomId.value)?.name || '我的机房')
const roomSeats = computed(() => seats.value.filter((s) => s.room_id === roomId.value))
const counts = computed(() => {
  const c = { danger: 0, warn: 0, online: 0, offline: 0 }
  for (const s of roomSeats.value) {
    if (s.wall_state === 'danger') c.danger++
    if (s.wall_state === 'warn') c.warn++
    if (s.wall_state === 'offline') c.offline++
    if (s.online) c.online++
  }
  return c
})

/** 有行列布局时按布局摆放，否则 6 列顺排 */
const layout = computed(() => {
  const list = roomSeats.value
  const hasLayout = list.some((s) => s.row_idx > 0 || s.col_idx > 0)
  if (!hasLayout || !list.length) return { cols: 6, cells: list.map((s) => ({ key: s.seat_id, seat: s as Seat | undefined })) }
  const rows = Math.max(...list.map((s) => s.row_idx)) + 1
  const cols = Math.max(...list.map((s) => s.col_idx)) + 1
  const at = new Map(list.map((s) => [`${s.row_idx}_${s.col_idx}`, s]))
  const cells: Array<{ key: string; seat?: Seat }> = []
  for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) cells.push({ key: `${r}_${c}`, seat: at.get(`${r}_${c}`) })
  return { cols, cells }
})
const shortCode = (code: string) => (code.includes('-') ? code.split('-').pop() : code) || code

const timeline = computed(() => {
  const a = seatAlerts.value.map((x) => ({
    id: `a_${x.id}`,
    at: x.created_at,
    tone: x.status === 'OPEN' && (x.severity === 'CRITICAL' || x.severity === 'HIGH') ? 'danger' : 'warn',
    title: `${x.title}${x.status === 'IGNORED' ? '（已忽略）' : x.status === 'RESOLVED' ? '（已处理）' : ''}`,
    path: `/m/alerts/${x.id}`,
  }))
  const t = seatTickets.value.map((x) => ({
    id: `t_${x.id}`,
    at: x.created_at,
    tone: x.status === 'RESOLVED' || x.status === 'CLOSED' ? 'ok' : 'info',
    title: `求助：${TICKET_CATEGORY_LABELS[x.category] || x.category || '其他'}${x.message ? ' · ' + x.message : ''}${x.status === 'RESOLVED' || x.status === 'CLOSED' ? '（已办结）' : ''}`,
    path: '/m/inbox',
  }))
  return [...a, ...t].sort((p, q) => (Date.parse(q.at) || 0) - (Date.parse(p.at) || 0)).slice(0, 6)
})
const openTicket = computed(() => seatTickets.value.find((t) => t.status === 'OPEN' || t.status === 'CLAIMED' || t.status === 'ACCEPTED'))

function hhmmss(iso: string) {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString('zh-CN', { hour12: false })
}

async function load() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<{ seats: Seat[] }>(`/api/v1/contests/${encodeURIComponent(cid)}/seat-states`)
    seats.value = res?.seats || []
    loadState.value = 'ready'
    if (!roomId.value || !seats.value.some((s) => s.room_id === roomId.value)) roomId.value = rooms.value[0]?.id || ''
    if (active.value) active.value = seats.value.find((s) => s.seat_id === active.value?.seat_id) || null
  } catch {
    loadState.value = 'error'
  }
}

async function openSeat(s: Seat | undefined) {
  if (!s || !s.seat_code) return
  active.value = s
  showVideo.value = false
  msgOpen.value = false
  seatAlerts.value = []
  seatTickets.value = []
  const cid = encodeURIComponent(contest.currentContestId)
  const code = s.seat_code
  if (session.hasPerm('alert.view')) {
    api.get<{ alerts: any[] }>(`/api/v1/contests/${cid}/proctor/alerts/board?room_id=${encodeURIComponent(s.room_id)}`)
      .then((r) => { if (active.value?.seat_code === code) seatAlerts.value = (r?.alerts || []).filter((a) => a.seat_code === code) })
      .catch(() => {})
  }
  if (session.hasPerm('ticket.view')) {
    api.get<any>(`/api/v1/contests/${cid}/helpdesk`)
      .then((r) => {
        const list = Array.isArray(r) ? r : r?.tickets || []
        if (active.value?.seat_code === code) seatTickets.value = list.filter((t: any) => t.seat_code === code)
      })
      .catch(() => {})
  }
}

async function sendMessage() {
  const s = active.value
  const content = msgText.value.trim()
  if (!s || !content || sending.value) return
  if (!s.client_id) {
    toast.warn('该机位没有绑定考试机，无法发送')
    return
  }
  sending.value = true
  try {
    const res = await api.post<{ queued_count: number }>('/api/v1/devices/commands', {
      contest_id: contest.currentContestId,
      action: 'SEND_MESSAGE',
      device_ids: [s.client_id],
      queue_offline: true,
      params: { title: '监考通知', content, message: content, level: 'info' },
    })
    toast.ok(res?.queued_count ? `考试机离线，消息将在上线后送达 ${s.seat_code}` : `已发送到 ${s.seat_code}`)
    msgText.value = ''
    msgOpen.value = false
  } catch (err: any) {
    toast.error(err?.message || '发送失败')
  } finally {
    sending.value = false
  }
}

function closeSheet() {
  active.value = null
  showVideo.value = false
}

const offs: Array<() => void> = []
watch(() => contest.currentContestId, load, { immediate: true })
onMounted(() => {
  if (!contest.rooms.length) contest.refreshRooms?.()
  offs.push(realtime.on('alert', load), realtime.on('device', load), realtime.on('ticket', load))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
</script>

<template>
  <div>
    <div class="m-header">
      <div class="row-between">
        <h1>我的机房</h1>
        <button type="button" class="scope" :disabled="rooms.length < 2" @click="roomSheet = true">
          {{ roomName }} 机房 <ChevronDown v-if="rooms.length > 1" :size="14" />
        </button>
      </div>
    </div>

    <div class="m-pad">
      <div class="summary-row">
        <div class="s"><b class="text-danger">{{ counts.danger }}</b><small>高危</small></div>
        <div class="s"><b class="text-warn">{{ counts.warn }}</b><small>关注</small></div>
        <div class="s"><b>{{ counts.online }}</b><small>在线</small></div>
        <div class="s"><b class="text-ink-3">{{ counts.offline }}</b><small>离线</small></div>
      </div>

      <div class="m-card mt-3">
        <div v-if="loadState === 'loading' && !seats.length" class="m-empty">正在加载机位…</div>
        <div v-else-if="loadState === 'error' && !seats.length" class="m-empty">
          机位加载失败。<div class="mt-3"><button type="button" class="btn btn-sm" @click="load">重新加载</button></div>
        </div>
        <div v-else-if="!roomSeats.length" class="m-empty">你负责的机房暂无机位</div>
        <template v-else>
          <div class="front">第 1 排</div>
          <div class="pgrid" :style="{ gridTemplateColumns: `repeat(${layout.cols}, 1fr)` }">
            <template v-for="c in layout.cells" :key="c.key">
              <button
                v-if="c.seat"
                type="button"
                class="ps"
                :class="[c.seat.wall_state === 'empty' || c.seat.wall_state === 'spare' ? 'empty-seat' : c.seat.wall_state, { sel: active?.seat_id === c.seat.seat_id }]"
                :title="`${c.seat.seat_code} ${c.seat.team_name || ''}`"
                @click="openSeat(c.seat)"
              >{{ shortCode(c.seat.seat_code) }}</button>
              <span v-else class="void" />
            </template>
          </div>
          <div class="legend mt-3 text-[11px]">
            <span><i class="lg-ok" />正常</span>
            <span><i class="lg-warn" />关注</span>
            <span><i class="lg-danger" />高危</span>
            <span><i class="lg-off" />离线</span>
          </div>
        </template>
      </div>
    </div>

    <template v-if="active">
      <div class="m-sheet-mask" @click="closeSheet" />
      <div class="m-sheet">
        <div class="grabber" />
        <div class="row-between">
          <div class="min-w-0">
            <div class="num text-[22px] font-bold text-ink-1">{{ active.seat_code }}</div>
            <div class="truncate font-medium text-ink-1">
              {{ active.team_name || `未分配${terms.entry}` }}<span v-if="active.org_name" class="font-normal text-ink-3"> · {{ active.org_name }}</span>
            </div>
          </div>
          <span class="tag" :class="STATE_TAG[active.wall_state] || 'tag-idle'">{{ STATE_CN[active.wall_state] || active.wall_state }}</span>
        </div>

        <div v-if="timeline.length" class="timeline mt-3 text-[13px]">
          <div v-for="e in timeline" :key="e.id" class="tl-item cursor-pointer" :class="e.tone" @click="router.push(e.path)">
            <span class="tl-time">{{ hhmmss(e.at) }}</span>
            <div class="tl-title">{{ e.title }}</div>
          </div>
        </div>
        <div v-else class="mt-3 mb-3 text-[13px] text-ink-3">本机位暂无告警与求助记录</div>

        <div v-if="showVideo && active.team_id" class="mb-3 overflow-hidden rounded-xl">
          <NvrPlayer :contest-id="contest.currentContestId" :seat-id="active.seat_id" :team-name="active.team_name" compact />
        </div>

        <div v-if="msgOpen" class="mb-3">
          <textarea v-model="msgText" class="m-textarea" rows="2" maxlength="200" placeholder="发送到该机位考试机的消息" />
          <div class="mt-2 flex gap-2">
            <button type="button" class="btn grow" @click="msgOpen = false">取消</button>
            <button type="button" class="btn btn-primary grow" :disabled="sending || !msgText.trim()" @click="sendMessage">发送</button>
          </div>
        </div>

        <div class="flex gap-2">
          <button
            type="button"
            class="btn btn-primary m-btn grow"
            :disabled="!active.team_id || !session.hasPerm('proctor.wall')"
            @click="showVideo = !showVideo"
          ><Video :size="18" />{{ showVideo ? '收起画面' : '查看画面' }}</button>
          <button
            type="button"
            class="btn m-btn grow"
            :disabled="!active.client_id || !session.hasPerm('device.command.basic')"
            @click="msgOpen = !msgOpen"
          ><MessageSquare :size="18" />发消息</button>
          <button
            type="button"
            class="btn m-btn grow"
            :disabled="!session.hasPerm('ticket.view')"
            @click="router.push('/m/inbox')"
          ><Hand :size="18" />{{ openTicket ? '处理工单' : '工单' }}</button>
        </div>
      </div>
    </template>

    <template v-if="roomSheet">
      <div class="m-sheet-mask" @click="roomSheet = false" />
      <div class="m-sheet">
        <div class="grabber" />
        <div class="mb-2 text-[15px] font-semibold">选择机房</div>
        <button
          v-for="r in rooms"
          :key="r.id"
          type="button"
          class="room-opt"
          :class="{ on: roomId === r.id }"
          @click="roomId = r.id; roomSheet = false"
        >{{ r.name }} 机房</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.summary-row { display: flex; gap: 8px; }
.summary-row .s { flex: 1; background: #fff; border-radius: 12px; padding: 8px 10px; box-shadow: var(--shadow-xs); }
.summary-row .s b { font-family: var(--font-num); font-size: 20px; display: block; }
.summary-row .s small { font-size: 11px; color: var(--text-3); }
.front { height: 16px; background: var(--gray-200); border-radius: 4px; font-size: 10px; color: var(--text-3); text-align: center; line-height: 16px; margin: 0 50px 10px; }
.pgrid { display: grid; gap: 5px; }
.void { height: 40px; }
.ps {
  height: 40px; border-radius: 6px; background: #fff; border: 1.5px solid var(--ok-border); font-family: var(--font-num); font-size: 11px;
  font-weight: 600; display: grid; place-items: center; position: relative; color: var(--text-1); cursor: pointer; padding: 0; overflow: hidden;
}
.ps::before { content: ""; position: absolute; left: 0; top: 0; bottom: 0; width: 3px; background: var(--ok); }
.ps.warn { background: var(--warn-bg); border-color: var(--warn); }
.ps.warn::before { background: var(--warn); }
.ps.danger { background: var(--danger-bg); border-color: var(--danger); animation: seat-blink 1s steps(2, start) infinite; }
.ps.danger::before { background: var(--danger); }
.ps.offline { background: var(--gray-100); border-color: var(--gray-300); color: var(--text-3); }
.ps.offline::before { background: var(--idle); }
.ps.empty-seat { background: transparent; border: 1.5px dashed var(--gray-300); color: var(--text-4); }
.ps.empty-seat::before { display: none; }
.ps.sel { outline: 2px solid var(--brand-500); outline-offset: 1px; }
.lg-ok { border-color: var(--ok); background: #fff; }
.lg-warn { border-color: var(--warn); background: var(--warn-bg); }
.lg-danger { border-color: var(--danger); background: var(--danger-bg); }
.lg-off { border-color: var(--gray-300); background: var(--gray-100); }
.room-opt { display: block; width: 100%; text-align: left; border: 0; background: none; padding: 12px 4px; font-size: 15px; border-bottom: 1px solid var(--gray-100); color: var(--text-1); cursor: pointer; }
.room-opt.on { color: var(--brand-500); font-weight: 600; }
</style>
