// 在线和多久前在线 (docs/IM_UX_DESIGN.md §6.18). A page in front of its
// person says so every 45 seconds, and once more when it goes out of view
// or is closed; the other side of a conversation sees "在线", or how long
// ago they were. What a page may show comes with the conversation
// (presence on its answer); this file keeps the pages saying they are here,
// and says what a presence reads as.
import { ref } from 'vue'
import { apiScope } from './api'
import { extend, intlTag, t } from './i18n'

extend({
  'onl.online': ['在线', 'Online'],
  'onl.just': ['刚刚在线', 'Online just now'],
  'onl.min': ['{n} 分钟前在线', 'Online {n} min ago'],
  'onl.hour': ['{n} 小时前在线', 'Online {n} h ago'],
  'onl.day': ['{n} 天前在线', 'Online {n} days ago'],
  'onl.date': ['{date} 在线', 'Online {date}'],
  // a store's and the platform's: someone there, not one person
  'onl.store_online': ['店员在线', 'Staff online'],
  'onl.store_ago': ['店员{t}', 'Staff: {t}'],
  'onl.support_online': ['客服在线', 'Support online'],
  'onl.support_ago': ['客服{t}', 'Support: {t}'],
})

export interface Presence { online: boolean; seen_at: string; who?: 'store' | 'support' }

// now moves every 30 seconds, so that "3 分钟前" grows by itself
export const now = ref(Date.now())
if (typeof window !== 'undefined') window.setInterval(() => { now.value = Date.now() }, 30000)

// ago is how long ago they were online, in words: "5 分钟前在线"
export function ago(p: Presence, at = now.value): string {
  if (p.online) return t('onl.online')
  const s = Math.max(0, (at - Date.parse(p.seen_at)) / 1000)
  if (s < 60) return t('onl.just')
  if (s < 3600) return t('onl.min', { n: Math.floor(s / 60) })
  if (s < 86400) return t('onl.hour', { n: Math.floor(s / 3600) })
  if (s < 30 * 86400) return t('onl.day', { n: Math.floor(s / 86400) })
  return t('onl.date', { date: new Date(p.seen_at).toLocaleDateString(intlTag(), { year: 'numeric', month: 'short', day: 'numeric' }) })
}

// presenceText is the words for the other side: a person; a store ("店员在线")
// or the platform ("客服在线"), whose seat is someone of theirs.
export function presenceText(p: Presence, who: '' | 'store' | 'support' = '', at = now.value): string {
  if (!who) return ago(p, at)
  return p.online ? t(`onl.${who}_online`) : t(`onl.${who}_ago`, { t: ago(p, at) })
}

// ---- saying "I am here" ----

const EVERY = 45000
let path: string | null = null
let timer: number | undefined
let dropping: number | undefined // dropHere's moment of grace
let carried = false // another request says it every so often (hereAs), so no timer here
let wired = false
let refused = '' // a path the server said no to: quiet until the page moves elsewhere

// this page's own name, so that the server tells it from the person's other
// pages: the phone still in view is not away because the laptop's tab went
// (review 21f1e0c B38-7)
const page = Math.random().toString(36).slice(2, 12) + Date.now().toString(36)

function send(p: string, away: boolean) {
  // keepalive: the last word of a page that is closing still goes
  void fetch('/api/v1' + p, {
    method: 'POST', credentials: 'same-origin', keepalive: true,
    // X-Session as api() sends it: with a platform sign-in and a store's in
    // one browser, the server otherwise took the store's, and the platform
    // looking at a store lit that store's "店员在线" (review 21f1e0c F10a-13)
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'Content-Type': 'application/json' },
    body: JSON.stringify(away ? { away: true, page } : { page }),
  }).then(r => { if (r.status === 401 || r.status === 403 || r.status === 404) refused = p }, () => {})
}

// now: also where another request says it every so often (at the start, and
// after another page of the person's said "away")
function beat(now = false) {
  window.clearTimeout(timer)
  if (!path || path === refused || document.visibilityState !== 'visible') return
  if (!carried || now) send(path, false)
  if (!carried) timer = window.setTimeout(() => beat(), EVERY)
}

// Another tab of the same person may still be in view: a tab that goes away
// tells the others, and one in view says "here" again a moment later, after
// the "away" has landed.
const tabs = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('hippo-here') : null
if (tabs) tabs.onmessage = e => { if (e.data === path) window.setTimeout(() => beat(true), 1500) }

function away() {
  window.clearTimeout(timer)
  if (path && path !== refused) { send(path, true); tabs?.postMessage(path) }
}

// keepHere keeps saying that this page's person is here, at the address of
// their kind (the customer, a store's back office, the workbench, the
// platform), while the page is in view; null stops (and says away). With
// `by`, a request the page makes now and then anyway says it (hereAs): this
// only starts and ends it.
export function keepHere(p: string | null, by = false) {
  window.clearTimeout(dropping)
  if (p === path) return
  if (path && path !== refused) { send(path, true); tabs?.postMessage(path) }
  path = p
  carried = by
  refused = ''
  if (!wired && typeof document !== 'undefined') {
    wired = true
    document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') beat(); else away() })
    window.addEventListener('pagehide', away)
    window.addEventListener('pageshow', () => beat(true))
  }
  beat(true)
}

// dropHere stops what keepHere(p) started, unless another page's part took
// over since. It waits a moment: the next page may keep the same address (the
// workbench, then an order's chat with the customer), and then nothing goes
// away; an "away" and a "here" sent together could arrive the wrong way round.
export function dropHere(p: string) {
  if (path !== p) return
  window.clearTimeout(dropping)
  dropping = window.setTimeout(() => { if (path === p) keepHere(null) }, 1000)
}

// hereAs is the header with which another request says that this page is here,
// at the address keepHere keeps; none while the page is out of view.
export function hereAs(p: string): Record<string, string> {
  return p === path && p !== refused && document.visibilityState === 'visible' ? { 'X-Here': page } : {}
}
