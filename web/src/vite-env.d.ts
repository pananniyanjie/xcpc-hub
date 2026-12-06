/// <reference types="vite/client" />

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<Record<string, unknown>, Record<string, unknown>, unknown>
  export default component
}

// hls.js 轻量版（无字幕 / 多音轨 / DRM），API 与完整版一致
declare module 'hls.js/light' {
  import Hls from 'hls.js'
  export default Hls
}
