<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NDatePicker, NDrawer, NDrawerContent, NInput, NPagination, NSelect } from 'naive-ui'
import { Download, RefreshCw } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useToast } from '@/app/ui/toast'
import { downloadCsvAsXlsx } from '@/app/ui/download'
import { formatDateTimeCN } from '@/app/i18n/enums'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §22 操作日志。时间、操作人、角色、操作、对象、结果、来源 IP；按人、对象类型、日期范围筛选；高危操作带红点。
 * “被拒绝”记录来自权限校验：账号尝试了没有权限的写操作。
 */
interface Log { id: string; contest_id: string; actor_username: string; actor_name: string; actor_roles: string; action: string; target_type: string; target_id: string; detail: string; risk_level: string; result: string; ip_addr: string; created_at: string }
interface Resp { items: Log[]; total: number; target_types: string[]; actors: { username: string; name: string }[] }

const contest = useContestStore()
const toast = useToast()

const TYPE_LABEL: Record<string, string> = {
  contest: '赛事', org: '学校', group: '分组', account: '账号', role: '角色', scope: '权限范围', api_token: 'API 令牌', tool_account: '工具账号',
  room: '机房', seating: '排座', device: '设备', device_command: '设备指令', screen: '大屏', screen_group: '屏组', screen_asset: '大屏素材', presentation: '大屏展示',
  alert: '告警', recording: '录像', policy: '监考策略', policy_rule: '监考规则', ticket: '工单', balloon: '气球', print: '打印', broadcast: '广播',
  award: '奖项', certificate: '证书', ceremony: '颁奖', photo: '照片', album: '相册', takedown: '下架', export: '导出', archive: '归档',
  client_release: '客户端版本', api: '接口',
}
const { terms } = useTerms()
const typeLabel = (t: string) => (t === 'team' ? terms.value.entry : TYPE_LABEL[t] || t || '—')

const f = reactive({ actor: null as string | null, type: null as string | null, range: null as [number, number] | null, risk: 'all', result: 'all', q: '' })
const page = ref(1)
const pageSize = ref(50)
const data = ref<Resp>({ items: [], total: 0, target_types: [], actors: [] })
const loading = ref(false)

