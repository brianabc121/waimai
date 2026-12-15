// Times on a store's clock as a datetime-local field writes them
// ("2026-12-16T12:00"), whatever this computer's own clock is: a manager
// writing for a store in another time zone means the store's 12:00 (review
// 5b80f72 F10b-13). Without a zone (or one this browser does not know), this
// computer's. A pure module: web/tests/zonetime.test.mjs runs it as it is.

const two = (n: number) => String(n).padStart(2, '0')

// the parts of an instant on the clock of tz, as numbers
function clock(at: number, tz?: string): number[] {
  if (!tz) {
    const d = new Date(at)
    return [d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes()]
  }
  const o: Record<string, number> = {}
  const f = new Intl.DateTimeFormat('en-US', { timeZone: tz, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  for (const p of f.formatToParts(new Date(at))) if (p.type !== 'literal') o[p.type] = Number(p.value)
  return [o.year, o.month, o.day, o.hour === 24 ? 0 : o.hour, o.minute]
}
function known(tz?: string): string | undefined {
  if (!tz) return undefined
  try { new Intl.DateTimeFormat('en-US', { timeZone: tz }); return tz } catch { return undefined }
}

// wallOf is an instant as the store's clock shows it, for a datetime-local field.
export function wallOf(at: Date, tz?: string): string {
  const [y, mo, d, h, mi] = clock(at.getTime(), known(tz))
  return `${y}-${two(mo)}-${two(d)}T${two(h)}:${two(mi)}`
}

// wallToIso is the instant of a datetime-local value read on the store's
// clock; '' for one that is not a time.
export function wallToIso(v: string, tz?: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(v)
  if (!m) return ''
  const zone = known(tz)
  const [y, mo, d, h, mi] = m.slice(1).map(Number)
  if (!zone) {
    const at = new Date(y, mo - 1, d, h, mi)
    return isNaN(at.getTime()) ? '' : at.toISOString()
  }
  // a guess, then moved by how far the store's clock shows it off (twice: a
  // change of summer time between the two)
  const want = Date.UTC(y, mo - 1, d, h, mi)
  let at = want
  for (let i = 0; i < 2; i++) {
    const [py, pmo, pd, ph, pmi] = clock(at, zone)
    at += want - Date.UTC(py, pmo - 1, pd, ph, pmi)
  }
  return new Date(at).toISOString()
}

// tomorrowAt is tomorrow at the hour on the store's clock, for a datetime-local field.
export function tomorrowAt(hour: number, tz?: string, now = new Date()): string {
  const [y, mo, d] = wallOf(now, tz).slice(0, 10).split('-').map(Number)
  const next = new Date(Date.UTC(y, mo - 1, d + 1))
  return `${next.getUTCFullYear()}-${two(next.getUTCMonth() + 1)}-${two(next.getUTCDate())}T${two(hour)}:00`
}
