// The job card's sums, kept apart from the pages so the tests can run them
// (docs/SEEKER_CARD_DESIGN.md §4.2, §5, Q8, Q10): how far the card is filled
// in and what to fill in next, "can start now", the days' shortcuts, the
// languages common where the customer is, the ready phrases of "about you",
// and a first look for contacts (the server checks again, internal/app
// community.go contactIn).

export interface CardLike {
  name: string; wants: string[]; kinds: string[]; days: number[]; parts: string[]; start_on: string
  area: string; langs: { code: string }[]; experience: unknown[]; intro: string
}

// The seven parts counted (§4.2). Jobs done are not: someone who never had a
// job can still fill in the whole card.
// the parts the card page's sheet changes one at a time
export type SeekerField = 'name' | 'wants' | 'time' | 'area' | 'langs' | 'exp' | 'intro'

export const CARD_PARTS = ['name', 'wants', 'kinds', 'time', 'area', 'langs', 'intro'] as const
export type CardPart = typeof CARD_PARTS[number]
// what to ask for first: what the stores look at first
const NEXT_ORDER: CardPart[] = ['wants', 'time', 'langs', 'kinds', 'area', 'intro', 'name']

export function partDone(c: CardLike, p: CardPart): boolean {
  switch (p) {
    case 'name': return !!c.name.trim()
    case 'wants': return c.wants.length > 0
    case 'kinds': return c.kinds.length > 0
    case 'time': return c.days.length > 0 && c.parts.length > 0
    case 'area': return !!c.area.trim()
    case 'langs': return c.langs.length > 0
    case 'intro': return !!c.intro.trim()
  }
}

// cardDone: how many of the seven are filled in, and the missing ones in the
// order to ask for them.
export function cardDone(c: CardLike): { n: number; total: number; missing: CardPart[] } {
  const missing = NEXT_ORDER.filter(p => !partDone(c, p))
  return { n: CARD_PARTS.length - missing.length, total: CARD_PARTS.length, missing }
}

// a date as YYYY-MM-DD in the device's own day
export function ymd(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}
// startsNow: "马上" was chosen, or the day has come (Q10)
export const startsNow = (startOn: string, today = new Date()) => !!startOn && startOn <= ymd(today)
// the Monday after today (a Monday's next Monday is a week on)
export function nextMonday(today = new Date()): string {
  const d = new Date(today.getFullYear(), today.getMonth(), today.getDate())
  d.setDate(d.getDate() + ((8 - d.getDay()) % 7 || 7))
  return ymd(d)
}

// The days' shortcuts: every day, Monday to Friday, the weekend.
export const DAY_PRESETS = { all: [1, 2, 3, 4, 5, 6, 7], work: [1, 2, 3, 4, 5], end: [6, 7] } as const
export type DayPreset = keyof typeof DAY_PRESETS
export function presetOf(days: number[]): DayPreset | '' {
  const s = [...days].sort((a, b) => a - b).join(',')
  for (const k of Object.keys(DAY_PRESETS) as DayPreset[]) if (DAY_PRESETS[k].join(',') === s) return k
  return ''
}
// dayRuns: the days in runs, for "周一至周六" or "周一、三、五" (a run is three days or more)
export function dayRuns(days: number[]): number[][] {
  const s = [...new Set(days)].filter(d => d >= 1 && d <= 7).sort((a, b) => a - b)
  const runs: number[][] = []
  for (const d of s) {
    const last = runs[runs.length - 1]
    if (last && last[last.length - 1] === d - 1) last.push(d); else runs.push([d])
  }
  return runs.flatMap(r => r.length >= 3 ? [[r[0], r[r.length - 1]]] : r.map(d => [d]))
}

