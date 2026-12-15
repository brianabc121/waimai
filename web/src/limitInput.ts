// The quick 限量 of the goods list (商品管理, and the platform's): what was
// typed into the prompt. Blank clears the limit; a whole number sets it;
// anything else is not taken. Number("10个") is NaN, and NaN goes over the
// wire as null, which is the very word for "not limited any more": a slip of
// the keyboard took the limit off and the item oversold (review 5b80f72
// F04-5, F07a-2).
export type LimitInput = { ok: true; limit: number | null } | { ok: false }

// the most the server takes
export const LIMIT_MAX = 1_000_000

export function limitInput(typed: string): LimitInput {
  // full-width digits of a Chinese keyboard (１０) are digits
  const v = typed.normalize('NFKC').trim()
  if (v === '') return { ok: true, limit: null }
  if (!/^\d{1,9}$/.test(v)) return { ok: false }
  const n = Number(v)
  return n > LIMIT_MAX ? { ok: false } : { ok: true, limit: n }
}
