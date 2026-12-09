// Service worker of the staff workbench and of the customers' app on the
// home screen (docs/IM_UX_DESIGN.md §7, §8). It keeps the page shell so that
// either opens without signal, and shows push reminders with the number on
// the home screen icon. API calls are never cached.
const SHELL = 'work-shell-v1'
// the customers' pages are one app: the last one opened stands in for all
const CUSTOMER = '/__customer'
// staff pages that are not the workbench are never kept
const STAFF = /^\/(merchant|admin|screen|rider|kitchen|ipad|login|signup|account)(\/|$)/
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
  const files = keys.filter(r => new URL(r.url).pathname.startsWith('/assets/'))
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
    const work = url.pathname.startsWith('/work')
    if (!work && STAFF.test(url.pathname)) return
    const key = work ? '/work' : CUSTOMER
    // Always the newest page when online; the saved one when not.
    e.respondWith((async () => {
      const cache = await caches.open(SHELL)
      try {
        const res = await fetch(req)
        if (res.ok && (res.headers.get('content-type') || '').includes('text/html')) await cache.put(key, res.clone())
        return res
      } catch (err) {
        const saved = await cache.match(key)
        if (saved) return saved
        throw err
      }
    })())
    return
  }
  if (url.pathname.startsWith('/assets/')) {
    // Built files carry a hash in their name, so a saved copy never goes stale.
    e.respondWith((async () => {
      const cache = await caches.open(SHELL)
      const hit = await cache.match(req)
      if (hit) return hit
      const res = await fetch(req)
      if (res.ok) {
        await cache.put(req, res.clone())
        if (Math.random() < 0.05) await prune(cache)
      }
      return res
    })())
  }
})

self.addEventListener('push', e => {
  let m = {}
  try { m = e.data.json() } catch { m = { title: e.data ? e.data.text() : '' } }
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
    const open = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    // a page that already shows the place the reminder is about comes forward
    const path = new URL(target, location.origin).pathname
    for (const c of open) {
      if (!new URL(c.url).pathname.startsWith(path)) continue
      await c.focus()
      // a chat reminder names the conversation: go to it
      if (target.includes('?') && !c.url.endsWith(target)) await c.navigate(target).catch(() => {})
      return
    }
    return self.clients.openWindow(target)
  })())
})
