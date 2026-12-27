// 用户等级 as others see it, in a real browser (docs/USER_LEVEL_DESIGN.md
// §8.1, §9.4, §9.5, §10; the second part's second half). The platform
// switches the levels on from its page (asked once more: it shows at once).
// A customer at Lv3 has the "Lv3" badge beside their name on their post, on
// their page and on their review at the store, and the ring a level gives
// around their picture; the store sees "平台等级 Lv3" on their order and in
// the title of their conversation; the platform's support sees the level and
// answers them first. The level and nothing else: no page and no answer of
// the server has their growth. They keep the level to themselves in the
// privacy settings: nobody sees it, the store neither; the platform's
// support, which works with the real one, still does.
// Usage: BASE_URL=http://localhost:8080 node e2e/level_seen.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// asked: what the pages asked before going on (window.confirm), all said yes to
const asked = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => { asked.push(d.message()); return d.accept() })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const sleep = (ms) => new Promise(r => setTimeout(r, ms))
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const lvOf = async (loc) => (await loc.count()) ? Number(await loc.first().getAttribute('data-lv')) : 0
const stamp = Date.now() % 1e6

const admin = await open({ width: 1280, height: 800 })
await login(admin, 'admin')
const before = await api(admin, 'GET', '/admin/levels/rules')
// Lv3 gives what the higher levels give by default: the ring and the platform's support first
const rules = (mode) => {
  const levels = before.defaults.levels.map((l, i) => i === 2 ? { ...l, perks: { frame: true, posts: 1, comments: 1, meetups: 5, support: true } } : l)
  return { ...before.defaults, hour: before.rules.hour, levels, mode }
}
await api(admin, 'PUT', '/admin/levels/rules', rules('watch'))
// customers write in Makati, and a first post is not held for the platform
const community = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...community, ai_on: false, new_held: 0, post_gap_minutes: 0,
  new: { ...community.new, posts: Math.max(community.new.posts, 20), comments: Math.max(community.new.comments ?? 0, 20) },
})
const cities = await api(admin, 'GET', '/admin/community/plazas')
const ph = cities.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = cities.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: ph.age_min ?? 0, phone_prefix: ph.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
// The day's run is the worker's, at the rules' hour (Manila): what follows
// asks for its own runs, so it keeps clear of that minute.
for (;;) {
  const v = await api(admin, 'GET', '/admin/levels/rules')
  const next = Date.parse(v.next_run), last = next - 86400e3
  if (v.last_run && next - Date.now() > 240e3 && Date.now() - last > 150e3) break
  console.log('  waiting for the day\'s run to be over…')
  await sleep(10000)
}
async function runNow() {
  for (let i = 0; ; i++) {
    const out = await api(admin, 'POST', '/admin/levels/run', {})
    if (out.left === 0) return
    expect(i < 20, 'the run does not end')
  }
}
let postId = 0, ann = null

try {

// ---- Ann: an order finished and reviewed, a post, a word to the store and to the platform, an order under way ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const deskOrder = async (no) => {
  const all = []
  for (const scope of ['active', 'history']) {
    const l = await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)
    all.push(...l.orders.filter(x => x.public_no === no))
  }
  if (!all.length) throw new Error(`order ${no} is not on the desk`)
  // numbers start again each business day: the newest one with the number is this one
  return all.reduce((a, b) => (b.id > a.id ? b : a))
}
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
ann = await open({ width: 390, height: 844 })
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
await ann.click('.item:has-text("卤肉饭") .stepper button.fill')
await ann.click('.cartbar .btn.primary')
await customerLogin(ann, local, { pickup: true })
await ann.fill('input[autocomplete=name]', '阿安')
await ann.locator('.bottombar .btn.primary').click()
await ann.waitForURL('**/o/**')
await ann.waitForSelector(tid('status'))
const token = new URL(ann.url()).pathname.split('/').pop()
const no = (await ann.locator(tid('order-no')).innerText()).trim()
let o = await deskOrder(no)
o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
const cid = (await api(ann, 'GET', '/customer/me')).id
const annName = `阿安${stamp}`
const me = await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: annName, age_min: 0 })
const words = `卤肉饭很香 e2e${stamp}`
const post = await api(ann, 'POST', '/customer/posts', { body: words, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, at: null })
postId = post.id
expect((await api(ann, 'GET', `/posts/${postId}`)).status === 'published', 'her post is out')
const good = `味道好分量足 e2e${stamp}`
await api(ann, 'POST', `/customer/orders/${token}/review`, { rating: 5, taste: 5, packaging: 5, comment: good })
const hello = `请问今天营业到几点 e2e${stamp}`
await ann.goto(BASE + '/chat/makati')
await ann.fill(tid('chat-input'), hello)
await ann.click(tid('chat-send'))
await ann.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
await ann.goto(BASE + '/me/support/chat')
await ann.waitForSelector(tid('chat-pane') + '[data-state=on]')
await ann.fill(tid('chat-input'), `退款几天到账 e2e${stamp}`)
await ann.click(tid('chat-send'))
await ann.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
const waiting = await ann.evaluate(async () => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', 'Idempotency-Key': crypto.randomUUID() }, body: JSON.stringify(body) }).then(r => r.json())
  const store = await fetch('/api/v1/stores/makati').then(r => r.json())
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
  const made = await call('/stores/makati/orders', { quote_id: q.id, customer_name: '阿安' })
  return made.public_no || JSON.stringify(made.error || q)
})
expect(/^[A-Z0-9-]+$/i.test(waiting), 'Ann orders again: ' + waiting)
await runNow()
step(`Ann (#${cid}): an order finished and reviewed, a post, a word to the store and to the platform, an order under way (${waiting})`)

