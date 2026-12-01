import * as crypto from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'

export interface NetworkPolicy {
  enforce_mode: 'disabled' | 'allowlist_enforce' | 'learning_passthrough'
  allowed_domains: string[]
  allowed_urls: string[]
  allowed_cidrs: string[]
  policy_version: number
}

export interface RegistrationSeatItem {
  seat_id: string
  seat_code: string
  room_id: string
  room_name: string
  bound: boolean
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

export interface BootstrapBundle {
  offline_continuity_invariant: boolean
  server_time_ms: number
  ntp_udp_addr: string
  local_clock_offset_ms?: number
  contest: {
    id: string
    name: string
    exam_mode: 'offline_ide' | 'web_locked'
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
    organization: string
    class_name: string
    checkin_stage: string
    oj_username: string
  }
  device_screen_qr: string
  security_policy: {
    contest_id: string
    room_id: string
    rules: Array<{ category: string; pattern: string; match_type: string; action: 'IGNORE' | 'WATCH' | 'BLOCK' }>
  }
  network_policy?: NetworkPolicy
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
  private readonly hmacKey = 'xcpc-offline-continuity-v2'

  constructor(storageDir: string) {
    fs.mkdirSync(storageDir, { recursive: true })
    this.cachePath = path.join(storageDir, 'bootstrap.cache.json')
    this.journalPath = path.join(storageDir, 'offline_events.ndjson')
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
   * Determines effective exam stage on server disconnect:
   * Never downgrades RUNNING back to a locked state on network failure, and auto-unlocks if local calibrated time reaches start_time.
   */
  public resolveResilientStage(currentStage: string, cached: BootstrapBundle | null, nowMs: number): string {
    if (currentStage === 'RUNNING') {
      return 'RUNNING'
    }
    if (cached && currentStage === 'COUNTDOWN_LOCKED' && cached.contest.start_time) {
      const startMs = Date.parse(cached.contest.start_time)
      const offset = cached.local_clock_offset_ms || 0
      if (!Number.isNaN(startMs) && nowMs + offset >= startMs) {
        return 'RUNNING'
      }
    }
    return currentStage
  }

  public appendOfflineEvent(ev: Record<string, unknown>): void {
    const line = JSON.stringify({ ...ev, cached_at: new Date().toISOString() }) + '\n'
    fs.appendFileSync(this.journalPath, line, 'utf-8')
  }

  public drainOfflineEvents(): Array<Record<string, unknown>> {
    if (!fs.existsSync(this.journalPath)) return []
    const content = fs.readFileSync(this.journalPath, 'utf-8')
    fs.unlinkSync(this.journalPath)
    return content
      .split('\n')
      .filter((l) => l.trim().length > 0)
      .map((l) => JSON.parse(l))
  }
}
