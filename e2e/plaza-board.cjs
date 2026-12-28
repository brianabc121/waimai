// 广场推荐 第二批下② (docs/PLAZA_RECO_DESIGN.md §11, §12.1): where a post was
// seen, the platform's 总览 and what a store reads source by source.
// Three customers write in Makati. A reader opens Makati's 推荐: the page tells
// the server each card it showed with the place the list gave it (rec:…), and
// the post she opens with the same place. A second reader looks under 附近:
// near. The platform's 推荐和热度 opens on 总览: one more reader of 推荐, as many
// more posts seen as the page told, one more opened; where they come from adds
// up to what was seen; Makati has its line; 重新算 works it out again, and
// ?tab=rules still opens the rules. A store's post met in 推荐 (opened, to the
// store), under 附近 and on the store's page reads so under 按来源看 in the
// store's list.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-board.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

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
const api = async (page, method, path, data) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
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

// ---- the platform: customers write at once, in Makati ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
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
const here = (await api(admin, 'GET', '/plaza/cities')).countries.flatMap(c => c.cities).find(c => c.id === makati.id)
expect(here && here.slug, `Makati has an address in the plaza: ${JSON.stringify(here)}`)
const herePath = `/plaza/ph/${here.slug}`

// ---- three posts of Makati's own, each by its own writer ----
let wrote = 0
const write = (p, body) => api(p, 'POST', '/customer/posts', { body: `${body} 览${stamp}第${++wrote}条`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, anyway: true })
const posts = []
for (const [name, body] of [['阿宝', '街角的蛋挞刚出炉，酥皮很脆'], ['阿丁', '周末市集的手冲咖啡摊又来了'], ['阿青', '楼下新开的越南粉，汤头清甜']]) {
  const w = await customer(phoneSize, `${name}${stamp}`)
  const made = await write(w, body)
  expect(made.status === 'published', `${name}'s post is out: ${made.status}`)
  posts.push(made.id)
  await w.context().close()
}
step(`three posts in Makati (#${posts.join(', #')})`)

// ---- the board before anybody reads ----
const board = () => api(admin, 'GET', '/admin/community/reco/board?country=PH&fresh=1')
const b0 = await board()
expect(b0.country === 'PH' && b0.days === 7 && b0.countries.includes('PH'), `the board of the Philippines: ${b0.country} ${b0.days} ${b0.countries}`)

// ---- a reader of Makati: 推荐. The page says where each card was ----
// what the page tells the server, as it goes
const told = (p) => { const list = []; p.on('request', r => { if (r.method() === 'POST' && r.url().endsWith('/api/v1/posts/events')) list.push(...(r.postDataJSON()?.events ?? [])) }); return list }
const ann = await customer(phoneSize, `读者甲${stamp}`)
const annTold = told(ann)
const sent = (p, k) => p.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/api/v1/posts/events') && r.ok() &&
  (r.request().postDataJSON()?.events ?? []).some(e => e.k === k), { timeout: 20000 })
let wait = sent(ann, 'view')
await ann.goto(BASE + herePath)
await ann.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
await ann.waitForSelector(tid('plaza-card'))
expect(await ann.locator('[data-tab=rec]').getAttribute('aria-selected') === 'true', '推荐 is what the plaza opens on')
await wait
const recVia = /^rec:(city|follow|hot|country|world|trial)$/
const views = annTold.filter(e => e.k === 'view')
expect(views.length >= 1 && views.every(e => (e.src === 'plaza' || e.src === 'mix') && recVia.test(e.via ?? '')),
  `each card seen in 推荐 is told with its place: ${JSON.stringify(views)}`)
// she opens the first card she saw
const first = views[0]
wait = sent(ann, 'open')
await ann.click(`${tid('plaza-card')}[data-id="${first.id}"]`)
await ann.waitForURL(u => /^\/p\/\d+$/.test(u.pathname))
await wait
const opened = annTold.filter(e => e.k === 'open')
expect(opened.length === 1 && opened[0].id === first.id && opened[0].via === first.via, `the post she opens is told with the same place: ${JSON.stringify(opened)} (seen as ${first.via})`)
// (under the post she opened is 更多推荐, whose cards are told as more: not 推荐's)
const seenInRec = new Set(annTold.filter(e => e.k === 'view' && recVia.test(e.via ?? '')).map(e => e.id)).size
step(`a reader of Makati sees ${seenInRec} posts in 推荐, each told with its place (${[...new Set(views.map(e => e.via))].join(', ')}), and opens #${first.id}`)

