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

  let sharedAudioCtx: AudioContext | null = null
  let audioUnlockBound = false

  function ensureAudioContext(): AudioContext | null {
    if (typeof window === 'undefined') return null
    const AudioCtx = window.AudioContext || (window as any).webkitAudioContext
    if (!AudioCtx) return null
    if (!sharedAudioCtx) {
      try {
        sharedAudioCtx = new AudioCtx()
      } catch {
        return null
      }
    }
    if (sharedAudioCtx.state === 'suspended') {
      sharedAudioCtx.resume().catch(() => {})
    }
    return sharedAudioCtx
  }

  function bindAudioUnlockOnce() {
    if (audioUnlockBound || typeof window === 'undefined') return
    audioUnlockBound = true
    const unlock = () => {
      const ctx = ensureAudioContext()
      if (ctx && ctx.state === 'running') {
        window.removeEventListener('pointerdown', unlock, true)
        window.removeEventListener('keydown', unlock, true)
      }
    }
    window.addEventListener('pointerdown', unlock, true)
    window.addEventListener('keydown', unlock, true)
  }
  bindAudioUnlockOnce()

  function playBeep(kind: 'danger' | 'warn' | 'info' | 'ticket' | 'order' = 'warn') {
    if (!soundEnabled.value) return
    try {
      const ctx = ensureAudioContext()
      if (!ctx) return
      const now = ctx.currentTime
      const scheduleTone = (freq: number, startOffset: number, dur: number, vol: number, wave: OscillatorType = 'sine') => {
        const osc = ctx.createOscillator()
        const gain = ctx.createGain()
        osc.type = wave
        osc.frequency.setValueAtTime(freq, now + startOffset)
        gain.gain.setValueAtTime(0.0001, now + startOffset)
        gain.gain.linearRampToValueAtTime(vol, now + startOffset + 0.012)
        gain.gain.exponentialRampToValueAtTime(0.0008, now + startOffset + dur)
        osc.connect(gain)
        gain.connect(ctx.destination)
        osc.start(now + startOffset)
        osc.stop(now + startOffset + dur + 0.01)
      }

      if (kind === 'danger') {
        // 高危监考告警：急促双音提醒
        scheduleTone(880, 0, 0.14, 0.14, 'triangle')
        scheduleTone(1174.66, 0.16, 0.22, 0.16, 'triangle')
      } else if (kind === 'ticket') {
        // 选手求助来单：清晰双音门铃（C5 -> G5）
        scheduleTone(587.33, 0, 0.15, 0.14, 'sine')
        scheduleTone(880, 0.15, 0.28, 0.15, 'sine')
      } else if (kind === 'order') {
        // 气球 / 代码打印新单：轻快双和弦（E5 -> A5）
        scheduleTone(659.25, 0, 0.12, 0.11, 'sine')
        scheduleTone(880, 0.13, 0.22, 0.12, 'sine')
      } else if (kind === 'warn') {
        scheduleTone(659.25, 0, 0.18, 0.12, 'sine')
        scheduleTone(783.99, 0.18, 0.22, 0.12, 'sine')
      } else {
        scheduleTone(523.25, 0, 0.2, 0.09, 'sine')
      }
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
    if (entry.category === 'ticket') {
      playBeep('ticket')
    } else if (entry.category === 'printer') {
      playBeep('order')
    } else if (entry.severity === 'danger' || entry.category === 'alert') {
      playBeep(entry.severity === 'danger' ? 'danger' : 'warn')
    } else if (entry.severity === 'warn') {
      playBeep('warn')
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
    if (val) playBeep('order')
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
