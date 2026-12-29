// What a member is sending to their groups, or could not send, kept for the
// app and not for the page that shows a group: on a wide screen turning to
// another group closes the page and opens a new one, and what was still
// going, and failed after that, was gone without a word (review d70f746
// F10b-1). By group, and by the account that wrote it. The page that shows
// the group now is told how each one went; with none, a message that failed
// waits here, to be seen and sent again when its group is opened.
import { reactive } from 'vue'
import type { GroupMsg } from '../groups'
import { groupLines } from './groupLine.ts'

// Pending: g the group it was written in, who the account, gated one the
// community's first words stopped.
export interface Pending { m: GroupMsg; g: number; who: string; state: 'sending' | 'failed'; again: () => Promise<GroupMsg>; gated?: boolean }
// the page that shows group g: a message went (slow: the pause the group
// asks after it), or did not
export interface OutPage { g: number; sent: (m: GroupMsg, slow: number) => void; failed: (p: Pending, e: unknown) => void }

const codeOf = (e: unknown) => (e as { code?: string } | null)?.code ?? ''
// waitIn: the seconds a refusal says are still to wait
export const waitIn = (e: unknown) => codeOf(e) === 'TOO_SOON' ? Number((e as { details?: { wait_secs?: number } }).details?.wait_secs ?? 1) : 0

export function groupOut(o: { now: () => number; sleep: (ms: number) => Promise<unknown>; account: () => string; touched: () => void }) {
  const list = reactive<Pending[]>([])
  const lines = groupLines(o)
  const slowOf = new Map<number, number>() // a group's pause between two messages of mine, as it last said
  const sentAt = new Map<number, number>()
  let page: OutPage | null = null

  const drop = (p: Pending) => { const i = list.findIndex(x => x.m.client_id === p.m.client_id); if (i >= 0) list.splice(i, 1) }
  // went: one of mine is in group g; its pause starts, on screen or not
  function went(g: number): number {
    const slow = slowOf.get(g) ?? 0
    sentAt.set(g, o.now())
    if (slow > 0) lines.hold(g, slow)
    return slow
  }
  async function deliver(p: Pending) {
    p.state = 'sending'
    try {
      const m = await p.again()
      const slow = went(p.g)
      drop(p); o.touched()
      if (page?.g === p.g) page.sent(m, slow)
    } catch (e) {
      p.state = 'failed'
      const secs = waitIn(e)
      if (secs > 0) lines.hold(p.g, secs)
      if (page?.g === p.g) page.failed(p, e)
    }
  }
  // post: the messages go one after the other, in the order written: a
  // caption after its pictures, the words after the cards; in a slow group
  // each waits for the time the group asks between two (review 5b80f72
  // F10b-4, F10b-9). What another account wrote is not sent as this one's.
  function post(p: Pending) {
    p.state = 'sending'
    lines.post(p.g, async () => {
      if (!list.includes(p)) return
      if (p.who !== o.account()) { drop(p); return }
      await deliver(p)
    })
  }
  return {
    list, lines, post,
    // show: this page shows a group now; leave: it does not any more. What
    // another account wrote in this tab before is not kept
    show(p: OutPage) {
      page = p
      const who = o.account()
      for (let i = list.length - 1; i >= 0; i--) if (list[i].who !== who) list.splice(i, 1)
    },
    leave(p: OutPage) { if (page === p) page = null },
    // write: a new message of mine, sent in its turn
    write(m: GroupMsg, g: number, again: () => Promise<GroupMsg>) {
      list.push({ m, g, who: o.account(), state: 'sending', again })
      post(list[list.length - 1])
    },
    here: (g: number) => list.filter(p => p.g === g && p.who === o.account()),
    drop: (clientID: string) => { const p = list.find(x => x.m.client_id === clientID); if (p) drop(p) },
    slow(g: number, secs: number) { slowOf.set(g, secs) },
    // inTurn: a message with a form of its own (a poll, a group order) goes
    // in the group's turn too, and the next one waits for its pause (review
    // d70f746 F10b-8). It says how it went to its form.
    // Written by another account by the time its turn comes, it does not go
    // as this one's, as in post() (review bea0966 F06…F11a-4).
    inTurn<T>(g: number, send: () => Promise<T>): Promise<{ r: T; slow: number }> {
      const who = o.account()
      return new Promise((done, not) => lines.post(g, async () => {
        if (who !== o.account()) { not(new Error('another account')); return }
        try { const r = await send(); done({ r, slow: went(g) }) } catch (e) {
          const secs = waitIn(e)
          if (secs > 0) lines.hold(g, secs)
          not(e as Error)
        }
      }))
    },
    // since: one of mine went to g after this time: what a read that began
    // before it says of the wait is old (review d70f746 F10b-14)
    since: (g: number, at: number) => (sentAt.get(g) ?? -1) >= at,
  }
}
