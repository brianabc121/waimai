// A store tapping a customer's picture in the back office (docs/PROFILE_MOMENTS_DESIGN.md
// §8, second batch; brian 2026-12-20: "点击用户头像…可以查看用户的信息和动态"):
// Ann has a line about herself, a post, and a comment under the store's post;
// she writes to the store. On 客户消息 the title's picture opens her card by
// it: the store's name for her, her community name and line, her posts as
// squares, "在本店动态下评论 1 条"; 看全部动态 opens the drawer, 和本店有关 has
// the comment. She orders: the order popup's customer name opens the same
// card. In the fans' group her picture on a message opens it with 成员详情.
// She turns off 让店铺看我的动态 in 隐私设置: the card keeps what the store
// knew and says she keeps her posts from stores. The platform sees how many
// customers the store opened today on 社区总览.
// Usage: BASE_URL=http://localhost:8080 node e2e/desk-customer-card.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const api = async (page, method, path, data, headers = {}) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')

// ---- the platform lets customers write in Makati ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, brand_posts_day: Math.max(rulesBefore.brand_posts_day, 100),
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20), comments: Math.max(rulesBefore.new.comments ?? 0, 20) },
})
const list = await api(admin, 'GET', '/admin/community/plazas')
const ph = list.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = list.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: ph.age_min ?? 0, phone_prefix: ph.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
step('the platform lets customers write in Makati')

// ---- the store writes a post ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
const bid = (await api(desk, 'GET', '/stores/makati')).branch.id
const storePost = await api(desk, 'POST', `/merchant/branches/${bid}/posts`, { body: `周末上新 椰奶冻 e2e${stamp}`, media: [], cards: [], plaza: false },
  { 'Idempotency-Key': `ccd-${stamp}` })
step('the store writes a post')

// ---- Ann: a line, a post, a comment under the store's post, a word to the store ----
const ann = await open({ width: 390, height: 844 })
await ann.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
await ann.fill(tid('login-phone'), phone())
await ann.check(tid('login-agree'))
await ann.click(tid('login-send'))
await ann.waitForURL('**/me')
const annName = `阿安${stamp}`
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: annName, age_min: 0 })
const line = `周末常来吃卤肉饭 e2e${stamp % 1000}`
await api(ann, 'PUT', '/customer/community/look', { bio: line })
const post = await api(ann, 'POST', '/customer/posts', { body: `今天的晚饭 e2e${stamp}`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, at: null })
expect((await api(ann, 'GET', `/posts/${post.id}`)).status === 'published', 'her post is out')
await api(ann, 'POST', `/posts/${storePost.ids[0]}/comments`, { body: `看起来好好吃 e2e${stamp}` })
const hello = `请问今天营业到几点 e2e${stamp}`
await ann.goto(BASE + '/chat/makati')
await ann.fill(tid('chat-input'), hello)
await ann.click(tid('chat-send'))
await ann.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
step('Ann writes a line about herself and a post, comments under the store\'s post and writes to the store')

// ---- 客户消息: the title's picture ----
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: hello }).click()
await desk.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
await desk.click(tid('chat-ava'))
const card = desk.locator(tid('customer-card'))
await card.waitFor()
await card.locator(tid('cc-bio')).waitFor()
expect((await card.locator(tid('cc-bio')).innerText()).includes(line), 'the card has her line')
expect((await card.locator(tid('cc-sub')).innerText()).includes(annName), 'her community name')
await card.locator(`${tid('cc-strip')} ${tid('pf-thumb')}`).first().waitFor()
expect((await card.locator(tid('cc-ours')).allInnerTexts()).some(s => s.includes('评论 1 条')), 'what she did about the store: one comment')
expect(await card.locator(tid('cc-member')).count() === 0, 'no 成员详情 outside the group')
expect((await card.innerText()).includes('顾客不会知道你看过'), 'it says the customer is not told')
await shot(desk, 'ccd-01-messages-card')
step('on 客户消息 the title\'s picture opens her card: her line, community name, her post, one comment about the store')

await card.locator(tid('cc-all')).click()
const drawer = desk.locator(tid('customer-moments'))
await drawer.waitFor()
await drawer.locator(`${tid('cm-album')} ${tid('person-post')}[data-id="${post.id}"]`).waitFor()
expect(await drawer.locator(`${tid('person-post')}[data-id="${post.id}"]`).getAttribute('target') === '_blank', 'a post opens in a new tab')
await drawer.locator(tid('cm-tab-ours')).click()
await drawer.locator(`${tid('cm-body')}[data-tab=ours]`).waitFor()
await drawer.locator(`${tid('cm-comment')}:has-text("看起来好好吃 e2e${stamp}")`).waitFor()
await shot(desk, 'ccd-02-moments')
await drawer.locator(tid('cm-close')).click()
await drawer.waitFor({ state: 'detached' })
step('看全部动态 opens the drawer with her posts; 和本店有关 has her comment under the store\'s post')

