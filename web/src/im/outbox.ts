// The messages written without signal (docs/IM_UX_DESIGN.md §8, mockup 09).
// A customer's text in a store's chat or the platform's support waits on
// this device with ⏱, and goes out as soon as the device is back on line:
// one after the other, in the order written. The number each one got on
// this device (the client id) goes with it, so a message sent twice after a
// dropped answer is kept once. One the server refuses (muted, chat closed,
// too many) shows ❗ and why, to send again or delete. Pictures, voice and
// cards are not kept: without signal they fail at once and can be sent
// again by hand. The page cannot send after it is closed (no background
// sending on the web); the next time it opens it goes on.
import { reactive } from 'vue'
import { ApiError } from '../api'
import { sendText, type ChatEx, type ChatMsg, type MsgQuote, type Side } from '../chat'
import { account } from './local'

export interface Waiting {
  cid: string // the client id, the server's key for "the same message"
  conv: string // the conversation, as the drafts name it (store:<thread>, support:0)
  side: Side; peer: string
  text: string; ex: ChatEx
  at: number
  reply?: MsgQuote
  failed?: string // why the server refused it; it is not tried again by itself
  tries?: number // how often the server failed it (5xx) while the device was on line
}

export const outbox = reactive({ items: [] as Waiting[], online: typeof navigator === 'undefined' ? true : navigator.onLine })

const KEY = 'ix.o:'
let loadedFor = ''
function sync() {
  const a = account()
  if (a === loadedFor) return
  loadedFor = a
  let items: Waiting[] = []
  try { if (a) items = JSON.parse(localStorage.getItem(KEY + a) || '[]') } catch { /* nothing kept */ }
  outbox.items.splice(0, outbox.items.length, ...items)
}
function save() {
  const a = account()
  if (!a) return
  try { localStorage.setItem(KEY + a, JSON.stringify(outbox.items)) } catch { /* kept for this visit */ }
}

// newCid is a fresh client id, made on this device for one message
export const newCid = () => 'w' + Date.now().toString(36) + Math.random().toString(36).slice(2, 10)

// keeps says whether this page can keep a customer's messages to send later:
// the account is known
export const keeps = () => !!account()

// offline is a failure that means "no signal", not "refused"
export const offline = (e: unknown) => !navigator.onLine || (e instanceof ApiError && (e.status === 0 || e.status >= 500))

export function waitingIn(conv: string): Waiting[] { sync(); return outbox.items.filter(w => w.conv === conv) }

export function queue(w: Waiting) {
  sync()
  // one already waiting is kept as it is now: sent again by hand, it is no
  // longer failed after a reload either (review 5b80f72 F10a-11)
  if (!outbox.items.some(x => x.cid === w.cid)) outbox.items.push(w)
  save()
}
export function drop(cid: string) {
  const i = outbox.items.findIndex(w => w.cid === cid)
  if (i >= 0) { outbox.items.splice(i, 1); save() }
}

// a page that shows the conversation hears how each one went
type Heard = (w: Waiting, sent: ChatMsg | null, error: string) => void
const ears = new Set<Heard>()
export function onOutbox(f: Heard): () => void { ears.add(f); return () => ears.delete(f) }

let running = false, again = false, later = 0
// serverTries: how often the server may fail one message before it stops the others no more
const serverTries = 3
// retryLater sends what waits again in a while: the server did not answer
// although the device is on line, so no "online" will come (review 58fcf7d M24)
export function retryLater() { clearTimeout(later); later = window.setTimeout(() => void flush(), 30000) }
// flush sends what waits, in order; it stops at the first sign of no signal
export async function flush() {
  sync()
  if (running) { again = true; return }
  if (!navigator.onLine || !keeps()) return
  running = true
  try {
    for (const w of [...outbox.items]) {
      if (w.failed || !outbox.items.includes(w)) continue
      try {
        const m = await sendText(w.side, w.peer, w.text, w.ex)
        drop(w.cid)
        for (const f of ears) f(w, m, '')
      } catch (e) {
        // no signal: all wait. The server failing this one again and again
        // while the device is on line: it shows ❗ to send by hand, and the
        // ones after it go on (review 58fcf7d L37)
        const down = !navigator.onLine || !(e instanceof ApiError) || e.status === 0
        if (offline(e) && (down || (w.tries = (w.tries ?? 0) + 1) < serverTries)) { save(); retryLater(); break }
        w.failed = (e as Error).message || 'error'
        save()
        for (const f of ears) f(w, null, w.failed)
      }
    }
  } finally { running = false }
  if (again) { again = false; void flush() }
}

// forgetOutbox empties it: on sign-out, and "clear this device" in the settings
export async function forgetOutbox() {
  try { for (let i = localStorage.length - 1; i >= 0; i--) { const k = localStorage.key(i); if (k?.startsWith(KEY)) localStorage.removeItem(k) } } catch { /* nothing kept */ }
  outbox.items.splice(0)
  loadedFor = ''
}

if (typeof window !== 'undefined') {
  window.addEventListener('online', () => { outbox.online = true; void flush() })
  window.addEventListener('offline', () => { outbox.online = false })
}
