// 免找零：找零存进店铺余额，第二批 (docs/CHANGE_TO_BALANCE_DESIGN.md §14.2):
// the desk takes a delivery order for a customer who says the note they pay
// with, and picks for them 找纸币，零头存余额 (no code; the picture for the
// customer says what is kept); on the order's page the desk changes it to cash
// back; once a rider has the order the desk no longer changes it. At the door
// the customer says "keep it all": the rider taps 全部存余额, confirms the
// customer said yes, and the order is delivered with all the change kept and
// 顾客当面同意 written on it. The customer opens the order and says 不是我同意的;
// the desk sees it on the order and on 核款, corrects the record there to cash
// back (the preview first: all of it taken back from the balance, the rider
// hands in the order's cash alone) and the customer's page says so; the
// platform's table by rider counts one kept on a yes, one questioned, one
// corrected. The cash table is put back as it came.
// Usage: BASE_URL=http://localhost:8080 node e2e/change_balance2.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { checkTicket, pickRider } = require('./lib.cjs')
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
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }
const amounts = (s) => (String(s).match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, '')))
// the most the Philippines' notes (₱50 the smallest, every other a multiple of it) make without going over
const notesUpTo = (c) => Math.floor(c / 5000) * 5000

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login' + next))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })
const attr = async (loc, name) => Number(await loc.getAttribute(name))

