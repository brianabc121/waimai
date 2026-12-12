// Chain stores, first batch second half ② (docs/CHAIN_DESIGN.md §11.1,
// §11.3, §12.3, 效果图 12, 13), in a real browser. A merchant of its own with
// two stores: 总店 (milk tea ₱120, a table, order taker 小林, rider 阿杰) and
// BGC 店 (coffee ₱90, a table). A table at each is paid: 2 milk teas in
// cash at 总店, a coffee by card at BGC 店. At the head office the boss adds
// 小林 to BGC 店 as an order taker who packs too, without a new account, and
// moves 阿杰 there (taken off 总店); sends one table of store permissions to
// both stores, order takers may now give discounts, stores may not change
// it, and BGC 店's own page says so and cannot be saved; reads the takings
// of both stores together (each its own, the sum the two added up, cash and
// card apart); and opens 每日清单 from the side menu, on every store.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_staff.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lss-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const peso = (minor) => '₱' + (minor / 100).toLocaleString('en-US', { maximumFractionDigits: 2 })

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elss${tag}`
const LIN = `e2elsslin${tag}`
const JIE = `e2elssjie${tag}`
const CHAIN = `E2E 人员 ${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elss-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2elss-bgc-${tag}`,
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

// ---- the two stores: goods, a table each, 小林 and 阿杰 at 总店; a table paid at each ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
async function sells(branch, name, price, table) {
  const cat = must(await api(boss, 'POST', `/merchant/branches/${branch}/categories`, { name: '饮品' }), 'a category').id
  const item = must(await api(boss, 'POST', `/merchant/branches/${branch}/items`, { category_id: cat, name, price, published: true,
    pickup_available: true, delivery_available: true }), name).id
  const t = must(await api(boss, 'POST', `/merchant/branches/${branch}/tables`, { name: table, active: true, area: '大厅', seats: 4 }), 'a table').id
  return { item, table: t }
}
async function paidTable(s, qty, pay) {
  const bill = must(await api(boss, 'POST', `/merchant/tables/${s.table}/open`, { guests: 2, tags: [] }), 'open the table')
  const b = must(await api(boss, 'POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items: [{ item_id: s.item, qty }] }), 'the round')
  for (const it of b.order.items) must(await api(boss, 'POST', `/merchant/bill-items/${it.id}/serve`, {}), 'served')
  const done = must(await api(boss, 'POST', `/merchant/table-sessions/${bill.session_id}/close`, { pay_type: pay,
    amount_received: b.order.totals.total, expected_manifest_version: b.order.manifest_version }), 'paid')
  return done.order.totals.total
}
const main = await sells(mainID, '珍珠奶茶', 12000, 'A1')
const bgc = await sells(bgcID, '美式咖啡', 9000, 'B1')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/staff`, { username: LIN, password: 'demo1234', display_name: '小林', role: 'cashier' }), '小林')
const jie = must(await api(boss, 'POST', `/merchant/branches/${mainID}/staff`, { username: JIE, password: 'demo1234', display_name: '阿杰', role: 'rider' }), '阿杰').id
const mainTotal = await paidTable(main, 2, 'cash')
const bgcTotal = await paidTable(bgc, 1, 'card')
// hand-worked, no tax or service charge in these stores: 2 × ₱120 = ₱240; ₱90
expect(mainTotal, 24000, '总店 table')
expect(bgcTotal, 9000, 'BGC 店 table')
step('总店 2 杯奶茶 ₱240 现金, BGC 店 1 杯咖啡 ₱90 刷卡 paid; 小林 and 阿杰 at 总店')

// ---- 人员: 小林 added to BGC 店, 阿杰 moved there ----
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-people'))
const list = boss.locator(tid('hq-people-list'))
await list.locator('tr:has-text("小林")').waitFor()
await list.locator('tr:has-text("陈老板") .hq-via:has-text("全部 2 家 · 店主")').waitFor()
await list.locator('tr:has-text("小林") [data-testid="hq-people-add"]').click()
const form = boss.locator(tid('hq-people-form'))
await form.waitFor()
expect(await boss.locator(tid('hq-people-to')).inputValue(), String(bgcID), 'BGC 店 is the store to add to')
await form.locator('input[data-role="cashier"]').check()
await form.locator('button[data-post="packing"]').click()
await form.locator('.banner.info:has-text("不用新建账号")').waitFor()
await shot(boss, 'lss01-people-add')
await boss.click(tid('hq-people-save'))
await boss.locator(`${tid('hq-people-notice')}:has-text("小林 已加到 BGC 店")`).waitFor()
const linRow = list.locator('tr:has-text("小林")')
await linRow.locator(`.hq-at[data-store="${mainID}"]:has-text("总店 · 接单员")`).waitFor()
await linRow.locator(`.hq-at[data-store="${bgcID}"]:has-text("BGC 店 · 接单员 · 打包")`).waitFor()
step('人员 加到别的店: 小林 at BGC 店 too as 接单员 who packs, one account, both stores in the row')

