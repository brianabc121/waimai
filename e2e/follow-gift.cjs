// 关注礼 in a real browser (docs/FOLLOW_DESIGN.md §23.7, GS77, GS79): the
// owner sets it on the card 关注礼 of 店铺动态 → 粉丝: ₱25 off with no minimum,
// 7 days, two more today. Somebody not signed in sees it first in the store
// page's row of coupons, and 关注领取 asks them to sign in. Ann taps it: she
// follows the store, is told where the coupon is, and has it under 我的优惠;
// letting go and following again gives her nothing more, and the ticket is
// not shown to her again. Bob follows by the page's own star and is told of
// his coupon. That was the day's two: Cat is shown no gift and gets none. The
// card counts them; at the checkout Ann's coupon is chosen by itself, ₱25
// off. Turned off, the card says so and the row has no gift.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-gift.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing five people would use one
// person's share up (the server takes the address a proxy on this machine names)
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// customers' writes are limited by address (60 a minute), and the scripts
// run before this one may have used them up: such a refusal is waited out
const api = async (page, method, path, data, headers = {}) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function customer(viewport) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  return p
}
// the store's page, once its row of coupons has been read
async function storePage(p) {
  const read = p.waitForResponse(r => /\/stores\/makati\/coupons$/.test(new URL(r.url()).pathname) && r.request().method() === 'GET')
  await p.goto(BASE + '/mall/s/makati')
  await read
  await p.locator(tid('favorite')).waitFor()
}
const coupons = async (p) => (await api(p, 'GET', '/customer/coupons')).coupons.filter(c => c.source === 'follow')

const phoneSize = { width: 390, height: 844 }
const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const giftOf = () => api(owner, 'GET', `/merchant/branches/${bid}/follow-gift`)
const off = async () => {
  const g = await giftOf()
  if (g.on) await api(owner, 'PUT', `/merchant/branches/${bid}/follow-gift`, { ...g, on: false })
}
// a run that stopped half way may have left the gift on
await off()
const before = await giftOf()

