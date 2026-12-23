// Browser storage that may be off (a private window, storage blocked by the
// browser) or full: a write that fails is skipped and a read that fails is
// nothing, and the page goes on without what it would have kept (review
// 5b80f72 F01-6, F02-26). Even naming localStorage can throw there.
type Kind = 'local' | 'session'

function store(kind: Kind): Storage | null {
  try { return kind === 'local' ? globalThis.localStorage : globalThis.sessionStorage } catch { return null }
}

export function keepGet(k: string, kind: Kind = 'local'): string | null {
  try { return store(kind)?.getItem(k) ?? null } catch { return null }
}

export function keepSet(k: string, v: string, kind: Kind = 'local') {
  try { store(kind)?.setItem(k, v) } catch { /* not kept */ }
}

export function keepDrop(k: string, kind: Kind = 'local') {
  try { store(kind)?.removeItem(k) } catch { /* nothing kept */ }
}

// keepJSON reads a kept value as JSON: anything unreadable is fallback. So is
// a kept null, and something that is not a list where the fallback is one (or
// not an object where it is one): the caller goes on to .length or a field of
// it (review 21f1e0c F12-14). A caller that takes anything passes null or a
// plain value as the fallback and looks at what it got.
export function keepJSON<T>(k: string, fallback: T, kind: Kind = 'local'): T {
  try {
    const v = keepGet(k, kind)
    if (v === null) return fallback
    const got = JSON.parse(v) as unknown
    if (fallback === null || fallback === undefined) return got as T
    if (got === null) return fallback
    if (Array.isArray(fallback)) return Array.isArray(got) ? got as T : fallback
    if (typeof fallback === 'object') return typeof got === 'object' && !Array.isArray(got) ? got as T : fallback
    return got as T
  } catch { return fallback }
}

// keeper is a Storage-like object that never throws, for stableKey().
export const keeper = (kind: Kind = 'local') => ({
  getItem: (k: string) => keepGet(k, kind),
  setItem: (k: string, v: string) => keepSet(k, v, kind),
  removeItem: (k: string) => keepDrop(k, kind),
})
