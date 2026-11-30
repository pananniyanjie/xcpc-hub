<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type {
  CeremonySlide,
  CeremonyTeamItem,
  CLICSTeamItem,
  ProblemItem,
  ResolverVisualMode,
  RoomItem,
  ScoreboardPayload,
  ScoreboardRow,
  SeatItem,
} from '@xcpc/shared'
import { VISUAL_MODE_OPTIONS, formatHMS } from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import {
  appState,
  calibratedNowMs,
  currentContest,
  loadContests,
  notify,
} from '@/shared/store'
import { useControlChannel } from '@/shared/controlWs'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'
import ScoreboardTable from '@/shared/components/ScoreboardTable.vue'
import BalloonBadge from '@/shared/components/BalloonBadge.vue'

type SceneName = 'seats' | 'countdown' | 'dashboard' | 'resolver' | 'ceremony'

const route = useRoute()
const router = useRouter()

const validScenes: SceneName[] = ['seats', 'countdown', 'dashboard', 'resolver', 'ceremony']

function parseSceneFromQuery(): SceneName {
  const q = String(route.query.scene || 'dashboard') as SceneName
  return validScenes.includes(q) ? q : 'dashboard'
}

const activeScene = ref<SceneName>(parseSceneFromQuery())
const isObsMode = computed(() => route.query.mode === 'obs')
const visualMode = ref<ResolverVisualMode>('BADGE_AND_PHOTO')

// Live Broadcast Banner via WSS or Polling
const liveBroadcast = ref<{ title: string; content: string; level: string } | null>(null)

// Scene 1: Seats data
const rooms = ref<RoomItem[]>([])
const activeRoomIdx = ref(0)
const allSeats = ref<SeatItem[]>([])

// Scene 3 & 4: Dashboard & Resolver data
const problems = ref<ProblemItem[]>([])
const sbPublic = ref<ScoreboardPayload | null>(null)
const teamsMap = ref<Record<string, CLICSTeamItem>>({})
const recentJudgements = ref<any[]>([])
const recentSubmissions = ref<Record<string, any>>({})

// Scene 4: Resolver state
const resolverCursorIdx = ref(0)
const resolverAutoPlay = ref(false)
let resolverTimer: number | null = null

// Scene 5: Ceremony slides state
const ceremonySlides = ref<CeremonySlide[]>([])
const ceremonyContestName = ref('')
const slideIdx = ref(0)

// Connect to /api/v1/control/ws for remote scene switching!
const { connected: wsConnected } = useControlChannel({
  clientType: 'screen',
  contestIdGetter: () => appState.currentContestId,
  onCommand: (action, payload) => {
    if ((action === 'SET_SCENE' || action === 'SWITCH_SCENE') && payload?.scene) {
      const sc = String(payload.scene) as SceneName
      if (validScenes.includes(sc)) {
        switchScene(sc)
        notify(`总控远程切换大屏场景 → ${sc}`, 'info')
      }
    } else if (action === 'SET_VISUAL_MODE' && payload?.resolver_visual_mode) {
      visualMode.value = payload.resolver_visual_mode
    } else if (action === 'SET_EXAM_STAGE') {
      void loadContests()
      if (payload?.stage === 'COUNTDOWN_LOCKED') switchScene('countdown')
      else if (payload?.stage === 'RUNNING') switchScene('dashboard')
    } else if (action === 'BROADCAST' && payload) {
      liveBroadcast.value = {
        title: payload.title || '赛务广播',
        content: payload.content || '',
        level: payload.level || 'INFO',
      }
    }
  },
})

let pollTimer: number | null = null

function switchScene(sc: SceneName) {
  activeScene.value = sc
  void router.replace({
    path: '/screen',
    query: {
      ...route.query,
      scene: sc,
    },
  })
}

