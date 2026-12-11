// Fines and bonuses, in a real browser (docs/STAFF_REQUEST_DESIGN.md §8.3,
// §8.4, fourth batch second half): the owner fines the cook 150.00 in cash on
// the cash rule — the form shows the Philippines' law, the letter the money;
// the cook reads it on the workbench (the money, the law) and explains; the
// owner lessens it to 100.00 and collects it in cash. A new manager gives the
// order taker an 80.00 bonus in cash: it waits for the owner, who confirms
// and pays it. The manager's fine off the cook's pay, kept on review, the
// owner does not agree to. The owner revokes the first fine and gives the
// cash back (as far as the store owes the cook). The platform turns fines'
// money off for the Philippines: the form offers "只记录" only; on again.
// Usage: BASE_URL=http://localhost:8080 node e2e/discipline2.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, path = '/login') {
  await page.goto(BASE + path)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const has = async (page, sel, text) => {
  await page.waitForFunction(([s, t]) => document.querySelector(s)?.textContent.includes(t), [sel, text])
}
// amounts show as ₱150 or ₱150.00
const hasMoney = async (page, sel, n) => {
  await page.waitForFunction(([s, n]) => new RegExp(`₱\\s*${n}(\\.00)?\\b`).test(document.querySelector(s)?.textContent ?? ''), [sel, n])
}
const tag = String(Date.now()).slice(-6)
const base = '/merchant/branches/1'

const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/login?next=/work')
await cook.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const cookId = ok(await api(cook, 'GET', '/auth/me'), 'me').id
const box = ok(await api(owner, 'GET', `${base}/staff-actions`), 'the box')
const cashier = box.people.find(p => p.role === 'cashier')
if (!cashier) throw new Error('no cashier in the seed data')
expect(box.decides_money, true, 'the owner decides the staff\'s money')
let rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
if (!rules.some(r => r.cat === 'cash')) {
  ok(await api(owner, 'POST', `${base}/store-rules`, { rules: [{ cat: 'cash', body: '收钱当面点清，钱放进钱箱。', level: 'written' }] }), 'a cash rule')
  rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
}
const cash = rules.find(r => r.cat === 'cash')
const dueOf = async () => ok(await api(cook, 'GET', '/work/ledger?branch=1'), 'the cook\'s account').due
const due0 = await dueOf()
const findOne = async (no) => ok(await api(owner, 'GET', `${base}/staff-actions`), 'the box').items.find(x => x.no === no)

// ---- the owner fines the cook 150.00 in cash ----
await owner.goto(BASE + '/merchant/requests?tab=discipline')
await owner.waitForSelector('[data-testid=jg-tab]')
await owner.click('[data-testid=jg-new-fine]')
await owner.waitForSelector('[data-testid=jg-form][data-kind=fine]')
await owner.selectOption('[data-testid=jg-person]', String(cookId))
await owner.selectOption('[data-testid=jg-rule]', String(cash.id))
await has(owner, '[data-testid=jg-law]', '劳动法第 113 条')
await owner.click('[data-testid=jg-money] [data-how=cash]')
await owner.fill('[data-testid=jg-amount]', '150')
await owner.fill('[data-testid=jg-facts]', `E2E ${tag}：交班点钞少了 150。`)
await hasMoney(owner, '[data-testid=jg-letter-amount]', 150)
await has(owner, '[data-testid=jg-letter-law]', '劳动法')
await shot(owner, 'discipline2-fine')
await owner.click('[data-testid=jg-send]')
await owner.waitForSelector('[data-testid=jg-one][data-state=explaining]')
const f1 = await owner.$eval('[data-testid=jg-one]', el => el.dataset.no)
if (!/^FK-/.test(f1)) throw new Error('a fine is numbered FK-: ' + f1)
const x1 = await findOne(f1)
expect(x1.amount, 15000, 'the fine\'s amount')
expect(await dueOf(), due0, 'nothing on the account while the cook may explain')
step(`fine ${f1} of 150.00 sent: the law shown, time to explain`)

// ---- the cook reads it (the money, the law) and explains ----
await cook.goto(BASE + `/work?tab=me&action=${x1.id}`)
await cook.waitForSelector('[data-testid=jg-sheet][data-view=one] [data-testid=jg-w-until]')
await hasMoney(cook, '[data-testid=jg-w-money]', 150)
await has(cook, '[data-testid=jg-w-law]', '劳动法')
await shot(cook, 'discipline2-work-fine')
await cook.fill('[data-testid=jg-w-explain]', '那天找错了零钱，愿意赔一部分。')
await cook.click('[data-testid=jg-w-explain-send]')
await cook.waitForSelector('[data-testid=jg-w-explained]')
step('the cook saw the money and the law, and explained')

// ---- the owner lessens it to 100.00 and collects it in cash ----
await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${x1.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f1}"][data-state=review]`)
await owner.click('[data-testid=jg-review] [data-result=lessen]')
await owner.fill('[data-testid=jg-review-amount]', '100')
await owner.fill('[data-testid=jg-review-note]', '第一次，按一半多一点罚。')
await owner.click('[data-testid=jg-review-go]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f1}"][data-state=effective]`)
await hasMoney(owner, '[data-testid=jg-one-money]', 100)
await hasMoney(owner, '[data-testid=jg-one-money]', 150)
expect(await dueOf(), due0 - 10000, 'the fine on the cook\'s account')
await owner.click('[data-testid=jg-collect]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=receive]')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=jg-moved]')
await hasMoney(owner, '[data-testid=jg-moved]', 100)
expect(await dueOf(), due0, 'the fine handed in')
await shot(owner, 'discipline2-collected')
step(`${f1} lessened to 100.00 on review and collected in cash`)

