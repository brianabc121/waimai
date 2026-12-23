// Text on a canvas (the news share picture, the order picture of the order
// desk): a canvas does not wrap, so lines are broken here.

// punctuation that does not begin a line: it hangs at the end of the one before
const NO_START = '，。、；：！？）」』”’》,.;:!?)%'

// the letters of a word written with spaces between words (Latin, Cyrillic,
// Greek), digits and what joins them: such a word goes down to the next line
// whole (review 21f1e0c F12-12). Chinese, Thai, Burmese and Khmer have no
// spaces and break anywhere.
const WORDY = /[\p{Script=Latin}\p{Script=Cyrillic}\p{Script=Greek}\p{N}\p{M}'’-]/u

// lines breaks text to the width, a character at a time (Chinese has no
// spaces) and a word of letters at the space before it, at most max lines,
// the last one cut with "…". Lines are kept as whole characters, so the cut
// never leaves half an emoji (review 21f1e0c F12-13).
export function lines(measure: (s: string) => number, text: string, width: number, max: number): string[] {
  const out: string[] = []
  let line: string[] = []
  const chars = [...text.replace(/\s+/g, ' ').trim()]
  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i]
    if (measure(line.join('') + ch) <= width || line.length && NO_START.includes(ch)) { line.push(ch); continue }
    if (out.length === max - 1) {
      const cut = [...line]
      while (cut.length && measure(cut.join('') + '…') > width) cut.pop()
      out.push(cut.join('') + '…')
      return out
    }
    // in the middle of a word: what is written of it goes down with the rest,
    // when the line has a space before it and the word fits a line of its own
    let word: string[] = []
    const sp = line.lastIndexOf(' ')
    if (WORDY.test(ch) && sp > 0 && sp < line.length - 1 && line.slice(sp + 1).every(c => WORDY.test(c))
      && measure(line.slice(sp + 1).join('') + ch) <= width) {
      word = line.slice(sp + 1)
      line = line.slice(0, sp)
    }
    out.push(line.join(''))
    line = ch === ' ' ? [] : [...word, ch]
  }
  if (line.length) out.push(line.join(''))
  return out
}
