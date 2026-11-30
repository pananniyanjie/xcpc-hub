export type UserRole =
  | 'admin'
  | 'staff'
  | 'proctor'
  | 'coach'
  | 'team'
  | 'balloon'
  | 'presAdmin'
  | 'presentation'
  | 'public'

export interface AuthSession {
  id?: string
  username: string
  role: UserRole | string
  contest_id: string
  org_id: string
  team_id: string
  room_scopes?: string[]
  display_name: string
  token: string
}

export interface ContestAdminItem {
  id: string
  short_code: string
  name: string
  mode: 'school' | 'multi_school' | string
  exam_mode: string
  upstream_type: 'zjyycoj' | 'domjudge' | string
  start_time: string
  duration_sec: number
  freeze_duration_sec: number
  penalty_minutes: number
  exam_stage: string
  balloon_signoff_mode: 'MANUAL_SIGN' | 'AUTO_SIGN_ON_PRINT' | string
  balloon_print_paused: boolean
  resolver_visual_mode: ResolverVisualMode | string
  banner_url: string
  statement_pdf_url: string
}

export type ResolverVisualMode =
  | 'ORG_LOGO'
  | 'TEAM_AVATAR'
  | 'SITE_PHOTO'
  | 'BADGE_AND_PHOTO'

export interface ProblemItem {
  id: string
  label: string
  name: string
  ordinal: number
  rgb: string
  color: string
  time_limit?: number
}

export interface ScoreboardProblemCell {
  problem_id: string
  num_judged: number
  num_pending: number
  solved: boolean
  time?: number
  first_to_solve?: boolean
}

export interface ScoreboardRow {
  rank: number
  team_id: string
  score: {
    num_solved: number
    total_time: number
  }
  problems: ScoreboardProblemCell[]
}

export interface ContestStateObj {
  started: string | null
  frozen: string | null
  ended: string | null
  thawed: string | null
  finalized: string | null
  end_of_updates?: string | null
}

export interface ScoreboardPayload {
  time: string
  contest_time: string
  state: ContestStateObj | null
  rows: ScoreboardRow[]
}

export interface CLICSTeamItem {
  id: string
  icpc_id: string
  label: string
  name: string
  display_name: string
  organization_id?: string
  group_ids: string[]
  hidden: boolean
  avatar_url?: string
  site_photo_url?: string
  photo?: Array<{ href: string; filename: string; mime: string }>
  location?: {
    x: number
    y: number
    z: number
    description: string
  }
  desktop?: Array<{ href: string; filename: string; mime: string }>
}

export interface VectorElement {
  type: 'podium' | 'door' | 'aisle' | 'wall' | string
  x: number
  y: number
  w: number
  h: number
  label: string
}

export interface RoomItem {
  id: string
  building_id: string
  name: string
  floor_z: number
  width_px: number
  height_px: number
  rows_hint: number
  cols_hint: number
  vector_elements: VectorElement[]
  print_paused: boolean
}

export interface SeatItem {
  seat_id: string
  room_id: string
  room_name: string
  seat_code: string
  row_idx: number
  col_idx: number
  pos_x: number
  pos_y: number
  bound_ip: string
  status: 'normal' | 'spare' | 'broken' | string
  team_id: string
  team_name: string
  organization: string
  checkin_stage: string
  device_id: string
  device_status: 'online' | 'offline' | string
}

export interface SeatLocateResult {
  team_id: string
  team_name: string
  display_name: string
  organization: string
  class_name: string
  seat_id: string
  seat_code: string
  pos_x: number
  pos_y: number
  room_id: string
  room_name: string
  room_width: number
  room_height: number
  vector_elements: VectorElement[]
}

export interface BalloonTask {
  id: string
  contest_id: string
  submission_id: string
  team_id: string
  team_name: string
  organization: string
  problem_id: string
  problem_label: string
  rgb: string
  color_name: string
  room_id: string
  room_name: string
  seat_code: string
  is_first_blood: boolean
  status: 'PENDING' | 'PRINTED' | 'DELIVERED' | string
  rider_id: string
  reprint_count: number
  is_reprint: boolean
  scan_code: string
  created_at: string
  printed_at: string
  delivered_at: string
}

