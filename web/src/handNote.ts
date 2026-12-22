// The words written by hand on a line at the dine-in desk
// (docs/DINE_IN_ORDER_DESIGN.md §14): one box, always open, its parts between
// commas. 常写的 (what staff wrote most on the item) put a part in or take it
// out; the words being typed after the last comma can find one of the
// store's tags, and Enter picks it. Pure, for web/tests/handnote.test.mjs.

// the marks between parts: the same as the server's when it remembers a note's phrases (memPhraseSep in
// internal/app/notememory.go), so a note written "少辣；不要葱" shows both of its remembered phrases as picked
// (review R11 F02-12)
const SEP = /[，,；;。\n\r]/
const lastSep = (s: string) => Math.max(...['，', ',', '；', ';', '。', '\n', '\r'].map(c => s.lastIndexOf(c)))

// noteParts are the parts between commas, trimmed, the empty ones left out.
export const noteParts = (s: string): string[] => s.split(SEP).map(x => x.trim()).filter(Boolean)

// toggleUsual puts a part in, after the others, or takes it out. A part that
// does not fit in max characters is not put in: words are never cut.
export function toggleUsual(text: string, part: string, max: number, sep = '，'): string {
  const p = noteParts(text)
  if (p.includes(part)) return p.filter(x => x !== part).join(sep)
  const out = [...p, part].join(sep)
  return [...out].length > max ? text : out
}

// typingPart is what is being typed now: the words after the last comma.
export const typingPart = (text: string): string => text.slice(lastSep(text) + 1).trim()

// dropTyping is the text without them, once Enter made them a tag.
export function dropTyping(text: string): string {
  const i = lastSep(text)
  return i >= 0 ? text.slice(0, i).trim() : ''
}

// sentNote is the note as it goes with the line: no spaces or commas at its ends.
export const sentNote = (text: string): string => text.replace(/^[\s，,；;]+|[\s，,；;]+$/g, '')

// usualShown are the usual words that are not one of the store's own tags
// already (those are chips of their own).
export function usualShown<U extends { text: string }>(usual: U[] | undefined, tagNames: string[]): U[] {
  const names = new Set(tagNames.map(n => n.trim()))
  return (usual ?? []).filter(u => !names.has(u.text))
}

// findTag is the first tag whose name holds the typed words, case aside.
export function findTag<T>(tags: T[], name: (x: T) => string, typed: string): T | null {
  const q = typed.trim().toLowerCase()
  return q ? tags.find(x => name(x).toLowerCase().includes(q)) ?? null : null
}