// ---- a second reader looks under 附近 ----
const ben = await customer(phoneSize, `读者乙${stamp}`)
const benTold = told(ben)
await ben.goto(BASE + herePath)
await ben.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
// straight to 附近, before a card of 推荐 has been a second on the screen
wait = sent(ben, 'view')
await ben.click('[data-tab=new]')
await ben.waitForSelector(tid('plaza-sort'))
await ben.waitForSelector(tid('plaza-card'))
await wait
const nearViews = benTold.filter(e => e.k === 'view' && e.via === 'near')
expect(nearViews.length >= 1, `what he sees under 附近 is told as near: ${JSON.stringify(benTold)}`)
const benRec = new Set(benTold.filter(e => e.k === 'view' && recVia.test(e.via ?? '')).map(e => e.id)).size
step(`a second reader sees ${new Set(nearViews.map(e => e.id)).size} posts under 附近, told as near`)

// ---- 总览: one more reader of 推荐, what she saw and opened ----
const b1 = await board()
const readersMore = 1 + (benRec ? 1 : 0)
expect(b1.now.readers - b0.now.readers === readersMore, `readers of 推荐: ${b0.now.readers} → ${b1.now.readers}, want ${readersMore} more`)
expect(b1.now.views - b0.now.views === seenInRec + benRec, `seen in 推荐: ${b0.now.views} → ${b1.now.views}, want ${seenInRec + benRec} more`)
expect(b1.now.opens - b0.now.opens === 1, `opened: ${b0.now.opens} → ${b1.now.opens}, want 1 more`)
expect(b1.sources.reduce((s, x) => s + x.views, 0) === b1.now.views, `where they come from adds up to what was seen: ${JSON.stringify(b1.sources)} of ${b1.now.views}`)
expect(b1.sources.map(x => x.via).join() === 'city,follow,country,hot,world,trial,fresh,alike', `the places: ${b1.sources.map(x => x.via)}`)
expect(b1.now.writers - b0.now.writers === 0 && b1.now.writers >= 3, `who wrote: ${b1.now.writers} (the three of this script among them)`)
const line = b1.cities.find(c => c.id === makati.id)
expect(line && line.readers >= readersMore && line.posts >= 3 && line.views >= seenInRec && line.local <= line.views, `Makati's line: ${JSON.stringify(line)}`)

await admin.goto(BASE + '/admin/community/heat')
await admin.waitForSelector(tid('rb'))
expect(await admin.locator(`${tid('cyh-tab-board')}.on`).count() === 1, '推荐和热度 opens on 总览')
// Every country's list has Makati's line too, so its being there says nothing:
// the country's own numbers are waited for ("重新计算" is greyed while they are
// on their way). Read at once, the tiles were now and then still every
// country's, worked out up to an hour before (a run of main failed so).
const ofCountry = admin.waitForResponse(r => r.url().includes('/admin/community/reco/board') && r.url().includes('country=PH') && r.ok())
await admin.selectOption(tid('rb-country'), 'PH')
await ofCountry
await admin.waitForSelector(`${tid('rb-fresh')}:not([disabled])`)
await admin.waitForSelector(`${tid('rb-city')}[data-id="${makati.id}"]`)
const tile = (key) => admin.locator(`${tid('rb-tile')}[data-key=${key}]`)
expect(Number(await tile('readers').getAttribute('data-value')) === b1.now.readers, `the page's readers: ${await tile('readers').innerText()}`)
expect((await tile('readers').innerText()).includes('看“推荐”的人'), `the first number: ${await tile('readers').innerText()}`)
expect(Math.abs(Number(await tile('avg').getAttribute('data-value')) - b1.now.views / b1.now.readers) < 1e-9, `posts seen a reader: ${await tile('avg').innerText()}`)
expect(Math.abs(Number(await tile('open').getAttribute('data-value')) - b1.now.opens / b1.now.views * 100) < 1e-9, `opened in a hundred: ${await tile('open').innerText()}`)
expect(await admin.locator(tid('rb-tile')).count() === 7, 'seven numbers')
const cityRow = admin.locator(`${tid('rb-city')}[data-id="${makati.id}"]`)
expect(Number(await cityRow.getAttribute('data-readers')) === line.readers && Number(await cityRow.getAttribute('data-posts')) === line.posts &&
  (await cityRow.getAttribute('data-state')) === line.state, `Makati on the page: ${await cityRow.innerText()}`)
