// Chain stores, second batch second half ④ (docs/CHAIN_DESIGN.md §7.1, §24.8,
// LS-S1d of docs/PRICING_CHECK.md), in a real browser. A merchant of its own
// with T3 店 (in 机场店, +15% up to ₱5) and BGC 店. On the head office's goods
// page the boss opens “批量导入 → Excel 导入”, downloads the template and uploads a sheet:
// 小炒黄牛肉 ₱380 A02 for every store, ±10%, must sell (a store's 上架 and
// 工作台 columns are skipped); 米饭 ₱25 only for 机场店, fixed, not in price
// plans; a row for a
// store that does not exist is marked. Nothing reaches a store until the hand-
// down; then T3 sells 小炒黄牛肉 at ₱440 (437.00 → 440.00), BGC at ₱380, and
// 米饭 only at T3. The export with each store's price, uploaded back, changes
// nothing. Second batch second half ⑤ (§24.9, LS-S1e): a picture of a price
// list read for the head office's goods (MENU_VISION_MODEL=stub): 冰柠檬茶,
// a head office good at ₱69, shows "总部现在 ₱69" and takes the printed ₱74,
// the rest are new head office goods; no "put on sale" choice, nothing at the
// stores; taken back, the new goods go and 冰柠檬茶 is ₱69 again.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_excel.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync, readFileSync, writeFileSync } = require('node:fs')
const { sheet } = require('./xlsx.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', acceptDownloads: true, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'lsx-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
async function download(page, selector, name) {
  const dl = page.waitForEvent('download')
  await page.click(selector)
  const file = `${SHOTS}/${name}`
  await (await dl).saveAs(file)
  expect(readFileSync(file).subarray(0, 2).toString(), 'PK', `${name} is an xlsx`)
  return file
}

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsx${tag}`
const CHAIN = `E2E 总部 Excel ${tag}`

// ---- the platform makes a merchant with two stores ----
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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: 'T3 店', slug: `e2elsx-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, t3 = m.branch_id
const bgc = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsx-bgc-${tag}`,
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

// ---- 机场店 +15% up to ₱5 ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const gid = must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '机场店', kind: 'type', branches: [t3] }), '机场店').id
must(await api(boss, 'POST', `/hq/${mid}/price-plans`, { group_id: gid, pct_bp: 1500, round_to: 500 }), 'the plan')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-items'))
await boss.locator(tid('hq-items')).waitFor()

// ---- the template, then a sheet uploaded (批量导入 → Excel 导入) ----
await boss.click(tid('hq-import'))
await boss.click(`${tid('hq-bulk')} ${tid('open-import')}`)
const dialog = boss.locator(tid('import-dialog'))
await dialog.locator(':has-text("总部商品 Excel")').first().waitFor()
await download(boss, tid('import-template'), 'lsx-template.xlsx')
const file = `${SHOTS}/lsx-goods.xlsx`
writeFileSync(file, sheet([
  ['分类', '商品名', '总部价', '编号', '适用门店', '门店改价', '必卖', '不参加价格方案', '各店价格', '上架', '工作台'],
  ['招牌', '小炒黄牛肉', 380, 'A02', '全部门店', '±10%', '是', '', '随便写', '否', '不存在的台'],
  ['主食', '米饭', 25, 'D01', '机场店', '不能改', '否', '是', '', '', ''],
  ['饮品', '柠檬茶', 60, '', '火星店', '', '', '', '', '', ''],
]))
await boss.setInputFiles(tid('import-file'), file)
await boss.locator(`${tid('import-summary')}:has-text("2 行可导入")`).waitFor({ timeout: 20000 })
const row = (line) => dialog.locator(`tr[data-line="${line}"]`)
await row(2).locator(`${tid('import-scope')}:has-text("全部门店")`).waitFor()
await row(2).locator(`${tid('import-scope')}:has-text("±10%")`).waitFor()
await row(2).locator(`${tid('import-scope')}:has-text("必卖")`).waitFor()
await row(2).locator(`${tid('import-code')}:has-text("A02")`).waitFor()
await row(3).locator(`${tid('import-scope')}:has-text("机场店")`).waitFor()
await row(3).locator(`${tid('import-scope')}:has-text("不能改")`).waitFor()
await row(3).locator(`${tid('import-scope')}:has-text("不参加价格方案")`).waitFor()
await row(4).locator('td:last-child:has-text("没有这个门店组或门店：火星店")').waitFor()
expect(await row(2).locator('td:last-child').innerText(), '新增', 'a new good, not a draft')
await shot(boss, 'lsx01-hq-excel-preview')
await boss.click(tid('import-apply'))
await boss.locator(`${tid('import-done')}:has-text("新建 2 件")`).waitFor()
await dialog.locator('.sheet-foot .btn').first().click()
await dialog.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-bulk')} ${tid('import-history')} tr[data-kind="excel"][data-status="applied"]`).waitFor()
await boss.click(tid('hq-bulk-close'))
await boss.locator(`${tid('hq-item-list')} ${tid('hq-item-open')}:has-text("小炒黄牛肉")`).waitFor()
const goods = must(await api(boss, 'GET', `/hq/${mid}/items`), 'goods').items
const beef = goods.find(i => i.name === '小炒黄牛肉'), rice = goods.find(i => i.name === '米饭')
ok(beef && beef.code === 'A02' && beef.price === 38000 && beef.must_sell && beef.scope.all, `小炒黄牛肉: ${JSON.stringify(beef)}`)
ok(rice && !rice.scope.all && rice.scope.groups[0] === gid && rice.price_rule === 'locked' && rice.no_plan, `米饭: ${JSON.stringify(rice)}`)
const atStore = async (branch, hq) => must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'menu')
  .categories.flatMap(c => c.items).find(i => i.hq?.item_id === hq)
