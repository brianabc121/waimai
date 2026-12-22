// The server's clock, as far as this device can tell. Every answer of the
// API says what time the server had (its Date header); the difference to
// this device's clock is kept, and serverNow() is this device's time put
// right by it. For what is counted against a time the server wrote ("again
// in 10 minutes", "waits until 12:40"): with a phone 12 minutes fast the
// wait was over before it began, and with one 12 minutes slow it lasted 22
// (review 21f1e0c F01-13). No Vue and no imports here, so
// tests/serverclock.test.mjs runs it as it is.

// a difference within this is the header's whole second and the answer's way
// here, not a clock that is wrong: left alone
const NEAR = 5000
let off = 0

// heard takes an answer's Date header, read at `now` on this device. An
// answer kept somewhere on the way (it has an Age) says an old time: passed over.
export function heard(date: string | null | undefined, age?: string | null, now = Date.now()) {
  if (!date || age) return
  const at = Date.parse(date)
  if (Number.isNaN(at)) return
  // the header is cut to the second: the middle of that second
  const d = at + 500 - now
  off = Math.abs(d) < NEAR ? 0 : d
}
// serverNow is `now` on this device as the server's clock has it
export const serverNow = (now = Date.now()) => now + off
// clockOff is how far this device's clock is from the server's (0: near enough)
export const clockOff = () => off
