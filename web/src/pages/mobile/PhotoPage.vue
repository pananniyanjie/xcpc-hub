<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Camera, Check, Image as ImageIcon, Upload, X } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useToast } from '@/app/ui/toast'
import { useTerms } from '@/app/i18n/useTerms'

/**
 * 原型 mobile.html ④ 拍摄清单 + ⑤ 拍照上传。
 * 清单来自 /photos/checklist（已排座队伍，按实时排名）；拍照用系统相机，预览确认后上传。
 * 说明：奖牌分区依赖颁奖规则，当前赛事未单独存储，因此按“待拍 / 已拍”分组，不虚构金银铜分界。
 * 后台“通知摄影 / 退回重拍”的队伍置顶到“优先拍摄”并显示原因；清单每 30 秒自动刷新。
 */
interface Item {
  team_id: string
  team_name: string
  organization: string
  unfrozen_rank: number
  solved_count: number
  seat_code: string
  room_name: string
  photo_url: string
  has_photo: boolean
  requested?: boolean
  request_reason?: string
}

const contest = useContestStore()
const toast = useToast()
const { terms } = useTerms()

const items = ref<Item[]>([])
const loadState = ref<'loading' | 'ready' | 'error'>('loading')
const fileInput = ref<HTMLInputElement | null>(null)
const target = ref<Item | null>(null)
const manualSeat = ref('')
const pickedFile = ref<File | null>(null)
const previewUrl = ref('')
const uploading = ref(false)

const byRank = (a: Item, b: Item) => (a.unfrozen_rank || 1e9) - (b.unfrozen_rank || 1e9) || a.seat_code.localeCompare(b.seat_code)
const urgent = computed(() => items.value.filter((i) => i.requested).sort(byRank))
const todo = computed(() => items.value.filter((i) => !i.has_photo && !i.requested).sort(byRank))
const done = computed(() => items.value.filter((i) => i.has_photo && !i.requested).sort(byRank))
const doneCount = computed(() => items.value.filter((i) => i.has_photo && !i.requested).length)
const pct = computed(() => (items.value.length ? (doneCount.value / items.value.length) * 100 : 0))

async function load() {
  const cid = contest.currentContestId
  if (!cid) return
  try {
    const res = await api.get<Item[]>(`/api/v1/contests/${encodeURIComponent(cid)}/photos/checklist`)
    items.value = (Array.isArray(res) ? res : []).filter((i) => i.seat_code)
    loadState.value = 'ready'
  } catch {
    loadState.value = 'error'
  }
}

function shoot(item: Item | null) {
  target.value = item
  if (fileInput.value) {
    fileInput.value.value = ''
    fileInput.value.click()
  }
}
function shootManual() {
  const code = manualSeat.value.trim()
  if (!code) {
    toast.warn('请填写机位号')
    return
  }
  const hit = items.value.find((i) => i.seat_code.toLowerCase() === code.toLowerCase())
  shoot(hit || { team_id: '', team_name: '', organization: '', unfrozen_rank: 0, solved_count: 0, seat_code: code, room_name: '', photo_url: '', has_photo: false })
}

function onPicked(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  if (!file || !target.value) return
  clearPreview()
  pickedFile.value = file
  previewUrl.value = URL.createObjectURL(file)
}
function clearPreview() {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
  previewUrl.value = ''
  pickedFile.value = null
}
function cancel() {
  clearPreview()
  target.value = null
}

async function upload() {
  const cid = contest.currentContestId
  const t = target.value
  if (!cid || !t || !pickedFile.value || uploading.value) return
  uploading.value = true
  try {
    const form = new FormData()
    form.append('seat_code', t.seat_code)
    if (t.team_id) form.append('team_id', t.team_id)
    form.append('photo', pickedFile.value)
    await apiRequest(`/api/v1/contests/${encodeURIComponent(cid)}/photos`, { method: 'POST', body: form })
    toast.ok(`${t.seat_code}${t.team_name ? ' · ' + t.team_name : ''} 照片已上传`)
    manualSeat.value = ''
    cancel()
    await load()
  } catch (err: any) {
    toast.error(err?.message || '上传失败，请核对机位号后重试')
  } finally {
    uploading.value = false
  }
}

