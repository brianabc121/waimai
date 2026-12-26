// 商家后台“粉丝” in a real browser (docs/FOLLOW_DESIGN.md §14, GS63, GS73–76):
// Ann follows the demo store by the star on its page, Bob from a post, Cat
// from 推荐关注 and lets go again; Ann sees the store's new post on the page
// 关注. The owner's 店铺动态 then has a dot on the tab 粉丝, the week's new
// followers, and "关注页看过 1" on the post. The tab: the four numbers, the
// days' two lines with a tooltip (and the same as a table), where they
// followed, the list with Bob and Ann on top marked 新 and no phone number
// anywhere; looking for Ann's name finds her alone; her line opens her card
// as the store sees it. Read, the dot is gone and nothing is new on the next
// reading. Writing a post says how many followers will see it. On a phone the
// list is one column.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-fans.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const fans = (q = '') => api(owner, 'GET', `/merchant/branches/${bid}/fans${q}`)
// what other scripts left is read: nothing is new
await api(owner, 'POST', `/merchant/branches/${bid}/fans/seen`, {})
const before = await fans()
expect(before.new_fans === 0 && before.days.length === 30, `read, nothing is new, and 30 days: ${before.new_fans}, ${before.days.length}`)
step(`the demo store has ${before.followers} followers before`)

// ---- three follow, one lets go; one sees a post on 关注 ----
const ann = await customer(phoneSize, `粉丝安${stamp}`)
const bob = await customer(phoneSize, `粉丝波${stamp}`)
const cat = await customer(phoneSize, `粉丝猫${stamp}`)
await ann.p.goto(BASE + '/mall/s/makati')
await ann.p.locator(`${tid('favorite')}[aria-pressed=false]`).click()
await ann.p.locator(`${tid('favorite')}[aria-pressed=true]`).waitFor()
await api(bob.p, 'PUT', '/customer/favorites/makati?source=post', {})
await api(cat.p, 'PUT', '/customer/favorites/makati?source=suggest', {})
await api(cat.p, 'DELETE', '/customer/favorites/makati', {})
const text = `给粉丝看的新品 e2e${stamp}`
await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: text, media: [], cards: [], plaza: false }, { 'Idempotency-Key': `sf-${stamp}` })
const sent = ann.p.waitForResponse(r => r.url().includes('/posts/events') && (r.request().postData() || '').includes('"follow"'), { timeout: 20000 })
await ann.p.goto(BASE + '/plaza/following')
const cities = ann.p.locator(tid('cities-close'))
if (await cities.count()) await cities.click()
await ann.p.locator(`${tid('following-posts')} ${tid('post')}`, { hasText: text }).first().scrollIntoViewIfNeeded()
await sent
step('Ann follows by the star, Bob from a post, Cat from 推荐关注 and lets go; Ann sees the store\'s new post on 关注')

// ---- 店铺动态: the dot, the week, the post's own number ----
await owner.goto(BASE + '/merchant/posts')
await owner.waitForSelector(tid('posts-week'))
await owner.locator(tid('posts-fans-dot'), { hasText: /^2$/ }).waitFor()
const weekFans = Number(await owner.locator(tid('posts-week-fans')).innerText())
expect(weekFans >= 3, `the week's new followers: ${weekFans}`)
const line = owner.locator(tid('store-post'), { hasText: text })
await line.locator(`${tid('post-follow-views')}[data-n="1"]`).waitFor()
expect((await line.locator(tid('post-follow-views')).innerText()).includes('关注页看过 1'), 'the post says who saw it on 关注')
await shot(owner, 'sf-01-posts')
step('店铺动态: a dot of 2 on 粉丝, the week\'s new followers, and "关注页看过 1" on the post')

