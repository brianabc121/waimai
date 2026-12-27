// The edges of the platform fee pages, the plaza's heat page and the store
// templates in a real browser (review d70f746 F18, F06…F09b, F15+F16, X1):
// answers that come late, twice or not at all; a filter typed and not looked
// for yet; days and hours by the right clock; a box emptied; a part of the
// platform's own that cannot be drawn; the editor closed while it saves.
// Most answers of the server are made up here, so that they come in the
// order each part is about; nothing of the demo store is changed but its
// template, put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/pages-edges.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const ONLY = process.env.ONLY ? new RegExp(process.env.ONLY) : null
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = [], failed = []
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const wait = (ms) => new Promise(r => setTimeout(r, ms))
// a drawing broken on purpose says so
const wanted = /favicon|Failed to load resource|net::ERR|cannot be drawn/
async function open(viewport = { width: 1440, height: 900 }, more = {}) {
  // no worker of the site between the page and the net: what is held back here is
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', serviceWorkers: 'block', ...more })
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  page.on('pageerror', e => { if (!wanted.test(e.message)) errors.push(`pageerror: ${e.message}`) })
  page.on('console', m => { if (m.type() === 'error' && !wanted.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const api = async (page, method, path, data, session = 'staff') => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': session } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.status() === 204 ? null : r.json()
}
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const until = async (what, f, ms = 8000) => {
  for (const end = Date.now() + ms; ;) {
    const v = await f()
    if (v) return v
    if (Date.now() > end) throw new Error(what)
    await wait(100)
  }
}
const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) }).catch(() => {})
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()

const admin = await open(), owner = await open(), cust = await open({ width: 390, height: 844 })
// someone in New York reads the platform's pages, which go by Manila's clock
const away = await open(undefined, { timezoneId: 'America/New_York' })
await Promise.all([login(admin, 'admin'), login(owner, 'owner1')])
await away.context().addCookies(await admin.context().cookies())
const all = [admin, owner, cust, away]
const part = async (name, f) => {
  if (ONLY && !ONLY.test(name)) return
  const s = Date.now()
  try { await f(); console.log(`✓ ${name} (${((Date.now() - s) / 1000).toFixed(1)}s)`) } catch (e) {
    failed.push(name)
    for (const [i, p] of all.entries()) if (!p.isClosed()) await shot(p, `pe-fail-${failed.length}-${i}`).catch(() => {})
    if (errors.length) console.log('    ' + errors.splice(0).slice(0, 3).join('\n    ').slice(0, 600))
    console.log(`✗ ${name}\n    ${String(e.message ?? e).split('\n').slice(0, 4).join('\n    ')}`)
  }
  for (const p of all) await p.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => {})
}
const bid = (await api(owner, 'GET', '/auth/me')).roles[0].branch_id

// ---- the platform's fee pages, with made-up books ----
const row = (o = {}) => ({ merchant_id: 7, merchant_name: '甲记', deleted: false, stores: 1, country: 'PH', currency: 'PHP', due: 650000, month_fee: 1000,
  mall_orders: 1, mall_fee: 1000, web_orders: 0, web_fee: 0, other_fee: 0, own_rate: false, limit: 500000, own_limit: false, level: 2, locked: true, ...o })
const line = (id, o = {}) => ({ id, journal_id: id, kind: 'fee_waive', at: '2026-12-20T04:00:00Z', amount: -100, due_after: 0, currency: 'PHP', merchant_id: 7,
  merchant_name: '甲记', branch_id: 0, branch_name: '', order_id: 0, order_no: '', public_no: '', order_kind: '', source: '', rate_bp: 0, base: 0, note: `第${id}行`, ...o })
const fb = (currency, o = {}) => ({ currency, due: 5000, month_fee: 0, month: [], waiting: 0, waiting_amount: 0, level: 0, locked: false, limit: 200000, own: false, ...o })
const sum = (id, books, o = {}) => ({ merchant_id: id, merchant_name: `${id} 号`, stores: 1, currency: books[0].currency, timezone: 'Asia/Manila', books, rates: [],
  stopped: false, locked: false, events: [], ...o })
const PASS = '2026-12-31T10:00:00Z' // 18:00 in Manila, 05:00 in New York
const merchants = (page, rows) => page.route('**/api/v1/admin/fees/merchants', r => json(r, { rows, totals: [{ currency: 'PHP', merchants: 1, month_fee: 0, owed: 0, prepaid: 0 },
  { currency: 'SGD', merchants: 1, month_fee: 0, owed: 0, prepaid: 0 }], stopped: 1, near: 0 }))
