<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { NCheckbox, NDrawer, NModal, NPopselect, NSelect } from 'naive-ui'
import { AlertTriangle, Building2, Download, Plus, Search, Upload, X } from 'lucide-vue-next'
import { downloadXlsx } from '@/app/ui/download'
import { useListSelection } from '@/app/ui/useListSelection'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/** 原型 console-orgs.html：学校列表 + 编辑抽屉（右侧实时预览榜单/大屏/滚榜）+ 单位库导入 + 批量校徽。 */
interface Org {
  id: string; institution_id: string; name: string; formal_name: string; display_name: string; short_name: string
  name_en: string; short_name_en: string; aliases: string[]; logo_url: string; logo_dark: string; brand_color: string
  category: string; country: string; subdivision: string; city: string; icpc_id: string; team_count: number; issues: string[]
}
interface Inst { id: string; formal_name: string; name_en: string; logo_light: string; brand_color: string; used_count: number }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const canEdit = computed(() => session.hasPerm('team.edit'))
const base = () => `/api/v1/contests/${encodeURIComponent(contest.currentContestId)}`
const CAT: Record<string, string> = { undergrad: '本科', vocational: '高职', highschool: '中学', guest: '特邀' }
const COUNTRY: Record<string, string> = { CHN: '中国', HKG: '中国香港', MAC: '中国澳门', TWN: '中国台湾' }
const SW = ['#1f4e9e', '#c8102e', '#0e7c66', '#6b2c91', '#d97706', '#155e75', '#3370ff']

const orgs = ref<Org[]>([])
const teamsByOrg = ref<Record<string, string[]>>({})
const loading = ref(false)
async function load() {
  if (!contest.currentContestId) return
  loading.value = true
  try {
    const [o, t] = await Promise.all([api.get<any>(`${base()}/orgs`), api.get<any[]>(`${base()}/teams`).catch(() => [])])
    orgs.value = (o?.orgs || []).map((x: Org) => ({ ...x, aliases: x.aliases || [], issues: x.issues || [] }))
    const m: Record<string, string[]> = {}
    for (const tm of t || []) if (tm.org_id) (m[tm.org_id] ||= []).push(tm.name)
    teamsByOrg.value = m
  } catch (e: any) {
    toast.error(e?.message || '读取学校失败')
  } finally {
    loading.value = false
  }
}
watch(() => contest.currentContestId, load, { immediate: true })

/* ---------- 显示设置（存赛事配置，公开榜单立即生效） ---------- */
const display = computed(() => (contest.currentContest as any)?.org_display || { board_name: 'display', screen_lang: 'zh' })
async function setDisplay(key: 'board_name' | 'screen_lang', v: string) {
  try {
    await api.put(base(), { org_display: { ...display.value, [key]: v } })
    await contest.refreshContests()
    toast.ok(key === 'board_name' ? '榜单显示名称已更新' : '大屏语言已更新')
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}

/* ---------- 列表 ---------- */
const keyword = ref('')
const fCat = ref<string | null>(null)
const fArea = ref<string | null>(null)
const onlyTodo = ref(false)
const areaOf = (o: Org) => [o.subdivision, o.city].filter(Boolean).join(' · ')
const areaOptions = computed(() => [...new Set(orgs.value.map((o) => o.subdivision).filter(Boolean))].map((v) => ({ value: v, label: v })))
const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return orgs.value.filter((o) => {
    if (onlyTodo.value && !o.issues.length) return false
    if (fCat.value && o.category !== fCat.value) return false
    if (fArea.value && o.subdivision !== fArea.value) return false
    return !q || [o.formal_name, o.display_name, o.short_name, o.name_en, o.short_name_en, ...o.aliases].join(' ').toLowerCase().includes(q)
  })
})
const { page, size: pageSize, paged } = usePager(filtered, 'orgs')
watch([keyword, fCat, fArea, onlyTodo], () => (page.value = 1))
const missingLogo = computed(() => orgs.value.filter((o) => !o.logo_url).length)
const missingEn = computed(() => orgs.value.filter((o) => !o.name_en).length)
const fromLib = computed(() => orgs.value.filter((o) => o.institution_id).length)

