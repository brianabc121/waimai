// 房屋 on a map and by its buildings (docs/HOMES_DESIGN.md FY8, FY75–FY78,
// §23.8): the channel's map, a building's page, what the same kind asks in
// a building, the two places one often goes and how far homes are from
// them. Prices are asking prices only, shown and never paid (§17.7). Texts
// are [zh, en]; the other languages are in locales/.
import { ApiError, del, get, put } from './api'
import { extend, t } from './i18n'
import { mall } from './mall'
import { money } from './moneyFmt'
import type { HouseAsk, HouseCard, HouseDeal, HouseMode } from './homes'

// a point of the map (FY8): a building's homes, the least and most they ask;
// or one home alone, a house's in a circle of area_m
export interface HouseMapPin { lat: number; lng: number; building?: string; name?: string; n: number; min: number; max: number; code?: string; title?: string; area_m?: number }
export interface HouseMapOut { pins: HouseMapPin[]; homes: number; cut?: boolean; mode: HouseMode; currency?: string }
// what one kind asks in a building (FY75): the middle from three on
export interface HouseRange { deal: HouseDeal; biz_deal?: string; kind: string; beds: number; n: number; min: number; max: number; median?: number }
export interface HouseBuildingNear { code: string; name: string; km: number; n: number }
export interface HouseBuildingPage {
  code: string; name: string; alias?: string; area?: string; lat: number; lng: number; country: string; plaza_id?: number; city?: string
  rent: number; sale: number; biz: number; ranges: HouseRange[]; homes: HouseCard[]; near: HouseBuildingNear[]
  // the deals with more homes than these (houseBuildingMore)
  more: HouseDeal[]
  moved?: string; currency?: string; mode: HouseMode
}
// the same kind in the building (FY77)
export interface HouseSame { n: number; min: number; max: number; median: number }
export type HousePlaceLabel = 'work' | 'school' | 'other'
export interface HousePlace { slot: 1 | 2; label: HousePlaceLabel; name?: string; lat: number; lng: number }
export interface HousePlaceKm { slot: 1 | 2; label: HousePlaceLabel; name?: string; km: number }
// a part of the map: south, west, north, east
export type HouseBox = [number, number, number, number]

export const HOUSE_PLACE_LABELS: HousePlaceLabel[] = ['work', 'school', 'other']

function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || v === false) continue
    p.set(k, v === true ? '1' : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
const at = () => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : {}
}
export const boxParam = (b?: HouseBox | null) => b ? b.map(x => x.toFixed(5)).join(',') : undefined
export const houseMap = (a: HouseAsk) => get<HouseMapOut>('/homes/map' + query({ ...at(), ...a, offset: undefined }))
export const houseBuilding = (code: string) => get<HouseBuildingPage>('/homes/buildings/' + encodeURIComponent(code))
export const houseBuildingMore = (code: string, deal: HouseDeal, offset: number) =>
  get<{ homes: HouseCard[]; more: boolean }>(`/homes/buildings/${encodeURIComponent(code)}/homes?deal=${deal}&offset=${offset}`)
export const housePlaces = () => get<{ places: HousePlace[] | null }>('/customer/homes/places').then(r => r.places ?? [])
export const saveHousePlace = (slot: number, p: { label: HousePlaceLabel; name: string; lat: number; lng: number }) =>
  put<HousePlace>(`/customer/homes/places/${slot}`, p)
export const dropHousePlace = (slot: number) => del(`/customer/homes/places/${slot}`)

// ---- how things are said ----

// 公司, 学校, or the name one gave
export const placeName = (p: { label: HousePlaceLabel; name?: string }) => p.label === 'other' ? p.name || t('fy.pl.other') : t('fy.pl.' + p.label)
// "2.3 公里", "800 米"
export const kmText = (d: number) => d < 1 ? t('fy.m', { n: Math.max(100, Math.round(d * 10) * 100) }) : t('fy.km', { n: d < 10 ? d.toFixed(1) : Math.round(d) })
// "离公司 2.3 公里"
export const fromText = (p: HousePlaceKm) => t('fy.pl.km', { name: placeName(p), km: kmText(p.km) })
// a short price for a pin: "₱38k", "₱18.5M"
export function shortMoney(n: number, currency: string): string {
  const whole = n / 100
  const sign = money(0, currency).replace(/[\d.,\s]/g, '') || ''
  const f = (v: number, s: string) => sign + (v >= 100 ? Math.round(v) : +v.toFixed(1)) + s
  // (999,999 rounds to 1000k, which is 1M)
  if (whole >= 999500) return f(whole / 1e6, 'M')
  if (whole >= 1e3) return f(whole / 1e3, 'k')
  return money(n, currency)
}
// "₱22k–45k"
export const rangeShort = (min: number, max: number, currency: string) =>
  min === max ? shortMoney(min, currency) : shortMoney(min, currency) + '–' + shortMoney(max, currency).replace(/^[^\d]+/, '')
// "₱32,000–₱40,000"
export const rangeText = (min: number, max: number, currency: string) => min === max ? money(min, currency) : money(min, currency) + '–' + money(max, currency)
// a kind in a building: "1 房 · 整租", "单间 · 整租"
export function rangeKind(g: HouseRange): string {
  if (g.deal === 'biz') return t('fy.kind.' + g.kind) + (g.biz_deal ? ' · ' + t('fy.biz.' + g.biz_deal) : '')
  const rooms = g.kind === 'room' || g.kind === 'bed' ? t('fy.kind.' + g.kind) : g.beds ? t('fy.beds.' + Math.min(g.beds, 3)) : t('fy.studio')
  return g.deal === 'rent' && g.kind === 'whole' ? rooms + ' · ' + t('fy.kind.whole') : g.kind === 'presale' ? rooms + ' · ' + t('fy.kind.presale') : rooms
}
// a month's rent: to rent, a shop rented or handed over
export const rangeMonthly = (g: HouseRange) => g.deal === 'rent' || g.deal === 'biz' && g.biz_deal !== 'sale'

