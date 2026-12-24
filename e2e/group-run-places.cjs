// 商家拼单's saved places (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32, SJ33,
// mockup 08): the owner saves a place from 拼单 → 常用地点 (picked on the
// map, with its shelf), sets its weekly plan (every day, 12:00, closing an
// hour before, sent at 9:00 to the brand's fan group, ₱15 each) and gets its
// lasting code's poster. A customer scans it: no group order there yet, the
// next one's time, and "有拼单时提醒我". The owner starts one from the place
// (its name and shelf are the place's, its watchers told): the customer has
// the message, and the place's code now goes straight to the run's page,
// whose link leads back to the place. The plan's own runs are started by the
// clock (TestGroupRunPlaces). Every amount is the store's or the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-places.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const text = async (l) => (await l.innerText()).replace(/\s+/g, ' ').trim()
async function login(p, user) {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data, headers = {}) => api(page, method, path, data, { 'X-Session': 'staff', ...headers })
async function customer() {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/orders')
  return p
}
const stamp = String(Date.now() % 100000)
const runs = []
let placeId = 0, placeCode = ''

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id

try {
// ---- 1. a saved place, from 拼单 → 常用地点 ----
await owner.goto(BASE + '/merchant/group-runs')
await owner.click(tid('gr-to-places'))
await owner.waitForSelector(tid('run-places'))
await owner.click(tid('gp-add'))
await owner.waitForSelector(tid('gp-form'))
await owner.click(tid('gp-pick'))
await owner.locator(tid('pin-place')).first().click()
await owner.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await owner.click(tid('pin-confirm'))
await owner.waitForSelector(tid('gp-line'))
const name = `Ayala 大堂 ${stamp}`
await owner.fill(tid('gp-name'), name)
await owner.fill(tid('gp-shelf'), '前台左边的架子')
await owner.click(tid('gp-save'))
const row = owner.locator(tid('gp-row'), { hasText: name })
await row.waitFor()
placeId = Number(await row.getAttribute('data-id'))
const code = await row.getAttribute('data-code')
placeCode = code
expect(/^[a-z0-9]{8}$/.test(code), 'the place has its code: ' + code)
expect((await text(row)).includes('前台左边的架子') && (await text(row.locator(tid('gp-plan-tag')))) === '不自动发', 'its shelf, and no plan yet')
step(`拼单 → 常用地点: ${name} saved from the map with its shelf, its code ${code}`)

// ---- 2. its weekly plan and its poster ----
await row.click()
await owner.waitForSelector(`${tid('gp-plan')}[data-id="${placeId}"]`)
for (let d = 1; d <= 7; d++) await owner.click(tid('gp-wd-' + d))
await owner.fill(tid('gp-serve'), '12:00')
await owner.fill(tid('gp-before'), '60')
await owner.fill(tid('gp-post'), '09:00')
const group = owner.locator(`${tid('gp-plan')} [data-testid^=gp-group-]`).first()
const hasGroup = await group.count() > 0
if (hasGroup) await group.check()
await owner.fill(tid('gp-fee'), '15')
await owner.fill(tid('gp-note'), '每天中午送到大堂')
await owner.click(tid('gp-save-plan'))
await owner.waitForSelector(tid('gp-note') + ':not([disabled])')
await owner.locator(`${tid('gp-row')}[data-id="${placeId}"] ${tid('gp-next')}`).waitFor()
const tag = await text(owner.locator(`${tid('gp-row')}[data-id="${placeId}"] ${tid('gp-plan-tag')}`))
expect(tag === '每天', 'the plan reads 每天: ' + tag)
const saved = (await staff(owner, 'GET', `/merchant/branches/${bid}/run-places`)).places.find(p => p.id === placeId)
expect(saved.plan.days.length === 7 && saved.plan.serve === '12:00' && saved.plan.close_before === 60 && saved.plan.run.fee === 1500 &&
  saved.plan.groups.length === (hasGroup ? 1 : 0) && saved.next, 'the plan is kept: ' + JSON.stringify(saved.plan))
const img = owner.locator(tid('gp-poster-img'))
await img.waitFor()
const link = await img.getAttribute('data-link')
expect(link.endsWith(`/go/p/${code}`), 'the poster leads to the place\'s code: ' + link)
await shot(owner, 'grpl-01-places')
step(`每周自动发: every day 12:00, closing 11:00, sent 9:00${hasGroup ? ' to the fan group' : ''}, ₱15 each; the poster leads to ${link}`)

// ---- 3. a customer scans it: nothing yet, the next one, 提醒我 ----
const ann = await customer()
await ann.goto(BASE + `/go/p/${code}`)
const page = ann.locator(tid('place-page'))
await page.waitFor()
await ann.waitForSelector(tid('plp-none'))
expect((await text(ann.locator(tid('plp-title')))).includes(name), 'the place by its name')
expect((await text(ann.locator(tid('plp-next')))).includes('12:00 送到'), 'the next one: ' + await text(ann.locator(tid('plp-next'))))
expect(!(await text(page)).includes('前台左边的架子'), 'never its shelf')
await ann.click(tid('plp-watch'))
await ann.waitForSelector(tid('plp-unwatch'))
await shot(ann, 'grpl-02-place-page')
const anon = await open()
const pub = await api(anon, 'GET', `/run-places/${code}`)
expect(pub.watchers >= 1 && pub.watching === false && pub.runs.length === 0, 'anyone reads it, unwatched: ' + JSON.stringify(pub))
step('/go/p/<code>: no group order there yet, the next at 12:00, never the shelf; 有拼单时提醒我 pressed')

// ---- 4. started from the place: its fields, its watchers told ----
await owner.click(`${tid('gp-row')}[data-id="${placeId}"] ${tid('gp-start')}`)
await owner.waitForSelector(tid('group-run-form'))
await owner.waitForFunction(id => document.querySelector('[data-testid=grf-places]')?.value === String(id), placeId)
expect(await owner.inputValue(tid('grf-name')) === name && await owner.inputValue(tid('grf-shelf')) === '前台左边的架子', 'the place\'s name and shelf')
expect(await owner.isChecked(tid('grf-tell')), 'its watchers are told')
const days = await owner.locator(`${tid('grf-day')} option`).evaluateAll(os => os.map(o => o.value))
await owner.selectOption(tid('grf-day'), days[2])
await owner.fill(tid('grf-time'), '12:30')
await owner.fill(tid('grf-fee'), '10')
await owner.click(tid('grf-go'))
await owner.waitForSelector(tid('gr-share-img'))
await owner.click(tid('gr-share-close'))
const runId = Number(await owner.locator(tid('gr-run')).getAttribute('data-id'))
runs.push(runId)
const run = await staff(owner, 'GET', `/merchant/branches/${bid}/group-runs/${runId}`)
expect(run.place_id === placeId && run.place_name === name && run.place_shelf === '前台左边的架子', 'the run is at the place: ' + JSON.stringify(run))
let box = []
for (let i = 0; i < 20 && !box.some(m => m.key === 'run.place'); i++) {
  box = (await api(ann, 'GET', '/customer/messages')).messages ?? []
  if (!box.some(m => m.key === 'run.place')) await ann.waitForTimeout(500)
}
const told = box.find(m => m.key === 'run.place')
expect(told && told.title.includes(name) && told.title.includes('12:30') && told.link === `/go/${run.code}`, 'Ann is told: ' + JSON.stringify(box.slice(0, 2)))
step(`拼单 from the place: its name and shelf, Ann told "${told.title}"`)

// ---- 5. the place's code now goes to the run; the run leads back ----
await ann.goto(BASE + `/go/p/${code}`)
await ann.waitForSelector(tid('run-page'))
expect(new URL(ann.url()).pathname === `/go/${run.code}`, 'one run there: straight to its page')
await ann.click(tid('rnp-place'))
await ann.waitForSelector(`${tid('place-page')}[data-runs="1"]`)
const one = ann.locator(tid('plp-run'))
expect(await one.getAttribute('data-code') === run.code && (await text(one)).includes('12:30'), 'the run there, listed')
expect(await ann.locator(tid('plp-unwatch')).count() === 1, 'still told')
await shot(ann, 'grpl-03-place-run')
await ann.click(tid('plp-unwatch'))
await ann.waitForSelector(tid('plp-watch'))
step('/go/p/<code> with one run goes to it; the run links back to the place, listed there; 提醒 stopped')
} finally {
  for (const id of runs) await call(owner, 'POST', `/merchant/branches/${bid}/group-runs/${id}/cancel`, { reason: 'e2e' }, { 'X-Session': 'staff' }).catch(() => null)
}

// ---- 6. the place taken away: its code leads nowhere ----
await owner.goto(BASE + '/merchant/group-runs/places')
await owner.click(`${tid('gp-row')}[data-id="${placeId}"] ${tid('gp-remove')}`)
await owner.waitForSelector(`${tid('gp-row')}[data-id="${placeId}"]`, { state: 'detached' })
const gone = await call(owner, 'GET', `/run-places/${placeCode}`)
expect(gone.status() === 404, 'no such place')
step('删除: the place and its code are gone')

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-run-places: all good')
})().catch(e => { console.error(e); process.exit(1) })
