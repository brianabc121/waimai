// 用户等级 in the platform's back office, in a real browser
// (docs/USER_LEVEL_DESIGN.md §11, first part: worked out and seen by the
// platform alone). A new customer's first order is completed and nothing
// moves: the levels are worked out once a day, the customer's page says
// "等下一次每天计算". "现在重算" takes it in: ⌊paid ÷ ₱10⌋ + 2 for the order
// + 20 for the first one, still Lv1 (Lv2 asks for 50). Lv2 lowered to 22 on
// the page says "有没保存的改动" and cannot be saved before "试算", which
// counts the customer among those who go up; saved, it is noted, and nobody
// moves before the next run. What the platform does to one customer counts
// at once: +180 by hand is Lv3 (200), "确认刷分" on the order and the first
// order leaves the 180 and Lv2 at once, a freeze is listed under "冻结".
// Usage: BASE_URL=http://localhost:8080 node e2e/levels.cjs   (needs seed data and OTP_DEV_ECHO=true)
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

const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const before = await api(admin, 'GET', '/admin/levels/rules')
await api(admin, 'PUT', '/admin/levels/rules', { ...before.defaults, hour: before.rules.hour })
// The day's run is the worker's, at the rules' hour (Manila): what follows
// says that nothing moves before a run, so it keeps clear of that minute.
for (;;) {
  const v = await api(admin, 'GET', '/admin/levels/rules')
  const next = Date.parse(v.next_run), last = next - 86400e3
  if (v.last_run && next - Date.now() > 240e3 && Date.now() - last > 150e3) break
  console.log('  waiting for the day\'s run to be over…')
  await sleep(10000)
}

