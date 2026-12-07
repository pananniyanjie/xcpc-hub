<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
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
  is_bound: boolean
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
  showQr?: boolean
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
  (e: 'open-settings'): void
}>()

const overlayRootRef = ref<HTMLElement | null>(null)
const nav = ref<RegistrationNavState>(createRegistrationNavState(10))
const repickMode = ref(false)
const claiming = ref(false)
const feedbackMsg = ref('')
const showQrModal = ref(false)
const listContainerRef = ref<HTMLElement | null>(null)

const ROW_HEIGHT = 54
const ROW_GAP = 6
const CONTAINER_PADDING_Y = 20 // 10px top + 10px bottom

function updateDynamicPageSize() {
  const el = listContainerRef.value
  if (!el) return
  const avail = el.clientHeight - CONTAINER_PADDING_Y
  if (avail <= 0) return
  const computedRows = Math.max(1, Math.floor((avail + ROW_GAP) / (ROW_HEIGHT + ROW_GAP)))
  if (computedRows !== nav.value.pageSize) {
    nav.value = { ...nav.value, pageSize: computedRows }
  }
}

let resizeObserver: ResizeObserver | null = null

watch(
  listContainerRef,
  (el) => {
    if (resizeObserver) {
      resizeObserver.disconnect()
      resizeObserver = null
    }
    if (!el) return
    updateDynamicPageSize()
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => updateDynamicPageSize())
      resizeObserver.observe(el)
    }
  },
  { flush: 'post' }
)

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
  feedbackMsg.value = `正在登记机位 ${item.seat_code}`
  emit('claim', item.seat_id)
  setTimeout(() => {
    claiming.value = false
  }, 1500)
}

function onKeyDown(e: KeyboardEvent) {
  if (showQrModal.value) {
    if (e.key === 'Escape') {
      e.preventDefault()
      showQrModal.value = false
    }
    return
  }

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

function focusRegistrationSurface() {
  const activeTag = (document.activeElement as HTMLElement | null)?.tagName
  if (activeTag === 'INPUT' || activeTag === 'TEXTAREA' || activeTag === 'SELECT') return
  overlayRootRef.value?.focus({ preventScroll: true })
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('resize', updateDynamicPageSize)
  window.addEventListener('focus', focusRegistrationSurface)
  ;(window as any).xcpcExamBridge?.onFocusRegistration?.(focusRegistrationSurface)
  updateDynamicPageSize()
  nextTick(() => focusRegistrationSurface())
  setTimeout(focusRegistrationSurface, 120)
  setTimeout(focusRegistrationSurface, 380)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('resize', updateDynamicPageSize)
  window.removeEventListener('focus', focusRegistrationSurface)
  if (resizeObserver) {
    resizeObserver.disconnect()
    resizeObserver = null
  }
})
</script>

