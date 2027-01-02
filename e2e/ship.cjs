// 快递集运第二批 (docs/PARCEL_DESIGN.md §4.1, §4.2, §6): picking a forwarder
// on the platform. The seed has two checked forwarders in the Philippines:
// 鹏程集运 (parcel, owner15) and 速达集运 (parcel2, owner16). The platform
// adds a ban for the Philippines on 禁寄限寄 and 速达 refuses one more thing
// itself. A customer opens 寄快递 for the Philippines
// (docs/MALL_LISTS_DESIGN.md §4): a card a store, priced for 5 kg at once; by
// air from 速达's 1,140.00, by sea from its 400.00 (5 kg × 80.00), which
// leaves the duties out, so 鹏程's 475.00 (5 kg × 95.00) is the cheapest with
// them in. The customer gives 5 kg in a box 40 × 30 × 25 cm (volume weight
// 30,000 ÷ 6,000 = 5 kg, so 5 kg charged) and looks at air lines by price:
//   速达 空运特惠: 1 kg 260.00 + 8 × 0.5 kg × 110.00 = 1,140.00
//   鹏程 空运普货: 1 kg 300.00 + 8 × 0.5 kg × 120.00 = 1,260.00
// The rules sheet has the platform's new ban; 速达's page shows it checked,
// 空运特惠's reference prices (1 kg 260.00, 2 kg 480.00, 5 kg 1,140.00,
// 10 kg 2,240.00) and what the store also refuses; the same box goes along to
// the store's page (§23), where it is 1,140.00 too, and typed there again, with its volume, 0.03 m³, and
// its volume weight, 5 kg, beside its weight. On a computer the three sides
// are three boxes, priced as they are typed, 60 × 50 × 40 cm = 120,000 cm³,
// volume weight 120,000 ÷ 6,000 = 20 kg, by 空运特惠:
//   5 kg (tapped): 20 kg counts: 260.00 + 38 × 110.00 = 4,440.00
//   25 kg (typed): the weight counts: 260.00 + 48 × 110.00 = 5,540.00
// and the comparison says the same of both, the page opened from it too.
// The rows are taken out again at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/ship.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const minor = (s) => Math.round(Number(s.replace(/[^\d.]/g, '')) * 100)
const stamp = Date.now().toString(36)
const BAN = 'E2E禁寄' + stamp, OWN = 'E2E本店不收' + stamp

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, path) {
  await page.goto(BASE + path)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}

