// 顾客拼单走出群 in a real browser (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10,
// FX1–FX10, HD8, mockup 07): on the store's page a customer starts a group
// order in no group ("和朋友拼单"), says it is her treat with the most each
// may add, and lands on its invitation: the link and its QR. One not signed
// in opens the link and reads it; a friend signs in, takes a name for it
// and adds goods without coming into any group; the cap stops more. She
// turns the link off and on, sends the same group order to her group, closes
// it and orders it: the checkout says it is her treat and what each ordered;
// afterwards the friend reads that nobody pays, and she alone what each one
// ordered. Every amount is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-order-link.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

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
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const minor = (s) => { const m = String(s).replace(/,/g, '').match(/₱(\d+)(?:\.(\d\d))?/); if (!m) throw new Error('no amount in: ' + s); return Number(m[1]) * 100 + Number(m[2] ?? 0) }

// ---- the starter: an address the store delivers to, and the store's page ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `阿安${stamp}`, age_min: 0 })
const store = await api(ann, 'GET', '/stores/makati?lang=zh')
await api(ann, 'POST', '/customer/addresses', { contact_name: '阿安', phone: '+63' + ann.phone, place_name: 'Ayala Triangle Tower',
  lat: store.branch.lat + 0.004, lng: store.branch.lng + 0.003, unit: '18F' })
const item = (name) => { const it = store.categories.flatMap(c => c.items).find(i => i.name === name); expect(it, 'the demo store sells ' + name); return it }
const rice = item('卤肉饭'), tea = item('冰柠檬茶')

await ann.goto(`${BASE}/s/makati`)
await ann.waitForSelector('.item')
await ann.click(tid('go-start'))
await ann.waitForSelector(tid('gorder-form'))
expect(await ann.locator(tid('gorder-pick')).count() === 0 && (await ann.innerText(tid('gorder-picked'))).includes(store.branch.name), 'the store is this one, nothing to pick')
await ann.locator(tid('gorder-address')).first().waitFor()
await ann.locator(`${tid('gorder-pay')}[data-pay=treat] input`).check()
await ann.fill(tid('gorder-cap'), '200')
await ann.fill(tid('gorder-note'), '今天我请')
await shot(ann, 'gol-01-form')
await ann.click(tid('gorder-send'))
await ann.waitForURL(u => /^\/group-orders\/\d+\/invite$/.test(u.pathname))
const go = Number(ann.url().match(/group-orders\/(\d+)/)[1])
await ann.waitForSelector(tid('goi-qr'))
const inv = ann.locator(tid('go-invite'))
const code = await inv.getAttribute('data-code')
expect(code && code.length === 8 && (await inv.getAttribute('data-link')) === `${BASE}/go/${code}`, `the link on this address: ${await inv.getAttribute('data-link')}`)
expect(await ann.locator(tid('goi-new')).count() === 1 && await ann.locator(tid('goi-copy')).count() === 1 && await ann.locator(tid('goi-save')).count() === 1, 'the invitation: started, copy, save')
expect(!(await ann.locator('main, #app').first().innerText()).includes('发到广场'), 'the invitation does not offer the plaza (brian 2027-01-02)')
await shot(ann, 'gol-02-invite')
let v = await api(ann, 'GET', `/customer/group-orders/${go}`)
expect(v.origin === 'store' && v.group_id === 0 && v.treat && v.cap === 20000 && v.note === '今天我请' && v.place === 'Ayala Triangle Tower' && v.state === 'open',
  `started on the store's page: ${JSON.stringify(v)}`)
step('on the store\'s page she starts a group order in no group, her treat at ₱200 each at most, and lands on its link and QR code')

// ---- the link, not signed in: what it is, never the unit ----
const anon = await open()
await anon.goto(`${BASE}/go/${code}`)
await anon.waitForSelector(`${tid('go-link')}[data-seat=sign_in]`)
const card = await anon.innerText(tid('go-link'))
expect(card.includes(store.branch.name) && card.includes(`阿安${stamp} 的拼单`) && card.includes('Ayala Triangle Tower') && !card.includes('18F') && card.includes('请客'),
  `the link as one not signed in reads it: ${card}`)
