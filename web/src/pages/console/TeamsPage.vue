<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { useRoute, useRouter } from 'vue-router'
import { NCheckbox, NDropdown, NModal, NPopselect, NSelect } from 'naive-ui'
import {
  AlertTriangle, ArrowRight, Check, ChevronDown, ChevronLeft, Download, FileText, Grid3x3, MoreHorizontal,
  Info, Plus, Search, Trash2, Upload, X,
} from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { downloadXlsx } from '@/app/ui/download'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/** 原型 console-teams.html：统计 + 筛选列表 + 审核 + 导入向导（上传 → 预检就地修正 → 完成）。 */
interface Team {
  id: string; name: string; organization_name: string; org_id: string; department_name: string; class_name: string
  coach_name: string; coach_user_id: string; is_star: boolean; is_girl_team: boolean; is_freshman: boolean
  checkin_stage: string; registration_status: string; participation_way: string
  seat_code: string; room_id: string; members: string[]; member_nos: string[]
}
interface ImportRow {
  row_no: number; name: string; school: string; department: string; class_name: string; coach: string
  members: string[]; way: string; is_star: boolean; is_girl: boolean; is_freshman: boolean
}
interface Checked { row_no: number; row: ImportRow; valid: boolean; errors: string[]; hints: string[]; org_action?: string }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()
const { isIndividual, terms } = useTerms()
const cidPath = () => `/api/v1/contests/${encodeURIComponent(contest.currentContestId)}`

const teams = ref<Team[]>([])
const loading = ref(false)
const regEndAt = ref('')
async function load() {
  if (!contest.currentContestId) return
  loading.value = true
  try {
    const [list, st] = await Promise.all([
      api.get<Team[]>(`${cidPath()}/teams`),
      session.hasPerm('contest.edit') ? api.get<any>(`${cidPath()}/setup-stats`).catch(() => null) : Promise.resolve(null),
    ])
    teams.value = Array.isArray(list) ? list : []
    regEndAt.value = st?.registration?.end_at || ''
  } catch (e: any) {
    toast.error(e?.message || `读取${terms.value.entry}失败`)
  } finally {
    loading.value = false
  }
}
watch(() => contest.currentContestId, load, { immediate: true })

/* ---------- 统计 ---------- */
const CHECKED = new Set(['COUNTDOWN_LOCKED', 'RUNNING'])
const regOf = (t: Team) => t.registration_status || 'approved'
const stats = computed(() => {
  const all = teams.value
  const approved = all.filter((t) => regOf(t) === 'approved')
  return {
    total: all.length,
    orgs: new Set(all.map((t) => t.organization_name).filter(Boolean)).size,
    approved: approved.length,
    pending: all.filter((t) => regOf(t) === 'pending').length,
    rejected: all.filter((t) => regOf(t) === 'rejected').length,
    seated: approved.filter((t) => t.seat_code).length,
    checked: approved.filter((t) => CHECKED.has(t.checkin_stage)).length,
  }
})
const pct = (a: number, b: number) => (b ? Math.round((a / b) * 100) : 0)
const regEndText = computed(() => {
  const t = Date.parse(regEndAt.value)
  return t ? new Date(t).toLocaleString('zh-CN', { month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }) : ''
})

/* ---------- 筛选 ---------- */
const keyword = ref('')
const fOrg = ref<string | null>(null)
const fReg = ref<string | null>(typeof route.query.status === 'string' ? route.query.status : null)
const fCheck = ref<string | null>(null)
const fTag = ref<string | null>(null)
const fRoom = ref<string | null>(null)
const REG_LABEL: Record<string, string> = { approved: '已通过', pending: '待审核', rejected: '已退回' }
const CHECK_LABEL: Record<string, string> = { none: '未签到', COUNTDOWN_LOCKED: '已签到', RUNNING: '比赛中' }
const TAG_LABEL = computed<Record<string, string>>(() => ({ girl: terms.value.girlTag, star: terms.value.starTag, freshman: terms.value.freshmanTag, online: '线上参赛' }))
const orgOptions = computed(() => [...new Set(teams.value.map((t) => t.organization_name).filter(Boolean))].sort((a, b) => a.localeCompare(b, 'zh')).map((v) => ({ value: v, label: v })))
const roomOptions = computed(() => contest.rooms.map((r: any) => ({ value: r.id, label: r.name || r.id })))
const roomName = (id: string | null) => contest.rooms.find((r: any) => r.id === id)?.name || id || ''
const checkKey = (t: Team) => (CHECKED.has(t.checkin_stage) ? t.checkin_stage : 'none')
function hasTag(t: Team, tag: string) {
  return tag === 'girl' ? t.is_girl_team : tag === 'star' ? t.is_star : tag === 'freshman' ? t.is_freshman : t.participation_way === 'online'
}
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return teams.value.filter((t) => {
    if (fOrg.value && t.organization_name !== fOrg.value) return false
    if (fReg.value && regOf(t) !== fReg.value) return false
    if (fCheck.value && (regOf(t) !== 'approved' || checkKey(t) !== fCheck.value)) return false
    if (fTag.value && !hasTag(t, fTag.value)) return false
    if (fRoom.value && t.room_id !== fRoom.value) return false
    if (!q) return true
    return [t.name, t.organization_name, t.coach_name, t.seat_code, ...(t.members || []), ...(t.member_nos || [])].some((v) => String(v || '').toLowerCase().includes(q))
  })
})
const { page, size: pageSize, paged } = usePager(filtered, 'teams')
watch([keyword, fOrg, fReg, fCheck, fTag, fRoom], () => {
  page.value = 1
  selected.value = []
})
watch(fReg, (v) => router.replace({ query: { ...route.query, status: v || undefined } }))

/* ---------- 选择与审核 ---------- */
const selected = ref<string[]>([])
const pageAllChecked = computed(() => paged.value.length > 0 && paged.value.every((t) => selected.value.includes(t.id)))
function togglePage(v: boolean) {
  const ids = paged.value.map((t) => t.id)
  selected.value = v ? [...new Set([...selected.value, ...ids])] : selected.value.filter((id) => !ids.includes(id))
}
function toggleOne(id: string, v: boolean) {
  selected.value = v ? [...selected.value, id] : selected.value.filter((x) => x !== id)
}
const selectedPending = computed(() => selected.value.filter((id) => teams.value.find((t) => t.id === id && regOf(t) === 'pending')))

