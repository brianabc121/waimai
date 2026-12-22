// Dates and clock times in the store's time zone, whatever the browser's is.

const parts = (ms: number, timeZone: string) => {
  const f = new Intl.DateTimeFormat('en-CA', { timeZone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  const o: Record<string, string> = {}
  for (const p of f.formatToParts(new Date(ms))) o[p.type] = p.value
  return o
}
/** "2026-11-21" of an instant in the zone */
export const dayOf = (iso: string | number, tz: string) => { const p = parts(typeof iso === 'number' ? iso : Date.parse(iso), tz); return `${p.year}-${p.month}-${p.day}` }
/** "09:58" of an instant in the zone */
export const clock = (iso: string | number, tz: string) => { const p = parts(typeof iso === 'number' ? iso : Date.parse(iso), tz); return `${p.hour}:${p.minute}` }
/** value for <input type="datetime-local"> */
export const toInput = (iso: string, tz: string) => `${dayOf(iso, tz)}T${clock(iso, tz)}`
/** the instant of a wall-clock time ("2026-11-21T09:58") in the zone */
export function fromInput(local: string, tz: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(local)
  if (!m) return null
  const want = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5])
  let guess = want
  for (let i = 0; i < 2; i++) {
    const p = parts(guess, tz)
    guess += want - Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute)
  }
  return new Date(guess).toISOString()
}
/** hours since midnight of `day` in the zone, may be below 0 or above 24 */
export const hoursInto = (iso: string | number, day: string, tz: string) =>
  ((typeof iso === 'number' ? iso : Date.parse(iso)) - Date.parse(fromInput(day + 'T00:00', tz)!)) / 3600000
export const addDays = (day: string, n: number) => {
  const at = Date.parse(day + 'T00:00:00Z')
  // an empty or broken date stays as it is: the arrows do nothing on it,
  // rather than throw (review 5b80f72 F03-16)
  return Number.isNaN(at) ? day : new Date(at + n * 86400000).toISOString().slice(0, 10)
}
export const monthStart = (day: string) => day.slice(0, 8) + '01'
export const monthEnd = (day: string) => { const [y, m] = day.split('-').map(Number); return new Date(Date.UTC(y, m, 0)).toISOString().slice(0, 10) }
export const addMonths = (day: string, n: number) => { const [y, m] = day.split('-').map(Number); return new Date(Date.UTC(y, m - 1 + n, 1)).toISOString().slice(0, 10) }
export const weekday = (day: string) => new Date(day + 'T00:00:00Z').getUTCDay()
/** minutes as "4:12" */
export const hm = (min: number) => { const r = Math.round(min); return `${Math.floor(r / 60)}:${String(r % 60).padStart(2, '0')}` }
export const metres = (m: number) => m >= 1000 ? `${(m / 1000).toFixed(1)} km` : `${m} m`

// stepPeriod moves a period of days by n of its own lengths, never past
// today: it then stops at today and keeps its length (review 5b80f72 F03-20)
export function stepPeriod(from: string, to: string, n: number, today: string): [string, string] {
  const len = Math.round((Date.parse(to) - Date.parse(from)) / 86400000) + 1
  // one of the two days empty or broken: the arrows do nothing, rather than
  // throw on a length that is no number (review R11 F03-13)
  if (!Number.isFinite(len)) return [from, to]
  let f = addDays(from, len * n), e = addDays(to, len * n)
  if (e > today) { e = today; f = addDays(e, 1 - len) }
  return [f, e]
}

// startAt: a time of day [start, end) in minutes (end past 1440 is past
// midnight) with its start moved to x. The end stays where it was, past
// midnight if it was, unless the start passes a same-day end: then the time
// keeps its length (review 5b80f72 F03-19: 09:00–12:00 started at 13:00 was
// 13:00–12:00).
export function startAt(start: number, end: number, x: number): [number, number] {
  const len = end - start, endAt = end % 1440, overnight = end >= 1440
  return [x, endAt > x ? endAt : overnight ? endAt + 1440 : x + (len > 0 && len < 1440 ? len : 60)]
}
