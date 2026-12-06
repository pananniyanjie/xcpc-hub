<script setup lang="ts">
/**
 * 打印模板可视化编辑器（桌签 / 代码打印封面）。
 * 画布按毫米等比显示：元素可拖动、拖控制点缩放、方向键微调（Shift 加大步长），拖动时吸附画布边缘、中线和其他元素。
 * 文字支持占位符，画布上以示例数据显示；“PDF 预览”由服务器按同一坐标实际渲染。
 */
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { NColorPicker, NInputNumber, NModal, NSwitch } from 'naive-ui'
import { AlignCenter, AlignLeft, AlignRight, ArrowDownToLine, Barcode, ArrowUpToLine, Copy, Download, FileText, Minus, QrCode, RotateCcw, Square, Trash2, Type, Undo2, Upload } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { saveBlob } from '@/app/ui/download'
import { useToast } from '@/app/ui/toast'

type TemplateKind = 'sticker' | 'print_cover' | 'receipt'
type ElType = 'text' | 'qr' | 'rect' | 'line' | 'barcode'
type When = '' | 'first_blood' | 'not_first_blood' | 'reprint'
interface El {
  id: string; type: ElType; x: number; y: number; w: number; h: number
  text?: string; size?: number; bold?: boolean; align?: 'L' | 'C' | 'R'; color?: string; fill?: string; border?: number; fit?: boolean
  invert?: boolean; when?: When
}
interface Placeholder { key: string; label: string; sample: string }

const props = defineProps<{ show: boolean; cid: string; kind: TemplateKind; canEdit?: boolean }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void; (e: 'saved', tpl: any): void }>()
const toast = useToast()

const tpl = ref<any>(null)
const def = ref<any>(null)
const custom = ref(false)
const placeholders = ref<Placeholder[]>([])
const loading = ref(false)
const saving = ref(false)
const importing = ref(false)
const busy = computed(() => loading.value || saving.value || importing.value)
const templateInput = ref<HTMLInputElement | null>(null)
const previewing = ref(false)
const withCover = ref(true)
const selId = ref<string>('')
const showGrid = ref(true)
const title = computed(() => ({ sticker: '桌签模板', print_cover: '代码打印封面模板', receipt: '气球回执模板' }[props.kind]))
const isReceipt = computed(() => props.kind === 'receipt')
/** 回执预览：示例按一血 / 重打显示，便于检查条件元素 */
const sampleFB = ref(true)
const sampleRP = ref(false)
const WHEN_OPTS: { v: When; label: string }[] = [
  { v: '', label: '总是' }, { v: 'first_blood', label: '一血时' }, { v: 'not_first_blood', label: '非一血时' }, { v: 'reprint', label: '重打时' },
]
const whenLabel = (w?: When) => WHEN_OPTS.find((o) => o.v === (w || ''))?.label || ''
/** 画布上是否显示该元素（条件元素按示例开关显示） */
function shown(e: El) {
  if (!isReceipt.value) return true
  if (e.when === 'first_blood') return sampleFB.value
  if (e.when === 'not_first_blood') return !sampleFB.value
  if (e.when === 'reprint') return sampleRP.value
  return true
}
const editable = computed(() => props.canEdit !== false)
const url = (s = '') => `/api/v1/contests/${encodeURIComponent(props.cid)}/print-templates/${props.kind}${s}`

/* ---------- 画布尺寸（mm）与缩放 ---------- */
const MX = 8
const MY = 12
const cellOf = (cols: number, rows: number) => ({ w: (210 - 2 * MX) / cols, h: (297 - 2 * MY) / rows })
const canvasMM = computed(() => {
  if (!tpl.value) return { w: 100, h: 50 }
  if (props.kind === 'receipt') return { w: tpl.value.paper_mm === 80 ? 72 : 48, h: tpl.value.height_mm || 92 }
  return props.kind === 'sticker' ? cellOf(tpl.value.cols, tpl.value.rows) : { w: 190, h: tpl.value.banner_h }
})
const stageBox = ref<HTMLElement | null>(null)
const stageW = ref(720)
let ro: ResizeObserver | null = null
watch(stageBox, (el) => {
  ro?.disconnect()
  if (!el) return
  stageW.value = el.clientWidth
  ro = new ResizeObserver(() => { stageW.value = el.clientWidth })
  ro.observe(el)
})
onBeforeUnmount(() => {
  editorGeneration++
  ro?.disconnect()
})
/** 每毫米像素数 */
const k = computed(() => Math.max(1.5, Math.min((stageW.value - 48) / canvasMM.value.w, 460 / canvasMM.value.h, 9)))
const px = (mm: number) => `${mm * k.value}px`

/* ---------- 撤销 ---------- */
const history = ref<string[]>([])
function commit() {
  if (!tpl.value) return
  const snap = JSON.stringify(tpl.value)
  if (history.value[history.value.length - 1] !== snap) history.value.push(snap)
  if (history.value.length > 60) history.value.shift()
}
function undo() {
  const s = history.value.pop()
  if (!s) return
  tpl.value = JSON.parse(s)
  if (props.kind === 'sticker') lastGrid = { cols: tpl.value.cols, rows: tpl.value.rows }
  lastPaper = tpl.value?.paper_mm || 0
  if (!els.value.find((e) => e.id === selId.value)) selId.value = ''
}

