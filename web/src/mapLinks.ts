// Where the customer is, from what they sent (docs/MANUAL_ADDRESS_DESIGN.md
// §6): a Google Maps link (long, or short for the server to open), the one
// WhatsApp makes of a shared location, Apple Maps and Waze links,
// coordinates, a Plus Code. Plain rules, read in the browser; tested by
// itself (tests/maplinks.test.mjs).
import type { LatLng } from './geo'

export interface MapFind {
  // the point; none for a short link (the server opens it) or a link with only a name
  at?: LatLng
  // the place's name, when the link says it ("/maps/place/Asten+Residences/")
  name?: string
  // a short Google Maps link (maps.app.goo.gl, goo.gl/maps)
  short?: string
  // the point came from a Plus Code; link: from a link
  plus?: boolean; link?: boolean
  // the text with what was found taken out: the rest of a pasted message
  rest: string
}

const ok = (lat: number, lng: number): LatLng | undefined =>
  Number.isFinite(lat) && Number.isFinite(lng) && Math.abs(lat) <= 90 && Math.abs(lng) <= 180 && !(lat === 0 && lng === 0) ? [lat, lng] : undefined

// "14.5547,121.0244", "14.5547, 121.0244", "14.5547 121.0244"
const PAIR = /(-?\d{1,2}(?:\.\d+)?)\s*(?:,|，|%2C|\s)\s*\+?(-?\d{1,3}(?:\.\d+)?)/i
const pair = (s: string | null | undefined): LatLng | undefined => {
  const m = s?.trim().match(new RegExp('^' + PAIR.source + '$', 'i'))
  return m ? ok(Number(m[1]), Number(m[2])) : undefined
}

// google.com, www.google.com.ph, maps.google.co.uk
const googleHost = (h: string) => /(^|\.)google\.[a-z]{2,3}(\.[a-z]{2,3})?$/.test(h)
const words = (s: string) => decodeURIComponent(s.replace(/\+/g, ' ')).replace(/\s+/g, ' ').trim()

