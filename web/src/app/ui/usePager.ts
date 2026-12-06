import { computed, ref, watch, type Ref } from 'vue'

export const PAGE_SIZES = [20, 50, 200]

/**
 * 列表前端分页：当前页、每页条数（按页面记住在本机）、当前页数据。
 * 筛选导致总数变少时自动回到有效页。
 */
export function usePager<T>(list: Ref<T[]>, key: string, defSize = 20) {
  const storeKey = `xcpc_page_size:${key}`
  let saved = defSize
  try {
    const v = Number(localStorage.getItem(storeKey))
    if (PAGE_SIZES.includes(v)) saved = v
  } catch { /* 隐私模式等无法读取时用默认值 */ }
  const page = ref(1)
  const size = ref(saved)
  const pages = computed(() => Math.max(1, Math.ceil(list.value.length / size.value)))
  const paged = computed(() => list.value.slice((page.value - 1) * size.value, page.value * size.value))
  watch(pages, (n) => { if (page.value > n) page.value = n })
  watch(size, (v, old) => {
    // 切换条数时保持当前看到的第一条仍在页内
    const first = (page.value - 1) * old
    page.value = Math.floor(first / v) + 1
    try { localStorage.setItem(storeKey, String(v)) } catch { /* 忽略 */ }
  })
  return { page, size, pages, paged }
}
