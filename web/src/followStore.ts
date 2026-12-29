// Following a store and reading its followers (docs/FOLLOW_DESIGN.md GS3):
// the two calls a store's own page makes when it opens and when its button
// is pressed. They are apart from follows.ts so that the store's page, the
// first thing most customers load, does not bring the plaza's module and
// every text of following along with them (e2e/pageweight.json); what else
// that page needs of following it asks for when it is needed.
import { reactive } from 'vue'
import { del, get, put } from './api'
import { extend } from './i18n'
import type { FollowSource, FollowState, StoreFollow } from './follows'

const enc = encodeURIComponent

// 关注礼 (docs/FOLLOW_DESIGN.md GS77): the store's coupon for a new follower.
// Its texts are here and not with the other coupon texts in coupons.ts, which
// the mall's home downloads too: only a store's page shows them.
extend({
  'cb.fg.name': ['关注礼', 'Follower gift'], 'cb.fg.hint': ['关注店铺就送', 'Yours for following'], 'cb.fg.btn': ['关注领取', 'Follow & claim'],
  'cb.fg.got': ['已关注，关注礼已放进“我的优惠”，下单时自动使用', 'Following. The gift is in “My offers” and applies by itself at checkout'],
  'cb.fg.none': ['已关注。关注礼今天送完了，或者你以前领过', 'Following. Today’s gifts are gone, or you had one before'],
  'cb.fg.toast': ['已关注，店铺送你一张券：{c}', 'Following. The store gave you a coupon: {c}'],
})

// How many times the reader followed, let go, starred or took off a follower
// in this visit, on whichever page: a page kept alive ("关注") that finds it
// moved reads its list again (review bea0966 F30a-4, F30a-5).
export const followMoves = reactive({ n: 0 })
export const moved = <T>(done: T): T => { followMoves.n++; return done }

// A page opened from its shared link or poster says so in its address
// (?via=link, put there by shareLink), and a follow there is counted as
// "分享链接" (GS14, GS79; review bea0966 F30a-15). It holds for the visit:
// who scans a poster signs in first and comes back by the plain address.
export const VIA = 'via=link'
export const shareLink = (url: string) => url + (url.includes('?') ? '&' : '?') + VIA
export function openedByLink(id: string): boolean {
  const key = 'hm.via.' + id
  try {
    if (new URLSearchParams(location.search).get('via') === 'link') sessionStorage.setItem(key, '1')
    return sessionStorage.getItem(key) === '1'
  } catch { return false }
}

// post: the post the button is on (a follow from a post counts for its heat)
export const followStore = (slug: string, on: boolean, source: FollowSource = '', post = 0) =>
  (on ? put<FollowState>(`/customer/favorites/${enc(slug)}${source ? `?source=${source}${source === 'post' && post > 0 ? `&post=${post}` : ''}` : ''}`, {}) : del<FollowState>(`/customer/favorites/${enc(slug)}`)).then(moved)
// a store's followers, which anyone sees, and whether the reader follows it
export const storeFollow = (slug: string) => get<StoreFollow>(`/customer/favorites/${enc(slug)}`)
