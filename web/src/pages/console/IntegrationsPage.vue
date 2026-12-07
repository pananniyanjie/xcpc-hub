<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { NDropdown, NModal, NSelect } from 'naive-ui'
import { Check, Copy, Download, Info, MoreHorizontal, Plus, Server, Tv, X, AlertTriangle } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useToast } from '@/app/ui/toast'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import ChipInput from '@/components/ui/ChipInput.vue'

/**
 * 原型 console-integrations.html：接口地址与连接状态、为每个外部工具签发独立账号、网页播控、滚榜数据检查、直播素材、连接日志。
 * 数据来自 /integrations/overview、/integrations/accounts、/integrations/logs、/integrations/resolver-check。
 */
interface Account {
  id: string; tool_type: string; name: string; username: string; role_scope: string; allowed_cidrs: string[]; verified: boolean
  expires_at: string; last_connected_at: string; created_at: string; disabled: boolean; expired: boolean; recent: boolean
}
interface PresClient { uid: string; name: string; user: string; presentation: string; width: number; height: number; version: string }
interface LogRow { id: string; tool_type: string; tool_name: string; account_name: string; event_kind: string; ip_addr: string; detail: string; created_at: string }

const { terms, isIndividual } = useTerms()
const TOOLS = computed(() => [
  { type: 'icpc_live', l: 'L', c: 'var(--danger)', n: 'ICPC Live v3', d: `直播包装：叠加层、${terms.value.entry}画面、榜单动画` },
  { type: 'presentation', l: 'P', c: 'var(--brand-500)', n: 'Presentation Client', d: '现场展示客户端，由播控推送内容' },
  { type: 'pres_admin', l: 'A', c: 'var(--brand-700)', n: 'Presentation Admin', d: '展示管理，本页“播控”已内置同等能力' },
  { type: 'resolver', l: 'R', c: 'var(--warn)', n: 'ICPC Resolver', d: '闭幕式滚榜，读取事件流与奖项' },
  { type: 'balloon_util', l: 'B', c: 'var(--ok)', n: 'Balloon Utility', d: '气球打印，与本系统气球派送二选一' },
  { type: 'coach_view', l: 'C', c: 'var(--gray-500)', n: 'Coach View', d: `教练查看${terms.value.entry}画面` },
  { type: 'xcpc_tools', l: 'X', c: 'var(--gray-700)', n: 'xcpc-tools', d: '打印、气球、监控等现场工具' },
  { type: 'clics_client', l: 'S', c: 'var(--gray-600)', n: '其他 CLICS 客户端', d: '第三方榜单、数据分析' },
])
const TOOL_NAME: Record<string, string> = Object.fromEntries(TOOLS.value.map((t) => [t.type, t.n]))
const ROLE: Record<string, [string, string]> = {
  analyst: ['分析', 'tag-info'], presentation: ['展示', 'tag-info'], balloon: ['气球', 'tag-ok'], readonly: ['公开', ''], admin: ['管理', 'tag-warn'],
}
const TOOL_ROLE_HINT = computed<Record<string, string>>(() => ({
  icpc_live: `角色：分析（只读，含${terms.value.entry}画面）`, presentation: '角色：展示', resolver: '角色：分析（只读事件流与奖项）',
  balloon_util: '角色：气球（只读）', coach_view: '角色：公开（只读）', xcpc_tools: '角色：气球（只读）', clics_client: '角色：公开（只读）',
}))
const LOG_KIND: Record<string, [string, string]> = {
  connect: ['连接', 'ok'], auth_failed: ['认证失败', 'danger'], denied: ['已拒绝', 'danger'], expired: ['账号过期', 'warn'],
}

const contest = useContestStore()
const toast = useToast()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const ov = ref<any>(null)
const readiness = ref<any>(null)
const logs = ref<LogRow[]>([])
const tab = ref<'acc' | 'pres' | 'res' | 'live' | 'log'>('acc')
const nowMs = ref(Date.now())
let timer = 0

async function loadOverview() {
  if (!cid.value) return
  try {
    ov.value = await api.get<any>(base('/integrations/overview'))
    nowMs.value = Date.now()
  } catch (e: any) {
    toast.error(e?.message || '读取外部工具信息失败')
  }
}
async function loadReadiness() {
  try {
    readiness.value = await api.get<any>(base('/integrations/resolver-check'))
  } catch {
    readiness.value = null
  }
}
async function loadLogs() {
  try {
    logs.value = await api.get<LogRow[]>(base('/integrations/logs'))
  } catch {
    logs.value = []
  }
}
async function loadAll() {
  if (!cid.value) return
  await Promise.all([loadOverview(), loadReadiness(), loadLogs()])
}
watch(cid, loadAll, { immediate: true })
onMounted(() => {
  // 连接状态每 10 秒刷新一次
  timer = window.setInterval(() => {
    if (document.visibilityState === 'visible') {
      loadOverview()
      if (tab.value === 'log') loadLogs()
    }
  }, 10000)
})
onBeforeUnmount(() => window.clearInterval(timer))

