<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NInput, NInputNumber, NSelect } from 'naive-ui'
import { Undo2, Redo2, Hash, CheckSquare, Save } from 'lucide-vue-next'
import { SEAT_STATUS_LABELS } from '@/app/i18n/enums'

export interface FloorSeatCell {
  id: string
  code: string
  row: number
  col: number
  status: 'normal' | 'spare' | 'broken' | 'disabled'
  boundIP?: string
  x?: number
  y?: number
}

const props = defineProps<{
  modelValue: FloorSeatCell[]
  rows: number
  cols: number
  roomPrefix?: string
  saving?: boolean
  readOnly?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: FloorSeatCell[]): void
  (e: 'update:rows', v: number): void
  (e: 'update:cols', v: number): void
  (e: 'save'): void
}>()

const selectedIds = ref<string[]>([])
const undoStack = ref<string[]>([])
const redoStack = ref<string[]>([])

// Batch numbering options (Doc 05 §11 & F-RM-02)
const editable = computed(() => !props.readOnly && !props.saving)
const numPrefix = ref(props.roomPrefix ?? 'A-')
const numStart = ref(1)
const numOrder = ref<'snake' | 'row' | 'col'>('snake')
const skipNumbersText = ref('')

function snapshot() {
  return JSON.stringify({ cells: props.modelValue, rows: props.rows, cols: props.cols })
}

function restore(value: string) {
  const state = JSON.parse(value)
  emit('update:rows', state.rows)
  emit('update:cols', state.cols)
  emit('update:modelValue', state.cells)
}

function pushHistory() {
  undoStack.value.push(snapshot())
  if (undoStack.value.length > 40) undoStack.value.shift()
  redoStack.value = []
}

function undo() {
  if (!editable.value || !undoStack.value.length) return
  redoStack.value.push(snapshot())
  restore(undoStack.value.pop()!)
}

function redo() {
  if (!editable.value || !redoStack.value.length) return
  undoStack.value.push(snapshot())
  restore(redoStack.value.pop()!)
}

const selectedCells = computed(() =>
  (props.modelValue || []).filter((c) => selectedIds.value.includes(c.id))
)

const singleSelected = computed(() => (selectedCells.value.length === 1 ? selectedCells.value[0] : null))

const counts = computed(() => {
  const all = props.modelValue || []
  return {
    normal: all.filter((c) => c.status === 'normal').length,
    spare: all.filter((c) => c.status === 'spare').length,
    broken: all.filter((c) => ['broken', 'disabled'].includes(c.status)).length,
  }
})

function toggleCell(cell: FloorSeatCell, ev: MouseEvent) {
  if (ev.ctrlKey || ev.metaKey || ev.shiftKey) {
    if (selectedIds.value.includes(cell.id)) {
      selectedIds.value = selectedIds.value.filter((i) => i !== cell.id)
    } else {
      selectedIds.value = [...selectedIds.value, cell.id]
    }
  } else {
    selectedIds.value = [cell.id]
  }
}

function selectAll() {
  selectedIds.value = (props.modelValue || []).map((c) => c.id)
}

function patchSingle(patch: Partial<FloorSeatCell>) {
  if (!editable.value || !singleSelected.value) return
  pushHistory()
  const next = props.modelValue.map((c) => (c.id === singleSelected.value!.id ? { ...c, ...patch } : c))
  emit('update:modelValue', next)
}

function batchSetStatus(status: 'normal' | 'spare' | 'broken') {
  if (!editable.value || !selectedIds.value.length) return
  pushHistory()
  const next = props.modelValue.map((c) => (selectedIds.value.includes(c.id) ? { ...c, status } : c))
  emit('update:modelValue', next)
}

function applyBatchNumbering() {
  if (!editable.value) return
  const targets = selectedCells.value.length > 0 ? [...selectedCells.value] : [...props.modelValue]
  if (!targets.length) return
  pushHistory()

  const skips = new Set(
    skipNumbersText.value
      .split(/[,，\s]+/)
      .map((s) => Number(s.trim()))
      .filter((n) => !Number.isNaN(n))
  )

  targets.sort((a, b) => {
    if (numOrder.value === 'col') {
      return a.col !== b.col ? a.col - b.col : a.row - b.row
    }
    if (numOrder.value === 'snake') {
      if (a.row !== b.row) return a.row - b.row
      return a.row % 2 === 1 ? a.col - b.col : b.col - a.col
    }
    return a.row !== b.row ? a.row - b.row : a.col - b.col
  })

  let cur = Math.max(1, numStart.value || 1)
  const codeMap = new Map<string, string>()
  for (const t of targets) {
    if (t.status === 'broken' || t.status === 'disabled') continue
    while (skips.has(cur)) {
      cur++
    }
    codeMap.set(t.id, `${numPrefix.value}${String(cur).padStart(2, '0')}`)
    cur++
  }

  const next = props.modelValue.map((c) => (codeMap.has(c.id) ? { ...c, code: codeMap.get(c.id)! } : c))
  emit('update:modelValue', next)
}

