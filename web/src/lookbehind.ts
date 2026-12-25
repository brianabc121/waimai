// Patterns that look behind ("not after a letter") cannot be read by the
// iPhone browsers before iOS 16.4: there new RegExp throws, and thrown while
// a page's script loads, the page does not open at all: nobody with such a
// phone could add an address (review d70f746 F12-3). No Vue, no DOM
// (tests/lookbehind.test.mjs).

let can: boolean | null = null
// seesBehind: this browser reads such patterns
export function seesBehind(): boolean {
  if (can === null) try { new RegExp('(?<!a)b'); can = true } catch { can = false }
  return can
}

// behind makes the pattern, or one that finds nothing where it cannot be
// read: what it would have found is then not marked, and the rest works.
export const behind = (src: string, flags: string): RegExp => new RegExp(seesBehind() ? src : '(?!)', flags)
