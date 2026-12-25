// 常用备注 for customers (docs/NOTE_MEMORY_DESIGN.md, batch 2): what a
// signed-in customer wrote when ordering comes back under 我常写的. Not signed
// in, nothing is offered. The first order: 卤肉饭's note 少放辣，分开打包
// written in the cart, 盐酥鸡's 炸脆一点 in its sheet and the order note
// 放门口，不用敲门. Next time the cart offers 卤肉饭's two first, two taps make
// the note again; 盐酥鸡's sheet offers its own first; checkout offers the
// order's phrases and a tap writes one. 管理 lists them and ✕ takes one out; turning
// 记住我写的备注 off clears them all and the row goes; 我的 → 隐私设置 shows it
// off and turns it on again. On a phone.
//
// Usage: BASE_URL=http://localhost:8080 node e2e/notememory_customer.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN', deviceScaleFactor: 2, hasTouch: true, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => { errors.push(`dialog: ${d.message()}`); d.dismiss() })
const step = (s) => console.log('✓ ' + s)
const shot = (name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const texts = (loc) => loc.evaluateAll(els => els.map(e => e.textContent.replace('✓', '').trim()))
const mine = (scope) => page.locator(`${scope} ${tid('note-memory')} ${tid('nm-mine')}`)

async function openSheet(name) {
  await page.click(`.item:has-text("${name}") ${tid('choose')}`)
  await page.waitForSelector(tid('choice-sheet'))
  // 盐酥鸡 must have its 辣度
  const spice = page.locator(tid('sheet-group'), { hasText: '辣度' })
  if (await spice.count()) await spice.locator(tid('sheet-opt')).first().click()
}
async function closeCart() {
  await page.click('.cartmask', { position: { x: 195, y: 20 } })
  await page.waitForSelector(tid('cart-sheet'), { state: 'detached' })
}
async function order(note) {
  if (!new URL(page.url()).pathname.endsWith('/checkout')) await page.click(tid('go-checkout-bar'))
  await customerLogin(page, null, { pickup: true })
  if (!(await page.inputValue('input[autocomplete=name]'))) await page.fill('input[autocomplete=name]', '陈小姐')
  if (note !== null) await page.fill(tid('co-note-in'), note)
  await page.click('.bottombar .btn.primary')
  await page.waitForURL('**/o/**')
}

// ---------- not signed in: nothing offered; the first order ----------
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
// 卤肉饭 has nothing to choose: straight into the cart, its note written there
await page.click('.item:has-text("卤肉饭") .stepper button.fill')
await page.click(tid('open-cart'))
await page.waitForSelector(tid('cart-sheet'))
const rice = `${tid('cart-sheet')} .cline[data-line="卤肉饭"]`
await page.click(`${rice} ${tid('cart-note')}`)
await page.waitForSelector(tid('cart-note-edit'))
expect(await page.locator(`${tid('cart-note-edit')} ${tid('note-memory')}`).count() === 0, 'a customer not signed in is offered 我常写的 in the cart')
await page.fill(tid('cart-note-in'), '少放辣，分开打包')
await page.click(tid('cart-note-save'))
await closeCart()
await openSheet('盐酥鸡')
expect(await page.locator(`${tid('choice-sheet')} ${tid('note-memory')}`).count() === 0, 'a customer not signed in is offered 我常写的')
await page.fill(tid('sheet-note'), '炸脆一点')
await page.click(tid('sheet-add'))
await order('放门口，不用敲门')
step('not signed in nothing is offered; the first order: 卤肉饭 少放辣，分开打包 in the cart, 盐酥鸡 炸脆一点, 放门口，不用敲门')

// ---------- next time: the cart, the sheet and checkout offer them ----------
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
await page.click('.item:has-text("卤肉饭") .stepper button.fill')
await page.click(tid('open-cart'))
await page.click(`${rice} ${tid('cart-note')}`)
const edit = tid('cart-note-edit')
await mine(edit).first().waitFor()
const inCart = await texts(mine(edit))
expect(inCart.slice(0, 2).sort().join('|') === '分开打包|少放辣' && inCart[2] === '炸脆一点', '卤肉饭 in the cart offers ' + inCart.join('|'))
expect(await page.locator(`${edit} ${tid('note-memory')} .k`).innerText() === '我常写的', 'the row is 我常写的')
await mine(edit).filter({ hasText: '少放辣' }).click()
await mine(edit).filter({ hasText: '分开打包' }).click()
expect(await page.inputValue(tid('cart-note-in')) === '少放辣，分开打包', 'two taps make ' + await page.inputValue(tid('cart-note-in')))
await shot('nmc-01-cart')
await page.click(tid('cart-note-save'))
await page.locator(`${rice} ${tid('cart-memo')}`).filter({ hasText: '少放辣，分开打包' }).waitFor()
await closeCart()
step('卤肉饭 in the cart offers 少放辣 and 分开打包 first, then 炸脆一点; two taps write 少放辣，分开打包')

await openSheet('盐酥鸡')
const sheet = tid('choice-sheet')
await mine(sheet).first().waitFor()
const offered = await texts(mine(sheet))
expect(offered[0] === '炸脆一点' && offered.includes('少放辣') && offered.includes('分开打包'), '盐酥鸡 offers ' + offered.join('|'))
await mine(sheet).filter({ hasText: '炸脆一点' }).click()
expect(await page.inputValue(tid('sheet-note')) === '炸脆一点', 'a tap writes ' + await page.inputValue(tid('sheet-note')))
expect(await page.locator(`${sheet} ${tid('nm-mine')}.on`).count() === 1, 'the tap lit')
await shot('nmc-02-sheet')
const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
expect(over <= 1, `the sheet scrolls sideways by ${over}px`)
await page.click(tid('sheet-add'))
step('盐酥鸡\'s sheet offers its own 炸脆一点 first; a tap writes it')

await page.click(tid('go-checkout-bar'))
await page.waitForURL(u => u.pathname.endsWith('/checkout'))
await page.waitForSelector('.co[data-ready]')
const co = '.co-note'
await mine(co).first().waitFor()
const orderOffered = await texts(mine(co))
expect(orderOffered.includes('放门口') && orderOffered.includes('不用敲门') && orderOffered.length === 2, 'checkout offers ' + orderOffered.join('|'))
// the last order's note stays in the box: emptied first
await page.fill(tid('co-note-in'), '')
await mine(co).filter({ hasText: '放门口' }).click()
expect(await page.inputValue(tid('co-note-in')) === '放门口', 'a tap writes ' + await page.inputValue(tid('co-note-in')))
await page.locator(co).scrollIntoViewIfNeeded()
await shot('nmc-03-checkout')
await order(null)
step('checkout offers 放门口 and 不用敲门; a tap writes 放门口; ordered again')

// ---------- 管理: ✕ one, turn it off ----------
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
await openSheet('盐酥鸡')
await mine(sheet).first().waitFor()
await page.click(`${sheet} ${tid('nm-manage')}`)
const box = tid('nm-sheet')
await page.waitForSelector(box)
const rows = await texts(page.locator(`${box} ${tid('nm-row')} .t`))
expect(['少放辣', '分开打包', '放门口', '不用敲门'].every(s => rows.includes(s)), '管理 lists ' + rows.join('|'))
expect(/写过 2 次/.test(await page.locator(`${box} ${tid('nm-row')}`, { hasText: '少放辣' }).innerText()), '少放辣 written twice')
expect(await page.locator(`${box} ${tid('nm-keep')}[aria-checked=true]`).count() === 1, '记住我写的备注 starts on')
await shot('nmc-04-manage')
// the answer to ✕ is slow, and 记住我写的备注 is turned off before it is
// there: it still had the other three, and coming last it brought them back
const slow = async r => {
  if (r.request().method() !== 'DELETE') return r.fallback()
  const answer = await r.fetch()
  await new Promise(done => setTimeout(done, 1200))
  await r.fulfill({ response: answer })
}
await page.route('**/api/v1/customer/note-memory', slow)
const dropped = page.waitForResponse(r => r.request().method() === 'DELETE' && r.url().endsWith('/customer/note-memory'))
await page.locator(`${box} ${tid('nm-row')}`, { hasText: '分开打包' }).locator(tid('nm-del')).click()
await page.locator(`${box} ${tid('nm-row')}`, { hasText: '分开打包' }).waitFor({ state: 'detached' })
expect(!(await texts(mine(sheet))).includes('分开打包'), '分开打包 still offered after ✕')
await page.click(`${box} ${tid('nm-keep')}`)
await page.locator(`${box} ${tid('nm-empty')}`).filter({ hasText: '已关闭' }).waitFor()
expect(await page.locator(`${box} ${tid('nm-row')}`).count() === 0, 'turned off, rows left')
await dropped
await page.unroute('**/api/v1/customer/note-memory', slow)
await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))))
expect(await page.locator(`${box} ${tid('nm-row')}`).count() === 0, 'turned off, the answer to ✕ brought the others back')
await shot('nmc-05-off')
await page.click(`${box} ${tid('nm-close')}`)
expect(await page.locator(`${sheet} ${tid('note-memory')}`).count() === 0, 'turned off, the sheet still offers phrases')
step('管理 lists the four, ✕ takes 分开打包 out; 记住我写的备注 off clears them and the row goes')

// ---------- 隐私设置 ----------
await page.goto(BASE + '/me/privacy')
const sw = page.locator(tid('privacy-notes'))
await sw.waitFor()
expect(!(await sw.isChecked()), '隐私设置 shows it on')
await sw.click()
await page.waitForSelector(tid('privacy-saved'))
await page.reload()
await page.locator(tid('privacy-notes')).waitFor()
expect(await page.locator(tid('privacy-notes')).isChecked(), 'turned on again, it did not stay')
await page.locator(tid('privacy-notes')).scrollIntoViewIfNeeded()
await shot('nmc-06-privacy')
step('我的 → 隐私设置 shows 记住我写的备注 off and turns it on again')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('notememory_customer: all good')
})().catch(e => { console.error(e); process.exit(1) })
