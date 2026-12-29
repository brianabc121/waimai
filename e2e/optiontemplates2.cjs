// Option templates, 第二批 (docs/OPTION_TEMPLATE_DESIGN.md §8): a note for the
// whole order (整单备注) written on the templates tab and offered only where
// ticked; a size template whose choices add minutes, with a choice picked to
// start with; the industries' examples; one item's own price of a template's
// choice (T3). The seed's milk tea has the cup size (中杯 picked to start
// with, 大杯 +20), and the store offers 整单备注 (不要吸管, 不要袋子) and 餐具 at
// checkout and to staff. The customer adds a milk tea straight away (中杯),
// picks 不要吸管 and 2 份 at checkout; the order, the store's order and the
// staff order page show them. The test templates and the milk tea's own price
// are undone at the end (and at the start, after a run that stopped half way).
// Usage: BASE_URL=http://localhost:8080 node e2e/optiontemplates2.cjs   (needs seed data)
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

const MINE = ['E2E到店', 'E2E时长']
const T = '/merchant/branches/1/option-templates'
async function dropTemplates(page) {
  for (const x of (await api(page, 'GET', T)).templates) if (MINE.includes(x.name)) await api(page, 'DELETE', `${T}/${x.id}`)
}
const milkTea = async (page) => (await api(page, 'GET', '/merchant/branches/1/menu')).categories.flatMap(c => c.items).find(x => x.name === '珍珠奶茶')
const sizeOf = (it) => it.groups.find(g => g.name === '杯型')

// the item form of the milk tea, with its cup size's own prices open
async function teaForm(page) {
  await page.goto(BASE + '/merchant/menu')
  await page.waitForSelector(tid('tab-items'))
  await page.click(tid('tab-items'))
  await page.locator('tr', { has: page.locator('b', { hasText: /^珍珠奶茶$/ }) }).locator('button', { hasText: '编辑' }).click()
  await page.click(tid('item-tab-options'))
  await page.waitForSelector(tid('item-templates'))
  const box = page.locator(tid('item-ov-杯型'))
  await box.locator('.ovhead').click()
  await box.locator(tid('item-ov-row-大杯')).waitFor()
  return box
}
async function saveForm(page) {
  await page.click('.sheet-foot button.primary')
  await page.waitForSelector(tid('item-templates'), { state: 'detached' })
}
async function resetTea(page) {
  const tea = await milkTea(page)
  if (!sizeOf(tea)?.options.some(o => o.price_custom)) return
  const box = await teaForm(page)
  await box.locator(tid('item-ov-reset')).click()
  await saveForm(page)
}

// a template opens in a window over the list; a new one stays open after it is saved
async function closeWindow(page) {
  if (!(await page.locator(tid('ot-close')).count())) return
  await page.click(tid('ot-close'))
  await page.waitForSelector(tid('ot-editor'), { state: 'detached' })
}

// write a template on the tab: rows are [code, name, price] or names
async function writeTemplate(page, purpose, name, title, rows, before) {
  await closeWindow(page)
  await page.click(tid('ot-new'))
  await page.waitForSelector(tid('ot-start'))
  await page.click(tid(`ot-start-${purpose}`))
  await page.fill(tid('ot-name'), name)
  await page.fill(tid('ot-title'), title)
  if (before) await before()
  for (let i = 0; i < rows.length; i++) {
    if (i >= await page.locator(tid('ot-row')).count()) await page.click(tid('ot-add-row'))
    const row = page.locator(tid('ot-row')).nth(i)
    if (Array.isArray(rows[i])) {
      await row.locator(tid('ot-code')).fill(rows[i][0])
      await row.locator(tid('ot-row-name')).fill(rows[i][1])
      await row.locator(tid('ot-price')).fill(String(rows[i][2]))
      if (rows[i][3] != null) await row.locator(tid('ot-mins')).fill(String(rows[i][3]))
    } else await row.locator(tid('ot-row-name')).fill(rows[i])
  }
}

