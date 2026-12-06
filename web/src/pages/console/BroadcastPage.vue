<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { NDrawer, NDrawerContent, NModal, NSelect } from 'naive-ui'
import { AlertOctagon, Megaphone, Monitor, Plus } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { formatDateTimeCN } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §5 广播与澄清。发布后考试端立即弹出：普通 / 重要为顶部横幅，紧急为全屏弹窗（阅读 3 秒后才能确认）。
 * 送达 = 考试端已收到；确认 = 选手点击了“知道了 / 我知道了”。统计口径为范围内已排座的队伍。
 */
interface Bcast {
  id: string; level: string; title: string; content: string; created_at: string; type: string; problem_id: string; problem_label: string
  scope: 'all' | 'rooms' | 'teams'; room_ids: string[]; team_ids: string[]; screen: boolean; target_count: number; delivered_count: number; acked_count: number
}
interface Receipt { team_id: string; team_name: string; seat_code: string; room_name: string; status: 'pending' | 'delivered' | 'acked'; delivered_at: string; acked_at: string }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const LEVEL: Record<string, { label: string; cls: string }> = { INFO: { label: '普通', cls: 'tag' }, WARN: { label: '重要', cls: 'tag tag-warn' }, URGENT: { label: '紧急', cls: 'tag tag-danger' } }

const list = ref<Bcast[]>([])
const teams = ref<{ id: string; name: string; seat_code: string; organization_name?: string }[]>([])
const loaded = ref(false)
async function load() {
  if (!cid.value) return
  try {
    list.value = (await api.get<Bcast[]>(base('/broadcasts'))) || []
    loaded.value = true
  } catch (e: any) {
    if (!loaded.value) toast.error(e?.message || '读取广播失败')
  }
}
async function loadTeams() {
  teams.value = cid.value ? ((await api.get<any[]>(base('/teams')).catch(() => [])) || []) : []
}
watch(cid, () => { loaded.value = false; load(); loadTeams() }, { immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => { timer = setInterval(() => { if (!document.hidden) load() }, 5000) })
onBeforeUnmount(() => clearInterval(timer))

const roomName = (id: string) => contest.rooms.find((r) => r.id === id)?.name || id
const teamName = (id: string) => teams.value.find((t) => t.id === id)?.name || id
function scopeText(b: Bcast) {
  if (b.scope === 'all') return '全场'
  if (b.scope === 'rooms') return b.room_ids.map(roomName).join('、')
  const names = b.team_ids.map(teamName)
  return names.length > 2 ? `${names.slice(0, 2).join('、')} 等 ${names.length} ${terms.value.short}` : names.join('、')
}
const timeText = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

/* ---------- 发布 ---------- */
const canAll = computed(() => session.hasPerm('broadcast.send.all'))
const form = reactive({
  open: false, step: 'edit' as 'edit' | 'confirm', busy: false,
  type: 'notice' as 'notice' | 'clarification', level: 'INFO' as 'INFO' | 'WARN' | 'URGENT', scope: 'all' as 'all' | 'rooms' | 'teams',
  rooms: [] as string[], teams: [] as string[], problem: null as string | null, title: '', content: '', screen: false,
})
function openPublish() {
  Object.assign(form, { open: true, step: 'edit', busy: false, type: 'notice', level: 'INFO', scope: canAll.value ? 'all' : 'rooms', rooms: [], teams: [], problem: null, title: '', content: '', screen: false })
}
const roomOptions = computed(() => contest.rooms.map((r) => ({ label: r.name, value: r.id })))
const teamOptions = computed(() => teams.value.filter((t) => t.seat_code).map((t) => ({ label: `${t.seat_code} · ${t.name}${t.organization_name ? `（${t.organization_name}）` : ''}`, value: t.id })))
const problemOptions = computed(() => contest.problems.map((p) => ({ label: `${p.label}${p.name || p.title ? ` · ${p.name || p.title}` : ''}`, value: p.id })))
const problemLabel = computed(() => contest.problems.find((p) => p.id === form.problem)?.label || '')
const titleShown = computed(() => form.title.trim() || (form.type === 'clarification' && problemLabel.value ? `题目 ${problemLabel.value} 澄清` : '赛务通知'))
const titleLen = computed(() => [...form.title.trim()].length)
const targetCount = computed(() => {
  if (form.scope === 'teams') return form.teams.length
  if (form.scope === 'rooms') {
    const ids = new Set(form.rooms)
    return teams.value.filter((t: any) => t.seat_code && ids.has(t.room_id)).length
  }
  return teams.value.filter((t) => t.seat_code).length
})
const formError = computed(() => {
  if (form.type === 'clarification' && !form.problem) return '请选择关联题目'
  if (form.scope === 'rooms' && !form.rooms.length) return '请选择机房'
  if (form.scope === 'teams' && !form.teams.length) return `请选择${terms.value.entry}`
  if (titleLen.value > 30) return '标题不能超过 30 字'
  if (!form.content.trim()) return '请填写内容'
  return ''
})
function next() {
  if (formError.value) return toast.warn(formError.value)
  form.step = 'confirm'
}
async function publish() {
  form.busy = true
  try {
    await api.post(base('/broadcasts'), {
      type: form.type, level: form.level, scope: form.scope, room_ids: form.rooms, team_ids: form.teams,
      problem_id: form.type === 'clarification' ? form.problem : '', title: form.title.trim(), content: form.content.trim(), screen: form.scope === 'all' && form.screen,
    })
    toast.ok('广播已发布')
    form.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '发布失败')
  } finally {
    form.busy = false
  }
}

