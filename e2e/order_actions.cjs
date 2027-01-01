// 订单详情弹窗“更多”里的四个操作 (docs/ORDER_ACTIONS_DESIGN.md) in a real browser: two cash orders go out with rider1 and one
// stays at the store. On the road: 修改金额 opens the discount sheet, 删除订单 says why not, 更换骑手 asks what happened
// and opens the change of rider, 完成订单 opens the finish sheet with this order alone (the cash at the door, the change
// and what the rider hands in), confirmed the order is delivered and the cash taken in. At the store: 完成订单 says it is
// not packed, 删除订单 asks why, cancels and takes it off the lists; 已删除 has it and puts it back.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_actions.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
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

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + (/^rider/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, body) => {
  const r = await page.evaluate(async ([method, path, body]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e',
      'Idempotency-Key': 'e2e-' + Math.random().toString(36).slice(2) }, body: body ? JSON.stringify(body) : undefined })
    return { ok: r.ok, status: r.status, out: await r.json().catch(() => null) }
  }, [method, path, body])
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.out)}`)
  return r.out
}

const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1')
await api(rider, 'POST', '/rider/duty', { on_duty: true })
await api(rider, 'POST', '/rider/locations', { points: [{ lat: 14.5550, lng: 121.0244, accuracy: 8, at: new Date().toISOString() }] })
const riderId = (await api(rider, 'GET', '/auth/me')).id

const cust = await open({ width: 390, height: 844 })
let known = false
async function order() {
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  await cust.click('.item:has-text("瓶装水") .stepper button.fill')
  await cust.click('.bottombar .btn.primary')
  // a number whose box says something once it is left (0982): the balance under it opens with the first press all the same
  if (!known) await customerLogin(cust, '982' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'), { name: '四个按钮' })
  known = true
  await cust.waitForSelector('.totals')
  await cust.click('.bottombar .btn.primary')
  await cust.waitForURL('**/o/**')
  await cust.waitForSelector(tid('status'))
  return (await cust.locator(tid('order-no')).innerText()).trim()
}

const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
const bid = (await api(desk, 'GET', '/auth/me')).roles[0].branch_id
const find = async no => (await api(desk, 'GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.find(o => o.public_no === no)
const read = id => api(desk, 'GET', `/merchant/orders/${id}`)
async function pack(no) {
  const o = await find(no)
  await api(desk, 'POST', `/merchant/orders/${o.id}/accept`, {})
  for (const it of o.items) await api(desk, 'POST', `/kitchen/items/${it.id}/ready`, {})
  await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: (await read(o.id)).manifest_version })
  return o
}
async function out(no) {
  const o = await pack(no)
  await api(desk, 'POST', `/merchant/orders/${o.id}/assign-rider`, { rider_id: riderId })
  await api(desk, 'POST', `/merchant/orders/${o.id}/handoff`, { check_digits: o.order_no.slice(-3) })
  return o.id
}
const a = await order(), b = await order(), c = await order(), d = await order()
const ida = await out(a), idb = await out(b)
const idc = (await find(c)).id
await api(desk, 'POST', `/merchant/orders/${idc}/accept`, {})
// until the store sees the trip gone (before that the rider is at the counter, and 更换骑手 takes the order back instead)
for (let i = 0, away = false; !away; i++) {
  expect(i < 60, 'the trip never left the store')
  await api(rider, 'POST', '/rider/locations', { points: [{ lat: 14.5600 + i * 0.0001, lng: 121.0300, accuracy: 8, at: new Date().toISOString() }] })
  await rider.waitForTimeout(1500)
  away = !((await api(desk, 'GET', `/merchant/branches/${bid}/dispatch?ids=${ida}`)).at_store ?? []).includes(ida)
}
step(`${a} and ${b} on the road with rider1, ${c} at the store`)

await desk.goto(BASE + '/merchant/orders')
const openOrder = async no => { await desk.click(`.ord:has-text("${no}")`); await desk.waitForSelector(tid('detail-more')) }
// everything but the next step is under 更多
const pick = async id => { await desk.click(tid('detail-more')); await desk.click(tid(id)) }
await openOrder(a)
expect(await desk.locator('.detail-footer > *:visible, .detail-footer-actions > *:visible').count() <= 2, 'on the road only 更多 is at the bottom')
await desk.click(tid('detail-more'))
const menu = await desk.locator(tid('detail-actions')).innerText()
for (const x of ['修改金额', '更换骑手', '完成订单', '删除订单']) expect(menu.includes(x), `under 更多: ${menu}`)
await desk.screenshot({ path: `${SHOTS}/order-actions-01-road.png` })
await desk.click(tid('detail-more'))

await pick('quick-delete')
await desk.waitForSelector(`${tid('quick-note')}:has-text("骑手已经出发")`)
await desk.screenshot({ path: `${SHOTS}/order-actions-02-delete-why.png` })
expect((await read(ida)).acceptance_status === 'accepted', 'nothing deleted on the road')
step('删除订单 on the road says why not')

await pick('adj-edit')
await desk.waitForSelector('.order-sheet-layer .ck-h')
await desk.locator('.order-sheet-layer .ck-h .x').click()
step('修改金额 opens the amount sheet')

await pick('quick-rider')
await desk.waitForSelector(tid('trouble-desk'))
await desk.click('[data-kind=vehicle]')
await desk.fill(tid('trouble-desk-place'), 'Ayala Ave')
await desk.click(tid('trouble-desk-go'))
await desk.waitForSelector(tid('swap-sheet'))
await desk.waitForSelector(`${tid('swap-order')}[data-order="${a}"]`)
await desk.screenshot({ path: `${SHOTS}/order-actions-03-swap.png` })
await desk.mouse.click(5, 5)
await desk.waitForSelector(tid('swap-sheet'), { state: 'detached' })
await api(desk, 'POST', `/merchant/branches/${bid}/riders/${riderId}/trouble/fixed`, {})
step('更换骑手: what happened, then the change of rider')

const board = await api(desk, 'GET', `/merchant/branches/${bid}/dispatch?ids=${ida}`)
const want = board.finish[riderId].before + board.change[ida].back
await pick('quick-finish')
await desk.waitForSelector(tid('dp-back-sheet'))
expect(await desk.locator('[data-back]').count() === 1, 'this order alone on the sheet')
const owed = Number((await desk.locator(tid('dp-back-owed')).innerText()).replace(/[^\d.]/g, ''))
expect(Math.round(owed * 100) === want, `to hand in ${owed}, the server's ${want / 100}`)
await desk.screenshot({ path: `${SHOTS}/order-actions-04-finish.png` })
await desk.locator(`${tid('dp-back-sheet')} button.primary`).click()
await desk.waitForSelector(tid('dp-back-sheet'), { state: 'detached' })
await desk.waitForSelector(tid('quick-done'))
const done = await read(ida)
expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid' && done.cash?.reconcile_status !== 'pending',
  `finished: ${done.fulfillment_status} ${done.payment_status} ${JSON.stringify(done.cash)}`)
