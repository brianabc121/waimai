// 汇率页 (docs/EXCHANGE_RATE_DESIGN.md): what the pages read, what this
// phone keeps (the country picked, the customer's own list, the chart's
// range) and how the numbers are written (§9). Every "A = B" is a foreign
// money on the left and the local one on the right (HL17); v is what one of
// the left buys of the right, unit how many of the left are written (HL15).
// The numbers are only shown: nothing here reaches a price or a balance.
// Texts are [zh, en]; the other languages are in locales/. The prefix is xr.
import { reactive } from 'vue'
import { get } from './api'
import { extend, intlTag, locale, shown, t } from './i18n'
import { mallCountry } from './mall'
import { plaza } from './plaza'

// the few the ways in from other pages need (RateStrip); the pages' own are
// in ratesTexts.ts, so the mall's home does not download them
extend({
  'xr.title': ['汇率', 'Exchange rates'],
  'xr.today': ['今日汇率', 'Today’s rates'],
  'xr.more': ['更多汇率', 'More rates'],
  'xr.flat': ['持平', 'Unchanged'],
})

// ---- what the server says (internal/app/fx_read.go) ----
export interface RateRow {
  base: string; quote: string; v: number; day: string; prev?: number; prev_day?: string; change: number
  year_ago?: number; year_day?: string; spark?: number[]; unit: number; rev_unit: number; stale?: boolean; group?: string
}
export interface RateOfficial { bank: string; bank_name: string; base: string; quote: string; v: number; day: string; blend?: number }
export interface RateBoard {
  country: string; local: string; from: 'asked' | 'ip' | 'default'; day: string; updated_at: string | null
  hero: RateRow | null; rows: RateRow[]; hidden?: string[]; official: RateOfficial[]; notes: Record<string, string>
  short: Record<string, string>; consular?: string; consular_checked?: string; entry_on: boolean; source: string
  // the currencies whose prices the platform pushes, with the line of where from ("" = xr.pushed)
  pushed?: Record<string, string>
}
export interface RatePoint { day: string; v: number; gap?: boolean }
export interface RateStats { hi: number; hi_day: string; lo: number; lo_day: string; avg: number; first: number; last: number; from: string; to: string; change: number; count: number }
export interface RateHistory { row: RateRow | null; range: RateRange; points: RatePoint[]; stats: RateStats; weekly: boolean; no_data?: boolean; notes: Record<string, string>; pushed?: Record<string, string> }
export interface RateCurrency { code: string; short?: string; note?: string; unit: number; major: boolean; day: string; stale?: boolean; out: number[]; in: number[]; digits: number }
export interface RateCountry { country: string; local: string; mall?: boolean }
export const RANGES = ['1w', '1m', '3m', '1y', '5y'] as const
export type RateRange = typeof RANGES[number]

// ---- kept on this phone (HL2 ①, HL14, HL18) ----
const K_COUNTRY = 'rates_country', K_LIST = 'rates_list', K_RANGE = 'rates_range'
const read = (k: string) => { try { return localStorage.getItem(k) || '' } catch { return '' } }
const write = (k: string, v: string) => { try { if (v) localStorage.setItem(k, v); else localStorage.removeItem(k) } catch { /* a private window */ } }
export const rates = reactive<{ country: string; list: string[]; range: RateRange; names: Record<string, string> }>({
  country: read(K_COUNTRY),
  list: read(K_LIST).split(',').filter(c => /^[A-Z]{3}$/.test(c)),
  range: (RANGES as readonly string[]).includes(read(K_RANGE)) ? read(K_RANGE) as RateRange : '1m',
  names: {},
})
export function pickCountry(cc: string) { rates.country = cc; write(K_COUNTRY, cc) }
export function saveList(list: string[]) { rates.list = list; write(K_LIST, list.join(',')) }
export function saveRange(r: RateRange) { rates.range = r; write(K_RANGE, r) }

