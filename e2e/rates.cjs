// 汇率 in a real browser (docs/EXCHANGE_RATE_DESIGN.md): the platform reads
// the rates now (FX_SOURCE=stub on CI: a fixed curve, no internet), a phone
// opens /rates with no place known (the main market, with the dot that says
// so), opens one pair from the list, the chart's ranges and table, converts,
// swaps the pair, picks another country and edits its own list; a computer
// sees the pair and the lists side by side; the platform writes a note for a
// currency and the page shows it; the server's first screen for search
// engines; the ways in (the mall, the news, Me, the forwarder's settings)
// and "数字不对？" opening the support chat with the number written.
// Usage: BASE_URL=http://localhost:8080 node e2e/rates.cjs   (seed data, FX_SOURCE=stub)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const insecure = process.env.E2E_INSECURE_TLS === '1'
const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  p.on('dialog', d => d.accept())
  return p
}
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const text = async (p, id) => (await p.locator(tid(id)).first().innerText()).replace(/\s+/g, ' ').trim()

// the platform reads the rates now
const actx = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'zh-CN', ignoreHTTPSErrors: insecure })
const adm = watch(await actx.newPage())
await adm.goto(BASE + '/admin/login')
await adm.fill('input[autocomplete=username]', 'admin')
await adm.fill('input[type=password]', 'demo1234')
await adm.click('button.primary')
await adm.waitForURL(u => !/\/login$/.test(u.pathname))
await adm.click(tid('nav-rates'))
await adm.waitForSelector(tid('fx-status'))
await adm.click(tid('fx-fetch'))
await adm.waitForSelector(tid('fx-notice'))
expect(/\d/.test(await text(adm, 'fx-notice')), 'the read says how many currencies came')
expect(/^\d{4}-\d{2}-\d{2}$/.test(await text(adm, 'fx-day')), 'the data has a day')
await adm.screenshot({ path: `${SHOTS}/rates-admin.png` })
step('系统 → 汇率: 现在取一次 reads the rates, the status shows the data\'s day')

// a phone with no place: the main market, and the dot that says it was a guess
const pctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1, isMobile: true, hasTouch: true, locale: 'zh-CN', ignoreHTTPSErrors: insecure })
const ph = watch(await pctx.newPage())
await ph.goto(BASE + '/rates')
await ph.waitForSelector(tid('rate-hero'))
const hero = await text(ph, 'rate-hero-big')
expect(/^1 人民币 = \d+\.\d{4} 比索$/.test(hero), 'the big card is 1 人民币 = 9.xxxx 比索 (5 figures): ' + hero)
expect((await text(ph, 'rate-place')).includes('菲律宾'), 'the place is the main market')
expect(await ph.locator(tid('rate-place') + ' .dot').count() === 1, 'a guessed place has the dot')
for (const c of ['USD', 'EUR', 'HKD', 'JPY', 'GBP', 'SGD', 'AUD']) await ph.waitForSelector(tid('rate-row-' + c))
expect(/^100 日元 = /.test((await ph.locator(tid('rate-row-JPY') + ' .rt').innerText()).trim()), 'the yen is written by 100')
expect(await ph.locator(tid('rate-scam')).count() === 1, 'the warning about private changers is at the foot')
await ph.screenshot({ path: `${SHOTS}/rates-phone.png`, fullPage: true })
step('/rates on a phone: 人民币 card first, the majors, the yen by 100, the place guessed with its dot')

// one pair: the big number, the chart, its ranges and table, converting
await ph.click(tid('rate-row-USD'))
await ph.waitForURL(/\/rates\/usd-php$/)
await ph.waitForSelector(tid('rate-big'))
expect(/^1 美元 = [\d,]+\.\d+ 比索$/.test(await text(ph, 'rate-big')), 'the pair\'s big number')
await ph.waitForSelector(tid('rate-plot'))
await ph.click(tid('rate-range-1w'))
await ph.waitForSelector(tid('rate-range-1w') + '.on')
await ph.click(tid('rate-table-btn'))
const rows = await ph.locator(tid('rate-table') + ' tbody tr').count()
expect(rows >= 3 && rows <= 6, 'a week is up to five trading days: ' + rows)
await ph.waitForSelector(tid('rate-stats'))
const v = Number((await text(ph, 'rate-big')).match(/= ([\d,.]+)/)[1].replace(/,/g, ''))
await ph.fill(tid('conv-a'), '100')
const got = Number((await ph.inputValue(tid('conv-b'))).replace(/,/g, ''))
expect(Math.abs(got - 100 * v) < 0.02 * v, `100 美元 is about ${100 * v} 比索: ${got}`)
await ph.screenshot({ path: `${SHOTS}/rates-pair.png`, fullPage: true })
step('/rates/usd-php: the big number, the chart on a week with its table and figures, 100 美元 converted')

