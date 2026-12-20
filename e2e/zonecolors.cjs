// Delivery area colours (docs/MAP_ZONES_DESIGN.md §11): an area's colour is
// set on the delivery map page, by the colour square in the list; the order
// list, the order's details and the dispatch board then show the area's tag
// in that colour. The colour is put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/zonecolors.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = String(Date.now()).slice(-7)

const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => d.accept())
const api = (method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])

let restore = null
try {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', 'owner1')
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  const bid = String((await api('GET', '/auth/me')).roles[0].branch_id)
  const menu = await api('GET', `/merchant/branches/${bid}/menu`)
  const cbd = menu.zones.find(z => z.name === '马卡蒂 CBD')
  expect(cbd && /^#[0-9a-f]{6}$/i.test(cbd.color), 'every area has a colour')
  restore = async () => api('PUT', `/merchant/branches/${bid}/zones/${cbd.id}`, { ...cbd, polygon: cbd.polygon.length >= 3 ? cbd.polygon : null })

  // ---- a delivery order in 马卡蒂 CBD, accepted ----
  const water = menu.categories.flatMap(c => c.items).find(i => i.name === '瓶装水')
  let A = (await api('POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63918${uniq}`, source: 'wechat', name: 'E2E 区域颜色', address_line: `Tower ${uniq}, 6750 Ayala Ave`, lat: 14.5551, lng: 121.0248 },
    service_type: 'delivery', zone_id: cbd.id, items: [{ item_id: water.id, qty: 1 }], accept: true,
  }, { 'Idempotency-Key': `zc-${uniq}` })).order
  expect(A.zone_name === '马卡蒂 CBD' && A.zone_color.toLowerCase() === cbd.color.toLowerCase(), `the order carries its area's colour: ${A.zone_name} ${A.zone_color}`)
  step(`${A.public_no} is in ${A.zone_name}, ${A.zone_color}`)

  // ---- the delivery map page: the colour square opens the colours ----
  await page.goto(BASE + '/merchant/delivery-map')
  const row = page.locator('[data-zone-name="马卡蒂 CBD"]')
  await row.waitFor()
  const i = (await row.getAttribute('data-testid')).replace('zone-row-', '')
  await page.locator(tid('zone-color-hint')).waitFor()
  await page.click(tid('zone-color-' + i))
  const box = page.locator(tid('zone-colors-' + i))
  await box.waitFor()
  expect(await box.locator('button.on').count() === 1, 'the area\'s own colour is marked')
  expect(await box.locator('button.used').count() >= 1, 'colours the other areas have are marked')
  const to = await box.locator('button:not(.on):not(.used)').first().getAttribute('data-color')
  await page.screenshot({ path: `${SHOTS}/zc-01-map-colours.png` })
  await box.locator(`button[data-color="${to}"]`).click()
  await page.waitForFunction(([i, to]) => {
    const tag = document.querySelector(`[data-testid=zone-colors-${i}] [data-testid=zone-tag]`)
    return tag && tag.getAttribute('data-zone-color') === to
  }, [i, to])
  const saved = (await api('GET', `/merchant/branches/${bid}/menu`)).zones.find(z => z.id === cbd.id)
  expect(saved.color === to, `the colour is saved: ${saved.color}`)
  await page.screenshot({ path: `${SHOTS}/zc-02-map-changed.png` })
  step(`马卡蒂 CBD is ${to} now, set from the list on the delivery map page`)

  // ---- the order list and the order's details show it ----
  await page.goto(BASE + '/merchant/orders')
  const tr = page.locator('tr.ord', { hasText: A.public_no })
  await tr.waitFor()
  const listTag = tr.locator('.order-zone')
  expect(await listTag.getAttribute('data-zone-color') === to, 'the order list shows the area in its colour')
  await tr.click()
  const detailTag = page.locator(`${tid('detail-address')} ${tid('zone-tag')}`)
  await detailTag.waitFor()
  expect(await detailTag.getAttribute('data-zone-color') === to, 'the order\'s details show the area in its colour')
  await page.screenshot({ path: `${SHOTS}/zc-03-order-details.png` })
  await page.keyboard.press('Escape')
  step('the order list and the order\'s details show the area in the colour set on the map')

  // ---- the dispatch board too ----
  await page.goto(BASE + '/merchant/dispatch')
  const card = page.locator(`[data-order="${A.public_no}"]`)
  await card.waitFor()
  expect(await card.locator('.d-zone').first().getAttribute('data-zone-color') === to, 'the dispatch board shows the area in its colour')
  await page.screenshot({ path: `${SHOTS}/zc-04-dispatch.png` })
  step('the dispatch board shows it too')

  A = await api('GET', `/merchant/orders/${A.id}`)
  await api('POST', `/merchant/orders/${A.id}/cancel`, { expected_version: A.version, reason: 'e2e' })
  await restore()
  restore = null
  if (errors.length) throw new Error(errors.join('\n'))
  console.log('zone colours: all good')
} catch (e) {
  console.error(e)
  if (restore) await restore().catch(() => {})
  await page.screenshot({ path: `${SHOTS}/zc-failed.png` }).catch(() => {})
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
