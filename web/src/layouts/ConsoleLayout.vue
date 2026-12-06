<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NDrawer, NDrawerContent, NModal, NInput, NSelect, NDropdown, NButton, NTabs, NTab, useDialog } from 'naive-ui'
import type { DropdownOption } from 'naive-ui'
import {
  Activity,
  Clock,
  ShieldCheck,
  AlertTriangle,
  MessageSquare,
  Megaphone,
  Send,
  Printer,
  Cpu,
  Trophy,
  Users,
  Tags,
  Building2,
  LayoutGrid,
  MapPin,
  FileSpreadsheet,
  Sliders,
  Link2,
  Blocks,
  Award,
  BadgeCheck,
  Image as ImageIcon,
  MonitorPlay,
  Archive,
  Download,
  UserCog,
  Package,
  FileClock,
  Server,
  Search,
  Bell,
  Volume2,
  VolumeX,
  PanelLeftClose,
  PanelLeftOpen,
  Monitor,
  WifiOff,
  ChevronDown,
  ChevronsUpDown,
  Plus,
  List,
  User,
  Smartphone,
  Tv,
  Globe,
  LogOut,
  Pause,
  Play,
  CornerDownLeft,
} from 'lucide-vue-next'
import { h } from 'vue'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { useSessionStore } from '@/app/stores/session'
import { useContestStore } from '@/app/stores/contest'
import { useNotifyStore } from '@/app/stores/notify'
import { useRealtimeStore } from '@/app/stores/realtime'
import { useOverviewStore } from '@/app/stores/overview'
import { useTerms } from '@/app/i18n/useTerms'
import { formatRelativeTime } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import StagePill from '@/components/StagePill.vue'
// 视频悬浮窗含播放器，按需加载
const VideoDock = defineAsyncComponent(() => import('@/components/VideoDock.vue'))
import QuickBroadcastModal from '@/components/QuickBroadcastModal.vue'

interface NavEntry {
  path: string
  label: string
  icon: Component
  perm?: string | string[]
}

interface NavGroup {
  title: string
  items: NavEntry[]
}

const route = useRoute()
const router = useRouter()
const dialog = useDialog()
const toast = useToast()
const session = useSessionStore()
const contest = useContestStore()
const notify = useNotifyStore()
const realtime = useRealtimeStore()
const overview = useOverviewStore()
const { terms } = useTerms()
// 路由 meta.title 是静态文案；队伍/选手相关页面的标签页标题按参赛方式替换
watch(
  () => [route.name, terms.value.teamsNav] as const,
  ([name]) => {
    if (name === 'console-teams') document.title = `${terms.value.teamsNav} · XCPC Hub`
  },
  { immediate: true },
)

const sidebarCollapsed = ref(window.innerWidth < 1280)
const showNotifyDrawer = ref(false)
// NTabs 的 v-model 回传 string | number，这里用宽类型避免类型检查报错
const notifyFilter = ref<string | number>('all')
const showSearchModal = ref(false)
const showBroadcastModal = ref(false)
const searchQuery = ref('')
const searchInput = ref<HTMLInputElement | null>(null)
const searchActive = ref(0)
interface TeamHit { id: string; name: string; org: string; seat: string; roomId: string }
const searchTeams = ref<TeamHit[]>([])
const showPrefsModal = ref(false)
const prefPassword = ref('')
const prefHome = ref(session.preferredHome || '')

