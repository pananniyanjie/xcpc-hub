<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import type { RoomItem, SeatItem, VectorElement } from '@xcpc/shared'
import {
  apiFetch,
  buildExcelExportUrl,
  buildMaterialsPdfUrl,
  getEffectiveStaffToken,
} from '@/shared/api'
import { appState, notify } from '@/shared/store'
import VectorFloorplan from '@/shared/components/VectorFloorplan.vue'

// 1. Batch Vector Room Generator
const roomSpec = ref({
  room_id: 'room_302',
  room_name: '实训楼 302 机房',
  floor_z: 3,
  rows: 5,
  cols: 8,
  prefix: '302-',
  snake_order: true,
  ip_prefix: '192.168.32.',
  ip_start_host: 101,
  start_x: 95,
  start_y: 125,
  step_x: 110,
  step_y: 85,
})

// 2. Rooms & Vector Canvas Editor
const rooms = ref<RoomItem[]>([])
const selectedRoomId = ref('')
const editableElements = ref<VectorElement[]>([])
const editableSeats = ref<SeatItem[]>([])
const selectedSeatForEdit = ref<SeatItem | null>(null)
const dirtyCanvas = ref(false)

// 3. Batch Team Import & Inherit
const batchCsvText = ref(
  `T001,浙江工业大学,星辰大海,张老师,林一|王二|陈三,202401|202402|202403,0\nT002,杭州电子科技大学,AC自动机,李老师,赵四|孙五|周六,202411|202412|202413,1\nT003,浙江理工大学,二分查找人生,王老师,吴七|郑八|冯九,202421|202422|202423,0\nT004,浙江工业大学,动态规划大师,张老师,陈十|卫一|蒋二,202431|202432|202433,0`
)
const inheritFromCid = ref('')

// 4. Paper Materials Grid Spec
const stickerSpec = ref({
  cols: 2,
  rows: 5,
})

const currentRoom = computed(
  () => rooms.value.find((r) => r.id === selectedRoomId.value) || null
)

const teamsExcelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'teams') : '#'
)

function applyStickerPreset(c: number, r: number) {
  stickerSpec.value.cols = c
  stickerSpec.value.rows = r
}

function pdfUrl(kind: 'stickers' | 'passwords' | 'signin' | 'roster') {
  const cid = appState.currentContestId
  if (!cid) return '#'
  if (kind === 'stickers') {
    return buildMaterialsPdfUrl(cid, kind, {
      cols: stickerSpec.value.cols,
      rows: stickerSpec.value.rows,
    })
  }
  return buildMaterialsPdfUrl(cid, kind)
}

async function loadRoomsAndSeats() {
  try {
    const rList = await apiFetch<RoomItem[]>('/api/v1/rooms')
    rooms.value = Array.isArray(rList) ? rList : []
    if (!selectedRoomId.value && rooms.value.length > 0) {
      selectedRoomId.value = rooms.value[0].id
    }
    await loadSelectedRoomCanvas()
  } catch {
    // ignore
  }
}

async function loadSelectedRoomCanvas() {
  const rm = rooms.value.find((r) => r.id === selectedRoomId.value)
  editableElements.value = rm?.vector_elements
    ? JSON.parse(JSON.stringify(rm.vector_elements))
    : []
  dirtyCanvas.value = false
  selectedSeatForEdit.value = null

  const cid = appState.currentContestId
  if (!cid || !selectedRoomId.value) {
    editableSeats.value = []
    return
  }
  try {
    const sList = await apiFetch<SeatItem[]>(
      `/api/v1/contests/${encodeURIComponent(cid)}/seats?room_id=${encodeURIComponent(selectedRoomId.value)}`
    )
    editableSeats.value = Array.isArray(sList) ? sList : []
  } catch {
    editableSeats.value = []
  }
}

async function generateVectorRoom() {
  try {
    const res = await apiFetch<{ room_id: string; seats_generated: number }>(
      '/api/v1/rooms/vector-batch',
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify(roomSpec.value),
      }
    )
    selectedRoomId.value = res.room_id
    await loadRoomsAndSeats()
    notify(
      `机房 [${res.room_id}] 批量创建完成，共生成 ${res.seats_generated} 个${roomSpec.value.snake_order ? '蛇形' : '行列'}编号矢量机位！`,
      'success'
    )
  } catch (err: any) {
    notify(`生成矢量机房失败: ${err.message}`, 'error')
  }
}

