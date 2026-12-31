// 广场推荐 第三批中 (docs/PLAZA_RECO_DESIGN.md RC79–RC81, §25.7): what is like a
// post the reader just liked, and what those who liked it liked as well.
// 陈太太 writes of a day at Tagaytay with the children; three others write
// of the lake there too. 小美 opens her post from a link and likes it: her
// "推荐" now has posts of the lake there for being like it, two of a batch
// at most, and "为什么推荐这条" names the post she liked first. The cards
// themselves say nothing of it (the reader is not to notice how the list
// is made: brian 2026-12-27); what the server found is read off the card's
// data-reason. She passes them over, and the next time none is there for
// that any more (RC80). Six readers like both that post and one about a
// cat; once the platform has counted which posts are alike, the cat's card
// is there for "喜欢「火山湖…」的人也在看", which why says in a sentence. 总览
// has the row "相似的内容" for what was met so.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-alike.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing several people would use one
// person's share up (the server takes the address a proxy on this machine names)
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
// customers' writes are limited by address (60 a minute), and the scripts
// run before this one may have used them up: such a refusal is waited out
const api = async (page, method, path, data, headers = {}) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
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

// ---- the platform: customers write at once ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
// the stand-in for the model reads a post's keywords from the words after a #
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: true, ai_model: 'stub', sample_pct: 0, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0,
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const cityOf = (await api(admin, 'GET', '/plaza/cities')).countries.flatMap(c => c.cities).find(c => c.id === makati.id)
expect(cityOf && cityOf.open && cityOf.slug, `Makati is open: ${JSON.stringify(cityOf)}`)
const PLAZA = `/plaza/ph/${cityOf.slug}`

// ---- the writers ----
const KW = `火山湖${stamp}`
const write = (p, body) => api(p, 'POST', '/customer/posts', { body, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, anyway: true })
const made = []
// with the model on a post is read before it goes out: some seconds
async function post(who, body) {
  const by = await customer(phoneSize, `${who}${stamp}`)
  const out = await write(by, body)
  made.push({ by, id: out.id })
  for (let i = 0; i < 60; i++) {
    // as anybody would see it (its writer sees it before)
    if ((await admin.request.fetch(`${BASE}/api/v1/posts/${out.id}`, { headers: { 'X-Requested-With': 'e2e' } })).ok()) return out.id
    await by.waitForTimeout(500)
  }
  throw new Error(`${who}'s post ${out.id} did not go out (${out.status})`)
}
const seed = await post('陈太太', `带娃去 Tagaytay 一日游，周末亲子好去处 #${KW}`)
const lake = []
for (const [who, body] of [['阿伟', `看湖的三家餐厅，景最好的是这一家 #${KW}`], ['小芳', `周末住一晚湖边民宿，早上起来就是湖景 #${KW}`], ['老李', `骑马上山看湖，孩子玩得很开心 #${KW}`]]) lake.push(await post(who, body))
const tagsNow = async () => { for (let i = 0; i < 30 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++); }
await tagsNow()
step(`陈太太's post #${seed} and three more of the lake (${lake.join(', ')}), all with the keyword ${KW}`)

const card = (page, id) => page.locator(`${tid('plaza-card')}[data-id="${id}"]`)
async function feed(page) {
  await page.goto(BASE + PLAZA)
  await page.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
  await page.waitForSelector(tid('plaza-card'))
}
// reads on until the card asked for is on the page
async function until(page, id) {
  for (let i = 0; i < 12 && !(await card(page, id).count()); i++) {
    const more = page.locator(tid('plaza-more'))
    if (!(await more.count())) break
    await more.click().catch(() => null)
    await page.waitForTimeout(500)
  }
  expect((await card(page, id).count()) > 0, `post ${id} is in 推荐`)
}
// the cards that are there for that, by their posts (the cards do not say so: what the server found is on data-reason)
const saying = (page, [reason, tag]) => page.locator(`${tid('plaza-card')}[data-reason="${reason}"][data-reason-tag="${tag}"]`).evaluateAll(els => els.map(e => Number(e.dataset.id)))
const noWords = async (page) => await page.locator(tid('card-reason')).count() === 0 && !/和你刚赞的相似|的人也在看|你常看|换换口味/.test((await page.locator(tid('plaza-card')).allInnerTexts()).join(' '))
async function menuOf(page, id) {
  await card(page, id).scrollIntoViewIfNeeded()
  await page.locator(`.pcw:has(${tid('plaza-card')}[data-id="${id}"]) ${tid('card-more')}`).click()
  await page.waitForSelector(`${tid('reco-menu')}[data-id="${id}"]`)
}
async function whyOf(page, id) {
  await menuOf(page, id)
  await page.click(tid('reco-why'))
  await page.waitForSelector(tid('reco-why-sheet'))
  const ks = await page.locator(`${tid('reco-why-sheet')} .whys li`).evaluateAll(els => els.map(e => e.dataset.k))
  return { ks, text: await page.locator(tid('reco-why-sheet')).innerText() }
}
const closeWhy = async (page) => { await page.mouse.click(195, 60); await page.waitForSelector(tid('reco-why-sheet'), { state: 'detached' }) }

