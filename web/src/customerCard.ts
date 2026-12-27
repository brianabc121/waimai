// A store tapping a customer's picture (docs/PROFILE_MOMENTS_DESIGN.md §8):
// what the store knew of them, their community page as anyone sees it, and
// what they did about this store; opened only from a conversation, the
// fans' group, an order, a rider's conversation or the list of its followers
// (from and ref say which).
import { get } from './api'
import { locale } from './i18n'
import type { FeedPost } from './posts'
import type { OpsTag } from './ops'
import type { MomentThumb } from './profile'

// fan: from the store's list of followers (docs/FOLLOW_DESIGN.md GS70)
export type CardFrom = 'chat' | 'group' | 'order' | 'rider' | 'fan'

export interface ShopKnows {
  name: string; phone_tail?: string; orders: number; going: number; first_at?: string; last_at?: string
  joined_at?: string; source?: string; brand_orders?: number
}
export interface ShopOurs { shown: number; reviews: number; comments: number }
// why: none (no community name), off (they keep their posts from stores),
// limit (the store opened 500 customers today); hidden: a page kept to themselves
export interface CustomerCardData {
  customer_id: number; store: ShopKnows; why?: 'none' | 'off' | 'limit'
  handle?: string; nickname?: string; avatar?: boolean; city?: string; bio?: string; cover?: string
  hidden?: boolean; visibility?: 'month'; posts: number; thumbs: MomentThumb[]; ours: ShopOurs
  // an account of the platform (docs/OPS_API_DESIGN.md YY51): the store is always told, whatever its label
  ops?: OpsTag
}
export interface ShopComment { id: number; post_id: number; post: string; body: string; at: string }
export interface ShopReview { id: number; rating: number; comment: string; order_no: string; at: string }
export interface CustomerMomentsData {
  why?: 'none' | 'off' | 'limit'; hidden?: boolean; posts: FeedPost[]; more: boolean; comments: ShopComment[]; reviews: ShopReview[]
}

const q = (from: CardFrom, ref: number) => `from=${from}&ref=${ref}&lang=${encodeURIComponent(locale.value)}`
// cid 0 from an order: the order popup knows the order, not who placed it
export const customerCard = (bid: number, cid: number, from: CardFrom, ref = 0) =>
  get<CustomerCardData>(from === 'order' && !cid ? `/merchant/branches/${bid}/orders/${ref}/customer-card`
    : `/merchant/branches/${bid}/customer-card/${cid}?${q(from, ref)}`)
export const customerMoments = (bid: number, cid: number, from: CardFrom, ref: number, ours: boolean, offset = 0) =>
  get<CustomerMomentsData>(`/merchant/branches/${bid}/customer-card/${cid}/posts?${q(from, ref)}&offset=${offset}` + (ours ? '&only=ours' : ''))
