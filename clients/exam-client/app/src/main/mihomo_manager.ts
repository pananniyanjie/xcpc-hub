import { ChildProcess, spawn, spawnSync } from 'node:child_process'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as net from 'node:net'
import * as os from 'node:os'
import * as path from 'node:path'
import { NetworkPolicy } from './local_config_store'

const WINDOWS_INTERNET_SETTINGS = 'HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings'

export interface MihomoStatus {
  active: boolean
  enforcing: boolean
  learning: boolean
  engine: 'mihomo_core' | 'mihomo_builtin_proxy' | 'stopped'
  proxy_addr: string
  system_proxy_locked: boolean
  policy_version: number
  blocked: number
  allowed: number
  tamper_heals: number
}

interface ProxySnapshot {
  proxy_enable: string
  proxy_server: string
  proxy_override: string
}

export function stripPort(hostPort: string): string {
  const s = (hostPort || '').trim()
  if (!s) return ''
  if (s.startsWith('[')) {
    const idx = s.indexOf(']')
    return idx > 0 ? s.slice(1, idx).toLowerCase() : s.toLowerCase()
  }
  const parts = s.split(':')
  if (parts.length === 2) return parts[0].toLowerCase()
  return s.toLowerCase()
}

export function extractHostFromUrl(rawUrl: string): string {
  try {
    const u = new URL(rawUrl.trim())
    return u.hostname.toLowerCase()
  } catch {
    const m = rawUrl.trim().match(/^[a-z]+:\/\/([^/:]+)/i)
    return m ? m[1].toLowerCase() : ''
  }
}

export function domainMatchesPattern(host: string, pattern: string): boolean {
  const h = stripPort(host)
  const p = (pattern || '').trim().toLowerCase()
  if (!h || !p) return false
  if (p.startsWith('*.')) {
    const suffix = p.slice(2)
    return Boolean(suffix) && (h === suffix || h.endsWith(`.${suffix}`))
  }
  return h === p
}

export interface MihomoRuleInput {
  listenPort: number
  hubHost: string
  stage: string
  learning: boolean
  policy: NetworkPolicy | null
  extraUrls?: string[]
}

export function isPolicyActivelyBlocking(input: {
  stage: string
  learning: boolean
  policy: NetworkPolicy | null
}): boolean {
  if (input.learning) return false
  const mode = (input.policy?.enforce_mode || 'MANDATORY').toUpperCase()
  if (mode !== 'MANDATORY') return false
  return !['FREE_MODE', 'SEAT_REGISTRATION', 'ENDED_LOCKED'].includes(input.stage)
}

/**
 * Builds a complete, standards-compliant Mihomo (Clash.Meta) YAML configuration
 * enforcing strict domain/URL/CIDR allowlisting with final MATCH,REJECT in MANDATORY mode.
 */
export function buildMihomoConfigYaml(input: MihomoRuleInput): string {
  const blocking = isPolicyActivelyBlocking(input)
  const domains = new Set<string>()
  const suffixes = new Set<string>()
  const cidrs = new Set<string>(['127.0.0.0/8'])

  const addDomainPattern = (raw: string) => {
    const clean = (raw || '').trim().toLowerCase()
    if (!clean) return
    if (clean.startsWith('*.')) {
      const sfx = clean.slice(2).replace(/[^a-z0-9.-]/g, '')
      if (sfx) suffixes.add(sfx)
    } else {
      const host = stripPort(clean).replace(/[^a-z0-9.-]/g, '')
      if (host) domains.add(host)
    }
  }

  const hub = stripPort(input.hubHost)
  if (hub) {
    if (/^\d+\.\d+\.\d+\.\d+$/.test(hub)) {
      cidrs.add(`${hub}/32`)
    } else {
      domains.add(hub)
    }
  }

  for (const d of input.policy?.allowed_domains || []) addDomainPattern(d)
  for (const u of [...(input.policy?.allowed_urls || []), ...(input.extraUrls || [])]) {
    const h = extractHostFromUrl(u)
    if (h) {
      if (/^\d+\.\d+\.\d+\.\d+$/.test(h)) cidrs.add(`${h}/32`)
      else addDomainPattern(h)
    }
  }
  for (const c of input.policy?.allowed_cidrs || []) {
    const trimmed = (c || '').trim()
    if (/^\d+\.\d+\.\d+\.\d+(\/\d{1,2})?$/.test(trimmed)) {
      cidrs.add(trimmed.includes('/') ? trimmed : `${trimmed}/32`)
    }
  }

  const rules: string[] = ['  - DOMAIN,localhost,DIRECT']
  for (const c of cidrs) {
    rules.push(`  - IP-CIDR,${c},DIRECT,no-resolve`)
  }
  for (const d of domains) {
    rules.push(`  - DOMAIN,${d},DIRECT`)
  }
  for (const s of suffixes) {
    rules.push(`  - DOMAIN-SUFFIX,${s},DIRECT`)
  }
  rules.push(blocking ? '  - MATCH,REJECT' : '  - MATCH,DIRECT')

  return [
    `mixed-port: ${input.listenPort}`,
    `bind-address: 127.0.0.1`,
    `allow-lan: false`,
    `mode: rule`,
    `log-level: warning`,
    `ipv6: false`,
    `dns:`,
    `  enable: false`,
    `rules:`,
    ...rules,
    ''
  ].join('\n')
}

