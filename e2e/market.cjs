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
//
// The third batch on the way: "帮我填" drafts the listing from its picture (the
// tests' stand-in model); the Makati store offers its door as a place to
// meet, and the card to meet is set there; after the sale both sides review
// each other, the seller's good reviews show on the listing, the buyer
// copies the listing as a card, and the platform's overview counts it.
// Usage: BASE_URL=http://localhost:8080 node e2e/market.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, toPlaza } = require('./lib.cjs')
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
await api(admin, 'PUT', '/admin/community/settings', { ...community, ai_on: false, ai_write_model: 'stub', ai_write_day: Math.max(community.ai_write_day, 5) })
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
const storeName = store.branch.name
// the store offers its door as a place to meet (§6.5): 进阶功能 F30 (docs/MERCHANT_FEATURES_DESIGN.md)
await owner.goto(BASE + '/merchant/features?f=meet_spot')
const spotRow = owner.locator(`${tid('feature-row')}[data-feature=meet_spot]`)
await spotRow.waitFor()
if ((await spotRow.getAttribute('data-on')) !== 'true') {
  await spotRow.locator(tid('feature-switch')).click()
  await owner.click(tid('feature-on-go'))
}
await owner.locator(`${tid('feature-row')}[data-feature=meet_spot][data-on=true]`).waitFor()
await spotRow.screenshot({ path: `${SHOTS}/xz-b3-01-meet-spot.png` })
step('the Makati store turns on "二手见面点" in 进阶功能')
async function finish(no) {
  // the newest with that number: numbers start again each day (Manila time), so an
  // order of yesterday, made earlier in the same run, can carry it too
  let o
  for (const scope of ['active', 'history']) {
    for (const x of (await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)).orders) {
      if (x.public_no === no && (!o || x.id > o.id)) o = x
    }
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

// ---- from the plaza's 二手闲置 channel to the form; the gate the first time ----
await seller.goto(BASE + '/')
await seller.waitForSelector(tid('mall'))
await toPlaza(seller)
await shot(seller, 'xz-02-plaza')
await seller.click(tid('plaza-ch-market'))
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
step('the plaza\'s card leads to the channel; "发闲置" asks for the age, the rules and a nickname the first time')

await seller.setInputFiles(tid('listing-photo-input'), await picture(seller))
await seller.waitForSelector(tid('listing-photo') + ' img')
// "帮我填" (§6.3, Q14): the stand-in model drafts a lamp; the seller writes over it
await seller.click(tid('listing-fill'))
await seller.waitForFunction(() => (document.querySelector('[data-testid=listing-title]')?.value ?? '') !== '')
expect((await seller.inputValue(tid('listing-title'))).includes('台灯'), 'the draft\'s title')
expect(await seller.locator('[data-cond=light].on').count() === 1, 'the draft\'s condition')
await shot(seller, 'xz-b3-02-fill')
step('"帮我填" drafts the title, kind, condition and description from the first picture')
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

// ---- on a computer (docs/PLAZA_PC_DESIGN.md §7, §9, §21): no left column;
// the filters are buttons in the row under the channels, each opening a small
// panel, and take effect at once; the listing opens in a window over the list,
// with its own address; opened afresh, it is its page in two halves ----
const pc = await open({ width: 1440, height: 900 }, HERE)
await pc.goto(BASE + '/market')
await pc.waitForSelector(`${tid('plaza-top')} ${tid('plaza-ch-market')}.on`)
expect(await pc.locator('.pz-rail').count() === 0, 'no left column')
for (const id of ['market-sell', 'plaza-me']) expect(await pc.locator(`${tid('plaza-top')} ${tid(id)}`).count() === 1, `${id} is in the top row`)
for (const id of ['market-f-cat', 'market-f-price', 'market-f-cond', 'market-deliver', 'market-leaving'])
  expect(await pc.locator(`${tid('plaza-row2')} ${tid(id)}`).count() === 1, `${id} is in the second row`)
await pc.fill(tid('market-search'), title)
await pc.press(tid('market-search'), 'Enter')
const pcItem = pc.locator(`${tid('listing-item')}[data-id="${listingId}"]`)
await pcItem.waitFor()
expect(await pc.locator(`${tid('market-list')} > .col`).count() === 5, 'five columns at 1440')
await pc.click(tid('market-f-price'))
await pc.waitForSelector(tid('market-f-price-panel'))
await pc.fill(tid('market-min'), '2000')
await pc.press(tid('market-min'), 'Tab')
await pcItem.waitFor({ state: 'detached' })
expect(await pc.locator(`${tid('market-f-price')}.on`).count() === 1 && (await pc.locator(tid('market-f-price')).innerText()).includes('2000'), 'the button says the price asked')
await shot(pc, 'xz-pc-00-filter')
await pc.click(tid('market-reset'))
await pc.waitForSelector(tid('market-f-price-panel'), { state: 'detached' })
await pcItem.waitFor()
expect(await pc.locator(`${tid('market-f-price')}.on`).count() === 0, '"重置" clears the button')
// a price typed and the panel closed under it, by Enter and by a press on
// the page: taken all the same (review 21f1e0c F11a+F11b-1)
await pc.click(tid('market-f-price'))
await pc.fill(tid('market-min'), '2000')
await pc.press(tid('market-min'), 'Enter')
await pc.waitForSelector(tid('market-f-price-panel'), { state: 'detached' })
await pcItem.waitFor({ state: 'detached' })
expect((await pc.locator(tid('market-f-price')).innerText()).includes('2000'), 'Enter takes the price typed')
await pc.click(tid('market-reset'))
await pcItem.waitFor()
await pc.click(tid('market-f-price'))
await pc.fill(tid('market-max'), '5')
await pc.locator(tid('market-search')).click()
await pc.waitForSelector(tid('market-f-price-panel'), { state: 'detached' })
await pcItem.waitFor({ state: 'detached' })
expect(await pc.locator(`${tid('market-f-price')}.on`).count() === 1, 'a press outside takes the price typed')
await pc.click(tid('market-reset'))
await pcItem.waitFor()
step('on a computer the price from its button takes effect at once, also when the panel is closed by Enter or a press outside, and "重置" brings it back')
await pcItem.click()
await pc.waitForSelector(`${tid('listing-overlay')}[data-id="${listingId}"] ${tid('listing-detail')}`)
expect(new URL(pc.url()).pathname === `/market/${listingId}`, 'the address is the listing\'s')
expect(await pc.locator(tid('market-list')).count() === 1, 'the list is still under it')
expect(await pc.locator(`${tid('listing-overlay')} ${tid('listing-chat')}`).isVisible(), '"聊一聊" in the first screen')
await shot(pc, 'xz-pc-01-window')
await pc.keyboard.press('Escape')
await pc.waitForSelector(tid('listing-overlay'), { state: 'detached' })
expect(new URL(pc.url()).pathname === '/market', 'Esc goes back to the list')
await pc.goto(BASE + `/market/${listingId}`)
await pc.waitForSelector(`${tid('listing-view')}.split ${tid('listing-detail')}`)
expect(await pc.locator(tid('listing-overlay')).count() === 0 && await pc.locator(tid('plaza-top')).count() === 1, 'opened afresh: the page, under the plaza\'s top row')
await shot(pc, 'xz-pc-02-page')
await pc.context().close()
step('on a computer the listing opens over the list at its own address; Esc closes it; afresh it is a page in two halves')

// ---- somebody near finds it, wants it, writes ----
const buyer = await open({ width: 390, height: 844 }, HERE)
await buyer.goto(BASE + '/account/login')
await buyer.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await buyer.check(tid('login-agree'))
await buyer.click(tid('login-send'))
await buyer.waitForURL(u => u.pathname !== '/account/login')
await buyer.goto(BASE + '/')
await buyer.waitForSelector(tid('mall'))
await toPlaza(buyer)
await buyer.click(tid('plaza-ch-market'))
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
await seller.goto(BASE + '/messages')
const crow = seller.locator(`${tid('listing-chat-row')}[href="/me/deals/${dealId}"]`)
await crow.waitFor()
expect((await crow.getAttribute('data-side')) === 'seller', 'the seller\'s side')
expect(await crow.locator(tid('listing-chat-unread')).count() === 1, 'unread')
await crow.click()
await seller.waitForSelector(`${tid('ldeal')}[data-side=seller]`)
await seller.waitForSelector(tid('deal-tip'))
expect((await seller.locator(tid('deal-tip')).innerText()).includes('定金'), 'the warning about a deposit, on the seller\'s side')
// the answer quotes the question (docs/IM_UX_DESIGN.md §6.7)
await seller.locator(`${tid('deal-msg')}[data-mine=false]`, { hasText: '定金' }).click({ button: 'right' })
await seller.click(tid('msg-reply'))
await seller.waitForSelector(tid('quote-bar'))
await seller.fill(tid('deal-input'), '还在的，见面看货再付钱就好')
await seller.click(tid('deal-send'))
await seller.locator(`${tid('deal-msg')}[data-mine=true]`, { hasText: '见面看货' }).waitFor()
await seller.click(tid('ldeal-meet'))
await seller.waitForSelector(tid('meet-sheet'))
expect(!!(await seller.inputValue(tid('meet-at'))), 'tomorrow, to begin with')
// the store near that is a place to meet (§6.5)
await seller.locator(`${tid('meet-spot')}[data-id="${bid}"]`).click()
expect((await seller.inputValue(tid('meet-place'))) === storeName, 'the place is the store')
await shot(seller, 'xz-10-meet')
await seller.click(tid('meet-send'))
await seller.waitForSelector(tid('meet-sheet'), { state: 'detached' })
await seller.locator(tid('deal-meet'), { hasText: storeName }).waitFor()
expect(await seller.locator(tid('deal-meet-spot')).count() > 0, 'the card says it is a place to meet')
step('the seller sees the warning about the deposit, answers and sends the card to meet at the store')

await buyer.reload()
const meet = buyer.locator(tid('deal-meet'), { hasText: storeName })
await meet.waitFor()
await meet.locator(tid('meet-ok')).click()
await buyer.waitForSelector(`${tid('deal-meet')}[data-state=ok]`)
await shot(buyer, 'xz-11-meet-ok')
step('the buyer says yes to the time and the place')

// ---- a reaction and a recall (§6.8, §6.9) ----
const answered = buyer.locator(`${tid('deal-msg')}[data-mine=false]`, { hasText: '见面看货' })
expect((await answered.locator(tid('msg-quote')).innerText()).includes('定金'), 'the seller\'s answer quotes the question')
await answered.click({ button: 'right' })
await buyer.click(`${tid('msg-react')}[data-e="👍"]`)
await buyer.locator(`${tid('msg-react-pill')}[data-e="👍"][aria-pressed=true]`).waitFor()
await buyer.fill(tid('deal-input'), '我带现金过去，一千块')
await buyer.click(tid('deal-send'))
const slip = buyer.locator(`${tid('deal-msg')}[data-mine=true]`, { hasText: '一千块' })
await slip.click({ button: 'right' })
await buyer.click(tid('msg-recall'))
await buyer.waitForSelector(`${tid('deal-recalled')}[data-mine=true]`)
await buyer.click(tid('deal-reedit'))
expect((await buyer.inputValue(tid('deal-input'))).includes('一千块'), 'the recalled words are back in the box')
await buyer.fill(tid('deal-input'), '')
await seller.waitForSelector(`${tid('deal-recalled')}[data-mine=false]`)
await seller.waitForSelector(`${tid('msg-react-pill')}[data-e="👍"]`)
expect(!(await seller.locator(tid('deal-msg'), { hasText: '一千块' }).count()), 'the seller no longer sees what was recalled')
await shot(buyer, 'xz-11b-actions')
step('the buyer reacts to the answer and takes a message back; the seller sees both')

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

// ---- the reviews (§6.7) ----
await buyer.waitForSelector(tid('ldeal-review'))
await buyer.click(tid('rv-good'))
await buyer.fill(tid('rv-body'), '东西和描述一样，人很好')
await buyer.click(tid('rv-send'))
await buyer.waitForSelector(tid('rv-mine'))
await shot(buyer, 'xz-b3-03-review')
await seller.goto(BASE + `/me/deals/${dealId}`)
await seller.waitForSelector(tid('rv-theirs'))
expect((await seller.locator(tid('rv-theirs')).innerText()).includes('描述一样'), 'the seller reads the buyer\'s review')
await seller.click(tid('rv-good'))
await seller.click(tid('rv-send'))
await seller.waitForSelector(tid('rv-mine'))
expect(await seller.locator(tid('ldeal-buyer-record')).isVisible(), 'the seller sees what other sellers said of the buyer')
step('after the sale the buyer and the seller review each other, once')

await buyer.goto(BASE + `/market/${listingId}`)
await buyer.waitForSelector(tid('seller-good'))
expect((await buyer.locator(tid('seller-reviews')).innerText()).includes('描述一样'), 'the review under the seller')
await shot(buyer, 'xz-b3-04-seller')
// "复制卡片" (§13): to paste to a store or the platform's support
await buyer.click(tid('listing-menu'))
await buyer.click(tid('listing-copy-card'))
await buyer.waitForSelector(tid('clip-toast'))
step('the seller\'s good reviews show on the listing; the buyer copies it as a card')

await admin.goto(BASE + '/admin/community/overview')
await admin.waitForSelector(tid('cyo-market'))
expect(Number(await admin.locator(tid('cyo-mk-listings')).innerText()) >= 1, 'the month\'s listings')
expect(Number(await admin.locator(tid('cyo-mk-sold')).innerText()) >= 1, 'the month\'s sales')
await admin.locator(tid('cyo-market')).screenshot({ path: `${SHOTS}/xz-b3-05-overview.png` })
step('the community overview counts the second-hand market and the jobs')

// put the country, the writing help and the place to meet back as they were
if (phBefore) await api(admin, 'PUT', '/admin/channels/countries/PH', phBefore)
await api(admin, 'PUT', '/admin/community/settings', community)
await api(owner, 'POST', `/merchant/branches/${bid}/features/meet_spot`, { on: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('market: all good')
})().catch(e => { console.error(e); process.exit(1) })
