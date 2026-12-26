// 关注 in the plaza's 推荐 (docs/FOLLOW_DESIGN.md, second batch; brian
// 2026-12-25: "在广场的动态这个子页面，也需要能够推荐展示我关注用户发的最新动态
// （不需要考虑地区限制）"): Bob writes in another city, 150 km away. Ann reads
// Makati's 推荐 and does not see it; she searches his name, finds him under
// 用户 and follows him there. Now his newest post is among Makati's own,
// marked "关注" (150 km away, so without where it is); "附近" has none of it; over the list a
// row says the people she follows have something new. Opened, the post says
// "你关注了 阿波，所以在这里看到" and lists his other post under "TA 的其他动态".
// The page 关注 suggests whom to follow, who follows her first, each with
// why; "不感兴趣" takes one away, and it stays away. On a computer the suggestions are beside the list.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-mix.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing five people would use one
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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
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
async function signIn(p, next) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next)
}
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await signIn(p, '/me')
  const me = await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return { p, handle: me.handle, name: nickname }
}
const phoneSize = { width: 390, height: 844 }

// ---- the platform lets customers write; a second city 150 km north of Makati ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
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
const qc = (await api(admin, 'POST', `/admin/community/plazas/${makati.id}/split`, { country: 'PH', province: 'Metro Manila', city: 'Quezon City' })).id
await api(admin, 'PUT', `/admin/community/plazas/${qc}/circle`, { center: [15.905, 121.02], radius_km: 30 })
await api(admin, 'PUT', `/admin/community/plazas/${qc}`, { name: 'Quezon City', open: 'on', names: {} })
const cities = (await api(admin, 'GET', '/plaza/cities')).countries.flatMap(c => c.cities)
const here = cities.find(c => c.id === makati.id)
expect(here && here.slug, `Makati has an address in the plaza: ${JSON.stringify(here)}`)
const herePath = `/plaza/ph/${here.slug}`
step(`customers may write in Makati (#${makati.id}) and in a second city 150 km north (#${qc})`)

// ---- who writes: Bob twice in the other city; Dan, Wei and Fang three times each in Makati ----
// (nine of the city's own by three people: a batch of ten is then the city's
// own and one of Bob's, whatever else the city has. On a new database the
// city had four posts and the batch was those and both of Bob's.)
let wrote = 0
const write = (who, body, plaza) => api(who.p, 'POST', '/customer/posts', { body: `${body} e2e${stamp}第${++wrote}条`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: plaza, anyway: true })
const bob = await customer(phoneSize, `阿波${stamp}`)
const dan = await customer(phoneSize, `阿丹${stamp}`)
const wei = await customer(phoneSize, `阿伟${stamp}`)
const fang = await customer(phoneSize, `阿芳${stamp}`)
const bobOld = await write(bob, '阿波在奎松写的第一条', qc)
for (const nth of ['一', '二', '三']) {
  for (const [who, name] of [[dan, '阿丹'], [wei, '阿伟'], [fang, '阿芳']]) {
    const own = await write(who, `${name}在马卡蒂写的第${nth}条`, makati.id)
    expect(own.status === 'published', `${name}'s post is out: ${own.status}`)
  }
}
const bobNew = await write(bob, '阿波在奎松写的第二条', qc)
expect(bobOld.status === 'published' && bobNew.status === 'published', `Bob's posts are out: ${bobOld.status}, ${bobNew.status}`)
step('Bob writes two posts in the other city; Dan, Wei and Fang three each in Makati')