expect((await read(idb)).fulfillment_status === 'out_for_delivery', 'the rider still carries the other order')
step(`完成订单: ₱${owed} handed in, ${a} delivered and settled, ${b} still on the road`)

if (await desk.locator(tid('detail-more')).count()) await desk.click(tid('order-back'))
await openOrder(c)
await desk.click(tid('detail-more'))
await desk.screenshot({ path: `${SHOTS}/order-actions-08-store.png` })
await desk.click(tid('detail-more'))
await pick('quick-finish')
await desk.waitForSelector(`${tid('quick-note')}:has-text("还没打包")`)
await pick('quick-delete')
await desk.locator('.rs-mask').waitFor()
await desk.locator('.rs-mask button:has-text("重复下单")').click()
await desk.screenshot({ path: `${SHOTS}/order-actions-05-delete.png` })
await desk.locator('.rs-mask button:has-text("取消并删除订单")').click()
await desk.waitForSelector(`${tid('quick-done')}:has-text("${c}")`)
await desk.locator(`.ord:has-text("${c}")`).waitFor({ state: 'detached' })
const gone = await read(idc)
expect(gone.acceptance_status === 'cancelled' && gone.deleted_at, `deleted: ${gone.acceptance_status} ${gone.deleted_at}`)
await cust.reload()
await cust.waitForSelector(tid('status'))
expect(!('deleted_at' in await cust.evaluate(async tk => (await fetch('/api/v1/customer/orders/' + tk)).json(), new URL(cust.url()).pathname.split('/').pop())),
  'the customer is not told it was deleted')
step(`删除订单: ${c} cancelled with its reason and off the list`)

await desk.click(tid('ord-deleted'))
await openOrder(c)
await desk.waitForSelector(tid('order-deleted'))
await desk.screenshot({ path: `${SHOTS}/order-actions-06-deleted.png` })
await pick('quick-restore')
// it stays open, no longer deleted: in a busy store the history may not show it (review 1184f67 B58-4)
await desk.waitForSelector(`${tid('quick-note')}:has-text("${c}")`)
await desk.waitForSelector(tid('order-deleted'), { state: 'detached' })
await desk.keyboard.press('Escape')
await desk.waitForSelector(`${tid('quick-done')}:has-text("${c}")`)
await desk.click('.seg.light button:has-text("历史")')
await desk.locator(`.ord:has-text("${c}")`).waitFor()
step('已删除 has it, 恢复订单 puts it back in the history')

