// Store page templates in a real browser (docs/STORE_THEME_DESIGN.md §7):
// the owner's "in use" cards, the editor beside a live preview of the real
// page, a draft that guests don't see, the check before publishing (a main
// colour too light is stopped and the nearest colour that works is offered),
// publishing one channel only, the history and going back, the phone preview
// link, the market and a template's page, and ordering the same under the new
// layout.
// Usage: BASE_URL=http://localhost:8080 node e2e/templates.cjs   (needs seed data)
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
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const layoutOf = async (page) => { await page.waitForSelector('.menu'); return page.locator('.menu').getAttribute('data-layout') }
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: expected ${want}, got ${got}`) }
const look = (page, ch) => page.evaluate(c => fetch(`/api/v1/stores/makati?channel=${c}`).then(r => r.json()).then(s => s.theme), ch)

const owner = await open({ width: 1366, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
await owner.goto(BASE + '/merchant/templates')
await owner.waitForSelector('[data-card="0-ipad"]')
await shot(owner, 'tm0-in-use')
step('"in use" has a card for each way in')

// the editor shows the real page beside, changed as the owner changes it
const frame = owner.frameLocator('[data-test=frame]')
const editor = async (ch) => {
  await owner.goto(BASE + '/merchant/templates')
  await owner.click(`[data-card="0-${ch}"] [data-test=edit]`)
  await frame.locator('[data-test=preview-badge]').waitFor()
  await owner.waitForTimeout(300)
}
const saved = () => owner.waitForFunction(() => /自动保存/.test(document.querySelector('[data-test=draft-status]')?.textContent ?? ''))
await editor('delivery')
// the classic delivery page keeps the marketplace's own colours: only its settings are offered
await owner.waitForSelector('[data-test=no-tokens]')
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
const before = await layoutOf(cust)
const target = before === 'grid' ? 'list' : 'grid'
await owner.click(`[data-setting=layout] [data-option=${target}]`)
await owner.waitForFunction(t => document.querySelector('[data-test=frame]').contentDocument?.querySelector('.menu')?.getAttribute('data-layout') === t, target)
await saved()
await shot(owner, 'tm1-editor')
await cust.reload()
expect(await layoutOf(cust), before, 'storefront while a draft is kept')
step(`the preview changed to ${target} at once; the draft is kept and guests see nothing new`)

// undo and redo
await owner.click('[data-test=undo]')
await owner.waitForFunction(t => document.querySelector('[data-test=frame]').contentDocument?.querySelector('.menu')?.getAttribute('data-layout') === t, before)
await owner.click('[data-test=redo]')
await owner.waitForFunction(t => document.querySelector('[data-test=frame]').contentDocument?.querySelector('.menu')?.getAttribute('data-layout') === t, target)
await saved()
step('undo and redo move the preview back and forth')

// publish: delivery changes, the dine-in channels do not
const tablesBefore = JSON.stringify([await look(cust, 'qr'), await look(cust, 'ipad')])
await owner.click('[data-test=publish]')
await owner.waitForSelector('[data-test=chk-publish]:not([disabled])')
await owner.click('[data-test=chk-publish]')
await owner.waitForSelector('[data-test=tpl-notice]')
await cust.reload()
expect(await layoutOf(cust), target, 'storefront after publishing')
expect(JSON.stringify([await look(cust, 'qr'), await look(cust, 'ipad')]), tablesBefore, 'dine-in looks after publishing delivery')
await shot(cust, 'tm2-storefront-new-layout')
step('publishing delivery changed the storefront and left the table channels alone')

// the table's QR menu: a scheme, then a main colour too light to read
await editor('qr')
await owner.click('[data-preset=violet]')
await saved()
await owner.click('[data-test=publish]')
await owner.click('[data-test=chk-publish]:not([disabled])')
await owner.waitForSelector('[data-test=tpl-notice]')
expect((await look(cust, 'qr')).preset, 'violet', 'qr scheme after publishing')
await owner.click('[data-preset=teal]')
await owner.fill('[data-token=brand] .hex', '#ffd43b')
await owner.press('[data-token=brand] .hex', 'Enter')
await owner.waitForSelector('[data-test=colour-finding]')
await owner.click('[data-test=publish]')
await owner.waitForSelector('[data-test=chk-bad]')
if (!(await owner.locator('[data-test=chk-publish]').isDisabled())) throw new Error('publish should be stopped by colours too light')
await shot(owner, 'tm3-check-stops')
await owner.click('[data-test=chk-use] >> nth=0')
await owner.waitForSelector('[data-test=chk-publish]:not([disabled])')
await owner.click('[data-test=chk-publish]')
await owner.waitForSelector('[data-test=tpl-notice]')
const qr = await look(cust, 'qr')
expect(qr.preset, 'teal', 'qr scheme after the second publish')
if (!/^#[0-9a-f]{6}$/.test(qr.tokens.brand) || qr.tokens.brand === '#ffd43b') throw new Error('the nearest colour should be published, got ' + qr.tokens.brand)
step(`a main colour too light was stopped; the nearest that works (${qr.tokens.brand}) was published`)

// the phone preview link: anyone with it sees the draft
const qrLayout = qr.settings.layout
const other = qrLayout === 'list' ? 'grid' : 'list'
await owner.click(`[data-setting=layout] [data-option=${other}]`)
await saved()
await owner.click('[data-test=qr]')
const link = await owner.inputValue('[data-test=qr-url]')
const phone = await open({ width: 390, height: 844 })
await phone.goto(link)
await phone.waitForSelector('[data-test=preview-badge]')
expect(await layoutOf(phone), other, 'the draft through the preview link')
expect((await look(phone, 'qr')).settings.layout, qrLayout, 'what guests see while the draft is kept')
await shot(phone, 'tm4-phone-preview')
step('the preview link shows the draft on a phone; guests still see the published look')
await owner.click('[data-test=qr-box] .btn.primary')
owner.once('dialog', d => d.accept())
await owner.click('[data-test=discard]')
await owner.waitForSelector('[data-test=discard]', { state: 'detached' })
step('the draft was discarded')

// the history: the last two, going back to the first
await owner.goto(BASE + '/merchant/templates')
await owner.click('[data-card="0-qr"] [data-test=history]')
await owner.waitForSelector('[data-test=history-list] [data-test=restore]')
await shot(owner, 'tm5-history')
owner.once('dialog', d => d.accept())
await owner.click('[data-test=history-list] [data-test=restore] >> nth=0')
await owner.waitForSelector('[data-test=tpl-notice]')
expect((await look(cust, 'qr')).preset, 'violet', 'qr scheme after going back')
step('going back to the one before published it again')

// the market: "change template" opens it on that way in; a template's page
// shows the store's own page with each colour scheme at once, and using it
// makes a draft in the editor that guests don't see
await owner.goto(BASE + '/merchant/templates')
await owner.click('[data-card="0-ipad"] [data-test=change]')
await owner.waitForSelector('[data-test=market] [data-theme=classic] [data-test=in-use]')
await owner.waitForSelector('[data-mchannel=ipad].on')
await owner.fill('[data-test=market-search]', 'zzz')
await owner.waitForSelector('[data-test=market-none]')
await owner.fill('[data-test=market-search]', '经典')
await owner.waitForSelector('[data-theme=classic]')
await shot(owner, 'tm6-market')
step('the market lists the templates for the tablet, searched by name')
await owner.click('[data-theme=classic]')
await owner.waitForURL(/templates\/market\/classic\?channel=ipad/)
await frame.locator('[data-test=preview-badge]').waitFor()
await owner.waitForSelector('[data-test=fit] [data-fit=items][data-state=ok]')
const brandIn = (want) => owner.waitForFunction(w => {
  const el = document.querySelector('[data-test=frame]').contentDocument?.querySelector('[style*="--hm-brand"]')
  return el?.style.getPropertyValue('--hm-brand').trim() === w
}, want)
await owner.click('[data-preset=teal]')
await brandIn('#0b7285')
await shot(owner, 'tm7-detail')
step('a template\'s page shows the store\'s own page and each colour scheme at once')
await owner.click('[data-test=use]')
await owner.waitForURL(/templates\/edit\/ipad/)
await owner.waitForSelector('[data-test=draft-status].warn')
await owner.waitForSelector('[data-preset=teal].on')
expect((await look(cust, 'ipad')).preset, 'violet', 'the tablet guests see after "use this template"')
step('"use this template" made a draft in the editor; guests still see the published look')

// the same menu and cart under the new layout
await cust.goto(BASE + '/s/makati')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("盐酥鸡") button')
await cust.click('.sheet label.opt:has-text("中辣")')
await cust.click('.sheet-foot .btn.primary')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust)
await cust.locator('text=盐酥鸡').first().waitFor()
step('cart and checkout work the same under the new layout')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('TEMPLATES E2E OK')
})().catch(e => { console.error(e); process.exit(1) })
