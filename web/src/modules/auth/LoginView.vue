<script setup lang="ts">
import { ref } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import type { AuthSession } from '@xcpc/shared'
import { apiFetch } from '@/shared/api'
import { appState, saveAuthSession, notify } from '@/shared/store'

const router = useRouter()
const route = useRoute()

const username = ref('')
const password = ref('')
const loading = ref(false)
const errorText = ref('')

const presetAccounts = [
  { label: '总控管理员 (Admin)', user: 'admin', pass: 'admin123', dest: '/admin', badge: 'badge-blue' },
  { label: '巡考与监考员 (Proctor)', user: 'proctor', pass: 'proctor123', dest: '/proctor', badge: 'badge-rose' },
  { label: '高校带队教练 (Coach)', user: 'coach', pass: 'coach123', dest: '/coach', badge: 'badge-emerald' },
  { label: '气球与摄影后勤 (Staff)', user: 'balloon', pass: 'balloon123', dest: '/rider', badge: 'badge-amber' },
  { label: '播控与摄影师 (PresAdmin)', user: 'presadmin', pass: 'presadmin123', dest: '/photo', badge: 'badge-purple' },
]

function fillPreset(p: (typeof presetAccounts)[number]) {
  username.value = p.user
  password.value = p.pass
  errorText.value = ''
}

function resolveRouteByRole(role: string): string {
  const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : ''
  if (redirect) return redirect
  switch (role) {
    case 'admin':
    case 'staff':
      return '/admin'
    case 'proctor':
      return '/proctor'
    case 'coach':
      return '/coach'
    case 'team':
      return '/team'
    case 'balloon':
      return '/rider'
    case 'presAdmin':
      return '/photo'
    default:
      return '/portal'
  }
}

async function submitLogin() {
  if (!username.value.trim() || !password.value) {
    errorText.value = '请输入账号与密码'
    return
  }
  loading.value = true
  errorText.value = ''
  try {
    const sess = await apiFetch<AuthSession>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({
        username: username.value.trim(),
        password: password.value,
      }),
    })
    saveAuthSession(sess)
    notify(`欢迎回来，${sess.display_name || sess.username} (${sess.role})`, 'success')
    await router.push(resolveRouteByRole(sess.role))
  } catch (err: any) {
    errorText.value = err?.message || '登录失败，请核对账号或密码'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main class="login-page">
    <div class="login-card card">
      <div class="login-brand">
        <span class="login-logo">XCPC-HUB</span>
        <h1>全角色统一认证门户</h1>
        <p>支持总控管理员、参赛队伍、高校教练、监考巡考、摄影师及后勤骑手登录并签发 Bearer Token</p>
      </div>

      <form class="login-form" @submit.prevent="submitLogin">
        <div>
          <label class="field-label">账号 / 队伍编号 (Username / Team ID)</label>
          <input
            v-model="username"
            class="input"
            placeholder="例如 admin / proctor / coach / team_001"
            autocomplete="username"
          />
        </div>
        <div>
          <label class="field-label">登录密码 / 队伍门户口令</label>
          <input
            v-model="password"
            type="password"
            class="input"
            placeholder="输入登录密码..."
            autocomplete="current-password"
          />
        </div>

        <div v-if="errorText" class="login-error">{{ errorText }}</div>

        <button type="submit" class="btn btn-primary btn-lg login-submit" :disabled="loading">
          {{ loading ? '正在签发安全凭据...' : '立即登录进入专属工作台' }}
        </button>
      </form>

      <div class="preset-section">
        <div class="preset-title">内置标准角色一键填入（联调 / 演练快捷入口）</div>
        <div class="preset-grid">
          <button
            v-for="p in presetAccounts"
            :key="p.user"
            type="button"
            class="preset-item"
            @click="fillPreset(p)"
          >
            <span class="badge" :class="p.badge">{{ p.user }}</span>
            <span>{{ p.label }}</span>
          </button>
        </div>
      </div>

      <div v-if="appState.session" class="active-sess-banner">
        <div>
          当前已登录：<strong>{{ appState.session.display_name || appState.session.username }}</strong>
          <span class="mono"> ({{ appState.session.role }})</span>
        </div>
        <div class="sess-links">
          <router-link to="/team">团队视图</router-link>
          <router-link to="/coach">教练视图</router-link>
          <router-link to="/proctor">监考视图</router-link>
          <router-link to="/photo">摄影中心</router-link>
          <router-link to="/admin">赛务总控</router-link>
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.login-page {
  min-height: calc(100vh - 64px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 28px 16px;
  background: radial-gradient(circle at top, #dbeafe 0%, #f1f5f9 55%);
}

.login-card {
  max-width: 520px;
  width: 100%;
  padding: 32px;
}

.login-brand {
  text-align: center;
  margin-bottom: 24px;
}

.login-logo {
  display: inline-block;
  background: #0f172a;
  color: #38bdf8;
  font-weight: 900;
  font-size: 12px;
  letter-spacing: 0.1em;
  padding: 4px 12px;
  border-radius: 999px;
  margin-bottom: 10px;
}

.login-brand h1 {
  margin: 0 0 6px;
  font-size: 23px;
}

.login-brand p {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
}

.login-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.login-submit {
  width: 100%;
  margin-top: 4px;
}

.login-error {
  background: #fee2e2;
  color: #991b1b;
  border: 1px solid #fca5a5;
  padding: 8px 12px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
}

.preset-section {
  margin-top: 24px;
  padding-top: 18px;
  border-top: 1px dashed var(--border-light);
}

.preset-title {
  font-size: 12px;
  font-weight: 700;
  color: var(--text-muted);
  margin-bottom: 10px;
}

.preset-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

@media (max-width: 520px) {
  .preset-grid {
    grid-template-columns: 1fr;
  }
}

.preset-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
  cursor: pointer;
  font-size: 12px;
  text-align: left;
  color: var(--text-main);
}

.preset-item:hover {
  border-color: var(--primary);
  background: #eff6ff;
}

.active-sess-banner {
  margin-top: 18px;
  background: #f0fdf4;
  border: 1px solid #86efac;
  border-radius: 8px;
  padding: 10px 12px;
  font-size: 12.5px;
}

.sess-links {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 6px;
  font-weight: 700;
}
</style>
