// 拼单发到广场 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §21, GC1–GC12): the store
// starts a run to an office lobby and, from its share sheet, posts it to the
// plaza with words written for it; somebody in Makati finds it under the
// plaza's topic 拼单 with its card, comments under it like under any post and
// goes from the card to the run's page, where she posts it herself too (once:
// the second time leads back to her post). Another starts a group order of
// her own on the store's page and, from its invitation, posts it with the
// warning of what people will see; a third finds it in the plaza, joins from
// its card under a name of his own. The link turned off, her card says so and
// leaves the topic; the run called off, its card reads ended and leaves it too.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-plaza.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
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
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data, headers = {}) => api(page, method, path, data, { 'X-Session': 'staff', ...headers })
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a new customer signs in, takes the community's rules and lands on next
async function customer(next, nickname) {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next.split('?')[0])
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}
// the plaza in Makati under its topic 拼单
// publishes the writing and waits for the post it made, or says why not
async function publish(p) {
  await p.click(tid('compose-publish'))
  const err = p.locator(tid('compose-error'))
  await Promise.race([p.waitForURL(u => /^\/p\/\d+$/.test(u.pathname)), err.waitFor()])
  if (await err.count()) throw new Error(`the writing: ${await err.innerText()}`)
  return Number(p.url().match(/\/p\/(\d+)/)[1])
}
async function plazaRuns(p, cityId) {
  await p.goto(BASE + '/plaza')
  await p.waitForSelector(tid('plaza'))
  await p.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
  if (await p.locator(`${tid('plaza')}[data-city="${cityId}"]`).count() === 0) {
    if (!(await p.locator(tid('plaza-cities')).count())) await p.click(tid('plaza-city'))
    await p.click(`${tid('city')}[data-id="${cityId}"]`)
    await p.waitForSelector(`${tid('plaza')}[data-city="${cityId}"]`)
  }
  // the topic's list as the server gives it, then drawn
  const feed = p.waitForResponse(r => r.url().includes('/feed?') && r.url().includes('topic=run'))
  await p.click('[data-topic=run]')
  await p.waitForSelector('[data-topic=run].on')
  await feed
  await p.waitForTimeout(100)
}
const stamp = String(Date.now() % 100000)
const runs = []
const gorders = []

const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
const owner = await open({ width: 1280, height: 860 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
let bo

try {
// ---- 0. the plaza is open in Makati; new writers are not held, so the script reads what it writes ----
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false, brand_posts_day: 100, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0 })
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names, open: 'on', slug: '' })

