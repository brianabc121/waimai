// Option templates (docs/OPTION_TEMPLATE_DESIGN.md): the store writes a priced
// template (加小料: AC02 上海青 20, AC03 油麦菜 30, one choice may be taken
// twice) and a free one (冷热) on the items page's "选项模板" tab and applies
// them; the item note every item has is pinned on top and cannot be taken
// off. The customer picks 上海青 ×2 and the item note's tag, writes a note,
// and puts the same item in again with other notes: a different note is a
// line of its own, and making two notes the same joins the lines. Checkout,
// the order and the store's order show the extras and the notes on rows of
// their own. Staff add the extras by code and at a table; the template has
// its own Languages window; the platform opens the store's templates. The tab
// is one list; a template opens in a window over it, which a new one keeps
// open after saving and a changed one closes.
// The test templates are deleted at the end (and at the start, after a run
// that stopped half way).
// Usage: BASE_URL=http://localhost:8080 node e2e/optiontemplates.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const flat = async (loc) => (await loc.innerText()).replace(/\s+/g, ' ')
const expectText = async (loc, re, what) => { const s = await flat(loc); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '/login') {
  await page.goto(BASE + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body])

// The rice and the water open a sheet on the storefront while the templates
// are on them, which the tests after this one do not expect.
const MINE = ['E2E加料', 'E2E冷热', 'E2E重复']
const T = '/merchant/branches/1/option-templates'
async function dropTemplates(page) {
  for (const x of (await api(page, 'GET', T)).templates) if (MINE.includes(x.name)) await api(page, 'DELETE', `${T}/${x.id}`)
}

// a template opens in a window over the list; a new one stays open after it is saved
async function closeWindow(page) {
  if (!(await page.locator(tid('ot-close')).count())) return
  await page.click(tid('ot-close'))
  await page.waitForSelector(tid('ot-editor'), { state: 'detached' })
}

// write a template on the tab: rows are [code, name, price] or names
async function writeTemplate(page, purpose, name, title, rows) {
  await closeWindow(page)
  await page.click(tid('ot-new'))
  await page.waitForSelector(tid('ot-start'))
  await page.click(tid(`ot-start-${purpose}`))
  await page.fill(tid('ot-name'), name)
  await page.fill(tid('ot-title'), title)
  for (let i = 0; i < rows.length; i++) {
    if (i >= await page.locator(tid('ot-row')).count()) await page.click(tid('ot-add-row'))
    const row = page.locator(tid('ot-row')).nth(i)
    if (Array.isArray(rows[i])) {
      await row.locator(tid('ot-code')).fill(rows[i][0])
      await row.locator(tid('ot-row-name')).fill(rows[i][1])
      await row.locator(tid('ot-price')).fill(String(rows[i][2]))
    } else await row.locator(tid('ot-row-name')).fill(rows[i])
  }
  await page.click(tid('ot-save'))
}

// ---------- the owner on a PC ----------
const owner = await open({ width: 1366, height: 860 })
await login(owner, 'owner1')
await dropTemplates(owner)
await owner.goto(BASE + '/merchant/menu?tab=templates')
await owner.waitForSelector(tid('ot-list'))

// one list and nothing open; Esc closes the window a row opens, and nothing changed asks nothing
await owner.locator(tid('ot-item-note')).waitFor()
expect(!(await owner.locator(tid('ot-editor')).count()), 'no template is open to start with')
const tabs = await owner.locator(tid('menu-tabs')).evaluate(e => e.offsetWidth - e.clientWidth)
expect(tabs === 0, `the row of tabs has an upright scrollbar ${tabs}px wide`)
await owner.click(tid('ot-item-note'))
await owner.waitForSelector(tid('ot-editor'))
await owner.keyboard.press('Escape')
await owner.waitForSelector(tid('ot-editor'), { state: 'detached' })
await shot(owner, 'ot-00-list')
step('the tab is one list; a row opens its template in a window and Esc closes it')

