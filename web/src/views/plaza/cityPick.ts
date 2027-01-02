// What the plaza's picker of cities lists (docs/PLAZA_RADIUS_DESIGN.md
// §14.4, brian 2027-01-02: "需要按照之前的 国家/省/市 这样的方式来展示"): the
// countries, their provinces and the cities of the addresses in them. A city
// of the plaza made of several (Makati, Pasay) is under each of its cities.
// Loaded with the picker, and so are its texts.
import type { PlazaCity, PlazaCityList, PlazaSpot } from '../../plaza'
import { extend } from '../../i18n'

export interface PickCity { key: string; plaza: PlazaCity; spot: PlazaSpot; name: string; stores: number; open: boolean; country: string; province: string }
export interface PickProvince { name: string; cities: PickCity[]; stores: number }
export interface PickCountry { code: string; name: string; provinces: PickProvince[]; cities: number; stores: number }

const busiest = <T extends { stores: number; name: string }>(a: T, b: T) => b.stores - a.stores || a.name.localeCompare(b.name)

// pickTree: the countries, the one of first before the others, then the
// busiest first, and so are the provinces and the cities. An address without
// a province (Singapore) is under the country's name.
export function pickTree(list: PlazaCityList, nameOf: (cc: string) => string, first = ''): PickCountry[] {
  const out = list.countries.map(c => {
    const name = nameOf(c.code), by = new Map<string, PickProvince>()
    for (const plaza of c.cities) {
      const spots = plaza.spots?.length ? plaza.spots : [{ province: '', city: plaza.name, name: plaza.name, stores: plaza.stores }]
      for (const spot of spots) {
        const p = spot.province || name
        const at = by.get(p) ?? { name: p, cities: [], stores: 0 }
        by.set(p, at)
        at.cities.push({ key: [c.code, spot.province, spot.city, plaza.id].join('/'), plaza, spot, name: spot.name, stores: spot.stores, open: plaza.open, country: name, province: p })
        at.stores += spot.stores
      }
    }
    const provinces = [...by.values()].sort(busiest)
    for (const p of provinces) p.cities.sort(busiest)
    return { code: c.code, name, provinces, cities: provinces.reduce((n, p) => n + p.cities.length, 0), stores: provinces.reduce((n, p) => n + p.stores, 0) }
  }).filter(c => c.cities)
  return out.sort((a, b) => Number(b.code === first) - Number(a.code === first) || busiest(a, b))
}

const all = (tree: PickCountry[]) => tree.flatMap(c => c.provinces).flatMap(p => p.cities)

// pickOf finds the city looked at: seen is the plaza's city under the name it
// has on the page. Under a name of none of its cities ("大马尼拉") it is none
// of them: tick is then false, and the city is the busiest, whose province opens.
export function pickOf(tree: PickCountry[], seen: PlazaCity | null): { city: PickCity; tick: boolean } | null {
  const mine = seen ? all(tree).filter(c => c.plaza.id === seen.id).sort(busiest) : []
  if (!mine.length) return null
  const s = seen!.spot
  const city = mine.find(c => s ? c.spot.province === s.province && c.spot.city === s.city : c.name === seen!.name)
  return { city: city ?? mine[0], tick: !!city }
}

// fold: how what is typed is compared: capitals and the marks on Latin
// letters make no difference ("Paranaque" finds Parañaque, "da nang" Đà Nẵng)
export const fold = (s: string) => s.normalize('NFC').replace(/[\u00c0-\u024f\u1e00-\u1eff]/g, c => c.normalize('NFD')[0]).toLowerCase().replace(/đ/g, 'd')

// pickFind: the cities a text finds by their own name, their province's,
// their country's (alias: its English name) or the plaza's: a name that
// starts with it first, then any city's name, then the others; the busiest first
export function pickFind(tree: PickCountry[], q: string, alias: (cc: string) => string = () => ''): PickCity[] {
  const w = fold(q.trim())
  if (!w) return []
  const has = (...names: string[]) => names.some(n => fold(n).includes(w))
  return all(tree).map(c => ({
    c, at: fold(c.name).startsWith(w) || fold(c.spot.city).startsWith(w) ? 0 : has(c.name, c.spot.city) ? 1
      : has(c.province, c.country, alias(c.plaza.country), c.plaza.name) ? 2 : -1,
  })).filter(x => x.at >= 0).sort((a, b) => Number(b.c.open) - Number(a.c.open) || a.at - b.at || busiest(a.c, b.c)).map(x => x.c)
}

extend({
  'pzc.find': ['搜国家、省、市', 'Country, province or city'],
  'pzc.now': ['正在看 · {path}', 'Viewing · {path}'],
  'pzc.here': ['你在这里', 'You are here'],
  'pzc.back': ['回到我所在的 {city}', 'Back to {city}, where I am'],
  'pzc.country': ['国家', 'Country'],
  'pzc.province': ['省', 'Province'],
  'pzc.city': ['市', 'City'],
  'pzc.more': ['更多城市', 'More cities'],
  'pzc.more_note': ['有店入驻后自动出现', 'Listed once a store opens there'],
  'pzc.foot': ['看的是所选城市附近 {km} 公里，不会改收货地址', 'You see what is within {km} km of the city. Your delivery address stays the same'],
  'pzc.none': ['没有找到“{q}”，换个国家、省或市的名字试试', 'Nothing found for “{q}”. Try another country, province or city'],
})