/* ---------- 加载 / 保存 ---------- */
let lastGrid: { cols: number; rows: number } | null = null
let lastPaper = 0
let editorGeneration = 0
function replaceDraft(next: any) {
  onUp()
  lastGrid = props.kind === 'sticker' ? { cols: next.cols, rows: next.rows } : null
  lastPaper = next.paper_mm || 0
  tpl.value = next
  selId.value = ''
}
async function load() {
  const generation = ++editorGeneration
  loading.value = true
  tpl.value = null
  custom.value = false
  selId.value = ''
  history.value = []
  try {
    const r = await api.get<any>(url())
    if (generation !== editorGeneration) return
    replaceDraft(r.template)
    def.value = r.default
    custom.value = !!r.custom
    placeholders.value = r.placeholders || []
  } catch (e: any) {
    if (generation === editorGeneration) toast.error(e?.message || '读取模板失败')
  } finally {
    if (generation === editorGeneration) loading.value = false
  }
}
watch(() => [props.show, props.cid, props.kind] as const, ([show, cid]) => {
  if (show && cid) void load()
  else {
    editorGeneration++
    loading.value = false
  }
}, { immediate: true })

async function save() {
  if (!editable.value || busy.value || !tpl.value) return
  const generation = editorGeneration
  saving.value = true
  try {
    const r = await api.put<any>(url(), tpl.value)
    if (generation !== editorGeneration) return
    custom.value = true
    toast.ok('模板已保存，之后生成的 PDF 按新模板排版')
    emit('saved', r.template)
    emit('update:show', false)
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}
async function reset() {
  if (!editable.value || busy.value) return
  if (!window.confirm('删除自定义模板，恢复系统默认？')) return
  const generation = editorGeneration
  saving.value = true
  try {
    await api.del(url())
    if (generation !== editorGeneration) return
    toast.ok('已恢复默认模板')
    const reload = load()
    const reloadGeneration = editorGeneration
    await reload
    if (reloadGeneration === editorGeneration && tpl.value) emit('saved', tpl.value)
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  } finally {
    saving.value = false
  }
}
function useDefault() {
  commit()
  replaceDraft(JSON.parse(JSON.stringify(def.value)))
}

/* ---------- 模板文件 ---------- */
const TEMPLATE_FORMAT = 'xcpc-print-template'
const TEMPLATE_VERSION = 1
const isObject = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value)
const inRange = (value: unknown, min: number, max: number) => typeof value === 'number' && value >= min && value <= max

function validateTemplate(value: unknown, kind: TemplateKind) {
  if (!isObject(value) || !Array.isArray(value.elements)) throw new Error('模板文件缺少元素列表')
  if (kind === 'receipt' && ((value.paper_mm !== 58 && value.paper_mm !== 80) || !inRange(value.height_mm, 20, 300))) {
    throw new Error('请把小票纸宽设为 58 或 80 mm，长度设在 20–300 mm 之间')
  }
  if (kind === 'sticker' && (!Number.isInteger(value.cols) || !inRange(value.cols, 1, 6) || !Number.isInteger(value.rows) || !inRange(value.rows, 1, 12))) {
    throw new Error('桌签每页需要 1–6 列和 1–12 行')
  }
  if (kind === 'print_cover' && (!inRange(value.banner_h, 12, 120) || !inRange(value.code_font_size, 6, 14))) {
    throw new Error('请把横幅高度设在 12–120 mm 之间，代码字号设在 6–14 pt 之间')
  }

  const ids = new Set<string>()
  if (value.elements.length > 30) throw new Error('模板最多支持 30 个元素')
  for (const [i, el] of value.elements.entries()) {
    if (!isObject(el) || typeof el.id !== 'string' || !el.id || ids.has(el.id)
      || typeof el.type !== 'string' || !Object.prototype.hasOwnProperty.call(TYPE_NAME, el.type)) {
      throw new Error(`第 ${i + 1} 个模板元素的编号或类型无效`)
    }
    ids.add(el.id)
    if (![el.x, el.y, el.w, el.h].every(Number.isFinite) || !inRange(el.w, Number.MIN_VALUE, Infinity) || !inRange(el.h, Number.MIN_VALUE, Infinity)
      || (el.size != null && !inRange(el.size, 0, 72)) || (el.border != null && !inRange(el.border, 0, 3))) {
      throw new Error(`第 ${i + 1} 个模板元素的位置、尺寸或字号无效`)
    }
    if (['text', 'align', 'color', 'fill', 'when'].some((key) => el[key] != null && typeof el[key] !== 'string')
      || ['bold', 'fit', 'invert'].some((key) => el[key] != null && typeof el[key] !== 'boolean')) {
      throw new Error(`第 ${i + 1} 个模板元素的属性格式有误`)
    }
  }
  if (['banner_color', 'compact_header', 'footer'].some((key) => value[key] != null && typeof value[key] !== 'string')
    || ['border', 'compact_qr', 'show_line_numbers', 'syntax_color'].some((key) => value[key] != null && typeof value[key] !== 'boolean')) {
    throw new Error('模板的版式属性格式有误')
  }
  if (new Blob([JSON.stringify(value)]).size > 64 * 1024) throw new Error('模板内容超过 64 KB，无法保存')
  return value
}

function exportTemplate() {
  if (!tpl.value || busy.value) return
  try {
    const template = validateTemplate(tpl.value, props.kind)
    const file = { format: TEMPLATE_FORMAT, version: TEMPLATE_VERSION, kind: props.kind, template }
    saveBlob(new Blob([JSON.stringify(file, null, 2)], { type: 'application/json;charset=utf-8' }), `${title.value}.json`)
  } catch (e) {
    toast.error(e instanceof Error ? e.message : '导出模板失败')
  }
}

async function importTemplate(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !props.show || !editable.value || !tpl.value || busy.value) return

  const generation = editorGeneration
  importing.value = true
  try {
    if (file.size > 256 * 1024) throw new Error('模板文件超过 256 KB')
    const data: unknown = JSON.parse((await file.text()).replace(/^\ufeff/, ''))
    if (generation !== editorGeneration || !props.show || !editable.value) return
    if (!isObject(data) || data.format !== TEMPLATE_FORMAT) throw new Error('请选择通过「导出模板」下载的 JSON 文件')
    if (data.version !== TEMPLATE_VERSION) throw new Error('当前系统不支持该模板文件版本')
    if (data.kind !== props.kind) throw new Error(`请选择与当前${title.value}类型一致的文件`)
    const imported = validateTemplate(data.template, props.kind)
    commit()
    replaceDraft(imported)
    toast.ok('已导入模板，确认预览后保存即可生效')
  } catch (e) {
    if (generation === editorGeneration) toast.error(e instanceof SyntaxError ? '模板文件的 JSON 格式有误' : e instanceof Error ? e.message : '读取模板文件失败')
  } finally {
    importing.value = false
  }
}

