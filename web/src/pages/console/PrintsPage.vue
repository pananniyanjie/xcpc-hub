<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { NCheckbox, NDrawer, NDrawerContent, NInput, NInputNumber, NModal, NSwitch } from 'naive-ui'
import { Download, FileText, PenLine, RefreshCw, RotateCcw, Search, Settings, X } from 'lucide-vue-next'
import PrintTemplateEditor from '@/components/PrintTemplateEditor.vue'
import { useListSelection } from '@/app/ui/useListSelection'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { formatDateTimeCN } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import { downloadXlsx, openFile } from '@/app/ui/download'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §7 代码打印。状态由系统流转：排队 → 已打印（打印站回执）→ 已送达（志愿者扫码核销）；取消的任务不计入页数配额。
 */
interface Job {
  id: string; team_id: string; team_name: string; room_id: string; room_name: string; seat_code: string; filename: string; language: string
  page_count: number; status: string; reprint_count: number; created_at: string; printed_at: string; delivered_at: string; pdf_url: string; team_used_pages: number
}
interface Printer { client_id: string; name: string; type: string; online: boolean; paper_out: boolean; paused: boolean; queue: number }
interface Station { room_id: string; room_name: string; backlog: number; printers: Printer[] }
interface Cfg { max_team_pages: number; max_single_pages: number; cover_page: boolean; cooldown_sec: number }

const contest = useContestStore()
const realtime = useRealtimeStore()
const session = useSessionStore()
const { terms } = useTerms()
const toast = useToast()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const canManage = computed(() => session.hasPerm('print.manage'))

