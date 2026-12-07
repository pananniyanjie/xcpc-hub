<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { NDrawer, NDrawerContent, NModal, NSelect } from 'naive-ui'
import { Download, Eye, EyeOff, History, KeyRound, Monitor, Printer, Rocket, Send, Share2, Upload } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useToast } from '@/app/ui/toast'
import { downloadFile } from '@/app/ui/download'
import { formatDateTimeCN, formatNumber } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §21 客户端分发。发布新版本：上传安装包 → 版本号与更新说明 → 推送范围（全部 / 灰度：指定机房）。
 * “局域网分发”：同机房已经更新的机器会把安装包分享给邻座，减少服务器压力。
 */
interface Release { app_id: string; version: string; notes: string; scope: string; room_ids: string[]; published_by: string; published_at: string; total_size: number; file_count: number }
interface RoomRow { room_id: string; name: string; target: string; total: number; updated: number; online: number; peers: number }
interface App { id: string; name: string; tracks_devices: boolean; latest: Release | null; history: Release[]; rooms: RoomRow[] }
interface Lan { cache_nodes: number; server_downloads: number; lan_downloads: number; lan_ratio: number; server_rate_bps: number }

const contest = useContestStore()
const toast = useToast()
const apps = ref<App[]>([])
const lan = ref<Lan | null>(null)
const loaded = ref(false)
async function load() {
  try {
    const r = await api.get<{ apps: App[]; lan: Lan }>('/api/v1/distribution')
    apps.value = r.apps || []
    lan.value = r.lan
  } catch (e: any) {
    toast.error(e?.message || '读取分发状态失败')
  } finally {
    loaded.value = true
  }
}
let timer: number | undefined
onMounted(() => { load(); loadMaintPin(); timer = window.setInterval(load, 10000) })
onBeforeUnmount(() => window.clearInterval(timer))

const ICONS: Record<string, any> = { 'exam-client': Monitor, 'balloon-client': Send, 'print-client': Printer, launcher: Rocket }
const DESC: Record<string, string> = {
  'exam-client': '安装在全部比赛机和备用机上：机位登记、阶段锁屏、代码打印、求助和监考录像。',
  'balloon-client': '独立气球客户端：实时接收通过记录并播放来单提示音，支持热敏小票打印与现场派送核销。',
  'print-client': '代码打印端：自动接收选手提交的源代码并输出带封面的 A4 打印件。',
  launcher: '装机预装守护程序：显示分片下载进度，自动更新并守护上述客户端，合法退出时同步结束。',
}

/* 全局统一维护密码 (#2, #15) */
const maint = reactive({ pin: '', draft: '', updatedAt: '', show: false, editing: false, saving: false })
async function loadMaintPin() {
  try {
    const r = await api.get<{ maintenance_pin: string; updated_at: string }>('/api/v1/system/maintenance-pin')
    maint.pin = r.maintenance_pin || ''
    maint.draft = maint.pin
    maint.updatedAt = r.updated_at || ''
  } catch {
    // 无权限时保持隐藏
  }
}
async function saveMaintPin() {
  const next = maint.draft.trim()
  if (next.length < 4 || next.length > 64) {
    toast.warn('维护密码长度需在 4 到 64 位之间')
    return
  }
  maint.saving = true
  try {
    const r = await api.put<{ maintenance_pin: string; updated_at: string; delivered_devices: number }>('/api/v1/system/maintenance-pin', { maintenance_pin: next })
    maint.pin = r.maintenance_pin
    maint.draft = r.maintenance_pin
    maint.updatedAt = r.updated_at || ''
    maint.editing = false
    toast.ok(`全局维护密码已更新，已实时同步至 ${r.delivered_devices ?? 0} 台在线设备`)
  } catch (e: any) {
    toast.error(e?.message || '保存维护密码失败')
  } finally {
    maint.saving = false
  }
}
const roomName = (id: string) => contest.rooms.find((r) => r.id === id)?.name || id
function size(n: number) {
  if (!n) return '—'
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GB`
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`
  return `${Math.max(1, Math.round(n / 1024))} KB`
}
function rate(bps: number) {
  if (!bps) return '0'
  if (bps >= 1 << 20) return `${(bps / (1 << 20)).toFixed(1)} MB/s`
  return `${(bps / 1024).toFixed(0)} KB/s`
}
const totals = (a: App) => a.rooms.reduce((s, r) => ({ total: s.total + r.total, updated: s.updated + r.updated }), { total: 0, updated: 0 })
const pct = (r: { total: number; updated: number }) => (r.total ? Math.round((r.updated * 100) / r.total) : 0)

