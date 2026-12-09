// Staff requests, third batch first half, in a real browser
// (docs/STAFF_REQUEST_DESIGN.md §7): the cook borrows 500.00 in cash on the
// workbench; the owner approves it and pays it from the drawer under
// "待付款"; the cook taps 收到了 under 我的往来 and owes 500.00. The cook claims
// two receipts with photos (200.00 for food, 120.00 for supplies); the owner
// refuses the second with a reason and approves the first, which goes
// against what the cook owes (nothing to pay, 300.00 owed). Under 往来账
// the owner takes the 300.00 back in cash and the cook is square; the day's
// reconciliation has the cash out and in.
// Usage: BASE_URL=http://localhost:8080 node e2e/money.cjs   (needs seed data)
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
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body, key) => page.evaluate(async ([method, path, body, key]) => {
  const headers = { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' }
  if (key) headers['Idempotency-Key'] = key
  const r = await fetch('/api/v1' + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body, key])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const base = '/merchant/branches/1'

// ---- start from a clean slate, so the script can run again ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

let mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const cookId = ok(await api(cook, 'GET', '/auth/me'), 'me').id
for (const r of mine.items) {
  if (r.kind !== 'advance' && r.kind !== 'expense') continue
  if (r.status === 'pending' || r.status === 'returned') ok(await api(cook, 'POST', `/work/requests/${r.id}/withdraw`), 'withdraw')
  else if (r.status === 'approved' && r.kind === 'advance') {
    const full = ok(await api(owner, 'GET', `${base}/requests/${r.id}`), 'a borrowing')
    if (full.money && full.money.paid === 0) ok(await api(owner, 'POST', `${base}/requests/${r.id}/decide`, { action: 'revoke', note: 'e2e' }), 'revoke')
  }
}
let person = ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'the cook\'s account')
for (const m of person.moves) if (m.kind !== 'receive' && !m.received_at && !m.cancelled_at) ok(await api(owner, 'POST', `${base}/staff-money/${m.id}/cancel`), 'cancel')
person = ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'the cook\'s account')
if (person.due < 0) ok(await api(owner, 'POST', `${base}/staff-money/receive`, { user_id: cookId, amount: -person.due, way: 'cash', note: 'e2e' }, `e2e-in-${tag}`), 'square')
if (person.due > 0) {
  const m = ok(await api(owner, 'POST', `${base}/staff-money/pay`, { user_id: cookId, amount: person.due, way: 'cash', note: 'e2e' }, `e2e-out-${tag}`), 'square')
  ok(await api(cook, 'POST', `/work/money/${m.id}/answer`, { got: true }), 'got it')
}
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'square').due, 0, 'the cook starts square')
const day = mine.today
const before = ok(await api(owner, 'GET', `${base}/reconcile?from=${day}&to=${day}`), 'reconcile').cash
step('clean slate: the cook owes nothing and is owed nothing')

// ---- the cook borrows 500.00 in cash ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=my-requests]')
await cook.click('[data-testid=rq-new]')
await cook.click('[data-testid=rq-sheet] [data-kind=advance]')
await cook.waitForSelector('[data-testid=adv-form]')
await cook.fill('[data-testid=adv-amount]', '500')
await cook.click('[data-repay=cash]')
await cook.fill('[data-testid=rq-body]', `E2E 家里急用 ${tag}`)
await shot(cook, 'money-work-advance')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-advance]')
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const adv = mine.items.find(r => r.kind === 'advance' && r.body.endsWith(tag))
if (!adv) throw new Error('the borrowing was not sent')
expect(adv.amount, 50000, 'borrowing 500.00')
expect(adv.status, 'pending', 'it waits')
step(`the cook asked to borrow 500.00 (${adv.no})`)

// ---- the owner approves it and pays it from the drawer under 待付款 ----
await owner.goto(BASE + `/merchant/requests?id=${adv.id}`)
await owner.waitForSelector(`[data-testid=rq-one] [data-request="${adv.no}"] [data-testid=rq-advance]`)
await owner.click('[data-act=approve]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('已批准'), adv.no)
await owner.click('[data-tab=topay]')
await owner.waitForSelector(`[data-no="${adv.no}"]`)
await owner.click(`[data-no="${adv.no}"]`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-pay]')
await owner.click('[data-testid=rq-one] [data-testid=rq-pay]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
expect(await owner.inputValue('[data-testid=pay-amount]'), '500', 'what is left to pay')
await owner.click('[data-testid=pay-sheet] [data-way=cash]')
await shot(owner, 'money-office-pay')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-moves] [data-state=waiting]')
let a = ok(await api(owner, 'GET', `${base}/requests/${adv.id}`), 'the borrowing')
expect(a.money.paid, 50000, 'paid 500.00')
expect(a.money.to_pay, 0, 'nothing left to pay')
step('the owner approved it and paid 500.00 from the drawer')

// ---- the cook: 我的往来, 收到了 ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForFunction(() => /1 笔等你确认收到/.test(document.querySelector('[data-testid=rq-ledger]')?.textContent ?? ''))
await cook.click('[data-testid=rq-ledger]')
await cook.waitForSelector('[data-testid=my-move]')
await shot(cook, 'money-work-ledger')
await cook.click('[data-testid=my-got]')
await cook.waitForFunction(() => !document.querySelector('[data-testid=my-move]'))
await cook.waitForFunction(() => /我欠店里\s*₱\s*500(\.00)?\b/.test(document.querySelector('[data-testid=my-due]')?.textContent ?? ''))
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, -50000, 'the cook owes 500.00')
step('the cook got it and owes 500.00')

