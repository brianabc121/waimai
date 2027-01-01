// 后厨屏 (docs/KITCHEN_SCREEN_DESIGN.md, first batch): the screen fills the
// whole display with no workbench menu; a ticket's header has its number, kind
// and timer, its lines say how many in big type with the changes in red. A tap
// on a line marks it done and a second tap takes it back (KS10); the line's
// menu (··· or a long press, which marks nothing) starts it, takes it back or
// opens how it is made (KS12); 做好 under a ticket marks all of its lines at
// once with the new ready-lines call, the ticket turns green, can be taken
// back for a moment, then leaves (KS11). Tickets are in the order they are due
// and a rush comes first with a line on top (KS15, §9); the bottom bar counts
// what is still to make (KS19); a full screen turns pages rather than scrolls
// (KS17). The settings change the type size, the columns, the colour and the
// taps (two taps: start, then done), kept on the device. It fits a TV, an
// iPad and a phone.
// Second batch: a station's screen says what else the order has (同单还有);
// a good tapped in the bottom bar lights its tickets; the summary view counts
// each good and a number takes the screen to its ticket; 刚做好 takes back a
// ticket made by mistake; 出餐 has 等齐 → 打包核对 → 交出; each screen is set
// once to 全能屏, 制作屏 (a station's, dark) or 出餐屏; a phone's top bar is
// one line.
// Third batch: a sentence about an allergy is white on red with ⚠; read out
// loud (off at first) says a new order and a rush.
// What the review of 1184f67 found (F32): two quick taps mark a ticket and do
// not take it back; the ticks and bags of 打包核对 are kept over 制作; a number
// in 汇总 turns to the right page, or scrolls to its ticket on a phone; the
// pages turn with a good lit up; a station's screen says what has no station;
// a tablet with a wrong clock counts right.
// What changed elsewhere reads just its ticket, and the whole board after a
// line cut (docs/MERCHANT_PERF_DESIGN.md SD14).
// Usage: BASE_URL=http://localhost:8080 node e2e/kitchen_screen.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { ksTurnTo } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = Date.now() % 1e7

async function open(user, viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  await page.goto(BASE + (/^kitchen\d/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return page
}
const api = (page, method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/ks-${name}.png` })
const until = async (what, fn, ms = 10000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error(`waited for ${what}`)
    await new Promise(r => setTimeout(r, 200))
  }
}

// ---- the desk takes a few pickup orders ----
const desk = await open('cashier1', { width: 1280, height: 900 })
const bid = String((await api(desk, 'GET', '/auth/me')).roles[0].branch_id)
const menu = (await api(desk, 'GET', `/merchant/branches/${bid}/menu`)).categories.flatMap(c => c.items)
const item = (name) => menu.find(i => i.name === name).id
// a dish with a required choice (盐酥鸡's 辣度, 珍珠奶茶's 杯型) takes its first options
const picks = (id) => menu.find(i => i.id === id).groups.filter(g => g.min_select > 0)
  .flatMap(g => g.options.filter(o => !o.sold_out).slice(0, g.min_select).map(o => o.id))
let n = 0
const place = async (items, name = '测试') => (await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63927${String((uniq + n) % 1e7).padStart(7, '0')}`, source: 'wechat', name: `${name} ${n}` },
  service_type: 'pickup', items: items.map(x => ({ option_ids: picks(x.item_id), ...x })), accept: true,
}, { 'Idempotency-Key': `ks-${uniq}-${n++}` })).order
const A = await place([{ item_id: item('盐酥鸡'), qty: 1 }, { item_id: item('冰柠檬茶'), qty: 1 }, { item_id: item('卤肉饭'), qty: 2, note: '少辣' }], '陈')
const B = await place([{ item_id: item('冰柠檬茶'), qty: 2 }], '王')

