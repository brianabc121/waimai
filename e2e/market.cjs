// 二手闲置 in a real browser (docs/SECONDHAND_JOBS_DESIGN.md, second batch):
// the platform opens second-hand in the Philippines; a customer with a
// finished order goes from the mall's card to the channel, joins the
// community on the way and lists a pram with a picture (a WeChat id in the
// description is turned back first); a new seller's first listing waits for
// the platform, which lets it out. Somebody else near finds it by searching,
// wants it, and writes from the listing; a link is never sent; a deposit in
// a message puts a warning on the seller's side. The seller answers from
// "消息", sends the card to meet, the buyer says yes, and the seller marks it
// sold to them: the buyer's conversation says so, and it is under "已卖出".
// Usage: BASE_URL=http://localhost:8080 node e2e/market.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// near the Makati demo store
const HERE = { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const stamp = String(Date.now() % 100000).padStart(5, '0')
const title = `九成新婴儿车${stamp}`
// a picture drawn in the page, different every run (the same picture again
// reads as copying, §9)
async function picture(page) {
  const b64 = await page.evaluate((seed) => {
    const c = document.createElement('canvas'); c.width = 600; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = '#efe6d8'; g.fillRect(0, 0, 600, 600)
    for (let i = 0; i < 14; i++) { g.fillStyle = `hsl(${(seed * 31 + i * 47) % 360} 65% 55%)`; g.fillRect((seed * 11 + i * 83) % 520, (seed * 5 + i * 61) % 520, 80, 80) }
    return c.toDataURL('image/png').split(',')[1]
  }, Number(stamp))
  return { name: 'pram.png', mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}

// ---- the platform opens second-hand in the Philippines ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const settings = await api(admin, 'GET', '/admin/channels')
const phBefore = settings.countries.find(c => c.code === 'PH')
const community = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...community, ai_on: false })
await admin.goto(BASE + '/admin/channels')
await admin.waitForSelector(tid('chs-country-PH'))
await admin.selectOption(tid('chs-market-PH'), 'open')
await admin.click(tid('chs-save-PH'))
await admin.locator(tid('chs-country-PH') + ' .ok').waitFor()
await admin.waitForSelector(tid('chs-market'))
await shot(admin, 'xz-01-settings')
step(`the platform opens second-hand in the Philippines (it was "${phBefore?.market ?? 'view'}")`)

// ---- a customer with a finished order ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
async function finish(no) {
  let o
  for (const scope of ['active', 'history']) {
    o = (await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)).orders.find(x => x.public_no === no)
    if (o) break
  }
  expect(o, `order ${no} is on the desk`)
  o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
  o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
}
const seller = await open({ width: 390, height: 844 }, HERE)
await seller.goto(BASE + '/s/makati')
await seller.waitForSelector('.item')
await seller.click('.item:has-text("卤肉饭") .stepper button.fill')
await seller.click('.cartbar .btn.primary')
await customerLogin(seller, null, { pickup: true })
await seller.fill('input[autocomplete=name]', '陈小姐')
await seller.locator('.bottombar .btn.primary').click()
await seller.waitForURL('**/o/**')
await seller.waitForSelector(tid('status'))
await finish((await seller.locator(tid('order-no')).innerText()).trim())
step('a customer has a finished order at the Makati store')

// ---- from the mall's card to the form; the gate the first time ----
await seller.goto(BASE + '/')
await seller.waitForSelector(tid('mall-market-card'))
await shot(seller, 'xz-02-mall')
await seller.click(tid('mall-market-card'))
await seller.waitForURL(u => u.pathname === '/market')
await seller.click(tid('market-sell'))
await seller.waitForURL(u => u.pathname === '/market/new')
await seller.waitForSelector(tid('listing-gate'))
await seller.fill(tid('gate-nickname'), `小陈${stamp}`)
await seller.check(tid('gate-age'))
await seller.check(tid('gate-rules'))
await shot(seller, 'xz-03-gate')
await seller.click(tid('gate-go'))
await seller.waitForSelector(tid('listing-form'))
step('the mall\'s card leads to the channel; "发闲置" asks for the age, the rules and a nickname the first time')

