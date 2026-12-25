// The box a message is written in, where what is sent leaves it at once and
// comes back if it did not go. No Vue, no DOM (tests/aftersend.test.mjs).

// backIn: the words that did not go are in the box again, before those typed
// meanwhile. The box used to keep the words until the server answered and
// then took away what they began with: someone who had cleared it and written
// a new message beginning the same lost its beginning (review d70f746
// F10a-10; before it, review 21f1e0c F11a+F11b-6).
export function backIn(now: string, sent: string): string {
  if (!now.trim()) return sent
  return sent + '\n' + now
}