/* ---------- 回执 ---------- */
const rc = reactive({ open: false, b: null as Bcast | null, items: [] as Receipt[], filter: 'unacked', loading: false })
const RC_FILTERS = [{ value: 'unacked', label: '未确认' }, { value: 'pending', label: '未送达' }, { value: 'all', label: '全部' }]
async function openReceipts(b: Bcast) {
  Object.assign(rc, { open: true, b, items: [], filter: 'unacked', loading: true })
  try {
    const r = await api.get<{ items: Receipt[] }>(base(`/broadcasts/${encodeURIComponent(b.id)}/receipts`))
    rc.items = r.items || []
  } catch (e: any) {
    toast.error(e?.message || '读取回执失败')
  } finally {
    rc.loading = false
  }
}
const rcShown = computed(() => rc.items.filter((x) => (rc.filter === 'all' ? true : rc.filter === 'pending' ? x.status === 'pending' : x.status !== 'acked')))
const RC_STATUS: Record<string, { t: string; cls: string }> = { pending: { t: '未送达', cls: 'status' }, delivered: { t: '已送达', cls: 'status warn' }, acked: { t: '已确认', cls: 'status ok' } }
</script>

<template>
  <div class="page">
    <PageHeader title="广播与澄清" crumb="赛中运行">
      <template #actions>
        <button v-permission="'broadcast.send.room'" type="button" class="btn btn-primary" :disabled="!cid" @click="openPublish"><Plus :size="15" />发布广播</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <div v-else class="card">
      <div class="card-header"><h3>已发布</h3><span class="text-xs text-ink-3">送达、确认每 5 秒刷新；点击一行查看未确认的{{ terms.entry }}</span></div>
      <table class="table">
        <thead><tr><th class="w-[70px]!">级别</th><th>标题</th><th class="w-[200px]!">范围</th><th class="w-[70px]!">时间</th><th class="w-[90px]!">送达</th><th class="w-[90px]!">确认</th></tr></thead>
        <tbody>
          <tr v-for="b in list" :key="b.id" class="cursor-pointer" @click="openReceipts(b)">
            <td><span :class="LEVEL[b.level]?.cls || 'tag'">{{ LEVEL[b.level]?.label || b.level }}</span></td>
            <td>
              <div class="flex items-center gap-1.5">
                <span v-if="b.type === 'clarification'" class="tag tag-info">澄清{{ b.problem_label ? ` · ${b.problem_label}` : '' }}</span>
                <span class="primary-text truncate">{{ b.title }}</span>
                <Monitor v-if="b.screen" :size="13" class="text-ink-3" aria-label="同时显示在赛场大屏" />
              </div>
              <div class="max-w-[520px]! truncate text-xs text-ink-3">{{ b.content }}</div>
            </td>
            <td class="truncate">{{ scopeText(b) }}</td>
            <td class="num text-ink-3" :title="formatDateTimeCN(b.created_at)">{{ timeText(b.created_at) }}</td>
            <td class="num" :class="{ 'text-ink-3': !b.target_count }">{{ b.target_count ? `${b.delivered_count}/${b.target_count}` : '—' }}</td>
            <td class="num" :class="{ 'text-danger': b.target_count && b.acked_count < b.delivered_count }">{{ b.target_count ? `${b.acked_count}/${b.target_count}` : '—' }}</td>
          </tr>
          <tr v-if="loaded && !list.length"><td colspan="6" class="py-10 text-center text-ink-3">本场比赛还没有发布广播</td></tr>
        </tbody>
      </table>
    </div>

    <!-- 发布广播 -->
    <NModal v-model:show="form.open" :mask-closable="!form.busy">
      <div class="modal-box xl">
        <template v-if="form.step === 'edit'">
          <div class="modal-head"><div><h3>发布广播</h3><p>发布后范围内的考试端立即显示，发出后不能撤回。</p></div></div>
          <div class="modal-body pub-grid">
            <div class="form">
              <div class="field"><label>类型</label><Segmented v-model="form.type" :options="[{ value: 'notice', label: '通知' }, { value: 'clarification', label: '题目澄清' }]" aria-label="类型" /></div>
              <div v-if="form.type === 'clarification'" class="field"><label>关联题目</label><NSelect v-model:value="form.problem" :options="problemOptions" placeholder="选择题目" /></div>
              <div class="field">
                <label>级别</label>
                <Segmented v-model="form.level" :options="[{ value: 'INFO', label: '普通' }, { value: 'WARN', label: '重要' }, { value: 'URGENT', label: '紧急' }]" aria-label="级别" />
                <span class="hint">{{ form.level === 'URGENT' ? '全屏弹窗，选手阅读 3 秒后必须点击确认' : form.level === 'WARN' ? '醒目横幅' : '顶部横幅' }}</span>
              </div>
              <div class="field">
                <label>范围</label>
                <div class="scope-cards">
                  <button type="button" class="sc" :class="{ on: form.scope === 'all' }" :disabled="!canAll" :title="canAll ? '' : '需要“全场广播”权限'" @click="form.scope = 'all'"><b>全场</b><small>所有考试机</small></button>
                  <button type="button" class="sc" :class="{ on: form.scope === 'rooms' }" @click="form.scope = 'rooms'"><b>指定机房</b><small>可多选</small></button>
                  <button type="button" class="sc" :class="{ on: form.scope === 'teams' }" @click="form.scope = 'teams'"><b>指定{{ terms.entry }}</b><small>可搜索多选</small></button>
                </div>
                <NSelect v-if="form.scope === 'rooms'" v-model:value="form.rooms" multiple :options="roomOptions" placeholder="选择机房" class="mt-2" />
                <NSelect v-if="form.scope === 'teams'" v-model:value="form.teams" multiple filterable :options="teamOptions" :placeholder="`输入机位、${terms.entryName}或学校搜索（只列出已排座的${terms.entry}）`" class="mt-2" />
                <span class="hint">预计 {{ targetCount }} {{ terms.unitSuffix }}已排座{{ terms.entry }}收到</span>
              </div>
              <div class="field">
                <label>标题 <span class="ml-auto font-normal text-ink-3" :class="{ 'text-danger': titleLen > 30 }">{{ titleLen }}/30</span></label>
                <input v-model="form.title" class="input" :placeholder="form.type === 'clarification' ? `留空则为“题目 ${problemLabel || 'X'} 澄清”` : '留空则为“赛务通知”'" />
              </div>
              <div class="field"><label>内容</label><textarea v-model="form.content" class="textarea" rows="5" placeholder="准确、简洁地说明情况和需要选手做什么" /></div>
              <div class="field">
                <label>同时显示在</label>
                <label class="flex items-center gap-2 font-normal" :class="{ 'opacity-50': form.scope !== 'all' }">
                  <input v-model="form.screen" type="checkbox" :disabled="form.scope !== 'all'" />赛场大屏<span class="text-xs text-ink-3">（仅全场广播；大屏显示 15 秒横幅）</span>
                </label>
              </div>
            </div>
            <div>
              <div class="mb-2 text-xs text-ink-3">考试端显示效果</div>
              <div class="pv-screen">
                <div v-if="form.level !== 'URGENT'" class="pv-bar" :class="{ warn: form.level === 'WARN' }">
                  <div><b>{{ titleShown }}：</b>{{ form.content || '内容' }}</div><span class="pv-btn">知道了</span>
                </div>
                <div class="pv-body"><i /><i /><i /><i /></div>
                <div v-if="form.level === 'URGENT'" class="pv-mask">
                  <div class="pv-modal">
                    <div class="pv-tag">紧急通知</div>
                    <h4>{{ titleShown }}</h4>
                    <p>{{ form.content || '内容' }}</p>
                    <span class="pv-btn danger">请阅读通知（3 秒）</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
          <div class="modal-foot">
            <span v-if="formError" class="text-xs text-ink-3">{{ formError }}</span>
            <div class="right"><button type="button" class="btn" @click="form.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="!!formError" @click="next">下一步</button></div>
          </div>
        </template>
        <template v-else>
          <div class="modal-head">
            <div>
              <h3 class="flex items-center gap-2"><AlertOctagon v-if="form.level === 'URGENT'" :size="18" class="text-danger" /><Megaphone v-else :size="18" />确认发布</h3>
              <p>{{ form.level === 'URGENT' ? '紧急广播会以全屏弹窗打断选手答题，确认内容无误后再发布。' : '发出后不能撤回。' }}</p>
            </div>
          </div>
          <div class="modal-body">
            <dl class="desc-list">
              <dt>类型</dt><dd>{{ form.type === 'clarification' ? `题目澄清 · ${problemLabel}` : '通知' }}</dd>
              <dt>级别</dt><dd><span :class="LEVEL[form.level].cls">{{ LEVEL[form.level].label }}</span></dd>
              <dt>范围</dt><dd>{{ form.scope === 'all' ? '全场' : form.scope === 'rooms' ? form.rooms.map(roomName).join('、') : form.teams.map(teamName).join('、') }}（{{ targetCount }} {{ terms.short }}）</dd>
              <dt>标题</dt><dd>{{ titleShown }}</dd>
              <dt>内容</dt><dd class="whitespace-pre-wrap">{{ form.content }}</dd>
              <dt v-if="form.scope === 'all' && form.screen">大屏</dt><dd v-if="form.scope === 'all' && form.screen">同时显示在赛场大屏</dd>
            </dl>
          </div>
          <div class="modal-foot"><div class="right"><button type="button" class="btn" :disabled="form.busy" @click="form.step = 'edit'">返回修改</button><button type="button" class="btn" :class="form.level === 'URGENT' ? 'btn-danger' : 'btn-primary'" :disabled="form.busy" @click="publish">{{ form.busy ? '发布中…' : '发布广播' }}</button></div></div>
        </template>
      </div>
    </NModal>

    <!-- 回执 -->
    <NDrawer v-model:show="rc.open" width="min(560px, 100vw)" placement="right">
      <NDrawerContent :title="rc.b?.title || '回执'" closable>
        <template v-if="rc.b">
          <div class="mb-3 text-[13px] text-ink-2 whitespace-pre-wrap">{{ rc.b.content }}</div>
          <div class="mb-3 flex flex-wrap gap-4 text-[13px]">
            <span>范围 <b>{{ scopeText(rc.b) }}</b></span>
            <span>送达 <b class="num">{{ rc.b.delivered_count }}/{{ rc.b.target_count }}</b></span>
            <span>确认 <b class="num">{{ rc.b.acked_count }}/{{ rc.b.target_count }}</b></span>
          </div>
          <Segmented v-model="rc.filter" :options="RC_FILTERS" aria-label="筛选" />
          <table class="table table-compact mt-3">
            <thead><tr><th>机位</th><th>{{ terms.entry }}</th><th>状态</th></tr></thead>
            <tbody>
              <tr v-for="x in rcShown" :key="x.team_id">
                <td class="num">{{ x.seat_code }}<div class="text-xs text-ink-3">{{ x.room_name }}</div></td>
                <td>{{ x.team_name }}</td>
                <td><span :class="RC_STATUS[x.status].cls">{{ RC_STATUS[x.status].t }}</span><div v-if="x.acked_at || x.delivered_at" class="text-xs text-ink-3">{{ timeText(x.acked_at || x.delivered_at) }}</div></td>
              </tr>
              <tr v-if="!rc.loading && !rcShown.length"><td colspan="3" class="py-6 text-center text-ink-3">{{ rc.filter === 'all' ? `范围内没有已排座的${terms.entry}` : '没有' + (rc.filter === 'pending' ? '未送达' : '未确认') + '的' + terms.entry }}</td></tr>
            </tbody>
          </table>
          <div class="mt-2 text-xs text-ink-3">未送达通常是考试机离线；上线后会补发（指定{{ terms.entry }}的广播）或需要监考员到场提醒。</div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.modal-box.xl { width: min(960px, calc(100vw - 32px)); }
