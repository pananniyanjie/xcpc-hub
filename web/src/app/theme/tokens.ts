/**
 * XCPC Hub 设计令牌（唯一来源）。
 * 取值与 docs/report/prototype/assets/app.css 保持一致。
 * - theme.css 中的 Tailwind @theme 与 :root 变量使用同一组取值（由 scripts/check-tokens.mjs 校验一致）。
 * - naive-theme.ts 从这里读取十六进制值，以便 Naive UI 自动计算悬停/按下等派生色。
 */
export const color = {
  brand: { 50: '#eef4ff', 100: '#dbe7ff', 200: '#bcd2ff', 500: '#3370ff', 600: '#245bdb', 700: '#1c48b0' },
  gray: {
    0: '#ffffff', 25: '#fafbfc', 50: '#f5f6f8', 100: '#eff1f4', 200: '#e4e7ec', 300: '#d0d5dd',
    400: '#98a2b3', 500: '#667085', 600: '#475467', 700: '#344054', 800: '#1d2939', 900: '#101828',
  },
  ok: { DEFAULT: '#12b76a', bg: '#ecfdf3', border: '#abefc6', text: '#067647' },
  warn: { DEFAULT: '#f79009', bg: '#fffaeb', border: '#fedf89', text: '#b54708' },
  danger: { DEFAULT: '#f04438', bg: '#fef3f2', border: '#fecdca', text: '#b42318', hover: '#d92d20' },
  info: { DEFAULT: '#3370ff', bg: '#eef4ff', border: '#bcd2ff', text: '#1c48b0' },
  idle: { DEFAULT: '#98a2b3', bg: '#f2f4f7' },
  frozen: { DEFAULT: '#0ba5ec', bg: '#ecf9ff', text: '#026aa2' },
  purple: { DEFAULT: '#7a5af8', bg: '#f4f3ff', text: '#5925dc' },
  text: { 1: '#101828', 2: '#475467', 3: '#667085', 4: '#98a2b3' },
  bg: { app: '#f5f6f8', surface: '#ffffff', subtle: '#f9fafb', hover: '#f2f4f7', selected: '#eef4ff' },
  border: { DEFAULT: '#e4e7ec', strong: '#d0d5dd' },
} as const

export const radius = { xs: '4px', sm: '6px', md: '8px', lg: '12px', xl: '16px' } as const

export const font = {
  sans: '"PingFang SC", "HarmonyOS Sans SC", "Microsoft YaHei UI", "Microsoft YaHei", -apple-system, "Segoe UI", sans-serif',
  mono: '"JetBrains Mono", "Cascadia Mono", "SFMono-Regular", Consolas, monospace',
  num: '"DIN Alternate", "Bahnschrift", "Roboto Mono", "JetBrains Mono", Consolas, monospace',
} as const

export const layout = { sidebarW: '232px', sidebarCollapsedW: '64px', topbarH: '56px' } as const
