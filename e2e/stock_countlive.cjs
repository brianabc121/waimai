// 营业中盘点 (docs/INVENTORY_DESIGN.md §10, 27.18; brian chose Q1–Q7 A on
// 2026-12-13), in a real browser, with a merchant made through the
// platform's API. 鲜奶 is kept in 吧台冰箱 and 后仓, 红茶叶 in 吧台冰箱,
// 杯子 in 后仓. 阿明 writes off 500 g of 红茶叶 on the workbench, over the
// ₱1.00 line, so it waits. The owner starts 营业中 on the computer's cards:
// 开盘前看一眼 names the waste waiting; 红茶叶's line says 含 BS 待批 −500 g
// and 待批报损 500 g; 鲜奶 is two lines tagged 分处, each saying where else
// it is; 吧台冰箱 1,000 ml, then 后仓 1,800 ml make the line 2,800 ml, 200 ml
// short; 红茶叶 500 g is no difference. On 核对 the waste waiting has its
// column, 鲜奶 its places. Posted; the waste approved. The overview: 上次盘点
// 今天 for both, 杯子 没盘过 and alone under 超过 30 天没盘. 轮着盘 turned on
// for a sheet of all three, 3 days: 今天 1 样, the one never counted. 营业中
// counted again (鲜奶 2,700 ml); 理论 vs 实际 每样按最近两次盘点: 鲜奶 100 ml
// unexplained between its two counts, 红茶叶 the 500 g written off.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_countlive.cjs   (needs seed data)
const { chromium } = require('playwright')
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
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'kcl-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
async function until(what, fn, ms = 10000) {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2ecl${tag}`
const MING = `e2eclm${tag}`
const SHEET = `营业中 ${tag}`
const TURN = `轮着盘 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant; the owner turns stock on (wastes over ₱1.00 wait), adds 阿明 ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 营业中盘点 ${tag}`, branch_name: '总店', slug: `e2ecl-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => localStorage.setItem('kc.grid', 'cards'))
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on, wastes over ₱1.00 wait'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5, waste_approve: 100 }), 'stock on, wastes over ₱1.00 wait: settings')
const mingID = must(await api(owner, 'POST', `${base}/staff`, { username: MING, password: 'demo1234', display_name: '阿明', role: 'staff' }), '阿明').id
must(await api(owner, 'PATCH', `${base}/staff/${mingID}`, { stock_acts: ['view', 'waste', 'count'] }), '阿明 writes off and counts')
const place = {}
for (const p of ['吧台冰箱', '后仓']) place[p] = must(await api(owner, 'POST', `${base}/stock/places`, { name: p }), p).id
const item = {}
for (const [name, cls, unit, where] of [['鲜奶', 'raw', 'ml', ['吧台冰箱', '后仓']], ['红茶叶', 'raw', 'g', ['吧台冰箱']], ['杯子', 'pack', '个', ['后仓']]]) {
  item[name] = must(await api(owner, 'POST', `${base}/stock/items`, { class: cls, name: `${name} ${tag}`, unit, units: [],
    places: where.map(p => place[p]) }), name).id
}
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [
  { stock_item_id: item['鲜奶'], unit_qty: 3000 * M, amount: 28500 },
  { stock_item_id: item['红茶叶'], unit_qty: 1000 * M, amount: 120000 },
  { stock_item_id: item['杯子'], unit_qty: 500 * M, amount: 5000 }] }), 'goods in')
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: SHEET, item_ids: [item['鲜奶'], item['红茶叶']],
  blind: false, auto_post: false }), 'the sheet')
const level = async (name) => must(await api(owner, 'GET', `${base}/stock`), 'the overview').items.find(x => x.id === item[name]).level
step(`鲜奶 3,000 ml (吧台冰箱 and 后仓), 红茶叶 1,000 g at ₱1,200.00, 杯子 500; ${SHEET} counts 鲜奶 and 红茶叶`)

// ---- 阿明 writes off 500 g of 红茶叶 on the workbench: it waits ----
const ming = await open({ width: 390, height: 844 })
await login(ming, MING, '?next=/work')
await ming.waitForURL('**/work**')
const reasons = must(await api(ming, 'GET', `/work/branches/${bid}/stock/waste-reasons`), 'the reasons').reasons
const waste = must(await api(ming, 'POST', `/work/branches/${bid}/stock/wastes`, { reason_id: reasons.find(r => r.code === 'botched').id,
  lines: [{ stock_item_id: item['红茶叶'], unit_qty: 500 * M }] }), 'the waste')
