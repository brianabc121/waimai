import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { around, stepFrom } from '../../listOrder'
import { tablet } from '../../wide'
import { fx } from '../feed/feed'

// What the page of a post and the page of a listing share on an iPad or a
// computer (docs/POST_PAGE_DESIGN.md).

// The one before and after in the list it was opened from, by PageSteps or by
// the arrow keys. going: a step is on its way, so the page keeps what it
// shows until the next one is there, or it would blink.
export function useSteps(id: () => number) {
  const router = useRouter(), route = useRoute()
  const near = computed(() => tablet.value ? around(id()) : { prev: false, next: false })
  let on = false
  async function step(by: -1 | 1) {
    if (on || !(by < 0 ? near.value.prev : near.value.next)) return
    on = true
    try { await stepFrom(router, route, id(), by) } finally { on = false }
  }
  // the keys, unless a sheet or a menu is open, a box is being typed in, or what
  // has the focus uses them itself (a video does, and keeps the event)
  function keys(e: KeyboardEvent) {
    if ((e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
    const el = e.target as HTMLElement | null
    if (el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName) || el.closest?.('[role=dialog]'))) return
    if (fx.write || fx.report || fx.gate || fx.view || document.querySelector('.sheet-mask, .pd-two .menu')) return
    const by = (e.key === 'ArrowLeft') === (document.dir === 'rtl') ? 1 : -1
    if (by < 0 ? !near.value.prev : !near.value.next) return
    e.preventDefault()
    void step(by)
  }
  onMounted(() => window.addEventListener('keydown', keys))
  onBeforeUnmount(() => window.removeEventListener('keydown', keys))
  return { near, step, going: () => on }
}

// How far from the top the left half stays while the page is scrolled: under
// the top of the screen; taller than the screen, it goes up until its end
// shows, and stays there.
export function useStay(left: Ref<HTMLElement | null>) {
  const top = ref(16)
  const fit = () => { if (left.value) top.value = Math.min(16, window.innerHeight - left.value.offsetHeight - 16) }
  let ro: ResizeObserver | null = null
  watch(left, el => {
    ro?.disconnect()
    ro = el && 'ResizeObserver' in window ? new ResizeObserver(fit) : null
    if (el) { fit(); ro?.observe(el) }
  }, { flush: 'post' })
  onMounted(() => window.addEventListener('resize', fit))
  onBeforeUnmount(() => { ro?.disconnect(); window.removeEventListener('resize', fit) })
  return top
}
