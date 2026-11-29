// Work shifts in a real browser (docs/SHIFT_DESIGN.md §4): the owner switches
// shifts on in the settings, sets the times, sees what cannot be saved and
// when a change starts; the back office shows the running shift.
// Usage: BASE_URL=http://localhost:8080 node e2e/workshifts.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', deviceScaleFactor: 2 })
const owner = await ctx.newPage()
owner.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
owner.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }

await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))

await owner.goto(BASE + '/merchant/settings?lang=zh')
const card = owner.locator('[data-testid=work-shifts]')
await card.waitFor()
await card.scrollIntoViewIfNeeded()
const check = () => card.locator('[data-testid=ws-check]').innerText()
const save = async (says) => {
  await card.locator('[data-testid=ws-save]').click()
  const dlg = owner.locator('[data-testid=ws-confirm]')
  await dlg.waitFor()
  if (says) expect((await dlg.innerText()).includes(says), `the question says "${says}": ` + await dlg.innerText())
  await owner.click('[data-testid=ws-confirm-save]')
  await card.locator('.banner.ok', { hasText: '已保存' }).waitFor()
}

// three shifts round the clock
await card.locator('[data-testid=ws-on]').check()
await card.locator('[data-testid=ws-preset-3]').click()
expect((await check()).includes('24 小时都有班'), 'three shifts cover the day: ' + await check())
expect(await card.locator('[data-testid=ws-bar] > div').count() === 3, 'the bar has three blocks')
step('the three-shift preset covers 24 hours')

// overlapping times are refused before anything is sent
await card.locator('[data-testid=ws-row-1] input[type=time]').first().fill('16:00')
expect((await check()).includes('重叠'), 'an overlap is pointed out: ' + await check())
await card.locator('[data-testid=ws-save]').click()
await card.locator('[data-testid=ws-error]').waitFor()
expect(await owner.locator('[data-testid=ws-confirm]').count() === 0, 'nothing is asked while the times are wrong')
step('overlapping shifts cannot be saved')

await card.locator('[data-testid=ws-preset-3]').click()
await save()
expect((await card.locator('[data-testid=ws-state]').innerText()).includes('已开启'), 'the card says on')
await owner.waitForSelector('[data-testid=nav-shift]')
const nav = await owner.locator('[data-testid=nav-shift]').innerText()
expect(/早班|中班|晚班/.test(nav), 'the side bar shows the running shift: ' + nav)
await owner.screenshot({ path: `${SHOTS}/ws-01-three-shifts.png` })
step('shifts are on and the running shift is in the side bar: ' + nav.trim())

// new times wait for the next shift day
await card.locator('[data-testid=ws-preset-2]').click()
await card.locator('[data-testid=ws-row-1] input[type=time]').nth(1).fill('06:00')
expect((await check()).includes('06:00–09:00'), 'the gap is named: ' + await check())
await save('下一个班次日')
const pending = await card.locator('[data-testid=ws-pending]').innerText()
expect(pending.includes('09:00') && pending.includes('生效'), 'the waiting version is shown: ' + pending)
expect(/早班|中班|晚班/.test(await owner.locator('[data-testid=nav-shift]').innerText()), 'today keeps its shifts')
await owner.screenshot({ path: `${SHOTS}/ws-02-new-times.png` })
step('new times start with the next shift day: ' + pending.trim())

// after a reload the card shows what was saved last
await owner.reload()
await card.waitFor()
await card.locator('[data-testid=ws-row-1]').waitFor()
expect(await card.locator('[data-testid=ws-row-0] input[type=time]').first().inputValue() === '09:00', 'the saved times come back')
expect(await card.locator('[data-testid^=ws-row-]').count() === 2, 'two shifts are listed')
step('the saved version is what the owner edits next')

// Finance → shift report: the day with its shifts side by side, one shift's
// details, the period with its chart, and the Excel file
await owner.click('[data-testid=nav-fin]').catch(() => {})
await owner.locator('[data-testid=nav-shifts]').waitFor()
await owner.goto(BASE + '/merchant/shifts?lang=zh')
const table = owner.locator('[data-testid=wr-table]')
await table.waitFor()
const heads = await table.locator('thead th').allInnerTexts()
expect(heads.length === 5 && heads.some(h => h.includes('早班')) && heads[4].includes('全天合计'), 'three shifts and the day: ' + heads.join('|'))
expect((await owner.locator('[data-testid=wr-stretch]').innerText()).includes('08:00'), 'the day says when it starts')
expect(await owner.locator('[data-testid=wr-cards] .wrcard').count() === 4, 'a card for every shift and for the day')
for (const row of ['orders', 'sales', 'takings', 'refunds', 'net', 'drawer'])
  expect(await table.locator(`tr[data-row=${row}] td`).count() === 5, 'the row ' + row)
