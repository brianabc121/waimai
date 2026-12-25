// Telephone country codes. The login page and the address form start on the
// code of the country the store is in; the customer can pick another.

// ISO 3166-1 alpha-2 → country calling code
export const CODES: Record<string, string> = {
  AD: '376', AE: '971', AF: '93', AG: '1', AI: '1', AL: '355', AM: '374', AO: '244', AR: '54', AS: '1', AT: '43', AU: '61', AW: '297', AZ: '994',
  BA: '387', BB: '1', BD: '880', BE: '32', BF: '226', BG: '359', BH: '973', BI: '257', BJ: '229', BM: '1', BN: '673', BO: '591', BR: '55', BS: '1',
  BT: '975', BW: '267', BY: '375', BZ: '501', CA: '1', CD: '243', CF: '236', CG: '242', CH: '41', CI: '225', CK: '682', CL: '56', CM: '237', CN: '86',
  CO: '57', CR: '506', CU: '53', CV: '238', CW: '599', CY: '357', CZ: '420', DE: '49', DJ: '253', DK: '45', DM: '1', DO: '1', DZ: '213', EC: '593',
  EE: '372', EG: '20', ER: '291', ES: '34', ET: '251', FI: '358', FJ: '679', FK: '500', FM: '691', FO: '298', FR: '33', GA: '241', GB: '44', GD: '1',
  GE: '995', GF: '594', GH: '233', GI: '350', GL: '299', GM: '220', GN: '224', GP: '590', GQ: '240', GR: '30', GT: '502', GU: '1', GW: '245', GY: '592',
  HK: '852', HN: '504', HR: '385', HT: '509', HU: '36', ID: '62', IE: '353', IL: '972', IN: '91', IQ: '964', IR: '98', IS: '354', IT: '39', JM: '1',
  JO: '962', JP: '81', KE: '254', KG: '996', KH: '855', KI: '686', KM: '269', KN: '1', KP: '850', KR: '82', KW: '965', KY: '1', KZ: '7', LA: '856',
  LB: '961', LC: '1', LI: '423', LK: '94', LR: '231', LS: '266', LT: '370', LU: '352', LV: '371', LY: '218', MA: '212', MC: '377', MD: '373', ME: '382',
  MG: '261', MH: '692', MK: '389', ML: '223', MM: '95', MN: '976', MO: '853', MP: '1', MQ: '596', MR: '222', MS: '1', MT: '356', MU: '230', MV: '960',
  MW: '265', MX: '52', MY: '60', MZ: '258', NA: '264', NC: '687', NE: '227', NG: '234', NI: '505', NL: '31', NO: '47', NP: '977', NR: '674', NU: '683',
  NZ: '64', OM: '968', PA: '507', PE: '51', PF: '689', PG: '675', PH: '63', PK: '92', PL: '48', PR: '1', PS: '970', PT: '351', PW: '680', PY: '595',
  QA: '974', RE: '262', RO: '40', RS: '381', RU: '7', RW: '250', SA: '966', SB: '677', SC: '248', SD: '249', SE: '46', SG: '65', SI: '386', SK: '421',
  SL: '232', SM: '378', SN: '221', SO: '252', SR: '597', SS: '211', ST: '239', SV: '503', SX: '1', SY: '963', SZ: '268', TC: '1', TD: '235', TG: '228',
  TH: '66', TJ: '992', TL: '670', TM: '993', TN: '216', TO: '676', TR: '90', TT: '1', TV: '688', TW: '886', TZ: '255', UA: '380', UG: '256', US: '1',
  UY: '598', UZ: '998', VA: '39', VC: '1', VE: '58', VG: '1', VI: '1', VN: '84', VU: '678', WS: '685', XK: '383', YE: '967', ZA: '27', ZM: '260', ZW: '263',
}

// The code used where nothing else says which: the country the system started
// in, and how a number written without a code is read (internal/app/auth.go).
export const HOME_DIAL = '63'

// Every code once, smallest first, for the picker.
export const DIALS = [...new Set(Object.values(CODES))].sort((a, b) => Number(a) - Number(b))

// The calling code of a country ("PH" → "63").
export const dialOf = (country?: string | null) => CODES[(country ?? '').toUpperCase()] ?? HOME_DIAL

// "+639175550123" → { dial: "63", local: "9175550123" }. No code is one digit
// longer than another, so the longest that fits is the one.
export function splitPhone(p: string): { dial: string; local: string } | null {
  const digits = p.startsWith('+') ? p.slice(1).replace(/\D/g, '') : ''
  for (let n = 3; n >= 1; n--) if (DIALS.includes(digits.slice(0, n))) return { dial: digits.slice(0, n), local: digits.slice(n) }
  return null
}

