// The rider bar on top of the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md): the five numbers are gone; a rider
// given a packed order waits to collect it with the order's tag; collected, they are on the road; a rider picked
// narrows the order list to theirs and is let go again; an order's tag shows where it goes and opens the order;
// another rider off duty and then free; delivered, the order leaves the bar; folded and kept folded on this
// machine; an iPad and a phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/orders_riderbar.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = String(Date.now()).slice(-7)

async function open(user, viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  await page.goto(BASE + (/^(rider|wang|kitchen)\d/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return page
}
const api = (page, method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])

try {
  // ---- rider1 on duty at the store, rider2 off duty ----
  const STORE = [14.5547, 121.0244]
  const r1 = await open('rider1', { width: 390, height: 844 })
  const r2 = await open('rider2', { width: 390, height: 844 })
  // put back as they were at the end: other scripts of the group may have left them on duty
  const was = { r1: (await api(r1, 'GET', '/rider/duty')).on_duty, r2: (await api(r2, 'GET', '/rider/duty')).on_duty }
  await api(r1, 'POST', '/rider/duty', { on_duty: true })
  await api(r1, 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0002, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })
  await api(r2, 'POST', '/rider/duty', { on_duty: false })

  // ---- a bottle of water, packed and given to rider1 ----
  const desk = await open('owner1', { width: 1680, height: 960 })
  const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
  const items = (await api(desk, 'GET', `/merchant/branches/${bid}/menu`)).categories.flatMap(c => c.items)
  const water = items.find(i => i.name === '瓶装水')
  let A = (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63919${uniq}`, source: 'wechat', name: 'E2E 骑手栏', address_line: `Tower ${uniq}, 6750 Ayala Ave`, address_unit: '7F', lat: 14.5551, lng: 121.0248 },
    service_type: 'delivery', items: [{ item_id: water.id, qty: 1 }], accept: true,
  }, { 'Idempotency-Key': `orb-${uniq}` })).order
  A = await api(desk, 'POST', `/kitchen/orders/${A.id}/pack`, { bags: 1, manifest_version: A.manifest_version })
  const barNow = async () => await api(desk, 'GET', `/merchant/branches/${bid}/riders?bar=1`)
  const lane = async (name) => (await barNow()).riders.find(r => r.username === name)
  const rider1 = await lane('rider1'), rider2 = await lane('rider2')
  // another script of the group may have left orders with them: the lanes below are then the server's
  const clean1 = !(rider1.orders ?? []).length && !rider1.trip, clean2 = !(rider2.orders ?? []).length
  A = await api(desk, 'POST', `/merchant/orders/${A.id}/assign-rider`, { rider_id: rider1.id, expected_version: A.version })
  step(`${A.public_no} packed and given to ${rider1.display_name}`)

  // ---- the page: no five numbers, the bar on top ----
  await desk.goto(BASE + '/merchant/orders')
  await desk.locator(tid('orders-table')).waitFor()
  await desk.evaluate(() => localStorage.removeItem('orb-fold'))
  await desk.reload()
  const orb = desk.locator(tid('orb'))
  await orb.waitFor()
  expect(!(await desk.locator('.orders-overview').count()), 'the five numbers are gone')
  const inLane = (lane, r) => desk.locator(`${tid('orb-lane-' + lane)} [data-rider=${r.username}]`)
  const lane1 = clean1 ? 'wait' : (await lane('rider1')).lane
  const chipA = inLane(lane1, rider1).locator(`[data-order="${A.id}"]`)
  await chipA.waitFor()
  expect((await chipA.textContent()).includes('等待验证') && (await chipA.textContent()).includes(A.public_no), 'the order\'s tag: its number, waiting for its digits')
  await inLane(clean2 ? 'off' : (await lane('rider2')).lane, rider2).waitFor()
  const head = await desk.locator('.orb-h').textContent()
  expect(/上班 \d+ 人 · 共 \d+ 人/.test(head) && head.includes('等验证') && head.includes('没上班'), `the head counts: ${head}`)
  await desk.screenshot({ path: `${SHOTS}/orb-01-waiting.png` })
  step(`${rider1.display_name} has ${A.public_no}, to check; ${rider2.display_name} off duty; the five numbers gone`)
  // the list and the order's window say so too (docs/RIDER_VERIFY_DESIGN.md §6)
  const ordA = desk.locator(`.ord[data-order="${A.id}"]`)
  await ordA.locator(`${tid('ord-where')}:has-text("等待骑手验证")`).waitFor()
  await ordA.locator(`td:has-text("${rider1.display_name}"):has-text("等待验证")`).waitFor()
  await ordA.click()
  await desk.locator(`[data-step=deliver].wait:has-text("等待骑手验证")`).waitFor()
  await desk.locator(`${tid('detail-verify')}:has-text("等待骑手验证")`).waitFor()
  await desk.locator(`${tid('handoff-rider')}:has-text("替骑手验证")`).waitFor()
  await desk.screenshot({ path: `${SHOTS}/orb-01b-detail-waiting.png` })
  await desk.click(tid('order-back'))
  await desk.locator('#desk-order-title').waitFor({ state: 'detached' })
  step('the order list and the order\'s window say 等待骑手验证, with 替骑手验证')

  // ---- the columns (brian 2026-12-21): the total and how it is paid in one column, the method on a line of its own ----
  const heads = (await desk.locator(`${tid('orders-table')} thead th`).allTextContents()).map(s => s.trim())
  expect(heads.join('|') === '下单时间|订单号|顾客|骑手|地址|总计|状态|操作', `the columns: ${heads.join('|')}`)
  const totalA = desk.locator(`.ord:has-text("${A.public_no}") .order-total`).first()
  const [amountBox, paidBox, methodBox] = await Promise.all(['.order-amount', tid('ord-paid'), tid('ord-pay-method')]
    .map(s => totalA.locator(s).boundingBox()))
  expect((await totalA.locator(tid('ord-paid')).textContent()).trim() === '未付款', 'paid or not beside the total')
  expect(Math.abs((paidBox.y + paidBox.height / 2) - (amountBox.y + amountBox.height / 2)) < 6, 'paid or not on the total\'s line')
  expect(methodBox.y >= amountBox.y + amountBox.height - 1, 'the payment method on a line of its own')
  step('the columns: time, number, customer, rider, address, total with payment, state, actions')

  // ---- collected: on the road ----
  const task = (await api(r1, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === A.public_no)
  const c = await api(r1, 'POST', `/rider/tasks/${task.delivery.id}/check`, { digits: A.order_no.slice(-3) })
  expect(c.ok, `the ticket checks: ${JSON.stringify(c)}`)
  await api(r1, 'POST', `/rider/tasks/${task.delivery.id}/pickup`, {})
  const chipOut = inLane('out', rider1).locator(`[data-order="${A.id}"]`)
  await chipOut.waitFor()
  await desk.screenshot({ path: `${SHOTS}/orb-02-on-the-road.png` })
  step(`${rider1.display_name} collected ${A.public_no}: on the road`)

  // ---- a rider picked narrows the list to theirs ----
  await inLane('out', rider1).click({ position: { x: 12, y: 12 } })
  const filter = desk.locator(tid('orb-filter'))
  await filter.waitFor()
  expect((await filter.textContent()).includes(`只看骑手 ${rider1.display_name}`), `the filter: ${await filter.textContent()}`)
  const rows = desk.locator(`${tid('orders-table')} tbody tr`)
  const listed = await rows.allTextContents()
  expect(listed.some(t => t.includes(A.public_no)), 'the rider\'s order is listed')
  const mine = (await api(desk, 'GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.filter(o => o.delivery?.rider_id === rider1.id)
  expect(listed.length === mine.length, `only ${rider1.display_name}'s orders: ${listed.length} listed, ${mine.length} theirs`)
  await desk.screenshot({ path: `${SHOTS}/orb-03-one-rider.png` })
  // rider2 has none
  if (clean2) {
    await inLane('off', rider2).click()
    await desk.locator(`${tid('orders-table')} .orders-empty:has-text("${rider2.display_name} 手上没有单")`).waitFor()
  }
  await filter.click()
  await filter.waitFor({ state: 'detached' })
  step('a rider picked lists only their orders; one with none says so; the × lets go')

  // ---- the order's tag: a card on hover, the order on a click ----
  await chipOut.hover()
  const tip = chipOut.locator('.orb-tip')
  await tip.waitFor()
  expect((await tip.textContent()).includes('点一下打开订单详情'), 'the card under the tag')
  expect(!/₱/.test(await tip.textContent()), 'no money on the card')
  await desk.screenshot({ path: `${SHOTS}/orb-04-tag-card.png` })
  await chipOut.click()
  await desk.locator(`#desk-order-title:has-text("${A.public_no}")`).waitFor()
  await desk.click(tid('order-back'))
  await desk.locator('#desk-order-title').waitFor({ state: 'detached' })
  step('the tag shows where it goes, no money, and opens the order')

  // ---- rider2 on duty: free ----
  await api(r2, 'POST', '/rider/duty', { on_duty: true })
  await inLane(clean2 ? 'free' : (await lane('rider2')).lane, rider2).waitFor()
  step(`${rider2.display_name} on duty: free`)

  // ---- delivered: the order leaves the bar ----
  const t2 = (await api(r1, 'GET', '/rider/tasks')).tasks.find(x => x.public_no === A.public_no)
  const due = t2.payment_status === 'unpaid' ? t2.due : 0
  await api(r1, 'POST', `/rider/tasks/${t2.delivery.id}/deliver`, { collected_amount: due, expect_due: due })
  await desk.locator(`${tid('orb')} [data-order="${A.id}"]`).waitFor({ state: 'detached' })
  // on the way back, or back already if the worker saw it
  if (clean1) await desk.locator(`${tid('orb-lane-out')} [data-rider=rider1]:has-text("回店路上"), ${tid('orb-lane-free')} [data-rider=rider1]`).first().waitFor()
  step(`${A.public_no} delivered: off the bar, ${rider1.display_name} on the way back`)

  // ---- folded, and still folded on this machine ----
  await desk.click(tid('orb-fold'))
  await desk.locator(tid('orb-lane-out')).waitFor({ state: 'detached' })
  await desk.reload()
  await orb.waitFor()
  expect(!(await desk.locator(tid('orb-lane-out')).count()), 'still folded after a reload')
  await desk.screenshot({ path: `${SHOTS}/orb-05-folded.png` })
  await desk.click(tid('orb-fold'))
  await desk.locator(tid('orb-lane-out')).waitFor()
  // history: the bar stays
  await desk.click('.orders-toolbar .seg button:has-text("历史")')
  await orb.locator(tid('orb-lane-free')).waitFor()
  step('folded and kept folded after a reload; shown under history too')

  // ---- an iPad: two lanes a row; a phone: folded by default ----
  await desk.setViewportSize({ width: 1024, height: 900 })
  await desk.screenshot({ path: `${SHOTS}/orb-06-ipad.png` })
  const phone = await open('owner1', { width: 390, height: 844 })
  await phone.goto(BASE + '/merchant/orders')
  await phone.locator(tid('orb-short')).waitFor()
  expect(!(await phone.locator(tid('orb-lane-out')).count()), 'a phone starts folded')
  await phone.click(tid('orb-fold'))
  await phone.locator(tid('orb-lane-out')).waitFor()
  await phone.locator(tid('orb-off-open')).waitFor()
  await phone.screenshot({ path: `${SHOTS}/orb-07-phone.png` })
  step('an iPad shows two lanes a row; a phone starts folded and shows lanes one under another')

  await api(r1, 'POST', '/rider/duty', { on_duty: was.r1 })
  await api(r2, 'POST', '/rider/duty', { on_duty: was.r2 })
  if (errors.length) throw new Error(errors.join('\n'))
  console.log('orders rider bar: all good')
} catch (e) {
  console.error(e)
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
