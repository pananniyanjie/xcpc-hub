import * as crypto from 'node:crypto'
import * as net from 'node:net'
import * as os from 'node:os'
import * as tls from 'node:tls'

export interface ControlWSCommand {
  kind?: string
  type?: string
  msg_id?: string
  cmd_id?: string
  action?: string
  payload?: any
}

/** onCommand 返回此值表示“现在不回报”，由调用方稍后用 sendCommandResult 补报（如重启客户端后）。 */
export const DEFER_RESULT = '__xcpc_defer_result__'

export interface ControlWSOptions {
  serverBase: string
  getHelloPayload: () => Record<string, unknown>
  getTelemetryPayload: () => Record<string, unknown>
  /** 返回值（字符串）作为回执说明；抛出异常表示执行失败。只有动作真正完成后才回报 EXECUTED。 */
  onCommand: (cmd: ControlWSCommand) => Promise<string | void> | string | void
  onConnectionChange?: (connected: boolean) => void
}

/**
 * Zero-dependency RFC 6455 WebSocket client for /api/v1/control/ws.
 * Handles HELLO registration, 10s TELEMETRY heartbeats, COMMAND dispatch + ACK replies,
 * and exponential backoff reconnection.
 */
export class ControlWSClient {
  private socket: net.Socket | tls.TLSSocket | null = null
  private connected = false
  private stopped = false
  private retryMs = 1000
  private retryTimer: NodeJS.Timeout | null = null
  private heartbeatTimer: NodeJS.Timeout | null = null
  private handshakeDone = false
  private rawBuf = Buffer.alloc(0)
  /** 最近一次连接失败的原因（显示在本机设置里，便于现场排查“连不上服务器”） */
  private lastError = ''
  private lastErrorAt = 0

  constructor(private readonly opts: ControlWSOptions) {}

  public start(): void {
    this.stopped = false
    this.connect()
  }

