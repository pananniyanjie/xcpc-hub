<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Activity, AlertTriangle, Clock, Database, HardDrive, Info, KeyRound, RefreshCw, Server, Wifi } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { formatDateTimeCN, formatDurationHuman } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'

/** 05 §23 系统状态。每 10 秒刷新；出现异常时在顶部列出问题和处理建议。 */
interface Issue { level: 'warn' | 'danger'; area: string; message: string; advice: string }
interface Overview {
  uptime_sec: number; started_at: string; version: string; build: Record<string, string>
  db: { driver: string; target: string; healthy: boolean; ping_ms: number; open: number; in_use: number; max_open: number; wait_count: number; size_bytes: number }
  storage: { data_dir: string; recording_bytes: number; data_bytes: number; disk_total: number; disk_free: number; disk_known: boolean }
  ntp: { synced_server: string; offset_ms: number; stratum: number; last_sync_at: string; listen_udp_addr: string; upstream_online: boolean }
  connections: { devices: number; screens: number; consoles: number }
  runtime: { goroutines: number; mem_bytes: number }
  issues: Issue[]
}

const toast = useToast()
const session = useSessionStore()
const canEditPin = computed(() => session.hasPerm(['distribution.manage', 'policy.edit', 'contest.edit']))
const maintPin = ref('')
const maintDraft = ref('')
const maintEditing = ref(false)
const maintSaving = ref(false)
async function loadMaint() {
  try {
    const r = await api.get<{ maintenance_pin: string }>('/api/v1/system/maintenance-pin')
    maintPin.value = r.maintenance_pin || ''
    maintDraft.value = maintPin.value
  } catch { /* ignore */ }
}
async function saveMaint() {
  const next = maintDraft.value.trim()
  if (next.length < 4 || next.length > 64) return toast.warn('维护密码长度需在 4 到 64 位之间')
  maintSaving.value = true
  try {
    const r = await api.put<{ maintenance_pin: string; delivered_devices: number }>('/api/v1/system/maintenance-pin', { maintenance_pin: next })
    maintPin.value = r.maintenance_pin
    maintEditing.value = false
    toast.ok(`已同步全局维护密码至 ${r.delivered_devices ?? 0} 台在线设备`)
  } catch (e: any) {
    toast.error(e?.message || '修改失败')
  } finally {
    maintSaving.value = false
  }
}

const sys = ref<Overview | null>(null)
const loading = ref(false)
const at = ref(0)
async function load() {
  loading.value = true
  try {
    sys.value = await api.get<Overview>('/api/v1/system/overview')
    at.value = Date.now()
  } catch (e: any) {
    toast.error(e?.message || '读取系统状态失败')
  } finally {
    loading.value = false
  }
}
let timer: number | undefined
onMounted(() => { load(); loadMaint(); timer = window.setInterval(load, 10000) })
onBeforeUnmount(() => window.clearInterval(timer))

function size(n?: number) {
  if (n == null || n < 0) return '—'
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GB`
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`
  return `${Math.round(n / 1024)} KB`
}
const DRIVER: Record<string, string> = { sqlite: 'SQLite（单文件）', mysql: 'MySQL', postgres: 'PostgreSQL', pgx: 'PostgreSQL' }
const issueOf = (area: string) => sys.value?.issues.find((i) => i.area === area)
const tone = (area: string, bad = false) => (bad ? 'danger' : issueOf(area)?.level || 'ok')
const toneText = (t: string) => ({ ok: '正常', warn: '注意', danger: '异常' })[t] || t
const diskUsedPct = computed(() => {
  const s = sys.value?.storage
  if (!s?.disk_known || !s.disk_total) return 0
  return Math.round(((s.disk_total - s.disk_free) * 100) / s.disk_total)
})
const recPct = computed(() => {
  const s = sys.value?.storage
  if (!s?.disk_known || !s.disk_total) return 0
  return Math.max(0.5, (s.recording_bytes * 100) / s.disk_total)
})
</script>

