import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { useSessionStore } from './session'
import { useContestStore } from './contest'
import { useNotifyStore } from './notify'

export type RealtimeHandler = (payload: any, msg: any) => void

/** 当前在移动工作台内时，提醒跳转到移动端页面 */
function onMobile() {
  return typeof location !== 'undefined' && (location.pathname === '/m' || location.pathname.startsWith('/m/'))
}

export const useRealtimeStore = defineStore('realtime', () => {
  const connected = ref<boolean>(true)
  const everConnected = ref<boolean>(false)
  const reconnecting = ref<boolean>(false)
  const lastEventAt = ref<number>(Date.now())

  let ws: WebSocket | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null
  let backoffMs = 1200
  let stopped = false

  const listeners = new Map<string, Set<RealtimeHandler>>()

  function on(topic: string, fn: RealtimeHandler): () => void {
    let set = listeners.get(topic)
    if (!set) {
      set = new Set()
      listeners.set(topic, set)
    }
    set.add(fn)
    return () => {
      set?.delete(fn)
    }
  }

  function emit(topic: string, payload: any, raw: any) {
    const set = listeners.get(topic)
    if (set) {
      set.forEach((fn) => {
        try {
          fn(payload, raw)
        } catch {
          // Listener error isolated
        }
      })
    }
    const wildcard = listeners.get('*')
    if (wildcard) {
      wildcard.forEach((fn) => {
        try {
          fn(payload, raw)
        } catch {
          // Ignore
        }
      })
    }
  }

  function connect() {
    const session = useSessionStore()
    const contest = useContestStore()
    const notify = useNotifyStore()

    stopped = false
    if (reconnectTimer) {
      clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
    if (ws) {
      try {
        ws.onclose = null
        ws.close()
      } catch {
        // Ignore
      }
      ws = null
    }

    if (!session.token) {
      connected.value = true
      reconnecting.value = false
      return
    }

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const params = new URLSearchParams()
    params.set('token', session.token)
    if (contest.currentContestId) {
      params.set('contest_id', contest.currentContestId)
    }
    // 服务器实际发布的主题：新告警 / 新工单 / 检录走 proctor；研判与工单状态变化走 alerts / tickets
    params.set(
      'topics',
      'stage,clock,proctor,alerts,tickets,balloon,print,device,command-receipt,broadcast,feed,scoreboard,screen,photo'
    )

    const url = `${proto}//${window.location.host}/api/v1/console/ws?${params.toString()}`
    try {
      ws = new WebSocket(url)
    } catch {
      scheduleReconnect()
      return
    }

    ws.onopen = () => {
      connected.value = true
      everConnected.value = true
      reconnecting.value = false
      backoffMs = 1200
      lastEventAt.value = Date.now()
      notify.flushOfflineQueue()
    }

    ws.onmessage = (ev) => {
      lastEventAt.value = Date.now()
      try {
        const msg = JSON.parse(ev.data)
        let topic = msg.topic || msg.type || 'system'
        const payload = msg.data ?? msg.payload ?? msg

        // 把服务器主题归一为页面使用的 alert / ticket / checkin：
        //   proctor + alert_type        → alert（新告警，action=created）
        //   proctor + helpdesk_ticket   → ticket（新工单，action=created）
        //   proctor + checkin_stage     → checkin
        //   alerts / tickets            → alert / ticket（状态变化，action=updated）
        if (topic === 'proctor') {
          if (payload?.event === 'helpdesk_ticket') {
            topic = 'ticket'
            payload.action = 'created'
          } else if (payload?.event === 'checkin_stage') {
            topic = 'checkin'
          } else if (payload?.alert_type) {
            topic = 'alert'
            payload.action = 'created'
          }
        } else if (topic === 'alerts') {
          topic = 'alert'
          payload.action = payload.action || 'updated'
        } else if (topic === 'tickets') {
          topic = 'ticket'
          payload.action = payload.action || 'updated'
        }

        if (topic === 'clock' && payload?.unix_ms) {
          contest.applyServerClockMs(Number(payload.unix_ms))
        }
        if (topic === 'stage' && payload?.contest_id) {
          contest.patchContestStage(payload.contest_id, {
            exam_stage: payload.exam_stage || payload.stage,
          })
        }
        if (topic === 'alert' && payload?.action === 'created' && session.allowsRoom(payload.room_id)) {
          const high = payload.severity === 'CRITICAL' || payload.severity === 'HIGH'
          notify.pushNotification({
            category: 'alert',
            title: `${high ? '高危' : '可疑'} · ${payload.seat_code ? payload.seat_code + ' ' : ''}${payload.title || '监考告警'}`,
            summary: '检测到异常行为，请及时研判',
            routePath: onMobile()
              ? (payload.id ? `/m/alerts/${encodeURIComponent(payload.id)}` : '/m/inbox')
              : (payload.id ? `/console/alerts?id=${encodeURIComponent(payload.id)}` : '/console/alerts'),
            severity: high ? 'danger' : 'warn',
          })
        }
        if (topic === 'ticket' && payload?.action === 'created' && session.allowsRoom(payload.room_id)) {
          notify.pushNotification({
            category: 'ticket',
            title: `求助 · ${payload.seat_code ? payload.seat_code + ' ' : ''}${payload.message || '现场求助'}`,
            summary: '选手发起现场协助请求',
            routePath: onMobile() ? '/m/inbox' : (payload.id ? `/console/tickets?id=${encodeURIComponent(payload.id)}` : '/console/tickets'),
            severity: 'warn',
          })
        }
        if (
          topic === 'balloon' &&
          (payload?.status === 'PENDING' || payload?.action === 'created') &&
          session.hasPerm(['balloon.view', 'balloon.deliver', 'balloon.manage']) &&
          session.allowsRoom(payload.room_id)
        ) {
          notify.playBeep('order')
        }
        if (
          topic === 'print' &&
          (payload?.status === 'QUEUED' || payload?.action === 'created') &&
          session.hasPerm(['print.view', 'print.manage']) &&
          session.allowsRoom(payload.room_id)
        ) {
          notify.playBeep('order')
        }
        if (topic === 'broadcast' && payload) {
          notify.pushNotification({
            category: 'broadcast',
            title: payload.title || '全场通知',
            summary: payload.content || '',
            routePath: onMobile() ? '/m/inbox' : '/console/broadcast',
            severity: payload.level === 'URGENT' ? 'danger' : 'info',
          })
        }

        emit(topic, payload, msg)
      } catch {
        // Ignore malformed frame
      }
    }

    ws.onerror = () => {
      // Handled in onclose
    }

    ws.onclose = () => {
      ws = null
      if (stopped) return
      connected.value = false
      reconnecting.value = true
      scheduleReconnect()
    }
  }

  function scheduleReconnect() {
    if (stopped || reconnectTimer) return
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null
      backoffMs = Math.min(10000, Math.round(backoffMs * 1.5))
      connect()
    }, backoffMs)
  }

  function disconnect() {
    stopped = true
    if (reconnectTimer) {
      clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
    if (ws) {
      try {
        ws.onclose = null
        ws.close()
      } catch {
        // Ignore
      }
      ws = null
    }
    connected.value = true
    reconnecting.value = false
  }

  const session = useSessionStore()
  const contest = useContestStore()

  watch(
    () => [session.token, contest.currentContestId],
    ([tok]) => {
      if (tok) {
        connect()
      } else {
        disconnect()
      }
    }
  )

  return {
    connected,
    everConnected,
    reconnecting,
    lastEventAt,
    connect,
    disconnect,
    on,
  }
})
