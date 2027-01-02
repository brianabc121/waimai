// The plaza on a computer (docs/PLAZA_PC_DESIGN.md, first batch; the top
// rows since §21): no left column, the city, the channels, the search, "发言"
// and "我的 ▾" in one row on top, the sort and the topics under it; the posts
// five to a row at 1440, four at 1024; a
// post opened from the list is its own page (docs/POST_PAGE_DESIGN.md), ← and
// → go to the one before and after, and "返回" or the browser's back finds the
// list where it was; the same address opened afresh is the same page, under
// the plaza's top row, not "个人中心", and as wide as it. A person's page has
// its card on the left (docs/PERSON_PAGE_DESIGN.md): the likes and the comments
// on each post, 举报 and 拉黑 under "⋯", one's own with "发言", and "返回"
// leads back along the way one came, to the list where it was. Writing and the news are in the plaza's frame too
// (third batch; a story's page: news2.cjs). An iPad and a phone
// open the post as a page too, and the way back finds the list where it was.
// Usage: BASE_URL=http://localhost:8080 node e2e/plazapc.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 1 })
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
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const path = (p) => new URL(p.url()).pathname

// ---- the platform opens Makati, and lets a new customer write a few at once ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0,
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
step(`the platform opens Makati (#${makati.id})`)

// ---- a customer writes four posts ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + `/account/login?next=${encodeURIComponent('/plaza')}`)
await pc.fill(tid('login-phone'), phone())
await pc.check(tid('login-agree'))
await pc.click(tid('login-send'))
await pc.waitForURL('**/plaza')
await api(pc, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `电脑${stamp}`, age_min: 0 })
const words = ['牛肉面', '珍珠奶茶', '卤肉饭', '盐酥鸡']
const ids = []
for (const w of words) {
  const r = await api(pc, 'POST', '/customer/posts', { body: `求推荐 Makati 好吃的${w} pc${stamp}`, photos: [], topic: 'ask', order_no: '', items: [], plaza_id: makati.id, at: null })
  ids.push(r.id)
}
for (const id of ids) expect((await api(pc, 'GET', `/posts/${id}`)).status === 'published', `post ${id} is out`)
step(`a customer writes ${ids.join(', ')}`)

// ---- the plaza on a computer ----
async function toMakati(p) {
  await p.waitForSelector(tid('plaza'))
  await p.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=plaza][data-city]'))
  if (!(await p.locator(tid('plaza-cities')).count())) await p.click(tid('plaza-city'))
  await p.click(`${tid('city')}[data-id="${makati.id}"]`)
  await p.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
  // "推荐" may have the same posts: the cards are the newest's once its answer is in
  await Promise.all([p.waitForResponse(r => /\/feed\?.*\btab=new\b/.test(r.url())), p.click('[data-tab=new]')])
  await p.waitForTimeout(300)
  await p.locator(`${tid('plaza-card')}[data-id="${ids[3]}"]`).waitFor()
}
await pc.goto(BASE + '/plaza')
await toMakati(pc)
expect(await pc.locator('.pz-rail').count() === 0, 'no left column')
const top = tid('plaza-top')
for (const id of ['plaza-city', 'plaza-ch-feed', 'plaza-ch-news', 'plaza-search', 'plaza-write', 'plaza-me'])
  expect(await pc.locator(`${top} ${tid(id)}`).count() === 1, `${id} is in the top row`)
expect(await pc.locator(`${top} ${tid('plaza-ch-feed')}.on`).count() === 1, '动态 is lit')
const row2 = tid('plaza-row2')
expect(await pc.locator(`${row2} [data-tab=new]`).count() === 1 && await pc.locator(`${row2} [data-topic]`).count() > 0, 'the sort and the topics in the second row')
expect(await pc.locator('[data-topic=run]').count() === 0, 'no topic 拼单: group orders are not in the plaza (brian 2027-01-02)')
expect((await pc.locator(tid('plaza-city-note')).innerText()).includes('100'), 'the second row says: 100 km')
expect(await pc.locator(`${tid('plaza-cards')} .pcol`).count() === 5, 'five columns at 1440')
await shot(pc, 'pzpc-01-feed')
// the cities open under their button, the search ready to type in; Esc, a
// press beside them and the button itself close them (PLAZA_RADIUS_DESIGN §14.4)
const cities = pc.locator(tid('plaza-cities'))
for (const shut of [() => pc.keyboard.press('Escape'), () => pc.mouse.click(1400, 600), () => pc.click(tid('plaza-city'))]) {
  await pc.click(tid('plaza-city'))
  await cities.waitFor()
  await shut()
  await cities.waitFor({ state: 'detached' })
}
await pc.click(tid('plaza-city'))
await pc.waitForFunction(() => document.activeElement?.dataset.testid === 'cities-search')
const [under, over] = [await pc.locator(tid('plaza-city')).boundingBox(), await cities.boundingBox()]
expect(over.y >= under.y + under.height && over.width < 720 && Math.abs(over.x - under.x) < 2, 'a window under the button, not a page')
await shot(pc, 'pzpc-01a-cities')
await pc.click(tid('cities-close'))
step('the cities open in a window under their button and close with Esc, a press beside it, or the button')
// "我的 ▾": one menu for every channel; Esc closes it
await pc.click(tid('plaza-me'))
await pc.waitForSelector(tid('plaza-me-menu'))
for (const id of ['plaza-mine', 'market-mine', 'jobs-mine', 'mine-seeker-card', 'mine-my-hiring', 'news-mine', 'mine-blocks', 'mine-privacy', 'mine-rules'])
  expect(await pc.locator(`${tid('plaza-me-menu')} ${tid(id)}`).count() === 1, `"我的" has ${id}`)
