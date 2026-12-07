<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Download } from 'lucide-vue-next'
import { downloadFile } from '@/app/ui/download'
import { useToast } from '@/app/ui/toast'
import { useSessionStore } from '@/app/stores/session'

const toast = useToast()
const router = useRouter()
const session = useSessionStore()
const busy = ref('')

// 下载的是启动包：启动器 + 启动脚本（已写入本服务器地址），启动后显示分片下载进度并自动拉取最新客户端。
// 气球端与代码打印端需要工作账号：已登录且有权限时自动签发专用工作机凭证写入启动脚本。
async function dl(appId: string, needLogin: boolean) {
  if (needLogin && !session.isAuthenticated) {
    toast.error('工作机启动包需要工作账号，请先登录有气球或打印权限的账号')
    router.push({ path: '/login', query: { redirect: '/downloads' } })
    return
  }
  busy.value = appId
  try {
    await downloadFile(`/api/v1/downloads/bundle/${encodeURIComponent(appId)}?server_url=${encodeURIComponent(location.origin)}`, `xcpc-${appId}.zip`)
  } catch (e) {
    toast.error((e as Error).message || '下载失败')
  } finally {
    busy.value = ''
  }
}
</script>

<template>
  <div class="dl-page">
    <div class="head">
      <h1>客户端下载</h1>
      <p>支持 64 位 Windows 10 和 Windows 11。下载后解压，双击 start.bat 即可运行；启动器会显示同步进度并自动连接本服务器拉取对应客户端。</p>
    </div>

    <div class="dl-grid">
      <div class="xh-card d-card">
        <img src="/brand/uac-shield.png" alt="" class="ic" />
        <h3>考试端</h3>
        <p>安装在机房全部比赛机与备用机：支持机位登记、选手检录、受控答题浏览器、代码打印与呼叫监考。</p>
        <button type="button" class="xh-btn xh-btn-primary" :disabled="!!busy" @click="dl('exam-client', false)">
          <Download :size="14" /> {{ busy === 'exam-client' ? '正在打包…' : '下载考试端' }}
        </button>
      </div>

      <div class="xh-card d-card">
        <img src="/brand/xcpc-logo.png" alt="" class="ic" />
        <h3>气球客户端</h3>
        <p>气球工作台专用客户端：实时接收通过记录并播报来单提示音，支持 58/80mm 热敏气球小票打印与现场派送核销。</p>
        <button type="button" class="xh-btn xh-btn-primary" :disabled="!!busy" @click="dl('balloon-client', true)">
          <Download :size="14" /> {{ busy === 'balloon-client' ? '正在打包…' : '下载气球端' }}
        </button>
      </div>

      <div class="xh-card d-card">
        <img src="/brand/xcpc-logo.png" alt="" class="ic" />
        <h3>代码打印客户端</h3>
        <p>机房代码打印站专用客户端：自动接收选手提交的源代码，生成带机位封面的 A4 文档并输出至激光打印机。</p>
        <button type="button" class="xh-btn xh-btn-primary" :disabled="!!busy" @click="dl('print-client', true)">
          <Download :size="14" /> {{ busy === 'print-client' ? '正在打包…' : '下载代码打印端' }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dl-page { display: flex; flex-direction: column; gap: 20px; max-width: 1040px; margin: 0 auto; }
.head h1 { margin: 0 0 6px; font-size: 22px; font-weight: 800; }
.head p { margin: 0; font-size: 13.5px; color: var(--fg-3); }
.dl-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; }
.d-card { padding: 22px; display: flex; flex-direction: column; align-items: flex-start; gap: 10px; }
.ic { width: 46px; height: 46px; border-radius: 10px; object-fit: cover; }
.d-card h3 { margin: 0; font-size: 16px; font-weight: 700; }
.d-card p { margin: 0 0 8px; font-size: 13px; color: var(--fg-2); line-height: 1.55; flex: 1; }
@media (max-width: 860px) { .dl-grid { grid-template-columns: 1fr; } }
</style>
