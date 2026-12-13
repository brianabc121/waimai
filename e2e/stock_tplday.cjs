// Templates on the daily checklist and on order days (出入库模板挂每日清单、
// 到订货日提醒, docs/INVENTORY_FORM_DESIGN.md §13.6, the third batch, part
// two), in a real browser. The owner puts three items on the cook's closing
// checklist: 按模板做单 (a write-off from the bar's template, goods in from
// the market's, a request). On the phone the write-off item opens the form
// filled from the template; written, it ticks the item with the document.
// The market's: 今天没有, done with none. A request is made in the back
// office only. In the back office the write-off from the template with
// nothing written is 今天没有. An order template set to remind on order
// days: its draft is on top of 进货 and the push's link opens it.
// Usage: BASE_URL=http://localhost:8080 [DATABASE_URL=...] node e2e/stock_tplday.cjs   (needs seed data;
// DATABASE_URL puts the order day's draft on 进货 as the reminder would)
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
    'Idempotency-Key': 'ktd-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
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
const ICE = `E2E 冰块 ${tag}`
const LEMON = `E2E 柠檬 ${tag}`
const MILK = `E2E 鲜奶 ${tag}`
const DAIRY = `E2E 牛奶行 ${tag}`
const BAR = `收档 · 吧台 ${tag}`
const MARKET = `菜市场早上 ${tag}`
const DAILY = `牛奶行 · 每天 ${tag}`
const CK = `E2E 收档 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
await owner.evaluate(() => { localStorage.setItem('kc.grid', '1'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.') || k.startsWith('kc.tpl.no.')) localStorage.removeItem(k) })

// ---- the goods, the supplier, the templates ----
const ice = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: ICE, unit: 'g' }), 'the ice')
const lemon = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: LEMON, unit: '个' }), 'the lemons')
const milk = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml', par_qty: 12000 * M,
  units: [{ name: '盒', factor: 1000 * M, buy_default: true }] }), 'the milk')
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [{ stock_item_id: ice.id, unit_qty: 5000 * M, amount: 5000 },
  { stock_item_id: lemon.id, unit_qty: 30 * M, amount: 3000 }, { stock_item_id: milk.id, unit_qty: 2000 * M, amount: 19000 }] }), 'some of each')
const dairy = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: DAIRY, terms: 'cash', order_before: '16:00',
  items: [{ stock_item_id: milk.id, unit_id: milk.units[0].id, main: true }] }), 'the dairy').id
const bar = must(await api(owner, 'POST', `${base}/stock/templates`, { kind: 'waste', name: BAR,
  lines: [{ stock_item_id: ice.id, how: 'blank' }, { stock_item_id: lemon.id, how: 'blank' }] }), 'the bar\'s write-off')
must(await api(owner, 'POST', `${base}/stock/templates`, { kind: 'receive', name: MARKET, supplier_name: '菜市场',
  lines: [{ stock_item_id: lemon.id, how: 'fixed', unit_qty: 20 * M }] }), 'the market\'s goods in')
const daily = must(await api(owner, 'POST', `${base}/stock/templates`, { kind: 'order', name: DAILY, supplier_id: dairy,
  lines: [{ stock_item_id: milk.id, unit_id: milk.units[0].id, how: 'par' }] }), 'the dairy\'s order')
step(`${ICE}, ${LEMON}, ${MILK} (usual 12 boxes, 2 in) from ${DAIRY}; templates ${BAR}, ${MARKET}, ${DAILY}`)

// ---- 到订货日提醒 on the order template ----
await owner.goto(BASE + '/merchant/stock/templates')
await owner.locator(`${tid('tpl-row')}[data-name="${DAILY}"]`).click()
const ed = owner.locator(tid('tpl-editor'))
await ed.waitFor()
await ed.locator(tid('tpl-remind')).check()
await shot(owner, 'ktd01-remind')
await owner.click(tid('tpl-post'))
await owner.locator(`${tid('tpl-row')}[data-name="${DAILY}"] ${tid('tpl-reminds')}`).waitFor()
ok((await api(owner, 'GET', `${base}/stock/templates?kind=order`)).body.templates.find(x => x.id === daily.id).remind, 'the order template reminds')
step(`${DAILY} reminds on order days: ⏰ on the list`)

// ---- the closing checklist: three items made from templates ----
const cookId = (await api(owner, 'GET', `${base}/staff`)).body.staff.find(x => x.username === 'kitchen1').id
const wasDaily = (await api(owner, 'GET', `${base}/staff`)).body.staff.find(x => x.username === 'kitchen1').stock_acts
must(await api(owner, 'PATCH', `${base}/staff/${cookId}`, { stock_acts: ['view', 'receive', 'waste', 'count', 'make'] }), 'the cook does daily stock work')
const ckList = must(await api(owner, 'POST', `${base}/checklists`, { name: CK, icon: '📦', status: 'on', split: 'shared', days_kind: 'daily',
  start_anchor: 'fixed', start_at: '00:00', due_min: 1439, close_min: 0, grace_min: 10, branches: [1], targets: [{ kind: 'user', user_id: cookId }],
  items: [{ name: '吧台报损', method: 'template', tpl_kind: 'waste', tpl_name: BAR },
    { name: '菜市场收货', method: 'template', tpl_kind: 'receive', tpl_name: MARKET },
    { name: '跟总店要货', method: 'template', tpl_kind: 'request', tpl_name: '要货 · 每天' }] }), 'the closing checklist')
expect(ckList.items[0].tpl_name, BAR, 'the item keeps its template')
await owner.goto(BASE + '/merchant/checklists')
await owner.click('[data-tab=lists]')
await owner.locator(`tr[data-list="${CK}"] [data-act=edit]`).click()
const editor = owner.locator(tid('ck-editor'))
await editor.locator(`${tid('ck-tpl')} [data-f=tpl-name]`).first().waitFor()
expect(await editor.locator(`${tid('ck-tpl')} [data-f=tpl-name]`).first().inputValue(), BAR, 'the editor shows the template\'s name')
await editor.locator('[data-item="0"]').scrollIntoViewIfNeeded()
await shot(owner, 'ktd02-ck-editor')
await owner.goto(BASE + '/merchant/stock')
step(`${CK} for the cook: 吧台报损 from ${BAR}, 菜市场收货 from ${MARKET}, 跟总店要货 (a request)`)

const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const ckMark = async (name) => {
  const day = (await api(cook, 'GET', '/work/checklists?branch=1')).body
  const out = []
  for (const r of day.runs.filter(x => x.name === CK && x.id && x.state !== 'missed')) {
    out.push(...(await api(cook, 'GET', `/work/checklist-runs/${r.id}`)).body.marks.filter(m => m.name === name))
  }
  return out
}
const openRun = async () => {
  await cook.goto(BASE + '/work')
  await cook.click(tid('tab-checklist'))
  await cook.locator(`[data-testid=work-checklist] [data-name="${CK}"]:not([data-state=missed])`).first().click()
}

// ---- 吧台报损 on the phone: the form filled from the bar's template ----
await openRun()
await cook.locator('[data-mark="吧台报损"] [data-act=template]').click()
await cook.locator(`${tid('ck-stock-hint')}:has-text("${BAR}")`).waitFor()
ok(await cook.locator(tid('ck-stock-none')).isVisible(), '今天没有 on the item')
await shot(cook, 'ktd03-ck-item')
await cook.click(tid('ck-go-stock'))
const wf = cook.locator(tid('waste-form'))
await wf.waitFor()
await wf.locator(`${tid('waste-notice')}:has-text("${BAR}")`).waitFor()
expect(await wf.locator(tid('waste-line')).count(), 2, 'the template\'s two rows')
expect(await wf.locator(`${tid('waste-post')}[data-none="1"]`).innerText(), '今天没有', 'nothing written: 今天没有')
await shot(cook, 'ktd04-waste-filled')
await wf.locator(tid('waste-qty')).nth(1).fill('3')
await wf.locator('[data-reason=spilled]').click()
ok(await wf.locator(`${tid('waste-post')}[data-none="1"]`).count() === 0, 'written: not 今天没有')
await wf.locator(tid('waste-post')).click()
await wf.locator(tid('waste-done')).waitFor()
await wf.locator(tid('waste-done-ok')).click()
await cook.locator(`${tid('work-stock-notice')}`).waitFor()
const wasteTick = (await ckMark('吧台报损')).find(m => m.status === 'done')
ok(wasteTick && /^BS-/.test(wasteTick.text) && wasteTick.stock.doc_no === wasteTick.text, 'the write-off ticked 吧台报损: ' + JSON.stringify(wasteTick))
step(`the cook opened 吧台报损 on the phone: the write-off filled from ${BAR} (今天没有 while blank), 3 lemons written off: ${wasteTick.text} ticked it`)

// ---- 菜市场收货: nothing bought today; 跟总店要货 is the back office's ----
await openRun()
await cook.locator('[data-mark="菜市场收货"] [data-act=template]').click()
await cook.click(tid('ck-stock-none'))
await cook.locator('[data-mark="菜市场收货"][data-state=done]').waitFor()
const none = (await ckMark('菜市场收货')).find(m => m.status === 'done')
ok(none && none.text === '' && !none.stock.doc_id, '今天没有: done with no document ' + JSON.stringify(none))
ok((await cook.locator('[data-mark="菜市场收货"]').innerText()).includes('今天没有'), 'the item says 今天没有')
await cook.locator('[data-mark="跟总店要货"] [data-act=template]').click()
await cook.locator(tid('ck-tpl-desk')).waitFor()
ok(await cook.locator(tid('ck-go-stock')).count() === 0, 'no request made on the workbench')
await shot(cook, 'ktd05-ck-none')
await cook.keyboard.press('Escape')
step('菜市场收货: 今天没有, done with no document; 跟总店要货 is made in the back office')

// ---- the back office: a write-off from the bar's template, nothing written ----
await owner.goto(`${BASE}/merchant/stock/waste?new=waste&tpl=${bar.id}`)
const page = owner.locator(tid('waste-form'))
await page.waitFor()
await owner.locator(`${tid('waste-notice')}:has-text("${BAR}")`).waitFor()
ok((await owner.locator(tid('waste-post')).innerText()).startsWith('今天没有'), 'the page\'s button says 今天没有')
await owner.click(tid('waste-post'))
await owner.locator(`${tid('stock-notice')}:has-text("今天没有")`).waitFor()
ok(!owner.url().includes('tpl='), 'the link is spent')
step(`the back office: ${BAR} opened from a link, nothing written: 今天没有, no document`)

// ---- 到订货日提醒: the draft on top of 进货, and the push's link ----
const tomorrow = new Date(Date.now() + 36 * 3600e3).toISOString().slice(0, 10)
const draft = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: dairy, deliver_on: tomorrow, template_id: daily.id, note: '',
  lines: [{ stock_item_id: milk.id, unit_id: milk.units[0].id, unit_qty: 10 * M, price: null }] }), 'the day\'s draft')
if (process.env.DATABASE_URL) {
  sql(`INSERT INTO stock_template_drafts (template_id, deliver_on, doc_id) VALUES (${daily.id}, '${tomorrow}', ${draft.id})`)
  await owner.goto(BASE + '/merchant/stock/buy')
  const due = owner.locator(`${tid('buy-order-due')}[data-doc="${draft.no}"]`)
  await due.waitFor()
  ok((await due.innerText()).includes(DAIRY) && (await due.innerText()).includes('16:00'), 'the line names the supplier and the time')
  await shot(owner, 'ktd06-buy-due')
  await due.locator('[data-act=open-due]').click()
  await owner.locator(`${tid('order-sheet')}[data-no="${draft.no}"][data-status=draft]`).waitFor()
  await owner.click(tid('order-close'))
  step(`进货 shows ${DAILY}'s draft ${draft.no} for ${tomorrow}, send by 16:00, and opens it`)
} else step('no DATABASE_URL: the order day\'s line on 进货 not shown')
await owner.goto(`${BASE}/merchant/stock/buy?v=orders&order=${draft.id}`)
await owner.locator(`${tid('order-sheet')}[data-no="${draft.no}"]`).waitFor()
step(`the push's link opens ${draft.no}`)

// ---- leave things as they were (the templates out of the next runs' first four) ----
await api(owner, 'PATCH', `${base}/staff/${cookId}`, { stock_acts: wasDaily ?? [] })
for (const x of (await api(owner, 'GET', `${base}/stock/templates`)).body.templates.filter(x => x.name.endsWith(tag))) {
  await api(owner, 'DELETE', `${base}/stock/templates/${x.id}`)
}
const gone = await api(owner, 'DELETE', `${base}/checklists/${ckList.id}`)
if (gone.status !== 204 && gone.status !== 200) await api(owner, 'POST', `${base}/checklists/${ckList.id}/status`, { on: false })

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock templates on the checklist and order days e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
