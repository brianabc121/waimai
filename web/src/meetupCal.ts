// Adding a meetup to one's calendar (docs/MEETUP_DESIGN.md HZ24): an .ics
// file, which Apple's, Outlook's and most calendars open, and Google
// Calendar's own link. The file's UID stays with the meetup and its
// SEQUENCE counts the moves of its time and place, so adding it again after
// a move updates the one already there. Kept apart from the pages so that
// it can be tested alone (tests/meetupcal.test.mjs).

export interface CalMeetup {
  id: number; code: string; title: string; starts_at: string; ends_at: string
  // where, as the one looking may see it; moves: how many times it moved
  place?: string; moves?: number; cancelled?: boolean
}

// stamp: "20261226T070000Z"
export const stamp = (iso: string) => new Date(iso).toISOString().replace(/[-:]/g, '').replace(/\.\d{3}/, '')

// esc writes a text value of the file (RFC 5545 §3.3.11).
export const esc = (s: string) => s.replace(/\\/g, '\\\\').replace(/;/g, '\\;').replace(/,/g, '\\,').replace(/\r?\n/g, '\\n')

// fold breaks a line longer than 75 bytes into lines starting with a space,
// never inside a character (§3.1).
export function fold(line: string): string {
  const enc = new TextEncoder()
  const out: string[] = []
  let cur = '', n = 0
  for (const ch of line) {
    const b = enc.encode(ch).length
    const max = out.length ? 74 : 75
    if (n + b > max) { out.push(cur); cur = ''; n = 0 }
    cur += ch; n += b
  }
  out.push(cur)
  return out.join('\r\n ')
}

// icsOf is the file of a meetup; url its page, host the site's name (the
// UID's), now the moment it is made.
export function icsOf(m: CalMeetup, url: string, host: string, now: Date = new Date()): string {
  const lines = [
    'BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//Hippo//Events//ZH', 'CALSCALE:GREGORIAN', 'METHOD:PUBLISH',
    'BEGIN:VEVENT',
    `UID:meetup-${m.id}@${host}`,
    `SEQUENCE:${m.moves ?? 0}`,
    `DTSTAMP:${stamp(now.toISOString())}`,
    `DTSTART:${stamp(m.starts_at)}`,
    `DTEND:${stamp(m.ends_at)}`,
    `SUMMARY:${esc(m.title)}`,
  ]
  if (m.place) lines.push(`LOCATION:${esc(m.place)}`)
  lines.push(`DESCRIPTION:${esc(url)}`, `URL:${url}`, `STATUS:${m.cancelled ? 'CANCELLED' : 'CONFIRMED'}`, 'END:VEVENT', 'END:VCALENDAR')
  return lines.map(fold).join('\r\n') + '\r\n'
}

// googleCalUrl opens Google Calendar with the meetup filled in.
export function googleCalUrl(m: CalMeetup, url: string): string {
  const p = new URLSearchParams({ action: 'TEMPLATE', text: m.title, dates: `${stamp(m.starts_at)}/${stamp(m.ends_at)}`, details: url })
  if (m.place) p.set('location', m.place)
  return 'https://calendar.google.com/calendar/render?' + p.toString()
}
