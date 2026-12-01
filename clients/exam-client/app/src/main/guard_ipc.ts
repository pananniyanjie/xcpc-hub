import * as net from 'node:net'
import { NetworkPolicy } from './local_config_store'

export interface GuardStatus {
  connected: boolean
  stage: string
  enforced: boolean
  learning: boolean
  policy_version: number
  backend: string
  proxy: string
  blocked: number
  allowed: number
  tamper_heals: number
}

/**
 * GuardIPCClient talks to the local privileged xcpc-guard-svc (127.0.0.1:19528)
 * to synchronize hub exemptions, HLS listen port, exam stage, network allowlist policy,
 * self-learning passthrough mode, and drain audit/learned-domain events.
 */
export class GuardIPCClient {
  private readonly host: string
  private readonly port: number
  private lastStatus: GuardStatus = {
    connected: false,
    stage: 'PRE_LOCKED',
    enforced: false,
    learning: false,
    policy_version: 0,
    backend: 'unavailable',
    proxy: '127.0.0.1:19530',
    blocked: 0,
    allowed: 0,
    tamper_heals: 0
  }

  constructor(addr = process.env.XCPC_GUARD_IPC_ADDR || '127.0.0.1:19528') {
    const [h, p] = addr.split(':')
    this.host = h || '127.0.0.1'
    this.port = Number(p) || 19528
  }

  public getStatus(): GuardStatus {
    return { ...this.lastStatus }
  }

  public sendCommand(line: string, timeoutMs = 2000): Promise<any | null> {
    return new Promise((resolve) => {
      const sock = net.createConnection({ host: this.host, port: this.port })
      let buf = ''
      let settled = false
      const finish = (val: any | null) => {
        if (settled) return
        settled = true
        sock.destroy()
        resolve(val)
      }

      sock.setTimeout(timeoutMs)
      sock.on('connect', () => {
        sock.write(`${line.replace(/\r?\n/g, ' ')}\n`)
      })
      sock.on('data', (chunk) => {
        buf += chunk.toString('utf-8')
        const idx = buf.indexOf('\n')
        if (idx >= 0) {
          const firstLine = buf.slice(0, idx).trim()
          try {
            const parsed = JSON.parse(firstLine)
            if (parsed && parsed.ok && typeof parsed.backend === 'string') {
              this.lastStatus = {
                connected: true,
                stage: parsed.stage || this.lastStatus.stage,
                enforced: Boolean(parsed.enforced),
                learning: Boolean(parsed.learning),
                policy_version: Number(parsed.policy_version || 0),
                backend: parsed.backend || 'none',
                proxy: parsed.proxy || this.lastStatus.proxy,
                blocked: Number(parsed.blocked || 0),
                allowed: Number(parsed.allowed || 0),
                tamper_heals: Number(parsed.tamper_heals || 0)
              }
            } else if (parsed && parsed.ok) {
              this.lastStatus.connected = true
            }
            finish(parsed)
          } catch {
            finish(null)
          }
        }
      })
      sock.on('timeout', () => {
        this.lastStatus.connected = false
        finish(null)
      })
      sock.on('error', () => {
        this.lastStatus.connected = false
        finish(null)
      })
    })
  }

  public async syncHub(serverBase: string): Promise<void> {
    try {
      const u = new URL(serverBase)
      await this.sendCommand(`HUB:${u.hostname}`)
    } catch {
      await this.sendCommand(`HUB:${serverBase}`)
    }
  }

  public async syncHlsPort(port: number): Promise<void> {
    if (port > 0) {
      await this.sendCommand(`HLS_PORT:${port}`)
    }
  }

  public async syncStage(stage: string): Promise<GuardStatus> {
    await this.sendCommand(`STAGE:${stage}`)
    return this.getStatus()
  }

  public async syncNetworkPolicy(policy: NetworkPolicy): Promise<GuardStatus> {
    const payload = JSON.stringify({
      enforce_mode: policy.enforce_mode || 'disabled',
      allowed_domains: policy.allowed_domains || [],
      allowed_urls: policy.allowed_urls || [],
      allowed_cidrs: policy.allowed_cidrs || [],
      policy_version: policy.policy_version || 0
    })
    await this.sendCommand(`POLICY_JSON:${payload}`)
    return this.getStatus()
  }

  public async setLearningMode(active: boolean): Promise<GuardStatus> {
    await this.sendCommand(`LEARNING:${active ? 'ON' : 'OFF'}`)
    return this.getStatus()
  }

  public async drainAuditEvents(): Promise<Array<{ type: string; target: string; reason: string }>> {
    const res = await this.sendCommand('DRAIN_EVENTS')
    return Array.isArray(res?.events) ? res.events : []
  }

  public async drainLearnedDomains(): Promise<string[]> {
    const res = await this.sendCommand('DRAIN_LEARNED_DOMAINS')
    return Array.isArray(res?.domains) ? res.domains : []
  }

  public async restore(): Promise<void> {
    await this.sendCommand('RESTORE')
  }
}
