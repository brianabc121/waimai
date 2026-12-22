// The owner's blocks of the page and the owner's words in them
// (docs/STORE_THEME_API.md §4.6), worked out from the theme the shell has.
// No Vue here, so tests/themeblocks.test.mjs runs it as it is.
import type { PageSection } from './types'

interface Look {
  settings?: Record<string, unknown>
  sections?: { id?: string; type: string; off?: boolean; settings?: Record<string, unknown> }[]
  texts_tr?: Record<string, string>
}

// bestTier is the tier of a top-up offer a store's page names ("充 ₱500 送
// ₱100"): of those still open to this customer that give money, the one
// that gives the most for what is paid. None gives money (coupons only, or
// the ones that did are used up): null, and the page names the offer
// instead; it said "充 ₱500 送 ₱0" (review 21f1e0c F15-22).
export function bestTier<T extends { pay: number; bonus: number; closed?: string }>(tiers: T[] | null | undefined): T | null {
  return [...(tiers ?? [])].filter(x => !x.closed && x.bonus > 0).sort((a, b) => b.bonus * a.pay - a.bonus * b.pay)[0] ?? null
}

// withWords is a page's or a block's settings with the owner's words in the
// customer's language (texts_tr, by "<setting>" or "<block>.<setting>") in
// place of the words as written; original: the customer asked for those.
export function withWords(values: Record<string, unknown> | undefined, tr: Record<string, string> | undefined, prefix: string, original: boolean): Record<string, unknown> {
  const out = { ...(values ?? {}) }
  if (original || !tr) return out
  for (const k of Object.keys(out)) {
    const w = tr[prefix + k]
    if (w) out[k] = w
  }
  return out
}

// sectionsOf is the blocks that are on, in the owner's order
export function sectionsOf(look: Look | null | undefined, original: boolean): PageSection[] {
  return (look?.sections ?? []).filter(s => !s.off).map(s => {
    const id = s.id || s.type
    return { id, type: s.type, settings: withWords(s.settings, look?.texts_tr, id + '.', original) }
  })
}

// idList reads an items setting: the goods' numbers, in the owner's order
export function idList(v: unknown): number[] {
  return Array.isArray(v) ? v.map(Number).filter(n => Number.isInteger(n) && n > 0) : []
}
