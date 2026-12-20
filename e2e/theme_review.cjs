// The platform's review of a store template (docs/STORE_THEME_DESIGN.md
// §8.5, §9, §17.11–§17.13): a store page put away tells which template it was
// drawn with (one open, the first screen's time). 店铺模板 lists the templates with their state, how
// many stores use them and their review; classic's page has no 停用 (it is
// what blocked templates fall back to) and says it is listed. The automatic
// checks' report is uploaded as CI keeps it (a zip of theme-report.json and
// its screenshots; here a small one made of two real screenshots of the
// demo store): one that failed lists what failed where, folds the
// suggestions alike into one line, marks the screenshot that failed on the
// wall (only that one with 只看有问题的) and cannot be passed even with all
// six looked at; three problems written show the warning and 退回 keeps
// them. A passing report uploaded again replaces it: the wall's filters
// (手机, 测试店 T02) and the changes from the version before; the six
// marked fine, 通过 says who and when, the version is 通过, and the list
// says so. Then a colour scheme added to classic: a pale main colour shows
// two pairs too close and cannot be added, a dark one can; put away after.
// Usage: BASE_URL=http://localhost:8080 node e2e/theme_review.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync, writeFileSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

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
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function adminLogin(p, user, password = 'demo1234') {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}

// zip makes a zip file of the files as they are (stored, no compression):
// the server reads any zip, and this keeps the script without a library
const crcTable = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0 })
const crc32 = (b) => { let c = 0xffffffff; for (const x of b) c = crcTable[(c ^ x) & 0xff] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0 }
function zip(files) {
  const parts = [], dir = []
  let at = 0
  for (const [name, data] of Object.entries(files)) {
    const n = Buffer.from(name), crc = crc32(data)
    const head = Buffer.alloc(30)
    head.writeUInt32LE(0x04034b50, 0); head.writeUInt16LE(20, 4); head.writeUInt32LE(crc, 14)
    head.writeUInt32LE(data.length, 18); head.writeUInt32LE(data.length, 22); head.writeUInt16LE(n.length, 26)
    const cd = Buffer.alloc(46)
    cd.writeUInt32LE(0x02014b50, 0); cd.writeUInt16LE(20, 4); cd.writeUInt16LE(20, 6); cd.writeUInt32LE(crc, 16)
    cd.writeUInt32LE(data.length, 20); cd.writeUInt32LE(data.length, 24); cd.writeUInt16LE(n.length, 28); cd.writeUInt32LE(at, 42)
    parts.push(head, n, data); dir.push(cd, n)
    at += 30 + n.length + data.length
  }
  const cdBytes = Buffer.concat(dir), end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(dir.length / 2, 8); end.writeUInt16LE(dir.length / 2, 10)
  end.writeUInt32LE(cdBytes.length, 12); end.writeUInt32LE(at, 16)
  return Buffer.concat([...parts, cdBytes, end])
}

// ---- two real screenshots of the demo store, a phone and a computer ----
const cust = await open({ width: 390, height: 844 })
const version0 = (await (await cust.request.get(BASE + '/api/v1/stores/makati')).json()).theme.version
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('[data-hm=item]')
const phonePNG = await cust.screenshot()
await cust.setViewportSize({ width: 1280, height: 800 })
await cust.waitForTimeout(300)
const deskPNG = await cust.screenshot()
// putting the page away tells what template it was drawn with (§9, counts only)
const beacon = cust.waitForRequest(r => r.url().endsWith('/api/v1/theme-beacon') && r.method() === 'POST')
await cust.evaluate(() => { Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true }); document.dispatchEvent(new Event('visibilitychange')) })
const told = JSON.parse((await beacon).postData()).e
expect(told.length === 1 && told[0].t === 'classic' && told[0].v === version0 && told[0].o === 1 && told[0].f === 0 && told[0].ms.length === 1,
  `the store page's count: ${JSON.stringify(told)}`)
await cust.context().close()
step('the store page put away tells its template: classic, one open, the first screen\'s time')

// ---- the list ----
const admin = await open({ width: 1440, height: 900 })
await adminLogin(admin, 'admin')
await admin.click(tid('nav-themes'))
await admin.waitForURL(/\/admin\/themes$/)
await admin.waitForSelector(tid('theme-row'))
const classicRow = admin.locator(`${tid('theme-row')}[data-key=classic]`)
expect(/上架/.test(await classicRow.locator(tid('theme-state')).innerText()), 'classic is listed')
const version = (await classicRow.innerText()).match(/\b(\d+\.\d+\.\d+)\b/)?.[1]
expect(version, 'the list shows the version')
await shot(admin, 'theme-review-01-list')
step(`店铺模板 lists classic ${version} as listed`)

