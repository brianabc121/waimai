// What the pages of a 商家拼单 work out of what the server gives them
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md), with no other imports, so that the
// tests can load it as it is.

// runShort is what a run still needs to go ahead at its deadline (SJ7): so
// many orders or so much of goods more; null when it needs nothing more. It
// goes by the orders that count then (counted): of a run paid first, one
// nobody paid does not (SJ47; review d70f746 F19-6).
export function runShort(r: { need_orders?: number | null; need_amount?: number | null; counted: number; counted_goods: number }):
  { orders?: number; amount?: number } | null {
  if (r.need_orders && r.counted < r.need_orders) return { orders: r.need_orders - r.counted }
  if (r.need_amount && r.counted_goods < r.need_amount) return { amount: r.need_amount - r.counted_goods }
  return null
}

// bagPay is what a bag's label says of the money: paid; take it at the
// door; and of a run paid first, nothing to take there: the transfer is
// being checked, or there is none yet (SJ44; review d70f746 F19-5).
export function bagPay(pay: 'any' | 'first', o: { paid: boolean; claim?: { status: string } }): 'paid' | 'take' | 'checking' | 'unpaid' {
  if (o.paid) return 'paid'
  if (pay !== 'first') return 'take'
  return o.claim?.status === 'submitted' ? 'checking' : 'unpaid'
}

// claimWaits says the transfer being looked at is still the one the order
// waits on: not answered by someone else, nor another sent since (review
// d70f746 F19-3).
export function claimWaits(orders: { order_id: number; claim?: { id: number; status: string } }[], orderId: number, claimId: number): boolean {
  const c = orders.find(o => o.order_id === orderId)?.claim
  return !!c && c.id === claimId && c.status === 'submitted'
}
