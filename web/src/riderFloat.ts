// The riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, §14.5; PRICING_CHECK.md LQ8–LQ10): the drawer's cash
// lent to a rider to give change with, out of the drawer when given, back in when handed in, never takings. What a
// rider holds is worked out by the server; the pages show it as it is.
import { extend, money, t } from './i18n'
import type { FloatPiece } from './types'

extend({
  // the dispatch desk's rider cards
  'rf.held': ['手里 {s} · 零钱 {f}', 'Holds {s} · float {f}'],
  'rf.no_float': ['还没领零钱', 'No float yet'],
  'rf.give': ['给零钱', 'Give float'],
  'rf.short': ['上次零钱还差 {s}', 'Last float {s} short'],
  'rf.trip': ['这趟要找 {s}，手里 {h}', 'Change to give this trip {s}, holds {h}'],
  'rf.adj': ['{rider} 手里现金 {s}（含零钱 {f}）', '{rider} holds {s} in cash ({f} of it the float)'],
  'rf.adj_any': ['骑手手里现金 {s}（含零钱 {f}）', 'The rider holds {s} in cash ({f} of it the float)'],
  'rf.my.title': ['手里现金', 'Cash on me'],
  'rf.my.parts': ['收了还没交回 {t} · 我的零钱 {f}', 'Taken, not handed in {t} · my float {f}'],
  // giving a float
  'rf.g.title': ['给 {name} 零钱', 'Float for {name}'],
  'rf.g.amount': ['金额', 'Amount'],
  'rf.g.default': ['店铺设置 {s}', 'Store setting {s}'],
  'rf.g.mix': ['建议这样搭配（给数钱的人看，系统只记金额）', 'A way to make it up (for whoever counts it; only the amount is kept)'],
  'rf.g.from_drawer': ['从钱箱出，钱箱应有跟着减少，不算营业额。', 'It comes out of the drawer: what the drawer should hold goes down. Not takings.'],
  'rf.g.back_shift': ['下班时交回。', 'It comes back at the end of the shift.'],
  'rf.g.back_trip': ['每趟回来交回。', 'It comes back after every trip.'],
  'rf.g.short': ['{name} 上次零钱还差 {s}', '{name} was {s} short on the last float'],
  'rf.g.go': ['给零钱', 'Give'],
  'rf.g.done': ['给了 {name} 零钱 {s}', '{s} float given to {name}'],
  'rf.g.bad': ['请填大于 0 的金额', 'Type an amount above 0'],
  // the store's settings
  'rf.s.btn': ['骑手零钱 {s} · {when}', 'Rider float {s} · {when}'],
  'rf.s.none': ['不给', 'none'],
  'rf.s.title': ['骑手零钱', 'Rider change float'],
  'rf.s.default': ['每次给多少', 'How much a rider is given'],
  'rf.s.country': ['空着用国家建议值 {s}', "Empty: the country's suggestion, {s}"],
  'rf.s.country_none': ['空着就是不给（国家现金表还没核对）', "Empty gives none (the country's cash table is not checked yet)"],
  'rf.s.zero': ['填 0 就是店里不给零钱', '0: the store gives no float'],
  'rf.s.return': ['什么时候交回', 'When it comes back'],
  'rf.s.shift': ['下班交回', 'End of shift'],
  'rf.s.trip': ['每趟交回', 'Every trip'],
  'rf.s.mix': ['怎么搭配（只是给数钱的人看）', 'How to make it up (a hint for whoever counts it)'],
  'rf.s.value': ['面额', 'Note or coin'],
  'rf.s.count': ['张/个', 'How many'],
  'rf.s.add': ['加一行', 'Add a line'],
  'rf.s.save': ['保存', 'Save'],
  'rf.s.bad': ['金额或张数不对', 'An amount or a count is wrong'],
  // a rider back at the store
  'rf.b.taken': ['收的钱（还没交回）', 'Taken at the door (not handed in)'],
  'rf.b.float': ['零钱', 'Float'],
  'rf.b.with': ['零钱一起交回', 'Hand the float in too'],
  'rf.b.with_shift': ['零钱一起交回（下班了）', 'Hand the float in too (end of shift)'],
  'rf.b.handed': ['{name} 交回 {s}（含零钱 {f}），{n} 单已核款', '{name} handed in {s} (float {f} included); {n} checked'],
  // the cash page
  'rf.c.title': ['骑手零钱', "Riders' float"],
  'rf.c.tip': ['零钱是钱箱借给骑手找零的钱，不算营业额。交回少了，差的记在骑手名下。', "The float is the drawer's cash lent to riders for change, not takings. What comes back short stays in the rider's name."],
  'rf.c.given': ['{time} {by} 给的', 'given {time} by {by}'],
  'rf.c.back': ['交回', 'Came back'],
  'rf.c.return': ['收回零钱', 'Take it back'],
  'rf.c.short_ask': ['少了 {s}，记在 {name} 名下（零钱在外）。确定？', "{s} short: it stays in {name}'s name. Go on?"],
  'rf.c.gap': ['少交 {s}', '{s} short'],
  'rf.c.gap_of': ['零钱 {a}，交回 {b}', 'float {a}, back {b}'],
  'rf.c.paid': ['补交了', 'Handed in'],
  'rf.c.waive': ['不追了', 'Let it go'],
  'rf.c.waive_q': ['为什么不追了？', 'Why let it go?'],
  'rf.c.back_done': ['{name} 交回零钱 {s}', '{name} handed {s} of float back'],
  'rf.c.over': ['交回的比零钱多：多的是收的钱，请在上面一单一单核款', 'More than the float came back: the rest is takings, check it order by order above'],
  // the reconciliation and the shift report
  'rf.r.out': ['给骑手零钱', 'Float given to riders'],
  'rf.r.in': ['骑手交回零钱', 'Float back from riders'],
  'rf.r.owed': ['零钱在外', 'Float out'],
  'rf.r.gap': ['少交 {s}', '{s} short'],
})

// mixLine is one line of how a float is made up: "₱100 × 4"
export const mixLine = (p: FloatPiece, cur: string) => `${money(p.v, cur)} × ${p.n}`

// whenBack says when the store's float comes back
export const whenBack = (r: 'shift' | 'trip') => t(r === 'trip' ? 'rf.s.trip' : 'rf.s.shift')
