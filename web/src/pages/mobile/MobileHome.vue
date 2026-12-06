<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Activity, Camera, ChevronRight, GraduationCap, Monitor, ShieldCheck, ArrowLeftRight } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { STAGE_LABELS, formatDurationClock, formatRelativeTime } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'

/** 原型 mobile.html ① 工作台：比赛时钟 + 我的工作（按角色）+ 最新消息。所有数字来自后端。 */
const router = useRouter()
const session = useSessionStore()
const contest = useContestStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()
const { terms, isIndividual } = useTerms()

const balloons = ref<any[] | null>(null)
const photos = ref<any[] | null>(null)
const seatCounts = ref<Record<string, number> | null>(null)
const openAlerts = ref<number | null>(null)
const coachTeams = ref<number | null>(null)
const broadcasts = ref<any[]>([])

const roomNames = computed(() => (session.profile?.room_scopes || [])
  .map((id) => contest.rooms.find((room) => room.id === id)?.name || id)
  .filter(Boolean))
const scopeText = computed(() => roomNames.value.length ? `${roomNames.value.join('、')} 机房` : '全部机房')

const stage = computed(() => contest.currentStage)
const stageTone = computed(() => {
  if (stage.value === 'RUNNING') return 'ok'
  if (stage.value === 'FROZEN') return 'info'
  if (stage.value === 'PAUSED_LOCKED') return 'danger'
  return ''
})
const clockLabel = computed(() => (contest.isBeforeStart ? '距离开赛' : '比赛剩余'))
const freezeText = computed(() => {
  const s = contest.freezeRemainingSeconds
  return s == null ? '' : formatDurationClock(s)
})

const pendingBalloons = computed(() => (balloons.value || []).filter((b) => b.status !== 'DELIVERED').length)
const deliveredBalloons = computed(() => (balloons.value || []).filter((b) => b.status === 'DELIVERED').length)
const photoTotal = computed(() => (photos.value || []).length)
const photoDone = computed(() => (photos.value || []).filter((p) => p.has_photo).length)

interface WorkCard { key: string; path: string; title: string; sub: string; big: string; bigLabel: string; tone: string; icon?: any; emoji?: string }
const workCards = computed<WorkCard[]>(() => {
  const list: WorkCard[] = []
  if (session.hasPerm(['balloon.deliver', 'balloon.view'])) {
    list.push({
      key: 'balloon', path: '/m/runner', title: '气球派送', tone: 'orange', emoji: '🎈',
      sub: `${scopeText.value} · 已送达 ${balloons.value ? deliveredBalloons.value : '—'}`,
      big: balloons.value ? String(pendingBalloons.value) : '—', bigLabel: '待送',
    })
  }
  if (session.hasPerm('photo.upload')) {
    list.push({
      key: 'photo', path: '/m/photo', title: '拍摄清单', tone: 'purple', icon: Camera,
      sub: photos.value ? `已排座${terms.value.entry} · 已拍 ${photoDone.value} / ${photoTotal.value}` : `已排座${terms.value.entry}`,
      big: photos.value ? String(photoTotal.value - photoDone.value) : '—', bigLabel: '待拍',
    })
  }
  if (session.hasPerm('proctor.wall')) {
    const c = seatCounts.value
    list.push({
      key: 'proctor', path: '/m/proctor', title: '我的机房', tone: 'red', icon: ShieldCheck,
      sub: c ? `${scopeText.value} · 关注 ${c.warn || 0} · 离线 ${c.offline || 0}` : scopeText.value,
      big: c ? String(c.danger || 0) : '—', bigLabel: '高危',
    })
  }
  if (session.hasPerm('seat.swap')) {
    list.push({
      key: 'seat-swap', path: '/m/seat-swap', title: '换座 / 绑定机位', tone: 'purple', icon: ArrowLeftRight,
      sub: '搜索选手与机位，可扫桌签', big: '⇄', bigLabel: '赛中特殊情况',
    })
  }
  if (session.hasPerm('overview.view')) {
    list.push({
      key: 'overview', path: '/m/overview', title: '赛况与应急', tone: 'blue', icon: Activity,
      sub: '暂停、补时与广播',
      big: openAlerts.value == null ? '—' : String(openAlerts.value), bigLabel: '待处理告警',
    })
  }
  if (session.hasPerm('coach.view')) {
    list.push({
      key: 'coach', path: '/m/coach', title: terms.value.coachScope, tone: 'green', icon: GraduationCap,
      sub: '排名、检录与画面',
      big: coachTeams.value == null ? '—' : String(coachTeams.value), bigLabel: `${isIndividual.value ? '名' : terms.value.unitSuffix}${terms.value.entry}`,
    })
  }
  return list
})

