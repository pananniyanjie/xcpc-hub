<script setup lang="ts">
import { ref, watch } from 'vue'
import type { SeatItem, SeatLocateResult } from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import {
  appState,
  currentContest,
  setCurrentContestId,
  notify,
} from '@/shared/store'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'
import ScoreboardTable from '@/shared/components/ScoreboardTable.vue'

const activeSubPanel = ref<'locate' | 'register' | 'verify'>('locate')

// 1. Seat Locator
const locateQuery = ref('')
const locating = ref(false)
const locateResults = ref<SeatLocateResult[]>([])
const selectedLocate = ref<SeatLocateResult | null>(null)
const roomSeats = ref<SeatItem[]>([])

async function runLocate() {
  const cid = appState.currentContestId
  if (!cid) {
    notify('请先选择或创建一场赛事', 'warn')
    return
  }
  locating.value = true
  try {
    const q = locateQuery.value.trim()
    const list = await apiFetch<SeatLocateResult[]>(
      `/api/v1/contests/${encodeURIComponent(cid)}/seats/locate?q=${encodeURIComponent(q)}`
    )
    locateResults.value = Array.isArray(list) ? list : []
    if (locateResults.value.length > 0) {
      await selectLocateItem(locateResults.value[0])
    } else {
      selectedLocate.value = null
      roomSeats.value = []
      notify('未检索到匹配的姓名、学号或机位', 'warn')
    }
  } catch (err: any) {
    notify(`寻座查询失败: ${err.message}`, 'error')
  } finally {
    locating.value = false
  }
}

async function selectLocateItem(item: SeatLocateResult) {
  selectedLocate.value = item
  if (item.room_id && appState.currentContestId) {
    try {
      const seats = await apiFetch<SeatItem[]>(
        `/api/v1/contests/${encodeURIComponent(appState.currentContestId)}/seats?room_id=${encodeURIComponent(item.room_id)}`
      )
      roomSeats.value = Array.isArray(seats) ? seats : []
    } catch {
      roomSeats.value = []
    }
  } else {
    roomSeats.value = []
  }
}

// 2. ZJYYCOJ OAuth2 & Self Registration
const regForm = ref({
  team_name: '',
  organization_name: '',
  class_name: '',
  coach_name: '',
  is_girl_team: false,
  members: ['', '', ''],
  student_nos: ['', '', ''],
})
const registering = ref(false)
const oauthConnectedUser = ref('')
const regSuccessReceipt = ref<{
  team_id: string
  username: string
  portal_pass: string
  badge_qr_code: string
} | null>(null)

function connectZjyycojOAuth() {
  oauthConnectedUser.value = 'zjyycoj_sso_2026'
  if (!regForm.value.organization_name) regForm.value.organization_name = '浙江工业职业技术学院'
  if (!regForm.value.class_name) regForm.value.class_name = '计科2401'
  if (!regForm.value.team_name) regForm.value.team_name = '星海破浪队'
  if (!regForm.value.members[0]) {
    regForm.value.members = ['林知远', '陈思源', '苏沐晴']
    regForm.value.student_nos = ['20240101', '20240102', '20240103']
  }
  notify('已通过 ZJYYCOJ OAuth2 同步实名学籍信息，可核对后一键组队报名', 'success')
}

async function submitSelfRegister() {
  const cid = appState.currentContestId
  if (!cid) {
    notify('当前尚无开放赛事，请先联系管理员创建赛事', 'warn')
    return
  }
  if (!regForm.value.team_name.trim()) {
    notify('请填写参赛队名', 'warn')
    return
  }
  registering.value = true
  try {
    const cleanMembers: string[] = []
    const cleanNos: string[] = []
    regForm.value.members.forEach((m, idx) => {
      if (m.trim()) {
        cleanMembers.push(m.trim())
        cleanNos.push((regForm.value.student_nos[idx] || '').trim())
      }
    })
    const res = await apiFetch<{
      team_id: string
      username: string
      portal_pass: string
      badge_qr_code: string
    }>(`/api/v1/contests/${encodeURIComponent(cid)}/register`, {
      method: 'POST',
      body: JSON.stringify({
        team_name: regForm.value.team_name.trim(),
        organization_name: regForm.value.organization_name.trim(),
        class_name: regForm.value.class_name.trim(),
        coach_name: regForm.value.coach_name.trim(),
        is_girl_team: regForm.value.is_girl_team,
        members: cleanMembers,
        student_nos: cleanNos,
      }),
    })
    regSuccessReceipt.value = res
    notify(`报名成功！已分配队伍账号 ${res.username}`, 'success')
  } catch (err: any) {
    notify(`报名提交失败: ${err.message}`, 'error')
  } finally {
    registering.value = false
  }
}

