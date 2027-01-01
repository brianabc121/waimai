// 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13, the fifth batch,
// part three), in a real browser, with a merchant made through the
// platform's API. 鲜奶行 brought 10 盒 at ₱95 (RK1), then 10 at ₱98 (RK2).
// 阿明 (ticked 申请退货) asks on his phone for 3 盒 of RK1 to go back, with a
// photo; 8 more is more than is left; 2 盒 more (quality) goes too, and 1
// more (wrong). Nothing moves till someone decides. 李经理 (a manager: 确认
// 店员的退货申请, no 进货, no costs) sees only 退回供应商 under 进货, the asks
// without amounts: sends the first back (TG at RK1's price, 3 × ₱95 =
// ₱285.00: what is owed comes down to ₱1,645.00), writes the second off
// (变质), says no to the third. 阿明 sees what became of each, and why not.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_retask.cjs   (needs seed data)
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
    'Idempotency-Key': 'kra-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const photo = async (page, words) => {
  const url = await page.evaluate((w) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 320
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 480, 320)
    g.fillStyle = '#000'; g.font = '22px sans-serif'; g.fillText(w, 20, 50)
    return c.toDataURL('image/jpeg', 0.9)
  }, words)
  return { name: 'p.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(url.split(',')[1], 'base64') }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2era${tag}`
const MING = `e2eram${tag}`
const LI = `e2eral${tag}`
const MILK = `鲜奶 ${tag}`
const SUP = `鲜奶行 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant; the owner turns stock on ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 退货申请 ${tag}`, branch_name: '总店', slug: `e2era-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`
const work = `/work/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5 }), 'stock on: settings')
must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml', units: [{ name: '盒', factor: 1000 * M, buy_default: true }] }), 'the milk')
const milk = must(await api(owner, 'GET', `${base}/stock`), 'the stock').items.find(x => x.name === MILK)
const box = milk.units[0].id
const sup = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'month', terms_days: 30,
  items: [{ stock_item_id: milk.id, unit_id: box, main: true }] }), 'the supplier')
const receive = async (price) => must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: sup.id,
  lines: [{ stock_item_id: milk.id, unit_id: box, unit_qty: 10 * M, price }] }), 'goods in')
const rk1 = await receive(9500)
const owed = async () => must(await api(owner, 'GET', `${base}/stock/suppliers`), 'the suppliers').suppliers.find(x => x.id === sup.id).due ?? 0
const book = async () => must(await api(owner, 'GET', `${base}/stock`), 'the stock').items.find(x => x.id === milk.id).level
expect(await owed(), 95000, 'owed after RK1')

must(await api(owner, 'POST', `${base}/staff`, { username: MING, password: 'demo1234', display_name: '阿明', role: 'staff' }), '阿明')
must(await api(owner, 'POST', `${base}/staff`, { username: LI, password: 'demo1234', display_name: '李经理', role: 'manager' }), '李经理')
const mingRow = must(await api(owner, 'GET', `${base}/staff`), 'the staff').staff.find(x => x.username === MING)
must(await api(owner, 'PATCH', `${base}/staff/${mingRow.id}`, { posts: [{ kind: 'packing' }], stock_acts: ['view', 'receive', 'return'] }), '阿明 ticked')
step(`${SUP} brought 10 盒 at ₱95 (${rk1.no}); 阿明 may see, take in and ask to send back; 李经理 manages`)

// ---- 阿明 asks on his phone: 3 盒 broken, a photo ----
const ming = await open({ width: 390, height: 844 })
await login(ming, MING, '?next=/work')
await ming.waitForURL('**/work**')
const openStock = async () => {
  await ming.goto(BASE + '/work')
  await ming.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
  if (await ming.locator(tid('tab-me')).count()) await ming.click(tid('tab-me'))
  await ming.locator(tid('work-stock')).waitFor()
}
await openStock()
const card = ming.locator(tid('work-stock'))
const form = ming.locator(tid('return-ask-form'))
const ask = async (qty, reason, note, words) => {
  await card.locator(tid('work-return-ask')).click()
  await form.waitFor()
  // the one goods-in and its one line are picked already
  ok(await form.locator(`${tid('return-ask-receipt')}.on[data-doc="${rk1.no}"]`).count() === 1, 'the goods-in picked')
  await form.locator(`${tid('return-ask-line')}.on[data-stock="${MILK}"]`).waitFor()
  await form.locator(tid('return-ask-qty')).fill(String(qty))
  await form.locator(`[data-reason=${reason}]`).click()
  await form.locator(tid('stock-photo-input')).setInputFiles(await photo(ming, words))
  await form.locator(tid('stock-photo')).first().waitFor()
  if (note) await form.locator(tid('return-ask-note')).fill(note)
}
await ask(3, 'broken', '压扁了', 'CRUSHED BOX')
ok((await form.innerText()).includes('还能申请 10 盒'), 'all 10 may be asked: ' + await form.innerText())
await form.screenshot({ path: `${SHOTS}/kra01-ask-form.png` })
await form.locator(tid('return-ask-send')).click()
await form.waitFor({ state: 'detached' })
await card.locator(`${tid('work-stock-notice')}:has-text("已交给店主")`).waitFor()
await card.locator(`${tid('work-return-mine')}[data-status=pending]`).waitFor()
expect(await owed(), 95000, 'nothing owed less yet')
expect((await book()).qty, 10000 * M, 'the milk still on the book')
step('阿明 asked for 3 盒 of the milk to go back (broken, a photo, 压扁了): sent to the owner, nothing moved')

// 8 more is more than is left; 2 more go (quality); 1 more (wrong)
await ask(8, 'quality', '', 'SOUR')
await form.locator(tid('return-ask-send')).click()
await form.locator(`${tid('return-ask-form-error')}:has-text("不能超过")`).waitFor()
ok((await form.innerText()).includes('还能申请 7 盒'), '7 left')
await form.locator(tid('return-ask-qty')).fill('2')
await form.locator(tid('return-ask-send')).click()
await form.waitFor({ state: 'detached' })
await ask(1, 'wrong', '不是这个牌子', 'WRONG BRAND')
await form.locator(tid('return-ask-send')).click()
await form.waitFor({ state: 'detached' })
await card.locator(`${tid('work-return-mine')}[data-status=pending]`).nth(2).waitFor()
await card.locator(tid('work-return')).screenshot({ path: `${SHOTS}/kra02-work-mine.png` })
step('8 盒 more is more than the 7 left; 2 盒 (quality) and 1 盒 (wrong) asked too: three waiting')

// RK2 at ₱98: the first goes back at RK1's ₱95, not the last price
await receive(9800)
expect(await owed(), 193000, 'owed after RK2')
const theirs = must(await api(owner, 'GET', `${base}/stock/return-requests`), "the owner's asks")
expect(theirs.pending, 3, 'three waiting')
const a1 = theirs.asks.find(a => a.unit_qty === 3 * M)
expect(a1.bill, 28500, 'the owner sees what the supplier takes off: 3 × ₱95')

// ---- 李经理: only 退回供应商, the asks without amounts ----
const li = await open({ width: 1440, height: 900 })
await login(li, LI)
await li.waitForURL(u => !u.pathname.startsWith('/login'))
await li.goto(BASE + '/merchant/stock')
await li.click(tid('nav-stock-buy'))
const asks = li.locator(tid('return-asks'))
await asks.waitFor()
expect(await li.locator(`${tid('buy-panel')} .ox-tabs.sub button`).count(), 1, 'only 退回供应商')
await li.locator(tid('return-no-buy')).waitFor()
ok(await li.locator(tid('return-new')).count() === 0, 'no return of his own')
// the list is read after the panel shows: wait for the third before counting
await asks.locator(tid('return-ask')).nth(2).waitFor()
expect(await asks.locator(tid('return-ask')).count(), 3, 'three asks')
ok(!(await asks.innerText()).includes('₱'), 'no amounts for him')
const row1 = asks.locator(`${tid('return-ask')}[data-ask="${a1.id}"]`)
ok((await row1.innerText()).includes('压扁了') && (await row1.innerText()).includes(rk1.no), 'the note and the goods-in: ' + await row1.innerText())
await row1.locator(`${tid('return-ask-photo')}[src*="small=1"]`).waitFor()
await shot(li, 'kra03-asks')
step('李经理 sees only 退回供应商 under 进货: three asks, each with its goods-in, who, the note and the photo; no amounts, no return of his own')

// 确认退回: the return form filled from the ask
await row1.locator('[data-act=back]').click()
const rf = li.locator(`${tid('return-form')}[data-ask="${a1.id}"]`)
await rf.waitFor()
ok(await rf.locator(tid('return-supplier')).isDisabled(), 'the supplier fixed')
expect(await rf.locator(tid('return-qty')).inputValue(), '3', 'as asked')
ok(await rf.locator(tid('return-bill')).count() === 0, 'no amount for him')
await rf.locator(tid('return-ask-photos')).waitFor()
await rf.screenshot({ path: `${SHOTS}/kra04-back-form.png` })
await rf.locator(tid('return-post')).click()
await li.locator(`${tid('buy-notice')}:has-text("已退回供应商")`).waitFor()
expect(await owed(), 164500, 'owed ₱1,930.00 − ₱285.00')
const tg = must(await api(owner, 'GET', `${base}/stock/returns`), 'the returns').docs[0]
ok(tg.lines[0].bill === 28500 && tg.total === 28950 && tg.lines[0].unit_qty === 3 * M && tg.photos?.length === 1,
  'TG at RK1\'s price, out at the average 289.50, the photo with it: ' + JSON.stringify(tg))
step(`确认退回: ${tg.no} 3 盒 at RK1's ₱95 = ₱285.00 (out at the average ₱289.50), owed ₱1,645.00, the photo with it`)

// 不退，记报损: 变质
const a2 = theirs.asks.find(a => a.unit_qty === 2 * M)
await asks.locator(`${tid('return-ask')}[data-ask="${a2.id}"] [data-act=waste]`).click()
const ws = li.locator(tid('return-ask-waste'))
await ws.waitFor()
expect(await ws.locator(`${tid('return-ask-reason')} option:checked`).innerText(), '变质', '变质 unless another')
await ws.locator(tid('return-ask-waste-go')).click()
await li.locator(`${tid('buy-notice')}:has-text("已记报损")`).waitFor()
expect((await book()).qty, 15000 * M, '20 − 3 − 2 盒 left')
step('不退，记报损: 2 盒 written off as 变质; the milk 15,000 ml')

// 驳回, with why
const a3 = theirs.asks.find(a => a.unit_qty === 1 * M)
await asks.locator(`${tid('return-ask')}[data-ask="${a3.id}"] [data-act=reject]`).click()
const rj = li.locator(tid('return-ask-reject'))
await rj.waitFor()
ok(await rj.locator(tid('return-ask-no-go')).isDisabled(), 'a reason first')
await rj.locator(tid('return-ask-no')).fill('这个牌子就是我们订的')
await rj.locator(tid('return-ask-no-go')).click()
await li.locator(`${tid('buy-notice')}:has-text("已驳回")`).waitFor()
await asks.locator(tid('return-asks-none')).waitFor()
expect(await asks.locator(tid('return-ask-done')).count(), 3, 'three decided lately')
await asks.screenshot({ path: `${SHOTS}/kra05-decided.png` })
expect(await owed(), 164500, 'refusing moves nothing')
step('驳回 with why; nothing waits, the three decided listed')

// ---- 阿明 sees what became of each ----
await openStock()
const mine = card.locator(tid('work-return-mine'))
await card.locator(`${tid('work-return-mine')}[data-status=rejected]`).waitFor()
const states = await mine.evaluateAll(es => es.map(e => e.getAttribute('data-status')).join(','))
expect(states, 'rejected,wasted,returned', 'what became of them')
ok((await card.locator(tid('work-return-no')).innerText()).includes('李经理：这个牌子就是我们订的'), 'why not, and who')
ok((await card.locator(`${tid('work-return-mine')}[data-status=returned]`).innerText()).includes(tg.no), 'the return\'s number')
await card.locator(tid('work-return')).screenshot({ path: `${SHOTS}/kra06-work-result.png` })
// he may not decide: the back office says no
expect((await api(ming, 'POST', `${base}/stock/return-requests/${a3.id}/return`, {})).status, 403, 'not his to decide')
step('阿明 sees: refused (李经理: why), written off, sent back with its number; deciding is not his')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_retask: all good')
})().catch(e => { console.error(e); process.exit(1) })