// the item note: pinned on top, every item has it, it cannot go
await owner.click(tid('ot-item-note'))
await owner.waitForSelector(tid('ot-note-fixed'))
expect(!(await owner.locator(tid('ot-delete')).count()) && !(await owner.locator(tid('ot-apply')).count()), 'the item note cannot be deleted or applied')
expect((await owner.locator(tid('ot-row-name')).evaluateAll(els => els.map(e => e.value))).includes('分开装'), 'the item note\'s tags')
await shot(owner, 'ot-01-item-note')
step('the item note is pinned on top, on every item, and cannot be deleted')

// a priced template: started from "加东西", one choice may be taken twice
await writeTemplate(owner, 'addon', 'E2E加料', '加小料', [['ac02', '上海青', 20], ['AC03', '油麦菜', 30]])
await owner.waitForSelector(tid('ot-notice'))
await owner.locator(tid('ot-item-E2E加料')).waitFor()
expect(await owner.isChecked(tid('ot-qty')), 'a template started from 加东西 lets a choice be taken more than once')
const pv = owner.locator(tid('ot-pv-opt'))
await pv.nth(0).click(); await pv.nth(1).click()
await expectText(owner.locator(tid('ot-pv-sum')), /50/, 'the preview adds up the choices')
expect(await owner.locator(tid('ot-code')).first().inputValue() === 'AC02', 'the code typed in lower case is kept upper case')
await shot(owner, 'ot-02-priced')
step('wrote 加小料: AC02 上海青 20, AC03 油麦菜 30; the preview adds up 50')

// the same choice twice is refused
await writeTemplate(owner, 'flavor', 'E2E重复', '重复', ['常温', '常温'])
await expectText(owner.locator(tid('ot-error')), /常温/, 'a choice listed twice')
step('a choice listed twice is refused')

// apply the priced one to the rice
await closeWindow(owner)
await owner.click(tid('ot-item-E2E加料'))
await owner.click(tid('ot-apply'))
await owner.waitForSelector(tid('ot-apply-sheet'))
await owner.locator(`${tid('ot-dish-卤肉饭')} input`).check()
await shot(owner, 'ot-03-apply')
await owner.click(tid('ot-apply-save'))
await owner.waitForSelector(tid('ot-apply-sheet'), { state: 'detached' })
// the list of what uses it is read again after the sheet closes
await owner.waitForSelector(`${tid('ot-use')}:has-text("卤肉饭")`).catch(() => {})
await expectText(owner.locator(tid('ot-use')), /卤肉饭/, 'used by')
step('applied 加小料 to 卤肉饭')

// a change saved closes the window, and the list says it and shows it
await owner.locator(tid('ot-price')).first().fill('21')
expect(await owner.locator(tid('ot-apply')).isDisabled(), 'the items are chosen once the change is saved')
await owner.click(tid('ot-save'))
await owner.waitForSelector(tid('ot-editor'), { state: 'detached' })
await owner.waitForSelector(`${tid('ot-list')} ${tid('ot-notice')}`)
await expectText(owner.locator(tid('ot-item-E2E加料')), /上海青 \+₱21.*油麦菜 \+₱30.*1 件商品在用/, 'the row after the change')
await owner.click(tid('ot-item-E2E加料'))
await owner.locator(tid('ot-price')).first().fill('20')
await owner.click(tid('ot-save'))
await owner.waitForSelector(tid('ot-editor'), { state: 'detached' })
await expectText(owner.locator(tid('ot-item-E2E加料')), /上海青 \+₱20/, 'the price put back')
step('saving a change closes the window; the row shows the new price and the items using it')

