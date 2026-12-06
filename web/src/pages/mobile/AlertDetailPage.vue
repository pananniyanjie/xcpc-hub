<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, ChevronLeft, Eye, Flag, RotateCcw, Video } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { ALERT_SEVERITY_LABELS, ALERT_STATUS_LABELS, formatDurationClock } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import NvrPlayer from '@/components/NvrPlayer.vue'

/** 原型 mobile.html ⑦ 告警推送 · 一线初判：监考员在手机上查看证据、标记关注或上报裁判；终判在控制台。 */
const route = useRoute()
const router = useRouter()
const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()

const alert = ref<any | null>(null)
const loadError = ref('')
const seatId = ref('')
const showVideo = ref(false)
const busy = ref(false)
const ignoreOpen = ref(false)
const ignoreWhy = ref('')
let offWs: (() => void) | null = null

const aid = computed(() => String(route.params.id || ''))
const isHigh = computed(() => ['CRITICAL', 'HIGH'].includes(alert.value?.severity))
const canTriage = computed(() => session.hasPerm('alert.triage'))
const isOpen = computed(() => alert.value?.status === 'OPEN')

const contestClock = computed(() => {
  const start = Date.parse(contest.currentContest?.start_time || '')
  const at = Date.parse(alert.value?.created_at || '')
  if (!start || !at || at < start) return ''
  return formatDurationClock(Math.floor((at - start) / 1000))
})
const wallClock = computed(() => {
  const d = new Date(alert.value?.created_at || '')
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString('zh-CN', { hour12: false })
})
const detailText = computed(() => {
  const d = alert.value?.detail
  if (!d || typeof d !== 'object') return ''
  const parts = [d.domain || d.url || d.host, d.process || d.process_name, d.message || d.reason].filter(Boolean)
  return parts.join(' · ')
})

async function load() {
  const cid = contest.currentContestId
  if (!cid || !aid.value) return
  try {
    const res = await api.get<{ alerts: any[] }>(`/api/v1/contests/${encodeURIComponent(cid)}/proctor/alerts/board`)
    const hit = (res?.alerts || []).find((a) => a.id === aid.value)
    if (!hit) {
      loadError.value = '告警不存在，或不在你负责的机房范围内'
      return
    }
    alert.value = hit
    loadError.value = ''
    if (!seatId.value && hit.seat_code && session.hasPerm('proctor.wall')) {
      api.get<{ seats: any[] }>(`/api/v1/contests/${encodeURIComponent(cid)}/seat-states`)
        .then((r) => { seatId.value = (r?.seats || []).find((s) => s.seat_code === hit.seat_code)?.seat_id || '' })
        .catch(() => {})
    }
  } catch (err: any) {
    loadError.value = err?.message || '加载失败'
  }
}

async function triage(action: 'watch' | 'dismiss', note = '', ignoreReason = '') {
  if (busy.value || !alert.value) return
  busy.value = true
  const cid = encodeURIComponent(contest.currentContestId)
  const id = encodeURIComponent(aid.value)
  try {
    await api.post(`/api/v1/contests/${cid}/proctor/alerts/${id}/triage`, { action, note, ignore_reason: ignoreReason })
    const label = action === 'dismiss' ? '已忽略该告警' : note ? '已上报纪律裁判' : '已标记关注'
    toast.ok(label, async () => {
      try {
        await api.post(`/api/v1/contests/${cid}/proctor/alerts/${id}/undo`, {})
        toast.info('已撤回')
      } catch (e: any) {
        toast.error(e?.message || '撤回失败')
      }
      load()
    })
    ignoreOpen.value = false
    await load()
  } catch (err: any) {
    toast.error(err?.message || '操作失败')
  } finally {
    busy.value = false
  }
}