function ago(s: string) {
  const t = Date.parse(s)
  if (!s || isNaN(t)) return '从未'
  const d = Math.max(0, Math.round((nowMs.value - t) / 1000))
  if (d < 60) return `${d} 秒前`
  if (d < 3600) return `${Math.floor(d / 60)} 分钟前`
  if (d < 86400) return `${Math.floor(d / 3600)} 小时前`
  return `${Math.floor(d / 86400)} 天前`
}
function fmtDate(s: string) {
  const d = new Date(s)
  return isNaN(d.getTime()) ? '' : `${d.getMonth() + 1} 月 ${d.getDate()} 日`
}
function fmtClock(s: string) {
  const d = new Date(s)
  return isNaN(d.getTime()) ? '' : `${d.getMonth() + 1}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`
}
async function copy(text: string, what = '已复制') {
  try {
    await navigator.clipboard.writeText(text)
    toast.ok(what)
  } catch {
    toast.error('复制失败，请手动选择复制')
  }
}
function saveBlob(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/* ---------- 工具卡片 ---------- */
function toolStatus(type: string): { text: string; tone: string } {
  if (type === 'pres_admin') return { text: '内置', tone: 'info' }
  if (type === 'xcpc_tools') return { text: '—', tone: '' }
  if (type === 'presentation') {
    const n = ov.value?.pres_clients?.length || 0
    if (n) return { text: `已连接 ${n}`, tone: 'ok' }
  }
  const t = ov.value?.tools?.[type]
  if (!t) return { text: '未启用', tone: '' }
  if (t.recent) return { text: `最近连接 ${t.recent}`, tone: 'ok' }
  return { text: t.last_connected_at ? `${ago(t.last_connected_at)}连接` : `${t.accounts} 个账号 · 未连接`, tone: '' }
}
function onToolClick(type: string) {
  if (type === 'pres_admin') tab.value = 'pres'
  else if (type === 'xcpc_tools') toast.info('xcpc-tools 的接入协议还在核对中，暂不能签发账号')
  else openCreate(type)
}

/* ---------- 账号 ---------- */
const accounts = computed<Account[]>(() => ov.value?.accounts || [])
const accModal = ref(false)
const accMode = ref<'create' | 'edit' | 'done'>('create')
const accErr = ref('')
const accBusy = ref(false)
const form = reactive({ id: '', tool_type: 'icpc_live', name: '', expiry: 'contest' as 'contest' | '7d' | 'never' | 'keep', cidrs: [] as string[] })
const issued = ref<{ username: string; password_once: string; token_once: string; snippets: Record<string, string>; title: string } | null>(null)
const snippetKey = ref('')

function contestEndPlusDay(): string {
  const c: any = contest.currentContest
  const start = c?.start_time ? Date.parse(c.start_time) : NaN
  if (isNaN(start)) return ''
  const dur = Number(c.duration_seconds || c.duration_sec || 5 * 3600)
  return new Date(start + dur * 1000 + 86400000).toISOString()
}
function openCreate(type = 'icpc_live') {
  Object.assign(form, { id: '', tool_type: type, name: '', expiry: 'contest', cidrs: [] })
  accErr.value = ''
  accMode.value = 'create'
  accModal.value = true
}
function openEdit(a: Account) {
  Object.assign(form, { id: a.id, tool_type: a.tool_type, name: a.name, expiry: 'keep', cidrs: [...a.allowed_cidrs] })
  accErr.value = ''
  accMode.value = 'edit'
  accModal.value = true
}
const IP_RE = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(\/(\d{1,2}))?$/
const validCidr = (v: string) => {
  const m = IP_RE.exec(v)
  return !!m && [m[1], m[2], m[3], m[4]].every((x) => Number(x) <= 255) && (m[6] === undefined || Number(m[6]) <= 32)
}
function expiryPayload(): Record<string, unknown> {
  if (form.expiry === 'contest') {
    const end = contestEndPlusDay()
    return end ? { expires_at: end } : { expires_days: 7 }
  }
  if (form.expiry === '7d') return accMode.value === 'create' ? { expires_days: 7 } : { expires_at: new Date(Date.now() + 7 * 86400000).toISOString() }
  if (form.expiry === 'never') return accMode.value === 'create' ? {} : { expires_at: '' }
  return {}
}
async function submitAccount() {
  accErr.value = ''
  if (!form.name.trim()) {
    accErr.value = '请填写名称'
    return
  }
  if (form.cidrs.some((c) => !validCidr(c))) {
    accErr.value = '允许来源中有格式不正确的地址'
    return
  }
  accBusy.value = true
  try {
    if (accMode.value === 'create') {
      const r = await api.post<any>(base('/integrations/accounts'), { tool_type: form.tool_type, name: form.name.trim(), allowed_cidrs: form.cidrs, ...expiryPayload() })
      showIssued(r, '工具账号已创建')
    } else {
      await api.put(base(`/integrations/accounts/${encodeURIComponent(form.id)}`), { name: form.name.trim(), allowed_cidrs: form.cidrs, ...expiryPayload() })
      accModal.value = false
      toast.ok('账号已更新')
    }
    await loadOverview()
  } catch (e: any) {
    accErr.value = e?.message || '保存失败'
  } finally {
    accBusy.value = false
  }
}
function showIssued(r: any, title: string) {
  issued.value = { username: r.username, password_once: r.password_once, token_once: r.token_once, snippets: r.snippets || {}, title }
  snippetKey.value = Object.keys(r.snippets || {})[0] || ''
  accMode.value = 'done'
  accModal.value = true
}
function downloadSnippet() {
  if (!issued.value) return
  const k = snippetKey.value
  saveBlob(k.includes('.') ? k : `${issued.value.username}.txt`, new Blob([issued.value.snippets[k]], { type: 'text/plain;charset=utf-8' }))
}
function closeAcc() {
  if (accMode.value === 'done' && !window.confirm('密码只显示这一次，确认已经保存了吗？')) return
  accModal.value = false
  issued.value = null
}

const accActions = (a: Account) => [
  { key: 'edit', label: '编辑' },
  { key: 'reset', label: '重置密码' },
  { key: 'verify', label: a.verified ? '取消“已联调”标记' : '标记为已完成实机联调' },
  { key: 'toggle', label: a.disabled ? '启用' : '停用' },
  { type: 'divider', key: 'd' },
  { key: 'delete', label: '删除', props: { style: 'color: var(--danger)' } },
]
async function onAccAction(key: string, a: Account) {
  try {
    if (key === 'edit') return openEdit(a)
    if (key === 'reset') {
      if (!window.confirm(`重置“${a.name}”的密码？旧密码和令牌会立即失效，工具需要换用新密码重新连接。`)) return
      const r = await api.post<any>(base(`/integrations/accounts/${encodeURIComponent(a.id)}/reset`))
      form.tool_type = a.tool_type
      showIssued(r, '密码已重置')
    } else if (key === 'verify') {
      await api.put(base(`/integrations/accounts/${encodeURIComponent(a.id)}`), { verified: !a.verified })
      toast.ok(a.verified ? '已取消标记' : '已标记为完成实机联调')
    } else if (key === 'toggle') {
      if (!a.disabled && !window.confirm(`停用“${a.name}”？该工具将无法再连接。`)) return
      await api.put(base(`/integrations/accounts/${encodeURIComponent(a.id)}`), { disabled: !a.disabled })
      toast.ok(a.disabled ? '已启用' : '已停用')
    } else if (key === 'delete') {
      if (!window.confirm(`删除“${a.name}”？删除后无法恢复，该工具将无法再连接。`)) return
      await api.del(base(`/integrations/accounts?id=${encodeURIComponent(a.id)}`))
      toast.ok('账号已删除')
    }
    await loadOverview()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
function accState(a: Account): { text: string; tone: string } {
  if (a.disabled) return { text: '已停用', tone: 'danger' }
  if (a.expired) return { text: '已过期', tone: 'warn' }
  if (a.recent) return { text: '已连接', tone: 'ok' }
  return { text: '未连接', tone: '' }
}

/* ---------- 播控 ---------- */
const selClients = ref<string[]>([])
const presClients = computed<PresClient[]>(() => ov.value?.pres_clients || [])
watch(presClients, (list) => (selClients.value = selClients.value.filter((u) => list.some((c) => c.uid === u))))
const PRESET_CN: Record<string, string> = { scoreboard: '榜单', countdown: '时钟', floormap: '场地图', judgequeue: '评测队列' }
const presetName = (id: string) => PRESET_CN[id] || ov.value?.presets?.find((p: any) => p.id === id)?.name || id || '—'
function toggleClient(uid: string) {
  selClients.value = selClients.value.includes(uid) ? selClients.value.filter((u) => u !== uid) : [...selClients.value, uid]
}
async function pushPreset(id: string) {
  if (!selClients.value.length) return toast.warn('请先选择展示客户端')
  try {
    const r = await api.post<any>(base('/integrations/presentation'), { uids: selClients.value, presentation: id })
    toast.ok(`已向 ${r.updated_clients} 个客户端推送“${presetName(id)}”`)
    await loadOverview()
  } catch (e: any) {
    toast.error(e?.message || '推送失败')
  }
}

/* ---------- 滚榜数据 ---------- */
const checks = computed(() => {
  const r = readiness.value
  if (!r) return []
  return [
    { ok: !!r.finalized, t: '终榜已确认', s: r.finalized ? '已收到终榜确认状态' : '正式滚榜需要确认终榜，未定榜时可用 --test 彩排', to: '', optional: false },
    { ok: !!r.awards_published, t: '奖项已发布', s: r.awards_published ? '奖项已写入事件流' : '在“评奖”中发布奖项', to: '/console/awards', optional: false },
    { ok: r.teams_total > 0 && r.teams_with_photo >= r.teams_total, t: `获奖照片 ${r.teams_with_photo} / ${r.teams_total}`, s: r.teams_with_photo < r.teams_total ? `可选；${terms.value.entryCount(r.teams_total - r.teams_with_photo)}缺少照片，滚榜时显示赛事横幅图` : `全部${terms.value.entry}都有照片`, to: '/console/media', optional: true },
    { ok: r.orgs_total > 0 && r.orgs_with_logo >= r.orgs_total, t: `校徽 ${r.orgs_with_logo} / ${r.orgs_total}`, s: r.orgs_with_logo < r.orgs_total ? `可选；${r.orgs_total - r.orgs_with_logo} 所学校缺少校徽，滚榜时留空` : '全部学校都有校徽', to: '/console/orgs', optional: true },
    { ok: r.orgs_total > 0 && r.orgs_with_en >= r.orgs_total, t: `学校英文名 ${r.orgs_with_en} / ${r.orgs_total}`, s: '可选；英文显示时缺失的学校将使用中文名', to: '/console/orgs', optional: true },
  ]
})
const pendingChecks = computed(() => checks.value.filter((c) => !c.ok && !c.optional).length)
async function exportEventFeed() {
  try {
    const blob = await api.download(`/api/contests/${encodeURIComponent(cid.value)}/event-feed?stream=false`)
    saveBlob(`${cid.value}-event-feed.ndjson`, blob)
    toast.ok('事件包已下载')
  } catch (e: any) {
    toast.error(e?.message || '导出失败')
  }
}
async function downloadPack() {
  try {
    const blob = await api.download(base('/integrations/commentary-pack'))
    saveBlob(`${cid.value}-解说资料包.xlsx`, blob)
  } catch (e: any) {
    toast.error(e?.message || '下载失败')
  }
}
const toolOpts = computed(() => TOOLS.value.filter((t) => t.type !== 'pres_admin' && t.type !== 'xcpc_tools').map((t) => ({ value: t.type, label: `${t.n} · ${TOOL_ROLE_HINT.value[t.type] || ''}` })))
</script>

<template>
  <div class="page">
    <PageHeader title="转播与外部工具" crumb="赛前准备">
      <template #actions>
        <button type="button" class="btn" :disabled="!ov" @click="copy(ov.contest_url, '接口地址已复制')"><Copy :size="15" />复制接口地址</button>
        <button type="button" class="btn btn-primary" :disabled="!cid" @click="openCreate()"><Plus :size="15" />新建工具账号</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div class="grid grid-cols-2 gap-4 max-[900px]:grid-cols-1">
        <div class="card svc">
          <span class="ic"><Server :size="20" /></span>
          <div class="min-w-0 grow">
            <div class="t">赛事数据服务 <span class="font-normal text-ink-3">CLICS {{ ov?.clics_version || '2023-06' }}</span></div>
            <div class="s">事件 <span class="num">{{ (ov?.event_count || 0).toLocaleString() }}</span> · 最近事件 {{ ov?.last_event_at ? ago(ov.last_event_at) : '无' }}</div>
          </div>
          <span class="status ok">运行中</span>
        </div>
        <div class="card svc">
          <span class="ic"><Tv :size="20" /></span>
          <div class="min-w-0 grow">
            <div class="t">播控服务 <span class="font-normal text-ink-3">Presentation</span></div>
            <div class="s">{{ presClients.length }} 个展示客户端在线 · {{ ov?.pres_admins || 0 }} 个管理连接</div>
          </div>
          <span class="status ok">运行中</span>
        </div>
      </div>

      <h3 class="section-title mt-6">工具</h3>
      <div class="tools">
        <div v-for="t in TOOLS" :key="t.type" class="tool">
          <div class="h"><span class="logo" :style="{ background: t.c }">{{ t.l }}</span><div class="n">{{ t.n }}</div></div>
          <div class="d">{{ t.d }}</div>
          <div class="f">
            <span class="status" :class="toolStatus(t.type).tone">{{ toolStatus(t.type).text }}</span>
            <span v-if="t.type === 'xcpc_tools'" class="tag tag-warn">接口待核对</span>
            <span v-else-if="t.type === 'pres_admin'" class="tag tag-idle">本页</span>
            <span v-else-if="ov?.tools?.[t.type]?.verified" class="tag tag-ok" title="有账号被标记为已完成实机联调">已验证</span>
            <span v-else class="tag tag-idle">未验证</span>
          </div>
          <button type="button" class="btn btn-sm w-full justify-center" @click="onToolClick(t.type)">{{ t.type === 'xcpc_tools' ? '说明' : t.type === 'pres_admin' ? '打开播控' : '配置' }}</button>
        </div>
      </div>

      <div class="card mt-6">
        <div class="tabs" role="tablist">
          <button v-for="t in ([['acc', '连接与账号', accounts.length], ['pres', '播控', presClients.length], ['res', '滚榜数据', pendingChecks || null], ['live', '直播素材', null], ['log', '连接日志', null]] as const)"
            :key="t[0]" type="button" role="tab" class="tab" :class="{ active: tab === t[0] }" :aria-selected="tab === t[0]" @click="tab = t[0]; t[0] === 'log' && loadLogs()">
            {{ t[1] }}<span v-if="t[2]" class="count">{{ t[2] }}</span>
          </button>
        </div>

        <!-- 连接与账号 -->
        <div v-show="tab === 'acc'" class="card-body">
          <div class="section-title">接口地址</div>
          <div v-for="a in [['赛事数据接口', ov?.contest_url], ['事件流', ov?.event_feed_url], ['播控通道', ov?.pres_ws_url]]" :key="a[0]" class="addr">
            <span class="w-24 flex-none text-ink-3">{{ a[0] }}</span><code>{{ a[1] }}</code>
            <button type="button" class="btn btn-sm" :disabled="!a[1]" @click="copy(a[1] || '')"><Copy :size="13" />复制</button>
          </div>
          <div class="mt-6 mb-2 flex items-center justify-between">
            <div class="section-title m-0">工具账号</div>
            <button type="button" class="btn btn-sm" @click="openCreate()"><Plus :size="13" />新建</button>
          </div>
          <table class="table">
            <thead><tr><th>名称</th><th>工具</th><th>角色</th><th>允许来源</th><th>有效期</th><th>最后连接</th><th>状态</th><th class="cell-actions" /></tr></thead>
            <tbody>
              <tr v-for="a in accounts" :key="a.id">
                <td><div class="primary-text">{{ a.name }}</div><div class="secondary-text mono">{{ a.username }}</div></td>
                <td>{{ TOOL_NAME[a.tool_type] || a.tool_type }}<span v-if="a.verified" class="tag tag-ok ml-1.5">已联调</span></td>
                <td><span class="tag" :class="(ROLE[a.role_scope] || ['', ''])[1]">{{ (ROLE[a.role_scope] || [a.role_scope])[0] }}</span></td>
                <td class="mono">{{ a.allowed_cidrs.length ? a.allowed_cidrs.join(', ') : '不限' }}</td>
                <td>{{ a.expires_at ? `至 ${fmtDate(a.expires_at)}` : '长期' }}</td>
                <td class="text-ink-3">{{ ago(a.last_connected_at) }}</td>
                <td><span class="status" :class="accState(a).tone">{{ accState(a).text }}</span></td>
                <td class="cell-actions">
                  <NDropdown trigger="click" :options="accActions(a)" @select="(k: string) => onAccAction(k, a)">
                    <button type="button" class="icon-btn" aria-label="更多操作"><MoreHorizontal :size="16" /></button>
                  </NDropdown>
                </td>
              </tr>
              <tr v-if="!accounts.length"><td colspan="8" class="py-8 text-center text-ink-3">还没有工具账号。每个工具使用独立账号，便于限制权限和排查问题。</td></tr>
            </tbody>
          </table>
        </div>

        <!-- 播控 -->
        <div v-show="tab === 'pres'" class="card-body">
          <div class="mb-4 flex items-center justify-between">
            <div><b>展示客户端</b><span class="ml-2 text-[13px] text-ink-3">点击选择，可多选</span></div>
            <span class="text-[13px] text-ink-3">已选 {{ selClients.length }} 个<button v-if="presClients.length" type="button" class="btn-text ml-3" @click="selClients = selClients.length === presClients.length ? [] : presClients.map((c) => c.uid)">{{ selClients.length === presClients.length ? '取消全选' : '全选' }}</button></span>
          </div>
          <div v-if="presClients.length" class="clients">
            <button v-for="c in presClients" :key="c.uid" type="button" class="client" :class="{ sel: selClients.includes(c.uid) }" @click="toggleClient(c.uid)">
              <div class="scr"><div class="rows"><i /><i class="w-[80%]!" /><i /><i class="w-[60%]!" /></div><span class="lab">当前：<b>{{ presetName(c.presentation) }}</b></span></div>
              <span class="ck"><Check :size="13" /></span>
              <div class="meta">
                <div class="flex items-center justify-between"><b>{{ c.name }}</b><span class="status ok">在线</span></div>
                <div class="mono text-xs text-ink-3">{{ c.width && c.height ? `${c.width}×${c.height}` : '分辨率未上报' }}{{ c.version ? ` · v${c.version}` : '' }}{{ c.user ? ` · ${c.user}` : '' }}</div>
              </div>
            </button>
          </div>
          <div v-else class="rounded-lg border border-dashed border-line py-8 text-center text-[13px] text-ink-3">
            还没有展示客户端连接。用“Presentation Client”类型的工具账号连接播控通道后会出现在这里。
          </div>
          <div class="section-title mt-6">推送到已选客户端</div>
          <div class="presents">
            <button v-for="p in ov?.presets || []" :key="p.id" type="button" class="present" :disabled="!selClients.length" @click="pushPreset(p.id)">
              <div class="font-medium">{{ presetName(p.id) }}</div><div class="text-xs text-ink-3">{{ p.name }}</div>
            </button>
          </div>
          <div class="alert alert-info mt-4">
            <Info :size="16" />
            <div>本系统的网页大屏在“滚榜与颁奖”中管理；这里只管理通过播控通道连接的 ICPC 展示客户端。榜单行数、显示语言等展示属性暂不支持在这里设置。<RouterLink to="/console/ceremony">前往滚榜与颁奖</RouterLink></div>
          </div>
        </div>

        <!-- 滚榜数据 -->
        <div v-show="tab === 'res'" class="card-body">
          <div class="grid gap-4 grid-cols-[minmax(0,_1fr)_320px]!">
            <div class="card">
              <div class="card-header"><h3>完备性检查</h3><span class="tag" :class="pendingChecks ? 'tag-warn' : 'tag-ok'">{{ pendingChecks ? `${pendingChecks} 项待完善` : '全部就绪' }}</span></div>
              <div class="card-body checklist">
                <div v-for="c in checks" :key="c.t" class="ci">
                  <span class="ci-icon" :class="c.ok ? 'done' : c.optional ? 'todo' : 'warn'"><Check v-if="c.ok" :size="13" /><AlertTriangle v-else :size="13" /></span>
                  <div class="t">{{ c.t }}<small>{{ c.s }}</small></div>
                  <RouterLink v-if="!c.ok && c.to" class="btn btn-sm" :to="c.to">去处理</RouterLink>
                </div>
                <div v-if="!checks.length" class="py-4 text-center text-[13px] text-ink-3">读取失败</div>
              </div>
            </div>
            <div class="card">
              <div class="card-header"><h3>交给 ICPC Resolver</h3></div>
              <div class="card-body flex flex-col gap-3">
                <button type="button" class="btn w-full justify-center" @click="exportEventFeed"><Download :size="15" />导出滚榜事件包</button>
                <button type="button" class="btn w-full justify-center" :disabled="!ov" @click="copy(ov.event_feed_url, '事件流地址已复制')"><Copy :size="15" />复制事件流地址</button>
                <div class="text-[13px] text-ink-3">也可以不使用 Resolver，直接用本系统的网页滚榜。<RouterLink to="/console/ceremony">滚榜与颁奖</RouterLink></div>
              </div>
            </div>
          </div>
        </div>

        <!-- 直播素材 -->
        <div v-show="tab === 'live'" class="card-body">
          <div class="alert alert-info mb-4"><Info :size="16" /><div>考试机网段与直播网段隔离，所有画面流都由服务器中转，ICPC Live 不直接连接考试机。</div></div>
          <div class="form-row">
            <div class="label">桌面画面</div>
            <div class="flex flex-wrap items-center gap-3 pt-1.5">
              <span class="status" :class="ov?.desktop?.assigned && ov.desktop.available >= ov.desktop.assigned ? 'ok' : ov?.desktop?.available ? 'warn' : ''">
                可用 <b class="num">{{ ov?.desktop?.available || 0 }}</b> / {{ ov?.desktop?.assigned || 0 }} {{ terms.short }}
              </span>
              <span class="text-xs text-ink-3">考试机在线并推流的{{ terms.entry }}，地址随{{ terms.entry }}输出到 CLICS teams.desktop（仅分析角色可见）</span>
            </div>
          </div>
          <div class="form-row">
            <div class="label">摄像头画面<small>可选</small></div>
            <div class="pt-1.5 text-[13px] text-ink-3">暂不支持接入摄像头画面。</div>
          </div>
          <div class="form-row">
            <div class="label">解说资料包</div>
            <div class="flex flex-wrap items-center gap-3">
              <button type="button" class="btn btn-sm" @click="downloadPack"><Download :size="13" />下载</button>
              <span class="text-xs text-ink-3">{{ terms.entry }}、学校、<template v-if="!isIndividual">{{ terms.members }}、</template>教练、机位（Excel）</span>
            </div>
          </div>
        </div>

        <!-- 连接日志 -->
        <div v-show="tab === 'log'">
          <table class="table table-compact">
            <thead><tr><th>时间</th><th>工具</th><th>账号</th><th>事件</th><th>来源</th></tr></thead>
            <tbody>
              <tr v-for="l in logs" :key="l.id">
                <td class="num whitespace-nowrap">{{ fmtClock(l.created_at) }}</td>
                <td>{{ TOOL_NAME[l.tool_type] || l.tool_name || l.tool_type }}</td>
                <td>{{ l.account_name }}</td>
                <td><span class="status" :class="(LOG_KIND[l.event_kind] || ['', ''])[1]">{{ (LOG_KIND[l.event_kind] || [l.event_kind])[0] }}</span><span v-if="l.detail && l.event_kind !== 'connect'" class="text-ink-3"> · {{ l.detail }}</span></td>
                <td class="mono">{{ l.ip_addr }}</td>
              </tr>
              <tr v-if="!logs.length"><td colspan="5" class="py-8 text-center text-ink-3">还没有连接记录</td></tr>
            </tbody>
          </table>
          <div class="px-4 py-3 text-xs text-ink-3">同一账号 10 分钟内的重复连接只记一次；认证失败、来源不允许、账号过期或停用都会记录。</div>
        </div>
      </div>
    </template>

    <!-- 新建 / 编辑 / 凭据 -->
    <NModal :show="accModal" :mask-closable="accMode !== 'done'" @update:show="(v: boolean) => (v ? (accModal = true) : closeAcc())">
      <div class="modal-box lg">
        <div class="modal-head">
          <div>
            <h3>{{ accMode === 'create' ? '新建工具账号' : accMode === 'edit' ? '编辑工具账号' : issued?.title }}</h3>
            <p>{{ accMode === 'done' ? `${TOOL_NAME[form.tool_type] || ''} · 已记入操作日志` : '每个工具使用独立账号，便于限制权限和排查问题' }}</p>
          </div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="closeAcc"><X :size="16" /></button>
        </div>
        <div class="modal-body">
          <div v-if="accMode !== 'done'" class="form-grid">
            <div class="field span-2">
              <label class="req">工具</label>
              <NSelect v-model:value="form.tool_type" :options="toolOpts" :disabled="accMode === 'edit'" />
              <span class="hint">角色由工具自动决定，权限为最小必要</span>
            </div>
            <div class="field">
              <label class="req">名称</label>
              <input v-model="form.name" class="input" :class="{ 'input-error': accErr && !form.name.trim() }" placeholder="如 直播导播机" />
            </div>
            <div class="field">
              <label>有效期</label>
              <Segmented v-model="form.expiry" :options="[...(accMode === 'edit' ? [{ value: 'keep' as const, label: '不变' }] : []), { value: 'contest', label: '本场比赛' }, { value: '7d', label: '7 天' }, { value: 'never', label: '长期' }]" aria-label="有效期" />
              <span v-if="form.expiry === 'contest'" class="hint">{{ contestEndPlusDay() ? `至比赛结束后一天（${fmtDate(contestEndPlusDay())}）` : '赛事未设置开始时间，按 7 天计算' }}</span>
            </div>
            <div class="field span-2">
              <label>允许来源</label>
              <ChipInput v-model="form.cidrs" :validate="validCidr" placeholder="如 10.30.9.0/24，回车添加" />
              <span class="hint">留空表示不限制；建议填写工具所在网段。不在范围内的连接会被拒绝并记入连接日志。</span>
            </div>
            <div v-if="accErr" class="field span-2"><span class="text-[13px] text-danger">{{ accErr }}</span></div>
          </div>
          <div v-else-if="issued" class="flex flex-col gap-4">
            <div class="alert alert-warn"><AlertTriangle :size="16" /><div>密码和令牌只显示这一次，关闭后无法再次查看。如遗失，请重置密码。</div></div>
            <div class="cred">
              <span class="text-ink-3">账号</span><code>{{ issued.username }}</code><button type="button" class="btn btn-sm" @click="copy(issued.username)"><Copy :size="13" />复制</button>
              <span class="text-ink-3">密码</span><code class="pw">{{ issued.password_once }}</code><button type="button" class="btn btn-sm" @click="copy(issued.password_once)"><Copy :size="13" />复制</button>
              <span class="text-ink-3">令牌</span><code class="truncate">{{ issued.token_once }}</code><button type="button" class="btn btn-sm" @click="copy(issued.token_once)"><Copy :size="13" />复制</button>
            </div>
            <div v-if="snippetKey">
              <div class="mb-2 flex items-center justify-between">
                <div class="flex items-center gap-2">
                  <b>配置片段</b>
                  <Segmented v-if="Object.keys(issued.snippets).length > 1" v-model="snippetKey" :options="Object.keys(issued.snippets).map((k) => ({ value: k, label: k }))" aria-label="配置文件" />
                </div>
                <div class="flex gap-2">
                  <button type="button" class="btn btn-sm" @click="copy(issued.snippets[snippetKey])"><Copy :size="13" />复制</button>
                  <button type="button" class="btn btn-sm" @click="downloadSnippet"><Download :size="13" />下载</button>
                </div>
              </div>
              <pre class="cfg">{{ issued.snippets[snippetKey] }}</pre>
            </div>
          </div>
        </div>
        <div class="modal-foot">
          <span class="text-xs text-ink-3">{{ accMode === 'create' ? '创建后将显示一次性密码' : '' }}</span>
          <div class="right">
            <template v-if="accMode === 'done'"><button type="button" class="btn btn-primary" @click="closeAcc">我已保存密码</button></template>
            <template v-else>
              <button type="button" class="btn" @click="closeAcc">取消</button>
              <button type="button" class="btn btn-primary" :disabled="accBusy" @click="submitAccount">{{ accMode === 'create' ? '创建' : '保存' }}</button>
            </template>
          </div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.svc { display: flex; align-items: center; gap: 14px; padding: 16px 18px; }
.svc .ic { width: 40px; height: 40px; border-radius: 10px; display: grid; place-items: center; background: var(--brand-50); color: var(--brand-600); flex: none; }
.svc .t { font-weight: 600; font-size: 14px; }
.svc .s { font-size: 13px; color: var(--text-3); margin-top: 2px; }
.section-title { font-size: 14px; font-weight: 600; color: var(--text-1); margin-bottom: 10px; }
.tools { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.tool { border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--bg-surface); padding: 14px; display: flex; flex-direction: column; gap: 10px; }
.tool .h { display: flex; align-items: center; gap: 10px; }
.tool .logo { width: 28px; height: 28px; border-radius: 7px; display: grid; place-items: center; color: #fff; font-weight: 700; font-size: 13px; flex: none; }
.tool .n { font-weight: 600; font-size: 14px; }
.tool .d { font-size: 12.5px; color: var(--text-3); min-height: 36px; }
.tool .f { display: flex; align-items: center; justify-content: space-between; gap: 6px; }
.tabs { display: flex; gap: 4px; padding: 0 16px; border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab { border: 0; background: transparent; padding: 12px 10px; font-size: 14px; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px; white-space: nowrap; }
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-family: var(--font-num); font-size: 12px; color: var(--text-3); margin-left: 4px; }
.addr { display: flex; align-items: center; gap: 12px; padding: 8px 0; font-size: 13px; border-bottom: 1px solid var(--border); }
.addr code { flex: 1; min-width: 0; font-family: var(--font-mono); background: var(--gray-50); border-radius: 6px; padding: 5px 10px; overflow-x: auto; white-space: nowrap; }
.clients { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
.client { position: relative; border: 1px solid var(--border); border-radius: var(--radius-lg); overflow: hidden; cursor: pointer; background: var(--bg-surface); text-align: left; padding: 0; }
.client.sel { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; }
.client .scr { height: 96px; background: var(--gray-900); position: relative; padding: 12px; }
.client .rows i { display: block; height: 6px; background: rgba(255, 255, 255, 0.18); border-radius: 3px; margin-bottom: 7px; }
.client .lab { position: absolute; left: 10px; bottom: 8px; font-size: 12px; color: rgba(255, 255, 255, 0.8); }
.client .ck { position: absolute; top: 8px; right: 8px; width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; background: rgba(255, 255, 255, 0.2); color: transparent; }
.client.sel .ck { background: var(--brand-500); color: #fff; }
.client .meta { padding: 10px 12px; font-size: 13px; }
.presents { display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 10px; }
.present { border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--bg-surface); padding: 12px; text-align: center; cursor: pointer; }
.present:hover:not(:disabled) { border-color: var(--brand-500); background: var(--brand-50); }
.present:disabled { opacity: 0.5; cursor: not-allowed; }
.checklist { display: flex; flex-direction: column; gap: 4px; }
.ci { display: flex; align-items: center; gap: 12px; padding: 8px 0; border-bottom: 1px solid var(--border); }
.ci:last-child { border-bottom: 0; }
.ci .t { flex: 1; font-size: 14px; }
.ci .t small { display: block; font-size: 12px; color: var(--text-3); margin-top: 2px; }
.form-row { display: grid; grid-template-columns: 160px minmax(0, 1fr); gap: 16px; padding: 14px 0; border-bottom: 1px solid var(--border); }
.form-row:last-child { border-bottom: 0; }
.form-row .label { font-size: 14px; font-weight: 500; padding-top: 6px; }
.form-row .label small { display: block; font-size: 12px; font-weight: 400; color: var(--text-3); }
.alert { display: flex; align-items: flex-start; gap: 8px; }
.btn-text { border: 0; background: transparent; color: var(--brand-600); cursor: pointer; padding: 0; font-size: 13px; }
.hint { font-size: 12px; color: var(--text-3); }
.cred { display: grid; grid-template-columns: 48px minmax(0, 1fr) auto; gap: 8px 12px; align-items: center; font-size: 13px; }
.cred code { font-family: var(--font-mono); background: var(--gray-50); border-radius: 6px; padding: 6px 10px; }
.cred .pw { font-size: 15px; letter-spacing: 0.04em; }
.cfg { margin: 0; background: var(--gray-900); color: var(--gray-100); border-radius: var(--radius-md); padding: 12px 14px; font-family: var(--font-mono); font-size: 12.5px; white-space: pre-wrap; word-break: break-all; }
@media (max-width: 1200px) { .tools { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 900px) { .card-body > .grid { grid-template-columns: 1fr !important; } }
</style>
