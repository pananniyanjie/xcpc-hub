/** Convert service errors into short, actionable messages for the interface. */
export function translateApiError(status: number, rawMessage?: string): string {
  const msg = (rawMessage || '').trim()
  if (status === 0) {
    return '无法连接服务器，请检查网络后重试'
  }
  if (status >= 500) {
    return '服务器处理异常，请稍后重试'
  }
  if (status === 401) {
    // 登录失败时服务端会附带剩余尝试次数，原样展示
    if (/还可以尝试 \d+ 次/.test(msg)) return msg
    if (msg === '请先在手机上登录') return msg
    return /账号.*密码.*错误/.test(msg)
      ? '账号或密码错误，请检查后重试'
      : '登录已过期，请重新登录'
  }
  if (/unique constraint|duplicate (?:key|entry)/i.test(msg)) {
    return '编号或简称已被使用，请更换后重试'
  }
  if (/invalid signature/i.test(msg)) {
    return '无法识别此二维码，请确认是本赛事的小票或桌签'
  }

  const readable = /\p{Script=Han}/u.test(msg) && msg.length <= 160 &&
    !/[\r\n{}<>]/.test(msg) &&
    !/\/api\/|\b(?:SQLSTATE|Payload|Error|Exception|panic|sqlite|postgres|mysql|constraint|SELECT|INSERT|DELETE|UPDATE|https?|wss?|HLS|JSON)\b|\b[a-z]+(?:_[a-z0-9]+)+\b|\b[A-Z]+(?:_[A-Z0-9]+)+\b|\b\w+\.go:\d+/i.test(msg)
  if (readable) {
    if (/请|重试|刷新|联系|前往/.test(msg)) return msg
    if (status === 403) return `${msg.replace(/[。！!]$/, '')}，请核对操作权限`
    if (status === 404) return `${msg.replace(/[。！!]$/, '')}，请刷新页面后重试`
    return msg
  }
  if (status === 403) return '你没有执行此操作的权限，请联系赛事管理员'
  if (status === 404) return '未找到相关内容，请刷新页面后重试'
  if (status === 409) return '内容已变化，请刷新页面后重试'
  if (status === 429) return '操作过于频繁，请稍后重试'
  return '操作未成功，请检查输入后重试'
}
