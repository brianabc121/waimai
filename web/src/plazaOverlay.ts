import type { RouteLocationNormalizedLoaded, RouteLocationRaw } from 'vue-router'
import { wide } from './wide'

// A job opened from the jobs' list on a computer is shown beside the list
// (docs/PLAZA_PC_DESIGN.md §10): the address becomes /jobs/<id> as for its
// page, and the history entry remembers the list it was opened from
// (history.state.over). App.vue then keeps the list on the screen, which
// shows the job. The same address opened afresh, or on a phone, is the page.
// Posts and listings opened over their lists so too, in a window, until
// 2027-01-02; now they are always their pages (docs/POST_PAGE_DESIGN.md,
// listOrder.ts).

// the addresses that may open with their list
export const OVER_PATH = /^\/jobs\/\d+$/

// where a card goes: with the list on a computer, else the page
export function overTo(route: RouteLocationNormalizedLoaded, path: string): RouteLocationRaw {
  return wide.value ? { path, state: { over: route.fullPath } } : { path }
}

// the list, if the current entry was opened from one
export function overFrom(): string {
  const s = typeof window === 'undefined' ? null : window.history.state
  return wide.value && s && typeof s.over === 'string' ? s.over : ''
}
