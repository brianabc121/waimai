// The ground the plaza's recommendations stand on, in a real browser
// (docs/PLAZA_RECO_DESIGN.md §19, the first part of 第一批): what a post is
// about is worked out when it goes out, a reader keeps a post and reads it
// with care, and the platform looks after the interest tags and the keywords.
// With no model reading posts, a customer writes "周末去吃了重庆火锅" in
// Makati's plaza: by the rules that is 吃喝 · 火锅 (the word) and 探店 (a post
// under #晒一晒 with no store), so the platform's "兴趣标签" counts one more
// post under 火锅. A reader keeps it with the mark under the post, is told
// once where kept posts are, finds it under "我 → 收藏的动态", opens it there
// and stays ten seconds (the mark "read" goes out with the others), takes it
// off again; kept once more and deleted by its writer, it stays in the list
// as one that is no longer there until the reader takes it off.
// The platform adds a tag of its own with one word, a post with the word
// gets it ("现在补算"), and the tag is merged into another: off for good, its
// posts under the other. Then the model reads posts (the stand-in takes
// "#词" for keywords): the post's two keywords are on the "关键词" tab, one
// merged into the other, the other switched off and on again.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-reco.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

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
const sleep = (ms) => new Promise(r => setTimeout(r, ms))
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// a customer with a new number, signed in and in the community
async function customer(viewport) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/plaza')}`)
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL('**/plaza')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true })
  return p
}

// ---- the platform: customers write at once, no model reads, the city is on ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
const quiet = { ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0, new: { ...rulesBefore.new, posts: 20 } }
await api(admin, 'PUT', '/admin/community/settings', quiet)
const places = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = places.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = places.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min, phone_prefix: '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: 'on', names: makati.names ?? {} })
// whatever other scripts left is worked out first, 200 posts at a time
const settle = async () => { for (let i = 0; i < 30 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++); }
await settle()
const tagsOf = async () => Object.fromEntries((await api(admin, 'GET', '/admin/community/reco/tags')).tags.map(x => [x.code, x]))
const before = await tagsOf()
expect(Object.keys(before).length >= 31 && before.hotpot && before.eatout, 'the platform starts with its tags')

// "现在补算" is there while a post waits: the sweep works them out within the
// minute, so it may have been here first
async function runNow() {
  if (await admin.locator(tid('rt-run')).count() === 0) return
  await admin.click(tid('rt-run'))
  await admin.waitForSelector(tid('rt-ran'))
  // the counts under it are read again after the run: wait for those, not
  // for the tick alone (read at once they were now and then the old ones)
  await admin.waitForSelector(`${tid('rt-sum')}[data-waiting="0"]`)
}

