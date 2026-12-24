// 活动召集 on the day and after, in a real browser (docs/MEETUP_DESIGN.md
// §20.3, 第二批①): a meetup in Makati with three going; an hour before its
// start the host opens 签到 and its code of the minute; one going opens the
// code's link and taps 我到了; another shows their own four digits, which
// the host types; 加到日历 gives a Google link and a file. After its end the
// host marks the third 没来, who says why on its page; the platform's 没来申诉
// tab lifts it. The one who came shares photos (晒一晒), in the feed too,
// where the post carries the meetup's name.
// Times are moved in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/meetup-day.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
if (!process.env.DATABASE_URL) throw new Error('meetup-day.cjs moves the meetup\'s times: it needs DATABASE_URL')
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
// the meetup's times moved: starting in so many minutes, two hours long
function startsIn(id, minutes) {
  sql(`UPDATE meetups SET starts_at = now() + interval '${minutes} minutes', ends_at = now() + interval '${minutes + 120} minutes',
    closes_at = now() + interval '${minutes - 60} minutes', told = array_append(told, 'closed'),
    status = CASE WHEN status = 'open' THEN 'on' ELSE status END WHERE id=${id}`)
}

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

// ---- a meetup with three going ----
const host = await open()
await host.goto(BASE + '/events/new')
await signIn(host)
await firstWords(host, `阿杰${stamp}`)
await host.waitForSelector(tid('meetup-form'))
const title = `公园羽毛球 ${stamp}`
const m = await api(host, 'POST', '/customer/meetups', { title, category: 'sport', intro: '周日早上一起打球，新手也欢迎。',
  starts_at: new Date(Date.now() + 30 * 3600e3).toISOString(), place_kind: 'public', place_name: '罗哈斯公园球场',
  at: [MAKATI.latitude + 0.002, MAKATI.longitude], max_people: 8, fee_kind: 'free', notes_ok: true })
sql(`UPDATE posts SET status = 'published' WHERE meetup_id = ${m.id}`)
expect((await api(host, 'GET', `/meetups/${m.code}`)).checkin === false, 'check-in is off unless the host turns it on (HZ69)')
const people = {}
for (const who of ['小安', '小博', '小晨']) {
  const p = await open()
  await p.goto(`${BASE}/events/${m.code}`)
  await p.click(tid('meetup-join'))
  await signIn(p)
  await p.waitForSelector(tid('meetup-join-sheet'))
  await p.check(tid('meetup-promise'))
  await p.click(tid('meetup-join-go'))
  await firstWords(p, `${who}${stamp}`)
  await p.waitForSelector(tid('meetup-mine'))
  people[who] = p
}
const { 小安: ann, 小博: bob, 小晨: cara } = people
// 加到日历: Google's link and a file
await ann.click(tid('meetup-cal-open'))
await ann.waitForSelector(tid('meetup-cal'))
const google = await ann.getAttribute(tid('meetup-cal-google'), 'href')
expect(google.startsWith('https://calendar.google.com/calendar/render?action=TEMPLATE') && new URL(google).searchParams.get('text') === title, `Google's link: ${google}`)
await shot(ann, 'hz-13-calendar')
const [file] = await Promise.all([ann.waitForEvent('download'), ann.click(tid('meetup-cal-ics'))])
expect(/\.ics$/.test(file.suggestedFilename()), `the calendar file: ${file.suggestedFilename()}`)
step('three sign up from its page; 加到日历 gives Google\'s link and an .ics file')

// ---- an hour before: the host's code of the minute, 我到了, the four digits ----
startsIn(m.id, 30)
await host.goto(`${BASE}/events/${m.code}/manage`)
// check-in was left off: the host turns it on from managing it (HZ73)
await host.click(tid('meetup-ci-on'))
await host.waitForSelector(tid('meetup-ci-off'), { state: 'detached' })
expect((await api(host, 'GET', `/meetups/${m.code}`)).checkin === true, 'the host turned check-in on')
await host.click(tid('meetup-checkin-open'))
await host.waitForSelector(tid('meetup-checkin-qr'))
const path = await host.getAttribute(tid('meetup-checkin-qr'), 'data-path')
expect(path.startsWith(`/events/${m.code}?ci=`), `the code's link: ${path}`)
await shot(host, 'hz-14-checkin-host')
await ann.goto(BASE + path)
await ann.click(tid('meetup-im-here'))
await ann.waitForSelector(tid('meetup-arrived'))
await ann.locator(tid('meetup-day')).scrollIntoViewIfNeeded()
await shot(ann, 'hz-15-im-here')
await bob.goto(`${BASE}/events/${m.code}`)
await bob.waitForSelector(tid('meetup-pass'))
const pass = (await bob.innerText(tid('meetup-pass-code'))).replace(/\D/g, '')
expect(pass.length === 4, `bob's four digits: ${pass}`)
await bob.locator(tid('meetup-day')).scrollIntoViewIfNeeded()
await shot(bob, 'hz-16-my-pass')
await host.fill(tid('meetup-pass-input'), pass)
await host.click(tid('meetup-pass-go'))
await host.locator(tid('meetup-ci-note'), { hasText: `小博${stamp}` }).waitFor()
await host.locator(`${tid('meetup-checkin')} .row[data-here="1"]`).nth(1).waitFor()
step('an hour before, the host\'s 签到 shows the code of the minute; one opens it and taps 我到了, another\'s four digits are typed')

