// Staff requests, first batch, in a real browser (docs/STAFF_REQUEST_DESIGN.md):
// the cook asks for two days off on the workbench and sees what they count;
// the owner sees the number on "申请审批" and sends it back asking why; the
// cook puts it right and sends it again; the owner approves it; plans
// change, the cook calls it off and the owner agrees, the days go back on
// the record. The order taker asks to put a missed clocking right from the back
// office's drawer, the owner sees it against the day's clocking.
// Usage: BASE_URL=http://localhost:8080 node e2e/request.cjs   (needs seed data)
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
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const addDays = (day, n) => { const d = new Date(day + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10) }

// a request keeps what it was written with: a new line each run, and days
// far enough ahead that an earlier run's leave (called off below) is not in the way
const tag = String(Date.now()).slice(-5)
const WHY = `E2E 家里有事 ${tag}`
const base = '/merchant/branches/1'

// ---- the cook: start from a clean slate, so the script can run again ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

let mine = (await api(cook, 'GET', '/work/requests?branch=1')).body
for (const r of mine.items) {
  if (!r.body.startsWith('E2E')) continue
  if (r.status === 'pending' || r.status === 'returned') await api(cook, 'POST', `/work/requests/${r.id}/withdraw`)
  else if (r.status === 'approved' && r.kind === 'leave') await api(owner, 'POST', `${base}/requests/${r.id}/decide`, { action: 'revoke', note: 'e2e' })
}
const cashierWas = await open({ width: 1280, height: 860 })
await login(cashierWas, 'cashier1')
await cashierWas.waitForURL('**/merchant/**')
for (const r of (await api(cashierWas, 'GET', '/work/requests?branch=1')).body.items)
  if (r.body.startsWith('E2E') && (r.status === 'pending' || r.status === 'returned')) await api(cashierWas, 'POST', `/work/requests/${r.id}/withdraw`)
await cashierWas.context().close()
mine = (await api(cook, 'GET', '/work/requests?branch=1')).body
const today = mine.today
const D = addDays(today, 20 + Number(tag) % 300), D2 = addDays(D, 1)
step(`clean slate, the leave is ${D} – ${D2}`)

// ---- the cook asks for two days of personal leave on the workbench ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=my-requests]')
await shot(cook, 'request-work-me')
await cook.click('[data-testid=rq-new]')
await cook.click('[data-testid=rq-sheet] [data-kind=leave]')
await cook.waitForSelector('[data-testid=leave-form]')
await cook.click('[data-type=personal]')
await cook.fill('[data-testid=lf-from]', D)
await cook.fill('[data-testid=lf-to]', D2)
await cook.waitForFunction(() => /2/.test(document.querySelector('[data-testid=lf-sum]')?.textContent ?? ''))
await cook.fill('[data-testid=rq-body]', '请两天假')
await shot(cook, 'request-work-form')
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-status]')
expect((await cook.locator('[data-testid=rq-status]').innerText()).trim(), '待审批', 'a new leave waits')
const sent = (await api(cook, 'GET', '/work/requests?branch=1')).body.items.find(r => r.kind === 'leave' && r.leave.from === D && r.status === 'pending')
if (!sent) throw new Error('the leave was not sent')
expect(sent.leave.amount, 2, 'two days')
step(`the cook asked for two days (${sent.no})`)

// ---- the owner: the number on the menu, the request, sent back ----
await owner.goto(BASE + '/merchant/requests')
await owner.waitForSelector('[data-testid=nav-requests-n]')
await owner.click(`[data-no="${sent.no}"]`)
await owner.waitForSelector(`[data-testid=rq-one] [data-request="${sent.no}"]`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-leave]')
await shot(owner, 'request-office-todo')
await owner.fill('[data-testid=rq-one] [data-testid=rq-note]', '写一下是什么事')
await owner.click('[data-act=return]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('退回'), sent.no)
step('the owner sent it back asking why')

// ---- the cook puts it right and sends it again ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=rq-returned]')
expect(await cook.locator('[data-testid=tab-me] .wk-dot').count(), 1, 'a red dot on 我的')
await cook.click('[data-testid=rq-returned]')
await cook.waitForSelector('[data-testid=rq-steps] [data-step=return]')
await cook.click('[data-testid=rq-edit]')
await cook.fill('[data-testid=rq-body]', WHY)
await cook.click('[data-testid=rq-send]')
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-status]')
expect((await cook.locator('[data-testid=rq-status]').innerText()).trim(), '待审批', 'sent again, it waits')
step('the cook put it right and sent it again')

