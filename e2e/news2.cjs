// 河马新闻, the second batch, in a real browser (docs/NEWS_DESIGN.md §14):
// a source with an RSS feed (a small feed served here) is read at once; the
// inbox has its three reports as three leads, sorted by the model (the
// tests' stand-in), the typhoon first and marked urgent in the menu. One
// lead is set as a link (外链): the channel shows it with the arrow, opening
// the original. One is written up: the writing page opens with the sources
// and the reference text, "AI 初稿" fills it, every fact is ticked, and it
// goes out in a topic. A reader finds the topic in the channel and on its
// page, complains that something is wrong, and the desk answers with a
// correction the story then shows. A licence ending in ten days is kept
// with its paper; a licensed copy goes out naming its source, and is not
// indexed. The story's Traditional Chinese page says so in hreflang, and a
// country's list page answers. On a computer the story is as wide as the
// channels over it: two columns, from 1600 up three with the briefs and more
// news on the left, and "更多快讯" opens the channel's briefs; 返回 over it
// leads back to the topic it was opened from.
// Usage: BASE_URL=http://localhost:8080 node e2e/news2.cjs
//   (needs seed data, OTP_DEV_ECHO=true and NEWS_FETCH_LOCAL=true: the feed is on this machine)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { backKept } = require('./lib.cjs')
const http = require('node:http')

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
  page.on('dialog', d => d.accept())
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
const day = (n) => new Date(Date.now() + n * 86400e3).toISOString().slice(0, 10)

