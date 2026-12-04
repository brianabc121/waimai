// 快递集运第四批（下）(docs/PARCEL_DESIGN.md §20). The seed's parcel forwarder
// (parcel, owner15 鹏程集运): the owner sets a member level, VIP at 97% of
// the freight. A new customer joins; the warehouse takes in a parcel by the
// mark and one nobody's. The owner puts the customer on VIP and packs: the
// quote's freight is the VIP price (air general 4,000 g = 1,020.00, at 97%
// 989.40) and says so; the customer sees their level. At the desk the
// unclaimed parcel's label is read by the model (the test stand-in): a photo
// it cannot read, then one with the customer's mark, and the person gives it
// to the member it found.
// Usage: BASE_URL=http://localhost:8080 node e2e/parcelmore.cjs   (needs seed data and MENU_VISION_MODEL=stub)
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
const stamp = Date.now().toString().slice(-9)
const T1 = 'SFLV' + stamp + '1', T2 = 'ZTLV' + stamp + '2'

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + (next ? '?next=' + next : ''))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// a photo of a label: a white card with a line of text, as a JPEG
async function labelPhoto(page, text) {
  const url = await page.evaluate((text) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 300
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 480, 300)
    g.fillStyle = '#000'; g.font = '24px sans-serif'; g.fillText(text, 16, 60)
    return c.toDataURL('image/jpeg', 0.9)
  }, text)
  return Buffer.from(url.split(',')[1], 'base64')
}

