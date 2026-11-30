<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import type { CommandCenterPayload, ProctorAlert, CLICSTeamItem } from '@xcpc/shared'
import { formatHMS } from '@xcpc/shared'
import { apiFetch, getEffectiveStaffToken } from '@/shared/api'
import {
  appState,
  calibratedNowMs,
  currentContest,
  setCurrentContestId,
} from '@/shared/store'
import { useControlChannel } from '@/shared/controlWs'

type DomainKey = 'contest' | 'system' | 'proctor'

const domains: Array<{ key: DomainKey; label: string; sub: string }> = [
  { key: 'contest', label: '竞赛口 · 赛务与榜单态势', sub: '签到率 · 实时交题 AC · 气球与打印吞吐' },
  { key: 'system', label: '系统口 · 基础设施与 P2P 遥测', sub: '两级 NTP · CDS 订阅流 · 终端在线与块命中率' },
  { key: 'proctor', label: '监考口 · 反作弊与安全巡检', sub: '高危告警 · 边缘 HLS 录屏流 · 现场呼叫工单' },
]

const refreshIntervalMs = 4000
const selectedDomain = ref<DomainKey>('contest')
const locked = ref(false)
const dwellSeconds = ref(12)
const elapsedMs = ref(0)

const data = ref<CommandCenterPayload | null>(null)
const teamsLookup = ref<Record<string, CLICSTeamItem>>({})
const recentAlerts = ref<ProctorAlert[]>([])
const refreshFailed = ref(false)

const criticalAlertCount = computed(() => data.value?.proctor_view.critical_alerts ?? 0)
const hasCriticalAlert = computed(() => criticalAlertCount.value > 0)
const activeDomain = computed(() => hasCriticalAlert.value ? 'proctor' : selectedDomain.value)
const rotationPaused = computed(() => hasCriticalAlert.value || locked.value)

const { connected: wsConnected } = useControlChannel({
  clientType: 'command',
  contestIdGetter: () => appState.currentContestId,
  onCommand: (action, payload, frame) => {
    const scope = frame.scope
    if (scope?.type === 'CONTEST' && scope.target && scope.target !== '*' &&
        scope.target !== appState.currentContestId) return

    if (action === 'LOCK_DOMAIN') {
      const domain = domains.find(({ key }) => key === payload?.domain)
      if (domain) selectDomain(domain.key, true)
    } else if (action === 'UNLOCK_ROTATION') {
      selectDomain(selectedDomain.value, false)
    }
  },
})

const progressPct = computed(() => {
  if (rotationPaused.value) return 100
  return Math.min(100, (elapsedMs.value / (dwellSeconds.value * 1000)) * 100)
})

const serverClockStr = computed(() =>
  new Date(calibratedNowMs.value).toLocaleTimeString('zh-CN', { hour12: false })
)

const checkinRatePct = computed(() => {
  const cv = data.value?.contest_view
  if (!cv || cv.total_teams <= 0) return 0
  return Math.round((cv.checked_in_teams / cv.total_teams) * 100)
})

const acRatePct = computed(() => {
  const cv = data.value?.contest_view
  if (!cv || cv.total_submissions <= 0) return 0
  return Math.round((cv.total_ac / cv.total_submissions) * 100)
})

function selectDomain(key: DomainKey, lock = locked.value) {
  selectedDomain.value = key
  locked.value = lock
  elapsedMs.value = 0
}

function setDwell(sec: number) {
  dwellSeconds.value = sec
  elapsedMs.value = 0
}

async function refreshOverview(cid: string, url: string, signal: AbortSignal) {
  try {
    const overview = await apiFetch<CommandCenterPayload>(url, { signal })
    if (signal.aborted) return
    const criticalCount = overview?.proctor_view?.critical_alerts
    if (overview?.contest_id !== cid || !overview.contest_view || !overview.system_view ||
        !Number.isInteger(criticalCount) || criticalCount < 0) {
      refreshFailed.value = true
      return
    }
    data.value = overview
    refreshFailed.value = false
  } catch {
    if (!signal.aborted) refreshFailed.value = true
  }
}

