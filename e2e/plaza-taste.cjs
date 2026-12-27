// 广场推荐 第三批上 (docs/PLAZA_RECO_DESIGN.md §8, §10.2–§10.5, §10.8): "推荐"
// goes by what each reader likes, and the reader has it in their own hands.
// Writers of Makati write of hot pot and of cooking. 阿杰, new here, is not
// asked anything (no line over the list, no sheet: the reader is not to
// notice how the list is made, brian 2026-12-27); in 推荐设置 he adds
// 火锅烧烤 and 周末去哪 himself, and the hot pots now lead, there for what he
// added (the cards do not say why; what the server found is read off their
// data-reason), the cooking for nothing of his. A card's "…" opens the menu:
// 为什么推荐这条 says why in plain words; "这条" folds the card to one line
// with 撤销, which brings it back; "不看这位作者" takes the writer's other
// card along; "少看「火锅烧烤」这类内容" holds for thirty days. 推荐设置 (from
// the icon beside the tab, and under 隐私设置) lists all of it: the kinds he
// likes, the kind he asked to see less of and the writer, each to restore;
// he adds a kind, takes one out, asks for more of his city, clears it all
// and switches it off, and then "为什么推荐" says so. 小林 adds nothing,
// opens a post of cooking and likes it: the cooking is there for
// 家常做法 to her. One not signed in is not asked either, gets the menu, and
// is sent to sign in by "不感兴趣". On a computer the menu opens by the
// card, and 关注 has "你的兴趣" beside the list.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-taste.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0,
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

// ---- the writers: three of hot pot, three of cooking (two of them by one writer) ----
// A post's kinds are told from its words and its topic: three words of a
// kind make it the post's first. The hot pots are "新店" (本地新鲜事 as
// well), the cooking "晒单" (探店 as well).
const write = (p, body, topic) => api(p, 'POST', '/customer/posts', { body: `${body} 味${stamp}`, photos: [], topic, order_no: '', items: [], plaza_id: makati.id, anyway: true })
const made = []
const writers = {}
for (const [who, body, kind] of [
  ['老陈', 'Poblacion 新开的重庆火锅，毛肚七上八下，涮肉也新鲜', 'hotpot'], ['慧姐', '红烧肉不放一滴水的做法，家常菜谱，新手也不会翻车', 'cooking'],
  ['阿May', '周六烤肉自助 599，还有烧烤和串串', 'hotpot'], ['吴先生', '电饭煲煲汤的家常做法，食谱在这里', 'cooking'],
  ['Ken', '麻辣烫、串串、火锅都有，锅底很香', 'hotpot'], ['慧姐', '家常下厨：十分钟的番茄炒蛋食谱和做法', 'cooking'],
]) {
  writers[who] ??= await customer(phoneSize, `${who}${stamp}`)
  const post = await write(writers[who], body, kind === 'hotpot' ? 'new' : 'show')
  expect(post.status === 'published', `${who}'s post is out: ${post.status}`)
  made.push({ by: writers[who], who, kind, id: post.id })
}
const of = (kind) => made.filter(m => m.kind === kind).map(m => m.id)
const hotpots = of('hotpot'), cookings = of('cooking')
// their kinds are told from their words by the task of every minute: now, not within the minute
for (let i = 0; i < 30 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++);
step(`six posts in Makati (#${makati.id}): hot pot ${hotpots.join(', ')}, cooking ${cookings.join(', ')}`)

