// Saying "I am here" (在线, docs/IM_UX_DESIGN.md §6.18). A page in front of its
// person says so, and once more when it goes out of view or is closed. While
// it has an event stream open that carries its name (live.ts), the server
// knows that it is still there, and the page itself says so again only every
// few minutes, by a request it makes anyway when there is one: a phone that
// lost its signal leaves a stream that looks open for a quarter of an hour.
// Without a stream it says so every 45 seconds
// (docs/IM_PERF_DESIGN.md LT11; internal/app/presence.go PresenceOnline,
// PresenceSaid). What a presence reads as is presence.ts.
import { also, apiScope } from './api'

// by its own timer: without a stream, and with one; a request made anyway
// says it from a little before that
const ALONE = 45_000, CARRIED = 150_000, LOOK = 15_000

let path: string | null = null
let timer: number | undefined
let dropping: number | undefined // dropHere's moment of grace
let wired = false
let refused = '' // a path the server said no to: quiet until the page moves elsewhere
let said = 0 // when this page last said so

// this page's own name, so that the server tells it from the person's other
// pages: the phone still in view is not away because the laptop's tab went
// (review 21f1e0c B38-7)
export const pageName = Math.random().toString(36).slice(2, 12) + Date.now().toString(36)

// the page's streams that say it for the page, while they are well
const streams = new Map<object, () => boolean>()
const carried = () => [...streams.values()].some(well => well())
export const carriedBy = (stream: object, well: () => boolean) => { streams.set(stream, well) }
export const notCarried = (stream: object) => { streams.delete(stream) }
// a stream that opened (again) says it from now on: of a page the server
// still knows of, so one that was silent for a while says so itself first
export function streamOpen() { if (path && Date.now() - said > ALONE - LOOK) say() }

// What was said may land in another order than it went: an "away" still on
// its way when the page comes back into view, a request that says "here"
// when the page is put away. The server goes by what landed last, and a page
// with a stream speaks again only minutes later (review 1184f67 B38-2,
// F33-2). So each word knows after which change it went, and when one lands
// that is of before the last change, what holds now is said once more.
let turn = 0
let last: string | null = null // the address last spoken of
const words = new WeakMap<object, number>()
function landed(at: number | undefined) {
  if (at === undefined || at === turn) return
  if (path && inView()) say()
  else if (last && last !== refused) send(last, true)
}

// who the addresses are said by: the customer, the platform, or the staff,
// who are one person in every store's back office and at the workbench
const whose = (p: string) => p.startsWith('/customer/') ? 'customer' : p.startsWith('/admin/') ? 'platform' : 'staff'

const inView = () => document.visibilityState === 'visible'

function send(p: string, away: boolean) {
  const at = turn
  last = p
  // keepalive: the last word of a page that is closing still goes
  void fetch('/api/v1' + p, {
    method: 'POST', credentials: 'same-origin', keepalive: true,
    // X-Session as api() sends it: with a platform sign-in and a store's in
    // one browser, the server otherwise took the store's, and the platform
    // looking at a store lit that store's "店员在线" (review 21f1e0c F10a-13)
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'Content-Type': 'application/json' },
    body: JSON.stringify(away ? { away: true, page: pageName } : { page: pageName }),
  }).then(r => { if (r.status === 401 || r.status === 403 || r.status === 404) refused = p }, () => { if (!away) said = 0 })
    .then(() => landed(at))
}

function say() {
  if (!path || path === refused || !inView()) return
  said = Date.now()
  send(path, false)
}
const look = () => { if (Date.now() - said >= (carried() ? CARRIED : ALONE)) say() }

// Another tab of the same person may still be in view: a tab that goes away
// tells the others, and one in view says "here" again a moment later, after
// the "away" has landed.
const tabs = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('hippo-here') : null
if (tabs) tabs.onmessage = e => { if (e.data === path) window.setTimeout(say, 1500) }

function away() {
  said = 0
  turn++
  if (path && path !== refused) { send(path, true); tabs?.postMessage(path) }
}

// keepHere keeps saying that this page's person is here, at the address of
// their kind (the customer, a store's back office, the workbench, the
// platform), while the page is in view; null stops (and says away).
export function keepHere(p: string | null) {
  window.clearTimeout(dropping)
  if (p === path) return
  // the same person somewhere else, another store say: "here" moves the page
  // there, and an "away" beside it could land after it and take it off both
  if (!p || !path || whose(p) !== whose(path)) away()
  path = p
  turn++
  refused = ''
  if (!wired && typeof document !== 'undefined') {
    wired = true
    document.addEventListener('visibilitychange', () => { if (!inView()) return away(); turn++; say() })
    window.addEventListener('pagehide', away)
    window.addEventListener('pageshow', () => { if (!said) { turn++; say() } })
  }
  window.clearInterval(timer)
  if (p) timer = window.setInterval(look, LOOK)
  say()
}

// dropHere stops what keepHere(p) started, unless another page's part took
// over since. It waits a moment: the next page may keep the same address (the
// workbench, then an order's chat with the customer), and then nothing goes
// away; an "away" and a "here" sent together could arrive the wrong way round.
export function dropHere(p: string) {
  if (path !== p) return
  window.clearTimeout(dropping)
  dropping = window.setTimeout(() => { if (path === p) keepHere(null) }, 1000)
}

// hereAs is the header with which a request made anyway says that this page
// is here, at the address keepHere keeps, when it is time to; none while the
// page is out of view.
export function hereAs(p: string): Record<string, string> {
  if (p !== path || p === refused || !inView() || Date.now() - said < (carried() ? CARRIED - 50_000 : ALONE - LOOK)) return {}
  said = Date.now()
  last = p
  const says = { 'X-Here': pageName }
  words.set(says, turn)
  return says
}

// every request of a customer's page may say it (internal/httpapi/presence.go
// customerSays); one that did not arrive said nothing
const CUSTOMER = '/customer/presence'
also.headers = p => p.startsWith('/customer/') ? hereAs(CUSTOMER) : {}
also.failed = () => { said = 0 }
also.landed = says => landed(words.get(says))
