<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import type { AwardRuleSpec } from '@xcpc/shared'
import { VISUAL_MODE_OPTIONS } from '@xcpc/shared'
import { apiFetch, buildExcelExportUrl, getEffectiveStaffToken } from '@/shared/api'
import { appState, loadContests, notify } from '@/shared/store'

const rule = ref<AwardRuleSpec>({
  scheme: 'MEDAL',
  use_percentage: true,
  tier1_quota: 0.1,
  tier2_quota: 0.2,
  tier3_quota: 0.3,
  honorable_quota: 0.1,
  max_teams_per_org: 0,
  require_at_least_1ac: true,
  include_special: true,
  teams_per_slide: 6,
  resolver_visual_mode: 'BADGE_AND_PHOTO',
})

const computedAwards = ref<Array<{ id: string; citation: string; award_tier: string; team_ids: string[] }>>([])
const computing = ref(false)
const issuing = ref(false)
const issuedCount = ref<number | null>(null)

const awardsExcelUrl = computed(() =>
  appState.currentContestId ? buildExcelExportUrl(appState.currentContestId, 'awards') : '#'
)

async function loadExistingAwards() {
  const cid = appState.currentContestId
  if (!cid) return
  try {
    const list = await apiFetch<any[]>(`/api/contests/${encodeURIComponent(cid)}/awards`)
    computedAwards.value = Array.isArray(list) ? list : []
  } catch {
    // ignore
  }
}

async function computeAwards() {
  const cid = appState.currentContestId
  if (!cid) return
  computing.value = true
  try {
    const res = await apiFetch<any[]>(
      `/api/v1/contests/${encodeURIComponent(cid)}/awards/compute`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
        body: JSON.stringify(rule.value),
      }
    )
    computedAwards.value = Array.isArray(res) ? res : []
    await loadContests()
    notify('终榜奖项自动核算完成！已过滤打星/违纪队伍并写入 CLICS /awards 事件流', 'success')
  } catch (err: any) {
    notify(`核算奖项失败: ${err.message}`, 'error')
  } finally {
    computing.value = false
  }
}

async function issueCertificates() {
  const cid = appState.currentContestId
  if (!cid) return
  issuing.value = true
  try {
    const res = await apiFetch<{ issued: number }>(
      `/api/v1/contests/${encodeURIComponent(cid)}/certificates/issue`,
      {
        method: 'POST',
        tokenOverride: getEffectiveStaffToken(),
      }
    )
    issuedCount.value = res.issued
    notify(`批量签发完成！共生成 ${res.issued} 份带 XCPC1|AWD 防伪二维码的官方获奖证书`, 'success')
  } catch (err: any) {
    notify(`签发证书失败: ${err.message}`, 'error')
  } finally {
    issuing.value = false
  }
}

onMounted(() => {
  void loadExistingAwards()
})
</script>

