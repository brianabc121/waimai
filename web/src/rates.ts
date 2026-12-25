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

extend({
  'xr.title': ['汇率', 'Exchange rates'],
  'xr.today': ['今日汇率', 'Today’s rates'],
  'xr.more': ['更多汇率', 'More rates'],
  'xr.ref_of': ['{day}的参考价', 'Reference rates of {day}'],
  'xr.updated': ['更新于 {time}', 'Updated {time}'],
  'xr.guessed': ['不对就点这里换', 'Not right? Tap to change'],
  'xr.trend': ['走势', 'Chart'],
  'xr.majors': ['主流货币', 'Major currencies'],
  'xr.near': ['邻近和常用', 'Nearby and often used'],
  'xr.overseas': ['海外常用', 'Often used abroad'],
  'xr.mine': ['常看的货币', 'My currencies'],
  'xr.tap_row': ['点一行看走势', 'Tap a row for its chart'],
  'xr.edit': ['编辑', 'Edit'],
  'xr.vs_day': ['比 {day}', 'vs {day}'],
  'xr.flat': ['持平', 'Unchanged'],
  'xr.rise': ['{name}升值 {p}%', '{name} up {p}%'],
  'xr.fall': ['{name}贬值 {p}%', '{name} down {p}%'],
  'xr.more_than_prev': ['1 {base}比前一天多换 {d} {quote}', '1 {base} buys {d} {quote} more than the day before'],
  'xr.less_than_prev': ['1 {base}比前一天少换 {d} {quote}', '1 {base} buys {d} {quote} less than the day before'],
  'xr.same_as_prev': ['1 {base}和前一天换的一样多', '1 {base} buys the same as the day before'],
  'xr.more_than_year': ['比一年前多换 {p}%', '{p}% more than a year ago'],
  'xr.less_than_year': ['比一年前少换 {p}%', '{p}% less than a year ago'],
  'xr.stale': ['数据有点旧（最后一次是 {day}）', 'Data a little old (last on {day})'],
  'xr.no_data': ['暂时没有这个币种的数据', 'No data for this currency at the moment'],
  'xr.load_failed': ['汇率没有加载出来', 'The rates did not load'],
  'xr.r.1w': ['1 周', '1 week'], 'xr.r.1m': ['1 个月', '1 month'], 'xr.r.3m': ['3 个月', '3 months'], 'xr.r.1y': ['1 年', '1 year'], 'xr.r.5y': ['5 年', '5 years'],
  'xr.chart_note': ['图上是每天的参考价，不是实时报价。', 'The chart shows each day’s reference rate, not live quotes.'],
  'xr.chart_hold': ['按住图左右滑看每一天。', 'Hold and slide on the chart to see each day.'],
  'xr.weekly': ['5 年每周一个点。', 'Five years show one point a week.'],
  'xr.table_show': ['看表格', 'Show as a table'], 'xr.table_hide': ['收起表格', 'Hide the table'],
  'xr.col_day': ['日期', 'Date'], 'xr.col_change': ['涨跌', 'Change'],
  'xr.hi': ['最高', 'High'], 'xr.lo': ['最低', 'Low'], 'xr.avg': ['平均', 'Average'], 'xr.change': ['涨跌', 'Change'],
  'xr.days': ['{n} 个交易日', '{n} trading days'], 'xr.since': ['{day} 起', 'since {day}'],
  'xr.official': ['{bank}参考价', '{bank} reference rate'],
  'xr.official_t': ['当地央行参考价', 'Local central bank rates'],
  'xr.blend': ['汇总价 {v}', 'Gathered {v}'],
  'xr.convert': ['换算', 'Convert'], 'xr.convert_hint': ['只算给你看，不能在这里换钱', 'Worked out for you to see; no money changes hands here'],
  'xr.convert_by': ['按 {day}参考价；实际以银行和换汇店的报价为准。', 'At the reference rate of {day}; banks and money changers quote their own.'],
  'xr.swap': ['对调', 'Swap'],
  'xr.amounts': ['常用金额', 'Common amounts'], 'xr.amounts_by': ['按 {day}参考价', 'At the rate of {day}'],
  'xr.source_t': ['数据从哪来', 'Where the rates come from'],
  'xr.source_day': ['数据日期 {day}', 'Data of {day}'],
  'xr.source': ['来源：各国央行和官方机构公布的参考价，经 Frankfurter 汇总', 'Source: reference rates published by central banks and official bodies, gathered by Frankfurter'],
  'xr.about': ['汇率从哪来', 'About these rates'],
  'xr.wrong': ['数字不对？告诉平台客服', 'A number looks wrong? Tell support'],
  'xr.wrong_say': ['汇率页这个数好像不对：{line}（{day}）{link}', 'This number on the rates page looks wrong: {line} ({day}) {link}'],
  'xr.hint': ['今天参考价 1 人民币 = {v} {name}（{day}，只供参考，不会自动改）', 'Today’s reference rate: 1 yuan = {v} {name} ({day}; for reference only, nothing changes by itself)'],
  'xr.disclaimer': ['这是参考价（多家央行公布的中间价汇总），只供参考。去银行、换汇店或汇款时，对方会在这个价上加价，实际换到的会少一些，以对方当时的报价为准。本平台不提供换汇和汇款服务。', 'These are reference rates (the mid rates central banks publish, gathered), for reference only. Banks, money changers and remittance services add their margin, so you get somewhat less; their quote at the time applies. This platform does not change or send money.'],
  'xr.scam_t': ['别找私人换汇', 'Don’t change money with private people'],
  'xr.scam': ['中国驻外使领馆多次提醒：私下找人换汇，对方转进你国内账户的钱可能是诈骗或洗钱的钱，账户会被冻结、还要配合调查；比银行好很多的汇率多半是骗局。请走银行和持牌机构。', 'Chinese embassies have warned many times: money a private changer sends to your account may come from fraud or laundering, and the account can be frozen and investigated. A rate much better than a bank’s is usually a scam. Use banks and licensed businesses.'],
  'xr.call_12308': ['外交部领保 +86 10 12308', 'Consular hotline +86 10 12308'],
  'xr.call_embassy': ['使馆领保 {phone}', 'Embassy consular line {phone}'],
  'xr.checked': ['{day}核对', 'checked {day}'],
  'xr.country_t': ['当地是哪里', 'Where are you?'],
  'xr.use_here': ['用我现在的位置', 'Use where I am'],
  'xr.search_country': ['搜国家或货币', 'Search a country or currency'],
  'xr.mall_countries': ['有商城的国家', 'Countries with the marketplace'],
  'xr.all_countries': ['全部国家', 'All countries'],
  'xr.edit_t': ['编辑常看的货币', 'Edit my currencies'],
  'xr.edit_hint': ['最多 {n} 种，存在这台手机上', 'Up to {n}, kept on this phone'],
  'xr.add': ['添加', 'Add'], 'xr.remove': ['删掉', 'Remove'], 'xr.up': ['上移', 'Move up'], 'xr.down': ['下移', 'Move down'],
  'xr.reset': ['恢复默认', 'Back to the default'], 'xr.done': ['完成', 'Done'],
  'xr.search_ccy': ['搜货币名或代码', 'Search a currency or code'],
  'xr.full': ['已经 {n} 种了', 'Already {n}'],
  'xr.fixed_card': ['大卡不能删', 'The big card stays'],
  'xr.share': ['分享', 'Share'], 'xr.copied': ['链接已复制', 'Link copied'],
  'xr.copy': ['复制链接', 'Copy link'], 'xr.qr_t': ['用手机扫一扫打开', 'Scan to open on a phone'],
  'xr.others': ['其他货币', 'Other currencies'], 'xr.all_rates': ['全部汇率', 'All rates'],
  'xr.about_t': ['汇率从哪来', 'About these rates'],
  'xr.ab.what_t': ['这些数是什么', 'What these numbers are'],
  'xr.ab.what': ['页面上的汇率是各国央行和官方机构每天公布的参考价（中间价），由开源项目 Frankfurter 汇总成一个数。它说明这一天两种货币大约怎么换，不是哪家银行的买入价或卖出价。', 'The rates are the reference (mid) rates central banks and official bodies publish each day, gathered into one number by the open-source Frankfurter. They say roughly how two currencies traded that day; they are not any bank’s buying or selling price.'],
  'xr.ab.bank_t': ['为什么和银行不一样', 'Why a bank’s rate differs'],
  'xr.ab.bank': ['银行、换汇店和汇款公司会在中间价上加价或减价赚差价，还可能另收手续费，所以实际换到的会比这里少一些。换钱和汇款以对方当时的报价为准。', 'Banks, money changers and remittance companies add a margin to the mid rate and may charge fees, so you get somewhat less than shown here. Their quote at the time applies.'],
  'xr.ab.when_t': ['多久更新', 'How often it updates'],
  'xr.ab.when': ['每小时取一次。央行一般在工作日公布一次，周末和节假日没有新数，页面写的是最近一个交易日的参考价，涨跌也和前一个交易日比。', 'We read the rates every hour. Central banks usually publish once a working day; weekends and holidays have no new rates, so the page shows the last trading day’s rate and compares it with the trading day before.'],
  'xr.ab.official_t': ['当地央行的官方价', 'The local central bank’s own rate'],
  'xr.ab.official': ['有的国家的央行自己也公布参考价，页面上另起一行写出来，方便和汇总价对照。有些货币官方价和市面价差很多，页面会在那种货币下面提醒。', 'Where the local central bank publishes its own rate, the page shows it on a line of its own to compare. For currencies whose official and street rates differ a lot, the page says so.'],
  'xr.ab.old_t': ['为什么有的币种数据旧', 'Why some currencies are behind'],
  'xr.ab.old': ['有些货币只有一两家央行公布，那几家放假或停发时就没有新数。超过 4 个交易日没新数会标“数据有点旧”，超过 15 天就先不显示。', 'Some currencies are published by one or two central banks only; when they are closed there is no new rate. After 4 trading days without one the page says the data is a little old, and after 15 days it hides the currency.'],
  'xr.ab.wrong_t': ['数字不对怎么办', 'If a number looks wrong'],
  'xr.ab.wrong': ['跳得太多的数会先扣下，平台确认了才显示。如果你觉得哪个数不对，请在“我的”里联系平台客服。', 'A rate that jumps too far is held back until the platform checks it. If a number looks wrong, contact the platform’s support from Me.'],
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
}
export interface RatePoint { day: string; v: number; gap?: boolean }
export interface RateStats { hi: number; hi_day: string; lo: number; lo_day: string; avg: number; first: number; last: number; from: string; to: string; change: number; count: number }
export interface RateHistory { row: RateRow | null; range: RateRange; points: RatePoint[]; stats: RateStats; weekly: boolean; no_data?: boolean; notes: Record<string, string> }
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
