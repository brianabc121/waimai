// End-to-end walk through the delivery loop in a real browser:
// customer orders -> cashier accepts and assigns -> the kitchen screen and the
// staff workbench cook and pack -> the same person switches to the rider
// identity, picks up and delivers with cash -> owner reconciles.
// Usage: BASE_URL=http://localhost:8080 node e2e/flow.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, checkTicket, customerOrderNo, pickRider, ksTurnTo } = require('./lib.cjs')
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
  page.on('dialog', d => d.accept('e2e reason'))
  return page
}
async function login(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : /^((kitchen|rider|zhang|wang)\d|e2e\d+$)/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })

// ---- customer ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
// popcorn chicken has a required option group
await cust.click('.item:has-text("盐酥鸡") button')
await cust.waitForSelector('.sheet')
if (!(await cust.locator('.sheet-foot .btn.primary').isDisabled())) throw new Error('required option should block adding')
await cust.click('.sheet label.opt:has-text("中辣")')
await shot(cust, '01-options')
await cust.click('.sheet-foot .btn.primary')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await shot(cust, '02-menu')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '王小明' })
const placeBtn = cust.locator('.bottombar .btn.primary')
await cust.waitForSelector('.totals')
await shot(cust, '03-checkout')
const total = (await cust.locator('.totals .sum b').last().innerText()).trim()
const disc = (await cust.locator('.totals .disc').innerText()).replace(/\s+/g, ' ')
// The store picks whichever live promotion saves more: normally 满200减20, but
// between 22:00 and 02:00 store time the late-night 10% off wins.
const promoName = ['满200减20', '夜宵九折'].find(n => disc.includes(n))
if (!promoName) throw new Error('promotion missing at checkout: ' + disc)
await placeBtn.click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector('[data-testid=status]')
const status = () => cust.locator('[data-testid=status]').innerText()
const expectStatus = async (text) => {
  await cust.waitForFunction(t => document.querySelector('[data-testid=status]')?.textContent?.includes(t), text, { timeout: 8000 })
}
await expectStatus('等待商家接单')
const orderNo = (await cust.locator('[data-testid=order-no]').innerText()).trim()
await shot(cust, '04-pending')
await cust.locator(`.totals tr.disc:has-text("${promoName}")`).waitFor()   // the order keeps the discount
step(`customer placed ${orderNo}, total ${total}`)

// ---- cashier accepts and assigns ----
const desk = await open({ width: 1280, height: 800 })
await login(desk, 'cashier1')
await desk.click(`.ord:has-text("${orderNo}")`)
await shot(desk, '05-desk')
await desk.click('.detail button:has-text("接单")')
// a rider is given once the order is packed (docs/DISPATCH_DESIGN.md §7.3)
await desk.waitForSelector('[data-testid=assign-after-pack]', { state: 'attached' })
if (await desk.locator('[data-testid=assign-rider]').count()) throw new Error('no rider before the order is packed')
// one line of steps on the order details: taken, now being made (mockups order-detail-screens)
await desk.locator('[data-testid=detail-steps] [data-step=accept].done').waitFor()
await desk.locator('[data-testid=detail-steps] [data-step=cook][aria-current=step]').waitFor()
await expectStatus('备餐中')   // pushed to the customer page over SSE, no reload
step('cashier accepted; no rider before packing; customer page updated live to "preparing"')

// ---- kitchen ----
const kitchen = await open({ width: 1280, height: 800 })
await login(kitchen, 'kitchen1')
await kitchen.waitForURL('**/work')   // staff without back-office access land on the workbench
await kitchen.goto(BASE + '/kitchen')
const card = kitchen.locator(`[data-testid=ks-ticket][data-no="${orderNo}"]`)
await card.waitFor()
// station tabs: the drinks station sees only the drink, the fryer only the fried item
await kitchen.click('[data-testid=ks-stations] button:has-text("饮品台")')
await card.locator(':text("冰柠檬茶")').first().waitFor()
if (await card.locator('.ks-line[data-name="盐酥鸡"]').count()) throw new Error('drinks station must not see fried items')
await kitchen.click('[data-testid=ks-stations] button:has-text("炸台")')
await card.locator('.ks-line[data-name="盐酥鸡"]').waitFor()
if (await card.locator('.ks-line[data-name="冰柠檬茶"]').count()) throw new Error('fryer must not see drinks')
await shot(kitchen, '06b-kitchen-station')
await kitchen.click('[data-testid=ks-stations] [data-station=all]')
await shot(kitchen, '06-kitchen')
step('kitchen stations each see only their own items')
await kitchen.click('[data-test=tab-out]')
await kitchen.locator(`[data-testid=ks-x-wait] [data-testid=ks-wait-row][data-no="${orderNo}"]`).waitFor()   // 等齐: cannot pack yet
await kitchen.click('[data-test=tab-cook]')