// a free template, applied from the item form of the water
await writeTemplate(owner, 'flavor', 'E2E冷热', '冷热', ['常温', '冰的'])
await owner.waitForSelector(tid('ot-notice'))
expect(!(await owner.locator(tid('ot-price')).count()), 'a free template has no prices')
await closeWindow(owner)
await owner.click(tid('tab-items'))
await owner.locator('tr', { has: owner.locator('b', { hasText: /^瓶装水$/ }) }).locator('button', { hasText: '编辑' }).click()
await owner.click(tid('item-tab-options'))
await owner.waitForSelector(tid('item-templates'))
await owner.locator(tid('item-tpl-note')).waitFor()
await owner.click(tid('item-tpl-add'))
const coldHot = (await api(owner, 'GET', T)).templates.find(x => x.name === 'E2E冷热')
await owner.selectOption(tid('item-tpl-pick'), String(coldHot.id))
await owner.locator(tid('item-tpl-E2E冷热')).waitFor()
await owner.locator(tid('item-templates')).scrollIntoViewIfNeeded()
await shot(owner, 'ot-04-item-form')
await owner.click('.sheet-foot button.primary')
await owner.waitForSelector(tid('item-templates'), { state: 'detached' })
await expectText(owner.locator(`tr:has-text("瓶装水") ${tid('item-templates-tag')}`), /E2E冷热/, 'water tag')
await expectText(owner.locator(`tr:has-text("卤肉饭") ${tid('item-templates-tag')}`), /E2E加料/, 'rice tag')
step('the item form adds a template under the pinned item note; the list shows which items use templates')

const menu = await api(owner, 'GET', '/merchant/branches/1/menu')
const items = menu.categories.flatMap(c => c.items)
const rice = items.find(x => x.name === '卤肉饭')
const tg = rice.groups.filter(g => g.template_id)
expect(tg.length === 1 && tg[0].qty && tg[0].options.map(o => o.code + o.name).join() === 'AC02上海青,AC03油麦菜', 'the rice\'s template group: ' + JSON.stringify(rice.groups))

// ---------- the template on a phone ----------
const phone = await open({ width: 390, height: 844 })
await login(phone, 'owner1')
await phone.goto(BASE + '/merchant/menu?tab=templates')
await phone.click(tid('ot-item-E2E加料'))
await phone.waitForSelector(tid('ot-editor'))
await shot(phone, 'ot-05-phone')
const over = await phone.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
expect(over <= 1, `the phone page scrolls sideways by ${over}px`)
step('the templates tab fits a phone')

// ---------- the customer ----------
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
const openSheet = async (name) => {
  await cust.click(`.item:has-text("${name}") ${tid('choose')}`)
  await cust.waitForSelector(tid('choice-sheet'))
}
// the rice: 上海青 ×2 and 油麦菜, the item note's tag and words
await openSheet('卤肉饭')
const blocks = cust.locator(`${tid('choice-sheet')} .cs-block`)
expect(await blocks.last().getAttribute('data-testid') === 'sheet-item-note', 'the item note is the last block')
const opt = (name) => cust.locator(tid('sheet-opt'), { hasText: name })
await opt('上海青').locator(tid('opt-more')).click()
await opt('上海青').locator(tid('opt-more')).click()
await opt('油麦菜').locator(tid('opt-more')).click()
await expectText(opt('上海青').locator(tid('opt-qty')), /^2$/, '上海青 ×2')
await cust.locator(`${tid('sheet-item-note')} ${tid('note-tag')}`, { hasText: /^分开装$/ }).click()
await cust.fill(tid('sheet-note'), '少饭')
// 159 + 20 × 2 + 30
await expectText(cust.locator(tid('sheet-add')), /229/, 'the sheet\'s price')
await shot(cust, 'ot-06-sheet')
await cust.click(tid('sheet-add'))
// the rice twice more with nothing extra, and two different notes
for (const note of ['不要辣', '多饭']) {
  await openSheet('卤肉饭')
  await cust.fill(tid('sheet-note'), note)
  await cust.click(tid('sheet-add'))
}
// the water: the free template
await openSheet('瓶装水')
await cust.locator(`${tid('sheet-notes')} ${tid('note-tag')}`, { hasText: /^冰的$/ }).click()
await expectText(cust.locator(tid('sheet-add')), /30/, 'the water\'s price')
await cust.click(tid('sheet-add'))
step('the customer picks 上海青 ×2 + 油麦菜 (229) and a tag of the item note, and the water\'s 冰的')

