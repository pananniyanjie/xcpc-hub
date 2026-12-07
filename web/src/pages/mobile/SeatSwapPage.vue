<script setup lang="ts">
/**
 * 手机端赛中换座 / 绑定机位：
 *   1. 搜索参赛方（名称、学校、机位号、成员）；
 *   2. 输入或扫描目标机位（桌签码 / 考试机屏幕码）；
 *   3. 确认：目标空闲则换过去，目标已有人则两者互换。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { BrowserMultiFormatReader } from '@zxing/browser'
import { useMessage } from 'naive-ui'
import { ArrowLeftRight, ScanLine, Search, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useTerms } from '@/app/i18n/useTerms'

interface Seat { seat_id: string; room_id: string; room_name: string; seat_code: string; status: string; team_id: string; team_name: string; organization: string; device_status: string }
interface TeamLite { id: string; name: string; org: string; members: string; seat?: Seat }

const contest = useContestStore()
const session = useSessionStore()
const message = useMessage()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)

const seats = ref<Seat[]>([])
const teams = ref<TeamLite[]>([])
async function load() {
  if (!cid.value) return
  const base = `/api/v1/contests/${encodeURIComponent(cid.value)}`
  seats.value = (await api.get<Seat[]>(`${base}/seats`).catch(() => [])) || []
  const bySeatTeam = new Map(seats.value.filter((s) => s.team_id).map((s) => [s.team_id, s]))
  let list: TeamLite[] = seats.value.filter((s) => s.team_id).map((s) => ({ id: s.team_id, name: s.team_name, org: s.organization, members: '', seat: s }))
  if (session.hasPerm('team.view')) {
    const all = await api.get<any>(`${base}/teams`).catch(() => null)
    const arr: any[] = Array.isArray(all) ? all : all?.teams || []
    if (arr.length) list = arr.map((t) => ({ id: t.id, name: t.name, org: t.organization_name || '', members: (t.members || []).join(' '), seat: bySeatTeam.get(t.id) }))
  }
  teams.value = list
}
watch(cid, load, { immediate: true })

/* ---------- 参赛方 ---------- */
const teamQ = ref('')
const team = ref<TeamLite | null>(null)
const teamHits = computed(() => {
  const q = teamQ.value.trim().toLowerCase()
  if (!q || team.value) return []
  return teams.value.filter((t) => [t.name, t.org, t.members, t.seat?.seat_code].join(' ').toLowerCase().includes(q)).slice(0, 8)
})
function pickTeam(t: TeamLite) { team.value = t; teamQ.value = '' }

/* ---------- 目标机位 ---------- */
const roomSel = ref('')
const rooms = computed(() => [...new Map(seats.value.map((s) => [s.room_id, s.room_name])).entries()].map(([id, name]) => ({ id, name })))
const seatQ = ref('')
const seat = ref<Seat | null>(null)
const seatHits = computed(() => {
  const q = seatQ.value.trim().toLowerCase()
  if (!q || seat.value) return []
  return seats.value.filter((s) => (!roomSel.value || s.room_id === roomSel.value) && (s.seat_code.toLowerCase().includes(q) || (s.team_name || '').toLowerCase().includes(q))).slice(0, 8)
})
function pickSeat(s: Seat) { seat.value = s; seatQ.value = '' }

/* ---------- 扫码 ---------- */
const scanning = ref(false)
const videoRef = ref<HTMLVideoElement | null>(null)
let controls: any = null
async function startScan() {
  scanning.value = true
  await new Promise((r) => setTimeout(r, 50))
  try {
    controls = await new BrowserMultiFormatReader().decodeFromVideoDevice(undefined, videoRef.value!, (res) => {
      if (res) onCode(res.getText())
    })
  } catch {
    message.error('无法打开摄像头，请检查权限或手动输入机位号')
    stopScan()
  }
}
function stopScan() { controls?.stop?.(); controls = null; scanning.value = false }
onBeforeUnmount(stopScan)
let busyCode = false
async function onCode(code: string) {
  if (busyCode) return
  busyCode = true
  try {
    const r = await api.post<any>('/api/v1/staff/scan/resolve', { code })
    const type = r?.parsed?.type
    const sid = type === 'SET' ? r.entity?.seat_id : type === 'DEV' ? r.entity?.seat_id : ''
    const hit = seats.value.find((s) => s.seat_id === sid)
    if (type === 'TEM') {
      const t = teams.value.find((x) => x.id === r.parsed.entity_id)
      if (t) { pickTeam(t); navigator.vibrate?.(40); stopScan(); return }
    }
    if (!hit) { message.warning(type === 'DEV' ? '这台考试机还没有绑定机位' : '请扫描机位桌签或考试机屏幕上的二维码'); return }
    pickSeat(hit)
    navigator.vibrate?.(40)
    stopScan()
  } catch (e: any) {
    message.error(e?.message || '二维码无效')
  } finally {
    setTimeout(() => { busyCode = false }, 1200)
  }
}