/** 最新消息：本赛事广播（全场或本人机房）+ 本机推送的提醒，按时间倒序取 3 条 */
const latest = computed(() => {
  const fromBroadcast = broadcasts.value
    .filter((b) => !b.room_id || session.allowsRoom(b.room_id))
    .map((b) => ({
      id: `b_${b.id}`,
      title: b.title || b.content,
      meta: `${b.room_id ? (contest.rooms.find((r) => r.id === b.room_id)?.name || b.room_id) + ' 机房广播' : '全场广播'} · ${formatRelativeTime(b.created_at, contest.calibratedNowMs)}`,
      tone: b.level === 'URGENT' || b.level === 'CRITICAL' ? 'danger' : b.level === 'WARN' ? 'warn' : 'info',
      at: Date.parse(b.created_at) || 0,
      path: '/m/inbox',
    }))
  const fromNotify = notify.items
    .filter((n) => n.category !== 'broadcast')
    .map((n) => ({
      id: `n_${n.id}`,
      title: n.title,
      meta: `${n.summary || '提醒'} · ${formatRelativeTime(n.createdAt, contest.calibratedNowMs)}`,
      tone: n.severity || 'info',
      at: Date.parse(n.createdAt) || 0,
      path: n.routePath || '/m/inbox',
    }))
  return [...fromBroadcast, ...fromNotify].sort((a, b) => b.at - a.at).slice(0, 3)
})

async function load() {
  const cid = contest.currentContestId
  if (!cid) return
  const enc = encodeURIComponent(cid)
  const jobs: Promise<unknown>[] = []
  if (session.hasPerm(['balloon.deliver', 'balloon.view'])) {
    jobs.push(api.get<any[]>(`/api/v1/contests/${enc}/balloons`).then((r) => { balloons.value = Array.isArray(r) ? r : [] }).catch(() => { balloons.value = null }))
  }
  if (session.hasPerm('photo.upload')) {
    jobs.push(api.get<any[]>(`/api/v1/contests/${enc}/photos/checklist`).then((r) => { photos.value = (Array.isArray(r) ? r : []).filter((p) => p.seat_code) }).catch(() => { photos.value = null }))
  }
  if (session.hasPerm('proctor.wall')) {
    jobs.push(api.get<any>(`/api/v1/contests/${enc}/seat-states`).then((r) => { seatCounts.value = r?.counts || {} }).catch(() => { seatCounts.value = null }))
  }
  if (session.hasPerm('overview.view')) {
    jobs.push(api.get<any>(`/api/v1/contests/${enc}/overview`).then((r) => { openAlerts.value = r?.metrics?.open_alerts ?? null }).catch(() => { openAlerts.value = null }))
  }
  if (session.hasPerm('coach.view')) {
    jobs.push(api.get<any>(`/api/v1/views/coach/${enc}/mine`).then((r) => { coachTeams.value = Array.isArray(r?.teams) ? r.teams.length : 0 }).catch(() => { coachTeams.value = null }))
  }
  jobs.push(api.get<any[]>(`/api/v1/contests/${enc}/broadcasts`).then((r) => { broadcasts.value = Array.isArray(r) ? r : [] }).catch(() => { broadcasts.value = [] }))
  await Promise.all(jobs)
}

