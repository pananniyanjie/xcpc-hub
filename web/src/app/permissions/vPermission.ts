import type { Directive } from 'vue'
import { useSessionStore } from '@/app/stores/session'

function syncEl(el: HTMLElement, required?: string | string[]) {
  const session = useSessionStore()
  const allowed = session.hasPerm(required)
  if (!allowed) {
    el.style.display = 'none'
    el.setAttribute('aria-hidden', 'true')
  } else {
    el.style.display = ''
    el.removeAttribute('aria-hidden')
  }
}

export const vPermission: Directive<HTMLElement, string | string[] | undefined> = {
  mounted(el, binding) {
    syncEl(el, binding.value)
  },
  updated(el, binding) {
    syncEl(el, binding.value)
  },
}