export function evaluateHostAgainstPolicy(
  rawHost: string,
  input: { hubHost: string; stage: string; learning: boolean; policy: NetworkPolicy | null; extraUrls?: string[] }
): { allowed: boolean; reason: string; recordLearning: boolean } {
  const host = stripPort(rawHost)
  if (!host) return { allowed: false, reason: 'empty_host', recordLearning: false }

  const hub = stripPort(input.hubHost)
  if (host === 'localhost' || host === '::1' || host.startsWith('127.') || (hub && host === hub)) {
    return { allowed: true, reason: 'xcpc_infrastructure', recordLearning: false }
  }

  if (input.learning || input.stage === 'FREE_MODE' || input.stage === 'SEAT_REGISTRATION') {
    return { allowed: true, reason: 'learning_passthrough', recordLearning: input.learning }
  }

  const mode = (input.policy?.enforce_mode || 'MANDATORY').toUpperCase()
  if (mode === 'DISABLED' || input.stage === 'ENDED_LOCKED') {
    return { allowed: true, reason: 'enforcement_disabled', recordLearning: false }
  }

  for (const d of input.policy?.allowed_domains || []) {
    if (domainMatchesPattern(host, d)) {
      return { allowed: true, reason: `domain:${d}`, recordLearning: false }
    }
  }
  for (const u of [...(input.policy?.allowed_urls || []), ...(input.extraUrls || [])]) {
    const uh = extractHostFromUrl(u)
    if (uh && domainMatchesPattern(host, uh)) {
      return { allowed: true, reason: `url_host:${uh}`, recordLearning: false }
    }
  }

  if (mode === 'AUDIT_ONLY') {
    return { allowed: true, reason: `audit_only:${host}`, recordLearning: false }
  }

  return { allowed: false, reason: `mihomo_blocked:${host}`, recordLearning: false }
}

/**
 * MihomoSupervisor implements Scheme B of the dual network-enforcement architecture:
 * - Generates strict Mihomo YAML rules (`~/.xcpc-exam-client/mihomo/config.yaml`)
 * - Launches & supervises external `mihomo.exe` core if bundled, OR seamlessly runs an embedded
 *   HTTP + HTTPS CONNECT allowlist proxy on `127.0.0.1:19532` when standalone binary is absent
 * - Snapshots, enforces, monitors, and cleanly restores Windows `HKCU` system proxy settings
 */
export class MihomoSupervisor {
  private readonly workDir: string
  private readonly configPath: string
  private readonly backupPath: string
  private readonly listenPort: number
  private mihomoProc: ChildProcess | null = null
  private builtinServer: http.Server | null = null
  private healTimer: NodeJS.Timeout | null = null
  private hubHost = '127.0.0.1'
  private stage = 'PRE_LOCKED'
  private learning = false
  private policy: NetworkPolicy | null = null
  private extraUrls: string[] = []
  private manageSystemProxy = true
  private systemProxyLocked = false
  private blockedCount = 0
  private allowedCount = 0
  private tamperHeals = 0
  private lastYaml = ''
  private learnedDomains = new Set<string>()
  private auditEvents: Array<{ type: string; target: string; reason: string }> = []

  constructor(
    baseDir = path.join(os.homedir(), '.xcpc-exam-client'),
    listenPort = Number(process.env.XCPC_MIHOMO_PORT || 19532),
    private readonly enabled = true
  ) {
    this.workDir = path.join(baseDir, 'mihomo')
    this.configPath = path.join(this.workDir, 'config.yaml')
    this.backupPath = path.join(baseDir, 'mihomo_proxy_backup.json')
    this.listenPort = Number.isInteger(listenPort) && listenPort > 0 && listenPort <= 65535 ? listenPort : 19532
  }

  public getProxyAddr(): string {
    return `127.0.0.1:${this.listenPort}`
  }

