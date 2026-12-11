// Suggestions, the honour board and a person's file, in a real browser
// (docs/STAFF_REQUEST_DESIGN.md §8.2, §8.4, §8.5, fourth batch, last part):
// the owner sets "late once a month suggests a warning" and turns the honour
// board on under 设置; the cook is on the rota and clocks in 20 minutes late;
// the 奖惩 tab suggests a warning, which opens the form with the cook, the
// attendance rule and the late clocking filled in; sent, the suggestion is
// gone. The owner praises the order taker, who puts it on the honour board
// on the workbench; the cook sees it there, without any money. The staff
// page opens the cook's file: the warning, the account, the leave. Last the
// rota and the clocking are put back.
// Usage: BASE_URL=http://localhost:8080 node e2e/discipline3.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, path = '/login') {
  await page.goto(BASE + path)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const has = async (page, sel, text) => {
  await page.waitForFunction(([s, t]) => document.querySelector(s)?.textContent.includes(t), [sel, text])
}
const tag = String(Date.now()).slice(-6)
const base = '/merchant/branches/1'

const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/login?next=/work')
await cook.waitForURL('**/work**')
const desk = await open({ width: 390, height: 844 })
await login(desk, 'cashier1', '/login?next=/work')
await desk.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const cookId = ok(await api(cook, 'GET', '/auth/me'), 'me').id
const deskId = ok(await api(desk, 'GET', '/auth/me'), 'me').id

// ---- 设置: late once a month suggests a warning; the honour board on ----
const settings0 = ok(await api(owner, 'GET', `${base}/discipline-settings`), 'settings')
await owner.goto(BASE + '/merchant/requests')
await owner.click('[data-tab=settings]')
await owner.waitForSelector('[data-testid=jg-dset] [data-testid=jg-late-hint]')
await owner.fill('[data-testid=jg-late-hint]', '1')
await owner.check('[data-testid=jg-honor]')
const saved = owner.waitForResponse(r => r.url().endsWith(`${base}/discipline-settings`) && r.request().method() === 'PUT')
await owner.click('[data-testid=jg-dset-save]')
expect((await saved).status(), 200, 'settings saved')
const settings = ok(await api(owner, 'GET', `${base}/discipline-settings`), 'settings')
expect(settings.late_hint, 1, 'late once')
expect(settings.honor_board, true, 'the honour board')
step('设置: late once suggests a warning, the honour board on')

// ---- an attendance rule; the cook on the rota, 20 minutes late ----
let rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
if (!rules.some(r => r.cat === 'attendance')) {
  ok(await api(owner, 'POST', `${base}/store-rules`, { rules: [{ cat: 'attendance', body: '按排班准时到店。', level: 'note' }] }), 'an attendance rule')
  rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
}
const att = rules.filter(r => r.cat === 'attendance').sort((a, b) => a.no - b.no)[0]
// a shift this month already over: yesterday at nine, or today early
const manila = (d) => new Date(d.getTime() + 8 * 3600e3) // the store's wall clock, read with getUTC*
const now = manila(new Date())
const ymd = (d) => d.toISOString().slice(0, 10)
let day, start
if (now.getUTCDate() > 1) {
  day = ymd(new Date(now.getTime() - 86400e3)); start = 9 * 60
} else if (now.getUTCHours() * 60 + now.getUTCMinutes() >= 40) {
  day = ymd(now); start = 0
}
let lateDone = false
if (day) {
  // a run before this one this month already wrote from the suggestion: it stays gone
  const used = ok(await api(owner, 'GET', `${base}/staff-actions?user=${cookId}`), 'the cook\'s').items.some(x => x.hint === `late:${cookId}:${day.slice(0, 7)}`)
  if (used) { step('a warning was already written from this month\'s suggestion: left out'); day = null; lateDone = null }
}
if (day) {
  const d = new Date(day + 'T00:00:00Z')
  const monday = ymd(new Date(d.getTime() - ((d.getUTCDay() + 6) % 7) * 86400e3))
  const at = (min) => new Date(new Date(day + 'T00:00:00+08:00').getTime() + min * 60e3).toISOString()
  ok(await api(owner, 'PUT', `${base}/rota/cell`, { day, who: `u${cookId}`, shifts: [{ start, end: start + 30, label: `E2E${tag}`, post: '' }] }), 'the cook\'s shift')
  ok(await api(owner, 'POST', `${base}/rota/publish`, { week: monday }), 'published')
  const clock = ok(await api(owner, 'POST', `${base}/attendance`, { user_id: cookId, started_at: at(start + 20), ended_at: at(start + 30),
    reason: `E2E ${tag}` }), 'the cook clocked in late')
  const hint = ok(await api(owner, 'GET', `${base}/staff-actions/hints`), 'hints').hints.find(h => h.kind === 'late' && h.user_id === cookId)
  if (!hint) throw new Error('no suggestion for the cook\'s late shift')
  step(`the cook 20 minutes late on ${day}`)

  // ---- 奖惩: the suggestion opens the warning, filled in ----
  await owner.goto(BASE + '/merchant/requests?tab=discipline')
  const card = `[data-testid=jg-hint][data-kind=late][data-user="${cookId}"]`
  await owner.waitForSelector(card)
  await shot(owner, 'discipline3-hints')
  await owner.click(`${card} [data-testid=jg-hint-go]`)
  await owner.waitForSelector('[data-testid=jg-form][data-kind=warning] [data-testid=jg-from-hint]')
  expect(await owner.$eval('[data-testid=jg-person]', el => el.value), String(cookId), 'the cook picked')
  expect(await owner.$eval('[data-testid=jg-rule]', el => el.value), String(att.id), 'the attendance rule picked')
  await owner.waitForSelector(`[data-testid=jg-marks] [data-day="${day}"]`)
  const facts = await owner.$eval('[data-testid=jg-facts]', el => el.value)
  if (!facts.includes('迟到')) throw new Error('the facts say late: ' + facts)
  await owner.fill('[data-testid=jg-facts]', facts + ` E2E ${tag}`)
  await owner.click('[data-testid=jg-send]')
  await owner.waitForSelector('[data-testid=jg-one][data-state=effective]')
  await owner.waitForSelector(card, { state: 'detached' })
  const sent = ok(await api(owner, 'GET', `${base}/staff-actions?user=${cookId}`), 'the cook\'s').items[0]
  expect(sent.hint, hint.key, 'written from the suggestion')
  step(`the suggestion opened warning ${sent.no} with the late clocking; sent, it is gone`)

  // put the rota and the clocking back
  ok(await api(owner, 'PUT', `${base}/rota/cell`, { day, who: `u${cookId}`, shifts: [] }), 'the shift off')
  ok(await api(owner, 'POST', `${base}/rota/publish`, { week: monday }), 'published again')
  ok(await api(owner, 'PATCH', `${base}/attendance/${clock.id}`, { void: true, reason: `E2E ${tag} 撤回` }), 'the clocking voided')
  lateDone = true
} else if (lateDone === false) {
  step('the first of the month before 00:40: no shift this month to be late for, the suggestion is left out')
}

