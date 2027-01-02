// The plaza in a real browser (docs/FEED_PLAZA_DESIGN.md, second batch): the
// platform opens the Philippines to customers and turns the city on; the
// owner's post goes "also to the plaza"; a customer with a finished order
// writes in the plaza with a picture, the store tagged and what they had
// ("同款"), through the community gate; a new customer's first post waits for
// the platform, which lets it out; somebody else chooses the city, finds the
// card, opens the post and the writer's page; the writer hides the page, the
// other one blocks them and unblocks again; the platform's emergency switch
// makes the plaza read-only and is turned off again. Third batch: the owner
// has the text written ("帮我写", a stand-in model); the customer's finished
// order says "晒一晒", which opens the writing with the store and what they
// had chosen; the owner's list counts who saw the post; the platform's
// "社区总览" lists the city.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a picture drawn in the page, different every run (the same picture twice
// in a day reads as copying, §12.3)
async function picture(page) {
  const b64 = await page.evaluate((seed) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = '#8a1f1f'; g.fillRect(0, 0, 480, 600)
    for (let i = 0; i < 12; i++) { g.fillStyle = `hsl(${(seed * 37 + i * 53) % 360} 70% 60%)`; g.fillRect((seed * 13 + i * 71) % 400, (seed * 7 + i * 97) % 520, 80, 80) }
    return c.toDataURL('image/png').split(',')[1]
  }, stamp)
  return { name: 'lunch.png', mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}

// ---- the platform opens the country and the city ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
// and the owner's ten posts a day are not used up by runs earlier today
// "帮我写" with the stand-in model, which writes the owner's words back
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false, brand_posts_day: 100, ai_write_model: 'stub', ai_write_day: 30 })
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza, made from the stores\' addresses')

await admin.goto(BASE + '/admin/community/plazas')
await admin.waitForSelector(tid('community-plazas'))
const ph = admin.locator(`${tid('cyp-country')}[data-cc=PH]`)
await ph.locator('select').selectOption('open')
await ph.locator(tid('cyp-country-save')).click()
await admin.waitForSelector(tid('cyp-note'))
const city = admin.locator(`${tid('cyp-city')}[data-id="${makati.id}"]`)
await city.locator(tid('cyp-open')).selectOption('on')
await city.locator('.tag.ok').waitFor()
await shot(admin, 'pz-01-admin-cities')
step(`the platform opens the Philippines to customers and turns Makati (#${makati.id}) on`)

// ---- the city's circle (docs/PLAZA_RADIUS_DESIGN.md §5, §11) ----
// Pasay, 3 km off, went into Makati by itself
expect(await city.locator(`${tid('cyp-place')}[data-auto]`, { hasText: 'Pasay' }).count() === 1, 'Pasay merged into Makati by itself')
expect((await city.locator(tid('cyp-reach')).innerText()).includes('100'), 'Makati reads 100 km around it')
async function reach(km) {
  await city.locator(tid('cyp-circle')).click()
  await admin.waitForSelector(tid('cyp-circle-sheet'))
  await admin.fill(tid('cyp-radius'), km)
  await admin.click(tid('cyp-circle-save'))
  await admin.waitForSelector(tid('cyp-circle-sheet'), { state: 'detached' })
  await city.locator(tid('cyp-reach'), { hasText: `${km || 100} ` }).waitFor()
}
await reach('80')
await shot(admin, 'pz-01b-admin-circle')
await reach('')
step('Pasay went into Makati by itself; the platform sets its reach and gives it back to the country\'s 100 km')