// ---- after its end: 没来, why, the platform lifts it ----
startsIn(m.id, -180)
await host.goto(`${BASE}/events/${m.code}/manage`)
await host.waitForSelector(tid('meetup-noshow-tip'))
await host.locator(`${tid('meetup-people-list')} .person`, { hasText: `小晨${stamp}` }).locator(tid('meetup-mark-noshow')).click()
await host.locator(`${tid('meetup-people-list')} .person`, { hasText: `小晨${stamp}` }).filter({ hasText: '已标没来' }).waitFor()
await shot(host, 'hz-17-noshow-host')
await cara.goto(`${BASE}/events/${m.code}`)
await cara.waitForSelector(tid('meetup-noshow'))
await cara.fill(tid('meetup-noshow-note'), '那天早上发烧了，在群里说过')
await cara.click(tid('meetup-noshow-say'))
await cara.waitForSelector(`${tid('meetup-noshow')}[data-state=said]`)
await cara.locator(tid('meetup-noshow')).scrollIntoViewIfNeeded()
await shot(cara, 'hz-18-noshow-said')
await admin.goto(BASE + '/admin/community/meetups?tab=noshows')
const appeal = admin.locator(`${tid('cyh-noshow')}[data-meetup="${m.id}"]`)
await appeal.waitFor()
expect((await appeal.innerText()).includes('那天早上发烧了'), 'what she said')
await shot(admin, 'hz-19-admin-noshows')
await appeal.locator(tid('cyh-ns-lift')).click()
await appeal.waitFor({ state: 'detached' })
await cara.reload()
await cara.waitForSelector(`${tid('meetup-noshow')}[data-state=lifted]`)
step('after its end the host marks the third 没来, she says why on its page, the platform\'s 没来申诉 lifts it')

// ---- 晒一晒: the one who came shares photos, in the feed too ----
await ann.goto(`${BASE}/events/${m.code}`)
await ann.waitForSelector(tid('meetup-shots'))
// a picture to share: the meetup's own cover
const picture = await ann.screenshot({ type: 'jpeg', quality: 80, clip: { x: 12, y: 64, width: 366, height: 206 } })
await ann.click(tid('meetup-shoot'))
await ann.waitForSelector(tid('meetup-shoot-sheet'))
await ann.setInputFiles(tid('meetup-shoot-input'), { name: 'court.jpg', mimeType: 'image/jpeg', buffer: picture })
await ann.fill(tid('meetup-shoot-body'), '打得很开心，下周再约！')
await ann.click(tid('meetup-shoot-go') + ':not([disabled])')
await ann.waitForSelector(tid('meetup-shot'))
await ann.locator(tid('meetup-shots')).scrollIntoViewIfNeeded()
await shot(ann, 'hz-20-shots')
// a new account's posts wait for the platform: let it out
sql(`UPDATE posts SET status = 'published' WHERE shot_of = ${m.id}`)
await ann.goto(BASE + '/plaza')
await ann.waitForSelector(tid('plaza'))
// the plaza settles on a city, or asks for one first; Makati either way
await ann.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
if (!(await ann.locator(tid('plaza-cities')).count())) await ann.click(tid('plaza-city'))
await ann.click(`${tid('city')}[data-id="${makati.id}"]`)
await ann.waitForSelector(tid('plaza-cities'), { state: 'detached' })
await ann.click('[data-tab=new]')
await ann.locator(tid('card-shot'), { hasText: title }).first().waitFor()
await shot(ann, 'hz-21-feed-shot')
step('the one who came shares photos from its page, in the feed too with the meetup\'s name')

if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: makati.open, slug: makati.slug })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('meetup-day: all steps passed')
})().catch(e => { console.error(e); process.exit(1) })
