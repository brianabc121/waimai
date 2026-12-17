// The order desk's addresses (docs/MANUAL_ADDRESS_DESIGN.md): who put a pin
// where it is, and what staff are told about a pin before they order.
import { contains, dist, nearestOnRing, plane, type LatLng } from './geo'
import type { Zone } from './types'

// Who put the pin where it is (PinSources on the server).
// compound: the pin of a compound, used for a building of it (docs/ADDRESS_UNIT_DESIGN.md §20)
export type PinSource = '' | 'mine' | 'book' | 'store' | 'google' | 'paste' | 'chat' | 'staff' | 'rider' | 'compound'

// pinTag: the mark a pin carries, and whether it is to be trusted (§9):
// the customer sent it or the rider stood there (green); somebody's guess (yellow); an
// address used before says nothing more than that (no mark).
export function pinTag(s: string | undefined): { key: string; tone: 'ok' | 'warn' } | null {
  switch (s) {
    case 'rider': return { key: 'mad.pin.rider', tone: 'ok' }
    case 'paste': case 'chat': return { key: 'mad.pin.sent', tone: 'ok' }
    case 'google': return { key: 'mad.pin.google', tone: 'warn' }
    case 'staff': return { key: 'mad.pin.staff', tone: 'warn' }
    case 'compound': return { key: 'mad.pin.compound', tone: 'warn' }
    default: return null
  }
}

// The straight line between two points, in metres.
export function metres(a: LatLng, b: LatLng): number {
  const p = plane(a)
  return dist(p.to(a), p.to(b))
}

// The first area containing the pin wins, then the nearest within the store's
// tolerance, as in the server's matchZone. These outlines are staff only.
export function zoneAt(zones: Zone[], at: LatLng, toleranceM = 0): Zone | null {
  const p = plane(at)
  const origin = p.to(at)
  let closest: Zone | null = null
  let nearest = Infinity
  for (const z of zones) {
    if (!z.active || z.polygon.length < 3) continue
    const ring = p.ring(z.polygon)
    if (contains(ring, origin)) return z
    if (toleranceM <= 0) continue
    const distance = nearestOnRing(origin, ring).d
    if (distance < nearest - 1e-6) {
      closest = z
      nearest = distance
    }
  }
  return nearest <= toleranceM ? closest : null
}

// farLimit: a pin further from the store than this is probably in the wrong
// town (a street of the same name, §9): half as far again as the furthest
// corner of the store's areas. null when the store has no areas drawn.
export function farLimit(zones: Zone[], shop: LatLng): number | null {
  const corners = zones.filter(z => z.active).flatMap(z => z.polygon)
  if (!corners.length) return null
  return 1.5 * Math.max(...corners.map(c => metres(shop, c)))
}