try {

// ---- the page as it comes ----
await admin.goto(BASE + '/admin')
await admin.click(tid('nav-levels'))
await admin.waitForSelector(tid('lv-levels'))
expect(await admin.locator(tid('lv-mode-watch')).evaluate(e => e.classList.contains('on')), '"只算不显示" is the switch')
expect(!(await admin.isDisabled(tid('lv-mode-on'))), '"打开" can be chosen (e2e/level_seen.cjs switches it on)')
expect(await admin.locator(tid('lv-level')).count() === 9, 'nine levels')
expect(await admin.inputValue(tid('lv-min-2')) === '50' && await admin.inputValue(tid('lv-min-9')) === '20000', 'the default thresholds are on the page')
expect(await admin.isChecked(tid('lv-confirm-9')) && !(await admin.isChecked(tid('lv-confirm-8'))), 'Lv9 is the platform\'s to confirm')
expect(await admin.inputValue(tid('lv-hour')) === String(before.rules.hour), 'the hour of the day\'s run')
expect(await admin.isDisabled(tid('lv-save')), 'nothing to save yet')
await shot(admin, 'lv-01-levels')
await admin.click(tid('lv-tab-acts'))
await admin.waitForSelector(tid('lv-class-spend'))
expect(await admin.inputValue(tid('lv-pts-order')) === '2' && await admin.inputValue(tid('lv-pts-first')) === '20' && await admin.inputValue(tid('lv-per-PHP')) === '10', '₱10 a point, 2 an order, 20 the first')
expect(await admin.inputValue(tid('lv-pts-strike')) === '50' && await admin.isChecked(tid('lv-on-meetup_host')) && await admin.isChecked(tid('lv-on-post_hot')), 'what is taken away reads as a plain number; meetups and hot posts are on')
expect(await admin.isChecked(tid('lv-s-crowd')) && await admin.inputValue(tid('lv-s-crowd-min')) === '200' && await admin.inputValue(tid('lv-s-crowd-share')) === '50'
  && await admin.inputValue(tid('lv-s-crowd-same')) === '0', '"可疑": the people behind the points are looked at from 200 points on for new accounts, not for "the same few"')
await shot(admin, 'lv-02-acts')
step('"用户等级" is under 商家: nine levels, "只算不显示", the points of each thing')

// ---- somebody saves the rules while this page has a change of its own ----
await admin.click(tid('lv-tab-levels'))
await admin.fill(tid('lv-min-2'), '55')
await admin.waitForSelector(tid('lv-dirty'))
const other = (await api(admin, 'GET', '/admin/levels/rules')).rules
await api(admin, 'PUT', '/admin/levels/rules', { ...other, hold_days: other.hold_days + 1 })
await admin.click(tid('lv-try'))
await admin.waitForSelector(`${tid('lv-save')}:not([disabled])`, { timeout: 60000 })
await admin.click(tid('lv-save'))
await admin.waitForSelector(tid('lv-newer'))
await admin.click(tid('lv-tab-levels'))
expect(await admin.inputValue(tid('lv-min-2')) === '55', 'the change made here is still here')
const kept = (await api(admin, 'GET', '/admin/levels/rules')).rules
expect(kept.hold_days === other.hold_days + 1 && kept.levels[1].min === other.levels[1].min, 'nothing was written over')
await admin.click(tid('lv-newer-read'))
await admin.waitForSelector(tid('lv-newer'), { state: 'detached' })
await admin.waitForFunction(() => document.querySelector('[data-testid=lv-min-2]').value === '50')
await api(admin, 'PUT', '/admin/levels/rules', other)
step('the rules saved by somebody else meanwhile are not written over: the page says so and keeps its own change until they are read')

// ---- a customer's first order, completed ----
const owner = await open({ width: 1280, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
// numbers start again each business day: the newest one with the number is this one
const deskOrder = async (no) => {
  const all = []
  for (const scope of ['active', 'history']) {
    const l = await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)
    all.push(...l.orders.filter(x => x.public_no === no))
  }
  if (!all.length) throw new Error(`order ${no} is not on the desk`)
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

await admin.click(tid('lv-tab-users'))
await admin.fill(tid('lv-q'), local)
const row = admin.locator(tid('lv-user'))
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=lv-user]').length === 1)
const cid = Number(await row.getAttribute('data-id'))
await row.click()
await admin.waitForSelector(`${tid('lv-detail')}[data-id="${cid}"]`)
expect(await num(admin, tid('lv-detail'), 'data-growth') === 0 && await num(admin, tid('lv-detail'), 'data-level') === 1, 'nothing moved when the order was completed')
await admin.waitForSelector(tid('lv-detail-waiting'))
await shot(admin, 'lv-03-waiting')
step(`the first order (${paid}) is completed: still 0 and Lv1, "等下一次每天计算"`)

// ---- 现在重算 ----
async function runNow() {
  await admin.click(tid('lv-tab-levels'))
  await admin.waitForSelector(tid('lv-run'))
  for (let i = 0; ; i++) {
    await admin.click(tid('lv-run'))
    await admin.waitForSelector(`${tid('lv-run')}:not([disabled])`, { timeout: 60000 })
    await admin.waitForSelector(tid('lv-ran'))
    if (await num(admin, tid('lv-ran'), 'data-left') === 0) break
    expect(i < 10, 'the run does not end')
  }
}
async function openUser() {
  await admin.click(tid('lv-tab-users'))
  await admin.fill(tid('lv-q'), local)
  await admin.locator(`${tid('lv-user')}[data-id="${cid}"]`).click()
  await admin.waitForSelector(`${tid('lv-detail')}[data-id="${cid}"]`)
}
const detail = async () => ({ level: await num(admin, tid('lv-detail'), 'data-level'), growth: await num(admin, tid('lv-detail'), 'data-growth') })
const same = (a, level, growth) => a.level === level && a.growth === growth
await runNow()
expect(await num(admin, tid('lv-ran'), 'data-people') >= 1, 'the run took the customer in')
await openUser()
let d = await detail()
expect(same(d, 1, first), `after the run: Lv1 and ${first}, got Lv${d.level} and ${d.growth}`)
expect(await admin.locator(tid('lv-detail-waiting')).count() === 0, 'nothing waits')
expect(await num(admin, `${tid('lv-score')}[data-class=spend]`, 'data-pts') === first, 'all of it is spending')
expect(await num(admin, `${tid('lv-record')}[data-kind=order]`, 'data-pts') === first - 20 && await num(admin, `${tid('lv-record')}[data-kind=first]`, 'data-pts') === 20, 'the record: the order and the first order')
await shot(admin, 'lv-04-worked-out')
step(`"现在重算": ${first} points (${first - 20} the order, 20 the first one), Lv1`)

// ---- the rules: tried, then saved; in force at the next run ----
await admin.click(tid('lv-tab-levels'))
await admin.fill(tid('lv-min-2'), '22')
await admin.waitForSelector(tid('lv-dirty'))
expect(await admin.isDisabled(tid('lv-save')), 'no saving before "试算"')
await admin.click(tid('lv-try'))
// it can be saved once these rules' own answer is there: until then the page
// still shows the trial of 55 above, when anybody had points by then
await admin.waitForSelector(`${tid('lv-save')}:not([disabled])`, { timeout: 60000 })
await admin.waitForSelector(tid('lv-try-out'))
expect(await num(admin, tid('lv-try-out'), 'data-customers') >= 1 && await num(admin, tid('lv-try-ups'), 'data-n') >= 1, 'the customer is among those who go up')
expect(await num(admin, `${tid('lv-try-level')}[data-n="2"]`, 'data-after') >= 1, 'Lv2 has people after')
await shot(admin, 'lv-05-try')
expect(!(await admin.isDisabled(tid('lv-save'))), 'tried: it can be saved')
await admin.click(tid('lv-save'))
await admin.waitForSelector(tid('lv-saved'))
await admin.click(tid('lv-tab-levels'))
const log = await admin.locator(tid('lv-log')).first().innerText()
expect(log.includes('Lv2') && log.includes('50') && log.includes('22'), `the change is noted: ${log}`)
await openUser()
d = await detail()
expect(same(d, 1, first), 'saving moves nobody')
await admin.waitForSelector(tid('lv-detail-waiting'))
step('Lv2 at 22: "有没保存的改动", saved only after "试算", noted; nobody moves before the next run')
await runNow()
await openUser()
d = await detail()
expect(same(d, 2, first), `the next run: Lv2, got Lv${d.level} and ${d.growth}`)
expect(await num(admin, tid('lv-change'), 'data-to') === 2 && await admin.locator(tid('lv-change')).first().getAttribute('data-reason') === 'up', 'the level change is listed')
step('the next run: Lv2')

// ---- what the platform does to one customer counts at once ----
await admin.click(tid('lv-act-adjust'))
await admin.waitForSelector(tid('lv-dialog-adjust'))
await admin.fill(tid('lv-adjust-points'), '180')
await admin.fill(tid('lv-adjust-note'), 'e2e 活动奖励')
await admin.fill(tid('lv-adjust-shown'), '平台活动奖励')
await admin.click(tid('lv-dialog-ok'))
await admin.waitForSelector(`${tid('lv-detail')}[data-level="3"]`)
d = await detail()
expect(same(d, 3, first + 180), `+180 by hand: Lv3 and ${first + 180}, got ${d.growth}`)
expect(await num(admin, tid('lv-score-adjust'), 'data-pts') === 180, 'the 180 are the platform\'s')
await shot(admin, 'lv-06-adjusted')
step('+180 by hand: Lv3 at once')

await admin.click(tid('lv-act-spam'))
await admin.waitForSelector(tid('lv-spam-box'))
expect(await admin.locator(tid('lv-pick-adjust')).count() === 0, 'the platform\'s own line cannot be gamed')
await admin.check(tid('lv-pick-order'))
await admin.check(tid('lv-pick-first'))
expect(await num(admin, tid('lv-spam-picked'), 'data-pts') === first, 'the lines ticked are the order\'s')
await admin.fill(tid('lv-spam-note'), 'e2e 自买自卖')
await shot(admin, 'lv-07-spam')
await admin.click(tid('lv-spam-ok'))
await admin.waitForSelector(`${tid('lv-detail')}[data-level="2"]`)
d = await detail()
expect(same(d, 2, 180), `"确认刷分": the 180 are left, Lv2 at once; got Lv${d.level} and ${d.growth}`)
expect(await admin.locator(`${tid('lv-record')}[data-void=struck]`).count() === 2, 'the two lines are struck in the record')
expect(await admin.locator(tid('lv-change')).first().getAttribute('data-reason') === 'spam', 'the level change says why')
step('"确认刷分" on the order and the first order: 180 left, Lv2 at once')

await admin.click(tid('lv-act-freeze'))
await admin.waitForSelector(tid('lv-dialog-freeze'))
await admin.fill(tid('lv-freeze-note'), 'e2e 观察')
await admin.click(tid('lv-dialog-ok'))
await admin.waitForSelector(tid('lv-detail-frozen'))
await admin.fill(tid('lv-q'), '')
await admin.click(tid('lv-f-frozen'))
await admin.waitForSelector(`${tid('lv-user')}[data-id="${cid}"]`)
await shot(admin, 'lv-08-frozen')
await admin.click(tid('lv-act-unfreeze'))
await admin.waitForSelector(tid('lv-detail-frozen'), { state: 'detached' })
await admin.waitForSelector(`${tid('lv-user')}[data-id="${cid}"]`, { state: 'detached' })
step('frozen for 30 days: listed under "冻结"; let go')

} finally {
  await api(admin, 'PUT', '/admin/levels/rules', before.rules)
}

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('levels: OK')

})().catch(e => { console.error(e); process.exit(1) })
