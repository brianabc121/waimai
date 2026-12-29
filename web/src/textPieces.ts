// textPieces cuts a message's words at the web addresses in them, so a group
// customers made can show an address as a link (docs/USER_GROUP_DESIGN.md
// §7.3: such a group lets links through; one tapped asks before leaving the
// site, and no preview is fetched). Only http and https, and the marks that
// end a sentence are not part of the address. Neither are the letters of a
// language written without spaces: they are the words that go on after it
// ("看https://a.co/b快来"), and a browser copies an address that has some
// with %-codes (review bea0966 F11b…-6).
const WORDS = '\u0e00-\u0eff\u1000-\u109f\u1780-\u17ff\u3000-\u30ff\u3400-\u9fff\ua9e0-\ua9ff\uaa60-\uaa7f\uac00-\ud7af\uf900-\ufaff\uff00-\uffef'
const ADDRESS = new RegExp(`https?://[^\\s<>"'\`${WORDS}]+`, 'gi')
export function textPieces(text: string): { t: string; url?: string }[] {
  const out: { t: string; url?: string }[] = []
  let at = 0
  for (const m of text.matchAll(ADDRESS)) {
    const url = whole(m[0])
    try { if (!new URL(url).hostname.includes('.')) continue } catch { continue }
    const i = m.index ?? 0
    if (i > at) out.push({ t: text.slice(at, i) })
    out.push({ t: url, url })
    at = i + url.length
  }
  if (at < text.length || !out.length) out.push({ t: text.slice(at) })
  return out
}

// whole takes the marks after an address off it. A closing bracket is one of
// them only while the address did not open it itself: "(see https://a.co/b)"
// ends before the bracket, "https://en.wikipedia.org/wiki/Mango_(fruit)" with
// it (review d70f746 F21-14: the link opened another page).
const OPENS: Record<string, string> = { ')': '(', ']': '[', '}': '{' }
function whole(url: string): string {
  for (;;) {
    const last = url.slice(-1), open = OPENS[last]
    const off = open ? url.split(last).length > url.split(open).length : '.,!?;:'.includes(last) && last !== ''
    if (!off) return url
    url = url.slice(0, -1)
  }
}