// ---- a manager's bonus waits for the owner ----
const mgrName = `mgr${tag}`
ok(await api(owner, 'POST', `${base}/staff`, { username: mgrName, password: 'demo1234', display_name: `经理${tag}`, role: 'manager' }), 'a manager')
const mgr = await open({ width: 1366, height: 860 })
await login(mgr, mgrName)
await mgr.waitForURL('**/merchant/**')
await mgr.goto(BASE + '/merchant/requests?tab=discipline')
await mgr.waitForSelector('[data-testid=jg-tab]')
await mgr.click('[data-testid=jg-new-praise]')
await mgr.waitForSelector('[data-testid=jg-form][data-kind=reward]')
await mgr.click('[data-testid=jg-reward-level] [data-level=bonus]')
await mgr.selectOption('[data-testid=jg-person]', String(cashier.id))
await mgr.click('[data-testid=jg-money] [data-how=cash]')
await mgr.fill('[data-testid=jg-amount]', '80')
await mgr.waitForSelector('[data-testid=jg-owner-confirms]')
await mgr.fill('[data-testid=jg-facts]', `E2E ${tag}：周末一个人顶了两个人的班。`)
await mgr.click('[data-testid=jg-send]')
await mgr.waitForSelector('[data-testid=jg-one][data-state=confirm]')
const b1 = await mgr.$eval('[data-testid=jg-one]', el => el.dataset.no)
const xb = await findOne(b1)
step(`bonus ${b1} of 80.00 by the manager waits for the owner`)

await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${xb.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${b1}"] [data-testid=jg-confirm]`)
await owner.click('[data-testid=jg-confirm-ok]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${b1}"][data-state=effective]`)
await owner.click('[data-testid=jg-pay]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=jg-moved]')
await hasMoney(owner, '[data-testid=jg-moved]', 80)
step(`the owner confirmed ${b1} and paid it from the drawer`)

// ---- the manager's fine off the cook's pay: the owner does not agree ----
const f2 = ok(await api(mgr, 'POST', `${base}/staff-actions`, { kind: 'fine', level: 'fine', user_id: cookId, rule_id: cash.id,
  facts: `E2E ${tag}：又少了 50。`, amount: 5000, how: 'payroll', send: true }), 'the manager\'s fine')
ok(await api(cook, 'POST', `/work/actions/${f2.id}/ack`), 'the cook signs')
expect(ok(await api(mgr, 'POST', `${base}/staff-actions/${f2.id}/review`, { result: 'keep', note: '' }), 'kept').state, 'confirm', 'kept by the manager')
await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${f2.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f2.no}"] [data-testid=jg-confirm]`)
await owner.click('[data-testid=jg-confirm-no]')
await owner.fill('[data-testid=jg-confirm-note]', '监控里看不清，不罚。')
await owner.click('[data-testid=jg-confirm-no-go]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f2.no}"][data-state=revoked]`)
expect(await dueOf(), due0, 'a fine not agreed to is not on the account')
step(`the manager's fine ${f2.no} kept on review, the owner did not agree`)

// ---- the first fine revoked: the cash goes back ----
await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${x1.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f1}"]`)
await owner.click('[data-testid=jg-revoke]')
await owner.fill('[data-testid=jg-revoke-note]', '后来找到了，是顾客多拿了。')
await owner.click('[data-testid=jg-revoke-go]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${f1}"][data-state=revoked]`)
expect(await dueOf(), due0 + 10000, 'revoked: booked back')
const back = Math.max(0, Math.min(10000, due0 + 10000))
if (back > 0) {
  await owner.click('[data-testid=jg-give-back]')
  await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
  await owner.click('[data-testid=pay-go]')
  await owner.waitForSelector('[data-testid=jg-give-back]', { state: 'detached' })
} else if (await owner.$('[data-testid=jg-give-back]')) {
  throw new Error('the cook owes the store: nothing to give back')
}
expect(await dueOf(), due0 + 10000 - back, 'given back')
step(`${f1} revoked, ${back / 100} given back`)

// ---- the platform turns fines' money off for the Philippines ----
const admin = await open({ width: 1366, height: 860 })
await login(admin, 'admin', '/admin/login')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
await admin.goto(BASE + '/admin/discipline')
await admin.waitForSelector('[data-testid=adj-row][data-cc=PH]')
const ph = '[data-testid=adj-row][data-cc=PH]'
const saved = () => admin.waitForResponse(r => r.url().endsWith('/admin/discipline-countries/PH') && r.request().method() === 'PUT')
await admin.uncheck(`${ph} [data-testid=adj-money]`)
let put = saved()
await admin.click(`${ph} [data-testid=adj-save]`)
expect((await put).status(), 200, 'saved off')
try {
  await owner.goto(BASE + '/merchant/requests?tab=discipline')
  await owner.waitForSelector('[data-testid=jg-tab]')
  await owner.click('[data-testid=jg-new-fine]')
  await owner.waitForSelector('[data-testid=jg-no-money]')
  expect(await owner.locator('[data-testid=jg-money] [data-how]').count(), 1, 'recorded only')
  await owner.waitForSelector('[data-testid=jg-money] [data-how=record].on')
  await shot(owner, 'discipline2-no-money')
  step('fines\' money off for PH: the form offers recorded only')
} finally {
  await admin.check(`${ph} [data-testid=adj-money]`)
  put = saved()
  await admin.click(`${ph} [data-testid=adj-save]`)
  expect((await put).status(), 200, 'saved on')
}
const law = ok(await api(owner, 'GET', `${base}/staff-actions`), 'the box').law
expect(law.fine_money, true, 'on again')
step('on again')

if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
await browser.close()
console.log('discipline2 e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
