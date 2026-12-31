// 自建群里的拼单 in a real browser (docs/USER_GROUP_DESIGN.md §11.2, §12, 第二批):
// in a group customers made, a member starts a group order from "+": a store
// they keep, delivery to an address of theirs, when it closes. The others add
// their own goods on the store's page ("加进拼单"); the starter takes a line
// out, closes it, sees what each would owe at the checkout and orders. After
// that everyone reads what they owe the starter, as the server worked it out
// (the page adds nothing up); the starter notes who paid; the store sees a
// group order of three and whose each line is; a line taken off moves what
// people owe, with what it was before.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-order.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { deskOrderId } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data) => api(page, method, path, data, { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' })
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a new customer signs in and lands on next
async function customer(next) {
  const p = await open()
  p.phone = phone()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), p.phone)
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next.split('?')[0])
  return p
}
async function login(p, user) {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `周五饭搭子 ${stamp}`
// amounts as the pages write them (web/src/moneyFmt.ts): ₱1,234.50 → 123450, ₱168 → 16800
const minor = (s) => { const m = String(s).replace(/,/g, '').match(/₱(\d+)(?:\.(\d\d))?/); if (!m) throw new Error('no amount in: ' + s); return Number(m[1]) * 100 + Number(m[2] ?? 0) }
const peso = (n) => '₱' + (Number.isInteger(n / 100) ? String(n / 100) : (n / 100).toFixed(2)).replace(/\B(?=(\d{3})+(?!\d))/g, ',')

// ---- a group of three; its owner keeps a store and has an address the store delivers to ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小安${stamp}`, age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
const ben = await customer('/messages')
await api(ben, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小贝${stamp}`, age_min: 0 })
const cat = await customer('/messages')
await api(cat, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小猫${stamp}`, age_min: 0 })
for (const p of [ben, cat]) expect((await api(p, 'POST', '/customer/own-groups/join', { code })).group_id === gid, 'a friend is in')
await api(ann, 'PUT', '/customer/favorites/makati', {})
const store = await api(ann, 'GET', '/stores/makati?lang=zh')
const home = await api(ann, 'POST', '/customer/addresses', { contact_name: '小安', phone: '+63' + ann.phone, place_name: 'Ayala Triangle Tower',
  lat: store.branch.lat + 0.004, lng: store.branch.lng + 0.003, unit: '18F' })
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶'), fries = item('无盐地瓜条'), water = item('瓶装水')
const cards = async (page) => (await api(page, 'GET', `/customer/groups/${gid}`)).messages.filter(m => m.kind === 'gorder').map(m => m.gorder)

// ---- the owner starts one from "+": the form says what is missing ----
await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gc-input'))
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-gorder'))
await ann.waitForSelector(tid('gorder-form'))
await ann.click(tid('gorder-send'))
expect((await ann.innerText(tid('gorder-error'))).includes('先选一家店'), 'a group order without a store says what it needs')
await ann.click(tid('gorder-pick'))
await ann.locator(tid('gorder-store')).filter({ hasText: store.branch.name }).first().click()
await ann.waitForSelector(tid('gorder-picked'))
expect((await ann.innerText(tid('gorder-picked'))).includes(store.branch.name), 'the store she keeps is picked')
expect(await ann.locator(`${tid('gorder-way')}[data-way=delivery]`).getAttribute('aria-checked') === 'true', 'delivery unless she says pickup')
const addr = ann.locator(tid('gorder-address'))
await addr.first().waitFor()
expect((await addr.first().innerText()).includes('Ayala Triangle Tower') && await addr.first().locator('input').isChecked(), 'her address is offered, and chosen')
expect(await ann.locator(`${tid('gorder-minutes')}[data-m="30"]`).getAttribute('aria-checked') === 'true', 'half an hour unless she says otherwise')
await ann.click(`${tid('gorder-minutes')}[data-m="60"]`)
await ann.fill(tid('gorder-note'), '12 点前下单，要的快加')
await shot(ann, 'ugo-01-form')
await ann.click(tid('gorder-send'))
await ann.waitForSelector(tid('gorder-form'), { state: 'detached' })
const annCard = ann.locator(tid('gorder-card')).first()
await annCard.waitFor()
const c1 = (await cards(ann))[0]
expect(c1 && c1.state === 'open' && c1.store === store.branch.name && c1.service_type === 'delivery' && c1.starter && c1.people === 0 && c1.note === '12 点前下单，要的快加',
  `the group order as the server keeps it: ${JSON.stringify(c1)}`)
