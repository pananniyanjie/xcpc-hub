import { defineStore } from 'pinia'
import { ref } from 'vue'

export interface DockedSeatStream {
  seatId: string
  roomId?: string
  teamId?: string
  teamName?: string
  orgName?: string
  severity?: 'normal' | 'warn' | 'danger' | 'offline'
}

export const useVideoDockStore = defineStore('videoDock', () => {
  const streams = ref<DockedSeatStream[]>([])
  const minimized = ref<boolean>(false)
  const layout = ref<'1' | '1x2' | '2x2'>('2x2')
  const pendingOverflowCandidates = ref<DockedSeatStream[]>([])
  const showOverflowModal = ref<boolean>(false)
  const pendingReplaceTarget = ref<DockedSeatStream | null>(null)
  const showReplaceModal = ref<boolean>(false)

  function syncAutoLayout() {
    const n = streams.value.length
    if (n <= 1) layout.value = '1'
    else if (n === 2) layout.value = '1x2'
    else layout.value = '2x2'
  }

  function openSeat(item: DockedSeatStream) {
    minimized.value = false
    const existing = streams.value.find((s) => s.seatId === item.seatId)
    if (existing) {
      Object.assign(existing, item)
      return
    }
    if (streams.value.length >= 4) {
      pendingReplaceTarget.value = item
      showReplaceModal.value = true
      return
    }
    streams.value.push(item)
    syncAutoLayout()
  }

  function openBatch(items: DockedSeatStream[]) {
    if (!items.length) return
    minimized.value = false
    if (items.length > 4) {
      // Sort danger > warn > others first per Doc 06 §2.4
      const rank = (s?: string) => (s === 'danger' ? 0 : s === 'warn' ? 1 : 2)
      pendingOverflowCandidates.value = [...items].sort((a, b) => rank(a.severity) - rank(b.severity))
      showOverflowModal.value = true
      return
    }
    streams.value = items.slice(0, 4)
    syncAutoLayout()
  }

  function confirmOverflowSelection(selectedSeatIds: string[]) {
    const picked = pendingOverflowCandidates.value
      .filter((c) => selectedSeatIds.includes(c.seatId))
      .slice(0, 4)
    streams.value = picked
    showOverflowModal.value = false
    pendingOverflowCandidates.value = []
    syncAutoLayout()
  }

  function replaceStreamAt(index: number) {
    if (!pendingReplaceTarget.value) return
    if (index >= 0 && index < streams.value.length) {
      streams.value.splice(index, 1, pendingReplaceTarget.value)
    }
    pendingReplaceTarget.value = null
    showReplaceModal.value = false
  }

  function closeSeat(seatId: string) {
    streams.value = streams.value.filter((s) => s.seatId !== seatId)
    syncAutoLayout()
  }

  function closeAll() {
    streams.value = []
    minimized.value = false
  }

  return {
    streams,
    minimized,
    layout,
    pendingOverflowCandidates,
    showOverflowModal,
    pendingReplaceTarget,
    showReplaceModal,
    openSeat,
    openBatch,
    confirmOverflowSelection,
    replaceStreamAt,
    closeSeat,
    closeAll,
  }
})
