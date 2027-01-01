// 报损：常报的、常用份量、报错了自己撤 (docs/INVENTORY_FORM_DESIGN.md §8,
// Q7, Q8, the fourth batch, part one), in a real browser, with a merchant
// made through the platform's API. The store wrote off milk four times
// (300 ml three times, a box once), pearls twice and cups once: those are
// the first cells, milk first, 300 ml its first amount. The owner pins the
// staff's lunch from 找别的: it comes first, 📌. 阿明 on the phone writes
// off 300 ml of milk in three taps, the button saying so; the done view
// counts down his 10 minutes; he undoes it and the milk is back. 再报一笔:
// five cups; on the workbench the cups can be undone; past 10 minutes
// (moved back in the database) only a manager may.
// Usage: BASE_URL=http://localhost:8080 [DATABASE_URL=...] node e2e/stock_wastequick.cjs   (needs seed data;
// DATABASE_URL moves the cups' write-off back 11 minutes)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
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
    'Idempotency-Key': 'kwq-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()

const tag = String(Date.now()).slice(-5)
const OWNER = `e2ewq${tag}`
const MING = `e2ewqm${tag}`
const MILK = `鲜奶 ${tag}`
const PEARL = `熟珍珠 ${tag}`
const CUP = `杯子 ${tag}`
const LUNCH = `员工餐 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant; the owner turns stock on and adds 阿明 ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 报损 ${tag}`, branch_name: '总店', slug: `e2ewq-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
// the write-off as a card: the cells, the amounts and the pin are the card's
await owner.evaluate(() => { localStorage.setItem('kc.grid', 'cards'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5 }), 'stock on: settings')
const ming = must(await api(owner, 'POST', `${base}/staff`, { username: MING, password: 'demo1234', display_name: '阿明', role: 'staff' }), '阿明')
must(await api(owner, 'PATCH', `${base}/staff/${ming.id ?? ming.user_id}`, { stock_acts: ['view', 'receive', 'waste', 'count', 'make'] }), '阿明 does daily stock work')

const milk = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml', units: [{ name: '盒', factor: 1000 * M }] }), 'the milk')
const box = milk.units[0].id
const pearl = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'semi', name: PEARL, unit: 'g' }), 'the pearls')
const cup = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'pack', name: CUP, unit: '个' }), 'the cups')
const lunch = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: LUNCH, unit: '份' }), 'the lunch')
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [{ stock_item_id: milk.id, unit_id: box, unit_qty: 20 * M, amount: 190000 },
  { stock_item_id: pearl.id, unit_qty: 5000 * M, amount: 5000 }, { stock_item_id: cup.id, unit_qty: 500 * M, amount: 5000 },
  { stock_item_id: lunch.id, unit_qty: 30 * M, amount: 3000 }] }), 'goods in')
const reasons = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons
const spilled = reasons.find(r => r.code === 'spilled').id
const wrong = reasons.find(r => r.code === 'botched').id
const writeOff = async (lines, why = spilled) => must(await api(owner, 'POST', `${base}/stock/wastes`, { reason_id: why, lines }), 'a write-off')
for (let i = 0; i < 3; i++) await writeOff([{ stock_item_id: milk.id, unit_qty: 300 * M }])
await writeOff([{ stock_item_id: milk.id, unit_id: box, unit_qty: 1 * M }])
for (let i = 0; i < 2; i++) await writeOff([{ stock_item_id: pearl.id, unit_qty: 200 * M }], wrong)
await writeOff([{ stock_item_id: cup.id, unit_qty: 5 * M }])
const q0 = must(await api(owner, 'GET', `${base}/stock/waste-quick`), 'the cells')
expect(q0.cells.map(c => c.name).join(','), [MILK, PEARL, CUP].join(','), 'the most written off first')
expect(q0.cells[0].amounts.map(a => `${a.unit_qty / M} ${a.unit_name}`).join(','), '300 ml,1 盒', 'the milk\'s usual amounts, the most written first')
step(`the store wrote off ${MILK} four times (300 ml ×3, 1 盒), ${PEARL} twice, ${CUP} once: the cells ${MILK}, ${PEARL}, ${CUP}; milk's amounts 300 ml, 1 盒`)

// ---- the owner pins the staff's lunch from 找别的 ----
await owner.goto(BASE + '/merchant/stock/waste')
await owner.click(tid('stock-waste-new'))
const of = owner.locator(tid('waste-form'))
await of.locator(tid('waste-quick')).waitFor()
await of.locator(tid('waste-cell-other')).click()
await of.locator(tid('waste-item')).first().selectOption(String(lunch.id))
await of.locator(`${tid('waste-amounts')}[data-stock="${LUNCH}"]`).waitFor()
await of.locator(tid('waste-pin')).click()
await of.locator(`${tid('waste-pin-note')}:has-text("已钉住")`).waitFor()
await of.locator(`${tid('waste-cell')}[data-pinned="1"][data-cell="${LUNCH}"]`).waitFor()
expect(await of.locator(tid('waste-cell')).first().getAttribute('data-cell'), LUNCH, 'the pinned first')
await shot(owner, 'kwq01-owner-pin')
await of.locator('button:has-text("取消")').last().click()
const q1 = must(await api(owner, 'GET', `${base}/stock/waste-quick`), 'the cells again')
ok(q1.cells[0].name === LUNCH && q1.cells[0].pinned && q1.cells.length === 4, 'pinned on the server: ' + JSON.stringify(q1.cells.map(c => c.name)))
step(`the owner pinned ${LUNCH} from 找别的: first of the cells, 📌`)

