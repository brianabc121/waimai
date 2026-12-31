// The chats ask only for what changed (docs/IM_PERF_DESIGN.md LT6 to LT12):
// a page left open asks next to nothing, and its stream says that it is in
// view; a message has the inbox read that one row, and the store's message
// desk its one row, and nothing on the store's other pages; the number on
// 消息 and the open chat are right after the signal was gone; a message in a
// group is one request a member. A conversation shows its pictures by their
// small copies, and the picture itself when one is opened (LT12).
// Usage: BASE_URL=http://localhost:8080 node e2e/chatquiet.cjs
// (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { gzipSync } = require('zlib')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const errors = []
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const until = async (what, f, ms = 15000) => { const end = Date.now() + ms; for (;;) { if (await f()) return; if (Date.now() > end) throw new Error('not in time: ' + what); await new Promise(r => setTimeout(r, 100)) } }
const wait = ms => new Promise(r => setTimeout(r, ms))
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')

// a page, and what it asked the server since none(); here: how often it said by
// a request of its own that it is in view
function watched(p) {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.asked = []; p.here = 0
  // its helper and pictures are not this script's
  p.on('request', r => {
    const [, path] = r.url().split('/api/v1')
    if (/\/presence$/.test(path)) p.here++
    if (path && !/\/presence$|\/helper|\/events|\/images\//.test(path)) p.asked.push(r.method() + ' ' + decodeURIComponent(path))
  })
  p.none = () => { p.asked.length = 0 }
  p.count = re => p.asked.filter(x => re.test(x)).length
  return p
}
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, serviceWorkers: 'block', ...opts })
  return watched(await ctx.newPage())
}
const api = (p, method, path, body) => p.evaluate(async ([m, u, b]) => {
  const r = await fetch('/api/v1' + u, { method: m, credentials: 'include', headers: { 'X-Requested-With': 'waimai', 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined })
  const d = await r.json()
  if (!r.ok) throw new Error(u + ' ' + r.status + ' ' + JSON.stringify(d))
  return d
}, [method, path, body])
async function customer(next, viewport = { width: 390, height: 844 }) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next)
  return p
}
const desk = await open({ width: 1280, height: 800 })
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login$/.test(u.pathname))
const store = (await api(desk, 'GET', '/stores/makati')).branch.id
let n = 0
const says = (who, text) => api(desk, 'POST', `/merchant/branches/${store}/im/c_${who}/messages`, { text, client_id: `quiet-${Date.now()}-${++n}` })

// ---- the inbox on one page, the chat on another, of one customer ----
const inbox = await customer('/messages')
const me = (await api(inbox, 'GET', '/customer/me')).id
const slug = 'makati'
const chat = watched(await inbox.context().newPage())
await chat.goto(BASE + '/chat/' + slug)
await chat.waitForSelector(tid('chat-pane') + '[data-state=on]')
await chat.fill(tid('chat-input'), '在吗')
await chat.click(tid('chat-send'))
await chat.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
await inbox.waitForSelector(tid('chat-row'))
step('a customer has the inbox open on one page and the chat with a store on another')

// the store's message desk and its orders, beside it
await desk.goto(BASE + '/merchant/messages')
await desk.waitForSelector(tid('chat-row'))
const orders = watched(await desk.context().newPage())
await orders.goto(BASE + '/merchant/orders')
await orders.waitForSelector(tid('orders-from'), { state: 'attached' })

// the first heartbeat says that hints arrive; from then on nothing is asked by the clock
await wait(24000)
inbox.none(); chat.none()
await wait(24000)
expect(inbox.asked.length === 0, 'the inbox left open asked: ' + inbox.asked)
expect(chat.count(/\/customer\/(chats|im|inbox|unread|me)\b/) === 0, 'the chat left open asked: ' + chat.asked)
step('left open, neither asks anything for as long as the server has nothing to say')
expect(chat.here === 1 && inbox.here === 1 && desk.here <= 2, `said that they are in view: the chat ${chat.here}, the inbox ${inbox.here}, the desk ${desk.here} times`)
expect((await api(desk, 'GET', `/merchant/branches/${store}/chats/${me}`)).presence?.online, 'the customer is online')
step('each said once that it is in view; its stream goes on saying it')

