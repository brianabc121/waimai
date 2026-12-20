// 常用备注 for staff (docs/NOTE_MEMORY_DESIGN.md, batch 1): what a staff member
// wrote by hand comes back under 常用 for them. At the dine-in desk a table
// opened with 其他 written, 盐酥鸡's note and a round note written by hand and
// sent; next round 盐酥鸡's sheet offers this item's phrases, a tap puts
// one in the box; 我常写 offers the round note; 管理 lists them and ✕ takes one
// out. A pickup taken with an order note and a staff note: the delivery desk
// offers both, and 盐酥鸡's phrases from the dine-in desk on its line. Another
// staff member sees none of it. The table is paid and free at the end.
//
// Usage: BASE_URL=http://localhost:8080 node e2e/notememory_staff.cjs   (needs seed data)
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
const api = (page, method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json', ...headers }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body, headers])
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const texts = (loc) => loc.evaluateAll(els => els.map(e => e.textContent.replace('✓', '').trim()))
const sheetOf = (page) => page.locator(tid('dd-sheet'))
async function send(page, n) {
  await page.click(tid('dd-send'))
  await page.locator(tid('dd-toast')).filter({ hasText: `第 ${n} 轮已送厨` }).waitFor()
}

// words of this run only: the demo cashier writes notes in other scripts too
const S = Math.random().toString(36).slice(2, 5).toUpperCase().replace(/\d/g, 'K')
const crisp = `炸脆${S}`, mild = `少辣${S}`, early = `8点前${S}`, kids = `小孩先上${S}`, door = `放门口${S}`, regular = `熟客${S}`, sauce = `多酱${S}`

const pad = await open({ width: 1180, height: 820 })
await login(pad, 'cashier1')
const menu = await api(pad, 'GET', '/merchant/branches/1/menu')
const chicken = menu.categories.flatMap(c => c.items).find(i => i.name === '盐酥鸡')
expect(chicken, 'seed: 盐酥鸡')
const spice = chicken.groups.flatMap(g => g.options).find(o => o.name === '微辣')

// 1. the table opened with 其他 written; 盐酥鸡's note and a round note written by hand
await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
const free = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[0].name
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-guests-2'))
await pad.click(`${tid('dd-open')} .dd-ch.add`)
await pad.fill(`${tid('dd-open')} .dd-write input`, kids)
await pad.press(`${tid('dd-open')} .dd-write input`, 'Enter')
await pad.click(tid('dd-open-order'))
await pad.waitForSelector(tid('dd-round'))
const fried = pad.locator(`[data-testid^="dd-cat-"]:has-text("炸物")`)
await fried.click()
await pad.click(tid(`dd-dish-${chicken.id}`))
let sheet = sheetOf(pad)
await sheet.waitFor()
await sheet.locator(`${tid('dd-opt')}:has-text("微辣")`).click()
await sheet.locator(tid('dd-note-in')).fill(`${crisp}，${mild}`)
await pad.click(tid('dd-sheet-add'))
await sheet.waitFor({ state: 'detached' })
await pad.click(tid('dd-round-write'))
await pad.fill('.whole .dd-write input', early)
await pad.press('.whole .dd-write input', 'Enter')
await send(pad, 1)
let mem = await api(pad, 'GET', '/merchant/note-memory')
const has = (list, text, item) => (list ?? []).some(r => r.text === text && (item === undefined || r.item_id === item))
expect(has(mem.item, crisp, chicken.id) && has(mem.item, mild, chicken.id) && has(mem.round, early) && has(mem.table, kids),
  'kept: ' + JSON.stringify(mem))
step(`round 1 sent: ${crisp}，${mild} on 盐酥鸡, 整轮备注 ${early}, 这桌备注 ${kids} are the cashier's now`)

// 2. next round: 盐酥鸡's 常用 has them, a tap puts one in the box
if (await pad.locator(tid('dd-back')).count()) await pad.click(tid('dd-back'))
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-add'))
await pad.waitForSelector(tid('dd-round'))
await fried.click()
await pad.click(tid(`dd-dish-${chicken.id}`))
sheet = sheetOf(pad)
await sheet.waitFor()
await sheet.locator(`${tid('dd-opt')}:has-text("微辣")`).click()
const mine = sheet.locator(tid('nm-mine'))
// the cashier's own are all there (by use; other scripts write for the demo cashier too)
const own = await texts(mine)
expect(own.includes(crisp) && own.includes(mild), '盐酥鸡 offers its own: ' + JSON.stringify(own))
await mine.filter({ hasText: mild }).click()
expect(await sheet.locator(tid('dd-note-in')).inputValue() === mild, 'a tap on 常用 puts it in the box')
await shot(pad, 'nm01-sheet')
step(`盐酥鸡's 常用 offers ${crisp} and ${mild}; a tap put ${mild} in the box`)

// 3. 管理: the cashier's own list; ✕ takes 少辣 out of every item
await sheet.locator(tid('nm-manage')).click()
const list = pad.locator(tid('nm-sheet'))
await list.waitFor()
for (const w of [crisp, mild, early, kids]) await list.locator(tid('nm-row')).filter({ hasText: w }).first().waitFor()
await shot(pad, 'nm02-manage')
// the row goes at once (forgetStaffNote takes it out before the server answers): wait for the server too
const forgot = pad.waitForResponse(r => r.url().includes('/api/v1/merchant/note-memory') && r.request().method() === 'DELETE')
await list.locator(tid('nm-row')).filter({ hasText: mild }).locator(tid('nm-del')).click()
await list.locator(tid('nm-row')).filter({ hasText: mild }).waitFor({ state: 'detached' })
expect((await forgot).ok(), 'the server took it out')
mem = await api(pad, 'GET', '/merchant/note-memory')
expect(!has(mem.item, mild) && has(mem.item, crisp), 'taken out: ' + JSON.stringify(mem.item))
await list.locator(tid('nm-close')).click()
expect(!(await texts(mine)).includes(mild), `${mild} is not offered any more`)
await sheet.locator('.dd-notebox .clr').click()
await sheet.locator('.mh .x').click()
await sheet.waitFor({ state: 'detached' })
step(`管理 listed the four; ✕ took ${mild} out and the sheet stopped offering it`)

// 4. 我常写 under 整轮备注: a tap adds it to this round
const roundMine = pad.locator(tid('dd-round-mine')).filter({ hasText: early })
await roundMine.click()
await pad.locator(tid('dd-round-written')).filter({ hasText: early }).waitFor()
await shot(pad, 'nm03-round')
await pad.locator(tid('dd-round-written')).filter({ hasText: early }).click() // not sent
step(`整轮备注 offered ${early} under 我常写, a tap added it to the round`)

// 5. the delivery desk: a pickup taken with an order note and a staff note
await api(pad, 'POST', '/merchant/branches/1/staff-orders', {
  member: { phone: '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'), source: 'wechat' }, service_type: 'pickup',
  items: [{ item_id: chicken.id, qty: 1, option_ids: [spice.id], note: sauce }], note: door, staff_note: regular, accept: true,
}, { 'Idempotency-Key': 'nm-' + S + Date.now() })
await pad.goto(BASE + '/merchant/order/delivery')
await pad.waitForSelector(tid('manual-order'))
const orderMem = pad.locator(tid('mo-order-mem'))
await orderMem.locator(tid('nm-mine')).filter({ hasText: door }).click()
expect(await pad.locator('.sec:has-text("订单备注") input').first().inputValue() === door, 'the order note has it')
await pad.locator(tid('mo-staff-mem')).locator(tid('nm-mine')).filter({ hasText: regular }).click()
expect(await pad.locator(tid('mo-staff-note')).inputValue() === regular, 'the staff note has it')
const pick = pad.locator(tid('mo-pick'))
await pick.fill('a1')
await pad.locator(`${tid('mo-pick-drop')} .it`).filter({ hasText: '盐酥鸡' }).click()
await pad.locator(`${tid('mo-line')}:has-text("盐酥鸡")`).locator(tid('mo-line-toggle')).click()
const itemMem = pad.locator(tid('mo-item-mem'))
const offered = await texts(itemMem.locator(tid('nm-mine')))
expect(offered.includes(sauce) && offered.includes(crisp) && !offered.includes(mild), 'the line offers the dine-in desk\'s too: ' + JSON.stringify(offered))
await itemMem.locator(tid('nm-mine')).filter({ hasText: crisp }).click()
expect(await pad.locator(tid('mo-note-in')).inputValue() === crisp, 'the item note has it')
await shot(pad, 'nm04-delivery')
step(`外卖下单: 订单备注 ${door}, 店内备注 ${regular}, and 盐酥鸡 ${sauce}、${crisp} (from the dine-in desk) offered and tapped in`)

// 6. somebody else's are not shown to another member of staff
const owner = await open({ width: 1180, height: 820 })
await login(owner, 'owner1')
const theirs = await api(owner, 'GET', '/merchant/note-memory')
expect(![...theirs.item, ...theirs.order, ...(theirs.inner ?? [])].some(r => r.text.endsWith(S)), 'the owner sees the cashier\'s: ' + JSON.stringify(theirs))
step('the owner has none of the cashier\'s')

// made and paid, so the table is free again
const sid = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.find(x => x.name === table).session.id
const bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const kitchen = await open({ width: 1280, height: 860 }, false)
await login(kitchen, 'kitchen1', '/login?next=/work')
for (const it of bill.order.items) {
  if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
}
const now = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const closed = await api(pad, 'POST', `/merchant/table-sessions/${sid}/close`,
  { expected_manifest_version: now.order.manifest_version, amount_received: now.order.totals.total, pay_type: 'cash', expected_total: now.order.totals.total })
expect(closed.status === 'closed', 'closed: ' + closed.status)
step(`paid and closed table ${table}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('note memory e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