export interface ReceiptTemplate {
  header_title: string
  sub_title: string
  paper_width_mm: 58 | 80 | number
  seat_font_scale: number
  show_org_and_team: boolean
  show_first_blood: boolean
  show_qrcode: boolean
  show_barcode: boolean
  footer_text: string
}

export interface CodePrintJob {
  id: string
  team_id: string
  room_id: string
  room_name: string
  seat_code: string
  filename: string
  language: string
  page_count: number
  status: 'QUEUED' | 'PRINTED' | 'DELIVERED' | string
  reprint_count: number
  scan_code: string
  pdf_url: string
  created_at: string
}

export interface ProctorAlert {
  id: string
  room_id: string
  seat_code: string
  team_id: string
  device_id: string
  severity: 'CRITICAL' | 'HIGH' | 'WARN' | 'INFO' | string
  alert_type: string
  title: string
  detail: Record<string, unknown>
  screenshot_url: string
  video_offset_sec: number
  hit_count: number
  status: 'OPEN' | 'ACKNOWLEDGED' | 'CONFIRMED_CHEAT' | 'DISMISSED' | string
  hls_stream_url: string
  created_at: string
}

export interface HelpdeskTicket {
  id: string
  room_id: string
  seat_code: string
  team_id: string
  category: string
  message: string
  status: 'OPEN' | 'RESOLVED' | string
  assignee: string
  created_at: string
}

export interface LearningSample {
  id: string
  room_id: string
  category: 'PROCESS' | 'FILE' | 'WEB' | string
  fingerprint: string
  display_value: string
  signer_or_parent: string
  sha256: string
  hit_count: number
  device_count: number
  tag_status: 'UNTAGGED' | 'IGNORE' | 'WATCH' | 'BLOCK' | string
  last_seen_at: string
}

export interface PhotoChecklistItem {
  team_id: string
  team_name: string
  organization: string
  unfrozen_rank: number
  solved_count: number
  seat_code: string
  room_id: string
  room_name: string
  pos_x: number
  pos_y: number
  avatar_url: string
  photo_url: string
  has_photo: boolean
}

export interface DeviceItem {
  client_id: string
  client_type: 'exam' | 'balloon_printer' | 'code_printer' | 'screen' | 'command' | 'rider' | string
  name: string
  ip_addr: string
  room_id: string
  seat_id: string
  seat_code: string
  contest_id: string
  version: string
  hls_stream_url: string
  status: 'online' | 'offline' | string
  telemetry: Record<string, unknown>
  last_seen_at: string
}

export interface AwardRuleSpec {
  scheme: 'MEDAL' | 'PRIZE'
  use_percentage: boolean
  tier1_quota: number
  tier2_quota: number
  tier3_quota: number
  honorable_quota: number
  max_teams_per_org: number
  require_at_least_1ac: boolean
  include_special: boolean
  teams_per_slide: number
  resolver_visual_mode: ResolverVisualMode
}

export interface CeremonyTeamItem {
  team_id: string
  team_name: string
  organization: string
  org_logo_url: string
  avatar_url: string
  site_photo_url: string
  coach_name: string
  members: string[]
  seat_code: string
}

export interface CeremonySlide {
  award_id: string
  citation: string
  award_tier: string
  batch_index: number
  batch_total: number
  teams: CeremonyTeamItem[]
}

export interface CommandCenterPayload {
  contest_id: string
  server_time_ms: number
  contest_view: {
    total_teams: number
    checked_in_teams: number
    total_submissions: number
    total_ac: number
    balloon_pending: number
    balloon_delivered: number
    print_queued: number
    print_completed: number
    top_standings: ScoreboardRow[]
  }
  system_view: {
    uptime_sec: number
    ntp_status: Record<string, unknown>
    cds_feed_subscribers: number
    adapter_statuses: unknown
    online_exam_clients: number
    online_printer_clients: number
    online_screen_clients: number
    p2p_metrics: Record<string, unknown>
  }
  proctor_view: {
    open_alerts: number
    critical_alerts: number
    open_help_tickets: number
    active_hls_feeds: number
  }
}

