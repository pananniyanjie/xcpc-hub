<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { NInput, NModal, NSelect, NSwitch } from 'naive-ui'
import { AlertTriangle, ChevronDown, ChevronUp, History, Info, Minus, Plus, Search, Send, Trash2, Undo2, X, Check } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 原型 console-awards.html：左侧改规则、右侧即时预览；分界线可上下移动；取消资格来自告警终判，不能在此修改；人工调整必须填写理由。
 * 草稿 PUT /awards/draft；预览 POST /awards/preview；发布 POST /awards/publish（输入“发布”确认）；30 分钟内可撤回。
 */
type Tier = 't1' | 't2' | 't3' | 'hm'
type TierOrNone = Tier | 'none'
type CustomKind = 'champion' | 'runner_up' | 'third_place' | 'tier_medal' | 'tier_prize' | 'solve_threshold' | 'best_girl' | 'best_freshman' | 'most_ac' | 'last_ac' | 'first_blood' | 'manual'
interface CustomAwardRule {
  id: string
  enabled: boolean
  kind: CustomKind
  citation: string
  award_tier?: string
  display_mode?: 'DETAIL' | 'LIST'
  sub_tier?: Tier
  quota_mode?: 'fixed' | 'ratio'
  quota_value?: number
  min_solved?: number
  max_solved?: number
  exclude_tiered?: boolean
  per_problem?: boolean
  team_ids?: string[]
}
interface Rule {
  scheme: 'MEDAL' | 'PRIZE' | 'HYBRID'; mode: 'ratio' | 'fixed'; quotas: Record<Tier, number>; require_ac: boolean; exclude_star: boolean; org_cap_t1: number
  specials: {
    first_solve: 'off' | 'per_problem' | 'overall'; best_girl: boolean; best_freshman: boolean; tenacity: 'off' | 'last_ac' | 'most_submissions'
    champion?: boolean; runner_up?: boolean; third_place?: boolean; most_ac?: boolean
  }
  custom_items?: CustomAwardRule[]
}
interface Adj { team_id: string; tier: TierOrNone; reason: string; actor?: string; at?: string }
interface Pool { id: string; name: string; scope_id: string; rule: Rule; adjustments: Adj[]; status?: string }
interface Row {
  rank: number; team_id: string; name: string; org: string; solved: number; penalty: number; status: 'ok' | 'star' | 'dq' | 'no_ac'; dq_reason?: string
  auto_tier: TierOrNone; tier: TierOrNone; adjusted: boolean; reason?: string; adj_actor?: string; specials: string[]; tied_above: boolean
}
interface Result {
  total: number; eligible: number; excluded: Record<string, number>; counts: Record<Tier, number>; final: Record<Tier, number>; targets: Record<Tier, number>
  rows: Row[]; specials: { key: string; citation: string; team_ids: string[] }[]; adjusted: number; finalized: boolean
}

const TIERS: Tier[] = ['t1', 't2', 't3', 'hm']
const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const canEdit = computed(() => session.hasPerm('award.edit'))
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const tierName = (t: TierOrNone, scheme = rule.value?.scheme) =>
  t === 'none' ? '无' : (scheme === 'PRIZE' ? { t1: '一等奖', t2: '二等奖', t3: '三等奖', hm: '优胜奖' } : { t1: '金牌', t2: '银牌', t3: '铜牌', hm: '优胜奖' })[t]
const TIER_TAG: Record<Tier, string> = { t1: 'tag-gold', t2: 'tag-silver', t3: 'tag-bronze', hm: 'tag-info' }
const MEDAL: Record<Tier, string> = { t1: 'm-gold', t2: 'm-silver', t3: 'm-bronze', hm: 'm-hm' }

/* ---------- 状态 ---------- */
const pools = ref<Pool[]>([])
const savedJSON = ref('')
const activeIdx = ref(0)
const published = ref(false)
const publishedAt = ref('')
const validCerts = ref(0)
const scopes = ref<{ id: string; name: string }[]>([])
const pool = computed(() => pools.value[activeIdx.value])
const rule = computed(() => pool.value?.rule)
const dirty = computed(() => !!savedJSON.value && JSON.stringify(pools.value) !== savedJSON.value)
const nowMs = ref(Date.now())
let clock = 0

function normRule(r: any): Rule {
  const scheme = r?.scheme === 'PRIZE' ? 'PRIZE' : r?.scheme === 'HYBRID' ? 'HYBRID' : 'MEDAL'
  return {
    scheme,
    mode: r?.mode === 'fixed' ? 'fixed' : 'ratio',
    quotas: { t1: Number(r?.quotas?.t1 ?? 10), t2: Number(r?.quotas?.t2 ?? 20), t3: Number(r?.quotas?.t3 ?? 30), hm: Number(r?.quotas?.hm ?? 0) },
    require_ac: r?.require_ac !== false,
    exclude_star: r?.exclude_star !== false,
    org_cap_t1: Number(r?.org_cap_t1 || 0),
    specials: {
      first_solve: r?.specials?.first_solve || 'off',
      best_girl: !!r?.specials?.best_girl,
      best_freshman: !!r?.specials?.best_freshman,
      tenacity: r?.specials?.tenacity || 'off',
      champion: !!r?.specials?.champion,
      runner_up: !!r?.specials?.runner_up,
      third_place: !!r?.specials?.third_place,
      most_ac: !!r?.specials?.most_ac,
    },
    custom_items: Array.isArray(r?.custom_items)
      ? r.custom_items.map((it: any, idx: number) => ({
          id: it.id || `ci_${idx + 1}`,
          enabled: it.enabled !== false,
          kind: it.kind || 'solve_threshold',
          citation: it.citation || '',
          award_tier: it.award_tier || '',
          display_mode: it.display_mode === 'LIST' ? 'LIST' : 'DETAIL',
          sub_tier: it.sub_tier || 't1',
          quota_mode: it.quota_mode === 'ratio' ? 'ratio' : 'fixed',
          quota_value: Number(it.quota_value ?? 1),
          min_solved: Number(it.min_solved ?? 1),
          max_solved: Number(it.max_solved ?? 0),
          exclude_tiered: !!it.exclude_tiered,
          per_problem: it.per_problem !== false,
          team_ids: Array.isArray(it.team_ids) ? it.team_ids : [],
        }))
      : [],
  }
}
function normPools(list: any[]): Pool[] {
  return list.map((p) => ({ id: p.id || '', name: p.name || '奖项池', scope_id: p.scope_id || '', rule: normRule(p.rule), adjustments: (p.adjustments || []).map((a: any) => ({ team_id: a.team_id, tier: a.tier, reason: a.reason || '', actor: a.actor, at: a.at })) }))
}
async function load() {
  if (!cid.value) return
  try {
    const [st, sc] = await Promise.all([api.get<any>(base('/awards/state')), api.get<any[]>(base('/team-scopes')).catch(() => [])])
    pools.value = normPools(st.pools || [])
    savedJSON.value = JSON.stringify(pools.value)
    published.value = !!st.published
    publishedAt.value = st.published_at || ''
    validCerts.value = st.valid_certificates || 0
    scopes.value = (Array.isArray(sc) ? sc : []).map((x) => ({ id: x.id, name: x.name }))
    if (activeIdx.value >= pools.value.length) activeIdx.value = 0
    await preview()
  } catch (e: any) {
    toast.error(e?.message || '读取评奖设置失败')
  }
}
watch(cid, load, { immediate: true })