// ---- a post: what it is about, by the rules ----
const writer = await customer({ width: 390, height: 844 })
const body = `周末去吃了重庆火锅，排了一个小时 藏${stamp}`
const post = await api(writer, 'POST', '/customer/posts', { body, topic: 'show', plaza_id: makati.id, anyway: true })
expect(post.status === 'published', `the post went out: ${post.status}`)
// The menu is clicked while the review queue, the page before, is still
// loading. A case is open, so on a wide screen the queue opens it when its list
// answers; held back here, the list answers after the click and before the page
// asked for has loaded. The queue rewrote its address then, which called off
// the click, and the page stayed where it was (this step timed out so in CI).
const held = await api(admin, 'POST', '/admin/community/cases', { link: `${BASE}/p/${post.id}`, note: '' })
const queueList = '**/api/v1/admin/community/queue?**', heatFile = /\/assets\/CommunityHeat-[^/]+\.js$/
const lateList = async r => { await sleep(300); await r.continue() }
const lateFile = async r => { await sleep(800); await r.continue() }
await admin.route(queueList, lateList)
await admin.route(heatFile, lateFile)
await admin.goto(BASE + '/admin/community')
await admin.click(tid('nav-community-heat'))
await admin.waitForSelector(tid('community-heat'))
expect(new URL(admin.url()).pathname === '/admin/community/heat' && !new URL(admin.url()).search, `the menu's 推荐和热度, clicked while the queue loads, is where the click lands: ${admin.url()}`)
await admin.unroute(queueList, lateList)
await admin.unroute(heatFile, lateFile)
await api(admin, 'POST', `/admin/community/cases/${held.id}/decide`, { decision: 'keep', rule: 0, note: '', mute_days: 0 })
expect((await admin.locator(tid('nav-community-heat')).innerText()).includes('推荐和热度'), 'the menu names the page 推荐和热度')
step('a click on the menu while the review queue loads lands on 推荐和热度')
await admin.click(tid('cyh-tab-tags'))
await admin.waitForSelector(tid('rt-table'))
expect(await admin.locator(tid('cyh-save')).count() === 0, 'the rules\' buttons are not over the tags')
await runNow()
const row = (code) => admin.locator(`${tid('rt-row')}[data-code="${code}"]`)
expect(Number(await row('hotpot').getAttribute('data-posts')) === before.hotpot.posts + 1, `火锅 has one more post: ${await row('hotpot').getAttribute('data-posts')} after ${before.hotpot.posts}`)
expect(Number(await row('eatout').getAttribute('data-posts')) === before.eatout.posts + 1, `探店 has one more post: ${await row('eatout').getAttribute('data-posts')} after ${before.eatout.posts}`)
expect(await admin.locator(tid('rt-row')).count() >= 31 && await admin.locator(tid('rt-sum')).getAttribute('data-waiting') === '0', 'every tag is listed and no post waits')
// the rules beside the model (§25.9): the card is on the page, every tag says
// how often the rules find it, and a long list of words shows its first ten
expect((await admin.locator(tid('rt-agree')).innerText()).includes('规则和 AI 对得上吗'), 'the card 规则和 AI 对得上吗')
expect(await admin.locator(tid('rt-rule')).count() === await admin.locator(tid('rt-row')).count(), 'every tag says how often the rules find it')
const eatWords = row('eatout').locator(tid('rt-words'))
expect(Number(await eatWords.getAttribute('data-n')) > 10 && /共 \d+ 个/.test(await eatWords.innerText()), `a long list of words shows its first ten: ${await eatWords.innerText()}`)
await shot(admin, 'reco-01-tags')
step(`a customer writes #${post.id} about hotpot; "推荐和热度 → 兴趣标签" works it out by the rules: 火锅 and 探店 have one more post each`)

// ---- a reader keeps it ----
const reader = await customer({ width: 390, height: 844 })
await reader.goto(BASE + `/plaza/ph/${makati.slug}`)
await reader.locator(`${tid('plaza-card')}[data-id="${post.id}"]`).click()
await reader.waitForURL(u => u.pathname === `/p/${post.id}`)
const mark = reader.locator(`${tid('post')}[data-id="${post.id}"] ${tid('post-save')}`)
await mark.waitFor()
expect(await mark.getAttribute('aria-pressed') === 'false' && (await mark.innerText()).includes('收藏'), `the mark under the post: ${await mark.innerText()}`)
await mark.click()
// told where kept posts are, the first time on this device
await reader.waitForSelector(tid('feed-note'))
expect((await reader.locator(tid('feed-note')).innerText()).includes('收藏的动态'), 'the reader is told where kept posts are')
await reader.waitForSelector(`${tid('post-save')}[aria-pressed=true]`)
expect((await mark.innerText()).trim() === '1' && await reader.locator(tid('detail-save')).first().getAttribute('aria-pressed') === 'true',
  `the number of those who kept it, and the bar below says so too: ${await mark.innerText()}`)
