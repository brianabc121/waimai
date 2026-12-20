// A member number with a brand's code in front, as customers see it on a
// staff order (HCD000002, the next that day HCD000002-2; docs/MULTI_BRAND_DESIGN.md §6):
// the brand and the member number. Spaces and letter case do not matter; the
// longest code that fits wins, so HCD2 is not read as HC + D2. A code of
// digits only is left out: a phone number could start with it.
export interface CodedBrand { id: number; code: string }

export function brandMemberNo(query: string, brands: CodedBrand[]): { brand: number; no: number } | null {
  const s = query.replace(/\s+/g, '').toUpperCase()
  const coded = brands.filter(b => /[A-Za-z]/.test(b.code)).sort((a, b) => b.code.length - a.code.length)
  for (const b of coded) {
    const code = b.code.toUpperCase()
    if (!s.startsWith(code)) continue
    const m = /^(\d{1,8})(?:-\d{1,3})?$/.exec(s.slice(code.length))
    const no = m ? Number(m[1]) : 0
    if (no > 0) return { brand: b.id, no }
  }
  return null
}