// ---- the cook claims two receipts with photos ----
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await cook.click('[data-testid=rq-sheet] .btn.link[aria-label]')
await cook.click('[data-testid=rq-new]')
await cook.click('[data-testid=rq-sheet] [data-kind=expense]')
await cook.waitForSelector('[data-testid=exp-form]')
await cook.fill('[data-receipt="0"] [data-testid=exp-amount]', '200')
await cook.fill('[data-receipt="0"] [data-testid=exp-vendor]', '菜市场')
await cook.setInputFiles('[data-receipt="0"] [data-testid=exp-photo] input', { name: 'r1.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-receipt="0"] img')
await cook.click('[data-testid=exp-add]')
await cook.fill('[data-receipt="1"] [data-testid=exp-amount]', '120')
await cook.fill('[data-receipt="1"] [data-testid=exp-vendor]', '五金店')
await cook.selectOption('[data-receipt="1"] [data-testid=exp-cat]', 'supplies')
await cook.setInputFiles('[data-receipt="1"] [data-testid=exp-photo] input', { name: 'r2.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-receipt="1"] img')
await cook.waitForFunction(() => /2 张，合计\s*₱\s*320(\.00)?\b/.test(document.querySelector('[data-testid=exp-total]')?.textContent ?? ''))
await cook.fill('[data-testid=rq-body]', `E2E 买菜和灯泡 ${tag}`)
await shot(cook, 'money-work-claim')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-receipts]')
await cook.waitForFunction(() => document.querySelectorAll('[data-testid=rq-receipts] [data-receipt] img').length === 2)
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const exp = mine.items.find(r => r.kind === 'expense' && r.body.endsWith(tag))
if (!exp) throw new Error('the claim was not sent')
expect(exp.amount, 32000, 'claiming 320.00')
step(`the cook claimed two receipts with photos (${exp.no})`)

// ---- the owner refuses the second receipt and approves the first ----
await owner.goto(BASE + `/merchant/requests?id=${exp.id}`)
await owner.waitForSelector(`[data-testid=rq-one] [data-request="${exp.no}"] [data-testid=rq-receipts]`)
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=rq-one] [data-testid=rq-receipts] [data-receipt] img').length === 2)
const second = owner.locator('[data-testid=rq-one] [data-testid=rq-receipts] [data-receipt]').nth(1)
await second.locator('[data-call=refuse]').check()
await second.locator('[data-testid=rq-refuse-why]').fill('不是店里用的')
await owner.waitForFunction(() => /通过\s*₱\s*200(\.00)?\b/.test(document.querySelector('[data-testid=rq-receipts-sum]')?.textContent ?? ''))
await shot(owner, 'money-office-claim')
await owner.click('[data-act=approve]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('已批准'), exp.no)
const e = ok(await api(owner, 'GET', `${base}/requests/${exp.id}`), 'the claim')
expect(e.amount, 20000, 'approved 200.00')
expect(e.money.to_pay, 0, 'it went against what the cook owes')
expect(e.receipts.filter(x => x.ok === false).length, 1, 'one receipt refused')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-paid]')
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, -30000, 'the cook owes 300.00')
step('the owner refused the second receipt; 200.00 went against the 500.00 owed')

// ---- 往来账: the owner takes the 300.00 back in cash ----
await owner.click('[data-tab=ledger]')
await owner.waitForSelector('[data-testid=rq-ledger]')
await owner.click(`[data-testid=rq-ledger] [data-person="${adv.user_name}"]`)
await owner.waitForSelector('[data-testid=ledger-person] [data-kind=staff_expense]')
await owner.click('[data-testid=ledger-receive]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=receive]')
expect(await owner.inputValue('[data-testid=pay-amount]'), '300', 'what the cook owes')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=ledger-person] [data-kind=staff_receive]')
await owner.waitForFunction(() => /^₱\s*0(\.00)?$/.test(document.querySelector('[data-testid=ledger-person-due]')?.textContent?.trim() ?? ''))
await shot(owner, 'money-office-ledger')
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, 0, 'square again')
step('the owner took the 300.00 back; the cook is square')

// ---- the day's reconciliation: 500.00 out of the drawer, 300.00 back ----
const after = ok(await api(owner, 'GET', `${base}/reconcile?from=${day}&to=${day}`), 'reconcile').cash
expect((after.staff_out ?? 0) - (before.staff_out ?? 0), 50000, 'cash paid to staff today')
expect((after.staff_in ?? 0) - (before.staff_in ?? 0), 30000, 'cash handed back today')
expect(after.expected - before.expected, -20000, 'the drawer holds 200.00 less')
await owner.goto(BASE + '/merchant/reconcile')
await owner.waitForSelector('[data-testid=rc-cash-staff-out]')
await owner.waitForSelector('[data-testid=rc-cash-staff-in]')
await owner.waitForSelector('[data-testid=rc-staff]')
await shot(owner, 'money-office-reconcile')
step('the reconciliation has the cash paid out and handed back')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('money: all good')
})().catch(e => { console.error(e); process.exit(1) })
