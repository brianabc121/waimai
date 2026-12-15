// A small panel that opens under a button in the plaza's top rows on a
// computer (docs/PLAZA_PC_DESIGN.md §21): "我的" and the filters of 二手闲置
// and 求职招聘. A press outside it or Esc closes it; so does leaving the
// page, even one kept alive to come back to.
import { onBeforeUnmount, onDeactivated, ref, watch, type Ref } from 'vue'

export function usePop(root: Ref<HTMLElement | null>) {
  const open = ref(false)
  const away = (e: Event) => { if (root.value && !root.value.contains(e.target as Node)) open.value = false }
  const key = (e: KeyboardEvent) => {
    if (e.key !== 'Escape') return
    open.value = false
    e.stopPropagation()
    root.value?.querySelector<HTMLElement>('button')?.focus()
  }
  const off = () => { document.removeEventListener('pointerdown', away, true); document.removeEventListener('keydown', key, true) }
  watch(open, o => {
    off()
    if (o) { document.addEventListener('pointerdown', away, true); document.addEventListener('keydown', key, true) }
  })
  onDeactivated(() => { open.value = false })
  onBeforeUnmount(off)
  return open
}
