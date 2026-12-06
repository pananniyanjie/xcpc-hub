<script setup lang="ts">
import { screenHeaders, setScreenCred } from '@/app/api/screenAuth'
import { computed, onBeforeUnmount, onMounted, provide, ref } from 'vue'
import { useRoute } from 'vue-router'
import { NModal, NInput, NSwitch, NRadioGroup, NRadioButton } from 'naive-ui'
import { Monitor, Settings } from 'lucide-vue-next'
import '@/app/theme/screen-tokens.css'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'

const route = useRoute()
const contest = useContestStore()
const realtime = useRealtimeStore()

/**
 * 大屏适配：固定 1920×1080 设计画布 + 等比缩放。
 * - contain（默认）：完整显示，非 16:9 屏幕的留边区域铺同色背景，不出现黑边、不变形、不裁切。
 * - cover：铺满屏幕，超出部分居中裁切（仅用于边缘内容不重要的特殊 LED 屏）。
 * 居中使用 absolute + translate(-50%,-50%)，缩放原点为画布中心，任何窗口尺寸都不会偏移。
 */
const DESIGN_W = 1920
const DESIGN_H = 1080
type FitMode = 'contain' | 'cover'
const fitMode = ref<FitMode>(localStorage.getItem('xcpc_screen_fit') === 'cover' ? 'cover' : 'contain')
const scale = ref(1)
const cursorHidden = ref(false)
const particlesEnabled = ref(localStorage.getItem('xcpc_screen_particles') !== '0')
const screenPin = ref(localStorage.getItem('xcpc_screen_pin') || '8888')

// Pairing state (Doc 08 §1.3 & Doc 15 §2.2)
// 进入配对流程：地址带 ?pair=1，或本机此前登记过大屏（刷新 / 重启后不需要再带参数）。
// 控制台的“预览”从未登记，不会产生多余的大屏记录。
const requirePairing = computed(() => route.query.preview !== '1' && (route.query.pair === '1' || !!localStorage.getItem('xcpc_screen_id')))
const bootPhase = ref<'checking' | 'pairing' | 'ready'>('checking')
const pairCode = ref('')
const pairedScene = ref<string>((route.query.scene as string) || '')
const pairedName = ref<string>(localStorage.getItem('xcpc_screen_name') || '主会场大屏')

// Ctrl+Alt+S PIN settings
const showPinPrompt = ref(false)
const pinInput = ref('')
const pinError = ref('')
const showSettings = ref(false)

provide('screenParticlesEnabled', particlesEnabled)
// 子页面的 canvas 动效需要按「缩放比例 × 设备像素比」设置分辨率，否则 4K 屏发糊
provide('screenScale', scale)
provide('screenPairedScene', pairedScene)
provide('screenPairedName', pairedName)
// 控制台下发的特效开关、滚榜/颁奖进度版本号、大屏插播（大屏不登录，靠轮询获得；预览时由实时通道补充）
const screenEffects = ref<Record<string, boolean>>({})
const ceremonyRev = ref('')
const screenMessage = ref<{ id: string; title?: string; content: string } | null>(null)
provide('screenEffects', screenEffects)
provide('screenCeremonyRev', ceremonyRev)
provide('screenMessage', screenMessage)
// 大屏播控：屏组节目单当前项、插播、紧急广播、赞助商（未加入屏组时为空，沿用单屏场景）
const screenControl = ref<any>(null)
provide('screenControl', screenControl)
const shownMessageIds = new Set<string>()
let msgTimer: ReturnType<typeof setTimeout> | null = null
function showMessage(m: { id: string; title?: string; content: string } | null | undefined, persistent: boolean) {
  if (!m) {
    if (persistent) screenMessage.value = null
    return
  }
  if (persistent) {
    screenMessage.value = m
    return
  }
  if (shownMessageIds.has(m.id)) return
  shownMessageIds.add(m.id)
  screenMessage.value = m
  if (msgTimer) clearTimeout(msgTimer)
  msgTimer = setTimeout(() => { screenMessage.value = null }, 15000)
}

