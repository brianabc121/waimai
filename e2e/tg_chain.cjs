// 竞价推广 第三批下之三 (docs/MALL_ADS_DESIGN.md §18.7): a head office brand's
// campaign, the head office's. A merchant of its own out at sea, where no
// other store is: five stores of its own 100 m to 500 m north of the
// customer and the head office brand 一品湘 with two outlets, BGC 2.5 km and
// 马卡蒂 2.8 km north, all delivering. A store's 竞价推广 page says the brand's
// campaign is the head office's (saving one there is refused) and opens the
// head office's page, which lists 一品湘 with its 2 outlets; the boss starts
// its campaign at ₱3.00 a click and the platform writes ₱100.00 in. The
// customer's mall shows one card for the brand, BGC's, second, marked 广告;
// opened (charged the floor: nobody next) it goes to the brand's page. The
// head office's 点击明细 lists the click with BGC as its store, the store's
// page lists none; the head office stops it and the ad is gone. At the end
// the switch is off again. Every amount on a page is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/tg_chain.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport, init) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  if (init) await ctx.addInitScript(init)
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'tgc-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const cents = (s) => Math.round(parseFloat(s.replace(/[^0-9.]/g, '')) * 100)
const tag = String(Date.now()).slice(-6)
const OWNER = `e2etgc${tag}`
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}

