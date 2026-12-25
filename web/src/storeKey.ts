// The key of a store's page. ?run=, ?gorder= and ?append= make it a page of
// its own, with its own cart, read once when the page opens: with a key of
// the path alone the bottom "点单" went from "/?run=abc" to "/" and the page
// stayed in the 拼单, its banner, its goods and its cart (review d70f746
// F17-10). No Vue here, so tests/storekey.test.mjs runs it as it is.
export function storeKey(path: string, q: Record<string, unknown>): string {
  const own = ['run', 'gorder', 'append'].filter(k => typeof q[k] === 'string' && q[k]).map(k => `${k}=${q[k]}`)
  return own.length ? `${path}?${own.join('&')}` : path
}
