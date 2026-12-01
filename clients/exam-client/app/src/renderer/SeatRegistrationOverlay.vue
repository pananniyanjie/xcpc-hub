<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  createRegistrationNavState,
  getPageInfo,
  handleRegistrationKey,
  RegistrationNavState
} from '../main/registration_nav'

interface SeatItem {
  seat_id: string
  seat_code: string
  room_id: string
  room_name: string
  bound: boolean
  device_id?: string
  team_id?: string
  team_name?: string
  organization?: string
  class_name?: string
  members?: string[]
}

const props = defineProps<{
  contestName: string
  clientId: string
  primaryIp: string
  qrDataUrl: string
  seatBinding: any
  registrationSeats: {
    unbound: SeatItem[]
    bound: SeatItem[]
    total: number
    bound_count: number
  } | null
  displacedNotice: string
}>()

const emit = defineEmits<{
  (e: 'claim', seatId: string): void
  (e: 'open-learn'): void
}>()

const nav = ref<RegistrationNavState>(createRegistrationNavState(12))
const repickMode = ref(false)
const claiming = ref(false)
const feedbackMsg = ref('')

const unboundList = computed<SeatItem[]>(() => props.registrationSeats?.unbound || [])
const boundList = computed<SeatItem[]>(() => props.registrationSeats?.bound || [])
const activeList = computed<SeatItem[]>(() => (nav.value.activeTab === 'unbound' ? unboundList.value : boundList.value))
const pageInfo = computed(() => getPageInfo(activeList.value, nav.value))

const isBoundDisplay = computed(() => Boolean(props.seatBinding?.seat_id) && !repickMode.value)

watch(
  () => props.seatBinding?.seat_id,
  (nextId, prevId) => {
    if (nextId && nextId !== prevId) {
      repickMode.value = false
      claiming.value = false
      feedbackMsg.value = ''
    } else if (!nextId && prevId) {
      repickMode.value = false
      claiming.value = false
    }
  }
)

function triggerClaim(item: SeatItem) {
  if (!item || claiming.value) return
  claiming.value = true
  feedbackMsg.value = `正在登记绑定机位 ${item.seat_code}...`
  emit('claim', item.seat_id)
  setTimeout(() => {
    claiming.value = false
  }, 1500)
}