<template>
  <div ref="overlayRootRef" tabindex="-1" style="outline:none;position:relative;height:100%;display:flex;flex-direction:column;background:radial-gradient(circle at top,#0f172a,#020617);color:#f8fafc;padding:20px 32px;box-sizing:border-box;font-family:'Microsoft YaHei','SimHei',sans-serif;">
    <!-- Floating Top-Right QR Trigger Button -->
    <button
      v-if="showQr !== false"
      @click="showQrModal = true"
      style="position:absolute;top:18px;right:32px;z-index:30;background:#2563eb;color:#fff;border:1px solid #60a5fa;padding:8px 16px;border-radius:999px;font-size:14px;font-weight:800;cursor:pointer;box-shadow:0 6px 20px rgba(37,99,235,0.4);"
    >
      机位核验二维码
    </button>

    <!-- Top Header -->
    <header style="display:flex;justify-content:space-between;align-items:center;border-bottom:1px solid #334155;padding-bottom:14px;padding-right:150px;">
      <div>
        <div style="color:#38bdf8;font-size:13px;font-weight:800;letter-spacing:1.2px;">机位登记</div>
        <h1 style="margin:4px 0 0;font-size:26px;">{{ contestName }}</h1>
      </div>
      <div style="display:flex;align-items:center;gap:18px;">
        <div style="text-align:right;">
          <div style="font-size:12px;color:#94a3b8;">本机地址 {{ primaryIp || '检测中' }} · 设备编号 {{ clientId }}</div>
          <div style="font-size:16px;font-weight:800;color:#34d399;">
            已登记 {{ registrationSeats?.bound_count ?? boundList.length }} / {{ registrationSeats?.total ?? (unboundList.length + boundList.length) }}
          </div>
        </div>
        <button @click="emit('open-settings')" style="background:#1e293b;color:#94a3b8;border:1px solid #334155;padding:6px 12px;border-radius:8px;font-size:12px;cursor:pointer;">
          本机设置
        </button>
      </div>
    </header>

    <!-- Displaced / Released Banner -->
    <div v-if="displacedNotice" style="margin-top:14px;background:#7c2d12;border:2px solid #f97316;color:#ffedd5;padding:12px 18px;border-radius:10px;font-size:16px;font-weight:700;">
      {{ displacedNotice }}
    </div>

    <!-- GIANT VOLUNTEER CONFIRMATION DISPLAY WHEN BOUND (No Fixed QR Clutter) -->
    <main v-if="isBoundDisplay" style="flex:1;display:flex;align-items:center;justify-content:center;padding:20px 0;">
      <section style="width:100%;max-width:960px;background:#0f172a;border:3px solid #22c55e;border-radius:20px;padding:42px 48px;box-shadow:0 0 40px rgba(34,197,94,0.18);">
        <div style="display:inline-block;background:#16a34a;color:#fff;padding:7px 18px;border-radius:999px;font-size:16px;font-weight:800;letter-spacing:1px;">
          已登记机位
        </div>
        <div style="font-size:118px;font-weight:950;line-height:1.05;letter-spacing:3px;color:#4ade80;margin:16px 0 10px;">
          {{ seatBinding.seat_code }}
        </div>
        <div style="font-size:32px;font-weight:800;color:#f8fafc;margin-bottom:12px;">
          {{ seatBinding.room_name || '未分配机房' }} · {{ seatBinding.team_name || '待排座' }}
        </div>
        <div style="font-size:22px;color:#cbd5e1;margin-bottom:28px;">
          {{ seatBinding.organization || '参赛单位' }}
          <span v-if="seatBinding.class_name"> · {{ seatBinding.class_name }}</span>
          <span v-if="seatBinding.oj_username" style="margin-left:14px;color:#38bdf8;font-family:monospace;">OJ: {{ seatBinding.oj_username }}</span>
        </div>
        <div style="display:flex;gap:14px;align-items:center;flex-wrap:wrap;">
          <button @click="repickMode = true" style="background:#334155;color:#f8fafc;border:1px solid #64748b;padding:12px 22px;border-radius:10px;font-size:16px;font-weight:700;cursor:pointer;">
            重选机位（R 或 Esc）
          </button>
          <span style="color:#94a3b8;font-size:14px;">请等待工作人员结束登记。同一机位被另一台考试机登记后，本机将解除绑定。</span>
        </div>
      </section>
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
            未登记 {{ unboundList.length }} 个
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
            已登记 {{ boundList.length }} 个 · 选择后将替换原考试机
          </button>
        </div>

        <div style="display:flex;align-items:center;gap:12px;">
          <button v-if="seatBinding?.seat_id" @click="repickMode = false" style="background:#166534;color:#fff;border:0;padding:8px 14px;border-radius:8px;font-size:13px;cursor:pointer;">
            返回机位 {{ seatBinding.seat_code }}
          </button>
          <div style="font-size:16px;font-weight:700;color:#cbd5e1;background:#1e293b;padding:8px 16px;border-radius:8px;border:1px solid #334155;">
            第 {{ pageInfo.pageIndex + 1 }} / {{ pageInfo.totalPages }} 页 · 每页 {{ nav.pageSize }} 行
          </div>
        </div>
      </div>

      <!-- Vertical List (Dynamically sized to window height) -->
      <div
        ref="listContainerRef"
        style="flex:1;min-height:0;overflow:hidden;background:#0f172a;border:1px solid #334155;border-radius:14px;padding:10px;display:flex;flex-direction:column;gap:6px;box-sizing:border-box;"
      >
        <div v-if="pageInfo.pageItems.length === 0" style="flex:1;display:flex;align-items:center;justify-content:center;color:#94a3b8;font-size:20px;">
          {{ nav.activeTab === 'unbound' ? '所有机位均已登记，按 Tab 查看' : '暂无已登记机位' }}
        </div>

        <div
          v-for="(item, idx) in pageInfo.pageItems"
          :key="item.seat_id"
          @click="nav.selectedIndex = pageInfo.startIndex + idx; triggerClaim(item)"
          :style="{
            height: `${ROW_HEIGHT}px`,
            boxSizing: 'border-box',
            flexShrink: 0,
            display: 'grid',
            gridTemplateColumns: '170px 140px 1.4fr 1.2fr 160px',
            alignItems: 'center',
            gap: '12px',
            padding: '0 18px',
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
            {{ item.team_name || '待排座' }}
          </div>
          <div style="font-size:14px;color:#cbd5e1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">
            {{ item.organization || '' }} {{ item.class_name ? `· ${item.class_name}` : '' }}
          </div>
          <div style="text-align:right;font-size:13px;font-weight:700;" :style="{ color: item.is_bound ? '#fbbf24' : '#4ade80' }">
            {{ item.is_bound ? (item.device_id ? `已登记 · 设备 ${item.device_id.slice(-6)}` : '已登记') : '未登记' }}
          </div>
        </div>
      </div>

      <!-- Keyboard Legend Footer -->
      <footer style="margin-top:12px;display:flex;justify-content:space-between;align-items:center;color:#94a3b8;font-size:14px;">
        <div style="display:flex;gap:18px;font-weight:700;color:#e2e8f0;">
          <span>[↑ / ↓] 上一个 / 下一个</span>
          <span>[← / →] 上一页 / 下一页</span>
          <span>[Tab] 切换列表</span>
          <span style="color:#4ade80;">[空格或 Enter] 确认登记</span>
        </div>
        <div style="color:#38bdf8;">{{ feedbackMsg }}</div>
      </footer>
    </main>

    <!-- QR Code Popup Modal -->
    <div
      v-if="showQrModal && showQr !== false"
      @click.self="showQrModal = false"
      style="position:fixed;inset:0;z-index:2200;background:rgba(2,6,23,0.72);display:flex;align-items:center;justify-content:center;"
    >
      <div style="background:#1e293b;border:2px solid #3b82f6;border-radius:18px;padding:26px 30px;text-align:center;min-width:300px;box-shadow:0 24px 60px rgba(0,0,0,0.45);">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:14px;">
          <strong style="font-size:18px;color:#f8fafc;">机位核验码</strong>
          <button @click="showQrModal = false" style="border:0;background:transparent;color:#94a3b8;font-size:18px;cursor:pointer;">✕</button>
        </div>
        <img v-if="qrDataUrl" :src="qrDataUrl" alt="DEV QR" style="width:220px;height:220px;background:#fff;padding:10px;border-radius:12px;" />
        <div style="margin-top:12px;font-size:16px;font-weight:800;color:#4ade80;">
          {{ seatBinding?.room_name || '未分配机房' }} · {{ seatBinding?.seat_code || '待登记' }}
        </div>
        <div style="margin-top:4px;font-size:12.5px;color:#94a3b8;">工作人员可扫码核验机位或换机</div>
      </div>
    </div>
  </div>
</template>
