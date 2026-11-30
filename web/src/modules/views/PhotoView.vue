<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import type {
  PhotoChecklistItem,
  ResolverVisualMode,
  SeatItem,
} from '@xcpc/shared'
import { VISUAL_MODE_OPTIONS } from '@xcpc/shared'
import { apiFetch, getEffectiveStaffToken } from '@/shared/api'
import { appState, currentContest, loadContests, notify } from '@/shared/store'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'

const filterStatus = ref<'unshot' | 'all'>('unshot')
const searchText = ref('')
const checklist = ref<PhotoChecklistItem[]>([])
const allSeats = ref<SeatItem[]>([])
const loading = ref(false)
const uploading = ref(false)

// Upload form
const uploadForm = ref({
  seat_code: '',
  team_id: '',
  tag: '冲奖队伍实拍',
  photographer: appState.session?.display_name || '官方摄影组',
})
const scanBadgeCode = ref('')
const selectedFile = ref<File | null>(null)
const localPreviewUrl = ref('')

// Floorplan popup for photographer navigation
const locateTarget = ref<PhotoChecklistItem | null>(null)

const activeVisualMode = computed<ResolverVisualMode>(
  () => (currentContest.value?.resolver_visual_mode as ResolverVisualMode) || 'BADGE_AND_PHOTO'
)

const sortedChecklist = computed(() => {
  const q = searchText.value.trim().toLowerCase()
  return [...checklist.value]
    .sort((a, b) => {
      const ra = a.unfrozen_rank > 0 ? a.unfrozen_rank : 999999
      const rb = b.unfrozen_rank > 0 ? b.unfrozen_rank : 999999
      return ra - rb
    })
    .filter((item) => {
      if (filterStatus.value === 'unshot' && item.has_photo) return false
      if (!q) return true
      return `${item.seat_code} ${item.team_name} ${item.organization} ${item.room_name}`
        .toLowerCase()
        .includes(q)
    })
})

const shotStats = computed(() => {
  const total = checklist.value.length
  const done = checklist.value.filter((c) => c.has_photo).length
  return { total, done, unshot: total - done }
})

const locateRoomSeats = computed(() => {
  if (!locateTarget.value?.room_id) return []
  return allSeats.value.filter((s) => s.room_id === locateTarget.value?.room_id)
})

async function fetchChecklist() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  try {
    const [list, sList] = await Promise.all([
      apiFetch<PhotoChecklistItem[]>(`/api/v1/contests/${encodeURIComponent(cid)}/photos/checklist`),
      apiFetch<SeatItem[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats`),
    ])
    checklist.value = Array.isArray(list) ? list : []
    allSeats.value = Array.isArray(sList) ? sList : []
  } catch (err: any) {
    notify(`加载摄影核对清单失败: ${err.message}`, 'error')
  } finally {
    loading.value = false
  }
}

function pickRowForUpload(item: PhotoChecklistItem) {
  uploadForm.value.seat_code = item.seat_code
  uploadForm.value.team_id = item.team_id
  notify(`已选中 #${item.unfrozen_rank || '-'} ${item.team_name} (${item.seat_code})`, 'info')
}

async function resolveDeskQR() {
  const raw = scanBadgeCode.value.trim()
  if (!raw) return
  try {
    const res = await apiFetch<any>('/api/v1/staff/scan/resolve', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({ code: raw }),
    })
    const sc = res.entity?.seat_code || res.destination_navigation?.seat_code || ''
    const tid = res.entity?.team_id || res.destination_navigation?.team_id || ''
    if (sc) uploadForm.value.seat_code = sc
    if (tid) uploadForm.value.team_id = tid
    scanBadgeCode.value = ''
    notify(`桌签扫码绑定成功：机位 ${sc || tid}`, 'success')
  } catch (err: any) {
    notify(`桌签码解析失败: ${err.message}`, 'error')
  }
}

function onFileChange(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0] || null
  selectedFile.value = f
  if (localPreviewUrl.value) URL.revokeObjectURL(localPreviewUrl.value)
  localPreviewUrl.value = f ? URL.createObjectURL(f) : ''
}

async function submitPhotoUpload() {
  const cid = appState.currentContestId
  if (!cid) return
  if (!selectedFile.value) {
    notify('请先拍照或选择一张队伍现场照片', 'warn')
    return
  }
  if (!uploadForm.value.seat_code.trim() && !uploadForm.value.team_id.trim()) {
    notify('请填写机位号、扫桌签码或在左侧清单点选目标队伍', 'warn')
    return
  }
  uploading.value = true
  try {
    const fd = new FormData()
    fd.append('seat_code', uploadForm.value.seat_code.trim())
    fd.append('team_id', uploadForm.value.team_id.trim())
    fd.append('tag', uploadForm.value.tag)
    fd.append('photographer', uploadForm.value.photographer)
    fd.append('photo', selectedFile.value)

    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/photos`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: fd,
    })
    notify('现场实景照上传成功！已实时同步至滚榜与颁奖典礼视图', 'success')
    selectedFile.value = null
    if (localPreviewUrl.value) {
      URL.revokeObjectURL(localPreviewUrl.value)
      localPreviewUrl.value = ''
    }
    await fetchChecklist()
  } catch (err: any) {
    notify(`上传照片失败: ${err.message}`, 'error')
  } finally {
    uploading.value = false
  }
}

async function switchVisualMode(mode: ResolverVisualMode) {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/visual-mode`, {
      method: 'PUT',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({ resolver_visual_mode: mode }),
    })
    await loadContests()
    notify(`全场滚榜与颁奖大屏展示模式已热切换为：${mode}`, 'success')
  } catch (err: any) {
    notify(`切换展示模式失败: ${err.message}`, 'error')
  }
}

