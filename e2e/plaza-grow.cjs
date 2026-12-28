// 广场推荐：兴趣分类自己长 (docs/PLAZA_RECO_DESIGN.md §25.11). Four people
// of Makati write seven posts about something no interest tag covers, six
// of them under "新鲜事". With no model reading posts the platform's page "兴趣标签" says
// so, makes nothing, and lists the word among the keywords busy in posts no
// tag fits; "做成分类" opens the form for a new tag with the word filled in.
// With a model reading (the tests' stand-in), "现在看一遍" adds the tag by
// itself: the card says how many posts by how many people it was made on,
// the table marks it "自动加的", the posts carry it beside 本地新鲜事, and
// a reader finds it among the kinds to add in 推荐设置, told nothing else.
// Saved by the platform it is the platform's ("已归你管").
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-grow.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers'
// writes are limited by address
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const sleep = (ms) => new Promise(r => setTimeout(r, ms))
const api = async (page, method, path, data) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await sleep(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}
const phoneSize = { width: 390, height: 844 }

// ---- the platform: customers write at once, the city is on ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
const quiet = { ...rulesBefore, ai_on: false, ai_tags_off: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0, sample_pct: 0, new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20) } }
const reading = { ...quiet, ai_on: true, ai_model: 'stub' }
const places = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = places.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = places.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const settle = async () => { for (let i = 0; i < 30 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++); }
const find = async (q) => (await api(admin, 'GET', `/admin/community/reco/keywords?state=&q=${encodeURIComponent(q)}`)).items

// ---- the word becomes a keyword: a post the model read names it ----
// (the stand-in takes the words after a # as the post's keywords, and makes
// a tag of a busy keyword that begins with "stubtag")
const word = `stubtag${stamp}`
const write = (p, body, topic) => api(p, 'POST', '/customer/posts', { body, photos: [], topic, order_no: '', items: [], plaza_id: makati.id, anyway: true })
await api(admin, 'PUT', '/admin/community/settings', reading)
const first = await customer(phoneSize, `阿匹${stamp}`)
const seed = await write(first, `最近迷上了一样新东西 #${word}`, 'show')
// the model reads it before it is out ("checking"): its keyword is there once it has
expect(seed.id > 0, `the first post: ${JSON.stringify(seed)}`)
for (let i = 0; i < 40 && (await find(word)).length < 1; i++) await sleep(500)
const kw = (await find(word))[0]
expect(kw && kw.posts === 1, `the keyword of the post the model read: ${JSON.stringify(kw)}`)
const code = `kw${kw.id}`

// ---- no model reads: six posts by four people that no tag's word is in ----
await api(admin, 'PUT', '/admin/community/settings', quiet)
const people = [first]
for (const name of ['小周', '老何', 'Mia']) people.push(await customer(phoneSize, `${name}${stamp}`))
const six = []
// (none of these says a word of a tag: 周末, 场地 or 装备 would give them one)
for (const [i, body] of [`大家都在玩 ${word}`, `${word} 真的会上头`, `第一次试 ${word}`, `${word} 有人一起吗`, `又玩了一次 ${word}`, `${word} 怎么入门`].entries()) {
  const post = await write(people[i % 4], `${body} 记${stamp}${i}`, 'new')
  expect(post.status === 'published', `post ${i + 1} is out: ${post.status}`)
  six.push(post.id)
}
await settle()
const localNews = (await api(admin, 'GET', '/admin/community/reco/tags')).tags.find(x => x.code === 'local_news')
for (const id of six) {
  const before = await api(admin, 'GET', `/admin/community/reco/posts/${id}`)
  expect(before.tags_by === 'rule' && before.tags.length === 1 && before.tags[0].id === localNews.id && before.words.includes(word),
    `post ${id}, which no tag's word is in, has what its topic says, and the keyword: ${JSON.stringify(before.tags)} ${JSON.stringify(before.words)}`)
}
step(`"${word}" is a keyword; six posts by four people say it, each with 本地新鲜事 alone`)

