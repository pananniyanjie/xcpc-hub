<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NInputNumber, NSelect } from 'naive-ui'
import { AlertTriangle, CheckCircle2, Download, Eye, PenLine } from 'lucide-vue-next'
import PrintTemplateEditor from '@/components/PrintTemplateEditor.vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { downloadFile, openFile } from '@/app/ui/download'
import { formatDateTimeCN } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §13 物料打印。PDF 由服务端按当前名单和排座生成；“标记已打印”会记入赛前就绪清单。
 * 排座或名单变更后，已打印的物料会提示需要重新打印。
 */
interface Team { id: string; name: string; org_id: string; organization_name: string; room_id: string; seat_code: string; registration_status?: string; members?: string[] }
interface Status { printed_at: string; printed_by: string; spec: Record<string, any> | null }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms, isIndividual } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const teams = ref<Team[]>([])
const status = ref<Record<string, Status>>({})
async function load() {
  if (!cid.value) return
  const [t, st] = await Promise.all([
    api.get<Team[]>(base('/teams')).catch(() => [] as Team[]),
    api.get<Record<string, Status>>(base('/materials-status')).catch(() => ({})),
  ])
  teams.value = (t || []).filter((x) => (x.registration_status || 'approved') === 'approved')
  status.value = st || {}
}
watch(cid, load, { immediate: true })

/* 范围 */
const scope = ref<'all' | 'rooms' | 'orgs'>('all')
const roomIds = ref<string[]>([])
const orgIds = ref<string[]>([])
const roomOptions = computed(() => contest.rooms.map((r) => ({ label: r.name, value: r.id })))
const orgOptions = computed(() => {
  const m = new Map<string, string>()
  for (const t of teams.value) if (t.org_id) m.set(t.org_id, t.organization_name || t.org_id)
  return [...m.entries()].map(([value, label]) => ({ value, label })).sort((a, b) => a.label.localeCompare(b.label, 'zh'))
})
const inScope = computed(() => teams.value.filter((t) => {
  if (scope.value === 'rooms' && roomIds.value.length) return roomIds.value.includes(t.room_id)
  if (scope.value === 'orgs' && orgIds.value.length) return orgIds.value.includes(t.org_id)
  return true
}))
const seated = computed(() => inScope.value.filter((t) => t.seat_code))

/* 桌签规格 */
const sticker = reactive({ preset: '2x5', cols: 2, rows: 5 })
const tplOpen = ref(false)
const canEditTpl = computed(() => session.hasPerm('team.edit') || session.hasPerm('print.manage'))
/** 读取已保存的桌签模板行列，作为默认规格 */
async function loadStickerTpl() {
  if (!cid.value) return
  try {
    const r = await api.get<any>(base('/print-templates/sticker'))
    if (r?.custom) applyTplGrid(r.template)
  } catch { /* 无权限或未配置时沿用预设 */ }
}
function applyTplGrid(t: { cols: number; rows: number }) {
  const key = `${t.cols}x${t.rows}`
  if (key === '2x5' || key === '3x7') sticker.preset = key
  else Object.assign(sticker, { preset: 'custom', cols: t.cols, rows: t.rows })
}
watch(cid, loadStickerTpl, { immediate: true })
const PRESETS = [{ value: '2x5', label: '2×5 大字' }, { value: '3x7', label: '3×7 标准' }, { value: 'custom', label: '自定义' }]
watch(() => sticker.preset, (p) => {
  if (p === '2x5') Object.assign(sticker, { cols: 2, rows: 5 })
  if (p === '3x7') Object.assign(sticker, { cols: 3, rows: 7 })
})

