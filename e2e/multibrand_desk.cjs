// 外卖下单 at a store with several delivery brands (docs/MULTI_BRAND_DESIGN.md §5–§8,
// docs/MANUAL_ORDER_DESIGN.md), in a real browser. A store of its own: its main
// brand 总店, 好吃党 with a catalog of its own (盐酥鸡 renamed 香酥鸡块 at ₱179,
// 卤肉饭 renamed 台式卤肉饭 at ₱169, no 冰柠檬茶) and 满150减30 of its own,
// and 江西小吃 selling the store's catalog. Members are each brand's: 000001 is
// 李小姐 at 总店 and 王先生 at 好吃党; 好吃党's 000002 has phone C.
// The brand is named on the bar (kept in sight while the form scrolls), the
// summary and the button. Picking 好吃党 keeps what was typed about the
// customer, gives phone C's number there, takes 冰柠檬茶 out and says so; 盐酥
// finds 香酥鸡块. The member found is locked; its × starts a new order. A number
// with a brand's code (总店's code + 000001) moves the page to that brand,
// keeping the cart, and finds its member; a phone no brand member has says the
// order makes one; the order is 江西小吃's own number.
// Usage: BASE_URL=http://localhost:8080 node e2e/multibrand_desk.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'mbd-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${JSON.stringify(want)}, got ${JSON.stringify(got)}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2embd${tag}`
const MAIN = `M${tag}`, HCD = `H${tag}`, JXC = `J${tag}`
const phoneA = `91771${tag.slice(-5)}`, phoneB = `91772${tag.slice(-5)}`, phoneC = `91773${tag.slice(-5)}`, phoneD = `91774${tag.slice(-5)}`

// ---- the platform makes a store of its own ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 多品牌 ${tag}`, branch_name: '总店', slug: `e2embd-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const bid = m.branch_id
await admin.close()

const page = await open({ width: 1440, height: 900 })
await page.goto(BASE + '/login')
for (let i = 0; ; i++) {
  await page.fill('input[autocomplete=username]', OWNER)
  await page.fill('input[type=password]', 'demo1234')
  const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
  await page.click('button.primary')
  if ((await res).status() !== 429 || i >= 6) break
  await page.waitForTimeout(10000)
}
await page.waitForURL(u => !u.pathname.endsWith('/login'))

// ---- the goods, the brands, 好吃党's catalog and promotion ----
const cat = must(await api(page, 'POST', `/merchant/branches/${bid}/categories`, { name: '本店' }), 'a category').id
const good = async (code, name, price) => must(await api(page, 'POST', `/merchant/branches/${bid}/items`, { category_id: cat, code, name, price,
  published: true, pickup_available: true, delivery_available: true }), name).id
const chicken = await good('A1', '盐酥鸡', 16900), rice = await good('B1', '卤肉饭', 15900), tea = await good('D1', '冰柠檬茶', 6900)
const brands = () => api(page, 'GET', `/merchant/branches/${bid}/brands`).then(r => must(r, 'the brands').brands)
const main = (await brands()).find(b => b.is_main)
must(await api(page, 'PUT', `/merchant/branches/${bid}/brands/${main.id}`, { ...main, code: MAIN }), 'the main brand code')
const hcd = must(await api(page, 'POST', `/merchant/branches/${bid}/brands`, { name: '好吃党', code: HCD, delivery: true, color: '#2e7d32' }), '好吃党')
const jxc = must(await api(page, 'POST', `/merchant/branches/${bid}/brands`, { name: '江西小吃', code: JXC, delivery: true, color: '#b7791f' }), '江西小吃')
must(await api(page, 'PUT', `/merchant/branches/${bid}/brands/${hcd.id}/menu`, { own_menu: true, categories: [{ key: 'a', name: '招牌' }],
  items: [{ item_id: chicken, category_key: 'a', name: '香酥鸡块', price: 17900, published: true },
    { item_id: rice, category_key: 'a', name: '台式卤肉饭', price: 16900, published: true }] }), '好吃党 catalog')
