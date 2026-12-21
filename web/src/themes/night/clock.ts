// The store's clock for "tonight's offer": the seconds since midnight in the
// store's time zone, and how long until an offer's daily hours end.
const DAY = 86400

export function storeSeconds(timezone: string, now = new Date()): number {
  let parts: Intl.DateTimeFormatPart[]
  try {
    parts = new Intl.DateTimeFormat('en-GB', { timeZone: timezone || undefined, hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).formatToParts(now)
  } catch {
    parts = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).formatToParts(now)
  }
  const n = (type: string) => Number(parts.find(p => p.type === type)?.value ?? 0)
  return (n('hour') % 24) * 3600 + n('minute') * 60 + n('second')
}

const secs = (hhmm: string) => { const [h, m] = hhmm.split(':').map(Number); return ((h || 0) * 3600 + (m || 0) * 60) % DAY }

// inside: the hours are on now; left: the seconds until they end (inside)
// or until they start (not inside). A "to" before the "from" is the next day's.
export function within(daily: { from: string; to: string }, now: number): { inside: boolean; left: number } {
  const from = secs(daily.from), to = secs(daily.to)
  const inside = from < to ? now >= from && now < to : now >= from || now < to
  return { inside, left: ((inside ? to : from) - now + DAY) % DAY }
}

// 2:41:56, or 41:56 under an hour
export function clock(left: number): string {
  const h = Math.floor(left / 3600), m = Math.floor(left / 60) % 60, s = left % 60
  const two = (v: number) => String(v).padStart(2, '0')
  return h ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`
}
