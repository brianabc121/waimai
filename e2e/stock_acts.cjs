// 员工库存权限拆开 (docs/INVENTORY_FORM_DESIGN.md §12, Q15, the fifth batch,
// part one), in a real browser, with a merchant made through the platform's
// API. On the staff page the owner ticks 小红 for 报损 only: the drawer's
// tick does not show without 收货. On her phone 库存 has 报损 and nothing
// else: no 收货, no counts, no quantities; the server says the same. Then
// 查库存 and 收货 with the drawer up to ₱500: the quantities and 收货 show.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_acts.cjs   (needs seed data)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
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
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'kwq-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2esa${tag}`
const HONG = `e2esah${tag}`
const MILK = `鲜奶 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant; the owner turns stock on and adds 小红 ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 库存权限 ${tag}`, branch_name: '总店', slug: `e2esa-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`
const work = `/work/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => localStorage.setItem('kc.grid', 'cards'))
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5 }), 'stock on: settings')
must(await api(owner, 'POST', `${base}/staff`, { username: HONG, password: 'demo1234', display_name: '小红', role: 'staff' }), '小红')
const milk = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml' }), 'the milk')
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [{ stock_item_id: milk.id, unit_qty: 5000 * M, amount: 50000 }] }), 'goods in')
must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: `每天 ${tag}`, item_ids: [milk.id] }), 'a count sheet')

// ---- the staff page: 报损 only ----
const editHong = async () => {
  await owner.goto(BASE + '/merchant/staff')
  await owner.click(`[data-staff="${HONG}"] button.op`)
  await owner.locator(tid('staff-stock')).waitFor()
}
const act = (a) => owner.locator(`${tid('staff-stock-act')}[data-act="${a}"]`)
await editHong()
expect((await owner.locator(tid('staff-stock-act')).evaluateAll(es => es.map(e => e.getAttribute('data-act')))).join(','),
  'view,receive,waste,count,make,return', 'the ticks')
await act('waste').click()
ok(await owner.locator(tid('staff-stock-pay')).count() === 0, 'no drawer without 收货')
await owner.locator(tid('staff-stock')).screenshot({ path: `${SHOTS}/ksa01-staff-waste.png` })
await owner.click(tid('staff-save'))
await owner.waitForSelector(tid('staff-notice'))
const row = must(await api(owner, 'GET', `${base}/staff`), 'the staff').staff.find(x => x.username === HONG)
expect((row.stock_acts ?? []).join(','), 'waste', '小红 writes off only')
step('the owner ticked 小红 for 报损 only; the drawer is not offered without 收货')

// ---- 小红's 库存: 报损 and nothing else ----
const hong = await open({ width: 390, height: 844 })
const openStock = async () => {
  await login(hong, HONG, '?next=/work')
  await hong.waitForURL('**/work**')
  await hong.goto(BASE + '/work')
  await hong.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
  if (await hong.locator(tid('tab-me')).count()) await hong.click(tid('tab-me'))
  await hong.locator(tid('work-stock')).waitFor()
}
await openStock()
const card = hong.locator(tid('work-stock'))
await card.locator(tid('work-stock-waste')).waitFor()
ok(await card.locator(tid('work-stock-receive')).count() === 0, 'no 收货')
ok(await card.locator(tid('work-stock-search')).count() === 0 && await card.locator(tid('work-stock-qty')).count() === 0, 'no quantities')
ok(await card.locator('[data-act=count]').count() === 0, 'no counts')
const ov = must(await api(hong, 'GET', `${work}/stock`), 'her overview')
ok(ov.see_qty === false && ov.items.every(x => x.level == null), 'the server gives no quantities')
expect((await api(hong, 'GET', `${work}/stock/count-sheets`)).status, 403, 'no counting')
expect((await api(hong, 'POST', `${work}/stock/receipts`, { supplier_name: 't', lines: [] })).status, 403, 'no taking goods in')
await card.screenshot({ path: `${SHOTS}/ksa02-work-waste.png` })
await card.locator(tid('work-stock-waste')).click()
await hong.locator(tid('waste-form')).waitFor()
step('小红 sees 报损 only: no 收货, no counts, no quantities (the server says 403 and sends none)')

// ---- 查库存 and 收货, the drawer up to ₱500 ----
await editHong()
await act('view').click()
await act('receive').click()
await owner.locator(tid('staff-stock-pay')).click()
await owner.locator(tid('staff-stock-pay-limit')).fill('500')
await owner.locator(tid('staff-stock')).screenshot({ path: `${SHOTS}/ksa03-staff-more.png` })
await owner.click(tid('staff-save'))
await owner.waitForSelector(tid('staff-notice'))
const row2 = must(await api(owner, 'GET', `${base}/staff`), 'the staff').staff.find(x => x.username === HONG)
expect(`${row2.stock_acts.join(',')} ${row2.stock_pay_limit}`, 'view,receive,waste 50000', '查库存, 收货, 报损 and the drawer')
await hong.context().clearCookies()
await openStock()
await card.locator(tid('work-stock-receive')).waitFor()
await card.locator(`[data-stock="${MILK}"] ${tid('work-stock-qty')}`).waitFor()
const milkQty = await card.locator(`[data-stock="${MILK}"] ${tid('work-stock-qty')}`).innerText()
ok(/^5,?000 毫升/.test(milkQty), 'the milk: 5,000 ml: ' + milkQty)
ok(await card.locator('[data-act=count]').count() === 0, 'still no counts')
step('查库存 and 收货 ticked, the drawer up to ₱500: the quantities and 收货 show, counts do not')

// ---- 收货 taken away: so is the drawer ----
must(await api(owner, 'PATCH', `${base}/staff/${row2.id}`, { stock_acts: ['view', 'waste'] }), 'no more 收货')
const row3 = must(await api(owner, 'GET', `${base}/staff`), 'the staff').staff.find(x => x.username === HONG)
ok(row3.stock_pay_limit == null, 'the drawer goes with 收货: ' + JSON.stringify(row3))
step('收货 taken away takes the drawer with it')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_acts: all good')
})().catch(e => { console.error(e); process.exit(1) })
