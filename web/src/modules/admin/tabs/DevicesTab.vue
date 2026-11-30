<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import type { DeviceItem } from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import { appState, notify } from '@/shared/store'

const devices = ref<DeviceItem[]>([])
const presClients = ref<any[]>([])
const loading = ref(false)
const filterType = ref('')
const generatedDevQr = ref<{ client_id: string; code: string } | null>(null)

const cmdForm = ref({
  scopeType: 'CONTEST' as 'CLIENT' | 'ROOM' | 'TYPE' | 'CONTEST',
  scopeTarget: '*',
  action: 'SET_SCENE',
  scenePreset: 'dashboard',
  payloadJson: '{"scene":"dashboard"}',
})

const filteredDevices = computed(() => {
  if (!filterType.value) return devices.value
  return devices.value.filter((d) => d.client_type === filterType.value)
})

const exportAlertsUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'alerts') : '#'
)

function applyPreset(action: string, payloadObj: Record<string, any>, scopeType?: any, scopeTarget?: string) {
  cmdForm.value.action = action
  cmdForm.value.payloadJson = JSON.stringify(payloadObj, null, 2)
  if (scopeType) cmdForm.value.scopeType = scopeType
  if (scopeTarget !== undefined) cmdForm.value.scopeTarget = scopeTarget
}

async function fetchDevices() {
  loading.value = true
  try {
    const res = await apiFetch<{
      devices: DeviceItem[]
      presentation_clients: any[]
    }>('/api/v1/devices', { tokenOverride: getEffectiveStaffToken() })
    devices.value = Array.isArray(res.devices) ? res.devices : []
    presClients.value = Array.isArray(res.presentation_clients) ? res.presentation_clients : []
  } catch (err: any) {
    notify(`加载设备列表失败: ${err.message}`, 'error')
  } finally {
    loading.value = false
  }
}

async function sendRemoteCommand() {
  const cid = appState.currentContestId || 'DEFAULT'
  let parsedPayload: any = {}
  try {
    parsedPayload = cmdForm.value.payloadJson.trim()
      ? JSON.parse(cmdForm.value.payloadJson)
      : {}
  } catch {
    notify('指令 Payload 不是合法的 JSON 格式', 'error')
    return
  }

  try {
    const target =
      cmdForm.value.scopeType === 'CONTEST' && cmdForm.value.scopeTarget === '*'
        ? cid
        : cmdForm.value.scopeTarget
    const res = await apiFetch<{ command_id: string; delivered: number }>('/api/v1/devices/command', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        contest_id: cid,
        scope: {
          type: cmdForm.value.scopeType,
          target,
        },
        action: cmdForm.value.action,
        payload: parsedPayload,
      }),
    })
    notify(
      `远控指令 [${cmdForm.value.action}] 已下发 (${res.command_id})，实时投递 ${res.delivered} 台在线终端！`,
      'success'
    )
  } catch (err: any) {
    notify(`下发远控指令失败: ${err.message}`, 'error')
  }
}

async function showDeviceScreenQR(clientId: string) {
  const cid = appState.currentContestId || 'DEFAULT'
  try {
    const res = await apiFetch<{ code: string; client_id: string }>(
      `/api/v1/scan/dev-qr/${encodeURIComponent(clientId)}?contest_id=${encodeURIComponent(cid)}`
    )
    generatedDevQr.value = res
  } catch (err: any) {
    notify(`生成屏幕码失败: ${err.message}`, 'error')
  }
}

function targetSingleDevice(dev: DeviceItem) {
  cmdForm.value.scopeType = 'CLIENT'
  cmdForm.value.scopeTarget = dev.client_id
  notify(`已锁定单机远控目标: ${dev.client_id}`, 'info')
}

onMounted(() => {
  void fetchDevices()
})
</script>

