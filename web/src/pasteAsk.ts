// Asking the server to read a pasted message (docs/ADDRESS_PASTE_DESIGN.md
// section 14): a customer's page, or the order desk. The answer is waited
// for three seconds; after that it is "识别失败，请重试" and the text stays
// where it is (section 6). Burmese in the old Zawgyi encoding is made
// Unicode first, here, so that where each part is counts in the text shown.
import { ApiError, post } from './api'
import { PASTE_MAX, type PasteForce, type PasteResult } from './paste'
import { toUnicode } from './zawgyi'

export const PASTE_WAIT = 3000

// unicode is the text as it is sent and shown: Zawgyi made Unicode.
export async function unicode(text: string): Promise<string> {
  return (await toUnicode(text).catch(() => ({ body: text }))).body
}

function waited<T>(p: Promise<T>): Promise<T> {
  return new Promise((ok, no) => {
    const timer = setTimeout(() => no(new ApiError(0, 'TIMEOUT', 'timeout')), PASTE_WAIT)
    p.then(v => { clearTimeout(timer); ok(v) }, e => { clearTimeout(timer); no(e) })
  })
}

// readPaste: a customer's page. slug: the store, else lat/lng (where the map
// is) and country (the telephone code the page dials) say where the address is.
export function readPaste(text: string, ask: { slug?: string; lat?: number | null; lng?: number | null; country?: string; kinds?: PasteForce[] }) {
  return waited(post<PasteResult>('/address-parse', { text: text.slice(0, PASTE_MAX * 2), ...ask }))
}

// deskPaste: the order desk of a branch, for one of its brands.
export function deskPaste(branch: number, text: string, brand: number, kinds: PasteForce[] = []) {
  return waited(post<PasteResult>(`/merchant/branches/${branch}/address-parse`, { text: text.slice(0, PASTE_MAX * 2), brand_id: brand, kinds }))
}
