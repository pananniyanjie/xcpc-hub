<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { NDrawer, NDrawerContent, NDropdown, NInput, NModal, NSelect, NSwitch } from 'naive-ui'
import { Clock, KeyRound, MoreHorizontal, Play, PlugZap, RefreshCw, Search, Settings, Square, Wand2 } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { formatDateTimeCN, formatNumber } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §15 评测系统对接。通过评测系统的 CLICS 标准接口同步题目、队伍、提交和评测结果。
 * 队伍映射：评测系统里的队伍账号对应到本系统的哪支队伍；未对应的队伍提交无法计入榜单和气球。
 */
interface MapRow { team_id: string; team_name: string; org: string; seat_code: string; oj_username: string; upstream_id: string; upstream_name: string; matched: boolean; submissions: number }
interface State {
  type: string; state: 'ok' | 'lag' | 'down' | 'off'
  config: { base_url: string; ext_contest_id: string; username: string; has_password: boolean; interval_ms: number; enabled: boolean }
  status: { upstream_type: string; running: boolean; events_synced: number; last_sync_at: string; last_error?: string; replay_speed?: number; feed_mode?: 'stream' | 'poll' } | null
  last_sync_age_sec: number; submissions: number; judged: number; teams: MapRow[]; upstream_unmatched: { id: string; name: string }[]; upstream_team_count: number
}

const contest = useContestStore()
const { terms, isIndividual } = useTerms()
const session = useSessionStore()
const toast = useToast()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const canEdit = computed(() => session.hasPerm('contest.edit'))

