<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import type { BalloonTask, SeatItem, SeatLocateResult } from '@xcpc/shared'
import { EIGHT_WAY_BLACK_OUTLINE } from '@xcpc/shared'
import { apiFetch, getEffectiveStaffToken } from '@/shared/api'
import { appState, notify } from '@/shared/store'
import BalloonBadge from '@/shared/components/BalloonBadge.vue'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'

const roomFilter = ref('')
const riderName = ref('rider_01')
const scanInput = ref('')
const tasks = ref<BalloonTask[]>([])
const allSeats = ref<SeatItem[]>([])
const loading = ref(false)

// Scanned / Navigated modal state
const navModalOpen = ref(false)
const resolvedInfo = ref<{
  code: string
  parsed: any
  entity: any
  destination: SeatLocateResult | null
  available_actions: string[]
} | null>(null)
const navRoomSeats = ref<SeatItem[]>([])

// Hot-Swap modal state
const swapModalOpen = ref(false)
const swapForm = ref({
  team_id: '',
  new_seat_id: '',
  new_device_id: '',
})

let pollTimer: number | null = null

const pendingTasks = computed(() =>
  tasks.value.filter((t) => t.status !== 'DELIVERED')
)

const deliveredCount = computed(
  () => tasks.value.filter((t) => t.status === 'DELIVERED').length
)

const roomsAvailable = computed(() => {
  const map = new Map<string, string>()
  for (const t of tasks.value) {
    if (t.room_id) map.set(t.room_id, t.room_name || t.room_id)
  }
  for (const s of allSeats.value) {
    if (s.room_id) map.set(s.room_id, s.room_name || s.room_id)
  }
  return Array.from(map.entries()).map(([id, name]) => ({ id, name }))
})

/**
 * 顶部 8 向黑边高对比“计球器”：按题目颜色聚合全部待派送气球数量
 */
const colorCounter = computed(() => {
  const agg = new Map<
    string,
    { label: string; rgb: string; colorName: string; count: number }
  >()
  for (const t of pendingTasks.value) {
    const key = t.problem_label || t.problem_id
    const prev = agg.get(key)
    if (prev) {
      prev.count++
    } else {
      agg.set(key, {
        label: key,
        rgb: t.rgb || '#3B82F6',
        colorName: t.color_name || '',
        count: 1,
      })
    }
  }
  return Array.from(agg.values()).sort((a, b) => a.label.localeCompare(b.label))
})

const spareOrFreeSeats = computed(() =>
  allSeats.value.filter((s) => s.status === 'spare' || !s.team_id)
)

async function fetchBalloonsAndSeats() {
  const cid = appState.currentContestId
  if (!cid) return
  loading.value = true
  try {
    const [bList, sList] = await Promise.all([
      apiFetch<BalloonTask[]>(
        `/api/v1/contests/${encodeURIComponent(cid)}/balloons?room_id=${encodeURIComponent(roomFilter.value)}`
      ),
      apiFetch<SeatItem[]>(`/api/v1/contests/${encodeURIComponent(cid)}/seats`),
    ])
    tasks.value = Array.isArray(bList) ? bList : []
    allSeats.value = Array.isArray(sList) ? sList : []
  } catch {
    // ignore transient network errors
  } finally {
    loading.value = false
  }
}

async function resolveScanCode(codeOverride?: string) {
  const raw = (codeOverride ?? scanInput.value).trim()
  if (!raw) {
    notify('请扫描或输入 XCPC1 小票码 / 屏幕码 / 桌签码', 'warn')
    return
  }
  try {
    const res = await apiFetch<{
      parsed: any
      entity: any
      destination_navigation: SeatLocateResult | null
      available_actions: string[]
    }>('/api/v1/staff/scan/resolve', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({ code: raw }),
    })

    const dest = res.destination_navigation
    resolvedInfo.value = {
      code: raw,
      parsed: res.parsed,
      entity: res.entity,
      destination: dest,
      available_actions: res.available_actions || [],
    }
    if (dest?.room_id && appState.currentContestId) {
      navRoomSeats.value = allSeats.value.filter((s) => s.room_id === dest.room_id)
    } else {
      navRoomSeats.value = []
    }
    navModalOpen.value = true
    scanInput.value = ''
  } catch (err: any) {
    notify(`扫码解析失败: ${err.message}`, 'error')
  }
}

async function markDelivered(taskId: string) {
  try {
    await apiFetch(`/api/v1/balloons/${encodeURIComponent(taskId)}/delivered`, {
      method: 'POST',
      body: JSON.stringify({ rider_id: riderName.value }),
    })
    notify('已核销气球送达！', 'success')
    navModalOpen.value = false
    await fetchBalloonsAndSeats()
  } catch (err: any) {
    notify(`核销失败: ${err.message}`, 'error')
  }
}