async function pdfPreview() {
  previewing.value = true
  const win = window.open('', '_blank')
  try {
    const body = props.kind === 'print_cover' ? { ...tpl.value, with_cover: withCover.value }
      : props.kind === 'receipt' ? { ...tpl.value, sample_first_blood: sampleFB.value, sample_reprint: sampleRP.value } : tpl.value
    const blob = await apiRequest<Blob>(url('/preview'), { method: 'POST', body: JSON.stringify(body), responseType: 'blob', timeoutMs: 30000 })
    const u = URL.createObjectURL(blob)
    if (win) win.location.href = u
    else window.open(u, '_blank')
  } catch (e: any) {
    win?.close()
    toast.error(e?.message || '预览失败')
  } finally {
    previewing.value = false
  }
}

/* ---------- 元素 ---------- */
const els = computed<El[]>(() => tpl.value?.elements || [])
const sel = computed<El | null>(() => els.value.find((e) => e.id === selId.value) || null)
const sample = computed(() => Object.fromEntries(placeholders.value.map((p) => [p.key, p.sample])))
function expand(t = '') {
  let s = t
  for (const [kk, v] of Object.entries(sample.value)) s = s.split(kk).join(v)
  return s.replace(/\s+/g, ' ').trim()
}
const newId = () => `e${Date.now().toString(36)}${Math.floor(Math.random() * 100)}`
function addEl(type: ElType) {
  commit()
  const c = canvasMM.value
  const base: Record<ElType, Partial<El>> = {
    text: { w: Math.min(40, c.w - 4), h: 6, text: '新文字', size: 10, align: 'L', fit: true },
    qr: { w: Math.max(6, Math.min(20, c.h - 4)), h: Math.max(6, Math.min(20, c.h - 4)) },
    rect: { w: Math.min(30, c.w - 4), h: Math.min(12, c.h - 4), border: 0.3, color: '#0F172A' },
    line: { w: Math.min(40, c.w - 4), h: 0.4, color: '#0F172A' },
    barcode: { w: Math.min(40, c.w - 4), h: 8 },
  }
  const e = { id: newId(), type, x: 2, y: 2, ...base[type] } as El
  tpl.value.elements.push(e)
  selId.value = e.id
}
function addVLine() {
  addEl('line')
  const e = sel.value
  if (!e) return
  e.w = 0.4
  e.h = Math.min(20, canvasMM.value.h - 4)
}
function removeSel() {
  if (!sel.value) return
  commit()
  tpl.value.elements = els.value.filter((e) => e.id !== selId.value)
  selId.value = ''
}
function dupSel() {
  if (!sel.value) return
  commit()
  const e = { ...JSON.parse(JSON.stringify(sel.value)), id: newId(), x: sel.value.x + 2, y: sel.value.y + 2 }
  tpl.value.elements.push(e)
  selId.value = e.id
}
function layer(d: 1 | -1) {
  const i = els.value.findIndex((e) => e.id === selId.value)
  const j = d > 0 ? els.value.length - 1 : 0
  if (i < 0 || i === j) return
  commit()
  const [e] = tpl.value.elements.splice(i, 1)
  if (d > 0) tpl.value.elements.push(e)
  else tpl.value.elements.unshift(e)
}
function insertPh(key: string) {
  if (sel.value?.type !== 'text') {
    addEl('text')
    if (sel.value) sel.value.text = key
    return
  }
  commit()
  sel.value.text = (sel.value.text ? `${sel.value.text} ` : '') + key
}

/* 桌签行列变化：元素按单元格比例缩放 */
watch(() => (tpl.value && props.kind === 'sticker' ? `${tpl.value.cols}x${tpl.value.rows}` : ''), () => {
  if (!lastGrid || !tpl.value || props.kind !== 'sticker' || !tpl.value.cols || !tpl.value.rows) return
  if (lastGrid.cols === tpl.value.cols && lastGrid.rows === tpl.value.rows) return
  const a = cellOf(lastGrid.cols, lastGrid.rows)
  const b = cellOf(tpl.value.cols, tpl.value.rows)
  const sx = b.w / a.w
  const sy = b.h / a.h
  for (const e of els.value) {
    e.x *= sx; e.w *= sx; e.y *= sy; e.h *= sy
    if (e.type === 'qr') e.w = e.h = Math.min(e.w, e.h)
    if (e.size) e.size = Math.max(4, Math.round(e.size * Math.min(sx, sy) * 2) / 2)
  }
  lastGrid = { cols: tpl.value.cols, rows: tpl.value.rows }
})

/* 回执纸宽变化（48 ↔ 72mm）：元素横向按比例缩放 */
watch(() => (tpl.value && isReceipt.value ? tpl.value.paper_mm : 0), (p) => {
  if (!p) { lastPaper = 0; return }
  if (lastPaper && lastPaper !== p) {
    const sx = (p === 80 ? 72 : 48) / (lastPaper === 80 ? 72 : 48)
    for (const e of els.value) {
      e.x *= sx; e.w *= sx
      if (e.type === 'qr') { e.h = e.w }
    }
  }
  lastPaper = p
})

