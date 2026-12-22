// The new templates the platform carries (docs/STORE_THEME_DESIGN.md §6.3,
// §17.16, §17.17) taken through the platform's review as a store would see
// it: 夜宵 (night) and 平板点单 (tablet) are not in the demo store's market
// until the platform passes a report and picks the store to try them; then
// the market marks them 试用. 夜宵 published on the store page draws its
// dark page: tonight's offer with the owner's sticker, the best sellers
// first, a good added to the cart (the platform's cart bar). 平板点单 on the
// tablet way in keeps this round open beside the goods: a good added is in
// it, with 下单送厨. 夜宵 stopped by the platform: the store page goes back to
// classic and the owner's card says so. Everything put back after.
// Usage: BASE_URL=http://localhost:8080 node e2e/theme_new.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: false })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body])

// a zip of the files as they are (stored, no compression), as theme_review.cjs makes it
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

// ---- the owner: neither template offered yet ----
const owner = await open({ width: 1366, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = String((await api(owner, 'GET', '/auth/me')).roles[0].branch_id)
const base = `/merchant/branches/${bid}/themes`
const had = await api(owner, 'GET', base)
const was = Object.fromEntries(['delivery', 'ipad'].map(ch => [ch, had.channels.find(c => c.channel === ch).published]))
expect(!had.themes.some(d => d.key === 'night' || d.key === 'tablet'), 'night and tablet are not offered before the platform passes them')
step('夜宵 and 平板点单 are in the build but not in the store\'s market')

// ---- the platform passes each and picks the demo store to try it ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('[data-hm=item]')
const png = await cust.screenshot()
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
if (await admin.locator(tid('backup-codes-done')).count()) await admin.click(tid('backup-codes-done'))
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
async function passAndTry(key, preset) {
  await admin.goto(`${BASE}/admin/themes/${key}`)
  await admin.waitForSelector(tid('theme-state'))
  expect(/待审核/.test(await admin.locator(tid('theme-state')).innerText()), `${key} waits for its review`)
  const shotPath = `shots/${key}/T01.phone.${preset}.png`
  const quality = { mobile: { perf: 90, a11y: 96, bp: 100, lcp: 1800, cls: 0.02 }, desktop: { perf: 97, a11y: 96, bp: 100, lcp: 700, cls: 0 } }
  // the version this build carries, as the page lists it (a template mended since is 1.0.1 and later)
  const version = (await admin.locator(tid('theme-version')).first().innerText()).match(/\b(\d+\.\d+\.\d+)\b/)?.[1]
  expect(version, `${key} lists its version`)
  const entry = { key, version, quick: false, pass: true, static: { found: [], size: { code: 10000, style: 7000 } },
    runs: [{ fixture: 'T01', device: 'phone', preset, shot: shotPath, ms: 800, found: [], diff: 0 }], found: [], notes: [], quality }
  const file = join(tmpdir(), `theme-report-${key}-${process.pid}.zip`)
  writeFileSync(file, zip({ 'theme-report/theme-report.json': Buffer.from(JSON.stringify({ at: new Date().toISOString(), quick: false, themes: [entry], classic: quality })),
    [`theme-report/${shotPath}`]: png }))
  await admin.setInputFiles(tid('theme-report-file'), file)
  await admin.waitForFunction(() => document.querySelector('[data-testid=theme-report-pass]')?.classList.contains('ok'))
  for (const c of await admin.locator(tid('theme-check')).all()) await c.locator(tid('check-ok')).check()
  await admin.click(tid('review-pass'))
  await admin.waitForFunction(() => /通过/.test(document.querySelector('[data-testid=theme-reviewed]')?.textContent ?? ''))
  await Promise.all([admin.waitForResponse(r => r.url().includes(`/admin/themes/${key}/stores?q=makati`) && r.ok()), admin.fill(tid('trial-find'), 'makati')])
  const pick = admin.locator(tid('trial-candidate')).filter({ hasText: '马卡蒂' }).locator('input[type=checkbox]').first()
  await pick.waitFor()
  await pick.check()
  await admin.click(tid('trial-add'))
  await admin.waitForSelector(tid('trial-store'))
  expect(/试用/.test(await admin.locator(tid('theme-state')).innerText()), `${key} is on trial`)
}
await passAndTry('night', 'red')
await passAndTry('tablet', 'wood')
step('the platform passes 夜宵 and 平板点单 (a report, the six looked at) and picks the demo store to try them')

await owner.goto(BASE + '/merchant/templates?tab=market')
await owner.click('[data-industry=all]')
const card = owner.locator('.mk-card[data-theme=night]')
await card.waitFor()
expect(await card.locator('[data-test=trial]').count() === 1, 'the market marks 夜宵 试用')
expect(/夜宵/.test(await card.innerText()), 'the market names it')
await shot(owner, 'theme-new-01-market')
step('the store\'s market lists 夜宵 marked 试用')

// ---- 夜宵 on the store page ----
await api(owner, 'PUT', `${base}/delivery`, { theme: 'night', version: '', preset: 'red', settings: {}, sections: [
  { id: 'tonight', type: 'tonight', settings: { sticker: '深夜食堂' } }, { id: 'goods', type: 'goods' }] })
await api(owner, 'POST', `${base}/delivery/publish`)
const store = await owner.evaluate(() => fetch('/api/v1/stores/makati').then(r => r.json()))
expect(store.theme.key === 'night', `the store page's look: ${store.theme.key}`)
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('#nt-goods [data-hm=item]')
expect(await cust.locator('h1').count() === 1, 'one h1')
const orderDeals = (store.promotions ?? []).filter(p => ['amount_off', 'percent_off', 'free_delivery'].includes(p.kind))
if (orderDeals.length) {
  expect((await cust.locator('[data-hm-section=tonight]').innerText()).includes('深夜食堂'), 'tonight\'s offer with the owner\'s sticker')
}
const add = cust.locator('[data-hm=cat-items] [data-hm=item]:not(.off) .hm-plus').first()
await add.click()
await cust.waitForFunction(() => /\d/.test(document.querySelector('[data-testid=cart-count]')?.textContent ?? ''))
await shot(cust, 'theme-new-02-night')
step(`夜宵 draws the store page${orderDeals.length ? ': tonight\'s offer with the owner\'s sticker' : ''}, a good added to the cart`)

// ---- 平板点单 on the tablet way in ----
await api(owner, 'PUT', `${base}/ipad`, { theme: 'tablet', version: '', preset: 'wood', settings: {}, sections: [] })
await api(owner, 'POST', `${base}/ipad/publish`)
const tab = await open({ width: 1180, height: 820 })
await tab.goto(BASE + '/t/preview/makati?channel=ipad')
await tab.waitForSelector('.tb-side [data-hm=round]')
expect(await tab.locator('.tb-side [data-test=send-batch]').isDisabled(), 'nothing to send yet')
await tab.locator('[data-hm=cat-items] [data-hm=item]:not(.off) .hm-plus').first().click()
await tab.waitForFunction(() => document.querySelectorAll('.tb-side [data-hm=round] .stepper').length === 1)
expect(!(await tab.locator('.tb-side [data-test=send-batch]').isDisabled()), 'the round can be sent')
await shot(tab, 'theme-new-03-tablet')
step('平板点单 keeps this round open beside the goods: a good added is in it, 下单送厨 ready')

// ---- 夜宵 stopped: back to classic ----
await admin.goto(`${BASE}/admin/themes/night`)
await admin.click(tid('theme-block'))
await admin.fill(tid('theme-block-reason'), '测试停用')
await admin.click(tid('theme-block-go'))
await admin.waitForSelector(tid('theme-blocked'))
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('[data-hm=item]')
expect(await cust.locator('#nt-goods').count() === 0, 'the store page falls back to classic')
await owner.goto(BASE + '/merchant/templates')
await owner.waitForSelector('[data-test=closed]')
step('夜宵 stopped: the store page goes back to classic and the owner\'s card says so')

// ---- put back ----
for (const ch of ['delivery', 'ipad']) {
  await api(owner, 'PUT', `${base}/${ch}`, was[ch])
  await api(owner, 'POST', `${base}/${ch}/publish`)
}
await admin.goto(`${BASE}/admin/themes/night`)
await admin.click(tid('theme-unblock'))
await admin.waitForFunction(() => !document.querySelector('[data-testid=theme-blocked]'))
for (const key of ['night', 'tablet']) {
  await admin.goto(`${BASE}/admin/themes/${key}`)
  await admin.waitForSelector(tid('trial-end'))
  await admin.click(tid('trial-end'))
  await admin.waitForFunction(() => !document.querySelector('[data-testid=trial-store]'))
}
expect((await owner.evaluate(() => fetch('/api/v1/stores/makati').then(r => r.json()))).theme.key === was.delivery.theme, 'the page put back')
step('the store\'s pages and the trials put back')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('THEME NEW E2E OK')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
