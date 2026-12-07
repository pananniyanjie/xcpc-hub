<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Ban, Check, ChevronLeft, MapPin, Printer, RotateCcw, Star } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import BalloonDot from '@/components/BalloonDot.vue'
import HoldButton from '@/components/HoldButton.vue'

/** 原型 mobile.html ③ 扫码后 · 定位并送达。数据来自 /balloons/{id}/locate（任务详情 + 机房座位布局）。 */
const LATE_MIN = 8

const route = useRoute()
const router = useRouter()
const contest = useContestStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const FAIL_REASONS = computed(() => [`${terms.value.entry}不在机位`, `机位号与${terms.value.entry}不符`, '气球破损或颜色不对', '现场无法进入'])

interface Seat { code: string; row: number; col: number }
interface LocateResp {
  room_id: string
  room_name: string
  seat_code: string
  has_layout: boolean
  seats: Seat[]
  target: Seat | null
  task: any
}

const id = computed(() => String(route.params.id || ''))
const data = ref<LocateResp | null>(null)
const loadError = ref('')
const busy = ref(false)
const failSheet = ref(false)
const failPick = ref('')
const failOther = ref('')
let offWs: (() => void) | null = null

const task = computed(() => data.value?.task || null)
const isDelivered = computed(() => task.value?.status === 'DELIVERED')
const takenByOther = computed(() => task.value?.status === 'CLAIMED' && task.value?.rider_id && task.value.rider_id !== session.displayName)
const canDeliver = computed(() => session.hasPerm('balloon.deliver'))
const waitMin = computed(() => {
  const t = Date.parse(task.value?.created_at || '')
  return t ? Math.max(0, Math.floor((contest.calibratedNowMs - t) / 60000)) : 0
})

/** 小地图：按 row/col 摆放；行列数取实际最大值 */
const grid = computed(() => {
  const seats = data.value?.seats || []
  if (!data.value?.has_layout || !seats.length) return null
  const rows = Math.max(...seats.map((s) => s.row)) + 1
  const cols = Math.max(...seats.map((s) => s.col)) + 1
  if (cols > 24 || rows > 30) return null
  const cells: Array<{ key: string; seat?: Seat }> = []
  const at = new Map(seats.map((s) => [`${s.row}_${s.col}`, s]))
  for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) cells.push({ key: `${r}_${c}`, seat: at.get(`${r}_${c}`) })
  return { rows, cols, cells }
})
const routeText = computed(() => {
  const t = data.value?.target
  if (!t || !grid.value) return ''
  const fromRight = grid.value.cols - t.col
  return `第 ${t.row + 1} 排，左数第 ${t.col + 1} 位（右数第 ${fromRight} 位）`
})

async function load() {
  if (!id.value) return
  try {
    data.value = await api.get<LocateResp>(`/api/v1/balloons/${encodeURIComponent(id.value)}/locate`)
    loadError.value = ''
  } catch (err: any) {
    loadError.value = err?.status === 404 ? '气球任务不存在或已被删除' : err?.message || '加载失败，请重试'
  }
}

async function deliver() {
  if (!task.value || busy.value) return
  busy.value = true
  navigator.vibrate?.(60)
  const path = `/api/v1/balloons/${encodeURIComponent(id.value)}/delivered`
  const seat = task.value.seat_code || ''
  try {
    await api.post(path, {})
    toast.ok(`已送达 ${seat}`, async () => {
      try {
        await api.post(`/api/v1/balloons/${encodeURIComponent(id.value)}/undeliver`, {})
        toast.info('已撤销送达')
      } catch (e: any) {
        toast.error(e?.message || '撤销失败')
      }
      load()
    })
    await load()
  } catch (err: any) {
    if (err?.status === 0 || !navigator.onLine) {
      notify.enqueueOfflineAction({ label: seat ? `${seat} 气球送达` : '气球送达', method: 'POST', path, body: {} })
      toast.warn('网络不可用，已记录送达，联网后自动同步')
      router.back()
    } else {
      toast.error(err?.message || '送达确认失败，请重试')
    }
  } finally {
    busy.value = false
  }
}

