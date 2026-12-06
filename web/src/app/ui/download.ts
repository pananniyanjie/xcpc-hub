import { api } from '@/app/api/client'

/** 带登录凭证下载文件（GET），并以指定文件名保存到本地 */
export async function downloadFile(path: string, filename: string) {
  saveBlob(await api.download(path), filename)
}

export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** 带登录凭证在新标签页打开文件（如 PDF 预览）；新窗口先同步打开，避免被浏览器拦截 */
export async function openFile(path: string) {
  const win = window.open('about:blank', '_blank')
  try {
    const blob = await api.download(path)
    const url = URL.createObjectURL(blob)
    if (win) win.location.href = url
    else window.open(url, '_blank')
    setTimeout(() => URL.revokeObjectURL(url), 60000)
  } catch (e) {
    win?.close()
    throw e
  }
}

/** 把表格交给服务器生成 Excel（.xlsx）并下载。rows 中的值统一转为文本。 */
export async function downloadXlsx(filename: string, headers: string[], rows: unknown[][], opts: { sheet?: string; contestId?: string } = {}) {
  const blob = await api.download('/api/v1/export/xlsx', {
    filename,
    sheet: opts.sheet || filename.replace(/\.xlsx$/i, '').slice(0, 31),
    headers,
    rows: rows.map((r) => r.map((v) => (v === null || v === undefined ? '' : String(v)))),
    contest_id: opts.contestId || '',
  })
  saveBlob(blob, /\.xlsx$/i.test(filename) ? filename : `${filename}.xlsx`)
}

/** 解析 CSV 文本（含引号转义），用于把服务器已有的 CSV 导出转成 Excel */
export function parseCsv(text: string): string[][] {
  const out: string[][] = []
  let row: string[] = []
  let cell = ''
  let q = false
  const s = text.replace(/^\ufeff/, '')
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (q) {
      if (c === '"') {
        if (s[i + 1] === '"') { cell += '"'; i++ } else q = false
      } else cell += c
    } else if (c === '"') q = true
    else if (c === ',') { row.push(cell); cell = '' }
    else if (c === '\n' || c === '\r') {
      if (c === '\r' && s[i + 1] === '\n') i++
      row.push(cell); out.push(row); row = []; cell = ''
    } else cell += c
  }
  if (cell || row.length) { row.push(cell); out.push(row) }
  return out.filter((r) => r.length > 1 || r[0] !== '')
}

/** 下载服务器 CSV 并转成 Excel */
export async function downloadCsvAsXlsx(path: string, filename: string, opts: { sheet?: string; contestId?: string } = {}) {
  const text = await api.get<string>(path, { responseType: 'text', timeoutMs: 60000 })
  const [head, ...rows] = parseCsv(text)
  if (!head) throw new Error('没有可导出的数据')
  await downloadXlsx(filename, head, rows, opts)
}