ok(!(await atStore(t3, beef.id)), 'nothing at the stores before the hand-down')
step('总部 Excel: 下载模板，上传 3 行 → 预览 2 行可导入（编号 A02、全部门店 ±10% 必卖；米饭 机场店 不能改、不参加价格方案），火星店那行标出来；确认后写进总部商品库，门店还没有')

// ---- handed down: T3 ₱440, BGC ₱380, 米饭 only at T3 ----
await boss.click(tid('hq-publish'))
const drawer = boss.locator(tid('hq-publish-drawer'))
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("₱440")`).waitFor()
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-items-notice')}:has-text("下发好了")`).waitFor()
expect((await atStore(t3, beef.id))?.price, 44000, 'T3 sells 小炒黄牛肉 at ₱440') // 380.00 × 1.15 = 437.00 → 440.00
expect((await atStore(bgc, beef.id))?.price, 38000, 'BGC at ₱380')
expect((await atStore(t3, rice.id))?.price, 2500, 'T3 sells 米饭 at ₱25, not in price plans')
ok(!(await atStore(bgc, rice.id)), '米饭 is only for 机场店')
step('下发: T3 小炒黄牛肉 ₱440（380×1.15=437→440）、BGC ₱380；米饭只到 T3 ₱25')

// ---- the export with each store's price, uploaded back: nothing changes ----
await boss.click(tid('hq-import'))
await boss.click(`${tid('hq-bulk')} ${tid('open-import')}`)
await dialog.waitFor()
const exported = await download(boss, tid('import-export'), 'lsx-export.xlsx')
await boss.setInputFiles(tid('import-file'), exported)
await boss.locator(`${tid('import-summary')}:has-text("2 行可导入")`).waitFor({ timeout: 20000 })
expect(await row(2).locator('td:last-child').innerText(), '更新', 'the export is the goods there are')
await boss.click(tid('import-apply'))
await boss.locator(`${tid('import-done')}:has-text("新建 0 件、改了 0 件")`).waitFor()
await shot(boss, 'lsx02-hq-excel-export-back')
await dialog.locator('.sheet-foot .btn').first().click()
await dialog.waitFor({ state: 'detached' })
await boss.click(tid('hq-bulk-close'))
ok(!(await boss.locator(tid('hq-items-pending')).count()), 'nothing waits for a hand-down')
await shot(boss, 'lsx03-hq-items')
step('导出现有总部商品（带各店价格）再导回去：2 行都是更新，什么都没改，不用下发')

// ---- a picture of a price list for the head office's goods (§24.9) ----
const fruit = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '鲜果茶', sort: 9 }), 'category').id
const lemon = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: fruit, name: '冰柠檬茶', price: 6900, needs_prep: true,
  dine_in_available: true, delivery_available: true, pickup_available: true, scope: { all: true, groups: [], stores: [] } }), 'lemon').id
