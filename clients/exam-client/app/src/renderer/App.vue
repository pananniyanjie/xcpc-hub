<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import QRCode from 'qrcode'
import SeatRegistrationOverlay from './SeatRegistrationOverlay.vue'

const state = ref<any>({
  client_id: 'pc_local',
  primary_ip: '',
  current_stage: 'PRE_LOCKED',
  calibrated_now_ms: Date.now(),
  clock_offset_ms: 0,
  ws_connected: false,
  guard_status: { connected: false, enforced: false, learning: false, backend: 'none', policy_version: 0, blocked: 0 },
  self_learning_active: false,
  active_broadcast: null,
  displaced_notice: '',
  bootstrap: null
})

const qrDataUrl = ref('')
const noticeReadSec = ref(10)
const noticeAgreed = ref(false)
const verifyStudentNo = ref('')
const verifyName = ref('')
const statusMsg = ref('')

// Modals in RUNNING state
const activeModal = ref<null | 'qr' | 'print' | 'pdf' | 'help' | 'learn'>(null)
const printFilename = ref('main.cpp')
const printLang = ref('C++')
const printCode = ref('')
const helpCategory = ref('HARDWARE_FAULT')
const helpText = ref('')
const superPass = ref('')

const api = (window as any).xcpcExamBridge

const contestName = computed(() => state.value.bootstrap?.contest?.name || 'XCPC 程序设计竞赛考场终端')
const seatCode = computed(() => state.value.bootstrap?.seat_binding?.seat_code || '待扫码配座')
const roomName = computed(() => state.value.bootstrap?.seat_binding?.room_name || '未绑定机房')
const teamName = computed(() => state.value.bootstrap?.seat_binding?.team_name || '等待分配参赛选手')
const orgName = computed(() => state.value.bootstrap?.seat_binding?.organization || '')

const firewallBadgeText = computed(() => {
  const gs = state.value.guard_status
  if (state.value.self_learning_active || gs?.learning) return '自学习放行中'
  if (gs?.enforced) return `网络白名单已锁 v${gs.policy_version || 1}`
  return '网络放行'
})

const countdownText = computed(() => {
  const st = state.value.bootstrap?.contest?.start_time
  const dur = (state.value.bootstrap?.contest?.duration_sec || 14400) * 1000
  const now = state.value.calibrated_now_ms || Date.now()
  if (!st) return '00:00:00'
  const startMs = Date.parse(st)
  const diffSec = state.value.current_stage === 'RUNNING'
    ? Math.max(0, Math.floor((startMs + dur - now) / 1000))
    : Math.max(0, Math.floor((startMs - now) / 1000))
  const h = String(Math.floor(diffSec / 3600)).padStart(2, '0')
  const m = String(Math.floor((diffSec % 3600) / 60)).padStart(2, '0')
  const s = String(diffSec % 60).padStart(2, '0')
  return `${h}:${m}:${s}`
})

async function renderQR() {
  const payload = state.value.bootstrap?.device_screen_qr || `XCPC1:DEV:INIT:${state.value.client_id}:0000:00000000`
  qrDataUrl.value = await QRCode.toDataURL(payload, { width: 200, margin: 1 })
}

async function claimRegistrationSeat(seatId: string) {
  try {
    const res = await api?.claimRegistrationSeat(seatId)
    if (res?.state) state.value = res.state
    await renderQR()
  } catch (e: any) {
    statusMsg.value = e.message || '机位登记失败，请重试'
  }
}

async function openContestBrowser() {
  await api?.openContestBrowser()
}

async function dismissBroadcast() {
  if (api) {
    state.value = await api.dismissBroadcast()
  } else {
    state.value.active_broadcast = null
  }
}

async function moveStage(nextStage: string, inputs?: Record<string, string>) {
  statusMsg.value = ''
  try {
    if (api) {
      state.value = await api.advanceCheckin(nextStage, inputs)
    } else {
      state.value.current_stage = nextStage
    }
    if (nextStage === 'NOTICE_READING') {
      noticeReadSec.value = 5
      const timer = setInterval(() => {
        if (noticeReadSec.value > 0) noticeReadSec.value--
        else clearInterval(timer)
      }, 1000)
    }
  } catch (e: any) {
    statusMsg.value = e.message || '核验未通过，请重试或呼叫巡考'
  }
}