let cursorTimer: ReturnType<typeof setTimeout> | null = null
let pollTimer: ReturnType<typeof setInterval> | null = null

function updateScale() {
  const sx = window.innerWidth / DESIGN_W
  const sy = window.innerHeight / DESIGN_H
  scale.value = fitMode.value === 'cover' ? Math.max(sx, sy) : Math.min(sx, sy)
}

function onMouseMove() {
  cursorHidden.value = false
  if (cursorTimer) clearTimeout(cursorTimer)
  cursorTimer = setTimeout(() => {
    cursorHidden.value = true
  }, 3000)
}

function onKeydown(ev: KeyboardEvent) {
  if (ev.ctrlKey && ev.altKey && (ev.key === 's' || ev.key === 'S')) {
    ev.preventDefault()
    pinInput.value = ''
    pinError.value = ''
    showPinPrompt.value = true
  }
}

async function initScreenLifecycle() {
  await contest.refreshContests()
  await contest.syncServerClock()
  realtime.connect()

  if (route.query.contest_id && typeof route.query.contest_id === 'string') {
    contest.setCurrentContest(route.query.contest_id)
  }

  if (!requirePairing.value) {
    bootPhase.value = 'ready'
    return
  }

  try {
    // 记住本机大屏 ID：刷新或重启后沿用同一 ID，已配对的大屏会直接恢复（08 §1）
    const reg = await api.post<{ id: string; pair_code: string; screen_token?: string }>(
      '/api/v1/screens/register',
      {
        id: localStorage.getItem('xcpc_screen_id') || undefined,
        screen_type: route.path.includes('command') ? 'command' : 'venue',
        resolution: `${window.screen.width * (window.devicePixelRatio || 1)}×${window.screen.height * (window.devicePixelRatio || 1)}`,
      },
      { headers: screenHeaders() },
    )
    localStorage.setItem('xcpc_screen_id', reg.id)
    // 大屏凭据只在首次注册时下发一次
    if (reg.screen_token) setScreenCred(reg.screen_token)
    pairCode.value = reg.pair_code
    bootPhase.value = 'pairing'
    // 配对后继续轮询：场景、特效、滚榜进度、插播都从这里获得，同时让控制台看到“在线”
    const poll = async () => {
      try {
        const st = await api.get<any>(`/api/v1/screens/poll/${encodeURIComponent(reg.id)}`, { headers: screenHeaders() })
        if (st.paired) {
          if (st.contest_id && st.contest_id !== contest.currentContestId) contest.setCurrentContest(st.contest_id)
          screenControl.value = st.control || null
          const groupScene = st.control?.showing?.scene
          if (groupScene) pairedScene.value = groupScene
          else if (st.current_scene) pairedScene.value = st.current_scene
          if (st.name && st.name !== pairedName.value) {
            pairedName.value = st.name
            localStorage.setItem('xcpc_screen_name', st.name)
          }
          if (st.effects) screenEffects.value = st.effects
          if (st.ceremony_rev !== undefined) ceremonyRev.value = st.ceremony_rev
          if (st.message) showMessage(st.message, true)
          else if (st.broadcast && st.control?.group?.events?.broadcast !== false) showMessage({ id: st.broadcast.id, title: st.broadcast.title, content: st.broadcast.content }, false)
          else if (screenMessage.value && !shownMessageIds.has(screenMessage.value.id)) screenMessage.value = null
          bootPhase.value = 'ready'
        } else if (bootPhase.value === 'ready') {
          // 控制台解除了配对：回到配对画面
          bootPhase.value = 'pairing'
          pairCode.value = st.pair_code || pairCode.value
        }
      } catch (e: any) {
        if (e?.status === 404) window.location.reload()
        else if (e?.status === 401) {
          // 凭据失效（例如本机存储被清理）：作为新大屏重新注册
          localStorage.removeItem('xcpc_screen_id')
          setScreenCred('')
          window.location.reload()
        }
      }
    }
    pollTimer = setInterval(poll, 2000)
    poll()
  } catch {
    bootPhase.value = 'ready'
  }
}

