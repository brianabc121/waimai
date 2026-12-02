import { reactive } from 'vue'
import type { RouteLocationNormalizedLoaded, RouteLocationRaw, Router } from 'vue-router'
import { wide } from './wide'

// A post or a listing opened from a list on a computer opens over the list,
// in a window with its own address (docs/PLAZA_PC_DESIGN.md §7): the address
// becomes /p/<id> or /market/<id> as for its page, and the history entry
// remembers the list under it (history.state.over). App.vue then shows the
// list as it was and the window above it. The same address opened afresh, or
// on a phone, is the page.

// the addresses that may open over a list
export const OVER_PATH = /^\/(p|market)\/\d+$/

// the list the window was opened from, in its order, so ← and → go to the
// one before and after; more() reads further when the last is reached
export const over = reactive({
  // a window is open: the list under it leaves its sheets (FeedDialogs) to the window
  open: false,
  from: '' as string,
  ids: [] as number[],
  more: null as null | (() => unknown),
})

// a list says what it shows (and how to read more)
export function overList(from: string, ids: number[], more?: () => unknown) {
  over.from = from
  over.ids = ids
  over.more = more ?? null
}

// where a card goes: over the list on a computer, else the page
export function overTo(route: RouteLocationNormalizedLoaded, path: string, query: Record<string, string> = {}): RouteLocationRaw {
  return wide.value ? { path, query, state: { over: route.fullPath } } : { path, query }
}

// the list under the window, if the current entry was opened over one
export function overFrom(): string {
  const s = typeof window === 'undefined' ? null : window.history.state
  return wide.value && s && typeof s.over === 'string' ? s.over : ''
}

// close the window: back to the list, which is still there
export function closeOver(router: Router) {
  if (window.history.state?.back) router.back()
  else void router.replace(overFrom() || '/plaza')
}

// the one before (-1) or after (+1) in the list, in the same window
export async function stepOver(router: Router, route: RouteLocationNormalizedLoaded, id: number, by: -1 | 1, path: (id: number) => string) {
  const i = over.ids.indexOf(id)
  if (i < 0) return
  if (by > 0 && i >= over.ids.length - 2 && over.more) await over.more()
  const next = over.ids[i + by]
  if (!next) return
  await router.replace({ path: path(next), query: route.query, state: { over: overFrom() } })
}
