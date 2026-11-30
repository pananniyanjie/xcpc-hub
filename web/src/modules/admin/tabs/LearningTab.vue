<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import type { LearningSample } from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import { appState, notify } from '@/shared/store'

const samples = ref<LearningSample[]>([])
const selectedIds = ref<string[]>([])
const categoryFilter = ref('')
const statusFilter = ref('')
const loading = ref(false)

const alertsExcelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'alerts') : '#'
)

const filteredSamples = computed(() => {
  return samples.value.filter((s) => {
    if (categoryFilter.value && s.category !== categoryFilter.value) return false
    if (statusFilter.value && s.tag_status !== statusFilter.value) return false
    return true
  })
})

const allChecked = computed(
  () =>
    filteredSamples.value.length > 0 &&
    filteredSamples.value.every((s) => selectedIds.value.includes(s.id))
)

function toggleSelectAll() {
  if (allChecked.value) {
    selectedIds.value = []
  } else {
    selectedIds.value = filteredSamples.value.map((s) => s.id)
  }
}

async function fetchSamples() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  try {
    const list = await apiFetch<LearningSample[]>(
      `/api/v1/contests/${encodeURIComponent(cid)}/learning/samples`,
      { tokenOverride: getEffectiveStaffToken() }
    )
    samples.value = Array.isArray(list) ? list : []
  } catch (err: any) {
    notify(`读取自学习样本失败: ${err.message}`, 'error')
  } finally {
    loading.value = false
  }
}

async function batchTag(action: 'IGNORE' | 'WATCH' | 'BLOCK') {
  const cid = appState.currentContestId
  if (!cid || selectedIds.value.length === 0) {
    notify('请先勾选需要标注的进程/文件/网站样本', 'warn')
    return
  }
  try {
    const res = await apiFetch<{ tagged: number; action: string }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/learning/tag`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify({
          room_id: '',
          sample_ids: selectedIds.value,
          action,
        }),
      }
    )
    notify(
      `已将 ${res.tagged} 项样本标注为 [${action}]，最新安全策略包已通过 WSS 实时热推生效！`,
      'success'
    )
    selectedIds.value = []
    await fetchSamples()
  } catch (err: any) {
    notify(`批量标注失败: ${err.message}`, 'error')
  }
}

async function seedDemoSamples() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/learning/samples`, {
      method: 'POST',
      body: JSON.stringify({
        room_id: 'room_302',
        items: [
          {
            category: 'PROCESS',
            fingerprint: 'code.exe',
            display_value: 'Visual Studio Code (Microsoft Corporation)',
            signer_or_parent: 'Microsoft Code Signing PCA',
            sha256: 'e3b0c44298fc1c14',
          },
          {
            category: 'PROCESS',
            fingerprint: 'sogoucloud.exe',
            display_value: '搜狗输入法云联想后台进程',
            signer_or_parent: 'Sogou Inc.',
            sha256: '9b82f104c11a8821',
          },
          {
            category: 'WEB',
            fingerprint: 'chatgpt.com',
            display_value: 'HTTPS SNI: chatgpt.com (AI 辅助问答域名)',
            signer_or_parent: 'chrome.exe',
            sha256: '',
          },
          {
            category: 'FILE',
            fingerprint: 'e:\\usb_templates\\fft_template.cpp',
            display_value: '外接存储可疑模板文件读取',
            signer_or_parent: 'explorer.exe',
            sha256: '4a7d1ed414474e40',
          },
        ],
      }),
    })
    notify('已模拟采集机房进程/网站/文件自学习基线样本', 'success')
    await fetchSamples()
  } catch (err: any) {
    notify(`模拟上报失败: ${err.message}`, 'error')
  }
}

watch(
  () => appState.currentContestId,
  () => {
    void fetchSamples()
  }
)

onMounted(() => {
  void fetchSamples()
})
</script>

