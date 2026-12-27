// The heat of posts in the plaza in a real browser (热度 2.0,
// docs/PLAZA_RECO_DESIGN.md §7, on the pages of docs/PLAZA_HEAT_DESIGN.md):
// the heat is the points of what people did times a quality factor, and hot
// posts are read further away: nearby, the whole country, everywhere. There
// is no switch over it (brian, 2026-12-26).
// A customer writes in Makati's plaza; two new customers like it, comment
// and pass it on, one of them with "复制链接" on the post's page. By hand: a
// new customer counts for half a person, so each brings
// 0.5 (like) + 1.5 (comment) + 1 (share) + 0.1 (open) = 3.1; two, 6.2 points.
// Fewer than 30 people met it, so the quality factor is 1: heat 6.
// The platform's "推荐和热度": no switch on the page; the table is 周边 ·
// 全国 · 各地, each starting where the night worked it out (30 · 80 · 200 on a
// new platform). The first tier set to a heat of 5 and 2 people on the page
// says "有没保存的改动"; "试算" lists the post among those that would reach a
// tier and, against the rules as saved, as one that would rise; the numbers
// are saved and noted; "现在重算" and "热门动态" lists the post at 6 in tier 1,
// its heat taken apart kind by kind, the points, the factor and what the
// next tier asks for. The writer reads the 6 in "社区记录" with what it is
// made of. The store's own post, liked by both, shows 热度 1 in its list.
// Then a second city 150 km north (Quezon City taken out of Makati, its
// middle moved), and the platform saves the first tier 200 km further and a
// comment worth 20: the post is 1 + 20 + 2 + 0.2 = 23.2, heat 23. Both
// who stand behind it are new customers, so it waits ("等放行"); the platform
// lets it through, and a reader in the other city sees it in "推荐" as any
// other card: no "热门" on it, and no line on its page saying why it is
// there (the reader is not to notice: brian 2026-12-27), nor where it is
// (150 km away). In the tab "热门" it says "热门 23". What that reader opened is counted for their city
// (and for the heat: a new reader from another city, 0.2 × 0.5 × 1.2 = 0.12,
// still 23). The writer reads the city in "社区记录" and gets a notice; their
// switch "让更远的地方看到我的动态" takes it back and gives it out again. The
// platform pushes the store's post by hand, to 周边 as offered or a distance
// of the table: no mark to the reader (who is not told the platform pushed
// it), the city's numbers in the store's list. "只在本城" with a reason takes the customer's post back, and the
// writer reads the reason with an appeal to make.
// The third part: a word that asks for likes is added in "词库"; a post with
// it, liked and commented on by three new customers, one of whom opened it
// ((0.5 + 10) × 3 + 0.1 = 31.6, heat 32), is marked "可疑：诱导互动" and
// waits, counted on the menu and in the overview, until the platform says
// "没问题". The other city switched off in "广场城市" reads nothing from afar.
// The Philippines given its own table (250 km where the platform's says
// 200) and kept from crossing borders on the rules page: the post stays at
// its 200 km and waits (those behind it are new customers); let through, it
// is read 250 km further. A reader who follows the writer from the post is
// counted for that post: a line "关注" in its heat (4 × 0.5 × 1.2 = 2.4 of
// the 36 it has by then).
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-heat.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['clipboard-read', 'clipboard-write'] })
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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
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

// ---- the platform: customers write at once, the city is on, the heat as a new platform's ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0, brand_posts_day: 100 })
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min, phone_prefix: '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: 'on', names: makati.names ?? {} })
const heatBefore = await api(admin, 'GET', '/admin/community/heat/rules')
await api(admin, 'PUT', '/admin/community/heat/rules', heatBefore.defaults)
expect(heatBefore.defaults.mode === undefined && heatBefore.defaults.tiers.length === 3, 'a new platform has three tiers and no switch over them')
expect(heatBefore.defaults.tiers.map(x => x.scope).join() === 'km,country,world' && heatBefore.defaults.tiers.every(x => x.auto) && heatBefore.defaults.tiers[2].gate === 'review',
  'the tiers are 周边 · 全国 · 各地, worked out every night, the last let through by the platform')
// a night of before leaves no number behind: the tiers start at their floors
await api(admin, 'POST', '/admin/community/heat/run', {})

// ---- a post in the plaza, and two new customers who like it, comment and pass it on ----
const writer = await customer({ width: 390, height: 844 })
const body = `巷口的烧鹅饭真的排了半小时 热${stamp}`
const post = await api(writer, 'POST', '/customer/posts', { body, topic: 'show', plaza_id: makati.id, anyway: true })
expect(post.status === 'published', `the post went out: ${post.status}`)
// and one of the same city by somebody else: what "更多推荐" under the first has to show
const neighbour = await customer({ width: 390, height: 844 })
const beside = await api(neighbour, 'POST', '/customer/posts', { body: `隔壁的豆花也值得排 邻${stamp}`, topic: 'show', plaza_id: makati.id, anyway: true })
expect(beside.status === 'published', `the other post of the city went out: ${beside.status}`)
const fan1 = await customer({ width: 390, height: 844 }), fan2 = await customer({ width: 390, height: 844 })
for (const [i, fan] of [fan1, fan2].entries()) {
  await api(fan, 'POST', `/posts/${post.id}/like`, { on: true })
  await api(fan, 'POST', `/posts/${post.id}/comments`, { body: `看着就好吃 ${stamp}${i}`, anyway: true })
}
// the writer's own like is nobody's
await api(writer, 'POST', `/posts/${post.id}/like`, { on: true })
// one passes it on with "复制链接" on the post's page: the mark goes out with the others
await fan1.goto(BASE + `/p/${post.id}`)
await fan1.locator(tid('post-more')).first().click()
const marks = fan1.waitForRequest(r => r.url().endsWith('/posts/events') && (r.postData() ?? '').includes('"share"'), { timeout: 15000 })
await fan1.locator(tid('post-share')).first().click()
await marks
expect((await fan1.evaluate(() => navigator.clipboard.readText())).endsWith(`/p/${post.id}`), 'the link is on the clipboard')
// (off the post's page before ten seconds are over: staying is reading with care, which counts too)
await fan1.goto(BASE + '/me')
// the other one through the same route, by hand
await api(fan1, 'POST', '/posts/events', { events: [{ id: post.id, k: 'open', src: 'detail' }] })
await api(fan2, 'POST', '/posts/events', { events: [{ id: post.id, k: 'open', src: 'plaza' }, { id: post.id, k: 'share', src: 'plaza' }] })
step(`a customer writes #${post.id}; two new customers like it, comment, open it and pass it on (one with "复制链接")`)

