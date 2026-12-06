<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { NInput, NModal, useMessage } from 'naive-ui'
import { api } from '@/app/api/client'
import EmptyState from '@/components/EmptyState.vue'
import ArchiveView from '@/components/ArchiveView.vue'

const route = useRoute()
const message = useMessage()

const slug = String(route.params.slug || '')
const archive = ref<any | null>(null)
const loaded = ref(false)
const td = reactive({ photoId: '', reason: '', requester: '', contact: '' })

async function loadPublicArchive() {
  if (!slug) return
  try {
    archive.value = await api.get<any>(`/api/v1/public/archive/${encodeURIComponent(slug)}`)
  } catch {
    archive.value = null
  } finally {
    loaded.value = true
  }
}

async function submitTakedown() {
  if (!td.photoId) return
  if (!td.reason.trim()) {
    message.warning('请填写撤图原因')
    return
  }
  try {
    await api.post(`/api/v1/public/archive/${encodeURIComponent(slug)}/takedown`, {
      photo_id: td.photoId, reason: td.reason.trim(), requester: td.requester.trim(), contact: td.contact.trim(),
    })
    Object.assign(td, { photoId: '', reason: '', requester: '', contact: '' })
    message.success('已提交撤图申请，组委会处理后照片将从档案中撤下')
  } catch (err: any) {
    message.error(err?.message || '申请提交失败，请稍后重试')
  }
}

onMounted(loadPublicArchive)
</script>

<template>
  <div class="pub-archive">
    <div v-if="loaded && !archive" class="xh-card">
      <EmptyState title="未找到档案" description="请核对链接，或向组委会确认档案是否已发布。" />
    </div>
    <div v-else-if="archive" class="xh-card body">
      <ArchiveView :data="archive" :allow-takedown="archive.allow_takedown" @takedown="(id) => (td.photoId = id)" />
    </div>

    <NModal :show="Boolean(td.photoId)" @update:show="(v) => !v && (td.photoId = '')">
      <div class="td-modal">
        <h3>申请撤图</h3>
        <p>如果照片中有你，可向组委会申请撤下照片。填写说明有助于核实。</p>
        <NInput v-model:value="td.reason" type="textarea" :rows="3" placeholder="必填，如：我坐在 A-08 机位，不希望公开" aria-label="撤图原因" />
        <NInput v-model:value="td.requester" placeholder="你的姓名（选填）" aria-label="姓名" />
        <NInput v-model:value="td.contact" placeholder="联系方式（选填，便于组委会回复）" aria-label="联系方式" />
        <div class="foot">
          <button type="button" class="xh-btn" @click="td.photoId = ''">取消</button>
          <button type="button" class="xh-btn xh-btn-primary" @click="submitTakedown">提交申请</button>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.pub-archive { display: flex; flex-direction: column; gap: 18px; }
.body { padding: 24px; }
.td-modal { width: min(440px, 92vw); background: var(--bg-surface); border-radius: 14px; padding: 20px 22px; border: 1px solid var(--line); display: flex; flex-direction: column; gap: 12px; }
.td-modal h3 { margin: 0; font-size: 16px; }
.td-modal p { margin: 0; font-size: 13px; color: var(--fg-2); }
.foot { display: flex; justify-content: flex-end; gap: 8px; }
</style>
