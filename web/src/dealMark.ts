// What a deal conversation's last line is when it is not words. No i18n, no
// DOM (tests/dealmark.test.mjs).
//
// The server writes "[kind]" as the last line for a message that is not
// words (internal/app/deals.go addDealMsg), and "[recalled]" for one taken
// back. The kinds are the ones deal_messages takes (its kind check): event,
// hired, interview, meet, payask (a request to pay an order,
// docs/PAY_FOR_ME_DESIGN.md), phone, phone_ask, photo, rejected, tip, video,
// viewing (a home's visit, docs/HOMES_DESIGN.md FY35); the others
// here are kinds the pages know from the other chats. Anything else in
// brackets ("[OK]") is what someone wrote (review 5b80f72 F11b-15).
const QUIET = ['event', 'interview', 'hired', 'rejected', 'phone', 'phone_ask', 'review', 'system', 'sticker', 'cards', 'tip']

// dealMark: 'photo', 'video', 'meet', 'viewing', 'payask' or 'recalled', which have words of their own;
// 'quiet' for a kind with nothing to say in a list (the line is left empty);
// '' when the text is words. "event" was missing: a job closed, a listing
// sold, and the row read "[event]" (review 21f1e0c F11a+F11b-2).
export function dealMark(text: string): 'photo' | 'video' | 'meet' | 'viewing' | 'payask' | 'recalled' | 'quiet' | '' {
  const m = /^\[(\w+)\]$/.exec(text)
  if (!m) return ''
  if (m[1] === 'photo' || m[1] === 'video' || m[1] === 'meet' || m[1] === 'viewing' || m[1] === 'payask' || m[1] === 'recalled') return m[1]
  return QUIET.includes(m[1]) ? 'quiet' : ''
}