// ---- the platform's page, no model reading: nothing is made, the word is listed ----
await admin.goto(BASE + '/admin/community/heat')
await admin.waitForSelector(tid('community-heat'))
await admin.click(tid('cyh-tab-tags'))
await admin.waitForSelector(tid('rt-table'))
const card = admin.locator(tid('rt-grow'))
await card.waitFor()
expect(await card.getAttribute('data-model') === null && await admin.locator(tid('rt-grow-nomodel')).count() === 1, 'the card says no model is reading posts')
expect((await card.innerText()).includes('读者不会收到任何提示') && (await card.innerText()).includes('政治立场'), 'the card says how the tags grow and what is never made a tag')
await admin.click(tid('rt-grow-run'))
await admin.waitForSelector(tid('rt-grow-ran'))
expect(await card.getAttribute('data-note') === 'no_model' && await card.getAttribute('data-made') === '0', `looked with no model: ${await card.getAttribute('data-note')}`)
const hot = admin.locator(`${tid('rt-grow-hot')}[data-word="${word}"]`)
await hot.waitFor()
// the seven posts with the keyword, by four people: none of them fits a tag
// (the model gave the first none either)
expect(await hot.getAttribute('data-posts') === '7' && await hot.getAttribute('data-writers') === '4', `the busy keyword: ${await hot.getAttribute('data-posts')} posts by ${await hot.getAttribute('data-writers')}`)
expect(await admin.locator(`${tid('rt-row')}[data-code="${code}"]`).count() === 0, 'no tag was made')
await shot(admin, 'grow-01-no-model')
// "做成分类": the form for a new tag, with what is known of the word
await hot.locator(tid('rt-grow-make')).click()
await admin.waitForSelector(tid('rt-form'))
expect(await admin.inputValue(tid('rt-f-code')) === code && await admin.inputValue(tid('rt-f-name-zh')) === word && (await admin.inputValue(tid('rt-f-words'))).trim() === word,
  `the form is filled in: ${await admin.inputValue(tid('rt-f-code'))} ${await admin.inputValue(tid('rt-f-name-zh'))}`)
await shot(admin, 'grow-02-make-by-hand')
await admin.click(`${tid('rt-form')} .row.end .btn:not(.primary)`)
await admin.waitForSelector(tid('rt-form'), { state: 'detached' })
step('with no model reading posts nothing is made: the page lists the word among the busy keywords, and "做成分类" opens the form filled in')

// ---- a model reads posts: the tag is added by itself ----
await api(admin, 'PUT', '/admin/community/settings', reading)
await admin.reload()
await admin.click(tid('cyh-tab-tags'))
await admin.waitForSelector(tid('rt-table'))
await admin.waitForSelector(`${tid('rt-grow')}[data-model]`)
expect(await admin.locator(tid('rt-grow-nomodel')).count() === 0, 'a model is reading')
const liveBefore = (await api(admin, 'GET', '/admin/community/reco/tags')).tags.filter(x => !x.off).length
await admin.click(tid('rt-grow-run'))
await admin.waitForSelector(tid('rt-grow-ran'))
const made = admin.locator(`${tid('rt-grow-made')}[data-code="${code}"]`)
await made.waitFor()
// the seven posts no tag fitted, by four people
expect(await made.getAttribute('data-posts') === '7' && await made.getAttribute('data-writers') === '4', `made on ${await made.getAttribute('data-posts')} posts by ${await made.getAttribute('data-writers')}`)
const row = admin.locator(`${tid('rt-row')}[data-code="${code}"]`)
await row.waitFor()
expect(await row.getAttribute('data-made') === 'auto' && await row.getAttribute('data-off') === null && await row.getAttribute('data-posts') === '7', `the tag's row: ${await row.getAttribute('data-made')} ${await row.getAttribute('data-posts')}`)
expect((await row.locator(tid('rt-auto')).innerText()) === '自动加的' && (await row.locator(tid('rt-auto-of')).innerText()).includes('7 条动态、4 个人在发'), `the row says it grew by itself: ${await row.innerText()}`)
expect(await admin.locator(`${tid('rt-grow-hot')}[data-word="${word}"]`).count() === 0, 'a tag has the word now: it is no longer among the busy keywords')
const tagsNow = (await api(admin, 'GET', '/admin/community/reco/tags')).tags
expect(tagsNow.filter(x => !x.off).length === liveBefore + 1, 'one tag more in use')
const grown = tagsNow.find(x => x.code === code)
expect(grown.made_by === 'auto' && grown.group === 'fun' && grown.words.join() === word && grown.made_of.posts === 7 && grown.made_of.writers === 4, `the tag: ${JSON.stringify(grown)}`)
await row.scrollIntoViewIfNeeded()
await shot(admin, 'grow-03-made')
// its posts carry it beside what their topic says: 2 for 新鲜事, 1 for its word
const after = await api(admin, 'GET', `/admin/community/reco/posts/${six[0]}`)
const share = Object.fromEntries(after.tags.map(x => [x.id, Math.round(x.w * 1000) / 1000]))
expect(after.tags.length === 2 && share[localNews.id] === 0.667 && share[grown.id] === 0.333, `a post of the six: ${JSON.stringify(after.tags)}`)
// looked at again, nothing more is made
await admin.click(tid('rt-grow-run'))
await admin.waitForFunction(() => document.querySelector('[data-testid=rt-grow]')?.getAttribute('data-made') === '0')
expect(await admin.locator(`${tid('rt-row')}[data-made=auto][data-code="${code}"]`).count() === 1, 'once')
step(`with a model reading, "现在看一遍" adds the tag ${code} by itself: made on 7 posts by 4 people, marked 自动加的, on its posts beside 本地新鲜事 (0.667 / 0.333)`)