let admin, own
try {
  // ---- the platform bans one more thing for the Philippines ----
  admin = await open({ width: 1366, height: 900 })
  await login(admin, 'admin', '/admin/login')
  await admin.goto(BASE + '/admin/parcel-rules')
  await admin.waitForSelector(tid('pr-row'))
  await admin.click(tid('pr-new'))
  await admin.fill(tid('pr-cc'), 'ph')
  await admin.selectOption(tid('pr-kind'), 'ban')
  await admin.fill(tid('pr-name'), BAN)
  await admin.fill(tid('pr-note'), 'e2e')
  await admin.click(tid('pr-save'))
  await admin.waitForSelector(`${tid('pr-row')}[data-name="${BAN}"]`)
  await shot(admin, 'ship-01-admin-rules')
  step('the platform added a ban for the Philippines on 禁寄限寄')

  // ---- 速达 refuses one more thing itself ----
  own = await open({ width: 1366, height: 900 })
  await login(own, 'owner16', '/login')
  await own.goto(BASE + '/merchant/parcel/setup?tab=rules')
  await own.waitForSelector(tid('parcel-rules'))
  // the tab shows before its rules have come: wait for the platform's row
  await own.locator(`${tid('parcel-rules')} :text("${BAN}")`).first().waitFor({ timeout: 10000 }).catch(() => {})
  expect(await own.locator(`${tid('parcel-rules')} :text("${BAN}")`).count() === 1, 'the store sees the platform\'s table for its country')
  await own.click(tid('rule-new'))
  await own.fill(tid('rule-name'), OWN)
  await own.click(tid('rule-save'))
  await own.waitForSelector(`${tid('rule-row')}[data-name="${OWN}"]`)
  step('速达 added what it also refuses; it sees the platform\'s table')

  // ---- the customer compares ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/ship/ph')
  await cust.waitForSelector(tid('ship-offer'))
  expect(await cust.locator(`${tid('ship-weight')}[data-g="5000"].on`).count() === 1, 'it opens with 5 kg')
  const say = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
  expect(/5–12 天.*₱1,140 起/.test(await say(cust, '[data-mode="air"]')), 'by air: ' + await say(cust, '[data-mode="air"]'))
  expect(/15–35 天.*₱400 起/.test(await say(cust, '[data-mode="sea"]')), 'by sea: ' + await say(cust, '[data-mode="sea"]'))
  expect(await cust.locator(tid('ship-store')).count() === 2, 'one card a store')
  const best = cust.locator(`${tid('ship-store')}[data-slug="parcel"] ${tid('ship-offer')}[data-line="海运普货"]`)
  expect(minor(await best.locator(tid('ship-total')).innerText()) === 47500 && await best.locator(tid('ship-cheapest')).innerText() === '包税最便宜'
    && await cust.locator(tid('ship-cheapest')).count() === 1 && await cust.locator(tid('ship-fastest')).count() === 1,
  'the cheapest with the duties in is 鹏程 海运普货, 475.00: ' + (await best.innerText()).replace(/\s+/g, ' '))
  await shot(cust, 'ship-02a-open')
  step('5 kg at once: a card a store, by air from 1,140.00, by sea from 400.00, 475.00 the cheapest with the duties in')
  const slugs = new Set(await cust.locator(tid('ship-offer')).evaluateAll(els => els.map(e => e.getAttribute('data-slug'))))
  expect(slugs.has('parcel') && slugs.has('parcel2'), 'both forwarders are compared: ' + [...slugs].join(', '))
  await cust.click(tid('ship-size'))
  await cust.waitForSelector(tid('ship-size-sheet'))
  expect(await cust.inputValue(tid('ship-kg')) === '5', 'the weight tapped stands in its box')
  await cust.fill(tid('ship-l'), '40')
  await cust.fill(tid('ship-w'), '30')
  await cust.fill(tid('ship-h'), '25')
  await cust.waitForSelector(`${tid('ship-size-sheet')} ${tid('ph-size-cc')}:has-text("0.03 m³")`)
  await cust.click(tid('ship-size-ok'))
  await cust.waitForSelector(`${tid('ship-box')}:has-text("40×30×25")`)
  await cust.click('[data-mode="air"]')
  await cust.click('[data-sort="price"]')
  await cust.waitForURL(u => u.searchParams.get('sort') === 'price' && u.searchParams.get('mode') === 'air' && u.searchParams.get('kg') === '5')
  await cust.waitForFunction(() => {
    const o = [...document.querySelectorAll('[data-testid="ship-offer"]')]
    return o.length === 2 && o[0].getAttribute('data-line') === '空运特惠'
  })
  const offers = await cust.locator(tid('ship-offer')).evaluateAll(els => els.map(e => [e.getAttribute('data-slug'), e.getAttribute('data-line'),
    e.querySelector('[data-testid="ship-total"]').textContent]))
  expect(offers[0][0] === 'parcel2' && minor(offers[0][2]) === 114000, '速达 空运特惠 5 kg is 1,140.00: ' + JSON.stringify(offers))
  expect(offers[1][0] === 'parcel' && offers[1][1] === '空运普货' && minor(offers[1][2]) === 126000, '鹏程 空运普货 5 kg is 1,260.00: ' + JSON.stringify(offers))
  await shot(cust, 'ship-02-compare')
  step('5 kg 40 × 30 × 25 by air: 速达 1,140.00 before 鹏程 1,260.00')

  await cust.click(tid('ship-why'))
  await cust.waitForSelector(`${tid('ship-why-sheet')} :text("不卖排名")`)
  await cust.click(`${tid('ship-why-sheet')} .sheet-foot button`)
  await cust.click(tid('ship-rules'))
  await cust.waitForSelector(`${tid('ship-rules-sheet')} :text("${BAN}")`)
  expect(await cust.locator(`${tid('ship-rules-sheet')} :text("枪支弹药")`).count() > 0, 'the bans for every country are there too')
  await shot(cust, 'ship-03-rules')
  await cust.locator(tid('ship-rules-sheet')).locator('xpath=..').click({ position: { x: 10, y: 10 } })
  step('the ranking is explained; what may not be sent has the platform\'s new ban')

  // ---- 速达's page ----
  await cust.locator(tid('ship-offer')).first().click()
  await cust.waitForSelector(tid('parcel-home'))
  await cust.waitForSelector(tid('ph-checked'))
  expect(await cust.locator(tid('ph-checked')).count() === 1, '速达 shows it was checked by the platform')
  // on a phone the rules are tiles: the store's own refusal is in the sheet 禁寄限寄 opens
  await cust.click(tid('ph-tile-rules'))
  await cust.waitForSelector(`${tid('ph-store-rule')}:has-text("${OWN}")`)
  await cust.locator(tid('ph-rule-sheet')).locator('xpath=..').click({ position: { x: 10, y: 10 } })
  // the parcel came along: priced at once as in the comparison, the line tapped standing out
  await cust.waitForSelector(`${tid('ph-est-title')}:has-text("40×30×25")`)
  expect(await cust.locator(`${tid('ph-line')}[data-hit="1"]`).getAttribute('data-line') === '空运特惠', 'the line tapped stands out')
  const at5 = minor(await cust.locator(`${tid('ph-line')}[data-line="空运特惠"] ${tid('ph-price')} b`).innerText())
  expect(at5 === 114000, '空运特惠 for the same box is 1,140.00 on the store\'s page: ' + at5)
  await cust.click(`${tid('ph-line')}[data-line="空运特惠"]`)
  await cust.waitForSelector(tid('ph-refs'))
  const refs = (await cust.locator(`${tid('ph-refs')} b`).allInnerTexts()).map(minor)
  expect(JSON.stringify(refs) === JSON.stringify([26000, 48000, 114000, 224000]), 'reference prices 1/2/5/10 kg: ' + refs.join(', '))
  await shot(cust, 'ship-04-store-line')
  await cust.locator(tid('ph-line-sheet')).locator('xpath=..').click({ position: { x: 10, y: 10 } })
  step('速达\'s page: checked, its own refusal, 空运特惠 at 260.00 / 480.00 / 1,140.00 / 2,240.00')

  // the same box typed on the store's page: the server prices it as the comparison did
  await cust.click(tid('ph-own'))
  await cust.fill(`${tid('ph-own-sheet')} ${tid('ph-own-kg')}`, '5')
  await cust.fill(tid('ph-own-l'), '40')
  await cust.fill(tid('ph-own-w'), '30')
  await cust.fill(tid('ph-own-h'), '25')
  await cust.click(tid('ph-own-go'))
  await cust.waitForSelector(tid('ph-own-rows'))
  const typed = minor(await cust.locator(`${tid('ph-own-rows')} ${tid('ph-line')}[data-line="空运特惠"] ${tid('ph-price')} b`).innerText())
  expect(typed === 114000, 'the store\'s page prices 5 kg 40 × 30 × 25 as the comparison: ' + typed)
  const size = (await cust.locator(`${tid('ph-own-sheet')} ${tid('ph-size')}`).innerText()).replace(/\s+/g, ' ')
  expect(/体积 0\.03 m³/.test(size) && /30,000 cm³ ÷ 6,000/.test(size) && size.includes('实重和体积重都是 5 kg'), 'the box\'s volume, volume weight and weight: ' + size)
  await shot(cust, 'ship-04b-store-own')
  await cust.locator(tid('ph-own-sheet')).locator('xpath=..').click({ position: { x: 10, y: 10 } })
  expect((await cust.locator(tid('ph-est-title')).innerText()).includes('40×30×25'), 'the lines stay priced for the box typed')
  step('速达\'s page: 5 kg 40 × 30 × 25 typed is 1,140.00 by 空运特惠, as in the comparison')

  // ---- on a computer ----
  const pc = await open({ width: 1366, height: 900 })
  await pc.goto(BASE + '/ship/ph?kg=5&l=40&w=30&h=25&mode=air&sort=price')
  await pc.waitForSelector(tid('ship-offer'))
  expect(await pc.locator(tid('ship-offer')).count() === 2, 'the link keeps the parcel and the choices')
  await shot(pc, 'ship-05-pc')
  step('the same comparison opens from its link on a computer')

  // ---- a big, light box: the volume weight, and the same price inside the store ----
  await pc.click('[data-mode="all"]')
  for (const [k, v] of [['l', '60'], ['w', '50'], ['h', '40']]) await pc.fill(tid('ship-' + k), v)
  const special = `${tid('ship-store')}[data-slug="parcel2"] ${tid('ship-offer')}[data-line="空运特惠"]`
  await pc.waitForSelector(`${special} ${tid('ship-how')}:has-text("体积重 20 kg")`)
  expect(minor(await pc.locator(`${special} ${tid('ship-total')}`).innerText()) === 444000, '60 × 50 × 40 by 空运特惠 is 4,440.00')
  expect((await pc.locator(tid('ship-box')).innerText()).includes('体积重 20 kg 比实重 5 kg 重'), 'why: the volume weight is the greater')
  await pc.fill(tid('ship-kg'), '25')
  await pc.waitForFunction(s => /5,540/.test(document.querySelector(s)?.textContent ?? ''), `${special} ${tid('ship-total')}`)
  await shot(pc, 'ship-05b-pc-size')
  await pc.click(special)
  await pc.waitForSelector(`${tid('ph-line')}[data-hit="1"][data-line="空运特惠"] ${tid('ph-price')}:has-text("5,540")`)
  await pc.goBack()
  await pc.waitForSelector(`${special} ${tid('ship-total')}:has-text("5,540")`)
  expect(await pc.inputValue(tid('ship-kg')) === '25' && await pc.inputValue(tid('ship-l')) === '60', 'back: the parcel is still there')
  step('60 × 50 × 40: 4,440.00 at 5 kg, 5,540.00 at 25 kg, the store opens at that price, and the way back keeps the parcel')

  // ---- 速达's page on a computer: three boxes for the sides, priced as they are typed ----
  await pc.goto(BASE + '/s/parcel2')
  await pc.waitForSelector(tid('ph-size-hint'))
  const sized = async (kg, mark, price) => {
    await pc.waitForSelector(`${tid(mark)}.on`)
    const row = `${tid('ph-line')}[data-line="空运特惠"] ${tid('ph-price')}`
    await pc.waitForSelector(`${row}:has-text("计费 ${kg} kg")`)
    expect(minor(await pc.locator(`${row} b`).innerText()) === price, `空运特惠 charged ${kg} kg: ` + await pc.locator(row).innerText())
  }
  for (const [k, v] of [['l', '60'], ['w', '50'], ['h', '40']]) await pc.fill(tid('ph-own-' + k), v)
  await sized(20, 'ph-size-volw', 444000)
  expect((await pc.locator(tid('ph-size-cc')).innerText()).includes('0.12 m³'), 'the volume, 0.12 m³')
  await shot(pc, 'ship-06-pc-size')
  await pc.fill(tid('ph-own-kg'), '25')
  await sized(25, 'ph-size-weight', 554000)
  await pc.click(tid('ph-own-clear'))
  await pc.waitForSelector(tid('ph-size-hint'))
  expect(minor(await pc.locator(`${tid('ph-line')}[data-line="空运特惠"] ${tid('ph-price')} b`).innerText()) === 114000, 'cleared: the reference price for the 5 kg tapped')
  step('on a computer: 60 × 50 × 40 cm at 5 kg is charged as 20 kg of volume weight, 4,440.00; at 25 kg by its weight, 5,540.00')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('ship e2e passed')
} catch (e) {
  console.error(e)
  if (errors.length) console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  // take the rows out again, whatever happened
  try {
    if (own) {
      await own.goto(BASE + '/merchant/parcel/setup?tab=rules')
      const r = own.locator(`${tid('rule-row')}[data-name="${OWN}"] ${tid('rule-del')}`)
      if (await r.count()) { await r.click(); await own.waitForSelector(`${tid('rule-row')}[data-name="${OWN}"]`, { state: 'detached' }) }
    }
    if (admin) {
      await admin.goto(BASE + '/admin/parcel-rules')
      await admin.waitForSelector(tid('pr-row'))
      const r = admin.locator(`${tid('pr-row')}[data-name="${BAN}"] ${tid('pr-del')}`)
      if (await r.count()) { await r.click(); await admin.waitForSelector(`${tid('pr-row')}[data-name="${BAN}"]`, { state: 'detached' }) }
    }
  } catch (e) { console.error('cleanup: ' + e.message) }
  await browser.close()
}

})()
