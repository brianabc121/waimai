// Perks in customer groups in a real browser (docs/CUSTOMER_GROUP_DESIGN.md,
// second batch): the owner sets the brand's joining gift; a new customer sees
// it on the code's page and finds it with the welcome after joining; the owner
// sends a group coupon and a rush from 发福利 after checking the groups can
// take them; the customer claims the coupon, is reminded of the rush and
// grabs another rush once it opens; a poll is voted on, closed at the desk and
// its results posted; the desk shows the offers left today; the calendar
// keeps a weekly message, a template fills the form, and the numbers show the
// group. The marketing list marks group coupons.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-perks.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const api = async (page, method, path, data, session = 'staff') => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': session } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const stamp = Date.now() % 100000

// ---- the platform: no night hours for this run, room for the offers ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/group-rules', undefined, 'admin')
await api(admin, 'PUT', '/admin/community/group-rules', { ...rulesBefore, quiet_from: 0, quiet_to: 0, offers_day: 6 }, 'admin')
await admin.goto(BASE + '/admin/community/groups?tab=rules')
await admin.waitForSelector(`${tid('cyg-rules')} [data-key=offers_day]`)
expect(await admin.locator(`${tid('cyg-rules')} [data-key=offers_day]`).inputValue() === '6', 'the offers a day on the rules page')
step('the platform rules show the offers a day, the night hours and the brake; this run has no night hours')

try {
// ---- the owner: a fresh group and the brand's joining gift ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const name = `福利群 e2e${stamp}`
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name, speak: 'all', slow_secs: 0, is_default: true })).id
const desk = await api(owner, 'GET', `/merchant/branches/${bid}/groups`)
const code = desk.groups.find(g => g.id === gid).code
// the gift's settings come late: no form to fill in till they are there
let giftNow
const giftHeld = new Promise(r => { giftNow = r })
const giftAsked = owner.waitForRequest(r => r.method() === 'GET' && r.url().includes('/group-gift'))
await owner.route(/\/group-gift(\?|$)/, async r => { await giftHeld; await r.continue() }, { times: 1 })
await owner.goto(BASE + '/merchant/groups/perks?tab=gift')
await giftAsked
expect(await owner.locator(tid('gpk-gift')).count() === 0, 'the gift\'s form waits for its settings')
giftNow()
await owner.waitForSelector(tid('gpk-gift'))
await owner.check(tid('gpk-gift-on'))
await owner.fill(tid('gpk-gift-value'), '20')
await owner.click(tid('gpk-gift-save'))
await owner.waitForSelector(`${tid('gpk-note')}:has-text("进群礼已保存")`)
await shot(owner, 'gpk-01-gift')
step(`group #${gid} (code ${code}); the joining gift is ₱20 off`)

// ---- a new customer: the gift on the code's page, then with the welcome ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(`${BASE}/g/${code}?from=qr`)
await cust.waitForSelector(`${tid('gj-gift')}:has-text("进群送")`)
await shot(cust, 'gpk-02-join-gift')
await cust.click(tid('gj-join'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
// back from signing in to join, the customer is put in without a second tap
await cust.waitForURL(/\/groups\/\d+$/)
await cust.waitForSelector(`${tid('gc-gift')}[data-status=unused]`)
await shot(cust, 'gpk-03-welcome-gift')
step('the code\'s page offers the gift; after joining it is in the customer\'s account, shown with the welcome')

// ---- a group coupon, checked first ----
await owner.goto(`${BASE}/merchant/groups/perks?tab=coupon&g=${gid}`)
await owner.waitForSelector(`${tid('gpk-group')}[data-id="${gid}"] input:checked`)
await owner.click(tid('pkf-kind-store_free'))
await owner.fill(tid('pkf-value'), '5')
await owner.fill(tid('pkf-total'), '10')
await owner.fill(tid('pkf-note'), `群友专享 5 元 e2e${stamp}`)
await owner.click(tid('gpk-check-btn'))
await owner.waitForSelector(`${tid('gpk-checks')}.ok`)
await shot(owner, 'gpk-04-coupon-form')
await owner.click(tid('gpk-send'))
await owner.waitForSelector(`${tid('gpk-note')}:has-text("已发到 1 个群")`)
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=coupon]`)
step('发福利 checks the group can take the coupon, then sends it; it is in the list below')

const coupon = cust.locator(`${tid('perk')}[data-kind=coupon]`)
await coupon.waitFor({ timeout: 40000 })
await coupon.locator(tid('perk-claim')).click()
await cust.waitForSelector(`${tid('perk')}[data-kind=coupon][data-claimed=true] ${tid('perk-use')}`)
await cust.waitForSelector(`${tid('gc-notice-line')}:has-text("已放进你的账户")`)
step('the customer claims the group coupon on its card')

// ---- a rush: announced, a reminder; another opens in a minute and is grabbed ----
await owner.click(tid('gpk-t-rush'))
await owner.click(tid('pkf-kind-store_threshold'))
await owner.fill(tid('pkf-value'), '50')
await owner.fill(tid('pkf-threshold'), '300')
await owner.fill(tid('pkf-total'), '30')
await owner.selectOption(tid('pkf-starts'), '5')
await owner.click(tid('gpk-send'))
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=rush][data-state=early]`)
const early = cust.locator(`${tid('perk')}[data-kind=rush][data-state=early]`)
await early.waitFor({ timeout: 40000 })
expect(/\d\d:\d\d:\d\d/.test((await early.locator(tid('perk-countdown')).innerText()).replace(/\s/g, '')), 'the countdown')
await early.locator(tid('perk-remind')).click()
await cust.waitForSelector(`${tid('perk')}[data-kind=rush][data-state=early] ${tid('perk-remind')}:has-text("已设提醒")`)
await shot(cust, 'gpk-05-rush-early')
await api(owner, 'POST', `/merchant/branches/${bid}/group-perks`, { kind: 'rush', brand_id: 0, group_ids: [gid], starts_in: 1, note: '',
  coupon: { name: '', kind: 'store_free', value: 300, threshold: 0, valid_days: 3, total: 5, per_customer: null } })
