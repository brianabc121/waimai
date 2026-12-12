// The days of a period on the head office's clock — its first store's time
// zone, as the stores' own pages go by the store's: a boss away from home, or
// a browser on another clock, still sees the stores' today. "2026-12-12".
export type HQPeriod = 'today' | 'yesterday' | 'week' | 'month' | 'custom'
function dayAt(d: Date, tz: string): string {
  const o: Record<string, string> = {}
  for (const x of new Intl.DateTimeFormat('en-US', { timeZone: tz || undefined, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(d)) o[x.type] = x.value
  return `${o.year}-${o.month}-${o.day}`
}
const plusDays = (day: string, n: number) => {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}
export function hqSpan(p: HQPeriod, tz: string, now = new Date()): [string, string] {
  const today = dayAt(now, tz)
  switch (p) {
    case 'yesterday': { const y = plusDays(today, -1); return [y, y] }
    case 'week': {
      const [y, m, d] = today.split('-').map(Number)
      return [plusDays(today, -((new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7)), today]
    }
    case 'month': return [today.slice(0, 8) + '01', today]
  }
  return [today, today]
}
