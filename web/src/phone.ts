// Phone numbers as people type them, checked and tidied the same way as on the
// server (internal/phone, docs/PHONE_CHECK_DESIGN.md): Google's libphonenumber
// (the JavaScript port, with the metadata that tells mobiles from landlines),
// the same steps, the same reason codes, and the same cases
// (internal/phone/testdata/cases.json, tests/phone.test.mjs).
//
// The metadata is about 56 KB, so only the pages with a number box import this
// file (PhoneInput.vue); dial.ts keeps the light things (codes, country names).
import { AsYouType, Metadata, getCountryCallingCode, getExampleNumber, parsePhoneNumberWithError } from 'libphonenumber-js/max'
import type { CountryCode, PhoneNumber } from 'libphonenumber-js/max'
import examples from 'libphonenumber-js/mobile/examples'

// What the number is for (design §5).
export type PhoneUse = 'sms' | 'contact' | 'whatsapp' | 'business'

export type PhoneError = 'EMPTY' | 'NOT_NUMBER' | 'NO_COUNTRY' | 'TOO_SHORT' | 'TOO_LONG' | 'BAD_LENGTH' | 'NOT_MOBILE'
export type PhoneWarn = 'UNKNOWN_RANGE' | 'OTHER_COUNTRY' | 'LANDLINE'
export type PhoneFix = 'DIGITS' | 'INTL_PREFIX' | 'TRUNK_ZERO' | 'DOUBLE_CODE'

export interface PhoneResult {
  e164?: string
  ext?: string
  country?: string
  dial?: string
  kind?: 'mobile' | 'landline' | 'service' | 'other'
  error?: PhoneError
  warn?: PhoneWarn
  need?: number
  suggest?: string
  suggest_country?: string
  fixes?: PhoneFix[]
}

// The first screen of the calling-code picker, in its order (dial.ts COMMON).
const COMMON = ['CN', 'HK', 'MO', 'TW', 'SG', 'MY', 'PH', 'TH', 'ID', 'VN', 'MM', 'KH', 'LA', 'BN',
  'US', 'CA', 'AU', 'NZ', 'GB', 'FR', 'DE', 'IT', 'ES', 'NL', 'JP', 'KR', 'AE']

