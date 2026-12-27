// 房产中介的 Excel 批量导入、导出和“复制一套” in a real browser
// (docs/HOMES_DESIGN.md FY53, §23.11): an agent signs up as 房产中介 and
// writes the PRC numbers; six pictures go up through the form's own photo
// step. On 房源 the agent opens 批量导入, downloads the template, and picks a
// sheet of five rows: a flat for rent (₱45,000, the point typed), a flat for
// sale (1850万, a Google Maps link, CCT, foreigners may buy), the first row
// again, a row whose 租售 says nothing known, and a presale with its handover
// and license to sell. The sheet is read first: three rows ready, row 4 the
// same home as row 2, row 5's 租售 wrong; 导入 3 套 lists the three, the
// store's first homes waiting for the platform as from the form. The same
// sheet again: all already up. 导出 Excel gives the store's homes in the same
// columns, and that sheet read back is the three homes already up. 复制一套
// on the flat for rent opens the form with its photos, not its floor; a
// bigger price and size make it another home. The platform lets the presale
// out and finds its license to sell on 执照核对 · 期房的预售许可 (FY58): the
// home says 平台查过 beside the number.
// Usage: BASE_URL=http://localhost:8080 node e2e/homes-import.cjs
//   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { patientReads } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')
const { sheet } = require('./xlsx.cjs')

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
await shot(ag, 'himport-01-signup')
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
step(`房源 takes the store's PRC REB number and the agent's own (${brandNo}, ${agentNo})`)