const books = (page, by) => page.route(/\/api\/v1\/admin\/fees\/merchants\/\d+$/, r => { const id = Number(r.request().url().split('/').pop()); return json(r, sum(id, by[id])) })

await part('a merchant let through reads "until", by Manila’s clock (F18-10, -24)', async () => {
  await merchants(away, [row({ pass_until: PASS })])
  await away.goto(BASE + '/admin/fees')
  await away.waitForSelector(tid('afee-merchant'))
  expect(await away.locator(tid('afee-row-locked')).count() === 0, 'it does not say "stopped"')
  const said = await text(away, tid('afee-row-pass'))
  expect(said.includes('18:00') || said.includes('6:00'), `until 18:00: "${said}"`)
  expect(!said.includes('05:00'), said)
  await shot(away, 'pe-01-pass')
})

await part('the lines: what is listed, not what is typed, goes on and into the file (F18-11, -12, -13, -15)', async () => {
  const urls = []
  await merchants(admin, [row({ currency: 'SGD' })])
  await books(admin, { 7: [fb('SGD'), fb('PHP')] })
  await admin.route('**/api/v1/admin/fees/lines*', async r => {
    const u = new URL(r.request().url()), before = Number(u.searchParams.get('before') ?? 0)
    urls.push(u.search)
    if (before) await wait(400)
    await json(r, before ? { lines: [line(before - 1), line(before - 2)], more: true } : { lines: [line(20), line(19)], more: true })
  })
  await admin.goto(BASE + '/admin/fees')
  await admin.click(tid('afee-open'))
  await admin.waitForSelector(tid('afee-book'))
  expect(await admin.locator(tid('afee-l-currency')).inputValue() === 'SGD', 'the currency that came with "看账" is on the form')
  // one day alone
  await admin.fill(tid('afee-l-from'), '2026-12-10')
  urls.length = 0
  await admin.click(tid('afee-l-go'))
  await until('the list is read again', () => urls.length === 1)
  expect(urls[0].includes('from=2026-12-10') && !urls[0].includes('to='), `from one day on: ${urls[0]}`)
  // "更多" of the list before stays, not to be pressed, until the lines and the book are both in
  await admin.waitForSelector(tid('afee-l-more') + ':enabled')
  // typed and not looked for: the next page and the file are of the list
  await admin.selectOption(tid('afee-l-kind'), 'fee_pay')
  expect(!(await admin.getAttribute(tid('afee-lines-file'), 'href')).includes('fee_pay'), 'the file is of the list')
  urls.length = 0
  // pressed twice
  await admin.evaluate(() => { const b = document.querySelector('[data-testid=afee-l-more]'); b.click(); b.click() })
  await until('the next page', async () => await admin.locator(tid('afee-line')).count() >= 4)
  await wait(600)
  expect(urls.length === 1 && !urls[0].includes('fee_pay') && urls[0].includes('from=2026-12-10'), `one page asked for, of the list: ${urls.join(' ')}`)
  expect(await admin.locator(tid('afee-line')).count() === 4, 'each line once')
  // the currency can be taken off again
  await admin.selectOption(tid('afee-l-currency'), '')
  await admin.click(tid('afee-l-go'))
  await until('every currency', () => urls.length > 1 && !urls[urls.length - 1].includes('currency='))
})

await part('the months of one merchant are not the next one’s "none yet" (F18-29)', async () => {
  await books(admin, { 7: [fb('PHP')], 8: [fb('SGD')] })
  await admin.route('**/api/v1/admin/fees/lines*', r => json(r, { lines: [], more: false }))
  await admin.route('**/statements*', r => json(r, { statements: [] }))
  await admin.goto(BASE + '/admin/fees?tab=lines&merchant=7')
  await admin.click(tid('afee-months'))
  await admin.waitForSelector(tid('fee-statements'))
  await admin.fill(tid('afee-l-merchant'), '8')
  await admin.click(tid('afee-l-go'))
  await admin.waitForSelector(`${tid('afee-book')}:has-text("8 号")`)
  expect(await admin.locator(tid('fee-statements')).count() === 0, 'its months are asked for, not said to be none')
})