// ---------- the owner on a PC ----------
const owner = await open({ width: 1366, height: 860 })
await login(owner, 'owner1')
await dropTemplates(owner)
await resetTea(owner)
await owner.goto(BASE + '/merchant/menu?tab=templates')
await owner.waitForSelector(tid('option-templates'))

// the seed's notes for the whole order are listed with where they are offered
await expectText(owner.locator(tid('ot-item-整单备注')), /不要吸管.*外卖结算.*自取结算.*堂食扫码.*代客下单/, 'the seed\'s order notes')
await expectText(owner.locator(tid('ot-item-餐具')), /不要餐具.*外卖结算/, 'the seed\'s cutlery')

// a note for the whole order offered only when booking
await writeTemplate(owner, 'order_note', 'E2E到店', '到店备注', ['第一次来', '不想聊天'], async () => {
  expect(!(await owner.locator(tid('ot-priced')).count()) && !(await owner.locator(tid('ot-min')).count()), 'a note for the whole order is free and never required')
  for (const m of ['delivery', 'pickup', 'dine_in', 'manual']) {
    expect(await owner.locator(`${tid(`ot-mode-${m}`)} input`).isChecked(), m + ' is ticked to start with')
    await owner.locator(`${tid(`ot-mode-${m}`)} input`).uncheck()
  }
  await owner.locator(`${tid('ot-mode-booking')} input`).check()
})
await shot(owner, 'ot2-01-order-note')
await owner.click(tid('ot-save'))
await owner.waitForSelector(tid('ot-notice'))
await expectText(owner.locator(tid('ot-item-E2E到店')), /预约确认/, 'offered when booking')
expect(!(await owner.locator(tid('ot-apply')).count()), 'a note for the whole order is not applied to items')
step('wrote a note for the whole order offered only when booking; the seed\'s say where they are offered')

// a size that adds minutes, the first picked to start with
await writeTemplate(owner, 'spec', 'E2E时长', '时长', [['M60', '60 分钟', 0, 0], ['M90', '90 分钟', 300, 30]], async () => {
  await owner.locator(tid('ot-timed')).check()
})
await owner.locator(tid('ot-preset')).first().check()
await owner.click(tid('ot-save'))
await owner.waitForSelector(tid('ot-notice'))
// the preview starts with 60 minutes picked; 90 minutes adds 30 minutes and 300
const pv = owner.locator(tid('ot-pv-opt'))
expect(await pv.nth(0).getAttribute('aria-pressed') === 'true', 'the choice picked to start with is picked in the preview')
await expectText(pv.nth(1), /\+30 分钟.*300/, 'the choice says the minutes and the price')
await pv.nth(1).click()
await expectText(owner.locator(tid('ot-pv-mins')), /\+30 分钟/, 'the preview adds up the minutes')
await expectText(owner.locator(tid('ot-pv-sum')), /300/, 'the preview adds up the price')
await shot(owner, 'ot2-02-timed')
const timed = (await api(owner, 'GET', T)).templates.find(x => x.name === 'E2E时长')
expect(timed.timed && timed.items[0].preset && timed.items[1].extra_min === 30, 'saved: ' + JSON.stringify(timed))
step('a size whose 90 minutes add 30 minutes and 300, 60 minutes picked to start with')

// the industries' examples
await closeWindow(owner)
await owner.click(tid('ot-starters'))
await owner.waitForSelector(tid('ot-starter-sheet'))
await owner.click(tid('ot-set-massage'))
await owner.locator(tid('ot-starter-duration')).waitFor()
await owner.locator(tid('ot-starter-massage_extras')).waitFor()
await expectText(owner.locator(tid('ot-set-note')), /给技师的话.*不想聊天/, 'the massage item note')
expect(await owner.locator(`${tid('ot-starter-duration')} input`).isChecked(), 'the industry ticks its templates')
await shot(owner, 'ot2-03-industry')
await owner.click(tid('ot-set-tea'))
await owner.locator(tid('ot-starter-cup_size')).waitFor()
expect(await owner.locator(`${tid('ot-starter-cup_size')} input`).isDisabled(), 'the store has the cup size already')
await owner.locator(`${tid('ot-starter-sheet')} .sheet-foot button`, { hasText: '取消' }).click()
step('the industries\' examples: massage brings its five templates and the therapist\'s note; the tea shop\'s are already here')

