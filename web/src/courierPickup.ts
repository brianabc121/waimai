// An outside courier booked first and handed the bag when it comes (docs/COURIER_PICKUP_DESIGN.md): what the desk,
// the order page and the hand-over sheet say of it. The page adds up no money (PS1): the amounts are the order's.
import { ApiError } from './api'
import { money, t } from './i18n'
import type { CourierJob, Order } from './types'
import './dispatch'
import './runTag'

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
// late from when it could be taken: packed and called, whichever came last. A bag packed an hour ago, or back from a
// failed delivery, was yellow the moment the courier was called (review 1184f67 F17-6)
export const courierLate = (o: Order, j: CourierJob | null | undefined, now: number) =>
  booked(j) && packed(o) && !!o.packed_at && Math.min(packedMins(o, now), calledMins(j!, now)) >= COURIER_LATE_MIN

// "跑腿费 ₱90 · 店付现金"; the fee left out: who pays alone, when not the store's cash
export function feeText(j: CourierJob) {
  const by = t('dsp.cr.fee_by.' + (j.fee_by || 'store_cash'))
  if (j.fee > 0) return t('dsp.cr.fee_line', { s: money(j.fee, j.currency), by })
  return j.fee_by && j.fee_by !== 'store_cash' ? by : ''
}

// Why the server refused what was tapped about a courier, in the page's language (review 1184f67 F17-13: nearly all of
// it was the server's English). What another desk wrote down meanwhile is said, not dropped.
export function courierError(e: unknown, o: Pick<Order, 'public_no' | 'currency'>): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const d = (e.details ?? {}) as Record<string, unknown>
  const s = (v: unknown) => money(Number(v ?? 0), o.currency)
  const no = o.public_no
  switch (e.code) {
    case 'AMOUNT_CHANGED': return t('dsp.bk.changed', { no })
    case 'COURIER_CHANGED': return t('dsp.cr.e.changed', { no })
    case 'COURIER_HANDED': return t('dsp.cr.e.handed', { no, s: String(d.service ?? ''), take: s(d.hand_over), fee: s(d.fee_cash) })
    case 'COURIER_ALREADY': {
      const who = [d.service, d.rider].filter(Boolean).join(' · ')
      const fee = Number(d.fee) > 0 ? t('dsp.cr.fee_line', { s: s(d.fee), by: t('dsp.cr.fee_by.' + (d.fee_by || 'store_cash')) }) : ''
      return t('dsp.cr.e.already', { no, s: [who, fee].filter(Boolean).join('，'), by: String(d.by || '—') })
    }
    case 'RUN_NOT_READY': return t('rk.wait', { n: Number(d.total ?? 0) - Number(d.ready ?? 0), ready: Number(d.ready ?? 0), total: Number(d.total ?? 0) })
    case 'ITEMS_NOT_READY': return t('dsp.cr.e.not_ready', { no })
    case 'HAS_RIDER': return t('dsp.cr.has_rider', { nos: no })
    case 'HAS_COURIER': return t('dsp.cr.not_pick')
    case 'NO_COURIER': return t('dsp.cr.e.none', { no })
    case 'COURIER_NOT_HANDED': return t('dsp.cr.e.not_handed', { no })
    case 'COURIER_FEE_PAID': return t('dsp.cr.e.fee_paid')
  }
  return e.message
}
