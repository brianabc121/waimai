import { reactive } from 'vue'
import type { RouteLocationNormalizedLoaded, RouteLocationRaw, Router } from 'vue-router'
import { wide } from './wide'

// A post or a listing opened from a list on a computer opens over the list,
// in a window with its own address (docs/PLAZA_PC_DESIGN.md §7): the address
// becomes /p/<id> or /market/<id> as for its page, and the history entry
// remembers the list under it (history.state.over). App.vue then shows the
// list as it was and the window above it. The same address opened afresh, or
// on a phone, is the page. A job opened from the jobs' list (/jobs/<id>) is
// shown beside the list the same way, with no window (§10).

// the addresses that may open over a list
export const OVER_PATH = /^\/(p|market|jobs)\/\d+$/
// what a window shows: a post (/p/…) or a listing (/market/…)
export type OverKind = 'p' | 'market'

// the list the window was opened from, in its order, so ← and → go to the
// one before and after; more() reads further when the last is reached
export const over = reactive({
  // a window is open: the list under it leaves its sheets (FeedDialogs) to the window
  open: false,
  kind: '' as OverKind | '',
  ids: [] as number[],
  more: null as null | (() => unknown),
})

// a list says what it shows (and how to read more); it says so again each
// time it comes back on the screen, as another list may have said since
export function overList(kind: OverKind, ids: number[], more?: () => unknown) {
  over.kind = kind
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

// where a window is in the list it was opened from (-1: not in it)
export const overAt = (kind: OverKind, id: number) => over.kind === kind ? over.ids.indexOf(id) : -1

// the one before (-1) or after (+1) in the list, in the same window
export async function stepOver(router: Router, route: RouteLocationNormalizedLoaded, kind: OverKind, id: number, by: -1 | 1) {
  const i = overAt(kind, id)
  if (i < 0) return
  if (by > 0 && i >= over.ids.length - 2 && over.more) await over.more()
  const next = over.ids[i + by]
  if (!next) return
  await router.replace({ path: `/${kind}/${next}`, query: route.query, state: { over: overFrom() } })
}
