import { spawn, ChildProcess } from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'

/**
 * 考试机桌面录像（06 §5）。
 *
 * - 本机持续录制 2 秒一段的 HLS 分片，整场保留在本机作为兜底证据（S-02）；
 *   播放列表只列最近 15 分钟（450 段），用作事件回溯的滚动缓存。
 * - 不在本机开放任何 HTTP 服务（S-01）。画面只通过“出站推流”送到服务器：
 *   服务器下发 REQUEST_LIVE_PUSH 后，在有效期内把新分片逐个上传到 /media/push；
 *   下发 START_STREAM_AND_BACKFILL 时，先把事件前的分片上传到 /media/backfill（B-03），再持续推流。
 * - 每个分片上传时带上时长和开始时间（取自 EXT-X-PROGRAM-DATE-TIME），服务器据此生成直播和录像播放列表。
 */

export interface PushTarget {
  serverBase: string
  contestId: string
  clientId: string
  /** 设备凭据（配对时签发），放在 X-Device-Token 头里 */
  token?: string
  /** 服务器时间 - 本机时间（毫秒），上报分片开始时间时换算为服务器时间 */
  clockOffsetMs?: number
}

interface Segment {
  name: string
  dur: number
  startMs: number
}

export class EdgeHLSRecorder {
  private ffmpegProc: ChildProcess | null = null
  private sessionDir = ''
  private startedAtMs = 0

  private pushUntil = 0
  private pushTimer: NodeJS.Timeout | null = null
  private pushTarget: PushTarget | null = null
  private lastPushed = ''
  private pushing = false
  private backfillQueue: { recId: string; fromMs: number; target: PushTarget }[] = []
  private backfilling = false
  private lastRecorderError = ''
  /** 最近 60 秒内成功上传的分片（用于计算上行码率） */
  private uploadLog: { t: number; bytes: number }[] = []

  constructor(private readonly baseVideoDir: string) {
    fs.mkdirSync(baseVideoDir, { recursive: true })
  }

  public isRecording(): boolean {
    return !!this.sessionDir
  }

  /** 录屏进程是否正在运行 */
  public isAlive(): boolean {
    return !!this.ffmpegProc && this.ffmpegProc.exitCode === null
  }

  /**
   * 找录屏组件 ffmpeg：环境变量 XCPC_FFMPEG → 安装目录 resources/ffmpeg/ffmpeg.exe → 程序同级 ffmpeg/ffmpeg.exe → 系统 PATH。
   * 发布包会把 ffmpeg 放进 resources/ffmpeg；考试机通常没有自装 ffmpeg。
   */
  public static resolveFfmpeg(): string {
    const exe = process.platform === 'win32' ? 'ffmpeg.exe' : 'ffmpeg'
    const candidates = [
      process.env.XCPC_FFMPEG || '',
      (process as any).resourcesPath ? path.join((process as any).resourcesPath, 'ffmpeg', exe) : '',
      path.join(path.dirname(process.execPath), 'ffmpeg', exe),
      path.join(path.dirname(process.execPath), exe)
    ].filter(Boolean)
    for (const c of candidates) {
      try {
        if (fs.statSync(c).isFile()) return c
      } catch {
        /* 继续找下一个 */
      }
    }
    return 'ffmpeg'
  }

  public async start(fps = 5): Promise<{ startedAtIso: string }> {
    if (this.isAlive()) return { startedAtIso: new Date(this.startedAtMs).toISOString() }
    const stamp = new Date().toISOString().replace(/[:.]/g, '-')
    this.sessionDir = path.join(this.baseVideoDir, stamp)
    fs.mkdirSync(this.sessionDir, { recursive: true })
    this.startedAtMs = Date.now()
    this.lastRecorderError = ''
    this.spawnWithEncoder(fps, 0)
    return { startedAtIso: new Date(this.startedAtMs).toISOString() }
  }

