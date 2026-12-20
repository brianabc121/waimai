// Review 5b80f72, batch 10 (chats, customer groups, the message assistant and
// model access), the pages, in a real browser at a merchant of its own:
//  - 粉丝群工作台: opened straight on a group's address (a refresh, a
//    bookmark), its settings are filled in and can be saved (F10b-1: the
//    form stayed empty and 保存 would have wiped the notice); the QR of one
//    group is gone on opening another (F10b-12: group A's QR under group
//    B's code); a member search answered late for "li" does not cover the
//    one for "lin" (F10b-14: the last answer to come won);
//  - 发福利: a relay's times written in a browser in Tokyo are the store's
//    (Manila) clock (F10b-13: the browser's clock, an hour early); a check
//    passed is gone once the coupon is changed (F10b-15: "✓" stayed for
//    another coupon); a group refused for its polls says the platform's
//    number (F10b-17: always "3");
//  - 骑手会话: a slow answer for "ab" does not cover the list for "abc"
//    (F10a-19);
//  - 发送记录: one sending's customers are not shown under another opened
//    while they loaded (F10a-7).
// The late answers are held back with page.route, and the members, the
// rider chats and the sendings answered there too (a merchant of its own has
// none): what is checked is which answer the page keeps.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b10f.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// SOFT=1 goes on after a part fails and says which did (to show what the
// pages before the fix get wrong); without it the first failure stops the run
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|ERR_CONNECTION|EventSource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b10f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const json = (route, body) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
const later = (ms) => new Promise(r => setTimeout(r, ms))

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eb10${tag}`

// ---- a merchant of its own, with two customer groups ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查十 ${tag}`, branch_name: '总店', slug: `e2eb10-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
const notice = `本周满 300 减 30 · ${tag}`
const ga = must(await api(owner, 'POST', `${base}/groups`, { name: `老顾客群 ${tag}`, notice, welcome: '欢迎', speak: 'all', slow_secs: 0 }), 'group A').id
const gb = must(await api(owner, 'POST', `${base}/groups`, { name: `新品群 ${tag}`, speak: 'all', slow_secs: 0 }), 'group B').id
step(`a merchant of its own, with groups #${ga} and #${gb}`)

// ---- 粉丝群工作台 ----
await part('a group opened by its address has its settings', async () => {
  await owner.goto(BASE + `/merchant/groups?g=${ga}`)
  await owner.waitForSelector(tid('gd-form'))
  await owner.waitForFunction(([s, want]) => document.querySelector(s)?.value === want, [tid('gd-notice'), notice])
  expect(await owner.inputValue(tid('gd-edit-name')), `老顾客群 ${tag}`, 'the name in the form')
  expect(await owner.inputValue(tid('gd-slow')), '0', 'no slow mode in the form')
  ok(await owner.isEnabled(tid('gd-save')), '保存 can be pressed')
  // saved as it is, the notice stays
  await owner.click(tid('gd-save'))
  await owner.waitForSelector(tid('gd-note'))
  const desk = must(await api(owner, 'GET', `${base}/groups`), 'the desk')
  expect(desk.groups.find(g => g.id === ga)?.notice, notice, 'the notice after saving')
  await shot(owner, 'review-b10f-01-opened')
  step('opened on ?g=: the notice, the name and no slow mode filled in, saved with the notice kept')
})

await part('a group\'s QR is gone on opening another', async () => {
  if (!await owner.$(tid('gd-form'))) await owner.goto(BASE + `/merchant/groups?g=${ga}`)
  await owner.waitForSelector(tid('gd-qr'))
  const codeA = (await owner.innerText(tid('gd-code'))).trim()
  await owner.click(tid('gd-qr'))
  await owner.waitForSelector(`${tid('gsh-img')}[data-code="${codeA}"]`)
  // group B opened under the open card (the list is behind it: clicked as the page would)
  await owner.$eval(`${tid('gd-row')}[data-id="${gb}"]`, el => el.click())
  await owner.waitForFunction(([s, a]) => { const c = document.querySelector(s)?.textContent?.trim(); return c && c !== a }, [tid('gd-code'), codeA])
  await later(300)
  expect(await owner.locator(tid('gsh')).count(), 0, 'group A\'s QR card under group B')
  const codeB = (await owner.innerText(tid('gd-code'))).trim()
  await owner.click(tid('gd-qr'))
  await owner.waitForSelector(`${tid('gsh-img')}[data-code="${codeB}"]`)
  await owner.click(tid('gsh-close'))
  step('group A\'s QR card gone with group B opened; B\'s own card shows B\'s code')
})

