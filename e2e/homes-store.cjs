// 房产中介的门店 in a real browser (docs/HOMES_DESIGN.md §23.4, the second
// batch's first part): an agent signs up from the homes channel as 房产中介
// (no goods, no industry), lands on the slim back office's homes guide at
// 2/6, writes the PRC numbers of the store and of themselves on 房源 (the
// guide's next step), lists a shop for rent through the customers' own form
// (商铺写字楼 · 商铺 · 出租, 临街 and 可做餐饮, ₱80,000 a month with one
// month of agent fee) and the platform lets its first one out from its case.
// A customer finds it in 商铺写字楼, sees the store and its numbers on it, asks
// 还在吗; the store sees the conversation on 房源会话, answers, and the
// customer reads the answer. The store's page lists its homes. The store
// sends the owner's mandate for it and the platform lets it through; the
// platform finds the store's number in PRC's list (§23.10): the home says
// 委托已核验 and 执照已核对. The platform
// stops the store's homes for 7 days from its 房屋 page: the home is gone for
// the customer, the store sees why and lists none; the platform lets it list
// again, what was taken off staying off.
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-store.cjs
//   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { patientReads } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation: MAKATI, permissions: ['geolocation'] })
  await patientReads(ctx)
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
const tap = async (loc) => { await loc.evaluate(e => e.scrollIntoView({ block: 'center' })); await loc.click() }
const local = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), local())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
}
// a picture drawn in the page, different every run and every n
async function picture(page, n, name = 'shop.png') {
  const b64 = await page.evaluate(([seed, k]) => {
    const c = document.createElement('canvas'); c.width = 800; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = `hsl(${(seed + k * 89) % 360} 25% 86%)`; g.fillRect(0, 0, 800, 600)
    for (let i = 0; i < 14; i++) { g.fillStyle = `hsl(${(seed * 37 + k * 19 + i * 53) % 360} 55% 48%)`; g.fillRect((seed * 7 + k * 31 + i * 79) % 700, (seed * 3 + k * 23 + i * 67) % 500, 100, 70) }
    return c.toDataURL('image/png').split(',')[1]
  }, [stamp, n])
  return { name, mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}
async function toMakati(page, id) {
  await page.waitForSelector(tid('homes-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=homes-list]') || document.querySelector('[data-testid=homes-none]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('homes-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.waitForSelector(tid('homes-list'), { state: 'attached' })
}

// ---- the platform: Makati's plaza and the Philippines' homes open ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = (plazas.plazas ?? plazas).find(p => /makati/i.test(p.slug ?? p.name))
expect(makati, 'Makati is a plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
const countries = await api(admin, 'GET', '/admin/community/homes-countries')
const ph = (countries.countries ?? countries).find(c => c.code === 'PH')
expect(ph && ph.agent_no_required, 'the Philippines ask an agent for their PRC numbers')
if (ph.mode !== 'open') await api(admin, 'PUT', '/admin/community/homes-countries', { ...ph, mode: 'open' })

// ---- an agent signs up from the homes channel: 房产中介, nothing sold ----
const ag = await open({ width: 1280, height: 900 })
await ag.goto(BASE + '/signup?from=homes')
await ag.waitForSelector(tid('signup') + '[data-step="1"]')
await ag.fill(tid('su-phone'), '+63' + local())
await ag.locator(tid('su-phone')).blur()
await ag.click(tid('su-send'))
await ag.waitForSelector(tid('su-sent'))
await ag.fill(tid('su-password'), 'password1')
await ag.fill(tid('su-name'), '陈经纪')
await ag.check(tid('su-agree'))
await ag.click(tid('su-next'))
await ag.waitForSelector(tid('signup') + '[data-step="2"]')
const storeName = `安居地产 ${stamp}`
await ag.fill(tid('su-store'), storeName)
expect(await ag.locator(tid('su-mode-homes') + '[aria-checked=true]').count() === 1, 'from the homes channel 房产中介 is ticked')
expect(await ag.locator(tid('su-mode-delivery') + '[aria-checked=true]').count() === 0, 'and nothing sold')
await shot(ag, 'hstore-01-signup')
await ag.click(tid('su-next'))
await ag.waitForSelector(tid('signup') + '[data-step="3"]')
await ag.waitForSelector(tid('su-hm-public'))
await ag.click(tid('su-place'))
await ag.waitForSelector(tid('picker'))
await ag.click(tid('pin-confirm') + ':not([disabled])')
await ag.waitForSelector(tid('picker'), { state: 'detached' })
// a sign-up sent within 3 seconds of opening the page is a robot's
await ag.waitForTimeout(3000)
await ag.click(tid('su-create'))
await ag.waitForURL(u => u.pathname === '/merchant/start')
await ag.waitForSelector(tid('homes-only-bar'))
await ag.locator(tid('start-progress'), { hasText: '2/6' }).waitFor()
expect(await ag.locator(tid('start-step') + '.open').getAttribute('data-step') === 'house_no', 'the PRC numbers are next')
const bid = await ag.evaluate(() => Number(localStorage.getItem('branch_id') || 0))
expect(bid > 0, 'the store is chosen')
await shot(ag, 'hstore-02-guide')
await ag.goto(BASE + '/merchant/menu')
await ag.waitForURL(u => u.pathname === '/merchant/start')
step('an agent signs up from the homes channel as 房产中介 with nothing sold; the slim back office opens its homes guide at 2/6, the PRC numbers next')

// ---- the numbers: the store's and the agent's own, on 房源 ----
await ag.click(tid('start-go-house_no'))
await ag.waitForURL(u => u.pathname === '/merchant/homes' && u.searchParams.get('lic') === '1')
const lic = ag.locator(tid('store-homes-lic'))
await lic.waitFor()
const brandNo = `REB-${stamp}`, agentNo = `PRC-${stamp}`
await lic.locator(tid('store-lic-brand')).first().locator(tid('store-lic-edit')).click()
await lic.locator(tid('store-lic-input')).fill(brandNo)
await lic.locator(tid('store-lic-save')).click()
await lic.locator(tid('store-lic-brand'), { hasText: brandNo }).waitFor()
await lic.locator(tid('store-lic-agent')).first().locator(tid('store-lic-edit')).click()
await lic.locator(tid('store-lic-input')).fill(agentNo)
await lic.locator(tid('store-lic-save')).click()
await lic.locator(tid('store-lic-agent'), { hasText: agentNo }).waitFor()
await ag.waitForSelector(tid('store-homes-empty'))
await shot(ag, 'hstore-03-licenses')
step(`房源 takes the store's PRC REB number and the agent's own (${brandNo}, ${agentNo})`)

// ---- a shop for rent, through the customers' own form ----
await ag.click(tid('store-home-new'))
await ag.waitForURL(u => u.pathname === '/merchant/homes/new')
await ag.waitForSelector(`${tid('home-form')}[data-step="1"]`)
await ag.waitForSelector(tid('home-f-who'))
await ag.click(tid('home-f-biz'))
await ag.check(`${tid('home-f-kind')}[data-kind=shop]`)
await ag.check(`${tid('home-f-biz-deal')}[data-biz=rent]`)
expect(await ag.isChecked(`${tid('home-f-role')}[data-role=agent]`), 'an agent\'s store lists as 中介')
expect(!(await ag.locator(tid('home-f-no-missing')).count()), 'both numbers are there')
await shot(ag, 'hstore-04-form-who')
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="2"]`)
await ag.setInputFiles(tid('home-f-photo'), [await picture(ag, 1), await picture(ag, 2), await picture(ag, 3)])
await ag.waitForFunction(() => document.querySelectorAll('[data-testid=home-f-photos] .ph img').length === 3)
await ag.waitForSelector(`${tid('home-f-next')}:not([disabled])`)
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="3"]`)
await ag.click(tid('home-f-pick'))
await ag.click(tid('pin-confirm') + ':not([disabled])')
await ag.fill(tid('home-f-building'), `Legaspi Arcade ${stamp}`)
await ag.fill(tid('home-f-area'), 'Makati')
await ag.fill(tid('home-f-size'), '65')
expect(!(await ag.locator(tid('home-f-beds')).count()), 'a shop has no bedrooms')
await ag.selectOption(tid('home-f-frontage'), 'yes')
await ag.selectOption(tid('home-f-food'), 'yes')
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await ag.fill(tid('home-f-price'), '80000')
await ag.selectOption(tid('home-f-agent-fee-how'), 'months')
await ag.fill(tid('home-f-agent-fee-n'), '1')
const title = `Legaspi 临街铺面 可做餐饮 ${stamp}`
await ag.fill(tid('home-f-title'), title)
await ag.fill(tid('home-f-intro'), '一楼临街，门口有停车位，原来是咖啡店，排烟管道都在。')
await ag.fill(tid('home-f-phone'), '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'))
await shot(ag, 'hstore-05-form-price')
await ag.click(tid('home-f-publish'))
await ag.waitForURL(u => u.pathname === '/merchant/homes')
await ag.waitForSelector(tid('store-homes-note'))
const row = ag.locator(tid('store-home'), { hasText: title })
await row.waitFor()
const code = await row.getAttribute('data-code')
expect(/^[A-Z0-9]{8}$/.test(code), 'its code: ' + code)
expect(await row.getAttribute('data-status') === 'pending', 'a new store\'s first homes wait for the platform')
await shot(ag, 'hstore-06-list')
step(`the customers' own form lists a shop: 商铺写字楼 · 商铺 · 出租, 临街 and 可做餐饮, ₱80,000 a month with a month of agent fee; ${code} waits for the platform`)

const pending = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${code}`)).homes.find(h => h.code === code)
expect(pending && pending.case_id && pending.branch_id === bid, `${code} waits with a case, the store's`)
await api(admin, 'POST', `/admin/community/cases/${pending.case_id}/decide`, { decision: 'keep' })
await ag.reload()
await ag.click(`${tid('store-homes-tab')}[data-tab=live]`)
await ag.waitForSelector(`${tid('store-home')}[data-code="${code}"][data-status=published]`)
await ag.goto(BASE + '/merchant/start')
await ag.locator(tid('start-progress'), { hasText: '4/6' }).waitFor()
step('the platform lets it out from its case; the guide is at 4/6')

// ---- a customer finds it in 商铺写字楼 and asks ----
const cu = await open()
await cu.goto(BASE + '/homes/biz')
await toMakati(cu, makati.id)
const card = cu.locator(`${tid('homes-list')} ${tid('home-card')}[data-code="${code}"]`)
await card.waitFor()
const marks = await card.locator('.hc-tags').innerText()
expect(marks.includes('临街') && marks.includes('可做餐饮') && marks.includes('能说中文') && !/家具|能住|房东/.test(marks), 'a shop\'s marks: ' + marks)
await shot(cu, 'hstore-07-biz-list')
await tap(card)
await cu.waitForURL(u => u.pathname === `/homes/${code}`)
await cu.waitForSelector(`${tid('home-page')}[data-phase=open]`)
expect((await cu.innerText(tid('home-biz'))).includes('出租'), 'a shop for rent')
const lister = await cu.innerText(tid('home-lister'))
expect(lister.includes(storeName) && lister.includes('陈经纪'), 'the store and its agent on it')
const nos = await cu.innerText(tid('home-license'))
expect(nos.includes(brandNo) && nos.includes(agentNo), 'the numbers to look up')
await shot(cu, 'hstore-08-page')
await tap(cu.locator(tid('home-quick')).first())
await signIn(cu)
await cu.waitForURL(u => u.pathname === `/homes/${code}`)
await tap(cu.locator(tid('home-quick')).first())
await cu.waitForURL(u => /^\/me\/deals\/\d+$/.test(u.pathname))
await cu.waitForSelector(`${tid('ldeal-pin')}[data-kind=house]`)
step('a customer finds it in 商铺写字楼 with the store, its agent and their PRC numbers on it, and asks from its page')

// ---- the store answers on 房源会话 ----
await ag.goto(BASE + '/merchant/homes')
await ag.waitForSelector(`${tid('store-home')}[data-code="${code}"] ${tid('store-home-unread')}`)
await ag.click(tid('store-homes-talks'))
await ag.waitForURL(u => u.pathname === '/merchant/homes/talks')
const talk = ag.locator(`${tid('store-talk')}[data-unread]`).first()
await talk.waitFor()
await talk.click()
await ag.waitForSelector(tid('store-talk-home'))
expect((await ag.innerText(tid('store-talk-home'))).includes(title), 'the home it is about')
const answer = `还在的，这周六下午可以来看铺 ${stamp}`
await ag.fill(tid('deal-input'), answer)
await ag.click(tid('deal-send'))
await ag.getByText(answer).first().waitFor()
await shot(ag, 'hstore-09-talks')
await cu.getByText(answer).first().waitFor({ timeout: 20000 })
await shot(cu, 'hstore-10-answer')
step('the store sees the conversation on 房源会话 with its home, answers, and the customer reads it')

// ---- the store's page lists its homes ----
const slug = await ag.evaluate(async b => {
  const r = await fetch(`/api/v1/merchant/branches/${b}/onboarding`, { headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff' } })
  return (await r.json()).prep.slug
}, bid)
expect(!!slug, 'the store has its page')
await cu.goto(BASE + '/s/' + slug)
await cu.waitForSelector(tid('homes-only-store'))
await cu.locator(`${tid('homes-only-store')} ${tid('home-card')}[data-code="${code}"]`).waitFor()
expect((await cu.innerText(tid('homes-only-no'))).includes(brandNo), 'its PRC REB number')
await shot(cu, 'hstore-11-store-page')
step('the store\'s page is its homes, with its number')

// ---- 委托已核验: the store sends the owner's mandate (docs §23.10) ----
await ag.goto(BASE + '/merchant/homes')
await ag.click(`${tid('store-homes-tab')}[data-tab=live]`)
const checkOp = ag.locator(`${tid('store-home')}[data-code="${code}"] ${tid('store-home-check')}`)
await checkOp.waitFor()
expect(await checkOp.getAttribute('data-check') === 'none', 'nothing sent yet')
await checkOp.click()
await ag.waitForURL(u => u.pathname === `/merchant/homes/${code}/check`)
await ag.waitForSelector(tid('hc-form'))
const kinds = await ag.locator(`${tid('hc-form')} .hk-kind`).evaluateAll(es => es.map(e => e.getAttribute('data-kind')))
expect(kinds.join() === 'title,mandate', 'a store sends a title or a mandate: ' + kinds)
await ag.check(`${tid('hc-form')} .hk-kind[data-kind=mandate] input`)
await ag.setInputFiles(tid('hc-file'), [await picture(ag, 31, 'mandate.png')])
await ag.waitForFunction(() => document.querySelectorAll('[data-testid=hc-photo] img').length === 1)
await ag.fill(tid('hc-note'), '业主签的独家委托书')
await ag.click(tid('hc-send'))
await ag.waitForSelector(`${tid('hc-state')}[data-status=pending]`)
await shot(ag, 'hstore-12-check')
const asked = (await api(admin, 'GET', '/admin/community/homes-checks?status=pending')).checks.find(c => c.code === code)
expect(asked && asked.kind === 'mandate' && asked.branch_id === bid && asked.files.length === 1, 'the platform has the mandate, the store\'s')
await api(admin, 'POST', `/admin/community/homes-checks/${asked.id}/decide`, { ok: true })
step('the store sends the owner\'s mandate from 房源; the platform lets it through')

// ---- 执照已核对: the platform finds the store's number in PRC's list ----
await admin.goto(BASE + '/admin/community/homes?tab=licenses')
await admin.waitForSelector(tid('cyh-licenses'))
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-licenses?') && r.url().includes(encodeURIComponent(brandNo))), admin.fill(tid('cyl-q'), brandNo)])
const licRow = admin.locator(`${tid('cyl-row')}[data-of=brand]`, { hasText: brandNo })
await licRow.waitFor()
expect((await licRow.innerText()).includes(storeName), 'the number and its store')
await shot(admin, 'hstore-13-licenses')
await Promise.all([admin.waitForResponse(r => /\/homes-licenses\/\d+\/check$/.test(r.url()) && r.ok()), licRow.locator(tid('cyl-check')).click()])
await admin.uncheck(tid('cyl-todo'))
await admin.locator(`${tid('cyl-row')}[data-of=brand][data-fresh=true]`, { hasText: brandNo }).waitFor()
await cu.goto(BASE + `/homes/${code}`)
await cu.waitForSelector(`${tid('home-page')}[data-phase=open]`)
const hm = await cu.innerText(tid('home-marks'))
expect(hm.includes('委托已核验') && hm.includes('执照已核对'), 'the home\'s marks: ' + hm)
const nos2 = cu.locator(`${tid('home-license')} p`, { hasText: brandNo })
expect((await nos2.innerText()).includes('平台核对过'), 'the store\'s number says it was checked')
await shot(cu, 'hstore-14-marks')
step('the platform finds the store\'s number in PRC\'s list from 执照核对; the home says 委托已核验 and 执照已核对')

// ---- the platform stops the store's homes for 7 days ----
await admin.goto(BASE + `/admin/community/homes?store=${bid}`)
await admin.waitForSelector(tid('cyh-store'))
await admin.locator(tid('cyh-store'), { hasText: storeName }).waitFor()
await admin.selectOption(tid('cyh-store-days'), '7')
await admin.selectOption(tid('cyh-store-rule'), { index: 1 })
await admin.click(tid('cyh-store-off'))
await admin.waitForFunction(() => /已停用/.test(document.body.innerText))
await shot(admin, 'hstore-15-admin-off')
await cu.goto(BASE + `/homes/${code}`)
await cu.waitForSelector(tid('home-error'))
await ag.goto(BASE + '/merchant/homes')
await ag.waitForSelector(tid('store-homes-off'))
expect(!(await ag.locator(tid('store-home-new')).count()), 'no new homes while stopped')
await shot(ag, 'hstore-16-stopped')
step('the platform stops the store\'s homes for 7 days: gone for the customer, the store sees why and lists none')

await admin.click(tid('cyh-store-on'))
await admin.waitForFunction(() => /已恢复/.test(document.body.innerText))
await Promise.all([ag.waitForResponse(r => r.url().endsWith(`/branches/${bid}/homes/actions`) && r.ok()), ag.reload()])
await ag.waitForSelector(tid('store-home-new'))
expect(!(await ag.locator(tid('store-homes-off')).count()), 'no longer stopped')
await ag.click(`${tid('store-homes-tab')}[data-tab=ended]`)
await ag.waitForSelector(`${tid('store-home')}[data-code="${code}"][data-phase=off]`)
step('the platform lets the store list again; what was taken off stays off')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('homes-store: all good')
})().catch(e => { console.error(e); process.exit(1) })
