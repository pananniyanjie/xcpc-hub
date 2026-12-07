<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { NCheckbox, NCheckboxGroup, NInput, NModal, NPopover, NSelect, NSwitch } from 'naive-ui'
import { Camera, ChevronDown, Copy, ExternalLink, Globe, Image as ImageIcon, Info, Lock, Plus, Radio, Search, Send, Trash2, Tv, Upload, X } from 'lucide-vue-next'
import { api, apiRequest } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import { useTerms } from '@/app/i18n/useTerms'
import { useSessionStore } from '@/app/stores/session'
import { useToast } from '@/app/ui/toast'
import { normalizeCapturedPhoto } from '@/app/ui/photoCapture'
import PageHeader from '@/components/ui/PageHeader.vue'
import Segmented from '@/components/ui/Segmented.vue'
import BulkBar from '@/components/BulkBar.vue'
import ArchiveView from '@/components/ArchiveView.vue'

/**
 * 原型 console-media.html：获奖照片（按奖项池与排名生成拍摄清单）/ 全部照片 / 活动相册 / 竞赛档案。
 * 主图三种比例裁剪保存在照片 crops 字段（比例为图片宽高的 0–1 小数）；设为主图后同步为 CLICS 队伍照片。
 * “通知摄影 / 退回重拍”写入拍摄请求，手机端拍摄清单置顶显示原因；上传该队照片后请求自动完成。
 */
type Tab = 'award' | 'teams' | 'all' | 'live' | 'album' | 'arch'
type Ratio = '16:9' | '4:3' | '1:1'
interface Crop { x: number; y: number; w: number; h: number }
interface Photo {
  id: string; team_id: string; team_name: string; org_name: string; seat_code: string; photo_url: string; tag: string
  is_primary: boolean; photographer: string; status: string; reject_reason: string; crops: Partial<Record<Ratio, Crop>>
  is_public: boolean; is_live?: boolean; live_published_at?: string; album_id: string; created_at: string
}
interface TeamCoverageItem {
  team_id: string; icpc_id: string; name: string; org: string; members: string[]
  room_id: string; room_name: string; seat_code: string; rank: number; solved: number
  photo_count: number; approved_count: number; pending_count: number; live_count: number
  primary_url: string; thumb_url: string; has_photo: boolean; requested: boolean; request_reason?: string
}
interface PhotoLiveConfig {
  enabled: boolean; title: string; subtitle: string; auto_publish_approved: boolean; allow_download: boolean; show_team_info: boolean
}
interface AwardTeam { team_id: string; name: string; org: string; rank: number; seat_code: string; primary_id: string; primary_url: string; crops: Partial<Record<Ratio, Crop>>; candidates: number; pending: number; requested: boolean; status: 'ok' | 'pending' | 'missing' }
interface AwardPool { id: string; name: string; groups: { tier: string; title: string; teams: AwardTeam[] }[] }
interface Album { id: string; name: string; cover_photo_id: string; cover_url: string; is_public: boolean; photo_count: number }
interface Takedown { id: string; photo_id: string; photo_url: string; requester: string; contact: string; reason: string; status: string; handled_by: string; created_at: string }

const route = useRoute()
const router = useRouter()
const contest = useContestStore()
const { terms, isIndividual } = useTerms()
const session = useSessionStore()
const toast = useToast()
const cid = computed(() => contest.currentContestId)
const base = (p = '') => `/api/v1/contests/${encodeURIComponent(cid.value)}${p}`
const canReview = computed(() => session.hasPerm('photo.review'))
const canArchive = computed(() => session.hasPerm('archive.publish'))

const TAGS: Record<string, string> = { desk: '桌前', freeze_focus: '封榜', ceremony: '颁奖', activity: '活动' }
const TAG_OPTS = Object.entries(TAGS).map(([value, label]) => ({ value, label }))
const STATUS: Record<string, [string, string]> = { pending: ['待审核', 'tag-warn'], approved: ['已采用', 'tag-ok'], rejected: ['已退回', 'tag-danger'] }
const TIER_COLOR: Record<string, string> = { t1: '#f5b400', t2: '#a0a8b5', t3: '#c77c3a', hm: '#3370ff' }

const VALID_TABS: Tab[] = ['award', 'teams', 'all', 'live', 'album', 'arch']
const tab = ref<Tab>(VALID_TABS.includes(route.query.tab as Tab) ? (route.query.tab as Tab) : 'award')
watch(tab, (t) => router.replace({ query: { ...route.query, tab: t === 'award' ? undefined : t } }))
watch(() => route.query.tab, (t) => {
  const v = (t as Tab) || 'award'
  if (v !== tab.value && VALID_TABS.includes(v)) tab.value = v
})

const photos = ref<Photo[]>([])
const albums = ref<Album[]>([])
const teams = ref<{ id: string; name: string; organization_name: string; seat_code: string; members: string[] }[]>([])
const awardData = ref<{ published: boolean; pools: AwardPool[]; totals: { need: number; done: number; missing: number; pending: number } }>({ published: false, pools: [], totals: { need: 0, done: 0, missing: 0, pending: 0 } })
const counts = ref({ photos: 0, pending: 0, live: 0, albums: 0, takedowns: 0, total_teams: 0, shot_teams: 0, unshot_teams: 0 })
const teamCov = ref<{ teams: TeamCoverageItem[]; rooms: { id: string; name: string }[]; totals: { total: number; shot: number; unshot: number } }>({ teams: [], rooms: [], totals: { total: 0, shot: 0, unshot: 0 } })
const liveCfg = reactive<PhotoLiveConfig>({ enabled: false, title: '', subtitle: '', auto_publish_approved: true, allow_download: true, show_team_info: true })
const liveSaving = ref(false)

async function loadPhotos() {
  const [p, a, c] = await Promise.all([
    api.get<Photo[]>(base('/media/photos')),
    api.get<Album[]>(base('/media/albums')),
    api.get<any>(base('/media/counts')),
  ])
  photos.value = (p || []).map((x) => ({ ...x, crops: x.crops || {} }))
  albums.value = a || []
  counts.value = { ...counts.value, ...c }
}
async function loadTeamCoverage() {
  try {
    teamCov.value = await api.get<any>(base('/media/team-coverage'))
  } catch {
    teamCov.value = { teams: [], rooms: [], totals: { total: 0, shot: 0, unshot: 0 } }
  }
}
async function loadPhotoLive() {
  try {
    const r = await api.get<{ config: PhotoLiveConfig; live: number }>(base('/media/photo-live'))
    if (r?.config) Object.assign(liveCfg, r.config)
  } catch {
    // 保留默认配置
  }
}
async function loadAward() {
  awardData.value = await api.get<any>(base('/media/award-photos'))
  if (poolIdx.value >= awardData.value.pools.length) poolIdx.value = 0
}
async function load() {
  if (!cid.value) return
  try {
    await Promise.all([loadPhotos(), loadAward(), loadTeamCoverage(), loadPhotoLive(), api.get<any[]>(base('/teams')).then((t) => (teams.value = t || [])).catch(() => {})])
    if (canArchive.value) await loadArchive()
  } catch (e: any) {
    toast.error(e?.message || '读取影像数据失败')
  }
}
watch(cid, load, { immediate: true })
async function refresh() {
  await Promise.all([loadPhotos(), loadAward(), loadTeamCoverage(), loadPhotoLive()]).catch((e) => toast.error(e?.message || '刷新失败'))
}
const teamOpts = computed(() => teams.value.map((t) => ({ value: t.id, label: `${t.name}${t.organization_name ? ' · ' + t.organization_name : ''}${t.seat_code ? ' · ' + t.seat_code : ''}` })))

function fmtTime(s: string) {
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getMonth() + 1}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
/** 按裁剪框把图片显示在同比例容器里（背景图方式，裁剪框比例与容器一致时精确）。 */
function cropStyle(url: string, c?: Crop) {
  if (!c || c.w >= 0.999 && c.h >= 0.999) return { backgroundImage: `url(${url})`, backgroundSize: 'cover', backgroundPosition: 'center' }
  const px = c.w >= 0.999 ? 0 : (c.x / (1 - c.w)) * 100
  const py = c.h >= 0.999 ? 0 : (c.y / (1 - c.h)) * 100
  return { backgroundImage: `url(${url})`, backgroundSize: `${100 / c.w}% ${100 / c.h}%`, backgroundPosition: `${px}% ${py}%` }
}

/* ---------- 获奖照片 ---------- */
const poolIdx = ref(0)
const onlyTodo = ref(false)
const pool = computed(() => awardData.value.pools[poolIdx.value])
const poolOpts = computed(() => awardData.value.pools.map((p, i) => ({ value: String(i), label: `奖项池 ${i + 1} · ${p.name}` })))
const poolSel = computed({ get: () => String(poolIdx.value), set: (v: string) => (poolIdx.value = Number(v)) })
const shownGroups = computed(() => (pool.value?.groups || []).map((g) => ({ ...g, teams: onlyTodo.value ? g.teams.filter((t) => t.status !== 'ok') : g.teams })).filter((g) => g.teams.length))
const missingTeams = computed(() => awardData.value.pools.flatMap((p) => p.groups.flatMap((g) => g.teams.filter((t) => t.status === 'missing'))))
const progressPct = computed(() => (awardData.value.totals.need ? (awardData.value.totals.done / awardData.value.totals.need) * 100 : 0))

async function notify(teamIds: string[], reason: string) {
  const ids = [...new Set(teamIds)]
  if (!ids.length) return
  try {
    await api.post(base('/media/requests'), { team_ids: ids, reason })
    toast.ok(`已通知摄影组，${terms.value.entryCount(ids.length)}已在拍摄清单置顶`)
    await loadAward()
  } catch (e: any) {
    toast.error(e?.message || '通知失败')
  }
}
function onAwardCard(t: AwardTeam) {
  if (t.status === 'missing') {
    if (!canReview.value) return
    if (t.requested) toast.info('已通知摄影组优先拍摄，等待上传')
    else notify([t.team_id], `获奖${terms.value.entry}缺少照片`)
    return
  }
  openPick(t.team_id, `${t.rank ? '#' + t.rank + ' ' : ''}${t.name}${t.org ? ' · ' + t.org : ''}`)
}

