// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): before a delivery of the
// store's own leaves, the rider types the last 3 digits of the order number,
// printed big on the bag's ticket. No Vue and no network in here, so that it
// is tested on its own (tests/handoffcheck.test.mjs); the texts are in
// handoffWords.ts.
import { ORDER_NO_LEN, orderNoDigits, orderNoText } from './orderNo.ts'

// what the 3 boxes hold of what was typed: digits of any script read as
// 0–9 (orderNoDigits), anything else left out, at most 3
export function typedDigits(s: string): string {
  let out = ''
  for (const ch of s) {
    const d = orderNoDigits(ch)
    if (d.length === 1) out += d
  }
  return out.slice(0, 3)
}

// FNV-1a over the text, 32 bits, as 8 hex digits: internal/app checkHash
export function fnv1a(s: string): string {
  let h = 0x811c9dc5
  for (const b of new TextEncoder().encode(s)) {
    h ^= b
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h.toString(16).padStart(8, '0')
}

// Whether 3 digits are those the server's print was made of (Q9): the phone
// checks them so without signal. "salt.hash".
export function printOk(print: string | undefined, digits: string): boolean {
  const [salt, hash] = (print ?? '').split('.')
  return !!salt && !!hash && digits.length === 3 && fnv1a(salt + digits) === hash
}

// The order number on the ticket of a delivery the store's riders take
// (§4.1): the first 17 digits in their groups and the last 3, printed big.
// null for an order whose ticket keeps it small at the bottom: pickup,
// dine-in, a platform's rider's, a parcel.
export interface TicketOrder { order_no?: string; kind?: string; service_type: string; order_type?: string; platform?: { pickup?: string } | null }
export function ticketCheckNo(o: TicketOrder): { head: string; tail: string } | null {
  const no = o.order_no ?? ''
  if (no.length !== ORDER_NO_LEN || o.service_type !== 'delivery' || (o.kind && o.kind !== 'goods')) return null
  if (o.order_type === 'platform' && o.platform?.pickup === 'rider') return null
  const text = orderNoText(no)
  return { head: text.slice(0, text.length - 3), tail: no.slice(-3) }
}

// the rider's view of the number before it leaves (Q7): "20261218 123104 583···"
export function maskedNo(head: string): string {
  return head.length === ORDER_NO_LEN - 3 ? `${head.slice(0, 8)} ${head.slice(8, 14)} ${head.slice(14)}···` : ''
}

// how long until the wait is over (Q6): "0:48"
export function waitLeft(until: string | null | undefined, now: number): string {
  if (!until) return ''
  const s = Math.max(0, Math.ceil((new Date(until).getTime() - now) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

// An order the digits are of, by what the bag shows (internal/app HandoffOrder).
export interface HandoffOrder {
  task_id?: number; order_id?: number; public_no: string; day_seq?: number | null; seq_day?: string; seq_today?: boolean
  state?: 'rider' | 'none' | 'gone'; rider_name?: string; bags?: number
  // of a 商家拼单: its number, which its bag's label shows big ("拼单 07")
  run_no?: number
}
// What the server answers 3 digits with (internal/app HandoffCheckResult).
export interface HandoffCheckResult {
  ok: boolean; checked?: HandoffOrder; choose?: HandoffOrder[]; other?: HandoffOrder; fails: number; wait_until?: string
  // a try while waiting is not looked at
  waiting?: boolean
}