// reads "推荐" until the cards asked for are on the page (other scripts' posts are in the city too)
const card = (page, id) => page.locator(`${tid('plaza-card')}[data-id="${id}"]`)
async function rec(page, ids) {
  await page.goto(BASE + PLAZA)
  await page.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
  await page.waitForSelector(tid('plaza-card'))
  for (let i = 0; i < 12; i++) {
    let all = true
    for (const id of ids) all = all && (await card(page, id).count()) > 0
    if (all) return
    const more = page.locator(tid('plaza-more'))
    if (!(await more.count())) break
    await more.click().catch(() => null)
    await page.waitForTimeout(500)
  }
  for (const id of ids) expect((await card(page, id).count()) > 0, `post ${id} is in 推荐`)
}
// why the server put a card there: the card does not say (the reader is not to
// notice how the list is made: brian 2026-12-27), it is on its data-reason
const reasonOf = async (page, id) => { const r = await card(page, id).getAttribute('data-reason'); return r ? `${r}:${await card(page, id).getAttribute('data-reason-tag') ?? ''}` : '' }
const known = (page) => page.locator(`${tid('plaza-card')}[data-reason]`).count()
const noWords = async (page) => await page.locator(tid('card-reason')).count() === 0 && !/你常看|换换口味|你点过这家店/.test((await page.locator(tid('plaza-card')).allInnerTexts()).join(' '))
async function menuOf(page, id) {
  await card(page, id).scrollIntoViewIfNeeded()
  await page.locator(`.pcw:has(${tid('plaza-card')}[data-id="${id}"]) ${tid('card-more')}`).click()
  await page.waitForSelector(`${tid('reco-menu')}[data-id="${id}"]`)
}

// ---- 阿杰: asked nothing; what he likes he adds himself in 推荐设置 ----
const jie = await customer(phoneSize, `阿杰${stamp}`)
await rec(jie, [...hotpots, ...cookings])
expect(await jie.locator(tid('reco-ask')).count() === 0 && await jie.locator(tid('reco-pick-sheet')).count() === 0, 'a new reader is not asked to pick: no line over the list, no sheet')
expect(!/选几个你感兴趣的/.test(await jie.locator(tid('plaza')).innerText()), 'nothing on the page offers to pick')
expect(await known(jie) === 0, 'nothing is known of him: no card is there for what he likes')
await shot(jie, 'taste-01-new')
await jie.click(tid('plaza-reco-settings'))
await jie.waitForURL(u => u.pathname === '/me/reco')
await jie.waitForSelector(tid('reco-mine'))
await jie.click(tid('reco-add'))
await jie.waitForSelector(tid('reco-add-sheet'))
const offered = await jie.locator(`${tid('reco-add-sheet')} .chips button`).allInnerTexts()
expect(offered.includes('火锅烧烤') && offered.includes('家常做法') && offered.includes('周末去哪'), `the kinds to add: ${offered.join(' ')}`)
expect(await jie.isDisabled(tid('reco-add-ok')), '"加上" waits for a pick')
await jie.click(`${tid('reco-add-sheet')} .chips button:has-text("火锅烧烤")`)
await jie.click(`${tid('reco-add-sheet')} .chips button:has-text("周末去哪")`)
expect((await jie.locator(tid('reco-add-ok')).innerText()) === '加上（2）', `two picked: ${await jie.locator(tid('reco-add-ok')).innerText()}`)
await shot(jie, 'taste-02-add')
await jie.click(tid('reco-add-ok'))
await jie.waitForSelector(tid('reco-add-sheet'), { state: 'detached' })
await jie.waitForSelector(`${tid('reco-tag')}:has-text("火锅烧烤")`)
await jie.waitForSelector(`${tid('reco-tag')}:has-text("周末去哪")`)
await rec(jie, [...hotpots, ...cookings])
expect(await jie.locator(tid('reco-ask')).count() === 0, 'and not asked after it either')
for (const id of hotpots) expect((await reasonOf(jie, id)) === 'tag:火锅烧烤', `hot pot ${id} is there for 火锅烧烤: ${await reasonOf(jie, id)}`)
for (const id of cookings) expect((await reasonOf(jie, id)) === '', `cooking ${id} is there for nothing of his: ${await reasonOf(jie, id)}`)
expect(await noWords(jie), 'no card says why it is there')
// what he likes comes first: the hot pots are before the cooking, but for a new post's place
const order = await jie.locator(tid('plaza-card')).evaluateAll(els => els.map(e => Number(e.dataset.id)))
const feed = await api(jie, 'GET', `/plaza/${makati.id}/feed?tab=rec&topic=&q=&offset=0&lang=zh`)
const first = feed.posts.map(p => p.id)
const lead = first.filter(id => hotpots.includes(id) || cookings.includes(id))
expect(hotpots.includes(lead[0]), `his first of the six is a hot pot: ${lead.join(', ')} (hot pots ${hotpots.join(', ')})`)
await card(jie, hotpots[0]).scrollIntoViewIfNeeded()
await shot(jie, 'taste-03-reasons')
step(`阿杰 is asked nothing; he adds 火锅烧烤 and 周末去哪 in 推荐设置: the hot pots are there for it and lead (${order.length} cards read); no card says why`)