// readMapUrl: what one link says; null when it is not a map's link.
export function readMapUrl(raw: string): Omit<MapFind, 'rest' | 'link'> | null {
  let u: URL
  try { u = new URL(/^https?:\/\//i.test(raw) ? raw : 'https://' + raw) } catch { return null }
  const h = u.hostname.toLowerCase(), q = u.searchParams
  if (h === 'maps.app.goo.gl' || (h === 'goo.gl' && u.pathname.startsWith('/maps'))) return { short: u.toString() }
  if (googleHost(h) && (h.startsWith('maps.') || u.pathname.startsWith('/maps'))) {
    let name: string | undefined
    const seg = u.pathname.match(/\/maps\/(?:place|search|dir\/[^/]*)\/([^/]+)/)
    if (seg) {
      const s = words(seg[1])
      if (pair(s)) return { at: pair(s) }
      if (s && !s.startsWith('@')) name = s
    }
    // the place's own point comes before the map's middle (@…)
    const own = u.href.match(/!3d(-?\d+(?:\.\d+)?)!4d(-?\d+(?:\.\d+)?)/)
    const at = (own ? ok(Number(own[1]), Number(own[2])) : undefined)
      ?? ['q', 'query', 'll', 'center', 'destination', 'daddr', 'sll'].map(k => pair(q.get(k))).find(Boolean)
      ?? (() => { const m = u.pathname.match(/@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)/); return m ? ok(Number(m[1]), Number(m[2])) : undefined })()
    if (!name) {
      const t = q.get('q') ?? q.get('query')
      if (t && !pair(t)) name = t.trim()
    }
    return at || name ? { at, name } : null
  }
  if (h === 'maps.apple.com' || h === 'maps.apple') {
    const at = ['coordinate', 'll', 'sll', 'q'].map(k => pair(q.get(k))).find(Boolean)
    const n = q.get('name') ?? (pair(q.get('q')) ? null : q.get('q')) ?? q.get('address')
    return at || n ? { at, name: n?.trim() || undefined } : null
  }
  if (h === 'waze.com' || h.endsWith('.waze.com')) {
    const to = q.get('to')
    const at = pair(q.get('ll')) ?? (to?.startsWith('ll.') ? pair(to.slice(3)) : undefined)
    return at ? { at } : null
  }
  return null
}

// ---- Plus Codes (Open Location Code: https://github.com/google/open-location-code) ----

const OLC = '23456789CFGHJMPQRVWX'
const PAIRS = [20, 1, 0.05, 0.0025, 0.000125]

// olcDecode: the middle of the area a full code names.
function olcDecode(code: string): LatLng | undefined {
  const d = code.toUpperCase().replace('+', '').replace(/0+$/, '')
  if (d.length < 2 || [...d].some(c => !OLC.includes(c))) return undefined
  let lat = 0, lng = 0, hLat = 0, hLng = 0
  for (let i = 0; i < Math.min(10, d.length); i += 2) {
    const r = PAIRS[i / 2]
    lat += OLC.indexOf(d[i]) * r; lng += OLC.indexOf(d[i + 1] ?? '2') * r
    hLat = hLng = r
  }
  for (let i = 10; i < d.length; i++) {
    hLat /= 5; hLng /= 4
    const x = OLC.indexOf(d[i])
    lat += Math.floor(x / 4) * hLat; lng += (x % 4) * hLng
  }
  return ok(Math.min(90, lat - 90 + hLat / 2), lng - 180 + hLng / 2)
}

// The first n digits of the code of a point.
function olcHead(at: LatLng, n: number): string {
  let lat = Math.min(Math.max(at[0], -90), 89.9999999) + 90, lng = ((at[1] + 180) % 360 + 360) % 360, out = ''
  for (let i = 0; i < n / 2; i++) {
    const r = PAIRS[i]
    const a = Math.floor(lat / r), b = Math.floor(lng / r)
    out += OLC[a] + OLC[b]
    lat -= a * r; lng -= b * r
  }
  return out
}

// plusCode reads a full code, or a short one ("H2V8+V9 Makati") nearest to
// near; a short one only means somewhere within 40 km of near.
export function plusCode(code: string, near?: LatLng | null): LatLng | undefined {
  const c = code.toUpperCase(), sep = c.indexOf('+')
  if (sep === 8) return olcDecode(c)
  if (sep < 2 || sep > 8 || sep % 2 || !near) return undefined
  const pad = 8 - sep, r = 20 ** (2 - pad / 2), half = r / 2
  const at = olcDecode(olcHead(near, pad) + c)
  if (!at) return undefined
  let [lat, lng] = at
  if (near[0] + half < lat && lat - r >= -90) lat -= r
  else if (near[0] - half > lat && lat + r <= 90) lat += r
  if (near[1] + half < lng) lng -= r
  else if (near[1] - half > lng) lng += r
  const k = (Math.PI / 180) * 6371000
  const far = Math.hypot((lat - near[0]) * k, (lng - near[1]) * k * Math.cos(near[0] * Math.PI / 180))
  return far <= 40000 ? ok(lat, lng) : undefined
}

// ---- in a pasted text ----

const URLS = /(?:https?:\/\/|(?<![\w.])(?=(?:maps\.app\.goo\.gl|goo\.gl\/maps|maps\.google\.|maps\.apple\.com|(?:www\.)?waze\.com)))[^\s<>"'，。、）)]+/gi
const PLUS = /(?<![\w+])([23456789CFGHJMPQRVWX]{2,8}\+[23456789CFGHJMPQRVWX]{2,3})(?![\w+])/i
// coordinates written out: at least three decimals each, so a phone number is never one
const COORDS = /(?<![\d.])(-?\d{1,2}\.\d{3,})\s*(?:,|，|\s)\s*(-?\d{1,3}\.\d{3,})(?![\d.])/

const cut = (s: string, from: number, len: number) => (s.slice(0, from) + ' ' + s.slice(from + len))
  .replace(/[ \t]+/g, ' ').replace(/ *\n */g, '\n').replace(/\n{2,}/g, '\n').trim()

// findMapLink: the location in a pasted text, if it has one; near is the
// store (short Plus Codes are read near it).
export function findMapLink(text: string, near?: LatLng | null): MapFind | null {
  const s = text.normalize('NFKC')
  for (const m of s.matchAll(URLS)) {
    const r = readMapUrl(m[0].replace(/[.,;:!?]+$/, ''))
    if (r) return { ...r, link: true, rest: cut(s, m.index!, m[0].length) }
  }
  const c = s.match(COORDS)
  if (c) {
    const at = ok(Number(c[1]), Number(c[2]))
    if (at) return { at, rest: cut(s, c.index!, c[0].length) }
  }
  const p = s.match(PLUS)
  if (p) {
    const at = plusCode(p[1], near)
    if (at) return { at, plus: true, rest: cut(s, p.index!, p[0].length) }
  }
  return null
}
