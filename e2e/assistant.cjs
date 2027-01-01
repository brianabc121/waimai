// The message assistant in a real browser
// (docs/MESSAGE_ASSISTANT_DESIGN.md): the platform turns it on, a customer's
// booking is answered by the assistant (AI label, the line across the top,
// buttons), the customer confirms, the store's desk gets the request card
// with links to the customer's own words, takes it over and answers; the
// store's settings page tries it; another customer asks about offers and a
// product and taps the product's card (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5);
// the staff answer a question the assistant could not, and the next customer
// is answered with what it learnt; the knowledge tab undoes it (§7);
// the platform's quality tab and the token usage page lead back to the
// conversation. What the customer said of themselves is remembered: the
// desk's column and the next request's card show it, the customer deletes it
// under 我的 and says "忘掉我的信息" (§6).
// Usage: BASE_URL=http://localhost:8080 node e2e/assistant.cjs
// (needs seed data and the API started with OTP_DEV_ECHO=true and
// EMBED_WORKER=true; the assistant runs on the stand-in model "stub", so no key is
// needed)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { deskTab } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
}
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
// a filter of the desk's list: in the row, or under the button at its end when the row has no room
const deskTab = async (desk, id) => {
  await desk.locator(tid(id)).waitFor({ state: 'attached' })
  await desk.waitForTimeout(300)   // the row measures its room
  if (await desk.locator(tid(id)).isVisible()) return desk.click(tid(id))
  await desk.click(tid('desk-tabs-more'))
  await desk.click(tid(id + '-more'))
}
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
// a Philippine mobile number is 9 and nine digits; each customer of the test has their own,
// and their own last four digits too: the desk shows a customer as "尾号 1234" and the
// test finds their row by them (two alike once made the row ambiguous)
const tails = new Set()
const phoneLocal = () => {
  for (;;) {
    const p = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
    if (!tails.has(p.slice(-4))) { tails.add(p.slice(-4)); return p }
  }
}
const local = phoneLocal()
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const WAIT = { timeout: 45000 } // the assistant waits 3 s for more words, then the worker picks it up