// ---- six pictures, up through the form's photo step ----
await ag.goto(BASE + '/merchant/homes/new')
await ag.waitForSelector(`${tid('home-form')}[data-step="1"]`)
await ag.waitForSelector(tid('home-f-who'))
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="2"]`)
const pics = []
for (let i = 1; i <= 6; i++) pics.push(await picture(ag, i, `flat-${i}.png`))
await ag.setInputFiles(tid('home-f-photo'), pics)
await ag.waitForFunction(() => document.querySelectorAll('[data-testid=home-f-photos] .ph img').length === 6)
const links = await ag.$$eval('[data-testid=home-f-photos] .ph img', els => els.map(e => e.getAttribute('src')))
expect(links.every(l => /^\/api\/v1\/images\/[0-9a-f]{16,64}$/.test(l)), 'the pictures are kept here: ' + links.join(' '))
step('six pictures go up through the form\'s photo step: ' + links.length + ' addresses of pictures kept here')

// ---- 批量导入: the template, then a sheet of four rows read first ----
await ag.goto(BASE + '/merchant/homes')
await ag.waitForSelector(tid('store-homes-empty'))
await ag.click(tid('store-homes-import'))
const sheetBox = ag.locator(tid('homes-import'))
await sheetBox.waitFor()
const tpl = await ag.request.get(BASE + await sheetBox.locator(tid('homes-import-template')).getAttribute('href'))
expect(tpl.ok() && /spreadsheetml/.test(tpl.headers()['content-type'] ?? ''), 'the template is an Excel file')
expect((await tpl.body()).subarray(0, 2).toString() === 'PK', 'and a real one')
const head = ['租售', '种类', '标题', '价钱', '位置', '楼盘', '楼层', '几房', '几卫', '面积', '家具', '预付月数', '押金月数', '中介费', '产权', '外国人能买', '照片链接', '电话', '交房年月', '预售许可号']
const phone = () => '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
const rentTitle = `Salcedo 两房 全配 近公园 ${stamp}`, saleTitle = `Rockwell 一房 CCT 外国人可买 ${stamp}`, preTitle = `BGC 期房 一房 2028 交房 ${stamp}`
const lts = `041-${stamp}`
const rows = [head,
  ['出租', '整租', rentTitle, 45000, '14.5605, 121.0244', `Salcedo Park ${stamp}`, 12, 2, 2, 68, '全配', 1, 2, '1个月', '', '', links.slice(0, 3).join('\n'), phone()],
  ['出售', '现房', saleTitle, '1850万', 'https://www.google.com/maps/place/Rockwell/@14.5640,121.0365,17z', `Rockwell Edades ${stamp}`, 20, 1, 1, 52, '', '', '', '不收', 'CCT', '能', links.slice(3).join(', '), phone()],
  ['出租', '整租', rentTitle, 45000, '14.5605, 121.0244', `Salcedo Park ${stamp}`, 12, 2, 2, 68, '全配', 1, 2, '1个月', '', '', links.slice(0, 3).join('\n'), phone()],
  ['出借', '整租', `Legaspi 一房 ${stamp}`, 30000, '14.5560, 121.0170', `Legaspi Towers ${stamp}`, 5, 1, 1, 40, '半配', 1, 2, '1个月', '', '', links.slice(0, 3).join('\n'), phone()],
  ['出售', '期房', preTitle, '980万', '14.5509, 121.0503', `Park Central ${stamp}`, '', 1, 1, 45, '', '', '', '不收', '合同', '能', links.slice(3).join('\n'), phone(), '2028-06', lts],
]
const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
const read = await Promise.all([
  ag.waitForResponse(r => /\/homes\/import\?apply=0/.test(r.url()) && r.request().method() === 'POST'),
  sheetBox.locator(tid('homes-import-file')).setInputFiles({ name: 'homes.xlsx', mimeType: XLSX, buffer: sheet(rows) }),
])
expect(read[0].ok(), 'the sheet is read: ' + read[0].status())
const rowOf = (n) => sheetBox.locator(`${tid('homes-import-row')}[data-row="${n}"]`)
await rowOf(6).waitFor()
const results = async () => Object.fromEntries(await Promise.all([2, 3, 4, 5, 6].map(async n => [n, await rowOf(n).getAttribute('data-result')])))
let got = await results()
expect(got[2] === 'new' && got[3] === 'new' && got[4] === 'error' && got[5] === 'error' && got[6] === 'new', 'three rows ready, two not: ' + JSON.stringify(got))
expect(/第 2 行/.test(await rowOf(4).locator(tid('homes-import-why')).innerText()), 'row 4 is row 2 again')
expect(/租售/.test(await rowOf(5).locator(tid('homes-import-why')).innerText()), 'row 5 says what 租售 takes')
expect(/₱45,000/.test(await rowOf(2).innerText()) && /3 张照片/.test(await rowOf(2).innerText()), 'row 2 reads as ₱45,000 with 3 photos')
expect(/₱18,500,000/.test(await rowOf(3).innerText()), 'row 3 reads 1850万 as ₱18,500,000')
expect(!(await ag.locator(tid('store-home')).count()), 'nothing is listed by reading the sheet')
await shot(ag, 'himport-02-read')
step('批量导入 gives the template; a sheet of five rows is read first: the rent (₱45,000), the sale (1850万 = ₱18,500,000, a Google Maps link) and the presale ready, row 4 the same home as row 2, row 5\'s 租售 wrong')

// ---- 导入 3 套: listed as from the form ----
await sheetBox.locator(tid('homes-import-go'), { hasText: '3' }).click()
await sheetBox.locator(tid('homes-import-done')).waitFor()
got = await results()
expect(['out', 'held'].includes(got[2]) && ['out', 'held'].includes(got[3]) && got[4] === 'error' && got[5] === 'error' && got[6] === 'held', 'the three are listed, the presale waiting: ' + JSON.stringify(got))
const rentCode = await rowOf(2).getAttribute('data-home'), saleCode = await rowOf(3).getAttribute('data-home'), preCode = await rowOf(6).getAttribute('data-home')
expect([rentCode, saleCode, preCode].every(c => /^[A-Z0-9]{8}$/.test(c)), 'each has its code: ' + rentCode + ' ' + saleCode + ' ' + preCode)
await shot(ag, 'himport-03-done')
await sheetBox.locator(tid('homes-import-close')).click()
await sheetBox.waitFor({ state: 'detached' })
// the store's first homes wait for the platform: 全部 lists them
await ag.click(`${tid('store-homes-tab')}[data-tab=all]`)
await ag.locator(`${tid('store-home')}[data-code="${rentCode}"]`).waitFor()
await ag.locator(`${tid('store-home')}[data-code="${saleCode}"]`).waitFor()
await ag.locator(`${tid('store-home')}[data-code="${preCode}"]`).waitFor()
const mine = await api(ag, 'GET', `/merchant/branches/${bid}/homes/one/${saleCode}`)
expect(mine.deal === 'sale' && mine.price === 1850000000 && mine.title_type === 'cct' && mine.foreign_ok === 'yes' && mine.photos.length === 3, 'the sale is as written: ' + JSON.stringify({ deal: mine.deal, price: mine.price, t: mine.title_type, f: mine.foreign_ok, p: mine.photos.length }))
expect(mine.photos.map(p => p.url).join() === links.slice(3).join(), 'with the pictures kept here, not copied again')
const pre = await api(ag, 'GET', `/merchant/branches/${bid}/homes/one/${preCode}`)
expect(pre.kind === 'presale' && pre.handover === '2028-06' && pre.license_no === lts && pre.renders.length === 3 && !pre.photos.length, 'the presale\'s pictures are its renders: ' + JSON.stringify({ k: pre.kind, h: pre.handover, l: pre.license_no, r: pre.renders.length, p: pre.photos.length }))
step(`导入 3 套 lists them (${rentCode} ${got[2]}, ${saleCode} ${got[3]}, ${preCode} ${got[6]}); the sale is ₱18,500,000, CCT, foreigners may buy, with its three pictures; the presale's are its renders`)