// ---- the menu of a card, and 为什么推荐这条 ----
await menuOf(jie, hotpots[0])
await jie.waitForSelector(tid('reco-no-tag'))
const items = await jie.locator(`${tid('reco-menu')} button`).allInnerTexts()
expect(items.map(s => s.replace(/\s*›$/, '').trim()).join('|') === '这条|不看这位作者|少看「火锅烧烤」这类内容|为什么推荐这条|举报|拉黑 TA', `the menu: ${items.join('|')}`)
const menuBox = await jie.locator(tid('reco-menu')).boundingBox()
expect(menuBox && menuBox.x >= 0 && menuBox.x + menuBox.width <= 390 && menuBox.y >= 0 && menuBox.y + menuBox.height <= 844, `the menu is on the screen: ${JSON.stringify(menuBox)}`)
await shot(jie, 'taste-04-menu')
await jie.click(tid('reco-why'))
await jie.waitForSelector(tid('reco-why-sheet'))
const whys = await jie.locator(`${tid('reco-why-sheet')} .whys li`).evaluateAll(els => els.map(e => e.dataset.k))
expect(whys[0] === 'tag' && whys.includes('near'), `why: ${whys.join(', ')}`)
const whyText = await jie.locator(tid('reco-why-sheet')).innerText()
expect(whyText.includes('你常看「火锅烧烤」') && whyText.includes('这是你选的或者常互动的类别') && whyText.includes('本城的内容优先'), `in plain words: ${whyText}`)
expect(await jie.locator(tid('reco-why-less')).count() === 1 && await jie.locator(tid('reco-why-settings')).count() === 1, 'the two buttons under it')
await shot(jie, 'taste-05-why')
await jie.mouse.click(195, 60)
await jie.waitForSelector(tid('reco-why-sheet'), { state: 'detached' })
step(`the menu has ${items.length} lines; 为什么推荐这条 says: ${whys.join(', ')}`)

// ---- 不感兴趣 · 这条, and 撤销 ----
await menuOf(jie, hotpots[0])
await jie.click(tid('reco-no-post'))
const folded = jie.locator(`${tid('plaza-card-said')}[data-id="${hotpots[0]}"]`)
await folded.waitFor()
expect((await folded.innerText()).replace(/\s+/g, ' ') === '好的，这条不再推荐 撤销', `the card folds: ${await folded.innerText()}`)
expect(await card(jie, hotpots[0]).count() === 0, 'the card itself is gone')
await folded.scrollIntoViewIfNeeded()
await shot(jie, 'taste-06-said')
let again = await api(jie, 'GET', `/plaza/${makati.id}/feed?tab=rec&topic=&q=&offset=0&lang=zh`)
expect(!again.posts.some(p => p.id === hotpots[0]), 'a new reading of 推荐 is without it')
await folded.locator(tid('card-undo')).click()
await card(jie, hotpots[0]).waitFor()
await jie.waitForSelector(`${tid('feed-note')}:has-text("已撤销")`)
again = await api(jie, 'GET', `/plaza/${makati.id}/feed?tab=rec&topic=&q=&offset=0&lang=zh`)
expect(again.posts.some(p => p.id === hotpots[0]), 'taken back: it is recommended again')
step('"这条" folds the card to one line; 撤销 brings it back')

