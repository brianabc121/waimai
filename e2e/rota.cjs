// The rota, in a real browser (docs/STAFF_REQUEST_DESIGN.md §6.2, §6.4): the
// owner opens "员工 → 排班" on a week far ahead, puts 小张 on with a tap and
// with written times, 小王 on a night shift past midnight, sends the week;
// gives up 小张's Tuesday and gives it to 小王; keeps a usual week and a
// least number of people. 小张 sees the week on the workbench, theirs and
// the store's. 小张 asks for the Monday off and the owner approves it
// keeping the shift for later: the rota shows the leave. Everything made
// here is taken away again, so the script runs again and the others' runs
// do not meet it.
// Usage: BASE_URL=http://localhost:8080 node e2e/rota.cjs   (needs seed data)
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
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const addDays = (day, n) => { const d = new Date(day + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10) }
const ok = (r, what) => { if (r.status !== 200) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-5)
const base = '/merchant/branches/1'
const rota = base + '/rota'

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

// a week far ahead (more than a year: the request script's leave stays before it)
const people = ok(await api(owner, 'GET', `${rota}`), 'the rota')
const W = addDays(people.monday, 7 * (60 + Number(tag) % 400))
const who = name => { const p = people.people.find(x => x.name === name); if (!p) throw new Error(`no ${name} on the rota`); return p.who }
const staffList = ok(await api(owner, 'GET', `${base}/staff`), 'the staff').staff
const nameOf = user => staffList.find(s => s.username === user)?.display_name
const zhang = who(nameOf('zhang1')), wang = who(nameOf('wang1'))
// a clean week to start: from the (empty) usual week
for (const p of [zhang, wang]) for (let wd = 0; wd < 7; wd++) ok(await api(owner, 'PUT', `${rota}/template/cell`, { weekday: wd, who: p, shifts: [] }), 'template')
ok(await api(owner, 'POST', `${rota}/week/template`, { week: W }), 'a clean week')
const mon = W, tue = addDays(W, 1)
step(`the week of ${W}; 小张 ${zhang}, 小王 ${wang}`)

// ---- the owner: the menu, the week, a tap, written times ----
// 员工 starts folded: its arrow shows the pages under it
if (!(await owner.locator('[data-testid=nav-rota]').isVisible())) await owner.click('[data-testid=nav-staff-fold]')
await owner.click('[data-testid=nav-rota]')
await owner.waitForSelector('[data-testid=rota] [data-testid=ro-range]')
await owner.goto(BASE + `/merchant/rota?week=${W}`)
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${mon}"]`)
await owner.click(`[data-who="${zhang}"] [data-day="${mon}"] .ro-cellbtn`)
await owner.waitForSelector('[data-testid=ro-cell-sheet]')
await owner.locator('[data-testid=ro-cell-sheet] [data-choice]').first().click()
await owner.click('[data-testid=ro-cell-save]')
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${mon}"] .ro-chip`)
await owner.click(`[data-who="${zhang}"] [data-day="${tue}"] .ro-cellbtn`)
await owner.fill('[data-testid=ro-add-from]', '10:00')
await owner.fill('[data-testid=ro-add-to]', '16:00')
await owner.click('[data-testid=ro-add]')
await owner.click('[data-testid=ro-cell-save]')
await owner.waitForFunction(([w, d]) => document.querySelector(`[data-who="${w}"] [data-day="${d}"] .ro-chip`)?.textContent?.includes('10–16'), [zhang, tue])
// 小王 at night, past midnight
await owner.click(`[data-who="${wang}"] [data-day="${mon}"] .ro-cellbtn`)
await owner.fill('[data-testid=ro-add-from]', '18:00')
await owner.fill('[data-testid=ro-add-to]', '02:00')
await owner.click('[data-testid=ro-add]')
await owner.waitForFunction(() => document.querySelector('[data-testid=ro-cell-spans]')?.textContent?.includes('次日 02:00'))
await owner.click('[data-testid=ro-cell-save]')
await owner.waitForFunction(([w, d]) => document.querySelector(`[data-who="${w}"] [data-day="${d}"] .ro-chip`)?.textContent?.includes('18–2'), [wang, mon])
const hours = await owner.locator(`[data-who="${zhang}"] [data-testid=ro-hours]`).innerText()
if (!/小时/.test(hours)) throw new Error(`小张's hours: ${hours}`)
step(`a tap, written times, past midnight (小张 ${hours.trim()})`)

// ---- sent; the cells changed after show red; only the changed are told ----
await owner.click('[data-testid=ro-publish]')
await owner.waitForSelector('[data-testid=ro-notice]')
await owner.waitForFunction(() => document.querySelector('[data-testid=ro-publish]')?.textContent?.includes('已发布'))
await shot(owner, 'rota-week')
step(`sent: ${(await owner.locator('[data-testid=ro-notice]').innerText()).trim()}`)