// ---- the same sheet again: both already up ----
await ag.click(tid('store-homes-import'))
await sheetBox.waitFor()
await sheetBox.locator(tid('homes-import-file')).setInputFiles({ name: 'homes.xlsx', mimeType: XLSX, buffer: sheet(rows) })
await rowOf(6).waitFor()
got = await results()
expect(got[2] === 'same' && got[3] === 'same' && got[6] === 'same', 'all are up already: ' + JSON.stringify(got))
expect(await rowOf(2).getAttribute('data-home') === rentCode, 'row 2 is ' + rentCode)
expect(await sheetBox.locator(tid('homes-import-go')).isDisabled(), 'nothing to import')
step('the same sheet again: rows 2, 3 and 6 are already up (' + rentCode + '), nothing to import')

// ---- 导出 Excel, and read back ----
await sheetBox.locator(tid('homes-import-close')).click()
const [dl] = await Promise.all([ag.waitForEvent('download'), ag.click(tid('store-homes-export'))])
expect(/^homes-\d{8}\.xlsx$/.test(dl.suggestedFilename()), 'the sheet out: ' + dl.suggestedFilename())
const out = await dl.path()
await ag.click(tid('store-homes-import'))
await sheetBox.waitFor()
await sheetBox.locator(tid('homes-import-file')).setInputFiles(out)
await sheetBox.locator(tid('homes-import-row')).nth(2).waitFor()
const back = await sheetBox.locator(tid('homes-import-row')).evaluateAll(els => els.map(e => [e.dataset.result, e.dataset.home]))
expect(back.length === 3 && back.every(([r]) => r === 'same'), 'the sheet out reads as the three homes already up: ' + JSON.stringify(back))
expect(back.map(([, h]) => h).sort().join() === [rentCode, saleCode, preCode].sort().join(), 'the same three')
await sheetBox.locator(tid('homes-import-close')).click()
step(`导出 Excel gives ${dl.suggestedFilename()} in the same columns; read back, it is the three homes already up`)

