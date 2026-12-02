// The plaza on a computer (docs/PLAZA_PC_DESIGN.md, first batch): the left
// column with the city, "发言" and the channels; the posts four to a row; a
// post opened from the list opens over it with its own address, ← and → go
// to the one before and after, Esc closes it and the list is where it was;
// the browser's back closes it too; the same address opened afresh is the
// post's page beside the plaza's column, not "个人中心". A person's page has
// its card on the left. Writing and the news are in the plaza's frame too
// (third batch), a story 640 wide with a column beside it. On a phone a post
// is still its own page, and the way back finds the list where it was.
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
  const r = await api(pc, 'POST', '/customer/posts', { body: `求推荐 Makati 好吃的${w} pc${stamp}`, photos: [], topic: 'ask', order_id: 0, items: [], plaza_id: makati.id, at: null })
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
  await p.click('[data-tab=new]')
  await p.locator(`${tid('plaza-card')}[data-id="${ids[3]}"]`).waitFor()
}
await pc.goto(BASE + '/plaza')
await toMakati(pc)
expect(await pc.locator(tid('plaza-rail')).count() === 1, 'the left column')
expect(await pc.locator(`${tid('plaza-rail')} ${tid('plaza-write')}`).count() === 1, '"发言" is in the left column')
expect(await pc.locator(`${tid('plaza-rail')} ${tid('plaza-ch-feed')}.on`).count() === 1, '动态 is lit in the column')
expect((await pc.locator(tid('rail-city-note')).innerText()).includes('100'), 'under the city: 100 km')
expect(await pc.locator(`${tid('plaza-cards')} .pcol`).count() === 4, 'four columns at 1440')
expect(await pc.locator('.pz-bar [data-topic]').count() > 0 && await pc.locator(`.pz-bar ${tid('plaza-search')}`).count() === 1, 'topics, search and tabs in one row')
await shot(pc, 'pzpc-01-feed')
step('the left column with the city, "发言" and the channels; four columns; one row on top')

// newest first: ids[3], ids[2], ids[1], ids[0]
await pc.evaluate(() => window.scrollTo(0, 120))
await pc.waitForTimeout(200)
const y0 = await pc.evaluate(() => scrollY)
const listAt = path(pc)
await pc.locator(`${tid('plaza-card')}[data-id="${ids[2]}"]`).click()
await pc.waitForSelector(`${tid('post-overlay')}[data-id="${ids[2]}"] ${tid('post-panes')}`)
expect(path(pc) === `/p/${ids[2]}`, `the address is the post's: ${path(pc)}`)
expect(await pc.locator(tid('plaza')).count() === 1, 'the list is still under it')
await shot(pc, 'pzpc-02-overlay')
await pc.keyboard.press('ArrowRight')
await pc.waitForSelector(`${tid('post-overlay')}[data-id="${ids[1]}"] ${tid('post-panes')}[data-id="${ids[1]}"]`)
expect(path(pc) === `/p/${ids[1]}`, '→ goes to the next one')
await pc.keyboard.press('ArrowLeft')
await pc.waitForSelector(`${tid('post-overlay')}[data-id="${ids[2]}"]`)
await pc.keyboard.press('Escape')
await pc.waitForSelector(tid('post-overlay'), { state: 'detached' })
expect(path(pc) === listAt, `Esc goes back to the list: ${path(pc)}`)
expect(Math.abs(await pc.evaluate(() => scrollY) - y0) < 4, 'the list is where it was')
step('a post opens over the list at its own address; ← → go along the list; Esc closes it where it was')

await pc.locator(`${tid('plaza-card')}[data-id="${ids[0]}"]`).click()
await pc.waitForSelector(`${tid('post-overlay')}[data-id="${ids[0]}"]`)
await pc.goBack()
await pc.waitForSelector(tid('post-overlay'), { state: 'detached' })
expect(path(pc) === listAt, 'back closes it')
await pc.locator(`${tid('plaza-card')}[data-id="${ids[0]}"]`).click()
await pc.waitForSelector(`${tid('post-overlay')}[data-id="${ids[0]}"]`)
await pc.click(tid('overlay-close'))
await pc.waitForSelector(tid('post-overlay'), { state: 'detached' })
step('the browser\'s back and ✕ close it too')

