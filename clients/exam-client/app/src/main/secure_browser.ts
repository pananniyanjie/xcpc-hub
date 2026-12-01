import { URL } from 'node:url'

export interface SecureBrowserConfig {
  serverBase: string
  allowedPrefixes: string[]
  allowedDomains?: string[]
  learningPassthrough?: boolean
  allowLocalFile?: boolean
  expectedOjUsername?: string
}

export interface UrlDecision {
  allowed: boolean
  reason: string
  normalizedUrl: string
}

function domainMatchesRule(host: string, rule: string): boolean {
  const h = host.trim().toLowerCase()
  const r = rule.trim().toLowerCase()
  if (!h || !r) return false
  if (r.startsWith('*.')) {
    const suffix = r.slice(1)
    return h === r.slice(2) || h.endsWith(suffix)
  }
  return h === r
}

/**
 * Evaluates whether a target URL is permitted under the contest domain + path-level allowlist.
 * Blocks protocol escapes (devtools:, chrome:, javascript:, data:), host spoofing
 * (e.g. oj.edu.cn.evil.com), and path traversal outside allowed prefixes.
 * Automatically allows HTTP(S)/WS(S) traffic when self-learning passthrough is active.
 */
export function evaluateUrlAllowlist(rawUrl: string, config: SecureBrowserConfig): UrlDecision {
  const trimmed = (rawUrl || '').trim()
  if (!trimmed) {
    return { allowed: false, reason: 'empty_url', normalizedUrl: '' }
  }

  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return { allowed: false, reason: 'invalid_url', normalizedUrl: trimmed }
  }

  const proto = parsed.protocol.toLowerCase()
  if (proto === 'file:') {
    if (config.allowLocalFile !== false) {
      return { allowed: true, reason: 'local_renderer', normalizedUrl: parsed.href }
    }
    return { allowed: false, reason: 'file_protocol_blocked', normalizedUrl: parsed.href }
  }

  if (proto !== 'http:' && proto !== 'https:' && proto !== 'ws:' && proto !== 'wss:') {
    return { allowed: false, reason: `blocked_protocol:${proto}`, normalizedUrl: parsed.href }
  }

  // Self-learning passthrough: never block normal HTTP/HTTPS traffic during baseline recording
  if (config.learningPassthrough) {
    return { allowed: true, reason: 'learning_passthrough', normalizedUrl: parsed.href }
  }

  // Always allow loopback and the contest hub origin itself
  const h = parsed.hostname.toLowerCase()
  if (h === 'localhost' || h === '127.0.0.1' || h === '::1') {
    return { allowed: true, reason: 'loopback_exempt', normalizedUrl: parsed.href }
  }

  const candidates = [config.serverBase, ...config.allowedPrefixes].filter(Boolean)
  for (const prefix of candidates) {
    try {
      const rule = new URL(prefix)
      const sameScheme =
        rule.protocol === parsed.protocol ||
        (rule.protocol === 'http:' && parsed.protocol === 'ws:') ||
        (rule.protocol === 'https:' && parsed.protocol === 'wss:')
      if (!sameScheme) continue
      if (rule.hostname.toLowerCase() !== h) continue
      if ((rule.port || defaultPort(rule.protocol)) !== (parsed.port || defaultPort(parsed.protocol))) continue

      // Normalize pathname (URL constructor already resolves /../ segments)
      const rulePath = rule.pathname.endsWith('/') ? rule.pathname : `${rule.pathname}/`
      const targetPath = parsed.pathname.endsWith('/') ? parsed.pathname : `${parsed.pathname}/`
      if (rule.pathname === '/' || parsed.pathname === rule.pathname || targetPath.startsWith(rulePath)) {
        return { allowed: true, reason: `matched_prefix:${rule.origin}${rule.pathname}`, normalizedUrl: parsed.href }
      }
    } catch {
      continue
    }
  }

  for (const dom of config.allowedDomains || []) {
    if (domainMatchesRule(h, dom)) {
      return { allowed: true, reason: `matched_domain:${dom}`, normalizedUrl: parsed.href }
    }
  }

  return { allowed: false, reason: 'outside_allowlist', normalizedUrl: parsed.href }
}

function defaultPort(protocol: string): string {
  return protocol === 'https:' || protocol === 'wss:' ? '443' : '80'
}

export function isDevToolsShortcut(input: { key?: string; control?: boolean; shift?: boolean; meta?: boolean }): boolean {
  const key = (input.key || '').toLowerCase()
  if (key === 'f12') return true
  if ((input.control || input.meta) && input.shift && (key === 'i' || key === 'j' || key === 'c')) {
    return true
  }
  return false
}

export function checkAccountConsistency(expectedUsername: string, observedUsername: string): { ok: boolean; reason: string } {
  const exp = (expectedUsername || '').trim().toLowerCase()
  const obs = (observedUsername || '').trim().toLowerCase()
  if (!exp || !obs) return { ok: true, reason: 'not_applicable' }
  if (exp === obs) return { ok: true, reason: 'matched' }
  return { ok: false, reason: `account_mismatch:expected=${exp},observed=${obs}` }
}

/**
 * Attaches production browser hardening listeners to an Electron WebContents instance.
 */
export function attachSecureBrowserGuards(
  webContents: any,
  getConfig: () => SecureBrowserConfig,
  onBlocked: (url: string, reason: string) => void,
  onVisited?: (url: string) => void
): void {
  if (!webContents) return

  // 1. Block all popup / window.open escape attempts
  if (typeof webContents.setWindowOpenHandler === 'function') {
    webContents.setWindowOpenHandler((details: { url: string }) => {
      onBlocked(details.url, 'new_window_denied')
      return { action: 'deny' }
    })
  }

  // 2. Intercept top-level navigations outside allowlist
  if (typeof webContents.on === 'function') {
    webContents.on('will-navigate', (event: { preventDefault: () => void }, url: string) => {
      const decision = evaluateUrlAllowlist(url, getConfig())
      if (!decision.allowed) {
        event.preventDefault()
        onBlocked(url, decision.reason)
      }
    })

    // 3. Disable DevTools keyboard shortcuts
    webContents.on('before-input-event', (event: { preventDefault: () => void }, input: any) => {
      if (isDevToolsShortcut(input)) {
        event.preventDefault()
        onBlocked('devtools://shortcut', 'devtools_blocked')
      }
    })
  }

  // 4. Enforce network-level allowlist & record telemetry
  if (webContents.session?.webRequest?.onBeforeRequest) {
    webContents.session.webRequest.onBeforeRequest(
      (details: { url: string; resourceType?: string }, callback: (r: { cancel: boolean }) => void) => {
        if (onVisited) onVisited(details.url)
        const decision = evaluateUrlAllowlist(details.url, getConfig())
        if (!decision.allowed) {
          onBlocked(details.url, decision.reason)
          callback({ cancel: true })
          return
        }
        callback({ cancel: false })
      }
    )
  }
}
