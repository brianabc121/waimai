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

extend({
  'tg.ad.label': ['广告', 'Ad'],
  'tg.ad.why': ['为什么看到这个广告', 'Why you see this ad'],
  'tg.ad.why_1': ['这家店付费推广了“附近的店”。', 'This store pays to be shown among the stores near you.'],
  'tg.ad.why_search': ['这家店付费推广了“{w}”。', 'This store pays to be shown for “{w}”.'],
  'tg.ad.why_services': ['这家店付费推广了“到店服务”。', 'This store pays to be shown among in-store services.'],
  'tg.ad.why_2': ['广告按商家的出价和店铺质量（评分、点的人多不多、离你多远）排，只给能送到你这里、正在营业的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how far it is from you). Only stores that are open and deliver to you are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_2_search': ['广告按商家的出价和店铺质量（评分、点的人多不多、和你搜的有多相关）排，只给能送到你这里、正在营业的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how well it fits what you searched). Only stores that are open and deliver to you are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_2_services': ['广告按商家的出价和店铺质量（评分、点的人多不多、离你多远）排，只给今天或明天约得到的店，不按你的个人资料投。',
    'Ads are ranked by what the store bids and how good it is (its rating, how often people tap it, how far it is from you). Only stores you can book today or tomorrow are shown, and nothing about you is used to pick them.'],
  'tg.ad.why_3': ['每页广告不超过两成，其他店照综合排序。点进去的价钱、活动、配送费都和自己找进来的一样。',
    'Ads are at most one in five on a page; the other stores keep their usual order. Prices, offers and delivery fees are the same as when you find the store yourself.'],
  'tg.ad.why_3_search': ['广告不超过三成，其他店照搜索结果的顺序。点进去的价钱、活动、配送费都和自己找进来的一样。',
    'Ads are at most three in ten; the other stores keep the order of the results. Prices, offers and delivery fees are the same as when you find the store yourself.'],
  'tg.ad.why_3_services': ['每页广告不超过两成，其他店照离你远近排。点进去的价钱、活动都和自己找进来的一样。',
    'Ads are at most one in five on a page; the other stores keep their order by distance. Prices and offers are the same as when you find the store yourself.'],
  'tg.ad.why_4': ['评分和评价不能花钱买。', 'Ratings and reviews cannot be bought.'],
  'tg.ad.ok': ['知道了', 'Got it'],
})

// reporting an ad's card (§11, §18.6 point 2): what is wrong with it; the
// platform reads it with the card's place, never with who sent it
extend({
  'tg.ad.report': ['举报这个广告', 'Report this ad'],
  'tg.ad.rp.title': ['这个广告有什么问题？', 'What is wrong with this ad?'],
  'tg.ad.rp.wrong': ['店铺和广告上写的不符', 'The store is not what the ad says'],
  'tg.ad.rp.misleading': ['误导人（价格、优惠、配送费写得不对）', 'It misleads (price, offers or delivery fee wrong)'],
  'tg.ad.rp.offensive': ['让人不舒服', 'It is offensive'],
  'tg.ad.rp.other': ['其他', 'Something else'],
  'tg.ad.rp.detail': ['补充说明（可不填，最多 500 字）', 'More about it (optional, up to 500 characters)'],
  'tg.ad.rp.send': ['提交', 'Send'],
  'tg.ad.rp.back': ['返回', 'Back'],
  'tg.ad.rp.thanks': ['谢谢，平台会看这条举报。', 'Thank you: the platform will look at it.'],
  'tg.ad.rp.pick': ['选一个原因', 'Choose a reason'],
  'tg.ad.rp.old': ['这个广告已经过了很久，刷新页面再举报', 'This ad was shown too long ago: reload the page and report it again'],
  'tg.e.TG_REPORTED': ['你今天已经举报过这个广告了', 'You reported this ad today already'],
})
