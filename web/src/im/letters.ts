// The letter a name stands under in 联系人 (docs/CONTACTS_DESIGN.md LX6): a
// Chinese name by its pinyin, which the browser's own sorting knows, so no
// table of characters comes down; a Latin one by its letter without the
// accent; any other script by its first letter; "#" for the rest. Apart from
// people.ts so that it is tested by itself (tests/letters.test.mjs).

// the first character of each letter in the order of pinyin; no syllable begins with I, U or V
const FIRST = [...'阿八嚓哒妸发旮哈讥咔垃妈拏噢妑七呥扨它穵夕丫帀']
const LETTERS = 'ABCDEFGHJKLMNOPQRSTWXYZ'
const HAN = /^\p{Script=Han}/u
let han: Intl.Collator | null | undefined
function pinyin(): Intl.Collator | null {
  if (han === undefined) {
    const c = new Intl.Collator('zh-Hans-CN-u-co-pinyin')
    han = c.resolvedOptions().locale.startsWith('zh') ? c : null // a browser without Chinese: "#"
  }
  return han
}

export function letterOf(name: string): string {
  const c = [...name.trim()][0] ?? ''
  if (HAN.test(c)) {
    const by = pinyin()
    let at = -1
    if (by) while (at + 1 < FIRST.length && by.compare(FIRST[at + 1], c) <= 0) at++
    return at < 0 ? '#' : LETTERS[at]
  }
  const plain = c.normalize('NFKD').toUpperCase()[0] ?? ''
  if (/[A-Z]/.test(plain)) return plain
  return /\p{L}/u.test(c) ? c.toUpperCase() : '#'
}

export interface LetterGroup<T> { letter: string; list: T[] }
// byLetter puts a list under its letters: A to Z, then the other scripts'
// letters, "#" last; under each, in the order of the reader's language
export function byLetter<T>(list: T[], name: (x: T) => string, lang: string): LetterGroup<T>[] {
  const by = new Map<string, T[]>()
  for (const x of list) {
    const l = letterOf(name(x))
    by.set(l, [...(by.get(l) ?? []), x])
  }
  const order = new Intl.Collator(lang), rank = (l: string) => l === '#' ? 2 : /[A-Z]/.test(l) ? 0 : 1
  return [...by].map(([letter, l]) => ({ letter, list: l.sort((a, b) => order.compare(name(a), name(b))) }))
    .sort((a, b) => rank(a.letter) - rank(b.letter) || order.compare(a.letter, b.letter))
}