async function approve(ids: string[]) {
  if (!ids.length) return
  try {
    await api.post(`${cidPath()}/teams/approve`, { team_ids: ids, status: 'approved' })
    teams.value.forEach((t) => { if (ids.includes(t.id)) t.registration_status = 'approved' })
    selected.value = selected.value.filter((id) => !ids.includes(id))
    toast.ok(ids.length > 1 ? `已通过 ${ids.length} 条报名` : '已通过报名')
  } catch (e: any) {
    toast.error(e?.message || '审核失败')
  }
}
const REJECT_REASONS = computed(() => {
  const who = terms.value.members || terms.value.entry
  return [`${who}学号与学籍不符`, `${who}信息不完整`, '超过本校名额', '其他']
})
const reject = reactive({ open: false, team: null as Team | null, reason: REJECT_REASONS.value[0], note: '', busy: false })
function openReject(t: Team) {
  Object.assign(reject, { open: true, team: t, reason: REJECT_REASONS.value[0], note: '', busy: false })
}
async function doReject() {
  if (!reject.team) return
  if (reject.reason === '其他' && !reject.note.trim()) {
    toast.warn('请填写退回原因')
    return
  }
  reject.busy = true
  const reason = reject.reason === '其他' ? reject.note.trim() : reject.reason + (reject.note.trim() ? `：${reject.note.trim()}` : '')
  try {
    await api.post(`${cidPath()}/teams/approve`, { team_ids: [reject.team.id], status: 'rejected', reason })
    reject.team.registration_status = 'rejected'
    reject.open = false
    toast.ok('已退回报名，原因已记录')
  } catch (e: any) {
    toast.error(e?.message || '退回失败')
  } finally {
    reject.busy = false
  }
}

/* ---------- 批量设置标签与分组 ---------- */
type Tri = 'keep' | 'yes' | 'no'
const batch = reactive({
  open: false, busy: false, way: 'keep' as 'keep' | 'offline' | 'online', star: 'keep' as Tri, girl: 'keep' as Tri, fresh: 'keep' as Tri,
  addGroup: null as string | null, groups: [] as Array<{ type: string; key: string; label: string; children: Array<{ value: string; label: string }> }>,
})
async function openBatch() {
  Object.assign(batch, { open: true, busy: false, way: 'keep', star: 'keep', girl: 'keep', fresh: 'keep', addGroup: null })
  try {
    const dims = await api.get<any[]>(`${cidPath()}/group-dimensions`)
    batch.groups = (dims || []).filter((d) => !d.is_builtin && (d.values || []).length).map((d) => ({
      type: 'group', key: d.id, label: d.name, children: d.values.map((v: any) => ({ value: v.id, label: `${d.name} · ${v.name}` })),
    }))
  } catch {
    batch.groups = []
  }
}
async function applyBatch() {
  const body: Record<string, unknown> = { team_ids: selected.value }
  if (batch.way !== 'keep') body.participation_way = batch.way
  if (batch.star !== 'keep') body.is_star = batch.star === 'yes'
  if (batch.girl !== 'keep') body.is_girl_team = batch.girl === 'yes'
  if (batch.fresh !== 'keep') body.is_freshman = batch.fresh === 'yes'
  if (batch.addGroup) body.add_group_id = batch.addGroup
  if (Object.keys(body).length === 1) {
    toast.warn('没有要修改的项')
    return
  }
  if (batch.way === 'online' && !window.confirm(`设为线上参赛会释放这些${terms.value.entry}已分配的机位，确定继续？`)) return
  batch.busy = true
  try {
    const res = await api.put<any>(`${cidPath()}/teams/batch-groups`, body)
    batch.open = false
    toast.ok(`已更新 ${res.updated_count} ${terms.value.unitSuffix}${res.released_seats ? `，释放机位 ${res.released_seats} 个` : ''}`)
    selected.value = []
    await load()
  } catch (e: any) {
    toast.error(e?.message || '批量设置失败')
  } finally {
    batch.busy = false
  }
}

