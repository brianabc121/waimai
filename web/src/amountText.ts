// What somebody typed in a box of money, as hundredths.

// amountMinor is the amount a box says, in hundredths; null when it says
// none: nothing typed, not a number ("5oo"), or below zero. A box that is
// saved goes by this and not by toMinor, which makes NaN of "5oo", and NaN
// goes out as null (review 5b80f72 F01-10).
export function amountMinor(text: string | number): number | null {
  const s = String(text ?? '').trim()
  if (!s || !/^\d*\.?\d*$/.test(s) || s === '.') return null
  const v = Math.round(Number(s) * 100)
  return Number.isFinite(v) && v >= 0 ? v : null
}

// exactMinor is amountMinor for money that has moved already (a transfer
// written down): a third decimal is no amount there, and is not rounded into
// one that differs from the bank's (review d70f746 F06…F09b-16).
export const exactMinor = (text: string | number): number | null =>
  /\.\d\d\d*[1-9]/.test(String(text ?? '')) ? null : amountMinor(text)

// amountOr reads a box that may stay empty: empty stands for what is given,
// and null is a box that says something else ("5,000", "８００"). toMinor made
// NaN of those, which went out as null, and null was taken for "none": a
// merchant's own limit was gone while the page said "saved" (review d70f746 F18-2).
export const amountOr = (text: string | number, empty: number): number | null =>
  String(text ?? '').trim() === '' ? empty : amountMinor(text)

// boxKeeps is whether a box of money keeps what was typed into it: nothing,
// or an amount. "1e3" and "-5" are numbers to the browser's number box and
// no amount here: the box went on showing them while it said nothing (a limit
// nobody set) or 0 (review 21f1e0c F01-15). What it does not keep is not
// shown: the box goes back to what it held.
export const boxKeeps = (typed: string): boolean => typed.trim() === '' || amountMinor(typed) !== null

// amountText is how a box of money starts out for an amount in hundredths:
// "10.05", "10" for 10.00, and empty for nothing.
export const amountText = (minor: number): string => minor ? String(minor / 100) : ''

// boxText is what a box of money shows after its amount became minor
// (hundredths) while it reads typed: what was typed when that is the same
// amount, half typed as it may be ("10." and "10.0" are 10, "0." and "" are
// nothing), and the amount written out when it was set from elsewhere.
// Writing "10" over "10.0" loses what was being typed: the next key makes
// "107" of 10.07 (review 5b80f72 F09b-17). A box that may be left open
// (open: a limit nobody set) tells empty, null, from 0.
export function boxText(typed: string, minor: number | null, open = false): string {
  const now = amountMinor(typed)
  if (open) return now === minor ? typed : minor === null ? '' : String(minor / 100)
  const want = Math.max(0, minor ?? 0)
  return (now ?? 0) === want ? typed : amountText(want)
}
