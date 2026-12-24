// 用户等级 as customers see it, in a real browser (docs/USER_LEVEL_DESIGN.md
// §9, second part). While the platform's switch is "只算不显示" a customer
// sees nothing of levels. Switched on: the "我的" page has the badge and
// the growth, "我的等级" the card (how far the next level is, "每天更新一次"),
// whether the level is safe, the perks and the kinds of things that make one
// grow, and no more than that: neither the pages nor what the server answers
// say what a thing is worth (DJ41, brian 2026-12-24). A level gone up to is
// cheered once; the platform's own doings and a level at risk are told in a
// message; "全部权益" has what each level takes beside what one has; the
// privacy page has "别人能看到我的等级".
// Usage: BASE_URL=http://localhost:8080 node e2e/level_me.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2 })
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
const num = async (p, sel, attr) => Number(await p.locator(sel).first().getAttribute(attr))

const admin = await open({ width: 1280, height: 800 })
await login(admin, 'admin')
const before = await api(admin, 'GET', '/admin/levels/rules')
const rules = (more) => ({ ...before.defaults, hour: before.rules.hour, ...more })
await api(admin, 'PUT', '/admin/levels/rules', rules({ mode: 'watch' }))
// The day's run is the worker's, at the rules' hour (Manila): what follows
// counts the runs it asks for itself, so it keeps clear of that minute.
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

