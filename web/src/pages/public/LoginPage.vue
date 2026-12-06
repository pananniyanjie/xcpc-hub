<script setup lang="ts">
/**
 * 工作人员登录（原型 prototype/login.html）
 * 左侧品牌插画（不展示任何赛事数据），右侧账号密码登录；右上角折角切换“扫码登录”：
 * 电脑端展示二维码 → 已登录的手机在“扫码”中扫描并确认 → 电脑端自动登录。
 * 输错密码时显示剩余次数（服务端限制 5 次，超过锁定 5 分钟）；可选“在本设备上保持登录 7 天”。
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NButton, NCheckbox, NInput, NPopover } from 'naive-ui'
import { ArrowLeft, Eye, EyeOff, Lock, QrCode, RefreshCw, Smartphone, User, XCircle, CheckCircle2, KeyRound } from 'lucide-vue-next'
import QRCode from 'qrcode'
import { api } from '@/app/api/client'
import { useSessionStore } from '@/app/stores/session'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()

const mode = ref<'password' | 'qr' | 'card'>('password')
const username = ref('')
const password = ref('')
const showPw = ref(false)
const remember = ref(true)
const loading = ref(false)
const error = ref('')
const pwError = ref(false)
const demoAccounts = ref<{ username: string; password: string; label: string }[]>([])

function goHome() {
  const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : session.defaultHome
  router.replace(redirect)
}

onMounted(async () => {
  if (route.query.error === 'qr_expired') error.value = '登录卡二维码已失效，请联系协调员重新打印'
  try {
    const st = await api.get<{ demo_enabled: boolean; accounts: any[] }>('/api/v1/auth/demo-status')
    demoAccounts.value = st.demo_enabled && Array.isArray(st.accounts) ? st.accounts : []
  } catch {
    demoAccounts.value = []
  }
})

async function submitLogin() {
  error.value = ''
  pwError.value = false
  if (!username.value.trim() || !password.value) {
    error.value = '请输入账号和密码'
    pwError.value = !password.value
    return
  }
  loading.value = true
  try {
    await session.login(username.value.trim(), password.value, remember.value)
    goHome()
  } catch (err: any) {
    error.value = err?.message || '登录失败，请稍后重试'
    pwError.value = true
    password.value = ''
  } finally {
    loading.value = false
  }
}

/* ---------------- 扫码登录 ---------------- */
const qrSvg = ref('')
const qrSid = ref('')
const qrStatus = ref<'loading' | 'pending' | 'scanned' | 'expired' | 'error'>('loading')
const qrScannedBy = ref('')
const qrLeft = ref(0)
let pollTimer: ReturnType<typeof setInterval> | null = null
let tickTimer: ReturnType<typeof setInterval> | null = null

function stopQr() {
  if (pollTimer) clearInterval(pollTimer)
  if (tickTimer) clearInterval(tickTimer)
  pollTimer = tickTimer = null
}
async function startQr() {
  stopQr()
  qrStatus.value = 'loading'
  qrScannedBy.value = ''
  try {
    const res = await api.post<{ session_id: string; qr_text: string; expires_in: number }>('/api/v1/auth/qr-session', {})
    qrSid.value = res.session_id
    qrLeft.value = res.expires_in
    qrSvg.value = await QRCode.toString(res.qr_text, { type: 'svg', margin: 0, errorCorrectionLevel: 'M', color: { dark: '#101828', light: '#ffffff' } })
    qrStatus.value = 'pending'
    tickTimer = setInterval(() => {
      qrLeft.value = Math.max(0, qrLeft.value - 1)
      if (qrLeft.value === 0) {
        qrStatus.value = 'expired'
        stopQr()
      }
    }, 1000)
    pollTimer = setInterval(pollQr, 1500)
  } catch {
    qrStatus.value = 'error'
  }
}
async function pollQr() {
  if (!qrSid.value) return
  try {
    const res = await api.get<{ status: string; scanned_by?: string; token?: string }>(`/api/v1/auth/qr-session/${qrSid.value}`)
    if (res.status === 'approved' && res.token) {
      stopQr()
      await session.loginWithToken(res.token, remember.value)
      goHome()
    } else if (res.status === 'scanned') {
      qrStatus.value = 'scanned'
      qrScannedBy.value = res.scanned_by || ''
    } else if (res.status === 'expired') {
      qrStatus.value = 'expired'
      stopQr()
    }
  } catch {
    // 网络抖动时下次轮询再试
  }
}
watch(mode, (m) => {
  error.value = ''
  if (m === 'qr') startQr()
  else stopQr()
})
onBeforeUnmount(stopQr)
const qrLeftText = computed(() => `${Math.floor(qrLeft.value / 60)}:${String(qrLeft.value % 60).padStart(2, '0')}`)