await shot(reader, 'reco-02-saved')
await writer.goto(BASE + `/p/${post.id}`)
await writer.waitForSelector(tid('post-like'))
expect(await writer.locator(tid('post-save')).count() === 0 && await writer.locator(tid('detail-save')).count() === 0, 'nobody keeps their own post')
// under "我的" on a phone
await reader.goto(BASE + '/me')
await reader.click(tid('me-saves'))
await reader.waitForURL('**/me/saves')
const kept = reader.locator(`${tid('save-row')}[data-id="${post.id}"]`)
await kept.waitFor()
expect((await kept.innerText()).includes('重庆火锅') && (await reader.locator(tid('saves-total')).innerText()).includes('1'), `what the reader kept: ${await kept.innerText()}`)
await shot(reader, 'reco-03-saves')
// opened from there and read with care: ten seconds on its page
const read = reader.waitForRequest(r => r.url().endsWith('/posts/events') && (r.postData() ?? '').includes('"read"'), { timeout: 30000 })
await kept.locator(tid('save-open')).click()
await reader.waitForURL(u => u.pathname === `/p/${post.id}`)
await reader.waitForSelector(tid('detail-save'))
expect(await reader.locator(tid('detail-save')).first().getAttribute('aria-pressed') === 'true', 'the post\'s own page says it is kept')
await read
step('a reader keeps the post with the mark under it, is told where kept posts are, finds it under "收藏的动态", opens it and reads it with care')
await reader.goto(BASE + '/me/saves')
await kept.waitFor()
await kept.locator(tid('save-remove')).click()
await reader.waitForSelector(tid('saves-none'))
// kept again, and its writer deletes the post: the row stays, as gone
await api(reader, 'POST', `/customer/posts/${post.id}/save`, {})
await api(writer, 'DELETE', `/customer/posts/${post.id}`)
await reader.reload()
await kept.waitFor()
expect(await kept.getAttribute('data-gone') === 'true' && (await kept.innerText()).includes('已经看不到了'), `a deleted post stays in the list as gone: ${await kept.innerText()}`)
await shot(reader, 'reco-04-gone')
// on a wide screen the plaza's own menu "我" has it too
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + `/plaza/ph/${makati.slug}`)
await pc.click(tid('plaza-me'))
expect((await pc.locator(tid('mine-saves')).innerText()).includes('收藏的动态'), 'the plaza\'s menu "我" has the kept posts')
await pc.close()
await kept.locator(tid('save-remove')).click()
await reader.waitForSelector(tid('saves-none'))
step('taken off the list; kept again and deleted by its writer, it stays as "已经看不到了" until the reader takes it off')

// ---- the platform's own tag ----
const code = `e2e_${stamp}`, word = `藏${stamp}`
await admin.click(tid('rt-add'))
await admin.waitForSelector(tid('rt-form'))
expect(await admin.isDisabled(tid('rt-f-save')), 'a tag needs a code and a Chinese name')
await admin.fill(tid('rt-f-code'), code)
await admin.selectOption(tid('rt-f-group'), 'fun')
await admin.fill(tid('rt-f-name-zh'), `测试标签${stamp}`)
await admin.fill(tid('rt-f-name-en'), `Test tag ${stamp}`)
await admin.fill(tid('rt-f-words'), `${word}\n`)
await shot(admin, 'reco-05-tag-form')
await admin.click(tid('rt-f-save'))
await row(code).waitFor()
expect(await row(code).getAttribute('data-posts') === '0' && (await row(code).innerText()).includes(word), `the new tag: ${await row(code).innerText()}`)
const second = await api(writer, 'POST', '/customer/posts', { body: `新开的那家店 ${word}`, topic: 'new', plaza_id: makati.id, anyway: true })
await admin.reload()
await admin.click(tid('cyh-tab-tags'))
await admin.waitForSelector(tid('rt-table'))
await runNow()
expect(await row(code).getAttribute('data-posts') === '1', `a post with its word has the tag: ${await row(code).getAttribute('data-posts')}`)
const funBefore = Number(await row('fun').getAttribute('data-posts'))
await row(code).locator(tid('rt-merge')).click()
await admin.waitForSelector(tid('rt-merge-box'))
expect(await admin.isDisabled(tid('rt-merge-go')), 'a tag to merge into is chosen first')
await admin.selectOption(tid('rt-merge-into'), String(before.fun.id))
await admin.click(tid('rt-merge-go'))
await admin.waitForSelector(`${tid('rt-row')}[data-code="${code}"][data-off]`)
expect((await row(code).innerText()).includes('已合并到') && await row(code).locator(tid('rt-edit')).count() === 0, `merged for good: ${await row(code).innerText()}`)
expect(Number(await row('fun').getAttribute('data-posts')) === funBefore + 1 && await row(code).getAttribute('data-posts') === '0', 'its post is under the other tag')
expect((await tagsOf()).fun.words.includes(word), 'its word went along')
await shot(admin, 'reco-06-merged')
step(`the platform adds the tag ${code} with one word; a post with the word gets it; merged into 娱乐, its post and its word go there`)

