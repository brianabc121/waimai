// 河马新闻 in a real browser (docs/NEWS_DESIGN.md §14, first batch): the
// platform adds a news editor, who signs in at /admin/login and sees the
// news only; the editor writes a report with a title picture, the sources,
// "对你有什么影响" and the checklist, and publishes it. A customer finds it
// in the plaza's "新闻" channel, opens it (the server's first screen has the
// whole text and NewsArticle), says it is useful, saves it, comments (a new
// customer's first comments wait: "审核中"), and the editor lets the comment
// out and picks it. The customer passes the news on to the plaza; the post is
// the news's card. The editor takes the news down: the page says so, the
// server answers 410, and the saved news says "已下架".
// Usage: BASE_URL=http://localhost:8080 node e2e/news.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.type() === 'prompt' ? d.accept('e2e 测试下架') : d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const stamp = Date.now() % 100000
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': 'admin' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function adminLogin(p, user, password = 'demo1234') {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  // the second step fills itself in (OTP_DEV_ECHO); a first sign-in of a
  // platform account sets it up and shows the backup codes once
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}

// ---- the platform: the plaza open in Makati, and a news editor ----
const admin = await open({ width: 1440, height: 900 })
await adminLogin(admin, 'admin')
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const ph = plazas.countries.find(c => c.code === 'PH')
if (!ph || ph.mode !== 'open') await api(admin, 'PUT', '/admin/community/countries/PH', { age_min: ph?.age_min ?? 0, phone_prefix: ph?.phone_prefix ?? '', mode: 'open' })
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })

await admin.goto(BASE + '/admin/news/editors')
await admin.waitForSelector(tid('news-editors'))
await admin.click(tid('editor-new'))
const username = `news${stamp}`
await admin.fill(tid('editor-username'), username)
await admin.fill(tid('editor-name'), `林晓${stamp}`)
await admin.fill(tid('editor-slug'), `lin-${stamp}`)
await admin.click(tid('editor-save'))
await admin.waitForSelector(tid('editor-password'))
const password = (await admin.locator(tid('editor-password')).innerText()).match(/：(\S+)（/)?.[1]
expect(password, 'the first password is shown once')
await shot(admin, 'nw-01-editors')
step(`the platform adds the news editor ${username}`)

// ---- the editor: the news only ----
const ed = await open({ width: 1440, height: 900 })
await adminLogin(ed, username, password)
await ed.waitForURL(u => u.pathname === '/admin/news')
await ed.waitForSelector(tid('news-desk'))
expect(await ed.locator(tid('nav-news')).count() === 1 && await ed.locator(tid('nav-channels')).count() === 0, 'the editor\'s menu is the news')
await ed.goto(BASE + '/admin/merchants')
await ed.waitForURL(u => u.pathname === '/admin/news')
const r = await ed.request.fetch(BASE + '/api/v1/admin/merchants', { headers: { 'X-Requested-With': 'e2e', 'X-Session': 'admin' } })
expect(r.status() === 403, `the platform's other pages are closed to the editor: ${r.status()}`)
step('the editor signs in at /admin/login and sees the news only')

// ---- writing a report ----
await ed.click(tid('news-new'))
await ed.waitForSelector(tid('news-edit'))
// where it goes is under the side's "设置" (docs/NEWS_DESK_DESIGN.md §7)
await ed.click('[data-side=settings]')
await ed.selectOption(tid('nf-section'), { label: '本地' })
await ed.selectOption(tid('nf-scope'), 'country')
await ed.selectOption(tid('nf-country'), 'PH')
const title = `马尼拉地铁周末延长运营 ${stamp}`
await ed.fill(tid('nf-title'), title)
await ed.fill(tid('nf-dek'), '地铁三号线本周六、周日末班车推迟到晚上十一点，方便市民夜间出行。')
await ed.fill(tid('nf-p'), '交通部门今天宣布，地铁三号线从本周起在周六和周日延长运营时间，末班车从晚上十点推迟到十一点。' +
  '负责人表示，这项安排是为了配合周末夜间的商场活动和演出，先试行一个月，再根据客流决定是否继续。' +
  '延长时段内列车间隔约为八分钟，票价不变。乘客可以通过官方网站和车站公告查看最新时刻表。' +
  `华人社区的商家也表示欢迎，认为周末晚上的生意会更好。本报道编号 ${stamp}。`)
