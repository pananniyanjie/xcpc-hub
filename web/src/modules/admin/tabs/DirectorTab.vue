<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { CONTEST_STAGE_OPTIONS } from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import {
  appState,
  currentContest,
  loadContests,
  setCurrentContestId,
  notify,
} from '@/shared/store'

const contestForm = ref({
  id: 'xcpc2026',
  name: '2026 浙江省大学生程序设计竞赛 (XCPC-Hub 正式赛)',
  mode: 'multi_school',
  exam_mode: 'offline_ide',
  upstream_type: 'zjyycoj',
  start_time: '',
  duration_sec: 18000,
  freeze_duration_sec: 3600,
  penalty_minutes: 20,
  balloon_signoff_mode: 'MANUAL_SIGN',
  problem_count: 11,
})

const configPatch = ref({
  statement_pdf_url: '',
  banner_url: '',
  notice_markdown: '1. 严禁携带任何电子通信设备或连接外网；\n2. 遇到死机请点击呼叫巡考，支持1秒无损热换座。',
})

const stageTargetRoom = ref('')
const broadcastForm = ref({
  room_id: '',
  level: 'INFO',
  title: '命题组题目澄清通知',
  content: '',
})
const broadcasts = ref<any[]>([])

const adapterForm = ref({
  upstream_type: 'zjyycoj',
  base_url: 'http://127.0.0.1:8888/api/contests/1001',
  username: 'cds_reader',
  password: '',
  interval_ms: 2000,
})

const replayForm = ref({
  file_path: '../event-feed.ndjson',
  speed: 20,
})

const portalUsers = ref<any[]>([])
const newUserForm = ref({
  username: '',
  password: '',
  role: 'proctor',
  contest_id: '',
  org_id: '',
  team_id: '',
  display_name: '',
})

const teamsExcelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'teams') : '#'
)

function syncFromCurrentContest() {
  const c = currentContest.value
  if (!c) return
  contestForm.value.id = c.id
  contestForm.value.name = c.name
  contestForm.value.mode = c.mode
  contestForm.value.exam_mode = c.exam_mode
  contestForm.value.upstream_type = c.upstream_type
  contestForm.value.start_time = c.start_time
  contestForm.value.duration_sec = c.duration_sec
  contestForm.value.freeze_duration_sec = c.freeze_duration_sec
  contestForm.value.penalty_minutes = c.penalty_minutes
  contestForm.value.balloon_signoff_mode = c.balloon_signoff_mode
  configPatch.value.statement_pdf_url = c.statement_pdf_url || ''
  configPatch.value.banner_url = c.banner_url || ''
}

async function saveContest() {
  try {
    const res = await apiFetch<{ id: string }>('/api/v1/contests', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(contestForm.value),
    })
    await loadContests()
    setCurrentContestId(res.id)
    notify(`赛事 [${res.id}] 创建/保存成功，已自动初始化气球题色表！`, 'success')
  } catch (err: any) {
    notify(`保存赛事失败: ${err.message}`, 'error')
  }
}

async function saveContestConfig() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/config`, {
      method: 'PUT',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(configPatch.value),
    })
    await loadContests()
    notify('赛事题面 PDF 与须知配置已热推下发！', 'success')
  } catch (err: any) {
    notify(`更新配置失败: ${err.message}`, 'error')
  }
}

async function setContestStage(stageCode: string) {
  const cid = appState.currentContestId
  if (!cid) {
    notify('请先创建或选择一场赛事', 'warn')
    return
  }
  try {
    const res = await apiFetch<any>(`/api/v1/contests/${encodeURIComponent(cid)}/stage`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        stage: stageCode,
        room_id: stageTargetRoom.value.trim(),
      }),
    })
    await loadContests()
    notify(
      `全场赛程阶段已推进至 [${stageCode}] (实时送达 ${res.delivered_devices ?? 0} 台在线设备)`,
      'success'
    )
  } catch (err: any) {
    notify(`阶段切换失败: ${err.message}`, 'error')
  }
}

async function publishBroadcast() {
  const cid = appState.currentContestId
  if (!cid || !broadcastForm.value.content.trim()) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/broadcasts`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(broadcastForm.value),
    })
    broadcastForm.value.content = ''
    notify('赛务广播已实时推送到全场客户端与大屏！', 'success')
    await fetchLists()
  } catch (err: any) {
    notify(`发布广播失败: ${err.message}`, 'error')
  }
}