async function reprintBalloon(taskId: string) {
  try {
    await apiFetch(`/api/v1/balloons/${encodeURIComponent(taskId)}/reprint`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
    })
    notify('已向对应机房热敏打印机下发重打指令！', 'success')
    await fetchBalloonsAndSeats()
  } catch (err: any) {
    notify(`重打失败: ${err.message}`, 'error')
  }
}

function openHotSwapFor(teamId = '') {
  swapForm.value.team_id = teamId
  if (!swapForm.value.new_seat_id && spareOrFreeSeats.value.length > 0) {
    swapForm.value.new_seat_id = spareOrFreeSeats.value[0].seat_id
  }
  swapModalOpen.value = true
}

async function executeHotSwap() {
  const cid = appState.currentContestId
  if (!cid || !swapForm.value.team_id || !swapForm.value.new_seat_id) {
    notify('请选择需要迁移的队伍与目标备用机位', 'warn')
    return
  }
  try {
    await apiFetch(`/api/v1/contests/${encodeURIComponent(cid)}/seats/hot-swap`, {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify(swapForm.value),
    })
    notify('1秒故障机热换座完成！气球/打印单与全屏地图已同步重路由', 'success')
    swapModalOpen.value = false
    navModalOpen.value = false
    await fetchBalloonsAndSeats()
  } catch (err: any) {
    notify(`热换座失败: ${err.message}`, 'error')
  }
}

async function executeScanAction(action: string) {
  if (!resolvedInfo.value) return
  if (action === 'hot_swap_here') {
    const tid = resolvedInfo.value.entity?.team_id || resolvedInfo.value.destination?.team_id || ''
    if (resolvedInfo.value.entity?.seat_id) {
      swapForm.value.new_seat_id = resolvedInfo.value.entity.seat_id
    }
    openHotSwapFor(tid)
    return
  }
  try {
    await apiFetch('/api/v1/staff/scan/action', {
      method: 'POST',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        code: resolvedInfo.value.code,
        action,
        params: { rider_id: riderName.value },
      }),
    })
    notify(`扫码动作 [${action}] 执行成功`, 'success')
    navModalOpen.value = false
    await fetchBalloonsAndSeats()
  } catch (err: any) {
    notify(`动作执行失败: ${err.message}`, 'error')
  }
}

watch([() => appState.currentContestId, roomFilter], () => {
  void fetchBalloonsAndSeats()
})

onMounted(() => {
  void fetchBalloonsAndSeats()
  pollTimer = window.setInterval(() => {
    void fetchBalloonsAndSeats()
  }, 5000)
})

onUnmounted(() => {
  if (pollTimer !== null) clearInterval(pollTimer)
})
</script>