// ---- the store's side: a customer writes ----
const sizes = []
desk.on('response', async r => { if (/\/chats\?/.test(r.url())) sizes.push(gzipSync(await r.body().catch(() => '')).length) })
await wait(1500)
desk.none(); orders.none(); sizes.length = 0
await chat.fill(tid('chat-input'), '可以快点吗')
await chat.click(tid('chat-send'))
await desk.waitForSelector(`${tid('chat-row')}[data-customer="${me}"]:has-text("可以快点吗")`)
await wait(2500)
expect(desk.count(/\/chats\?q=/) === 0 && desk.count(new RegExp(`/chats\\?c=${me}$`)) >= 1 && desk.count(/\/chats\?/) <= 2, 'a customer writes, the desk: ' + desk.asked)
expect(sizes.length > 0 && Math.max(...sizes) < 1024, 'the row takes ' + sizes + ' bytes')
expect(orders.asked.every(x => /\/badges\?|\/chat-alerts|\/unread/.test(x)), 'a customer writes, the orders page: ' + orders.asked)
step('a customer writes: the message desk reads that one row, the orders page nothing')
await orders.close()
inbox.none(); chat.none()

// ---- a message ----
await says(me, '在的，您说')
await chat.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("在的，您说")`)
await inbox.waitForSelector(`${tid('chat-row')}:has-text("在的，您说")`)
await wait(2500)
expect(inbox.asked.every(x => /^GET \/customer\/inbox\?conv=store:\d+$/.test(x)) && inbox.asked.length <= 3, 'a message, the inbox: ' + inbox.asked)
expect(chat.count(/\/customer\/inbox|\/customer\/me$/) === 0 && chat.count(/\/customer\/unread/) <= 1, 'a message, the chat page: ' + chat.asked)
step('a message has the inbox read that one row, and nothing reads the whole list or the profile')

// ---- the signal goes; two messages and a notice come meanwhile ----
await inbox.context().setOffline(true)
await chat.evaluate(() => document.querySelector('[data-testid=chat-input]')?.blur())
await says(me, '断网时的第一条')
await says(me, '断网时的第二条')
await wait(2000)
await inbox.context().setOffline(false)
for (const s of ['断网时的第一条', '断网时的第二条']) await chat.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("${s}")`, { timeout: 30000 })
expect(await chat.locator(`${tid('chat-msg')}:has-text("断网时的")`).count() === 2, 'each once')
await inbox.waitForSelector(`${tid('chat-row')}:has-text("断网时的第二条")`, { timeout: 30000 })
await until('the row says what the server says', async () => {
  const want = (await api(inbox, 'GET', '/customer/unread')).total
  const has = await inbox.locator(tid('chat-row-unread')).count() ? Number(await inbox.locator(tid('chat-row-unread')).first().innerText()) : 0
  return want === has
})
step('after the signal was gone both messages are in the chat once, and the inbox has the last one and the right number')