async function startAdapter() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/adapter/start`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(adapterForm.value),
    })
    notify(`上游 ${adapterForm.value.upstream_type} 实时评测适配器已启动！`, 'success')
  } catch (err: any) {
    notify(`启动适配器失败: ${err.message}`, 'error')
  }
}

async function startReplay() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    const res = await apiFetch<any>(`/api/v1/contests/${encodeURIComponent(cid)}/adapter/replay`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(replayForm.value),
    })
    notify(`NDJSON 历史评测流 ${replayForm.value.speed}x 倍速回放已启动 (${res.instant_ingested ?? 0} 条预载)`, 'success')
  } catch (err: any) {
    notify(`启动回放失败: ${err.message}`, 'error')
  }
}

async function createStaffUser() {
  if (!newUserForm.value.username.trim()) return
  try {
    await apiFetch('/api/v1/auth/users', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        ...newUserForm.value,
        contest_id: newUserForm.value.contest_id || appState.currentContestId,
        room_scopes: [],
      }),
    })
    notify(`角色账号 ${newUserForm.value.username} 保存成功`, 'success')
    newUserForm.value.username = ''
    newUserForm.value.password = ''
    await fetchLists()
  } catch (err: any) {
    notify(`保存账号失败: ${err.message}`, 'error')
  }
}

async function fetchLists() {
  const tok = getEffectiveStaffToken()
  try {
    const uList = await apiFetch<any[]>('/api/v1/auth/users', { tokenOverride: tok })
    portalUsers.value = Array.isArray(uList) ? uList : []
  } catch {
    // ignore
  }
  if (appState.currentContestId) {
    try {
      const bList = await apiFetch<any[]>(
        `/api/v1/contests/${encodeURIComponent(appState.currentContestId)}/broadcasts`
      )
      broadcasts.value = Array.isArray(bList) ? bList : []
    } catch {
      // ignore
    }
  }
}

watch(
  () => appState.currentContestId,
  () => {
    syncFromCurrentContest()
    void fetchLists()
  }
)

onMounted(() => {
  syncFromCurrentContest()
  void fetchLists()
})
</script>

<template>
  <div class="tab-stack">
    <!-- 1. 7-Stage Contest Lifecycle Controller -->
    <section class="card stage-cockpit">
      <div class="card-header">
        <div>
          <h2 class="card-title">🚀 全场 7 阶段赛程状态推进总控台</h2>
          <p class="card-subtitle">
            当前赛事阶段：<strong>{{ currentContest?.exam_stage || '未选择赛事' }}</strong> ·
            支持全场广播或按单机房独立推进（留空机房 ID 即控制全场）
          </p>
        </div>
        <div style="display: flex; gap: 8px; align-items: center">
          <input
            v-model="stageTargetRoom"
            class="input mono"
            style="width: 170px"
            placeholder="指定机房ID (选填)"
          />
          <a :href="teamsExcelUrl" class="btn btn-emerald btn-sm" target="_blank">
            📊 导出队伍总表 (.xlsx)
          </a>
        </div>
      </div>

      <div class="stage-btn-grid">
        <button
          v-for="st in CONTEST_STAGE_OPTIONS"
          :key="st.code"
          type="button"
          class="stage-btn"
          :class="{ active: currentContest?.exam_stage === st.code }"
          @click="setContestStage(st.code)"
        >
          <span class="st-code mono">{{ st.code }}</span>
          <strong>{{ st.label }}</strong>
        </button>
      </div>
    </section>

    <div class="grid-2">
      <!-- 2. Upsert Contest & Config -->
      <section class="card">
        <div class="card-header">
          <h3 class="card-title">⚙ 创建 / 配置赛事核心参数</h3>
        </div>
        <form class="form-grid" @submit.prevent="saveContest">
          <div>
            <label class="field-label">赛事唯一 ID</label>
            <input v-model="contestForm.id" class="input mono" placeholder="demo2026" required />
          </div>
          <div>
            <label class="field-label">赛事全称</label>
            <input v-model="contestForm.name" class="input" required />
          </div>
          <div>
            <label class="field-label">办赛模式</label>
            <select v-model="contestForm.mode" class="select">
              <option value="multi_school">多校正式赛 (省赛/区域赛/邀请赛)</option>
              <option value="school">校内选拔赛 / 新生赛 (展示班级)</option>
            </select>
          </div>
          <div>
            <label class="field-label">初始化题目数量 (自动配气球色)</label>
            <input v-model.number="contestForm.problem_count" type="number" min="1" max="13" class="input" />
          </div>
          <div>
            <label class="field-label">比赛时长 (秒，如 18000 = 5h)</label>
            <input v-model.number="contestForm.duration_sec" type="number" class="input mono" />
          </div>
          <div>
            <label class="field-label">封榜时长 (秒，如 3600 = 最后1h)</label>
            <input v-model.number="contestForm.freeze_duration_sec" type="number" class="input mono" />
          </div>
          <div style="grid-column: 1 / -1">
            <label class="field-label">计划开赛时间 (ISO8601，留空默认30分钟后)</label>
            <input v-model="contestForm.start_time" class="input mono" placeholder="2026-11-30T09:00:00+08:00" />
          </div>
          <div style="grid-column: 1 / -1">
            <button type="submit" class="btn btn-primary" style="width: 100%">
              💾 一键创建 / 保存赛事并生成题目调色盘
            </button>
          </div>
        </form>

        <hr class="sep" />

        <form class="form-grid" @submit.prevent="saveContestConfig">
          <div style="grid-column: 1 / -1">
            <label class="field-label">电子题面 PDF 地址 (`statement_pdf_url` 热推送)</label>
            <input v-model="configPatch.statement_pdf_url" class="input mono" placeholder="/assets/statement.pdf" />
          </div>
          <div style="grid-column: 1 / -1">
            <label class="field-label">考前检录必读考场须知 (Markdown)</label>
            <textarea v-model="configPatch.notice_markdown" rows="2" class="textarea"></textarea>
          </div>
          <div style="grid-column: 1 / -1">
            <button type="submit" class="btn btn-ghost btn-sm">热更新题面与考场须知</button>
          </div>
        </form>
      </section>

      <!-- 3. Broadcast + Upstream Adapter / NDJSON Replay -->
      <div class="tab-stack">
        <section class="card">
          <div class="card-header">
            <h3 class="card-title">📢 发布全场 / 分机房赛务广播</h3>
          </div>
          <form class="form-grid" @submit.prevent="publishBroadcast">
            <div>
              <label class="field-label">告警/通知等级</label>
              <select v-model="broadcastForm.level" class="select">
                <option value="INFO">普通通知 (INFO)</option>
                <option value="WARN">重要澄清 (WARN)</option>
                <option value="CRITICAL">紧急强弹窗 (CRITICAL)</option>
              </select>
            </div>
            <div>
              <label class="field-label">目标机房 ID (留空=全场)</label>
              <input v-model="broadcastForm.room_id" class="input mono" placeholder="全场广播" />
            </div>
            <div style="grid-column: 1 / -1">
              <label class="field-label">广播标题</label>
              <input v-model="broadcastForm.title" class="input" required />
            </div>
            <div style="grid-column: 1 / -1">
              <label class="field-label">正文内容</label>
              <textarea v-model="broadcastForm.content" rows="2" class="textarea" placeholder="如：C 题数据范围修正为 N <= 2e5..." required></textarea>
            </div>
            <div style="grid-column: 1 / -1">
              <button type="submit" class="btn btn-amber">立即推送赛务广播</button>
            </div>
          </form>
          <div v-if="broadcasts.length > 0" class="mini-bcast-log">
            <div v-for="b in broadcasts.slice(0, 3)" :key="b.id" class="mini-bcast-row">
              <span class="badge badge-slate">{{ b.level }}</span>
              <strong>{{ b.title }}:</strong> {{ b.content }}
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-header">
            <h3 class="card-title">🔌 ZJYYCOJ / DOMjudge 适配器 & NDJSON 倍速回放</h3>
          </div>
          <form class="form-grid" @submit.prevent="startAdapter">
            <div>
              <label class="field-label">上游评测系统类型</label>
              <select v-model="adapterForm.upstream_type" class="select">
                <option value="zjyycoj">ZJYYCOJ 原生接口适配</option>
                <option value="domjudge">DOMjudge / 标准 CLICS API</option>
              </select>
            </div>
            <div>
              <label class="field-label">轮询/流间隔 (ms)</label>
              <input v-model.number="adapterForm.interval_ms" type="number" class="input mono" />
            </div>
            <div style="grid-column: 1 / -1">
              <label class="field-label">上游 API 地址</label>
              <input v-model="adapterForm.base_url" class="input mono" />
            </div>
            <div style="grid-column: 1 / -1">
              <button type="submit" class="btn btn-primary btn-sm">▶ 启动实时上游评测同步器</button>
            </div>
          </form>

          <hr class="sep" />

          <form class="replay-bar" @submit.prevent="startReplay">
            <input
              v-model="replayForm.file_path"
              class="input mono"
              style="flex: 1"
              placeholder="../event-feed.ndjson"
            />
            <select v-model.number="replayForm.speed" class="select" style="width: 110px">
              <option :value="1">1x 原速</option>
              <option :value="10">10x 倍速</option>
              <option :value="20">20x 倍速</option>
              <option :value="100">100x 极速</option>
            </select>
            <button type="submit" class="btn btn-emerald btn-sm">⏩ 启动历史 NDJSON 回放</button>
          </form>
        </section>
      </div>
    </div>

    <!-- 4. Staff & Role Users Table (with Excel export) -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">👥 角色门户账号与 API Token 授权列表</h3>
          <p class="card-subtitle">支持创建分机房监考员、带队教练、摄影师及气球协同员专属凭据</p>
        </div>
        <a :href="teamsExcelUrl" class="btn btn-ghost btn-sm" target="_blank">
          📥 导出 Excel (.xlsx)
        </a>
      </div>

      <form class="user-add-bar" @submit.prevent="createStaffUser">
        <input v-model="newUserForm.username" class="input" placeholder="登录用户名" required />
        <input v-model="newUserForm.password" class="input" placeholder="登录密码" required />
        <select v-model="newUserForm.role" class="select">
          <option value="admin">总控管理员 (admin)</option>
          <option value="proctor">监考员 (proctor)</option>
          <option value="coach">带队教练 (coach)</option>
          <option value="balloon">气球/打印协同 (balloon)</option>
          <option value="presAdmin">播控/摄影师 (presAdmin)</option>
          <option value="team">参赛队伍 (team)</option>
        </select>
        <input v-model="newUserForm.org_id" class="input mono" placeholder="关联 org_id (教练填)" />
        <input v-model="newUserForm.display_name" class="input" placeholder="显示姓名" />
        <button type="submit" class="btn btn-primary btn-sm">新增/更新账号</button>
      </form>

      <div class="table-wrap" style="margin-top: 12px">
        <table class="data-table">
          <thead>
            <tr>
              <th>用户名</th>
              <th>角色权限</th>
              <th>显示名称</th>
              <th>关联组织 / 队伍</th>
              <th>API Bearer Token</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="u in portalUsers" :key="u.id">
              <td class="mono"><strong>{{ u.username }}</strong></td>
              <td><span class="badge badge-blue">{{ u.role }}</span></td>
              <td>{{ u.display_name }}</td>
              <td class="mono">{{ u.org_id || u.team_id || '全场' }}</td>
              <td class="mono" style="font-size: 11.5px; color: #475569">{{ u.api_token }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.tab-stack {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.stage-btn-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
  gap: 10px;
}

.stage-btn {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 2px solid var(--border-subtle);
  background: var(--bg-subtle);
  cursor: pointer;
  text-align: left;
  transition: all 0.15s;
}

.stage-btn:hover {
  border-color: var(--primary);
  background: #eff6ff;
}

.stage-btn.active {
  border-color: #059669;
  background: #ecfdf5;
}

.st-code {
  font-size: 11px;
  color: var(--text-muted);
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.sep {
  border: 0;
  border-top: 1px dashed var(--border-light);
  margin: 14px 0;
}

.replay-bar {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.mini-bcast-log {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
}

.mini-bcast-row {
  padding: 6px 10px;
  background: var(--bg-subtle);
  border-radius: 6px;
}

.user-add-bar {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
}

@media (max-width: 980px) {
  .user-add-bar {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