await cust.click(tid('open-cart'))
await cust.waitForSelector(tid('cart-sheet'))
const riceLines = cust.locator(`${tid('cart-sheet')} .cline[data-line="卤肉饭"]`)
expect(await riceLines.count() === 3, 'three rice lines: ' + await riceLines.count())
await expectText(cust.locator(`${tid('cart-sheet')} ${tid('cart-toppings')}`).first(), /加小料.*上海青 ×2.*40.*油麦菜.*30/, 'the extras in the cart')
await expectText(cust.locator(`${tid('cart-sheet')} .cline:has-text("少饭") ${tid('cart-memo')}`), /分开装、少饭/, 'the item note\'s row')
await shot(cust, 'ot-07-cart')
// the third line's note made the same as the second's: one line of two
const third = cust.locator(`${tid('cart-sheet')} .cline:has-text("多饭")`)
await third.locator(tid('cart-note')).click()
await cust.fill(tid('cart-note-in'), '不要辣')
await cust.click(tid('cart-note-save'))
await cust.waitForFunction(() => document.querySelectorAll('[data-testid="cart-sheet"] .cline[data-line="卤肉饭"]').length === 2)
await expectText(cust.locator(`${tid('cart-sheet')} .cline:has-text("不要辣") .stepper`), /2/, 'the joined line')
await shot(cust, 'ot-08-cart-joined')
step('a different note is a line of its own; the same note again joins the lines')

await cust.click(tid('go-checkout-bar'))
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '陈小姐')
await cust.locator(`${tid('co-toppings')}:has-text("上海青 ×2")`).waitFor()
await cust.locator(`${tid('co-memo')}:has-text("分开装、少饭")`).waitFor()
await cust.locator(`${tid('co-memo')}:has-text("不要辣")`).waitFor()
await cust.locator(`${tid('co-notes')}:has-text("冰的")`).waitFor()
await shot(cust, 'ot-09-checkout')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.locator(`${tid('od-toppings')}:has-text("上海青")`).waitFor()
await cust.locator(`${tid('od-memo')}:has-text("少饭")`).waitFor()
await cust.locator(`${tid('od-notes')}:has-text("冰的")`).waitFor()
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
await shot(cust, 'ot-10-order')
step(`checkout and the order show the extras, the tags and the notes on rows of their own (${orderNo})`)

// ---------- the store sees them on the order ----------
await owner.goto(BASE + '/merchant/orders')
await owner.click(`.ord:has-text("${orderNo}")`)
const notes = owner.locator(`.detail ${tid('line-notes')}`)
await notes.first().waitFor()
const all = (await notes.allInnerTexts()).join(' / ')
expect(/少饭/.test(all) && /分开装/.test(all) && /冰的/.test(all) && /不要辣/.test(all), 'the store\'s order lines: ' + all)
await shot(owner, 'ot-11-store-order')
step('the store sees the tags and the notes on the order')

// ---------- staff take an order: extras by code ----------
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'cashier1')
await desk.goto(BASE + '/merchant/order/delivery')
await desk.waitForSelector(tid('manual-order'))
await desk.fill(tid('mo-pick'), 'b1')
await desk.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
await desk.press(tid('mo-pick'), 'Enter')
await desk.waitForSelector(`${tid('mo-line')}:has-text("卤肉饭")`)
await desk.click(`${tid('mo-line')}:has-text("卤肉饭") ${tid('mo-line-toggle')}`)
const staffToppings = desk.locator(tid('mo-option-group')).filter({ hasText: '加小料' })
await staffToppings.locator(tid('mo-expand-options')).click()
const staffToppingSearch = staffToppings.locator(tid('mo-addon-q'))
for (const code of ['ac02', 'AC02', 'AC03']) { await staffToppingSearch.fill(code); await staffToppingSearch.press('Enter') }
await desk.locator(`${tid('mo-addon')}:has-text("上海青")`).waitFor()
await desk.locator(`${tid('mo-addon')}:has-text("油麦菜")`).waitFor()
await expectText(desk.locator(`${tid('mo-addon')}:has-text("上海青")`), /2/, 'two portions of 上海青')
await expectText(desk.locator(`${tid('mo-line')}:has-text("卤肉饭")`), /229/, 'the rice with its extras')
const staffToppingSummaries = desk.locator(`${tid('mo-line')}:has-text("卤肉饭") ${tid('mo-line-addon-summary')}`)
await expectText(staffToppingSummaries.filter({ hasText: '上海青' }).locator('.line-code'), /^AC02$/, 'the 上海青 summary shows its code')
await expectText(staffToppingSummaries.filter({ hasText: '油麦菜' }).locator('.line-code'), /^AC03$/, 'the 油麦菜 summary shows its own code')
await shot(desk, 'ot-12-staff-order')
step('typing AC02 twice and AC03 under the rice: 上海青 ×2 and 油麦菜, the line is 229')