  public stop(): void {
    this.stopped = true
    if (this.retryTimer) clearTimeout(this.retryTimer)
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer)
    this.retryTimer = null
    this.heartbeatTimer = null
    if (this.socket) {
      this.socket.destroy()
      this.socket = null
    }
    this.setConnected(false)
  }

  public getLastError(): { message: string; at: number } {
    return { message: this.lastError, at: this.lastErrorAt }
  }

  private fail(message: string): void {
    this.lastError = message
    this.lastErrorAt = Date.now()
    console.warn(`[control-ws] ${message}`)
  }

  public isConnected(): boolean {
    return this.connected
  }

  public sendJSON(obj: Record<string, unknown>): boolean {
    if (!this.socket || !this.connected || !this.handshakeDone) return false
    try {
      const frame = encodeClientTextFrame(JSON.stringify(obj))
      this.socket.write(frame)
      return true
    } catch {
      return false
    }
  }

  /** 补报指令结果（服务端只接受仍处于“已发出”状态的回执）。 */
  public sendCommandResult(msgId: string, action: string, ok: boolean, message: string): boolean {
    const hello = this.opts.getHelloPayload()
    return this.sendJSON({
      ver: 1,
      msg_id: msgId,
      kind: 'COMMAND_RESULT',
      action,
      payload: ok
        ? { ok: true, client_id: hello.client_id, status: 'EXECUTED', message }
        : { ok: false, client_id: hello.client_id, status: 'FAILED', error: message },
      ts: Date.now()
    })
  }

  public sendHelloNow(): void {
    if (this.connected) {
      this.sendJSON({
        ver: 1,
        msg_id: `hello_${Date.now()}`,
        kind: 'HELLO',
        payload: this.opts.getHelloPayload(),
        ts: Date.now()
      })
    }
  }

  private setConnected(next: boolean): void {
    if (this.connected !== next) {
      this.connected = next
      this.opts.onConnectionChange?.(next)
    }
  }

  private connect(): void {
    if (this.stopped) return
    let u: URL
    try {
      u = new URL(this.opts.serverBase)
    } catch {
      this.fail(`服务器地址无效：${this.opts.serverBase || '（未配置）'}`)
      this.scheduleReconnect()
      return
    }
    const isSecure = u.protocol === 'https:' || u.protocol === 'wss:'
    const port = Number(u.port) || (isSecure ? 443 : 80)
    const host = u.hostname
    const wsKey = crypto.randomBytes(16).toString('base64')

    this.handshakeDone = false
    this.rawBuf = Buffer.alloc(0)

    const sock = isSecure
      ? tls.connect({ host, port, servername: host })
      : net.createConnection({ host, port })
    this.socket = sock

    const hello = this.opts.getHelloPayload()
    const qs = new URLSearchParams({
      client_id: String(hello.client_id || ''),
      client_type: String(hello.client_type || 'exam'),
      contest_id: String(hello.contest_id || ''),
      room_id: String(hello.room_id || '')
    }).toString()

    sock.on('connect', () => {
      const req = [
        `GET /api/v1/control/ws?${qs} HTTP/1.1`,
        `Host: ${u.host}`,
        `Upgrade: websocket`,
        `Connection: Upgrade`,
        `Sec-WebSocket-Key: ${wsKey}`,
        `Sec-WebSocket-Version: 13`,
        `X-Machine-FP: ${String(hello.machine_fp || '')}`,
        `User-Agent: xcpc-exam-client/2.1 (${os.platform()})`,
        '',
        ''
      ].join('\r\n')
      sock.write(req)
    })

    sock.on('data', (chunk: Buffer) => {
      this.rawBuf = Buffer.concat([this.rawBuf, chunk])
      if (!this.handshakeDone) {
        const headerEnd = this.rawBuf.indexOf('\r\n\r\n')
        if (headerEnd < 0) return
        const head = this.rawBuf.subarray(0, headerEnd).toString('utf-8')
        if (!head.startsWith('HTTP/1.1 101')) {
          this.fail(`服务器拒绝连接：${head.split('\r\n')[0] || '响应无效'}（地址 ${u.host} 可能不是竞赛助手服务器，或中间有代理）`)
          sock.destroy()
          return
        }
        this.rawBuf = this.rawBuf.subarray(headerEnd + 4)
        this.handshakeDone = true
        this.retryMs = 1000
        this.lastError = ''
        this.setConnected(true)
        this.sendHelloNow()
        this.startHeartbeat()
      }
      this.drainFrames()
    })

    const onDisconnect = () => {
      if (this.heartbeatTimer) {
        clearInterval(this.heartbeatTimer)
        this.heartbeatTimer = null
      }
      this.setConnected(false)
      this.socket = null
      this.scheduleReconnect()
    }

    sock.on('close', onDisconnect)
    sock.on('error', (err: NodeJS.ErrnoException) => {
      const hint: Record<string, string> = {
        ECONNREFUSED: '端口没有服务在监听（服务器未启动或端口不对）',
        ETIMEDOUT: '连接超时（网络不通或被防火墙拦截）',
        EHOSTUNREACH: '主机不可达（网段不通）',
        ENETUNREACH: '网络不可达',
        ENOTFOUND: '域名无法解析',
        ECONNRESET: '连接被重置（防火墙或代理中断）',
      }
      this.fail(`无法连接 ${host}:${port}：${hint[err.code || ''] || err.message}`)
      sock.destroy()
    })
  }

  private startHeartbeat(): void {
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer)
    this.heartbeatTimer = setInterval(() => {
      if (this.connected) {
        const hello = this.opts.getHelloPayload()
        this.sendJSON({
          ver: 1,
          msg_id: `tele_${Date.now()}`,
          kind: 'TELEMETRY',
          payload: {
            ...hello,
            telemetry: this.opts.getTelemetryPayload()
          },
          ts: Date.now()
        })
      }
    }, 10000)
  }

  private scheduleReconnect(): void {
    if (this.stopped || this.retryTimer) return
    const wait = this.retryMs
    this.retryMs = Math.min(15000, this.retryMs * 2)
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null
      this.connect()
    }, wait)
  }

  private drainFrames(): void {
    while (this.rawBuf.length >= 2) {
      const b0 = this.rawBuf[0]
      const b1 = this.rawBuf[1]
      const opcode = b0 & 0x0f
      const masked = (b1 & 0x80) !== 0
      let payloadLen = b1 & 0x7f
      let offset = 2

      if (payloadLen === 126) {
        if (this.rawBuf.length < 4) return
        payloadLen = this.rawBuf.readUInt16BE(2)
        offset = 4
      } else if (payloadLen === 127) {
        if (this.rawBuf.length < 10) return
        const hi = this.rawBuf.readUInt32BE(2)
        const lo = this.rawBuf.readUInt32BE(6)
        payloadLen = hi * 4294967296 + lo
        offset = 10
      }

      const maskLen = masked ? 4 : 0
      if (this.rawBuf.length < offset + maskLen + payloadLen) return

      const payload = Buffer.from(this.rawBuf.subarray(offset + maskLen, offset + maskLen + payloadLen))
      if (masked) {
        const mask = this.rawBuf.subarray(offset, offset + 4)
        for (let i = 0; i < payload.length; i++) {
          payload[i] ^= mask[i % 4]
        }
      }
      this.rawBuf = this.rawBuf.subarray(offset + maskLen + payloadLen)

      if (opcode === 0x08) {
        // 服务器关闭连接时附带原因（例如设备指纹不匹配）
        const code = payload.length >= 2 ? payload.readUInt16BE(0) : 0
        const reason = payload.length > 2 ? payload.subarray(2).toString('utf-8') : ''
        if (code && code !== 1000) this.fail(`服务器关闭连接（${code}）${reason ? `：${reason}` : ''}`)
        this.socket?.destroy()
        return
      } else if (opcode === 0x09) {
        // Ping -> Pong
        this.socket?.write(encodeClientControlFrame(0x0a, payload))
      } else if (opcode === 0x01) {
        this.handleTextMessage(payload.toString('utf-8'))
      }
    }
  }

  private handleTextMessage(raw: string): void {
    try {
      const msg = JSON.parse(raw) as ControlWSCommand
      if (msg && (msg.kind === 'CMD' || msg.type === 'COMMAND')) {
        const msgId = msg.msg_id || msg.cmd_id || ''
        if (msgId) {
          // 先回报“已送达”（客户端已收到），执行完再回报“已执行 / 失败”
          const hello = this.opts.getHelloPayload()
          this.sendJSON({
            ver: 1,
            msg_id: msgId,
            kind: 'COMMAND_ACK',
            action: msg.action || '',
            payload: { client_id: hello.client_id, status: 'DELIVERED' },
            ts: Date.now()
          })
        }
        Promise.resolve(this.opts.onCommand(msg))
          .then((note) => {
            if (note === DEFER_RESULT) return
            if (msgId) {
              const hello = this.opts.getHelloPayload()
              this.sendJSON({
                ver: 1,
                msg_id: msgId,
                kind: 'COMMAND_RESULT',
                action: msg.action || '',
                payload: { ok: true, client_id: hello.client_id, status: 'EXECUTED', message: typeof note === 'string' ? note : '' },
                ts: Date.now()
              })
            }
          })
          .catch((err: any) => {
            if (msgId) {
              const hello = this.opts.getHelloPayload()
              this.sendJSON({
                ver: 1,
                msg_id: msgId,
                kind: 'COMMAND_RESULT',
                action: msg.action || '',
                payload: {
                  ok: false,
                  client_id: hello.client_id,
                  status: 'FAILED',
                  error: err?.message || '指令执行失败'
                },
                ts: Date.now()
              })
            }
          })
      }
    } catch {
      // Ignore malformed frame
    }
  }
}