// ---- 小美 opens the post from a link and likes it ----
const mei = await customer(phoneSize, `小美${stamp}`)
// what her pages tell the server they showed, and from which place of the list
const told = []
mei.on('request', r => { if (r.url().includes('/posts/events')) { try { told.push(...(JSON.parse(r.postData() ?? '{}').events ?? [])) } catch { /* not ours */ } } })
await mei.goto(`${BASE}/p/${seed}`)
await mei.waitForSelector(tid('post-like'))
// the heart is red before the server has it: leaving at once would cancel it
await Promise.all([mei.waitForResponse(r => r.url().includes(`/posts/${seed}/like`)), mei.click(tid('post-like'))])
await mei.waitForSelector(`${tid('post-like')}[aria-pressed=true]`)
await feed(mei)
if (await mei.locator(tid('reco-ask')).count()) { await mei.click(tid('reco-ask-no')); await mei.waitForSelector(tid('reco-ask'), { state: 'detached' }) }
const LIKE = ['like', 'like']
await mei.waitForSelector(`${tid('plaza-card')}[data-reason="like"][data-reason-tag="like"]`)
const chased = await saying(mei, LIKE)
expect(await noWords(mei), 'no card says why it is there')
const batches = Math.ceil(await mei.locator(tid('plaza-card')).count() / 10)
expect(chased.length >= 1 && chased.length <= 2 * batches && chased.some(id => lake.includes(id)),
  `after the like, two of a batch at most are there for being like it, posts of the lake among them: ${chased} of ${lake} in ${batches} batch(es)`)
const first = chased.find(id => lake.includes(id))
await card(mei, first).scrollIntoViewIfNeeded()
await shot(mei, 'alike-01-chase')
const why = await whyOf(mei, first)
expect(why.ks[0] === 'like' && why.text.includes('和你刚赞的那条相似') && why.text.includes('“带娃去 Tagaytay 一日游…”'), `why names the post she liked, first: ${why.ks} ${why.text}`)
await shot(mei, 'alike-02-why')
await closeWhy(mei)
step(`小美 likes #${seed}: ${chased.length} card(s) of her 推荐 are there for being like it (${chased}), and say nothing of it; 为什么推荐这条 starts with the post she liked`)

// ---- she passes them over: no more of them (RC80) ----
for (const id of chased) { await card(mei, id).scrollIntoViewIfNeeded(); await mei.waitForTimeout(1300) }
for (let i = 0; i < 40 && !chased.every(id => told.some(e => e.id === id && e.k === 'view' && e.via === 'rec:like')); i++) await mei.waitForTimeout(500)
expect(chased.every(id => told.some(e => e.id === id && e.k === 'view' && e.via === 'rec:like')), `the page tells them as met for being like a post: ${JSON.stringify(told.filter(e => chased.includes(e.id)))}`)
if (chased.length < 2) {
  // one alone was shown: the next reading brings the second, passed over too
  await feed(mei)
  await mei.waitForSelector(`${tid('plaza-card')}[data-reason="like"][data-reason-tag="like"]`)
  const more = await saying(mei, LIKE)
  for (const id of more) { await card(mei, id).scrollIntoViewIfNeeded(); await mei.waitForTimeout(1300) }
  for (let i = 0; i < 40 && !more.every(id => told.some(e => e.id === id && e.k === 'view' && e.via === 'rec:like')); i++) await mei.waitForTimeout(500)
}
await mei.waitForTimeout(800)
await feed(mei)
await mei.waitForTimeout(800)
expect((await saying(mei, LIKE)).length === 0, `two passed over: none is there for being like it any more: ${await saying(mei, LIKE)}`)
step('she opens none of them: the next time no card is there for being like it')