function onDragSeatPos(payload: { seat_id: string; pos_x: number; pos_y: number }) {
  const target = editableSeats.value.find((s) => s.seat_id === payload.seat_id)
  if (target) {
    target.pos_x = payload.pos_x
    target.pos_y = payload.pos_y
    dirtyCanvas.value = true
  }
}

function onDragElementPos(payload: { index: number; x: number; y: number }) {
  const el = editableElements.value[payload.index]
  if (el) {
    el.x = payload.x
    el.y = payload.y
    dirtyCanvas.value = true
  }
}

function addArchElement(type: 'podium' | 'door') {
  editableElements.value.push({
    type,
    x: type === 'podium' ? 420 : 24,
    y: type === 'podium' ? 24 : 260,
    w: type === 'podium' ? 200 : 32,
    h: type === 'podium' ? 44 : 72,
    label: type === 'podium' ? '讲台 / 监考席' : '安全门入口',
  })
  dirtyCanvas.value = true
}

async function saveVectorLayout() {
  if (!selectedRoomId.value) return
  try {
    await apiFetch(`/api/v1/rooms/${encodeURIComponent(selectedRoomId.value)}/vector`, {
      method: 'PUT',
      tokenOverride: getEffectiveStaffToken(),
      body: JSON.stringify({
        vector_elements: editableElements.value,
        seats: editableSeats.value.map((s) => ({
          id: s.seat_id,
          seat_code: s.seat_code,
          pos_x: s.pos_x,
          pos_y: s.pos_y,
          status: s.status,
        })),
      }),
    })
    dirtyCanvas.value = false
    notify('机房矢量元素与机位坐标已持久化保存！', 'success')
    await loadRoomsAndSeats()
  } catch (err: any) {
    notify(`保存平面图失败: ${err.message}`, 'error')
  }
}

async function importBatchTeams() {
  const cid = appState.currentContestId
  if (!cid) {
    notify('请先在【总控驾驶舱】创建或选择一场比赛', 'warn')
    return
  }
  const lines = batchCsvText.value
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
  const teams = lines.map((line, i) => {
    const [id, org, name, coach, membersRaw, nosRaw, girlFlag] = line.split(',').map((s) => s.trim())
    return {
      id: id || `T${String(i + 1).padStart(3, '0')}`,
      organization_name: org || '参赛院校',
      name: name || `参赛队_${i + 1}`,
      coach_name: coach || '',
      members: membersRaw ? membersRaw.split('|') : [],
      student_nos: nosRaw ? nosRaw.split('|') : [],
      is_girl_team: girlFlag === '1' || girlFlag === 'true',
      is_star: false,
      is_freshman: false,
    }
  })

  try {
    const res = await apiFetch<{ imported: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/teams/batch`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify({ teams }),
      }
    )
    notify(`批量导入成功！共写入 ${res.imported} 支参赛队伍及赛场账号口令`, 'success')
    await loadSelectedRoomCanvas()
  } catch (err: any) {
    notify(`批量导队失败: ${err.message}`, 'error')
  }
}

async function autoAssignSeats() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    const res = await apiFetch<{ assigned: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/seats/auto-assign`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
      }
    )
    notify(`同校曼哈顿距离最大化防作弊排座完成！本次新分配 ${res.assigned} 支队伍`, 'success')
    await loadSelectedRoomCanvas()
  } catch (err: any) {
    notify(`自动排座失败: ${err.message}`, 'error')
  }
}