// ---- 不看这位作者: 慧姐's two posts go; 少看这类: for thirty days ----
const [hui1, , hui2] = cookings
await menuOf(jie, hui1)
await jie.click(tid('reco-no-author'))
await jie.waitForSelector(`${tid('plaza-card-said')}[data-id="${hui1}"][data-said="author"]`)
expect((await jie.locator(`${tid('plaza-card-said')}[data-id="${hui1}"]`).innerText()).includes('好的，不再推荐这位作者的动态'), 'the card says so')
expect(await card(jie, hui2).count() === 0, 'her other card is gone from the list as well')
await menuOf(jie, hotpots[1])
await jie.waitForSelector(tid('reco-no-tag'))
await jie.click(tid('reco-no-tag'))
await jie.waitForSelector(`${tid('plaza-card-said')}[data-id="${hotpots[1]}"][data-said="tag"]`)
expect((await jie.locator(`${tid('plaza-card-said')}[data-id="${hotpots[1]}"]`).innerText()).includes('好的，会少推荐「火锅烧烤」这类内容'), 'the card says so')
again = await api(jie, 'GET', `/plaza/${makati.id}/feed?tab=rec&topic=&q=&offset=0&lang=zh`)
expect(!again.posts.some(p => p.id === hui1 || p.id === hui2 || p.id === hotpots[1]), `neither her posts nor the one he said it on: ${again.posts.map(p => p.id).join(', ')}`)
expect(!again.posts.some(p => p.reason === 'tag' && p.reason_tag === '火锅烧烤'), 'no card is there for 火锅烧烤 any more')
step('"不看这位作者" takes both of her posts out; "少看「火锅烧烤」这类内容" holds')

// ---- 推荐设置: from the icon beside the tab, and under 隐私设置 ----
await jie.goto(BASE + '/me/privacy')
await jie.waitForSelector(tid('privacy-reco'))
expect((await jie.locator(tid('privacy-reco')).innerText()).includes('推荐设置'), '隐私设置 has the line')
await jie.goto(BASE + PLAZA)
await jie.waitForSelector(tid('plaza-card'))
await jie.click(tid('plaza-reco-settings'))
await jie.waitForURL(u => u.pathname === '/me/reco')
await jie.waitForSelector(tid('reco-mine'))
expect((await jie.locator(tid('reco-how')).innerText()).startsWith('推荐是怎么来的'), 'the page says how it works')
let tags = await jie.locator(`${tid('reco-tag')} .tn b`).allInnerTexts()
expect(tags.join('|') === '周末去哪', `his interests: ${tags.join('|')}`)
expect((await jie.locator(tid('reco-muted')).innerText()).replace(/\s+/g, ' ').includes('火锅烧烤 · 还有 30 天 恢复'), `less of: ${await jie.locator(tid('reco-muted')).innerText()}`)
expect((await jie.locator(tid('reco-quiet')).innerText()).includes(`慧姐${stamp}`), `not shown: ${await jie.locator(tid('reco-quiet')).innerText()}`)
await shot(jie, 'taste-07-settings')
// both restored
await jie.click(tid('reco-unmute'))
await jie.waitForSelector(tid('reco-muted'), { state: 'detached' })
await jie.click(tid('reco-unquiet'))
await jie.waitForSelector(tid('reco-quiet'), { state: 'detached' })
tags = await jie.locator(`${tid('reco-tag')} .tn b`).allInnerTexts()
expect(tags.slice().sort().join('|') === ['周末去哪', '火锅烧烤'].sort().join('|'), `火锅烧烤 is back: ${tags.join('|')}`)
// one more added, one taken out
await jie.click(tid('reco-add'))
await jie.waitForSelector(tid('reco-add-sheet'))
await jie.click(`${tid('reco-add-sheet')} .chips button:has-text("宠物")`)
await jie.click(tid('reco-add-ok'))
await jie.waitForSelector(tid('reco-add-sheet'), { state: 'detached' })
await jie.waitForSelector(`${tid('reco-tag')}:has-text("宠物")`)
await jie.locator(`${tid('reco-tag')}:has-text("周末去哪") ${tid('reco-tag-drop')}`).click()
await jie.waitForSelector(`${tid('reco-tag')}:has-text("周末去哪")`, { state: 'detached' })
// more of his city; his orders not used
await jie.click(`${tid('reco-mix')} [data-mix=local]`)
await jie.waitForSelector(`${tid('reco-mix')}[data-mix=local]`)
expect((await jie.locator(tid('reco-mix')).innerText()).includes('每 6 条里至少 5 条是本城的'), 'what "多看本地" means')
await jie.uncheck(tid('reco-orders'))
await jie.waitForSelector(tid('reco-saved'))
let mine = await api(jie, 'GET', '/customer/reco?lang=zh')
expect(mine.mix === 'local' && mine.orders === false && mine.asked === true && mine.tags.map(t => t.name).sort().join('|') === ['宠物', '火锅烧烤'].sort().join('|'), `kept: ${JSON.stringify({ mix: mine.mix, orders: mine.orders, tags: mine.tags.map(t => t.name) })}`)
await jie.locator(tid('reco-mix')).scrollIntoViewIfNeeded()
await shot(jie, 'taste-08-settings-changed')
step('推荐设置: the kind and the writer restored, 宠物 added, 周末去哪 taken out, 多看本地, orders not used')