  public findMihomoBinary(): string | null {
    const candidates: string[] = []
    if (process.env.XCPC_MIHOMO_BIN) candidates.push(process.env.XCPC_MIHOMO_BIN)
    const exeName = process.platform === 'win32' ? 'mihomo.exe' : 'mihomo'
    if (typeof (process as any).resourcesPath === 'string') {
      candidates.push(path.join((process as any).resourcesPath, 'bin', exeName))
      candidates.push(path.join((process as any).resourcesPath, exeName))
    }
    candidates.push(
      path.join(path.dirname(process.execPath), exeName),
      path.join(path.dirname(process.execPath), 'bin', exeName),
      path.resolve(__dirname, '../../bin', exeName),
      path.resolve(__dirname, '../../../tools/mihomo', exeName),
      path.resolve(__dirname, '../../../../../tools/mihomo', exeName)
    )
    for (const c of candidates) {
      if (c && fs.existsSync(c)) return c
    }
    return null
  }

  public async start(): Promise<void> {
    if (!this.enabled) return
    fs.mkdirSync(this.workDir, { recursive: true })
    await this.reconcile()
    if (!this.healTimer) {
      this.healTimer = setInterval(() => {
        this.healIfTampered()
      }, 3000)
    }
  }

  public async updateState(opts: {
    hubServerBase?: string
    stage?: string
    learning?: boolean
    policy?: NetworkPolicy | null
    extraUrls?: string[]
    manageSystemProxy?: boolean
  }): Promise<MihomoStatus> {
    if (typeof opts.hubServerBase === 'string' && opts.hubServerBase) {
      this.hubHost = extractHostFromUrl(opts.hubServerBase) || stripPort(opts.hubServerBase)
    }
    if (typeof opts.stage === 'string' && opts.stage) this.stage = opts.stage
    if (typeof opts.learning === 'boolean') this.learning = opts.learning
    if (opts.policy !== undefined) this.policy = opts.policy
    if (Array.isArray(opts.extraUrls)) this.extraUrls = opts.extraUrls
    if (typeof opts.manageSystemProxy === 'boolean') this.manageSystemProxy = opts.manageSystemProxy
    await this.reconcile()
    return this.getStatus()
  }

  public getStatus(): MihomoStatus {
    const active = Boolean(this.mihomoProc || this.builtinServer)
    const blocking = isPolicyActivelyBlocking({ stage: this.stage, learning: this.learning, policy: this.policy })
    return {
      active,
      enforcing: active && blocking,
      learning: this.learning,
      engine: this.mihomoProc ? 'mihomo_core' : this.builtinServer ? 'mihomo_builtin_proxy' : 'stopped',
      proxy_addr: this.getProxyAddr(),
      system_proxy_locked: this.systemProxyLocked,
      policy_version: Number(this.policy?.policy_version || 1),
      blocked: this.blockedCount,
      allowed: this.allowedCount,
      tamper_heals: this.tamperHeals
    }
  }

  public drainLearnedDomains(): string[] {
    const list = [...this.learnedDomains]
    this.learnedDomains.clear()
    return list
  }

  public drainAuditEvents(): Array<{ type: string; target: string; reason: string }> {
    const list = this.auditEvents.splice(0, this.auditEvents.length)
    return list
  }

  public async stopAndRestore(): Promise<void> {
    if (this.healTimer) {
      clearInterval(this.healTimer)
      this.healTimer = null
    }
    if (this.mihomoProc) {
      try {
        this.mihomoProc.kill()
      } catch {
        // ignore
      }
      this.mihomoProc = null
    }
    if (this.builtinServer) {
      const srv = this.builtinServer
      this.builtinServer = null
      await new Promise<void>((resolve) => srv.close(() => resolve()))
    }
    this.restoreWindowsProxySnapshot()
    this.systemProxyLocked = false
  }

