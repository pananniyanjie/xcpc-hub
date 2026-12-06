<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowLeft, Video } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { useTerms } from '@/app/i18n/useTerms'
import { STAGE_LABELS } from '@/app/i18n/enums'
import NvrPlayer from '@/components/NvrPlayer.vue'

/** 原型 mobile.html ⑨ 我指导的队伍 + ⑩ 查看画面（主办方开启时）。数据来自 /views/coach/{cid}/mine。 */
interface CoachTeam {
  team_id: string
  team_name: string
  org_name?: string
  members?: string[]
  seat_code?: string
  room_name?: string
  photo_url?: string
  checkin_stage?: string
  rank?: number
  is_frozen?: boolean
  score?: { num_solved?: number; total_time?: number }
  live_open: boolean
  live_period?: string
  live_delay_sec?: number
}

const CHECKIN_STEPS = ['ARRIVAL_CHECKIN', 'IDENTITY_VERIFY', 'NOTICE_READING', 'COUNTDOWN_LOCKED', 'RUNNING']
const AFTER_START = new Set(['RUNNING', 'FROZEN', 'PAUSED_LOCKED', 'ENDED_LOCKED', 'THAWED'])
const PERIOD_CN: Record<string, string> = { running: '比赛进行中', all: '赛前至赛后', before_freeze: '封榜前', after_freeze: '封榜后' }

const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const { terms, isIndividual } = useTerms()

const teams = ref<CoachTeam[]>([])
const isFrozen = ref(false)
const liveEnabled = ref(false)
const liveOpen = ref(false)
const loadState = ref<'loading' | 'ready' | 'error'>('loading')
const watching = ref<CoachTeam | null>(null)

const orgLabel = computed(() => {
  const names = [...new Set(teams.value.map((t) => t.org_name).filter(Boolean))]
  return names.length === 1 ? names[0] : names.length ? `${names.length} 所院校` : ''
})
const checkedAll = computed(() => teams.value.length > 0 && teams.value.every((t) => stepOf(t) >= CHECKIN_STEPS.length - 1))
const subText = computed(() => {
  if (!teams.value.length) return ''
  const parts = [terms.value.entryCount(teams.value.length)]
  parts.push(checkedAll.value ? '全部已检录' : `已检录 ${teams.value.filter((t) => stepOf(t) >= CHECKIN_STEPS.length - 1).length}`)
  if (isFrozen.value) parts.push('榜单已封榜，排名为封榜时数据')
  return parts.join(' · ')
})

function stepOf(t: CoachTeam) {
  const st = t.checkin_stage || ''
  if (AFTER_START.has(st)) return CHECKIN_STEPS.length
  const i = CHECKIN_STEPS.indexOf(st)
  return i < 0 ? 0 : i + 1
}
function checkinText(t: CoachTeam) {
  const n = stepOf(t)
  if (n >= CHECKIN_STEPS.length - 1) return { text: '已完成', cls: 'text-ok' }
  if (n === 0) return { text: '未开始', cls: 'text-ink-3' }
  return { text: STAGE_LABELS[t.checkin_stage || ''] || '进行中', cls: 'text-brand-500' }
}
function watermark() {
  const d = new Date(contest.calibratedNowMs)
  return `${session.displayName} ${d.toLocaleTimeString('zh-CN', { hour12: false, hour: '2-digit', minute: '2-digit' })}`
}

async function load() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<any>(`/api/v1/views/coach/${encodeURIComponent(cid)}/mine`)
    if (cid !== contest.currentContestId) return
    teams.value = (Array.isArray(res?.teams) ? res.teams : []).sort((a: CoachTeam, b: CoachTeam) => (a.rank || 1e9) - (b.rank || 1e9))
    isFrozen.value = Boolean(res?.is_frozen)
    liveEnabled.value = Boolean(res?.coach_live_enabled)
    liveOpen.value = Boolean(res?.coach_live_enabled && res?.coach_live_open)
    loadState.value = 'ready'
    if (watching.value) {
      const cur = teams.value.find((t) => t.team_id === watching.value?.team_id)
      watching.value = cur && cur.live_open ? cur : null
    }
  } catch {
    if (cid !== contest.currentContestId) return
    loadState.value = 'error'
  }
}