<template>
  <main class="container rider-page">
    <!-- Top 8-Way Black-Outlined High-Contrast Balloon Counter ("计球器") -->
    <section class="counter-board card-dark">
      <div class="counter-head">
        <div>
          <span class="badge badge-amber">志愿者充气分球台 · 8向黑边高对比计球器</span>
          <h1>实时待送气球颜色聚合牌</h1>
        </div>
        <div class="counter-summary tabular">
          <div class="cs-pill pending">待派送: <strong>{{ pendingTasks.length }}</strong></div>
          <div class="cs-pill done">已送达: <strong>{{ deliveredCount }}</strong></div>
        </div>
      </div>

      <div v-if="colorCounter.length > 0" class="balloon-counter-grid">
        <div
          v-for="item in colorCounter"
          :key="item.label"
          class="counter-tile"
          :style="{ backgroundColor: item.rgb }"
        >
          <div class="ct-label" :style="{ textShadow: EIGHT_WAY_BLACK_OUTLINE }">
            {{ item.label }} 题 · {{ item.colorName || '气球' }}
          </div>
          <div class="ct-num tabular" :style="{ textShadow: EIGHT_WAY_BLACK_OUTLINE }">
            {{ item.count }}
          </div>
        </div>
      </div>
      <div v-else class="counter-empty">
        🎉 当前机房全部气球均已派送完毕！等待新 AC 提交自动出票...
      </div>
    </section>

    <!-- Scanner Bar + Quick Hot-Swap -->
    <section class="card scanner-card">
      <form class="scanner-form" @submit.prevent="resolveScanCode()">
        <input
          v-model="scanInput"
          class="input mono scanner-input"
          placeholder="扫码枪直扫或粘贴 XCPC1|BAL / PRT / DEV / SEAT 二维码，回车即弹出机房平面图闪烁定位..."
          autofocus
        />
        <button type="submit" class="btn btn-primary btn-lg">扫码寻座 & 核销</button>
        <button type="button" class="btn btn-amber btn-lg" @click="openHotSwapFor('')">
          ⚡ 故障机一键热换座
        </button>
      </form>

      <div class="filter-strip">
        <div class="filter-left">
          <select v-model="roomFilter" class="select" style="width: 200px">
            <option value="">全部赛场机房</option>
            <option v-for="r in roomsAvailable" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
          <input
            v-model="riderName"
            class="input"
            style="width: 150px"
            placeholder="骑手编号"
            title="当前派送员标识"
          />
        </div>
        <button class="btn btn-ghost btn-sm" @click="fetchBalloonsAndSeats">
          {{ loading ? '同步中...' : '刷新任务队列' }}
        </button>
      </div>
    </section>

    <!-- Pending Delivery Cards -->
    <section class="card">
      <div class="card-header">
        <h2 class="card-title">🎈 待送气球任务列表 ({{ pendingTasks.length }})</h2>
        <span class="card-subtitle">点击任意任务【扫码定位】即可弹出该机房矢量地图闪烁指引路线</span>
      </div>

      <div v-if="pendingTasks.length === 0" class="empty-tasks">
        暂无待派送气球任务
      </div>

      <div v-else class="task-list">
        <div
          v-for="t in pendingTasks"
          :key="t.id"
          class="task-row"
          :class="{ 'fb-row': t.is_first_blood }"
        >
          <div class="tr-left">
            <BalloonBadge :label="t.problem_label" :rgb="t.rgb" :color-name="t.color_name" size="lg" />
            <div class="tr-seat-block">
              <div class="tr-seat mono">
                {{ t.seat_code || '未排座' }}
                <span v-if="t.is_first_blood" class="fb-chip">★ FIRST BLOOD 首杀</span>
              </div>
              <div class="tr-sub">
                {{ t.room_name || '默认机房' }} · {{ t.team_name || t.team_id }}
                <span v-if="t.organization">({{ t.organization }})</span>
              </div>
            </div>
          </div>

          <div class="tr-right">
            <span class="badge" :class="t.status === 'PRINTED' ? 'badge-blue' : 'badge-amber'">
              {{ t.status }}
            </span>
            <button
              v-if="t.scan_code"
              class="btn btn-ghost btn-sm"
              @click="resolveScanCode(t.scan_code)"
            >
              🗺 矢量图闪烁寻座
            </button>
            <button class="btn btn-emerald btn-sm" @click="markDelivered(t.id)">
              ✓ 一键送达核销
            </button>
            <button class="btn btn-ghost btn-sm" @click="reprintBalloon(t.id)">
              🖨 重打小票
            </button>
            <button class="btn btn-amber btn-sm" @click="openHotSwapFor(t.team_id)">
              换座
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- Scanned XCPC1 Floorplan Popup Modal -->
    <div v-if="navModalOpen && resolvedInfo" class="modal-backdrop" @click.self="navModalOpen = false">
      <div class="modal-panel">
        <div class="card-header">
          <div>
            <span class="badge badge-amber">XCPC1 扫码导航与快捷处置</span>
            <h3 class="card-title" style="margin-top: 4px">
              类型: {{ resolvedInfo.parsed?.Type || resolvedInfo.parsed?.type }} · 目的地:
              {{ resolvedInfo.destination?.room_name || '' }}
              {{ resolvedInfo.destination?.seat_code || resolvedInfo.entity?.seat_code || '' }}
            </h3>
          </div>
          <button class="btn btn-ghost btn-sm" @click="navModalOpen = false">关闭</button>
        </div>

        <VectorFloorplan
          v-if="resolvedInfo.destination"
          :room-name="resolvedInfo.destination.room_name || '目的地机房'"
          :width-px="resolvedInfo.destination.room_width || 1060"
          :height-px="resolvedInfo.destination.room_height || 680"
          :vector-elements="resolvedInfo.destination.vector_elements || []"
          :seats="navRoomSeats"
          :highlight-seat-code="resolvedInfo.destination.seat_code"
          :highlight-pos="{
            x: resolvedInfo.destination.pos_x,
            y: resolvedInfo.destination.pos_y,
            label: `${resolvedInfo.destination.seat_code} ${resolvedInfo.destination.team_name}`,
          }"
        />

        <div class="modal-action-bar">
          <template v-if="resolvedInfo.entity?.id && resolvedInfo.available_actions.includes('mark_delivered')">
            <button class="btn btn-emerald btn-lg" @click="markDelivered(resolvedInfo.entity.id)">
              ✓ 确认气球已送达机位
            </button>
            <button class="btn btn-ghost btn-lg" @click="reprintBalloon(resolvedInfo.entity.id)">
              🖨 卡纸重打小票
            </button>
          </template>
          <button
            v-for="act in resolvedInfo.available_actions.filter(a => a !== 'mark_delivered' && a !== 'reprint_balloon')"
            :key="act"
            class="btn btn-primary"
            @click="executeScanAction(act)"
          >
            执行: {{ act }}
          </button>
          <button
            class="btn btn-amber"
            @click="openHotSwapFor(resolvedInfo.entity?.team_id || resolvedInfo.destination?.team_id || '')"
          >
            ⚡ 故障机一键热换座
          </button>
        </div>
      </div>
    </div>

    <!-- Hot-Swap Seat Modal -->
    <div v-if="swapModalOpen" class="modal-backdrop" @click.self="swapModalOpen = false">
      <div class="modal-panel" style="max-width: 520px">
        <div class="card-header">
          <h3 class="card-title">⚡ 赛中故障机 1 秒无感热换座</h3>
          <button class="btn btn-ghost btn-sm" @click="swapModalOpen = false">取消</button>
        </div>
        <p class="card-subtitle" style="margin-bottom: 14px">
          热换座将原子更新排座表、锁定旧故障机、接管新备用机，并将未送达气球与待打印代码自动重路由至新机位。
        </p>

        <div class="swap-fields">
          <div>
            <label class="field-label">需换座的参赛队伍 (Team ID)</label>
            <select v-model="swapForm.team_id" class="select">
              <option value="">请选择参赛队伍...</option>
              <option
                v-for="s in allSeats.filter((x) => x.team_id)"
                :key="s.team_id"
                :value="s.team_id"
              >
                [{{ s.seat_code }}] {{ s.team_name }} ({{ s.team_id }})
              </option>
            </select>
          </div>
          <div>
            <label class="field-label">目标空闲 / 热备机位 (New Seat)</label>
            <select v-model="swapForm.new_seat_id" class="select">
              <option value="">请选择目标备用机位...</option>
              <option v-for="s in spareOrFreeSeats" :key="s.seat_id" :value="s.seat_id">
                {{ s.room_name }} · {{ s.seat_code }} ({{ s.status }})
              </option>
            </select>
          </div>
          <div>
            <label class="field-label">绑定备用客户机 Client ID (选填)</label>
            <input v-model="swapForm.new_device_id" class="input mono" placeholder="如 exam_spare_01" />
          </div>
          <button class="btn btn-amber btn-lg" @click="executeHotSwap">立即执行原子热换座</button>
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.rider-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.counter-board {
  background: linear-gradient(135deg, #0f172a 0%, #1e293b 100%);
  padding: 22px 24px;
}

.counter-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.counter-head h1 {
  margin: 6px 0 0;
  font-size: 22px;
}

.counter-summary {
  display: flex;
  gap: 10px;
}

.cs-pill {
  padding: 8px 14px;
  border-radius: 10px;
  font-size: 14px;
}

.cs-pill.pending {
  background: rgba(245, 158, 11, 0.2);
  border: 1px solid #f59e0b;
  color: #fde68a;
}

.cs-pill.done {
  background: rgba(16, 185, 129, 0.2);
  border: 1px solid #10b981;
  color: #a7f3d0;
}

.balloon-counter-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(135px, 1fr));
  gap: 12px;
}

