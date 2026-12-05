// Address suggestions, one module for every box an address is typed into
// (docs/ADDRESS_BOOK_DESIGN.md section 11): the order desk and the
// customer's place picker. The rule is the same everywhere: our own
// addresses first (the server's one module, app.SuggestAddresses), and
// Google only when nothing of ours matches or the person asks for more.
import { get, post } from './api'
import type { LatLng } from './geo'
import type { Place } from './maps'
import { addrParts } from './place'
import type { AddressHint } from './types'

// Who asks. desk: staff at a store's order desk (the phone the order is for,
// and the brand); otherwise a customer, at a store (slug) or around a point.
export type Ask =
  | { q: string; desk: number; brand: number | string; phone?: string }
  | { q: string; slug?: string; near?: LatLng | null }

// ownAddresses: what we have for the typed words. [] when the server cannot be reached.
export async function ownAddresses(ask: Ask): Promise<AddressHint[]> {
  const q = encodeURIComponent(ask.q.trim())
  let url: string
  if ('desk' in ask) url = `/merchant/branches/${ask.desk}/address-hints?q=${q}&phone=${encodeURIComponent(ask.phone ?? '')}&brand=${ask.brand}`
  else if (ask.slug || ask.near) {
    // with a point too, each place says how far from it it is
    url = `/address-suggest?q=${q}` + (ask.slug ? `&slug=${encodeURIComponent(ask.slug)}` : '') + (ask.near ? `&lat=${ask.near[0]}&lng=${ask.near[1]}` : '')
  } else return []
  return (await get<{ addresses: AddressHint[] }>(url).catch(() => ({ addresses: [] as AddressHint[] }))).addresses ?? []
}

// nearbyAddresses: the address book's places within a kilometre of the pin,
// nearest first (docs/ADDRESS_PICK_DESIGN.md 5.2). [] when the server cannot be reached.
export async function nearbyAddresses(at: LatLng): Promise<Place[]> {
  const r = await get<{ addresses: AddressHint[] }>(`/address-suggest?lat=${at[0]}&lng=${at[1]}`).catch(() => ({ addresses: [] as AddressHint[] }))
  return (r.addresses ?? []).map(hintPlace).filter(p => p.at)
}

// reportPlace: "this place is wrong" (section 10.4); reason name, place, gone or other.
export const reportPlace = (book: number, r: { reason: string; note?: string; lat?: number; lng?: number }) =>
  post<{ ok: boolean }>(`/address-book/${book}/report`, r)

// Nothing of ours matches: Google is asked by itself after this pause, for at least this many letters.
export const AUTO_WAIT = 400, AUTO_MIN = 3
export const googleNext = (ours: AddressHint[], q: string) => !ours.length && [...q.trim()].length >= AUTO_MIN

// hintPlace shows one of our addresses the way a Google suggestion is shown:
// the place's name, then the street.
export function hintPlace(h: AddressHint): Place {
  const p = addrParts({ address_line: h.line, place_name: h.place_name })
  return { label: p.name, detail: p.street || undefined, id: h.place_id || undefined, at: h.lat != null && h.lng != null ? [h.lat, h.lng] : undefined, own: true,
    book: h.book_id || undefined, popular: h.popular || undefined, distance_m: h.distance_m ?? undefined }
}