/* ---------- 选图与裁剪 ---------- */
const RATIOS: { r: Ratio; v: number; label: string; hint: string }[] = [
  { r: '16:9', v: 16 / 9, label: '滚榜 16:9', hint: '大屏、ICPC Resolver' },
  { r: '4:3', v: 4 / 3, label: '颁奖卡 4:3', hint: '' },
  { r: '1:1', v: 1, label: '头像 1:1', hint: '' },
]
const pick = reactive({ open: false, teamId: '', title: '', selId: '', aspect: 4 / 3, isPublic: true, saving: false, crops: {} as Record<Ratio, Crop> })
const cands = computed(() => photos.value.filter((p) => p.team_id === pick.teamId && p.status !== 'rejected').sort((a, b) => Number(b.is_primary) - Number(a.is_primary) || a.created_at.localeCompare(b.created_at)))
const selPhoto = computed(() => photos.value.find((p) => p.id === pick.selId))

function maxCrop(ratio: number, aspect: number, scale = 1): Crop {
  // 图片宽高比 aspect（宽/高）；裁剪框在图片坐标中的宽高（0–1）
  let w = 1, h = aspect / ratio
  if (h > 1) { h = 1; w = ratio / aspect }
  w *= scale; h *= scale
  return { x: (1 - w) / 2, y: (1 - h) / 2, w, h }
}
function resetCrops(p?: Photo) {
  for (const { r, v } of RATIOS) {
    const saved = p?.crops?.[r]
    pick.crops[r] = saved && saved.w > 0 ? { ...saved } : maxCrop(v, pick.aspect, 0.9)
  }
}
function openPick(teamId: string, title: string) {
  pick.teamId = teamId
  pick.title = title
  pick.open = true
  const first = cands.value[0]
  selectCand(first)
}
function selectCand(p?: Photo) {
  pick.selId = p?.id || ''
  pick.isPublic = p ? p.is_public : true
  if (!p) return
  const img = new Image()
  img.onload = () => {
    pick.aspect = img.naturalWidth / img.naturalHeight || 4 / 3
    resetCrops(p)
  }
  img.onerror = () => { pick.aspect = 4 / 3; resetCrops(p) }
  img.src = p.photo_url
}
function setScale(r: Ratio, v: number, scale: number) {
  const c = pick.crops[r]
  const m = maxCrop(v, pick.aspect, scale)
  const cx = c.x + c.w / 2, cy = c.y + c.h / 2
  pick.crops[r] = { w: m.w, h: m.h, x: Math.min(1 - m.w, Math.max(0, cx - m.w / 2)), y: Math.min(1 - m.h, Math.max(0, cy - m.h / 2)) }
}
function scaleOf(r: Ratio, v: number) {
  const m = maxCrop(v, pick.aspect)
  return Math.round((pick.crops[r]?.w / m.w) * 100) || 100
}
function startDrag(ev: PointerEvent, r: Ratio) {
  const box = (ev.currentTarget as HTMLElement).parentElement!.getBoundingClientRect()
  const c0 = { ...pick.crops[r] }
  const sx = ev.clientX, sy = ev.clientY
  const mv = (e: PointerEvent) => {
    const c = pick.crops[r]
    c.x = Math.max(0, Math.min(1 - c.w, c0.x + (e.clientX - sx) / box.width))
    c.y = Math.max(0, Math.min(1 - c.h, c0.y + (e.clientY - sy) / box.height))
  }
  const up = () => { window.removeEventListener('pointermove', mv); window.removeEventListener('pointerup', up) }
  window.addEventListener('pointermove', mv)
  window.addEventListener('pointerup', up)
  ev.preventDefault()
}
function nudge(ev: KeyboardEvent, r: Ratio) {
  const d = ev.shiftKey ? 0.05 : 0.01
  const c = pick.crops[r]
  const map: Record<string, [number, number]> = { ArrowLeft: [-d, 0], ArrowRight: [d, 0], ArrowUp: [0, -d], ArrowDown: [0, d] }
  const m = map[ev.key]
  if (!m) return
  c.x = Math.max(0, Math.min(1 - c.w, c.x + m[0]))
  c.y = Math.max(0, Math.min(1 - c.h, c.y + m[1]))
  ev.preventDefault()
}
const round = (c: Crop) => ({ x: +c.x.toFixed(4), y: +c.y.toFixed(4), w: +c.w.toFixed(4), h: +c.h.toFixed(4) })
async function savePick() {
  if (!selPhoto.value) return
  pick.saving = true
  try {
    const crops = Object.fromEntries(RATIOS.map(({ r }) => [r, round(pick.crops[r])]))
    await api.put(base(`/media/photos/${encodeURIComponent(selPhoto.value.id)}`), { set_primary: true, crops, is_public: pick.isPublic })
    toast.ok(selPhoto.value.is_primary ? '裁剪已保存' : `已设为主图，滚榜与 CLICS ${terms.value.entry}照片同步更新`)
    pick.open = false
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    pick.saving = false
  }
}

/* ---------- 退回重拍 ---------- */
const REJECT_REASONS = ['画面模糊', '人员不全', '角度不佳', '其他'] as const
const rej = reactive({ open: false, ids: [] as string[], reason: '画面模糊' as string, note: '' })
const rejectReasonOpts = REJECT_REASONS.map((r) => ({ value: r, label: r }))
function openReject(ids: string[]) {
  Object.assign(rej, { open: true, ids, reason: '画面模糊', note: '' })
}
async function doReject() {
  if (rej.reason === '其他' && !rej.note.trim()) return toast.warn('请填写补充说明')
  const reason = rej.reason === '其他' ? rej.note.trim() : rej.note.trim() ? `${rej.reason}：${rej.note.trim()}` : rej.reason
  try {
    for (const id of rej.ids) await api.put(base(`/media/photos/${encodeURIComponent(id)}`), { status: 'rejected', reject_reason: reason })
    const linked = rej.ids.filter((id) => photos.value.find((p) => p.id === id)?.team_id).length
    toast.ok(linked ? `已退回，该${terms.value.entry}已在摄影组拍摄清单置顶` : '已退回')
    rej.open = false
    pick.open = false
    detail.open = false
    picked.value = []
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '退回失败')
  }
}

/* ---------- 上传 ---------- */
const up = reactive({ open: false, files: [] as File[], tag: 'desk', teamId: null as string | null, busy: false, result: null as null | { uploaded: number; matched: number; results: any[] } })
const fileInput = ref<HTMLInputElement>()
const dragOver = ref(false)
const ACCEPT = ['image/jpeg', 'image/png', 'image/webp', 'image/heic', 'image/heif']
async function addFiles(list: FileList | File[] | null | undefined) {
  if (!list) return
  const arr = Array.from(list)
  const normalized: File[] = []
  for (const raw of arr) {
    if (raw.size > 40 * 1024 * 1024) {
      toast.warn(`${raw.name} 超过 40 MB，已跳过`)
      continue
    }
    const f = await normalizeCapturedPhoto(raw)
    if (!['image/jpeg', 'image/png', 'image/webp'].includes(f.type) && !/\.(jpe?g|png|webp)$/i.test(f.name)) {
      toast.warn(`${raw.name} 格式不支持`)
      continue
    }
    normalized.push(f)
  }
  up.files.push(...normalized)
  up.result = null
}
function openUpload(files?: FileList | File[] | null, presetTeamId?: string | null) {
  Object.assign(up, { open: true, files: [], tag: 'desk', teamId: presetTeamId || null, result: null })
  addFiles(files)
}

/* ---------- 按队伍/选手拍摄进度与原生相机直拍 ---------- */
const tcKw = ref('')
const tcRoom = ref('all')
const tcState = ref<'all' | 'unshot' | 'shot'>('all')
const directCamInput = ref<HTMLInputElement | null>(null)
const directCamTarget = ref<TeamCoverageItem | null>(null)
const directCamUploading = ref(false)
const tcRoomOpts = computed(() => [{ value: 'all', label: '全部机房' }, ...teamCov.value.rooms.map((r) => ({ value: r.id, label: r.name }))])
const shownCoverage = computed(() => {
  const k = tcKw.value.trim().toLowerCase()
  return teamCov.value.teams.filter((t) => {
    if (tcRoom.value !== 'all' && t.room_id !== tcRoom.value) return false
    if (tcState.value === 'unshot' && t.has_photo) return false
    if (tcState.value === 'shot' && !t.has_photo) return false
    if (k && ![t.name, t.org, t.seat_code, t.room_name, t.icpc_id, ...t.members].some((s) => (s || '').toLowerCase().includes(k))) return false
    return true
  })
})
const tcPct = computed(() => (teamCov.value.totals.total ? (teamCov.value.totals.shot / teamCov.value.totals.total) * 100 : 0))
function triggerTeamCamera(item: TeamCoverageItem) {
  directCamTarget.value = item
  if (directCamInput.value) {
    directCamInput.value.value = ''
    directCamInput.value.click()
  }
}
async function onDirectCameraPicked(ev: Event) {
  const raw = (ev.target as HTMLInputElement).files?.[0]
  const t = directCamTarget.value
  if (!raw || !t || !cid.value) return
  directCamUploading.value = true
  try {
    const file = await normalizeCapturedPhoto(raw)
    const fd = new FormData()
    if (t.seat_code) fd.append('seat_code', t.seat_code)
    fd.append('team_id', t.team_id)
    fd.append('photo', file, file.name || 'shot.jpg')
    await apiRequest(base('/photos'), { method: 'POST', body: fd })
    toast.ok(`已拍摄并上传：${t.name}`)
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '拍摄上传失败')
  } finally {
    directCamUploading.value = false
    directCamTarget.value = null
  }
}