// the range picked stays on this phone
await ph.reload()
await ph.waitForSelector(tid('rate-range-1w') + '.on')
await ph.click(tid('rate-swap'))
await ph.waitForURL(/\/rates\/php-usd$/)
await ph.waitForFunction(() => /^100 比索 = /.test(document.querySelector('[data-testid=rate-big]')?.textContent?.trim() ?? ''))
step('the range picked stays after a reload; ⇄ turns the pair round, 100 比索 = … 美元')

// another country, and my own list
await ph.goto(BASE + '/rates')
await ph.click(tid('rate-place'))
await ph.fill(tid('rate-country-search'), '日本')
await ph.click(tid('rate-country-JP'))
await ph.waitForFunction(() => /日元/.test(document.querySelector('[data-testid=rate-place]')?.textContent ?? ''))
expect(/^1 人民币 = [\d.]+ 日元$/.test(await text(ph, 'rate-hero-big')), 'in Japan the big card is in yen')
expect(await ph.locator(tid('rate-place') + ' .dot').count() === 0, 'a place picked has no dot')
await ph.click(tid('rate-edit'))
await ph.waitForSelector(tid('rate-edit-sheet'))
await ph.click(tid('rate-edit-drop-EUR'))
await ph.fill(tid('rate-edit-search'), 'THB')
await ph.click(tid('rate-edit-add-THB'))
await ph.click(tid('rate-edit-done'))
await ph.waitForSelector(tid('rate-row-THB'))
expect(await ph.locator(tid('rate-row-EUR')).count() === 0, 'the euro is out of my list')
await ph.reload()
await ph.waitForSelector(tid('rate-row-THB'))
await ph.click(tid('rate-edit'))
await ph.click(tid('rate-edit-reset'))
await ph.waitForSelector(tid('rate-row-EUR'))
step('换国家: Japan, the card in yen; my list without the euro and with the baht stays, 恢复默认 brings it back')

// a computer: the pair on the left, the lists on the right
const cctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', ignoreHTTPSErrors: insecure })
const pc = watch(await cctx.newPage())
await pc.goto(BASE + '/rates/cny-php')
await pc.waitForSelector(tid('rate-detail'))
await pc.waitForSelector('aside ' + tid('rate-list'))
await pc.waitForSelector(tid('rate-amounts'))
expect(await pc.locator(tid('rate-row-USD')).isVisible(), 'the list is beside the pair')
await pc.screenshot({ path: `${SHOTS}/rates-pc.png`, fullPage: true })
step('a computer: /rates/cny-php with the chart, converting and amounts on the left, the lists on the right')
await pc.click(tid('rate-share'))
await pc.waitForSelector(tid('rate-share-qr'))
expect((await pc.inputValue(tid('rate-share-url'))).endsWith('/rates/cny-php'), 'the link to share is the pair\'s')
await pc.screenshot({ path: `${SHOTS}/rates-share.png` })
await pc.click(tid('rate-share-sheet') + ' .xr-ib')
step('分享 on a computer: a QR code to open the pair on a phone, and its link')

// the platform's note for a currency shows on its pair
await adm.click(tid('fx-tab-currencies'))
await adm.fill(tid('fx-c-search'), 'LAK')
await adm.click(tid('fx-c-edit-LAK'))
const NOTE = '老挝基普官方价和市面价差得多，只供参考（e2e）'
await adm.fill(tid('fx-c-note'), NOTE)
await adm.click(tid('fx-c-save'))
await adm.waitForSelector(tid('fx-c-LAK') + `:has-text("${NOTE.slice(0, 8)}")`)
await pc.goto(BASE + '/rates/lak-php')
await pc.waitForSelector(`.xr-note:has-text("${NOTE.slice(0, 8)}")`)
step('币种: a note written for the kip shows under its pair')

// an English reader: up is green, and the words are English
const ectx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'en-US', ignoreHTTPSErrors: insecure })
const en = watch(await ectx.newPage())
await en.goto(BASE + '/rates?lang=en')
await en.waitForSelector(tid('rate-hero'))
expect(/^1 Chinese Yuan|^1 [A-Z]/.test(await text(en, 'rate-hero-big')), 'the card in English')
step('in English the page speaks English')