// ---- 1. the store posts its run from the share sheet (GC1) ----
const day = new Date(Date.now() + 8 * 3600e3 + 86400e3).toISOString().slice(0, 10)
const place = `Glorietta 4 大堂 ${stamp}`
const run = await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs`, { serve_at: `${day}T12:00:00+08:00`, on_page: true, mode: 'drop',
  place_name: place, place_line: 'Ayala Center, Makati', place_lat: store.branch.lat + 0.003, place_lng: store.branch.lng + 0.002, fee: 2000, min_order: 0 },
{ 'Idempotency-Key': `grz-run-${stamp}` })
runs.push(run.id)
await owner.goto(BASE + '/merchant/group-runs')
await owner.click(`${tid('gr-row')}[data-id="${run.id}"]`)
await owner.waitForSelector(`${tid('gr-run')}[data-id="${run.id}"]`)
await owner.click(tid('gr-share'))
await owner.waitForSelector(tid('gr-plaza'))
const words = await owner.inputValue(tid('gr-plaza-body'))
expect(words.includes(place) && words.includes('₱20') && words.includes('一起拼'), `the words written for it: ${words}`)
await owner.fill(tid('gr-plaza-body'), `${words} 楼下拿 ${stamp}`)
await shot(owner, 'grz-01-share-plaza')
await owner.click(tid('gr-plaza-send'))
const done = owner.locator(tid('gr-plaza-done'))
await done.or(owner.locator(tid('gr-plaza-error'))).first().waitFor()
if (await owner.locator(tid('gr-plaza-error')).count()) throw new Error(`to the plaza: ${await owner.innerText(tid('gr-plaza-error'))}`)
const storePost = Number(await done.getAttribute('data-post'))
let inPlaza = await done.getAttribute('data-plaza')
if (inPlaza === 'held') {
  // a store the platform looked at lately has its posts looked at first (§12.6)
  await admin.goto(BASE + '/admin/community')
  const k = admin.locator(tid('cyq-case'), { hasText: `楼下拿 ${stamp}` })
  await k.waitFor()
  await k.click()
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await k.waitFor({ state: 'detached' })
  inPlaza = 'in'
}
expect(inPlaza === 'in', `the run's post is in the plaza: ${inPlaza}`)
expect((await owner.getAttribute(tid('gr-plaza-see'), 'href')) === `/p/${storePost}`, '看帖子 opens the post')
await shot(owner, 'grz-02-share-posted')
const again = await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/plaza`, { body: 'again' }, { 'X-Session': 'staff', 'Idempotency-Key': `grz-again-${stamp}` })
expect(again.status() === 409 && (await again.json()).error.code === 'GO_POSTED', `once a run: ${again.status()}`)
step(`the store posts its run from the share sheet with the words written for it (the place, ₱20 each, 一起拼); it is in the plaza (#${storePost}), once`)

// ---- 2. someone in Makati finds it under 拼单, comments and goes to the run (GC7–GC10) ----
const ann = await customer('/plaza', `阿安${stamp}`)
await plazaRuns(ann, makati.id)
const card = ann.locator(`${tid('plaza-card')}[data-id="${storePost}"]`)
await card.waitFor()
const tile = card.locator(tid('card-go'))
expect(await tile.getAttribute('data-kind') === 'run' && await tile.getAttribute('data-state') === 'ok', 'the card is the run\'s, open')
expect((await tile.innerText()).includes(place), `the card says where: ${await tile.innerText()}`)
await shot(ann, 'grz-03-plaza-topic')
await card.click()
await ann.waitForURL(u => u.pathname === `/p/${storePost}`)
await ann.waitForSelector(`${tid('card-run')}[data-state=ok]`)
expect((await ann.innerText(tid('card-run-title'))).includes(place), 'the post\'s card: where')
expect((await ann.innerText(tid('card-run-fee'))).includes('₱20'), 'the post\'s card: ₱20 each')
expect(await ann.locator(tid('card-run-go')).count() === 1, 'the post\'s card: 我也要')
await ann.click(tid('post-comment'))
await ann.fill(tid('comment-box'), `我也在 Glorietta，算我一个 ${stamp}`)
await ann.click(tid('comment-send'))
await ann.locator(tid('post-cm'), { hasText: `算我一个 ${stamp}` }).waitFor()
await shot(ann, 'grz-04-post-comment')
await ann.click(tid('card-run'))
await ann.waitForURL(u => u.pathname === `/go/${run.code}`)
await ann.waitForSelector(`${tid('run-page')}[data-open]`)
expect((await ann.innerText(tid('rnp-title'))).includes(place), 'the run\'s page')
step('someone in Makati finds it under the topic 拼单, opens the post, comments under it and goes from the card to the run\'s page')

// ---- 3. she posts the run herself too, once (GC3, GC5) ----
await ann.click(tid('rnp-to-plaza'))
await ann.waitForURL(u => u.pathname === '/plaza/write' && u.searchParams.get('go') === run.code)
await ann.waitForSelector(tid('compose-go'))
expect((await ann.innerText(tid('compose-go'))).includes(place), 'the writing has the run\'s card')
expect(await ann.locator('[data-topic=show]').count() === 0 && await ann.locator(tid('compose-tag')).count() === 0, 'no topic or order to tag: it is 拼单')
await ann.fill(tid('compose-body'), `中午一起拼马卡蒂小馆，楼下见 ${stamp}`)
await shot(ann, 'grz-05-compose-run')
const annPost = await publish(ann)
await ann.waitForSelector(`${tid('card-run')}[data-code="${run.code}"]`)
await ann.goto(`${BASE}/plaza/write?go=${run.code}`)
await ann.waitForSelector(tid('compose-go'))
await ann.fill(tid('compose-body'), 'again')
await ann.click(tid('compose-publish'))
await ann.waitForURL(u => u.pathname === `/p/${annPost}`)
step(`from the run's page she posts it too (#${annPost}), with no topic or order to pick; a second time leads back to her post`)

// ---- 4. a customer's own group order, posted from its invitation with the warning (GC4) ----
bo = await customer('/messages', `阿博${stamp}`)
await api(bo, 'POST', '/customer/addresses', { contact_name: '阿博', phone: '+639171234567', place_name: 'Ayala Triangle Tower',
  lat: store.branch.lat + 0.004, lng: store.branch.lng + 0.003, unit: '18F' })
await bo.goto(`${BASE}/s/makati`)
await bo.waitForSelector('.item')
await bo.click(tid('go-start'))
await bo.waitForSelector(tid('gorder-form'))
await bo.locator(tid('gorder-address')).first().waitFor()
await bo.click(tid('gorder-send'))
await bo.waitForURL(u => /^\/group-orders\/\d+\/invite$/.test(u.pathname))
const go = Number(bo.url().match(/group-orders\/(\d+)/)[1])
gorders.push(go)
const rice = store.categories.flatMap(c => c.items).find(i => i.name === '卤肉饭')
await api(bo, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: rice.id, qty: 1 }] })
const code = await bo.locator(tid('go-invite')).getAttribute('data-code')
await bo.click(tid('goi-to-plaza'))
await bo.waitForURL(u => u.pathname === '/plaza/write' && u.searchParams.get('go') === code)
await bo.waitForSelector(`${tid('compose-go')}[data-gorder]`)
const warn = await bo.innerText(tid('compose-go-note'))
expect(warn.includes('不含门牌') && warn.includes('关掉链接'), `the warning of what people will see: ${warn}`)
expect(!(await bo.innerText(tid('compose-go'))).includes('18F'), 'never the unit')
await bo.fill(tid('compose-body'), `Ayala Triangle 有人一起点马卡蒂小馆吗 ${stamp}`)
await shot(bo, 'grz-06-compose-gorder')
const boPost = await publish(bo)
await bo.waitForSelector(`${tid('card-gorder')}[data-code="${code}"]`)
expect(await bo.locator(tid('card-gorder-open')).count() === 1, 'hers: 打开拼单')
step(`a customer starts a group order of her own on the store's page and posts it from its invitation (#${boPost}), told what people will see and never the unit`)

