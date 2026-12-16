// metresText: a distance as people say it. Rounded to 10 m first, then the
// unit: 996 m is "1.0 km", not "1000 m" (review 5b80f72 F11a-22, F11b-28).
export function metresText(m: number): string {
  const r = Math.max(10, Math.round(m / 10) * 10)
  return r < 1000 ? `${r} m` : `${(m / 1000).toFixed(1)} km`
}