function onKeyDown(e: KeyboardEvent) {
  // Ignore if user is typing in a modal input
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return

  if (isBoundDisplay.value) {
    if (e.key === 'Escape' || e.key === 'r' || e.key === 'R') {
      e.preventDefault()
      repickMode.value = true
    }
    return
  }

  if (['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'PageUp', 'PageDown', 'Tab', 'Enter', ' '].includes(e.key)) {
    e.preventDefault()
  }

  const res = handleRegistrationKey(e.key, nav.value, unboundList.value, boundList.value)
  nav.value = res.state
  if (res.action === 'confirm' && res.confirmedItem) {
    triggerClaim(res.confirmedItem)
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
})
</script>

<template>
  <div style="height:100vh;display:flex;flex-direction:column;background:radial-gradient(circle at top,#0f172a,#020617);color:#f8fafc;padding:24px 36px;box-sizing:border-box;user-select:none;">
    <!-- Top Header -->
    <header style="display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #334155;padding-bottom:14px;">
      <div>
        <div style="color:#38bdf8;font-size:13px;font-weight:800;letter-spacing:1.2px;">全屏机位登记模式 (SEAT_REGISTRATION) · 实时同步</div>
        <h1 style="margin:4px 0 0;font-size:24px;">{{ contestName }}</h1>
      </div>
      <div style="display:flex;align-items:center;gap:18px;">
        <div style="text-align:right;">
          <div style="font-size:12px;color:#94a3b8;">本机 IP: {{ primaryIp || '探测中' }} · {{ clientId }}</div>
          <div style="font-size:16px;font-weight:800;color:#34d399;">
            已登记 {{ registrationSeats?.bound_count ?? boundList.length }} / {{ registrationSeats?.total ?? (unboundList.length + boundList.length) }}
          </div>
        </div>
        <button @click="emit('open-learn')" style="background:#1e293b;color:#94a3b8;border:1px solid #334155;padding:6px 12px;border-radius:8px;font-size:12px;cursor:pointer;">
          维护
        </button>
      </div>
    </header>

    <!-- Displaced / Released Banner -->
    <div v-if="displacedNotice" style="margin-top:14px;background:#7c2d12;border:2px solid #f97316;color:#ffedd5;padding:12px 18px;border-radius:10px;font-size:16px;font-weight:700;">
      ⚠ {{ displacedNotice }}
    </div>

    <!-- GIANT VOLUNTEER CONFIRMATION DISPLAY WHEN BOUND -->
    <main v-if="isBoundDisplay" style="flex:1;display:grid;grid-template-columns:2.2fr 1fr;gap:28px;align-items:center;padding:20px 0;">
      <section style="background:#0f172a;border:3px solid #22c55e;border-radius:20px;padding:36px 42px;box-shadow:0 0 40px rgba(34,197,94,0.18);">
        <div style="display:inline-block;background:#16a34a;color:#fff;padding:6px 16px;border-radius:999px;font-size:15px;font-weight:800;letter-spacing:1px;">
          ✓ 本机已完成机位登记绑定
        </div>
        <div style="font-size:112px;font-weight:950;line-height:1.05;letter-spacing:3px;color:#4ade80;margin:14px 0 8px;">
          {{ seatBinding.seat_code }}
        </div>
        <div style="font-size:28px;font-weight:800;color:#f8fafc;margin-bottom:10px;">
          {{ seatBinding.room_name || '默认机房' }} · {{ seatBinding.team_name || '待分配选手' }}
        </div>
        <div style="font-size:20px;color:#cbd5e1;margin-bottom:24px;">
          {{ seatBinding.organization || '参赛单位' }}
          <span v-if="seatBinding.class_name"> · {{ seatBinding.class_name }}</span>
          <span v-if="seatBinding.oj_username" style="margin-left:14px;color:#38bdf8;font-family:monospace;">OJ: {{ seatBinding.oj_username }}</span>
        </div>
        <div style="display:flex;gap:14px;align-items:center;">
          <button @click="repickMode = true" style="background:#334155;color:#f8fafc;border:1px solid #64748b;padding:10px 20px;border-radius:10px;font-size:15px;font-weight:700;cursor:pointer;">
            按 [R] / [Esc] 重新选择机位
          </button>
          <span style="color:#94a3b8;font-size:13px;">若其他机器重复登记该座位号，本机将自动释放并回到选座列表</span>
        </div>
      </section>

      <aside style="background:#1e293b;border:1px solid #334155;border-radius:20px;padding:28px;text-align:center;">
        <div style="font-size:16px;font-weight:700;margin-bottom:12px;">本机动态二维码 (DEV)</div>
        <img v-if="qrDataUrl" :src="qrDataUrl" alt="DEV QR" style="width:210px;height:210px;background:#fff;padding:10px;border-radius:12px;" />
        <div style="margin-top:12px;color:#94a3b8;font-size:13px;">等待管理员退出登记模式后自动进入考前签到</div>
      </aside>
    </main>

    <!-- VERTICAL PAGINATED SEAT LIST FOR FAST KEYBOARD VOLUNTEER REGISTRATION -->
    <main v-else style="flex:1;display:flex;flex-direction:column;margin-top:16px;min-height:0;">
      <!-- Tabs & Page Indicator -->
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;">
        <div style="display:flex;gap:10px;">
          <button
            @click="nav = { ...nav, activeTab: 'unbound', selectedIndex: 0 }"
            :style="{
              background: nav.activeTab === 'unbound' ? '#2563eb' : '#1e293b',
              color: '#fff',
              border: nav.activeTab === 'unbound' ? '2px solid #60a5fa' : '1px solid #334155',
              padding: '10px 22px',
              borderRadius: '10px',
              fontSize: '16px',
              fontWeight: '800',
              cursor: 'pointer'
            }"
          >
            未绑定机位 ({{ unboundList.length }})
          </button>
          <button
            @click="nav = { ...nav, activeTab: 'bound', selectedIndex: 0 }"
            :style="{
              background: nav.activeTab === 'bound' ? '#d97706' : '#1e293b',
              color: '#fff',
              border: nav.activeTab === 'bound' ? '2px solid #fbbf24' : '1px solid #334155',
              padding: '10px 22px',
              borderRadius: '10px',
              fontSize: '16px',
              fontWeight: '800',
              cursor: 'pointer'
            }"
          >
            已绑定机位 ({{ boundList.length }}) · 重复绑定将自动顶替原机器
          </button>
        </div>

        <div style="display:flex;align-items:center;gap:12px;">
          <button v-if="seatBinding?.seat_id" @click="repickMode = false" style="background:#166534;color:#fff;border:0;padding:8px 14px;border-radius:8px;font-size:13px;cursor:pointer;">
            返回已绑定大字屏 ({{ seatBinding.seat_code }})
          </button>
          <div style="font-size:16px;font-weight:700;color:#cbd5e1;background:#1e293b;padding:8px 16px;border-radius:8px;border:1px solid #334155;">
            第 {{ pageInfo.pageIndex + 1 }} / {{ pageInfo.totalPages }} 页
          </div>
        </div>
      </div>

      <!-- Vertical List -->
      <div style="flex:1;overflow:hidden;background:#0f172a;border:1px solid #334155;border-radius:14px;padding:10px;display:flex;flex-direction:column;gap:6px;">
        <div v-if="pageInfo.pageItems.length === 0" style="flex:1;display:flex;align-items:center;justify-content:center;color:#94a3b8;font-size:20px;">
          {{ nav.activeTab === 'unbound' ? '🎉 所有机位均已完成绑定！可按 Tab 查看已绑定列表' : '暂无已绑定机位' }}
        </div>

        <div
          v-for="(item, idx) in pageInfo.pageItems"
          :key="item.seat_id"
          @click="nav.selectedIndex = pageInfo.startIndex + idx; triggerClaim(item)"
          :style="{
            display: 'grid',
            gridTemplateColumns: '170px 140px 1.4fr 1.2fr 160px',
            alignItems: 'center',
            gap: '12px',
            padding: '10px 18px',
            borderRadius: '10px',
            cursor: 'pointer',
            background: pageInfo.startIndex + idx === nav.selectedIndex ? '#1d4ed8' : '#1e293b',
            border: pageInfo.startIndex + idx === nav.selectedIndex ? '2px solid #93c5fd' : '1px solid #334155',
            transform: pageInfo.startIndex + idx === nav.selectedIndex ? 'scale(1.005)' : 'none'
          }"
        >
          <div style="font-size:24px;font-weight:900;font-family:monospace;color:#fff;">
            {{ pageInfo.startIndex + idx === nav.selectedIndex ? '▶ ' : '' }}{{ item.seat_code }}
          </div>
          <div style="font-size:15px;color:#cbd5e1;">{{ item.room_name || item.room_id }}</div>
          <div style="font-size:17px;font-weight:700;color:#f8fafc;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
            {{ item.team_name || '空座位 / 待排座' }}
          </div>
          <div style="font-size:14px;color:#cbd5e1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
            {{ item.organization || '' }} {{ item.class_name ? `· ${item.class_name}` : '' }}
          </div>
          <div style="text-align:right;font-size:13px;font-weight:700;" :style="{ color: item.bound ? '#fbbf24' : '#4ade80' }">
            {{ item.bound ? `已绑 (${item.device_id?.slice(-6) || 'PC'})` : '未绑定 · 按空格确认' }}
          </div>
        </div>
      </div>

      <!-- Keyboard Legend Footer -->
      <footer style="margin-top:12px;display:flex;justify-content:space-between;align-items:center;color:#94a3b8;font-size:14px;">
        <div style="display:flex;gap:18px;font-weight:700;color:#e2e8f0;">
          <span>[↑ / ↓] 上一个 / 下一个</span>
          <span>[← / →] 上一页 / 下一页</span>
          <span>[Tab] 切换 未绑定 / 已绑定</span>
          <span style="color:#4ade80;">[Space / Enter] 确认绑定</span>
        </div>
        <div style="color:#38bdf8;">{{ feedbackMsg || '机位号按从小到大自然排序 · 多机实时同步' }}</div>
      </footer>
    </main>
  </div>
</template>