// ---- 规则: no switch, a tier changed, 试算 before saving ----
await admin.goto(BASE + '/admin/community')
await admin.click(tid('nav-community-heat'))
await admin.waitForSelector(tid('community-heat'))
// the page opens on 总览 (e2e/plaza-board.cjs); the rules are the next tab
await admin.click(tid('cyh-tab-rules'))
await admin.waitForSelector(tid('cyh-tiers'))
expect((await admin.locator(tid('cyh-always')).innerText()).includes('没有总开关') && await admin.locator('[data-testid^="cyh-mode-"]').count() === 0,
  'the page says there is no switch, and has none')
expect(await admin.inputValue(tid('cyh-pt-comment')) === '3' && await admin.inputValue(tid('cyh-pt-save')) === '2' && await admin.inputValue(tid('cyh-pt-follow')) === '4' &&
  await admin.inputValue(tid('cyh-pt-dislike')) === '-2' && await admin.inputValue(tid('cyh-half')) === '48' && await admin.inputValue(tid('cyh-window')) === '14',
  'the points of 热度 2.0 are on the page')
expect(await admin.inputValue(tid('cyh-q-min')) === '0.5' && await admin.inputValue(tid('cyh-q-max')) === '2' && await admin.inputValue(tid('cyh-q-views')) === '30' &&
  await admin.inputValue(tid('cyh-step-views')) === '50' && await admin.inputValue(tid('cyh-stop-days')) === '90' && await admin.inputValue(tid('cyh-rank-min')) === '200',
  'the quality factor and the steps are on the page')
expect(await admin.locator(`${tid('cyh-tier')}[data-scope=km]`).count() === 1 && await admin.locator(`${tid('cyh-tier')}[data-scope=country]`).count() === 1 &&
  await admin.locator(`${tid('cyh-tier')}[data-scope=world]`).count() === 1, 'the table is 周边 · 全国 · 各地')
expect(await admin.inputValue(tid('cyh-tier-start-0')) === 'auto' && await admin.inputValue(tid('cyh-tier-pct-0')) === '15' && await admin.inputValue(tid('cyh-tier-floor-0')) === '30' &&
  await admin.inputValue(tid('cyh-tier-people-0')) === '10' && await admin.inputValue(tid('cyh-tier-km-0')) === '300', 'the first tier: 300 km, the top 15%, never below 30, 10 people')
// where the tiers start today: too few posts on a new platform, so the floors
const todayAll = admin.locator(`${tid('cyh-today-row')}[data-cc=""]`)
await todayAll.waitFor()
expect((await todayAll.innerText()).includes('30 · 80 · 200'), `today's starts: ${await todayAll.innerText()}`)
expect(await admin.isDisabled(tid('cyh-save')), 'nothing to save yet')
// the first tier at a heat the platform writes, and two people
await admin.selectOption(tid('cyh-tier-start-0'), 'fixed')
await admin.fill(tid('cyh-tier-heat-0'), '5')
await admin.fill(tid('cyh-tier-people-0'), '2')
await admin.waitForSelector(tid('cyh-dirty'))
await shot(admin, 'heat-01-rules')
step('"推荐和热度 → 规则": no switch; the points, the quality factor and 周边 · 全国 · 各地 starting at 30 · 80 · 200 today; the first tier set to a heat of 5 and 2 people is not saved')

await admin.click(tid('cyh-try'))
await admin.waitForSelector(tid('cyh-try-out'))
const top = admin.locator(`${tid('cyh-top')}[data-id="${post.id}"]`)
await top.waitFor()
expect((await top.innerText()).includes('6'), `试算 says 6: ${await top.innerText()}`)
expect(Number(await admin.locator(tid('cyh-far')).getAttribute('data-n')) >= 1, 'a post would be read further away')
expect(await admin.locator(`${tid('cyh-band')}[data-tier="1"]`).count() === 1 && await admin.locator(tid('cyh-city')).count() >= 1, 'the bands and the cities are there')
expect((await admin.locator(tid('cyh-alts')).innerText()).includes('10'), 'the first tier at twice its heat is tried too')
// held against the rules as saved: this post would rise from no tier to the first
expect((await admin.locator(tid('cyh-try-cuts')).getAttribute('data-cuts')).startsWith('5,'), `the tiers would start at ${await admin.locator(tid('cyh-try-cuts')).getAttribute('data-cuts')}`)
expect(Number(await admin.locator(tid('cyh-try-vs')).getAttribute('data-up')) >= 1 && await admin.locator(tid('cyh-try-vs')).getAttribute('data-down') === '0', 'against the saved rules: some rise, none falls')
const moved = admin.locator(`${tid('cyh-move')}[data-id="${post.id}"]`)
await moved.waitFor()
expect(await moved.getAttribute('data-was') === '0' && await moved.getAttribute('data-tier') === '1', `the post would move: ${await moved.innerText()}`)
await shot(admin, 'heat-02-try')
// what the worker has is still by the saved rules: nothing in a tier
await api(admin, 'POST', '/admin/community/heat/run', {})
let hot = await api(admin, 'GET', '/admin/community/heat/posts')
let row = hot.posts.find(p => p.id === post.id)
expect(row && row.heat === 6 && row.tier === 0, `before saving: ${JSON.stringify(row)}`)
await admin.click(tid('cyh-save'))
await admin.waitForSelector(tid('cyh-saved'))
step('"试算" by the numbers not saved lists the post at 6 among those reaching a tier and, against the saved rules, as rising to the first; saved')

