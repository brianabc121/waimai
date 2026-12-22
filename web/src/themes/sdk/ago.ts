// agoParts is how long ago (or ahead) a moment is, as Intl.RelativeTimeFormat
// takes it: seconds from now (negative: before now) to a number and its
// unit. Rounded first, then the unit chosen: 3,590 seconds ago is "1 hour
// ago", not "60 minutes ago" (review 21f1e0c F15-19).
export function agoParts(seconds: number): [number, 'minute' | 'hour' | 'day'] {
  const sign = seconds < 0 ? -1 : 1, a = Math.abs(seconds)
  const minutes = Math.round(a / 60)
  if (minutes < 60) return [sign * minutes || 0, 'minute']
  const hours = Math.round(a / 3600)
  if (hours < 24) return [sign * hours, 'hour']
  return [sign * Math.round(a / 86400), 'day']
}