try {
  // ---- the owner: a member level ----
  const own = await open({ width: 1366, height: 900 })
  await login(own, 'owner15')
  await own.goto(BASE + '/merchant/parcel/setup')
  await own.click('[data-tab="settings"]')
  await own.waitForSelector(tid('st-save'))
  if (!(await own.locator(tid('st-level')).count())) await own.click(tid('st-level-add'))
  const row = own.locator(tid('st-level')).first()
  await row.locator(tid('st-level-name')).fill('VIP')
  await row.locator(tid('st-level-rate')).fill('97')
  await own.click(tid('st-save'))
  await own.waitForSelector(`${tid('setup-notice')}:has-text("已保存")`)
  await shot(own, 'parcelmore-01-levels')
  step('the owner set a member level: VIP pays 97% of the freight')

  // ---- a new customer joins and forecasts ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=parcel&next=' + encodeURIComponent('/me/parcels/parcel'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/me/parcels/parcel')
  await cust.fill(tid('ps-join-name'), 'E2E 等级')
  await cust.click(tid('ps-join-go'))
  const mark = (await cust.locator(tid('ps-mark')).innerText()).trim()
  expect(!(await cust.locator(tid('ps-level')).count()), 'no level at first')
  step(`a customer joined (${mark})`)

  // ---- the warehouse: one by the mark, one nobody's ----
  const wh = await open({ width: 390, height: 844 })
  await login(wh, 'warehouse1', '/work/parcel/desk')
  await wh.goto(BASE + '/work/parcel/desk')
  await wh.waitForSelector(tid('work-parcel'))
  for (const [tr, mk] of [[T1, mark], [T2, '']]) {
    await wh.fill(tid('desk-tracking'), tr)
    await wh.press(tid('desk-tracking'), 'Enter')
    await wh.waitForSelector(tid('desk-kg'))
    if (mk) await wh.fill(tid('desk-mark'), mk)
    await wh.fill(tid('desk-kg'), '3.7')
    await wh.click(tid('desk-save'))
    await wh.waitForSelector(`${tid('desk-notice')}:has-text("${tr}")`)
  }
  step(`the warehouse took in ${T1} by the mark and ${T2} with none`)

  // ---- the customer asks to pack; the owner puts them on VIP and quotes ----
  await cust.goto(BASE + '/me/parcels/parcel?tab=parcels')
  await cust.click('[data-ptab="stored"]')
  const card = cust.locator(`${tid('ps-parcel')}[data-tracking="${T1}"]`)
  await card.waitFor()
  await card.locator('input[type=checkbox]').check()
  await cust.click(tid('ps-pack'))
  await cust.waitForSelector(tid('ps-pack-sheet'))
  await cust.locator('label[data-line="空运普货"] input').check()
  await cust.click(tid('pk-submit'))
  await cust.waitForURL(u => /^\/o\//.test(u.pathname))

  await own.goto(BASE + '/merchant/parcel/pack')
  await own.locator(tid('ship-row'), { hasText: mark }).first().click()
  await own.waitForSelector(tid('pack-form'))
  const lv = own.locator(tid('member-level'))
  await lv.waitFor()
  const vipNo = await lv.locator('option', { hasText: 'VIP' }).first().getAttribute('value')
  const put = own.waitForResponse(r => /\/members\/\d+\/level$/.test(r.url()) && r.request().method() === 'PUT')
  const again = own.waitForResponse(r => /\/shipments\/\d+$/.test(new URL(r.url()).pathname) && r.request().method() === 'GET')
  await lv.selectOption(vipNo)
  expect((await put).ok(), 'the member put on VIP')
  await again
  await own.waitForFunction(([sel, v]) => document.querySelector(sel)?.value === v, [tid('member-level'), vipNo])
  await own.waitForSelector(tid('pack-form'))
  const box = own.locator(tid('pack-box')).first()
  await box.locator('[data-f=kg]').fill('3.7')
  await box.locator('[data-f=l]').fill('30')
  await box.locator('[data-f=w]').fill('20')
  await box.locator('[data-f=h]').fill('20')
  await own.click(tid('pack-quote'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("待付款")`)
  const fees = await own.locator(tid('panel-fee')).allInnerTexts()
  // air general 4,000 g: 300.00 + 6 × 120.00 = 1,020.00; VIP 97%: 989.40
  expect(fees.length === 1 && fees[0].includes('VIP 97折') && minor(fees[0].split('\n').pop()) === 98940, 'the VIP quote: ' + fees.join(' | '))
  await shot(own, 'parcelmore-02-vip-quote')
  step('the owner put the customer on VIP; the quote\'s freight is 989.40 (1,020.00 at 97%) and says VIP 97折')

  await cust.goto(BASE + '/me/parcels/parcel')
  await cust.waitForSelector(tid('ps-level'))
  expect((await cust.locator(tid('ps-level')).innerText()).includes('VIP'), 'the customer sees their level')
  await shot(cust, 'parcelmore-03-badge')
  step('the customer sees their level by their mark')

  // ---- the unclaimed parcel's label, read ----
  await wh.click('[data-view="today"]')
  const r2 = wh.locator(`${tid('desk-row')}[data-tracking="${T2}"]`)
  await r2.waitFor()
  const blank = await labelPhoto(wh, '???')
  const first = wh.waitForResponse(r => /\/parcels\/\d+\/label$/.test(new URL(r.url()).pathname))
  const [chooser] = await Promise.all([wh.waitForEvent('filechooser'), r2.locator(tid('desk-read-label')).click()])
  await chooser.setFiles({ name: 'label.jpg', mimeType: 'image/jpeg', buffer: blank })
  const path = new URL((await first).url()).pathname
  await wh.waitForSelector(tid('label-sheet'))
  expect((await wh.locator(tid('label-sheet')).innerText()).includes('看不清'), 'a photo it cannot read says so')
  // a sharper photo, the mark on it (the stand-in reads MARK= after the picture)
  const sharp = Buffer.concat([await labelPhoto(wh, '鹏程集运 ' + mark), Buffer.from(' MARK=' + mark + ' NO=' + T2)])
  const status = await wh.evaluate(async ({ path, bytes }) => (await fetch(path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/octet-stream' }, body: new Uint8Array(bytes) })).status,
  { path, bytes: [...sharp] })
  expect(status === 200, 'the sharper photo read: ' + status)
  await wh.click(`${tid('label-sheet')} button:has-text("再读一次")`)
  const match = wh.locator(tid('label-match')).first()
  await match.waitFor()
  const mt = await match.innerText()
  expect(mt.includes(mark) && mt.includes('唛头对上'), 'the member by the mark: ' + mt)
  await shot(wh, 'parcelmore-04-label')
  await match.locator(tid('label-give')).click()
  await wh.waitForSelector(tid('label-sheet'), { state: 'detached' })
  const given = await wh.locator(`${tid('desk-row')}[data-tracking="${T2}"]`).innerText()
  expect(given.includes(mark), 'the parcel is the member\'s: ' + given)
  step(`the desk read ${T2}'s label (first too blurry, then the mark ${mark}) and gave it to the member it found`)
} catch (e) {
  console.error(e)
  process.exitCode = 1
} finally {
  if (errors.length) { console.error('page errors:\n' + errors.join('\n')); process.exitCode = 1 }
  await browser.close()
}
})()
