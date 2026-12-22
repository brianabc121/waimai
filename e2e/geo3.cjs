// AI 搜索第三批 (docs/GEO_DESIGN.md §6.7, §7, §11.2): the city page's lists
// — worked out when the server starts and each night — in the app (a chip
// for each list, the first five, the rest on a tap, how it is ranked and the
// day) and in the first screen a crawler reads (a heading for each, the
// stores in order, an ordered ItemList); a news with a table and a bar chart,
// as the monthly data's drafts have, written in the editor and read by a
// customer; the platform's other pages in the back office go into the
// mall's Organization, one @id with the news' publisher.
// Usage: BASE_URL=http://localhost:8080 node e2e/geo3.cjs   (seed data, SEO_NOINDEX=false)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const fail = m => { throw new Error(m) }
const tid = id => `[data-testid=${id}]`
const stamp = Date.now() % 100000
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('dialog', d => d.accept())
  return page
}
const ua = 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot'
const firstScreen = async path => (await fetch(BASE + path, { headers: { 'User-Agent': ua, 'Accept-Language': 'zh-CN' } })).text()
const lds = html => [...html.matchAll(/<script type="application\/ld\+json" data-p>(.*?)<\/script>/g)].map(m => JSON.parse(m[1]))
  .flatMap(x => Array.isArray(x) ? x : x['@graph'] || [x])

// ---- the city page in the app ----
const cu = await open({ width: 390, height: 844 })
await cu.goto(BASE + '/mall/ph/makati')
const ranks = cu.locator(tid('city-ranks'))
await ranks.waitFor()
const chips = ranks.locator('.chips button')
const keys = await chips.evaluateAll(l => l.map(b => b.dataset.key))
if (!keys.length || keys[0] !== 'top' && keys[0] !== 'rated' && keys[0] !== 'new') fail('lists ' + keys)
if (await chips.first().getAttribute('aria-selected') !== 'true') fail('the first list is not the one shown')
const rows = () => ranks.locator(tid('city-rank-item'))
const firstKey = keys[0]
const n = await rows().count()
if (n < 1 || n > 5) fail(`${n} stores shown at first`)
const note = await ranks.locator(tid('city-rank-note')).innerText()
if (!/\d{4}-\d{2}-\d{2} 更新。$/.test(note)) fail('the note does not say the day: ' + note)
if (await ranks.locator(tid('city-rank-more')).count()) {
  const more = ranks.locator(tid('city-rank-more'))
  const all = Number((await more.innerText()).match(/\d+/)[0])
  await more.click()
  if (await rows().count() !== all) fail(`"查看前 ${all} 名" shows ${await rows().count()}`)
  await more.click()
  if (await rows().count() !== 5) fail('收起 does not go back to five')
}
await cu.screenshot({ path: `${SHOTS}/geo3-01-city.png`, fullPage: true })
if (keys.length > 1) {
  await chips.nth(1).click()
  await ranks.locator(`.rows[data-key=${keys[1]}]`).waitFor()
  if ((await ranks.locator(tid('city-rank-note')).innerText()) === note) fail('the second list has the first one\'s note')
}
// a store in a list is its page
const href = await ranks.locator(tid('city-rank-item')).first().getAttribute('href')
if (!href || !href.startsWith('/')) fail('a list item links to ' + href)
step(`the city page shows the lists ${keys.join(', ')}: five at first, the rest on a tap, how and when they were ranked`)

// ---- the same in the first screen, and an ordered ItemList ----
const html = await firstScreen('/mall/ph/makati')
const h2s = [...html.matchAll(/<section class="fs-rank"><h2>(.*?)<\/h2>/g)].map(m => m[1])
if (h2s.length !== keys.length) fail(`the first screen has ${h2s.length} lists, the app ${keys.length}`)
if (!html.includes(note.replace(/“/g, '“'))) fail('the first screen does not say ' + note)
const graph = lds(html)
const ranked = graph.find(x => x['@type'] === 'ItemList' && x.itemListOrder)
if (keys.includes('top')) {
  if (!ranked || ranked.itemListOrder !== 'https://schema.org/ItemListOrderDescending' || !ranked.itemListElement.length ||
    !ranked.name.endsWith(' · 本月最多人点')) fail('ItemList ' + JSON.stringify(ranked))
  // it is the app's list in the app's order
  await cu.goto(BASE + '/mall/ph/makati')
  await ranks.waitFor()
  const names = await rows().evaluateAll(l => l.map(a => a.querySelector('.name').textContent.trim()))
  const ld = ranked.itemListElement.slice(0, names.length).map(x => x.name)
  if (JSON.stringify(names) !== JSON.stringify(ld)) fail(`app ${names} / ItemList ${ld}`)
}
step('a crawler reads the same lists under their headings' + (ranked ? ', the first an ordered ItemList' : ''))

