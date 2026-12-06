<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { NCheckbox, NDrawer, NDrawerContent, NInput, NInputNumber, NModal, NSelect, NTabs, NTabPane, useDialog, useMessage } from 'naive-ui'
import { useRouter } from 'vue-router'
import { Plus, QrCode, FileDown } from 'lucide-vue-next'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'
import EntityPicker from '@/components/EntityPicker.vue'
import StatusDot from '@/components/StatusDot.vue'

const contest = useContestStore()
const router = useRouter()
const message = useMessage()
const dialog = useDialog()
const loadError = ref('')
const createdPass = ref<{ username: string; password: string } | null>(null)
async function copyCreatedPass() {
  if (!createdPass.value) return
  try {
    await navigator.clipboard.writeText(`${createdPass.value.username} / ${createdPass.value.password}`)
    message.success('已复制账号和密码')
  } catch {
    message.warning('复制失败，请手动记录')
  }
}

const accounts = ref<any[]>([])
const roles = ref<any[]>([])
const orgs = ref<any[]>([])
const teams = ref<any[]>([])
const showDrawer = ref(false)

const form = reactive({
  id: '',
  username: '',
  display_name: '',
  password: '',
  role_codes: ['proctor'] as string[],
  room_ids: [] as string[],
  org_ids: [] as string[],
  team_ids: [] as string[],
})

const volBatch = reactive({
  role_code: 'runner',
  count: 10,
  prefix: 'vol',
  room_ids: [] as string[],
})
const lastBatchUsers = ref<any[]>([])

const roomOptions = computed(() =>
  contest.rooms.map((r) => ({ value: r.id, label: r.name }))
)
const orgOptions = computed(() =>
  orgs.value.map((o) => ({ value: o.id, label: o.formal_name || o.name }))
)
const teamOptions = computed(() =>
  teams.value.map((t) => ({ value: t.id, label: t.name || t.team_name, sublabel: t.seat_id }))
)

const previewNavSummary = computed(() => {
  const picked = roles.value.filter((r) => form.role_codes.includes(r.code))
  if (!picked.length) return ['未选择角色']
  return picked.map((role) => {
    const title = role.default_home ? router.resolve(role.default_home).meta.title : undefined
    return title ? `${role.name} · 默认进入${title}` : role.name
  })
})

