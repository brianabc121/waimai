// 让 TA 帮忙付款 in a real browser (docs/PAY_FOR_ME_DESIGN.md §4–§6): 小周 pays
// with a friend at the checkout, chooses 阿杰 (they follow each other) and
// writes a line; the order waits, nothing for the store to accept; the card is in the two's
// private chat; 阿杰 transfers to the store's code and sends the screenshot;
// the store says it came and 小周's page says so by itself; a thank-you reaches
// 阿杰, whose 我的订单 has it under 帮 TA 付的. The second order goes out by
// its link: nobody signed in sees who, what and how much, no address, number
// or note; 换一个链接 ends the old one. Then into a group: 阿美 pays it from
// her balance at the store, the group is told and the card says paid. The
// next the same day is refused (a new customer asks twice a day); 阿美 asks
// too, does not wait, 我自己付 and the store has it.
// Usage: BASE_URL=http://localhost:8080 node e2e/pay-for-me.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')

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
const text = (page, id) => page.locator(tid(id)).first().innerText()
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (method, path, data, headers = {}) => api(owner, method, path, data, { 'X-Session': 'staff', 'Idempotency-Key': `pfm-${Math.random()}`, ...headers })
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const picture = async (page) => Buffer.from((await page.evaluate(() => {
  const c = document.createElement('canvas'); c.width = c.height = 240
  const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, 240, 240); x.fillStyle = '#123'
  for (let i = 0; i < 12; i++) for (let j = 0; j < 12; j++) if ((i * 7 + j * 3) % 5 < 2) x.fillRect(i * 20, j * 20, 20, 20)
  return c.toDataURL('image/jpeg', 0.9)
})).split(',')[1], 'base64')
// a customer of the community, with the name others see
async function member(name) {
  const p = await open(), no = phone()
  await p.goto(BASE + '/account/login?next=/me')
  await p.fill(tid('login-phone'), no)
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  const me = await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return { p, no, name: `${name}${stamp}`, handle: me.handle }
}