<template>
  <div class="awd-stack">
    <div class="grid-2">
      <!-- Rule Configurator -->
      <section class="card">
        <div class="card-header">
          <div>
            <h2 class="card-title">🏅 国内 XCPC 评奖规则与滚榜视觉引擎配置</h2>
            <p class="card-subtitle">自动剔除打星队(`*`)与作弊取消资格队，支持同校获奖上限去重与单项奖</p>
          </div>
        </div>

        <form class="awd-form" @submit.prevent="computeAwards">
          <div class="grid-2">
            <div>
              <label class="field-label">奖项体系方案</label>
              <select v-model="rule.scheme" class="select">
                <option value="MEDAL">ICPC 金牌 / 银牌 / 铜牌 (MEDAL)</option>
                <option value="PRIZE">省赛/校赛 一 / 二 / 三等奖 (PRIZE)</option>
              </select>
            </div>
            <div>
              <label class="field-label">名额计算基准</label>
              <select v-model="rule.use_percentage" class="select">
                <option :value="true">按有效参赛队伍比例 (如 10%/20%/30%)</option>
                <option :value="false">按固定绝对名额数</option>
              </select>
            </div>
          </div>

          <div class="grid-4">
            <div>
              <label class="field-label">{{ rule.scheme === 'MEDAL' ? '金牌' : '一等奖' }}配额</label>
              <input v-model.number="rule.tier1_quota" type="number" step="0.05" class="input mono" />
            </div>
            <div>
              <label class="field-label">{{ rule.scheme === 'MEDAL' ? '银牌' : '二等奖' }}配额</label>
              <input v-model.number="rule.tier2_quota" type="number" step="0.05" class="input mono" />
            </div>
            <div>
              <label class="field-label">{{ rule.scheme === 'MEDAL' ? '铜牌' : '三等奖' }}配额</label>
              <input v-model.number="rule.tier3_quota" type="number" step="0.05" class="input mono" />
            </div>
            <div>
              <label class="field-label">优胜奖配额</label>
              <input v-model.number="rule.honorable_quota" type="number" step="0.05" class="input mono" />
            </div>
          </div>

          <div class="grid-2">
            <div>
              <label class="field-label">同校获奖队伍上限去重 (0 = 不限)</label>
              <input v-model.number="rule.max_teams_per_org" type="number" min="0" class="input mono" />
            </div>
            <div>
              <label class="field-label">颁奖大屏每批上台队伍数</label>
              <input v-model.number="rule.teams_per_slide" type="number" min="1" max="12" class="input mono" />
            </div>
          </div>

          <div>
            <label class="field-label">滚榜与颁奖典礼视觉展示模式</label>
            <select v-model="rule.resolver_visual_mode" class="select">
              <option v-for="v in VISUAL_MODE_OPTIONS" :key="v.mode" :value="v.mode">
                {{ v.title }} — {{ v.desc }}
              </option>
            </select>
          </div>

          <div class="check-row">
            <label><input v-model="rule.require_at_least_1ac" type="checkbox" /> 至少解出 1 题方可获奖</label>
            <label><input v-model="rule.include_special" type="checkbox" /> 自动评选最佳女队 / 顽强拼搏奖</label>
          </div>

          <div class="awd-btns">
            <button type="submit" class="btn btn-primary btn-lg" :disabled="computing">
              {{ computing ? '核算中...' : '🧮 一键核算终榜奖项' }}
            </button>
            <button
              type="button"
              class="btn btn-amber btn-lg"
              :disabled="issuing"
              @click="issueCertificates"
            >
              {{ issuing ? '签发中...' : '📜 批量签发防伪证书' }}
            </button>
          </div>
        </form>
      </section>

      <!-- Results & Ceremony Launcher -->
      <section class="card">
        <div class="card-header">
          <div>
            <h3 class="card-title">🏆 已核算奖项结果与典礼大屏直达</h3>
            <p v-if="issuedCount !== null" class="card-subtitle" style="color: #059669; font-weight: 700">
              ✓ 已成功签发 {{ issuedCount }} 份防伪获奖证书（可在公众门户核验真伪）
            </p>
          </div>
          <a :href="awardsExcelUrl" class="btn btn-emerald btn-sm" target="_blank">
            📊 导出获奖名单 (.xlsx)
          </a>
        </div>

        <div class="ceremony-links">
          <router-link to="/screen?scene=resolver" class="btn btn-dark">
            🔥 打开闭幕式 Web 滚榜大屏
          </router-link>
          <router-link to="/screen?scene=ceremony" class="btn btn-primary">
            🎖 打开分批上台颁奖典礼大屏 (←/→/Space 翻页)
          </router-link>
        </div>

        <div class="table-wrap" style="margin-top: 14px">
          <table class="data-table">
            <thead>
              <tr>
                <th>奖项代码</th>
                <th>奖项全称</th>
                <th>获奖队伍数量</th>
                <th>获奖队伍 ID 列表</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="computedAwards.length === 0">
                <td colspan="4" style="text-align: center; padding: 26px; color: #64748b">
                  尚未执行奖项核算
                </td>
              </tr>
              <tr v-for="a in computedAwards" :key="a.id">
                <td class="mono">{{ a.id }}</td>
                <td><strong>{{ a.citation }}</strong></td>
                <td><span class="badge badge-amber">{{ a.team_ids?.length || 0 }} 队</span></td>
                <td class="mono" style="font-size: 12px">{{ (a.team_ids || []).join(', ') || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.awd-stack {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.awd-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.check-row {
  display: flex;
  gap: 18px;
  flex-wrap: wrap;
  font-size: 13px;
  font-weight: 700;
}

.check-row label {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}

.awd-btns {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}

.ceremony-links {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
}
</style>