/* ---------- 添加 / 编辑 ---------- */
const edit = reactive({
  open: false, isNew: true, busy: false, id: '', name: '', org: '', dept: '', cls: '', coach: '',
  members: [] as Array<{ name: string; sno: string }>, is_star: false, is_girl: false, is_freshman: false,
})
const sizeMax = computed(() => (isIndividual.value ? 1 : Number(contest.currentContest?.team_size_max || 3)))
function openEdit(t?: Team) {
  Object.assign(edit, {
    open: true, isNew: !t, busy: false, id: t?.id || '', name: t?.name || '', org: t?.organization_name || '',
    dept: t?.department_name || '', cls: t?.class_name || '', coach: t?.coach_name || '',
    members: t ? t.members.map((m, i) => ({ name: m, sno: t.member_nos?.[i] || '' })) : [{ name: '', sno: '' }],
    is_star: t?.is_star || false, is_girl: t?.is_girl_team || false, is_freshman: t?.is_freshman || false,
  })
  if (!edit.members.length) edit.members.push({ name: '', sno: '' })
}
async function saveEdit() {
  const members = edit.members.filter((m) => m.name.trim())
  const name = isIndividual.value ? members[0]?.name.trim() || edit.name.trim() : edit.name.trim()
  if (!name) {
    toast.warn(`请填写${terms.value.entryName}`)
    return
  }
  if (members.length > sizeMax.value) {
    toast.warn(`${terms.value.members || '选手'}不能超过 ${sizeMax.value} 人`)
    return
  }
  edit.busy = true
  try {
    await api.post(`${cidPath()}/teams`, {
      id: edit.id || `T${Date.now().toString(36).toUpperCase()}`,
      name,
      organization_name: edit.org.trim(),
      department_name: edit.dept.trim(),
      class_name: edit.cls.trim(),
      coach_name: edit.coach.trim(),
      members: members.map((m) => m.name.trim()),
      student_nos: members.map((m) => m.sno.trim()),
      is_star: edit.is_star,
      is_girl_team: edit.is_girl,
      is_freshman: edit.is_freshman,
    })
    edit.open = false
    toast.ok(edit.isNew ? `${terms.value.entry}已添加` : '已保存修改')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    edit.busy = false
  }
}
async function removeTeam(t: Team) {
  if (!window.confirm(`确定删除“${t.name}”？${isIndividual.value ? '' : `${terms.value.members}、`}分组和排座会一并删除，无法恢复。`)) return
  try {
    await api.del(`${cidPath()}/teams/${encodeURIComponent(t.id)}`)
    teams.value = teams.value.filter((x) => x.id !== t.id)
    toast.ok(`已删除“${t.name}”`)
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}
async function batchAction(action: 'delete' | 'unseat') {
  const ids = selected.value.slice()
  if (!ids.length) return
  const msg = action === 'delete'
    ? `删除已选的 ${terms.value.entryCount(ids.length)}？${isIndividual.value ? '' : `${terms.value.members}、`}分组和排座会一并删除，无法恢复。`
    : `解除已选 ${terms.value.entryCount(ids.length)}的排座？已打印的桌签需要重新打印。`
  if (!window.confirm(msg)) return
  try {
    const r = await api.post<{ affected: number }>(`${cidPath()}/teams/batch-action`, { action, team_ids: ids })
    toast.ok(action === 'delete' ? `已删除 ${r.affected} 条` : `已解除 ${r.affected} 条排座`)
    selected.value = []
    await load()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
function rowMenu(t: Team) {
  const opts: any[] = []
  if (session.hasPerm('team.edit')) opts.push({ key: 'edit', label: '编辑' })
  if (session.hasPerm('team.approve') && regOf(t) === 'approved') opts.push({ key: 'reject', label: '退回报名' })
  if (session.hasPerm('team.approve') && regOf(t) === 'rejected') opts.push({ key: 'approve', label: '恢复为已通过' })
  if (session.hasPerm('team.edit')) opts.push({ type: 'divider', key: 'd' }, { key: 'delete', label: '删除', props: { style: 'color: var(--danger)' } })
  return opts
}
function onRowMenu(key: string, t: Team) {
  if (key === 'edit') openEdit(t)
  else if (key === 'reject') openReject(t)
  else if (key === 'approve') approve([t.id])
  else if (key === 'delete') removeTeam(t)
}

/* ---------- 导出 ---------- */
function csvCell(v: unknown) {
  const s = String(v ?? '')
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}
function saveFile(name: string, content: BlobPart, type = 'text/csv;charset=utf-8') {
  const url = URL.createObjectURL(new Blob([content], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
function exportList() {
  const list = selected.value.length ? teams.value.filter((t) => selected.value.includes(t.id)) : filtered.value
  const head = [terms.value.entryName, '学校', '院系', '班级', '教练', terms.value.members || terms.value.entry, '学号', '标签', '机房', '机位', '检录', '报名']
  const rows = list.map((t) => [
    t.name, t.organization_name, t.department_name, t.class_name, t.coach_name, t.members.join('、'), (t.member_nos || []).filter(Boolean).join('、'),
    ['girl', 'star', 'freshman', 'online'].filter((k) => hasTag(t, k)).map((k) => TAG_LABEL.value[k]).join('、'),
    roomName(t.room_id), t.seat_code, CHECK_LABEL[checkKey(t)], REG_LABEL[regOf(t)],
  ])
  downloadXlsx(`${contest.currentContest?.short_code || 'teams'}-名单`, head, rows, { sheet: '参赛名单', contestId: contest.currentContestId })
    .then(() => toast.ok(`已导出 ${list.length} 条`))
    .catch((e: any) => toast.error(e?.message || '导出失败'))
}

/* ---------- 导入向导 ---------- */
const imp = reactive({
  open: false, step: 1 as 1 | 2 | 3, busy: false, dragging: false,
  file: null as File | null, fileName: '', size: 0, columns: [] as Array<{ header: string; field: string }>, recognized: 0,
  rows: [] as ImportRow[], checked: [] as Checked[], imported: 0, createdOrgs: 0, mergedRows: 0, skipped: [] as Checked[],
  copyFrom: null as string | null, copySeats: true,
})
const otherContests = computed(() => contest.contests.filter((c: any) => c.id !== contest.currentContestId).map((c: any) => ({
  value: c.id, label: `${c.name}${c.team_count != null ? `（${c.team_count} ${terms.value.unitSuffix}${terms.value.entry}）` : ''}`,
})))
function openImport() {
  Object.assign(imp, { open: true, step: 1, busy: false, file: null, fileName: '', size: 0, columns: [], recognized: 0, rows: [], checked: [], imported: 0, skipped: [], copyFrom: null })
}
const fileInput = ref<HTMLInputElement | null>(null)
async function pickFile(f: File | undefined | null) {
  if (!f) return
  if (!/\.(xlsx|xlsm|csv|txt)$/i.test(f.name)) {
    toast.warn('仅支持 .xlsx 或 .csv 文件')
    return
  }
  if (f.size > 10 * 1024 * 1024) {
    toast.warn('文件不能超过 10 MB')
    return
  }
  imp.busy = true
  try {
    const form = new FormData()
    form.append('file', f)
    const res = await apiRequest<any>(`${cidPath()}/teams/import/parse`, { method: 'POST', body: form, timeoutMs: 30000 })
    Object.assign(imp, { file: f, fileName: f.name, size: f.size, columns: res.columns || [], recognized: res.recognized || 0, rows: res.rows || [] })
    if (!imp.rows.length) toast.warn('文件中没有可导入的数据行')
  } catch (e: any) {
    toast.error(e?.message || '读取文件失败')
  } finally {
    imp.busy = false
  }
}
function onDrop(ev: DragEvent) {
  imp.dragging = false
  pickFile(ev.dataTransfer?.files?.[0])
}
async function downloadTemplate() {
  try {
    const blob = await api.download(`${cidPath()}/teams/import/template`)
    saveFile('导入模板.csv', blob)
  } catch (e: any) {
    toast.error(e?.message || '下载失败')
  }
}
async function copyTeams() {
  if (!imp.copyFrom) return
  imp.busy = true
  try {
    const res = await api.post<any>(`${cidPath()}/teams/copy-from`, { from_contest_id: imp.copyFrom, include_seats: imp.copySeats })
    imp.imported = res.copied
    imp.skipped = []
    imp.step = 3
    toast.ok(`已复制 ${res.copied} ${terms.value.unitSuffix}${terms.value.entry}${res.skipped ? `，${res.skipped} 支已存在已跳过` : ''}`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '复制失败')
  } finally {
    imp.busy = false
  }
}
async function check() {
  imp.busy = true
  try {
    const res = await api.post<any>(`${cidPath()}/teams/import/preview`, { rows: imp.rows })
    imp.checked = (res.rows || []).map((c: any) => ({ ...c, errors: c.errors || [], hints: c.hints || [] }))
    imp.rows = imp.checked.map((c) => c.row)
    imp.step = 2
  } catch (e: any) {
    toast.error(e?.message || '检查失败')
  } finally {
    imp.busy = false
  }
}
const validRows = computed(() => imp.checked.filter((c) => c.valid))
const badRows = computed(() => imp.checked.filter((c) => !c.valid))
const hintRows = computed(() => imp.checked.filter((c) => c.valid && c.hints.length))
/** 学校识别汇总：新建哪些学校、哪些名称并入了已有学校 */
const orgSummary = computed(() => {
  const created = new Set<string>()
  const merged = new Map<string, string>()
  for (const c of imp.checked) {
    if (!c.valid || !c.row.school) continue
    if (c.org_action === '新建学校') created.add(c.row.school.trim())
    else if (c.org_action?.startsWith('合并到')) merged.set(c.row.school.trim(), c.org_action.slice(3).replace(/[“”]/g, ''))
  }
  return { created: [...created], merged: [...merged.entries()] }
})
async function commit() {
  if (!validRows.value.length) {
    toast.warn('没有可导入的行')
    return
  }
  imp.busy = true
  try {
    const res = await api.post<any>(`${cidPath()}/teams/import/commit`, { rows: validRows.value.map((c) => c.row) })
    imp.imported = res.imported_count ?? validRows.value.length
    imp.createdOrgs = res.created_orgs || 0
    imp.mergedRows = res.merged_rows || 0
    imp.skipped = badRows.value.slice()
    imp.step = 3
    await load()
  } catch (e: any) {
    toast.error(e?.message || '导入失败')
  } finally {
    imp.busy = false
  }
}
function membersText(r: ImportRow) {
  return (r.members || []).map((m) => m.split(':').filter(Boolean).slice(0, 2).join(' ')).join('、')
}
function setMembers(r: ImportRow, text: string) {
  r.members = text.split(/[、,，;；\n]+/).map((s) => s.trim()).filter(Boolean).map((s) => {
    const [n, sno] = s.split(/[\s:：]+/)
    return sno ? `${n}:${sno}` : n
  })
}
function downloadSkipped() {
  const head = ['行号', '问题', terms.value.entryName, '学校', '教练', terms.value.members || terms.value.entry]
  const lines = imp.skipped.map((c) => [c.row_no, c.errors.join('；'), c.row.name, c.row.school, c.row.coach, membersText(c.row)].map(csvCell).join(','))
  saveFile('跳过记录.csv', '﻿' + [head.join(','), ...lines].join('\n'))
}
const fmtSize = (n: number) => (n > 1024 * 1024 ? `${(n / 1024 / 1024).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`)
</script>

<template>
  <div class="page">
    <PageHeader :title="terms.teamsNav" crumb="赛前准备">
      <template #actions>
        <button type="button" class="btn" :disabled="!teams.length" @click="exportList"><Download :size="16" />{{ selected.length ? `导出所选 ${selected.length}` : '导出' }}</button>
        <button v-if="session.hasPerm('team.edit')" type="button" class="btn" @click="openEdit()"><Plus :size="16" />{{ terms.addBtn }}</button>
        <button v-if="session.hasPerm('team.import')" type="button" class="btn btn-primary" @click="openImport"><Upload :size="16" />{{ terms.importBtn }}</button>
      </template>
    </PageHeader>

    <div v-if="stats.pending" class="alert alert-warn mb-4">
      <AlertTriangle :size="16" />
      <div class="grow">有 <strong>{{ stats.pending }} {{ terms.unitSuffix }}{{ terms.entry }}</strong>的报名待审核。<template v-if="regEndText">报名将于 {{ regEndText }} 截止。</template></div>
      <a href="#" class="whitespace-nowrap" @click.prevent="fReg = fReg === 'pending' ? null : 'pending'">{{ fReg === 'pending' ? '查看全部' : '只看待审核' }}</a>
    </div>

    <div class="mb-4 grid grid-cols-4 gap-4">
      <div class="card stat"><div class="label">{{ terms.entry }}总数</div><div class="value">{{ stats.total }}</div><div class="foot">来自 {{ stats.orgs }} 所学校</div></div>
      <div class="card stat"><div class="label">已通过</div><div class="value">{{ stats.approved }}</div><div class="foot">待审核 {{ stats.pending }} · 已退回 {{ stats.rejected }}</div></div>
      <div class="card stat"><div class="label">已排座</div><div class="value">{{ stats.seated }}<small>/ {{ stats.approved }}</small></div><div class="foot"><div class="progress grow" :class="{ ok: stats.approved && stats.seated === stats.approved }"><i :style="{ width: pct(stats.seated, stats.approved) + '%' }" /></div></div></div>
      <div class="card stat"><div class="label">已签到</div><div class="value">{{ stats.checked }}<small>/ {{ stats.approved }}</small></div><div class="foot"><div class="progress grow"><i :style="{ width: pct(stats.checked, stats.approved) + '%' }" /></div></div></div>
    </div>

    <div class="card">
      <div class="toolbar">
        <div class="input-icon w-[280px]!"><Search :size="15" /><input v-model="keyword" class="input" :placeholder="`搜索${terms.entryName}、学校、${isIndividual ? '' : `${terms.members}、`}学号`" /></div>
        <div class="filters">
          <NPopselect v-model:value="fOrg" :options="orgOptions" scrollable trigger="click">
            <span class="filter-chip" :class="{ applied: fOrg }"><template v-if="fOrg">学校：{{ fOrg }}<X :size="13" @click.stop="fOrg = null" /></template><template v-else><Plus :size="13" />学校</template></span>
          </NPopselect>
          <NPopselect v-model:value="fReg" :options="Object.entries(REG_LABEL).map(([value, label]) => ({ value, label }))" trigger="click">
            <span class="filter-chip applied">报名状态：{{ fReg ? REG_LABEL[fReg] : '全部' }}<X v-if="fReg" :size="13" @click.stop="fReg = null" /><ChevronDown v-else :size="13" /></span>
          </NPopselect>
          <NPopselect v-model:value="fCheck" :options="Object.entries(CHECK_LABEL).map(([value, label]) => ({ value, label }))" trigger="click">
            <span class="filter-chip" :class="{ applied: fCheck }"><template v-if="fCheck">检录：{{ CHECK_LABEL[fCheck] }}<X :size="13" @click.stop="fCheck = null" /></template><template v-else><Plus :size="13" />检录状态</template></span>
          </NPopselect>
          <NPopselect v-model:value="fTag" :options="Object.entries(TAG_LABEL).map(([value, label]) => ({ value, label }))" trigger="click">
            <span class="filter-chip" :class="{ applied: fTag }"><template v-if="fTag">标签：{{ TAG_LABEL[fTag] }}<X :size="13" @click.stop="fTag = null" /></template><template v-else><Plus :size="13" />标签</template></span>
          </NPopselect>
          <NPopselect v-model:value="fRoom" :options="roomOptions" scrollable trigger="click">
            <span class="filter-chip" :class="{ applied: fRoom }"><template v-if="fRoom">机房：{{ roomName(fRoom) }}<X :size="13" @click.stop="fRoom = null" /></template><template v-else><Plus :size="13" />机房</template></span>
          </NPopselect>
        </div>
        <div v-if="selected.length" class="ml-auto flex items-center gap-2 text-[13px]">
          <span class="text-ink-3">已选 {{ selected.length }}</span>
          <button v-if="session.hasPerm('team.approve') && selectedPending.length" type="button" class="btn btn-sm btn-primary" @click="approve(selectedPending)">通过 {{ selectedPending.length }} 条待审核</button>
          <button v-if="session.hasPerm('team.edit')" type="button" class="btn btn-sm" @click="openBatch">设置标签与分组</button>
          <button v-if="session.hasPerm('team.edit') || session.hasPerm('seat.assign')" type="button" class="btn btn-sm" @click="batchAction('unseat')">解除排座</button>
          <button v-if="session.hasPerm('team.edit')" type="button" class="btn btn-sm btn-danger-ghost" @click="batchAction('delete')">删除</button>
          <button type="button" class="btn btn-text btn-sm" @click="selected = []">取消选择</button>
        </div>
      </div>
      <div class="overflow-x-auto">
        <table class="table">
          <thead>
            <tr>
              <th class="w-[40px]!"><NCheckbox :checked="pageAllChecked" :indeterminate="!pageAllChecked && paged.some((t) => selected.includes(t.id))" @update:checked="togglePage" /></th>
              <th>{{ terms.entry }}</th>
              <th v-if="!isIndividual">{{ terms.members }}</th>
              <th>教练</th>
              <th>机位</th>
              <th>检录</th>
              <th>报名</th>
              <th />
            </tr>
          </thead>
          <tbody>
            <tr v-if="!paged.length">
              <td :colspan="isIndividual ? 7 : 8" class="py-12 text-center text-ink-3">
                <template v-if="loading">加载中…</template>
                <template v-else-if="teams.length">没有符合条件的{{ terms.entry }}</template>
                <template v-else>还没有{{ terms.entry }}。<a v-if="session.hasPerm('team.import')" href="#" @click.prevent="openImport">从 Excel 导入</a></template>
              </td>
            </tr>
            <tr v-for="t in paged" :key="t.id">
              <td><NCheckbox :checked="selected.includes(t.id)" @update:checked="(v: boolean) => toggleOne(t.id, v)" /></td>
              <td>
                <RouterLink class="team-link" :to="`/console/teams/${encodeURIComponent(t.id)}`">{{ t.name }}</RouterLink>
                <span v-if="t.is_girl_team" class="tag tag-info ml-1">{{ terms.girlTag }}</span>
                <span v-if="t.is_freshman" class="tag tag-info ml-1">{{ terms.freshmanTag }}</span>
                <span v-if="t.is_star" class="tag tag-idle ml-1">打星</span>
                <span v-if="t.participation_way === 'online'" class="tag tag-idle ml-1">线上</span>
                <div class="secondary-text">{{ [t.organization_name, t.department_name, t.class_name].filter(Boolean).join(' · ') || '—' }}</div>
              </td>
              <td v-if="!isIndividual" class="text-[13px]">{{ t.members.join('、') || '—' }}</td>
              <td class="text-[13px]">{{ t.coach_name || '—' }}</td>
              <td class="num">{{ t.seat_code || '' }}<span v-if="!t.seat_code" class="text-ink-4">{{ t.participation_way === 'online' ? '线上' : '未排座' }}</span></td>
              <td>
                <span v-if="regOf(t) !== 'approved'" class="text-ink-4">—</span>
                <span v-else class="tag" :class="checkKey(t) === 'none' ? 'tag-warn' : 'tag-ok'">{{ CHECK_LABEL[checkKey(t)] }}</span>
              </td>
              <td>
                <span v-if="regOf(t) === 'pending'" class="status warn">待审核</span>
                <span v-else-if="regOf(t) === 'rejected'" class="status danger">已退回</span>
                <span v-else class="status ok">已通过</span>
              </td>
              <td class="whitespace-nowrap text-right">
                <template v-if="regOf(t) === 'pending' && session.hasPerm('team.approve')">
                  <button type="button" class="btn btn-sm" @click="openReject(t)">退回</button>
                  <button type="button" class="btn btn-sm btn-primary ml-1.5" @click="approve([t.id])">通过</button>
                </template>
                <template v-else>
                  <RouterLink class="btn btn-text btn-sm" :to="`/console/teams/${encodeURIComponent(t.id)}`">档案</RouterLink>
                  <NDropdown v-if="rowMenu(t).length" trigger="click" :options="rowMenu(t)" @select="(k: string) => onRowMenu(k, t)">
                    <button type="button" class="btn btn-text btn-sm" aria-label="更多操作"><MoreHorizontal :size="16" /></button>
                  </NDropdown>
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="flex items-center justify-between px-4 py-3">
        <span class="text-[13px] text-ink-3">共 {{ filtered.length }} {{ terms.unitSuffix }}{{ terms.entry }}<template v-if="filtered.length !== teams.length">（全部 {{ teams.length }}）</template></span>
        <ListPager v-model:page="page" v-model:size="pageSize" :total="filtered.length" />
      </div>
    </div>

    <!-- 导入向导 -->
    <NModal v-model:show="imp.open" :mask-closable="!imp.busy">
      <div class="modal-box lg">
        <div class="modal-head">
          <div><h3>{{ terms.importBtn }}</h3><p>从 Excel 批量导入，或复制其他赛事的{{ terms.entry }}</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="imp.open = false"><X :size="18" /></button>
        </div>
        <div class="px-6 pt-4">
          <div class="steps">
            <template v-for="(s, i) in ['上传文件', '检查数据', '完成']" :key="s">
              <div class="step" :class="{ active: imp.step === i + 1, done: imp.step > i + 1 }"><span class="no">{{ i + 1 }}</span>{{ s }}</div>
              <div v-if="i < 2" class="step-line" :class="{ done: imp.step > i + 1 }" />
            </template>
          </div>
        </div>
        <div class="modal-body min-h-[400px]!">
          <!-- 1 上传 -->
          <div v-if="imp.step === 1">
            <div
              v-if="!imp.file"
              class="dropzone"
              :class="{ over: imp.dragging, busy: imp.busy }"
              role="button"
              tabindex="0"
              @click="fileInput?.click()"
              @keydown.enter="fileInput?.click()"
              @dragover.prevent="imp.dragging = true"
              @dragleave="imp.dragging = false"
              @drop.prevent="onDrop"
            >
              <div class="ill"><Upload :size="22" /></div>
              <div class="font-medium">{{ imp.busy ? '正在读取…' : '拖入文件，或点击选择' }}</div>
              <div class="mt-1 text-[13px] text-ink-3">支持 .xlsx、.csv，单个文件不超过 10 MB</div>
            </div>
            <div v-else class="file-chip">
              <FileText :size="22" class="text-brand-500" />
              <div class="grow"><div>{{ imp.fileName }}</div><div class="text-[12px] text-ink-3">{{ imp.rows.length }} 行 · {{ fmtSize(imp.size) }}<template v-if="imp.columns.length"> · 识别 {{ imp.recognized }} / {{ imp.columns.length }} 列</template></div></div>
              <button type="button" class="btn btn-text btn-sm" @click="fileInput?.click()">更换</button>
            </div>
            <input ref="fileInput" type="file" accept=".xlsx,.xlsm,.csv" hidden @change="pickFile(($event.target as HTMLInputElement).files?.[0]); ($event.target as HTMLInputElement).value = ''" />
            <div class="mt-3 flex items-center gap-1.5 text-[13px]">
              <Download :size="14" /><a href="#" @click.prevent="downloadTemplate">下载导入模板</a>
              <span class="text-ink-3">· {{ isIndividual ? '包含姓名、学号、性别、学校、班级、教练、标签' : `包含${terms.entryName}、学校、教练、${sizeMax} 名${terms.members}及学号、标签` }}</span>
            </div>
            <div class="or-line">或</div>
            <div class="field">
              <label>从其他赛事复制</label>
              <div class="flex gap-2">
                <NSelect v-model:value="imp.copyFrom" :options="otherContests" placeholder="选择赛事" class="flex-1" />
                <button type="button" class="btn" :disabled="!imp.copyFrom || imp.busy" @click="copyTeams">复制</button>
              </div>
              <label class="mt-1 inline-flex items-center gap-2 text-[13px] font-normal text-ink-2"><input v-model="imp.copySeats" type="checkbox" />同时复制排座</label>
              <span class="hint">复制学校、{{ terms.entry }}账号与{{ terms.members || '选手' }}信息；已存在的同 ID {{ terms.entry }}会跳过。复制后可在列表中调整</span>
            </div>
          </div>

          <!-- 2 检查 -->
          <div v-else-if="imp.step === 2">
            <div class="mb-4 flex flex-wrap items-center gap-4">
              <span class="status ok">可导入 {{ validRows.length }} 行</span>
              <span v-if="badRows.length" class="status danger">有问题 {{ badRows.length }} 行</span>
              <span class="text-[13px] text-ink-3">{{ badRows.length ? '修正后重新检查，或跳过有问题的行' : '全部通过检查' }}</span>
            </div>
            <div v-if="badRows.length" class="card mb-4 overflow-hidden">
              <table class="table table-compact">
                <thead><tr><th class="w-[84px]!">行号</th><th>问题</th><th class="w-[52%]!">修改</th></tr></thead>
                <tbody>
                  <tr v-for="c in badRows" :key="c.row_no">
                    <td class="num align-top">第 {{ c.row_no }} 行</td>
                    <td class="align-top">
                      <div v-for="e in c.errors" :key="e" class="text-[13px] text-danger">{{ e }}</div>
                      <div class="secondary-text">{{ c.row.name || '（无名称）' }}{{ c.row.school ? ` · ${c.row.school}` : '' }}</div>
                    </td>
                    <td>
                      <div class="grid gap-1.5">
                        <input v-model="c.row.name" class="input input-sm" :class="{ 'input-error': c.errors.some((e) => e.includes('名称')) }" :placeholder="terms.entryName" />
                        <input v-if="!isIndividual" v-model="c.row.school" class="input input-sm" list="imp-orgs" :class="{ 'input-error': c.errors.some((e) => e.includes('学校')) }" placeholder="学校" />
                        <input :value="membersText(c.row)" class="input input-sm mono" :class="{ 'input-error': c.errors.some((e) => /学号|队员|选手/.test(e)) }" placeholder="张三 2024001、李四 2024002" @change="setMembers(c.row, ($event.target as HTMLInputElement).value)" /><!-- copy-ok -->
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <datalist id="imp-orgs"><option v-for="o in orgOptions" :key="o.value" :value="o.value" /></datalist>
            <div v-if="orgSummary.created.length || orgSummary.merged.length" class="alert alert-info mb-4">
              <Info :size="16" />
              <div>
                <div v-if="orgSummary.created.length">将新建 {{ orgSummary.created.length }} 所学校：{{ orgSummary.created.slice(0, 8).join('、') }}{{ orgSummary.created.length > 8 ? ' 等' : '' }}</div>
                <div v-if="orgSummary.merged.length">自动并入已有学校：<span v-for="([from, to], i) in orgSummary.merged.slice(0, 6)" :key="from">{{ i ? '、' : '' }}{{ from }} → {{ to }}</span>{{ orgSummary.merged.length > 6 ? ' 等' : '' }}</div>
                <div class="mt-1 text-[12px]">按学校全称、简称、别名识别，忽略空格、全角半角、括号与校区说明。</div>
              </div>
            </div>
            <div v-if="hintRows.length" class="alert alert-info mb-4">
              <AlertTriangle :size="16" />
              <div><div v-for="c in hintRows" :key="c.row_no">第 {{ c.row_no }} 行：{{ c.hints.join('；') }}</div><div class="mt-1 text-[12px]">如为同一学校，请先在“学校”页添加别名，或直接修改文件中的学校名称。</div></div>
            </div>
            <details v-if="imp.columns.length">
              <summary class="cursor-pointer text-[13px] text-ink-2">字段对应关系（已自动识别 {{ imp.recognized }} / {{ imp.columns.length }} 列）</summary>
              <div class="mt-3 max-w-[480px]!">
                <div v-for="col in imp.columns" :key="col.header" class="map-row">
                  <span class="tag">{{ col.header || '（空表头）' }}</span><ArrowRight :size="13" class="text-ink-4" />
                  <span :class="{ 'text-ink-4': !col.field }">{{ col.field || '未识别，忽略' }}</span>
                </div>
              </div>
            </details>
            <div v-else class="text-[13px] text-ink-3">文件没有可识别的表头，已按模板列顺序读取。</div>
          </div>

          <!-- 3 完成 -->
          <div v-else class="pt-5 text-center">
            <div class="done-ill"><Check :size="28" /></div>
            <h3 class="m-0 mb-1.5 text-[17px] font-semibold">已导入 {{ imp.imported }} {{ terms.unitSuffix }}{{ terms.entry }}</h3>
            <div v-if="imp.createdOrgs || imp.mergedRows" class="text-ink-3">新建学校 {{ imp.createdOrgs }} 所{{ imp.mergedRows ? `，${imp.mergedRows} 行并入已有学校` : '' }}</div>
            <div v-if="imp.skipped.length" class="text-ink-3">跳过 {{ imp.skipped.length }} 行，可下载跳过记录后修正再导入</div>
            <div v-if="imp.skipped.length" class="mt-4"><button type="button" class="btn btn-sm" @click="downloadSkipped"><Download :size="14" />下载跳过记录</button></div>
            <div class="card mx-auto mt-6 max-w-[440px]! p-4 text-left">
              <div class="mb-2.5 text-[13px] text-ink-3">下一步</div>
              <div class="ci"><span class="ci-icon done"><Check :size="13" /></span><div class="t">导入{{ terms.entry }}</div></div>
              <div class="ci"><span class="ci-icon todo"><Grid3x3 :size="13" /></span><div class="t">为{{ terms.entry }}排座<small>按学校隔开，自动生成</small></div><RouterLink class="btn btn-sm btn-primary" to="/console/seating" @click="imp.open = false">去排座</RouterLink></div>
              <div class="ci"><span class="ci-icon todo"><FileText :size="13" /></span><div class="t">打印桌签和密码条</div><RouterLink class="btn btn-sm" to="/console/materials" @click="imp.open = false">物料打印</RouterLink></div>
            </div>
          </div>
        </div>
        <div class="modal-foot">
          <button v-if="imp.step === 2" type="button" class="btn btn-text" @click="imp.step = 1"><ChevronLeft :size="16" />上一步</button>
          <div class="right">
            <button v-if="imp.step !== 3" type="button" class="btn" @click="imp.open = false">取消</button>
            <template v-if="imp.step === 1">
              <button type="button" class="btn btn-primary" :disabled="!imp.rows.length || imp.busy" @click="check">下一步</button>
            </template>
            <template v-else-if="imp.step === 2">
              <button v-if="badRows.length" type="button" class="btn" :disabled="imp.busy || !validRows.length" @click="commit">跳过问题行并导入</button>
              <button v-if="badRows.length" type="button" class="btn btn-primary" :disabled="imp.busy" @click="check">重新检查</button>
              <button v-else type="button" class="btn btn-primary" :disabled="imp.busy" @click="commit">{{ imp.busy ? '导入中…' : `导入 ${validRows.length} 行` }}</button>
            </template>
            <button v-else type="button" class="btn btn-primary" @click="imp.open = false">完成</button>
          </div>
        </div>
      </div>
    </NModal>

    <!-- 退回 -->
    <NModal v-model:show="reject.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>退回报名</h3><p>“{{ reject.team?.name }}” · {{ reject.team?.organization_name || '未填学校' }}</p></div></div>
        <div class="modal-body grid gap-4">
          <div class="field"><label>退回原因</label><NSelect v-model:value="reject.reason" :options="REJECT_REASONS.map((v) => ({ value: v, label: v }))" /></div>
          <div class="field"><label>补充说明<span v-if="reject.reason === '其他'" class="req"> *</span></label><textarea v-model="reject.note" class="textarea" rows="3" placeholder="记录在报名信息中，供报名联系人查看" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="reject.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="reject.busy" @click="doReject">退回</button></div></div>
      </div>
    </NModal>

    <!-- 批量设置 -->
    <NModal v-model:show="batch.open" :mask-closable="!batch.busy">
      <div class="modal-box">
        <div class="modal-head"><div><h3>设置标签与分组</h3><p>应用到已选的 {{ selected.length }} {{ terms.unitSuffix }}{{ terms.entry }}，“不变”的项保持原样</p></div></div>
        <div class="modal-body grid gap-4">
          <div class="batch-row"><span>参赛方式</span><Segmented v-model="batch.way" :options="[{ value: 'keep', label: '不变' }, { value: 'offline', label: '线下' }, { value: 'online', label: '线上' }]" aria-label="参赛方式" /></div>
          <div class="batch-row"><span>打星</span><Segmented v-model="batch.star" :options="[{ value: 'keep', label: '不变' }, { value: 'yes', label: '是' }, { value: 'no', label: '否' }]" aria-label="打星" /></div>
          <div class="batch-row"><span>{{ terms.girlTag }}</span><Segmented v-model="batch.girl" :options="[{ value: 'keep', label: '不变' }, { value: 'yes', label: '是' }, { value: 'no', label: '否' }]" :aria-label="terms.girlTag" /></div>
          <div class="batch-row"><span>{{ terms.freshmanTag }}</span><Segmented v-model="batch.fresh" :options="[{ value: 'keep', label: '不变' }, { value: 'yes', label: '是' }, { value: 'no', label: '否' }]" :aria-label="terms.freshmanTag" /></div>
          <div class="batch-row"><span>自定义分组</span>
            <NSelect class="w-[260px]!" v-if="batch.groups.length" v-model:value="batch.addGroup" :options="batch.groups as any" clearable placeholder="不变" />
            <span v-else class="text-[13px] text-ink-3">暂无自定义维度，可在 <RouterLink to="/console/groups">分组与标签</RouterLink> 中新建</span>
          </div>
          <div v-if="batch.way === 'online'" class="alert alert-warn"><AlertTriangle :size="16" /><div>线上参赛的{{ terms.entry }}不占机位，已分配的机位会被释放。</div></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="batch.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="batch.busy" @click="applyBatch">应用</button></div></div>
      </div>
    </NModal>

    <!-- 添加 / 编辑 -->
    <NModal v-model:show="edit.open" :mask-closable="!edit.busy">
      <div class="modal-box">
        <div class="modal-head">
          <div><h3>{{ edit.isNew ? terms.addBtn : `编辑${terms.entry}` }}</h3><p v-if="!edit.isNew">{{ edit.name }}</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="edit.open = false"><X :size="18" /></button>
        </div>
        <div class="modal-body">
          <div class="form-grid">
            <div v-if="!isIndividual" class="field span-2"><label>{{ terms.entryName }} <span class="req">*</span></label><input v-model="edit.name" class="input" maxlength="40" /></div>
            <div class="field"><label>学校</label><input v-model="edit.org" class="input" list="edit-orgs" placeholder="选择或输入学校" /><datalist id="edit-orgs"><option v-for="o in orgOptions" :key="o.value" :value="o.value" /></datalist></div>
            <div class="field"><label>教练</label><input v-model="edit.coach" class="input" /></div>
            <div class="field"><label>院系</label><input v-model="edit.dept" class="input" /></div>
            <div class="field"><label>班级</label><input v-model="edit.cls" class="input" /></div>
            <div class="field span-2">
              <label>{{ isIndividual ? '选手' : `${terms.members}（最多 ${sizeMax} 人）` }}</label>
              <div v-for="(m, i) in edit.members" :key="i" class="flex items-center gap-2">
                <input v-model="m.name" class="input" placeholder="姓名" />
                <input v-model="m.sno" class="input mono" placeholder="学号" />
                <button v-if="edit.members.length > 1" type="button" class="icon-btn" aria-label="移除" @click="edit.members.splice(i, 1)"><Trash2 :size="15" /></button>
              </div>
              <button v-if="edit.members.length < sizeMax" type="button" class="btn btn-text btn-sm self-start" @click="edit.members.push({ name: '', sno: '' })"><Plus :size="14" />添加{{ terms.members || '选手' }}</button>
            </div>
            <div class="field span-2">
              <label>标签</label>
              <div class="flex flex-wrap gap-4 text-[14px]">
                <label class="inline-flex items-center gap-2"><input v-model="edit.is_girl" type="checkbox" />{{ terms.girlTag }}</label>
                <label class="inline-flex items-center gap-2"><input v-model="edit.is_freshman" type="checkbox" />{{ terms.freshmanTag }}</label>
                <label class="inline-flex items-center gap-2"><input v-model="edit.is_star" type="checkbox" />打星（参与排名显示，不参与评奖）</label>
              </div>
            </div>
          </div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="edit.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="edit.busy" @click="saveEdit">{{ edit.busy ? '保存中…' : '保存' }}</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.team-link { color: var(--text-1); font-weight: 500; }
.batch-row { display: flex; align-items: center; gap: 16px; font-size: 14px; }
.batch-row > span:first-child { width: 84px; color: var(--text-2); flex: none; }
.team-link:hover { color: var(--brand-600); }
.dropzone { border: 1.5px dashed var(--gray-300); border-radius: 12px; padding: 40px 20px; text-align: center; cursor: pointer; background: var(--gray-25); transition: all .15s; }
.dropzone:hover, .dropzone.over { border-color: var(--brand-500); background: var(--brand-50); }
.dropzone.busy { opacity: .6; pointer-events: none; }
.dropzone .ill { width: 48px; height: 48px; border-radius: 12px; background: var(--brand-50); color: var(--brand-500); display: grid; place-items: center; margin: 0 auto 12px; }
.file-chip { display: flex; align-items: center; gap: 12px; padding: 12px 14px; border: 1px solid var(--border); border-radius: 10px; background: var(--bg-subtle); }
.or-line { display: flex; align-items: center; gap: 12px; margin: 22px 0; color: var(--text-4); font-size: 12px; }
.or-line::before, .or-line::after { content: ""; flex: 1; height: 1px; background: var(--border); }
.map-row { display: flex; align-items: center; gap: 10px; padding: 5px 0; font-size: 13px; }
.done-ill { width: 56px; height: 56px; border-radius: 50%; background: var(--ok-bg); color: var(--ok); display: grid; place-items: center; margin: 0 auto 14px; }
.ci { display: flex; align-items: center; gap: 10px; padding: 8px 0; }
.ci .t { flex: 1; font-size: 14px; }
.ci .t small { display: block; color: var(--text-3); font-size: 12px; }
</style>
