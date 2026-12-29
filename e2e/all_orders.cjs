// 全部订单页显示所有类型 (docs/ORDER_TYPES_DESIGN.md §8.1) in a real browser: a table is opened and given a dish; the page has
// the bill with its table under 堂食 · 店员, its window has 去桌台, 更多 opens the desk at the table for 加单, 结账, 换桌 and
// 改人数, another table is called off whole (docs/ORDER_ACTIONS_DESIGN.md §12), and once the first is checked out it is in
// 历史 as 已结账: how it was paid can be put right, and it is not deleted.
// Usage: BASE_URL=http://localhost:8080 node e2e/all_orders.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const ctx = await browser.newContext({ viewport: { width: 1440, height: 860 }, locale: 'zh-CN' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
const api = async (method, path, body) => {
  const r = await page.evaluate(async ([method, path, body]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e',
      'Idempotency-Key': 'e2e-' + Math.random().toString(36).slice(2) }, body: body ? JSON.stringify(body) : undefined })
    return { ok: r.ok, status: r.status, out: await r.json().catch(() => null) }
  }, [method, path, body])
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.out)}`)
  return r.out
}

await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const role = (await api('GET', '/auth/me')).roles.find(r => r.slug === 'makati')
const bid = role.branch_id
const table = (await api('GET', `/merchant/branches/${bid}/tables`)).tables.find(t => t.active && !t.session)
const bill = await api('POST', `/merchant/tables/${table.id}/open`, { guests: 2 })
const store = await api('GET', '/stores/makati?service=dine_in')
const water = store.categories.flatMap(c => c.items).find(i => i.name === '瓶装水')
await api('POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items: [{ item_id: water.id, qty: 2 }] })
const no = bill.order.public_no

await page.goto(BASE + '/merchant/orders')
const row = page.locator(`${tid('orders-table')} tr[data-order="${bill.order.id}"]`)
await row.waitFor()
const said = await row.innerText()
expect(said.includes('桌 ' + table.name) && said.includes('堂食 · 店员') && said.includes('用餐中') && !said.includes('待打包'), 'row: ' + said)
await page.click(tid('ot-tab-dine_in'))
await page.click(tid('ot-dine-self'))
expect(await row.count() === 0, 'a bill the staff opened is not 扫码')
await page.click(tid('ot-dine-staff'))
await row.waitFor()
await page.screenshot({ path: SHOTS + '/all-orders-1-list.png' })
step(`进行中有 ${no}：桌号、堂食 · 店员、用餐中；店员 / 扫码能分开`)

await row.click()
await page.locator(tid('to-table')).waitFor()
expect((await page.locator(tid('detail-table')).innerText()).includes(table.name), 'the table in the window')
await page.click(tid('detail-more'))
for (const id of ['cancel-order', 'quick-finish', 'to-cook', 'assign-rider', 'adj-edit', 'order-change-edit', 'table-release', 'pay-record'])
  expect(await page.locator(tid(id)).count() === 0, id + ' is not for a table with dishes')
// what a table has (docs/ORDER_ACTIONS_DESIGN.md §12)
for (const id of ['table-add', 'table-pay', 'table-move', 'table-guests', 'table-cancel', 'quick-delete', 'order-log-btn'])
  expect(await page.locator(tid(id)).count() === 1, id + ' is missing')
await page.screenshot({ path: SHOTS + '/all-orders-2-detail.png' })
await page.click(tid('to-table'))
await page.waitForURL(u => u.pathname === '/merchant/order/dine')
await page.waitForTimeout(1500)
await page.screenshot({ path: SHOTS + '/all-orders-3-table.png' })
step('详情有桌号和“去桌台”，“更多”里是堂食的按钮，没有外卖才有的')

// each opens the desk at this table
const open = async id => {
  await page.goto(BASE + '/merchant/orders')
  await row.click()
  await page.click(tid('detail-more'))
  await page.click(tid(id))
}
await open('table-guests')
await page.locator('.dd-modal .dd-num, .dd-modal .dd-stp').first().waitFor()
await open('table-move')
await page.locator(tid('dd-move-pick')).waitFor()
await page.screenshot({ path: SHOTS + '/all-orders-5-move.png' })
await open('table-pay')
await page.locator('[data-help=dd-close]').first().waitFor()
await open('table-add')
await page.locator('[data-help=dd-send]').first().waitFor()
step('加单、结账、换桌、改人数各自打开桌台的画面')

// another table is called off whole: a reason, then nothing to pay and the table free
const other = (await api('GET', `/merchant/branches/${bid}/tables`)).tables.find(t => t.active && !t.session)
const gone = await api('POST', `/merchant/tables/${other.id}/open`, { guests: 2 })
await api('POST', `/merchant/table-sessions/${gone.session_id}/batches`, { items: [{ item_id: water.id, qty: 1 }] })
await page.goto(BASE + '/merchant/orders')
await page.locator(`${tid('orders-table')} tr[data-order="${gone.order.id}"]`).click()
await page.click(tid('detail-more'))
await page.click(tid('table-cancel'))
await page.locator(tid('reason-note')).waitFor()
expect(await page.locator(tid('reason-go')).isDisabled(), 'a reason is needed')
await page.click(`${tid('reason-pick')}[data-reason=guests_left]`)
await page.screenshot({ path: SHOTS + '/all-orders-6-cancel.png' })
await page.click(tid('reason-go'))
await page.locator(tid('reason-sheet')).waitFor({ state: 'detached' })
await page.waitForTimeout(800)
const off = await api('GET', `/merchant/orders/${gone.order.id}`)
expect(off.acceptance_status === 'cancelled' && off.totals.total === 0 && off.close_reason === '客人走了', 'called off: ' + JSON.stringify([off.acceptance_status, off.totals.total, off.close_reason]))
expect(!(await api('GET', `/merchant/branches/${bid}/tables`)).tables.find(t => t.id === other.id).session, 'the table is free')
step('取消整桌：填原因，应付 0，桌台空出来')

const now = await api('GET', `/merchant/table-sessions/${bill.session_id}`)
await api('POST', `/merchant/table-sessions/${bill.session_id}/close`, { expected_manifest_version: now.order.manifest_version,
  amount_received: now.order.totals.total, pay_type: 'cash' })
await page.goto(BASE + '/merchant/orders')
await page.locator(tid('orders-table')).waitFor()
await page.waitForTimeout(800)
expect(await row.count() === 0, 'checked out, still in progress')
await page.click('[data-help=ord-history]')
await row.waitFor()
expect((await row.innerText()).includes('已结账'), 'history: ' + await row.innerText())
await page.screenshot({ path: SHOTS + '/all-orders-4-history.png' })
await row.click()
await page.locator(tid('desk-order-detail')).or(page.locator('#desk-order-detail')).waitFor()
expect(await page.locator(tid('to-table')).count() === 0, 'a closed bill has no table to go to')
await page.click(tid('detail-more'))
for (const id of ['table-add', 'table-pay', 'table-cancel']) expect(await page.locator(tid(id)).count() === 0, id + ' after the check-out')
expect(await page.locator(tid('pay-record')).count() === 1, 'how it was paid can be put right')
await page.click(tid('quick-delete'))
await page.locator(tid('quick-note')).waitFor()
expect((await page.locator(tid('quick-note')).innerText()).includes('营业额'), 'why it is not deleted')
step('结账后在历史，写“已结账”；能更正付款方式，不能删除')
expect(!errors.length, errors.join('\n'))
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