// Digit zeros of the scripts people here type in (each followed by 1–9).
const ZEROS = [0xFF10, 0x0660, 0x06F0, 0x0966, 0x09E6, 0x0BE6, 0x0E50, 0x0ED0, 0x1040, 0x1090, 0x17E0]
const SEPARATORS = "-‐‑‒–—―−﹣－()（）[]［］.．/／·・'"
const EXT = /\s*(?:ext\.?|extension|x|#|转|轉|分机|分機|内线|內線|内線|ต่อ)\s*[:：.]?\s*([0-9]{1,8})\s*$/i

function digitOf(c: string): string | null {
  const r = c.codePointAt(0)!
  if (r >= 48 && r <= 57) return c
  for (const z of ZEROS) if (r >= z && r <= z + 9) return String(r - z)
  return null
}

const invisible = (r: number) => (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2060 && r <= 0x2069) || r === 0xFEFF

// clean: what was typed as "+digits" or "digits"; null when something in it
// is not part of a number. A 00 at the start is left: what it means is the
// country's to say (dialOut).
function clean(raw: string): { s: string; ext: string; fixes: PhoneFix[] } | null {
  let b = '', other = false
  for (const c of raw) {
    const d = digitOf(c)
    if (d !== null) { if (d !== c) other = true; b += d; continue }
    if (c === '＋') b += '+'
    else if (!invisible(c.codePointAt(0)!)) b += c
  }
  let s = b.trim(), ext = ''
  const m = s.match(EXT)
  if (m && m.index! > 0) { ext = m[1]; s = s.slice(0, m.index) }
  let out = ''
  for (const c of s) {
    if (c >= '0' && c <= '9') out += c
    // before any digit it is the start of a calling code, also in brackets
    // ("(+86) 138…"); another one is dropped (the same as internal/phone)
    else if (c === '+') { if (out === '') out += c }
    else if (!/\s/u.test(c) && !SEPARATORS.includes(c)) return null
  }
  const fixes: PhoneFix[] = []
  if (other) fixes.push('DIGITS')
  return out.replace(/\+/g, '') ? { s: out, ext, fixes } : null
}

type Kind = NonNullable<PhoneResult['kind']>
function kindOf(t: string | undefined): Kind {
  switch (t) {
    case 'MOBILE': case 'FIXED_LINE_OR_MOBILE': return 'mobile'
    case 'FIXED_LINE': return 'landline'
    case 'TOLL_FREE': case 'PREMIUM_RATE': case 'SHARED_COST': case 'UAN': case 'VOICEMAIL': return 'service'
  }
  return 'other'
}

const known = (region: string) => {
  try { new Metadata().selectNumberingPlan(region as CountryCode); return true } catch { return false }
}

function parse(s: string, region: string): PhoneNumber {
  return parsePhoneNumberWithError(s, { defaultCountry: (known(region) ? region : undefined) as CountryCode | undefined, extract: false })
}

function valid(s: string, region: string): PhoneNumber | null {
  try { const n = parse(s, region); return n.isValid() ? n : null } catch { return null }
}

// The main country of a calling code ("1" → "US", "44" → "GB").
export function mainCountry(dial: string): string {
  const cs = (new Metadata() as unknown as { getCountryCodesForCallingCode(c: string): string[] | undefined }).getCountryCodesForCallingCode(dial)
  const c = cs?.[0]
  return c && c !== '001' ? c : ''
}

// The country of a number: of the number itself when it is a real one; else
// the country asked for, when the code is its; else the code's main country.
function regionOf(n: PhoneNumber, region: string): string {
  if (n.isValid() && n.country) return n.country
  if (known(region) && dialOfRegion(region) === n.countryCallingCode) return region
  return mainCountry(n.countryCallingCode)
}

// What is wrong with the length of a number that is not a real one, by the
// lengths of its code's main country: undefined when the length is possible
// (the same reading as internal/phone lengthOf).
function lengthOf(cc: string, nsn: string): PhoneError | undefined {
  const m = new Metadata() as unknown as { selectNumberingPlan(c?: string, cc?: string): void; numberingPlan?: { possibleLengths(): number[] | undefined } }
  const main = mainCountry(cc)
  try { if (main) m.selectNumberingPlan(main); else m.selectNumberingPlan(undefined, cc) } catch { return undefined }
  const l = m.numberingPlan?.possibleLengths()
  if (!l?.length) return undefined
  const n = nsn.length
  if (n === l[0]) return undefined
  if (n < l[0]) return 'TOO_SHORT'
  if (n > l[l.length - 1]) return 'TOO_LONG'
  return l.indexOf(n, 1) >= 0 ? undefined : 'BAD_LENGTH'
}

// How the country dials out of it (00 in most, 0011 in Australia, 011 in the
// United States), from the metadata; null when it has none.
function dialsOut(region: string): RegExp | null {
  try {
    const m = new Metadata(); m.selectNumberingPlan(region as CountryCode)
    const p = (m.numberingPlan as unknown as { IDDPrefix(): string | undefined }).IDDPrefix()
    return p ? new RegExp('^(?:' + p + ')') : null
  } catch { return null }
}

// abroad: of a number written with +, whether it is a real number, and
// whether its length is one its code's numbers have.
function abroad(s: string): [boolean, boolean] {
  let n: PhoneNumber
  try { n = parse(s, '') } catch { return [false, false] }
  if (n.isValid()) return [true, true]
  return [false, lengthOf(n.countryCallingCode, n.nationalNumber) === undefined]
}

// dialOut reads the prefix a number is dialled out of the country with as
// the + it stands for: the 00 everyone knows, and the country's own. Where
// both can be, the one that is a real number, else the one whose length can
// be, else the 00; a 00 that makes no number while the digits less their
// first 0 are a number at home is a 0 too many. The same as internal/phone
// dialOut.
function dialOut(s: string, region: string): [string, 'home' | 'out' | 'zero'] {
  if (s.startsWith('+')) return [s, 'home']
  const zz = s.startsWith('00') && s.length > 2 ? '+' + s.slice(2) : ''
  let own = ''
  const re = known(region) ? dialsOut(region) : null
  if (re) {
    const l = s.match(re)?.[0].length ?? 0
    if (l > 0 && l < s.length && s[l] !== '0' && !(l === 2 && zz)) own = '+' + s.slice(l)
  }
  if (!own && !zz) return [s, 'home']
  if (!zz) return [own, 'out']
  const [real, can] = abroad(zz)
  if (own) {
    const [r, c] = abroad(own)
    if ((r && !real) || (!r && !real && c && !can)) return [own, 'out']
  }
  if (!real && known(region) && valid(s.slice(1), region)) return [s, 'zero']
  return [zz, 'out']
}

// codeCountry: the country of the calling code a number written with +
// starts with ("+86 1" → CN; the country asked for when the code is its
// own); '' when the digits start with no country's code.
function codeCountry(s: string, region: string): string {
  const d = s.replace(/^\+/, '')
  const m = new Metadata() as unknown as { getCountryCodesForCallingCode(c: string): string[] | undefined }
  for (let k = 1; k <= 3 && k <= d.length; k++) {
    const dial = d.slice(0, k)
    if (!m.getCountryCodesForCallingCode(dial)?.length) continue
    if (known(region) && dialOfRegion(region) === dial) return region
    return mainCountry(dial)
  }
  return ''
}

// twice: the code is written a second time on its own ("+63 63 966…",
// "+63+63 966…", "0063 (63) 966…"). The same as internal/phone twice.
function twice(raw: string, cc: string): boolean {
  let t = ''
  for (const c of raw) t += digitOf(c) ?? (c === '＋' ? '+' : c)
  return new RegExp('^[^0-9+]*(?:\\+|00)[^0-9]*' + cc + '[^0-9]+(?:\\+|00)?[^0-9]*' + cc + '(?:[^0-9]|$)').test(t)
}

// How many digits are missing or extra: k (up to 3) of the same digit added
// at the end, or the last k taken off, make a real number (with mobile, a
// mobile number). The same as internal/phone missing.
function missing(s: string, region: string, mobile: boolean): [PhoneError | undefined, number] {
  const ok = (c: string) => { const n = valid(c, region); return !!n && (!mobile || kindOf(n.getType()) === 'mobile') }
  const digits = s.replace(/^\+/, '').length
  for (let k = 1; k <= 3; k++) {
    for (let d = 0; d <= 9; d++) if (ok(s + String(d).repeat(k))) return ['TOO_SHORT', k]
    if (digits - k >= 4 && ok(s.slice(0, s.length - k))) return ['TOO_LONG', k]
  }
  return [undefined, 0]
}

// The country's trunk prefix, the 0 people write at home ("PH" → "0").
export function trunkPrefix(region: string): string {
  try {
    const m = new Metadata(); m.selectNumberingPlan(region as CountryCode)
    return (m.numberingPlan as unknown as { nationalPrefix(): string | undefined }).nationalPrefix() ?? ''
  } catch { return '' }
}

function suggest(r: PhoneResult, s: string, region: string) {
  if ((r.need ?? 0) > 0) return
  // the trunk 0 only: North America's is 1, as every Chinese mobile number
  // starts
  const p = trunkPrefix(region)
  if (p.startsWith('0') && s.startsWith(p)) return
  const home = known(region) ? dialOfRegion(region) : ''
  for (const c of COMMON) {
    if (c === region || (home && dialOfRegion(c) === home)) continue
    const n = valid(s, c)
    if (!n || kindOf(n.getType()) !== 'mobile') continue
    r.suggest = n.number; r.suggest_country = c
    if (!r.error) r.warn = 'OTHER_COUNTRY'
    return
  }
}

function dialOfRegion(region: string): string {
  try { return getCountryCallingCode(region as CountryCode) } catch { return '' }
}

const plain = (r: PhoneResult): PhoneResult => {
  // the same shape as the server's JSON: no empty fields
  for (const k of Object.keys(r) as (keyof PhoneResult)[]) {
    const v = r[k]
    if (v === undefined || v === '' || v === 0 || (Array.isArray(v) && !v.length)) delete r[k]
  }
  return r
}

// checkPhone reads what was typed as a number for use; a number written
// without + is one of region (ISO 3166-1, "PH").
export function checkPhone(raw: string, region: string, use: PhoneUse): PhoneResult {
  region = (region || '').trim().toUpperCase()
  const r: PhoneResult = {}
  if (!raw.trim()) return { error: 'EMPTY' }
  const c = clean(raw)
  if (!c) return plain({ error: 'NOT_NUMBER', fixes: [] })
  const { ext } = c
  r.fixes = c.fixes
  if (ext) {
    if (use !== 'business') return plain({ error: 'NOT_NUMBER', fixes: r.fixes })
    r.ext = ext
  }
  const [s, how] = dialOut(c.s, region)
  if (how === 'out') r.fixes.push('INTL_PREFIX')
  else if (how === 'zero') return plain({ ...r, error: 'TOO_LONG', need: 1, country: region })
  const intl = s.startsWith('+')
  if (s.startsWith('+0')) return plain({ error: 'NO_COUNTRY', fixes: r.fixes })
  // the country of a number that is refused is its code's when it was
  // written with one
  const home = () => intl ? codeCountry(s, region) : known(region) ? region : ''
  if (s.replace(/^\+/, '').length < 4) {
    r.error = 'TOO_SHORT'
    r.country = home()
    return plain(r)
  }
  let n: PhoneNumber
  try {
    n = parse(s, region)
  } catch (e) {
    const m = (e as Error).message
    if (m === 'INVALID_COUNTRY') r.error = 'NO_COUNTRY'
    else if (m === 'NOT_A_NUMBER') r.error = 'NOT_NUMBER'
    else {
      ;[r.error, r.need] = missing(s, region, false)
      if (!r.error) r.error = m === 'TOO_LONG' ? 'TOO_LONG' : m === 'INVALID_LENGTH' ? 'BAD_LENGTH' : 'TOO_SHORT'
    }
    if (r.error !== 'NO_COUNTRY' && r.error !== 'NOT_NUMBER') r.country = home()
    if (!intl && r.error !== 'NOT_NUMBER') suggest(r, s, region)
    return plain(r)
  }
  const cc = n.countryCallingCode
  r.dial = cc
  r.country = regionOf(n, region)
  r.e164 = n.number
  let nsn: string = n.nationalNumber
  if (intl) {
    const after = s.startsWith('+' + cc) ? s.slice(1 + cc.length) : s
    if (after.startsWith('0') && !nsn.startsWith('0') && after !== nsn) r.fixes!.push('TRUNK_ZERO')
  }
  // "+63 63 966 802 9171": the code written twice, the second on its own. A
  // number may itself start with the code's digits (+95 9595…, Myanmar's
  // 09 595…), so the digits alone do not say it.
  if (!n.isValid() && intl && nsn.startsWith(cc) && twice(raw, cc)) {
    const m = valid('+' + cc + nsn.slice(cc.length), '')
    if (m) { n = m; nsn = m.nationalNumber; r.e164 = m.number; r.country = regionOf(m, region); r.fixes!.push('DOUBLE_CODE') }
  }
  if (n.isValid()) {
    r.kind = kindOf(n.getType())
    // a code is sent to a mobile number only (a pager, an internet or a
    // personal number is a real number that no text reaches)
    if (use === 'sms' && r.kind !== 'mobile') r.error = 'NOT_MOBILE'
    else if ((use === 'contact' || use === 'whatsapp') && r.kind === 'landline') r.warn = 'LANDLINE'
    return plain(r)
  }
  const reason = lengthOf(cc, nsn)
  ;[r.error, r.need] = missing(s, region, reason === undefined)
  if (!r.error) {
    r.error = reason
    if (!reason) r.warn = 'UNKNOWN_RANGE'
  }
  if (!intl) suggest(r, s, region)
  return plain(r)
}

// ---- for the number box ----

// The digits after the calling code, grouped as the country writes them after
// its code ("63", "9668029171" → "966 802 9171"). Only spaces are added.
export function groupDigits(dial: string, digits: string): string {
  if (!digits) return ''
  const t = new AsYouType().input('+' + dial + digits)
  const head = '+' + dial + ' '
  if (!t.startsWith(head)) return digits
  const rest = t.slice(head.length)
  return rest.replace(/\D/g, '') === digits ? rest : digits
}

// A number of the country, as it is written after its code, for the empty
// box ("PH" → "905 123 4567").
export function samplePhone(country: string): string {
  try {
    const n = getExampleNumber(country as CountryCode, examples)
    if (!n) return ''
    return n.formatInternational().replace(/^\+\d+\s*/, '')
  } catch { return '' }
}

// The calling code and the rest of an E.164 number, by the library's own
// reading ("+447911123456" → "44", "7911123456").
export function splitE164(e164: string): { dial: string; national: string; country: string } | null {
  try {
    const n = parsePhoneNumberWithError(e164, { extract: false })
    return { dial: n.countryCallingCode, national: n.nationalNumber, country: regionOf(n, '') }
  } catch { return null }
}

// The digits of what was typed, in 0-9 ("๐๙๖๖" → "0966"); nothing else.
export function asciiDigits(raw: string): string {
  let out = ''
  for (const c of raw) { const d = digitOf(c); if (d !== null) out += d }
  return out
}

// Whether the text is only digits and what people put between them (so the
// box may group it); an extension or words are left as they were typed.
export function plainDigits(raw: string): boolean {
  for (const c of raw) {
    if (digitOf(c) !== null || /\s/u.test(c) || SEPARATORS.includes(c) || invisible(c.codePointAt(0)!)) continue
    return false
  }
  return true
}

// The digits typed in the box, grouped: written as at home with the trunk 0
// ("0966 802 9171"), or as after the code ("966 802 9171").
export function groupTyped(dial: string, region: string, digits: string): string {
  if (!digits) return ''
  const p = trunkPrefix(region)
  if (p && digits.startsWith(p) && known(region)) {
    const t = new AsYouType(region as CountryCode).input(digits)
    return t.replace(/\D/g, '') === digits ? t : digits
  }
  return groupDigits(dial, digits)
}
