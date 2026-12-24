// 活动召集 v0.2 in a real browser (docs/MEETUP_GROUP_DESIGN.md, 第四批①):
// a host starts a meetup in Makati with its group and check-in left off (the
// default), six hours to sign up. 小安 joins the group from its page before
// signing up: the group's bar counts her time down and a gray line only she
// sees says so; the host's 管理 lists her under 还没报名. The clock warns her
// and lets her go when her time is up; signing up brings her back. The host
// then lets people in by asking: 小博 asks with a line, is let in, and is told.
// Times are moved in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-group.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
if (!process.env.DATABASE_URL) throw new Error('meetup-group.cjs moves the group\'s times: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
mkdirSync(SHOTS, { recursive: true })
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
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// the clock runs every few seconds: wait for what it does
async function until(what, f, ms = 40000) {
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
const told = (page, key) => until(`${key} told`, async () =>
  (await api(page, 'GET', '/customer/messages')).messages.find(x => x.key === key))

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

// ---- the host: its group on, six hours to sign up, check-in left off ----
const host = await open()
await host.goto(BASE + '/events/new')
await signIn(host)
await firstWords(host, `阿杰${stamp}`)
await host.waitForSelector(tid('meetup-form'))
const title = `周日羽毛球 ${stamp}`
await host.click('[data-cat=sport]')
await host.fill(tid('meetup-f-title'), title)
await host.fill(tid('meetup-f-intro'), '周日早上一起打球，新手也欢迎。想来的先进群问问。')
await host.click(tid('meetup-f-next'))
const d = new Date(Date.now() + 3 * 86400e3)
const pad = (n) => String(n).padStart(2, '0')
await host.fill(tid('meetup-f-starts'), `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T09:00`)
await host.click(tid('meetup-f-map'))
await host.click(tid('pin-confirm') + ':not([disabled])')
await host.fill(tid('meetup-f-place'), '罗哈斯公园球场')
await host.fill(tid('meetup-f-max'), '8')
await host.click(tid('meetup-f-next'))
expect(!(await host.isChecked(tid('meetup-f-checkin'))), 'check-in is off unless the host turns it on (HZ69)')
await host.check(tid('meetup-f-group'))
await host.waitForSelector(tid('meetup-f-group-ask'))
expect(!(await host.isChecked(tid('meetup-f-group-ask'))), 'at a public place anyone may join first (HZ76)')
await host.click('[data-hours="6"]')
await host.locator(tid('meetup-f-group-card')).scrollIntoViewIfNeeded()
await shot(host, 'hz-47-form-group')
await host.click(tid('meetup-f-publish'))
await host.waitForSelector(tid('meetup-notes'))
await host.click(tid('meetup-notes-ok'))
await host.waitForURL(u => /^\/events\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(host.url()).pathname.split('/')[2]
const m = await api(host, 'GET', `/meetups/${code}`)
expect(m.checkin === false && m.group_on && m.group_hours === 6 && !m.group_ask, `as set: ${JSON.stringify({ checkin: m.checkin, group_on: m.group_on, hours: m.group_hours, ask: m.group_ask })}`)
// a new account's first ones wait for the platform: let it out
sql(`UPDATE posts SET status = 'published', held = false WHERE meetup_id = ${m.id}`)
step('the host starts a meetup with its group, six hours to sign up; check-in is left off')

// ---- 小安 joins its group before signing up ----
const ann = await open()
await ann.goto(`${BASE}/events/${code}`)
await ann.waitForSelector(`${tid('meetup-pre')}[data-state=open]`)
await ann.locator(tid('meetup-pre')).scrollIntoViewIfNeeded()
await shot(ann, 'hz-48-page-pre')
await ann.click(tid('meetup-pre-join'))
await signIn(ann)
// back from signing in on the sheet she was opening
await ann.waitForSelector(`${tid('meetup-pre-sheet')}[data-ask=false]`)
expect((await ann.innerText(tid('meetup-pre-time'))).includes('6 小时'), 'the sheet says her six hours')
await shot(ann, 'hz-49-pre-sheet')
await ann.click(tid('meetup-pre-go'))
await firstWords(ann, `小安${stamp}`)
await ann.waitForURL(u => /^\/groups\/\d+$/.test(u.pathname))
const gid = Number(new URL(ann.url()).pathname.split('/')[2])
await ann.waitForSelector(tid('gc-meetup-pre'))
expect(/小时/.test(await ann.innerText(tid('gc-meetup-left'))), 'the bar counts her time down')
await ann.waitForSelector(tid('gc-pre-line'))
await ann.fill(tid('gc-input'), '你好，第一次打，需要自己带球拍吗？')
await ann.click(tid('gc-send'))
await ann.locator('text=需要自己带球拍吗').first().waitFor()
await shot(ann, 'hz-50-group-pre')
const annID = sql(`SELECT customer_id FROM chat_group_members WHERE group_id = ${gid} AND left_at IS NULL AND meetup_until IS NOT NULL`)
expect(/^\d+$/.test(annID), `one not signed up in the group: ${annID}`)
step('小安 joins its group from its page before signing up; the bar counts her six hours down')

// ---- the host's 管理 and the group's members say who has not signed up ----
await host.goto(`${BASE}/events/${code}/manage`)
await host.waitForSelector(tid('meetup-group-pre'))
expect((await host.innerText(tid('meetup-group-pre'))).includes(`小安${stamp}`), 'listed under 还没报名')
await host.locator(tid('meetup-group-card')).scrollIntoViewIfNeeded()
await shot(host, 'hz-51-manage-group')
await host.goto(`${BASE}/groups/${gid}/members`)
await host.waitForSelector(tid('ugm-pre'))
await shot(host, 'hz-52-members-pre')
step('the host\'s 管理 and the group\'s members list her under 还没报名')

// ---- the clock: a warning, then she is let go; signing up brings her back ----
sql(`UPDATE chat_group_members SET joined_at = now() - interval '5 hours', meetup_until = now() + interval '90 minutes' WHERE group_id = ${gid} AND customer_id = ${annID}`)
await told(ann, 'meetup.group_soon')
sql(`UPDATE chat_group_members SET meetup_until = now() - interval '1 minute' WHERE group_id = ${gid} AND customer_id = ${annID}`)
await told(ann, 'meetup.group_out')
expect((await api(ann, 'GET', `/meetups/${code}`)).my_group === 'out', 'let go')
await ann.goto(`${BASE}/events/${code}`)
await ann.waitForSelector(`${tid('meetup-pre')}[data-state=out]`)
await ann.click(tid('meetup-join'))
await ann.waitForSelector(tid('meetup-join-sheet'))
await ann.check(tid('meetup-promise'))
await ann.click(tid('meetup-join-go'))
await ann.waitForSelector(tid('meetup-mine'))
await until('back in its group', async () => (await api(ann, 'GET', `/meetups/${code}`)).my_group === 'in', 10000)
await ann.waitForSelector(tid('meetup-group'))
step('the clock warns her, lets her go when her time is up; signing up brings her back')

// ---- by asking: 小博 asks with a line, is let in and told ----
await host.goto(`${BASE}/events/${code}/manage`)
await host.check(tid('meetup-group-ask'))
await until('asking on', async () => (await api(host, 'GET', `/meetups/${code}`)).group_ask === true, 10000)
const bob = await open()
await bob.goto(`${BASE}/events/${code}`)
await bob.click(tid('meetup-pre-join'))
await signIn(bob)
await bob.waitForSelector(`${tid('meetup-pre-sheet')}[data-ask=true]`)
await bob.fill(tid('meetup-pre-note'), '我是小博，打了两年羽毛球')
await bob.click(tid('meetup-pre-go'))
await firstWords(bob, `小博${stamp}`)
await bob.waitForSelector(`${tid('meetup-pre')}[data-state=asked]`)
await shot(bob, 'hz-53-asked')
await host.reload()
await host.waitForSelector(tid('meetup-group-ask-row'))
expect((await host.innerText(tid('meetup-group-ask-row'))).includes('打了两年羽毛球'), 'the host reads his line')
await host.locator(tid('meetup-group-ask-row')).scrollIntoViewIfNeeded()
await shot(host, 'hz-54-manage-ask')
await host.click(tid('meetup-group-let-in'))
await host.waitForSelector(tid('meetup-group-ask-row'), { state: 'detached' })
await told(bob, 'meetup.group_in')
await bob.reload()
await bob.waitForSelector(`${tid('meetup-pre')}[data-state=pre]`)
step('the host lets people in by asking: 小博 asks with a line, is let in and told')

if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup-group: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