// ---- Ann reads Makati: nothing of Bob's ----
const ann = await customer(phoneSize, `安安${stamp}`)
const card = (id) => `${tid('plaza-card')}[data-id="${id}"]`
// The city's own list. Once "附近" is read through, what is past the city's
// circle follows under a line of its own ("更远的", PLAZA_RADIUS_DESIGN): in a
// city with few posts that is on the first screen, Bob's among it, and it is
// there for anyone, followed or not. In "推荐" what follows the city's own
// comes after the card "本城的看完了". What a follow brings is in the list above.
const farLists = `${tid('plaza-far-cards')}, ${tid('plaza-beyond-cards')}`
const inOwn = (p, sel) => p.locator(sel).evaluateAll((els, far) => els.filter(e => !e.closest(far)).length, farLists)
async function makatiFeed(p) {
  await p.goto(BASE + herePath)
  await p.waitForSelector(`${tid('plaza')}[data-city="${makati.id}"]`)
  await p.waitForSelector(tid('plaza-card'))
}
await makatiFeed(ann.p)
expect(await inOwn(ann.p, card(bobNew.id)) === 0 && await ann.p.locator(tid('card-followed')).count() === 0, 'following nobody, Makati\'s own list has nothing of the other city, and no post is marked 关注')
expect(await ann.p.locator(tid('plaza-follow-fresh')).count() === 0, 'following nobody: no row of faces over the list')
step('Ann, following nobody, reads Makati\'s 推荐: nothing from the other city')

// ---- the search finds Bob under 用户; she follows him there ----
await ann.p.fill(tid('plaza-search'), bob.name)
await ann.p.press(tid('plaza-search'), 'Enter')
const found = ann.p.locator(`${tid('plaza-accounts')} ${tid('account-row')}[data-id="${bob.handle}"]`)
await found.waitFor()
expect(await ann.p.locator(`${tid('plaza-accounts')} section[data-kind=people] h3`).innerText() === '用户', 'the people found are under "用户"')
await shot(ann.p, 'fm-01-search')
await found.locator(tid('follow-btn')).click()
await ann.p.waitForFunction(([sel]) => /已关注/.test(document.querySelector(sel)?.textContent ?? ''), [`${tid('plaza-accounts')} ${tid('account-row')}[data-id="${bob.handle}"] ${tid('follow-btn')}`])
step(`a search for "${bob.name}" finds Bob under 用户; Ann follows him there`)

// ---- now his newest is in Makati's 推荐, marked ----
// The order is asked of the server (the cards are put in columns), ten at a
// time, and before the page is read again: what a reader saw twice is not
// recommended for a while, and the page is about to show these a second time.
const firstTen = (await api(ann.p, 'GET', `/plaza/${makati.id}/feed?tab=rec`)).posts.map(x => x.id)
await makatiFeed(ann.p)
const mixed = ann.p.locator(card(bobNew.id))
await mixed.waitFor()
expect(await mixed.locator(tid('card-followed')).innerText() === '关注', 'Bob\'s post is marked "关注"')
expect(await mixed.getAttribute('data-far') === '1' && await mixed.locator(tid('card-where')).count() === 0, 'it is from past the city, and more than 100 km away does not say where it is')
expect(firstTen.length === 10 && firstTen.includes(bobNew.id) && !firstTen.includes(bobOld.id), `of one account one in ten: his newest is among the first ten and his older post is not: ${firstTen}`)
expect([2, 5].includes(firstTen.indexOf(bobNew.id)), `a followed account's post from afar is the third or the sixth: ${firstTen.indexOf(bobNew.id) + 1}`)
await ann.p.waitForSelector(tid('plaza-follow-fresh'))
expect(/关注的人有新动态/.test(await ann.p.locator(tid('plaza-follow-fresh')).innerText()), 'the row over the list says the followed have something new')
await shot(ann.p, 'fm-02-rec')
await ann.p.click('[data-tab=new]')
await ann.p.waitForFunction(([a, b, far]) => ![...document.querySelectorAll(a)].some(e => !e.closest(far)) && !!document.querySelector(b), [card(bobNew.id), tid('plaza-card'), farLists])
expect(await ann.p.locator('[data-tab=new]').innerText() === '附近', 'the second tab is "附近"')
expect(await ann.p.locator(tid('plaza-follow-fresh')).count() === 0, '"附近" has no row of faces')
step('Bob\'s newest is in Makati\'s 推荐 for Ann, marked "关注" and without a place (150 km away), the third or the sixth; "附近" has none of it')