expect(waste.status, 'waiting', 'over ₱1.00, the waste waits')
const BS = waste.no
expect((await level('红茶叶')).qty, 1000 * M, 'a waste waiting is not off the book')
await ming.context().close()
step(`阿明 wrote off 500 g of 红茶叶 (${BS}): waiting to be approved, the book still 1,000 g`)

// ---- the owner starts 营业中 on the computer's cards ----
await owner.goto(BASE + '/merchant/stock/count')
await owner.locator(`${tid('count-sheets')} [data-sheet="${SHEET}"] [data-act=start]`).click()
const run = owner.locator(tid('count-run'))
const row = (name, where) => run.locator(`[data-stock="${name} ${tag}"]${where ? `[data-part="${where}"]` : ''}`)
await row('红茶叶').waitFor()
const cut = run.locator(`${tid('count-cut')}[data-kind=waste]`)
ok((await cut.innerText()).includes(BS) && (await cut.innerText()).includes('报损等批'), '开盘前看一眼 names the waste waiting: ' + await cut.innerText())
ok((await run.locator(tid('count-cutoff')).innerText()).includes('先录单，再动货'), 'how to count while open')
const hint = row('红茶叶').locator(`${tid('count-hint')}[data-kind=waste]`)
ok((await hint.innerText()).includes(`含 ${BS} 待批 −500`), '红茶叶 says the waste waiting: ' + await hint.innerText())
ok((await row('红茶叶').locator(tid('count-waiting')).innerText()).includes('待批报损 500'), '红茶叶: taken off what there should be')
expect(await run.locator(`[data-stock="鲜奶 ${tag}"]`).count(), 2, '鲜奶 one line a place')
for (const [here, there] of [['吧台冰箱', '后仓'], ['后仓', '吧台冰箱']]) {
  ok((await row('鲜奶', here).innerText()).includes('分处'), `鲜奶 in ${here} tagged 分处`)
  ok((await row('鲜奶', here).locator(tid('count-also')).innerText()).includes(`还放在：${there}（还没数）`), `鲜奶 in ${here} says ${there}`)
  ok((await row('鲜奶', here).locator(tid('count-book')).innerText()).includes('各处合计账面'), `鲜奶 in ${here}: the book of all places`)
}
await shot(owner, 'kcl01-cutoff')
const countID = must(await api(owner, 'GET', `${base}/stock/count-sheets`), 'the sheets').sheets.find(s => s.name === SHEET).open.id
const getCount = async () => must(await api(owner, 'GET', `${base}/stock/counts/${countID}`), 'the count')
const lineOf = (c, name) => c.lines.find(l => l.stock_item_id === item[name])
ok((await getCount()).cutoff.some(h => h.kind === 'waste' && h.no === BS), 'the count has the waste in its hints')
step(`开盘前看一眼: ${BS} 报损等批; 红茶叶 含 ${BS} 待批 −500 g; 鲜奶 two lines, 分处, each saying where else it is`)

// ---- 鲜奶: 吧台冰箱 1,000, then 后仓 1,800; 红茶叶 500 ----
const write = async (r, qty) => {
  const input = r.locator('input[data-unit=base]')
  await input.fill(String(qty))
  await input.press('Enter')
}
await write(row('鲜奶', '吧台冰箱'), 1000)
let c = await until('吧台冰箱 saved', async () => { const x = await getCount(); return lineOf(x, '鲜奶').parts.find(p => p.place === '吧台冰箱').qty === 1000 * M && x })
expect(lineOf(c, '鲜奶').qty, null, 'one place of two: the line not counted yet')
await row('鲜奶', '后仓').locator(`${tid('count-also')}:has-text("还放在：吧台冰箱（1000 毫升）")`).waitFor()
await write(row('鲜奶', '后仓'), 1800)
await write(row('红茶叶'), 500)
c = await until('鲜奶 and 红茶叶 saved', async () => { const x = await getCount(); return lineOf(x, '鲜奶').qty != null && lineOf(x, '红茶叶').qty != null && x })
const milk = lineOf(c, '鲜奶'), tea = lineOf(c, '红茶叶')
expect(milk.qty, 2800 * M, '鲜奶 1,000 + 1,800')
expect(milk.book, 3000 * M, '鲜奶 book of all places')
expect(milk.diff, -200 * M, '鲜奶 200 ml short')
expect(tea.book, 1000 * M, '红茶叶 book')
expect(tea.waiting, 500 * M, '红茶叶 waste waiting')
expect(tea.diff, 0, '红茶叶 1,000 − 500 waiting = 500: no difference')
await shot(owner, 'kcl02-written')
await run.locator(tid('count-submit')).click()
await until('handed in', async () => (await getCount()).status === 'submitted')
step('鲜奶 吧台冰箱 1,000 + 后仓 1,800 = 2,800 ml (−200 ml); 红茶叶 500 g against 1,000 − 500 waiting: no difference; handed in')

