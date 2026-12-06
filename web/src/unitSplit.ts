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
// "12F", "#12-03"). Chinese ones are taken whole, the floor with the room after
// it (section 14): "地下室3楼", "B1层", "负一楼", "3楼301", "5F-2", "5楼之2",
// "A座1201", "3号楼1205", "5栋2单元801"; Chinese numerals and traditional
// characters too ("三樓"). A street's house number ("65号") is never one.
const HAN_N = '一二三四五六七八九十两兩〇零'
const NUM = `[\\d${HAN_N}]{1,3}`
// a building or a block: "A座", "5栋", "3号楼" (not "65号楼下" or "12号楼前", by No. 65 or 12)
const BLD = `(?:[A-Za-z\\d]{1,4}|[${HAN_N}]{1,3})\\s*(?:栋|棟|幢|座|[号號][楼樓](?![下上顶頂底前后後旁对對门門口边邊]))`
const UNI = `${NUM}\\s*(?:单元|單元)`
// a floor: "3楼", "三樓", "12层", "5F"; below the ground "地下室3楼", "地下一层", "负一楼", "-1楼", "B1层"
// ("149F号" is a house number with a letter, not the 149th floor)
const FLR = `(?:(?:地下室?|负|負)\\s*|[-－Bb])?${NUM}(?:\\s*(?:楼|层|樓|層)|[Ff](?![A-Za-z号號]))`
// what a room, a shop or a bed is called after its number: "301室", "101号室", "1203号房", "301铺", "301號舖", "12床"
const ROOM_END = '(?:[号號]?室|[号號]房|房|[号號]?[铺舖]|床位?)'
const ROOM = `(?:[A-Za-z]?\\d{1,5}[A-Za-z]?|[A-Za-z])\\s*${ROOM_END}`
// the room right after a floor or a block: "301", "-2", "之2", "之一", "1201号", "A室"
const AFTER = `(?:\\s*${ROOM}|之[${HAN_N}]{1,3}|(?:[-－之]\\s*)?[A-Za-z]?\\d{1,5}[A-Za-z]?(?:\\s*(?:${ROOM_END}|[号號]))?)`
// not inside a number or a word ("12345楼" is no floor), but right after one when the unit starts in Chinese ("Park 12地下室")
export const CN_UNIT = new RegExp('(?:(?=[^\\dA-Za-z\\-－])|(?<![\\dA-Za-z]))(?:' + [
  `(?:${BLD}\\s*)?(?:${UNI}\\s*)?${FLR}${AFTER}?`,
  `(?:${BLD}\\s*)?${UNI}${AFTER}?`,
  `${BLD}${AFTER}?`,
  ROOM,
  // said what it is: "房号1203", "单位 12" ("门牌281号" is the street's house number, not one)
  '(?:房[号號]|房[间間][号號]?|[单單]位)\\s*[:：]?\\s*[A-Za-z]?\\d{1,5}[A-Za-z]?(?:-\\d{1,5})?',
  // the basement itself; "B3", "L3-12", "B1-05" written by a Chinese address (a basement, a mall's level)
  '地下室',
  '(?<=\\p{Script=Han}\\s*)[BbLl]\\d{1,2}(?:-\\d{1,4})?(?![\\dA-Za-z])',
  // building, unit and room with dashes by a Chinese address: "万科城5-1-302", "12号1-302"
  // (not "12-14号", house numbers; not a phone number)
  '(?<=\\p{Script=Han}\\s*)(?<!(?:电话|電話|手机|手機|[Tt][Ee][Ll])[:：]?\\s*)\\d{1,3}(?:-\\d{1,3})?-\\d{2,5}(?![\\d-]|\\s*[号號弄巷])',
].join('|') + ')', 'gu')
export const EN_UNIT = new RegExp([
  '\\b(?:unit|rm|room|flat|apt|apartment|suite|shop|stall|kiosk)\\.?\\s*#?\\s*[A-Za-z\\d-]{1,8}\\b',
  // floors: "12F", "12/F", "G/F", "UG/F", "20th floor", "3rd flr", "Level 3", "Fl. 12", "ground floor"
  '\\b\\d{1,3}\\s*\\/?\\s*F\\b(?![号號])',
  '\\b(?:G|UG|LG|M|B\\d{0,2})\\s*\\/\\s*F\\b',
  '\\b\\d{1,3}(?:st|nd|rd|th)?\\s*(?:floor|flr|fl)\\b\\.?',
  '\\b(?:level|lvl|floor|flr|fl)\\.?\\s*\\d{1,3}\\b',
  '\\bground\\s*(?:floor|flr|fl)\\b',
  // "#12-03", "#B1-05"; a mall's "L3-12", "B1-05"
  '#\\s*[A-Za-z]?\\d{1,3}-\\d{1,5}\\b',
  '\\b[LB]\\d{1,2}-\\d{1,4}\\b',
].map(x => `(?:${x})`).join('|'), 'gi')

// unitMarks: every unit with a mark in s, in order; pieces found by both kinds
// of mark ("5F" in "5F-2") are one.
export function unitMarks(s: string): { at: number; s: string }[] {
  const all: { at: number; to: number }[] = []
  for (const re of [CN_UNIT, EN_UNIT]) {
    for (const m of s.matchAll(re)) {
      const u = m[0].trimEnd()
      // a digit, a Chinese mark with Chinese numerals ("负一楼"), or a floor said in words ("G/F",
      // "ground floor"); "Suites" is a name
      if (/\d/.test(u) || (re === CN_UNIT ? /[楼层室房元栋棟幢座樓層铺舖床]/.test(u) : /\/\s*F$|ground/i.test(u))) all.push({ at: m.index!, to: m.index! + u.length })
    }
  }
  all.sort((a, b) => a.at - b.at || b.to - a.to)
  const out: { at: number; to: number }[] = []
  for (const p of all) {
    const last = out[out.length - 1]
    if (last && p.at < last.to) last.to = Math.max(last.to, p.to)
    else out.push({ ...p })
  }
  return out.map(p => ({ at: p.at, s: s.slice(p.at, p.to) }))
}

