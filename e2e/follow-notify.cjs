// 关注的通知和私聊 in a real browser (docs/FOLLOW_DESIGN.md §12, GS13, GS46,
// second batch, the notices): the first account Bob ever follows, the button
// tells him what "特别关注" is for. Bob and Cat follow Ann: after the
// platform's sweep she has one notice, "小猫、阿波 关注了你", which leads to her
// followers. Dan follows too while it is not read: the same line, three now.
// Ann follows Bob back: both are told once that they follow each other, and
// on Bob's page "私聊" is beside the button; she writes to him there, the chat
// saying the two follow each other. Cat, whom Ann does not follow, has no
// "私聊" on her page. In 消息设置 the two switches of following are there:
// "特别关注" on, new followers off; switched, they stay so after a reload.
// (What a device is pushed is not seen in a browser without a push service:
// the Go tests have it.)
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-notify.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing five people would use one
// person's share up (the server takes the address a proxy on this machine names)
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// customers' writes are limited by address (60 a minute), and the scripts
// run before this one may have used them up: such a refusal is waited out
const api = async (page, method, path, data, headers = {}) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function signIn(p, next) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next)
}
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await signIn(p, '/me')
  const me = await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return { p, handle: me.handle, name: nickname }
}

const phoneSize = { width: 390, height: 844 }
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const sweep = () => api(admin, 'POST', '/admin/community/follows/sweep', {})
await sweep() // what other scripts left
const ann = await customer(phoneSize, `安${stamp}`)
const bob = await customer(phoneSize, `阿波${stamp}`)
const cat = await customer(phoneSize, `小猫${stamp}`)
const dan = await customer(phoneSize, `阿丹${stamp}`)
const page = (who) => `/u/${encodeURIComponent(who.handle)}`
const notices = async (who) => (await api(who.p, 'GET', '/customer/messages')).messages.filter(m => (m.key || '').startsWith('fo.'))
step('Ann, Bob, Cat and Dan have pages in the community')

// ---- the first follow one ever makes says what 特别关注 is for (GS46) ----
await bob.p.goto(BASE + page(ann))
await bob.p.locator(tid('follow-btn')).first().click()
await bob.p.waitForFunction(sel => /特别关注/.test(document.querySelector(sel)?.textContent || ''), tid('feed-note'))
const first = await bob.p.locator(tid('feed-note')).innerText()
expect(/已关注/.test(first) && /发了会提醒你/.test(first), `the first follow's note: ${first}`)
await shot(bob.p, 'fn-01-first')
await bob.p.goto(BASE + page(cat))
await bob.p.locator(tid('follow-btn')).first().click()
await bob.p.locator(tid('feed-note')).waitFor()
expect(!/特别关注/.test(await bob.p.locator(tid('feed-note')).innerText()), 'the second follow says it no more')
step('Bob\'s first follow tells him what 特别关注 is for; his second does not')

// ---- new followers in one notice ----
await api(cat.p, 'PUT', `/customer/follows/people/${ann.handle}?source=page`, {})
expect((await notices(ann)).length === 0, 'nothing is said before the sweep')
await sweep()
let got = await notices(ann)
expect(got.length === 1 && got[0].key === 'fo.fan2' && got[0].args.a === cat.name && got[0].args.b === bob.name, `one notice for the two: ${JSON.stringify(got)}`)
await api(dan.p, 'PUT', `/customer/follows/people/${ann.handle}?source=page`, {})
await sweep()
got = await notices(ann)
expect(got.length === 1 && got[0].key === 'fo.fans' && got[0].args.n === '3' && got[0].args.a === dan.name, `the third joins the notice: ${JSON.stringify(got)}`)
await ann.p.goto(BASE + '/messages/notices')
const line = ann.p.locator(tid('msg')).first()
await line.waitFor()
expect((await line.innerText()).includes(`${dan.name}、${cat.name} 等 3 人关注了你`), `the notice as she reads it: ${await line.innerText()}`)
await shot(ann.p, 'fn-02-notice')
await line.click()
await ann.p.waitForURL(u => u.pathname === '/plaza/following/list' && u.searchParams.get('tab') === 'fans')
await ann.p.locator(`${tid('follow-row')}[data-id="${dan.handle}"]`).waitFor()
expect(await ann.p.locator(tid('follow-row')).count() === 3, 'the notice leads to her three followers')
step('Bob and Cat, then Dan: one notice "阿丹、小猫 等 3 人关注了你", which leads to her followers')