// ---------- one item's own price ----------
const box = await teaForm(owner)
await box.locator(`${tid('item-ov-row-大杯')} ${tid('item-ov-price')}`).fill('25')
await shot(owner, 'ot2-04-own-price')
await saveForm(owner)
let tea = await milkTea(owner)
let big = sizeOf(tea).options.find(o => o.name === '大杯')
expect(big.price_delta === 2500 && big.price_custom, 'the milk tea\'s own large: ' + JSON.stringify(big))
step('the milk tea\'s large is +25 on it alone; the cup size template says +20')

// ---------- the customer ----------
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click(`.item:has-text("珍珠奶茶") ${tid('choose')}`)
await cust.waitForSelector(tid('choice-sheet'))
const size = cust.locator(tid('sheet-group')).filter({ hasText: '杯型' })
expect(await size.locator('label', { hasText: '中杯' }).locator('input').isChecked(), '中杯 is picked to start with')
await expectText(size.locator('label', { hasText: '大杯' }), /25/, 'the milk tea\'s own large')
await expectText(cust.locator(tid('sheet-add')), /119/, 'the medium costs nothing extra')
await shot(cust, 'ot2-05-sheet')
await cust.click(tid('sheet-add'))
await cust.click(tid('go-checkout-bar'))
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '林先生')
const notes = cust.locator(tid('co-order-notes'))
await notes.waitFor()
expect(!(await notes.locator(tid('note-tag'), { hasText: '第一次来' }).count()), 'a note offered only when booking is not at checkout')
await notes.locator(tid('note-tag'), { hasText: /^不要吸管$/ }).click()
await notes.locator(tid('note-tag'), { hasText: /^1 份$/ }).click()
await notes.locator(tid('note-tag'), { hasText: /^2 份$/ }).click()
expect(!(await notes.locator(`${tid('note-tag')}.on`, { hasText: /^1 份$/ }).count()), 'cutlery is pick-one')
await shot(cust, 'ot2-06-checkout')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await expectText(cust.locator(tid('od-order-note')), /不要吸管.*2 份/, 'the order\'s notes')
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
await shot(cust, 'ot2-07-order')
step(`the milk tea goes in with 中杯 (119); at checkout 不要吸管 and 2 份 (pick-one) go on the order (${orderNo})`)

// ---------- the store's order, the staff order page ----------
await owner.goto(BASE + '/merchant/orders')
await owner.click(`.ord:has-text("${orderNo}")`)
await expectText(owner.locator(tid('ord-order-note')), /备注：不要吸管.*餐具：2 份/, 'the store\'s order')
await shot(owner, 'ot2-08-store-order')
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'cashier1')
await desk.goto(BASE + '/merchant/order/delivery')
await desk.waitForSelector(tid('manual-order'))
const mo = desk.locator(tid('mo-order-notes'))
await mo.waitFor()
await expectText(mo, /不要吸管.*不要餐具/, 'staff pick the order notes too')
expect(!(await mo.locator(tid('note-tag'), { hasText: '第一次来' }).count()), 'not the booking note')
step('the store\'s order shows 备注：不要吸管 · 餐具：2 份; staff taking an order can pick them too')

// ---------- the editor on a phone ----------
const phone = await open({ width: 390, height: 844 })
await login(phone, 'owner1')
await phone.goto(BASE + '/merchant/menu?tab=templates')
await phone.click(tid('ot-item-E2E到店'))
await phone.waitForSelector(tid('ot-modes'))
await shot(phone, 'ot2-09-phone')
const over = await phone.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
expect(over <= 1, `the phone page scrolls sideways by ${over}px`)
step('the order note editor fits a phone')

// ---------- undo ----------
await resetTea(owner)
tea = await milkTea(owner)
big = sizeOf(tea).options.find(o => o.name === '大杯')
expect(big.price_delta === 2000 && !big.price_custom, 'back to the template: ' + JSON.stringify(big))
await dropTemplates(owner)
step('the milk tea follows the template again; the test templates are deleted')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('option templates 2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