await table.locator('[data-testid^=wr-detail-]').first().click()
const detail = owner.locator('[data-testid=wr-detail]')
await detail.waitFor()
expect((await detail.innerText()).includes('钱箱应有现金'), 'a shift has its drawer')
await owner.screenshot({ path: `${SHOTS}/ws-03-report-day.png`, fullPage: true })
step('the shift report shows the day by shift, with one shift\'s details')

// counting the drawer at the end of a shift, from the report; the side bar
// opens the same sheet
expect(await detail.locator('[data-testid=wr-staff]').count() === 1, 'a shift lists its people')
await owner.click('[data-testid=wr-count]')
const sheet = owner.locator('[data-testid=shift-count]')
await sheet.waitFor()
await sheet.locator('[data-testid=wc-open]').first().click()
await sheet.locator('[data-testid=wc-amount]').fill('123.45')
await sheet.locator('[data-testid=wc-save]').click()
await sheet.locator('[data-testid=wc-state]', { hasText: /^已点/ }).first().waitFor()
expect((await sheet.innerText()).includes('123.45'), 'the count is shown: ' + await sheet.innerText())
await owner.screenshot({ path: `${SHOTS}/ws-05-count.png` })
await sheet.locator('.sheet-head button').click()
await table.locator('tr[data-row=count] .tag', { hasText: /^已点/ }).first().waitFor()
await owner.click('[data-testid=nav-shift]')
await sheet.waitFor()
await sheet.locator('.sheet-head button').click()
step('a shift is counted from the report, and the side bar opens the same sheet')

// attendance and the work summaries can be narrowed to one shift
await owner.goto(BASE + '/merchant/staff/attendance?lang=zh')
await owner.locator('[data-testid=att-ws-filter]').waitFor()
for (const [path, id] of [['kitchen', 'kitchen-report'], ['riders', 'rider-report']]) {
  await owner.goto(BASE + `/merchant/staff/${path}?lang=zh`)
  await owner.locator(`[data-testid=${id}]`).waitFor()
  const pickShift = owner.locator('[data-testid=ws-filter]')
  await pickShift.waitFor()
  const asked = owner.waitForResponse(r => r.url().includes(`/reports/${path}?`) && r.url().includes('shift='))
  await pickShift.selectOption({ index: 1 })
  expect((await asked).ok(), `the ${path} summary of one shift loads`)
  expect((await owner.locator('[data-testid=export]').getAttribute('href')).includes('shift='), 'the export keeps the shift')
}
step('attendance and both work summaries have the shift filter')
await owner.goto(BASE + '/merchant/shifts?lang=zh')
await table.waitFor()

await owner.click('[data-testid=wr-mode-range]')
await owner.locator('[data-testid=wr-chart]').waitFor()
expect(await owner.locator('[data-testid=wr-days] tbody tr').count() >= 1, 'the period lists its days')
const xlsx = await owner.request.get(BASE + await owner.locator('[data-testid=wr-export]').getAttribute('href'))
expect(xlsx.ok() && (await xlsx.body()).length > 500, 'the Excel file comes')
await owner.screenshot({ path: `${SHOTS}/ws-04-report-range.png`, fullPage: true })
step('the period shows sales by shift with a chart, and exports to Excel')

await owner.goto(BASE + '/merchant/settings?lang=zh')
await card.waitFor()
await card.locator('[data-testid=ws-row-1]').waitFor()

// tidy up: off again, so that the other browser tests see the store as it was
await card.locator('[data-testid=ws-on]').uncheck()
await save('关闭')
expect((await card.locator('[data-testid=ws-state]').innerText()).includes('未开启'), 'the card says off')
expect((await card.locator('[data-testid=ws-pending]').innerText()).includes('关闭'), 'the end is announced')
step('shifts are switched off from the next shift day')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('work shifts: all passed')

})().catch(e => { console.error(e); process.exit(1) })
