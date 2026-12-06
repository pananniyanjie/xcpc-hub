<script setup lang="ts">
/**
 * 下发指令三步向导（原型 console-devices.html #cmd-modal）
 * 选指令 → 配置参数 → 确认下发；不适用于所选设备的指令置灰并说明原因；高危指令需输入“确认”。
 */
import { computed, ref, watch } from 'vue'
import { NModal, NInput, NSelect, NSwitch, NButton } from 'naive-ui'
import {
  MessageSquare, Lock, Unlock, Camera, RefreshCw, Globe, RotateCcw, Power, MonitorPlay, Unlink, Check, ChevronLeft, AlertTriangle, Package, ShieldCheck,
} from 'lucide-vue-next'
import type { Component } from 'vue'
import { api } from '@/app/api/client'
import { DEVICE_TYPE_LABELS, SCREEN_SCENE_LABELS } from '@/app/i18n/enums'
import { useToast } from '@/app/ui/toast'
import { useSessionStore } from '@/app/stores/session'
import Segmented from '@/components/ui/Segmented.vue'
import DurationInput from './DurationInput.vue'
import TagInput from './TagInput.vue'

export interface CommandTargetDevice {
  id: string
  seat_id?: string
  name?: string
  device_type?: string
  online?: boolean
  room_name?: string
  /** 机房 ID：“切换网络策略”按机房生效时需要 */
  room_id?: string
}

interface ActionSpec {
  code: string
  label: string
  group: string
  desc: string
  icon: Component
  /** 客户端确实实现了该指令的设备类型；为空表示目前没有客户端支持 */
  supportedTypes: string[]
  /** 需要的权限（与服务端 authorizeDeviceCommand 一致） */
  perm: string[]
  highRisk?: boolean
  params?: boolean
}

// 支持矩阵按各客户端的实际实现填写：考试机见 exam-client main.ts handleControlCommand，
// 打印机与大屏目前不处理这些运维指令；没有客户端实现的指令置灰并说明原因，避免“下发成功、回执全失败”。
// 考试机只有在动作真正完成后才回报成功（截图上传完成、系统接受关机指令等），失败会带原因。
const BASIC = ['device.command.basic']
const DANGER = ['device.command.danger']
const ACTIONS: ActionSpec[] = [
  { code: 'LOCK_SCREEN', label: '锁屏', group: '屏幕与会话', desc: '遮挡屏幕，暂停操作', icon: Lock, supportedTypes: ['exam'], perm: BASIC, params: true },
  { code: 'UNLOCK_SCREEN', label: '解除锁屏', group: '屏幕与会话', desc: '恢复选手操作', icon: Unlock, supportedTypes: ['exam'], perm: BASIC },
  { code: 'SEND_MESSAGE', label: '发送消息', group: '屏幕与会话', desc: '在考试机上显示通知', icon: MessageSquare, supportedTypes: ['exam'], perm: BASIC, params: true },
  { code: 'SCREENSHOT', label: '截取屏幕', group: '屏幕与会话', desc: '保存当前画面作为记录', icon: Camera, supportedTypes: ['exam'], perm: BASIC },
  { code: 'RESTART_CLIENT', label: '重启客户端', group: '客户端', desc: '约 10 秒，答题状态保留', icon: RotateCcw, supportedTypes: ['exam'], perm: BASIC },
  { code: 'REFRESH_CONFIG', label: '刷新配置', group: '客户端', desc: '重新拉取赛事配置', icon: RefreshCw, supportedTypes: ['exam'], perm: BASIC },
  { code: 'FORCE_UPDATE', label: '强制更新', group: '客户端', desc: '重启并更新到“客户端分发”中的最新版本', icon: Package, supportedTypes: ['exam'], perm: BASIC },
  { code: 'UNBIND_AND_LOCK', label: '解绑机位', group: '客户端', desc: '解除机位绑定并锁定', icon: Unlink, supportedTypes: ['exam'], perm: DANGER, highRisk: true },
  { code: 'REBOOT_OS', label: '重启计算机', group: '系统', desc: '约 1 分钟不可用', icon: Power, supportedTypes: ['exam'], perm: DANGER, highRisk: true },
  { code: 'SHUTDOWN_OS', label: '关机', group: '系统', desc: '需人工到场开机', icon: Power, supportedTypes: ['exam'], perm: DANGER, highRisk: true },
  { code: 'TEMP_ALLOW_DOMAIN', label: '临时放行', group: '网络', desc: '限时允许某个网址', icon: Globe, supportedTypes: ['exam'], perm: BASIC, params: true },
  // 按机房生效：把所选设备所在机房的网络策略切换为某个已保存的方案（写入机房策略并推送，记录版本）
  { code: 'UPDATE_NETWORK_POLICY', label: '切换网络策略', group: '网络', desc: '所在机房改用已保存的策略方案', icon: ShieldCheck, supportedTypes: ['exam'], perm: ['policy.edit'], params: true },
  { code: 'SET_SCENE', label: '切换场景', group: '大屏', desc: '切换大屏当前画面', icon: MonitorPlay, supportedTypes: [], perm: ['screen.control', 'device.command.basic'], params: true },
]

