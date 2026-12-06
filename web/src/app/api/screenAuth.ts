/**
 * 大屏凭据（18 L-03）：大屏首次注册时由服务器签发，保存在本机。
 * 轮询、重新注册、指挥大屏取数都带上 X-Screen-Token；大屏不需要登录工作人员账号。
 */
const KEY = 'xcpc_screen_cred'

export function getScreenCred(): string {
  try {
    return localStorage.getItem(KEY) || ''
  } catch {
    return ''
  }
}

export function setScreenCred(tok: string) {
  try {
    if (tok) localStorage.setItem(KEY, tok)
    else localStorage.removeItem(KEY)
  } catch {
    // 存储不可用时仅本次有效
  }
}

export function screenHeaders(): Record<string, string> {
  const t = getScreenCred()
  return t ? { 'X-Screen-Token': t } : {}
}