interface Kind { key: string; title: string; spec: string; desc: string; count: () => number; unit: string; perPage: () => number }
const KINDS = computed<Kind[]>(() => [
  { key: 'stickers', title: '桌签', spec: '', desc: `贴在机位上：机位号、${terms.value.entryName}、学校、账号和机位二维码（扫码寻座、换座）。只包含已排座的${terms.value.entry}。`, count: () => seated.value.length, unit: '张', perPage: () => sticker.cols * sticker.rows },
  { key: 'passwords', title: '密码条', spec: 'A4 · 每页 8 条 · 裁切后密封', desc: '评测系统账号和密码，赛前密封发到各机位。', count: () => inScope.value.length, unit: '条', perPage: () => 8 },
  { key: 'roster', title: '门口名单', spec: 'A4 · 每个机房单独起页', desc: `张贴在机房门口，按机位排列。只包含已排座的${terms.value.entry}。`, count: () => seated.value.length, unit: '行', perPage: () => 24 },
  { key: 'signin', title: '签到表', spec: 'A4 · 每页 24 行 · 签字栏', desc: '检录或系统故障时的纸质签到兜底。', count: () => inScope.value.length, unit: '行', perPage: () => 24 },
  { key: 'badges', title: '参赛证', spec: `A4 · 2×4 · 每${isIndividual.value ? '人' : '队'}一张`, desc: `${terms.value.entryName}、学校、机位和身份核验二维码，赛前随参赛包发放。`, count: () => inScope.value.length, unit: '张', perPage: () => 8 },
])
const specText = (k: Kind) => (k.key === 'stickers' ? `A4 · ${sticker.cols}×${sticker.rows} · 不干胶` : k.spec)
const pages = (k: Kind) => Math.ceil(k.count() / Math.max(1, k.perPage()))

function query(k: Kind, inline = false) {
  const q = new URLSearchParams()
  if (k.key === 'stickers') { q.set('cols', String(sticker.cols)); q.set('rows', String(sticker.rows)) }
  if (scope.value === 'rooms' && roomIds.value.length) q.set('room_ids', roomIds.value.join(','))
  if (scope.value === 'orgs' && orgIds.value.length) q.set('org_ids', orgIds.value.join(','))
  if (inline) q.set('inline', '1')
  return base(`/materials/${k.key}?${q.toString()}`)
}
const busy = ref('')
async function preview(k: Kind) {
  busy.value = k.key
  try { await openFile(query(k, true)) } catch (e: any) { toast.error(e?.message || '生成预览失败') } finally { busy.value = '' }
}
async function download(k: Kind) {
  busy.value = k.key
  try { await downloadFile(query(k), `${contest.currentContest?.name || cid.value}_${k.title}.pdf`) } catch (e: any) { toast.error(e?.message || '生成 PDF 失败') } finally { busy.value = '' }
}
async function markPrinted(k: Kind) {
  try {
    await api.post(base('/materials-status'), { kind: k.key, spec: { scope: scope.value, room_ids: roomIds.value, org_ids: orgIds.value, count: k.count(), ...(k.key === 'stickers' ? { cols: sticker.cols, rows: sticker.rows } : {}) } })
    toast.ok(`已记录：${k.title}已打印`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '记录失败')
  }
}
const needsReprint = (k: string) => !!status.value[k]?.spec?.needs_reprint
const staleKinds = computed(() => KINDS.value.filter((k) => needsReprint(k.key)))
const canMark = computed(() => session.hasPerm('team.view'))
</script>

