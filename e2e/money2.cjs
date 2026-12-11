// Staff requests, third batch second half, in a real browser
// (docs/STAFF_REQUEST_DESIGN.md §7.3, §7.6, §7.7): the cook asks to buy a
// freezer part for about 300.00 with the store's money first; the owner
// approves it and pays the 300.00 from the drawer, the cook taps 收到了. It
// came to 350.00, over the 330.00 line: the cook hands in the receipt with
// its photo, the owner looks and settles at 350.00, and the store owes the
// cook 50.00, paid in cash. The cook asks for rice the store pays the
// supplier for: the owner pays the supplier 800.00 from the drawer, the cook
// taps 到了, and the day's reconciliation has the cash paid to suppliers.
// The cook borrows 200.00 to come off the pay 100.00 a month: the month's
// sheet shows the 100.00, the owner writes it down, undoes it. The cook asks
// to leave in two weeks; the owner approves and calls it off again.
// Usage: BASE_URL=http://localhost:8080 node e2e/money2.cjs   (needs seed data)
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
let keyN = 0
const key = (what) => `e2e-${what}-${tag}-${++keyN}`

// ---- start from a clean slate, so the script can run again ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

let mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const cookId = ok(await api(cook, 'GET', '/auth/me'), 'me').id
const day = mine.today
const month = day.slice(0, 7)
for (const x of mine.items) {
  if (!['advance', 'purchase', 'resign'].includes(x.kind)) continue
  if (x.status === 'pending' || x.status === 'returned') { ok(await api(cook, 'POST', `/work/requests/${x.id}/withdraw`), 'withdraw'); continue }
  if (x.status !== 'approved') continue
  const r = ok(await api(owner, 'GET', `${base}/requests/${x.id}`), 'a request')
  if (r.kind === 'advance' && r.money && r.money.paid === 0) ok(await api(owner, 'POST', `${base}/requests/${r.id}/decide`, { action: 'revoke', note: 'e2e' }), 'revoke')
  if (r.kind === 'resign' && !r.resign.done_at) ok(await api(owner, 'POST', `${base}/requests/${r.id}/decide`, { action: 'revoke', note: 'e2e' }), 'revoke')
  if (r.kind !== 'purchase') continue
  const p = r.purchase
  if (p.settle === 'check') {
    ok(await api(owner, 'POST', `${base}/requests/${r.id}/settle`, { action: 'approve', receipts: r.receipts.map(x => ({ id: x.id, ok: true, note: '' })) }), 'settle')
  } else if (p.settle === '') {
    for (const s of p.supplier) if (!s.cancelled_at) ok(await api(owner, 'POST', `${base}/staff-money/supplier/${s.id}/cancel`), 'cancel a supplier pay')
    if (p.advanced === 0) ok(await api(owner, 'POST', `${base}/requests/${r.id}/decide`, { action: 'revoke', note: 'e2e' }), 'revoke')
    else {
      ok(await api(cook, 'PUT', `/work/requests/${r.id}/receipts`, { receipts: [] }), 'no receipts')
      ok(await api(cook, 'POST', `/work/requests/${r.id}/settle`), 'settle')
    }
  }
}
for (const l of ok(await api(owner, 'GET', `${base}/payroll?month=${month}`), 'the sheet').lines) {
  if (l.user_id === cookId && l.settled) ok(await api(owner, 'POST', `${base}/payroll/lines/${l.settled.id}/undo`), 'undo the sheet')
}
let person = ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'the cook\'s account')
for (const m of person.moves) if (m.kind !== 'receive' && !m.received_at && !m.cancelled_at) ok(await api(owner, 'POST', `${base}/staff-money/${m.id}/cancel`), 'cancel')
person = ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'the cook\'s account')
if (person.due < 0) ok(await api(owner, 'POST', `${base}/staff-money/receive`, { user_id: cookId, amount: -person.due, way: 'cash', note: 'e2e' }, key('in')), 'square')
if (person.due > 0) {
  const m = ok(await api(owner, 'POST', `${base}/staff-money/pay`, { user_id: cookId, amount: person.due, way: 'cash', note: 'e2e' }, key('out')), 'square')
  ok(await api(cook, 'POST', `/work/money/${m.id}/answer`, { got: true }), 'got it')
}
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'square').due, 0, 'the cook starts square')
const before = ok(await api(owner, 'GET', `${base}/reconcile?from=${day}&to=${day}`), 'reconcile').cash
step('clean slate: the cook owes nothing and is owed nothing')