const minsLeft = (Date.parse(c1.closes_at) - Date.now()) / 60e3
expect(minsLeft > 58 && minsLeft < 61, `open for an hour: ${minsLeft}`)
const cardText = await annCard.innerText()
expect(cardText.includes(store.branch.name) && cardText.includes('截止') && cardText.includes('还没有人加商品') && cardText.includes('12 点前下单'), `the card: ${cardText}`)
expect((await annCard.locator(tid('gorder-card-go')).innerText()).includes('加我的'), 'the way in')
await shot(ann, 'ugo-02-card')
// one at a time in a group
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-gorder'))
await ann.click(tid('gorder-pick'))
await ann.locator(tid('gorder-store')).first().click()
await ann.click(tid('gorder-send'))
await ann.waitForSelector(tid('gorder-error'))
expect((await ann.innerText(tid('gorder-error'))).includes('还没结束'), `a second one waits: ${await ann.innerText(tid('gorder-error'))}`)
await ann.click(`${tid('gorder-form')} .sheet-head button`)
const go = c1.id
step('the owner starts a group order from "+": the form says what is missing, her store and address, an hour; its card is in the group, and a second one waits')

// ---- a member: "[拼单]" on the list, the card, the page, the store's page, "加进拼单" ----
await ben.goto(`${BASE}/messages`)
const row = ben.locator(`.ib-row[data-kind=group][data-id="${gid}"]`)
// the page shows the list it kept first, then the one of now
await row.filter({ hasText: '[拼单]' }).waitFor()
expect((await row.innerText()).includes('[拼单]') && (await row.innerText()).includes(store.branch.name), `the list says it is a group order: ${await row.innerText()}`)
await row.click()
await ben.waitForURL(u => u.pathname === `/groups/${gid}`)
await ben.locator(tid('gorder-card-go')).first().click()
await ben.waitForURL(u => u.pathname === `/group-orders/${go}`)
await ben.waitForSelector(`${tid('gop')}[data-state=open]`)
expect(await ben.locator(tid('gop-checkout')).count() === 0 && await ben.locator(tid('gop-cancel')).count() === 0, 'it is not a member\'s to order or cancel')
await ben.click(tid('gop-add'))
await ben.waitForURL(u => u.pathname.endsWith('/s/makati') && u.searchParams.get('gorder') === String(go))
await ben.waitForSelector(tid('gorder-banner'))
expect((await ben.innerText(tid('gorder-banner'))).includes(groupName), `the store's page says whose order it is: ${await ben.innerText(tid('gorder-banner'))}`)
await ben.waitForSelector('.item')
await ben.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await ben.click('.item:has-text("无盐地瓜条") .stepper button.fill')
const bar = ben.locator(tid('go-checkout-bar'))
expect((await bar.innerText()).includes('加进拼单'), `the button puts them into the group order: ${await bar.innerText()}`)
expect(minor(await ben.innerText(tid('cart-total'))) === tea.price + fries.price && await ben.locator(tid('cart-deal')).count() === 0, 'the bar: what he chose, no offer worked out for him alone')
await shot(ben, 'ugo-03-store')
await bar.click()
await ben.waitForURL(u => u.pathname === `/group-orders/${go}`)
const benRow = ben.locator(`${tid('gop-person')}[data-me]`)
await benRow.waitFor()
expect((await benRow.innerText()).includes('冰柠檬茶') && (await benRow.innerText()).includes('无盐地瓜条') && (await benRow.innerText()).includes(peso(tea.price + fries.price)), `his lines and their sum: ${await benRow.innerText()}`)
expect((await ben.innerText(tid('gop-add'))).includes('改我的'), 'he may change them')
// his own cart at the store is as it was: nothing
const own = await ben.evaluate(() => JSON.parse(localStorage.getItem('cart:makati') || '{"lines":[]}').lines.length)
expect(own === 0, 'his own cart at the store is untouched')
// "改我的" starts from what he has in it; with everything taken out the button would take his out; leaving changes nothing
await ben.click(tid('gop-add'))
await ben.waitForSelector(tid('gorder-banner'))
await ben.waitForFunction(sel => document.querySelector(sel)?.textContent.trim() === '2', tid('cart-count'))
await ben.click('.item:has-text("冰柠檬茶") .stepper button:not(.fill)')
await ben.click('.item:has-text("无盐地瓜条") .stepper button:not(.fill)')
await ben.waitForFunction(sel => document.querySelector(sel)?.textContent.includes('清空我的'), tid('go-checkout-bar'))
expect(await ben.locator(tid('go-checkout-bar')).isEnabled(), 'he may take his out')
await ben.click(tid('gorder-exit'))
await ben.waitForURL(u => u.pathname === `/group-orders/${go}`)
await ben.locator(`${tid('gop-person')}[data-me] ${tid('gop-line')}`).nth(1).waitFor()
step('a member reads [拼单] on the list, opens the card, adds two goods on the store\'s page with "加进拼单", and is back on the group order with his lines')

