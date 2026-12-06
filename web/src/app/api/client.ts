import { translateApiError } from './errors'

export class ApiRequestError extends Error {
  status: number
  code?: string
  raw?: any

  constructor(message: string, status: number, code?: string, raw?: any) {
    super(message)
    this.name = 'ApiRequestError'
    this.status = status
    this.code = code
    this.raw = raw
  }
}

export interface RequestOptions extends RequestInit {
  timeoutMs?: number
  retries?: number
  responseType?: 'json' | 'blob' | 'text'
}

const REMEMBER_MS = 7 * 24 * 3600 * 1000

/**
 * 登录凭证：勾选“保持登录 7 天”时存 localStorage 并记录到期时间，否则只存 sessionStorage（关闭浏览器即失效）。
 */
export function getStoredToken(): string {
  try {
    const exp = Number(localStorage.getItem('xcpc_token_exp') || 0)
    if (exp && Date.now() > exp) {
      localStorage.removeItem('xcpc_token')
      localStorage.removeItem('xcpc_token_exp')
    }
    return localStorage.getItem('xcpc_token') || sessionStorage.getItem('xcpc_token') || ''
  } catch {
    return ''
  }
}

export function storeToken(token: string, remember = true) {
  try {
    localStorage.removeItem('xcpc_token')
    localStorage.removeItem('xcpc_token_exp')
    sessionStorage.removeItem('xcpc_token')
    if (!token) return
    if (remember) {
      localStorage.setItem('xcpc_token', token)
      localStorage.setItem('xcpc_token_exp', String(Date.now() + REMEMBER_MS))
    } else {
      sessionStorage.setItem('xcpc_token', token)
    }
  } catch {
    // 存储不可用（隐私模式）时只保留内存中的会话
  }
}

export async function apiRequest<T = any>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { timeoutMs = 12000, retries = 0, responseType = 'json', headers: extraHeaders, ...rest } = opts
  const token = getStoredToken()
  const headers = new Headers(extraHeaders || {})
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`)
  }
  if (rest.body && typeof rest.body === 'string' && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  let attempt = 0
  while (true) {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), timeoutMs)
    try {
      const resp = await fetch(path, { ...rest, headers, signal: ctrl.signal })
      clearTimeout(timer)

      if (!resp.ok) {
        let errBody: any = null
        try {
          errBody = await resp.json()
        } catch {
          // Non-JSON error body
        }
        const humanMsg = translateApiError(resp.status, errBody?.error || errBody?.message)
        throw new ApiRequestError(humanMsg, resp.status, errBody?.code, errBody)
      }

      if (responseType === 'blob') {
        return (await resp.blob()) as unknown as T
      }
      if (responseType === 'text') {
        return (await resp.text()) as unknown as T
      }
      const text = await resp.text()
      return (text ? JSON.parse(text) : {}) as T
    } catch (err: any) {
      clearTimeout(timer)
      if (err instanceof ApiRequestError) {
        throw err
      }
      if (attempt < retries) {
        attempt++
        await new Promise((r) => setTimeout(r, 400 * attempt))
        continue
      }
      throw new ApiRequestError(translateApiError(0, err?.message), 0)
    }
  }
}

export const api = {
  get: <T = any>(path: string, opts?: RequestOptions) => apiRequest<T>(path, { ...opts, method: 'GET' }),
  post: <T = any>(path: string, body?: any, opts?: RequestOptions) =>
    apiRequest<T>(path, { ...opts, method: 'POST', body: body !== undefined ? JSON.stringify(body) : undefined }),
  put: <T = any>(path: string, body?: any, opts?: RequestOptions) =>
    apiRequest<T>(path, { ...opts, method: 'PUT', body: body !== undefined ? JSON.stringify(body) : undefined }),
  del: <T = any>(path: string, opts?: RequestOptions) => apiRequest<T>(path, { ...opts, method: 'DELETE' }),
  download: (path: string, body?: any) =>
    apiRequest<Blob>(path, {
      method: body !== undefined ? 'POST' : 'GET',
      body: body !== undefined ? JSON.stringify(body) : undefined,
      responseType: 'blob',
      timeoutMs: 30000,
    }),
}