/* ---------- 文字自动缩小（与服务端一致：超宽时逐步减小字号） ---------- */
const mctx = document.createElement('canvas').getContext('2d')
const FONT = '"SimHei","Microsoft YaHei","PingFang SC",sans-serif'
function textStyle(e: El) {
  let size = e.size || 10
  const t = expand(e.text)
  const pxOf = (pt: number) => pt * 0.3528 * k.value
  if (e.fit && mctx) {
    const wpx = e.w * k.value
    mctx.font = `${e.bold ? 'bold ' : ''}${pxOf(size)}px ${FONT}`
    while (size > 4 && mctx.measureText(t).width > wpx) {
      size -= 0.5
      mctx.font = `${e.bold ? 'bold ' : ''}${pxOf(size)}px ${FONT}`
    }
  }
  const color = isReceipt.value ? (e.invert ? '#fff' : '#000') : e.color || '#0F172A'
  return {
    fontSize: `${pxOf(size)}px`, fontWeight: e.bold ? 700 : 400, color, background: isReceipt.value && e.invert ? '#000' : undefined,
    justifyContent: e.align === 'C' ? 'center' : e.align === 'R' ? 'flex-end' : 'flex-start', fontFamily: FONT,
  }
}
function elStyle(e: El) {
  const s: Record<string, string | number> = { left: px(e.x), top: px(e.y), width: px(e.w), height: px(e.h) }
  if (e.type === 'rect') {
    s.backgroundColor = e.fill || 'transparent'
    s.border = e.border ? `${Math.max(1, e.border * k.value)}px solid ${e.color || '#0F172A'}` : '1px dashed rgba(100,116,139,.5)'
  }
  if (e.type === 'line') s.backgroundColor = e.color || '#0F172A'
  return s
}

/* ---------- 拖动 / 缩放 / 吸附 ---------- */
const guides = ref<{ v: number[]; h: number[] }>({ v: [], h: [] })
const SNAP = 1 // mm
let drag: null | { id: string; mode: string; sx: number; sy: number; o: El } = null
const stageWrap = ref<HTMLElement | null>(null)
function onDown(ev: PointerEvent, e: El, mode = 'move') {
  if (!editable.value) return
  ev.preventDefault()
  ev.stopPropagation()
  selId.value = e.id
  commit()
  drag = { id: e.id, mode, sx: ev.clientX, sy: ev.clientY, o: { ...e } }
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp, { once: true })
  stageWrap.value?.focus({ preventScroll: true })
}
const r2 = (v: number) => Math.round(v * 2) / 2
function snapAxis(cands: number[], targets: number[]) {
  let best: { d: number; delta: number; at: number } | null = null
  for (const c of cands) for (const t of targets) {
    const d = Math.abs(c - t)
    if (d <= SNAP && (!best || d < best.d)) best = { d, delta: t - c, at: t }
  }
  return best
}
function onMove(ev: PointerEvent) {
  if (!drag) return
  const e = els.value.find((x) => x.id === drag!.id)
  if (!e) return
  const dx = (ev.clientX - drag.sx) / k.value
  const dy = (ev.clientY - drag.sy) / k.value
  const o = drag.o
  const free = ev.altKey
  const c = canvasMM.value
  const others = els.value.filter((x) => x.id !== e.id)
  const vT = [0, c.w / 2, c.w, ...others.flatMap((x) => [x.x, x.x + x.w / 2, x.x + x.w])]
  const hT = [0, c.h / 2, c.h, ...others.flatMap((x) => [x.y, x.y + x.h / 2, x.y + x.h])]
  const g = { v: [] as number[], h: [] as number[] }
  const snap1 = (v: number, targets: number[], list: number[]) => {
    if (free) return v
    const s = snapAxis([v], targets)
    if (s) { list.push(s.at); return v + s.delta }
    return r2(v)
  }
  if (drag.mode === 'move') {
    let nx = o.x + dx
    let ny = o.y + dy
    if (!free) {
      const sv = snapAxis([nx, nx + o.w / 2, nx + o.w], vT)
      const sh = snapAxis([ny, ny + o.h / 2, ny + o.h], hT)
      if (sv) { nx += sv.delta; g.v.push(sv.at) } else nx = r2(nx)
      if (sh) { ny += sh.delta; g.h.push(sh.at) } else ny = r2(ny)
    }
    e.x = Math.max(-o.w + 1, Math.min(c.w - 1, nx))
    e.y = Math.max(-o.h + 1, Math.min(c.h - 1, ny))
  } else {
    let { x, y, w, h } = o
    const m = drag.mode
    const min = e.type === 'line' ? 0.2 : 2
    if (m.includes('e')) w = Math.max(min, snap1(o.x + o.w + dx, vT, g.v) - x)
    if (m.includes('w')) {
      const l = Math.min(snap1(o.x + dx, vT, g.v), o.x + o.w - min)
      w = o.x + o.w - l
      x = l
    }
    if (m.includes('s')) h = Math.max(min, snap1(o.y + o.h + dy, hT, g.h) - y)
    if (m.includes('n')) {
      const t = Math.min(snap1(o.y + dy, hT, g.h), o.y + o.h - min)
      h = o.y + o.h - t
      y = t
    }
    if (e.type === 'qr') {
      const s = Math.max(6, w, h)
      if (m.includes('w')) x = o.x + o.w - s
      if (m.includes('n')) y = o.y + o.h - s
      w = h = s
    }
    Object.assign(e, { x, y, w, h })
  }
  guides.value = g
}
function onUp() {
  drag = null
  guides.value = { v: [], h: [] }
  window.removeEventListener('pointermove', onMove)
}
onBeforeUnmount(onUp)
function onKey(ev: KeyboardEvent) {
  if (!editable.value) return
  if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 'z') { ev.preventDefault(); undo(); return }
  if (!sel.value) return
  if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 'd') { ev.preventDefault(); dupSel(); return }
  if (ev.key === 'Delete' || ev.key === 'Backspace') { ev.preventDefault(); removeSel(); return }
  const st = ev.shiftKey ? 2 : 0.5
  const mv: Record<string, [number, number]> = { ArrowLeft: [-st, 0], ArrowRight: [st, 0], ArrowUp: [0, -st], ArrowDown: [0, st] }
  if (mv[ev.key]) {
    ev.preventDefault()
    commit()
    sel.value.x = r2(sel.value.x + mv[ev.key][0])
    sel.value.y = r2(sel.value.y + mv[ev.key][1])
  }
}
const HANDLES = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']
const handlesOf = (e: El) => (e.type === 'qr' ? ['nw', 'ne', 'se', 'sw'] : e.type === 'line' ? (e.w >= e.h ? ['e', 'w'] : ['n', 's']) : HANDLES)