// ---- 5. a third finds it under 拼单 and joins from its card (GC8) ----
const cy = await customer('/plaza', `阿西${stamp}`)
await plazaRuns(cy, makati.id)
const gcard = cy.locator(`${tid('plaza-card')}[data-id="${boPost}"]`)
await gcard.waitFor()
expect(await gcard.locator(tid('card-go')).getAttribute('data-kind') === 'gorder', 'her card is a customer\'s group order')
expect(await cy.locator(`${tid('plaza-card')}[data-id="${storePost}"]`).count() === 1, 'the store\'s run beside it')
await shot(cy, 'grz-07-plaza-both')
await gcard.click()
await cy.waitForURL(u => u.pathname === `/p/${boPost}`)
await cy.waitForSelector(`${tid('card-gorder')}[data-state=ok]`)
expect((await cy.innerText(tid('card-gorder-people'))).includes('1 人在拼'), `one in it: ${await cy.innerText(tid('card-gorder'))}`)
expect(!(await cy.innerText(tid('card-gorder'))).includes('Ayala Triangle'), 'the card has no place')
await shot(cy, 'grz-08-post-gorder')
await cy.click(tid('card-gorder-join'))
await cy.waitForURL(u => u.pathname === `/go/${code}`)
await cy.waitForSelector(`${tid('go-link')}[data-seat=join]`)
await cy.click(tid('gol-press'))
await cy.fill(tid('gol-nick'), `阿西${stamp.slice(0, 3)}`)
await cy.click(tid('gol-join'))
await cy.waitForURL(u => u.pathname === `/group-orders/${go}`)
await cy.waitForSelector(`${tid('gop')}[data-state=open]`)
step('a third finds it under 拼单 beside the store\'s run, its card with no place, and joins from the card under a name of his own')

// ---- 6. the link off and the run called off: the cards say so and leave the topic (GC9) ----
await api(bo, 'POST', `/customer/group-orders/${go}/link`, { on: false })
await cy.goto(`${BASE}/p/${boPost}`)
await cy.waitForSelector(`${tid('card-gorder')}[data-state=off]`)
expect((await cy.innerText(tid('card-gorder-ended'))).includes('链接已关') && await cy.locator(tid('card-gorder-join')).count() === 0, 'the link off: no joining')
await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/cancel`, { reason: 'e2e' })
runs.length = 0
await cy.goto(`${BASE}/p/${storePost}`)
await cy.waitForSelector(tid('card-run-ended'))
expect(await cy.locator(tid('card-run-go')).count() === 0, 'called off: no 我也要')
await shot(cy, 'grz-09-run-ended')
const left = (await api(cy, 'GET', `/plaza/${makati.id}/feed?topic=run&tab=new&lang=zh`)).posts.map(p => p.id)
expect(!left.includes(storePost) && !left.includes(annPost) && !left.includes(boPost), `the topic 拼单 lists only those one can join: ${left}`)
await plazaRuns(cy, makati.id)
expect(await cy.locator(`${tid('plaza-card')}[data-id="${storePost}"]`).count() === 0 && await cy.locator(`${tid('plaza-card')}[data-id="${boPost}"]`).count() === 0, 'neither under 拼单 now')
step('her link turned off, her card says 链接已关 with no joining; the run called off, its card reads ended; neither is under 拼单 any more')
} finally {
  for (const id of runs) await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${id}/cancel`, { reason: 'e2e' }, { 'X-Session': 'staff' }).catch(() => null)
  if (bo) for (const id of gorders) await call(bo, 'POST', `/customer/group-orders/${id}/cancel`).catch(() => null)
  await call(admin, 'PUT', '/admin/community/settings', rulesBefore).catch(() => null)
  await call(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix }).catch(() => null)
  await call(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names, open: makati.open, slug: '' }).catch(() => null)
}

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-run-plaza: all good')
})().catch(e => { console.error(e); process.exit(1) })