async function undeliver() {
  if (busy.value) return
  busy.value = true
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(id.value)}/undeliver`, {})
    toast.info('已撤销送达')
    await load()
  } catch (err: any) {
    toast.error(err?.message || '撤销失败')
  } finally {
    busy.value = false
  }
}

async function reprint() {
  if (busy.value) return
  busy.value = true
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(id.value)}/reprint`, {})
    toast.ok('已发送重打请求到打印站')
    await load()
  } catch (err: any) {
    toast.error(err?.message || '重打失败')
  } finally {
    busy.value = false
  }
}

function openFail() {
  failPick.value = ''
  failOther.value = ''
  failSheet.value = true
}
async function submitFail() {
  const reason = failPick.value === '其他' ? failOther.value.trim() : failPick.value
  if (!reason || busy.value) return
  busy.value = true
  try {
    await api.post(`/api/v1/balloons/${encodeURIComponent(id.value)}/fail`, { reason })
    failSheet.value = false
    toast.warn('已上报无法送达，任务退回待领取')
    router.back()
  } catch (err: any) {
    toast.error(err?.message || '上报失败')
  } finally {
    busy.value = false
  }
}

watch(id, load, { immediate: true })
onMounted(() => {
  offWs = realtime.on('balloon', load)
})
onBeforeUnmount(() => offWs?.())
</script>

