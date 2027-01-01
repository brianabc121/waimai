// 盘点：键盘、按位置分人、路线顺序 (docs/INVENTORY_FORM_DESIGN.md §9, Q9–Q11,
// the fourth batch, part two), in a real browser, with a merchant made
// through the platform's API. The owner sets the route of 每天收档 on the
// count sheet: 吧台 before 冷藏柜, 杯盖 first in 吧台, 阿明 counts 冷藏柜 and
// 小红 吧台, 干货架 given to nobody. 小红 on her phone starts from the
// places: hers is 吧台; on the keypad 杯盖 is 3×3 packs and 93 loose
// (993), 果糖 none left (0), 红茶叶 500; 吧台 counted, back to the places.
// 干货架: 我来盘这里, its second line put first for this count only, both
// counted on a slow line, the keys pressed at once after 下一个 going into
// the next line. The owner, at the counter on the computer's cards, puts 冷藏柜's
// second line first and keeps it for the sheet. 阿明 counts 冷藏柜 on his phone and
// hands it in: nothing left, no question.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_countsplit.cjs   (needs seed data)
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
    'Idempotency-Key': 'kcr-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2ecr${tag}`
const MING = `e2ecrm${tag}`
const HONG = `e2ecrh${tag}`
const SHEET = `每天收档 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant; the owner turns stock on, adds 阿明 and 小红 ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 盘点 ${tag}`, branch_name: '总店', slug: `e2ecr-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => localStorage.setItem('kc.grid', 'cards'))
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5 }), 'stock on: settings')
const staff = {}
for (const [user, name] of [[MING, '阿明'], [HONG, '小红']]) {
  const id = must(await api(owner, 'POST', `${base}/staff`, { username: user, password: 'demo1234', display_name: name, role: 'staff' }), name).id
  must(await api(owner, 'PATCH', `${base}/staff/${id}`, { stock_acts: ['view', 'receive', 'waste', 'count', 'make'] }), `${name} does daily stock work`)
  staff[name] = id
}
const place = {}
for (const p of ['冷藏柜', '吧台', '干货架']) place[p] = must(await api(owner, 'POST', `${base}/stock/places`, { name: p }), p).id
const item = {}
for (const [name, cls, unit, where, units] of [['鲜奶', 'raw', 'ml', '冷藏柜', [{ name: '盒', factor: 1000 * M }]], ['熟珍珠', 'raw', 'g', '冷藏柜'],
  ['果糖', 'raw', 'ml', '吧台'], ['杯盖', 'pack', '个', '吧台', [{ name: '包', factor: 100 * M }]], ['红茶叶', 'raw', 'g', '吧台'],
  ['生珍珠', 'raw', 'g', '干货架'], ['杯子', 'pack', '个', '干货架']]) {
  item[name] = must(await api(owner, 'POST', `${base}/stock/items`, { class: cls, name: `${name} ${tag}`, unit, units: units ?? [],
    places: [place[where]] }), name).id
}
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: Object.values(item).map(id => ({ stock_item_id: id,
  unit_qty: 1000 * M, amount: 1000 })) }), 'some of each')
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: SHEET, item_ids: Object.values(item) }), 'the sheet')
step(`${SHEET}: 冷藏柜 鲜奶 熟珍珠, 吧台 果糖 杯盖 红茶叶, 干货架 生珍珠 杯子`)

// ---- the owner sets the route: 吧台 first, 杯盖 first in it; 冷藏柜 阿明, 吧台 小红 ----
await owner.goto(BASE + '/merchant/stock/count')
await owner.locator(`${tid('count-sheets')} [data-sheet="${SHEET}"] [data-act=edit]`).click()
const sf = owner.locator(tid('count-sheet-form'))
const rp = (name) => sf.locator(`${tid('count-route-place')}[data-place="${name}"]`)
await rp('吧台').waitFor()
const placesNow = async () => sf.locator(tid('count-route-place')).evaluateAll(es => es.map(e => e.getAttribute('data-place')))
expect((await placesNow()).join(','), '冷藏柜,吧台,干货架', 'as the store sorts its places')
await rp('吧台').locator('[data-act=place-up]').click()
expect((await placesNow()).join(','), '吧台,冷藏柜,干货架', '吧台 moved first')
const lid = `杯盖 ${tag}`
for (let i = 0; i < 3; i++) {
  const names = await rp('吧台').locator('.ritem').evaluateAll(es => es.map(e => e.getAttribute('data-stock')))
  if (names[0] === lid) break
  await rp('吧台').locator(`.ritem[data-stock="${lid}"] [data-act=up]`).click()
}
await rp('冷藏柜').locator(tid('count-route-who')).selectOption(String(staff['阿明']))
await rp('吧台').locator(tid('count-route-who')).selectOption(String(staff['小红']))
await sf.screenshot({ path: `${SHOTS}/kcr01-route.png` })
await sf.locator(tid('count-sheet-save')).click()
await sf.waitFor({ state: 'detached' })
let route = must(await api(owner, 'GET', `${base}/stock/count-sheets/${sheet.id}/route`), 'the route').places
expect(route.map(p => p.name).join(','), '吧台,冷藏柜,干货架', 'the route kept')
expect(route[0].items[0].id, item['杯盖'], '杯盖 first in 吧台')
ok(route[0].user_id === staff['小红'] && route[1].user_id === staff['阿明'] && route[2].user_id == null, 'who counts each: ' + JSON.stringify(route))
step('the owner set the route on the count sheet: 吧台 first with 杯盖 first, 冷藏柜 阿明, 吧台 小红, 干货架 nobody')

// ---- 小红 on her phone: the places first; 吧台 on the keypad ----
const hong = await open({ width: 390, height: 844 })
await login(hong, HONG, '?next=/work')
await hong.waitForURL('**/work**')
await hong.goto(BASE + '/work')
await hong.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
if (await hong.locator(tid('tab-me')).count()) await hong.click(tid('tab-me'))
await hong.locator(`${tid('work-stock')} [data-sheet="${SHEET}"] [data-act=count]`).click()
const run = hong.locator(tid('count-run'))
const card = (name) => run.locator(`${tid('count-place')}[data-place="${name}"]`)
await card('吧台').waitFor()
expect((await run.locator(tid('count-place')).evaluateAll(es => es.map(e => e.getAttribute('data-place')))).join(','), '吧台,冷藏柜,干货架', 'the places in the route\'s order')
ok(await card('吧台').getAttribute('data-mine') === '1', '吧台 is hers')
ok((await card('冷藏柜').innerText()).includes('分给 阿明'), '冷藏柜 is 阿明\'s')
expect(await card('干货架').getAttribute('data-state'), 'nobody', '干货架: nobody yet')
await shot(hong, 'kcr02-places')
await card('吧台').click()
const line = (name) => run.locator(`[data-stock="${name} ${tag}"]`)
await line('杯盖').waitFor()
expect(await run.locator('[data-line]').first().getAttribute('data-stock'), lid, '杯盖 first')
ok(await run.locator(`[data-stock="鲜奶 ${tag}"]`).count() === 0, 'only 吧台\'s lines')
const pad = run.locator(tid('count-pad'))
const keys = async (s) => { for (const k of s) await pad.locator(`[data-key="${k}"]`).click() }
await line('杯盖').locator('input[data-unit="包"]').click()
await keys('3×3')
expect(await line('杯盖').locator('input[data-unit="包"]').inputValue(), '3×3', 'what was pressed shows')
await line('杯盖').locator('input[data-unit=base]').click()
await line('杯盖').locator(`${tid('count-calc')}:has-text("3×3 包 = 9 包")`).waitFor()
await keys('93')
await shot(hong, 'kcr03-keypad')
await run.locator(tid('count-next')).click()
await line('杯盖').and(run.locator('.on')).waitFor()
await hong.waitForFunction((s) => document.activeElement?.closest('[data-line]')?.getAttribute('data-stock') === s, `果糖 ${tag}`, { timeout: 5000 })
  .catch(() => { throw new Error('下一个: 果糖') })
await pad.locator('[data-key=none]').click()
await line('果糖').and(run.locator('.on')).waitFor()
await keys('500')
await run.locator(tid('count-next')).click()
await card('吧台').waitFor()
expect(await card('吧台').getAttribute('data-state'), 'done', '吧台 counted, back to the places')
const openID = must(await api(hong, 'GET', `/work/branches/${bid}/stock/count-sheets`), 'the sheets').sheets.find(s => s.name === SHEET).open.id
let count = must(await api(hong, 'GET', `/work/branches/${bid}/stock/counts/${openID}`), 'the count')
const lineQty = (name) => count.lines.find(l => l.stock_item_id === item[name]).qty
expect(lineQty('杯盖'), 993 * M, '杯盖: 3×3 packs of 100 and 93 = 993')
expect(lineQty('果糖'), 0, '果糖: none left, 0 (not "not counted")')
expect(lineQty('红茶叶'), 500 * M, '红茶叶 500 g')
step('小红 started from the places (吧台 hers): 杯盖 3×3 包 + 93 = 993 on the keypad, 果糖 没有了 (0), 红茶叶 500; 吧台 counted, back to the places')

// ---- 干货架: 我来盘这里; its second line put first, for this count only ----
const names = (r) => r.locator('[data-line]').evaluateAll(es => es.map(e => e.getAttribute('data-stock')))
const idOf = (stock) => item[stock.slice(0, -tag.length - 1)]
await card('干货架').locator(tid('count-take')).click()
await line('生珍珠').waitFor()
await run.locator(tid('count-reorder')).click()
const shelfWas = await names(run)
expect(shelfWas.length, 2, '干货架 has two lines')
await run.locator(`[data-stock="${shelfWas[1]}"] [data-act=up]`).click()
expect((await names(run)).join(','), [shelfWas[1], shelfWas[0]].join(','), 'the second line moved first')
await shot(hong, 'kcr04-reorder')
await run.locator(tid('count-reorder')).click()
await run.locator(`${tid('count-note')}:has-text("只改了这一次")`).waitFor()
// a slow line: each line written answers 1.5 s late. 下一个 moves on once the
// line in hand is taken; the keys pressed right after it wait and go into
// the next line, not into the one on its way (they went into 杯子 before:
// "2000+" there and 生珍珠 left with 500, 2026-12-24)
let slow = 0
await hong.route('**/stock/counts/*/lines/*', async (r) => { slow++; await new Promise(s => setTimeout(s, 1500)); await r.continue() })
// 没有了 pressed twice on the slow line: the second press is not of the next
// row, which nobody has looked at yet (it wrote 0 there before: review
// d70f746 F05a+F05b-1)
await line('杯子').locator('input').first().click()
await pad.locator('[data-key=none]').click()
await pad.locator('[data-key=none].wait').waitFor()
await pad.locator('[data-key=none]').click()
await hong.waitForFunction((s) => document.activeElement?.closest('[data-line]')?.getAttribute('data-stock') === s, `生珍珠 ${tag}`, { timeout: 5000 })
  .catch(() => { throw new Error('没有了: on to 生珍珠') })
await hong.waitForTimeout(1800)
count = must(await api(hong, 'GET', `/work/branches/${bid}/stock/counts/${count.id}`), 'the count')
expect(lineQty('杯子'), 0, '杯子: none left')
expect(count.lines.find(l => l.stock_item_id === item['生珍珠']).qty ?? null, null, '生珍珠 is still not counted after 没有了 pressed twice')
await line('杯子').locator('input').first().click()
await pad.locator('[data-key=back]').click()
await keys('120')
await run.locator(tid('count-next')).click()
await keys('2000+500')
await run.locator(tid('count-next')).click()
await card('干货架').and(run.locator('[data-state=done]')).waitFor()
await hong.unroute('**/stock/counts/*/lines/*')
ok(slow >= 3, 'the lines went through the slow line: ' + slow)
count = must(await api(hong, 'GET', `/work/branches/${bid}/stock/counts/${count.id}`), 'the count')
const shelf = count.places.find(p => p.name === '干货架')
ok(shelf.by_id === staff['小红'] && shelf.counted === 2, '干货架 taken by 小红 and counted: ' + JSON.stringify(shelf))
expect(lineQty('生珍珠'), 2500 * M, '生珍珠 2000+500 = 2500 g, pressed at once after 下一个 on a slow line')
expect(lineQty('杯子'), 120 * M, '杯子 120: nothing pressed after 下一个 went into it')
const order = count.lines.map(l => l.stock_item_id)
ok(order.indexOf(idOf(shelfWas[1])) < order.indexOf(idOf(shelfWas[0])), 'the count has the moved line first')
route = must(await api(owner, 'GET', `${base}/stock/count-sheets/${sheet.id}/route`), 'the route').places
ok(route[2].items[0].id === idOf(shelfWas[0]), 'the sheet as it was')
await shot(hong, 'kcr05-places-done')
step(`小红 took 干货架 (我来盘这里), put ${shelfWas[1]} first for this count only, counted both; the sheet's order stays`)

