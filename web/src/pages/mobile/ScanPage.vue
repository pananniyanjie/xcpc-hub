<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { BrowserMultiFormatReader } from '@zxing/browser'
import { NInput, useMessage } from 'naive-ui'
import { Check, Keyboard, Monitor } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useSessionStore } from '@/app/stores/session'
import { BALLOON_STATUS_LABELS } from '@/app/i18n/enums'
import HoldButton from '@/components/HoldButton.vue'

const router = useRouter()
const contest = useContestStore()
const notify = useNotifyStore()
const session = useSessionStore()
const message = useMessage()

const videoRef = ref<HTMLVideoElement | null>(null)
const manualCode = ref('')
interface ScanResult {
  parsed: { type: string; contest_id: string }
  entity?: { id?: string; seat_code?: string; team_name?: string; status?: string }
  destination_navigation?: { seat_code?: string; room_name?: string }
}

const codeTitles: Record<string, string> = {
  BAL: '气球小票',
  PRT: '代码打印单',
  SET: '机位桌签',
  DEV: '设备码',
  TEM: '参赛证',
  AWD: '获奖证书',
}

const resolvedCard = ref<ScanResult | null>(null)
const scanError = ref('')
const reading = ref(false)
const confirming = ref(false)
let lastCode = ''
const canConfirmDelivery = computed(() =>
  resolvedCard.value?.parsed.type === 'BAL' &&
  Boolean(resolvedCard.value.entity?.id) &&
  resolvedCard.value.entity?.status !== 'DELIVERED' &&
  session.hasPerm('balloon.deliver')
)
const camError = ref('')

let readerControls: any = null

async function startCamera() {
  if (!videoRef.value) return
  try {
    const codeReader = new BrowserMultiFormatReader()
    readerControls = await codeReader.decodeFromVideoDevice(undefined, videoRef.value, (result) => {
      if (result) {
        const txt = result.getText()
        if (txt && txt !== lastCode && !resolvedCard.value && !webLogin.value && !reading.value) {
          navigator.vibrate?.(50)
          resolveScanCode(txt)
        }
      }
    })
  } catch {
    camError.value = '无法打开摄像头，请检查权限或粘贴二维码内容。'
  }
}

/* 电脑端扫码登录：XCPC1:WEBLOGIN:<sid> —— 扫描后先告知电脑端“已扫描”，确认后电脑端以本账号登录 */
const webLogin = ref<{ sid: string; busy: boolean } | null>(null)
const WEBLOGIN_PREFIX = 'XCPC1:WEBLOGIN:'
async function startWebLogin(code: string) {
  const sid = code.slice(WEBLOGIN_PREFIX.length).trim()
  lastCode = code
  scanError.value = ''
  resolvedCard.value = null
  reading.value = true
  try {
    await api.post(`/api/v1/auth/qr-session/${encodeURIComponent(sid)}/scan`, { confirm: false })
    webLogin.value = { sid, busy: false }
  } catch (err: any) {
    scanError.value = err?.message || '登录二维码已失效，请在电脑上刷新后重新扫描。'
  } finally {
    reading.value = false
  }
}
async function confirmWebLogin() {
  const w = webLogin.value
  if (!w || w.busy) return
  w.busy = true
  try {
    await api.post(`/api/v1/auth/qr-session/${encodeURIComponent(w.sid)}/scan`, { confirm: true })
    message.success('电脑端已登录')
    webLogin.value = null
    manualCode.value = ''
  } catch (err: any) {
    message.error(err?.message || '确认失败，请在电脑上刷新二维码后重试')
    w.busy = false
  }
}
function cancelWebLogin() {
  webLogin.value = null
  manualCode.value = ''
}

async function resolveScanCode(code: string) {
  const trimmed = code.trim()
  if (trimmed.startsWith(WEBLOGIN_PREFIX)) {
    if (!reading.value && !webLogin.value) startWebLogin(trimmed)
    return
  }
  const contestId = contest.currentContestId
  if (!trimmed || !contestId || reading.value || confirming.value) return
  reading.value = true
  lastCode = trimmed
  scanError.value = ''
  resolvedCard.value = null
  try {
    const result = await api.post<ScanResult>('/api/v1/staff/scan/resolve', { code: trimmed, contest_id: contestId })
    if (contestId !== contest.currentContestId) return
    if (result.parsed?.contest_id !== contestId) {
      scanError.value = '请扫描本赛事的二维码。'
      return
    }
    // 气球小票：直接进入送达定位页（原型 ③）
    if (result.parsed?.type === 'BAL' && result.entity?.id && session.hasPerm(['balloon.deliver', 'balloon.view'])) {
      router.push(`/m/balloon/${encodeURIComponent(result.entity.id)}`)
      return
    }
    resolvedCard.value = result
  } catch (err: any) {
    if (contestId !== contest.currentContestId) return
    scanError.value = err?.status === 400
      ? '无法识别二维码，请确认是本赛事的二维码。'
      : err?.message || '识别失败，请稍后重试。'
  } finally {
    reading.value = false
  }
}

