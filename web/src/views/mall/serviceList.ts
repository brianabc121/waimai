// 到店服务's list (docs/MALL_LISTS_DESIGN.md): what the server says of a
// store on its card, the kinds of store with their pictures, and the texts.
// Nothing here works out a price or a time (LB1, LB3).
import { extend, locale, t } from '../../i18n'

export interface ServiceLine {
  // id 0: a kind of table, charged by so many minutes (table)
  id: number; name: string; name_en: string; name_tr?: string; minutes: number; price: number; from: boolean; class?: boolean; table?: boolean
}
export interface MallService {
  slug: string; name: string; name_en: string; name_tr?: string; logo_url: string; cover_url: string; industry: string
  city: string; district: string; currency: string; distance_m: number | null; new: boolean
  rating: number | null; rating_default?: boolean; reviews: number
  staff: number; staff_word?: string; licensed: string[]; home: boolean; visit: boolean
  lines: ServiceLine[]
  // the times of the first line: looked says they were looked up; day and
  // in_days are of times or classes, '' when there is none
  looked: boolean; paused?: boolean; day: string; in_days: number; times: string[]; where?: 'visit' | 'home'
  classes: { id: number; at: string; left: number }[]
  venue?: { tables: number; free: number; open: boolean; opens_at?: string; tomorrow?: boolean }
  // a card at a place for ads (docs/MALL_ADS_DESIGN.md §18.4 point 6)
  ad?: { token: string; kind?: 'services'; term?: string }
}
// later: stores left out by “今天有空”; goods: stores of the delivery list a search finds
export interface MallServiceList { stores: MallService[]; industries: { key: string; n: number }[]; later: number; goods?: number }

// a kind of store: its picture where the store has none, and the colours behind it
export const KINDS: Record<string, { icon: string; look: string }> = {
  hair: { icon: '💇', look: 'b' }, nails: { icon: '💅', look: 'p' }, skin: { icon: '🧖', look: 'p' }, massage: { icon: '💆', look: 'o' },
  pet: { icon: '🐩', look: 'g' }, photo: { icon: '📷', look: 's' }, car: { icon: '🚗', look: 'b' }, venue: { icon: '🎱', look: 't' },
  fitness: { icon: '🧘', look: 'g' }, tutor: { icon: '📚', look: 's' }, domestic: { icon: '🧹', look: 'b' }, repair: { icon: '🔧', look: 's' },
  service: { icon: '🛎️', look: 'o' },
}
export const kindIcon = (k: string) => (KINDS[k] ?? KINDS.service).icon

// 45 分钟, 1 小时, 1 小时 30 分
export function lengthText(m: number): string {
  const h = Math.floor(m / 60)
  if (!h) return t('bk.ms.min', { n: m })
  return m % 60 ? t('bk.ms.hm', { h, m: m % 60 }) : t('bk.ms.h', { h })
}
// a day further off than tomorrow: 周三
export const weekday = (day: string) => new Date(day + 'T12:00:00Z').toLocaleDateString(locale.value, { timeZone: 'UTC', weekday: 'short' })

// a text in pieces, the ones that are what was searched for marked
export function marked(text: string, q: string): { text: string; on: boolean }[] {
  const low = text.toLowerCase(), w = q.trim().toLowerCase()
  // some letters change length in lower case: then the places do not match
  if (!w || low.length !== text.length) return [{ text, on: false }]
  const out: { text: string; on: boolean }[] = []
  let at = 0
  for (let i = low.indexOf(w); i >= 0; i = low.indexOf(w, at)) {
    if (i > at) out.push({ text: text.slice(at, i), on: false })
    out.push({ text: text.slice(i, i + w.length), on: true })
    at = i + w.length
  }
  if (at < text.length) out.push({ text: text.slice(at), on: false })
  return out
}

extend({
  'bk.ms.sub': ['附近 {n} 家，约好时间再去', '{n} nearby: book a time, then go'],
  'bk.ms.sub_city': ['共 {n} 家，约好时间再去', '{n} stores: book a time, then go'],
  'bk.ms.search_ph': ['搜店名或服务，例如 足底按摩', 'Search stores or services, e.g. foot massage'],
  'bk.ms.goods': ['外卖', 'Delivery'],
  // the order and the switches
  'bk.ms.sort_near': ['离我最近', 'Nearest'], 'bk.ms.sort_reviews': ['评价多', 'Most reviewed'],
  'bk.ms.f_today': ['今天有空', 'Free today'], 'bk.ms.f_home': ['能上门', 'Comes to you'], 'bk.ms.f_licensed': ['有证照', 'Licensed'],
  // on a card
  'bk.ms.reviews': ['{n} 条', '{n} reviews'],
  'bk.ms.staff': ['{n} 位服务人员', '{n} staff'], 'bk.ms.staff_as': ['{n} 位{word}', '{n} {word}'],
  'bk.ms.min': ['{n} 分钟', '{n} min'], 'bk.ms.h': ['{h} 小时', '{h} h'], 'bk.ms.hm': ['{h} 小时 {m} 分', '{h} h {m} min'],
  'bk.ms.every': ['每 {len}', 'per {len}'], 'bk.ms.up': ['起', 'and up'],
  'bk.ms.today': ['今天能约', 'Free today'], 'bk.ms.tomorrow': ['明天能约', 'Free tomorrow'],
  'bk.ms.home_today': ['今天能上门', 'Visits today'], 'bk.ms.home_tomorrow': ['明天能上门', 'Visits tomorrow'],
  'bk.ms.class_today': ['今天的课', 'Classes today'], 'bk.ms.class_tomorrow': ['明天的课', 'Classes tomorrow'], 'bk.ms.class_day': ['{day}的课', 'Classes {day}'],
  'bk.ms.left': ['剩 {n} 位', '{n} left'],
  'bk.ms.walk_in': ['不用约，直接去', 'Just walk in'], 'bk.ms.tables': ['现在空 {n} 张台', '{n} tables free now'], 'bk.ms.tables_none': ['现在没有空台', 'No table free now'],
  'bk.ms.full': ['今天明天约满了', 'Full today and tomorrow'], 'bk.ms.later': ['看后面几天', 'Later days'],
  'bk.ms.class_none': ['这几天的课没有空位', 'No seats in the next days'], 'bk.ms.timetable': ['看课表', 'Timetable'],
  'bk.ms.look': ['看什么时候能约', 'See free times'], 'bk.ms.paused': ['店里现在不接预约', 'Not taking bookings now'],
  'bk.ms.more': ['更多', 'More'],
  // nothing to show
  'bk.ms.none': ['附近还没有可以预约的店。', 'No stores nearby take bookings yet.'],
  'bk.ms.none_kind': ['附近没有这类店', 'No store of this kind nearby'],
  'bk.ms.none_today': ['今天附近没有能约的{kind}店', 'No {kind} free today nearby'], 'bk.ms.none_today_any': ['今天附近没有能约的店', 'No store free today nearby'],
  'bk.ms.later_n': ['有 {n} 家后面几天能约', '{n} free on later days'], 'bk.ms.any_day': ['不限今天，看全部', 'Any day: show all'],
  'bk.ms.others_today': ['别的店今天有空', 'Others free today'], 'bk.ms.others': ['附近别的店', 'Other stores nearby'],
  // a search
  'bk.ms.found': ['搜到 {n} 家店', '{n} stores found'], 'bk.ms.goods_found': ['外卖里也有 {n} 家店搜到“{q}”', '{n} under delivery match "{q}" too'],
})
