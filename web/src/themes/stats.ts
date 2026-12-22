// What the store page's shells tell the platform of their templates
// (docs/STORE_THEME_DESIGN.md §9, §17.13): each time a store's page is shown
// (an "open"), which template version it was meant to be drawn with, whether
// the template broke or gave way to classic, whether something was added to
// the cart and the guest went on to checkout, and how long the first screen
// took. Nothing on who the guest or the store is. The open is told when it
// ends (the page left or put away), in one small request the page does not
// wait for. The platform blocks a template more than 1% of whose opens broke.

// away: the page was not on screen when the open began or when it was drawn
// (a tab opened behind another): its first screen is not timed
export interface ThemeOpen { t: string; v: string; x: boolean; f: boolean; a: boolean; c: boolean; ms: number | null; t0: number; away?: boolean }

let current: ThemeOpen | null = null
let first = true
// the tab has gone from one page of the app to another
let moved = false

// movedInApp is told by the router once a page was left for another in this
// tab: a store's page opened after that did not start with the tab, and its
// first screen is timed from when it was opened (a guest who looked around
// the mall for five minutes first had those five minutes counted as the
// template's first screen; review 21f1e0c F15-7).
export function movedInApp() { moved = true }

const hidden = () => typeof document !== 'undefined' && document.visibilityState === 'hidden'

// what goes to POST /api/v1/theme-beacon for an open
export function beaconBody(o: ThemeOpen) {
  return { e: [{ t: o.t, v: o.v, o: 1, x: o.x ? 1 : 0, f: o.f ? 1 : 0, a: o.a ? 1 : 0, c: o.c ? 1 : 0, ms: o.ms == null ? [] : [o.ms] }] }
}

function send(o: ThemeOpen) {
  try {
    void fetch('/api/v1/theme-beacon', {
      method: 'POST', keepalive: true, credentials: 'omit',
      headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'waimai-web' },
      body: JSON.stringify(beaconBody(o)),
    }).catch(() => {})
  } catch { /* nothing to tell with */ }
}

// openTheme starts an open of a store's page drawn with template t, version
// v (the one ending before is told). The open a tab starts with counts its
// first screen from the page's start, the others from now.
export function openTheme(t: string, v: string) {
  endTheme()
  current = { t, v, x: false, f: false, a: false, c: false, ms: null, t0: first && !moved ? 0 : performance.now(), away: hidden() }
  first = false
}

// endTheme tells the open now on screen, if any.
export function endTheme() {
  const o = current
  current = null
  if (o) send(o)
}

// the template came and was drawn: the first screen's time
export function themeDrawn() {
  const o = current
  if (!o || o.ms != null) return
  // drawn behind another tab: the frames below come when it is looked at,
  // minutes later
  if (hidden()) o.away = true
  if (o.away) return
  requestAnimationFrame(() => requestAnimationFrame(() => { if (current === o && o.ms == null && !o.away) o.ms = Math.round(performance.now() - o.t0) }))
}
// it threw (a template other than classic gives way to it too)
export function themeBroke() { if (current) current.x = true }
// it gave way to classic: not come in time, not downloaded, broken
export function themeFellBack() { if (current) current.f = true }
// something went into the cart; the guest went on to checkout
export function themeAdded() { if (current) current.a = true }
export function themeCheckout() { if (current) current.c = true }

// a page put away (another app, the tab closed) ends its open
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') endTheme() })
  window.addEventListener('pagehide', endTheme)
}