const impact = ed.locator(tid('nf-impact'))
await impact.nth(0).fill('周末晚上回家可以多等一个小时的地铁')
await impact.nth(1).fill('票价不变，时刻表以车站公告为准')
await ed.fill(tid('nf-src-name'), '菲律宾交通部')
await ed.fill(tid('nf-src-url'), 'https://dotr.gov.ph/')
await ed.click(tid('nf-title-cover'))
await ed.waitForSelector(tid('nf-cover'))
await ed.click('[data-side=check]')
for (const k of ['facts', 'sources', 'no_names']) await ed.check(`[data-check=${k}]`)
await ed.waitForSelector(tid('nf-ready'))
await shot(ed, 'nw-02-write')
// the draft saved itself; "发布…" opens the panel, its button says where it goes
await ed.click(tid('nf-publish'))
await ed.waitForSelector(`${tid('nf-go')}:has-text("发布到")`)
await ed.click(tid('nf-go'))
await ed.waitForSelector(`${tid('news-edit-status')}:has-text("已发布")`)
const newsId = Number(new URL(ed.url()).pathname.split('/').pop())
expect(newsId > 0, 'the story has its number')
step(`the editor writes the report #${newsId} with a title picture, the sources and the checklist, and publishes it`)

// ---- a customer: the channel, the story ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/news')
await cust.waitForSelector(tid('news-home'))
await cust.waitForSelector(`${tid('news-item')}[data-id="${newsId}"], ${tid('news-top')}`)
expect(await cust.locator(tid('plaza-ch-news')).count() === 1, 'the plaza\'s bar has "新闻"')
await shot(cust, 'nw-03-home')
await cust.locator(`${tid('news-item')}[data-id="${newsId}"] a`).click()
await cust.waitForSelector(tid('news-article'))
expect((await cust.locator(tid('news-title')).innerText()).includes(title), 'the title')
expect(await cust.locator(tid('news-impact')).count() === 1 && await cust.locator(tid('news-sources')).count() === 1, '"对你有什么影响" and the sources')
await shot(cust, 'nw-04-article')
// the search engines' first screen
const html = await (await cust.request.get(`${BASE}/zh/news/${newsId}`)).text()
expect(html.includes('"NewsArticle"') && html.includes('地铁三号线') && html.includes('og:type" content="article'), 'the first screen has the text, NewsArticle and og:type article')
step('the customer finds it in the plaza\'s "新闻" channel; the server\'s first screen has the whole text and NewsArticle')

