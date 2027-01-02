// 后厨屏 on boards made up by this script (docs/KITCHEN_SCREEN_DESIGN.md §19,
// what the review of 1184f67 found, F32-4 to F32-29): what the demo data does
// not have and takes long to make (a 拼单, baskets, a booked order, a station
// closed, three pages of late tickets, a first read that hangs). The board
// and the stations are answered here, the screen and the rest are the real
// ones; the store's stream is stood in for, so a board changes when told to.
// kitchen_screen.cjs does the real orders. Every check runs; what failed is
// listed at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/kitchen_board.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 1920, height: 1080 }, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const errors = [], bad = []
const check = async (what, fn) => {
  try { await fn(); console.log('✓ ' + what) } catch (e) { bad.push(what); console.log(`✗ ${what}\n    ${String(e.message).split('\n').slice(0, 14).join('\n    ')}`) }
}
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const until = async (what, fn, ms = 5000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error(`waited for ${what}`)
    await new Promise(r => setTimeout(r, 100))
  }
}

// ---- the boards ----
const FRY = 901, HOT = 902, OLD = 903
const stations = [{ id: FRY, name: '炸台', name_en: 'Fryer', active: true }, { id: HOT, name: '热厨', name_en: 'Hot', active: true }, { id: OLD, name: '冷台', name_en: 'Cold', active: false }]
const ago = (min) => new Date(Date.now() - min * 60000).toISOString()
let lid = 9000
const line = (name, more = {}) => ({ id: ++lid, item_id: 1, name, name_en: '', qty: 1, unit_price: 0, line_total: 0, options: [], note: '', note_tags: [], needs_prep: true,
  prep_status: 'pending', station_id: FRY, station_name: '', batch_seq: 1, batch_source: '', served_at: null, basket: 1, batch_at: ago(1), kitchen_at: ago(1), rush_at: null, ...more })
const made = { prep_status: 'ready', ready_at: ago(0) }
const can = (name) => line(name, { needs_prep: false, prep_status: 'ready', station_id: null })
const order = (n, items, more = {}) => ({ id: 90000 + n, public_no: `T${n}`, day_seq: n, seq_today: true, kind: 'goods', service_type: 'pickup', timezone: 'Asia/Manila', customer_name: '',
  acceptance_status: 'accepted', packing_status: 'waiting_items', fulfillment_status: 'none', payment_status: 'paid', note: '', note_tags: [], batches: [], voids: [],
  created_at: ago(1), accepted_at: ago(1), release_at: null, scheduled_for: null, manifest_version: 1, version: 1, items, ...more })
const table = (n, name, items, more = {}) => order(n, items, { service_type: 'dine_in', table_name: name, packing_status: 'none', ...more })
let board = [], hang = null, deny = null
const set = { kind: 'all', font: 'l', cols: 0, theme: 'light', names: 'one', taps: 1, fresh: true, rush: true, void: true, voice: true }

