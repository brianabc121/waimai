// Chain stores, first batch first half (docs/CHAIN_DESIGN.md §5–§8, 效果图
// 01–04), in a real browser. A merchant of its own with two stores, 总店 and
// BGC 店 (made through the platform's API, so that the demo owners keep one
// store each); BGC 店 has an order taker, 小林. The owner signs in: “选择身份”
// shows the head office first; 总部首页 ranks both stores; 门店 makes the
// group 马尼拉区 with BGC 店; 总部角色 makes 小林 its area manager and opens
// an account for finance. 小林 sees only BGC 店 at the head office, is a
// manager there marked “总部”, and the store's staff page will not change it.
// The owner goes into BGC 店 from the head office and comes back without a
// password. Finance lands on the head office and cannot change the roles.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'ls-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2els${tag}`
const LIN = `e2elin${tag}`
const FIN = `e2efin${tag}`
const CHAIN = `E2E 连锁 ${tag}`

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await admin.waitForTimeout(10000)
  }
}
const first = await patient(() => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(() => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2els-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2els-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.context().close()

async function signIn(user, viewport = { width: 1440, height: 900 }) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
  return page
}

// ---- the owner: 选择身份 shows the head office first ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const rows = boss.locator(`${tid('pick-hq')}, ${tid('pick-row')}`)
await rows.first().waitFor()
expect(await rows.first().getAttribute('data-testid'), 'pick-hq', 'the head office is the first row')
await boss.locator(`${tid('pick-hq')}:has-text("${CHAIN} · 总部")`).waitFor()
await boss.locator(`${tid('pick-hq')}:has-text("2 家门店")`).waitFor()
await boss.locator(`${tid('pick-hq')} .hqtag:has-text("老板")`).waitFor()
expect(await boss.locator(tid('pick-row')).count(), 2, 'both stores below it')
// a little made for BGC 店: an order taker (小林) the area manager will be
must(await api(boss, 'POST', `/merchant/branches/${bgcID}/staff`, { username: LIN, password: 'demo1234', display_name: '小林', role: 'cashier' }), '小林')
await shot(boss, 'ls01-pick')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
step('选择身份: “' + CHAIN + ' · 总部” first, 2 家门店, 老板; the two stores below it')

// ---- 总部首页 ----
const home = boss.locator(tid('hq-home'))
await home.waitFor()
await boss.locator(`${tid('hq-name')}:has-text("${CHAIN}")`).waitFor()
await boss.locator(`${tid('hq-kpis')}:has-text("营业额 · 2 家店")`).waitFor()
expect(await boss.locator(`${tid('hq-rank')} tbody tr[data-store]`).count(), 2, 'both stores ranked')
await boss.locator(`${tid('hq-rank')} tr[data-total="PHP"]:has-text("2 家店合计")`).waitFor()
await boss.locator(tid('hq-todos')).waitFor()
for (const p of ['yesterday', 'week', 'month', 'today']) {
  await boss.click(`.hq-home [data-period="${p}"]`)
  await boss.locator(`.hq-home [data-period="${p}"].on`).waitFor()
}
await shot(boss, 'ls02-home')
step('总部首页: takings of 2 stores, both ranked with a PHP total, today / yesterday / this week / this month')

// ---- 门店: the group 马尼拉区 with BGC 店 ----
await boss.click(tid('hq-nav-stores'))
await boss.waitForURL('**/hq/stores')
await boss.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"]`).waitFor()
await boss.locator(`${tid('hq-store-list')} tr[data-store="${mainID}"]:has-text("还没有店长")`).waitFor()
await boss.click(tid('hq-group-new'))
const gf = boss.locator(tid('hq-group-form'))
await gf.waitFor()
await gf.locator(tid('hq-group-name')).fill('马尼拉区')
await gf.locator(`input[data-store="${bgcID}"]`).check()
await shot(boss, 'ls03a-group')
await gf.locator(tid('hq-group-save')).click()
await gf.waitFor({ state: 'detached' })
const grp = boss.locator(`${tid('hq-groups')} .hq-grow:has-text("马尼拉区")`)
await grp.waitFor()
const groupID = Number(await grp.getAttribute('data-group'))
await boss.click(`.hq-chips [data-group="${groupID}"], [data-group="${groupID}"]:not(.hq-grow):not(input)`)
await boss.waitForFunction(([b, mn]) => document.querySelector(`[data-testid=hq-store-list] tr[data-store="${b}"]`) &&
  !document.querySelector(`[data-testid=hq-store-list] tr[data-store="${mn}"]`), [bgcID, mainID])
await shot(boss, 'ls03-stores')
step('门店: the group 马尼拉区 made with BGC 店; picking it shows BGC 店 only')

// ---- 总部角色: 小林 the area manager of 马尼拉区, an account for finance ----
await boss.click(tid('hq-nav-roles'))
await boss.waitForURL('**/hq/roles')
await boss.locator(`${tid('hq-role-list')} tr[data-role="boss"]:has-text("陈老板")`).waitFor()
await boss.click(tid('hq-role-add'))
let rf = boss.locator(tid('hq-role-form'))
await rf.waitFor()
await rf.locator(tid('hq-role-search')).fill('小林')
await rf.locator('.hq-cand:has-text("小林")').click()
await rf.locator('input[data-role="area"]').check()
await rf.locator(`input[data-group="${groupID}"]`).check()
await shot(boss, 'ls04-role-area')
await rf.locator(tid('hq-role-save')).click()
await rf.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-role-list')} tr[data-role="area"]:has-text("小林")`).waitFor()
await boss.locator(`${tid('hq-role-list')} tr[data-role="area"]:has-text("马尼拉区")`).waitFor()

await boss.click(tid('hq-role-add'))
rf = boss.locator(tid('hq-role-form'))
await rf.waitFor()
await rf.locator(tid('hq-role-fresh')).check()
await rf.locator(tid('hq-new-name')).fill('会计阿美')
await rf.locator(tid('hq-new-username')).fill(FIN)
await rf.locator(tid('hq-new-password')).fill('demo1234')
await rf.locator('input[data-role="finance"]').check()
await rf.locator(tid('hq-role-save')).click()
await rf.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-role-list')} tr[data-role="finance"]:has-text("会计阿美")`).waitFor()
await shot(boss, 'ls05-roles')
step('总部角色: 小林 area manager of 马尼拉区, a new account 会计阿美 for finance')

// ---- into BGC 店 from the head office and back, no password ----
await boss.click(tid('hq-enter'))
const menu = boss.locator(tid('hq-enter-menu'))
await menu.waitFor()
await menu.locator('.hq-menu-f:has-text("店主")').waitFor()
await menu.locator(`[data-store="${bgcID}"]`).waitFor()
await shot(boss, 'ls06-enter')
await menu.locator(`[data-store="${bgcID}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.locator(tid('nav-hq-back')).waitFor()
await boss.locator(`${tid('nav-role')}:has-text("从总部进入")`).waitFor()
await boss.goto(BASE + '/merchant/staff')
const lin = boss.locator(`[data-staff="${LIN}"]`)
await lin.waitFor()
await lin.locator(tid('staff-via')).waitFor()
await lin.locator('.rtag.manager, :text("经理")').first().waitFor()
const linID = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/staff`), 'staff').staff.find(s => s.username === LIN).id
const change = await api(boss, 'PATCH', `/merchant/branches/${bgcID}/staff/${linID}`, { role: 'cashier' })
expect(change.status, 409, 'the store cannot change a role the head office gave')
expect(change.body.error.code, 'HQ_ROLE', 'and says so')
await shot(boss, 'ls07-store-staff')
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.locator(tid('hq-home')).waitFor()
step('进入门店 BGC 店 as 店主 (从总部进入); 小林 is a manager there marked 总部, the store cannot change it (HQ_ROLE); 返回总部 with no password')