function verifyPin() {
  if (pinInput.value === screenPin.value) {
    showPinPrompt.value = false
    showSettings.value = true
  } else {
    pinError.value = '口令不正确，请重试'
  }
}

function saveSettings() {
  localStorage.setItem('xcpc_screen_particles', particlesEnabled.value ? '1' : '0')
  localStorage.setItem('xcpc_screen_fit', fitMode.value)
  updateScale()
  if (screenPin.value.trim()) {
    localStorage.setItem('xcpc_screen_pin', screenPin.value.trim())
  }
  showSettings.value = false
}

async function unpairScreen() {
  const sid = localStorage.getItem('xcpc_screen_id')
  if (sid) {
    try {
      await api.post(`/api/v1/screens/${encodeURIComponent(sid)}/self-unpair`, {}, { headers: screenHeaders() })
    } catch {
      // 服务器不可达或凭据已失效：本机照样清掉，重新登记为新大屏
    }
  }
  localStorage.removeItem('xcpc_screen_id')
  localStorage.removeItem('xcpc_screen_name')
  setScreenCred('')
  showSettings.value = false
  window.location.search = '?pair=1'
}

onMounted(() => {
  updateScale()
  window.addEventListener('resize', updateScale)
  window.addEventListener('mousemove', onMouseMove)
  window.addEventListener('keydown', onKeydown)
  onMouseMove()
  initScreenLifecycle()

  realtime.on('screen', (payload) => {
    // 控制台可能只切换某一块屏：带了 screen_id 且不是本机时忽略（空或 all 表示全部大屏）
    const target = payload?.screen_id
    const mine = localStorage.getItem('xcpc_screen_id') || ''
    if (target && target !== 'all' && target !== mine) return
    if (payload?.scene) pairedScene.value = payload.scene
    if (payload?.contest_id) contest.setCurrentContest(payload.contest_id)
    if (payload?.ceremony_rev) ceremonyRev.value = payload.ceremony_rev
    if (payload?.effects && Object.keys(payload.effects).length) screenEffects.value = payload.effects
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateScale)
  window.removeEventListener('mousemove', onMouseMove)
  window.removeEventListener('keydown', onKeydown)
  if (cursorTimer) clearTimeout(cursorTimer)
  if (pollTimer) clearInterval(pollTimer)
  if (msgTimer) clearTimeout(msgTimer)
})
</script>

<template>
  <div class="xh-screen-viewport" :class="{ 'hide-cursor': cursorHidden }">
    <div
      class="xh-screen-stage"
      :style="{
        transform: `translate(-50%, -50%) scale(${scale})`,
      }"
    >
      <div v-if="!realtime.connected && realtime.everConnected" class="screen-reconnect-pill">
        <span class="dot" />
        <span>重连中</span>
      </div>

      <div v-if="bootPhase === 'pairing'" class="pairing-stage">
        <div class="pair-card">
          <img src="/brand/xcpc-logo.png" alt="XCPC Hub" class="pair-logo" />
          <h1>大屏配对</h1>
          <p>请在控制台「滚榜与颁奖」中输入下方 6 位配对码。</p>
          <div class="code-boxes">
            <span v-for="(ch, i) in (pairCode || '------').split('')" :key="i" class="digit">{{ ch }}</span>
          </div>
          <div class="pair-foot">
            <Monitor :size="15" />
            <span>按 Ctrl + Alt + S 打开本机设置</span>
          </div>
        </div>
      </div>

      <RouterView v-else />
    </div>

    <NModal v-model:show="showPinPrompt">
      <div class="pin-card">
        <h3><Settings :size="18" /> 管理口令</h3>
        <p>输入口令后可修改本机设置。</p>
        <NInput
          v-model:value="pinInput"
          type="password"
          aria-label="管理口令"
          @keydown.enter="verifyPin"
        />
        <div v-if="pinError" class="pin-err">{{ pinError }}</div>
        <div class="pin-actions">
          <button type="button" class="xh-btn" @click="showPinPrompt = false">取消</button>
          <button type="button" class="xh-btn xh-btn-primary" @click="verifyPin">验证口令</button>
        </div>
      </div>
    </NModal>

    <NModal v-model:show="showSettings">
      <div class="pin-card">
        <h3>大屏设置</h3>
        <div class="setting-row">
          <span>背景与一血动效</span>
          <NSwitch v-model:value="particlesEnabled" />
        </div>
        <div class="setting-row">
          <span>画面适配</span>
          <NRadioGroup v-model:value="fitMode" size="small">
            <NRadioButton value="contain">完整显示</NRadioButton>
            <NRadioButton value="cover">铺满裁切</NRadioButton>
          </NRadioGroup>
        </div>
        <div class="setting-row">
          <span>大屏名称</span>
          <NInput class="w-[200px]!" v-model:value="pairedName" />
        </div>
        <div class="setting-row">
          <span>管理口令</span>
          <NInput class="w-[200px]!" v-model:value="screenPin" type="password" />
        </div>
        <div class="pin-actions">
          <button type="button" class="xh-btn xh-btn-danger" @click="unpairScreen">解除配对</button>
          <button type="button" class="xh-btn xh-btn-primary" @click="saveSettings">保存设置</button>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