// the hot pots say why again, 慧姐 is back
await rec(jie, [hotpots[0], hui1])
expect((await reasonOf(jie, hotpots[0])) === 'tag:火锅烧烤', 'restored: the card is there for 火锅烧烤 again')

// cleared, and switched off
await jie.goto(BASE + '/me/reco')
await jie.waitForSelector(tid('reco-clear'))
await jie.click(tid('reco-clear'))
await jie.waitForSelector(tid('reco-none'))
mine = await api(jie, 'GET', '/customer/reco?lang=zh')
expect(mine.tags.length === 0 && mine.mix === 'local', `cleared: the interests go, the settings stay: ${JSON.stringify(mine.tags)} ${mine.mix}`)
await jie.uncheck(tid('reco-on'))
await jie.waitForSelector(tid('reco-mine'), { state: 'detached' })
mine = await api(jie, 'GET', '/customer/reco?lang=zh')
expect(mine.on === false, 'switched off')
await rec(jie, [hotpots[0]])
expect(await known(jie) === 0 && await jie.locator(tid('reco-ask')).count() === 0, 'switched off: no card is there for what he likes, and he is not asked to pick')
await menuOf(jie, hotpots[0])
await jie.click(tid('reco-why'))
await jie.waitForSelector(tid('reco-why-off'))
expect((await jie.locator(tid('reco-why-off')).innerText()) === '你关掉了“按我的兴趣推荐”，现在人人看到的一样。', 'why says it is off')
step('cleared and switched off: 推荐 is the same for him as for everyone, and says so')

// ---- 小林: adds nothing; what she opens and likes counts at once ----
const lin = await customer(phoneSize, `小林${stamp}`)
await rec(lin, [cookings[1]])
expect(await lin.locator(tid('reco-ask')).count() === 0 && await known(lin) === 0, 'not asked to pick, and nothing is known of her')
const seen = lin.waitForResponse(r => r.url().includes('/posts/events') && (r.request().postData() ?? '').includes('"open"'), { timeout: 30000 })
await card(lin, cookings[1]).click()
await lin.waitForURL(u => u.pathname === `/p/${cookings[1]}`)
await lin.waitForSelector(tid('post-like'))
await lin.click(tid('post-like'))
await lin.waitForSelector(`${tid('post-like')}[aria-pressed=true]`)
await seen
const hers = await api(lin, 'GET', '/customer/reco?lang=zh')
expect(hers.tags.some(t => t.name === '家常做法' && t.new === true), `her interests after a like: ${JSON.stringify(hers.tags)}`)
await rec(lin, [cookings[0], hotpots[0]])
expect((await reasonOf(lin, cookings[0])) === 'tag:家常做法' && (await reasonOf(lin, hotpots[0])) === '' && await noWords(lin), `the cooking is there for 家常做法 to her, and does not say so: "${await reasonOf(lin, cookings[0])}" / "${await reasonOf(lin, hotpots[0])}"`)
await lin.goto(BASE + '/me/reco')
await lin.waitForSelector(tid('reco-tag-new'))
step('小林 liked a post of cooking: the others are there for 家常做法, and 推荐设置 marks it 新')