<template>
  <div class="dev-stack">
    <!-- Remote Command Dispatch Console -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">📡 全终端统一 WSS 超级远程控制中心</h2>
          <p class="card-subtitle">
            支持按【单机 / 机房 / 终端类型 / 全场】毫秒级推送大屏切场景、功能开关、锁屏与热更新指令（离线设备自动进信箱）
          </p>
        </div>
        <div style="display: flex; gap: 8px">
          <a :href="exportAlertsUrl" class="btn btn-emerald btn-sm" target="_blank">
            📊 导出设备与异常记录 (.xlsx)
          </a>
          <button class="btn btn-ghost btn-sm" @click="fetchDevices">
            {{ loading ? '同步中...' : '刷新在线设备' }}
          </button>
        </div>
      </div>

      <!-- Quick Scene & Control Presets -->
      <div class="preset-bar">
        <span class="preset-lbl">一键大屏播控 / 管控预设：</span>
        <button
          class="btn btn-sm btn-dark"
          @click="applyPreset('SET_SCENE', { scene: 'seats' }, 'TYPE', 'screen')"
        >
          切大屏: 赛前座位图
        </button>
        <button
          class="btn btn-sm btn-dark"
          @click="applyPreset('SET_SCENE', { scene: 'countdown' }, 'TYPE', 'screen')"
        >
          切大屏: NTP 倒计时
        </button>
        <button
          class="btn btn-sm btn-dark"
          @click="applyPreset('SET_SCENE', { scene: 'dashboard' }, 'TYPE', 'screen')"
        >
          切大屏: 态势综合榜
        </button>
        <button
          class="btn btn-sm btn-dark"
          @click="applyPreset('SET_SCENE', { scene: 'resolver' }, 'TYPE', 'screen')"
        >
          切大屏: Web 滚榜揭晓
        </button>
        <button
          class="btn btn-sm btn-dark"
          @click="applyPreset('SET_SCENE', { scene: 'ceremony' }, 'TYPE', 'screen')"
        >
          切大屏: 颁奖典礼PPT
        </button>
        <button
          class="btn btn-sm btn-amber"
          @click="applyPreset('TOGGLE_FEATURE', { usb_guard: true, network_whitelist: true, hls_capture: true }, 'TYPE', 'exam')"
        >
          考试机: 功能开关策略
        </button>
        <button
          class="btn btn-sm btn-rose"
          @click="applyPreset('FORCE_HOT_UPDATE', { channel: 'stable', p2p_prefer: true }, 'CONTEST', '*')"
        >
          全场: 强制 P2P 热更新
        </button>
      </div>

      <form class="cmd-grid" @submit.prevent="sendRemoteCommand">
        <div>
          <label class="field-label">作用域维度 (Scope Type)</label>
          <select v-model="cmdForm.scopeType" class="select">
            <option value="CONTEST">全场广播 (CONTEST)</option>
            <option value="TYPE">按终端类型 (TYPE: exam/screen/balloon_printer...)</option>
            <option value="ROOM">按物理机房 (ROOM)</option>
            <option value="CLIENT">精准单机 (CLIENT)</option>
          </select>
        </div>
        <div>
          <label class="field-label">目标标识 (Target ID / *)</label>
          <input v-model="cmdForm.scopeTarget" class="input mono" placeholder="* / screen / room_302 / client_id" />
        </div>
        <div>
          <label class="field-label">指令动作码 (Action)</label>
          <input v-model="cmdForm.action" class="input mono" placeholder="SET_SCENE / FORCE_HOT_UPDATE" required />
        </div>
        <div style="grid-column: 1 / -1">
          <label class="field-label">指令 JSON 负载 (Payload)</label>
          <textarea v-model="cmdForm.payloadJson" rows="3" class="textarea mono"></textarea>
        </div>
        <div style="grid-column: 1 / -1">
          <button type="submit" class="btn btn-primary">🚀 立即通过 `/api/v1/devices/command` 下发远控指令</button>
        </div>
      </form>
    </section>

    <!-- Connected Devices Table -->
    <section class="card">
      <div class="card-header">
        <div>
          <h3 class="card-title">
            🖥 全场注册终端列表 ({{ filteredDevices.length }} 台设备 · 官方 Presentation 客户端 {{ presClients.length }} 台)
          </h3>
        </div>
        <select v-model="filterType" class="select" style="width: 210px">
          <option value="">全部终端类型</option>
          <option value="exam">考试客户机 (exam)</option>
          <option value="screen">Web 大屏端 (screen)</option>
          <option value="command">指挥中心屏 (command)</option>
          <option value="balloon_printer">热敏小票打印端 (balloon_printer)</option>
          <option value="code_printer">代码激光打印端 (code_printer)</option>
        </select>
      </div>

      <div v-if="generatedDevQr" class="qr-banner mono">
        <span>设备 [{{ generatedDevQr.client_id }}] 裸机配座二维码：<strong>{{ generatedDevQr.code }}</strong></span>
        <button class="btn btn-ghost btn-sm" @click="generatedDevQr = null">收起</button>
      </div>

      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>在线状态</th>
              <th>终端类型</th>
              <th>Client ID / 名称</th>
              <th>机房与绑定座位</th>
              <th>IP 地址 / 版本</th>
              <th>最后心跳</th>
              <th>单机管控操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="filteredDevices.length === 0">
              <td colspan="7" style="text-align: center; padding: 26px; color: #64748b">
                当前无匹配终端连接（打开 `/screen` 或启动客户端后将自动注册上线）
              </td>
            </tr>
            <tr v-for="d in filteredDevices" :key="d.client_id">
              <td>
                <span class="badge" :class="d.status === 'online' ? 'badge-emerald' : 'badge-slate'">
                  {{ d.status }}
                </span>
              </td>
              <td><span class="badge badge-blue">{{ d.client_type }}</span></td>
              <td>
                <div class="mono" style="font-weight: 700">{{ d.client_id }}</div>
                <div style="font-size: 11.5px; color: #64748b">{{ d.name }}</div>
              </td>
              <td class="mono">{{ d.room_id || '—' }} · {{ d.seat_code || '未绑座' }}</td>
              <td class="mono">{{ d.ip_addr }} ({{ d.version }})</td>
              <td class="mono" style="font-size: 11.5px">{{ d.last_seen_at }}</td>
              <td>
                <div style="display: flex; gap: 6px">
                  <button class="btn btn-primary btn-sm" @click="targetSingleDevice(d)">单机选定</button>
                  <button class="btn btn-ghost btn-sm" @click="showDeviceScreenQR(d.client_id)">屏幕配座码</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.dev-stack {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.preset-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 12px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  margin-bottom: 14px;
}

.preset-lbl {
  font-size: 12px;
  font-weight: 700;
  color: var(--text-muted);
}

.cmd-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 820px) {
  .cmd-grid {
    grid-template-columns: 1fr;
  }
}

.qr-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  background: #eff6ff;
  border: 1px solid #93c5fd;
  padding: 10px 14px;
  border-radius: 8px;
  margin-bottom: 12px;
  font-size: 12.5px;
  word-break: break-all;
}
</style>
