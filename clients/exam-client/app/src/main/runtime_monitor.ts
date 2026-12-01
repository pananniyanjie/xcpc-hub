import { execFile } from 'node:child_process'
import * as os from 'node:os'

export interface SecurityPolicyRule {
  category: string
  pattern: string
  match_type: string
  action: 'IGNORE' | 'WATCH' | 'BLOCK'
}

export interface ProcessRuleMatch {
  action: 'IGNORE' | 'WATCH' | 'BLOCK'
  rule: SecurityPolicyRule
}

export function evaluateProcessAgainstRules(procName: string, rules: SecurityPolicyRule[]): ProcessRuleMatch | null {
  const target = (procName || '').trim().toLowerCase()
  if (!target) return null
  for (const rule of rules) {
    if (rule.category && rule.category !== 'PROCESS') continue
    const pat = (rule.pattern || '').trim().toLowerCase()
    if (!pat) continue
    const mt = (rule.match_type || 'contains').toLowerCase()
    let matched = false
    if (mt === 'exact') {
      matched = target === pat
    } else if (mt === 'prefix') {
      matched = target.startsWith(pat)
    } else {
      matched = target.includes(pat)
    }
    if (matched) {
      return { action: rule.action, rule }
    }
  }
  return null
}

export interface RuntimeMonitorAlert {
  alert_type: string
  severity: 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'
  detail: string
  video_offset_sec?: number
}

export class RuntimeProctorMonitor {
  private timer: NodeJS.Timeout | null = null
  private seenRecently = new Map<string, number>()

  constructor(
    private readonly getContext: () => {
      active: boolean
      learningActive: boolean
      rules: SecurityPolicyRule[]
      videoOffsetSec: number
    },
    private readonly onAlert: (alert: RuntimeMonitorAlert) => void
  ) {}

  public start(intervalMs = 6000): void {
    if (this.timer) return
    this.timer = setInterval(() => {
      this.tick().catch(() => {})
    }, intervalMs)
  }

  public stop(): void {
    if (this.timer) {
      clearInterval(this.timer)
      this.timer = null
    }
  }

  private shouldEmit(key: string, cooldownMs = 60000): boolean {
    const now = Date.now()
    const prev = this.seenRecently.get(key) || 0
    if (now - prev < cooldownMs) return false
    this.seenRecently.set(key, now)
    return true
  }

  public async tick(): Promise<void> {
    const ctx = this.getContext()
    if (!ctx.active || ctx.learningActive) return
    if (!ctx.rules || ctx.rules.length === 0) return

    const procs = await listRunningProcesses()
    for (const p of procs) {
      const m = evaluateProcessAgainstRules(p, ctx.rules)
      if (!m || m.action === 'IGNORE') continue

      if (m.action === 'BLOCK') {
        terminateProcessBestEffort(p)
        if (this.shouldEmit(`BLOCK:${p}`)) {
          this.onAlert({
            alert_type: 'BLOCKED_PROCESS',
            severity: 'HIGH',
            detail: `已强制终止违规进程: ${p} (规则: ${m.rule.pattern})`,
            video_offset_sec: ctx.videoOffsetSec
          })
        }
      } else if (m.action === 'WATCH') {
        if (this.shouldEmit(`WATCH:${p}`)) {
          this.onAlert({
            alert_type: 'WATCH_PROCESS',
            severity: 'MEDIUM',
            detail: `检测到关注进程运行: ${p} (规则: ${m.rule.pattern})`,
            video_offset_sec: ctx.videoOffsetSec
          })
        }
      }
    }
  }
}

function listRunningProcesses(): Promise<string[]> {
  return new Promise((resolve) => {
    const isWin = os.platform() === 'win32'
    const cmd = isWin ? 'tasklist' : 'ps'
    const args = isWin ? ['/FO', 'CSV', '/NH'] : ['-eo', 'comm']
    execFile(cmd, args, { timeout: 3000, windowsHide: true }, (err, stdout) => {
      if (err || !stdout) {
        resolve([])
        return
      }
      const names = new Set<string>()
      for (const line of stdout.split(/\r?\n/)) {
        const trimmed = line.trim()
        if (!trimmed) continue
        if (isWin) {
          const firstCol = trimmed.split(',')[0]?.replace(/^"|"$/g, '').trim()
          if (firstCol) names.add(firstCol)
        } else {
          names.add(trimmed)
        }
      }
      resolve(Array.from(names))
    })
  })
}

function terminateProcessBestEffort(procName: string): void {
  const isWin = os.platform() === 'win32'
  try {
    if (isWin) {
      execFile('taskkill', ['/F', '/IM', procName], { timeout: 2000, windowsHide: true }, () => {})
    } else {
      execFile('pkill', ['-9', '-f', procName], { timeout: 2000 }, () => {})
    }
  } catch {
    // Best-effort process termination
  }
}
