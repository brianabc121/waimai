// An ad's card in the mall (docs/MALL_ADS_DESIGN.md §5.3, §11, mockup 01):
// the same card as any store's, marked “广告 ⓘ”, with why it is there. The
// card carries the token the server signed when it put the card at its
// place; a card seen (at least half on the screen for a second) and a card
// opened send it back, nothing else about the customer but this browser's
// own random mark (TG27, TG32; who it was is the server's to tell from the
// sign-in). Nothing here works out a price: the token holds the server's.
import type { Directive } from 'vue'
import { extend } from './i18n'
import { deviceID } from './postStats'

const headers = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }
// keepalive: it still goes out when the page closes or the store's page opens
function send(path: string, body: unknown) {
  void fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin', keepalive: true, headers, body: JSON.stringify(body) })
    .catch(() => { /* a lost mark is only a number; a lost click is not charged */ })
}

// the cards seen, a few at a time; once a card (the server counts a token once too)
const queue: string[] = []
const seen = new Set<string>()
let timer: ReturnType<typeof setTimeout> | undefined
export function adSeen(token: string) {
  if (!token || seen.has(token)) return
  seen.add(token)
  queue.push(token)
  if (queue.length >= 20) flushSeen()
  else if (!timer) timer = setTimeout(flushSeen, 3000)
}
export function flushSeen() {
  if (timer) { clearTimeout(timer); timer = undefined }
  if (!queue.length) return
  send('/mall/tg/shows', { tokens: queue.splice(0, 100) })
}
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') flushSeen() })
}

// what a customer reports an ad for (docs/MALL_ADS_DESIGN.md §18.6): here, with
// the card, so the mall does not load the back office's ads texts (tg.ts)
export const TG_REPORT_REASONS = ['wrong', 'misleading', 'offensive', 'other'] as const

// a card opened: what it was seen with goes first, then the click
export function adOpened(token: string) {
  if (!token) return
  adSeen(token)
  flushSeen()
  send('/mall/tg/click', { token, device: deviceID() })
}

// v-ad-seen="token" on the card: half on the screen for a second
const watched = new WeakMap<Element, { token: string; t?: ReturnType<typeof setTimeout> }>()
let observer: IntersectionObserver | undefined
function watch(): IntersectionObserver | undefined {
  if (observer || typeof IntersectionObserver === 'undefined') return observer
  observer = new IntersectionObserver(entries => {
    for (const e of entries) {
      const w = watched.get(e.target)
      if (!w) continue
      if (e.isIntersecting) {
        if (!w.t) w.t = setTimeout(() => { adSeen(w.token); observer?.unobserve(e.target); watched.delete(e.target) }, 1000)
      } else if (w.t) { clearTimeout(w.t); w.t = undefined }
    }
  }, { threshold: 0.5 })
  return observer
}
export function watchAd(el: Element, token: string) {
  const o = watch()
  if (!o || !token) return
  const was = watched.get(el)
  if (was?.token === token) return
  if (was?.t) clearTimeout(was.t)
  watched.set(el, { token })
  o.unobserve(el)
  o.observe(el)
}
export function unwatchAd(el: Element) {
  const w = watched.get(el)
  if (w?.t) clearTimeout(w.t)
  watched.delete(el)
  observer?.unobserve(el)
}

// v-ad-seen="token" on an ad's card (StoreCard, the in-store services list)
export const vAdSeen: Directive<Element, string | undefined> = {
  mounted(el, b) { if (b.value) watchAd(el, b.value) },
  updated(el, b) { if (b.value) watchAd(el, b.value); else unwatchAd(el) },
  unmounted(el) { unwatchAd(el) },
}

// an ad in the plaza's lists (docs/LISTING_ADS_DESIGN.md §5.3): the card of
// a home, a directory entry or a thing for sale, marked; kind is where it
// was bought (homes_rent, homes_sale, homes_biz, yp, market), by the store
// that pays for it, or by the person who listed it (person, 推一推)
export interface ListingAd { token: string; kind: string; by?: string; person?: boolean }

// The next page of a list with ads (TG66, TG67): a card that came up as an ad
// from further down is not shown again where it naturally is; the codes of
// the ads shown so far go with the next ask, so they do not take a place again.
// A list whose cards are known by their number (二手) says which one is which.
export function adMore<T extends { code: string }>(had: T[], got: T[]): T[] { return adMoreBy(had, got, x => x.code) }
export function adMoreBy<T>(had: T[], got: T[], key: (x: T) => string | number): T[] {
  const have = new Set(had.map(key))
  return [...had, ...got.filter(x => !have.has(key(x)))]
}
export const adSeenCodes = (list: { code: string; ad?: unknown }[] | null | undefined) => adSeenBy(list, x => x.code)
export const adSeenBy = <T extends { ad?: unknown }>(list: T[] | null | undefined, key: (x: T) => string | number) =>
  (list ?? []).filter(x => x.ad).map(key).slice(-60).join(',') || undefined

// the card's own texts; the box's (why, report) are in AdWhy.vue, which
// the mall loads only when the ⓘ is tapped
extend({
  'tg.ad.label': ['广告', 'Ad'],
  'tg.ad.why': ['为什么看到这个广告', 'Why you see this ad'],
})

