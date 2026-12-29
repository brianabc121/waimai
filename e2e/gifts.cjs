// Buy an item, get another free (商品营销 · 买赠) in a real browser: the
// owner sets "buy 卤肉饭, get 瓶装水"; the storefront says so on the item and
// in the cart; the checkout, the customer's order page, the store's order
// page, the kitchen and the slip all mark the free line 赠送; an order placed
// by staff gets the gift as well.
// Usage: BASE_URL=http://localhost:8080 node e2e/gifts.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))

// ---- the owner sets the gift ----
await owner.goto(BASE + '/merchant/item-promos')
await owner.waitForSelector(tid('promo-new'))
const name = `买饭送水${Date.now() % 100000}`
await owner.click(tid('promo-new'))
await owner.fill('.sheet input[required]', name)
await owner.selectOption(tid('promo-kind'), 'dish_gift')
await owner.waitForSelector(tid('gift-item'))
// an item with a required choice cannot be the gift
await owner.selectOption(tid('gift-item'), { label: await owner.locator(`${tid('gift-item')} option`, { hasText: '盐酥鸡' }).first().innerText() })
await owner.locator(`${tid('dish-pick')} label.check`, { hasText: '卤肉饭' }).first().locator('input').check()
await owner.click('.sheet .btn.primary')
await owner.locator('.sheet .banner.bad', { hasText: '必须选规格' }).waitFor()
await owner.selectOption(tid('gift-item'), { label: await owner.locator(`${tid('gift-item')} option`, { hasText: '瓶装水' }).first().innerText() })
expect(await owner.inputValue(tid('gift-n')) === '1', 'one gift per one bought by default')
await shot(owner, 'gift-01-form')
await owner.click('.sheet .btn.primary')
await owner.waitForSelector('.sheet', { state: 'detached' })
const row = owner.locator('tbody tr', { hasText: name })
expect((await row.locator(tid('promo-rule')).innerText()).includes('每买 1 件送 瓶装水 ×1'), 'the list says what is given')
await row.locator('button.op.red', { hasText: '发布' }).click()
await row.locator('.tag.ok').waitFor()
await shot(owner, 'gift-02-list')
step('the owner publishes "buy 卤肉饭, get 瓶装水"')

try {
  // ---- the customer ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati?lang=zh')
  await cust.waitForSelector('.item')
  const deals = await cust.locator(tid('dish-deal')).allInnerTexts()
  expect(deals.some(d => d.includes('买就送 瓶装水 ×1')), 'the item says what it comes with: ' + deals.join(' | '))
  await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
  await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
  await shot(cust, 'gift-03-store')
  await cust.click(tid('open-cart'))
  await cust.waitForSelector(tid('cart-sheet'))
  expect((await cust.locator(tid('cart-gift')).first().innerText()).includes('瓶装水 ×2'), 'the cart shows two free waters')
  await shot(cust, 'gift-04-cart')
  await cust.click(tid('open-cart'))
  await cust.click(tid('go-checkout-bar'))
  await customerLogin(cust, null, { pickup: true })
  await cust.waitForSelector('.totals')
  const coLine = cust.locator('.co-line', { hasText: '瓶装水' })
  await coLine.locator(tid('gift-tag')).waitFor()
  expect((await coLine.innerText()).includes('×2'), 'two waters are given at checkout')
  await shot(cust, 'gift-05-checkout', true)
  step('the storefront, the cart and the checkout show the gift')

  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.click(tid('place-order'))
  await cust.waitForURL('**/o/**')
  await cust.waitForSelector(tid('status'))
  const odLine = cust.locator('.od-item', { hasText: '瓶装水' })
  await odLine.locator(tid('gift-tag')).waitFor()
  await shot(cust, 'gift-06-order', true)
  const orderNo = (await cust.locator(tid('order-no')).first().innerText().catch(() => '')).trim()
  step('the customer\'s order page marks the free water 赠送')

  // ---- the store's order page, the slip and the kitchen ----
  await owner.goto(BASE + '/merchant/orders')
  await owner.waitForSelector('.ord')
  await (orderNo ? owner.locator('.ord', { hasText: orderNo }) : owner.locator('.ord')).first().click()
  const line = owner.locator(`${tid('order-line')}`, { hasText: '瓶装水' })
  await line.locator(tid('gift-tag')).waitFor()
  await shot(owner, 'gift-07-desk')
  await owner.click('.detail button:has-text("接单")')
  await owner.waitForTimeout(500)
  step('the store\'s order page marks it')
  const href = await owner.locator('a[href*="/ticket/"]').first().getAttribute('href')
  const slip = await open({ width: 420, height: 800 })
  await slip.context().addCookies(await owner.context().cookies())
  await slip.goto(BASE + href.split('?')[0])
  await slip.locator('.line', { hasText: '【赠送】' }).first().waitFor()
  await shot(slip, 'gift-08-slip', true)
  step('the slip prints 【赠送】')
  await owner.goto(BASE + '/kitchen')
  await owner.locator('[data-testid=ks-ticket] .ks-line', { hasText: '卤肉饭' }).first().waitFor()
  await shot(owner, 'gift-09-kitchen')

  // ---- an order placed by staff ----
  await owner.goto(BASE + '/merchant/order/delivery')
  await owner.waitForSelector(tid('mo-pick'))
  await owner.click(tid('mo-pickup'))
  await owner.fill(tid('mo-pick'), 'b1')
  await owner.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
  await owner.locator(tid('mo-pick')).press('Enter')
  await owner.locator(tid('mo-gift'), { hasText: '瓶装水' }).waitFor({ timeout: 8000 })
  await shot(owner, 'gift-10-staff-order')
  step('an order placed by staff shows the gift before it is placed')
} finally {
  // tidy up, so that the other browser tests see the store as it was
  await owner.goto(BASE + '/merchant/item-promos')
  owner.on('dialog', d => d.accept())
  const r = owner.locator('tbody tr', { hasText: name })
  await r.locator('button.op.bad').click()
  await r.locator('.tag.bad').waitFor()
  step('the gift is ended')
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('gifts: all passed')

})().catch(e => { console.error(e); process.exit(1) })
