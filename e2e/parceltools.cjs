// 快递集运第四批（上）提效 (docs/PARCEL_DESIGN.md §19). The seed's parcel
// forwarder (parcel, owner15 鹏程集运): the owner chooses 100 × 150 label paper
// and prints a test label; adds someone from a partner warehouse (the
// warehouse post, "合作方": the marks, not the customers). They sign in to the
// work app: the desk shows marks without names; they import the partner's
// sheet (a forecast parcel, one by the mark, one nobody's with a photo link,
// one without a weight) and print a parcel's label, which carries the mark and
// no name. The owner imports an upstream line's steps for a batch that has
// left and is told a batch still loading cannot take one.
// Usage: BASE_URL=http://localhost:8080 node e2e/parceltools.cjs   (needs seed data, after parcel.cjs)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { sheet } = require('./xlsx.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const stamp = Date.now().toString().slice(-9)
const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, password = 'demo1234', next = '') {
  await page.goto(BASE + '/login' + (next ? '?next=' + next : ''))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', password)
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
// the label page last sent to print (a hidden frame)
async function printed(page) {
  const frame = page.locator('iframe[data-label-print]')
  await frame.waitFor({ state: 'attached' })
  return { size: await frame.getAttribute('data-label-print'), html: await frame.evaluate(f => f.contentDocument.documentElement.outerHTML) }
}

try {
  // ---- the owner: label paper, a test label ----
  const own = await open({ width: 1366, height: 900 })
  await login(own, 'owner15')
  await own.goto(BASE + '/merchant/parcel/setup')
  await own.click('[data-tab="settings"]')
  await own.selectOption(tid('st-label-size'), '100x150')
  expect(!(await own.locator(tid('st-label-name')).isChecked()), 'labels carry the mark only by default')
  await own.click(tid('st-save'))
  await own.waitForSelector(`${tid('setup-notice')}:has-text("已保存")`)
  await own.click(tid('st-label-try'))
  let p = await printed(own)
  expect(p.size === '100x150' && p.html.includes('size: 100mm 150mm') && p.html.includes('<svg'), 'the test label on 100 × 150 with a QR code')
  await shot(own, 'parceltools-01-label')
  step('the owner chose 100 × 150 label paper and printed a test label (a QR code, the mark only)')

  // ---- someone from a partner warehouse ----
  const user = 'yiwu' + stamp
  await own.goto(BASE + '/merchant/staff')
  await own.click(tid('staff-new'))
  const form = own.locator(tid('staff-form'))
  await form.locator('input[name=display_name]').fill('义乌合作仓 小王')
  await form.locator('input[name=username]').fill(user)
  await form.locator('input[name=password]').fill('partner123')
  await form.locator('[data-post="warehouse"]').click()
  await form.locator(tid('post-partner')).check()
  await shot(own, 'parceltools-02-partner')
  await form.locator(tid('staff-save')).click()
  await own.waitForSelector(tid('staff-notice'))
  const staffRow = own.locator('tr', { hasText: '义乌合作仓 小王' })
  expect((await staffRow.innerText()).includes('合作方'), 'the staff list says the post is a partner\'s')
  step('the owner added 义乌合作仓 小王 with the warehouse post, from a partner')

  // ---- the partner's desk: marks, no names ----
  const wh = await open({ width: 390, height: 844 })
  await login(wh, user, 'partner123', '/work/parcel/desk')
  await wh.goto(BASE + '/work/parcel/desk')
  await wh.waitForSelector(tid('work-parcel'))
  await wh.click('[data-view="all"]')
  await wh.waitForSelector(tid('desk-row'))
  const all = await wh.locator(tid('desk-row')).allInnerTexts()
  expect(!all.some(s => /Lin|E2E 集运/.test(s)), 'the partner sees no customer names: ' + all.slice(0, 3).join(' / '))
  const marks = all.map(s => s.match(/\b([A-Z]{1,6}\d{6})\b/)).filter(Boolean).map(m => m[1])
  expect(marks.length > 0, 'the desk shows the marks')
  const mark = marks[0]
  await wh.click('[data-view="forecast"]')
  await wh.waitForTimeout(300)
  const forecast = await wh.locator(tid('desk-row')).first().getAttribute('data-tracking').catch(() => null)
  step(`the partner's desk shows marks (${mark}), no customer names`)

  // ---- the partner's sheet ----
  const T1 = 'YTP' + stamp + '1', T2 = 'ZTP' + stamp + '2', T3 = 'JDP' + stamp + '3'
  const rows = [['快递单号', '唛头', '重量(kg)', '长宽高(cm)', '库位', '照片链接']]
  if (forecast) rows.push([forecast, '', 1.1, '', 'Y-01', ''])
  rows.push([T1, mark, 0.8, '30×20×10', 'Y-02', ''], [T2, '', 2, '', 'Y-03', 'https://wh.example.com/p/' + stamp + '.jpg'], [T3, '', '', '', '', ''])
  await wh.click(tid('desk-import'))
  await wh.waitForSelector(tid('import-sheet'))
  await wh.setInputFiles(tid('import-file'), { name: 'yiwu.xlsx', mimeType: XLSX, buffer: sheet(rows) })
  await wh.waitForSelector(tid('import-counts'))
  const got = await wh.locator(tid('import-row')).evaluateAll(rs => rs.map(r => ({ result: r.dataset.result, text: r.innerText })))
  const want = [...(forecast ? ['in'] : []), 'in', 'unknown', 'error']
  expect(JSON.stringify(got.map(r => r.result)) === JSON.stringify(want), 'each row read: ' + JSON.stringify(got))
  const byMark = got[forecast ? 1 : 0]
  expect(byMark.text.includes(mark) && !/Lin|E2E/.test(byMark.text), 'the row by the mark shows the mark only: ' + byMark.text)
  expect(got[got.length - 1].text.includes('重量'), 'the row without a weight says why: ' + got[got.length - 1].text)
  await shot(wh, 'parceltools-03-import')
  await wh.click(tid('import-go'))
  await wh.waitForSelector(tid('import-done'))
  await wh.click(`${tid('import-sheet')} .sheet-head button`)
  step(`the partner imported the sheet: ${want.length - 1} rows in (${forecast ? 'a forecast one, ' : ''}one by the mark, one unclaimed with a photo link), the one without a weight left out`)

  await wh.click('[data-view="today"]')
  const row1 = wh.locator(`${tid('desk-row')}[data-tracking="${T1}"]`)
  await row1.waitFor()
  expect((await row1.innerText()).includes(mark), 'the imported parcel is the member\'s')
  await wh.locator(`${tid('desk-row')}[data-tracking="${T2}"] ${tid('desk-photo-link')}`).waitFor()
  await row1.locator(tid('desk-row-print')).click()
  p = await printed(wh)
  expect(p.size === '100x150' && p.html.includes(mark) && p.html.includes(T1) && !/Lin|E2E/.test(p.html), 'the label: the mark, the number, no name')
  await shot(wh, 'parceltools-04-desk')
  step('the parcel by the mark is on the desk; its label carries the mark and the tracking number, no name; the unclaimed one links its photo')

  // ---- the owner: an upstream line's steps ----
  await own.goto(BASE + '/merchant/parcel/batches')
  await own.click(tid('batch-new'))
  await own.selectOption(tid('nb-line'), { label: '空运普货' })
  await own.click(tid('nb-create'))
  await own.waitForSelector(tid('batch-panel'))
  const batches = await own.locator(tid('batch-row')).evaluateAll(rs => rs.map(r => ({ no: r.dataset.no, text: r.innerText })))
  const loading = batches.find(b => b.text.includes('装货中'))
  const gone = batches.find(b => !b.text.includes('装货中'))
  expect(loading, 'a batch still loading')
  const at = new Date(Date.now() + 8 * 3600e3 - 2 * 3600e3).toISOString().slice(0, 16).replace('T', ' ') // two hours ago in Beijing
  const steps = [['批次号', '时间', '节点', '说明'], [loading.no, at, '到港', '']]
  if (gone) steps.push([gone.no, at, '到港', '等提货'])
  await own.click(tid('batch-import'))
  await own.waitForSelector(tid('import-sheet'))
  await own.setInputFiles(tid('import-file'), { name: 'steps.xlsx', mimeType: XLSX, buffer: sheet(steps) })
  await own.waitForSelector(tid('import-counts'))
  const read = await own.locator(tid('import-row')).evaluateAll(rs => rs.map(r => ({ result: r.dataset.result, text: r.innerText })))
  expect(read[0].result === 'error' && read[0].text.includes('还没出库'), 'a batch still loading takes no step: ' + read[0].text)
  if (gone) {
    expect(read[1].result === 'step' && read[1].text.includes('到港'), 'the step read: ' + read[1].text)
    await own.click(tid('import-go'))
    await own.waitForSelector(tid('import-done'))
  }
  await shot(own, 'parceltools-05-steps')
  step(gone ? `the owner imported a step (at the port) for ${gone.no}; ${loading.no}, still loading, cannot take one` : `${loading.no}, still loading, cannot take a step`)
} catch (e) {
  console.error(e)
  process.exitCode = 1
} finally {
  if (errors.length) { console.error('page errors:\n' + errors.join('\n')); process.exitCode = 1 }
  await browser.close()
}
})()