// ---- 核对: the waste waiting and the places; posted; the waste approved ----
await owner.goto(BASE + '/merchant/stock/count')
await owner.locator(`${tid('count-sheets')} [data-sheet="${SHEET}"] [data-act=check]`).click()
const rv = owner.locator(tid('count-review'))
const rrow = (name) => rv.locator(`tr[data-stock="${name} ${tag}"]`)
await rrow('红茶叶').waitFor()
ok((await rrow('红茶叶').locator(tid('line-waiting')).innerText()).includes('− 500'), '红茶叶: 减 待批报损 500 g')
const parts = await rrow('鲜奶').locator(tid('line-parts')).innerText()
ok(parts.includes('吧台冰箱') && parts.includes('后仓'), '鲜奶 by place: ' + parts)
await rv.locator(tid('count-waiting-note')).waitFor()
await shot(owner, 'kcl03-review')
await rv.locator(tid('count-post')).click()
await until('posted', async () => (await getCount()).status === 'posted')
expect((await level('鲜奶')).qty, 2800 * M, '鲜奶 2,800 ml')
expect((await level('红茶叶')).qty, 1000 * M, '红茶叶 untouched by the count')
must(await api(owner, 'POST', `${base}/stock/wastes/${waste.id}/approve`, {}), 'the waste approved')
expect((await level('红茶叶')).qty, 500 * M, '红茶叶 500 g once the waste is approved: taken once')
step(`核对 shows 红茶叶 − 500 g waiting and 鲜奶 by place; posted (鲜奶 2,800 ml); ${BS} approved: 红茶叶 500 g, not taken twice`)

// ---- the overview: 上次盘点; 超过 30 天没盘 ----
await owner.goto(BASE + '/merchant/stock')
const srow = (name) => owner.locator(`${tid('stock-items')} tr[data-stock="${name} ${tag}"]`)
await srow('杯子').waitFor()
expect((await srow('鲜奶').locator(tid('stock-last')).innerText()).trim(), '今天', '鲜奶 counted today')
expect((await srow('红茶叶').locator(tid('stock-last')).innerText()).trim(), '今天', '红茶叶 counted today')
expect((await srow('杯子').locator(tid('stock-last')).innerText()).trim(), '没盘过', '杯子 never counted')
await owner.locator('[data-filter=stale]').click()
const stale = await owner.locator(`${tid('stock-items')} tbody tr[data-stock]`).evaluateAll(es => es.map(e => e.getAttribute('data-stock')))
expect(stale.filter(x => x.endsWith(' ' + tag)).join(','), `杯子 ${tag}`, '超过 30 天没盘: 杯子, not the two counted today')
await shot(owner, 'kcl04-last')
step('库存总览: 上次盘点 今天 for 鲜奶 and 红茶叶, 杯子 没盘过 and alone under 超过 30 天没盘')

