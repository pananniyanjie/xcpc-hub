<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import type {
  ProctorAlert,
  HelpdeskTicket,
  RoomItem,
  SeatItem,
} from '@xcpc/shared'
import { CHECKIN_STAGES, formatHMS } from '@xcpc/shared'
import { apiFetch, getEffectiveStaffToken } from '@/shared/api'
import { appState, notify } from '@/shared/store'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'

const selectedRoomId = ref(appState.session?.room_scopes?.[0] || '')
const rooms = ref<RoomItem[]>([])
const seats = ref<SeatItem[]>([])
const alerts = ref<ProctorAlert[]>([])
const tickets = ref<HelpdeskTicket[]>([])
const loading = ref(false)

// Seat inspector & super password verify
const inspectedSeat = ref<SeatItem | null>(null)
const targetCheckinStage = ref('COUNTDOWN_LOCKED')
const superPassInput = ref('')

// Video Forensic Replay Modal
const replayAlert = ref<ProctorAlert | null>(null)
const videoRef = ref<HTMLVideoElement | null>(null)
const timelineDurationSec = ref(300)
const currentTimelineSec = ref(120)
const jumpHudText = ref('')

let pollTimer: number | null = null
let hudTimer: number | null = null

const currentRoom = computed(
  () => rooms.value.find((r) => r.id === selectedRoomId.value) || rooms.value[0] || null
)

const roomSeats = computed(() => {
  const rid = currentRoom.value?.id || selectedRoomId.value
  if (!rid) return seats.value
  return seats.value.filter((s) => s.room_id === rid)
})

const openAlertSeatCodes = computed(() =>
  alerts.value.filter((a) => a.status === 'OPEN').map((a) => a.seat_code)
)

const openTicketsCount = computed(
  () => tickets.value.filter((t) => t.status === 'OPEN').length
)

/**
 * Events on the video timeline for the currently inspected team/seat (red ▼ for CRITICAL, yellow ▼ for HIGH/WARN)
 */
const timelineMarkers = computed(() => {
  if (!replayAlert.value) return []
  const target = replayAlert.value
  const related = alerts.value.filter(
    (a) =>
      (target.team_id && a.team_id === target.team_id) ||
      (target.seat_code && a.seat_code === target.seat_code) ||
      a.id === target.id
  )
  const dur = Math.max(60, timelineDurationSec.value)
  return related.map((a, idx) => {
    const rawSec = a.video_offset_sec > 0 ? a.video_offset_sec : Math.min(dur - 15, 95 + idx * 38)
    const clamped = Math.max(5, Math.min(dur - 5, rawSec))
    return {
      id: a.id,
      sec: clamped,
      pct: (clamped / dur) * 100,
      isRed: a.severity === 'CRITICAL',
      title: `[${a.severity}] ${a.title}`,
    }
  })
})