// ---- the cook asks to buy a freezer part, about 300.00, money first ----
async function newRequest(kind) {
  await cook.goto(BASE + '/work?tab=me')
  await cook.waitForSelector('[data-testid=my-requests] [data-testid=rq-new]')
  await cook.click('[data-testid=rq-new]')
  await cook.click(`[data-testid=rq-sheet] [data-kind=${kind}]`)
}
await newRequest('purchase')
await cook.waitForSelector('[data-testid=buy-form]')
await cook.fill('[data-testid=buy-what]', `E2E 冰柜零件 ${tag}`)
await cook.fill('[data-testid=buy-amount]', '300')
await cook.click('[data-how=advance]')
await cook.fill('[data-testid=buy-vendor]', '五金店')
await shot(cook, 'money2-work-purchase')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-purchase]')
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const buy = mine.items.find(r => r.kind === 'purchase' && r.title.endsWith(tag))
if (!buy) throw new Error('the purchase was not sent')
expect(buy.amount, 30000, 'a budget of 300.00')
expect(buy.purchase.line, 33000, 'the line 10% over')
step(`the cook asked to buy for about 300.00 (${buy.no})`)

// ---- the owner approves it and pays the 300.00 first ----
async function approve(r) {
  await owner.goto(BASE + `/merchant/requests?id=${r.id}`)
  await owner.waitForSelector(`[data-testid=rq-one] [data-request="${r.no}"]`)
  await owner.click('[data-act=approve]')
  await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('已批准'), r.no)
}
await approve(buy)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-purchase][data-settle=buying]')
await owner.click('[data-testid=rq-one] [data-testid=rq-pay]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
expect(await owner.inputValue('[data-testid=pay-amount]'), '300', 'the money first')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-moves] [data-state=waiting]')
await cook.goto(BASE + '/work?tab=me')
await cook.click('[data-testid=rq-ledger]')
await cook.waitForSelector('[data-testid=my-move]')
await cook.click('[data-testid=my-got]')
await cook.waitForFunction(() => !document.querySelector('[data-testid=my-move]'))
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, -30000, 'the cook holds 300.00 of the store\'s')
step('the owner approved it and gave the cook 300.00 first')