// ---- the others add theirs; the starter takes a line out; the page counts the goods, nothing else yet ----
await api(cat, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: rice.id, qty: 1 }, { item_id: water.id, qty: 1 }] })
await api(ann, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: rice.id, qty: 1 }] })
await ann.goto(`${BASE}/group-orders/${go}`)
await ann.waitForSelector(`${tid('gop')}[data-state=open]`)
await ann.locator(tid('gop-person')).nth(2).waitFor()
const names = await ann.locator(`${tid('gop-person')} .gop-name b`).allInnerTexts()
expect(names.join('|') === `小安${stamp}|小贝${stamp}|小猫${stamp}`, `the starter first, then as they came: ${names}`)
expect(minor(await ann.innerText(tid('gop-subtotal'))) === rice.price * 2 + tea.price + fries.price + water.price, `the goods so far: ${await ann.innerText(tid('gop-subtotal'))}`)
await shot(ann, 'ugo-04-open')
// only the starter takes another's line out
expect(await ben.locator(tid('gop-remove')).count() === 0, 'a member takes nobody\'s line out')
await ann.locator(`${tid('gop-line')}:has-text("瓶装水") ${tid('gop-remove')}`).click()
await ann.waitForFunction(sel => !document.querySelector(sel)?.textContent.includes('瓶装水'), tid('gop'))
const goods = rice.price * 2 + tea.price + fries.price
await ann.waitForFunction(([sel, want]) => document.querySelector(sel)?.textContent.includes(want), [tid('gop-subtotal'), peso(goods)])
// the checkout before it is closed leads back; a member's checkout too
await ben.goto(`${BASE}/s/makati/checkout?gorder=${go}`)
await ben.waitForURL(u => u.pathname === `/group-orders/${go}`)
step('the three have goods in it, the starter first; she takes a line out; a member cannot order it')