export function mapError(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === 'HOUSE_BUILDING_NOT_FOUND') return t('fy.b.not_found')
    if (e.code === 'HOUSE_PLACE_NOT_FOUND') return t('fy.pl.gone')
    if (e.code === 'VALIDATION') return t('fy.pl.bad')
  }
  return (e as Error)?.message ?? String(e)
}

extend({
  'fy.map.show': ['地图', 'Map'],
  'fy.map.list': ['列表', 'List'],
  'fy.map.here': ['搜这一片', 'Search this area'],
  'fy.map.only': ['只看地图这一片', 'This part of the map only'],
  'fy.map.cut': ['这一片房源太多，只画了 {n} 套，放大地图看全部', 'Too many homes here: {n} drawn, zoom in to see them all'],
  'fy.map.n': ['{n} 套', '{n} homes'],
  'fy.map.circle': ['个人的房子只画大概在哪（500 米的圈），门牌约好看房后发布人给', 'A house shows only roughly where it is (a 500 m circle); its door is given once a visit is agreed'],
  'fy.map.see_b': ['看这栋楼的 {n} 套 ›', 'See its {n} homes ›'],
  'fy.map.see': ['看房源 ›', 'See the home ›'],
  'fy.map.none': ['这一片没有符合条件的房源', 'No homes here match'],
  'fy.map.month': ['/月', '/mo'],
  'fy.map.too_big': ['地图范围太大，放大一点再搜', 'That part of the map is too big: zoom in and search again'],
  'fy.b.title': ['楼盘', 'Building'],
  'fy.b.rent': ['在租 {n} 套', '{n} to rent'],
  'fy.b.sale': ['在售 {n} 套', '{n} for sale'],
  'fy.b.biz': ['商铺写字楼 {n} 套', '{n} shops and offices'],
  'fy.b.ranges': ['每种户型的挂牌价', 'What each kind asks'],
  'fy.b.ranges_none': ['现在没有在租在售的房源，没有价格可比', 'Nothing out now, so no prices to compare'],
  'fy.b.median': ['中间价 {p}', 'middle {p}'],
  'fy.b.ask_note': ['这是挂牌价，不是成交价', 'These are asking prices, not what was paid'],
  'fy.b.homes': ['这栋楼的房源', 'Homes in this building'],
  'fy.b.none': ['这栋楼现在没有在租在售的房源', 'Nothing to rent or buy in this building now'],
  'fy.b.near': ['附近的楼盘', 'Buildings nearby'],
  'fy.b.near_line': ['{km} · {n} 套', '{km} · {n} homes'],
  'fy.b.not_found': ['没有这栋楼', 'No such building'],
  'fy.b.point': ['楼盘的位置是公开的地方；个人房子的门牌不会出现在这里', 'A building is a public place; no house\'s door is shown here'],
  'fy.b.see': ['看这栋楼', 'See the building'],
  'fy.same.rent': ['同楼盘同户型在租 {n} 套：{range}，中间价 {median}', '{n} like it to rent in the building: {range}, the middle {median}'],
  'fy.same.sale': ['同楼盘同户型在售 {n} 套：{range}，中间价 {median}', '{n} like it for sale in the building: {range}, the middle {median}'],
  'fy.pl.title': ['常去的地方', 'Places you often go'],
  'fy.pl.intro': ['存 2 个常去的地方（公司、学校），列表和房源页会写离它多远（直线距离），也能按它排。只有你自己看得到。', 'Keep two places you often go (work, school): lists and homes say how far they are (in a straight line), and can be ordered by it. Only you see them.'],
  'fy.pl.work': ['公司', 'work'],
  'fy.pl.school': ['学校', 'school'],
  'fy.pl.other': ['其他', 'other'],
  'fy.pl.name_ph': ['叫什么（如 健身房）', 'Its name (a gym)'],
  'fy.pl.pick': ['在地图上选', 'Pick on the map'],
  'fy.pl.change': ['换地方', 'Move it'],
  'fy.pl.drop': ['删掉', 'Remove'],
  'fy.pl.add': ['加一个常去的地方', 'Add a place'],
  'fy.pl.save': ['保存', 'Save'],
  'fy.pl.saved': ['已保存', 'Saved'],
  'fy.pl.km': ['离{name} {km}', '{km} from {name}'],
  'fy.pl.set': ['常去的地方', 'Places you often go'],
  'fy.pl.set_long': ['设置常去的地方，看离它多远', 'Keep places you often go, to see how far'],
  'fy.pl.sort': ['离{name}近', 'Nearest to {name}'],
  'fy.pl.straight': ['直线距离', 'in a straight line'],
  'fy.pl.gone': ['这个地方已经删掉了', 'That place is gone'],
  'fy.pl.bad': ['没存上：名字最多 20 个字，地方在地图上选', 'Not saved: a name of up to 20 characters, and a place on the map'],
  'fy.pl.need_point': ['先在地图上选好地方', 'Pick the place on the map first'],
  'fy.pl.need_name': ['写一下叫什么', 'Give it a name'],
})
