// storeDay is the day (2026-12-15) of a moment on a store's clock; without
// one (or one this browser does not know), this computer's. A pure module:
// web/tests/storeday.test.mjs runs it as it is.
export function storeDay(iso: string, tz?: string): string {
  // a day already (2026-12-15) is that day anywhere
  if (/^\d{4}-\d{2}-\d{2}$/.test(iso)) return iso
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return iso.slice(0, 10)
  const opts: Intl.DateTimeFormatOptions = { year: 'numeric', month: '2-digit', day: '2-digit' }
  try {
    return new Intl.DateTimeFormat('en-CA', { ...opts, timeZone: tz || undefined }).format(at)
  } catch {
    return new Intl.DateTimeFormat('en-CA', opts).format(at)
  }
}