const props = defineProps<{
  show: boolean
  targets: CommandTargetDevice[]
  contestId?: string
  presetAction?: string
}>()
const emit = defineEmits<{
  (e: 'update:show', v: boolean): void
  (e: 'dispatched', commandId: string): void
}>()
const toast = useToast()
const session = useSessionStore()

const step = ref<1 | 2 | 3>(1)
const selected = ref('SEND_MESSAGE')
const msgLevel = ref<'info' | 'warn' | 'urgent'>('info')
const msgTitle = ref('')
const msgText = ref('')
const lockReason = ref('比赛暂停中，请等待监考员通知')
const allowDomains = ref<string[]>([])
const allowDurationSec = ref(900)
const targetScene = ref('scoreboard')
const queueOffline = ref(true)
const confirmWord = ref('')
const confirmError = ref(false)
const submitting = ref(false)

const spec = computed(() => ACTIONS.find((a) => a.code === selected.value) || ACTIONS[0])
const types = computed(() => {
  const s = new Set((props.targets || []).map((t) => t.device_type || 'exam'))
  return s.size ? [...s] : ['exam']
})
const typeLabel = (t: string) => DEVICE_TYPE_LABELS[t] || '设备'

/* 切换网络策略：方案列表与目标机房 */
interface NetPreset { id: string; name: string; enforce_mode: string; allowed_domains: string[] }
const presets = ref<NetPreset[]>([])
const presetId = ref('')
const presetsLoaded = ref(false)
const targetRoomIds = computed(() => [...new Set(props.targets.map((t) => t.room_id || '').filter(Boolean))])
const targetRoomNames = computed(() => [...new Set(props.targets.map((t) => t.room_name || '').filter(Boolean))])
const MODE_LABEL: Record<string, string> = { MANDATORY: '严格白名单', AUDIT_ONLY: '仅记录', DISABLED: '不限制' }
async function loadPresets() {
  if (!props.contestId) return
  try {
    presets.value = (await api.get<NetPreset[]>(`/api/v1/contests/${encodeURIComponent(props.contestId)}/network-policy/presets`)) || []
  } catch {
    presets.value = []
  } finally {
    presetsLoaded.value = true
  }
  if (!presets.value.some((p) => p.id === presetId.value)) presetId.value = presets.value[0]?.id || ''
}

function disabledReason(a: ActionSpec): string | null {
  if (!a.supportedTypes.length) return '客户端暂未实现该指令'
  if (a.code === 'UPDATE_NETWORK_POLICY' && props.targets.some((t) => !t.room_id)) return '有设备未分配机房，无法按机房切换'
  if (!session.hasPerm(a.perm)) return a.highRisk ? '没有高危指令权限' : '没有该指令权限'
  const bad = types.value.filter((t) => !a.supportedTypes.includes(t))
  if (!bad.length) return null
  return `不适用于${bad.map(typeLabel).join('、')}`
}
const groups = computed(() => {
  const m = new Map<string, (ActionSpec & { reason: string | null })[]>()
  for (const a of ACTIONS) {
    const list = m.get(a.group) || []
    list.push({ ...a, reason: disabledReason(a) })
    m.set(a.group, list)
  }
  return [...m.entries()]
})