// ---- the screen ----
const kitchen = await open('kitchen1', { width: 1280, height: 800 })
await kitchen.goto(BASE + '/kitchen')
const screen = kitchen.locator('[data-testid=kitchen-screen]')
await screen.waitFor()
const box = await screen.boundingBox()
expect(box.x === 0 && box.y === 0 && box.width === 1280 && box.height === 800, `the screen fills the display: ${JSON.stringify(box)}`)
expect(await kitchen.locator('.shell, [data-testid=nav-open]').count() === 0, 'no back-office or workbench menu around the screen')
const ticket = (o) => kitchen.locator(`[data-testid=ks-ticket][data-no="${o.public_no}"]`)
const line = (o, name) => ticket(o).locator(`.ks-line[data-name="${name}"]`)
// a line that just changed takes no tap for a second: wait for it as a cook would
const tap = async (l) => { await until('the line to take a tap', async () => await l.getAttribute('data-still') === null); await l.click() }
await ticket(A).waitFor()
await ticket(B).waitFor()
expect(await ticket(A).getAttribute('data-tone') === 'ok', 'a new ticket is grey')
expect(/^\d\d:\d\d$/.test((await ticket(A).locator('[data-testid=ks-timer]').innerText()).trim()), 'the timer reads mm:ss')
expect((await line(A, '卤肉饭').innerText()).includes('2'), 'the line says how many')
expect((await line(A, '卤肉饭').locator('.ks-bit.red').innerText()).includes('少辣'), 'the note is red on its line')
const order = await kitchen.locator('[data-testid=ks-ticket]').evaluateAll(els => els.map(e => e.dataset.no))
expect(order.indexOf(A.public_no) < order.indexOf(B.public_no), `the earlier order first: ${order}`)
const teas = async () => Number(await kitchen.locator('[data-testid=ks-todo] .ks-sum[data-name="冰柠檬茶"] b').innerText().catch(() => '0'))
const tea0 = await until('the bottom bar', async () => { const n = await teas(); return n >= 3 && n })
await shot(kitchen, '01-screen')
step(`the screen fills the display; ${A.public_no} first, its rice ×2 with 少辣 in red; the bottom bar counts the lemon teas (${tea0})`)

// ---- a station: only its own lines ----
await kitchen.click('[data-testid=ks-stations] button:has-text("饮品台")')
await until('the drinks lines only', async () => await ticket(A).locator('.ks-line').count() === 1)
await line(A, '冰柠檬茶').waitFor()
await shot(kitchen, '01b-drinks')
await kitchen.click('[data-testid=ks-stations] [data-station=all]')
await until('all lines again', async () => await ticket(A).locator('.ks-line').count() === 3)
step('the drinks station shows only the tea of the order; 全部 shows its three lines')

// ---- a tap on a line: done; again: back ----
await ksTurnTo(kitchen, ticket(A))
await line(A, '冰柠檬茶').click()
await ticket(A).locator('.ks-line[data-name="冰柠檬茶"][data-status=ready]').waitFor()
await until('the bottom bar to count one less', async () => await teas() === tea0 - 1)
const board = async () => (await api(kitchen, 'GET', `/kitchen/branches/${bid}/board`)).orders
const tea = (await board()).find(o => o.id === A.id).items.find(i => i.name === '冰柠檬茶')
expect(tea.prep_status === 'ready', 'the server has the tea done')
await tap(line(A, '冰柠檬茶'))
await ticket(A).locator('.ks-line[data-name="冰柠檬茶"]:not([data-status=ready])').waitFor()   // back to cooking
step('a tap on the tea marks it done (the bottom bar counts one less); a second tap takes it back')

// ---- the line's menu: a long press opens it and marks nothing; 开始做 ----
const rice = line(A, '卤肉饭')
const rb = await rice.boundingBox()
await kitchen.mouse.move(rb.x + rb.width / 3, rb.y + rb.height / 2)
await kitchen.mouse.down()
await kitchen.waitForTimeout(800)
await kitchen.mouse.up()
await kitchen.locator('[data-testid=ks-menu] [data-act=start]').waitFor()
expect(await rice.getAttribute('data-status') === 'pending', 'a long press marks nothing')
await shot(kitchen, '02-menu')
await kitchen.click('[data-testid=ks-menu] [data-act=start]')
await ticket(A).locator('.ks-line[data-name="卤肉饭"][data-status=preparing]').waitFor()
step('a long press on the rice opened its menu without marking it; 开始做 started it')

await tap(line(A, '冰柠檬茶'))
await ticket(A).locator('.ks-line[data-name="冰柠檬茶"][data-status=ready]').waitFor()
await line(A, '冰柠檬茶').locator('[data-act=line-more]').click()
await kitchen.click('[data-testid=ks-menu] [data-act=undo]')
await ticket(A).locator('.ks-line[data-name="冰柠檬茶"]:not([data-status=ready])').waitFor()   // back to cooking
step('the menu of a done line takes it back')

