// 活动召集 v0.2 第四批② in a real browser (docs/MEETUP_GROUP_DESIGN.md HZ89):
// the Makati store's owner starts a tasting with its group, the store letting
// people in, 12 hours to sign up. 小安 asks from its page with a line; the
// owner lets her in from the meetup's 管理. She is in the group with the
// meetup's bar and her time counting down; on 客户消息 it is 活动群 · its
// title with the meetup's strip and no share, the owner answers as the store
// and she reads it with the 商家 badge. She signs up and her time goes; the
// owner closes the group and it is gone from her page.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-store-group.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('meetup-store-group.cjs moves earlier event posts: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
// run again on the same database: a store has 20 meetups at once at most
sql(`UPDATE meetups SET status = 'cancelled' WHERE title LIKE '冬季新品试吃 活动群 %' AND status IN ('open', 'on')`)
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
async function until(what, f, ms = 20000) {
  const end = Date.now() + ms
  for (;;) {
    const v = await f()
    if (v) return v
    if (Date.now() > end) throw new Error(`waited for ${what}`)
    await new Promise(r => setTimeout(r, 1000))
  }
}
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
}
async function firstWords(page, name) {
  await page.waitForSelector(tid('meetup-gate'))
  await page.fill(tid('gate-nickname'), name)
  await page.check(tid('gate-age'))
  await page.check(tid('gate-rules'))
  await page.click(tid('gate-go'))
}
// a local time for a datetime-local field, on Manila's clock
const manila = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 16)

// ---- the platform: Makati's plaza open to customers ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })

// ---- the owner starts a tasting with its group, the store letting people in ----
const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
await owner.goto(BASE + '/merchant/meetups')
await owner.click(tid('store-meetup-new'))
await owner.waitForSelector(tid('store-meetup-form'))
const title = `冬季新品试吃 活动群 ${letters}`
await owner.fill(tid('smf-title'), title)
await owner.fill(tid('smf-starts'), manila(Date.now() + 30 * 3600e3))
await owner.fill(tid('smf-intro'), '主厨做了 6 款冬季新品，想来的先进群问问。')
await owner.uncheck(tid('smf-feed'))
expect(!(await owner.isChecked(tid('smf-group'))), 'no group unless the store opens one')
await owner.check(tid('smf-group'))
await owner.waitForSelector(tid('smf-group-ask'))
await owner.check(tid('smf-group-ask'))
await owner.click(`${tid('smf-group-card')} [data-hours="12"]`)
await owner.waitForSelector(tid('smf-group-note'))
await owner.locator(tid('smf-group-card')).scrollIntoViewIfNeeded()
await shot(owner, 'hz-55-merchant-form-group')
await owner.click(tid('smf-publish'))
await owner.waitForURL(u => /^\/merchant\/meetups\/\d+$/.test(u.pathname))
const mid = Number(new URL(owner.url()).pathname.split('/').pop())
await owner.waitForSelector(`${tid('sm-group')}[data-on=true]`)
const m = await api(owner, 'GET', `/merchant/branches/${bid}/meetups/${mid}`)
expect(m.group_on && m.group_ask && m.group_hours === 12, `as set: ${JSON.stringify({ on: m.group_on, ask: m.group_ask, hours: m.group_hours })}`)
step('the owner starts a tasting with its group, the store letting people in, 12 hours to sign up')

// ---- 小安 asks from its page with a line; the owner lets her in ----
const ann = await open()
await ann.goto(`${BASE}/events/${m.code}`)
await ann.waitForSelector(`${tid('meetup-pre')}[data-state=open]`)
await ann.click(tid('meetup-pre-join'))
await signIn(ann)
await ann.waitForSelector(`${tid('meetup-pre-sheet')}[data-ask=true]`)
expect((await ann.innerText(tid('meetup-pre-sheet'))).includes('12 小时'), 'the sheet says her 12 hours')
await ann.fill(tid('meetup-pre-note'), '我对芒果过敏，能先问问吗')
await ann.click(tid('meetup-pre-go'))
await firstWords(ann, `小安${stamp}`)
await ann.waitForSelector(`${tid('meetup-pre')}[data-state=asked]`)
await owner.reload()
await owner.waitForSelector(tid('sm-group-asks'))
expect((await owner.innerText(tid('sm-group-asks'))).includes('芒果过敏'), 'the owner reads her line')
await owner.locator(tid('sm-group')).scrollIntoViewIfNeeded()
await shot(owner, 'hz-56-merchant-manage-ask')
await owner.click(tid('sm-group-let'))
await owner.waitForSelector(tid('sm-group-asks'), { state: 'detached' })
await owner.waitForSelector(tid('sm-group-pre'))
expect((await owner.innerText(tid('sm-group-pre'))).includes(`小安${stamp}`), 'she is listed as not signed up yet')
step('小安 asks with a line; the owner lets her in from the meetup\'s 管理')