await seller.setInputFiles(tid('listing-photo-input'), await picture(seller))
await seller.waitForSelector(tid('listing-photo') + ' img')
await seller.fill(tid('listing-title'), title)
await seller.click('[data-cat=baby]')
await seller.click('[data-cond=light]')
await seller.fill(tid('listing-price-input'), '1200')
await seller.fill(tid('listing-body-input'), '用了一年，轮子和刹车都好，可折叠。加我微信 chen88123 详聊')
if (!(await seller.inputValue(tid('listing-area')))) await seller.click(tid('listing-here'))
await seller.fill(tid('listing-area'), 'Legaspi Village')
await seller.check(tid('listing-deliver'))
await seller.waitForSelector(tid('listing-publish') + ':not([disabled])')
await seller.click(tid('listing-publish'))
await seller.waitForSelector(tid('listing-form-error'))
expect(/微信|WeChat|联系方式/i.test(await seller.locator(tid('listing-form-error')).innerText()), 'a contact in the description is turned back')
await shot(seller, 'xz-04-contact')
await seller.fill(tid('listing-body-input'), '用了一年，轮子和刹车都好，可折叠。见面看货，周末都有空。')
await seller.click(tid('listing-publish'))
await seller.waitForURL(u => /^\/market\/\d+$/.test(u.pathname))
const listingId = Number(new URL(seller.url()).pathname.split('/').pop())
await seller.waitForSelector(tid('listing-own'))
const held = await seller.locator(tid('listing-status')).count() > 0
step(`a WeChat id is turned back; without it the pram is listed (#${listingId}${held ? ', held: a new seller' : ''})`)

if (held) {
  // a new seller's first listings are looked at first (§8.2)
  await admin.goto(BASE + '/admin/community')
  const kase = admin.locator(tid('cyq-case'), { hasText: title })
  await kase.waitFor()
  await kase.click()
  await admin.waitForSelector(`${tid('cyq-body')}:has-text("${title}")`)
  await shot(admin, 'xz-05-queue')
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await kase.waitFor({ state: 'detached' })
  await seller.reload()
  await seller.waitForSelector(tid('listing-own'))
  expect(!(await seller.locator(tid('listing-status')).count()), 'let out')
  step('the platform finds it in the queue and lets it out')
}
await shot(seller, 'xz-06-mine')

// ---- somebody near finds it, wants it, writes ----
const buyer = await open({ width: 390, height: 844 }, HERE)
await buyer.goto(BASE + '/account/login')
await buyer.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await buyer.check(tid('login-agree'))
await buyer.click(tid('login-send'))
await buyer.waitForURL(u => u.pathname !== '/account/login')
await buyer.goto(BASE + '/')
await buyer.waitForSelector(tid('mall-market-card'))
await buyer.click(tid('mall-market-card'))
await buyer.waitForURL(u => u.pathname === '/market')
await buyer.fill(tid('market-search'), title)
await buyer.press(tid('market-search'), 'Enter')
const item = buyer.locator(`${tid('listing-item')}[data-id="${listingId}"]`)
await item.waitFor()
expect((await item.innerText()).includes('1,200') || (await item.innerText()).includes('1200'), 'the price on the card')
await shot(buyer, 'xz-07-channel')
await item.click()
await buyer.waitForSelector(`${tid('listing-detail')}[data-id="${listingId}"]`)
expect((await buyer.locator(tid('listing-title')).innerText()) === title, 'the title')
expect(await buyer.locator(tid('listing-away')).isVisible(), 'a rough distance, never the point')
expect(await buyer.locator(tid('listing-safety')).isVisible(), 'the safety card')
await buyer.click(tid('listing-want'))
await buyer.waitForSelector(tid('listing-want') + '.on')
await shot(buyer, 'xz-08-listing')
step('somebody near finds it by searching: the price, a rough distance, the safety card; they want it')