expect(!/hp\.nav/.test(await pc.locator(tid('plaza-me-menu')).innerText()), '"我的招聘" in words, not its key')
await shot(pc, 'pzpc-01b-mine')
await pc.keyboard.press('Escape')
await pc.waitForSelector(tid('plaza-me-menu'), { state: 'detached' })
step('no left column: city, channels, search, "发言" and "我的 ▾" on top; sort and topics under it; five columns')
await pc.setViewportSize({ width: 1024, height: 900 })
await pc.waitForFunction(() => document.querySelectorAll('[data-testid=plaza-cards] .pcol').length === 4)
const row1 = await pc.locator(tid('plaza-top')).boundingBox()
expect(row1 && row1.height < 75, `the top row fits in one line at 1024 (${row1?.height})`)
await shot(pc, 'pzpc-01c-1024')
await pc.setViewportSize({ width: 1440, height: 900 })
await pc.waitForFunction(() => document.querySelectorAll('[data-testid=plaza-cards] .pcol').length === 5)
step('at 1024 the top row still fits and the posts are four to a row')

// newest first: ids[3], ids[2], ids[1], ids[0]
const onPost = (p, id) => p.waitForSelector(`${tid('post-panes')}[data-id="${id}"]`)
const noWindow = async p => expect(await p.locator('.ov-mask').count() === 0, 'a page, not a window over the list')
const atTop = async p => expect(await p.evaluate(() => scrollY) === 0, 'the post is seen from its top')
const listSeen = async (p, id) => ({ id, path: path(p), ...await p.evaluate(i => ({ y: scrollY, top: document.querySelector(`[data-testid=plaza-card][data-id="${i}"]`).getBoundingClientRect().top }), id) })
// the list as it was: the address, the scrolling, the card where it was pressed
async function backAt(p, was) {
  await p.waitForSelector(`${tid('plaza-card')}[data-id="${was.id}"]`)
  await p.waitForTimeout(400)
  const now = await listSeen(p, was.id)
  expect(now.path === was.path && Math.abs(now.y - was.y) < 4 && Math.abs(now.top - was.top) < 4, `the list is where it was (${JSON.stringify([was, now])})`)
}
async function openCard(p, id, by = 120) {
  await p.evaluate(y => window.scrollTo(0, y), by)
  await p.waitForTimeout(300)
  const was = await listSeen(p, id)
  await p.locator(`${tid('plaza-card')}[data-id="${id}"]`).click()
  await onPost(p, id)
  return was
}
const was = await openCard(pc, ids[2])
expect(path(pc) === `/p/${ids[2]}`, `the address is the post's: ${path(pc)}`)
await noWindow(pc)
await atTop(pc)
await shot(pc, 'pzpc-02-post')
await pc.click(tid('post-next'))
await onPost(pc, ids[1])
expect(path(pc) === `/p/${ids[1]}`, '"下一条" goes to the next one')
await pc.keyboard.press('ArrowRight')
await onPost(pc, ids[0])
await pc.keyboard.press('ArrowLeft')
await onPost(pc, ids[1])
await pc.click(tid('post-prev'))
await onPost(pc, ids[2])
await pc.keyboard.press('ArrowLeft')
await onPost(pc, ids[3])
await pc.click(tid('post-back'))
await backAt(pc, was)
step('a post opens as its own page; "下一条", "上一条" and ← → go along the list; one "返回" and the list is where it was')

