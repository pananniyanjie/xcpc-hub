<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import type {
  CodePrintJob,
  SeatItem,
  SeatLocateResult,
  CLICSTeamItem,
} from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import { appState, currentContest, saveAuthSession, notify } from '@/shared/store'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'

const activeTab = ref<'overview' | 'statement' | 'print' | 'certs'>('overview')
const teamId = ref(appState.session?.team_id || '')
const allTeams = ref<CLICSTeamItem[]>([])

// Inline quick login for team
const loginUser = ref('')
const loginPass = ref('')

// Team View Data
const seatLocation = ref<SeatLocateResult | null>(null)
const roomSeats = ref<SeatItem[]>([])
const broadcasts = ref<Array<{ title: string; content: string; level: string; created_at: string }>>([])
const certificates = ref<Array<{ code: string; citation: string; scan_code: string }>>([])
const printJobs = ref<CodePrintJob[]>([])

// Code Print Form
const printForm = ref({
  filename: 'solution_A.cpp',
  language: 'C++20',
  source_code: `#include <bits/stdc++.h>\nusing namespace std;\n\nint main() {\n    ios::sync_with_stdio(false);\n    cin.tie(nullptr);\n    // XCPC Contest Print Submission\n    return 0;\n}\n`,
})
const submittingPrint = ref(false)

// Helpdesk call modal
const helpModalOpen = ref(false)
const helpForm = ref({
  category: '设备/环境故障',
  message: '',
})

const estimatedPages = computed(() => {
  const lines = printForm.value.source_code.split('\n').length
  return Math.max(1, Math.ceil(lines / 50))
})

const myPrintJobs = computed(() => {
  if (!teamId.value) return printJobs.value
  return printJobs.value.filter((j) => j.team_id === teamId.value)
})

const statementUrl = computed(() => currentContest.value?.statement_pdf_url || '')

async function inlineTeamLogin() {
  if (!loginUser.value.trim() || !loginPass.value) return
  try {
    const sess = await apiFetch<any>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username: loginUser.value.trim(), password: loginPass.value }),
    })
    saveAuthSession(sess)
    if (sess.team_id) teamId.value = sess.team_id
    notify(`队伍登录成功：${sess.display_name || sess.username}`, 'success')
    await loadTeamWorkspace()
  } catch (err: any) {
    notify(`登录失败: ${err.message}`, 'error')
  }
}

async function loadTeamList() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    const tms = await apiFetch<CLICSTeamItem[]>(`/api/contests/${encodeURIComponent(cid)}/teams`)
    allTeams.value = Array.isArray(tms) ? tms : []
    if (!teamId.value && appState.session?.team_id) {
      teamId.value = appState.session.team_id
    } else if (!teamId.value && allTeams.value.length > 0) {
      teamId.value = allTeams.value[0].id
    }
  } catch {
    allTeams.value = []
  }
}

async function loadTeamWorkspace() {
  const cid = appState.currentContestId
  if (!cid) return
  await loadTeamList()
  if (!teamId.value) return

  try {
    const [viewRes, printsRes] = await Promise.all([
      apiFetch<{
        seat_location: SeatLocateResult[]
        broadcasts: Array<{ title: string; content: string; level: string; created_at: string }>
        certificates: Array<{ code: string; citation: string; scan_code: string }>
      }>(`/api/v1/views/team/${encodeURIComponent(cid)}/${encodeURIComponent(teamId.value)}`),
      apiFetch<CodePrintJob[]>(`/api/v1/contests/${encodeURIComponent(cid)}/prints`),
    ])

    const locs = Array.isArray(viewRes.seat_location) ? viewRes.seat_location : []
    seatLocation.value = locs[0] || null
    broadcasts.value = Array.isArray(viewRes.broadcasts) ? viewRes.broadcasts : []
    certificates.value = Array.isArray(viewRes.certificates) ? viewRes.certificates : []
    printJobs.value = Array.isArray(printsRes) ? printsRes : []

    if (seatLocation.value?.room_id) {
      const sList = await apiFetch<SeatItem[]>(
        `/api/v1/contests/${encodeURIComponent(cid)}/seats?room_id=${encodeURIComponent(seatLocation.value.room_id)}`
      )
      roomSeats.value = Array.isArray(sList) ? sList : []
    } else {
      roomSeats.value = []
    }
  } catch (err: any) {
    notify(`加载队伍数据失败: ${err.message}`, 'error')
  }
}