/** 画布网格：每 5mm 一格 */
const gridStyle = computed(() => {
  const g = 5 * k.value
  return showGrid.value ? { backgroundImage: 'linear-gradient(rgba(51,112,255,.08) 1px, transparent 1px), linear-gradient(90deg, rgba(51,112,255,.08) 1px, transparent 1px)', backgroundSize: `${g}px ${g}px` } : {}
})
const outside = computed(() => els.value.filter((e) => e.x < -0.01 || e.y < -0.01 || e.x + e.w > canvasMM.value.w + 0.01 || e.y + e.h > canvasMM.value.h + 0.01).length)
const ALIGN_OPTS = [{ v: 'L' as const, icon: AlignLeft }, { v: 'C' as const, icon: AlignCenter }, { v: 'R' as const, icon: AlignRight }]
const TYPE_NAME: Record<ElType, string> = { text: '文字', qr: '二维码', rect: '矩形', line: '线条', barcode: '条码' }
/** 条码示意：固定条纹 */
const BARS = [2, 1, 1, 3, 1, 2, 2, 1, 3, 1, 1, 2, 1, 1, 2, 3, 1, 2, 1, 1, 3, 2, 1, 1, 2, 1, 3, 1, 2, 2, 1, 1]
const fmt1 = (v: number) => Math.round(v * 10) / 10
function setNum(key: 'x' | 'y' | 'w' | 'h', v: number | null) {
  if (!sel.value || v == null) return
  commit()
  sel.value[key] = v
  if (sel.value.type === 'qr' && (key === 'w' || key === 'h')) sel.value.w = sel.value.h = v
}
function deselect() {
  selId.value = ''
  nextTick(() => stageWrap.value?.focus({ preventScroll: true }))
}
</script>