// ---- the platform checks the Philippines' cash table: change may be kept ----
const admin = await open({ width: 1360, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/pay-methods?tab=cash')
await admin.waitForSelector(tid('cash-countries'))
await admin.click('.cr-cc[data-cc=PH]')
await admin.waitForFunction(() => document.querySelector('[data-testid=cash-form] h2')?.textContent.includes('PH'))
await admin.waitForSelector(tid('cash-change'))
const wasChecked = await admin.isChecked(tid('cash-verified'))
if (!wasChecked) await admin.check(tid('cash-verified'))
await admin.check(tid('cash-change-on'))
await admin.check(tid('cash-change-notes'))
await admin.click(tid('cash-save'))
await admin.waitForSelector(tid('cash-saved'))
await admin.waitForFunction(() => document.querySelector('[data-testid=cash-change-state]')?.textContent.trim() === '已生效')
step('the platform checked the Philippines\' cash table: change may be kept')

// ---- the desk takes the order: the note the customer said, 找纸币，零头存余额 ----
const desk = await open({ width: 1440, height: 900 }, { permissions: ['clipboard-read', 'clipboard-write'] })
// what the order's picture says: every text drawn on a canvas is noted
await desk.context().addInitScript(() => {
  window.__drawn = []
  const fill = CanvasRenderingContext2D.prototype.fillText
  CanvasRenderingContext2D.prototype.fillText = function (s, ...rest) { window.__drawn.push(String(s)); return fill.call(this, s, ...rest) }
})
await login(desk, 'owner1')
await desk.goto(BASE + '/merchant/order/delivery')
await desk.waitForSelector(tid('manual-order'))
const pick = desk.locator(tid('mo-pick'))
await pick.fill('b1')
await desk.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
await pick.press('Enter')
await desk.waitForSelector(`${tid('mo-line')}:has-text("卤肉饭")`)
await desk.click(tid('mo-new-member'))
await desk.waitForSelector(tid('mo-temp'))
await desk.fill(tid('mo-phone'), '917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'))
await desk.click(tid('mo-src-wechat'))
await desk.fill(tid('mo-name'), '林太太')
const run = Date.now().toString(36).slice(-5).replace(/\d/g, d => 'abcdefghij'[d]) // letters only: digits read as a unit
await desk.evaluate(t => navigator.clipboard.writeText(t), `https://www.google.com/maps/place/Legazpi+Park+${run}/@14.5540,121.0170,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d14.5541!4d121.0172\nUnit 8B`)
await desk.locator(tid('mo-address')).focus()
await desk.keyboard.press('Control+V')
await desk.waitForSelector(`${tid('mo-pinned')}[data-pin=paste]`)
await desk.waitForFunction(() => /₱/.test(document.querySelector('[data-testid=mo-total]')?.textContent || ''))
await desk.waitForSelector(tid('mo-tender'))
expect(!(await desk.locator(tid('mo-change')).count()), 'nothing to choose before a note is said')
// the biggest note offered; what is due is the "exact" choice
const notes = (await desk.locator(`${tid('mo-tender')} option`).evaluateAll(os => os.map(o => Number(o.value)))).filter(v => v > 0)
const due = notes[0], tender = notes[notes.length - 1]
expect(notes.length >= 2 && tender > due, `a note above what is due: ${notes}`)
const change = tender - due, back = notesUpTo(change), coins = change - back
expect(back > 0 && coins > 0, `₱${change / 100} of change is notes and a rest: ${back} ${coins}`)
await desk.selectOption(tid('mo-tender'), String(tender))
await desk.waitForSelector(tid('mo-change'))
expect(await attr(desk.locator(tid('mo-change')), 'data-change') === change, `₱${tender / 100} − ₱${due / 100} change`)
expect((await desk.locator(tid('mo-change-cash')).getAttribute('class')).includes('on'), 'cash back unless the desk picks another way')
expect(await attr(desk.locator(tid('mo-change-credit')), 'data-store') === change, 'all of it may be kept')
await desk.click(tid('mo-change-notes'))
await desk.waitForFunction(() => document.querySelector('[data-testid=mo-change-notes]')?.classList.contains('on'))
expect(await attr(desk.locator(tid('mo-change-notes')), 'data-back') === back && await attr(desk.locator(tid('mo-change-notes')), 'data-store') === coins,
  `₱${back / 100} back in notes, ₱${coins / 100} kept`)
expect(amounts(await desk.locator(tid('mo-change-sum')).innerText()).includes(coins / 100), `the line under the buttons: ${await desk.locator(tid('mo-change-sum')).innerText()}`)
await shot(desk, 'change-balance2-01-desk', true)
const answer = desk.waitForResponse(r => /\/staff-orders$/.test(new URL(r.url()).pathname) && r.request().method() === 'POST')
await desk.click(tid('mo-place'))
await desk.click(tid('mo-ask-ok'))
const placed = await (await answer).json()
await desk.waitForSelector(tid('mo-done'))
const order = placed.order, token = placed.access_token
expect(order.cash_tender === tender && order.change_to === 'notes' && order.tender_change?.back === back && order.tender_change?.store === coins,
  `placed: ${order.cash_tender} ${order.change_to} ${JSON.stringify(order.tender_change)}`)
// the picture copied for the customer says what is kept
await desk.waitForFunction(() => window.__drawn.includes('找零存进本店余额'))
step(`the desk placed ${order.public_no} for ₱${due / 100}, paid with ₱${tender / 100}: ₱${back / 100} back in notes, ₱${coins / 100} kept; no code asked; the picture says it`)
await desk.click(tid('mo-next'))

// ---- the order's page: 找零存余额 to cash back; closed once a rider has it ----
const read = async () => (await desk.request.get(`${BASE}/api/v1/merchant/orders/${order.id}`, { headers: H })).json()
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${order.public_no}")`)
await desk.waitForSelector(tid('order-change-way'))
await desk.click(tid('detail-more'))
// the platform has it off in the country: the balance is there, grey, with why and where
const unchecked = r => r.request().method() === 'GET' ? r.fetch().then(async x => { const j = await x.json(); return r.fulfill({ response: x, json: { ...j, change_to: 'cash', rule: { ...j.rule, allowed: false, why: 'country' } } }) }) : r.continue()
await desk.route('**/change-to', unchecked)
await desk.reload()
await desk.click(`.ord:has-text("${order.public_no}")`)
await desk.click(tid('detail-more'))
await desk.click(tid('order-change-edit'))
await desk.waitForSelector(tid('change-way-off'))
expect((await desk.innerText(tid('change-way-off'))).includes('平台没在本国开通') && (await desk.getAttribute(tid('change-way-go'), 'href')).includes('/admin/pay-methods'), 'it says why and where to turn it on')
expect(await desk.locator(tid('change-way-credit')).isDisabled(), 'the balance is shown, not to be picked')
await shot(desk, 'change-balance2-02-off')
await desk.unroute('**/change-to', unchecked)
await desk.reload()
await desk.click(`.ord:has-text("${order.public_no}")`)
await desk.click(tid('detail-more'))
await desk.click(tid('order-change-edit'))
await desk.waitForSelector(tid('change-way-tender'))
expect(Number(await desk.inputValue(tid('change-way-tender'))) * 100 === tender, 'the sheet starts at the note said')
// any amount is typed, but none below what the rider takes
await desk.fill(tid('change-way-tender'), String(due / 100 - 1))
await desk.waitForSelector(tid('change-way-bad'))
expect(await desk.locator(tid('change-way-save')).isDisabled() && !(await desk.locator(tid('change-way-credit')).count()), 'less than what is due is not taken')
await desk.fill(tid('change-way-tender'), String(due / 100 + 37))
await desk.waitForSelector(`${tid('change-way-credit')}[data-store="3700"]`)
await desk.fill(tid('change-way-tender'), String(tender / 100))
expect((await desk.locator(tid('change-way-notes')).getAttribute('class')).includes('on'), 'and at the way kept')
expect(await desk.locator(tid('change-way-save')).isDisabled(), 'nothing to save while nothing is changed')
await desk.click(tid('change-way-cash'))
await shot(desk, 'change-balance2-02-way')
await desk.click(tid('change-way-save'))
await desk.waitForSelector(tid('order-change-note'))
let now = await read()
expect(now.change_to === 'cash' && now.cash_tender === tender && !now.tender_change?.store, `cash back: ${now.change_to} ${now.cash_tender} ${JSON.stringify(now.tender_change)}`)
// and from cash back into the balance, all of it; then cash again for the rest of this script
for (const to of ['credit', 'cash']) {
  await desk.click(tid('detail-more'))
  await desk.click(tid('order-change-edit'))
  // the desk types ₱37 more than is due for the balance, and the customer's note again after
  const say = to === 'credit' ? due + 3700 : tender
  await desk.fill(tid('change-way-tender'), String(say / 100))
  await desk.click(tid('change-way-' + to))
  if (to === 'credit') {
    await shot(desk, 'change-balance2-02-credit')
    await desk.setViewportSize({ width: 390, height: 844 })
    await shot(desk, 'change-balance2-02-phone')
    await desk.setViewportSize({ width: 1440, height: 900 })
  }
  await desk.click(tid('change-way-save'))
  await desk.waitForSelector(tid('change-way-sheet'), { state: 'detached' })
  now = await read()
  expect(now.change_to === to && now.cash_tender === say && (now.tender_change?.store ?? 0) === (to === 'credit' ? 3700 : 0), `${to}: ${JSON.stringify(now.tender_change)}`)
}
step('找零存余额: cash → all of it into the balance, and back')
if (now.acceptance_status !== 'accepted') await desk.click('.detail button:has-text("接单")')
await desk.locator(tid('adj-edit')).waitFor({ state: 'attached' })
now = await read()
for (const it of now.items) {
  const r = await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: H, data: {} })
  expect(r.ok(), `item ready: ${r.status()} ${await r.text()}`)
}
const packed = await desk.request.post(`${BASE}/api/v1/kitchen/orders/${order.id}/pack`, { headers: H, data: { bags: 1, manifest_version: now.manifest_version } })
expect(packed.ok(), `packed: ${packed.status()} ${await packed.text()}`)
// 退回备餐: packed by mistake, its dish is being made again; made and packed once more
await desk.waitForSelector('[data-step=deliver].cur, [data-step=pack].done')
desk.once('dialog', d => d.accept())
await desk.click(tid('detail-more'))
await desk.click(tid('to-cook'))
await desk.waitForFunction(() => !document.querySelector('[data-testid=detail-bags]'))
now = await read()
expect(now.packing_status === 'waiting_items' && now.fulfillment_status === 'none' && now.items.every(i => !i.needs_prep || i.prep_status === 'preparing'),
  `back to the kitchen: ${now.packing_status} ${now.items.map(i => i.prep_status)}`)