async function undo() {
  if (busy.value) return
  busy.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/proctor/alerts/${encodeURIComponent(aid.value)}/undo`, {})
    toast.info('已撤回初判')
    await load()
  } catch (err: any) {
    toast.error(err?.message || '撤回失败')
  } finally {
    busy.value = false
  }
}

watch([aid, () => contest.currentContestId], load, { immediate: true })
onMounted(() => {
  offWs = realtime.on('alert', load)
})
onBeforeUnmount(() => offWs?.())
</script>

<template>
  <div>
    <div class="m-header">
      <button type="button" class="m-back" @click="router.back()"><ChevronLeft :size="20" />告警详情</button>
    </div>

    <div class="m-pad">
      <div v-if="loadError" class="m-card m-empty">{{ loadError }}</div>
      <div v-else-if="!alert" class="m-card m-empty">正在加载…</div>

      <template v-else>
        <div class="m-card head-card" :class="isHigh ? 'hi' : 'mid'">
          <div class="row-between">
            <span class="tag" :class="isHigh ? 'tag-solid-danger' : 'tag-warn'">
              <AlertTriangle :size="12" />{{ ALERT_SEVERITY_LABELS[alert.severity] || alert.severity }}
            </span>
            <span class="num text-[12px] text-ink-3">{{ wallClock }}<template v-if="contestClock"> · 比赛时间 {{ contestClock }}</template></span>
          </div>
          <div class="mt-2.5 text-[17px] font-semibold text-ink-1">{{ alert.title }}</div>
          <div class="mt-0.5 text-[13px] text-ink-3">
            {{ detailText || '考试端上报' }}<template v-if="alert.hit_count > 1">，本场已发生 {{ alert.hit_count }} 次</template>
          </div>
          <dl class="desc-list mt-3 text-[13px] grid-cols-[64px_1fr]!">
            <dt>机位</dt><dd class="num">{{ alert.seat_code || '—' }}<template v-if="alert.room_name"> · {{ alert.room_name }} 机房</template></dd>
            <dt>{{ terms.entry }}</dt><dd>{{ alert.team_name || '—' }}<template v-if="alert.org_name"> · {{ alert.org_name }}</template></dd>
            <dt>状态</dt><dd>{{ ALERT_STATUS_LABELS[alert.status] || alert.status }}</dd>
            <dt>处理人</dt><dd>{{ alert.handled_by || '待认领' }}</dd>
            <template v-if="alert.triage_note"><dt>初判</dt><dd>{{ alert.triage_note }}</dd></template>
            <template v-if="alert.verdict_action"><dt>裁定</dt><dd>{{ alert.verdict_reason || alert.verdict_action }}</dd></template>
          </dl>
        </div>

        <div class="m-section-title"><span>证据截图</span><span>拦截时自动截取</span></div>
        <a v-if="alert.screenshot_url" :href="alert.screenshot_url" target="_blank" rel="noopener" class="evidence">
          <img :src="alert.screenshot_url" alt="证据截图" />
          <span class="ts">{{ wallClock }}</span>
        </a>
        <div v-else class="m-card m-empty">该告警没有附带截图</div>

        <div v-if="showVideo && seatId" class="mt-3 overflow-hidden rounded-xl">
          <NvrPlayer :contest-id="contest.currentContestId" :seat-id="seatId" :team-name="alert.team_name" compact :initial-at="alert.created_at" />
        </div>
        <button
          type="button"
          class="btn btn-primary m-btn mt-4"
          :disabled="!seatId"
          :title="seatId ? '' : '需要机位墙权限，且告警已关联机位'"
          @click="showVideo = !showVideo"
        ><Video :size="18" />{{ showVideo ? '收起画面' : '查看实时画面' }}</button>

        <template v-if="canTriage">
          <div v-if="isOpen" class="mt-2 flex gap-2">
            <button type="button" class="btn m-btn grow" :disabled="busy" @click="triage('watch')"><Eye :size="18" />标记关注</button>
            <button type="button" class="btn m-btn btn-danger-ghost grow" :disabled="busy" @click="triage('watch', '现场初判：提请纪律裁判裁定')"><Flag :size="18" />上报裁判</button>
          </div>
          <button v-if="isOpen && !ignoreOpen" type="button" class="btn btn-text mt-2 w-full justify-center" @click="ignoreOpen = true">误报？忽略此告警</button>
          <div v-if="isOpen && ignoreOpen" class="m-card mt-2">
            <input v-model="ignoreWhy" class="m-input" maxlength="80" placeholder="忽略原因，如：老师允许访问的题面镜像" />
            <div class="mt-2 flex gap-2">
              <button type="button" class="btn grow" @click="ignoreOpen = false">取消</button>
              <button type="button" class="btn btn-primary grow" :disabled="busy || !ignoreWhy.trim()" @click="triage('dismiss', '', ignoreWhy.trim())">确认忽略</button>
            </div>
          </div>
          <button
            v-if="alert.status === 'ACKNOWLEDGED' || alert.status === 'DISMISSED'"
            type="button"
            class="btn m-btn mt-2"
            :disabled="busy"
            @click="undo"
          ><RotateCcw :size="18" />撤回初判</button>
        </template>
        <div class="mt-3 text-center text-[12px] text-ink-3">确认违规由纪律裁判在控制台裁定</div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.head-card.hi { border: 1.5px solid var(--danger-border); }
.head-card.mid { border: 1.5px solid var(--warn-border); }
.evidence { display: block; height: 180px; border-radius: 10px; background: #0f172a; position: relative; overflow: hidden; }
.evidence img { width: 100%; height: 100%; object-fit: contain; }
.evidence .ts { position: absolute; right: 8px; bottom: 6px; font-size: 10px; color: #fff; font-family: var(--font-num); background: rgba(0,0,0,.5); padding: 1px 6px; border-radius: 4px; }
</style>
