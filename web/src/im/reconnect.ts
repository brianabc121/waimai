// When a chat sign-in that failed is tried again by itself. No Vue, no DOM
// (tests/reconnect.test.mjs).

// turnedDown: the server answered the sign-in and said no (READ_ONLY for the
// platform looking into a store, a blocked account, no right to messages):
// asking again gets the same answer. No answer, a 5xx, a wait that ran out
// (408) and "too many, later" (429) are worth another try.
export function turnedDown(status: number): boolean {
  return status >= 400 && status < 500 && status !== 408 && status !== 429
}

// nextWait: how long until the next try, in ms: 5 s, then twice as long each
// time up to a minute; 0 = not by itself (the sign-in was turned down: a
// pane left open asked for one every minute for as long as it stayed open;
// review 21f1e0c F10a-5).
export function nextWait(last: number, refused: boolean): number {
  if (refused) return 0
  return Math.min(last ? last * 2 : 5000, 60000)
}