// ---- 热门动态: worked out now, taken apart ----
await admin.click(tid('cyh-tab-posts'))
await admin.waitForSelector(tid('cyh-posts'))
await admin.click(tid('cyh-run'))
await admin.waitForSelector(tid('cyh-ran'))
await admin.click(tid('cyh-f-tier'))
const line = admin.locator(`${tid('cyh-post')}[data-id="${post.id}"]`)
await line.waitFor()
expect(await line.getAttribute('data-heat') === '6', `the list says ${await line.getAttribute('data-heat')}`)
expect(await line.getAttribute('data-q') === '100' && await line.getAttribute('data-people') === '2', `two people behind it, too few readers for a quality factor: ${await line.innerText()}`)
expect((await line.innerText()).includes('第 1 档') && (await line.innerText()).includes('Makati'), `the row: ${await line.innerText()}`)
await line.locator(tid('cyh-post-open')).click()
await admin.waitForSelector(tid('cyh-detail'))
const heatOf = async (kind) => admin.locator(`${tid('cyh-line')}[data-kind=${kind}]`).getAttribute('data-heat')
// two new customers: 2 × 0.5 = 1 person for each kind
expect(await heatOf('like') === '1' && await heatOf('comment') === '3' && await heatOf('share') === '2' && await heatOf('open') === '0.2',
  `taken apart: ${await heatOf('like')} ${await heatOf('comment')} ${await heatOf('share')} ${await heatOf('open')}`)
expect(await admin.locator(tid('cyh-detail-base')).getAttribute('data-base') === '6.2' && await admin.locator(tid('cyh-detail-q')).getAttribute('data-q') === '100',
  `6.2 points × 1: ${await admin.locator(tid('cyh-detail-base')).innerText()} ${await admin.locator(tid('cyh-detail-q')).innerText()}`)
expect((await admin.locator(tid('cyh-detail-heat')).innerText()).includes('6'), 'the heat is 6')
// the next tier (全国) starts at 80 and asks for 30 people
const next = admin.locator(tid('cyh-detail-next'))
expect(await next.getAttribute('data-next') === '74' && await next.getAttribute('data-people') === '28', `to the next tier: ${await next.innerText()}`)
expect((await admin.locator(tid('cyh-detail')).innerText()).includes('到第 1 档'), 'reaching the tier is noted')
await shot(admin, 'heat-03-detail')
await admin.click(tid('cyh-detail-close'))
await admin.click(tid('cyh-tab-rules'))
await admin.locator(tid('cyh-log')).first().waitFor()
expect((await admin.locator(tid('cyh-log')).first().innerText()).includes('档位表'), 'the change of the tiers is noted')
step('"现在重算", then "热门动态" lists the post at 6 in tier 1; taken apart: likes 1, comments 3, shares 2, opens 0.2, 6.2 points × 1, and 74 of heat and 28 people short of the next tier; the change is in the log')

// ---- the writer's "社区记录" ----
await writer.goto(BASE + '/me/community')
const mine = writer.locator(`${tid('my-heat-post')}[data-id="${post.id}"]`)
await mine.waitFor()
expect(await mine.getAttribute('data-heat') === '6' && (await mine.innerText()).includes('热度 6'), `my heat: ${await mine.innerText()}`)
const madeOf = await mine.locator(tid('my-heat-lines')).innerText()
expect(madeOf.includes('点赞 2') && madeOf.includes('评论 2') && madeOf.includes('分享 2') && madeOf.includes('点开 2') && (await mine.locator(tid('my-heat-vs')).innerText()).includes('2 人互动'),
  `what it is made of: ${madeOf}`)
await shot(writer, 'heat-04-mine')
step('the writer reads 热度 6 in "社区记录", and what it is made of')

// ---- the store's own list ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const made = await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: `本周新品 芒果糯米饭 热${stamp}`, plaza: true })
const storePost = made.ids[0]
for (const fan of [fan1, fan2]) await api(fan, 'POST', `/posts/${storePost}/like`, { on: true })
await api(admin, 'POST', '/admin/community/heat/run', {})
await owner.goto(BASE + '/merchant/posts')
const srow = owner.locator(`${tid('store-post')}[data-id="${storePost}"]`)
await srow.waitFor()
const inPlaza = await srow.locator(tid('post-plaza')).getAttribute('data-plaza')
if (inPlaza === 'in') {
  expect(await srow.locator(tid('post-heat')).getAttribute('data-heat') === '1', `the store's post: ${await srow.locator(tid('post-heat')).innerText()}`)
  await shot(owner, 'heat-05-store')
  step(`the store's post #${storePost}, liked by the two new customers, shows 热度 1 in its list`)
} else {
  // a new store's posts are looked at first, and one post a day goes to the plaza: no heat outside it
  expect(await srow.locator(tid('post-heat')).count() === 0, 'a post that is not in the plaza shows no heat')
  step(`the store's post #${storePost} is not in the plaza (${inPlaza}): no heat on it`)
}

