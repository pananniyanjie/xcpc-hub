import { computed } from 'vue'
import { useSessionStore } from '@/app/stores/session'

export function usePermission() {
  const session = useSessionStore()

  function can(perm?: string | string[]): boolean {
    return session.hasPerm(perm)
  }

  function canRoom(roomId?: string): boolean {
    return session.allowsRoom(roomId)
  }

  function canOrg(orgId?: string): boolean {
    return session.allowsOrg(orgId)
  }

  const isSuperAdmin = computed(() => Boolean(session.profile?.has_wildcard))

  return {
    can,
    canRoom,
    canOrg,
    isSuperAdmin,
  }
}