// ---- 做好 under the ticket: every line at once; 撤回 for a moment; then it leaves ----
await ticket(A).locator('[data-act=ticket-ready]').click()
await ticket(A).locator('[data-act=ticket-undo]').waitFor()
expect(await ticket(A).getAttribute('data-tone') === 'done', 'a done ticket is green')
const lines = (await board()).find(o => o.id === A.id).items.filter(i => i.needs_prep)
expect(lines.every(i => i.prep_status === 'ready'), `all lines done on the server: ${lines.map(i => i.prep_status)}`)
await shot(kitchen, '03-done')
await ticket(A).locator('[data-act=ticket-undo]').click()
await ticket(A).locator('[data-act=ticket-ready]').waitFor()
await until('taking it back opens every line again', async () => await ticket(A).locator('.ks-line[data-status=ready]').count() === 0)
await ticket(A).locator('[data-act=ticket-ready]').click()
await ticket(A).waitFor({ state: 'detached', timeout: 8000 })
step(`做好 under ${A.public_no} marked its three lines at once, turned green, came back with 撤回, and left 3 seconds after the second 做好`)

// ---- two quick taps in the same place: the second does not take the first back (review 1184f67 F32-1) ----
const T = await place([{ item_id: item('卤肉饭'), qty: 1 }, { item_id: item('冰柠檬茶'), qty: 1 }], '双')
await ksTurnTo(kitchen, ticket(T))
const twice = async (loc, changed) => {
  const b = await loc.boundingBox(), x = b.x + b.width / 3, y = b.y + b.height / 2
  await kitchen.mouse.click(x, y)
  await changed.waitFor()
  await kitchen.mouse.click(x, y)
  await kitchen.waitForTimeout(700)
}
const undone = async (o) => (await board()).find(x => x.id === o.id).manifest_version
const v0 = await undone(T)
await twice(line(T, '冰柠檬茶'), ticket(T).locator('.ks-line[data-name="冰柠檬茶"][data-status=ready]'))
expect(await line(T, '冰柠檬茶').getAttribute('data-status') === 'ready', 'the tea stays made')
await twice(ticket(T).locator('[data-act=ticket-ready]'), ticket(T).locator('[data-act=ticket-undo]'))
expect((await board()).find(x => x.id === T.id).items.every(i => i.prep_status === 'ready') && await undone(T) === v0, 'the whole ticket stays made, nothing was taken back')
await ticket(T).waitFor({ state: 'detached', timeout: 8000 })
step(`two quick taps on a line and on 做好 of ${T.public_no}: made, and not taken back by the second`)

// ---- the settings: big type, three columns, dark, two taps; kept on reload ----
const cols = () => kitchen.locator('.ks-board').evaluate(e => getComputedStyle(e).columnCount)
await kitchen.click('[data-testid=ks-set]')
await kitchen.locator('[data-testid=ks-settings]').waitFor()
await kitchen.click('[data-testid=ks-settings] [data-set=font] [data-v=m]')
await kitchen.waitForTimeout(300)
const before = await cols()
await kitchen.click('[data-testid=ks-settings] [data-set=font] [data-v=xl]')
await kitchen.click('[data-testid=ks-settings] [data-set=theme] [data-v=dark]')
await kitchen.click('[data-testid=ks-settings] [data-set=taps] [data-v="2"]')
await shot(kitchen, '04-settings')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
expect(Number(await cols()) < Number(before), `big type takes fewer columns: ${before} → ${await cols()}`)
const after = await cols()
await kitchen.reload()
await ticket(B).waitFor()
expect(await screen.evaluate(e => e.classList.contains('dark') && e.classList.contains('f-xl')), 'dark and big type kept on the device')
await ksTurnTo(kitchen, ticket(B))
await line(B, '冰柠檬茶').click()
await ticket(B).locator('.ks-line[data-name="冰柠檬茶"][data-status=preparing]').waitFor()
await tap(line(B, '冰柠檬茶'))
await ticket(B).waitFor({ state: 'detached', timeout: 8000 })
await kitchen.click('[data-testid=ks-set]')
await kitchen.click('[data-testid=ks-settings] [data-set=font] [data-v=l]')
await kitchen.click('[data-testid=ks-settings] [data-set=theme] [data-v=light]')
await kitchen.click('[data-testid=ks-settings] [data-set=taps] [data-v="1"]')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
step(`small type ${before} columns, big type ${after}; dark and two taps kept after a reload; two taps on ${B.public_no}'s tea: started, then done`)

