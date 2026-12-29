// The kitchen sees an order's note changed after ordering (docs/ORDER_EDIT_DESIGN.md
// §16.6, second batch below ②): at the seed's makati store, the desk takes an
// order for a customer with the note 少冰 and changes it to 去冰 before the
// kitchen packs it; the kitchen's card marks the note 备注已改 with 少冰 struck
// through; the customer's page shows the note, never the marking.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_edit5.cjs   (needs seed data)
const { chromium } = require('playwright')
const { ksTurnTo } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const pages = []
;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const stamp = Date.now().toString().slice(-7)
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  pages.push(page)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// the API as the page's own session
async function api(page, method, path, data, more = {}) {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, headers: { ...H, ...more }, data })
  const text = await r.text()
  expect(r.ok(), `${method} ${path}: ${r.status()} ${text}`)
  return text ? JSON.parse(text) : {}
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })

try {
  // ---- the desk takes an order with 少冰 and changes the note to 去冰 ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner1')
  const bid = (await api(desk, 'GET', '/auth/me')).roles[0].branch_id
  const menu = await api(desk, 'GET', '/stores/makati')
  const tea = menu.categories.flatMap(c => c.items).find(i => i.name === '冰柠檬茶')
  const placed = await api(desk, 'POST', `/merchant/branches/${bid}/staff-orders`, { member: { phone: '+6391766' + stamp.slice(-5),
    source: 'wechat', name: 'E2E 备注' }, service_type: 'pickup', items: [{ item_id: tea.id, qty: 1 }], note: '少冰', accept: true },
  { 'Idempotency-Key': 'oe5-' + stamp })
  const o = placed.order
  await api(desk, 'POST', `/merchant/orders/${o.id}/details`, { note: '去冰', reason: 'call' }, { 'Idempotency-Key': 'oe5-n-' + stamp })
  step(`${o.public_no} taken with 少冰, the note changed to 去冰`)

  // ---- the kitchen's card: 备注已改, 少冰 struck through ----
  const kitchen = await open({ width: 1280, height: 800 })
  await login(kitchen, 'kitchen1', '?next=/work')
  await kitchen.goto(BASE + '/kitchen')
  const card = kitchen.locator(`[data-testid=ks-ticket][data-no="${o.public_no}"]`).first()
  const note = card.locator(tid('kds-order-note'))
  await note.locator(tid('kds-note-changed')).waitFor()
  const text = await note.innerText()
  expect(text.includes('去冰') && text.includes('备注已改'), `the note on the card: ${text}`)
  expect((await note.locator('s').innerText()).includes('少冰'), 'the old note struck through')
  await ksTurnTo(kitchen, card)
  await shot(kitchen, 'order-edit-27-kitchen-note')
  step('the kitchen card marks 备注已改: 去冰, 少冰 struck through')

  // ---- the customer's page shows the note, not the marking ----
  const cust = await open({ width: 390, height: 844 })
  const mine = await api(cust, 'GET', `/customer/orders/${placed.access_token}`)
  expect(mine.note === '去冰' && mine.note_change === undefined, `the customer's order: ${mine.note} ${JSON.stringify(mine.note_change)}`)
  step("the customer's order has the note 去冰 and nothing of the change")
} catch (e) {
  errors.push(String(e && e.stack || e))
  for (const [i, p] of pages.entries()) await shot(p, `order-edit5-fail-${i}`, true).catch(() => {})
}
await browser.close()
if (errors.length) {
  console.error(errors.join('\n'))
  process.exit(1)
}
console.log('order_edit5: all good')
})()
