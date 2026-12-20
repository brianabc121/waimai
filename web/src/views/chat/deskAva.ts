// The store's message pages (deskpage.css .dk-*): how a person and an order
// look in a list. A customer keeps one colour, picked from their id, so two
// customers with no name still look different; one with no name shows the
// last two digits of their phone (docs/mockups/customer-messages-screens).
import { t } from '../../i18n'

const COLOURS = ['#b5532a', '#2f6b4f', '#7a4a8c', '#3b5b8c', '#9a6a1c', '#a8456b', '#4f6b7a', '#8a4b2e']

export function avaColour(id: number | undefined): string {
  return COLOURS[Math.abs(id ?? 0) % COLOURS.length]
}

// The first letter of the name, or the last two digits of the phone; digits: show them smaller.
export function avaText(name: string | undefined, tail: string | undefined): { text: string; digits: boolean } {
  const first = [...(name ?? '').trim()][0]
  if (first) return { text: first.toUpperCase(), digits: false }
  return { text: (tail ?? '').slice(-2) || '?', digits: true }
}

// An order's state in a few words, as the store says it (the customer's
// wording, "已打包，等待骑手取餐", is too long for a list).
const SHORT: Record<string, string> = {
  pending_acceptance: 'a.pending', awaiting_rider: 'f.awaiting_handoff', rider_arrived: 'f.arrived',
  ready_for_pickup: 'f.awaiting_pickup', delivery_failed: 'f.delivery_failed', rejected: 'a.rejected',
}
export const orderShort = (status: string) => t(SHORT[status] ?? 's.' + status)

// done: green; gone: grey; bad: red; under way: amber
export function orderTone(status: string): '' | 'done' | 'gone' | 'bad' {
  if (status === 'delivered' || status === 'picked_up' || status === 'completed') return 'done'
  if (status === 'cancelled' || status === 'rejected') return 'gone'
  if (status === 'delivery_failed') return 'bad'
  return ''
}
