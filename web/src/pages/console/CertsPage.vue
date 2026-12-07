<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import ListPager from '@/components/ui/ListPager.vue'
import { usePager } from '@/app/ui/usePager'
import { NCheckbox, NCheckboxGroup, NDatePicker, NInput, NModal, NPopover } from 'naive-ui'
import { Award, ChevronDown, Download, FileText, Info, RefreshCw, Search, Upload, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'

/**
 * 原型 console-certs.html：评奖发布后才能签发；预览直接用真实数据渲染；作废需填写原因，核验页显示作废状态。
 * 设置保存在 /certificates/config；签发只补签尚未签发的证书；PDF 由服务端按所选模板生成。
 */
interface Cfg { template: 'classic' | 'modern' | 'dark'; issuer: string; sign_date: string; code_rule: string; show_members: boolean; show_coach: boolean; show_rank: boolean; show_qr: boolean; background_url: string }
interface Pair { award_id: string; citation: string; tier: string; team_id: string; team_name: string; org_name: string; code: string; members: string; coach: string; rank: number }
interface Cert { code: string; award_id: string; tier: string; team_id: string; citation: string; team_name: string; org_name: string; status: string; revoke_reason: string; replaced_by: string; verify_count: number; issued_at: string }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { isIndividual, terms } = useTerms()
const canIssue = computed(() => session.hasPerm('cert.issue'))
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const cfg = reactive<Cfg>({ template: 'classic', issuer: '', sign_date: '', code_rule: '{赛事}-{奖项}-{序号}', show_members: true, show_coach: true, show_rank: false, show_qr: true, background_url: '' })
const savedCfg = ref('')
const cfgDirty = computed(() => !!savedCfg.value && JSON.stringify(cfg) !== savedCfg.value)
const pairs = ref<Pair[]>([])
const certs = ref<Cert[]>([])
const stats = ref<any>({ expected: 0, kinds: {}, issued: 0, revoked: 0, verified: 0 })
const published = ref(false)
const shortCode = ref('')

async function load() {
  if (!cid.value) return
  try {
    const [ov, list] = await Promise.all([api.get<any>(base('/certificates/overview')), api.get<Cert[]>(base('/certificates'))])
    Object.assign(cfg, ov.config)
    savedCfg.value = JSON.stringify(cfg)
    pairs.value = ov.pairs || []
    stats.value = ov.stats
    published.value = !!ov.published
    shortCode.value = ov.short_code || ''
    certs.value = list || []
    if (sampleIdx.value >= pairs.value.length) sampleIdx.value = 0
  } catch (e: any) {
    toast.error(e?.message || '读取证书信息失败')
  }
}
watch(cid, load, { immediate: true })

/* ---------- 预览 ---------- */
const sampleIdx = ref(0)
const sample = computed(() => pairs.value[sampleIdx.value])
const LETTER: Record<string, string> = { GOLD: 'G', SILVER: 'S', BRONZE: 'B', FIRST_PRIZE: 'P1', SECOND_PRIZE: 'P2', THIRD_PRIZE: 'P3', HONORABLE: 'H', CHAMPION: 'C', FIRST_BLOOD: 'F', GROUP_BEST: 'X', TENACITY: 'T' }
const sampleCode = computed(() => {
  const t = sample.value?.tier || 'GOLD'
  return cfg.code_rule.replaceAll('{赛事}', shortCode.value || cid.value.toUpperCase()).replaceAll('{奖项}', LETTER[t] || 'A').replaceAll('{序号}', '0001')
})
const dateText = computed(() => {
  const d = cfg.sign_date ? new Date(cfg.sign_date + 'T00:00:00') : new Date()
  return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月 ${d.getDate()} 日`
})
const contestName = computed(() => (contest.currentContest as any)?.name || '')
async function openPdfPreview() {
  if (!sample.value) return
  if (cfgDirty.value && !(await saveCfg(true))) return
  try {
    const blob = await api.download(base(`/certificates/preview.pdf?award_id=${encodeURIComponent(sample.value.award_id)}&team_id=${encodeURIComponent(sample.value.team_id)}`))
    window.open(URL.createObjectURL(blob), '_blank')
  } catch (e: any) {
    toast.error(e?.message || '生成预览失败')
  }
}

/* ---------- 设置 ---------- */
const signDateTs = computed({
  get: () => (cfg.sign_date ? new Date(cfg.sign_date + 'T00:00:00').getTime() : null),
  set: (v: number | null) => {
    if (!v) return (cfg.sign_date = '')
    const d = new Date(v)
    cfg.sign_date = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  },
})
const ruleError = computed(() => (cfg.code_rule.includes('{序号}') ? '' : '编号规则必须包含 {序号}'))
async function saveCfg(silent = false) {
  if (ruleError.value) {
    toast.error(ruleError.value)
    return false
  }
  try {
    const r = await api.put<Cfg>(base('/certificates/config'), cfg)
    Object.assign(cfg, r)
    savedCfg.value = JSON.stringify(cfg)
    if (!silent) toast.ok('证书设置已保存')
    return true
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
    return false
  }
}
const bgInput = ref<HTMLInputElement | null>(null)
function pickBg(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!f) return
  if (!/image\/(png|jpeg)/.test(f.type)) return toast.error('底图仅支持 PNG 或 JPG')
  if (f.size > 5 * 1024 * 1024) return toast.error('底图不能超过 5 MB')
  const rd = new FileReader()
  rd.onload = async () => {
    cfg.background_url = String(rd.result)
    await saveCfg(true)
    toast.ok('底图已上传，正文会叠加在底图上')
  }
  rd.readAsDataURL(f)
}
const bgPreview = computed(() => cfg.background_url)

/* ---------- 签发 ---------- */
const pending = computed(() => pairs.value.filter((p) => !p.code))
const issueOpen = ref(false)
const issuing = ref(false)
const pendingByCitation = computed(() => {
  const m: Record<string, number> = {}
  for (const p of pending.value) m[p.citation] = (m[p.citation] || 0) + 1
  return Object.entries(m)
})
async function openIssue() {
  if (cfgDirty.value && !(await saveCfg(true))) return
  issueOpen.value = true
}
async function issue() {
  issuing.value = true
  try {
    const r = await api.post<any>(base('/certificates/issue'))
    issueOpen.value = false
    toast.ok(`已签发 ${r.issued} 份证书${r.skipped ? `，${r.skipped} 份此前已签发` : ''}`)
    await load()
  } catch (e: any) {
    toast.error(e?.message || '签发失败')
  } finally {
    issuing.value = false
  }
}

/* ---------- 列表 ---------- */
const kw = ref('')
const fAward = ref<string[]>([])
const fStatus = ref<string[]>([])
const picked = ref<string[]>([])
type ListRow = { key: string; code: string; citation: string; team_name: string; org_name: string; status: 'pending' | 'valid' | 'revoked'; revoke_reason?: string; replaced_by?: string; verify_count: number }
const rows = computed<ListRow[]>(() => [
  ...pending.value.map((p) => ({ key: `p:${p.award_id}:${p.team_id}`, code: '', citation: p.citation, team_name: p.team_name, org_name: p.org_name, status: 'pending' as const, verify_count: 0 })),
  ...certs.value.map((c) => ({ key: c.code, code: c.code, citation: c.citation, team_name: c.team_name, org_name: c.org_name, status: (c.status === 'revoked' ? 'revoked' : 'valid') as 'valid' | 'revoked', revoke_reason: c.revoke_reason, replaced_by: c.replaced_by, verify_count: c.verify_count })),
])
const shown = computed(() => {
  const k = kw.value.trim().toLowerCase()
  return rows.value.filter((r) =>
    (!k || r.code.toLowerCase().includes(k) || r.team_name.toLowerCase().includes(k) || r.org_name.toLowerCase().includes(k)) &&
    (!fAward.value.length || fAward.value.includes(r.citation)) &&
    (!fStatus.value.length || fStatus.value.includes(r.status)))
})
const { page: pgPage, size: pgSize, paged: pgRows } = usePager(shown, 'certs')
const STATUS: Record<string, [string, string]> = { pending: ['待签发', ''], valid: ['已签发', 'ok'], revoked: ['已作废', 'danger'] }
const filters = computed(() => [
  { name: '奖项', model: fAward, opts: [...new Set(rows.value.map((r) => r.citation))].map((v) => ({ value: v, label: v })) },
  { name: '状态', model: fStatus, opts: Object.entries(STATUS).map(([v, [l]]) => ({ value: v, label: l })) },
])
const chipLabel = (name: string, sel: string[], opts: { value: string; label: string }[]) =>
  sel.length ? `${name}：${sel.length === 1 ? opts.find((o) => o.value === sel[0])?.label || sel[0] : `${sel.length} 项`}` : name
const selectable = computed(() => shown.value.filter((r) => r.status === 'valid'))
const allPicked = computed({
  get: () => selectable.value.length > 0 && selectable.value.every((r) => picked.value.includes(r.code)),
  set: (v: boolean) => (picked.value = v ? selectable.value.map((r) => r.code) : []),
})
function saveBlob(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
async function downloadPdf(code: string) {
  try {
    saveBlob(`${code}.pdf`, await api.download(base(`/certificates/${encodeURIComponent(code)}/pdf`)))
  } catch (e: any) {
    toast.error(e?.message || '下载失败')
  }
}
async function downloadZip(codes?: string[]) {
  try {
    const q = codes?.length ? `?codes=${encodeURIComponent(codes.join(','))}` : ''
    saveBlob(`${cid.value}-证书.zip`, await api.download(base(`/certificates/zip${q}`)))
  } catch (e: any) {
    toast.error(e?.message || '下载失败')
  }
}
function previewPair(r: ListRow) {
  const i = pairs.value.findIndex((p) => `p:${p.award_id}:${p.team_id}` === r.key || p.code === r.code)
  if (i >= 0) {
    sampleIdx.value = i
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
}

/* ---------- 作废 ---------- */
const revokeOpen = ref(false)
const revokeForm = reactive({ code: '', name: '', reason: '', reissue: true })
function openRevoke(r: ListRow) {
  Object.assign(revokeForm, { code: r.code, name: `${r.team_name} · ${r.citation}`, reason: '', reissue: true })
  revokeOpen.value = true
}
async function doRevoke() {
  if (!revokeForm.reason.trim()) return toast.warn('请填写作废原因')
  try {
    const r = await api.post<any>(base(`/certificates/${encodeURIComponent(revokeForm.code)}/revoke`), { reason: revokeForm.reason.trim(), reissue: revokeForm.reissue })
    revokeOpen.value = false
    toast.ok(r.replaced_by ? `已作废，并重新签发 ${r.replaced_by}` : '证书已作废')
    await load()
  } catch (e: any) {
    toast.error(e?.message || '作废失败')
  }
}
const TPLS = [{ v: 'classic', n: '典雅' }, { v: 'modern', n: '简约' }, { v: 'dark', n: '深色' }] as const
</script>

<template>
  <div class="page">
    <PageHeader title="证书" crumb="赛后">
      <template #actions>
        <button type="button" class="btn" :disabled="!stats.issued" @click="downloadZip()"><Download :size="15" />下载全部（ZIP）</button>
        <button v-if="canIssue" type="button" class="btn btn-primary" :disabled="!published || !pending.length" :title="!published ? '评奖结果发布后才能签发' : ''" @click="openIssue"><Award :size="15" />签发证书</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div v-if="!published" class="alert alert-info mb-4">
        <Info :size="16" /><div>评奖结果发布后才能签发证书。<RouterLink to="/console/awards">前往评奖</RouterLink></div>
      </div>

      <div class="mb-4 grid grid-cols-4 gap-4 max-[1100px]:grid-cols-2">
        <div class="card stat"><div class="label">应签发</div><div class="value">{{ stats.expected }}<small>份</small></div><div class="foot">主奖项 {{ stats.kinds.main || 0 }} · 优胜奖 {{ stats.kinds.hm || 0 }} · 特别奖 {{ stats.kinds.special || 0 }}</div></div>
        <div class="card stat"><div class="label">已签发</div><div class="value">{{ stats.issued }}<small>份</small></div><div class="progress mt-2"><i :style="{ width: (stats.expected ? Math.min(100, ((stats.expected - pending.length) / stats.expected) * 100) : 0) + '%' }" /></div></div>
        <div class="card stat"><div class="label">已被核验</div><div class="value">{{ stats.verified }}<small>次</small></div><div class="foot">公众可在门户“证书核验”查询</div></div>
        <div class="card stat"><div class="label">已作废</div><div class="value">{{ stats.revoked }}<small>份</small></div><div class="foot">作废后核验显示“已作废”</div></div>
      </div>

      <div class="grid items-start gap-4 grid-cols-[minmax(0,_1fr)_380px]!">
        <div class="card">
          <div class="card-header">
            <h3>预览</h3>
            <div class="flex items-center gap-2">
              <span v-if="sample" class="text-[13px] text-ink-3">{{ sample.rank ? `第 ${sample.rank} 名 ` : '' }}{{ sample.team_name }} · {{ sample.citation }}</span>
              <button type="button" class="btn btn-sm" :disabled="pairs.length < 2" @click="sampleIdx = (sampleIdx + 1) % pairs.length"><RefreshCw :size="13" />换一个</button>
              <button type="button" class="btn btn-sm" :disabled="!sample" @click="openPdfPreview"><FileText :size="13" />预览 PDF</button>
            </div>
          </div>
          <div class="card-body">
            <div v-if="!sample" class="py-16 text-center text-[13px] text-ink-3">还没有获奖{{ terms.entry }}。评奖结果发布后，这里用真实数据预览证书。</div>
            <div v-else class="cert-stage">
              <div class="cert" :class="[cfg.template, { bg: !!bgPreview }]" :style="bgPreview ? { backgroundImage: `url(${bgPreview})` } : {}">
                <div v-if="cfg.issuer" class="org">{{ cfg.issuer }}</div>
                <h2>荣誉证书</h2>
                <div class="body">
                  <template v-if="isIndividual"><b v-if="sample.org_name">{{ sample.org_name }}</b> <b>{{ sample.team_name }}</b></template>
                  <template v-else>
                    <template v-if="sample.org_name"><b>{{ sample.org_name }}</b> 代表队 </template><b>{{ sample.team_name }}</b>
                    <template v-if="(cfg.show_members && sample.members) || (cfg.show_coach && sample.coach)">（<template v-if="cfg.show_members && sample.members">{{ terms.members }}：<b>{{ sample.members }}</b></template><template v-if="cfg.show_members && sample.members && cfg.show_coach && sample.coach">；</template><template v-if="cfg.show_coach && sample.coach">教练：<b>{{ sample.coach }}</b></template>）</template>
                  </template>
                  在 {{ contestName }} 中<template v-if="cfg.show_rank && sample.rank">获得第 {{ sample.rank }} 名，</template>表现优异，荣获
                </div>
                <div class="award">{{ sample.citation }}</div>
                <div class="foot">
                  <div>证书编号 <span class="mono">{{ sample.code || sampleCode }}</span><br />{{ dateText }}</div>
                  <div v-if="cfg.issuer" class="sign">{{ cfg.issuer }}</div>
                  <div v-if="cfg.show_qr" class="text-center"><div class="qr" /><div class="mt-1">扫码核验</div></div>
                </div>
              </div>
            </div>
            <div class="mt-2 text-xs text-ink-3">网页预览为示意，以“预览 PDF”生成的文件为准。</div>
          </div>
        </div>

        <div class="flex flex-col gap-4">
          <div class="card">
            <div class="card-header">
              <h3>模板</h3>
              <div class="flex gap-1">
                <button v-if="cfg.background_url && canIssue" type="button" class="btn btn-text btn-sm" @click="cfg.background_url = ''">移除底图</button>
                <button v-if="canIssue" type="button" class="btn btn-text btn-sm" @click="bgInput?.click()"><Upload :size="13" />上传底图</button>
                <input ref="bgInput" type="file" accept="image/png,image/jpeg" class="hidden" @change="pickBg" />
              </div>
            </div>
            <div class="card-body">
              <div class="grid grid-cols-3 gap-2.5">
                <button v-for="t in TPLS" :key="t.v" type="button" class="tpl" :class="{ active: cfg.template === t.v }" :disabled="!canIssue" @click="cfg.template = t.v">
                  <div class="thumb" :class="`th-${t.v}`"><i class="l top-[30%]!" /><i class="l top-[50%]! left-[30%]! right-[30%]!" /><i class="l top-[66%]!" /></div>
                  <div class="name">{{ t.n }}</div>
                </button>
              </div>
              <div v-if="cfg.background_url" class="mt-2 text-xs text-ink-3">已使用自定义底图，模板只决定文字配色。</div>
            </div>
          </div>
          <div class="card">
            <div class="card-header"><h3>证书内容</h3></div>
            <div class="card-body flex flex-col gap-3">
              <div class="field"><label>颁发单位</label><input v-model="cfg.issuer" class="input" :disabled="!canIssue" placeholder="如 某省大学生科技竞赛委员会" /></div>
              <div class="field"><label>落款日期</label><NDatePicker v-model:value="signDateTs" type="date" clearable :disabled="!canIssue" placeholder="不填则为签发当天" /></div>
              <div class="field">
                <label>编号规则</label>
                <input v-model="cfg.code_rule" class="input mono" :class="{ 'input-error': ruleError }" :disabled="!canIssue" />
                <span v-if="ruleError" class="text-xs text-danger">{{ ruleError }}</span>
                <span v-else class="hint">可用 {赛事} {奖项} {序号}。示例：{{ sampleCode }}</span>
              </div>
              <div class="field">
                <label>显示内容</label>
                <div class="flex flex-col gap-2">
                  <label v-if="!isIndividual" class="check"><input v-model="cfg.show_members" type="checkbox" :disabled="!canIssue" />{{ terms.members }}姓名</label>
                  <label v-if="!isIndividual" class="check"><input v-model="cfg.show_coach" type="checkbox" :disabled="!canIssue" />教练姓名</label>
                  <label class="check"><input v-model="cfg.show_rank" type="checkbox" :disabled="!canIssue" />排名</label>
                  <label class="check"><input v-model="cfg.show_qr" type="checkbox" :disabled="!canIssue" />核验二维码</label>
                </div>
              </div>
              <div v-if="canIssue" class="flex items-center justify-end gap-2">
                <span v-if="cfgDirty" class="text-xs text-warn">有未保存的修改</span>
                <button type="button" class="btn btn-sm btn-primary" :disabled="!cfgDirty" @click="saveCfg()">保存设置</button>
              </div>
              <div class="text-xs text-ink-3">设置只影响之后签发的证书；已签发的证书内容不变，如需更正请作废后重新签发。</div>
            </div>
          </div>
        </div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h3>证书列表</h3></div>
        <div class="toolbar">
          <NInput class="w-[240px]!" v-model:value="kw" clearable :placeholder="`搜索编号、${terms.entry}或学校`">
            <template #prefix><Search :size="15" class="text-ink-4" /></template>
          </NInput>
          <NPopover v-for="f in filters" :key="f.name" trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
                {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
              </button>
            </template>
            <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
              <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1"><NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" /></div>
            </NCheckboxGroup>
          </NPopover>
          <div class="grow" />
          <button v-if="picked.length" type="button" class="btn btn-sm" @click="downloadZip(picked)"><Download :size="13" />下载所选 {{ picked.length }} 份</button>
        </div>
        <table class="table">
          <thead><tr><th class="cell-check"><input v-model="allPicked" type="checkbox" aria-label="全选" /></th><th>编号</th><th>{{ terms.entry }}</th><th>奖项</th><th>状态</th><th>核验</th><th class="cell-actions">操作</th></tr></thead>
          <tbody>
            <tr v-for="r in pgRows" :key="r.key">
              <td class="cell-check"><input v-if="r.status === 'valid'" v-model="picked" type="checkbox" :value="r.code" /></td>
              <td class="mono">{{ r.code || '签发时生成' }}</td>
              <td><div class="primary-text">{{ r.team_name }}</div><div class="secondary-text">{{ r.org_name || '—' }}</div></td>
              <td>{{ r.citation }}</td>
              <td>
                <span class="status" :class="STATUS[r.status][1]">{{ STATUS[r.status][0] }}</span>
                <div v-if="r.status === 'revoked'" class="secondary-text">{{ r.revoke_reason }}{{ r.replaced_by ? `，已重新签发 ${r.replaced_by}` : '' }}</div>
              </td>
              <td :class="r.status === 'pending' ? 'text-ink-4' : 'num'">{{ r.status === 'pending' ? '—' : `${r.verify_count} 次` }}</td>
              <td class="cell-actions">
                <button v-if="r.status === 'pending'" type="button" class="btn btn-text btn-sm" @click="previewPair(r)">预览</button>
                <template v-else>
                  <button type="button" class="btn btn-text btn-sm" @click="downloadPdf(r.code)"><Download :size="13" />PDF</button>
                  <button v-if="r.status === 'valid' && canIssue" type="button" class="btn btn-text btn-sm text-danger" @click="openRevoke(r)">作废</button>
                </template>
              </td>
            </tr>
            <tr v-if="!shown.length"><td colspan="7" class="py-8 text-center text-[13px] text-ink-3">{{ rows.length ? '没有符合条件的证书' : '评奖发布后，这里列出应签发的证书' }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-if="shown.length > 20" class="flex items-center justify-between border-t border-line px-4 py-3">
        <span class="text-[13px] text-ink-3">共 {{ shown.length }} 条</span>
        <ListPager v-model:page="pgPage" v-model:size="pgSize" :total="shown.length" />
      </div>
    </template>

    <NModal v-model:show="issueOpen">
      <div class="modal-box">
        <div class="modal-head"><div><h3>签发 {{ pending.length }} 份证书？</h3><p>按“{{ TPLS.find((t) => t.v === cfg.template)?.n }}”模板生成 PDF，并开放公众核验。</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="issueOpen = false"><X :size="16" /></button></div>
        <div class="modal-body">
          <dl class="desc-list">
            <template v-for="[c, n] in pendingByCitation" :key="c"><dt>{{ c }}</dt><dd class="num">{{ n }} 份</dd></template>
          </dl>
          <div v-if="stats.issued" class="mt-3 text-[13px] text-ink-3">已签发的 {{ stats.issued }} 份不会重复签发。</div>
          <div class="alert alert-info mt-4"><Info :size="16" /><div>签发后如需修改，需要作废原证书并重新签发，作废记录会保留。</div></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="issueOpen = false">取消</button><button type="button" class="btn btn-primary" :disabled="issuing" @click="issue">{{ issuing ? '签发中…' : '签发' }}</button></div></div>
      </div>
    </NModal>

    <NModal v-model:show="revokeOpen">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>作废证书</h3><p>{{ revokeForm.code }} · {{ revokeForm.name }}</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="revokeOpen = false"><X :size="16" /></button></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label class="req">作废原因</label><textarea v-model="revokeForm.reason" class="textarea" rows="3" :placeholder="`如：${terms.entryName}有误`" /><span class="hint">原因会显示在核验页。</span></div>
          <label class="check"><input v-model="revokeForm.reissue" type="checkbox" />作废后按当前{{ terms.entry }}信息和证书设置重新签发</label>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="revokeOpen = false">取消</button><button type="button" class="btn btn-danger" @click="doRevoke">作废</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.alert { display: flex; align-items: flex-start; gap: 8px; }
.hint { font-size: 12px; color: var(--text-3); }
.check { display: inline-flex; align-items: center; gap: 8px; font-size: 14px; cursor: pointer; }
.cert-stage { background: var(--gray-100); border-radius: var(--radius-lg); padding: 24px; display: grid; place-items: center; }
.cert { position: relative; width: 100%; max-width: 720px; aspect-ratio: 297 / 210; background: #fffdf5; border: 6px double #b48c32; padding: 6% 8% 5%; display: flex; flex-direction: column; align-items: center; text-align: center; color: #1e293b; background-size: cover; background-position: center; }
.cert .org { font-size: 13px; color: var(--text-3); letter-spacing: 0.1em; }
.cert h2 { font-size: 30px; letter-spacing: 0.4em; color: #92400e; margin: 8px 0 14px; font-weight: 700; }
.cert .body { font-size: 14px; line-height: 1.9; max-width: 92%; }
.cert .award { font-size: 28px; font-weight: 700; color: #b91c1c; margin-top: 12px; letter-spacing: 0.2em; }
.cert .foot { margin-top: auto; width: 100%; display: flex; justify-content: space-between; align-items: flex-end; font-size: 11px; color: var(--text-3); text-align: left; gap: 12px; }
.cert .sign { font-size: 13px; color: #1e293b; }
.cert .qr { width: 52px; height: 52px; background: repeating-conic-gradient(var(--gray-800) 0 25%, #fff 0 50%) 0 0 / 10px 10px; border: 2px solid #fff; outline: 1px solid var(--gray-300); }
.cert.modern { border: 0; border-left: 14px solid var(--brand-600); background: #fff; align-items: flex-start; text-align: left; }
.cert.modern h2 { color: var(--brand-600); }
.cert.modern .award { color: var(--brand-600); }
.cert.dark { background: #0f172a; border: 1px solid #e9b949; color: #f1f5f9; }
.cert.dark h2, .cert.dark .award { color: #e9b949; }
.cert.dark .org, .cert.dark .foot { color: #94a3b8; }
.cert.dark .sign { color: #f1f5f9; }
.cert.bg { border: 0; }
.tpl { border: 1px solid var(--border); border-radius: var(--radius-md); padding: 6px; background: var(--bg-surface); cursor: pointer; }
.tpl.active { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; }
.tpl .thumb { position: relative; aspect-ratio: 297 / 210; border-radius: 4px; }
.tpl .thumb .l { position: absolute; left: 20%; right: 20%; height: 3px; border-radius: 2px; background: currentColor; opacity: 0.5; }
.tpl .name { font-size: 12px; margin-top: 4px; text-align: center; }
.th-classic { background: #fffdf5; border: 3px double #b48c32; color: #92400e; }
.th-modern { background: #fff; border-left: 6px solid var(--brand-600); color: var(--brand-600); box-shadow: 0 0 0 1px var(--border) inset; }
.th-dark { background: #0f172a; color: #e9b949; }
</style>
