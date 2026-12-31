// The chats ask only for what changed (docs/IM_PERF_DESIGN.md LT6, LT7, LT9,
// LT10): a page left open asks next to nothing; a message has the inbox read
// that one row; the number on 消息 and the open chat are right after the
// signal was gone; a message in a group is one request a member.
// Usage: BASE_URL=http://localhost:8080 node e2e/chatquiet.cjs
// (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')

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

// a page, and what it asked the server since asked.clear()
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, serviceWorkers: 'block', ...opts })
  const p = await ctx.newPage()
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.asked = []
  // the page says it is here, and its helper and pictures, are not this script's
  p.on('request', r => { const [, path] = r.url().split('/api/v1'); if (path && !/\/presence|\/helper|\/events|\/images\//.test(path)) p.asked.push(r.method() + ' ' + decodeURIComponent(path)) })
  p.none = () => { p.asked.length = 0 }
  p.count = re => p.asked.filter(x => re.test(x)).length
  return p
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
const chat = await inbox.context().newPage()
Object.assign(chat, { asked: [], none() { chat.asked.length = 0 }, count: re => chat.asked.filter(x => re.test(x)).length })
chat.on('request', r => { const [, path] = r.url().split('/api/v1'); if (path && !/\/presence|\/helper|\/events|\/images\//.test(path)) chat.asked.push(r.method() + ' ' + decodeURIComponent(path)) })
await chat.goto(BASE + '/chat/' + slug)
await chat.waitForSelector(tid('chat-pane') + '[data-state=on]')
await chat.fill(tid('chat-input'), '在吗')
await chat.click(tid('chat-send'))
await chat.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
await inbox.waitForSelector(tid('chat-row'))
step('a customer has the inbox open on one page and the chat with a store on another')

// the first heartbeat says that hints arrive; from then on nothing is asked by the clock
await wait(24000)
inbox.none(); chat.none()
await wait(22000)
expect(inbox.asked.length === 0, 'the inbox left open asked: ' + inbox.asked)
expect(chat.count(/\/customer\/(chats|im|inbox|unread|me)\b/) === 0, 'the chat left open asked: ' + chat.asked)
step('left open, neither asks anything for as long as the server has nothing to say')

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