<template>
  <NModal :show="show" @update:show="(v: boolean) => emit('update:show', v)">
    <div class="modal-box tpl-box">
      <div class="modal-head">
        <div>
          <h3>{{ title }} <span v-if="custom" class="tag tag-info ml-1">已自定义</span><span v-else class="tag tag-idle ml-1">默认</span></h3>
          <p>拖动元素调整位置，拖动控制点调整大小；方向键微调（Shift 每次 2mm），按住 Alt 拖动不吸附；Delete 删除，Ctrl+D 复制，Ctrl+Z 撤销。</p>
        </div>
        <div class="flex shrink-0 flex-wrap gap-2">
          <input v-if="editable" ref="templateInput" type="file" accept=".json,application/json" hidden @change="importTemplate" />
          <button v-if="editable" type="button" class="btn btn-sm" :disabled="busy || !tpl" @click="templateInput?.click()"><Upload :size="14" />导入模板</button>
          <button type="button" class="btn btn-sm" :disabled="busy || !tpl" @click="exportTemplate"><Download :size="14" />导出模板</button>
        </div>
      </div>
      <div v-if="tpl" class="modal-body tpl-body">
        <!-- 画布 -->
        <div class="left">
          <div v-if="editable" class="toolbar">
            <button type="button" class="btn btn-sm" @click="addEl('text')"><Type :size="14" />文字</button>
            <button type="button" class="btn btn-sm" @click="addEl('qr')"><QrCode :size="14" />二维码</button>
            <button type="button" class="btn btn-sm" @click="addEl('rect')"><Square :size="14" />矩形</button>
            <button type="button" class="btn btn-sm" @click="addEl('line')"><Minus :size="14" />横线</button>
            <button type="button" class="btn btn-sm" @click="addVLine"><Minus :size="14" class="rotate-90" />竖线</button>
            <button v-if="isReceipt" type="button" class="btn btn-sm" @click="addEl('barcode')"><Barcode :size="14" />条码</button>
            <span class="sep" />
            <button type="button" class="btn btn-sm btn-text" :disabled="!sel" title="复制 Ctrl+D" @click="dupSel"><Copy :size="14" /></button>
            <button type="button" class="btn btn-sm btn-text" :disabled="!sel" title="置于顶层" @click="layer(1)"><ArrowUpToLine :size="14" /></button>
            <button type="button" class="btn btn-sm btn-text" :disabled="!sel" title="置于底层" @click="layer(-1)"><ArrowDownToLine :size="14" /></button>
            <button type="button" class="btn btn-sm btn-text text-danger" :disabled="!sel" title="删除 Delete" @click="removeSel"><Trash2 :size="14" /></button>
            <button type="button" class="btn btn-sm btn-text" :disabled="!history.length" title="撤销 Ctrl+Z" @click="undo"><Undo2 :size="14" /></button>
            <label class="sw ml-auto">网格 <NSwitch v-model:value="showGrid" size="small" /></label>
          </div>
          <div ref="stageWrap" class="stage-wrap" tabindex="0" @keydown="onKey" @pointerdown.self="selId = ''">
            <div ref="stageBox" class="measure" />
            <div class="ruler">{{ fmt1(canvasMM.w) }} × {{ fmt1(canvasMM.h) }} mm<template v-if="kind === 'sticker'"> · 每页 {{ tpl.cols }}×{{ tpl.rows }}</template></div>
            <div
              class="stage" :class="{ border: kind === 'sticker' && tpl.border }"
              :style="{ width: px(canvasMM.w), height: px(canvasMM.h), backgroundColor: kind === 'print_cover' ? tpl.banner_color || '#fff' : '#fff', ...gridStyle }"
              @pointerdown.self="selId = ''"
            >
              <div
                v-for="e in els" v-show="shown(e)" :key="e.id" class="el" :class="[e.type, { sel: e.id === selId, ro: !editable }]" :style="elStyle(e)"
                @pointerdown="onDown($event, e)"
              >
                <span v-if="isReceipt && e.when" class="when-tag">{{ whenLabel(e.when) }}</span>
                <div v-if="e.type === 'text'" class="txt" :style="textStyle(e)">{{ expand(e.text) || '（空）' }}</div>
                <div v-else-if="e.type === 'barcode'" class="bars"><i v-for="(b, i) in BARS" :key="i" :style="{ flexGrow: b, background: i % 2 ? 'transparent' : '#000' }" /></div>
                <svg v-else-if="e.type === 'qr'" viewBox="0 0 21 21" class="qr" shape-rendering="crispEdges">
                  <path d="M0 0h7v7H0zM14 0h7v7h-7zM0 14h7v7H0z" fill="#0F172A" />
                  <path d="M1 1h5v5H1zM15 1h5v5h-5zM1 15h5v5H1z" fill="#fff" />
                  <path d="M2 2h3v3H2zM16 2h3v3h-3zM2 16h3v3H2zM9 1h2v2H9zM8 4h3v1H8zM9 8h3v3H9zM14 9h2v2h-2zM17 12h3v2h-3zM9 14h2v4H9zM13 15h4v2h-4zM18 17h2v3h-2zM12 19h3v1h-3zM1 9h3v2H1zM5 10h2v2H5z" fill="#0F172A" />
                </svg>
                <template v-if="e.id === selId && editable">
                  <i v-for="hd in handlesOf(e)" :key="hd" class="hd" :class="hd" @pointerdown="onDown($event, e, hd)" />
                </template>
              </div>
              <i v-for="(g, i) in guides.v" :key="`v${i}`" class="guide v" :style="{ left: px(g) }" />
              <i v-for="(g, i) in guides.h" :key="`h${i}`" class="guide h" :style="{ top: px(g) }" />
            </div>
            <!-- 代码正文示意 -->
            <div v-if="kind === 'print_cover'" class="code-mock" :style="{ width: px(190) }">
              <i v-for="n in 6" :key="n" :style="{ width: `${30 + ((n * 37) % 55)}%`, height: px(tpl.code_font_size * 0.3528), marginBottom: px(tpl.code_font_size * 0.3528 * 0.45) }" />
              <span>代码正文（{{ tpl.code_font_size }}pt{{ tpl.show_line_numbers ? '，带行号' : '' }}）</span>
            </div>
          </div>
          <div class="foot-hint">
            <span v-if="outside" class="text-warn">{{ outside }} 个元素超出画布，超出部分不会打印。</span>
            <span v-else class="text-ink-3">画布中文字以示例数据显示，打印时替换为实际内容；内容为空的文字不打印。</span>
          </div>
        </div>

        <!-- 属性面板 -->
        <div class="panel">
          <template v-if="sel">
            <div class="ph-title">{{ TYPE_NAME[sel.type] }}<button type="button" class="btn btn-text btn-sm ml-auto" @click="deselect">完成</button></div>
            <div class="grid4">
              <label>X (mm)<NInputNumber :value="fmt1(sel.x)" size="small" :step="0.5" :show-button="false" @update:value="(v) => setNum('x', v)" /></label>
              <label>Y (mm)<NInputNumber :value="fmt1(sel.y)" size="small" :step="0.5" :show-button="false" @update:value="(v) => setNum('y', v)" /></label>
              <label>宽 (mm)<NInputNumber :value="fmt1(sel.w)" size="small" :step="0.5" :min="0.2" :show-button="false" @update:value="(v) => setNum('w', v)" /></label>
              <label>高 (mm)<NInputNumber :value="fmt1(sel.h)" size="small" :step="0.5" :min="0.2" :show-button="false" @update:value="(v) => setNum('h', v)" /></label>
            </div>
            <template v-if="sel.type === 'text'">
              <div class="field"><label>内容</label><textarea v-model="sel.text" class="input" rows="2" @focus="commit" /></div>
              <div class="row">
                <NInputNumber v-model:value="sel.size" size="small" :min="4" :max="72" :step="0.5" class="w-[110px]!" @focus="commit"><template #suffix>pt</template></NInputNumber>
                <button type="button" class="chip" :class="{ on: sel.bold }" title="粗体" @click="commit(); sel.bold = !sel.bold"><b>B</b></button>
                <button v-for="a in ALIGN_OPTS" :key="a.v" type="button" class="chip" :class="{ on: (sel.align || 'L') === a.v }" @click="commit(); sel.align = a.v"><component :is="a.icon" :size="14" /></button>
                <NColorPicker v-if="!isReceipt" v-model:value="sel.color" size="small" :modes="['hex']" :show-alpha="false" class="w-[44px]!" :swatches="['#0F172A', '#1D4ED8', '#B91C1C', '#15803D', '#64748B']" @update:show="(v: boolean) => v && commit()" />
              </div>
              <label class="sw">过长时自动缩小字号 <NSwitch :value="!!sel.fit" size="small" @update:value="(v: boolean) => { commit(); sel!.fit = v }" /></label>
              <label v-if="isReceipt" class="sw">黑底白字 <NSwitch :value="!!sel.invert" size="small" @update:value="(v: boolean) => { commit(); sel!.invert = v }" /></label>
              <div class="mt-1 text-xs text-ink-3">点击插入占位符：</div>
              <div class="flex flex-wrap gap-1">
                <button v-for="p in placeholders" :key="p.key" type="button" class="ph" @click="insertPh(p.key)">{{ p.label }}</button>
              </div>
            </template>
            <template v-else-if="sel.type === 'rect'">
              <div class="row"><span class="lbl">底色</span><NColorPicker v-model:value="sel.fill" size="small" :modes="['hex']" :show-alpha="false" class="w-[44px]!" @update:show="(v: boolean) => v && commit()" /><button type="button" class="btn btn-text btn-sm" @click="commit(); sel.fill = ''">透明</button></div>
              <div class="row"><span class="lbl">边框</span><NInputNumber v-model:value="sel.border" size="small" :min="0" :max="3" :step="0.1" class="w-[110px]!" @focus="commit"><template #suffix>mm</template></NInputNumber><NColorPicker v-model:value="sel.color" size="small" :modes="['hex']" :show-alpha="false" class="w-[44px]!" /></div>
            </template>
            <template v-else-if="sel.type === 'line'">
              <div class="row"><span class="lbl">颜色</span><NColorPicker v-model:value="sel.color" size="small" :modes="['hex']" :show-alpha="false" class="w-[44px]!" @update:show="(v: boolean) => v && commit()" /></div>
            </template>
            <template v-else-if="sel.type === 'barcode'">
              <div class="text-xs text-ink-3">Code128 条码，内容为气球任务号，可用扫码枪核销。高度至少 6mm，宽度建议不小于 36mm。</div>
            </template>
            <template v-else>
              <div class="text-xs text-ink-3">{{ { sticker: '机位二维码：志愿者扫码寻座、换座。', print_cover: '打印任务二维码：扫码核销派送，卡纸时一键重打。', receipt: '气球任务二维码：派送志愿者扫码确认送达。' }[kind] }}二维码保持正方形，建议边长不小于 15mm。</div>
            </template>
            <template v-if="isReceipt">
              <div class="sub-title">显示条件</div>
              <div class="flex flex-wrap gap-1">
                <button v-for="o in WHEN_OPTS" :key="o.v" type="button" class="chip px-2" :class="{ on: (sel.when || '') === o.v }" @click="commit(); sel.when = o.v">{{ o.label }}</button>
              </div>
              <div class="text-xs text-ink-3">条件不满足时不打印；若该行没有其他内容，下方内容自动上移，节省纸张。</div>
            </template>
          </template>

          <template v-else>
            <div class="ph-title">{{ kind === 'print_cover' ? '封面与正文' : '版面' }}</div>
            <template v-if="isReceipt">
              <div class="row">
                <label class="f">纸宽
                  <span class="flex gap-1">
                    <button v-for="p in [58, 80]" :key="p" type="button" class="chip px-2" :class="{ on: tpl.paper_mm === p }" @click="commit(); tpl.paper_mm = p">{{ p }}mm</button>
                  </span>
                </label>
                <label class="f">长度 (mm)<NInputNumber v-model:value="tpl.height_mm" :min="20" :max="300" size="small" @focus="commit" /></label>
              </div>
              <div class="text-xs text-ink-3">热敏打印 203dpi（8 点/毫米），可打印宽度 58mm 纸 48mm、80mm 纸 72mm。服务器按此模板生成位图，打印站原样输出，所见即所得。</div>
              <div class="sub-title">画布示例</div>
              <div class="row">
                <label class="sw">一血 <NSwitch v-model:value="sampleFB" size="small" /></label>
                <label class="sw">重打 <NSwitch v-model:value="sampleRP" size="small" /></label>
              </div>
            </template>
            <template v-else-if="kind === 'sticker'">
              <div class="row">
                <label class="f">每页列数<NInputNumber v-model:value="tpl.cols" :min="1" :max="6" size="small" @focus="commit" /></label>
                <label class="f">每页行数<NInputNumber v-model:value="tpl.rows" :min="1" :max="12" size="small" @focus="commit" /></label>
              </div>
              <div class="text-xs text-ink-3">改行列数时元素按比例缩放；物料打印页另选规格时也按比例缩放。</div>
              <label class="sw">裁切边框 <NSwitch v-model:value="tpl.border" size="small" /></label>
            </template>
            <template v-else>
              <div class="row">
                <label class="f">横幅高度 (mm)<NInputNumber v-model:value="tpl.banner_h" :min="12" :max="120" size="small" @focus="commit" /></label>
                <label class="f">横幅底色<NColorPicker v-model:value="tpl.banner_color" size="small" :modes="['hex']" :show-alpha="false" /></label>
              </div>
              <div class="row">
                <label class="f">代码字号 (pt)<NInputNumber v-model:value="tpl.code_font_size" :min="6" :max="14" :step="0.5" size="small" /></label>
              </div>
              <div class="row">
                <label class="sw">行号 <NSwitch v-model:value="tpl.show_line_numbers" size="small" /></label>
                <label class="sw">语法着色 <NSwitch v-model:value="tpl.syntax_color" size="small" /></label>
              </div>
              <div class="field"><label>页脚（每页，留空不印）</label><input v-model="tpl.footer" class="input" placeholder="如：{seat} · {team}" /></div>
              <div class="sub-title">关闭封面时</div>
              <div class="field"><label>一行抬头</label><input v-model="tpl.compact_header" class="input" placeholder="{room} {seat} {team} {file}" /></div>
              <label class="sw">右上角小二维码 <NSwitch v-model:value="tpl.compact_qr" size="small" /></label>
              <div class="text-xs text-ink-3">打印规则里关闭“封面”时，第一页顶部只印这一行抬头。</div>
            </template>
            <div class="sub-title">占位符</div>
            <div class="flex flex-wrap gap-1">
              <button v-for="p in placeholders" :key="p.key" type="button" class="ph" :disabled="!editable" @click="insertPh(p.key)">{{ p.label }} <code>{{ p.key }}</code></button>
            </div>
            <div class="mt-1 text-xs text-ink-3">点击占位符会新建一个文字元素；选中文字元素时插入到该元素。</div>
          </template>
        </div>
      </div>
      <div v-else class="modal-body py-10 text-center text-ink-3">{{ loading ? '加载中…' : '' }}</div>
      <div class="modal-foot">
        <button v-if="editable" type="button" class="btn btn-text btn-sm" :disabled="busy || !tpl" @click="useDefault"><RotateCcw :size="14" />填入默认</button>
        <button v-if="editable && custom" type="button" class="btn btn-text btn-sm text-danger" :disabled="busy" @click="reset">删除自定义</button>
        <div class="right">
          <label v-if="kind === 'print_cover'" class="sw mr-2">预览带封面 <NSwitch v-model:value="withCover" size="small" /></label>
          <button type="button" class="btn" :disabled="!tpl || busy || previewing" @click="pdfPreview"><FileText :size="14" />{{ isReceipt ? '位图预览' : 'PDF 预览' }}</button>
          <button type="button" class="btn" @click="emit('update:show', false)">取消</button>
          <button v-if="editable" type="button" class="btn btn-primary" :disabled="busy || !tpl" @click="save">保存模板</button>
        </div>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.tpl-box { width: min(1240px, calc(100vw - 32px)); max-width: none; }
