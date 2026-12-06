<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Check, UserCheck } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { TICKET_CATEGORY_LABELS, TICKET_STATUS_LABELS, formatRelativeTime } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'

/** 移动端“消息”：通知（广播 + 本机提醒）与求助工单（有工单权限时）。 */
const router = useRouter()
const contest = useContestStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()

const canTickets = computed(() => session.hasPerm('ticket.view'))
const canHandle = computed(() => session.hasPerm('ticket.handle'))
const tab = ref<'notice' | 'ticket'>('notice')
const broadcasts = ref<any[]>([])
const tickets = ref<any[]>([])
const ticketError = ref(false)
const resolving = ref<any | null>(null)
const resolution = ref('')
const busyId = ref('')

const notices = computed(() => {
  const b = broadcasts.value
    .filter((x) => !x.room_id || session.allowsRoom(x.room_id))
    .map((x) => ({
      id: `b_${x.id}`,
      title: x.title || x.content,
      body: x.content && x.content !== x.title ? x.content : '',
      meta: x.room_id ? `${contest.rooms.find((r) => r.id === x.room_id)?.name || x.room_id} 机房广播` : '全场广播',
      tone: x.level === 'URGENT' ? 'danger' : x.level === 'WARN' ? 'warn' : 'info',
      at: x.created_at,
      unread: false,
      path: '',
    }))
  const n = notify.items
    .filter((x) => x.category !== 'broadcast')
    .map((x) => ({ id: `n_${x.id}`, title: x.title, body: x.summary, meta: '提醒', tone: x.severity || 'info', at: x.createdAt, unread: !x.read, path: x.routePath || '' }))
  return [...b, ...n].sort((p, q) => (Date.parse(q.at) || 0) - (Date.parse(p.at) || 0))
})
const activeTickets = computed(() => tickets.value.filter((t) => t.status !== 'RESOLVED' && t.status !== 'CLOSED'))
const doneTickets = computed(() => tickets.value.filter((t) => t.status === 'RESOLVED' || t.status === 'CLOSED').slice(0, 20))

async function loadBroadcasts() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<any[]>(`/api/v1/contests/${encodeURIComponent(cid)}/broadcasts`)
    broadcasts.value = Array.isArray(res) ? res : []
  } catch {
    broadcasts.value = []
  }
}
async function loadTickets() {
  const cid = contest.currentContestId
  if (!cid || !canTickets.value) return
  try {
    const res = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/helpdesk`)
    tickets.value = Array.isArray(res) ? res : res?.tickets || []
    ticketError.value = false
  } catch {
    ticketError.value = true
  }
}

async function accept(tk: any) {
  if (busyId.value) return
  busyId.value = tk.id
  const cid = encodeURIComponent(contest.currentContestId)
  try {
    await api.post(`/api/v1/contests/${cid}/helpdesk/${encodeURIComponent(tk.id)}/accept`, {})
    toast.ok(`已接单 ${tk.seat_code || ''}`, async () => {
      try {
        await api.post(`/api/v1/contests/${cid}/helpdesk/${encodeURIComponent(tk.id)}/release`, {})
        toast.info('已退回工单')
      } catch (e: any) {
        toast.error(e?.message || '退回失败')
      }
      loadTickets()
    })
    await loadTickets()
  } catch (err: any) {
    toast.error(err?.message || '接单失败')
    loadTickets()
  } finally {
    busyId.value = ''
  }
}
function openResolve(tk: any) {
  resolving.value = tk
  resolution.value = ''
}
async function resolve() {
  const tk = resolving.value
  if (!tk || !resolution.value.trim() || busyId.value) return
  busyId.value = tk.id
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/helpdesk/${encodeURIComponent(tk.id)}/resolve`, {
      resolution: resolution.value.trim(),
    })
    toast.ok('工单已办结')
    resolving.value = null
    await loadTickets()
  } catch (err: any) {
    toast.error(err?.message || '办结失败')
  } finally {
    busyId.value = ''
  }
}

function openNotice(n: { path: string }) {
  if (n.path) router.push(n.path)
}

const offs: Array<() => void> = []
watch(() => contest.currentContestId, () => { loadBroadcasts(); loadTickets() }, { immediate: true })
onMounted(() => {
  if (!contest.rooms.length) contest.refreshRooms?.()
  offs.push(realtime.on('broadcast', loadBroadcasts), realtime.on('ticket', loadTickets))
})
onBeforeUnmount(() => {
  notify.markAllRead()
  offs.forEach((off) => off())
})
</script>

