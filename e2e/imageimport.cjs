// Importing goods from pictures of a price list
// (docs/MENU_IMAGE_IMPORT_DESIGN.md). The owner of the tea store uploads two
// pictures and one that cannot be read, goes through the rows next to the
// picture (new, exists, price differs, maybe a duplicate, needs fixing),
// decides, confirms, and takes the import back. Then a platform admin tries
// the reading service on the settings page and opens the import panel for a
// store. The server must run with MENU_VISION_MODEL=stub (no model is called).
// Usage: BASE_URL=http://localhost:8080 node e2e/imageimport.cjs   (needs seed data)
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
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }

// The pictures: a drawn price list whose rows sit where the stub reader says
// they are (600 pixels wide, a row every 32 pixels).
const list = [[70, 't', '茶屿奶茶 · 价目表'], [100, 'c', '招牌奶茶'], [130, 'l', 'A1 招牌珍珠奶茶', '中 119 / 大 134'], [162, 'l', 'A2 黑糖波霸鲜奶', '130'],
  [194, 'l', 'A3 芋泥啵啵奶茶', '125'], [226, 'l', 'A4 生椰拿铁', '135'], [304, 'c', '鲜果茶'], [334, 'l', 'B1 冰柠檬茶', '74'], [366, 'l', 'B2 百香果绿茶', '90'],
  [398, 'l', 'B3 满杯橙橙', '120'], [430, 'l', 'B4 季节限定水果茶', '时价'], [508, 'c', '小吃（现点现炸，约需 10 分钟）'], [538, 'l', 'C1 盐酥鸡', '150'],
  [570, 'l', 'C2 炸鱿鱼圈', '160'], [602, 'l', 'C3 薯条', '85'], [690, 'n', '加料：珍珠 / 椰果 / 布丁 +15　　满 200 起送']]
const second = [[70, 't', '茶屿奶茶 · 新品'], [120, 'l', 'D1 原味鸡排', '168P'], [152, 'l', 'D2 甘梅地瓜', '95P'], [184, 'l', 'A2 黑糖波霸鲜奶', '130P']]
async function draw(rows, height, blur) {
  const p = await browser.newPage({ viewport: { width: 600, height } })
  const font = `"Noto Serif CJK SC","Noto Sans CJK SC","WenQuanYi Zen Hei",serif`
  await p.setContent(`<body style="margin:0;background:#fbf6ea;color:#33261c;font-family:${font};${blur ? 'filter:blur(6px) brightness(.55)' : ''}">` +
    rows.map(([y, k, a, b]) => k === 't' ? `<div style="position:absolute;top:${y - 44}px;left:0;right:0;text-align:center;font-size:26px;font-weight:700;color:#7a3b22;letter-spacing:4px">${a}</div>`
      : k === 'c' ? `<div style="position:absolute;top:${y - 8}px;left:28px;font-size:18px;font-weight:700;color:#7a3b22">${a}</div>`
      : k === 'n' ? `<div style="position:absolute;top:${y}px;left:28px;font-size:14px;color:#7d6a58">${a}</div>`
      : `<div style="position:absolute;top:${y}px;left:28px;width:544px;height:30px;display:flex;align-items:center;gap:6px;font-size:16px"><span>${a}</span><i style="flex:1;border-bottom:1px dotted #b59e85"></i><b>${b}</b></div>`).join('') + '</body>')
  const buffer = await p.screenshot({ type: 'jpeg', quality: 85 })
  await p.close()
  return buffer
}
const stamp = Date.now() // new pictures every run, so that none is taken from the day's cache
const files = [
  { name: `price-list-${stamp}.jpg`, mimeType: 'image/jpeg', buffer: await draw(list, 740 + (stamp % 7)) },
  { name: `page2-${stamp}.jpg`, mimeType: 'image/jpeg', buffer: await draw(second, 260 + (stamp % 7)) },
  { name: `blurry-${stamp}.jpg`, mimeType: 'image/jpeg', buffer: await draw(list, 700 + (stamp % 7), true) },
]

// ---- the store owner ----
const owner = await open({ width: 1360, height: 900 })
await signIn(owner, 'owner3')
const me = await (await owner.request.get(BASE + '/api/v1/auth/me', { headers: H })).json()
const bid = me.roles[0].branch_id
const api = `${BASE}/api/v1/merchant/branches/${bid}`
// Start clean: give up or take back what an earlier run left behind, and make sure the store sells 芋泥啵啵奶茶 at 125.
for (const r of (await (await owner.request.get(`${api}/imports`, { headers: H })).json()).imports) {
  if (r.kind === 'image' && r.status === 'parsed') await owner.request.post(`${api}/image-imports/${r.id}/cancel`, { headers: H, data: {} })
  if (r.kind === 'image' && r.can_undo) await owner.request.post(`${api}/image-imports/${r.id}/undo`, { headers: H, data: {} })
}
const menu = await (await owner.request.get(`${api}/menu`, { headers: H })).json()
const all = menu.categories.flatMap(c => c.items)
if (!all.some(i => i.name === '芋泥啵啵奶茶')) {
  const res = await owner.request.post(`${api}/items`, { headers: H, data: { category_id: menu.categories[0].id, name: '芋泥啵啵奶茶', price: 12500, published: true, needs_prep: true, delivery_available: true, pickup_available: true } })
  expect(res.ok(), true, 'the item for "exists" is created')
}
const lemon = all.find(i => i.name === '冰柠檬茶')
expect(lemon.price, 6900, 'the seeded price of 冰柠檬茶')

