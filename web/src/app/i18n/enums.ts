/**
 * Unified Chinese Enum Dictionary & Formatting Utilities (Doc 11 §3 & §5, G-02).
 * Direct rendering of raw uppercase enum codes in UI is strictly prohibited.
 */

export const STAGE_LABELS: Record<string, string> = {
  PREP: '筹备中',
  FREE_MODE: '准备期',
  SEAT_REGISTRATION: '机位登记',
  PRE_LOCKED: '待检录',
  ARRIVAL_CHECKIN: '到位检录',
  IDENTITY_VERIFY: '身份核验',
  NOTICE_READING: '阅读须知',
  COUNTDOWN_LOCKED: '即将开始',
  RUNNING: '进行中',
  FROZEN: '已封榜',
  PAUSED_LOCKED: '已暂停',
  ENDED_LOCKED: '已结束',
  THAWED: '已揭榜',
}

export const STAGE_TONES: Record<string, 'ok' | 'warn' | 'danger' | 'info' | 'frozen' | 'prep' | 'purple'> = {
  PREP: 'prep',
  FREE_MODE: 'prep',
  SEAT_REGISTRATION: 'info',
  PRE_LOCKED: 'prep',
  ARRIVAL_CHECKIN: 'info',
  IDENTITY_VERIFY: 'info',
  NOTICE_READING: 'info',
  COUNTDOWN_LOCKED: 'warn',
  RUNNING: 'ok',
  FROZEN: 'frozen',
  PAUSED_LOCKED: 'danger',
  ENDED_LOCKED: 'prep',
  THAWED: 'purple',
}

export const CONTROL_MODE_LABELS: Record<string, string> = {
  FREE: '准备期',
  AUTO: '按时间表自动',
  MANUAL: '手动推进',
}

export const BALLOON_SIGNOFF_LABELS: Record<string, string> = {
  MANUAL_SIGN: '扫码签收',
  AUTO_SIGN_ON_PRINT: '打印即完成',
}

export const BALLOON_STATUS_LABELS: Record<string, string> = {
  PENDING: '待打印',
  PRINTED: '待派送',
  CLAIMED: '派送中',
  DELIVERED: '已送达',
}

export const PRINT_STATUS_LABELS: Record<string, string> = {
  QUEUED: '排队',
  PRINTING: '打印中',
  PRINTED: '已打印',
  DELIVERED: '已送达',
  REJECTED: '失败',
  FAILED: '失败',
}

export const ALERT_STATUS_LABELS: Record<string, string> = {
  OPEN: '待研判',
  ACKNOWLEDGED: '关注中',
  CONFIRMED_CHEAT: '已确认违规',
  DISMISSED: '已忽略',
}

export const ALERT_SEVERITY_LABELS: Record<string, string> = {
  CRITICAL: '高危',
  HIGH: '较高',
  WARN: '可疑',
  WATCH: '可疑',
  INFO: '提示',
}

export const POLICY_ACTION_LABELS: Record<string, string> = {
  IGNORE: '忽略',
  WATCH: '关注',
  BLOCK: '阻止',
  UNTAGGED: '未标注',
}

export const POLICY_MODE_LABELS: Record<string, string> = {
  MANDATORY: '严格白名单',
  AUDIT_ONLY: '仅记录',
  DISABLED: '关闭',
}

export const COMMAND_ACTION_LABELS: Record<string, string> = {
  LOCK_SCREEN: '锁屏',
  UNLOCK_SCREEN: '解除锁屏',
  SEND_MESSAGE: '发送消息',
  STAFF_MESSAGE: '发送消息',
  SCREENSHOT: '截取屏幕',
  REFRESH_CONFIG: '刷新配置',
  RESTART_CLIENT: '重启客户端',
  FORCE_HOT_UPDATE: '更新到最新版本',
  FORCE_UPDATE: '强制更新',
  REBOOT_OS: '重启计算机',
  SHUTDOWN_OS: '关机',
  UPDATE_NETWORK_POLICY: '切换网络策略',
  TEMP_ALLOW_DOMAIN: '临时放行网站',
  SET_SCENE: '切换场景',
  TOGGLE_FEATURE: '调整功能',
  UNBIND_AND_LOCK: '解绑机位',
  SET_STAGE: '推进阶段',
  SET_EXAM_STAGE: '推进阶段',
  EXTEND_TIME: '延长比赛',
  PING: '连通检测',
}

export const COMMAND_RECEIPT_LABELS: Record<string, string> = {
  PENDING: '发送中',
  SENT: '已发出',
  DELIVERED: '已送达',
  EXECUTED: '已执行',
  FAILED: '失败',
  WAITING_ONLINE: '等待上线',
  SKIPPED: '已跳过',
}

