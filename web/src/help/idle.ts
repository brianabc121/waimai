// When the hippo speaks and what it says (docs/HELPER_DESIGN.md §12.3–§12.6,
// §12.10): a stop long enough (ZS39), may it speak now (ZS44, ZS46), which tip
// (ZS42), what hearing one or not does to the count (ZS45, ZS46), a holiday,
// a doze, looking for something (ZS29) and news once a week (ZS30). No browser, no
// Vue: web/tests/helperidle.test.mjs runs it on a clock of its own; tips.ts
// feeds it the page.
import { pageIs } from './quiet.ts'

export type Outcome = 'clicked' | 'ok' | 'ignored' | 'never'
export interface Tip {
  id: string
  page?: string
  kind: 'todo' | 'trick' | 'news' | 'stuck'
  if?: string[]
  unless?: string[]
  text: string
  go?: string
  // a place of go's steps that must be on the page (and where 看看在哪 starts)
  at?: string
  from?: string
  // the platform's own: the last day it is said, the stores it is for
  // (docs/HELPER_DESIGN.md §12.9)
  until?: string
  for?: { kinds?: string[] }
}
// Limits: seconds of a stop, minutes between two, tips a day (a side's, ZS44)
export interface Limits { on: boolean; idle: number; gap: number; day: number }
export interface Seen { shown: number; ignored: number; last: number; outcome: '' | Outcome }
// Mine: a person's tips: how many they want, the week of quiet, three in a
// row nobody heard, the hello, today's count by their own day, the last one
export interface Mine {
  tips: '' | 'more' | 'quiet'
  quietUntil: number
  ignoredRun: number
  intro: boolean
  day: string
  today: number
  lastAt: number
  seen: Record<string, Seen>
}

export const MIN = 60_000, DAY = 86_400_000, WEEK = 7 * DAY
export const NEWS_FOR = 60 // days a feature is news from its from (ZS30)
export const QUIET_RUN = 3 // three nobody heard: a week of quiet (ZS46)
export const SHOW_FOR = 8000 // the bubble goes by itself (ZS48)

// mine: what a person has never heard
export const fresh0 = (): Mine => ({ tips: '', quietUntil: 0, ignoredRun: 0, intro: false, day: '', today: 0, lastAt: 0, seen: {} })

// limitsOf: 多一点 is half the gap and two more a day (ZS50)
export function limitsOf(l: Limits, tips: Mine['tips']): Limits {
  return tips === 'more' ? { ...l, gap: l.gap / 2, day: l.day + 2 } : l
}

// Clock: when the person last did something on the page, when the page was
// opened, and when they came back after ten minutes away (0: not)
export interface Clock { act: number; page: number; back: number }
export const AWAY = 10 * MIN

// stopped: a stop long enough on a page open five seconds (ZS39); back from
// ten minutes away, five seconds without a move is enough
export function stopped(c: Clock, idle: number, now: number): boolean {
  if (now - c.page < 5000) return false
  if (c.back && c.act <= c.back) return now - c.back >= 5000
  return now - c.act >= idle * 1000
}

// may: '' when the person may hear one now, else why not (ZS44, ZS46, ZS50)
export function may(m: Mine, l: Limits, now: number, day: string): '' | 'off' | 'quiet' | 'resting' | 'gap' | 'day' {
  if (!l.on) return 'off'
  if (m.tips === 'quiet') return 'quiet'
  if (m.quietUntil > now) return 'resting'
  const lim = limitsOf(l, m.tips)
  if (m.lastAt && now - m.lastAt < lim.gap * MIN) return 'gap'
  if (m.day === day && m.today >= lim.day) return 'day'
  return ''
}

// fresh: a tip may be said (ZS45): never said; or said once, nobody heard
// it, and a week ago. 带我去, 知道了 and 这条别再说 end it. 找什么？问我 (ZS29)
// is said whenever someone looks for something, until 这条别再说.
export function fresh(s: Seen | undefined, now: number, kind: Tip['kind'] = 'trick'): boolean {
  if (kind === 'stuck') return s?.outcome !== 'never'
  if (!s || !s.shown) return true
  if (s.outcome === 'clicked' || s.outcome === 'ok' || s.outcome === 'never') return false
  if (s.shown >= 2) return false
  return now - s.last >= WEEK
}

// Here: the page and the person, as tips.ts knows them
export interface Here {
  path: string
  route?: string // the router's name of it (/o/:token), when it is known
  day: string
  holds: (cond: string) => boolean // a condition of if / unless
  open: (go: string) => boolean // the person may use the entry (reach.ts)
  there: (t: Tip) => boolean // what it points at is on the page
}

// rank: what is the person's own to do first, then this page's tricks, then
// those of any page, then news (ZS42)
const rank = (t: Tip) => t.kind === 'todo' ? 0 : t.kind === 'trick' ? (t.page ? 1 : 2) : 3

