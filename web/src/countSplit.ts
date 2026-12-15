// A count written as "2 箱(12瓶) 3 瓶" read back into a number per unit
// (F05a-14): each number is followed by the longest known unit name the text
// goes on with, so names with digits, spaces or dots (件(24罐)、500ml瓶、
// big box) read too. null when the text does not read that way or names a
// unit twice. Pure, so web/tests can load it.
export function readCount(typed: string, units: { id: number; name: string }[]): Record<number, string> | null {
  const names = units.filter(u => u.name.trim() !== '').sort((a, b) => b.name.length - a.name.length)
  const out: Record<number, string> = {}
  let s = typed.trim()
  if (!s) return null
  while (s) {
    const m = /^(\d+(?:\.\d+)?)\s*/.exec(s)
    if (!m) return null
    s = s.slice(m[0].length)
    const u = names.find(x => s.startsWith(x.name) && (s.length === x.name.length || /^\s/.test(s.slice(x.name.length))))
    if (!u || out[u.id] != null) return null
    out[u.id] = m[1]
    s = s.slice(u.name.length).trimStart()
  }
  return out
}
