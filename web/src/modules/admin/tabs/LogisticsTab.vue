<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import type { BalloonTask, CodePrintJob, ReceiptTemplate } from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import { appState, currentContest, loadContests, notify } from '@/shared/store'
import ReceiptPreview from '@/shared/components/ReceiptPreview.vue'
import BalloonBadge from '@/shared/components/BalloonBadge.vue'

const balloons = ref<BalloonTask[]>([])
const prints = ref<CodePrintJob[]>([])
const loading = ref(false)

const receiptTpl = ref<ReceiptTemplate>({
  header_title: 'XCPC 气球派发单',
  SubTitle: '',
  sub_title: '请核对机房与座位号准确派送',
  paper_width_mm: 58,
  seat_font_scale: 2,
  show_org_and_team: true,
  show_first_blood: true,
  show_qrcode: true,
  show_barcode: true,
  footer_text: '扫码即可核销送达 / 卡纸重打 / 寻座导航',
} as any)

// Staff Scanner Resolve & Action Console
const scanCode = ref('')
const scanResolved = ref<any | null>(null)
const scanParamSeatId = ref('')
const scanParamTeamId = ref('')

const balloonsExcelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'balloons') : '#'
)

const isPaused = computed(() => Boolean(currentContest.value?.balloon_print_paused))
const signoffMode = computed(() => currentContest.value?.balloon_signoff_mode || 'MANUAL_SIGN')

async function loadAllLogistics() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  try {
    const [bList, pList, tpl] = await Promise.all([
      apiFetch<BalloonTask[]>(`/api/v1/contests/${encodeURIComponent(cid)}/balloons`),
      apiFetch<CodePrintJob[]>(`/api/v1/contests/${encodeURIComponent(cid)}/prints`),
      apiFetch<ReceiptTemplate>(`/api/v1/contests/${encodeURIComponent(cid)}/receipt-template`),
    ])
    balloons.value = Array.isArray(bList) ? bList : []
    prints.value = Array.isArray(pList) ? pList : []
    if (tpl && tpl.header_title !== undefined) {
      receiptTpl.value = tpl
    }
  } catch {
    // ignore
  } finally {
    loading.value = false
  }
}

async function toggleSignoffMode(mode: 'MANUAL_SIGN' | 'AUTO_SIGN_ON_PRINT') {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/config`, {
      method: 'PUT',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({ balloon_signoff_mode: mode }),
    })
    await loadContests()
    notify(
      mode === 'AUTO_SIGN_ON_PRINT'
        ? '已切为【打印即视为签收】模式：出票瞬间自动结单'
        : '已切为【手动扫码签收】模式：需志愿者扫码或点击核销送达',
      'success'
    )
  } catch (err: any) {
    notify(`切换签收模式失败: ${err.message}`, 'error')
  }
}

async function togglePrintPaused(nextPaused: boolean) {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    const res = await apiFetch<{ paused: boolean; resumed_flushed: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/balloons/pause`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify({ paused: nextPaused, room_id: '' }),
      }
    )
    await loadContests()
    notify(
      res.paused
        ? '已暂停热敏小票自动出纸（换纸保护中，新 AC 将安全排队）'
        : `已恢复自动打印！积压队列已顺序补打 ${res.resumed_flushed} 张`,
      'success'
    )
  } catch (err: any) {
    notify(`切换启停失败: ${err.message}`, 'error')
  }
}

