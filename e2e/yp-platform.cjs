// 黄页 the platform's own part in a real browser (docs/YELLOW_PAGES_DESIGN.md
// §22.7, the third batch's second part): the platform's 常用电话 tab has the
// Philippines' numbers; 911 not checked for 90 days is red with its count on
// the tab until 核对过了; a Makati consulate line is added for that city. A
// neighbour on a phone finds 常用电话 under the directory (the country's
// first, then Makati's), on a computer beside it. The platform lists the
// embassy itself (平台登记, a category only it lists): 平台核实 at once, its
// number on its page with no 看电话, 平台登记 under it; changed, checked
// again and deleted from the 平台登的 tab, its page gone.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/yp-platform.cjs   (needs seed data)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('yp-platform.cjs puts a check 100 days back: it needs DATABASE_URL')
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
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// the channel settles on a city, or asks for one first
async function toMakati(page, id) {
  await page.waitForSelector(tid('yp-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=yp-directory]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('yp-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.waitForSelector(tid('yp-directory'))
}

// ---- the platform: Makati's plaza open, the directory open in the Philippines ----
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
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })

// ---- 常用电话: the Philippines' three, 911 due, a Makati line added ----
sql(`UPDATE yp_hotlines SET checked_at = current_date - 100 WHERE country_code = 'PH' AND phone = '911'`)
await admin.goto(BASE + '/admin/community/yp?tab=hotlines')
await admin.waitForSelector(tid('cyy-hot-due'))
await admin.fill(tid('cyh-country'), 'PH')
const due = admin.locator(`${tid('cyh-row')}[data-due="1"]`)
await due.first().waitFor()
expect((await due.first().innerText()).includes('911'), '911 due on the tab')
expect((await admin.locator(tid('cyh-row')).count()) >= 3, 'the Philippines\' numbers')
await shot(admin, 'yp-pl-01-hotlines-due')
await due.first().locator(tid('cyh-check')).click()
await admin.waitForSelector(`${tid('cyh-row')}[data-due="1"]`, { state: 'detached' })
await admin.waitForSelector(tid('cyy-hot-due'), { state: 'detached' })
step('常用电话: the Philippines\' numbers; 911 not checked for 90 days is red with its count on the tab until 核对过了')

await admin.click(tid('cyh-add'))
await admin.fill(tid('cyh-f-cc'), 'PH')
await admin.selectOption(tid('cyh-f-city'), String(makati.id))
await admin.fill(tid('cyh-f-zh'), `马卡蒂市警察局 ${stamp}`)
await admin.fill(tid('cyh-f-phone'), '+63 2 8899 1234')
await admin.click(tid('cyh-save'))
await admin.waitForSelector(tid('cyh-form'), { state: 'detached' })
await admin.locator(tid('cyh-row'), { hasText: `马卡蒂市警察局 ${stamp}` }).waitFor()
step('a Makati line added for that city alone')

// ---- a neighbour finds them under the directory, beside it on a computer ----
const wu = await open()
await wu.goto(BASE + '/directory')
await toMakati(wu, makati.id)
const hot = wu.locator(tid('yp-hotlines'))
await hot.waitFor()
const lines = await hot.locator(tid('yp-hotline')).allInnerTexts()
expect(lines[0].includes('911'), `the country's first: ${lines}`)
expect(lines.some(l => l.includes(`马卡蒂市警察局 ${stamp}`)), 'Makati\'s own')
expect(await hot.locator(`${tid('yp-hotline')}[href="tel:911"]`).count() === 1, 'a tap calls it')
await hot.evaluate(e => e.scrollIntoView({ block: 'center' }))
await shot(wu, 'yp-pl-02-hotlines-phone')
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/directory')
await toMakati(pc, makati.id)
await pc.waitForSelector(`.yh-side ${tid('yp-hotlines')}`)
await shot(pc, 'yp-pl-03-hotlines-pc')
step('常用电话 under the directory on a phone (the country\'s first, then Makati\'s), beside it on a computer')

// ---- the platform lists the embassy itself ----
await admin.goto(BASE + '/admin/community/yp?tab=platform')
await admin.click(tid('cyy-new'))
await admin.waitForSelector(tid('cyy-form'))
await admin.selectOption(tid('cyf-cat'), 'embassy')
const name = `中国驻菲律宾大使馆 ${stamp}`
await admin.fill(tid('cyf-name'), name)
await admin.fill(tid('cyf-phone0'), '+63 2 8231 1033')
await admin.fill(tid('cyf-address'), '4896 Pasay Road, Dasmariñas Village, Makati')
await admin.fill(tid('cyf-at'), `${MAKATI.latitude + 0.003}, ${MAKATI.longitude + 0.002}`)
await admin.click('[data-hm="week"]')
await shot(admin, 'yp-pl-04-platform-form')
await admin.click(tid('cyf-save'))
await admin.waitForSelector(tid('cyy-platform'))
expect((await admin.innerText(tid('cyy-detail'))).includes(name), 'listed, open on the tab')
const code = sql(`SELECT code FROM yp_entries WHERE name = '${name}' AND by_admin IS NOT NULL`)
expect(code.length === 8, 'its code')
step('平台登记: the embassy, a category only the platform lists, out at once')

const reader = await open()
await reader.goto(BASE + '/directory/' + code)
await reader.waitForSelector(tid('yp-entry-numbers'))
expect((await reader.innerText(tid('yp-entry-numbers'))).includes('8231'), 'its number on its page, no 看电话 first')
expect((await reader.innerText('.ye-confirm')).includes('平台登记'), '平台登记 under it')
expect((await reader.locator('.ymk.m-platform').count()) > 0, '平台核实')
await shot(reader, 'yp-pl-05-embassy-page')
step('its page: 平台核实, its number with no 看电话, 平台登记 under it')

// changed, checked again, deleted
await admin.click(tid('cyy-edit'))
await admin.waitForSelector(tid('cyy-form'))
await admin.fill(tid('cyf-tagline'), '领事保护 24 小时')
await admin.click(tid('cyf-save'))
await admin.waitForSelector(tid('cyy-platform'))
expect((await admin.innerText(tid('cyy-detail'))).includes('领事保护 24 小时'), 'changed')
await admin.click(tid('cyy-confirm'))
await admin.waitForFunction(() => document.querySelector('[data-testid=cyy-note]')?.textContent?.includes('核对'))
await admin.fill(tid('cyy-why'), '搬到新地址，另登一条')
await admin.click(tid('cyy-delete'))
await admin.waitForSelector(tid('cyy-detail'), { state: 'detached' })
const gone = await reader.request.get(BASE + '/api/v1/yp/entries/' + code)
expect(gone.status() === 404, 'its page gone')
step('changed, checked again and deleted from 平台登的')

expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('yp-platform: all good')
})().catch(e => { console.error(e); process.exit(1) })
