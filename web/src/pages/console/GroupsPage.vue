<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NModal, NSelect } from 'naive-ui'
import { Award, Balloon, ChevronRight, Plus, Trash2, Users, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/** 原型 console-groups.html：维度（取值）→ 队伍范围（条件组合）→ 被各模块规则引用。 */
interface GroupVal { id: string; name: string; color: string; is_hidden: boolean; count: number }
interface Dim { id: string; name: string; kind: 'single' | 'multi'; is_builtin: boolean; values: GroupVal[] | null }
interface Cond { field: string; op: 'eq' | 'neq'; value: string }
interface Ref { module: string; name: string; path: string }
interface Scope { id: string; name: string; expr: { logic: string; conditions: Cond[] | null }; matched_count: number; preview_teams: Array<{ id: string; name: string }> | null; refs: Ref[]; builtin: boolean }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const router = useRouter()
const { terms } = useTerms()
const canEdit = computed(() => session.hasPerm('contest.edit'))
const vFocus = { mounted: (el: HTMLElement) => el.focus() }
const base = () => `/api/v1/contests/${encodeURIComponent(contest.currentContestId)}`

const dims = ref<Dim[]>([])
const scopes = ref<Scope[]>([])
const loading = ref(false)
async function load() {
  if (!contest.currentContestId) return
  loading.value = true
  try {
    const [d, s] = await Promise.all([api.get<Dim[]>(`${base()}/group-dimensions`), api.get<Scope[]>(`${base()}/team-scopes`)])
    dims.value = Array.isArray(d) ? d : []
    scopes.value = Array.isArray(s) ? s : []
  } catch (e: any) {
    toast.error(e?.message || '读取分组失败')
  } finally {
    loading.value = false
  }
}
watch(() => contest.currentContestId, load, { immediate: true })

/* ---------- 取值 ↔ 条件 ---------- */
const BUILTIN: Record<string, { field: string; value: string }> = {
  grp_offline: { field: 'way', value: 'offline' },
  grp_online: { field: 'way', value: 'online' },
  grp_official: { field: 'star', value: 'false' },
  grp_star: { field: 'star', value: 'true' },
  grp_girl: { field: 'girl', value: 'true' },
  grp_freshman: { field: 'freshman', value: 'true' },
}
const allValues = computed(() => dims.value.flatMap((d) => (d.values || []).map((v) => ({ ...v, dim: d }))))
function condOf(gid: string, op: 'eq' | 'neq'): Cond {
  const b = BUILTIN[gid]
  return b ? { field: b.field, op, value: b.value } : { field: 'group_id', op, value: gid }
}
function valueOfCond(c: Cond) {
  if (c.field === 'group_id') return allValues.value.find((v) => v.id === c.value)
  const gid = Object.keys(BUILTIN).find((k) => BUILTIN[k].field === c.field && BUILTIN[k].value === c.value)
  return gid ? allValues.value.find((v) => v.id === gid) : undefined
}
const chipStyle = (c: string) => ({ color: c, borderColor: `${c}55`, background: `${c}12` })

/* ---------- 维度与取值 ---------- */
const PALETTE = ['#3370ff', '#12b76a', '#f79009', '#ee46bc', '#7a5af8', '#0ba5ec', '#f04438', '#667085']
const newVal = reactive<Record<string, string>>({})
const addingIn = ref('')
async function addValue(d: Dim) {
  const name = (newVal[d.id] || '').trim()
  if (!name) return
  if ((d.values || []).some((v) => v.name === name)) {
    toast.warn('已有同名取值')
    return
  }
  try {
    await api.post(`${base()}/group-dimensions`, { dimension_id: d.id, group_name: name, color: PALETTE[(d.values?.length || 0) % PALETTE.length] })
    newVal[d.id] = ''
    addingIn.value = ''
    toast.ok(`已添加“${name}”`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '添加失败')
  }
}
const block = reactive({ open: false, name: '', rows: [] as Array<{ ref: string; scope: string }> })
async function deleteValue(v: GroupVal) {
  try {
    await api.del(`${base()}/group-dimensions?group_id=${encodeURIComponent(v.id)}`)
    toast.ok(`已删除“${v.name}”`)
    await load()
  } catch (e: any) {
    const blk = e?.raw?.blocking as Array<{ scope: string; refs: Ref[] }> | undefined
    if (blk?.length) showBlock(v.name, blk)
    else toast.error(e?.message || '删除失败')
  }
}
async function deleteDim(d: Dim) {
  if (!window.confirm(`删除维度“${d.name}”及其全部取值？已设置的${terms.value.entry}会被清除此维度。`)) return
  try {
    await api.del(`${base()}/group-dimensions?dimension_id=${encodeURIComponent(d.id)}`)
    toast.ok(`已删除维度“${d.name}”`)
    await load()
  } catch (e: any) {
    const blk = e?.raw?.blocking as Array<{ scope: string; refs: Ref[] }> | undefined
    if (blk?.length) showBlock(d.name, blk)
    else toast.error(e?.message || '删除失败')
  }
}
function showBlock(name: string, blk: Array<{ scope: string; refs: Ref[] }>) {
  block.name = name
  block.rows = blk.flatMap((b) => (b.refs.length ? b.refs.map((r) => ({ ref: `${r.module} · ${r.name}`, scope: b.scope })) : [{ ref: '（范围本身）', scope: b.scope }]))
  block.open = true
}

const dimForm = reactive({ open: false, name: '', kind: 'single' as 'single' | 'multi', input: '', values: [] as string[], busy: false })
function openDim() {
  Object.assign(dimForm, { open: true, name: '', kind: 'single', input: '', values: [], busy: false })
}
function pushDimValue() {
  const v = dimForm.input.trim()
  if (v && !dimForm.values.includes(v)) dimForm.values.push(v)
  dimForm.input = ''
}
async function createDim() {
  if (!dimForm.name.trim()) {
    toast.warn('请填写维度名称')
    return
  }
  pushDimValue()
  dimForm.busy = true
  try {
    const res = await api.post<{ dimension_id: string }>(`${base()}/group-dimensions`, { name: dimForm.name.trim(), kind: dimForm.kind })
    for (const [i, v] of dimForm.values.entries()) {
      await api.post(`${base()}/group-dimensions`, { dimension_id: res.dimension_id, group_name: v, color: PALETTE[i % PALETTE.length] })
    }
    dimForm.open = false
    toast.ok(`已创建维度“${dimForm.name.trim()}”`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '创建失败')
  } finally {
    dimForm.busy = false
  }
}

/* ---------- 范围编辑器 ---------- */
interface Line { gid: string | null; op: 'eq' | 'neq' }
const sc = reactive({ open: false, id: '', name: '', logic: 'AND', lines: [] as Line[], busy: false, hit: null as null | { n: number; list: string[] } })
function openScope(s?: Scope) {
  sc.open = true
  sc.id = s?.id || ''
  sc.name = s?.name || ''
  sc.logic = s?.expr?.logic === 'OR' ? 'OR' : 'AND'
  sc.lines = (s?.expr?.conditions || []).map((c) => ({ gid: valueOfCond(c)?.id || null, op: c.op === 'neq' ? 'neq' : 'eq' }))
  if (!sc.lines.length && !s) sc.lines.push({ gid: null, op: 'eq' })
  sc.hit = null
  preview()
}
const valueOptions = computed(() => dims.value.map((d) => ({
  type: 'group', key: d.id, label: d.name,
  children: (d.values || []).map((v) => ({ value: v.id, label: `${d.name} · ${v.name}` })),
})))
const exprOf = () => ({ logic: sc.logic, conditions: sc.lines.filter((l) => l.gid).map((l) => condOf(l.gid!, l.op)) })
let timer: ReturnType<typeof setTimeout> | null = null
function preview() {
  if (timer) clearTimeout(timer)
  timer = setTimeout(async () => {
    try {
      const r = await api.post<any>(`${base()}/team-scopes`, { name: sc.name || '预览', expr: exprOf(), preview_only: true })
      sc.hit = { n: r.matched_count, list: (r.preview_teams || []).map((t: any) => t.name) }
    } catch {
      sc.hit = null
    }
  }, 250)
}
watch(() => [sc.lines.map((l) => `${l.gid}:${l.op}`).join(','), sc.logic], () => sc.open && preview())
function opLabel(gid: string | null, op: string) {
  const multi = allValues.value.find((v) => v.id === gid)?.dim.kind === 'multi'
  return op === 'eq' ? (multi ? '包含' : '是') : multi ? '不包含' : '不是'
}
async function saveScope() {
  if (!sc.name.trim()) {
    toast.warn('请填写范围名称')
    return
  }
  if (scopes.value.some((s) => s.name === sc.name.trim() && s.id !== sc.id)) {
    toast.warn('已有同名范围')
    return
  }
  sc.busy = true
  try {
    await api.post(`${base()}/team-scopes`, { id: sc.id || undefined, name: sc.name.trim(), expr: exprOf() })
    sc.open = false
    toast.ok(sc.id ? '范围已更新' : '范围已创建，可在评奖、气球等设置中选择')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    sc.busy = false
  }
}
async function deleteScope(s: Scope) {
  if (!window.confirm(`删除范围“${s.name}”？`)) return
  try {
    await api.del(`${base()}/team-scopes/${encodeURIComponent(s.id)}`)
    sc.open = false
    toast.ok(`已删除“${s.name}”`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* ---------- 规则一览（只列真实引用） ---------- */
const MODULE_ICON: Record<string, any> = { 评奖: Award, 气球派送: Balloon }
const rules = computed(() => {
  const m = new Map<string, { path: string; items: string[] }>()
  for (const s of scopes.value) {
    for (const r of s.refs || []) {
      const e = m.get(r.module) || { path: r.path, items: [] }
      e.items.push(`${r.name}：${s.name}`)
      m.set(r.module, e)
    }
  }
  return [...m.entries()].map(([module, e]) => ({ module, path: e.path, text: e.items.join(' · ') }))
})
const unreferenced = computed(() => ['评奖', '气球派送'].filter((m) => !rules.value.some((r) => r.module === m)))
const UNREF_PATH: Record<string, string> = { 评奖: '/console/awards', 气球派送: '/console/balloons' }
</script>

<template>
  <div class="page">
    <PageHeader title="分组与标签" crumb="赛前准备">
      <template #actions>
        <button type="button" class="btn" @click="router.push('/console/teams')"><Users :size="16" />批量设置{{ terms.entry }}</button>
        <button v-if="canEdit" type="button" class="btn btn-primary" @click="openScope()"><Plus :size="16" />新建范围</button>
      </template>
    </PageHeader>

    <div class="layout">
      <div class="flex min-w-0 flex-col gap-4">
        <div class="flex items-center justify-between">
          <h2 class="m-0 text-[15px] font-semibold">维度</h2>
          <button v-if="canEdit" type="button" class="btn btn-sm" @click="openDim"><Plus :size="14" />新建维度</button>
        </div>
        <div v-if="!dims.length" class="card card-body text-center text-ink-3">{{ loading ? '加载中…' : '暂无维度' }}</div>
        <div class="grid grid-cols-3 gap-4">
          <div v-for="d in dims" :key="d.id" class="card dim-card">
            <div class="dim-head">
              <span class="t">{{ d.name }}<span v-if="d.is_builtin" class="tag tag-idle">预置</span></span>
              <span class="flex items-center gap-1 text-[12px] text-ink-3">{{ d.kind === 'multi' ? '多选' : '单选' }}
                <button v-if="canEdit && !d.is_builtin" type="button" class="icon-btn del" aria-label="删除维度" @click="deleteDim(d)"><Trash2 :size="14" /></button>
              </span>
            </div>
            <div v-for="v in d.values || []" :key="v.id" class="val-row">
              <span class="dot" :style="{ background: v.color }" />
              <span>{{ v.name }}</span>
              <span class="n">{{ v.count }} {{ terms.unitSuffix }}</span>
              <button v-if="canEdit && !d.is_builtin" type="button" class="icon-btn del" title="删除取值" @click="deleteValue(v)"><Trash2 :size="14" /></button>
            </div>
            <div v-if="!(d.values || []).length" class="val-row text-ink-4">暂无取值</div>
            <div v-if="canEdit && !d.is_builtin" class="val-row">
              <input
                v-if="addingIn === d.id"
                v-model="newVal[d.id]"
                v-focus
                class="input input-sm"
                placeholder="输入后回车"
                @keydown.enter="addValue(d)"
                @keydown.esc="addingIn = ''"
                @blur="!newVal[d.id] && (addingIn = '')"
              />
              <button v-else type="button" class="btn btn-text btn-sm" @click="addingIn = d.id"><Plus :size="14" />添加取值</button>
            </div>
            <div v-else-if="d.is_builtin" class="val-row text-[12px] text-ink-4">由{{ terms.entry }}信息自动计算</div>
          </div>
        </div>

        <div class="card mt-2">
          <div class="card-header"><h2>规则一览</h2><span class="text-[12px] text-ink-3">各模块引用的{{ terms.entry }}范围，点击跳转到对应设置</span></div>
          <RouterLink v-for="r in rules" :key="r.module" class="rule-row" :to="r.path">
            <span class="k"><component :is="MODULE_ICON[r.module] || ChevronRight" :size="16" />{{ r.module }}</span>
            <span>{{ r.text }}</span>
            <ChevronRight :size="14" class="text-ink-4" />
          </RouterLink>
          <RouterLink v-for="m in unreferenced" :key="m" class="rule-row" :to="UNREF_PATH[m]">
            <span class="k"><component :is="MODULE_ICON[m]" :size="16" />{{ m }}</span>
            <span class="text-ink-4">未限定范围（{{ m === '评奖' ? '尚未设置奖项池' : `全部线下${terms.entry}` }}）</span>
            <ChevronRight :size="14" class="text-ink-4" />
          </RouterLink>
        </div>
      </div>

      <div class="card self-start">
        <div class="card-header"><h2>{{ terms.entry }}范围</h2><button v-if="canEdit" type="button" class="btn btn-sm" @click="openScope()"><Plus :size="14" />新建</button></div>
        <div v-if="!scopes.length" class="px-5 py-6 text-center text-ink-3">{{ loading ? '加载中…' : '暂无范围' }}</div>
        <button v-for="s in scopes" :key="s.id" type="button" class="scope-row" :disabled="!canEdit" @click="openScope(s)">
          <div class="flex items-center justify-between"><b class="font-medium">{{ s.name }}</b><span class="num">{{ s.matched_count }} {{ terms.unitSuffix }}</span></div>
          <div class="cond mt-2">
            <template v-if="(s.expr?.conditions || []).length">
              <template v-for="(c, i) in s.expr.conditions || []" :key="i">
                <span v-if="i" class="op">{{ s.expr.logic === 'OR' ? '或' : '且' }}</span>
                <span class="text-[12px] text-ink-3">{{ valueOfCond(c)?.dim.name || '分组' }}{{ opLabel(valueOfCond(c)?.id || null, c.op) }}</span>
                <span class="gtag" :style="chipStyle(valueOfCond(c)?.color || '#667085')">{{ valueOfCond(c)?.name || c.value }}</span>
              </template>
            </template>
            <span v-else class="text-[12px] text-ink-3">无条件</span>
          </div>
          <div class="mt-2 text-[12px] text-ink-3">{{ s.refs?.length ? `被 ${s.refs.length} 处使用：${s.refs.map((r) => r.name).join('、')}` : '未被使用' }}</div>
        </button>
      </div>
    </div>

    <!-- 范围编辑 -->
    <NModal v-model:show="sc.open" :mask-closable="!sc.busy">
      <div class="modal-box lg">
        <div class="modal-head">
          <div><h3>{{ sc.id ? '编辑' : '新建' }}{{ terms.entry }}范围</h3><p>范围可以被气球、评奖等规则引用。</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="sc.open = false"><X :size="18" /></button>
        </div>
        <div class="modal-body">
          <div class="field mb-4"><label>范围名称 <span class="req">*</span></label><input v-model="sc.name" class="input w-[320px]!" maxlength="30" :placeholder="`例如：线下${terms.girlTag}（正式）`" /></div>
          <div class="mb-2 flex items-center gap-3">
            <span class="text-[13px] font-medium text-ink-2">条件</span>
            <Segmented v-if="sc.lines.length > 1" v-model="sc.logic" :options="[{ value: 'AND', label: '全部满足' }, { value: 'OR', label: '满足任一' }]" aria-label="条件关系" />
          </div>
          <div v-for="(l, i) in sc.lines" :key="i" class="cond-line">
            <span class="w-6 text-center text-[12px] text-ink-3">{{ i ? (sc.logic === 'OR' ? '或' : '且') : '' }}</span>
            <NSelect class="w-[260px]!" v-model:value="l.gid" :options="valueOptions as any" placeholder="选择取值" filterable />
            <Segmented v-model="l.op" :options="[{ value: 'eq', label: opLabel(l.gid, 'eq') }, { value: 'neq', label: opLabel(l.gid, 'neq') }]" aria-label="条件" />
            <button type="button" class="icon-btn" aria-label="删除条件" @click="sc.lines.splice(i, 1)"><X :size="15" /></button>
          </div>
          <button type="button" class="btn btn-text btn-sm" @click="sc.lines.push({ gid: null, op: 'eq' })"><Plus :size="14" />添加条件</button>
          <div class="hit-box mt-4">
            <div class="flex items-center justify-between"><span class="text-ink-3">命中{{ terms.entry }}</span><span class="text-[12px] text-ink-3">随条件实时更新</span></div>
            <div class="hit-num">{{ sc.hit ? `${sc.hit.n} ${terms.unitSuffix}` : '—' }}</div>
            <div v-if="sc.hit" class="hit-list">{{ sc.hit.list.join('、') }}<template v-if="sc.hit.n > sc.hit.list.length"> 等</template></div>
          </div>
        </div>
        <div class="modal-foot">
          <button v-if="sc.id && !scopes.find((s) => s.id === sc.id)?.builtin" type="button" class="btn btn-danger-ghost" @click="deleteScope(scopes.find((s) => s.id === sc.id)!)">删除范围</button>
          <span v-else class="text-[12px] text-ink-3">保存后可在评奖、气球等设置中选择此范围</span>
          <div class="right"><button type="button" class="btn" @click="sc.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="sc.busy" @click="saveScope">保存范围</button></div>
        </div>
      </div>
    </NModal>

    <!-- 新建维度 -->
    <NModal v-model:show="dimForm.open" :mask-closable="!dimForm.busy">
      <div class="modal-box">
        <div class="modal-head">
          <div><h3>新建维度</h3><p>例如“组别”“赞助商邀请”。每个取值会作为一个分组输出给外部工具。</p></div>
          <button type="button" class="icon-btn" aria-label="关闭" @click="dimForm.open = false"><X :size="18" /></button>
        </div>
        <div class="modal-body grid gap-4">
          <div class="field"><label>维度名称 <span class="req">*</span></label><input v-model="dimForm.name" class="input" placeholder="例如：组别" maxlength="20" /></div>
          <div class="field"><label>类型</label><Segmented v-model="dimForm.kind" :options="[{ value: 'single', label: `单选（每${terms.unitSuffix}一个取值）` }, { value: 'multi', label: '多选' }]" aria-label="类型" /></div>
          <div class="field">
            <label>取值</label>
            <div v-if="dimForm.values.length" class="flex flex-wrap gap-1.5">
              <span v-for="(v, i) in dimForm.values" :key="v" class="tag">{{ v }}<X :size="12" class="cursor-pointer" @click="dimForm.values.splice(i, 1)" /></span>
            </div>
            <input v-model="dimForm.input" class="input" placeholder="输入后回车添加，例如：本科组" @keydown.enter.prevent="pushDimValue" />
          </div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="dimForm.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="dimForm.busy" @click="createDim">创建</button></div></div>
      </div>
    </NModal>

    <!-- 阻止删除 -->
    <NModal v-model:show="block.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>无法删除“{{ block.name }}”</h3><p>以下范围正在使用此取值，请先修改这些范围。</p></div></div>
        <div class="modal-body">
          <div v-for="(r, i) in block.rows" :key="i" class="flex items-center justify-between border-b border-gray-100 py-2"><span>{{ r.ref }}</span><span class="text-[12px] text-ink-3">范围：{{ r.scope }}</span></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn btn-primary" @click="block.open = false">知道了</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.layout { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 20px; align-items: start; }
.dim-card { padding: 4px 0; }
.dim-head { display: flex; align-items: center; justify-content: space-between; padding: 12px 16px 8px; }
.dim-head .t { font-weight: 600; display: inline-flex; align-items: center; gap: 6px; }
.val-row { display: flex; align-items: center; gap: 8px; padding: 6px 16px; font-size: 14px; min-height: 36px; }
.val-row .dot { width: 8px; height: 8px; border-radius: 50%; flex: none; }
.val-row .n { margin-left: auto; color: var(--text-3); font-size: 12px; font-family: var(--font-num); }
.icon-btn.del { width: 26px; height: 26px; opacity: 0; }
.val-row:hover .icon-btn.del, .dim-head:hover .icon-btn.del { opacity: 1; }
.rule-row { display: grid; grid-template-columns: 140px 1fr auto; gap: 12px; align-items: center; padding: 12px 20px; border-bottom: 1px solid var(--gray-100); color: inherit; font-size: 14px; }
.rule-row:last-child { border-bottom: 0; }
.rule-row:hover { background: var(--gray-25); color: inherit; }
.rule-row .k { display: inline-flex; align-items: center; gap: 8px; color: var(--text-2); }
.scope-row { display: block; width: 100%; text-align: left; padding: 14px 20px; border: 0; border-bottom: 1px solid var(--gray-100); background: none; cursor: pointer; font: inherit; color: var(--text-1); }
.scope-row:hover:not(:disabled) { background: var(--gray-25); }
.scope-row:disabled { cursor: default; }
.cond { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.cond .op { font-size: 12px; color: var(--text-4); }
.gtag { display: inline-flex; align-items: center; height: 22px; padding: 0 8px; border-radius: 4px; border: 1px solid; font-size: 12px; font-weight: 500; }
.cond-line { display: flex; align-items: center; gap: 10px; margin-bottom: 8px; }
.hit-box { border: 1px solid var(--border); border-radius: 10px; padding: 14px 16px; background: var(--bg-subtle); font-size: 13px; }
.hit-num { font-family: var(--font-num); font-size: 26px; font-weight: 600; margin: 4px 0; }
.hit-list { font-size: 13px; color: var(--text-2); line-height: 1.7; }
@media (max-width: 1280px) { .layout { grid-template-columns: 1fr; } }
</style>