// ---- two who follow each other: told once, and may write in private ----
await ann.p.goto(BASE + page(cat))
await ann.p.locator(tid('person-stats')).waitFor()
expect(await ann.p.locator(tid('person-chat')).count() === 0, 'no 私聊 on the page of one she does not follow')
await ann.p.goto(BASE + page(bob))
await ann.p.locator(tid('person-stats')).waitFor()
expect(await ann.p.locator(tid('person-chat')).count() === 0, 'nor on Bob\'s before she follows him back')
await ann.p.locator(tid('follow-btn')).first().click()
await ann.p.locator(tid('person-chat')).waitFor()
expect(/互相关注/.test(await ann.p.locator(tid('follow-btn')).first().innerText()), 'the button says 互相关注')
const mutualA = (await notices(ann)).filter(m => m.key === 'fo.mutual'), mutualB = (await notices(bob)).filter(m => m.key === 'fo.mutual')
expect(mutualA.length === 1 && mutualA[0].args.name === bob.name && mutualB.length === 1 && mutualB[0].args.name === ann.name,
  `each told once: ${JSON.stringify([mutualA, mutualB])}`)
await sweep()
expect((await notices(bob)).length === 1, 'the follow back is not told of again as a new follower')
await shot(ann.p, 'fn-03-mutual')
await ann.p.locator(tid('person-chat')).click()
await ann.p.waitForURL(u => /^\/me\/chats\/\d+$/.test(u.pathname))
await ann.p.locator(tid('dm-mutual')).waitFor()
expect((await ann.p.locator(tid('dm-mutual')).innerText()).includes('你们互相关注'), 'the chat says how the two came to write')
const hello = `你好阿波 e2e${stamp}`
await ann.p.fill(tid('deal-input'), hello)
await ann.p.click(tid('deal-send'))
await ann.p.getByText(hello).first().waitFor()
await shot(ann.p, 'fn-04-chat')
const chats = await api(bob.p, 'GET', '/customer/inbox')
expect(chats.rows.some(r => r.kind === 'dm' && r.unread >= 1), `Bob has her message in his list: ${JSON.stringify(chats.rows.map(r => [r.kind, r.unread]))}`)
// on Bob's side the notice reads in his words
await bob.p.goto(BASE + '/messages/notices')
await bob.p.locator(tid('msg')).first().waitFor()
expect((await bob.p.locator(tid('msg')).first().innerText()).includes(`你和 ${ann.name} 互相关注了`), 'Bob reads that the two follow each other')
step('Ann follows Bob back: each is told once, 私聊 is beside the button, and her message reaches him')

// ---- the two switches in 消息设置 ----
await ann.p.goto(BASE + '/me/message-settings')
const star = ann.p.locator(tid('mst-star-push')), fans = ann.p.locator(tid('mst-fans-push'))
await star.waitFor()
expect(await star.isChecked() && !(await fans.isChecked()), '特别关注 is on and new followers off to begin with')
await fans.check()
await ann.p.waitForFunction(async () => (await (await fetch('/api/v1/customer/message-settings')).json()).fans_push === true)
await star.uncheck()
await ann.p.waitForFunction(async () => (await (await fetch('/api/v1/customer/message-settings')).json()).star_push === false)
await ann.p.reload()
await star.waitFor()
expect(!(await star.isChecked()) && await fans.isChecked(), 'the two switches stay as she set them')
await star.scrollIntoViewIfNeeded()
await shot(ann.p, 'fn-05-settings')
step('消息设置 has the two switches of following, and keeps what she chose')

expect(errors.length === 0, `page errors: ${errors.join(' | ')}`)
await browser.close()
console.log('follow-notify: all good')
})().catch(e => { console.error(e); process.exit(1) })