await list.locator('tr:has-text("阿杰") [data-testid="hq-people-add"]').click()
await form.waitFor()
await form.locator('input[data-role="staff"]').check()
await form.locator('button[data-post="rider"]').click()
await boss.selectOption(tid('hq-people-from'), String(mainID))
await form.locator(`${tid('hq-people-save')}:has-text("调到 BGC 店")`).waitFor()
await boss.click(tid('hq-people-save'))
await boss.locator(`${tid('hq-people-notice')}:has-text("阿杰 已调到 BGC 店")`).waitFor()
const jieRow = list.locator(`tr[data-user="${jie}"]`)
await jieRow.locator(`.hq-at[data-store="${bgcID}"]:has-text("骑手")`).waitFor()
expect(await jieRow.locator(`.hq-at[data-store="${mainID}"]`).count(), 0, '阿杰 left 总店')
await boss.click('[data-f="multi"]')
await list.locator('tr:has-text("小林")').waitFor()
expect(await list.locator(`tr[data-user="${jie}"]`).count(), 0, '阿杰 is in one store now')
await boss.click('[data-f="all"]')
await shot(boss, 'lss02-people')
step('人员 调店: 阿杰 moved to BGC 店 as a rider, off 总店; “在几家店” lists 小林, not 阿杰')

// ---- 门店权限表: one table for both, stores may not change it ----
await boss.click(tid('hq-nav-perms'))
await boss.locator(`${tid('hq-perms-first')}:has-text("总部还没下发过")`).waitFor()
const disc = boss.locator('tr[data-perm="checkout.discount"] input[data-role="cashier"]')
ok(!(await disc.isChecked()), 'order takers give no discounts to start with')
await disc.check()
await boss.click(tid('hq-perms-push'))
await boss.locator(`${tid('hq-perms-notice')}:has-text("已下发到 2 家店")`).waitFor()
await boss.locator(`${tid('hq-perms-stores')} [data-store="${bgcID}"]:has-text("和这张一样")`).waitFor()
await boss.locator(tid('hq-perms-last')).waitFor()
await shot(boss, 'lss03-perms')
const locked = await api(boss, 'PUT', `/merchant/branches/${bgcID}/role-perms`, { cashier: [], manager: [] })
expect(locked.status, 409, 'the store cannot change it')
expect(locked.body.error.code, 'HQ_PERMS', 'the head office keeps it')
step('门店权限表: order takers may give discounts, sent to both stores (不能改), BGC 店 cannot change its own (HQ_PERMS)')

// ---- 对账和账单: the two stores and the sum ----
await boss.click(tid('hq-nav-finance'))
await boss.click('[data-period="today"]')
const recon = boss.locator(tid('hq-finance-recon'))
await recon.locator(`tr[data-store="${mainID}"] [data-f="total"]:has-text("${peso(mainTotal)}")`).waitFor()
await recon.locator(`tr[data-store="${bgcID}"] [data-f="total"]:has-text("${peso(bgcTotal)}")`).waitFor()
// LS6: together = the two added up, ₱240 + ₱90 = ₱330 from 2 orders
await boss.locator(`${tid('hq-finance-sum')} [data-f="total"]:has-text("₱330")`).waitFor()
await boss.locator(`${tid('hq-finance-sum')} [data-f="count"]:has-text("2")`).waitFor()
await boss.locator(`${tid('hq-finance-methods')} [data-pay="cash"]:has-text("₱240")`).waitFor()
await boss.locator(`${tid('hq-finance-methods')} [data-pay="card"]:has-text("₱90")`).waitFor()
await shot(boss, 'lss04-finance')
await boss.click(`${tid('hq-finance-stores')} [data-store="${bgcID}"]`)
await boss.locator(`${tid('hq-finance-sum')}:has-text("1 家店合计")`).waitFor()
await boss.locator(`${tid('hq-finance-sum')} [data-f="total"]:has-text("₱90")`).waitFor()
const xlsx = await boss.evaluate(async (u) => { const r = await fetch(u); return [r.status, r.headers.get('content-type')] },
  await boss.locator(tid('hq-finance-export')).getAttribute('href'))
expect(xlsx[0], 200, 'the export')
ok(/spreadsheet/.test(xlsx[1]), 'an Excel file')
step('对账和账单 今天: 总店 ₱240, BGC 店 ₱90, 2 家店合计 ₱330 (现金 ₱240, 刷卡 ₱90); BGC 店 alone ₱90; Excel export')

// ---- the shared pages open in a store, on every store; the store's own table is read only ----
await boss.click(tid('hq-nav-checklists'))
await boss.waitForURL(u => u.pathname === '/merchant/checklists')
await boss.locator(`${tid('ck-scope')} [data-scope="all"].on`).waitFor()
step('侧栏 每日清单: opens in a store, on 全部门店')
await boss.goto(BASE + '/merchant/staff/roles')
await boss.locator(`${tid('perm-hq')}:has-text("由总部下发")`).waitFor()
expect(await boss.locator(tid('perm-save')).count(), 0, 'no save in the store')
ok(await boss.locator('tr[data-perm="checkout.discount"] input[data-role="cashier"]').isChecked(), 'the head office table is there')
ok(await boss.locator('tr[data-perm="checkout.discount"] input[data-role="cashier"]').isDisabled(), 'and cannot be changed')
await shot(boss, 'lss05-store-perms')
step('门店 角色权限: says the head office sent it, the boxes are greyed out, no save')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_staff: all good')
})().catch(e => { console.error(e); process.exit(1) })
