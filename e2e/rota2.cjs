// The rota, second batch, in a real browser (docs/STAFF_REQUEST_DESIGN.md
// §6.7–§6.9): next week 小张 works Tuesday and Thursday, 小王 Wednesday.
// 小张 asks on the workbench to swap Tuesday for 小王's Wednesday; 小王 says
// yes; the owner sees they are of different posts and approves; the rota
// changes without sending it again. 小张 gives Thursday up, the owner agrees;
// 小王 taps "我能上" on the open shift and the owner gives it to 小王. 小张
// asks for two hours of overtime as time off; approved, the shift is on the
// rota and the hours on 小张's time off. The owner allows 10 minutes late on
// the rules; on a day long ago 小张 clocked in 20 minutes late and 小王 did not
// come: the attendance page marks them. Everything is taken away again.
// Usage: BASE_URL=http://localhost:8080 node e2e/rota2.cjs   (needs seed data)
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
const shift = (from, to) => [{ start: from * 60, end: to * 60, label: '', post: '' }]

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const zhangPage = await open({ width: 390, height: 844 })
await login(zhangPage, 'zhang1', '?next=/work')
await zhangPage.waitForURL('**/work**')
const wangPage = await open({ width: 390, height: 844 })
await login(wangPage, 'wang1', '?next=/work')
await wangPage.waitForURL('**/work**')

// ---- a clean slate: no swaps or overtime still asked, next week empty ----
for (const p of [zhangPage, wangPage])
  for (const r of ok(await api(p, 'GET', '/work/requests?branch=1'), 'requests').items)
    if ((r.kind === 'swap' || r.kind === 'overtime') && ['peer', 'pending', 'returned'].includes(r.status)) await api(p, 'POST', `/work/requests/${r.id}/withdraw`)
const now = ok(await api(owner, 'GET', rota), 'the rota')
const N = addDays(now.monday, 7)
const who = name => { const p = now.people.find(x => x.name === name); if (!p) throw new Error(`no ${name} on the rota`); return p.who }
const staffList = ok(await api(owner, 'GET', `${base}/staff`), 'the staff').staff
const user = name => staffList.find(s => s.username === name)
const zhang = who(user('zhang1').display_name), wang = who(user('wang1').display_name)
async function emptyWeek(monday) {
  for (const p of [zhang, wang]) for (let wd = 0; wd < 7; wd++) ok(await api(owner, 'PUT', `${rota}/template/cell`, { weekday: wd, who: p, shifts: [] }), 'template')
  ok(await api(owner, 'POST', `${rota}/week/template`, { week: monday }), 'an empty week')
  const w = ok(await api(owner, 'GET', `${rota}?week=${monday}`), 'the week')
  for (const s of (w.shifts ?? []).filter(x => x.open)) await api(owner, 'POST', `${rota}/shifts/${s.id}/delete`, { who: '' })
}
await emptyWeek(N)
const tue = addDays(N, 1), wed = addDays(N, 2), thu = addDays(N, 3), sat = addDays(N, 5)
ok(await api(owner, 'PUT', `${rota}/cell`, { day: tue, who: zhang, shifts: shift(10, 16) }), 'zhang tue')
ok(await api(owner, 'PUT', `${rota}/cell`, { day: thu, who: zhang, shifts: shift(10, 16) }), 'zhang thu')
ok(await api(owner, 'PUT', `${rota}/cell`, { day: wed, who: wang, shifts: shift(12, 18) }), 'wang wed')
ok(await api(owner, 'POST', `${rota}/publish`, { week: N }), 'sent')
step(`next week ${N}: 小张 Tue and Thu, 小王 Wed, sent`)

// ---- 小张 asks to swap Tuesday for 小王's Wednesday ----
await zhangPage.goto(BASE + `/work?tab=me&rota=${N}`)
await zhangPage.waitForSelector(`[data-testid=ro-mine-week] [data-day="${tue}"] .wro-chip`)
await zhangPage.click('[data-testid=ro-swap]')
await zhangPage.waitForSelector('[data-testid=ro-swap-form] [data-testid=swap-pick]')
await zhangPage.click(`[data-testid=sw-mine][data-day="${tue}"]`)
await zhangPage.click(`[data-testid=sw-with][data-day="${wed}"]`)
await shot(zhangPage, 'rota2-swap-form')
await zhangPage.click('[data-testid=ro-swap-send]')
await zhangPage.waitForSelector('[data-testid=ro-swap-sent]')
await zhangPage.waitForSelector(`[data-testid=ro-mine-week] [data-day="${tue}"] [data-testid=ro-asked]`)
const asked = ok(await api(zhangPage, 'GET', '/work/requests?branch=1'), 'mine').items.find(r => r.kind === 'swap' && r.status === 'peer')
if (!asked) throw new Error('the swap is not waiting for 小王')
step(`小张 asked ${asked.no}; it waits for 小王`)