async function submitPrint() {
  try {
    await api?.submitCodePrint({ filename: printFilename.value, language: printLang.value, source_code: printCode.value })
    printCode.value = ''
    activeModal.value = null
    statusMsg.value = '代码打印已提交至本机房激光打印机队列'
  } catch (e: any) {
    statusMsg.value = e.message || '打印提交失败'
  }
}

async function submitHelp() {
  await api?.requestHelpdesk({ category: helpCategory.value, message: helpText.value })
  helpText.value = ''
  activeModal.value = null
  statusMsg.value = '已呼叫本机房巡考员，请稍候'
}

async function submitSelfLearning() {
  try {
    const res = await api?.toggleSelfLearning(superPass.value)
    superPass.value = ''
    activeModal.value = null
    statusMsg.value = res?.recording ? '已开启机房基线自学习录制（已自动切为全放行抓包）' : `已结束录制并归并上传 ${res?.uploaded || 0} 条环境特征`
  } catch (e: any) {
    statusMsg.value = e.message || '超级密码校验失败'
  }
}

onMounted(async () => {
  if (api) {
    state.value = await api.getState()
    api.onStateUpdated((next: any) => {
      state.value = next
      renderQR()
    })
  }
  await renderQR()
  setInterval(() => {
    state.value.calibrated_now_ms += 1000
  }, 1000)
})
</script>