/* ---------- 勾选、批量与导出 ---------- */
const sel = useListSelection(filtered, paged, (o: Org) => o.id)
watch(orgs, () => sel.prune())
function exportOrgs() {
  const list = sel.rows.value.length ? sel.rows.value : filtered.value
  downloadXlsx(`学校与单位-${contest.currentContest?.short_code || ''}`, ['全称', '显示名', '简称', '英文名', '英文简称', '别名', '类别', '省份', '城市', `${terms.value.entry}数`, '校徽', '待完善'],
    list.map((o) => [o.formal_name, o.display_name, o.short_name, o.name_en, o.short_name_en, o.aliases.join('、'), CAT[o.category] || o.category, o.subdivision, o.city, o.team_count, o.logo_url ? '有' : '无', o.issues.join('、')]),
    { sheet: '学校与单位', contestId: contest.currentContestId })
    .then(() => toast.ok(`已导出 ${list.length} 所`))
    .catch((e: any) => toast.error(e?.message || '导出失败'))
}
const bulkBusy = ref(false)
async function bulkDelete() {
  const list = sel.rows.value
  const busy = list.filter((o) => o.team_count > 0)
  const free = list.filter((o) => o.team_count === 0)
  if (!free.length) return toast.warn(`所选学校都还有${terms.value.entry}，请改用“合并到”`)
  if (!window.confirm(`删除 ${free.length} 所没有${terms.value.entry}的学校？${busy.length ? `\n另有 ${busy.length} 所仍有${terms.value.entry}，将跳过。` : ''}`)) return
  bulkBusy.value = true
  let ok = 0
  for (const o of free) {
    try { await api.del(`${base()}/orgs/${encodeURIComponent(o.id)}`); ok++ } catch { /* 跳过失败项 */ }
  }
  bulkBusy.value = false
  toast.ok(`已删除 ${ok} 所${busy.length ? `，跳过 ${busy.length} 所` : ''}`)
  sel.clear()
  await load()
}
const bulkMergeTo = ref<string | null>(null)
async function bulkMerge() {
  const target = orgs.value.find((o) => o.id === bulkMergeTo.value)
  const list = sel.rows.value.filter((o) => o.id !== target?.id)
  if (!target || !list.length) return
  if (!window.confirm(`把 ${list.length} 所学校并入“${target.formal_name}”？原名称保留为别名，被合并的学校记录将删除。`)) return
  bulkBusy.value = true
  let ok = 0
  for (const o of list) {
    try { await api.post(`${base()}/orgs/merge`, { keep_org_id: target.id, merge_org_id: o.id }); ok++ } catch { /* 跳过失败项 */ }
  }
  bulkBusy.value = false
  bulkMergeTo.value = null
  toast.ok(`已把 ${ok} 所学校并入“${target.formal_name}”`)
  sel.clear()
  await load()
}
const initial = (o: { short_name?: string; formal_name?: string; name?: string }) => (o.short_name || o.formal_name || o.name || '?').slice(0, 1)