// ---- "去结算" closes it; the checkout says what each would owe ----
await ann.click(tid('gop-checkout'))
await ann.waitForURL(u => u.pathname.endsWith('/s/makati/checkout') && u.searchParams.get('gorder') === String(go))
await ann.waitForSelector(tid('co-split-row'))
await ann.locator(tid('co-split-row')).nth(2).waitFor()
expect(await ann.locator(tid('service-toggle')).count() === 0, 'its service is the one it was started with')
expect((await ann.innerText(tid('checkout-address'))).includes('Ayala Triangle Tower'), 'to the address she started it with')
expect((await ann.innerText(tid('co-split-from'))).includes(groupName), 'the checkout says whose order it is')
const by = await ann.locator(tid('co-line-by')).allInnerTexts()
expect(by.length === 4 && by.filter(n => n === `小贝${stamp}`).length === 2, `each line says who added it: ${by}`)
const coDues = (await ann.locator(tid('co-split-due')).allInnerTexts()).map(minor)
const coTotal = minor(await ann.innerText(`${tid('checkout-total')} .line1 b`))
expect(coDues.length === 3 && coDues.reduce((a, b) => a + b, 0) === coTotal, `what the three owe is the amount to pay: ${coDues} of ${coTotal}`)
expect((await ann.locator(tid('co-split-row')).first().innerText()).includes('你自己那份'), 'her own part is named so')
await ann.locator(tid('co-split')).scrollIntoViewIfNeeded()
await ann.evaluate(() => window.scrollBy(0, 140))
await shot(ann, 'ugo-05-checkout')
// closed for the others
await ben.goto(`${BASE}/group-orders/${go}`)
await ben.waitForSelector(`${tid('gop')}[data-state=closed]`)
expect((await ben.innerText(tid('gop-state'))).includes('已截止') && await ben.locator(tid('gop-add')).count() === 0, 'closed: nothing more is added')
const late = await call(ben, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: tea.id, qty: 3 }] })
expect(late.status() === 409 && (await late.json()).error.code === 'GORDER_CLOSED', `the server refuses a late line: ${late.status()} ${await late.text()}`)
step('"去结算" closes it; the checkout names who added each line and what each of the three would owe, which is the amount to pay')

// ---- she orders; everyone reads what they owe her ----
await ann.click(tid('place-order'))
await ann.waitForURL('**/o/**')
const token = new URL(ann.url()).pathname.split('/').pop()
await ann.click(tid('od-gorder'))
await ann.waitForURL(u => u.pathname === `/group-orders/${go}`)
await ann.waitForSelector(`${tid('gop')}[data-state=ordered]`)
const v = await api(ann, 'GET', `/customer/group-orders/${go}`)
expect(v.state === 'ordered' && v.order && v.order.total === coTotal && v.people_list.length === 3, `ordered as quoted: ${JSON.stringify(v.order)}`)
const dues = v.people_list.map(p => p.due)
expect(dues.join() === coDues.join(), `what each owes is what the checkout said: ${dues} / ${coDues}`)
expect(dues.reduce((a, b) => a + b, 0) === v.order.total, 'the three parts are the order\'s total')
expect(v.people_list.every(p => p.goods + p.share === p.due && p.was == null), 'goods and share make each part, nothing moved yet')
// delivery and packaging are shared by heads: the parts differ by a cent at most
const shares = v.people_list.map(p => p.share)
expect(Math.max(...shares) - Math.min(...shares) <= 1 && shares.reduce((a, b) => a + b, 0) === v.order.whole, `the fees by heads: ${shares} of ${v.order.whole}`)
expect(v.due === dues[1] + dues[2], 'the starter is owed the others\' parts')
const annDues = (await ann.locator(tid('gop-person-due')).allInnerTexts()).map(minor)
expect(annDues.join() === dues.join() && minor(await ann.innerText(tid('gop-due'))) === v.due, `the page writes the server's amounts: ${annDues}`)
expect((await ann.innerText(tid('gop-due'))).includes('大家一共应给你'), 'the starter reads what she is owed')
await shot(ann, 'ugo-06-ordered')
await ben.goto(`${BASE}/group-orders/${go}`)
await ben.waitForSelector(`${tid('gop')}[data-state=ordered]`)
expect((await ben.innerText(tid('gop-due'))).includes('你应给发起人') && minor(await ben.innerText(tid('gop-due'))) === dues[1], `a member reads what he owes: ${await ben.innerText(tid('gop-due'))}`)
expect(await ben.locator(tid('gop-see-order')).count() === 0 && await ben.locator(tid('gop-paid')).count() === 0, 'the order\'s page and the "received" notes are the starter\'s')
await shot(ben, 'ugo-07-member')
await ben.goto(`${BASE}/groups/${gid}`)
// (the chat may show what it kept from his last visit for a moment, before what the server says now)
const benCard = ben.locator(`${tid('gorder-card')}[data-state=ordered]`).first()
await benCard.waitFor()
expect(minor(await benCard.locator(tid('gorder-card-due')).innerText()) === dues[1], `the card in the group says it too: ${await benCard.innerText()}`)
// she notes that he paid
await ann.locator(tid('gop-paid')).first().check()
await ann.waitForFunction(sel => document.querySelector(sel)?.checked, tid('gop-paid'))
await ben.goto(`${BASE}/group-orders/${go}`)
await ben.waitForSelector(tid('gop-paid-me'))
// her order list says which group it was for
await ann.goto(`${BASE}/orders`)
await ann.waitForSelector(tid('card-gorder'))
expect((await ann.locator(tid('card-gorder')).first().innerText()).includes(groupName), 'her order list names the group')
step('she orders; the three parts are the order\'s total, the fees by heads; each reads their own on the page and the card; she notes who paid')

