// 广场推荐 第二批下① (docs/PLAZA_RECO_DESIGN.md §10.7, §11): the writer's side
// and "更多推荐". A customer writes in Makati with "只给附近的人看" on: the page
// says what the switch does, the post says so to its writer alone, and 社区记录
// says why it stays ("这条你选了“只给附近的人看”") and that it is shown to its
// first readers ("已经有 0 人看到，目标是发出 24 小时内 50 人"). Two readers of
// Makati meet it: "已经有 2 人看到". The writer takes the choice back on the
// edit page, and the line is gone. 隐私设置 has the switch under its new name,
// "让更远的地方看到我的动态", and the platform's city list "接收外面的内容".
// Under the post's comments is "更多推荐": a visitor not signed in gets ten
// cards and "登录看更多", which leads to the sign-in and back; a customer
// signed in gets more as the page is scrolled; a card opens its post, which
// has a list of its own. On a computer the list is under the post's two halves.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-writer.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing several people would use one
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
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}
const phoneSize = { width: 390, height: 844 }

// ---- the platform: customers write at once ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0,
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
// the city's switch under its new name (RC17)
await admin.goto(BASE + '/admin/community/plazas')
await admin.waitForSelector(tid('cyp-heat-in'))
const cityRow = await admin.locator('label.heatin').first().innerText()
expect(cityRow.includes('接收外面的内容') && !cityRow.includes('外地热门'), `the city's switch reads: ${cityRow}`)
step(`customers may write in Makati (#${makati.id}); the city's switch reads "接收外面的内容"`)

// ---- the writer: "只给附近的人看" on the page where a post is written ----
const writer = await customer(phoneSize, `阿宁${stamp}`)
await writer.goto(BASE + `/plaza/write?city=${makati.id}`)
await writer.waitForSelector(tid('compose-body'))
const body = `巷子里新开的糖水铺，芋圆很糯 写${stamp}`
await writer.fill(tid('compose-body'), body)
await writer.click('[data-topic=show]')
await writer.waitForSelector(tid('compose-near'))
expect(!(await writer.isChecked(tid('compose-near-only'))), '"只给附近的人看" is off to begin with')
let note = await writer.locator(tid('compose-near')).innerText()
expect(note.includes('只给附近的人看') && note.includes('先给附近的人看；大家喜欢的话，会给更远的人看'), `the switch and what it says: ${note}`)
await writer.check(tid('compose-near-only'))
note = await writer.locator(tid('compose-near-note')).innerText()
expect(note === '这条动态只在所在城市附近显示', `switched on, it says: ${note}`)
await writer.locator(tid('compose-near')).scrollIntoViewIfNeeded()
await shot(writer, 'writer-01-compose')
await writer.click(tid('compose-publish'))
await writer.waitForURL(u => /^\/p\/\d+$/.test(u.pathname))
const postId = Number(new URL(writer.url()).pathname.split('/').pop())
let mine = await api(writer, 'GET', `/posts/${postId}`)
expect(mine.status === 'published' && mine.near_only === true, `the writer's own says it stays near: ${mine.status} ${mine.near_only}`)
step(`the page says what the switch does; switched on, the post (#${postId}) is kept near`)

