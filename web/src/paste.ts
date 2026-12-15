// A pasted message read by the server (docs/ADDRESS_PASTE_DESIGN.md): what
// it found, and the text cut into the parts that show it in colour (section
// 5.2: name blue, number green, address red, unit gold, note grey, what was
// used for nothing underlined). A part tapped and said to be something else
// goes back to the server as a "kind", and the whole message is read again.
// Nothing here reads the message itself: the rules are only on the server
// (Q2), so a browser and the server can never disagree about them.
// Tested by tests/paste.test.mjs.
import type { AddressHint } from './types'

export type PasteKind = 'name' | 'phone' | 'address' | 'unit' | 'note' | 'none'
// what a part of the text shows: a field, a second number, a map link, used for nothing, or nothing said ('')
export type PartKind = PasteKind | 'alt' | 'point' | 'unused' | ''

// at: [from, to) in UTF-16, as String.slice counts; sure: the rules are sure
// of it; by: "rule", "you" (a part said to be this) or "member" (the order desk)
export interface PasteField { v: string; title?: string; at: [number, number][] | null; sure: boolean; by: string }
export interface PastePoint { lat: number | null; lng: number | null; name?: string; plus?: boolean; link?: boolean; failed?: boolean; at: [number, number][] | null }
export interface PasteForce { at: [number, number]; kind: PasteKind }
export interface PasteResult {
  fields: { name: PasteField | null; phone: PasteField | null; address: PasteField | null; building: PasteField | null; unit: PasteField | null; note: PasteField | null; point: PastePoint | null }
  alt: PasteField[] | null; unused: [number, number][] | null; places: AddressHint[] | null
  member: { no: number; name: string; saved: boolean } | null
  // cut: only the first n letters were read
  cut: boolean; n: number
  // the second batch: the paste's number (for "识别得不对" and what was
  // changed before saving); more: the rules are not sure and the model may be
  // asked (ask again with model); said: what the model said, to be sent back
  // when the paste is read again; model: how asking it went
  parse_id?: number; more?: boolean; said?: PasteForce[] | null; model?: '' | 'ok' | 'none' | 'failed' | 'limit'
}

export const PASTE_MAX = 1000

// lowHalf: the second half of a character written as two UTF-16 units (an emoji)
const lowHalf = (s: string, i: number) => i > 0 && i < s.length && (s.charCodeAt(i) & 0xfc00) === 0xdc00

// cutText keeps at most max units of the text, never half an emoji: a cut
// that would fall inside one comes before it (review 5b80f72 F02-41).
export function cutText(s: string, max: number): string {
  if (s.length <= max) return s
  return s.slice(0, lowHalf(s, max) ? max - 1 : max)
}
export const KINDS: PasteKind[] = ['name', 'phone', 'address', 'unit', 'note', 'none']

export interface Part { s: string; from: number; to: number; kind: PartKind; unsure?: boolean }

// parts cuts the text into runs of one kind. The address is painted first,
// so that the unit, a note or a name inside it shows as itself; a part the
// person said is nothing is shown as such over everything.
export function parts(text: string, r: PasteResult | null, kinds: PasteForce[] = []): Part[] {
  const n = text.length
  const kind: PartKind[] = new Array(n).fill('')
  const unsure: boolean[] = new Array(n).fill(false)
  const paint = (at: [number, number][] | null | undefined, k: PartKind, sure = true) => {
    for (const [a, b] of at ?? []) for (let i = Math.max(0, a); i < Math.min(n, b); i++) { kind[i] = k; unsure[i] = !sure }
  }
  if (r) {
    const f = r.fields
    paint(f.address?.at, 'address', f.address?.sure)
    paint(f.point?.at, 'point')
    paint(f.unit?.at, 'unit', f.unit?.sure)
    paint(f.note?.at, 'note', f.note?.sure)
    for (const x of r.alt ?? []) paint(x.at, 'alt', x.sure)
    paint(f.phone?.at, 'phone', f.phone?.sure)
    paint(f.name?.at, 'name', f.name?.sure)
    paint(r.unused, 'unused')
  }
  for (const k of kinds) if (k.kind === 'none') paint([k.at], 'none')
  const out: Part[] = []
  for (let i = 0; i < n;) {
    let j = i + 1
    // a pair of UTF-16 halves is never cut in two (review 5b80f72 F02-41)
    while (j < n && ((kind[j] === kind[i] && unsure[j] === unsure[i]) || lowHalf(text, j))) j++
    out.push({ s: text.slice(i, j), from: i, to: j, kind: kind[i], ...(unsure[i] && kind[i] ? { unsure: true } : {}) })
    i = j
  }
  return out
}

// retype says a part is of another kind: the kinds said before that overlap
// it are dropped (the newest word wins), and the part is trimmed of the
// spaces and marks around it. Saying a part is what it already shows
// (asIs) only takes back what was said of it.
export function retype(kinds: PasteForce[], text: string, at: [number, number], kind: PasteKind, asIs = false): PasteForce[] {
  let [a, b] = at
  while (a < b && /[\s,，、;；|:：]/.test(text[a])) a++
  while (b > a && /[\s,，、;；|:：]/.test(text[b - 1])) b--
  const kept = kinds.filter(k => k.at[1] <= a || k.at[0] >= b)
  return a < b && !asIs ? [...kept, { at: [a, b], kind }] : kept
}

// partKind is what a part shows as a field kind (for the menu: what it is now).
export const partKind = (p: Part): PasteKind | '' =>
  p.kind === 'alt' ? 'phone' : p.kind === 'point' ? 'address' : p.kind === 'unused' ? '' : p.kind

// filled lists the fields found, in the order the form has them.
export function filled(r: PasteResult): ('name' | 'phone' | 'unit' | 'note')[] {
  return (['name', 'phone', 'unit', 'note'] as const).filter(k => !!r.fields[k]?.v)
}

// noteWith is the rider note to fill in: the note found, then the other
// numbers (Q10: the first number is the phone, the rest go to the rider).
export function noteWith(r: PasteResult, other: string): string {
  const alt = (r.alt ?? []).map(x => x.v).filter(Boolean)
  const note = r.fields.note?.v ?? ''
  return [note, alt.length ? `${other} ${alt.join(' / ')}` : ''].filter(Boolean).join('；')
}

// unsure lists the fields the rules are not sure of, to be marked "请核对".
export function unsure(r: PasteResult): Set<string> {
  return new Set((['name', 'phone', 'address', 'unit', 'note'] as const).filter(k => r.fields[k] && !r.fields[k]!.sure))
}

// nothing: the paste gave no name, number, address, unit or place.
export const nothing = (r: PasteResult) => !(['name', 'phone', 'address', 'unit', 'note'] as const).some(k => r.fields[k]?.v) && !pointOf(r)

// pointOf is where a map link, coordinates or a Plus Code put the place.
export function pointOf(r: PasteResult): [number, number] | null {
  const p = r.fields.point
  return p && !p.failed && p.lat != null && p.lng != null ? [p.lat, p.lng] : null
}

// changedFields says which of the fields the paste filled are not what it
// filled them with (or were filled though the paste found nothing): what
// the person changed by hand. now and pasted are the same fields, compared
// without spaces and case.
export function changedFields<K extends string>(pasted: Partial<Record<K, string>>, now: Partial<Record<K, string>>, keys: K[]): K[] {
  const n = (s: string | undefined) => (s ?? '').replace(/\s+/g, '').toLowerCase()
  return keys.filter(k => n(pasted[k]) !== n(now[k]))
}
