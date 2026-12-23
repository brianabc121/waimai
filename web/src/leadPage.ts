// The page a lead came from, as the site's demo form sends it
// (site/src/pages/[lang]/demo.astro): the path, and the ad the visit came in
// with as ?utm_source=. The server keeps the first 200 characters of it
// (internal/app/leads.go), so the source is cut here, to whole characters
// that fit once written as %XX: a long Chinese source was kept cut in the
// middle of one, and could not be read back (review 21f1e0c X1-8).
// No imports: the unit tests load it by itself, and so does the site.

export const PAGE_MAX = 200

export function pageWithSource(path: string, source: string | null | undefined, max = PAGE_MAX): string {
  if (!source) return path
  const head = path + '?utm_source='
  let out = ''
  for (const ch of [...source].slice(0, 100)) {
    let enc: string
    try { enc = encodeURIComponent(ch) } catch { continue /* half a character, cut before it got here */ }
    if (head.length + out.length + enc.length > max) break
    out += enc
  }
  return out ? head + out : path
}
