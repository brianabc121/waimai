// 推一推 第二批下 (docs/LISTING_ADS_DESIGN.md §20.5, §20.6): a person promotes their
// own pram in 二手闲置 with their own 个人推广金. They list it with where
// to meet, what it cost new and the month bought (TG84); on 我的 → 我的推广
// they top up ₱100.00 by a transfer (the account, the amount, from which
// account, the reference, a screenshot) and it waits for the platform; on
// its page 个人推广金 → 确认充值 the platform opens the whole account it came
// from and confirms it. On 我的闲置 the pram has 推一推: what people see,
// how complete it is, ₱20.00 a day for a day at the bid suggested. Someone
// else in Makati reads 附近 and sees it second of six, marked 广告 ⓘ,
// whose why says the person who posted it pays and to report the listing on
// its page; opens it, charged the floor (nobody next). On 我的推广 the owner
// sees the click and the plan on, and appeals the click; the platform finds
// the plan under 推一推 and the click under 点击, accepts the appeal, and the
// ₱0.50 is back. Its 月账单 (第三批下) began at nothing, has the top-up and
// ₱100.00 now, and today's row of the pram: the click taken and given back,
// nothing spent; the platform reads the same bill. At the end the plan stops
// and the platform's switches are as they were.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/tg_boost.cjs   (needs seed data)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')
const { customerLogin, toPlaza } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('tg_boost.cjs ages the account and lays the other listings: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
let answer = ''
// near the Makati demo store
const HERE = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport, init) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', geolocation: HERE, permissions: ['geolocation'],
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  if (init) await ctx.addInitScript(init.fn, init.arg)
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  // a prompt is answered with what the step set (answer)
  page.on('dialog', d => d.type() === 'prompt' ? d.accept(answer) : d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const apiOf = (page) => async (method, path, data, headers = {}) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return apiOf(page)
}
const stamp = String(Date.now() % 100000).padStart(5, '0')
const title = `推一推婴儿车${stamp}`
// a picture drawn in the page, different every run: the same picture again
// reads as copying (二手) and as a transfer shown twice (W83)
async function picture(page, seed, name) {
  const b64 = await page.evaluate((seed) => {
    const c = document.createElement('canvas'); c.width = 600; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = '#efe6d8'; g.fillRect(0, 0, 600, 600)
    for (let i = 0; i < 14; i++) { g.fillStyle = `hsl(${(seed * 31 + i * 47) % 360} 65% 55%)`; g.fillRect((seed * 11 + i * 83) % 520, (seed * 5 + i * 61) % 520, 80, 80) }
    g.fillStyle = '#222'; g.font = '40px sans-serif'; g.fillText(String(seed), 40, 560)
    return c.toDataURL('image/png').split(',')[1]
  }, seed)
  return { name, mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}

let undo = []
try {
  const admin = await open({ width: 1440, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const owner = await open({ width: 1440, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')

  // ---- the platform: 二手 open in the Philippines, Makati, the ads of 二手 on ----
  const makati = (await adminApi('GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
  expect(!!makati, true, 'Makati is a city of the plaza')
  if (makati.open !== 'on') await adminApi('PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
  const ph = (await adminApi('GET', '/admin/channels')).countries.find(c => c.code === 'PH')
  await adminApi('PUT', '/admin/channels/countries/PH', { market: 'open' })
  undo.push(() => adminApi('PUT', '/admin/channels/countries/PH', { market: ph?.market ?? 'view' }))
  const community = await adminApi('GET', '/admin/community/settings')
  await adminApi('PUT', '/admin/community/settings', { ...community, ai_on: false })
  undo.push(() => adminApi('PUT', '/admin/community/settings', community))
  const setup = await adminApi('GET', '/admin/tg/setup')
  const phOn = !!setup.countries.find(c => c.country === 'PH' || c.country_code === 'PH')?.enabled
  if (!setup.enabled) { await adminApi('PUT', '/admin/tg/setup', { enabled: true }); undo.push(() => adminApi('PUT', '/admin/tg/setup', { enabled: false })) }
  if (!phOn) { await adminApi('PUT', '/admin/tg/countries/PH', { enabled: true }); undo.push(() => adminApi('PUT', '/admin/tg/countries/PH', { enabled: false })) }
  await adminApi('PUT', '/admin/tg/countries/PH/channels/market', { enabled: true })
  undo.push(() => adminApi('PUT', '/admin/tg/countries/PH/channels/market', { enabled: false }))
  // the platform's account to transfer to (the service fee's, TG94)
  const acctTitle = `GCash 推广金 ${stamp}`
  const acct = (await adminApi('POST', '/admin/fees/pay-accounts', { country: 'PH', title: acctTitle, holder: 'Hippo Order Inc.', account_no: '0917 000 2468', active: true })).account
  undo.push(() => adminApi('POST', `/admin/fees/pay-accounts/${acct.id}`, { country: 'PH', title: acctTitle, holder: 'Hippo Order Inc.', account_no: '0917 000 2468', active: false }))
  step('the platform opens 二手 in the Philippines and its ads; an account to transfer to')

  // ---- the person: a finished order at the Makati store (one may list then) ----
  const bid = (await ownerApi('GET', '/stores/makati')).branch.id
  async function finish(no) {
    let o
    for (const scope of ['active', 'history']) {
      for (const x of (await ownerApi('GET', `/merchant/branches/${bid}/orders?scope=${scope}`)).orders) {
        if (x.public_no === no && (!o || x.id > o.id)) o = x
      }
    }
    expect(!!o, true, `order ${no} is on the desk`)
    o = await ownerApi('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
    for (const it of o.items.filter(i => i.needs_prep)) o = await ownerApi('POST', `/kitchen/items/${it.id}/ready`, {})
    o = await ownerApi('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
    await ownerApi('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
  }
  const seller = await open({ width: 390, height: 844 })
  await seller.goto(BASE + '/s/makati')
  await seller.waitForSelector('.item')
  await seller.click('.item:has-text("卤肉饭") .stepper button.fill')
  await seller.click('.cartbar .btn.primary')
  await customerLogin(seller, null, { pickup: true })
  await seller.fill('input[autocomplete=name]', '周小姐')
  await seller.locator('.bottombar .btn.primary').click()
  await seller.waitForURL('**/o/**')
  await seller.waitForSelector(tid('status'))
  await finish((await seller.locator(tid('order-no')).innerText()).trim())

  // ---- the pram, with where to meet, what it cost new, the month bought ----
  // through the mall and the plaza, as people do: the form takes the mall's place
  await seller.goto(BASE + '/')
  await seller.waitForSelector(tid('mall'))
  await toPlaza(seller)
  await seller.click(tid('plaza-ch-market'))
  await seller.waitForURL(u => u.pathname === '/market')
  await seller.click(tid('market-sell'))
  await seller.waitForURL(u => u.pathname === '/market/new')
  await seller.waitForSelector(`${tid('listing-gate')}, ${tid('listing-form')}`)
  if (await seller.locator(tid('listing-gate')).count()) {
    await seller.fill(tid('gate-nickname'), `小周${stamp}`)
    await seller.check(tid('gate-age'))
    await seller.check(tid('gate-rules'))
    await seller.click(tid('gate-go'))
  }
  await seller.waitForSelector(tid('listing-form'))
  await seller.setInputFiles(tid('listing-photo-input'), await picture(seller, Number(stamp), 'pram.png'))
  await seller.waitForSelector(tid('listing-photo') + ' img')
  await seller.fill(tid('listing-title'), title)
  await seller.click('[data-cat=baby]')
  await seller.click('[data-cond=light]')
  await seller.fill(tid('listing-price-input'), '800')
  await seller.fill(tid('listing-body-input'), '宝宝长大用不上了，轮子和刹车都好，可以折叠放进后备箱，送雨罩和蚊帐。')
  if (!(await seller.inputValue(tid('listing-area')))) await seller.click(tid('listing-here'))
  await seller.fill(tid('listing-area'), 'Legaspi Village')
  await seller.fill(tid('listing-meet'), 'Greenbelt 1 门口')
  await seller.fill(tid('listing-orig'), '2500')
  await seller.fill(tid('listing-bought'), '2025-03')
  await shot(seller, 'tg-boost-01-form')
  await seller.waitForSelector(tid('listing-publish') + ':not([disabled])')
  await seller.click(tid('listing-publish'))
  await seller.waitForURL(u => /^\/market\/\d+$/.test(u.pathname))
  const id = Number(new URL(seller.url()).pathname.split('/').pop())
  await seller.waitForSelector(tid('listing-own'))
  // a new seller's first listings are looked at first (§8.2): let it out
  const kase = sql(`SELECT id FROM moderation_cases WHERE target_kind = 'listing' AND target_id = ${id} AND status = 'open'`)
  if (kase) await adminApi('POST', `/admin/community/cases/${kase}/decide`, { decision: 'keep' })
  await seller.reload()
  await seller.waitForSelector(tid('listing-own'))
  expect(await seller.locator(tid('listing-status')).count(), 0, 'the pram is out')
  const was = await text(seller, tid('listing-was'))
  expect(/原价 ₱2,500/.test(was) && was.includes('2025-03'), true, `what it cost new and the month bought (${was})`)
  expect((await text(seller, 'body')).includes('见面：Greenbelt 1 门口'), true, 'where to meet')
  const me = sql(`SELECT customer_id FROM market_listings WHERE id = ${id}`)
  // 推一推 asks for an account a week old (TG75)
  sql(`UPDATE customers SET created_at = now() - interval '8 days' WHERE id = ${me}`)
  step(`the pram #${id} is listed with where to meet, ₱2,500 new and bought 2025-03`)

  // the others in the city: two nearer and newer, three further and older; the pram is third of six
  const other = sql(`INSERT INTO customers (phone, nickname) VALUES ('+6391700${stamp}9', '邻居${stamp}') RETURNING id`).split('\n')[0]
  const lay = (n, dlat, age) => sql(`INSERT INTO market_listings (customer_id, plaza_id, country_code, category, title, body, lang, condition, price, currency,
      free, haggle, deliver, deliver_note, photos, lat, lng, area, shown_lat, shown_lng, status, held, flags, same_key, expires_at, published_at, created_at)
    SELECT ${other}, plaza_id, country_code, category, '邻居的东西 ${stamp}-' || g, body, lang, condition, price, currency,
      free, haggle, deliver, deliver_note, photos, lat + ${dlat}, lng, area, shown_lat + ${dlat}, shown_lng, 'published', false, '{}', '',
      expires_at, now() - interval '${age}', now() - interval '${age}'
    FROM market_listings, generate_series(1, ${n}) g WHERE id = ${id}`)
  lay(2, 0, '0 seconds')
  lay(3, 0.02, '1 day') // about 2 km: in 附近's 5 km
  undo.push(async () => sql(`UPDATE market_listings SET status = 'deleted' WHERE customer_id = ${other}`))

  // ---- 我的推广: ₱100.00 by a transfer, waiting for the platform ----
  await seller.goto(BASE + '/me/promote')
  await seller.waitForSelector(tid('tb-wallet'))
  expect(/^₱0(\.00)?$/.test(await text(seller, tid('tb-available'))), true, 'nothing to begin with')
  await seller.click(tid('tb-topup'))
  await seller.waitForSelector(tid('tb-pay'))
  expect((await text(seller, tid('tb-pay-account'))).includes('0917 000 2468'), true, 'the platform\'s account to transfer to')
  await seller.click(`${tid('tb-pay-preset')}[data-amount="10000"]`)
  await seller.fill(tid('tb-pay-payer'), 'GCash 0917 555 0123')
  await seller.fill(tid('tb-pay-ref'), `R${stamp}`)
  await seller.setInputFiles(tid('tb-pay-photo'), await picture(seller, Number(stamp) + 7, 'transfer.png'))
  await seller.waitForSelector(tid('tb-pay-shot'))
  await shot(seller, 'tg-boost-02-topup')
  await seller.click(tid('tb-pay-submit'))
  await seller.waitForSelector(tid('tb-pay'), { state: 'detached' })
  await seller.waitForSelector(`${tid('tb-note')}:has-text("等平台确认")`)
  const waiting = seller.locator(tid('tb-topup-waiting'))
  await waiting.waitFor()
  expect((await text(seller, tid('tb-topup-waiting'))).includes('₱100'), true, 'the transfer waits for the platform')
  const topup = await waiting.getAttribute('data-id')
  // the platform: 个人推广金 → 确认充值, the account it came from, confirmed as said
  await admin.goto(BASE + '/admin/tgc?tab=topups')
  const prow = `${tid('atgc-topup')}[data-id="${topup}"]`
  await admin.waitForSelector(`${prow}[data-status=submitted]`)
  expect((await text(admin, prow)).includes('•••• 0123'), true, 'the account\'s last four')
  await admin.click(`${prow} ${tid('atgc-p-payer')}`)
  await admin.waitForSelector(`${prow} ${tid('atgc-p-payer-is')}:has-text("GCash 0917 555 0123")`)
  await admin.click(`${prow} ${tid('atgc-p-confirm')}`)
  await admin.waitForSelector(tid('atgc-p-sheet'))
  expect(await admin.inputValue(tid('atgc-p-amount')), '100', 'what they said, to begin with')
  await shot(admin, 'tg-boost-02b-confirm')
  await admin.click(tid('atgc-p-do'))
  await admin.waitForSelector(tid('atgc-p-sheet'), { state: 'detached' })
  await admin.waitForSelector(tid('atgc-notice'))
  await seller.reload()
  await seller.waitForSelector(tid('tb-wallet'))
  expect(/^₱100(\.00)?$/.test(await text(seller, tid('tb-available'))), true, 'confirmed: ₱100.00 to promote with')
  expect(await seller.locator(tid('tb-topup-waiting')).count(), 0, 'nothing waiting')
  await shot(seller, 'tg-boost-03-wallet')
  step('我的推广: ₱100.00 by a transfer with a screenshot waits for the platform; confirmed, ₱100.00 to promote with')

  // ---- 我的闲置 → 推一推: ₱20.00 a day for a day ----
  await seller.goto(BASE + '/me/listings')
  const row = `${tid('my-listing')}[data-id="${id}"]`
  await seller.waitForSelector(`${row} ${tid('boost-go')}`)
  await seller.click(`${row} ${tid('boost-go')}`)
  await seller.waitForURL(u => u.pathname === '/me/promote/boost' && u.searchParams.get('ref') === String(id))
  await seller.waitForSelector(tid('tb-b-preview'))
  expect((await text(seller, tid('tb-b-preview'))).includes(title), true, 'what people see')
  const score = Number(await seller.getAttribute(tid('tb-b-complete'), 'data-score'))
  // 1 picture 10, how worn 10, said 30 characters and more 15, where to meet 15, cost new 15: 65 (TG84)
  expect(score, 65, 'how complete')
  expect(await seller.locator(tid('tb-b-why')).count(), 0, `it may be promoted`)
  await seller.click(`${tid('tb-b-daily')}[data-daily="2000"]`)
  await seller.click(`${tid('tb-b-days')}[data-days="1"]`)
  expect((await text(seller, tid('tb-b-total'))).includes('₱20'), true, 'the most it takes')
  await shot(seller, 'tg-boost-04-boost')
  await seller.click(tid('tb-b-start'))
  await seller.waitForSelector(tid('tb-b-on'))
  await seller.waitForSelector(`${tid('tb-b-note')}:has-text("开始推了")`)
  undo.push(async () => {
    const on = sql(`SELECT id FROM tg_boosts WHERE customer_id = ${me} AND status = 'on'`)
    if (on) await apiOf(seller)('POST', `/customer/tg/boosts/${on}/stop`, {}).catch(() => {})
  })
  await seller.goto(BASE + '/me/listings')
  await seller.waitForSelector(`${row} ${tid('boost-on')}`)
  step('我的闲置 → 推一推: what people see, 65 complete, ₱20.00 a day for a day at the bid suggested; on')

  // ---- someone else in Makati, 附近 ----
  const buyer = await open({ width: 390, height: 844 }, { fn: (c) => { try { localStorage.setItem('plaza_city', String(c)) } catch {} }, arg: makati.id })
  // the list's order is the answer's: the cards go to the shorter of two columns
  const listed = buyer.waitForResponse(r => r.url().includes('/api/v1/market/listings?') && r.url().includes('ads=1'))
  await buyer.goto(BASE + '/market')
  const got = (await (await listed).json()).listings
  expect(got.map(l => l.id).indexOf(id), 1, `the ad is second (${got.map(l => l.id + (l.ad ? '*' : '')).join(' ')})`)
  expect(got.filter(l => l.ad).length, 1, 'one ad on the page')
  expect(got[1].ad.person, true, 'a person\'s own 推一推')
  const ad = `${tid('listing-item')}[data-id="${id}"]`
  await buyer.waitForSelector(`${ad}[data-ad="1"]`)
  expect(await buyer.locator(`${tid('listing-item')}[data-ad="1"]`).count(), 1, 'one ad card')
  expect(await buyer.locator(ad).count(), 1, 'the pram once on the page')
  expect((await text(buyer, `${ad} ${tid('listing-ad')}`)).replace(/\s/g, ''), '广告i', 'the card says 广告 ⓘ')
  await buyer.click(`${ad} ${tid('listing-ad')}`)
  await buyer.waitForSelector(`${tid('mall-ad-why')}:has-text("发布的人自己付费")`)
  expect(await buyer.locator(tid('mall-ad-report-listing')).count(), 1, 'report the listing on its page')
  expect(new URL(buyer.url()).pathname, '/market', 'the ⓘ does not open the listing')
  await shot(buyer, 'tg-boost-05-why')
  await buyer.click(tid('mall-ad-why-ok'))
  await buyer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await buyer.waitForTimeout(1300) // seen: half on the screen for a second
  const click = buyer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await buyer.click(`${ad} .ttl`)
  expect((await click).status(), 200, 'the open is booked')
  await buyer.waitForSelector(`${tid('listing-detail')}[data-id="${id}"]`)
  const booked = sql(`SELECT count(*) || ' ' || coalesce(max(price), 0) || ' ' || bool_or(charged) FROM tgc_clicks WHERE target_kind = 'market' AND target_id = ${id}`)
  expect(booked, '1 50 true', 'one click, charged the floor: nobody next')
  step('someone else in Makati sees the pram second by 附近, marked 广告 ⓘ, paid by who posted it; the open is charged ₱0.50')

  // ---- 我的推广: the click, the plan on ----
  await seller.goto(BASE + '/me/promote')
  await seller.waitForSelector(`${tid('tb-boost')}[data-status=on]`)
  expect((await text(seller, tid('tb-boost'))).includes(title), true, 'the plan of the pram')
  await seller.click(`${tid('tb-tabs')} [data-tab=clicks]`)
  await seller.waitForSelector(tid('tb-click'))
  expect(await seller.locator(`${tid('tb-click')}[data-charged="1"]`).count(), 1, 'one paid click')
  expect((await text(seller, tid('tb-click'))).includes('₱0.50'), true, 'at the floor')
  await shot(seller, 'tg-boost-06-clicks')
  step('我的推广 lists the click at ₱0.50 and the plan on')

  // ---- the appeal: the platform gives the click back ----
  answer = '是我自己的另一个手机点的'
  await seller.click(`${tid('tb-click')} ${tid('tb-click-appeal-go')}`)
  await seller.waitForSelector(`${tid('tb-click')} ${tid('tb-click-appeal')}`)
  await admin.goto(BASE + `/admin/tgc?tab=boosts`)
  const brow = `${tid('atgcb-boost')}[data-customer="${me}"][data-status=on]`
  await admin.waitForSelector(brow)
  expect((await text(admin, brow)).includes(title), true, 'the platform sees the plan')
  await admin.click(`${brow} ${tid('atgcb-b-clicks')}`)
  await admin.waitForSelector(`${tid('atgcb-click')}[data-charged="1"]`)
  expect((await text(admin, tid('atgcb-click'))).includes('1.10'), true, 'the click with its quality')
  await admin.click(tid('atgc-tab-appeals'))
  const arow = tid('atgcb-appeal')
  await admin.waitForSelector(`${arow}[data-status=asked]:has-text("另一个手机")`)
  await shot(admin, 'tg-boost-07-appeal')
  answer = '核实了，退给你'
  await admin.click(`${arow}:has-text("另一个手机") ${tid('atgcb-a-ok')}`)
  await admin.waitForSelector(tid('atgcb-notice'))
  await admin.click(`${tid('atgcb-a-st-backed')}`)
  await admin.waitForSelector(`${arow}[data-status=backed]:has-text("另一个手机")`)
  await admin.goto(BASE + '/admin/tgc')
  await admin.fill(tid('atgc-q'), sql(`SELECT right(phone, 7) FROM customers WHERE id = ${me}`))
  await admin.click(tid('atgc-go'))
  const wrow = `${tid('atgc-wallet')}[data-customer="${me}"]`
  await admin.waitForSelector(wrow)
  expect(/₱100(\.00)?$/.test(await text(admin, `${wrow} ${tid('atgc-available')}`)), true, 'the platform sees ₱100.00 again')
  await seller.reload()
  await seller.waitForSelector(tid('tb-click'))
  expect((await text(seller, tid('tb-click'))).includes('核实了'), true, 'the answer, on the click')
  expect(/^₱100(\.00)?$/.test(await text(seller, tid('tb-available'))), true, 'the ₱0.50 is back')
  step('the click is appealed; the platform finds the plan and the click, accepts it and the ₱0.50 is back')

  // ---- 月账单 (第三批下): the book adds up, the click taken and given back ----
  await seller.click(`${tid('tb-tabs')} [data-tab=bill]`)
  await seller.waitForSelector(tid('tb-bill-book'))
  expect(/^₱0(\.00)?$/.test(await text(seller, tid('tb-bill-before'))), true, 'the month began with nothing')
  expect(/\+\u2060?₱100(\.00)?$/.test(await text(seller, `${tid('tb-bill-book')} [data-line=paid]`)), true, 'the top-up in the book')
  expect(/^₱100(\.00)?$/.test(await text(seller, tid('tb-bill-after'))), true, 'and ₱100.00 now')
  await seller.waitForSelector(tid('tb-bill-row'))
  expect(await seller.locator(tid('tb-bill-row')).count(), 1, 'a row: today, the pram')
  expect((await text(seller, tid('tb-bill-row'))).includes(title), true, 'the row is the pram\'s')
  expect(/点击 1 · 收费 1 ₱0(\.00)? 收了 ₱0\.50 · 退回 ₱0\.50$/.test(await text(seller, tid('tb-bill-row'))), true, 'one click charged ₱0.50, given back: nothing spent')
  expect(/^₱0(\.00)?$/.test(await text(seller, tid('tb-bill-spent'))), true, 'nothing spent this month')
  await shot(seller, 'tg-boost-08-bill')
  await admin.click(`${wrow} ${tid('atgc-bill-open')}`)
  await admin.waitForSelector(tid('atgc-bill-row'))
  expect((await text(admin, tid('atgc-bill-book'))).includes('充值 +₱100'), true, 'the platform reads the same book')
  expect(/^₱0(\.00)?$/.test(await text(admin, tid('atgc-bill-spent'))), true, 'and nothing spent')
  step('月账单: began at ₱0.00, the ₱100.00 top-up, ₱100.00 now; the click taken and given back, nothing spent; the platform reads the same')

  // ---- it stops ----
  await seller.goto(BASE + `/me/promote/boost?kind=market&ref=${id}`)
  await seller.waitForSelector(tid('tb-b-stop'))
  await seller.click(tid('tb-b-stop'))
  await seller.waitForSelector(`${tid('tb-b-note')}:has-text("已停")`)
  expect(await seller.locator(tid('tb-b-on')).count(), 0, 'stopped')
  step('the plan stops')

  for (const f of undo.reverse()) await f()
  undo = []
  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_boost: all good')
} catch (e) {
  console.error(e)
  for (const f of undo.reverse()) await Promise.resolve().then(f).catch(() => {})
  process.exitCode = 1
} finally {
  await browser.close()
}
})()
