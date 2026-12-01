import { spawn, ChildProcess } from 'node:child_process'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as path from 'node:path'

export class EdgeHLSRecorder {
  private ffmpegProc: ChildProcess | null = null
  private httpServer: http.Server | null = null
  private sessionDir = ''
  private listenPort = 0
  private startedAtMs = 0

  constructor(private readonly baseVideoDir: string) {
    fs.mkdirSync(baseVideoDir, { recursive: true })
  }

  public async start(fps = 5, lanIp = '127.0.0.1'): Promise<{ hlsUrl: string; listenPort: number; startedAtIso: string }> {
    const stamp = new Date().toISOString().replace(/[:.]/g, '-')
    this.sessionDir = path.join(this.baseVideoDir, stamp)
    fs.mkdirSync(this.sessionDir, { recursive: true })
    this.startedAtMs = Date.now()

    if (!this.httpServer) {
      await this.startStaticServer()
    }

    const playlistPath = path.join(this.sessionDir, 'live.m3u8')
    const args = [
      '-y',
      '-f', 'gdigrab',
      '-framerate', String(fps),
      '-i', 'desktop',
      '-c:v', 'libx264',
      '-preset', 'ultrafast',
      '-crf', '28',
      '-pix_fmt', 'yuv420p',
      '-f', 'hls',
      '-hls_time', '10',
      '-hls_list_size', '0',
      '-hls_flags', 'independent_segments+append_list',
      playlistPath
    ]

    try {
      this.ffmpegProc = spawn('ffmpeg', args, { stdio: 'ignore', windowsHide: true })
      this.ffmpegProc.on('error', () => {
        this.ffmpegProc = null
      })
    } catch {
      this.ffmpegProc = null
    }

    const host = (lanIp || '127.0.0.1').trim() || '127.0.0.1'
    const sessionName = path.basename(this.sessionDir)
    return {
      hlsUrl: `http://${host}:${this.listenPort}/${sessionName}/live.m3u8`,
      listenPort: this.listenPort,
      startedAtIso: new Date(this.startedAtMs).toISOString()
    }
  }

  public getListenPort(): number {
    return this.listenPort
  }

  public currentOffsetSec(): number {
    if (!this.startedAtMs) return 0
    return Math.max(0, Math.floor((Date.now() - this.startedAtMs) / 1000))
  }

  public stop(): void {
    if (this.ffmpegProc) {
      this.ffmpegProc.kill()
      this.ffmpegProc = null
    }
    if (this.httpServer) {
      this.httpServer.close()
      this.httpServer = null
    }
  }

  private startStaticServer(): Promise<void> {
    return new Promise((resolve) => {
      this.httpServer = http.createServer((req, res) => {
        res.setHeader('Access-Control-Allow-Origin', '*')
        const urlPath = (req.url || '/').split('?')[0]
        const safeRel = path.normalize(urlPath).replace(/^(\.\.(\/|\\|$))+/, '')
        const targetFile = path.join(this.baseVideoDir, safeRel)
        if (!targetFile.startsWith(path.resolve(this.baseVideoDir)) || !fs.existsSync(targetFile) || fs.statSync(targetFile).isDirectory()) {
          res.statusCode = 404
          res.end('Not found')
          return
        }
        if (targetFile.endsWith('.m3u8')) {
          res.setHeader('Content-Type', 'application/vnd.apple.mpegurl')
        } else if (targetFile.endsWith('.ts')) {
          res.setHeader('Content-Type', 'video/mp2t')
        }
        fs.createReadStream(targetFile).pipe(res)
      })
      this.httpServer.listen(0, '0.0.0.0', () => {
        const addr = this.httpServer?.address()
        if (addr && typeof addr === 'object') {
          this.listenPort = addr.port
        }
        resolve()
      })
    })
  }
}
