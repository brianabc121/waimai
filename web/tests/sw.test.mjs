// Run with: node --test tests/sw.test.mjs
// The service worker (public/sw.js) in a pretend browser: what it keeps for
// offline, the reminders and where a click on one goes (review 5b80f72 X1-3,
// X1-4, X1-5, X1-6, X1-9, X1-10; docs/DESIGN.md §31).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

const ORIGIN = 'https://order.test'
const source = readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8')

// a browser just big enough for the worker
function worker({ net, windows = [], putFails = false } = {}) {
  const store = new Map()   // cache name -> Map(key -> Response)
  const shown = []
  const opened = []
  const handlers = {}
  const cacheOf = name => {
    if (!store.has(name)) store.set(name, new Map())
    const m = store.get(name)
    const k = r => typeof r === 'string' ? r : new URL(r.url).pathname + new URL(r.url).search
    return {
      async match(r) { const hit = m.get(k(r)); return hit && hit.clone() },
      async put(r, res) {
        if (putFails) throw Object.assign(new Error('full'), { name: 'QuotaExceededError' })
        m.set(k(r), res)
      },
      async keys() { return [...m.keys()].map(key => ({ url: ORIGIN + key })) },
      async delete(r) { return m.delete(k(r)) },
    }
  }
  // acts: the window actions of a click, in order (Chrome allows one of
  // focus and openWindow for a click; review 21f1e0c X1-2)
  const acts = []
  const clients = windows.map((w, i) => ({
    id: 'c' + i,
    url: ORIGIN + w.path,
    focused: 0,
    went: [],
    asked: [],
    uncontrolled: !!w.uncontrolled,
    // nested: a frame inside a page (the messages' window over it)
    frameType: w.frame ? 'nested' : 'top-level',
    async focus() { acts.push('focus'); this.focused++; return this },
    async navigate(to) {
      if (w.uncontrolled) throw new TypeError('not controlled')
      this.went.push(to); this.url = new URL(to, ORIGIN).href; return this
    },
    // routes: the page has src/swGo.ts and goes there itself; silent: a page
    // of a build before it, which takes the message and says nothing
    ...(w.routes || w.silent ? { postMessage(m, ports) { this.asked.push(m.to); if (w.routes) ports[0].postMessage('ok'); ports[0].close() } } : {}),
  }))
  const self = {
    addEventListener: (type, fn) => { handlers[type] = fn },
    skipWaiting() {},
    registration: { async showNotification(title, opts) { shown.push({ title, ...opts }) } },
    navigator: {},
    clients: {
      async matchAll(o = {}) { return o.includeUncontrolled ? clients : clients.filter(c => !c.uncontrolled) },
      async get(id) { return clients.find(c => c.id === id) },
      async openWindow(to) { acts.push('open'); opened.push(to) },
      async claim() {},
    },
  }
  const ctx = {
    self, location: { origin: ORIGIN }, URL, Response, Promise, Math, MessageChannel, setTimeout, clearTimeout,
    caches: { open: async name => cacheOf(name), keys: async () => [...store.keys()], delete: async n => store.delete(n) },
    fetch: async req => net(new URL(req.url).pathname),
  }
  vm.createContext(ctx)
  vm.runInContext(source, ctx)
  const html = path => cacheOf('work-shell-v1').match(path).then(r => r && r.text())
  return { handlers, clients, shown, opened, acts, html, store }
}

// dispatch a fetch: the answer, or undefined when the worker leaves it alone;
// becomes: the window the page being opened will be
async function go(w, path, mode = 'navigate', clientId = '', becomes = '') {
  let answer
  const waits = []
  w.handlers.fetch({
    request: { method: 'GET', url: ORIGIN + path, mode }, clientId, resultingClientId: becomes,
    respondWith(p) { answer = p },
    waitUntil(p) { waits.push(p) },
  })
  const res = answer && await answer
  await Promise.all(waits)
  return res
}

const page = body => new Response(`<!doctype html><html><body>${body}</body></html>`, { headers: { 'content-type': 'text/html; charset=utf-8' } })
const CORE_LINK = '<link rel="modulepreload" href="/assets/core.js">'
const APP = '<div id="app"></div><script src="/assets/index-1.js"></script>'