await classicRow.locator(tid('theme-open')).click()
await admin.waitForURL(/\/admin\/themes\/classic$/)
await admin.waitForSelector(tid('theme-report'))
expect(await admin.locator(tid('theme-block')).count() === 0, 'classic cannot be blocked')
expect(/已经上架/.test(await admin.locator(tid('theme-trial')).innerText()), 'a listed template needs no trial')
step('classic: no 停用, the trial says it is listed')

// ---- a report that failed ----
const runs = (failed) => [
  { fixture: 'T01', device: 'phone', preset: 'default', shot: 'shots/classic/T01.phone.default.png', ms: 820, found: [], diff: 0 },
  { fixture: 'T01', device: 'desktop', preset: 'default', shot: 'shots/classic/T01.desktop.default.png', ms: 910, found: [], diff: 0 },
  { fixture: 'T02', device: 'phone', preset: 'default', shot: 'shots/classic/T02.phone.default.png', ms: 870, diff: 3.2, diffShot: 'diff/classic/T02.phone.default.png',
    found: failed ? [{ rule: 'MB6', text: '页面横着撑破了 24px（菜名太长）' }] : [] },
  { fixture: 'T02', device: 'desktop', preset: 'default', shot: 'shots/classic/T02.desktop.default.png', ms: 950, found: [], diff: 0 },
]
const quality = { mobile: { perf: 86, a11y: 96, bp: 100, lcp: 1800, cls: 0.02 }, desktop: { perf: 97, a11y: 96, bp: 100, lcp: 700, cls: 0 } }
function reportZip(failed) {
  const entry = { key: 'classic', version, quick: false, pass: !failed, static: { found: [], size: { code: 61000, style: 9000 } },
    runs: runs(failed), found: [], quality,
    notes: [{ rule: 'MB18', text: '3 张图片没写说明', fixture: 'T01', device: 'phone' }, { rule: 'MB18', text: '5 张图片没写说明', fixture: 'T02', device: 'phone' }] }
  const report = { at: new Date().toISOString(), quick: false, themes: [entry], classic: quality }
  return zip({
    'theme-report/theme-report.json': Buffer.from(JSON.stringify(report)),
    'theme-report/shots/classic/T01.phone.default.png': phonePNG,
    'theme-report/shots/classic/T01.desktop.default.png': deskPNG,
    'theme-report/shots/classic/T02.phone.default.png': phonePNG,
    'theme-report/shots/classic/T02.desktop.default.png': deskPNG,
    'theme-report/diff/classic/T02.phone.default.png': phonePNG,
  })
}
const tmp = tmpdir()
const failedZip = join(tmp, `theme-report-failed-${process.pid}.zip`), passZip = join(tmp, `theme-report-pass-${process.pid}.zip`)
writeFileSync(failedZip, reportZip(true))
writeFileSync(passZip, reportZip(false))

await admin.setInputFiles(tid('theme-report-file'), failedZip)
await admin.waitForSelector(tid('theme-done'))
expect(/5 张/.test(await admin.locator(tid('theme-done')).innerText()), 'five screenshots kept')
const pass = admin.locator(tid('theme-report-pass'))
expect(await pass.evaluate(e => e.classList.contains('bad')), 'the failed report shows red')
const fails = await admin.locator(tid('theme-fails')).innerText()
expect(/MB6/.test(fails) && /T02 · 手机 · default/.test(fails), `what failed, where: ${fails}`)
await admin.locator('details summary').click()
expect(/× 2/.test(await admin.locator('details').innerText()), 'the two alike suggestions fold into one')
await admin.waitForFunction(() => [...document.querySelectorAll('[data-testid=wall-shot] img')].every(i => i.complete && i.naturalWidth > 0))
expect(await admin.locator(tid('wall-shot')).count() === 4, 'four screenshots on the wall')
expect(await admin.locator(`${tid('wall-shot')}.bad`).count() === 1, 'the one that failed is marked')
await admin.check(tid('wall-bad'))
expect(await admin.locator(tid('wall-shot')).count() === 1, '只看有问题的 keeps the one')
await admin.uncheck(tid('wall-bad'))
step('a failed report: what failed and where, the suggestions folded, the failed screenshot marked')

