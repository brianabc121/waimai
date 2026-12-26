// Following a store and reading its followers (docs/FOLLOW_DESIGN.md GS3):
// the two calls a store's own page makes when it opens and when its button
// is pressed. They are apart from follows.ts so that the store's page, the
// first thing most customers load, does not bring the plaza's module and
// every text of following along with them (e2e/pageweight.json); what else
// that page needs of following it asks for when it is needed.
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

// post: the post the button is on (a follow from a post counts for its heat)
export const followStore = (slug: string, on: boolean, source: FollowSource = '', post = 0) =>
  on ? put<FollowState>(`/customer/favorites/${enc(slug)}${source ? `?source=${source}${source === 'post' && post > 0 ? `&post=${post}` : ''}` : ''}`, {}) : del<FollowState>(`/customer/favorites/${enc(slug)}`)
// a store's followers, which anyone sees, and whether the reader follows it
export const storeFollow = (slug: string) => get<StoreFollow>(`/customer/favorites/${enc(slug)}`)