test('X1-3: a page of its own (/terms.html) does not take the place of the saved app', async () => {
  const w = worker({ net: p => page(p === '/terms.html' ? 'the terms' : APP) })
  await go(w, '/')
  assert.match(await w.html('/__customer'), /id="app"/)
  const res = await go(w, '/terms.html')
  assert.equal(await res.text(), '<!doctype html><html><body>the terms</body></html>')
  assert.match(await w.html('/__customer'), /id="app"/, 'still the app')
  // any page that is not the app, whatever its address
  const w2 = worker({ net: () => page('a page the api made') })
  await go(w2, '/legal')
  assert.equal(await w2.html('/__customer'), undefined)
})

test('X1-4: in a language, a staff page is not kept and the workbench is the workbench', async () => {
  const w = worker({ net: () => page(APP) })
  assert.equal(await go(w, '/th/merchant/orders'), undefined, 'left to the browser')
  assert.equal(await w.html('/__customer'), undefined)
  await go(w, '/th/work/tasks')
  assert.match(await w.html('/work'), /id="app"/)
  assert.equal(await w.html('/__customer'), undefined)
  // /workshop is not the workbench, /thai is not a language
  await go(w, '/workshop')
  await go(w, '/thai')
  assert.match(await w.html('/__customer'), /id="app"/)
})

test('X1-5: a full disk neither fails nor stales a page from the network', async () => {
  const w = worker({ net: p => p.startsWith('/assets/') ? new Response('js', { headers: { 'content-type': 'text/javascript' } }) : page(APP + 'new'), putFails: true })
  const res = await go(w, '/work')
  assert.match(await res.text(), /new/)
  const js = await go(w, '/assets/index-2.js', 'no-cors')
  assert.equal(await js.text(), 'js')
})

test('X1-5: without signal the saved page', async () => {
  let online = true
  const w = worker({ net: () => { if (!online) throw new TypeError('offline'); return page(APP + 'saved') } })
  await go(w, '/work')
  online = false
  assert.match(await (await go(w, '/work')).text(), /saved/)
  await assert.rejects(go(w, '/me'), /offline/)
})

// docs/MERCHANT_PERF_DESIGN.md SD3: assets/core.js keeps its name from build
// to build, so an older copy beside a newer page would not start, nor a newer
// one beside an older saved page
test('SD3: core.js from the network first; without signal the one the saved page came with', async () => {
  let online = true, n = 1
  const net = p => { if (!online) throw new TypeError('offline'); return p.startsWith('/assets/') ? new Response('core ' + n, { headers: { 'content-type': 'text/javascript' } }) : page(APP + CORE_LINK) }
  const w = worker({ net, windows: [{ path: '/th/work' }, { path: '/me' }, { path: '/merchant/orders' }] })
  const core = async who => (await go(w, '/assets/core.js', 'cors', who)).text()
  await go(w, '/th/work', 'navigate', '', 'c0')
  assert.equal(await core('c0'), 'core 1')
  n = 2
  await go(w, '/me', 'navigate', '', 'c1')
  assert.equal(await core('c1'), 'core 2', 'the new build at once')
  n = 3
  assert.equal(await core('c2'), 'core 3')
  online = false
  assert.equal(await core('c0'), 'core 1', 'the workbench was not opened since: its page is of build 1')
  assert.equal(await core('c1'), 'core 2')
  await assert.rejects(core('c2'), /offline/, 'staff pages are not kept')
  // files with a hash in the name are what they were
  online = true
  assert.equal(await (await go(w, '/assets/a-12345678.js', 'cors')).text(), 'core 3')
  n = 4
  assert.equal(await (await go(w, '/assets/a-12345678.js', 'cors')).text(), 'core 3')
})

