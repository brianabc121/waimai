// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md):
// "4001 trump tower makati" and "makati Trump tower 4001" are the place
// "trump tower makati" and the unit 4001. Plain rules, no model (section 4):
// units with a mark first (Unit 1203, 12F, #12-03, 12楼1203室), then a bare
// number where a unit is written; a street's house number, a building's own
// number, a postcode or a lot stay in the address. Only one unit, the first;
// what is not sure is left alone. Tested by itself (tests/unitsplit.test.mjs).

// from: where the unit starts in the text given, to: where it ends (for the mark
// over the address box); address: the text without it.
export interface UnitSpan { unit: string; address: string; from: number; to: number }

export interface UnitOpts {
  // places: the store's city, province and district, to tell a postcode ("Makati 1227")
  places?: (string | undefined | null)[]
  // skip: units said not to be one (lower case)
  skip?: string[]
  // keep: a unit put in front of a place chosen for it, taken as a unit whatever follows
  keep?: string
}

// Units with a mark: floors, rooms, blocks ("12楼1203室", "5栋2单元801", "Unit 1203",
// "12F", "#12-03"). Each must have a digit or a Chinese mark, see unitMarks.
export const CN_UNIT = /(?:[A-Za-z\d]+\s*(?:栋|幢|座|号楼)\s*)?(?:\d+\s*单元\s*)?(?:-?\d+\s*(?:楼|层)\s*)?(?:[A-Za-z]?\d+[A-Za-z]?\s*(?:室|号房|房))?/g
export const EN_UNIT = /(?:\b(?:unit|rm|room|flat|apt|apartment|suite)\.?\s*#?\s*[A-Za-z\d-]{1,8}\b|\b\d{1,3}\s*\/?\s*F\b|#\s*\d{1,3}-\d{1,5}\b)/gi

// unitMarks: every unit with a mark in s, in order.
export function unitMarks(s: string): { at: number; s: string }[] {
  const out: { at: number; s: string }[] = []
  for (const re of [CN_UNIT, EN_UNIT]) {
    for (const m of s.matchAll(re)) {
      const u = m[0].trim()
      if (u && /[楼层室房单元栋幢座\d]/.test(u) && (re === EN_UNIT || /[楼层室房单元栋幢座]/.test(u))) out.push({ at: m.index!, s: m[0].trimEnd() })
    }
  }
  return out.sort((a, b) => a.at - b.at)
}

const words = (s: string) => new Set(s.split(' '))
// a street's house number comes before these ("6750 Ayala Ave")
const STREET = words('st street ave avenue av road rd blvd boulevard drive dr lane ln highway hwy ext extension')
// a building's own number comes after these ("Tower 2", "Phase 3"): a unit there has three digits or more
const BUILDING = words('tower towers residences residence condo condominium building bldg place plaza suites center centre mall hotel court heights manor mansion gardens garden square park city phase wing')
// numbers of a village, an area, a lot or a road's kilometre: never a unit
const AREA = words('brgy barangay purok zone sitio blk block lot km sector district village subd subdivision')
// names a postcode can sit by, beside the store's own
const PLACES = ['metro manila', 'manila', 'ncr', 'philippines']
// a bare number written as a unit: 4001, 4001A, #4001, 40-01, L-1
const BARE = /^#?(?:\d{2,5}[a-z]?|\d{1,3}-[a-z\d]{1,4}|[a-z]-\d{1,4})$/i
// 7-Eleven is where people meet, not a unit
const SHOP = /^#?7-?11$/

interface Tok { s: string; w: string; from: number; to: number; cut: boolean }
const word = (s: string) => s.toLowerCase().replace(/^[("'[]+|[)"'\].:]+$/g, '')
const digits = (s: string) => (s.match(/\d/g) ?? []).length
const tidy = (s: string) => s.replace(/\s+/g, ' ').replace(/\s+([,，;；])/g, '$1').replace(/([,，;；])(?:\s*[,，;；])+/g, '$1')
  .replace(/^[\s,，;；、.。-]+|[\s,，;；、-]+$/g, '')
// full-width letters and digits as plain ones, one for one, so places in the text stay
const plain = (s: string) => s.replace(/[！-～]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xFEE0))

function tokens(s: string): Tok[] {
  const out: Tok[] = []
  for (const m of s.matchAll(/[^\s,，;；、]+/g)) {
    const from = m.index!, to = from + m[0].length
    out.push({ s: m[0], w: word(m[0]), from, to, cut: false })
  }
  // cut: a comma (or the like) between this word and the next
  for (let i = 0; i < out.length - 1; i++) out[i].cut = /[,，;；、]/.test(s.slice(out[i].to, out[i + 1].from))
  return out
}

// placeBy: a place's name right before ts[i] (side -1) or right after it (side 1)
function placeBy(ts: Tok[], i: number, side: -1 | 1, places: string[]): boolean {
  const one = ts[i + side]?.w, two = side < 0 ? [ts[i - 2]?.w, one].join(' ') : [one, ts[i + 2]?.w].join(' ')
  return [one, two].some(x => !!x && (places.includes(x) || places.includes(x.replace(/\s+city$/, ''))))
}

// bare: a number standing by itself at ts[i] reads as a unit.
function bare(ts: Tok[], i: number, places: string[]): boolean {
  const t = ts[i]
  if (!BARE.test(t.w) || SHOP.test(t.w)) return false
  // part of a phone number: numbers next to each other, seven digits or more
  let a = i, b = i
  while (a > 0 && /^\d+$/.test(ts[a - 1].w) && !ts[a - 1].cut) a--
  while (b < ts.length - 1 && /^\d+$/.test(ts[b + 1].w) && !ts[b].cut) b++
  if (b > a && ts.slice(a, b + 1).reduce((n, x) => n + digits(x.w), 0) >= 7) return false
  // a house number: a street word comes before any building word, up to three words on
  for (let j = i + 1; j <= i + 3 && j < ts.length; j++) {
    if (BUILDING.has(ts[j].w)) break
    if (STREET.has(ts[j].w) || /^[路街道巷弄号]/.test(ts[j].w)) return false
    if (ts[j].cut) break
  }
  const lead = i === 0 || ts[i - 1].cut
  // a postcode: four digits after the city ("Makati 1227"), or starting a part before it ("…, 1210 Metro Manila")
  if (/^\d{4}$/.test(t.w) && (placeBy(ts, i, -1, places) || (lead && placeBy(ts, i, 1, places)))) return false
  if (lead) return true
  const prev = ts[i - 1].w
  if (AREA.has(prev) || STREET.has(prev)) return false
  // after a building's name or any other word: three digits or more ("Tower 2" is a name)
  return digits(t.w) >= 3
}

// splitUnit finds the unit in an address typed as one line; null when there is
// none, or nothing would be left of the address.
export function splitUnit(text: string, o: UnitOpts = {}): UnitSpan | null {
  if (!text) return null
  const s = plain(text)
  const skip = new Set((o.skip ?? []).map(x => x.toLowerCase()))
  const places = [...PLACES, ...(o.places ?? []).filter((x): x is string => !!x).map(x => x.toLowerCase().trim())]
  const done = (from: number, to: number): UnitSpan | null => {
    const address = tidy(s.slice(0, from) + ' ' + s.slice(to))
    return /\p{L}/u.test(address) ? { unit: tidy(s.slice(from, to)), address, from, to } : null
  }
  const keep = o.keep?.trim()
  if (keep && !skip.has(keep.toLowerCase()) && s.toLowerCase().startsWith(keep.toLowerCase()) && /^[\s,，]/.test(s.slice(keep.length))) {
    return done(0, keep.length)
  }
  const ts = tokens(s)
  // every piece that reads as a unit, in order
  const found: { from: number; to: number }[] = unitMarks(s).map(m => ({ from: m.at, to: m.at + m.s.length }))
  ts.forEach((t, i) => { if (bare(ts, i, places)) found.push({ from: t.from, to: t.to }) })
  const left = found.filter(p => !skip.has(tidy(s.slice(p.from, p.to)).toLowerCase())).sort((a, b) => a.from - b.from)
  if (!left.length) return null
  // the first, with the pieces right next to it ("40F 4001", "Unit 4001")
  let { from, to } = left[0]
  for (const p of left.slice(1)) {
    if (p.from < to) { to = Math.max(to, p.to); continue }
    if (/^[\s,，]*$/.test(s.slice(to, p.from))) to = p.to
    else break
  }
  return done(from, to)
}

// inStreet: the unit's number is in a place's own address ("6750 Ayala Avenue"):
// it was the street's house number, not a unit.
export function inStreet(unit: string, place: string): boolean {
  const n = plain(unit).replace(/^#/, '').toLowerCase()
  return !!n && tokens(plain(place)).some(t => t.w.replace(/^#/, '') === n)
}
