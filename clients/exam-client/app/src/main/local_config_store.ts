import * as crypto from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import type { CookieSessionState } from './cookie_audit'

type QueuedOfflineEvent = Record<string, unknown> & { event_key: string }
const OFFLINE_BATCH_LIMIT = 500

export interface NetworkPolicy {
  enforce_mode: 'MANDATORY' | 'AUDIT_ONLY' | 'DISABLED'
  enforce_backend?: 'auto' | 'firewall' | 'mihomo'
  allowed_domains: string[]
  allowed_urls: string[]
  allowed_cidrs: string[]
  dom_check?: {
    enabled?: boolean
    selectors?: string[]
    match_fields?: string[]
  }
  policy_version: number
}

export interface RegistrationSeatItem {
  seat_id: string
  seat_code: string
  room_id: string
  room_name: string
  is_bound: boolean
  device_id?: string
  team_id?: string
  team_name?: string
  organization?: string
  class_name?: string
  members?: string[]
}

export interface RegistrationSeatsSnapshot {
  contest_id: string
  unbound: RegistrationSeatItem[]
  bound: RegistrationSeatItem[]
  total: number
  bound_count: number
}

export interface ClientUIConfig {
  show_avatar: boolean
  show_qr: boolean
  show_contestant_info: boolean
  enable_overview?: boolean
  enable_statements?: boolean
  enable_print?: boolean
  enable_helpdesk?: boolean
  default_home_url?: string
  theme?: 'light' | 'dark'
}

export interface BootstrapBundle {
  offline_continuity_invariant: boolean
  server_time_ms: number
  ntp_udp_addr: string
  local_clock_offset_ms?: number
  local_server_base?: string
  client_admin_pin?: string
  maintenance_pin_sha256?: string
  effective_stage?: string
  contest: {
    id: string
    name: string
    exam_mode: 'offline_ide' | 'web_locked'
    control_mode?: 'FREE' | 'AUTO' | 'MANUAL'
    start_time: string
    duration_sec: number
    freeze_duration_sec: number
    exam_stage: string
    banner_url: string
    statement_pdf_url: string
    notice_markdown: string
    verify_fields: string[]
  }
  seat_binding: null | {
    seat_id: string
    seat_code: string
    room_id: string
    room_name: string
    team_id: string
    team_name: string
    exam_no?: string
    student_no?: string
    contestant_name?: string
    gender?: string
    organization: string
    class_name: string
    checkin_stage: string
    oj_username: string
    avatar_url?: string
  }
  device_screen_qr: string
  security_policy: {
    contest_id: string
    room_id: string
    rules: Array<{ category: string; pattern: string; match_type: string; action: 'IGNORE' | 'WATCH' | 'BLOCK' }>
  }
  network_policy?: NetworkPolicy
  client_ui_config?: ClientUIConfig
  registration_seats?: RegistrationSeatsSnapshot
}

/**
 * LocalConfigStore enforces Invariant #1:
 * "学生顺利完成考试为第一要务" — All configuration pulled from central server is persisted locally with HMAC verification.
 * If the central server crashes or becomes unreachable during the exam, active students are NEVER interrupted or locked out.
 */
export class LocalConfigStore {
  private readonly cachePath: string
  private readonly journalPath: string
  private readonly cookieSessionPath: string
  private readonly tokenPath: string
  private readonly hmacKey = 'xcpc-offline-continuity-v2'
  private offlineFlush: Promise<void> | null = null

  constructor(storageDir: string) {
    fs.mkdirSync(storageDir, { recursive: true })
    this.cachePath = path.join(storageDir, 'bootstrap.cache.json')
    this.journalPath = path.join(storageDir, 'offline_events.ndjson')
    this.cookieSessionPath = path.join(storageDir, 'cookie_session.json')
    this.tokenPath = path.join(storageDir, 'device.token')
  }

  /** 设备凭据：服务器在首次连接时签发，上传录像等设备接口用它证明身份。 */
  public saveDeviceToken(token: string): void {
    fs.writeFileSync(this.tokenPath, token, 'utf-8')
  }

  public loadDeviceToken(): string {
    try {
      return fs.readFileSync(this.tokenPath, 'utf-8').trim()
    } catch {
      return ''
    }
  }

  public saveBootstrap(bundle: BootstrapBundle): void {
    const payload = JSON.stringify(bundle)
    const sig = crypto.createHmac('sha256', this.hmacKey).update(payload).digest('hex')
    fs.writeFileSync(this.cachePath, JSON.stringify({ sig, bundle }, null, 2), 'utf-8')
  }

  public loadBootstrap(): BootstrapBundle | null {
    if (!fs.existsSync(this.cachePath)) return null
    try {
      const raw = JSON.parse(fs.readFileSync(this.cachePath, 'utf-8'))
      const expected = crypto.createHmac('sha256', this.hmacKey).update(JSON.stringify(raw.bundle)).digest('hex')
      if (expected !== raw.sig) return null
      return raw.bundle as BootstrapBundle
    } catch {
      return null
    }
  }

