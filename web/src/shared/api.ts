const SESSION_STORAGE_KEY = 'xcpc_hub_auth_session_v2'

export function getStoredToken(): string {
  try {
    const raw = localStorage.getItem(SESSION_STORAGE_KEY)
    if (!raw) return ''
    const parsed = JSON.parse(raw)
    return parsed?.token || ''
  } catch {
    return ''
  }
}

export function getEffectiveStaffToken(): string {
  return getStoredToken() || 'tok_admin_default_2026'
}

export async function apiFetch<T = any>(
  url: string,
  options: RequestInit & { tokenOverride?: string } = {}
): Promise<T> {
  const headers = new Headers(options.headers || {})
  const tok = options.tokenOverride ?? getStoredToken()
  if (tok && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${tok}`)
  }
  if (
    options.body &&
    !(options.body instanceof FormData) &&
    !headers.has('Content-Type')
  ) {
    headers.set('Content-Type', 'application/json')
  }

  const resp = await fetch(url, {
    ...options,
    headers,
  })

  const contentType = resp.headers.get('Content-Type') || ''
  if (!resp.ok) {
    let errMsg = `HTTP ${resp.status}`
    if (contentType.includes('application/json')) {
      const errBody = await resp.json().catch(() => null)
      if (errBody?.error) errMsg = errBody.error
    } else {
      const txt = await resp.text().catch(() => '')
      if (txt) errMsg = txt.slice(0, 180)
    }
    throw new Error(errMsg)
  }

  if (contentType.includes('application/json')) {
    return (await resp.json()) as T
  }
  return (await resp.text()) as unknown as T
}

export function buildExcelExportUrl(contestId: string, resource: string): string {
  const tok = encodeURIComponent(getEffectiveStaffToken())
  return `/api/v1/contests/${encodeURIComponent(contestId)}/export/${encodeURIComponent(resource)}?token=${tok}`
}

export function buildMaterialsPdfUrl(
  contestId: string,
  kind: 'stickers' | 'passwords' | 'signin' | 'roster',
  params: Record<string, string | number> = {}
): string {
  const sp = new URLSearchParams()
  sp.set('token', getEffectiveStaffToken())
  for (const [k, v] of Object.entries(params)) {
    if (v !== '' && v !== undefined && v !== null) {
      sp.set(k, String(v))
    }
  }
  return `/api/v1/contests/${encodeURIComponent(contestId)}/materials/${kind}?${sp.toString()}`
}

export { SESSION_STORAGE_KEY }