try {
  // ---- the owner sets it: ₱25 off, 7 days, two more today ----
  const day = before.today + 2
  await owner.goto(BASE + '/merchant/posts?tab=fans')
  await owner.waitForSelector(`${tid('fans-gift')}[data-on=false]`)
  expect((await text(owner, tid('fans-gift-state'))) === '没开', 'the card says the gift is off')
  await owner.click(tid('fans-gift-edit'))
  await owner.waitForSelector(tid('fans-gift-form'))
  await owner.selectOption(tid('fans-gift-kind'), 'store_free')
  await owner.fill(tid('fans-gift-value'), '25')
  await owner.fill(tid('fans-gift-days'), '7')
  await owner.fill(tid('fans-gift-day'), String(day))
  await owner.fill(tid('fans-gift-total'), '')
  expect((await text(owner, tid('fans-gift-preview'))).includes('无门槛减₱25'), `the form shows the coupon as customers read it: ${await text(owner, tid('fans-gift-preview'))}`)
  await shot(owner, 'follow-gift-01-form')
  await owner.click(tid('fans-gift-save'))
  await owner.waitForSelector(`${tid('fans-gift')}[data-on=true]`)
  await owner.waitForSelector(tid('fans-gift-note'))
  const line = await text(owner, tid('fans-gift-line')), limits = await text(owner, tid('fans-gift-limits'))
  expect(line.includes('无门槛减₱25') && line.includes('7 天'), `the card's line: ${line}`)
  expect(limits.includes(`每天最多送 ${day} 张，今天已送 ${before.today} 张`) && limits.includes('总数不限'), `the card's limits: ${limits}`)
  await shot(owner, 'follow-gift-02-card-on')
  const set = await giftOf()
  expect(set.on && set.kind === 'store_free' && set.value === 2500 && set.valid_days === 7 && set.day === day && set.total == null, `saved: ${JSON.stringify(set)}`)
  step(`the owner set the gift on 粉丝: ₱25 off with no minimum, 7 days, ${day} a day`)

  // ---- not signed in: the first ticket of the row, and its button asks to sign in ----
  const eve = await open(phoneSize)
  await storePage(eve)
  await eve.waitForSelector(tid('follow-gift'))
  const ticket = await text(eve, tid('follow-gift'))
  expect(ticket.includes('关注礼') && ticket.includes('25') && ticket.includes('关注领取'), `the ticket: ${ticket}`)
  expect(await eve.locator(`${tid('store-coupons')} .scp-c`).first().getAttribute('data-testid') === 'follow-gift', 'the gift is the first ticket of the row')
  await shot(eve, 'follow-gift-03-strip')
  await eve.click(tid('follow-gift-btn'))
  await eve.waitForURL(u => u.pathname === '/account/login')
  step('not signed in: the gift is the first ticket on the store’s page, and 关注领取 asks to sign in')

  // ---- Ann follows by the ticket ----
  const ann = await customer(phoneSize)
  await storePage(ann)
  await ann.locator(`${tid('favorite')}[aria-pressed=false]`).waitFor()
  await ann.click(tid('follow-gift-btn'))
  await ann.locator(`${tid('favorite')}[aria-pressed=true]`).waitFor()
  await ann.waitForSelector(tid('claim-note'))
  expect((await text(ann, tid('claim-note'))).includes('关注礼已放进“我的优惠”'), `told where the coupon is: ${await text(ann, tid('claim-note'))}`)
  await ann.waitForFunction(() => !document.querySelector('[data-testid=follow-gift]'))
  await shot(ann, 'follow-gift-04-claimed')
  let hers = await coupons(ann)
  expect(hers.length === 1 && hers[0].value === 2500 && hers[0].status === 'available', `Ann has the one coupon: ${JSON.stringify(hers)}`)
  await ann.goto(BASE + '/me/coupons')
  await ann.waitForSelector(tid('my-coupon'))
  expect((await text(ann, tid('my-coupon'))).includes('关注礼'), `我的优惠 lists it by name: ${await text(ann, tid('my-coupon'))}`)
  await shot(ann, 'follow-gift-05-my-coupons')
  step('Ann tapped 关注领取: she follows the store, is told where the coupon is, and 我的优惠 lists 关注礼')

  // ---- letting go and following again: nothing more ----
  await storePage(ann)
  await ann.locator(`${tid('favorite')}[aria-pressed=true]`).click()
  await ann.locator(`${tid('favorite')}[aria-pressed=false]`).waitFor()
  await storePage(ann)
  expect(await ann.locator(tid('follow-gift')).count() === 0, 'who had the gift is not shown it again')
  await ann.locator(`${tid('favorite')}[aria-pressed=false]`).click()
  await ann.locator(`${tid('favorite')}[aria-pressed=true]`).waitFor()
  hers = await coupons(ann)
  expect(hers.length === 1, `following again gave nothing more: ${hers.length}`)
  step('Ann let go and followed again: no ticket for her, and still the one coupon')

  // ---- Bob follows by the page's own star ----
  const bob = await customer(phoneSize)
  await storePage(bob)
  await bob.waitForSelector(tid('follow-gift'))
  await bob.locator(`${tid('favorite')}[aria-pressed=false]`).click()
  await bob.waitForSelector('.toast:has-text("店铺送你一张券")')
  expect((await text(bob, '.toast')).includes('无门槛减₱25'), `the star told Bob of his coupon: ${await text(bob, '.toast')}`)
  await shot(bob, 'follow-gift-06-star')
  await bob.waitForFunction(() => !document.querySelector('[data-testid=follow-gift]'))
  expect((await coupons(bob)).length === 1, 'Bob has his coupon')
  step('Bob followed by the star: told of his coupon, and the ticket is gone from his row')

  // ---- the day's two are given: Cat is shown none and gets none ----
  const cat = await customer(phoneSize)
  await storePage(cat)
  expect(await cat.locator(tid('follow-gift')).count() === 0, 'the day’s gifts are gone: no ticket')
  await cat.locator(`${tid('favorite')}[aria-pressed=false]`).click()
  await cat.locator(`${tid('favorite')}[aria-pressed=true]`).waitFor()
  expect((await coupons(cat)).length === 0, 'Cat got no coupon')
  step('the day’s two were given: Cat sees no ticket, follows, and gets none')

  // ---- the card counts them ----
  await owner.reload()
  await owner.waitForSelector(`${tid('fans-gift')}[data-on=true]`)
  const counted = await text(owner, tid('fans-gift-limits')), stats = await text(owner, tid('fans-gift-stats'))
  expect(counted.includes(`今天已送 ${day} 张`), `the card's day: ${counted}`)
  expect(stats.includes(`已送 ${before.given + 2} 张`) && stats.includes(`已用 ${before.used} 张`), `the card's numbers: ${stats}`)
  await shot(owner, 'follow-gift-07-card-counted')
  step(`the card: ${counted}; ${stats}`)

  // ---- at the checkout Ann's coupon is chosen by itself ----
  await ann.goto(BASE + '/s/makati')
  await ann.waitForSelector('.item')
  await ann.click('.item:has-text("卤肉饭") .stepper button.fill')
  await ann.click('.cartbar .btn.primary')
  await customerLogin(ann, null, { pickup: true })
  await ann.waitForSelector(tid('coupon-line'))
  expect((await text(ann, tid('coupon-row'))).includes('已选 1 张'), `one coupon chosen: ${await text(ann, tid('coupon-row'))}`)
  expect((await text(ann, tid('coupon-line'))).includes('−₱25'), `the coupon's line: ${await text(ann, tid('coupon-line'))}`)
  await shot(ann, 'follow-gift-08-checkout')
  step('at the checkout Ann’s 关注礼 is chosen by itself: −₱25')

  // ---- turned off ----
  await owner.click(tid('fans-gift-off'))
  await owner.waitForSelector(`${tid('fans-gift')}[data-on=false]`)
  expect((await text(owner, tid('fans-gift-note'))).includes('已经送出的券到期前照样能用'), `turned off: ${await text(owner, tid('fans-gift-note'))}`)
  expect((await text(owner, tid('fans-gift-stats'))).includes(`已送 ${before.given + 2} 张`), 'what was given stays counted')
  await shot(owner, 'follow-gift-09-card-off')
  await storePage(eve)
  expect(await eve.locator(tid('follow-gift')).count() === 0, 'off: the row has no gift')
  expect((await coupons(ann)).length === 1 && (await coupons(ann))[0].status === 'available', 'Ann’s coupon stays hers')
  step('turned off: the card says so, the store’s row has no gift, and coupons given stay usable')
} finally {
  // other scripts' customers follow this store too: leave no gift behind
  await off().catch(() => {})
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('follow gift: all good')

})().catch(e => { console.error(e); process.exit(1) })
