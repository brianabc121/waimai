// 广场推荐 第二批上 (docs/PLAZA_RECO_DESIGN.md §5, §9, §10): the plaza reads
// 推荐 · 附近 · 热门. Quezon City, 150 km north of Makati, has two posts of its
// own; in Makati somebody writes two, and the platform pushes one of them to
// the whole country. A reader of Quezon City's 推荐 gets the city's own two
// first, then the card "Quezon City附近的新动态都看过了，下面是全国和各地的精选" with
// "发一条动态" and "邀请朋友", and under it the post from Makati, "平台推荐" (more
// than 100 km away, its card does not say where it is: brian 2026-12-27);
// the other post of Makati is not there at all.
// "附近" is the city's own alone, the newest or the nearest first, and "更远的
// 动态" is under it and nowhere else. "热门" has three lists, 本城 · 全国 · 各地:
// the post from Makati is in the first two. Opened once, it is not in 推荐 again
// (RC52), while 热门 keeps it. On a computer the same, in the wide layout.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-feed.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing eight people would use one
// person's share up (the server takes the address a proxy on this machine names)
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['clipboard-read', 'clipboard-write'], extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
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

// ---- the platform: customers write at once; a comment is worth 20, so that two readers make a post hot ----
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
const heatBefore = await api(admin, 'GET', '/admin/community/heat/rules')
await api(admin, 'PUT', '/admin/community/heat/rules', { ...heatBefore.defaults, points: { ...heatBefore.defaults.points, comment: 20 } })
// a second city 150 km north of Makati
const qc = (await api(admin, 'POST', `/admin/community/plazas/${makati.id}/split`, { country: 'PH', province: 'Metro Manila', city: 'Quezon City' })).id
await api(admin, 'PUT', `/admin/community/plazas/${qc}/circle`, { center: [15.905, 121.02], radius_km: 30 })
await api(admin, 'PUT', `/admin/community/plazas/${qc}`, { name: 'Quezon City', open: 'on', names: {} })
const cityOf = (await api(admin, 'GET', '/plaza/cities')).countries.flatMap(c => c.cities).find(c => c.id === qc)
expect(cityOf && cityOf.open && cityOf.slug, `the second city is open: ${JSON.stringify(cityOf)}`)
const qcPath = `/plaza/ph/${cityOf.slug}`
step(`customers may write in Makati (#${makati.id}) and in Quezon City, 150 km north (#${qc})`)

// ---- who writes: two posts in Quezon City, two in Makati, one of them liked and talked about ----
let wrote = 0
const write = (p, body, plaza) => api(p, 'POST', '/customer/posts', { body: `${body} 流${stamp}-${++wrote}`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: plaza, anyway: true })
// (two writers in Quezon City: two posts of one writer are not put one after the other, RC56)
const kiko = await customer(phoneSize, `阿奎${stamp}`)
const lita = await customer(phoneSize, `丽塔${stamp}`)
const mara = await customer(phoneSize, `阿马${stamp}`)
const own1 = await write(kiko, '奎松夜市的烤串，十比索一串', qc)
const own2 = await write(lita, '奎松新开的咖啡店，周末排队', qc)
const plain = await write(mara, '马卡蒂楼下的便利店换了招牌', makati.id)
const hot = await write(mara, '马卡蒂巷口的烧鹅饭真的排了半小时', makati.id)
expect([own1, own2, plain, hot].every(x => x.status === 'published'), 'the four posts are out')
for (const [i, name] of ['小吴', '小郑'].entries()) {
  const fan = await customer(phoneSize, `${name}${stamp}`)
  await api(fan, 'POST', `/posts/${hot.id}/like`, { on: true })
  await api(fan, 'POST', `/posts/${hot.id}/comments`, { body: `看着就好吃 流${stamp}${i}`, anyway: true })
  await fan.context().close()
}
await api(admin, 'POST', '/admin/community/heat/run', {})
// the platform pushes it to the whole country for a day (RC27)
let detail = await api(admin, 'POST', `/admin/community/heat/posts/${hot.id}/reach`, { do: 'manual', scope: 'country', days: 1 })
detail = await api(admin, 'GET', `/admin/community/heat/posts/${hot.id}`)
// two new customers (0.5 each) like it (1) and say so (20): (0.5 + 10) × 2 = 21
expect(detail.heat === 21, `two new customers like it and say so: its heat is ${detail.heat}`)
step(`two posts in Quezon City (#${own1.id}, #${own2.id}), two in Makati; #${hot.id} has a heat of ${detail.heat} and the platform pushes it to the whole country`)