// ---- it came to 350.00: over the line, the receipt handed in ----
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await cook.goto(BASE + '/work?tab=me')
await cook.waitForFunction(() => /1 张采购等你交收据/.test(document.querySelector('[data-testid=rq-mine]')?.textContent ?? ''))
await cook.click('[data-testid=rq-mine]')
await cook.click(`[data-testid=rq-sheet] [data-no="${buy.no}"]`)
await cook.waitForSelector('[data-testid=rq-buy]')
await cook.click('[data-testid=rq-buy] [data-testid=exp-add]')
await cook.fill('[data-testid=rq-buy] [data-receipt="0"] [data-testid=exp-amount]', '350')
await cook.fill('[data-testid=rq-buy] [data-receipt="0"] [data-testid=exp-vendor]', '五金店')
await cook.selectOption('[data-testid=rq-buy] [data-receipt="0"] [data-testid=exp-cat]', 'repair')
await cook.setInputFiles('[data-testid=rq-buy] [data-receipt="0"] [data-testid=exp-photo] input', { name: 'r.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-testid=rq-buy] [data-receipt="0"] img')
await cook.waitForSelector('[data-testid=rq-buy-over]')
await shot(cook, 'money2-work-hand-in')
await cook.click('[data-testid=rq-buy-settle]')
await cook.waitForSelector('[data-testid=rq-purchase][data-settle=check]')
let b = ok(await api(owner, 'GET', `${base}/requests/${buy.id}`), 'the purchase')
expect(b.purchase.settle, 'check', 'over the line, it waits for a look')
expect(b.purchase.spent, 35000, 'it came to 350.00')
step('the cook handed in a 350.00 receipt, over the 330.00 line')

// ---- the owner looks and settles at 350.00; the store owes the cook 50.00 ----
await owner.goto(BASE + `/merchant/requests?id=${buy.id}`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-check]')
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=rq-one] [data-testid=rq-receipts] [data-receipt] img').length === 1)
await shot(owner, 'money2-office-check')
await owner.click('[data-act=settle]')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-purchase][data-settle=done]')
b = ok(await api(owner, 'GET', `${base}/requests/${buy.id}`), 'the purchase')
expect(b.money.to_pay, 5000, 'the store owes 50.00 more')
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, 5000, 'the cook is owed 50.00')
await owner.click('[data-testid=rq-one] [data-testid=rq-pay]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
expect(await owner.inputValue('[data-testid=pay-amount]'), '50', 'what is left to pay')
await owner.click('[data-testid=pay-go]')
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=rq-one] [data-testid=rq-moves] [data-move]').length === 2)
const mv = ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').moves.find(m => m.request_id === buy.id && !m.received_at && !m.cancelled_at)
ok(await api(cook, 'POST', `/work/money/${mv.id}/answer`, { got: true }), 'got it')
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, 0, 'square again')
step('the owner settled it at 350.00 and paid the cook the 50.00 more')

// ---- rice the store pays the supplier for ----
await newRequest('purchase')
await cook.fill('[data-testid=buy-what]', `E2E 大米 ${tag}`)
await cook.fill('[data-testid=buy-amount]', '1000')
await cook.click('[data-how=supplier]')
await cook.fill('[data-testid=buy-vendor]', '大米批发')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-purchase]')
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const rice = mine.items.find(r => r.kind === 'purchase' && r.title.endsWith(tag) && r.title.includes('大米'))
await approve(rice)
await owner.click('[data-testid=rq-one] [data-testid=rq-supplier-pay]')
await owner.waitForSelector('[data-testid=pay-sheet][data-mode=supplier]')
expect(await owner.inputValue('[data-testid=pay-amount]'), '1100', 'up to the line')
expect(await owner.inputValue('[data-testid=pay-vendor]'), '大米批发', 'the supplier')
await owner.fill('[data-testid=pay-amount]', '800')
await owner.click('[data-testid=pay-sheet] [data-way=cash]')
await shot(owner, 'money2-office-supplier')
await owner.click('[data-testid=pay-go]')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-supplier] [data-state=paid]')
await cook.goto(BASE + '/work?tab=me')
await cook.click('[data-testid=rq-mine]')
await cook.click(`[data-testid=rq-sheet] [data-no="${rice.no}"]`)
await cook.waitForSelector('[data-testid=rq-buy]')
await cook.click('[data-testid=rq-buy-settle]')
await cook.waitForSelector('[data-testid=rq-purchase][data-settle=done]')
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, 0, 'the supplier is not on the cook\'s account')
const mid = ok(await api(owner, 'GET', `${base}/reconcile?from=${day}&to=${day}`), 'reconcile').cash
expect((mid.supplier_out ?? 0) - (before.supplier_out ?? 0), 80000, 'cash paid to suppliers today')
expect((mid.staff_out ?? 0) - (before.staff_out ?? 0), 35000, 'cash paid to staff today')
expect(mid.expected - before.expected, -115000, 'the drawer holds 1,150.00 less')
await owner.goto(BASE + '/merchant/reconcile')
await owner.waitForSelector('[data-testid=rc-cash-supplier]')
await owner.waitForSelector('[data-testid=rc-supplier]')
await shot(owner, 'money2-office-reconcile')
step('the owner paid the supplier 800.00 from the drawer, the cook said it came, the reconciliation has it')