// Countdown calculation calibrated with Two-Tier NTP
const countdownInfo = computed(() => {
  const c = currentContest.value
  const now = calibratedNowMs.value
  if (!c) {
    return { label: '等待赛事同步', clock: '00:00:00', sub: '请在总控台配置开赛时间' }
  }
  const startMs = c.start_time ? new Date(c.start_time).getTime() : now + 1800000
  const endMs = startMs + (c.duration_sec || 18000) * 1000

  if (now < startMs) {
    return {
      label: '距离正式开赛倒计时 (NTP 校准)',
      clock: formatHMS((startMs - now) / 1000),
      sub: `计划开赛时间: ${c.start_time} · 当前阶段: ${c.exam_stage}`,
    }
  }
  if (now < endMs && c.exam_stage !== 'ENDED_LOCKED') {
    return {
      label: '距离全场比赛结束剩余时间',
      clock: formatHMS((endMs - now) / 1000),
      sub: `比赛时长 ${Math.round((c.duration_sec || 18000) / 60)} 分钟 · 阶段: ${c.exam_stage}`,
    }
  }
  return {
    label: '全场比赛已收卷结束',
    clock: '00:00:00',
    sub: '请等候闭幕式滚榜揭晓与颁奖典礼',
  }
})

const currentSeatRoom = computed(() => rooms.value[activeRoomIdx.value] || rooms.value[0] || null)
const currentRoomSeats = computed(() => {
  if (!currentSeatRoom.value) return allSeats.value
  return allSeats.value.filter((s) => s.room_id === currentSeatRoom.value?.id)
})

const resolverRows = computed<ScoreboardRow[]>(() => sbPublic.value?.rows || [])
const spotlightRow = computed<ScoreboardRow | null>(
  () => resolverRows.value[resolverCursorIdx.value] || resolverRows.value[0] || null
)
const spotlightTeam = computed<CLICSTeamItem | null>(() =>
  spotlightRow.value ? teamsMap.value[spotlightRow.value.team_id] || null : null
)

const currentSlide = computed<CeremonySlide | null>(
  () => ceremonySlides.value[slideIdx.value] || null
)

function stepResolverNext() {
  if (resolverCursorIdx.value > 0) {
    resolverCursorIdx.value--
  } else {
    resolverAutoPlay.value = false
  }
}

function toggleResolverAuto() {
  resolverAutoPlay.value = !resolverAutoPlay.value
}

watch(resolverAutoPlay, (on) => {
  if (resolverTimer !== null) {
    clearInterval(resolverTimer)
    resolverTimer = null
  }
  if (on) {
    resolverTimer = window.setInterval(() => {
      stepResolverNext()
    }, 2400)
  }
})

function prevCeremonySlide() {
  if (slideIdx.value > 0) slideIdx.value--
}

function nextCeremonySlide() {
  if (slideIdx.value < ceremonySlides.value.length - 1) slideIdx.value++
}

function handleKeydown(e: KeyboardEvent) {
  if (activeScene.value === 'ceremony') {
    if (e.key === 'ArrowRight' || e.key === ' ') {
      e.preventDefault()
      nextCeremonySlide()
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      prevCeremonySlide()
    }
  } else if (activeScene.value === 'resolver') {
    if (e.key === ' ' || e.key === 'ArrowUp') {
      e.preventDefault()
      stepResolverNext()
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (resolverCursorIdx.value < resolverRows.value.length - 1) {
        resolverCursorIdx.value++
      }
    }
  }
}

function getBadgeUrlForTeam(tm: CLICSTeamItem | null): string {
  const cid = appState.currentContestId
  if (!cid || !tm?.organization_id) return ''
  return `/api/v1/media/badge/${encodeURIComponent(cid)}/${encodeURIComponent(tm.organization_id)}.svg`
}

function getCeremonyPrimaryImage(tm: CeremonyTeamItem): string {
  if (visualMode.value === 'ORG_LOGO') return tm.org_logo_url
  if (visualMode.value === 'TEAM_AVATAR') return tm.avatar_url || tm.org_logo_url
  return tm.site_photo_url || tm.avatar_url || tm.org_logo_url
}