await boss.reload()
await boss.locator(tid('hq-items')).waitFor()
await boss.click(tid('hq-import'))
const bulk = boss.locator(tid('hq-bulk'))
await bulk.locator(tid('vision-left')).waitFor()
await shot(boss, 'lsx04-hq-bulk')
await bulk.locator(tid('open-image-import')).click()
await boss.waitForSelector(tid('bi-drop'))
// the stub reader answers by the file's name: any picture is the tea shop's price list
const picture = { name: `hq-price-list-${tag}.jpg`, mimeType: 'image/jpeg', buffer: await boss.screenshot({ type: 'jpeg', quality: 70 }) }
await boss.setInputFiles(tid('bi-file'), [picture])
await boss.locator(`${tid('bi-pic')}[data-status=done]`).waitFor({ timeout: 60000 })
await boss.click(tid('bi-next'))
const irow = (name) => boss.locator(`.bi-row[data-row="${name}"]`)
expect(await irow('冰柠檬茶').getAttribute('data-status'), 'price', '冰柠檬茶 is the head office\'s at ₱69')
expect(await irow('黑糖波霸鲜奶').getAttribute('data-status'), 'new', '黑糖波霸鲜奶 is new at the head office')
ok((await irow('冰柠檬茶').locator('.was').innerText()).includes('总部现在'), 'the head office\'s price, not a store\'s')
await irow('冰柠檬茶').locator(tid('bi-compare')).click()
await boss.locator(`${tid('bi-cmp')} .box:has-text("总部现有的")`).waitFor()
await boss.locator(`${tid('bi-cmp')} .box:has-text("没下发过")`).waitFor()
await shot(boss, 'lsx05-hq-image-compare')
await boss.click(`${tid('bi-cmp')} [data-opt=update]`)
await boss.click(tid('bi-cmp-ok'))
await boss.locator('.bi-row[data-row="冰柠檬茶"][data-decision=update]').waitFor()
await boss.click(tid('bi-confirm'))
await boss.locator(tid('bi-hq-note')).waitFor()
ok(!(await boss.locator(tid('bi-publish')).count()), 'no "put on sale" choice at the head office')
await shot(boss, 'lsx06-hq-image-confirm')
await boss.click(tid('bi-apply'))
await boss.locator(`${tid('bi-done')} ${tid('bi-hq-done')}`).waitFor()
let hq = must(await api(boss, 'GET', `/hq/${mid}/items`), 'goods').items
const milk = hq.find(i => i.name === '黑糖波霸鲜奶')
ok(milk && milk.price === 13000 && milk.code === 'A2' && milk.scope.all && milk.price_rule === 'range', `黑糖波霸鲜奶: ${JSON.stringify(milk)}`)
expect(hq.find(i => i.id === lemon).price, 7400, '冰柠檬茶 takes the printed ₱74')
ok(!(await atStore(t3, milk.id)) && !(await atStore(t3, lemon)), 'nothing at the stores before the hand-down')
step('总部图片识别导入: 冰柠檬茶标“总部现在 ₱69”、对比写“总部现有的 · 没下发过”，取图上的 ₱74；其余是新的总部商品，没有“直接上架”，门店还没有')

// taken back: the new goods go, 冰柠檬茶 is ₱69 again
await boss.click(tid('bi-undo'))
await boss.click(tid('bi-undo-ok'))
await boss.locator(tid('bi-undone')).waitFor()
hq = must(await api(boss, 'GET', `/hq/${mid}/items`), 'goods').items
ok(!hq.some(i => i.name === '黑糖波霸鲜奶'), 'the new goods are taken back')
expect(hq.find(i => i.id === lemon).price, 6900, '冰柠檬茶 back to ₱69')
await boss.click(tid('bi-to-list'))
await bulk.locator(`${tid('import-history')} tr[data-kind="image"][data-status="undone"]`).waitFor()
await boss.click(tid('hq-bulk-close'))
step('撤销: 新总部商品拿掉，冰柠檬茶回到 ₱69；导入记录在总部的批量导入里')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_excel: all good')
})().catch(e => { console.error(e); process.exit(1) })