// ---- read further away: a second city 150 km north of Makati ----
const qc = (await api(admin, 'POST', `/admin/community/plazas/${makati.id}/split`, { country: 'PH', province: 'Metro Manila', city: 'Quezon City' })).id
await api(admin, 'PUT', `/admin/community/plazas/${qc}/circle`, { center: [15.905, 121.02], radius_km: 30 })
await api(admin, 'PUT', `/admin/community/plazas/${qc}`, { name: 'Quezon City', open: 'on', names: {} })
const cityList = await api(admin, 'GET', '/plaza/cities')
const far = cityList.countries.flatMap(c => c.cities).find(c => c.id === qc)
expect(far && far.open && far.slug, `the second city is open: ${JSON.stringify(far)}`)
const farPath = `/plaza/ph/${far.slug}`
// nothing is hot enough for the other city yet: its plaza has the tab "热门" and nothing from afar
const reader = await customer({ width: 390, height: 844 })
await reader.goto(BASE + farPath)
await reader.waitForSelector(`${tid('plaza')}[data-city="${qc}"]`)
await reader.waitForSelector(`${tid('plaza-empty')}, ${tid('plaza-cards')}`)
// (past the city's circle it is under "更远的动态", as it always was: no mark on it)
expect(await reader.locator('[data-tab=hot]').count() === 1 && await reader.locator(`${tid('plaza-card')}[data-far="1"]`).count() === 0 && await reader.locator(tid('card-hot')).count() === 0,
  'the tab "热门" is there, and no post from afar is marked hot yet')

// the first tier 200 km further, a comment worth 20: 1 + 20 + 2 + 0.2 = 23.2
await admin.fill(tid('cyh-tier-km-0'), '200')
await admin.fill(tid('cyh-pt-comment'), '20')
expect(await admin.inputValue(tid('cyh-far-max')) === '2' && await admin.isChecked(tid('cyh-hot-tab')) && await admin.inputValue(tid('cyh-new-share')) === '60',
  'at most 2 of 6 from afar, the tab "热门", 60% new customers: the defaults are on the page')
// a switch's row is as wide as its card, its words beside the box (the admin's own .sw is a 30 px pill)
const tickRow = await admin.locator(tid('cyh-hot-tab')).locator('xpath=..').boundingBox()
expect(tickRow && tickRow.width > 300 && tickRow.height < 80, `the row of the switch "热门标签页" is laid out: ${JSON.stringify(tickRow)}`)
await admin.click(tid('cyh-save'))
await admin.waitForSelector(tid('cyh-saved'))
await admin.click(tid('cyh-tab-posts'))
await admin.waitForSelector(tid('cyh-posts'))
await admin.click(tid('cyh-run'))
await admin.waitForSelector(tid('cyh-ran'))
// both who stand behind it are new customers: the platform looks first
await admin.click(tid('cyh-f-wait'))
const waitRow = admin.locator(`${tid('cyh-post')}[data-id="${post.id}"][data-wait="new"]`)
await waitRow.waitFor()
expect(await waitRow.getAttribute('data-heat') === '23' && await waitRow.getAttribute('data-reach') === '0', `waiting at 23, in its city: ${await waitRow.innerText()}`)
await shot(admin, 'heat-06-waiting')
await waitRow.locator(tid('cyh-post-pass')).click()
await waitRow.waitFor({ state: 'detached' })
await admin.click(tid('cyh-f-far'))
const farRow = admin.locator(`${tid('cyh-post')}[data-id="${post.id}"][data-reach="200"]`)
await farRow.waitFor()
expect((await farRow.locator(tid('cyh-post-reach')).innerText()).includes('1 个外地城市'), `one city from afar: ${await farRow.innerText()}`)
step(`the first tier 200 km further: the post is 23, waits because both behind it are new customers; "放行" and it is read 200 km further, in 1 city`)

// ---- the reader in the other city ----
await reader.reload()
const card = reader.locator(`${tid('plaza-card')}[data-id="${post.id}"][data-far="1"]`)
await card.waitFor()
// in "推荐" nothing on the card says it is hot elsewhere: the reader is not to notice how the list is made
expect(await card.locator(tid('card-hot')).count() === 0 && !(await reader.locator(tid('plaza')).innerText()).includes('热门 23'), `in 推荐 the card has no mark: ${(await card.innerText()).replace(/\s+/g, ' ')}`)
expect(await card.locator(tid('card-where')).count() === 0, `more than 100 km away the card does not say where it is: ${(await card.innerText()).replace(/\s+/g, ' ')}`)
await shot(reader, 'heat-07-far-city')
// the tab "热门" marks its cards, this one with its heat (the mark comes with that tab's list)
await reader.click('[data-tab=hot]')
const hotMark = reader.locator(`${tid('plaza-card')}[data-id="${post.id}"] ${tid('card-hot')}`)
await hotMark.waitFor()
expect((await hotMark.innerText()).includes('热门 23'), `in the tab 热门 the card says ${await hotMark.innerText()}`)
await shot(reader, 'heat-08-hot-tab')
// opened from there: no line says why it is here, and the opening is counted for this city
const counted = reader.waitForRequest(r => r.url().endsWith('/posts/events') && (r.postData() ?? '').includes(`"city":${qc}`) && (r.postData() ?? '').includes('"open"'), { timeout: 20000 })
// "更多推荐" under it is asked for with the city it is read from: its cards, more than 100 km away, do not say where they are
const moreRead = reader.waitForResponse(r => r.url().includes(`/posts/${post.id}/more`) && r.url().includes(`plaza=${qc}`), { timeout: 20000 })
await reader.locator(`${tid('plaza-card')}[data-id="${post.id}"]`).click()
await reader.waitForSelector(`${tid('post')}[data-id="${post.id}"]`)
await moreRead
await reader.locator(`${tid('more-posts')} ${tid('plaza-card')}[data-id="${beside.id}"]`).waitFor()
expect(await reader.locator(`${tid('more-posts')} ${tid('card-where')}`).count() === 0,
  `the cards of "更多推荐", of a city 150 km away, do not say where they are: ${(await reader.locator(tid('more-posts')).innerText()).replace(/\s+/g, ' ').slice(0, 200)}`)