const navGroups = computed<NavGroup[]>(() => {
  const raw: NavGroup[] = [
    {
      title: '赛中运行',
      items: [
        { path: '/console/overview', label: '赛况总览', icon: Activity, perm: 'overview.view' },
        { path: '/console/schedule', label: '赛程控制', icon: Clock, perm: 'schedule.view' },
        { path: '/console/proctor', label: '监考中心', icon: ShieldCheck, perm: 'proctor.wall' },
        { path: '/console/alerts', label: '告警研判', icon: AlertTriangle, perm: 'alert.view' },
        { path: '/console/tickets', label: '求助工单', icon: MessageSquare, perm: 'ticket.view' },
        { path: '/console/broadcast', label: '广播与澄清', icon: Megaphone, perm: 'broadcast.send.room' },
        { path: '/console/screens', label: '大屏播控', icon: Tv, perm: 'screen.control' },
        { path: '/console/balloons', label: '气球派送', icon: Send, perm: 'balloon.view' },
        { path: '/console/prints', label: '代码打印', icon: Printer, perm: 'print.view' },
        { path: '/console/devices', label: '设备管理', icon: Cpu, perm: 'device.view' },
      ],
    },
    {
      title: '赛前准备',
      items: [
        { path: '/console/contest', label: '赛事设置', icon: Trophy, perm: 'contest.view' },
        { path: '/console/teams', label: terms.value.teamsNav, icon: Users, perm: 'team.view' },
        { path: '/console/groups', label: '分组与标签', icon: Tags, perm: 'contest.view' },
        { path: '/console/orgs', label: '学校与单位', icon: Building2, perm: 'team.view' },
        { path: '/console/rooms', label: '机房与机位', icon: LayoutGrid, perm: 'room.view' },
        { path: '/console/seating', label: '排座', icon: MapPin, perm: 'seat.assign' },
        { path: '/console/materials', label: '物料打印', icon: FileSpreadsheet, perm: 'team.view' },
        { path: '/console/policy', label: '考试端策略', icon: Sliders, perm: 'policy.view' },
        { path: '/console/upstream', label: '评测系统对接', icon: Link2, perm: 'contest.edit' },
        { path: '/console/integrations', label: '转播与外部工具', icon: Blocks, perm: 'integration.manage' },
      ],
    },
    {
      title: '赛后归档',
      items: [
        { path: '/console/awards', label: '评奖', icon: Award, perm: 'award.view' },
        { path: '/console/certs', label: '证书', icon: BadgeCheck, perm: 'cert.issue' },
        { path: '/console/media', label: '影像中心', icon: ImageIcon, perm: 'photo.review' },
        { path: '/console/ceremony', label: '滚榜与颁奖', icon: MonitorPlay, perm: 'screen.control' },
        { path: '/console/media?tab=arch', label: '竞赛档案', icon: Archive, perm: 'archive.publish' },
        { path: '/console/export', label: '数据导出', icon: Download, perm: 'export.data' },
      ],
    },
    {
      title: '系统管理',
      items: [
        { path: '/console/accounts', label: '账号与角色', icon: UserCog, perm: 'account.view' },
        { path: '/console/distribution', label: '客户端分发', icon: Package, perm: 'distribution.manage' },
        { path: '/console/audit', label: '操作日志', icon: FileClock, perm: 'audit.view' },
        { path: '/console/system', label: '系统状态', icon: Server, perm: 'system.view' },
      ],
    },
  ]

  return raw
    .map((g) => ({
      ...g,
      items: g.items.filter((i) => session.hasPerm(i.perm)),
    }))
    .filter((g) => g.items.length > 0)
})

const flatNavItems = computed(() => navGroups.value.flatMap((g) => g.items))

/* ---------------- Ctrl K 全局搜索（原型 #cmdk）：页面 / 队伍 / 机位 / 操作 四组，键盘上下选择 ---------------- */
interface SearchHit {
  key: string
  group: '页面' | 'entry' | '机位' | '操作'
  icon: Component
  label: string
  sub?: string
  hint?: string
  danger?: boolean
  run: () => void
}

const isPaused = computed(() => contest.currentStage === 'PAUSED_LOCKED')

const searchGroups = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const has = (...s: (string | undefined)[]) => !q || s.some((x) => x && x.toLowerCase().includes(q))
  const hits: SearchHit[] = []

  flatNavItems.value
    .filter((n) => has(n.label, n.path))
    .slice(0, q ? 6 : 4)
    .forEach((n) =>
      hits.push({ key: `p:${n.path}`, group: '页面', icon: n.icon, label: n.label, run: () => router.push(n.path) }),
    )

  if (q) {
    searchTeams.value
      .filter((t) => has(t.name, t.org, t.seat))
      .slice(0, 6)
      .forEach((t) =>
        hits.push({
          key: `t:${t.id}`,
          group: 'entry',
          icon: Users,
          label: t.name,
          sub: t.org,
          hint: t.seat,
          run: () => router.push(`/console/teams/${encodeURIComponent(t.id)}`),
        }),
      )

    // 机位：按机位号匹配，进入监考中心并定位到该机房
    const seats = searchTeams.value.filter((t) => t.seat && t.seat.toLowerCase().includes(q))
    const byRoom = new Map<string, TeamHit[]>()
    seats.forEach((t) => byRoom.set(t.roomId, [...(byRoom.get(t.roomId) || []), t]))
    byRoom.forEach((list, roomId) => {
      const codes = list.map((t) => t.seat).sort()
      const roomName = contest.rooms.find((r) => r.id === roomId)?.name || roomId || '未分配机房'
      hits.push({
        key: `s:${roomId}`,
        group: '机位',
        icon: MapPin,
        label: codes.length > 1 ? `${codes[0]} ~ ${codes[codes.length - 1]}` : codes[0],
        sub: `${roomName} · ${codes.length} 个机位`,
        run: () => router.push({ path: '/console/proctor', query: { room: roomId, seat: codes.length === 1 ? codes[0] : undefined } }),
      })
    })
  }

  const actions: SearchHit[] = []
  if (session.hasPerm(['broadcast.send.room', 'broadcast.send.all']) && contest.currentContestId) {
    actions.push({ key: 'a:broadcast', group: '操作', icon: Megaphone, label: '发布广播', hint: 'B', run: () => (showBroadcastModal.value = true) })
  }
  if (session.hasPerm('schedule.emergency') && contest.currentContestId) {
    actions.push(
      isPaused.value
        ? { key: 'a:resume', group: '操作', icon: Play, label: '恢复比赛', hint: '需二次确认', run: () => confirmPause(false) }
        : { key: 'a:pause', group: '操作', icon: Pause, label: '全场暂停', hint: '需二次确认', danger: true, run: () => confirmPause(true) },
    )
  }
  if (session.hasPerm('screen.control') || session.hasPerm('overview.view')) {
    actions.push({ key: 'a:screen', group: '操作', icon: Tv, label: '打开赛场大屏', run: () => router.push('/screen/venue') })
  }
  actions.filter((a) => has(a.label)).forEach((a) => hits.push(a))

  const order: SearchHit['group'][] = ['entry', '机位', '页面', '操作']
  return order
    .map((g) => ({ group: g, items: hits.filter((x) => x.group === g) }))
    .filter((g) => g.items.length > 0)
})
const flatSearchHits = computed(() => searchGroups.value.flatMap((g) => g.items))
watch(searchQuery, () => (searchActive.value = 0))