/* ---------- 确认 ---------- */
const occupant = computed(() => (seat.value?.team_id && seat.value.team_id !== team.value?.id ? seat.value : null))
const plan = computed(() => {
  if (!team.value || !seat.value) return ''
  if (seat.value.team_id === team.value.id) return `“${team.value.name}”已在这个机位`
  if (occupant.value) return team.value.seat ? `互换机位：${team.value.name}（${team.value.seat.seat_code}）⇄ ${occupant.value.team_name}（${seat.value.seat_code}）` : `机位已由“${occupant.value.team_name}”使用；“${team.value.name}”没有机位，不能互换`
  return `把“${team.value.name}”${team.value.seat ? `从 ${team.value.seat.seat_code} ` : ''}换到 ${seat.value.room_name} ${seat.value.seat_code}`
})
const canSubmit = computed(() => !!team.value && !!seat.value && seat.value.team_id !== team.value.id && !(occupant.value && !team.value.seat) && seat.value.status !== 'broken' && seat.value.status !== 'disabled')
const submitting = ref(false)
async function submit() {
  if (!canSubmit.value) return
  submitting.value = true
  try {
    const r = await api.post<{ message: string }>(`/api/v1/contests/${encodeURIComponent(cid.value)}/seats/rebind`, { team_id: team.value!.id, seat_id: seat.value!.seat_id })
    message.success(r.message || '已完成')
    team.value = null
    seat.value = null
    await load()
  } catch (e: any) {
    message.error(e?.message || '操作失败')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div>
    <div class="m-header">
      <h1>换座 / 绑定机位</h1>
      <div class="sub">赛中坐错、机器故障时，把{{ terms.entry }}绑定到新的机位；目标机位有人时两者互换</div>
    </div>
    <div class="m-pad flex flex-col gap-3">
      <div v-if="!session.hasPerm('seat.swap')" class="m-card text-[13px] text-ink-3">你没有换座权限，请联系赛事管理员。</div>
      <template v-else>
        <!-- 参赛方 -->
        <div class="m-card">
          <div class="mb-2 text-[13px] font-medium">1. {{ terms.entry }}</div>
          <div v-if="team" class="picked">
            <div><b>{{ team.name }}</b><div class="text-xs text-ink-3">{{ team.org || '—' }} · {{ team.seat ? `${team.seat.room_name} ${team.seat.seat_code}` : '未排座' }}</div></div>
            <button type="button" class="icon-btn" aria-label="重新选择" @click="team = null"><X :size="16" /></button>
          </div>
          <template v-else>
            <div class="input-icon"><Search :size="15" /><input v-model="teamQ" class="input" :placeholder="`搜索${terms.entryName}、学校、成员或机位号`" /></div>
            <div v-if="teamHits.length" class="hits">
              <button v-for="t in teamHits" :key="t.id" type="button" class="hit" @click="pickTeam(t)">
                <b>{{ t.name }}</b><small>{{ t.org }}{{ t.seat ? ` · ${t.seat.seat_code}` : ' · 未排座' }}</small>
              </button>
            </div>
            <div v-else-if="teamQ.trim()" class="mt-2 text-xs text-ink-3">没有找到</div>
          </template>
        </div>

        <!-- 目标机位 -->
        <div class="m-card">
          <div class="mb-2 flex items-center text-[13px] font-medium">2. 目标机位
            <button v-if="!seat" type="button" class="btn btn-sm ml-auto" @click="scanning ? stopScan() : startScan()"><ScanLine :size="14" />{{ scanning ? '停止扫码' : '扫码' }}</button>
          </div>
          <div v-if="scanning" class="cam"><video ref="videoRef" muted playsinline autoplay /></div>
          <div v-if="seat" class="picked">
            <div><b>{{ seat.room_name }} {{ seat.seat_code }}</b><div class="text-xs text-ink-3">{{ seat.team_id ? `当前：${seat.team_name}` : '空闲' }}{{ seat.status === 'spare' ? ' · 备用机' : seat.status === 'broken' ? ' · 故障' : seat.status === 'disabled' ? ' · 停用' : '' }} · 考试机{{ seat.device_status === 'online' ? '在线' : '离线' }}</div></div>
            <button type="button" class="icon-btn" aria-label="重新选择" @click="seat = null"><X :size="16" /></button>
          </div>
          <template v-else>
            <div class="flex gap-2">
              <select v-model="roomSel" class="input w-[38%]!"><option value="">全部机房</option><option v-for="r in rooms" :key="r.id" :value="r.id">{{ r.name }}</option></select>
              <input v-model="seatQ" class="input flex-1" placeholder="机位号，如 A03" />
            </div>
            <div v-if="seatHits.length" class="hits">
              <button v-for="s in seatHits" :key="s.seat_id" type="button" class="hit" @click="pickSeat(s)">
                <b>{{ s.room_name }} {{ s.seat_code }}</b><small>{{ s.team_id ? s.team_name : s.status === 'spare' ? '备用机 · 空闲' : '空闲' }}</small>
              </button>
            </div>
          </template>
        </div>

        <div v-if="plan" class="m-card text-[13px]" :class="{ 'text-danger': team && seat && !canSubmit && seat.team_id !== team.id }">{{ plan }}</div>
        <button type="button" class="btn btn-primary m-btn" :disabled="!canSubmit || submitting" @click="submit">
          <ArrowLeftRight :size="16" />{{ occupant ? '确认互换' : '确认绑定' }}
        </button>
        <div class="text-xs text-ink-3">确认后考试机自动接管新{{ terms.entry }}，未送达的气球与打印任务随人迁移；操作写入操作日志。</div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.picked { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 10px 12px; border-radius: 10px; background: var(--brand-50); }
.hits { margin-top: 8px; display: flex; flex-direction: column; border: 1px solid var(--border); border-radius: 10px; overflow: hidden; }
.hit { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 10px 12px; background: var(--bg-surface); border: 0; border-bottom: 1px solid var(--border); text-align: left; font-size: 14px; color: var(--text-1); }
.hit:last-child { border-bottom: 0; }
.hit small { font-size: 12px; color: var(--text-3); }
.cam { margin-bottom: 8px; border-radius: 10px; overflow: hidden; background: #000; aspect-ratio: 4 / 3; }
.cam video { width: 100%; height: 100%; object-fit: cover; }
</style>
