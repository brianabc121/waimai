// What this device keeps of the customer's chats (docs/IM_UX_DESIGN.md §6.5,
// §8): the words written and not sent (drafts), and the latest messages of
// each conversation, so that a chat opens at once and fills in from the
// server after. Nothing here outlives a sign-out, and a different account
// signing in on this device starts clean.
import { reactive } from 'vue'

// A conversation's key: store:<slug>, support, rider:<token>, group:<id>,
// deal:<id>, job:<id>. The inbox makes the same keys (convKey in inbox.ts).
export type ConvKey = string

const PREFIX = 'ix.d:'
const OUTBOX = 'ix.o:' // the messages waiting for signal (outbox.ts)
// the account last signed in on this device: a page opened without signal
// still knows whose chats it shows (§8); gone at sign-out
const ACCOUNT = 'ix.acct'
let owner = '' // the account the drafts and the cache are of
export const account = () => owner
const ls = (): Storage | null => { try { return window.localStorage } catch { return null } }

// drafts, by conversation; the inbox shows "[Draft] …" from this
export const drafts = reactive<Record<ConvKey, string>>({})

function loadDrafts() {
  for (const k of Object.keys(drafts)) delete drafts[k]
  const s = ls()
  if (!s || !owner) return
  for (let i = 0; i < s.length; i++) {
    const k = s.key(i)
    if (!k?.startsWith(PREFIX + owner + ':')) continue
    const v = s.getItem(k)
    if (v) drafts[k.slice(PREFIX.length + owner.length + 1)] = v
  }
}

export function setDraft(key: ConvKey, text: string) {
  if (!owner || !key) return
  const v = text.trim() ? text.slice(0, 2000) : ''
  if ((drafts[key] ?? '') === v) return
  if (v) drafts[key] = v
  else delete drafts[key]
  try { if (v) ls()?.setItem(PREFIX + owner + ':' + key, v); else ls()?.removeItem(PREFIX + owner + ':' + key) } catch { /* full or private: kept for this visit */ }
}
export const draftOf = (key: ConvKey) => (owner && drafts[key]) || ''

// touched says a conversation was just read or written in; the inbox beside
// it on a wide screen reads its list again (MessagesLayout)
const EV = 'ix-touched'
export function touched() { try { window.dispatchEvent(new Event(EV)) } catch { /* no window */ } }
export function onTouched(f: () => void): () => void {
  window.addEventListener(EV, f)
  return () => window.removeEventListener(EV, f)
}

// ---- the cache of messages (IndexedDB) ----
const DB = 'hippo-im', STORE = 'kv'
let opening: Promise<IDBDatabase | null> | null = null
function db(): Promise<IDBDatabase | null> {
  return opening ??= new Promise(resolve => {
    try {
      const r = indexedDB.open(DB, 1)
      r.onupgradeneeded = () => { r.result.createObjectStore(STORE) }
      r.onsuccess = () => resolve(r.result)
      r.onerror = () => resolve(null)
      r.onblocked = () => resolve(null)
    } catch { resolve(null) }
  })
}
async function tx<T>(mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest | void): Promise<T | undefined> {
  const d = await db()
  if (!d) return undefined
  return new Promise(resolve => {
    try {
      const t = d.transaction(STORE, mode), req = f(t.objectStore(STORE))
      t.oncomplete = () => resolve(req ? req.result as T : undefined)
      t.onerror = t.onabort = () => resolve(undefined)
    } catch { resolve(undefined) }
  })
}

// The most kept of each conversation, and the most conversations (Q19).
export const CACHE_MSGS = 200
export const CACHE_CONVS = 50

interface Kept<T> { at: number; v: T }
// cached reads what was kept of a conversation (or of the inbox, key "inbox").
export async function cached<T>(key: string): Promise<T | null> {
  if (!owner) return null
  const k = await tx<Kept<T>>('readonly', s => s.get(owner + ':' + key))
  return k ? k.v : null
}
let puts = 0
// keep writes it; every few writes the conversations not opened for longest go
export async function keep<T>(key: string, v: T) {
  if (!owner) return
  await tx('readwrite', s => s.put({ at: Date.now(), v } as Kept<T>, owner + ':' + key))
  if (++puts % 10 === 1) void trim()
}
async function trim() {
  const keys = await tx<IDBValidKey[]>('readonly', s => s.getAllKeys())
  const ats = await tx<Kept<unknown>[]>('readonly', s => s.getAll())
  if (!keys || !ats) return
  // the conversations count apart from their headings (info:…) and the
  // lists, which took their places: fewer than 50 were kept (review 58fcf7d L36)
  const all = keys.map((k, i) => ({ k, rest: String(k).slice(owner.length + 1), at: ats[i]?.at ?? 0, mine: String(k).startsWith(owner + ':') }))
  const others = all.filter(x => !x.mine).map(x => x.k)
  const lists = (x: { rest: string }) => x.rest === 'inbox' || x.rest.startsWith('inbox:') || x.rest === 'me'
  const heads = all.filter(x => x.mine && x.rest.startsWith('info:'))
  const convs = all.filter(x => x.mine && !lists(x) && !x.rest.startsWith('info:'))
  const oldest = (xs: typeof all) => xs.sort((a, b) => b.at - a.at).slice(CACHE_CONVS).map(x => x.k)
  const gone = [...oldest(convs), ...oldest(heads), ...others]
  if (gone.length) await tx('readwrite', s => { for (const k of gone) s.delete(k) })
}
// usage says how much this device keeps, for the message settings
export async function usage(): Promise<{ convs: number; bytes: number }> {
  const all = await tx<Kept<unknown>[]>('readonly', s => s.getAll())
  const keys = await tx<IDBValidKey[]>('readonly', s => s.getAllKeys())
  const bytes = (all ?? []).reduce((n, k) => n + JSON.stringify(k).length * 2, 0)
  // the conversations, not the list, the profile or a chat's heading
  const convs = (keys ?? []).filter(k => !/:(inbox(:.*)?|me|info:.*)$/.test(String(k))).length
  return { convs, bytes }
}

// forget clears everything this device keeps of the chats: on sign-out, by hand
export async function forget() {
  const s = ls()
  if (s) for (let i = s.length - 1; i >= 0; i--) { const k = s.key(i); if (k?.startsWith(PREFIX)) s.removeItem(k) }
  if (!owner) try { s?.removeItem(ACCOUNT); for (let i = (s?.length ?? 0) - 1; i >= 0; i--) { const k = s!.key(i); if (k?.startsWith(OUTBOX)) s!.removeItem(k) } } catch { /* nothing kept */ }
  for (const k of Object.keys(drafts)) delete drafts[k]
  await tx('readwrite', st => st.clear())
}

// signedIn names the account on this device; another account's leftovers go
export function signedIn(account: string) {
  if (!account) { owner = ''; void forget(); return }
  if (account === owner) return
  owner = account
  const s = ls()
  if (s) for (let i = s.length - 1; i >= 0; i--) {
    const k = s.key(i)
    if ((k?.startsWith(PREFIX) && !k.startsWith(PREFIX + account + ':')) || (k?.startsWith(OUTBOX) && k !== OUTBOX + account)) s.removeItem(k)
  }
  try { s?.setItem(ACCOUNT, account) } catch { /* only for opening without signal */ }
  loadDrafts()
}

// lastAccount is the account signed in on this device before, for a page
// opened without signal; '' when there is none
export function lastAccount(): string { try { return ls()?.getItem(ACCOUNT) ?? '' } catch { return '' } }