// ---- 小张's Tuesday given up, given to 小王 ----
await owner.click(`[data-who="${zhang}"] [data-day="${tue}"] .ro-cellbtn`)
await owner.click('[data-testid=ro-give-up]')
await owner.waitForSelector('[data-testid=ro-open-row] .ro-chip.open')
await owner.click(`[data-testid=ro-open-row] [data-day="${tue}"] .ro-chip.open`).catch(() => owner.click('[data-testid=ro-open-row] .ro-chip.open'))
await owner.waitForSelector('[data-testid=ro-give-sheet]')
await owner.selectOption('[data-testid=ro-give-to]', wang)
await owner.click('[data-testid=ro-give]')
await owner.waitForFunction(([w, d]) => document.querySelector(`[data-who="${w}"] [data-day="${d}"] .ro-chip`)?.textContent?.includes('10–16'), [wang, tue])
expect(await owner.locator('[data-testid=ro-open-row]').count(), 0, 'no open shift left')
// 小王 was told at once and has it in his sent week (review 5b80f72 B16-25):
// what is left to send is 小张's Tuesday gone
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${tue}"].changed`)
expect(await owner.locator(`[data-who="${wang}"] [data-day="${tue}"].changed`).count(), 0, '小王 has it in his sent week')
await owner.waitForFunction(() => /发布 \d+ 处改动/.test(document.querySelector('[data-testid=ro-publish]')?.textContent ?? ''))
await owner.click('[data-testid=ro-publish]')
await owner.waitForFunction(() => document.querySelector('[data-testid=ro-publish]')?.textContent?.includes('已发布'))
step('小张 gave up Tuesday; 小王 took it; sent again')

// ---- the usual week and the least people ----
await owner.click('[data-tab=template]')
await owner.waitForSelector(`[data-testid=ro-template] [data-who="${zhang}"] [data-weekday="3"]`)
await owner.click(`[data-testid=ro-template] [data-who="${zhang}"] [data-weekday="3"] .ro-cellbtn`)
await owner.locator('[data-testid=ro-cell-sheet] [data-choice]').first().click()
await owner.click('[data-testid=ro-cell-save]')
await owner.waitForSelector(`[data-testid=ro-template] [data-who="${zhang}"] [data-weekday="3"] .ro-chip`)
await shot(owner, 'rota-template')
await owner.click('[data-tab=rules]')
await owner.waitForSelector('[data-testid=ro-rules]')
await owner.click('[data-testid=ro-min-add]')
await owner.fill('[data-testid=ro-min] [data-testid=ro-min-n] >> nth=-1', '3')
await owner.fill('[data-testid=ro-hours-max]', '40')
await owner.click('[data-testid=ro-rules-save]')
await owner.waitForSelector('[data-testid=ro-notice]')
await owner.click('[data-tab=week]')
await owner.waitForSelector('[data-testid=ro-short]')
await shot(owner, 'rota-short')
step('a usual week, the least people (the short days show red)')

// ---- 小张 on the workbench: the week as sent, theirs and the store's ----
const zhangPage = await open({ width: 390, height: 844 })
await login(zhangPage, 'zhang1', '?next=/work')
await zhangPage.waitForURL('**/work**')
await zhangPage.goto(BASE + `/work?tab=me&rota=${W}`)
await zhangPage.waitForSelector('[data-testid=ro-mine-sheet] [data-testid=ro-mine-week]')
await zhangPage.waitForSelector(`[data-testid=ro-mine-week] [data-day="${mon}"] .wro-chip`)
expect(await zhangPage.locator(`[data-testid=ro-mine-week] [data-day="${tue}"] .wro-chip`).count(), 0, '小张 gave Tuesday away')
await shot(zhangPage, 'rota-work-mine')
await zhangPage.click('[data-view=all]')
await zhangPage.waitForSelector(`[data-testid=ro-all-week] [data-name="${nameOf('wang1')}"]`)
await shot(zhangPage, 'rota-work-all')
step('小张 sees the week, and the whole store')

// ---- 小张 asks for Monday off; the owner keeps the shift for later ----
const lt = ok(await api(zhangPage, 'GET', '/work/leave-balance?branch=1'), 'balances').balances.find(b => b.type.code === 'personal').type.id
const asked = ok(await api(zhangPage, 'POST', '/work/requests', { branch_id: 1, kind: 'leave', body: `E2E 排班 ${tag}`,
  leave: { type_id: lt, unit: 'day', from: mon, to: mon } }), 'the leave')
await owner.goto(BASE + `/merchant/requests?id=${asked.id}`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-shifts] [data-how=keep]')
await shot(owner, 'rota-leave-choice')
await owner.check('[data-testid=rq-one] [data-how=keep]')
await owner.click('[data-act=approve]')
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-shift-how]')
await owner.goto(BASE + `/merchant/rota?week=${W}`)
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${mon}"] .ro-leave`)
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${mon}"] .ro-chip.kept`)
await shot(owner, 'rota-leave')
step(`小张's leave (${asked.no}) is on the rota, the shift kept for later`)

// ---- take it all away again ----
ok(await api(owner, 'POST', `${base}/requests/${asked.id}/decide`, { action: 'revoke', note: 'e2e' }), 'revoke')
ok(await api(owner, 'PUT', `${rota}/mins`, { mins: [] }), 'mins')
ok(await api(owner, 'PUT', `${rota}/settings`, { hours_max: 48 }), 'hours')
for (let wd = 0; wd < 7; wd++) ok(await api(owner, 'PUT', `${rota}/template/cell`, { weekday: wd, who: zhang, shifts: [] }), 'template')
ok(await api(owner, 'POST', `${rota}/week/template`, { week: W }), 'the week emptied')
step('cleaned up')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('rota e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
