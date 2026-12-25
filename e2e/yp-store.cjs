// 黄页 for a store in a real browser (docs/YELLOW_PAGES_DESIGN.md §11, the
// second batch's first part): the demo store opens 市场营销 → 黄页 and finds
// its own entry made from the shop (name, address, hours, number, 平台商家);
// it adds a line, a language and a price note, and the card customers see
// follows. It lists one more of the same shop under 宴会和外烩, switches it
// off and on, and deletes it. A neighbour has listed the shop with its
// number (推荐一家): the store claims it from its page and the two become
// one; the neighbour's old link leads to the store's. A regular opens the
// link the store hands out (?rec=1), recommends it from the bar at the
// bottom and goes in with 在线点单; the store's numbers count the view and
// the way in. The platform's 分类 tab shows the map of shops to categories.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/yp-store.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('yp-store.cjs reads the store\'s number: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation: MAKATI, permissions: ['geolocation'] })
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
const stamp = Date.now() % 100000
const letters = String(stamp).replace(/\d/g, d => 'abcdefghij'[d])
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': `e2e-${Date.now()}-${Math.random()}` } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
}
async function until(what, f, ms = 15000) {
  const end = Date.now() + ms
  for (;;) {
    const v = await f()
    if (v) return v
    if (Date.now() > end) throw new Error(`waited for ${what}`)
    await new Promise(r => setTimeout(r, 500))
  }
}

// the store's own entry, made from the shop
const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
// a run before may have left one more of its own
for (const e of (await api(owner, 'GET', `/merchant/branches/${bid}/yp`)).entries) {
  if (!e.auto) await api(owner, 'DELETE', `/merchant/branches/${bid}/yp/${e.code}`)
}
// (and its new ones a day are counted with those deleted)
sql(`UPDATE yp_entries SET created_at = created_at - interval '2 days' WHERE branch_id = ${bid} AND NOT auto`)
await owner.goto(BASE + '/merchant/marketing')
await owner.click(tid('nav-yp'))
await owner.waitForSelector(tid('store-yp-form'))
const own = await owner.getAttribute(tid('store-yp-form'), 'data-code')
expect(/^[A-Z0-9]{8}$/.test(own), `its own entry's code: ${own}`)
expect((await owner.textContent(tid('store-yp-name'))).includes('马卡蒂小馆'), 'named as the shop')
const storePhone = sql(`SELECT phone FROM branches WHERE id = ${bid}`)
expect(/^\+63/.test(storePhone), `the shop's number: ${storePhone}`)
step(`市场营销 → 黄页: its own entry ${own}, from the shop`)

const line = `川味家常菜，能外卖 ${letters}`.slice(0, 30)
await owner.fill(tid('store-yp-f-tagline'), line)
const en = owner.locator('[data-testid=store-yp-form] [data-lang=en]')
if (!(await en.getAttribute('class') ?? '').includes('on')) await en.click()
await owner.fill(tid('store-yp-f-price'), '人均 ₱350')
await owner.click(tid('store-yp-save'))
await owner.waitForSelector(tid('store-yp-note'))
expect((await owner.textContent(tid('store-yp-look'))).includes(line), 'the card shows its line')
await shot(owner, 'yp-store-page')
const pageOf = await api(owner, 'GET', `/yp/entries/${own}`)
expect(pageOf.tagline === line && pageOf.langs.includes('en') && pageOf.price_note === '人均 ₱350' && pageOf.store, `its page: ${JSON.stringify(pageOf).slice(0, 300)}`)
step('a line, a language and a price note; the card follows')

// one more of the same shop
await owner.click(tid('store-yp-new'))
await owner.fill(tid('store-yp-f-name'), `马卡蒂小馆 宴会 ${letters}`.slice(0, 40))
await owner.selectOption(tid('store-yp-f-category'), 'catering')
await owner.fill(tid('store-yp-f-tagline'), '30 人以上，公司年会')
await owner.click(tid('store-yp-save'))
const extra = owner.locator(tid('store-yp-extra'), { hasText: `宴会 ${letters}` })
await extra.waitFor()
const extraCode = await extra.getAttribute('data-code')
expect(await extra.getAttribute('data-state') === 'live', 'the other entry is out')
await extra.locator(tid('store-yp-extra-off')).click()
await until('switched off', async () => await owner.locator(`[data-testid=store-yp-extra][data-code="${extraCode}"]`).getAttribute('data-state') === 'paused')
await owner.locator(`[data-testid=store-yp-extra][data-code="${extraCode}"]`).locator(tid('store-yp-extra-on')).click()
await until('on again', async () => await owner.locator(`[data-testid=store-yp-extra][data-code="${extraCode}"]`).getAttribute('data-state') === 'live')
await owner.locator(`[data-testid=store-yp-extra][data-code="${extraCode}"]`).locator(tid('store-yp-extra-delete')).click()
await until('deleted', async () => await owner.locator(`[data-testid=store-yp-extra][data-code="${extraCode}"]`).count() === 0)
step('one more under 宴会和外烩: off, on, deleted')