/* ---------------- 登录卡 ---------------- */
const cardCode = ref('')
async function submitCard() {
  error.value = ''
  if (!cardCode.value.trim()) {
    error.value = '请填写登录卡上的编号'
    return
  }
  loading.value = true
  try {
    await session.qrLogin(cardCode.value.trim())
    goHome()
  } catch (err: any) {
    error.value = err?.message || '登录卡无效，请联系协调员'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="lg">
    <!-- 品牌插画 -->
    <div class="art" aria-hidden="true">
      <div class="brand"><span class="brand-logo">X</span>XCPC Hub</div>
      <div class="center">
        <h2>让每一场程序设计竞赛<br />都井然有序</h2>
        <p>报名、排座、监考、气球、颁奖，所有工作人员在同一个平台协同。</p>
        <div class="illu">
          <div class="card0 a">
            <small>机位实时状态</small>
            <div class="mini"><i v-for="n in 16" :key="n" :class="{ w: n === 4, o: n === 13 }" /></div>
          </div>
          <div class="card0 b"><small>气球派送</small><div class="flex items-center gap-1.5 pt-1"><i class="dot" /><i class="dot" /><i class="dot off" /></div></div>
          <div class="card0 c"><small>赛程控制</small><div class="bar"><i /></div></div>
        </div>
      </div>
      <div class="foot">XCPC 程序设计竞赛协同平台</div>
    </div>

    <div class="form-side">
      <div class="box">
        <div class="panel">
          <button
            v-if="mode === 'password'"
            type="button"
            class="switch-mode"
            title="扫码登录"
            aria-label="切换到扫码登录"
            @click="mode = 'qr'"
          >
            <QrCode :size="22" />
          </button>

          <!-- 账号密码 -->
          <div v-if="mode === 'password'">
            <h1>工作人员登录</h1>
            <div class="sub">使用组委会分配的账号登录</div>
            <form class="flex flex-col gap-4" @submit.prevent="submitLogin">
              <div v-if="error" class="alert alert-danger" role="alert"><XCircle :size="16" class="mt-0.5 flex-none" /><span>{{ error }}</span></div>
              <div class="flex flex-col gap-1.5">
                <label class="text-[13px] font-medium" for="lg-u">账号</label>
                <NInput id="lg-u" v-model:value="username" size="large" placeholder="账号或手机号" :input-props="{ autocomplete: 'username' }">
                  <template #prefix><User :size="16" class="text-ink-4" /></template>
                </NInput>
              </div>
              <div class="flex flex-col gap-1.5">
                <div class="flex items-center justify-between">
                  <label class="text-[13px] font-medium" for="lg-p">密码</label>
                  <NPopover trigger="click" placement="top-end">
                    <template #trigger><button type="button" class="link text-[13px]">忘记密码</button></template>
                    <div class="max-w-[220px]! text-[13px]">请联系赛事管理员在“账号与权限”中为你重置密码。</div>
                  </NPopover>
                </div>
                <NInput
                  id="lg-p"
                  v-model:value="password"
                  size="large"
                  :type="showPw ? 'text' : 'password'"
                  placeholder="请输入密码"
                  :status="pwError ? 'error' : undefined"
                  :input-props="{ autocomplete: 'current-password' }"
                >
                  <template #prefix><Lock :size="16" class="text-ink-4" /></template>
                  <template #suffix>
                    <button type="button" class="eye" :aria-label="showPw ? '隐藏密码' : '显示密码'" @click="showPw = !showPw">
                      <EyeOff v-if="showPw" :size="16" /><Eye v-else :size="16" />
                    </button>
                  </template>
                </NInput>
              </div>
              <NCheckbox v-model:checked="remember">在本设备上保持登录 7 天</NCheckbox>
              <NButton class="h-[46px]!" type="primary" size="large" block attr-type="submit" :loading="loading">
                {{ loading ? '登录中…' : '登录' }}
              </NButton>
            </form>
            <button type="button" class="link mt-4 inline-flex items-center gap-1 text-[13px]" @click="mode = 'card'">
              <KeyRound :size="14" />使用登录卡
            </button>
          </div>

          <!-- 扫码 -->
          <div v-else-if="mode === 'qr'" class="qr-box">
            <h1 class="qr-title">扫码登录</h1>
            <div class="sub mb-0">在已登录的手机上，点击底部“扫码”</div>
            <div class="qr">
              <div v-if="qrStatus === 'pending'" class="scanline" />
              <!-- eslint-disable-next-line vue/no-v-html -- 由 qrcode 库本地生成的 SVG -->
              <div v-if="qrSvg && qrStatus !== 'loading' && qrStatus !== 'error'" class="qr-svg" :class="{ faded: qrStatus !== 'pending' }" v-html="qrSvg" />
              <div v-if="qrStatus === 'scanned'" class="qr-over">
                <CheckCircle2 :size="36" class="text-ok" />
                <div class="mt-2 text-[13px] font-medium">已扫描</div>
                <div class="text-xs text-ink-3">{{ qrScannedBy ? `${qrScannedBy}，` : '' }}请在手机上确认登录</div>
              </div>
              <div v-else-if="qrStatus === 'expired' || qrStatus === 'error'" class="qr-over">
                <div class="text-[13px] font-medium">{{ qrStatus === 'expired' ? '二维码已过期' : '二维码生成失败' }}</div>
                <NButton size="small" class="mt-2" @click="startQr"><template #icon><RefreshCw :size="14" /></template>刷新</NButton>
              </div>
              <div v-else-if="qrStatus === 'loading'" class="qr-over text-[13px] text-ink-3">正在生成…</div>
            </div>
            <div class="text-[13px] text-ink-3">
              <template v-if="qrStatus === 'pending'">二维码 <span class="num">{{ qrLeftText }}</span> 内有效 · <button type="button" class="link" @click="startQr">刷新</button></template>
              <template v-else-if="qrStatus === 'scanned'"><Smartphone :size="14" class="inline align-[-2px]" /> 等待手机确认</template>
            </div>
            <NCheckbox v-model:checked="remember" class="mt-3">在本设备上保持登录 7 天</NCheckbox>
            <div>
              <NButton text class="mt-4" @click="mode = 'password'"><template #icon><ArrowLeft :size="15" /></template>使用账号密码登录</NButton>
            </div>
          </div>

          <!-- 登录卡 -->
          <div v-else>
            <h1>登录卡登录</h1>
            <div class="sub">填写协调员发放的登录卡上的编号</div>
            <form class="flex flex-col gap-4" @submit.prevent="submitCard">
              <div v-if="error" class="alert alert-danger" role="alert"><XCircle :size="16" class="mt-0.5 flex-none" /><span>{{ error }}</span></div>
              <NInput v-model:value="cardCode" size="large" placeholder="登录卡编号" aria-label="登录卡编号" />
              <NButton class="h-[46px]!" type="primary" size="large" block attr-type="submit" :loading="loading">登录</NButton>
            </form>
            <NButton text class="mt-4" @click="mode = 'password'"><template #icon><ArrowLeft :size="15" /></template>使用账号密码登录</NButton>
          </div>
        </div>

        <div v-if="demoAccounts.length && mode === 'password'" class="demo-bar">
          演示账号：
          <button v-for="acc in demoAccounts" :key="acc.username" type="button" @click="username = acc.username; password = acc.password">{{ acc.label }}</button>
        </div>
        <div class="mt-5 text-center">
          <RouterLink to="/" class="text-[13px] text-ink-3 hover:text-ink-1">返回赛事主页</RouterLink>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lg { display: grid; grid-template-columns: 1.1fr 1fr; min-height: 100vh; background: var(--bg-surface); }
.art {
  position: relative; overflow: hidden; color: #fff; padding: 48px 56px; display: flex; flex-direction: column;
  background: radial-gradient(ellipse at 20% 10%, #3d7bff 0%, #1d3fa8 45%, #0f1d4d 100%);
}
.art::before {
  content: ""; position: absolute; inset: 0;
  background-image: linear-gradient(rgba(255, 255, 255, 0.07) 1px, transparent 1px), linear-gradient(90deg, rgba(255, 255, 255, 0.07) 1px, transparent 1px);
  background-size: 36px 36px; mask-image: radial-gradient(ellipse at 40% 50%, #000 30%, transparent 75%);
}
.brand { position: relative; display: flex; align-items: center; gap: 12px; font-size: 18px; font-weight: 600; }
.brand-logo { width: 34px; height: 34px; border-radius: 9px; background: #fff; color: var(--brand-600); display: grid; place-items: center; font-size: 16px; font-weight: 700; }
.center { position: relative; margin: auto 0; }
.art h2 { font-size: 36px; line-height: 1.3; margin: 0 0 14px; font-weight: 600; }
.art p { margin: 0; opacity: 0.75; font-size: 16px; max-width: 420px; }
.illu { position: relative; margin-top: 48px; height: 220px; }
.card0 { position: absolute; background: rgba(255, 255, 255, 0.1); border: 1px solid rgba(255, 255, 255, 0.18); backdrop-filter: blur(6px); border-radius: 14px; padding: 14px 16px; }
.card0.a { left: 0; top: 10px; width: 260px; animation: float 6s ease-in-out infinite; }
.card0.b { left: 220px; top: 120px; width: 200px; animation: float 6s ease-in-out -2s infinite; }
.card0.c { left: 400px; top: 20px; width: 150px; animation: float 6s ease-in-out -4s infinite; }
@keyframes float { 50% { transform: translateY(-10px); } }
@media (prefers-reduced-motion: reduce) { .card0 { animation: none !important; } }
.mini { display: grid; grid-template-columns: repeat(8, 1fr); gap: 4px; margin-top: 10px; }
.mini i { height: 12px; border-radius: 3px; background: rgba(18, 183, 106, 0.85); }
.mini i.w { background: #f79009; }
.mini i.o { background: rgba(255, 255, 255, 0.25); }
.card0 small { opacity: 0.7; font-size: 12px; }
.dot { width: 18px; height: 22px; border-radius: 50% 50% 50% 50% / 45% 45% 55% 55%; background: #f04438; display: inline-block; }
.dot:nth-child(2) { background: #fdb022; }
.dot.off { background: rgba(255, 255, 255, 0.3); }
.bar { margin-top: 12px; height: 6px; border-radius: 3px; background: rgba(255, 255, 255, 0.2); overflow: hidden; }
.bar i { display: block; width: 62%; height: 100%; background: #fff; }
.foot { position: relative; font-size: 13px; opacity: 0.6; }

.form-side { display: flex; align-items: center; justify-content: center; padding: 48px; }
.box { width: 380px; max-width: 100%; }
.panel { position: relative; background: var(--bg-surface); border: 1px solid var(--border); border-radius: 16px; padding: 32px; box-shadow: var(--shadow-lg); }
.panel h1 { font-size: 26px; margin: 0 0 6px; font-weight: 600; }
.sub { color: var(--text-3); margin-bottom: 28px; }
.switch-mode { position: absolute; top: 0; right: 0; width: 64px; height: 64px; border: 0; background: transparent; cursor: pointer; overflow: hidden; border-radius: 0 16px 0 0; padding: 0; }
.switch-mode::before { content: ""; position: absolute; top: 0; right: 0; border-style: solid; border-width: 0 64px 64px 0; border-color: transparent var(--brand-50) transparent transparent; }
.switch-mode svg { position: absolute; top: 10px; right: 10px; color: var(--brand-500); }
.switch-mode:hover::before { border-right-color: var(--brand-100); }
.eye { border: 0; background: transparent; color: var(--text-4); cursor: pointer; display: grid; place-items: center; padding: 0; }
.eye:hover { color: var(--text-2); }
.link { border: 0; background: transparent; padding: 0; color: var(--brand-600); cursor: pointer; }
.link:hover { text-decoration: underline; }

.qr-box { text-align: center; padding: 8px 0; }
.qr-title { font-size: 22px !important; }
.qr { width: 196px; height: 196px; margin: 16px auto; border: 1px solid var(--border); border-radius: 12px; padding: 14px; position: relative; background: #fff; }
.qr-svg { width: 100%; height: 100%; transition: opacity 0.2s; }
.qr-svg :deep(svg) { width: 100%; height: 100%; display: block; }
.qr-svg.faded { opacity: 0.12; }
.qr-over { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 12px; }
.scanline { position: absolute; left: 14px; right: 14px; height: 2px; top: 14px; background: var(--brand-500); box-shadow: 0 0 8px var(--brand-500); animation: scanl 2.2s ease-in-out infinite; z-index: 1; }
@keyframes scanl { 50% { top: calc(100% - 16px); } }
@media (prefers-reduced-motion: reduce) { .scanline { animation: none; } }

.demo-bar { margin-top: 20px; text-align: center; font-size: 12px; color: var(--text-4); }
.demo-bar button { border: 0; background: none; color: var(--text-3); cursor: pointer; text-decoration: underline; font-size: 12px; margin: 0 4px; }

@media (max-width: 900px) {
  .lg { grid-template-columns: 1fr; }
  .art { display: none; }
  .form-side { padding: 24px 16px; }
  .panel { box-shadow: none; border: 0; padding: 8px; }
}
</style>