async function inheritWarmupSeats() {
  const cid = appState.currentContestId
  if (!cid || !inheritFromCid.value.trim()) {
    notify('请输入要继承的热身赛 Contest ID', 'warn')
    return
  }
  try {
    const res = await apiFetch<{ inherited_seats: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/inherit`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify({ from_contest_id: inheritFromCid.value.trim() }),
      }
    )
    notify(`已从热身赛无损继承队伍、排座与设备绑定 (${res.inherited_seats} 个座位)！`, 'success')
    await loadSelectedRoomCanvas()
  } catch (err: any) {
    notify(`热身赛继承失败: ${err.message}`, 'error')
  }
}

watch([() => appState.currentContestId, selectedRoomId], () => {
  void loadSelectedRoomCanvas()
})

onMounted(() => {
  void loadRoomsAndSeats()
})
</script>

<template>
  <div class="rm-stack">
    <!-- 1. Paper Materials PDF Center + Batch Team Import -->
    <div class="grid-2">
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">📥 批量导入参赛队伍 & 热身赛一键继承</h2>
            <p class="card-subtitle">自动生成赛场账号密码条与高校校徽映射</p>
          </div>
          <a :href="teamsExcelUrl" class="btn btn-emerald btn-sm" target="_blank">
            📊 导出排座名单 (.xlsx)
          </a>
        </div>

        <label class="field-label">
          CSV 批量行（格式：`队伍ID,学校,队名,教练,队员1|队员2|队员3,学号1|学号2|学号3,是否女队1/0`）
        </label>
        <textarea v-model="batchCsvText" rows="5" class="textarea mono" style="font-size: 12px"></textarea>

        <div class="action-strip">
          <button class="btn btn-primary" @click="importBatchTeams">批量导入队伍</button>
          <button class="btn btn-emerald" @click="autoAssignSeats">
            🛡 一键同校隔位防作弊排座
          </button>
        </div>

        <div class="inherit-bar">
          <input
            v-model="inheritFromCid"
            class="input mono"
            placeholder="输入热身赛 ID (如 warmup2026) 一键继承排座与账号..."
          />
          <button class="btn btn-ghost btn-sm" @click="inheritWarmupSeats">一键继承热身赛</button>
        </div>
      </section>

      <!-- Paper Materials PDF Center -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">🖨 考前纸质物料 PDF 一键排版生成中心</h2>
            <p class="card-subtitle">内置矢量 `XCPC1` 防伪二维码，支持不干胶模切规格自定义</p>
          </div>
        </div>

        <div class="sticker-config-box">
          <div class="field-label">A4 不干胶带码桌签排版规格（列 × 行）</div>
          <div class="sticker-row">
            <button
              type="button"
              class="btn btn-sm"
              :class="stickerSpec.cols === 2 && stickerSpec.rows === 5 ? 'btn-primary' : 'btn-ghost'"
              @click="applyStickerPreset(2, 5)"
            >
              2 × 5 (10贴/页 大字桌签)
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="stickerSpec.cols === 3 && stickerSpec.rows === 7 ? 'btn-primary' : 'btn-ghost'"
              @click="applyStickerPreset(3, 7)"
            >
              3 × 7 (21贴/页 标准贴纸)
            </button>
            <input v-model.number="stickerSpec.cols" type="number" min="1" max="5" class="input" style="width: 68px" />
            <span>×</span>
            <input v-model.number="stickerSpec.rows" type="number" min="1" max="12" class="input" style="width: 68px" />
          </div>
        </div>

        <div class="pdf-grid">
          <a :href="pdfUrl('stickers')" target="_blank" class="pdf-dl-card">
            <strong>🏷 A4 不干胶带码桌签 PDF</strong>
            <span>{{ stickerSpec.cols }}×{{ stickerSpec.rows }} 模切排版 + 桌签扫码导航码</span>
          </a>
          <a :href="pdfUrl('passwords')" target="_blank" class="pdf-dl-card">
            <strong>🔐 参赛队伍密封密码条 PDF</strong>
            <span>机位号 + 赛场账号口令 + 裁切虚线</span>
          </a>
          <a :href="pdfUrl('roster')" target="_blank" class="pdf-dl-card">
            <strong>📋 机房门口张贴编排名单 PDF</strong>
            <span>按机房与座位排序的张贴指引单</span>
          </a>
          <a :href="pdfUrl('signin')" target="_blank" class="pdf-dl-card">
            <strong>✍ 检录处应急纸质签到表 PDF</strong>
            <span>含队员核对与手写签名栏</span>
          </a>
        </div>
      </section>
    </div>

    <!-- 2. Vector Floorplan Batch Builder & Interactive Drag-and-Drop SVG Editor -->
    <section class="card">
      <div class="card-header">
        <div>
          <h2 class="card-title">📐 SVG 矢量机房平面图批量生成与拖拽编辑器</h2>
          <p class="card-subtitle">
            支持行列 / 蛇形连续编号与机位 IP 自动段映射；在下方画布可直接拖拽机位、讲台与出入口调整物理布局！
          </p>
        </div>
        <div style="display: flex; gap: 8px">
          <button class="btn btn-ghost btn-sm" @click="addArchElement('podium')">+ 添加讲台</button>
          <button class="btn btn-ghost btn-sm" @click="addArchElement('door')">+ 添加门入口</button>
          <button
            class="btn btn-primary btn-sm"
            :disabled="!selectedRoomId"
            @click="saveVectorLayout"
          >
            💾 保存矢量画布坐标 {{ dirtyCanvas ? '(*已修改)' : '' }}
          </button>
        </div>
      </div>

      <!-- Batch Generator Form -->
      <form class="batch-room-bar" @submit.prevent="generateVectorRoom">
        <div>
          <label class="field-label">机房 ID</label>
          <input v-model="roomSpec.room_id" class="input mono" required />
        </div>
        <div>
          <label class="field-label">机房显示名称</label>
          <input v-model="roomSpec.room_name" class="input" required />
        </div>
        <div>
          <label class="field-label">排数 (Rows)</label>
          <input v-model.number="roomSpec.rows" type="number" min="1" max="20" class="input" />
        </div>
        <div>
          <label class="field-label">列数 (Cols)</label>
          <input v-model.number="roomSpec.cols" type="number" min="1" max="20" class="input" />
        </div>
        <div>
          <label class="field-label">座位号前缀</label>
          <input v-model="roomSpec.prefix" class="input mono" placeholder="302-" />
        </div>
        <div>
          <label class="field-label">机位 IP 前缀</label>
          <input v-model="roomSpec.ip_prefix" class="input mono" placeholder="192.168.32." />
        </div>
        <label class="snake-toggle">
          <input v-model="roomSpec.snake_order" type="checkbox" />
          <span>🐍 蛇形连续编号</span>
        </label>
        <button type="submit" class="btn btn-primary">⚡ 一键生成网格座位</button>
      </form>

      <!-- Room Selector + Selected Seat Inspector -->
      <div class="canvas-bar">
        <div style="display: flex; align-items: center; gap: 10px">
          <span class="field-label" style="margin: 0">当前编辑机房：</span>
          <select v-model="selectedRoomId" class="select" style="width: 230px">
            <option value="">请先生成或选择机房...</option>
            <option v-for="r in rooms" :key="r.id" :value="r.id">
              {{ r.name }} ({{ r.id }})
            </option>
          </select>
        </div>

        <div v-if="selectedSeatForEdit" class="seat-inline-edit">
          <span class="mono">选中机位:</span>
          <input
            v-model="selectedSeatForEdit.seat_code"
            class="input mono"
            style="width: 105px"
            @input="dirtyCanvas = true"
          />
          <select
            v-model="selectedSeatForEdit.status"
            class="select"
            style="width: 135px"
            @change="dirtyCanvas = true"
          >
            <option value="normal">正常比赛机 (normal)</option>
            <option value="spare">现场热备机 (spare)</option>
            <option value="broken">故障停用 (broken)</option>
          </select>
          <span class="mono" style="font-size: 12px; color: #64748b">
            ({{ selectedSeatForEdit.pos_x }}, {{ selectedSeatForEdit.pos_y }})
          </span>
        </div>
      </div>

      <VectorFloorplan
        v-if="selectedRoomId"
        :room-name="currentRoom?.name || selectedRoomId"
        :width-px="currentRoom?.width_px || 1060"
        :height-px="currentRoom?.height_px || 680"
        :vector-elements="editableElements"
        :seats="editableSeats"
        :highlight-seat-code="selectedSeatForEdit?.seat_code || ''"
        mode="editor"
        editable
        @select-seat="(s) => (selectedSeatForEdit = s)"
        @update-seat-pos="onDragSeatPos"
        @update-element-pos="onDragElementPos"
      />
    </section>
  </div>
</template>

<style scoped>
.rm-stack {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.action-strip {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 10px;
}

.inherit-bar {
  display: flex;
  gap: 8px;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--border-light);
}

.sticker-config-box {
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
  padding: 12px;
  border-radius: 10px;
  margin-bottom: 14px;
}

.sticker-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.pdf-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.pdf-dl-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 13px 14px;
  border-radius: 10px;
  border: 1px solid var(--border-light);
  background: #f8fafc;
  color: var(--text-main);
  transition: all 0.15s;
}

.pdf-dl-card:hover {
  border-color: var(--primary);
  background: #eff6ff;
}

.pdf-dl-card span {
  font-size: 11.5px;
  color: var(--text-muted);
}

.batch-room-bar {
  display: grid;
  grid-template-columns: repeat(8, minmax(0, 1fr));
  gap: 10px;
  align-items: end;
  padding: 14px;
  background: var(--bg-subtle);
  border-radius: 10px;
  border: 1px solid var(--border-subtle);
  margin-bottom: 14px;
}

@media (max-width: 1150px) {
  .batch-room-bar {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.snake-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 700;
  padding-bottom: 8px;
  cursor: pointer;
}

.canvas-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.seat-inline-edit {
  display: flex;
  align-items: center;
  gap: 8px;
  background: #fffbeb;
  border: 1px solid #fcd34d;
  padding: 5px 10px;
  border-radius: 8px;
}
</style>