function refreshDetails(cid: string, signal: AbortSignal) {
  void apiFetch<CLICSTeamItem[]>(`/api/contests/${cid}/teams`, { signal }).then((teams) => {
    if (signal.aborted || !Array.isArray(teams)) return
    teamsLookup.value = Object.fromEntries(teams.map((team) => [team.id, team]))
  }).catch(() => {})

  void apiFetch<ProctorAlert[]>(`/api/v1/contests/${cid}/proctor/alerts`, {
    signal,
    tokenOverride: getEffectiveStaffToken(),
  }).then((alerts) => {
    if (signal.aborted || !Array.isArray(alerts)) return
    recentAlerts.value = alerts.slice(0, 8)
  }).catch(() => {})
}

watch(hasCriticalAlert, () => {
  elapsedMs.value = 0
})

watch(
  () => appState.currentContestId,
  (cid, _, onCleanup) => {
    data.value = null
    teamsLookup.value = {}
    recentAlerts.value = []
    refreshFailed.value = false
    selectDomain('contest', false)
    if (!cid) return

    const encodedCid = encodeURIComponent(cid)
    const url = `/api/v1/command-center/${encodedCid}`
    let currentPoll: AbortController | undefined
    let overviewPending = false

    function refresh() {
      if (overviewPending) refreshFailed.value = true
      currentPoll?.abort()
      currentPoll = new AbortController()
      const { signal } = currentPoll
      overviewPending = true
      void refreshOverview(cid, url, signal).finally(() => {
        if (!signal.aborted) overviewPending = false
      })
      refreshDetails(encodedCid, signal)
    }

    refresh()
    const timer = window.setInterval(refresh, refreshIntervalMs)
    onCleanup(() => {
      window.clearInterval(timer)
      currentPoll?.abort()
    })
  },
  { immediate: true }
)

let tickTimer: number
onMounted(() => {
  tickTimer = window.setInterval(() => {
    if (rotationPaused.value) return
    elapsedMs.value += 100
    if (elapsedMs.value >= dwellSeconds.value * 1000) {
      const idx = domains.findIndex((d) => d.key === selectedDomain.value)
      selectDomain(domains[(idx + 1) % domains.length].key)
    }
  }, 100)
})

onUnmounted(() => window.clearInterval(tickTimer))
</script>