async function saveTemplate() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/receipt-template`, {
      method: 'PUT',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(receiptTpl.value),
    })
    notify(`已保存 ${receiptTpl.value.paper_width_mm}mm 小票模板并实时热推至全部打印端！`, 'success')
  } catch (err: any) {
    notify(`保存模板失败: ${err.message}`, 'error')
  }
}

async function reprintTicket(id: string) {
  try {
    await apiFetch(`/api/v1/balloons/${encodeURIComponent(id)}/reprint`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
    })
    notify('已下发小票重打指令', 'success')
    await loadAllLogistics()
  } catch (err: any) {
    notify(`重打失败: ${err.message}`, 'error')
  }
}

async function markPrinted(id: string) {
  try {
    await apiFetch(`/api/v1/balloons/${encodeURIComponent(id)}/printed`, {
      method: 'POST',
    })
    await loadAllLogistics()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function markDelivered(id: string) {
  try {
    await apiFetch(`/api/v1/balloons/${encodeURIComponent(id)}/delivered`, {
      method: 'POST',
      body: JSON.stringify({ rider_id: 'admin_desk' }),
    })
    await loadAllLogistics()
  } catch (err: any) {
    notify(err.message, 'error')
  }
}

async function resolveScan() {
  if (!scanCode.value.trim()) return
  try {
    scanResolved.value = await apiFetch('/api/v1/staff/scan/resolve', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({ code: scanCode.value.trim() }),
    })
    notify('二维码/条码验签解析成功', 'success')
  } catch (err: any) {
    notify(`解析失败: ${err.message}`, 'error')
  }
}

async function runScanAction(action: string) {
  if (!scanCode.value.trim()) return
  try {
    await apiFetch('/api/v1/staff/scan/action', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        code: scanCode.value.trim(),
        action,
        params: {
          seat_id: scanParamSeatId.value,
          team_id: scanParamTeamId.value,
          rider_id: 'staff_desk',
        },
      }),
    })
    notify(`扫码动作 [${action}] 执行成功！`, 'success')
    await loadAllLogistics()
  } catch (err: any) {
    notify(`执行动作失败: ${err.message}`, 'error')
  }
}

watch(
  () => appState.currentContestId,
  () => {
    void loadAllLogistics()
  }
)

onMounted(() => {
  void loadAllLogistics()
})
</script>

<template>
  <div class="logi-stack">
    <!-- 1. Signoff Mode & Print Start/Pause Control Strip -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">🎈 气球小票双签收策略 & 热敏打印启停总控</h2>
          <p class="card-subtitle">支持换纸暂停排队保护，恢复打印时自动按 AC 先后顺序补齐积压小票</p>
        </div>
        <div style="display: flex; gap: 8px">
          <a :href="balloonsExcelUrl" class="btn btn-emerald btn-sm" target="_blank">
            📊 导出气球派送流水 (.xlsx)
          </a>
          <button class="btn btn-ghost btn-sm" @click="loadAllLogistics">
            {{ loading ? '刷新中...' : '刷新队列' }}
          </button>
        </div>
      </div>

      <div class="mode-switch-grid">
        <div class="switch-group">
          <span class="field-label">气球核销签收模式：</span>
          <div class="btn-pair">
            <button
              class="btn"
              :class="signoffMode === 'MANUAL_SIGN' ? 'btn-primary' : 'btn-ghost'"
              @click="toggleSignoffMode('MANUAL_SIGN')"
            >
              ✍ 手动/扫码签收 (MANUAL_SIGN)
            </button>
            <button
              class="btn"
              :class="signoffMode === 'AUTO_SIGN_ON_PRINT' ? 'btn-primary' : 'btn-ghost'"
              @click="toggleSignoffMode('AUTO_SIGN_ON_PRINT')"
            >
              ⚡ 打印即视为签收 (AUTO_SIGN_ON_PRINT)
            </button>
          </div>
        </div>

        <div class="switch-group">
          <span class="field-label">热敏打印机出纸状态：</span>
          <div class="btn-pair">
            <button
              class="btn"
              :class="!isPaused ? 'btn-emerald' : 'btn-ghost'"
              @click="togglePrintPaused(false)"
            >
              ▶ 开始正常打印 (运行中)
            </button>
            <button
              class="btn"
              :class="isPaused ? 'btn-amber' : 'btn-ghost'"
              @click="togglePrintPaused(true)"
            >
              ⏸ 暂停打印 (卡纸/换纸保护)
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- 2. Visual 58mm / 80mm Receipt Template Editor + Live Thermal Preview -->
    <div class="grid-2">
      <section class="card">
        <div class="card-header">
          <div>
            <h3 class="card-title">🧾 58mm / 80mm 热敏小票模板可视化编辑器</h3>
            <p class="card-subtitle">右侧实时渲染 ESC/POS 仿真热敏纸效果，保存即热推至各机房打印站</p>
          </div>
        </div>

        <form class="tpl-form" @submit.prevent="saveTemplate">
          <div class="grid-2">
            <div>
              <label class="field-label">热敏纸宽规格</label>
              <select v-model.number="receiptTpl.paper_width_mm" class="select">
                <option :value="58">58mm 标准热敏纸</option>
                <option :value="80">80mm 宽幅热敏纸</option>
              </select>
            </div>
            <div>
              <label class="field-label">座位号大字放大倍率 (1x ~ 4x)</label>
              <input
                v-model.number="receiptTpl.seat_font_scale"
                type="range"
                min="1"
                max="4"
                step="1"
                style="width: 100%; margin-top: 8px"
              />
            </div>
          </div>

          <div>
            <label class="field-label">票头主标题</label>
            <input v-model="receiptTpl.header_title" class="input" />
          </div>
          <div>
            <label class="field-label">票头副标题</label>
            <input v-model="receiptTpl.sub_title" class="input" />
          </div>
          <div>
            <label class="field-label">票尾提示语</label>
            <input v-model="receiptTpl.footer_text" class="input" />
          </div>

          <div class="tpl-checks">
            <label><input v-model="receiptTpl.show_org_and_team" type="checkbox" /> 打印学校与队名</label>
            <label><input v-model="receiptTpl.show_first_blood" type="checkbox" /> 打印一血反白勋章</label>
            <label><input v-model="receiptTpl.show_qrcode" type="checkbox" /> 打印 XCPC1 二维码</label>
            <label><input v-model="receiptTpl.show_barcode" type="checkbox" /> 打印一维条形码</label>
          </div>

          <button type="submit" class="btn btn-primary">💾 保存模板并热推全部打印机</button>
        </form>
      </section>

      <section class="card">
        <div class="card-header">
          <h3 class="card-title">👁 实时热敏出纸仿真预览 ({{ receiptTpl.paper_width_mm }}mm)</h3>
        </div>
        <ReceiptPreview :template="receiptTpl" />
      </section>
    </div>

    <!-- 3. Staff Scan-to-Act Workbench -->
    <section class="card">
      <div class="card-header">
        <h3 class="card-title">🔫 赛务台扫码枪万能解析与快捷处置 (`/api/v1/staff/scan/resolve`)</h3>
      </div>
      <form class="scan-bar" @submit.prevent="resolveScan">
        <input
          v-model="scanCode"
          class="input mono"
          style="flex: 1"
          placeholder="扫入任意 XCPC1|BAL / PRT / SEAT / DEV / TEAM / AWD 二维码..."
        />
        <button type="submit" class="btn btn-primary">解析验签</button>
      </form>

      <div v-if="scanResolved" class="scan-res-panel">
        <pre class="mono scan-pre">{{ JSON.stringify(scanResolved, null, 2) }}</pre>
        <div class="scan-act-row">
          <input v-model="scanParamSeatId" class="input mono" style="width: 160px" placeholder="参数 seat_id (可选)" />
          <input v-model="scanParamTeamId" class="input mono" style="width: 160px" placeholder="参数 team_id (可选)" />
          <button
            v-for="act in scanResolved.available_actions || []"
            :key="act"
            class="btn btn-emerald btn-sm"
            @click="runScanAction(act)"
          >
            执行: {{ act }}
          </button>
        </div>
      </div>
    </section>

    <!-- 4. Balloons & Code Prints Tables -->
    <div class="grid-2">
      <section class="card">
        <div class="card-header">
          <h3 class="card-title">气球小票队列 ({{ balloons.length }})</h3>
          <a :href="balloonsExcelUrl" class="btn btn-ghost btn-sm" target="_blank">导出 Excel</a>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>题色</th>
                <th>机位与队伍</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="balloons.length === 0">
                <td colspan="4" style="text-align: center; padding: 20px; color: #64748b">暂无气球任务</td>
              </tr>
              <tr v-for="b in balloons.slice(0, 30)" :key="b.id">
                <td>
                  <BalloonBadge :label="b.problem_label" :rgb="b.rgb" size="sm" />
                </td>
                <td>
                  <div class="mono" style="font-weight: 700">{{ b.seat_code || b.team_id }}</div>
                  <div style="font-size: 11.5px; color: #64748b">{{ b.team_name }}</div>
                </td>
                <td>
                  <span class="badge" :class="b.status === 'DELIVERED' ? 'badge-emerald' : 'badge-amber'">
                    {{ b.status }}
                  </span>
                </td>
                <td>
                  <div style="display: flex; gap: 4px">
                    <button v-if="b.status === 'PENDING'" class="btn btn-ghost btn-sm" @click="markPrinted(b.id)">已打</button>
                    <button v-if="b.status !== 'DELIVERED'" class="btn btn-emerald btn-sm" @click="markDelivered(b.id)">送达</button>
                    <button class="btn btn-ghost btn-sm" @click="reprintTicket(b.id)">重打</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="card">
        <div class="card-header">
          <h3 class="card-title">选手代码打印任务 ({{ prints.length }})</h3>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>机位</th>
                <th>文件与页数</th>
                <th>状态</th>
                <th>PDF</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="prints.length === 0">
                <td colspan="4" style="text-align: center; padding: 20px; color: #64748b">暂无代码打印任务</td>
              </tr>
              <tr v-for="p in prints.slice(0, 30)" :key="p.id">
                <td class="mono"><strong>{{ p.seat_code }}</strong></td>
                <td class="mono">{{ p.filename }} ({{ p.page_count }}页)</td>
                <td><span class="badge badge-blue">{{ p.status }}</span></td>
                <td>
                  <a :href="p.pdf_url" target="_blank" class="btn btn-ghost btn-sm">查看 PDF</a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.logi-stack {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.mode-switch-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}

@media (max-width: 900px) {
  .mode-switch-grid {
    grid-template-columns: 1fr;
  }
}

.btn-pair {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.tpl-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.tpl-checks {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
}

.tpl-checks label {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}

.scan-bar {
  display: flex;
  gap: 10px;
}

.scan-res-panel {
  margin-top: 12px;
  background: #0f172a;
  padding: 14px;
  border-radius: 10px;
}

.scan-pre {
  color: #38bdf8;
  font-size: 12px;
  max-height: 180px;
  overflow: auto;
  margin: 0 0 10px;
}

.scan-act-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
</style>