// ---- 小王 says yes on the workbench ----
await wangPage.goto(BASE + '/work?tab=me')
await wangPage.waitForSelector(`[data-testid=rq-ask][data-no="${asked.no}"]`)
await shot(wangPage, 'rota2-ask')
await wangPage.click(`[data-testid=rq-ask][data-no="${asked.no}"] [data-testid=rq-ask-yes]`)
await wangPage.waitForFunction(no => !document.querySelector(`[data-testid=rq-ask][data-no="${no}"]`), asked.no)
step('小王 said yes')

// ---- the owner sees two posts and approves; the rota changes by itself ----
await owner.goto(BASE + `/merchant/requests?id=${asked.id}`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-swap]')
expect(await owner.locator('[data-testid=rq-one] [data-testid=rq-same-post].bad').count(), 1, 'different posts pointed out')
await shot(owner, 'rota2-swap-approve')
await owner.click('[data-act=approve]')
await owner.waitForSelector('[data-testid=rq-one] [data-step=approve]')
const wangWeek = ok(await api(wangPage, 'GET', `/work/rota?branch=1&week=${N}`), "小王's week")
expect(wangWeek.mine.map(s => s.day).join(','), tue, '小王 works Tuesday now')
const zhangWeek = ok(await api(zhangPage, 'GET', `/work/rota?branch=1&week=${N}`), "小张's week")
expect(zhangWeek.mine.map(s => s.day).sort().join(','), `${wed},${thu}`, '小张 works Wednesday and Thursday')
await owner.goto(BASE + `/merchant/rota?week=${N}`)
await owner.waitForSelector(`[data-who="${wang}"] [data-day="${tue}"] .ro-chip`)
await owner.waitForSelector(`[data-who="${zhang}"] [data-day="${wed}"] .ro-chip`)
await owner.waitForFunction(() => document.querySelector('[data-testid=ro-publish]')?.textContent?.includes('已发布'))
step('approved: Tuesday is 小王\'s, Wednesday 小张\'s, nothing to send again')

// ---- 小张 gives Thursday up; 小王 can do it ----
const thuId = zhangWeek.mine.find(s => s.day === thu).id
const up = ok(await api(zhangPage, 'POST', '/work/requests', { branch_id: 1, kind: 'swap', swap: { mode: 'give', shift_id: thuId, with_id: 0, to: 0 } }), 'given up')
expect(up.status, 'pending', 'a give-up goes to the manager')
ok(await api(owner, 'POST', `${base}/requests/${up.id}/decide`, { action: 'approve', note: '' }), 'approve the give-up')
await wangPage.goto(BASE + `/work?tab=me&rota=${N}`)
await wangPage.waitForSelector(`[data-testid=ro-open-shift][data-day="${thu}"] [data-testid=ro-pickup]`)
await shot(wangPage, 'rota2-open')
await wangPage.click(`[data-testid=ro-open-shift][data-day="${thu}"] [data-testid=ro-pickup]`)
await wangPage.waitForSelector('[data-testid=ro-swap-sent]')
await wangPage.waitForSelector(`[data-testid=ro-open-shift][data-day="${thu}"] .wro-ask`)
const pick = ok(await api(wangPage, 'GET', '/work/requests?branch=1'), 'mine').items.find(r => r.kind === 'swap' && r.status === 'pending')
ok(await api(owner, 'POST', `${base}/requests/${pick.id}/decide`, { action: 'approve', note: '' }), 'approve the pickup')
const wang2 = ok(await api(wangPage, 'GET', `/work/rota?branch=1&week=${N}`), "小王's week")
expect(wang2.mine.map(s => s.day).sort().join(','), `${tue},${thu}`, '小王 took Thursday')
expect(wang2.open.length, 0, 'no open shift left')
step(`小张 gave Thursday up (${up.no}); 小王 took it (${pick.no})`)

