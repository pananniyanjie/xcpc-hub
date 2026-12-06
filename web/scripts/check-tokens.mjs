#!/usr/bin/env node
/**
 * 样式门禁（接入 pnpm build）：
 *  1. 所有 var(--x) 必须有定义（全局主题、或同文件内定义）；带回退值的 var(--x, fallback) 视为违规——请改用令牌。
 *  2. tokens.ts 与 theme.css 中的品牌/中性/语义色取值必须一致。
 * 用法：node scripts/check-tokens.mjs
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
    else if (/\.(vue|css|ts)$/.test(name)) files.push(p)
  }
})(root)

const DEF_RE = /(--[a-z0-9-]+)\s*:/g
const USE_RE = /var\(\s*(--[a-z0-9-]+)\s*(,)?/g
// Tailwind 运行时生成的变量（tw-*）与 Naive UI 注入的变量（n-*）
const EXTERNAL = [/^--tw-/, /^--n-/]

const globalDefs = new Set()
const perFile = new Map()
for (const f of files) {
  const src = readFileSync(f, 'utf8')
  const defs = new Set([...src.matchAll(DEF_RE)].map((m) => m[1]))
  // 模板中通过 :style="{ '--x': … }" 设置的局部变量
  for (const m of src.matchAll(/['"](--[a-z0-9-]+)['"]\s*:/g)) defs.add(m[1])
  perFile.set(f, { src, defs })
  if (/[\\/]app[\\/]theme[\\/]/.test(f)) defs.forEach((d) => globalDefs.add(d))
}
// Tailwind @theme 变量（--color-x）会以同名形式暴露
const errors = []
for (const [f, { src, defs }] of perFile) {
  for (const m of src.matchAll(USE_RE)) {
    const name = m[1]
    if (EXTERNAL.some((re) => re.test(name))) continue
    const line = src.slice(0, m.index).split('\n').length
    if (!globalDefs.has(name) && !defs.has(name)) {
      errors.push(`${relative(root, f)}:${line}  未定义的变量 ${name}`)
    } else if (m[2] && !defs.has(name)) {
      errors.push(`${relative(root, f)}:${line}  ${name} 带回退值，请直接使用令牌`)
    }
  }
}

// 令牌一致性：tokens.ts 的十六进制值必须都出现在 theme.css 中
const tokensTs = readFileSync(join(root, 'app/theme/tokens.ts'), 'utf8')
const themeCss = readFileSync(join(root, 'app/theme/theme.css'), 'utf8').toLowerCase()
for (const hex of new Set(tokensTs.match(/#[0-9a-fA-F]{6}\b/g) || [])) {
  if (!themeCss.includes(hex.toLowerCase())) errors.push(`app/theme/tokens.ts  ${hex} 未出现在 theme.css 中（两处取值不一致）`)
}

if (errors.length) {
  console.error(`样式门禁未通过（${errors.length} 处）：\n` + errors.map((e) => '  ' + e).join('\n'))
  process.exit(1)
}
console.log(`样式门禁通过：${files.length} 个文件，无未定义变量，令牌一致。`)