const online = computed(() => props.targets.filter((t) => t.online !== false))
const offline = computed(() => props.targets.filter((t) => t.online === false))
const roomSummary = computed(() => {
  const m = new Map<string, number>()
  for (const t of props.targets) {
    const k = t.room_name || '未分配机房'
    m.set(k, (m.get(k) || 0) + 1)
  }
  return [...m.entries()].map(([k, n]) => `${k} ${n} 台`).join('，')
})
const typeSummary = computed(() => {
  const m = new Map<string, number>()
  for (const t of props.targets) m.set(t.device_type || 'exam', (m.get(t.device_type || 'exam') || 0) + 1)
  return [...m.entries()].map(([k, n]) => `${n} 台${typeLabel(k)}`).join('、')
})
const targetName = (t: CommandTargetDevice) => t.seat_id || t.name || t.id

const paramSummary = computed(() => {
  switch (selected.value) {
    case 'SEND_MESSAGE':
      return `${{ info: '普通', warn: '重要', urgent: '紧急' }[msgLevel.value]} · ${msgTitle.value.trim() || '监考通知'}`
    case 'LOCK_SCREEN':
      return `提示：${lockReason.value.trim() || '比赛暂停中'}`
    case 'TEMP_ALLOW_DOMAIN':
      return `${allowDomains.value.join('、')} · ${Math.round(allowDurationSec.value / 60)} 分钟`
    case 'SET_SCENE':
      return SCREEN_SCENE_LABELS[targetScene.value] || targetScene.value
    case 'UPDATE_NETWORK_POLICY': {
      const p = presets.value.find((x) => x.id === presetId.value)
      return p ? `方案“${p.name}”（${MODE_LABEL[p.enforce_mode] || p.enforce_mode}）` : ''
    }
    default:
      return ''
  }
})

const step2Error = computed(() => {
  if (selected.value === 'SEND_MESSAGE' && !msgText.value.trim()) return '请填写消息内容'
  if (selected.value === 'SEND_MESSAGE' && msgText.value.length > 200) return '消息内容最多 200 字'
  if (selected.value === 'TEMP_ALLOW_DOMAIN' && !allowDomains.value.length) return '请至少添加一个网址'
  if (selected.value === 'UPDATE_NETWORK_POLICY' && !presetId.value) return '请先选择策略方案'
  return ''
})

watch(
  () => props.show,
  (open) => {
    if (!open) return
    confirmWord.value = ''
    confirmError.value = false
    // 每次打开都清空上次的消息内容，避免把旧消息误发给新选中的设备
    msgTitle.value = ''
    msgText.value = ''
    presetsLoaded.value = false
    if (session.hasPerm('policy.edit')) void loadPresets()
    const preset = ACTIONS.find((a) => a.code === props.presetAction)
    if (preset && !disabledReason(preset)) {
      selected.value = preset.code
      step.value = preset.params ? 2 : 3
    } else {
      if (disabledReason(spec.value)) selected.value = ACTIONS.find((a) => !disabledReason(a))?.code || selected.value
      step.value = 1
    }
  },
)

function pick(a: ActionSpec & { reason: string | null }) {
  if (a.reason) return
  selected.value = a.code
}
function next() {
  if (step.value === 1) step.value = spec.value.params ? 2 : 3
  else if (step.value === 2) {
    if (step2Error.value) return toast.warn(step2Error.value)
    step.value = 3
  } else submit()
}
function prev() {
  if (step.value === 3) step.value = spec.value.params ? 2 : 1
  else if (step.value === 2) step.value = 1
}

