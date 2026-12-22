// The bookkeeping of im/seen.ts that needs no page: which pages keep quiet
// after "标为未读", and how far a page told the server it read. Apart from
// the page so that it is tested by itself (tests/seencore.test.mjs).

// one clock for the pages and the marks: each page of a conversation takes
// a number as it opens (or turns to another conversation), each "标为未读"
// one too. A time was used: a page opened in the same millisecond as the
// mark was taken for the one that was left.
let tick = 0
let quietFrom = 0

// born: the number of a page that opens now
export const born = () => ++tick

// leaveUnread: the open conversation was just marked unread and is left.
// What its page saw and has not told yet is not told, now nor as it closes,
// or reading it would take the mark away at once (docs/READ_RECEIPT_DESIGN.md
// §6.3). The page keeps quiet until it is closed, however long the marking
// takes (it kept quiet for 1.5 seconds: on a slow network the mark came
// back later than that and was undone by the page's last report; review
// 21f1e0c F10a-4). Pages opened after it (the same conversation opened
// again) report as usual. The answer takes the quiet back: the marking
// failed and the conversation stays open.
export function leaveUnread(): () => void {
  const at = quietFrom = ++tick
  return () => { if (quietFrom === at) quietFrom = 0 }
}
export const quiet = (page: number) => page < quietFrom

// told: how far a page told the server. claim(n) takes n as told and
// answers how to take that back if the telling fails, or null when n is not
// beyond what was told already. A report lost to the network is then made
// again (it never was: the number stayed as told; review 21f1e0c F10a-7).
export function told() {
  let reported = 0
  return {
    reset() { reported = 0 },
    claim(n: number): (() => void) | null {
      if (n <= reported) return null
      const was = reported
      reported = n
      return () => { if (reported === n) reported = was }
    },
  }
}