// ---- the store has a payment code; 小周 and 阿杰 follow each other; a group of three ----
const owner = await open({ width: 1280, height: 860 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id
const gcash = (await staff('GET', `/merchant/branches/${bid}/pay-codes`)).codes[0]
const up = await owner.request.fetch(`${BASE}/api/v1/merchant/branches/${bid}/pay-codes/files`, { method: 'POST', data: await picture(owner),
  headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'image/jpeg' } })
expect(up.ok(), 'the code is put up: ' + up.status())
await staff('PUT', `/merchant/branches/${bid}/pay-codes/${gcash.channel_id}`, { file_id: (await up.json()).id, holder: '马卡蒂小馆', account: '0917 000 0000' })

const zhou = await member('小周'), jie = await member('阿杰'), mei = await member('阿美')
await api(zhou.p, 'PUT', `/customer/follows/people/${jie.handle}?source=page`, {})
await api(jie.p, 'PUT', `/customer/follows/people/${zhou.handle}?source=page`, {})
const groupName = `周五饭搭子 ${stamp}`
const gid = (await api(zhou.p, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const join = (await api(zhou.p, 'GET', `/customer/own-groups/${gid}/link`)).code
await api(mei.p, 'POST', '/customer/own-groups/join', { code: join })

// 小周 orders, to be picked up, and asks a friend to pay: the order's token
const DOORNOTE = '敲门轻一点' + stamp
async function ask(goods, p = zhou.p) {
  await p.goto(BASE + '/mall/s/makati')
  for (const g of goods) await p.click(`.item:has-text("${g}") .stepper button.fill`)
  await p.click(tid('go-checkout-bar'))
  await customerLogin(p, null, { pickup: true })
  await p.fill('input[autocomplete=name]', '周小姐')
  await p.click(tid('co-friend'))
  await p.waitForSelector(tid('co-friend-until'))
  const due = (await p.innerText(`${tid('checkout-total')} .line1 b`)).trim()
  return due
}
async function place(p = zhou.p) {
  await p.click(tid('place-order'))
  await p.waitForURL(u => u.pathname.startsWith('/o/'))
  await p.waitForSelector(tid('pay-people'))
  return p.url().split('/o/')[1].split(/[?#]/)[0]
}
const waits = (status, page = zhou.p) => page.waitForSelector(`${tid('friend-pay')}[data-status=${status}]`, { timeout: 15000 })
const desk = async (token, p = zhou.p) => {
  const o = await api(p, 'GET', `/customer/orders/${token}`)
  const rows = (await staff('GET', `/merchant/branches/${bid}/orders?all=1&scope=active`)).orders
  return rows.find(r => r.public_no === o.public_no || r.order_no === o.order_no)
}

// ---- 1. the checkout, to 阿杰 in the two's chat ----
let due = await ask(['卤肉饭', '冰柠檬茶'])
const paybox = await zhou.p.innerText('.co-pay')
expect(paybox.includes('TA 看得到') && paybox.includes('你的地址、电话、备注、骑手在哪') && paybox.includes('前没人付，订单自动取消'), `what the friend sees, and until when: ${paybox}`)
expect((await text(zhou.p, 'place-order')).includes('选谁来付'), 'the button says what comes next')
if (await zhou.p.locator('textarea').count()) await zhou.p.locator('textarea').first().fill(DOORNOTE)
await zhou.p.locator('.co-pay').scrollIntoViewIfNeeded()
await shot(zhou.p, 'pfm-01-checkout')
const first = await place()
await zhou.p.waitForSelector(`${tid('pay-friend')}[data-name="${jie.name}"]`)
expect((await text(zhou.p, 'pay-people')).includes(due), `the sheet says how much: ${due}`)
await zhou.p.click(`${tid('pay-friend')}[data-name="${jie.name}"]`)
await zhou.p.fill(tid('pay-note'), '发工资前最后一顿，江湖救急')
await shot(zhou.p, 'pfm-02-who')
await zhou.p.click(tid('pay-send'))
await zhou.p.waitForSelector(tid('pay-people-sent'))
const sent = await text(zhou.p, 'pay-people-sent')
expect(sent.includes('已经发给' + jie.name), `it is sent: ${sent}`)
await zhou.p.click(tid('pay-people-close'))
await waits('open')
// it waited before it was sent too: the name comes as the order is read again
await zhou.p.locator(tid('status'), { hasText: `等${jie.name}付` }).waitFor({ timeout: 15000 })
expect(/^(29|30):\d\d$/.test((await zhou.p.locator(tid('friend-pay-left')).textContent()).trim()), 'half an hour is left')
await shot(zhou.p, 'pfm-03-waits')
expect((await desk(first))?.awaiting_payer === true, 'at the store it only waits for a friend, nothing to accept')
step(`checkout: 让 TA 帮忙付款, ${due} to 阿杰; the order waits half an hour, nothing for the store to accept`)

// ---- 2. 阿杰: the card in the chat, then the transfer ----
const dm = (await api(jie.p, 'GET', '/customer/inbox')).rows.find(r => r.kind === 'dm')
expect(dm, 'the card is in 阿杰\'s messages')
await jie.p.goto(BASE + '/messages')
await jie.p.waitForSelector(':text("付款申请")')
await jie.p.goto(`${BASE}/me/chats/${dm.id ?? dm.ref ?? dm.key}`)
const card = jie.p.locator(tid('pay-card'))
await card.waitFor()
const cardSays = await card.innerText()
expect(cardSays.includes('请你帮忙付款') && cardSays.includes('江湖救急') && cardSays.includes(due) && cardSays.includes('还剩'), `the card: ${cardSays}`)
await shot(jie.p, 'pfm-04-card')
await jie.p.click(tid('pay-card-pay'))
await jie.p.waitForURL(u => u.pathname.startsWith('/pay/'))
await jie.p.waitForSelector(tid('pay-how'))
expect((await text(jie.p, 'pay-amount')).trim() === due, 'the page says the same amount')
expect((await text(jie.p, 'pay-warn')).includes('不会退给' + zhou.name), 'a refund goes to who pays')
await shot(jie.p, 'pfm-05-page')
await jie.p.click(tid('pay-go'))
await jie.p.waitForSelector(tid('pay-transfer'))
expect((await text(jie.p, 'pay-transfer-amount')).trim() === due && (await text(jie.p, 'pay-holder')).includes('马卡蒂小馆'), 'how much, and to whom')
await waits('paying')
expect(await zhou.p.locator(tid('act-cancel')).isDisabled(), '阿杰 is paying: 小周 cannot cancel now')
await shot(zhou.p, 'pfm-06-held')
await jie.p.locator(tid('pay-file')).setInputFiles({ name: 'shot.jpg', mimeType: 'image/jpeg', buffer: await picture(jie.p) })
await jie.p.waitForSelector(tid('pay-shot'))
await jie.p.fill(tid('pay-ref'), 'GC-77001')
await shot(jie.p, 'pfm-07-transfer')
await jie.p.click(tid('pay-claim'))
await jie.p.waitForSelector(tid('pay-checking'))
await waits('checking')
step('阿杰 has the card in the chat, opens the page, the order is held while the transfer is sent; 小周 sees each of it happen')

// ---- 3. the store says it came ----
const row = await desk(first)
expect(row?.pay_ask?.status === 'checking', 'the store has the transfer to check')
await staff('POST', `/merchant/orders/${row.id}/pay-ask`, { ok: true, claim: row.pay_ask.claim.id })
await jie.p.waitForSelector(tid('pay-done'), { timeout: 15000 })
await waits('paid')
await zhou.p.click(`${tid('friend-pay-quick')} >> nth=1`)
await zhou.p.waitForSelector(tid('friend-pay-thanked'))
await shot(zhou.p, 'pfm-08-thanks')
await jie.p.waitForFunction(() => document.querySelector('[data-testid=pay-thanks]')?.textContent?.includes('下次我请'), null, { timeout: 15000 })
expect((await jie.p.getAttribute(tid('pay-progress'), 'data-at')) === 'making', 'roughly where the order is')
await shot(jie.p, 'pfm-09-paid')
await jie.p.click(tid('pay-list'))
await jie.p.waitForSelector(tid('paid-for-one'))
const mine = await text(jie.p, 'paid-for-one')
expect(mine.includes(`帮${zhou.name}付`) && mine.includes(due) && mine.includes('店铺在做'), `帮 TA 付的: ${mine}`)
await shot(jie.p, 'pfm-10-list')
step('the store sees the money: both pages say paid by themselves, a thank-you goes back, 我的订单 › 帮 TA 付的 has it')

// ---- 4. by its link: to anybody, and no more than §11 ----
due = await ask(['冰柠檬茶', '瓶装水'])
const second = await place()
await zhou.p.click(tid('pay-out-qr'))
await zhou.p.waitForSelector(tid('pay-link-qr'))
const link = (await text(zhou.p, 'pay-link-url')).trim()
expect(/\/pay\/[a-z0-9]{16}$/.test(link), `the link: ${link}`)
await shot(zhou.p, 'pfm-11-link')
const anyone = await open()
await anyone.goto(link)
await anyone.waitForSelector(tid('pay-sign-in'))
const seen = await anyone.innerText('body')
expect(seen.includes(zhou.name) && seen.includes(due) && seen.includes('冰柠檬茶'), 'who asks, for what and how much')
for (const x of [zhou.no, second, DOORNOTE]) expect(!(await anyone.content()).includes(x) && !seen.includes(x), `the page tells ${x}`)
await shot(anyone, 'pfm-12-stranger')
await zhou.p.click(tid('pay-link-reset'))
await zhou.p.waitForFunction((old) => { const u = document.querySelector('[data-testid=pay-link-url]')?.textContent?.trim(); return u && u !== old }, link)
await anyone.reload()
await anyone.waitForSelector(tid('pay-gone'))
step('the link shows anybody who asks, for what and how much, and nothing of where it goes; 换一个链接 ends the old one')

// ---- 5. to the group: 阿美 pays from her balance ----
let offer = await api(mei.p, 'GET', '/stores/makati/stored')
if (!offer.campaign?.tiers?.length) {
  await staff('POST', `/merchant/branches/${bid}/marketing/terms`, {})
  await staff('POST', `/merchant/branches/${bid}/stored-campaigns`, { name: '充值送 · 代付', tiers: [{ pay: 100000, bonus: 10000 }] })
  offer = await api(mei.p, 'GET', '/stores/makati/stored')
}
const tier = offer.campaign.tiers.at(-1)
const topup = await api(mei.p, 'POST', '/stores/makati/topups', { tier_id: tier.id }, { 'Idempotency-Key': `pfm-t-${stamp}` })
await staff('POST', `/merchant/branches/${bid}/topups/${topup.id}/confirm`, { pay_type: 'cash' })
await zhou.p.click(tid('pay-link-back'))
await zhou.p.click(`${tid('pay-group')}[data-name="${groupName}"]`)
await zhou.p.click(tid('pay-send'))
await zhou.p.waitForSelector(tid('pay-people-sent'))
await mei.p.goto(`${BASE}/groups/${gid}`)
await mei.p.waitForSelector(`${tid('pay-card')}[data-status=open]`)
await mei.p.click(tid('pay-card-pay'))
await mei.p.waitForSelector(`${tid('pay-by-balance')}[aria-checked=true]`)
await shot(mei.p, 'pfm-13-balance')
await mei.p.click(tid('pay-go'))
await mei.p.waitForSelector(tid('pay-done'))
expect((await text(mei.p, 'pay-done-amount')).trim() === due, 'she paid all of it')
await zhou.p.goto(`${BASE}/groups/${gid}`)
await zhou.p.waitForSelector(`${tid('pay-card')}[data-status=paid]`)
await zhou.p.waitForSelector(`:text("${mei.name} 帮${zhou.name}付了")`)
await shot(zhou.p, 'pfm-14-group')
expect((await desk(second))?.pay_ask?.payer === mei.name, 'the store has it, paid by 阿美')
step('into the group: 阿美 pays from her balance in one tap, the card says paid and the group is told once')

// ---- 6. a new customer asks twice a day; one not waited for ----
await ask(['瓶装水', '卤肉饭'])
await zhou.p.click(tid('place-order'))
await zhou.p.waitForSelector(':text("今天找人付的次数用完了")')
await shot(zhou.p, 'pfm-15-limit')
step('a third time the same day is refused, and says so at the checkout')
await ask(['瓶装水', '卤肉饭'], mei.p)
const third = await place(mei.p)
await mei.p.click(tid('pay-people-close'))
await waits('open', mei.p)
await mei.p.click(tid('friend-pay-self'))
await mei.p.waitForFunction(() => document.querySelector('[data-testid=status]')?.textContent?.includes('等待商家接单'), null, { timeout: 15000 })
await shot(mei.p, 'pfm-16-self')
const own = await desk(third, mei.p)
expect(own && !own.awaiting_payer && own.payment_status !== 'paid', 'the store has it, to be paid at pickup')
step('不等了，我自己付: the store has the order at once, to be paid at pickup')

if (errors.length) throw new Error(errors.join('\n'))
console.log('ALL GOOD')
await browser.close()
})().catch(async (e) => { console.error('FAILED:', e.message); process.exit(1) })