function encodeClientTextFrame(text: string): Buffer {
  return encodeClientControlFrame(0x01, Buffer.from(text, 'utf-8'))
}

function encodeClientControlFrame(opcode: number, payload: Buffer): Buffer {
  const mask = crypto.randomBytes(4)
  const len = payload.length
  let header: Buffer
  if (len < 126) {
    header = Buffer.alloc(6)
    header[0] = 0x80 | (opcode & 0x0f)
    header[1] = 0x80 | len
    mask.copy(header, 2)
  } else if (len < 65536) {
    header = Buffer.alloc(8)
    header[0] = 0x80 | (opcode & 0x0f)
    header[1] = 0x80 | 126
    header.writeUInt16BE(len, 2)
    mask.copy(header, 4)
  } else {
    header = Buffer.alloc(14)
    header[0] = 0x80 | (opcode & 0x0f)
    header[1] = 0x80 | 127
    header.writeUInt32BE(Math.floor(len / 4294967296), 2)
    header.writeUInt32BE(len >>> 0, 6)
    mask.copy(header, 10)
  }

  const maskedPayload = Buffer.alloc(len)
  for (let i = 0; i < len; i++) {
    maskedPayload[i] = payload[i] ^ mask[i % 4]
  }
  return Buffer.concat([header, maskedPayload])
}