expect((await anon.innerText(tid('gol-press'))).includes('登录后加入'), 'one signs in to join')
await shot(anon, 'gol-03-link')
step('one not signed in opens the link: the store, whose it is, the place without its unit, her treat; signing in to join')

// ---- a friend comes in by the link under a name of his own, and adds goods; the cap stops more ----
const dan = await customer(`/go/${code}`)
await dan.waitForSelector(`${tid('go-link')}[data-seat=join]`)
await dan.click(tid('gol-press'))
await dan.fill(tid('gol-nick'), '丹')
expect(await dan.locator(tid('gol-join')).isDisabled(), 'a name of one character is too short')
await dan.fill(tid('gol-nick'), `阿丹${stamp.slice(0, 3)}`)
await shot(dan, 'gol-04-nick')
await dan.click(tid('gol-join'))
await dan.waitForURL(u => u.pathname === `/group-orders/${go}`)
await dan.waitForSelector(`${tid('gop')}[data-state=open]`)
expect((await dan.innerText(tid('gop-nick'))).includes(`阿丹${stamp.slice(0, 3)}`), 'his name in it')
expect((await dan.innerText(tid('gop-from'))).includes(`阿安${stamp} 的拼单`) && (await dan.innerText(tid('gop-treat'))).includes('请客'), 'whose it is, and that it is her treat')
await dan.click(tid('gop-add'))
await dan.waitForURL(u => u.pathname.endsWith('/s/makati') && u.searchParams.get('gorder') === String(go))
await dan.waitForSelector(tid('gorder-banner'))
expect((await dan.innerText(tid('gorder-banner'))).includes(`阿安${stamp}`), `the store's page says whose group order it is: ${await dan.innerText(tid('gorder-banner'))}`)
expect(await dan.locator(tid('go-start')).count() === 0, 'no 拼单 button while adding to one')
await dan.waitForSelector('.item')
await dan.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await dan.click(tid('go-checkout-bar'))
await dan.waitForURL(u => u.pathname === `/group-orders/${go}`)
await dan.locator(`${tid('gop-person')}[data-me] ${tid('gop-line')}`).first().waitFor()
const over = await call(dan, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: rice.id, qty: Math.ceil(20001 / rice.price) }] })
expect(over.status() === 409 && (await over.json()).error.code === 'GORDER_CAP', `the cap stops more: ${over.status()} ${await over.text()}`)
expect(await dan.locator(tid('goi-qr')).count() === 0 && await dan.locator(tid('gop-invite')).count() === 0 && await dan.locator(tid('gop-out')).count() === 0, 'the link and removing are the starter\'s')
const mine = await api(dan, 'GET', '/customer/groups')
expect(!(mine.groups ?? []).length, `he is in no group: ${JSON.stringify(mine.groups)}`)
step('a friend signs in from the link, takes a name for it and adds goods on the store\'s page without joining any group; the cap stops more')

// ---- the starter reads him by that name; the link off lets nobody new in ----
await api(ann, 'PUT', `/customer/group-orders/${go}/mine`, { items: [{ item_id: rice.id, qty: 1 }] })
await ann.goto(`${BASE}/group-orders/${go}`)
await ann.locator(tid('gop-person')).nth(1).waitFor()
const names = await ann.locator(`${tid('gop-person')} .gop-name b`).allInnerTexts()
expect(names.join('|') === `阿安${stamp}|阿丹${stamp.slice(0, 3)}`, `the people by the names they took: ${names}`)
expect(await ann.locator(tid('gop-out')).count() === 1, 'she may remove him')
await shot(ann, 'gol-05-page')
await ann.goto(`${BASE}/group-orders/${go}/invite`)
await ann.waitForSelector(tid('goi-link-on'))
await ann.locator(tid('goi-link-on')).uncheck()
await ann.waitForSelector(`${tid('go-invite')}[data-on="0"]`)
await anon.goto(`${BASE}/go/${code}`)
await anon.waitForSelector(tid('gol-why'))
expect((await anon.innerText(tid('gol-why'))).includes('关掉') && await anon.locator(tid('gol-people')).count() === 0, 'the link off shows nothing of it')
await ann.locator(tid('goi-link-on')).check()
await ann.waitForSelector(`${tid('go-invite')}[data-on="1"]`)
step('she reads him by the name he took; the link turned off shows nothing of it, and on again')

