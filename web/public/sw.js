// Service worker of the staff workbench and of the customers' app on the
// home screen (docs/IM_UX_DESIGN.md §7, §8). It keeps the page shell so that
// either opens without signal, and shows push reminders with the number on
// the home screen icon. API calls are never cached.
const SHELL = 'work-shell-v1'
// the customers' pages are one app: the last one opened stands in for all
const CUSTOMER = '/__customer'
// staff pages that are not the workbench are never kept
const STAFF = /^\/(merchant|admin|screen|rider|kitchen|ipad|login|signup|account)(\/|$)/
// A page opened in a language keeps it in front of its address (/th/work):
// the checks look at the address without it (review 5b80f72 X1-4).
const LANG = /^\/(zh-Hant|zh|en|th|vi|fr|ar|es|ru|ja|my|km)(?=\/|$)/
const bare = path => path.replace(LANG, '') || '/'
const langOf = path => (path.match(LANG) || [''])[0]
const isWork = path => path === '/work' || path.startsWith('/work/')
// which app a page belongs to: the workbench, a staff page, the customers'
const appOf = path => isWork(path) ? 'work' : STAFF.test(path) ? 'staff:' + path.split('/')[1] : 'customer'
// the front door of an app: /work, /merchant (and the like), / for customers
const isHome = path => path === '/' || path === '/work' || STAFF.test(path) && path.split('/').length === 2
// Writing to the cache is never what the page waits for: a full disk
// (QuotaExceededError) neither fails nor stales a page that came from the
// network (review 5b80f72 X1-5).
function later(e, job) {
  const quiet = Promise.resolve(job).catch(() => {})
  try { e.waitUntil(quiet) } catch { /* the event is over: it runs anyway */ }
}
// The one built file whose name stays from build to build (scripts/core.mjs).
// A saved page needs the one it came with, so each of the two saved pages has
// its own copy: a newer one, from another page opened after an update, would
// not fit it. pageOf: which of them asks; null for a staff page, never kept.
// A page and its core.js are kept together: waiting has the pages that came
// and whose core.js has not been asked for yet, by the window they are for.
// Kept each by itself, a page that is not kept (a store that is gone, 404)
// left its newer core.js beside the older page (review 1184f67 X1-3).
const waiting = new Map()
const CORE = '/assets/core.js'
const coreOf = key => CORE + '?of=' + key
async function pageOf(e) {
  const c = e.clientId ? await self.clients.get(e.clientId) : undefined
  const path = bare(new URL(c ? c.url : location.origin).pathname)
  return isWork(path) ? '/work' : STAFF.test(path) ? null : CUSTOMER
}
// built files kept at most; the oldest go first (each build adds its own)
const MAX_FILES = 400

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', e => e.waitUntil((async () => {
  // the pictures of training manuals kept by the page for each account stay
  for (const k of await caches.keys()) if (k !== SHELL && !k.startsWith('trn-files:')) await caches.delete(k)
  await self.clients.claim()
})()))

async function prune(cache) {
  const keys = await cache.keys()
  const files = keys.filter(r => new URL(r.url).pathname.startsWith('/assets/') && !r.url.includes(CORE))
  for (const r of files.slice(0, Math.max(0, files.length - MAX_FILES))) await cache.delete(r)
}

self.addEventListener('fetch', e => {
  const req = e.request
  const url = new URL(req.url)
  // a training manual's picture (docs/TRAINING_DESIGN.md §8.5): the network
  // first, the copy the page kept when there is no signal
  if (req.method === 'GET' && url.origin === location.origin && url.pathname.startsWith('/api/v1/training/files/')) {
    e.respondWith(fetch(req).catch(async err => {
      for (const k of await caches.keys()) {
        if (!k.startsWith('trn-files:')) continue
        const hit = await (await caches.open(k)).match(url.pathname + url.search)
        if (hit) return hit
      }
      throw err
    }))
    return
  }
  if (req.method !== 'GET' || url.origin !== location.origin || url.pathname.startsWith('/api/')) return
  if (req.mode === 'navigate') {
    const path = bare(url.pathname)
    const work = isWork(path)
    if (!work && STAFF.test(path)) return
    const key = work ? '/work' : CUSTOMER
    // Always the newest page when online; the saved one when not.
    e.respondWith((async () => {
      let res
      try {
        res = await fetch(req)
      } catch (err) {
        const saved = await caches.open(SHELL).then(c => c.match(key)).catch(() => undefined)
        if (saved) return saved
        throw err
      }
      // Only the app's own page is kept: not a page of its own such as
      // /terms.html opened from the app (review 5b80f72 X1-3).
      if (res.ok && !path.endsWith('.html') && (res.headers.get('content-type') || '').includes('text/html')) {
        const copy = res.clone()
        const kept = copy.text().then(html => html.includes('<div id="app"')
          ? { html, page: new Response(html, { status: copy.status, statusText: copy.statusText, headers: copy.headers }) } : null)
        const who = e.resultingClientId || key
        waiting.set(who, kept)
        if (waiting.size > 20) waiting.delete(waiting.keys().next().value)
        later(e, (async () => {
          const it = await kept
          if (it && it.html.includes(CORE)) return // with its core.js, below
          if (waiting.get(who) === kept) waiting.delete(who)
          if (it) await (await caches.open(SHELL)).put(key, it.page)
        })())
      }
      return res
    })())
    return
  }
  if (url.pathname.startsWith('/assets/')) {
    // the newest when online, asked about each time as the browser does; the
    // saved page's own when not
    if (url.pathname === CORE) {
      e.respondWith((async () => {
        let res
        try {
          res = await fetch(req)
        } catch (err) {
          const saved = await pageOf(e).then(async key => key && (await caches.open(SHELL)).match(coreOf(key))).catch(() => undefined)
          if (saved) return saved
          throw err
        }
        if (res.ok) {
          const copy = res.clone()
          later(e, pageOf(e).then(async key => {
            const who = waiting.has(e.clientId) ? e.clientId : key
            const it = key && await waiting.get(who)
            waiting.delete(who)
            if (!it) return
            const cache = await caches.open(SHELL)
            await cache.put(coreOf(key), copy)
            await cache.put(key, it.page)
          }))
        }
        return res
      })())
      return
    }
    // Built files carry a hash in their name, so a saved copy never goes stale.
    e.respondWith((async () => {
      let cache
      try {
        cache = await caches.open(SHELL)
        const hit = await cache.match(req)
        if (hit) return hit
      } catch { /* no cache to read: the network */ }
      const res = await fetch(req)
      if (res.ok && cache) {
        const copy = res.clone()
        later(e, cache.put(req, copy).then(() => Math.random() < 0.05 ? prune(cache) : undefined))
      }
      return res
    })())
  }
})