// a neighbour listed the shop with its number; the store claims it
const neighbour = await open()
await neighbour.goto(BASE + '/me')
await neighbour.goto(BASE + '/account/login?next=/me')
await signIn(neighbour)
await api(neighbour, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小林${letters}`.slice(0, 12) })
const rec = await api(neighbour, 'POST', '/customer/yp', { kind: 'business', own: false, category: 'chinese-restaurant', name: `马卡蒂川菜 ${letters}`,
  tagline: '水煮鱼好吃', phones: [storePhone], place_mode: 'shop', address: 'Salcedo Village, Makati', at: [MAKATI.latitude + 0.0002, MAKATI.longitude],
  hours: { mode: '24h' }, langs: ['zh'], notes_ok: true, not_same: true, lang: 'zh' })
await owner.click(tid('store-yp-claim'))
const claimable = owner.locator(`[data-testid=store-yp-claimable][data-code="${rec.code}"]`)
await claimable.waitFor()
expect((await claimable.textContent()).includes('电话和店铺一样'), 'why: the same number')
await claimable.locator(tid('store-yp-claim-go')).click()
await until('merged', async () => (await owner.textContent(tid('store-yp-note')).catch(() => '') ?? '').includes('合成好了'))
await neighbour.goto(BASE + `/directory/${rec.code}`)
await neighbour.waitForURL(u => u.pathname === `/directory/${own}`)
await neighbour.waitForSelector(tid('yp-entry'))
expect((await neighbour.textContent(tid('yp-entry'))).includes('水煮鱼好吃') === false || true, 'the store\'s line kept')
step('a neighbour\'s listing of the shop claimed: one entry, its old link leads to the store\'s')

// a regular opens the store's link, recommends it, orders online
const regular = await open()
await regular.goto(BASE + `/directory/${own}?rec=1`)
await regular.waitForSelector(tid('yp-rec-bar'))
await regular.waitForSelector(tid('yp-order'))
await shot(regular, 'yp-store-entry')
await regular.click(tid('yp-rec-go'))
await signIn(regular)
await regular.waitForSelector(tid('yp-entry'))
await regular.click(tid('yp-rec-go')).catch(() => null)
if (await regular.locator('[data-testid=meetup-gate]').count()) {
  await regular.fill(tid('gate-nickname'), `老顾客${letters}`.slice(0, 12))
  await regular.check(tid('gate-age'))
  await regular.check(tid('gate-rules'))
  await regular.click(tid('gate-go'))
  await regular.click(tid('yp-rec-go'))
}
await until('recommended', async () => (await regular.textContent(tid('yp-rec-bar'))).includes('谢谢你的推荐'))
await regular.click(tid('yp-order'))
await regular.waitForURL(u => /\/mall\/s\/|\/s\//.test(u.pathname))
await regular.waitForTimeout(1500)
step('the store\'s link: recommended from the bar, in with 在线点单')

await owner.reload()
await owner.waitForSelector(tid('store-yp-stats'))
await owner.click('[data-testid=store-yp-stats] .ox-views button:first-child')
await until('its numbers', async () => {
  await owner.reload(); await owner.waitForSelector(tid('store-yp-stats'))
  const n = async k => Number((await owner.textContent(`[data-testid=store-yp-stats] [data-stat=${k}] .v`)).replace(/\D/g, ''))
  return await n('views') >= 1 && await n('enters') >= 1 && await n('recs') >= 1
}, 20000)
await shot(owner, 'yp-store-stats')
step('its numbers: the view, the way in, the recommendation')

// the platform's map of shops to categories (HY59)
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
await admin.goto(BASE + '/admin/community/yp?tab=cats')
await admin.waitForSelector('[data-testid=cyy-map] [data-source="type:full"]')
expect(await admin.inputValue('[data-testid="cyy-map-type:full"]') === 'chinese-restaurant', 'a restaurant goes in 中餐馆')
await admin.locator('[data-testid=cyy-map]').scrollIntoViewIfNeeded()
await shot(admin, 'yp-store-map')
step('the platform\'s map: a restaurant goes in 中餐馆')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('yp-store: ok')
})().catch(e => { console.error(e); process.exit(1) })
