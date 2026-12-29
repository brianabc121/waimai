// What is asked to be taken down, read from what was typed (opsTakedown.ts).
// Nothing is imported here, so that the tests run it as it is.

export type TakedownKind = 'post' | 'comment' | 'account'

// what was typed or pasted, as the platform reads it: a post's address
// (…/p/123) or number, a comment's number, an account's page (…/u/name) or
// name. A comment has no address of its own: a post's pasted for one is not
// read, never taken for a comment of that number (review bea0966 F29-8)
export function takedownTarget(kind: TakedownKind, raw: string): { id?: number; handle?: string } | null {
  const v = raw.trim()
  if (!v) return null
  if (kind === 'account') {
    const m = v.match(/\/u\/([^/?#\s]+)/)
    let h: string
    // half of one, or a bare percent sign, is no name (review bea0966 F29-7)
    try { h = decodeURIComponent(m ? m[1] : v.replace(/^@/, '')) } catch { return null }
    return /^[^\s/?#]{1,60}$/.test(h) ? { handle: h } : null
  }
  const m = (kind === 'post' ? v.match(/\/p\/(\d+)/) : null) ?? v.match(/^[#＃]?\s*(\d+)$/)
  const id = m ? Number(m[1]) : 0
  return id > 0 && Number.isSafeInteger(id) ? { id } : null
}