// ---- a full screen turns pages; a rush comes first with a line on top ----
const more = []
for (let i = 0; i < 8; i++) more.push(await place([{ item_id: item('卤肉饭'), qty: 1 }, { item_id: item('盐酥鸡'), qty: 1 }, { item_id: item('珍珠奶茶'), qty: 1 }]))
await kitchen.setViewportSize({ width: 900, height: 620 })
const last = more[more.length - 1]
await ticket(last).waitFor()
// a good lit up: its tickets may be on other pages, so the pages can still be turned (review 1184f67 F32-19)
await kitchen.click('[data-testid=ks-todo] .ks-sum[data-name="卤肉饭"]')
await kitchen.locator('[data-testid=ks-hl]').waitFor()
await kitchen.locator('[data-testid=ks-next]').waitFor()
await shot(kitchen, '04b-lit-pages')
await kitchen.click('[data-testid=ks-hl-clear]')
// an order that came while the summary was open: its number turns to the page it is on (F32-2)
await kitchen.click('[data-testid=ks-day]')
more.push(await place([{ item_id: item('卤肉饭'), qty: 1 }], '后'))
const late = more[more.length - 1]
await kitchen.locator(`[data-testid=ks-day-card][data-name="卤肉饭"] [data-act=day-go][data-order="${late.id}"]`).click()
await until(`${late.public_no} flashes`, async () => /flash/.test(await ticket(late).getAttribute('class').catch(() => '') ?? ''))
const lp = await ticket(late).getAttribute('data-page')
expect(lp !== '0' && lp === await kitchen.locator('.ks-board').getAttribute('data-page'), `turned to page ${lp} where it is, not to ${await kitchen.locator('.ks-board').getAttribute('data-page')}`)
for (let i = 0; i < 20 && await kitchen.locator('[data-testid=ks-prev]').count(); i++) { await kitchen.click('[data-testid=ks-prev]'); await kitchen.waitForTimeout(300) }
await until('a second page', async () => (await ticket(last).getAttribute('data-page')) !== '0' && await kitchen.locator('[data-testid=ks-next]').count())
const pg = (await kitchen.locator('[data-testid=ks-page]').innerText()).match(/(\d+)\s*\/\s*(\d+)/)
expect(pg && Number(pg[2]) >= 2, `the bottom bar says which page: ${pg}`)
await shot(kitchen, '05-page-1')
await ksTurnTo(kitchen, ticket(last))
expect(await kitchen.locator('.ks-board').getAttribute('data-page') !== '0', 'turned to a later page')
await shot(kitchen, '06-page-2')
await until('back on the first page', async () => {
  if ((await kitchen.locator('.ks-board').getAttribute('data-page')) === '0') return true
  await kitchen.click('[data-testid=ks-prev]'); await kitchen.waitForTimeout(300)
})
// a cancelled order another script left (order-hints, follow-gift…) stays first for its 10 minutes (KS15): 知道了 on each
for (let i = 0; i < 20 && await kitchen.locator('[data-testid=ks-cancel-alert] button').count(); i++) {
  await kitchen.locator('[data-testid=ks-cancel-alert] button').first().click()
}
const pr = last.items.find(i => i.name === '卤肉饭')
await api(desk, 'POST', `/merchant/order-items/${pr.id}/rush`, {})
await kitchen.locator('[data-testid=ks-rush-alert]').first().waitFor({ timeout: 15000 })
await until('the rushed ticket first', async () => (await kitchen.locator('[data-testid=ks-ticket]').first().getAttribute('data-no')) === last.public_no, 15000)
await ticket(last).locator('[data-testid=ks-rush-flag]').waitFor()
// (which page a ticket is on is measured some frames after they changed places)
await until('the rush on the first page', async () => (await ticket(last).getAttribute('data-page')) === '0')
await shot(kitchen, '07-rush')
step(`8 more orders made a second page (第 1/N 页, turned there and back); the desk rushed ${last.public_no}: a line on top and its ticket first`)