// ---- praise for the order taker, on the honour board ----
await owner.goto(BASE + '/merchant/requests?tab=discipline')
await owner.waitForSelector('[data-testid=jg-tab]')
await owner.click('[data-testid=jg-new-praise]')
await owner.waitForSelector('[data-testid=jg-form][data-kind=reward]')
await owner.selectOption('[data-testid=jg-person]', String(deskId))
const reason = `E2E ${tag} 顾客点名表扬`
await owner.fill('[data-testid=jg-facts]', `${reason}\n主动帮顾客拿了儿童椅。`)
await owner.click('[data-testid=jg-send]')
await owner.waitForSelector('[data-testid=jg-one][data-state=effective]')
const praiseNo = await owner.$eval('[data-testid=jg-one]', el => el.dataset.no)
const praise = ok(await api(owner, 'GET', `${base}/staff-actions?user=${deskId}`), 'the order taker\'s').items.find(x => x.no === praiseNo)

await desk.goto(BASE + `/work?tab=me&action=${praise.id}`)
await desk.waitForSelector('[data-testid=jg-sheet][data-view=one] [data-testid=jg-w-public]')
await desk.check('[data-testid=jg-w-public-on]')
await desk.waitForFunction(() => document.querySelector('[data-testid=jg-w-public-on]')?.checked && !document.querySelector('[data-testid=jg-w-public-on]')?.disabled)
expect(ok(await api(owner, 'GET', `${base}/staff-actions/${praise.id}`), 'praise').public, true, 'on the board')
await shot(desk, 'discipline3-public')
step(`the order taker put ${praiseNo} on the honour board`)

await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=jg-w-honor]')
await has(cook, '[data-testid=jg-w-honor]', reason)
const board = await cook.$eval('[data-testid=jg-w-honor]', el => el.textContent)
if (/₱/.test(board)) throw new Error('the board shows money: ' + board)
await shot(cook, 'discipline3-honor')
step('the cook sees it on the honour board, without money')

// ---- the staff page: the cook's file ----
await owner.goto(BASE + '/merchant/staff')
await owner.waitForSelector('[data-staff=kitchen1] [data-testid=staff-file-open]')
await owner.click('[data-staff=kitchen1] [data-testid=staff-file-open]')
await owner.waitForSelector(`[data-testid=staff-file][data-user="${cookId}"] [data-testid=sf-money]`)
await owner.waitForSelector('[data-testid=staff-file] [data-testid=sf-leave]')
if (lateDone) await owner.waitForSelector(`[data-testid=staff-file] [data-testid=sf-row][data-key^="a"]`)
const warnings = await owner.$eval('[data-testid=sf-warnings] b', el => Number(el.textContent))
if (lateDone && warnings < 1) throw new Error('the warning counts in the file')
await shot(owner, 'discipline3-file')
step('the cook\'s file: leave, account, warnings and history')

// put the settings back
ok(await api(owner, 'PUT', `${base}/discipline-settings`, settings0), 'settings back')

if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
await browser.close()
console.log('discipline3 e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