function ymd(ms: number) {
  const d = new Date(ms)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
function params(extra: Record<string, string> = {}) {
  const q = new URLSearchParams()
  if (contest.currentContestId) q.set('contest_id', contest.currentContestId)
  if (f.actor) q.set('actor', f.actor)
  if (f.type) q.set('target_type', f.type)
  if (f.range) { q.set('from', ymd(f.range[0])); q.set('to', ymd(f.range[1])) }
  if (f.risk !== 'all') q.set('risk', f.risk)
  if (f.result !== 'all') q.set('result', f.result)
  if (f.q.trim()) q.set('q', f.q.trim())
  for (const [k, v] of Object.entries(extra)) q.set(k, v)
  return q.toString()
}
async function load() {
  loading.value = true
  try {
    data.value = await api.get<Resp>(`/api/v1/audit?${params({ limit: String(pageSize.value), offset: String((page.value - 1) * pageSize.value) })}`)
  } catch (e: any) {
    toast.error(e?.message || '读取操作日志失败')
  } finally {
    loading.value = false
  }
}
let t: number | undefined
watch(() => [f.actor, f.type, f.range, f.risk, f.result, contest.currentContestId], () => { page.value = 1; load() }, { immediate: true, deep: true })
watch(() => f.q, () => { window.clearTimeout(t); t = window.setTimeout(() => { page.value = 1; load() }, 300) })
watch([page, pageSize], load)

const actorOptions = computed(() => data.value.actors.map((a) => ({ value: a.username, label: a.name && a.name !== a.username ? `${a.name}（${a.username}）` : a.username })))
const typeOptions = computed(() => data.value.target_types.map((x) => ({ value: x, label: typeLabel(x) })))
const hasFilter = computed(() => !!(f.actor || f.type || f.range || f.risk !== 'all' || f.result !== 'all' || f.q))
function reset() { Object.assign(f, { actor: null, type: null, range: null, risk: 'all', result: 'all', q: '' }) }

const exporting = ref(false)
async function exportCsv() {
  exporting.value = true
  try {
    await downloadCsvAsXlsx(`/api/v1/audit?${params({ format: 'csv' })}`, `操作日志_${ymd(Date.now())}.xlsx`, { sheet: '操作日志' })
  } catch (e: any) {
    toast.error(e?.message || '导出失败')
  } finally {
    exporting.value = false
  }
}

const detail = ref<Log | null>(null)
const showDetail = computed({ get: () => !!detail.value, set: (v) => { if (!v) detail.value = null } })
</script>

<template>
  <div class="page">
    <PageHeader title="操作日志" crumb="系统">
      <template #actions>
        <button type="button" class="btn" :disabled="loading" @click="load"><RefreshCw :size="14" />刷新</button>
        <button type="button" class="btn" :disabled="exporting || !data.total" @click="exportCsv"><Download :size="14" />导出</button>
      </template>
    </PageHeader>

    <div class="card mb-4">
      <div class="card-body flex flex-wrap items-center gap-3">
        <NSelect class="w-[200px]!" v-model:value="f.actor" :options="actorOptions" filterable clearable placeholder="全部操作人" />
        <NSelect class="w-[160px]!" v-model:value="f.type" :options="typeOptions" clearable placeholder="全部对象类型" />
        <NDatePicker class="w-[260px]!" v-model:value="f.range" type="daterange" clearable />
        <Segmented v-model="f.risk" :options="[{ value: 'all', label: '全部' }, { value: 'high', label: '高危' }, { value: 'medium', label: '中' }, { value: 'low', label: '低' }]" aria-label="风险" />
        <Segmented v-model="f.result" :options="[{ value: 'all', label: '全部结果' }, { value: 'ok', label: '成功' }, { value: 'denied', label: '被拒绝' }]" aria-label="结果" />
        <NInput class="w-[220px]!" v-model:value="f.q" clearable placeholder="搜索操作、对象或详情" />
        <button v-if="hasFilter" type="button" class="btn btn-text btn-sm" @click="reset">清除筛选</button>
      </div>
    </div>

    <div class="card">
      <table class="table table-compact">
        <thead><tr><th class="w-[156px]!">时间</th><th>操作人</th><th>角色</th><th>操作</th><th>对象</th><th>结果</th><th>来源 IP</th></tr></thead>
        <tbody>
          <tr v-for="l in data.items" :key="l.id" class="cursor-pointer" @click="detail = l">
            <td class="num text-ink-3">{{ formatDateTimeCN(l.created_at) }}</td>
            <td><div class="primary-text">{{ l.actor_name || l.actor_username }}</div><div v-if="l.actor_name && l.actor_name !== l.actor_username" class="secondary-text mono">{{ l.actor_username }}</div></td>
            <td class="text-ink-2">{{ l.actor_roles || '—' }}</td>
            <td>
              <span class="inline-flex items-center gap-1.5">
                <i v-if="l.risk_level === 'high'" class="risk-dot" title="高危操作" />{{ l.action }}
              </span>
            </td>
            <td><span class="text-ink-3">{{ typeLabel(l.target_type) }}</span> <span class="mono">{{ l.target_id }}</span></td>
            <td><span class="status" :class="l.result === 'denied' ? 'danger' : 'ok'">{{ l.result === 'denied' ? '被拒绝' : '成功' }}</span></td>
            <td class="mono text-ink-3">{{ l.ip_addr || '—' }}</td>
          </tr>
          <tr v-if="!data.items.length"><td colspan="7" class="py-10 text-center text-ink-3">{{ loading ? '加载中…' : hasFilter ? '没有符合条件的记录' : '暂无操作记录' }}</td></tr>
        </tbody>
      </table>
      <div v-if="data.total > pageSize || page > 1" class="flex items-center justify-between border-t border-line px-4 py-3">
        <span class="text-[13px] text-ink-3">共 <span class="num">{{ data.total }}</span> 条</span>
        <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="data.total" :page-sizes="[20, 50, 200]" show-size-picker />
      </div>
    </div>

    <NDrawer v-model:show="showDetail" width="min(520px, 100vw)" placement="right">
      <NDrawerContent title="操作详情" closable>
        <dl v-if="detail" class="desc-list">
          <dt>时间</dt><dd class="num">{{ formatDateTimeCN(detail.created_at) }}</dd>
          <dt>操作人</dt><dd>{{ detail.actor_name }} <span class="mono text-ink-3">{{ detail.actor_username }}</span></dd>
          <dt>角色</dt><dd>{{ detail.actor_roles || '—' }}</dd>
          <dt>操作</dt><dd>{{ detail.action }}</dd>
          <dt>对象</dt><dd>{{ typeLabel(detail.target_type) }} <span class="mono">{{ detail.target_id }}</span></dd>
          <dt>风险</dt><dd><span class="tag" :class="detail.risk_level === 'high' ? 'tag-danger' : detail.risk_level === 'medium' ? 'tag-warn' : ''">{{ { high: '高危', medium: '中', low: '低' }[detail.risk_level] || detail.risk_level }}</span></dd>
          <dt>结果</dt><dd>{{ detail.result === 'denied' ? '被拒绝（没有权限）' : '成功' }}</dd>
          <dt>来源 IP</dt><dd class="mono">{{ detail.ip_addr || '—' }}</dd>
          <dt>详情</dt><dd class="whitespace-pre-wrap break-all">{{ detail.detail || '—' }}</dd>
        </dl>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.risk-dot { width: 7px; height: 7px; border-radius: 50%; background: var(--danger); flex: none; }
</style>
