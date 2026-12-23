// The heat of posts in the plaza in a real browser (docs/PLAZA_HEAT_DESIGN.md,
// first part: the heat is worked out and shown, nothing is read further away
// yet). A customer writes in Makati's plaza; two new customers like it,
// comment and pass it on, one of them with "复制链接" on the post's page.
// By hand: a new customer counts for half a person, so each brings
// 0.5 (like) + 1.5 (comment) + 1 (share) + 0.1 (open) = 3.1; two, 6.2: heat 6.
// The platform's "热度和跨地区": "打开" is not there yet; the first tier
// lowered to 5 on the page says "有没保存的改动", "试算" lists the post among
// those that would reach a tier, the numbers are saved and noted; "现在重算"
// and "热门动态" lists the post at 6 in tier 1, its heat taken apart kind by
// kind. The writer reads the 6 in "社区记录". The store's own post, liked by
// both, shows 热度 1 in its list.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-heat.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['clipboard-read', 'clipboard-write'] })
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
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// a customer with a new number, signed in and in the community
async function customer(viewport) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/plaza')}`)
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL('**/plaza')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true })
  return p
}

// ---- the platform: customers write at once, the city is on, the heat as a new platform's ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0, brand_posts_day: 100 })
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min, phone_prefix: '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: 'on', names: makati.names ?? {} })
const heatBefore = await api(admin, 'GET', '/admin/community/heat/rules')
await api(admin, 'PUT', '/admin/community/heat/rules', heatBefore.defaults)
expect(heatBefore.defaults.mode === 'watch' && heatBefore.defaults.tiers.length === 3, 'a new platform only works the heat out, with three tiers')

// ---- a post in the plaza, and two new customers who like it, comment and pass it on ----
const writer = await customer({ width: 390, height: 844 })
const body = `巷口的烧鹅饭真的排了半小时 热${stamp}`
const post = await api(writer, 'POST', '/customer/posts', { body, topic: 'show', plaza_id: makati.id, anyway: true })
expect(post.status === 'published', `the post went out: ${post.status}`)
const fan1 = await customer({ width: 390, height: 844 }), fan2 = await customer({ width: 390, height: 844 })
for (const [i, fan] of [fan1, fan2].entries()) {
  await api(fan, 'POST', `/posts/${post.id}/like`, { on: true })
  await api(fan, 'POST', `/posts/${post.id}/comments`, { body: `看着就好吃 ${stamp}${i}`, anyway: true })
}
// the writer's own like is nobody's
await api(writer, 'POST', `/posts/${post.id}/like`, { on: true })
// one passes it on with "复制链接" on the post's page: the mark goes out with the others
await fan1.goto(BASE + `/p/${post.id}`)
await fan1.locator(tid('post-more')).first().click()
const marks = fan1.waitForRequest(r => r.url().endsWith('/posts/events') && (r.postData() ?? '').includes('"share"'), { timeout: 15000 })
await fan1.locator(tid('post-share')).first().click()
await marks
expect((await fan1.evaluate(() => navigator.clipboard.readText())).endsWith(`/p/${post.id}`), 'the link is on the clipboard')
// the other one through the same route, by hand
await api(fan1, 'POST', '/posts/events', { events: [{ id: post.id, k: 'open', src: 'detail' }] })
await api(fan2, 'POST', '/posts/events', { events: [{ id: post.id, k: 'open', src: 'plaza' }, { id: post.id, k: 'share', src: 'plaza' }] })
step(`a customer writes #${post.id}; two new customers like it, comment, open it and pass it on (one with "复制链接")`)

// ---- 规则: the switch, a tier changed, 试算 before saving ----
await admin.goto(BASE + '/admin/community')
await admin.click(tid('nav-community-heat'))
await admin.waitForSelector(tid('community-heat'))
await admin.waitForSelector(tid('cyh-tiers'))
expect(await admin.locator(tid('cyh-mode-watch')).evaluate(e => e.classList.contains('on')), '"只算热度，先不扩" is the switch')
expect(await admin.isDisabled(tid('cyh-mode-on')), '"打开" waits for reading further away')
expect(await admin.inputValue(tid('cyh-pt-comment')) === '3' && await admin.inputValue(tid('cyh-tier-heat-0')) === '100', 'the defaults are on the page')
expect(await admin.isDisabled(tid('cyh-save')), 'nothing to save yet')
await admin.fill(tid('cyh-tier-heat-0'), '5')
await admin.waitForSelector(tid('cyh-dirty'))
await shot(admin, 'heat-01-rules')
step('"热度和跨地区 → 规则": only worked out for now, "打开" not there yet; the first tier lowered to 5 is not saved')