<template>
  <div class="page">
    <PageHeader title="物料打印" crumb="赛前准备" />

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div v-if="staleKinds.length" class="alert alert-warn mb-4">
        <AlertTriangle :size="16" />
        <div>排座或名单在打印后发生了变更，{{ staleKinds.map((k) => k.title).join('、') }}需要重新打印。重新打印后点“标记已打印”。</div>
      </div>

      <div class="card mb-4">
        <div class="card-body flex flex-wrap items-center gap-3">
          <span class="text-[13px] text-ink-3">范围</span>
          <Segmented v-model="scope" :options="[{ value: 'all', label: '全部' }, { value: 'rooms', label: '指定机房' }, { value: 'orgs', label: '指定学校' }]" aria-label="范围" />
          <NSelect class="min-w-[260px]! max-w-[480px]!" v-if="scope === 'rooms'" v-model:value="roomIds" multiple :options="roomOptions" placeholder="选择机房" />
          <NSelect class="min-w-[260px]! max-w-[480px]!" v-if="scope === 'orgs'" v-model:value="orgIds" multiple filterable :options="orgOptions" placeholder="选择学校" />
          <span class="ml-auto text-[13px] text-ink-3">{{ terms.entryCount(inScope.length) }}，其中 {{ seated.length }} {{ terms.unitSuffix }}已排座</span>
        </div>
      </div>

      <div class="mat-grid">
        <div v-for="k in KINDS" :key="k.key" class="card mat">
          <div class="thumb" :class="k.key">
            <template v-if="k.key === 'stickers'"><i v-for="n in Math.min(sticker.cols * sticker.rows, 21)" :key="n" :style="{ width: `calc(${100 / sticker.cols}% - 4px)` }" /></template>
            <template v-else-if="k.key === 'passwords'"><i v-for="n in 8" :key="n" /></template>
            <template v-else-if="k.key === 'badges'"><i v-for="n in 8" :key="n" /></template>
            <template v-else><b /><i v-for="n in 9" :key="n" /></template>
          </div>
          <div class="body">
            <div class="flex items-center justify-between gap-2">
              <h3>{{ k.title }}</h3>
              <span v-if="needsReprint(k.key)" class="tag tag-warn">需重新打印</span>
              <span v-else-if="status[k.key]" class="tag tag-ok"><CheckCircle2 :size="12" />已打印</span>
            </div>
            <div class="text-xs text-ink-3">{{ specText(k) }}</div>
            <p>{{ k.desc }}</p>
            <div v-if="k.key === 'stickers'" class="mb-2">
              <div class="flex items-center gap-2">
                <Segmented v-model="sticker.preset" :options="PRESETS" aria-label="桌签规格" />
                <button type="button" class="btn btn-text btn-sm ml-auto" @click="tplOpen = true"><PenLine :size="14" />编辑模板</button>
              </div>
              <div v-if="sticker.preset === 'custom'" class="mt-2 flex items-center gap-2 text-[13px]">
                <NInputNumber class="w-[96px]!" v-model:value="sticker.cols" :min="1" :max="6" size="small" />列 ×
                <NInputNumber class="w-[96px]!" v-model:value="sticker.rows" :min="1" :max="12" size="small" />行
              </div>
            </div>
            <div class="text-[13px]"><b class="num">{{ k.count() }}</b> {{ k.unit }} · 约 <span class="num">{{ pages(k) }}</span> 页</div>
            <div v-if="status[k.key]" class="text-xs text-ink-3">{{ status[k.key].printed_by }} 于 {{ formatDateTimeCN(status[k.key].printed_at) }} 标记已打印</div>
            <div class="mt-auto flex flex-wrap gap-2 pt-2">
              <button type="button" class="btn btn-sm" :disabled="busy === k.key || !k.count()" @click="preview(k)"><Eye :size="14" />预览</button>
              <button type="button" class="btn btn-sm btn-primary" :disabled="busy === k.key || !k.count()" @click="download(k)"><Download :size="14" />下载 PDF</button>
              <button v-if="canMark" type="button" class="btn btn-sm btn-text" :disabled="!k.count()" @click="markPrinted(k)">标记已打印</button>
            </div>
          </div>
        </div>
      </div>
    </template>
    <PrintTemplateEditor v-model:show="tplOpen" :cid="cid" kind="sticker" :can-edit="canEditTpl" @saved="applyTplGrid" />
  </div>
</template>

<style scoped>
.mat-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 16px; }
.mat { display: flex; flex-direction: column; overflow: hidden; }
.mat .body { flex: 1; display: flex; flex-direction: column; gap: 6px; padding: 14px 16px 16px; }
.mat h3 { margin: 0; font-size: 15px; font-weight: 600; }
.mat p { margin: 0; font-size: 13px; color: var(--text-2); line-height: 1.55; }
.thumb { height: 120px; background: var(--gray-25); border-bottom: 1px solid var(--border); padding: 12px 70px; display: flex; flex-wrap: wrap; gap: 4px; align-content: flex-start; overflow: hidden; }
.thumb i { display: block; height: 12px; border-radius: 2px; background: var(--brand-100); border: 1px solid var(--brand-200); flex: none; }
.thumb.passwords i { width: calc(50% - 2px); height: 20px; border-style: dashed; }
.thumb.badges i { width: calc(50% - 2px); height: 20px; background: var(--brand-50); border-top: 5px solid var(--brand-500); }
.thumb.roster i, .thumb.signin i { width: 100%; height: 7px; background: var(--gray-100); border-color: var(--border); }
.thumb b { display: block; width: 60%; height: 9px; margin: 0 auto 4px; background: var(--text-4); border-radius: 2px; }
</style>
