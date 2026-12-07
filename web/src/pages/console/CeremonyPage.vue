<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { NModal, NSelect, NSwitch } from 'naive-ui'
import { Award, Camera, ChevronLeft, ChevronRight, ExternalLink, Info, ListOrdered, Lock, Map as MapIcon, Megaphone, Plus, Rewind, SkipForward, Timer, Trophy, X } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { SCREEN_SCENE_LABELS, VISUAL_MODE_LABELS } from '@/app/i18n/enums'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'

/**
 * 原型 console-ceremony.html：大屏没有按钮，场景、滚榜、颁奖、特效都在这里播控。
 * 滚榜按封榜后的提交逐题揭晓（服务端按数据生成步骤，这里只前进 / 回退）；颁奖按“特别奖 → 优胜 → 铜 → 银 → 金 → 冠军”分批。
 * 大屏每 2 秒轮询一次，操作后 1–2 秒内生效。
 */
interface Screen { id: string; name: string; screen_type: string; current_scene: string; online: boolean; resolution: string; last_seen_at: string }
interface QueueItem { team_id: string; name: string; org: string; pos: number; reveals: number }
interface Resolver {
  step: number; total: number; finished: boolean; has_freeze: boolean; pending_cells: number; team_count: number
  current?: { pos: number; rank: number; team_id: string; name: string; org: string; awards?: string[]; kind: string; problem?: string }
  last?: { kind: string; team_id: string; name: string; awards?: string[]; problem?: string; solved?: boolean }
  queue: QueueItem[]; zones: { tier: string; label: string; step: number; rank: number }[]
}
interface Batch { award_id: string; citation: string; tier: string; part: number; parts: number; teams: { team_id: string; name: string; org: string; rank: number; photo_url: string; seat_code: string }[] }

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()
const { terms } = useTerms()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`

const screens = ref<Screen[]>([])
const selected = ref<string[]>([])
const rs = ref<Resolver | null>(null)
const batches = ref<Batch[]>([])
const batch = ref(0)
const batchSize = ref(6)
const published = ref(false)
const effects = reactive<Record<string, boolean>>({ particles: true, first_blood: true, flip_num: true, medal_sweep: true })
const visual = ref('BADGE_AND_PHOTO')
const photos = ref<{ need: number; done: number; missing: { team_id: string; name: string; seat_code: string }[] }>({ need: 0, done: 0, missing: [] })
const message = ref<{ title: string; content: string; until: string } | null>(null)
let firstLoad = true

async function loadScreens() {
  const list = await api.get<Screen[]>(base('/screens')).catch(() => [] as Screen[])
  screens.value = list || []
  if (firstLoad) selected.value = screens.value.filter((s) => s.screen_type !== 'command').map((s) => s.id)
  else selected.value = selected.value.filter((id) => screens.value.some((s) => s.id === id))
}
async function loadState() {
  const st = await api.get<any>(base('/ceremony/state'))
  rs.value = st.resolver
  batches.value = st.batches || []
  batch.value = st.batch
  batchSize.value = st.batch_size
  published.value = st.published
  Object.assign(effects, { particles: true, first_blood: true, flip_num: true, medal_sweep: true }, st.effects || {})
  visual.value = st.visual_mode
  photos.value = st.photos
  message.value = st.message && new Date(st.message.until).getTime() > Date.now() ? st.message : null
}
async function load() {
  if (!cid.value) return
  try {
    await Promise.all([loadScreens(), loadState()])
    firstLoad = false
  } catch (e: any) {
    toast.error(e?.message || '读取播控状态失败')
  }
}
watch(cid, () => { firstLoad = true; load() }, { immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => { if (!document.hidden) load() }, 5000)
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => { clearInterval(timer); stopAuto(); window.removeEventListener('keydown', onKey) })

/* ---------- 大屏与场景 ---------- */
const venueScreens = computed(() => screens.value.filter((s) => s.screen_type !== 'command'))
const selScreens = computed(() => screens.value.filter((s) => selected.value.includes(s.id)))
function toggleScreen(s: Screen) {
  if (s.screen_type === 'command') return
  const i = selected.value.indexOf(s.id)
  if (i >= 0) selected.value.splice(i, 1)
  else selected.value.push(s.id)
}
const SCENES = [
  { k: 'seat_map', t: '寻座地图', d: '入场时', icon: MapIcon },
  { k: 'countdown', t: '开赛倒计时', d: '检录后', icon: Timer },
  { k: 'scoreboard', t: '实时榜单', d: '比赛中', icon: ListOrdered },
  { k: 'balloon_map', t: '机位气球图', d: '比赛中', icon: MapIcon },
  { k: 'frozen', t: '封榜', d: '最后阶段', icon: Lock },
  { k: 'broadcast', t: '广播插播', d: '叠加在当前画面', icon: Megaphone },
  { k: 'resolver', t: '滚榜', d: '赛后', icon: Trophy },
  { k: 'ceremony', t: '颁奖', d: '闭幕式', icon: Award },
]
// 选中的大屏里有场馆大屏（公开）时，奖项发布前不能进入滚榜 / 颁奖（16 §5，服务端同样拦截）
const publicSelected = computed(() => selScreens.value.some((s) => s.screen_type !== 'command'))
const activeScene = computed(() => {
  const set = new Set(selScreens.value.map((s) => s.current_scene))
  return set.size === 1 ? [...set][0] : ''
})
async function pushScene(scene: string) {
  if (scene === 'broadcast') {
    Object.assign(msg, { open: true, title: '', content: '', seconds: '60' })
    return
  }
  if (!selScreens.value.length) return toast.warn('请先在上方选择要切换的大屏')
  try {
    await Promise.all(selScreens.value.map((s) => api.put(`/api/v1/screens/${encodeURIComponent(s.id)}/scene`, { contest_id: cid.value, scene })))
    toast.ok(`已将 ${selScreens.value.length} 块大屏切换到“${SCREEN_SCENE_LABELS[scene] || scene}”`)
    await loadScreens()
  } catch (e: any) {
    toast.error(e?.message || '切换失败')
  }
}
function sceneLabel(s: Screen) {
  if (s.screen_type === 'command') return '三域轮播'
  if (s.current_scene === 'resolver' && rs.value) return rs.value.finished ? '滚榜完成' : rs.value.current ? `第 ${rs.value.current.rank} 名` : '滚榜'
  return SCREEN_SCENE_LABELS[s.current_scene] || s.current_scene
}
function previewScreen() {
  window.open(`/screen/venue?preview=1&contest_id=${encodeURIComponent(cid.value)}`, '_blank', 'noopener')
}
const unpair = reactive({ open: false, s: null as Screen | null })
async function doUnpair() {
  if (!unpair.s) return
  try {
    await api.del(`/api/v1/screens/${encodeURIComponent(unpair.s.id)}`)
    toast.ok('已解除配对，该大屏会回到配对画面')
    unpair.open = false
    await loadScreens()
  } catch (e: any) {
    toast.error(e?.message || '解除失败')
  }
}

/* ---------- 绑定大屏 ---------- */
const pair = reactive({ open: false, digits: ['', '', '', '', '', ''], name: '', busy: false })
const digitEls = ref<HTMLInputElement[]>([])
function openPair() {
  Object.assign(pair, { open: true, digits: ['', '', '', '', '', ''], name: '', busy: false })
  setTimeout(() => digitEls.value[0]?.focus(), 60)
}
function onDigit(i: number, ev: Event) {
  const el = ev.target as HTMLInputElement
  const v = el.value.replace(/\D/g, '')
  if (v.length > 1) {
    // 粘贴整串
    v.slice(0, 6 - i).split('').forEach((ch, k) => { pair.digits[i + k] = ch })
    digitEls.value[Math.min(5, i + v.length)]?.focus()
    return
  }
  pair.digits[i] = v
  if (v && i < 5) digitEls.value[i + 1]?.focus()
}
function onDigitKey(i: number, ev: KeyboardEvent) {
  if (ev.key === 'Backspace' && !pair.digits[i] && i > 0) digitEls.value[i - 1]?.focus()
}
const pairCode = computed(() => pair.digits.join(''))
async function doPair() {
  if (pairCode.value.length !== 6) return toast.warn('请输入大屏上显示的 6 位配对码')
  pair.busy = true
  try {
    await api.post('/api/v1/screens/pair', { pair_code: pairCode.value, contest_id: cid.value, name: pair.name.trim() || '赛场大屏' })
    toast.ok('已绑定大屏')
    pair.open = false
    firstLoad = true
    await load()
  } catch (e: any) {
    toast.error(e?.message || '配对失败')
  } finally {
    pair.busy = false
  }
}

/* ---------- 滚榜 ---------- */
const busy = ref(false)
async function resolver(action: string, step?: number) {
  if (busy.value) return
  busy.value = true
  try {
    const res = await api.post<Resolver>(base('/ceremony/resolver'), { action, step })
    rs.value = res
    if (action === 'next' && res.last?.kind === 'settle' && res.last.awards?.length && auto.value !== 'off') {
      stopAuto()
      toast.info(`已暂停自动播放：${res.last.name} 获得 ${res.last.awards.join('、')}`)
    }
    if (res.finished) stopAuto()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
    stopAuto()
  } finally {
    busy.value = false
  }
}
const rsStatus = computed(() => !rs.value ? ['—', 'tag-idle'] : rs.value.finished ? ['已完成', 'tag-ok'] : rs.value.step > 0 ? ['进行中', 'tag-info'] : ['未开始', 'tag-idle'])
const rsPct = computed(() => (rs.value?.total ? (rs.value.step / rs.value.total) * 100 : 0))
const nextZone = computed(() => rs.value?.zones.find((z) => z.step > (rs.value?.step || 0)))
const ZONE_NAME: Record<string, string> = { hm: '优胜奖', t3: '铜牌', t2: '银牌', t1: '金牌' }
const AUTO_OPTS = [{ value: 'off', label: '关闭' }, { value: 'slow', label: '慢' }, { value: 'mid', label: '中' }, { value: 'fast', label: '快' }]
const AUTO_MS: Record<string, number> = { slow: 6000, mid: 3500, fast: 1500 }
const auto = ref('off')
let autoTimer: ReturnType<typeof setInterval> | undefined
function stopAuto() {
  clearInterval(autoTimer)
  autoTimer = undefined
  auto.value = 'off'
}
watch(auto, (v) => {
  clearInterval(autoTimer)
  if (v === 'off') return
  if (rs.value?.finished) { auto.value = 'off'; return }
  autoTimer = setInterval(() => resolver('next'), AUTO_MS[v])
})
const confirm = reactive({ open: false, kind: '' as '' | 'reset' | 'finish' })
function onKey(ev: KeyboardEvent) {
  if (ev.code !== 'Space') return
  const t = ev.target as HTMLElement
  if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable || t.tagName === 'BUTTON')) return
  if (pair.open || msg.open || confirm.open || unpair.open) return
  if (!rs.value || rs.value.finished) return
  ev.preventDefault()
  resolver('next')
}

/* ---------- 颁奖 ---------- */
const curBatch = computed(() => batches.value[batch.value])
const awStatus = computed(() => !published.value ? ['未发布', 'tag-idle'] : batch.value > 0 ? ['进行中', 'tag-info'] : ['未开始', 'tag-idle'])
async function awards(action: string, extra: Record<string, number> = {}) {
  try {
    const res = await api.post<any>(base('/ceremony/awards'), { action, ...extra })
    batch.value = res.batch
    batchSize.value = res.batch_size
    if (action === 'size') await loadState()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
const SIZE_OPTS = computed(() => [1, 2, 3, 4, 5, 6, 8, 10, 12].map((n) => ({ value: n, label: `每批 ${n} ${terms.value.short}` })))
const VISUAL_OPTS = Object.entries(VISUAL_MODE_LABELS).map(([value, label]) => ({ value, label }))
async function setVisual(v: string) {
  const old = visual.value
  visual.value = v
  try {
    await api.put(base('/visual-mode'), { resolver_visual_mode: v })
    toast.ok(`颁奖卡片改为“${VISUAL_MODE_LABELS[v]}”`)
  } catch (e: any) {
    visual.value = old
    toast.error(e?.message || '保存失败')
  }
}
async function notifyPhoto() {
  try {
    await api.post(base('/media/requests'), { team_ids: photos.value.missing.map((m) => m.team_id), reason: `颁奖${terms.value.entry}缺少照片` })
    toast.ok(`已通知摄影组补拍 ${photos.value.missing.length} ${terms.value.short}`)
  } catch (e: any) {
    toast.error(e?.message || '通知失败')
  }
}

/* ---------- 特效 ---------- */
const FX = computed(() => [
  { k: 'particles', t: '粒子背景', d: '性能较弱的大屏建议关闭' },
  { k: 'first_blood', t: '一血特效', d: '首个通过时全屏光带' },
  { k: 'flip_num', t: '数字翻牌', d: '通过数变化时翻动并闪烁该行' },
  { k: 'medal_sweep', t: '奖牌扫光', d: `滚榜定格到金银铜${terms.value.entry}时` },
])
async function setFx(k: string, v: boolean) {
  effects[k] = v
  try {
    await api.put(base('/ceremony/effects'), { [k]: v })
  } catch (e: any) {
    effects[k] = !v
    toast.error(e?.message || '保存失败')
  }
}

/* ---------- 插播 ---------- */
const msg = reactive({ open: false, title: '', content: '', seconds: '60' })
const MSG_SECS = [{ value: '30', label: '30 秒' }, { value: '60', label: '1 分钟' }, { value: '300', label: '5 分钟' }, { value: '1800', label: '30 分钟' }]
async function sendMessage(clear = false) {
  if (!clear && !msg.content.trim()) return toast.warn('请填写插播内容')
  try {
    await api.post(base('/ceremony/message'), clear ? { content: '' } : { title: msg.title.trim(), content: msg.content.trim(), seconds: Number(msg.seconds) })
    toast.ok(clear ? '已撤下插播' : '已插播到全部大屏')
    msg.open = false
    await loadState()
  } catch (e: any) {
    toast.error(e?.message || '插播失败')
  }
}
const canPhoto = computed(() => session.hasPerm('photo.review'))
</script>

<template>
  <div class="page">
    <PageHeader title="滚榜与颁奖" crumb="赛后">
      <template #actions>
        <button type="button" class="btn" @click="openPair"><Plus :size="15" />绑定大屏</button>
        <button type="button" class="btn" :disabled="!cid" @click="previewScreen"><ExternalLink :size="15" />预览大屏</button>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <template v-else>
      <!-- 大屏 -->
      <div class="card mb-4">
        <div class="card-header"><h3>大屏</h3><span class="text-[13px] text-ink-3">选中的大屏会接收下方的场景切换；已加入屏组的大屏只接受滚榜 / 颁奖，其余画面按<RouterLink to="/console/screens" class="text-brand-600 hover:underline">大屏播控</RouterLink>的节目单播放</span></div>
        <div class="card-body">
          <div v-if="!screens.length" class="py-8 text-center text-[13px] text-ink-3">
            还没有绑定大屏。在大屏电脑上打开 <span class="mono">/screen/venue?pair=1</span>，再点击“绑定大屏”输入屏幕上的配对码。
          </div>
          <div class="screens">
            <div v-for="s in screens" :key="s.id" class="screen-card" :class="{ active: selected.includes(s.id), cmd: s.screen_type === 'command' }" role="checkbox" :aria-checked="selected.includes(s.id)" tabindex="0" @click="toggleScreen(s)" @keydown.space.prevent="toggleScreen(s)">
              <input v-if="s.screen_type !== 'command'" class="sel" type="checkbox" :checked="selected.includes(s.id)" tabindex="-1" aria-hidden="true" />
              <div class="mini" :class="{ off: !s.online }"><div class="lbl"><b>{{ sceneLabel(s) }}</b>{{ s.screen_type === 'command' ? '指挥大屏' : s.online ? '正在显示' : '离线' }}</div></div>
              <div class="mt-3 flex items-center justify-between gap-2">
                <div class="min-w-0">
                  <div class="truncate font-medium">{{ s.name }}</div>
                  <div class="truncate text-xs text-ink-3">{{ s.screen_type === 'command' ? '指挥大屏 · 不接收场景切换' : '赛场大屏' }}<template v-if="s.resolution"> · {{ s.resolution }}</template></div>
                </div>
                <div class="flex shrink-0 items-center gap-1">
                  <span class="status" :class="s.online ? 'ok' : 'idle'">{{ s.online ? '在线' : '离线' }}</span>
                  <button type="button" class="icon-btn" :aria-label="`解除 ${s.name} 的配对`" title="解除配对" @click.stop="unpair.s = s; unpair.open = true"><X :size="14" /></button>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 场景 -->
      <div class="card mb-4">
        <div class="card-header">
          <h3>场景</h3>
          <span class="text-[13px] text-ink-3">{{ selScreens.length ? `点击即推送到已选的 ${selScreens.length} 块大屏` : venueScreens.length ? '请先选择大屏' : '绑定大屏后可切换场景' }}</span>
        </div>
        <div class="card-body">
          <div class="scenes">
            <button v-for="sc in SCENES" :key="sc.k" type="button" class="scene" :class="{ on: activeScene === sc.k }" :disabled="(sc.k !== 'broadcast' && !selScreens.length) || (!published && publicSelected && (sc.k === 'resolver' || sc.k === 'ceremony'))" :title="!published && publicSelected && (sc.k === 'resolver' || sc.k === 'ceremony') ? '奖项发布前，公开屏组不能进入滚榜或颁奖场景' : undefined" @click="pushScene(sc.k)">
              <span class="ic"><component :is="sc.icon" :size="18" /></span>
              <div><div class="t">{{ sc.t }}</div><div class="d">{{ activeScene === sc.k ? '当前' : sc.k === 'broadcast' && message ? '插播中' : sc.d }}</div></div>
            </button>
          </div>
          <div v-if="message" class="alert alert-warn mt-4">
            <Megaphone :size="16" />
            <div class="grow"><b>{{ message.title || '插播' }}</b>：{{ message.content }}<span class="ml-2 text-xs text-ink-3">至 {{ new Date(message.until).toLocaleTimeString('zh-CN', { hour12: false }) }}</span></div>
            <button type="button" class="btn btn-sm" @click="sendMessage(true)">撤下</button>
          </div>
        </div>
      </div>

      <div class="grid items-start gap-4 grid-cols-[repeat(3,_minmax(0,_1fr))]!">
        <!-- 滚榜 -->
        <div class="card">
          <div class="card-header"><h3>滚榜</h3><span class="tag" :class="rsStatus[1]">{{ rsStatus[0] }}</span></div>
          <div v-if="rs" class="card-body">
            <div v-if="!rs.has_freeze" class="alert alert-info mb-3 text-xs"><Info :size="14" /><div>本场没有封榜，滚榜只会自下而上逐名定格。</div></div>
            <template v-if="!rs.finished && rs.current">
              <div class="text-[13px] text-ink-3">{{ rs.current.kind === 'reveal' ? `下一步揭晓 ${rs.current.problem} 题` : '下一步定格' }}</div>
              <div class="resolver-pos mt-2">{{ rs.current.rank }}<small>/ {{ rs.team_count }} 名</small></div>
              <div class="mt-3 text-sm"><b>{{ rs.current.name }}</b><template v-if="rs.current.org"> · {{ rs.current.org }}</template>
                <span v-for="a in rs.current.awards || []" :key="a" class="tag tag-warn ml-1">{{ a }}</span>
              </div>
            </template>
            <div v-else-if="rs.finished" class="py-4 text-center"><div class="resolver-pos">完成</div><div class="mt-2 text-[13px] text-ink-3">全部 {{ rs.total }} 步已揭晓，大屏显示最终排名</div></div>
            <div v-else class="py-6 text-center text-[13px] text-ink-3">没有可揭晓的{{ terms.entry }}</div>
            <div class="progress mt-3"><i :style="{ width: rsPct + '%' }" /></div>
            <div class="mt-1 flex justify-between text-xs text-ink-3"><span>第 {{ rs.step }} / {{ rs.total }} 步</span><span>封榜后待揭晓 {{ rs.pending_cells }} 格</span></div>
            <button type="button" class="btn btn-primary big-next mt-4 w-full" :disabled="rs.finished || busy" @click="resolver('next')">下一步<kbd>Space</kbd></button>
            <div class="mt-3 flex gap-2">
              <button type="button" class="btn grow" :disabled="!rs.step || busy" @click="resolver('prev')"><Rewind :size="14" />回退一步</button>
              <button type="button" class="btn grow" :disabled="!nextZone || busy" @click="nextZone && resolver('goto', nextZone.step)"><SkipForward :size="14" />{{ nextZone ? `跳到${ZONE_NAME[nextZone.tier]}区` : '跳到奖区' }}</button>
            </div>
            <div class="mt-4 flex items-center justify-between"><span>自动播放</span><Segmented v-model="auto" :options="AUTO_OPTS" aria-label="自动播放速度" /></div>
            <div class="mt-1 text-xs text-ink-3">定格到获奖{{ terms.entry }}时自动暂停</div>
            <template v-if="rs.queue.length && !rs.finished">
              <div class="sec-title">接下来</div>
              <div v-for="q in rs.queue" :key="q.team_id" class="queue-item">
                <span class="num w-6 text-ink-3">{{ q.pos + 1 }}</span>
                <span class="truncate">{{ q.name }}<template v-if="q.org"> · {{ q.org }}</template></span>
                <span class="ml-auto shrink-0 text-ink-3">{{ q.reveals ? `${q.reveals} 题待揭晓` : '直接定格' }}</span>
              </div>
            </template>
            <div class="mt-4 flex gap-2 border-t border-line pt-3">
              <button type="button" class="btn btn-text btn-sm" :disabled="!rs.step" @click="confirm.kind = 'reset'; confirm.open = true">重置到封榜</button>
              <button type="button" class="btn btn-text btn-sm" :disabled="rs.finished" @click="confirm.kind = 'finish'; confirm.open = true">直接揭晓全部</button>
            </div>
          </div>
        </div>

        <!-- 颁奖 -->
        <div class="card">
          <div class="card-header"><h3>颁奖</h3><span class="tag" :class="awStatus[1]">{{ awStatus[0] }}</span></div>
          <div class="card-body">
            <div v-if="!published" class="alert alert-info"><Info :size="16" /><div>评奖结果发布后才能颁奖。<RouterLink to="/console/awards">前往评奖</RouterLink></div></div>
            <template v-else>
              <div class="text-[13px] text-ink-3">当前批次（{{ batch + 1 }} / {{ batches.length }}）</div>
              <div class="mt-2 flex items-center justify-between gap-2">
                <div class="text-lg font-semibold">{{ curBatch?.citation }}<template v-if="curBatch && curBatch.parts > 1"> · 第 {{ curBatch.part }} / {{ curBatch.parts }} 批</template></div>
                <NSelect class="w-[116px]!" :value="batchSize" :options="SIZE_OPTS" size="small" @update:value="(v) => awards('size', { batch_size: v })" />
              </div>
              <div class="batch-list">
                <div v-for="t in curBatch?.teams || []" :key="t.team_id" class="batch-row">
                  <span class="num w-8 text-ink-3">{{ t.rank || '—' }}</span>
                  <span class="truncate">{{ t.name }}<span class="text-ink-3"> · {{ t.org }}</span></span>
                  <Camera v-if="!t.photo_url" :size="13" class="ml-auto shrink-0 text-warn" aria-label="缺少照片" />
                </div>
              </div>
              <div class="mt-3 flex gap-2">
                <button type="button" class="btn grow" :disabled="batch <= 0" @click="awards('prev')"><ChevronLeft :size="14" />上一批</button>
                <button type="button" class="btn btn-primary grow" :disabled="batch >= batches.length - 1" @click="awards('next')">下一批<ChevronRight :size="14" /></button>
              </div>
            </template>
            <div class="field mt-4"><label>展示方式</label><Segmented :model-value="visual" :options="VISUAL_OPTS" aria-label="颁奖卡片展示方式" @update:model-value="setVisual" /></div>
            <div v-if="photos.missing.length" class="alert alert-warn mt-4">
              <Camera :size="16" />
              <div class="grow min-w-0">
                <div>获奖{{ terms.entry }}照片 <b class="num">{{ photos.done }} / {{ photos.need }}</b>，{{ photos.missing.length }} {{ terms.short }}缺失</div>
                <div class="mt-0.5 truncate text-xs">{{ photos.missing.slice(0, 4).map((m) => [m.seat_code, m.name].filter(Boolean).join(' ')).join('、') }}{{ photos.missing.length > 4 ? ' 等' : '' }}</div>
              </div>
              <button v-if="canPhoto" type="button" class="btn btn-sm shrink-0" @click="notifyPhoto">通知摄影</button>
            </div>
            <div v-else-if="photos.need" class="mt-4 text-xs text-ok">获奖{{ terms.entry }}照片已齐全（{{ photos.need }} {{ terms.short }}）</div>
            <div class="mt-3 text-xs text-ink-3">照片、校徽、学校简称都是可选的：缺照片时显示赛事横幅图，缺校徽时留空，没有简称时显示学校全称。<RouterLink to="/console/media">前往影像中心</RouterLink></div>
          </div>
        </div>

        <!-- 特效 -->
        <div class="card">
          <div class="card-header"><h3>特效</h3></div>
          <div class="card-body py-1">
            <div v-for="f in FX" :key="f.k" class="fx-row">
              <div>{{ f.t }}<small>{{ f.d }}</small></div>
              <NSwitch :value="effects[f.k]" :aria-label="f.t" @update:value="(v) => setFx(f.k, v)" />
            </div>
          </div>
          <div class="card-body border-t border-line pt-3 text-xs text-ink-3">大屏本机也可以按 Ctrl + Alt + S 关闭动效；任一处关闭即不播放。</div>
        </div>
      </div>
    </template>

    <!-- 绑定大屏 -->
    <NModal v-model:show="pair.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>绑定大屏</h3><p>在大屏电脑上打开 <span class="mono">/screen/venue?pair=1</span>（指挥大屏为 <span class="mono">/screen/command?pair=1</span>），输入屏幕上显示的 6 位配对码。</p></div></div>
        <div class="modal-body">
          <div class="pair-input">
            <input v-for="(_, i) in pair.digits" :key="i" :ref="(el) => { if (el) digitEls[i] = el as HTMLInputElement }" :value="pair.digits[i]" inputmode="numeric" maxlength="6" :aria-label="`配对码第 ${i + 1} 位`"
              @input="onDigit(i, $event)" @keydown="onDigitKey(i, $event)" @keydown.enter="doPair" />
          </div>
          <div class="field mt-6"><label>名称</label><input v-model="pair.name" class="input" placeholder="如：主会场大屏" @keydown.enter="doPair" /></div>
          <div class="mt-3 text-xs text-ink-3">大屏类型由大屏上打开的地址决定；绑定指挥大屏需要赛事主管权限。</div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="pair.open = false">取消</button><button type="button" class="btn btn-primary" :disabled="pair.busy || pairCode.length !== 6" @click="doPair">绑定</button></div></div>
      </div>
    </NModal>

    <!-- 插播 -->
    <NModal v-model:show="msg.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>广播插播</h3><p>以横幅叠加在全部赛场大屏的当前画面上，只发到大屏，不会推送到考试端。</p></div></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label>标题</label><input v-model="msg.title" class="input" placeholder="如：温馨提示" /></div>
          <div class="field"><label class="req">内容</label><textarea v-model="msg.content" class="textarea" rows="3" placeholder="如：颁奖典礼将于 16:30 在礼堂开始" /></div>
          <div class="field"><label>显示时长</label><Segmented v-model="msg.seconds" :options="MSG_SECS" aria-label="显示时长" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="msg.open = false">取消</button><button type="button" class="btn btn-primary" @click="sendMessage()">插播</button></div></div>
      </div>
    </NModal>

    <!-- 确认 -->
    <NModal v-model:show="confirm.open">
      <div class="modal-box sm">
        <div class="modal-head"><div>
          <h3>{{ confirm.kind === 'reset' ? '重置滚榜？' : '直接揭晓全部？' }}</h3>
          <p>{{ confirm.kind === 'reset' ? '大屏会回到封榜时的榜单，从最后一名重新开始。' : '大屏会立即显示最终排名，跳过逐题揭晓。' }}</p>
        </div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="confirm.open = false">取消</button><button type="button" class="btn btn-primary" @click="confirm.open = false; stopAuto(); resolver(confirm.kind)">{{ confirm.kind === 'reset' ? '重置' : '揭晓全部' }}</button></div></div>
      </div>
    </NModal>
    <NModal v-model:show="unpair.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>解除“{{ unpair.s?.name }}”的配对？</h3><p>该大屏会回到配对画面，需要重新输入配对码才能使用。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="unpair.open = false">取消</button><button type="button" class="btn btn-danger" @click="doUnpair">解除配对</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.screens { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 16px; }
.screen-card { border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 12px; cursor: pointer; background: var(--bg-surface); transition: all 0.15s; position: relative; }
.screen-card:hover { border-color: var(--brand-200); }
.screen-card.active { border-color: var(--brand-500); box-shadow: 0 0 0 1px var(--brand-500) inset; }
.screen-card.cmd { cursor: default; }
.screen-card .sel { position: absolute; top: 18px; left: 18px; z-index: 2; pointer-events: none; }
.mini { aspect-ratio: 16 / 9; border-radius: 8px; background: radial-gradient(circle at 50% 0%, #0b2456, #030a1a 70%); position: relative; overflow: hidden; color: #e6f1ff; display: grid; place-items: center; font-size: 13px; }
.mini::before { content: ""; position: absolute; inset: 0; background-image: linear-gradient(rgba(56, 139, 253, 0.12) 1px, transparent 1px), linear-gradient(90deg, rgba(56, 139, 253, 0.12) 1px, transparent 1px); background-size: 16px 16px; }
.mini .lbl { position: relative; text-align: center; }
.mini .lbl b { display: block; font-size: 18px; font-family: var(--font-num); color: #00d2ff; }
.mini.off { background: var(--gray-200); color: var(--text-3); }
.mini.off::before { display: none; }
.mini.off .lbl b { color: var(--text-2); }
.scenes { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 12px; }
@media (max-width: 1280px) { .scenes { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
.scene { border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 14px; cursor: pointer; background: var(--bg-surface); display: flex; flex-direction: column; gap: 10px; transition: all 0.15s; text-align: left; font: inherit; color: inherit; }
.scene:hover:not(:disabled) { border-color: var(--brand-200); background: var(--gray-25); }
.scene:disabled { opacity: 0.5; cursor: not-allowed; }
.scene.on { border-color: var(--brand-500); background: var(--brand-50); }
.scene .ic { width: 36px; height: 36px; border-radius: 10px; background: var(--gray-100); display: grid; place-items: center; color: var(--text-2); }
.scene.on .ic { background: var(--brand-500); color: #fff; }
.scene .t { font-weight: 500; }
.scene .d { font-size: 12px; color: var(--text-3); }
.resolver-pos { font-family: var(--font-num); font-size: 56px; font-weight: 600; line-height: 1; }
.resolver-pos small { font-size: 16px; color: var(--text-3); font-weight: 400; margin-left: 6px; }
.big-next { height: 64px; font-size: 18px; border-radius: 14px; justify-content: center; }
.big-next kbd { margin-left: 8px; font-size: 12px; padding: 1px 6px; border-radius: 4px; background: rgba(255, 255, 255, 0.2); font-family: var(--font-mono); }
.sec-title { margin: 16px 0 4px; font-size: 12px; font-weight: 600; color: var(--text-3); }
.queue-item { display: flex; gap: 10px; align-items: center; padding: 6px 0; font-size: 13px; min-width: 0; }
.batch-list { margin-top: 10px; border: 1px solid var(--border); border-radius: 8px; padding: 4px 10px; max-height: 220px; overflow-y: auto; }
.batch-row { display: flex; gap: 8px; align-items: center; padding: 5px 0; font-size: 13px; min-width: 0; border-bottom: 1px solid var(--gray-100); }
.batch-row:last-child { border-bottom: 0; }
.fx-row { display: flex; justify-content: space-between; align-items: center; padding: 12px 0; border-bottom: 1px solid var(--gray-100); gap: 12px; }
.fx-row:last-child { border-bottom: 0; }
.fx-row small { display: block; color: var(--text-3); font-size: 12px; }
.pair-input { display: flex; gap: 8px; justify-content: center; }
.pair-input input { width: 48px; height: 56px; text-align: center; font-size: 24px; font-family: var(--font-num); border: 1px solid var(--border-strong); border-radius: 10px; outline: none; background: var(--bg-surface); color: var(--text-1); }
.pair-input input:focus { border-color: var(--brand-500); box-shadow: 0 0 0 3px var(--brand-100); }
.field { display: flex; flex-direction: column; gap: 6px; }
.field > label { font-size: 13px; font-weight: 500; }
.alert { display: flex; align-items: flex-start; gap: 8px; }
.text-ok { color: var(--ok); }
.text-warn { color: var(--warn); }
</style>