// ---- the number on the other pages: one light request ----
await chat.close()
const mall = await inbox.context().newPage()
await mall.goto(BASE + '/')
await mall.close()
await inbox.goto(BASE + '/chat/' + slug)
await inbox.waitForSelector(tid('chat-pane') + '[data-state=on]')
await wait(2500)
inbox.none()
await says(me, '最后一条')
await inbox.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("最后一条")`)
await until('the number read', () => inbox.count(/\/customer\/unread$/) > 0)
await wait(1500)
expect(inbox.count(/\/customer\/unread$/) === 1 && inbox.count(/\/customer\/(inbox|me)\b/) === 0, 'reading it: ' + inbox.asked)
expect((await api(inbox, 'GET', '/customer/unread')).total === 0, 'read')
step('a message read in the chat: the number alone is asked, once')

// ---- pictures: the conversation shows the small copy of each (LT12) ----
// a photo as a phone sends it, and one that is small already
const photo = (w, h) => inbox.evaluate(async ([w, h, path]) => {
  const c = Object.assign(document.createElement('canvas'), { width: w, height: h }), x = c.getContext('2d')
  for (let i = 0; i < 900; i++) { x.fillStyle = `hsl(${Math.random() * 360} 60% 50%)`; x.fillRect(Math.random() * w, Math.random() * h, w / 12, h / 12) }
  const body = await new Promise(r => c.toBlob(r, 'image/jpeg', 0.85))
  const r = await fetch('/api/v1' + path, { method: 'POST', credentials: 'include', headers: { 'X-Requested-With': 'waimai', 'Content-Type': 'image/jpeg' }, body })
  if (!r.ok) throw new Error('picture ' + r.status + ' ' + await r.text())
  return { size: body.size, token: (await r.json()).token }
}, [w, h, `/customer/chats/${slug}/images`])
const sent = []
for (let i = 0; i < 8; i++) {
  const p = i ? await photo(1600, 1200) : await photo(160, 120)
  sent.push(p)
  await api(inbox, 'POST', `/customer/im/b_${store}/messages`, { data: JSON.stringify({ t: 'image', token: p.token }), client_id: `pic-${Date.now()}-${i}` })
  await says(me, `图${i + 1}收到`)
}
const album = watched(await inbox.context().newPage())
const got = []
album.on('response', async r => { if (/\/chat-images\//.test(r.url())) got.push({ url: r.url(), cache: r.headers()['cache-control'], size: (await r.body().catch(() => '')).length }) })
await album.goto(BASE + '/chat/' + slug)
const shown = album.locator(`${tid('chat-image')} img`)
await until('the pictures drawn', () => shown.evaluateAll(l => l.length === 8 && l.every(i => i.complete && i.naturalWidth > 0)))
await until('their sizes heard', () => got.length >= 8)
const all = got.reduce((t, x) => t + x.size, 0), whole = sent.reduce((t, x) => t + x.size, 0)
expect(got.length === 8 && got.every(x => /\?small=1$/.test(x.url)), 'the pictures asked for: ' + got.map(x => x.url))
expect(all < 8 * 50 * 1024 && all * 3 < whole, `8 pictures took ${all} bytes of ${whole}`)
expect(got.every(x => x.cache === 'private, max-age=86400'), 'kept: ' + got.map(x => x.cache))
const wide = await shown.evaluateAll(l => l.map(i => [i.naturalWidth, Math.round(i.getBoundingClientRect().width)]))
expect(wide[0][0] === 160 && wide[0][1] === 160 && wide.slice(1).every(([n, w]) => n === 480 && w === 220), 'how wide: ' + JSON.stringify(wide))
got.length = 0
await album.locator(tid('chat-image')).last().click()
await album.waitForSelector(tid('viewer-img'))
await until('the picture itself', () => got.some(x => !/small/.test(x.url) && x.size === sent[7].size))
expect(await album.locator(tid('viewer-img')).evaluate(i => i.naturalWidth) === 1600, 'opened, the picture itself')
await album.close()
step(`eight pictures of ${Math.round(whole / 1024)} KB take ${Math.round(all / 1024)} KB in the conversation; opened, one is the picture itself`)

// ---- a group: one request a member for each message ----
const ann = await customer('/messages'), ben = await customer('/messages')
for (const [p, name] of [[ann, '小安'], [ben, '小贝']]) await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: name + [...String(Date.now() % 1e5)].map(d => 'abcdefghij'[d]).join(''), age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: '少问群', intro: '', notes_ok: true, anyway: true })).id
await api(ben, 'POST', '/customer/own-groups/join', { code: (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code })
await ben.goto(BASE + '/groups/' + gid)
await ben.waitForSelector(tid('gc-input'))
await wait(3000)
ben.none()
const words = ['第一句', '第二句', '第三句', '第四句']
for (const s of words) {
  await api(ann, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: '说点什么：' + s })
  await ben.waitForSelector(`${tid('gm')}:has-text("${s}")`)
  await wait(700)
}
expect(ben.count(/rider-call/) === 0, 'a group\'s message has nothing to do with calls: ' + ben.asked)
expect(ben.count(new RegExp(`/customer/groups/${gid}(\\?|/news|/read)`)) <= words.length + 1, 'one request for each message: ' + ben.asked)
expect(ben.count(new RegExp(`^POST /customer/groups/${gid}/news`)) >= 2, 'how far he read goes along: ' + ben.asked)
step('four messages in a group are four requests for the member who reads them, how far they read told along')

if (errors.length) throw new Error(errors.join('\n'))
console.log('chats that keep quiet: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
