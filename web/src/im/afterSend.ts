// What stays in the box once a message was sent, where the box is kept until
// the server answers. No Vue, no DOM (tests/aftersend.test.mjs).

// leftAfter: the words typed after the ones sent, while they went. The box
// as it was when sent: empty. The same words with more after them: the more
// stays (the sent words stayed in front of them, to be sent a second time:
// review 21f1e0c F11a+F11b-6). Anything else, the words rewritten meanwhile:
// left as the person has them.
export function leftAfter(now: string, sent: string): string {
  if (now === sent) return ''
  if (sent && now.startsWith(sent)) return now.slice(sent.length).replace(/^\s+/, '')
  return now
}
