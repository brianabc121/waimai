// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.2, rule LQ14
// of docs/PRICING_CHECK.md): how the change of a note is given, worked out on
// the page the way the server does (internal/pricing ChangeSplit, NotesUpTo;
// internal/app ChangeRule.plan and changeAtDoor), kept apart from the strings
// so that it can be tested on its own. The server works it out again and
// refuses what does not hold; amounts are in cents.

export type ChangeTo = 'cash' | 'credit' | 'notes'

// The rule of a store for a customer, as the server gives it (app.ChangeRule):
// room is what the customer may still hold (none: no cap), last how they had
// their change the last time, cash_unit and cash_mode how cash is rounded at
// the store's door (0: not rounded). up_to: the store turned the switch off
// after this way was chosen for the order: not allowed any more, yet it and
// what stores less may still be chosen, nothing that stores more (§4.11).
export interface ChangeRule {
  allowed: boolean; why?: string; max: number; notes: number[]; room?: number | null; last?: string
  cash_unit: number; cash_mode?: string; up_to?: string
}

// How the change of an order paid at the door is given (app.TenderChange). Once taken: agreed says the door stored
// more than the customer chose, on their yes there; fixed that the store corrected what the rider wrote down;
// dispute_open that the customer may still say it is not right, disputed_at when they did, dispute_done (with
// dispute_note) what the store found (§4.9, §4.10).
export interface TenderChange {
  to: ChangeTo; rule?: ChangeRule; why?: string; given?: number; back: number; store: number; done: boolean
  agreed?: boolean; fixed?: boolean; dispute_open?: boolean; disputed_at?: string; dispute_done?: boolean; dispute_note?: string
}

// how far the notes are tried one amount at a time, as the server
const NOTES_DP = 1_000_000

// notesFar is notesUpTo where the biggest note is too big to try the amounts
// one by one, as the server does it (review bea0966 B01…B08-2): for every
// remainder by the smallest note, the least the others make with it; where
// the smallest is itself too big, how many of each, the biggest first.
function notesFar(units: number, ns: number[]): number {
  const lo = ns[0]
  if (lo > NOTES_DP) {
    let best = 0, tries = NOTES_DP
    const go = (i: number, got: number) => {
      const n = ns[i]
      if (!i) { best = Math.max(best, got + Math.floor((units - got) / n) * n); tries--; return }
      for (let k = Math.floor((units - got) / n); k >= 0 && best < units && tries > 0; k--) go(i - 1, got + k * n)
    }
    go(ns.length - 1, 0)
    return best
  }
  const least = new Float64Array(lo).fill(Infinity)
  least[0] = 0
  const gcd = (a: number, b: number): number => (b ? gcd(b, a % b) : a)
  for (const n of ns.slice(1)) {
    const apart = gcd(lo, n)
    for (let start = 0; start < apart; start++) {
      // each cycle of the remainders twice: the second time from its least
      for (let r = start, i = 0; i < 2 * (lo / apart); i++) {
        const next = (r + n) % lo, at = least[r] + n
        if (at <= units && at < least[next]) least[next] = at
        r = next
      }
    }
  }
  let best = 0
  for (const at of least) if (at <= units) best = Math.max(best, units - (units - at) % lo)
  return best
}

// notesUpTo is the most that can be given in the notes (each as many times as
// wanted) without going over amount: ₱137 in notes of ₱50 and up is ₱100,
// S$3.30 in notes of S$2 and S$5 is S$2, ¥620 in notes of ¥1,000 and up is 0.
export function notesUpTo(amount: number, notes: readonly number[]): number {
  const ns = notes.filter(n => n > 0 && n <= amount).sort((a, b) => a - b)
  if (amount <= 0 || !ns.length) return 0
  const gcd = (a: number, b: number): number => (b ? gcd(b, a % b) : a)
  const g = ns.reduce(gcd)
  let units = Math.floor(amount / g)
  const lo = ns[0] / g, hi = ns[ns.length - 1] / g
  // from (lo−1)(hi−1) units up, every whole number of units is made
  if (lo === 1 || Math.floor(units / (hi - 1)) >= lo - 1) return units * g
  if (hi > NOTES_DP) return notesFar(units, ns.map(n => n / g)) * g
  let base = 0
  if (units > NOTES_DP) {
    const k = Math.floor((units - NOTES_DP) / hi) + 1
    base = k * hi; units -= k * hi
  }
  const can = new Uint8Array(units + 1)
  can[0] = 1
  let best = 0
  for (let u = 1; u <= units; u++) {
    for (const n of ns) {
      const s = n / g
      if (s <= u && can[u - s]) { can[u] = 1; best = u; break }
    }
  }
  return (base + best) * g
}

// changeSplit: back is what the rider gives back in cash, store what goes
// into the balance. cash: all back; credit: all stored; notes: the most the
// notes make of it back, the rest stored. ₱570 → notes (₱50 and up) 550, 20.
export function changeSplit(change: number, to: string, notes: readonly number[]): { back: number; store: number } {
  if (change <= 0) return { back: 0, store: 0 }
  if (to === 'credit') return { back: 0, store: change }
  if (to === 'notes') { const back = notesUpTo(change, notes); return { back, store: change - back } }
  return { back: change, store: 0 }
}