async function fetchScreenBundle() {
  const cid = appState.currentContestId
  if (!cid) return
  if (currentContest.value?.resolver_visual_mode) {
    visualMode.value = currentContest.value.resolver_visual_mode as ResolverVisualMode
  }

  try {
    const enc = encodeURIComponent(cid)
    const [rList, sList, probs, sb, tms, subs, juds, cer, bcasts] = await Promise.all([
      apiFetch<RoomItem[]>('/api/v1/rooms').catch(() => []),
      apiFetch<SeatItem[]>(`/api/v1/contests/${enc}/seats`).catch(() => []),
      apiFetch<ProblemItem[]>(`/api/contests/${enc}/problems`).catch(() => []),
      apiFetch<ScoreboardPayload>(`/api/contests/${enc}/scoreboard`).catch(() => null),
      apiFetch<CLICSTeamItem[]>(`/api/contests/${enc}/teams`).catch(() => []),
      apiFetch<any[]>(`/api/contests/${enc}/submissions`).catch(() => []),
      apiFetch<any[]>(`/api/contests/${enc}/judgements`).catch(() => []),
      apiFetch<{
        contest_name: string
        resolver_visual_mode: ResolverVisualMode
        slides: CeremonySlide[]
      }>(`/api/v1/contests/${enc}/ceremony/slides?per_slide=6`).catch(() => null),
      apiFetch<any[]>(`/api/v1/contests/${enc}/broadcasts`).catch(() => []),
    ])

    rooms.value = Array.isArray(rList) ? rList : []
    allSeats.value = Array.isArray(sList) ? sList : []
    problems.value = Array.isArray(probs) ? probs : []
    const prevLen = sbPublic.value?.rows?.length || 0
    sbPublic.value = sb
    if (prevLen === 0 && sb?.rows?.length) {
      resolverCursorIdx.value = sb.rows.length - 1
    }

    const tMap: Record<string, CLICSTeamItem> = {}
    for (const t of Array.isArray(tms) ? tms : []) tMap[t.id] = t
    teamsMap.value = tMap

    const sMap: Record<string, any> = {}
    for (const s of Array.isArray(subs) ? subs : []) sMap[s.id] = s
    recentSubmissions.value = sMap
    recentJudgements.value = Array.isArray(juds) ? juds.slice(-12).reverse() : []

    if (cer) {
      ceremonyContestName.value = cer.contest_name || ''
      ceremonySlides.value = Array.isArray(cer.slides) ? cer.slides : []
      if (cer.resolver_visual_mode) visualMode.value = cer.resolver_visual_mode
    }
    if (Array.isArray(bcasts) && bcasts.length > 0 && !liveBroadcast.value) {
      liveBroadcast.value = bcasts[0]
    }
  } catch {
    // keep screen resilient offline
  }
}

watch(
  () => route.query.scene,
  () => {
    activeScene.value = parseSceneFromQuery()
  }
)

watch(
  () => appState.currentContestId,
  () => {
    void fetchScreenBundle()
  }
)

onMounted(() => {
  void fetchScreenBundle()
  window.addEventListener('keydown', handleKeydown)
  pollTimer = window.setInterval(() => {
    void fetchScreenBundle()
  }, 6000)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
  if (pollTimer !== null) clearInterval(pollTimer)
  if (resolverTimer !== null) clearInterval(resolverTimer)
})
</script>