const jobs = ref<Job[]>([])
const stations = ref<Station[]>([])
const cfg = ref<Cfg>({ max_team_pages: 20, max_single_pages: 10, cover_page: true, cooldown_sec: 0 })
const loaded = ref(false)
async function load() {
  if (!cid.value) return
  try {
    const r = await api.get<{ jobs: Job[]; stations: Station[]; config: Cfg }>(base('/prints/board'))
    jobs.value = r.jobs || []
    stations.value = r.stations || []
    cfg.value = r.config
    loaded.value = true
  } catch (e: any) {
    if (!loaded.value) toast.error(e?.message || '读取打印队列失败')
  }
}
let pending: ReturnType<typeof setTimeout> | null = null
const scheduleLoad = () => { if (!pending) pending = setTimeout(() => { pending = null; load() }, 400) }
watch(cid, () => { loaded.value = false; load() }, { immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
let off: (() => void) | null = null
onMounted(() => {
  off = realtime.on('print', scheduleLoad)
  timer = setInterval(() => { if (!document.hidden) load() }, 15000)
})
onBeforeUnmount(() => { off?.(); clearInterval(timer); if (pending) clearTimeout(pending) })

const STATUS: Record<string, { t: string; cls: string }> = {
  QUEUED: { t: '排队', cls: 'status warn' }, PRINTING: { t: '打印中', cls: 'status info' }, PRINTED: { t: '已打印', cls: 'status info' },
  DELIVERED: { t: '已送达', cls: 'status ok' }, FAILED: { t: '失败', cls: 'status danger' }, REJECTED: { t: '已取消', cls: 'status' },
}
const tab = ref('all')
const keyword = ref('')
const counts = computed(() => ({
  all: jobs.value.length,
  QUEUED: jobs.value.filter((j) => j.status === 'QUEUED').length,
  PRINTED: jobs.value.filter((j) => j.status === 'PRINTED').length,
  DELIVERED: jobs.value.filter((j) => j.status === 'DELIVERED').length,
  REJECTED: jobs.value.filter((j) => j.status === 'REJECTED' || j.status === 'FAILED').length,
}))
const TABS = computed(() => [
  { value: 'all', label: `全部 ${counts.value.all}` }, { value: 'QUEUED', label: `排队 ${counts.value.QUEUED}` }, { value: 'PRINTED', label: `已打印 ${counts.value.PRINTED}` },
  { value: 'DELIVERED', label: `已送达 ${counts.value.DELIVERED}` }, { value: 'REJECTED', label: `取消 / 失败 ${counts.value.REJECTED}` },
])
const shown = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return jobs.value.filter((j) => {
    if (tab.value === 'REJECTED' ? !(j.status === 'REJECTED' || j.status === 'FAILED') : tab.value !== 'all' && j.status !== tab.value) return false
    return !q || [j.seat_code, j.team_name, j.filename, j.room_name].some((v) => (v || '').toLowerCase().includes(q))
  })
})
const { page: pgPage, size: pgSize, paged: pgRows } = usePager(shown, 'prints')
const sel = useListSelection(shown, pgRows, (j: Job) => j.id)
watch(jobs, () => sel.prune())
function exportJobs() {
  const list = sel.rows.value.length ? sel.rows.value : shown.value
  downloadXlsx(`代码打印-${contest.currentContest?.short_code || ''}`, ['机房', '机位', terms.value.entryName, '文件名', '语言', '页数', '状态', '重打次数', '提交时间', '打印时间', '送达时间'],
    list.map((j) => [j.room_name, j.seat_code === 'UNASSIGNED' ? '' : j.seat_code, j.team_name || j.team_id, j.filename, j.language, j.page_count, STATUS[j.status]?.t || j.status, j.reprint_count, formatDateTimeCN(j.created_at), j.printed_at ? formatDateTimeCN(j.printed_at) : '', j.delivered_at ? formatDateTimeCN(j.delivered_at) : '']),
    { sheet: '代码打印', contestId: cid.value })
    .then(() => toast.ok(`已导出 ${list.length} 条`))
    .catch((e: any) => toast.error(e?.message || '导出失败'))
}
const bulkBusy = ref(false)
async function bulk(action: 'reprint' | 'cancel') {
  const list = sel.rows.value.filter((j) => (action === 'reprint' ? j.status !== 'REJECTED' : j.status === 'QUEUED'))
  if (!list.length) return toast.warn(action === 'reprint' ? '所选任务都已取消' : '只有排队中的任务可以取消')
  if (!window.confirm(action === 'reprint' ? `重新打印 ${list.length} 个任务？` : `取消 ${list.length} 个排队中的任务？页数不计入配额。`)) return
  bulkBusy.value = true
  let ok = 0
  for (const j of list) {
    try { await api.post(base(`/prints/${encodeURIComponent(j.id)}/${action}`), action === 'cancel' ? { reason: '批量取消' } : {}); ok++ } catch { /* 跳过失败项 */ }
  }
  bulkBusy.value = false
  toast.ok(action === 'reprint' ? `已重新下发 ${ok} 个` : `已取消 ${ok} 个`)
  sel.clear()
  await load()
}
const totalPages = computed(() => jobs.value.filter((j) => j.status !== 'REJECTED').reduce((a, j) => a + j.page_count, 0))
const timeText = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
function stationState(st: Station) {
  if (!st.printers.length) return { cls: 'status', t: '无打印机' }
  if (!st.printers.some((p) => p.online)) return { cls: 'status danger', t: '离线' }
  if (st.printers.some((p) => p.paper_out)) return { cls: 'status danger', t: '缺纸' }
  if (st.printers.every((p) => p.paused)) return { cls: 'status warn', t: '已暂停' }
  return { cls: 'status ok', t: '正常' }
}

function openPdf(j: Job) { openFile(j.pdf_url).catch((e: any) => toast.error(e?.message || '打开 PDF 失败')) }
async function reprint(j: Job) {
  try {
    await api.post(base(`/prints/${encodeURIComponent(j.id)}/reprint`), {})
    toast.ok(`已重新下发到 ${j.room_name || '打印站'}`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '重打失败')
  }
}
const cancel = reactive({ open: false, j: null as Job | null, reason: '' })
async function doCancel() {
  if (!cancel.j) return
  try {
    await api.post(base(`/prints/${encodeURIComponent(cancel.j.id)}/cancel`), { reason: cancel.reason.trim() })
    toast.ok(`已取消，页数不计入${terms.value.thisEntry}配额`)
    cancel.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '取消失败')
  }
}