async function submit() {
  if (submitting.value || !props.targets.length) return
  if (spec.value.highRisk && confirmWord.value.trim() !== '确认') {
    confirmError.value = true
    return
  }
  const params: Record<string, unknown> = {}
  if (selected.value === 'SEND_MESSAGE') {
    params.title = msgTitle.value.trim() || '监考通知'
    params.content = msgText.value.trim()
    params.message = params.content
    params.level = msgLevel.value
  }
  if (selected.value === 'LOCK_SCREEN') params.reason = lockReason.value.trim()
  if (selected.value === 'TEMP_ALLOW_DOMAIN') {
    params.domains = allowDomains.value
    params.duration_sec = allowDurationSec.value
  }
  if (selected.value === 'SET_SCENE') params.scene = targetScene.value
  if (selected.value === 'UPDATE_NETWORK_POLICY') {
    // 网络策略按机房生效：调用方案切换接口，而不是逐台下发
    submitting.value = true
    try {
      const p = presets.value.find((x) => x.id === presetId.value)
      const res = await api.post<{ delivered_devices: number }>(
        `/api/v1/contests/${encodeURIComponent(props.contestId || '')}/network-policy/presets/${encodeURIComponent(presetId.value)}/apply`,
        { room_ids: targetRoomIds.value },
      )
      toast.ok(`${targetRoomNames.value.join('、') || '所选机房'}已切换为“${p?.name || ''}”，已推送到 ${res?.delivered_devices ?? 0} 台在线考试机`)
      emit('update:show', false)
    } catch (err: any) {
      toast.error(err?.message || '切换失败，请重试')
    } finally {
      submitting.value = false
    }
    return
  }
  submitting.value = true
  try {
    const res = await api.post<{ command_id: string; online_sent: number; queued_count: number }>('/api/v1/devices/commands', {
      contest_id: props.contestId,
      action: selected.value,
      device_ids: props.targets.map((t) => t.id),
      queue_offline: queueOffline.value,
      params,
    })
    toast.ok(`已向 ${props.targets.length} 台设备下发“${spec.value.label}”${res.queued_count ? `（${res.queued_count} 台上线后补发）` : ''}`)
    emit('update:show', false)
    if (res.command_id) emit('dispatched', res.command_id)
  } catch (err: any) {
    toast.error(err?.message || '指令下发失败，请重试')
  } finally {
    submitting.value = false
  }
}

const STEPS = ['选择指令', '配置参数', '确认下发']
</script>