watch(
  () => appState.currentContestId,
  () => {
    void fetchChecklist()
  }
)

onMounted(() => {
  void fetchChecklist()
})
</script>

<template>
  <main class="container photo-page">
    <!-- Visual Mode Switcher Card -->
    <section class="card">
      <div class="card-header">
        <div>
          <span class="badge badge-purple">摄影中心与滚榜/颁奖视觉总控 (/photo)</span>
          <h1 class="card-title" style="font-size: 21px; margin-top: 6px">
            一键热切换闭幕式滚榜 & 颁奖典礼大屏视觉展示模式
          </h1>
        </div>
        <div class="shot-counter tabular">
          已拍 <strong>{{ shotStats.done }}</strong> / 共 {{ shotStats.total }} 队（待补拍
          <strong style="color: #dc2626">{{ shotStats.unshot }}</strong>）
        </div>
      </div>

      <div class="grid-4">
        <button
          v-for="opt in VISUAL_MODE_OPTIONS"
          :key="opt.mode"
          type="button"
          class="vmode-card"
          :class="{ active: activeVisualMode === opt.mode }"
          @click="switchVisualMode(opt.mode)"
        >
          <div class="vm-top">
            <strong>{{ opt.title }}</strong>
            <span v-if="activeVisualMode === opt.mode" class="badge badge-emerald">当前生效</span>
          </div>
          <p>{{ opt.desc }}</p>
        </button>
      </div>
    </section>

    <div class="photo-layout">
      <!-- Left: Unfrozen Top-Seed Priority Checklist -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">📸 封榜内部真实排名冲奖拍摄核对单</h2>
            <p class="card-subtitle">按内部未封榜真实排名排序，确保金牌/一等奖冲奖队伍 100% 拍齐现场照</p>
          </div>
          <div class="checklist-filters">
            <button
              class="btn btn-sm"
              :class="filterStatus === 'unshot' ? 'btn-primary' : 'btn-ghost'"
              @click="filterStatus = 'unshot'"
            >
              未拍摄 ({{ shotStats.unshot }})
            </button>
            <button
              class="btn btn-sm"
              :class="filterStatus === 'all' ? 'btn-primary' : 'btn-ghost'"
              @click="filterStatus = 'all'"
            >
              全部 ({{ shotStats.total }})
            </button>
            <button class="btn btn-sm btn-ghost" @click="fetchChecklist">
              {{ loading ? '...' : '刷新' }}
            </button>
          </div>
        </div>

        <input
          v-model="searchText"
          class="input"
          style="margin-bottom: 12px"
          placeholder="筛选机房 / 机位号 / 学校 / 队名..."
        />

        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>内部真排名</th>
                <th>机位与坐标</th>
                <th>学校与队名</th>
                <th>状态/缩略图</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="sortedChecklist.length === 0">
                <td colspan="5" style="text-align: center; padding: 28px; color: #64748b">
                  {{ filterStatus === 'unshot' ? '🎉 冲奖清单已全部拍摄完毕！可切至【全部】查看' : '暂无参赛队伍数据' }}
                </td>
              </tr>
              <tr v-for="item in sortedChecklist" :key="item.team_id">
                <td class="tabular">
                  <span
                    class="badge"
                    :class="
                      item.unfrozen_rank > 0 && item.unfrozen_rank <= 10
                        ? 'badge-amber'
                        : 'badge-slate'
                    "
                  >
                    #{{ item.unfrozen_rank || '—' }} ({{ item.solved_count }}题)
                  </span>
                </td>
                <td class="mono">
                  <div><strong>{{ item.seat_code || '未排座' }}</strong></div>
                  <div style="font-size: 11px; color: #64748b">
                    {{ item.room_name }} ({{ item.pos_x }},{{ item.pos_y }})
                  </div>
                </td>
                <td>
                  <div style="font-weight: 700">{{ item.team_name }}</div>
                  <div style="font-size: 12px; color: #64748b">{{ item.organization }}</div>
                </td>
                <td>
                  <img
                    v-if="item.photo_url"
                    :src="item.photo_url"
                    class="shot-thumb"
                    alt="已拍"
                  />
                  <span v-else class="badge badge-rose">待拍摄</span>
                </td>
                <td>
                  <div style="display: flex; gap: 6px">
                    <button class="btn btn-primary btn-sm" @click="pickRowForUpload(item)">
                      选定上传
                    </button>
                    <button
                      v-if="item.room_id"
                      class="btn btn-ghost btn-sm"
                      @click="locateTarget = item"
                    >
                      地图
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Right: Camera / File Upload Box -->
      <section class="card upload-card">
        <h2 class="card-title" style="margin-bottom: 12px">📷 扫桌签 / 按座位号一键传图</h2>

        <form class="qr-bind-row" @submit.prevent="resolveDeskQR">
          <input
            v-model="scanBadgeCode"
            class="input mono"
            placeholder="扫桌签 XCPC1 二维码自动填机位..."
          />
          <button type="submit" class="btn btn-dark btn-sm">解析</button>
        </form>

        <form class="upload-form" @submit.prevent="submitPhotoUpload">
          <div>
            <label class="field-label">目标座位号 (Seat Code)</label>
            <input v-model="uploadForm.seat_code" class="input mono" placeholder="如 302-008" />
          </div>
          <div>
            <label class="field-label">关联队伍编号 (Team ID，与座位号二选一即可)</label>
            <input v-model="uploadForm.team_id" class="input mono" placeholder="如 T001" />
          </div>
          <div>
            <label class="field-label">拍摄标签 / 摄影师署名</label>
            <input v-model="uploadForm.photographer" class="input" placeholder="官方摄影组" />
          </div>

          <div>
            <label class="field-label">调用相机拍照或选取本地高清照片</label>
            <input
              type="file"
              accept="image/*"
              capture="environment"
              class="input"
              @change="onFileChange"
            />
          </div>

          <div v-if="localPreviewUrl" class="preview-frame">
            <img :src="localPreviewUrl" alt="Preview" />
          </div>

          <button type="submit" class="btn btn-emerald btn-lg" :disabled="uploading">
            {{ uploading ? '正在上传并注入滚榜库...' : '⬆ 立即上传现场实景照' }}
          </button>
        </form>
      </section>
    </div>

    <!-- Seat Map Modal -->
    <div v-if="locateTarget" class="modal-backdrop" @click.self="locateTarget = null">
      <div class="modal-panel">
        <div class="card-header">
          <h3 class="card-title">
            拍摄机位导航 — #{{ locateTarget.unfrozen_rank }} {{ locateTarget.team_name }} ({{ locateTarget.seat_code }})
          </h3>
          <button class="btn btn-ghost btn-sm" @click="locateTarget = null">关闭</button>
        </div>
        <VectorFloorplan
          :room-name="locateTarget.room_name"
          :seats="locateRoomSeats"
          :highlight-seat-code="locateTarget.seat_code"
          :highlight-pos="{
            x: locateTarget.pos_x,
            y: locateTarget.pos_y,
            label: `${locateTarget.seat_code} ${locateTarget.team_name}`,
          }"
        />
      </div>
    </div>
  </main>