let admin
try {
  // ---- the platform: the ads on, and a merchant of seven stores ----
  admin = await open({ width: 1280, height: 800 })
  await admin.goto(BASE + '/admin/login')
  const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
  await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
  must(await api(admin, 'PUT', '/admin/tg/setup', { enabled: true }), 'the ads on')
  must(await api(admin, 'PUT', '/admin/tg/countries/PH', { enabled: true }), 'the Philippines on')
  const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 湘味 ${tag}`, branch_name: '马卡蒂店', slug: `e2etgc-a-${tag}`,
    timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '湘老板' } }), 'the merchant')
  const mid = m.merchant_id
  const A = m.branch_id
  const branch = async (name, slug) => must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name, slug,
    timezone: 'Asia/Manila', currency: 'PHP' }), name).id
  const S = await branch('BGC 店', `e2etgc-s-${tag}`)
  const near = []
  for (let i = 1; i <= 5; i++) near.push(await branch(`邻居 ${i} 号店`, `e2etgc-n${i}-${tag}`))

  const boss = await open({ width: 1440, height: 900 })
  await boss.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await boss.fill('input[autocomplete=username]', OWNER)
    await boss.fill('input[type=password]', 'demo1234')
    const res = boss.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await boss.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await boss.waitForTimeout(10000)
  }
  await boss.waitForURL('**/login/pick**')
  const n = Number(tag)
  const spot = { lat: -33 - (n % 300) / 100, lng: 154 + (n % 997) / 1000 }
  const north = (mm) => ({ lat: spot.lat + mm / 111320, lng: spot.lng })
  const region = { country_code: 'PH', country: 'Philippines', province: 'Cebu', city: `E2E 湘味城 ${tag}`, district: 'Lahug' }
  const d = 0.04, e = 0.045 // every store delivers to the customer, ₱49
  const stores = [[A, '马卡蒂店', 2800], [S, 'BGC 店', 2500], ...near.map((id, i) => [id, `邻居 ${i + 1} 号店`, 100 * (i + 1)])]
  for (const [id, name, mm] of stores) {
    const b = `/merchant/branches/${id}`
    const at = north(mm)
    must(await api(boss, 'PUT', b + '/settings', { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
      open_time: '00:00', close_time: '00:00' }), `${name} settings`)
    must(await api(boss, 'PUT', b + '/location', { lat: at.lat, lng: at.lng, address: `${name} 1 号`, region }), `${name} location`)
    must(await api(boss, 'PUT', b + '/zone-mode', { zone_mode: 'map', zone_tolerance_m: 200 }), `${name} zone mode`)
    must(await api(boss, 'POST', b + '/zones', { name: '海上', fee: 4900, min_order: 0, active: true, eta_minutes: 25, color: '#2a78d6',
      polygon: [[spot.lat - d, spot.lng - e], [spot.lat - d, spot.lng + e], [spot.lat + d, spot.lng + e], [spot.lat + d, spot.lng - e]] }), `${name} zone`)
  }
  // 一品湘: 马卡蒂's own brand goes up, BGC opens it as itself
  const mainA = must(await api(boss, 'GET', `/merchant/branches/${A}/brands`), 'the brands').brands.find(b => b.is_main).id
  const chain = must(await api(boss, 'POST', `/hq/${mid}/brands`, { name: '一品湘', name_en: 'Yi Pin Xiang', code: `Q${tag}`, color: '#a02c20',
    intro: '湘菜小炒，现点现做', from_brand_id: mainA }), '一品湘').id
  must(await api(boss, 'POST', `/hq/${mid}/brands/${chain}/outlets`, { branch_id: S, how: 'main', name: '一品湘', delivery: true, dine_in: true }), 'the outlet at BGC')
  const slug = must(await api(boss, 'GET', `/hq/${mid}/brands`), 'the chain brands').brands.find(b => b.id === chain).slug
  const sMain = must(await api(boss, 'GET', `/merchant/branches/${S}/brands`), 'BGC brands').brands.find(b => b.chain_brand_id === chain)?.id
  ok(sMain, 'BGC has the outlet brand')
  step('七家店: 邻居 1–5 号 (北 100–500 米), 一品湘 的 BGC 店 (2.5 公里) 和 马卡蒂店 (2.8 公里), 都送到顾客')

  // ---- the store's page: the brand's campaign is the head office's ----
  await boss.goto(BASE + '/login/pick')
  await boss.click(`${tid('pick-row')}[data-branch="${S}"]`)
  await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
  await boss.goto(BASE + '/merchant/tg')
  await boss.waitForSelector(tid('tg-o-plans'))
  const chainRow = `${tid('tg-o-plan')}[data-brand="${sMain}"]`
  expect(await boss.locator(chainRow).getAttribute('data-state'), 'chain', 'the outlet brand reads the head office’s')
  expect(await text(boss, `${chainRow} ${tid('tg-o-chain')}`), '总部品牌：推广计划由总部开，点击和花费在总部后台看 去总部看', 'what the row says')
  expect(await boss.locator(`${chainRow} ${tid('tg-o-edit')}`).count(), 0, 'no campaign to start at the store')
  const refused = await api(boss, 'PUT', `/merchant/branches/${S}/tg/plans/${sMain}`, { active: true, daily_budget: 5000, nearby_bid: 300, services_bid: 0, words: [], hours: [] })
  expect(refused.status, 409, 'a campaign saved at the store')
  expect(refused.body?.error?.code ?? refused.body?.code, 'TG_CHAIN_HQ', 'why it is refused')
  await shot(boss, 'tg-chain-store')
  await boss.click(`${chainRow} ${tid('tg-o-to-hq')}`)
  await boss.waitForURL(u => u.pathname === '/hq/tg')
  step('BGC 店的竞价推广: 一品湘 写着由总部开 (在店里存计划 409 TG_CHAIN_HQ), 点“去总部看”到总部')

  // ---- the head office's page: 一品湘 with its outlets, the boss starts its campaign ----
  await boss.waitForSelector(`${tid('tg-page')}[data-hq="${mid}"]`)
  await boss.waitForSelector(tid('tg-o-plans'))
  await boss.waitForSelector(tid('tg-hq-hint'))
  const hqRow = `${tid('tg-o-plan')}[data-brand="${chain}"]`
  expect(await boss.locator(tid('tg-o-plan')).count(), 1, 'only the head office brand')
  ok((await text(boss, hqRow)).includes('2 家分店'), 'the brand’s two outlets')
  expect(await boss.locator(hqRow).getAttribute('data-state'), 'none', 'no campaign yet')
  await boss.click(`${hqRow} ${tid('tg-o-edit')}`)
  await boss.waitForSelector(tid('tg-plan-bid'))
  await boss.fill(tid('tg-plan-bid'), '3.00')
  await boss.fill(tid('tg-plan-budget'), '50.00')
  await boss.click(tid('tg-plan-save'))
  await boss.waitForSelector(tid('tg-plan-notice'))
  await shot(boss, 'tg-chain-hq-plan')
  must(await api(admin, 'POST', `/admin/tg/merchants/${mid}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' }), 'the platform writes ₱100.00 in')
  await boss.click(tid('tg-tab-overview'))
  await boss.waitForSelector(`${hqRow}[data-state=on]`)
  expect(cents(await text(boss, tid('tg-o-available'))), 10000, 'the credit available')
  step('总部的竞价推广: 只列 一品湘 (2 家分店); 老板开计划 ₱3.00 一次、一天 ₱50.00; 平台记 ₱100.00, 投放中')

  // ---- the customer: one card for the brand, BGC's, second, marked 广告 ----
  const customer = await open({ width: 390, height: 844 },
    `localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat: ${spot.lat}, lng: ${spot.lng}, name: '海上测试点', manual: true }))`)
  await customer.goto(BASE + '/')
  await customer.waitForSelector(tid('mall-stores'))
  const ad = `${tid('mall-store')}[data-ad="1"]`
  await customer.waitForSelector(ad)
  expect(await customer.locator(ad).count(), 1, 'one ad')
  expect(await customer.locator(ad).getAttribute('data-chain'), slug, 'the ad is 一品湘')
  expect(await customer.locator(ad).getAttribute('data-slug'), `e2etgc-s-${tag}`, 'BGC’s card, the nearest outlet')
  const cards = await customer.locator(`${tid('mall-stores')} ${tid('mall-store')}`).evaluateAll(els => els.map(e => e.getAttribute('data-chain') || e.getAttribute('data-slug')))
  expect(cards.indexOf(slug), 1, 'the ad is second')
  expect(cards.filter(s => s === slug).length, 1, 'the brand once on the page')
  await customer.locator(ad).scrollIntoViewIfNeeded()
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  await shot(customer, 'tg-chain-mall')
  const click = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} h3 > span:not(.ad)`)
  expect((await click).status(), 200, 'the click is booked')
  await customer.waitForURL(u => u.pathname === `/mall/b/${slug}`)
  step('顾客: 一品湘 一张卡 (BGC 店), 第 2 位标“广告”; 点开到品牌页')

  // ---- the head office reads the click at BGC; the store's page has none ----
  await boss.goto(BASE + '/hq/tg?tab=clicks')
  await boss.waitForSelector(tid('tg-cl-row'))
  const paid = `${tid('tg-cl-row')}[data-charged="1"]`
  expect(await boss.locator(paid).count(), 1, 'one charged click')
  expect(cents(await text(boss, `${paid} ${tid('tg-cl-price')}`)), 100, 'charged the floor: nobody next')
  expect(await text(boss, `${paid} ${tid('tg-cl-store')}`), 'BGC 店', 'kept at its outlet')
  await shot(boss, 'tg-chain-hq-clicks')
  await boss.click(tid('tg-tab-overview'))
  await boss.waitForSelector(tid('tg-o-paid'))
  expect(await text(boss, tid('tg-o-paid')), '1', 'paid clicks today')
  expect(cents(await text(boss, tid('tg-o-available'))), 9900, 'the credit after one click')
  const atStore = must(await api(boss, 'GET', `/merchant/branches/${S}/tg/clicks`), 'the store’s clicks')
  expect((atStore.clicks ?? []).length, 0, 'the store’s page lists none of the head office’s')
  step('总部点击明细: 一次 ₱1.00 (后面没人, 扣底价), 记在 BGC 店; 推广金剩 ₱99.00; BGC 店的页面不列')

  // ---- stopped at the head office: no ad ----
  await boss.click(`${hqRow} ${tid('tg-o-stop')}`)
  await boss.waitForSelector(`${hqRow}[data-state=off]`)
  await customer.goto(BASE + '/')
  await customer.waitForSelector(`${tid('mall-store')}[data-chain="${slug}"]`)
  expect(await customer.locator(ad).count(), 0, 'no ad once stopped')
  step('总部停掉计划: 商城没有广告了')

  must(await api(admin, 'PUT', '/admin/tg/setup', { enabled: false }), 'the ads off')
  step('the switch off again')
  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_chain e2e passed')
  await browser.close()
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  if (admin) await api(admin, 'PUT', '/admin/tg/setup', { enabled: false }).catch(() => {})
  await browser.close()
  process.exit(1)
}
})()
