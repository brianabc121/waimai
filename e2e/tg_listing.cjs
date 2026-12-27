// 广场竞价推广 第一批下 (docs/LISTING_ADS_DESIGN.md §20.2): the platform opens
// the directory's ads in the Philippines on 竞价推广 (a column a channel) and
// its 黄页分类 tab says remittance may not be promoted. 马卡蒂小馆's own
// entry, complete enough, can be promoted on 市场营销 → 竞价推广 → 黄页; the
// platform writes ₱100.00 in and the owner bids ₱3.00 a click, ₱50.00 a day.
// A customer by 卤味一家 reads 餐饮美食 by 离我近, where the entry is
// fifth of nine, and sees it second, marked 广告 ⓘ, whose why names the
// store and is not the entry's page; opens it, charged the floor (nobody
// next). By 推荐多 there are no ads. 第三批下: the customer is signed in, so
// 看电话 on the entry is an ask its ad brought (TG99): 数据 by channel and by
// listing says 1 ask, ₱1.00 an ask, and the plan's listing counts it this
// week. At the end the plan stops and the channel is off again.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/tg_listing.cjs   (needs seed data)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('tg_listing.cjs makes the entry complete and reads the click: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
// by 卤味一家 (seed): 马卡蒂小馆 0.9 km off, not among the first two of 餐饮美食
const LUWEI = { latitude: 14.5600, longitude: 121.0180 }
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', geolocation: LUWEI, permissions: ['geolocation'],
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return async (method, path, data, headers = {}) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
    return r.json()
  }
}
let stop = async () => {}
try {
  const admin = await open({ width: 1440, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const owner = await open({ width: 1440, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  const bid = (await ownerApi('GET', '/stores/makati')).branch.id
  const makati = (await adminApi('GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
  expect(!!makati, true, 'Makati is a city of the plaza')
  if (makati.open !== 'on') await adminApi('PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
  await adminApi('PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })

  // ---- the platform: the ads on, the Philippines, and its directory ----
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(tid('atga-countries'))
  if ((await text(admin, tid('atga-switch-state'))) === '关着') {
    await admin.click(tid('atga-switch'))
    await admin.waitForFunction(() => document.querySelector('[data-testid=atga-switch-state]')?.textContent?.trim() === '开着')
  }
  const ph = `${tid('atga-country')}[data-cc=PH]`
  if (!(await admin.locator(`${ph}[data-on="1"]`).count())) await admin.click(`${ph} ${tid('atga-country-flip')}`)
  await admin.waitForSelector(`${ph}[data-on="1"]`)
  expect(await admin.locator(`${ph} ${tid('atga-ch-yp')}[data-on="1"]`).count(), 0, 'the directory is not open before')
  expect(/底价 ₱1(\.00)? · 每天最少 ₱50/.test(await text(admin, `${ph} ${tid('atga-ch-yp')}`)), true, 'the directory\'s floor in the Philippines')
  await admin.click(`${ph} ${tid('atga-ch-flip-yp')}`)
  await admin.waitForSelector(`${ph} ${tid('atga-ch-yp')}[data-on="1"]`)
  stop = async () => {
    await adminApi('PUT', '/admin/tg/countries/PH/channels/yp', { enabled: false }).catch(() => {})
  }
  await shot(admin, 'tg-listing-countries')
  await admin.goto(BASE + '/admin/tg-ads?tab=cats')
  await admin.waitForSelector(tid('atgl-rules'))
  expect(await admin.locator(`${tid('atgl-rule')}[data-slug=remittance]`).getAttribute('data-rule'), 'no', 'remittance may not be promoted')
  expect(await admin.locator(`${tid('atgl-rule')}[data-slug=visa]`).getAttribute('data-rule'), 'review', 'visas show a license first')
  step('the platform opens the directory\'s ads in the Philippines; remittance may not be promoted, visas show a license first')

  // ---- the store's own entry, complete enough ----
  await owner.goto(BASE + '/merchant/marketing')
  await owner.click(tid('nav-yp'))
  await owner.waitForSelector(tid('store-yp-form'))
  const own = await owner.getAttribute(tid('store-yp-form'), 'data-code')
  sql(`UPDATE yp_entries SET price_note = '人均 ₱350', langs = '{zh,en}',
    intro = '正宗川菜，水煮鱼、麻婆豆腐、回锅肉都是招牌，可以订包间，中午有套餐，晚上营业到十点。' WHERE code = '${own}'`)
  // its category's first level (餐饮美食): a list of 5 or more has a place for an ad (TG3)
  const cat = sql(`SELECT p.slug FROM yp_entries e JOIN yp_categories c ON c.id = e.category_id JOIN yp_categories p ON p.id = c.parent_id WHERE e.code = '${own}'`)
  const merchant = sql(`SELECT merchant_id FROM branches WHERE id = ${bid}`)
  await adminApi('POST', `/admin/tg/merchants/${merchant}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' },
    { 'Idempotency-Key': 'e2e-tg-listing-' + Date.now() })

  // ---- the owner's plan in the directory ----
  await owner.goto(BASE + '/merchant/tg?tab=plan&ch=yp')
  await owner.waitForSelector(`${tid('tg-channel')}[data-channel=yp]`)
  expect(await owner.locator(`${tid('tg-ch-yp')}.on`).count(), 1, 'the directory chip is chosen')
  const item = `${tid('tg-channel-item')}[data-code="${own}"]`
  await owner.waitForSelector(item)
  expect(await owner.getAttribute(item, 'data-can'), '1', `its own entry may be promoted (${await owner.getAttribute(item, 'data-why')})`)
  expect(Number(await text(owner, `${item} ${tid('tg-channel-item-score')}`)) >= 40, true, 'complete enough')
  await owner.fill(tid('tg-channel-bid-yp'), '3.00')
  await owner.fill(tid('tg-channel-budget'), '50.00')
  if (!(await owner.isChecked(tid('tg-channel-active')))) await owner.check(tid('tg-channel-active'))
  await owner.click(tid('tg-channel-save'))
  await owner.waitForSelector(`${tid('tg-channel-notice')}:has-text("保存了")`)
  expect(/₱100(\.00)?/.test(await text(owner, tid('tg-channel-wallet'))), true, 'the ads credit the plan pays from')
  const brand = (await ownerApi('GET', `/merchant/branches/${bid}/tg/channels/yp`)).brands.find(b => b.plan)
  expect(!!brand && brand.plan.active, true, 'the plan is saved and on')
  const prev = stop
  stop = async () => {
    await ownerApi('POST', `/merchant/branches/${bid}/tg/channels/yp/brands/${brand.brand_id}/stop`).catch(() => {})
    await prev()
  }
  await shot(owner, 'tg-listing-plan')
  step(`马卡蒂小馆's own entry ${own} may be promoted in ${cat}; ₱3.00 a click, ₱50.00 a day, paid from the ads credit`)

  // ---- a customer at the Makati spot, signed in: what they ask after the ad counts ----
  const customer = await open({ width: 390, height: 844 })
  const list = `/directory/ph/${makati.slug}/${cat}`
  await customer.goto(BASE + '/account/login?next=' + encodeURIComponent(list))
  await customer.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await customer.check(tid('login-agree'))
  await customer.click(tid('login-send'))
  await customer.waitForURL(u => u.pathname === list)
  const ad = `${tid('yp-item')}[data-code="${own}"]`
  await customer.waitForSelector(`${ad}[data-ad="1"]`)
  expect(await customer.locator(`${tid('yp-item')}[data-ad="1"]`).count(), 1, 'one ad on the page')
  expect(await customer.locator(ad).count(), 1, 'the entry once on the page')
  const codes = await customer.locator(tid('yp-item')).evaluateAll(els => els.map(e => e.getAttribute('data-code')))
  expect(codes.indexOf(own), 1, 'the ad is second')
  expect((await text(customer, `${ad} ${tid('listing-ad')}`)).replace(/\s/g, ''), '广告i', 'the card says 广告 ⓘ')
  await customer.click(`${ad} ${tid('listing-ad')}`)
  await customer.waitForSelector(`${tid('mall-ad-why')}:has-text("付费推广")`)
  expect((await text(customer, tid('mall-ad-why'))).includes('离你多远'), true, 'why: the directory\'s own words')
  expect(new URL(customer.url()).pathname.startsWith('/directory/ph/'), true, 'the ⓘ does not open the entry')
  await shot(customer, 'tg-listing-why')
  await customer.click(tid('mall-ad-why-ok'))
  await customer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  const click = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} ${tid('yp-item-name')}`)
  expect((await click).status(), 200, 'the open is booked')
  await customer.waitForURL(u => u.pathname === `/directory/${own}`)
  const booked = sql(`SELECT count(*) || ' ' || coalesce(max(price), 0) || ' ' || bool_or(charged) FROM tg_clicks WHERE channel = 'yp' AND target_kind = 'yp' AND branch_id = ${bid}`)
  expect(booked, '1 100 true', 'one click, charged the floor: nobody next')
  step('a customer by 卤味一家 sees it second by 离我近, marked 广告 ⓘ with why; the open is charged the floor')

  // ---- 看电话 on the entry: an ask the ad brought ----
  const revealed = customer.waitForResponse(r => /\/api\/v1\/yp\/entries\/[^/]+\/reveal/.test(r.url()))
  await customer.click(tid('yp-entry-reveal'))
  expect((await revealed).status(), 200, 'the numbers are shown')
  expect(sql(`SELECT count(*) FROM yp_reveals r JOIN yp_entries e ON e.id = r.entry_id WHERE e.code = '${own}'`), '1', 'one look at the numbers')
  await owner.goto(BASE + '/merchant/tg?tab=data')
  await owner.waitForSelector(tid('tg-d-list'))
  await owner.click(tid('tg-d-by-channel'))
  const chRow = `${tid('tg-d-row')}[data-channel=yp]`
  await owner.waitForSelector(chRow)
  expect(await text(owner, `${chRow} ${tid('tg-d-asks')}`), '1 看电话 1', 'by channel: one ask, a look at the numbers')
  expect(/^₱1(\.00)?$/.test(await text(owner, `${chRow} ${tid('tg-d-per-ask')}`)), true, 'by channel: ₱1.00 an ask')
  await owner.selectOption(tid('tg-d-channel'), 'yp')
  await owner.click(tid('tg-d-by-item'))
  const itRow = `${tid('tg-d-row')}[data-ref="${own}"]`
  await owner.waitForSelector(itRow)
  expect(await owner.locator(tid('tg-d-row')).count(), 1, 'by listing, the directory: the entry alone')
  expect(await text(owner, `${itRow} ${tid('tg-d-asks')}`), '1 看电话 1', 'by listing: the entry\'s ask')
  expect(/^₱1(\.00)?$/.test(await text(owner, tid('tg-d-total-per-ask'))), true, 'in all ₱1.00 an ask')
  await shot(owner, 'tg-listing-asks')
  await owner.goto(BASE + '/merchant/tg?tab=plan&ch=yp')
  await owner.waitForSelector(`${item} ${tid('tg-channel-week')}`)
  expect(/\/ 1$/.test(await text(owner, `${item} ${tid('tg-channel-week')}`)), true, 'the plan\'s listing: one ask this week')
  step('看电话 on the entry is an ask: 数据 by channel and by listing says 1 ask, ₱1.00 an ask; the plan\'s listing counts it')

  // by 推荐多: no ads
  await customer.goto(BASE + `/directory/ph/${makati.slug}/${cat}?sort=rec`)
  await customer.waitForSelector(tid('yp-item'))
  await customer.waitForTimeout(800)
  expect(await customer.locator(`${tid('yp-item')}[data-ad="1"]`).count(), 0, 'no ads by 推荐多')
  step('by 推荐多 no ads')

  // ---- the plan stops, the channel off ----
  await owner.waitForSelector(tid('tg-channel-stop'))
  await owner.click(tid('tg-channel-stop'))
  await owner.waitForSelector(`${tid('tg-channel-notice')}:has-text("停了")`)
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(`${ph} ${tid('atga-ch-yp')}[data-on="1"]`)
  await admin.click(`${ph} ${tid('atga-ch-flip-yp')}`)
  await admin.waitForSelector(`${ph} ${tid('atga-ch-yp')}:not([data-on])`)
  stop = async () => {}
  step('the plan stops; the directory\'s ads off again')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_listing: all good')
} catch (e) {
  console.error(e)
  await stop()
  process.exitCode = 1
} finally {
  await browser.close()
}
})()