<template>
  <div>
    <div class="m-header">
      <button type="button" class="m-back" @click="router.back()"><ChevronLeft :size="20" />送达定位</button>
    </div>

    <div class="m-pad">
      <div v-if="loadError" class="m-card m-empty">
        {{ loadError }}
        <div class="mt-3"><button type="button" class="btn btn-sm" @click="load">重新加载</button></div>
      </div>
      <div v-else-if="!task" class="m-card m-empty">正在加载…</div>

      <template v-else>
        <div class="m-card">
          <div class="flex items-center gap-3">
            <BalloonDot :label="task.problem_label || task.problem_id || '?'" :color="task.rgb" :size="40" />
            <div class="grow">
              <div class="text-[12px] text-ink-3">
                {{ task.problem_label }} 题{{ task.color_name ? ` · ${task.color_name}气球` : '' }}
                <span v-if="task.is_first_blood" class="fb ml-1"><Star :size="11" />一血</span>
              </div>
              <div class="big-seat">{{ task.seat_code || '待排座' }}</div>
            </div>
            <span v-if="isDelivered" class="tag tag-ok">已送达</span>
            <span v-else class="tag" :class="waitMin >= LATE_MIN ? 'tag-warn' : 'tag-info'">
              {{ waitMin < 1 ? '刚刚出票' : `等待 ${waitMin} 分钟` }}
            </span>
          </div>
          <div class="mt-3 text-[15px] font-medium text-ink-1">{{ task.team_name || '—' }}</div>
          <div class="text-[13px] text-ink-3">
            {{ [task.organization, data?.room_name ? `${data.room_name} 机房` : ''].filter(Boolean).join(' · ') || '—' }}
          </div>
          <div v-if="takenByOther && !isDelivered" class="alert alert-warn mt-3">{{ task.rider_id }} 已领取该任务，送达前请先确认。</div>
          <div v-if="task.fail_reason && !isDelivered" class="alert alert-danger mt-3">上次未送达：{{ task.fail_reason }}</div>
          <div v-if="isDelivered" class="mt-2 text-[12px] text-ink-3">送达人 {{ task.rider_id || '—' }}</div>
        </div>

        <div class="m-card">
          <div v-if="grid" class="mini-map">
            <div class="front">第 1 排</div>
            <div class="mini-grid" :style="{ gridTemplateColumns: `repeat(${grid.cols}, 1fr)` }">
              <i
                v-for="c in grid.cells"
                :key="c.key"
                :class="{ void: !c.seat, me: c.seat && c.seat.code === data?.seat_code }"
                :title="c.seat?.code"
              />
            </div>
          </div>
          <div class="route" :class="{ 'mt-3': grid }">
            <MapPin :size="18" class="mt-0.5 shrink-0" />
            <span v-if="routeText">{{ data?.room_name ? `${data.room_name} 机房，` : '' }}{{ routeText }}</span>
            <span v-else>该机房未配置机位布局，请按桌签 <b class="num">{{ task.seat_code || '—' }}</b> 寻找</span>
          </div>
        </div>

        <template v-if="canDeliver">
          <HoldButton v-if="!isDelivered" class="btn btn-primary m-btn m-btn-xl" :disabled="busy" @confirm="deliver">
            <Check :size="20" />长按确认送达
          </HoldButton>
          <button v-else type="button" class="btn m-btn" :disabled="busy" @click="undeliver">
            <RotateCcw :size="18" />误点了？撤销送达
          </button>
          <div v-if="!isDelivered" class="mt-3 flex gap-2">
            <button type="button" class="btn m-btn grow" :disabled="busy" @click="reprint"><Printer :size="18" />小票重打</button>
            <button type="button" class="btn m-btn btn-danger-ghost grow" :disabled="busy" @click="openFail"><Ban :size="18" />无法送达</button>
          </div>
        </template>
        <div v-else class="m-card m-empty">你没有派送权限，仅可查看。</div>
      </template>
    </div>

    <template v-if="failSheet">
      <div class="m-sheet-mask" @click="failSheet = false" />
      <div class="m-sheet">
        <div class="grabber" />
        <div class="text-[16px] font-semibold">无法送达的原因</div>
        <div class="mb-3 text-[13px] text-ink-3">任务将退回待领取，气球协调员会看到原因。</div>
        <button
          v-for="r in [...FAIL_REASONS, '其他']"
          :key="r"
          type="button"
          class="reason"
          :class="{ on: failPick === r }"
          @click="failPick = r"
        >{{ r }}</button>
        <textarea v-if="failPick === '其他'" v-model="failOther" class="m-textarea mt-2" rows="2" maxlength="100" placeholder="请简要说明" />
        <button
          type="button"
          class="btn btn-danger m-btn mt-3"
          :disabled="busy || !failPick || (failPick === '其他' && !failOther.trim())"
          @click="submitFail"
        >上报无法送达</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.big-seat { font-family: var(--font-num); font-size: 34px; font-weight: 700; line-height: 1.1; color: var(--text-1); }
.mini-map { background: var(--bg-subtle); border: 1px solid var(--border); border-radius: 12px; padding: 12px; }
.mini-map .front { height: 14px; margin: 0 40px 10px; background: var(--gray-200); border-radius: 4px; font-size: 9px; color: var(--text-3); text-align: center; line-height: 14px; }
.mini-grid { display: grid; gap: 4px; }
.mini-grid i { height: 16px; border-radius: 3px; background: #fff; border: 1px solid var(--gray-300); }
.mini-grid i.void { background: transparent; border-color: transparent; }
.mini-grid i.me { background: var(--brand-500); border-color: var(--brand-500); animation: ping 1.4s infinite; }
@keyframes ping { 0% { box-shadow: 0 0 0 0 rgba(51,112,255,.6); } 100% { box-shadow: 0 0 0 10px rgba(51,112,255,0); } }
.route { display: flex; gap: 10px; align-items: flex-start; background: var(--brand-50); color: var(--brand-700); border-radius: 10px; padding: 10px 12px; font-size: 14px; }
.reason { display: block; width: 100%; text-align: left; border: 1px solid var(--border); background: #fff; border-radius: 10px; padding: 12px; margin-bottom: 8px; font-size: 15px; color: var(--text-1); cursor: pointer; }
.reason.on { border-color: var(--danger); background: var(--danger-bg); color: #b42318; }
</style>