// ---- 只算不显示: nobody sees a level ----
const bob = await open({ width: 390, height: 844 })
await bob.goto(BASE + `/p/${postId}`)
await bob.waitForSelector(`${tid('post')}[data-id="${postId}"]`)
expect(await bob.locator(tid('lv-badge')).count() === 0, 'no badge while levels are not shown')
expect((await api(bob, 'GET', '/levels/look')).on === false, 'nor how levels look')
step('"只算不显示": her post has no badge')

// ---- the platform switches the levels on, from its page ----
await admin.goto(BASE + '/admin/levels')
await admin.waitForSelector(tid('lv-levels'))
expect(!(await admin.isDisabled(tid('lv-mode-on'))), '"打开" can be chosen')
await admin.click(tid('lv-mode-on'))
expect((await admin.locator(tid('lv-mode-hint')).innerText()).includes('Lv 徽章'), 'what "打开" does is said under it')
await admin.waitForSelector(tid('lv-dirty'))
await admin.click(tid('lv-try'))
await admin.waitForSelector(tid('lv-try-out'), { timeout: 60000 })
await admin.click(tid('lv-save'))
await admin.waitForSelector(tid('lv-saved'))
expect(asked.some(m => m.includes('要打开吗')), 'switching on is asked once more')
expect((await api(admin, 'GET', '/admin/levels/rules')).rules.mode === 'on', 'the switch is on')
// the platform adds 180 to the order's points: over Lv3's 200, at once
await api(admin, 'POST', `/admin/levels/users/${cid}/adjust`, { points: 180, note: 'e2e' })
const look = await api(bob, 'GET', '/levels/look')
expect(look.on && look.colors.length === 9 && look.frames.includes(3), 'how levels look: nine colours, Lv3 with the ring')
step('the platform chooses "打开" on its page, tries, is asked once more and saves; Ann is Lv3')

// ---- what others see: the badge and the ring, and nothing else of it ----
await bob.reload()
const author = bob.locator(`${tid('post')}[data-id="${postId}"] .fp-head`)
await author.locator(tid('lv-badge')).waitFor()
expect(await lvOf(author.locator(tid('lv-badge'))) === 3, 'Lv3 beside her name on her post')
const ring = await bob.locator(`${tid('post')}[data-id="${postId}"] > .av`).evaluate(e => getComputedStyle(e).boxShadow)
expect(ring !== 'none' && ring !== '', 'the ring around her picture: ' + ring)
await shot(bob, 'lvseen-01-post')
const seen = await api(bob, 'GET', `/posts/${postId}`)
expect(seen.author.lv === 3 && !JSON.stringify(seen).includes('growth'), 'the server says her level and not her growth')
await bob.goto(BASE + `/u/${encodeURIComponent(me.handle)}`)
await bob.locator(`${tid('person-name')} ${tid('lv-badge')}`).waitFor()
expect(await lvOf(bob.locator(`${tid('person-name')} ${tid('lv-badge')}`)) === 3, 'Lv3 on her page')
await shot(bob, 'lvseen-02-page')
await bob.goto(BASE + '/s/makati')
await bob.waitForSelector('.item')
await bob.click('[data-tab=reviews]')
const review = bob.locator(`${tid('review')}:has-text("${good}")`)
await review.waitFor()
expect(await lvOf(review.locator(tid('lv-badge'))) === 3, 'Lv3 on her review at the store')
await review.scrollIntoViewIfNeeded()
await shot(bob, 'lvseen-03-review')
step('others see Lv3 on her post (with the ring), her page and her review; never her growth')