// ---- it fits a TV, an iPad and a phone, without scrolling the page sideways ----
for (const [name, w, h] of [['tv', 1920, 1080], ['ipad', 1024, 768], ['phone', 390, 844]]) {
  await kitchen.setViewportSize({ width: w, height: h })
  await kitchen.waitForTimeout(500)
  const fit = await kitchen.evaluate(() => ({ w: document.documentElement.scrollWidth, h: document.documentElement.scrollHeight, iw: innerWidth, ih: innerHeight }))
  expect(fit.w <= fit.iw && fit.h <= fit.ih, `${name}: the page does not scroll (${JSON.stringify(fit)})`)
  const top = await kitchen.locator('[data-testid=ks-top]').boundingBox()
  expect(top.width <= w + 1, `${name}: the top bar fits`)
  await shot(kitchen, `08-${name}`)
}
// on the phone the tickets are one column: a number in the summary scrolls to its ticket (review 1184f67 F32-12)
await kitchen.click('[data-testid=ks-day]')
await kitchen.locator(`[data-testid=ks-day-card][data-name="卤肉饭"] [data-act=day-go][data-order="${late.id}"]`).click()
await until('the ticket in view', async () => {
  const b = await ticket(late).boundingBox().catch(() => null)
  return b && b.y >= 0 && b.y < 700
})
await shot(kitchen, '08b-phone-jump')
step(`a number in 汇总 turned to the page of ${late.public_no}, which came while it was open, and on a phone scrolled to it; with a good lit up the pages still turn`)
step('it fits 1920×1080, 1024×768 and 390×844 with no page scroll')

// ---- leave the board as it was: the rest done ----
const finish = async (list) => {
  for (const o of list) {
    const now = (await board()).find(x => x.id === o.id)
    const open = now?.items.filter(i => i.needs_prep && i.prep_status !== 'ready').map(i => i.id) ?? []
    if (open.length) await api(kitchen, 'POST', `/kitchen/orders/${o.id}/ready-lines?via=board`, { items: open, manifest_version: now.manifest_version })
  }
}
await finish(more)

// ======== second batch ========
await kitchen.setViewportSize({ width: 1920, height: 1080 })
for (let i = 0; i < 20 && await kitchen.locator('[data-testid=ks-cancel-alert] button').count(); i++) {
  await kitchen.locator('[data-testid=ks-cancel-alert] button').first().click()
}
const C = await place([{ item_id: item('盐酥鸡'), qty: 2 }, { item_id: item('卤肉饭'), qty: 1 }, { item_id: item('冰柠檬茶'), qty: 1 }], '周')
const D = await place([{ item_id: item('卤肉饭'), qty: 1 }], '吴')
const E = await place([{ item_id: item('冰柠檬茶'), qty: 1 }], '郑')
await ticket(E).waitFor()

// ---- a station: the ticket says what else the order has, and where (KS2) ----
await kitchen.click('[data-testid=ks-stations] button:has-text("炸台")')
await until('the fryer sees only the chicken of C', async () => await ticket(C).locator('.ks-line').count() === 1)
const also = await ticket(C).locator('[data-testid=ks-also]').innerText()
expect(/同单还有/.test(also) && also.includes('卤肉饭') && also.includes('冰柠檬茶') && also.includes('热厨'), `同单还有 names the rest and its station: ${also}`)
expect(!(await ticket(E).count()), 'a ticket with nothing for the fryer is not on its screen')
await shot(kitchen, '09-station-also')
await kitchen.click('[data-testid=ks-stations] [data-station=all]')
await until('all lines again', async () => await ticket(C).locator('.ks-line').count() === 3)
expect(!(await ticket(C).locator('[data-testid=ks-also]').count()), 'on 全部 nothing else to say')
step(`the fryer's screen shows ${C.public_no}'s chicken with "${also.trim()}"; ${E.public_no} (a tea) is not there`)

// ---- the bottom bar lights a good on every ticket (KS19) ----
const riceSum = kitchen.locator('[data-testid=ks-todo] .ks-sum[data-name="卤肉饭"]')
const riceN = Number(await riceSum.locator('b').innerText())
await riceSum.click()
await until('the rice tickets lit', async () => (await ticket(C).getAttribute('class')).includes('lit-on') && (await ticket(D).getAttribute('class')).includes('lit-on'))
expect((await ticket(E).getAttribute('class')).includes('lit-dim'), 'a ticket without rice is dimmed')
expect((await kitchen.locator('[data-testid=ks-hl]').innerText()).includes('卤肉饭'), 'the bar says what is lit')
await ksTurnTo(kitchen, ticket(C))
await shot(kitchen, '10-lit')
await kitchen.click('[data-testid=ks-hl-clear]')
await until('nothing lit', async () => !(await kitchen.locator('.ks-tk.lit-on, .ks-tk.lit-dim').count()))
step(`a tap on 卤肉饭 ${riceN} in the bottom bar lit ${C.public_no} and ${D.public_no} and dimmed ${E.public_no}; 清除 put it out`)

