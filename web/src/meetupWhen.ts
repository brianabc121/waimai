// When a meetup is and how far it got (docs/MEETUP_DESIGN.md HZ5, HZ28): a
// meetup's times are read on its own place's clock, wherever the one looking
// is. Kept apart from the API and the texts so that it can be tested alone
// (tests/meetupwhen.test.mjs).

// localDay is the day ("2026-12-26") an instant falls on at a place.
export function localDay(iso: string, tz: string): string {
  const d = new Date(iso)
  try {
    return new Intl.DateTimeFormat('en-CA', { timeZone: tz || 'UTC', year: 'numeric', month: '2-digit', day: '2-digit' }).format(d)
  } catch {
    return d.toISOString().slice(0, 10) // a place's clock the browser does not know
  }
}

// daysBetween counts whole days from one day ("2026-12-24") to another.
export function daysBetween(from: string, to: string): number {
  return Math.round((Date.parse(to + 'T00:00:00Z') - Date.parse(from + 'T00:00:00Z')) / 86400000)
}

const zoned = (tz: string, o: Intl.DateTimeFormatOptions): Intl.DateTimeFormatOptions => ({ ...o, timeZone: tz || 'UTC' })
function fmt(iso: string, tz: string, tag: string, o: Intl.DateTimeFormatOptions): string {
  try {
    return new Intl.DateTimeFormat(tag, zoned(tz, o)).format(new Date(iso))
  } catch {
    return new Intl.DateTimeFormat(tag, o).format(new Date(iso))
  }
}

// clockOf: "15:00", the hour of its place
export const clockOf = (iso: string, tz: string, tag: string) => fmt(iso, tz, tag, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
// dayOf: "12月26日 周六", "Sat, Dec 26"
export const dayOf = (iso: string, tz: string, tag: string) => fmt(iso, tz, tag, { month: 'short', day: 'numeric', weekday: 'short' })
// dateOf: "12月26日", "Dec 26", for a day's heading beside its name
export const dateOf = (iso: string, tz: string, tag: string) => fmt(iso, tz, tag, { month: 'short', day: 'numeric' })
// weekdayOf: "周六", "Sat"
export const weekdayOf = (iso: string, tz: string, tag: string) => fmt(iso, tz, tag, { weekday: 'short' })

// minutesBetween: how long it lasts, or how long before its start sign-ups close
export const minutesBetween = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / 60000)

// What its card says of how far it got (HZ28): "还差 2 人成行", "已成行",
// "已满 · 候补 3", "剩 3 个名额", or nothing to say. going counts its host
// and the friends brought.
export interface Progress { k: 'need' | 'on' | 'full' | 'left' | 'none'; n: number }
export interface Counted { going: number; max_people: number; min_people?: number; waiting: number; on: boolean; phase: string }
export function progressOf(c: Counted): Progress {
  if (c.phase === 'full') return { k: 'full', n: c.waiting }
  if (c.on) return { k: 'on', n: 0 }
  if (c.min_people && c.going < c.min_people) return { k: 'need', n: c.min_people - c.going }
  const left = c.max_people - c.going
  if (left > 0 && left <= 3) return { k: 'left', n: left }
  return { k: 'none', n: 0 }
}

// How far off it starts, by the days of its place: today, tomorrow, in n
// days, or begun on a day before today and still going, which is not "今天"
// (review d70f746 F20-32).
export interface Soon { k: 'on' | 'today' | 'tomorrow' | 'days'; n: number }
export function soonOf(m: { starts_at: string; tz: string }, now: Date = new Date()): Soon {
  const n = daysBetween(localDay(now.toISOString(), m.tz), localDay(m.starts_at, m.tz))
  return { k: n < 0 ? 'on' : n === 0 ? 'today' : n === 1 ? 'tomorrow' : 'days', n }
}

// The days the channel groups its list by (效果图 04): today, tomorrow, then
// each day with its weekday; d is the day's distance from today. The list
// goes by the instant and the days are each place's own, so in a country of
// several clocks a day may come back after the next one: it joins its own
// (review d70f746 F20-28).
export interface DayGroup<T> { day: string; d: number; first: T; items: T[] }
export function byDay<T extends { starts_at: string; tz: string }>(list: T[], now: Date = new Date()): DayGroup<T>[] {
  const out = new Map<string, DayGroup<T>>()
  for (const m of list) {
    const day = localDay(m.starts_at, m.tz), g = out.get(day)
    if (g) g.items.push(m)
    else out.set(day, { day, d: soonOf(m, now).n, first: m, items: [m] })
  }
  return [...out.values()]
}