/* ---------- 编辑抽屉 ---------- */
const ed = reactive({
  open: false, busy: false, id: '', institution_id: '', formal_name: '', display_name: '', short_name: '', name_en: '', short_name_en: '',
  aliases: [] as string[], aliasInput: '', logo_url: '', logo_dark: '', brand_color: '#3370ff', category: 'undergrad', country: 'CHN',
  subdivision: '', city: '', icpc_id: '', sync_library: true, team_count: 0, mergeTo: null as string | null, uploading: '',
})
function openEditor(o?: Org) {
  Object.assign(ed, {
    open: true, busy: false, id: o?.id || '', institution_id: o?.institution_id || '', formal_name: o?.formal_name || '',
    display_name: o && o.display_name !== o.formal_name ? o.display_name : '', short_name: o?.short_name || '', name_en: o?.name_en || '',
    short_name_en: o?.short_name_en || '', aliases: [...(o?.aliases || [])], aliasInput: '', logo_url: o?.logo_url || '', logo_dark: o?.logo_dark || '',
    brand_color: o?.brand_color || '#3370ff', category: o?.category || 'undergrad', country: o?.country || 'CHN', subdivision: o?.subdivision || '',
    city: o?.city || '', icpc_id: o?.icpc_id || '', sync_library: true, team_count: o?.team_count || 0, mergeTo: null, uploading: '',
  })
}
function addAlias() {
  const v = ed.aliasInput.trim()
  if (v && !ed.aliases.includes(v)) ed.aliases.push(v)
  ed.aliasInput = ''
}
async function uploadLogo(kind: 'light' | 'dark', ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  ed.uploading = kind
  try {
    const form = new FormData()
    form.append('kind', kind === 'light' ? 'logo' : 'logo_dark')
    form.append('file', f)
    const res = await apiRequest<{ url: string }>(`${base()}/assets`, { method: 'POST', body: form })
    if (kind === 'light') ed.logo_url = res.url
    else ed.logo_dark = res.url
  } catch (e: any) {
    toast.error(e?.message || '上传失败')
  } finally {
    ed.uploading = ''
  }
}
async function saveOrg() {
  if (!ed.formal_name.trim()) {
    toast.warn('请填写全称')
    return
  }
  addAlias()
  ed.busy = true
  try {
    await api.post(`${base()}/orgs`, {
      id: ed.id || undefined, institution_id: ed.institution_id, formal_name: ed.formal_name.trim(), display_name: ed.display_name.trim(),
      short_name: ed.short_name.trim(), name_en: ed.name_en.trim(), short_name_en: ed.short_name_en.trim(), aliases: ed.aliases,
      logo_url: ed.logo_url, logo_dark: ed.logo_dark, brand_color: ed.brand_color, category: ed.category, country: ed.country,
      subdivision: ed.subdivision.trim(), city: ed.city.trim(), icpc_id: ed.icpc_id.trim(), sync_library: ed.sync_library,
    })
    ed.open = false
    toast.ok(ed.id ? '已保存，榜单与大屏将同步更新' : '已添加学校')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    ed.busy = false
  }
}
async function deleteOrg() {
  if (!window.confirm(`删除“${ed.formal_name}”？`)) return
  try {
    await api.del(`${base()}/orgs/${encodeURIComponent(ed.id)}`)
    ed.open = false
    toast.ok('已删除')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}
async function mergeOrg() {
  const target = orgs.value.find((o) => o.id === ed.mergeTo)
  if (!target) return
  if (!window.confirm(`把“${ed.formal_name}”的 ${terms.value.entryCount(ed.team_count)}并入“${target.formal_name}”？原名称会保留为别名，此学校记录将删除。`)) return
  try {
    await api.post(`${base()}/orgs/merge`, { keep_org_id: target.id, merge_org_id: ed.id })
    ed.open = false
    toast.ok(`已合并到“${target.formal_name}”`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '合并失败')
  }
}
const pv = computed(() => {
  const full = ed.formal_name.trim() || '学校全称'
  const disp = ed.display_name.trim() || full
  const short = ed.short_name.trim()
  const mode = display.value.board_name
  const board = mode === 'full' ? full : mode === 'short' ? short || disp : disp
  const lang = display.value.screen_lang
  const ens = ed.short_name_en.trim() || ed.name_en.trim()
  const screen = lang === 'en' ? ens || '缺少英文名' : lang === 'both' ? `${disp} · ${ens || '—'}` : disp
  const team = teamsByOrg.value[ed.id]?.[0] || `${terms.value.entry}名称`
  return { full, board, screen, team, ch: (short || full).slice(0, 1), en: ed.name_en.trim() || '缺少英文全称', lang: { zh: '中文', en: '英文', both: '中英双语' }[lang as 'zh'] || '中文' }
})

/* ---------- 单位库导入 ---------- */
const lib = reactive({ open: false, busy: false, q: '', list: [] as Inst[], sel: [] as string[] })
async function openLib() {
  Object.assign(lib, { open: true, busy: false, q: '', sel: [] })
  try {
    lib.list = await api.get<Inst[]>('/api/v1/institutions')
  } catch (e: any) {
    toast.error(e?.message || '读取单位库失败')
  }
}
const imported = computed(() => new Set(orgs.value.map((o) => o.institution_id).filter(Boolean)))
const libFiltered = computed(() => {
  const q = lib.q.trim().toLowerCase()
  return (lib.list || []).filter((i) => !imported.value.has(i.id) && (!q || `${i.formal_name} ${i.name_en}`.toLowerCase().includes(q)))
})
async function importLib() {
  if (!lib.sel.length) return
  lib.busy = true
  try {
    const r = await api.post<any>(`${base()}/orgs/import-library`, { institution_ids: lib.sel })
    lib.open = false
    toast.ok(`已导入 ${r.imported} 所学校`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '导入失败')
  } finally {
    lib.busy = false
  }
}

/* ---------- 批量上传校徽 ---------- */
interface LogoFile { filename: string; data_url: string; org_id: string | null; matched_name: string; matched_by: string }
const logos = reactive({ open: false, busy: false, files: [] as LogoFile[] })
const logoInput = ref<HTMLInputElement | null>(null)
function openLogos() {
  Object.assign(logos, { open: true, busy: false, files: [] })
}
const readAsDataURL = (f: File) => new Promise<string>((res, rej) => {
  const r = new FileReader()
  r.onload = () => res(String(r.result))
  r.onerror = () => rej(r.error)
  r.readAsDataURL(f)
})
async function pickLogos(list: FileList | null | undefined) {
  const files = [...(list || [])].filter((f) => /\.(png|jpe?g|webp|svg)$/i.test(f.name))
  if (!files.length) {
    toast.warn('请选择 PNG、JPG、WEBP 或 SVG 图片')
    return
  }
  const big = files.find((f) => f.size > 5 * 1024 * 1024)
  if (big) {
    toast.warn(`${big.name} 超过 5 MB`)
    return
  }
  logos.busy = true
  try {
    const data = await Promise.all(files.map(async (f) => ({ filename: f.name, data_url: await readAsDataURL(f) })))
    const res = await api.post<any>(`${base()}/orgs/batch-logos`, { files: data.map((d) => ({ filename: d.filename })), commit: false })
    logos.files = data.map((d, i) => {
      const m = res.results?.[i] || {}
      return { ...d, org_id: m.matched_id || null, matched_name: m.matched_name || '', matched_by: m.matched_by || '' }
    })
  } catch (e: any) {
    toast.error(e?.message || '匹配失败')
  } finally {
    logos.busy = false
  }
}
const logoMatched = computed(() => logos.files.filter((f) => f.org_id))
async function commitLogos() {
  if (!logoMatched.value.length) return
  logos.busy = true
  try {
    await api.post(`${base()}/orgs/batch-logos`, { files: logoMatched.value.map((f) => ({ filename: f.filename, data_url: f.data_url, org_id: f.org_id })), commit: true })
    logos.open = false
    toast.ok(`已更新 ${logoMatched.value.length} 所学校的校徽`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '导入失败')
  } finally {
    logos.busy = false
  }
}
const orgOptions = computed(() => orgs.value.map((o) => ({ value: o.id, label: o.formal_name })))
</script>

<template>
  <div class="page">
    <PageHeader title="学校与单位" crumb="赛前准备">
      <template #actions>
        <template v-if="canEdit">
          <button type="button" class="btn" @click="openLib"><Building2 :size="16" />从单位库导入</button>
          <button type="button" class="btn" :disabled="!orgs.length" @click="openLogos"><Upload :size="16" />批量上传校徽</button>
          <button type="button" class="btn btn-primary" @click="openEditor()"><Plus :size="16" />添加学校</button>
        </template>
      </template>
    </PageHeader>

    <div v-if="missingLogo || missingEn" class="alert alert-warn mb-4">
      <AlertTriangle :size="16" />
      <div class="grow"><template v-if="missingLogo"><strong>{{ missingLogo }} 所</strong>学校缺少校徽</template><template v-if="missingLogo && missingEn">，</template><template v-if="missingEn"><strong>{{ missingEn }} 所</strong>缺少英文名</template>。滚榜和英文大屏会使用占位显示。</div>
      <a href="#" class="whitespace-nowrap" @click.prevent="onlyTodo = !onlyTodo">{{ onlyTodo ? '查看全部' : '只看待完善' }}</a>
    </div>

    <div class="card mb-4">
      <div class="settings-row">
        <span><span class="lbl">榜单显示</span><Segmented :model-value="display.board_name" :options="[{ value: 'full', label: '全称' }, { value: 'display', label: '显示名称' }, { value: 'short', label: '简称' }]" aria-label="榜单显示" @update:model-value="(v: string) => canEdit && setDisplay('board_name', v)" /></span>
        <span><span class="lbl">大屏语言</span><Segmented :model-value="display.screen_lang" :options="[{ value: 'zh', label: '中文' }, { value: 'en', label: '英文' }, { value: 'both', label: '中英双语' }]" aria-label="大屏语言" @update:model-value="(v: string) => canEdit && setDisplay('screen_lang', v)" /></span>
        <span class="ml-auto text-[12px] text-ink-3">本赛事 {{ orgs.length }} 所<template v-if="orgs.length"> · {{ fromLib }} 所引用自单位库</template></span>
      </div>
    </div>

    <div class="card">
      <div class="toolbar">
        <div class="input-icon w-[280px]!"><Search :size="15" /><input v-model="keyword" class="input" placeholder="搜索全称、简称、英文名、别名" /></div>
        <div class="filters">
          <NPopselect v-model:value="fCat" :options="Object.entries(CAT).map(([value, label]) => ({ value, label }))" trigger="click">
            <span class="filter-chip" :class="{ applied: fCat }"><template v-if="fCat">类别：{{ CAT[fCat] }}<X :size="13" @click.stop="fCat = null" /></template><template v-else><Plus :size="13" />类别</template></span>
          </NPopselect>
          <NPopselect v-model:value="fArea" :options="areaOptions" scrollable trigger="click">
            <span class="filter-chip" :class="{ applied: fArea }"><template v-if="fArea">地区：{{ fArea }}<X :size="13" @click.stop="fArea = null" /></template><template v-else><Plus :size="13" />地区</template></span>
          </NPopselect>
          <span class="filter-chip" :class="{ applied: onlyTodo }" @click="onlyTodo = !onlyTodo"><template v-if="onlyTodo">完善度：待完善<X :size="13" /></template><template v-else><Plus :size="13" />完善度</template></span>
        </div>
        <div class="ml-auto flex items-center gap-2 text-[13px]">
          <template v-if="sel.selected.value.length && canEdit">
            <span class="text-ink-3">已选 {{ sel.selected.value.length }}</span>
            <NSelect v-model:value="bulkMergeTo" size="small" class="w-[200px]!" :options="orgOptions" filterable placeholder="合并到…" />
            <button type="button" class="btn btn-sm" :disabled="!bulkMergeTo || bulkBusy" @click="bulkMerge">合并</button>
            <button type="button" class="btn btn-sm btn-danger-ghost" :disabled="bulkBusy" @click="bulkDelete">删除</button>
            <button type="button" class="btn btn-text btn-sm" @click="sel.clear()">取消选择</button>
          </template>
          <button type="button" class="btn btn-sm" :disabled="!filtered.length" @click="exportOrgs"><Download :size="14" />{{ sel.selected.value.length ? `导出所选 ${sel.selected.value.length}` : '导出 Excel' }}</button>
        </div>
      </div>
      <div class="overflow-x-auto">
        <table class="table">
          <thead><tr><th class="w-[40px]!" @click.stop><NCheckbox :checked="sel.pageAll.value" :indeterminate="sel.pageSome.value" @update:checked="sel.togglePage" /></th><th class="w-[56px]!">校徽</th><th>学校</th><th>英文名</th><th>类别</th><th>地区</th><th>{{ terms.entry }}</th><th>完善度</th><th /></tr></thead>
          <tbody>
            <tr v-if="!paged.length"><td colspan="9" class="py-12 text-center text-ink-3">{{ loading ? '加载中…' : orgs.length ? '没有符合条件的学校' : `还没有学校。导入${terms.entry}时会自动创建，也可从单位库导入。` }}</td></tr>
            <tr v-for="o in paged" :key="o.id" class="cursor-pointer" @click="canEdit && openEditor(o)">
              <td @click.stop><NCheckbox :checked="sel.isSelected(o)" @update:checked="(v: boolean) => sel.toggle(o, v)" /></td>
              <td>
                <img v-if="o.logo_url" :src="o.logo_url" class="logo" alt="" />
                <span v-else class="logo missing" :style="{ background: o.brand_color }">{{ initial(o) }}</span>
              </td>
              <td><div class="font-medium">{{ o.formal_name }}</div><div class="secondary-text">显示：{{ o.display_name }}{{ o.short_name ? ` · ${o.short_name}` : '' }}</div></td>
              <td><template v-if="o.name_en"><div>{{ o.name_en }}</div><div class="secondary-text">{{ o.short_name_en }}</div></template><span v-else class="text-ink-4">—</span></td>
              <td><span class="tag tag-idle">{{ CAT[o.category] || o.category }}</span></td>
              <td class="text-ink-3">{{ areaOf(o) || '—' }}</td>
              <td class="num">{{ o.team_count }}</td>
              <td><template v-if="o.issues.length"><span v-for="x in o.issues" :key="x" class="tag tag-warn mr-1">{{ x === '缺英文' ? '缺英文名' : x }}</span></template><span v-else class="status ok">完整</span></td>
              <td class="text-right"><button v-if="canEdit" type="button" class="btn btn-text btn-sm" @click.stop="openEditor(o)">编辑</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="flex items-center justify-between px-4 py-3">
        <span class="text-[13px] text-ink-3">{{ onlyTodo ? `待完善 ${filtered.length} 所` : `共 ${filtered.length} 所` }}</span>
        <ListPager v-model:page="page" v-model:size="pageSize" :total="filtered.length" />
      </div>
    </div>

    <!-- 编辑抽屉 -->
    <NDrawer v-model:show="ed.open" width="min(960px, 100vw)" placement="right" :mask-closable="!ed.busy">
      <div class="flex h-full flex-col">
        <div class="card-header">
          <h3>{{ ed.id ? `编辑学校 · ${ed.formal_name}` : '添加学校' }}</h3>
          <div class="flex items-center gap-2"><span v-if="ed.institution_id" class="text-[12px] text-ink-3">引用单位库 · 勾选同步后修改会更新单位库</span><button type="button" class="icon-btn" aria-label="关闭" @click="ed.open = false"><X :size="18" /></button></div>
        </div>
        <div class="ed-grid">
          <div class="ed-form">
            <div class="ed-sec">名称</div>
            <div class="form-grid">
              <div class="field span-2"><label>全称 <span class="req">*</span></label><input v-model="ed.formal_name" class="input" maxlength="60" /></div>
              <div class="field"><label>显示名称</label><input v-model="ed.display_name" class="input" :placeholder="ed.formal_name" /><span class="hint">榜单与大屏使用，留空则同全称</span></div>
              <div class="field"><label>简称</label><input v-model="ed.short_name" class="input" /><span class="hint">窄列、手机榜单、小票使用</span></div>
              <div class="field"><label>英文全称</label><input v-model="ed.name_en" class="input" /></div>
              <div class="field"><label>英文简称</label><input v-model="ed.short_name_en" class="input" /></div>
              <div class="field span-2">
                <label>别名</label>
                <div class="alias-box">
                  <span v-for="(a, i) in ed.aliases" :key="a" class="chip">{{ a }}<X :size="12" class="cursor-pointer text-ink-4" @click="ed.aliases.splice(i, 1)" /></span>
                  <input v-model="ed.aliasInput" placeholder="输入别名后回车" @keydown.enter.prevent="addAlias" />
                </div>
                <span class="hint">导入和报名时用于自动匹配</span>
              </div>
            </div>
            <div class="ed-sec">校徽</div>
            <div class="form-grid">
              <label class="upload-slot">
                <div class="pv bg-white"><img v-if="ed.logo_url" :src="ed.logo_url" alt="" /><span v-else class="mk" :style="{ background: ed.brand_color }">{{ pv.ch }}</span></div>
                <div><div>{{ ed.uploading === 'light' ? '上传中…' : '浅色背景版本' }}</div><div class="text-[12px] text-ink-3">控制台、门户、证书 · PNG/SVG ≥ 512px</div></div>
                <input type="file" accept="image/png,image/jpeg,image/webp" hidden @change="uploadLogo('light', $event)" />
              </label>
              <label class="upload-slot">
                <div class="pv dark"><img v-if="ed.logo_dark || ed.logo_url" :src="ed.logo_dark || ed.logo_url" alt="" /><span v-else class="mk ring" :style="{ background: ed.brand_color }">{{ pv.ch }}</span></div>
                <div><div>{{ ed.uploading === 'dark' ? '上传中…' : '深色背景版本' }}</div><div class="text-[12px] text-ink-3">大屏、滚榜（可选，未上传时用浅色版）</div></div>
                <input type="file" accept="image/png,image/jpeg,image/webp" hidden @change="uploadLogo('dark', $event)" />
              </label>
              <div class="field span-2">
                <label>主题色</label>
                <div class="flex items-center gap-2">
                  <button v-for="c in SW" :key="c" type="button" class="swatch" :class="{ on: c === ed.brand_color }" :style="{ background: c, color: c }" :aria-label="c" @click="ed.brand_color = c" />
                  <input v-model="ed.brand_color" type="color" class="swatch-input" aria-label="自定义颜色" />
                  <span class="mono text-[12px] text-ink-3">{{ ed.brand_color }}</span>
                </div>
                <span class="hint">用于滚榜卡片光效和无校徽时的占位</span>
              </div>
            </div>
            <div class="ed-sec">归属</div>
            <div class="form-grid">
              <div class="field"><label>国家 / 地区</label><NSelect v-model:value="ed.country" :options="Object.entries(COUNTRY).map(([value, label]) => ({ value, label }))" /></div>
              <div class="field"><label>省份 · 城市</label><div class="flex gap-2"><input v-model="ed.subdivision" class="input" placeholder="省份" /><input v-model="ed.city" class="input" placeholder="城市" /></div></div>
              <div class="field"><label>类别</label><Segmented v-model="ed.category" :options="Object.entries(CAT).map(([value, label]) => ({ value, label }))" aria-label="类别" /></div>
              <div class="field"><label>ICPC 机构编号</label><input v-model="ed.icpc_id" class="input" placeholder="可选" /></div>
            </div>
            <label class="mt-5 inline-flex items-center gap-2 text-[13px] text-ink-2"><input v-model="ed.sync_library" type="checkbox" />同步到单位库，下次办赛可直接导入</label>
            <template v-if="ed.id">
              <div class="ed-sec">其他操作</div>
              <div class="flex flex-wrap items-center gap-2">
                <NSelect class="w-[260px]!" v-model:value="ed.mergeTo" :options="orgOptions.filter((o) => o.value !== ed.id)" filterable placeholder="选择要并入的学校" />
                <button type="button" class="btn btn-sm" :disabled="!ed.mergeTo" @click="mergeOrg">合并</button>
                <button type="button" class="btn btn-sm btn-danger-ghost ml-auto" :disabled="ed.team_count > 0" :title="ed.team_count ? `有${terms.entry}的学校不能删除，可先合并` : ''" @click="deleteOrg">删除学校</button>
              </div>
            </template>
          </div>
          <div class="ed-prev">
            <div class="prev-block">
              <div class="prev-label"><span>控制台 / 门户榜单</span><span>浅色</span></div>
              <div class="lb-light"><span class="num font-semibold">1</span><span class="mini" :style="{ background: ed.brand_color }"><img v-if="ed.logo_url" :src="ed.logo_url" alt="" /><template v-else>{{ pv.ch }}</template></span><div class="min-w-0"><div class="truncate font-medium">{{ pv.board }}</div><div class="truncate text-[11px] text-ink-3">{{ pv.team }}</div></div></div>
            </div>
            <div class="prev-block">
              <div class="prev-label"><span>赛场大屏榜单</span><span>{{ pv.lang }}</span></div>
              <div class="lb-dark"><span class="rk">01</span><span class="mini" :style="{ background: ed.brand_color }"><img v-if="ed.logo_dark || ed.logo_url" :src="ed.logo_dark || ed.logo_url" alt="" /><template v-else>{{ pv.ch }}</template></span><div class="min-w-0"><div class="truncate font-semibold">{{ pv.team }}</div><div class="sub truncate">{{ pv.screen }}</div></div></div>
            </div>
            <div class="prev-block">
              <div class="prev-label"><span>滚榜卡片</span><span>深色</span></div>
              <div class="resolver-card" :style="{ '--brand-c': ed.brand_color }">
                <div class="big" :style="{ background: ed.brand_color }"><img v-if="ed.logo_dark || ed.logo_url" :src="ed.logo_dark || ed.logo_url" alt="" /><template v-else>{{ pv.ch }}</template></div>
                <div class="fn">{{ pv.full }}</div>
                <div class="en">{{ pv.en }}</div>
                <div class="tm">{{ pv.team }}</div>
              </div>
            </div>
            <div class="text-[12px] text-ink-3">预览随左侧填写实时更新，榜单名称与大屏语言取自页面顶部设置</div>
          </div>
        </div>
        <div class="card-footer"><button type="button" class="btn" @click="ed.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="ed.busy" @click="saveOrg">保存</button></div>
      </div>
    </NDrawer>

    <!-- 单位库导入 -->
    <NModal v-model:show="lib.open" :mask-closable="!lib.busy">
      <div class="modal-box">
        <div class="modal-head"><div><h3>从单位库导入</h3><p>单位库中的学校已包含校徽和英文名，可直接用于本赛事。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="lib.open = false"><X :size="18" /></button></div>
        <div class="modal-body">
          <div class="input-icon mb-2"><Search :size="15" /><input v-model="lib.q" class="input" placeholder="搜索学校" /></div>
          <div class="max-h-[360px]! overflow-auto">
            <div v-if="!libFiltered.length" class="py-8 text-center text-ink-3">{{ lib.list.length ? '单位库中的学校都已在本赛事中' : '单位库为空。编辑学校时勾选“同步到单位库”即可积累。' }}</div>
            <label v-for="i in libFiltered" :key="i.id" class="lib-item">
              <input v-model="lib.sel" type="checkbox" :value="i.id" />
              <img v-if="i.logo_light" :src="i.logo_light" class="logo sm" alt="" />
              <span v-else class="logo sm" :style="{ background: i.brand_color }">{{ i.formal_name.slice(0, 1) }}</span>
              <span class="grow"><span class="block">{{ i.formal_name }}</span><span class="block text-[12px] text-ink-3">{{ i.name_en || '—' }}</span></span>
              <span class="text-[12px] text-ink-3">{{ i.used_count ? `已在 ${i.used_count} 场赛事中使用` : '未使用' }}</span>
            </label>
          </div>
        </div>
        <div class="modal-foot"><span class="text-[13px] text-ink-3">已选 {{ lib.sel.length }} 所</span><div class="right"><button type="button" class="btn" @click="lib.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="!lib.sel.length || lib.busy" @click="importLib">导入</button></div></div>
      </div>
    </NModal>

    <!-- 批量上传校徽 -->
    <NModal v-model:show="logos.open" :mask-closable="!logos.busy">
      <div class="modal-box lg">
        <div class="modal-head"><div><h3>批量上传校徽</h3><p>按文件名匹配学校的简称、英文简称或别名，例如 ZJUT.svg、浙工大.png。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="logos.open = false"><X :size="18" /></button></div>
        <div class="modal-body">
          <div class="dropzone mb-4" role="button" tabindex="0" @click="logoInput?.click()" @keydown.enter="logoInput?.click()" @dragover.prevent @drop.prevent="pickLogos($event.dataTransfer?.files)">
            <Upload :size="26" class="text-brand-500" />
            <div class="mt-2">{{ logos.busy ? '正在匹配…' : logos.files.length ? `已选择 ${logos.files.length} 个文件，点击重新选择` : '拖入文件，或点击选择' }}</div>
            <div class="text-[12px] text-ink-3">支持多个 PNG / JPG / WEBP / SVG 文件，单个不超过 5 MB</div>
          </div>
          <input ref="logoInput" type="file" multiple accept=".png,.jpg,.jpeg,.webp,.svg" hidden @change="pickLogos(($event.target as HTMLInputElement).files); ($event.target as HTMLInputElement).value = ''" />
          <table v-if="logos.files.length" class="table table-compact">
            <thead><tr><th>文件</th><th>匹配学校</th><th>匹配依据</th><th>状态</th></tr></thead>
            <tbody>
              <tr v-for="f in logos.files" :key="f.filename">
                <td><div class="flex items-center gap-2"><img :src="f.data_url" class="h-7 w-7 rounded object-contain" alt="" /><span class="mono">{{ f.filename }}</span></div></td>
                <td>
                  <span v-if="f.matched_by && f.matched_by !== '手动指定'">{{ f.matched_name }}</span>
                  <NSelect class="w-[220px]!" v-else v-model:value="f.org_id" :options="orgOptions" filterable clearable size="small" placeholder="请选择学校…" @update:value="f.matched_by = f.org_id ? '手动指定' : ''" />
                </td>
                <td class="text-ink-3">{{ f.matched_by || '—' }}</td>
                <td><span class="status" :class="f.org_id ? 'ok' : 'warn'">{{ f.org_id ? '已匹配' : '未匹配' }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="modal-foot">
          <span class="text-[13px] text-ink-3"><template v-if="logos.files.length">{{ logoMatched.length }} 个已匹配 · {{ logos.files.length - logoMatched.length }} 个需手动指定</template></span>
          <div class="right"><button type="button" class="btn" @click="logos.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="!logoMatched.length || logos.busy" @click="commitLogos">导入 {{ logoMatched.length }} 个</button></div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.settings-row { display: flex; align-items: center; gap: 28px; padding: 12px 20px; flex-wrap: wrap; }
.settings-row .lbl { font-size: 13px; color: var(--text-3); margin-right: 10px; }
.logo { width: 36px; height: 36px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-weight: 600; font-size: 14px; object-fit: contain; background: #fff; }
.logo.missing { outline: 1.5px dashed var(--gray-300); outline-offset: 2px; }
.logo.sm { width: 30px; height: 30px; font-size: 12px; flex: none; }
.ed-grid { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(0, 1fr) 340px; overflow: hidden; }
.ed-form { padding: 4px 24px 24px; overflow: auto; }
.ed-sec { font-size: 13px; font-weight: 600; color: var(--text-1); margin: 22px 0 12px; }
.ed-prev { background: var(--bg-subtle); border-left: 1px solid var(--border); padding: 20px; overflow: auto; display: flex; flex-direction: column; gap: 16px; }
.alias-box { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; min-height: 34px; padding: 4px 8px; border: 1px solid var(--border-strong); border-radius: var(--radius-md); background: #fff; }
.alias-box input { flex: 1; min-width: 120px; border: 0; outline: none; font: inherit; font-size: 14px; height: 24px; }
.chip { display: inline-flex; align-items: center; gap: 4px; height: 24px; padding: 0 8px; border-radius: 4px; background: var(--gray-100); font-size: 13px; }
.upload-slot { display: flex; align-items: center; gap: 12px; padding: 12px; border: 1px dashed var(--gray-300); border-radius: 10px; cursor: pointer; font-size: 14px; }
.upload-slot:hover { border-color: var(--brand-500); background: var(--brand-50); }
.upload-slot .pv { width: 56px; height: 56px; border-radius: 10px; display: grid; place-items: center; flex: none; border: 1px solid var(--border); overflow: hidden; }
.upload-slot .pv.dark { background: #061433; border-color: #061433; }
.upload-slot .pv img { width: 44px; height: 44px; object-fit: contain; }
.mk { width: 40px; height: 40px; border-radius: 50%; color: #fff; display: grid; place-items: center; font-weight: 600; }
.mk.ring { box-shadow: 0 0 0 2px #fff; }
.swatch { width: 24px; height: 24px; border-radius: 50%; border: 0; cursor: pointer; }
.swatch.on { box-shadow: 0 0 0 2px #fff, 0 0 0 4px currentColor; }
.swatch-input { width: 28px; height: 28px; padding: 0; border: 1px solid var(--border-strong); border-radius: 6px; background: none; cursor: pointer; }
.prev-label { display: flex; justify-content: space-between; font-size: 12px; color: var(--text-3); margin-bottom: 6px; }
.mini { width: 26px; height: 26px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-size: 12px; font-weight: 600; flex: none; overflow: hidden; }
.mini img { width: 100%; height: 100%; object-fit: contain; background: #fff; }
.lb-light { display: grid; grid-template-columns: 22px 26px minmax(0, 1fr); gap: 10px; align-items: center; padding: 10px 12px; background: #fff; border: 1px solid var(--border); border-radius: 8px; font-size: 13px; }
.lb-dark { display: grid; grid-template-columns: 26px 26px minmax(0, 1fr); gap: 10px; align-items: center; padding: 10px 12px; background: #0b1a3a; color: #e6edff; border-radius: 8px; font-size: 13px; }
.lb-dark .rk { font-family: var(--font-num); color: #ffd166; font-weight: 700; }
.lb-dark .sub { font-size: 11px; color: #8ea3d1; }
.resolver-card { position: relative; overflow: hidden; border-radius: 12px; padding: 20px; text-align: center; color: #fff; background: radial-gradient(circle at 50% 0%, color-mix(in srgb, var(--brand-c) 55%, transparent), transparent 70%), #061433; }
.resolver-card .big { width: 64px; height: 64px; border-radius: 50%; margin: 0 auto 10px; display: grid; place-items: center; font-size: 24px; font-weight: 700; box-shadow: 0 0 0 3px rgba(255,255,255,.85); overflow: hidden; }
.resolver-card .big img { width: 100%; height: 100%; object-fit: contain; background: #fff; }
.resolver-card .fn { font-size: 16px; font-weight: 600; }
.resolver-card .en { font-size: 11px; color: #a9b8dd; margin-top: 2px; }
.resolver-card .tm { font-size: 12px; color: #d0dbf5; margin-top: 8px; }
.dropzone { border: 1.5px dashed var(--gray-300); border-radius: 12px; padding: 24px; text-align: center; cursor: pointer; background: var(--gray-25); display: flex; flex-direction: column; align-items: center; }
.dropzone:hover { border-color: var(--brand-500); background: var(--brand-50); }
.lib-item { display: flex; align-items: center; gap: 12px; padding: 10px 4px; border-bottom: 1px solid var(--gray-100); cursor: pointer; font-size: 14px; }
.lib-item:hover { background: var(--gray-25); }
</style>