// ---- one not signed in ----
const guest = await open(phoneSize)
await rec(guest, [hotpots[0]])
expect(await guest.locator(tid('reco-ask')).count() === 0 && await known(guest) === 0, 'not signed in: not asked to pick, and nothing is known of them')
await menuOf(guest, hotpots[0])
expect(await guest.locator(tid('reco-no-tag')).count() === 0, 'no kind to see less of for one not signed in')
await guest.click(tid('reco-why'))
await guest.waitForSelector(tid('reco-why-sheet'))
await guest.mouse.click(195, 60)
await menuOf(guest, hotpots[0])
await guest.click(tid('reco-no-post'))
await guest.waitForURL(u => u.pathname === '/account/login')
step('not signed in: the menu and why are there; 不感兴趣 leads to the sign-in')

// ---- on a computer ----
const desk = await customer({ width: 1440, height: 900 }, `陈太太${stamp}`)
await api(desk, 'POST', '/customer/reco/tags', { ids: (await api(desk, 'GET', '/customer/reco?lang=zh')).all.filter(t => t.name === '家常做法' || t.name === '育儿上学').map(t => t.id) })
await rec(desk, [cookings[0]])
expect((await reasonOf(desk, cookings[0])) === 'tag:家常做法' && await noWords(desk), 'on a computer the card is there for 家常做法, and does not say so')
await menuOf(desk, cookings[0])
await desk.waitForSelector(tid('reco-no-tag'))
const deskMenu = await desk.locator(tid('reco-menu')).boundingBox()
const deskCard = await card(desk, cookings[0]).boundingBox()
expect(deskMenu && deskCard && deskMenu.x + deskMenu.width <= deskCard.x + deskCard.width + 2 && deskMenu.x >= 0 && deskMenu.y + deskMenu.height <= 900, `the menu opens by its card: ${JSON.stringify(deskMenu)} ${JSON.stringify(deskCard)}`)
await shot(desk, 'taste-09-pc-menu')
await desk.keyboard.press('Escape')
await desk.waitForSelector(tid('reco-menu'), { state: 'detached' })
await desk.goto(BASE + '/plaza/following')
await desk.waitForSelector(tid('reco-side'))
const side = await desk.locator(`${tid('reco-side')} .tg span`).allInnerTexts()
expect(side.slice().sort().join('|') === ['家常做法', '育儿上学'].sort().join('|'), `你的兴趣: ${side.join('|')}`)
await shot(desk, 'taste-10-pc-side')
await desk.click(tid('reco-side-edit'))
await desk.waitForURL(u => u.pathname === '/me/reco')
await desk.waitForSelector(tid('reco-mine'))
const pageW = await desk.evaluate(() => document.documentElement.scrollWidth)
expect(pageW <= 1440, `推荐设置 fits a computer's screen: ${pageW}`)
await shot(desk, 'taste-11-pc-settings')
step(`on a computer: the menu by the card, "你的兴趣" beside 关注 (${side.join('、')}), 推荐设置`)

// ---- everything back ----
for (const m of made) await api(m.by, 'DELETE', `/customer/posts/${m.id}`)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode ?? 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
expect(errors.length === 0, 'no errors on the pages:\n' + errors.join('\n'))
console.log('plaza-taste: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