const grab = cust.locator(`${tid('perk')}[data-kind=rush][data-state=ok] ${tid('perk-claim')}`)
await grab.waitFor({ timeout: 110000 })
await shot(cust, 'gpk-06-rush-on')
await grab.click()
await cust.waitForSelector(`${tid('perk')}[data-kind=rush][data-claimed=true] ${tid('perk-use')}`)
step('a rush shows its countdown and takes a reminder; another opens after its minute on its own and is grabbed')

// ---- a poll: voted, closed at the desk, the results posted ----
await owner.click(tid('gpk-t-poll'))
await owner.fill(tid('pkf-question'), `下周新品选哪个 e2e${stamp}`)
await owner.locator(tid('pkf-option')).nth(0).fill('小炒黄牛肉')
await owner.locator(tid('pkf-option')).nth(1).fill('外婆菜炒蛋')
await owner.click(tid('gpk-send'))
await owner.waitForSelector(`${tid('gpk-row')}[data-kind=poll]`)
const poll = cust.locator(`${tid('perk')}[data-kind=poll]`).first()
await poll.waitFor({ timeout: 40000 })
await poll.locator(tid('perk-option')).first().click()
await poll.locator(tid('perk-count')).first().waitFor()
expect((await poll.locator(tid('perk-count')).first().innerText()).startsWith('100%'), 'the vote counts')
await shot(cust, 'gpk-07-poll')
await owner.goto(`${BASE}/merchant/groups?g=${gid}`)
const deskPoll = owner.locator(`${tid('perk')}[data-kind=poll][data-state=ok]`).first()
await deskPoll.waitFor()
await deskPoll.locator(tid('perk-end')).click()
await owner.waitForSelector(`${tid('perk')}[data-kind=poll][data-state=ended] ${tid('perk-result')}`)
await owner.locator(`${tid('perk')}[data-kind=poll][data-state=ended] ${tid('perk-result')}`).first().click()
await owner.waitForSelector(`${tid('gd-note')}:has-text("投票结果已发到群里")`)
await cust.waitForSelector(`${tid('gm')}[data-kind=perk]:has-text("投票结果")`, { timeout: 40000 })
step('the customer votes and sees the counts; the desk closes the poll and posts its results')

// ---- the desk: the offers left today, the 福利 tab ----
const left = owner.locator(tid('gd-offers'))
await left.waitFor()
expect((await left.innerText()).includes('今天还能发 3 条'), `three offers left today: ${await left.innerText()}`)
await owner.click(tid('gd-t-perks'))
await owner.waitForSelector(`${tid('gd-perk-row')}[data-kind=coupon]`)
await shot(owner, 'gpk-08-desk')
step('the desk shows the offers left today over the box, and the perks of the group')

// ---- the calendar and the numbers ----
await owner.goto(`${BASE}/merchant/groups/plan`)
await owner.waitForSelector(tid('gpl-week'))
await owner.click(tid('gpl-new'))
await owner.fill(tid('gpl-body'), `午市开始啦 e2e${stamp}`)
await owner.fill(tid('gpl-at'), '10:30')
await owner.click(tid('gpl-save'))
await owner.waitForSelector(`${tid('gpl-note')}:has-text("已保存")`)
await owner.waitForSelector(`${tid('gpl-row')}[data-status=active]:has-text("e2e${stamp}")`)
await owner.waitForSelector(`${tid('gpl-chip')}:has-text("e2e${stamp}")`)
await owner.selectOption(tid('gpl-tpl'), 'lunch')
await owner.locator(tid('gpl-tpl-item')).first().click()
await owner.waitForSelector(`${tid('gpl-w-coupon')}.on`)
await owner.locator('.sheet-mask').click({ position: { x: 5, y: 5 } })
expect(Number(await owner.locator(tid('gpl-members')).innerText()) >= 1, 'the numbers count the member')
await shot(owner, 'gpk-09-plan')
step('the calendar keeps a weekly message on its days; a template fills the form; the numbers count the group')

// ---- the marketing list marks group coupons ----
await owner.goto(`${BASE}/merchant/promos?tab=coupons`)
await owner.waitForSelector(tid('claim-group-tag'))
step('the store\'s coupons list the group coupons, marked 群专享')

// the store's phone: the perks page in one column
await owner.setViewportSize({ width: 390, height: 844 })
await owner.goto(`${BASE}/merchant/groups/perks?tab=rush`)
await owner.waitForSelector(tid('gpk-form'))
await shot(owner, 'gpk-10-perks-phone')
} finally {
  await api(admin, 'PUT', '/admin/community/group-rules', rulesBefore, 'admin').catch(() => null)
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group perks: all good')
})().catch(e => { console.error(e); process.exit(1) })