await part('payments: the state picked last is the one listed (F18-19)', async () => {
  const pay = (id, status) => ({ id, merchant_id: 7, merchant_name: '甲记', branch_id: 0, branch_name: '', currency: 'PHP', source: 'platform', amount: 100, method: 'cash',
    ref_tail: '', proof: false, note: status, due_then: 0, status, decide_note: '', revoke_note: '', by: 'x', created_at: '2026-12-20T04:00:00Z' })
  await admin.route(/\/api\/v1\/admin\/fees\/payments(\?.*)?$/, async r => {
    const s = new URL(r.request().url()).searchParams.get('status') || 'submitted'
    if (s === 'rejected') await wait(900)
    await json(r, { payments: [pay(1, s)], more: false, waiting: 0 })
  })
  await admin.goto(BASE + '/admin/fees?tab=payments')
  await admin.waitForSelector(tid('afee-payment'))
  const pick = (s) => admin.locator(tid('afee-p-status')).evaluate((el, s) => {
    if (el.tagName === 'SELECT') { el.value = s; el.dispatchEvent(new Event('change', { bubbles: true })) } else el.querySelector(`[data-status="${s}"]`).click()
  }, s)
  await pick('rejected')
  await wait(100)
  await pick('confirmed')
  await wait(1300)
  expect((await text(admin, tid('afee-payment'))).includes('confirmed') || (await admin.getAttribute(tid('afee-payment'), 'data-status')) === 'confirmed',
    `the list: ${await text(admin, tid('afee-payment'))}`)
})

await part('a limit of its own keeps its end; "back to the wider rate" does not hold the box shut (F18-5, -21)', async () => {
  await books(admin, { 7: [fb('PHP', { own: true, limit: 800000, own_until: PASS, own_note: '老客户' })] })
  await admin.route('**/api/v1/admin/fees/lines*', r => json(r, { lines: [], more: false }))
  await admin.goto(BASE + '/admin/fees?tab=lines&merchant=7')
  await admin.click(tid('afee-own-open'))
  expect(await admin.inputValue(tid('afee-own-until')) === '2026-12-31T18:00', `its end: "${await admin.inputValue(tid('afee-own-until'))}"`)
  await admin.goto(BASE + '/admin/fees?tab=rates')
  await admin.selectOption(tid('afee-f-scope'), 'merchant')
  await admin.check(tid('afee-f-back'))
  await admin.selectOption(tid('afee-f-scope'), 'default')
  expect(await admin.isEnabled(tid('afee-f-rate')), 'the rate can be typed')
})

// ---- the store's fee page ----
const fees = (page, books, o) => page.route(new RegExp(`/api/v1/merchant/branches/${bid}/fees$`), r => json(r, sum(7, books, o)))
await part('a store that owes in two currencies pays either (F18-7), and "more" waits for the list (F18-14)', async () => {
  const urls = []
  await fees(owner, [fb('PHP', { due: 0 }), fb('SGD', { due: 12345, locked: true })], { stopped: true, locked: true })
  await owner.route('**/fees/lines*', async r => {
    const u = new URL(r.request().url())
    urls.push(u.search)
    if (u.searchParams.get('kind')) await wait(700)
    await json(r, { lines: u.searchParams.get('kind') ? [line(9, { kind: 'fee_pay', note: '付款' })] : [line(20), line(19)], more: true })
  })
  await owner.route('**/fees/pay-accounts*', r => json(r, { accounts: [{ id: 1, country: 'SG', currency: 'SGD', title: `收 ${new URL(r.request().url()).searchParams.get('currency')}`,
    holder: 'x', account_no: '1', note: '', qr: false, active: true, sort: 0 }] }))
  await owner.goto(BASE + '/merchant/fees')
  await owner.waitForSelector(tid('fees-due'))
  // the book that stopped the merchant is the one shown and paid
  expect((await text(owner, tid('fees-due'))).includes('123.45'), `the one that stopped it: ${await text(owner, tid('fees-due'))}`)
  await shot(owner, 'pe-02-two-books')
  await owner.click(tid('fees-pay'))
  await owner.waitForSelector(`${tid('fee-pay')} :text("收 SGD")`)
  expect(await owner.inputValue(tid('fee-pay-amount')) === '123.45', 'and what is owed in it')
  await owner.click(tid('fee-pay-close'))
  await owner.click(`${tid('fees-book')}[data-currency=PHP]`)
  await until('the other one', async () => !(await text(owner, tid('fees-due'))).includes('123.45'))
  // a kind picked, "more" pressed before its lines came
  await owner.waitForSelector(tid('fees-more'))
  await owner.selectOption(tid('fees-kind'), 'fee_pay')
  await owner.evaluate(() => document.querySelector('[data-testid=fees-more]')?.click())
  await wait(1500)
  expect(await owner.locator(tid('fees-line')).evaluateAll(l => l.every(x => x.dataset.kind === 'fee_pay')), 'only the kind picked is listed')
})