// the bags counted again from their tag, before the order leaves
await pack(d)
await desk.click('.seg.light button:has-text("进行中")')
await desk.click(`.ord:has-text("${d}")`)
await desk.click(tid('detail-bags'))
await desk.click(tid('bags-more'))
await desk.click(tid('bags-more'))
await desk.screenshot({ path: `${SHOTS}/order-actions-09-bags.png` })
await desk.click(tid('bags-save'))
await desk.waitForSelector(`${tid('detail-bags')}:has-text("3 袋")`)
expect((await read((await find(d)).id)).bags === 3, 'three bags saved')
await desk.click(tid('detail-bags'))
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('bags-pop'), { state: 'detached' })
expect(await desk.locator('#desk-order-detail').count() === 1, 'Esc closes the stepper, not the order')
// 找零存余额 where the country's cash table was never checked (a new installation): what is typed over what is due
const toPay = (await find(d)).totals.total // less at night: 夜宵九折
await pick('order-change-edit')
await desk.fill(tid('change-way-tender'), String(toPay / 100 + 4))
await desk.waitForSelector(`${tid('change-way-credit')}.on[data-store="400"]`)
expect(await desk.locator(tid('change-way-notes')).count() === 0, 'no "notes back" by a table nobody checked')
await desk.screenshot({ path: `${SHOTS}/order-actions-14-change.png` })
await desk.click(tid('change-way-save'))
await desk.waitForSelector(tid('order-change-way'))
const kept = await read((await find(d)).id)
expect((await desk.innerText(tid('od-balance'))).startsWith('余额:0'), 'a registered customer with nothing yet: 余额:0 on their card')
// on one line with 联系顾客 and when they were last here; pressed, it opens what came in and went out
const lineOf = async id => { const b = await desk.locator(tid(id)).boundingBox(); return b.y + b.height / 2 }
expect(Math.abs(await lineOf('od-balance') - await lineOf('order-chat')) < 6, 'the balance beside 联系顾客')
await desk.click(tid('od-balance'))
await desk.waitForSelector(tid('cust-balance-none'))
// the focus goes into the dialog a frame after it shows; the key is only heard from there
await desk.waitForSelector(`${tid('cust-balance')}:focus`)
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('cust-balance'), { state: 'detached' })
expect(await desk.locator('#desk-order-detail').count() === 1, 'Esc closes the balance history, not the order')
expect(kept.change_to === 'credit' && kept.cash_tender === toPay + 400 && kept.tender_change?.store === 400, `₱4 to the balance: ${JSON.stringify(kept.tender_change)}`)
step('找零存余额: ₱4 more than is due typed, ₱4 into the balance, the cash table not checked')
await desk.click(tid('detail-more'))
await desk.click(tid('assign-rider'))
await desk.waitForSelector(`${tid('rider-list')} [data-rider=rider1]`)
expect(await desk.locator(tid('detail-more')).evaluate(e => !e.parentElement.open), 'the menu is folded behind the dialog')
// the focus goes into the dialog a frame after it shows; the key is only heard from there
await desk.waitForSelector(`${tid('rider-list')}:focus`)
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('rider-list'), { state: 'detached' })
expect(await desk.locator('#desk-order-detail').count() === 1, 'Esc closes the riders, not the order')
await desk.click(tid('detail-more'))
await desk.click(tid('assign-rider'))
await desk.waitForSelector(`${tid('rider-list')} [data-rider=rider1]`)
await desk.screenshot({ path: `${SHOTS}/order-actions-10-riders.png` })
await desk.click(`${tid('rider-list')} [data-rider=rider1]`)
await desk.waitForSelector(tid('detail-rider'))
expect((await read((await find(d)).id)).delivery?.rider_id === riderId, 'the rider tapped has the order')
await desk.click(tid('detail-more'))
await desk.waitForSelector(`${tid('assign-rider')}:has-text("更换骑手")`)
await desk.click(tid('assign-rider'))
await desk.waitForSelector(`${tid('rider-list')} [data-rider=rider1][aria-pressed=true]`)
await desk.screenshot({ path: `${SHOTS}/order-actions-12-change.png` })
await desk.click(tid('rider-list-close'))
await desk.waitForSelector(tid('rider-list'), { state: 'detached' })
await desk.click(tid('detail-more'))
await desk.click(tid('detail-more'))
step('指派骑手 under 更多: a dialog, a tap on the name gives the order')