// ---- workbench, in-store identity: 小张 works the fryer and the hot kitchen ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'zhang1')
await cook.waitForURL('**/work')
const fry = cook.locator('[data-task="盐酥鸡"]')
await fry.waitFor()
if (await cook.locator('[data-task="冰柠檬茶"]').count()) throw new Error('the workbench must only show the dishes of my own stations')
if ((await cook.locator('[data-testid=identity]').innerText()).trim() !== '店内') throw new Error('a cook has the in-store identity only')
await shot(cook, '06c-workbench-store')
await fry.locator('[data-act=start]').click()
await card.locator('.ks-line.preparing[data-name="盐酥鸡"]').waitFor()   // the kitchen screen follows live
await fry.locator('[data-act=ready]').click()
await cook.locator('[data-testid=store-empty]').waitFor()
await cook.click('[data-testid=tab-done]')
await cook.locator('[data-ready="盐酥鸡"]').waitFor()
step('workbench: the cook saw only the fryer dish, started and finished it; the kitchen screen followed')
// the drink is finished on the kitchen screen: a tap on its own line
await ksTurnTo(kitchen, card)
await card.locator('.ks-line[data-name="冰柠檬茶"]').click()

// ---- workbench: 小王 packs in store, then switches to the rider identity ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'wang1')
await rider.waitForURL('**/work')
const pack = rider.locator(`[data-pack="${orderNo}"]`)
await pack.locator(':text("待打包")').waitFor()
await pack.locator('[data-act=pack]').click()
const packBtn = rider.locator('[data-act=confirm-pack]')
if (!(await packBtn.isDisabled())) throw new Error('packing must need every line ticked')
for (const box of await rider.locator('[data-testid=pack-sheet] input[type=checkbox]').all()) await box.check()
await shot(rider, '07-packing')
await packBtn.click()
await pack.locator(':text("已打包")').waitFor()
await expectStatus('等待骑手取餐')
step('workbench: packed in store; customer sees "waiting for rider", not "out for delivery"')

// packed: now the desk gives it to 小王, who holds two posts, packing and rider
await desk.waitForSelector('[data-testid=assign-rider]', { state: 'attached' })
await pickRider(desk, 'wang1')
await desk.waitForSelector('.detail :text("小王")')
await desk.locator('[data-testid=detail-rider]:has-text("小王")').waitFor()
await desk.locator('[data-testid=detail-steps] [data-step=deliver][aria-current=step]').waitFor()
await rider.locator('[data-testid=rider-busy]').waitFor()   // told about the delivery waiting under the other identity
step('desk gave the packed order to 小王')

await rider.click('[data-testid=identity]')
await rider.locator('[data-testid=identity-sheet] [data-id=rider]:has-text("现在有 1 个任务")').waitFor()
await shot(rider, '07b-switch-identity')
await rider.click('[data-testid=switch-go]')
const task = rider.locator(`[data-delivery="${orderNo}"]`)
await task.waitFor()
await shot(rider, '08-rider-pickup')
await task.locator('[data-act=open]').click()
await checkTicket(rider, await customerOrderNo(cust))   // the ticket's last 3 digits (docs/HANDOFF_CHECK_DESIGN.md)
await rider.click('[data-act=pickup]')
await expectStatus('配送中')
// a failed attempt: rider reports a problem, the desk sends the order out again
// (an address not found needs neither the wait at the door nor a photo: docs/DELIVERY_FAIL_DESIGN.md §4.1)
await rider.click('[data-act=problem]')
await rider.click('[data-testid=problem-sheet] button[data-code=address]')
await rider.click('[data-act=submit-problem]')
await expectStatus('没能送到')
await desk.locator('.detail button:has-text("重新配送")').waitFor()
await desk.locator('[data-testid=detail-steps] [data-step=deliver].bad').waitFor()
await shot(desk, '09a-delivery-failed')
await desk.click('.detail button:has-text("重新配送")')
await expectStatus('等待骑手取餐')
await task.locator('[data-act=open]').click()
await checkTicket(rider, await customerOrderNo(cust))   // the ticket's last 3 digits (docs/HANDOFF_CHECK_DESIGN.md)
await rider.click('[data-act=pickup]')
await expectStatus('配送中')
step('failed delivery was sent out again')
await rider.click('[data-act=arrive]')
await expectStatus('骑手已到达')
await rider.locator('[data-quick]').first().click()   // a round note: the page works out the change
await rider.locator('[data-testid=change]').waitFor()
// delivered with the note still chosen: what is recorded is the amount due,
// the change went back to the customer (review 5b80f72 F03-1)
await shot(rider, '09-rider-deliver')
await rider.click('[data-act=deliver]')
await expectStatus('已送达')
await rider.click('[data-testid=tab-done]')
await rider.locator(`[data-done="${orderNo}"]`).waitFor()
await shot(cust, '10-delivered')
step('rider identity: picked up, arrived and delivered with cash')