// ---- the store: on her order and in the title of her conversation ----
await owner.goto(BASE + '/merchant/orders')
await owner.click(`.order-card:has-text("${waiting}"), [data-testid=order-row]:has-text("${waiting}"), :text("${waiting}")`)
await owner.waitForSelector(tid('order-cust-tag'))
await owner.waitForSelector(tid('shop-lv'))
expect(await lvOf(owner.locator(tid('shop-lv'))) === 3 && (await owner.locator(tid('shop-lv')).first().innerText()).includes('平台等级'), '"平台等级 Lv3" on her order')
await shot(owner, 'lvseen-04-order')
await owner.goto(BASE + '/merchant/messages')
await owner.locator(tid('chat-row'), { hasText: hello }).click()
await owner.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
await owner.locator(`${tid('chat-with')} ${tid('shop-lv')}`).waitFor()
expect(await lvOf(owner.locator(`${tid('chat-with')} ${tid('shop-lv')}`)) === 3, '"平台等级 Lv3" in the title of her conversation')
await shot(owner, 'lvseen-05-chat')
step('the store sees "平台等级 Lv3" on her order and in her conversation')

// ---- the platform's support: her level, and answered first ----
const row = admin.locator(`${tid('as-row')}[data-party="c_${cid}"]`)
await admin.goto(BASE + '/admin/support')
await admin.waitForSelector(tid('admin-support'))
await row.waitFor()
expect(await lvOf(row.locator(tid('lv-badge'))) === 3 && await row.locator(tid('as-row-first')).count() === 1, 'Lv3 and "优先" on her row')
expect(await admin.locator(tid('as-row')).first().getAttribute('data-party') === `c_${cid}`, 'her unread conversation is the first of the inbox')
await shot(admin, 'lvseen-06-support')
step('the platform\'s support sees Lv3 and has her on top of the unread')

// ---- she keeps it to herself ----
await ann.goto(BASE + '/me/privacy')
await ann.waitForSelector(tid('privacy-level'))
// Lv3 is cheered on the first page of hers she opens
await ann.click(tid('lv-cheer-ok'))
await ann.waitForSelector(tid('lv-cheer'), { state: 'detached' })
await ann.uncheck(tid('privacy-level'))
for (let i = 0; (await api(ann, 'GET', '/customer/level?brief=1')).shown; i++) {
  expect(i < 50, 'the switch is saved')
  await sleep(200)
}
await bob.goto(BASE + `/p/${postId}`)
await bob.waitForSelector(`${tid('post')}[data-id="${postId}"]`)
// on her post only: "更多推荐" under it has other people's posts, whose levels
// are shown now (whether that list had come yet decided this, 2026-12-27)
expect(await bob.locator(`${tid('post')}[data-id="${postId}"] ${tid('lv-badge')}`).count() === 0 && !(await api(bob, 'GET', `/posts/${postId}`)).author.lv, 'no badge on her post')
await owner.reload()
await owner.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
expect(await owner.locator(tid('shop-lv')).count() === 0, 'the store sees no level either')
await admin.reload()
await row.waitFor()
expect(await lvOf(row.locator(tid('lv-badge'))) === 3, 'the platform\'s support works with the real one')
expect((await api(ann, 'GET', '/customer/level?brief=1')).level === 3, 'and it is hers all the same')
step('"别人能看到我的等级" off: no badge for others nor for the store; hers all the same')

} finally {
  // as it was, for the scripts after this one
  const undo = async (what, f) => f().catch(e => console.log(`  ${what} not put back: ${e.message}`))
  if (ann && postId) await undo('the post', () => api(ann, 'DELETE', `/customer/posts/${postId}`))
  await undo('the levels\' rules', () => api(admin, 'PUT', '/admin/levels/rules', { ...before.defaults, hour: before.rules.hour, mode: before.rules.mode }))
  await undo('the community\'s rules', () => api(admin, 'PUT', '/admin/community/settings', community))
  await undo('the country', () => api(admin, 'PUT', '/admin/community/countries/PH', { mode: ph.mode, age_min: ph.age_min ?? 0, phone_prefix: ph.phone_prefix ?? '' }))
  await undo('the city', () => api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} }))
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('level_seen: OK')

})().catch(e => { console.error(e); process.exit(1) })