// ---- the summary view: a card a good, a number back to its ticket (KS20) ----
await kitchen.click('[data-testid=ks-day]')
const riceCard = kitchen.locator('[data-testid=ks-day-card][data-name="卤肉饭"]')
await riceCard.waitFor()
expect(Number(await riceCard.locator('[data-testid=ks-day-qty]').innerText()) === riceN, 'the card counts as many rice as the bottom bar')
await shot(kitchen, '11-day')
await riceCard.locator(`[data-act=day-go][data-order="${C.id}"]`).click()
await kitchen.locator('[data-testid=ks-day-view]').waitFor({ state: 'detached' })
await until(`${C.public_no} flashes`, async () => (await ticket(C).getAttribute('class')).includes('flash'))
step(`汇总: 卤肉饭 ${riceN} on its card; ${C.public_no} on it took the screen back to that ticket, flashing`)

// ---- 刚做好: made by mistake, taken back from the list (KS14) ----
await ksTurnTo(kitchen, ticket(D))
await ticket(D).locator('[data-act=ticket-ready]').click()
await ticket(D).waitFor({ state: 'detached', timeout: 8000 })
await kitchen.click('[data-testid=ks-recall]')
const rc = kitchen.locator(`[data-testid=ks-recall-list] .ks-rc-row[data-no="${D.public_no}"]`)
await rc.waitFor()
expect(await kitchen.locator('[data-testid=ks-recall-list] .ks-rc-row').first().getAttribute('data-no') === D.public_no, 'the one made last comes first')
await shot(kitchen, '12-recall')
await rc.locator('[data-act=recall]').click()
await ticket(D).locator('.ks-line[data-name="卤肉饭"]:not([data-status=ready])').waitFor()
step(`${D.public_no} made, gone; 刚做好 lists it first and 拿回来 brings its rice back`)

// ---- 出餐: wait → check and pack → hand over (§10) ----
await kitchen.click('[data-test=tab-out]')
const waitRow = kitchen.locator(`[data-testid=ks-wait-row][data-no="${C.public_no}"]`)
await waitRow.waitFor()
expect((await waitRow.innerText()).includes('缺'), 'the row says what is missing')
expect(await waitRow.locator('.ks-dots i').count() >= 2, 'a dot a station')
await shot(kitchen, '13-out-wait')
await finish([C])
const pack = kitchen.locator(`[data-testid=ks-pack-card][data-k-order="${C.public_no}"]`)
await pack.waitFor()
expect(await pack.locator('[data-act=pack]').isDisabled(), 'not packed before every line is checked')
expect((await pack.locator('[data-testid=ks-x-no]').innerText()).includes(C.public_no), 'the card says the order number under the day\'s')
for (const box of await pack.locator('.ks-xck input').all()) await box.check()
await pack.locator('.ks-xbags .fill').click()
// over to 制作 and back: what was ticked and the bags are still there (review 1184f67 F32-7)
await kitchen.click('[data-test=tab-cook]')
await ticket(E).waitFor()
await kitchen.click('[data-test=tab-out]')
await pack.waitFor()
expect(await pack.locator('.ks-xck input:checked').count() === 3 && await pack.locator('[data-testid=ks-bags]').innerText() === '2', 'the ticks and the bags are kept')
await shot(kitchen, '14-out-pack')
await pack.locator('[data-act=pack]').click()
const hand = kitchen.locator(`[data-testid=ks-hand-card][data-k-order="${C.public_no}"]`)
await hand.waitFor()
expect((await api(kitchen, 'GET', `/kitchen/branches/${bid}/board`)).orders.find(x => x.id === C.id).packing_status === 'packed', 'packed')
await hand.locator('[data-act=handoff]').click()
await hand.waitFor({ state: 'detached', timeout: 8000 })
step(`出餐: ${C.public_no} waited with 缺 and a dot a station, came to 打包核对 once made, packed after its three ticks, handed over from 交出`)
await kitchen.click('[data-test=tab-cook]')