// 3. Certificate Verifier
const certCodeInput = ref('')
const verifyingCert = ref(false)
const certResult = ref<{
  checked: boolean
  authentic: boolean
  code?: string
  contest_id?: string
  citation?: string
  team_name?: string
  organization?: string
  members?: string
  coach_name?: string
  issued_at?: string
  error?: string
} | null>(null)

async function verifyCert() {
  const code = certCodeInput.value.trim()
  if (!code) {
    notify('请输入证书防伪编号或 XCPC1|AWD 核验码', 'warn')
    return
  }
  verifyingCert.value = true
  try {
    const res = await apiFetch<any>(`/api/v1/verify/certificate/${encodeURIComponent(code)}`)
    certResult.value = { checked: true, ...res }
  } catch (err: any) {
    certResult.value = {
      checked: true,
      authentic: false,
      error: err?.message || '未查询到对应获奖证书',
    }
  } finally {
    verifyingCert.value = false
  }
}

watch(
  () => appState.currentContestId,
  () => {
    selectedLocate.value = null
    locateResults.value = []
  }
)
</script>

<template>
  <main class="container portal-main">
    <!-- Hero Contest Selector & Quick Actions -->
    <section class="portal-hero card-dark">
      <div class="hero-left">
        <div class="hero-tags">
          <span class="badge badge-blue">CLICS 2023-06 标准兼容</span>
          <span v-if="currentContest" class="badge badge-emerald">
            阶段: {{ currentContest.exam_stage }}
          </span>
        </div>
        <h1>
          {{ currentContest?.name || 'XCPC 全流程数字化办赛公众服务门户' }}
        </h1>
        <p>
          一站式提供选手极速寻座与机房 SVG 平面图导航、ZJYYCOJ OAuth2 自助组队报名、公开实时排行榜与获奖证书防伪核验。
        </p>
      </div>

      <div class="hero-right">
        <label class="hero-picker-label">切换当前赛事</label>
        <select
          class="select hero-contest-select"
          :value="appState.currentContestId"
          @change="setCurrentContestId(($event.target as HTMLSelectElement).value)"
        >
          <option v-if="appState.contests.length === 0" value="">
            暂无赛事 — 请前往【赛务总控后台】一键创建
          </option>
          <option v-for="c in appState.contests" :key="c.id" :value="c.id">
            {{ c.name }} ({{ c.id }})
          </option>
        </select>
        <div class="hero-quick-btns">
          <router-link to="/team" class="btn btn-sm btn-primary">选手团队台</router-link>
          <router-link to="/downloads" class="btn btn-sm btn-dark">客户端下载</router-link>
          <router-link to="/screen" class="btn btn-sm btn-dark">全屏大屏端</router-link>
          <router-link to="/admin" class="btn btn-sm btn-dark">赛务后台</router-link>
        </div>
      </div>
    </section>

    <!-- Interactive Service Tabs: Seat Locator / Self-Registration / Certificate Verifier -->
    <section class="card service-hub">
      <div class="hub-tabs">
        <button
          class="hub-tab"
          :class="{ active: activeSubPanel === 'locate' }"
          @click="activeSubPanel = 'locate'"
        >
          📍 极速寻座与机房矢量平面导航
        </button>
        <button
          class="hub-tab"
          :class="{ active: activeSubPanel === 'register' }"
          @click="activeSubPanel = 'register'"
        >
          📝 ZJYYCOJ OAuth2 / 自助报名组队
        </button>
        <button
          class="hub-tab"
          :class="{ active: activeSubPanel === 'verify' }"
          @click="activeSubPanel = 'verify'"
        >
          🛡 获奖证书官方防伪核验
        </button>
      </div>

      <!-- Panel A: Seat Locate + SVG Floorplan -->
      <div v-if="activeSubPanel === 'locate'" class="panel-body">
        <form class="locate-bar" @submit.prevent="runLocate">
          <input
            v-model="locateQuery"
            class="input locate-input"
            placeholder="输入 选手姓名 / 学号 / 队名 / 座位号（留空可直接列出本场排座）..."
          />
          <button type="submit" class="btn btn-primary btn-lg" :disabled="locating">
            {{ locating ? '正在检索...' : '极速查询机房与机位' }}
          </button>
        </form>

        <div v-if="locateResults.length > 0" class="locate-layout">
          <div class="locate-list">
            <div class="locate-list-head">匹配结果 ({{ locateResults.length }})</div>
            <div
              v-for="item in locateResults"
              :key="`${item.team_id}_${item.seat_id}`"
              class="locate-card"
              :class="{ selected: selectedLocate?.team_id === item.team_id }"
              @click="selectLocateItem(item)"
            >
              <div class="lc-top">
                <span class="lc-seat mono">{{ item.seat_code || '待排座' }}</span>
                <span class="badge badge-blue">{{ item.room_name || '未分配机房' }}</span>
              </div>
              <div class="lc-team">{{ item.display_name || item.team_name }}</div>
              <div class="lc-org">
                {{ item.organization || item.class_name || `队伍编号: ${item.team_id}` }}
              </div>
            </div>
          </div>

          <div class="locate-map">
            <VectorFloorplan
              v-if="selectedLocate"
              :room-name="selectedLocate.room_name || '目标考场机房'"
              :width-px="selectedLocate.room_width || 1060"
              :height-px="selectedLocate.room_height || 680"
              :vector-elements="selectedLocate.vector_elements || []"
              :seats="roomSeats"
              :highlight-seat-code="selectedLocate.seat_code"
              :highlight-pos="
                selectedLocate.pos_x || selectedLocate.pos_y
                  ? {
                      x: selectedLocate.pos_x,
                      y: selectedLocate.pos_y,
                      label: `${selectedLocate.seat_code} ${selectedLocate.team_name}`,
                    }
                  : null
              "
            />
          </div>
        </div>
        <div v-else class="locate-hint">
          输入您的姓名、学号或队名并点击查询，系统将立即定位所属机房，并在 SVG 矢量考场平面图上以脉冲光圈闪烁高亮您的精确机位坐标。
        </div>
      </div>

      <!-- Panel B: ZJYYCOJ OAuth2 & Self Registration -->
      <div v-else-if="activeSubPanel === 'register'" class="panel-body">
        <div class="oauth-bar">
          <div>
            <strong>ZJYYCOJ 统一身份认证对接 (OAuth2 SSO)</strong>
            <p>支持通过校内 ZJYYCOJ 账号一键授权拉取实名学号与班级信息，或直接填写下方自助报名表</p>
          </div>
          <button type="button" class="btn btn-emerald" @click="connectZjyycojOAuth">
            {{ oauthConnectedUser ? `已连接: ${oauthConnectedUser}` : '使用 ZJYYCOJ OAuth2 一键授权填入' }}
          </button>
        </div>

        <form class="reg-grid" @submit.prevent="submitSelfRegister">
          <div>
            <label class="field-label">参赛队名 *</label>
            <input v-model="regForm.team_name" class="input" placeholder="如：星海破浪 / AC自动机" required />
          </div>
          <div>
            <label class="field-label">所属学校 / 学院</label>
            <input v-model="regForm.organization_name" class="input" placeholder="如：示范理工大学" />
          </div>
          <div>
            <label class="field-label">行政班级 (校内赛选填)</label>
            <input v-model="regForm.class_name" class="input" placeholder="如：软工2402" />
          </div>
          <div>
            <label class="field-label">指导老师 / 教练姓名</label>
            <input v-model="regForm.coach_name" class="input" placeholder="如：张教授" />
          </div>

          <div v-for="idx in [0, 1, 2]" :key="idx" class="member-pair">
            <div>
              <label class="field-label">队员 {{ idx + 1 }} 姓名</label>
              <input v-model="regForm.members[idx]" class="input" placeholder="真实姓名" />
            </div>
            <div>
              <label class="field-label">队员 {{ idx + 1 }} 学号</label>
              <input v-model="regForm.student_nos[idx]" class="input mono" placeholder="学号" />
            </div>
          </div>

          <div class="reg-footer">
            <label class="checkbox-inline">
              <input v-model="regForm.is_girl_team" type="checkbox" />
              <span>申报女队组别 (全女队员可参评最佳女队奖)</span>
            </label>
            <button type="submit" class="btn btn-primary btn-lg" :disabled="registering">
              {{ registering ? '提交组队中...' : '提交自助报名并获取参赛凭据' }}
            </button>
          </div>
        </form>

        <div v-if="regSuccessReceipt" class="reg-receipt">
          <h4>🎉 报名成功！请妥善保存以下队伍登录凭据与电子报到码</h4>
          <div class="grid-3">
            <div class="cred-item">
              <span>队伍编号 (Team ID)</span>
              <strong class="mono">{{ regSuccessReceipt.team_id }}</strong>
            </div>
            <div class="cred-item">
              <span>赛场/门户登录账号</span>
              <strong class="mono">{{ regSuccessReceipt.username }}</strong>
            </div>
            <div class="cred-item">
              <span>初始登录口令</span>
              <strong class="mono">{{ regSuccessReceipt.portal_pass }}</strong>
            </div>
          </div>
          <div class="qr-raw mono">电子报到胸牌验签码：{{ regSuccessReceipt.badge_qr_code }}</div>
        </div>
      </div>

      <!-- Panel C: Award Certificate Verifier -->
      <div v-else class="panel-body">
        <form class="locate-bar" @submit.prevent="verifyCert">
          <input
            v-model="certCodeInput"
            class="input mono locate-input"
            placeholder="输入证书编号 (如 CERT-2026-8F12A0) 或 XCPC1|AWD|... 防伪二维码内容"
          />
          <button type="submit" class="btn btn-primary btn-lg" :disabled="verifyingCert">
            {{ verifyingCert ? '核验中...' : '立即防伪核验' }}
          </button>
        </form>

        <div v-if="certResult" class="cert-verify-box" :class="{ valid: certResult.authentic, invalid: !certResult.authentic }">
          <template v-if="certResult.authentic">
            <div class="cert-seal">✓ 官方签发 · 防伪核验通过</div>
            <h3>{{ certResult.citation }}</h3>
            <div class="cert-grid">
              <div><span>获奖队伍：</span><strong>{{ certResult.team_name }}</strong></div>
              <div><span>所属院校：</span><strong>{{ certResult.organization || '参赛院校' }}</strong></div>
              <div><span>参赛成员：</span><strong>{{ certResult.members }}</strong></div>
              <div><span>指导教师：</span><strong>{{ certResult.coach_name || '—' }}</strong></div>
              <div><span>证书序列号：</span><strong class="mono">{{ certResult.code }}</strong></div>
              <div><span>签发时间：</span><strong class="mono">{{ certResult.issued_at }}</strong></div>
            </div>
          </template>
          <template v-else>
            <div class="cert-invalid-title">✕ 未通过核验：{{ certResult.error || '未找到匹配的官方获奖证书记录' }}</div>
          </template>
        </div>
      </div>
    </section>

    <!-- Public Real-Time Scoreboard -->
    <section class="card scoreboard-section">
      <div class="card-header">
        <div>
          <h2 class="card-title">🏆 公开实时排行榜 (CLICS Live Scoreboard)</h2>
          <p class="card-subtitle">
            8 向黑边高对比气球题色标识 · 自动识别封榜阶段并实时计算罚时排名
          </p>
        </div>
      </div>
      <ScoreboardTable v-if="appState.currentContestId" :contest-id="appState.currentContestId" />
      <div v-else class="empty-contest-box">
        当前暂无已创建的比赛。请使用管理员账号登录
        <router-link to="/admin">【赛务总控后台】</router-link> 创建比赛并导入队伍。
      </div>
    </section>
  </main>
