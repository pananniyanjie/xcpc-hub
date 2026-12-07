import { h } from 'vue'
import { useMessage } from 'naive-ui'

/**
 * 全局提示（原型 UI.toast）：基于 Naive UI message，补充「撤销」能力。
 * 撤销按钮在提示消失前可点击；点击后执行 onUndo 并立即关闭提示。
 * 必须在 setup 中调用（依赖 NMessageProvider）。
 */
export function useToast() {
  const message = useMessage()

  function show(tone: 'success' | 'warning' | 'error' | 'info', text: string, onUndo?: () => void | Promise<void>) {
    if (!onUndo) {
      message[tone](text, { duration: 3200 })
      return
    }
    const reactive = message[tone](
      () =>
        h('span', { class: 'inline-flex items-center gap-2' }, [
          h('span', text),
          h(
            'button',
            {
              type: 'button',
              class: 'ml-2 cursor-pointer border-0 bg-transparent p-0 font-medium text-brand-500 hover:text-brand-600',
              onClick: async () => {
                reactive.destroy()
                await onUndo()
              },
            },
            '撤销',
          ),
        ]),
      { duration: 5000 },
    )
  }

  return {
    ok: (text: string, onUndo?: () => void | Promise<void>) => show('success', text, onUndo),
    warn: (text: string) => show('warning', text),
    error: (text: string) => show('error', text),
    info: (text: string) => show('info', text),
  }
}
