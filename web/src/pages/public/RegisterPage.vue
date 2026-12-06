<script setup lang="ts">
import { reactive, ref } from 'vue'
import { NInput, NSelect, useMessage } from 'naive-ui'
import { CheckCircle2 } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'

const contest = useContestStore()
const message = useMessage()
const { isIndividual, terms } = useTerms()

const submitted = ref(false)
const submitting = ref(false)

const form = reactive({
  name: '',
  organization_name: '',
  member1: '',
  member2: '',
  member3: '',
  coach_name: '',
  contact_email: '',
  group_code: 'formal',
})

async function submitRegister() {
  const cid = contest.currentContestId
  if (!cid) return
  if (!form.name.trim() || !form.organization_name.trim()) {
    message.warning(`请填写${terms.value.entryName}和学校`)
    return
  }
  submitting.value = true
  try {
    const members = isIndividual.value
      ? [form.name.trim()]
      : [form.member1, form.member2, form.member3].map((m) => m.trim()).filter(Boolean)
    await api.post(`/api/v1/contests/${encodeURIComponent(cid)}/register`, {
      team_name: form.name.trim(),
      organization_name: form.organization_name.trim(),
      members,
      coach_name: form.coach_name.trim(),
    })
    submitted.value = true
  } catch (err: any) {
    message.error(err?.message || '报名提交失败，请检查填写的信息后重试')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="reg-page">
    <div v-if="submitted" class="xh-card done-card">
      <CheckCircle2 :size="40" class="ok-ic" />
      <h2>报名已提交</h2>
      <p>组委会审核并排座后，你可在「寻座导航」查询座位。</p>
      <button type="button" class="xh-btn xh-btn-primary" @click="submitted = false">继续报名</button>
    </div>

    <form v-else class="xh-card reg-card" @submit.prevent="submitRegister">
      <h2>{{ contest.currentContest?.name || '赛事' }} · 参赛报名</h2>
      <p class="sub">{{ isIndividual ? '个人赛' : '团队赛' }}</p>

      <div class="grid-2">
        <div class="field">
          <label>{{ terms.entryName }} *</label>
          <NInput v-model:value="form.name" :placeholder="isIndividual ? '如张三' : '如紫荆先锋'" />
        </div>
        <div class="field">
          <label>院校或单位 *</label>
          <NInput v-model:value="form.organization_name" placeholder="如浙江大学" />
        </div>
      </div>

      <div v-if="!isIndividual" class="grid-3">
        <div class="field">
          <label>队长姓名 *</label>
          <NInput v-model:value="form.member1" />
        </div>
        <div class="field">
          <label>{{ terms.members }} 2 姓名</label>
          <NInput v-model:value="form.member2" />
        </div>
        <div class="field">
          <label>{{ terms.members }} 3 姓名</label>
          <NInput v-model:value="form.member3" />
        </div>
      </div>

      <div class="grid-3">
        <div class="field">
          <label>报名组别</label>
          <NSelect
            v-model:value="form.group_code"
            :options="[
              { value: 'formal', label: '正式参赛组' },
              { value: 'star', label: terms.starTag },
              { value: 'girl', label: terms.girlTag },
              { value: 'freshman', label: terms.freshmanTag },
            ]"
          />
        </div>
        <div class="field">
          <label>指导教练</label>
          <NInput v-model:value="form.coach_name" />
        </div>
        <div class="field">
          <label>联系邮箱</label>
          <NInput v-model:value="form.contact_email" placeholder="如 name@example.com" />
        </div>
      </div>

      <div class="foot">
        <button type="submit" class="xh-btn xh-btn-primary" :disabled="submitting">
          {{ submitting ? '提交中…' : '提交报名' }}
        </button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.reg-page { max-width: 780px; margin: 0 auto; }
.reg-card { padding: 26px 28px; display: flex; flex-direction: column; gap: 16px; }
.reg-card h2 { margin: 0; font-size: 20px; font-weight: 800; }
.sub { margin: -8px 0 4px; font-size: 13px; color: var(--fg-3); }
.grid-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.grid-3 { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; }
.field { display: flex; flex-direction: column; gap: 5px; font-size: 13px; color: var(--fg-2); }
.foot { display: flex; justify-content: flex-end; margin-top: 4px; }
.done-card { padding: 48px 28px; text-align: center; display: flex; flex-direction: column; align-items: center; gap: 12px; }
.ok-ic { color: var(--ok); }
.done-card h2 { margin: 0; font-size: 20px; }
.done-card p { margin: 0 0 8px; font-size: 13.5px; color: var(--fg-2); }
@media (max-width: 760px) { .grid-2, .grid-3 { grid-template-columns: 1fr; } }
</style>