</template>

<style scoped>
.photo-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.shot-counter {
  background: var(--bg-subtle);
  border: 1px solid var(--border-light);
  padding: 8px 14px;
  border-radius: 10px;
  font-size: 13.5px;
}

.vmode-card {
  text-align: left;
  padding: 14px;
  border-radius: 12px;
  border: 2px solid var(--border-subtle);
  background: var(--bg-subtle);
  cursor: pointer;
  transition: all 0.15s;
}

.vmode-card.active {
  border-color: #2563eb;
  background: #eff6ff;
}

.vm-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
  margin-bottom: 6px;
  font-size: 13.5px;
}

.vmode-card p {
  margin: 0;
  font-size: 12px;
  color: var(--text-muted);
}

.photo-layout {
  display: grid;
  grid-template-columns: 1.7fr 1fr;
  gap: 18px;
  align-items: start;
}

@media (max-width: 980px) {
  .photo-layout {
    grid-template-columns: 1fr;
  }
}

.checklist-filters {
  display: flex;
  gap: 6px;
}

.shot-thumb {
  width: 64px;
  height: 42px;
  object-fit: cover;
  border-radius: 6px;
  border: 1px solid var(--border-light);
}

.qr-bind-row {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
}

.upload-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.preview-frame img {
  width: 100%;
  max-height: 220px;
  object-fit: cover;
  border-radius: 10px;
  border: 1px solid var(--border-light);
}
</style>