.tpl-box .modal-head { flex-wrap: wrap; }
.tpl-body { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 18px; }
.left { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.toolbar .sep { width: 1px; height: 20px; background: var(--border); margin: 0 4px; }
.stage-wrap { position: relative; min-height: 360px; border: 1px solid var(--border); border-radius: 10px; background: var(--gray-50); display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 34px 24px 24px; outline: none; overflow: auto; }
.stage-wrap:focus-visible { border-color: var(--brand-200); }
.measure { position: absolute; left: 0; right: 0; top: 0; height: 0; }
.ruler { position: absolute; left: 12px; top: 8px; font-size: 12px; color: var(--text-3); }
.stage { position: relative; flex: none; box-shadow: 0 1px 3px rgba(15, 23, 42, 0.15), 0 0 0 1px rgba(15, 23, 42, 0.06); user-select: none; touch-action: none; }
.stage.border { outline: 1px dashed #b4b4b4; }
.el { position: absolute; cursor: move; box-sizing: border-box; }
.el.ro { cursor: default; }
.el:hover { outline: 1px dashed rgba(51, 112, 255, 0.6); }
.el.sel { outline: 1.5px solid var(--brand-500); z-index: 5; }
.el .txt { width: 100%; height: 100%; display: flex; align-items: center; white-space: nowrap; overflow: hidden; line-height: 1; }
.el .qr { width: 100%; height: 100%; display: block; }
.el .bars { width: 100%; height: 100%; display: flex; }
.el .bars i { display: block; height: 100%; }
.when-tag { position: absolute; right: 0; top: -15px; font-size: 10px; line-height: 14px; padding: 0 4px; border-radius: 3px; background: var(--brand-50); color: var(--brand-700); white-space: nowrap; pointer-events: none; }
.hd { position: absolute; width: 9px; height: 9px; background: #fff; border: 1.5px solid var(--brand-500); border-radius: 2px; z-index: 6; }
.hd.nw { left: -5px; top: -5px; cursor: nwse-resize; }
.hd.n { left: calc(50% - 5px); top: -5px; cursor: ns-resize; }
.hd.ne { right: -5px; top: -5px; cursor: nesw-resize; }
.hd.e { right: -5px; top: calc(50% - 5px); cursor: ew-resize; }
.hd.se { right: -5px; bottom: -5px; cursor: nwse-resize; }
.hd.s { left: calc(50% - 5px); bottom: -5px; cursor: ns-resize; }
.hd.sw { left: -5px; bottom: -5px; cursor: nesw-resize; }
.hd.w { left: -5px; top: calc(50% - 5px); cursor: ew-resize; }
.guide { position: absolute; pointer-events: none; z-index: 8; }
.guide.v { top: -6px; bottom: -6px; width: 0; border-left: 1px solid #f43f5e; }
.guide.h { left: -6px; right: -6px; height: 0; border-top: 1px solid #f43f5e; }
.code-mock { margin-top: 10px; background: #fff; padding: 10px 12px; box-shadow: 0 1px 3px rgba(15, 23, 42, 0.12); opacity: 0.75; }
.code-mock i { display: block; background: var(--gray-100); border-radius: 2px; }
.code-mock span { font-size: 12px; color: var(--text-3); }
.foot-hint { font-size: 12px; }
.panel { border-left: 1px solid var(--border); padding-left: 16px; display: flex; flex-direction: column; gap: 10px; max-height: calc(100vh - 240px); overflow-y: auto; }
.ph-title { display: flex; align-items: center; font-weight: 600; font-size: 14px; }
.sub-title { margin-top: 6px; font-weight: 600; font-size: 13px; }
.grid4 { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.grid4 label, label.f { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--text-3); flex: 1; }
.row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.lbl { font-size: 13px; color: var(--text-2); width: 32px; }
.sw { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: var(--text-2); }
.chip { height: 28px; min-width: 30px; display: inline-grid; place-items: center; border: 1px solid var(--border); border-radius: 6px; background: var(--gray-0); font-size: 13px; color: var(--text-2); }
.chip.on { background: var(--brand-50); border-color: var(--brand-200); color: var(--brand-700); }
.ph { font-size: 12px; padding: 2px 8px; border: 1px dashed var(--line-strong); border-radius: 999px; background: var(--gray-0); color: var(--text-2); }
.ph code { color: var(--brand-600); font-size: 11px; }
.ph:hover:not(:disabled) { border-color: var(--brand-200); color: var(--brand-700); }
.panel :deep(.n-color-picker-trigger__value) { color: transparent; }
textarea.input { height: auto; padding-top: 6px; padding-bottom: 6px; resize: vertical; }
@media (max-width: 900px) { .tpl-body { grid-template-columns: 1fr; } .panel { border-left: 0; padding-left: 0; max-height: none; } }
</style>