await part('the ways to pay not read is not "none set" (F18-20); a picture that opens nowhere is said so (F18-27)', async () => {
  let down = true
  await fees(owner, [fb('PHP')])
  await owner.route('**/fees/lines*', r => json(r, { lines: [], more: false }))
  await owner.route('**/fees/pay-accounts*', r => down ? json(r, { error: { code: 'INTERNAL', message: 'down' } }, 500)
    : json(r, { accounts: [{ id: 1, country: 'PH', currency: 'PHP', title: 'GCash', holder: 'x', account_no: '0917', note: '', qr: false, active: true, sort: 0 }] }))
  await owner.goto(BASE + '/merchant/fees')
  await owner.click(tid('fees-pay'))
  await owner.waitForSelector(tid('fee-pay-failed'))
  expect(await owner.locator(tid('fee-pay-none')).count() === 0, 'it does not say the platform has none')
  down = false
  await owner.click(tid('fee-pay-retry'))
  await owner.waitForSelector(`${tid('fee-pay')} :text("GCash")`)
  await owner.setInputFiles(`${tid('fee-pay')} input[type=file]`, { name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('not a picture') })
  await owner.waitForSelector(tid('fee-pay-error'))
  expect((await text(owner, tid('fee-pay-error'))).includes('图片打不开'), await text(owner, tid('fee-pay-error')))
})

// ---- the plaza's heat ----
const heat = (await api(admin, 'GET', '/admin/community/heat/rules', undefined, 'admin')).defaults
const hot = (id, o = {}) => ({ id, by: 'customer', author: `作者${id}`, body: `动态 ${id}`, country: 'PH', city: 'Makati', plaza_id: 1, heat: 5, tier: 0, reach_km: 0, mode: 'auto',
  created_at: '2026-12-24T04:00:00Z', at: '2026-12-24T04:00:00Z', live: true, takes: true, far_ok: true, ok_km: 0, lines: [], curve: [], log: [], today: 0, new_pct: 0, reports: 0, reach_tier: 0, store: false, cities: 0, city_list: [], report_heat: 0, far_pct: 0, set_km: 0, topic: 'show', status: 'published',
  base: 5, q: 100, people: 2, views: 2, far_views: 0, far_q: 0, form: 'note', avg: 0.2, cuts: [80], next: 75, next_people: 28, ...o })
