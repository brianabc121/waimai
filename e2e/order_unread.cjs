// 全部订单 says whose customer wrote (docs/ORDER_UNREAD_DESIGN.md) in a real browser: a customer orders twice and writes to the
// store; both rows on the order desk get 未读消息 1 and then 2 by themselves, another customer's has none; the order's window has
// the number beside 联系顾客; 120 reads 99; the tag opens the chat, and once it is read the tags are gone, also on a colleague's
// page left open; marked unread by hand it says so without a number; a phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_unread.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const api = async (page, method, path, body) => {
  const r = await page.evaluate(async ([method, path, body]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e',
      'Idempotency-Key': 'e2e-' + Math.random().toString(36).slice(2) }, body: body ? JSON.stringify(body) : undefined })
    return { ok: r.ok, status: r.status, out: await r.json().catch(() => null) }
  }, [method, path, body])
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.out)}`)
  return r.out
}
async function staff(user, viewport) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return page
}
async function customer() {
  const page = await open({ width: 390, height: 844 })
  await page.goto(BASE + '/chat/makati')
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname === '/chat/makati')
  await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
  const store = await api(page, 'GET', '/stores/makati')
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  return { page,
    order: async name => {
      const q = await api(page, 'POST', '/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
      return (await api(page, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: name })).public_no
    },
    say: async text => {
      await page.fill(tid('chat-input'), text)
      await page.click(tid('chat-send'))
      await page.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]:has-text("${text}")`)
    } }
}

const ann = await customer(), bob = await customer()
const nos = [await ann.order('未读小美'), await ann.order('未读小美')], bobs = await bob.order('没写的')
const desk = await staff('owner1', { width: 1707, height: 900 })
const bid = (await api(desk, 'GET', '/auth/me')).roles.find(r => r.slug === 'makati').branch_id
// the page has asked about its orders' customers
const asked = page => page.waitForResponse(r => r.url().includes('/chats/of-orders'))
let told = asked(desk)
await desk.goto(BASE + '/merchant/orders')
const row = (page, no) => page.locator(`${tid('orders-table')} tr.ord`, { has: page.locator(`.order-id > b:text-matches("${no}$")`) })
const tag = (page, no) => row(page, no).locator(tid('ord-msgs'))
await row(desk, bobs).waitFor()
await told
expect(await tag(desk, nos[0]).count() === 0, 'a tag before anybody wrote')
const colleague = await staff('cashier1', { width: 1280, height: 800 })
await colleague.goto(BASE + '/merchant/orders')
await row(colleague, nos[0]).waitFor()

await ann.say('可以少放辣吗')
for (const p of [desk, colleague]) for (const no of nos) await tag(p, no).filter({ hasText: /^\s*未读消息 1\s*$/ }).waitFor()
await ann.say('再要一双筷子')
for (const no of nos) await tag(desk, no).filter({ hasText: /^\s*未读消息 2\s*$/ }).waitFor()
expect(await tag(desk, bobs).count() === 0, 'Bob wrote nothing')
await desk.screenshot({ path: SHOTS + '/order-unread-1-list.png' })
await desk.setViewportSize({ width: 2560, height: 1300 })
await desk.screenshot({ path: SHOTS + '/order-unread-1-list-2560.png' })
await desk.setViewportSize({ width: 1707, height: 900 })
step('顾客一写，TA 的两张单不刷新就有“未读消息 1”，再写变成 2；没写的那位没有')

await row(desk, nos[0]).locator('.order-details').click()
const dot = desk.locator(`${tid('order-chat')} ${tid('order-chat-unread')}`)
await dot.waitFor()
expect((await dot.innerText()).trim() === '2', 'beside 联系顾客: ' + await dot.innerText())
await desk.screenshot({ path: SHOTS + '/order-unread-2-detail.png' })
await desk.click(tid('order-back'))
step('订单详情“联系顾客”旁边的红圈也是 2')

// 120 reads 99
await desk.route('**/chats/of-orders?*', async r => {
  const x = await r.fetch(), j = await x.json()
  for (const k in j.unread) j.unread[k] = 120
  await r.fulfill({ response: x, json: j })
})
await desk.reload()
await tag(desk, nos[0]).filter({ hasText: /^\s*未读消息 99\s*$/ }).waitFor()
await desk.unroute('**/chats/of-orders?*')
await desk.reload()
await tag(desk, nos[1]).filter({ hasText: /^\s*未读消息 2\s*$/ }).waitFor()
step('120 条只写 99')

await tag(desk, nos[1]).click()
await desk.waitForURL(u => u.pathname === '/merchant/messages' && !!u.searchParams.get('c'))
const cid = new URL(desk.url()).searchParams.get('c')
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("再要一双筷子")`)
for (const no of nos) await tag(colleague, no).waitFor({ state: 'detached' })
told = asked(desk)
await desk.goto(BASE + '/merchant/orders')
await row(desk, nos[0]).waitFor()
await told
expect(await tag(desk, nos[0]).count() === 0, 'read, and the tag is still there')
step('点标签打开和 TA 的聊天；读过以后标签没了，同事开着的页面上也没了')

await api(desk, 'PUT', `/merchant/branches/${bid}/chats/${cid}/mark`, { unread: true })
await tag(desk, nos[0]).filter({ hasText: /^\s*未读消息\s*$/ }).waitFor()
await row(desk, nos[0]).locator('.order-details').click()
await dot.waitFor()
expect((await dot.innerText()).trim() === '', 'marked by hand has no number')
await api(desk, 'POST', `/merchant/branches/${bid}/chats/${cid}/read`, {})
await dot.waitFor({ state: 'detached' })
step('手动标为未读的没有数字；读过以后详情里的红点也没了')

await ann.say('到了给我打电话')
await colleague.setViewportSize({ width: 390, height: 844 })
await tag(colleague, nos[0]).waitFor()
const box = await tag(colleague, nos[0]).boundingBox()
expect(box && box.x + box.width <= 390, 'on a phone the tag is on the screen without sliding: ' + JSON.stringify(box))
await colleague.screenshot({ path: SHOTS + '/order-unread-3-phone.png' })
await row(colleague, nos[0]).locator('.order-id').click()
await colleague.locator(tid('order-chat-unread')).waitFor()
await colleague.locator(tid('order-chat')).scrollIntoViewIfNeeded()
await colleague.screenshot({ path: SHOTS + '/order-unread-4-phone-detail.png' })
step('手机上不用左右滑就看得到')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('全部通过')
})().catch(e => { console.error(e); process.exit(1) })