// ---- the order popup: the customer's name ----
const orderNo = await ann.evaluate(async () => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'Idempotency-Key': 'ccd-' + Date.now() }, body: JSON.stringify(body) }).then(r => r.json())
  const store = await fetch('/api/v1/stores/makati').then(r => r.json())
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
  const o = await call('/stores/makati/orders', { quote_id: q.id, customer_name: '阿安' })
  return o.public_no || (o.error && JSON.stringify(o.error)) || JSON.stringify(q)
})
expect(/^[A-Z0-9-]+$/i.test(orderNo), 'Ann orders: ' + orderNo)
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.order-card:has-text("${orderNo}"), [data-testid=order-row]:has-text("${orderNo}"), :text("${orderNo}")`)
await desk.click(tid('od-cust-card'))
await card.waitFor()
await card.locator(tid('cc-bio')).waitFor()
expect((await card.locator(tid('cc-facts')).innerText()).includes('进行中 1'), 'the order under way is counted')
await shot(desk, 'ccd-03-order-card')
await card.locator(tid('cc-close')).click()
await card.waitFor({ state: 'detached' })
step('the order popup\'s customer name opens her card, the order under way counted')

// ---- the fans' group: her picture on a message ----
const brandGroups = (await api(desk, 'GET', `/merchant/branches/${bid}/groups`)).groups
const active = brandGroups.filter(x => x.status === 'active')
const groupName = `资料卡群 e2e${stamp}`
let gid
try {
  gid = (await api(desk, 'POST', `/merchant/branches/${bid}/groups`, { name: groupName, speak: 'all', slow_secs: 0, is_default: false })).id
} catch (e) {
  // as many groups as the brand may have: the oldest one not the default makes room (this script runs last in its group)
  const old = active.filter(x => !x.is_default).sort((a, b) => a.id - b.id)[0]
  expect(old && /GROUP_LIMIT/.test(String(e)), String(e))
  await api(desk, 'POST', `/merchant/branches/${bid}/groups/${old.id}/dissolve`, {})
  gid = (await api(desk, 'POST', `/merchant/branches/${bid}/groups`, { name: groupName, speak: 'all', slow_secs: 0, is_default: false })).id
}
const code = (await api(desk, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === gid).code
await api(ann, 'POST', '/customer/groups/join', { code, source: 'store' })
const word = `大家好 e2e${stamp}`
await api(ann, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: word })
await desk.goto(BASE + '/merchant/groups')
await desk.click(`${tid('gd-row')}[data-id="${gid}"]`)
const bubble = desk.locator(`.gm:has-text("${word}")`)
await bubble.waitFor()
await bubble.locator(tid('gm-who')).click()
await card.waitFor()
await card.locator(tid('cc-bio')).waitFor()
expect((await card.locator(tid('cc-facts')).innerText()).includes('进群'), 'when she joined')
await card.locator(tid('cc-member')).waitFor()
await shot(desk, 'ccd-04-group-card')
await card.locator(tid('cc-close')).click()
await card.waitFor({ state: 'detached' })
step('in the fans\' group her picture on a message opens her card with when she joined and 成员详情')

// ---- Ann keeps her posts from stores ----
await ann.goto(BASE + '/me/privacy')
const toggle = ann.locator(tid('privacy-shops'))
await toggle.waitFor()
expect(await toggle.isChecked(), 'stores may see her posts until she says no')
const saved = ann.waitForResponse(r => r.url().includes('/customer/community/privacy') && r.request().method() === 'PUT')
await toggle.uncheck()
await saved
expect((await api(ann, 'GET', '/customer/community/privacy')).shops_see === false, 'kept')
await shot(ann, 'ccd-05-privacy')
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: hello }).click()
await desk.waitForSelector(`${tid('chat-msg')}:has-text("${hello}")`)
await desk.click(tid('chat-ava'))
await card.waitFor()
await card.locator(`${tid('cc-why')}[data-why=off]`).waitFor()
expect(await card.locator(tid('cc-strip')).count() === 0 && await card.locator(tid('cc-all')).count() === 0, 'no posts, no 看全部动态')
expect(await card.locator(tid('cc-bio')).count() === 0, 'no line either')
expect((await card.locator(tid('cc-facts')).innerText()).includes('本店 1 单'), 'what the store knew stays')
await shot(desk, 'ccd-06-card-off')
step('Ann turns off 让店铺看我的动态: the card keeps the store\'s own facts and says she keeps her posts from stores')

// ---- the platform: how many customers the store opened ----
await admin.goto(BASE + '/admin/community/overview')
const row = admin.locator(`${tid('cyo-shop-view')}[data-branch="${bid}"]`).first()
await row.waitFor()
expect(Number(await row.locator('b').innerText()) >= 1, 'the store opened at least one customer today')
await admin.locator(tid('cyo-shop-views')).scrollIntoViewIfNeeded()
await shot(admin, 'ccd-07-platform')
step('the platform\'s 社区总览 lists how many customers the store opened today')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('desk customer card: all passed')
})().catch(e => { console.error(e); process.exit(1) })
