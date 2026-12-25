// Following a store and reading its followers (docs/FOLLOW_DESIGN.md GS3):
// the two calls a store's own page makes when it opens and when its button
// is pressed. They are apart from follows.ts so that the store's page, the
// first thing most customers load, does not bring the plaza's module and
// every text of following along with them (e2e/pageweight.json); what else
// that page needs of following it asks for when it is needed.
import { del, get, put } from './api'
import type { FollowSource, FollowState, StoreFollow } from './follows'

const enc = encodeURIComponent

export const followStore = (slug: string, on: boolean, source: FollowSource = '') =>
  on ? put<FollowState>(`/customer/favorites/${enc(slug)}${source ? `?source=${source}` : ''}`, {}) : del<FollowState>(`/customer/favorites/${enc(slug)}`)
// a store's followers, which anyone sees, and whether the reader follows it
export const storeFollow = (slug: string) => get<StoreFollow>(`/customer/favorites/${enc(slug)}`)