// ---- reading ----
const lang = () => `lang=${encodeURIComponent(locale.value)}`
// the country the page asks for (HL2): picked here, else the marketplace's,
// else the plaza city's; the server then takes Cloudflare's or the main market
export function boardQuery(list = rates.list): string {
  const p = new URLSearchParams()
  const cc = rates.country || mallCountry()
  if (cc) p.set('country', cc)
  else if (plaza.city) p.set('plaza', String(plaza.city))
  if (list.length) p.set('list', list.join(','))
  return p.toString() + '&' + lang()
}
export async function loadBoard(): Promise<RateBoard> {
  const b = await get<RateBoard>('/rates/board?' + boardQuery())
  Object.assign(rates.names, b.short)
  return b
}
const histories = new Map<string, Promise<RateHistory>>()
export function loadHistory(base: string, quote: string, range: RateRange): Promise<RateHistory> {
  const k = `${base}|${quote}|${range}|${locale.value}`
  let p = histories.get(k)
  if (!p) {
    p = get<RateHistory>(`/rates/history?base=${base}&quote=${quote}&range=${range}&${lang()}`)
    p.catch(() => histories.delete(k))
    histories.set(k, p)
  }
  return p
}
let currencies: Promise<{ currencies: RateCurrency[]; countries: RateCountry[] }> | null = null
let currenciesLang = ''
export function loadCurrencies() {
  if (!currencies || currenciesLang !== locale.value) {
    currenciesLang = locale.value
    currencies = get<{ currencies: RateCurrency[]; countries: RateCountry[] }>('/rates/currencies?' + lang())
    currencies.then(r => { for (const c of r.currencies) if (c.short) rates.names[c.code] = c.short }, () => { currencies = null })
  }
  return currencies
}

// ---- writing the numbers (§9) ----
// the currency's name: the platform's short one, else the browser's
export function ccyName(code: string): string {
  void shown.value
  if (rates.names[code]) return rates.names[code]
  try { return new Intl.DisplayNames([intlTag()], { type: 'currency' }).of(code) || code } catch { return code }
}
export function regionName(cc: string): string {
  try { return new Intl.DisplayNames([intlTag()], { type: 'region' }).of(cc) || cc } catch { return cc }
}
// a flag for a currency: its first two letters are its country (EUR the EU's)
export function flag(code: string): string {
  const cc = code.slice(0, 2).toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc) || cc[0] === 'X') return ''
  return String.fromCodePoint(...[...cc].map(c => 0x1F1E6 + c.charCodeAt(0) - 65))
}
export function countryFlag(cc: string): string { return /^[A-Z]{2}$/.test(cc) ? flag(cc + 'X') : '' }