<template>
  <div>
    <div class="m-header">
      <h1>消息</h1>
      <div v-if="canTickets" class="m-segment mt-3">
        <button type="button" :class="{ active: tab === 'notice' }" @click="tab = 'notice'">通知 · {{ notices.length }}</button>
        <button type="button" :class="{ active: tab === 'ticket' }" @click="tab = 'ticket'">求助工单 · {{ activeTickets.length }}</button>
      </div>
    </div>

    <div class="m-pad">
      <template v-if="tab === 'notice' || !canTickets">
        <div v-if="!notices.length" class="m-card m-empty">暂无消息</div>
        <button v-for="n in notices" :key="n.id" type="button" class="m-card gap-2.5" @click="openNotice(n)">
          <span class="status mt-1.5" :class="n.tone" />
          <span class="grow">
            <span class="block text-[14px] text-ink-1" :class="{ 'font-semibold': n.unread }">{{ n.title }}</span>
            <span v-if="n.body" class="mt-0.5 block text-[13px] text-ink-2">{{ n.body }}</span>
            <span class="mt-0.5 block text-[12px] text-ink-3">{{ n.meta }} · {{ formatRelativeTime(n.at, contest.calibratedNowMs) }}</span>
          </span>
        </button>
      </template>

      <template v-else>
        <div v-if="ticketError && !tickets.length" class="m-card m-empty">
          工单加载失败。<div class="mt-3"><button type="button" class="btn btn-sm" @click="loadTickets">重新加载</button></div>
        </div>
        <div v-else-if="!activeTickets.length" class="m-card m-empty">暂无待处理求助</div>
        <div v-for="tk in activeTickets" :key="tk.id" class="m-card">
          <div class="row-between">
            <span class="flex items-center gap-2">
              <b class="num text-[17px] text-ink-1">{{ tk.seat_code || '现场' }}</b>
              <span class="tag tag-info">{{ TICKET_CATEGORY_LABELS[tk.category] || '现场求助' }}</span>
            </span>
            <span class="text-[12px] text-ink-3">{{ formatRelativeTime(tk.created_at, contest.calibratedNowMs) }}</span>
          </div>
          <div class="mt-1 text-[13px] text-ink-3">{{ [tk.team_name, tk.room_name ? `${tk.room_name} 机房` : ''].filter(Boolean).join(' · ') }}</div>
          <div v-if="tk.message" class="mt-2 text-[14px] text-ink-1">{{ tk.message }}</div>
          <div class="row-between mt-3">
            <span class="text-[12px] text-ink-3">{{ TICKET_STATUS_LABELS[tk.status] || tk.status }}<template v-if="tk.assignee"> · {{ tk.assignee }}</template></span>
            <template v-if="canHandle">
              <button v-if="tk.status === 'OPEN'" type="button" class="btn btn-primary btn-sm" :disabled="busyId === tk.id" @click="accept(tk)">
                <UserCheck :size="14" />接单
              </button>
              <button v-else type="button" class="btn btn-sm" :disabled="busyId === tk.id" @click="openResolve(tk)">
                <Check :size="14" />办结
              </button>
            </template>
          </div>
        </div>

        <template v-if="doneTickets.length">
          <div class="m-section-title"><span>最近办结</span></div>
          <div v-for="tk in doneTickets" :key="tk.id" class="m-card">
            <div class="row-between">
              <b class="num text-ink-1">{{ tk.seat_code || '现场' }}</b>
              <span class="tag tag-ok">已办结</span>
            </div>
            <div class="mt-1 text-[13px] text-ink-3">{{ TICKET_CATEGORY_LABELS[tk.category] || '现场求助' }}<template v-if="tk.resolution"> · {{ tk.resolution }}</template></div>
          </div>
        </template>
      </template>
    </div>

    <template v-if="resolving">
      <div class="m-sheet-mask" @click="resolving = null" />
      <div class="m-sheet">
        <div class="grabber" />
        <div class="text-[16px] font-semibold">办结 {{ resolving.seat_code || '' }} 的求助</div>
        <div class="mb-3 text-[13px] text-ink-3">处理结果会记录在工单与操作日志中。</div>
        <div class="mb-2 flex flex-wrap gap-2">
          <button v-for="q in ['已现场解决', '已更换备用机', '已联系技术支持', '选手误操作，已说明']" :key="q" type="button" class="btn btn-sm" @click="resolution = q">{{ q }}</button>
        </div>
        <textarea v-model="resolution" class="m-textarea" rows="2" maxlength="200" placeholder="处理结果" />
        <button type="button" class="btn btn-primary m-btn mt-3" :disabled="!resolution.trim() || busyId === resolving.id" @click="resolve">确认办结</button>
      </div>
    </template>
  </div>
</template>
