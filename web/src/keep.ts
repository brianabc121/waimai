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

// keepJSON reads a kept value as JSON: anything unreadable is fallback.
export function keepJSON<T>(k: string, fallback: T, kind: Kind = 'local'): T {
  try { const v = keepGet(k, kind); return v === null ? fallback : JSON.parse(v) as T } catch { return fallback }
}

// keeper is a Storage-like object that never throws, for stableKey().
export const keeper = (kind: Kind = 'local') => ({
  getItem: (k: string) => keepGet(k, kind),
  setItem: (k: string, v: string) => keepSet(k, v, kind),
  removeItem: (k: string) => keepDrop(k, kind),
})
