import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, getStoredToken, storeToken } from '@/app/api/client'

export interface RoleBindingView {
  id: string
  role_id: string
  role_code: string
  role_name: string
  contest_id: string
  room_ids: string[]
  org_ids: string[]
  team_ids: string[]
}

export interface SessionProfile {
  user_id: string
  username: string
  display_name: string
  role: string
  role_codes: string[]
  role_names: string[]
  permissions: string[]
  has_wildcard: boolean
  room_scopes: string[]
  org_scopes: string[]
  team_scopes: string[]
  default_home: string
  bindings: RoleBindingView[]
}

export const useSessionStore = defineStore('session', () => {
  const token = ref<string>(getStoredToken())
  const profile = ref<SessionProfile | null>(null)
  const loaded = ref<boolean>(false)
  const loading = ref<boolean>(false)
  const preferredHome = ref<string>(localStorage.getItem('xcpc_preferred_home') || '')

  const isAuthenticated = computed(() => Boolean(token.value && profile.value))

  const displayName = computed(() => profile.value?.display_name || profile.value?.username || '访客')

  const roleSummary = computed(() => {
    const names = profile.value?.role_names || []
    return names.length > 0 ? names.join(' · ') : '工作人员'
  })

  const defaultHome = computed(() => {
    if (preferredHome.value) return preferredHome.value
    return profile.value?.default_home || '/console/overview'
  })

  function hasPerm(permCode?: string | string[]): boolean {
    if (!permCode) return true
    const p = profile.value
    if (!p) return false
    if (p.has_wildcard || p.permissions?.includes('*')) return true
    const required = Array.isArray(permCode) ? permCode : [permCode]
    return required.some((code) => p.permissions?.includes(code))
  }

  function hasAnyPerm(codes: string[]): boolean {
    return hasPerm(codes)
  }

  function allowsRoom(roomId?: string): boolean {
    if (!roomId || roomId === 'all') return true
    const p = profile.value
    if (!p) return false
    if (p.has_wildcard) return true
    const scopes = p.room_scopes || []
    if (scopes.length === 0 || scopes.includes('all') || scopes.includes('*')) return true
    return scopes.includes(roomId)
  }

  function allowsOrg(orgId?: string): boolean {
    if (!orgId || orgId === 'all') return true
    const p = profile.value
    if (!p) return false
    if (p.has_wildcard) return true
    const scopes = p.org_scopes || []
    if (scopes.length === 0 || scopes.includes('all') || scopes.includes('*')) return true
    return scopes.includes(orgId)
  }

  function setToken(newToken: string, remember = true) {
    token.value = newToken
    storeToken(newToken, remember)
  }

  async function fetchMe(): Promise<SessionProfile | null> {
    if (!token.value) {
      profile.value = null
      loaded.value = true
      return null
    }
    loading.value = true
    try {
      const me = await api.get<SessionProfile>('/api/v1/me')
      profile.value = me
      loaded.value = true
      return me
    } catch {
      setToken('')
      profile.value = null
      loaded.value = true
      return null
    } finally {
      loading.value = false
    }
  }

  async function ensureLoaded(): Promise<SessionProfile | null> {
    if (loaded.value && (profile.value || !token.value)) {
      return profile.value
    }
    return fetchMe()
  }

  async function login(username: string, password: string, remember = true): Promise<SessionProfile> {
    const res = await api.post<{ token: string }>('/api/v1/auth/login', { username, password })
    setToken(res.token, remember)
    const me = await fetchMe()
    if (!me) {
      throw new Error('登录状态校验失败，请重试')
    }
    return me
  }

  /** 扫码登录：手机确认后由轮询拿到的凭证完成登录 */
  async function loginWithToken(tok: string, remember = true): Promise<SessionProfile> {
    setToken(tok, remember)
    const me = await fetchMe()
    if (!me) throw new Error('登录状态校验失败，请重试')
    return me
  }

  async function qrLogin(qrToken: string): Promise<SessionProfile> {
    const res = await api.post<{ token: string }>('/api/v1/auth/qr-login', { token: qrToken })
    setToken(res.token)
    const me = await fetchMe()
    if (!me) {
      throw new Error('扫码登录已失效，请重新扫描登录卡')
    }
    return me
  }

  async function savePreferences(payload: { preferred_home?: string; password?: string }) {
    await api.put('/api/v1/me/preferences', payload)
    if (payload.preferred_home !== undefined) {
      preferredHome.value = payload.preferred_home
      if (payload.preferred_home) {
        localStorage.setItem('xcpc_preferred_home', payload.preferred_home)
      } else {
        localStorage.removeItem('xcpc_preferred_home')
      }
    }
  }

  function logout() {
    setToken('')
    profile.value = null
    loaded.value = true
  }

  return {
    loginWithToken,
    token,
    profile,
    loaded,
    loading,
    preferredHome,
    isAuthenticated,
    displayName,
    roleSummary,
    defaultHome,
    hasPerm,
    hasAnyPerm,
    allowsRoom,
    allowsOrg,
    setToken,
    fetchMe,
    ensureLoaded,
    login,
    qrLogin,
    savePreferences,
    logout,
  }
})