await part('a member search answered late does not cover the newer one', async () => {
  const member = (id, name) => ({ customer_id: id, handle: '', name, avatar: false, orders: 1, joined_at: new Date().toISOString(), source: 'code',
    removed: 0, muted: 0, spoke: false })
  await owner.route(`**/api/v1${base}/groups/*/members?*`, async route => {
    const q = new URL(route.request().url()).searchParams.get('q')
    if (q === 'li') { await later(2000); return json(route, { members: [member(901, '李旧')] }) }
    if (q === 'lin') return json(route, { members: [member(902, '林新')] })
    return route.continue()
  })
  try {
    await owner.goto(BASE + `/merchant/groups?g=${gb}`)
    await owner.waitForSelector(tid('gd-t-members'))
    await owner.click(tid('gd-t-members'))
    await owner.waitForSelector(tid('gd-member-q'))
    await owner.fill(tid('gd-member-q'), 'li')
    await later(500)
    await owner.fill(tid('gd-member-q'), 'lin')
    await owner.waitForSelector(`${tid('gd-member')}[data-id="902"]`)
    await later(2200)
    const names = await owner.locator(tid('gd-member')).allInnerTexts()
    ok(names.some(x => x.includes('林新')) && !names.some(x => x.includes('李旧')), `the members for "lin": ${JSON.stringify(names)}`)
  } finally { await owner.unroute(`**/api/v1${base}/groups/*/members?*`) }
  step('"lin" listed; the late answer for "li" dropped')
})

// ---- 发福利 ----
await part('a relay\'s times are the store\'s clock', async () => {
  const tokyo = await open({ width: 1440, height: 900 }, { timezoneId: 'Asia/Tokyo' })
  try {
    await login(tokyo, OWNER)
    await tokyo.goto(BASE + `/merchant/groups/perks?tab=relay&g=${ga}`)
    await tokyo.waitForSelector(tid('pkf-serve'))
    await tokyo.waitForSelector(`${tid('gpk-group')}[data-id="${ga}"] input:checked`)
    await tokyo.fill(tid('pkf-title'), '周六团购')
    await tokyo.fill(tid('pkf-ends'), '2027-01-09T10:00')
    await tokyo.fill(tid('pkf-serve'), '2027-01-09T12:00')
    const sent = tokyo.waitForRequest(r => r.url().endsWith(`${base}/group-perks`) && r.method() === 'POST')
    await tokyo.click(tid('gpk-check-btn'))
    const body = JSON.parse((await sent).postData())
    // 12:00 in Manila (UTC+8) is 04:00 UTC; Tokyo's 12:00 would be 03:00
    expect(body.relay.serve_at, '2027-01-09T04:00:00.000Z', 'served at')
    expect(body.relay.ends_at, '2027-01-09T02:00:00.000Z', 'ends at')
    step('written in Tokyo: 12:00 and 10:00 sent as Manila\'s (04:00 and 02:00 UTC)')
  } finally { await tokyo.context().close() }
})

await part('a check passed is gone once the coupon changes', async () => {
  await owner.goto(BASE + `/merchant/groups/perks?tab=coupon&g=${ga}`)
  await owner.waitForSelector(`${tid('gpk-group')}[data-id="${ga}"] input:checked`)
  await owner.fill(tid('pkf-value'), '30')
  await owner.click(tid('gpk-check-btn'))
  await owner.waitForSelector(tid('gpk-checks'))
  await owner.fill(tid('pkf-value'), '45')
  await later(300)
  expect(await owner.locator(tid('gpk-checks')).count(), 0, 'the check of ₱30 left over ₱45')
  step('checked at ₱30, gone at ₱45')
})

await part('a group refused for its polls says the platform\'s number', async () => {
  await owner.route(`**/api/v1${base}/groups`, async route => {
    if (route.request().method() !== 'GET') return route.continue()
    const r = await route.fetch()
    const body = await r.json()
    body.max_polls = 5
    return json(route, body)
  })
  await owner.route(`**/api/v1${base}/group-perks`, async route => {
    if (route.request().method() !== 'POST') return route.continue()
    return json(route, { perk_id: 0, sent: [], checks: [{ group_id: ga, name: `老顾客群 ${tag}`, ok: false, why: 'polls', left: 0 }] })
  })
  try {
    await owner.goto(BASE + `/merchant/groups/perks?tab=poll&g=${ga}`)
    await owner.waitForSelector(`${tid('gpk-group')}[data-id="${ga}"] input:checked`)
    await owner.fill(tid('pkf-question'), '下周上什么新品？')
    const opts = owner.locator(tid('pkf-option'))
    await opts.nth(0).fill('芒果')
    await opts.nth(1).fill('榴莲')
    await owner.click(tid('gpk-check-btn'))
    await owner.waitForSelector(`${tid('gpk-check')}[data-ok="false"]`)
    const line = await owner.innerText(`${tid('gpk-check')}[data-ok="false"]`)
    ok(line.includes('5') && !line.includes('3 个'), `the refusal: ${line}`)
  } finally {
    await owner.unroute(`**/api/v1${base}/groups`)
    await owner.unroute(`**/api/v1${base}/group-perks`)
  }
  step('5 polls going says 5, not 3')
})