await owner.goto(BASE + '/merchant/menu'); await owner.waitForSelector('table.data')
await owner.click(tid('open-bulk'))
await owner.waitForSelector(tid('way-image'))
expect(await owner.locator(tid('tab-import') + '.on').count(), 1, 'the bulk import tab is selected')
await owner.locator(tid('way-excel') + ' ' + tid('open-import')).waitFor()
await owner.locator(tid('vision-left')).waitFor()
await shot(owner, 'ii1-bulk-tab')
step('the goods page has a bulk import tab with the spreadsheet import and the picture import')

await owner.click(tid('open-image-import'))
await owner.waitForSelector(tid('bi-drop'))
await owner.setInputFiles(tid('bi-file'), files)
await owner.locator(`${tid('bi-pic')}[data-status=done]`).nth(1).waitFor({ timeout: 60000 })
await owner.locator(`${tid('bi-pic')}[data-status=failed]:has-text("太模糊")`).waitFor({ timeout: 60000 })
await owner.locator(tid('bi-progress') + ':has-text("共 13 件商品")').waitFor({ timeout: 60000 })
await shot(owner, 'ii2-upload')
step('three pictures uploaded: two are read (13 items, one on both pictures), the blurry one says why it failed')

await owner.click(tid('bi-next'))
const row = (name) => owner.locator(`.bi-row[data-row="${name}"]`)
const status = async (name) => row(name).getAttribute('data-status')
expect(await status('黑糖波霸鲜奶'), 'new', '黑糖波霸鲜奶')
expect(await status('芋泥啵啵奶茶'), 'same', '芋泥啵啵奶茶')
expect(await status('冰柠檬茶'), 'price', '冰柠檬茶')
expect(await status('招牌珍珠奶茶'), 'maybe', '招牌珍珠奶茶')
expect(await status('季节限定水果茶'), 'fix', '季节限定水果茶')
expect(await owner.locator('.bi-row[data-row="黑糖波霸鲜奶"]').count(), 1, 'the item on both pictures is one row')
expect((await row('季节限定水果茶').locator(tid('bi-why')).innerText()).includes('缺价格'), true, 'why the row needs fixing')
expect((await row('冰柠檬茶').locator('.was').innerText()).includes('69'), true, 'the store price is shown next to the new one')
await owner.locator(tid('bi-notes') + ':has-text("满 200 起送")').waitFor()
await owner.locator(tid('bi-blocked')).waitFor()
expect(await owner.locator(tid('bi-confirm')).isDisabled(), true, 'cannot confirm while a row waits for a choice')
// the picture shows where the selected row is
await row('盐酥鸡').locator('.st').click()
await owner.locator(tid('bi-box')).waitFor()
await shot(owner, 'ii3-review')
step('the five kinds of rows are marked; a possible duplicate blocks the import until the merchant chooses')

// a possible duplicate: compare, then "a different item"
await row('招牌珍珠奶茶').locator(tid('bi-compare')).click()
await owner.locator(tid('bi-cmp') + ' .box:has-text("珍珠奶茶")').nth(1).waitFor()
await shot(owner, 'ii4-compare')
await owner.click(`${tid('bi-cmp')} [data-opt=create]`)
await owner.click(tid('bi-cmp-ok'))
await owner.locator('.bi-row[data-row="招牌珍珠奶茶"][data-decision=create]').waitFor()
// the price that differs: take the printed price and the printed code
await row('冰柠檬茶').locator(tid('bi-compare')).click()
await owner.click(`${tid('bi-cmp')} [data-opt=update]`)
await owner.check(tid('bi-set-code'))
await owner.click(tid('bi-cmp-ok'))
await owner.locator('.bi-row[data-row="冰柠檬茶"][data-decision=update]').waitFor()
// the row without a price: type one in
await row('季节限定水果茶').locator('[data-f=price]').fill('128')
await row('季节限定水果茶').locator('[data-f=price]').blur()
await owner.locator('.bi-row[data-row="季节限定水果茶"][data-status=new]').waitFor()
// one row is not wanted
await row('薯条').locator('[data-f=decision]').selectOption('skip')
await owner.locator('.bi-row[data-row="薯条"][data-decision=skip]').waitFor()
await owner.locator(tid('bi-plan') + ':has-text("新增 10 件，改价 1 件，跳过 2 件")').waitFor()
step('the merchant decided every row: 10 to add, 1 price change, 2 skipped')

