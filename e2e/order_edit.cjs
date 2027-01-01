// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5, first batch): the customer orders; the desk changes the unit and the
// note before a rider has it (the old address shows, nothing marked out);
// a rider is given the order and the unit changes again: the order is marked
// "address changed", the rider's task says so until they tap "got it", and
// the desk then sees that they did; the change log lists both changes; the
// customer's page shows the old address.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_edit.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, pickRider, checkTicket, customerOrderNo } = require('./lib.cjs')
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

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return r.json()
}, [method, path, body])

// ---- the customer orders, unit 12F ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '黄小姐', unit: '12F' })
await cust.waitForSelector('.totals')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderUrl = cust.url()
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
step(`customer placed ${orderNo}`)

// ---- the desk accepts and changes the unit and the note: no rider yet ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
// the panel takes the order as the desk has it: wait for the accepted one,
// or the save is refused as changed meanwhile (VERSION_CONFLICT)
await desk.waitForSelector(`.ord:has-text("${orderNo}"):has-text("已接单")`)
await desk.waitForSelector(tid('oe-open-place'))
expect(await desk.locator(tid('oe-open-contact')).count() === 1, 'the customer card has its own 修改')
expect(!(await desk.locator(tid('changed-place')).count()), 'nothing changed yet: no 已改 on the card')
const total = (await desk.locator(`.ord:has-text("${orderNo}") .order-amount`).innerText()).trim()
// the address card's 修改 shows the address alone (docs/ORDER_EDIT_POPUP_DESIGN.md §2.2, brian 2026-12-21)
await desk.click(tid('oe-open-place'))
await desk.waitForSelector(tid('oe-panel'))
await desk.waitForSelector(tid('oe-unit'))
expect(!(await desk.locator(tid('oe-part-contact')).count()) && !(await desk.locator(tid('oe-part-order')).count()) &&
  !(await desk.locator(tid('oe-note')).count()), 'the address alone in the popup')
expect(await desk.locator(tid('oe-save')).isDisabled(), 'nothing changed: nothing to save')
await desk.fill(tid('oe-unit'), '15C')
await desk.waitForSelector(`${tid('oe-sum')}:has-text("改了 1 项")`)
expect(await desk.locator(tid('oe-save')).isDisabled(), 'why is asked first')
await desk.click(`${tid('oe-reasons')} [data-reason=call]`)
await shot(desk, 'order-edit-01-panel')
await desk.click(tid('oe-save'))
await desk.waitForSelector(tid('oe-done'))
await desk.waitForSelector(tid('oe-panel'), { state: 'detached' })
// the next popup takes the order as the desk has it: wait for the changed one
// (its old address shows), or that save is refused as changed meanwhile
// (VERSION_CONFLICT) when the list answers slowly
await desk.waitForSelector(`${tid('old-address')}:has-text("12F")`)
// no note yet: the note line is there with its own 修改, which shows the note and the time alone
await desk.click(`${tid('ord-order-note')}[data-empty] ${tid('oe-open-order')}`)
await desk.waitForSelector(tid('oe-note'))
expect(!(await desk.locator(tid('oe-part-place')).count()) && !(await desk.locator(tid('oe-unit')).count()) &&
  !(await desk.locator(tid('oe-part-contact')).count()), 'the note and the time alone')
await desk.fill(tid('oe-note'), '不要辣')
await desk.click(`${tid('oe-reasons')} [data-reason=call]`)
await desk.click(tid('oe-save'))
await desk.waitForSelector(`${tid('ord-order-note')}:not([data-empty]):has-text("不要辣")`)
await desk.waitForSelector(`${tid('old-address')}:has-text("12F")`)
expect(!(await desk.locator(`${tid('old-address')} .tag`).count()), 'no rider had it: the old address is not marked out')
expect(!(await desk.locator(`.ord:has-text("${orderNo}") ${tid('addr-changed-tag')}`).count()), 'no tag on the list before a rider')
expect((await desk.locator(`.ord:has-text("${orderNo}") .order-amount`).innerText()).trim() === total, 'the amount stays')
await desk.waitForSelector(tid('reprint-hint'))
step('desk changed the unit from the address card and the note from the note line, each alone, before a rider: the old address shows, nothing marked out, the amount stays')