/* ---------- 预览 ---------- */
const result = ref<Result | null>(null)
const loadingPreview = ref(false)
let previewTimer = 0
async function preview() {
  const p = pool.value
  if (!p) return
  loadingPreview.value = true
  try {
    result.value = await api.post<Result>(base('/awards/preview'), { pool_id: p.id, name: p.name, scope_id: p.scope_id, rule: p.rule, adjustments: p.adjustments })
  } catch (e: any) {
    toast.error(e?.message || '预览失败')
  } finally {
    loadingPreview.value = false
  }
}
watch(() => JSON.stringify([pool.value?.rule, pool.value?.adjustments, pool.value?.scope_id, activeIdx.value]), () => {
  window.clearTimeout(previewTimer)
  previewTimer = window.setTimeout(preview, 300)
})

/* ---------- 规则 ---------- */
const step = computed(() => (rule.value?.mode === 'ratio' ? 5 : 1))
function adjQuota(t: Tier, d: number) {
  if (!rule.value || !canEdit.value) return
  const max = rule.value.mode === 'ratio' ? 100 : 9999
  rule.value.quotas[t] = Math.min(max, Math.max(0, Math.round((rule.value.quotas[t] + d * step.value) * 100) / 100))
}
function setMode(m: 'ratio' | 'fixed') {
  if (!rule.value || rule.value.mode === m) return
  const r = rule.value
  const n = result.value?.eligible || 0
  // 切换时按当前有效队数换算，保持名额大致不变
  for (const t of TIERS) {
    r.quotas[t] = m === 'fixed' ? result.value?.targets?.[t] ?? 0 : n ? Math.round((r.quotas[t] / n) * 1000) / 10 : 0
  }
  r.mode = m
}
const modeModel = computed({ get: () => rule.value?.mode || 'ratio', set: (v: 'ratio' | 'fixed') => setMode(v) })
/** 移动分界线：按当前结果改为固定数量，上一档 ±1 */
function moveCut(t: Tier, d: number) {
  if (!rule.value || !result.value || !canEdit.value) return
  const r = rule.value
  if (r.mode !== 'fixed') {
    for (const x of TIERS) r.quotas[x] = result.value.counts[x] || 0
    r.mode = 'fixed'
    toast.info('移动分界线后改为“按固定数量”计算')
  }
  r.quotas[t] = Math.max(0, r.quotas[t] + d)
  const i = TIERS.indexOf(t)
  const next = TIERS[i + 1]
  if (next && r.quotas[next] - d >= 0) r.quotas[next] -= d
}

/* ---------- 自定义混合发奖与预设模板 ---------- */
const customKindOpts = computed(() => [
  { value: 'champion', label: '冠军（第 1 名）' },
  { value: 'runner_up', label: '亚军（第 2 名）' },
  { value: 'third_place', label: '季军（第 3 名）' },
  { value: 'tier_medal', label: '金 / 银 / 铜牌档位（混合名额）' },
  { value: 'tier_prize', label: '一 / 二 / 三等奖档位（混合名额）' },
  { value: 'solve_threshold', label: '解题奖（解出达到指定题数）' },
  { value: 'best_girl', label: `${terms.value.bestGirl}（可设名额）` },
  { value: 'best_freshman', label: `${terms.value.bestFreshman}（可设名额）` },
  { value: 'most_ac', label: '最多解题奖（全场最多 AC）' },
  { value: 'last_ac', label: '最后解题奖（全场最后 AC）' },
  { value: 'first_blood', label: '一血奖（按题或全场首杀）' },
  { value: 'manual', label: `指定颁奖（直接指定获奖${terms.value.entry}）` },
])
const allTeamOpts = computed(() =>
  (result.value?.rows || [])
    .filter((r) => r.status !== 'dq')
    .map((r) => ({ value: r.team_id, label: `#${r.rank} ${r.name}${r.org ? ' · ' + r.org : ''}（${r.solved} 题）` })),
)
function defaultCitationForKind(kind: CustomKind): string {
  switch (kind) {
    case 'champion': return '冠军'
    case 'runner_up': return '亚军'
    case 'third_place': return '季军'
    case 'tier_medal': return '金牌'
    case 'tier_prize': return '一等奖'
    case 'solve_threshold': return '解题先锋奖'
    case 'best_girl': return terms.value.bestGirl
    case 'best_freshman': return terms.value.bestFreshman
    case 'most_ac': return '最多解题奖'
    case 'last_ac': return '顽强拼搏奖'
    case 'first_blood': return '一血奖'
    case 'manual': return '特别荣誉奖'
  }
}
function addCustomItem(kind: CustomKind = 'solve_threshold') {
  if (!rule.value || !canEdit.value) return
  if (!rule.value.custom_items) rule.value.custom_items = []
  rule.value.custom_items.push({
    id: `ci_${Date.now()}_${rule.value.custom_items.length + 1}`,
    enabled: true,
    kind,
    citation: defaultCitationForKind(kind),
    display_mode: kind === 'solve_threshold' ? 'LIST' : 'DETAIL',
    sub_tier: 't1',
    quota_mode: 'fixed',
    quota_value: kind === 'tier_medal' || kind === 'tier_prize' ? 3 : 1,
    min_solved: 1,
    max_solved: 0,
    exclude_tiered: true,
    per_problem: true,
    team_ids: [],
  })
}
function onCustomKindChange(item: CustomAwardRule, kind: CustomKind) {
  item.kind = kind
  item.citation = defaultCitationForKind(kind)
  if (kind === 'solve_threshold') item.display_mode = 'LIST'
}
function removeCustomItem(idx: number) {
  if (!rule.value?.custom_items || !canEdit.value) return
  rule.value.custom_items.splice(idx, 1)
}
function applyPreset(preset: 'icpc_std' | 'campus_hybrid' | 'pure_custom') {
  if (!rule.value || !canEdit.value) return
  const r = rule.value
  if (preset === 'icpc_std') {
    r.scheme = 'MEDAL'
    r.mode = 'ratio'
    r.quotas = { t1: 10, t2: 20, t3: 30, hm: 0 }
    r.require_ac = true
    r.exclude_star = true
    r.specials = { first_solve: 'per_problem', best_girl: true, best_freshman: false, tenacity: 'last_ac', champion: true, runner_up: true, third_place: true, most_ac: false }
    r.custom_items = []
    toast.ok('已套用「冠亚季 + 金银铜标准模板」')
  } else if (preset === 'campus_hybrid') {
    r.scheme = 'HYBRID'
    r.mode = 'ratio'
    r.quotas = { t1: 10, t2: 20, t3: 30, hm: 0 }
    r.require_ac = true
    r.exclude_star = true
    r.specials = { first_solve: 'per_problem', best_girl: true, best_freshman: true, tenacity: 'last_ac', champion: true, runner_up: true, third_place: true, most_ac: true }
    r.custom_items = [
      { id: `ci_${Date.now()}_p1`, enabled: true, kind: 'tier_prize', citation: '一等奖', sub_tier: 't1', quota_mode: 'ratio', quota_value: 10, display_mode: 'DETAIL' },
      { id: `ci_${Date.now()}_p2`, enabled: true, kind: 'tier_prize', citation: '二等奖', sub_tier: 't2', quota_mode: 'ratio', quota_value: 20, display_mode: 'DETAIL' },
      { id: `ci_${Date.now()}_p3`, enabled: true, kind: 'tier_prize', citation: '三等奖', sub_tier: 't3', quota_mode: 'ratio', quota_value: 30, display_mode: 'DETAIL' },
      { id: `ci_${Date.now()}_sv`, enabled: true, kind: 'solve_threshold', citation: '解题鼓励奖', min_solved: 1, max_solved: 0, exclude_tiered: true, display_mode: 'LIST' },
    ]
    toast.ok('已套用「冠亚季 + 奖牌与一二三等奖 + 解题奖混合模板」')
  } else {
    r.scheme = 'HYBRID'
    r.mode = 'fixed'
    r.quotas = { t1: 0, t2: 0, t3: 0, hm: 0 }
    r.specials = { first_solve: 'off', best_girl: false, best_freshman: false, tenacity: 'off', champion: false, runner_up: false, third_place: false, most_ac: false }
    if (!r.custom_items?.length) {
      addCustomItem('champion')
      addCustomItem('solve_threshold')
      addCustomItem('manual')
    }
    toast.ok('已切换为「纯自定义组合发奖模式」，请在下方自由编排奖项条件')
  }
}