// The languages most spoken where the customer is, first (§5). Elsewhere the
// Chinese ones and English come first.
const COMMON: Record<string, string[]> = {
  PH: ['tl', 'en', 'zh', 'nan', 'yue'], MY: ['ms', 'en', 'zh', 'yue', 'hak', 'nan'], SG: ['en', 'zh', 'ms', 'nan', 'yue'],
  TH: ['th', 'en', 'zh'], VN: ['vi', 'en', 'zh', 'yue'], KH: ['km', 'en', 'zh', 'vi'], MM: ['my', 'en', 'zh'],
  ID: ['id', 'en', 'zh', 'hak', 'nan'], JP: ['ja', 'en', 'zh', 'ko'], KR: ['ko', 'en', 'zh'],
}
export function langOrder(all: readonly string[], country = ''): string[] {
  const first = COMMON[country.toUpperCase()] ?? ['zh', 'en', 'yue', 'nan', 'hak']
  return [...first.filter(l => all.includes(l)), ...all.filter(l => !first.includes(l))]
}
// how many of them show before "更多"
export const LANGS_SHOWN = 5

// The ready phrases of "about you", by the jobs wanted (§5); the last ones
// suit anyone. Each is a text key jb.ph.<name>.
const PHRASES: Record<string, string[]> = {
  waiter: ['smile', 'langs', 'weekend'], cashier: ['cash', 'smile', 'langs'], cook: ['fast', 'heat', 'cook', 'night'],
  kitchen_help: ['fast', 'clean', 'learn'], dishwasher: ['clean', 'fast'], packer: ['fast', 'clean'], rider: ['road', 'bike'],
  drinks: ['drinks', 'smile'], manager: ['lead', 'langs'], other: ['learn'],
}
const ANYONE = ['hard', 'long', 'room', 'meals']
export function phrasesFor(wants: string[]): string[] {
  const out: string[] = []
  for (const w of wants) for (const p of PHRASES[w] ?? []) if (!out.includes(p)) out.push(p)
  return [...out.slice(0, 4), ...ANYONE]
}
// a phrase goes on the end of the text, or comes off it again
export function togglePhrase(text: string, phrase: string, sep: string): string {
  const parts = text.split(sep).map(s => s.trim()).filter(Boolean)
  const end = /[。.!！]$/
  const bare = parts.map(p => p.replace(end, ''))
  const i = bare.indexOf(phrase)
  if (i >= 0) { parts.splice(i, 1); return parts.join(sep) }
  return [...parts, phrase].join(sep)
}
export const hasPhrase = (text: string, phrase: string, sep: string) =>
  text.split(sep).map(s => s.trim().replace(/[。.!！]$/, '')).includes(phrase)

// contactIn: a first look for a link, a messaging account or a phone number
// (seven digits or more), as the server reads it.
const LINK = /https?:\/\/|www\.|\b(?:t\.me|wa\.me|line\.me|bit\.ly|u\.wechat\.com|weixin\.qq\.com)\/|\b[a-z0-9-]{2,}\.(?:com|net|org|cn|me|io|co|ph|my|sg|vn|th|id|kh|mm|info|link|xyz|top|cc|tv|app|shop|site|online)\b/
const IM = /(?:微信|威信|薇信|徽信|v信|vx|wx|weixin|wechat|加v|加微|telegram|tg|电报|飞机|纸飞机|whatsapp|whats app|wa号|line ?id|line号|qq|扣扣|zalo|viber|kakao)\s*(?:号|id|账号|帐号)?\s*[:：=是]?\s*@?[a-z0-9_\-.]{5,}/
const PHONE = /\+?\(?\d[\d\s\-.()]{5,}\d/g
export function contactIn(text: string): string {
  // full-width letters and digits read as the plain ones, as the server does
  const s = text.replace(/[！-～]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xfee0)).replace(/　/g, ' ').toLowerCase()
  const link = s.match(LINK)?.[0]
  if (link) return link
  const im = s.match(IM)?.[0]
  if (im) return im
  for (const m of s.match(PHONE) ?? []) if ((m.match(/\d/g) ?? []).length >= 7) return m
  return ''
}