async function submitPrint() {
  const cid = appState.currentContestId
  if (!cid || !teamId.value) {
    notify('请先登录或选择所属参赛队伍', 'warn')
    return
  }
  submittingPrint.value = true
  try {
    const res = await apiFetch<any>(`/api/v1/contests/${encodeURIComponent(cid)}/prints`, {
      method: 'POST',
      body: JSON.stringify({
        team_id: teamId.value,
        filename: printForm.value.filename,
        language: printForm.value.language,
        source_code: printForm.value.source_code,
      }),
    })
    notify(`代码打印任务已提交 (${res.id})，已自动路由至 ${res.room_name || '本机房'} 激光打印机`, 'success')
    await loadTeamWorkspace()
  } catch (err: any) {
    notify(`打印提交被拒绝: ${err.message}`, 'error')
  } finally {
    submittingPrint.value = false
  }
}

async function submitHelpdesk() {
  const cid = appState.currentContestId
  if (!cid || !helpForm.value.message.trim()) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/helpdesk`, {
      method: 'POST',
      body: JSON.stringify({
        room_id: seatLocation.value?.room_id || '',
        seat_code: seatLocation.value?.seat_code || '',
        team_id: teamId.value,
        category: helpForm.value.category,
        message: helpForm.value.message.trim(),
      }),
    })
    notify('已向本机房巡考员发出呼叫工单，请稍候！', 'success')
    helpModalOpen.value = false
    helpForm.value.message = ''
  } catch (err: any) {
    notify(`呼叫提交失败: ${err.message}`, 'error')
  }
}

watch([() => appState.currentContestId, teamId], () => {
  void loadTeamWorkspace()
})

onMounted(() => {
  void loadTeamWorkspace()
})
</script>

<template>
  <main class="container team-view">
    <!-- Top Team Identity & Quick Login Strip -->
    <section class="card team-header-card">
      <div class="th-left">
        <span class="badge badge-blue">参赛队伍专属工作台 (/team)</span>
        <h1>
          {{ seatLocation?.display_name || seatLocation?.team_name || '参赛队伍协同空间' }}
          <span v-if="seatLocation?.seat_code" class="seat-chip mono">
            {{ seatLocation.room_name }} · {{ seatLocation.seat_code }}
          </span>
        </h1>
      </div>

      <div class="th-right">
        <select v-model="teamId" class="select" style="width: 220px" title="切换查看队伍">
          <option value="">选择参赛队伍...</option>
          <option v-for="t in allTeams" :key="t.id" :value="t.id">
            [{{ t.label }}] {{ t.name }}
          </option>
        </select>
        <button class="btn btn-amber" @click="helpModalOpen = true">🙋 呼叫现场巡考</button>
      </div>
    </section>

    <!-- Inline Team Account Login Box if not logged in as team -->
    <section v-if="!appState.session" class="card inline-login-strip">
      <form class="inline-login-form" @submit.prevent="inlineTeamLogin">
        <strong>🔑 队伍账号快捷登录：</strong>
        <input v-model="loginUser" class="input" style="width: 180px" placeholder="赛场账号 / Team ID" />
        <input v-model="loginPass" type="password" class="input" style="width: 160px" placeholder="密码条口令" />
        <button type="submit" class="btn btn-primary btn-sm">登录绑定本队</button>
      </form>
    </section>

    <!-- Sub Navigation -->
    <div class="sub-tabs">
      <button class="sub-tab" :class="{ active: activeTab === 'overview' }" @click="activeTab = 'overview'">
        🗺 本队矢量机位地图 & 赛务广播 ({{ broadcasts.length }})
      </button>
      <button class="sub-tab" :class="{ active: activeTab === 'statement' }" @click="activeTab = 'statement'">
        📄 电子题面 PDF 阅读器
      </button>
      <button class="sub-tab" :class="{ active: activeTab === 'print' }" @click="activeTab = 'print'">
        🖨 在线提交代码打印 ({{ myPrintJobs.length }})
      </button>
      <button class="sub-tab" :class="{ active: activeTab === 'certs' }" @click="activeTab = 'certs'">
        🏅 本队电子获奖证书 ({{ certificates.length }})
      </button>
    </div>

    <!-- Tab 1: Seat Floorplan + Broadcasts -->
    <div v-if="activeTab === 'overview'" class="grid-2">
      <section class="card">
        <div class="card-header">
          <h2 class="card-title">本队机房 SVG 矢量平面位置</h2>
          <span v-if="seatLocation" class="badge badge-amber">
            坐标 ({{ seatLocation.pos_x }}, {{ seatLocation.pos_y }})
          </span>
        </div>
        <VectorFloorplan
          v-if="seatLocation"
          :room-name="seatLocation.room_name || '参赛机房'"
          :width-px="seatLocation.room_width || 1060"
          :height-px="seatLocation.room_height || 680"
          :vector-elements="seatLocation.vector_elements || []"
          :seats="roomSeats"
          :highlight-seat-code="seatLocation.seat_code"
          :highlight-pos="{
            x: seatLocation.pos_x,
            y: seatLocation.pos_y,
            label: `${seatLocation.seat_code} ${seatLocation.team_name}`,
          }"
        />
        <div v-else class="empty-box">该队伍暂未分配物理机位或当前无排座数据</div>
      </section>

      <section class="card">
        <div class="card-header">
          <h2 class="card-title">📢 赛务广播与命题组澄清通知</h2>
          <button class="btn btn-ghost btn-sm" @click="loadTeamWorkspace">刷新通知</button>
        </div>
        <div v-if="broadcasts.length === 0" class="empty-box">
          暂无赛务广播或题目澄清公告
        </div>
        <div v-else class="bcast-list">
          <article
            v-for="(b, idx) in broadcasts"
            :key="idx"
            class="bcast-card"
            :class="`lvl-${(b.level || 'INFO').toLowerCase()}`"
          >
            <div class="bc-head">
              <span class="badge" :class="b.level === 'CRITICAL' ? 'badge-rose' : b.level === 'WARN' ? 'badge-amber' : 'badge-blue'">
                {{ b.level || 'INFO' }}
              </span>
              <strong>{{ b.title }}</strong>
              <span class="bc-time mono">{{ b.created_at }}</span>
            </div>
            <p class="bc-body">{{ b.content }}</p>
          </article>
        </div>
      </section>
    </div>

    <!-- Tab 2: Statement PDF Viewer -->
    <section v-else-if="activeTab === 'statement'" class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">📄 竞赛电子题面 PDF 阅读器</h2>
          <p class="card-subtitle">支持总控热推送题面链接，内置浏览器原生矢量缩放阅读</p>
        </div>
        <a
          v-if="statementUrl"
          :href="statementUrl"
          target="_blank"
          rel="noopener"
          class="btn btn-primary btn-sm"
        >
          ↗ 新窗口全屏打开 PDF
        </a>
      </div>

      <iframe
        v-if="statementUrl"
        :src="statementUrl"
        class="pdf-frame"
        title="Contest Statement PDF"
      ></iframe>
      <div v-else class="pdf-placeholder">
        <div class="pdf-icon">📘</div>
        <h3>电子题面尚未解锁或未配置 PDF 地址</h3>
        <p>正式开赛 (`RUNNING`) 后，总控台推送 `statement_pdf_url` 即会自动在此处内嵌渲染完整电子题面。</p>
      </div>
    </section>

    <!-- Tab 3: Code Print Submission -->
    <div v-else-if="activeTab === 'print'" class="grid-2">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">🖨 在线提交代码打印</h2>
            <p class="card-subtitle">自动生成带大字机位号与 `XCPC1|PRT` 二维码封面，直推本机房激光打印机</p>
          </div>
          <span class="badge badge-slate">预计 {{ estimatedPages }} 页</span>
        </div>

        <form class="print-form" @submit.prevent="submitPrint">
          <div class="grid-2">
            <div>
              <label class="field-label">源代码文件名</label>
              <input v-model="printForm.filename" class="input mono" placeholder="A.cpp" required />
            </div>
            <div>
              <label class="field-label">编程语言</label>
              <select v-model="printForm.language" class="select">
                <option value="C++20">C++20 (g++)</option>
                <option value="C11">C11 (gcc)</option>
                <option value="Java 17">Java 17</option>
                <option value="Python 3">Python 3 (PyPy3)</option>
                <option value="Kotlin">Kotlin</option>
              </select>
            </div>
          </div>

          <div>
            <label class="field-label">待打印源代码内容</label>
            <textarea
              v-model="printForm.source_code"
              rows="14"
              class="textarea mono code-editor"
              placeholder="在此粘贴需要打印调试的代码..."
              required
            ></textarea>
          </div>

          <button type="submit" class="btn btn-primary btn-lg" :disabled="submittingPrint">
            {{ submittingPrint ? '正在生成排版 PDF...' : '立即提交至本机房激光打印站' }}
          </button>
        </form>
      </section>

      <section class="card">
        <div class="card-header">
          <h2 class="card-title">本队代码打印队列记录</h2>
          <button class="btn btn-ghost btn-sm" @click="loadTeamWorkspace">刷新状态</button>
        </div>
        <div v-if="myPrintJobs.length === 0" class="empty-box">尚无代码打印记录</div>
        <div v-else class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>任务号</th>
                <th>文件名</th>
                <th>页数</th>
                <th>状态</th>
                <th>排版 PDF</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="j in myPrintJobs" :key="j.id">
                <td class="mono">{{ j.id }}</td>
                <td class="mono">{{ j.filename }} ({{ j.language }})</td>
                <td>{{ j.page_count }} 页</td>
                <td>
                  <span class="badge" :class="j.status === 'DELIVERED' ? 'badge-emerald' : 'badge-amber'">
                    {{ j.status }}
                  </span>
                </td>
                <td>
                  <a :href="j.pdf_url" target="_blank" class="btn btn-ghost btn-sm">预览 PDF</a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <!-- Tab 4: Team Certificates -->
    <section v-else class="card">
      <div class="card-header">
        <h2 class="card-title">🏅 本队签发获奖证书列表</h2>
      </div>
      <div v-if="certificates.length === 0" class="empty-box">
        暂未查询到本队已签发的获奖证书（赛后评奖签发后将自动展示在此）
      </div>
      <div v-else class="grid-3">
        <div v-for="cert in certificates" :key="cert.code" class="cert-card">
          <span class="badge badge-amber">官方防伪数字证书</span>
          <h3>{{ cert.citation }}</h3>
          <div class="mono cert-code">证书号: {{ cert.code }}</div>
          <div class="mono cert-scan">验签码: {{ cert.scan_code }}</div>
        </div>
      </div>
    </section>

    <!-- Call Proctor Modal -->
    <div v-if="helpModalOpen" class="modal-backdrop" @click.self="helpModalOpen = false">
      <div class="modal-panel" style="max-width: 480px">
        <div class="card-header">
          <h3 class="card-title">🙋 呼叫本机房巡考员</h3>
          <button class="btn btn-ghost btn-sm" @click="helpModalOpen = false">关闭</button>
        </div>
        <form class="print-form" @submit.prevent="submitHelpdesk">
          <div>
            <label class="field-label">求助分类</label>
            <select v-model="helpForm.category" class="select">
              <option>设备/环境故障</option>
              <option>键盘/鼠标更换申请</option>
              <option>死机/重启保护申请</option>
              <option>洗手间离座登记</option>
              <option>其他赛务求助</option>
            </select>
          </div>
          <div>
            <label class="field-label">问题说明</label>
            <textarea
              v-model="helpForm.message"
              rows="4"
              class="textarea"
              placeholder="简述机位遇到的情况..."
              required
            ></textarea>
          </div>
          <button type="submit" class="btn btn-amber btn-lg">发送呼叫工单</button>
        </form>
      </div>
    </div>
  </main>
</template>

<style scoped>
.team-view {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.team-header-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.th-left h1 {
  margin: 6px 0 0;
  font-size: 22px;
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.seat-chip {
  font-size: 14px;
  background: #dbeafe;
  color: #1e40af;
  padding: 3px 10px;
  border-radius: 8px;
}

.th-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.inline-login-strip {
  padding: 12px 18px;
  background: #eff6ff;
  border-color: #bfdbfe;
}

.inline-login-form {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.sub-tabs {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.sub-tab {
  padding: 9px 16px;
  border-radius: 8px;
  border: 1px solid var(--border-light);
  background: #fff;
  font-weight: 700;
  cursor: pointer;
}

.sub-tab.active {
  background: var(--primary);
  color: #fff;
  border-color: var(--primary);
}

.bcast-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.bcast-card {
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
}

.bcast-card.lvl-critical {
  background: #fef2f2;
  border-color: #fca5a5;
}

.bc-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.bc-time {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--text-muted);
}

.bc-body {
  margin: 8px 0 0;
  font-size: 13.5px;
  white-space: pre-wrap;
}

.pdf-frame {
  width: 100%;
  height: 680px;
  border: 1px solid var(--border-light);
  border-radius: 10px;
}

.pdf-placeholder,
.empty-box {
  padding: 36px 20px;
  text-align: center;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-radius: 10px;
  border: 1px dashed var(--border-light);
}

.pdf-icon {
  font-size: 40px;
}

.print-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.code-editor {
  background: #0f172a;
  color: #e2e8f0;
  font-size: 13px;
  line-height: 1.5;
}

.cert-card {
  background: linear-gradient(135deg, #fffbeb, #fef3c7);
  border: 2px solid #f59e0b;
  border-radius: 12px;
  padding: 18px;
}

.cert-card h3 {
  margin: 10px 0 8px;
  color: #78350f;
}

.cert-code,
.cert-scan {
  font-size: 11.5px;
  color: #92400e;
  word-break: break-all;
}
</style>