/* ---------- 奖项池 ---------- */
const poolModal = ref(false)
const poolForm = reactive({ name: '', scope_id: '' })
function addPool() {
  poolForm.name = ''
  poolForm.scope_id = scopes.value.find((s) => !pools.value.some((p) => p.scope_id === s.id))?.id || ''
  poolModal.value = true
}
function confirmPool() {
  if (!poolForm.name.trim()) return toast.warn('请填写奖项池名称')
  pools.value.push({ id: '', name: poolForm.name.trim(), scope_id: poolForm.scope_id, rule: normRule(pool.value?.rule), adjustments: [] })
  activeIdx.value = pools.value.length - 1
  poolModal.value = false
}
function removePool(i: number) {
  if (pools.value.length <= 1) return
  if (!window.confirm(`删除奖项池“${pools.value[i].name}”？保存草稿后生效。`)) return
  pools.value.splice(i, 1)
  activeIdx.value = 0
}
const scopeOpts = computed(() => [{ value: '', label: `全部${terms.value.entry}` }, ...scopes.value.map((s) => ({ value: s.id, label: s.name }))])

/* ---------- 人工调整 ---------- */
const adjModal = ref(false)
const adjForm = reactive({ team_id: '', name: '', from: 'none' as TierOrNone, auto: 'none' as TierOrNone, tier: 'none' as TierOrNone, reason: '' })
function openAdjust(r: Row) {
  Object.assign(adjForm, { team_id: r.team_id, name: r.name, from: r.tier, auto: r.auto_tier, tier: r.tier, reason: r.reason || '' })
  adjModal.value = true
}
function saveAdjust() {
  if (!pool.value) return
  if (!adjForm.reason.trim()) return toast.warn('请填写调整理由')
  const list = pool.value.adjustments.filter((a) => a.team_id !== adjForm.team_id)
  if (adjForm.tier !== adjForm.auto) list.push({ team_id: adjForm.team_id, tier: adjForm.tier, reason: adjForm.reason.trim(), actor: session.displayName })
  pool.value.adjustments = list
  adjModal.value = false
}
function revertAdjust(teamId: string) {
  if (!pool.value) return
  pool.value.adjustments = pool.value.adjustments.filter((a) => a.team_id !== teamId)
}
const tierOpts = computed(() => [...TIERS.map((t) => ({ value: t, label: tierName(t) })), { value: 'none' as const, label: '无' }])

/* ---------- 预览表 ---------- */
const kw = ref('')
const expanded = ref<Record<string, boolean>>({})
const SHOW = 8
const groups = computed(() => {
  const res = result.value
  if (!res) return []
  const k = kw.value.trim().toLowerCase()
  const match = (r: Row) => !k || r.name.toLowerCase().includes(k) || r.org.toLowerCase().includes(k)
  const out: { key: string; title: string; tier?: Tier; rows: Row[]; total: number }[] = []
  for (const t of TIERS) {
    const rows = res.rows.filter((r) => r.tier === t)
    if (rows.length || res.counts[t]) out.push({ key: t, title: tierName(t), tier: t, rows: rows.filter(match), total: rows.length })
  }
  const none = res.rows.filter((r) => r.tier === 'none' && r.status === 'ok')
  out.push({ key: 'none', title: '未获奖', rows: none.filter(match), total: none.length })
  const out2 = res.rows.filter((r) => r.status !== 'ok' && r.tier === 'none')
  if (out2.length) out.push({ key: 'out', title: '不参与评奖', rows: out2.filter(match), total: out2.length })
  return out
})
const STATUS_TEXT = computed<Record<string, string>>(() => ({ star: terms.value.starTag, no_ac: '未通过题目', dq: '取消资格' }))