/* ---------- 照片直播 ---------- */
const photoLiveUrl = computed(() => `${location.origin}/photo-live?contest_id=${encodeURIComponent(cid.value)}`)
const livePhotos = computed(() => photos.value.filter((p) => p.is_live && p.status !== 'rejected' && p.is_public))
async function savePhotoLiveConfig(msg = '照片直播设置已保存') {
  if (!cid.value) return
  liveSaving.value = true
  try {
    await api.put(base('/media/photo-live'), liveCfg)
    toast.ok(msg)
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    liveSaving.value = false
  }
}
async function batchPublishLive(photoIds: string[], isLive: boolean, publishAllApproved = false) {
  try {
    const r = await api.post<{ updated: number; live: number }>(base('/media/photos/live'), {
      photo_ids: photoIds,
      is_live: isLive,
      publish_all_approved: publishAllApproved,
    })
    toast.ok(publishAllApproved ? `已将全部已采用照片发布到直播（当前直播 ${r.live} 张）` : isLive ? `已发布 ${r.updated} 张到照片直播` : `已从照片直播撤下 ${r.updated} 张`)
    picked.value = []
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
async function copyLiveUrl() {
  try {
    await navigator.clipboard.writeText(photoLiveUrl.value)
    toast.ok('已复制照片直播地址')
  } catch {
    toast.warn(photoLiveUrl.value)
  }
}
function onDrop(ev: DragEvent, openModal: boolean) {
  dragOver.value = false
  const files = ev.dataTransfer?.files
  if (openModal) openUpload(files)
  else addFiles(files)
}
async function doUpload() {
  if (!up.files.length) return
  up.busy = true
  try {
    const fd = new FormData()
    up.files.forEach((f) => fd.append('photos', f, f.name))
    fd.append('tag', up.tag)
    if (up.teamId) fd.append('team_id', up.teamId)
    const res = await apiRequest<any>(base('/media/upload'), { method: 'POST', body: fd, timeoutMs: 180000 })
    up.result = res
    up.files = []
    toast.ok(`已上传 ${res.uploaded} 张${up.tag === 'activity' ? '' : `，${res.matched} 张自动关联${terms.value.entry}`}`)
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '上传失败')
  } finally {
    up.busy = false
  }
}

/* ---------- 全部照片 ---------- */
const kw = ref('')
const fStatus = ref<string[]>([])
const fTag = ref<string[]>([])
const fShooter = ref<string[]>([])
const fLink = ref<string[]>([])
const fAlbum = ref<string[]>([])
const shooterOpts = computed(() => [...new Set(photos.value.map((p) => p.photographer).filter(Boolean))].map((v) => ({ value: v, label: v })))
const albumOpts = computed(() => albums.value.map((a) => ({ value: a.id, label: a.name })))
const filters = computed(() => [
  { name: '状态', model: fStatus, opts: Object.entries(STATUS).map(([value, [label]]) => ({ value, label })) },
  { name: '标签', model: fTag, opts: TAG_OPTS },
  { name: '摄影师', model: fShooter, opts: shooterOpts.value },
  { name: terms.value.entry, model: fLink, opts: [{ value: 'linked', label: `已关联${terms.value.entry}` }, { value: 'unlinked', label: `未关联${terms.value.entry}` }, { value: 'primary', label: '主图' }] },
  { name: '相册', model: fAlbum, opts: [{ value: '', label: '未加入相册' }, ...albumOpts.value] },
])
function chipLabel(name: string, v: string[], opts: { value: string; label: string }[]) {
  if (!v.length) return name
  const first = opts.find((o) => o.value === v[0])?.label || v[0]
  return `${name}：${first}${v.length > 1 ? ` 等 ${v.length} 项` : ''}`
}
const shownPhotos = computed(() => {
  const k = kw.value.trim().toLowerCase()
  return photos.value.filter((p) => {
    if (k && ![p.team_name, p.org_name, p.seat_code, p.photographer].some((s) => (s || '').toLowerCase().includes(k))) return false
    if (fStatus.value.length && !fStatus.value.includes(p.status)) return false
    if (fTag.value.length && !fTag.value.includes(p.tag)) return false
    if (fShooter.value.length && !fShooter.value.includes(p.photographer)) return false
    if (fAlbum.value.length && !fAlbum.value.includes(p.album_id || '')) return false
    if (fLink.value.length) {
      const ok = (fLink.value.includes('linked') && !!p.team_id) || (fLink.value.includes('unlinked') && !p.team_id) || (fLink.value.includes('primary') && p.is_primary)
      if (!ok) return false
    }
    return true
  })
})
const picked = ref<string[]>([])
watch(shownPhotos, (list) => { const ids = new Set(list.map((p) => p.id)); picked.value = picked.value.filter((id) => ids.has(id)) })
function togglePick(id: string) {
  const i = picked.value.indexOf(id)
  if (i >= 0) picked.value.splice(i, 1)
  else picked.value.push(id)
}
async function bulk(body: Record<string, unknown>, msg: string) {
  try {
    for (const id of picked.value) await api.put(base(`/media/photos/${encodeURIComponent(id)}`), body)
    toast.ok(msg.replace('{n}', String(picked.value.length)))
    picked.value = []
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '操作失败')
  }
}
const bulkAlbum = ref<string | null>(null)
async function bulkToAlbum() {
  if (!bulkAlbum.value) return
  await bulk({ album_id: bulkAlbum.value }, `已将 {n} 张加入“${albums.value.find((a) => a.id === bulkAlbum.value)?.name || ''}”`)
  bulkAlbum.value = null
}
const delConfirm = reactive({ open: false, ids: [] as string[] })
async function doDelete() {
  try {
    for (const id of delConfirm.ids) await api.del(base(`/media/photos/${encodeURIComponent(id)}`))
    toast.ok(`已删除 ${delConfirm.ids.length} 张照片`)
    delConfirm.open = false
    detail.open = false
    picked.value = []
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}

/* ---------- 照片详情 ---------- */
const detail = reactive({ open: false, id: '' })
const dPhoto = computed(() => photos.value.find((p) => p.id === detail.id))
async function updatePhoto(body: Record<string, unknown>, msg: string) {
  if (!dPhoto.value) return
  try {
    await api.put(base(`/media/photos/${encodeURIComponent(dPhoto.value.id)}`), body)
    toast.ok(msg)
    await refresh()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}

/* ---------- 相册 ---------- */
const alb = reactive({ open: false, id: '', name: '', isPublic: true, cover: '' })
function openAlbum(a?: Album) {
  Object.assign(alb, { open: true, id: a?.id || '', name: a?.name || '', isPublic: a ? a.is_public : true, cover: a?.cover_photo_id || '' })
}
async function saveAlbum(a?: Album, patch: Partial<{ is_public: boolean }> = {}) {
  const body = a ? { id: a.id, name: a.name, cover_photo_id: a.cover_photo_id, is_public: a.is_public, ...patch } : { id: alb.id || undefined, name: alb.name.trim(), cover_photo_id: alb.cover, is_public: alb.isPublic }
  if (!body.name) return toast.warn('请填写相册名称')
  try {
    await api.post(base('/media/albums'), body)
    toast.ok(a ? (patch.is_public ? '相册已公开' : '相册已设为不公开') : alb.id ? '相册已保存' : '相册已创建')
    alb.open = false
    await loadPhotos()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  }
}
const albumCoverOpts = computed(() => photos.value.filter((p) => p.album_id === alb.id).map((p) => ({ value: p.id, label: `${p.team_name || TAGS[p.tag] || '照片'} · ${fmtTime(p.created_at)}` })))
const albDel = reactive({ open: false, a: null as Album | null })
async function deleteAlbum() {
  if (!albDel.a) return
  try {
    await api.del(base(`/media/albums/${encodeURIComponent(albDel.a.id)}`))
    toast.ok('相册已删除，照片仍保留在“全部照片”中')
    albDel.open = false
    await loadPhotos()
  } catch (e: any) {
    toast.error(e?.message || '删除失败')
  }
}
function viewAlbum(a: Album) {
  fAlbum.value = [a.id]
  tab.value = 'all'
}

/* ---------- 竞赛档案 ---------- */
const SECTIONS: { k: string; label: string }[] = [
  { k: 'scoreboard', label: '终榜' }, { k: 'awards', label: '获奖名单' }, { k: 'problems', label: '题目与题面' },
  { k: 'stats', label: '统计（各题通过与提交数）' }, { k: 'photos', label: '获奖照片' }, { k: 'albums', label: '活动相册' },
  { k: 'report', label: '赛事报告' }, { k: 'verify', label: '证书核验入口' },
]
const arc = reactive({ slug: '', status: 'draft', updated_at: '', published_at: '', sections: {} as Record<string, boolean>, name_mode: 'masked', allow_takedown: true, report: '' })
const arcSaved = ref('')
const arcSnap = () => JSON.stringify({ slug: arc.slug, sections: arc.sections, name_mode: arc.name_mode, allow_takedown: arc.allow_takedown, report: arc.report })
const arcDirty = computed(() => !!arcSaved.value && arcSnap() !== arcSaved.value)
const takedowns = ref<Takedown[]>([])
const preview = ref<any>(null)
const arcSaving = ref(false)
const publishOpen = ref(false)
const NAME_MODES = [{ value: 'full', label: '全名' }, { value: 'masked', label: '姓 + 名末字' }, { value: 'hidden', label: '不显示' }]

async function loadArchive() {
  const [a, t] = await Promise.all([api.get<any>(base('/archive')), api.get<Takedown[]>(base('/archive/takedowns')).catch(() => [])])
  Object.assign(arc, {
    slug: a.slug || '', status: a.status || 'draft', updated_at: a.updated_at || '', published_at: a.published_at || '',
    sections: { ...(a.sections || {}) }, name_mode: a.privacy?.name_mode || 'masked',
    allow_takedown: a.privacy?.allow_takedown !== false, report: a.report_markdown || '',
  })
  arcSaved.value = arcSnap()
  takedowns.value = t || []
  loadPreview()
}
let pvTimer: ReturnType<typeof setTimeout> | undefined
function loadPreview() {
  clearTimeout(pvTimer)
  pvTimer = setTimeout(async () => {
    if (!cid.value) return
    try {
      const q = new URLSearchParams({ sections: JSON.stringify(arc.sections), name_mode: arc.name_mode })
      preview.value = await api.get<any>(`${base('/archive/preview')}?${q}`)
    } catch {
      /* 预览失败不影响编辑 */
    }
  }, 300)
}
watch(() => [JSON.stringify(arc.sections), arc.name_mode], loadPreview)
const previewData = computed(() => (preview.value && arc.sections.report ? { ...preview.value, report_markdown: arc.report } : preview.value))
const publicPhotoCount = computed(() => photos.value.filter((p) => p.is_primary && p.status === 'approved' && p.is_public).length)
const publicAlbumCount = computed(() => albums.value.filter((a) => a.is_public).length)
const sampleName = computed(() => teams.value.find((t) => t.members?.length)?.members[0] || '林知远')
function maskName(n: string, mode: string) {
  if (mode === 'hidden') return '（不显示）'
  if (mode === 'full') return n
  const r = [...n.trim()]
  return r.length <= 1 ? '*' : r.length === 2 ? r[0] + '*' : r[0] + '*' + r[r.length - 1]
}
const slugValid = computed(() => /^[A-Za-z0-9][A-Za-z0-9_-]{1,63}$/.test(arc.slug))
const publicUrl = computed(() => `${location.origin}/archive/${encodeURIComponent(arc.slug)}`)
const ARC_STATUS: Record<string, [string, string]> = { draft: ['草稿', 'tag-idle'], published: ['已发布', 'tag-ok'], offline: ['已下线', 'tag-warn'] }
function ago(s: string) {
  const d = new Date(s).getTime()
  if (!d) return ''
  const m = Math.round((Date.now() - d) / 60000)
  return m < 1 ? '刚刚' : m < 60 ? `${m} 分钟前` : m < 1440 ? `${Math.round(m / 60)} 小时前` : fmtTime(s)
}
async function saveArchive(status?: string) {
  if (!slugValid.value) return toast.warn('档案地址只能包含字母、数字、短横线和下划线，2–64 个字符')
  arcSaving.value = true
  const st = status || arc.status
  try {
    await api.put(base('/archive'), {
      slug: arc.slug.trim(), status: st, sections: arc.sections,
      privacy: { name_mode: arc.name_mode, public_photos_only: true, allow_takedown: arc.allow_takedown },
      report_markdown: arc.report,
    })
    toast.ok(st === 'published' ? (arc.status === 'published' ? '已保存，公开档案已更新' : '档案已发布') : st === 'offline' ? '档案已下线' : '草稿已保存')
    publishOpen.value = false
    offlineOpen.value = false
    await loadArchive()
  } catch (e: any) {
    toast.error(e?.message || '保存失败')
  } finally {
    arcSaving.value = false
  }
}
const offlineOpen = ref(false)
async function copyUrl() {
  try {
    await navigator.clipboard.writeText(publicUrl.value)
    toast.ok('已复制档案地址')
  } catch {
    toast.warn(publicUrl.value)
  }
}
async function resolveTakedown(t: Takedown, approve: boolean) {
  try {
    await api.post(base('/archive/takedowns'), { id: t.id, approve })
    toast.ok(approve ? '已撤下，公开档案立即生效' : '已驳回')
    await Promise.all([loadArchive(), loadPhotos()])
  } catch (e: any) {
    toast.error(e?.message || '处理失败')
  }
}
const pendingTd = computed(() => takedowns.value.filter((t) => t.status === 'pending').length)

function beforeUnload(e: BeforeUnloadEvent) {
  if (arcDirty.value) e.preventDefault()
}
window.addEventListener('beforeunload', beforeUnload)
onBeforeUnmount(() => { window.removeEventListener('beforeunload', beforeUnload); clearTimeout(pvTimer) })
onBeforeRouteLeave((to) => {
  if (to.path === route.path) return true
  return !arcDirty.value || window.confirm('竞赛档案设置尚未保存，确定离开吗？')
})
</script>

<template>
  <div class="page">
    <PageHeader title="影像中心" crumb="赛后">
      <template #actions>
        <button v-if="session.hasPerm('photo.upload')" type="button" class="btn" @click="openUpload()"><Upload :size="15" />上传照片</button>
        <RouterLink to="/console/ceremony" class="btn btn-primary"><Tv :size="15" />前往滚榜与颁奖</RouterLink>
      </template>
    </PageHeader>

    <div v-if="!cid" class="card card-body text-center text-ink-3">请先在顶部选择赛事</div>
    <div v-else class="card">
      <div class="tabs" role="tablist">
        <button type="button" role="tab" class="tab" :class="{ active: tab === 'award' }" :aria-selected="tab === 'award'" @click="tab = 'award'">获奖照片<span class="count">{{ awardData.totals.need }}</span></button>
        <button type="button" role="tab" class="tab" :class="{ active: tab === 'teams' }" :aria-selected="tab === 'teams'" @click="tab = 'teams'">按{{ terms.entry }}拍摄<span class="count">{{ teamCov.totals.shot }}/{{ teamCov.totals.total }}</span></button>
        <button type="button" role="tab" class="tab" :class="{ active: tab === 'all' }" :aria-selected="tab === 'all'" @click="tab = 'all'">全部照片<span class="count">{{ counts.photos }}</span></button>
        <button type="button" role="tab" class="tab" :class="{ active: tab === 'live' }" :aria-selected="tab === 'live'" @click="tab = 'live'">照片直播<span class="count">{{ counts.live || 0 }}</span></button>
        <button type="button" role="tab" class="tab" :class="{ active: tab === 'album' }" :aria-selected="tab === 'album'" @click="tab = 'album'">活动相册<span class="count">{{ counts.albums }}</span></button>
        <button v-if="canArchive" type="button" role="tab" class="tab" :class="{ active: tab === 'arch' }" :aria-selected="tab === 'arch'" @click="tab = 'arch'">竞赛档案<span v-if="counts.takedowns" class="count warn">{{ counts.takedowns }}</span></button>
      </div>
      <input ref="directCamInput" type="file" accept="image/*" capture="environment" class="hidden" aria-label="调用系统相机拍摄" @change="onDirectCameraPicked" />

      <!-- 获奖照片 -->
      <div v-if="tab === 'award'" class="card-body">
        <div class="card complete-bar">
          <div>
            <div class="font-medium">滚榜所需照片</div>
            <div class="text-xs text-ink-3">{{ awardData.published ? '按已发布的评奖结果生成' : '评奖尚未发布，按评奖草稿与当前完整成绩生成，随比赛实时更新' }}</div>
          </div>
          <span class="num text-[22px] font-semibold">{{ awardData.totals.done }}<span class="text-sm text-ink-3"> / {{ awardData.totals.need }}</span></span>
          <div class="progress grow" :class="{ warn: awardData.totals.missing || awardData.totals.pending }"><i :style="{ width: progressPct + '%' }" /></div>
          <span v-if="awardData.totals.missing || awardData.totals.pending" class="tag tag-warn">{{ awardData.totals.missing }} {{ isIndividual ? '人' : '队' }}缺失 · {{ awardData.totals.pending }} {{ isIndividual ? '人' : '队' }}待选主图</span>
          <span v-else-if="awardData.totals.need" class="tag tag-ok">已齐全</span>
          <button v-if="canReview" type="button" class="btn" :disabled="!missingTeams.length" @click="notify(missingTeams.map((t) => t.team_id), `获奖${terms.entry}缺少照片`)"><Send :size="15" />通知摄影</button>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-3">
          <Segmented v-if="poolOpts.length > 1" v-model="poolSel" :options="poolOpts" aria-label="奖项池" />
          <div class="grow" />
          <button type="button" class="filter-chip" :class="{ applied: onlyTodo }" @click="onlyTodo = !onlyTodo">只看待处理<X v-if="onlyTodo" :size="13" /></button>
          <span class="text-xs text-ink-3">卡片按滚榜 16:9 裁剪显示</span>
        </div>
        <div v-if="!shownGroups.length" class="py-16 text-center text-[13px] text-ink-3">
          {{ awardData.totals.need ? `没有待处理的${terms.entry}` : `还没有获奖${terms.entry}。完成评奖设置后，这里按奖项与排名列出需要的照片。` }}
          <RouterLink v-if="!awardData.totals.need" to="/console/awards">前往评奖</RouterLink>
        </div>
        <div v-for="g in shownGroups" :key="g.tier" class="award-group">
          <h3><span class="medal" :style="{ background: TIER_COLOR[g.tier] || 'var(--gray-400)' }" />{{ g.title }}<span class="text-[13px] font-normal text-ink-3">{{ g.teams.length }} {{ terms.short }}</span></h3>
          <div class="pgrid">
            <button v-for="t in g.teams" :key="t.team_id" type="button" class="pcard" @click="onAwardCard(t)">
              <div v-if="t.status === 'ok'" class="photo" :style="cropStyle(t.primary_url, t.crops['16:9'])">
                <span class="st"><span class="tag tag-ok">已选主图</span></span>
                <div class="ov"><span class="btn btn-sm">更换主图</span><span class="btn btn-sm">裁剪</span></div>
              </div>
              <div v-else-if="t.status === 'pending'" class="photo pending">
                <div class="text-center"><ImageIcon :size="22" /><div class="mt-1 text-xs">{{ t.candidates }} 张候选{{ t.pending ? `（${t.pending} 张待审核）` : '' }}</div></div>
                <span class="st"><span class="tag tag-warn">待选主图</span></span>
              </div>
              <div v-else class="photo missing">
                <div class="text-center"><Camera :size="22" /><div class="mt-1 text-xs">{{ t.requested ? '已通知摄影' : '缺失 · 点击通知摄影' }}</div></div>
              </div>
              <div class="meta">
                <div class="t"><span class="truncate">{{ t.rank ? `#${t.rank} ` : '' }}{{ t.name }}</span><span v-if="t.seat_code" class="mono text-xs text-ink-3">{{ t.seat_code }}</span></div>
                <div class="s truncate">{{ t.org || '—' }}</div>
              </div>
            </button>
          </div>
        </div>
      </div>

      <!-- 按队伍 / 选手拍摄进度 -->
      <div v-else-if="tab === 'teams'" class="card-body">
        <div class="card complete-bar mb-4">
          <div>
            <div class="font-medium">{{ terms.entries }}拍摄覆盖情况</div>
            <div class="text-xs text-ink-3">支持在手机（苹果 iOS / 安卓）或平板浏览器直接调用系统相机拍摄，自动归一化图片并绑定{{ terms.entry }}</div>
          </div>
          <span class="num text-[22px] font-semibold">{{ teamCov.totals.shot }}<span class="text-sm text-ink-3"> / {{ teamCov.totals.total }}</span></span>
          <div class="progress grow" :class="{ warn: teamCov.totals.unshot > 0 }"><i :style="{ width: tcPct + '%' }" /></div>
          <span v-if="teamCov.totals.unshot" class="tag tag-warn">待拍 {{ teamCov.totals.unshot }} {{ terms.short }}</span>
          <span v-else-if="teamCov.totals.total" class="tag tag-ok">全部已拍</span>
          <button v-if="canReview" type="button" class="btn" :disabled="!teamCov.totals.unshot" @click="notify(teamCov.teams.filter((t) => !t.has_photo).map((t) => t.team_id), `补齐未拍${terms.entry}照片`)">
            <Send :size="15" />催拍全部未拍
          </button>
        </div>

        <div class="mb-4 flex flex-wrap items-center gap-2.5">
          <Segmented
            v-model="tcState"
            :options="[
              { value: 'all', label: `全部（${teamCov.totals.total}）` },
              { value: 'unshot', label: `未拍（${teamCov.totals.unshot}）` },
              { value: 'shot', label: `已拍（${teamCov.totals.shot}）` },
            ]"
            aria-label="拍摄状态筛选"
          />
          <NSelect v-if="tcRoomOpts.length > 1" v-model:value="tcRoom" class="w-[160px]!" size="small" :options="tcRoomOpts" />
          <NInput v-model:value="tcKw" class="w-[260px]!" size="small" clearable :placeholder="`搜索${terms.entryName}、成员姓名、机位号、学校`">
            <template #prefix><Search :size="14" class="text-ink-4" /></template>
          </NInput>
          <span class="ml-auto text-xs text-ink-3">当前显示 {{ shownCoverage.length }} {{ terms.short }}</span>
        </div>

        <div v-if="!shownCoverage.length" class="py-16 text-center text-[13px] text-ink-3">没有符合筛选条件的{{ terms.entry }}</div>
        <div v-else class="pgrid">
          <div v-for="t in shownCoverage" :key="t.team_id" class="pcard cursor-default!">
            <div v-if="t.thumb_url" class="photo" :style="{ backgroundImage: `url(${t.thumb_url})` }" @click="openPick(t.team_id, `${t.name}${t.org ? ' · ' + t.org : ''}`)">
              <span class="st flex gap-1">
                <span class="tag tag-ok">已拍 {{ t.photo_count }} 张</span>
                <span v-if="t.live_count" class="tag tag-info">直播 {{ t.live_count }}</span>
              </span>
              <div class="ov"><span class="btn btn-sm">查看与选主图</span></div>
            </div>
            <div v-else class="photo missing" @click="session.hasPerm('photo.upload') && triggerTeamCamera(t)">
              <div class="text-center">
                <Camera :size="22" />
                <div class="mt-1 text-xs">{{ t.requested ? '已通知优先拍摄' : '未拍摄 · 点击调用相机' }}</div>
              </div>
            </div>
            <div class="meta">
              <div class="t">
                <span class="truncate">{{ t.rank ? `#${t.rank} ` : '' }}{{ t.name }}</span>
                <span v-if="t.seat_code" class="mono text-xs text-ink-3">{{ t.seat_code }}</span>
              </div>
              <div class="s truncate">{{ t.org || '—' }}<template v-if="t.room_name"> · {{ t.room_name }}</template></div>
              <div v-if="t.members.length" class="mt-0.5 truncate text-xs text-ink-4">{{ t.members.join(' · ') }}</div>
              <div class="mt-2.5 flex items-center gap-1.5 border-t border-[var(--gray-100)] pt-2">
                <button v-if="session.hasPerm('photo.upload')" type="button" class="btn btn-sm btn-primary flex-1 justify-center" :disabled="directCamUploading" @click="triggerTeamCamera(t)">
                  <Camera :size="13" />相机拍摄
                </button>
                <button v-if="session.hasPerm('photo.upload')" type="button" class="btn btn-sm" @click="openUpload(null, t.team_id)">上传</button>
                <button v-if="canReview && !t.has_photo && !t.requested" type="button" class="btn btn-text btn-sm" @click="notify([t.team_id], `请补拍 ${t.name}`)">催拍</button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 全部照片 -->
      <div v-else-if="tab === 'all'" class="card-body">
        <div v-if="session.hasPerm('photo.upload')" class="drop mb-4" :class="{ over: dragOver }" role="button" tabindex="0"
          @click="openUpload()" @keydown.enter="openUpload()" @dragover.prevent="dragOver = true" @dragleave="dragOver = false" @drop.prevent="onDrop($event, true)">
          <Upload :size="22" />
          <div class="mt-2">拖入照片上传，按文件名（机位号、{{ terms.entry }}编号或{{ terms.entryName }}）自动关联{{ terms.entry }}</div>
          <div class="text-xs text-ink-4">支持 JPG、PNG、WEBP，单张不超过 30 MB</div>
        </div>
        <div class="mb-4 flex flex-wrap items-center gap-2">
          <NInput class="w-[240px]!" v-model:value="kw" clearable :placeholder="`搜索${terms.entryName}、学校、机位、摄影师`">
            <template #prefix><Search :size="15" class="text-ink-4" /></template>
          </NInput>
          <NPopover v-for="f in filters" :key="f.name" trigger="click" placement="bottom-start">
            <template #trigger>
              <button type="button" class="filter-chip" :class="{ applied: f.model.value.length }">
                {{ chipLabel(f.name, f.model.value, f.opts) }}<X v-if="f.model.value.length" :size="13" @click.stop="f.model.value = []" /><ChevronDown v-else :size="13" />
              </button>
            </template>
            <NCheckboxGroup :value="f.model.value" @update:value="(v) => (f.model.value = v as string[])">
              <div class="flex max-h-[260px]! flex-col gap-2 overflow-y-auto py-1">
                <NCheckbox v-for="o in f.opts" :key="o.value" :value="o.value" :label="o.label" />
                <span v-if="!f.opts.length" class="text-xs text-ink-3">暂无选项</span>
              </div>
            </NCheckboxGroup>
          </NPopover>
          <span class="ml-auto text-[13px] text-ink-3">共 {{ shownPhotos.length }} 张 · 待审核 {{ shownPhotos.filter((p) => p.status === 'pending').length }}</span>
        </div>
        <div v-if="!shownPhotos.length" class="py-16 text-center text-[13px] text-ink-3">{{ photos.length ? '没有符合条件的照片' : '还没有照片。摄影组可在手机工作台“拍摄”页上传，也可以在这里批量上传。' }}</div>
        <div class="allgrid">
          <div v-for="p in shownPhotos" :key="p.id" class="thumb" :class="{ sel: picked.includes(p.id) }">
            <button type="button" class="photo" :style="{ backgroundImage: `url(${p.photo_url})` }" :aria-label="`查看照片 ${p.team_name || ''}`" @click="detail.id = p.id; detail.open = true" />
            <input v-if="canReview" type="checkbox" class="ck" :checked="picked.includes(p.id)" aria-label="选择" @change="togglePick(p.id)" />
            <span class="tg flex items-center gap-1">
              <span v-if="p.is_live" class="tag tag-info">直播</span>
              <span class="tag" :class="STATUS[p.status]?.[1]">{{ p.is_primary ? '主图' : STATUS[p.status]?.[0] || p.status }}</span>
            </span>
            <div class="cap"><span class="truncate">{{ p.team_name || (p.tag === 'activity' ? '活动照片' : `未关联${terms.entry}`) }}</span><span class="text-ink-4">{{ TAGS[p.tag] || p.tag }}</span></div>
          </div>
        </div>
      </div>

      <!-- 照片直播 -->
      <div v-else-if="tab === 'live'" class="card-body">
        <div class="card complete-bar mb-4">
          <Radio :size="20" class="text-brand-600" />
          <div class="grow">
            <div class="font-medium">照片直播控制台</div>
            <div class="text-xs text-ink-3">开启后，公众、参赛选手与领队可通过门户「照片直播」实时浏览已发布的现场高清画面（自动隐藏学号等内部信息）</div>
          </div>
          <label class="inline-flex items-center gap-2 text-sm font-medium">
            <span>{{ liveCfg.enabled ? '直播已开启' : '直播已关闭' }}</span>
            <NSwitch v-model:value="liveCfg.enabled" :disabled="!canReview || liveSaving" @update:value="() => savePhotoLiveConfig(liveCfg.enabled ? '照片直播已开启' : '照片直播已关闭')" />
          </label>
          <button type="button" class="btn" @click="copyLiveUrl"><Copy :size="14" />复制直播链接</button>
          <a :href="photoLiveUrl" target="_blank" rel="noopener" class="btn btn-primary"><ExternalLink :size="14" />打开照片直播页</a>
        </div>

        <div class="grid gap-4 lg:grid-cols-[380px_minmax(0,1fr)]">
          <div class="card">
            <div class="card-header"><h3>直播间设置</h3></div>
            <div class="card-body flex flex-col gap-3">
              <div class="field">
                <label>直播标题</label>
                <input v-model="liveCfg.title" class="input" :disabled="!canReview" placeholder="留空默认使用「赛事名称 · 照片直播」" />
              </div>
              <div class="field">
                <label>副标题 / 欢迎语</label>
                <input v-model="liveCfg.subtitle" class="input" :disabled="!canReview" placeholder="如：直击赛场精彩瞬间，实时更新" />
              </div>
              <label class="check"><input v-model="liveCfg.auto_publish_approved" type="checkbox" :disabled="!canReview" />照片审核「采用」后自动发布到照片直播</label>
              <label class="check"><input v-model="liveCfg.allow_download" type="checkbox" :disabled="!canReview" />允许访客下载高清原图</label>
              <label class="check"><input v-model="liveCfg.show_team_info" type="checkbox" :disabled="!canReview" />显示关联的{{ terms.entryName }}、学校与机位号</label>
              <div v-if="canReview" class="pt-2 flex flex-wrap gap-2">
                <button type="button" class="btn btn-primary" :disabled="liveSaving" @click="savePhotoLiveConfig()">保存直播设置</button>
                <button type="button" class="btn" @click="batchPublishLive([], true, true)">一键发布全部已采用照片</button>
              </div>
            </div>
          </div>

          <div class="card">
            <div class="card-header">
              <h3>正在直播的照片（{{ livePhotos.length }} 张）</h3>
              <span class="text-xs text-ink-3">可在「全部照片」勾选多张批量上墙或撤下</span>
            </div>
            <div class="card-body">
              <div v-if="!livePhotos.length" class="py-12 text-center text-[13px] text-ink-3">
                暂无直播上墙照片。点击左侧「一键发布全部已采用照片」或在「全部照片」勾选照片发布到直播。
              </div>
              <div v-else class="allgrid">
                <div v-for="p in livePhotos" :key="p.id" class="thumb">
                  <button type="button" class="photo" :style="{ backgroundImage: `url(${p.photo_url})` }" @click="detail.id = p.id; detail.open = true" />
                  <div class="cap items-center">
                    <span class="truncate">{{ p.team_name || TAGS[p.tag] || '现场照片' }}</span>
                    <button v-if="canReview" type="button" class="btn btn-text btn-sm text-danger shrink-0" @click="batchPublishLive([p.id], false)">撤下</button>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 活动相册 -->
      <div v-else-if="tab === 'album'" class="card-body">
        <div class="mb-4 flex items-center justify-between gap-3">
          <span class="text-[13px] text-ink-3">相册内照片从“全部照片”中批量加入；只有公开的相册会出现在竞赛档案中</span>
          <button v-if="canReview" type="button" class="btn" @click="openAlbum()"><Plus :size="15" />新建相册</button>
        </div>
        <div v-if="!albums.length" class="py-16 text-center text-[13px] text-ink-3">还没有相册</div>
        <div class="pgrid">
          <div v-for="a in albums" :key="a.id" class="pcard album">
            <button type="button" class="photo" :class="{ missing: !a.cover_url }" :style="a.cover_url ? { backgroundImage: `url(${a.cover_url})` } : {}" :aria-label="`查看相册 ${a.name}`" @click="viewAlbum(a)">
              <ImageIcon v-if="!a.cover_url" :size="22" />
            </button>
            <div class="meta">
              <div class="t">
                <span class="truncate">{{ a.name }}</span>
                <NSwitch v-if="canReview" size="small" :value="a.is_public" :aria-label="`${a.name} 公开`" @update:value="(v) => saveAlbum(a, { is_public: v })" />
              </div>
              <div class="s flex items-center justify-between">
                <span>{{ a.photo_count }} 张 · {{ a.is_public ? '公开' : '不公开' }}</span>
                <span v-if="canReview" class="flex gap-1">
                  <button type="button" class="btn btn-text btn-sm" @click="openAlbum(a)">编辑</button>
                  <button type="button" class="btn btn-text btn-sm text-danger" @click="albDel.a = a; albDel.open = true">删除</button>
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 竞赛档案 -->
      <div v-else-if="tab === 'arch'" class="card-body">
        <div class="alert alert-info mb-4">
          <Info :size="16" />
          <div>竞赛档案是本赛事的长期公开记录，发布后任何人都可以访问。当前状态：<b>{{ ARC_STATUS[arc.status]?.[0] || arc.status }}</b><template v-if="arc.updated_at">，上次保存 {{ ago(arc.updated_at) }}</template>。</div>
        </div>
        <div class="arch">
          <div class="flex flex-col gap-4">
            <div class="card">
              <div class="card-header"><h3>基本设置</h3></div>
              <div class="card-body">
                <div class="form-row">
                  <div class="label">档案地址</div>
                  <div>
                    <div class="input-group">
                      <span class="addon">/archive/</span>
                      <input v-model="arc.slug" class="input" :class="{ invalid: !slugValid }" aria-label="档案地址" />
                      <button type="button" class="addon btn-addon" :disabled="arc.status !== 'published'" :title="arc.status !== 'published' ? '发布后可复制' : ''" @click="copyUrl"><Copy :size="13" />复制</button>
                    </div>
                    <div v-if="!slugValid" class="hint text-danger">只能包含字母、数字、短横线和下划线，2–64 个字符</div>
                  </div>
                </div>
                <div class="form-row">
                  <div class="label">状态</div>
                  <div class="flex items-center gap-2">
                    <span class="tag" :class="ARC_STATUS[arc.status]?.[1]">{{ ARC_STATUS[arc.status]?.[0] }}</span>
                    <a v-if="arc.status === 'published'" :href="`/archive/${encodeURIComponent(arc.slug)}`" target="_blank" rel="noopener" class="btn btn-text btn-sm"><ExternalLink :size="13" />打开公开页</a>
                    <span class="text-xs text-ink-3">发布后可随时下线</span>
                  </div>
                </div>
              </div>
            </div>
            <div class="card">
              <div class="card-header"><h3>公开内容</h3></div>
              <div class="card-body flex flex-col gap-2.5">
                <label class="check"><input type="checkbox" checked disabled />赛事信息<span class="subtle">必选</span></label>
                <label v-for="s in SECTIONS" :key="s.k" class="check">
                  <input v-model="arc.sections[s.k]" type="checkbox" />{{ s.label }}
                  <span v-if="s.k === 'photos'" class="subtle">仅已采用、设为主图且标记公开的 {{ publicPhotoCount }} 张</span>
                  <span v-else-if="s.k === 'albums'" class="subtle">{{ publicAlbumCount }} 个公开相册</span>
                  <span v-else-if="s.k === 'scoreboard'" class="subtle">完整（解封后）榜单</span>
                </label>
                <div v-if="arc.sections.report" class="field mt-1">
                  <label>赛事报告</label>
                  <textarea v-model="arc.report" class="textarea" rows="5" placeholder="赛事概况、致谢等，按纯文本显示" />
                </div>
              </div>
            </div>
            <div class="card">
              <div class="card-header"><h3>隐私</h3></div>
              <div class="card-body">
                <div class="form-row"><div class="label">学号</div><div class="flex items-center gap-2"><span class="tag tag-idle"><Lock :size="12" />不公开</span><span class="text-xs text-ink-3">固定设置</span></div></div>
                <div class="form-row">
                  <div class="label">选手姓名</div>
                  <div>
                    <Segmented v-model="arc.name_mode" :options="NAME_MODES" aria-label="选手姓名显示方式" />
                    <div class="mt-2 text-xs text-ink-3">示例：{{ maskName(sampleName, arc.name_mode) }}</div>
                  </div>
                </div>
                <div class="form-row">
                  <div class="label">撤图申请</div>
                  <div class="flex items-center gap-2"><NSwitch v-model:value="arc.allow_takedown" aria-label="允许撤图申请" /><span class="text-xs text-ink-3">档案页提供“申请撤图”入口</span></div>
                </div>
              </div>
            </div>
            <div class="card">
              <div class="card-header"><h3>撤图申请</h3><span v-if="pendingTd" class="tag tag-warn">{{ pendingTd }} 条待处理</span></div>
              <table class="table">
                <thead><tr><th>照片</th><th>申请人</th><th>理由</th><th>时间</th><th class="cell-actions">操作</th></tr></thead>
                <tbody>
                  <tr v-for="t in takedowns" :key="t.id">
                    <td><div class="td-thumb" :style="t.photo_url ? { backgroundImage: `url(${t.photo_url})` } : {}" /></td>
                    <td>{{ t.requester || '匿名' }}<div v-if="t.contact" class="secondary-text">{{ t.contact }}</div></td>
                    <td>{{ t.reason }}</td>
                    <td class="text-ink-3">{{ fmtTime(t.created_at) }}</td>
                    <td class="cell-actions">
                      <template v-if="t.status === 'pending'">
                        <button type="button" class="btn btn-sm" @click="resolveTakedown(t, false)">驳回</button>
                        <button type="button" class="btn btn-sm btn-primary" @click="resolveTakedown(t, true)">同意撤下</button>
                      </template>
                      <span v-else class="tag" :class="t.status === 'approved' ? 'tag-ok' : 'tag-idle'">{{ t.status === 'approved' ? '已撤下' : '已驳回' }}</span>
                    </td>
                  </tr>
                  <tr v-if="!takedowns.length"><td colspan="5" class="py-6 text-center text-[13px] text-ink-3">暂无撤图申请</td></tr>
                </tbody>
              </table>
            </div>
            <div class="flex justify-end gap-2">
              <button v-if="arc.status === 'published'" type="button" class="btn" @click="offlineOpen = true">下线</button>
              <button v-if="arc.status !== 'published'" type="button" class="btn" :disabled="arcSaving" @click="saveArchive(arc.status === 'offline' ? 'offline' : 'draft')">保存草稿</button>
              <button v-if="arc.status === 'published'" type="button" class="btn btn-primary" :disabled="arcSaving || !arcDirty" @click="saveArchive('published')">保存并更新公开页</button>
              <button v-else type="button" class="btn btn-primary" :disabled="arcSaving" @click="publishOpen = true"><Globe :size="15" />发布档案</button>
            </div>
          </div>

          <div class="browser">
            <div class="bar"><i class="d" /><i class="d" /><i class="d" /><span class="url">/archive/{{ arc.slug }}</span></div>
            <div class="ap">
              <ArchiveView v-if="previewData" :data="previewData" compact />
              <div v-else class="py-10 text-center text-ink-3">加载预览…</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <BulkBar v-if="tab === 'all'" :count="picked.length" unit="张" @clear="picked = []">
      <button type="button" class="btn btn-sm btn-primary" @click="bulk({ status: 'approved' }, '已采用 {n} 张')">采用</button>
      <button type="button" class="btn btn-sm" @click="batchPublishLive([...picked], true)"><Radio :size="13" />发布到照片直播</button>
      <button type="button" class="btn btn-sm" @click="batchPublishLive([...picked], false)">从直播撤下</button>
      <button type="button" class="btn btn-sm" @click="bulk({ is_public: true }, '已将 {n} 张标记公开')">标记公开</button>
      <button type="button" class="btn btn-sm" @click="bulk({ is_public: false }, '已将 {n} 张设为不公开')">不公开</button>
      <NPopover trigger="click" placement="top">
        <template #trigger><button type="button" class="btn btn-sm">加入相册</button></template>
        <div class="flex w-[240px]! flex-col gap-2">
          <NSelect v-model:value="bulkAlbum" :options="albumOpts" placeholder="选择相册" size="small" />
          <button type="button" class="btn btn-sm btn-primary" :disabled="!bulkAlbum" @click="bulkToAlbum">加入</button>
          <span v-if="!albums.length" class="text-xs text-ink-3">请先在“活动相册”中新建相册</span>
        </div>
      </NPopover>
      <button type="button" class="btn btn-sm" @click="openReject([...picked])">退回重拍</button>
      <button type="button" class="btn btn-sm text-danger" @click="delConfirm.ids = [...picked]; delConfirm.open = true"><Trash2 :size="13" />删除</button>
    </BulkBar>

    <!-- 选图与裁剪 -->
    <NModal v-model:show="pick.open">
      <div class="modal-box xl">
        <div class="modal-head"><div><h3>{{ pick.title }}</h3><p>选择主图并调整三种比例的裁剪，用于滚榜、颁奖卡片和头像</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="pick.open = false"><X :size="16" /></button></div>
        <div class="modal-body">
          <div class="pick">
            <div>
              <div class="mb-2 flex items-center justify-between"><b>候选照片（{{ cands.length }}）</b><span class="text-xs text-ink-3">点击选择</span></div>
              <div class="cands">
                <button v-for="c in cands" :key="c.id" type="button" class="cand" :class="{ sel: c.id === pick.selId }" @click="selectCand(c)">
                  <div class="photo" :style="{ backgroundImage: `url(${c.photo_url})` }"><span v-if="c.is_primary" class="st tag tag-ok">当前主图</span><span v-else-if="c.status === 'pending'" class="st tag tag-warn">待审核</span></div>
                  <div class="cap">{{ c.photographer || '—' }} · {{ fmtTime(c.created_at) }} · {{ TAGS[c.tag] || c.tag }}</div>
                </button>
              </div>
              <div v-if="!cands.length" class="py-10 text-center text-[13px] text-ink-3">该{{ terms.entry }}没有可用照片</div>
            </div>
            <div v-if="selPhoto" class="crops">
              <div v-for="x in RATIOS" :key="x.r">
                <div class="crop-label"><span>{{ x.label }}</span><span class="text-ink-3">{{ x.hint }}</span></div>
                <div class="crop" :style="{ aspectRatio: String(pick.aspect), backgroundImage: `url(${selPhoto.photo_url})` }">
                  <div v-if="pick.crops[x.r]" class="frame" tabindex="0" :aria-label="`${x.label} 裁剪框，方向键微调`"
                    :style="{ left: pick.crops[x.r].x * 100 + '%', top: pick.crops[x.r].y * 100 + '%', width: pick.crops[x.r].w * 100 + '%', height: pick.crops[x.r].h * 100 + '%' }"
                    @pointerdown="startDrag($event, x.r)" @keydown="nudge($event, x.r)" />
                </div>
                <div class="mt-1 flex items-center gap-2 text-xs text-ink-3">缩放<input type="range" min="40" max="100" :value="scaleOf(x.r, x.v)" class="grow" :aria-label="`${x.label} 缩放`" @input="setScale(x.r, x.v, Number(($event.target as HTMLInputElement).value) / 100)" /></div>
              </div>
              <div class="text-xs text-ink-3">拖动白框调整裁剪范围，选中后可用方向键微调</div>
            </div>
          </div>
        </div>
        <div class="modal-foot">
          <button v-if="canReview" type="button" class="btn btn-danger-ghost" :disabled="!selPhoto" @click="openReject([pick.selId])">退回重拍</button>
          <div class="right">
            <label class="check mr-2"><input v-model="pick.isPublic" type="checkbox" />允许在竞赛档案中公开</label>
            <button type="button" class="btn" @click="pick.open = false">取消</button>
            <button v-if="canReview" type="button" class="btn btn-primary" :disabled="!selPhoto || pick.saving" @click="savePick">{{ selPhoto?.is_primary ? '保存裁剪' : '设为主图' }}</button>
          </div>
        </div>
      </div>
    </NModal>

    <!-- 退回重拍 -->
    <NModal v-model:show="rej.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>退回重拍{{ rej.ids.length > 1 ? ` ${rej.ids.length} 张` : '' }}？</h3><p>该{{ terms.entry }}会在摄影组手机端拍摄清单中置顶，并显示退回原因</p></div></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label>原因</label><Segmented v-model="rej.reason" :options="rejectReasonOpts" aria-label="退回原因" /></div>
          <div class="field"><label :class="{ req: rej.reason === '其他' }">补充说明</label><textarea v-model="rej.note" class="textarea" rows="3" placeholder="例如：请拍三人正面，背景避开显示器" /></div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="rej.open = false">取消</button><button type="button" class="btn btn-primary" @click="doReject">退回</button></div></div>
      </div>
    </NModal>

    <!-- 上传 -->
    <NModal v-model:show="up.open">
      <div class="modal-box">
        <div class="modal-head"><div><h3>上传照片</h3><p>按文件名自动关联{{ terms.entry }}：文件名为机位号、{{ terms.entry }}编号或{{ terms.entryName }}（可带“_1”等序号后缀）</p></div><button type="button" class="icon-btn" aria-label="关闭" @click="up.open = false"><X :size="16" /></button></div>
        <div class="modal-body flex flex-col gap-4">
          <div class="drop" :class="{ over: dragOver }" role="button" tabindex="0" @click="fileInput?.click()" @keydown.enter="fileInput?.click()"
            @dragover.prevent="dragOver = true" @dragleave="dragOver = false" @drop.prevent="onDrop($event, false)">
            <Upload :size="22" />
            <div class="mt-2">{{ up.files.length ? `已选 ${up.files.length} 张，可继续添加` : '拖入照片或点击选择' }}</div>
            <div class="text-xs text-ink-4">JPG、PNG、WEBP，单张不超过 30 MB</div>
            <input ref="fileInput" type="file" multiple accept="image/jpeg,image/png,image/webp" class="hidden" @change="addFiles(($event.target as HTMLInputElement).files); ($event.target as HTMLInputElement).value = ''" />
          </div>
          <div v-if="up.files.length" class="file-list">
            <div v-for="(f, i) in up.files" :key="f.name + i" class="file-row"><span class="truncate">{{ f.name }}</span><span class="text-ink-4">{{ (f.size / 1024 / 1024).toFixed(1) }} MB</span><button type="button" class="icon-btn" aria-label="移除" @click="up.files.splice(i, 1)"><X :size="13" /></button></div>
          </div>
          <div class="field"><label>标签</label><Segmented v-model="up.tag" :options="TAG_OPTS" aria-label="标签" /></div>
          <div v-if="up.tag !== 'activity'" class="field">
            <label>全部关联到{{ terms.entry }}<span class="text-ink-4">（可选，不选则按文件名匹配）</span></label>
            <NSelect v-model:value="up.teamId" :options="teamOpts" filterable clearable placeholder="按文件名自动匹配" />
          </div>
          <div v-if="up.result" class="result">
            <div class="mb-1 font-medium">上传 {{ up.result.uploaded }} 张，关联{{ terms.entry }} {{ up.result.matched }} 张</div>
            <div v-for="r in up.result.results" :key="r.filename" class="file-row">
              <span class="truncate">{{ r.filename }}</span>
              <span v-if="r.error" class="text-danger">{{ r.error }}</span>
              <span v-else-if="r.team_name" class="text-ok">{{ r.team_name }}<span class="text-ink-4">（{{ r.matched_by }}）</span></span>
              <span v-else class="text-ink-3">未关联，可在“全部照片”中指定</span>
            </div>
          </div>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="up.open = false">{{ up.result ? '完成' : '取消' }}</button><button type="button" class="btn btn-primary" :disabled="!up.files.length || up.busy" @click="doUpload">{{ up.busy ? '上传中…' : '上传' }}</button></div></div>
      </div>
    </NModal>

    <!-- 照片详情 -->
    <NModal v-model:show="detail.open">
      <div v-if="dPhoto" class="modal-box lg">
        <div class="modal-head"><div><h3>{{ dPhoto.team_name || `未关联${terms.entry}` }}</h3><p>{{ dPhoto.photographer || '—' }} · {{ fmtTime(dPhoto.created_at) }} · {{ TAGS[dPhoto.tag] || dPhoto.tag }}<template v-if="dPhoto.reject_reason"> · 退回原因：{{ dPhoto.reject_reason }}</template></p></div><button type="button" class="icon-btn" aria-label="关闭" @click="detail.open = false"><X :size="16" /></button></div>
        <div class="modal-body detail">
          <img :src="dPhoto.photo_url" alt="" class="big" />
          <div class="flex flex-col gap-3">
            <div class="field"><label>状态</label><div><span class="tag" :class="STATUS[dPhoto.status]?.[1]">{{ STATUS[dPhoto.status]?.[0] }}</span><span v-if="dPhoto.is_primary" class="tag tag-ok ml-1">主图</span></div></div>
            <div class="field"><label>关联{{ terms.entry }}</label><NSelect :value="dPhoto.team_id || null" :options="teamOpts" filterable clearable :disabled="!canReview" placeholder="未关联" @update:value="(v) => updatePhoto({ team_id: v || '' }, v ? `已关联${terms.entry}` : '已取消关联')" /></div>
            <div class="field"><label>标签</label><Segmented :model-value="dPhoto.tag" :options="TAG_OPTS" aria-label="标签" @update:model-value="(v) => canReview && updatePhoto({ tag: v }, '标签已更新')" /></div>
            <div class="field"><label>相册</label><NSelect :value="dPhoto.album_id || null" :options="albumOpts" clearable :disabled="!canReview" placeholder="未加入相册" @update:value="(v) => updatePhoto({ album_id: v || '' }, v ? '已加入相册' : '已移出相册')" /></div>
            <label class="check"><input type="checkbox" :checked="dPhoto.is_public" :disabled="!canReview" @change="updatePhoto({ is_public: !dPhoto.is_public }, dPhoto.is_public ? '已设为不公开' : '已标记公开')" />允许在竞赛档案中公开</label>
            <label class="check"><input type="checkbox" :checked="!!dPhoto.is_live" :disabled="!canReview" @change="updatePhoto({ is_live: !dPhoto.is_live }, dPhoto.is_live ? '已从照片直播撤下' : '已发布到照片直播')" />发布到照片直播墙</label>
          </div>
        </div>
        <div v-if="canReview" class="modal-foot">
          <button type="button" class="btn btn-danger-ghost" @click="delConfirm.ids = [dPhoto.id]; delConfirm.open = true"><Trash2 :size="14" />删除</button>
          <div class="right">
            <button v-if="dPhoto.status !== 'rejected'" type="button" class="btn" @click="openReject([dPhoto.id])">退回重拍</button>
            <button v-if="dPhoto.status !== 'approved'" type="button" class="btn" @click="updatePhoto({ status: 'approved' }, '已采用')">采用</button>
            <button v-if="!dPhoto.is_primary && dPhoto.team_id" type="button" class="btn btn-primary" @click="detail.open = false; openPick(dPhoto.team_id, dPhoto.team_name); selectCand(dPhoto)">设为主图并裁剪</button>
          </div>
        </div>
      </div>
    </NModal>

    <!-- 删除确认 -->
    <NModal v-model:show="delConfirm.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>删除 {{ delConfirm.ids.length }} 张照片？</h3><p>照片文件会从服务器删除，无法恢复。若包含主图，对应{{ terms.entry }}将没有主图。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="delConfirm.open = false">取消</button><button type="button" class="btn btn-danger" @click="doDelete">删除</button></div></div>
      </div>
    </NModal>

    <!-- 相册编辑 -->
    <NModal v-model:show="alb.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>{{ alb.id ? '编辑相册' : '新建相册' }}</h3></div></div>
        <div class="modal-body flex flex-col gap-3">
          <div class="field"><label class="req">名称</label><input v-model="alb.name" class="input" placeholder="例如：颁奖典礼" /></div>
          <div v-if="alb.id" class="field"><label>封面</label><NSelect v-model:value="alb.cover" :options="albumCoverOpts" clearable placeholder="默认用第一张" /></div>
          <label class="check"><input v-model="alb.isPublic" type="checkbox" />公开（出现在竞赛档案中）</label>
        </div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="alb.open = false">取消</button><button type="button" class="btn btn-primary" @click="saveAlbum()">保存</button></div></div>
      </div>
    </NModal>
    <NModal v-model:show="albDel.open">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>删除相册“{{ albDel.a?.name }}”？</h3><p>相册内的 {{ albDel.a?.photo_count }} 张照片不会删除，仍保留在“全部照片”中。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="albDel.open = false">取消</button><button type="button" class="btn btn-danger" @click="deleteAlbum">删除相册</button></div></div>
      </div>
    </NModal>

    <!-- 发布 / 下线 -->
    <NModal v-model:show="publishOpen">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>发布竞赛档案？</h3><p>发布后任何人都可以通过 /archive/{{ arc.slug }} 访问。选手姓名按“{{ NAME_MODES.find((m) => m.value === arc.name_mode)?.label }}”显示，学号不公开。可以随时下线。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="publishOpen = false">取消</button><button type="button" class="btn btn-primary" :disabled="arcSaving" @click="saveArchive('published')">发布档案</button></div></div>
      </div>
    </NModal>
    <NModal v-model:show="offlineOpen">
      <div class="modal-box sm">
        <div class="modal-head"><div><h3>下线竞赛档案？</h3><p>下线后 /archive/{{ arc.slug }} 将无法访问，设置保留，可以重新发布。</p></div></div>
        <div class="modal-foot"><div class="right"><button type="button" class="btn" @click="offlineOpen = false">取消</button><button type="button" class="btn btn-danger" :disabled="arcSaving" @click="saveArchive('offline')">下线</button></div></div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.tabs { display: flex; gap: 4px; padding: 0 16px; border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab { border: 0; background: transparent; padding: 12px 10px; font-size: 14px; color: var(--text-2); cursor: pointer; border-bottom: 2px solid transparent; margin-bottom: -1px; white-space: nowrap; }
.tab:hover { color: var(--text-1); }
.tab.active { color: var(--brand-600); border-bottom-color: var(--brand-500); font-weight: 500; }
.tab .count { font-family: var(--font-num); font-size: 12px; color: var(--text-3); margin-left: 4px; }
.tab .count.warn { color: var(--warn); }
.complete-bar { display: flex; align-items: center; gap: 16px; padding: 16px 20px; flex-wrap: wrap; }
.complete-bar .progress { height: 8px; min-width: 120px; }
.award-group { margin-top: 20px; }
.award-group h3 { margin: 0 0 10px; font-size: 15px; font-weight: 600; display: flex; align-items: center; gap: 8px; }
.medal { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
.pgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
.pcard { background: var(--bg-surface); border: 1px solid var(--border); border-radius: var(--radius-lg); overflow: hidden; cursor: pointer; transition: box-shadow 0.15s; padding: 0; text-align: left; font: inherit; color: inherit; }
.pcard:hover { box-shadow: var(--shadow-md); }
.photo { aspect-ratio: 16 / 9; position: relative; overflow: hidden; background-color: var(--gray-100); background-size: cover; background-position: center; display: block; width: 100%; border: 0; padding: 0; cursor: pointer; }
.photo .ov { position: absolute; inset: 0; background: rgba(16, 24, 40, 0.55); display: none; align-items: center; justify-content: center; gap: 8px; }
.pcard:hover .photo .ov { display: flex; }
.photo .st { position: absolute; left: 8px; top: 8px; }
.photo.missing, .photo.pending { display: grid; place-items: center; color: var(--text-4); }
.photo.missing { background: repeating-linear-gradient(135deg, var(--gray-100) 0 8px, var(--gray-50) 8px 16px); }
.photo.pending { background: var(--gray-50); color: var(--text-3); }
.pcard .meta { padding: 10px 12px; }
.pcard .meta .t { font-weight: 500; display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.pcard .meta .s { font-size: 12px; color: var(--text-3); }
.album .photo { aspect-ratio: 3 / 2; }
.drop { border: 1.5px dashed var(--border-strong); border-radius: var(--radius-lg); padding: 18px; text-align: center; color: var(--text-3); background: var(--gray-25); cursor: pointer; display: flex; flex-direction: column; align-items: center; }
.drop.over { border-color: var(--brand-500); background: var(--bg-selected); }
.allgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 10px; }
.thumb { position: relative; border-radius: 8px; overflow: hidden; border: 1px solid var(--border); }
.thumb .photo { aspect-ratio: 4 / 3; }
.thumb .ck { position: absolute; left: 6px; top: 6px; width: 16px; height: 16px; }
.thumb .tg { position: absolute; right: 6px; top: 6px; }
.thumb .cap { display: flex; justify-content: space-between; gap: 6px; padding: 5px 8px; font-size: 12px; }
.thumb.sel { outline: 2px solid var(--brand-500); outline-offset: 1px; }
.arch { display: grid; grid-template-columns: minmax(0, 1fr) 460px; gap: 16px; align-items: start; }
@media (max-width: 1200px) { .arch { grid-template-columns: 1fr; } }
.browser { border: 1px solid var(--border); border-radius: 10px; overflow: hidden; background: var(--bg-surface); box-shadow: var(--shadow-md); position: sticky; top: 16px; }
.browser .bar { height: 32px; background: var(--gray-100); display: flex; align-items: center; gap: 6px; padding: 0 10px; font-size: 12px; color: var(--text-3); }
.browser .bar i.d { width: 9px; height: 9px; border-radius: 50%; background: var(--gray-300); display: inline-block; }
.browser .url { flex: 1; margin-left: 8px; background: var(--bg-surface); border-radius: 6px; padding: 3px 10px; font-family: var(--font-mono); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ap { padding: 18px; max-height: calc(100vh - 140px); overflow-y: auto; }
.form-row { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 16px; padding: 12px 0; border-bottom: 1px solid var(--border); }
.form-row:last-child { border-bottom: 0; }
.form-row .label { font-size: 14px; font-weight: 500; padding-top: 6px; }
.input-group { display: flex; }
.input-group .addon { display: inline-flex; align-items: center; gap: 4px; padding: 0 10px; border: 1px solid var(--border); background: var(--gray-50); color: var(--text-3); font-size: 13px; white-space: nowrap; }
.input-group .addon:first-child { border-right: 0; border-radius: 8px 0 0 8px; }
.input-group .input { border-radius: 0; flex: 1; min-width: 0; }
.input-group .btn-addon { border-left: 0; border-radius: 0 8px 8px 0; cursor: pointer; }
.input-group .btn-addon:disabled { cursor: not-allowed; opacity: 0.6; }
.input.invalid { border-color: var(--danger); }
.check { display: inline-flex; align-items: center; gap: 8px; font-size: 14px; cursor: pointer; }
.subtle { font-size: 12px; color: var(--text-4); }
.hint { font-size: 12px; margin-top: 4px; }
.alert { display: flex; align-items: flex-start; gap: 8px; }
.td-thumb { width: 64px; aspect-ratio: 16 / 9; border-radius: 4px; background: var(--gray-100) center / cover; }
.modal-box.xl { width: min(1080px, 94vw); }
.pick { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 20px; }
.cands { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.cand { border-radius: 8px; overflow: hidden; border: 2px solid transparent; cursor: pointer; padding: 0; background: none; text-align: left; font: inherit; }
.cand.sel { border-color: var(--brand-500); }
.cand .photo { aspect-ratio: 4 / 3; }
.cand .cap { font-size: 11px; color: var(--text-3); padding: 4px 2px; }
.crops { display: flex; flex-direction: column; gap: 12px; }
.crop { position: relative; border-radius: 8px; overflow: hidden; background-size: 100% 100%; touch-action: none; }
.crop .frame { position: absolute; border: 2px solid #fff; box-shadow: 0 0 0 999px rgba(0, 0, 0, 0.45); cursor: move; }
.crop .frame:focus-visible { outline: 2px solid var(--brand-500); }
.crop-label { font-size: 12px; color: var(--text-2); margin-bottom: 4px; display: flex; justify-content: space-between; }
.file-list, .result { max-height: 200px; overflow-y: auto; border: 1px solid var(--border); border-radius: 8px; padding: 6px 10px; }
.file-row { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; gap: 10px; align-items: center; font-size: 12.5px; padding: 3px 0; }
.result .file-row { grid-template-columns: minmax(0, 1fr) auto; }
.detail { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 20px; }
.detail .big { width: 100%; max-height: 60vh; object-fit: contain; border-radius: 8px; background: var(--gray-100); }
.field { display: flex; flex-direction: column; gap: 6px; }
.field > label { font-size: 13px; font-weight: 500; }
.text-ok { color: var(--ok); }
</style>