  /**
   * 依次尝试编码器：libx264（完整版 ffmpeg）→ h264_mf（Windows 自带的 Media Foundation 编码器，LGPL 版 ffmpeg 也有）。
   * 某个编码器启动后几秒内就退出，视为不可用，换下一个。
   */
  private spawnWithEncoder(fps: number, idx: number): void {
    // 顺序：软件编码 libx264 → Windows 自带 Media Foundation → Intel / AMD / NVIDIA 显卡硬件编码。
    // Windows N 版或精简镜像没有 Media Foundation 时，靠显卡编码兜底；全部失败才报“无法录屏”。
    const encoders: string[][] = [
      ['-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '28', '-pix_fmt', 'yuv420p'],
      ['-c:v', 'h264_mf', '-b:v', '1200k', '-pix_fmt', 'nv12'],
      ['-c:v', 'h264_qsv', '-b:v', '1200k', '-pix_fmt', 'nv12'],
      ['-c:v', 'h264_amf', '-b:v', '1200k', '-pix_fmt', 'yuv420p'],
      ['-c:v', 'h264_nvenc', '-b:v', '1200k', '-pix_fmt', 'yuv420p']
    ]
    if (idx >= encoders.length) {
      this.lastRecorderError = `本机没有可用的视频编码器（已依次尝试 libx264、h264_mf、h264_qsv、h264_amf、h264_nvenc），无法录屏。${this.lastRecorderError ? '最后错误：' + this.lastRecorderError : ''}`
      console.error(`[录屏] ${this.lastRecorderError}`)
      return
    }
    const sessionDir = this.sessionDir
    const playlistPath = path.join(sessionDir, 'live.m3u8')
    const args = [
      '-y',
      '-f', 'gdigrab',
      '-framerate', String(fps),
      '-i', 'desktop',
      ...encoders[idx],
      '-g', String(fps * 2),
      '-f', 'hls',
      '-hls_time', '2',
      '-hls_list_size', '450',
      // 不删除旧分片：整场录像留在本机；播放列表只保留最近 15 分钟
      '-hls_flags', 'independent_segments+program_date_time',
      '-hls_segment_filename', path.join(sessionDir, 'seg_%06d.ts'),
      playlistPath
    ]
    const bin = EdgeHLSRecorder.resolveFfmpeg()
    const spawnedAt = Date.now()
    let stderrTail = ''
    try {
      const proc = spawn(bin, args, { stdio: ['ignore', 'ignore', 'pipe'], windowsHide: true })
      this.ffmpegProc = proc
      proc.stderr?.on('data', (chunk: Buffer) => {
        stderrTail = (stderrTail + chunk.toString('utf-8')).slice(-600)
      })
      proc.on('error', (err: NodeJS.ErrnoException) => {
        if (this.ffmpegProc === proc) this.ffmpegProc = null
        this.lastRecorderError = err?.code === 'ENOENT'
          ? '本机缺少录屏组件 ffmpeg（发布包 resources/ffmpeg/ffmpeg.exe 不存在），无法录屏和推送实时画面'
          : `录屏进程无法启动：${err?.message || err}`
        console.error(`[录屏] ${this.lastRecorderError}（${bin}）`)
      })
      proc.on('exit', (code) => {
        if (this.ffmpegProc !== proc) return
        this.ffmpegProc = null
        const lastLine = stderrTail.trim().split(/\r?\n/).pop() || ''
        this.lastRecorderError = `录屏进程已退出（代码 ${code ?? '未知'}）${lastLine ? '：' + lastLine.slice(0, 160) : ''}`
        console.error(`[录屏] 编码器 ${encoders[idx][1]} ${this.lastRecorderError}`)
        // 启动后很快退出：多半是该编码器不可用，换下一个
        if (Date.now() - spawnedAt < 8000 && this.sessionDir === sessionDir) {
          this.spawnWithEncoder(fps, idx + 1)
        }
      })
    } catch (e: any) {
      this.ffmpegProc = null
      this.lastRecorderError = `录屏进程无法启动：${e?.message || e}`
    }
  }

  public currentOffsetSec(): number {
    if (!this.startedAtMs) return 0
    return Math.max(0, Math.floor((Date.now() - this.startedAtMs) / 1000))
  }

  /** 解析本机播放列表，得到最近 15 分钟分片的时长和开始时间。 */
  private segments(): Segment[] {
    if (!this.sessionDir) return []
    let text = ''
    try {
      text = fs.readFileSync(path.join(this.sessionDir, 'live.m3u8'), 'utf-8')
    } catch {
      return []
    }
    const out: Segment[] = []
    let dur = 2
    let pdt = 0
    for (const raw of text.split(/\r?\n/)) {
      const line = raw.trim()
      if (line.startsWith('#EXT-X-PROGRAM-DATE-TIME:')) {
        pdt = Date.parse(line.slice('#EXT-X-PROGRAM-DATE-TIME:'.length)) || 0
      } else if (line.startsWith('#EXTINF:')) {
        dur = parseFloat(line.slice(8)) || 2
      } else if (line && !line.startsWith('#')) {
        const name = path.basename(line)
        out.push({ name, dur, startMs: pdt })
        pdt = pdt ? pdt + Math.round(dur * 1000) : 0
      }
    }
    return out
  }

  /** 上传到服务器时用的分片名：本地序号前加本次会话号，考试端重启后序号从 0 重新开始也不会与已上传的分片重名。 */
  private remoteName(seg: Segment): string {
    const m = /^seg_(d+).ts$/.exec(seg.name)
    if (!m || !this.startedAtMs) return seg.name
    return `seg_${Math.floor(this.startedAtMs / 1000)}${m[1].padStart(6, '0')}.ts`
  }

  /** 服务器限流（429）时建议的等待毫秒数；0 表示不是限流。 */
  private lastRetryAfterMs = 0

  private async upload(url: string, seg: Segment, t: PushTarget): Promise<boolean> {
    this.lastRetryAfterMs = 0
    try {
      const body = fs.readFileSync(path.join(this.sessionDir, seg.name))
      const res = await fetch(url, {
        method: 'POST',
        body,
        headers: {
          'Content-Type': 'video/mp2t',
          'X-Segment-Duration': String(seg.dur),
          'X-Segment-Start': String(seg.startMs ? seg.startMs + (t.clockOffsetMs || 0) : 0),
          ...(t.token ? { 'X-Device-Token': t.token } : {})
        }
      })
      if (res.status === 429) {
        const ra = Number(res.headers.get('retry-after')) || 5
        this.lastRetryAfterMs = Math.min(60, Math.max(1, ra)) * 1000
      }
      if (res.ok) {
        const now = Date.now()
        this.uploadLog.push({ t: now, bytes: body.length })
        this.uploadLog = this.uploadLog.filter((x) => now - x.t <= 60_000)
      }
      return res.ok
    } catch {
      return false
    }
  }

  /**
   * 录屏健康度（随心跳上报，显示在设备管理与就绪清单）：
   * 录屏进程是否在运行、最近一个本地分片距今秒数、本地滚动缓存时长、最近 60 秒上行码率。
   */
  public healthStats(): {
    recording: boolean
    last_segment_age_sec: number | null
    cache_sec: number
    push_kbps: number
    pushing: boolean
    error: string
  } {
    let lastAge: number | null = null
    if (this.sessionDir) {
      try {
        const st = fs.statSync(path.join(this.sessionDir, 'live.m3u8'))
        lastAge = Math.max(0, Math.round((Date.now() - st.mtimeMs) / 1000))
      } catch {
        lastAge = null
      }
    }
    const cache = this.segments().reduce((sum, s) => sum + (s.dur || 0), 0)
    const now = Date.now()
    const recent = this.uploadLog.filter((x) => now - x.t <= 60_000)
    const bytes = recent.reduce((sum, x) => sum + x.bytes, 0)
    const alive = !!this.ffmpegProc && this.ffmpegProc.exitCode === null
    return {
      recording: alive,
      last_segment_age_sec: lastAge,
      cache_sec: Math.round(cache),
      push_kbps: Math.round((bytes * 8) / 60 / 1000),
      pushing: this.isPushing(),
      error: alive ? '' : this.lastRecorderError || (this.sessionDir ? '录屏进程未运行' : '尚未开始录屏'),
    }
  }

  /** 开始或延长推流（服务器每次有人观看都会重新下发，ttlSec 到期且无人续期时自动停止）。 */
  public startPush(target: PushTarget, ttlSec = 90): void {
    this.pushTarget = target
    this.pushUntil = Math.max(this.pushUntil, Date.now() + Math.max(10, ttlSec) * 1000)
    if (this.pushTimer) return
    // 从最近的 2 段开始，避免一次性补传大量旧分片
    const segs = this.segments()
    this.lastPushed = segs.length > 2 ? segs[segs.length - 3].name : ''
    this.pushTimer = setInterval(() => void this.pushTick(), 1000)
  }

  public stopPush(): void {
    this.pushUntil = 0
    if (this.pushTimer) clearInterval(this.pushTimer)
    this.pushTimer = null
  }

  public isPushing(): boolean {
    return !!this.pushTimer
  }

  private async pushTick(): Promise<void> {
    if (Date.now() > this.pushUntil) {
      this.stopPush()
      return
    }
    if (this.pushing || !this.pushTarget) return
    this.pushing = true
    try {
      const t = this.pushTarget
      const segs = this.segments()
      // 播放列表里最后一段可能仍在写入，跳过
      const ready = segs.slice(0, -1)
      const from = this.lastPushed ? ready.findIndex((s) => s.name === this.lastPushed) + 1 : Math.max(0, ready.length - 2)
      for (const seg of ready.slice(from)) {
        const url = `${t.serverBase.replace(/\/$/, '')}/api/v1/media/push/${encodeURIComponent(t.contestId)}/${encodeURIComponent(t.clientId)}/${encodeURIComponent(this.remoteName(seg))}`
        if (!(await this.upload(url, seg, t))) break
        this.lastPushed = seg.name
      }
    } finally {
      this.pushing = false
    }
  }

  /** 事件回溯：把 fromMs 之后（最多 15 分钟内）的分片上传到该录像窗口；按顺序排队、低优先级执行。 */
  public enqueueBackfill(target: PushTarget, recId: string, fromMs: number): void {
    this.backfillQueue.push({ recId, fromMs, target })
    void this.runBackfill()
  }

  private async runBackfill(): Promise<void> {
    if (this.backfilling) return
    this.backfilling = true
    try {
      while (this.backfillQueue.length) {
        const job = this.backfillQueue.shift()!
        const segs = this.segments().slice(0, -1).filter((s) => !s.startMs || s.startMs >= job.fromMs)
        const base = job.target.serverBase.replace(/\/$/, '')
        for (const seg of segs) {
          const url = `${base}/api/v1/media/backfill/${encodeURIComponent(job.target.contestId)}/${encodeURIComponent(job.target.clientId)}/${encodeURIComponent(job.recId)}/${encodeURIComponent(this.remoteName(seg))}`
          // 被限流时按服务器给的等待时间重试同一段，不跳过；其他失败最多重试 3 次
          let ok = false
          for (let attempt = 0; attempt < 8 && !ok; attempt++) {
            ok = await this.upload(url, seg, job.target)
            if (ok) break
            const wait = this.lastRetryAfterMs || 2000
            if (!this.lastRetryAfterMs && attempt >= 2) break
            await new Promise((r) => setTimeout(r, wait))
          }
          // 让出带宽给实时推流
          await new Promise((r) => setTimeout(r, 250))
        }
      }
    } finally {
      this.backfilling = false
    }
  }

  public stop(): void {
    this.stopPush()
    if (this.ffmpegProc) {
      this.ffmpegProc.kill()
      this.ffmpegProc = null
    }
  }
}
