// Manuals without signal (docs/TRAINING_DESIGN.md §8.5): the list and the
// manuals opened are kept on the phone with their pictures (the musts and the
// manuals of the person's goods ahead of time), so that they open in a
// kitchen with no signal; videos are not kept. What is read meanwhile, and
// "我学会了", wait on the phone and are sent once the network is back. All of
// it belongs to the account: another person on the same phone sees none of
// it, and signing out, or an account switched off, throws it away.
import { ApiError, get, post } from '../../api'
import { session } from '../../session'
import { fileUrl, type TRead, type TShelf, type TStep } from '../../training'

const KEEP = 30 // manuals kept a person
const AHEAD = 10 // manuals kept ahead of time
const key = (user: number) => `trn-keep:${user}`
const opsKey = (user: number) => `trn-ops:${user}`
const filesCache = (user: number) => `trn-files:${user}`
interface Kept { shelf?: TShelf; reads: Record<string, TRead>; order: number[] }
export interface TrainingOp { id: number; path: 'progress' | 'done'; body?: unknown; at: string }

const me = () => session.user?.id ?? 0
function load(user: number): Kept {
  try { const k = JSON.parse(localStorage.getItem(key(user)) || 'null'); if (k?.reads) return k } catch { /* nothing kept */ }
  return { reads: {}, order: [] }
}
function save(user: number, k: Kept) {
  try { localStorage.setItem(key(user), JSON.stringify(k)) } catch {
    // the phone's storage is full: keep the list and the newest few
    k.order = k.order.slice(-5)
    k.reads = Object.fromEntries(k.order.map(id => [String(id), k.reads[String(id)]]).filter(x => x[1]))
    try { localStorage.setItem(key(user), JSON.stringify(k)) } catch { /* give up */ }
  }
}

export const keptShelf = (): TShelf | null => load(me()).shelf ?? null
export const keptRead = (id: number): TRead | null => load(me()).reads[String(id)] ?? null

export function keepShelf(s: TShelf) {
  const user = me()
  if (!user) return
  const k = load(user)
  k.shelf = s
  save(user, k)
}

// the pictures a manual shows (not its videos)
function pictures(r: TRead): string[] {
  const out: string[] = []
  const add = (id?: number) => { if (id && r.files[id] && r.files[id].kind !== 'video') out.push(fileUrl(id)) }
  r.steps.forEach((st: TStep) => {
    if (!st.media) return
    if (st.media.kind === 'video') { if (r.files[st.media.file]?.poster) out.push(fileUrl(st.media.file, true)); return }
    add(st.media.file); add(st.media.wrong)
  })
  return out
}

export async function keepRead(r: TRead) {
  const user = me()
  if (!user || r.preview) return
  const k = load(user)
  k.reads[String(r.id)] = r
  k.order = [...k.order.filter(x => x !== r.id), r.id]
  for (const old of k.order.slice(0, Math.max(0, k.order.length - KEEP))) delete k.reads[String(old)]
  k.order = k.order.slice(-KEEP)
  save(user, k)
  await keepPictures(user, pictures(r))
}

// keepPictures keeps pictures on the phone for when there is no signal; the
// service worker answers them from there (public/sw.js).
export async function keepPictures(user: number, urls: string[]) {
  if (!('caches' in window) || !urls.length) return
  try {
    const c = await caches.open(filesCache(user))
    for (const u of urls) {
      if (await c.match(u)) continue
      // the bytes, or the object store's (no CORS there): kept as they come
      const res = await fetch(u, { credentials: 'include', mode: 'no-cors' })
      if (res.ok || res.type === 'opaque') await c.put(u, res)
    }
  } catch { /* storage full or off: they open online */ }
}

// keepAhead keeps the musts not learned yet and the manuals on the person's
// goods, so that they are there before the first time without signal.
export async function keepAhead(s: TShelf, lang: string) {
  const want = s.manuals.filter(m => (m.must && !m.progress?.done) || m.goods?.length).slice(0, AHEAD)
  const k = load(me())
  for (const m of want) {
    const kept = k.reads[String(m.id)]
    if (kept && kept.version === m.version) continue
    try { await keepRead(await get<TRead>(`/work/training/${m.id}?lang=${encodeURIComponent(lang)}`)) } catch { return }
  }
}

// ---- what is read without signal
export const offline = (e: unknown) => !(e instanceof ApiError) || e.status === 0

function ops(user: number): TrainingOp[] {
  try { const v = JSON.parse(localStorage.getItem(opsKey(user)) || '[]'); return Array.isArray(v) ? v : [] } catch { return [] }
}
export function queueOp(op: TrainingOp) {
  const user = me()
  if (!user) return
  const list = ops(user)
  list.push(op)
  try { localStorage.setItem(opsKey(user), JSON.stringify(list.slice(-300))) } catch { /* full */ }
}
let sending = false
// sendOps sends what waited, in order; a step the server refuses is dropped
// ("我学会了" before every step was seen, say), a network failure stops it.
export async function sendOps() {
  const user = me()
  if (!user || sending) return
  sending = true
  try {
    for (;;) {
      const list = ops(user)
      if (!list.length) break
      const op = list[0]
      try { await post(`/work/training/${op.id}/${op.path}`, op.body) } catch (e) { if (offline(e)) break }
      localStorage.setItem(opsKey(user), JSON.stringify(ops(user).slice(1)))
    }
  } finally { sending = false }
}
if (typeof window !== 'undefined') window.addEventListener('online', () => { void sendOps() })

// dropKept throws away what the person kept: signing out, or the server
// saying the account is no longer there.
export async function dropKept(user = me()) {
  if (!user) return
  localStorage.removeItem(key(user)); localStorage.removeItem(opsKey(user))
  // practice (practice.ts)
  for (const k of [`exm-keep:${user}`, `exm-ops:${user}`, `exm-pos:${user}`]) localStorage.removeItem(k)
  if ('caches' in window) await caches.delete(filesCache(user)).catch(() => false)
}
export const gone = (e: unknown) => e instanceof ApiError && (e.status === 401 || e.code === 'ACCOUNT_DISABLED')