// ---- a reader: the kind is there to add, and nothing tells them it is new ----
const reader = await customer(phoneSize, `读者${stamp}`)
await reader.goto(BASE + '/me/reco')
await reader.waitForSelector(tid('reco-mine'))
await reader.click(tid('reco-add'))
await reader.waitForSelector(tid('reco-add-sheet'))
const chip = reader.locator(`${tid('reco-add-sheet')} .chips button:has-text("${word}")`)
expect(await chip.count() === 1, 'the kind that grew is among those to add')
const sheetText = await reader.locator(tid('reco-add-sheet')).innerText()
expect(!/新增|新分类|自动/.test(sheetText), `the sheet says nothing of how the kinds came about: ${sheetText.slice(0, 200)}`)
// every kind can be reached and the button stays on the screen, however many there are
await chip.scrollIntoViewIfNeeded()
await chip.click()
const ok = await reader.locator(tid('reco-add-ok')).boundingBox()
expect(ok && ok.y + ok.height <= 844 && ok.y >= 0, `"加上" is on the screen: ${JSON.stringify(ok)}`)
expect(await reader.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'nothing is wider than the screen')
await shot(reader, 'grow-04-reader-add')
await reader.click(tid('reco-add-ok'))
await reader.waitForSelector(tid('reco-add-sheet'), { state: 'detached' })
await reader.waitForSelector(`${tid('reco-tag')}:has-text("${word}")`)
step('a reader finds the kind among those to add in 推荐设置, and adds it; nothing says it is new')

// ---- saved by the platform, it is the platform's ----
await admin.reload()
await admin.click(tid('cyh-tab-tags'))
await admin.waitForSelector(tid('rt-table'))
await row.locator(tid('rt-edit')).click()
await admin.waitForSelector(tid('rt-form'))
await admin.fill(tid('rt-f-name-en'), `Grown ${stamp}`)
await admin.click(tid('rt-f-save'))
await admin.waitForSelector(tid('rt-saved'))
await admin.waitForSelector(`${tid('rt-row')}[data-code="${code}"][data-kept]`)
expect((await row.locator(tid('rt-auto')).innerText()) === '自动加的，已归你管' && await row.getAttribute('data-fans') === '1', `kept by the platform, one reader likes it: ${await row.innerText()}`)
await shot(admin, 'grow-05-kept')
step('saved by the platform, the tag is marked 自动加的，已归你管; one reader likes it')

// as it was: the tag off (other scripts count the kinds), the rules back
await api(admin, 'PUT', `/admin/community/reco/tags/${grown.id}`, { group: grown.group, life: grown.life, sort: grown.sort, names: grown.names, words: grown.words, off: true })
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
expect(errors.length === 0, 'no errors on the pages:\n' + errors.join('\n'))
console.log('plaza-grow: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