// news: a feature is news for NEWS_FOR days from its from (ZS30)
export function isNews(t: Tip, day: string): boolean {
  if (t.kind !== 'news' || !t.from || t.from > day || (t.until && t.until < day)) return false
  return (Date.parse(day) - Date.parse(t.from)) / DAY < NEWS_FOR
}
// newsLately: a feature was told this week; one a week (ZS30)
export const newsLately = (tips: Tip[], m: Mine, now: number) =>
  tips.some(t => t.kind === 'news' && (m.seen[t.id]?.shown ?? 0) > 0 && now - m.seen[t.id].last < WEEK)

// pick: the tip to say now, or none
export function pick(tips: Tip[], m: Mine, h: Here, now: number): Tip | null {
  const lately = newsLately(tips, m, now)
  const ok = (t: Tip) => t.kind !== 'stuck' && (!t.from || t.from <= h.day) && (!t.until || t.until >= h.day) && (!t.page || pageIs(t.page, h.path, h.route)) &&
    (t.kind !== 'news' || (!lately && isNews(t, h.day))) &&
    (t.if ?? []).every(h.holds) && !(t.unless ?? []).some(h.holds) &&
    (!t.go || h.open(t.go)) && fresh(m.seen[t.id], now) && h.there(t)
  let best: Tip | null = null
  for (const t of tips) if ((!best || rank(t) < rank(best)) && ok(t)) best = t
  return best
}

// news: the features still news for the person, for the panel's 新功能 and
// the placard (ZS30): the ones they may use, not 这条别再说
export function news(tips: Tip[], m: Mine, day: string, open: (go: string) => boolean): Tip[] {
  return tips.filter(t => isNews(t, day) && (!t.go || open(t.go)) && m.seen[t.id]?.outcome !== 'never')
}
// unheard: news the person has not seen yet, the placard's (ZS30)
export const unheard = (ns: Tip[], m: Mine) => ns.filter(t => !m.seen[t.id]?.shown)

// heard: seen in the panel's 新功能, not one of the day's (ZS30)
export function heard(m: Mine, ids: string[], now: number): Mine {
  const seen = { ...m.seen }
  for (const id of ids) seen[id] = { shown: Math.max(1, seen[id]?.shown ?? 0), ignored: seen[id]?.ignored ?? 0, last: now, outcome: 'ok' }
  return { ...m, seen }
}

// Holiday: a day of the year (MM-DD) or a date (lunar ones move) with its
// greeting (ZS42 4.); the hat is on all day, the greeting is the day's first
// stop, and neither counts as one of the day's (ZS44). countries: where it
// is greeted, every country when none (the platform's calendar, §12.9); cc
// is where the person is ('' when not known: only the ones of everywhere)
export interface Holiday { id: string; days: string[]; hat: 'santa' | 'party'; text: string; countries?: string[] }
export function holidayOf(hs: Holiday[], day: string, cc = ''): Holiday | null {
  const md = day.slice(5)
  return hs.find(h => h.days.some(d => d === day || d === md) && (!h.countries?.length || h.countries.includes(cc))) ?? null
}

// dozing: nothing to say and long without a move: the eyes close (ZS42 5.),
// a customer after two minutes, the back office and the work app after five
export const dozeAfter = (side: string) => (side === 'customer' ? 2 : 5) * MIN
export const dozing = (c: Clock, side: string, now: number) => now - c.page >= 5000 && now - c.act >= dozeAfter(side)

// Looking for something (ZS29): in 20 seconds three menu groups opened or
// closed, or four tabs of one page, with no page opened and nothing else
// pressed (a page or another press starts it again)
export type Look = 'group' | 'tab'
export const LOOK_FOR = 20_000
export function looking(moves: { k: Look; at: number }[], now: number): boolean {
  const recent = moves.filter(x => now - x.at <= LOOK_FOR)
  return recent.filter(x => x.k === 'group').length >= 3 || recent.filter(x => x.k === 'tab').length >= 4
}

// said: one more today (by the person's own day) and the last one now
export function said(m: Mine, id: string, now: number, day: string): Mine {
  const s = m.seen[id] ?? { shown: 0, ignored: 0, last: 0, outcome: '' }
  return { ...m, day, today: m.day === day ? m.today + 1 : 1, lastAt: now, seen: { ...m.seen, [id]: { ...s, shown: s.shown + 1, last: now, outcome: '' } } }
}

// ended: how it ended (ZS45); the third in a row nobody heard begins a week
// of quiet (ZS46), anything heard starts the count again
export function ended(m: Mine, id: string, how: Outcome, now: number): Mine {
  const s = m.seen[id] ?? { shown: 1, ignored: 0, last: now, outcome: '' }
  const seen = { ...m.seen, [id]: { ...s, outcome: how, ignored: s.ignored + (how === 'ignored' ? 1 : 0) } }
  if (how !== 'ignored') return { ...m, seen, ignoredRun: 0 }
  const run = m.ignoredRun + 1
  return run >= QUIET_RUN ? { ...m, seen, ignoredRun: 0, quietUntil: now + WEEK } : { ...m, seen, ignoredRun: run }
}

// night: a customer's own 22:00–08:00 (ZS40)
export const night = (hour: number) => hour >= 22 || hour < 8

// localDay: the person's own day, 2026-12-25
export function localDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}