// Why a way cannot be done: the server's codes. CHANGE_OFF comes with why
// (country, store, new_store, frozen, customer, cap, notes), CHANGE_TOO_BIG
// with max, STORED_CAP with room, CHANGE_NOT_ASKED when the door would store
// more than the customer chose.
export interface ChangePlan {
  back: number; store: number
  err?: 'CHANGE_OFF' | 'CHANGE_TOO_BIG' | 'STORED_CAP' | 'CHANGE_NOT_ASKED'; why?: string; max?: number; room?: number
}

// changePlan works out how change is given the way to under the rule
// (ChangeRule.plan): when it cannot, back is all of it and err says why.
export function changePlan(rule: ChangeRule | null | undefined, to: string, change: number): ChangePlan {
  if (change <= 0) return { back: 0, store: 0 }
  if (to !== 'credit' && to !== 'notes') return { back: change, store: 0 }
  if (!rule || (!rule.allowed && !rule.up_to)) return { back: change, store: 0, err: 'CHANGE_OFF', why: rule?.why || 'country' }
  if (to === 'notes' && !rule.notes.length) return { back: change, store: 0, err: 'CHANGE_OFF', why: 'notes' }
  if (rule.up_to && storesMore(to, rule.up_to)) return { back: change, store: 0, err: 'CHANGE_OFF', why: 'store' }
  const { back, store } = changeSplit(change, to, rule.notes)
  if (store > rule.max) return { back: change, store: 0, err: 'CHANGE_TOO_BIG', max: rule.max }
  if (rule.room != null && store > rule.room) return { back: change, store: 0, err: 'STORED_CAP', room: rule.room }
  return { back, store }
}

// wayOut is what a way comes to by the rule's notes, also one that cannot be
// done now: its button named the whole change, and the way by notes read
// like a second "keep it all" (review d70f746 F18-17).
export const wayOut = (to: string, change: number, rule: ChangeRule | null | undefined) => changeSplit(change, to, rule?.notes ?? [])

const RANK: Record<string, number> = { cash: 0, notes: 1, credit: 2 }
// storesMore: giving the change the way to stores more than the way chosen
// (the door may not, without the customer saying yes)
export const storesMore = (to: string, chosen: string) => (RANK[to] ?? 0) > (RANK[chosen] ?? 0)

// The door (changeAtDoor): the customer handed over given for due. kept is
// the cash that is the order's (no more than what is due), change what is
// over; to the way it is given: the way the customer chose when they ordered,
// or doorTo when the rider gives it another way. A way that stores no more is
// the rider's to give, under the rule the customer chose by (rule). One that
// stores more needs the customer's yes at the door (yes): a new choice, under
// the rule for new choices (doorRule, where the store's switch counts);
// agreed says the plan rests on that yes (not when there is no change).
export interface DoorPlan extends ChangePlan { kept: number; change: number; to: ChangeTo; agreed?: boolean }
export function planAtDoor(given: number, due: number, chosen: string | null | undefined, doorTo: string | null | undefined,
  rule: ChangeRule | null | undefined, yes = false, doorRule?: ChangeRule | null): DoorPlan {
  const was = (chosen && chosen in RANK ? chosen : 'cash') as ChangeTo
  const to = (doorTo && doorTo in RANK ? doorTo : was) as ChangeTo
  const kept = Math.max(0, Math.min(given, due)), change = Math.max(0, given - due)
  if (!storesMore(to, was)) return { kept, change, to, ...changePlan(rule, to, change) }
  if (!yes) return { kept, change, to, back: change, store: 0, err: 'CHANGE_NOT_ASKED' }
  return { kept, change, to, agreed: change > 0, ...changePlan(doorRule, to, change) }
}

// doorPlans are the doors of several orders confirmed in one go (the desk's
// sheet of a rider back at the store), one after another as the server books
// them: what one order puts into a customer's balance is room the next order
// of the same customer (who) no longer has. Each order's rule says the room
// as it stood before any of them, so two orders that fit one by one could
// together be over the most a customer may hold, and the whole sheet was
// refused (review d70f746 F14-2).
export interface DoorOrder { who: string; given: number; due: number; chosen?: string | null; rule?: ChangeRule | null }
export function doorPlans(orders: readonly DoorOrder[]): DoorPlan[] {
  const put = new Map<string, number>()
  return orders.map(o => {
    const before = put.get(o.who) ?? 0
    const rule = o.rule && o.rule.room != null && before > 0 ? { ...o.rule, room: Math.max(0, o.rule.room - before) } : o.rule
    const p = planAtDoor(o.given, o.due, o.chosen, '', rule)
    if (!p.err && p.store > 0) put.set(o.who, before + p.store)
    return p
  })
}

// changeChoices are the ways the checkout page offers for change of a note:
// cash always; credit and notes with what each comes to, or why not. notes
// is left out when the country's notes make none of it or all of it (the
// same as cash or as credit: nothing to choose), and so is what stores more
// than the way kept once the store turned the switch off (up_to).
export interface ChangeChoice extends ChangePlan { to: ChangeTo }
export function changeChoices(change: number, rule: ChangeRule | null | undefined): ChangeChoice[] {
  if (change <= 0 || !rule || (!rule.allowed && !rule.up_to)) return []
  const out: ChangeChoice[] = [{ to: 'cash', back: change, store: 0 }]
  if (!rule.up_to || !storesMore('credit', rule.up_to)) out.push({ to: 'credit', ...changePlan(rule, 'credit', change) })
  if (rule.notes.length) {
    const n = changeSplit(change, 'notes', rule.notes)
    if (n.back > 0 && n.store > 0) out.push({ to: 'notes', ...changePlan(rule, 'notes', change) })
  }
  return out
}