/* 下载预配置安装包 */
const busy = ref('')
async function download(a: App) {
  busy.value = a.id
  const q = new URLSearchParams()
  if (contest.currentContestId) q.set('contest_id', contest.currentContestId)
  try {
    await downloadFile(`/api/v1/downloads/bundle/${a.id}?${q}`, `${a.id}.zip`)
  } catch (e: any) {
    toast.error(e?.message || '下载失败')
  } finally {
    busy.value = ''
  }
}

/* 更新日志 */
const log = reactive({ open: false, app: null as App | null })
async function promote(r: Release) {
  try {
    await api.post(`/api/v1/distribution/${r.app_id}/releases/${encodeURIComponent(r.version)}/promote`, {})
    toast.ok(`${r.version} 已推送到全部机房`)
    await load()
    log.app = apps.value.find((a) => a.id === log.app?.id) || null
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}

/* 发布新版本 */
const pub = reactive({ open: false, step: 1, app: 'exam-client', file: null as File | null, version: '', notes: '', scope: 'all', rooms: [] as string[], busy: false })
const roomOptions = computed(() => contest.rooms.map((r) => ({ label: r.name, value: r.id })))
const pubApp = computed(() => apps.value.find((a) => a.id === pub.app))
function openPublish(appId = 'exam-client') {
  Object.assign(pub, { open: true, step: 1, app: appId, file: null, version: '', notes: '', scope: 'all', rooms: [], busy: false })
}
const versionOk = computed(() => /^[0-9A-Za-z][0-9A-Za-z._+-]{0,31}$/.test(pub.version.trim()))
const canNext = computed(() => !!pub.file && versionOk.value && !!pub.notes.trim() && (pub.scope === 'all' || pub.rooms.length > 0))
async function submitPublish() {
  if (!pub.file) return
  pub.busy = true
  const fd = new FormData()
  fd.append('file', pub.file)
  fd.append('version', pub.version.trim())
  fd.append('notes', pub.notes.trim())
  fd.append('scope', pub.scope)
  fd.append('room_ids', pub.rooms.join(','))
  try {
    await apiRequest(`/api/v1/distribution/${pub.app}/releases`, { method: 'POST', body: fd, timeoutMs: 600000 })
    toast.ok(`${pubApp.value?.name || ''} ${pub.version} 已发布`)
    pub.open = false
    await load()
  } catch (e: any) {
    toast.error(e?.message || '发布失败')
  } finally {
    pub.busy = false
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="客户端分发" crumb="系统">
      <template #actions>
        <button type="button" class="btn btn-primary" @click="openPublish()"><Upload :size="14" />发布新版本</button>
      </template>
    </PageHeader>

    <div class="card mb-4">
      <div class="card-header">
        <h3><KeyRound :size="16" />全局统一维护密码</h3>
        <span v-if="maint.updatedAt" class="ml-auto text-xs text-ink-3">最近更新：{{ formatDateTimeCN(maint.updatedAt) }}</span>
      </div>
      <div class="card-body flex flex-wrap items-center gap-3">
        <p class="hint m-0 flex-1 min-w-[260px]">
          统一控制<strong>启动器解锁、考试端本机设置、气球客户端、代码打印端及赛场大屏</strong>的维护口令。修改后立即推送至全部在线设备，无需逐台重启。
        </p>
        <template v-if="!maint.editing">
          <code class="mono rounded bg-gray-100 px-3 py-1.5 text-sm font-semibold text-ink-1">
            {{ maint.show ? (maint.pin || '—') : '••••••••' }}
          </code>
          <button type="button" class="btn btn-sm" @click="maint.show = !maint.show">
            <EyeOff v-if="maint.show" :size="14" /><Eye v-else :size="14" />{{ maint.show ? '隐藏' : '查看' }}
          </button>
          <button type="button" class="btn btn-sm btn-primary" @click="maint.draft = maint.pin; maint.editing = true">修改密码</button>
        </template>
        <template v-else>
          <input v-model="maint.draft" type="text" class="input mono w-[220px]!" placeholder="输入 4~64 位新维护密码" @keydown.enter="saveMaintPin" />
          <button type="button" class="btn btn-sm" :disabled="maint.saving" @click="maint.editing = false">取消</button>
          <button type="button" class="btn btn-sm btn-primary" :disabled="maint.saving" @click="saveMaintPin">{{ maint.saving ? '正在同步…' : '保存并全网同步' }}</button>
        </template>
      </div>
    </div>

    <div class="app-grid mb-4">
      <div v-for="a in apps" :key="a.id" class="card app">
        <div class="flex items-start gap-3">
          <div class="ic-box"><component :is="ICONS[a.id]" :size="20" /></div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <h3>{{ a.name }}</h3>
              <span v-if="a.latest?.scope === 'rooms'" class="tag tag-warn">灰度中</span>
            </div>
            <div v-if="a.latest" class="text-xs text-ink-3">
              当前版本 <b class="num text-ink-1">{{ a.latest.version }}</b> · {{ formatDateTimeCN(a.latest.published_at) }} · {{ size(a.latest.total_size) }}
            </div>
            <div v-else class="text-xs text-ink-3">尚未发布版本</div>
          </div>
        </div>
        <p>{{ DESC[a.id] }}</p>
        <div v-if="a.latest?.scope === 'rooms'" class="text-xs text-warn-text">仅推送到：{{ a.latest.room_ids.map(roomName).join('、') }}</div>
        <div v-if="a.tracks_devices && a.rooms.length" class="text-[13px]">
          已更新 <b class="num">{{ totals(a).updated }}</b> / <span class="num">{{ totals(a).total }}</span> 台
          <div class="bar mt-1"><i :style="{ width: pct(totals(a)) + '%' }" /></div>
        </div>
        <div class="mt-auto flex flex-wrap gap-2 pt-1">
          <button type="button" class="btn btn-sm" :disabled="busy === a.id" @click="download(a)"><Download :size="14" />下载安装包</button>
          <button type="button" class="btn btn-sm" :disabled="!a.history.length" @click="log.app = a; log.open = true"><History :size="14" />更新日志</button>
          <button type="button" class="btn btn-sm btn-text" @click="openPublish(a.id)">发布新版本</button>
        </div>
      </div>
    </div>

    <div class="card mb-4">
      <div class="card-header"><h3><Share2 :size="16" />局域网分发</h3></div>
      <div class="card-body">
        <p class="hint mb-3">更新时，同一机房里已经下载好的机器会把安装包分享给邻座，大多数机器不必从服务器下载，更新更快，服务器也不会被挤爆。</p>
        <div class="kpis">
          <div><span>可分享的机器</span><b class="num">{{ lan?.cache_nodes ?? 0 }}</b><em>台在线</em></div>
          <div><span>从邻座下载</span><b class="num">{{ formatNumber(lan?.lan_downloads ?? 0) }}</b><em>次 · 占 {{ (lan?.lan_ratio ?? 0).toFixed(0) }}%</em></div>
          <div><span>从服务器下载</span><b class="num">{{ formatNumber(lan?.server_downloads ?? 0) }}</b><em>次</em></div>
          <div><span>服务器当前发送速率</span><b class="num">{{ rate(lan?.server_rate_bps ?? 0) }}</b><em>最近 30 秒</em></div>
        </div>
      </div>
    </div>

    <div v-for="a in apps.filter((x) => x.tracks_devices)" :key="a.id" class="card mb-4">
      <div class="card-header"><h3>{{ a.name }} · 各机房更新情况</h3></div>
      <table class="table table-compact">
        <thead><tr><th>机房</th><th>应安装版本</th><th>已更新</th><th class="w-[30%]!">进度</th><th>在线</th><th>可分享的机器</th></tr></thead>
        <tbody>
          <tr v-for="r in a.rooms" :key="r.room_id">
            <td class="primary-text">{{ r.name }}</td>
            <td class="num">{{ r.target || '—' }}</td>
            <td><span class="num">{{ r.updated }}</span> / <span class="num">{{ r.total }}</span></td>
            <td><div class="bar"><i :class="{ done: pct(r) === 100 }" :style="{ width: pct(r) + '%' }" /></div></td>
            <td class="num">{{ r.online }}</td>
            <td class="num">{{ r.peers }}</td>
          </tr>
          <tr v-if="!a.rooms.length"><td colspan="6" class="py-6 text-center text-ink-3">{{ loaded ? '还没有已登记的设备' : '加载中…' }}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="hint">“已更新”按设备上报的版本号统计；启动器不上报自身版本，因此不显示进度。灰度发布按机房生效，机器所在机房由设备登记信息确定。</p>

    <!-- 更新日志 -->
    <NDrawer v-model:show="log.open" width="min(560px, 100vw)" placement="right">
      <NDrawerContent :title="`${log.app?.name || ''} 更新日志`" closable>
        <div v-for="r in log.app?.history || []" :key="r.version" class="rel">
          <div class="flex items-center gap-2">
            <b class="num">{{ r.version }}</b>
            <span v-if="r.scope === 'rooms'" class="tag tag-warn">灰度</span>
            <span class="ml-auto text-xs text-ink-3">{{ formatDateTimeCN(r.published_at) }}</span>
          </div>
          <div class="text-xs text-ink-3">{{ r.published_by || '—' }} 发布 · {{ size(r.total_size) }} · {{ r.file_count }} 个文件</div>
          <div v-if="r.scope === 'rooms'" class="text-xs text-warn-text">推送到：{{ r.room_ids.map(roomName).join('、') }}</div>
          <p class="notes">{{ r.notes || '（无说明）' }}</p>
          <button v-if="r.scope === 'rooms'" type="button" class="btn btn-sm" @click="promote(r)">推送到全部机房</button>
        </div>
      </NDrawerContent>
    </NDrawer>

    <!-- 发布新版本 -->
    <NModal v-model:show="pub.open" :mask-closable="!pub.busy">
      <div class="modal-box">
        <div class="modal-head"><div><h3>发布新版本</h3><p>{{ pub.step === 1 ? '上传安装包并填写版本信息。' : '确认后，所选范围内的机器会在下次启动或检查更新时自动更新。' }}</p></div></div>
        <div v-if="pub.step === 1" class="modal-body form">
          <div class="field">
            <label>客户端</label>
            <div class="choice">
              <button v-for="a in apps" :key="a.id" type="button" :class="{ on: pub.app === a.id }" @click="pub.app = a.id">
                <component :is="ICONS[a.id]" :size="16" />{{ a.name }}<span v-if="a.latest" class="num text-xs text-ink-3">当前 {{ a.latest.version }}</span>
              </button>
            </div>
          </div>
          <div class="field">
            <label>安装包</label>
            <input type="file" accept=".zip,.exe,.msi" class="input" @change="pub.file = ($event.target as HTMLInputElement).files?.[0] || null" />
            <span class="hint">ZIP（整个程序目录）或单个 EXE / MSI{{ pub.file ? ` · ${size(pub.file.size)}` : '' }}</span>
          </div>
          <div class="field">
            <label>版本号</label>
            <input v-model="pub.version" class="input mono" placeholder="如 2.4.1" />
            <span v-if="pub.version && !versionOk" class="hint text-danger">只能包含字母、数字和 . _ + -</span>
          </div>
          <div class="field">
            <label>更新说明</label>
            <textarea v-model="pub.notes" class="input" rows="4" placeholder="本次更新修复或新增了什么" />
          </div>
          <div class="field">
            <label>推送范围</label>
            <Segmented v-model="pub.scope" :options="[{ value: 'all', label: '全部机房' }, { value: 'rooms', label: '灰度：指定机房' }]" aria-label="推送范围" />
            <NSelect v-if="pub.scope === 'rooms'" v-model:value="pub.rooms" multiple :options="roomOptions" placeholder="选择先更新的机房" class="mt-2" />
            <span v-if="pub.scope === 'rooms'" class="hint">其他机房继续使用当前版本；确认没问题后，在更新日志里点“推送到全部机房”。</span>
          </div>
        </div>
        <div v-else class="modal-body">
          <dl class="desc-list">
            <dt>客户端</dt><dd>{{ pubApp?.name }}</dd>
            <dt>版本</dt><dd class="num">{{ pubApp?.latest?.version || '无' }} → <b>{{ pub.version }}</b></dd>
            <dt>安装包</dt><dd>{{ pub.file?.name }}（{{ size(pub.file?.size || 0) }}）</dd>
            <dt>推送范围</dt><dd>{{ pub.scope === 'all' ? '全部机房' : pub.rooms.map(roomName).join('、') }}</dd>
            <dt>更新说明</dt><dd class="whitespace-pre-wrap">{{ pub.notes }}</dd>
          </dl>
          <div class="alert alert-warn mt-3">比赛进行中请勿发布考试端新版本：机器会在重启后更新。</div>
        </div>
        <div class="modal-foot">
          <button v-if="pub.step === 2" type="button" class="btn btn-text" :disabled="pub.busy" @click="pub.step = 1">上一步</button>
          <div class="right">
            <button type="button" class="btn" :disabled="pub.busy" @click="pub.open = false">取消</button>
            <button v-if="pub.step === 1" type="button" class="btn btn-primary" :disabled="!canNext" @click="pub.step = 2">下一步</button>
            <button v-else type="button" class="btn btn-primary" :disabled="pub.busy" @click="submitPublish"><Upload :size="14" />{{ pub.busy ? '正在上传…' : '确认发布' }}</button>
          </div>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.app-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 16px; }
.app { display: flex; flex-direction: column; gap: 10px; padding: 16px; }
.app h3 { margin: 0; font-size: 15px; font-weight: 600; }
.app p { margin: 0; font-size: 13px; color: var(--text-2); line-height: 1.55; }
.ic-box { width: 40px; height: 40px; border-radius: 10px; display: grid; place-items: center; background: var(--brand-50); color: var(--brand-600); flex: none; }
.bar { height: 6px; border-radius: 3px; background: var(--gray-100); overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--brand-500); border-radius: 3px; }
.bar i.done { background: var(--ok); }
.kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; }
.kpis > div { border: 1px solid var(--border); border-radius: 8px; padding: 12px 14px; display: flex; flex-direction: column; gap: 2px; }
.kpis span { font-size: 12px; color: var(--text-3); }
.kpis b { font-size: 20px; font-weight: 600; }
.kpis em { font-style: normal; font-size: 12px; color: var(--text-3); }
.choice { display: flex; flex-wrap: wrap; gap: 8px; }
.choice button { display: inline-flex; align-items: center; gap: 6px; padding: 8px 12px; border: 1px solid var(--border); border-radius: 8px; background: var(--bg-surface); font-size: 13px; cursor: pointer; }
.choice button.on { border-color: var(--brand-500); background: var(--brand-50); color: var(--brand-700); }
.rel { padding: 12px 0; border-bottom: 1px solid var(--border); display: flex; flex-direction: column; gap: 4px; }
.rel .notes { margin: 4px 0; font-size: 13px; white-space: pre-wrap; color: var(--text-2); }
</style>