// review 1184f67 X1-3: the address of a store that is gone answers 404 with
// the app's page, which is not kept: nor is its core.js, of a newer build
test('R14 X1-3: a page and its core.js are kept together', async () => {
  let online = true, n = 1, gone = false
  const net = p => {
    if (!online) throw new TypeError('offline')
    if (p.startsWith('/assets/')) return new Response('core ' + n, { headers: { 'content-type': 'text/javascript' } })
    const html = `<!doctype html><html><body>${APP}${CORE_LINK} build ${n}</body></html>`
    return new Response(html, { status: gone ? 404 : 200, headers: { 'content-type': 'text/html; charset=utf-8' } })
  }
  for (const ids of [['c0', 'c1', 'c2'], ['', '', '']]) { // a browser that does not say which window it will be
    online = true; n = 1; gone = false
    const w = worker({ net, windows: [{ path: '/' }, { path: '/s/gone' }, { path: '/me' }] })
    const core = async who => (await go(w, '/assets/core.js', 'cors', who)).text()
    const saved = async () => {
      online = false
      const was = [(await (await go(w, '/')).text()).match(/build \d/)[0], await core('c0')]
      online = true
      return was
    }
    await go(w, '/', 'navigate', '', ids[0])
    assert.equal(await w.html('/__customer'), undefined, 'not before its core.js')
    await core('c0')
    assert.deepEqual(await saved(), ['build 1', 'core 1'])
    n = 2; gone = true
    await go(w, '/s/gone', 'navigate', '', ids[1])
    assert.equal(await core('c1'), 'core 2', 'the page itself has the new one')
    assert.deepEqual(await saved(), ['build 1', 'core 1'])
    gone = false
    await go(w, '/me', 'navigate', '', ids[2])
    await core('c2')
    assert.deepEqual(await saved(), ['build 2', 'core 2'])
  }
})

test('X1-10: a reminder whose JSON is not an object still shows', async () => {
  for (const json of [null, 7, 'text', [1]]) {
    const w = worker({ net: () => page(APP) })
    let waited
    w.handlers.push({ data: { json: () => json, text: () => String(json) }, waitUntil(p) { waited = p } })
    await waited
    assert.equal(w.shown.length, 1)
    assert.equal(w.shown[0].title, '新消息 New message')
    assert.equal(w.shown[0].data.url, '/work')
  }
})

async function click(w, url) {
  let waited
  w.handlers.notificationclick({ notification: { data: { url }, close() {} }, waitUntil(p) { waited = p } })
  await waited
}

test('X1-6: a reminder of one deal or chat does not stop at another', async () => {
  const w = worker({ windows: [{ path: '/me/deals/12' }] })
  await click(w, '/me/deals/1')
  assert.deepEqual(w.clients[0].went, ['/me/deals/1'])
  assert.equal(w.clients[0].focused, 1)
  const w2 = worker({ windows: [{ path: '/chat/abc-2' }] })
  await click(w2, '/chat/abc')
  assert.deepEqual(w2.clients[0].went, ['/chat/abc'])
  // the window that shows it already only comes forward
  const w3 = worker({ windows: [{ path: '/merchant/orders' }, { path: '/me/deals/1' }] })
  await click(w3, '/me/deals/1')
  assert.deepEqual(w3.clients.map(c => [c.focused, c.went.length]), [[0, 0], [1, 0]])
  assert.deepEqual(w3.opened, [])
})

test('X1-4, X1-6: the workbench in a language is found and stays in it', async () => {
  const w = worker({ windows: [{ path: '/mall' }, { path: '/th/work/training/3' }] })
  await click(w, '/work?tab=me&ledger=1')
  assert.deepEqual(w.clients[1].went, ['/th/work?tab=me&ledger=1'])
  assert.equal(w.clients[0].focused, 0)
  assert.deepEqual(w.opened, [])
  // no window of that app: a new one
  const w2 = worker({ windows: [{ path: '/mall' }] })
  await click(w2, '/merchant/stock/receive')
  assert.deepEqual(w2.opened, ['/merchant/stock/receive'])
})

// Review 21f1e0c X1-2: the window that cannot be sent on is not brought
// forward first. Chrome allows one window action for a click; forward and
// then a new window was two, and the second was refused.
test('X1-9, R11 X1-2: a window the worker does not control: a new one opens, and nothing else is done', async () => {
  const w = worker({ windows: [{ path: '/chat', uncontrolled: true }] })
  await click(w, '/chat?c=12')
  assert.equal(w.clients[0].focused, 0)
  assert.deepEqual(w.opened, ['/chat?c=12'])
  assert.deepEqual(w.acts, ['open'])
  // one it controls beside it is the one that goes
  const w2 = worker({ windows: [{ path: '/chat', uncontrolled: true }, { path: '/me' }] })
  await click(w2, '/chat?c=12')
  assert.deepEqual(w2.clients.map(c => [c.focused, c.went]), [[0, []], [1, ['/chat?c=12']]])
  assert.deepEqual(w2.acts, ['focus'])
  // and one that shows the place already comes forward, controlled or not
  const w3 = worker({ windows: [{ path: '/chat?c=12', uncontrolled: true }] })
  await click(w3, '/chat?c=12')
  assert.deepEqual(w3.acts, ['focus'])
})

