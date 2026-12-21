// The dine-in desk's notes (docs/DINE_IN_ORDER_DESIGN.md §14): the item
// note's box is always open and what is typed goes with the line without an
// "Add"; ✎ 备注 opens the note of a line added with one tap; 整轮备注 takes
// words written by hand; what staff wrote comes back under 常用 (the
// cashier's own, docs/NOTE_MEMORY_DESIGN.md, or the store's 常写的); typed
// words find the store's tag and Enter picks it; two portions are told the note
// is for both. On a phone the same. The table is paid and free at the end.
//
// Usage: BASE_URL=http://localhost:8080 node e2e/dinenotes.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport, touch = true) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, hasTouch: touch, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => { errors.push(`dialog: ${d.message()}`); d.dismiss() })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const tid = (id) => `[data-testid="${id}"]`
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
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const expectText = async (loc, re, what) => { const s = await loc.innerText(); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }
const sheetOf = (page) => page.locator(tid('dd-sheet'))
// sends the round and waits for its own toast (the last one may still show)
async function send(page, n) {
  await page.click(tid('dd-send'))
  await page.locator(tid('dd-toast')).filter({ hasText: `第 ${n} 轮已送厨` }).waitFor()
}

const pad = await open({ width: 1180, height: 820 })
await login(pad, 'cashier1')
const menu = await api(pad, 'GET', '/merchant/branches/1/menu')
const all = menu.categories.flatMap(c => c.items)
const chicken = all.find(i => i.name === '盐酥鸡'), fries = all.find(i => i.name === '无盐地瓜条')
expect(chicken && fries, 'seed: 盐酥鸡 and 无盐地瓜条')
const note = chicken.notes.find(n => n.free)
expect(note && note.tags.some(x => x.name === '不要葱'), 'seed: 盐酥鸡 has 不要葱 in its item note')
const sorry = note.tags.find(x => x.name === '不要葱')

await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
const free = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[free.length - 1].name
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-guests-2'))
await pad.click(tid('dd-open-order'))
await pad.waitForSelector(tid('dd-round'))
const fried = pad.locator(`[data-testid^="dd-cat-"]:has-text("炸物")`)

// 1. typed and added at once: the words go with the line (they were lost before)
async function chickenWith(words) {
  await fried.click()
  await pad.click(tid(`dd-dish-${chicken.id}`))
  const sheet = sheetOf(pad)
  await sheet.waitFor()
  await sheet.locator(`${tid('dd-opt')}:has-text("微辣")`).click()
  await sheet.locator(tid('dd-note-in')).fill(words)
  await pad.click(tid('dd-sheet-add'))
  await sheet.waitFor({ state: 'detached' })
}
await chickenWith('炸老一点')
await expectText(pad.locator(`${tid('dd-line')}:has-text("盐酥鸡")`), /备注[\s\S]*炸老一点/, 'the line keeps the words typed')
step('盐酥鸡: 炸老一点 typed and added at once, with no "Add" to press')

// 2. a line added with one tap: ✎ 备注 opens its note
await pad.click(tid(`dd-dish-${fries.id}`))
const friesLine = pad.locator(`${tid('dd-line')}:has-text("无盐地瓜条")`)
await friesLine.locator(tid('dd-line-note')).click()
await sheetOf(pad).waitFor()
expect(await sheetOf(pad).locator(tid('dd-opt')).count() === 0, 'the fries have no options: the sheet is the note only')
await sheetOf(pad).locator(tid('dd-note-in')).fill('番茄酱多给')
await pad.click(tid('dd-sheet-add'))
await expectText(friesLine, /番茄酱多给/, 'the fries line has its note')
expect(await friesLine.locator(tid('dd-line-note')).count() === 0, 'a line with a note has no ✎ 备注')
step('无盐地瓜条 added with one tap; ✎ 备注 opened its note: 番茄酱多给')

// 3. 整轮备注: a choice of the store and words written by hand
await pad.locator(`${tid('dd-round-tag')}:has-text("先上饮料")`).click()
await pad.click(tid('dd-round-write'))
await pad.fill('.whole .dd-write input', '8点前上完')
await pad.press('.whole .dd-write input', 'Enter')
await expectText(pad.locator(tid('dd-round-written')), /8点前上完/, 'the written round note')
await shot(pad, 'dn01-round')
// the answer comes late, after the desk's live refresh already has this round
// in the bill: the toast still says round 1 (it said 第 2 轮 and CI waited)
await pad.route('**/batches', async r => { const res = await r.fetch(); await new Promise(s => setTimeout(s, 2000)); await r.fulfill({ response: res }) })
await send(pad, 1)
await pad.unroute('**/batches')
const sid = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.find(x => x.name === table).session.id
let bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const r1 = bill.order.items.filter(i => i.batch_seq === 1)
expect(r1.find(i => i.item_id === chicken.id)?.note === '炸老一点' && r1.find(i => i.item_id === fries.id)?.note === '番茄酱多给',
  'round 1 notes: ' + JSON.stringify(r1.map(i => [i.name, i.note])))