// the kitchen's screen says it came back and what was made once already
const kitchen = await open({ width: 1280, height: 860 })
await login(kitchen, 'owner1')
await kitchen.goto(BASE + '/kitchen')
await kitchen.waitForSelector(`${tid('k-back')}:has-text("退回备餐")`)
expect(await kitchen.locator(tid('k-made')).count() === now.items.filter(i => i.needs_prep).length, 'every dish made before is marked')
await shot(kitchen, 'change-balance2-02-kitchen')
for (const it of now.items.filter(i => i.prep_status !== 'ready')) await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: H, data: {} })
const again = await desk.request.post(`${BASE}/api/v1/kitchen/orders/${order.id}/pack`, { headers: H, data: { bags: 1, manifest_version: now.manifest_version } })
expect(again.ok(), `packed again: ${again.status()} ${await again.text()}`)
await kitchen.waitForSelector(tid('k-back'), { state: 'detached' })
await kitchen.context().close()
step('退回备餐: the dish is being made again, then ready and packed anew')
await pickRider(desk, 'rider1')
for (let i = 0; i < 20 && (await read()).delivery?.status !== 'assigned'; i++) await desk.waitForTimeout(300)
await desk.click(tid('detail-more'))
await desk.click(tid('order-change-edit'))
await desk.waitForSelector(tid('change-way-closed'))
expect(!(await desk.locator(tid('change-way-save')).count()), 'nothing to save once a rider has the order')
await desk.click(`${tid('change-way-sheet')} ${tid('change-way-close')}`)
step('on the order\'s page the desk changed it to cash back; with rider1 it is no longer changed there')