// ---- she is in the group: the meetup's bar, her time ----
await until('she is in', async () => (await api(ann, 'GET', `/meetups/${m.code}`)).my_group === 'pre')
const gid = (await api(ann, 'GET', `/meetups/${m.code}`)).group_id
await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gc-meetup-pre'))
expect(/小时/.test(await ann.innerText(tid('gc-meetup-left'))), 'the bar counts her time down')
await ann.waitForSelector(tid('gc-pre-line'))
const view = await api(ann, 'GET', `/customer/groups/${gid}`)
expect(view.meetup?.code === m.code && !view.join_gift && !view.own, 'the brand\'s group of the meetup: its bar, no gift')
step('she is in the group: the meetup\'s bar counts her time down')

// ---- on 客户消息: 活动群 · its title, the meetup's strip; the owner answers as the store ----
await owner.goto(BASE + `/merchant/meetups/${mid}`)
await owner.click(tid('sm-group-chat'))
await owner.waitForURL(u => u.pathname === '/merchant/groups' && u.searchParams.get('g') === String(gid))
await owner.waitForSelector(tid('gd-meetup-strip'))
expect((await owner.innerText(tid('gd-name'))).includes(`活动群 · ${title}`), 'named as the meetup\'s group')
expect(await owner.locator(tid('gd-share')).count() === 0, 'no sharing: it has no code')
const answer = `不含芒果的有 4 款 e2e${stamp}`
await owner.fill(tid('gd-input'), answer)
await owner.click(tid('gd-send'))
await owner.waitForSelector(`${tid('gm')}[data-staff=true]:has-text("${answer}")`)
await shot(owner, 'hz-57-desk-group')
const back = ann.locator(`${tid('gm')}[data-staff=true]:has-text("${answer}")`)
await back.waitFor({ timeout: 40000 })
expect(await back.locator(tid('merchant-badge')).count() > 0, 'the store speaks with the merchant badge')
await shot(ann, 'hz-58-customer-group')
step('on 客户消息 it is 活动群 · its title with the meetup\'s strip; the owner answers as the store, she reads it')
// no perks for a meetup's group: its box cannot be ticked and says why
await owner.goto(`${BASE}/merchant/groups/perks?g=${gid}`)
const perkBox = owner.locator(`${tid('gpk-group')}[data-id="${gid}"]`)
await perkBox.locator(tid('gpk-no-offer')).waitFor()
expect(await perkBox.locator('input').isDisabled() && !(await perkBox.locator('input').isChecked()), 'a meetup\'s group cannot be ticked for a coupon')
step('the group perks page does not tick the meetup\'s group and says why')

// ---- she signs up: her time goes; the owner closes the group ----
await ann.goto(`${BASE}/events/${m.code}`)
await ann.click(tid('meetup-join'))
await ann.check(tid('meetup-promise'))
await ann.click(tid('meetup-join-go'))
await ann.waitForSelector(`${tid('meetup-page')}[data-mine=going]`)
await until('in for good', async () => (await api(ann, 'GET', `/meetups/${m.code}`)).my_group === 'in')
await owner.goto(BASE + `/merchant/meetups/${mid}`)
await owner.waitForSelector(tid('sm-group-count'))
expect(await owner.locator(tid('sm-group-pre')).count() === 0, 'none left not signed up')
await owner.click(tid('sm-group-off'))
await owner.waitForSelector(tid('sm-group-on'))
const after = await api(ann, 'GET', `/meetups/${m.code}`)
expect(!after.group_on && !after.my_group, 'the group is gone')
step('she signs up and her time goes; the owner closes the group and it is gone')

if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup-store-group: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
