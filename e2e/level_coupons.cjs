// 等级券 in a real browser (docs/USER_LEVEL_DESIGN.md §8.2, DJ35; the third
// part). The platform sets the Philippines' level coupons on its levels'
// page (the suggested amounts, one changed by hand, a minimum under the
// amount refused), sees in "试算" what they would come to, switches them and
// the levels on and saves; the two batches show read-only with the
// platform's other coupons. A customer who goes up to Lv3 gets the Lv3
// upgrade coupon "满₱200减₱25": said on the card that cheers the level, in a
// message, under "全部权益" (with the month's coupon of Lv5) and in "我的优惠".
// An order of ₱159 is short of the minimum and the coupon says by how much;
// with a tea it is ₱228 and the coupon takes ₱25 off, paid by the platform;
// cancelled, the coupon is hers again. Frozen by the platform, her unused
// coupon is void.
// Usage: BASE_URL=http://localhost:8080 node e2e/level_coupons.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// "₱1,234.50" → 123450
const cents = (s) => Math.round(Number(String(s).replace(/[^0-9.]/g, '')) * 100)

const admin = await open({ width: 1280, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const before = await api(admin, 'GET', '/admin/levels/rules')
const plain = (mode) => ({ ...before.defaults, hour: before.rules.hour, mode })
await api(admin, 'PUT', '/admin/levels/rules', plain('watch'))
// The day's run is the worker's, at the rules' hour (Manila): what follows
// keeps clear of that minute.
for (;;) {
  const v = await api(admin, 'GET', '/admin/levels/rules')
  const next = Date.parse(v.next_run), last = next - 86400e3
  if (v.last_run && next - Date.now() > 240e3 && Date.now() - last > 150e3) break
  console.log('  waiting for the day\'s run to be over…')
  await sleep(10000)
}
let cid = 0

try {

// ---- Ann signs in with a number of the Philippines; Lv1 ----
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const ann = await open({ width: 390, height: 844 })
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
await ann.click('.item:has-text("卤肉饭") .stepper button.fill')
await ann.click('.cartbar .btn.primary')
await customerLogin(ann, local, { pickup: true })
cid = (await api(ann, 'GET', '/customer/me')).id
expect(await ann.locator(tid('coupon-line') + '.plat').count() === 0, 'no platform coupon before the levels give one')
step(`Ann (#${cid}) signs in with +63 ${local} and has 卤肉饭 ₱159 in the basket`)

// ---- the platform sets the Philippines' level coupons on its page ----
await admin.goto(BASE + '/admin/levels')
await admin.waitForSelector(tid('lv-coupons'))
await admin.click(tid('lv-cp-country-PH'))
expect(await admin.locator(tid('lv-cp-country-PH')).getAttribute('data-state') === 'unset', 'nothing set for the Philippines yet')
await admin.click(tid('lv-cp-start'))
await admin.click(tid('lv-cp-ref'))
expect(await admin.inputValue(tid('lv-cp-up-3')) === '20' && await admin.inputValue(tid('lv-cp-up-min-3')) === '200', 'the suggested Lv3 upgrade coupon: ₱20 over ₱200')
expect(await admin.inputValue(tid('lv-cp-month-5')) === '30' && await admin.inputValue(tid('lv-cp-month-min-5')) === '300' && await admin.inputValue(tid('lv-cp-month-3')) === '',
  'the suggested month\'s coupons begin at Lv5: ₱30 over ₱300')
await admin.fill(tid('lv-cp-up-3'), '25')
await admin.check(tid('lv-cp-on'))
expect(await admin.locator(tid('lv-cp-mode')).count() === 1, 'told that nothing is given while the switch is not on')
// a minimum under the amount is refused by "试算", which reads the rules as the saving does
await admin.fill(tid('lv-cp-up-min-3'), '10')
await admin.click(tid('lv-try'))
await admin.waitForSelector(tid('lv-error'))
await admin.click(tid('lv-tab-levels'))
await admin.fill(tid('lv-cp-up-min-3'), '200')
await admin.click(tid('lv-mode-on'))
expect(await admin.locator(tid('lv-cp-mode')).count() === 0, 'the switch chosen: given')
await admin.locator(tid('lv-coupons')).scrollIntoViewIfNeeded()
await shot(admin, 'lvcp-01-set')
await admin.click(tid('lv-try'))
await admin.waitForSelector(tid('lv-try-out'), { timeout: 60000 })
const cost = admin.locator(`${tid('lv-try-cost')}[data-country=PH]`)
await cost.waitFor()
expect(await cost.getAttribute('data-on') === 'true', '"试算" has the Philippines\' coupons, on')
await cost.scrollIntoViewIfNeeded()
await shot(admin, 'lvcp-02-try')
await admin.click(tid('lv-save'))
await admin.waitForSelector(tid('lv-saved'))
expect(asked.some(m => m.includes('要打开吗')), 'switching the levels on is asked once more')
const saved = (await api(admin, 'GET', '/admin/levels/rules')).rules
expect(saved.mode === 'on' && saved.coupons.PH.on && saved.coupons.PH.days === 30 && saved.coupons.PH.up[2].value === 2500 && saved.coupons.PH.up[2].min === 20000
  && saved.coupons.PH.up[0].value === 0 && saved.coupons.PH.month[4].value === 3000, 'saved: on, 30 days, Lv3 ₱25 over ₱200, Lv1 none, Lv5 ₱30 a month')
step('the platform fills the suggested amounts for the Philippines, makes Lv3\'s ₱25, is refused a minimum under the amount, tries (the cost by country) and saves with the levels on')

// ---- the two batches, read-only with the platform's other coupons ----
await admin.goto(BASE + '/admin/coupons')
await admin.waitForSelector(tid('admin-coupons'))
for (const source of ['level_up', 'level_month']) {
  const row = admin.locator(`${tid('apc-row')}[data-source=${source}]`)
  await row.waitFor()
  expect(await row.locator(tid('apc-level-go')).count() === 1 && await row.locator('button').count() === 0, `${source}: set under 用户等级, nothing to press here`)
}
const batches = (await api(admin, 'GET', '/admin/coupons')).batches.filter(b => b.source === 'level_up' || b.source === 'level_month')
expect(batches.length === 2 && batches.every(b => b.country_code === 'PH' && b.status === 'active' && b.currency === 'PHP'), 'two batches of the Philippines, running, in pesos')
const refused = await admin.request.fetch(BASE + `/api/v1/admin/coupons/${batches[0].id}/status`, { method: 'POST', data: { status: 'ended' }, headers: { 'X-Requested-With': 'e2e' } })
expect(refused.status() === 409 || refused.status() === 422 || refused.status() === 400, 'a level batch cannot be ended from the coupons page: ' + refused.status())
await shot(admin, 'lvcp-03-batches')
step('"平台券" lists 等级升级券 and 等级每月券 of the Philippines, read-only, with a link to 用户等级')

// ---- Ann goes up to Lv3: the upgrade coupon ----
await api(admin, 'POST', `/admin/levels/users/${cid}/adjust`, { points: 200, note: 'e2e' })
const u = await api(admin, 'GET', `/admin/levels/users/${cid}`)
expect(u.level === 3 && u.coupons.length === 1 && u.coupons[0].kind === 'up' && u.coupons[0].level === 3 && u.coupons[0].value === 2500 && u.coupons[0].min === 20000
  && u.coupons[0].status === 'available', 'Lv3 and its upgrade coupon, once: ' + JSON.stringify(u.coupons))
await admin.goto(BASE + '/admin/levels')
await admin.waitForSelector(tid('lv-levels'))
await admin.click(tid('lv-tab-users'))
await admin.fill(tid('lv-q'), '+63' + local)
await admin.click(`${tid('lv-user')}[data-id="${cid}"]`)
const grant = admin.locator(`${tid('lv-grant')}[data-kind=up][data-level="3"][data-status=available]`)
await grant.waitFor()
expect((await grant.innerText()).includes('满₱200减₱25'), 'the platform sees what she was given: ' + await grant.innerText())
await grant.scrollIntoViewIfNeeded()
await shot(admin, 'lvcp-04-user')

await ann.goto(BASE + '/me')
await ann.waitForSelector(`${tid('lv-cheer')}[data-lv="3"]`)
const gift = await ann.locator(tid('lv-cheer-gift')).innerText()
expect(gift.includes('满₱200减₱25') && gift.includes('我的优惠'), 'the card says the coupon is hers: ' + gift)
await shot(ann, 'lvcp-05-cheer')
await ann.click(tid('lv-cheer-ok'))
await ann.waitForSelector(tid('lv-cheer'), { state: 'detached' })
await ann.goto(BASE + '/messages/notices')
await ann.locator(tid('msg'), { hasText: 'Lv3 升级券到了：满₱200减₱25' }).waitFor()
await ann.goto(BASE + '/me/level/perks')
await ann.waitForSelector(tid('lvp-steps'))
await ann.click(tid('lvp-step-3'))
const up3 = await ann.locator(`${tid('lvp-perks')} [data-perk=coupon_up]`).innerText()
expect(up3.includes('满₱200减₱25') && up3.includes('30'), 'Lv3\'s upgrade coupon under 全部权益, good for 30 days: ' + up3)
expect(await ann.locator(`${tid('lvp-perks')} [data-perk=coupon_month]`).count() === 0, 'Lv3 has no coupon each month')
await ann.click(tid('lvp-step-5'))
const month5 = await ann.locator(`${tid('lvp-perks')} [data-perk=coupon_month]`).innerText()
expect(month5.includes('满₱300减₱30') && (await ann.locator(`${tid('lvp-perks')} [data-perk=coupon_up]`).innerText()).includes('满₱400减₱50'), 'Lv5: ₱50 on going up, ₱30 each month: ' + month5)
await ann.locator(tid('lvp-perks')).scrollIntoViewIfNeeded()
await shot(ann, 'lvcp-06-perks')
await ann.goto(BASE + '/me/coupons')
const mine = ann.locator(tid('my-coupon'), { hasText: 'Lv3' })
await mine.waitFor()
const mineText = await mine.innerText()
expect(mineText.includes('₱25') && mineText.includes('₱200') && mineText.includes('菲律宾'), '"我的优惠" has it, for stores of the Philippines: ' + mineText)
await shot(ann, 'lvcp-07-mine')
step('+200 by the platform: Ann is Lv3 and has the Lv3 upgrade coupon 满₱200减₱25 (the card, a message, 全部权益, 我的优惠; the platform sees it on her page)')

// ---- ₱159 is short of the minimum; with a tea the coupon takes ₱25 off ----
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
await ann.click('.cartbar .btn.primary')
await customerLogin(ann, null, { pickup: true })
await ann.waitForSelector(tid('coupon-row'))
expect(await ann.locator(tid('coupon-line') + '.plat').count() === 0, '₱159 of goods: the coupon is not used')
await ann.click(tid('coupon-row'))
await ann.waitForSelector(tid('coupon-sheet'))
const why = await ann.locator(`${tid('coupon-sheet')} .cp.platform_free`).innerText()
// 200 − 159 = 41; while the demo's 夜宵九折 is on (22:00–02:00 in Manila) the goods count as 143.10 and it is 56.90
const short = why.includes('₱41') ? '₱41' : '₱56.9'
expect(why.includes(short), 'and says it is ₱41 short (₱56.90 during 夜宵九折): ' + why)
await shot(ann, 'lvcp-08-short')
await ann.click(tid('coupon-done'))
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
await ann.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await ann.click('.cartbar .btn.primary')
await customerLogin(ann, null, { pickup: true })
const line = ann.locator(tid('coupon-line') + '.plat')
await line.waitFor()
expect(cents((await line.innerText()).split('−').pop()) === 2500, 'the platform coupon takes ₱25 off: ' + await line.innerText())
await ann.locator(tid('coupon-row')).scrollIntoViewIfNeeded()
await shot(ann, 'lvcp-09-checkout')
await ann.fill('input[autocomplete=name]', '阿安')
await ann.locator('.bottombar .btn.primary').click()
await ann.waitForURL('**/o/**')
await ann.waitForSelector(tid('status'))
const token = new URL(ann.url()).pathname.split('/').pop()
const order = await api(ann, 'GET', `/customer/orders/${token}`)
const used = order.discounts.find(d => d.kind === 'platform_free')
expect(used && used.amount === 2500 && used.funded_by === 'platform' && order.totals.platform_subsidy === 2500, 'the order has the coupon, paid by the platform: ' + JSON.stringify(order.discounts))
// the store's prices hold the tax: goods 228.00 + packaging 10.00, less the coupon's 25.00 (and what the store's own offers of the hour take)
const others = order.totals.discount - 2500
expect(order.totals.subtotal === 22800 && others >= 0 && order.totals.total === 22800 + 1000 - others - 2500, `₱228 + ₱10 − ₱25 (and the store's own ${others / 100}): ${JSON.stringify(order.totals)}`)
expect((await api(admin, 'GET', `/admin/levels/users/${cid}`)).coupons[0].status === 'used', 'the coupon is used')
await ann.locator('.od-sums').scrollIntoViewIfNeeded()
await shot(ann, 'lvcp-10-order')
step(`₱159 is ${short} short and the coupon says so; ₱228 of goods: ₱25 off, the platform's; the order is ₱${order.totals.total / 100}`)

// ---- cancelled before the store took it: the coupon is hers again ----
await ann.click(tid('act-cancel'))
await ann.waitForSelector(`${tid('status')}:has-text("已取消")`)
expect((await api(admin, 'GET', `/admin/levels/users/${cid}`)).coupons[0].status === 'available', 'the order cancelled, the coupon is back')
await ann.goto(BASE + '/me/coupons')
await ann.locator(tid('my-coupon'), { hasText: 'Lv3' }).waitFor()
step('she cancels the order: the coupon is back in 我的优惠')

// ---- frozen by the platform: the unused coupon is void ----
await api(admin, 'POST', `/admin/levels/users/${cid}/freeze`, { days: 30, reason: 'e2e' })
expect((await api(admin, 'GET', `/admin/levels/users/${cid}`)).coupons[0].status === 'void', 'frozen: the unused level coupon is void')
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
for (const d of ['卤肉饭', '冰柠檬茶']) await ann.click(`.item:has-text("${d}") .stepper button.fill`)
await ann.click('.cartbar .btn.primary')
await customerLogin(ann, null, { pickup: true })
await ann.waitForSelector('.totals')
expect(await ann.locator(tid('coupon-line') + '.plat').count() === 0, 'and the same ₱228 of goods no longer has it taken off')
step('the platform freezes her level: the coupon she had not used is void')

} finally {
  // as it was, for the scripts after this one
  const undo = async (what, f) => f().catch(e => console.log(`  ${what} not put back: ${e.message}`))
  if (cid) await undo('the freeze', () => api(admin, 'POST', `/admin/levels/users/${cid}/freeze`, { days: 0 }))
  await undo('the levels\' rules', () => api(admin, 'PUT', '/admin/levels/rules', plain(before.rules.mode)))
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('level_coupons: OK')

})().catch(e => { console.error(e); process.exit(1) })