const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await page.goto(BASE + '/login?next=/work')
await page.fill('input[autocomplete=username]', 'kitchen1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = await page.evaluate(async () => (await (await fetch('/api/v1/auth/me')).json()).roles[0].branch_id)
const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
await page.route(u => u.pathname.endsWith(`/kitchen/branches/${bid}/board`), async (route) => {
  if (hang) await hang
  await json(route, { orders: board, target_minutes: 15, riders_in: [] })
})
await page.route(u => u.pathname.endsWith(`/merchant/branches/${bid}/stations`), route => json(route, { stations }))
await page.route(u => /\/kitchen\/(items|orders|voids)\//.test(u.pathname), route => deny === 'line' ? route.abort() : json(route, { error: deny ?? { code: 'NOT_FOUND', message: 'resource not found' } }, 409))
await page.addInitScript(() => {
  window.__said = []
  window.SpeechSynthesisUtterance = function (text) { this.text = text }
  Object.defineProperty(window, 'speechSynthesis', { value: { speak: u => { if (u.text) window.__said.push(u.text) }, getVoices: () => [], cancel () {} } })
  window.__es = []
  window.EventSource = class extends EventTarget {
    constructor () { super(); this.readyState = 1; window.__es.push(this); setTimeout(() => this.onopen?.(new Event('open')), 0) }
    close () { this.readyState = 2 }
  }
  Object.assign(window.EventSource, { CONNECTING: 0, OPEN: 1, CLOSED: 2 })
})
// A read is the board and the stations: the screen shows, and says, what is new once it has both (seen on a
// busy machine: the stations came after the board, and nothing was said yet)
const whole = () => Promise.all(['/board', '/stations'].map(x => page.waitForResponse(r => new URL(r.url()).pathname.endsWith(x))))
// open: this screen, as set, on a board; told: the board as it then is
async function open (more, pick, orders) {
  board = orders
  await page.goto(BASE + '/work')
  await page.evaluate(([s, k, p]) => { localStorage.setItem('ks-set', s); localStorage.setItem(k, p) }, [JSON.stringify({ ...set, ...more }), `kds-station-${bid}`, JSON.stringify(pick)])
  const read = hang ? null : whole()
  await page.goto(BASE + '/kitchen')
  await page.locator('[data-testid=kitchen-screen]').waitFor()
  await read
  if (!hang) await page.waitForTimeout(400)
  await page.click('.ks-clock') // a touch lets it speak; the clock does nothing else
}
async function told (orders) {
  board = orders
  const read = whole()
  await page.evaluate(() => { for (const e of window.__es) e.dispatchEvent(new MessageEvent('refresh', { data: '{}' })) })
  await read
  await page.waitForTimeout(300)
}
const said = () => page.evaluate(() => window.__said.splice(0))
const same = (got, want) => expect(JSON.stringify(got) === JSON.stringify(want), `${JSON.stringify(got)}, not ${JSON.stringify(want)}`)
const ticket = (o) => page.locator(`[data-testid=ks-ticket][data-id="${o.id}"]`)
const alerts = async (id) => (await page.locator(`[data-testid=${id}]`).allInnerTexts()).map(x => x.replace(/\s+/g, ' '))
const shot = (name) => page.screenshot({ path: `${SHOTS}/kb-${name}.png` })

// ---- what is told out loud ----
const t5 = table(1, '5', [line('盐酥鸡')]), b12 = order(12, [line('盐酥鸡')]), h3 = order(3, [line('牛肉面', { station_id: HOT, rush_at: ago(9) })])
await check('a table\'s second round, an add-on and an order sent back are said; an order of cans only too (F32-4, F32-16)', async () => {
  await open({}, 'all', [t5, b12])
  await said()
  const round2 = { ...t5, items: [{ ...t5.items[0], ...made, served_at: ago(0) }, line('卤肉饭', { batch_seq: 2 })] }
  await told([round2, b12])
  same(await said(), ['新堂食，5 号桌'])
  const more = { ...b12, items: [...b12.items, line('鸡腿', { batch_seq: 2 })] }
  await told([round2, more])
  same(await said(), ['12 号，加单'])
  await told([round2, { ...more, sent_back: { to: 'kitchen', at: ago(0), by: '阿强', dishes: [] } }])
  same(await said(), ['12 号，退回重做'])
  await told([round2, more, order(18, [can('可乐'), can('雪碧')], { packing_status: 'ready_to_pack' })])
  same(await said(), ['新自取，18 号'])
})
await check('another station picked says nothing of what was there (F32-3)', async () => {
  await open({}, [FRY], [b12, h3])
  await said()
  await told([b12, h3])
  await page.click('[data-testid=ks-stations] button:has-text("热厨")')
  await ticket(h3).waitFor()
  await told([b12, { ...h3 }])
  same([await said(), await alerts('ks-rush-alert')], [[], []])
})

// ---- voids and cancelled orders ----
const noodle = (station_id) => ({ id: 70 + station_id, item_id: 1, batch_seq: 1, name: station_id === HOT ? '牛肉面' : '盐酥鸡', qty: 1, reason: '不要了', needs_ack: true, ack_at: null, station_id, at: ago(0) })
await check('a station\'s screen says its own voids only, and rings for nothing it does not show (F32-6)', async () => {
  await open({ kind: 'cook' }, [FRY], [b12, h3])
  await said()
  await told([b12, { ...h3, voids: [noodle(HOT)] }])
  same([await alerts('k-void-alert'), await said()], [[], []])
  await told([{ ...b12, voids: [noodle(FRY)] }, { ...h3, acceptance_status: 'cancelled', closed_at: ago(0) }])
  const [a] = await alerts('k-void-alert')
  expect(/盐酥鸡/.test(a), `its own: ${a}`)
  same([await alerts('ks-cancel-alert'), await said()], [[], ['12 号，退货']])
})
await check('a pass that was the fryer\'s screen before says every cancelled order, a table by its name, cans too (F32-5, F32-17, F32-22)', async () => {
  const a3 = table(23, 'A3', [line('牛肉面', { station_id: HOT })]), cans = order(18, [can('可乐')], { packing_status: 'ready_to_pack' })
  await open({ kind: 'expo' }, [FRY], [a3, cans])
  await said()
  const off = { acceptance_status: 'cancelled', closed_at: ago(0) }
  await told([{ ...a3, ...off }, { ...cans, ...off }])
  const list = (await alerts('ks-cancel-alert')).join(' | ')
  expect(/桌 ?A3/.test(list) && /#18/.test(list) && !/#23/.test(list), list)
  same((await said()).length, 2)
})

// ---- the pass ----
await check('the cards of the pass: 拼单, when it is for, the order\'s number, baskets, a round\'s note, 催 and the plain name (F32-10, F32-13, F32-14, F32-29)', async () => {
  const run = { run_no: 7, scheduled_for: '2027-01-02T09:30:00Z' }
  const pack = order(31, [line('卤肉饭', { ...made }), line('冰茶', { ...made, basket: 2, batch_seq: 2, round_tags: ['分开装'] })], { ...run, packing_status: 'ready_to_pack' })
  const hand = order(32, [line('卤肉饭', made)], { ...run, run_no: 8, packing_status: 'packed', bags: 1 })
  const slow = table(4, '4', [line('青菜', made)]), six = table(6, '6', [line('酸辣汤', { ...made, rush_at: ago(5), base_name: '大份' })])
  await open({ kind: 'expo' }, 'all', [pack, hand, slow, six])
  for (const [id, no, seq, pub] of [['ks-pack-card', '拼单 07', '#31', 'T31'], ['ks-hand-card', '拼单 08', '#32', 'T32']]) {
    const s = (await page.locator(`[data-testid=${id}]`).innerText()).replace(/\s+/g, ' ')
    for (const x of [no, seq, pub, '17:30']) expect(s.includes(x), `${id} says ${x}: ${s}`)
  }
  const rows = (await page.locator('[data-testid=ks-pack-card] .ks-xck').allInnerTexts()).map(x => x.replace(/\s+/g, ' '))
  expect(/篮1/.test(rows[0]) && /篮2/.test(rows[1]) && /分开装/.test(rows[1]), rows.join(' | '))
  same(await page.locator('[data-testid=ks-serve-card]').evaluateAll(els => els.map(e => e.dataset.table)), ['6', '4'])
  const soup = await page.locator('[data-testid=ks-serve-card][data-table="6"]').innerText()
  expect(/催/.test(soup) && /大份/.test(soup), soup)
  await shot('pass')
})

// ---- the tickets ----
await check('超时 goes on to every page with a late ticket, then round again (F32-18)', async () => {
  const late = Array.from({ length: 12 }, (_, i) => order(40 + i, [1, 2, 3, 4, 5, 6].map(x => line(`商品${x}`)), { accepted_at: ago(60 - i) }))
  await page.setViewportSize({ width: 900, height: 700 })
  await open({}, 'all', late)
  const pages = Number((await page.locator('[data-testid=ks-page]').innerText()).match(/\/\s*(\d+)/)[1]), seen = []
  expect(pages >= 3, `three pages: ${pages}`)
  for (let i = 0; i <= pages; i++) { seen.push(Number(await page.locator('.ks-board').getAttribute('data-page'))); await page.click('[data-testid=ks-late]'); await page.waitForTimeout(150) }
  same(seen, [...Array(pages).keys(), 0])
  await page.setViewportSize({ width: 1920, height: 1080 })
})
await check('an order accepted after it was due to start is not late as it appears (F32-9)', async () => {
  const o = order(33, [line('盐酥鸡')], { release_at: ago(16), accepted_at: ago(0), scheduled_for: ago(-14) })
  await open({}, 'all', [o])
  same([await ticket(o).getAttribute('data-tone'), (await ticket(o).locator('[data-testid=ks-timer]').innerText()).slice(0, 3)], ['ok', '00:'])
})
await check('a ticket whose last line went to another station just leaves, it is not shown as made (F32-21)', async () => {
  const o = order(8, [line('盐酥鸡')])
  await open({ kind: 'cook' }, [FRY], [o, b12])
  await ticket(o).waitFor()
  await told([{ ...o, items: [{ ...o.items[0], station_id: HOT }] }, b12])
  same(await ticket(o).count(), 0)
})
await check('汇总 keeps the goods of a round with an allergy apart (F32-10)', async () => {
  await open({}, 'all', [table(3, '3', [line('卤肉饭', { qty: 2, round_tags: ['花生过敏'] })]), order(5, [line('卤肉饭', { qty: 3 })])])
  await page.click('[data-testid=ks-day]')
  const rows = (await page.locator('[data-testid=ks-day-card] .ks-dr').allInnerTexts()).map(x => x.replace(/\s+/g, ' ').trim())
  expect(rows.length === 2 && rows.some(r => /花生过敏/.test(r) && /桌 ?3/.test(r)), rows.join(' | '))
  await shot('day')
})
await check('the goods that do not fit in the bottom bar can be reached; 同单还有 says its ticket when it starts a column (F32-24, F32-26)', async () => {
  const many = Array.from({ length: 24 }, (_, i) => line(`待做商品${i + 1}`))
  await open({}, [FRY], [order(6, [...many, line('牛肉面', { station_id: HOT })])])
  const bar = page.locator('[data-testid=ks-todo]')
  const [wide, seen, over] = await bar.evaluate(e => [e.scrollWidth, e.clientWidth, getComputedStyle(e).overflowX])
  expect(wide > seen && over === 'auto', `${wide} wide in ${seen}, overflow ${over}`)
  const label = await page.locator('[data-testid=ks-also]').evaluate(e => { e.setAttribute('data-cont', ''); const s = getComputedStyle(e, '::before'); return [s.content, getComputedStyle(e).position] })
  expect(/#6/.test(label[0]) && label[1] === 'relative', label.join(' '))
})

// ---- the rest ----
await check('a closed station still picked is in the settings, and can be taken out (F32-27)', async () => {
  await open({ kind: 'cook' }, [OLD], [b12])
  await page.click('[data-testid=ks-set]')
  const old = page.locator(`[data-set=stations] [data-v="${OLD}"]`)
  expect(/冷台.*已停用/.test(await old.innerText({ timeout: 2000 })) && /on/.test(await old.getAttribute('class')), 'listed as closed, and on')
  await shot('settings')
  await page.click(`[data-set=stations] [data-v="${HOT}"]`)
  await old.click()
  same([await old.count(), await page.evaluate(k => localStorage.getItem(k), `kds-station-${bid}`)], [0, `[${HOT}]`])
})
await check('why a tap did not go through is said in the screen\'s language (F32-28)', async () => {
  await open({}, 'all', [b12])
  for (const [why, want] of [[{ code: 'INVALID_STATE', message: 'the order is already packed' }, '刚变过'], ['line', '网络断了'], [{ code: 'TEAPOT', message: 'short and stout' }, '没成功（TEAPOT）']]) {
    deny = why
    const read = whole() // after a tap the screen reads again, and takes the next one then
    await ticket(b12).locator('.ks-line').click()
    await until(`${want}`, async () => (await alerts('k-error')).join('').includes(want))
    await read
    await page.waitForTimeout(300)
  }
  deny = null
})
await check('while the first read is on its way the screen does not say that there is nothing (F32-23)', async () => {
  for (const [kind, empty] of [['all', '[data-testid=ks-empty]'], ['expo', '.ks-xe']]) {
    let go
    hang = new Promise(r => { go = r })
    await open({ kind }, 'all', [])
    await page.waitForTimeout(500)
    const early = await page.locator(empty).count()
    hang = null; go()
    await page.locator(empty).first().waitFor({ timeout: 5000 })
    same(early, 0)
  }
})

if (errors.length) bad.push('page errors:\n' + errors.join('\n'))
await browser.close()
if (bad.length) throw new Error(`${bad.length} failed:\n${bad.join('\n')}`)
console.log('kitchen board e2e passed')
})().catch(e => { console.error(e.message); process.exit(1) })
