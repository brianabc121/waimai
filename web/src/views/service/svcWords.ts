// How a service store's pages write lengths, days and prices
// (docs/SERVICE_STORE_STYLE_DESIGN.md FD3, FD4): the same words on the store
// page, in the side panel and on the sheets.
import { intlTag, money, pick, t } from '../../i18n'
import { addDays, doneAt, lineName, presetOptions, serviceMinutes, type StoreBooking } from '../../service'
import type { Category, Item } from '../../types'
import { cardsOf, withLen, type Len, type PickedLine, type SvcCard } from './svcLook'
import './svcStrings'
import './svcStrings2'
import './homeStrings'
import './lookStrings'

// "60 分钟", "1 小时 45 分", "2 小时": up to an hour and a half in minutes, as
// stores name their services, never "1 小时 0 分"
export function lenText(m: number): string {
  if (m <= 90) return t('bk.minutes', { n: m })
  const h = Math.floor(m / 60), r = m % 60
  return r ? t('bk.c.hours', { h, m: r }) : t('bk.s.h', { h })
}

const noon = (day: string) => { const [y, m, d] = day.split('-').map(Number); return new Date(Date.UTC(y, m - 1, d, 12)) }
export const weekday = (day: string) => noon(day).toLocaleDateString(intlTag(), { timeZone: 'UTC', weekday: 'short' })
// "今天", "明天", "周一"; far days with their number: "周一 4"
export function dayName(day: string, today: string, number = false): string {
  if (day === today) return t('today')
  if (day === addDays(today, 1)) return t('tomorrow')
  return number ? `${weekday(day)} ${Number(day.slice(8))}` : weekday(day)
}
// "2027-01-02 17:15" as "今天 17:15"
export const soonText = (at: string, today: string) => at ? `${dayName(at.slice(0, 10), today)} ${at.slice(11)}` : ''

// "1月2日 周六"
export const longDay = (day: string) => `${noon(day).toLocaleDateString(intlTag(), { timeZone: 'UTC', month: 'short', day: 'numeric' })} ${weekday(day)}`
// a person's first time on their small card: "17:30" today, "明天 10:00"
export const shortSoon = (at: string, today: string) => at.slice(0, 10) === today ? at.slice(11) : soonText(at, today)

// what a service takes with the choices it starts with, or those picked
export const minsOf = (it: Item, ids = presetOptions(it)) => serviceMinutes(it, ids)
// a length of a card: the choices it starts with, and its minutes, without the add-ons picked on top
export const lenIds = (l: Len) => withLen(l, presetOptions(l.item))
export const lenMins = (l: Len) => minsOf(l.item, lenIds(l))
// what the choices add, and the service's listed price with them (the bill is the server's)
export const extraOf = (it: Item, ids: number[]) => it.groups.flatMap(g => g.options).filter(o => ids.includes(o.id)).reduce((n, o) => n + o.price_delta, 0)
export const listed = (it: Item, ids = presetOptions(it)) => it.price + extraOf(it, ids)
// a price that may grow: set at the store, or higher for a senior person
const grows = (it: Item) => !!it.service?.price_from || !!it.service?.level_prices.some(l => l.price > it.price)
// (or more: the shortest of several lengths)
// (a table's price is its plan's, by the time used)
export const isTable = (it: Item) => it.service?.book_shape === 'timed'
export const priceText = (it: Item, cur: string, ids = presetOptions(it), more = false) => isTable(it) ? t('bk.v.by_time') : money(listed(it, ids), cur) + (more || grows(it) ? ' ' + t('bk.c.from') : '')
// how many blocks of a table a line of an estimate holds: "台费（高峰 30 分钟）×2"
export const timesText = (l: { kind: string; unit_price: number; line_total: number }) => l.kind === 'fee' && l.unit_price > 0 && l.line_total > l.unit_price ? ` ×${Math.round(l.line_total / l.unit_price)}` : ''
// what was picked lists at, before the server says: a table in it is charged by the time
export const sumText = (sum: number, its: Item[], cur: string) => its.some(isTable) ? [sum ? money(sum, cur) : '', t('bk.v.by_time')].filter(Boolean).join(' + ') : money(sum, cur)

export const lineOf = (it: Item, ids = presetOptions(it)): PickedLine => ({ item_id: it.id, option_ids: ids })

// the services guests may book by the time there, a card each, by the store's categories; tables: those of the tables
// too (the store page shows them as tables, VenueCards)
export const cardsIn = (cats: Category[], home: boolean, tables = false): { id: number; name: string; cards: SvcCard[] }[] => cats.map(c => ({ id: c.id, name: c.name_tr || c.name,
  cards: cardsOf(c.items.filter(i => i.kind === 'service' && i.service?.online_bookable && !i.sold_out && i.service.book_shape !== 'class' && (tables || !isTable(i)) && doneAt(i, home ? 'home' : 'visit')), lineName, i => minsOf(i)) })).filter(c => c.cards.length)

// what to know before coming (or before they come): only what the store set
export function knowOf(b: StoreBooking | null, home: boolean, cur: string): { k: string; v: string }[] {
  if (!b) return []
  const s = b.settings
  const rooms = s.room_pick && !home ? b.room_kinds.map(k => pick(k.name, k.name_en) + (k.fee ? ` +${money(k.fee, cur)}` : '')) : []
  return [
    { k: 'bk.s.k_note', v: s.notice }, { k: 'bk.s.k_confirm', v: s.confirm ? t('bk.c.pending') : '' },
    { k: 'bk.s.k_change', v: changeRule(s.change_min) },
    { k: 'bk.s.k_pay', v: t(home ? 'hv.pay_after' : 'bk.c.pay_there') },
    { k: 'bk.s.k_room', v: rooms.length ? t('bk.s.rooms', { names: rooms.join(pick('、', ', ')) }) : '' },
  ].filter(x => x.v)
}
export const changeRule = (min: number) => t('bk.c.change_rule', { h: Math.round(min / 60 * 10) / 10 })
