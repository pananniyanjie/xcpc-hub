import * as crypto from 'node:crypto'
import * as net from 'node:net'
import * as os from 'node:os'
import * as tls from 'node:tls'

export interface ControlWSCommand {
  type: string
  cmd_id?: string
  action?: string
  payload?: any
}

export interface ControlWSOptions {
  serverBase: string
  getHelloPayload: () => Record<string, unknown>
  getTelemetryPayload: () => Record<string, unknown>
  onCommand: (cmd: ControlWSCommand) => Promise<void> | void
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

  public sendHelloNow(): void {
    if (this.connected) {
      this.sendJSON({ type: 'HELLO', ...this.opts.getHelloPayload() })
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

    sock.on('connect', () => {
      const req = [
        `GET /api/v1/control/ws HTTP/1.1`,
        `Host: ${u.host}`,
        `Upgrade: websocket`,
        `Connection: Upgrade`,
        `Sec-WebSocket-Key: ${wsKey}`,
        `Sec-WebSocket-Version: 13`,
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
          sock.destroy()
          return
        }
        this.rawBuf = this.rawBuf.subarray(headerEnd + 4)
        this.handshakeDone = true
        this.retryMs = 1000
        this.setConnected(true)
        this.sendJSON({ type: 'HELLO', ...this.opts.getHelloPayload() })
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
    sock.on('error', () => {
      sock.destroy()
    })
  }

  private startHeartbeat(): void {
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer)
    this.heartbeatTimer = setInterval(() => {
      if (this.connected) {
        this.sendJSON({ type: 'TELEMETRY', ...this.opts.getTelemetryPayload() })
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
      if (msg && msg.type === 'COMMAND') {
        Promise.resolve(this.opts.onCommand(msg))
          .then(() => {
            if (msg.cmd_id) {
              const hello = this.opts.getHelloPayload()
              this.sendJSON({
                type: 'ACK',
                cmd_id: msg.cmd_id,
                client_id: hello.client_id,
                status: 'OK'
              })
            }
          })
          .catch(() => {
            if (msg.cmd_id) {
              const hello = this.opts.getHelloPayload()
              this.sendJSON({
                type: 'ACK',
                cmd_id: msg.cmd_id,
                client_id: hello.client_id,
                status: 'ERROR'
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
