// Inventory, fifth batch first half (docs/INVENTORY_DESIGN.md §12, §17,
// 效果图 09), in a real browser. A merchant of its own with two stores, 总店
// and BGC 店 (made through the platform's API, so that the demo owners keep
// one store each). 生珍珠: 总店 has 10,000 g at ₱0.12 a gram, BGC 店 2,000 g
// at ₱0.13. 总店 writes a transfer of 5 kg to BGC 店 on 库存 → 调拨 (no
// 要货单 since 2026-12-13: DB-0001, ₱600.00 out at the average, on the
// way); BGC 店 takes in 4,800 g (a bag broke): ₱576.00 in,
// 200 g / ₱24.00 lost on the way, the sender's (KC-S6, KC10), with a photo
// of what came (G1, 2026-12-13); 总店 agrees (认). More than 总店 has to use
// does not go (E2). 全部门店 shows both stores, the ₱24.00 in 总店's waste.
// The head office closes BGC 店 only after its stock went back to 总店 (G2).
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_transfer.cjs   (needs seed data, OTP_DEV_ECHO)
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
  // the phone's cards on a computer too: the grid has its own e2e (stock_gridtransfer.cjs)
  await ctx.addInitScript(() => { try { localStorage.setItem('kc.grid', 'cards') } catch { /* none */ } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'ktf-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
// a photo of what came, drawn in the page
const photo = async (page, words) => {
  const url = await page.evaluate((w) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 320
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 480, 320)
    g.fillStyle = '#000'; g.font = '22px sans-serif'; g.fillText(w, 20, 50)
    return c.toDataURL('image/jpeg', 0.9)
  }, words)
  return { name: 'p.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(url.split(',')[1], 'base64') }
}

const tag = String(Date.now()).slice(-6)
const OWNER = `e2etf${tag}`
const RAW = `E2E 生珍珠 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 调拨 ${tag}`, branch_name: '总店', slug: `e2etf-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const hqID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2etf-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.context().close()
const hqBase = `/merchant/branches/${hqID}`
const bgcBase = `/merchant/branches/${bgcID}`

// the owner in two windows, one on each store
async function ownerAt(branch, viewport) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', OWNER)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL('**/login/pick**')
  await page.click(`${tid('pick-row')}[data-branch="${branch}"]`)
  await page.waitForURL(u => !u.pathname.startsWith('/login'))
  return page
}
const hq = await ownerAt(hqID, { width: 1440, height: 900 })
const bgc = await ownerAt(bgcID, { width: 1440, height: 900 })
for (const b of [hqBase, bgcBase]) { must(await api(hq, 'POST', `${b}/features/stock`, { on: true }), 'stock on'); must(await api(hq, 'PUT', `${b}/stock/settings`, { left_hint: 5 }), 'stock on: settings') }
const raw = must(await api(hq, 'POST', `${hqBase}/stock/items`, { class: 'raw', name: RAW, unit: 'g',
  units: [{ name: 'kg', factor: 1000 * M, buy_default: true }] }), 'the raw pearls').id
must(await api(hq, 'POST', `${hqBase}/stock/receipts`, { supplier_name: 'E2E 干货', lines: [{ stock_item_id: raw, unit_qty: 10000 * M, amount: 120000 }] }), '总店 in')
must(await api(bgc, 'POST', `${bgcBase}/stock/receipts`, { supplier_name: 'E2E 干货', lines: [{ stock_item_id: raw, unit_qty: 2000 * M, amount: 26000 }] }), 'BGC 店 in')
const level = async (page, b) => (await api(page, 'GET', `${b}/stock`)).body.items.find(x => x.id === raw).level
step('a merchant of two stores: 总店 10,000 g at ₱1,200.00, BGC 店 2,000 g at ₱260.00')

// ---- 总店 writes the transfer: 5 kg to BGC 店 ----
await hq.goto(BASE + '/merchant/stock/transfer')
const hp = hq.locator(tid('transfer-panel'))
await hp.waitFor()
expect(await hp.locator(tid('transfer-ask')).count(), 0, 'no 要货 button')
await hp.locator(tid('transfer-new')).click()
const sf = hq.locator(`${tid('transfer-form')}[data-kind=transfer]`)
await sf.waitFor()
await sf.locator(tid('transfer-store')).selectOption(String(bgcID))
await sf.locator(tid('transfer-item')).selectOption(String(raw))
expect(await sf.locator(tid('transfer-unit')).inputValue() !== '0', true, 'the unit bought in, kg, is chosen')
// 11 kg: 总店 has only 10,000 g to use (E2)
await sf.locator(tid('transfer-qty')).fill('11')
await sf.locator(tid('transfer-post')).click()
await sf.locator(`${tid('transfer-error')}:has-text("10000 克")`).waitFor()
await sf.locator(tid('transfer-qty')).fill('5')
await sf.locator(tid('transfer-note')).fill('周末要多')
await shot(hq, 'kt01-new')
await sf.locator(tid('transfer-post')).click()
await hp.locator(`${tid('transfer-notice')}:has-text("DB-0001")`).waitFor()
const row = hp.locator(`${tid('transfer-row')}[data-doc="DB-0001"]`)
await row.locator(`${tid('transfer-status')}:has-text("在途")`).waitFor()
await row.click()
await hp.locator(`${tid('transfer-total')}:has-text("约 ₱600")`).waitFor()
await hp.locator(tid('transfer-est')).waitFor()
await hp.locator(`${tid('transfer-lines')}:has-text("5000 克")`).waitFor()
let l = await level(hq, hqBase)
expect(l.qty, 10000 * M, '总店 sent 5,000 g: the book stays until BGC 店 takes it in')
expect(l.held, 5000 * M, '总店 holds 5,000 g (待扣减)')
expect(l.amount, 120000, '总店 still ₱1,200.00')
await shot(hq, 'kt02-sent')
await hq.goto(BASE + '/merchant/stock')
await hq.locator(`${tid('stock-items')} tr[data-stock="${RAW}"] ${tid('stock-held')}:has-text("待扣减 5000 克")`).waitFor()
await hq.locator(`${tid('stock-items')} tr[data-stock="${RAW}"] ${tid('stock-held')}:has-text("能用 5000 克")`).waitFor()
await shot(hq, 'kt02b-held')
step('总店 wrote and sent DB-0001: 5,000 g held (待扣减), about ₱600.00, on the way; the book stays')

// ---- BGC 店 takes in 4,800 g ----
await bgc.goto(BASE + '/merchant/stock')
await bgc.locator(`${tid('stock-transfer-due')}:has-text("1 张调拨单")`).waitFor()
await bgc.goto(BASE + '/merchant/stock/transfer')
const bp = bgc.locator(tid('transfer-panel'))
await bp.locator(`${tid('transfer-row')}[data-doc="DB-0001"]`).click()
await bp.locator('[data-act=receive]').click()
const rf = bgc.locator(tid('transfer-receive'))
await rf.waitFor()
expect(await rf.locator(tid('transfer-got')).inputValue(), '5000', 'what was sent is filled in')
await rf.locator(tid('transfer-got')).fill('4800')
await rf.locator(`${tid('transfer-short')}:has-text("200 克")`).waitFor()
// short: not without a photo of what came (G1)
await rf.locator(tid('transfer-receive-ok')).click()
await rf.locator('.banner.bad:has-text("拍")').waitFor()
await rf.locator(tid('stock-photo-input')).setInputFiles(await photo(bgc, 'A BAG BROKE'))
await rf.locator(tid('stock-photo')).waitFor()
await shot(bgc, 'kt03-receive')
await rf.locator(tid('transfer-receive-ok')).click()
await bp.locator(`${tid('transfer-notice')}:has-text("DB-0001")`).waitFor()
await bp.locator(`${tid('transfer-row')}[data-doc="DB-0001"] ${tid('transfer-status')}:has-text("少 200 克")`).waitFor()
await bp.locator(`${tid('transfer-line-got')}:has-text("4800 克")`).waitFor()
await bp.locator(`${tid('transfer-line-loss')}:has-text("₱24")`).waitFor()
await bp.locator(`${tid('transfer-loss-total')}:has-text("₱24")`).waitFor()
await bp.locator(`${tid('transfer-loss-by-text')}:has-text("总店")`).waitFor()
l = await level(hq, hqBase)
expect(l.qty, 5000 * M, '总店 gives 5,000 g only now it is taken in')
expect(l.held ?? 0, 0, '总店 holds nothing any more')
expect(l.amount, 60000, '总店 has ₱600.00 left: out at the average then (KC4)')
l = await level(bgc, bgcBase)
expect(l.qty, 6800 * M, 'BGC 店 has 6,800 g')
expect(l.amount, 83600, 'BGC 店: ₱260.00 + ₱576.00 (600.00 × 4,800 ÷ 5,000) = ₱836.00 (KC10)')
await shot(bgc, 'kt04-taken')
step('BGC 店 took in 4,800 g at ₱576.00 with a photo; 200 g, ₱24.00 lost on the way, 总店\'s: 600.00 = 576.00 + 24.00')

// ---- 总店 is asked to agree (认) to what came short ----
await hq.goto(BASE + '/merchant/stock/transfer')
await hp.locator(tid('transfer-asking')).waitFor()
await hp.locator(`${tid('transfer-row')}[data-doc="DB-0001"]`).click()
await hp.locator(`${tid('transfer-loss-state')}[data-state=asked]`).waitFor()
await hp.locator(`${tid('transfer-pics')} img`).waitFor()
await shot(hq, 'kt04b-asked')
await hp.locator('[data-act=loss-agree]').click()
await hp.locator(`${tid('transfer-loss-state')}[data-state=agreed]:has-text("总店")`).waitFor()
expect(await hp.locator(tid('transfer-asking')).count(), 0, 'nothing more to agree to')
step('总店 saw the photo and agreed: the ₱24.00 stays its own')

// ---- 全部门店 ----
await hq.goto(BASE + '/merchant/stock/transfer')
await hp.waitFor()
await hp.locator(tid('transfer-stores')).click()
const st = hq.locator(tid('transfer-store-table'))
await st.locator(`${tid('store-row')}[data-store="总店"] ${tid('store-waste')}:has-text("₱24")`).waitFor()
await st.locator(`${tid('store-row')}[data-store="总店"] ${tid('store-worth')}:has-text("₱600")`).waitFor()
await st.locator(`${tid('store-row')}[data-store="BGC 店"] ${tid('store-worth')}:has-text("₱836")`).waitFor()
await shot(hq, 'kt05-stores')
step('全部门店: 总店 ₱600.00 left, ₱24.00 lost on the way in its waste; BGC 店 ₱836.00')

// ---- closing BGC 店 at the head office: its stock goes to 总店 first (G2) ----
await hq.goto(BASE + '/hq/stores')
await hq.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"] ${tid('hq-store-close')}`).click()
const cl = hq.locator(tid('hq-close'))
await cl.locator(`${tid('hq-close-stock')}:has-text("₱836")`).waitFor()
ok(await cl.locator(tid('hq-close-confirm')).isDisabled(), 'BGC 店 does not close with stock left')
await cl.locator(tid('hq-close-to')).selectOption(String(hqID))
await shot(hq, 'kt06-close')
await cl.locator(tid('hq-close-move')).click()
await cl.locator(`${tid('hq-close-moved')}:has-text("DB-")`).waitFor()
await cl.locator(tid('hq-close-transfers')).waitFor()
ok(await cl.locator(tid('hq-close-confirm')).isDisabled(), 'not while it is on the way')
const back = (await api(hq, 'GET', `${hqBase}/stock/transfers`)).body.docs.find(d => d.from_id === bgcID && d.status === 'sent')
ok(back && back.lines.length === 1 && back.lines[0].qty === 6800 * M, 'all 6,800 g of BGC 店 on the way to 总店')
must(await api(hq, 'POST', `${hqBase}/stock/transfers/${back.id}/receive`, {}), '总店 takes it in')
await hq.reload()
await hq.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"] ${tid('hq-store-close')}`).click()
await cl.locator(tid('hq-close-ok')).waitFor()
await cl.locator(tid('hq-close-confirm')).click()
await cl.waitFor({ state: 'detached' })
step('closing BGC 店: ₱836 of stock left, sent all to 总店, closed once 总店 took it in')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_transfer e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
