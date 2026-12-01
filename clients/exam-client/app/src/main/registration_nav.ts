export type RegistrationTab = 'unbound' | 'bound'

export interface RegistrationNavState {
  activeTab: RegistrationTab
  selectedIndex: number
  pageSize: number
}

export interface RegistrationNavResult<T> {
  state: RegistrationNavState
  action: 'none' | 'move' | 'page' | 'switch_tab' | 'confirm'
  confirmedItem?: T
}

export function createRegistrationNavState(pageSize = 12): RegistrationNavState {
  return {
    activeTab: 'unbound',
    selectedIndex: 0,
    pageSize: Math.max(1, pageSize)
  }
}

export function clampRegistrationIndex(index: number, listLength: number): number {
  if (listLength <= 0) return 0
  if (index < 0) return 0
  if (index >= listLength) return listLength - 1
  return index
}

export function getPageInfo<T>(items: T[], state: RegistrationNavState): {
  pageIndex: number
  totalPages: number
  startIndex: number
  pageItems: T[]
} {
  const totalPages = Math.max(1, Math.ceil(items.length / state.pageSize))
  const clamped = clampRegistrationIndex(state.selectedIndex, items.length)
  const pageIndex = Math.min(totalPages - 1, Math.floor(clamped / state.pageSize))
  const startIndex = pageIndex * state.pageSize
  return {
    pageIndex,
    totalPages,
    startIndex,
    pageItems: items.slice(startIndex, startIndex + state.pageSize)
  }
}

/**
 * Pure keyboard handler for Fullscreen Seat Registration Mode (vertical paginated list):
 * - ArrowUp / ArrowDown: previous / next seat (automatically crosses page boundaries)
 * - ArrowLeft / PageUp: previous page
 * - ArrowRight / PageDown: next page
 * - Tab: switch between 'unbound' (default) and 'bound' tabs
 * - Enter / Space: confirm claim of currently highlighted seat
 */
export function handleRegistrationKey<T>(
  key: string,
  state: RegistrationNavState,
  unboundItems: T[],
  boundItems: T[]
): RegistrationNavResult<T> {
  const currentList = state.activeTab === 'unbound' ? unboundItems : boundItems
  const len = currentList.length
  const curIdx = clampRegistrationIndex(state.selectedIndex, len)

  if (key === 'Tab') {
    const nextTab: RegistrationTab = state.activeTab === 'unbound' ? 'bound' : 'unbound'
    return {
      state: { ...state, activeTab: nextTab, selectedIndex: 0 },
      action: 'switch_tab'
    }
  }

  if (len === 0) {
    return { state: { ...state, selectedIndex: 0 }, action: 'none' }
  }

  if (key === 'ArrowUp') {
    const nextIdx = curIdx > 0 ? curIdx - 1 : len - 1
    return { state: { ...state, selectedIndex: nextIdx }, action: 'move' }
  }

  if (key === 'ArrowDown') {
    const nextIdx = curIdx + 1 < len ? curIdx + 1 : 0
    return { state: { ...state, selectedIndex: nextIdx }, action: 'move' }
  }

  if (key === 'ArrowLeft' || key === 'PageUp') {
    const curPage = Math.floor(curIdx / state.pageSize)
    const totalPages = Math.max(1, Math.ceil(len / state.pageSize))
    const prevPage = curPage > 0 ? curPage - 1 : totalPages - 1
    return { state: { ...state, selectedIndex: prevPage * state.pageSize }, action: 'page' }
  }

  if (key === 'ArrowRight' || key === 'PageDown') {
    const curPage = Math.floor(curIdx / state.pageSize)
    const totalPages = Math.max(1, Math.ceil(len / state.pageSize))
    const nextPage = curPage + 1 < totalPages ? curPage + 1 : 0
    return { state: { ...state, selectedIndex: nextPage * state.pageSize }, action: 'page' }
  }

  if (key === 'Enter' || key === ' ' || key === 'Spacebar') {
    return {
      state: { ...state, selectedIndex: curIdx },
      action: 'confirm',
      confirmedItem: currentList[curIdx]
    }
  }

  return { state: { ...state, selectedIndex: curIdx }, action: 'none' }
}