<template>
  <NModal :show="show" @update:show="(v: boolean) => emit('update:show', v)">
    <div class="wiz card" role="dialog" aria-label="下发指令">
      <div class="flex items-start justify-between gap-3 px-6 pt-5">
        <div>
          <h3 class="m-0 text-base font-semibold">下发指令</h3>
          <p class="mt-1 mb-0 text-[13px] text-ink-3">
            目标：已选 <span class="num">{{ targets.length }}</span> 台{{ types.length === 1 ? typeLabel(types[0]) : '设备' }}<template v-if="roomSummary">（{{ roomSummary }}）</template>
          </p>
        </div>
        <button type="button" class="btn btn-text btn-sm" aria-label="关闭" @click="emit('update:show', false)">✕</button>
      </div>

      <div class="steps px-6 pt-4">
        <template v-for="(s, i) in STEPS" :key="s">
          <div class="step" :class="{ active: step === i + 1, done: step > i + 1 }">
            <span class="no"><Check v-if="step > i + 1" :size="12" /><template v-else>{{ i + 1 }}</template></span>{{ s }}
          </div>
          <div v-if="i < STEPS.length - 1" class="step-line" :class="{ done: step > i + 1 }" />
        </template>
      </div>

      <div class="body px-6 py-5">
        <!-- 第 1 步：选择指令 -->
        <div v-if="step === 1">
          <div v-for="[g, items] in groups" :key="g" class="mb-4 last:mb-0">
            <h4 class="mt-0 mb-2 text-[13px] font-medium text-ink-3">{{ g }}</h4>
            <div class="cmd-grid">
              <button
                v-for="a in items"
                :key="a.code"
                type="button"
                class="cmd-card"
                :class="{ active: selected === a.code && !a.reason, disabled: !!a.reason, 'danger-cmd': a.highRisk }"
                :disabled="!!a.reason"
                :title="a.reason || ''"
                @click="pick(a)"
                @dblclick="!a.reason && next()"
              >
                <span v-if="a.highRisk" class="tag tag-danger absolute top-2.5 right-2.5">高危</span>
                <span class="ic"><component :is="a.icon" :size="16" /></span>
                <span class="block font-medium">{{ a.label }}</span>
                <span class="mt-0.5 block text-xs text-ink-3">{{ a.reason || a.desc }}</span>
              </button>
            </div>
          </div>
        </div>

        <!-- 第 2 步：配置参数 -->
        <div v-else-if="step === 2" class="flex flex-col gap-4">
          <template v-if="selected === 'SEND_MESSAGE'">
            <div class="field">
              <label>级别</label>
              <Segmented v-model="msgLevel" :options="[{ value: 'info', label: '普通' }, { value: 'warn', label: '重要' }, { value: 'urgent', label: '紧急' }]" />
            </div>
            <div class="field">
              <label>标题</label>
              <NInput v-model:value="msgTitle" placeholder="监考通知" maxlength="30" />
            </div>
            <div class="field">
              <label>内容<span class="req">*</span></label>
              <NInput v-model:value="msgText" type="textarea" :rows="3" placeholder="例如：机房正在进行网络检查，请保持在座位上，检查期间可继续答题。" /><!-- copy-ok: 发给选手的消息 -->
              <span class="hint" :class="{ 'text-danger': msgText.length > 200 }">最多 200 字，当前 {{ msgText.length }} 字 · 显示在选手答题界面顶部的通知栏</span>
            </div>
          </template>
          <template v-else-if="selected === 'LOCK_SCREEN'">
            <div class="field">
              <label>锁屏提示</label>
              <NInput v-model:value="lockReason" placeholder="比赛暂停中，请等待监考员通知" />
              <span class="hint">显示在锁屏画面中央；需要手动“解除锁屏”恢复</span>
            </div>
          </template>
          <template v-else-if="selected === 'TEMP_ALLOW_DOMAIN'">
            <div class="field">
              <label>放行网址<span class="req">*</span></label>
              <TagInput v-model="allowDomains" placeholder="例如 docs.python.org，按回车添加" />
            </div>
            <div class="field">
              <label>有效时长</label>
              <DurationInput v-model="allowDurationSec" :step-minutes="5" />
              <span class="hint">到期后自动恢复原网络策略</span>
            </div>
          </template>
          <template v-else-if="selected === 'UPDATE_NETWORK_POLICY'">
            <div class="field">
              <label>策略方案<span class="req">*</span></label>
              <NSelect
                v-model:value="presetId"
                :options="presets.map((p) => ({ value: p.id, label: `${p.name}（${MODE_LABEL[p.enforce_mode] || p.enforce_mode} · ${p.allowed_domains?.length || 0} 个网站）` }))"
                :placeholder="presetsLoaded ? '还没有策略方案' : '正在加载…'"
              />
              <span v-if="presetsLoaded && !presets.length" class="hint">请先到“考试端策略 → 网络访问”把一套设置存为方案。</span>
              <span v-else class="hint">
                生效范围：{{ targetRoomNames.join('、') }}（整个机房，含未选中的考试机）。切换后这些机房改用单独的网络策略，并记入版本记录。
              </span>
            </div>
          </template>
          <template v-else-if="selected === 'SET_SCENE'">
            <div class="field">
              <label>目标场景</label>
              <NSelect v-model:value="targetScene" :options="Object.entries(SCREEN_SCENE_LABELS).map(([value, label]) => ({ value, label }))" />
            </div>
          </template>
        </div>

        <!-- 第 3 步：确认 -->
        <div v-else>
          <div class="summary">
            <dl class="desc-list">
              <dt>指令</dt>
              <dd><b>{{ spec.label }}</b><span v-if="paramSummary" class="text-ink-3"> · {{ paramSummary }}</span></dd>
              <dt>目标</dt>
              <dd>
                <b class="num">{{ targets.length }}</b> 台（{{ typeSummary }}）
                <span class="text-ink-3">在线 {{ online.length }} / 离线 {{ offline.length }}</span>
              </dd>
              <dt>机房</dt>
              <dd>{{ roomSummary || '—' }}</dd>
              <template v-if="offline.length">
                <dt>离线设备</dt>
                <dd class="flex items-center justify-between gap-3">
                  <span class="min-w-0 truncate">{{ offline.slice(0, 6).map(targetName).join('、') }}<template v-if="offline.length > 6"> 等 {{ offline.length }} 台</template></span>
                  <label class="flex flex-none cursor-pointer items-center gap-2 text-[13px]">上线后补发 <NSwitch v-model:value="queueOffline" size="small" /></label>
                </dd>
              </template>
            </dl>
          </div>
          <div v-if="!spec.highRisk" class="alert alert-warn mt-4">
            <AlertTriangle :size="16" class="flex-none" />
            <div>指令发出后无法撤回<template v-if="selected === 'SEND_MESSAGE'">，但可以再发一条更正消息</template>。执行结果可在回执中查看。</div>
          </div>
          <div v-else class="mt-4">
            <div class="alert alert-danger">
              <AlertTriangle :size="16" class="flex-none" />
              <div>
                <strong>{{ targets.length }} 台设备将立即{{ spec.label }}。</strong>
                <template v-if="selected === 'REBOOT_OS'">重启期间约 1 分钟无法答题，比赛计时不暂停。</template>
                <template v-else-if="selected === 'SHUTDOWN_OS'">关机后需工作人员到场开机，期间无法答题。</template>
                <template v-else>考试机将回到未绑定状态，需重新登记机位。</template>
              </div>
            </div>
            <div class="field mt-4">
              <label>输入“确认”以继续</label>
              <NInput class="w-[200px]!"
                v-model:value="confirmWord"
                placeholder="确认"
                :status="confirmError ? 'error' : undefined"

                @update:value="confirmError = false"
                @keydown.enter="submit"
              />
            </div>
          </div>
        </div>
      </div>

      <div class="flex items-center gap-2 border-t border-line px-6 py-3.5">
        <NButton v-if="step > 1" quaternary @click="prev">
          <template #icon><ChevronLeft :size="16" /></template>上一步
        </NButton>
        <div class="flex-1" />
        <NButton @click="emit('update:show', false)">取消</NButton>
        <NButton
          :type="step === 3 && spec.highRisk ? 'error' : 'primary'"
          :loading="submitting"
          :disabled="!targets.length"
          @click="next"
        >
          {{ step === 3 ? `下发到 ${targets.length} 台` : '下一步' }}
        </NButton>
      </div>
    </div>
  </NModal>
