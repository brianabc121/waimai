// A 商家拼单 to one place on the road, in a real browser
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ27–SJ30): Ann, Bob and Cat order on
// a run to an office lobby, it is closed now and two are packed. On the
// dispatch desk the run is one head over its orders, 拼单 · the place ·
// 打包好 2/3, and sending them says it goes once all are packed. Cat's
// packed: 打包好 3/3, 选这一批 picks all three, 01 and 02 go to rider1 and
// 03 to rider2. rider1 at the place once: both his bags are there, Ann's and
// Bob's pages read 已送到 … 凭取餐号 01 / 02 来拿 and their message boxes say
// so; Cat's not yet. The rider's page shows 拼单 01 and, cash to take, that a
// bag nobody came for comes back. Each bag handed over by number.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-trip.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const watch = (page) => {
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2 })
  return watch(await ctx.newPage())
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user, next = '') {
  await p.goto(BASE + '/login' + next)
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data, headers = {}) => api(page, method, path, data, { 'X-Session': 'staff', ...headers })
async function customer() {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/orders')
  return p
}
const stamp = String(Date.now() % 100000)
// tomorrow at noon, Manila time
const day = new Date(Date.now() + 8 * 3600e3 + 86400e3).toISOString().slice(0, 10)
const text = async (loc) => (await loc.innerText()).replace(/\s+/g, ' ').trim()

// ---- two riders on duty at the store ----
const STORE = [14.5547, 121.0244]
const riders = {}
for (const r of ['rider1', 'rider2']) {
  riders[r] = await open()
  await login(riders[r], r, '?next=/work')
  await staff(riders[r], 'POST', '/rider/duty', { on_duty: true })
  await staff(riders[r], 'POST', '/rider/locations', { points: [{ lat: STORE[0] + 0.0003, lng: STORE[1], accuracy: 8, at: new Date().toISOString() }] })
}