// ---- 轮着盘: a sheet of all three, 3 days a round: today 1, the one never counted ----
must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: TURN, item_ids: Object.values(item), blind: false }), 'the sheet to turn')
await owner.goto(BASE + '/merchant/stock/count')
await owner.locator(`${tid('count-sheets')} [data-sheet="${TURN}"] [data-act=edit]`).click()
const sf = owner.locator(tid('count-sheet-form'))
await sf.locator(tid('count-sheet-rotate')).check()
await sf.locator(tid('count-sheet-rotate-days')).fill('3')
await sf.screenshot({ path: `${SHOTS}/kcl05-rotate.png` })
await sf.locator(tid('count-sheet-save')).click()
await sf.waitFor({ state: 'detached' })
const turning = owner.locator(`${tid('count-sheets')} [data-sheet="${TURN}"] ${tid('count-sheet-rotating')}`)
ok((await turning.innerText()).includes('轮着盘 · 3 天一遍 · 今天 1 样'), 'the sheet says it turns: ' + await turning.innerText())
const ts = must(await api(owner, 'GET', `${base}/stock/count-sheets`), 'the sheets').sheets.find(s => s.name === TURN)
ok(ts.rotate_days === 3 && ts.per_day === 1, 'kept: ' + JSON.stringify({ rotate_days: ts.rotate_days, per_day: ts.per_day }))
await owner.locator(`${tid('count-sheets')} [data-sheet="${TURN}"] [data-act=start]`).click()
await run.locator(`[data-stock="杯子 ${tag}"]`).waitFor()
const turnCount = must(await api(owner, 'GET', `${base}/stock/count-sheets`), 'the sheets').sheets.find(s => s.name === TURN).open
const tc = must(await api(owner, 'GET', `${base}/stock/counts/${turnCount.id}`), 'the count')
expect(tc.lines.map(l => l.stock_item_id).join(','), String(item['杯子']), 'today: 杯子, never counted, before the two counted today')
await shot(owner, 'kcl06-turn')
must(await api(owner, 'POST', `${base}/stock/counts/${turnCount.id}/void`, {}), 'that count dropped')
step(`${TURN}: 轮着盘 3 天一遍 · 今天 1 样; started, it has 杯子 only (never counted first)`)

// ---- 营业中 again (鲜奶 2,700); 理论 vs 实际 每样按最近两次盘点 ----
const again = must(await api(owner, 'POST', `${base}/stock/counts`, { sheet_id: sheet.id }), 'counted again')
for (const [name, where, qty] of [['鲜奶', '吧台冰箱', 1000], ['鲜奶', '后仓', 1700], ['红茶叶', null, 500]]) {
  must(await api(owner, 'PUT', `${base}/stock/counts/${again.id}/lines/${item[name]}`, { qty: qty * M, ...(where ? { place_id: place[where] } : {}) }), `${name} ${where ?? ''}`)
}
must(await api(owner, 'POST', `${base}/stock/counts/${again.id}/submit`, {}), 'handed in')
if (must(await api(owner, 'GET', `${base}/stock/counts/${again.id}`), 'the count').status === 'submitted') {
  must(await api(owner, 'POST', `${base}/stock/counts/${again.id}/post`, {}), 'posted')
}
expect((await level('鲜奶')).qty, 2700 * M, '鲜奶 2,700 ml')
const gap = must(await api(owner, 'GET', `${base}/stock/report/gap?by=item`), 'by item')
ok(gap.by_item, 'each by its own two counts')
const gm = gap.rows.find(r => r.stock_item_id === item['鲜奶']), gt = gap.rows.find(r => r.stock_item_id === item['红茶叶'])
ok(gm && gm.from_no === c.no && gm.to_no === again.no, '鲜奶 between its two counts: ' + JSON.stringify(gm))
ok(gm.open.qty === 2800 * M && gm.close.qty === 2700 * M && gm.unknown.qty === 100 * M, '鲜奶 100 ml unexplained: ' + JSON.stringify(gm))
ok(gt && gt.open.qty === 1000 * M && gt.close.qty === 500 * M && gt.waste.qty === 500 * M && gt.unknown.qty === 0,
  '红茶叶: the 500 g written off, nothing unexplained: ' + JSON.stringify(gt))
await owner.goto(BASE + '/merchant/stock/report')
await owner.locator(tid('gap-by-item')).click()
await owner.locator(tid('gap-by-item-hint')).waitFor()
const grow = owner.locator(`${tid('gap-row')}[data-stock="鲜奶 ${tag}"]`)
const span = await grow.locator(tid('gap-span')).innerText()
ok(span.includes(c.no) && span.includes(again.no), '鲜奶 says its two counts: ' + span)
ok((await grow.locator(tid('gap-unknown-qty')).innerText()).includes('100'), '鲜奶 100 ml unexplained on the page')
await shot(owner, 'kcl07-by-item')
step(`营业中 again: 鲜奶 2,700 ml; 理论 vs 实际 每样按最近两次盘点: 鲜奶 ${c.no} → ${again.no} 100 ml unexplained, 红茶叶 the 500 g written off`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_countlive: all good')
})().catch(e => { console.error(e); process.exit(1) })