<template>
  <div class="page">
    <PageHeader title="系统状态" crumb="系统">
      <template #title-extra>
        <span v-if="sys" class="status" :class="sys.issues.some((i) => i.level === 'danger') ? 'danger' : sys.issues.length ? 'warn' : 'ok'">
          {{ sys.issues.some((i) => i.level === 'danger') ? '有异常' : sys.issues.length ? `${sys.issues.length} 项需注意` : '运行正常' }}
        </span>
      </template>
      <template #actions>
        <span v-if="at" class="text-xs text-ink-3">每 10 秒自动刷新</span>
        <button type="button" class="btn" :disabled="loading" @click="load"><RefreshCw :size="14" />刷新</button>
      </template>
    </PageHeader>

    <template v-if="sys">
      <div v-for="i in sys.issues" :key="i.area + i.message" class="alert mb-3" :class="i.level === 'danger' ? 'alert-danger' : 'alert-warn'">
        <AlertTriangle :size="16" />
        <div><b>{{ i.message }}</b><div class="mt-0.5 text-[13px]">建议：{{ i.advice }}</div></div>
      </div>

      <div class="sys-grid">
        <!-- 服务 -->
        <div class="card s">
          <div class="s-head"><Server :size="16" /><span>服务</span><span class="status ok ml-auto">运行中</span></div>
          <div class="s-big num">{{ formatDurationHuman(sys.uptime_sec) }}</div>
          <dl class="desc-list">
            <dt>启动时间</dt><dd>{{ formatDateTimeCN(sys.started_at) }}</dd>
            <dt>内存占用</dt><dd class="num">{{ size(sys.runtime.mem_bytes) }}</dd>
            <dt>并发任务</dt><dd class="num">{{ sys.runtime.goroutines }}</dd>
          </dl>
        </div>

        <!-- 数据库 -->
        <div class="card s">
          <div class="s-head"><Database :size="16" /><span>数据库</span><span class="status ml-auto" :class="tone('db', !sys.db.healthy)">{{ sys.db.healthy ? toneText(tone('db')) : '无法连接' }}</span></div>
          <div class="s-big"><span class="num">{{ sys.db.ping_ms.toFixed(1) }}</span><small> ms 延迟</small></div>
          <dl class="desc-list">
            <dt>类型</dt><dd>{{ DRIVER[sys.db.driver] || sys.db.driver }}</dd>
            <dt>大小</dt><dd class="num">{{ size(sys.db.size_bytes) }}</dd>
            <dt>连接</dt><dd class="num">使用中 {{ sys.db.in_use }} / 已打开 {{ sys.db.open }}{{ sys.db.max_open ? ` / 上限 ${sys.db.max_open}` : '' }}</dd>
            <dt>位置</dt><dd class="mono break-all text-xs">{{ sys.db.target || '—' }}</dd>
          </dl>
        </div>

        <!-- 存储 -->
        <div class="card s">
          <div class="s-head"><HardDrive :size="16" /><span>存储空间</span><span class="status ml-auto" :class="tone('disk')">{{ toneText(tone('disk')) }}</span></div>
          <template v-if="sys.storage.disk_known">
            <div class="s-big"><span class="num">{{ size(sys.storage.disk_free) }}</span><small> 可用 / 共 {{ size(sys.storage.disk_total) }}</small></div>
            <div class="disk"><i class="rec" :style="{ width: recPct + '%' }" /><i class="other" :style="{ width: Math.max(0, diskUsedPct - recPct) + '%' }" /></div>
            <div class="mt-1 flex gap-4 text-xs text-ink-3"><span><i class="lg rec" />监考录像</span><span><i class="lg other" />其他占用</span><span class="ml-auto num">已用 {{ diskUsedPct }}%</span></div>
          </template>
          <div v-else class="s-big text-ink-3">无法读取磁盘容量</div>
          <dl class="desc-list mt-2">
            <dt>监考录像</dt><dd class="num">{{ size(sys.storage.recording_bytes) }}</dd>
            <dt>数据目录</dt><dd class="num">{{ size(sys.storage.data_bytes) }}</dd>
            <dt>路径</dt><dd class="mono break-all text-xs">{{ sys.storage.data_dir }}</dd>
          </dl>
        </div>

        <!-- 时钟 -->
        <div class="card s">
          <div class="s-head"><Clock :size="16" /><span>时钟服务</span><span class="status ml-auto" :class="tone('ntp')">{{ toneText(tone('ntp')) }}</span></div>
          <div class="s-big"><span class="num">{{ sys.ntp.offset_ms >= 0 ? '+' : '' }}{{ sys.ntp.offset_ms.toFixed(1) }}</span><small> ms 本机偏差</small></div>
          <dl class="desc-list">
            <dt>授时来源</dt><dd>{{ sys.ntp.upstream_online ? sys.ntp.synced_server : '本机时钟（外部授时不可达）' }}</dd>
            <dt>上次校准</dt><dd>{{ sys.ntp.last_sync_at && !sys.ntp.last_sync_at.startsWith('0001') ? formatDateTimeCN(sys.ntp.last_sync_at) : '—' }}</dd>
            <dt>对客户端授时</dt><dd class="mono">{{ sys.ntp.listen_udp_addr || '—' }}</dd>
          </dl>
        </div>

        <!-- 实时连接 -->
        <div class="card s">
          <div class="s-head"><Wifi :size="16" /><span>实时连接</span></div>
          <div class="s-big num">{{ sys.connections.devices + sys.connections.screens + sys.connections.consoles }}</div>
          <dl class="desc-list">
            <dt>客户端设备</dt><dd class="num">{{ sys.connections.devices }}</dd>
            <dt>大屏</dt><dd class="num">{{ sys.connections.screens }}</dd>
            <dt>控制台页面</dt><dd class="num">{{ sys.connections.consoles }}</dd>
          </dl>
        </div>

        <!-- 版本 -->
        <div class="card s">
          <div class="s-head"><Info :size="16" /><span>版本信息</span></div>
          <div class="s-big num">v{{ sys.version }}</div>
          <dl class="desc-list">
            <dt>程序构建</dt><dd>{{ sys.build.binary_time ? formatDateTimeCN(sys.build.binary_time) : '—' }}</dd>
            <dt>运行环境</dt><dd class="mono text-xs">{{ sys.build.go }} · {{ sys.build.os }}</dd>
            <dt v-if="sys.build.revision">代码版本</dt><dd v-if="sys.build.revision" class="mono text-xs">{{ sys.build.revision.slice(0, 12) }}</dd>
          </dl>
        </div>

        <!-- 全局统一维护密码 (#2) -->
        <div class="card s">
          <div class="s-head"><KeyRound :size="16" /><span>全局统一维护密码</span><span class="status ok ml-auto">全设备同步</span></div>
          <div class="text-xs text-ink-3">统一控制启动器解锁、考试端、气球端、代码打印端及赛场大屏本机设置。</div>
          <div v-if="!maintEditing" class="mt-auto flex items-center gap-2 pt-2">
            <code class="mono rounded bg-gray-100 px-2.5 py-1 text-sm">{{ maintPin ? '已设置（' + maintPin.length + ' 位）' : '默认密码' }}</code>
            <button v-if="canEditPin" type="button" class="btn btn-sm ml-auto" @click="maintDraft = maintPin; maintEditing = true">修改密码</button>
          </div>
          <div v-else class="mt-auto flex items-center gap-2 pt-2">
            <input v-model="maintDraft" class="input mono flex-1" placeholder="输入 4~64 位新密码" @keydown.enter="saveMaint" />
            <button type="button" class="btn btn-sm" @click="maintEditing = false">取消</button>
            <button type="button" class="btn btn-sm btn-primary" :disabled="maintSaving" @click="saveMaint">保存</button>
          </div>
        </div>
      </div>
    </template>
    <div v-else class="card card-body text-center text-ink-3"><Activity :size="16" class="mr-1 inline" />{{ loading ? '正在读取…' : '无法读取系统状态' }}</div>
  </div>
</template>

<style scoped>
.sys-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 16px; }
.s { padding: 16px; display: flex; flex-direction: column; gap: 8px; }
.s-head { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--text-2); font-weight: 500; }
.s-big { font-size: 24px; font-weight: 600; line-height: 1.2; }
.s-big small { font-size: 13px; font-weight: 400; color: var(--text-3); }
.disk { display: flex; height: 8px; border-radius: 4px; background: var(--gray-100); overflow: hidden; }
.disk i { display: block; height: 100%; }
.rec { background: var(--brand-500); }
.other { background: var(--gray-300); }
.lg { display: inline-block; width: 8px; height: 8px; border-radius: 2px; margin-right: 4px; vertical-align: middle; }
</style>