// ---- what a screen does, chosen once (KS1): a fryer's screen, the pass's ----
await kitchen.click('[data-testid=ks-set]')
await kitchen.click('[data-testid=ks-settings] [data-set=kind] [data-v=cook]')
await kitchen.click('[data-testid=ks-settings] [data-set=stations] button:has-text("炸台")')
await shot(kitchen, '15-settings-kind')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
await kitchen.reload()
await kitchen.locator('[data-testid=ks-cook-n]').waitFor()
await until('the station as the title', async () => (await kitchen.locator('[data-testid=ks-title]').innerText()).includes('炸台'))
expect(await screen.evaluate(e => e.classList.contains('dark')), 'a station screen is dark by itself (Q5)')
expect(!(await kitchen.locator('[data-test=tab-out], [data-testid=ks-stations]').count()), 'no tabs and no stations to switch on a station screen')
// a good no station has is on no station's screen: each says that there is one (review 1184f67 F32-15)
const lone = (await board()).find(o => o.id === E.id).items[0]
expect(!(await kitchen.locator('[data-testid=ks-unseen]').count()), 'every good has its station')
await api(kitchen, 'POST', `/kitchen/items/${lone.id}/station`, { station_id: null, reason: 'e2e' })
await until('未分 1', async () => /1/.test(await kitchen.locator('[data-testid=ks-unseen]').innerText().catch(() => '')))
await shot(kitchen, '16-cook')
await api(kitchen, 'POST', `/kitchen/items/${lone.id}/station`, { station_id: lone.station_id, reason: 'e2e' })
await kitchen.locator('[data-testid=ks-unseen]').waitFor({ state: 'detached' })
await kitchen.click('[data-testid=ks-set]')
await kitchen.click('[data-testid=ks-settings] [data-set=kind] [data-v=expo]')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
await kitchen.locator('[data-testid=ks-x-wait]').waitFor()
expect(!(await kitchen.locator('[data-testid=ks-ticket]').count()), 'the pass shows no tickets')
await kitchen.locator('[data-testid=ks-pass-n]').waitFor()
await shot(kitchen, '17-expo')
await kitchen.click('[data-testid=ks-set]')
await kitchen.click('[data-testid=ks-settings] [data-set=kind] [data-v=all]')
await kitchen.click('[data-testid=ks-settings] [data-set=stations] [data-v=all]')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
step('制作屏 for 炸台 kept after a reload: the station as title, dark, nothing to switch; 出餐屏 shows the pass alone; back to 全能屏')

// ---- a phone: the top bar is one line (KS27) ----
await kitchen.setViewportSize({ width: 390, height: 844 })
await kitchen.waitForTimeout(500)
const topH = (await kitchen.locator('[data-testid=ks-top]').boundingBox()).height
expect(topH < 60, `the phone's top bar is one line: ${topH}px`)
await shot(kitchen, '18-phone')
step(`on a phone the top bar is one line (${Math.round(topH)}px)`)

// ======== third batch ========
await kitchen.setViewportSize({ width: 1920, height: 1080 })
// ---- a tablet 12 minutes fast: the timer counts on the server's clock (review 1184f67 F32-8) ----
const fast = await kitchen.context().newPage()
await fast.addInitScript(() => {
  const D = Date, off = 12 * 60000
  window.Date = class extends D { constructor(...a) { if (a.length) super(...a); else super(D.now() + off) } static now() { return D.now() + off } }
})
await fast.goto(BASE + '/kitchen')
const K = await place([{ item_id: item('卤肉饭'), qty: 1 }], '快')
const kt = fast.locator(`[data-testid=ks-ticket][data-no="${K.public_no}"]`)
await kt.waitFor()
const shown = await kt.locator('[data-testid=ks-timer]').innerText()
expect(/^00:/.test(shown) && await kt.getAttribute('data-tone') === 'ok', `a new ticket starts at 00:00 on a tablet 12 minutes fast: ${shown}`)
await fast.close()
step(`on a tablet 12 minutes fast ${K.public_no} starts at ${shown.trim()}, grey`)
// ---- an allergy: that sentence white on red with ⚠, on the ticket, the pass and the summary (KS8, Q7) ----
const F = await place([{ item_id: item('盐酥鸡'), qty: 1, note: '少辣。花生过敏' }, { item_id: item('卤肉饭'), qty: 1 }], '冯')
await ticket(F).waitFor()
await ksTurnTo(kitchen, ticket(F))
const alg = ticket(F).locator('.ks-line[data-name="盐酥鸡"] [data-testid=ks-allergy]')
await alg.waitFor()
expect((await alg.innerText()).includes('⚠') && (await alg.innerText()).includes('花生过敏') && !(await alg.innerText()).includes('少辣'), `only the allergy is marked: ${await alg.innerText()}`)
expect(await alg.evaluate(e => getComputedStyle(e).backgroundColor) === 'rgb(217, 45, 32)', 'white on red')
expect(!(await ticket(F).locator('.ks-line[data-name="卤肉饭"] [data-testid=ks-allergy]').count()), 'nothing on the rice')
await shot(kitchen, '19-allergy')
await kitchen.click('[data-testid=ks-day]')
await kitchen.locator('[data-testid=ks-day-card][data-name="盐酥鸡"] [data-testid=ks-allergy]').waitFor()
await kitchen.click('[data-testid=ks-day]')
step(`${F.public_no}'s note 少辣。花生过敏: 花生过敏 white on red with ⚠, 少辣 as it was, on the ticket and in 汇总`)