  private async reconcile(): Promise<void> {
    if (!this.enabled) return
    fs.mkdirSync(this.workDir, { recursive: true })
    const yaml = buildMihomoConfigYaml({
      listenPort: this.listenPort,
      hubHost: this.hubHost,
      stage: this.stage,
      learning: this.learning,
      policy: this.policy,
      extraUrls: this.extraUrls
    })
    const yamlChanged = yaml !== this.lastYaml
    if (yamlChanged || !fs.existsSync(this.configPath)) {
      fs.writeFileSync(this.configPath, yaml, 'utf-8')
      this.lastYaml = yaml
    }

    const bin = this.findMihomoBinary()
    if (bin) {
      if (this.builtinServer) {
        const srv = this.builtinServer
        this.builtinServer = null
        await new Promise<void>((resolve) => srv.close(() => resolve()))
      }
      if (!this.mihomoProc || yamlChanged) {
        if (this.mihomoProc) {
          try {
            this.mihomoProc.kill()
          } catch {
            // ignore
          }
          this.mihomoProc = null
        }
        try {
          const child = spawn(bin, ['-d', this.workDir, '-f', this.configPath], {
            stdio: 'ignore',
            windowsHide: true
          })
          child.on('exit', () => {
            if (this.mihomoProc === child) this.mihomoProc = null
          })
          this.mihomoProc = child
        } catch {
          this.mihomoProc = null
          await this.ensureBuiltinProxy()
        }
      }
    } else {
      await this.ensureBuiltinProxy()
    }

    const blocking = isPolicyActivelyBlocking({ stage: this.stage, learning: this.learning, policy: this.policy })
    if (blocking && this.manageSystemProxy) {
      this.applyWindowsProxyLock()
    } else if (!blocking && this.systemProxyLocked) {
      this.restoreWindowsProxySnapshot()
      this.systemProxyLocked = false
    }
  }

  private ensureBuiltinProxy(): Promise<void> {
    if (this.builtinServer) return Promise.resolve()
    return new Promise((resolve) => {
      const srv = http.createServer((req, res) => {
        const rawUrl = req.url || ''
        const hostHeader = String(req.headers.host || extractHostFromUrl(rawUrl))
        const dec = evaluateHostAgainstPolicy(hostHeader, {
          hubHost: this.hubHost,
          stage: this.stage,
          learning: this.learning,
          policy: this.policy,
          extraUrls: this.extraUrls
        })
        if (dec.recordLearning) {
          const clean = stripPort(hostHeader)
          if (clean) this.learnedDomains.add(clean)
        }
        if (!dec.allowed) {
          this.blockedCount++
          if (this.auditEvents.length < 200) {
            this.auditEvents.push({ type: 'MIHOMO_PROXY_BLOCKED', target: rawUrl || hostHeader, reason: dec.reason })
          }
          res.writeHead(403, { 'Content-Type': 'text/plain; charset=utf-8' })
          res.end('XCPC 考试网络策略已拦截该站点访问')
          return
        }
        this.allowedCount++
        let parsed: URL
        try {
          parsed = new URL(rawUrl.startsWith('http') ? rawUrl : `http://${hostHeader}${rawUrl}`)
        } catch {
          res.writeHead(400)
          res.end('Bad Request')
          return
        }
        const upstream = http.request(
          {
            hostname: parsed.hostname,
            port: Number(parsed.port) || 80,
            path: parsed.pathname + parsed.search,
            method: req.method,
            headers: req.headers,
            timeout: 15000
          },
          (upRes) => {
            res.writeHead(upRes.statusCode || 502, upRes.headers)
            upRes.pipe(res)
          }
        )
        upstream.on('error', () => {
          if (!res.headersSent) res.writeHead(502)
          res.end()
        })
        req.pipe(upstream)
      })

      srv.on('connect', (req, clientSocket, head) => {
        const target = req.url || ''
        const [rawHost, rawPort] = target.split(':')
        const port = Number(rawPort) || 443
        const dec = evaluateHostAgainstPolicy(rawHost, {
          hubHost: this.hubHost,
          stage: this.stage,
          learning: this.learning,
          policy: this.policy,
          extraUrls: this.extraUrls
        })
        if (dec.recordLearning && rawHost) {
          this.learnedDomains.add(stripPort(rawHost))
        }
        if (!dec.allowed) {
          this.blockedCount++
          if (this.auditEvents.length < 200) {
            this.auditEvents.push({ type: 'MIHOMO_PROXY_BLOCKED', target, reason: dec.reason })
          }
          clientSocket.write('HTTP/1.1 403 Forbidden\r\nConnection: close\r\n\r\n')
          clientSocket.destroy()
          return
        }
        this.allowedCount++
        const upstream = net.connect(port, stripPort(rawHost), () => {
          clientSocket.write('HTTP/1.1 200 Connection Established\r\n\r\n')
          if (head && head.length > 0) upstream.write(head)
          upstream.pipe(clientSocket)
          clientSocket.pipe(upstream)
        })
        upstream.on('error', () => clientSocket.destroy())
        clientSocket.on('error', () => upstream.destroy())
      })

      srv.on('error', () => {
        this.builtinServer = null
        resolve()
      })
      srv.listen(this.listenPort, '127.0.0.1', () => {
        this.builtinServer = srv
        resolve()
      })
    })
  }