// ---- made and packed, a rider is given the order (docs/DISPATCH_DESIGN.md §7.3); the unit changes again ----
{
  let o = (await api(desk, 'GET', '/merchant/branches/1/orders')).orders.find(x => x.public_no === orderNo)
  for (const it of o.items.filter(i => i.needs_prep)) o = await api(desk, 'POST', `/kitchen/items/${it.id}/ready`, {})
  await api(desk, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
}
await desk.waitForSelector('[data-testid=assign-rider]', { state: 'attached' })
await pickRider(desk, 'rider1')
await desk.waitForSelector('[data-testid=detail-rider]', { timeout: 10000 }).catch(() => {})
await desk.waitForSelector(`${tid('changed-place')}:has-text("1")`)
await desk.waitForSelector(`${tid('changed-order')}:has-text("1")`)
expect(!(await desk.locator(tid('changed-contact')).count()), 'the customer was not changed: no 已改 on its card')
expect(!(await desk.locator(tid('oe-open-order')).count()), 'packed: the note has no 修改 any more')
await desk.click(tid('oe-open-place'))
await desk.waitForSelector(tid('oe-unit'))
await desk.fill(tid('oe-unit'), '16D')
await desk.click(`${tid('oe-reasons')} [data-reason=message]`)
await desk.waitForSelector(`${tid('oe-sum')}:has-text("骑手")`)
await desk.click(tid('oe-save'))
await desk.waitForSelector(`${tid('old-address')}.marked:has-text("15C")`)
await desk.waitForSelector(`${tid('old-address-rider')}:has-text("还没点")`)
await desk.waitForSelector(`.ord:has-text("${orderNo}") ${tid('addr-changed-tag')}`)
await shot(desk, 'order-edit-02-desk-marked')
step('with rider1 on it: the order is marked 地址已改 and waits for the rider')

// ---- the rider sees it and taps "got it" ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1', '?next=/work')
await rider.waitForURL('**/work**')
const card = rider.locator(`[data-delivery="${orderNo}"]`)
await card.waitFor()
await card.locator(tid('rider-changed-card')).waitFor()
await shot(rider, 'order-edit-03-rider-list')
await card.locator('[data-act=open]').click()
// before the ticket's digits: that it changed, not to what, and no 知道了 yet (docs/RIDER_VERIFY_DESIGN.md §3.2)
await rider.waitForSelector(tid('rider-changed-locked'))
const before = await rider.locator(tid('rider-changed')).innerText()
expect(!/16D|15C/.test(before), `the address before the digits: ${before}`)
expect(!(await rider.locator(tid('rider-changes-ok')).count()), 'no 知道了 before the digits')
await checkTicket(rider, await customerOrderNo(cust))
await rider.waitForSelector(tid('rider-addr-changed'))
expect((await rider.locator(tid('rider-changed')).innerText()).includes('16D'), 'the rider sees the new unit')
await shot(rider, 'order-edit-04-rider-task')
await rider.click(tid('rider-changes-ok'))
await rider.waitForSelector(tid('rider-changes-seen'))
step('the rider read that it changed, typed the digits, saw 地址改了 with before and after, and tapped 知道了')

await desk.waitForSelector(`${tid('old-address-rider')}:has-text("看过")`, { timeout: 15000 })
// the card's 已改 2 次 opens the change log on the changes only (§2.3)
await desk.waitForSelector(`${tid('changed-place')}:has-text("2")`)
await desk.click(tid('changed-place'))
await desk.waitForSelector(`${tid('oe-tab-log')}[aria-selected=true]`)
await desk.waitForSelector(`${tid('change-log-only')}.on`)
await desk.waitForSelector(`${tid('change-row')}[data-action="order.details_changed"]`)
expect(await desk.locator(`${tid('change-row')}[data-action="order.details_changed"]`).count() === 3, 'three changes in the log')
expect(!(await desk.locator(`${tid('change-row')}[data-action="delivery.assigned"]`).count()), 'only the changes: no rider row')
await desk.click(tid('change-log-all'))
await desk.waitForSelector(`${tid('change-row')}[data-action="delivery.assigned"]`)
await desk.waitForSelector(`${tid('change-rider-seen')}:has-text("看过")`)
await shot(desk, 'order-edit-05-change-log', true)
step('the desk sees the rider saw it; the change log lists the three changes and the rider assigned')

// ---- on a phone the popup fills the screen, opened on the card clicked (docs/ORDER_EDIT_POPUP_DESIGN.md §2.4) ----
await desk.click(tid('oe-close'))
await desk.waitForSelector(tid('oe-panel'), { state: 'detached' })
await desk.setViewportSize({ width: 390, height: 844 })
await desk.click(tid('oe-open-contact'))
await desk.waitForSelector(tid('oe-name'))
expect(!(await desk.locator(tid('oe-part-place')).count()), 'the customer alone')
const box = await desk.locator(tid('oe-panel')).boundingBox()
expect(box.x <= 1 && box.width >= 389 && box.height >= 843, `the popup fills the phone: ${JSON.stringify(box)}`)
await shot(desk, 'order-edit-10-phone')
await desk.click(tid('oe-close'))
await desk.setViewportSize({ width: 1440, height: 900 })
step('on a phone: the customer card opens the popup on the customer, the whole screen')

// ---- the customer's page shows the old address ----
await cust.goto(orderUrl)
await cust.waitForSelector(`${tid('od-old-address')}:has-text("15C")`)
step('the customer page shows the old address')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order_edit e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