// ---- owner reconciles ----
const owner = await open({ width: 1280, height: 800 })
await login(owner, 'owner1')
await owner.goto(BASE + '/merchant/cash')
const row = owner.locator(`tr:has-text("${orderNo}")`)
// the rider took a round note and gave change: collected is the amount due
const sums = await row.locator('.ox-money').allInnerTexts()
if (sums[0] !== sums[1]) throw new Error(`the rider's cash: due ${sums[0]}, collected ${sums[1]}`)
// the box emptied is not "nothing came back": told so, and still to check (review 5b80f72 F03-13)
const back = row.locator('[data-testid=cash-back]')
const handed = await back.inputValue()
await back.fill('')
await row.locator('[data-testid=cash-reconcile]').click()
await owner.locator('.banner.bad:has-text("请填交回金额")').waitFor()
await back.fill(handed)
await row.locator('button:has-text("确认核款")').click()
await row.locator(':text("已核款")').waitFor()
await shot(owner, '11-cash')
await owner.goto(BASE + '/merchant/promos'); await owner.waitForSelector('table.data tbody tr b')
await owner.click('button:has-text("试算"):not(h2)')
await owner.locator('.tag.ok:has-text("采用")').waitFor()
await shot(owner, '11b-promotions')
// the dine-in tab opened by its address tries the dine-in set (review 5b80f72 F03-3)
await owner.goto(BASE + '/merchant/promos?tab=dine'); await owner.waitForSelector('[data-testid=promo-new]')
const [tried] = await Promise.all([owner.waitForRequest(r => r.url().includes('/promotion-trial')), owner.click('button:has-text("试算"):not(h2)')])
if (tried.postDataJSON().service_type !== 'dine_in') throw new Error('the dine-in tab tried ' + tried.postData())
step('promotions page lists offers and the trial picks one')
await owner.goto(BASE + '/merchant/menu'); await owner.waitForSelector('table.data'); await shot(owner, '12-menu-admin')
await owner.goto(BASE + '/merchant/settings'); await owner.waitForSelector('form.card'); await shot(owner, '13-settings')
step('owner reconciled the cash')

// ---- Excel import: download the template, upload it, review, confirm ----
await owner.goto(BASE + '/merchant/menu'); await owner.waitForSelector('table.data')
await owner.click('[data-testid=open-bulk]')
await owner.waitForSelector('[data-testid=bulk-import]')
const dl = owner.waitForEvent('download')
await owner.click('[data-testid=open-import]')
await owner.click('[data-testid=import-template]')
const tpl = `${SHOTS}/menu-template.xlsx`
await (await dl).saveAs(tpl)
await owner.setInputFiles('[data-testid=import-file]', tpl)
await owner.locator('[data-testid=import-summary]:has-text("3 行可导入")').waitFor({ timeout: 20000 })
await shot(owner, '12b-import-preview')
await owner.click('[data-testid=import-apply]')
await owner.locator('.banner.ok:has-text("已导入")').waitFor()
step('menu spreadsheet was parsed in the background, reviewed and imported')

// ---- scheduled pickup order ----
const later = await open({ width: 390, height: 844 })
await later.goto(BASE + '/s/makati')
await later.waitForSelector('.item')
await later.click('.item:has-text("瓶装水") .stepper button.fill, .item:has-text("瓶装水") button.fill')
await later.click('.bottombar .btn.primary')
await customerLogin(later, null, { pickup: true })
await later.fill('input[autocomplete=name]', '李预约')
await later.click('[data-testid=when-later]')
const slot = later.locator('[data-testid=slot-sheet] [data-testid=slot]').nth(4)
const slotText = (await slot.innerText()).trim()
await slot.click()
await later.locator(`[data-testid=when-later]:has-text("${slotText}")`).waitFor()
await shot(later, '15-checkout-scheduled')
await later.locator('.bottombar .btn.primary').click()
await later.waitForURL('**/o/**')
await later.locator(`[data-testid=scheduled]:has-text("${slotText}")`).waitFor()
const laterNo = (await later.locator('[data-testid=order-no]').innerText()).trim()
if (await desk.locator('[data-testid=order-back]').isVisible()) await desk.click('[data-testid=order-back]')
await desk.click(`.ord:has-text("${laterNo}")`)
await desk.click('.detail button:has-text("接单")')
await later.waitForFunction(() => document.querySelector('[data-testid=status]')?.textContent?.includes('按预约时间'), null, { timeout: 8000 })
await shot(later, '16-order-scheduled')
await kitchen.waitForTimeout(800)
if (await kitchen.locator(`[data-testid=ks-ticket][data-no="${laterNo}"]`).count()) throw new Error('a scheduled order must not reach the kitchen before its preparation time')
step(`scheduled order ${laterNo} for ${slotText} accepted and held back from the kitchen`)

// English view of the same storefront
const en = await open({ width: 390, height: 844 })
await en.goto(BASE + '/s/makati'); await en.waitForSelector('.item'); await en.locator('[data-testid=lang-btn]').filter({ visible: true }).first().click(); await en.click('[data-testid=lang-en]')
await en.waitForSelector('text=Popcorn Chicken'); await shot(en, '14-english')
step('language switch shows English names')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('E2E OK')
})().catch(e => { console.error(e); process.exit(1) })
