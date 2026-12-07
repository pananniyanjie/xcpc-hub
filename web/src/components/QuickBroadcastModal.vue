<script setup lang="ts">
/**
 * 快速广播弹窗（原型：总览「发布广播」、Ctrl K「发布广播」、工单待办）。
 * 与「广播与澄清」页共用 POST /contests/{cid}/broadcasts；紧急插播需二次确认。
 * 只有「仅指定机房」权限的账号默认选中自己负责的第一个机房。
 */
import { computed, ref, watch } from 'vue'
import { NButton, NInput, NModal, NSelect } from 'naive-ui'
import { AlertOctagon } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'

const show = defineModel<boolean>('show', { default: false })
const props = defineProps<{ roomId?: string; presetContent?: string }>()

const contest = useContestStore()
const session = useSessionStore()
const toast = useToast()

const level = ref<'INFO' | 'WARN' | 'URGENT'>('INFO')
const target = ref('all')
const title = ref('')
const content = ref('')
const confirmUrgent = ref(false)
const submitting = ref(false)

const canAll = computed(() => session.hasPerm('broadcast.send.all'))
const roomOptions = computed(() => [
  ...(canAll.value ? [{ value: 'all', label: '全场考试机和大屏' }] : []),
  ...contest.rooms.filter((r) => session.allowsRoom(r.id)).map((r) => ({ value: r.id, label: `仅 ${r.name}` })),
])

watch(show, async (v) => {
  if (!v) return
  if (contest.rooms.length === 0) await contest.refreshRooms()
  level.value = 'INFO'
  title.value = ''
  content.value = props.presetContent || ''
  confirmUrgent.value = false
  target.value = props.roomId || (canAll.value ? 'all' : (roomOptions.value[0]?.value ?? ''))
})

async function submit() {
  if (!content.value.trim()) {
    toast.warn('请输入广播内容')
    return
  }
  if (level.value === 'URGENT' && !confirmUrgent.value) {
    confirmUrgent.value = true
    return
  }
  const cid = contest.currentContestId
  if (!cid) return
  submitting.value = true
  try {
    await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/broadcasts`, {
      title: title.value.trim() || '赛务通知',
      content: content.value.trim(),
      level: level.value,
      room_id: target.value === 'all' ? '' : target.value,
    })
    show.value = false
    toast.ok(target.value === 'all' ? '广播已发布到全场' : '广播已发布到所选机房')
  } catch (err: any) {
    toast.error(err?.message || '广播发送失败，请重试')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <NModal
    v-model:show="show"
    preset="card"
    title="发布广播"
    :style="{ width: '520px' }"
    :bordered="false"
    :segmented="{ footer: true }"
  >
    <div class="flex flex-col gap-4">
      <div class="grid grid-cols-2 gap-3">
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">重要程度</span>
          <NSelect
            v-model:value="level"
            :options="[
              { value: 'INFO', label: '普通通知' },
              { value: 'WARN', label: '重要提醒' },
              { value: 'URGENT', label: '紧急插播' },
            ]"
            @update:value="confirmUrgent = false"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[13px] font-medium text-ink-2">发布范围</span>
          <NSelect v-model:value="target" :options="roomOptions" />
        </label>
      </div>
      <label class="flex flex-col gap-1.5">
        <span class="text-[13px] font-medium text-ink-2">标题（选填）</span>
        <NInput v-model:value="title" placeholder="默认为「赛务通知」" maxlength="40" />
      </label>
      <label class="flex flex-col gap-1.5">
        <span class="text-[13px] font-medium text-ink-2">内容</span>
        <NInput v-model:value="content" type="textarea" :autosize="{ minRows: 3, maxRows: 6 }" placeholder="将显示在考试机顶部横幅与赛场大屏" maxlength="300" show-count />
      </label>
      <div v-if="confirmUrgent" class="alert alert-danger">
        <AlertOctagon :size="16" class="mt-px shrink-0" />
        <div>紧急插播会在所有目标考试机上全屏弹出，选手需阅读 3 秒后确认。请再次点击「确认插播」发送。</div>
      </div>
    </div>
    <template #footer>
      <div class="flex items-center justify-between gap-2">
        <RouterLink to="/console/broadcast" class="text-[13px]" @click="show = false">查看历史广播与回执</RouterLink>
        <div class="flex gap-2">
          <NButton @click="show = false">取消</NButton>
          <NButton :type="level === 'URGENT' ? 'error' : 'primary'" :loading="submitting" @click="submit">
            {{ level === 'URGENT' ? (confirmUrgent ? '确认插播' : '紧急插播') : '发布' }}
          </NButton>
        </div>
      </div>
    </template>
  </NModal>
</template>