// ---- 小林: the head office of BGC 店 only ----
const area = await signIn(LIN)
await area.waitForURL('**/login/pick**')
await area.locator(`${tid('pick-hq')} .hqtag:has-text("区域经理（马尼拉区）")`).waitFor()
await area.locator(`${tid('pick-hq')}:has-text("1 家门店")`).waitFor()
await area.locator(`${tid('pick-row')}[data-branch="${bgcID}"] .rtag.manager`).waitFor()
await area.click(tid('pick-hq'))
await area.waitForURL(u => u.pathname === '/hq')
await area.locator(`${tid('hq-rank')} tbody tr[data-store="${bgcID}"]`).waitFor()
expect(await area.locator(`${tid('hq-rank')} tbody tr[data-store]`).count(), 1, '小林 sees one store')
await area.locator(`${tid('hq-todos')}:has-text("只列你管的店")`).waitFor()
await shot(area, 'ls08-area-home')
await area.click(tid('hq-nav-roles'))
await area.locator(`${tid('hq-role-list')} tr[data-role="boss"]`).waitFor()
expect(await area.locator(tid('hq-role-add')).count(), 0, '总部角色 is for the boss to change')
expect(await area.locator(tid('hq-role-edit')).count(), 0, 'no 改 either')
const asArea = await api(area, 'POST', `/hq/${m.merchant_id}/roles`, { user_id: 1, role: 'admin' })
expect(asArea.status, 403, 'nor through the API')
expect(asArea.body.error.code, 'BOSS_ONLY', 'only the boss')
step('小林: 区域经理（马尼拉区）, 1 家门店; 总部首页 ranks BGC 店 only; 总部角色 to look at, not to change (BOSS_ONLY)')

// ---- finance: straight to the head office, looks only ----
const fin = await signIn(FIN)
await fin.waitForURL(u => u.pathname === '/hq')
await fin.locator(`${tid('hq-kpis')}:has-text("营业额 · 2 家店")`).waitFor()
expect(await fin.locator(tid('hq-enter')).count(), 0, 'finance is in no store')
const g = await api(fin, 'POST', `/hq/${m.merchant_id}/groups`, { name: '财务建的', branches: [mainID] })
expect(g.status, 403, 'finance cannot make groups')
await shot(fin, 'ls09-finance')
step('会计阿美: signs in straight to 总部首页 of 2 stores, no store to go into, cannot make groups')

// ---- the owner takes 小林's role away: 接单员 at BGC 店 again ----
const people = must(await api(boss, 'GET', `/hq/${m.merchant_id}/roles`), 'roles')
const linHQ = people.people.find(p => p.role === 'area')
must(await api(boss, 'DELETE', `/hq/${m.merchant_id}/roles/${linHQ.user_id}`), 'remove 小林')
const staff = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/staff`), 'staff')
const back = staff.staff.find(s => s.username === LIN)
expect(back.role, 'cashier', '小林 is an order taker again')
expect(back.via || '', '', 'with no head office mark')
step('取消总部角色: 小林 is 接单员 at BGC 店 again')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain: all good')
})().catch(e => { console.error(e); process.exit(1) })