await admin.click(tid('cyh-try'))
await admin.waitForSelector(tid('cyh-try-out'))
const top = admin.locator(`${tid('cyh-top')}[data-id="${post.id}"]`)
await top.waitFor()
expect((await top.innerText()).includes('6'), `试算 says 6: ${await top.innerText()}`)
expect(Number(await admin.locator(tid('cyh-far')).getAttribute('data-n')) >= 1, 'a post would be read further away')
expect(await admin.locator(`${tid('cyh-band')}[data-tier="1"]`).count() === 1 && await admin.locator(tid('cyh-city')).count() >= 1, 'the bands and the cities are there')
expect((await admin.locator(tid('cyh-alts')).innerText()).includes('10'), 'the first tier at twice its heat is tried too')
await shot(admin, 'heat-02-try')
// what the worker has is still by the saved rules: nothing in a tier
await api(admin, 'POST', '/admin/community/heat/run', {})
let hot = await api(admin, 'GET', '/admin/community/heat/posts')
let row = hot.posts.find(p => p.id === post.id)
expect(row && row.heat === 6 && row.tier === 0, `before saving: ${JSON.stringify(row)}`)
await admin.click(tid('cyh-save'))
await admin.waitForSelector(tid('cyh-saved'))
step('"试算" by the numbers not saved lists the post at 6 among those reaching a tier; saved')

// ---- 热门动态: worked out now, taken apart ----
await admin.click(tid('cyh-tab-posts'))
await admin.waitForSelector(tid('cyh-posts'))
await admin.click(tid('cyh-run'))
await admin.waitForSelector(tid('cyh-ran'))
await admin.click(tid('cyh-f-tier'))
const line = admin.locator(`${tid('cyh-post')}[data-id="${post.id}"]`)
await line.waitFor()
expect(await line.getAttribute('data-heat') === '6', `the list says ${await line.getAttribute('data-heat')}`)
expect((await line.innerText()).includes('第 1 档') && (await line.innerText()).includes('Makati'), `the row: ${await line.innerText()}`)
await line.locator(tid('cyh-post-open')).click()
await admin.waitForSelector(tid('cyh-detail'))
const heatOf = async (kind) => admin.locator(`${tid('cyh-line')}[data-kind=${kind}]`).getAttribute('data-heat')
// two new customers: 2 × 0.5 = 1 person for each kind
expect(await heatOf('like') === '1' && await heatOf('comment') === '3' && await heatOf('share') === '2' && await heatOf('open') === '0.2',
  `taken apart: ${await heatOf('like')} ${await heatOf('comment')} ${await heatOf('share')} ${await heatOf('open')}`)
expect((await admin.locator(tid('cyh-detail-heat')).innerText()).includes('6'), 'the heat is 6')
expect((await admin.locator(tid('cyh-detail')).innerText()).includes('到第 1 档'), 'reaching the tier is noted')
await shot(admin, 'heat-03-detail')
await admin.click(tid('cyh-detail-close'))
await admin.click(tid('cyh-tab-rules'))
await admin.locator(tid('cyh-log')).first().waitFor()
expect((await admin.locator(tid('cyh-log')).first().innerText()).includes('档位表'), 'the change of the tiers is noted')
step('"现在重算", then "热门动态" lists the post at 6 in tier 1; taken apart: likes 1, comments 3, shares 2, opens 0.2; the change is in the log')

// ---- the writer's "社区记录" ----
await writer.goto(BASE + '/me/community')
const mine = writer.locator(`${tid('my-heat-post')}[data-id="${post.id}"]`)
await mine.waitFor()
expect(await mine.getAttribute('data-heat') === '6' && (await mine.innerText()).includes('热度 6'), `my heat: ${await mine.innerText()}`)
await shot(writer, 'heat-04-mine')
step('the writer reads 热度 6 in "社区记录"')

// ---- the store's own list ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const made = await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: `本周新品 芒果糯米饭 热${stamp}`, plaza: true })
const storePost = made.ids[0]
for (const fan of [fan1, fan2]) await api(fan, 'POST', `/posts/${storePost}/like`, { on: true })
await api(admin, 'POST', '/admin/community/heat/run', {})
await owner.goto(BASE + '/merchant/posts')
const srow = owner.locator(`${tid('store-post')}[data-id="${storePost}"]`)
await srow.waitFor()
const inPlaza = await srow.locator(tid('post-plaza')).getAttribute('data-plaza')
if (inPlaza === 'in') {
  expect(await srow.locator(tid('post-heat')).getAttribute('data-heat') === '1', `the store's post: ${await srow.locator(tid('post-heat')).innerText()}`)
  await shot(owner, 'heat-05-store')
  step(`the store's post #${storePost}, liked by the two new customers, shows 热度 1 in its list`)
} else {
  // a new store's posts are looked at first, and one post a day goes to the plaza: no heat outside it
  expect(await srow.locator(tid('post-heat')).count() === 0, 'a post that is not in the plaza shows no heat')
  step(`the store's post #${storePost} is not in the plaza (${inPlaza}): no heat on it`)
}

// ---- switched off: nobody is shown a heat ----
await api(admin, 'PUT', '/admin/community/heat/rules', { ...heatBefore.defaults, mode: 'off' })
await api(admin, 'POST', '/admin/community/heat/run', {})
await writer.reload()
await writer.waitForSelector(tid('community-none'))
expect(await writer.locator(tid('my-heat')).count() === 0, 'switched off, "社区记录" has no heat')
step('switched off, the heat is gone from "社区记录"')

// clean up: the posts go; the rules, the country and the city as they were
await api(writer, 'DELETE', `/customer/posts/${post.id}`)
await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${storePost}`)
await api(admin, 'PUT', '/admin/community/heat/rules', heatBefore.rules)
await api(admin, 'POST', '/admin/community/heat/run', {})
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, paused: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plaza-heat: all good')
})().catch(e => { console.error(e); process.exit(1) })
