// 黄页 kept up in a real browser (docs/YELLOW_PAGES_DESIGN.md §22.4, the
// second batch's second part): three neighbours say a removals company in
// Makati has closed (one from 报错 on its page) and one gives a better
// address; the entry hangs the yellow bar for everyone and the platform's
// 有人报错 tab lists it; its lister finds it on 我的黄页, takes the address in
// with one tap and says 还在营业, and the bar is gone. The owner of a repair
// shop a neighbour listed claims it with the code texted to its number; one
// whose private number it is says so (the number is held at once) and the
// platform's 号码投诉 tab takes it off. A restaurant listed with a landline
// is claimed with photos sent to 平台客服 and the platform's 认领申请 tab lets
// it go to them. The demo store's own entry, said closed by three, shows a
// number on 市场营销 → 黄页 and its 还在营业 takes the bar away.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/yp-upkeep.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('yp-upkeep.cjs moves a code a minute back: it needs DATABASE_URL')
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
const digits7 = () => String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': `e2e-${Date.now()}-${Math.random()}` } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// a customer signed in, in the community under a name
async function customer(name) {
  const page = await open()
  await page.goto(BASE + '/account/login?next=/me')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  await api(page, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}` })
  return page
}
const at = (d) => [MAKATI.latitude + d, MAKATI.longitude]
async function list(page, entry) {
  const e = await api(page, 'POST', '/customer/yp', { place_mode: 'shop', hours: { mode: '24h' }, notes_ok: true, not_same: true, ...entry })
  // a new account's waits for the platform
  const r = await api(admin, 'GET', `/admin/community/yp?tab=review&q=${e.code}&country=&offset=0`)
  const w = r.entries.find(x => x.code === e.code)
  if (w?.case_id) await api(admin, 'POST', `/admin/community/cases/${w.case_id}/decide`, { decision: 'keep' })
  return e.code
}
const visit = async (p, code) => {
  await p.goto(`${BASE}/directory/${code}`)
  await p.waitForSelector(`${tid('yp-entry')}[data-state]`)
}

// ---- the platform: Makati's plaza open, the directory open in the Philippines ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const makati = (await api(admin, 'GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })

const lin = await customer('林老板')
const wu = await customer('小吴')
const zhou = await customer('周师傅')
const qian = await customer('钱姐')
const movers = await list(lin, { kind: 'business', own: true, category: 'movers', name: `林记搬家 ${stamp}`, phones: [`+63917${digits7()}`], address: 'Jupiter St 12, Makati', at: at(0.002) })
const zhouNumber = `+63918${digits7()}`
const repair = await list(lin, { kind: 'business', own: false, category: 'appliance-repair', name: `老周家电维修 ${stamp}`, phones: [zhouNumber], address: 'Pasong Tamo 8, Makati', at: at(-0.003) })
const noodles = await list(wu, { kind: 'business', own: false, category: 'chinese-restaurant', name: `钱记面馆 ${stamp}`, phones: [`+6328${digits7()}`], address: 'Kalayaan Ave 30, Makati', at: at(0.004) })
step(`林老板 lists her removals company ${movers} and a repair shop ${repair}; 小吴 a restaurant with a landline ${noodles}`)

// ---- three say it has closed, one a better address: the yellow bar ----
await visit(wu, movers)
await wu.click(tid('yp-menu'))
await wu.click(tid('yp-flag'))
await wu.waitForSelector(tid('yp-flag-sheet'))
await wu.click(`${tid('yp-flag-sheet')} [data-reason=closed]`)
await shot(wu, 'yp-up-01-flag')
await wu.click(tid('yp-flag-go'))
await wu.waitForSelector(tid('yp-note'))
expect(!(await wu.locator(tid('yp-bar')).count()), 'one says it: no bar yet')
for (const p of [zhou, qian]) await api(p, 'POST', `/yp/entries/${movers}/flag`, { reason: 'closed' })
await api(wu, 'POST', `/yp/entries/${movers}/flag`, { reason: 'wrong_address', address: 'Jupiter St 18, Makati', note: '搬到隔壁楼了' })
await wu.reload()
await wu.waitForSelector(`${tid('yp-bar')}[data-bar=closed]`)
await shot(wu, 'yp-up-02-bar')
await admin.goto(BASE + '/admin/community/yp')
await admin.click(tid('cyy-t-flagged'))
await admin.locator(`${tid('cyy-row')}[data-code="${movers}"]`).waitFor()
step('小吴 says it has closed from 报错, two more say so and he gives a better address: everyone sees the yellow bar; the platform\'s 有人报错 tab lists it')

// ---- its lister takes the address in and says 还在营业 ----
await lin.goto(BASE + '/me/directory')
const row = lin.locator(`${tid('yp-mine-row')}[data-code="${movers}"]`)
await row.locator(tid('yp-mine-still')).waitFor()
await row.locator(tid('yp-mine-flags')).waitFor()
await shot(lin, 'yp-up-03-mine')
await row.locator(tid('yp-mine-flags')).click()
await lin.waitForSelector(`${tid('yp-keep-bar')}[data-bar=closed]`)
const fix = lin.locator(`${tid('yp-keep-flag')}[data-reason=wrong_address]`)
await fix.waitFor()
expect((await fix.innerText()).includes('Jupiter St 18'), 'the better address')
expect(!(await lin.innerText(tid('yp-keep'))).includes('小吴'), 'never who said it')
await shot(lin, 'yp-up-04-keep')
await fix.locator(tid('yp-adopt')).click()
await lin.locator(`${tid('yp-keep-flag')}[data-reason=wrong_address]`).waitFor({ state: 'detached' })
await lin.click(tid('yp-still'))
await lin.waitForSelector(tid('yp-keep'), { state: 'detached' })
await lin.waitForSelector(tid('yp-note'))
expect((await lin.innerText(tid('yp-entry'))).includes('Jupiter St 18'), 'the address taken in')
await wu.reload()
await wu.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
expect(!(await wu.locator(tid('yp-bar')).count()), 'the bar is gone')
step('林老板 finds it on 我的黄页, takes the address in with one tap (never who said it) and says 还在营业: the bar is gone')

// ---- the repair shop's owner claims it with the code texted to its number ----
await visit(zhou, repair)
await zhou.click(tid('yp-claim'))
await zhou.waitForSelector(`${tid('yp-claim-sheet')}[data-mode=code]`)
await zhou.click(`${tid('yp-claim-sheet')} [data-role=owner]`)
await zhou.click(tid('yp-claim-go'))
await zhou.waitForFunction(() => document.querySelector('[data-testid=yp-claim-code]')?.value?.length === 6) // OTP_DEV_ECHO
await shot(zhou, 'yp-up-05-claim')
await zhou.click(tid('yp-claim-go'))
await zhou.waitForSelector(tid('yp-claim-sheet'), { state: 'detached' })
await zhou.waitForSelector(tid('yp-mine-bar'))
expect(!(await zhou.locator(tid('yp-claim-card')).count()), 'theirs now')
step(`周师傅 claims ${repair} with the code texted to its number and keeps it now`)

// ---- one whose private number it is: held at once, the platform takes it off ----
sql(`UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone = '${zhouNumber}'`)
await visit(qian, repair)
await qian.click(tid('yp-menu'))
await qian.click(tid('yp-my-number'))
await qian.waitForSelector(tid('yp-number-sheet'))
await qian.click(tid('yp-number-go'))
await qian.waitForFunction(() => document.querySelector('[data-testid=yp-number-code]')?.value?.length === 6)
await qian.click(tid('yp-number-go'))
await qian.waitForSelector(tid('yp-number-sheet'), { state: 'detached' })
await qian.waitForSelector(tid('yp-numbers-held'))
await shot(qian, 'yp-up-06-held')
await admin.click(tid('cyy-t-numbers'))
const complaint = admin.locator(`${tid('cyy-number')}[data-code="${repair}"]`)
await complaint.waitFor()
await shot(admin, 'yp-up-07-admin-numbers')
await complaint.locator(tid('cyy-number-why')).fill('号码主人收到了验证码')
await complaint.locator(tid('cyy-number-off')).click()
await admin.locator(`${tid('cyy-number')}[data-code="${repair}"]`).waitFor({ state: 'detached' })
await qian.reload()
await qian.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
expect(!(await qian.locator(tid('yp-numbers-held')).count()), 'no longer held')
expect(!(await api(qian, 'GET', `/yp/entries/${repair}`)).phones, 'its number taken off')
step('钱姐 says its number is her private one (held at once); the platform\'s 号码投诉 tab takes it off')

// ---- a restaurant with a landline: claimed with photos sent to 平台客服 ----
await visit(qian, noodles)
await qian.click(tid('yp-claim'))
await qian.waitForSelector(`${tid('yp-claim-sheet')}[data-mode=code]`)
expect(await qian.isDisabled(tid('yp-claim-go')), 'a landline takes no texts')
await qian.click(tid('yp-claim-photos'))
await qian.waitForSelector(`${tid('yp-claim-sheet')}[data-mode=photos]`)
await qian.fill(tid('yp-claim-phone'), `0917 ${digits7()}`)
await qian.fill(tid('yp-claim-note'), '营业执照和门头照片发给客服了')
await qian.click(tid('yp-claim-ask'))
await qian.waitForSelector(tid('yp-claim-asked'))
expect(await qian.getAttribute(tid('yp-claim-support'), 'href') === '/me/support/chat', 'photos go to 平台客服')
await shot(qian, 'yp-up-08-photos')
await qian.click(`${tid('yp-claim-sheet')} button.btn:not(.primary)`)
await qian.waitForSelector(tid('yp-asked'))
await admin.click(tid('cyy-t-claims'))
const claim = admin.locator(`${tid('cyy-claim')}[data-code="${noodles}"]`)
await claim.waitFor()
expect((await claim.locator(tid('cyy-claim-support')).getAttribute('href')).startsWith('/admin/support?party=c_'), 'the photos in 平台客服')
await shot(admin, 'yp-up-09-admin-claims')
await claim.locator(tid('cyy-claim-ok')).click()
await admin.locator(`${tid('cyy-claim')}[data-code="${noodles}"]`).waitFor({ state: 'detached' })
await visit(qian, noodles)
await qian.waitForSelector(tid('yp-mine-bar'))
step(`钱姐 claims ${noodles} (a landline) with photos for 平台客服; the platform's 认领申请 tab lets it go to her`)

// ---- the demo store's own entry, said closed by three ----
const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const own = (await api(owner, 'GET', `/merchant/branches/${bid}/yp`)).entries.find(e => e.auto)
expect(own, 'the store\'s own entry')
for (const p of [wu, zhou, lin]) await api(p, 'POST', `/yp/entries/${own.code}/flag`, { reason: 'closed' })
await owner.goto(BASE + '/merchant/marketing')
await owner.waitForSelector(tid('nav-yp-flagged'))
await owner.click(tid('nav-yp'))
const flagged = owner.locator(`${tid('store-yp-flagged')}[data-code="${own.code}"]`)
await flagged.waitFor()
await shot(owner, 'yp-up-10-store-flags')
await flagged.locator(tid('store-yp-still')).click()
await owner.waitForSelector(tid('store-yp-flags'), { state: 'detached' })
await owner.waitForSelector(tid('nav-yp-flagged'), { state: 'detached' })
await visit(wu, own.code)
expect(!(await wu.locator(tid('yp-bar')).count()), 'the store\'s bar is gone')
step('the demo store\'s own entry said closed by three: 市场营销 → 黄页 shows a number and its 还在营业 takes the bar away')

expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('yp-upkeep: all good')
})().catch(e => { console.error(e); process.exit(1) })
