import { ref, watch, onUnmounted } from 'vue'

export interface ControlFrame {
  ver: number
  msg_id: string
  kind: 'HELLO' | 'TELEMETRY' | 'CMD' | 'ACK' | 'EVENT'
  action?: string
  scope?: { type: string; target: string }
  payload?: any
  ts: number
}

export interface ControlWsOptions {
  clientType: 'screen' | 'command' | 'rider' | 'exam'
  contestIdGetter: () => string
  roomId?: string
  clientIdPrefix?: string
  onCommand?: (action: string, payload: any, frame: ControlFrame) => void
}

export function useControlChannel(opts: ControlWsOptions) {
  const connected = ref(false)
  const lastCommand = ref<{ action: string; payload: any; ts: number } | null>(null)
  const storageKey = `xcpc_client_id_${opts.clientType}`
  let clientId = sessionStorage.getItem(storageKey) || ''
  if (!clientId) {
    clientId = `${opts.clientIdPrefix || opts.clientType}_web_${Math.random().toString(36).slice(2, 8)}`
    sessionStorage.setItem(storageKey, clientId)
  }

  let ws: WebSocket | null = null
  let reconnectTimer: number | null = null
  let telemetryTimer: number | null = null
  let stopped = false

  function sendFrame(frame: ControlFrame) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(frame))
    }
  }

  function connect() {
    if (stopped) return
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const cid = opts.contestIdGetter() || 'DEFAULT'
    const qs = new URLSearchParams({
      client_id: clientId,
      client_type: opts.clientType,
      contest_id: cid,
      room_id: opts.roomId || '',
    })
    const wsUrl = `${proto}//${window.location.host}/api/v1/control/ws?${qs.toString()}`
    try {
      ws = new WebSocket(wsUrl)
    } catch {
      scheduleReconnect()
      return
    }

    ws.onopen = () => {
      connected.value = true
      sendFrame({
        ver: 1,
        msg_id: `hello_${Date.now()}`,
        kind: 'HELLO',
        payload: {
          client_id: clientId,
          client_type: opts.clientType,
          name: `Web ${opts.clientType.toUpperCase()} (${window.location.pathname})`,
          room_id: opts.roomId || '',
          contest_id: opts.contestIdGetter() || 'DEFAULT',
          version: '2.0.0-web',
          telemetry: {
            url: window.location.href,
            ua: navigator.userAgent.slice(0, 64),
          },
        },
        ts: Date.now(),
      })
    }

    ws.onmessage = (ev) => {
      try {
        const frame = JSON.parse(ev.data) as ControlFrame
        if (frame.kind === 'CMD' && frame.action) {
          lastCommand.value = {
            action: frame.action,
            payload: frame.payload,
            ts: frame.ts || Date.now(),
          }
          opts.onCommand?.(frame.action, frame.payload, frame)
          sendFrame({
            ver: 1,
            msg_id: frame.msg_id,
            kind: 'ACK',
            payload: { client_id: clientId, ok: true, action: frame.action },
            ts: Date.now(),
          })
        }
      } catch {
        // ignore malformed frames
      }
    }

    ws.onclose = () => {
      connected.value = false
      scheduleReconnect()
    }

    ws.onerror = () => {
      connected.value = false
    }
  }

  function scheduleReconnect() {
    if (stopped || reconnectTimer !== null) return
    reconnectTimer = window.setTimeout(() => {
      reconnectTimer = null
      connect()
    }, 3500)
  }

  function sendTelemetry() {
    if (!connected.value) return
    sendFrame({
      ver: 1,
      msg_id: `tele_${Date.now()}`,
      kind: 'TELEMETRY',
      payload: {
        contest_id: opts.contestIdGetter() || 'DEFAULT',
        telemetry: {
          path: window.location.pathname + window.location.search,
          ts: Date.now(),
        },
      },
      ts: Date.now(),
    })
  }

  connect()
  watch(opts.contestIdGetter, sendTelemetry)
  telemetryTimer = window.setInterval(sendTelemetry, 20000)

  onUnmounted(() => {
    stopped = true
    if (reconnectTimer !== null) clearTimeout(reconnectTimer)
    if (telemetryTimer !== null) clearInterval(telemetryTimer)
    if (ws) ws.close()
  })

  return {
    clientId,
    connected,
    lastCommand,
    sendFrame,
  }
}