export interface CatalogItem {
  app_id: string
  name: string
  role: string
  desc: string
  cmd_flag: string
}

/**
 * 8-direction black outline text-shadow so white problem labels stay razor-sharp
 * on ANY balloon RGB color (including pure white #FFFFFF, yellow #FACC15, or dark #111827).
 */
export const EIGHT_WAY_BLACK_OUTLINE =
  '-1.5px -1.5px 0 #000, 1.5px -1.5px 0 #000, -1.5px 1.5px 0 #000, 1.5px 1.5px 0 #000, 0 -1.8px 0 #000, 0 1.8px 0 #000, -1.8px 0 0 #000, 1.8px 0 0 #000'

export const CHECKIN_STAGES: Array<{ code: string; label: string; step: number }> = [
  { code: 'PRE_LOCKED', label: '1. 待机锁屏', step: 1 },
  { code: 'ARRIVAL_CHECKIN', label: '2. 到位检录', step: 2 },
  { code: 'NOTICE_READING', label: '3. 须知阅读', step: 3 },
  { code: 'IDENTITY_VERIFY', label: '4. 身份核验', step: 4 },
  { code: 'COUNTDOWN_LOCKED', label: '5. 倒计时就绪', step: 5 },
  { code: 'RUNNING', label: '6. 比赛进行中', step: 6 },
  { code: 'ENDED_LOCKED', label: '7. 收卷完赛', step: 7 },
]

export const CONTEST_STAGE_OPTIONS: Array<{ code: string; label: string; tone: string }> = [
  { code: 'PRE_LOCKED', label: '锁屏检录 (PRE_LOCKED)', tone: 'slate' },
  { code: 'COUNTDOWN_LOCKED', label: '倒计时锁定 (COUNTDOWN)', tone: 'amber' },
  { code: 'RUNNING', label: '正式开赛 (RUNNING)', tone: 'emerald' },
  { code: 'FROZEN', label: '封榜冲刺 (FROZEN)', tone: 'sky' },
  { code: 'PAUSED_LOCKED', label: '紧急暂停锁屏 (PAUSED)', tone: 'rose' },
  { code: 'ENDED_LOCKED', label: '收卷结束 (ENDED)', tone: 'indigo' },
  { code: 'THAWED', label: '解冻终榜 (THAWED)', tone: 'amber' },
]

export const VISUAL_MODE_OPTIONS: Array<{
  mode: ResolverVisualMode
  title: string
  desc: string
}> = [
  { mode: 'ORG_LOGO', title: '高校校徽 (ORG_LOGO)', desc: '标准矢量校徽或自定义院校徽标' },
  { mode: 'TEAM_AVATAR', title: '队伍头像 (TEAM_AVATAR)', desc: '报名上传的个性队伍头像' },
  { mode: 'SITE_PHOTO', title: '现场实景照 (SITE_PHOTO)', desc: '摄影中心按机位实拍的冲奖现场大图' },
  { mode: 'BADGE_AND_PHOTO', title: '校徽+实景双拼 (BADGE_AND_PHOTO)', desc: '左角悬浮校徽 + 高清比赛现场实景照' },
]

export function getCheckinStep(stage: string): number {
  const found = CHECKIN_STAGES.find((s) => s.code === stage)
  return found ? found.step : 1
}

export function getCheckinLabel(stage: string): string {
  const found = CHECKIN_STAGES.find((s) => s.code === stage)
  return found ? found.label : stage || '1. 待机锁屏'
}

export function formatHMS(totalSeconds: number): string {
  const abs = Math.max(0, Math.floor(Math.abs(totalSeconds)))
  const h = Math.floor(abs / 3600)
  const m = Math.floor((abs % 3600) / 60)
  const s = abs % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(h)}:${pad(m)}:${pad(s)}`
}

export function formatTimeShort(iso?: string): string {
  if (!iso) return '--:--:--'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleTimeString('zh-CN', { hour12: false })
}