expect(JSON.stringify(r1[0].round_tags) === JSON.stringify(['先上饮料', '8点前上完']), 'round 1 notes for the whole round: ' + JSON.stringify(r1[0].round_tags))
step('round 1 sent: the notes and 整轮备注 先上饮料 · 8点前上完 are on the bill')

// 4. written a second time, 炸老一点 comes back under 常用: the cashier's own
// and the store's 常写的 (the desk reads them again on opening the table)
if (await pad.locator(tid('dd-back')).count()) await pad.click(tid('dd-back'))
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-add'))
await pad.waitForSelector(tid('dd-round'))
await chickenWith('炸老一点，少放盐')
await send(pad, 2)
const desk = await api(pad, 'GET', '/merchant/branches/1/dine-desk')
expect((desk.usual[chicken.id] ?? []).some(u => u.text === '炸老一点' && u.n >= 2), 'the desk has 炸老一点 under 常写的: ' + JSON.stringify(desk.usual))
await pad.reload()
await pad.waitForSelector(tid('dine-desk'))
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-add'))
await pad.waitForSelector(tid('dd-round'))
await fried.click()
await pad.click(tid(`dd-dish-${chicken.id}`))
const sheet = sheetOf(pad)
await sheet.waitFor()
await sheet.locator(`${tid('dd-opt')}:has-text("微辣")`).click()
const usual = sheet.locator(`${tid('note-memory')} button:has-text("炸老一点")`).first()
await usual.click()
expect(await sheet.locator(tid('dd-note-in')).inputValue() === '炸老一点', 'a tap on 常用 puts it in the box')
await usual.click()
expect(await sheet.locator(tid('dd-note-in')).inputValue() === '', 'a second tap takes it out')
step('炸老一点 written twice: 常用 offers it, a tap puts it in the box and takes it out')

// 5. typed words find the store's tag: Enter picks it
const box = sheet.locator(tid('dd-note-in'))
await box.click()
await box.fill('葱')
await expectText(sheet, /按回车选“不要葱”/, 'the hint')
await box.press('Enter')
expect(await box.inputValue() === '', 'Enter took the words out of the box')
expect(await sheet.locator(`${tid('note-tag')}:has-text("不要葱")`).getAttribute('aria-pressed') === 'true', '不要葱 picked')
await usual.click()
await sheet.locator('.dd-stp.big button.f').click()
await expectText(sheet, /这 2 份都按这些备注做/, 'two portions are told the note is for both')
await shot(pad, 'dn02-sheet')
await pad.click(tid('dd-sheet-add'))
await send(pad, 3)
bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const r3 = bill.order.items.filter(i => i.batch_seq === 3)
expect(r3.length === 1 && r3[0].qty === 2 && r3[0].note === '炸老一点' && (r3[0].note_tags ?? []).some(x => x.tag_id === sorry.id || x.name === '不要葱'),
  'round 3: ' + JSON.stringify(r3))
step('typed 葱, Enter picked 不要葱; 常用 炸老一点; two portions sent with both')

// 6. on a phone: the box under the item note and ✎ 备注 on a line added with one tap
const phone = await open({ width: 390, height: 844 })
await login(phone, 'cashier1')
await phone.goto(BASE + '/merchant/order/dine')
await phone.waitForSelector(tid('dine-desk'))
await phone.click(tid(`dd-table-${table}`)) // on a phone a busy table opens its order screen
await phone.waitForSelector(tid('dd-open-round'))
await phone.locator(`[data-testid^="dd-cat-"]:has-text("炸物")`).click()
await phone.click(tid(`dd-add-${fries.id}`))
await phone.click(tid('dd-open-round'))
await phone.locator(tid('dd-line-note')).click()
await sheetOf(phone).waitFor()
await sheetOf(phone).locator(tid('dd-note-in')).fill('炸脆一点')
await shot(phone, 'dn03-phone')
await phone.click(tid('dd-sheet-add'))
await phone.waitForSelector(tid('dd-round')) // the round stays open after the note
await expectText(phone.locator(`${tid('dd-line')}:has-text("无盐地瓜条")`), /炸脆一点/, 'the phone line')
await phone.locator(`${tid('dd-round')} .chd .lnk`).first().click() // 清空: this one is not sent
step('on a phone: ✎ 备注 on the line, the box, the note on the line')

// made and paid, so the table is free again
const kitchen = await open({ width: 1280, height: 860 }, false)
await login(kitchen, 'kitchen1', '/login?next=/work')
for (const it of bill.order.items) {
  if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
}
const now = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const closed = await api(pad, 'POST', `/merchant/table-sessions/${sid}/close`,
  { expected_manifest_version: now.order.manifest_version, amount_received: now.order.totals.total, pay_type: 'cash', expected_total: now.order.totals.total })
expect(closed.status === 'closed', 'closed: ' + closed.status)
step(`paid ${now.order.totals.total / 100} in cash and closed table ${table}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('dine-in notes e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