// Review 21f1e0c X1-1: a reminder for the app (its home, no more) does not
// load the open window again.
test('R11 X1-1: a reminder that names the app comes forward where the window is', async () => {
  // a rider on a call in a chat, an order's reminder for /work
  const w = worker({ windows: [{ path: '/work/chat/88', routes: true }] })
  await click(w, '/work')
  assert.deepEqual([w.clients[0].focused, w.clients[0].went, w.clients[0].asked], [1, [], []])
  // in a language, and the customers' app at its home
  const w2 = worker({ windows: [{ path: '/th/work/chat/88' }, { path: '/checkout/abc' }] })
  await click(w2, '/work')
  assert.deepEqual(w2.clients.map(c => [c.focused, c.went.length]), [[1, 0], [0, 0]])
  await click(w2, '/')
  assert.deepEqual(w2.clients.map(c => [c.focused, c.went.length]), [[1, 0], [1, 0]])
  // /work is not /workshop, and a place with a question is a place to go to
  const w3 = worker({ windows: [{ path: '/merchant/menu' }] })
  await click(w3, '/merchant/messages')
  assert.deepEqual(w3.clients[0].went, ['/merchant/messages'])
  const w4 = worker({ windows: [{ path: '/work/chat/88' }] })
  await click(w4, '/work?tab=me')
  assert.deepEqual(w4.clients[0].went, ['/work?tab=me'])
})

test('R11 X1-1: the page goes to a more precise place by itself; one that does not answer is sent', async () => {
  // the back office with a form half written: asked, not loaded again
  const w = worker({ windows: [{ path: '/merchant/menu', routes: true }] })
  await click(w, '/merchant/messages?c=3')
  assert.deepEqual([w.clients[0].focused, w.clients[0].asked, w.clients[0].went], [1, ['/merchant/messages?c=3'], []])
  // in a language the page's router has the language already: asked without it
  const w2 = worker({ windows: [{ path: '/th/work/training/3', routes: true }] })
  await click(w2, '/work?tab=me&ledger=1')
  assert.deepEqual([w2.clients[0].asked, w2.clients[0].went], [['/work?tab=me&ledger=1'], []])
  // a page of a build before this one takes the message and says nothing: sent on after a second
  const w3 = worker({ windows: [{ path: '/th/work/training/3', silent: true }] })
  await click(w3, '/work?tab=me&ledger=1')
  assert.deepEqual([w3.clients[0].asked, w3.clients[0].went], [['/work?tab=me&ledger=1'], ['/th/work?tab=me&ledger=1']])
})

// Review d70f746 X1-2: the messages' window over a page is a frame of it.
test('R12 X1-2: a frame inside a page is neither sent on nor brought forward', async () => {
  const w = worker({ windows: [{ path: '/messages?c=9', frame: true }, { path: '/mall', routes: true }] })
  await click(w, '/me/parcels')
  assert.deepEqual(w.clients.map(c => [c.focused, c.asked, c.went]), [[0, [], []], [1, ['/me/parcels'], []]])
  // put away at the very place: the page itself goes there
  const w2 = worker({ windows: [{ path: '/me/chats/5', frame: true }, { path: '/mall', routes: true }] })
  await click(w2, '/me/chats/5')
  assert.deepEqual(w2.clients.map(c => [c.focused, c.asked]), [[0, []], [1, ['/me/chats/5']]])
  // the only customers' window there is: a new one opens
  const w3 = worker({ windows: [{ path: '/messages', frame: true }] })
  await click(w3, '/news/12')
  assert.deepEqual([w3.clients[0].focused, w3.clients[0].went, w3.opened], [0, [], ['/news/12']])
})