function rebuildGrid(newRows: number, newCols: number) {
  if (!editable.value) return
  const r = Math.max(1, Math.min(30, newRows))
  const c = Math.max(1, Math.min(30, newCols))
  pushHistory()
  emit('update:rows', r)
  emit('update:cols', c)
  const byPos = new Map<string, FloorSeatCell>()
  for (const cell of props.modelValue) {
    byPos.set(`${cell.row}-${cell.col}`, cell)
  }
  const next: FloorSeatCell[] = []
  const usedCodes = new Set(props.modelValue.map((cell) => cell.code))
  let seq = 1
  for (let ri = 1; ri <= r; ri++) {
    for (let ci = 1; ci <= c; ci++) {
      const ex = byPos.get(`${ri}-${ci}`)
      if (ex) {
        next.push(ex)
      } else if (ri > props.rows || ci > props.cols || props.modelValue.length === 0) {
        let code: string
        do {
          code = `${numPrefix.value}${String(seq++).padStart(2, '0')}`
        } while (usedCodes.has(code))
        usedCodes.add(code)
        const random = crypto.getRandomValues(new Uint32Array(2)).join('-')
        next.push({ id: `cell-${random}`, code, row: ri, col: ci, status: 'normal' })
      }
    }
  }
  emit('update:modelValue', next)
}

function onKeydown(ev: KeyboardEvent) {
  if (editable.value && !(ev.target instanceof HTMLElement && ev.target.closest('input, textarea, [contenteditable]')) && (ev.ctrlKey || ev.metaKey) && (ev.key === 'z' || ev.key === 'Z')) {
    ev.preventDefault()
    if (ev.shiftKey) redo()
    else undo()
  }
}

watch(
  () => props.roomPrefix,
  (v) => {
    if (v) numPrefix.value = v
  }
)

onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div class="xh-floor-editor">
    <div class="ed-toolbar">
      <div class="tb-group">
        <button type="button" class="xh-btn" :disabled="!editable || !undoStack.length" title="撤销 (Ctrl+Z)" @click="undo">
          <Undo2 :size="15" />
          <span>撤销</span>
        </button>
        <button type="button" class="xh-btn" :disabled="!editable || !redoStack.length" title="重做 (Ctrl+Shift+Z)" @click="redo">
          <Redo2 :size="15" />
          <span>重做</span>
        </button>
      </div>

      <div class="tb-group">
        <button type="button" class="xh-btn" @click="selectAll">
          <CheckSquare :size="15" />
          <span>全选机位</span>
        </button>
        <button type="button" class="xh-btn" :disabled="!editable" @click="applyBatchNumbering">
          <Hash :size="15" />
          <span>批量编号</span>
        </button>
      </div>

      <div class="tb-right">
        <span class="stat-txt">
          比赛机 <strong>{{ counts.normal }}</strong> · 备用机 <strong>{{ counts.spare }}</strong> · 停用 <strong>{{ counts.broken }}</strong>
        </span>
        <button type="button" v-if="!readOnly" class="xh-btn xh-btn-primary" :disabled="saving" @click="emit('save')">
          <Save :size="15" />
          <span>{{ saving ? '保存中…' : '保存平面图' }}</span>
        </button>
      </div>
    </div>

    <div class="ed-main">
      <div class="canvas-pane" @click.self="selectedIds = []">
        <div class="podium-bar">讲台方向</div>
        <div
          class="cell-grid"
          :style="{
            gridTemplateColumns: `repeat(${Math.max(1, cols)}, minmax(68px, 1fr))`,
          }"
        >
          <button
            v-for="cell in modelValue"
            :key="cell.id"
            type="button"
            class="f-cell"
            :class="[`st-${cell.status === 'disabled' ? 'broken' : cell.status}`, { selected: selectedIds.includes(cell.id) }]"
            :style="{ gridRow: cell.row, gridColumn: cell.col }"
            @click="toggleCell(cell, $event)"
          >
            <span class="mono c-code">{{ cell.code }}</span>
            <span class="c-sub">{{ SEAT_STATUS_LABELS[cell.status] }}</span>
          </button>
        </div>
      </div>

      <aside class="prop-pane">
        <template v-if="selectedCells.length === 0">
          <h4>机房布局</h4>
          <p class="p-hint">点击机位查看详情，按住 Ctrl 或 Shift 可多选。</p>
          <div class="p-field">
            <label>排数</label>
            <NInputNumber :value="rows" :min="1" :max="30" :disabled="!editable" @update:value="(v) => v && rebuildGrid(v, cols)" />
          </div>
          <div class="p-field">
            <label>每排机位数</label>
            <NInputNumber :value="cols" :min="1" :max="30" :disabled="!editable" @update:value="(v) => v && rebuildGrid(rows, v)" />
          </div>
        </template>

        <template v-else-if="singleSelected">
          <h4>机位属性（{{ singleSelected.code }}）</h4>
          <div class="p-field">
            <label>机位编号</label>
            <NInput :disabled="!editable" :value="singleSelected.code" @update:value="(v) => patchSingle({ code: v })" />
          </div>
          <div class="p-field">
            <label>机位用途</label>
            <NSelect
              :disabled="!editable"
              :value="singleSelected.status === 'disabled' ? 'broken' : singleSelected.status"
              :options="[
                { value: 'normal', label: '比赛机' },
                { value: 'spare', label: '备用机' },
                { value: 'broken', label: '停用' },
              ]"
              @update:value="(v) => patchSingle({ status: v })"
            />
          </div>
          <div class="p-field">
            <label>绑定 IP（选填）</label>
            <NInput :disabled="!editable" :value="singleSelected.boundIP || ''" placeholder="例如 192.168.30.15" @update:value="(v) => patchSingle({ boundIP: v })" />
          </div>
        </template>

        <template v-else>
          <h4>批量编辑（已选 {{ selectedCells.length }} 个）</h4>
          <div class="p-field">
            <label>机位状态</label>
            <div class="btn-row">
              <button type="button" class="xh-btn" :disabled="!editable" @click="batchSetStatus('normal')">设为比赛机</button>
              <button type="button" class="xh-btn" :disabled="!editable" @click="batchSetStatus('spare')">设为备用机</button>
              <button type="button" class="xh-btn" :disabled="!editable" @click="batchSetStatus('broken')">设为停用</button>
            </div>
          </div>
        </template>

        <template v-if="!readOnly">
          <div class="divider" />
          <h4>编号规则</h4>
          <div class="p-field">
            <label>编号前缀</label>
            <NInput v-model:value="numPrefix" placeholder="例如 A-" />
          </div>
          <div class="p-field">
            <label>排列走向</label>
            <NSelect
              v-model:value="numOrder"
              :options="[
                { value: 'snake', label: '蛇形编号' },
                { value: 'row', label: '逐排从左到右' },
                { value: 'col', label: '逐列从前到后' },
              ]"
            />
          </div>
          <div class="p-field">
            <label>起始序号</label>
            <NInputNumber v-model:value="numStart" :min="1" :max="999" :precision="0" />
          </div>
          <div class="p-field">
            <label>跳过序号</label>
            <NInput v-model:value="skipNumbersText" placeholder="例如 4，14" />
          </div>
          <button type="button" class="xh-btn xh-btn-primary w-full" :disabled="!editable" @click="applyBatchNumbering">
            {{ selectedCells.length > 0 ? '编号所选机位' : '编号全部机位' }}
          </button>
        </template>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.xh-floor-editor {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.ed-toolbar {
  padding: 10px 14px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--line);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.tb-group, .tb-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.stat-txt { font-size: 12.5px; color: var(--fg-2); margin-right: 6px; }
.ed-main {
  display: grid;
  grid-template-columns: 1fr 290px;
  gap: 14px;
  align-items: start;
}
.canvas-pane {
  background: var(--bg-surface);
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 18px;
  background-image: radial-gradient(var(--line) 1px, transparent 1px);
  background-size: 15px 15px;
  overflow-x: auto;
}
.podium-bar {
  max-width: 320px;
  margin: 0 auto 18px;
  padding: 6px 16px;
  border-radius: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  text-align: center;
  font-size: 12px;
  color: var(--fg-3);
  font-weight: 600;
}
.cell-grid {
  display: grid;
  gap: 8px;
}
.f-cell {
  height: 54px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--bg-surface);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  cursor: pointer;
}
.f-cell.selected {
  border-color: var(--brand);
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.25);
  background: #eff6ff;
}
.f-cell.st-spare {
  background: #f0fdf4;
  border-color: rgba(22, 163, 112, 0.35);
}
.f-cell.st-broken {
  background: #f8fafc;
  border-style: dashed;
  opacity: 0.6;
}
.c-code { font-size: 12px; font-weight: 700; color: var(--fg-1); }
.c-sub { font-size: 10.5px; color: var(--fg-3); }

.prop-pane {
  background: var(--bg-surface);
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.prop-pane h4 { margin: 0; font-size: 14px; font-weight: 700; }
.p-hint { margin: 0; font-size: 12px; color: var(--fg-3); line-height: 1.5; }
.p-field { display: flex; flex-direction: column; gap: 5px; font-size: 12.5px; color: var(--fg-2); }
.btn-row { display: flex; flex-wrap: wrap; gap: 6px; }
.divider { height: 1px; background: var(--line); margin: 4px 0; }

@media (max-width: 1024px) {
  .ed-main { grid-template-columns: 1fr; }
}
</style>
