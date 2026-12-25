// Edges of the group and person chats in a real browser (review d70f746,
// docs/reviews/R12-d70f746.md §7.6): on a wide screen a message is still on
// its way when its writer turns to another group; it fails there and waits in
// the group it was written in, a tap sends it again, once; the box in the
// other group stays what it was. "群资料" from the column on the right opens
// although the group is open already. In a chat with one person the box is
// empty the moment the words go, and words that could not go come back into
// it, before what was typed meanwhile.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-edges.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  // the scripts run back to back from one address, which may write about once
  // a second: what was turned away for that is asked again
  await ctx.route('**/api/v1/customer/**', async route => {
    if (route.request().method() === 'GET') return route.fallback()
    for (;;) {
      const res = await route.fetch()
      if (res.status() !== 429) return route.fulfill({ response: res })
      await new Promise(r => setTimeout(r, 3000))
    }
  })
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
const api = async (page, method, path, data) => {
  let r
  while ((r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })).status() === 429) await page.waitForTimeout(3000)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
// a new customer of the community, signed in, with the name others see
async function member(name, viewport) {
  const p = await open(viewport)
  await p.goto(BASE + '/account/login?next=/messages')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForSelector(`${tid('inbox')}[data-ready]`)
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return p
}
// held: the next request to these messages waits until it is told how it ends
async function held(page, path) {
  let end, came, over
  const told = new Promise(r => { end = r }), here = new Promise(r => { came = r }), ended = new Promise(r => { over = r })
  const url = `**/api/v1${path}`
  await page.route(url, async route => {
    if (route.request().method() !== 'POST') return route.fallback()
    came()
    if (await told === 'fail') await route.abort('failed')
    else await route.fallback()
    over()
  })
  return { here, end: async (how) => { end(how); await ended; await page.unroute(url) } }
}

const ann = await member('小安', { width: 1440, height: 900 }), ben = await member('小贝', { width: 390, height: 844 })
// a new customer keeps one group at most: each makes one, the other comes in
const make = async (owner, friend, name) => {
  const id = (await api(owner, 'POST', '/customer/own-groups', { name: `${name} ${stamp}`, intro: '', notes_ok: true, anyway: true })).id
  const code = (await api(owner, 'GET', `/customer/own-groups/${id}/link`)).code
  await api(friend, 'POST', '/customer/own-groups/join', { code })
  return id
}
const lunch = await make(ann, ben, '午饭'), ball = await make(ben, ann, '打球')
await api(ben, 'POST', `/customer/groups/${lunch}/messages`, { kind: 'text', body: '中午吃什么' })
await api(ben, 'POST', `/customer/groups/${ball}/messages`, { kind: 'text', body: '周日打球吗' })
const row = (gid) => ann.locator(`${tid('group-row')}[href*="/groups/${gid}"]`)
const mine = (words) => ann.locator(`${tid('gm')}[data-mine]:has-text("${words}")`)
const saidIn = async (gid, words) => (await api(ann, 'GET', `/customer/groups/${gid}`)).messages.filter(m => m.body === words).length

// ---- a message still going when she turns to another group ----
await ann.goto(`${BASE}/groups/${lunch}`)
await ann.locator(`${tid('gm')}:has-text("中午吃什么")`).waitFor()
const going = await held(ann, `/customer/groups/${lunch}/messages`)
await ann.fill(tid('gc-input'), '去吃卤肉饭吧')
await ann.click(tid('gc-send'))
await going.here
await row(ball).click()
await ann.waitForURL(u => u.pathname === `/groups/${ball}`)
await ann.locator(`${tid('gm')}:has-text("周日打球吗")`).waitFor()
expect(await mine('去吃卤肉饭吧').count() === 0, 'the words are not shown in the other group')
await ann.fill(tid('gc-input'), '我去')
await going.end('fail')
await ann.waitForTimeout(500)
expect(await ann.inputValue(tid('gc-input')) === '我去', 'the box of the other group stays as it was')
await ann.click(tid('gc-send'))
await mine('我去').waitFor()
await row(lunch).click()
await ann.waitForURL(u => u.pathname === `/groups/${lunch}`)
await mine('去吃卤肉饭吧').locator(tid('gm-again')).waitFor()
expect(await saidIn(lunch, '去吃卤肉饭吧') === 0, 'it did not go')
await shot(ann, 'ge-01-failed')
await mine('去吃卤肉饭吧').locator(tid('gm-again')).click()
await mine('去吃卤肉饭吧').locator(tid('gm-again')).waitFor({ state: 'detached' })
for (let i = 0; await saidIn(lunch, '去吃卤肉饭吧') !== 1; i++) { expect(i < 40, 'sent once'); await ann.waitForTimeout(250) }
expect(await mine('去吃卤肉饭吧').count() === 1, 'shown once')
expect(await saidIn(ball, '去吃卤肉饭吧') === 0 && await saidIn(ball, '我去') === 1, 'each in its own group')
step('a message still on its way when she turns to another group fails and waits in its own group; a tap sends it once')

// ---- 群资料 from the column on the right, with the group open ----
await ann.waitForSelector(`${tid('messages-about')} ${tid('about-go')}`)
await ann.click(`${tid('messages-about')} ${tid('about-go')}`)
await ann.waitForURL(u => u.pathname === `/groups/${lunch}/settings`)
step('群资料 from the column on the right opens although the group is open already')

// ---- a chat with one person: the box is empty at once, failed words come back ----
await ann.goto(`${BASE}/groups/${lunch}`)
const his = ann.locator(`${tid('gm')}:has-text("中午吃什么")`)
await his.locator(tid('gm-who')).click()
await ann.locator(`${tid('person-card')} ${tid('pf-chat')}`).click()
await ann.waitForURL(u => /^\/me\/chats\/\d+$/.test(u.pathname))
const chat = new URL(ann.url()).pathname.split('/').pop()
await ann.waitForSelector(tid('deal-input'))
const lost = await held(ann, `/customer/dms/${chat}/messages`)
await ann.fill(tid('deal-input'), '周日几点')
await ann.click(tid('deal-send'))
await lost.here
expect(await ann.inputValue(tid('deal-input')) === '', 'the box is empty while the words go')
await ann.type(tid('deal-input'), '在哪')
await lost.end('fail')
await ann.waitForFunction(() => document.querySelector('[data-testid=deal-input]').value.startsWith('周日几点'))
const both = await ann.inputValue(tid('deal-input'))
expect(both.includes('在哪') && both.indexOf('周日几点') < both.indexOf('在哪'), `both are in the box: ${both}`)
expect((await api(ann, 'GET', `/customer/dms/${chat}`)).messages.length === 0, 'nothing went')
await shot(ann, 'ge-02-back')
await ann.click(tid('deal-send'))
await ann.waitForSelector(`${tid('deal-msg')}[data-mine=true]:has-text("周日几点")`)
expect((await api(ann, 'GET', `/customer/dms/${chat}`)).messages.length === 1, 'one message')
step('in a chat with one person the box empties at once; the words that did not go come back before what was typed meanwhile')

for (const p of [ann, ben]) await p.context().unrouteAll({ behavior: 'ignoreErrors' })
await browser.close()
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('group edges passed')
})().catch(e => { console.error('FAIL', e); process.exit(1) })
