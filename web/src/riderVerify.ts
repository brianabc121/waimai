// An order given to a rider is theirs at once and waits for them to type the
// last 3 digits of its ticket, which is the departure
// (docs/RIDER_VERIFY_DESIGN.md §6): how the dispatch desk and the orders page
// say so. Tested in tests/riderverify.test.mjs.
import { extend, t } from './i18n'
import type { Order } from './types'

extend({
  'vf.wait': ['等待骑手验证', 'Waiting for the rider to check the ticket'],
  'vf.wait_n': ['等待骑手验证 · {n} 分', 'Rider to check the ticket · {n} min'],
  'vf.short': ['等待验证', 'To check'],
  // a parcel, or an order back at the counter of a store that does not check
  'vf.collect': ['等待骑手取餐', 'Waiting for the rider'],
  'vf.collect_n': ['等待骑手取餐 · {n} 分', 'Waiting for the rider · {n} min'],
  'vf.for_rider': ['替骑手验证', 'Check for the rider'],
  'vf.sheet_t': ['替骑手验证 · {name}', 'Check for {name}'],
  'vf.seen': ['骑手已看', 'Seen by the rider'],
  'vf.unseen': ['骑手没看', 'Not seen by the rider'],
  'vf.given': ['{time} 派单', 'Given at {time}'],
  'vf.store_sees': ['店里照常看得到顾客信息；{name} 要输对小票后 3 位才看得到。', "The store sees the customer's details as ever; {name} does once the ticket's last 3 digits are typed right."],
})

// what it takes to say where an order is
export type Waits = Pick<Order, 'fulfillment_status' | 'kind' | 'order_type' | 'platform'> & { delivery?: Order['delivery'] }

// given to a rider of the store and still at the counter
export const withRider = (o: Waits) => o.fulfillment_status === 'awaiting_handoff' && o.delivery?.status === 'assigned'

// of those, the ones the rider has to check the ticket of: not a parcel, and
// not where the store switched the check off (checks: its setting)
export const toVerify = (o: Waits, checks = true) => withRider(o) && checks && o.kind !== 'parcel'

const mins = (iso: string | undefined, now: number) => iso ? Math.max(0, Math.floor((now - new Date(iso).getTime()) / 60000)) : 0

// "等待骑手验证 · 3 分", from when it was given
export const waitText = (o: Waits, now: number, checks = true) =>
  t(toVerify(o, checks) ? 'vf.wait_n' : 'vf.collect_n', { n: mins(o.delivery?.assigned_at, now) })