// ---- the owner at the counter: 冷藏柜's second line first, kept for the sheet ----
await owner.goto(BASE + '/merchant/stock/count')
await owner.locator(`${tid('count-sheets')} [data-sheet="${SHEET}"] [data-act=continue]`).click()
const orun = owner.locator(tid('count-run'))
await orun.locator(`${tid('count-place')}[data-place="冷藏柜"]`).click()
await orun.locator(`[data-stock="熟珍珠 ${tag}"]`).waitFor()
ok(await orun.locator(tid('count-pad')).count() === 0, 'no keypad on the computer')
await orun.locator(tid('count-reorder')).click()
const fridgeWas = await names(orun)
expect(fridgeWas.length, 2, '冷藏柜 has two lines')
await orun.locator(`[data-stock="${fridgeWas[1]}"] [data-act=up]`).click()
await orun.locator(tid('count-reorder')).click()
await orun.locator(`${tid('count-note')}:has-text("盘点表的顺序改好了")`).waitFor()
route = must(await api(owner, 'GET', `${base}/stock/count-sheets/${sheet.id}/route`), 'the route').places
expect(route[1].items.map(x => x.id).join(','), [idOf(fridgeWas[1]), idOf(fridgeWas[0])].join(','), '冷藏柜 as the owner put it, for the sheet')
expect(route.map(p => p.name).join(','), '吧台,冷藏柜,干货架', 'the places as they were')
step(`the owner put ${fridgeWas[1]} first in 冷藏柜 and kept it for the count sheet (以后都照这个顺序)`)