.pub-grid { display: grid; grid-template-columns: 1fr 320px; gap: 24px; }
@media (max-width: 860px) { .pub-grid { grid-template-columns: 1fr; } }
.field > label { display: flex; align-items: center; }
.scope-cards { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.sc { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 10px 12px; border: 1px solid var(--border); border-radius: 10px; background: var(--bg-surface); cursor: pointer; text-align: left; color: var(--text-1); }
.sc small { color: var(--text-3); font-size: 12px; }
.sc.on { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; background: var(--brand-50); }
.sc:disabled { opacity: 0.45; cursor: not-allowed; }
.pv-screen { position: relative; aspect-ratio: 4 / 3; border-radius: 10px; overflow: hidden; border: 1px solid var(--border); background: var(--gray-25); }
.pv-bar { display: flex; align-items: flex-start; gap: 8px; padding: 8px 10px; font-size: 12px; background: var(--info-bg); color: var(--text-1); border-bottom: 1px solid var(--border); }
.pv-bar.warn { background: var(--warn-bg); }
.pv-bar > div { flex: 1; line-height: 1.5; word-break: break-all; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.pv-btn { flex: none; font-size: 11px; padding: 2px 8px; border-radius: 6px; background: var(--bg-surface); border: 1px solid var(--border); }
.pv-btn.danger { background: var(--danger); color: #fff; border-color: var(--danger); }
.pv-body { padding: 14px; display: flex; flex-direction: column; gap: 10px; }
.pv-body i { display: block; height: 10px; border-radius: 4px; background: var(--gray-100); }
.pv-body i:nth-child(2n) { width: 70%; }
.pv-mask { position: absolute; inset: 0; background: rgba(16, 24, 40, 0.55); display: grid; place-items: center; padding: 16px; }
.pv-modal { width: 100%; background: var(--bg-surface); border-radius: 10px; padding: 14px; display: flex; flex-direction: column; gap: 6px; border-top: 4px solid var(--danger); }
.pv-modal h4 { margin: 0; font-size: 14px; }
.pv-modal p { margin: 0; font-size: 12px; color: var(--text-2); white-space: pre-wrap; word-break: break-all; max-height: 90px; overflow: hidden; }
.pv-modal .pv-btn { align-self: flex-end; }
.pv-tag { font-size: 11px; color: var(--danger); font-weight: 600; }
</style>