// ---- 发到我的群聊: the same group order, its card in her group ----
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: `拼单群 ${stamp}`, intro: '', notes_ok: true, anyway: true })).id
await ann.goto(`${BASE}/group-orders/${go}/invite`)
await ann.click(tid('goi-to-group'))
await ann.locator(tid('goi-group')).filter({ hasText: `拼单群 ${stamp}` }).click()
await ann.waitForSelector(tid('goi-toast'))
expect((await ann.innerText(tid('goi-toast'))).includes('已发到群里'), 'sent to her group')
const msgs = (await api(ann, 'GET', `/customer/groups/${gid}`)).messages.filter(m => m.kind === 'gorder')
expect(msgs.length === 1 && msgs[0].gorder.id === go && msgs[0].gorder.treat, `the card in the group is this group order: ${JSON.stringify(msgs)}`)
expect(await ann.locator(tid('goi-to-group')).count() === 0, 'once in a group it goes to no other')
step('发到我的群聊 puts the same group order in her group as its card')

// ---- she orders it: her treat, what each ordered; nobody pays ----
await ann.goto(`${BASE}/group-orders/${go}`)
await ann.waitForSelector(`${tid('gop')}[data-state=open]`)
await ann.click(tid('gop-checkout'))
await ann.waitForURL(u => u.pathname.endsWith('/s/makati/checkout') && u.searchParams.get('gorder') === String(go))
await ann.locator(tid('co-split-row')).nth(1).waitFor()
expect((await ann.innerText(tid('co-split'))).includes('你请客'), 'the checkout says it is her treat')
const spent = (await ann.locator(tid('co-split-spent')).allInnerTexts()).map(minor)
const coTotal = minor(await ann.innerText(`${tid('checkout-total')} .line1 b`))
expect(spent.length === 2 && spent.reduce((a, b) => a + b, 0) === coTotal, `what each ordered is the amount to pay: ${spent} of ${coTotal}`)
await ann.locator(tid('co-split')).scrollIntoViewIfNeeded()
await shot(ann, 'gol-06-checkout')
await ann.click(tid('place-order'))
await ann.waitForURL('**/o/**')
v = await api(ann, 'GET', `/customer/group-orders/${go}`)
expect(v.state === 'ordered' && v.order.total === coTotal && v.people_list[0].due === coTotal && v.people_list[1].due === 0, `she owes it all: ${JSON.stringify(v.people_list)}`)
expect(v.people_list.map(p => p.spent).join() === spent.join(), `what each ordered, for her alone: ${v.people_list.map(p => p.spent)}`)
await ann.goto(`${BASE}/group-orders/${go}`)
await ann.waitForSelector(`${tid('gop')}[data-state=ordered]`)
expect((await ann.innerText(tid('gop-due'))).includes('你请客') && await ann.locator(tid('gop-paid')).count() === 0, 'her page: her treat, nothing to note as received')
await dan.goto(`${BASE}/group-orders/${go}`)
await dan.waitForSelector(`${tid('gop')}[data-state=ordered]`)
expect((await dan.innerText(tid('gop-due'))).includes('请客，不用给钱'), `he reads that nobody pays: ${await dan.innerText(tid('gop-due'))}`)
const dv = await api(dan, 'GET', `/customer/group-orders/${go}`)
expect(dv.due == null && dv.people_list.every(p => p.spent == null && !p.goods && !p.share), `he reads no amounts of the treat: ${JSON.stringify(dv.people_list)}`)
await shot(dan, 'gol-07-friend')
await anon.goto(`${BASE}/go/${code}`)
await anon.waitForSelector(tid('gol-why'))
expect((await anon.innerText(tid('gol-why'))).includes('已经结束'), 'ordered, the link shows nothing of it')
step('she orders it: the checkout says her treat and what each ordered; she owes it all, he reads that nobody pays; the link shows it is over')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('group order by link: all steps passed')

})().catch(e => { console.error(e); process.exit(1) })