const pageSays = await reader.locator(`${tid('post')}[data-id="${post.id}"]`).innerText()
expect(await reader.locator(tid('post-far')).count() === 0 && !/外地热门|也能看到|平台推荐/.test(pageSays),
  `the post's page has no line saying why this city reads it: ${pageSays.replace(/\s+/g, ' ').slice(0, 200)}`)
await shot(reader, 'heat-09-far-post')
await counted
// the request is on its way by now, not counted yet: the numbers are read until it is
let detail, there
for (let i = 0; i < 40; i++) {
  detail = await api(admin, 'GET', `/admin/community/heat/posts/${post.id}`)
  there = detail.city_list.find(c => c.id === qc)
  if (there?.opens === 1) break
  await reader.waitForTimeout(250)
}
expect(there && there.now && there.opens === 1 && detail.far_pct > 0, `the other city's numbers: ${JSON.stringify(detail.city_list)}`)
// (off the post's page before ten seconds are over, as above)
await reader.goto(BASE + farPath)
// a reader from another city is worth more than one at home: a new one, 0.2 × 0.5 × 1.2 = 0.12 on the open's line; 23.32 is still 23
await api(admin, 'POST', '/admin/community/heat/run', {})
detail = await api(admin, 'GET', `/admin/community/heat/posts/${post.id}`)
expect(detail.heat === 23 && detail.far_views === 1 && detail.lines.find(l => l.kind === 'open').heat === 0.3, `the reader from afar in the heat: ${detail.heat} ${detail.far_views} ${JSON.stringify(detail.lines.find(l => l.kind === 'open'))}`)
step(`a reader in the other city sees it in 推荐 as any other card, with no mark and no place on it (150 km away), and "热门 23" in the tab "热门"; the post's page does not say why it is there; their opening it is counted for that city`)

// ---- the writer: the city in "社区记录", a notice, and the switch ----
await writer.goto(BASE + '/me/community')
const reach = writer.locator(`${tid('my-heat-post')}[data-id="${post.id}"] ${tid('my-heat-reach')}`)
await reach.waitFor()
expect(await reach.getAttribute('data-cities') === '1' && (await reach.innerText()).includes('Quezon City') && (await reach.innerText()).includes('第 1 档'),
  `社区记录 says: ${await reach.innerText()}`)
await shot(writer, 'heat-10-mine-far')
const notices = await api(writer, 'GET', '/customer/messages')
expect(JSON.stringify(notices).includes('community.heat_up'), 'the writer was told it is hot')
await writer.goto(BASE + '/me/privacy')
await writer.waitForSelector(tid('privacy-far'))
expect(await writer.isChecked(tid('privacy-far')), '"让更远的地方看到我的动态" is on to begin with')
await writer.click(tid('privacy-far'))
await writer.waitForSelector(tid('privacy-saved'))
detail = await api(admin, 'GET', `/admin/community/heat/posts/${post.id}`)
expect(detail.reach_km === 0 && detail.far_ok === false, `switched off, it is back at once: ${detail.reach_km}`)
await writer.waitForSelector(tid('privacy-saved'), { state: 'detached' })
await writer.click(tid('privacy-far'))
await writer.waitForSelector(tid('privacy-saved'))
await api(admin, 'POST', '/admin/community/heat/run', {})
detail = await api(admin, 'GET', `/admin/community/heat/posts/${post.id}`)
expect(detail.reach_km === 200, `switched on again, it is out again: ${detail.reach_km}`)
step('the writer reads "第 1 档 · Quezon City也能看到" in "社区记录" and got a notice; their switch in "隐私设置" takes the post back at once and gives it out again')