await part('a post opened next does not read "done", and with a table of no distances a push is to 周边, never 0 km (F06…-1, -4)', async () => {
  const real = (await api(admin, 'GET', '/admin/community/heat/posts', undefined, 'admin'))
  // 热度 2.0: the table may be 全国 alone; the box then offers 周边, 全国 and 各地
  const rules = { ...real.rules, tiers: [{ scope: 'country', heat: 5, people: 1, gate: 'auto' }] }
  await admin.route(/\/heat\/posts\?.*$/, r => json(r, { ...real, rules, total: 2, posts: [hot(1), hot(2)] }))
  await admin.route(/\/heat\/posts\/\d+$/, r => json(r, { ...hot(Number(r.request().url().split('/').pop())), rules }))
  const sent = []
  await admin.route(/\/heat\/posts\/\d+\/reach$/, r => { sent.push(r.request().postDataJSON()); return json(r, { ...hot(1, { mode: 'manual', reach_km: heat.near_km }), rules }) })
  await admin.goto(BASE + '/admin/community/heat')
  await admin.click(tid('cyh-tab-posts'))
  await admin.click(`${tid('cyh-post')}[data-id="1"] ${tid('cyh-post-open')}`)
  await admin.click(tid('cyh-x-push'))
  expect(await admin.locator(tid('cyh-act-km')).evaluate(e => e.selectedOptions[0]?.value) === 'near', 'the box says 周边')
  expect((await admin.locator(`${tid('cyh-act-km')} option`).evaluateAll(os => os.map(o => o.value))).join() === 'near,country,world', 'with no distance in the table, none is offered')
  await admin.click(tid('cyh-act-send'))
  await admin.waitForSelector(tid('cyh-act-done'))
  expect(sent[0]?.scope === 'near' && sent[0].km === undefined, `and that is sent: ${JSON.stringify(sent[0])}`)
  await admin.click(tid('cyh-detail-close'))
  await admin.click(`${tid('cyh-post')}[data-id="2"] ${tid('cyh-post-open')}`)
  await admin.waitForSelector(`${tid('cyh-detail')}:has-text("动态 2")`)
  expect(await admin.locator(tid('cyh-act-done')).count() === 0, 'nothing was done to this one')
  // a date: without one there is nothing to confirm, and the last day offered is taken
  await admin.click(tid('cyh-x-local'))
  await admin.fill(tid('cyh-act-note'), '同城活动')
  await admin.selectOption(tid('cyh-act-days'), '-1')
  expect(await admin.isDisabled(tid('cyh-act-send')), 'a date is needed first')
  const last = await admin.getAttribute(tid('cyh-act-date'), 'max')
  await admin.fill(tid('cyh-act-date'), last)
  sent.length = 0
  await admin.click(tid('cyh-act-send'))
  await until('it is sent', () => sent.length)
  expect(Date.parse(sent[0].until) <= Date.now() + 30 * 86400_000, `30 days from now at most: ${sent[0].until}`)
})
await part('an emptied box is not 0; the numbers are tried once, and a failed try says so (F06…-8, -12, -13)', async () => {
  const tries = []
  await admin.route('**/heat/try', async r => { tries.push(1); await wait(300); await json(r, { error: { code: 'INTERNAL', message: 'down' } }, 500) })
  await admin.goto(BASE + '/admin/community/heat?tab=rules')
  await admin.fill(tid('cyh-pt-like'), '')
  await admin.waitForSelector(tid('cyh-missing'))
  expect(await admin.isDisabled(tid('cyh-save')) && await admin.isDisabled(tid('cyh-try')), 'neither saved nor tried')
  await admin.fill(tid('cyh-pt-like'), '2')
  await admin.click(tid('cyh-try'))
  await admin.waitForSelector(tid('cyh-error'))
  await wait(500)
  expect(tries.length === 1, `tried ${tries.length} times`)
  expect(!(await admin.innerText(tid('community-heat'))).includes('正在算'), 'nothing is being worked out')
})