const cjk = () => shown.value === 'zh' || shown.value === 'zh-Hant' || shown.value === 'ja'
const fmts = new Map<string, Intl.NumberFormat>()
function nf(min: number, max: number): Intl.NumberFormat {
  const k = `${intlTag()}|${min}|${max}`
  let f = fmts.get(k)
  if (!f) { f = new Intl.NumberFormat(intlTag(), { minimumFractionDigits: min, maximumFractionDigits: max }); fmts.set(k, f) }
  return f
}
// sig writes n significant figures, never cutting the whole part (HL16):
// 9.5886, 64.168, 26,050
export function sig(v: number, n: number): string {
  if (!isFinite(v)) return '—'
  if (v === 0) return nf(0, 0).format(0)
  const whole = Math.floor(Math.log10(Math.abs(v))) + 1
  const d = Math.max(0, Math.min(10, n - whole))
  return nf(d, d).format(v)
}
// fixed writes a money amount with its decimals (§7)
export function fixed(v: number, digits: number): string { return nf(digits, digits).format(v) }
// a unit: 1, 100, "1 万" in Chinese and Japanese, else 10,000 (HL15)
export function unitText(u: number): string {
  const l = shown.value
  if ((l === 'zh' || l === 'zh-Hant' || l === 'ja') && u >= 10000) {
    const wan = l === 'zh-Hant' ? '萬' : '万'
    return (u / 10000).toString() + (l === 'ja' ? '' : ' ') + wan
  }
  return nf(0, 0).format(u)
}
// "1 人民币 = 9.5886 比索" (n figures on the right)
export function pairText(base: string, quote: string, v: number, unit: number, n = 4): string {
  return `${unitText(unit)} ${ccyName(base)} = ${sig(v * unit, n)} ${ccyName(quote)}`
}
// up red in Chinese and Japanese, up green in the others (HL27)
export function upIsRed(): boolean { const l = shown.value; return l === 'zh' || l === 'zh-Hant' || l === 'ja' }
export function changeClass(c: number): string { return Math.abs(c) < 0.005 ? 'xr-flat' : (c > 0) === upIsRed() ? 'xr-red' : 'xr-green' }
export function changeText(c: number): string {
  if (Math.abs(c) < 0.005) return t('xr.flat')
  return `${c > 0 ? '▲' : '▼'} ${nf(2, 2).format(Math.abs(c))}%`
}
const dayFmts = new Map<string, Intl.DateTimeFormat>()
function df(o: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const k = intlTag() + JSON.stringify(o)
  let f = dayFmts.get(k)
  if (!f) { f = new Intl.DateTimeFormat(intlTag(), { timeZone: 'UTC', ...o }); dayFmts.set(k, f) }
  return f
}
const asDate = (day: string) => new Date(day + 'T00:00:00Z')
// "12月24日（周四）", "Thu, Dec 24"
export function dayText(day: string): string {
  if (!day) return ''
  const d = asDate(day)
  if (cjk()) return `${df({ month: 'long', day: 'numeric' }).format(d)}（${df({ weekday: 'short' }).format(d)}）`
  return df({ month: 'short', day: 'numeric', weekday: 'short' }).format(d)
}
export function shortDay(day: string): string { return day ? df({ month: 'numeric', day: 'numeric' }).format(asDate(day)) : '' }
export function yearDay(day: string): string { return day ? df({ year: 'numeric', month: 'numeric', day: 'numeric' }).format(asDate(day)) : '' }
// the time of the last read, in the reader's own time zone (HL33)
export function timeText(at: string | null): string {
  if (!at) return ''
  return new Intl.DateTimeFormat(intlTag(), { hour: '2-digit', minute: '2-digit' }).format(new Date(at))
}
// who rose (HL28) and the sentence of HL29
export function riseText(r: RateRow): string {
  if (Math.abs(r.change) < 0.005) return ''
  const p = nf(2, 2).format(Math.abs(r.change))
  return t(r.change > 0 ? 'xr.rise' : 'xr.fall', { name: ccyName(r.base), p })
}
export const colon = () => cjk() ? '：' : ': '
export function humanText(r: RateRow): string {
  const parts: string[] = []
  if (r.prev) {
    const d = r.v - r.prev
    if (Math.abs(r.change) < 0.005) parts.push(t('xr.same_as_prev', { base: ccyName(r.base) }))
    else parts.push(t(d > 0 ? 'xr.more_than_prev' : 'xr.less_than_prev', { base: ccyName(r.base), d: sig(Math.abs(d), 1), quote: ccyName(r.quote) }))
  }
  if (r.year_ago) {
    const p = (r.v / r.year_ago - 1) * 100
    if (Math.abs(p) >= 0.05) parts.push(t(p > 0 ? 'xr.more_than_year' : 'xr.less_than_year', { p: nf(1, 1).format(Math.abs(p)) }))
  }
  return parts.join(cjk() ? '；' : '; ')
}
// the address of a pair: /rates/cny-php
export const pairPath = (base: string, quote: string) => `/rates/${base.toLowerCase()}-${quote.toLowerCase()}`
export function parsePair(s: string): [string, string] | null {
  const m = /^([a-z]{3})-([a-z]{3})$/i.exec(s)
  return m && m[1].toLowerCase() !== m[2].toLowerCase() ? [m[1].toUpperCase(), m[2].toUpperCase()] : null
}
