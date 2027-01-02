import { nextTick, reactive } from 'vue'
import type { RouteLocationNormalizedLoaded, RouteLocationRaw, Router } from 'vue-router'
import type { PostSrc } from './postStats'

// A post or a listing opened from a list ("动态", "关注", 二手闲置, a person's
// page) opens as its own page (docs/POST_PAGE_DESIGN.md), and from there one
// goes on to the one before or after it in that list. The list says what it
// shows, in its order; the history entry remembers which list it was
// (history.state.list). One opened by a link has no list, and no one before
// or after it.

interface List { ids: number[]; more?: () => unknown }
const lists = reactive<Record<string, List>>({})

// a list says what it shows, and how to read more of it; its name is the
// same for as long as the list is kept (App.vue), whatever its address
export function keepOrder(name: string, ids: number[], more?: () => unknown) {
  lists[name] = { ids, more }
}

// where a card goes; list: the name of the list the card is in
const inList = (list?: string) => list ? { state: { list } } : {}
export const postTo = (id: number, from: PostSrc, list?: string): RouteLocationRaw => ({ path: `/p/${id}`, query: { from }, ...inList(list) })
export const listingTo = (id: number, list?: string): RouteLocationRaw => ({ path: `/market/${id}`, ...inList(list) })

// the list the page on the screen was opened from
const listNow = () => { const s = window.history.state as { list?: unknown } | null; return typeof s?.list === 'string' ? s.list : '' }

// whether there is one before and after this one in it (more may be read at its end)
export function around(id: number): { prev: boolean; next: boolean } {
  const l = lists[listNow()], i = l ? l.ids.indexOf(id) : -1
  return { prev: i > 0, next: i >= 0 && (i < l.ids.length - 1 || !!l.more) }
}

// the one before (-1) or after (+1), in place of this one: the way back is
// to the list still, however many were looked at
export async function stepFrom(router: Router, route: RouteLocationNormalizedLoaded, id: number, by: -1 | 1) {
  const name = listNow(), path = route.path, at = () => lists[name]?.ids.indexOf(id) ?? -1
  if (at() < 0) return
  if (by > 0 && at() >= lists[name].ids.length - 2 && lists[name].more) { await lists[name].more?.(); await nextTick() }
  const next = at() < 0 ? 0 : lists[name].ids[at() + by]
  // gone elsewhere while more was read
  if (!next || route.path !== path) return
  await router.replace({ path: path.replace(/\d+$/, String(next)), query: route.query, state: { list: name } })
}