const promo = must(await api(page, 'POST', `/merchant/branches/${bid}/promotions`, { scope: 'delivery', name: '好吃党满150减30', kind: 'amount_off',
  threshold: 15000, value: 3000, applies_delivery: true, applies_pickup: true, brand_ids: [hcd.id] }), '好吃党 promotion')
must(await api(page, 'POST', `/merchant/branches/${bid}/promotions/${promo.id}/status`, { status: 'active' }), 'the promotion on')
// the members: 000001 of 总店 and of 好吃党 are two people; 好吃党's 000002 has phone C
const staffOrder = async (brand, phone, name, item) => must(await api(page, 'POST', `/merchant/branches/${bid}/staff-orders`, { brand_id: brand,
  member: { no: 0, phone: '+63' + phone, source: 'wechat', name }, service_type: 'pickup', items: [{ item_id: item, qty: 1 }], accept: true }), 'a staff order')
expect((await staffOrder(main.id, phoneA, '李小姐', rice)).member.no, 1, '总店 000001')
expect((await staffOrder(hcd.id, phoneB, '王先生', rice)).member.no, 1, '好吃党 000001')
expect((await staffOrder(hcd.id, phoneC, '陈太太', rice)).member.no, 2, '好吃党 000002')
step(`a store with 总店 ${MAIN}, 好吃党 ${HCD} (own catalog, 满150减30) and 江西小吃 ${JXC}; 000001 is 李小姐 at 总店, 王先生 at 好吃党`)

