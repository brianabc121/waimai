// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md): a delivery
// paid at the door with a note bigger than what is due may have its change
// put into the customer's balance at the store: all of it, or the notes back
// and the rest stored. The words of it for the customer, the rider and the
// desk; the sums are in changeSplit.ts (the same as the server's).
import { extend, money, t } from './i18n'
import { cashRound } from './cashKeys'
import { wayOut, type ChangePlan, type ChangeRule, type TenderChange } from './changeSplit'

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
  'zl.o.agreed': ['骑手在门口按你当面说的存的', 'Kept by the rider at the door, as you said there'],
  'zl.o.fixed': ['店铺核对后更正过', 'Corrected by the store after checking'],
  'zl.o.dispute': ['不是我同意的', 'I did not agree to this'],
  'zl.o.dispute_ask': ['告诉店铺“这笔找零存进余额不是我同意的”？\n\n店铺会核实骑手记的金额，核实后发消息告诉你。在这之前余额里的钱不会动。', 'Tell the store you did not agree to this change being kept as balance?\n\nThe store checks what the rider wrote down and tells you what it found. Nothing in your balance moves until then.'],
  'zl.o.disputed': ['已告诉店铺“不是我同意的”，等店铺核实', 'The store has been told you did not agree: it is looking into it'],
  'zl.o.dispute_done': ['店铺已核实', 'The store has looked into it'],
  'zl.o.dispute_late': ['送达超过 30 天了，请直接联系店铺', 'More than 30 days after the delivery: please contact the store'],
  'zl.me.note': ['货到付款时存进来的找零也在现金余额里，随时可以到店退现金。', 'Change you kept from cash-on-delivery orders is part of the cash balance: the store pays it back in cash whenever you ask.'],
  // the desk's order for a customer (mockup 03)
  'zl.mo.label': ['找零 {s}', 'Change {s}'],
  'zl.mo.cash': ['找现金', 'Cash back'],
  'zl.mo.credit': ['全部存余额', 'Keep it all as balance'],
  'zl.mo.notes': ['找纸币 {b}，零头存余额', '{b} back in notes, keep the rest'],
  'zl.mo.sum': ['{s} 存进 {p} 在本店的余额，骑手不用找钱；按顾客在门口实际给的钱算，会发消息告诉顾客', '{s} goes to the balance of {p} at this store, no change to count; worked out from what they really hand over, and they are told'],
  'zl.mo.sum_notes': ['骑手找纸币 {b}，零头 {s} 存进 {p} 在本店的余额；按顾客在门口实际给的钱算，会发消息告诉顾客', 'The rider gives {b} back in notes and {s} goes to the balance of {p} at this store; worked out from what they really hand over, and they are told'],
  'zl.mo.sum_cash': ['骑手找现金 {s}，照常备零钱', 'The rider gives {s} back in cash: change is carried as usual'],
  'zl.mo.need_phone': ['找零要存进余额，先填顾客带区号的完整手机号', 'To keep the change as balance, enter the customer\'s full number with its country code first'],
  // the order as a picture for the customer (复制订单图片, 复制告诉客户)
  'zl.pic.tender': ['顾客用现金付', 'Paying in cash with'],
  'zl.pic.back': ['骑手找回', 'Back from the rider'],
  'zl.pic.store': ['找零存进本店余额', 'Change kept as store balance'],
  // the desk's order page: 找零存余额
  'zl.s.btn': ['找零存余额', 'Keep change as balance'],
  'zl.s.title': ['找零存余额', 'Keep change as balance'],
  'zl.s.due': ['骑手门口收 {s}', 'The rider takes {s} at the door'],
  'zl.s.pick': ['请选择', 'Choose'],
  'zl.s.no_change': ['刚好付清，没有找零', 'Paid exactly: no change'],
  'zl.s.closed': ['订单已经交给骑手了，零钱是按原来的给法备的。要改，先在配送调度把订单从骑手那里收回来；或者让骑手在门口按顾客说的办。',
    'The order is with a rider, who carries change for the way kept. To change it, take the order back from the rider on the dispatch page first, or let the rider do as the customer says at the door.'],
  // the same sheet once the order is paid, over, or has nothing to take (review 1184f67 F18-1, F18-2)
  'zl.s.paid': ['这单已经付清了，没有找零要改。', 'This order is paid: there is no change to set.'],
  'zl.s.over': ['这单已经取消或拒单，没有找零要改。', 'This order was cancelled or rejected: there is no change to set.'],
  'zl.s.nothing': ['骑手门口不用收钱，没有找零。', 'The rider takes nothing at the door, so there is no change.'],
  'zl.s.off': ['这单的找零现在不能存进余额', 'The change of this order cannot be kept as balance now'],
  // why it cannot, on the desk's sheet: rule.why
  'zl.s.why.country': ['还不能存余额：平台没在本国开通。', 'Not to the balance yet: the platform has it off in this country.'],
  'zl.s.why.store': ['还不能存余额：本店关了这个功能。', 'Not to the balance yet: this store turned it off.'],
  'zl.s.why.new_store': ['还不能存余额：新店期间不能存。', 'Not to the balance yet: a new store cannot.'],
  'zl.s.why.frozen': ['不能存余额：本店或这位顾客的余额被冻结了。', 'Not to the balance: the store\'s or this customer\'s balance is frozen.'],
  'zl.s.why.cap': ['不能存余额：这位顾客的余额到上限了。', 'Not to the balance: this customer\'s balance is at its limit.'],
  'zl.s.why.go': ['去设置', 'Set it up'],
  'zl.s.tell': ['保存后会通知顾客，按门口实际给的钱算。', 'The customer is told once saved. It is worked out from what they really hand over.'],
  'zl.s.saved': ['找零给法改好了', 'Saved'],
  'zl.s.saved_told': ['找零给法改好了，已发消息告诉顾客', 'Saved. The customer has been told.'],
  'zl.s.load_failed': ['没读出来。', 'Could not be read.'],
  // corrections and "not what I agreed to", on the order and where the cash is counted (mockup 06)
  'zl.f.fixed': ['店铺更正过', 'Corrected by the store'],
  'zl.f.dispute_open': ['顾客说：这笔找零存余额不是我同意的，等店铺核实。', 'The customer says they did not agree to this change being kept: to be looked into.'],
  'zl.f.dispute_done': ['顾客对找零存余额提过异议，店铺已核实。', 'The customer questioned the change kept; the store has looked into it.'],
  'zl.f.go_cash': ['去核款页处理', 'Open the cash page'],
  'zl.f.btn': ['更正找零', 'Correct the change'],
  'zl.f.title': ['更正找零', 'Correct the change'],
  'zl.f.was': ['应收 {due}。{name} 记的：', '{due} due. {name} wrote down:'],
  'zl.f.was_none': ['没填顾客给了多少', 'not what the customer handed over'],
  'zl.f.given': ['顾客实际给了', 'What the customer really handed over'],
  'zl.f.way': ['找零怎么给的', 'How the change was given'],
  'zl.f.way.cash': ['找现金', 'Back in cash'],
  'zl.f.way.credit': ['全部存进余额', 'All of it kept as balance'],
  'zl.f.way.notes': ['找纸币，零头存进余额', 'Notes back, the rest kept as balance'],
  'zl.f.after': ['更正后：', 'After the correction:'],
  'zl.f.take_back': ['从顾客余额收回 {s}', '{s} is taken back from the customer\'s balance'],
  'zl.f.add': ['给顾客余额补存 {s}', '{s} more goes into the customer\'s balance'],
  'zl.f.no_move': ['顾客余额不变', 'The customer\'s balance does not move'],
  'zl.f.lost': ['其中 {s} 顾客已经花掉，收不回：这部分仍算 {name} 替店里收了，要 {name} 补给店里', '{s} of it the customer spent already and cannot be taken back: it still counts as taken for the store by {name}, who makes it good'],
  'zl.f.owed': ['{name} 应交回 {s}', '{name} is to hand in {s}'],
  'zl.f.reason': ['更正原因', 'Why it is corrected'],
  'zl.f.reason.rider_typo': ['骑手填错了金额', 'The rider typed the wrong amount'],
  'zl.f.reason.customer_gave': ['顾客实际给的不是这张钱', 'The customer handed over another amount'],
  'zl.f.reason.way': ['给法记错了', 'The way was written down wrong'],
  'zl.f.reason.not_agreed': ['顾客说不是他同意的', 'The customer says they did not agree'],
  'zl.f.reason.other': ['其他', 'Other'],
  'zl.f.note': ['说明（可不填）', 'Note (optional)'],
  'zl.f.note_need': ['说明（必填）', 'Note (required)'],
  'zl.f.tell': ['更正后会发消息告诉顾客改成了多少；每次更正都留记录。骑手把钱交回、核过款以后就不能在这里改了。', 'The customer is told what it was corrected to, and every correction is kept on record. Once the rider\'s cash is counted it can no longer be corrected here.'],
  'zl.f.ok': ['确认更正', 'Correct it'],
  'zl.f.same': ['和现在记的一样，不用更正', 'This is what is written down already'],
  'zl.f.short': ['顾客给的钱不能少于应收：少收的单在“少收”那里处理', 'It cannot be less than what was due: an order paid short is settled under "short"'],
  'zl.f.closed': ['这单的钱已经核过了，不能在这里更正。要退给顾客，请到“财务 → 店铺余额”从顾客余额里退。', 'The cash of this order was counted already, so it cannot be corrected here. To pay the customer back, do it from their balance under Finance → Store balance.'],
  'zl.f.done': ['已更正：顾客给了 {g} · 找现金 {b} · 存余额 {s}，已发消息告诉顾客', 'Corrected: handed over {g} · {b} back in cash · {s} to balance. The customer has been told.'],
  'zl.f.done_lost': ['{s} 顾客已花掉、收不回，记在骑手名下', '{s} was spent already and stays with the rider to make good'],
  'zl.f.fixed_n': ['更正过 {n} 次', 'Corrected {n}×'],
  'zl.f.lost_tag': ['收不回 {s}，骑手补', '{s} not taken back: the rider\'s'],
  'zl.f.done_btn': ['核实无误', 'Checked: it is right'],
  'zl.f.done_q': ['核实的结果（会发给顾客，例如“问过骑手，顾客当面同意存 570”）：', 'What you found (sent to the customer, e.g. "asked the rider: the customer agreed at the door"):'],
  // an order that leaves with an outside courier
  'zl.cr.warn': ['顾客选了把找零 {s} 存进余额：外部跑腿存不了，这单改成找现金。交出后系统会发消息告诉顾客，请提醒跑腿带够零钱。',
    'The customer chose to keep {s} of change as balance: an outside courier cannot, so it comes back in cash this time. The customer is told once the order is handed over; remind the courier to carry change.'],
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
  'zl.r.offer': ['顾客想把找零存进余额？要顾客当面同意', 'Customer wants the change kept as balance? They must say so at the door'],
  'zl.r.keep_cash': ['找现金', 'Change in cash'],
  'zl.r.more_credit': ['顾客同意：全部存余额', 'Customer agrees: keep it all'],
  'zl.r.more_notes': ['顾客同意：找纸币、零头存', 'Customer agrees: notes back, keep the rest'],
  'zl.r.yes_ask': ['顾客当面同意把找零存进在这家店的余额了吗？\n\n存入后顾客马上收到通知，上面写着是你在门口替他存的。顾客没同意请点“取消”，照常找现金。',
    'Did the customer say yes, at the door, to keeping this change as their balance at this store?\n\nThey are told at once, with your name on it. If they did not say so, cancel and give the change in cash.'],
  'zl.r.agreed': ['顾客当面同意', 'Agreed at the door'],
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
  'zl.set_none': ['平台还没有在本国开放“找零存进余额”（要先开储值）。', 'The platform has not opened "keep change as balance" in this country yet (it needs stored value on).'],
})

// doorDue is what is taken at the door in cash of due under the rule (LQ4):
// the change of a note is what is over it.
export const doorDue = (due: number, rule: ChangeRule | null | undefined) => due - cashRound(due, rule?.cash_unit, rule?.cash_mode)

// wayText is a way as the customer picks it, with what it comes to.
export function wayText(to: string, change: number, rule: ChangeRule | null | undefined, currency?: string): string {
  const { back, store } = wayOut(to, change, rule)
  return to === 'credit' ? t('zl.credit', { s: money(store, currency) })
    : to === 'notes' ? t('zl.notes', { b: money(back, currency), s: money(store, currency) }) : t('zl.cash', { s: money(back, currency) })
}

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
  // nothing stored is said too once the store corrected it or the customer questioned it
  if (!c?.done || c.given == null || (c.store <= 0 && !c.fixed && !c.disputed_at)) return ''
  return t('zl.d.done', { g: money(c.given, o.currency), b: money(c.back, o.currency), s: money(c.store, o.currency) })
}