// ---- the store: a group order of three, whose each line is; a line taken off moves what people owe ----
const mine = await api(ann, 'GET', `/customer/orders/${token}`)
const desk = await open({ width: 1280, height: 900 })
await login(desk, 'owner1')
const oid = await deskOrderId(desk, BASE, { branch_id: mine.branch_id ?? store.branch.id, order_no: mine.order_no })
await desk.goto(`${BASE}/merchant/orders?order=${oid}`)
await desk.waitForSelector(tid('gorder-banner'))
expect((await desk.innerText(tid('gorder-banner'))).includes('3 人') && !(await desk.innerText(tid('gorder-banner'))).includes(groupName), 'the store reads that three ordered together, not the group\'s name')
expect((await desk.locator(tid('line-who')).allInnerTexts()).sort().join('') === 'ABBC', `each line has its letter: ${await desk.locator(tid('line-who')).allInnerTexts()}`)
const listed = desk.locator('.ord', { hasText: new RegExp(v.order.public_no.replace(/[-.]/g, '\\$&') + '(?!\\d)') }).locator(tid('gorder-tag'))
expect((await listed.first().innerText()).includes('3'), `the list marks it: ${await listed.allInnerTexts()}`)
await shot(desk, 'ugo-08-store')
let o = await staff(desk, 'GET', `/merchant/orders/${oid}`)
o = await staff(desk, 'POST', `/merchant/orders/${oid}/accept`, { expected_version: o.version })
o = o.order ?? o
const cats = o.items.find(i => i.who === 3)
expect(cats && cats.item_id === rice.id, 'the third person\'s line')
const voided = await staff(desk, 'POST', `/merchant/order-items/${cats.id}/void`, { reason_kind: 'customer', reason: '不要了', expected_version: o.version })
const after = await api(ann, 'GET', `/customer/group-orders/${go}`)
expect(after.order.total === voided.order.totals.total && after.order.total < v.order.total, `the order is smaller: ${after.order.total}`)
const now = after.people_list.map(p => p.due)
expect(now[2] === 0 && after.people_list[2].was === dues[2], `the one whose goods are gone owes nothing (it was ${dues[2]}): ${JSON.stringify(after.people_list[2])}`)
expect(now.reduce((a, b) => a + b, 0) === after.order.total, 'the parts are still the order\'s total')
expect(now[0] > dues[0] && now[1] > dues[1] && after.people_list[0].was === dues[0] && after.people_list[1].was === dues[1], `the fees are now shared by two: ${now} (were ${dues})`)
await ben.goto(`${BASE}/group-orders/${go}`)
await ben.waitForSelector(tid('gop-person-was'))
expect(minor(await ben.innerText(tid('gop-due'))) === now[1], 'he reads what he owes now')
expect((await ben.locator(`${tid('gop-person')}[data-me] ${tid('gop-person-was')}`).innerText()).includes(peso(dues[1])), 'and what it was')
expect((await ben.locator(`${tid('gop-line')}.off`).innerText()).includes('卤肉饭'), 'the line taken off is struck through')
await shot(ben, 'ugo-09-changed')
step('the store reads a group order of three and A, B, C on its lines; a line taken off leaves its person owing nothing and the fees shared by two, with what it was')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('group order: all steps passed')

})().catch(e => { console.error(e); process.exit(1) })