// ---- the page: the brand on the bar, the summary and the button ----
await page.goto(BASE + '/merchant/order/delivery')
await page.waitForSelector(tid('mo-brands'))
expect((await page.locator(`${tid('mo-brands')} button`).allInnerTexts()).join('|'), '总店|好吃党|江西小吃', 'the brand bar')
await page.click(tid('brand-' + main.id))
await page.locator(`${tid('mo-sum-brand')}:has-text("总店")`).waitFor()
await page.locator(`${tid('mo-place')}:has-text("总店")`).waitFor()
const pick = page.locator(tid('mo-pick'))
async function add(q, name) {
  await pick.fill(q)
  await page.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("${name}")`)
  await pick.press('Enter')
  await page.locator(`${tid('mo-line')}:has-text("${name}")`).waitFor()
}
await add('b1', '卤肉饭'); await add('a1', '盐酥鸡'); await add('d1', '冰柠檬茶')
if (!/\bon\b/.test(await page.locator(tid('mo-pickup')).getAttribute('class') ?? '')) await page.click(tid('mo-pickup'))
await page.fill(tid('mo-phone'), phoneC)
await page.fill(tid('mo-name'), '陈小姐')
await page.click(tid('mo-src-line'))
// the bar stays in sight while the form scrolls under it
await page.locator('.pscroll').evaluate(el => { el.scrollTop = el.scrollHeight })
const inSight = await page.locator(tid('mo-brands')).evaluate(el => {
  const r = el.getBoundingClientRect(), p = el.closest('.pscroll').getBoundingClientRect()
  return r.top >= p.top - 1 && r.bottom <= p.bottom + 1
})
expect(inSight, true, 'the brand bar in sight with the form scrolled')
await shot(page, 'mbd01-main-brand')
step('总店: the brand on the bar (in sight while scrolled), the summary and the button')

// ---- 好吃党: its catalog, the typed customer kept with its member number there ----
await page.click(tid('brand-' + hcd.id))
await page.locator(`${tid('mo-dropped')}:has-text("冰柠檬茶")`).waitFor()
expect((await page.locator(tid('mo-dropped')).innerText()).includes('好吃党不卖'), true, 'the dropped dish named with the brand')
await page.locator(`${tid('mo-line')}:has-text("台式卤肉饭")`).waitFor()
expect(await page.locator(tid('mo-line')).count(), 2, '冰柠檬茶 out')
expect(await page.locator(`${tid('mo-line')}:has-text("香酥鸡块") .line-subtotal`).innerText(), '₱179', 'the brand price')
await page.locator(tid('mo-found')).waitFor()
expect(await page.locator(tid('mo-member')).inputValue(), '000002', '好吃党 member of phone C')
expect((await page.locator(tid('mo-phone')).inputValue()).replace(/\D/g, ''), phoneC, 'the phone kept')
expect(await page.locator(tid('mo-name')).inputValue(), '陈小姐', 'the typed name kept')
expect(await page.locator(tid('mo-src-line')).getAttribute('aria-pressed'), 'true', 'the source kept')
await page.locator(`${tid('mo-sum-brand')}:has-text("好吃党")`).waitFor()
await page.locator(`${tid('mo-place')}:has-text("好吃党")`).waitFor()
await page.locator(`${tid('mo-summary-discount')}:has-text("30")`).waitFor()
await shot(page, 'mbd02-hcd')
step('好吃党: 冰柠檬茶 taken out and said, brand prices and 满150减30, the typed customer kept with 好吃党 000002')

// the store's name of a renamed dish finds it
await pick.fill('盐酥')
await page.locator(`${tid('mo-pick-drop')} .it:has-text("香酥鸡块") ${tid('mo-pick-base')}:has-text("盐酥鸡")`).waitFor()
await pick.fill('')
step('盐酥 finds 好吃党\'s 香酥鸡块 (盐酥鸡)')

// ---- a number with a brand's code: that brand and its member ----
// a member on the page is locked; the × beside it starts a new order
// (docs/MANUAL_ORDER_DESIGN.md, 2026-12-21)
const member = page.locator(tid('mo-member'))
expect(await member.isEditable(), false, 'the member found by phone is locked')
await page.click(tid('mo-clear-member'))
expect(await page.locator(tid('mo-line')).count(), 0, 'the × starts a new order')
await add('b1', '卤肉饭')
await member.fill(`${MAIN}000001`)
await member.press('Enter')
await page.locator(`${tid('brand-' + main.id)}.on`).waitFor()
await page.locator(`${tid('mo-found')}:has-text("李小姐")`).waitFor()
expect(await member.inputValue(), '000001', '总店 000001')
await page.locator(`${tid('mo-line')}:has-text("卤肉饭")`).first().waitFor()
await page.click(tid('mo-clear-member'))
await member.fill(`${HCD.toLowerCase()}000001-2`)
await member.press('Enter')
await page.locator(`${tid('brand-' + hcd.id)}.on`).waitFor()
await page.locator(`${tid('mo-found')}:has-text("王先生")`).waitFor()
await shot(page, 'mbd03-coded')
step(`${MAIN}000001 moves to 总店 and finds 李小姐; ${HCD.toLowerCase()}000001-2 moves to 好吃党 and finds 王先生`)

// ---- 江西小吃: a phone none of its members has, its own number ----
await page.click(tid('mo-clear-member'))
await add('b1', '卤肉饭')
await page.fill(tid('mo-phone'), phoneD)
await page.fill(tid('mo-name'), '赵先生')
await page.click(tid('mo-src-wechat'))
await page.click(tid('brand-' + jxc.id))
await page.locator(`${tid('mo-member-hint')}:has-text("江西小吃还没有这个电话的会员")`).waitFor()
expect((await page.locator(tid('mo-phone')).inputValue()).replace(/\D/g, ''), phoneD, 'the phone kept')
await member.fill('999999')
await member.press('Enter')
await page.locator(`${tid('mo-member-hint')}:has-text("江西小吃没有这个会员")`).waitFor()
await member.fill('')
await page.locator(tid('mo-new-member')).click()
await page.locator(tid('mo-temp')).waitFor()
expect(await member.inputValue(), '000001', '江西小吃 numbers from 000001')
await page.locator(`${tid('mo-place')}:has-text("江西小吃")`).waitFor()
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.locator(tid('mo-done')).waitFor()
expect((await page.locator(tid('mo-done')).innerText()).includes(`【江西小吃】`) && (await page.locator(tid('mo-done')).innerText()).includes(`${JXC}000001`), true,
  'the order is 江西小吃\'s: ' + (await page.locator(tid('mo-done')).innerText()).replace(/\s+/g, ' '))
await shot(page, 'mbd04-jxc-done')
step(`江西小吃: no member with phone D said, 999999 not found at 江西小吃, the order ${JXC}000001`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('multibrand desk OK')
})().catch(e => { console.error(e); process.exit(1) })
