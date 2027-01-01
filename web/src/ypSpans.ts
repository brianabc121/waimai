// The spans of a day in the forms of 黄页 (views/yp/YpEdit.vue, the
// platform's CommunityYpForm.vue). Nothing is imported here, so that the
// tests run it as it is.

export type Span = [string, string]

// a time box has no 24:00: midnight, unless it opens at midnight too
export const shownSpan = (s: Span): Span => [s[0], s[1] === '24:00' && s[0] !== '00:00' ? '00:00' : s[1]]

const mins = (x: string) => Number(x.slice(0, 2)) * 60 + Number(x.slice(3, 5))
const clock = (n: number) => `${String(Math.floor(n / 60) % 24).padStart(2, '0')}:${String(n % 60).padStart(2, '0')}`

// nextSpan is what "加时间段" adds to a day: the evening, or, where the day
// has that already, two hours from half an hour after it last closes; empty
// when the day has no room for it (review 1184f67 F26a-13: 18:00–21:00 twice)
export function nextSpan(d: Span[]): Span {
  const l = d.filter(s => s[0] && s[1]).map(s => { const a = mins(s[0]), b = mins(s[1]); return [a, b <= a ? b + 1440 : b] })
  if (!l.some(([a, b]) => a < 21 * 60 && b > 18 * 60)) return ['18:00', '21:00']
  const from = Math.max(...l.map(s => s[1])) + 30
  return from + 120 <= 1440 ? [clock(from), clock(from + 120)] : ['', '']
}
