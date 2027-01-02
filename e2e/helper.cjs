// The feature helper in a real browser (docs/HELPER_DESIGN.md §5–§9, first
// batch): the hippo at the corner standing above the customer's bottom tabs
// and above a chat's 发送 (laid out at the bottom, not fixed),
// a search on every key, a card with where it is and why one cannot use it,
// 带我去 and 看看在哪 lighting up the menu, put away for today with 撤销 and
// turned on again in 我的 → 账号疑问; in the back office Ctrl K and the 搜功能
// box, closed for good and turned on again from the row at the bottom of the
// menu (kept on the server), the "?" of a desk instead of the button, and the
// platform's switch taking all of it away. The hippo's tips (§12): quiet while
// typing, the hello first, a tip of the page heard and the next one leading
// there, kept on the server; a holiday's hat and greeting; 找什么？问我 after
// opening and closing menu groups, and 新功能 in the panel; 安静 in the ⋯ menu.
// Asking (§10): the model (the tests' stand-in) picks a card or the ones to
// choose from; 👎 with what was wrong; today's questions when the panel opens
// again; 问人工客服 sends the question to 平台消息 as a card the platform reads;
// switched off, the search alone. The platform's page (§13): today counted,
// the question with 👎 among those not found, made a word of; the tips.
// Learning (docs/HELPER_GROW_DESIGN.md, 第二批): a word learned from the
// support's answer, found first, withdrawn.
// Usage: BASE_URL=http://localhost:8080 node e2e/helper.cjs (needs seed data)
// The other scripts run with the helper off (CI starts the server with
// HELPER_*_ON=false, Makefile); this one turns it on and back off.
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const expect = (ok, msg) => { if (!ok) throw new Error('expected: ' + msg) }
const step = s => console.log('✓ ' + s)
const tid = id => `[data-testid=${id}]`
async function open(viewport, mobile = false) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', isMobile: mobile, hasTouch: mobile, deviceScaleFactor: Number(process.env.SHOTS_SCALE) || 1,
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE }).catch(() => {})
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
async function login(page, user) {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login/.test(u.pathname))
}
const boxOf = async (page, sel) => page.locator(sel).first().boundingBox()
const overlaps = (a, b) => !!a && !!b && a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height
// the staff's tips as the server keeps them, once ok says they are all there:
// the browser tells the server how a tip ended without waiting for it
// (tips.ts report), so a read just after a click can come before it
async function helpMeWhen(page, ok) {
  let mine
  for (let i = 0; i < 25; i++) {
    mine = await (await page.request.fetch(BASE + '/api/v1/help/me', { headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' } })).json()
    if (ok(mine)) break
    await page.waitForTimeout(200)
  }
  return mine
}

// ---- the platform turns it on for every side ----
const admin = await open({ width: 1280, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const HA = { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }
const api = async (method, path, data) => {
  const res = await admin.request.fetch(BASE + '/api/v1' + path, { method, headers: HA, data })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`)
  return res.json()
}
const KEYS = ['HELPER_CUSTOMER_ON', 'HELPER_MERCHANT_ON', 'HELPER_WORK_ON', 'HELPER_ADMIN_ON', 'HELPER_LOOK', 'HELPER_TIPS_ON', 'HELPER_TIP_LIMITS', 'HELPER_MODEL', 'HELPER_MODEL_ON', 'HELPER_LIMITS']
const before = (await api('GET', '/admin/settings')).items.filter(i => KEYS.includes(i.key))
const restore = Object.fromEntries(KEYS.map(k => { const i = before.find(x => x.key === k); return [k, i?.source === 'admin' ? i.value : ''] }))
await api('PUT', '/admin/settings', { values: { HELPER_CUSTOMER_ON: 'true', HELPER_MERCHANT_ON: 'true', HELPER_WORK_ON: 'true', HELPER_LOOK: 'pet', HELPER_TIPS_ON: 'false', HELPER_TIP_LIMITS: '' } })

let addedWord = '', ownText = ''
try {
  // ---- a visitor on a phone ----
  const cust = await open({ width: 390, height: 844 }, true)
  await cust.goto(BASE + '/')
  await cust.waitForTimeout(1200)
  if (await cust.locator(tid('mall-location')).count()) await cust.locator(`${tid('mall-location')} .mloc-head button`).last().click()
  await cust.waitForSelector(tid('helper-fab'))
  const fab = await boxOf(cust, tid('helper-fab')), tabs = await boxOf(cust, 'nav.ctabs')
  expect(fab && tabs && fab.y + fab.height <= tabs.y, `the button stands above the bottom tabs: ${JSON.stringify(fab)} ${JSON.stringify(tabs)}`)
  expect(await cust.locator(`${tid('helper-fab')} svg.hippo`).count() === 1, 'the hippo by default')
  await shot(cust, 'fh1-mall')
  step('a visitor sees the hippo above the bottom tabs')

  await cust.click(tid('helper-fab'))
  await cust.waitForSelector(tid('helper-panel'))
  await cust.fill(tid('helper-q'), '收不到验证码')
  await cust.locator(tid('helper-hit')).first().click()
  const card = await cust.locator(tid('helper-card')).innerText()
  expect(card.includes('60 秒'), 'a question is answered: ' + card)
  await cust.click(tid('helper-back'))
  await cust.fill(tid('helper-q'), '收货地址')
  await cust.locator(`${tid('helper-hit')}[data-id="c.p.addresses"]`).click()
  expect((await cust.locator(tid('helper-why')).innerText()).includes('登录'), 'the address book wants signing in')
  expect(await cust.locator(tid('helper-login')).count() === 1 && await cust.locator(tid('helper-go')).count() === 0, 'sign in, not 带我去')
  await shot(cust, 'fh2-card')
  await cust.click(tid('helper-back'))
  await cust.fill(tid('helper-q'), 'nonsense qqqzzz')
  await cust.waitForSelector(tid('helper-none'))
  await cust.fill(tid('helper-q'), '广场')
  await cust.locator(`${tid('helper-hit')}[data-id="c.p.plaza"]`).click()
  await cust.click(tid('helper-go'))
  await cust.waitForURL(u => u.pathname === '/plaza')
  // a visitor whose city is not known is asked for it first, over the whole
  // page and the hippo (docs/PLAZA_RADIUS_DESIGN.md §14.4): closed, it is there again
  await cust.waitForSelector('[data-testid=plaza][data-city], [data-testid=plaza-cities]')
  if (await cust.locator(tid('plaza-cities')).count()) await cust.click(tid('cities-close'))
  await cust.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  step('it answers on every key, says why, and 带我去 goes to the page')

  // the customer's how-tos (first batch, second half): the steps in the page's
  // language, the button named as the page names it ({@键} in the note), and
  // a how-to of the checkout (a route, no page to take one to) shows its steps
  // without 带我去
  await cust.waitForSelector(tid('helper-fab'))
  await cust.click(tid('helper-fab'))
  await cust.fill(tid('helper-q'), '订单下错了想取消')
  await cust.locator(`${tid('helper-hit')}[data-id="c.h.order_cancel"]`).click()
  const how = await cust.locator(tid('helper-card')).innerText()
  expect(how.includes('点开那张订单') && how.includes('取消订单') && how.includes('「联系商家」'), 'the cancel how-to: ' + how)
  await cust.click(tid('helper-back'))
  await cust.fill(tid('helper-q'), '优惠券怎么用不了')
  await cust.locator(`${tid('helper-hit')}[data-id="c.h.use_coupon"]`).click()
  const co = await cust.locator(tid('helper-card')).innerText()
  expect(co.includes('勾上要用的券') && await cust.locator(tid('helper-go')).count() === 0, 'the checkout how-to has its steps and no 带我去: ' + co)
  await shot(cust, 'fh2b-howto')
  await cust.click(tid('helper-x'))
  step('a customer how-to: its steps, the button by its name, and none of 带我去 for the checkout')

  // put away for today, 撤销, again for today; 我的 → 账号疑问 turns it on
  await cust.goto(BASE + '/me/help')
  await cust.waitForSelector(tid('helper-fab'))
  await cust.click(tid('helper-fab'))
  await cust.click(tid('helper-menu'))
  await cust.click(tid('helper-off'))
  await cust.click(tid('helper-today'))
  await cust.waitForSelector(tid('helper-toast'))
  expect(await cust.locator(tid('helper-fab')).count() === 0, 'put away for today')
  await cust.click(tid('helper-undo'))
  await cust.waitForSelector(tid('helper-fab'))
  await cust.click(tid('helper-fab'))
  await cust.click(tid('helper-menu'))
  await cust.click(tid('helper-off'))
  await cust.click(tid('helper-close'))
  await cust.reload()
  await cust.waitForSelector(tid('me-helper'))
  expect(await cust.locator(tid('helper-fab')).count() === 0, 'off stays off')
  await cust.click(`${tid('helper-switch')} input`)
  await cust.waitForSelector(tid('helper-fab'))
  step('put away for today with 撤销, closed, and turned on again in 我的 → 账号疑问')

  // a chat's input bar is laid out at the bottom, not fixed: the hippo stands
  // above 发送 rather than on it, also once it slips half behind the edge
  await cust.goto(BASE + '/chat/salon')
  await cust.waitForURL(u => u.pathname === '/account/login')
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/chat/salon')
  await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
  await cust.fill(tid('chat-input'), '明天下午有空吗？')
  await cust.evaluate(() => document.activeElement.blur())
  await cust.waitForSelector(tid('helper-fab'))
  const clear = async () => {
    const f = await boxOf(cust, tid('helper-fab')), b = await boxOf(cust, tid('chat-send'))
    const on = await cust.evaluate(sel => { const e = document.querySelector(sel), r = e.getBoundingClientRect(); return e.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)) }, tid('chat-send'))
    return { ok: f && b && f.y + f.height <= b.y && on, f, b }
  }
  await cust.waitForTimeout(1200)
  let c = await clear()
  expect(c.ok, `the hippo stands above 发送: ${JSON.stringify(c.f)} ${JSON.stringify(c.b)}`)
  await cust.waitForTimeout(4500)
  c = await clear()
  expect(c.ok, `and half behind the edge too: ${JSON.stringify(c.f)} ${JSON.stringify(c.b)}`)
  await shot(cust, 'fh2-chat')
  step('in a chat the hippo stands above 发送, not on it')

  // ---- the owner on a computer ----
  const owner = await open({ width: 1366, height: 860 })
  await login(owner, 'owner1')
  await owner.goto(BASE + '/merchant/orders')
  await owner.waitForSelector(tid('helper-fab'))
  await owner.waitForSelector(tid('helper-search-box'))
  await owner.keyboard.press('Control+k')
  await owner.waitForSelector(tid('helper-panel'))
  await owner.keyboard.type('烹饪进度')
  await owner.keyboard.press('Enter')
  await owner.waitForSelector(`${tid('helper-card')}[data-id="m.p.progress"]`)
  await owner.click(tid('helper-show'))
  await owner.waitForSelector('.hs-ring')
  await owner.waitForTimeout(300)
  expect(overlaps(await boxOf(owner, '.hs-ring'), await boxOf(owner, 'nav.staffbar a[href="/merchant/progress"]')), 'the ring is on the menu item')
  await shot(owner, 'fh3-where')
  await owner.click(tid('helper-walk-end'))
  await owner.click(tid('helper-search-box'))
  await owner.fill(tid('helper-q'), '营业时间')
  await owner.locator(`${tid('helper-hit')}[data-id="m.f.hours"]`).click()
  await owner.click(tid('helper-go'))
  await owner.waitForURL(u => u.pathname === '/merchant/settings')
  step('the owner: Ctrl K, 看看在哪 lights up the menu, 带我去 goes to the settings')

  // a desk has the "?" and no floating button
  await owner.goto(BASE + '/merchant/order/dine')
  await owner.waitForSelector(`${tid('helper-desk')} >> visible=true`)
  expect(await owner.locator(tid('helper-fab')).count() === 0, 'no floating button on a desk')
  await owner.click(`${tid('helper-desk')} >> visible=true`)
  await owner.waitForSelector(tid('helper-panel'))
  await owner.keyboard.press('Escape')
  step('堂食下单 has the "?" in its top bar instead')

  // closed for good: kept on the server, Ctrl K still opens it, the row turns it on
  await owner.goto(BASE + '/merchant/orders')
  await owner.waitForSelector(tid('helper-fab'))
  await owner.hover(tid('helper-fab'))
  await owner.click(tid('helper-fab-x'))
  // the row is there at once, the setting on its way: a page read again before
  // it got there still had the button
  const shut = owner.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.endsWith('/help/me'))
  await owner.click(tid('helper-close'))
  await owner.waitForSelector(tid('helper-off-row'))
  expect((await shut).ok(), 'closed, kept on the server')
  await owner.reload()
  await owner.waitForSelector(tid('helper-off-row'))
  expect(await owner.locator(tid('helper-fab')).count() === 0, 'off after reloading')
  await owner.keyboard.press('Control+k')
  await owner.waitForSelector(tid('helper-panel'))
  await owner.keyboard.press('Escape')
  // the button is back at once, the setting is on its way: the next page reads
  // what the server has, so it is waited for before going there
  const on = owner.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.endsWith('/help/me'))
  await owner.click(tid('helper-reopen'))
  await owner.waitForSelector(tid('helper-fab'))
  expect((await on).ok(), 'turned on, kept on the server')
  step('closed for good stays closed, Ctrl K still opens it, the row at the bottom turns it on')

  // ---- asking the model (§10), the tests' stand-in answering ----
  await api('PUT', '/admin/settings', { values: { HELPER_MODEL: 'stub', HELPER_MODEL_ON: '', HELPER_LIMITS: '' } })
  await owner.goto(BASE + '/merchant/menu')
  await owner.waitForSelector(tid('helper-fab'))
  await owner.click(tid('helper-search-box'))
  await owner.waitForSelector(tid('helper-panel'))
  await owner.fill(tid('helper-q'), '为什么顾客看不到我的店？')
  await owner.keyboard.press('Enter')
  await owner.waitForSelector(`${tid('helper-answer')}[data-via="model"][data-kind="answer"]`)
  const said = await owner.locator('.fh-ans-say').innerText()
  expect(/^可以用「.+」。$/.test(said), `the sentence names its card as the catalog does: ${said}`)
  await owner.click(tid('helper-up'))
  await owner.waitForSelector(`${tid('helper-up')}[aria-pressed="true"]`)
  await shot(owner, 'fh7-answer')
  const picked = await owner.locator(tid("helper-ans-hit")).first().getAttribute("data-id")
  await owner.locator(tid('helper-ans-hit')).first().click()
  await owner.waitForSelector(`${tid("helper-card")}[data-id="${picked}"]`)
  step('a question the search is not sure of: the model picks a card, its sentence names it, 👍 kept')
  await owner.click(tid('helper-back'))
  await owner.fill(tid('helper-q'), '怎么退钱给顾客')
  await owner.click(tid('helper-ask'))
  await owner.waitForSelector(`${tid('helper-answer')}[data-kind="choose"]`)
  expect(await owner.locator(tid('helper-ans-hit')).count() >= 2, 'two or more to choose from')
  await shot(owner, 'fh7-choose')
  step('too broad a question: 你想做哪个？ with the ones to choose from (ZS13)')
  // 👎 asks what was wrong at a tap (docs/HELPER_GROW_DESIGN.md ZS54), 别的 in
  // words (ZS18); closed and opened again, today's questions (§7.7)
  await owner.click(tid('helper-down'))
  await owner.waitForSelector(tid('helper-wrongs'))
  expect(await owner.locator(tid('helper-wrongs') + ' button').count() === 4, 'four reasons: 不是这个, 按钮不在那, 看了还是不会, 别的')
  await owner.click(tid('helper-wrong-other'))
  await owner.fill(tid('helper-note-text'), '我要的是只退一部分')
  await owner.click(tid('helper-note-send'))
  await owner.waitForSelector(tid('helper-noted'))
  step('👎 asks what was wrong at a tap, 别的 takes the words (ZS54, ZS18)')
  await owner.keyboard.press('Escape')
  await owner.click(tid('helper-search-box'))
  await owner.waitForSelector(tid('helper-today'))
  const lastQ = await owner.locator(tid('helper-today-q')).first().innerText()
  expect(lastQ.includes('怎么退钱给顾客') && await owner.locator(tid('helper-today-q')).count() >= 2, `today's questions, the last on top: ${lastQ}`)
  await owner.locator(tid('helper-today-q')).first().click()
  await owner.waitForSelector(`${tid('helper-answer')}[data-kind="choose"]`)
  await owner.waitForSelector(`${tid('helper-down')}[aria-pressed="true"]`)
  step('closed and opened again: today’s questions, each opens its answer again without asking (§7.7)')
  // 带我去 on the second of them tells which one it was (review 1184f67
  // B57c-19): closed before the walk ends, the first would get the credit
  const nth2 = await owner.locator(tid('helper-ans-hit')).nth(1).getAttribute('data-id')
  await owner.locator(tid('helper-ans-hit')).nth(1).click()
  await owner.waitForSelector(`${tid('helper-card')}[data-id="${nth2}"]`)
  const pressed = owner.waitForRequest(r => /\/help\/asks\/\d+\/result$/.test(new URL(r.url()).pathname) && r.postDataJSON()?.result === 'clicked')
  await owner.click(tid('helper-go'))
  const toldOf = (await pressed).postDataJSON()
  expect(toldOf.entry === nth2, `带我去 on the second answer says so: ${nth2}, told ${JSON.stringify(toldOf)}`)
  await owner.goto(BASE + '/merchant/menu')
  await owner.waitForSelector(tid('helper-fab'))
  await owner.click(tid('helper-search-box'))
  await owner.locator(tid('helper-today-q')).first().click()
  await owner.waitForSelector(`${tid('helper-answer')}[data-kind="choose"]`)
  step('带我去 from one of several answers tells which one it was')
  // 问人工客服 takes the question along (ZS31): 平台消息 shows the helper's card, and so does the platform
  await owner.click(tid('helper-human'))
  await owner.waitForURL(u => u.pathname === '/merchant/support')
  await owner.waitForSelector(`${tid('card-helper')}[data-state="ok"]`)
  const helperCard = await owner.locator(tid('card-helper')).last().innerText()
  expect(helperCard.includes('怎么退钱给顾客') && helperCard.includes('来自功能助手') && helperCard.includes('👎') && helperCard.includes('只退一部分'), `the card says what was asked: ${helperCard}`)
  await shot(owner, 'fh8-support')
  const sup = (await api('GET', '/admin/support')).list.chats.find(c => c.kind === 'store' && c.last_kind === 'card:helper')
  expect(!!sup, 'the platform has the conversation, the helper’s card last')
  await admin.goto(BASE + '/admin/support?party=' + sup.party)
  await admin.waitForSelector(`${tid('card-helper')}[data-state="ok"]`)
  expect((await admin.locator(tid('card-helper')).last().innerText()).includes('怎么退钱给顾客'), 'the platform reads the question')
  // 答案是… (docs/HELPER_GROW_DESIGN.md ZS55): the platform's own lines and its answer
  const hcard = admin.locator(tid('card-helper')).last()
  await hcard.locator(tid('card-helper-wrong')).waitFor()
  expect((await hcard.locator(tid('card-helper-wrong')).innerText()).includes('别的'), 'the platform sees why 👎')
  await hcard.locator(tid('card-helper-answer')).click()
  await hcard.locator(tid('card-helper-find')).fill('退款')
  await hcard.locator(tid('card-helper-found')).first().waitFor()
  await hcard.locator(tid('card-helper-found')).first().click()
  await hcard.locator(tid('card-helper-save')).click()
  await hcard.locator(tid('card-helper-mark')).waitFor()
  expect((await hcard.locator(tid('card-helper-mark')).innerText()).startsWith('客服标的答案：'), 'the answer is kept on the card')
  await shot(admin, 'fh8-support-admin')
  await admin.reload()
  await admin.locator(tid('card-helper')).last().locator(tid('card-helper-mark')).waitFor()
  // a link of the system in the reply after the card: 是这条吗？, counted once pressed
  await admin.fill(tid('chat-input'), '在这里：/merchant/menu')
  await admin.keyboard.press('Enter')
  const hint = admin.locator(tid('card-helper')).last().locator(tid('card-helper-hint'))
  await hint.waitFor()
  expect((await hint.innerText()).includes('是这条吗'), 'the link in the reply is offered as an answer')
  await hint.click()
  const marks = () => admin.evaluate(() => ([...document.querySelectorAll('[data-testid=card-helper-mark]')].pop()?.textContent?.match(/「/g) ?? []).length)
  await admin.waitForFunction(() => ([...document.querySelectorAll('[data-testid=card-helper-mark]')].pop()?.textContent?.match(/「/g) ?? []).length === 2)
  // kept, it is not offered again; what the box had and was not kept is not what the card says (review 1184f67 F31-5, F31-6)
  await hint.waitFor({ state: 'detached' })
  await hcard.locator(tid('card-helper-answer')).click()
  await hcard.locator('.hap-chip button').first().click()
  expect(await hcard.locator('.hap-chip').count() === 1 && await marks() === 2, 'one taken out in the box: the card says what is kept')
  await hcard.locator(tid('card-helper-answer')).click()
  await hcard.locator(tid('card-helper-pick')).waitFor({ state: 'detached' })
  await hcard.locator(tid('card-helper-answer')).click()
  expect(await hcard.locator('.hap-chip').count() === 2, 'closed without 保存, the box begins again with what is kept')
  await hcard.locator(tid('card-helper-answer')).click()
  step('问人工客服: 平台消息 opens with the question, where it was asked, what the helper gave and 👎; the platform sees it too, and marks the answer (ZS55)')
  // ---- "刚才问的是这个吗？" (docs/HELPER_GROW_DESIGN.md ZS53): typed, nothing
  // pressed, then found on one's own: the hippo asks once ----
  const yesBefore = (await api('GET', '/admin/helper/grow?side=merchant')).weeks.at(-1).taught_yes
  await owner.goto(BASE + '/merchant/menu')
  await owner.waitForSelector(tid('helper-fab'))
  await owner.click(tid('helper-search-box'))
  await owner.waitForSelector(tid('helper-panel'))
  await owner.fill(tid('helper-q'), '商品分组要怎么多加一个')
  await owner.keyboard.press('Escape')
  await owner.waitForSelector(tid('helper-panel'), { state: 'detached' })
  // in a tab nobody looks at it does not ask (review 1184f67 F31-2)
  await owner.evaluate(() => { Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true }) })
  await owner.click('[data-help~="cat-new"]')
  await owner.waitForTimeout(2500)
  expect(await owner.locator(tid('helper-teach-text')).count() === 0, 'not asked in a tab nobody looks at')
  await owner.evaluate(() => { delete document.visibilityState })
  await owner.waitForSelector(tid('helper-teach-text'), { timeout: 5000 })
  const teach = await owner.locator(tid('helper-teach-text')).innerText()
  expect(teach.includes('商品分组要怎么多加一个') && teach.includes('是这个'), `the hippo asks: ${teach}`)
  await shot(owner, 'fh8-teach')
  await owner.click(tid('helper-teach-yes'))
  await owner.waitForFunction(() => document.querySelector('[data-testid="helper-teach-text"]')?.textContent?.includes('记住了'))
  let yesAfter = yesBefore
  for (let i = 0; i < 20 && yesAfter === yesBefore; i++) { await owner.waitForTimeout(250); yesAfter = (await api('GET', '/admin/helper/grow?side=merchant')).weeks.at(-1).taught_yes }
  expect(yesAfter === yesBefore + 1, `是 is counted on 成长: ${yesBefore} → ${yesAfter}`)
  await owner.waitForSelector(tid('helper-teach-text'), { state: 'detached' })
  // on a till: what the one before typed is not asked of the next one signed in
  // there, the page never loaded again between them (review 1184f67 F31-1)
  const till = await open({ width: 1280, height: 900 })
  await till.clock.install()
  await login(till, 'cashier1')
  await till.click(tid('helper-search-box'))
  await till.fill(tid('helper-q'), '商品分组要怎么多加一个')
  await till.keyboard.press('Escape')
  await till.waitForSelector(tid('helper-panel'), { state: 'detached' })
  await till.evaluate(() => { window.__same = true })
  await till.getByRole('button', { name: '退出', exact: true }).click()
  await till.waitForURL(u => u.pathname === '/login')
  await till.fill('input[autocomplete=username]', 'owner3')
  await till.fill('input[type=password]', 'demo1234')
  await till.click('button.primary')
  await till.waitForURL(u => !/\/login/.test(u.pathname))
  await till.click('a[href="/merchant/menu"]')
  await till.waitForSelector('[data-help~="cat-new"]')
  await till.clock.runFor(25_000) // stays on the page longer than it takes to ask
  await till.waitForTimeout(300)
  expect(await till.evaluate(() => window.__same === true), 'the page was not loaded again')
  expect(await till.locator(tid('helper-teach-text')).count() === 0, 'the next person is not asked about the words of the one before')
  await till.context().close()
  step('刚才问的是这个吗？: typed with nothing pressed, 新增分类 pressed on one’s own, the hippo asks, 是 is kept (ZS51, ZS53)')
  // ---- learning (docs/HELPER_GROW_DESIGN.md ZS57, ZS72, 第二批): the support's
  // 答案是… above is enough to learn "退钱给顾客" from; 立刻学一次 learns it (the
  // tests' stand-in model says yes), the next person's search finds it first,
  // 成长 shows where it came from, and withdrawn it is gone. A run again on the
  // same database wants DELETE FROM helper_learned first (withdrawn, it is not
  // learned again for 90 days) ----
  await admin.goto(BASE + '/admin/helper')
  await admin.click(tid('fh-tab-grow'))
  await admin.waitForSelector(tid('fh-learn-run'))
  // the one in use: the support's first answer; the link pressed after it
  // leads to another entry, held as the phrase leads to the first already.
  // The worker's night may have held it before the stand-in model was set.
  const learned = () => api('GET', '/admin/helper/learned?side=merchant&kind=word').then(r => r.items.find(x => x.phrase === '退钱给顾客' && ['watch', 'withdrawn'].includes(x.status)))
  // the worker's night may be learning just now (409): asked again
  for (let i = 0; i < 20 && !(await learned()); i++) {
    await admin.click(tid('fh-learn-run'))
    await admin.waitForSelector(`${tid('fh-learn-note')}, .fh-learned .banner.bad`)
    if (!(await learned())) await admin.waitForTimeout(1000)
  }
  const got = await learned()
  expect(got?.status === 'watch' && got.entries.length === 1, `learned from the support's answer: ${JSON.stringify(got)}`)
  const lrow = admin.locator(tid('fh-learned-row'), { hasText: '退钱给顾客' }).filter({ hasText: got.entries[0].title }).filter({ hasText: '观察中' })
  await lrow.waitFor()
  expect((await lrow.locator(tid('fh-learned-status')).innerText()).startsWith('观察中'), 'watched once in use')
  await lrow.click()
  await admin.waitForSelector(tid('fh-learned-of'))
  const of = await admin.locator(tid('fh-learned-of')).innerText()
  expect(of.includes('有客服标的答案') && of.includes('模型说是') && of.includes('怎么退钱给顾客'), `where it came from: ${of}`)
  await shot(admin, 'fh12-learned')
  // the next person's search: a new browser, the catalog with the word
  const next = await open({ width: 1366, height: 860 })
  await login(next, 'owner1')
  await next.goto(BASE + '/merchant/menu')
  await next.waitForSelector(tid('helper-fab'))
  await next.click(tid('helper-search-box'))
  await next.waitForSelector(tid('helper-panel'))
  await next.fill(tid('helper-q'), '退钱给顾客')
  await next.waitForSelector(`${tid('helper-hit')}[data-id="${got.entries[0].id}"]`)
  expect(await next.locator(tid('helper-hit')).first().getAttribute('data-id') === got.entries[0].id, 'the next search finds what was learned first')
  await next.context().close()
  // 同义词和答案 lists it, marked 自动
  expect((await api('GET', '/admin/helper/added?side=merchant')).words.some(w => w.word === '退钱给顾客' && w.src === 'auto'), 'the word is with the platform’s, auto')
  // withdrawn by the platform: gone, not learned again for 90 days
  admin.once('dialog', d => d.accept())
  await admin.click(tid('fh-learned-withdraw'))
  await admin.waitForFunction(() => document.querySelector('[data-testid=fh-learned-of] .banner')?.textContent?.includes('已撤回'))
  const gone = await learned()
  expect(gone.status === 'withdrawn' && gone.why === 'admin' && Date.parse(gone.cool_until) > Date.now() + 80 * 86400000, `withdrawn for 90 days: ${JSON.stringify(gone)}`)
  expect(!(await api('GET', '/admin/helper/added?side=merchant')).words.some(w => w.word === '退钱给顾客'), 'its word is gone')
  // the phrase another entry has by now is not put back, and the page says so
  // (review 1184f67 B57c-26)
  const other = got.entries[0].id === 'm.h.fees' ? 'm.h.pause' : 'm.h.fees'
  const given = await api('POST', '/admin/helper/words', { side: 'merchant', entry: other, lang: 'zh', word: '退钱给顾客' })
  await admin.click(tid('fh-learned-restore'))
  await admin.waitForSelector('.fh-learned > .banner.bad')
  const taken = await admin.locator('.fh-learned > .banner.bad').innerText()
  expect(taken.includes('别的') && !/[a-z_]{4,}/i.test(taken), `not put back, said why: ${taken}`)
  const still = await learned()
  expect(still.status === 'withdrawn' && still.cool_until === gone.cool_until, `and its 90 days stay: ${JSON.stringify(still)}`)
  await api('DELETE', '/admin/helper/words/' + given.id)
  step('learning: the support’s answer learned by 立刻学一次, watched, found first by the next search, where it came from on 成长, withdrawn for 90 days (ZS57, ZS72)')
  // ---- the platform's page (§13, 第四批上): what was asked, what was not found, made a word of ----
  await admin.goto(BASE + '/admin/helper')
  await admin.waitForSelector(tid('fh-period-1'))
  expect(/提问\s*\d+/.test(await admin.locator(tid('fh-period-1')).innerText()), 'today counted')
  await admin.waitForSelector(tid('fh-by_side'))
  await shot(admin, 'fh9-overview')
  // 成长 (docs/HELPER_GROW_DESIGN.md §12): when it learns and what the last
  // learning did; 12 weeks
  await admin.click(tid('fh-tab-grow'))
  await admin.waitForSelector(tid('fh-grow-learning'))
  const banner = await admin.locator(tid('fh-grow-learning')).innerText()
  expect(banner.includes('03:00 按这些记录学一次') && banner.includes('学会'), `the tab says when it learns: ${banner}`)
  expect(await admin.locator(tid('fh-grow-week')).count() === 12, '12 weeks')
  await shot(admin, 'fh9-grow')
  // 第三批上: the answers in the kinds, and 想要的功能 (docs/HELPER_GROW_DESIGN.md ZS59, ZS63)
  expect(await admin.locator(`${tid('fh-learn-kind')} option[value="card"]`).count() === 1, 'answers among the kinds learned')
  await admin.waitForSelector(tid('fh-wishes'))
  expect((await admin.locator(tid('fh-wishes')).innerText()).includes('已经帮你记下了'), 'the wishes say the hippo notes them')
  // 第三批下: the tips it writes among the kinds (ZS61); 每周一体检 at once
  // (ZS78), with the model off so that no evaluation of its own runs beside
  // the one run by hand below: the first is only counted; the list for the
  // people who write the code (ZS64), as one text to copy
  expect(await admin.locator(`${tid('fh-learn-kind')} option[value="tip"]`).count() === 1, 'tips among the kinds learned')
  // (the worker may have checked this week already, as the server came up)
  await api('PUT', '/admin/settings', { values: { HELPER_MODEL_ON: 'false' } })
  // one that fails says so; the next that does not takes it away (review
  // 1184f67 F31-9), and the cards beside are read again (F31-10)
  await admin.route('**/admin/helper/learn/weekly', r => r.fulfill({ status: 409, contentType: 'application/json', body: '{"error":{"code":"HELPER_LEARNING","message":"the helper is learning already"}}' }), { times: 1 })
  await admin.click(tid('fh-weekly-run'))
  await admin.waitForSelector(`${tid('fh-weekly')} .banner.bad`)
  const wishesAgain = admin.waitForResponse(r => r.url().includes('/admin/helper/wishes'))
  const [ran] = await Promise.all([
    admin.waitForResponse(r => r.url().endsWith('/admin/helper/learn/weekly') && r.request().method() === 'POST'),
    admin.click(tid('fh-weekly-run')),
  ])
  const week = await ran.json()
  expect(ran.ok() && week.check.search.n >= 330 && week.check.search.top3 > 0, `the check at once: ${ran.status()} ${JSON.stringify(week.check?.search)}`)
  await api('PUT', '/admin/settings', { values: { HELPER_MODEL_ON: '' } })
  await wishesAgain
  await admin.waitForSelector(`${tid('fh-weekly')} .banner.bad`, { state: 'detached' })
  await admin.waitForSelector(`${tid('fh-weekly-run')}:not([disabled])`)
  await admin.waitForFunction(n => document.querySelector('[data-testid=fh-weekly]')?.textContent?.includes(n + ' 句测试句'), week.check.search.n)
  const verdict = await admin.locator(tid('fh-weekly-verdict')).innerText()
  expect(verdict.includes('第一次体检') || verdict.includes('没有变差'), `the check: ${verdict}`)
  expect(/\d+\.\d%/.test(await admin.locator(tid('fh-weekly-top3')).innerText()), 'the search in the first three, in points')
  // the model off: no evaluation of its own, or the one the worker ran stands
  const why = admin.locator(tid('fh-weekly-model-why'))
  expect(await why.count() ? (await why.innerText()).includes('模型评测没跑') : await admin.locator(tid('fh-weekly-model_right')).count() === 1, 'the model: run, or why not')
  await admin.waitForSelector(tid('fh-grow-r-check'))
  await admin.waitForSelector(`${tid('fh-fixes')} ${tid('fh-fix')}, ${tid('fh-fixes-empty')}`)
  if (await admin.locator(tid('fh-fix')).count()) {
    await admin.click(tid('fh-fixes-copy'))
    await admin.waitForSelector(tid('fh-fixes-text'))
    expect((await admin.locator(tid('fh-fixes-text')).inputValue()).startsWith('# 功能助手给开发的改进单'), 'the list as one text')
    // a page with no clipboard (http on the local network) says it did not copy (review 1184f67 F31-19)
    await admin.evaluate(() => { Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true }) })
    await admin.click(tid('fh-fixes-copy'))
    await admin.waitForFunction(() => document.querySelector('[data-testid=fh-fixes-note]')?.textContent?.includes('不让复制'))
  }
  // two lines pressed at once: the one pressed last is opened, whichever
  // answer comes first (review 1184f67 F31-7)
  const lrows = admin.locator(tid('fh-learned-row'))
  if (await lrows.count() >= 2) {
    let first = true
    await admin.route(/\/admin\/helper\/learned\/\d+$/, async r => { if (first) { first = false; await new Promise(ok => setTimeout(ok, 900)) } await r.continue() })
    await lrows.nth(0).click()
    await lrows.nth(1).click()
    await admin.waitForTimeout(1600)
    await admin.unroute(/\/admin\/helper\/learned\/\d+$/)
    expect(/\bsel\b/.test(await lrows.nth(1).getAttribute('class')) && !/\bsel\b/.test(await lrows.nth(0).getAttribute('class')), 'the one pressed last is open')
  }
  await shot(admin, 'fh9-grow-weekly')
  step('成长: what is kept, week by week, when it learns and what it learned last, and what people want that is not there; the weekly check and the list')
  await admin.click(tid('fh-tab-misses'))
  const miss = admin.locator(tid('fh-miss'), { hasText: '怎么退钱给顾客' }).first()
  await miss.waitFor()
  const missText = await miss.innerText()
  expect(missText.includes('只退一部分') && missText.includes('👎'), `with 👎 and what was wrong: ${missText}`)
  // what the learning made of it (第二批): the word learned above, withdrawn
  expect(/小河马在学：\s*撤回了（平台撤回的）/.test(missText), `the learning's line: ${missText}`)
  await shot(admin, 'fh9-misses')
  await miss.locator(tid('fh-miss-word')).click()
  await admin.waitForSelector(`${tid('fh-word-entry')} option[value="m.h.refund"]`, { state: 'attached' })
  await admin.selectOption(tid('fh-word-entry'), 'm.h.refund')
  const word = '退钱给顾客' + String(Date.now()).slice(-5)
  addedWord = word
  await admin.fill(tid('fh-word-word'), word)
  await admin.click(tid('fh-word-save'))
  await admin.waitForSelector(tid('fh-note'))
  await admin.waitForFunction(() => ![...document.querySelectorAll('[data-testid=fh-miss-text]')].some(e => e.textContent.includes('怎么退钱给顾客')))
  const served = await (await admin.request.get(BASE + '/api/v1/help/catalog?side=merchant', { headers: HA })).json()
  expect(served.entries.find(e => e.id === 'm.h.refund')?.words.zh.includes(word), 'the word is in the catalog')
  step('the platform’s page: today counted; the question with 👎 is not found, with what was wrong; made a word of, it goes and the catalog has it')
  await admin.click(tid('fh-tab-added'))
  const row = admin.locator(`${tid('fh-words')} tr`, { hasText: word })
  await row.waitFor()
  admin.once('dialog', d => d.accept())
  await row.locator('button').click()
  await row.waitFor({ state: 'detached' })
  await admin.click(tid('fh-tab-tips'))
  await admin.waitForSelector(tid('fh-tip'))
  expect(await admin.locator(tid('fh-tip')).count() >= 30, 'every tip listed')
  const firstTip = admin.locator(tid('fh-tip')).first()
  await firstTip.locator(tid('fh-tip-pause')).click()
  await firstTip.locator(tid('fh-tip-resume')).waitFor()
  await shot(admin, 'fh9-tips')
  await firstTip.locator(tid('fh-tip-resume')).click()
  await firstTip.locator(tid('fh-tip-pause')).waitFor()
  // the platform's own tip (§12.9): picked from the side's pages and entries
  ownText = '平台小技巧' + String(Date.now()).slice(-5)
  await admin.click(tid('fh-own-new'))
  await admin.waitForSelector(`${tid('fh-own-page')} option[value="/merchant/menu"]`, { state: 'attached' })
  await admin.selectOption(tid('fh-own-page'), '/merchant/menu')
  await admin.fill(tid('fh-own-text'), ownText + '：拍价目表建商品')
  await admin.fill(tid('fh-own-find'), '价目表')
  await admin.locator(tid('fh-own-found')).first().click()
  await admin.waitForSelector(tid('fh-own-go'))
  await shot(admin, 'fh9-own')
  await admin.click(tid('fh-own-save'))
  const ownRow = admin.locator(tid('fh-tip'), { hasText: ownText })
  await ownRow.waitFor()
  const ownID = await ownRow.getAttribute('data-tip')
  expect(/^t\.m\.pf\.\d+$/.test(ownID), `the platform's tip id: ${ownID}`)
  let pcat = await (await admin.request.get(BASE + '/api/v1/help/catalog?side=merchant', { headers: HA })).json()
  const ownTip = pcat.tips.find(x => x.id === ownID)
  expect(ownTip?.page === '/merchant/menu' && ownTip.go && pcat.texts[ownTip.text]?.zh?.startsWith(ownText), 'served with what it says')
  admin.once('dialog', d => d.accept())
  await ownRow.locator(tid('fh-own-drop')).click()
  await ownRow.waitFor({ state: 'detached' })
  // the calendar: a holiday of the platform's, today, in the Philippines
  await admin.click(tid('fh-hol-open'))
  await admin.waitForSelector(`${tid('fh-hol')}[data-hol="h.eid"]`)
  await admin.click(tid('fh-hol-new'))
  const today = new Date().toISOString().slice(5, 10)
  await admin.fill(tid('fh-hol-days'), today)
  await admin.fill(tid('fh-hol-zh'), ownText + '节日快乐！')
  await admin.fill(tid('fh-hol-countries'), 'ph')
  await admin.click(tid('fh-hol-save'))
  const holRow = admin.locator(tid('fh-hol'), { hasText: ownText })
  await holRow.waitFor()
  await shot(admin, 'fh9-holidays')
  pcat = await (await admin.request.get(BASE + '/api/v1/help/catalog?side=customer', { headers: HA })).json()
  const hol = pcat.holidays.find(h => pcat.texts[h.text]?.zh?.startsWith(ownText))
  expect(hol && hol.countries.join() === 'PH' && hol.days.includes(today), `served in the calendar: ${JSON.stringify(hol)}`)
  admin.once('dialog', d => d.accept())
  await holRow.locator(tid('fh-hol-drop')).click()
  await holRow.waitFor({ state: 'detached' })
  step('the platform writes its own tip (served with what it says, gone again) and a holiday of its own for one country')
  await admin.click(tid('fh-tab-settings'))
  await admin.waitForSelector(`${tid('fh-on-merchant')}:checked`)
  // 先给我看再用 (ZS80) is off unless the platform turns it on; answers are learned
  await admin.waitForSelector(`${tid('fh-learn-review')}:not(:checked)`)
  await admin.waitForSelector(`${tid('fh-learn-kind-card')}:checked`)
  await admin.waitForSelector(`${tid('fh-learn-kind-tip')}:checked`)
  step('the word taken away again; every tip with its numbers, paused and let go; the switches as they are')
  await owner.click(tid('helper-search-box'))
  await owner.waitForSelector(tid('helper-panel'))
  await api('PUT', '/admin/settings', { values: { HELPER_MODEL_ON: 'false' } })
  await owner.fill(tid('helper-q'), '能不能把店里的东西都改掉？')
  await owner.keyboard.press('Enter')
  await owner.waitForSelector(`${tid('helper-local')}[data-why="off"]`)
  await owner.fill(tid('helper-q'), '烹饪进度')
  await owner.keyboard.press('Enter')
  await owner.waitForSelector(`${tid('helper-card')}[data-id="m.p.progress"]`)
  await owner.keyboard.press('Escape')
  await api('PUT', '/admin/settings', { values: { HELPER_MODEL_ON: '', HELPER_MODEL: '' } })
  step('the model switched off: the search alone says so; a name the search is sure of opens its card')

  // ---- an order taker on a phone: what their role cannot open ----
  const cashier = await open({ width: 390, height: 844 }, true)
  await login(cashier, 'cashier1')
  await cashier.goto(BASE + '/merchant/orders')
  await cashier.waitForSelector(tid('helper-fab'))
  await cashier.click(tid('helper-fab'))
  await cashier.fill(tid('helper-q'), '角色权限')
  const hit = cashier.locator(`${tid('helper-hit')}[data-id="m.p.roles"]`)
  expect(await hit.evaluate(e => e.classList.contains('off')), 'greyed')
  await hit.click()
  expect((await cashier.locator(tid('helper-why')).innerText()).includes('只有店主'), 'only the owner')
  expect(await cashier.locator(tid('helper-go')).count() === 0, 'no 带我去 to a page they cannot open')
  await shot(cashier, 'fh4-cashier')
  step('an order taker hears that only the owner opens 角色权限, with no link')

  // ---- the hippo speaks when the owner stops (§12), with the platform's stop made short ----
  await api('PUT', '/admin/settings', { values: { HELPER_TIPS_ON: 'true', HELPER_TIP_LIMITS: 'idle:4,4,4 gap:0,0,0 day:20,20,20' } })
  const pet = await open({ width: 1366, height: 860 })
  await login(pet, 'owner1')
  // as one who never heard the hippo (a run before this one on the same data heard it)
  const staffHdr = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }
  await pet.request.fetch(BASE + '/api/v1/help/me', { method: 'PUT', headers: staffHdr, data: { intro_done: false, tips: 'some', clear_quiet: true } })
  await pet.goto(BASE + '/merchant/menu')
  await pet.waitForSelector(tid('helper-fab'))
  await pet.focus(tid('menu-search'))
  await pet.waitForTimeout(11000)
  expect(await pet.locator(tid('helper-bubble')).count() === 0, 'nothing while a box has the cursor (ZS40)')
  await pet.evaluate(() => document.activeElement.blur())
  await pet.keyboard.press('Shift')
  await pet.waitForSelector(`${tid('helper-bubble')}[data-tip=intro]`, { timeout: 15000 })
  expect((await pet.locator(tid('helper-bubble')).innerText()).includes('我是小河马'), 'the hello first (ZS49)')
  await shot(pet, 'fh5-hello')
  await pet.click(tid('helper-hello-ok'))
  await pet.keyboard.press('Shift')
  // on a holiday the day's first stop after the hello is the greeting (its hat on all day)
  await pet.waitForSelector(`${tid('helper-bubble')}:is([data-tip^="t.m."], [data-tip^="h."])`, { timeout: 15000 })
  if ((await pet.getAttribute(tid('helper-bubble'), 'data-tip')).startsWith('h.')) {
    expect(await pet.locator(`${tid('helper-fab')} [data-hat]`).count() === 1, 'the hat on a holiday')
    expect(await pet.locator(tid('helper-bubble-go')).count() === 0, 'a greeting has no link')
    await shot(pet, 'fh6-holiday')
    await pet.click(tid('helper-bubble-ok'))
    await pet.keyboard.press('Shift')
    await pet.waitForSelector(`${tid('helper-bubble')}[data-tip^="t.m."]`, { timeout: 15000 })
    step('a holiday: the hat and the greeting, with no link, not one of the day\'s')
  }
  const first = await pet.getAttribute(tid('helper-bubble'), 'data-tip')
  expect((await pet.locator(tid('helper-bubble-text')).innerText()).length > 8, 'it says something')
  await shot(pet, 'fh5-tip')
  await pet.click(tid('helper-bubble-ok'))
  await pet.keyboard.press('Shift')
  await pet.waitForSelector(`${tid('helper-bubble')}[data-tip^="t.m."]:not([data-tip="${first}"])`, { timeout: 15000 })
  const second = await pet.getAttribute(tid('helper-bubble'), 'data-tip')
  const url = pet.url()
  await pet.click(tid('helper-bubble-go'))
  await pet.waitForFunction(u => location.href !== u || !!document.querySelector('.hs-ring'), url, { timeout: 8000 })
  const keptAll = m => m.intro_done && m.seen[first]?.outcome === 'ok' && m.seen[second]?.outcome === 'clicked' && m.tips_today >= 2
  const mine = await helpMeWhen(pet, keptAll)
  expect(keptAll(mine), `kept on the server: ${JSON.stringify(mine.seen)}`)
  step(`the hello, then a tip of the page (${first}) heard with 知道了, the next (${second}) leads there; kept on the server`)

  // opening and closing menu groups is looking for something (ZS29): 找什么？问我
  await pet.goto(BASE + '/merchant/orders')
  await pet.waitForSelector(tid('helper-fab'))
  for (const g of ['nav-fin', 'nav-dlv', 'nav-fin']) await pet.click(tid(g))
  await pet.waitForSelector(`${tid('helper-bubble')}[data-tip="t.any.stuck"]`, { timeout: 5000 })
  await shot(pet, 'fh6-stuck')
  await pet.click(tid('helper-bubble-go'))
  await pet.waitForSelector(tid('helper-panel'))
  // the panel's 新功能 (ZS30): what is new for the owner (60 days from its day), seen once shown
  const cat = await (await pet.request.fetch(BASE + '/api/v1/help/catalog?side=merchant')).json()
  const isNew = cat.tips.some(x => x.id === 't.m.news.meetups' && x.from <= new Date().toISOString().slice(0, 10) && (Date.now() - Date.parse(x.from)) / 864e5 < 59)
  if (isNew) {
    await pet.waitForSelector(`${tid('helper-news')} [data-tip="t.m.news.meetups"]`)
    await shot(pet, 'fh6-news')
  }
  await pet.keyboard.press('Escape')
  const stuckKept = m => m.seen['t.any.stuck']?.outcome === 'clicked' && (!isNew || m.seen['t.m.news.meetups']?.outcome === 'ok')
  const after = await helpMeWhen(pet, stuckKept)
  expect(stuckKept(after), `stuck and news kept: ${JSON.stringify(after.seen)}`)
  step('three menu groups in a few seconds: 找什么？问我 opens the panel, with 新功能 in it')
  await pet.goto(BASE + '/merchant/menu')
  await pet.waitForSelector(tid('helper-fab'))
  await pet.click(tid('helper-fab'))
  await pet.click(tid('helper-menu'))
  await pet.click(tid('helper-tips-quiet'))
  await pet.keyboard.press('Escape')
  await pet.waitForTimeout(11000)
  expect(await pet.locator(tid('helper-bubble')).count() === 0, '安静: not a word (ZS50)')
  const quiet = await (await pet.request.fetch(BASE + '/api/v1/help/me', { headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' } })).json()
  expect(quiet.tips === 'quiet', `quiet kept: ${quiet.tips}`)
  step('安静 in the ⋯ menu: nothing more, kept on the server')
  await api('PUT', '/admin/settings', { values: { HELPER_TIP_LIMITS: '' } })

  // ---- the platform's own back office (Q4, 第四批下之二) ----
  await api('PUT', '/admin/settings', { values: { HELPER_ADMIN_ON: 'true', HELPER_MODEL: 'stub', HELPER_MODEL_ON: '' } })
  await admin.goto(BASE + '/admin/dashboard')
  await admin.waitForSelector(tid('helper-fab'))
  await admin.click(`nav.adm-side ${tid('helper-search-box')}`)
  await admin.waitForSelector(tid('helper-panel'))
  await admin.fill(tid('helper-q'), '汇率')
  await admin.keyboard.press('Enter')
  await admin.waitForSelector(`${tid('helper-card')}[data-id="a.p.rates"]`)
  await admin.click(tid('helper-show'))
  await admin.waitForSelector('.hs-ring')
  await admin.waitForTimeout(300)
  expect(overlaps(await boxOf(admin, '.hs-ring'), await boxOf(admin, 'nav.adm-side a[href="/admin/rates"]')), 'the ring is on the menu item')
  await shot(admin, 'fh10-admin')
  await admin.click(tid('helper-walk-end'))
  await admin.click(`nav.adm-side ${tid('helper-search-box')}`)
  await admin.fill(tid('helper-q'), '慢查询')
  await admin.locator(`${tid('helper-hit')}[data-id="a.p.slow_queries"]`).click()
  await admin.click(tid('helper-go'))
  await admin.waitForURL(u => u.pathname === '/admin/slow-queries')
  const acat = await api('GET', '/help/catalog?side=admin')
  expect(acat.on === true && acat.tip_limits.on === false && acat.tips.length === 0, `no tips on the platform's side: ${JSON.stringify(acat.tip_limits)}`)
  expect(await admin.locator(tid('helper-bubble')).count() === 0, 'nothing said')
  step('the platform\'s own back office: the hippo, 搜功能 in the dark menu, 看看在哪 on its menu, 带我去 to a page')

  // the model evaluation, run by hand: its numbers, and each question not right
  await admin.goto(BASE + '/admin/helper')
  await admin.click(tid('fh-tab-eval'))
  await admin.waitForSelector(tid('fh-eval-model'))
  await admin.click(tid('fh-eval-run'))
  await admin.waitForSelector(`${tid('fh-eval-row')}[data-status="done"]`, { timeout: 120000 })
  const top3 = await admin.locator(`${tid('fh-eval-row')}[data-status="done"] ${tid('fh-eval-top3')}`).first().innerText()
  expect(/^\d+%$/.test(top3) && parseInt(top3) >= 80, `the server's first three: ${top3}`)
  await admin.locator(`${tid('fh-eval-row')}[data-status="done"] ${tid('fh-eval-open')}`).first().click()
  await admin.waitForSelector(`${tid('fh-eval-detail')} ${tid('fh-eval-q')}`)
  await shot(admin, 'fh11-eval')
  step(`the evaluation: run by hand, the server's first three ${top3}, each question not right`)
  await api('PUT', '/admin/settings', { values: { HELPER_ADMIN_ON: 'false', HELPER_MODEL: '' } })

  // ---- the platform takes it away ----
  await api('PUT', '/admin/settings', { values: { HELPER_MERCHANT_ON: 'false' } })
  const later = await open({ width: 1366, height: 860 })
  await login(later, 'owner1')
  await later.goto(BASE + '/merchant/orders')
  await later.waitForTimeout(3500)
  expect(await later.locator(tid('helper-fab')).count() === 0 && await later.locator(tid('helper-search-box')).count() === 0, 'no button and no 搜功能')
  await later.keyboard.press('Control+k')
  await later.waitForTimeout(300)
  expect(await later.locator(tid('helper-panel')).count() === 0, 'no Ctrl K')
  step('the platform switches it off for the back office: no button, no 搜功能, no Ctrl K')
} finally {
  await api('PUT', '/admin/settings', { values: restore })
  // a word left by a run that stopped half way would answer the next run's questions
  if (addedWord) {
    for (const w of (await api('GET', '/admin/helper/added?side=merchant')).words.filter(x => x.word === addedWord)) await api('DELETE', '/admin/helper/words/' + w.id)
  }
  if (ownText) {
    for (const x of (await api('GET', '/admin/helper/own-tips?side=merchant')).tips.filter(x => x.text.zh?.startsWith(ownText))) await api('DELETE', '/admin/helper/own-tips/' + x.id)
    for (const h of (await api('GET', '/admin/helper/holidays')).holidays.filter(h => h.own && h.text.zh?.startsWith(ownText))) await api('DELETE', '/admin/helper/own-holidays/' + h.n)
  }
}

expect(errors.length === 0, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('helper: all good')
})().catch(e => { console.error(e); process.exit(1) })
