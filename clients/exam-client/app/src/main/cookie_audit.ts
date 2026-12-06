import * as crypto from 'node:crypto'

export const EXAM_SESSION_PARTITION = 'persist:uac_exam_browser'

export interface AuditedCookie {
  name: string
  value: string
  domain?: string
  path?: string
  httpOnly?: boolean
  secure?: boolean
}

export interface CookieEvidenceEvent {
  alert_type: 'COOKIE_SESSION_ESTABLISHED' | 'COOKIE_SESSION_LOGGED_OUT' | 'COOKIE_SESSION_SWAPPED'
  detail: {
    session_hash: string
    previous_hash: string
    cookie_keys: string[]
    domains: string[]
    message: string
  }
}

export interface CookieSessionState {
  scope: string
  sessionHash: string
  accountHash: string
  hasSessionCookie: boolean
  signedIn: boolean
}

const AUTH_COOKIE_PATTERN = /(sess|sid|token|auth|jwt|login|user|uid|account|oj|domjudge|remember)/i
const ACCOUNT_COOKIE_PATTERN = /^(?:uid|user[_-]?(?:id|name)|account[_-]?(?:id|name)|oj[_-]?username)$/i

export function isAuthOrSessionCookie(c: AuditedCookie): boolean {
  if (!c || !c.name || /csrf|xsrf/i.test(c.name)) return false
  return Boolean(c.httpOnly) || AUTH_COOKIE_PATTERN.test(c.name)
}

function fingerprint(signatures: string[]): string {
  if (signatures.length === 0) return ''
  return crypto.createHash('sha256').update(signatures.join('\n')).digest('hex').slice(0, 32)
}

export function computeSessionFingerprint(cookies: AuditedCookie[]) {
  const relevant = cookies
    .filter((c) => isAuthOrSessionCookie(c) && (c.value || '').length > 0)
    .map((c) => {
      const domain = (c.domain || '').toLowerCase().replace(/^\./, '')
      const valDigest = crypto.createHash('sha256').update(c.value).digest('hex').slice(0, 16)
      return {
        domain,
        key: `${domain}:${c.name}`,
        sig: `${domain}|${c.path || '/'}|${c.name}|${valDigest}`,
        identifiesAccount: ACCOUNT_COOKIE_PATTERN.test(c.name)
      }
    })
    .sort((a, b) => a.sig.localeCompare(b.sig))

  return {
    sessionHash: fingerprint(relevant.map((r) => r.sig)),
    accountHash: fingerprint(relevant.filter((r) => r.identifiesAccount).map((r) => r.sig)),
    hasSessionCookie: relevant.some((r) => !r.identifiesAccount),
    cookieKeys: Array.from(new Set(relevant.map((r) => r.key))),
    domains: Array.from(new Set(relevant.map((r) => r.domain).filter(Boolean)))
  }
}

export function observeCookieSession(
  cookies: AuditedCookie[], scope: string, previous: CookieSessionState | null
): { state: CookieSessionState | null; event: CookieEvidenceEvent | null } {
  const last = previous?.scope === scope ? previous : null
  const { sessionHash, accountHash, hasSessionCookie, cookieKeys, domains } = computeSessionFingerprint(cookies)
  const detail = { session_hash: sessionHash, previous_hash: last?.sessionHash || '', cookie_keys: cookieKeys, domains }

  // A judge can retain an anonymous session or an account hint after sign-out.
  if (!sessionHash || (last?.accountHash && !accountHash) || (last?.hasSessionCookie && !hasSessionCookie)) {
    if (!last?.signedIn) return { state: last, event: null }
    return {
      state: { ...last, signedIn: false },
      event: { alert_type: 'COOKIE_SESSION_LOGGED_OUT', detail: { ...detail, message: '评测系统的登录态 Cookie 已清除' } }
    }
  }

  if (last?.signedIn && last.sessionHash === sessionHash) return { state: last, event: null }

  const state = { scope, sessionHash, accountHash, hasSessionCookie, signedIn: true }
  if (!last || (!last.accountHash && accountHash)) {
    return {
      state,
      event: { alert_type: 'COOKIE_SESSION_ESTABLISHED', detail: { ...detail, message: '已记录评测系统登录态指纹' } }
    }
  }

  const changed = accountHash ? last.accountHash !== accountHash : last.sessionHash !== sessionHash
  if (!changed) return { state, event: null }
  return {
    state,
    event: {
      alert_type: 'COOKIE_SESSION_SWAPPED',
      detail: { ...detail, message: accountHash ? '评测系统账号标识发生变化' : '评测系统会话指纹发生变化，疑似换号' }
    }
  }
}