// ---- the platform's other pages: one organisation ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
await admin.goto(BASE + '/admin/seo')
const same = admin.locator(tid('seo-same-as'))
await same.waitFor()
const was = await same.inputValue()
await same.fill(`https://www.youtube.com/@hippo${stamp}\nhttps://www.facebook.com/hippo${stamp}`)
await same.blur()
await admin.click(tid('seo-save'))
await admin.waitForSelector(tid('seo-saved'))
await same.scrollIntoViewIfNeeded()
await admin.screenshot({ path: `${SHOTS}/geo3-02-same-as.png` })
const org = lds(await firstScreen('/')).find(x => x['@type'] === 'Organization')
if (!org || !org['@id'].endsWith('/#org') || !(org.sameAs || []).includes(`https://www.youtube.com/@hippo${stamp}`) ||
  !(org.alternateName || []).includes('Hippo Order')) fail('Organization ' + JSON.stringify(org))
// a bad address is not saved
await same.fill('http://example.com/not-https')
await same.blur()
await admin.click(tid('seo-save'))
await admin.waitForSelector(tid('seo-error'))
await same.fill(was)
await same.blur()
await admin.click(tid('seo-save'))
await admin.waitForSelector(tid('seo-saved'))
step('the platform\'s other pages go into the mall\'s Organization (one @id, Hippo Order as its other name); http is refused')

// ---- a news with a table and a bar chart ----
await admin.goto(BASE + '/admin/news')
await admin.waitForSelector(tid('news-desk'))
await admin.click(tid('news-new'))
await admin.waitForSelector(tid('news-edit'))
await admin.click('[data-side=settings]')
await admin.selectOption(tid('nf-section'), { label: '本地' })
await admin.selectOption(tid('nf-scope'), 'country')
await admin.selectOption(tid('nf-country'), 'PH')
const title = `11 月马卡蒂外卖数据 ${stamp}`
await admin.fill(tid('nf-title'), title)
await admin.fill(tid('nf-dek'), '上个月最多人点的店、卖得最多的商品、各类店铺的订单占比和下单高峰。')
await admin.fill(tid('nf-p'), '11 月，马卡蒂在河马点餐上完成的外卖和自取订单里，中餐占 52%，饮品占 21%。11:00–13:00 是下单最多的两个小时，占全天的 31%。' +
  '数据来自河马点餐平台 11 月 1–30 日在马卡蒂完成的外卖和自取订单，不含取消的订单、退掉的商品和外卖平台转来的订单；只列排名和比例，不公布单店订单数和金额。')
// a table and shares from the paper's insert menu (docs/NEWS_DESK_DESIGN.md §5.2)
await admin.click(tid('nf-insert'))
await admin.click('[data-add=table]')
await admin.locator(tid('nf-table')).last().fill('# | 商品 | 店铺\n1 | 小炒肉 | 一品湘\n2 | 珍珠奶茶 | 茶小白')
await admin.locator(tid('nf-table')).last().press('Tab')
await admin.click(tid('nf-insert'))
await admin.click('[data-add=bars]')
await admin.locator(tid('nf-table')).last().fill('中餐 | 52\n饮品 | 21\n其他 | 27')
await admin.locator(tid('nf-table')).last().press('Tab')
const impact = admin.locator(tid('nf-impact'))
await impact.nth(0).fill('想知道附近哪家店最多人点，可以看城市页面上的榜单')
await impact.nth(1).fill('这些数字只算河马点餐上的订单，不代表整个城市')
await admin.fill(tid('nf-src-name'), '河马点餐订单数据')
await admin.fill(tid('nf-src-url'), BASE + '/mall/ph/makati')
await admin.click(tid('nf-title-cover'))
await admin.waitForSelector(tid('nf-cover'))
await admin.click('[data-side=check]')
for (const k of ['facts', 'sources', 'no_names']) await admin.check(`[data-check=${k}]`)
await admin.waitForSelector(tid('nf-ready'))
await admin.click(tid('nf-publish'))
await admin.click(tid('nf-go'))
await admin.waitForSelector(`${tid('news-edit-status')}:has-text("已发布")`)
const newsId = Number(new URL(admin.url()).pathname.split('/').pop())
if (!(newsId > 0)) fail('no news id')

await cu.goto(`${BASE}/news/${newsId}`)
await cu.waitForSelector(tid('news-article'))
const cells = await cu.locator(`${tid('news-table')} td`).allInnerTexts()
if (cells.join('|') !== '1|小炒肉|一品湘|2|珍珠奶茶|茶小白') fail('the table reads ' + cells.join('|'))
if (await cu.locator(`${tid('news-bars')} .bar`).count() !== 3 && await cu.locator(`${tid('news-bars')} li`).count() !== 3) fail('not three bars')
await cu.waitForLoadState('networkidle')
await cu.locator(tid('news-table')).scrollIntoViewIfNeeded()
await cu.waitForTimeout(300)
await cu.screenshot({ path: `${SHOTS}/geo3-03-news-table.png` })
const nh = await firstScreen(`/zh/news/${newsId}`)
if (!nh.includes('<table class="fs-table">') || !nh.includes('<td>52%</td>')) fail('the news\'s first screen has no table')
const pub = lds(nh).find(x => x['@type'] === 'NewsArticle')?.publisher
if (!pub || pub.parentOrganization?.['@id'] !== org['@id']) fail('the news\' publisher is not the platform\'s: ' + JSON.stringify(pub))
step(`a news with a table and a bar chart (#${newsId}): the editor writes them, the customer reads them, the first screen has them; its publisher is the platform's`)

if (errors.length) fail(errors.join('\n'))
await browser.close()
console.log('geo3 e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
