// How a service store's pages write lengths, days and prices
// (docs/SERVICE_STORE_STYLE_DESIGN.md FD3, FD4): the same words on the store
// page, in the side panel and on the sheets.
import { intlTag, money, t } from '../../i18n'
import { addDays, presetOptions, serviceMinutes } from '../../service'
import type { Item } from '../../types'
import { withLen, type Len, type PickedLine } from './svcLook'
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
export const priceText = (it: Item, cur: string, ids = presetOptions(it), more = false) => money(listed(it, ids), cur) + (more || grows(it) ? ' ' + t('bk.c.from') : '')

export const lineOf = (it: Item, ids = presetOptions(it)): PickedLine => ({ item_id: it.id, option_ids: ids })