const offs: Array<() => void> = []
watch(() => [contest.currentContestId, contest.currentStage], load, { immediate: true })
onMounted(() => {
  offs.push(realtime.on('screen', load))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
</script>

<template>
  <div>
    <div class="m-header">
      <div class="row-between">
        <h1>{{ terms.coachScope }}</h1>
        <span v-if="orgLabel" class="scope">{{ orgLabel }}</span>
      </div>
      <div v-if="subText" class="sub">{{ subText }}</div>
    </div>

    <div class="m-pad">
      <div v-if="!teams.length" class="m-card m-empty">
        <template v-if="loadState === 'loading'">正在加载…</template>
        <template v-else-if="loadState === 'error'">
          名单加载失败。<div class="mt-3"><button type="button" class="btn btn-sm" @click="load">重新加载</button></div>
        </template>
        <template v-else>暂无指导{{ terms.entry }}，请联系组委会关联参赛信息。</template>
      </div>

      <div v-for="t in teams" :key="t.team_id" class="m-card">
        <div class="flex items-center gap-3">
          <div class="rank">{{ t.rank || '—' }}</div>
          <div class="grow">
            <div class="truncate font-semibold text-ink-1">{{ t.team_name }}</div>
            <div class="truncate text-[12px] text-ink-3">
              <template v-if="!isIndividual">{{ (t.members || []).join('、') || `${terms.members}未登记` }} · </template><span class="num">{{ t.seat_code || '未排座' }}</span>
            </div>
          </div>
          <div class="shrink-0 text-right">
            <b class="num text-[20px] text-ink-1">{{ t.score?.num_solved ?? 0 }}</b>
            <div class="text-[11px] text-ink-3">题 · {{ t.score?.total_time ?? 0 }} 分钟</div>
          </div>
        </div>

        <img v-if="t.photo_url" :src="t.photo_url" alt="现场照" class="photo-strip mt-3" />

        <div class="row-between mt-3 text-[12px]">
          <span class="text-ink-3">检录</span>
          <span :class="checkinText(t).cls">{{ checkinText(t).text }}</span>
        </div>
        <div class="steps mt-2">
          <i v-for="(s, i) in CHECKIN_STEPS" :key="s" :class="{ on: i < stepOf(t) }" :title="STAGE_LABELS[s]" />
        </div>

        <button v-if="t.live_open" type="button" class="btn mt-3 w-full justify-center" @click="watching = t">
          <Video :size="16" />查看画面
        </button>
        <div v-else-if="!t.photo_url" class="mt-2 text-[12px] text-ink-3">现场照待摄影组上传</div>
      </div>

      <div v-if="teams.length && !liveOpen" class="mt-1 text-center text-[12px] text-ink-3">
        {{ liveEnabled ? '当前不在画面开放时段' : '主办方未开启教练查看画面' }}
      </div>
    </div>

    <!-- ⑩ 查看画面 -->
    <div v-if="watching" class="live-overlay">
      <div class="row-between px-4 pt-3 pb-3">
        <button type="button" class="flex items-center gap-1.5 border-0 bg-transparent p-0 text-[#e4e7ec]" @click="watching = null">
          <ArrowLeft :size="20" /><b>{{ watching.team_name }}</b>
        </button>
        <span class="num text-[13px] text-[#98a2b3]">{{ watching.seat_code }}</span>
      </div>
      <div class="relative">
        <NvrPlayer :contest-id="contest.currentContestId" :seat-id="watching.team_id" :team-name="watching.team_name" compact />
        <span v-if="watching.live_delay_sec" class="delay">延迟 {{ Math.round(watching.live_delay_sec / 60) || 1 }} 分钟</span>
        <div class="wm">{{ watermark() }}<br />{{ watermark() }}</div>
      </div>
      <div class="px-4 pt-3 text-[13px] leading-[1.8] text-[#98a2b3]">
        <div class="row-between"><span>排名</span><span class="num text-[#e4e7ec]">#{{ watching.rank || '—' }} · {{ watching.score?.num_solved ?? 0 }} 题</span></div>
        <div class="row-between"><span>开放时段</span><span class="text-[#e4e7ec]">{{ PERIOD_CN[watching.live_period || ''] || watching.live_period }}</span></div>
        <div class="mt-3.5 rounded-[10px] bg-[#101828] px-3 py-2.5 text-[12px]">画面查看由主办方开启，仅限本人指导的{{ terms.entry }}。查看记录会留存在操作日志中。</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rank { font-family: var(--font-num); font-size: 26px; font-weight: 700; min-width: 32px; color: var(--text-1); }
.steps { display: flex; gap: 3px; }
.steps i { flex: 1; height: 4px; border-radius: 2px; background: var(--gray-200); }
.steps i.on { background: var(--ok); }
.photo-strip { display: block; width: 100%; height: 90px; border-radius: 10px; object-fit: cover; }
.live-overlay { position: fixed; inset: 0; z-index: 50; background: #0b1220; color: #e4e7ec; max-width: 540px; margin: 0 auto; overflow-y: auto; }
.delay { position: absolute; left: 10px; bottom: 10px; display: inline-flex; align-items: center; padding: 1px 7px; border-radius: 4px; background: rgba(247,144,9,.9); color: #fff; font-size: 11px; font-weight: 600; z-index: 2; }
.wm { position: absolute; inset: 0; display: grid; place-items: center; pointer-events: none; transform: rotate(-18deg); color: rgba(255,255,255,.13); font-size: 18px; font-weight: 600; letter-spacing: .1em; text-align: center; line-height: 2.4; z-index: 2; }
</style>