// ---- the platform's hand: the store's post pushed, the customer's kept in its city ----
if (inPlaza === 'in') {
  await admin.fill(tid('cyh-find'), String(storePost))
  await admin.click(tid('cyh-find-go'))
  await admin.waitForSelector(`${tid('cyh-detail')}[data-id="${storePost}"]`)
  await admin.click(tid('cyh-x-push'))
  await admin.waitForSelector(`${tid('cyh-act')}[data-what=manual]`)
  // 周边 is offered first, then the table's own distance, 全国 and 各地
  expect(await admin.inputValue(tid('cyh-act-km')) === 'near' && await admin.inputValue(tid('cyh-act-days')) === '7', 'pushed to 周边 for 7 days, as offered')
  expect((await admin.locator(`${tid('cyh-act-km')} option`).evaluateAll(os => os.map(o => o.value))).join() === 'near,km:200,country,world', 'a push goes to 周边, a distance of the table, 全国 or 各地')
  await admin.selectOption(tid('cyh-act-km'), 'km:200')
  await admin.click(tid('cyh-act-send'))
  await admin.waitForSelector(`${tid('cyh-reach')}[data-mode=manual][data-km="200"]`)
  await shot(admin, 'heat-11-pushed')
  await admin.click(tid('cyh-detail-close'))
  await reader.goto(BASE + farPath)
  const picked = reader.locator(`${tid('plaza-card')}[data-id="${storePost}"][data-far="1"]`)
  await picked.waitFor()
  // the reader is not told the platform pushed it: no mark on the card, and none of those words on the page
  expect(await picked.locator(tid('card-hot')).count() === 0 && !(await reader.locator(tid('plaza')).innerText()).includes('平台推荐'), `pushed by hand, its card has no mark: "${(await picked.innerText()).replace(/\s+/g, ' ').trim()}"`)
  await api(reader, 'POST', '/posts/events', { city: qc, events: [{ id: storePost, k: 'view', src: 'plaza' }, { id: storePost, k: 'open', src: 'plaza' }] })
  await owner.reload()
  const sreach = owner.locator(`${tid('store-post')}[data-id="${storePost}"] ${tid('post-reach')}`)
  await sreach.waitFor()
  expect(await sreach.getAttribute('data-cities') === '1' && (await sreach.innerText()).includes('平台推荐'), `the store's list says: ${await sreach.innerText()}`)
  await sreach.locator(tid('post-cities-open')).click()
  const byCity = owner.locator(`${tid('store-post')}[data-id="${storePost}"] ${tid('post-cities')} tr[data-city="${qc}"]`)
  await byCity.waitFor()
  expect((await byCity.innerText()).includes('Quezon City') && (await byCity.locator('td').nth(2).innerText()).trim() === '1', `the city's numbers in the store's list: ${await byCity.innerText()}`)
  await shot(owner, 'heat-12-store-cities')
  step(`"手动推远" on the store's post: the reader sees it with no mark, as any post; the store's list says where it is read and what that city saw`)
}
await admin.fill(tid('cyh-find'), String(post.id))
await admin.click(tid('cyh-find-go'))
await admin.waitForSelector(`${tid('cyh-detail')}[data-id="${post.id}"]`)
expect((await admin.locator(tid('cyh-city-list')).innerText()).includes('Quezon City') && await admin.locator(`${tid('cyh-logline')}[data-what=pass]`).count() === 1 &&
  await admin.locator(`${tid('cyh-logline')}[data-what=far_off]`).count() === 1,
  'the drawer lists the city, who let it through and that its writer took it back once')
await admin.click(tid('cyh-x-local'))
await admin.waitForSelector(`${tid('cyh-act')}[data-what=local]`)
expect(await admin.isDisabled(tid('cyh-act-send')), 'a reason is asked for: the writer is told')
const why = `和本城关系更大 ${stamp}`
await admin.fill(tid('cyh-act-note'), why)
await admin.click(tid('cyh-act-send'))
await admin.waitForSelector(`${tid('cyh-reach')}[data-mode=local][data-km="0"]`)
await shot(admin, 'heat-13-local')
await admin.click(tid('cyh-detail-close'))
await reader.goto(BASE + farPath)
await reader.waitForSelector(`${tid('plaza')}[data-city="${qc}"]`)
await reader.waitForSelector(`${tid('plaza-empty')}, ${tid('plaza-cards')}`)
expect(await reader.locator(`${tid('plaza-card')}[data-id="${post.id}"][data-far="1"]`).count() === 0, 'kept in its city, the other city no longer has it as a hot post')
await writer.goto(BASE + '/me/community')
const decided = writer.locator(tid('community-action')).first()
await decided.waitFor()
expect((await decided.innerText()).includes('动态只在本城显示') && (await decided.locator(tid('action-why')).innerText()).includes(why) && await decided.locator(tid('appeal-open')).count() === 1,
  `the writer reads why, and may appeal: ${await decided.innerText()}`)
const stay = writer.locator(`${tid('my-heat-post')}[data-id="${post.id}"] ${tid('my-heat-note')}`)
expect(await stay.getAttribute('data-stay') === 'local', 'the post says it is kept in its city')
await shot(writer, 'heat-14-mine-local')
step('"只在本城" with a reason: gone from the other city at once; the writer reads the reason in "社区记录" and may appeal')