// ---- the tab ----
await owner.click(tid('posts-fans-tab'))
await owner.waitForSelector(tid('sf-stats'))
await owner.waitForURL(u => u.searchParams.get('tab') === 'fans')
const num = async (id) => Number((await owner.locator(tid(id)).innerText()).replace(/[^0-9]/g, ''))
expect(await num('sf-followers') === before.followers + 2, `two more follow: ${await num('sf-followers')} after ${before.followers}`)
expect(await num('sf-new') >= before.new + 3 && await num('sf-gone') >= before.gone + 1, `three came and one went in the days: ${await num('sf-new')}, ${await num('sf-gone')}`)
// she saw this post there, and whatever else of the store's stood beside it
expect(await num('sf-views') > before.follow_views, `seen on 关注 some more: ${await num('sf-views')} after ${before.follow_views}`)
expect(await owner.locator(tid('posts-fans-dot')).count() === 0, 'read, the dot is gone')
// the lines: the day under the pointer, both numbers in one tooltip; the same as a table
const svg = owner.locator(tid('trend-svg'))
const box = await svg.boundingBox()
await owner.mouse.move(box.x + box.width - 50, box.y + box.height / 2)
await owner.waitForSelector(tid('trend-tip'))
const tip = await owner.locator(tid('trend-tip')).innerText()
expect(/新增/.test(tip) && /取消/.test(tip), `the tooltip gives both: ${tip}`)
await shot(owner, 'sf-02-fans')
await owner.mouse.move(0, 0)
await owner.click(tid('trend-table-toggle'))
expect(await owner.locator(`${tid('trend-table')} tbody tr`).count() === 30, 'the table has the 30 days')
await owner.click(tid('trend-table-toggle'))
await owner.waitForSelector(tid('trend-svg'))
// where they followed
const src = async (k) => Number(await owner.locator(`${tid('sf-src')}[data-k="${k}"]`).getAttribute('data-n').catch(() => '0'))
const srcBefore = Object.fromEntries(before.sources.map(s => [s.k, s.n]))
for (const k of ['store', 'post', 'suggest']) expect(await src(k) === (srcBefore[k] || 0) + 1, `one more from ${k}: ${await src(k)}`)
// the list: Bob and Ann on top, new; Cat let go; nothing of a phone
const rows = owner.locator(tid('sf-row'))
const names = await rows.evaluateAll(els => els.slice(0, 2).map(e => e.querySelector('.nm').textContent))
expect(names[0] === bob.name && names[1] === ann.name, `the newest on top: ${names}`)
expect(await rows.nth(0).locator(tid('sf-row-new')).count() === 1 && await rows.nth(1).locator(tid('sf-row-new')).count() === 1, 'the two are marked 新')
expect(await rows.nth(0).getAttribute('data-source') === 'post' && await rows.nth(1).getAttribute('data-source') === 'store', 'each line says where they followed')
expect(await owner.locator(tid('sf-row'), { hasText: cat.name }).count() === 0, 'Cat, who let go, is not in the list')
const whole = await owner.locator(tid('store-fans')).innerText()
expect(!/\+?63\d{9,}|09\d{9}/.test(whole) && whole.includes('没有手机号'), 'no phone number on the page, and it says so')
await owner.fill(tid('sf-q'), ann.name)
await owner.waitForFunction(sel => document.querySelectorAll(sel).length === 1, tid('sf-row'))
expect((await rows.first().innerText()).includes(ann.name), 'looked for by name: Ann alone')
// her card, as the store sees a customer
await rows.first().locator(tid('sf-card')).click()
await owner.waitForSelector(tid('customer-card'))
await owner.waitForSelector(tid('cc-facts'))
const card = await owner.locator(tid('customer-card')).innerText()
expect(card.includes(ann.name) && !/尾号/.test(card), `her card, with nothing of her number: ${card}`)
await shot(owner, 'sf-03-card')
await owner.click(tid('cc-close'))
await owner.fill(tid('sf-q'), '')
await owner.waitForFunction(sel => document.querySelectorAll(sel).length >= 2, tid('sf-row'))
step('the tab 粉丝: the numbers, the lines with a tooltip and a table, where they followed, the list with no phone, the search and a card')

// ---- read once, nothing is new the next time ----
await owner.reload()
await owner.waitForSelector(tid('sf-stats'))
expect(await owner.locator(tid('sf-row-new')).count() === 0 && await owner.locator(tid('posts-fans-dot')).count() === 0, 'the next reading has nothing new')
// writing a post says who will see it
await owner.click(tid('post-new'))
await owner.waitForSelector(tid('pc-fans'))
const hint = await owner.locator(tid('pc-fans')).innerText()
expect(hint.includes(`粉丝 ${(before.followers + 2).toLocaleString()} 人会在“关注”里看到这条`), `the hint over the buttons: ${hint}`)
await shot(owner, 'sf-04-compose')
step('read, nothing is new; writing a post says how many followers will see it')

// ---- a phone ----
const small = await open(phoneSize)
await login(small, 'owner1')
await small.goto(BASE + '/merchant/posts?tab=fans')
await small.waitForSelector(tid('sf-row'))
const wide = await small.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
expect(wide <= 1, `nothing sticks out on a phone: ${wide}px`)
await shot(small, 'sf-05-phone')
step('on a phone the list is one column')

// the two let go again: the demo store is as it was
await api(ann.p, 'DELETE', '/customer/favorites/makati', {})
await api(bob.p, 'DELETE', '/customer/favorites/makati', {})
expect((await fans()).followers === before.followers, 'the demo store has its followers of before')

expect(errors.length === 0, `no errors in the pages: ${errors.join(' | ')}`)
await browser.close()
console.log('follow-fans: all good')
})().catch(e => { console.error(e); process.exit(1) })