async function fetchProctorAll() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  const tok = getEffectiveStaffToken()
  try {
    const [rList, sList, aList, tList] = await Promise.all([
      apiFetch<RoomItem[]>('/api/v1/rooms'),
      apiFetch<SeatItem[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats`),
      apiFetch<ProctorAlert[]>(
        `/api/v1/contests/${encodeURIComponent(cid)}/proctor/alerts?room_id=${encodeURIComponent(selectedRoomId.value)}`,
        { tokenOverride: tok }
      ),
      apiFetch<HelpdeskTicket[]>(
        `/api/v1/contests/${encodeURIComponent(cid)}/helpdesk?room_id=${encodeURIComponent(selectedRoomId.value)}`,
        { tokenOverride: tok }
      ),
    ])
    rooms.value = Array.isArray(rList) ? rList : []
    if (!selectedRoomId.value && rooms.value.length > 0) {
      selectedRoomId.value = rooms.value[0].id
    }
    seats.value = Array.isArray(sList) ? sList : []
    alerts.value = Array.isArray(aList) ? aList : []
    tickets.value = Array.isArray(tList) ? tList : []
  } catch {
    // ignore transient poll errors
  } finally {
    loading.value = false
  }
}

function openReplayModal(alert: ProctorAlert) {
  replayAlert.value = alert
  const baseOffset = alert.video_offset_sec > 0 ? alert.video_offset_sec : 120
  timelineDurationSec.value = Math.max(300, baseOffset + 90)
  seekToSec(baseOffset, `已定位告警触发点 ${formatHMS(baseOffset)}`)
}

function seekToSec(sec: number, hudMsg?: string) {
  const next = Math.max(0, Math.min(timelineDurationSec.value, sec))
  currentTimelineSec.value = next
  if (videoRef.value && Number.isFinite(videoRef.value.duration) && videoRef.value.duration > 0) {
    videoRef.value.currentTime = Math.min(videoRef.value.duration, next)
  }
  if (hudMsg) {
    jumpHudText.value = hudMsg
    if (hudTimer !== null) clearTimeout(hudTimer)
    hudTimer = window.setTimeout(() => {
      jumpHudText.value = ''
    }, 1800)
  }
}

function rewindSeconds(delta: number, keyTag: string) {
  const target = Math.max(0, currentTimelineSec.value - delta)
  seekToSec(target, `${keyTag} 快捷回退 ${delta} 秒 → ${formatHMS(target)}`)
}

function handleGlobalKeydown(e: KeyboardEvent) {
  if (!replayAlert.value) return
  if (e.key === 'F1') {
    e.preventDefault()
    rewindSeconds(5, '[F1]')
  } else if (e.key === 'F2') {
    e.preventDefault()
    rewindSeconds(15, '[F2]')
  } else if (e.key === 'F3') {
    e.preventDefault()
    rewindSeconds(30, '[F3]')
  } else if (e.key === 'Escape') {
    replayAlert.value = null
  }
}

async function updateAlertStatus(
  alertId: string,
  status: 'CONFIRMED_CHEAT' | 'ACKNOWLEDGED' | 'DISMISSED'
) {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(
      `/api/v1/contests/${encodeURIComponent(cid)}/proctor/alerts/${encodeURIComponent(alertId)}/status`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify({ status }),
      }
    )
    notify(
      status === 'CONFIRMED_CHEAT'
        ? '已标记【确认作弊】并自动取消该队评奖资格'
        : status === 'DISMISSED'
          ? '已标记【忽略误报】'
          : '已标记【关注核查】',
      status === 'CONFIRMED_CHEAT' ? 'warn' : 'success'
    )
    replayAlert.value = null
    await fetchProctorAll()
  } catch (err: any) {
    notify(`更新告警状态失败: ${err.message}`, 'error')
  }
}

async function resolveTicket(ticketId: string) {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(
      `/api/v1/contests/${encodeURIComponent(cid)}/helpdesk/${encodeURIComponent(ticketId)}/resolve`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
      }
    )
    notify('巡考呼叫工单已接单并办结！', 'success')
    await fetchProctorAll()
  } catch (err: any) {
    notify(`结单失败: ${err.message}`, 'error')
  }
}

async function advanceSeatCheckin() {
  const cid = appState.currentContestId
  if (!cid || !inspectedSeat.value?.team_id) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/checkin/advance`, {
      method: 'POST',
      body: JSON.stringify({
        team_id: inspectedSeat.value.team_id,
        target_stage: targetCheckinStage.value,
      }),
    })
    notify(`机位 ${inspectedSeat.value.seat_code} 已人工推进至 ${targetCheckinStage.value}`, 'success')
    inspectedSeat.value = null
    await fetchProctorAll()
  } catch (err: any) {
    notify(`检录推进失败: ${err.message}`, 'error')
  }
}

async function verifySuperPass() {
  if (!superPassInput.value.trim()) return
  try {
    await apiFetch('/api/v1/proctor/verify-super-pass', {
      method: 'POST',
      body: JSON.stringify({ password: superPassInput.value.trim() }),
    })
    notify('超级密码/动态口令核验通过！允许开启客户机自学习采集模式', 'success')
    superPassInput.value = ''
  } catch (err: any) {
    notify(err.message || '超级密码核验未通过', 'error')
  }
}

function buildStreamWithToken(url: string) {
  const tok = encodeURIComponent(getEffectiveStaffToken())
  return `${url}${url.includes('?') ? '&' : '?'}token=${tok}`
}

watch([() => appState.currentContestId, selectedRoomId], () => {
  void fetchProctorAll()
})

onMounted(() => {
  void fetchProctorAll()
  window.addEventListener('keydown', handleGlobalKeydown)
  pollTimer = window.setInterval(() => {
    void fetchProctorAll()
  }, 5000)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
  if (pollTimer !== null) clearInterval(pollTimer)
  if (hudTimer !== null) clearTimeout(hudTimer)
})
</script>

<template>
  <main class="container proctor-page">
    <!-- Top Control Strip -->
    <section class="card proctor-header">
      <div>
        <span class="badge badge-rose">智能反作弊与现场巡考台 (/proctor)</span>
        <h1 style="margin: 6px 0 2px; font-size: 22px">责任机房在线/签到热力图 · 视频时间轴回放 · 呼叫工单</h1>
      </div>

      <div class="proctor-actions">
        <select v-model="selectedRoomId" class="select" style="width: 200px">
          <option value="">全部考场机房</option>
          <option v-for="r in rooms" :key="r.id" :value="r.id">{{ r.name }} ({{ r.id }})</option>
        </select>

        <form class="superpass-form" @submit.prevent="verifySuperPass">
          <input
            v-model="superPassInput"
            type="password"
            class="input"
            style="width: 165px"
            placeholder="验签超级密码..."
          />
          <button type="submit" class="btn btn-dark btn-sm">校验超密</button>
        </form>

        <button class="btn btn-ghost btn-sm" @click="fetchProctorAll">
          {{ loading ? '同步中...' : '立即刷新' }}
        </button>
      </div>
    </section>

    <!-- Floorplan Heatmap + Helpdesk Queue -->
    <div class="proctor-grid">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">🗺 责任机房矢量机位在线与 7 步签到热力图</h2>
            <p class="card-subtitle">点击任意机位可人工核验放行检录或查看设备绑定状态</p>
          </div>
          <span class="badge badge-slate">机位数: {{ roomSeats.length }}</span>
        </div>

        <VectorFloorplan
          :room-name="currentRoom?.name || '全场机位监控视图'"
          :width-px="currentRoom?.width_px || 1060"
          :height-px="currentRoom?.height_px || 680"
          :vector-elements="currentRoom?.vector_elements || []"
          :seats="roomSeats"
          :alert-seats="openAlertSeatCodes"
          mode="proctor"
          @select-seat="(s) => (inspectedSeat = s)"
        />
      </section>

      <!-- Helpdesk Call Queue -->
      <section class="card">
        <div class="card-header">
          <h2 class="card-title">🙋 选手呼叫巡考工单 ({{ openTicketsCount }} 待办)</h2>
        </div>

        <div v-if="tickets.length === 0" class="empty-hint">
          当前机房无选手呼叫工单
        </div>
        <div v-else class="ticket-list">
          <div
            v-for="tk in tickets"
            :key="tk.id"
            class="ticket-item"
            :class="{ resolved: tk.status === 'RESOLVED' }"
          >
            <div class="tk-top">
              <span class="mono tk-seat">{{ tk.seat_code || tk.room_id || '机位呼叫' }}</span>
              <span class="badge" :class="tk.status === 'OPEN' ? 'badge-amber' : 'badge-emerald'">
                {{ tk.status }}
              </span>
            </div>
            <div class="tk-cat">{{ tk.category }} · 队伍 {{ tk.team_id }}</div>
            <p class="tk-msg">{{ tk.message }}</p>
            <div class="tk-foot">
              <span class="mono">{{ tk.created_at.slice(11, 19) }}</span>
              <button
                v-if="tk.status === 'OPEN'"
                class="btn btn-emerald btn-sm"
                @click="resolveTicket(tk.id)"
              >
                ✓ 接单并现场办结
              </button>
              <span v-else style="font-size: 11.5px; color: #059669">处理人: {{ tk.assignee || '巡考员' }}</span>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Real-Time Anti-Cheat Alerts Table -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">🚨 实时违规与异常行为告警列表 ({{ alerts.length }})</h2>
          <p class="card-subtitle">
            覆盖异地/串号 IP 提交检测、单机疑似拔网线异常离线、黑名单进程/网站命中，支持时间轴回放取证
          </p>
        </div>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>严重级别</th>
              <th>机房 / 机位</th>
              <th>队伍编号</th>
              <th>告警类型与详情标题</th>
              <th>命中次数</th>
              <th>当前状态</th>
              <th>操作与视频取证</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="alerts.length === 0">
              <td colspan="7" style="text-align: center; padding: 28px; color: #64748b">
                考场秩序良好，暂无异常违规告警
              </td>
            </tr>
            <tr v-for="al in alerts" :key="al.id">
              <td>
                <span
                  class="badge"
                  :class="
                    al.severity === 'CRITICAL'
                      ? 'badge-rose'
                      : al.severity === 'HIGH'
                        ? 'badge-amber'
                        : 'badge-blue'
                  "
                >
                  {{ al.severity }}
                </span>
              </td>
              <td class="mono">
                <strong>{{ al.room_id }} · {{ al.seat_code || '—' }}</strong>
              </td>
              <td class="mono">{{ al.team_id || '—' }}</td>
              <td>
                <div style="font-weight: 700">{{ al.title }}</div>
                <div class="mono" style="font-size: 11px; color: #64748b">{{ al.alert_type }}</div>
              </td>
              <td class="tabular">{{ al.hit_count }} 次</td>
              <td>
                <span
                  class="badge"
                  :class="
                    al.status === 'CONFIRMED_CHEAT'
                      ? 'badge-rose'
                      : al.status === 'DISMISSED'
                        ? 'badge-slate'
                        : 'badge-amber'
                  "
                >
                  {{ al.status }}
                </span>
              </td>
              <td>
                <div style="display: flex; gap: 6px; flex-wrap: wrap">
                  <button class="btn btn-primary btn-sm" @click="openReplayModal(al)">
                    🎬 视频回放取证 (F1/F2/F3)
                  </button>
                  <button
                    v-if="al.status === 'OPEN'"
                    class="btn btn-ghost btn-sm"
                    @click="updateAlertStatus(al.id, 'DISMISSED')"
                  >
                    忽略
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Video Forensic Replay Modal (Timeline Red/Yellow ▼ Markers + F1 -5s / F2 -15s / F3 -30s) -->
    <div v-if="replayAlert" class="modal-backdrop" @click.self="replayAlert = null">
      <div class="modal-panel replay-modal">
        <div class="card-header">
          <div>
            <span class="badge badge-rose">边缘录屏与事件时间轴取证回放器</span>
            <h3 class="card-title" style="margin-top: 4px; color: #f8fafc">
              [{{ replayAlert.seat_code || replayAlert.team_id }}] {{ replayAlert.title }}
            </h3>
          </div>
          <button class="btn btn-dark btn-sm" @click="replayAlert = null">关闭 [ESC]</button>
        </div>

        <!-- Video Viewport -->
        <div class="video-stage">
          <video
            ref="videoRef"
            controls
            autoplay
            muted
            class="forensic-video"
            :src="buildStreamWithToken(replayAlert.hls_stream_url)"
          ></video>
          <div class="video-overlay-meta mono">
            <span>游标时间: {{ formatHMS(currentTimelineSec) }} / {{ formatHMS(timelineDurationSec) }}</span>
            <span>流通道: {{ replayAlert.hls_stream_url }}</span>
          </div>
          <div v-if="jumpHudText" class="jump-hud">{{ jumpHudText }}</div>
        </div>

        <!-- Event Timeline with Red / Yellow Inverted Triangle Markers (▼) -->
        <div class="timeline-box">
          <div class="timeline-label-row">
            <span>事件时间轴（红 ▼ 高危告警 / 黄 ▼ 异常关注，点击倒三角直跳事发帧）</span>
            <span class="mono">{{ formatHMS(currentTimelineSec) }}</span>
          </div>

          <div class="timeline-track-area">
            <!-- Red / Yellow Inverted Triangle Markers -->
            <button
              v-for="mk in timelineMarkers"
              :key="mk.id"
              type="button"
              class="tri-marker"
              :class="mk.isRed ? 'tri-red' : 'tri-yellow'"
              :style="{ left: `${mk.pct}%` }"
              :title="mk.title"
              @click="seekToSec(mk.sec, `已跳转至事件标记: ${mk.title}`)"
            >
              ▼
            </button>

            <input
              type="range"
              min="0"
              :max="timelineDurationSec"
              :value="currentTimelineSec"
              class="timeline-slider"
              @input="seekToSec(Number(($event.target as HTMLInputElement).value))"
            />
          </div>

          <!-- F1 / F2 / F3 Quick Rewind Bar + Verdict Actions -->
          <div class="replay-toolbar">
            <div class="f-keys-group">
              <button type="button" class="btn btn-dark" @click="rewindSeconds(5, '[F1]')">
                <kbd>F1</kbd> 前 5 秒 (-5s)
              </button>
              <button type="button" class="btn btn-dark" @click="rewindSeconds(15, '[F2]')">
                <kbd>F2</kbd> 前 15 秒 (-15s)
              </button>
              <button type="button" class="btn btn-dark" @click="rewindSeconds(30, '[F3]')">
                <kbd>F3</kbd> 前 30 秒 (-30s)
              </button>
            </div>

            <div class="verdict-group">
              <button
                type="button"
                class="btn btn-ghost"
                @click="updateAlertStatus(replayAlert.id, 'DISMISSED')"
              >
                忽略误报
              </button>
              <button
                type="button"
                class="btn btn-amber"
                @click="updateAlertStatus(replayAlert.id, 'ACKNOWLEDGED')"
              >
                标记持续关注
              </button>
              <button
                type="button"
                class="btn btn-rose"
                @click="updateAlertStatus(replayAlert.id, 'CONFIRMED_CHEAT')"
              >
                ⚠ 确认违规作弊 (取消资格)
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Seat Checkin Inspector Modal -->
    <div v-if="inspectedSeat" class="modal-backdrop" @click.self="inspectedSeat = null">
      <div class="modal-panel" style="max-width: 460px">
        <div class="card-header">
          <h3 class="card-title">机位详情与检录人工放行 — {{ inspectedSeat.seat_code }}</h3>
          <button class="btn btn-ghost btn-sm" @click="inspectedSeat = null">关闭</button>
        </div>
        <div class="seat-detail-list">
          <div>所属机房：<strong>{{ inspectedSeat.room_name }}</strong></div>
          <div>参赛队伍：<strong>{{ inspectedSeat.team_name || '空闲未排座' }} ({{ inspectedSeat.team_id || '—' }})</strong></div>
          <div>绑定 IP：<strong class="mono">{{ inspectedSeat.bound_ip || '自动学习' }}</strong></div>
          <div>终端状态：<strong>{{ inspectedSeat.device_status }} ({{ inspectedSeat.device_id || '未连接' }})</strong></div>
          <div>当前检录阶段：<strong>{{ inspectedSeat.checkin_stage || 'PRE_LOCKED' }}</strong></div>
        </div>
        <div v-if="inspectedSeat.team_id" style="margin-top: 14px; display: flex; gap: 8px">
          <select v-model="targetCheckinStage" class="select">
            <option v-for="s in CHECKIN_STAGES" :key="s.code" :value="s.code">{{ s.label }}</option>
          </select>
          <button class="btn btn-primary" @click="advanceSeatCheckin">人工推进阶段</button>
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.proctor-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.proctor-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.proctor-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.superpass-form {
  display: flex;
  gap: 6px;
}

.proctor-grid {
  display: grid;
  grid-template-columns: 2fr 1fr;
  gap: 18px;
  align-items: start;
}

@media (max-width: 1024px) {
  .proctor-grid {
    grid-template-columns: 1fr;
  }
}

.ticket-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-height: 560px;
  overflow-y: auto;
}

