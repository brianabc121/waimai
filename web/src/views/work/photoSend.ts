// Sending the door photos kept on a rider's phone (laterPhoto.ts), without
// Vue or the network, so it can be tested on its own.
import { photoKey, photoRefused } from './photoKeys.ts'

interface Keep { getItem(k: string): string | null; setItem(k: string, v: string): void; removeItem(k: string): void }
export interface PhotoWork {
  keep: Keep
  // the account signed in on this page now, 0 for none
  me(): number
  // the delivery's own steps wait on the phone: its photo waits with them
  waits(task: number): boolean
  // send sends one photo (a data URL); it throws what the server said
  send(task: number, url: string): Promise<void>
  // still asks the server whether this phone is signed in as that account
  still(user: number): Promise<boolean>
  // the deliveries whose photo is kept changed
  changed(task: number, kept: boolean): void
}
// sent: the store has it; later: it stays on the phone; refused: the server
// will never take it, and it is gone from the phone; none: nothing was kept
export type Sent = 'sent' | 'later' | 'refused' | 'none'
// lost: neither at the store nor on the phone
export type Bare = Sent | 'lost'

export function photoSender(w: PhotoWork) {
  const going = new Map<number, Promise<Bare>>()
  const drop = (user: number, task: number) => {
    try { w.keep.removeItem(photoKey(user, task)) } catch { /* gone already */ }
    if (w.me() === user) w.changed(task, false)
  }
  const kept = (user: number, task: number) => { try { return w.keep.getItem(photoKey(user, task)) } catch { return null } }

  async function once(user: number, task: number): Promise<Sent> {
    const url = kept(user, task)
    if (!url) { drop(user, task); return 'none' }
    let out: Sent = 'sent'
    try {
      await w.send(task, url)
    } catch (e) {
      if (!photoRefused(e)) return 'later'
      // Refused as somebody else's: another rider signed in on this phone in
      // another tab, and the photo went with their sign-in. It is not theirs
      // to lose (review d70f746 F02-7).
      if (w.me() !== user || !(await w.still(user))) return 'later'
      out = 'refused'
    }
    // unless a newer photo of the delivery was kept meanwhile
    if (kept(user, task) === url) drop(user, task)
    return out
  }
  // in turn: one photo at a time for each delivery
  function inTurn<T extends Bare>(task: number, f: () => Promise<T>): Promise<T> {
    const run: Promise<T> = (going.get(task) ?? Promise.resolve()).then(f)
      .finally(() => { if (going.get(task) === run) going.delete(task) })
    going.set(task, run)
    return run
  }
  const one = (user: number, task: number): Promise<Sent> => inTurn(task, () => once(user, task))

  return {
    // all sends what is kept, in turn. It stops at the first photo the
    // server did not answer for, or when somebody else signed in.
    async all(tasks: number[]): Promise<void> {
      const user = w.me()
      if (!user) return
      for (const task of tasks) {
        if (w.me() !== user) return
        if (w.waits(task)) continue
        if (await one(user, task) === 'later') return
      }
    },
    // put keeps a photo; false when the phone has no room (the one kept
    // before, if any, is still there)
    put(task: number, url: string): boolean {
      const user = w.me()
      if (!user) return false
      try { w.keep.setItem(photoKey(user, task), url) } catch { return false }
      w.changed(task, true)
      return true
    },
    // fresh is a new photo of a delivery: kept on the phone first, in the
    // place of the one kept before, then sent. The one before was deleted
    // first, and the new one was nowhere but in the page while it waited for
    // the others: a page the phone dropped, or a photo the server refused,
    // left neither (review d70f746 F02-3). null: no room to keep it.
    async fresh(task: number, url: string): Promise<Sent | null> {
      const user = w.me()
      const before = user ? kept(user, task) : null
      if (!user || !this.put(task, url)) return null
      if (w.waits(task)) return 'later'
      const out = await one(user, task)
      // the server will not have the new one: the one before is still good
      if (out === 'refused' && before && before !== url && w.me() === user && !kept(user, task)) this.put(task, before)
      return out
    },
    // bare sends a photo the phone has no room to keep, in the delivery's
    // own turn: sent beside it, an older one kept could reach the store after
    // it and take its place (review bea0966 F02+F03+F04-3); once there, that
    // older one is forgotten. While the delivery's steps wait on the phone
    // the server would refuse it (F02+F03+F04-9): it is not sent, and the
    // rider is told to take it again.
    bare(task: number, send: () => Promise<void>): Promise<Bare> {
      const user = w.me()
      return inTurn<Bare>(task, async () => {
        if (w.waits(task)) return 'lost'
        const before = user ? kept(user, task) : null
        try { await send() } catch (e) { return photoRefused(e) ? 'refused' : 'lost' }
        if (user && kept(user, task) === before) drop(user, task)
        return 'sent'
      })
    },
  }
}
