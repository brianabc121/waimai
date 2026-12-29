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
await line(A, '冰柠檬茶').click()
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

await line(A, '冰柠檬茶').click()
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
await line(B, '冰柠檬茶').click()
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
expect(await ticket(last).getAttribute('data-page') === '0', 'the rush is on the first page')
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
step('it fits 1920×1080, 1024×768 and 390×844 with no page scroll')

// ---- leave the board as it was: the rest done ----
for (const o of more) {
  const now = (await board()).find(x => x.id === o.id)
  const open = now?.items.filter(i => i.needs_prep && i.prep_status !== 'ready').map(i => i.id) ?? []
  if (open.length) await api(kitchen, 'POST', `/kitchen/orders/${o.id}/ready-lines?via=board`, { items: open, manifest_version: now.manifest_version })
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('kitchen screen e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