// ---- the model reads posts: keywords ----
await api(admin, 'PUT', '/admin/community/settings', { ...quiet, ai_on: true, ai_model: 'stub', sample_pct: 0 })
const kw1 = `红烧肉${stamp}`, kw2 = `东坡肉${stamp}`
const agreeBefore = (await api(admin, 'GET', '/admin/community/reco/tags')).agree
const third = await api(writer, 'POST', '/customer/posts', { body: `在家做了一锅 #${kw1} #${kw2}`, topic: 'show', plaza_id: makati.id, anyway: true })
const find = async (q, state = '') => (await api(admin, 'GET', `/admin/community/reco/keywords?state=${state}&q=${encodeURIComponent(q)}`)).items
for (let i = 0; i < 40 && (await find(String(stamp))).length < 2; i++) await sleep(500)
expect((await find(String(stamp))).length === 2, `the post's keywords: ${JSON.stringify(await find(String(stamp)))}`)
// what the rules would have said of it is kept beside what the model said: one more post to compare, with a tag in common
const agreeAfter = (await api(admin, 'GET', '/admin/community/reco/tags')).agree
expect(agreeAfter.posts >= agreeBefore.posts + 1 && agreeAfter.share >= agreeBefore.share + 1, `the rules beside the model: ${JSON.stringify(agreeAfter)} after ${JSON.stringify(agreeBefore)}`)
await admin.click(tid('rt-sub-kw'))
await admin.waitForSelector(tid('rk-table'))
await admin.fill(tid('rk-q'), String(stamp))
await admin.click(tid('rk-go'))
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 2)
const kw = (w) => admin.locator(`${tid('rk-row')}[data-word="${w}"]`)
expect(await kw(kw1).getAttribute('data-posts') === '1' && await kw(kw2).getAttribute('data-posts') === '1', 'each is on one post')
await shot(admin, 'reco-07-keywords')
// one means the same as the other
await kw(kw2).locator(tid('rk-merge')).click()
await admin.waitForSelector(tid('rk-merge-box'))
await admin.fill(tid('rk-merge-q'), kw1)
await admin.locator(`${tid('rk-merge-pick')}[data-word="${kw1}"]`).click()
await admin.click(tid('rk-merge-go'))
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 1)
expect(await kw(kw1).getAttribute('data-posts') === '1', 'the post has the one that stays once')
await admin.click(tid('rk-s-all'))
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 2)
expect((await kw(kw2).innerText()).includes('已合并到') && await kw(kw2).locator(tid('rk-turn')).count() === 0, `the merged one: ${await kw(kw2).innerText()}`)
// switched off it comes off the post; on again it waits for new posts
await admin.click(tid('rk-s-on'))
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 1)
await kw(kw1).locator(tid('rk-turn')).click()
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 0)
await admin.waitForSelector(tid('rk-none'))
await admin.click(tid('rk-s-off'))
await kw(kw1).waitFor()
expect(await kw(kw1).getAttribute('data-posts') === '0' && await kw(kw1).getAttribute('data-off') === 'true', 'off, and on no post')
// the merged one is listed with those that are off, and stays there
expect(await admin.locator(tid('rk-row')).count() === 2, 'off: the one switched off and the one merged')
await kw(kw1).locator(tid('rk-turn')).click()
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=rk-row]').length === 1)
expect((await find(String(stamp))).length === 1 && (await find(String(stamp)))[0].word === kw1.toLowerCase(), 'in use again')
await shot(admin, 'reco-08-keywords-off')
step('with the model reading, the post\'s two keywords are on the "关键词" tab; one is merged into the other, which is switched off (it comes off the post) and on again')

