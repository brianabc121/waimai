// After an update the built files get new names and the old ones are gone.
// A page opened before the update still asks for the old names when the user
// moves to a screen it has not loaded yet, and that fails with a 404. Loading
// the page again fetches the new index.html (served with no-cache) and with
// it the new names. At most one reload per 30 s, so a real outage does not
// turn into a reload loop.
import type { Router } from 'vue-router'

const KEY = 'stale-reload-at'

export function isChunkError(err: unknown): boolean {
  const m = String((err as { message?: string })?.message ?? err)
  // "does not provide an export" (Chrome), "doesn't provide an export"
  // (Firefox), "Importing binding name" (Safari): a page's file and core.js of
  // two builds (scripts/core.mjs; review 1184f67 X1-4). index.html looks for the same.
  return /does(?:n't| not) provide an export|Importing binding name|Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS|Loading (CSS )?chunk .* failed/i.test(m)
}

export function reloadOnce(target?: string): boolean {
  let last = 0
  try { last = Number(sessionStorage.getItem(KEY)) || 0 } catch { /* storage blocked */ }
  if (Date.now() - last < 30_000) return false
  try { sessionStorage.setItem(KEY, String(Date.now())) } catch { /* storage blocked */ }
  if (target && target !== location.pathname + location.search + location.hash) location.assign(target)
  else location.reload()
  return true
}

// replaced asks the server whether its page is still this one: the entry
// script's name changes with every build. False when it does not answer.
export async function replaced(): Promise<boolean> {
  const mine = document.querySelector('script[type="module"][src*="/assets/"]')?.getAttribute('src')
  if (!mine) return false
  try {
    const r = await fetch(location.href, { cache: 'no-store', credentials: 'same-origin', headers: { accept: 'text/html' } })
    return r.ok && !(await r.text()).includes(mine)
  } catch { return false }
}

export function watchStaleBuild(router: Router) {
  // The screen being opened, so that the reload lands on it: its whole
  // address, with the language in front of it (/th/…), which fullPath leaves
  // out (review 5b80f72 F12-2).
  const whole = (to: Parameters<Router['resolve']>[0]) => router.resolve(to).href
  let opening: string | undefined
  router.beforeEach(to => { opening = whole(to.fullPath) })
  router.afterEach(() => { opening = undefined })
  // Vite reports a failed load of a split file here; preventDefault keeps it
  // from also being thrown when the page is being reloaded anyway.
  window.addEventListener('vite:preloadError', e => {
    if (opening) { if (reloadOnce(opening)) e.preventDefault(); return }
    // A part of the page that is open, such as the dialog of a refund
    // (lazyPart.ts, which tries again): someone may be in the middle of
    // something, so the page is loaded again only when a newer version is
    // out, not for a bad connection.
    void replaced().then(yes => { if (yes) reloadOnce() })
  })
  // A screen whose file is gone: open that screen again on the new build.
  router.onError((err, to) => {
    if (isChunkError(err)) reloadOnce(to ? whole(to.fullPath) : undefined)
  })
}