// ---- the owner's post goes to the plaza as well ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
await owner.goto(BASE + '/merchant/posts')
await owner.click(tid('post-new'))
await owner.waitForSelector(tid('post-compose'))
expect(await owner.isChecked(tid('pc-plaza')), '"also to the plaza" is ticked to begin with')
await owner.click(tid('pc-ai-open'))
await owner.fill(tid('pc-ai-hint'), '卤肉饭加量')
await owner.click(tid('pc-ai-write'))
await owner.waitForFunction(() => document.querySelector('[data-testid=pc-text]')?.value.includes('欢迎来店里尝尝'))
expect((await owner.inputValue(tid('pc-text'))).includes('卤肉饭加量'), '"帮我写" puts a text with the owner\'s words in the box')
await shot(owner, 'pz-00-ai-write')
step('"帮我写" writes the text from a few words, into the box to change')
await owner.fill(tid('pc-text'), `今天的卤肉饭加量不加价 店${stamp}`)
await owner.click(tid('pc-publish'))
const srow = owner.locator(tid('store-post'), { hasText: `店${stamp}` })
await srow.or(owner.locator(tid('pc-error'))).first().waitFor()
if (await owner.locator(tid('pc-error')).count()) throw new Error(`the store's post: ${await owner.locator(tid('pc-error')).innerText()}`)
const storePost = Number(await srow.getAttribute('data-id'))
let inPlaza = await srow.locator(tid('post-plaza')).getAttribute('data-plaza')
if (inPlaza === 'held') {
  // a new store's posts are looked at before they go to the plaza (§12.6)
  await admin.goto(BASE + '/admin/community')
  const k = admin.locator(tid('cyq-case'), { hasText: `店${stamp}` })
  await k.waitFor()
  await k.click()
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await k.waitFor({ state: 'detached' })
  await owner.reload()
  await srow.waitFor()
  inPlaza = await srow.locator(tid('post-plaza')).getAttribute('data-plaza')
}
// one post a day from each branch goes to the plaza: a run earlier today took it
expect(inPlaza === 'in' || inPlaza === 'out', `the store's post: ${inPlaza}`)
step(`the owner posts #${storePost} "also to the plaza": ${inPlaza === 'in' ? 'in the plaza' : 'not today, one a day is in already'}`)

// ---- a customer with a finished order ----
// numbers start again each business day: a run past midnight (Manila) finds
// yesterday's Hippo-1 too, so the newest one with the number is this one
const deskOrder = async (no) => {
  const all = []
  for (const scope of ['active', 'history']) {
    const l = await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)
    all.push(...l.orders.filter(x => x.public_no === no))
  }
  if (!all.length) throw new Error(`order ${no} is not on the desk`)
  return all.reduce((a, b) => (b.id > a.id ? b : a))
}
async function finish(no) {
  let o = await deskOrder(no)
  o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
  o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
}
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '周先生')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
await finish((await cust.locator(tid('order-no')).innerText()).trim())
const orderPage = cust.url()
await cust.reload()
await cust.waitForSelector(tid('order-share'))
await shot(cust, 'pz-01b-share')
step('the finished order says "晒一晒"')

await cust.goto(BASE + '/plaza')
await cust.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
expect((await cust.locator(tid('plaza-city')).innerText()).includes('Makati'), 'the plaza opens where they ordered')
await cust.click(tid('plaza-city'))
await cust.waitForSelector(tid('plaza-cities'))
expect(await cust.locator(`${tid('city')}[data-id="${makati.id}"] .ok`).count() === 1, 'Makati is ticked')
expect((await cust.locator(tid('cities-now')).innerText()).includes('Makati'), 'and is what is looked at, over the countries, provinces and cities')
await shot(cust, 'pz-02-cities')
// Pasay is in the same city of the plaza: found by its name and chosen, the
// plaza is the same and goes by that name, after a reload too (PLAZA_RADIUS_DESIGN §14.4)
await cust.fill(tid('cities-search'), 'pasa')
await cust.click(`${tid('cities-hits')} ${tid('city')}[data-city="Pasay"]`)
await cust.waitForSelector(tid('plaza-cities'), { state: 'detached' })
await cust.reload()
await cust.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
expect((await cust.locator(tid('plaza-city')).innerText()).includes('Pasay'), 'the city chosen is the one it says')
await cust.click(tid('plaza-city'))
await cust.click(`${tid('city')}[data-city="Makati"]:not(:has(.ok))`)
await cust.waitForSelector(tid('plaza-cities'), { state: 'detached' })
expect((await cust.locator(tid('plaza-city')).innerText()).includes('Makati'), 'back to Makati')
step('the plaza opens in the city of their last order; the city sheet lists it ticked, finds Pasay and goes by its name')

