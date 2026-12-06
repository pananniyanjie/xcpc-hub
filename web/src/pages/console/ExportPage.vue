<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NSelect } from 'naive-ui'
import { Archive, Award, Bell, ClipboardCheck, Download, FileClock, LayoutGrid, Printer, ShieldAlert, Users, Wrench } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useToast } from '@/app/ui/toast'
import { downloadFile } from '@/app/ui/download'
import { useTerms } from '@/app/i18n/useTerms'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 05 §19 数据导出。每项可选 Excel / CSV；带机房字段的记录可按机房筛选。
 * 文件由服务端按当前数据即时生成，每次导出都记入操作日志。
 */
const contest = useContestStore()
const toast = useToast()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

interface Item { key: string; title: string; desc: string; icon: any; rooms: boolean; unit: string }
const { terms, isIndividual } = useTerms()
const ITEMS = computed<Item[]>(() => [
  { key: 'teams', title: `${terms.value.entry}名单`, desc: `${terms.value.entryName}、学校、学院、${isIndividual.value ? '' : '成员、'}教练、参赛方式、机位和评测账号。`, icon: Users, rooms: false, unit: terms.value.unitSuffix },
  { key: 'seats', title: '排座表', desc: `全部机位及对应的${terms.value.entry}、学校和考试机。`, icon: LayoutGrid, rooms: true, unit: '个已排座' },
  { key: 'checkin', title: '签到记录', desc: `线下${terms.value.entry}的签到状态和签到时间。`, icon: ClipboardCheck, rooms: true, unit: `${terms.value.unitSuffix}已签到` },
  { key: 'balloons', title: '气球派送记录', desc: '题目、颜色、一血、状态、重打次数和送达时间。', icon: Award, rooms: true, unit: '条' },
  { key: 'prints', title: '打印记录', desc: '代码打印的文件、页数、状态和各环节时间。', icon: Printer, rooms: true, unit: '条' },
  { key: 'alerts', title: '告警与研判记录', desc: '告警级别、触发次数、研判备注、裁定结果和裁定人。', icon: ShieldAlert, rooms: true, unit: '条' },
  { key: 'tickets', title: '工单记录', desc: '求助类型、内容、处理人、处理结果和响应时间。', icon: Wrench, rooms: true, unit: '条' },
  { key: 'awards', title: '获奖名单', desc: `奖项、等级、获奖${terms.value.entry}和学校。`, icon: Bell, rooms: false, unit: '个奖项' },
  { key: 'audit', title: '操作日志', desc: '全部管理操作：时间、操作人、角色、对象、风险级别和来源 IP。', icon: FileClock, rooms: false, unit: '条' },
])

const counts = ref<Record<string, number>>({})
async function load() {
  if (!cid.value) return
  counts.value = await api.get<Record<string, number>>(base('/export-summary')).catch(() => ({}))
}
watch(cid, load, { immediate: true })

const fmt = reactive<Record<string, string>>(Object.fromEntries(ITEMS.value.map((i) => [i.key, 'xlsx'])))
const rooms = reactive<Record<string, string[]>>(Object.fromEntries(ITEMS.value.map((i) => [i.key, []])))
const roomOptions = computed(() => contest.rooms.map((r) => ({ label: r.name, value: r.id })))
const FORMATS = [{ value: 'xlsx', label: 'Excel' }, { value: 'csv', label: 'CSV' }]

const busy = ref('')
const cname = computed(() => contest.currentContest?.name || cid.value)
async function exportItem(it: Item) {
  busy.value = it.key
  const q = new URLSearchParams({ format: fmt[it.key] })
  if (it.rooms && rooms[it.key].length) q.set('room_ids', rooms[it.key].join(','))
  try {
    await downloadFile(base(`/export/${it.key}?${q}`), `${cname.value}_${it.title}.${fmt[it.key]}`)
    toast.ok(`${it.title}已导出`)
  } catch (e: any) {
    toast.error(e?.message || '导出失败')
  } finally {
    busy.value = ''
  }
}
async function exportArchive() {
  busy.value = 'archive'
  try {
    await downloadFile(base('/export/archive'), `${cname.value}_赛事归档.zip`)
    toast.ok('赛事归档已导出')
  } catch (e: any) {
    toast.error(e?.message || '导出失败')
  } finally {
    busy.value = ''
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="数据导出" crumb="赛后" />

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <div class="card mb-4 archive">
        <div class="card-body flex flex-wrap items-center gap-4">
          <div class="ic-box"><Archive :size="22" /></div>
          <div class="min-w-0 flex-1">
            <h3 class="m-0 text-[15px] font-semibold">完整赛事归档（ZIP）</h3>
            <p class="m-0 mt-1 text-[13px] text-ink-2">下列全部表格（CSV）加评测事件流（CLICS 格式，<span class="num">{{ counts.events ?? 0 }}</span> 个事件）和说明文件，用于赛后存档或上报。</p>
          </div>
          <button type="button" class="btn btn-primary" :disabled="busy === 'archive'" @click="exportArchive">
            <Download :size="14" />{{ busy === 'archive' ? '正在打包…' : '导出归档' }}
          </button>
        </div>
      </div>

      <div class="exp-grid">
        <div v-for="it in ITEMS" :key="it.key" class="card exp">
          <div class="flex items-start gap-3">
            <div class="ic-box sm"><component :is="it.icon" :size="18" /></div>
            <div class="min-w-0 flex-1">
              <h3>{{ it.title }}</h3>
              <div class="text-xs text-ink-3"><span class="num">{{ counts[it.key] ?? 0 }}</span> {{ it.unit }}</div>
            </div>
          </div>
          <p>{{ it.desc }}</p>
          <div class="flex flex-wrap items-center gap-2">
            <Segmented v-model="fmt[it.key]" :options="FORMATS" :aria-label="`${it.title}格式`" />
          </div>
          <NSelect v-if="it.rooms" v-model:value="rooms[it.key]" multiple clearable size="small" :options="roomOptions" placeholder="全部机房" />
          <div class="mt-auto pt-1">
            <button type="button" class="btn btn-sm" :disabled="busy === it.key" @click="exportItem(it)">
              <Download :size="14" />{{ busy === it.key ? '正在生成…' : '导出' }}
            </button>
          </div>
        </div>
      </div>
      <p class="hint mt-3">文件按当前数据即时生成并直接下载；每次导出都会记入操作日志。机房管理员只能导出自己负责机房的记录。</p>
    </template>
  </div>
</template>

<style scoped>
.exp-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 16px; }
.exp { display: flex; flex-direction: column; gap: 10px; padding: 16px; }
.exp h3 { margin: 0; font-size: 15px; font-weight: 600; }
.exp p { margin: 0; font-size: 13px; color: var(--text-2); line-height: 1.55; }
.ic-box { width: 44px; height: 44px; border-radius: 10px; display: grid; place-items: center; background: var(--brand-50); color: var(--brand-600); flex: none; }
.ic-box.sm { width: 36px; height: 36px; border-radius: 8px; }
</style>
