// The messages a page is sending to groups, one line per group. No Vue, no
// DOM (tests/groupline.test.mjs).
//
// In one group they go one after the other, in the order written: a caption
// after its pictures, the words after the cards. A group that asks for a
// pause between two messages of one person (slow mode) is waited for, by
// the message's own group and for as long as it asks, whichever group the
// page shows meanwhile. And what was written goes out also when the page
// turned to another group or was left: with one line for the page, a group
// left while its first picture was still going up lost the other four
// without a word, and a message waiting for its turn in a slow group went
// out at once, to be refused, when another group was opened (review
// 21f1e0c F10b-1, F10b-15).

export interface GroupLines {
  // hold: group g takes my next message only secs from now (0: at once)
  hold(g: number, secs: number): void
  // waitOf: how many ms group g still asks me to wait
  waitOf(g: number): number
  // post: send runs after what was posted before it for g, and after g's pause
  post(g: number, send: () => Promise<unknown>): void
}

export function groupLines(clock: { now: () => number; sleep: (ms: number) => Promise<unknown> }): GroupLines {
  const lines = new Map<number, Promise<unknown>>()
  const until = new Map<number, number>()
  const waitOf = (g: number) => Math.max(0, (until.get(g) ?? 0) - clock.now())
  return {
    hold(g, secs) { if (secs > 0) until.set(g, clock.now() + secs * 1000); else until.delete(g) },
    waitOf,
    post(g, send) {
      const before = lines.get(g) ?? Promise.resolve()
      const mine = before.then(async () => {
        for (let left = waitOf(g); left > 0; left = waitOf(g)) await clock.sleep(Math.min(left, 300))
        await send()
      }).catch(() => null)
      lines.set(g, mine)
      // the last of a line takes the line away with it
      void mine.then(() => { if (lines.get(g) === mine) lines.delete(g) })
    },
  }
}