/* 规则设置 */
const rules = reactive({ open: false, busy: false, v: { max_team_pages: 20, max_single_pages: 10, cover_page: true, cooldown_sec: 0 } as Cfg })
const tplOpen = ref(false)
function openRules() { rules.v = { ...cfg.value }; rules.open = true }
const rulesError = computed(() => {
  const v = rules.v
  if (!v.max_team_pages || v.max_team_pages < 1) return `${terms.value.perEntry}页数上限至少 1 页`
  if (!v.max_single_pages || v.max_single_pages < 1) return '单次页数上限至少 1 页'
  if (v.max_single_pages > v.max_team_pages) return `单次上限不能大于${terms.value.perEntry}上限`
  return ''
})
async function saveRules() {
  if (rulesError.value) return
  rules.busy = true
  try {
    cfg.value = await api.put<Cfg>(base('/print-config'), rules.v)
    toast.ok('打印规则已保存，对之后提交的任务生效')
    rules.open = false
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    rules.busy = false
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="代码打印" crumb="赛中运行">
      <template #actions>
        <span class="text-[13px] text-ink-3">{{ terms.perEntry }} {{ cfg.max_team_pages }} 页 · 单次 {{ cfg.max_single_pages }} 页{{ cfg.cover_page ? ' · 带封面' : '' }}</span>
        <button v-if="canManage" type="button" class="btn" :disabled="!cid" @click="tplOpen = true"><PenLine :size="15" />打印模板</button>
        <button v-if="canManage" type="button" class="btn" :disabled="!cid" @click="openRules"><Settings :size="15" />规则设置</button>
        <button type="button" class="btn" :disabled="!cid" @click="load"><RefreshCw :size="15" />刷新</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div class="card mb-4">
        <div class="card-header"><h3>打印站</h3><span class="text-[13px] text-ink-3">共 {{ jobs.length }} 个任务 · {{ totalPages }} 页</span></div>
        <div v-if="stations.length" class="stations">
          <div v-for="st in stations" :key="st.room_id" class="station">
            <div class="flex items-center justify-between gap-2"><b class="truncate">{{ st.room_name }}</b><span :class="stationState(st).cls">{{ stationState(st).t }}</span></div>
            <div class="text-xs text-ink-3">打印机 {{ st.printers.filter((p) => p.online).length }}/{{ st.printers.length }} 在线<template v-if="st.backlog"> · 排队 {{ st.backlog }} 个</template></div>
          </div>
        </div>
        <div v-else class="py-6 text-center text-[13px] text-ink-3">还没有打印站连接。打印站在“气球派送”页可暂停 / 恢复。</div>
      </div>

      <div class="card">
        <div class="flex flex-wrap items-center gap-2 px-4 py-3">
          <Segmented v-model="tab" :options="TABS" aria-label="状态" />
          <template v-if="sel.selected.value.length && canManage">
            <span class="ml-2 text-[13px] text-ink-3">已选 {{ sel.selected.value.length }}</span>
            <button type="button" class="btn btn-sm" :disabled="bulkBusy" @click="bulk('reprint')"><RotateCcw :size="14" />重打</button>
            <button type="button" class="btn btn-sm btn-danger-ghost" :disabled="bulkBusy" @click="bulk('cancel')"><X :size="14" />取消任务</button>
            <button type="button" class="btn btn-text btn-sm" @click="sel.clear()">取消选择</button>
          </template>
          <NInput v-model:value="keyword" clearable :placeholder="`搜索机位、${terms.entryName}、文件名`" class="ml-auto w-[240px]!">
            <template #prefix><Search :size="15" class="text-ink-4" /></template>
          </NInput>
          <button type="button" class="btn btn-sm" :disabled="!shown.length" @click="exportJobs"><Download :size="14" />{{ sel.selected.value.length ? `导出所选 ${sel.selected.value.length}` : '导出 Excel' }}</button>
        </div>
        <table class="table">
          <thead><tr><th class="w-[40px]!"><NCheckbox :checked="sel.pageAll.value" :indeterminate="sel.pageSome.value" @update:checked="sel.togglePage" /></th><th>机位</th><th>{{ terms.entry }}</th><th>文件名</th><th>页数</th><th>状态</th><th>提交时间</th><th /></tr></thead>
          <tbody>
            <tr v-for="j in pgRows" :key="j.id">
              <td><NCheckbox :checked="sel.isSelected(j)" @update:checked="(v: boolean) => sel.toggle(j, v)" /></td>
              <td class="num">{{ j.seat_code && j.seat_code !== 'UNASSIGNED' ? j.seat_code : '未排座' }}<div class="secondary-text">{{ j.room_name }}</div></td>
              <td class="primary-text">{{ j.team_name || j.team_id }}<div class="secondary-text">已用 {{ j.team_used_pages }}/{{ cfg.max_team_pages }} 页</div></td>
              <td class="mono">{{ j.filename }}<div class="secondary-text">{{ j.language }}</div></td>
              <td class="num">{{ j.page_count }}</td>
              <td>
                <span :class="STATUS[j.status]?.cls || 'status'">{{ STATUS[j.status]?.t || j.status }}</span>
                <span v-if="j.reprint_count" class="ml-1 text-xs text-ink-3">重打 {{ j.reprint_count }} 次</span>
              </td>
              <td class="num text-ink-3" :title="formatDateTimeCN(j.created_at)">{{ timeText(j.created_at) }}</td>
              <td class="cell-actions">
                <button type="button" class="btn btn-text btn-sm" @click="openPdf(j)"><FileText :size="14" />预览</button>
                <button v-if="canManage && j.status !== 'REJECTED'" type="button" class="btn btn-text btn-sm" @click="reprint(j)"><RotateCcw :size="14" />重打</button>
                <button v-if="canManage && j.status === 'QUEUED'" type="button" class="btn btn-text btn-sm text-danger" @click="cancel.j = j; cancel.reason = ''; cancel.open = true"><X :size="14" />取消</button>
              </td>
            </tr>
            <tr v-if="loaded && !shown.length"><td colspan="8" class="py-10 text-center text-ink-3">{{ jobs.length ? '没有符合条件的任务' : '选手在考试端提交打印后，任务会出现在这里' }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="shown.length > 20" class="flex items-center justify-between border-t border-line px-4 py-3">
        <span class="text-[13px] text-ink-3">共 {{ shown.length }} 条</span>
        <ListPager v-model:page="pgPage" v-model:size="pgSize" :total="shown.length" />
      </div>
    </template>

    <NModal v-model:show="cancel.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>取消 {{ cancel.j?.seat_code }} 的打印任务？</h3><p>取消后页数退回{{ terms.thisEntry }}配额。如果打印站已收到任务（例如缺纸暂停中），恢复后仍可能打出，请提醒打印站人员丢弃。</p></div></div>
        <div class="modal-body"><div class="field"><label>原因（选填）</label><input v-model="cancel.reason" class="input" placeholder="如：选手要求撤回" /></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="cancel.open = false">返回</button><button type="button" class="btn btn-danger" @click="doCancel">取消任务</button></div></div>
      </div>
    </NModal>

    <PrintTemplateEditor v-model:show="tplOpen" :cid="cid" kind="print_cover" :can-edit="canManage" />

    <NDrawer v-model:show="rules.open" width="min(480px, 100vw)" placement="right">
      <NDrawerContent title="打印规则" closable>
        <div class="form">
          <div class="field"><label>{{ terms.perEntry }}页数上限</label><NInputNumber v-model:value="rules.v.max_team_pages" :min="1" :max="500" /><span class="hint">整场比赛累计，取消的任务不计入</span></div>
          <div class="field"><label>单次页数上限</label><NInputNumber v-model:value="rules.v.max_single_pages" :min="1" :max="200" /><span class="hint">超过时考试端提示选手拆分后再提交</span></div>
          <div class="field"><label>两次提交最短间隔（秒）</label><NInputNumber v-model:value="rules.v.cooldown_sec" :min="0" :max="3600" /><span class="hint">0 表示不限制</span></div>
          <div class="field">
            <label class="flex items-center justify-between">打印封面 <NSwitch v-model:value="rules.v.cover_page" /></label>
            <span class="hint">封面印有大号机位号和扫码核销二维码，方便志愿者分拣；关闭后只在第一页顶部保留一行机位和小二维码</span>
          </div>
        </div>
        <template #footer>
          <span v-if="rulesError" class="mr-auto text-xs text-danger">{{ rulesError }}</span>
          <button type="button" class="btn" @click="rules.open = false">取消</button>
          <button type="button" class="btn btn-primary ml-2" :disabled="rules.busy || !!rulesError" @click="saveRules">保存</button>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.stations { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; padding: 12px 16px 16px; }
.station { border: 1px solid var(--border); border-radius: 10px; padding: 10px 12px; display: flex; flex-direction: column; gap: 4px; background: var(--bg-surface); }
</style>