for (const c of await admin.locator(tid('theme-check')).all()) await c.locator(tid('check-ok')).check()
expect(await admin.locator(tid('review-pass')).isDisabled(), 'a failed report cannot pass')
const checks = admin.locator(tid('theme-check'))
for (let i = 0; i < 3; i++) {
  await checks.nth(i).locator(tid('check-problem')).check()
  await checks.nth(i).locator(tid('check-what')).fill(`问题 ${i + 1}`)
}
await admin.waitForSelector(tid('review-three'))
await shot(admin, 'theme-review-02-failed')
await admin.click(tid('review-return'))
await admin.waitForFunction(() => /退回/.test(document.querySelector('[data-testid=theme-reviewed]')?.textContent ?? ''))
expect(await checks.nth(0).locator(tid('check-what')).inputValue() === '问题 1', 'the problems written are kept')
expect(/退回/.test(await admin.locator(tid('theme-version')).first().innerText()), 'the version is returned')
step('six looked at cannot pass a failed report; three problems warn; 退回 keeps them')

// ---- the passing report ----
await admin.setInputFiles(tid('theme-report-file'), passZip)
await admin.waitForFunction(() => document.querySelector('[data-testid=theme-report-pass]')?.classList.contains('ok'))
expect(await admin.locator(tid('theme-fails')).count() === 0, 'nothing failed')
await admin.selectOption(tid('wall-device'), 'phone')
expect(await admin.locator(tid('wall-shot')).count() === 2, 'the phone screenshots')
await admin.selectOption(tid('wall-store'), 'T02')
expect(await admin.locator(tid('wall-shot')).count() === 1, 'the phone of T02')
expect(/3.2%/.test(await admin.locator(tid('wall-shot')).innerText()), 'how much changed')
await admin.check(tid('wall-diff'))
expect(/diff%2Fclassic/.test(await admin.locator(`${tid('wall-shot')} img`).getAttribute('src')), 'the changes from the version before')
await admin.uncheck(tid('wall-diff'))
await admin.selectOption(tid('wall-device'), '')
await admin.selectOption(tid('wall-store'), '')
step('a passing report replaces it: the wall by phone and store, the changes from before')

for (const c of await admin.locator(tid('theme-check')).all()) await c.locator(tid('check-ok')).check()
await admin.click(tid('review-pass'))
await admin.waitForFunction(() => /通过/.test(document.querySelector('[data-testid=theme-reviewed]')?.textContent ?? ''))
expect(/admin|管理员/i.test(await admin.locator(tid('theme-reviewed')).innerText()), 'who passed it')
await shot(admin, 'theme-review-03-passed')
await admin.click('a[href="/admin/themes"]:not([data-testid])')
await admin.waitForURL(/\/admin\/themes$/)
await admin.waitForSelector(`${tid('theme-row')}[data-key=classic]`)
expect(/通过/.test(await admin.locator(`${tid('theme-row')}[data-key=classic] ${tid('theme-review')}`).innerText()), 'the list says passed')
step('all six fine: 通过, who and when, the list says so')

// the platform adds a colour scheme to classic (§10, §17.15): MB11 checked as
// the colours change, added once every pair reads well, then put away
await admin.goto(BASE + '/admin/themes/classic')
await admin.waitForSelector(tid('theme-presets'))
expect(await admin.locator(tid('preset-own')).count() === 4, 'classic\'s own four schemes')
await admin.click(tid('preset-add'))
const hex = async (k, v) => { await admin.fill(`[data-hex=${k}]`, v); await admin.press(`[data-hex=${k}]`, 'Enter'); await admin.locator(`[data-hex=${k}]`).blur() }
await hex('brand', '#ffd8a8')
await admin.waitForSelector(`${tid('preset-pairs')} [data-ok=false]`)
expect(await admin.locator(`${tid('preset-pairs')} [data-ok=false]`).count() === 2, 'a pale main colour: two pairs too close')
await admin.fill(tid('preset-zh'), '森林绿')
await admin.fill(tid('preset-en'), 'Forest')
expect(await admin.locator(tid('preset-create')).isDisabled(), 'not added while a pair is too close')
await shot(admin, 'theme-review-04-preset-pale')
await hex('brand', '#2b8a3e')
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=preset-pairs] [data-ok=true]').length === 7)
await admin.click(tid('preset-create'))
await admin.waitForSelector(`${tid('preset-platform')}:has-text("森林绿")`)
const added = await admin.locator(tid('preset-platform')).getAttribute('data-preset')
const names = await admin.evaluate(() => fetch('/api/v1/theme-presets').then(r => r.json()))
expect(names.presets.some(p => p.theme === 'classic' && p.key === added && p.name.en === 'Forest'), 'every page has its name')
await shot(admin, 'theme-review-05-preset-added')
await admin.click(`${tid('preset-platform')}[data-preset=${added}] ${tid('preset-hide')}`)
await admin.waitForSelector(`${tid('preset-platform')}[data-preset=${added}] ${tid('preset-hidden')}`)
step('a colour scheme added to classic once its colours read well, then put away')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('theme_review: ok')
})().catch(e => { console.error(e); process.exit(1) })
