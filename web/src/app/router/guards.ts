import type { Router } from 'vue-router'
import { useSessionStore } from '@/app/stores/session'

export function installRouterGuards(router: Router) {
  router.beforeEach(async (to) => {
    const session = useSessionStore()

    if (to.meta.title) {
      document.title = `${to.meta.title} · XCPC Hub`
    } else {
      document.title = 'XCPC Hub'
    }

    // Handle one-click QR login token in URL (?qr_token=...)
    if (typeof to.query.qr_token === 'string' && to.query.qr_token) {
      try {
        await session.qrLogin(to.query.qr_token)
        const cleanQuery = { ...to.query }
        delete cleanQuery.qr_token
        return { path: session.defaultHome, query: cleanQuery, replace: true }
      } catch {
        return { path: '/login', query: { error: 'qr_expired' }, replace: true }
      }
    }

    const requiresAuth = to.matched.some((r) => r.meta.requiresAuth)
    if (!requiresAuth) {
      if (to.path === '/login' && session.token) {
        const me = await session.ensureLoaded()
        if (me) return { path: session.defaultHome, replace: true }
      }
      return true
    }

    const me = await session.ensureLoaded()
    if (!me) {
      return {
        path: '/login',
        query: { redirect: to.fullPath },
      }
    }

    const requiredPerm = to.meta.perm as string | string[] | undefined
    if (requiredPerm && !session.hasPerm(requiredPerm)) {
      return { path: '/403', replace: true }
    }

    return true
  })
}