<template>
  <div class="cmd-screen" :class="{ 'critical-flash-frame': hasCriticalAlert }">
    <!-- Top Director HUD Bar -->
    <header class="cmd-hud">
      <div class="hud-left">
        <router-link to="/portal" class="hud-home" title="返回门户">⌂</router-link>
        <div class="hud-title">
          <span class="cmd-tag">COMMAND CENTER</span>
          <h1>{{ currentContest?.name || 'XCPC 赛事联合指挥中心三口轮播大屏' }}</h1>
        </div>
        <select
          v-if="appState.contests.length > 1"
          class="cmd-contest-sel"
          :value="appState.currentContestId"
          @change="setCurrentContestId(($event.target as HTMLSelectElement).value)"
        >
          <option v-for="c in appState.contests" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
      </div>

      <!-- Domain Switcher Tabs -->
      <div class="domain-pills">
        <button
          v-for="d in domains"
          :key="d.key"
          type="button"
          class="dom-pill"
          :class="{ active: activeDomain === d.key }"
          :disabled="hasCriticalAlert"
          @click="selectDomain(d.key)"
        >
          {{ d.label.split(' · ')[0] }}
        </button>
      </div>

      <!-- Rotation Controls: Dwell Seconds + Lock Single Domain + Clock -->
      <div class="hud-right">
        <div class="dwell-group">
          <span>停留:</span>
          <button
            v-for="sec in [8, 12, 20, 45]"
            :key="sec"
            type="button"
            class="dwell-btn"
            :class="{ active: dwellSeconds === sec }"
            @click="setDwell(sec)"
          >
            {{ sec }}s
          </button>
        </div>

        <button
          type="button"
          class="lock-btn"
          :class="{ 'is-locked': rotationPaused }"
          :disabled="hasCriticalAlert"
          @click="selectDomain(selectedDomain, !locked)"
        >
          {{ hasCriticalAlert ? '🚨 高危告警聚焦' : locked ? '🔒 已锁定当前口' : '🔄 自动轮播中' }}
        </button>

        <div class="ws-chip">
          <span class="dot" :class="{ online: wsConnected }"></span>
          <span class="tabular">{{ serverClockStr }}</span>
        </div>
      </div>
    </header>

    <!-- Smooth Progress Bar -->
    <div class="rotation-progress-track">
      <div class="rotation-progress-bar" :style="{ width: `${progressPct}%` }"></div>
    </div>

    <!-- Critical High-Risk Alert Flashing Banner -->
    <div v-if="hasCriticalAlert" class="critical-banner">
      <span role="alert">🚨 {{ criticalAlertCount }} 条高危告警待处置</span>
      <button
        type="button"
        class="crit-cta"
        :disabled="locked && selectedDomain === 'proctor'"
        @click="selectDomain('proctor', true)"
      >
        {{ locked && selectedDomain === 'proctor' ? '处置后将定格监考口' : '处置后定格监考口' }}
      </button>
    </div>
    <div v-if="refreshFailed" class="data-update-status" role="status">
      {{ data ? '数据更新中断 · 正在显示上次获取的数据' : '暂时无法获取大屏数据 · 正在重试' }}
    </div>

    <!-- Rotating Main Viewport -->
    <Transition name="fade-slide" mode="out-in">
      <!-- 1. 竞赛口 (Contest Operations View) -->
      <section v-if="activeDomain === 'contest'" key="contest" class="domain-stage">
        <div class="stage-heading">
          <h2>🏆 竞赛口 · 全场检录、判题吞吐与内部真实前十榜单</h2>
          <span>实时聚合 `/api/v1/command-center/{{ appState.currentContestId }}`</span>
        </div>

        <div class="metric-grid-4">
          <div class="m-box accent-emerald">
            <span class="m-lbl">参赛队伍到位检录率</span>
            <strong class="m-val tabular">
              {{ data?.contest_view.checked_in_teams ?? 0 }} / {{ data?.contest_view.total_teams ?? 0 }}
            </strong>
            <span class="m-sub">{{ checkinRatePct }}% 已就绪</span>
          </div>

          <div class="m-box accent-blue">
            <span class="m-lbl">总提交量 / AC 通过数</span>
            <strong class="m-val tabular">
              {{ data?.contest_view.total_submissions ?? 0 }} / {{ data?.contest_view.total_ac ?? 0 }}
            </strong>
            <span class="m-sub">总体通过率 {{ acRatePct }}%</span>
          </div>

          <div class="m-box accent-amber">
            <span class="m-lbl">气球任务 (待送 / 已送达)</span>
            <strong class="m-val tabular">
              {{ data?.contest_view.balloon_pending ?? 0 }} / {{ data?.contest_view.balloon_delivered ?? 0 }}
            </strong>
            <span class="m-sub">AC 实时自动出票</span>
          </div>

          <div class="m-box accent-purple">
            <span class="m-lbl">代码打印单 (排队 / 已完成)</span>
            <strong class="m-val tabular">
              {{ data?.contest_view.print_queued ?? 0 }} / {{ data?.contest_view.print_completed ?? 0 }}
            </strong>
            <span class="m-sub">分机房激光直打</span>
          </div>
        </div>

        <div class="dark-panel">
          <h3>内部无封榜实时前十强 (Top 10 Unfrozen Standings)</h3>
          <table class="cmd-table tabular">
            <thead>
              <tr>
                <th>排名</th>
                <th>机位</th>
                <th>队伍名称</th>
                <th>解题数</th>
                <th>总罚时</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!data?.contest_view.top_standings?.length">
                <td colspan="5" class="empty-cell">等待比赛提交数据流入...</td>
              </tr>
              <tr v-for="r in data?.contest_view.top_standings || []" :key="r.team_id">
                <td><span class="rk-chip">#{{ r.rank }}</span></td>
                <td class="mono">{{ teamsLookup[r.team_id]?.label || r.team_id }}</td>
                <td><strong>{{ teamsLookup[r.team_id]?.display_name || teamsLookup[r.team_id]?.name || r.team_id }}</strong></td>
                <td style="color: #34d399; font-weight: 800">{{ r.score?.num_solved ?? 0 }}</td>
                <td>{{ r.score?.total_time ?? 0 }}m</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- 2. 系统口 (System & Infrastructure View) -->
      <section v-else-if="activeDomain === 'system'" key="system" class="domain-stage">
        <div class="stage-heading">
          <h2>🖥 系统口 · 单二进制服务健康、NTP 时钟、在线终端与 P2P 分发</h2>
          <span>系统连续无故障运行: {{ formatHMS(data?.system_view.uptime_sec || 0) }}</span>
        </div>

        <div class="metric-grid-4">
          <div class="m-box accent-emerald">
            <span class="m-lbl">在线考试客户机</span>
            <strong class="m-val tabular">{{ data?.system_view.online_exam_clients ?? 0 }}</strong>
            <span class="m-sub">离线完赛保护已激活</span>
          </div>
          <div class="m-box accent-amber">
            <span class="m-lbl">在线热敏/激光打印站</span>
            <strong class="m-val tabular">{{ data?.system_view.online_printer_clients ?? 0 }}</strong>
            <span class="m-sub">WSS 指令通道正常</span>
          </div>
          <div class="m-box accent-blue">
            <span class="m-lbl">在线大屏与 Presentation 端</span>
            <strong class="m-val tabular">{{ data?.system_view.online_screen_clients ?? 0 }}</strong>
            <span class="m-sub">含官方播控客户端</span>
          </div>
          <div class="m-box accent-purple">
            <span class="m-lbl">CLICS NDJSON 实时订阅流</span>
            <strong class="m-val tabular">{{ data?.system_view.cds_feed_subscribers ?? 0 }}</strong>
            <span class="m-sub">毫秒级多角色过滤分发</span>
          </div>
        </div>

        <div class="sys-two-col">
          <div class="dark-panel">
            <h3>⏱ 两级 NTP 授时引擎与上游评测适配器状态</h3>
            <pre class="tele-pre mono">{{
              JSON.stringify(
                {
                  ntp_status: data?.system_view.ntp_status,
                  adapter_statuses: data?.system_view.adapter_statuses,
                },
                null,
                2
              )
            }}</pre>
          </div>
          <div class="dark-panel">
            <h3>🌐 同网段 LAN P2P CAS 内容寻址块交换遥测</h3>
            <pre class="tele-pre mono">{{
              JSON.stringify(data?.system_view.p2p_metrics || {}, null, 2)
            }}</pre>
          </div>
        </div>
      </section>

      <!-- 3. 监考口 (Proctoring & Security View) -->
      <section v-else key="proctor" class="domain-stage">
        <div class="stage-heading">
          <h2>🛡 监考口 · 全场反作弊告警、边缘 HLS 录屏流与巡考工单</h2>
          <router-link to="/proctor" class="btn btn-rose btn-sm">进入监考取证工作台 →</router-link>
        </div>

        <div class="metric-grid-4">
          <div class="m-box accent-rose">
            <span class="m-lbl">CRITICAL 高危未结告警</span>
            <strong class="m-val tabular" style="color: #f87171">
              {{ data?.proctor_view.critical_alerts ?? 0 }}
            </strong>
            <span class="m-sub">异地交题 / 黑名单触发</span>
          </div>
          <div class="m-box accent-amber">
            <span class="m-lbl">全部待核查异常告警</span>
            <strong class="m-val tabular">{{ data?.proctor_view.open_alerts ?? 0 }}</strong>
            <span class="m-sub">支持 F1/F2/F3 回退取证</span>
          </div>
          <div class="m-box accent-blue">
            <span class="m-lbl">活跃边缘 HLS 桌面推流路数</span>
            <strong class="m-val tabular">{{ data?.proctor_view.active_hls_feeds ?? 0 }}</strong>
            <span class="m-sub">边缘直存 + 按需拉流</span>
          </div>
          <div class="m-box accent-emerald">
            <span class="m-lbl">现场选手待处理呼叫工单</span>
            <strong class="m-val tabular">{{ data?.proctor_view.open_help_tickets ?? 0 }}</strong>
            <span class="m-sub">巡考员实时接单响应</span>
          </div>
        </div>

        <div class="dark-panel">
          <h3>最近触发反作弊与环境异常事件流</h3>
          <table class="cmd-table">
            <thead>
              <tr>
                <th>级别</th>
                <th>机房与机位</th>
                <th>队伍</th>
                <th>告警摘要</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="recentAlerts.length === 0">
                <td colspan="5" class="empty-cell">暂无告警明细</td>
              </tr>
              <tr v-for="al in recentAlerts" :key="al.id">
                <td>
                  <span class="badge" :class="al.severity === 'CRITICAL' ? 'badge-rose' : 'badge-amber'">
                    {{ al.severity }}
                  </span>
                </td>
                <td class="mono">{{ al.room_id }} · {{ al.seat_code }}</td>
                <td class="mono">{{ al.team_id }}</td>
                <td>{{ al.title }}</td>
                <td>{{ al.status }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </Transition>
  </div>
</template>

<style scoped>
.cmd-screen {
  min-height: 100vh;
  background: radial-gradient(circle at top right, #172554 0%, #020617 65%);
  color: #f8fafc;
  display: flex;
  flex-direction: column;
}

.cmd-hud {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 14px 24px;
  background: rgba(15, 23, 42, 0.9);
  border-bottom: 1px solid #1e293b;
  flex-wrap: wrap;
}

.hud-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.hud-home {
  width: 34px;
  height: 34px;
  border-radius: 8px;
  background: #1e293b;
  color: #94a3b8;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
}

.cmd-tag {
  font-size: 10px;
  font-weight: 900;
  letter-spacing: 0.14em;
  color: #38bdf8;
}

.hud-title h1 {
  margin: 0;
  font-size: 18px;
}

.cmd-contest-sel {
  background: #0f172a;
  color: #f8fafc;
  border: 1px solid #334155;
  padding: 5px 10px;
  border-radius: 6px;
}

.domain-pills {
  display: flex;
  gap: 8px;
}

.dom-pill {
  background: #1e293b;
  color: #cbd5e1;
  border: 1px solid #334155;
  padding: 8px 18px;
  border-radius: 999px;
  font-weight: 800;
  cursor: pointer;
  transition: all 0.2s;
}

.dom-pill:disabled,
.lock-btn:disabled {
  cursor: default;
}

.dom-pill.active {
  background: #2563eb;
  color: #fff;
  border-color: #60a5fa;
  box-shadow: 0 0 16px rgba(37, 99, 235, 0.5);
}

.hud-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.dwell-group {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: #94a3b8;
  background: #0f172a;
  padding: 4px 8px;
  border-radius: 8px;
  border: 1px solid #1e293b;
}

.dwell-btn {
  background: transparent;
  color: #94a3b8;
  border: 0;
  padding: 3px 7px;
  border-radius: 5px;
  cursor: pointer;
  font-size: 12px;
  font-weight: 700;
}

.dwell-btn.active {
  background: #334155;
  color: #fff;
}

.lock-btn {
  background: #1e293b;
  color: #e2e8f0;
  border: 1px solid #334155;
  padding: 7px 13px;
  border-radius: 8px;
  font-weight: 700;
  cursor: pointer;
  font-size: 12.5px;
}

.lock-btn.is-locked {
  background: #d97706;
  border-color: #fbbf24;
  color: #fff;
}

.ws-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 14px;
  font-weight: 700;
  padding: 6px 12px;
  background: #0f172a;
  border: 1px solid #334155;
  border-radius: 999px;
}

.ws-chip .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #64748b;
}
.ws-chip .dot.online {
  background: #10b981;
  box-shadow: 0 0 8px #10b981;
}