.counter-tile {
  border: 3px solid #000000;
  border-radius: 14px;
  padding: 12px 14px;
  text-align: center;
  color: #ffffff;
  box-shadow: inset 0 2px 4px rgba(255, 255, 255, 0.35), 0 4px 10px rgba(0, 0, 0, 0.35);
}

.ct-label {
  font-size: 14px;
  font-weight: 900;
}

.ct-num {
  font-size: 34px;
  font-weight: 900;
  line-height: 1.1;
  margin-top: 4px;
}

.counter-empty {
  background: rgba(15, 23, 42, 0.55);
  border: 1px dashed #475569;
  padding: 18px;
  border-radius: 10px;
  text-align: center;
  color: #cbd5e1;
}

.scanner-form {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}

.scanner-input {
  flex: 1;
  min-width: 240px;
  font-size: 15px;
}

.filter-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 12px;
  flex-wrap: wrap;
}

.filter-left {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}

.task-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.task-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 13px 16px;
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  background: var(--bg-subtle);
  flex-wrap: wrap;
}

.task-row.fb-row {
  border-color: #f59e0b;
  background: #fffbeb;
}

.tr-left {
  display: flex;
  align-items: center;
  gap: 14px;
}

.tr-seat {
  font-size: 18px;
  font-weight: 900;
  display: flex;
  align-items: center;
  gap: 8px;
}

.fb-chip {
  font-size: 11px;
  background: #111827;
  color: #fde047;
  padding: 2px 8px;
  border-radius: 999px;
}

.tr-sub {
  font-size: 13px;
  color: var(--text-secondary);
}

.tr-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.empty-tasks {
  padding: 28px;
  text-align: center;
  color: var(--text-muted);
}

.modal-action-bar {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 16px;
}

.swap-fields {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
</style>