// what search engines read: the server's first screen of a pair (§14)
const html = await (await ectx.request.get(BASE + '/zh/rates/cny-php')).text()
expect(html.includes('<h1>人民币兑菲律宾比索汇率</h1>') && html.includes('ExchangeRateSpecification'), 'the first screen has the pair and its structured data')
expect(/<title>人民币兑菲律宾比索汇率（CNY\/PHP）今日 \d+\.\d{4} - /.test(html), 'the title has today\'s number')
expect(html.includes('hreflang="en" href="' + new URL(BASE).origin + '/en/rates/cny-php"') || html.includes('/en/rates/cny-php'), 'the pair in English is given')
step('/zh/rates/cny-php from the server: the title with today\'s number, the h1, the structured data, the other languages')

// the ways in (HL44): the mall's home, the news, Me
await ph.evaluate(() => localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat: 14.5547, lng: 121.0244, name: 'Makati', manual: true })))
await ph.goto(BASE + '/')
await ph.waitForSelector(tid('rate-strip'))
expect(/^.*1 人民币 = [\d.,]+ /.test(await text(ph, 'rate-strip')), 'the mall\'s line has today\'s yuan')
await ph.click(tid('rate-strip'))
await ph.waitForURL(u => u.pathname === '/rates')
await ph.waitForSelector(tid('rate-hero'))
await ph.goto(BASE + '/news')
await ph.waitForSelector(tid('rate-strip'))
await pc.goto(BASE + '/news')
await pc.waitForSelector(tid('rate-card'))
expect(/人民币/.test(await text(pc, 'rate-card')), 'the news\' side card has the yuan')
step('今日汇率 on the mall\'s home and the news (a line on a phone, a card beside the news on a computer) opens /rates')

// "数字不对？": the support chat opens with the page's number written, not sent
await ph.goto(BASE + '/rates/cny-php')
await ph.waitForSelector(tid('rate-big'))
const big = await text(ph, 'rate-big')
const wrong = decodeURIComponent((await ph.getAttribute(tid('rate-wrong'), 'href')) || '')
expect(wrong.startsWith('/me/support/chat?say=') && wrong.includes(big.replace(/ /g, ' ').split(' = ')[0]) && wrong.includes('/rates/cny-php'), 'the link carries the number and the page: ' + wrong)
await ph.click(tid('rate-wrong'))
await ph.waitForURL(u => u.pathname === '/account/login')
await ph.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await ph.check(tid('login-agree'))
await ph.click(tid('login-send'))
await ph.waitForURL(u => u.pathname === '/me/support/chat')
await ph.waitForSelector(tid('chat-pane') + '[data-state=on]')
await ph.waitForFunction(() => /汇率页这个数好像不对：1 人民币 = /.test(document.querySelector('[data-testid=chat-input]')?.value ?? ''))
expect(await ph.locator('[data-state=sent]').count() === 0, 'nothing is sent by itself')
step('数字不对？ → after logging in, the support chat has 汇率页这个数好像不对：1 人民币 = … (日期) 链接 in the box, not sent')
await ph.goto(BASE + '/me')
await ph.click(tid('me-rates'))
await ph.waitForURL(u => u.pathname === '/rates')
step('我的 → 常用服务 → 汇率 opens /rates')

// the forwarder's own 人民币汇率 box: today's reference under it, the box untouched
const fctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', ignoreHTTPSErrors: insecure })
const fw = watch(await fctx.newPage())
await fw.goto(BASE + '/login')
await fw.fill('input[autocomplete=username]', 'owner15')
await fw.fill('input[type=password]', 'demo1234')
await fw.click('button.primary')
await fw.waitForURL(u => !/\/login$/.test(u.pathname))
await fw.goto(BASE + '/merchant/parcel/setup?tab=settings')
await fw.waitForSelector(tid('rate-hint'))
const rateBox = await fw.inputValue(tid('st-rate'))
expect(/^今天参考价 1 人民币 = [\d.]+ /.test(await text(fw, 'rate-hint')), 'the line is today\'s reference')
await fw.reload()
await fw.waitForSelector(tid('rate-hint'))
expect(await fw.inputValue(tid('st-rate')) === rateBox, 'the store\'s own rate is as it was')
await fw.screenshot({ path: `${SHOTS}/rates-parcel-hint.png` })
step('集运设置: 今天参考价 under 人民币汇率, the store\'s own number left as it was')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('rates e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