.ticket-item {
  border: 1px solid #fcd34d;
  background: #fffbeb;
  border-radius: 10px;
  padding: 11px 13px;
}

.ticket-item.resolved {
  border-color: var(--border-subtle);
  background: var(--bg-subtle);
  opacity: 0.78;
}

.tk-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.tk-seat {
  font-weight: 900;
  font-size: 15px;
}

.tk-cat {
  font-size: 12px;
  font-weight: 700;
  color: #92400e;
  margin-top: 2px;
}

.tk-msg {
  margin: 6px 0;
  font-size: 13px;
}

.tk-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
}

.empty-hint {
  padding: 32px;
  text-align: center;
  color: var(--text-muted);
}

/* Forensic Replay Modal */
.replay-modal {
  background: #0f172a;
  color: #f8fafc;
  max-width: 920px;
  border: 1px solid #334155;
}

.video-stage {
  position: relative;
  background: #020617;
  border-radius: 12px;
  overflow: hidden;
  border: 1px solid #1e293b;
}

.forensic-video {
  width: 100%;
  aspect-ratio: 16 / 9;
  display: block;
  background: #020617;
}

.video-overlay-meta {
  display: flex;
  justify-content: space-between;
  padding: 8px 14px;
  font-size: 12px;
  color: #94a3b8;
  background: #090d16;
}