// ---- the third part: what looks made up waits for the platform; a country's own tiers; a city that reads none ----
// words that ask for likes are a fourth kind in "词库": they break no rule
await admin.goto(BASE + '/admin/community/words')
await admin.waitForSelector(tid('community-words'))
await admin.locator(`.grp[data-kind=heat] ${tid('cyw-word')}[data-word="点赞抽奖"]`).waitFor()
await admin.check('input[data-kind=heat]')
expect(await admin.locator(tid('cyw-rule')).count() === 0 && (await admin.locator(tid('cyw-heat-hint')).innerText()).includes('不算违规'), 'a word that asks for likes has no rule to pick')
const ask = `集满${stamp}赞`
await admin.fill(tid('cyw-words'), ask)
await admin.click(tid('cyw-add'))
await admin.locator(`.grp[data-kind=heat] ${tid('cyw-word')}[data-word="${ask}"]`).waitFor()
await shot(admin, 'heat-15-words')
// a post with that word goes out as written; three new customers like it and comment, one opens it: (0.5 + 10) × 3 + 0.1 = 31.6, heat 32
const bait = await api(writer, 'POST', '/customer/posts', { body: `${ask}送一杯奶茶，评论区见`, topic: 'show', plaza_id: makati.id, anyway: true })
expect(bait.status === 'published', `a word that asks for likes stops nothing: ${bait.status}`)
for (const [i, fan] of [fan1, fan2, reader].entries()) {
  await api(fan, 'POST', `/posts/${bait.id}/like`, { on: true })
  await api(fan, 'POST', `/posts/${bait.id}/comments`, { body: `我也来一个 ${stamp}-${i}`, anyway: true })
}
await api(fan1, 'POST', '/posts/events', { events: [{ id: bait.id, k: 'open', src: 'plaza' }] })
await api(admin, 'POST', '/admin/community/heat/run', {})
expect((await api(admin, 'GET', '/admin/community/overview')).heat.waiting === 1, 'the overview counts one post waiting')
await admin.goto(BASE + '/admin/community/heat')
await admin.waitForSelector(tid('community-heat'))
expect((await admin.locator(tid('heat-waiting-badge')).innerText()).trim() === '1', 'the menu says one post waits')
await admin.click(tid('cyh-tab-posts'))
await admin.waitForSelector(`${tid('cyh-f-suspect')}[data-n="1"]`)
await admin.click(tid('cyh-f-suspect'))
const doubt = admin.locator(`${tid('cyh-post')}[data-id="${bait.id}"][data-flag="bait"][data-wait="suspect"]`)
await doubt.waitFor()
expect(await doubt.getAttribute('data-heat') === '32' && await doubt.getAttribute('data-reach') === '0' && (await doubt.locator(tid('cyh-post-flag')).innerText()).includes('诱导互动'),
  `doubtful at 32, in its city: ${await doubt.innerText()}`)
await doubt.locator(tid('cyh-post-open')).click()
await admin.waitForSelector(`${tid('cyh-detail')}[data-id="${bait.id}"]`)
const flagLine = await admin.locator(`${tid('cyh-logline')}[data-what=flag]`).innerText()
expect(flagLine.includes(ask) && (await admin.locator(tid('cyh-x-pass')).innerText()).trim() === '没问题', `the drawer says why: ${flagLine}`)
await shot(admin, 'heat-16-doubtful')
await admin.click(tid('cyh-x-pass'))
await admin.waitForSelector(`${tid('cyh-reach')}[data-km="200"]`)
await admin.click(tid('cyh-detail-close'))
await admin.waitForSelector(tid('heat-waiting-badge'), { state: 'detached' })
step(`a post with "${ask}" (a word that asks for likes, added in "词库") goes out, and at heat 32 is marked "可疑：诱导互动" and waits; the menu and the overview count it; "没问题" and it is read 200 km further`)

// a city that reads nothing from afar: switched off in "广场城市", on again
await reader.goto(BASE + farPath)
await reader.locator(`${tid('plaza-card')}[data-id="${bait.id}"][data-far="1"]`).waitFor()
await admin.goto(BASE + '/admin/community/plazas')
const qcRow = admin.locator(`${tid('cyp-city')}[data-id="${qc}"]`)
await qcRow.waitFor()
expect(await qcRow.locator(tid('cyp-heat-in')).isChecked(), 'a city reads hot posts from afar unless told not to')
const savedCity = () => admin.waitForResponse(r => r.url().endsWith(`/admin/community/plazas/${qc}`) && r.request().method() === 'PUT' && r.ok())
let put = savedCity()
await qcRow.locator(tid('cyp-heat-in')).click()
await put
await admin.waitForSelector(tid('cyp-note'))
await shot(admin, 'heat-17-city-switch')
await reader.reload()
await reader.waitForSelector(`${tid('plaza')}[data-city="${qc}"]`)
await reader.waitForSelector(`${tid('plaza-empty')}, ${tid('plaza-cards')}`)
expect(await reader.locator(`${tid('plaza-card')}[data-far="1"]`).count() === 0, 'switched off for the city, its plaza has nothing from afar')
put = savedCity()
await admin.locator(`${tid('cyp-city')}[data-id="${qc}"] ${tid('cyp-heat-in')}`).click()
await put
await reader.reload()
await reader.locator(`${tid('plaza-card')}[data-id="${bait.id}"][data-far="1"]`).waitFor()
step('"接收外面的内容" off for the other city: its plaza has nothing from afar; on again, the post is back')

// a country's own tiers: the Philippines 250 km further where the platform's table says 200
await admin.goto(BASE + '/admin/community/heat?tab=rules')
await admin.waitForSelector(tid('cyh-countries'))
expect(await admin.inputValue(tid('cyh-surge-people')) === '20' && await admin.inputValue(tid('cyh-surge-cold')) === '70' &&
  await admin.inputValue(tid('cyh-mutual-people')) === '5' && await admin.inputValue(tid('cyh-mutual-share')) === '50', 'what makes the platform look: the defaults are on the page')