const st = ref<State | null>(null)
async function load() {
  if (!cid.value) return
  try {
    st.value = await api.get<State>(base('/upstream'))
  } catch (e: any) {
    if (!st.value) toast.error(e?.message || '读取对接状态失败')
  }
}
watch(cid, () => { st.value = null; load() }, { immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => { timer = setInterval(() => { if (!document.hidden) load() }, 3000) })
onBeforeUnmount(() => clearInterval(timer))

const TYPE_LABEL: Record<string, string> = { zjyycoj: 'ZJYYCOJ', domjudge: 'DOMjudge 等标准接口', manual: '未对接' }
const STATE: Record<string, { t: string; cls: string }> = { ok: { t: '正常', cls: 'status ok pulse' }, lag: { t: '延迟', cls: 'status warn' }, down: { t: '中断', cls: 'status danger' }, off: { t: '未开启', cls: 'status' } }
const replaying = computed(() => !!st.value?.status?.running && st.value.status.upstream_type === 'replay')
const syncMode = computed(() => {
  const state = st.value
  if (replaying.value) return '文件回放'
  if (!state?.config.enabled) return '同步已关闭'
  if (state.status?.last_error) return '等待重试'
  if (state.status?.feed_mode === 'stream') return '长连接'
  if (state.status?.feed_mode === 'poll') return `每 ${state.config.interval_ms / 1000} 秒增量拉取`
  return '正在连接'
})
const ageText = computed(() => {
  const a = st.value?.last_sync_age_sec ?? -1
  if (a < 0) return '—'
  return a < 60 ? `${Math.round(a)} 秒前` : `${Math.round(a / 60)} 分钟前`
})

/* ---------- 连接设置 ---------- */
const form = reactive({ open: false, busy: false, testing: false, type: 'domjudge', base_url: '', ext: '', username: '', password: '', resetPw: false, interval: '2000', enabled: false, test: null as null | { ok: boolean; message: string; contest_name?: string; latency_ms?: number } })
function openSettings() {
  const c = st.value?.config
  Object.assign(form, {
    open: true, busy: false, testing: false, type: st.value?.type === 'zjyycoj' ? 'zjyycoj' : 'domjudge', base_url: c?.base_url || '', ext: c?.ext_contest_id || '',
    username: c?.username || '', password: '', resetPw: !c?.has_password, interval: String(c?.interval_ms || 2000), enabled: !!c?.enabled, test: null,
  })
}
const pwPayload = () => (form.resetPw ? { password: form.password } : {})
async function testConn() {
  form.testing = true
  form.test = null
  try {
    form.test = await api.post(base('/upstream/test'), { base_url: form.base_url.trim(), ext_contest_id: form.ext.trim(), username: form.username.trim(), ...pwPayload() })
  } catch (e: any) {
    form.test = { ok: false, message: e?.message || '测试失败' }
  } finally {
    form.testing = false
  }
}
async function saveSettings() {
  if (!form.base_url.trim()) return toast.warn('请填写评测系统地址')
  form.busy = true
  try {
    await api.put(base('/upstream'), { type: form.type, base_url: form.base_url.trim(), ext_contest_id: form.ext.trim(), username: form.username.trim(), interval_ms: Number(form.interval), enabled: form.enabled, ...pwPayload() })
    toast.ok(form.enabled ? '已保存并开始同步' : '已保存，同步未开启')
    form.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    form.busy = false
  }
}
async function toggleSync(v: boolean) {
  const c = st.value?.config
  if (!c?.base_url) { openSettings(); form.enabled = true; return }
  try {
    await api.put(base('/upstream'), { type: st.value?.type === 'zjyycoj' ? 'zjyycoj' : 'domjudge', base_url: c.base_url, ext_contest_id: c.ext_contest_id, username: c.username, interval_ms: c.interval_ms, enabled: v })
    toast.ok(v ? '已开始同步' : '已暂停同步')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}

/* ---------- 队伍映射 ---------- */
const mapFilter = ref('unmatched')
const mapKeyword = ref('')
const unmatchedCount = computed(() => (st.value?.teams || []).filter((t) => !t.matched).length)
const MAP_FILTERS = computed(() => [{ value: 'unmatched', label: `未匹配 ${unmatchedCount.value}` }, { value: 'all', label: `全部 ${st.value?.teams.length || 0}` }])
const mapRows = computed(() => {
  const q = mapKeyword.value.trim().toLowerCase()
  return (st.value?.teams || []).filter((t) => (mapFilter.value === 'all' || !t.matched) && (!q || [t.team_name, t.org, t.seat_code, t.oj_username, t.upstream_id, t.upstream_name].some((v) => (v || '').toLowerCase().includes(q))))
})
const matching = ref(false)
async function autoMatch() {
  matching.value = true
  try {
    const r = await api.post<{ upstream: number; matched: number }>(base('/upstream/teams/auto-match'), {})
    toast.ok(`评测系统共 ${r.upstream} ${terms.value.short}，已匹配 ${r.matched} ${terms.value.short}`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '自动匹配失败')
  } finally {
    matching.value = false
  }
}
const assign = reactive({ open: false, row: null as MapRow | null, upstream: null as string | null, manual: '' })
const upstreamOptions = computed(() => [
  ...(assign.row?.upstream_id ? [{ label: `${assign.row.upstream_name || assign.row.upstream_id}（当前）`, value: assign.row.upstream_id }] : []),
  ...(st.value?.upstream_unmatched || []).map((u) => ({ label: `${u.name || '未命名'} · ${u.id}`, value: u.id })),
])
function openAssign(row: MapRow) { Object.assign(assign, { open: true, row, upstream: row.upstream_id || null, manual: '' }) }
async function saveAssign(clear = false) {
  if (!assign.row) return
  const id = clear ? '' : (assign.manual.trim() || assign.upstream || '')
  if (!clear && !id) return toast.warn('请选择或填写评测系统账号编号')
  try {
    await api.put(base(`/upstream/teams/${encodeURIComponent(assign.row.team_id)}`), { upstream_id: id })
    toast.ok(clear ? '已取消映射' : '已指定')
    assign.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}

/* ---------- 从评测系统读取赛事时间 ---------- */
interface Timing { source: string; name: string; start_time: string; duration_sec: number; freeze_duration_sec: number; penalty_minutes: number; started?: string; frozen?: string; ended?: string }
const timing = reactive({ open: false, busy: false, saving: false, data: null as Timing | null, current: null as any, useName: false })
const hms = (sec: number) => `${Math.floor(sec / 3600)} 小时${sec % 3600 ? ` ${Math.round((sec % 3600) / 60)} 分` : ''}`
async function readTiming(file?: File) {
  timing.busy = true
  try {
    timing.data = file
      ? await apiRequest<Timing>(base('/upstream/timing'), { method: 'POST', body: (() => { const fd = new FormData(); fd.append('file', file); return fd })() })
      : await api.post<Timing>(base('/upstream/timing'), form.open ? { base_url: form.base_url.trim(), ext_contest_id: form.ext.trim(), username: form.username.trim(), ...pwPayload() } : {})
    timing.current = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid.value)}`).catch(() => null)
    timing.useName = false
    timing.open = true
  } catch (e: any) {
    toast.error(e?.message || '读取失败')
  } finally {
    timing.busy = false
  }
}
async function applyTiming() {
  const t = timing.data
  if (!t) return
  timing.saving = true
  try {
    await api.put(`/api/v1/contests/${encodeURIComponent(cid.value)}`, {
      ...(t.start_time ? { start_time: t.start_time } : {}),
      ...(t.duration_sec > 0 ? { duration_sec: t.duration_sec } : {}),
      freeze_duration_sec: t.freeze_duration_sec,
      penalty_minutes: t.penalty_minutes,
      ...(timing.useName && t.name ? { name: t.name } : {}),
    })
    toast.ok('已按评测系统更新赛事时间')
    timing.open = false
    await contest.refreshContests()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    timing.saving = false
  }
}

/* ---------- 历史回放（演练） ---------- */
const replay = reactive({ open: false, file: null as File | null, speed: '20', busy: false })
const SPEEDS = [{ value: '1', label: '1×' }, { value: '10', label: '10×' }, { value: '20', label: '20×' }, { value: '100', label: '100×' }]
const moreOptions = [{ label: '从评测系统读取赛事时间', key: 'timing' }, { label: '从事件文件读取赛事时间…', key: 'timing-file' }, { label: '历史回放（演练）', key: 'replay' }]
const timingFile = ref<HTMLInputElement | null>(null)
function onMore(k: string) {
  if (k === 'replay') Object.assign(replay, { open: true, file: null, speed: '20', busy: false })
  else if (k === 'timing') readTiming()
  else if (k === 'timing-file') timingFile.value?.click()
}
async function startReplay() {
  if (!replay.file) return toast.warn('请选择事件文件（event-feed.ndjson）')
  replay.busy = true
  try {
    const fd = new FormData()
    fd.append('file', replay.file)
    fd.append('speed', replay.speed)
    await apiRequest(base('/upstream/replay'), { method: 'POST', body: fd, timeoutMs: 300000 })
    toast.warn('演练回放已开始，榜单和气球会按回放数据变化')
    replay.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '回放失败')
  } finally {
    replay.busy = false
  }
}
async function stopSync() {
  try {
    const r = await api.post<{ resumed: boolean }>(base('/upstream/stop'), {})
    toast.ok(r.resumed ? '已停止回放，恢复正式同步' : '已停止')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="评测系统对接" crumb="赛前准备">
      <template #title-extra><span v-if="replaying" class="tag tag-warn">演练回放中 · {{ st?.status?.replay_speed }}×</span></template>
      <template #actions>
        <button v-if="canEdit && replaying" type="button" class="btn btn-danger-ghost" @click="stopSync"><Square :size="15" />停止回放</button>
        <button v-if="canEdit" type="button" class="btn" :disabled="!cid" @click="openSettings"><Settings :size="15" />连接设置</button>
        <NDropdown v-if="canEdit" trigger="click" :options="moreOptions" @select="onMore">
          <button type="button" class="btn" :disabled="!cid" aria-label="更多"><MoreHorizontal :size="15" /></button>
        </NDropdown>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else-if="st">
      <div class="card mb-4">
        <div class="card-body stat-row">
          <div class="it"><div class="k">系统类型</div><div class="v">{{ TYPE_LABEL[st.type] || st.type }}</div><div class="s truncate" :title="st.config.base_url">{{ st.config.base_url || '尚未设置地址' }}</div></div>
          <div class="it"><div class="k">同步状态</div><div class="v"><span :class="replaying ? 'status warn pulse' : STATE[st.state].cls">{{ replaying ? '回放中' : STATE[st.state].t }}</span></div>
            <div class="s flex items-center gap-2">{{ syncMode }}<NSwitch v-if="canEdit && !replaying" size="small" :value="st.config.enabled" @update:value="toggleSync" /></div></div>
          <div class="it"><div class="k">最近一次接收</div><div class="v num">{{ ageText }}</div><div class="s">{{ st.status?.last_sync_at && !st.status.last_sync_at.startsWith('0001') ? formatDateTimeCN(st.status.last_sync_at) : '—' }}</div></div>
          <div class="it"><div class="k">已同步提交</div><div class="v num">{{ formatNumber(st.submissions) }}</div><div class="s">已评测 {{ formatNumber(st.judged) }} · 事件 {{ formatNumber(st.status?.events_synced || 0) }}</div></div>
        </div>
        <div v-if="st.status?.last_error" class="alert alert-danger mx-4 mb-4"><PlugZap :size="16" /><div><b>同步出错</b> {{ st.status.last_error }}<div class="text-xs opacity-80">检查网络、地址和账号。系统会按重试间隔重新连接。</div></div></div>
        <div v-else-if="st.state === 'lag'" class="alert alert-warn mx-4 mb-4"><RefreshCw :size="16" /><div>已超过 {{ Math.round(st.last_sync_age_sec) }} 秒未收到评测系统响应。</div></div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3>{{ terms.entry }}映射</h3>
          <span class="text-xs text-ink-3">评测系统 {{ st.upstream_team_count }} 个账号 · 未对应的{{ terms.entry }}提交不计入榜单和气球</span>
          <button v-if="canEdit" type="button" class="btn btn-sm ml-auto" :disabled="matching || !st.config.base_url" @click="autoMatch"><Wand2 :size="14" />{{ matching ? '匹配中…' : '自动匹配' }}</button>
        </div>
        <div class="flex flex-wrap items-center gap-2 px-4 py-3">
          <Segmented v-model="mapFilter" :options="MAP_FILTERS" aria-label="筛选" />
          <NInput v-model:value="mapKeyword" clearable :placeholder="`搜索${terms.entryName}、机位、账号`" class="ml-auto w-[240px]!">
            <template #prefix><Search :size="15" class="text-ink-4" /></template>
          </NInput>
        </div>
        <table class="table">
          <thead><tr><th>机位</th><th>本系统{{ terms.entry }}</th><th>评测账号（本系统登记）</th><th>评测系统{{ terms.entry }}</th><th>提交</th><th /></tr></thead>
          <tbody>
            <tr v-for="t in mapRows" :key="t.team_id" :class="{ bad: !t.matched }">
              <td class="num">{{ t.seat_code || '—' }}</td>
              <td class="primary-text">{{ t.team_name }}<div class="secondary-text">{{ t.org }}</div></td>
              <td class="mono">{{ t.oj_username || '—' }}</td>
              <td>
                <template v-if="t.matched"><span class="status ok">{{ t.upstream_name || t.upstream_id }}</span><div class="secondary-text mono">{{ t.upstream_id }}</div></template>
                <span v-else class="status danger">未匹配</span>
              </td>
              <td class="num">{{ t.submissions }}</td>
              <td class="cell-actions"><button v-if="canEdit" type="button" class="btn btn-text btn-sm" @click="openAssign(t)">指定</button></td>
            </tr>
            <tr v-if="!mapRows.length"><td colspan="6" class="py-8 text-center text-ink-3">{{ st.teams.length ? (mapFilter === 'unmatched' ? `所有${terms.entry}都已对应` : `没有符合条件的${terms.entry}`) : `还没有${terms.entry}` }}</td></tr>
          </tbody>
        </table>
        <div v-if="st.upstream_unmatched.length" class="px-4 py-3 text-xs text-ink-3">评测系统中还有 {{ st.upstream_unmatched.length }} 个账号没有对应到本系统{{ terms.entry }}：{{ st.upstream_unmatched.slice(0, 6).map((u) => u.name || u.id).join('、') }}{{ st.upstream_unmatched.length > 6 ? ' 等' : '' }}</div>
      </div>
    </template>

    <!-- 连接设置 -->
    <NDrawer v-model:show="form.open" width="min(600px, 100vw)" placement="right">
      <NDrawerContent title="连接设置" closable>
        <div class="form">
          <div class="field">
            <label>系统类型</label>
            <div class="grid grid-cols-2 gap-2">
              <button type="button" class="tcard" :class="{ on: form.type === 'zjyycoj' }" @click="form.type = 'zjyycoj'"><b>ZJYYCOJ</b><small>校内评测系统</small></button>
              <button type="button" class="tcard" :class="{ on: form.type === 'domjudge' }" @click="form.type = 'domjudge'"><b>DOMjudge 等</b><small>CLICS 标准接口</small></button>
            </div>
          </div>
          <div class="field"><label>地址</label><input v-model="form.base_url" class="input" placeholder="https://judge.example.edu/api/v4" /><span class="hint">填接口根地址；如果已包含 /contests/编号，下面的外部赛事编号可留空</span></div>
          <div class="field"><label>外部赛事编号</label><input v-model="form.ext" class="input" placeholder="评测系统中的比赛编号，如 1" /></div>
          <div class="field"><label>账号</label><input v-model="form.username" class="input" autocomplete="off" placeholder="只读账号" /></div>
          <div class="field">
            <label>口令</label>
            <template v-if="!form.resetPw"><div class="flex items-center gap-2"><input class="input flex-1" value="••••••••" disabled /><button type="button" class="btn" @click="form.resetPw = true; form.password = ''"><KeyRound :size="14" />重置</button></div><span class="hint">已保存的口令不能查看，只能重置</span></template>
            <input v-else v-model="form.password" class="input" type="password" autocomplete="new-password" placeholder="输入新口令" />
          </div>
          <div class="field"><label>轮询与重试间隔</label><Segmented v-model="form.interval" :options="[{ value: '1000', label: '1 秒' }, { value: '2000', label: '2 秒' }, { value: '5000', label: '5 秒' }]" aria-label="轮询与重试间隔" /></div>
          <div class="field"><label class="flex items-center justify-between">保存后开始同步 <NSwitch v-model:value="form.enabled" /></label></div>
          <div class="flex items-center gap-2">
            <button type="button" class="btn" :disabled="form.testing || !form.base_url.trim()" @click="testConn"><PlugZap :size="14" />{{ form.testing ? '测试中…' : '测试连接' }}</button>
            <span v-if="form.test" class="text-[13px]" :class="form.test.ok ? 'text-ok-text' : 'text-danger'">{{ form.test.message }}<template v-if="form.test.contest_name"> · {{ form.test.contest_name }}</template><template v-if="form.test.latency_ms != null"> · {{ form.test.latency_ms }} ms</template></span>
          </div>
          <div v-if="form.test?.ok" class="flex items-center gap-2">
            <button type="button" class="btn" :disabled="timing.busy" @click="readTiming()"><Clock :size="14" />{{ timing.busy ? '读取中…' : '读取赛事时间' }}</button>
            <span class="hint">用评测系统中的开始时间、时长、封榜时长和罚时填写本赛事</span>
          </div>
        </div>
        <template #footer>
          <button type="button" class="btn" @click="form.open = false">取消</button>
          <button type="button" class="btn btn-primary ml-2" :disabled="form.busy" @click="saveSettings">保存</button>
        </template>
      </NDrawerContent>
    </NDrawer>

    <!-- 指定映射 -->
    <NModal v-model:show="assign.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>指定“{{ assign.row?.team_name }}”的评测账号</h3><p>选择评测系统中的{{ terms.entry }}；列表来自最近一次“自动匹配”拉取的账号。</p></div></div>
        <div class="modal-body form">
          <div class="field"><label>评测系统{{ terms.entry }}</label><NSelect v-model:value="assign.upstream" filterable clearable :options="upstreamOptions" placeholder="选择未对应的账号" /></div>
          <div class="field"><label>或直接填写编号</label><input v-model="assign.manual" class="input mono" :placeholder="`评测系统中的${terms.entry}编号`" /></div>
        </div>
        <div class="modal-foot">
          <button v-if="assign.row?.upstream_id" type="button" class="btn btn-text text-danger" @click="saveAssign(true)">取消映射</button>
          <div class="right"><button type="button" class="btn" @click="assign.open = false">取消</button><button type="button" class="btn btn-primary" @click="saveAssign()">保存</button></div>
        </div>
      </div>
    </NModal>

    <input ref="timingFile" type="file" accept=".ndjson,.json,.txt" class="hidden" @change="(e) => { const f = (e.target as HTMLInputElement).files?.[0]; (e.target as HTMLInputElement).value = ''; if (f) readTiming(f) }" />
    <!-- 赛事时间 -->
    <NModal v-model:show="timing.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>按评测系统设置赛事时间</h3><p>{{ timing.data?.source === 'file' ? '读取自事件文件' : '读取自评测系统' }}{{ timing.data?.name ? `：${timing.data.name}` : '' }}。确认后写入本赛事设置。</p></div></div>
        <div v-if="timing.data" class="modal-body">
          <table class="table table-compact">
            <thead><tr><th /><th>评测系统</th><th>本赛事当前</th></tr></thead>
            <tbody>
              <tr><td>开始时间</td><td class="num">{{ timing.data.start_time ? formatDateTimeCN(timing.data.start_time) : '—' }}</td><td class="num text-ink-3">{{ timing.current?.start_time ? formatDateTimeCN(timing.current.start_time) : '—' }}</td></tr>
              <tr><td>比赛时长</td><td>{{ timing.data.duration_sec ? hms(timing.data.duration_sec) : '—' }}</td><td class="text-ink-3">{{ timing.current?.duration_sec ? hms(timing.current.duration_sec) : '—' }}</td></tr>
              <tr><td>封榜时长</td><td>{{ timing.data.freeze_duration_sec ? hms(timing.data.freeze_duration_sec) : '不封榜' }}</td><td class="text-ink-3">{{ timing.current?.freeze_duration_sec ? hms(timing.current.freeze_duration_sec) : '不封榜' }}</td></tr>
              <tr><td>罚时</td><td>{{ timing.data.penalty_minutes }} 分钟</td><td class="text-ink-3">{{ timing.current?.penalty_minutes ?? '—' }} 分钟</td></tr>
              <tr v-if="timing.data.ended"><td>实际结束</td><td class="num">{{ formatDateTimeCN(timing.data.ended) }}</td><td /></tr>
            </tbody>
          </table>
          <label v-if="timing.data.name" class="mt-3 inline-flex items-center gap-2 text-[13px]"><input v-model="timing.useName" type="checkbox" />同时把赛事名称改为“{{ timing.data.name }}”</label>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="timing.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="timing.saving" @click="applyTiming">写入赛事设置</button></div></div>
      </div>
    </NModal>

    <!-- 历史回放 -->
    <NModal v-model:show="replay.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>历史回放（演练）</h3><p>把历史比赛的事件文件重新播放一遍，用于赛前演练榜单、气球和大屏。会写入当前赛事的数据，请只在演练用的赛事中使用。</p></div></div>
        <div class="modal-body form">
          <div class="field"><label>事件文件</label><input type="file" accept=".ndjson,.json,.txt" class="input" @change="replay.file = ($event.target as HTMLInputElement).files?.[0] || null" /><span class="hint">CLICS event-feed（每行一个事件）</span></div>
          <div class="field"><label>倍速</label><Segmented v-model="replay.speed" :options="SPEEDS" aria-label="倍速" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="replay.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="replay.busy || !replay.file" @click="startReplay"><Play :size="14" />开始回放</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.stat-row { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 16px; }
@media (max-width: 1000px) { .stat-row { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.stat-row .k { font-size: 12px; color: var(--text-3); }
.stat-row .v { font-size: 18px; font-weight: 600; margin-top: 4px; }
.stat-row .s { font-size: 12px; color: var(--text-3); margin-top: 2px; min-height: 20px; }
tr.bad td { background: var(--danger-bg); }
.tcard { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 10px 12px; border: 1px solid var(--border); border-radius: 10px; background: var(--bg-surface); cursor: pointer; text-align: left; color: var(--text-1); }
.tcard small { font-size: 12px; color: var(--text-3); }
.tcard.on { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; background: var(--brand-50); }
</style>