// a step back: d packed again, the rider kept; b on the road, its bag brought back
const dId = (await find(d)).id
await desk.click(tid('detail-more'))
await desk.screenshot({ path: `${SHOTS}/order-actions-11-back.png` })
await desk.click(tid('to-pack'))
await desk.waitForSelector('[data-step=pack].cur')
let was = await read(dId)
expect(was.packing_status === 'ready_to_pack' && was.fulfillment_status === 'none' && !was.bags && was.delivery?.rider_id === riderId,
  `back to packing: ${was.packing_status} ${was.fulfillment_status} ${was.bags}`)
await api(desk, 'POST', `/kitchen/orders/${dId}/pack`, { bags: 3, manifest_version: was.manifest_version })
await desk.waitForSelector(`${tid('detail-bags')}:has-text("3 袋")`)
step('退回到待打包: packed again with its bags counted anew, the rider kept')
// 订单记录: every step in one dialog, the amounts beside them
await pick('order-log-btn')
await desk.waitForSelector(`${tid('change-row')}[data-action="order.unpacked"]`)
const said = await desk.locator(tid('change-row')).allInnerTexts()
expect(['下单', '接单', '改袋数', '改找零给法', '派骑手', '退回到待打包', '打包'].every(w => said.some(x => x.includes(w))) && !said.some(x => x.includes('其他操作')), `the log: ${said.join(' | ')}`)
await desk.screenshot({ path: `${SHOTS}/order-actions-15-log.png` })
await desk.click(tid('change-log-money'))
await desk.waitForSelector(`${tid('money-row')}:has-text("₱${toPay / 100}")`)
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('order-log'), { state: 'detached' })
step('订单记录: every step of the order in one dialog, and its amounts')
await desk.click(tid('order-back'))
await openOrder(b)
expect(await desk.locator(`button${tid('detail-bags')}`).count() === 0 && await desk.locator(tid('detail-bags')).count() === 1, 'on the road the bags are only shown')
step('袋数: 1 → 3 at the store, fixed once on the road')
const asked = []
desk.on('dialog', x => asked.push(x.message()))
await pick('to-counter')
await desk.waitForSelector(tid('handoff-rider'))
was = await read(idb)
expect(was.fulfillment_status === 'awaiting_handoff' && was.delivery?.status === 'assigned', `back at the counter: ${was.fulfillment_status}`)
expect(asked.length === 2 && asked[1].includes('已经拿回店里'), `the rider had left: asked whether the bag is back: ${asked.join(' | ')}`)
step('退回到待交骑手: the rider had left, asked whether the bag is back, then waiting for its rider')

// 外卖下单: the same number, registered, has its balance too
await desk.goto(BASE + '/merchant/order/delivery')
await desk.waitForSelector(tid('manual-order'))
await desk.fill(tid('mo-phone'), kept.customer_phone.replace(/^\+63/, ''))
await desk.waitForSelector(tid('mo-phone-account'))
await desk.waitForSelector(`${tid('mo-balance')}:has-text("₱0")`)
await desk.screenshot({ path: `${SHOTS}/order-actions-16-manual.png` })
// pressed, the same records as on the order; Esc closes them and what was typed stays (brian 2026-12-29)
await desk.click(tid('mo-balance'))
await desk.waitForSelector(tid('cust-balance-none'))
await desk.screenshot({ path: `${SHOTS}/order-actions-16b-manual-balance.png` })
await desk.waitForSelector(`${tid('cust-balance')}:focus`)
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('cust-balance'), { state: 'detached' })
expect((await desk.inputValue(tid('mo-phone'))).replace(/\D/g, '') !== '', 'the number is still typed in')
step('the balance of a registered customer: on the order and where the desk places one')

// a phone: the four in two rows, nothing off the screen
const phone = await open({ width: 390, height: 844 })
await login(phone, 'owner1')
await phone.goto(BASE + '/merchant/orders?order=' + idb)
await phone.click(tid('detail-more'))
await phone.waitForSelector(tid('to-pack'))
expect(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'no sideways scroll on a phone')
await phone.screenshot({ path: `${SHOTS}/order-actions-07-phone.png` })
expect(await phone.locator(`${tid('detail-actions')} ${tid('order-change-edit')}`).count() === 1, '找零存余额 is under 更多')
await phone.click(tid('assign-rider'))
await phone.waitForSelector(tid('rider-list'))
await phone.waitForTimeout(300)
expect(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'the riders fit a phone')
await phone.screenshot({ path: `${SHOTS}/order-actions-13-phone-riders.png` })
step('a phone')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order_actions e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
