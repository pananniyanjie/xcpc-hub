import { computed, ref, watch } from 'vue'
import { api } from '@/app/api/client'
import { useContestStore } from '@/app/stores/contest'

interface Entry {
  id: string
  name?: string
  display_name?: string
  organization_id?: string
}

interface Organization {
  id: string
  name?: string
  formal_name?: string
}

export function useScoreboardEntries() {
  const contest = useContestStore()
  const entries = ref<Entry[]>([])
  const organizations = ref<Organization[]>([])
  const entriesById = computed(() => new Map(entries.value.map((entry) => [entry.id, entry])))
  const organizationsById = computed(() => new Map(organizations.value.map((organization) => [organization.id, organization])))

  watch(() => contest.currentContestId, async (contestId, _, onCleanup) => {
    entries.value = []
    organizations.value = []
    if (!contestId) return

    let current = true
    onCleanup(() => { current = false })
    const path = `/api/contests/${encodeURIComponent(contestId)}`
    const [entryList, organizationList] = await Promise.all([
      api.get<Entry[]>(`${path}/teams`).catch(() => []),
      api.get<Organization[]>(`${path}/organizations`).catch(() => []),
    ])
    if (!current) return
    entries.value = Array.isArray(entryList) ? entryList : []
    organizations.value = Array.isArray(organizationList) ? organizationList : []
  }, { immediate: true })

  function entryName(id: string) {
    const entry = entriesById.value.get(id)
    return entry?.display_name || entry?.name || ''
  }
  function organizationName(id: string) {
    const orgId = entriesById.value.get(id)?.organization_id
    const organization = orgId ? organizationsById.value.get(orgId) : undefined
    return organization?.name || organization?.formal_name || ''
  }

  return { entryName, organizationName }
}
