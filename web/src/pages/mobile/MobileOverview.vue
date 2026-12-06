<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Clock, Megaphone, Pause, Play } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { STAGE_LABELS, formatNumber } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'

/** 原型 mobile.html ⑧ 赛事主管 · 紧急操作：KPI + 长按 2 秒全场暂停/恢复 + 补时 + 发布广播。 */
const PAUSE_REASONS = ['现场突发情况', '评测系统故障', '网络或供电故障', '题目勘误']

const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()

const ov = ref<any>(null)
const ovError = ref(false)
const m = computed(() => ov.value?.metrics || {})
const fmt = (v?: number) => (v == null || ovError.value ? '—' : formatNumber(v))

const isPaused = computed(() => contest.currentStage === 'PAUSED_LOCKED')
const stageClass = computed(() => (isPaused.value ? 'paused' : contest.currentStage === 'FROZEN' ? 'frozen' : contest.currentStage === 'RUNNING' ? '' : 'prep'))
const canEmergency = computed(() => session.hasPerm('schedule.emergency'))
const canExtend = computed(() => session.hasPerm('schedule.control'))
const canBroadcastAll = computed(() => session.hasPerm('broadcast.send.all'))
const canBroadcast = computed(() => session.hasPerm(['broadcast.send.all', 'broadcast.send.room']))

/* ---------- 长按暂停 / 恢复 ---------- */
const pauseReason = ref('')
const holding = ref(false)
const holdBusy = ref(false)
let holdTimer: ReturnType<typeof setTimeout> | null = null
function holdStart() {
  if (holdBusy.value || holding.value) return
  if (!isPaused.value && !pauseReason.value) {
    toast.warn('请先选择暂停原因')
    return
  }
  holding.value = true
  holdTimer = setTimeout(() => {
    holding.value = false
    holdTimer = null
    toggleStage()
  }, 2000)
}
function holdCancel() {
  if (holdTimer) clearTimeout(holdTimer)
  holdTimer = null
  holding.value = false
}
async function toggleStage() {
  const cid = contest.currentContestId
  if (!cid) return
  holdBusy.value = true
  navigator.vibrate?.([80, 40, 80])
  try {
    if (isPaused.value) {
      await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/stage/resume`, { reason: '赛事主管移动端恢复' })
      toast.ok('比赛已恢复，计时继续')
    } else {
      await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/stage/pause`, { reason: pauseReason.value, message: `比赛暂停：${pauseReason.value}，请等待工作人员通知` })
      toast.warn('全场已暂停')
      pauseReason.value = ''
    }
    await contest.refreshContests()
    loadOverview()
  } catch (err: any) {
    toast.error(err?.message || '操作失败，请检查赛程阶段')
  } finally {
    holdBusy.value = false
  }
}

/* ---------- 补时 ---------- */
const extendMin = ref(5)
const extendRoom = ref('')
const extendReason = ref('')
const extendArmed = ref(false)
const extendBusy = ref(false)
let armTimer: ReturnType<typeof setTimeout> | null = null
async function extend() {
  const cid = contest.currentContestId
  if (!cid || extendBusy.value) return
  if (!extendReason.value.trim()) {
    toast.warn('请填写补时原因')
    return
  }
  if (!extendArmed.value) {
    extendArmed.value = true
    if (armTimer) clearTimeout(armTimer)
    armTimer = setTimeout(() => { extendArmed.value = false }, 4000)
    return
  }
  extendArmed.value = false
  extendBusy.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/stage/extend`, {
      minutes: extendMin.value,
      room_id: extendRoom.value,
      reason: extendReason.value.trim(),
    })
    const scope = extendRoom.value ? `${roomNameOf(extendRoom.value)} 机房` : '全场'
    toast.ok(`${scope}已补时 ${extendMin.value} 分钟`)
    extendReason.value = ''
    await contest.refreshContests()
  } catch (err: any) {
    toast.error(err?.message || '补时失败')
  } finally {
    extendBusy.value = false
  }
}

/* ---------- 广播 ---------- */
const bcText = ref('')
const bcScope = ref<'all' | 'room'>('all')
const bcRoom = ref('')
const bcUrgent = ref(false)
const bcBusy = ref(false)
const scopedRooms = computed(() => contest.rooms.filter((r) => session.allowsRoom(r.id)))
function roomNameOf(id: string) {
  return contest.rooms.find((r) => r.id === id)?.name || id
}
async function sendBroadcast() {
  const cid = contest.currentContestId
  const content = bcText.value.trim()
  if (!cid || !content || bcBusy.value) return
  if (bcScope.value === 'room' && !bcRoom.value) {
    toast.warn('请选择机房')
    return
  }
  bcBusy.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/broadcasts`, {
      room_id: bcScope.value === 'room' ? bcRoom.value : '',
      level: bcUrgent.value ? 'URGENT' : 'INFO',
      title: content.length > 24 ? `${content.slice(0, 24)}…` : content,
      content,
    })
    toast.ok(bcScope.value === 'room' ? `已向 ${roomNameOf(bcRoom.value)} 机房发布广播` : '已发布全场广播')
    bcText.value = ''
  } catch (err: any) {
    toast.error(err?.message || '广播发布失败')
  } finally {
    bcBusy.value = false
  }
}