expect(await admin.locator(tid('rb-src')).count() === b1.sources.length, 'a bar for each place it comes from')
const cityBar = admin.locator(`${tid('rb-src')}[data-via=city]`)
expect(Number(await cityBar.getAttribute('data-views')) === b1.sources[0].views && (await cityBar.innerText()).includes('本城'), `the city's own: ${await cityBar.innerText()}`)
expect(await admin.locator(tid('rb-even')).count() === 1 && await admin.locator(`${tid('rb-cuts')}, ${tid('rb-cuts-none')}`).count() === 1, 'how evenly, and the thresholds')
await admin.waitForTimeout(300)
await admin.screenshot({ path: `${SHOTS}/board-01-overview.png`, fullPage: true })
// worked out again when asked
const again = admin.waitForResponse(r => r.url().includes('/admin/community/reco/board') && r.url().includes('fresh=1') && r.ok())
await admin.click(tid('rb-fresh'))
await again
// the rules are a tab away, and the page can be opened on them
await admin.click(tid('cyh-tab-rules'))
await admin.waitForSelector(tid('cyh-pt-like'))
expect(await admin.locator(tid('rb')).count() === 0, 'the rules, not the board')
await admin.goto(BASE + '/admin/community/heat?tab=rules')
await admin.waitForSelector(tid('cyh-pt-like'))
expect(await admin.locator(`${tid('cyh-tab-rules')}.on`).count() === 1, '?tab=rules opens the rules')
step(`总览: ${b1.now.readers} readers of 推荐 (${readersMore} more), ${b1.now.views} seen (${seenInRec + benRec} more), ${b1.now.opens} opened (1 more); Makati ${line.readers} readers, ${line.posts} new posts, ${line.state}`)

// ---- a store's post, source by source ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const storePost = (await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: `本周新品 椰香糯米糍 览${stamp}`, plaza: true })).ids[0]
const cara = await customer(phoneSize, `读者丙${stamp}`)
const ev = (k, src, via) => ({ id: storePost, k, src, via })
// met in 推荐 (opened, to the store), under 附近, and on the store's own page
await api(ann, 'POST', '/posts/events', { city: makati.id, events: [ev('view', 'plaza', 'rec:city'), ev('open', 'plaza', 'rec:city'), ev('enter', 'plaza', 'rec:city')] })
await api(ben, 'POST', '/posts/events', { city: makati.id, events: [ev('view', 'plaza', 'near')] })
await api(cara, 'POST', '/posts/events', { city: makati.id, events: [ev('view', 'store', '')] })
// seen again in 推荐 by the one who met it under 附近: his stays 附近's
await api(ben, 'POST', '/posts/events', { city: makati.id, events: [ev('view', 'plaza', 'rec:city')] })
await owner.goto(BASE + '/merchant/posts')
const srow = owner.locator(`${tid('store-post')}[data-id="${storePost}"]`)
await srow.waitFor()
expect(await srow.locator(tid('post-stats')).getAttribute('data-views') === '3', `three people met the store's post: ${await srow.locator(tid('post-stats')).innerText()}`)
await srow.locator(tid('post-sources-open')).click()
const table = srow.locator(tid('post-sources'))
await table.waitFor()
const rows = await table.locator('tbody tr').evaluateAll(trs => trs.map(tr => [tr.dataset.src, tr.dataset.views, tr.dataset.opens, tr.dataset.enters, tr.dataset.orders].join(' ')))
expect(rows.join(' | ') === 'rec 1 1 1 0 | near 1 0 0 0 | store 1 0 0 0', `source by source: ${rows.join(' | ')}`)
const words = await table.innerText()
expect(['来源', '推荐', '附近', '店铺页', '带来订单', '每个人每天按第一次看到这条动态的地方算'].every(w => words.includes(w)), `the table reads: ${words}`)
await srow.scrollIntoViewIfNeeded()
await shot(owner, 'board-02-store-sources')
step(`the store's post #${storePost}: 推荐 1 seen, 1 opened, 1 to the store; 附近 1; 店铺页 1`)

// ---- as it was ----
await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${storePost}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)

expect(errors.length === 0, `page errors: ${errors.join(' | ')}`)
await browser.close()
console.log('plaza-board: all good')

})().catch(e => { console.error(e); process.exit(1) })
