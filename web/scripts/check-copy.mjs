#!/usr/bin/env node
/**
 * 文案门禁（接入 pnpm build，17 M-02 / 12 S0-07 / 13 MD-02）：
 *  1. 禁止硬编码“队伍 / 队名 / 队员”：个人赛下这些词必须换成“选手 / 姓名”，统一从 useTerms() 读取。
 *     注释不检查；确实只在团队赛语境出现的文字（如“团队赛：每队 3 人”的说明）在该行末尾加 `copy-ok` 注释豁免。
 *  2. 11 §2 词汇表中的“不要用”词（工作人员界面的“座位”应为“机位”）。
 *  3. 禁止在模板里直接渲染枚举代码：{{ x.status }}、{{ x.severity }} 等必须经过 enums.ts 的中文名映射。
 * 用法：node scripts/check-copy.mjs
 */
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../src', import.meta.url))
const files = []
;(function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p)
    else if (/\.(vue|ts)$/.test(name)) files.push(p)
  }
})(root)

// 用词字典本身、类型声明不检查
const SKIP = [/[\\/]app[\\/]i18n[\\/]/, /\.d\.ts$/]
const TEAM_RE = /队伍|队名|队员|女队|新生队|打星队|该队|每队|本队|各队|全队|[0-9}] ?队(?![列长])/
// 11 §2 词汇表中“不要用”的词；“座位”只允许出现在面向选手的公开页（寻座）与发给选手的文字（加 copy-ok）
const BANNED_RE = /考场|判题源|客户机|考试客户端|远控|防火墙白名单|自学习|基线采集|确认作弊|呼叫巡考|录屏流|上游|适配器|播控屏|解冻终榜|配座码|比赛实例|工位|终端/
const SEAT_RE = /座位/
const PUBLIC_DIR = /[\\/]pages[\\/]public[\\/]/
const ENUM_RE = /\{\{\s*[\w.?]+\.(status|severity|stage|exam_stage|checkin_stage|role|risk|result|client_type|trigger_type)\s*\}\}/

/** 把注释替换为等长空白，保留行号 */
function stripComments(src) {
  const blank = (m) => m.replace(/[^\n]/g, ' ')
  return src
    .replace(/<!--[\s\S]*?-->/g, blank)
    .replace(/\/\*[\s\S]*?\*\//g, blank)
    .replace(/(^|[^:'"`\\])\/\/[^\n]*/g, (m, p) => p + blank(m.slice(p.length)))
}

const errors = []
for (const f of files) {
  if (SKIP.some((re) => re.test(f))) continue
  const raw = readFileSync(f, 'utf8')
  const rawLines = raw.split('\n')
  const lines = stripComments(raw).split('\n')
  lines.forEach((line, i) => {
    if (rawLines[i].includes('copy-ok')) return
    const rel = relative(root, f)
    if (TEAM_RE.test(line)) errors.push(`${rel}:${i + 1}  硬编码“${line.match(TEAM_RE)[0]}”，请改用 useTerms()：${line.trim().slice(0, 80)}`)
    if (BANNED_RE.test(line)) errors.push(`${rel}:${i + 1}  不规范用词“${line.match(BANNED_RE)[0]}”（见 11 §2）：${line.trim().slice(0, 80)}`)
    if (!PUBLIC_DIR.test(f) && SEAT_RE.test(line)) errors.push(`${rel}:${i + 1}  工作人员界面用“机位”，不用“座位”（11 §2）：${line.trim().slice(0, 80)}`)
    if (f.endsWith('.vue') && ENUM_RE.test(line)) errors.push(`${rel}:${i + 1}  直接渲染枚举代码，请用 enums.ts 的中文名：${line.trim().slice(0, 80)}`)
  })
}

if (errors.length) {
  console.error(`文案门禁未通过（${errors.length} 处）：`)
  for (const e of errors) console.error('  ' + e)
  process.exit(1)
}
console.log(`文案门禁通过：${files.length} 个文件，无硬编码队伍用词、无不规范用词、无直接渲染的枚举代码。`)
