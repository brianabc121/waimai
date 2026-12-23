// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md): a delivery
// paid at the door with a note bigger than what is due may have its change
// put into the customer's balance at the store: all of it, or the notes back
// and the rest stored. The words of it for the customer, the rider and the
// desk; the sums are in changeSplit.ts (the same as the server's).
import { extend, money, t } from './i18n'
import { cashRound } from './cashKeys'
import type { ChangePlan, ChangeRule, TenderChange } from './changeSplit'

export * from './changeSplit'

extend({
  // the customer's checkout (mockup 01)
  'zl.ask': ['找零 {s} 怎么给你？', 'Your {s} change: how do you want it?'],
  'zl.cash': ['骑手找现金 {s}', 'The rider gives me {s} in cash'],
  'zl.credit': ['存进本店余额 {s}', 'Keep {s} as my balance at this store'],
  'zl.credit_sub': ['骑手不用找钱，下次下单自动抵扣', 'No change to count; it pays for your next order first'],
  'zl.notes': ['找纸币 {b}，零头 {s} 存余额', '{b} back in notes, the {s} left over kept as balance'],
  'zl.hint': ['余额只在{store}用，不过期，随时可以到店退现金。', 'The balance is for {store} only, never expires, and the store pays it back in cash whenever you ask.'],
  'zl.hint_chain': ['余额在{chain}全部 {n} 家门店都能用，不过期，随时可以到店退现金。', 'The balance is good at all {n} {chain} stores, never expires, and a store pays it back in cash whenever you ask.'],
  'zl.first': ['存进去的是你自己的钱，骑手会按你实际给的钱算。', 'It stays your money. It is worked out from what you really hand the rider.'],
  'zl.too_big': ['找零超过 {s}，只能找现金或找纸币', 'More than {s} of change: cash or notes back only'],
  'zl.cap': ['你在本店的余额最多还能存 {s}', 'Your balance here can take {s} more at most'],
  'zl.sum': ['给骑手 {g} · 存余额 {s}', 'Hand the rider {g} · {s} kept as balance'],
  'zl.err.CHANGE_OFF': ['这家店现在不能把找零存进余额，请改选“骑手找现金”', 'This store cannot keep change as balance right now. Please choose cash back.'],
  'zl.err.CHANGE_TOO_BIG': ['找零超过每单最多能存的 {s}，请换一种给法', 'That is more change than one order may keep ({s}). Please choose another way.'],
  'zl.err.STORED_CAP': ['你在本店的余额最多还能存 {s}，请换一种给法', 'Your balance here can take {s} more at most. Please choose another way.'],
  'zl.err.CHANGE_WAY_CLOSED': ['订单已经交给骑手了，请在门口跟骑手说', 'The order is with the rider now. Please tell the rider at the door.'],
  'zl.err.CHANGE_NOT_ASKED': ['顾客下单时没选存这么多，不能在门口替顾客改成存余额', 'The customer did not choose to keep this much: it cannot be changed to balance at the door.'],
  'zl.err.GIVEN_NEEDED': ['这单顾客选了找零存余额，请填顾客实际给了多少', 'This customer chose to keep the change as balance: enter what they really handed over.'],
  // the customer's order (mockup 02)
  'zl.o.label': ['找零', 'Change'],
  'zl.o.credit': ['你说用 {g} 付 · 找零 {s} 存进余额，骑手不用找钱', 'You pay with {g} · the {s} change is kept as balance, nothing to count'],
  'zl.o.notes': ['你说用 {g} 付 · 骑手找纸币 {b}，零头 {s} 存进余额', 'You pay with {g} · the rider gives {b} back in notes, {s} is kept as balance'],
  'zl.o.cash': ['你说用 {g} 付 · 骑手找现金 {s}', 'You pay with {g} · the rider gives {s} back in cash'],
  'zl.o.cannot': ['现在不能存进余额，骑手会找现金 {s}', 'It cannot be kept as balance right now: the rider gives {s} back in cash'],
  'zl.o.edit': ['改给法', 'Choose another way'],
  'zl.o.saved': ['改好了', 'Saved'],
  'zl.o.done': ['你给了 {g} · {s} 已存进余额', 'You handed over {g} · {s} is now in your balance'],
  'zl.o.done_back': ['你给了 {g} · 找回现金 {b} · {s} 已存进余额', 'You handed over {g} · {b} back in cash · {s} is now in your balance'],
  'zl.o.done_none': ['你给了 {g} · 找回现金 {b} · 没有存进余额', 'You handed over {g} · {b} back in cash · nothing kept as balance'],
  'zl.o.see': ['看余额', 'See balance'],
  'zl.me.note': ['货到付款时存进来的找零也在现金余额里，随时可以到店退现金。', 'Change you kept from cash-on-delivery orders is part of the cash balance: the store pays it back in cash whenever you ask.'],
  // the rider (mockup 04)
  'zl.r.credit': ['顾客用 {g} 付 · 找零 {s} 存余额，不用找钱', 'Pays with {g} · the {s} change goes to their balance: no change to give'],
  'zl.r.notes': ['顾客用 {g} 付 · 找 {b} 纸币，零头 {s} 存余额', 'Pays with {g} · give {b} back in notes, {s} goes to their balance'],
  'zl.r.cannot': ['顾客选了找零存余额，现在存不了，照常找现金', 'The customer chose to keep the change as balance, but it cannot be kept now: give change in cash as usual'],
  'zl.r.chosen_credit': ['顾客下单时选的：找零存进余额', 'Chosen when ordering: change kept as balance'],
  'zl.r.chosen_notes': ['顾客下单时选的：找纸币，零头存进余额', 'Chosen when ordering: notes back, the rest kept as balance'],
  'zl.r.plan_credit': ['不用找钱 · 存余额 {s}', 'No change to give · {s} to balance'],
  'zl.r.plan_notes': ['找 {b} · 存余额 {s}', 'Give {b} back · {s} to balance'],
  'zl.r.plan_cash': ['找现金 {b}（顾客当面改的）', 'Give {b} back in cash (changed at the door)'],
  'zl.r.way': ['顾客当面改主意了？', 'Customer changed their mind?'],
  'zl.r.to_chosen': ['按下单时选的', 'As chosen'],
  'zl.r.to_cash': ['改成找现金', 'Cash instead'],
  'zl.r.to_notes': ['找纸币、零头存', 'Notes back, keep the rest'],
  'zl.r.block.CHANGE_TOO_BIG': ['找零 {c} 超过这单最多能存的 {s}，存不了，请改成找现金', 'The {c} change is more than this order may keep ({s}). Give cash instead.'],
  'zl.r.block.CHANGE_OFF': ['现在不能存进余额，请改成找现金 {c}', 'It cannot be kept as balance now. Give {c} back in cash.'],
  // the desk: the dispatch board and the sheet of a rider back at the store (mockup 05)
  'zl.d.credit': ['找零存余额，不备零钱', 'Change goes to balance: none to carry'],
  'zl.d.store': ['存余额 {s}', '{s} to balance'],
  'zl.d.cannot': ['顾客选了存余额，现在存不了，按找现金备零钱', 'Chose to keep the change, but it cannot be kept now: carry change as for cash'],
  'zl.d.h_store': ['存余额', 'To balance'],
  'zl.d.given': ['顾客给了', 'Handed over'],
  'zl.d.owed': ['应交回 = 门口收 + 存余额 + 备零钱', 'To hand in = taken at the door + kept as balance + change carried'],
  'zl.d.done': ['顾客给了 {g} · 找现金 {b} · 存余额 {s}', 'Handed over {g} · {b} back in cash · {s} to balance'],
  // the books: reconciliation, the shift report, the balance pages
  'zl.rc.orders': ['订单现金', 'Order cash'],
  'zl.rc.change_in': ['找零存入（顾客的余额，不是营业额）', 'Change kept as balance (the customers\' money, not sales)'],
  'zl.rc.pending': ['找零存入未交回', 'Change kept, not handed in yet'],
  'zl.rc.stored': ['找零存入', 'Change kept as balance'],
  // the store's switch (pay settings, mockup 06)
  'zl.set': ['免找零：找零存进余额', 'Keep change as balance'],
  'zl.set_hint': ['顾客货到付款给大钞时，可以选把找零存进在本店的余额（每单最多 {s}）。存进来的是顾客的钱，顾客随时能到店退现金；对账单独列，不算营业额。关了以后，已经下单选了的照旧存。',
    'A customer paying a delivery with a big note may keep the change as balance at the store (up to {s} an order). It stays the customer\'s money: the store pays it back in cash whenever they ask, and it is listed apart in the reconciliation, not as sales. Turned off, orders that chose it already are still kept.'],
  'zl.set_none': ['平台还没有在本国开放“找零存进余额”（要先开储值、核对现金表）。', 'The platform has not opened "keep change as balance" in this country yet (it needs stored value on and the cash table checked).'],
})