const again = await openCard(pc, ids[0])
await pc.goBack()
await backAt(pc, again)
step('the browser\'s back leads to the same place')

// what is written on the post's page goes out once: the list kept behind it has the same sheet
await openCard(pc, ids[2])
await pc.click(tid('detail-write'))
await pc.waitForSelector(tid('comment-box'))
expect(await pc.locator(tid('comment-box')).count() === 1, 'one sheet to write in')
await pc.fill(tid('comment-box'), `一条评论 ${stamp}`)
await pc.keyboard.press('ArrowLeft')
expect(path(pc) === `/p/${ids[2]}`, 'an arrow in the box stays on the post')
await pc.click(tid('comment-send'))
await pc.waitForFunction(w => document.querySelector('[data-testid=post-comments]')?.textContent.includes(w), `一条评论 ${stamp}`)
await pc.waitForTimeout(500)
expect((await api(pc, 'GET', `/posts/${ids[2]}`)).comments.length === 1, 'the comment is written once')
step('a comment is written on the post\'s page')

// opened by its address: nothing before or after it, "返回" is the plaza; the
// page is as wide as the plaza's top row, "说点什么" on the screen from the start
await pc.goto(BASE + `/p/${ids[0]}`)
await onPost(pc, ids[0])
await noWindow(pc)
expect(await pc.locator(tid('post-next')).count() === 0 && await pc.locator(tid('post-prev')).count() === 0, 'no list, nothing before or after it')
expect(await pc.locator(tid('plaza-top')).count() === 1 && await pc.locator('.pz-rail').count() === 0, 'under the plaza\'s top row, no left column')
expect(await pc.locator(`${tid('nav-plaza')}.on`).count() === 1, '"广场" is lit, not "个人中心"')
await shot(pc, 'pzpc-03-post-page')
for (const [width, height, wide] of [[2560, 1300, 1680], [1707, 900, 1611], [1440, 900, 1192], [1024, 768, 984]]) {
  await pc.setViewportSize({ width, height })
  await pc.waitForTimeout(300)
  const [row, panes, write] = await Promise.all(['plaza-top', 'post-panes', 'detail-write'].map(id => pc.locator(tid(id)).boundingBox()))
  const bar = await pc.evaluate(() => innerWidth - document.documentElement.getBoundingClientRect().width) // the scrollbar's room (pageWidth.css)
  expect(Math.abs(panes.width - wide) <= bar + 1, `the post is ${wide} wide at ${width} (${panes.width})`)
  expect(Math.abs(panes.x - row.x) < 1.5 && Math.abs(panes.x + panes.width - row.x - row.width) < 1.5, `and ends where the channels do at ${width} (${JSON.stringify([row, panes])})`)
  expect(write.y + write.height <= height, `"说点什么" is on the screen at ${width}`)
  expect(await pc.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `nothing is wider than the window at ${width}`)
}
await pc.setViewportSize({ width: 1440, height: 900 })
await pc.goto(BASE + `/p/${ids[1]}`)
await onPost(pc, ids[1])
await pc.evaluate(() => { const s = { ...history.state }; delete s.back; history.replaceState(s, '') })
await pc.click(tid('post-back'))
await pc.waitForSelector(tid('plaza'))
step('its own address is the same page, as wide as the channels at 2560, 1707, 1440 and 1024; "返回" leads to the plaza')
const handle = (await api(pc, 'GET', `/posts/${ids[0]}`)).author.handle
await pc.goto(BASE + '/plaza')
await toMakati(pc)
const left = await openCard(pc, ids[2])
await pc.click(tid('post-author'))
await pc.waitForURL(`**/u/${handle}`)
await pc.waitForSelector(`${tid('person-grid')} ${tid('person-post')}`)
// one's own page: who sees it, a cover to add, and "发言"
for (const id of ['person-edit', 'person-cover-edit', 'person-seen', 'person-write', 'person-share'])
  expect(await pc.locator(tid(id)).count() === 1, `one's own page has ${id}`)
