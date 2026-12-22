// What an album calls a day (profile.ts albumDays). No i18n, no DOM
// (tests/albumday.test.mjs).

function sameDay(a: Date, b: Date) { return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate() }

// albumDayKind: 'today', 'yesterday', else a date, which says its year when
// it is not this year's. Today and yesterday never carry one: on 1 January
// the day before read "昨天 2026年12月" (review 21f1e0c F10a-20).
export function albumDayKind(d: Date, now: Date): 'today' | 'yesterday' | 'date' | 'date-year' {
  if (sameDay(d, now)) return 'today'
  const y = new Date(now); y.setDate(y.getDate() - 1)
  if (sameDay(d, y)) return 'yesterday'
  return d.getFullYear() === now.getFullYear() ? 'date' : 'date-year'
}
