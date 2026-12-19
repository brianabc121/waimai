// Chain stores, third batch first part (docs/CHAIN_DESIGN.md §8.1, §9.1,
// §24.11, 效果图 08, 10), in a real browser. A merchant of its own with two
// stores, each with its own members: 总店's 000001 (phone A) has ordered
// today; BGC 店's 000001 (phone A too) and 000002 (phone C) have ordered.
// At the head office 品牌: 总店's brand goes up as 一品湘 (its first
// outlet, numbers as they were), then BGC 店 opens it as the store itself —
// the preview says one member joins 000001 and one is numbered on from
// 000002 — and the card shows two outlets. Staff orders number with the
// brand's code over both outlets: BGC 店's 000001 is -2 (000001 ordered at
// 总店 today), 总店 -3 (rule LS5). 会员 lists the brand's two members,
// filtered by the last store; the store's 品牌 page shows the outlet locked;
// BGC 店's member book shows 000001's orders at both stores.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_brands.cjs   (needs seed data, OTP_DEV_ECHO)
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
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'lsb-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsb${tag}`
const CHAIN = `E2E 品牌 ${tag}`
const CODE = `Y${tag}`
const phoneA = `+63917710${tag.slice(-4)}`
const phoneC = `+63917720${tag.slice(-4)}`

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elsb-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsb-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.close()
async function signIn(user, viewport = { width: 1440, height: 900 }) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await page.waitForTimeout(10000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
  return page
}

// ---- before the chain: each store's own good and members ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
async function good(branch, name, price) {
  const cat = must(await api(boss, 'POST', `/merchant/branches/${branch}/categories`, { name: '本店' }), 'a category').id
  return must(await api(boss, 'POST', `/merchant/branches/${branch}/items`, { category_id: cat, name, price, published: true,
    pickup_available: true, delivery_available: true }), name).id
}
const goods = { [mainID]: await good(mainID, '剁椒鱼头', 38000), [bgcID]: await good(bgcID, '小炒黄牛肉', 22000) }
// no = 0 is a new member; the order desk finds a member by phone first and sends their number
async function staffOrder(branch, phone, name, no = 0) {
  const o = must(await api(boss, 'POST', `/merchant/branches/${branch}/staff-orders`, { member: { no, phone, source: 'wechat', name },
    service_type: 'pickup', items: [{ item_id: goods[branch], qty: 1 }], accept: true }), 'a staff order')
  return o
}
const a0 = await staffOrder(mainID, phoneA, '王小姐')
expect(a0.member.no, 1, '总店 000001')
const b1 = await staffOrder(bgcID, phoneA, '王小姐')
const b2 = await staffOrder(bgcID, phoneC, '李先生')
expect(b1.member.no + ',' + b2.member.no, '1,2', 'BGC 店 000001, 000002')
expect(a0.order.totals.total, 38000, '剁椒鱼头 ₱380')
step('before: 总店 000001 (phone A) ordered ₱380; BGC 店 000001 (phone A) and 000002 (phone C) ordered ₱220 each')

// ---- 品牌: 总店's brand goes up as 一品湘 ----
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-brands'))
await boss.locator(tid('hq-brand-empty')).waitFor()
await boss.click(tid('hq-brand-new'))
const bf = boss.locator(tid('hq-brand-form'))
const mainBrand = must(await api(boss, 'GET', `/merchant/branches/${mainID}/brands`), 'the brands').brands.find(b => b.is_main)
await bf.locator(tid('hq-brand-from')).selectOption(String(mainBrand.id))
await bf.locator(`${tid('hq-brand-from-hint')}:has-text("1 位会员")`).waitFor()
await bf.locator(tid('hq-brand-f-name')).fill('一品湘')
await bf.locator(tid('hq-brand-f-code')).fill(CODE)
await bf.locator(`${tid('hq-brand-f-preview')}:has-text("${CODE}000112")`).waitFor()
await shot(boss, 'lsb01-brand-form')
await bf.locator(tid('hq-brand-f-save')).click()
await bf.waitFor({ state: 'detached' })
const card = boss.locator('section.bd-card').filter({ has: boss.locator(`${tid('hq-brand-name')}:has-text("一品湘")`) })
await card.locator(`${tid('hq-brand-code')}:has-text("${CODE}")`).waitFor()
expect(await card.locator('[data-outlet]').count(), 1, 'the first outlet')
step(`品牌: 总店's brand up as 一品湘 ${CODE}, its first outlet, its member with it`)