// ---- 复制一套: the photos, not the floor ----
await ag.locator(`${tid('store-home')}[data-code="${rentCode}"]`).locator(tid('store-home-copy')).click()
await ag.waitForURL(u => u.pathname === '/merchant/homes/new' && u.searchParams.get('copy') === rentCode)
await ag.locator(tid('home-copied'), { hasText: rentTitle }).waitFor()
await shot(ag, 'himport-04-copy')
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="2"]`)
expect(await ag.locator('[data-testid=home-f-photos] .ph img').count() === 3, 'the three photos are kept')
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="3"]`)
expect(await ag.inputValue(tid('home-f-building')) === `Salcedo Park ${stamp}`, 'the building is kept')
await ag.fill(tid('home-f-size'), '82')
await ag.click(tid('home-f-next'))
await ag.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await ag.fill(tid('home-f-price'), '52000')
const copyTitle = `Salcedo 三房 高层 看公园 ${stamp}`
await ag.fill(tid('home-f-title'), copyTitle)
await ag.click(tid('home-f-publish'))
await ag.waitForURL(u => u.pathname === '/merchant/homes')
await ag.click(`${tid('store-homes-tab')}[data-tab=all]`)
const copyRow = ag.locator(tid('store-home'), { hasText: copyTitle })
await copyRow.waitFor()
const copyCode = await copyRow.getAttribute('data-code')
expect(copyCode !== rentCode, 'a home of its own: ' + copyCode)
const copy = await api(ag, 'GET', `/merchant/branches/${bid}/homes/one/${copyCode}`)
expect(copy.size_sqm === 82 && copy.price === 5200000 && copy.floor == null, 'its size and price, no floor: ' + JSON.stringify({ s: copy.size_sqm, p: copy.price, f: copy.floor }))
expect(copy.photos.map(p => p.url).join() === links.slice(0, 3).join(), 'the photos of the one copied')
await shot(ag, 'himport-05-list')
step(`复制一套 opens the form with ${rentCode}'s photos and building, not its floor; 82㎡ at ₱52,000 lists ${copyCode}`)

// ---- the platform lets the presale out and looks its license to sell up (FY58) ----
const waiting = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${preCode}`)).homes.find(h => h.code === preCode)
expect(waiting && waiting.case_id, `${preCode} waits with a case`)
await api(admin, 'POST', `/admin/community/cases/${waiting.case_id}/decide`, { decision: 'keep' })
const reader = await open()
await reader.goto(BASE + '/homes/' + preCode)
await reader.locator(`${tid('home-needs')} [data-need=presale_no]`, { hasText: lts }).waitFor()
expect(!(await reader.locator(tid('home-presale-checked')).count()), 'not looked up yet')
expect(/没有替你查过/.test(await reader.locator(`${tid('home-needs')} [data-need=presale_no]`).innerText()), 'and the page says so')
await admin.goto(BASE + '/admin/community/homes?tab=licenses')
await admin.waitForSelector(tid('cyh-licenses'))
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-licenses?') && r.url().includes('of=presale')), admin.click(tid('cyl-k-presale'))])
await Promise.all([admin.waitForResponse(r => r.url().includes('/homes-licenses?') && r.url().includes(preCode)), admin.fill(tid('cyl-q'), preCode)])
const preRow = admin.locator(`${tid('cyl-row')}[data-of=presale]`, { hasText: lts })
await preRow.waitFor()
expect((await preRow.innerText()).includes(preTitle), 'the row names the home')
await shot(admin, 'himport-06-presale')
await Promise.all([admin.waitForResponse(r => /\/homes-licenses\/\d+\/check$/.test(r.url()) && r.ok()), preRow.locator(tid('cyl-check')).click()])
await admin.uncheck(tid('cyl-todo'))
await admin.locator(`${tid('cyl-row')}[data-of=presale][data-fresh=true]`, { hasText: lts }).waitFor()
await reader.reload()
await reader.locator(tid('home-presale-checked'), { hasText: '平台查过' }).waitFor()
await reader.locator(tid('home-presale-checked')).evaluate(e => e.scrollIntoView({ block: 'center' }))
await shot(reader, 'himport-07-presale-page')
step(`the platform lets ${preCode} out; 执照核对 · 期房的预售许可 lists ${lts} with the home, 核对过 marks it, and the page says 平台查过 beside the number`)

expect(!errors.length, 'no page errors: ' + errors.join(' | '))
await browser.close()
console.log('homes-import: all good')
})().catch(e => { console.error(e); process.exit(1) })