await pc.goto(BASE + `/p/${ids[0]}`)
await pc.waitForSelector(`${tid('post-panes')}[data-id="${ids[0]}"]`)
expect(await pc.locator(tid('post-overlay')).count() === 0, 'opened afresh it is a page')
expect(await pc.locator(tid('plaza-rail')).count() === 1, 'beside the plaza\'s column')
expect(await pc.locator(`${tid('nav-plaza')}.on`).count() === 1, '"广场" is lit, not "个人中心"')
await shot(pc, 'pzpc-03-post-page')
const handle = (await api(pc, 'GET', `/posts/${ids[0]}`)).author.handle
await pc.goto(BASE + `/u/${handle}`)
await pc.waitForSelector(`${tid('person-grid')} ${tid('plaza-card')}`)
expect(await pc.locator(tid('person-back')).count() === 1, '"返回广场" over the card')
await shot(pc, 'pzpc-04-person')
step('the post\'s own address is a page in the plaza; a person\'s page has its card on the left')

// ---- third batch: writing and the news in the plaza's frame ----
await pc.goto(BASE + '/plaza/write')
await pc.waitForSelector(tid('compose-publish'))
expect(await pc.locator(tid('plaza-rail')).count() === 1, 'writing has the plaza\'s left column')
expect(await pc.locator(`${tid('nav-plaza')}.on`).count() === 1, 'writing lights "广场", not "个人中心"')
const form = await pc.locator('.pzp-body.narrow').boundingBox()
expect(form && form.width <= 641, `the form is 640 wide (${form?.width})`)
await shot(pc, 'pzpc-05-write')
await pc.goto(BASE + '/news')
await pc.waitForSelector(tid('news-home'))
await pc.waitForSelector('.nw-side')
expect(await pc.locator(tid('plaza-rail')).count() === 1, 'the news has the left column')
await shot(pc, 'pzpc-06-news')
const story = pc.locator(`${tid('news-item')} a`).first()
if (await story.count()) {
  await story.click()
  await pc.waitForSelector(tid('news-article'))
  await pc.waitForSelector(tid('news-side'))
  const text = await pc.locator(tid('news-article')).boundingBox()
  expect(text && text.width <= 641, `the story is 640 wide (${text?.width})`)
  const cover = pc.locator('.nwa .cover img')
  if (await cover.count()) {
    const [fig, img] = [await pc.locator('.nwa .cover').boundingBox(), await cover.boundingBox()]
    expect(fig.height >= img.height - 1, `the cover is not squeezed under the text (${fig.height} < ${img.height})`)
  }
  await shot(pc, 'pzpc-07-article')
}
step('writing and the news are in the plaza\'s frame; a story is 640 wide with a column beside it')

// ---- a phone: still a page, and back finds the list where it was ----
const ph = await open({ width: 390, height: 844 })
await ph.goto(BASE + '/plaza')
await toMakati(ph)
expect(await ph.locator(tid('plaza-rail')).count() === 0, 'no left column on a phone')
const card = ph.locator(`${tid('plaza-card')}[data-id="${ids[0]}"]`)
await card.scrollIntoViewIfNeeded()
await ph.waitForTimeout(200)
const py = await ph.evaluate(() => scrollY)
await card.click()
await ph.waitForURL(`**/p/${ids[0]}?**`)
await ph.waitForSelector(tid('post'))
expect(await ph.locator(tid('post-overlay')).count() === 0, 'a page, not a window')
await ph.goBack()
await ph.waitForSelector(`${tid('plaza-card')}[data-id="${ids[0]}"]`)
await ph.waitForTimeout(300)
expect(Math.abs(await ph.evaluate(() => scrollY) - py) < 4, `back finds the list where it was (${py})`)
step('a phone opens the post as a page, and back finds the list where it was')

// clean up: the posts go; the rules, the country and the city as they were
for (const id of ids) await api(pc, 'DELETE', `/customer/posts/${id}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plazapc: all good')
})().catch(e => { console.error(e); process.exit(1) })