const offs: Array<() => void> = []
watch(() => contest.currentContestId, load, { immediate: true })
onMounted(() => {
  if (!contest.rooms.length) contest.refreshRooms?.()
  offs.push(realtime.on('balloon', load), realtime.on('broadcast', load), realtime.on('alert', load))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
</script>

<template>
  <div>
    <div class="m-header">
      <div class="row-between">
        <h1>工作台</h1>
        <button type="button" class="avatar border-0" aria-label="个人中心" @click="router.push('/m/me')">{{ session.displayName.slice(0, 1) }}</button>
      </div>
      <div class="sub">{{ session.displayName }} · {{ session.profile?.role_names?.join('、') || '工作人员' }}</div>
    </div>

    <div class="m-pad">
      <div class="hello">
        <div class="row-between">
          <span class="stage"><i class="sdot" :class="stageTone" />{{ STAGE_LABELS[stage] || '筹备中' }}</span>
          <span class="k truncate">{{ contest.currentContest?.short_name || contest.currentContest?.name || '未选择赛事' }}</span>
        </div>
        <div class="row-between mt-3 items-end">
          <div>
            <div class="k">{{ clockLabel }}</div>
            <div class="v">{{ contest.currentContest?.start_time ? contest.countdownText : '--:--:--' }}</div>
          </div>
          <div v-if="freezeText" class="text-right">
            <div class="k">距离封榜</div>
            <div class="v text-[20px]">{{ freezeText }}</div>
          </div>
        </div>
      </div>

      <div class="m-section-title">
        <span>我的工作</span>
        <button v-if="session.hasPerm('overview.view')" type="button" class="link inline-flex items-center gap-1" @click="router.push('/console/overview')">
          <Monitor :size="13" />打开控制台
        </button>
      </div>
      <div v-if="!workCards.length" class="m-card m-empty">当前账号没有现场任务，可通过底部“扫码”识别现场二维码。</div>
      <button v-for="c in workCards" :key="c.key" type="button" class="m-card role-card" @click="router.push(c.path)">
        <span class="ic" :class="c.tone">
          <component :is="c.icon" v-if="c.icon" :size="22" />
          <span v-else class="text-[20px]">{{ c.emoji }}</span>
        </span>
        <span class="t">
          <b>{{ c.title }}</b>
          <small>{{ c.sub }}</small>
        </span>
        <span class="text-right">
          <span class="big">{{ c.big }}</span>
          <small class="block text-[11px] text-ink-3">{{ c.bigLabel }}</small>
        </span>
        <ChevronRight :size="18" class="text-ink-4" />
      </button>

      <div class="m-section-title">
        <span>最新消息</span>
        <button type="button" class="link" @click="router.push('/m/inbox')">全部</button>
      </div>
      <div v-if="!latest.length" class="m-card m-empty">暂无消息</div>
      <button v-for="m in latest" :key="m.id" type="button" class="m-card gap-2.5" @click="router.push(m.path)">
        <span class="status mt-1.5" :class="m.tone" />
        <span class="grow">
          <span class="block text-[14px] text-ink-1">{{ m.title }}</span>
          <span class="block text-[12px] text-ink-3">{{ m.meta }}</span>
        </span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.hello { background: linear-gradient(135deg, #3370ff, #5b8cff); color: #fff; border-radius: 16px; padding: 16px; }
.hello .k { font-size: 12px; opacity: .85; }
.hello .v { font-family: var(--font-num); font-size: 28px; font-weight: 600; font-variant-numeric: tabular-nums; }
.hello .stage { display: inline-flex; align-items: center; gap: 6px; background: rgba(255,255,255,.18); padding: 3px 10px; border-radius: 12px; font-size: 12px; white-space: nowrap; }
.sdot { width: 7px; height: 7px; border-radius: 50%; background: rgba(255,255,255,.7); }
.sdot.ok { background: #6ce9a6; }
.sdot.info { background: #a5f0fc; }
.sdot.danger { background: #fda29b; }
.role-card { gap: 12px; align-items: center; }
.role-card .ic { width: 44px; height: 44px; border-radius: 12px; display: grid; place-items: center; flex: none; }
.ic.orange { background: #fff4ed; color: #ef6820; }
.ic.purple { background: #f4f3ff; color: #6941c6; }
.ic.red { background: var(--danger-bg); color: var(--danger); }
.ic.blue { background: var(--brand-50); color: var(--brand-500); }
.ic.green { background: var(--ok-bg); color: #067647; }
.role-card .t { flex: 1; min-width: 0; }
.role-card .t b { font-weight: 600; font-size: 15px; color: var(--text-1); }
.role-card .t small { display: block; color: var(--text-3); font-size: 12px; margin-top: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.role-card .big { font-family: var(--font-num); font-size: 22px; font-weight: 600; color: var(--text-1); }
</style>