// ---- a source's feed, on this machine ----
// a run's titles end in letters of their own, so that they are not taken for
// the same events as an earlier run's (the inbox puts alike titles of two
// days into one lead)
const tag = () => Array.from({ length: 48 }, () => 'abcdefghijklmnopqrstuvwxyz'[Math.floor(Math.random() * 26)]).join('')
const titles = {
  typhoon: `Typhoon Kristine: signal no. 3 raised over Metro Manila ${stamp} ${tag()}`,
  visa: `Bureau of Immigration opens annual report season for foreign residents ${stamp} ${tag()}`,
  market: `Makati weekend night market returns to Ayala Triangle ${stamp} ${tag()}`,
}
const summaries = {
  typhoon: 'PAGASA raised signal no. 3; classes and offices are suspended, residents of low-lying areas are told to leave.',
  visa: 'All registered foreign nationals must report in person within the first 60 days of the year, the bureau said.',
  market: 'The night market is back every Friday and Saturday with more than eighty food stalls and live music.',
}
const feed = http.createServer((req, res) => {
  const base = `http://127.0.0.1:${feed.address().port}`
  if (req.url === '/robots.txt') { res.writeHead(200, { 'Content-Type': 'text/plain' }); return res.end('User-agent: *\nAllow: /\n') }
  if (req.url === '/feed.xml') {
    const now = new Date().toUTCString()
    const items = Object.keys(titles).map(k => `<item><title>${titles[k]}</title><link>${base}/a/${k}-${stamp}</link>` +
      `<guid>${base}/a/${k}-${stamp}</guid><description>${summaries[k]}</description><pubDate>${now}</pubDate></item>`).join('')
    res.writeHead(200, { 'Content-Type': 'application/rss+xml; charset=utf-8' })
    return res.end(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Manila Daily</title><link>${base}/</link>${items}</channel></rss>`)
  }
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
  res.end('<!doctype html><title>Manila Daily</title><p>The original.</p>')
})
await new Promise(ok => feed.listen(0, '127.0.0.1', ok))
const FEED = `http://127.0.0.1:${feed.address().port}`

const admin = await open({ width: 1440, height: 900 })
await adminLogin(admin, 'admin')
// the model that sorts the leads and writes the first drafts: the tests' stand-in
const community = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...community, ai_on: false, ai_model: 'stub', ai_write_model: 'stub' })
try {

// ---- the source, read at once ----
const srcName = `Manila Daily ${stamp}`
const { id: sourceId } = await api(admin, 'POST', '/admin/news/sources', {
  name: srcName, url: FEED + '/', rss: FEED + '/feed.xml', kind: 'local', country: 'PH', plaza_id: 0, lang: 'en', use: 'link', trust: 'normal', every_min: 60, status: 'ok',
})
await admin.goto(BASE + '/admin/news/sources')
await admin.waitForSelector(tid('news-sources'))
const srcRow = admin.locator(`${tid('source-row')}[data-id="${sourceId}"]`)
await srcRow.locator(tid('source-fetch')).click()
await admin.waitForSelector(`${tid('sources-note')}, ${tid('sources-error')}`)
expect(await admin.locator(tid('sources-error')).count() === 0, 'the feed is read: ' + (await admin.locator(tid('sources-error')).allInnerTexts()).join(' / '))
await admin.waitForSelector(`${tid('source-row')}[data-id="${sourceId}"] ${tid('source-leads')}:text-is("3")`)
await shot(admin, 'nw2-01-sources')
step(`the source ${srcName} is read at once: three reports`)

// ---- the inbox: three leads, the typhoon first and urgent ----
await admin.goto(BASE + '/admin/news/inbox')
await admin.waitForSelector(tid('news-inbox'))
const lead = (k) => admin.locator(tid('lead'), { hasText: titles[k] })
for (const k of Object.keys(titles)) await lead(k).waitFor()
expect(await lead('typhoon').getAttribute('data-weight') === 'urgent', 'the typhoon is urgent')
expect(await admin.locator(tid('lead')).first().getAttribute('data-weight') === 'urgent', 'the urgent leads come first')
expect(await lead('visa').getAttribute('data-weight') === 'normal', 'the rest are normal')
await admin.waitForSelector(tid('news-urgent-badge'))
await admin.waitForSelector(tid('inbox-urgent'))
expect(await admin.locator(tid('inbox-ai-off')).count() === 0, 'the model sorts the leads')
await shot(admin, 'nw2-02-inbox')
step('the inbox has the three reports as three leads; the typhoon is first, and the menu says it is urgent')

// ---- a link (外链) ----
await lead('market').locator(tid('lead-link')).click()
await admin.waitForSelector(tid('inbox-link-form'))
await admin.fill(tid('link-title'), `马卡蒂周末夜市回归 ${stamp}`)
await admin.fill(tid('link-dek'), '阿亚拉三角公园的夜市每周五、周六晚上重新开放，有八十多个美食摊位。')
await admin.click(tid('link-go'))
await admin.waitForSelector(tid('inbox-link-form'), { state: 'detached' })
await lead('market').waitFor({ state: 'detached' })
step('a lead is set as a link: a title and one sentence')

// ---- the typhoon: looked at, not for us ----
await lead('typhoon').locator(tid('lead-ignore')).click()
await lead('typhoon').waitFor({ state: 'detached' })
await admin.waitForSelector(tid('news-urgent-badge'), { state: 'detached' })
step('the typhoon is ignored, and the menu is no longer red')

// ---- a topic ----
const slug = `annual-report-${stamp}`
await admin.goto(BASE + '/admin/news/topics')
await admin.waitForSelector(tid('news-topics'))
await admin.click(tid('topic-new'))
await admin.fill(tid('topic-name'), `年度报告怎么办${stamp}`)
await admin.fill(tid('topic-slug'), slug)
await admin.fill(tid('topic-intro'), '外国人年度报告的时间、地点和材料，一次看懂。')
await admin.click(tid('topic-save'))
await admin.waitForSelector(`${tid('topic-row')}:has-text("${slug}")`)
step(`the topic ${slug}`)

// ---- writing a lead up, with the first draft ----
await admin.goto(BASE + '/admin/news/inbox')
await lead('visa').waitFor()
await lead('visa').locator(tid('lead-write')).click()
await admin.waitForURL(/\/admin\/news\/\d+$/)
// the page is there before the story is: its status shows once it is read
await admin.waitForSelector(tid('news-edit-status'))
const reportId = Number(new URL(admin.url()).pathname.split('/').pop())
// the reference text and the AI are under the side's "AI 助手" (docs/NEWS_DESK_DESIGN.md §8)
await admin.click('[data-side=ai]')
expect((await admin.inputValue(tid('nf-refs'))).includes('60 days'), 'the writing page has the reference text')
expect(await admin.inputValue(tid('nf-src-name')) === srcName, 'and the source')
await admin.click(tid('nf-ai-draft'))
await admin.waitForSelector(tid('nf-ai-result'))
await shot(admin, 'nw2-03-ai-draft')
await admin.click(tid('nf-ai-use'))
await admin.click('[data-side=check]')
await admin.waitForSelector(tid('nf-facts'))
await admin.waitForSelector(tid('nf-missing'))
// each fact is marked in the text (docs/NEWS_DESK_DESIGN.md §6.2): yellow is checked as the
// source says; red (the English notes do not say 本周 or 年度报告) needs another ground written
for (let n = 0; ; n++) {
  expect(n < 30, 'the facts are all checked')
  const left = admin.locator(`${tid('nf-fact')}[data-state=open]:not([disabled]), ${tid('nf-fact')}[data-state=bad]:not([disabled])`)
  if (!(await left.count())) {
    if (await admin.locator(`${tid('nf-fact')}[data-state=open], ${tid('nf-fact')}[data-state=bad]`).count()) { await admin.waitForTimeout(500); continue }
    break
  }
  await left.first().click()
  const card = admin.locator(tid('nf-mark-card'))
  await card.waitFor()
  if (await card.getAttribute('data-kind') === 'nosrc') {
    await card.locator(tid('nf-mk-other')).click()
    await card.locator(tid('nf-mk-basis')).fill('移民局官网通知原文')
    await card.locator(tid('nf-mk-basis-save')).click()
  } else await card.locator(tid('nf-mk-ok')).click()
  await card.waitFor({ state: 'detached' })
  await admin.click('[data-side=check]')
}
await admin.click('[data-side=settings]')
await admin.selectOption(tid('nf-topic'), { label: `年度报告怎么办${stamp}` })
await admin.click(tid('nf-title-cover'))
await admin.waitForSelector(tid('nf-cover'))
await admin.click('[data-side=check]')
for (const k of ['sources', 'no_names', 'ai']) await admin.check(`[data-check=${k}]`)
await admin.waitForSelector(tid('nf-ready'))
const reportTitle = await admin.inputValue(tid('nf-title'))
await admin.click(tid('nf-publish'))
await admin.click(tid('nf-go'))
await admin.waitForSelector(`${tid('news-edit-status')}:has-text("已发布")`)
step(`the lead is written up as #${reportId}: the sources and the reference text, "AI 初稿", every fact ticked, in the topic`)

// ---- a reader: the link, the topic ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/news')
await cust.waitForSelector(tid('news-home'))
const linkItem = cust.locator(`${tid('news-item')}[data-kind=link]`, { hasText: `马卡蒂周末夜市回归 ${stamp}` })
await linkItem.waitFor()
expect((await linkItem.locator(tid('news-link')).getAttribute('href')) === `${FEED}/a/market-${stamp}`, 'a link opens the original')
await cust.waitForSelector(`${tid('news-topic')}[data-slug="${slug}"]`)
await shot(cust, 'nw2-04-home')
await cust.click(`${tid('news-topic')}[data-slug="${slug}"]`)
await cust.waitForURL(`**/news/topic/${slug}`)
await cust.waitForSelector(tid('news-list'))
await cust.locator(`${tid('news-item')}[data-id="${reportId}"] a`).click()
await cust.waitForSelector(tid('news-article'))
await cust.waitForSelector(tid('news-topic-link'))
await shot(cust, 'nw2-05-article')
step('a reader sees the link with its arrow, and finds the story in its topic')

// ---- something is wrong: a complaint, a correction ----
await cust.click(tid('news-complain'))
await cust.waitForSelector(tid('news-complaint-sheet'))
await cust.click(`label:has(> ${tid('news-cp-false')})`)
await cust.fill(tid('news-cp-body'), `报道说要在头 60 天内办理，但移民局网站写的是 3 月 1 日前。e2e${stamp}`)
await cust.fill(tid('news-cp-email'), `reader${stamp}@example.com`)
await shot(cust, 'nw2-06-complaint')
await cust.click(tid('news-cp-send'))
await cust.waitForSelector(tid('news-complaint-sheet'), { state: 'detached' })

await admin.goto(BASE + '/admin/news/complaints')
await admin.waitForSelector(tid('news-complaints'))
const cp = admin.locator(tid('complaint-row'), { hasText: `e2e${stamp}` })
await cp.waitFor()
await admin.waitForSelector(tid('news-complaints-badge'))
await cp.locator(tid('complaint-correct')).click()
await admin.waitForSelector(tid('complaint-form'))
const fix = `更正：办理期限为每年 1 月 1 日至 3 月 1 日 ${stamp}`
await admin.fill(tid('complaint-correction'), fix)
await admin.fill(tid('complaint-result'), '已核实，正文已更正，谢谢指出。')
await shot(admin, 'nw2-07-complaints')
await admin.click(tid('complaint-go'))
await cp.waitFor({ state: 'detached' })
await cust.reload()
await cust.waitForSelector(`${tid('news-corrections')}:has-text("${fix}")`)
step('the reader complains that something is wrong; the desk answers with a correction, which the story shows')

// ---- a licence, and a licensed copy ----
await admin.goto(BASE + '/admin/news/sources')
await admin.waitForSelector(tid('news-sources'))
await admin.locator(`${tid('source-row')}[data-id="${sourceId}"] ${tid('source-licenses')}`).click()
await admin.waitForSelector(`${tid('license-panel')}[data-source="${sourceId}"]`)
await admin.click(tid('license-new'))
await admin.fill(tid('license-ends'), day(10))
await admin.click(tid('license-save'))
const licRow = admin.locator(tid('license-row')).first()
await licRow.waitFor()
expect(await licRow.getAttribute('data-state') === 'ending', 'a licence ending in ten days is marked')
const licenseId = Number(await licRow.getAttribute('data-id'))
// the signed paper, photographed
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
await admin.setInputFiles(tid('license-upload'), { name: 'licence.png', mimeType: 'image/png', buffer: png })
await admin.waitForSelector(tid('license-file'))
const paper = await admin.request.get(BASE + await admin.locator(tid('license-file')).getAttribute('href'))
expect(paper.ok() && /image\/jpeg/.test(paper.headers()['content-type'] || ''), `the paper is kept: ${paper.status()}`)
await shot(admin, 'nw2-08-license')
step(`the licence #${licenseId} ending in ten days, with its paper`)

await admin.goto(BASE + '/admin/news/new')
await admin.waitForSelector(tid('news-edit'))
await admin.click('[data-side=settings]')
await admin.selectOption(tid('nf-kind'), 'repost')
await admin.selectOption(tid('nf-license'), String(licenseId))
await admin.selectOption(tid('nf-section'), { label: '本地' })
await admin.selectOption(tid('nf-scope'), 'country')
await admin.selectOption(tid('nf-country'), 'PH')
await admin.fill(tid('nf-title'), `马尼拉今晚起实施交通管制 ${stamp}`)
await admin.fill(tid('nf-dek'), '为配合周末活动，马卡蒂部分道路今晚起临时封闭。')
await admin.fill(tid('nf-p'), '马卡蒂市政府宣布，为配合周末的大型活动，阿亚拉大道部分路段从今晚十点起临时封闭，周一早上五点恢复通行。' +
  `市政府建议市民改走其他道路，或者乘坐公共交通出行。（本文经授权转载 ${stamp}）`)
await admin.locator('.src select').first().selectOption({ label: srcName })
await admin.click('[data-side=check]')
for (const k of ['sources', 'no_names']) await admin.check(`[data-check=${k}]`)
await admin.waitForSelector(tid('nf-ready'))
await admin.click(tid('nf-publish'))
await admin.click(tid('nf-go'))
await admin.waitForSelector(`${tid('news-edit-status')}:has-text("已发布")`)
const repostId = Number(new URL(admin.url()).pathname.split('/').pop())
await cust.goto(BASE + `/news/${repostId}`)
await cust.waitForSelector(`${tid('news-repost')}:has-text("${srcName}")`)
await shot(cust, 'nw2-09-repost')
const repostHTML = await (await cust.request.get(`${BASE}/zh/news/${repostId}`)).text()
expect(/<meta name="robots" content="noindex/.test(repostHTML), 'a licensed copy whose licence does not say so is not indexed')
expect(repostHTML.includes(srcName), 'the first screen names the source')
step(`a licensed copy #${repostId} goes out naming its source, and is not indexed`)

// ---- Traditional Chinese, a country's list ----
const hant = await cust.request.get(`${BASE}/zh-Hant/news/${reportId}`)
const hantHTML = await hant.text()
expect(hant.ok() && hantHTML.includes('報告') && hantHTML.includes('hreflang="zh-Hant"'), `the story in Traditional Chinese, with hreflang: ${hant.status()}`)
const list = await cust.request.get(`${BASE}/zh/news/ph`)
expect(list.ok() && (await list.text()).includes(reportTitle), `the country's list page answers with the story: ${list.status()}`)
const topicPage = await cust.request.get(`${BASE}/zh/news/topic/${slug}`)
expect(topicPage.ok(), `the topic's page answers: ${topicPage.status()}`)
await cust.goto(BASE + '/news')
await cust.waitForSelector(tid('news-home'))
await cust.click(tid('news-country-list'))
await cust.waitForURL('**/news/ph')
await cust.waitForSelector(tid('news-list'))
await cust.waitForSelector(`${tid('news-item')}[data-id="${reportId}"]`)
await shot(cust, 'nw2-10-country')
step('the story\'s Traditional Chinese page says so in hreflang; the country\'s list page has it')

// ---- a computer: how wide the story is (docs/NEWS_WIDE_DESIGN.md §3) ----
// the left column has the briefs and the next news of the channel: here the
// story itself and seven more, whatever else this database has
const pc = await open({ width: 1440, height: 900 })
await pc.route('**/api/v1/news/home?*', async route => {
  const res = await route.fetch(), home = await res.json()
  if (new URL(route.request().url()).searchParams.get('kind')) return route.fulfill({ response: res, json: home })
  const card = n => ({ id: 900000 + n, kind: 'report', title: `更多新闻第 ${n} 条`, section: '本地', section_code: 'local', scope: 'country', at: new Date().toISOString(), comments: 0, likes: 0, weight: 'normal' })
  const items = [{ ...card(0), id: reportId }, ...[1, 2, 3, 4, 5, 6].map(card)]
  return route.fulfill({ response: res, json: { ...home, top: undefined, flash: [{ ...card(7), kind: 'brief' }], items } })
})
await pc.goto(BASE + `/news/${reportId}`)
await pc.waitForSelector(tid('news-side'))
for (const [w, columns, page] of [[1440, 2, 1192], [2560, 3, 1680], [1920, 3, 1680], [1700, 3, 1604], [1024, 2, 984]]) {
  await pc.setViewportSize({ width: w, height: 900 })
  await pc.waitForSelector(tid('news-side-first'), { state: columns === 3 ? 'visible' : 'detached' })
  const at = await pc.evaluate(() => {
    const box = id => { const b = document.querySelector(`[data-testid="${id}"]`)?.getBoundingClientRect(); return b && { l: b.left, r: b.right, w: b.width } }
    const body = document.querySelector('[data-testid="news-body"]')
    return { top: box('plaza-top'), story: box('news-article'), side: box('news-side'), first: box('news-side-first'),
      bar: innerWidth - document.documentElement.getBoundingClientRect().width, line: body.clientWidth / parseFloat(getComputedStyle(body).fontSize), over: document.documentElement.scrollWidth - document.documentElement.clientWidth }
  })
  const near = (a, b) => Math.abs(a - b) < 1.5
  // the scrollbar's room is kept at the side (pageWidth.css): a page as wide as the window is that much less
  expect(near(at.top.w, page) || near(at.top.w, page - at.bar), `${w}: the page is ${page} wide (${at.top.w})`)
  expect(near((at.first ?? at.story).l, at.top.l) && near(at.side.r, at.top.r), `${w}: the columns end where the channels do (${JSON.stringify(at)})`)
  expect(at.line <= 40.1 && at.over <= 0, `${w}: a line of 40 characters at most, nothing sticks out (${at.line}, ${at.over})`)
  if (w === 1700) await shot(pc, 'nw2-11-wide')
}
await pc.setViewportSize({ width: 1700, height: 900 })
await pc.waitForSelector(tid('news-side-more'))
const [fig, img] = await Promise.all(['.nwa .cover', '.nwa .cover img'].map(q => pc.locator(q).boundingBox()))
expect(img.height > 100 && fig.height >= img.height - 1, `the cover is not squeezed under the text (${fig.height} < ${img.height})`)
expect(await pc.locator(`${tid('news-side-more')} a`).count() === 5, 'five more news on the left')
expect(await pc.locator(`.nwa-side a[href="/news/${reportId}"]`).count() === 0, 'the story is not listed beside itself')
// "Aa" and 转发 are in the line of who wrote it
await pc.click(`${tid('news-article')} ${tid('news-size')}`)
await pc.locator(`${tid('news-article')} ${tid('news-sizes')} .pill`).last().click()
await pc.waitForSelector(tid('news-sizes'), { state: 'detached' })
await pc.click(`${tid('news-article')} ${tid('news-share-top')}`)
await pc.waitForSelector(tid('news-share-sheet'))
await pc.click(`${tid('news-share-sheet')} .sheet-foot button`)
await pc.click(tid('news-flash-more'))
await pc.waitForURL('**/news?k=brief')
await pc.waitForSelector('[data-sec=brief].on')
step('on a computer the story is as wide as the channels: two columns, three from 1600 with more news on the left; "更多快讯" opens the briefs')
// 返回 over a story (docs/POST_PAGE_DESIGN.md §10): to the topic it was opened from
await pc.setViewportSize({ width: 1440, height: 900 })
await pc.goto(BASE + `/news/topic/${slug}`)
const told = pc.locator(`${tid('news-item')}[data-id="${reportId}"]`)
await backKept(pc, { card: told, link: told.locator('a').first(), over: 'news-article', home: '/news', shot: () => shot(pc, 'nw2-12-pc-back') })
await pc.waitForSelector('[data-sec]')
step('返回 over a story on a computer leads back to its topic as it was; opened by a link, to the news')

} finally {
  await api(admin, 'PUT', '/admin/community/settings', community).catch(e => errors.push('restoring the community rules: ' + e.message))
  feed.close()
}

if (errors.length) { console.error(errors.join('\n')); process.exitCode = 1 }
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