// ---- a reader of Quezon City: 推荐 ----
const reader = await customer(phoneSize, `读者${stamp}`)
const card = (id) => `${tid('plaza-card')}[data-id="${id}"]`
const beyondList = tid('plaza-beyond-cards'), farList = tid('plaza-far-cards')
// in the city's own part of the list: over the card "本城的看完了", and not under "更远的动态"
const inOwn = (p, id) => p.locator(card(id)).evaluateAll((els, out) => els.filter(e => !e.closest(out)).length, `${beyondList}, ${farList}`)
async function qcFeed(p) {
  await p.goto(BASE + qcPath)
  await p.waitForSelector(`${tid('plaza')}[data-city="${qc}"]`)
  await p.waitForSelector(tid('plaza-card'))
}
await qcFeed(reader)
const tabs = await reader.locator('[data-tab]').allInnerTexts()
expect(tabs.join(' · ') === '推荐 · 附近 · 热门', `the tabs: ${tabs.join(' · ')}`)
expect(await reader.locator('[data-tab=rec]').getAttribute('aria-selected') === 'true', '推荐 is the first')
const endCard = reader.locator(tid('plaza-local-end'))
await endCard.waitFor()
expect(await inOwn(reader, own1.id) === 1 && await inOwn(reader, own2.id) === 1, 'the city\'s own two are first')
expect(await endCard.getAttribute('data-how') === 'mid' && (await endCard.innerText()).includes('Quezon City附近的新动态都看过了，下面是全国和各地的精选'),
  `the card after the city's own: ${await endCard.innerText()}`)
// (where earlier posts of this place are left, it may stand among the city's own, which keep half of any six)
const fromAfar = reader.locator(card(hot.id))
await fromAfar.waitFor()
// 150 km away: no place, no city and no distance on the card
expect(await fromAfar.getAttribute('data-far') === '1' && await fromAfar.getAttribute('data-ring') === 'near' && await fromAfar.locator(tid('card-where')).count() === 0,
  `the post from Makati is from past the city, and more than 100 km away does not say where it is: "${(await fromAfar.innerText()).replace(/\s+/g, ' ').trim()}"`)
expect(await reader.locator(`${card(own1.id)} ${tid('card-where')}`).count() === 1, 'a post of the city itself says where it is')
const mark = (await fromAfar.locator(tid('card-hot')).innerText()).trim()
expect(mark === '平台推荐', `and why it is here, pushed by the platform: "${mark}"`)
expect(await reader.locator(card(plain.id)).count() === 0, 'the other post of Makati is not in 推荐: nothing takes it out of its city')
// the card stands where the city's own end: its two over it, and under it nothing of the city
const yOf = async (loc) => (await loc.boundingBox()).y
const cityUnder = await reader.locator(`${beyondList} ${tid('plaza-card')}`).evaluateAll(els => els.filter(e => !e.dataset.far && !e.dataset.ring).length)
expect(await yOf(reader.locator(card(own1.id))) < await yOf(endCard) && await yOf(reader.locator(card(own2.id))) < await yOf(endCard) && cityUnder === 0,
  `the card is under the city's own and over what is from afar alone: ${cityUnder} of the city under it`)