<template>
  <div class="venue-screen" :class="{ 'obs-mode': isObsMode }">
    <!-- Floating Scene Switcher Bar (auto-dimmed, hidden in OBS mode unless hovered) -->
    <div class="floating-dock">
      <router-link to="/portal" class="dock-btn" title="返回门户">⌂ 门户</router-link>
      <button
        class="dock-btn"
        :class="{ active: activeScene === 'seats' }"
        @click="switchScene('seats')"
      >
        1. 赛前座位图
      </button>
      <button
        class="dock-btn"
        :class="{ active: activeScene === 'countdown' }"
        @click="switchScene('countdown')"
      >
        2. 开赛倒计时
      </button>
      <button
        class="dock-btn"
        :class="{ active: activeScene === 'dashboard' }"
        @click="switchScene('dashboard')"
      >
        3. 态势综合屏
      </button>
      <button
        class="dock-btn"
        :class="{ active: activeScene === 'resolver' }"
        @click="switchScene('resolver')"
      >
        4. Web 滚榜
      </button>
      <button
        class="dock-btn"
        :class="{ active: activeScene === 'ceremony' }"
        @click="switchScene('ceremony')"
      >
        5. 颁奖典礼
      </button>
      <span class="ws-status" :title="wsConnected ? '远控已连接' : '重连中'">
        {{ wsConnected ? '● WSS 远控在线' : '○ 本地自治' }}
      </span>
    </div>

    <!-- Live Broadcast Ticker -->
    <div v-if="liveBroadcast && !isObsMode" class="screen-bcast-bar">
      <span class="bcast-pill">📢 赛务广播</span>
      <strong>{{ liveBroadcast.title }}：</strong>
      <span>{{ liveBroadcast.content }}</span>
    </div>

    <!-- SCENE 1: Pre-Contest Vector Floorplan Seat Distribution -->
    <section v-if="activeScene === 'seats'" class="scene-body">
      <div class="scene-top-bar">
        <div>
          <h1>{{ currentContest?.name || 'XCPC 考场机位矢量分布导览大屏' }}</h1>
          <p>请各位参赛选手核对所属院校、队名与物理机位号对号入座</p>
        </div>
        <div class="room-tabs">
          <button
            v-for="(r, idx) in rooms"
            :key="r.id"
            class="dock-btn"
            :class="{ active: activeRoomIdx === idx }"
            @click="activeRoomIdx = idx"
          >
            {{ r.name }}
          </button>
        </div>
      </div>

      <VectorFloorplan
        :room-name="currentSeatRoom?.name || '主赛场机房'"
        :width-px="currentSeatRoom?.width_px || 1060"
        :height-px="currentSeatRoom?.height_px || 680"
        :vector-elements="currentSeatRoom?.vector_elements || []"
        :seats="currentRoomSeats"
        mode="screen"
        dark
      />
    </section>

    <!-- SCENE 2: Giant NTP Calibrated Countdown -->
    <section v-else-if="activeScene === 'countdown'" class="scene-body countdown-scene">
      <div class="cd-badge">{{ currentContest?.name || 'XCPC 程序设计竞赛' }}</div>
      <div class="cd-label">{{ countdownInfo.label }}</div>
      <div class="cd-digits tabular">{{ countdownInfo.clock }}</div>
      <div class="cd-sub mono">{{ countdownInfo.sub }}</div>
    </section>

    <!-- SCENE 3: Arena Situational Awareness Dashboard -->
    <section v-else-if="activeScene === 'dashboard'" class="scene-body dashboard-scene">
      <div class="dash-main">
        <ScoreboardTable
          v-if="appState.currentContestId"
          :contest-id="appState.currentContestId"
          dark
          compact
        />
      </div>

      <aside class="dash-side">
        <div class="side-panel">
          <div class="sp-label">比赛剩余/倒计时钟</div>
          <div class="sp-clock tabular">{{ countdownInfo.clock }}</div>
        </div>

        <div class="side-panel">
          <h3>⚡ 实时评测结果流 (Live Judgements)</h3>
          <div v-if="recentJudgements.length === 0" class="sp-empty">等待最新提交评测...</div>
          <div v-else class="jud-feed">
            <div v-for="j in recentJudgements" :key="j.id" class="jud-item">
              <span class="mono jud-team">
                {{
                  teamsMap[recentSubmissions[j.submission_id]?.team_id]?.name ||
                  recentSubmissions[j.submission_id]?.team_id ||
                  j.submission_id
                }}
              </span>
              <span
                class="jud-verdict mono"
                :class="j.judgement_type_id === 'AC' ? 'v-ac' : j.judgement_type_id ? 'v-wa' : 'v-pd'"
              >
                {{ j.judgement_type_id || 'PENDING ?' }}
              </span>
            </div>
          </div>
        </div>
      </aside>
    </section>

    <!-- SCENE 4: Web Scoreboard Resolver (Supports Visual Mode Switch: Badge / Avatar / Site Photo / Dual) -->
    <section v-else-if="activeScene === 'resolver'" class="scene-body resolver-scene">
      <div class="resolver-header">
        <div>
          <span class="badge badge-amber">ICPC Closing Ceremony Resolver · 悬念滚榜</span>
          <h1>{{ currentContest?.name }} — 终榜揭晓</h1>
        </div>

        <div class="resolver-controls">
          <select v-model="visualMode" class="vmode-sel">
            <option v-for="v in VISUAL_MODE_OPTIONS" :key="v.mode" :value="v.mode">
              视觉: {{ v.title }}
            </option>
          </select>
          <button class="dock-btn" @click="stepResolverNext">⬆ 向上推进一队 [Space]</button>
          <button
            class="dock-btn"
            :class="{ active: resolverAutoPlay }"
            @click="toggleResolverAuto"
          >
            {{ resolverAutoPlay ? '⏸ 暂停自动滚榜' : '▶ 自动连续滚榜' }}
          </button>
        </div>
      </div>

      <!-- Spotlight Card for Currently Resolving Team -->
      <div v-if="spotlightRow" class="resolver-spotlight">
        <div class="sp-visual">
          <template v-if="visualMode === 'BADGE_AND_PHOTO'">
            <div class="dual-photo-box">
              <img
                v-if="spotlightTeam?.site_photo_url || spotlightTeam?.avatar_url"
                :src="spotlightTeam?.site_photo_url || spotlightTeam?.avatar_url"
                class="sp-photo"
                alt=""
              />
              <div v-else class="sp-photo-fallback">现场冲奖照</div>
              <img
                v-if="getBadgeUrlForTeam(spotlightTeam)"
                :src="getBadgeUrlForTeam(spotlightTeam)"
                class="sp-corner-badge"
                alt=""
              />
            </div>
          </template>
          <template v-else-if="visualMode === 'SITE_PHOTO' && spotlightTeam?.site_photo_url">
            <img :src="spotlightTeam.site_photo_url" class="sp-photo" alt="" />
          </template>
          <template v-else-if="visualMode === 'TEAM_AVATAR' && spotlightTeam?.avatar_url">
            <img :src="spotlightTeam.avatar_url" class="sp-photo" alt="" />
          </template>
          <template v-else-if="getBadgeUrlForTeam(spotlightTeam)">
            <img :src="getBadgeUrlForTeam(spotlightTeam)" class="sp-badge-only" alt="" />
          </template>
        </div>

        <div class="sp-info">
          <div class="sp-rank tabular">当前揭晓位次 #{{ spotlightRow.rank }}</div>
          <h2>{{ spotlightTeam?.display_name || spotlightTeam?.name || spotlightRow.team_id }}</h2>
          <div class="sp-probs">
            <BalloonBadge
              v-for="p in problems.filter((pr) =>
                spotlightRow?.problems?.some((c) => c.problem_id === pr.id && c.solved)
              )"
              :key="p.id"
              :label="p.label"
              :rgb="p.rgb"
              size="md"
            />
          </div>
        </div>

        <div class="sp-score tabular">
          <strong>{{ spotlightRow.score?.num_solved ?? 0 }} 题</strong>
          <span>罚时 {{ spotlightRow.score?.total_time ?? 0 }}</span>
        </div>
      </div>

      <!-- Resolver Rows -->
      <div class="resolver-list">
        <div
          v-for="(r, idx) in resolverRows"
          :key="r.team_id"
          class="res-row"
          :class="{ active: idx === resolverCursorIdx }"
          @click="resolverCursorIdx = idx"
        >
          <span class="res-rk tabular">#{{ r.rank }}</span>
          <span class="res-seat mono">{{ teamsMap[r.team_id]?.label || r.team_id }}</span>
          <span class="res-name">{{ teamsMap[r.team_id]?.display_name || r.team_id }}</span>
          <span class="res-solved tabular">{{ r.score?.num_solved ?? 0 }} AC</span>
          <span class="res-time tabular">{{ r.score?.total_time ?? 0 }}m</span>
        </div>
      </div>
    </section>

    <!-- SCENE 5: Full-Screen Paginated Award Ceremony Stage (Supports ← / → / Space Keyboard Navigation) -->
    <section v-else class="scene-body ceremony-scene">
      <template v-if="currentSlide">
        <div class="cer-header">
          <div class="cer-contest">{{ ceremonyContestName || currentContest?.name }} · 颁奖盛典</div>
          <h1 class="cer-citation">{{ currentSlide.citation }}</h1>
          <div class="cer-batch">
            第 {{ currentSlide.batch_index }} / {{ currentSlide.batch_total }} 批上台领奖 ·
            总页码 {{ slideIdx + 1 }} / {{ ceremonySlides.length }} (按 ← / → / Space 翻页)
          </div>
        </div>

        <div class="cer-grid">
          <article v-for="tm in currentSlide.teams" :key="tm.team_id" class="cer-card">
            <div class="cer-media">
              <img
                v-if="getCeremonyPrimaryImage(tm)"
                :src="getCeremonyPrimaryImage(tm)"
                class="cer-main-img"
                alt=""
              />
              <img
                v-if="visualMode === 'BADGE_AND_PHOTO' && tm.org_logo_url && tm.site_photo_url"
                :src="tm.org_logo_url"
                class="cer-float-logo"
                alt=""
              />
            </div>
            <div class="cer-body">
              <div class="cer-org">{{ tm.organization || '参赛代表队' }}</div>
              <h3 class="cer-team">{{ tm.team_name }}</h3>
              <div class="cer-members">
                参赛队员：{{ tm.members?.length ? tm.members.join(' · ') : '参赛队员' }}
              </div>
              <div v-if="tm.coach_name" class="cer-coach">指导教师：{{ tm.coach_name }}</div>
            </div>
          </article>
        </div>

        <div class="cer-nav-btns">
          <button class="dock-btn" :disabled="slideIdx === 0" @click="prevCeremonySlide">
            ← 上一页
          </button>
          <button
            class="dock-btn"
            :disabled="slideIdx >= ceremonySlides.length - 1"
            @click="nextCeremonySlide"
          >
            下一页 (Space / →)
          </button>
        </div>
      </template>

      <div v-else class="cer-empty">
        <h2>🎖 颁奖典礼幻灯片待生成</h2>
        <p>请前往【赛务总控后台 → 赛后评奖与防伪证书台】一键核算奖项后即可全屏播放分批上台领奖页面。</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.venue-screen {
  min-height: 100vh;
  background: radial-gradient(circle at top, #0f172a 0%, #020617 75%);
  color: #f8fafc;
  padding: 18px 26px 36px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.venue-screen.obs-mode {
  background: transparent !important;
}

.floating-dock {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  background: rgba(15, 23, 42, 0.85);
  border: 1px solid #334155;
  padding: 8px 14px;
  border-radius: 999px;
  align-self: center;
  transition: opacity 0.25s;
}

.obs-mode .floating-dock {
  opacity: 0.06;
}
.obs-mode .floating-dock:hover {
  opacity: 1;
}

.dock-btn {
  background: #1e293b;
  color: #cbd5e1;
  border: 1px solid #334155;
  padding: 6px 13px;
  border-radius: 999px;
  font-size: 12.5px;
  font-weight: 700;
  cursor: pointer;
}

.dock-btn.active {
  background: #2563eb;
  color: #fff;
  border-color: #60a5fa;
}

.ws-status {
  font-size: 12px;
  color: #34d399;
  padding-left: 6px;
}

.screen-bcast-bar {
  background: rgba(30, 64, 175, 0.45);
  border: 1px solid #3b82f6;
  padding: 8px 16px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
}

.bcast-pill {
  background: #2563eb;
  padding: 2px 8px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 800;
}

.scene-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.scene-top-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.scene-top-bar h1 {
  margin: 0;
  font-size: 24px;
}

.scene-top-bar p {
  margin: 4px 0 0;
  color: #94a3b8;
  font-size: 14px;
}

.room-tabs {
  display: flex;
  gap: 8px;
}

/* Scene 2: Countdown */
.countdown-scene {
  align-items: center;
  justify-content: center;
  text-align: center;
  padding: 40px 20px;
}

.cd-badge {
  background: rgba(37, 99, 235, 0.25);
  border: 1px solid #3b82f6;
  color: #93c5fd;
  padding: 8px 22px;
  border-radius: 999px;
  font-size: 18px;
  font-weight: 700;
}

.cd-label {
  font-size: 26px;
  color: #cbd5e1;
  margin-top: 18px;
}

.cd-digits {
  font-size: clamp(64px, 14vw, 168px);
  font-weight: 900;
  letter-spacing: 0.04em;
  line-height: 1.05;
  background: linear-gradient(180deg, #ffffff 0%, #60a5fa 100%);
  -webkit-background-clip: text;
  -webkit-text-fill-color: transparent;
}

.cd-sub {
  font-size: 15px;
  color: #64748b;
  margin-top: 12px;
}

/* Scene 3: Dashboard */
.dashboard-scene {
  display: grid;
  grid-template-columns: 1fr 330px;
  gap: 18px;
  align-items: start;
}

@media (max-width: 1100px) {
  .dashboard-scene {
    grid-template-columns: 1fr;
  }
}

.side-panel {
  background: rgba(15, 23, 42, 0.85);
  border: 1px solid #1e293b;
  border-radius: 14px;
  padding: 16px;
  margin-bottom: 14px;
}

.sp-label {
  font-size: 12px;
  color: #94a3b8;
}

.sp-clock {
  font-size: 36px;
  font-weight: 900;
  color: #38bdf8;
}

.side-panel h3 {
  margin: 0 0 10px;
  font-size: 14px;
}

.jud-feed {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.jud-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  background: #0b1120;
  border-radius: 8px;
  font-size: 12.5px;
}

.jud-team {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 190px;
}

.jud-verdict {
  font-weight: 800;
  padding: 2px 7px;
  border-radius: 5px;
}
.v-ac {
  background: #059669;
  color: #fff;
}
.v-wa {
  background: #991b1b;
  color: #fecaca;
}
.v-pd {
  background: #0284c7;
  color: #fff;
}

/* Scene 4: Resolver */
.resolver-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.resolver-header h1 {
  margin: 4px 0 0;
  font-size: 24px;
}

.resolver-controls {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.vmode-sel {
  background: #1e293b;
  color: #f8fafc;
  border: 1px solid #334155;
  padding: 6px 10px;
  border-radius: 8px;
}

.resolver-spotlight {
  display: flex;
  align-items: center;
  gap: 22px;
  background: linear-gradient(135deg, #1e1b4b 0%, #0f172a 100%);
  border: 2px solid #f59e0b;
  border-radius: 16px;
  padding: 18px 24px;
  flex-wrap: wrap;
}

.dual-photo-box {
  position: relative;
}

.sp-photo {
  width: 168px;
  height: 112px;
  object-fit: cover;
  border-radius: 12px;
  border: 2px solid #fbbf24;
}

.sp-photo-fallback {
  width: 168px;
  height: 112px;
  border-radius: 12px;
  background: #1e293b;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #94a3b8;
  font-size: 13px;
}

.sp-corner-badge {
  position: absolute;
  left: -8px;
  top: -8px;
  width: 44px;
  height: 44px;
  border-radius: 10px;
  border: 2px solid #fff;
}

.sp-badge-only {
  width: 96px;
  height: 96px;
  border-radius: 18px;
}

.sp-info {
  flex: 1;
}

.sp-rank {
  color: #fbbf24;
  font-weight: 800;
  font-size: 14px;
}

.sp-info h2 {
  margin: 4px 0 10px;
  font-size: 26px;
}

.sp-probs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.sp-score {
  text-align: right;
  display: flex;
  flex-direction: column;
}

.sp-score strong {
  font-size: 34px;
  color: #34d399;
}

.resolver-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.res-row {
  display: grid;
  grid-template-columns: 70px 100px 1fr 90px 90px;
  align-items: center;
  padding: 10px 16px;
  background: rgba(15, 23, 42, 0.8);
  border: 1px solid #1e293b;
  border-radius: 10px;
  cursor: pointer;
}

.res-row.active {
  background: rgba(245, 158, 11, 0.22);
  border-color: #f59e0b;
  transform: scale(1.008);
}

.res-rk {
  font-weight: 900;
  color: #fbbf24;
}

.res-name {
  font-weight: 700;
}

.res-solved {
  color: #34d399;
  font-weight: 800;
}

/* Scene 5: Award Ceremony */
.ceremony-scene {
  align-items: center;
  padding: 16px 12px;
}

.cer-header {
  text-align: center;
}

.cer-contest {
  color: #fcd34d;
  font-weight: 700;
  letter-spacing: 0.08em;
}

.cer-citation {
  margin: 6px 0;
  font-size: 42px;
  background: linear-gradient(180deg, #fef08a 0%, #f59e0b 100%);
  -webkit-background-clip: text;
  -webkit-text-fill-color: transparent;
}

.cer-batch {
  font-size: 13px;
  color: #94a3b8;
}

.cer-grid {
  width: 100%;
  max-width: 1320px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 20px;
  margin-top: 12px;
}

@media (max-width: 960px) {
  .cer-grid {
    grid-template-columns: 1fr;
  }
}

.cer-card {
  background: linear-gradient(160deg, #1e293b 0%, #0f172a 100%);
  border: 2px solid rgba(245, 158, 11, 0.55);
  border-radius: 16px;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.cer-media {
  position: relative;
  height: 180px;
  background: #020617;
  display: flex;
  align-items: center;
  justify-content: center;
}

.cer-main-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.cer-float-logo {
  position: absolute;
  left: 12px;
  bottom: 12px;
  width: 48px;
  height: 48px;
  border-radius: 10px;
  border: 2px solid #fff;
}

.cer-body {
  padding: 16px 18px;
}

.cer-org {
  font-size: 13px;
  color: #fbbf24;
  font-weight: 700;
}

.cer-team {
  margin: 4px 0 8px;
  font-size: 21px;
}

.cer-members,
.cer-coach {
  font-size: 13px;
  color: #cbd5e1;
}

.cer-nav-btns {
  display: flex;
  gap: 14px;
  margin-top: 16px;
}

.cer-empty {
  text-align: center;
  padding: 64px 20px;
  color: #94a3b8;
}
</style>