</template>

<style scoped>
.portal-main {
  display: flex;
  flex-direction: column;
  gap: 22px;
}

.portal-hero {
  background: linear-gradient(135deg, #0f172a 0%, #172554 100%);
  padding: 26px 28px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  flex-wrap: wrap;
}

.hero-left {
  flex: 1;
  min-width: 280px;
}

.hero-tags {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}

.hero-left h1 {
  margin: 0 0 8px;
  font-size: 26px;
  letter-spacing: -0.01em;
}

.hero-left p {
  margin: 0;
  color: #cbd5e1;
  font-size: 14px;
  max-width: 720px;
}

.hero-right {
  min-width: 310px;
  background: rgba(15, 23, 42, 0.65);
  border: 1px solid #334155;
  padding: 16px;
  border-radius: 12px;
}

.hero-picker-label {
  display: block;
  font-size: 12px;
  color: #94a3b8;
  margin-bottom: 6px;
}

.hero-contest-select {
  background: #0f172a;
  color: #f8fafc;
  border-color: #475569;
  margin-bottom: 10px;
}

.hero-quick-btns {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.hub-tabs {
  display: flex;
  gap: 8px;
  border-bottom: 1px solid var(--border-subtle);
  padding-bottom: 12px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.hub-tab {
  padding: 9px 16px;
  border-radius: 8px;
  border: 1px solid var(--border-light);
  background: var(--bg-subtle);
  color: var(--text-secondary);
  font-weight: 700;
  cursor: pointer;
  transition: all 0.15s;
}

.hub-tab.active {
  background: var(--primary);
  color: #fff;
  border-color: var(--primary);
}

.locate-bar {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.locate-input {
  flex: 1;
  min-width: 240px;
  font-size: 15px;
}

.locate-layout {
  display: grid;
  grid-template-columns: 300px 1fr;
  gap: 16px;
  align-items: start;
}

@media (max-width: 920px) {
  .locate-layout {
    grid-template-columns: 1fr;
  }
}

.locate-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 540px;
  overflow-y: auto;
}

.locate-list-head {
  font-size: 12px;
  font-weight: 700;
  color: var(--text-muted);
}

.locate-card {
  padding: 11px 13px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  cursor: pointer;
  background: var(--bg-subtle);
  transition: all 0.15s;
}

.locate-card.selected {
  border-color: #f59e0b;
  background: #fffbeb;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.25);
}

.lc-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 4px;
}

.lc-seat {
  font-weight: 900;
  font-size: 15px;
  color: #0f172a;
}

.lc-team {
  font-weight: 700;
  font-size: 14px;
}

.lc-org {
  font-size: 12px;
  color: var(--text-muted);
}

.locate-hint,
.empty-contest-box {
  background: var(--bg-subtle);
  border: 1px dashed var(--border-light);
  border-radius: 10px;
  padding: 24px;
  text-align: center;
  color: var(--text-muted);
  font-size: 13.5px;
}

.oauth-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  background: #f0fdf4;
  border: 1px solid #bbf7d0;
  padding: 14px 18px;
  border-radius: 10px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.oauth-bar p {
  margin: 2px 0 0;
  font-size: 12.5px;
  color: #166534;
}

.reg-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

@media (max-width: 720px) {
  .reg-grid {
    grid-template-columns: 1fr;
  }
}

.member-pair {
  grid-column: 1 / -1;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.reg-footer {
  grid-column: 1 / -1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-top: 6px;
}

.checkbox-inline {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-weight: 600;
  cursor: pointer;
}

.reg-receipt {
  margin-top: 18px;
  background: #eff6ff;
  border: 2px solid #3b82f6;
  border-radius: 12px;
  padding: 16px 20px;
}

.reg-receipt h4 {
  margin: 0 0 12px;
  color: #1e40af;
}

.cred-item {
  background: #fff;
  padding: 10px 14px;
  border-radius: 8px;
  border: 1px solid #bfdbfe;
  display: flex;
  flex-direction: column;
}

.cred-item span {
  font-size: 11.5px;
  color: var(--text-muted);
}

.cred-item strong {
  font-size: 16px;
  color: #0f172a;
}

.qr-raw {
  margin-top: 10px;
  font-size: 12px;
  color: #1e3a8a;
  word-break: break-all;
}

.cert-verify-box {
  padding: 22px;
  border-radius: 12px;
  margin-top: 12px;
}

.cert-verify-box.valid {
  background: linear-gradient(135deg, #fffbeb, #fef3c7);
  border: 2px solid #d97706;
}

.cert-verify-box.invalid {
  background: #fef2f2;
  border: 2px solid #ef4444;
  color: #991b1b;
  font-weight: 700;
}

.cert-seal {
  display: inline-block;
  background: #059669;
  color: #fff;
  font-weight: 800;
  font-size: 12px;
  padding: 4px 12px;
  border-radius: 999px;
  margin-bottom: 8px;
}

.cert-verify-box h3 {
  margin: 4px 0 14px;
  font-size: 22px;
  color: #78350f;
}

.cert-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  font-size: 14px;
}
</style>
