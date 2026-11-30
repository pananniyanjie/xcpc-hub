import { execFile } from 'node:child_process'
import * as fs from 'node:fs'

export interface LearningSampleItem {
  category: 'PROCESS' | 'FILE' | 'WEB'
  fingerprint: string
  display_value: string
  signer_or_parent: string
  sha256: string
}

/**
 * EnvironmentBaselineCollector supports authorized pre-contest lab baseline recording
 * so administrators can group lab applications, workspace file types, and visited URLs into IGNORE / WATCH / BLOCK rules.
 */
export class EnvironmentBaselineCollector {
  private active = false
  private samples = new Map<string, LearningSampleItem>()
  private watchers: fs.FSWatcher[] = []

  public startRecording(watchDirs: string[]): void {
    this.active = true
    this.samples.clear()
    this.snapshotRunningTasks()
    for (const dir of watchDirs) {
      if (fs.existsSync(dir)) {
        try {
          const w = fs.watch(dir, { recursive: false }, (_event, filename) => {
            if (!this.active || !filename) return
            const ext = filename.includes('.') ? '.' + filename.split('.').pop()!.toLowerCase() : 'no_ext'
            const fp = `${dir.toLowerCase()}/*${ext}`
            this.samples.set(`FILE:${fp}`, {
              category: 'FILE',
              fingerprint: fp,
              display_value: `工作目录文件变动 (${fp})`,
              signer_or_parent: dir,
              sha256: ''
            })
          })
          this.watchers.push(w)
        } catch {
          // ignore inaccessible directories
        }
      }
    }
  }

  public recordVisitedUrl(rawUrl: string): void {
    if (!this.active) return
    try {
      const u = new URL(rawUrl)
      const fp = `${u.origin}${u.pathname.split('/').slice(0, 3).join('/')}`
      this.samples.set(`WEB:${fp}`, {
        category: 'WEB',
        fingerprint: fp,
        display_value: u.host + u.pathname,
        signer_or_parent: u.protocol,
        sha256: ''
      })
    } catch {
      // ignore invalid URLs
    }
  }

  public snapshotRunningTasks(): Promise<void> {
    return new Promise((resolve) => {
      if (process.platform !== 'win32') {
        resolve()
        return
      }
      execFile('tasklist', ['/FO', 'CSV', '/NH'], { windowsHide: true }, (_err, stdout) => {
        if (stdout) {
          for (const line of stdout.split('\n')) {
            const cols = line.trim().split('","')
            if (cols.length >= 2) {
              const imgName = cols[0].replace(/^"/, '').trim()
              if (imgName) {
                const fp = imgName.toLowerCase()
                this.samples.set(`PROCESS:${fp}`, {
                  category: 'PROCESS',
                  fingerprint: fp,
                  display_value: imgName,
                  signer_or_parent: 'lab-baseline',
                  sha256: ''
                })
              }
            }
          }
        }
        resolve()
      })
    })
  }

  public async stopAndExport(): Promise<LearningSampleItem[]> {
    await this.snapshotRunningTasks()
    this.active = false
    for (const w of this.watchers) {
      w.close()
    }
    this.watchers = []
    return Array.from(this.samples.values())
  }

  public isRecording(): boolean {
    return this.active
  }
}