// A number as a visitor typed it beside a country box, for a form that
// leaves the reading to the server (the site's demo form: internal/phone
// Check reads a number as written, with the box's country for one written
// without its code). The form used to take the 0 off the front and put the
// box's code before whatever was typed: a country whose 0 is part of the
// number (Côte d'Ivoire's 07…) could not send one, and "+63 917…" typed
// under a box that said Malaysia went as +60 63917… (review 21f1e0c X1-3,
// X1-10).
//   text: what goes to the server, as typed
//   intl: written with a country code ("+63 917…", "0063 917…", also with a
//         bracket or a dash before or in it: "(+63) 917…", "00-63 917…")
//   digits: its digits, of any script (after the + or the 00), without an
//           extension at the end ("ext 1234"), as the server counts them
//   country: for one written with a code, the one country that code is of
//            ('' when several share it, or none has it): the box follows it
const EXT = /\s*(?:ext\.?|extension|x|#|转|轉|分机|分機|内线|內線|内線|ต่อ)\s*[:：.]?\s*[0-9]{1,8}\s*$/i
const INVISIBLE = /[\u200b-\u200f\u202a-\u202e\u2060-\u2069\ufeff]/g
// a digit of any script as 0-9: the ten of a script stand in a row, so how
// far one is from the first of them is what it says; anything else as it is
function digitOf(c: string): string {
  if (!/\p{Nd}/u.test(c) || c <= '9') return c
  const at = c.codePointAt(0)!
  let n = 0
  while (n < 9 && /\p{Nd}/u.test(String.fromCodePoint(at - n - 1))) n++
  return String(n)
}
export function typedNumber(typed: string): { text: string; intl: boolean; digits: string; country: string } {
  const text = typed.normalize('NFKC').trim()
  // as internal/phone clean() reads it (review d70f746 X1-10, X1-11): the
  // extension was counted into the number, a number in Thai digits had none,
  // and one that began with a bracket was one at home
  const plain = [...text].map(digitOf).join('').replace(INVISIBLE, '').trim()
  const ext = EXT.exec(plain), number = ext && ext.index > 0 ? plain.slice(0, ext.index) : plain
  const at = number.replace(/^[^0-9+]+/, '')
  const plus = at.startsWith('+'), zeros = !plus && /^00[^0-9]*[1-9]/.test(at)
  const all = number.replace(/\D/g, ''), digits = zeros ? all.slice(2) : all
  const intl = plus || zeros
  let country = ''
  if (intl) {
    const s = splitPhone('+' + digits)
    const of = s ? Object.keys(CODES).filter(c => CODES[c] === s.dial) : []
    if (of.length === 1) country = of[0]
  }
  return { text, intl, digits, country }
}

// The region a language tag names by itself ("en-MY" → "MY", "zh-Hant-TW" →
// "TW"), '' when it names none: "my" is Burmese, not Malaysia, and in
// "th-u-nu-thai" the nu is a numbering system, not Niue (review 21f1e0c X1-7:
// the first two-letter part after the language was taken for the region).
export function tagRegion(tag: string): string {
  try { return new Intl.Locale(tag).region ?? '' } catch { /* not a tag, or a browser without Intl.Locale */ }
  // by hand: the parts before the first one-letter part, where an extension begins
  const parts = tag.split('-').slice(1), stop = parts.findIndex(p => p.length === 1)
  return (stop < 0 ? parts : parts.slice(0, stop)).find(p => /^[a-z]{2}$/i.test(p))?.toUpperCase() ?? ''
}

// Numbers are read, checked and tidied in phone.ts (libphonenumber, the same
// rules as the server's internal/phone); here are only the codes.

// Where most overseas Chinese customers are from or live, first in the picker.
export const COMMON = ['CN', 'HK', 'MO', 'TW', 'SG', 'MY', 'PH', 'TH', 'ID', 'VN', 'MM', 'KH', 'LA', 'BN',
  'US', 'CA', 'AU', 'NZ', 'GB', 'FR', 'DE', 'IT', 'ES', 'NL', 'JP', 'KR', 'AE']

// The country's name in the given language ("PH", "zh-CN" → "菲律宾").
export function countryName(cc: string, lang: string): string {
  try { return new Intl.DisplayNames([lang, 'en'], { type: 'region' }).of(cc) ?? cc } catch { return cc }
}

// The region the browser is set to ("en-PH" → "PH"), if it names one.
export function browserCountry(): string {
  for (const l of navigator.languages ?? [navigator.language]) {
    try { const r = new Intl.Locale(l).maximize().region; if (r && CODES[r]) return r } catch { /* not a tag */ }
  }
  return ''
}

// ---- showing a number (docs/PHONE_CHECK_DESIGN.md §9) ----
// Kept light (no libphonenumber): the digits are never changed, only spaced,
// so a grouping a little off the country's own still dials the same.

// how the digits after the code are grouped: [the code, a test on them, the
// sizes of the groups]; the first that fits is used, the last group takes the rest
const GROUPS: [string, RegExp, number[]][] = [
  ['63', /^9\d{9}$/, [3, 3, 4]], ['63', /^2\d{8}$/, [1, 4, 4]], ['63', /^\d{9}$/, [2, 3, 4]],
  ['86', /^1\d{10}$/, [3, 4, 4]], ['86', /^(10|2\d)\d{8}$/, [2, 4, 4]], ['86', /^\d{10,11}$/, [3, 4, 4]],
  ['886', /^9\d{8}$/, [3, 3, 3]], ['886', /^2\d{8}$/, [1, 4, 4]],
  ['66', /^\d{9}$/, [2, 3, 4]], ['66', /^\d{8}$/, [1, 3, 4]],
  ['84', /^\d{9}$/, [3, 3, 3]], ['60', /^1\d{8,9}$/, [2, 3, 4]], ['62', /^8\d{8,11}$/, [3, 4, 4]],
  ['95', /^9\d{7,9}$/, [1, 3, 4]], ['855', /^\d{8,9}$/, [2, 3, 3]], ['856', /^20\d{8}$/, [2, 4, 4]],
  ['61', /^4\d{8}$/, [3, 3, 3]], ['61', /^\d{9}$/, [1, 4, 4]], ['64', /^2\d{7,9}$/, [2, 3, 4]],
  ['44', /^7\d{9}$/, [4, 6]], ['33', /^\d{9}$/, [1, 2, 2, 2, 2]], ['81', /^[789]0\d{8}$/, [2, 4, 4]], ['82', /^1\d{9}$/, [2, 4, 4]],
  ['971', /^5\d{8}$/, [2, 3, 4]], ['1', /^\d{10}$/, [3, 3, 4]],
]
const ANY: [RegExp, number[]][] = [[/^\d{8}$/, [4, 4]], [/^\d{9}$/, [3, 3, 3]], [/^\d{10}$/, [3, 3, 4]], [/^\d{11}$/, [3, 4, 4]], [/^\d{12,}$/, [3, 4, 5]], [/^\d{5,7}$/, [3, 4]]]

// "63", "9668029171" → "966 802 9171"
export function groupNational(dial: string, digits: string): string {
  const sizes = GROUPS.find(([d, re]) => d === dial && re.test(digits))?.[2] ?? ANY.find(([re]) => re.test(digits))?.[1]
  if (!sizes) return digits
  const out: string[] = []
  let i = 0
  sizes.forEach((n, k) => { if (i < digits.length) { out.push(k === sizes.length - 1 ? digits.slice(i) : digits.slice(i, i + n)); i += n } })
  return out.join(' ')
}

// The codes of the countries that write a 0 in front of a number at home.
// Every other country writes the number as it is: no prefix at all
// (Singapore, Hong Kong, Italy, whose 0 is part of the number, Spain, Poland,
// Chile …) or one that is not a 0, left out here (North America's 1,
// Russia's 8, Hungary's 06). A list of who does, not of who does not: a
// country missed is shown without a 0 nobody dials, never with one (review
// 21f1e0c F12-10). tests/dial.test.mjs holds it against libphonenumber's data.
const ZERO_TRUNK = new Set(('20 27 31 32 33 40 41 43 44 46 49 51 53 54 55 57 58 60 61 62 63 64 66 81 82 84 86 90 91 92 93 94 95 98 '
  + '211 212 213 218 231 232 233 234 243 249 250 251 252 254 255 256 260 261 262 263 264 265 291 353 355 358 359 370 373 374 377 '
  + '380 381 382 383 385 386 387 389 421 423 590 591 593 594 595 596 598 686 850 855 856 880 886 961 962 963 964 966 967 970 971 '
  + '972 976 977 994 995 996').split(' '))

// "+639668029171" → "+63 966 802 9171": the number as anyone anywhere reads
// it (the customer's own, the platform's pages); not a number, as it is.
export function prettyPhone(p: string): string {
  const s = splitPhone(p)
  return s && s.local ? `+${s.dial} ${groupNational(s.dial, s.local)}` : p
}

// "+639668029171", "PH" → "0966 802 9171": as it is dialled at home in the
// country home, where the number is of it; '' when it is of another (or not a number).
export function localPhone(p: string, home: string): string {
  const s = splitPhone(p)
  if (!s || !s.local || s.dial !== dialOf(home)) return ''
  // a Chinese mobile (1 and ten digits) is written without the 0; a Beijing
  // landline (area code 10) starts with 1 too and keeps it (review 21f1e0c F12-2)
  const trunk = ZERO_TRUNK.has(s.dial) && !(s.dial === '86' && /^1\d{10}$/.test(s.local)) ? '0' : ''
  return trunk + groupNational(s.dial, s.local)
}

// The country a number is of, by its code: the main one of those sharing it.
const MAIN: Record<string, string> = { '1': 'US', '7': 'RU', '44': 'GB', '39': 'IT', '61': 'AU', '47': 'NO', '590': 'GP', '262': 'RE', '599': 'CW', '212': 'MA', '358': 'FI' }
export function phoneCountryOf(p: string): string {
  const s = splitPhone(p)
  if (!s) return ''
  return MAIN[s.dial] ?? Object.keys(CODES).find(c => CODES[c] === s.dial) ?? ''
}

// Links: a number kept whole dials from any phone; WhatsApp wants the digits.
export const telHref = (p: string) => 'tel:' + p.replace(/[^+\d]/g, '')
export const waHref = (p: string) => 'https://wa.me/' + p.replace(/\D/g, '')