async function loadOverview() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    ov.value = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/overview`)
    ovError.value = false
  } catch {
    ovError.value = true
  }
}

const offs: Array<() => void> = []
watch(() => contest.currentContestId, loadOverview, { immediate: true })
watch(canBroadcastAll, (v) => { if (!v) bcScope.value = 'room' }, { immediate: true })
onMounted(() => {
  if (!contest.rooms.length) contest.refreshRooms?.()
  offs.push(realtime.on('alert', loadOverview), realtime.on('balloon', loadOverview), realtime.on('device', loadOverview))
})
onBeforeUnmount(() => {
  holdCancel()
  if (armTimer) clearTimeout(armTimer)
  offs.forEach((off) => off())
})
</script>

<template>
  <div>
    <div class="m-header">
      <div class="row-between">
        <h1>赛况</h1>
        <span class="stage-pill" :class="stageClass">{{ STAGE_LABELS[contest.currentStage] || '筹备中' }} <span class="num">{{ contest.countdownText }}</span></span>
      </div>
    </div>

    <div class="m-pad">
      <div class="kpi">
        <div class="m-card"><small>在线考试机</small><b>{{ fmt(m.online_devices) }}<span class="text-[14px] font-normal text-ink-3"> / {{ fmt(m.total_devices) }}</span></b></div>
        <div class="m-card"><small>累计通过</small><b>{{ fmt(m.total_ac) }}</b></div>
        <button type="button" class="m-card block" @click="router.push('/console/alerts')"><span class="block"><small>待处理告警</small><b class="text-danger">{{ fmt(m.open_alerts) }}</b></span></button>
        <div class="m-card"><small>待送气球</small><b class="text-warn">{{ fmt(m.pending_balloons) }}</b></div>
      </div>

      <template v-if="canEmergency">
        <div class="m-section-title"><span>紧急操作</span></div>
        <div class="m-card">
          <div class="font-semibold text-ink-1">{{ isPaused ? '恢复比赛' : '全场暂停比赛' }}</div>
          <div class="mt-1 mb-3 text-[13px] text-ink-3">
            <template v-if="isPaused">考试机解除锁屏，计时继续；暂停时长自动顺延到结束时间。</template>
            <template v-else>{{ m.total_devices ? `${m.total_devices} 台` : '所有' }}考试机立即锁屏，计时暂停。恢复后计时继续。</template>
          </div>
          <div v-if="!isPaused" class="mb-3 flex flex-wrap gap-2">
            <button
              v-for="r in PAUSE_REASONS"
              :key="r"
              type="button"
              class="chip"
              :class="{ on: pauseReason === r }"
              @click="pauseReason = pauseReason === r ? '' : r"
            >{{ r }}</button>
          </div>
          <button
            type="button"
            class="hold-btn"
            :class="{ holding, ok: isPaused }"
            :disabled="holdBusy"
            @mousedown="holdStart"
            @touchstart.prevent="holdStart"
            @mouseup="holdCancel"
            @mouseleave="holdCancel"
            @touchend="holdCancel"
            @touchcancel="holdCancel"
          >
            <span class="fill" />
            <Play v-if="isPaused" :size="20" /><Pause v-else :size="20" />
            <span>{{ holding ? '继续按住…' : isPaused ? '按住 2 秒恢复' : '按住 2 秒暂停' }}</span>
          </button>
        </div>
      </template>

      <template v-if="canExtend">
        <div class="m-card">
          <div class="flex items-center gap-1.5 font-semibold text-ink-1"><Clock :size="16" />补时</div>
          <div class="mt-1 mb-3 text-[13px] text-ink-3">延长比赛结束时间，考试机倒计时同步更新。</div>
          <div class="m-segment">
            <button v-for="n in [5, 10, 15, 30]" :key="n" type="button" :class="{ active: extendMin === n }" @click="extendMin = n">{{ n }} 分钟</button>
          </div>
          <select v-model="extendRoom" class="m-input mt-2" aria-label="补时范围">
            <option value="">全场</option>
            <option v-for="r in scopedRooms" :key="r.id" :value="r.id">{{ r.name }} 机房</option>
          </select>
          <input v-model="extendReason" class="m-input mt-2" maxlength="80" placeholder="补时原因（必填），如：302 机房断电 6 分钟" />
          <button type="button" class="btn m-btn mt-3" :class="extendArmed ? 'btn-danger' : 'btn-primary'" :disabled="extendBusy" @click="extend">
            {{ extendArmed ? `再次点击确认补时 ${extendMin} 分钟` : `补时 ${extendMin} 分钟` }}
          </button>
        </div>
      </template>

      <template v-if="canBroadcast">
        <div class="m-card">
          <div class="font-semibold text-ink-1">发布广播</div>
          <div class="mt-1 mb-3 text-[13px] text-ink-3">推送到考试机弹窗与赛场大屏</div>
          <textarea v-model="bcText" class="m-textarea" rows="3" maxlength="300" placeholder="输入广播内容" />
          <div class="m-segment mt-2">
            <button type="button" :class="{ active: bcScope === 'all' }" :disabled="!canBroadcastAll" @click="bcScope = 'all'">全场</button>
            <button type="button" :class="{ active: bcScope === 'room' }" @click="bcScope = 'room'">指定机房</button>
          </div>
          <select v-if="bcScope === 'room'" v-model="bcRoom" class="m-input mt-2" aria-label="广播机房">
            <option value="" disabled>选择机房</option>
            <option v-for="r in scopedRooms" :key="r.id" :value="r.id">{{ r.name }} 机房</option>
          </select>
          <label class="mt-2 flex items-center gap-2 text-[13px] text-ink-2">
            <input v-model="bcUrgent" type="checkbox" />紧急（考试机强提醒）
          </label>
          <button type="button" class="btn btn-primary m-btn mt-3" :disabled="bcBusy || !bcText.trim()" @click="sendBroadcast">
            <Megaphone :size="18" />发布广播
          </button>
        </div>
      </template>

      <div v-if="!canEmergency && !canExtend && !canBroadcast" class="m-card m-empty">当前账号只能查看赛况，紧急操作需要赛事主管权限。</div>
    </div>
  </div>
</template>

<style scoped>
.stage-pill { display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 10px; border-radius: 12px; font-size: 12px; font-weight: 500; background: var(--ok-bg); color: #067647; white-space: nowrap; }
.stage-pill::before { content: ""; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.stage-pill.frozen { background: var(--frozen-bg); color: #026aa2; }
.stage-pill.prep { background: var(--gray-100); color: var(--text-2); }
.stage-pill.paused { background: var(--danger-bg); color: #b42318; }
.chip { height: 30px; padding: 0 12px; border-radius: 15px; border: 1px solid var(--border-strong); background: #fff; font-size: 13px; color: var(--text-2); cursor: pointer; }
.chip.on { border-color: var(--danger); background: var(--danger-bg); color: #b42318; font-weight: 500; }
</style>