// ---- at the door the customer says "keep it all": the rider confirms their yes ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1', '?next=/work')
await rider.waitForURL('**/work**')
const card = rider.locator(`[data-delivery="${order.public_no}"]`)
await card.waitFor()
await card.locator('[data-act=open]').click()
await checkTicket(rider, order.order_no)
await rider.click('[data-act=pickup]')
await rider.click('[data-act=arrive]')
await rider.waitForSelector('[data-act=deliver]')
expect(Number(await rider.inputValue('input[name=collected]')) === tender / 100, 'the cash box starts at the note said')
const more = rider.locator(`${tid('rider-way-pick')} button[data-more="1"][data-way=credit]`)
await more.waitFor()
// without the customer's yes nothing is kept
let asked = ''
rider.once('dialog', d => { asked = d.message(); d.dismiss() })
await more.click()
expect(asked.includes('同意'), `the rider is asked whether the customer said yes: ${asked}`)
expect(!(await rider.locator(tid('rider-way-agreed')).count()), 'no yes, nothing kept')
rider.once('dialog', d => d.accept())
await more.click()
await rider.waitForSelector(tid('rider-way-agreed'))
const plan = rider.locator(tid('rider-way-plan'))
expect(await attr(plan, 'data-store') === change && await attr(plan, 'data-back') === 0 && await attr(plan, 'data-agreed') === 1, `all ₱${change / 100} kept on the customer's yes`)
await shot(rider, 'change-balance2-03-rider')
await rider.click('[data-act=deliver]')
let done
for (let i = 0; i < 20; i++) {
  done = await read()
  if (done.fulfillment_status === 'delivered') break
  await rider.waitForTimeout(500)
}
expect(done.fulfillment_status === 'delivered' && done.cash?.amount_collected === due && done.cash?.amount_given === tender && done.cash?.change_in === change &&
  done.cash?.change_cash === 0 && done.cash?.change_to === 'credit' && done.cash?.change_agreed === true && done.tender_change?.agreed === true,
  `delivered with ₱${change / 100} kept on a yes at the door: ${done.fulfillment_status} ${JSON.stringify(done.cash)}`)
step(`at the door: the customer said yes, the rider confirmed it, ₱${change / 100} went to their balance (顾客当面同意)`)

// ---- the customer: 不是我同意的 ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(`${BASE}/o/${token}`)
await cust.waitForSelector(tid('od-change-line'))
expect(await attr(cust.locator(tid('od-change-line')), 'data-store') === change, 'the order page says what was kept')
await cust.waitForSelector(tid('od-change-agreed'))
cust.once('dialog', d => d.accept())
await cust.click(tid('od-change-dispute'))
await cust.waitForSelector(tid('od-change-disputed'))
expect(!(await cust.locator(tid('od-change-dispute')).count()), 'said once')
await shot(cust, 'change-balance2-04-customer', true)
step('the customer said 不是我同意的 on the order\'s page')