expect(await reader.locator(tid('plaza-far')).count() === 0, '"更远的动态" is not under 推荐')
await endCard.scrollIntoViewIfNeeded()
await shot(reader, 'feed-01-rec')
step(`推荐 of Quezon City: its own two, the card "${(await endCard.locator('p').innerText()).trim()}", then #${hot.id} from Makati marked "${mark}", with no place on it (150 km away)`)

// "邀请朋友": where a phone has no sharing of its own, the link is copied
await reader.click(tid('plaza-le-invite'))
await reader.waitForSelector(tid('feed-note'))
const copied = await reader.evaluate(() => navigator.clipboard.readText())
expect((await reader.locator(tid('feed-note')).innerText()).includes('链接已复制') && copied.includes('来Quezon City广场看看大家在聊什么') && copied.endsWith(qcPath),
  `"邀请朋友" copies the city's link: ${copied}`)
// "发一条动态" opens the page to write on, for this city
await reader.click(tid('plaza-le-write'))
await reader.waitForURL(u => u.pathname === '/plaza/write' && u.searchParams.get('city') === String(qc))
step('"邀请朋友" copies the city\'s link with a line to send; "发一条动态" opens the page to write on')

// ---- 附近: the city's own alone, the newest or the nearest first; "更远的动态" under it ----
await qcFeed(reader)
await reader.click('[data-tab=new]')
await reader.waitForSelector(tid('plaza-sort'))
await reader.locator(card(own2.id)).first().waitFor()
expect(await reader.locator(`${tid('plaza-sort')} [data-sort=new]`).getAttribute('aria-selected') === 'true', '最新 is how 附近 starts')
expect(await inOwn(reader, own1.id) === 1 && await inOwn(reader, own2.id) === 1 && await inOwn(reader, hot.id) === 0 && await reader.locator(tid('plaza-local-end')).count() === 0,
  '附近 has the city\'s own two, nothing pushed from afar, and no card')
const ids = (p) => p.locator(tid('plaza-card')).evaluateAll((els, out) => els.filter(e => !e.closest(out)).map(e => Number(e.dataset.id)), farList)
const newest = await ids(reader)
expect(newest.indexOf(own2.id) < newest.indexOf(own1.id), `the newest first: ${newest}`)
await reader.waitForSelector(tid('plaza-far'))
expect((await reader.locator(tid('plaza-far')).innerText()).includes('30'), `"更远的动态" is under 附近: ${await reader.locator(tid('plaza-far')).innerText()}`)
const nearAsked = reader.waitForRequest(r => /\/plaza\/\d+\/feed\?/.test(r.url()) && /sort=near/.test(r.url()))
await reader.click(`${tid('plaza-sort')} [data-sort=near]`)
await nearAsked
await reader.locator(`${tid('plaza-sort')} [data-sort=near][aria-selected=true]`).waitFor()
await reader.locator(card(own1.id)).first().waitFor()
expect(await inOwn(reader, own1.id) === 1 && await inOwn(reader, own2.id) === 1, '"离我最近" lists the same two')
await shot(reader, 'feed-02-nearby')
step('附近: the city\'s own two, 最新 or 离我最近, and "更远的动态" under them')

// ---- 热门: 本城 · 全国 · 各地 ----
await reader.click('[data-tab=hot]')
await reader.waitForSelector(tid('plaza-hot-scopes'))
const scopes = await reader.locator(`${tid('plaza-hot-scopes')} [data-scope]`).allInnerTexts()
expect(scopes.join(' · ') === '本城 · 全国 · 各地', `the lists of 热门: ${scopes.join(' · ')}`)
// 本城: what is hot in the city's circle and what is hot enough to reach it, as the tab always had
await reader.locator(card(hot.id)).waitFor()
expect(await reader.locator(`${tid('plaza-hot-scopes')} [data-scope=city]`).getAttribute('aria-selected') === 'true' && await reader.locator(card(own1.id)).count() === 0,
  '本城 first: the post that reaches the city is in it, the city\'s quiet posts are not')
