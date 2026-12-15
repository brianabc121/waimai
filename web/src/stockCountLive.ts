// 营业中盘点 (docs/INVENTORY_DESIGN.md §10, 27.18; brian chose Q1–Q7 A on
// 2026-12-13): what there should be is book + ordered not made − wastes
// waiting to be approved; what to look at before counting (截点); a stock item
// kept in several places counted in each; a line written with no network
// against the book of then; 轮着盘, 上次盘点 and 每样最近两次.
import { extend, t } from './i18n'
import type { CountHint } from './countRows'
import { qtyText } from './stock'

export * from './countRows'

// a hint on the count (how many of its items) or on a line (how much of it)
export function hintText(h: CountHint, unit?: string): string {
  const who = h.who || '—'
  if (unit == null) return t('kc.lv.h.' + h.kind, { no: h.no, who, n: String(h.items ?? 0) })
  return t('kc.lv.l.' + h.kind, { no: h.no, who, q: qtyText(h.qty ?? 0, unit) })
}

// days since a time, by the calendar of this device
export function daysSince(at: string | undefined, now = new Date()): number | null {
  if (!at) return null
  const d = new Date(at)
  const day = (x: Date) => Date.UTC(x.getFullYear(), x.getMonth(), x.getDate())
  return Math.round((day(now) - day(d)) / 86400000)
}

extend({
  'kc.lv.tip': ['营业中盘点：先录单，再动货；新到的货收了再上架。每行按写下那一刻的账面算，之后卖的不算差异。', 'Counting while open: write it down first, then move goods; take new goods in before shelving them. Each line is against the book of the moment it is written; later sales are not a difference.'],
  'kc.lv.cutoff': ['开盘前看一眼', 'Before you count'],
  'kc.lv.h.transfer_in': ['{no} 从{who}调来还没收（{n} 样）：先收货再数', '{no} from {who} not taken in ({n} items): take it in, then count'],
  'kc.lv.h.transfer_out': ['{no} 调去{who}，账面已扣（{n} 样）：还在店里的别数进去', '{no} to {who} is off the book ({n} items): leave out what is still here'],
  'kc.lv.h.order_due': ['{no} {who} 该到了还没收货（{n} 样）：到了先收货再上架', '{no} from {who} is due and not received ({n} items): take it in before shelving'],
  'kc.lv.h.staff_buy': ['{no} {who}买的东西还没入库：先入库再数', '{no} bought by {who} is not taken in: take it in, then count'],
  'kc.lv.h.waste': ['{no} 报损等批（{n} 样）：放在一边等批的别数进去', '{no} waits to be approved ({n} items): leave out what is set aside for it'],
  'kc.lv.l.transfer_in': ['{no} 从{who}调来 {q} 还没收：没收的别数', '{no}: {q} from {who} not taken in; leave it out'],
  'kc.lv.l.transfer_out': ['{no} 调去{who} {q} 已从账面扣：还在店里的别数', '{no}: {q} to {who} is off the book; leave out what is still here'],
  'kc.lv.l.order_due': ['{no} 还有 {q} 没收货：到了先收货再上架', '{no}: {q} not received; take it in before shelving'],
  'kc.lv.l.staff_buy': ['{no} {who}买的还没入库', '{no} bought by {who} not taken in'],
  'kc.lv.l.waste': ['含 {no} 待批 −{q}：放在一边等批的别数进去', 'Includes {no} waiting: −{q}; leave out what is set aside for it'],
  'kc.lv.making': ['有 {q} 已下单还没出餐（其中 {m} 在做），照实际数', '{q} ordered and not made yet ({m} being made); count what is there'],
  'kc.lv.waiting': ['待批报损 {q}：应有数已减掉', 'Waste waiting {q}: taken off what there should be'],
  'kc.lv.offline': ['没网时 {at} 写的，按那一刻的账面算', 'Written offline at {at}: against the book of then'],
  'kc.lv.late': ['没网时 {at} 写的，过了 24 小时才交上，按交上那一刻的账面算', 'Written offline at {at}, in a day later: against the book of when it came in'],
  'kc.lv.also': ['还放在：{list}', 'Also kept in: {list}'],
  'kc.lv.also_left': ['{place}（还没数）', '{place} (not counted)'],
  'kc.lv.also_done': ['{place}（{q}）', '{place} ({q})'],
  'kc.lv.together': ['这一样尽量连着数，几处都数完才算这一行', 'Count it in one go: the line counts once every place is counted'],
  'kc.lv.all_book': ['各处合计账面 {q}', 'Book, all places: {q}'],
  'kc.lv.part_tag': ['分处', 'One place'],
  'kc.lv.v.waiting': ['减：待批报损', 'Less: waste waiting'],
  'kc.lv.v.making': ['其中在做 {q}', '{q} being made'],
  'kc.lv.v.parts': ['各处', 'Each place'],
  'kc.lv.v.note': ['应有 = 那一刻账面 + 已下单没出餐 − 待批报损（报损批了才扣账面，东西已经不在了）。', 'Should be = the book then + ordered not made − waste waiting (a waste is off the book once approved; the goods are gone already).'],
  'kc.lv.f.rotate': ['轮着盘', 'Count in turn'],
  'kc.lv.f.rotate_hint': ['每天只盘一部分：A 类每次都盘，其他的按上次盘点最早的先盘，几天轮一遍', 'Count part of it a day: the A items every time, the rest longest-not-counted first, all in so many days'],
  'kc.lv.f.rotate_days': ['几天轮一遍', 'Days to go round'],
  'kc.lv.f.rotate_bad': ['几天轮一遍要填 2 到 60 之间的整数', 'Days to go round: a whole number from 2 to 60'],
  'kc.lv.rotate': ['轮着盘 · {d} 天一遍 · 今天 {n} 样', 'In turn · every {d} days · {n} today'],
  'kc.lv.last': ['上次盘点', 'Last counted'],
  'kc.lv.never': ['没盘过', 'Never'],
  'kc.lv.stale': ['超过 {n} 天没盘', 'Not counted in {n} days'],
  'kc.lv.days_ago': ['{n} 天前', '{n} days ago'],
  'kc.lv.today': ['今天', 'Today'],
  'kc.lv.g.by_item': ['每样按最近两次盘点', 'Each by its last two counts'],
  'kc.lv.g.by_two': ['两张盘点单之间', 'Between two counts'],
  'kc.lv.g.by_item_hint': ['轮着盘时没有两张都盘了全部的单子：每样按它自己最近两次盘点算，各行时间段不同，不算成本率', 'Counting in turn, no two counts have everything: each item is between its own last two counts; the spans differ, so there are no cost rates'],
  'kc.err.COUNT_PARTS': ['这一样放在几处，要每处分开写', 'This item is kept in several places: write each place'],
})