  private queryRegValue(name: string): string {
    if (process.platform !== 'win32') return ''
    try {
      const res = spawnSync('reg', ['query', WINDOWS_INTERNET_SETTINGS, '/v', name], {
        encoding: 'utf-8',
        windowsHide: true,
        timeout: 2500
      })
      if (res.status !== 0 || !res.stdout) return ''
      for (const line of res.stdout.split(/\r?\n/)) {
        const parts = line.trim().split(/\s+/)
        if (parts[0] === name && parts.length >= 3) {
          return parts.slice(2).join(' ')
        }
      }
    } catch {
      // ignore
    }
    return ''
  }

  private snapshotWindowsProxyOnce(): void {
    if (process.platform !== 'win32' || fs.existsSync(this.backupPath)) return
    const curServer = this.queryRegValue('ProxyServer')
    // Avoid snapshotting our own or guard-service's proxy address as the user's pre-exam state
    if (curServer === this.getProxyAddr() || curServer === '127.0.0.1:19530') return
    const snap: ProxySnapshot = {
      proxy_enable: this.queryRegValue('ProxyEnable'),
      proxy_server: curServer,
      proxy_override: this.queryRegValue('ProxyOverride')
    }
    try {
      fs.mkdirSync(path.dirname(this.backupPath), { recursive: true })
      fs.writeFileSync(this.backupPath, JSON.stringify(snap), 'utf-8')
    } catch {
      // ignore
    }
  }

  private applyWindowsProxyLock(): void {
    if (process.platform !== 'win32') return
    this.snapshotWindowsProxyOnce()
    const proxyAddr = this.getProxyAddr()
    const bypass = this.hubHost ? `<local>;127.0.0.1;localhost;${this.hubHost}` : '<local>;127.0.0.1;localhost'
    try {
      spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyServer', '/t', 'REG_SZ', '/d', proxyAddr, '/f'], { windowsHide: true, timeout: 2500 })
      spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyOverride', '/t', 'REG_SZ', '/d', bypass, '/f'], { windowsHide: true, timeout: 2500 })
      const r = spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyEnable', '/t', 'REG_DWORD', '/d', '1', '/f'], { windowsHide: true, timeout: 2500 })
      this.systemProxyLocked = r.status === 0
    } catch {
      this.systemProxyLocked = false
    }
  }

  private healIfTampered(): void {
    if (process.platform !== 'win32') return
    const blocking = isPolicyActivelyBlocking({ stage: this.stage, learning: this.learning, policy: this.policy })
    if (!blocking || !this.manageSystemProxy) return
    const curEnable = this.queryRegValue('ProxyEnable')
    const curServer = this.queryRegValue('ProxyServer')
    // Do not fight with xcpc-guard-svc's 127.0.0.1:19530 when guard-svc owns the system proxy
    if (curEnable.toLowerCase() === '0x1' && (curServer === this.getProxyAddr() || curServer === '127.0.0.1:19530')) {
      return
    }
    this.applyWindowsProxyLock()
    this.tamperHeals++
  }

  private restoreWindowsProxySnapshot(): void {
    if (process.platform !== 'win32') return
    try {
      if (fs.existsSync(this.backupPath)) {
        const snap = JSON.parse(fs.readFileSync(this.backupPath, 'utf-8')) as ProxySnapshot
        const wasOn = snap.proxy_enable?.toLowerCase() === '0x1' || snap.proxy_enable === '1'
        if (wasOn && snap.proxy_server && snap.proxy_server !== this.getProxyAddr() && snap.proxy_server !== '127.0.0.1:19530') {
          spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyServer', '/t', 'REG_SZ', '/d', snap.proxy_server, '/f'], { windowsHide: true, timeout: 2500 })
          if (snap.proxy_override) {
            spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyOverride', '/t', 'REG_SZ', '/d', snap.proxy_override, '/f'], { windowsHide: true, timeout: 2500 })
          }
          spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyEnable', '/t', 'REG_DWORD', '/d', '1', '/f'], { windowsHide: true, timeout: 2500 })
        } else {
          spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyEnable', '/t', 'REG_DWORD', '/d', '0', '/f'], { windowsHide: true, timeout: 2500 })
        }
        fs.unlinkSync(this.backupPath)
        return
      }
      if (this.queryRegValue('ProxyServer') === this.getProxyAddr()) {
        spawnSync('reg', ['add', WINDOWS_INTERNET_SETTINGS, '/v', 'ProxyEnable', '/t', 'REG_DWORD', '/d', '0', '/f'], { windowsHide: true, timeout: 2500 })
      }
    } catch {
      // ignore
    }
  }
}