watch(() => contest.currentContestId, load, { immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => { if (!previewUrl.value && !document.hidden) load() }, 30000)
})
onBeforeUnmount(() => { clearPreview(); clearInterval(timer) })
</script>

<template>
  <div>
    <input ref="fileInput" type="file" accept="image/*" capture="environment" hidden aria-label="拍摄现场照片" @change="onPicked" />

    <div class="m-header">
      <div class="row-between"><h1>拍摄清单</h1><span class="scope">已排座{{ terms.entry }}</span></div>
      <div class="row-between mt-3 text-[13px]">
        <span class="text-ink-3">已拍 <b class="num text-ink-1">{{ doneCount }}</b> / {{ items.length }}</span>
        <span class="text-ink-3">按实时排名排序</span>
      </div>
      <div class="progress ok mt-2"><i :style="{ width: `${pct}%` }" /></div>
    </div>

    <div class="m-pad">
      <div v-if="loadState !== 'ready' && !items.length" class="m-card m-empty">
        <template v-if="loadState === 'loading'">正在加载清单…</template>
        <template v-else>
          清单加载失败。
          <div class="mt-3"><button type="button" class="btn btn-sm" @click="load">重新加载</button></div>
        </template>
      </div>
      <div v-else-if="!items.length" class="m-card m-empty">暂无已排座{{ terms.entry }}。可在下方按机位号上传。</div>

      <template v-if="urgent.length">
        <div class="m-section-title"><span class="tier"><i class="bg-danger" />优先拍摄</span><span>{{ urgent.length }} 支</span></div>
        <div v-for="it in urgent" :key="'u' + (it.team_id || it.seat_code)" class="m-card shot urgent">
          <div class="thumb todo"><Camera :size="20" /></div>
          <div class="grow">
            <div class="truncate font-medium text-ink-1">{{ it.team_name || '—' }}</div>
            <div class="truncate text-[12px] text-ink-3">
              <span class="num">{{ it.seat_code }}</span>
              <template v-if="it.organization"> · {{ it.organization }}</template>
              <template v-if="it.unfrozen_rank"> · 第 {{ it.unfrozen_rank }} 名</template>
            </div>
            <div v-if="it.request_reason" class="text-[12px] text-danger">{{ it.request_reason }}</div>
          </div>
          <button type="button" class="btn btn-sm btn-primary shrink-0" @click="shoot(it)"><Camera :size="14" />拍照</button>
        </div>
      </template>

      <template v-if="todo.length">
        <div class="m-section-title"><span class="tier"><i class="bg-warn" />待拍</span><span>{{ todo.length }} 支</span></div>
        <div v-for="(it, idx) in todo" :key="it.team_id || it.seat_code" class="m-card shot">
          <div class="thumb todo"><Camera :size="20" /></div>
          <div class="grow">
            <div class="truncate font-medium text-ink-1">{{ it.team_name || '—' }}</div>
            <div class="truncate text-[12px] text-ink-3">
              <span class="num">{{ it.seat_code }}</span>
              <template v-if="it.organization"> · {{ it.organization }}</template>
              <template v-if="it.unfrozen_rank"> · 第 {{ it.unfrozen_rank }} 名</template>
            </div>
          </div>
          <button type="button" class="btn btn-sm shrink-0" :class="{ 'btn-primary': idx < 3 }" @click="shoot(it)"><Camera :size="14" />拍照</button>
        </div>
      </template>

      <template v-if="done.length">
        <div class="m-section-title"><span class="tier"><i class="bg-ok" />已拍</span><span>{{ done.length }} 支</span></div>
        <div v-for="it in done" :key="it.team_id || it.seat_code" class="m-card shot">
          <div class="thumb">
            <img v-if="it.photo_url" :src="it.photo_url" alt="" />
            <ImageIcon v-else :size="20" />
          </div>
          <div class="grow">
            <div class="truncate font-medium text-ink-1">{{ it.team_name || '—' }}</div>
            <div class="truncate text-[12px] text-ink-3">
              <span class="num">{{ it.seat_code }}</span>
              <template v-if="it.organization"> · {{ it.organization }}</template>
              <template v-if="it.unfrozen_rank"> · 第 {{ it.unfrozen_rank }} 名</template>
            </div>
          </div>
          <span class="tag tag-ok shrink-0">已拍</span>
          <button type="button" class="btn btn-text btn-sm shrink-0" @click="shoot(it)">重拍</button>
        </div>
      </template>

      <div class="m-section-title"><span>按机位号上传</span></div>
      <div class="m-card flex gap-2">
        <input v-model="manualSeat" class="m-input" placeholder="机位号，如 302-017" aria-label="机位号" @keydown.enter="shootManual" />
        <button type="button" class="btn btn-primary shrink-0 h-[44px]!" @click="shootManual"><Camera :size="16" />拍照</button>
      </div>
    </div>

    <!-- ⑤ 预览确认 -->
    <div v-if="previewUrl && target" class="cam-overlay">
      <div class="row-between px-4 py-3 text-white">
        <button type="button" class="icon-btn" aria-label="取消" @click="cancel"><X :size="22" /></button>
        <span class="text-[15px]">拍摄现场照</span>
        <span class="w-[22px]!" />
      </div>
      <div class="px-4">
        <div class="cam">
          <img :src="previewUrl" alt="照片预览" />
          <div class="corner c1" /><div class="corner c2" /><div class="corner c3" /><div class="corner c4" />
        </div>
      </div>
      <div class="cam-sheet">
        <div class="flex items-center gap-2.5">
          <span class="ci-icon" :class="target.team_name ? 'done' : 'warn'"><Check :size="14" /></span>
          <div class="grow">
            <div class="text-[12px] text-ink-3">{{ target.team_name ? '上传到机位' : `该机位没有匹配到已排座${terms.entry}` }}</div>
            <div class="text-[16px] font-semibold text-ink-1"><span class="num">{{ target.seat_code }}</span><template v-if="target.team_name"> · {{ target.team_name }}</template></div>
            <div v-if="target.organization || target.unfrozen_rank" class="text-[12px] text-ink-3">
              {{ target.organization }}<template v-if="target.unfrozen_rank"> · 当前第 {{ target.unfrozen_rank }} 名</template>
            </div>
          </div>
        </div>
        <div class="mt-4 flex gap-2">
          <button type="button" class="btn m-btn w-[110px]!" :disabled="uploading" @click="shoot(target)">重拍</button>
          <button type="button" class="btn btn-primary m-btn grow" :disabled="uploading" @click="upload">
            <Upload :size="18" />{{ uploading ? '上传中…' : '上传' }}
          </button>
        </div>
        <div class="mt-3 text-center text-[12px] text-ink-3">照片用于滚榜与颁奖大屏</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.shot { display: flex; gap: 12px; align-items: center; }