// ---- BGC 店 opens it as the store itself: the preview, then two outlets ----
await card.locator(tid('hq-brand-open')).click()
const of = boss.locator(tid('hq-outlet-form'))
await of.locator(tid('hq-outlet-store')).selectOption(String(bgcID))
await of.locator(tid('hq-outlet-how-main')).check()
// 2 members: phone A joins 000001, phone C is numbered on from 000002
await of.locator(`${tid('hq-outlet-members')}:has-text("2 位会员")`).waitFor()
await of.locator(`${tid('hq-outlet-members')}:has-text("1 位和品牌会员手机号相同")`).waitFor()
await of.locator(`${tid('hq-outlet-members')}:has-text("从 000002 号起")`).waitFor()
await of.locator(tid('hq-outlet-f-name')).fill('一品湘（BGC 店）')
await shot(boss, 'lsb02-open-at-bgc')
await of.locator(tid('hq-outlet-f-save')).click()
await of.waitFor({ state: 'detached' })
await card.locator(`[data-outlet] ${tid('hq-outlet-name')}:has-text("一品湘（BGC 店）")`).waitFor()
expect(await card.locator('[data-outlet]').count(), 2, 'two outlets')
await card.locator(':text("会员 2 位")').first().waitFor()
await shot(boss, 'lsb03-brand-card')
step('BGC 店 opens it as itself: 2 members, 1 joins 000001, 1 numbered on as 000002; the card shows 2 outlets and 2 members')

// ---- staff orders number over the brand (LS5) ----
// the order desk at BGC 店 finds phone A: the brand's 000001
const found = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/members?q=${encodeURIComponent(phoneA.slice(-8))}`), 'the search')
const hits = found.members ?? found.items ?? found
ok(Array.isArray(hits) && hits.length === 1 && hits[0].no === 1, `phone A at BGC 店: ${JSON.stringify(found)}`)
const n1 = await staffOrder(bgcID, phoneA, '王小姐', 1)
// 000001 ordered at 总店 today: its count came with the brand
expect(n1.order.public_no, `${CODE}000001-2`, 'BGC 店 the second today')
const n2 = await staffOrder(mainID, phoneA, '王小姐', 1)
expect(n2.order.public_no, `${CODE}000001-3`, '总店 the third today')
const n3 = await staffOrder(bgcID, phoneC, '李先生', 2)
expect(n3.order.public_no, `${CODE}000002`, '000002 at BGC 店')
expect(n1.order.totals.total + n2.order.totals.total, 22000 + 38000, 'the money as before')
step(`代客单号: BGC 店 ${CODE}000001-2, 总店 ${CODE}000001-3, BGC 店 ${CODE}000002`)

// ---- 会员: one list, the last store ----
await boss.click(tid('hq-nav-members'))
await boss.locator(tid('hq-members')).waitFor()
await boss.locator(`${tid('hq-members-total')}:has-text("共 2 位")`).waitFor()
const list = boss.locator(tid('hq-members-list'))
await list.locator(`tr[data-member="${CODE}000001"] ${tid('hq-member-last')}:has-text("总店")`).waitFor()
await list.locator(`tr[data-member="${CODE}000002"] ${tid('hq-member-last')}:has-text("BGC 店")`).waitFor()
await shot(boss, 'lsb04-members')
await boss.selectOption(tid('hq-members-last'), String(bgcID))
await boss.locator(`${tid('hq-members-total')}:has-text("共 1 位")`).waitFor()
await list.locator(`tr[data-member="${CODE}000002"]`).waitFor()
step('会员: the brand’s 2 members; 000001 last at 总店, 000002 at BGC 店; filtered by BGC 店, 1')

// ---- the store: its outlet locked on 品牌; the member's orders at both stores ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/brands')
const bc = boss.locator(tid('brand-card')).filter({ has: boss.locator(tid('brand-hq')) })
await bc.locator(`${tid('brand-code')}:has-text("${CODE}")`).waitFor()
await shot(boss, 'lsb05-store-brands')
const own = await api(boss, 'POST', `/merchant/branches/${bgcID}/brands`, { name: '撞号', code: CODE, delivery: true })
expect(own.status, 409, 'a store brand with the chain code')
step('门店 品牌: the outlet tagged 总部品牌的分店 with the brand code; the chain code refused for a store brand')

await boss.goto(BASE + '/merchant/members')
await boss.locator(tid('members-page')).waitFor()
await boss.locator(`${tid('member-row')}[data-member="1"] ${tid('member-view')}`).click()
const detail = boss.locator(tid('member-detail'))
await detail.locator(tid('member-order')).first().waitFor()
// 000001: 总店 before, BGC 店's old one (joined), BGC 店 and 总店 today = 4
await detail.locator(`${tid('member-order')}`).nth(3).waitFor()
await detail.locator(`${tid('member-order-store')}:has-text("总店")`).first().waitFor()
await shot(boss, 'lsb06-member-orders')
step('BGC 店 会员 000001: 4 orders, 总店’s marked')

// a phone
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.goto(BASE + '/hq/brands')
await phone.locator(`section.bd-card ${tid('hq-brand-code')}:has-text("${CODE}")`).waitFor()
await shot(phone, 'lsb07-phone')
step('手机: 品牌 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain brands: all good')
})().catch(e => { console.error(e); process.exit(1) })