// doorDue is what is taken at the door in cash of due under the rule (LQ4):
// the change of a note is what is over it.
export const doorDue = (due: number, rule: ChangeRule | null | undefined) => due - cashRound(due, rule?.cash_unit, rule?.cash_mode)

// planError says why a way cannot be done, to the customer.
export function planError(p: ChangePlan, currency?: string): string {
  if (p.err === 'CHANGE_TOO_BIG') return t('zl.too_big', { s: money(p.max ?? 0, currency) })
  if (p.err === 'STORED_CAP') return t('zl.cap', { s: money(p.room ?? 0, currency) })
  return p.err ? t('zl.err.' + p.err) : ''
}

// apiChangeError is the server's refusal of a way in words ('' for another error).
export function apiChangeError(code: string, details: unknown, currency?: string): string {
  const d = (details ?? {}) as { max?: number; room?: number }
  if (code === 'CHANGE_TOO_BIG') return t('zl.err.CHANGE_TOO_BIG', { s: money(d.max ?? 0, currency) })
  if (code === 'STORED_CAP') return t('zl.err.STORED_CAP', { s: money(d.room ?? 0, currency) })
  if (code === 'CHANGE_OFF' || code === 'CHANGE_WAY_CLOSED' || code === 'CHANGE_NOT_ASKED' || code === 'GIVEN_NEEDED') return t('zl.err.' + code)
  return ''
}

interface Tendered { cash_tender?: number; currency: string; change_to?: string; tender_change?: TenderChange | null }

// riderChangeLine is what the rider and the desk read of an order whose
// customer chose to have change stored, before the door: '' when none.
export function riderChangeLine(o: Tendered): string {
  const c = o.tender_change
  if (!c || c.done || !o.cash_tender) return ''
  if (c.why) return t('zl.r.cannot')
  if (c.store <= 0) return ''
  const a = { g: money(o.cash_tender, o.currency), b: money(c.back, o.currency), s: money(c.store, o.currency) }
  return c.to === 'notes' && c.back > 0 ? t('zl.r.notes', a) : t('zl.r.credit', a)
}

// doneChangeLine is what was done at the door, for the desk: '' when nothing
// was written down of what the customer handed over, or nothing was stored.
export function doneChangeLine(o: Tendered): string {
  const c = o.tender_change
  if (!c?.done || c.given == null || c.store <= 0) return ''
  return t('zl.d.done', { g: money(c.given, o.currency), b: money(c.back, o.currency), s: money(c.store, o.currency) })
}