// ---- overtime as time off, from the workbench ----
const compOf = async () => ok(await api(zhangPage, 'GET', '/work/leave-balance?branch=1'), 'balances').balances.find(b => b.type.code === 'comp')
const compWas = await compOf()
await zhangPage.goto(BASE + '/work?tab=me')
await zhangPage.click('[data-testid=rq-new]')
await zhangPage.click('[data-kind=overtime]')
await zhangPage.fill('[data-testid=ot-day]', sat)
await zhangPage.fill('[data-testid=ot-start]', '19:00')
await zhangPage.fill('[data-testid=ot-end]', '21:00')
await zhangPage.waitForFunction(() => /2/.test(document.querySelector('[data-testid=ot-hours]')?.textContent ?? ''))
await zhangPage.check('[data-pay=comp] input')
await zhangPage.fill('[data-testid=rq-body]', `E2E 加班 ${tag}`)
await shot(zhangPage, 'rota2-overtime')
await zhangPage.click('[data-testid=rq-send]')
await zhangPage.waitForSelector('[data-testid=rq-sheet][data-view=one] [data-testid=rq-overtime]')
const ot = ok(await api(zhangPage, 'GET', '/work/requests?branch=1'), 'mine').items.find(r => r.kind === 'overtime' && r.status === 'pending')
await owner.goto(BASE + `/merchant/requests?id=${ot.id}`)
await owner.waitForSelector('[data-testid=rq-one] [data-testid=rq-overtime]')
await owner.click('[data-act=approve]')
await owner.waitForSelector('[data-testid=rq-one] [data-step=approve]')
const compNow = await compOf()
expect(Math.round((compNow.granted - (compWas?.granted ?? 0)) * 100) / 100, 2, 'two hours of time off')
const zhang3 = ok(await api(zhangPage, 'GET', `/work/rota?branch=1&week=${N}`), "小张's week")
if (!zhang3.mine.some(s => s.day === sat)) throw new Error('the overtime is not on the rota')
step(`overtime ${ot.no}: 2 h of time off, on the rota`)

// ---- late, early, absent: the rules and the attendance page ----
await owner.goto(BASE + '/merchant/rota?tab=rules')
await owner.waitForSelector('[data-testid=ro-grace]')
await owner.fill('[data-testid=ro-grace]', '10')
await owner.click('[data-testid=ro-rules-save]')
await owner.waitForSelector('[data-testid=ro-notice]')
expect(ok(await api(owner, 'GET', rota), 'the rota').grace, 10, 'ten minutes allowed')
// a day long ago: 小张 came at 10:20, 小王 did not come
const D = addDays(now.today, -(70 + Number(tag) % 200))
const M = addDays(D, -((new Date(D + 'T00:00:00Z').getUTCDay() + 6) % 7))
ok(await api(owner, 'PUT', `${rota}/cell`, { day: D, who: zhang, shifts: shift(10, 16) }), 'zhang then')
ok(await api(owner, 'PUT', `${rota}/cell`, { day: D, who: wang, shifts: shift(10, 16) }), 'wang then')
ok(await api(owner, 'POST', `${rota}/publish`, { week: M }), 'sent then')
const tz = ok(await api(owner, 'GET', `${base}/attendance?from=${D}&to=${D}`), 'attendance').timezone
const at = (hm) => owner.evaluate(([d, hm, tz]) => {
  // the instant of d hm in the store's zone: hm as UTC, less the zone's offset then
  const utc = new Date(`${d}T${hm}:00Z`)
  const g = Object.fromEntries(new Intl.DateTimeFormat('en-US', { timeZone: tz, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit' }).formatToParts(utc).map(p => [p.type, p.value]))
  const shown = Date.UTC(+g.year, +g.month - 1, +g.day, +g.hour, +g.minute)
  return new Date(utc.getTime() - (shown - utc.getTime())).toISOString()
}, [D, hm, tz])
const added = await api(owner, 'POST', `${base}/attendance`, { user_id: user('zhang1').id, started_at: await at('10:20'), ended_at: await at('16:00'), reason: `E2E ${tag}` })
if (added.status !== 201) throw new Error(`a clocking: ${added.status} ${JSON.stringify(added.body)}`)
const clocked = added.body
await owner.goto(BASE + `/merchant/staff/attendance?day=${D}`)
await owner.waitForSelector('[data-att=zhang1] [data-testid=att-late]')
await owner.waitForSelector('[data-att=wang1] [data-testid=att-absent]')
await owner.waitForSelector('[data-kpi=rota]')
const late = await owner.locator('[data-att=zhang1] [data-testid=att-late]').innerText()
if (!/20/.test(late)) throw new Error(`小张 late: ${late}`)
await shot(owner, 'rota2-attendance')
await owner.click('[data-mode=month]')
await owner.waitForSelector(`[data-testid=att-month] [data-att=wang1] td[data-day="${D}"].absent`)
await shot(owner, 'rota2-attendance-month')
step(`${D}: 小张 ${late.trim()}, 小王 absent`)

// ---- take it all away again ----
ok(await api(owner, 'PATCH', `${base}/attendance/${clocked.id}`, { void: true, reason: 'e2e' }), 'the clocking voided')
ok(await api(owner, 'PUT', `${rota}/cell`, { day: D, who: zhang, shifts: [] }), 'zhang then')
ok(await api(owner, 'PUT', `${rota}/cell`, { day: D, who: wang, shifts: [] }), 'wang then')
ok(await api(owner, 'POST', `${rota}/publish`, { week: M }), 'sent then')
ok(await api(owner, 'PUT', `${rota}/settings`, { hours_max: 48, grace: 5 }), 'the rules')
await emptyWeek(N)
ok(await api(owner, 'POST', `${rota}/publish`, { week: N }), 'next week emptied')
step('cleaned up')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('rota2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