// ---- 社区记录: why it stays, and its first readers ----
const record = async () => {
  await writer.goto(BASE + '/me/community')
  await writer.waitForSelector(`${tid('my-heat-post')}[data-id="${postId}"]`)
  return writer.locator(`${tid('my-heat-post')}[data-id="${postId}"]`)
}
let row = await record()
expect((await row.locator(tid('my-heat-note')).getAttribute('data-stay')) === 'near', 'the record says it stays near')
expect((await row.locator(tid('my-heat-note')).innerText()) === '这条你选了“只给附近的人看”', `why it stays: ${await row.locator(tid('my-heat-note')).innerText()}`)
let trial = await row.locator(tid('my-heat-trial')).innerText()
expect(trial === '正在给第一批读者看：已经有 0 人看到，目标是发出 24 小时内 50 人', `its first readers: ${trial}`)
expect(await row.locator(tid('my-heat-seen')).count() === 0, 'nobody met it yet: no line of who did')
// two readers of Makati meet it in the plaza; a reader is not told it is kept near
const readers = []
for (const name of ['小林', '小赵']) {
  const r = await customer(phoneSize, `${name}${stamp}`)
  await api(r, 'POST', '/posts/events', { city: makati.id, events: [{ id: postId, k: 'view', src: 'plaza' }] })
  readers.push(r)
}
const theirs = await api(readers[0], 'GET', `/posts/${postId}`)
expect(theirs.near_only === undefined, `a reader is not told: ${theirs.near_only}`)
row = await record()
trial = await row.locator(tid('my-heat-trial')).innerText()
expect(trial === '正在给第一批读者看：已经有 2 人看到，目标是发出 24 小时内 50 人', `two met it: ${trial}`)
expect((await row.locator(tid('my-heat-trial')).getAttribute('data-seen')) === '2', 'two people')
await row.scrollIntoViewIfNeeded()
await shot(writer, 'writer-02-record')
step('社区记录: "这条你选了“只给附近的人看”", and its first readers, 0 then 2 of 50 in 24 hours')

// ---- the choice taken back on the edit page ----
await writer.goto(BASE + `/plaza/edit/${postId}`)
await writer.waitForSelector(tid('compose-near-only'))
await writer.waitForFunction(sel => document.querySelector(sel)?.checked === true, tid('compose-near-only'))
await writer.uncheck(tid('compose-near-only'))
await writer.click(tid('compose-publish'))
await writer.waitForURL(u => u.pathname === `/p/${postId}`)
mine = await api(writer, 'GET', `/posts/${postId}`)
expect(mine.near_only === undefined && mine.body === body, `taken back: ${mine.near_only}`)
row = await record()
expect(await row.locator(`${tid('my-heat-note')}[data-stay]`).count() === 0, 'the record no longer says it stays')
// the switch for all of one's posts, under its new name (RC6)
await writer.goto(BASE + '/me/privacy')
await writer.waitForSelector(tid('privacy-far'))
const far = await writer.locator('label.sw', { has: writer.locator(tid('privacy-far')) }).innerText()
expect(far.includes('让更远的地方看到我的动态') && far.includes('只在所在的城市附近显示'), `隐私设置: ${far}`)
expect(await writer.isChecked(tid('privacy-far')), 'it is on unless they say no')
step('taken back on the edit page, the record says so no more; 隐私设置 has "让更远的地方看到我的动态"')

// ---- "更多推荐": twelve posts of three others beside it in Makati ----
let wrote = 0
// (a letter, not a number, after the stamp: five digits, a dash and two more read as a phone number)
const write = (p, text) => api(p, 'POST', '/customer/posts', { body: `${text} 写${stamp}${String.fromCharCode(97 + wrote++)}`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, anyway: true })
const made = []
for (const [i, r] of [readers[0], readers[1], await customer(phoneSize, `小孙${stamp}`)].entries()) {
  for (let k = 0; k < 4; k++) made.push({ by: r, post: await write(r, ['楼下的肠粉摊又排队了', '周末去了新开的书店', '菜市场今天的芒果很甜'][i]) })
}
expect(made.every(m => m.post.status === 'published'), 'the twelve posts are out')
// not signed in: ten, and "登录看更多"
const visitor = await open(phoneSize)
await visitor.goto(BASE + `/p/${postId}`)
await visitor.waitForSelector(`${tid('more-posts')}[data-n="10"]`)
expect(await visitor.locator(`${tid('more-posts')} h3`).innerText() === '更多推荐', 'its title')
expect(await visitor.locator(`${tid('more-posts')} ${tid('plaza-card')}`).count() === 10, 'ten cards, not signed in')
expect(await visitor.locator(`${tid('more-posts')} ${tid('plaza-card')}[data-id="${postId}"]`).count() === 0, 'the post itself is not among them')
await visitor.locator(tid('more-posts-login')).scrollIntoViewIfNeeded()
expect((await visitor.locator(tid('more-posts-login')).innerText()).includes('登录看更多'), '"登录看更多" under the ten')
await visitor.waitForTimeout(600)
expect(await visitor.locator(`${tid('more-posts')} ${tid('plaza-card')}`).count() === 10, 'scrolled to the end, still ten')
await shot(visitor, 'writer-03-more-login')
await visitor.click(tid('more-posts-login-go'))
await visitor.waitForURL(u => u.pathname === '/account/login' && u.searchParams.get('next') === `/p/${postId}`)
step('"更多推荐" under the post: a visitor gets ten cards and "登录看更多", which leads to the sign-in and back to the post')