const words = (s: string) => new Set(s.split(' '))
// a street's house number comes before these ("6750 Ayala Ave")
// (and in Malay, Indonesian, Thai, Spanish: "12 Jalan Ampang", "Soi 12", "Calle 5")
const STREET = words('st street ave avenue av road rd blvd boulevard drive dr lane ln highway hwy ext extension jalan jln jl lorong lrg persiaran lebuh lebuhraya soi thanon calle kalye')
// a building's own number comes after these ("Tower 2", "Phase 3"): a unit there has three digits or more
const BUILDING = words('tower towers residences residence condo condominium building bldg place plaza suites center centre mall hotel court heights manor mansion gardens garden square park city phase wing menara wisma')
// numbers of a village, an area, a lot or a road's kilometre: never a unit
const AREA = words('brgy barangay purok zone sitio blk block lot km sector district village subd subdivision')
// names a postcode can sit by, beside the store's own
const PLACES = ['metro manila', 'manila', 'ncr', 'philippines']
// a bare number written as a unit: 4001, 4001A, #4001, 40-01, L-1
const BARE = /^#?(?:\d{2,5}[a-z]?|\d{1,3}-[a-z\d]{1,4}|[a-z]-\d{1,4})$/i
// a Chinese street's name ends with these; a number after it is the house number
const CN_STREET = /(?:[路街道巷弄段里鄰邻村]|大道)$/
// 7-Eleven is where people meet, not a unit
const SHOP = /^#?7-?11$/

interface Tok { s: string; w: string; from: number; to: number; cut: boolean }
const word = (s: string) => s.toLowerCase().replace(/^[("'[]+|[)"'\].:]+$/g, '')
const digits = (s: string) => (s.match(/\d/g) ?? []).length
// (a minus before a number stays: "-1楼" is below the ground)
const tidy = (s: string) => s.replace(/\s+/g, ' ').replace(/\s+([,，;；])/g, '$1').replace(/([,，;；])(?:\s*[,，;；])+/g, '$1')
  .replace(/^(?:[\s,，;；、.。]|-(?!\d))+|[\s,，;；、-]+$/g, '')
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
    if (STREET.has(ts[j].w) || /^[路街道巷弄号號]/.test(ts[j].w)) return false
    if (ts[j].cut) break
  }
  // five digits after a place's name or a comma: a postcode ("…, 55100 Kuala Lumpur", "Bangkok 10110");
  // a unit has five only at the start or after a building's name
  if (/^\d{5}$/.test(t.w) && i > 0 && !BUILDING.has(ts[i - 1].w)) return false
  const lead = i === 0 || ts[i - 1].cut
  // a postcode: four digits after the city ("Makati 1227"), or starting a part before it ("…, 1210 Metro Manila")
  if (/^\d{4}$/.test(t.w) && (placeBy(ts, i, -1, places) || (lead && placeBy(ts, i, 1, places)))) return false
  if (lead) return true
  const prev = ts[i - 1].w
  // after a street, also a Chinese one ("人民路 128", "忠孝东路四段 100"): its house number
  if (AREA.has(prev) || STREET.has(prev) || CN_STREET.test(prev)) return false
  // after "电话", "Tel": a phone number ("电话 555-0123")
  if (/(?:电话|電話|手机|手機|tel|phone|mobile|cp|cell)[:：]?$/i.test(prev)) return false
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

// A Chinese house number: "65号", "100號", "5之1号" (not "3号楼", a building, or "12号房", a room)
const HOUSE = /\d+[A-Za-z]?(?:之\d+)?\s*[号號](?![楼樓房])/g
// the letters and digits of s, to tell whether a place says it
const bare_ = (s: string) => plain(s).toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, '')

// keptUnit: what of an address typed with its unit stays in front of the place
// chosen for it (sections 5 and 14). The unit found, unless it is the place's
// own house number ("6750 Ayala Avenue"). And what was typed after a Chinese
// house number ("福原街65号后门二楼" → "后门二楼") that the place does not say:
// rules miss some ways of writing it, and nothing typed is to be lost.
export function keptUnit(text: string, span: UnitSpan | null, place: string): string {
  const unit = span && !inStreet(span.unit, place) ? span.unit : ''
  const s = plain(text)
  const house = [...s.matchAll(HOUSE)].pop()
  if (!house) return unit
  const at = house.index! + house[0].length
  // the words after the house number, without the unit found there
  const inTail = !!span && span.from >= at
  const rest = tidy(inTail ? s.slice(at, span!.from) + ' ' + s.slice(span!.to) : s.slice(at))
  const said = bare_(place)
  if (!rest || rest.split(/[\s,，;；、]+/).every(w => !bare_(w) || said.includes(bare_(w)))) return unit
  // the house number goes too when the place does not have it ("某某大学3号宿舍楼502" picked as "某某大学")
  const num = house[0].match(/\d+/)![0]
  const tail = tidy(s.slice(new RegExp(`(?<!\\d)${num}(?!\\d)`).test(plain(place)) ? at : house.index!))
  return (inTail || !unit ? tail : `${unit} ${tail}`).slice(0, 100)
}
