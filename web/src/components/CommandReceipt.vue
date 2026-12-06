<script setup lang="ts">
/** 指令回执抽屉（原型 console-devices.html #receipt）：送达进度、失败/未完成筛选、整体或单台重试。 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { NButton, NDrawer, NDrawerContent } from 'naive-ui'
import { RefreshCw } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { COMMAND_ACTION_LABELS, COMMAND_RECEIPT_LABELS } from '@/app/i18n/enums'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useToast } from '@/app/ui/toast'
import { useSessionStore } from '@/app/stores/session'
import { openFile } from '@/app/ui/download'
import Segmented from '@/components/ui/Segmented.vue'

interface Receipt { client_id: string; seat_code: string; room_id: string; status: string; message: string; updated_at: string; screenshot_url?: string }

const props = defineProps<{ show: boolean; commandId: string }>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()
const toast = useToast()
async function viewShot(url: string) {
  try {
    await openFile(url)
  } catch (e: any) {
    toast.error(e?.message || '无法打开截图')
  }
}
const realtime = useRealtimeStore()
const session = useSessionStore()
// 只读账号（仅 device.view）可以查看回执，但不能重试
const canRetry = computed(() => session.hasPerm(['device.command.basic', 'device.command.danger', 'screen.control']))

const meta = ref<{ action: string; issued_by: string; created_at: string } | null>(null)
const receipts = ref<Receipt[]>([])
const filter = ref<'all' | 'failed' | 'pending'>('all')
const retrying = ref('')
let pollTimer: ReturnType<typeof setInterval> | null = null
let offWs: (() => void) | null = null

const DONE = new Set(['EXECUTED', 'SKIPPED'])
const stats = computed(() => {
  const r = receipts.value
  const n = (s: string) => r.filter((x) => x.status === s).length
  // “已送达”= 客户端确认收到（含已执行）；“已发出”只表示服务器写入了连接，不计入送达
  const delivered = r.filter((x) => ['DELIVERED', 'EXECUTED'].includes(x.status)).length
  return { total: r.length, delivered, executed: n('EXECUTED'), sent: n('SENT'), failed: n('FAILED'), waiting: n('WAITING_ONLINE'), pct: r.length ? (n('EXECUTED') / r.length) * 100 : 0 }
})
const shown = computed(() => {
  const list = receipts.value.filter((r) =>
    filter.value === 'failed' ? r.status === 'FAILED' : filter.value === 'pending' ? !DONE.has(r.status) : true,
  )
  return [...list].sort((a, b) => Number(b.status === 'FAILED') - Number(a.status === 'FAILED'))
})
const tone = (s: string) =>
  s === 'EXECUTED' ? 'ok' : s === 'FAILED' ? 'danger' : s === 'SENT' || s === 'DELIVERED' ? 'info' : s === 'WAITING_ONLINE' ? '' : 'info'
const clock = (iso?: string) => (iso ? new Date(iso).toLocaleTimeString('zh-CN', { hour12: false }) : '')

async function load() {
  if (!props.commandId) return
  try {
    const res = await api.get<any>(`/api/v1/devices/commands/${encodeURIComponent(props.commandId)}/receipts`)
    meta.value = { action: res.action, issued_by: res.issued_by, created_at: res.created_at }
    receipts.value = res.receipts || []
  } catch {
    /* 轮询中的瞬时错误忽略 */
  }
}
async function retry(clientId = '') {
  retrying.value = clientId || '*'
  try {
    const res = await api.post<{ retried_targets: number }>(
      `/api/v1/devices/commands/${encodeURIComponent(props.commandId)}/retry`,
      clientId ? { client_id: clientId } : {},
    )
    if (res.retried_targets > 0) toast.ok(`已重新下发 ${res.retried_targets} 台`)
    else toast.info('没有需要重试的设备')
    await load()
  } catch (err: any) {
    toast.error(err?.message || '重试失败')
  } finally {
    retrying.value = ''
  }
}

watch(
  () => [props.show, props.commandId] as const,
  ([open, id]) => {
    if (pollTimer) clearInterval(pollTimer)
    pollTimer = null
    offWs?.()
    offWs = null
    if (open && id) {
      filter.value = 'all'
      load()
      pollTimer = setInterval(load, 3000)
      offWs = realtime.on('command-receipt', (p: any) => { if (!p || !p.command_id || p.command_id === id) load() })
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  offWs?.()
})
</script>

<template>
  <NDrawer :show="show" width="min(520px, 100vw)" placement="right" @update:show="(v: boolean) => emit('update:show', v)">
    <NDrawerContent closable body-content-style="padding: 0" :native-scrollbar="false">
      <template #header>
        <div>
          <div class="text-[15px] font-semibold">指令回执</div>
          <div v-if="meta" class="mt-0.5 text-xs font-normal text-ink-3">
            {{ COMMAND_ACTION_LABELS[meta.action] || '设备指令' }} · {{ clock(meta.created_at) }} · {{ meta.issued_by }}
          </div>
        </div>
      </template>
      <div class="border-b border-line px-5 py-4">
        <div class="mb-2 flex items-center justify-between">
          <span>已送达 <b class="num">{{ stats.delivered }}</b> / {{ stats.total }}</span>
          <span class="text-[13px] text-ink-3">已执行 {{ stats.executed }} · 已发出未确认 {{ stats.sent }} · 失败 {{ stats.failed }} · 等待上线 {{ stats.waiting }}</span>
        </div>
        <div class="progress" :class="stats.failed ? 'warn' : 'ok'"><i :style="{ width: `${stats.pct}%` }" /></div>
        <div class="mt-3 flex items-center gap-2">
          <NButton v-if="canRetry" size="small" :disabled="!stats.failed" :loading="retrying === '*'" @click="retry()">
            <template #icon><RefreshCw :size="14" /></template>重试失败项
          </NButton>
          <Segmented
            v-model="filter"
            class="ml-auto"
            :options="[{ value: 'all', label: '全部' }, { value: 'failed', label: `失败 ${stats.failed || ''}`.trim() }, { value: 'pending', label: '未完成' }]"
          />
        </div>
      </div>
      <div v-for="r in shown" :key="r.client_id" class="flex items-center gap-3 border-b border-gray-100 px-5 py-2.5">
        <div class="min-w-0 flex-1">
          <b class="num">{{ r.seat_code || r.client_id }}</b>
          <small class="block truncate text-xs text-ink-3">{{ r.message || '—' }}<template v-if="r.updated_at"> · {{ clock(r.updated_at) }}</template></small>
        </div>
        <NButton v-if="r.screenshot_url" size="tiny" @click="viewShot(r.screenshot_url)">查看截图</NButton>
        <span class="status" :class="tone(r.status)">{{ COMMAND_RECEIPT_LABELS[r.status] || '状态未知' }}</span>
        <NButton v-if="canRetry && r.status === 'FAILED'" size="tiny" :loading="retrying === r.client_id" @click="retry(r.client_id)">重试</NButton>
      </div>
      <div v-if="!shown.length" class="py-10 text-center text-[13px] text-ink-3">
        {{ receipts.length ? '没有符合条件的回执' : '暂无设备回执' }}
      </div>
    </NDrawerContent>
  </NDrawer>
</template>