  /**
   * Automatically infers the client's effective stage from control_mode (FREE / AUTO / MANUAL),
   * calibrated wall-clock schedule, special modes, and student's own login progression.
   * Works identically both online and offline!
   */
  public resolveResilientStage(currentStage: string, cached: BootstrapBundle | null, nowMs: number): string {
    if (!cached) return currentStage

    const contestStage = cached.contest.exam_stage || ''
    // 1. Special modes always take precedence
    if (contestStage === 'SEAT_REGISTRATION' || contestStage === 'PAUSED_LOCKED') {
      return contestStage
    }
    if (currentStage === 'SEAT_REGISTRATION' || currentStage === 'PAUSED_LOCKED') {
      return currentStage
    }

    const ctrlMode = (cached.contest.control_mode || 'AUTO').toUpperCase()
    // 2. FREE mode: clients remain unlocked & free to connect/disconnect
    if (ctrlMode === 'FREE') {
      return 'FREE_MODE'
    }

    const offset = cached.local_clock_offset_ms || 0
    const calNow = nowMs + offset
    const startMs = cached.contest.start_time ? Date.parse(cached.contest.start_time) : NaN
    const durMs = (cached.contest.duration_sec || 14400) * 1000
    const endMs = !Number.isNaN(startMs) ? startMs + durMs : NaN

    // 3. AUTO mode: schedule + user login progression drive transitions automatically
    if (ctrlMode === 'AUTO' && !Number.isNaN(startMs)) {
      if (!Number.isNaN(endMs) && calNow >= endMs) {
        return 'ENDED_LOCKED'
      }
      if (calNow >= startMs) {
        // Auto-unlock the instant countdown reaches 0, and NEVER lock active RUNNING student!
        if (currentStage === 'RUNNING' || currentStage === 'COUNTDOWN_LOCKED') {
          return 'RUNNING'
        }
        // Late student who hasn't finished login stays on their login flow until verified
        return currentStage === 'FREE_MODE' ? 'PRE_LOCKED' : currentStage
      }
      // Before start_time: logged-in student sees countdown; unlogged-in sees Banner+Seat lock screen
      if (currentStage === 'COUNTDOWN_LOCKED' || currentStage === 'RUNNING') {
        return 'COUNTDOWN_LOCKED'
      }
      return currentStage === 'FREE_MODE' ? 'PRE_LOCKED' : currentStage
    }

    // 4. MANUAL / fallback: never downgrade active RUNNING on network outage
    if (currentStage === 'RUNNING') {
      return 'RUNNING'
    }
    if (currentStage === 'COUNTDOWN_LOCKED' && !Number.isNaN(startMs) && calNow >= startMs) {
      return 'RUNNING'
    }
    return currentStage
  }

  public loadCookieSession(): CookieSessionState | null {
    try {
      const state = JSON.parse(fs.readFileSync(this.cookieSessionPath, 'utf-8'))
      if (typeof state?.scope === 'string' && typeof state.sessionHash === 'string' &&
          typeof state.accountHash === 'string' && typeof state.hasSessionCookie === 'boolean' &&
          typeof state.signedIn === 'boolean') {
        return state
      }
    } catch {
      // A missing or damaged cache is rebuilt from the browser's current session.
    }
    return null
  }

  public saveCookieSession(state: CookieSessionState | null): void {
    this.replaceFile(this.cookieSessionPath, JSON.stringify(state))
  }

  public appendOfflineEvent(ev: Record<string, unknown>): void {
    const line = JSON.stringify({
      ...ev,
      event_key: ev.event_key || crypto.randomUUID(),
      cached_at: ev.cached_at || new Date().toISOString()
    }) + '\n'
    fs.appendFileSync(this.journalPath, line, 'utf-8')
  }

  public flushOfflineEvents(sendBatch: (items: QueuedOfflineEvent[]) => Promise<void>): Promise<void> {
    if (!this.offlineFlush) {
      this.offlineFlush = this.sendOfflineEvents(sendBatch).finally(() => { this.offlineFlush = null })
    }
    return this.offlineFlush
  }

  private async sendOfflineEvents(sendBatch: (items: QueuedOfflineEvent[]) => Promise<void>): Promise<void> {
    while (fs.existsSync(this.journalPath)) {
      const content = fs.readFileSync(this.journalPath, 'utf-8')
      const lines = content.split('\n').slice(0, OFFLINE_BATCH_LIMIT)
      const items: QueuedOfflineEvent[] = []
      for (const line of lines) {
        try {
          const item = JSON.parse(line)
          if (!item || typeof item !== 'object' || Array.isArray(item)) continue
          const eventKey = item.event_key || crypto.createHash('sha256').update(line).digest('hex')
          items.push({ ...item, event_key: String(eventKey) })
        } catch {
          // A partial journal line should not block the remaining events.
        }
      }

      if (items.length > 0) await sendBatch(items)
      // An event may have been appended while the batch was in flight.
      const consumed = Math.min(content.length, lines.join('\n').length + 1)
      const remainder = fs.readFileSync(this.journalPath, 'utf-8').slice(consumed)
      if (!remainder) {
        fs.unlinkSync(this.journalPath)
        return
      }
      this.replaceFile(this.journalPath, remainder)
    }
  }

  private replaceFile(filePath: string, contents: string): void {
    const tempPath = filePath + '.tmp'
    fs.writeFileSync(tempPath, contents, 'utf-8')
    fs.renameSync(tempPath, filePath)
  }
}