/* ---------- 保存 / 发布 / 撤回 ---------- */
const busy = ref(false)
async function saveDraft(silent = false) {
  busy.value = true
  try {
    const r = await api.put<any>(base('/awards/draft'), { pools: pools.value })
    ;(r.ids || []).forEach((id: string, i: number) => pools.value[i] && (pools.value[i].id = id))
    savedJSON.value = JSON.stringify(pools.value)
    if (!silent) toast.ok('草稿已保存')
    return true
  } catch (e: any) {
    const c = e?.raw?.conflicts
    toast.error(c?.length ? `${e.message}（如 ${c[0].pool_a} 与 ${c[0].pool_b}）` : e?.message || '保存失败')
    return false
  } finally {
    busy.value = false
  }
}
const pubModal = ref(false)
const pubConfirm = ref('')
const pubSummary = ref<{ name: string; counts: string; specials: string; adjusted: number }[]>([])
async function openPublish() {
  busy.value = true
  try {
    const list = []
    for (const p of pools.value) {
      const r = await api.post<Result>(base('/awards/preview'), { pool_id: p.id, name: p.name, scope_id: p.scope_id, rule: p.rule, adjustments: p.adjustments })
      list.push({
        name: p.name,
        counts: TIERS.filter((t) => r.final[t]).map((t) => `${tierName(t, p.rule.scheme)} ${r.final[t]}`).join(' / ') || '无',
        specials: r.specials.length ? r.specials.map((s) => s.citation).join('、') : '无',
        adjusted: r.adjusted,
      })
    }
    pubSummary.value = list
    pubConfirm.value = ''
    pubModal.value = true
  } catch (e: any) {
    toast.error(e?.message || '计算失败')
  } finally {
    busy.value = false
  }
}
async function doPublish() {
  if (pubConfirm.value.trim() !== '发布') return toast.warn('请输入“发布”以确认')
  busy.value = true
  try {
    await api.post(base('/awards/publish'), { pools: pools.value, confirm: '发布' })
    pubModal.value = false
    toast.ok('评奖结果已发布，30 分钟内可撤回')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '发布失败')
  } finally {
    busy.value = false
  }
}
const revokeLeft = computed(() => {
  const t = Date.parse(publishedAt.value)
  return isNaN(t) ? 0 : Math.max(0, Math.floor((t + 30 * 60000 - nowMs.value) / 1000))
})
const canRevoke = computed(() => published.value && (revokeLeft.value > 0 || validCerts.value === 0))
async function revoke() {
  if (!window.confirm('撤回后，公开榜单、颁奖大屏中的获奖信息会被移除，评奖回到草稿状态。确定撤回吗？')) return
  try {
    await api.post(base('/awards/revoke'))
    toast.ok('已撤回，评奖回到草稿状态')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '撤回失败')
  }
}
const fmtTime = (s: string) => {
  const d = new Date(s)
  return isNaN(d.getTime()) ? '' : `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

/* ---------- 历史版本 ---------- */
const histOpen = ref(false)
const history = ref<{ id: string; action: string; summary: string; actor: string; created_at: string; restorable: boolean }[]>([])
const ACTION_CN: Record<string, string> = { draft: '保存草稿', publish: '发布', revoke: '撤回' }
async function openHistory() {
  try {
    history.value = await api.get(base('/awards/history'))
    histOpen.value = true
  } catch (e: any) {
    toast.error(e?.message || '读取历史失败')
  }
}
async function restore(id: string) {
  if (dirty.value && !window.confirm('当前有未保存的修改，载入历史版本会覆盖它们，继续吗？')) return
  try {
    const r = await api.get<any>(base(`/awards/history?id=${encodeURIComponent(id)}`))
    const list = normPools(Array.isArray(r.pools) ? r.pools : [])
    if (!list.length) return toast.warn('该版本没有可载入的内容')
    pools.value = list
    activeIdx.value = 0
    histOpen.value = false
    toast.info('已载入为草稿，确认后请保存或发布')
  } catch (e: any) {
    toast.error(e?.message || '载入失败')
  }
}

/* ---------- 步骤 ---------- */
const steps = computed(() => {
  const adjusted = pools.value.some((p) => p.adjustments.length)
  return [
    { t: '设置规则', done: true },
    { t: '预览结果', done: !!result.value },
    { t: '人工调整', done: adjusted || published.value },
    { t: '发布', done: published.value && !dirty.value },
  ]
})
const activeStep = computed(() => {
  const i = steps.value.findIndex((s) => !s.done)
  return i === -1 ? 4 : i
})

/* ---------- 离开保护 ---------- */
const beforeUnload = (e: BeforeUnloadEvent) => {
  if (dirty.value) e.preventDefault()
}
onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload)
  clock = window.setInterval(() => (nowMs.value = Date.now()), 1000)
})
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  window.clearInterval(clock)
})
onBeforeRouteLeave(() => !dirty.value || window.confirm('评奖设置有未保存的修改，离开会丢失，继续吗？'))
</script>

<template>
  <div class="page pb-0">
    <PageHeader title="评奖" crumb="赛后">
      <template #actions>
        <span v-if="published && !dirty" class="tag tag-ok">已发布 · {{ fmtTime(publishedAt) }}</span>
        <span v-else-if="published" class="tag tag-warn">已发布 · 有未发布的修改</span>
        <span v-else class="tag tag-warn">草稿 · 未发布</span>
        <button type="button" class="btn" @click="openHistory"><History :size="15" />历史版本</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else-if="pool && rule">
      <div class="card mb-4 px-5 py-4">
        <div class="steps">
          <template v-for="(s, i) in steps" :key="s.t">
            <div class="step" :class="{ done: s.done && i !== activeStep, active: i === activeStep }">
              <span class="no"><Check v-if="s.done && i !== activeStep" :size="13" /><template v-else>{{ i + 1 }}</template></span>{{ s.t }}
            </div>
            <div v-if="i < steps.length - 1" class="step-line" :class="{ done: s.done }" />
          </template>
        </div>
      </div>

      <div v-if="result" class="alert mb-4" :class="result.finalized ? 'alert-info' : 'alert-warn'">
        <Info v-if="result.finalized" :size="16" /><AlertTriangle v-else :size="16" />
        <div>
          <template v-if="result.finalized">评奖基于<strong>终榜（已揭榜）</strong>计算。</template>
          <template v-else>尚未揭榜，以下按<strong>当前完整成绩</strong>预览，揭榜前请勿发布。</template>
          有效参赛 <b class="num">{{ result.eligible }}</b> {{ terms.short }}：共 {{ result.total }} {{ terms.short }}<template v-if="result.excluded.star">，排除{{ terms.starTag }} {{ result.excluded.star }} {{ terms.short }}</template><template v-if="result.excluded.dq">、确认违规 {{ result.excluded.dq }} {{ terms.short }}</template><template v-if="result.excluded.no_ac">、未通过题目 {{ result.excluded.no_ac }} {{ terms.short }}</template>。
        </div>
      </div>

      <div class="mb-3 flex flex-wrap items-center gap-2">
        <div class="pool-tabs">
          <button v-for="(p, i) in pools" :key="i" type="button" class="pool-tab" :class="{ active: i === activeIdx }" @click="activeIdx = i">
            {{ p.name }}<span class="text-ink-4">{{ p.scope_id ? ` · ${scopes.find((s) => s.id === p.scope_id)?.name || '已删除的范围'}` : '' }}</span>
            <X v-if="canEdit && pools.length > 1 && i === activeIdx" :size="13" class="ml-1" @click.stop="removePool(i)" />
          </button>
        </div>
        <button v-if="canEdit" type="button" class="btn btn-sm" @click="addPool"><Plus :size="13" />奖项池</button>
        <span class="text-xs text-ink-3">不同组别分开评奖时，可为每个组别建一个奖项池；同一{{ terms.entry }}只能进入一个奖项池。</span>
      </div>

      <div class="grid items-start gap-4 grid-cols-[420px_minmax(0,_1fr)]!">
        <!-- 规则 -->
        <div class="flex flex-col gap-4">
          <div class="card">
            <div class="card-header"><h3>范围与奖项体系</h3></div>
            <div class="card-body flex flex-col gap-3">
              <div class="field">
                <label>评奖范围</label>
                <NSelect v-model:value="pool.scope_id" :options="scopeOpts" :disabled="!canEdit" />
              </div>
              <div class="grid grid-cols-1 gap-2">
                <button v-for="s in [{ v: 'MEDAL', t: '金 / 银 / 铜牌', d: '区域赛、省赛常用' }, { v: 'PRIZE', t: '一 / 二 / 三等奖', d: '校赛、选拔赛常用' }, { v: 'HYBRID', t: '自定义混合发奖', d: '自由组合冠亚季、奖牌、一二三等奖、解题奖与指定颁奖' }] as const" :key="s.v" type="button" class="option-card" :class="{ active: rule.scheme === s.v }" :disabled="!canEdit" @click="rule.scheme = s.v">
                  <span class="radio" /><span class="text-left"><span class="block font-medium">{{ s.t }}</span><span class="block text-[13px] text-ink-3">{{ s.d }}</span></span>
                </button>
              </div>
              <div v-if="canEdit" class="flex flex-wrap items-center gap-1.5 pt-1">
                <span class="text-xs text-ink-3">快速模板：</span>
                <button type="button" class="btn btn-sm" @click="applyPreset('icpc_std')">冠亚季+金银铜</button>
                <button type="button" class="btn btn-sm" @click="applyPreset('campus_hybrid')">校赛混合发奖</button>
                <button type="button" class="btn btn-sm" @click="applyPreset('pure_custom')">纯自定义组合</button>
              </div>
            </div>
          </div>

          <div class="card">
            <div class="card-header">
              <h3>名额</h3>
              <Segmented v-model="modeModel" :options="[{ value: 'ratio', label: '按比例' }, { value: 'fixed', label: '按固定数量' }]" aria-label="名额方式" />
            </div>
            <div class="card-body py-1.5">
              <div v-for="t in TIERS" :key="t" class="quota-row">
                <span class="flex items-center gap-2"><i class="medal" :class="MEDAL[t]" />{{ tierName(t) }}</span>
                <div class="stepper-ctl">
                  <button type="button" class="btn" :disabled="!canEdit" aria-label="减少" @click="adjQuota(t, -1)"><Minus :size="13" /></button>
                  <span class="v">{{ rule.quotas[t] }}{{ rule.mode === 'ratio' ? '%' : '' }}</span>
                  <button type="button" class="btn" :disabled="!canEdit" aria-label="增加" @click="adjQuota(t, 1)"><Plus :size="13" /></button>
                </div>
                <span class="eq">= <b>{{ result?.counts[t] ?? '—' }}</b> {{ terms.short }}<template v-if="result && result.counts[t] > result.targets[t]">（含并列 {{ result.counts[t] - result.targets[t] }}）</template></span>
              </div>
              <div class="py-2 text-xs text-ink-3">{{ rule.mode === 'ratio' ? `按有效${terms.entries}数计算，名额向上取整；` : '' }}末位同题同罚时的{{ terms.entry }}并列获奖。</div>
            </div>
          </div>

          <div class="card">
            <div class="card-header"><h3>附加规则</h3></div>
            <div class="card-body py-1">
              <div class="rule-line"><div>至少通过 1 题<small>未通过任何题目的{{ terms.entry }}不参与评奖</small></div><NSwitch v-model:value="rule.require_ac" :disabled="!canEdit" /></div>
              <div class="rule-line">
                <div>同校获奖上限<small>每校获得{{ tierName('t1') }}的{{ terms.entry }}数，超出的顺延到下一档；0 表示不限</small></div>
                <div class="stepper-ctl">
                  <button type="button" class="btn" :disabled="!canEdit" @click="rule.org_cap_t1 = Math.max(0, rule.org_cap_t1 - 1)"><Minus :size="13" /></button>
                  <span class="v">{{ rule.org_cap_t1 }}</span>
                  <button type="button" class="btn" :disabled="!canEdit" @click="rule.org_cap_t1++"><Plus :size="13" /></button>
                </div>
              </div>
              <div class="rule-line"><div>排除{{ terms.starTag }}<small>{{ terms.starTag }}保留排名展示，不占用名额</small></div><NSwitch v-model:value="rule.exclude_star" :disabled="!canEdit" /></div>
            </div>
          </div>

          <div class="card">
            <div class="card-header"><h3>冠亚季军与特别奖</h3></div>
            <div class="card-body py-1">
              <div class="flex flex-wrap gap-5 py-2.5 border-b border-[var(--gray-100)] text-[14px]">
                <label class="inline-flex items-center gap-1.5 cursor-pointer"><input v-model="rule.specials.champion" type="checkbox" :disabled="!canEdit" />冠军</label>
                <label class="inline-flex items-center gap-1.5 cursor-pointer"><input v-model="rule.specials.runner_up" type="checkbox" :disabled="!canEdit" />亚军</label>
                <label class="inline-flex items-center gap-1.5 cursor-pointer"><input v-model="rule.specials.third_place" type="checkbox" :disabled="!canEdit" />季军</label>
                <label class="inline-flex items-center gap-1.5 cursor-pointer"><input v-model="rule.specials.most_ac" type="checkbox" :disabled="!canEdit" />最多解题奖</label>
              </div>
              <div class="special">
                <input type="checkbox" :checked="rule.specials.first_solve !== 'off'" :disabled="!canEdit" @change="rule.specials.first_solve = ($event.target as HTMLInputElement).checked ? 'per_problem' : 'off'" />
                <span>最快解题（一血）</span>
                <NSelect v-model:value="rule.specials.first_solve" size="small" :disabled="!canEdit || rule.specials.first_solve === 'off'" :options="[{ value: 'per_problem', label: '每题首个通过' }, { value: 'overall', label: '全场首个通过' }, { value: 'off', label: '不评' }]" />
              </div>
              <div class="special"><input v-model="rule.specials.best_girl" type="checkbox" :disabled="!canEdit" /><span>{{ terms.bestGirl.replace(/奖$/, '') }}</span><span class="text-[13px] text-ink-3">{{ terms.girlTag }}中排名最高</span></div>
              <div class="special"><input v-model="rule.specials.best_freshman" type="checkbox" :disabled="!canEdit" /><span>{{ terms.bestFreshman.replace(/奖$/, '') }}</span><span class="text-[13px] text-ink-3">{{ terms.freshmanTag }}中排名最高</span></div>
              <div class="special">
                <input type="checkbox" :checked="rule.specials.tenacity !== 'off'" :disabled="!canEdit" @change="rule.specials.tenacity = ($event.target as HTMLInputElement).checked ? 'last_ac' : 'off'" />
                <span>顽强拼搏（最后解题）</span>
                <NSelect v-model:value="rule.specials.tenacity" size="small" :disabled="!canEdit || rule.specials.tenacity === 'off'" :options="[{ value: 'last_ac', label: '全场最后一个通过' }, { value: 'most_submissions', label: '提交次数最多' }, { value: 'off', label: '不评' }]" />
              </div>
              <div class="py-2 text-xs text-ink-3">特别奖只在可获奖的{{ terms.entry }}中评选（不含{{ terms.starTag }}和取消资格的{{ terms.entry }}）。</div>
            </div>
          </div>

          <div class="card">
            <div class="card-header">
              <h3>自定义混合发奖规则</h3>
              <button v-if="canEdit" type="button" class="btn btn-sm btn-primary" @click="addCustomItem('solve_threshold')"><Plus :size="13" />添加奖项</button>
            </div>
            <div class="card-body flex flex-col gap-3">
              <div class="text-xs text-ink-3">
                支持自由叠加<strong>解题奖</strong>（通过 ≥ N 题）、<strong>混合一二三等奖 / 金银铜</strong>、<strong>最佳女选手/新生多席位</strong>、<strong>最多/最后通过</strong>以及<strong>直接指定特定{{ terms.entry }}颁授自定义奖项</strong>。
              </div>
              <div v-if="!rule.custom_items?.length" class="py-4 text-center text-xs text-ink-4 border border-dashed border-[var(--border)] rounded-lg">
                尚未添加自定义奖项规则，点击右上角「添加奖项」即可组合任意获奖条件
              </div>
              <div v-for="(ci, idx) in rule.custom_items" :key="ci.id" class="custom-rule-card">
                <div class="flex items-center justify-between gap-2 mb-2">
                  <label class="inline-flex items-center gap-1.5 text-[13px] font-medium">
                    <input v-model="ci.enabled" type="checkbox" :disabled="!canEdit" />
                    <span>规则 {{ idx + 1 }}</span>
                  </label>
                  <button v-if="canEdit" type="button" class="icon-btn text-danger" aria-label="删除此规则" @click="removeCustomItem(idx)"><Trash2 :size="14" /></button>
                </div>
                <div class="flex flex-col gap-2">
                  <NSelect :value="ci.kind" size="small" :options="customKindOpts" :disabled="!canEdit" @update:value="(v: CustomKind) => onCustomKindChange(ci, v)" />
                  <div class="grid grid-cols-2 gap-2">
                    <NInput v-model:value="ci.citation" size="small" :disabled="!canEdit" placeholder="奖项名称，如 解题先锋奖" />
                    <NSelect v-model:value="ci.display_mode" size="small" :disabled="!canEdit" :options="[{ value: 'DETAIL', label: '颁奖逐个展示' }, { value: 'LIST', label: '颁奖列表展示' }]" />
                  </div>

                  <div v-if="ci.kind === 'tier_medal' || ci.kind === 'tier_prize'" class="grid grid-cols-3 gap-2 items-center">
                    <NSelect v-model:value="ci.sub_tier" size="small" :disabled="!canEdit" :options="ci.kind === 'tier_prize' ? [{ value: 't1', label: '一等档' }, { value: 't2', label: '二等档' }, { value: 't3', label: '三等档' }, { value: 'hm', label: '优胜档' }] : [{ value: 't1', label: '金牌档' }, { value: 't2', label: '银牌档' }, { value: 't3', label: '铜牌档' }, { value: 'hm', label: '优胜档' }]" />
                    <NSelect v-model:value="ci.quota_mode" size="small" :disabled="!canEdit" :options="[{ value: 'fixed', label: '固定数量' }, { value: 'ratio', label: '百分比 %' }]" />
                    <input v-model.number="ci.quota_value" type="number" min="0" class="input h-[28px]! text-xs" :disabled="!canEdit" />
                  </div>

                  <div v-else-if="ci.kind === 'solve_threshold'" class="flex flex-col gap-1.5 text-xs">
                    <div class="flex items-center gap-2">
                      <span class="text-ink-3 shrink-0">通过题数 ≥</span>
                      <input v-model.number="ci.min_solved" type="number" min="1" max="30" class="input h-[28px]! w-[72px]! text-xs" :disabled="!canEdit" />
                      <span class="text-ink-3 shrink-0">上限（0不限）</span>
                      <input v-model.number="ci.max_solved" type="number" min="0" max="30" class="input h-[28px]! w-[72px]! text-xs" :disabled="!canEdit" />
                    </div>
                    <label class="inline-flex items-center gap-1.5 text-ink-2 cursor-pointer">
                      <input v-model="ci.exclude_tiered" type="checkbox" :disabled="!canEdit" />
                      <span>仅颁给未获得主档位等级奖的{{ terms.entry }}</span>
                    </label>
                  </div>

                  <div v-else-if="ci.kind === 'best_girl' || ci.kind === 'best_freshman'" class="flex items-center gap-2 text-xs">
                    <span class="text-ink-3">评选前</span>
                    <input v-model.number="ci.quota_value" type="number" min="1" max="50" class="input h-[28px]! w-[72px]! text-xs" :disabled="!canEdit" />
                    <span class="text-ink-3">{{ terms.short }}</span>
                  </div>

                  <div v-else-if="ci.kind === 'first_blood'" class="flex items-center gap-2 text-xs">
                    <label class="inline-flex items-center gap-1.5 cursor-pointer">
                      <input v-model="ci.per_problem" type="checkbox" :disabled="!canEdit" />
                      <span>按每道题分别颁发一血奖（取消勾选则仅颁全场首杀）</span>
                    </label>
                  </div>

                  <div v-else-if="ci.kind === 'manual'" class="flex flex-col gap-1.5">
                    <NSelect
                      v-model:value="ci.team_ids"
                      multiple
                      filterable
                      size="small"
                      :disabled="!canEdit"
                      :options="allTeamOpts"
                      :placeholder="`搜索并选择获奖${terms.entry}（可多选）`"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 预览 -->
        <div class="card overflow-hidden">
          <div class="card-header">
            <h3>结果预览<span v-if="loadingPreview" class="ml-2 text-xs font-normal text-ink-3">计算中…</span></h3>
            <div class="flex items-center gap-3">
              <span v-if="result" class="flex items-center gap-3 text-[13px]">
                <span v-for="t in TIERS" :key="t" class="flex items-center gap-1"><i class="medal" :class="MEDAL[t]" />{{ result.final[t] || 0 }}</span>
              </span>
              <NInput class="w-[200px]!" v-model:value="kw" size="small" clearable :placeholder="`搜索${terms.entry}或学校`">
                <template #prefix><Search :size="14" class="text-ink-4" /></template>
              </NInput>
            </div>
          </div>
          <div v-if="result?.specials?.length" class="px-4 py-2.5 border-b border-[var(--border)] bg-[var(--gray-25)] flex flex-wrap items-center gap-2 text-xs">
            <span class="font-medium text-ink-2">已生成单项与混合奖：</span>
            <span v-for="sp in result.specials" :key="sp.key" class="tag tag-info">{{ sp.citation }} · {{ sp.team_ids.length }} {{ terms.short }}</span>
          </div>
          <table class="table">
            <thead><tr><th class="w-[64px]!">排名</th><th>{{ terms.entry }}</th><th>通过 / 罚时</th><th>奖项</th><th class="cell-actions">操作</th></tr></thead>
            <tbody>
              <template v-for="(g, gi) in groups" :key="g.key">
                <tr class="group-head">
                  <td colspan="5"><span class="flex items-center gap-2"><i v-if="g.tier" class="medal" :class="MEDAL[g.tier]" />{{ g.title }} · {{ g.total }} {{ terms.short }}</span></td>
                </tr>
                <tr v-for="r in expanded[g.key] || kw ? g.rows : g.rows.slice(0, SHOW)" :key="r.team_id" :class="{ dq: r.status === 'dq', manual: r.adjusted, muted: r.status === 'star' || r.status === 'no_ac' }">
                  <td class="num">{{ r.status === 'dq' ? '—' : r.rank }}</td>
                  <td><div class="primary-text">{{ r.name }}</div><div class="secondary-text">{{ r.org || '—' }}</div></td>
                  <td class="num">{{ r.solved }} / {{ r.penalty }}</td>
                  <td>
                    <div class="flex flex-wrap items-center gap-1">
                      <span v-if="r.status === 'dq'" class="tag tag-danger">取消资格</span>
                      <span v-else-if="r.status !== 'ok' && r.tier === 'none'" class="tag tag-idle">{{ STATUS_TEXT[r.status] }}</span>
                      <span v-if="r.tier !== 'none'" class="tag" :class="TIER_TAG[r.tier]">{{ tierName(r.tier) }}</span>
                      <span v-if="r.tied_above && !r.adjusted" class="tag tag-idle" title="与上一名同题同罚时，并列获奖">并列</span>
                      <span v-if="r.adjusted" class="tag tag-warn">已手动调整</span>
                      <span v-for="sp in r.specials" :key="sp" class="tag tag-info">{{ sp }}</span>
                    </div>
                    <div v-if="r.status === 'dq'" class="secondary-text mt-1 text-danger">{{ r.dq_reason ? `确认违规：${r.dq_reason}` : '确认违规' }}</div>
                    <div v-if="r.adjusted" class="secondary-text mt-1">原为{{ tierName(r.auto_tier) }} · {{ r.reason }}{{ r.adj_actor ? ` · ${r.adj_actor}` : '' }}</div>
                  </td>
                  <td class="cell-actions">
                    <template v-if="r.status === 'dq'"><RouterLink class="btn btn-text btn-sm" :to="`/console/teams/${encodeURIComponent(r.team_id)}`">查看档案</RouterLink></template>
                    <template v-else-if="canEdit">
                      <button v-if="r.adjusted" type="button" class="btn btn-text btn-sm" title="撤销调整" @click="revertAdjust(r.team_id)"><Undo2 :size="13" /></button>
                      <button type="button" class="btn btn-text btn-sm" @click="openAdjust(r)">调整奖项</button>
                    </template>
                  </td>
                </tr>
                <tr v-if="!kw && g.rows.length > SHOW">
                  <td colspan="5" class="text-center text-[13px] text-ink-3">
                    <button type="button" class="btn-text" @click="expanded[g.key] = !expanded[g.key]">{{ expanded[g.key] ? '收起' : `还有 ${g.rows.length - SHOW} ${terms.short} · 展开全部` }}</button>
                  </td>
                </tr>
                <tr v-if="g.tier && canEdit && groups[gi + 1] && groups[gi + 1].key !== 'out'" class="cut">
                  <td colspan="5">
                    <div class="cut-bar">
                      <span>
                        {{ g.title }} / {{ groups[gi + 1].title }} 分界
                        <button type="button" :title="`上移：本档少 1 ${terms.short}`" :disabled="!result?.counts[g.tier]" @click="moveCut(g.tier, -1)"><ChevronUp :size="13" /></button>
                        <button type="button" :title="`下移：本档多 1 ${terms.short}`" @click="moveCut(g.tier, 1)"><ChevronDown :size="13" /></button>
                      </span>
                    </div>
                  </td>
                </tr>
              </template>
              <tr v-if="result && !result.rows.length"><td colspan="5" class="py-8 text-center text-ink-3">范围内没有{{ terms.entry }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="sticky-foot">
        <span class="text-[13px] text-ink-3">
          规则修改后预览自动刷新<template v-if="result?.adjusted"> · {{ result.adjusted }} 处人工调整</template><template v-if="dirty"> · <span class="text-warn">有未保存的修改</span></template>
        </span>
        <div v-if="canEdit" class="flex items-center gap-2">
          <template v-if="published">
            <span v-if="revokeLeft > 0" class="text-xs text-ink-3">撤回剩余 {{ Math.floor(revokeLeft / 60) }}:{{ String(revokeLeft % 60).padStart(2, '0') }}</span>
            <span v-else-if="validCerts" class="text-xs text-ink-3">已过撤回期，需先作废 {{ validCerts }} 张证书</span>
            <button type="button" class="btn" :disabled="!canRevoke" @click="revoke"><Undo2 :size="15" />撤回</button>
          </template>
          <button type="button" class="btn" :disabled="busy || !dirty" @click="saveDraft()">保存草稿</button>
          <button type="button" class="btn btn-primary" :disabled="busy" @click="openPublish"><Send :size="15" />{{ published ? '重新发布' : '发布结果' }}</button>
        </div>
      </div>
    </template>

    <!-- 人工调整 -->
    <NModal v-model:show="adjModal">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>调整奖项</h3><p>{{ adjForm.name }} · 按规则为{{ tierName(adjForm.auto) }}</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="adjModal = false"><X :size="16" /></button></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label>调整为</label><NSelect v-model:value="adjForm.tier" :options="tierOpts" /></div>
          <div class="field"><label class="req">理由</label><textarea v-model="adjForm.reason" class="textarea" rows="3" placeholder="如：与第 18 名同题同罚时，按末题通过时间判定" /><span class="hint">理由会显示在预览中，并记入历史版本。调整为与规则相同的奖项即撤销调整。</span></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="adjModal = false">取消</button><button type="button" class="btn btn-primary" @click="saveAdjust">确定</button></div></div>
      </div>
    </NModal>

    <!-- 新奖项池 -->
    <NModal v-model:show="poolModal">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>新建奖项池</h3><p>新奖项池复制当前奖项池的规则。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="poolModal = false"><X :size="16" /></button></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label class="req">名称</label><input v-model="poolForm.name" class="input" placeholder="如 高职组" /></div>
          <div class="field"><label>评奖范围</label><NSelect v-model:value="poolForm.scope_id" :options="scopeOpts" /><span class="hint">范围在“分组与标签”中定义。</span></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="poolModal = false">取消</button><button type="button" class="btn btn-primary" @click="confirmPool">添加</button></div></div>
      </div>
    </NModal>

    <!-- 发布 -->
    <NModal v-model:show="pubModal">
      <div class="modal-box">
        <div class="modal-head"><div><h3>发布评奖结果？</h3><p>发布后，获奖信息会同步到公开榜单、颁奖大屏和证书签发。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="pubModal = false"><X :size="16" /></button></div>
        <div class="modal-body">
          <dl v-for="s in pubSummary" :key="s.name" class="desc-list mb-3">
            <dt v-if="pubSummary.length > 1" class="font-semibold">{{ s.name }}</dt><dd v-if="pubSummary.length > 1" />
            <dt>奖项</dt><dd class="num">{{ s.counts }}</dd>
            <dt>特别奖</dt><dd>{{ s.specials }}</dd>
            <dt>人工调整</dt><dd>{{ s.adjusted }} 处</dd>
          </dl>
          <div v-if="result && !result.finalized" class="alert alert-warn mt-2"><AlertTriangle :size="16" /><div>尚未揭榜，现在发布的结果可能与终榜不一致。</div></div>
          <div class="alert alert-warn mt-3"><AlertTriangle :size="16" /><div>发布后 <strong>30 分钟内</strong>可撤回；之后如需修改，须先作废已签发的证书。</div></div>
          <div class="field mt-4"><label>输入“发布”以确认</label><input v-model="pubConfirm" class="input" placeholder="发布" @keydown.enter="doPublish" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="pubModal = false">取消</button><button type="button" class="btn btn-primary" :disabled="busy || pubConfirm.trim() !== '发布'" @click="doPublish">发布结果</button></div></div>
      </div>
    </NModal>

    <!-- 历史版本 -->
    <NModal v-model:show="histOpen">
      <div class="modal-box lg">
        <div class="modal-head"><div><h3>历史版本</h3><p>保存草稿、发布、撤回的记录。可把某个版本载入为草稿。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="histOpen = false"><X :size="16" /></button></div>
        <div class="modal-body max-h-[60vh]! overflow-y-auto p-0">
          <table class="table">
            <thead><tr><th>时间</th><th>操作</th><th>内容</th><th>操作人</th><th class="cell-actions" /></tr></thead>
            <tbody>
              <tr v-for="h in history" :key="h.id">
                <td class="num whitespace-nowrap">{{ fmtTime(h.created_at) }}</td>
                <td class="whitespace-nowrap"><span class="tag" :class="{ publish: 'tag-ok', revoke: 'tag-warn', draft: 'tag-idle' }[h.action]">{{ ACTION_CN[h.action] || h.action }}</span></td>
                <td>{{ h.summary }}</td>
                <td class="whitespace-nowrap">{{ h.actor }}</td>
                <td class="cell-actions"><button v-if="h.restorable && canEdit" type="button" class="btn btn-text btn-sm" @click="restore(h.id)">载入</button></td>
              </tr>
              <tr v-if="!history.length"><td colspan="5" class="py-8 text-center text-ink-3">还没有记录</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.stepper-ctl { display: inline-flex; align-items: center; }
.stepper-ctl .btn { width: 30px; padding: 0; height: 30px; justify-content: center; }
.stepper-ctl .btn:first-child { border-radius: 8px 0 0 8px; }
.stepper-ctl .btn:last-child { border-radius: 0 8px 8px 0; }
.stepper-ctl .v { height: 30px; min-width: 64px; border-top: 1px solid var(--border-strong); border-bottom: 1px solid var(--border-strong); display: grid; place-items: center; font-family: var(--font-num); }
.quota-row { display: grid; grid-template-columns: 90px auto 1fr; align-items: center; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--gray-100); }
.quota-row:last-of-type { border-bottom: 0; }
.quota-row .eq { color: var(--text-3); font-size: 13px; }
.quota-row .eq b { color: var(--text-1); font-family: var(--font-num); font-weight: 600; }
.medal { width: 10px; height: 10px; border-radius: 50%; display: inline-block; flex: none; }
.m-gold { background: #e9b949; }
.m-silver { background: #a9b4c2; }
.m-bronze { background: #c98a55; }
.m-hm { background: var(--brand-200); }
.tag-gold { background: #fdf6e3; color: #8a6510; border-color: #f2dc9b; }
.tag-silver { background: var(--gray-100); color: var(--gray-600); border-color: var(--gray-300); }
.tag-bronze { background: #fbf0e6; color: #8b4a17; border-color: #ecc8a6; }
.rule-line { display: flex; align-items: center; justify-content: space-between; padding: 12px 0; border-bottom: 1px solid var(--gray-100); gap: 12px; font-size: 14px; }
.rule-line:last-child { border-bottom: 0; }
.rule-line small { display: block; color: var(--text-3); font-size: 12px; }
.special { display: grid; grid-template-columns: 20px 1fr 200px; gap: 10px; align-items: center; padding: 10px 0; border-bottom: 1px solid var(--gray-100); font-size: 14px; }
.option-card .radio { width: 16px; height: 16px; border-radius: 50%; border: 1.5px solid var(--gray-300); flex: none; margin-top: 2px; box-sizing: border-box; }
.option-card.active .radio { border: 5px solid var(--brand-500); }
.option-card:disabled { cursor: default; }
.cut td { padding: 0 !important; border: 0 !important; background: transparent !important; }
.cut-bar { display: flex; align-items: center; gap: 10px; padding: 4px 16px; color: var(--brand-600); font-size: 12px; }
.cut-bar::before, .cut-bar::after { content: ""; flex: 1; height: 0; border-top: 2px dashed var(--brand-500); }
.cut-bar span { display: inline-flex; gap: 4px; align-items: center; background: var(--brand-50); border: 1px solid var(--brand-200); border-radius: 12px; padding: 1px 6px 1px 10px; }
.cut-bar button { border: 0; background: transparent; color: var(--brand-600); cursor: pointer; display: grid; place-items: center; width: 20px; height: 20px; border-radius: 4px; padding: 0; }
.cut-bar button:hover:not(:disabled) { background: var(--brand-100); }
.cut-bar button:disabled { opacity: 0.4; cursor: default; }
tr.dq td { color: var(--text-4); background: var(--gray-25); }
tr.dq .primary-text { text-decoration: line-through; }
tr.muted td { color: var(--text-3); }
tr.manual td { background: #fffdf5; }
.group-head td { background: var(--bg-subtle) !important; font-weight: 600; font-size: 13px; padding: 8px 16px !important; }
.sticky-foot { position: sticky; bottom: 0; z-index: 5; background: rgba(255, 255, 255, 0.96); border-top: 1px solid var(--border); padding: 12px 24px; display: flex; justify-content: space-between; align-items: center; margin: 24px -24px 0; backdrop-filter: blur(4px); }
.pool-tabs { display: inline-flex; gap: 4px; background: var(--gray-100); padding: 3px; border-radius: 8px; flex-wrap: wrap; }
.pool-tab { border: 0; background: transparent; padding: 4px 12px; border-radius: 6px; font-size: 13px; cursor: pointer; color: var(--text-2); display: inline-flex; align-items: center; }
.pool-tab.active { background: var(--bg-surface); color: var(--text-1); box-shadow: var(--shadow-xs); font-weight: 500; }
.btn-text { border: 0; background: transparent; color: var(--brand-600); cursor: pointer; padding: 0; font-size: 13px; }
.alert { display: flex; align-items: flex-start; gap: 8px; }
.hint { font-size: 12px; color: var(--text-3); }
.custom-rule-card { padding: 10px 12px; border: 1px solid var(--border); border-radius: 10px; background: var(--gray-25); }
@media (max-width: 1200px) {
  .page > .grid { grid-template-columns: 1fr !important; }
}
</style>