// ---- borrowing off the pay: the month's sheet ----
await newRequest('advance')
await cook.fill('[data-testid=adv-amount]', '200')
await cook.click('[data-repay=payroll]')
await cook.fill('[data-testid=adv-month]', '100')
await cook.fill('[data-testid=rq-body]', `E2E 月底扣 ${tag}`)
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-advance]')
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const adv = mine.items.find(r => r.kind === 'advance' && r.body.endsWith(tag))
ok(await api(owner, 'POST', `${base}/requests/${adv.id}/decide`, { action: 'approve', note: '' }), 'approve')
const paidAdv = ok(await api(owner, 'POST', `${base}/staff-money/pay`, { user_id: cookId, request_id: adv.id, amount: 20000, way: 'cash', note: '' }, key('adv')), 'pay')
ok(await api(cook, 'POST', `/work/money/${paidAdv.id}/answer`, { got: true }), 'got it')
await owner.goto(BASE + '/merchant/requests?tab=payroll')
await owner.waitForSelector(`[data-testid=rq-payroll] [data-person="${adv.user_name}"]`)
const row = `[data-testid=rq-payroll] [data-person="${adv.user_name}"]`
// 100.00 a month; borrowings off the pay from earlier runs this month add
// to it, no more than what is owed
const line = ok(await api(owner, 'GET', `${base}/payroll?month=${month}`), 'the sheet').lines.find(l => l.user_id === cookId)
if (line.deduct < 10000 || line.deduct > 20000) throw new Error(`the sheet suggests ${line.deduct}`)
const agreed = String(line.deduct / 100)
await owner.waitForFunction(([r, n]) => new RegExp(`₱\\s*${n}(\\.00)?\\b`).test(document.querySelector(r + ' [data-testid=payroll-deduct]')?.textContent ?? ''), [row, agreed])
await shot(owner, 'money2-office-payroll')
await owner.click(`${row} [data-testid=payroll-settle]`)
await owner.waitForSelector('[data-testid=payroll-sheet]')
expect(await owner.inputValue('[data-testid=payroll-deduct-in]'), agreed, 'what was agreed')
await owner.click('[data-testid=payroll-go]')
await owner.waitForSelector(`${row} [data-testid=payroll-settled]`)
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, -20000 + line.deduct, 'it came off the pay')
await owner.click(`${row} [data-testid=payroll-undo]`)
await owner.waitForSelector(`${row} [data-testid=payroll-settle]`)
expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, -20000, 'undone: 200.00 owed')
ok(await api(owner, 'POST', `${base}/staff-money/receive`, { user_id: cookId, amount: 20000, way: 'cash', note: 'e2e' }, key('back')), 'square')
step('the month\'s sheet showed what comes off the pay; written down and undone')

// ---- the cook asks to leave in two weeks; approved, then called off ----
const d = new Date(day + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() + 14)
await newRequest('resign')
await cook.waitForSelector('[data-testid=resign-form]')
await cook.fill('[data-testid=resign-day]', d.toISOString().slice(0, 10))
await cook.fill('[data-testid=rq-body]', `E2E 回老家 ${tag}`)
await shot(cook, 'money2-work-resign')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-resign]')
mine = ok(await api(cook, 'GET', '/work/requests?branch=1'), 'my requests')
const quit = mine.items.find(r => r.kind === 'resign' && r.body.endsWith(tag))
expect(quit.approver, 'owner', 'only the owner lets someone go')
await approve(quit)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-resign]')
await shot(owner, 'money2-office-resign')
await owner.click('[data-act=revoke]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('已撤销'), quit.no)
step('the owner approved the leaving and called it off')

expect(ok(await api(owner, 'GET', `${base}/staff-ledger/${cookId}`), 'account').due, 0, 'the cook ends square')
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('money2: all good')
})().catch(e => { console.error(e); process.exit(1) })