try {

// ---- a customer's first order, completed ----
const owner = await open({ width: 1280, height: 800 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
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
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, local, { pickup: true })
await cust.fill('input[autocomplete=name]', '等级顾客')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const no = (await cust.locator(tid('order-no')).innerText()).trim()
let o = await deskOrder(no)
o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
const paid = (await deskOrder(no)).totals.total
// by hand: ₱10 a point of what was paid, 2 for the order, 20 for the first one
const first = Math.floor(paid / 1000) + 2 + 20
expect(paid > 0 && first >= 22 && first < 50, `the order's ${paid} is ${first} points, under Lv2's 50`)
const cid = (await api(cust, 'GET', '/customer/me')).id
await runNow()

// ---- 只算不显示: nothing for the customer ----
await cust.goto(BASE + '/me')
await cust.waitForSelector('.mehome[data-ready]')
await cust.waitForSelector(tid('me-name'))
expect(await cust.locator(tid('me-lv')).count() === 0 && await cust.locator(tid('me-level')).count() === 0, 'no level on "我的" while levels are not shown')
expect((await api(cust, 'GET', '/customer/level')).on === false, 'the server says nothing of the level either')
await cust.goto(BASE + '/me/level')
await cust.waitForSelector(tid('lv-off'))
step(`"只算不显示": the first order (${paid}) is worked out, the customer sees no level`)

// ---- 打开 ----
await api(admin, 'PUT', '/admin/levels/rules', rules({ mode: 'on' }))
await runNow()
await cust.goto(BASE + '/me')
await cust.waitForSelector(tid('me-lv'))
expect(await num(cust, tid('me-lv'), 'data-lv') === 1, 'Lv1 beside the name')
expect((await cust.locator(tid('me-lv')).innerText()).includes(String(first)), `the growth beside it: ${first}`)
await cust.waitForSelector(tid('me-level')) // "我的等级" is among the rows too
expect(await cust.locator(tid('lv-cheer')).count() === 0, 'Lv1 is nothing to cheer')
await shot(cust, 'lvme-01-me')
await cust.click(tid('me-lv'))
await cust.waitForURL(u => u.pathname === '/me/level')
await cust.waitForSelector(tid('lv-card'))
expect(await num(cust, tid('lv-card'), 'data-level') === 1 && await num(cust, tid('lv-card'), 'data-growth') === first, `the card: Lv1 and ${first}`)
expect(await num(cust, tid('lv-gap'), 'data-gap') === 50 - first, `${50 - first} to Lv2`)
expect((await cust.locator(tid('lv-updated')).innerText()).includes('每天更新一次'), '"每天更新一次" on the card')
expect(await cust.getAttribute(tid('lv-keep'), 'data-safe') === 'true', 'the level is safe at the review to come')
expect(await cust.locator(`${tid('lv-perks')} [data-perk]`).count() === 1, 'Lv1 has its badge and nothing more')
const ways = await cust.locator(`${tid('lv-how')} [data-way]`).evaluateAll(es => es.map(e => e.getAttribute('data-way')))
expect(ways.join() === 'spend,review,group,plaza', `the ways to grow, without the meetups that are not there yet: ${ways}`)
// 只写大概 (DJ41): neither the page nor the server says what a thing is worth
const mine = await api(cust, 'GET', '/customer/level')
for (const k of ['score', 'scores', 'classes', 'records', 'acts', 'per', 'caps', 'day_caps', 'suspect']) expect(!(k in mine), `the server's answer has "${k}"`)
const text = await cust.locator('.mp-body').innerText()
expect(!/[+＋]\s*\d|₱|每单|上限|分值/.test(text), 'the page says what a thing is worth')
await shot(cust, 'lvme-02-level')
await cust.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
await shot(cust, 'lvme-03-how')
step(`"打开": Lv1 and ${first} on "我的", the card says ${50 - first} to Lv2 and "每天更新一次"; four ways to grow and no worth of anything`)

// ---- 等级说明 ----
await cust.click(tid('lv-rules'))
await cust.waitForURL(u => u.pathname === '/me/level/rules')
await cust.waitForSelector(tid('lvr-from'))
expect(await cust.locator(`${tid('lvr-from')} [data-way]`).count() === 4, 'the same four ways')
const about = await cust.locator('.mp-body').innerText()
expect(about.includes('60') && about.includes('每月 1 号') && about.includes('提前一个月'), 'the review: the 1st of the month, 60 days after going up, told a month before')
expect(!/[+＋]\s*\d|₱|每单|上限|分值/.test(about), '"等级说明" says what a thing is worth')
await shot(cust, 'lvme-04-rules')
step('"等级说明": the kinds of things, once a day, the monthly review; no numbers to game')

// ---- the platform gives 180 with words for the customer: Lv3 at once, cheered once ----
await api(admin, 'POST', `/admin/levels/users/${cid}/adjust`, { points: 180, note: 'e2e', shown: '平台活动奖励' })
await cust.goto(BASE + '/me')
await cust.waitForSelector(`${tid('lv-cheer')}[data-lv="3"]`)
await shot(cust, 'lvme-05-cheer')
await cust.click(tid('lv-cheer-see'))
await cust.waitForURL(u => u.pathname === '/me/level')
await cust.waitForSelector(`${tid('lv-card')}[data-level="3"]`)
expect(await num(cust, tid('lv-card'), 'data-growth') === first + 180 && await num(cust, tid('lv-gap'), 'data-gap') === 600 - first - 180, `Lv3 with ${first + 180}, ${600 - first - 180} to Lv4`)
expect((await cust.locator(tid('lv-also')).innerText()).includes('2'), 'Lv4 also asks for 3 orders: 2 more')
await cust.goto(BASE + '/me')
await cust.waitForSelector(`${tid('me-lv')}[data-lv="3"]`)
await sleep(600)
expect(await cust.locator(tid('lv-cheer')).count() === 0, 'the card is shown once')
await cust.goto(BASE + '/messages/notices')
await cust.locator(tid('msg'), { hasText: '你升到 Lv3 了' }).waitFor()
await cust.locator(tid('msg'), { hasText: '平台活动奖励' }).waitFor()
await shot(cust, 'lvme-06-notices')
step(`+180 by the platform: Lv3 at once, the card cheers it once, two messages`)

// ---- 全部权益 ----
await cust.goto(BASE + '/me/level/perks')
await cust.waitForSelector(tid('lvp-steps'))
expect(await cust.locator(`${tid('lvp-steps')} button`).count() === 9, 'nine levels')
expect(await num(cust, tid('lvp-needs'), 'data-level') === 4 && await cust.getAttribute(tid('lvp-needs'), 'data-state') === 'locked', 'the level to come is open: Lv4')
expect(await cust.getAttribute(`${tid('lvp-needs')} [data-need=growth]`, 'data-ok') === 'false' && await cust.getAttribute(`${tid('lvp-needs')} [data-need=orders]`, 'data-ok') === 'false', 'Lv4: neither the growth nor the 3 orders yet')
expect(await cust.getAttribute(`${tid('lvp-perks')} [data-perk=speak]`, 'data-new') === 'true', 'Lv4 gives more posts a day, new at this level')
await shot(cust, 'lvme-07-perks')
await cust.click(tid('lvp-step-3'))
expect(await cust.getAttribute(tid('lvp-needs'), 'data-state') === 'mine' && await cust.getAttribute(`${tid('lvp-needs')} [data-need=growth]`, 'data-ok') === 'true', 'Lv3 is theirs')
await cust.click(tid('lvp-step-9'))
await cust.waitForSelector(`${tid('lvp-needs')} [data-need=confirm]`)
step('"全部权益": Lv4 is next (growth and 3 orders, more posts a day), Lv3 theirs, Lv9 the platform confirms')

// ---- 别人能看到我的等级 ----
await cust.goto(BASE + '/me/privacy')
await cust.waitForSelector(tid('privacy-level'))
expect(await cust.isChecked(tid('privacy-level')), 'others see the level unless told otherwise')
await cust.click(tid('privacy-level'))
await cust.waitForSelector(tid('privacy-saved'))
expect((await api(cust, 'GET', '/customer/level?brief=1')).shown === false, 'kept to themselves')
await shot(cust, 'lvme-08-privacy')
await cust.click(tid('privacy-level'))
await cust.waitForFunction(() => document.querySelector('[data-testid=privacy-level]').checked)
step('"别人能看到我的等级" is on the privacy page, on by default')

// ---- frozen by the platform, and let go ----
await api(admin, 'POST', `/admin/levels/users/${cid}/freeze`, { days: 30, reason: 'e2e' })
await cust.goto(BASE + '/me/level')
await cust.waitForSelector(`${tid('lv-keep')}[data-safe=false]`)
expect((await cust.locator(tid('lv-keep')).innerText()).includes('冻结'), 'the page says the level is frozen')
await api(admin, 'POST', `/admin/levels/users/${cid}/freeze`, { days: 0 })
await cust.reload()
await cust.waitForSelector(`${tid('lv-keep')}[data-safe=true]`)

// ---- the rules ask for more: told at the next run that the level is at risk ----
const lv = before.defaults.levels.map((l, i) => (i === 2 ? { ...l, min: 300 } : l))
await api(admin, 'PUT', '/admin/levels/rules', rules({ mode: 'on', levels: lv }))
await runNow()
await cust.reload()
await cust.waitForSelector(`${tid('lv-keep')}[data-safe=false]`)
expect(await num(cust, tid('lv-card'), 'data-level') === 3, 'still Lv3: a level goes down at a monthly review only')
expect((await cust.locator(tid('lv-keep')).innerText()).includes(String(300 - first - 180)), `${300 - first - 180} more keeps Lv3`)
await shot(cust, 'lvme-09-at-risk')
await cust.goto(BASE + '/messages/notices')
await cust.locator(tid('msg'), { hasText: 'Lv3 快保不住了' }).waitFor()
await cust.locator(tid('msg'), { hasText: '冻结' }).first().waitFor()
step('frozen and let go, both told; Lv3 raised to 300: still Lv3, "快保不住了" on the page and in a message')

} finally {
  // the rules as they were, for the scripts after this one
  await api(admin, 'PUT', '/admin/levels/rules', { ...before.defaults, hour: before.rules.hour, mode: before.rules.mode }).catch(e => console.log('  the rules were not put back: ' + e.message))
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('level_me: OK')

})().catch(e => { console.error(e); process.exit(1) })