// ---- 喜欢这条的人还喜欢: six readers like both her post and one about a cat ----
// its words carry the run's number: the same words a second time on one database are held as a repeat
const cat = await post('猫奴', `猫咪绝育后的护理心得，头三天最要紧 喵${stamp}`)
await tagsNow()
for (let i = 1; i <= 6; i++) {
  const fan = await customer(phoneSize, `读者${i}号${stamp}`)
  await api(fan, 'POST', `/posts/${seed}/like`, { on: true })
  await api(fan, 'POST', `/posts/${cat}/like`, { on: true })
  await fan.context().close()
}
// which posts are alike is counted once an hour: now
const counted = await api(admin, 'POST', '/admin/community/reco/similar/run', {})
expect(counted.counted >= 2, `the two posts were counted for: ${JSON.stringify(counted)}`)
await feed(mei)
await until(mei, cat)
const ALIKE = `喜欢「${KW}」的人也在看`
const found = [await card(mei, cat).getAttribute('data-reason'), await card(mei, cat).getAttribute('data-reason-tag')]
expect(found[0] === 'alike' && found[1] === KW && await noWords(mei), `the cat's card is there for what those who like ${KW} read, and does not say so: ${found}`)
await card(mei, cat).scrollIntoViewIfNeeded()
await shot(mei, 'alike-03-people')
const why2 = await whyOf(mei, cat)
expect(why2.ks.includes('alike') && why2.text.includes(ALIKE) && why2.text.includes('喜欢你最近看的动态的人，也喜欢这一条'), `why says so in a sentence: ${why2.ks} ${why2.text}`)
await shot(mei, 'alike-04-why')
await closeWhy(mei)
// another reader, who did nothing with her post, is not told so
const lin = await customer(phoneSize, `小林${stamp}`)
await feed(lin)
await until(lin, cat)
expect(await lin.locator(`${tid('plaza-card')}[data-reason="alike"], ${tid('plaza-card')}[data-reason="like"]`).count() === 0, 'a reader who liked nothing has neither')
step(`six readers like #${seed} and #${cat}; counted, the cat's card is there for "${ALIKE}" to 小美 (why says so, the card does not) and not to another reader`)

// ---- 总览: what was met so has a row ----
await mei.waitForTimeout(1300)
await mei.goto(BASE + '/me')
await admin.goto(BASE + '/admin/community/heat')
await admin.waitForSelector(tid('rb'))
await admin.selectOption(tid('rb-country'), 'PH')
// what was worked out is kept an hour (plaza-board.cjs was here before): worked out again
const again = admin.waitForResponse(r => r.url().includes('/admin/community/reco/board') && r.url().includes('fresh=1') && r.ok())
await admin.click(tid('rb-fresh'))
await again
// the answer is on the page when "重新计算" can be pressed again (plaza-board.cjs)
await admin.waitForSelector(`${tid('rb-fresh')}:not([disabled])`)
const row = admin.locator(`${tid('rb-src')}[data-via=alike]`)
await row.waitFor()
const rowText = (await row.innerText()).replace(/\s+/g, ' ')
expect(rowText.includes('相似的内容') && Number(await row.getAttribute('data-views')) >= chased.length, `总览 has the row: ${rowText} (${await row.getAttribute('data-views')} met)`)
await row.scrollIntoViewIfNeeded()
await shot(admin, 'alike-05-board')
step(`总览 → 推荐里的内容从哪来: ${rowText}`)

// ---- everything back ----
for (const m of made) await api(m.by, 'DELETE', `/customer/posts/${m.id}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode ?? 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
expect(errors.length === 0, 'no errors on the pages:\n' + errors.join('\n'))
console.log('plaza-alike: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