// ---------- at a table ----------
await desk.goto(BASE + '/merchant/order/dine')
await desk.waitForSelector(tid('dine-desk'))
const free = (await api(desk, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[free.length - 1].name
await desk.click(tid(`dd-table-${table}`))
await desk.click(tid('dd-guests-2'))
await desk.click(tid('dd-open-order'))
await desk.waitForSelector(tid('dd-round'))
await desk.locator(`[data-testid^="dd-cat-"]:has-text("主食")`).click()
await desk.click(tid(`dd-dish-${rice.id}`))
await desk.waitForSelector(tid('dd-sheet'))
await desk.locator(`${tid('dd-sheet')} ${tid('dd-opt')}:has-text("油麦菜")`).click()
await expectText(desk.locator(tid('dd-sheet')), /AC02/, 'codes on the chips')
await desk.locator(`${tid('dd-sheet')} ${tid('dd-item-note')}`).waitFor()
await shot(desk, 'ot-13-dine-sheet')
await desk.click(tid('dd-sheet-add'))
await expectText(desk.locator(tid('dd-round')), /油麦菜/, 'round line')
step('at a table the rice opens its sheet with the codes and the item note last')
// nothing was sent to the kitchen: the table goes back to free
await desk.click(tid('dd-release-top'))
await desk.click(tid('dd-release-ok'))
await desk.waitForSelector(tid('dd-release-ask'), { state: 'detached' })

// ---------- the template's own Languages window ----------
await owner.goto(BASE + '/merchant/menu?tab=templates')
await owner.click(tid('ot-item-E2E加料'))
await owner.locator(`${tid('ot-editor')} ${tid('langs-btn')}`).click()
await owner.waitForSelector(tid('langs-sheet'))
await owner.locator(`${tid('langs-sheet')} :text("上海青")`).first().waitFor()
await shot(owner, 'ot-14-langs')
await owner.click(tid('langs-close'))
step('the template opens its own translations')

// ---------- the platform opens the store's templates ----------
const admin = await open({ width: 1366, height: 900 })
await login(admin, 'admin', '/admin/login')
const branches = (await (await admin.request.get(BASE + '/api/v1/admin/branches')).json()).branches
const makati = branches.find(b => b.slug === 'makati')
await admin.goto(BASE + '/admin/items?branch_id=' + makati.id)
await admin.waitForSelector(tid('editing-banner'))
await admin.click(tid('open-notes'))
await admin.waitForSelector(`${tid('notes-drawer')} ${tid('ot-item-E2E加料')}`)
await admin.locator(`${tid('notes-drawer')} ${tid('ot-item-note')}`).waitFor()
await shot(admin, 'ot-15-admin')
step('the platform opens the store\'s templates')

await dropTemplates(owner)
const after = (await api(owner, 'GET', '/merchant/branches/1/menu')).categories.flatMap(c => c.items).find(x => x.id === rice.id)
expect(!after.groups.some(g => g.template_id), 'deleting the template takes its group off the rice')
step('the test templates are deleted and their groups leave the items')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('option templates e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