function runSearchHit(hit?: SearchHit) {
  if (!hit) return
  showSearchModal.value = false
  hit.run()
}

function onSearchKeydown(ev: KeyboardEvent) {
  const n = flatSearchHits.value.length
  if (ev.key === 'ArrowDown') {
    ev.preventDefault()
    if (n) searchActive.value = (searchActive.value + 1) % n
  } else if (ev.key === 'ArrowUp') {
    ev.preventDefault()
    if (n) searchActive.value = (searchActive.value - 1 + n) % n
  } else if (ev.key === 'Enter') {
    ev.preventDefault()
    runSearchHit(flatSearchHits.value[searchActive.value])
  } else if (ev.key === 'Escape') {
    showSearchModal.value = false
  }
  if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
    nextTick(() => document.querySelector('.cmdk-item.active')?.scrollIntoView({ block: 'nearest' }))
  }
}

async function openGlobalSearch() {
  searchQuery.value = ''
  searchActive.value = 0
  showSearchModal.value = true
  nextTick(() => searchInput.value?.focus())
  const cid = contest.currentContestId
  if (!cid) return
  if (contest.rooms.length === 0) contest.refreshRooms()
  try {
    const teamsRes = await api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/teams`)
    const list = Array.isArray(teamsRes) ? teamsRes : teamsRes.teams || []
    searchTeams.value = list.map((t: any) => ({
      id: t.id,
      name: t.name || t.display_name || t.id,
      org: t.organization_name || t.department_name || '',
      seat: t.seat_code || '',
      roomId: t.room_id || '',
    }))
  } catch {
    searchTeams.value = []
  }
}

function confirmPause(pause: boolean) {
  const cid = contest.currentContestId
  if (!cid) return
  const d = dialog[pause ? 'error' : 'warning']({
    title: pause ? '全场暂停' : '恢复比赛',
    content: pause
      ? '所有考试机将立即锁屏并停止计时，大屏同步显示暂停。确认要暂停全场比赛吗？'
      : '所有考试机将解除锁屏并继续计时。确认要恢复比赛吗？',
    positiveText: pause ? '确认暂停' : '确认恢复',
    negativeText: '取消',
    onPositiveClick: async () => {
      d.loading = true
      try {
        const res = await api.post<{ delivered?: number }>(
          `/api/v1/contests/${encodeURIComponent(cid)}/stage/${pause ? 'pause' : 'resume'}`,
          { reason: pause ? '控制台全局搜索：全场暂停' : '控制台全局搜索：恢复比赛' },
        )
        contest.patchContestStage(cid, { exam_stage: pause ? 'PAUSED_LOCKED' : 'RUNNING' })
        toast.ok(`${pause ? '已暂停全场比赛' : '已恢复比赛'}，送达 ${res?.delivered ?? 0} 台考试机`)
      } catch (err: any) {
        toast.error(err?.message || '操作失败，请重试')
        return false
      }
    },
  })
}

/* ---------------- 通知抽屉 ---------------- */
const NOTIFY_TABS = [
  { name: 'all', label: '全部' },
  { name: 'alert', label: '告警' },
  { name: 'ticket', label: '工单' },
  { name: 'system', label: '系统' },
] as const
// 「系统」包含广播回显、打印机与系统事件
function notifyTab(cat: string) {
  return cat === 'alert' || cat === 'ticket' ? cat : 'system'
}
const filteredNotifications = computed(() => {
  if (notifyFilter.value === 'all') return notify.items
  return notify.items.filter((n) => notifyTab(n.category) === notifyFilter.value)
})
function unreadIn(tab: string) {
  return notify.items.filter((n) => !n.read && (tab === 'all' || notifyTab(n.category) === tab)).length
}
function notifyTone(item: { severity?: string; category: string }) {
  if (item.severity === 'danger') return 'bg-danger'
  if (item.severity === 'warn') return 'bg-warn'
  if (item.category === 'alert') return 'bg-danger'
  if (item.category === 'ticket') return 'bg-warn'
  return 'bg-brand-500'
}
function openNotification(item: { id: string; routePath?: string }) {
  notify.markRead(item.id)
  if (item.routePath) {
    showNotifyDrawer.value = false
    router.push(item.routePath)
  }
}

/* ---------------- 用户菜单（原型 #user-menu）：姓名 + 角色 + 管辖范围、图标、红色退出 ---------------- */
const scopeText = computed(() => {
  const ids = session.profile?.room_scopes || []
  if (session.profile?.has_wildcard || ids.length === 0 || ids.includes('all') || ids.includes('*')) return '全部机房'
  const names = ids.map((id) => contest.rooms.find((r) => r.id === id)?.name || id)
  return names.length > 2 ? `${names.slice(0, 2).join('、')} 等 ${names.length} 个机房` : names.join('、')
})
const icon = (c: Component) => () => h(c, { size: 16 })
const userMenuOptions = computed<DropdownOption[]>(() => [
  {
    key: 'header',
    type: 'render',
    render: () =>
      h('div', { class: 'px-3 pt-2.5 pb-2' }, [
        h('div', { class: 'font-medium text-ink-1' }, session.displayName),
        h('div', { class: 'text-xs text-ink-3' }, `${(session.profile?.role_names || []).join('、') || '工作人员'} · ${scopeText.value}`),
      ]),
  },
  { type: 'divider', key: 'd0' },
  { key: 'prefs', label: '个人设置', icon: icon(User) },
  { key: 'mobile', label: '切换到移动端', icon: icon(Smartphone) },
  { key: 'screen', label: '打开大屏', icon: icon(Tv) },
  { key: 'portal', label: '查看公众门户', icon: icon(Globe) },
  { type: 'divider', key: 'd1' },
  {
    key: 'logout',
    label: () => h('span', { class: 'text-danger' }, '退出登录'),
    icon: () => h(LogOut, { size: 16, class: 'text-danger' }),
  },
])

function onUserMenuSelect(key: string) {
  if (key === 'prefs') {
    prefPassword.value = ''
    prefHome.value = session.preferredHome || session.defaultHome
    showPrefsModal.value = true
  } else if (key === 'mobile') {
    router.push('/m')
  } else if (key === 'screen') {
    router.push('/screen/venue')
  } else if (key === 'portal') {
    router.push('/')
  } else if (key === 'logout') {
    session.logout()
    realtime.disconnect()
    router.push('/login')
  }
}

async function savePreferences() {
  try {
    await session.savePreferences({
      preferred_home: prefHome.value || undefined,
      password: prefPassword.value.trim() || undefined,
    })
    showPrefsModal.value = false
    toast.ok('个人偏好已保存')
  } catch (err: any) {
    toast.error(err?.message || '保存失败')
  }
}

/* 赛事切换下拉（原型 .contest-switch）：当前赛事 + 其他赛事，每项带阶段胶囊 */
const contestMenuOptions = computed<DropdownOption[]>(() => {
  const cur = contest.currentContestId
  const others = contest.contests.filter((c) => c.id !== cur)
  const opt = (c: { id: string; name: string; exam_stage?: string }): DropdownOption => ({
    key: c.id,
    label: () =>
      h('span', { class: 'flex items-center gap-2' }, [h(StagePill, { stage: c.exam_stage, size: 'sm' }), h('span', c.name)]),
  })
  const groups: DropdownOption[] = []
  if (contest.currentContest) {
    groups.push({ type: 'group', key: 'g-cur', label: '当前赛事', children: [opt(contest.currentContest)] })
  }
  if (others.length) groups.push({ type: 'group', key: 'g-other', label: '其他赛事', children: others.map(opt) })
  groups.push({ type: 'divider', key: 'd' })
  if (session.hasPerm('contest.edit')) groups.push({ key: '__create', label: '新建赛事', icon: icon(Plus) })
  groups.push({ key: '__all', label: '全部赛事', icon: icon(List) })
  return groups
})
function onContestSelect(key: string) {
  if (key === '__create') router.push({ path: '/console/contest', query: { create: '1' } })
  else if (key === '__all') router.push('/console/contest')
  else if (key !== contest.currentContestId) {
    contest.setCurrentContest(key)
    toast.info(`已切换到「${contest.contests.find((c) => c.id === key)?.name || key}」`)
  }
}

/* 顶栏时钟：服务器校准后的当前时间 */
const clockText = computed(() => {
  const d = new Date(contest.calibratedNowMs)
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((v) => String(v).padStart(2, '0')).join(':')
})

/* 侧栏计数徽标：服务器统计的待研判告警、待接单工单、超时气球（按本人管辖机房过滤） */
const navCounts = computed<Record<string, { n: number; tone: 'danger' | 'warn' | '' }>>(() => {
  const m = overview.metrics
  return {
    '/console/alerts': { n: m.open_alerts ?? 0, tone: 'danger' },
    '/console/tickets': { n: m.open_tickets ?? 0, tone: 'warn' },
    '/console/balloons': { n: m.overdue_balloons ?? 0, tone: '' },
  }
})

function isRouteActive(path: string) {
  if (path === '/console/teams' && route.path.startsWith('/console/teams')) return true
  // 竞赛档案是影像中心的一个页签（原型 console-media.html#archive）
  if (path === '/console/media?tab=arch') return route.path === '/console/media' && route.query.tab === 'arch'
  if (path === '/console/media') return route.path === path && route.query.tab !== 'arch'
  return route.path === path
}

function isTypingTarget(el: EventTarget | null) {
  const t = el as HTMLElement | null
  return !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)
}

function onGlobalKeydown(ev: KeyboardEvent) {
  if ((ev.ctrlKey || ev.metaKey) && (ev.key === 'k' || ev.key === 'K')) {
    ev.preventDefault()
    openGlobalSearch()
    return
  }
  // B：快速发布广播（原型 Ctrl K 中标注的快捷键）；输入框内不触发
  if (
    (ev.key === 'b' || ev.key === 'B') && !ev.ctrlKey && !ev.metaKey && !ev.altKey &&
    !isTypingTarget(ev.target) && !document.querySelector('.n-modal-mask') &&
    session.hasPerm(['broadcast.send.room', 'broadcast.send.all']) && contest.currentContestId
  ) {
    ev.preventDefault()
    showSearchModal.value = false
    showBroadcastModal.value = true
  }
}

onMounted(() => {
  contest.refreshContests()
  contest.syncServerClock()
  realtime.connect()
  overview.start()
  window.addEventListener('keydown', onGlobalKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
})
</script>

<template>
  <div class="xh-console-shell" :class="{ 'is-collapsed': sidebarCollapsed }">
    <div
      v-if="!realtime.connected && realtime.everConnected"
      class="col-span-full flex items-center justify-center gap-2 border-b border-warn-border bg-warn-bg px-4 py-1.5 text-[13px] font-medium text-warn-text"
      role="status"
    >
      <WifiOff :size="15" />
      <span>连接已断开，正在重连。恢复后会自动同步赛场状态。</span>
    </div>

    <!-- 顶栏（原型 .topbar）：品牌区与侧栏同宽 -->
    <header class="topbar">
      <div class="brand" :class="{ collapsed: sidebarCollapsed }">
        <button
          type="button"
          class="icon-btn"
          :aria-label="sidebarCollapsed ? '展开导航栏' : '收起导航栏'"
          @click="sidebarCollapsed = !sidebarCollapsed"
        >
          <PanelLeftOpen v-if="sidebarCollapsed" :size="18" />
          <PanelLeftClose v-else :size="18" />
        </button>
        <RouterLink v-if="!sidebarCollapsed" to="/console/overview" class="flex items-center gap-2.5 text-[15px] font-semibold text-ink-1 hover:text-ink-1">
          <img src="/brand/xcpc-logo.png" alt="" class="size-7 rounded-md object-cover" />
          XCPC Hub
        </RouterLink>
      </div>

      <NDropdown :options="contestMenuOptions" trigger="click" placement="bottom-start" @select="onContestSelect">
        <button type="button" class="contest-switch">
          <StagePill :stage="contest.currentStage" />
          <span class="truncate font-medium">{{ contest.currentContest?.name || '选择赛事' }}</span>
          <span class="num ml-auto pl-3 text-ink-3 whitespace-nowrap">
            {{ contest.isBeforeStart ? '距开赛' : '剩余' }} {{ contest.countdownText }}
          </span>
          <ChevronsUpDown :size="14" class="shrink-0 text-ink-3" />
        </button>
      </NDropdown>

      <button type="button" class="search" @click="openGlobalSearch">
        <Search :size="16" />
        <span class="truncate">搜索{{ terms.entries }}、机位、设备、人员</span>
        <kbd class="ml-auto">Ctrl K</kbd>
      </button>

      <div class="flex-1" />

      <div class="clock" :title="contest.clockSynced ? '已与服务器校准时钟' : '未校准，使用本地时钟'">
        <span class="size-1.5 rounded-full" :class="contest.clockSynced ? 'bg-ok' : 'bg-idle'" />
        <span class="num">{{ clockText }}</span>
      </div>

      <button
        v-if="session.hasPerm('screen.control') || session.hasPerm('overview.view')"
        type="button"
        class="icon-btn"
        aria-label="打开赛场大屏"
        title="打开赛场大屏"
        @click="router.push('/screen/venue')"
      >
        <Monitor :size="20" />
      </button>
      <button
        type="button"
        class="icon-btn"
        :aria-label="notify.soundEnabled ? '关闭告警提示音' : '开启告警提示音'"
        :title="notify.soundEnabled ? '已开启告警提示音' : '已静音告警提示音'"
        @click="notify.setSoundEnabled(!notify.soundEnabled)"
      >
        <Volume2 v-if="notify.soundEnabled" :size="20" />
        <VolumeX v-else :size="20" />
      </button>
      <button type="button" class="icon-btn" aria-label="通知" title="通知" @click="showNotifyDrawer = true">
        <Bell :size="20" />
        <span v-if="notify.unreadCount > 0" class="badge-dot num">{{ notify.unreadCount > 99 ? '99+' : notify.unreadCount }}</span>
      </button>

      <NDropdown :options="userMenuOptions" trigger="click" placement="bottom-end" @select="onUserMenuSelect">
        <button type="button" class="user-menu">
          <span class="grid size-[30px] shrink-0 place-items-center rounded-full bg-brand-100 text-[13px] font-semibold text-brand-700">
            {{ session.displayName.slice(0, 1) }}
          </span>
          <span class="meta">
            <span>{{ session.displayName }}</span>
            <small class="max-w-[160px]! truncate">{{ session.roleSummary }}</small>
          </span>
          <ChevronDown :size="14" class="text-ink-3" />
        </button>
      </NDropdown>
    </header>

    <!-- 侧栏（原型 .sidebar） -->
    <aside class="sidebar" :class="{ collapsed: sidebarCollapsed }" aria-label="控制台主导航">
      <nav v-for="grp in navGroups" :key="grp.title" class="nav-group" :aria-label="grp.title">
        <div v-if="!sidebarCollapsed" class="nav-group-title">{{ grp.title }}</div>
        <RouterLink
          v-for="item in grp.items"
          :key="item.path"
          :to="item.path"
          class="nav-item"
          :class="{ active: isRouteActive(item.path) }"
          :title="sidebarCollapsed ? item.label : undefined"
          :aria-current="isRouteActive(item.path) ? 'page' : undefined"
        >
          <component :is="item.icon" :size="16" class="shrink-0" />
          <span v-if="!sidebarCollapsed" class="truncate">{{ item.label }}</span>
          <span
            v-if="!sidebarCollapsed && navCounts[item.path]?.n"
            class="count num"
            :class="navCounts[item.path].tone"
          >{{ navCounts[item.path].n }}</span>
        </RouterLink>
      </nav>
    </aside>

    <main class="main">
      <RouterView />
    </main>

    <!-- Global floating VideoDock across console navigation -->
    <VideoDock />

    <!-- Notification Drawer -->
    <NDrawer v-model:show="showNotifyDrawer" width="min(460px, 100vw)" placement="right">
      <NDrawerContent :native-scrollbar="false" body-content-style="padding: 0">
        <template #header>
          <div class="flex w-full items-center justify-between">
            <span class="text-[15px] font-semibold">通知</span>
            <NButton text size="small" @click="notify.markAllRead()">全部已读</NButton>
          </div>
        </template>
        <NTabs v-model:value="notifyFilter" type="line" class="px-5" :tab-style="{ padding: '12px 0' }">
          <NTab v-for="t in NOTIFY_TABS" :key="t.name" :name="t.name">
            {{ t.label }}
            <span v-if="unreadIn(t.name)" class="num ml-1 rounded-lg bg-gray-100 px-1.5 text-xs text-ink-3">{{ unreadIn(t.name) }}</span>
          </NTab>
        </NTabs>
        <div v-if="filteredNotifications.length === 0" class="py-12 text-center text-[13px] text-ink-3">暂无通知</div>
        <button
          v-for="item in filteredNotifications"
          v-else
          :key="item.id"
          type="button"
          class="flex w-full gap-3 border-b border-gray-100 px-5 py-3.5 text-left hover:bg-gray-25"
          :class="{ 'bg-brand-50/40': !item.read }"
          @click="openNotification(item)"
        >
          <span class="mt-1.5 size-2 shrink-0 rounded-full" :class="notifyTone(item)" />
          <span class="min-w-0 flex-1">
            <span class="block" :class="{ 'font-medium': !item.read }">{{ item.title }}</span>
            <span class="block truncate text-xs text-ink-3">{{ item.summary }} · {{ formatRelativeTime(item.createdAt) }}</span>
          </span>
        </button>
      </NDrawerContent>
    </NDrawer>

    <!-- Global Ctrl+K Search -->
    <NModal v-model:show="showSearchModal" :style="{ marginTop: '12vh' }" transform-origin="center">
      <div class="w-[620px]! max-w-[92vw]! overflow-hidden rounded-xl bg-surface shadow-xl">
        <div class="flex items-center gap-2 border-b border-line px-4 py-3.5">
          <Search :size="20" class="shrink-0 text-ink-3" />
          <input
            ref="searchInput"
            v-model="searchQuery"
            class="w-full border-0 bg-transparent text-base outline-none placeholder:text-ink-4"
            :placeholder="`输入${terms.entry}名、学校、机位号、页面或操作…`"
            aria-label="全局搜索"
            role="combobox"
            aria-controls="cmdk-list"
            :aria-activedescendant="flatSearchHits[searchActive] ? `cmdk-${searchActive}` : undefined"
            @keydown="onSearchKeydown"
          />
          <kbd>Esc</kbd>
        </div>
        <div id="cmdk-list" class="max-h-[400px]! overflow-y-auto p-2" role="listbox">
          <template v-for="g in searchGroups" :key="g.group">
            <div class="px-2.5 pt-2 pb-1 text-xs text-ink-4">{{ g.group === 'entry' ? terms.entry : g.group }}</div>
            <button
              v-for="hit in g.items"
              :id="`cmdk-${flatSearchHits.indexOf(hit)}`"
              :key="hit.key"
              type="button"
              role="option"
              :aria-selected="flatSearchHits.indexOf(hit) === searchActive"
              class="cmdk-item flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left"
              :class="{ active: flatSearchHits.indexOf(hit) === searchActive, 'text-danger': hit.danger }"
              @mousemove="searchActive = flatSearchHits.indexOf(hit)"
              @click="runSearchHit(hit)"
            >
              <component :is="hit.icon" :size="16" class="shrink-0" :class="hit.danger ? 'text-danger' : 'text-ink-3'" />
              <span class="min-w-0 truncate">
                <b class="font-medium">{{ hit.label }}</b>
                <span v-if="hit.sub" class="text-ink-3"> · {{ hit.sub }}</span>
              </span>
              <span v-if="hit.hint" class="ml-auto shrink-0 text-xs text-ink-3">
                <kbd v-if="hit.hint.length === 1">{{ hit.hint }}</kbd>
                <template v-else>{{ hit.hint }}</template>
              </span>
            </button>
          </template>
          <div v-if="flatSearchHits.length === 0" class="py-6 text-center text-[13px] text-ink-3">
            未找到「{{ searchQuery }}」相关的{{ terms.entry }}、机位或页面
          </div>
        </div>
        <div class="flex items-center gap-4 border-t border-line px-4 py-2 text-xs text-ink-4">
          <span><kbd>↑</kbd> <kbd>↓</kbd> 选择</span>
          <span class="inline-flex items-center gap-1"><kbd><CornerDownLeft :size="11" /></kbd> 打开</span>
          <span><kbd>Esc</kbd> 关闭</span>
        </div>
      </div>
    </NModal>

    <QuickBroadcastModal v-model:show="showBroadcastModal" />

    <NModal
      v-model:show="showPrefsModal"
      preset="card"
      title="个人设置"
      :style="{ width: '480px' }"
      :bordered="false"
      :segmented="{ footer: true }"
    >
      <div class="flex flex-col gap-4">
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">登录后默认进入的页面</span>
          <NSelect
            v-model:value="prefHome"
            :options="[
              ...flatNavItems.map((i) => ({ value: i.path, label: `控制台 · ${i.label}` })),
              { value: '/m', label: '移动工作台' },
            ]"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">修改登录密码</span>
          <NInput v-model:value="prefPassword" type="password" show-password-on="click" placeholder="至少 6 位，留空表示不修改" />
        </label>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <NButton @click="showPrefsModal = false">取消</NButton>
          <NButton type="primary" @click="savePreferences">保存</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
/* 外壳与原型 app.css「控制台框架」一致：顶栏 56px + 侧栏 232px 网格，主区独立滚动 */
.xh-console-shell {
  display: grid;
  grid-template-columns: var(--sidebar-w) minmax(0, 1fr);
  grid-template-rows: auto var(--topbar-h) minmax(0, 1fr);
  height: 100vh;
  background: var(--bg-app);
  transition: grid-template-columns 0.16s var(--ease);
}
.xh-console-shell.is-collapsed { grid-template-columns: var(--sidebar-collapsed-w) minmax(0, 1fr); }

.topbar {
  grid-column: 1 / -1; grid-row: 2;
  display: flex; align-items: center; gap: 16px; padding: 0 16px 0 0;
  background: var(--bg-surface); border-bottom: 1px solid var(--border); z-index: 20; min-width: 0;
}
.brand { width: var(--sidebar-w); flex: none; display: flex; align-items: center; gap: 4px; padding: 0 12px; }
.brand.collapsed { width: var(--sidebar-collapsed-w); justify-content: center; padding: 0; }

.contest-switch {
  display: flex; align-items: center; gap: 10px; min-width: 300px; max-width: 460px;
  padding: 6px 10px 6px 12px; border-radius: var(--radius-md);
  border: 1px solid var(--border); background: var(--bg-surface); cursor: pointer; color: var(--text-1);
}
.contest-switch:hover { background: var(--bg-hover); }
.contest-switch:focus-visible, .search:focus-visible, .user-menu:focus-visible, .icon-btn:focus-visible, .nav-item:focus-visible {
  outline: none; box-shadow: 0 0 0 3px var(--brand-100);
}

.search {
  display: flex; align-items: center; gap: 8px; height: 34px; padding: 0 10px; width: 320px; min-width: 0;
  border: 0; border-radius: var(--radius-md); background: var(--gray-100); color: var(--text-4); cursor: text; font-size: 14px;
}
.clock { font-family: var(--font-num); font-size: 15px; color: var(--text-2); display: flex; align-items: center; gap: 6px; }

.icon-btn {
  position: relative; width: 34px; height: 34px; flex: none; border-radius: var(--radius-md); border: 0; background: transparent;
  display: grid; place-items: center; color: var(--text-2); cursor: pointer;
}
.icon-btn:hover { background: var(--bg-hover); color: var(--text-1); }
.badge-dot {
  position: absolute; top: 4px; right: 4px; min-width: 16px; height: 16px; padding: 0 4px; border-radius: 8px;
  background: var(--danger); color: #fff; font-size: 11px; line-height: 16px; text-align: center;
  border: 2px solid #fff; box-sizing: content-box;
}

.user-menu {
  display: flex; align-items: center; gap: 8px; padding: 4px 8px 4px 4px; border: 0; background: transparent;
  border-radius: var(--radius-md); cursor: pointer; color: var(--text-1); text-align: left;
}
.user-menu:hover { background: var(--bg-hover); }
.user-menu .meta { display: flex; flex-direction: column; line-height: 1.25; }
.user-menu .meta small { color: var(--text-3); font-size: 12px; }

.sidebar {
  grid-row: 3; background: var(--bg-surface); border-right: 1px solid var(--border);
  overflow-y: auto; padding: 12px 12px 24px;
}
.sidebar.collapsed { padding: 12px 8px; }
.nav-group { margin-top: 16px; }
.nav-group:first-child { margin-top: 4px; }
.nav-group-title { font-size: 12px; color: var(--text-4); padding: 0 10px 6px; }
.nav-item {
  display: flex; align-items: center; gap: 10px; height: 36px; padding: 0 10px; border-radius: var(--radius-md);
  color: var(--text-2); font-size: 14px; transition: background 0.15s var(--ease); text-decoration: none;
}
.sidebar.collapsed .nav-item { justify-content: center; padding: 0; }
.nav-item:hover { background: var(--bg-hover); color: var(--text-1); }
.nav-item.active { background: var(--bg-selected); color: var(--brand-600); font-weight: 500; }
.nav-item .count {
  margin-left: auto; font-size: 12px; min-width: 20px; height: 18px; padding: 0 6px; border-radius: 9px;
  background: var(--gray-100); color: var(--text-2); display: grid; place-items: center;
}
.nav-item .count.danger { background: var(--danger); color: #fff; }
.nav-item .count.warn { background: var(--warn); color: #fff; }

.main { grid-row: 3; overflow-y: auto; position: relative; min-width: 0; }

.cmdk-item { color: var(--text-1); background: transparent; border: 0; cursor: pointer; }
.cmdk-item.active { background: var(--bg-hover); }

@media (max-width: 1280px) {
  .search { width: 220px; }
  .clock { display: none; }
}
@media (max-width: 1024px) {
  .search span, .search kbd, .user-menu .meta { display: none; }
  .search { width: 34px; padding: 0; justify-content: center; }
  .contest-switch { min-width: 0; }
}
</style>