// ---- the head office's menu ----
await part('the head office reads 平台服务费, not a code (F06…-11)', async () => {
  const tag = Date.now().toString(36)
  await api(admin, 'POST', '/admin/merchants', { merchant_name: `边角 ${tag}`, branch_name: '总店', slug: `pe-a-${tag}`, timezone: 'Asia/Manila', currency: 'PHP',
    owner: { username: `pe${tag}`, password: 'demo1234', display_name: '边老板' } }, 'admin').then(m => api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`,
    { name: 'BGC 店', slug: `pe-b-${tag}`, timezone: 'Asia/Manila', currency: 'PHP' }, 'admin'))
  const boss = await open()
  await login(boss, `pe${tag}`)
  await boss.goto(BASE + '/login/pick')
  await boss.click(tid('pick-hq'))
  await boss.waitForSelector(tid('hq-nav-fees'), { state: 'attached' })
  const said = await boss.locator(tid('hq-nav-fees')).textContent()
  expect(said.trim() === '平台服务费', `the menu: "${said}"`)
  await boss.context().close()
})

// ---- the store templates ----
const base = `/merchant/branches/${bid}/themes`
const was = (await api(owner, 'GET', base)).channels.find(c => c.channel === 'delivery').published
// a store page in one of the templates the demo store is not offered: the
// store's own answer with another look in it
const wear = (page, key, tokens, sections) => page.route(/\/api\/v1\/stores\/makati(\?.*)?$/, async r => {
  const res = await r.fetch(), s = await res.json()
  s.theme = { ...s.theme, key, version: '', preset: '', tokens: { ...s.theme.tokens, ...tokens }, settings: {}, sections: sections.map(type => ({ id: type, type, settings: {} })) }
  await json(r, s)
})
try {
  await part('an offer that cannot be drawn takes its sheet away, not the store’s template (F15+F16-1)', async () => {
    await wear(cust, 'quick', {}, ['goods'])
    await cust.addInitScript(() => {
      const whole = Number.isInteger
      // every amount of money is written with it (moneyFmt.ts)
      Number.isInteger = v => { if (window.__boom) throw new Error('cannot be drawn'); return whole(v) }
    })
    await cust.goto(BASE + '/s/makati')
    await cust.waitForSelector('.qk-list [data-hm=item]')
    await cust.waitForSelector('.qk-deal')
    await cust.evaluate(() => { window.__boom = true; document.querySelector('.qk-deal').click() })
    await wait(500)
    await cust.evaluate(() => { window.__boom = false })
    await wait(300)
    expect(await cust.locator('.qk-list').count() === 1, 'the page is still the store’s template')
    await shot(cust, 'pe-03-sheet')
  })
  await part('a dark scheme’s side basket is dark on white; a 拼单 not read is not one that closed (F15+F16-3, -10)', async () => {
    const pc = await open({ width: 1366, height: 900 })
    all.push(pc)
    await wear(pc, 'quick', { bg: '#0f141b', surface: '#161e29', ink: '#e6edf3', muted: '#9aa7b4', line: '#26313d' }, ['goods'])
    await pc.goto(BASE + '/s/makati')
    await pc.waitForSelector('.hm-side')
    const lum = (sel, what) => pc.locator(sel).first().evaluate((e, what) => {
      const [r, g, b] = getComputedStyle(e)[what].match(/[\d.]+/g).map(Number)
      return (r * 2 + g * 5 + b) / 8
    }, what)
    const paper = await lum('.hm-side', 'backgroundColor'), ink = await lum('.hm-side h2, .hm-side', 'color')
    expect(paper > 200 && ink < 100, `ink ${ink} on ${paper}`)
    await shot(pc, 'pe-04-dark')
    // F15+F16-10: a 拼单 whose answer does not come is not one that closed
    let asked = 0
    await pc.route('**/go-links/*', r => { asked++; return r.abort() })
    await pc.goto(BASE + '/s/makati?run=abcdefgh')
    await pc.waitForSelector('.hm-side')
    await until('the run is asked for', () => asked)
    await wait(2500)
    expect(!(await pc.innerText('body')).includes('已截单'), 'it does not say the run closed')
    await pc.context().close()
  })
  await part('the editor closed while it saves sends the change; a fast clock does not reload the preview (F15+F16-8, -9)', async () => {
    const ed = await open()
    all.push(ed)
    await ed.context().addCookies(await owner.context().cookies())
    // the computer's clock is an hour fast
    await ed.clock.install({ time: Date.now() + 3600_000 })
    const put = [], links = []
    await ed.route('**/themes/delivery', async r => {
      if (r.request().method() !== 'PUT') return r.continue()
      put.push(r.request().postData())
      if (put.length === 1) return // never answered
      await r.continue()
    })
    ed.on('request', r => { if (r.method() === 'POST' && /\/themes\/delivery\/preview/.test(r.url())) links.push(r.url()) })
    await ed.goto(BASE + '/merchant/templates/edit/delivery')
    await ed.waitForSelector('iframe[data-test=frame]')
    await ed.clock.runFor(1000)
    expect(links.length >= 1, 'the preview’s link is asked for')
    const n = links.length
    for (let i = 0; i < 5; i++) { await ed.clock.runFor(30_000); await wait(200) }
    expect(links.length === n, `asked for ${links.length - n} times more in two and a half minutes`)
    await ed.locator('[data-setting=layout] button:not(.on)').first().click()
    await ed.clock.runFor(1000)
    await until('the save is on its way', () => put.length === 1)
    await ed.evaluate(() => window.dispatchEvent(new Event('pagehide')))
    await until('the change is sent as the page goes', () => put.length >= 2, 3000)
    await ed.context().close()
  })
} finally {
  if (was) {
    await api(owner, 'PUT', `${base}/delivery`, was).then(() => api(owner, 'POST', `${base}/delivery/publish`)).catch(e => console.log(String(e)))
  }
}

if (failed.length) throw new Error(`${failed.length} parts failed`)
expect(!errors.length, 'errors on the pages:\n' + errors.join('\n'))
await browser.close()
console.log('page edges: all good')

})().catch(e => { console.error(e); process.exit(1) })
