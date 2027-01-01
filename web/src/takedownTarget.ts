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
  // the number ends there, and is a post's: a code that begins with digits and
  // a pick-up point's link (/go/p/…) are not (review 1184f67 F33-11)
  const link = kind === 'post' ? [...v.matchAll(/(\/go)?\/p\/(\d+)(?=[/?#\s]|$)/g)].find(m => !m[1]) : undefined
  const id = Number(link?.[2] ?? v.match(/^[#＃]?\s*(\d+)$/)?.[1] ?? 0)
  return id > 0 && Number.isSafeInteger(id) ? { id } : null
}
