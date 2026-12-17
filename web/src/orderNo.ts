// The platform-wide order number (docs/ORDER_NO_DESIGN.md §4): 20 digits,
// the store's local time to the second, 5 random digits and a Damm check
// digit, shown as three groups "20261215 123541 482912".
//
// The database gives every order its number; this checks, shows and reads
// them the same way as internal/orderno does on the server, with the same
// examples in tests/orderno.test.mjs.

export const ORDER_NO_LEN = 20
// how many last digits staff and support may give instead of the whole number
export const ORDER_NO_TAIL = 6

// the Damm table: a number whose digits walk it back to 0 is right
const damm = [
  [0, 3, 1, 7, 5, 9, 8, 6, 4, 2],
  [7, 0, 9, 2, 1, 5, 4, 8, 6, 3],
  [4, 2, 0, 6, 8, 7, 1, 3, 5, 9],
  [1, 7, 5, 0, 9, 8, 3, 4, 2, 6],
  [6, 1, 2, 3, 0, 4, 5, 9, 7, 8],
  [3, 6, 7, 4, 2, 0, 9, 5, 8, 1],
  [5, 8, 6, 9, 7, 2, 0, 1, 3, 4],
  [8, 9, 4, 5, 3, 6, 2, 0, 1, 7],
  [9, 4, 3, 8, 6, 1, 7, 2, 0, 5],
  [2, 5, 8, 1, 4, 3, 6, 7, 9, 0],
]

// The Damm check digit of a string of ASCII digits; a number that ends in
// its right check digit has check 0.
export function orderNoCheck(digits: string): number {
  let i = 0
  for (const ch of digits) i = damm[i][ch.charCodeAt(0) - 48]
  return i
}

// a whole order number: 20 ASCII digits whose check digit is right
export function orderNoValid(s: string): boolean {
  return s.length === ORDER_NO_LEN && /^[0-9]+$/.test(s) && orderNoCheck(s) === 0
}

// "20261215 123541 482912"; anything that is not a whole number as it is
export function orderNoText(s: string | undefined | null): string {
  if (!s) return ''
  if (s.length !== ORDER_NO_LEN) return s
  return s.slice(0, 8) + ' ' + s.slice(8, 14) + ' ' + s.slice(14)
}

// the digit zeros of the scripts our customers and staff type in: ASCII,
// full-width, Arabic-Indic, Persian, Thai, Lao, Khmer, Myanmar, Myanmar Shan
// and Devanagari
const zeros = [0x30, 0xff10, 0x660, 0x6f0, 0xe50, 0xed0, 0x17e0, 0x1040, 0x1090, 0x966]
const dropped = new Set(['-', '.', '·', '_', '—', '–', '/'])

// What someone typed or pasted, as an order number: every kind of digit
// becomes 0–9 and spaces, dashes, dots and the like are dropped. It is ""
// when the input has anything else in it ("#23", "Hippo-5"), so a store's own
// numbers are never taken for an order number.
export function orderNoDigits(s: string): string {
  let out = ''
  for (const ch of s.trim()) {
    const c = ch.codePointAt(0)!
    const z = zeros.find(z => c >= z && c <= z + 9)
    if (z !== undefined) {
      out += String.fromCharCode(48 + c - z)
      continue
    }
    if (/\s/.test(ch) || dropped.has(ch)) continue
    return ''
  }
  return out
}

// What a search box got: a whole number, 20 digits with a wrong check digit
// ("the number is wrong, please check it"), the last 6 digits, or none of
// these (search the other ways).
export type OrderNoKind = 'none' | 'whole' | 'wrong' | 'tail'

export function readOrderNo(s: string): { kind: OrderNoKind; digits: string } {
  const d = orderNoDigits(s)
  if (d.length === ORDER_NO_LEN) return { kind: orderNoCheck(d) === 0 ? 'whole' : 'wrong', digits: d }
  if (d.length === ORDER_NO_TAIL) return { kind: 'tail', digits: d }
  return { kind: 'none', digits: d }
}

// Order numbers in a message's words (docs/ORDER_NO_DESIGN.md §6.3): 20
// digits together, or in the three groups with a space or a dash between,
// not part of a longer run of digits, and with a right check digit. The words
// come back cut around them; no is the number's 20 digits.
export function splitOrderNos(text: string): { text: string; no?: string }[] {
  const out: { text: string; no?: string }[] = []
  let last = 0
  for (const m of text.matchAll(/([0-9]{8})[ -]?([0-9]{6})[ -]?([0-9]{6})/g)) {
    const at = m.index ?? 0, end = at + m[0].length
    if (/[0-9]/.test(text[at - 1] ?? '') || /[0-9]/.test(text[end] ?? '')) continue
    const no = m[1] + m[2] + m[3]
    if (orderNoCheck(no) !== 0) continue
    if (at > last) out.push({ text: text.slice(last, at) })
    out.push({ text: m[0], no })
    last = end
  }
  if (last < text.length || !out.length) out.push({ text: text.slice(last) })
  return out
}