// ---- "分类按规则来": the model says how far and how good, the rules the rest ----
await admin.goto(BASE + '/admin/community/settings')
const tagsOff = admin.locator(tid('cys-ai-tags-off'))
await tagsOff.waitFor()
expect(!(await tagsOff.isChecked()), 'the model says what posts are about until the platform says otherwise')
await tagsOff.check()
await admin.click(tid('cys-save'))
await admin.waitForSelector(tid('cys-saved'))
expect((await api(admin, 'GET', '/admin/community/settings')).ai_tags_off === true, 'the switch is saved')
const kw3 = `卤肉饭${stamp}`
const fourth = await api(writer, 'POST', '/customer/posts', { body: `周末又做了一锅红烧肉 stubany #${kw3}`, topic: 'show', plaza_id: makati.id, anyway: true })
let look = null
for (let i = 0; i < 40; i++) {
  look = await api(admin, 'GET', `/admin/community/reco/posts/${fourth.id}`)
  if (look.travel_by === 'ai') break
  await sleep(500)
}
expect(look.tags_by === 'rule' && look.travel === 'any' && look.travel_by === 'ai' && look.score_by === 'ai',
  `the rules' tags, the model's reach and score: ${JSON.stringify({ tags_by: look.tags_by, travel: look.travel, travel_by: look.travel_by, score_by: look.score_by })}`)
expect(look.words.includes('红烧肉') && (await find(kw3)).length === 0, `its keywords are words of the table, the stand-in's own is not taken: ${JSON.stringify(look.words)}`)
step('"分类按规则来" is switched on in 社区设置: the next post has the rules\' tags and a keyword of the table, the model\'s reach and score')

// ---- a post's pictures go to the model on one sheet (FEED_PLAZA_DESIGN §22.5) ----
const onSheet = admin.locator(tid('cys-ai-pics-sheet')), place = admin.locator(tid('cys-ai-pic-cell'))
expect(await onSheet.isChecked() && (await place.inputValue()) === '400' && await place.isEnabled(),
  'pictures go on one sheet, in places of 400, until the platform says otherwise')
const rulesWhen = async (ok) => {
  let got = null
  for (let i = 0; i < 20; i++) {
    got = await api(admin, 'GET', '/admin/community/settings')
    if (ok(got)) break
    await sleep(250)
  }
  return got
}
await place.fill('300')
await admin.click(tid('cys-save'))
let sheetRules = await rulesWhen(r => r.ai_pic_cell === 300)
expect(sheetRules.ai_pic_cell === 300 && sheetRules.ai_pics_apart === false, `places of 300 are saved: ${sheetRules.ai_pic_cell}, ${sheetRules.ai_pics_apart}`)
await onSheet.uncheck()
expect(await place.isDisabled(), 'one by one: the size of a place is not asked')
await admin.click(tid('cys-save'))
sheetRules = await rulesWhen(r => r.ai_pics_apart === true)
expect(sheetRules.ai_pics_apart === true && sheetRules.ai_pic_cell === 300, `one by one is saved: ${sheetRules.ai_pics_apart}`)
await admin.reload()
await onSheet.waitFor()
expect(!(await onSheet.isChecked()) && (await place.inputValue()) === '300', 'and read again as saved')
step('社区设置: pictures go to the model on one sheet in places of 400; 300 is saved, and "one by one" is, which greys the number')

// clean up: the posts go; the rules, the country and the city as they were
for (const id of [second.id, third.id, fourth.id]) await api(writer, 'DELETE', `/customer/posts/${id}`)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, paused: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plaza-reco: all good')
})().catch(e => { console.error(e); process.exit(1) })