// signed in: more as the page is scrolled; a card opens its post, with a list of its own
const reader = readers[0]
await reader.goto(BASE + `/p/${postId}`)
// (ten at first; more may have come already where the end of the list is on the screen)
const atLeast = (p, n) => p.waitForFunction(([sel, least]) => Number(document.querySelector(sel)?.getAttribute('data-n')) >= least, [tid('more-posts'), n], { timeout: 15000 })
await atLeast(reader, 10)
await reader.locator(tid('more-posts')).scrollIntoViewIfNeeded()
await shot(reader, 'writer-04-more')
await reader.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
await atLeast(reader, 11)
expect(await reader.locator(tid('more-posts-login')).count() === 0, 'nobody signed in is asked to sign in')
const cards = reader.locator(`${tid('more-posts')} ${tid('plaza-card')}`)
const ids = await cards.evaluateAll(els => els.map(e => Number(e.getAttribute('data-id'))))
expect(new Set(ids).size === ids.length && !ids.includes(postId), `no card twice, nor the post itself: ${ids}`)
// a card whose post carries a directory entry or a meetup opens that page
// instead (another script of this run leaves such a post in the city): the
// first that opens its own post is taken
const hrefs = await cards.evaluateAll(els => els.map(e => (e.getAttribute('href') || '').split('?')[0]))
const at = ids.findIndex((id, i) => hrefs[i] === `/p/${id}`)
expect(at >= 0, `a card of the list opens its post: ${hrefs}`)
const next = ids[at]
await cards.nth(at).click()
await reader.waitForURL(u => u.pathname === `/p/${next}`)
await reader.waitForSelector(`${tid('more-posts')}:not([data-n="0"])`)
const nextIds = await reader.locator(`${tid('more-posts')} ${tid('plaza-card')}`).evaluateAll(els => els.map(e => Number(e.getAttribute('data-id'))))
expect(!nextIds.includes(next), `the list of the post opened does not have that post: ${nextIds}`)
// what the reader opened is not recommended to them again (RC52): back on the first post, that card is gone
await reader.waitForResponse(r => r.url().includes('/posts/events') && (r.request().postData() || '').includes('"open"'), { timeout: 20000 }).catch(() => null)
const again = await api(reader, 'GET', `/posts/${postId}/more`)
expect(!again.posts.some(p => p.id === next), `opened, it is not recommended again: ${again.posts.map(p => p.id)}`)
step(`signed in, more comes with scrolling (${ids.length} cards); a card opens its post (#${next}), which has its own list and is not recommended again`)

// ---- on a computer: under the post's two halves ----
const desk = await customer({ width: 1440, height: 900 }, `小钱${stamp}`)
await desk.goto(BASE + `/p/${postId}`)
await desk.waitForSelector(tid('post-panes'))
await atLeast(desk, 10)
const box = await desk.locator(tid('more-posts')).boundingBox()
const panes = await desk.locator(tid('post-panes')).boundingBox()
expect(box && panes && box.y >= panes.y + panes.height && box.x >= 0 && box.x + box.width <= 1440, `the list is under the post, within the page: ${JSON.stringify(box)}`)
const perRow = await desk.locator(`${tid('more-posts')} ${tid('plaza-cards')} > *`).count()
expect(perRow >= 4, `four or five in a row on a computer: ${perRow}`)
await desk.locator(tid('more-posts')).scrollIntoViewIfNeeded()
await shot(desk, 'writer-05-more-pc')
step(`on a computer "更多推荐" is under the post's two halves, ${perRow} in a row`)

// ---- everything back ----
for (const m of made) await api(m.by, 'DELETE', `/customer/posts/${m.post.id}`)
await api(writer, 'DELETE', `/customer/posts/${postId}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode ?? 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
expect(errors.length === 0, 'no errors on the pages:\n' + errors.join('\n'))
console.log('plaza-writer: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