await buyer.click(tid('listing-chat'))
await buyer.waitForSelector(tid('deal-first'))
await buyer.fill(tid('deal-first-input'), '你好，还在吗？')
await buyer.click(tid('deal-first-send'))
await buyer.waitForURL(u => /^\/me\/deals\/\d+$/.test(u.pathname))
const dealId = Number(new URL(buyer.url()).pathname.split('/').pop())
await buyer.waitForSelector(`${tid('ldeal')}[data-side=buyer]`)
await buyer.locator(tid('deal-msg'), { hasText: '还在吗' }).waitFor()
await buyer.fill(tid('deal-input'), '这里付款更快 https://pay.example.com/abc')
await buyer.click(tid('deal-send'))
await buyer.waitForSelector(tid('deal-error'))
expect(!(await buyer.locator(tid('deal-msg'), { hasText: 'pay.example' }).count()), 'a link is never sent')
await buyer.fill(tid('deal-input'), '我先转你定金可以吗？')
await buyer.click(tid('deal-send'))
await buyer.locator(tid('deal-msg'), { hasText: '定金' }).waitFor()
await shot(buyer, 'xz-09-buyer')
step(`they write from the listing (conversation #${dealId}); a link is turned back`)

// ---- the seller answers from "消息"; the card to meet ----
await seller.goto(BASE + '/me/messages?tab=chats')
const crow = seller.locator(`${tid('listing-chat-row')}[href="/me/deals/${dealId}"]`)
await crow.waitFor()
expect((await crow.getAttribute('data-side')) === 'seller', 'the seller\'s side')
expect(await crow.locator(tid('listing-chat-unread')).count() === 1, 'unread')
await crow.click()
await seller.waitForSelector(`${tid('ldeal')}[data-side=seller]`)
await seller.waitForSelector(tid('deal-tip'))
expect((await seller.locator(tid('deal-tip')).innerText()).includes('定金'), 'the warning about a deposit, on the seller\'s side')
await seller.fill(tid('deal-input'), '还在的，见面看货再付钱就好')
await seller.click(tid('deal-send'))
await seller.locator(`${tid('deal-msg')}[data-mine=true]`, { hasText: '见面看货' }).waitFor()
await seller.click(tid('ldeal-meet'))
await seller.waitForSelector(tid('meet-sheet'))
expect(!!(await seller.inputValue(tid('meet-at'))), 'tomorrow, to begin with')
await seller.fill(tid('meet-place'), 'Greenbelt 1 门口')
await shot(seller, 'xz-10-meet')
await seller.click(tid('meet-send'))
await seller.waitForSelector(tid('meet-sheet'), { state: 'detached' })
await seller.locator(tid('deal-meet'), { hasText: 'Greenbelt' }).waitFor()
step('the seller sees the warning about the deposit, answers and sends the card to meet')

await buyer.reload()
const meet = buyer.locator(tid('deal-meet'), { hasText: 'Greenbelt' })
await meet.waitFor()
await meet.locator(tid('meet-ok')).click()
await buyer.waitForSelector(`${tid('deal-meet')}[data-state=ok]`)
await shot(buyer, 'xz-11-meet-ok')
step('the buyer says yes to the time and the place')

// ---- sold, to them ----
await seller.reload()
await seller.waitForSelector(`${tid('deal-meet')}[data-state=ok]`)
await seller.click(tid('ldeal-sold'))
await seller.waitForSelector(tid('sold-sheet'))
await seller.click(`${tid('sold-to')}[data-thread="${dealId}"]`)
await shot(seller, 'xz-12-sold')
await seller.click(tid('sold-go'))
await seller.waitForSelector(tid('sold-sheet'), { state: 'detached' })
await seller.waitForSelector(`${tid('ldeal-pin')} [data-phase=sold]`)
await seller.goto(BASE + '/me/listings?tab=sold')
await seller.waitForSelector(`${tid('my-listing')}[data-id="${listingId}"][data-phase=sold]`)
await shot(seller, 'xz-13-my-sold')
step('the seller marks it sold to the buyer; it is under "已卖出"')

await buyer.reload()
await buyer.waitForSelector(`${tid('deal-event')}[data-event=sold_you]`)
expect((await buyer.locator(tid('ldeal-pin')).innerText()).includes('卖给了你'), 'the pinned listing says so')
await shot(buyer, 'xz-14-sold-you')
step('the buyer\'s conversation says it was sold to them')

// put the country back as it was
if (phBefore) await api(admin, 'PUT', '/admin/channels/countries/PH', phBefore)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('market: all good')
})().catch(e => { console.error(e); process.exit(1) })