// Review d70f746 X1-3: only an app's front door is "wherever the app is".
test('R12 X1-3: a reminder of a page is not answered by the page below it', async () => {
  const w = worker({ windows: [{ path: '/merchant/stock/waste', routes: true }] })
  await click(w, '/merchant/stock')
  assert.deepEqual([w.clients[0].focused, w.clients[0].asked], [1, ['/merchant/stock']])
  const w2 = worker({ windows: [{ path: '/th/groups/5/settings', routes: true }] })
  await click(w2, '/groups/5')
  assert.deepEqual(w2.clients[0].asked, ['/groups/5'])
  // the front doors still are
  for (const [at, door] of [['/work/chat/88', '/work'], ['/merchant/stock/waste', '/merchant'], ['/admin/fees', '/admin'], ['/me/orders', '/']]) {
    const f = worker({ windows: [{ path: at, routes: true }] })
    await click(f, door)
    assert.deepEqual([f.clients[0].focused, f.clients[0].asked, f.clients[0].went], [1, [], []], door)
  }
})

// X1-15: a lang cookie that does not decode (another app's on the parent
// domain) is no cookie, in the page's first script and in src/langs.ts.
test('X1-15: a broken lang cookie does not stop the language being picked', async () => {
  const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8')
  const boot = html.match(/<script>([\s\S]*?)<\/script>/)[1]
  const h = { lang: '', dir: '', attrs: {}, setAttribute(k, v) { this.attrs[k] = v } }
  const ctx = {
    location: { pathname: '/mall', search: '' }, URLSearchParams, addEventListener() {},
    document: { cookie: 'lang=%E0%A4%A', documentElement: h },
    localStorage: { getItem: () => null }, navigator: { languages: ['th-TH'] },
  }
  vm.runInNewContext(boot, ctx)
  assert.equal(h.attrs['data-lang'], 'th')
  assert.equal(h.lang, 'th')
  globalThis.document = { cookie: 'a=1; lang=%E0%A4%A' }
  globalThis.location = { pathname: '/mall' }
  const { readCookie } = await import('../src/langs.ts')
  assert.equal(readCookie(), null)
  globalThis.document.cookie = 'lang=th'
  assert.equal(readCookie(), 'th')
  delete globalThis.document
  delete globalThis.location
})

// docs/MERCHANT_PERF_DESIGN.md SD7 and SD3: the same script draws the grey
// blocks of a staff page for who is signed in on this device, and loads the
// page again, once, when its script and core.js are of two builds.
test('SD7: the first script marks the staff pages and heals a page of two builds', () => {
  const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8')
  const boot = html.match(/<script>([\s\S]*?)<\/script>/)[1]
  const open = (pathname, kept = { session_user: '{}' }, innerWidth = 1440) => {
    const at = {}, on = {}, tab = {}
    let reloads = 0
    vm.runInNewContext(boot, {
      location: { pathname, search: '', reload() { reloads++ } }, URLSearchParams, innerWidth,
      addEventListener: (type, fn) => { on[type] = fn },
      sessionStorage: { getItem: k => tab[k] ?? null, setItem(k, v) { tab[k] = v } },
      document: { cookie: 'lang=zh', documentElement: { setAttribute(k, v) { at[k] = v } } },
      localStorage: { getItem: k => kept[k] ?? null }, navigator: { languages: ['zh-CN'] },
    })
    return { frame: at['data-frame'], error: message => { on.error({ message }); return reloads } }
  }
  const frame = (...a) => open(...a).frame
  assert.equal(frame('/merchant/stock'), 'office')
  assert.equal(frame('/zh-Hant/merchant'), 'office')
  assert.equal(frame('/hq'), 'office')
  assert.equal(frame('/merchant/stock', undefined, 390), 'phone')
  assert.equal(frame('/merchant/stock', { session_user: '{}', 'nav_folded:store': '1' }), 'phone', 'the menu folded away')
  assert.equal(frame('/hq', { session_user: '{}', 'nav_folded:store': '1' }), 'office')
  assert.equal(frame('/th/work'), 'work')
  assert.equal(frame('/kitchen'), 'kitchen')
  for (const p of ['/', '/s/makati', '/mall', '/merchants', '/admin', '/login', '/me']) assert.equal(frame(p), undefined, p)
  assert.equal(frame('/merchant/stock', {}), undefined, 'not signed in: the sign-in page comes')
  const p = open('/merchant')
  assert.equal(p.error('Uncaught TypeError: x is null'), 0)
  assert.equal(p.error("Uncaught SyntaxError: The requested module './core.js' does not provide an export named 'x'"), 1)
  assert.equal(p.error("SyntaxError: Importing binding name 'x' is not found."), 1, 'once')
})