// ---- opened: why it is here, and his other post ----
await ann.p.click('[data-tab=rec]')
await ann.p.locator(card(bobNew.id)).click()
await ann.p.waitForURL(u => u.pathname === `/p/${bobNew.id}`)
const why = ann.p.locator(tid('post-mix'))
await why.waitFor()
expect(new RegExp(`你关注了 阿波${stamp}，所以在这里看到`).test(await why.innerText()), `the post says why it is here: ${await why.innerText()}`)
const other = ann.p.locator(`${tid('post-others')} ${tid('post-other')}`)
await other.first().waitFor()
expect(await other.count() === 1 && await other.first().getAttribute('data-id') === String(bobOld.id), '"TA 的其他动态" lists his other post')
await shot(ann.p, 'fm-03-detail')
await other.first().click()
await ann.p.waitForURL(u => u.pathname === `/p/${bobOld.id}`)
await ann.p.waitForSelector(`${tid('post')}[data-id="${bobOld.id}"]`)
step('opened from 推荐 it says "你关注了 阿波，所以在这里看到"; "TA 的其他动态" leads to his other post')

// ---- whom to follow: Dan, who follows her; "不感兴趣" takes him away ----
await api(dan.p, 'PUT', `/customer/follows/people/${ann.handle}?source=page`, {})
// Makati is the city she reads
await makatiFeed(ann.p)
await ann.p.goto(BASE + '/plaza/following')
await ann.p.waitForSelector(tid('following-posts'))
for (let i = 0; i < 6 && !(await ann.p.locator(tid('follow-suggest')).count()); i++) { await ann.p.mouse.wheel(0, 2400); await ann.p.waitForTimeout(250) }
const sg = ann.p.locator(tid('follow-suggest'))
await sg.waitFor()
const danRow = sg.locator(tid('account-row')).first()
expect(await danRow.getAttribute('data-id') === dan.handle && await danRow.getAttribute('data-why') === 'fan' && /关注了你/.test(await danRow.innerText()),
  `who follows her is suggested first, and says why: ${await danRow.innerText()}`)
expect(/回关/.test(await danRow.locator(tid('follow-btn')).innerText()), 'the button on his line says 回关')
expect(await sg.locator(`${tid('account-row')}[data-id="${bob.handle}"]`).count() === 0, 'one she follows is not suggested')
expect(await sg.locator(tid('account-row')).count() <= 5, 'five at most at a time')
await danRow.scrollIntoViewIfNeeded()
await shot(ann.p, 'fm-04-suggest')
await danRow.locator(tid('account-skip')).click()
await ann.p.waitForFunction(([sel]) => !document.querySelector(sel), [`${tid('follow-suggest')} ${tid('account-row')}[data-id="${dan.handle}"]`])
const again = await api(ann.p, 'GET', `/plaza/following/suggest?plaza=${makati.id}&round=0`)
expect(!again.rows.some(r => r.face.handle === dan.handle), 'said "不感兴趣" to, Dan is not suggested again')
step('关注 suggests Dan first as "关注了你", with 回关; after "不感兴趣" he is not suggested again')

// ---- a computer: the suggestions beside the list ----
const eve = await customer(phoneSize, `小伊${stamp}`)
await write(eve, '小伊在马卡蒂写的', makati.id)
await ann.p.setViewportSize({ width: 1280, height: 860 })
await ann.p.goto(BASE + '/plaza/following')
await ann.p.waitForSelector(tid('following-side'))
const side = ann.p.locator(`${tid('following-side')} ${tid('follow-suggest')}`)
await side.waitFor()
expect(await side.locator(tid('account-row')).count() >= 1, 'the suggestions are beside the list')
await shot(ann.p, 'fm-05-pc')
// following from a suggestion: the row says so, and stays until the next round
const first = side.locator(tid('account-row')).first()
await first.locator(tid('follow-btn')).click()
await ann.p.waitForFunction(([sel]) => /已关注/.test(document.querySelector(sel)?.textContent ?? ''), [`${tid('following-side')} ${tid('follow-suggest')} ${tid('account-row')} ${tid('follow-btn')}`])
step('on a computer the suggestions are beside the list, and one is followed from there')

// ---- put things back ----
for (const [who, post] of [[bob, bobOld], [bob, bobNew]]) await api(who.p, 'DELETE', `/customer/posts/${post.id}`)
await api(admin, 'POST', `/admin/community/plazas/${makati.id}/merge`, { from: [qc] })
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('follow-mix: all good')
})().catch(e => { console.error(e); process.exit(1) })