.shot.urgent { border-left: 3px solid var(--danger); }
.thumb { width: 64px; height: 48px; border-radius: 8px; flex: none; background: linear-gradient(135deg, #c7d7fe, #e0eaff); display: grid; place-items: center; color: var(--brand-600); overflow: hidden; }
.thumb img { width: 100%; height: 100%; object-fit: cover; }
.thumb.todo { background: var(--gray-100); border: 1.5px dashed var(--gray-300); color: var(--text-4); }
.tier { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; font-size: 13px; color: var(--text-1); }
.tier i { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
.cam-overlay { position: fixed; inset: 0; z-index: 50; background: #0b0f1a; display: flex; flex-direction: column; max-width: 540px; margin: 0 auto; }
.icon-btn { background: none; border: 0; color: #fff; padding: 0; cursor: pointer; }
.cam { position: relative; height: min(52dvh, 420px); border-radius: 16px; overflow: hidden; background: radial-gradient(ellipse at 40% 40%, #46526b, #12172a 75%); }
.cam img { width: 100%; height: 100%; object-fit: contain; }
.cam .corner { position: absolute; width: 24px; height: 24px; border-color: rgba(255,255,255,.8); border-style: solid; }
.cam .c1 { top: 16px; left: 16px; border-width: 2px 0 0 2px; }
.cam .c2 { top: 16px; right: 16px; border-width: 2px 2px 0 0; }
.cam .c3 { bottom: 16px; left: 16px; border-width: 0 0 2px 2px; }
.cam .c4 { bottom: 16px; right: 16px; border-width: 0 2px 2px 0; }
.cam-sheet { margin-top: auto; background: #fff; border-radius: 20px 20px 0 0; padding: 16px 16px calc(20px + env(safe-area-inset-bottom, 0px)); }
</style>