// ---- the desk: on the order, and corrected on 核款 before the cash is counted ----
await desk.goto(BASE + '/merchant/orders')
await desk.click('.orders-toolbar .seg button:nth-child(2)') // 历史: a delivered order
await desk.click(`.ord:has-text("${order.public_no}")`)
await desk.waitForSelector(tid('order-change-dispute'))
expect(await desk.locator(tid('order-change-agreed')).count() === 1, 'the order says it was kept on a yes at the door')
await desk.goto(BASE + '/merchant/cash')
const row = desk.locator('table.data tbody tr').filter({ hasText: done.public_no })
await row.locator(tid('cash-dispute')).waitFor()
expect(await row.locator(tid('cash-change-agreed')).count() === 1, '核款 marks the yes at the door')
expect(await attr(row.locator(tid('cash-change')), 'data-owed') === due + change, `₱${(due + change) / 100} to hand in before the correction`)
await row.locator(tid('cash-fix')).click()
await desk.waitForSelector(tid('change-fix-sheet'))
expect(Number(await desk.inputValue(tid('change-fix-given'))) === tender / 100, 'the sheet starts at what the rider wrote down')
expect(await desk.locator(tid('change-fix-ok')).isDisabled(), 'nothing to correct yet')
await desk.selectOption(tid('change-fix-way'), 'cash')
const preview = desk.locator(tid('change-fix-preview'))
await preview.waitFor()
expect(await attr(preview, 'data-store') === 0 && await attr(preview, 'data-back') === change && await attr(preview, 'data-moved') === -change && await attr(preview, 'data-lost') === 0,
  `the preview: all ₱${change / 100} taken back from the balance and given in cash: ${await preview.innerText()}`)
expect(await attr(desk.locator(tid('change-fix-owed')), 'data-owed') === due, `the rider hands in ₱${due / 100}`)
expect(await desk.inputValue(tid('change-fix-reason')) === 'not_agreed', 'the reason starts at what the customer said')
await shot(desk, 'change-balance2-05-fix')
await desk.click(tid('change-fix-ok'))
await desk.waitForSelector(tid('cash-fix-note'))
await row.locator(tid('cash-change-fixed')).waitFor()
expect(!(await row.locator(tid('cash-dispute')).count()), 'the correction answers the customer')
expect(Math.round(Number(await row.locator(tid('cash-back')).inputValue()) * 100) === due, `the box follows: ₱${due / 100} to hand in`)
done = await read()
expect(done.cash?.change_in === 0 && done.cash?.change_cash === change && done.cash?.change_to === 'cash' && done.cash?.change_agreed === true && done.tender_change?.fixed === true,
  `corrected: ${JSON.stringify(done.cash)}`)
await shot(desk, 'change-balance2-06-cash', true)
step(`核款: corrected to cash back before counting: ₱${change / 100} taken back from the balance, the rider hands in ₱${due / 100}`)

await cust.reload()
await cust.waitForSelector(tid('od-change-fixed'))
expect(await attr(cust.locator(tid('od-change-line')), 'data-store') === 0, 'nothing kept any more')
await cust.waitForSelector(tid('od-change-dispute-done'))
step('the customer\'s order says the store corrected it')

// ---- the platform: by rider ----
await admin.reload()
await admin.waitForSelector(tid('cash-countries'))
await admin.click('.cr-cc[data-cc=PH]')
await admin.waitForSelector(tid('change-rider-row'))
const riders = await admin.locator(tid('change-rider-row')).evaluateAll(rs => rs.map(r => ({ agreed: Number(r.dataset.agreed), disputed: Number(r.dataset.disputed), fixed: Number(r.dataset.fixed) })))
expect(riders.some(r => r.agreed >= 1 && r.disputed >= 1 && r.fixed >= 1), `by rider: ${JSON.stringify(riders)}`)
await admin.locator(tid('change-riders')).scrollIntoViewIfNeeded()
await shot(admin, 'change-balance2-07-riders')
step('the platform\'s table by rider: kept on a yes, questioned, corrected')

// ---- the table goes back as it came ----
if (!wasChecked) {
  await admin.uncheck(tid('cash-verified'))
  await admin.click(tid('cash-save'))
  await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '未核对')
  step('the table is not checked again')
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('change_balance2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