// ---- the owner approves ----
await owner.goto(BASE + `/merchant/requests?id=${sent.id}`)
await owner.waitForSelector(`[data-testid=rq-one] [data-request="${sent.no}"]`)
await owner.click('[data-act=approve]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('已批准'), sent.no)
expect(await owner.locator('[data-testid=rq-one] [data-step=approve]').count(), 1, 'the approval is a step')
step('the owner approved it')

// ---- plans change: the cook calls the leave off; the owner agrees ----
await cook.goto(BASE + `/work?tab=me&request=${sent.id}`)
await cook.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-status]')
expect((await cook.locator('[data-testid=rq-status]').innerText()).trim(), '已批准', 'the cook sees it approved')
await cook.click('[data-testid=rq-revoke-ask]')
// not started yet: called off whole, no day back to pick (§6.6)
expect(await cook.locator('[data-testid=rq-revoke-from]').count(), 0, 'no day back before the leave')
await cook.click('[data-testid=rq-revoke-send]')
await cook.waitForSelector('[data-testid=rq-sheet] [data-testid=rq-revoke]')
expect((await cook.locator('[data-testid=rq-status]').innerText()).trim(), '申请撤销中', 'asked to call it off')
await shot(cook, 'request-work-revoke')
step('the cook asked to call it off')

await owner.goto(BASE + `/merchant/requests?id=${sent.id}`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-revoke]')
await owner.click('[data-act=revoke]')
await owner.waitForSelector('[data-testid=rq-one] [data-step=revoke]')
const after = (await api(owner, 'GET', `${base}/requests/${sent.id}`)).body
expect(after.status, 'revoked', 'called off')
step('the owner agreed, the days go back')

// ---- the leave record: two days used, two back ----
await owner.click('[data-tab=leave]')
await owner.waitForSelector('[data-testid=rq-leave-tab]')
await owner.click(`[data-person="${sent.user_name}"]`)
await owner.waitForSelector('[data-testid=rq-person] [data-kind=use]')
await owner.waitForSelector('[data-testid=rq-person] [data-kind=return]')
await shot(owner, 'request-office-leave')
step('the record shows the days used and given back')

// ---- the order taker: a missed clocking, from the back office's drawer ----
const cashier = await open({ width: 1280, height: 860 })
await login(cashier, 'cashier1')
await cashier.waitForURL('**/merchant/**')
await cashier.click('[data-testid=my-requests-open]')
await cashier.waitForSelector('[data-testid=desk-requests] [data-testid=my-requests]')
await cashier.click('[data-testid=desk-requests] [data-testid=rq-new]')
await cashier.click('[data-testid=rq-sheet] [data-kind=punch]')
const day = addDays(today, -(1 + Number(tag) % 20))
await cashier.fill('[data-testid=pf-day]', day)
await cashier.click('[data-which=both]')
await cashier.fill('[data-testid=pf-on]', '09:00')
await cashier.fill('[data-testid=pf-off]', '17:30')
await cashier.fill('[data-testid=rq-body]', `E2E 忘了打卡 ${tag}`)
await cashier.click('[data-testid=rq-send]')
await cashier.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-punch]')
await shot(cashier, 'request-desk-punch')
const punch = (await api(cashier, 'GET', '/work/requests?branch=1')).body.items.find(r => r.kind === 'punch' && r.body.endsWith(tag))
if (!punch) throw new Error('the clocking was not sent')
step(`the order taker asked to put a clocking right (${punch.no})`)

await owner.click('[data-tab=todo]')
await owner.click('[data-testid=nav-requests]')
await owner.waitForSelector(`[data-no="${punch.no}"]`)
await owner.click(`[data-no="${punch.no}"]`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-punch]')
await shot(owner, 'request-office-punch')
// rejected, so that no made-up shift stays from the test
await owner.fill('[data-testid=rq-one] [data-testid=rq-note]', '测试')
await owner.click('[data-act=reject]')
await owner.waitForFunction(no => document.querySelector(`[data-testid=rq-one] [data-request="${no}"] [data-testid=rq-status]`)?.textContent?.includes('驳回'), punch.no)
step('the owner saw it against the clocking')

// ---- settings ----
await owner.click('[data-tab=settings]')
await owner.waitForSelector('[data-testid=rq-settings]')
await owner.waitForSelector('[data-testid=rq-types] [data-type=personal]')
await shot(owner, 'request-office-settings')
step('settings')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('request e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