// ---- 阿明 counts 冷藏柜 and hands it in ----
const ming = await open({ width: 390, height: 844 })
await login(ming, MING, '?next=/work')
await ming.waitForURL('**/work**')
await ming.goto(BASE + '/work')
await ming.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
if (await ming.locator(tid('tab-me')).count()) await ming.click(tid('tab-me'))
await ming.locator(`${tid('work-stock')} [data-sheet="${SHEET}"] [data-act=count]`).click()
const mrun = ming.locator(tid('count-run'))
const mcard = mrun.locator(`${tid('count-place')}[data-place="冷藏柜"]`)
await mcard.waitFor()
ok(await mcard.getAttribute('data-mine') === '1', '冷藏柜 is his')
expect(await mrun.locator(`${tid('count-place')}[data-state=done]`).count(), 2, '吧台 and 干货架 counted by 小红')
ok((await mrun.locator(tid('count-submit')).innerText()).includes('还有 1 处没盘完'), 'the button says what is left')
await mcard.click()
const mpad = mrun.locator(tid('count-pad'))
await mrun.locator(`[data-stock="熟珍珠 ${tag}"] input`).first().click()
for (const k of '800') await mpad.locator(`[data-key="${k}"]`).click()
// the next key pressed at once after 下一个 (it waits for 下一个, whatever the line)
await mrun.locator(tid('count-next')).click()
for (const k of '9') await mpad.locator(`[data-key="${k}"]`).click()
await mrun.locator(tid('count-next')).click()
await mrun.locator(`${tid('count-place')}[data-place="冷藏柜"][data-state=done]`).waitFor()
expect((await mrun.locator(tid('count-submit')).innerText()).trim(), '交上', 'all counted')
await mrun.locator(tid('count-submit')).click()
await ming.locator(`${tid('work-stock-notice')}:has-text("已交上")`).waitFor()
count = must(await api(owner, 'GET', `${base}/stock/counts/${count.id}`), 'the count')
expect(count.status, 'submitted', 'handed in')
expect(lineQty('鲜奶'), 9000 * M, '鲜奶 9 盒')
expect(lineQty('熟珍珠'), 800 * M, '熟珍珠 800 g: the 9 pressed after 下一个 went into 鲜奶')
ok(count.lines.filter(l => l.qty != null).length === 7, 'all seven counted')
step('阿明 counted 冷藏柜 (熟珍珠 800, 鲜奶 9 盒) and handed it in: all counted, no question')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_countsplit: all good')
})().catch(e => { console.error(e); process.exit(1) })