await owner.click(tid('bi-confirm'))
await owner.locator(tid('bi-price-changes') + ':has-text("冰柠檬茶")').waitFor()
expect(await owner.locator(tid('bi-publish')).isChecked(), false, 'new items are drafts unless the merchant says otherwise')
await shot(owner, 'ii5-confirm')
await owner.click(tid('bi-apply'))
await owner.locator(tid('bi-done') + ':has-text("新增 10 件")').waitFor()
await shot(owner, 'ii6-done')
let now = (await (await owner.request.get(`${api}/menu`, { headers: H })).json()).categories.flatMap(c => c.items)
const item = (name) => now.find(i => i.name === name)
expect(item('冰柠檬茶').price, 7400, 'the price was changed')
expect(item('冰柠檬茶').code, 'B1', 'the code was written')
expect(item('招牌珍珠奶茶').price, 11900, 'the lowest size is the price')
expect(item('招牌珍珠奶茶').groups[0].options.map(o => `${o.name}+${o.price_delta}`).join(','), '中+0,大+1500', 'the sizes')
expect(item('招牌珍珠奶茶').published, false, 'new items are drafts')
expect(item('季节限定水果茶').price, 12800, 'the typed price')
expect(item('薯条'), undefined, 'the skipped row was not imported')
expect(now.filter(i => i.name === '芋泥啵啵奶茶').length, 1, 'the existing item was not added twice')
step('everything was written in one go: 10 drafts with codes and sizes, one price and code changed, nothing twice')

// ---- taking it back ----
await owner.click(tid('bi-undo'))
await owner.locator(tid('bi-undo-dlg') + ':has-text("10 件")').waitFor()
await owner.click(tid('bi-undo-ok'))
await owner.locator(tid('bi-undone')).waitFor()
now = (await (await owner.request.get(`${api}/menu`, { headers: H })).json()).categories.flatMap(c => c.items)
expect(item('冰柠檬茶').price, 6900, 'the price is back')
expect(item('冰柠檬茶').code, '', 'the code is back')
expect(item('黑糖波霸鲜奶'), undefined, 'the new items are gone')
await owner.click(tid('bi-to-list'))
await owner.locator(tid('import-history') + ' tr[data-kind=image][data-status=undone]').first().waitFor()
await shot(owner, 'ii7-history')
step('the import was taken back: new items removed, price and code restored, the history says so')

// ---- a phone ----
const small = await open({ width: 390, height: 844 })
await signIn(small, 'owner3')
await small.goto(BASE + '/merchant/menu?tab=import'); await small.waitForSelector(tid('way-image'))
await small.click(tid('open-image-import'))
await small.setInputFiles(tid('bi-file'), [{ name: `price-list-phone-${stamp}.jpg`, mimeType: 'image/jpeg', buffer: await draw(list, 750 + (stamp % 7)) }])
await small.locator(`${tid('bi-pic')}[data-status=done]`).waitFor({ timeout: 60000 })
await small.click(tid('bi-next'))
await small.locator('.bi-row[data-row="冰柠檬茶"]').waitFor()
expect(await small.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), true, 'the review page fits a phone')
await shot(small, 'ii8-phone')
small.once('dialog', d => d.accept())
await small.click(tid('bi-giveup'))
await small.waitForSelector(tid('way-image'))
step('the review page fits a phone; an import can be given up')

// ---- the platform ----
const admin = await open({ width: 1360, height: 900 })
await signIn(admin, 'admin')
await admin.goto(BASE + '/admin/settings')
await admin.locator('[data-group=vision] [data-testid=state]:has-text("stub")').waitFor()
await admin.click(tid('vision-test'))
await admin.locator(tid('vision-test-result') + ':has-text("识别正常")').waitFor({ timeout: 30000 })
await admin.locator(tid('vision-usage') + ':has-text("近 30 天")').waitFor()
await shot(admin, 'ii9-admin-settings')
step('the settings page shows the model in use, tries it on a sample picture and sums up the usage')

const branches = (await (await admin.request.get(BASE + '/api/v1/admin/branches', { headers: { ...H, 'X-Session': 'admin' } })).json()).branches
const tea = branches.find(b => b.slug === 'tea')
await admin.goto(`${BASE}/admin/items?merchant_id=${tea.merchant_id}&branch_id=${tea.id}`)
await admin.click(tid('open-image-bulk'))
await admin.locator(`${tid('admin-bulk')} ${tid('import-history')} tr[data-kind=image]`).first().waitFor()
await admin.locator(`${tid('admin-bulk')} ${tid('open-image-import')}`).waitFor()
await shot(admin, 'ii10-admin-store')
step('a platform admin opens the same import panel for a store')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('E2E OK')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