// ---- read out loud: off at first; switched on, 试听, then a new order and a rush are said (KS22, Q9) ----
await kitchen.addInitScript(() => {
  window.__said = []
  if (!('speechSynthesis' in window)) {
    window.speechSynthesis = { speak () {}, getVoices () { return [] } }
    window.SpeechSynthesisUtterance = function (text) { this.text = text }
  }
  window.speechSynthesis.speak = u => { if (u.text) window.__said.push(u.text) }
  window.speechSynthesis.getVoices = () => []
})
await kitchen.reload()
await ticket(F).waitFor()
await kitchen.click('[data-testid=ks-set]')
expect(await kitchen.locator('[data-testid=ks-settings] [data-set=voice] [data-v="0"].on').count() === 1, 'off at first')
await kitchen.click('[data-testid=ks-settings] [data-set=voice] [data-v="1"]')
await kitchen.click('[data-testid=ks-settings] [data-act=voice-try]')
await until('试听 said', async () => (await kitchen.evaluate(() => window.__said)).includes('新外卖，12 号'))
await shot(kitchen, '20-voice')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
await kitchen.mouse.click(960, 1050) // a touch of the screen lets it speak
const G = await place([{ item_id: item('卤肉饭'), qty: 1 }], '褚')
await ticket(G).waitFor()
const said = async () => (await kitchen.evaluate(() => window.__said)).join(' | ')
await until('the new order said', async () => /新自取，\S+ 号/.test(await said()))
await api(desk, 'POST', `/merchant/order-items/${G.items[0].id}/rush`, {})
await until('the rush said', async () => /，催单/.test(await said()))
await kitchen.click('[data-testid=ks-set]')
await kitchen.click('[data-testid=ks-settings] [data-set=voice] [data-v="0"]')
await kitchen.click('[data-testid=ks-settings] [data-act=close]')
step(`语音念出来 off at first; on, 试听 says 新外卖，12 号; then “${await said()}”`)

// ---- what changed elsewhere reads just its ticket; after a line cut, all of it (docs/MERCHANT_PERF_DESIGN.md SD14) ----
const asks = []
kitchen.on('request', r => { const u = new URL(r.url()); if (u.pathname.endsWith(`/kitchen/branches/${bid}/board`)) asks.push(u.search || 'all') })
const H = await place([{ item_id: item('卤肉饭'), qty: 1 }, { item_id: item('冰柠檬茶'), qty: 1 }], '沈')
await ksTurnTo(kitchen, ticket(H))
await api(desk, 'POST', `/merchant/order-items/${H.items.find(i => i.name === '卤肉饭').id}/rush`, {})
await ticket(H).locator('[data-testid=ks-rush-flag]').waitFor()
expect(asks.length > 0 && asks.every(q => q === `?ids=${H.id}`), `a new order and its rush read only its ticket: ${asks}`)
asks.length = 0
await kitchen.context().setOffline(true)
const I = await place([{ item_id: item('卤肉饭'), qty: 1 }], '韩')
await kitchen.waitForTimeout(500)
await kitchen.context().setOffline(false)
await ksTurnTo(kitchen, ticket(I))
expect(asks.includes('all'), `once the line is back the whole board is read: ${asks}`)
step(`${H.public_no} placed and rushed: only its ticket read; ${I.public_no} placed while the line was cut: the whole board read again, and it is there`)
await finish([D, E, F, G, H, I, K])

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('kitchen screen e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