/* 留边区域与画布使用同一深蓝底色，非 16:9 屏幕看起来是一整块屏 */
.xh-screen-viewport {
  position: fixed;
  inset: 0;
  background: radial-gradient(ellipse at 50% 0%, #0a2252 0%, #061433 45%, #030a1a 100%), #030a1a;
  overflow: hidden;
  user-select: none;
}
.xh-screen-viewport.hide-cursor {
  cursor: none;
}
.xh-screen-stage {
  position: absolute;
  top: 50%;
  left: 50%;
  width: 1920px;
  height: 1080px;
  transform-origin: center center;
  background: radial-gradient(ellipse at 50% 0%, #0a2252 0%, #061433 45%, #030a1a 100%);
  color: #e6f1ff;
  overflow: hidden;
}
.screen-reconnect-pill {
  position: absolute;
  top: 20px;
  right: 28px;
  z-index: 90;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.72);
  border: 1px solid rgba(148, 163, 184, 0.25);
  color: #cbd5e1;
  font-size: 14px;
}
.screen-reconnect-pill .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #94a3b8;
}
.pairing-stage {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: radial-gradient(circle at 50% 24%, rgba(37, 99, 235, 0.22), transparent 62%), #090e1a;
}
.pair-card {
  padding: 56px 72px;
  border-radius: 28px;
  background: rgba(15, 23, 42, 0.78);
  border: 1px solid rgba(148, 163, 184, 0.2);
  text-align: center;
  max-width: 860px;
}
.pair-logo {
  width: 72px;
  height: 72px;
  border-radius: 18px;
  margin-bottom: 20px;
}
.pair-card h1 {
  margin: 0 0 12px;
  font-size: 40px;
  font-weight: 700;
  color: #f8fafc;
}
.pair-card p {
  margin: 0 0 36px;
  font-size: 20px;
  color: #94a3b8;
}
.code-boxes {
  display: inline-flex;
  gap: 16px;
  margin-bottom: 32px;
}
.digit {
  width: 84px;
  height: 104px;
  border-radius: 16px;
  background: rgba(30, 41, 59, 0.9);
  border: 2px solid rgba(59, 130, 246, 0.5);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-family: var(--font-mono);
  font-size: 54px;
  font-weight: 800;
  color: #60a5fa;
}
.pair-foot {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 15px;
  color: #64748b;
}
.pin-card {
  width: 420px;
  background: var(--bg-surface);
  color: var(--fg-1);
  border-radius: 14px;
  padding: 22px 24px;
  border: 1px solid var(--line);
}
.pin-card h3 {
  margin: 0 0 8px;
  font-size: 16px;
  display: flex;
  align-items: center;
  gap: 8px;
}
.pin-card p {
  margin: 0 0 14px;
  font-size: 13px;
  color: var(--fg-2);
}
.pin-err {
  margin-top: 8px;
  font-size: 12px;
  color: var(--danger);
}
.setting-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  font-size: 13.5px;
}
.pin-actions {
  margin-top: 18px;
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
</style>