.jump-hud {
  position: absolute;
  top: 16px;
  right: 16px;
  background: rgba(37, 99, 235, 0.92);
  color: #fff;
  font-weight: 800;
  padding: 7px 14px;
  border-radius: 999px;
  font-size: 13px;
  box-shadow: 0 4px 14px rgba(0, 0, 0, 0.4);
}

.timeline-box {
  margin-top: 16px;
  background: #1e293b;
  border-radius: 12px;
  padding: 14px 16px;
}

.timeline-label-row {
  display: flex;
  justify-content: space-between;
  font-size: 12.5px;
  color: #cbd5e1;
  margin-bottom: 18px;
}

.timeline-track-area {
  position: relative;
  padding-top: 16px;
  margin-bottom: 16px;
}

.tri-marker {
  position: absolute;
  top: -4px;
  transform: translateX(-50%);
  background: transparent;
  border: 0;
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
  padding: 0;
  z-index: 5;
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.8));
}

.tri-red {
  color: #ef4444;
}

.tri-yellow {
  color: #facc15;
}

.timeline-slider {
  width: 100%;
  cursor: pointer;
  accent-color: #3b82f6;
}

.replay-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.f-keys-group,
.verdict-group {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

kbd {
  background: #0f172a;
  border: 1px solid #475569;
  border-radius: 4px;
  padding: 1px 6px;
  font-size: 11.5px;
  color: #38bdf8;
}

.seat-detail-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 13.5px;
}
</style>
