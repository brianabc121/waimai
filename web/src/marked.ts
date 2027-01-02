// A text in pieces, the ones that are what was searched for marked: for the
// lists that show what a search found (到店服务, the plaza's cities). low is how
// the two are compared.
export function marked(text: string, q: string, low = (s: string) => s.toLowerCase()): { text: string; on: boolean }[] {
  const l = low(text), w = low(q.trim())
  // some letters change length in lower case: then the places do not match
  if (!w || l.length !== text.length) return [{ text, on: false }]
  const out: { text: string; on: boolean }[] = []
  let at = 0
  for (let i = l.indexOf(w); i >= 0; i = l.indexOf(w, at)) {
    if (i > at) out.push({ text: text.slice(at, i), on: false })
    out.push({ text: text.slice(i, i + w.length), on: true })
    at = i + w.length
  }
  if (at < text.length) out.push({ text: text.slice(at), on: false })
  return out
}
