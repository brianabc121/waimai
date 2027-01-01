// The edges of 房屋, 黄页, the list beside 关注 and the community's back office
// in a real browser (review 1184f67 F26a): a size when the place picked is in
// a country of the other unit; a chat's first words sent with the line down;
// an interest taken out; the recommendation rules changed twice; the rules of
// 冷启动 typed and not saved; a list that moved by more than a page; the
// server in trouble as papers are refused; a tier under one of 1%; a shop
// open till midnight; a sheet of homes listed part by part.
// Most answers of the server are made up here; nothing of the demo store is
// changed.
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-edges.cjs   (needs seed data)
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
const stamp = Date.now() % 1e6
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
// the last one: a file held back here (ypChat-) that Chrome then keeps as
// failed; the chat's page is loaded again for it (src/stale.ts), and the
// router says what it did not get before the page goes
const wanted = /favicon|Failed to load resource|net::ERR|dynamically imported module|Couldn't resolve component "default" at "\/me\/yp-chats/
async function open(viewport = { width: 1440, height: 900 }) {
  // no worker of the site between the page and the net: what is held back here is
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', serviceWorkers: 'block', geolocation: MAKATI, permissions: ['geolocation'] })
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  page.on('pageerror', e => { if (!wanted.test(e.message)) errors.push(`pageerror: ${e.message}`) })
  page.on('console', m => { if (m.type() === 'error' && !wanted.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = async (page, method, path, data, session) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...session ? { 'X-Session': session } : {} } })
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
async function customer(page, name) {
  await page.goto(BASE + '/account/login?next=/me')
  await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  await api(page, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}` })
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
const down = (route) => json(route, { error: { code: 'INTERNAL', message: '服务器开小差了' } }, 500)

const admin = await open(), owner = await open(), cust = await open(), wu = await open()
await Promise.all([login(admin, 'admin'), login(owner, 'owner1'), customer(cust, '林房东'), customer(wu, '小吴')])
const all = [admin, owner, cust, wu]
const part = async (name, f) => {
  if (ONLY && !ONLY.test(name)) return
  const s = Date.now()
  try { await f(); console.log(`✓ ${name} (${((Date.now() - s) / 1000).toFixed(1)}s)`) } catch (e) {
    failed.push(name)
    for (const [i, p] of all.entries()) if (!p.isClosed()) await p.screenshot({ path: `${SHOTS}/he-fail-${failed.length}-${i}.png` }).catch(() => {})
    if (errors.length) console.log('    ' + errors.splice(0).slice(0, 3).join('\n    ').slice(0, 600))
    console.log(`✗ ${name}\n    ${String(e.message ?? e).split('\n').slice(0, 4).join('\n    ')}`)
  }
  for (const p of all) await p.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => {})
}
const { plazas } = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })

// ---- 房屋: the form ----
await part('the size goes by the country of the place picked, and back with a place not taken (F26a…-2, -10)', async () => {
  const form = await api(cust, 'GET', `/customer/homes/form?lat=${MAKATI.latitude}&lng=${MAKATI.longitude}`)
  let next = {}
  await cust.route('**/api/v1/customer/homes/form*', r => json(r, { ...form, mode: 'open', need: [], photos_min: 0, currency: 'PHP', area_unit: 'sqm', ...next }))
  await cust.goto(BASE + '/homes/new')
  await cust.click(tid('home-f-rent'))
  await cust.check(`${tid('home-f-kind')}[data-kind=whole]`)
  await cust.check(`${tid('home-f-role')}[data-role=owner]`)
  await cust.click(tid('home-f-next'))
  await cust.waitForSelector(`${tid('home-form')}[data-step="2"]`)
  await cust.click(tid('home-f-next'))
  await cust.waitForSelector(`${tid('home-form')}[data-step="3"]`)
  const size = () => cust.inputValue(tid('home-f-size'))
  const pick = async (f) => {
    next = f
    const told = cust.waitForResponse(r => r.url().includes('/customer/homes/form'))
    await cust.click(tid('home-f-pick'))
    await cust.click(tid('pin-confirm') + ':not([disabled])')
    await told
  }
  await cust.fill(tid('home-f-size'), '50')
  await pick({ area_unit: 'sqft', currency: 'AED' })
  await until('50 square metres are 538 square feet', async () => await size() === '538')
  // a country that takes none: all as it was
  await pick({ mode: 'off', area_unit: 'sqm' })
  await cust.waitForSelector(`${tid('home-form')} .banner.bad, ${tid('home-form-error')}`)
  expect(await size() === '538', `the place is not taken, its unit neither: ${await size()}`)
  await pick({ area_unit: 'sqm' })
  await until('and back', async () => await size() === '50')
})

// ---- 黄页: the first words to an entry ----
await part('the line down as the first words are sent: it says so, and sends once it is up (F26a…-6)', async () => {
  await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
  const e = await api(cust, 'POST', '/customer/yp', { kind: 'business', own: true, category: 'movers', name: `边角搬家 ${stamp}`, phones: ['+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0')],
    place_mode: 'shop', address: 'Jupiter St 12, Makati', at: [MAKATI.latitude + 0.002, MAKATI.longitude], hours: { mode: '24h' }, notes_ok: true, not_same: true })
  const w = (await api(admin, 'GET', `/admin/community/yp?tab=review&q=${e.code}&country=&offset=0`)).entries.find(x => x.code === e.code)
  if (w?.case_id) await api(admin, 'POST', `/admin/community/cases/${w.case_id}/decide`, { decision: 'keep' })
  await wu.goto(`${BASE}/directory/${e.code}`)
  await wu.click(tid('yp-chat'))
  await wu.fill(tid('yp-chat-input'), '你好，周六上午能搬吗？')
  const off = (r) => r.request().method() === 'POST' || /ypChat-/.test(r.request().url()) ? r.abort() : r.continue()
  await wu.route(/\/api\/v1\/.*\/ask$|\/assets\/ypChat-/, off)
  await wu.click(tid('yp-chat-send'))
  await wu.waitForSelector(tid('yp-chat-error'))
  expect(await wu.isEnabled(tid('yp-chat-send')), 'the button is there to press again')
  await wu.unrouteAll({ behavior: 'ignoreErrors' })
  await wu.click(tid('yp-chat-send'))
  await wu.waitForURL(u => /^\/me\/yp-chats\/\d+$/.test(u.pathname))
})

// ---- 关注 on a computer ----
await part('an interest taken out is gone the first time back (F26a…-16)', async () => {
  const mine = await api(cust, 'GET', '/customer/reco')
  let tags = [{ id: 1, name: '探店' }, { id: 2, name: '搬家' }]
  await cust.route(/\/api\/v1\/customer\/reco$/, r => json(r, { ...mine, on: true, tags }))
  // what it stands beside comes late
  await cust.route(/\/api\/v1\/customer\/follow/, async r => { await wait(400); await r.continue().catch(() => {}) })
  await cust.goto(BASE + '/plaza/following')
  await until('two of them', async () => await cust.locator(`${tid('reco-side')} [data-id]`).count() === 2)
  await cust.click(tid('reco-side-edit'))
  await cust.waitForURL(u => u.pathname === '/me/reco')
  tags = [tags[1]]
  await cust.goBack()
  await until('one left', async () => (await cust.locator(`${tid('reco-side')} [data-id]`).allInnerTexts()).join() === '搬家', 3000)
})

// ---- the back office ----
await part('推荐规则 saved once takes the next change too (F26a…-1)', async () => {
  const kept = await api(admin, 'GET', '/admin/community/reco/rules')
  await admin.route(/\/admin\/community\/reco\/rules$/, r => r.request().method() === 'GET' ? r.continue() : json(r, { ...kept, rules: { ...kept.rules, ...merge(kept.rules, r.request().postDataJSON()) } }))
  await admin.goto(BASE + '/admin/community/heat?tab=reco')
  const box = admin.locator(`${tid('reco-rules')} input[type=number]`).first()
  const was = Number(await box.inputValue()), to = (n) => String(was + n)
  for (const n of [1, 2]) {
    await box.fill(to(n))
    await until(`change ${n} is seen`, async () => await admin.locator(tid('rr-dirty')).count() === 1, 3000)
    expect(await admin.isEnabled(tid('rr-save')), `and may be saved (${n})`)
    await admin.click(tid('rr-save'))
    await admin.waitForSelector(tid('rr-dirty'), { state: 'detached' })
  }
})
// what was sent over what is kept, one level down
function merge(a, b) { return Object.fromEntries(Object.entries(b ?? {}).map(([k, v]) => [k, v && typeof v === 'object' && !Array.isArray(v) ? { ...a[k], ...v } : v])) }

await part('冷启动: what was typed in 规则 stays over a look at another tab (F26a…-11)', async () => {
  await admin.goto(BASE + '/admin/community/cold-start?tab=rules')
  const box = admin.locator(`${tid('ocs-rules')} input[data-rule]`).first()
  await box.waitFor()
  const to = String(Number(await box.inputValue()) + 1)
  await box.fill(to)
  await admin.click(tid('ocs-t-log'))
  await admin.waitForSelector(tid('ocs-log'))
  await admin.click(tid('ocs-t-rules'))
  await wait(800)
  expect(await box.inputValue() === to, `it reads ${await box.inputValue()}`)
})

await part('冷启动 › 私聊: more than a page came meanwhile, and none is left out (F26a…-3)', async () => {
  const item = (id) => ({ id, account_id: 1, account: '平台小号', person: { handle: 'p' + id, name: '顾客' + id }, first_by: 'person', human: true, human_why: 'asked', last_text: '第' + id, last_by: 'person',
    last_at: new Date(Date.parse('2027-01-01T00:00:00Z') + id * 60000).toISOString(), unread: 1, answered: false, blocked: false, created_at: '2026-12-31T00:00:00Z' })
  let top = 100
  await admin.route(/\/admin\/ops\/chats\?/, r => {
    const before = Number(new URL(r.request().url()).searchParams.get('before_id')) || top + 1
    const l = Array.from({ length: Math.min(50, before - 1) }, (_, i) => item(before - 1 - i))
    return json(r, { chats: l, more: before - 1 > 50 })
  })
  await admin.goto(BASE + '/admin/community/cold-start?tab=chats')
  const ids = () => admin.locator(`${tid('occ-list')} tr[data-chat]`).evaluateAll(es => es.map(e => Number(e.dataset.chat)))
  await until('the first page', async () => (await ids()).length === 50)
  top = 180 // eighty more
  await until('the newest is on top', async () => (await ids())[0] === 180, 30000)
  await admin.click(tid('occ-more'))
  await until('the next page', async () => (await ids()).length >= 100)
  const l = await ids()
  expect(l.every((x, i) => !i || l[i - 1] - x === 1), `a gap: ${l.filter((x, i) => i && l[i - 1] - x !== 1)}`)
})

await part('核验: the server in trouble keeps the photos and the reason (F26a…-9)', async () => {
  const c = { id: 7, kind: 'title', note: '', status: 'pending', files: [1], sent_at: '2027-01-01T00:00:00Z', house_id: 5, code: 'AAAA2222', deal: 'rent', house_kind: 'whole', title: '边角房源', role: 'owner',
    building: 'Palm', tower: 'A', street: '', area: 'Makati', country: 'PH', house_status: 'published', customer_id: 3, nickname: '林房东', refused_before: 0 }
  const px = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
  let answer = down
  await admin.route(/\/homes-checks\?/, r => json(r, { checks: [c], waiting: 1 }))
  await admin.route(/\/homes-checks\/7\/files\/1$/, r => r.fulfill({ contentType: 'image/png', body: px }))
  await admin.route(/\/homes-checks\/7\/decide$/, r => answer(r))
  await admin.goto(BASE + '/admin/community/homes?tab=checks')
  await admin.click(tid('cyk-look'))
  await admin.waitForSelector(tid('cyk-photo'))
  await admin.click(tid('cyk-no'))
  const why = '产权证上的名字和证件上的不是同一个人，请发本人的'
  await admin.fill(tid('cyk-reason'), why)
  await admin.click(tid('cyk-no-go'))
  await admin.waitForSelector(tid('cyk-error'))
  await wait(300)
  expect(await admin.locator(tid('cyk-photo')).count() === 1 && await admin.inputValue(tid('cyk-reason')) === why, 'the photo and the words are there still')
  // someone else answered it: it is shut, as it was
  answer = r => json(r, { error: { code: 'HOUSE_CHECK_DECIDED', message: '已经有人处理过了' } }, 409)
  await admin.click(tid('cyk-no-go'))
  await admin.waitForSelector(tid('cyk-photo'), { state: 'detached' })
})

await part('热度: under a tier of 1% none is the night’s, and a box that is off is not red (F26a…-14, -15)', async () => {
  const real = await api(admin, 'GET', '/admin/community/heat/rules')
  const rules = { ...real.rules, tiers: [{ scope: 'km', km: 300, auto: true, pct: 1, floor: 30, people: 10, gate: 'auto' }, { scope: 'country', heat: 80, people: 20, gate: 'auto' }] }
  await admin.route(/\/admin\/community\/heat\/rules$/, r => json(r, { ...real, rules }))
  await admin.goto(BASE + '/admin/community/heat?tab=rules')
  const auto = admin.locator(`${tid('cyh-tier-start-1')} option[value=auto]`)
  await auto.waitFor({ state: 'attached' })
  expect(await auto.isDisabled() && (await auto.textContent()).includes('上一档已经是 1%'), 'it says why it cannot be')
  await admin.click(tid('cyh-tier-drop-1'))
  await admin.click(tid('cyh-tier-add'))
  expect(await admin.inputValue(tid('cyh-tier-start-1')) === 'fixed', 'a tier added under it starts at a heat')
  await admin.fill(tid('cyh-surge-cold'), '')
  const red = () => admin.locator(tid('cyh-surge-cold')).evaluate(e => e.classList.contains('blank'))
  await until('an empty one is red', red)
  await admin.fill(tid('cyh-surge-people'), '0')
  await until('the check is off', () => admin.isDisabled(tid('cyh-surge-cold')))
  expect(!(await red()), 'and its box is not red')
})

await part('黄页 in the back office: a shop open till midnight, and a third span that is not the second (F26a…-12, -13)', async () => {
  const days = Array.from({ length: 7 }, () => [['10:00', '24:00']])
  const e = (await api(admin, 'GET', `/admin/community/yp?tab=all&q=${encodeURIComponent('边角搬家')}&country=&offset=0`)).entries[0]
  expect(e, 'an entry to change')
  await admin.route(new RegExp(`/admin/community/yp/${e.id}$`), async r => { const a = await (await r.fetch()).json(); await json(r, { ...a, by_platform: true, hours: { mode: 'week', days } }) })
  await admin.goto(`${BASE}/admin/community/yp?tab=all&id=${e.id}&form=edit`)
  await admin.waitForSelector(tid('cyf-span'))
  const box = (n) => admin.locator(tid('cyf-span')).nth(n).locator('input').evaluateAll(es => es.map(x => x.value).join('–'))
  expect(await box(0) === '10:00–00:00', `it closes at ${await box(0)}`)
  await admin.locator(tid('cyf-span')).first().locator('input').nth(1).fill('14:00')
  for (let i = 0; i < 2; i++) await admin.locator(tid('cyf-span-add')).first().click()
  expect(await box(1) === '18:00–21:00' && await box(2) === '21:30–23:30', `${await box(1)}, ${await box(2)}`)
})

await part('房源 from a sheet: done counts those to list, not the rows with a fault (F26a…-17)', async () => {
  const row = (n, result) => ({ row: n, title: `房源 ${n}`, deal: 'rent', kind: 'whole', price: 3000000, beds: 1, photos: 3, result, ...result === 'error' ? { code: 'other', error: '价钱看不清' } : {} })
  const sheet = (rows, more = {}) => ({ rows, counts: rows.reduce((c, x) => ({ ...c, [x.result]: (c[x.result] ?? 0) + 1 }), {}), done: false, currency: 'PHP', live: 0, live_max: 50, today: 0, today_max: 20, ...more })
  const bad = Array.from({ length: 10 }, (_, i) => i + 10), good = [2, 3, 4, 5, 6, 7, 8, 9]
  let go
  await owner.route(/\/homes\/import\?/, async r => {
    const q = new URL(r.request().url()).searchParams
    if (q.get('apply') !== '1') return json(r, sheet([...good.map(n => row(n, 'new')), ...bad.map(n => row(n, 'error'))]))
    if (!q.get('skip')) return json(r, sheet([...good.map(n => row(n, n < 4 ? 'out' : 'new')), ...bad.map(n => row(n, 'error'))], { left: 6 }))
    await new Promise(ok => { go = ok })
    return json(r, sheet(good.slice(2).map(n => row(n, 'out'))))
  })
  await owner.goto(BASE + '/merchant/homes')
  await owner.click(tid('store-homes-import'))
  await owner.setInputFiles(tid('homes-import-file'), { name: '房源.xlsx', mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', buffer: Buffer.from('x') })
  await owner.click(`${tid('homes-import-go')}:not([disabled])`)
  await until('the second part is asked for', () => go)
  const says = await owner.innerText(tid('homes-import-busy'))
  expect(/\b2\b/.test(says) && /\b8\b/.test(says) && !/12/.test(says), says)
  go()
  await owner.waitForSelector(tid('homes-import-done'))
})

if (failed.length) throw new Error(`${failed.length} parts failed`)
expect(!errors.length, 'errors on the pages:\n' + errors.join('\n'))
await browser.close()
console.log('homes edges: all good')

})().catch(e => { console.error(e); process.exit(1) })
