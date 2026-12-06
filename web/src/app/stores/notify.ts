import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api } from '@/app/api/client'

export interface NotifyItem {
  id: string
  category: 'alert' | 'ticket' | 'printer' | 'broadcast' | 'system'
  title: string
  summary: string
  createdAt: string
  read: boolean
  routePath?: string
  severity?: 'danger' | 'warn' | 'info'
}

export interface OfflineActionItem {
  id: string
  label: string
  method: 'POST' | 'PUT'
  path: string
  body?: any
  createdAt: string
  retries: number
}

const OFFLINE_QUEUE_KEY = 'xcpc_offline_action_queue_v2'

function loadOfflineQueue(): OfflineActionItem[] {
  try {
    const raw = localStorage.getItem(OFFLINE_QUEUE_KEY)
    return raw ? JSON.parse(raw) : []
  } catch {
    return []
  }
}

export const useNotifyStore = defineStore('notify', () => {
  const items = ref<NotifyItem[]>([])
  const soundEnabled = ref<boolean>(localStorage.getItem('xcpc_sound_enabled') !== '0')
  const offlineQueue = ref<OfflineActionItem[]>(loadOfflineQueue())
  const syncingOffline = ref<boolean>(false)

  const unreadCount = computed(() => items.value.filter((i) => !i.read).length)
  const pendingSyncCount = computed(() => offlineQueue.value.length)

  function saveQueue() {
    localStorage.setItem(OFFLINE_QUEUE_KEY, JSON.stringify(offlineQueue.value))
  }

  function playBeep(kind: 'danger' | 'warn' | 'info' = 'warn') {
    if (!soundEnabled.value) return
    try {
      const AudioCtx = window.AudioContext || (window as any).webkitAudioContext
      if (!AudioCtx) return
      const ctx = new AudioCtx()
      const osc = ctx.createOscillator()
      const gain = ctx.createGain()
      osc.type = kind === 'danger' ? 'triangle' : 'sine'
      osc.frequency.value = kind === 'danger' ? 880 : kind === 'warn' ? 660 : 520
      gain.gain.setValueAtTime(0.08, ctx.currentTime)
      gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.22)
      osc.connect(gain)
      gain.connect(ctx.destination)
      osc.start()
      osc.stop(ctx.currentTime + 0.24)
    } catch {
      // Browser autoplay restriction ignored gracefully
    }
  }

  function pushNotification(item: Omit<NotifyItem, 'id' | 'createdAt' | 'read'> & { id?: string; createdAt?: string }) {
    const entry: NotifyItem = {
      id: item.id || `ntf-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      category: item.category,
      title: item.title,
      summary: item.summary,
      createdAt: item.createdAt || new Date().toISOString(),
      read: false,
      routePath: item.routePath,
      severity: item.severity || 'info',
    }
    items.value.unshift(entry)
    if (items.value.length > 120) {
      items.value.length = 120
    }
    if (entry.severity === 'danger' || entry.category === 'alert') {
      playBeep(entry.severity || 'warn')
    }
  }

  function markRead(id: string) {
    const target = items.value.find((i) => i.id === id)
    if (target) target.read = true
  }

  function markAllRead() {
    items.value.forEach((i) => {
      i.read = true
    })
  }

  function setSoundEnabled(val: boolean) {
    soundEnabled.value = val
    localStorage.setItem('xcpc_sound_enabled', val ? '1' : '0')
  }

  function enqueueOfflineAction(action: Omit<OfflineActionItem, 'id' | 'createdAt' | 'retries'>) {
    offlineQueue.value.push({
      ...action,
      id: `off-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
      createdAt: new Date().toISOString(),
      retries: 0,
    })
    saveQueue()
  }

  async function flushOfflineQueue(): Promise<{ synced: number; remaining: number }> {
    if (syncingOffline.value || offlineQueue.value.length === 0) {
      return { synced: 0, remaining: offlineQueue.value.length }
    }
    syncingOffline.value = true
    let synced = 0
    const nextQueue: OfflineActionItem[] = []
    try {
      for (const act of offlineQueue.value) {
        try {
          if (act.method === 'PUT') {
            await api.put(act.path, act.body)
          } else {
            await api.post(act.path, act.body)
          }
          synced++
        } catch (err: any) {
          // If network error (status 0) or 5xx, keep in queue; if 4xx conflict/already processed, drop after 3 retries
          if (err?.status === 0 || (err?.status >= 500 && act.retries < 5)) {
            nextQueue.push({ ...act, retries: act.retries + 1 })
          }
        }
      }
      offlineQueue.value = nextQueue
      saveQueue()
      return { synced, remaining: nextQueue.length }
    } finally {
      syncingOffline.value = false
    }
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('online', () => {
      flushOfflineQueue()
    })
  }

  return {
    items,
    soundEnabled,
    offlineQueue,
    syncingOffline,
    unreadCount,
    pendingSyncCount,
    pushNotification,
    markRead,
    markAllRead,
    setSoundEnabled,
    playBeep,
    enqueueOfflineAction,
    flushOfflineQueue,
  }
})
