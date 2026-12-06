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

// 下载的是启动包：启动器 + 启动脚本（已写入本服务器地址），启动后自动从服务器拉取最新客户端。
// 打印站需要工作账号：已登录且有权限时自动签发一个仅限打印站使用的账号写入启动脚本。
async function dl(appId: string, needLogin: boolean) {
  if (needLogin && !session.isAuthenticated) {
    toast.error('打印站启动包需要工作账号，请先登录有气球或打印权限的账号')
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
      <p>支持 64 位 Windows 10 和 Windows 11。下载后解压，双击 start.bat 即可；启动器会自动连接本服务器并获取最新客户端。</p>
    </div>

    <div class="dl-grid">
      <div class="xh-card d-card">
        <img src="/brand/uac-shield.png" alt="" class="ic" />
        <h3>考试机</h3>
        <p>用于机位登记、检录、代码打印和现场求助。</p>
        <button type="button" class="xh-btn xh-btn-primary" :disabled="!!busy" @click="dl('exam-client', false)">
          <Download :size="14" /> {{ busy === 'exam-client' ? '正在打包…' : '下载考试端' }}
        </button>
      </div>

      <div class="xh-card d-card">
        <img src="/brand/xcpc-logo.png" alt="" class="ic" />
        <h3>打印站</h3>
        <p>支持 58 毫米和 80 毫米气球小票，以及带封面的 A4 代码打印。需要登录有气球或打印权限的账号。</p>
        <button type="button" class="xh-btn xh-btn-primary" :disabled="!!busy" @click="dl('balloon-client', true)">
          <Download :size="14" /> {{ busy === 'balloon-client' ? '正在打包…' : '下载打印端' }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dl-page { display: flex; flex-direction: column; gap: 20px; max-width: 860px; margin: 0 auto; }
.head h1 { margin: 0 0 6px; font-size: 22px; font-weight: 800; }
.head p { margin: 0; font-size: 13.5px; color: var(--fg-3); }
.dl-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.d-card { padding: 22px; display: flex; flex-direction: column; align-items: flex-start; gap: 10px; }
.ic { width: 46px; height: 46px; border-radius: 10px; object-fit: cover; }
.d-card h3 { margin: 0; font-size: 16px; font-weight: 700; }
.d-card p { margin: 0 0 8px; font-size: 13px; color: var(--fg-2); line-height: 1.55; flex: 1; }
@media (max-width: 720px) { .dl-grid { grid-template-columns: 1fr; } }
</style>
