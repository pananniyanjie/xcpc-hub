<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { NDatePicker, NInputNumber, NModal, NSelect, NSwitch } from 'naive-ui'
import { ChevronLeft, Copy, Eye, GripVertical, Info, Minus, Plus, RefreshCw, Trash2, Upload } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import BalloonDot from '@/components/BalloonDot.vue'
import DurationInput from '@/components/DurationInput.vue'

/**
 * 原型 console-contest.html：左侧锚点导航 + 分区卡片 + 底部保存栏 + 新建赛事向导。
 * 只提交有改动的字段；所有字段名与服务端 PUT /contests/{cid} 一致。
 */
const PALETTE: Array<{ rgb: string; name: string }> = [
  { rgb: '#f04438', name: '红' }, { rgb: '#f79009', name: '橙' }, { rgb: '#fac515', name: '黄' }, { rgb: '#12b76a', name: '绿' },
  { rgb: '#06aed4', name: '青' }, { rgb: '#2e90fa', name: '蓝' }, { rgb: '#7a5af8', name: '紫' }, { rgb: '#ee46bc', name: '粉' },
  { rgb: '#a15c07', name: '棕' }, { rgb: '#84cc16', name: '浅绿' }, { rgb: '#1d2939', name: '黑' }, { rgb: '#ffffff', name: '白' },
  { rgb: '#98a2b3', name: '银' }, { rgb: '#eab308', name: '金' },
]
const SECTIONS = [
  { id: 'basic', label: '基本信息' },
  { id: 'time', label: '时间安排' },
  { id: 'rule', label: '赛制规则' },
  { id: 'prob', label: '题目与气球色' },
  { id: 'client', label: '考试端界面' },
  { id: 'notice', label: '选手须知' },
  { id: 'reg', label: '报名设置' },
] as const
type SectionId = (typeof SECTIONS)[number]['id']

interface Problem { id: string; label: string; name: string; rgb: string; color_name: string; test_data_count: number | null }
interface Draft {
  name: string; short_code: string; location: string; organizer: string; banner_url: string
  start_ts: number | null; duration_sec: number; freeze_duration_sec: number
  participation_mode: 'team' | 'individual'; team_size_min: number; team_size_max: number
  rule_type: string; penalty_minutes: number; star_in_rank: boolean; ce_penalty: boolean
  problems: Problem[]
  ui: { show_avatar: boolean; show_qr: boolean; show_contestant_info: boolean; enable_statements: boolean; enable_overview: boolean; theme: string }
  statement_pdf_url: string
  coach_view_all_org: boolean; coach_live_enabled: boolean; coach_live_period: string; coach_live_delay_sec: number
  notice_markdown: string; notice_read_sec: number
  client_admin_pin: string
  reg: { public_open: boolean; start_at: number | null; end_at: number | null; require_review: boolean }
}

const contest = useContestStore()
const { terms } = useTerms()
const session = useSessionStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()

const canEdit = computed(() => session.hasPerm('contest.edit'))
const draft = ref<Draft | null>(null)
const base = ref<Draft | null>(null)
const stats = ref<{ team_count: number; coach_linked: number; problem_count: number; registration_open: boolean; registration_reason: string } | null>(null)
const saving = ref(false)
const activeSec = ref<SectionId>('basic')
const uploading = ref('')
const noticePreview = ref(false)

/* ---------- 读取 ---------- */
function toDraft(): Draft | null {
  const c = contest.currentContest
  if (!c) return null
  const ui = (c.client_ui_config || {}) as Record<string, any>
  return {
    name: c.name || '',
    short_code: c.short_code || '',
    location: c.location || '',
    organizer: c.organizer || '',
    banner_url: c.banner_url || '',
    start_ts: c.start_time ? Date.parse(c.start_time) || null : null,
    duration_sec: Number(c.duration_sec ?? c.duration_seconds ?? 18000),
    freeze_duration_sec: Number(c.freeze_duration_sec ?? c.freeze_seconds ?? 3600),
    participation_mode: c.participation_mode === 'individual' ? 'individual' : 'team',
    team_size_min: Number(c.team_size_min || 1),
    team_size_max: Number(c.team_size_max || 3),
    rule_type: c.rule_type || 'ICPC',
    penalty_minutes: Number(c.penalty_minutes ?? 20),
    star_in_rank: c.star_in_rank !== false,
    ce_penalty: Boolean(c.ce_penalty),
    problems: contest.problems.map((p, i) => ({
      id: p.id || `prob_${p.label}`,
      label: p.label || String.fromCharCode(65 + i),
      name: p.name || p.title || '',
      rgb: p.rgb || p.color || PALETTE[i % PALETTE.length].rgb,
      color_name: (p as any).color_name || colorNameOf(p.rgb || p.color || ''),
      test_data_count: p.test_data_count ?? null,
    })),
    ui: {
      show_avatar: ui.show_avatar !== false,
      show_qr: ui.show_qr !== false,
      show_contestant_info: ui.show_contestant_info !== false,
      enable_statements: Boolean(ui.enable_statements),
      enable_overview: Boolean(ui.enable_overview),
      theme: ui.theme === 'dark' ? 'dark' : 'light',
    },
    statement_pdf_url: c.statement_pdf_url || '',
    coach_view_all_org: Boolean(c.coach_view_all_org),
    coach_live_enabled: Boolean(c.coach_live_enabled),
    coach_live_period: ['all', 'running', 'before_freeze'].includes(c.coach_live_period || '') ? String(c.coach_live_period) : 'running',
    coach_live_delay_sec: Number(c.coach_live_delay_sec ?? 60),
    notice_markdown: c.notice_markdown || '',
    notice_read_sec: Number(c.notice_read_sec ?? 15),
    client_admin_pin: '', // 只写：留空表示不修改
    reg: { public_open: true, start_at: null, end_at: null, require_review: false },
  }
}