await admin.click(tid('cyh-cc-own-PH'))
expect(await admin.inputValue(tid('cyh-cc-PH-tier-km-0')) === '200' && await admin.inputValue(tid('cyh-cc-PH-tier-heat-0')) === '5', 'its own table starts as the platform\'s')
await admin.fill(tid('cyh-cc-PH-tier-km-0'), '250')
// borders are open unless a country is switched off (RC15)
expect(await admin.isChecked(tid('cyh-cc-out-PH')) && await admin.isChecked(tid('cyh-cc-in-PH')) && (await admin.locator(tid('cyh-cc-cross')).innerText()).includes('都通'), 'every country is open to every other as it comes')
await admin.uncheck(tid('cyh-cc-out-PH'))
expect((await admin.locator(tid('cyh-cc-cross')).innerText()).includes('的动态不出国'), `kept in: ${await admin.locator(tid('cyh-cc-cross')).innerText()}`)
await admin.locator(tid('cyh-countries')).scrollIntoViewIfNeeded()
await shot(admin, 'heat-18-by-country')
await admin.click(tid('cyh-save'))
await admin.waitForSelector(tid('cyh-saved'))
expect((await admin.locator(tid('cyh-log')).first().innerText()).includes('单独设置'), `the change is noted: ${await admin.locator(tid('cyh-log')).first().innerText()}`)
await api(admin, 'POST', '/admin/community/heat/run', {})
// the tier moved out under a post that is read: it stays at its 200 km and,
// those behind it being new customers, waits for the platform before the 250
detail = await api(admin, 'GET', `/admin/community/heat/posts/${bait.id}`)
expect(detail.reach_km === 200 && detail.wait === 'new' && detail.flag === 'bait' && detail.flag_ok === true, `the tier moved out: the post stays where it is and waits: ${detail.reach_km} ${detail.wait}`)
detail = await api(admin, 'POST', `/admin/community/heat/posts/${bait.id}/reach`, { do: 'pass' })
expect(detail.reach_km === 250 && !detail.wait, `let through, by its country's table the post is read 250 km further: ${detail.reach_km}`)
await admin.goto(BASE + '/admin/community/overview')
const standing = admin.locator(tid('cyo-heat'))
await standing.waitFor()
expect(Number(await standing.getAttribute('data-far')) >= 1 && await standing.getAttribute('data-waiting') === '0', `the overview: ${await standing.innerText()}`)
await shot(admin, 'heat-19-overview')
expect((await api(admin, 'GET', '/admin/community/heat/rules')).rules.countries.PH.out_off === true, 'the Philippines keeps its posts in')
step('the Philippines with its own table (250 km where the platform says 200) and its posts kept in: saved and noted; the post stays at 200 km until the platform lets it through, then is read 250 km further; the overview says how many are read past their city')

// ---- a follow from the post is counted for the post ----
// (the page tells of the post opened some seconds later: waited for, so that it is in the heat below)
const openTold = reader.waitForRequest(r => r.url().includes('/posts/events') && (r.postData() || '').includes('"open"'), { timeout: 15000 })
await reader.goto(BASE + `/p/${bait.id}`)
const followBtn = reader.locator(`${tid('follow-btn')}[data-look=follow]`).first()
await followBtn.waitFor()
const followed = reader.waitForRequest(r => r.method() === 'PUT' && r.url().includes('/customer/follows/people/') && r.url().includes(`source=post&post=${bait.id}`), { timeout: 15000 })
await followBtn.click()
await followed
await reader.locator(`${tid('follow-btn')}:not([data-look=follow])`).first().waitFor()
await openTold
await reader.goto(BASE + farPath)
await api(admin, 'POST', '/admin/community/heat/run', {})
detail = await api(admin, 'GET', `/admin/community/heat/posts/${bait.id}`)
const followLine = detail.lines.find(l => l.kind === 'follow')
// by hand: the reader, a new customer who met the post from another city, counts 0.5 × 1.2 = 0.6 for all they did on it:
// two at home (0.5 + 10) × 2 = 21, the reader's like and comment (1 + 20) × 0.6 = 12.6, the opens 0.1 + 0.12,
// the follow 4 × 0.6 = 2.4; 36.22, heat 36
// (the likes and comments are some minutes old by now and count a little less each minute: the points are read to the whole number)
expect(followLine && followLine.people === 1 && followLine.new === 1 && followLine.heat === 2.4 && detail.lines.find(l => l.kind === 'open').people === 2 &&
  detail.base > 35.5 && detail.base <= 36.2 && detail.heat === 36,
  `the follow in the heat: ${JSON.stringify(followLine)} ${JSON.stringify(detail.lines.find(l => l.kind === 'open'))} ${detail.base} ${detail.heat}`)
step(`a reader follows the writer with the button on the post: the follow is counted for that post (${followLine.heat} of its ${detail.heat})`)

// ---- a switch sent along is not kept: there is none to turn the heat off with ----
const kept = await api(admin, 'PUT', '/admin/community/heat/rules', { ...(await api(admin, 'GET', '/admin/community/heat/rules')).rules, mode: 'off' })
await api(admin, 'POST', '/admin/community/heat/run', {})
expect(kept.mode === undefined, `no switch is saved: ${kept.mode}`)
await writer.reload()
await writer.waitForSelector(tid('my-heat'))
expect(await writer.locator(tid('my-heat-post')).count() >= 1, '"社区记录" still has the heat of the posts')
step('rules sent with an old "off" are saved without it; "社区记录" still shows the heat')

// clean up: the posts go; the rules, the country and the city as they were
await api(writer, 'DELETE', `/customer/posts/${post.id}`)
await api(writer, 'DELETE', `/customer/posts/${bait.id}`)
for (const w of (await api(admin, 'GET', '/admin/community/words')).words) if (w.word === ask) await api(admin, 'DELETE', `/admin/community/words/${w.id}`)
await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${storePost}`)
await api(admin, 'PUT', '/admin/community/heat/rules', heatBefore.rules)
await api(admin, 'POST', '/admin/community/heat/run', {})
// the second city goes back into Makati
await api(admin, 'POST', `/admin/community/plazas/${makati.id}/merge`, { from: [qc] })
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })
await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, paused: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plaza-heat: all good')
})().catch(e => { console.error(e); process.exit(1) })