export const TICKET_CATEGORY_LABELS: Record<string, string> = {
  IDENTITY_ISSUE: '身份或机位核实',
  HARDWARE_FAULT: '设备故障',
  PERIPHERAL_SWAP: '外设更换',
  LEAVE_SEAT: '离座登记',
  PAPER_PEN: '文具与草稿纸',
  TECH_HELP: '技术求助',
  OTHER: '其他问题',
}

export const TICKET_STATUS_LABELS: Record<string, string> = {
  OPEN: '待接单',
  CLAIMED: '处理中',
  RESOLVED: '已完成',
}

export const BROADCAST_LEVEL_LABELS: Record<string, string> = {
  INFO: '普通',
  WARN: '重要',
  URGENT: '紧急',
}

export const VISUAL_MODE_LABELS: Record<string, string> = {
  ORG_LOGO: '校徽',
  TEAM_AVATAR: '队伍头像',
  SITE_PHOTO: '现场照片',
  BADGE_AND_PHOTO: '校徽 + 现场照',
}

export const SEAT_STATUS_LABELS: Record<string, string> = {
  normal: '比赛机',
  spare: '备用机',
  broken: '停用',
  disabled: '停用',
}

export const DEVICE_TYPE_LABELS: Record<string, string> = {
  exam: '考试机',
  balloon_printer: '气球打印站',
  code_printer: '代码打印站',
  screen: '赛场大屏',
  command: '指挥大屏',
  presentation: '展示端',
  rider: '移动设备',
}

export const JUDGEMENT_LABELS: Record<string, string> = {
  AC: '通过',
  WA: '答案错误',
  TLE: '运行超时',
  MLE: '内存超限',
  RE: '运行错误',
  CE: '编译错误',
  OLE: '输出超限',
  PE: '格式错误',
  PENDING: '评测中',
}

export const PENALTY_VERDICT_LABELS: Record<string, string> = {
  normal: '正常',
  warning: '警告',
  no_award: '取消评奖资格',
  disqualified: '取消比赛资格',
  revoked: '已撤销裁定',
}

export const SCREEN_SCENE_LABELS: Record<string, string> = {
  idle: '待机画面',
  seat_map: '寻座地图',
  countdown: '开赛倒计时',
  scoreboard: '实时榜单',
  frozen: '封榜画面',
  broadcast: '广播插播',
  resolver: '滚榜揭晓',
  ceremony: '颁奖典礼',
  external_resolver: '交由外部滚榜',
  command: '指挥大屏',
}

export function stageLabel(code?: string): string {
  if (!code) return '筹备中'
  return STAGE_LABELS[code] || '准备中'
}

export function commandLabel(code?: string): string {
  if (!code) return '操作指令'
  return COMMAND_ACTION_LABELS[code] || '设备指令'
}

export function judgementLabel(code?: string): string {
  if (!code) return '评测中'
  return JUDGEMENT_LABELS[code] || '未通过'
}

/** Relative time per Doc 11 §5 */
export function formatRelativeTime(iso?: string, nowMs = Date.now()): string {
  if (!iso) return '—'
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return '—'
  const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000))
  if (diffSec < 60) return '刚刚'
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`
  const d = new Date(ts)
  const now = new Date(nowMs)
  const hhmm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (d.toDateString() === now.toDateString()) return `今天 ${hhmm}`
  return `${d.getMonth() + 1}月${d.getDate()}日 ${hhmm}`
}

export function formatDateTimeCN(iso?: string): string {
  if (!iso) return '—'
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return '—'
  const d = new Date(ts)
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export function formatDurationClock(sec: number): string {
  const s = Math.max(0, Math.floor(sec))
  const hh = String(Math.floor(s / 3600)).padStart(2, '0')
  const mm = String(Math.floor((s % 3600) / 60)).padStart(2, '0')
  const ss = String(s % 60).padStart(2, '0')
  return `${hh}:${mm}:${ss}`
}

export function formatDurationHuman(sec: number): string {
  const totalMin = Math.max(0, Math.round(sec / 60))
  const h = Math.floor(totalMin / 60)
  const m = totalMin % 60
  if (h > 0 && m > 0) return `${h} 小时 ${m} 分钟`
  if (h > 0) return `${h} 小时`
  return `${m} 分钟`
}

export function formatNumber(n?: number): string {
  if (n === undefined || n === null || Number.isNaN(n)) return '0'
  return n.toLocaleString('zh-CN')
}
