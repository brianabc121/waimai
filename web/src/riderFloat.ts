// The change the store gives a rider, one order at a time (docs/RIDER_FINISH_DESIGN.md §4.1, Q1; PRICING_CHECK.md
// LQ8–LQ10, PS8, PS9): out of the drawer when the order is given to the rider, back in when handed in with the
// takings, never takings. What a rider holds, and what each order's change is, is worked out by the server; the
// pages show it as it is.
import { extend } from './i18n'

extend({
  // the dispatch desk's rider cards
  'rf.short': ['上次零钱还差 {s}', 'Last float {s} short'],
  'rf.adj': ['{rider} 手里现金 {s}（含零钱 {f}）', '{rider} holds {s} in cash ({f} of it the float)'],
  'rf.adj_any': ['骑手手里现金 {s}（含零钱 {f}）', 'The rider holds {s} in cash ({f} of it the float)'],
  'rf.my.title': ['手里现金', 'Cash on me'],
  'rf.my.parts': ['收了还没交回 {t} · 我的零钱 {f}', 'Taken, not handed in {t} · my float {f}'],
  // each order's change on the desk (§4.1): what the customer pays with, the change, what comes back
  'rf.d.tender': ['顾客用 {s} 付', 'Pays with {s}'],
  'rf.d.change': ['备零钱 {s}', 'Change {s}'],
  'rf.d.change_l': ['备零钱', 'Change'],
  'rf.d.guess': ['按 {s} 推算', 'for a {s} note'],
  'rf.d.back': ['带回 {s}', 'Brings back {s}'],
  'rf.d.edit': ['改这单备的零钱', "Change this order's change"],
  'rf.d.bad': ['{no} 的零钱填 0 到 {s}', 'Change for {no}: 0 to {s}'],
  // before the orders go: the change out of the drawer (Q3)
  'rf.d.c_title': ['从钱箱拿零钱给 {name}', 'Change from the drawer for {name}'],
  'rf.d.c_sum': ['这趟备零钱 {s}', 'Change for this trip: {s}'],
  'rf.d.c_tip': ['钱箱应有跟着减少，不算营业额；送完回店和收的钱一起交回。', 'What the drawer should hold goes down; not takings. It comes back with the takings after the trip.'],
  // a rider back at the store
  'rf.b.taken': ['收的钱（还没交回）', 'Taken at the door (not handed in)'],
  'rf.b.float': ['零钱', 'Float'],
  'rf.b.still': ['还在送的单的零钱 {s} 留在骑手手里', 'The change of orders still out, {s}, stays with the rider'],
  'rf.b.handed': ['{name} 交回 {s}（含零钱 {f}），{n} 单已核款', '{name} handed in {s} (float {f} included); {n} checked'],
  // the rider's phone (Q8)
  'rf.w.change': ['店里备了零钱 {s}', 'The store gave you {s} of change'],
  // the cash page
  'rf.c.title': ['骑手零钱', "Riders' float"],
  'rf.c.tip2': ['零钱是派单时钱箱按单拿给骑手找零的钱，不算营业额。送完的单零钱和收的钱一起交回；交回少了，差的记在骑手名下。',
    "The change the drawer gives a rider for each order when it is given to them; not takings. It comes back with the takings once the order is done; what comes back short stays in the rider's name."],
  'rf.c.on_way': ['还在送', 'Still out'],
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
