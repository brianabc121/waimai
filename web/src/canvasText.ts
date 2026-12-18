// Text on a canvas (the news share picture, the order picture of the order
// desk): a canvas does not wrap, so lines are broken here.

// punctuation that does not begin a line: it hangs at the end of the one before
const NO_START = '，。、；：！？）」』”’》,.;:!?)%'

// lines breaks text to the width, a character at a time (Chinese has no
// spaces), at most max lines, the last one cut with "…"
export function lines(measure: (s: string) => number, text: string, width: number, max: number): string[] {
  const out: string[] = []
  let line = ''
  const chars = [...text.replace(/\s+/g, ' ').trim()]
  for (let i = 0; i < chars.length; i++) {
    const next = line + chars[i]
    if (measure(next) <= width || line && NO_START.includes(chars[i])) { line = next; continue }
    if (out.length === max - 1) {
      let cut = line
      while (cut && measure(cut + '…') > width) cut = cut.slice(0, -1)
      out.push(cut + '…')
      return out
    }
    out.push(line)
    line = chars[i] === ' ' ? '' : chars[i]
  }
  if (line) out.push(line)
  return out
}