<template>
  <section class="card">
    <div class="card-header">
      <div>
        <h2 class="card-title">🧠 考场环境自学习规则三态标注台 (`IGNORE` / `WATCH` / `BLOCK`)</h2>
        <p class="card-subtitle">
          考前输入超级密码开启机房基线自学习，汇总去重全部进程、文件与域名样本，一键三态标注并热推策略包
        </p>
      </div>
      <div style="display: flex; gap: 8px; flex-wrap: wrap">
        <button class="btn btn-ghost btn-sm" @click="seedDemoSamples">+ 模拟机房样本上报</button>
        <a :href="alertsExcelUrl" class="btn btn-emerald btn-sm" target="_blank">
          📊 导出监控审计表 (.xlsx)
        </a>
        <button class="btn btn-ghost btn-sm" @click="fetchSamples">
          {{ loading ? '加载中...' : '刷新样本' }}
        </button>
      </div>
    </div>

    <!-- Batch Tagging Action Bar -->
    <div class="tag-toolbar">
      <div class="filters">
        <select v-model="categoryFilter" class="select" style="width: 165px">
          <option value="">全部采集维度</option>
          <option value="PROCESS">系统进程 (PROCESS)</option>
          <option value="FILE">敏感文件 (FILE)</option>
          <option value="WEB">网络域名 (WEB)</option>
        </select>
        <select v-model="statusFilter" class="select" style="width: 165px">
          <option value="">全部标注状态</option>
          <option value="UNTAGGED">待标注 (UNTAGGED)</option>
          <option value="IGNORE">忽略白名单 (IGNORE)</option>
          <option value="WATCH">静默取证关注 (WATCH)</option>
          <option value="BLOCK">高危阻断黑名单 (BLOCK)</option>
        </select>
      </div>

      <div class="tag-actions">
        <span class="sel-count">已勾选 {{ selectedIds.length }} 项：</span>
        <button class="btn btn-ghost btn-sm" @click="batchTag('IGNORE')">
          ✓ 标记为忽略项 (IGNORE)
        </button>
        <button class="btn btn-amber btn-sm" @click="batchTag('WATCH')">
          👁 标记为关注项 (WATCH)
        </button>
        <button class="btn btn-rose btn-sm" @click="batchTag('BLOCK')">
          ⛔ 标记为黑名单项 (BLOCK)
        </button>
      </div>
    </div>

    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th style="width: 42px">
              <input type="checkbox" :checked="allChecked" @change="toggleSelectAll" />
            </th>
            <th>维度</th>
            <th>样本指纹 (Fingerprint)</th>
            <th>显示说明 / 签名者</th>
            <th>出现频次</th>
            <th>当前三态标签</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="filteredSamples.length === 0">
            <td colspan="6" style="text-align: center; padding: 28px; color: #64748b">
              暂无自学习采集样本（可点击右上角【模拟机房样本上报】体验三态标注与策略热推）
            </td>
          </tr>
          <tr v-for="smp in filteredSamples" :key="smp.id">
            <td>
              <input v-model="selectedIds" type="checkbox" :value="smp.id" />
            </td>
            <td><span class="badge badge-blue">{{ smp.category }}</span></td>
            <td class="mono"><strong>{{ smp.fingerprint }}</strong></td>
            <td>
              <div>{{ smp.display_value }}</div>
              <div style="font-size: 11px; color: #64748b">{{ smp.signer_or_parent }}</div>
            </td>
            <td class="tabular">{{ smp.hit_count }} 次 ({{ smp.device_count }} 机)</td>
            <td>
              <span
                class="badge"
                :class="
                  smp.tag_status === 'BLOCK'
                    ? 'badge-rose'
                    : smp.tag_status === 'WATCH'
                      ? 'badge-amber'
                      : smp.tag_status === 'IGNORE'
                        ? 'badge-emerald'
                        : 'badge-slate'
                "
              >
                {{ smp.tag_status }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.tag-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}

.filters,
.tag-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sel-count {
  font-size: 13px;
  font-weight: 700;
}
</style>