// ---- 阿明 on the phone: milk, 300 ml, spilled ----
const book = async (id) => (must(await api(owner, 'GET', `${base}/stock`), "the overview").items.find(x => x.id === id).level.qty)
const milkBefore = await book(milk.id)
const cook = await open({ width: 390, height: 844 })
await login(cook, MING, '?next=/work')
await cook.waitForURL('**/work**')
await cook.goto(BASE + '/work')
// no posts: 我的's cards are on the first page
await cook.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
if (await cook.locator(tid('tab-me')).count()) await cook.click(tid('tab-me'))
const card = cook.locator(tid('work-stock'))
await card.locator(tid('work-stock-waste')).click()
const wf = cook.locator(tid('waste-form'))
await wf.locator(tid('waste-quick')).waitFor()
expect(await wf.locator(tid('waste-cell')).count(), 4, 'four cells and 找别的')
expect(await wf.locator(tid('waste-pin')).count(), 0, 'the workbench does not pin')
await wf.locator(`${tid('waste-cell')}[data-cell="${MILK}"]`).click()
await wf.locator(`${tid('waste-amount')}[data-amount="300 毫升"]`).click()
expect(await wf.locator(tid('waste-qty')).first().inputValue(), '300', 'the amount written')
await wf.locator('[data-reason=spilled]').click()
const say = await wf.locator(tid('waste-post')).innerText()
expect(say, `报损 · ${MILK} 300 毫升`, 'the button says what goes')
await wf.locator(tid('waste-quick')).scrollIntoViewIfNeeded()
await shot(cook, 'kwq02-work-cells')
await wf.locator('[data-reason=spilled]').scrollIntoViewIfNeeded()
await shot(cook, 'kwq02b-work-reason')
await wf.locator(tid('waste-post')).click()
const head = wf.locator(`${tid('waste-done-head')}[data-status=posted]`)
await head.waitFor()
const no = await head.getAttribute('data-doc')
ok((await head.innerText()).includes(`${no} 已报损`) && (await head.innerText()).includes(`${MILK} 300 毫升`), 'written: ' + await head.innerText())
const left = await wf.locator(tid('waste-undo')).innerText()
ok(/^撤销 · (9|10):\d\d$/.test(left), 'his 10 minutes counting down: ' + left)
await wf.locator(`${tid('waste-mine')}[data-doc="${no}"]`).waitFor()
await wf.locator(tid('waste-late')).waitFor()
expect(await book(milk.id), milkBefore - 300 * M, 'the milk off the book at once')
await shot(cook, 'kwq03-work-done')
step(`阿明 wrote off ${MILK} 300 ml in three taps (cell, 300 ml, 掉了洒了), the button saying so: ${no}, ${left} to undo it`)

await wf.locator(tid('waste-undo')).click()
await wf.locator(`${tid('waste-done-head')}[data-status=voided]`).waitFor()
ok((await wf.locator(tid('waste-done-head')).innerText()).includes(`${no} 已撤销`), 'undone')
expect(await wf.locator(tid('waste-undo')).count(), 0, 'nothing left to undo')
expect(await book(milk.id), milkBefore, 'the milk back on the book')
step(`he undid ${no} himself: the milk back`)

// ---- 再报一笔: five cups ----
await wf.locator(tid('waste-again')).click()
await wf.locator(`${tid('waste-cell')}[data-cell="${CUP}"]`).click()
await wf.locator(`${tid('waste-amount')}[data-amount="5 个"]`).click()
await wf.locator('[data-reason=spilled]').click()
await wf.locator(tid('waste-post')).click()
const cupHead = wf.locator(`${tid('waste-done-head')}[data-status=posted]`)
await cupHead.waitFor()
const cno = await cupHead.getAttribute('data-doc')
ok(cno !== no, 'a new write-off')
// mine of today is read again after the write-off is shown: wait for it
await wf.locator(`${tid('waste-mine')}[data-doc="${cno}"]`).waitFor()
expect(await wf.locator(tid('waste-mine')).count(), 2, 'mine of today: the milk (undone) and the cups')
await wf.locator(tid('waste-done-ok')).click()
await card.locator(`${tid('work-stock-notice')}:has-text("${cno}")`).waitFor()
await card.locator(`[data-doc="${cno}"] [data-act=undo]`).waitFor()
await shot(cook, 'kwq04-work-list')
step(`再报一笔: ${cno}, five cups; 完成, and the workbench's list can undo it`)

// ---- past 10 minutes: a manager undoes it ----
if (process.env.DATABASE_URL) {
  sql(`UPDATE stock_docs SET created_at = created_at - interval '11 minutes', posted_at = posted_at - interval '11 minutes'
    WHERE branch_id = ${bid} AND kind = 'waste' AND seq = ${Number(cno.replace(/\D/g, ''))}`)
  const wid = must(await api(cook, 'GET', `/work/branches/${bid}/stock/wastes`), 'his write-offs').wastes.find(w => w.no === cno).id
  const late = await api(cook, 'POST', `/work/branches/${bid}/stock/wastes/${wid}/undo`, {})
  expect(late.status, 403, 'past 10 minutes')
  expect(late.body.error?.code ?? late.body.code, 'WASTE_UNDO_LATE', 'past 10 minutes: WASTE_UNDO_LATE')
  must(await api(owner, 'POST', `${base}/stock/wastes/${wid}/undo`, {}), 'the owner undoes it')
  step(`${cno} moved back 11 minutes: 阿明 is told to find a manager (WASTE_UNDO_LATE); the owner undoes it`)
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_wastequick: all good')
})().catch(e => { console.error(e); process.exit(1) })
