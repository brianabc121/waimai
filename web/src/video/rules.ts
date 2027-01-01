// What a video on its way does next, apart from the page and the net so that
// it can be tried alone (tests/videorules.test.mjs).
import type { Step } from './sender'

// ---- whose turn it is (docs/CHAT_VIDEO_DESIGN.md §6.3) ----
// One is made at a time, in the order they were picked. Only what goes on by
// itself is waited for: one that needs its file again, or an answer, stood
// before every other for good (review d70f746 F22-2).
const MOVES: Step[] = ['look', 'try', 'wait', 'run']
// ahead: how many the k-th waits for: those before it, and one after it that
// had its turn meanwhile
export const ahead = (steps: Step[], k: number) => steps.filter((s, i) => i < k ? MOVES.includes(s) : i > k && (s === 'run' || s === 'try')).length

// stands: it goes no further by itself for now: paused by hand, or all it may
// make is made and it waits for the Wi-Fi. Nobody waits for that one (review
// bea0966 F20…F13-7: with one kept for the Wi-Fi, every video after it said
// "one before it", for hours). Between two pieces it is not done yet (unmade;
// review 1184f67 F20…-12: the next one began in each such gap).
export const stands = (j: { step: Step; paused: boolean; hold: boolean; unmade: boolean }) =>
  j.step === 'run' && (j.paused || j.hold && !j.unmade)

// ---- what is no use asking again ----
// The day's limits are said with 429 as a server too busy is; asked again
// and again, the page said the net was down (F22-10).
export function noUse(status: number, code: string): boolean {
  if (code === 'VIDEO_DAY' || code === 'UPLOAD_LIMIT') return true
  return status >= 400 && status < 500 && ![408, 429].includes(status) && code !== 'UPLOAD_MISSING'
}

// ---- a worker that says nothing ----
// An iPhone stops it while the browser is away, and may not wake it: silent
// for a while, or for a shorter one since the page is seen again.
export const QUIET = 45000, QUIET_BACK = 15000
export function silent(now: number, heard: number, seen: number): boolean {
  return seen > heard ? now - seen > QUIET_BACK : now - heard > QUIET
}

// ---- the net ----
// kept for the Wi-Fi until there is one: no net at all is not one (F22-5)
export const isWifi = (type?: string) => type === 'wifi' || type === 'ethernet'

// ---- the pieces kept in this browser ----
// The name says how long it is: one half written, the disk full or the page
// closed, is not taken for a piece (F22-22).
export const keptName = (id: number, n: number, size: number) => `${id}-${n}-${size}.mp4`
export function readName(name: string): { id: number; n: number; size: number } | null {
  const m = /^(\d+)-(\d+)-(\d+)\.mp4$/.exec(name)
  return m ? { id: Number(m[1]), n: Number(m[2]), size: Number(m[3]) } : null
}
// what another tab or another visit keeps may still be sent, for as long as
// the server keeps the rest of it (F22-4)
export const KEPT_FOR = 24 * 3600 * 1000

// ---- the screen kept on ----
// One lock at a time, and none that nobody wants by the time it is given:
// asked for twice, one was never let go (F22-17).
export interface Lock { release: () => Promise<void>; addEventListener?: (k: 'release', f: () => void) => void }
export function newAwake(wanted: () => boolean, request: () => Promise<Lock> | undefined) {
  let lock: Lock | null = null, getting = false
  const drop = (l: Lock) => { void l.release().catch(() => {}) }
  return async function awake() {
    if (!wanted()) { if (lock) drop(lock); lock = null; return }
    if (lock || getting) return
    getting = true
    try {
      const l = await request()
      if (!l) return
      if (!wanted()) return drop(l)
      lock = l
      l.addEventListener?.('release', () => { if (lock === l) lock = null })
    } catch { /* low battery, or not to be had */ } finally { getting = false }
  }
}