.rotation-progress-track {
  height: 4px;
  background: #0f172a;
  width: 100%;
}

.rotation-progress-bar {
  height: 100%;
  background: linear-gradient(90deg, #38bdf8, #6366f1);
  transition: width 0.1s linear;
}

.critical-banner {
  background: linear-gradient(90deg, #dc2626, #991b1b);
  color: #fff;
  padding: 10px 24px;
  font-weight: 800;
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.crit-cta {
  background: transparent;
  border: 1px solid currentColor;
  border-radius: 6px;
  color: inherit;
  cursor: pointer;
  font: inherit;
  padding: 4px 10px;
}

.crit-cta:disabled {
  cursor: default;
  border-color: transparent;
}

.data-update-status {
  background: #422006;
  color: #fef3c7;
  padding: 6px 24px;
  font-size: 13px;
}

.domain-stage {
  flex: 1;
  padding: 26px 32px;
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.stage-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.stage-heading h2 {
  margin: 0;
  font-size: 23px;
}

.stage-heading span {
  font-size: 13px;
  color: #94a3b8;
}

.metric-grid-4 {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 18px;
}

@media (max-width: 960px) {
  .metric-grid-4 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.m-box {
  background: rgba(15, 23, 42, 0.82);
  border: 1px solid #1e293b;
  border-radius: 14px;
  padding: 20px 22px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.accent-emerald {
  border-left: 4px solid #10b981;
}
.accent-blue {
  border-left: 4px solid #3b82f6;
}
.accent-amber {
  border-left: 4px solid #f59e0b;
}
.accent-purple {
  border-left: 4px solid #8b5cf6;
}
.accent-rose {
  border-left: 4px solid #ef4444;
}

.m-lbl {
  font-size: 13px;
  color: #94a3b8;
  font-weight: 600;
}

.m-val {
  font-size: 36px;
  font-weight: 900;
  line-height: 1.1;
}

.m-sub {
  font-size: 12px;
  color: #64748b;
}

.dark-panel {
  background: rgba(15, 23, 42, 0.85);
  border: 1px solid #1e293b;
  border-radius: 14px;
  padding: 20px 22px;
  flex: 1;
}

.dark-panel h3 {
  margin: 0 0 14px;
  font-size: 16px;
  color: #e2e8f0;
}

.cmd-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
}

.cmd-table th {
  text-align: left;
  padding: 10px 12px;
  color: #94a3b8;
  border-bottom: 1px solid #334155;
}

.cmd-table td {
  padding: 10px 12px;
  border-bottom: 1px solid #1e293b;
}

.rk-chip {
  background: #1e293b;
  padding: 3px 9px;
  border-radius: 6px;
  font-weight: 800;
}

.empty-cell {
  text-align: center;
  padding: 36px !important;
  color: #64748b;
}

.sys-two-col {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 18px;
}

@media (max-width: 960px) {
  .sys-two-col {
    grid-template-columns: 1fr;
  }
}

.tele-pre {
  margin: 0;
  background: #020617;
  color: #38bdf8;
  padding: 14px;
  border-radius: 10px;
  font-size: 12.5px;
  max-height: 320px;
  overflow: auto;
}

.fade-slide-enter-active,
.fade-slide-leave-active {
  transition: opacity 0.32s ease, transform 0.32s ease;
}
.fade-slide-enter-from {
  opacity: 0;
  transform: translateY(10px);
}
.fade-slide-leave-to {
  opacity: 0;
  transform: translateY(-10px);
}
</style>
