export interface DomIdentityConfig {
  enabled?: boolean
  selectors?: string[]
  match_fields?: string[]
}

export interface SeatIdentityBinding {
  oj_username?: string
  contestant_name?: string
  team_name?: string
  student_no?: string
  exam_no?: string
}

export interface ObservedDomCandidate {
  selector: string
  text: string
}

export interface DomIdentityDecision {
  matched: boolean
  mismatch: boolean
  observedText: string
  selector: string
  expectedTokens: string[]
}

export const DEFAULT_DOM_SELECTORS: string[] = [
  '[data-oj-user]',
  '[data-user-name]',
  '.navbar-user',
  '.header-user',
  '.user-name',
  '.username',
  '.current-user',
  '.profile-name',
  '.account-name',
  '#user-menu',
  'header .dropdown-toggle',
  'nav .dropdown-toggle'
]

const IGNORED_GENERIC_LABELS = new Set([
  '登录',
  '注册',
  '退出',
  '退出登录',
  '未登录',
  '游客',
  '个人中心',
  '设置',
  '菜单',
  '更多',
  '语言',
  '中文',
  '简体中文',
  'english',
  'login',
  'log in',
  'sign in',
  'signup',
  'sign up',
  'logout',
  'log out',
  'register',
  'guest',
  'anonymous',
  'account',
  'profile',
  'settings',
  'menu',
  'language'
])

function normalizeToken(raw: string): string {
  return (raw || '').replace(/\s+/g, ' ').trim().toLowerCase()
}

function splitCompositeField(raw: string | undefined): string[] {
  if (!raw) return []
  const whole = normalizeToken(raw)
  const parts = raw
    .split(/[/,，、;|]+/)
    .map((x) => normalizeToken(x))
    .filter((x) => x.length >= 2)
  return Array.from(new Set([whole, ...parts].filter((x) => x.length >= 2)))
}

export function extractExpectedIdentityTokens(
  binding: SeatIdentityBinding | null | undefined,
  matchFields?: string[]
): string[] {
  if (!binding) return []
  const fields =
    Array.isArray(matchFields) && matchFields.length > 0
      ? matchFields
      : ['oj_username', 'contestant_name', 'team_name', 'student_no']
  const tokens = new Set<string>()
  for (const f of fields) {
    if (f === 'oj_username') splitCompositeField(binding.oj_username).forEach((t) => tokens.add(t))
    else if (f === 'contestant_name') splitCompositeField(binding.contestant_name).forEach((t) => tokens.add(t))
    else if (f === 'team_name') splitCompositeField(binding.team_name).forEach((t) => tokens.add(t))
    else if (f === 'student_no') splitCompositeField(binding.student_no).forEach((t) => tokens.add(t))
    else if (f === 'exam_no') splitCompositeField(binding.exam_no).forEach((t) => tokens.add(t))
  }
  return [...tokens]
}

function isMeaningfulUserText(text: string): boolean {
  const norm = normalizeToken(text)
  if (norm.length < 2 || norm.length > 64) return false
  if (IGNORED_GENERIC_LABELS.has(norm)) return false
  // Ignore strings with no letters (Latin/CJK) unless they contain at least 4 digits (e.g. student ID)
  if (!/\p{L}/u.test(norm) && norm.replace(/\D/g, '').length < 4) return false
  return true
}

/**
 * Compares extracted DOM user/profile element texts against the seat's bound identity tokens.
 * - Returns mismatch=false when any extracted DOM element matches any expected name/account/team/student_no
 *   or when the page does not display any logged-in user label yet (e.g. login page).
 * - Returns mismatch=true when a logged-in user element is clearly present and matches none of the seat's tokens.
 */
export function evaluateDomIdentityMatch(
  binding: SeatIdentityBinding | null | undefined,
  config: DomIdentityConfig | null | undefined,
  candidates: ObservedDomCandidate[]
): DomIdentityDecision {
  if (config?.enabled === false) {
    return { matched: false, mismatch: false, observedText: '', selector: '', expectedTokens: [] }
  }
  const expectedTokens = extractExpectedIdentityTokens(binding, config?.match_fields)
  if (expectedTokens.length === 0 || !Array.isArray(candidates) || candidates.length === 0) {
    return { matched: false, mismatch: false, observedText: '', selector: '', expectedTokens }
  }

  const meaningful = candidates
    .map((c) => ({ selector: String(c?.selector || ''), text: (c?.text || '').replace(/\s+/g, ' ').trim() }))
    .filter((c) => isMeaningfulUserText(c.text))

  if (meaningful.length === 0) {
    return { matched: false, mismatch: false, observedText: '', selector: '', expectedTokens }
  }

  for (const cand of meaningful) {
    const normCand = normalizeToken(cand.text)
    for (const exp of expectedTokens) {
      if (normCand === exp || normCand.includes(exp) || (exp.length >= 3 && exp.includes(normCand))) {
        return {
          matched: true,
          mismatch: false,
          observedText: cand.text,
          selector: cand.selector,
          expectedTokens
        }
      }
    }
  }

  const first = meaningful[0]
  return {
    matched: false,
    mismatch: true,
    observedText: first.text,
    selector: first.selector,
    expectedTokens
  }
}

/**
 * Generates a strictly read-only, bounded in-page script to extract candidate user texts from configured CSS selectors.
 */
export function buildDomExtractionScript(selectors?: string[]): string {
  const list = Array.isArray(selectors) && selectors.length > 0 ? selectors.slice(0, 25) : DEFAULT_DOM_SELECTORS
  const serialized = JSON.stringify(list)
  return `(() => {
    try {
      const sels = ${serialized};
      const out = [];
      for (const sel of sels) {
        if (!sel || typeof sel !== 'string') continue;
        let nodes;
        try { nodes = document.querySelectorAll(sel); } catch { continue; }
        for (let i = 0; i < nodes.length && i < 4; i++) {
          const el = nodes[i];
          const raw = (el.getAttribute && (el.getAttribute('data-oj-user') || el.getAttribute('data-user-name'))) || el.textContent || '';
          const txt = String(raw).replace(/\\s+/g, ' ').trim();
          if (txt && txt.length <= 80) {
            out.push({ selector: sel, text: txt });
          }
          if (out.length >= 24) break;
        }
        if (out.length >= 24) break;
      }
      return out;
    } catch {
      return [];
    }
  })()`
}