// ---- writing: a picture, the store, what they had; the gate the first time ----
// "晒一晒" on the order: the store and what they had are chosen already
await cust.goto(orderPage)
await cust.click(tid('order-share-go'))
await cust.waitForURL('**/plaza/write**')
await cust.waitForSelector(tid('compose-body'))
await cust.waitForSelector(`${tid('compose-same')} button.on`)
await cust.fill(tid('compose-body'), `卤肉饭真的香，肉很入味 e2e${stamp}`)
await cust.setInputFiles(tid('compose-file'), await picture(cust))
await cust.waitForSelector(`${tid('compose-photo')}:not([data-busy])`)
await cust.click('[data-topic=show]')
const to = await cust.locator(tid('compose-to')).innerText()
expect(to.includes('Makati') && to.includes('100'), `it shows in the store's city and 100 km around it: ${to}`)
await shot(cust, 'pz-03-compose')
await cust.click(tid('compose-publish'))
await cust.waitForSelector(tid('community-gate'))
await cust.check(tid('gate-age'))
await cust.check(tid('gate-rules'))
await cust.fill(tid('gate-name'), `阿周${stamp}`)
await cust.click(tid('gate-ok'))
await cust.waitForURL(/\/p\/\d+$/)
const postId = Number(new URL(cust.url()).pathname.split('/').pop())
let mine = await api(cust, 'GET', `/posts/${postId}`)
expect(mine.tag && mine.tag.store.name, 'the store is tagged')
expect(mine.tag.items.length === 1, 'with what they had')
step(`from "晒一晒", a customer writes #${postId} with a picture, the store and "同款", joining the community on the way`)

if (mine.status !== 'published') {
  // a new customer's first posts are looked at first (§12.2)
  await cust.waitForSelector(tid('post-checking'))
  await shot(cust, 'pz-04-held')
  await admin.goto(BASE + '/admin/community')
  const k = admin.locator(tid('cyq-case'), { hasText: `e2e${stamp}` })
  await k.waitFor()
  await k.click()
  await admin.waitForSelector(`${tid('cyq-body')}:has-text("e2e${stamp}")`)
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await k.waitFor({ state: 'detached' })
  mine = await api(cust, 'GET', `/posts/${postId}`)
  expect(mine.status === 'published', `let out: ${mine.status}`)
  step('a new customer\'s first post waits; the platform lets it out')
}
await cust.reload()
await cust.waitForSelector(tid('post-tag'))
expect(!(await cust.locator(tid('post-checking')).count()), 'no longer waiting')
expect(await cust.locator(`${tid('post-same')} ${tid('same-go')}`).count() === 1, '"同款" under the post')
await shot(cust, 'pz-05-detail')
const handle = mine.author.handle
expect(handle, 'the writer has a handle')

// ---- somebody else finds it ----
const other = await open({ width: 390, height: 844 })
await other.goto(BASE + `/account/login?next=${encodeURIComponent('/plaza')}`)
await other.fill(tid('login-phone'), phone())
await other.check(tid('login-agree'))
await other.click(tid('login-send'))
await other.waitForURL('**/plaza')
await other.waitForSelector(tid('plaza'))
// the page either opens the city list itself or settles on a city once the
// list has loaded; decide only after one of the two
await other.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
if (!(await other.locator(tid('plaza-cities')).count())) await other.click(tid('plaza-city'))
await other.click(`${tid('city')}[data-id="${makati.id}"]`)
await other.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
await other.click('[data-tab=new]')
const card = other.locator(`${tid('plaza-card')}[data-id="${postId}"]`)
await card.waitFor()
expect(await card.locator(tid('card-ordered')).count() === 1, '"已下单 · 店名" on the card')
expect((await card.locator(tid('card-where')).innerText()).includes('Makati'), 'the card says where it is (docs/PLAZA_RADIUS_DESIGN.md §6.3)')
await card.locator('.cv img').evaluate(img => img.complete ? null : new Promise(r => { img.onload = img.onerror = r }))
expect(await card.locator('.cv img').evaluate(img => img.naturalWidth) > 0, 'the picture shows')
if (inPlaza === 'in') expect(await other.locator(`${tid('plaza-card')}[data-id="${storePost}"][data-kind=brand]`).count() === 1, 'the store\'s post among them')
await shot(other, 'pz-06-plaza')
step('somebody else chooses Makati and finds the card with "已下单" and where it is' + (inPlaza === 'in' ? ', the store\'s post among them' : ''))

await card.click()
await other.waitForURL(`**/p/${postId}?from=plaza`)
await other.waitForSelector(tid('post-same'))
await other.click(tid('post-author'))
await other.waitForURL(`**/u/${handle}`)
await other.waitForSelector(tid('person-page'))
expect((await other.locator(tid('person-name')).innerText()).includes(`阿周${stamp}`), 'their name')
await other.locator(`${tid('person-post')}`).first().waitFor()
await shot(other, 'pz-07-person')
step('the post opens with "同款"; the writer\'s name leads to their page with the post')

