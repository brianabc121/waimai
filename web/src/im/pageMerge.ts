// A list read a page at a time, newest first, by how many came before. No
// Vue, no DOM (tests/pagemerge.test.mjs).

// addPage puts a further page after what is shown, without what is shown
// already. Something new came in at the top between two pages: the last one
// of the page before comes again as the first of the next, and was shown
// twice, under one key (review 21f1e0c F10b-9). The next page is asked for
// by how many the server gave so far, not by how many are shown, so that
// what was left out here is not asked for again and again.
export function addPage<T>(have: T[], page: T[], key: (x: T) => string | number): T[] {
  const seen = new Set(have.map(key))
  const out = [...have]
  for (const x of page) {
    const k = key(x)
    if (seen.has(k)) continue
    seen.add(k); out.push(x)
  }
  return out
}