<template>
  <!-- GLOBAL BROADCAST BANNER -->
  <div
    v-if="state.active_broadcast"
    style="position:fixed;top:0;left:0;right:0;z-index:1200;background:#b45309;color:#fff;padding:10px 20px;display:flex;justify-content:space-between;align-items:center;border-bottom:2px solid #fbbf24;"
  >
    <div>
      <strong>📢 {{ state.active_broadcast.title }}：</strong>
      <span>{{ state.active_broadcast.content }}</span>
    </div>
    <button @click="dismissBroadcast" style="background:rgba(0,0,0,0.3);color:#fff;border:0;padding:4px 12px;border-radius:6px;cursor:pointer;">知道了</button>
  </div>

  <!-- FULLSCREEN SEAT REGISTRATION MODE -->
  <SeatRegistrationOverlay
    v-if="state.current_stage === 'SEAT_REGISTRATION'"
    :contest-name="contestName"
    :client-id="state.client_id"
    :primary-ip="state.primary_ip"
    :qr-data-url="qrDataUrl"
    :seat-binding="state.bootstrap?.seat_binding"
    :registration-seats="state.bootstrap?.registration_seats"
    :displaced-notice="state.displaced_notice"
    @claim="claimRegistrationSeat"
    @open-learn="activeModal = 'learn'"
  />

  <!-- RUNNING TOP DOCK BAR (Offline IDE Continuity Mode) -->
  <div v-else-if="state.current_stage === 'RUNNING'" style="display:flex;align-items:center;justify-content:space-between;height:56px;padding:0 18px;background:linear-gradient(90deg,#0f172a,#1e293b);border-bottom:2px solid #3b82f6;">
    <div style="display:flex;align-items:center;gap:12px;">
      <span style="background:#2563eb;padding:4px 10px;border-radius:6px;font-weight:800;font-size:16px;">{{ seatCode }}</span>
      <span style="font-weight:700;font-size:14px;">{{ teamName }}</span>
      <span style="color:#94a3b8;font-size:12px;">{{ roomName }}</span>
      <span
        :style="{
          background: state.self_learning_active ? '#0284c7' : state.guard_status?.enforced ? '#15803d' : '#475569',
          color: '#fff',
          padding: '2px 8px',
          borderRadius: '999px',
          fontSize: '11px',
          fontWeight: '700'
        }"
      >{{ firewallBadgeText }}</span>
    </div>
    <div style="font-family:monospace;font-size:22px;font-weight:800;color:#38bdf8;">剩余 {{ countdownText }}</div>
    <div style="display:flex;gap:8px;align-items:center;">
      <button @click="openContestBrowser" style="background:#0284c7;color:#fff;border:0;padding:6px 12px;border-radius:6px;cursor:pointer;font-size:12px;">竞赛网页</button>
      <button @click="activeModal = 'qr'" style="background:#334155;color:#fff;border:0;padding:6px 12px;border-radius:6px;cursor:pointer;font-size:12px;">二维码(热换座)</button>
      <button @click="activeModal = 'pdf'" style="background:#0f766e;color:#fff;border:0;padding:6px 12px;border-radius:6px;cursor:pointer;font-size:12px;">电子题面 PDF</button>
      <button @click="activeModal = 'print'" style="background:#2563eb;color:#fff;border:0;padding:6px 12px;border-radius:6px;cursor:pointer;font-size:12px;">代码打印</button>
      <button @click="activeModal = 'help'" style="background:#d97706;color:#fff;border:0;padding:6px 12px;border-radius:6px;cursor:pointer;font-size:12px;">呼叫巡考</button>
      <button @click="activeModal = 'learn'" style="background:#475569;color:#fff;border:0;padding:6px 10px;border-radius:6px;cursor:pointer;font-size:12px;">
        {{ state.self_learning_active ? '停止自学习' : '维护' }}
      </button>
    </div>
  </div>

  <!-- FULLSCREEN 7-STAGE KIOSK LOCK & CHECK-IN SHELL -->
  <div v-else style="height:100vh;display:flex;flex-direction:column;justify-content:space-between;padding:36px 48px;box-sizing:border-box;background:radial-gradient(circle at top,#1e293b,#090d16);">
    <header style="display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #334155;padding-bottom:18px;">
      <div>
        <div style="color:#38bdf8;font-size:13px;font-weight:700;letter-spacing:1px;">
          XCPC 数字化竞赛协同终端 · NTP 偏移 {{ state.clock_offset_ms }}ms · {{ state.ws_connected ? 'WSS 已连接' : '离线容灾模式' }} · {{ firewallBadgeText }}
        </div>
        <h1 style="margin:6px 0 0;font-size:28px;">{{ contestName }}</h1>
      </div>
      <div style="text-align:right;">
        <div style="font-size:13px;color:#94a3b8;">{{ roomName }}</div>
        <div style="font-size:42px;font-weight:900;color:#60a5fa;line-height:1;">{{ seatCode }}</div>
      </div>
    </header>

    <main style="display:grid;grid-template-columns:2fr 1fr;gap:32px;align-items:center;">
      <!-- Stage 0: PRE_LOCKED / ARRIVAL_CHECKIN -->
      <div v-if="state.current_stage === 'PRE_LOCKED' || state.current_stage === 'ARRIVAL_CHECKIN'" style="background:#1e293b;border:1px solid #334155;border-radius:16px;padding:32px;">
        <div style="color:#94a3b8;font-size:14px;">请核对本机绑定的参赛身份信息</div>
        <div style="font-size:32px;font-weight:800;margin:12px 0;">{{ teamName }}</div>
        <div style="font-size:16px;color:#cbd5e1;margin-bottom:24px;">所属单位：{{ orgName || '本赛区正式参赛队' }}</div>
        <button @click="moveStage('NOTICE_READING')" style="background:#2563eb;color:#fff;border:0;padding:14px 32px;border-radius:10px;font-size:18px;font-weight:700;cursor:pointer;">
          确认本人到位 → 阅读考场须知
        </button>
      </div>

      <!-- Stage 2: NOTICE_READING -->
      <div v-else-if="state.current_stage === 'NOTICE_READING'" style="background:#1e293b;border:1px solid #334155;border-radius:16px;padding:32px;">
        <h2 style="margin-top:0;">考场纪律与作答须知</h2>
        <pre style="white-space:pre-wrap;background:#0f172a;padding:16px;border-radius:10px;line-height:1.7;color:#e2e8f0;">{{ state.bootstrap?.contest?.notice_markdown || '请遵守赛场纪律，诚信参赛。' }}</pre>
        <label style="display:flex;align-items:center;gap:8px;margin:16px 0;cursor:pointer;">
          <input type="checkbox" v-model="noticeAgreed" /> 我已完整阅读并承诺严格遵守上述竞赛规则
        </label>
        <button :disabled="!noticeAgreed || noticeReadSec > 0" @click="moveStage('IDENTITY_VERIFY')"
          style="background:#10b981;color:#fff;border:0;padding:12px 28px;border-radius:10px;font-size:16px;font-weight:700;cursor:pointer;">
          {{ noticeReadSec > 0 ? `请仔细阅读 (${noticeReadSec}s)` : '下一步：输入身份信息核对签到' }}
        </button>
      </div>

      <!-- Stage 3: IDENTITY_VERIFY -->
      <div v-else-if="state.current_stage === 'IDENTITY_VERIFY'" style="background:#1e293b;border:1px solid #334155;border-radius:16px;padding:32px;">
        <h2 style="margin-top:0;">手动输入信息完成双因子签到</h2>
        <div style="display:grid;gap:12px;max-width:420px;margin:16px 0;">
          <input v-model="verifyStudentNo" placeholder="请输入学号或准考证号" style="padding:12px;border-radius:8px;border:1px solid #475569;background:#0f172a;color:#fff;" />
          <input v-model="verifyName" placeholder="请输入姓名或队伍名称" style="padding:12px;border-radius:8px;border:1px solid #475569;background:#0f172a;color:#fff;" />
        </div>
        <div v-if="statusMsg" style="color:#f87171;margin-bottom:12px;font-size:14px;">{{ statusMsg }}</div>
        <div style="display:flex;gap:12px;">
          <button @click="moveStage('COUNTDOWN_LOCKED', { student_no: verifyStudentNo, name: verifyName })"
            style="background:#2563eb;color:#fff;border:0;padding:12px 28px;border-radius:10px;font-size:16px;font-weight:700;cursor:pointer;">
            提交核对并完成签到
          </button>
          <button @click="activeModal = 'help'" style="background:#475569;color:#fff;border:0;padding:12px 20px;border-radius:10px;cursor:pointer;">
            信息有误？呼叫巡考
          </button>
        </div>
      </div>

      <!-- Stage 4 / 6: COUNTDOWN_LOCKED / PAUSED_LOCKED / ENDED_LOCKED -->
      <div v-else style="background:#1e293b;border:1px solid #334155;border-radius:16px;padding:36px;text-align:center;">
        <div style="color:#34d399;font-weight:700;margin-bottom:8px;">
          {{ state.current_stage === 'ENDED_LOCKED' ? '比赛已结束，请勿关闭电源并有序离场' : state.current_stage === 'PAUSED_LOCKED' ? '比赛紧急暂停锁定中' : '已完成实名核对签到 · 等待统一开赛自动解锁' }}
        </div>
        <div style="font-family:monospace;font-size:76px;font-weight:900;letter-spacing:4px;color:#f8fafc;margin:12px 0;">{{ countdownText }}</div>
        <div style="color:#94a3b8;font-size:14px;">机位：{{ roomName }} {{ seatCode }} · 选手：{{ teamName }}</div>
      </div>

      <!-- Always-Visible Dynamic DEV Screen QR Card on Lock Screen -->
      <aside style="background:#1e293b;border:1px solid #334155;border-radius:16px;padding:24px;text-align:center;">
        <div style="font-weight:700;margin-bottom:10px;">本机动态机位二维码 (DEV)</div>
        <img v-if="qrDataUrl" :src="qrDataUrl" alt="DEV QR" style="width:190px;height:190px;border-radius:10px;background:#fff;padding:8px;" />
        <div style="color:#94a3b8;font-size:12px;margin-top:10px;line-height:1.5;">
          工作人员扫码即可一键绑定裸机座位、快速热换座或协助核验签到
        </div>
        <button @click="activeModal = 'learn'" style="margin-top:12px;background:transparent;color:#64748b;border:1px solid #334155;padding:4px 10px;border-radius:6px;font-size:12px;cursor:pointer;">
          管理员维护 / 自学习模式
        </button>
      </aside>
    </main>

    <footer style="display:flex;justify-content:space-between;color:#64748b;font-size:12px;">
      <span>设备标识：{{ state.client_id }} ({{ state.primary_ip || 'LAN' }})</span>
      <span>{{ statusMsg || '离线防中断容灾保护已就绪：中心网络波动绝不中断答题' }}</span>
    </footer>
  </div>

  <!-- MODAL OVERLAYS (QR / PDF Statement / Code Print / Helpdesk / SuperPass Self-Learning) -->
  <div v-if="activeModal" style="position:fixed;inset:0;background:rgba(2,6,23,0.82);display:flex;align-items:center;justify-content:center;z-index:1100;">
    <div style="background:#1e293b;border:1px solid #475569;border-radius:14px;padding:24px;width:520px;max-width:92vw;">
      <div v-if="activeModal === 'qr'" style="text-align:center;">
        <h3>机位动态二维码（扫码快速热换座）</h3>
        <img v-if="qrDataUrl" :src="qrDataUrl" style="width:220px;height:220px;background:#fff;padding:8px;border-radius:8px;" />
        <p style="color:#94a3b8;font-size:13px;">当前座位：{{ seatCode }} ({{ teamName }})</p>
      </div>

      <div v-else-if="activeModal === 'pdf'">
        <h3>内置安全电子题面阅读器 (PDF)</h3>
        <iframe v-if="state.bootstrap?.contest?.statement_pdf_url" :src="state.bootstrap.contest.statement_pdf_url" style="width:100%;height:360px;border:0;border-radius:8px;background:#fff;"></iframe>
        <p v-else style="color:#94a3b8;">当前场次暂未下发电子版 PDF 题面，请查阅纸质题册。</p>
      </div>

      <div v-else-if="activeModal === 'print'">
        <h3>提交赛场代码打印（自动加印 {{ seatCode }} 封面）</h3>
        <div style="display:flex;gap:8px;margin-bottom:8px;">
          <input v-model="printFilename" placeholder="文件名" style="flex:1;padding:8px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;" />
          <select v-model="printLang" style="padding:8px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;">
            <option>C++</option><option>C</option><option>Java</option><option>Python</option>
          </select>
        </div>
        <textarea v-model="printCode" rows="8" placeholder="在此粘贴需要打印的源代码..." style="width:100%;box-sizing:border-box;padding:8px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;font-family:monospace;"></textarea>
        <button @click="submitPrint" style="margin-top:10px;background:#2563eb;color:#fff;border:0;padding:8px 18px;border-radius:6px;cursor:pointer;">提交打印</button>
      </div>

      <div v-else-if="activeModal === 'help'">
        <h3>一键呼叫本机房巡考员</h3>
        <select v-model="helpCategory" style="width:100%;padding:8px;margin-bottom:8px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;">
          <option value="IDENTITY_ISSUE">座位或个人信息有误</option>
          <option value="HARDWARE_FAULT">键盘/鼠标/电脑死机需换机</option>
          <option value="PAPER_PEN">需要草稿纸或文具</option>
        </select>
        <textarea v-model="helpText" rows="3" placeholder="补充说明（选填）" style="width:100%;box-sizing:border-box;padding:8px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;"></textarea>
        <button @click="submitHelp" style="margin-top:10px;background:#d97706;color:#fff;border:0;padding:8px 18px;border-radius:6px;cursor:pointer;">发送求助</button>
      </div>

      <div v-else-if="activeModal === 'learn'">
        <h3>管理员超级口令：机房环境自学习录制</h3>
        <input type="password" v-model="superPass" placeholder="输入超级密码（停止录制无需再次输入）" style="width:100%;box-sizing:border-box;padding:10px;background:#0f172a;color:#fff;border:1px solid #475569;border-radius:6px;" />
        <button @click="submitSelfLearning" style="margin-top:10px;background:#10b981;color:#fff;border:0;padding:8px 18px;border-radius:6px;cursor:pointer;">
          {{ state.self_learning_active ? '结束录制并上传归并样本' : '验证口令并开启录制' }}
        </button>
      </div>

      <div style="margin-top:14px;text-align:right;">
        <button @click="activeModal = null" style="background:#334155;color:#fff;border:0;padding:6px 14px;border-radius:6px;cursor:pointer;">关闭</button>
      </div>
    </div>
  </div>
</template>