const owner = await open({ width: 1600, height: 960 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')
const place = `Ayala Tower One ${stamp}`
let run

try {
// ---- a run to one place, three orders, closed now ----
run = await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs`, { mode: 'drop', place_name: place, place_line: 'Ayala Ave, Makati',
  place_lat: 14.5547, place_lng: 121.0244, place_shelf: '一楼大堂前台左边', serve_at: `${day}T12:00:00+08:00`, fee: 1000, wait_minutes: 5 },
  { 'Idempotency-Key': `grp-trip-${stamp}` })
const people = {}
for (const [name, items] of [['Ann', [{ item_id: rice.id, qty: 1 }]], ['Bob', [{ item_id: tea.id, qty: 1 }]], ['Cat', [{ item_id: rice.id, qty: 1 }]]]) {
  const p = await customer()
  const q = await api(p, 'POST', '/stores/makati/quotes', { group_run: run.id, items })
  const placed = await api(p, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: name, address_note: `${name} 在前台` },
    { 'Idempotency-Key': `grp-trip-${name}-${stamp}` })
  people[name] = { page: p, token: placed.access_token, public_no: placed.public_no }
}
await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/close`, {})
const list = (await staff(owner, 'GET', `/merchant/branches/${bid}/group-runs/${run.id}/orders`)).orders
for (const name of ['Ann', 'Bob', 'Cat']) {
  const row = list.find(o => o.public_no === people[name].public_no)
  expect(row && row.status === 'accepted', `${name}'s order is accepted at the close`)
  Object.assign(people[name], { id: row.order_id, no: row.run_no, due: row.due })
}
const { Ann: A, Bob: B, Cat: C } = people
expect(A.no === 1 && B.no === 2 && C.no === 3, 'the numbers 01 02 03')
// made and packed in the kitchen
const pack = async (o) => {
  let x = await staff(owner, 'GET', `/merchant/orders/${o.id}`)
  for (const it of x.items) if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await staff(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
  x = await staff(owner, 'GET', `/merchant/orders/${o.id}`)
  await staff(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: x.manifest_version })
}
await pack(A)
await pack(B)
step(`a run to one place, Ann 01 ${A.public_no}, Bob 02 ${B.public_no}, Cat 03 ${C.public_no}: closed, 01 and 02 packed`)

// ---- the dispatch desk: one head over the run's orders ----
await owner.goto(BASE + '/merchant/dispatch')
const head = owner.locator(`${tid('dp-run')}[data-run="${run.id}"]`).first()
await head.waitFor()
let h = await text(head)
expect(h.includes(`拼单 · ${place} · 打包好 2/3`) && (await text(head.locator(tid('dp-run-wait')))).includes('还有 1 单没打包好'), 'the head: the place, 打包好 2/3, one to go: ' + h)
const row = (o) => owner.locator(`[data-order="${o.public_no}"]`)
for (const o of [A, B]) expect((await text(row(o).locator(tid('dp-seq')))) === `拼单 0${o.no}`, `${o.public_no} reads 拼单 0${o.no}`)
await head.scrollIntoViewIfNeeded()
await shot(owner, 'grtr-01-desk-wait')
// sent before all is packed: refused, said why
const board = await staff(owner, 'GET', `/merchant/branches/${bid}/dispatch`)
const r1 = board.riders.find(r => r.username === 'rider1'), r2 = board.riders.find(r => r.username === 'rider2')
expect(r1 && r2, 'both riders are on the desk')
await head.locator(tid('dp-run-pick')).check()
expect(await row(A).locator(`[data-pick="${A.public_no}"]`).isChecked() && await row(B).locator(`[data-pick="${B.public_no}"]`).isChecked(), '选这一批 picks 01 and 02')
await owner.selectOption(tid('dp-rider'), String(r1.id))
await owner.click(tid('dp-assign'))
await owner.locator(`${tid('dp-error')}:has-text("全部打包好才能派")`).waitFor()
expect((await text(owner.locator(tid('dp-error')))).includes('（2/3）'), 'the refusal says how far it is')
step('the desk: 拼单 · the place · 打包好 2/3 over 拼单 01 and 拼单 02; sending them says it goes once all are packed')

// ---- all packed: 01 and 02 to rider1, 03 to rider2 ----
await pack(C)
await owner.locator(`${tid('dp-run')}[data-run="${run.id}"]:has-text("打包好 3/3")`).first().waitFor()
const head3 = owner.locator(`${tid('dp-run')}[data-run="${run.id}"]`).first()
expect(!(await head3.locator(tid('dp-run-wait')).count()), 'no wait line once all are packed')
const pick = head3.locator(tid('dp-run-pick'))
if (!(await pick.isChecked())) await pick.check()
for (const o of [A, B, C]) expect(await owner.locator(`[data-pick="${o.public_no}"]`).isChecked(), `${o.public_no} picked with the batch`)
await shot(owner, 'grtr-02-desk-ready')
await owner.locator(`[data-pick="${C.public_no}"]`).uncheck()
await owner.selectOption(tid('dp-rider'), String(r1.id))
await owner.click(tid('dp-assign'))
await owner.locator(tid('dp-toast')).waitFor()
await owner.locator(`[data-pick="${C.public_no}"]`).check()
await owner.selectOption(tid('dp-rider'), String(r2.id))
await owner.click(tid('dp-assign'))
const tasks = async (r) => (await staff(riders[r], 'GET', '/rider/tasks')).tasks
// the second hand-out is on its way when the first one's orders are there: asked until both riders have theirs
let mine1 = [], mine2 = []
for (let i = 0; i < 40; i++) {
  mine1 = (await tasks('rider1')).filter(x => x.group_run_id === run.id)
  mine2 = (await tasks('rider2')).filter(x => x.group_run_id === run.id)
  if (mine1.length >= 2 && mine2.length >= 1) break
  await owner.waitForTimeout(250)
}
expect(mine1.map(x => x.run_no).sort().join() === '1,2' && mine2.map(x => x.run_no).join() === '3', `split by number: rider1 ${mine1.map(x => x.run_no)}, rider2 ${mine2.map(x => x.run_no)}`)
step('打包好 3/3, 选这一批 picks all three; 01 and 02 go to rider1, 03 to rider2')

// ---- rider1 takes both and is there once ----
for (const x of mine1) {
  const c = await staff(riders.rider1, 'POST', `/rider/tasks/${x.delivery.id}/check`, { digits: list.find(o => o.order_id === x.id).order_no.slice(-3) })
  expect(c.ok !== false, 'the bag checks')
  await staff(riders.rider1, 'POST', `/rider/tasks/${x.delivery.id}/pickup`, {})
}
// where the group is handed out comes with the digits (docs/RIDER_VERIFY_DESIGN.md §3.1)
expect(mine1.every(x => !x.run_trip), 'no place before the digits')
mine1 = (await tasks('rider1')).filter(x => x.group_run_id === run.id)
const ta = mine1.find(x => x.run_no === 1)
expect(ta.run_trip && ta.run_trip.place === place && ta.run_trip.shelf === '一楼大堂前台左边' && ta.run_trip.wait === 5, 'the rider reads the trip: ' + JSON.stringify(ta.run_trip))
await riders.rider1.goto(BASE + `/work?o=${ta.id}`)
await riders.rider1.locator('[data-act=arrive]').click()
const card = riders.rider1.locator(tid('rider-run-trip'))
await card.waitFor()
const ct = await text(card)
expect(ct.includes('拼单 01') && ct.includes(place) && (await text(card.locator(tid('rider-run-back')))).includes('带回店里'), 'the rider\'s card: 拼单 01, the place, cash to take comes back: ' + ct)
await shot(riders.rider1, 'grtr-03-rider-there')
const after = await tasks('rider1')
for (const o of [A, B]) expect(after.find(x => x.id === o.id).delivery.status === 'arrived', `${o.public_no} is there too`)
step('rider1 taps 到了 once: 01 and 02 are both there; the page shows 拼单 01, the place, and that a bag with cash to take comes back')

// ---- Ann and Bob are told with their numbers; Cat not yet ----
for (const [o, no] of [[A, '01'], [B, '02']]) {
  await o.page.goto(BASE + `/o/${o.token}`)
  const st = o.page.locator(tid('order-run-state'))
  await st.waitFor()
  const s = await text(st)
  expect(s.includes(`已送到 ${place}`) && s.includes(`凭取餐号 ${no} 来拿`), `the order's page: ${s}`)
  const box = (await api(o.page, 'GET', '/customer/messages')).messages ?? []
  expect(box.some(m => m.key === 'order.run_arrived' && m.title.includes(`凭取餐号 ${no} 来拿`) && m.title.includes('一楼大堂前台左边')),
    `the message box says so: ${JSON.stringify(box.slice(0, 2).map(m => [m.key, m.title]))}`)
}
await shot(A.page, 'grtr-04-ann-told')
const cbox = (await api(C.page, 'GET', '/customer/messages')).messages ?? []
expect(!cbox.some(m => m.key === 'order.run_arrived'), 'Cat is told once rider2 is there')
step('Ann\'s and Bob\'s pages: 已送到 the place，凭取餐号 01 / 02 来拿, and their message boxes; Cat not yet')

// ---- handed over by number ----
for (const [r, x, o] of [['rider1', mine1.find(y => y.run_no === 1), A], ['rider1', mine1.find(y => y.run_no === 2), B]]) {
  await staff(riders[r], 'POST', `/rider/tasks/${x.delivery.id}/deliver`, { collected_amount: o.due, expect_due: o.due })
}
const tc = mine2[0]
const c3 = await staff(riders.rider2, 'POST', `/rider/tasks/${tc.delivery.id}/check`, { digits: list.find(o => o.order_id === tc.id).order_no.slice(-3) })
expect(c3.ok !== false, 'Cat\'s bag checks')
await staff(riders.rider2, 'POST', `/rider/tasks/${tc.delivery.id}/pickup`, {})
await staff(riders.rider2, 'POST', `/rider/tasks/${tc.delivery.id}/arrive`, {})
const told = (await api(C.page, 'GET', '/customer/messages')).messages ?? []
expect(told.some(m => m.key === 'order.run_arrived' && m.title.includes('凭取餐号 03 来拿')), 'Cat is told once rider2 is there')
await staff(riders.rider2, 'POST', `/rider/tasks/${tc.delivery.id}/deliver`, { collected_amount: C.due, expect_due: C.due })
step('handed over by number, cash taken as always; Cat told 03 once rider2 is there')

expect(!errors.length, errors.join('\n'))
console.log('a group order on the road: all good')
} finally {
  if (run) await staff(owner, 'POST', `/merchant/branches/${bid}/group-runs/${run.id}/cancel`, { reason: 'e2e 结束' }).catch(() => null)
  await browser.close()
}
})().catch(e => { console.error(e); process.exit(1) })
