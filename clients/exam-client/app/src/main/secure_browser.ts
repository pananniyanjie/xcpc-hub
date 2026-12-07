import { URL } from 'node:url'
import type { LoadURLOptions, Session, WebContents } from 'electron'

export type BrowserEnforceMode = 'MANDATORY' | 'AUDIT_ONLY' | 'DISABLED'

export interface SecureBrowserConfig {
  serverBase: string
  allowedPrefixes: string[]
  allowedDomains?: string[]
  learningPassthrough?: boolean
  enforceMode?: BrowserEnforceMode
  fallbackHomeUrl?: string
  allowLocalFile?: boolean
  openNewWindowsInPlace?: boolean
  expectedOjUsername?: string
}

export interface UrlDecision {
  allowed: boolean
  reason: string
  normalizedUrl: string
}

export interface BlockedNavigationEvent {
  blockedUrl: string
  fallbackUrl: string
  reason: string
  enforceMode: 'MANDATORY' | 'AUDIT_ONLY'
  recoveredTo: 'previous' | 'home' | 'none'
}

export interface SecureBrowserGuardHandle {
  enforceCurrentUrl: () => void
  getLastAllowedUrl: () => string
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

function normalizeEnforceMode(mode?: string): BrowserEnforceMode {
  const m = String(mode || 'MANDATORY').trim().toUpperCase()
  if (m === 'DISABLED') return 'DISABLED'
  if (m === 'AUDIT_ONLY') return 'AUDIT_ONLY'
  return 'MANDATORY'
}

/**
 * Evaluates whether a target URL is permitted under the contest domain + path-level allowlist.
 * Blocks protocol escapes (devtools:, chrome:, javascript:, data:), host spoofing
 * (e.g. oj.edu.cn.evil.com), and path traversal outside allowed prefixes.
 * Automatically allows HTTP(S)/WS(S) traffic when self-learning passthrough or DISABLED mode is active.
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

  // Self-learning passthrough or explicitly disabled policy: never block normal HTTP/HTTPS traffic
  if (config.learningPassthrough || normalizeEnforceMode(config.enforceMode) === 'DISABLED') {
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
      const normalizedPrefix = prefix.replace(/\/\*$/, '/')
      const rule = new URL(normalizedPrefix)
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

/**
 * Resolves the safe URL to jump back to when an unapproved webpage is blocked in whitelist mode:
 * 1. Previous allowed webpage (`lastAllowedUrl`) if present and still valid under current allowlist;
 * 2. Configured contest default home page (`config.fallbackHomeUrl`) if valid under current allowlist;
 * 3. First allowed URL prefix / domain, or `${serverBase}/portal`.
 */
export function resolveRecoveryUrl(
  lastAllowedUrl: string,
  config: SecureBrowserConfig
): { url: string; source: 'previous' | 'home' } {
  const strictCfg: SecureBrowserConfig = {
    ...config,
    learningPassthrough: false,
    enforceMode: 'MANDATORY'
  }

  const prev = (lastAllowedUrl || '').trim()
  if (/^https?:\/\//i.test(prev) && evaluateUrlAllowlist(prev, strictCfg).allowed) {
    return { url: prev, source: 'previous' }
  }

  const candidates: string[] = []
  if (config.fallbackHomeUrl && config.fallbackHomeUrl.trim()) {
    candidates.push(config.fallbackHomeUrl.trim())
  }
  for (const p of config.allowedPrefixes || []) {
    const cleaned = (p || '').trim().replace(/\/\*$/, '/')
    if (/^https?:\/\//i.test(cleaned)) candidates.push(cleaned)
  }
  for (const d of config.allowedDomains || []) {
    const host = (d || '').trim().replace(/^\*\./, '')
    if (host) candidates.push(`https://${host}`)
  }
  const base = (config.serverBase || 'http://127.0.0.1:8080').trim().replace(/\/$/, '')
  candidates.push(`${base}/portal`)

  for (const cand of candidates) {
    if (/^https?:\/\//i.test(cand) && evaluateUrlAllowlist(cand, strictCfg).allowed) {
      return { url: cand, source: 'home' }
    }
  }
  return { url: `${base}/portal`, source: 'home' }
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

interface SessionGuardEntry {
  webContents: WebContents
  getConfig: () => SecureBrowserConfig
  onVisited?: (url: string) => void
  handleMainFrameRequestBlocked: (url: string, reason: string, mode: 'MANDATORY' | 'AUDIT_ONLY') => void
}

const sessionGuardRegistry = new WeakMap<Session, Map<number, SessionGuardEntry>>()

function ensureSessionWebRequestHook(sess: Session): Map<number, SessionGuardEntry> {
  let entries = sessionGuardRegistry.get(sess)
  if (entries) return entries

  entries = new Map<number, SessionGuardEntry>()
  sessionGuardRegistry.set(sess, entries)

  sess.webRequest.onBeforeRequest((details, callback) => {
    const wcId = typeof details.webContentsId === 'number' ? details.webContentsId : -1
    const entry = entries!.get(wcId)
    if (!entry) {
      callback({ cancel: false })
      return
    }
    entry.onVisited?.(details.url)
    const config = entry.getConfig()
    const mode = normalizeEnforceMode(config.enforceMode)
    if (config.learningPassthrough || mode === 'DISABLED') {
      callback({ cancel: false })
      return
    }

    const decision = evaluateUrlAllowlist(details.url, config)
    if (decision.allowed) {
      callback({ cancel: false })
      return
    }

    const isTopFrame = details.resourceType === 'mainFrame'
    if (mode === 'AUDIT_ONLY') {
      if (isTopFrame) {
        entry.handleMainFrameRequestBlocked(details.url, 'audit_only_outside_allowlist', 'AUDIT_ONLY')
      }
      callback({ cancel: false })
      return
    }

    // MANDATORY whitelist mode: block non-matching request; only redirect & emit navigation alert on mainFrame
    if (isTopFrame) {
      entry.handleMainFrameRequestBlocked(details.url, decision.reason, 'MANDATORY')
    }
    callback({ cancel: true })
  })

  return entries
}

/**
 * Attaches production browser hardening listeners to an Electron WebContents instance.
 * In MANDATORY whitelist mode, any attempt to visit an unmatched webpage automatically
 * navigates back to the last allowed webpage (or configured default home page) and emits
 * a deduplicated BlockedNavigationEvent.
 */
export function attachSecureBrowserGuards(
  webContents: WebContents,
  getConfig: () => SecureBrowserConfig,
  onBlocked: (url: string, reason: string, event?: BlockedNavigationEvent) => void,
  onVisited?: (url: string) => void
): SecureBrowserGuardHandle {
  let lastAllowedUrl = ''
  let recoveringToUrl = ''
  const recentBlockedAt = new Map<string, number>()
  const BLOCK_EVENT_DEDUP_MS = 2200

  const seedCurrentAllowedUrl = (candidate?: string) => {
    const raw = (candidate || '').trim()
    if (!/^https?:\/\//i.test(raw)) return
    const cfg = getConfig()
    if (evaluateUrlAllowlist(raw, cfg).allowed) {
      lastAllowedUrl = raw
    }
  }

  try {
    seedCurrentAllowedUrl(webContents.getURL())
  } catch {
    // ignore if webContents is not ready yet
  }

  const emitBlockedDeduplicated = (
    blockedUrl: string,
    reason: string,
    fallbackUrl: string,
    enforceMode: 'MANDATORY' | 'AUDIT_ONLY',
    recoveredTo: 'previous' | 'home' | 'none'
  ) => {
    const normKey = `${enforceMode}|${(blockedUrl || '').trim()}`
    const now = Date.now()
    const prevAt = recentBlockedAt.get(normKey) || 0
    if (now - prevAt < BLOCK_EVENT_DEDUP_MS) return
    recentBlockedAt.set(normKey, now)
    if (recentBlockedAt.size > 128) {
      for (const [k, ts] of recentBlockedAt) {
        if (now - ts > BLOCK_EVENT_DEDUP_MS * 3) recentBlockedAt.delete(k)
      }
    }
    onBlocked(blockedUrl, reason, {
      blockedUrl,
      fallbackUrl,
      reason,
      enforceMode,
      recoveredTo
    })
  }

  const recoverAndReport = (blockedUrl: string, reason: string, forceReloadRecovery = false) => {
    const cfg = getConfig()
    const mode = normalizeEnforceMode(cfg.enforceMode)
    if (cfg.learningPassthrough || mode === 'DISABLED') return

    if (mode === 'AUDIT_ONLY') {
      emitBlockedDeduplicated(blockedUrl, 'audit_only_outside_allowlist', '', 'AUDIT_ONLY', 'none')
      return
    }

    // For main host shell (allowLocalFile: true), block without replacing index.html with OJ URL
    if (cfg.allowLocalFile) {
      emitBlockedDeduplicated(blockedUrl, reason, '', 'MANDATORY', 'none')
      return
    }

    const recovery = resolveRecoveryUrl(lastAllowedUrl, cfg)
    emitBlockedDeduplicated(blockedUrl, reason, recovery.url, 'MANDATORY', recovery.source)

    setImmediate(() => {
      if (webContents.isDestroyed()) return
      let liveUrl = ''
      try {
        liveUrl = (webContents.getURL() || '').trim()
      } catch {
        liveUrl = ''
      }
      const liveAllowed = /^https?:\/\//i.test(liveUrl) && evaluateUrlAllowlist(liveUrl, cfg).allowed
      const needsLoad =
        forceReloadRecovery ||
        !liveAllowed ||
        liveUrl === 'about:blank' ||
        liveUrl.startsWith('chrome-error://')
      if (needsLoad && recovery.url && recoveringToUrl !== recovery.url) {
        recoveringToUrl = recovery.url
        webContents
          .loadURL(recovery.url)
          .catch(() => {})
          .finally(() => {
            if (recoveringToUrl === recovery.url) recoveringToUrl = ''
          })
      }
    })
  }

  webContents.on('did-navigate', (_ev, url) => {
    recoveringToUrl = ''
    seedCurrentAllowedUrl(url)
  })

  webContents.on('did-navigate-in-page', (_ev, url, isMainFrame) => {
    if (isMainFrame === false) return
    const cfg = getConfig()
    const mode = normalizeEnforceMode(cfg.enforceMode)
    if (cfg.learningPassthrough || mode === 'DISABLED' || cfg.allowLocalFile) {
      seedCurrentAllowedUrl(url)
      return
    }
    const decision = evaluateUrlAllowlist(url, cfg)
    if (decision.allowed) {
      lastAllowedUrl = url
      return
    }
    // SPA history.pushState / replaceState escaped path allowlist
    recoverAndReport(url, decision.reason, true)
  })

  webContents.setWindowOpenHandler(({ url, referrer, postBody }) => {
    const config = getConfig()
    const mode = normalizeEnforceMode(config.enforceMode)
    if (!/^https?:\/\//i.test(url)) {
      recoverAndReport(url, 'new_window_denied', false)
      return { action: 'deny' }
    }
    const decision = evaluateUrlAllowlist(url, config)
    if (!decision.allowed && !config.learningPassthrough && mode !== 'DISABLED') {
      if (mode === 'AUDIT_ONLY') {
        emitBlockedDeduplicated(url, 'audit_only_outside_allowlist', '', 'AUDIT_ONLY', 'none')
      } else {
        recoverAndReport(url, decision.reason, false)
        return { action: 'deny' }
      }
    }
    if (!config.openNewWindowsInPlace) {
      recoverAndReport(url, 'new_window_denied', false)
      return { action: 'deny' }
    }

    const options: LoadURLOptions = { httpReferrer: referrer }
    if (postBody) {
      const { contentType, boundary, data } = postBody
      options.postData = data
      options.extraHeaders = `Content-Type: ${contentType}${boundary ? `; boundary=${boundary}` : ''}`
    }

    // Cancel native popup creation before navigating the originating page.
    setImmediate(() => {
      if (!webContents.isDestroyed()) {
        webContents.loadURL(decision.normalizedUrl, options).catch(() => {})
      }
    })
    return { action: 'deny' }
  })

  webContents.on('will-navigate', (event) => {
    const cfg = getConfig()
    const mode = normalizeEnforceMode(cfg.enforceMode)
    if (cfg.learningPassthrough || mode === 'DISABLED') return
    const decision = evaluateUrlAllowlist(event.url, cfg)
    if (!decision.allowed) {
      if (mode === 'AUDIT_ONLY') {
        emitBlockedDeduplicated(event.url, 'audit_only_outside_allowlist', '', 'AUDIT_ONLY', 'none')
        return
      }
      event.preventDefault()
      recoverAndReport(event.url, decision.reason, false)
    }
  })

  // Catch HTTP 301/302/307/308 redirects from an allowed URL to an external non-whitelisted URL
  webContents.on('will-redirect', (event) => {
    const cfg = getConfig()
    const mode = normalizeEnforceMode(cfg.enforceMode)
    if (cfg.learningPassthrough || mode === 'DISABLED') return
    const decision = evaluateUrlAllowlist(event.url, cfg)
    if (!decision.allowed) {
      if (mode === 'AUDIT_ONLY') {
        emitBlockedDeduplicated(event.url, 'audit_only_outside_allowlist', '', 'AUDIT_ONLY', 'none')
        return
      }
      event.preventDefault()
      recoverAndReport(event.url, `redirect_${decision.reason}`, true)
    }
  })

  // Catch proxy-level blocks (Mihomo / Guard proxy 403 / tunnel rejection) so candidate never lands on Chromium error screen
  webContents.on('did-fail-load', (_event, _errorCode, _errorDescription, validatedURL, isMainFrame) => {
    if (!isMainFrame) return
    const cfg = getConfig()
    if (cfg.allowLocalFile) return
    const mode = normalizeEnforceMode(cfg.enforceMode)
    if (cfg.learningPassthrough || mode !== 'MANDATORY') return
    if (!validatedURL || !/^https?:\/\//i.test(validatedURL)) return
    const decision = evaluateUrlAllowlist(validatedURL, cfg)
    if (!decision.allowed) {
      recoverAndReport(validatedURL, decision.reason, true)
    }
  })

  webContents.on('before-input-event', (event, input) => {
    if (isDevToolsShortcut(input)) {
      event.preventDefault()
      const cfg = getConfig()
      if (!cfg.learningPassthrough && normalizeEnforceMode(cfg.enforceMode) !== 'DISABLED') {
        emitBlockedDeduplicated('devtools://shortcut', 'devtools_blocked', '', 'MANDATORY', 'none')
      }
    }
  })

  const entries = ensureSessionWebRequestHook(webContents.session)
  const wcId = webContents.id
  entries.set(wcId, {
    webContents,
    getConfig,
    onVisited,
    handleMainFrameRequestBlocked: (url, reason, mode) => {
      if (mode === 'AUDIT_ONLY') {
        emitBlockedDeduplicated(url, reason, '', 'AUDIT_ONLY', 'none')
      } else {
        recoverAndReport(url, reason, true)
      }
    }
  })
  webContents.once('destroyed', () => {
    entries.delete(wcId)
  })

  return {
    getLastAllowedUrl: () => lastAllowedUrl,
    enforceCurrentUrl: () => {
      if (webContents.isDestroyed()) return
      const cfg = getConfig()
      if (cfg.allowLocalFile || cfg.learningPassthrough || normalizeEnforceMode(cfg.enforceMode) !== 'MANDATORY') {
        return
      }
      let liveUrl = ''
      try {
        liveUrl = (webContents.getURL() || '').trim()
      } catch {
        liveUrl = ''
      }
      if (!liveUrl || liveUrl === 'about:blank') return
      if (!evaluateUrlAllowlist(liveUrl, cfg).allowed) {
        recoverAndReport(liveUrl, 'policy_updated_outside_allowlist', true)
      }
    }
  }
}
