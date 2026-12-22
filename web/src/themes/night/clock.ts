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

// running is how long an offer still runs now, in seconds: inside its hours
// of the day and live (started, not ended, uses left), to the end of today's
// hours or to its own last moment (endsIn seconds from now; null: it has
// none), whichever comes first. null: it is not running, nothing to count
// down (review 21f1e0c F15-8: the hours alone counted down an offer that
// was over, or past its end).
export function running(daily: { from: string; to: string }, now: number, live: boolean, endsIn: number | null): number | null {
  const w = within(daily, now)
  if (!w.inside || !live || (endsIn !== null && endsIn <= 0)) return null
  return endsIn === null ? w.left : Math.min(w.left, Math.floor(endsIn))
}

// 2:41:56, or 41:56 under an hour
export function clock(left: number): string {
  const h = Math.floor(left / 3600), m = Math.floor(left / 60) % 60, s = left % 60
  const two = (v: number) => String(v).padStart(2, '0')
  return h ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`
}

// The offer "tonight's offer" shows, of the store's offers on the whole
// order: one with hours each day that runs now, else one with hours, else
// one that runs now; none when there is no such offer. The table page asks
// too, to list the offers itself when the block has nothing to show.
export function tonightDeal<T extends { daily?: unknown; liveNow: boolean }>(all: readonly T[]): T | null {
  return all.find(d => d.daily && d.liveNow) ?? all.find(d => d.daily) ?? all.find(d => d.liveNow) ?? null
}