async function loadAll() {
  const cid = contest.currentContestId
  const errs: string[] = []
  const soft = (label: string) => (err: any) => {
    errs.push(`${label}：${err?.message || '加载失败'}`)
    return []
  }
  try {
    const [aRes, rRes, oRes, tRes, pRes] = await Promise.all([
      api.get<any>('/api/v1/accounts').catch(soft('账号列表')),
      api.get<any>('/api/v1/roles').catch(soft('角色列表')),
      cid ? api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/orgs`).catch(soft('院校列表')) : Promise.resolve([]),
      cid ? api.get<any>(`/api/v1/contests/${encodeURIComponent(cid)}/teams`).catch(soft('参赛名单')) : Promise.resolve([]),
      permDefs.value.length ? Promise.resolve(permDefs.value) : api.get<any>('/api/v1/permissions').catch(soft('权限清单')),
    ])
    accounts.value = Array.isArray(aRes) ? aRes : aRes.accounts || []
    roles.value = Array.isArray(rRes) ? rRes : rRes.roles || []
    orgs.value = Array.isArray(oRes) ? oRes : oRes.orgs || []
    teams.value = Array.isArray(tRes) ? tRes : tRes.teams || []
    permDefs.value = Array.isArray(pRes) ? pRes : []
  } catch (err: any) {
    errs.push(err?.message || '加载失败')
  }
  loadError.value = errs.join('；')
}

function confirmDeleteAccount(u: any) {
  const uid = u.id || u.user_id
  if (!uid) return
  dialog.warning({
    title: '删除账号',
    content: `确认删除账号 ${u.username}？该账号的角色授权、接口令牌与扫码登录卡会一并失效，且不可恢复。`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.del(`/api/v1/accounts/${encodeURIComponent(uid)}`)
        message.success('账号已删除')
        await loadAll()
      } catch (err: any) {
        message.error(err?.message || '删除失败，请重试')
        return false
      }
    },
  })
}

// ---- 自定义角色 ----
const permDefs = ref<{ resource: string; code: string; name: string }[]>([])
const permGroups = computed(() => {
  const m = new Map<string, { code: string; name: string }[]>()
  for (const p of permDefs.value) {
    if (!m.has(p.resource)) m.set(p.resource, [])
    m.get(p.resource)!.push({ code: p.code, name: p.name })
  }
  return [...m.entries()].map(([resource, items]) => ({ resource, items }))
})
const showRoleDrawer = ref(false)
const roleForm = reactive({ id: '', name: '', description: '', default_home: '/console', permissions: [] as string[] })
const roleSaving = ref(false)

function openRole(r?: any, copy = false) {
  roleForm.id = r && !copy ? r.id : ''
  roleForm.name = r ? (copy ? `${r.name}（副本）` : r.name) : ''
  roleForm.description = r?.description || ''
  roleForm.default_home = r?.default_home || '/console'
  roleForm.permissions = [...(r?.permissions || [])]
  showRoleDrawer.value = true
}

function setPerms(codes: string[], on: boolean) {
  const set = new Set(roleForm.permissions)
  for (const c of codes) {
    if (on) set.add(c)
    else set.delete(c)
  }
  roleForm.permissions = [...set]
}

async function saveRole() {
  if (!roleForm.name.trim()) {
    message.warning('请填写角色名称')
    return
  }
  if (!roleForm.permissions.length) {
    message.warning('请至少勾选一项权限')
    return
  }
  roleSaving.value = true
  try {
    const body = {
      name: roleForm.name.trim(),
      description: roleForm.description.trim(),
      default_home: roleForm.default_home.trim() || '/console',
      permissions: roleForm.permissions,
    }
    if (roleForm.id) await api.put(`/api/v1/roles/${encodeURIComponent(roleForm.id)}`, body)
    else await api.post('/api/v1/roles', body)
    showRoleDrawer.value = false
    message.success('角色已保存')
    await loadAll()
  } catch (err: any) {
    message.error(err?.message || '保存失败，请重试')
  } finally {
    roleSaving.value = false
  }
}

function confirmDeleteRole(r: any) {
  dialog.warning({
    title: '删除角色',
    content: r.user_count
      ? `角色“${r.name}”目前授予了 ${r.user_count} 个账号，删除后这些账号将失去该角色的全部权限。确认删除？`
      : `确认删除角色“${r.name}”？`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.del(`/api/v1/roles/${encodeURIComponent(r.id)}`)
        message.success('角色已删除')
        await loadAll()
      } catch (err: any) {
        message.error(err?.message || '删除失败，请重试')
        return false
      }
    },
  })
}

function openCreate(acc?: any) {
  form.id = acc?.id || acc?.user_id || ''
  form.username = acc?.username || ''
  form.display_name = acc?.display_name || ''
  form.password = ''
  form.role_codes = acc?.role_codes?.length ? [...acc.role_codes] : ['proctor']
  form.room_ids = acc?.room_scopes || []
  form.org_ids = acc?.org_scopes || []
  form.team_ids = acc?.team_scopes || []
  showDrawer.value = true
}

async function saveAccount() {
  if (!form.username.trim()) {
    message.warning('请输入登录账号名')
    return
  }
  try {
    if (form.password && form.password.length < 6) {
      message.warning('密码至少 6 位')
      return
    }
    const bindings = form.role_codes.map((code) => ({
      role_code: code,
      contest_id: contest.currentContestId || '*',
      room_ids: form.room_ids,
      org_ids: form.org_ids,
      team_ids: form.team_ids,
    }))
    if (form.id) {
      await api.put(`/api/v1/accounts/${encodeURIComponent(form.id)}`, {
        display_name: form.display_name || form.username,
        password: form.password || undefined,
        bindings,
      })
    } else {
      // 留空时由服务端生成随机密码，只返回这一次
      const res = await api.post<any>('/api/v1/accounts', {
        username: form.username.trim(),
        display_name: form.display_name.trim() || form.username.trim(),
        password: form.password || '',
        bindings,
      })
      if (res?.one_time_password) {
        createdPass.value = { username: form.username.trim(), password: String(res.one_time_password) }
      }
    }
    showDrawer.value = false
    message.success('账号已保存')
    await loadAll()
  } catch (err: any) {
    message.error(err?.message || '保存失败，请重试')
  }
}

async function generateVolunteers() {
  try {
    const res = await api.post<any>('/api/v1/accounts/batch-volunteers', {
      role_code: volBatch.role_code,
      count: volBatch.count,
      prefix: volBatch.prefix,
      contest_id: contest.currentContestId,
      room_ids: volBatch.room_ids,
    })
    lastBatchUsers.value = Array.isArray(res.accounts) ? res.accounts : []
    message.success(`已生成 ${volBatch.count} 个临时账号`)
    await loadAll()
  } catch (err: any) {
    message.error(err?.message || '批量生成失败，请重试')
  }
}

async function downloadVolunteerCardsPdf() {
  try {
    const blob = await api.download('/api/v1/accounts/batch-volunteers/pdf', {
      accounts: lastBatchUsers.value,
      contest_name: contest.currentContest?.name || 'XCPC 现场工作卡',
    })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'volunteer-login-cards.pdf'
    a.click()
    URL.revokeObjectURL(url)
  } catch (err: any) {
    message.error(err?.message || '生成登录卡失败，请重试')
  }
}

onMounted(loadAll)
</script>

<template>
  <div class="xh-page">
    <div class="page-head">
      <div>
        <h1>账号与角色</h1>
        <p class="sub">可为一个账号分配多个角色，并设置机房、院校和指导对象。</p>
      </div>
      <button type="button" class="xh-btn xh-btn-primary" @click="openCreate()">
        <Plus :size="14" />
        <span>新建账号</span>
      </button>
    </div>

    <div v-if="loadError" class="load-err">
      <span>部分数据加载失败：{{ loadError }}</span>
      <button type="button" class="xh-btn sm" @click="loadAll">重试</button>
    </div>

    <div class="xh-card tab-card">
      <NTabs type="line" animated>
        <NTabPane name="users" tab="工作人员">
          <div class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>登录名</th>
                  <th>姓名</th>
                  <th>已授权角色</th>
                  <th>机房范围</th>
                  <th>状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="u in accounts" :key="u.id || u.username">
                  <td class="mono bold">{{ u.username }}</td>
                  <td>{{ u.display_name || u.username }}</td>
                  <td>{{ u.role_names?.filter(Boolean).join(' · ') || '未分配角色' }}</td>
                  <td>{{ (u.room_scopes || []).length ? u.room_scopes.join(', ') : '全部机房' }}</td>
                  <td><StatusDot :tone="u.disabled ? 'muted' : 'ok'" :label="u.disabled ? '已停用' : '正常'" /></td>
                  <td>
                    <div class="row-ops">
                      <button type="button" class="xh-btn sm" @click="openCreate(u)">编辑授权</button>
                      <button v-if="(u.id || u.user_id) !== 'usr_admin'" type="button" class="xh-btn sm danger" @click="confirmDeleteAccount(u)">删除</button>
                    </div>
                  </td>
                </tr>
                <tr v-if="!accounts.length">
                  <td colspan="6" class="empty">暂无账号</td>
                </tr>
              </tbody>
            </table>
          </div>
        </NTabPane>

        <NTabPane name="roles" tab="角色权限">
          <div class="role-head">
            <span class="sub">系统预置角色不可修改，可“复制”后调整为自定义角色。</span>
            <button type="button" class="xh-btn xh-btn-primary sm" @click="openRole()">
              <Plus :size="13" />
              <span>新建角色</span>
            </button>
          </div>
          <div class="role-grid">
            <div v-for="r in roles" :key="r.code" class="r-card">
              <div class="r-top">
                <strong>{{ r.name }}</strong>
                <span class="mono">{{ r.permission_count || (r.permissions || []).length }} 项权限</span>
              </div>
              <p>{{ r.description || '暂无说明' }}</p>
              <div class="r-foot">
                <span class="r-meta">{{ r.is_builtin ? '系统预置' : '自定义' }} · {{ r.user_count || 0 }} 个账号</span>
                <div class="row-ops">
                  <button type="button" class="xh-btn sm" @click="openRole(r, true)">复制</button>
                  <template v-if="!r.is_builtin">
                    <button type="button" class="xh-btn sm" @click="openRole(r)">编辑</button>
                    <button type="button" class="xh-btn sm danger" @click="confirmDeleteRole(r)">删除</button>
                  </template>
                </div>
              </div>
            </div>
          </div>
        </NTabPane>

        <NTabPane name="volunteers" tab="批量签发志愿者扫码登录卡">
          <div class="vol-box">
            <div class="vol-form">
              <div class="field">
                <label>岗位角色</label>
                <NSelect
                  v-model:value="volBatch.role_code"
                  :options="[
                    { value: 'runner', label: '派送志愿者（气球与代码派送）' },
                    { value: 'proctor', label: '监考员' },
                    { value: 'media_staff', label: '现场摄影志愿者' },
                  ]"
                />
              </div>
              <div class="field">
                <label>签发数量</label>
                <NInputNumber v-model:value="volBatch.count" :min="1" :max="100" />
              </div>
              <div class="field">
                <label>账号前缀</label>
                <NInput v-model:value="volBatch.prefix" />
              </div>
              <div class="field">
                <label>负责机房</label>
                <EntityPicker v-model="volBatch.room_ids" :options="roomOptions" multiple placeholder="选择负责机房…" />
              </div>
            </div>

            <div class="vol-btns">
              <button type="button" class="xh-btn xh-btn-primary" @click="generateVolunteers">
                <QrCode :size="14" /> 生成现场志愿者账号
              </button>
              <button v-if="lastBatchUsers.length > 0" type="button" class="xh-btn" @click="downloadVolunteerCardsPdf">
                <FileDown :size="14" /> 导出 A4 扫码工牌打印件 (PDF)
              </button>
            </div>
          </div>
        </NTabPane>
      </NTabs>
    </div>

    <NDrawer v-model:show="showDrawer" width="min(640px, 100vw)" placement="right">
      <NDrawerContent :title="form.id ? '编辑账号' : '新建账号'" closable>
        <div class="drawer-stack">
          <div class="fields-2">
            <div class="field">
              <label>登录用户名</label>
              <NInput v-model:value="form.username" :disabled="Boolean(form.id)" />
            </div>
            <div class="field">
              <label>真实姓名 / 岗位称呼</label>
              <NInput v-model:value="form.display_name" placeholder="例如：302 监考张老师" />
            </div>
          </div>

          <div class="field">
            <label>{{ form.id ? '重置登录密码（留空不修改）' : '初始登录密码' }}</label>
            <NInput v-model:value="form.password" type="password" :placeholder="form.id ? '至少 6 位' : '留空则自动生成随机密码'" />
          </div>

          <div class="field">
            <label>角色</label>
            <NSelect
              v-model:value="form.role_codes"
              multiple
              :options="
                roles.length
                  ? roles.map((r) => ({ value: r.code, label: r.name }))
                  : [
                      { value: 'super_admin', label: '系统管理员' },
                      { value: 'contest_director', label: '赛事总监' },
                      { value: 'chief_judge', label: '裁判长' },
                      { value: 'proctor', label: '监考员' },
                      { value: 'runner', label: '派送志愿者' },
                      { value: 'coach', label: '高校教练' },
                    ]
              "
            />
          </div>

          <div class="field">
            <label>负责机房</label>
            <EntityPicker v-model="form.room_ids" :options="roomOptions" multiple placeholder="不限机房" />
          </div>

          <div v-if="form.role_codes.includes('coach')" class="field">
            <label>所属院校</label>
            <EntityPicker v-model="form.org_ids" :options="orgOptions" multiple placeholder="选择所属高校…" />
          </div>

          <div v-if="form.role_codes.includes('coach')" class="field">
            <label>指导对象</label>
            <EntityPicker v-model="form.team_ids" :options="teamOptions" multiple placeholder="选择指导对象" />
          </div>

          <div class="pv-card">
            <span class="pv-title">授权预览</span>
            <div v-for="line in previewNavSummary" :key="line" class="pv-line">{{ line }}</div>
          </div>

          <button type="button" class="xh-btn xh-btn-primary" @click="saveAccount">保存授权配置</button>
        </div>
      </NDrawerContent>
    </NDrawer>

    <NDrawer v-model:show="showRoleDrawer" width="min(720px, 100vw)" placement="right">
      <NDrawerContent :title="roleForm.id ? '编辑角色' : '新建角色'" closable>
        <div class="drawer-stack">
          <div class="fields-2">
            <div class="field">
              <label>角色名称</label>
              <NInput v-model:value="roleForm.name" placeholder="例如：机房技术支持" />
            </div>
            <div class="field">
              <label>登录后默认进入</label>
              <NInput v-model:value="roleForm.default_home" placeholder="/console" />
            </div>
          </div>
          <div class="field">
            <label>说明</label>
            <NInput v-model:value="roleForm.description" placeholder="选填" />
          </div>
          <div class="field">
            <label>权限（已选 {{ roleForm.permissions.length }} 项）</label>
            <div v-if="!permGroups.length" class="sub">权限清单未加载，请关闭后点“重试”。</div>
            <div v-for="g in permGroups" :key="g.resource" class="perm-group">
              <NCheckbox
                :checked="g.items.every((it) => roleForm.permissions.includes(it.code))"
                :indeterminate="g.items.some((it) => roleForm.permissions.includes(it.code)) && !g.items.every((it) => roleForm.permissions.includes(it.code))"
                @update:checked="(v: boolean) => setPerms(g.items.map((it) => it.code), v)"
              >
                <b>{{ g.resource }}</b>
              </NCheckbox>
              <div class="perm-items">
                <NCheckbox
                  v-for="it in g.items"
                  :key="it.code"
                  :checked="roleForm.permissions.includes(it.code)"
                  @update:checked="(v: boolean) => setPerms([it.code], v)"
                >
                  {{ it.name }}
                </NCheckbox>
              </div>
            </div>
          </div>
          <button type="button" class="xh-btn xh-btn-primary" :disabled="roleSaving" @click="saveRole">保存角色</button>
        </div>
      </NDrawerContent>
    </NDrawer>

    <NModal :show="!!createdPass" preset="card" title="账号已创建" class="w-[min(420px,calc(100vw-32px))]!" :mask-closable="false" @update:show="(v: boolean) => { if (!v) createdPass = null }">
      <div v-if="createdPass" class="flex flex-col gap-3 text-[14px]">
        <div>账号：<b>{{ createdPass.username }}</b></div>
        <div>初始密码：<code class="text-[16px]">{{ createdPass.password }}</code></div>
        <div class="text-[12px] text-ink-3">密码只显示这一次，关闭后无法再查看，请立即转交使用人；忘记时可在编辑账号里重置。</div>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-sm" @click="copyCreatedPass">复制</button>
          <button type="button" class="btn btn-primary btn-sm" @click="createdPass = null">我已记下</button>
        </div>
      </div>
    </NModal>
  </div>
</template>

<style scoped>
.xh-page { display: flex; flex-direction: column; gap: 16px; }
.page-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.page-head h1 { margin: 0; font-size: 20px; font-weight: 700; }
.sub { margin: 4px 0 0; font-size: 13px; color: var(--fg-3); }
.tab-card { padding: 16px 20px; }
.table-wrap { overflow-x: auto; padding-top: 6px; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th, td { padding: 10px 14px; border-bottom: 1px solid var(--line); text-align: left; }
th { background: var(--bg-subtle); color: var(--fg-3); font-weight: 600; }
.bold { font-weight: 700; }
.sm { height: 26px; padding: 0 8px; font-size: 12px; }
.role-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 10px; padding-top: 8px; }
.r-card { padding: 12px 14px; border-radius: 10px; border: 1px solid var(--line); background: var(--bg-subtle); }
.r-top { display: flex; justify-content: space-between; font-size: 13.5px; }
.r-card p { margin: 6px 0 0; font-size: 12px; color: var(--fg-3); }
.vol-box { padding-top: 8px; display: flex; flex-direction: column; gap: 14px; }
.vol-form { display: grid; grid-template-columns: repeat(2, 1fr); gap: 12px; }
.vol-btns { display: flex; gap: 10px; }
.drawer-stack { display: flex; flex-direction: column; gap: 12px; }
.fields-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.field { display: flex; flex-direction: column; gap: 5px; font-size: 13px; }
.pv-card { padding: 12px; border-radius: 8px; background: var(--bg-subtle); border: 1px solid var(--line); font-size: 12.5px; }
.pv-title { display: block; color: var(--fg-3); font-size: 11.5px; margin-bottom: 4px; }
.pv-line { font-weight: 600; margin-top: 2px; }
.load-err { padding: 10px 14px; border-radius: 8px; border: 1px solid var(--danger); background: var(--danger-bg); color: var(--danger); font-size: 13px; display: flex; gap: 10px; align-items: center; justify-content: space-between; }
.row-ops { display: flex; gap: 6px; flex-wrap: wrap; }
.danger { color: var(--danger); }
.empty { text-align: center; color: var(--fg-3); padding: 24px; }
.role-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding-top: 8px; }
.r-foot { display: flex; justify-content: space-between; align-items: center; gap: 8px; margin-top: 10px; }
.r-meta { font-size: 11.5px; color: var(--fg-3); }
.perm-group { padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; display: flex; flex-direction: column; gap: 6px; }
.perm-items { display: flex; flex-wrap: wrap; gap: 6px 16px; padding-left: 24px; }
</style>