</template>

<style scoped>
.wiz { width: min(760px, 94vw); box-shadow: var(--shadow-lg); }
.body { min-height: 380px; max-height: 64vh; overflow-y: auto; }
.steps { display: flex; align-items: center; gap: 10px; font-size: 13px; color: var(--text-3); }
.step { display: inline-flex; align-items: center; gap: 8px; white-space: nowrap; }
.step .no { width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; background: var(--gray-100); color: var(--text-3); font-family: var(--font-num); }
.step.active { color: var(--text-1); font-weight: 500; }
.step.active .no { background: var(--brand-500); color: #fff; }
.step.done .no { background: var(--ok-bg); color: var(--ok); }
.step-line { flex: 1; height: 1px; background: var(--border); min-width: 24px; }
.step-line.done { background: var(--ok); }
.cmd-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
.cmd-card {
  position: relative; text-align: left; border: 1px solid var(--border-strong); border-radius: var(--radius-lg); padding: 12px;
  cursor: pointer; background: #fff; transition: all 0.15s; color: var(--text-1); font-size: 14px;
}
.cmd-card:hover:not(:disabled) { border-color: var(--brand-200); background: var(--gray-25); }
.cmd-card.active { border-color: var(--brand-500); background: var(--brand-50); box-shadow: 0 0 0 1px var(--brand-500) inset; }
.cmd-card.disabled { opacity: 0.45; cursor: not-allowed; background: var(--bg-subtle); }
.cmd-card .ic { width: 32px; height: 32px; border-radius: 8px; background: var(--gray-100); display: grid; place-items: center; color: var(--text-2); margin-bottom: 8px; }
.cmd-card.active .ic { background: var(--brand-500); color: #fff; }
.cmd-card.danger-cmd .ic { background: var(--danger-bg); color: var(--danger); }
.summary { background: var(--bg-subtle); border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 16px; }
.field { display: flex; flex-direction: column; gap: 6px; }
.field > label { font-size: 13px; font-weight: 500; color: var(--text-1); }
.field .req { color: var(--danger); margin-left: 2px; }
.hint { font-size: 12px; color: var(--text-3); }
@media (max-width: 720px) { .cmd-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