async function load() {
  const d = toDraft()
  if (!d) {
    draft.value = null
    base.value = null
    return
  }
  try {
    const st = await api.get<any>(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/setup-stats`)
    stats.value = st
    const r = st?.registration || {}
    d.reg = {
      public_open: r.public_open !== false,
      start_at: r.start_at ? Date.parse(r.start_at) || null : null,
      end_at: r.end_at ? Date.parse(r.end_at) || null : null,
      require_review: Boolean(r.require_review),
    }
  } catch {
    stats.value = null
  }
  draft.value = d
  base.value = JSON.parse(JSON.stringify(d))
}

/* ---------- 改动检测 ---------- */
const SECTION_KEYS: Record<SectionId, Array<keyof Draft>> = {
  basic: ['name', 'short_code', 'location', 'organizer', 'banner_url'],
  time: ['start_ts', 'duration_sec', 'freeze_duration_sec'],
  rule: ['participation_mode', 'team_size_min', 'team_size_max', 'rule_type', 'penalty_minutes', 'star_in_rank', 'ce_penalty'],
  prob: ['problems'],
  client: ['ui', 'statement_pdf_url', 'coach_view_all_org', 'coach_live_enabled', 'coach_live_period', 'coach_live_delay_sec', 'client_admin_pin'],
  notice: ['notice_markdown', 'notice_read_sec'],
  reg: ['reg'],
}
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const changedKeys = computed(() => {
  if (!draft.value || !base.value) return [] as Array<keyof Draft>
  return (Object.keys(draft.value) as Array<keyof Draft>).filter((k) => !same(draft.value![k], base.value![k]))
})
const dirtySections = computed(() => new Set(SECTIONS.filter((s) => SECTION_KEYS[s.id].some((k) => changedKeys.value.includes(k))).map((s) => s.id)))

function buildPatch() {
  const d = draft.value!
  const patch: Record<string, unknown> = {}
  for (const k of changedKeys.value) {
    switch (k) {
      case 'start_ts': if (d.start_ts) patch.start_time = new Date(d.start_ts).toISOString(); break
      case 'ui': patch.client_ui_config = { ...d.ui }; break
      case 'reg':
        patch.registration_config = {
          public_open: d.reg.public_open,
          require_review: d.reg.require_review,
          start_at: d.reg.start_at ? new Date(d.reg.start_at).toISOString() : '',
          end_at: d.reg.end_at ? new Date(d.reg.end_at).toISOString() : '',
        }
        break
      case 'problems': patch.problems = d.problems.map((p) => ({ ...p })); break
      default: patch[k] = d[k]
    }
  }
  return patch
}

function validate(): string {
  const d = draft.value!
  if (!d.name.trim()) return '请填写赛事名称'
  if (!d.start_ts) return '请选择开赛时间'
  if (d.freeze_duration_sec >= d.duration_sec) return '封榜时长必须小于比赛时长'
  if (d.participation_mode === 'team' && d.team_size_min > d.team_size_max) return '队伍最少人数不能大于最多人数' // copy-ok: only reachable when participation_mode === 'team'
  const labels = d.problems.map((p) => p.label.trim())
  if (labels.some((l) => !l)) return '题号不能为空'
  if (new Set(labels).size !== labels.length) return '题号不能重复'
  if (d.reg.start_at && d.reg.end_at && d.reg.end_at <= d.reg.start_at) return '报名截止时间必须晚于开始时间'
  if (d.client_admin_pin && !/^\S{6,32}$/.test(d.client_admin_pin)) return '客户端维护口令需 6–32 位，不含空格'
  return ''
}

async function save() {
  if (!draft.value || saving.value) return
  const err = validate()
  if (err) {
    toast.warn(err)
    return
  }
  saving.value = true
  try {
    await api.put(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}`, buildPatch())
    toast.ok('赛事设置已保存')
    await contest.refreshContests()
    await contest.refreshProblems()
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}
function discard() {
  if (base.value) draft.value = JSON.parse(JSON.stringify(base.value))
  toast.info('已放弃修改')
}

/* ---------- 时间 ---------- */
const freezeMode = computed<string>({
  get: () => {
    const f = draft.value?.freeze_duration_sec ?? 0
    return f === 3600 ? '60' : f === 1800 ? '30' : f === 0 ? '0' : 'custom'
  },
  set: (v) => {
    if (!draft.value) return
    if (v === '60') draft.value.freeze_duration_sec = 3600
    else if (v === '30') draft.value.freeze_duration_sec = 1800
    else if (v === '0') draft.value.freeze_duration_sec = 0
    else if (freezeMode.value !== 'custom') draft.value.freeze_duration_sec = 2700
  },
})
const hm = (ms: number) => new Date(ms).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
const endText = computed(() => {
  const d = draft.value
  if (!d?.start_ts) return ''
  const end = d.start_ts + d.duration_sec * 1000
  const sameDay = new Date(end).toDateString() === new Date(d.start_ts).toDateString()
  return `预计 ${sameDay ? '' : new Date(end).toLocaleDateString('zh-CN') + ' '}${hm(end)} 结束`
})
const freezeText = computed(() => {
  const d = draft.value
  if (!d?.start_ts) return ''
  if (!d.freeze_duration_sec) return '不封榜，公开榜单全程实时更新。'
  return `${hm(d.start_ts + (d.duration_sec - d.freeze_duration_sec) * 1000)} 封榜。封榜后公开榜单停止更新，赛后由播控导演滚榜揭晓。`
})
const timeLocked = computed(() => ['RUNNING', 'FROZEN', 'PAUSED_LOCKED', 'ENDED_LOCKED', 'THAWED'].includes(contest.currentStage))

/* ---------- 题目 ---------- */
function colorNameOf(rgb: string) {
  return PALETTE.find((p) => p.rgb.toLowerCase() === (rgb || '').toLowerCase())?.name || ''
}
function hexToRgb(h: string) {
  const m = /^#?([0-9a-f]{6})$/i.exec(h || '')
  if (!m) return null
  const n = parseInt(m[1], 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}
const similarTo = computed(() => {
  const out: Record<string, string> = {}
  const ps = draft.value?.problems || []
  for (let i = 0; i < ps.length; i++) {
    for (let j = 0; j < i; j++) {
      const a = hexToRgb(ps[i].rgb)
      const b = hexToRgb(ps[j].rgb)
      if (!a || !b) continue
      const dist = Math.sqrt((a[0] - b[0]) ** 2 + (a[1] - b[1]) ** 2 + (a[2] - b[2]) ** 2)
      if (dist < 60) out[ps[i].id] = ps[j].label
    }
  }
  return out
})
const colorOptions = PALETTE.map((p) => ({ value: p.rgb, label: p.name }))
function setColor(p: Problem, rgb: string) {
  p.rgb = rgb
  p.color_name = colorNameOf(rgb) || p.color_name
}
function addProblem() {
  const ps = draft.value!.problems
  let code = 65
  while (ps.some((p) => p.label === String.fromCharCode(code))) code++
  const label = String.fromCharCode(code)
  const used = new Set(ps.map((p) => p.rgb.toLowerCase()))
  const pal = PALETTE.find((c) => !used.has(c.rgb.toLowerCase())) || PALETTE[ps.length % PALETTE.length]
  ps.push({ id: `prob_${label}`, label, name: '', rgb: pal.rgb, color_name: pal.name, test_data_count: null })
}
function removeProblem(i: number) {
  draft.value!.problems.splice(i, 1)
}
const dragIdx = ref<number | null>(null)
function onDragStart(i: number) { dragIdx.value = i }
function onDragOver(i: number, ev: DragEvent) {
  ev.preventDefault()
  const from = dragIdx.value
  if (from === null || from === i || !draft.value) return
  const ps = draft.value.problems
  const [m] = ps.splice(from, 1)
  ps.splice(i, 0, m)
  dragIdx.value = i
}
function moveProblem(i: number, delta: number) {
  const ps = draft.value!.problems
  const j = i + delta
  if (j < 0 || j >= ps.length) return
  ;[ps[i], ps[j]] = [ps[j], ps[i]]
}

/* ---------- 上传 ---------- */
async function uploadAsset(kind: 'banner' | 'statement', ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !draft.value) return
  uploading.value = kind
  try {
    const form = new FormData()
    form.append('kind', kind)
    form.append('file', file)
    const res = await apiRequest<{ url: string }>(`/api/v1/contests/${encodeURIComponent(contest.currentContestId)}/assets`, { method: 'POST', body: form })
    if (kind === 'banner') draft.value.banner_url = res.url
    else draft.value.statement_pdf_url = res.url
    toast.ok('已上传，保存后生效')
  } catch (e: any) {
    toast.error(e?.message || '上传失败')
  } finally {
    uploading.value = ''
  }
}

/* ---------- 须知预览（极简 Markdown：标题、加粗、列表） ---------- */
function esc(s: string) {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}
const noticeHtml = computed(() => {
  const lines = (draft.value?.notice_markdown || '').split('\n')
  let html = ''
  let list: 'ol' | 'ul' | '' = ''
  const inline = (t: string) => esc(t).replace(/\*\*(.+?)\*\*/g, '<b>$1</b>')
  for (const raw of lines) {
    const line = raw.trim()
    const ol = /^\d+[.、]\s*(.*)$/.exec(line)
    const ul = /^[-*]\s+(.*)$/.exec(line)
    const want = ol ? 'ol' : ul ? 'ul' : ''
    if (list && want !== list) { html += `</${list}>`; list = '' }
    if (want && !list) { html += `<${want}>`; list = want }
    if (ol || ul) html += `<li>${inline((ol || ul)![1])}</li>`
    else if (/^#{1,3}\s+/.test(line)) html += `<p><b>${inline(line.replace(/^#{1,3}\s+/, ''))}</b></p>`
    else if (line) html += `<p>${inline(line)}</p>`
  }
  if (list) html += `</${list}>`
  return html
})

/* ---------- 锚点导航 ---------- */
let observer: IntersectionObserver | null = null
function go(id: SectionId) {
  document.getElementById(`s-${id}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  activeSec.value = id
}
function observe() {
  observer?.disconnect()
  observer = new IntersectionObserver((entries) => {
    const vis = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
    if (vis[0]) activeSec.value = vis[0].target.id.replace('s-', '') as SectionId
  }, { rootMargin: '-10% 0px -70% 0px' })
  SECTIONS.forEach((s) => {
    const el = document.getElementById(`s-${s.id}`)
    if (el) observer!.observe(el)
  })
}

/* ---------- 新建赛事向导 ---------- */
const wizOpen = ref(false)
const wizStep = ref(0)
const wizBusy = ref(false)
const wiz = reactive({
  name: '', short_code: '', contest_type: 'provincial', participation_mode: 'team' as 'team' | 'individual', location: '',
  copy_from: '', start_ts: Date.now() + 7 * 86400000, duration: '18000', duration_custom: 18000, freeze: '3600',
  rule_type: 'ICPC', upstream_type: 'zjyycoj', problem_count: 10,
})
const { terms: teamTerms } = useTerms('team')
const { terms: individualTerms } = useTerms('individual')
const wizTerms = computed(() => (wiz.participation_mode === 'individual' ? individualTerms.value : teamTerms.value))
function openWizard(copyFrom = '') {
  Object.assign(wiz, {
    name: '', short_code: '', contest_type: 'provincial', participation_mode: 'team', location: '', copy_from: copyFrom,
    start_ts: Date.now() + 7 * 86400000, duration: '18000', duration_custom: 18000, freeze: '3600', rule_type: 'ICPC',
    upstream_type: 'zjyycoj', problem_count: 10,
  })
  if (copyFrom) {
    const src = contest.contests.find((c) => c.id === copyFrom)
    wiz.location = src?.location || ''
    wiz.participation_mode = src?.participation_mode === 'individual' ? 'individual' : 'team'
    wiz.rule_type = src?.rule_type || 'ICPC'
  }
  wizStep.value = 0
  wizOpen.value = true
}
const wizDuration = computed(() => (wiz.duration === 'custom' ? wiz.duration_custom : Number(wiz.duration)))
const copySource = computed(() => contest.contests.find((c) => c.id === wiz.copy_from))
function wizNext() {
  if (wizStep.value === 0 && (!wiz.name.trim() || !wiz.short_code.trim())) {
    toast.warn('请填写赛事名称和简称')
    return
  }
  if (wizStep.value === 1 && !wiz.start_ts) {
    toast.warn('请选择开赛时间')
    return
  }
  if (wizStep.value < 3) wizStep.value++
  else createContest()
}
function slug(v: string) {
  const s = v.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
  return s || `contest-${Date.now().toString(36)}`
}
async function createContest() {
  if (wizBusy.value) return
  wizBusy.value = true
  let id = slug(wiz.short_code)
  if (contest.contests.some((c) => c.id === id)) id = `${id}-${Date.now().toString(36).slice(-4)}`
  try {
    await api.post('/api/v1/contests', {
      id,
      name: wiz.name.trim(),
      short_code: wiz.short_code.trim(),
      contest_type: wiz.contest_type,
      participation_mode: wiz.participation_mode,
      location: wiz.location.trim(),
      start_time: new Date(wiz.start_ts).toISOString(),
      duration_sec: wizDuration.value,
      freeze_duration_sec: Number(wiz.freeze),
      rule_type: wiz.rule_type,
      upstream_type: wiz.upstream_type,
      problem_count: wiz.copy_from ? 0 : wiz.problem_count,
      copy_from_contest_id: wiz.copy_from,
    })
    wizOpen.value = false
    await contest.refreshContests()
    contest.setCurrentContest(id)
    toast.ok('赛事已创建，请按赛前就绪清单完成准备')
  } catch (e: any) {
    toast.error(e?.message || '创建失败')
  } finally {
    wizBusy.value = false
  }
}
const fmtDateTime = (ms: number) => new Date(ms).toLocaleString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit', hour12: false })
const durLabel = (sec: number) => `${Math.floor(sec / 3600)} 小时${sec % 3600 ? ` ${Math.round((sec % 3600) / 60)} 分钟` : ''}`

/* ---------- 生命周期 ---------- */
watch(() => route.query.create, (v) => {
  if (v === '1') {
    openWizard()
    router.replace({ query: { ...route.query, create: undefined } })
  }
}, { immediate: true })
watch(() => [contest.currentContestId, contest.problems.length], async () => {
  if (changedKeys.value.length) return
  await load()
  await nextTick()
  observe()
}, { immediate: true })
function beforeUnload(e: BeforeUnloadEvent) {
  if (changedKeys.value.length) {
    e.preventDefault()
    e.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  observer?.disconnect()
})
onBeforeRouteLeave(() => {
  if (!changedKeys.value.length) return true
  return window.confirm(`有 ${changedKeys.value.length} 项未保存的修改，确定离开吗？`)
})
</script>

<template>
  <div class="page">
    <PageHeader title="赛事设置" crumb="赛前准备">
      <template #actions>
        <button v-if="session.hasPerm('contest.create') && contest.currentContestId" type="button" class="btn" @click="openWizard(contest.currentContestId)">
          <Copy :size="16" />复制为新赛事
        </button>
        <button v-if="session.hasPerm('contest.create')" type="button" class="btn btn-primary" @click="openWizard()">
          <Plus :size="16" />新建赛事
        </button>
      </template>
    </PageHeader>

    <div v-if="!draft" class="card card-body text-center text-ink-3">还没有赛事，点击右上角“新建赛事”开始。</div>

    <div v-else class="settings">
      <nav class="anchor-nav" aria-label="设置分区">
        <a
          v-for="s in SECTIONS"
          :key="s.id"
          href="#"
          :class="{ active: activeSec === s.id }"
          @click.prevent="go(s.id)"
        >{{ s.label }}<span v-if="dirtySections.has(s.id)" class="dirty" /></a>
      </nav>

      <fieldset class="min-w-0 border-0 p-0" :disabled="!canEdit">
        <!-- 基本信息 -->
        <section id="s-basic" class="card sec">
          <div class="card-header"><h2>基本信息</h2><span v-if="dirtySections.has('basic')" class="tag tag-warn">有修改</span></div>
          <div class="card-body body-pad">
            <div class="form-row"><div class="label">赛事名称</div><div class="ctl"><input v-model="draft.name" class="input" maxlength="80" /></div></div>
            <div class="form-row"><div class="label">简称<small>用于大屏与证书编号</small></div><div class="ctl"><input v-model="draft.short_code" class="input w-[220px]!" maxlength="24" /></div></div>
            <div class="form-row"><div class="label">举办地点</div><div class="ctl"><input v-model="draft.location" class="input" maxlength="80" /></div></div>
            <div class="form-row"><div class="label">主办单位</div><div class="ctl"><input v-model="draft.organizer" class="input" maxlength="80" /></div></div>
            <div class="form-row">
              <div class="label">赛事横幅<small>考试端锁屏与大屏背景</small></div>
              <div class="ctl flex flex-wrap items-center gap-3">
                <div class="banner">
                  <img v-if="draft.banner_url" :src="draft.banner_url" alt="赛事横幅" />
                  <span v-else>{{ draft.short_code || draft.name || '未设置' }}</span>
                </div>
                <label class="btn btn-sm" :class="{ disabled: uploading === 'banner' }">
                  <Upload :size="14" />{{ uploading === 'banner' ? '上传中…' : draft.banner_url ? '更换图片' : '上传图片' }}
                  <input type="file" accept="image/png,image/jpeg,image/webp" hidden @change="uploadAsset('banner', $event)" />
                </label>
                <button v-if="draft.banner_url" type="button" class="btn btn-text btn-sm" @click="draft.banner_url = ''">移除</button>
                <span class="text-[12px] text-ink-3">建议 1920 × 640，PNG 或 JPG</span>
              </div>
            </div>
          </div>
        </section>

        <!-- 时间安排 -->
        <section id="s-time" class="card sec">
          <div class="card-header"><h2>时间安排</h2><span v-if="dirtySections.has('time')" class="tag tag-warn">有修改</span></div>
          <div class="card-body body-pad">
            <div v-if="timeLocked" class="alert alert-warn my-3"><Info :size="16" /><div>比赛已开始，修改时间会立即影响考试端倒计时。临时延长请用“赛程控制”里的补时。</div></div>
            <div class="form-row">
              <div class="label">开赛时间</div>
              <div class="ctl"><NDatePicker class="w-[300px]!" v-model:value="draft.start_ts" type="datetime" format="yyyy-MM-dd HH:mm" :disabled="!canEdit" /></div>
            </div>
            <div class="form-row">
              <div class="label">比赛时长</div>
              <div class="ctl">
                <DurationInput v-model="draft.duration_sec" :step-minutes="15" :min-seconds="1800" />
                <div class="mt-2 text-[12px] text-ink-3">{{ endText }}</div>
              </div>
            </div>
            <div class="form-row">
              <div class="label">封榜</div>
              <div class="ctl">
                <Segmented v-model="freezeMode" :options="[{ value: '60', label: '最后 60 分钟' }, { value: '30', label: '最后 30 分钟' }, { value: '0', label: '不封榜' }, { value: 'custom', label: '自定义' }]" aria-label="封榜时长" />
                <div v-if="freezeMode === 'custom'" class="mt-2"><DurationInput v-model="draft.freeze_duration_sec" :step-minutes="5" :min-seconds="300" :max-seconds="Math.max(300, draft.duration_sec - 300)" /></div>
                <div class="mt-2 text-[12px] text-ink-3">{{ freezeText }}</div>
              </div>
            </div>
            <div class="form-row">
              <div class="label">检录与机位登记</div>
              <div class="ctl text-[13px] text-ink-3">由赛务人员在“赛程控制”中按现场情况推进，不在此处预设时间。</div>
            </div>
          </div>
        </section>

        <!-- 赛制规则 -->
        <section id="s-rule" class="card sec">
          <div class="card-header"><h2>赛制规则</h2><span v-if="dirtySections.has('rule')" class="tag tag-warn">有修改</span></div>
          <div class="card-body body-pad">
            <div class="form-row">
              <div class="label">参赛形式<small v-if="stats?.team_count">已有参赛数据，不可修改</small></div>
              <div class="ctl wide">
                <div class="grid grid-cols-2 gap-3" :class="{ locked: (stats?.team_count || 0) > 0 }">
                  <button type="button" class="option-card" :class="{ active: draft.participation_mode === 'team' }" @click="draft.participation_mode = 'team'">
                    <span class="radio" /><span><span class="block font-medium">团队赛</span><span class="block text-[13px] text-ink-3">每队多人，以队伍为单位排名</span></span><!-- copy-ok: label of the team-mode option itself -->
                  </button>
                  <button type="button" class="option-card" :class="{ active: draft.participation_mode === 'individual' }" @click="draft.participation_mode = 'individual'">
                    <span class="radio" /><span><span class="block font-medium">个人赛</span><span class="block text-[13px] text-ink-3">每人独立参赛，以个人为单位排名</span></span>
                  </button>
                </div>
                <div v-if="stats?.team_count" class="alert alert-info mt-3"><Info :size="16" /><div>已有 {{ stats.team_count }} 条参赛数据。如需更改参赛形式，请先在“{{ terms.teamsNav }}”中清空参赛数据。</div></div>
              </div>
            </div>
            <div v-if="draft.participation_mode === 'team'" class="form-row">
              <div class="label">队伍人数</div><!-- copy-ok: block guarded by draft.participation_mode === 'team' -->
              <div class="ctl flex items-center gap-2">
                <NInputNumber class="w-[90px]!" v-model:value="draft.team_size_min" :min="1" :max="10" size="small" />
                <span class="text-ink-3">至</span>
                <NInputNumber class="w-[90px]!" v-model:value="draft.team_size_max" :min="1" :max="10" size="small" />
                <span class="text-ink-3">人</span>
              </div>
            </div>
            <div class="form-row">
              <div class="label">赛制</div>
              <div class="ctl wide">
                <div class="grid grid-cols-3 gap-3">
                  <button v-for="r in [{ v: 'ICPC', t: 'ICPC', d: '按通过数和罚时排名' }, { v: 'CCPC', t: 'CCPC', d: '与 ICPC 相同，奖项按 CCPC 规则' }, { v: 'SCHOOL', t: '校赛', d: '一二三等奖，显示院系与班级' }]" :key="r.v" type="button" class="option-card" :class="{ active: draft.rule_type === r.v }" @click="draft.rule_type = r.v">
                    <span class="radio" /><span><span class="block font-medium">{{ r.t }}</span><span class="block text-[13px] text-ink-3">{{ r.d }}</span></span>
                  </button>
                </div>
              </div>
            </div>
            <div class="form-row">
              <div class="label">错误提交罚时</div>
              <div class="ctl">
                <div class="stepper">
                  <button type="button" class="btn" aria-label="减少" @click="draft.penalty_minutes = Math.max(0, draft.penalty_minutes - 5)"><Minus :size="14" /></button>
                  <div class="v"><span>{{ draft.penalty_minutes }}</span>&nbsp;分钟</div>
                  <button type="button" class="btn" aria-label="增加" @click="draft.penalty_minutes = Math.min(120, draft.penalty_minutes + 5)"><Plus :size="14" /></button>
                </div>
                <label class="check mt-2"><input v-model="draft.ce_penalty" type="checkbox" />编译错误也计罚时</label>
              </div>
            </div>
            <div class="form-row">
              <div class="label">打星{{ terms.entry }}</div>
              <div class="ctl"><label class="check"><input v-model="draft.star_in_rank" type="checkbox" />参与排名显示，但不参与评奖</label></div>
            </div>
          </div>
        </section>

        <!-- 题目与气球色 -->
        <section id="s-prob" class="card sec">
          <div class="card-header">
            <h2>题目与气球色</h2>
            <div class="flex items-center gap-2">
              <span v-if="dirtySections.has('prob')" class="tag tag-warn">有修改</span>
              <span class="text-[12px] text-ink-3">共 {{ draft.problems.length }} 道题</span>
              <button type="button" class="btn btn-sm" @click="addProblem"><Plus :size="14" />添加题目</button>
            </div>
          </div>
          <div class="card-body p-0">
            <table class="table prob">
              <thead><tr><th class="w-[36px]!" /><th class="w-[80px]!">题号</th><th>名称</th><th class="w-[112px]!">测试用例数</th><th class="w-[260px]!">气球颜色</th><th class="w-[96px]!" /></tr></thead>
              <tbody>
                <tr v-if="!draft.problems.length"><td colspan="6" class="text-center text-ink-3">暂无题目。可从评测系统同步，或手动添加。</td></tr>
                <tr
                  v-for="(p, i) in draft.problems"
                  :key="p.id"
                  :class="{ dragging: dragIdx === i }"
                  :draggable="canEdit"
                  @dragstart="onDragStart(i)"
                  @dragover="onDragOver(i, $event)"
                  @dragend="dragIdx = null"
                >
                  <td class="drag" title="拖动调整顺序"><GripVertical :size="16" /></td>
                  <td><input v-model="p.label" class="input input-sm w-[56px]!" maxlength="3" /></td>
                  <td><input v-model="p.name" class="input input-sm" maxlength="80" placeholder="题目名称" /></td>
                  <td>
                    <NInputNumber v-model:value="p.test_data_count" :min="0" :max="2147483647" :precision="0" :show-button="false" :disabled="!canEdit" size="small" :aria-label="`${p.label} 题测试用例数`" />
                  </td>
                  <td>
                    <div class="flex items-center gap-2">
                      <BalloonDot :label="p.label || '?'" :color="p.rgb" :size="26" />
                      <NSelect class="w-[110px]!" :value="colorOptions.some((o) => o.value === p.rgb) ? p.rgb : null" :options="colorOptions" size="small" placeholder="自定义" :disabled="!canEdit" @update:value="(v: string) => setColor(p, v)" />
                      <input type="color" class="swatch" :value="p.rgb" title="自定义颜色" @input="setColor(p, ($event.target as HTMLInputElement).value)" />
                    </div>
                    <div v-if="similarTo[p.id]" class="mt-1 text-[12px] text-warn">与 {{ similarTo[p.id] }} 题颜色相近，派送时容易拿错</div>
                  </td>
                  <td class="text-right whitespace-nowrap">
                    <button type="button" class="icon-btn" aria-label="上移" :disabled="i === 0" @click="moveProblem(i, -1)"><ChevronLeft :size="15" class="rotate-90" /></button>
                    <button type="button" class="icon-btn" aria-label="下移" :disabled="i === draft.problems.length - 1" @click="moveProblem(i, 1)"><ChevronLeft :size="15" class="-rotate-90" /></button>
                    <button type="button" class="icon-btn text-danger" aria-label="删除题目" @click="removeProblem(i)"><Trash2 :size="15" /></button>
                  </td>
                </tr>
              </tbody>
            </table>
            <div class="px-5 py-2.5 text-[12px] text-ink-3">拖动左侧手柄调整题目顺序。颜色相近的题目会给出提示。修改题号会影响已生成的气球小票，请在赛前确认。</div>
          </div>
        </section>

        <!-- 考试端界面 -->
        <section id="s-client" class="card sec">
          <div class="card-header">
            <h2>考试端界面</h2>
            <div class="flex items-center gap-2">
              <span v-if="dirtySections.has('client')" class="tag tag-warn">有修改</span>
              <RouterLink to="/console/policy" class="btn btn-text btn-sm">网络与行为监控 → 考试端策略</RouterLink>
            </div>
          </div>
          <div class="card-body p-[8px_24px]!">
            <div class="grid grid-cols-2 gap-x-10">
              <div>
                <div class="switch-row"><div>显示{{ terms.members || terms.entry }}头像<small>顶部信息栏显示{{ terms.members || terms.entry }}照片</small></div><NSwitch v-model:value="draft.ui.show_avatar" :disabled="!canEdit" /></div>
                <div class="switch-row"><div>显示机位二维码<small>便于工作人员扫码定位</small></div><NSwitch v-model:value="draft.ui.show_qr" :disabled="!canEdit" /></div>
                <div class="switch-row"><div>顶部显示{{ terms.entry }}信息<small>{{ terms.entryName }}、学校、机位号</small></div><NSwitch v-model:value="draft.ui.show_contestant_info" :disabled="!canEdit" /></div>
              </div>
              <div>
                <div class="switch-row"><div>电子题面<small>开赛后可在考试端查看题目 PDF</small></div><NSwitch v-model:value="draft.ui.enable_statements" :disabled="!canEdit" /></div>
                <div v-if="draft.ui.enable_statements" class="switch-row">
                  <div>题面 PDF<small>{{ draft.statement_pdf_url ? draft.statement_pdf_url.split('/').pop() : '尚未上传' }}</small></div>
                  <label class="btn btn-sm"><Upload :size="14" />{{ uploading === 'statement' ? '上传中…' : draft.statement_pdf_url ? '更换' : '上传' }}<input type="file" accept="application/pdf" hidden @change="uploadAsset('statement', $event)" /></label>
                </div>
                <div class="switch-row"><div>机房概览<small>选手可查看本机房平面图与公告</small></div><NSwitch v-model:value="draft.ui.enable_overview" :disabled="!canEdit" /></div>
                <div class="switch-row"><div>界面主题</div><Segmented v-model="draft.ui.theme" :options="[{ value: 'light', label: '浅色' }, { value: 'dark', label: '深色' }]" aria-label="界面主题" /></div>
              </div>
            </div>
            <div class="switch-row">
              <div>客户端维护口令<small>考试端“本地设置”与打印站“设置”的进入口令；留空表示不修改，未设置过时为 888888</small></div>
              <input v-model="draft.client_admin_pin" type="password" autocomplete="new-password" class="input input-sm w-[200px]!" maxlength="32" placeholder="输入新口令" :disabled="!canEdit" />
            </div>
            <div class="mt-2 border-t border-gray-100 pt-2">
              <div class="py-2 font-medium">教练权限</div>
              <div class="switch-row"><div>教练可查看本校全部{{ terms.entry }}<small>关闭时只显示本人指导的{{ terms.entry }}</small></div><NSwitch v-model:value="draft.coach_view_all_org" :disabled="!canEdit" /></div>
              <div class="switch-row"><div>教练查看画面<small>教练只能查看本人指导的{{ terms.entry }}；画面带水印，每次查看记入操作日志</small></div><NSwitch v-model:value="draft.coach_live_enabled" :disabled="!canEdit" /></div>
              <div v-if="draft.coach_live_enabled" class="sub-opts">
                <div class="flex items-center gap-3 py-1.5"><span class="w-[72px]! text-ink-3">开放时段</span>
                  <Segmented v-model="draft.coach_live_period" :options="[{ value: 'all', label: '全程' }, { value: 'running', label: '仅比赛进行中' }, { value: 'before_freeze', label: '仅封榜前' }]" aria-label="开放时段" />
                </div>
                <div class="flex items-center gap-3 py-1.5"><span class="w-[72px]! text-ink-3">画面延迟</span>
                  <Segmented :model-value="String(draft.coach_live_delay_sec)" :options="[{ value: '0', label: '实时' }, { value: '60', label: '1 分钟' }, { value: '300', label: '5 分钟' }]" aria-label="画面延迟" @update:model-value="(v: string) => (draft!.coach_live_delay_sec = Number(v))" />
                </div>
                <div v-if="stats" class="pt-1 text-[12px] text-ink-3">
                  已关联指导教练 {{ stats.coach_linked }} / {{ terms.entryCount(stats.team_count) }}<template v-if="stats.team_count > stats.coach_linked">，{{ stats.team_count - stats.coach_linked }} {{ terms.unitSuffix }}未关联 <RouterLink to="/console/teams" class="text-brand-500">去关联</RouterLink></template>
                </div>
              </div>
            </div>
          </div>
        </section>

        <!-- 选手须知 -->
        <section id="s-notice" class="card sec">
          <div class="card-header"><h2>选手须知</h2><span class="text-[12px] text-ink-3">检录时在考试端全屏展示，选手阅读后确认</span></div>
          <div class="card-body p-[16px_24px]!">
            <div class="rte">
              <div class="rte-bar">
                <Segmented v-model="noticePreview" :options="[{ value: false as any, label: '编辑' }, { value: true as any, label: '预览' }]" aria-label="须知编辑模式" />
                <span class="ml-auto text-[12px] text-ink-3">支持 **加粗**、1. 编号列表、- 列表</span>
              </div>
              <textarea v-if="!noticePreview" v-model="draft.notice_markdown" class="rte-body" rows="8" placeholder="**比赛纪律**&#10;1. 比赛期间禁止使用手机……" />
              <!-- eslint-disable-next-line vue/no-v-html -->
              <div v-else class="rte-body preview" v-html="noticeHtml || '<p>（空）</p>'" />
            </div>
            <div class="mt-3 flex flex-wrap items-center gap-3">
              <span class="text-[13px] text-ink-2">最短阅读</span>
              <NInputNumber class="w-[110px]!" v-model:value="draft.notice_read_sec" :min="0" :max="300" size="small"><template #suffix>秒</template></NInputNumber>
              <span class="text-[12px] text-ink-3">倒计时结束后选手才能勾选“我已阅读并遵守”</span>
              <button type="button" class="btn btn-sm ml-auto" @click="noticePreview = !noticePreview"><Eye :size="14" />{{ noticePreview ? '返回编辑' : '预览' }}</button>
            </div>
          </div>
        </section>

        <!-- 报名设置 -->
        <section id="s-reg" class="card sec">
          <div class="card-header">
            <h2>报名设置</h2>
            <span v-if="stats" class="tag" :class="stats.registration_open ? 'tag-ok' : 'tag-idle'">{{ stats.registration_open ? '门户报名开放中' : stats.registration_reason || '报名未开放' }}</span>
          </div>
          <div class="card-body body-pad">
            <div class="form-row"><div class="label">公开报名</div><div class="ctl flex items-center gap-3"><NSwitch v-model:value="draft.reg.public_open" :disabled="!canEdit" /><span class="text-[13px] text-ink-3">关闭后门户不显示报名入口，{{ terms.entry }}由各校统一提交</span></div></div>
            <template v-if="draft.reg.public_open">
              <div class="form-row">
                <div class="label">报名时间<small>留空表示不限</small></div>
                <div class="ctl wide flex flex-wrap items-center gap-2">
                  <NDatePicker class="w-[240px]!" v-model:value="draft.reg.start_at" type="datetime" format="yyyy-MM-dd HH:mm" clearable placeholder="开始时间" :disabled="!canEdit" />
                  <span class="text-ink-3">至</span>
                  <NDatePicker class="w-[240px]!" v-model:value="draft.reg.end_at" type="datetime" format="yyyy-MM-dd HH:mm" clearable placeholder="截止时间" :disabled="!canEdit" />
                </div>
              </div>
              <div class="form-row"><div class="label">需要审核</div><div class="ctl flex items-center gap-3"><NSwitch v-model:value="draft.reg.require_review" :disabled="!canEdit" /><span class="text-[13px] text-ink-3">报名提交后由赛务专员在“{{ terms.teamsNav }}”审核通过才生效</span></div></div>
            </template>
            <div class="form-row"><div class="label">自动关闭</div><div class="ctl text-[13px] text-ink-3">比赛进入到位检录后，门户报名自动关闭。</div></div>
          </div>
        </section>

        <div v-if="changedKeys.length" class="save-bar">
          <Info :size="16" /><span>有 {{ changedKeys.length }} 项未保存的修改</span>
          <span class="grow" />
          <button type="button" class="btn" :disabled="saving" @click="discard">放弃</button>
          <button type="button" class="btn btn-primary" :disabled="saving || !canEdit" @click="save"><RefreshCw v-if="saving" :size="14" class="animate-spin" />保存</button>
        </div>
      </fieldset>
    </div>

    <!-- 新建赛事向导 -->
    <NModal v-model:show="wizOpen" :mask-closable="!wizBusy">
      <div class="modal-box lg">
        <div class="modal-head">
          <div><h3>{{ wiz.copy_from ? '复制为新赛事' : '新建赛事' }}</h3><p>完成以下 4 步即可创建，其他设置可稍后在“赛事设置”中修改。</p></div>
        </div>
        <div class="steps">
          <template v-for="(t, i) in ['基本信息', '时间', '赛制', '确认']" :key="t">
            <div class="step" :class="{ active: i === wizStep, done: i < wizStep }"><span class="no">{{ i + 1 }}</span>{{ t }}</div>
            <div v-if="i < 3" class="step-line" :class="{ done: i < wizStep }" />
          </template>
        </div>
        <div class="modal-body">
          <div v-if="wizStep === 0" class="form-grid">
            <div class="field span-2"><label>赛事名称 <span class="req">*</span></label><input v-model="wiz.name" class="input" placeholder="例如：2027 浙江省大学生程序设计竞赛" maxlength="80" /></div>
            <div class="field"><label>简称 <span class="req">*</span></label><input v-model="wiz.short_code" class="input" placeholder="例如：ZJCPC 2027" maxlength="24" /><span class="hint">用于大屏与证书编号</span></div>
            <div class="field"><label>赛事类型</label><Segmented v-model="wiz.contest_type" :options="[{ value: 'provincial', label: '正式赛' }, { value: 'warmup', label: '热身赛' }, { value: 'school', label: '校内赛' }]" aria-label="赛事类型" /></div>
            <div class="field span-2"><label>参赛形式 <span class="req">*</span></label>
              <div class="grid grid-cols-2 gap-3">
                <button type="button" class="option-card" :class="{ active: wiz.participation_mode === 'team' }" @click="wiz.participation_mode = 'team'"><span class="radio" /><span><span class="block font-medium">团队赛</span><span class="block text-[13px] text-ink-3">以队伍为单位排名。适用于区域赛、省赛、邀请赛</span></span></button><!-- copy-ok: label of the team-mode option itself -->
                <button type="button" class="option-card" :class="{ active: wiz.participation_mode === 'individual' }" @click="wiz.participation_mode = 'individual'"><span class="radio" /><span><span class="block font-medium">个人赛</span><span class="block text-[13px] text-ink-3">以个人为单位排名。适用于校赛、新生赛、选拔赛</span></span></button>
              </div>
              <span class="hint">创建后、导入参赛数据前可以修改</span>
            </div>
            <div class="field span-2"><label>举办地点</label><input v-model="wiz.location" class="input" placeholder="学校与楼宇" maxlength="80" /></div>
            <div class="field span-2"><label>从已有赛事复制</label>
              <NSelect v-model:value="wiz.copy_from" :options="[{ value: '', label: '不复制，从空白开始' }, ...contest.contests.map((c) => ({ value: c.id, label: c.name }))]" />
              <span class="hint">复制题目与气球色、考试端界面与须知、小票模板、考试端策略，不复制{{ wizTerms.entry }}与排座结果</span>
            </div>
          </div>
          <div v-else-if="wizStep === 1" class="form-grid">
            <div class="field span-2"><label>开赛时间 <span class="req">*</span></label><NDatePicker class="w-[320px]!" v-model:value="wiz.start_ts" type="datetime" format="yyyy-MM-dd HH:mm" /></div>
            <div class="field"><label>比赛时长</label>
              <Segmented v-model="wiz.duration" :options="[{ value: '18000', label: '5 小时' }, { value: '14400', label: '4 小时' }, { value: '10800', label: '3 小时' }, { value: 'custom', label: '自定义' }]" aria-label="比赛时长" />
              <DurationInput v-if="wiz.duration === 'custom'" v-model="wiz.duration_custom" class="mt-2" :min-seconds="1800" />
            </div>
            <div class="field"><label>封榜</label><Segmented v-model="wiz.freeze" :options="[{ value: '3600', label: '最后 60 分钟' }, { value: '1800', label: '30 分钟' }, { value: '0', label: '不封榜' }]" aria-label="封榜" /></div>
          </div>
          <div v-else-if="wizStep === 2">
            <div class="grid grid-cols-3 gap-3">
              <button v-for="r in [{ v: 'ICPC', t: 'ICPC', d: '罚时 20 分钟，金银铜奖' }, { v: 'CCPC', t: 'CCPC', d: '罚时 20 分钟，金银铜奖' }, { v: 'SCHOOL', t: '校赛', d: '一二三等奖，显示班级' }]" :key="r.v" type="button" class="option-card" :class="{ active: wiz.rule_type === r.v }" @click="wiz.rule_type = r.v">
                <span class="radio" /><span><span class="block font-medium">{{ r.t }}</span><span class="block text-[13px] text-ink-3">{{ r.d }}</span></span>
              </button>
            </div>
            <div class="form-grid mt-4">
              <div class="field"><label>评测系统</label><NSelect v-model:value="wiz.upstream_type" :options="[{ value: 'zjyycoj', label: 'ZJYYCOJ' }, { value: 'domjudge', label: 'DOMjudge' }, { value: 'manual', label: '稍后设置' }]" /></div>
              <div v-if="!wiz.copy_from" class="field"><label>题目数量</label><NInputNumber v-model:value="wiz.problem_count" :min="0" :max="14" /><span class="hint">按默认配色生成，之后可在设置中修改</span></div>
            </div>
          </div>
          <div v-else>
            <div class="summary">
              <dl class="desc-list">
                <dt>赛事名称</dt><dd>{{ wiz.name }}（{{ wiz.short_code }}）</dd>
                <dt>参赛形式</dt><dd>{{ wiz.participation_mode === 'team' ? '团队赛' : '个人赛' }}</dd>
                <dt>开赛时间</dt><dd>{{ fmtDateTime(wiz.start_ts) }}</dd>
                <dt>时长</dt><dd>{{ durLabel(wizDuration) }} · {{ wiz.freeze === '0' ? '不封榜' : `最后 ${Number(wiz.freeze) / 60} 分钟封榜` }}</dd>
                <dt>赛制</dt><dd>{{ wiz.rule_type === 'SCHOOL' ? '校赛' : wiz.rule_type }} · 评测系统 {{ { zjyycoj: 'ZJYYCOJ', domjudge: 'DOMjudge', manual: '稍后设置' }[wiz.upstream_type] }}</dd>
                <dt>复制自</dt><dd>{{ copySource?.name || '不复制' }}</dd>
              </dl>
            </div>
            <div class="alert alert-info mt-4"><Info :size="16" /><div>创建后将进入赛前就绪清单，按清单依次完成{{ wizTerms.entry }}导入、排座等准备工作。</div></div>
          </div>
        </div>
        <div class="modal-foot">
          <button type="button" class="btn" :style="{ visibility: wizStep > 0 ? 'visible' : 'hidden' }" @click="wizStep--"><ChevronLeft :size="16" />上一步</button>
          <div class="flex gap-2">
            <button type="button" class="btn" :disabled="wizBusy" @click="wizOpen = false">取消</button>
            <button type="button" class="btn btn-primary" :disabled="wizBusy" @click="wizNext">{{ wizStep === 3 ? (wizBusy ? '创建中…' : '创建赛事') : '下一步' }}</button>
          </div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.settings { display: grid; grid-template-columns: 200px minmax(0, 1fr); gap: 24px; align-items: start; }
.anchor-nav { position: sticky; top: 20px; display: flex; flex-direction: column; gap: 2px; }
.anchor-nav a { display: block; padding: 7px 12px; border-left: 2px solid var(--border); color: var(--text-2); font-size: 14px; text-decoration: none; }
.anchor-nav a:hover { color: var(--text-1); }
.anchor-nav a.active { border-left-color: var(--brand-500); color: var(--brand-600); font-weight: 500; background: linear-gradient(90deg, var(--brand-50), transparent); }
.anchor-nav .dirty { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: var(--warn); margin-left: 6px; vertical-align: 2px; }
.sec { scroll-margin-top: 20px; margin-bottom: 16px; }
.body-pad { padding: 4px 24px; }
.form-row { display: grid; grid-template-columns: 160px minmax(0, 1fr); gap: 16px; padding: 14px 0; border-bottom: 1px dashed var(--gray-100); align-items: start; }
.form-row:last-child { border-bottom: 0; }
.form-row .label { color: var(--text-2); font-size: 14px; padding-top: 6px; }
.form-row .label small { display: block; color: var(--text-3); font-size: 12px; margin-top: 2px; }
.ctl { max-width: 560px; }
.ctl.wide { max-width: none; }
.locked { opacity: .6; pointer-events: none; }
.option-card .radio { width: 16px; height: 16px; border-radius: 50%; border: 1.5px solid var(--gray-300); flex: none; margin-top: 2px; box-sizing: border-box; }
.option-card.active .radio { border: 5px solid var(--brand-500); }
.check { display: inline-flex; align-items: center; gap: 8px; font-size: 14px; color: var(--text-1); cursor: pointer; }
.stepper { display: inline-flex; align-items: center; }
.stepper .btn { width: 34px; padding: 0; justify-content: center; }
.stepper .btn:first-child { border-radius: 8px 0 0 8px; }
.stepper .btn:last-child { border-radius: 0 8px 8px 0; }
.stepper .v { height: 34px; width: 96px; border-top: 1px solid var(--border-strong); border-bottom: 1px solid var(--border-strong); display: grid; place-items: center; font-family: var(--font-num); box-sizing: border-box; }
.banner { width: 180px; height: 60px; border-radius: 8px; overflow: hidden; background: linear-gradient(120deg, #1c48b0, #3370ff 60%, #5b8cff); color: #fff; display: grid; place-items: center; font-size: 12px; }
.banner img { width: 100%; height: 100%; object-fit: cover; }
.btn.disabled { opacity: .5; pointer-events: none; }
.prob td { padding-top: 8px; padding-bottom: 8px; }
.drag { cursor: grab; color: var(--text-4); }
.prob tr.dragging td { background: var(--brand-50); opacity: .7; }
.swatch { width: 30px; height: 30px; padding: 0; border: 1px solid var(--border-strong); border-radius: 6px; background: none; cursor: pointer; }
.switch-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 0; border-bottom: 1px dashed var(--gray-100); font-size: 14px; color: var(--text-1); }
.switch-row:last-child { border-bottom: 0; }
.switch-row small { display: block; color: var(--text-3); font-size: 12px; }
.sub-opts { padding: 4px 0 12px 16px; border-left: 2px solid var(--brand-100); font-size: 14px; }
.rte { border: 1px solid var(--border-strong); border-radius: 8px; overflow: hidden; }
.rte-bar { display: flex; align-items: center; gap: 8px; padding: 6px; border-bottom: 1px solid var(--border); background: var(--bg-subtle); }
.rte-body { display: block; width: 100%; box-sizing: border-box; padding: 14px 16px; min-height: 170px; line-height: 1.8; outline: none; border: 0; resize: vertical; font: inherit; font-size: 14px; color: var(--text-1); }
.rte-body.preview :deep(ol), .rte-body.preview :deep(ul) { margin: 0; padding-left: 20px; }
.rte-body.preview :deep(p) { margin: 0 0 4px; }
.save-bar { position: sticky; bottom: 16px; margin-top: 16px; display: flex; align-items: center; gap: 12px; padding: 10px 12px 10px 20px; border-radius: 12px; background: var(--gray-900); color: #fff; box-shadow: var(--shadow-xl); z-index: 5; }
.save-bar .btn { background: rgba(255,255,255,.08); border-color: rgba(255,255,255,.16); color: #fff; }
.save-bar .btn-primary { background: var(--brand-500); border-color: var(--brand-500); }
.summary { background: var(--bg-subtle); border: 1px solid var(--border); border-radius: 10px; padding: 16px; }
@media (max-width: 1100px) {
  .settings { grid-template-columns: 1fr; }
  .anchor-nav { position: static; flex-direction: row; flex-wrap: wrap; }
}
</style>