// ---- what the store's post brought: somebody saw it on the store's page ----
await other.goto(BASE + '/s/makati')
await other.click(tid('tab-feed'))
const seen = other.locator(`${tid('post')}[data-id="${storePost}"]`)
await seen.waitFor()
await seen.scrollIntoViewIfNeeded()
await other.waitForTimeout(5000) // a second on the screen, then the marks go out a few seconds later
await owner.goto(BASE + '/merchant/posts')
const stats = owner.locator(`${tid('store-post')}[data-id="${storePost}"] ${tid('post-stats')}`)
await stats.waitFor()
expect(Number(await stats.getAttribute('data-views')) >= 1, 'the owner sees that somebody saw the post')
expect(Number(await owner.locator(tid('posts-week-views')).innerText()) >= 1, 'and in the week\'s numbers')
await shot(owner, 'pz-07b-stats')
step('the owner\'s list counts who saw the post, and the week sums it up')

// ---- the writer hides their page ----
await cust.goto(BASE + '/me/privacy')
await cust.click('[data-v=self]')
await cust.waitForSelector(tid('privacy-saved'))
await other.goto(BASE + `/u/${handle}`)
await other.waitForSelector(tid('person-hidden'))
expect(!(await other.locator(tid('person-post')).count()), 'nothing listed')
await shot(other, 'pz-08-hidden')
const single = await other.request.fetch(`${BASE}/api/v1/posts/${postId}`)
expect(single.ok(), 'a single post in the plaza can still be seen')
await cust.waitForSelector(tid('privacy-saved'), { state: 'detached' })
await cust.click('[data-v=all]')
await cust.waitForSelector(tid('privacy-saved'))
step('"仅自己": the page shows only the name, the post itself still opens; back to everyone')

// ---- blocking, and unblocking ----
await other.reload()
await other.waitForSelector(tid('person-more'))
await other.click(tid('person-more'))
await other.click(tid('person-block'))
await other.waitForSelector(tid('person-blocked'))
await other.goto(BASE + '/plaza')
await other.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
await other.click('[data-tab=new]')
await other.waitForTimeout(600)
expect(!(await other.locator(`${tid('plaza-card')}[data-id="${postId}"]`).count()), 'a blocked writer\'s posts are gone')
await other.goto(BASE + '/me/blocks')
const blk = other.locator(tid('blocks-people'))
await blk.locator(tid('unblock')).first().waitFor()
await shot(other, 'pz-09-blocks')
await blk.locator(tid('unblock')).first().click()
await blk.locator(tid('unblock')).waitFor({ state: 'detached' })
step('blocking them takes their posts away; "黑名单" undoes it')

// ---- the emergency switch ----
await admin.goto(BASE + '/admin/community/plazas')
await admin.click(tid('cyp-pause-on'))
await admin.waitForSelector(tid('community-paused-bar'))
await shot(admin, 'pz-10-switch')
await cust.goto(BASE + '/plaza')
await cust.waitForSelector(tid('plaza-banner'))
expect((await cust.locator(tid('plaza-banner')).innerText()).includes('只能看'), 'read-only everywhere')
const r = await cust.request.fetch(`${BASE}/api/v1/customer/posts`, { method: 'POST', data: { body: 'x', topic: 'show' }, headers: { 'X-Requested-With': 'e2e' } })
const rj = await r.json().catch(() => ({}))
expect(r.status() === 403 && rj.error?.code === 'COMMUNITY_PAUSED', `writing is turned away: ${r.status()} ${JSON.stringify(rj)}`)
await admin.click(tid('cyp-pause-off'))
await admin.waitForSelector(tid('community-paused-bar'), { state: 'detached' })
step('the emergency switch makes the community read-only; off again')

// ---- the platform's month ----
await admin.goto(BASE + '/admin/community/overview')
await admin.waitForSelector(tid('cyo-counts'))
await admin.locator(`${tid('cyo-city')}[data-id="${makati.id}"]`).waitFor()
expect(Number(await admin.locator(tid('cyo-posts')).innerText()) >= 2, 'the month counts the posts')
await shot(admin, 'pz-11-overview')
step('"社区总览" counts the month and lists Makati')

// clean up: the posts go; the country and the city as they were
await api(cust, 'DELETE', `/customer/posts/${postId}`)
await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${storePost}`)
await api(admin, 'PUT', `/admin/community/countries/PH`, { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, paused: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plaza: all good')
})().catch(e => { console.error(e); process.exit(1) })