const countryAsked = reader.waitForResponse(r => /\/plaza\/\d+\/feed\?/.test(r.url()) && /scope=country/.test(r.url()))
await reader.click(`${tid('plaza-hot-scopes')} [data-scope=country]`)
const country = await (await countryAsked).json()
await reader.locator(`${tid('plaza-hot-scopes')} [data-scope=country][aria-selected=true]`).waitFor()
await reader.locator(card(hot.id)).waitFor()
expect(country.posts.some(p => p.id === hot.id) && !country.posts.some(p => p.id === own1.id || p.id === plain.id), '全国 has what the whole country reads, and no quiet post')
await shot(reader, 'feed-03-hot')
await reader.click(`${tid('plaza-hot-scopes')} [data-scope=world]`)
await reader.locator(`${tid('plaza-hot-scopes')} [data-scope=world][aria-selected=true]`).waitFor()
await reader.waitForSelector(`${tid('plaza-empty')}, ${tid('plaza-card')}`)
await reader.waitForFunction(([sel]) => !document.querySelector(sel), [card(hot.id)])
step('热门 has 本城 · 全国 · 各地: the post pushed to the whole country is in 本城 and 全国, and not in 各地')

// ---- opened once, it is not in 推荐 again; 热门 keeps it ----
await reader.click(`${tid('plaza-hot-scopes')} [data-scope=country]`)
await reader.locator(card(hot.id)).waitFor()
// the page sends what was opened some seconds later, or when it is left
const opened = reader.waitForResponse(r => /\/posts\/events$/.test(new URL(r.url()).pathname) && (r.request().postData() ?? '').includes('"open"'))
await reader.locator(card(hot.id)).click()
await reader.waitForURL(u => u.pathname === `/p/${hot.id}`)
await reader.waitForSelector(`${tid('post')}[data-id="${hot.id}"]`)
await opened
await qcFeed(reader)
await reader.waitForSelector(tid('plaza-local-end'))
expect(await inOwn(reader, own1.id) === 1 && await inOwn(reader, own2.id) === 1 && await reader.locator(card(hot.id)).count() === 0,
  'read once, the post from Makati is not in 推荐 again; the city\'s own, seen once, still are')
const again = await api(reader, 'GET', `/plaza/${qc}/feed?tab=hot&scope=country`)
expect(again.posts.some(p => p.id === hot.id), '热门 → 全国 keeps it')
step('opened once, the post from Makati is not in 推荐 again, and 热门 → 全国 keeps it')

// ---- on a computer ----
const desk = await customer({ width: 1440, height: 900 }, `桌面${stamp}`)
await qcFeed(desk)
await desk.locator(tid('plaza-local-end')).waitFor()
await desk.locator(card(hot.id)).waitFor()
const wide = await desk.locator(tid('plaza-local-end')).boundingBox(), page = desk.viewportSize()
expect(wide && wide.x >= 0 && wide.x + wide.width <= page.width && await desk.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
  `on a computer the card is within the page: ${JSON.stringify(wide)}`)
await shot(desk, 'feed-04-rec-pc')
step('on a computer 推荐 has the same card between the city\'s own and what is from afar')

// ---- put things back ----
await api(admin, 'POST', `/admin/community/heat/posts/${hot.id}/reach`, { do: 'auto' })
for (const [who, post] of [[kiko, own1], [lita, own2], [mara, plain], [mara, hot]]) await api(who, 'DELETE', `/customer/posts/${post.id}`)
await api(admin, 'PUT', '/admin/community/heat/rules', heatBefore.rules)
await api(admin, 'POST', '/admin/community/heat/run', {})
await api(admin, 'POST', `/admin/community/plazas/${makati.id}/merge`, { from: [qc] })
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('plaza-feed: all good')
})().catch(e => { console.error(e); process.exit(1) })