async function executeScanAction() {
  const balloon = resolvedCard.value?.entity
  if (!canConfirmDelivery.value || !balloon?.id || confirming.value) return
  confirming.value = true
  const path = `/api/v1/balloons/${encodeURIComponent(balloon.id)}/delivered`
  try {
    await api.post(path, {})
    message.success('已确认气球送达')
    clearScan()
  } catch (err: any) {
    if (err?.status === 0 || !navigator.onLine) {
      notify.enqueueOfflineAction({ label: '气球送达', method: 'POST', path, body: {} })
      message.warning('已记录送达，联网后自动同步')
      clearScan()
    } else {
      message.error(err?.message || '送达确认失败，请重试')
    }
  } finally {
    confirming.value = false
  }
}

function clearScan() {
  resolvedCard.value = null
  scanError.value = ''
  manualCode.value = ''
}

watch(() => contest.currentContestId, () => {
  clearScan()
  lastCode = ''
})
onMounted(startCamera)
onBeforeUnmount(() => {
  readerControls?.stop?.()
})
</script>

<template>
  <div>
  <div class="m-header">
    <h1>扫码</h1>
    <div class="sub">识别气球小票、打印单、桌签、设备码、参赛证与电脑登录码</div>
  </div>
  <div class="scan-page m-pad">
    <div class="cam-box">
      <video ref="videoRef" class="cam-video" muted playsinline autoplay />
      <div class="scan-frame" />
      <div v-if="camError" class="cam-fallback">{{ camError }}</div>
    </div>

    <div v-if="webLogin" class="m-card result-card">
      <div class="r-title flex items-center gap-2"><Monitor :size="16" />在电脑上登录 XCPC Hub？</div>
      <p class="text-[13px] text-ink-3">将以 <b class="text-ink-1">{{ session.displayName }}</b> 的身份登录。不是你本人发起的请点“取消”。</p>
      <div class="r-btns">
        <button type="button" class="btn m-btn grow" :disabled="webLogin.busy" @click="cancelWebLogin">取消</button>
        <button type="button" class="btn btn-primary m-btn grow" :disabled="webLogin.busy" @click="confirmWebLogin">
          <Check :size="15" /> 确认登录
        </button>
      </div>
    </div>

    <div v-if="resolvedCard" class="m-card result-card">
      <div class="r-title">{{ codeTitles[resolvedCard.parsed.type] || '现场二维码' }}</div>
      <p v-if="resolvedCard.destination_navigation?.seat_code || resolvedCard.entity?.seat_code">
        {{ resolvedCard.destination_navigation?.room_name }}
        {{ resolvedCard.destination_navigation?.seat_code || resolvedCard.entity?.seat_code }}
      </p>
      <p v-if="resolvedCard.entity?.team_name">{{ resolvedCard.entity.team_name }}</p>
      <p v-if="resolvedCard.parsed.type === 'BAL' && resolvedCard.entity?.status">
        {{ BALLOON_STATUS_LABELS[resolvedCard.entity.status] || '状态待确认' }}
      </p>
      <div class="r-btns">
        <button type="button" class="btn m-btn grow" :disabled="confirming" @click="clearScan">继续扫码</button>
        <HoldButton v-if="canConfirmDelivery" class="btn btn-primary m-btn grow" :disabled="confirming" @confirm="executeScanAction">
          <Check :size="15" /> 长按确认送达
        </HoldButton>
      </div>
    </div>

    <div v-if="scanError" class="alert alert-danger" role="status">{{ scanError }}</div>

    <div class="m-card manual-card">
      <div class="m-lbl"><Keyboard :size="14" /> 二维码内容</div>
      <div class="m-row">
        <NInput v-model:value="manualCode" aria-label="二维码内容" @keydown.enter="resolveScanCode(manualCode)" />
        <button type="button" class="btn btn-primary shrink-0" :disabled="reading || confirming" @click="resolveScanCode(manualCode)">识别</button>
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.scan-page { display: flex; flex-direction: column; gap: 12px; }
.scan-page > .m-card { margin-bottom: 0; }
.cam-box { position: relative; aspect-ratio: 4 / 3; background: #090e1a; overflow: hidden; border-radius: 14px; }
.cam-video { width: 100%; height: 100%; object-fit: cover; }
.scan-frame {
  position: absolute;
  inset: 18%;
  border: 2px solid rgba(59, 130, 246, 0.85);
  border-radius: 14px;
  box-shadow: 0 0 0 999px rgba(9, 14, 26, 0.35);
  pointer-events: none;
}
.cam-fallback {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
  text-align: center;
  color: #cbd5e1;
  font-size: 13px;
  background: rgba(9, 14, 26, 0.85);
}
.result-card, .manual-card { padding: 14px 16px; display: flex; flex-direction: column; gap: 8px; }
.r-title { font-size: 15px; font-weight: 700; }
.r-btns, .m-row { display: flex; gap: 8px; }
.m-lbl { font-size: 12.5px; color: var(--text-2); display: flex; align-items: center; gap: 6px; }
</style>
