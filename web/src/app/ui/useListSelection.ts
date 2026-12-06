import { computed, ref, type Ref } from 'vue'

/**
 * 列表勾选：当前页全选 / 半选、单行勾选、跨页保留、按当前数据剔除已不存在的行。
 * 供各列表页的批量操作与“导出所选”复用。
 */
export function useListSelection<T>(all: Ref<T[]>, page: Ref<T[]>, keyOf: (row: T) => string) {
  const selected = ref<string[]>([])
  const set = computed(() => new Set(selected.value))
  const pageAll = computed(() => page.value.length > 0 && page.value.every((r) => set.value.has(keyOf(r))))
  const pageSome = computed(() => !pageAll.value && page.value.some((r) => set.value.has(keyOf(r))))
  function togglePage(on: boolean) {
    const ids = page.value.map(keyOf)
    selected.value = on ? [...new Set([...selected.value, ...ids])] : selected.value.filter((id) => !ids.includes(id))
  }
  function toggle(row: T, on: boolean) {
    const id = keyOf(row)
    selected.value = on ? [...new Set([...selected.value, id])] : selected.value.filter((x) => x !== id)
  }
  const rows = computed(() => all.value.filter((r) => set.value.has(keyOf(r))))
  function clear() {
    selected.value = []
  }
  /** 数据刷新后剔除已不存在的行 */
  function prune() {
    const alive = new Set(all.value.map(keyOf))
    selected.value = selected.value.filter((id) => alive.has(id))
  }
  return { selected, isSelected: (r: T) => set.value.has(keyOf(r)), pageAll, pageSome, togglePage, toggle, rows, clear, prune }
}
