// An outside courier booked first and handed the bag when it comes (docs/COURIER_PICKUP_DESIGN.md): what the desk,
// the order page and the hand-over sheet say of it. The page adds up no money (PS1): the amounts are the order's.
import { money, t } from './i18n'
import type { CourierJob, Order } from './types'
import './dispatch'

// packed and the courier not here after this long: the card and the strip turn yellow, nothing rings (§4, Q7)
export const COURIER_LATE_MIN = 15

export const booked = (j: CourierJob | null | undefined): boolean => !!j && j.status === 'booked'
// the bag is ready to go: packed, or a failed delivery back at the store (SB2)
export const packed = (o: Order) => o.fulfillment_status === 'awaiting_handoff' || o.fulfillment_status === 'delivery_failed'
// what the courier hands the store at the counter, in cash as the board shows it (PS5, LQ4); 0: paid
export const courierDue = (o: Order) => o.payment_status === 'paid' ? 0 : Math.max(0, o.cash_due ?? o.due ?? 0)

const mins = (iso: string | null | undefined, now: number) => iso ? Math.max(0, Math.floor((now - new Date(iso).getTime()) / 60000)) : 0
// how long since it was called, and since the bag was packed with the courier not here yet
export const calledMins = (j: CourierJob, now: number) => mins(j.created_at, now)
export const packedMins = (o: Order, now: number) => packed(o) ? mins(o.packed_at, now) : 0
export const courierLate = (o: Order, j: CourierJob | null | undefined, now: number) =>
  booked(j) && packed(o) && !!o.packed_at && packedMins(o, now) >= COURIER_LATE_MIN

// "跑腿费 ₱90 · 店付现金"; the fee left out: who pays alone, when not the store's cash
export function feeText(j: CourierJob) {
  const by = t('dsp.cr.fee_by.' + (j.fee_by || 'store_cash'))
  if (j.fee > 0) return t('dsp.cr.fee_line', { s: money(j.fee, j.currency), by })
  return j.fee_by && j.fee_by !== 'store_cash' ? by : ''
}