self.addEventListener('push', e => {
  let m = {}
  try { m = e.data.json() } catch { m = { title: e.data ? e.data.text() : '' } }
  // JSON that is not an object (null, a number) still shows a reminder
  // (review 5b80f72 X1-10)
  if (!m || typeof m !== 'object' || Array.isArray(m)) m = {}
  // a customer's reminder carries the hippo and the number for the icon
  const icon = m.icon || '/icons/work-192.png'
  const jobs = [self.registration.showNotification(m.title || '新消息 New message', {
    body: m.body || '', tag: m.tag, renotify: !!m.tag, icon, badge: m.icon ? '/icons/hippo-badge-96.png' : '/icons/work-192.png',
    data: { url: m.url || '/work' },
  })]
  if (typeof m.badge === 'number' && self.navigator.setAppBadge) {
    jobs.push((m.badge > 0 ? self.navigator.setAppBadge(m.badge) : self.navigator.clearAppBadge()).catch(() => {}))
  }
  e.waitUntil(Promise.all(jobs))
})

self.addEventListener('notificationclick', e => {
  e.notification.close()
  const target = e.notification.data && e.notification.data.url || '/work'
  e.waitUntil((async () => {
    // Pages in the windows themselves, not what a page has inside it: the
    // messages' window over a page (a frame at /messages) counts as a
    // customers' window, was sent on in the middle of what was being typed
    // there, or came "forward" while it was put away and nothing was seen
    // (review d70f746 X1-2).
    const own = list => list.filter(c => c.frameType !== 'nested')
    const open = own(await self.clients.matchAll({ type: 'window', includeUncontrolled: true }))
    const want = new URL(target, location.origin)
    const place = bare(want.pathname) + want.search
    const app = appOf(bare(want.pathname))
    // A window that already shows the place the reminder is about comes
    // forward. Otherwise a window of the same app (the workbench, the store's
    // back office, the customers' app) goes there, in its own language: the
    // whole address is compared, so /me/deals/12 is not /me/deals/1 and
    // /chat/abc-2 not /chat/abc (review 5b80f72 X1-6, X1-4).
    const shown = c => { const u = new URL(c.url); return bare(u.pathname) + u.search === place }
    const inApp = c => appOf(bare(new URL(c.url).pathname)) === app
    // A reminder that names an app's front door and nothing more (/work, no
    // ?query, no #part) asks for the app, not for that page: a window of the
    // app comes forward where it is. Sent to /work, the rider on a call in
    // /work/chat/88 lost the call to a page loaded again, and a form half
    // written in the back office went the same way (review 21f1e0c X1-1).
    // Only the front door: /merchant/stock is a page to be shown, not
    // whichever of its pages is open (review d70f746 X1-3).
    const root = bare(want.pathname).replace(/\/$/, '')
    const below = c => { const p = bare(new URL(c.url).pathname); return isHome(root || '/') && !want.search && !want.hash && inApp(c) && (p === root || p.startsWith(root + '/')) }
    const front = open.find(shown) || open.find(below)
    if (front) return front.focus().catch(() => {})
    // Otherwise a window of the app goes there. Only one this worker
    // controls can be sent on, and a click allows one window action: coming
    // forward first used it up, and the new window for a page not
    // controlled (review 5b80f72 X1-9) was then refused by Chrome. So which
    // it is is settled before anything is touched: no window to send on, a
    // new one opens (review 21f1e0c X1-2).
    const mine = own(await self.clients.matchAll({ type: 'window' }))
    const same = open.find(c => inApp(c) && mine.some(x => x.id === c.id))
    if (!same) return self.clients.openWindow(target)
    await same.focus().catch(() => {})
    // The page goes there by its own router when it answers (nothing is
    // loaded again: a call goes on, a form asks before it is left); a page
    // of a build before this one does not answer, and is sent on.
    if (await askPage(same, place + want.hash)) return
    await same.navigate(langOf(new URL(same.url).pathname) + place + want.hash).catch(() => null)
  })())
})
// askPage asks a window to go to a place of the app by itself (src/swGo.ts
// answers); false when it has not answered within a second
function askPage(client, to) {
  return new Promise(resolve => {
    let ch
    try { ch = new MessageChannel() } catch { resolve(false); return }
    const done = ok => { clearTimeout(timer); ch.port1.onmessage = null; ch.port1.close(); resolve(ok) }
    const timer = setTimeout(() => done(false), 1000)
    ch.port1.onmessage = () => done(true)
    try { client.postMessage({ type: 'hm-go', to }, [ch.port2]) } catch { done(false) }
  })
}