expect(await pc.locator(tid('person-more')).count() === 0, 'nobody reports or blocks themselves')
const said = pc.locator(`${tid('person-post')}[data-id="${ids[2]}"]`)
expect((await said.locator(tid('person-post-comments')).innerText()).trim() === '1', 'the post says it has one comment')
await shot(pc, 'pzpc-04-person')
// down the page, a post, and back: the page where it was
await pc.setViewportSize({ width: 1440, height: 420 })
await pc.evaluate(() => window.scrollTo(0, 260))
await pc.waitForTimeout(300)
const y = await pc.evaluate(() => scrollY)
expect(y > 100, `the page scrolls (${y})`)
await pc.locator(`${tid('person-post')}[data-id="${ids[0]}"]`).click()
await onPost(pc, ids[0])
await pc.click(tid('post-back'))
await pc.waitForSelector(tid('person-grid'))
await pc.waitForTimeout(400)
expect(Math.abs(await pc.evaluate(() => scrollY) - y) < 4, 'back from a post the page is where it was')
await pc.setViewportSize({ width: 1440, height: 900 })
// "返回" on the page leads to the post it was opened from, and that to the list
await pc.click(tid('person-back'))
await onPost(pc, ids[2])
await pc.click(tid('post-back'))
await backAt(pc, left)
step('a person\'s page has its card on the left, the comments on each post and "发言" on one\'s own; "返回" goes back along the way, to the list where it was')
// another's page, as wide as brian's window: 举报 and 拉黑 only under "⋯", which Esc closes
const see = await open({ width: 1707, height: 970 })
await see.goto(BASE + `/u/${handle}`)
await see.waitForSelector(tid('person-grid'))
expect(await see.locator(tid('person-block')).count() === 0 && await see.locator(tid('person-report')).count() === 0, '举报 and 拉黑 are not in sight')
await see.click(tid('person-more'))
await see.locator(tid('person-block')).waitFor()
expect(await see.locator(tid('person-report')).count() === 1, 'both are under "⋯"')
await see.keyboard.press('Escape')
await see.locator(tid('person-block')).waitFor({ state: 'detached' })
await shot(see, 'pzpc-04b-person-1707')
await see.click(tid('person-back'))
await see.waitForSelector(tid('plaza'))
await see.context().close()
step('on another\'s page 举报 and 拉黑 are under "⋯"; opened by a link, "返回" is the plaza')

// ---- third batch: writing and the news in the plaza's frame ----
await pc.goto(BASE + '/plaza/write')
await pc.waitForSelector(tid('compose-publish'))
expect(await pc.locator(tid('plaza-top')).count() === 1, 'writing has the plaza\'s top row')
expect(await pc.locator(`${tid('nav-plaza')}.on`).count() === 1, 'writing lights "广场", not "个人中心"')
const form = await pc.locator('.pzp-body.narrow').boundingBox()
expect(form && form.width <= 641, `the form is 640 wide (${form?.width})`)
await shot(pc, 'pzpc-05-write')
await pc.goto(BASE + '/news')
await pc.waitForSelector(tid('news-home'))
await pc.waitForSelector('.nw-side')
expect(await pc.locator(`${tid('plaza-top')} ${tid('plaza-ch-news')}.on`).count() === 1, 'the news has the top row, 新闻 lit')
await shot(pc, 'pzpc-06-news')
// a story's own page is in news2.cjs: no news is out yet when this script runs
step('writing and the news are in the plaza\'s frame')

// ---- a phone: still a page, and back finds the list where it was ----
const ph = await open({ width: 390, height: 844 })
await ph.goto(BASE + '/plaza')
await toMakati(ph)
expect(await ph.locator(tid('plaza-top')).count() === 0, 'no computer top row on a phone')
const card = ph.locator(`${tid('plaza-card')}[data-id="${ids[0]}"]`)
await card.scrollIntoViewIfNeeded()
await ph.waitForTimeout(200)
const py = await ph.evaluate(() => scrollY)
await card.click()
await ph.waitForURL(`**/p/${ids[0]}?**`)
await ph.waitForSelector(tid('post'))
await noWindow(ph)
await ph.goBack()
await ph.waitForSelector(`${tid('plaza-card')}[data-id="${ids[0]}"]`)
await ph.waitForTimeout(300)
expect(Math.abs(await ph.evaluate(() => scrollY) - py) < 4, `back finds the list where it was (${py})`)
step('a phone opens the post as a page, and back finds the list where it was')

// ---- an iPad: the two halves, "下一条" beside the title, and the same way back ----
const pad = await open({ width: 820, height: 1180 })
await pad.goto(BASE + '/plaza')
await toMakati(pad)
const padWas = await openCard(pad, ids[2], 60)
await noWindow(pad)
await pad.click(tid('post-next'))
await onPost(pad, ids[1])
await shot(pad, 'pzpc-08-ipad')
await pad.click(tid('me-back'))
await backAt(pad, padWas)
step('an iPad has the two halves and "下一条", and back finds the list where it was')

// clean up: the posts go; the rules, the country and the city as they were
for (const id of ids) await api(pc, 'DELETE', `/customer/posts/${id}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plazapc: all good')
})().catch(e => { console.error(e); process.exit(1) })