// ---- the platform turns the assistant on, with the stand-in model ----
const adminCtx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, ...opts })
const admin = await adminCtx.newPage()
watch(admin)
await staffLogin(admin, 'admin')
await admin.goto(BASE + '/admin/assistant')
await admin.waitForSelector(tid('aa-store-on'))
const before = await admin.evaluate(() => fetch('/api/v1/admin/assistant', { credentials: 'include' }).then(r => r.json()))
await admin.check(tid('aa-store-on'))
await admin.check(tid('aa-support-on'))
// the stand-in model for every step (the models tab itself is e2e/assistant-debug.cjs): the old
// one-model switch, and a saved set of models, which wins over the switch once there is one
const adminApi = (method, path, body) => admin.evaluate(([m, p, b]) => fetch('/api/v1' + p, {
  method: m, credentials: 'include', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
  body: b ? JSON.stringify(b) : undefined,
}).then(async r => ({ status: r.status, body: await r.json().catch(() => null) })), [method, path, body])
const modelsBefore = (await adminApi('GET', '/admin/assistant/models')).body
expect((await adminApi('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: 'stub' } })).status === 200, 'the stand-in model is set')
const stubModels = JSON.parse(JSON.stringify(modelsBefore.config))
for (const k of ['route', 'summary', 'learn', 'compress']) stubModels[k].model = 'stub'
for (const k of ['s', 'm', 'l']) stubModels.reply[k].model = 'stub'
stubModels.trial.model = ''; stubModels.judge.model = 'stub-judge'
expect((await adminApi('PUT', '/admin/assistant/models', { models: stubModels, note: 'e2e 替身' })).status === 200, 'the stand-in models are saved')
await admin.click(tid('aa-save'))
await admin.waitForSelector(tid('aa-note'))
await admin.screenshot({ path: `${SHOTS}/assistant-admin-settings.png` })
step('the platform turns the store and support assistants on')

// put the platform's switches back, so the other chat tests meet no assistant
const restore = async () => {
  const st = await admin.evaluate(s => fetch('/api/v1/admin/assistant', {
    method: 'PUT', credentials: 'include', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
    body: JSON.stringify({ settings: s }),
  }).then(r => r.status), { ASSISTANT_MODEL: '', ...(before.settings ?? {}) })
  expect(st === 200, 'the assistant settings are put back (' + st + ')')
  const m = await adminApi('PUT', '/admin/assistant/models', { models: modelsBefore.config, note: 'e2e 还原' })
  expect(m.status === 200, 'the models are put back (' + m.status + ')')
}

try {
  // ---- the customer asks for a booking ----
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
  const page = await ctx.newPage()
  watch(page)
  await page.goto(BASE + '/chat/makati')
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), local)
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname === '/chat/makati')
  await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
  const ask = '你好，我想预订明天中午 ' + local.slice(-4)
  await page.fill(tid('chat-input'), ask)
  await page.click(tid('chat-send'))
  await page.waitForSelector(`${tid('chat-msg')}[data-bot]`, WAIT)
  await page.waitForSelector(`${tid('assist-bar')}[data-state=on]`, WAIT)
  expect(await page.locator(tid('chat-bot-name')).first().innerText().then(s => /AI/.test(s)), 'the assistant\'s messages carry the AI label')
  expect(await page.locator(tid('chat-privacy')).innerText().then(s => s.includes('AI')), 'the privacy line says some answers are written by AI')
  await page.screenshot({ path: `${SHOTS}/assistant-customer-ask.png` })
  step('the assistant answers the customer first, labelled AI, with the line across the top')

  await page.fill(tid('chat-input'), '6个人，不要香菜')
  await page.click(tid('chat-send'))
  const yes = page.locator(`${tid('chat-choice')}[data-act=confirm]`)
  await yes.waitFor(WAIT)
  await page.screenshot({ path: `${SHOTS}/assistant-customer-recap.png` })
  await yes.click()
  await page.waitForSelector(`${tid('assist-bar')}[data-state=handed]`, WAIT)
  await page.screenshot({ path: `${SHOTS}/assistant-customer-handed.png` })
  step('the assistant reads the request back; the customer taps "yes" and it is handed to the staff')

  // ---- the store's desk ----
  const deskCtx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, ...opts })
  const desk = await deskCtx.newPage()
  watch(desk)
  await staffLogin(desk, 'owner1')
  await desk.goto(BASE + '/merchant/messages')
  await deskTab(desk, 'chat-f-need')
  // the row is the customer's by their account: the last four digits a row shows are not one customer's
  // (another test's customer drew the same four once, PR #254)
  const me = await page.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
  const row = desk.locator(`${tid('chat-row')}[data-customer="${me}"]`)
  await row.waitFor(WAIT)
  expect(await row.locator(tid('chat-row-assist')).getAttribute('data-status') === 'pending', 'the list says a request is waiting')
  await row.click()
  const card = desk.locator(tid('assist-card'))
  await card.waitFor()
  await desk.waitForSelector(`${tid('assist-card')} ${tid('assist-title')}`)
  await desk.waitForSelector(tid('assist-src'), WAIT)
  await desk.waitForSelector(`${tid('chat-msg')}[data-bot]`)
  await desk.locator(tid('assist-src')).first().click()
  await desk.waitForSelector('.cp-msg.lit')
  step('the desk lists the request first and opens its card; "their words" marks the customer\'s message')

  await desk.waitForSelector(tid('assist-fill'), WAIT)
  await desk.click(tid('assist-fill'))
  expect((await desk.inputValue(tid('chat-input'))).length > 0, 'the suggested answer fills the box')
  await desk.screenshot({ path: `${SHOTS}/assistant-desk.png` })
  await desk.click(tid('assist-take'))
  await desk.waitForSelector(`${tid('assist-card')}[data-status=handling]`)
  await desk.press(tid('chat-input'), 'Enter')
  await desk.waitForSelector(tid('chat-took-over'))
  await page.waitForSelector(`${tid('chat-msg')}[data-mine=false]:not([data-bot])`, WAIT)
  await page.waitForSelector(tid('assist-bar'), { state: 'detached', ...WAIT })
  await desk.click(tid('assist-good'))
  await desk.click(tid('assist-done'))
  await desk.waitForSelector(tid('assist-history'))
  step('the staff take it over, send the suggested answer, rate the summary and close it; the customer\'s line goes away')

  // ---- what the assistant remembers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6) ----
  // the request is done: what the customer said of themselves is remembered, with a line on the inquiry
  const remembered = async () => {
    for (let i = 0; i < 15; i++) {
      await desk.waitForSelector(`${tid('memory-item')}, ${tid('memory-empty')}`, WAIT)
      if (await desk.locator(`${tid('memory-item')}[data-kind=diet]`).count()) return
      await desk.waitForTimeout(3000)
      await desk.reload()
    }
    throw new Error('the desk shows nothing remembered')
  }
  await remembered()
  const fact = desk.locator(`${tid('memory-item')}[data-kind=diet]`)
  await fact.waitFor()
  expect((await fact.innerText()).includes('不要香菜'), 'the desk shows what the customer said')
  expect(await desk.locator(`${tid('memory-item')}[data-kind=episode]`).count() === 1, 'and a line on the inquiry')
  await desk.waitForSelector(`${tid('chat-msg')}[data-bot]`, WAIT)
  await fact.locator(tid('memory-src')).click()
  await desk.waitForSelector('.cp-msg.lit')
  await desk.screenshot({ path: `${SHOTS}/assistant-memory-desk.png` })
  step('once the request is done, the desk\'s column shows what the assistant remembers; "their words" marks the message')


  const phoneCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
  const phone = await phoneCtx.newPage()
  watch(phone)
  await staffLogin(phone, 'owner1')
  await phone.goto(BASE + '/merchant/messages?c=' + new URL(desk.url()).searchParams.get('c'))
  await phone.waitForSelector(`${tid('chat-msg')}[data-bot]`, WAIT)
  await phone.screenshot({ path: `${SHOTS}/assistant-desk-phone.png` })
  await phone.click(tid('chat-info-open'))
  await phone.waitForSelector(`${tid('chat-info')}.open ${tid('memory-item')}`)
  await phone.screenshot({ path: `${SHOTS}/assistant-memory-phone.png` })
  await phone.close()
  step('on a phone the customer\'s name opens their details with what the assistant remembers')

  // the customer sees it under 我的 and deletes it; "忘掉我的信息" deletes the rest at once
  await page.goto(BASE + '/me/profile')
  await page.click(tid('profile-memories'))
  await page.waitForURL(u => u.pathname === '/me/memories')
  const mine = page.locator(tid('memo-store'))
  await mine.first().waitFor()
  expect(await mine.count() === 1, 'one store remembers the customer')
  const said = mine.locator(`${tid('memo-item')}[data-kind=diet]`)
  expect((await said.innerText()).includes('不要香菜'), 'the customer sees what they said')
  await page.screenshot({ path: `${SHOTS}/assistant-memory-customer.png` })
  await said.locator(tid('memo-del')).click()
  await page.waitForSelector(tid('memo-note'))
  expect(await mine.locator(`${tid('memo-item')}[data-kind=diet]`).count() === 0, 'it is deleted')
  expect(await mine.locator(tid('memo-item')).count() > 0, 'the lines on the inquiries stay')
  step('the customer sees under 我的 what the store remembers, and deletes one item')

  await page.goto(BASE + '/chat/makati')
  await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
  expect((await page.locator(tid('chat-privacy')).innerText()).includes('偏好'), 'the privacy line says it remembers preferences')
  await page.fill(tid('chat-input'), '忘掉我的信息')
  await page.click(tid('chat-send'))
  await page.waitForSelector(tid('chat-forgot'), WAIT)
  await page.screenshot({ path: `${SHOTS}/assistant-memory-forgot.png` })
  await page.goto(BASE + '/me/memories')
  await page.waitForSelector(tid('memo-empty'))
  await desk.reload()
  await desk.waitForSelector(tid('memory-empty'), WAIT)
  step('"忘掉我的信息" in the chat deletes the rest at once, with a line in the conversation, though the staff wrote just now')

  // a returning customer (the staff wrote nothing to them): the next request's card says what they said before
  const back = phoneLocal()
  const backCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
  const bp = await backCtx.newPage()
  watch(bp)
  await bp.goto(BASE + '/chat/makati')
  await bp.waitForURL(u => u.pathname === '/account/login')
  await bp.fill(tid('login-phone'), back)
  await bp.check(tid('login-agree'))
  await bp.click(tid('login-send'))
  await bp.waitForURL(u => u.pathname === '/chat/makati')
  await bp.waitForSelector(tid('chat-pane') + '[data-state=on]')
  await bp.fill(tid('chat-input'), '不要香菜，包间可以带蛋糕吗？stubunsure')
  await bp.click(tid('chat-send'))
  await bp.waitForSelector(`${tid('assist-bar')}[data-state=handed]`, WAIT)
  await desk.goto(BASE + '/merchant/messages')
  await deskTab(desk, 'chat-f-need')
  const backMe = await bp.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
  const brow = desk.locator(`${tid('chat-row')}[data-customer="${backMe}"]`)
  await brow.waitFor(WAIT)
  await brow.click()
  await desk.waitForSelector(`${tid('assist-card')}[data-status=pending]`, WAIT)
  await desk.click(tid('assist-done'))
  await remembered()
  await bp.fill(tid('chat-input'), '还有，可以停车吗？stubunsure')
  await bp.click(tid('chat-send'))
  const saidLine = desk.locator(`${tid('assist-card')}[data-status=pending] ${tid('assist-remembered-item')}[data-kind=diet]`)
  await saidLine.waitFor(WAIT)
  expect((await saidLine.innerText()).includes('不要香菜'), 'the card says what the customer said before')
  await desk.screenshot({ path: `${SHOTS}/assistant-memory-card.png` })
  await desk.click(tid('assist-done'))
  await backCtx.close()
  step('a returning customer\'s next request says on its card what they said before')

  // ---- the store's settings, and a try ----
  await desk.goto(BASE + '/merchant/assistant')
  await desk.waitForSelector(tid('as-enabled'))
  await desk.screenshot({ path: `${SHOTS}/assistant-settings.png`, fullPage: true })
  await desk.click(tid('as-tab-try'))
  await desk.fill(tid('as-try-input'), '你们几点营业？')
  await desk.click(tid('as-try-send'))
  await desk.waitForSelector(`${tid('as-try-line')}[data-from=assistant]`, WAIT)
  await desk.screenshot({ path: `${SHOTS}/assistant-try.png`, fullPage: true })
  step('the store\'s settings page shows the switches, and its "try" tab answers a try')

  // a try as the returning customer brings what the assistant remembers of them
  await desk.waitForSelector(tid('as-try-person'))
  await desk.selectOption(tid('as-try-person'), { index: 1 })
  await desk.fill(tid('as-try-input'), '冰柠檬茶')
  await desk.click(tid('as-try-send'))
  const asThem = desk.locator(`${tid('as-try-line')}[data-from=assistant]`).last()
  await asThem.waitFor(WAIT)
  expect((await asThem.innerText()).includes('不要香菜'), 'tried as the customer, it brings up their taste: ' + await asThem.innerText())
  await desk.screenshot({ path: `${SHOTS}/assistant-try-as.png`, fullPage: true })
  await desk.click(tid('as-tab-settings'))
  expect(await desk.isChecked(tid('as-remember')), 'the store remembers by default')
  step('the "try" tab tries as one of the customers it remembers, with what it remembers of them')

  // ---- the store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5): a new customer asks,
  // sees the cards under the answer, and a product's card opens the product ----
  const shopCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
  const shop = await shopCtx.newPage()
  watch(shop)
  await shop.goto(BASE + '/chat/makati')
  await shop.waitForURL(u => u.pathname === '/account/login')
  await shop.fill(tid('login-phone'), phoneLocal())
  await shop.check(tid('login-agree'))
  await shop.click(tid('login-send'))
  await shop.waitForURL(u => u.pathname === '/chat/makati')
  await shop.waitForSelector(tid('chat-pane') + '[data-state=on]')
  await shop.fill(tid('chat-input'), '你们有什么优惠活动')
  await shop.click(tid('chat-send'))
  // the assistant's cards are card messages (docs/CARD_MESSAGE_DESIGN.md): an offer is a promo card
  await shop.waitForSelector(`.cp-botcards ${tid('card-promo')}`, WAIT)
  expect((await shop.locator(`${tid('chat-msg')}[data-bot]`).last().innerText()).includes('满₱200减₱20'), 'the offers in the pages\' words')
  await shop.fill(tid('chat-input'), '冰柠檬茶')
  await shop.click(tid('chat-send'))
  const itemCard = shop.locator(`.cp-botcards ${tid('card-item')}`).last()
  await itemCard.waitFor(WAIT)
  await shop.screenshot({ path: `${SHOTS}/assistant-customer-cards.png` })
  await itemCard.click()
  await shop.waitForSelector(tid('dish-detail'))
  expect(new URL(shop.url()).pathname.includes('makati'), 'the card leads to the store: ' + shop.url())
  await shopCtx.close()
  step('asked about offers and a product, the customer sees the cards; a product\'s card opens it on the store\'s page')

  // ---- learning (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7): the staff answer as usual and press
  // nothing else, the next customer is answered with it, the desk sees where it came from,
  // a "not right" opens the correction box, and the knowledge tab undoes it ----
  desk.on('dialog', d => d.accept())
  const kbTab = async view => {
    await desk.goto(BASE + '/merchant/assistant?tab=knowledge')
    await desk.waitForSelector(tid('kb-usage'))
    if (view) await desk.click(tid('kb-view-' + view))
  }
  // a run before may have left it learnt: forget it, so the first customer meets nobody who knows
  await kbTab('faqs')
  for (let left = desk.locator(tid('kb-item'), { hasText: '宠物' }); await left.count();) {
    await left.first().locator(tid('kb-delete')).click()
    await desk.waitForTimeout(500)
  }
  const customer = async phone => {
    const c = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
    const p = await c.newPage()
    watch(p)
    await p.goto(BASE + '/chat/makati')
    await p.waitForURL(u => u.pathname === '/account/login')
    await p.fill(tid('login-phone'), phone)
    await p.check(tid('login-agree'))
    await p.click(tid('login-send'))
    await p.waitForURL(u => u.pathname === '/chat/makati')
    await p.waitForSelector(tid('chat-pane') + '[data-state=on]')
    const id = await p.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
    return { c, p, id }
  }
  const learner = phoneLocal()
  const first = await customer(learner)
  await first.p.fill(tid('chat-input'), '你们店里可以带宠物吗')
  await first.p.click(tid('chat-send'))
  await first.p.waitForSelector(`${tid('assist-bar')}[data-state=handed]`, WAIT)
  await desk.goto(BASE + '/merchant/messages')
  await deskTab(desk, 'chat-f-need')
  const lrow = desk.locator(`${tid('chat-row')}[data-customer="${first.id}"]`)
  await lrow.waitFor(WAIT)
  await lrow.click()
  await desk.click(tid('assist-take'))
  await desk.waitForSelector(`${tid('assist-card')}[data-status=handling]`)
  await desk.fill(tid('chat-input'), '可以带宠物，小型猫狗都可以，请牵好绳子')
  await desk.press(tid('chat-input'), 'Enter')
  await first.p.waitForSelector(`${tid('chat-msg')}[data-mine=false]:not([data-bot])`, WAIT)
  await desk.click(tid('assist-done'))
  await desk.waitForSelector(tid('assist-history'))
  await first.c.close()
  // the worker learns once the inquiry is closed: wait for it on the knowledge tab
  const learnt = desk.locator(`${tid('kb-event')}[data-kind=learned]`, { hasText: '牵好绳子' })
  for (let i = 0; !(await learnt.count()); i++) {
    expect(i < 20, 'learnt from the staff\'s answer within a minute')
    await desk.waitForTimeout(3000)
    await kbTab()
  }
  await desk.screenshot({ path: `${SHOTS}/assistant-knowledge.png`, fullPage: true })
  step('the staff answer a question the assistant could not, press nothing else, and the knowledge tab shows what it learnt')

  const asker = phoneLocal()
  const second = await customer(asker)
  await second.p.fill(tid('chat-input'), '请问可以带宠物吗')
  await second.p.click(tid('chat-send'))
  await second.p.waitForSelector(`${tid('chat-msg')}[data-bot]`, WAIT)
  await second.p.waitForFunction(() => [...document.querySelectorAll('[data-testid=chat-msg][data-bot]')].some(m => m.textContent.includes('牵好绳子')), null, WAIT)
  expect(!(await second.p.locator(tid('chat-bot-learnt')).count()), 'the customer is not shown where an answer came from')
  await second.p.screenshot({ path: `${SHOTS}/assistant-customer-learnt.png` })
  await second.c.close()
  await desk.goto(BASE + '/merchant/messages')
  const arow = desk.locator(`${tid('chat-row')}[data-customer="${second.id}"]`)
  await arow.waitFor(WAIT)
  await arow.click()
  const line = desk.locator(tid('chat-bot-learnt')).last()
  await line.waitFor(WAIT)
  expect((await line.innerText()).includes('学到的'), 'the desk sees the answer was learnt: ' + await line.innerText())
  await desk.waitForSelector(`${tid('assist-card')}[data-status=answered]`, WAIT)
  await desk.click(tid('assist-bad'))
  await desk.waitForSelector(tid('assist-note-input'))
  await desk.screenshot({ path: `${SHOTS}/assistant-desk-learnt.png` })
  await desk.click(tid('assist-note-skip'))
  await desk.waitForSelector(tid('assist-note'), { state: 'detached' })
  step('the next customer is answered with it; the desk sees "learnt", and "not right" opens a box for the right answer')

  await admin.goto(BASE + '/admin/assistant')
  await admin.click(tid('aa-tab-kb'))
  await admin.waitForSelector(tid('kb-limits'))
  await admin.locator(tid('kbl-store'), { hasText: '马卡蒂' }).first().waitFor()
  await admin.screenshot({ path: `${SHOTS}/assistant-admin-kb.png`, fullPage: true })
  step('the platform sees the store\'s knowledge on its limits tab')

  await kbTab()
  await learnt.first().locator(tid('kb-undo')).click()
  await desk.waitForSelector(`${tid('kb-event')}[data-kind=undone]`)
  await kbTab('faqs')
  expect(!(await desk.locator(tid('kb-item'), { hasText: '牵好绳子' }).count()), 'undone: the assistant no longer knows it')
  await desk.goto(BASE + '/merchant/assistant?tab=weekly')
  await desk.waitForSelector(tid('weekly-week'))
  await desk.screenshot({ path: `${SHOTS}/assistant-weekly.png`, fullPage: true })
  step('the knowledge tab undoes what was learnt; the weekly tab shows this week so far')

  // ---- the platform: quality, and the token usage page's link back ----
  await admin.click(tid('aa-tab-quality'))
  await admin.waitForSelector(tid('aa-stats'))
  await admin.screenshot({ path: `${SHOTS}/assistant-admin-quality.png` })
  await admin.goto(BASE + '/admin/ai-usage?feature=chat_assistant&range=today')
  // the newest row is the settings page's try, which has no conversation; take one that belongs to a case
  const call = admin.locator(`${tid('ai-call-list')} tbody tr`, { hasText: 'case ' }).first()
  await call.waitFor()
  await call.click()
  await admin.click(tid('ai-ref-link'))
  await admin.waitForURL(u => u.pathname === '/admin/chats')
  // the platform says why it opens somebody's conversation (docs/SECURITY_DESIGN.md SEC-8)
  await admin.click(tid('view-reason-report'))
  await admin.click(tid('view-reason-open'))
  await admin.waitForSelector('.ax-msg.lit')
  await admin.waitForSelector(`${tid('ax-msg')}[data-bot]`)
  step('the platform sees the quality numbers, and a token usage row leads to the customer\'s message in the conversation')
} finally {
  await restore()
}

expect(!errors.length, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('assistant: all passed')

})().catch(e => { console.error(e); process.exit(1) })