// ---- 骑手会话 ----
await part('a slow rider chat search does not cover the newer one', async () => {
  const row = (id, no) => ({ order_id: id, public_no: no, branch_id: bid, branch: '总店', store: '总店', customer: '顾客', rider: '骑手', rider_id: 1,
    last_kind: 'text', last_text: '到了', last_sender: 'rider', last_at: new Date().toISOString(), count: 1, state: 'closed', closes_at: null, missed: 0, reports: 0 })
  await owner.route(`**/api/v1${base}/rider-chats?*`, async route => {
    const q = new URL(route.request().url()).searchParams.get('q')
    if (q === 'ab') { await later(2000); return json(route, { chats: [row(9001, 'AB-1')], total: 1, reported: 0 }) }
    if (q === 'abc') return json(route, { chats: [row(9002, 'ABC-2')], total: 1, reported: 0 })
    return route.continue()
  })
  try {
    await owner.goto(BASE + '/merchant/rider-chats')
    await owner.waitForSelector(tid('rcd-search'))
    await owner.fill(tid('rcd-search'), 'ab')
    await later(600)
    await owner.fill(tid('rcd-search'), 'abc')
    await owner.waitForSelector(`${tid('rcd-row')}[data-order="ABC-2"]`)
    await later(2200)
    const rows = await owner.locator(tid('rcd-row')).evaluateAll(es => es.map(e => e.dataset.order))
    expect(JSON.stringify(rows), '["ABC-2"]', 'the rows for "abc"')
  } finally { await owner.unroute(`**/api/v1${base}/rider-chats?*`) }
  step('"abc" listed; the late answer for "ab" dropped')
})

// ---- 发送记录 ----
await part('a sending\'s customers are not shown under another', async () => {
  const send = (id, preview) => ({ id, mode: 'pick', cards: [], preview, note: '', by: '老板', filters: {}, status: 'done', created_at: new Date().toISOString(),
    matched: 1, sent: 1, pending: 0, skipped: {}, opened: 0, claimed: 0, orders: 0, order_total: 0, currency: 'PHP', opted_out: 0, reported: 0 })
  const target = (id, name) => ({ customer_id: id, name, phone_tail: '', status: 'sent', opened: false, claimed: false })
  await owner.route(`**/api/v1${base}/card-sends**`, async route => {
    const p = new URL(route.request().url()).pathname
    if (p.endsWith('/card-sends')) return json(route, { sends: [send(801, '发送甲'), send(802, '发送乙')], state: { quota: { left: 10, limit: 10, used: 0 } } })
    if (p.endsWith('/card-sends/801')) { await later(2000); return json(route, { send: send(801, '发送甲'), targets: [target(1, '甲的顾客')] }) }
    if (p.endsWith('/card-sends/802')) return json(route, { send: send(802, '发送乙'), targets: [target(2, '乙的顾客')] })
    return route.continue()
  })
  try {
    await owner.goto(BASE + '/merchant/card-sends')
    await owner.waitForSelector(`${tid('cs-row')}[data-id="802"]`)
    await owner.click(`${tid('cs-row')}[data-id="801"] ${tid('cs-detail')}`)
    await later(300)
    await owner.click(`${tid('cs-row')}[data-id="802"] ${tid('cs-detail')}`)
    await owner.waitForSelector(`${tid('cs-target')}:has-text("乙的顾客")`)
    await later(2200)
    const names = await owner.locator(tid('cs-target')).allInnerTexts()
    ok(names.length === 1 && names[0].includes('乙的顾客'), `under 发送乙: ${JSON.stringify(names)}`)
    expect(new URL(owner.url()).searchParams.get('send'), '802', 'the sending open')
  } finally { await owner.unroute(`**/api/v1${base}/card-sends**`) }
  step('发送乙 opened after 发送甲: only 乙的顾客 under it')
})

await shot(owner, 'review-b10f-end')
if (errors.length) console.log('page errors:\n' + errors.join('\n'))
await browser.close()
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
console.log(`review 5b80f72 batch 10 pages: ${parts} parts passed`)
})().catch(e => { console.error(e); process.exit(1) })
