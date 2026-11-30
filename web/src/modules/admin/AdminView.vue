<script setup lang="ts">
import { ref, computed } from 'vue'
import { buildExcelExportUrl } from '@/shared/api'
import { appState, currentContest } from '@/shared/store'
import DirectorTab from './tabs/DirectorTab.vue'
import DevicesTab from './tabs/DevicesTab.vue'
import RoomsMaterialsTab from './tabs/RoomsMaterialsTab.vue'
import LogisticsTab from './tabs/LogisticsTab.vue'
import LearningTab from './tabs/LearningTab.vue'
import AwardsTab from './tabs/AwardsTab.vue'

type AdminTabId = 'director' | 'devices' | 'rooms' | 'logistics' | 'learning' | 'awards'

const activeTab = ref<AdminTabId>('director')

const tabs: Array<{ id: AdminTabId; label: string; icon: string }> = [
  { id: 'director', label: '总控驾驶舱', icon: '🎛' },
  { id: 'devices', label: '全设备超级控制中心', icon: '📡' },
  { id: 'rooms', label: '赛前报名 · 矢量平面图 · 物料 PDF', icon: '📐' },
  { id: 'logistics', label: '赛中后勤 · 58/80mm 小票模板', icon: '🧾' },
  { id: 'learning', label: '自学习规则三态标注台', icon: '🧠' },
  { id: 'awards', label: '赛后评奖与防伪证书台', icon: '🏆' },
]

const cid = computed(() => appState.currentContestId)
</script>

<template>
  <main class="container admin-page">
    <!-- Top Super Admin Banner with /api/docs OpenAPI Center & Global Excel Exports -->
    <section class="admin-banner card-dark">
      <div class="ab-left">
        <div style="display: flex; gap: 8px; align-items: center">
          <span class="badge badge-blue">XCPC-Hub 赛务总控与超级指挥后台</span>
          <span v-if="currentContest" class="badge badge-emerald">
            当前赛事: {{ currentContest.name }} ({{ currentContest.exam_stage }})
          </span>
        </div>
        <h1>全生命周期办赛协同工作台</h1>
      </div>

      <div class="ab-right">
        <a href="/api/docs" target="_blank" rel="noopener" class="btn btn-primary">
          🔌 开放 API 调试与配置中心 (/api/docs)
        </a>
        <div v-if="cid" class="excel-quick-group">
          <a :href="buildExcelExportUrl(cid, 'teams')" target="_blank" class="btn btn-dark btn-sm">
            导出队伍.xlsx
          </a>
          <a :href="buildExcelExportUrl(cid, 'balloons')" target="_blank" class="btn btn-dark btn-sm">
            导出气球.xlsx
          </a>
          <a :href="buildExcelExportUrl(cid, 'alerts')" target="_blank" class="btn btn-dark btn-sm">
            导出告警.xlsx
          </a>
          <a :href="buildExcelExportUrl(cid, 'awards')" target="_blank" class="btn btn-dark btn-sm">
            导出获奖.xlsx
          </a>
        </div>
      </div>
    </section>

    <!-- Multi-Tab Navigation -->
    <nav class="admin-tabs">
      <button
        v-for="t in tabs"
        :key="t.id"
        type="button"
        class="admin-tab-btn"
        :class="{ active: activeTab === t.id }"
        @click="activeTab = t.id"
      >
        <span>{{ t.icon }}</span>
        <span>{{ t.label }}</span>
      </button>
    </nav>

    <!-- Active Tab Content -->
    <DirectorTab v-if="activeTab === 'director'" />
    <DevicesTab v-else-if="activeTab === 'devices'" />
    <RoomsMaterialsTab v-else-if="activeTab === 'rooms'" />
    <LogisticsTab v-else-if="activeTab === 'logistics'" />
    <LearningTab v-else-if="activeTab === 'learning'" />
    <AwardsTab v-else />
  </main>
</template>

<style scoped>
.admin-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.admin-banner {
  background: linear-gradient(135deg, #0f172a 0%, #1e293b 100%);
  padding: 20px 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.ab-left h1 {
  margin: 6px 0 0;
  font-size: 22px;
}

.ab-right {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
}

.excel-quick-group {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.admin-tabs {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  background: #fff;
  padding: 8px;
  border-radius: 12px;
  border: 1px solid var(--border-subtle);
  box-shadow: var(--shadow-sm);
}

.admin-tab-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 10px 15px;
  border-radius: 8px;
  border: 0;
  background: transparent;
  color: var(--text-secondary);
  font-weight: 700;
  cursor: pointer;
  transition: all 0.15s;
}

.admin-tab-btn:hover {
  background: var(--bg-subtle);
  color: var(--text-main);
}

.admin-tab-btn.active {
  background: var(--primary);
  color: #ffffff;
}
</style>