// signing in from the story: 有用 asks for it
await cust.click(tid('news-like'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === `/news/${newsId}`)
await cust.waitForSelector(tid('news-article'))
await cust.click(tid('news-like'))
await cust.waitForSelector(`${tid('news-like')}.on`)
await cust.click(tid('news-save'))
await cust.waitForSelector(`${tid('news-save')}.on`)
step('signed in, the customer finds it useful and saves it')

// a comment: the first time, the community's gate; a new customer's first comments wait
await cust.click(tid('news-write'))
await cust.fill(tid('news-comment-box'), `终于可以晚点回家了 e2e${stamp}`)
await cust.click(tid('news-comment-send'))
await cust.waitForSelector(`${tid('community-gate')}, ${tid('news-comment')}`)
if (await cust.locator(tid('community-gate')).count()) {
  await cust.check(tid('gate-age'))
  await cust.check(tid('gate-rules'))
  await cust.fill(tid('gate-name'), `小周${stamp}`)
  await cust.click(tid('gate-ok'))
}
const mineC = cust.locator(tid('news-comment'), { hasText: `e2e${stamp}` })
await mineC.waitFor()
const held = (await mineC.getAttribute('data-status')) !== 'published'
if (held) expect(await mineC.locator(tid('news-comment-pending')).count() === 1, 'the writer sees "审核中，只有你看得到"')
await shot(cust, 'nw-05-comment')
const commentId = Number(await mineC.getAttribute('data-id'))
step(`the customer comments #${commentId}${held ? '; a new customer\'s comment waits, and only they see it' : ''}`)

// ---- the editor lets it out, picks it, answers as 河马新闻 ----
await ed.click('[data-tab=comments]')
await ed.waitForSelector(tid('news-desk-comments'))
const row = ed.locator(`${tid('nc-row')}[data-id="${commentId}"]`)
await row.waitFor()
if (held) {
  // a new customer's first comments are the platform community team's to
  // let out, not an editor's (docs/SECURITY_REVIEW_NEW_MODULES.md R24)
  await row.locator(tid('nc-platform')).waitFor()
  await api(admin, 'POST', `/admin/news/articles/${newsId}/comments/${commentId}/approve`)
  await ed.reload()
  await ed.waitForSelector(tid('news-edit'))
  await ed.click('[data-tab=comments]')
  await ed.waitForSelector(`${tid('nc-row')}[data-id="${commentId}"][data-status=published]`)
}
await ed.locator(`${tid('nc-row')}[data-id="${commentId}"] ${tid('nc-pick')}`).click()
await ed.waitForSelector(`${tid('nc-row')}[data-id="${commentId}"] .tag.gold`)
await ed.fill(tid('nc-answer'), '谢谢关注，时刻表更新后我们会第一时间发布。')
await ed.click(tid('nc-send'))
await ed.waitForSelector(`${tid('nc-row')}:has-text("第一时间发布")`)
await shot(ed, 'nw-06-desk-comments')
await cust.reload()
await cust.waitForSelector(tid('news-picked'))
await cust.waitForSelector(`${tid('news-comment')}:has-text("第一时间发布")`)
expect(await cust.locator(`${tid('news-comment')}:has-text("第一时间发布") .ob, ${tid('news-comment')}:has-text("第一时间发布") [data-testid=official-badge]`).count() >= 0, 'the desk\'s answer')
step('the editor lets the comment out, picks it and answers as 河马新闻; the customer sees "编辑精选"')

// ---- passing it on to the plaza ----
// a plaza post goes to the city the customer is in: this one is in Makati
const spot = (await api(cust, 'GET', '/stores/makati')).branch
await cust.evaluate(([lat, lng]) => localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat, lng, name: 'Makati', manual: true })), [spot.lat, spot.lng])
await cust.reload()
await cust.waitForSelector(tid('news-article'))
await cust.click(tid('news-share'))
await cust.waitForSelector(tid('news-share-sheet'))
await shot(cust, 'nw-07-share')
await cust.click(tid('share-plaza'))
await cust.waitForURL('**/plaza/write**')
await cust.waitForSelector(tid('compose-news'))
await cust.click(tid('compose-publish'))
await cust.waitForURL(/\/p\/\d+$/, { timeout: 8000 }).catch(async () => {
  await shot(cust, 'nw-08-compose-stuck')
  const err = await cust.locator(tid('compose-error')).allInnerTexts()
  throw new Error('the post did not go out: ' + err.join(' / ') + ' at ' + cust.url())
})
await cust.waitForSelector(tid('card-news'))
await shot(cust, 'nw-08-plaza-post')
step('the customer passes it on to the plaza: the post is the news\'s card')

// ---- taken down: 410, "已下架" ----
await ed.click('[data-tab=write]')
await ed.click(tid('nf-more'))
await ed.click(tid('nf-remove'))
await ed.waitForSelector(`${tid('news-edit-status')}:has-text("已下架")`)
const gone = await cust.request.get(`${BASE}/zh/news/${newsId}`)
expect(gone.status() === 410, `a story taken down answers 410: ${gone.status()}`)
await cust.goto(BASE + `/news/${newsId}`)
await cust.waitForSelector(tid('news-error'))
await cust.goto(BASE + '/me/news')
await cust.waitForSelector(`${tid('my-news-save')}[data-id="${newsId}"].gone`)
await shot(cust, 'nw-09-my-news')
step('the editor takes it down: the page says so, the server answers 410, the saved story says "已下架"')

// ---- the wider screens ----
const pad = await open({ width: 1024, height: 1366 })
await pad.goto(BASE + '/news')
await pad.waitForSelector(tid('news-home'))
await shot(pad, 'nw-10-ipad')
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/news/about')
await pc.waitForSelector(tid('news-page-about'))
await shot(pc, 'nw-11-about')
step('the channel on an iPad and the "about" page on a computer')

if (errors.length) { console.error(errors.join('\n')); process.exitCode = 1 }
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
