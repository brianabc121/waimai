// Asking the server to read a pasted message (docs/ADDRESS_PASTE_DESIGN.md
// section 14): a customer's page, or the order desk. The answer is waited
// for three seconds; after that it is "识别失败，请重试" and the text stays
// where it is (section 6). Burmese in the old Zawgyi encoding is made
// Unicode first, here, so that where each part is counts in the text shown.
import { ApiError, post } from './api'
import { cutText, PASTE_MAX, type PasteForce, type PasteResult } from './paste'
import { toUnicode } from './zawgyi'

export const PASTE_WAIT = 3000
// the model (docs/ADDRESS_PASTE_DESIGN.md section 8) is waited for longer:
// past this the rules' reading, already filled in, stands
export const PASTE_MODEL_WAIT = 10000

// unicode is the text as it is sent and shown: Zawgyi made Unicode.
export async function unicode(text: string): Promise<string> {
  return (await toUnicode(text).catch(() => ({ body: text }))).body
}

function waited<T>(p: Promise<T>, wait = PASTE_WAIT): Promise<T> {
  return new Promise((ok, no) => {
    const timer = setTimeout(() => no(new ApiError(0, 'TIMEOUT', 'timeout')), wait)
    p.then(v => { clearTimeout(timer); ok(v) }, e => { clearTimeout(timer); no(e) })
  })
}

// Again: the same paste read again (a part said to be another kind, or the
// model asked because the first reading said more): its number, and what the
// model said before.
export interface Again { parse_id?: number; said?: PasteForce[] | null; model?: boolean }

// readPaste: a customer's page. slug: the store, else lat/lng (where the map
// is) and country (the telephone code the page dials) say where the address is.
export function readPaste(text: string, ask: { slug?: string; lat?: number | null; lng?: number | null; country?: string; kinds?: PasteForce[] } & Again) {
  return waited(post<PasteResult>('/address-parse', { text: cutText(text, PASTE_MAX * 2), ...ask }), ask.model ? PASTE_MODEL_WAIT : PASTE_WAIT)
}

// deskPaste: the order desk of a branch, for one of its brands.
export function deskPaste(branch: number, text: string, brand: number, kinds: PasteForce[] = [], again: Again = {}) {
  return waited(post<PasteResult>(`/merchant/branches/${branch}/address-parse`, { text: cutText(text, PASTE_MAX * 2), brand_id: brand, kinds, ...again }),
    again.model ? PASTE_MODEL_WAIT : PASTE_WAIT)
}

// What was changed by hand before saving (section 9): the fields' names
// only; final, what the customer saved, only when they said the paste was
// read wrong. Nothing waits for it.
export type Changed = ('name' | 'phone' | 'address' | 'unit' | 'note')[]
export interface Final { name: string; phone: string; place: string; unit: string; note: string }
export function pasteSaved(id: number, changed: Changed, final?: Final) {
  return post(`/address-parse/${id}/saved`, { changed, final: final ?? null }).catch(() => undefined)
}
export function deskPasteSaved(branch: number, id: number, changed: Changed) {
  return post(`/merchant/branches/${branch}/address-parse/${id}/saved`, { changed }).catch(() => undefined)
}

// "识别得不对": the text and how it was shown go to the platform, sealed for 7 days.
export function reportPaste(id: number, text: string, kinds: PasteForce[], said: PasteForce[] | null | undefined) {
  return post(`/address-parse/${id}/report`, { text: cutText(text, PASTE_MAX * 2), kinds, said: said ?? [] })
}
