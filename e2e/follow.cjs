// 关注 in a real browser (docs/FOLLOW_DESIGN.md, first batch, the pages;
// brian 2026-12-25: "为所有用户/商家新增一个关注功能…广场页面新增一个我的关注
// 的子页面…个人页面可以看到这个账号的关注人数"): somebody not signed in sees a
// person's numbers and is sent to sign in by "关注", and the plaza's first
// channel "关注" asks them to; the old tab's address leads there. Ann follows
// nobody and reads how to; she follows Bob and Cat on their pages (the
// number moves, the button says 已关注) and the store by the star on its
// page, whose 动态 shows 粉丝 · 动态 · 获赞. The channel shows a dot when
// somebody she follows wrote since she last looked; the page has the row of
// faces, the posts by time with "进店" on the store's, Cat's five in a row
// folded after three under "还发了 2 条", "都看完了" at the end, and later the
// line "上次看到这里"; the filters and a face narrow it. Bob follows back: 互相关注. On the lists Ann
// stars Bob (特别关注 filters to him), reads her followers with "新", and
// removes Bob, who follows her no more. In 隐私设置 she closes "允许别人关注我"
// (Bob's button is shut) and opens her lists (Bob reads them; closed again,
// the numbers lead nowhere). She unfollows Cat from the button's menu. 我的关注
// under 我的 lists the store and leads to the lists. On a computer the page
// keeps her numbers beside the posts.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
let wrote = 0
const write = (who, body) => api(who.p, 'POST', '/customer/posts', { body: `${body} e2e${stamp}-${++wrote}`, photos: [], topic: 'ask', order_no: '', items: [], plaza_id: makati.id })
const look = (p) => p.locator(tid('follow-btn')).first()
const number = async (p, id) => (await p.locator(`${tid(id)} b`).innerText()).trim()

// ---- the platform lets customers write in Makati ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, brand_posts_day: Math.max(rulesBefore.brand_posts_day, 100),
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
step(`the platform lets customers write in Makati (#${makati.id})`)

// ---- who writes: the store, Bob twice, Cat five times in a row ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const storeText = `今天的卤肉饭加量不加价 e2e${stamp}`
await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: storeText, media: [], cards: [], plaza: false }, { 'Idempotency-Key': `fo-${stamp}` })
const phoneSize = { width: 390, height: 844 }
const bob = await customer(phoneSize, `阿波${stamp}`)
const cat = await customer(phoneSize, `小猫${stamp}`)
await write(bob, '阿波的第一条')
for (let i = 1; i <= 5; i++) await write(cat, `小猫连着发的第 ${i} 条`)
await write(bob, '阿波的第二条')
step('the store writes a post, Bob two, Cat five in a row')

// ---- not signed in ----
const guest = await open(phoneSize)
await guest.goto(BASE + '/plaza?tab=follow')
await guest.waitForURL(u => u.pathname === '/plaza/following')
await guest.waitForSelector(tid('following-login'))
expect(await guest.locator(tid('plaza-ch-following')).count() === 1, '"关注" is a channel of the plaza')
await shot(guest, 'fo-01-guest')
await guest.goto(BASE + `/u/${bob.handle}`)
await guest.waitForSelector(tid('person-stats'))
expect(await number(guest, 'person-fans') === '0', 'Bob has no followers yet')
expect(await look(guest).getAttribute('data-look') === 'follow', 'a visitor sees "关注"')
await look(guest).click()
await guest.waitForURL(u => u.pathname === '/account/login' && u.searchParams.get('next') === `/u/${bob.handle}`)
step('not signed in: the old tab leads to the channel "关注", which asks to sign in; "关注" on a page leads to signing in and back')

// ---- Ann follows nobody yet ----
const ann = await customer(phoneSize, `阿安${stamp}`)
await ann.p.goto(BASE + '/plaza/following')
await ann.p.waitForSelector(tid('following-empty'))
expect(await ann.p.locator(tid('follow-strip')).count() === 0, 'no faces while following nobody')
await shot(ann.p, 'fo-02-empty')
step('Ann follows nobody: the page says how to, and leads to 动态')

// ---- she follows Bob and Cat on their pages ----
await ann.p.goto(BASE + `/u/${bob.handle}`)
await ann.p.waitForSelector(tid('person-stats'))
await look(ann.p).click()
await ann.p.locator(`${tid('follow-btn')}[data-look=following]`).waitFor()
await ann.p.locator(`${tid('person-fans')} b`, { hasText: /^1$/ }).waitFor()
await shot(ann.p, 'fo-03-followed')
await ann.p.goto(BASE + `/u/${cat.handle}`)
await ann.p.waitForSelector(tid('person-stats'))
await look(ann.p).click()
await ann.p.locator(`${tid('follow-btn')}[data-look=following]`).waitFor()
step('Ann follows Bob and Cat on their pages: 已关注, and their 粉丝 is 1')

// ---- and the store, by the star on its page; its numbers over its posts ----
await ann.p.goto(BASE + '/mall/s/makati')
await ann.p.locator(`${tid('favorite')}[aria-pressed=false]`).click()
await ann.p.locator(`${tid('favorite')}[aria-pressed=true]`).waitFor()
const fav = await api(ann.p, 'GET', '/customer/favorites/makati')
expect(fav.followed === true && fav.followers >= 1, `the store is followed, with its followers: ${JSON.stringify(fav)}`)
expect((await api(guest, 'GET', '/customer/favorites/makati')).followers === fav.followers, 'anyone reads how many follow the store')
await ann.p.locator(tid('tab-feed')).click()
await ann.p.waitForSelector(tid('store-feed-numbers'))
expect(await ann.p.locator(`${tid('store-fans')}`).innerText() === String(fav.followers), 'the store\'s 粉丝 over its posts')
await shot(ann.p, 'fo-04-store')
step(`Ann follows the store by the star on its page; 粉丝 ${fav.followers} · 动态 · 获赞 over its posts`)

// ---- the page "关注": faces, posts by time, the fold, the end ----
await ann.p.goto(BASE + '/plaza/following')
await ann.p.waitForSelector(tid('following-posts'))
const faces = ann.p.locator(tid('follow-face'))
expect(await faces.count() === 3, `three faces: ${await faces.count()}`)
// the posts of this run (the store may have older ones, of other scripts)
const posts = ann.p.locator(`${tid('following-posts')} ${tid('post')}`, { hasText: `e2e${stamp}` })
const shown = (n, more = '') => ann.p.waitForFunction(([mark, n, more]) => {
  const all = [...document.querySelectorAll('[data-testid=following-posts] [data-testid=post]')].map(x => x.textContent)
  return all.filter(x => x.includes(mark)).length === n && (!more || all.every(x => !x.includes(more)))
}, [`e2e${stamp}`, n, more])
// Bob's second, Cat's last three (the first two of the run folded), Bob's
// first, the store's
const folded = ann.p.locator(`${tid('follow-tucked')}[data-n="2"]`, { hasText: cat.name })
await folded.waitFor()
await shown(6)
expect((await posts.first().innerText()).includes('阿波的第二条'), 'the newest first')
const storePost = ann.p.locator(`${tid('following-posts')} ${tid('post')}`, { hasText: storeText })
expect(await storePost.locator(tid('post-enter')).count() === 1, '"进店" on the store\'s post')
await folded.click()
await folded.waitFor({ state: 'detached' })
await shown(8)
// the end of the days: further pages read themselves near the foot
for (let i = 0; i < 20 && !(await ann.p.locator(tid('following-end')).count()); i++) {
  await ann.p.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await ann.p.waitForTimeout(300)
}
await ann.p.waitForSelector(tid('following-end'))
expect(await ann.p.locator(tid('follow-seen-line')).count() === 0, 'no line the first time')
await ann.p.evaluate(() => window.scrollTo(0, 0))
await shot(ann.p, 'fo-05-following')
step('the page 关注: three faces, the posts by time, "进店" on the store\'s, Cat\'s five in a row folded after three, 都看完了')

// ---- filters and a face ----
await ann.p.click(`${tid('follow-filters')} [data-filter=stores]`)
await shown(1, bob.name)
await ann.p.click(`${tid('follow-filters')} [data-filter=people]`)
await shown(5, '马卡蒂小馆')
await ann.p.click(`${tid('follow-filters')} [data-filter=all]`)
await shown(6)
await ann.p.locator(tid('follow-face'), { hasText: bob.name }).click()
await ann.p.waitForSelector(tid('follow-only'))
await shown(2, cat.name)
await shot(ann.p, 'fo-06-only')
await ann.p.click(`${tid('follow-only')} button`)
await ann.p.locator(tid('follow-only')).waitFor({ state: 'detached' })
step('店铺 shows the store\'s post, 人 the people\'s; a face shows only that account\'s, "看全部" goes back')

// ---- somebody writes: the dot on the channel, the line on the page ----
await write(bob, '阿波的第三条')
await ann.p.goto(BASE + '/plaza')
// a plaza with no city chosen asks for one first: closed again, the bar is there either way
await ann.p.waitForSelector(`${tid('plaza')}[data-city], ${tid('plaza-cities')}`)
if (await ann.p.locator(tid('cities-close')).isVisible()) await ann.p.click(tid('cities-close'))
await ann.p.waitForSelector(tid('plaza-follow-dot'))
await shot(ann.p, 'fo-07-dot')
await ann.p.click(tid('plaza-ch-following'))
await ann.p.waitForSelector(tid('follow-seen-line'))
expect((await posts.first().innerText()).includes('阿波的第三条'), 'the new post over the line')
const html = await ann.p.locator(tid('following-posts')).innerHTML()
expect(html.indexOf('阿波的第三条') < html.indexOf('follow-seen-line') && html.indexOf('follow-seen-line') < html.indexOf('阿波的第二条'), 'the line between the new and the read')
expect(await ann.p.locator(tid('plaza-follow-dot')).count() === 0, 'the dot goes once the page is open')
await shot(ann.p, 'fo-08-seen-line')
step('Bob writes again: a dot on the channel 关注; on the page his post is over the line "上次看到这里"')

// ---- Bob follows back ----
await bob.p.goto(BASE + `/u/${ann.handle}`)
await bob.p.waitForSelector(tid('person-stats'))
expect(await look(bob.p).getAttribute('data-look') === 'back', 'Bob is followed by Ann: "回关"')
await look(bob.p).click()
await bob.p.locator(`${tid('follow-btn')}[data-look=mutual]`).waitFor()
step('Bob sees "回关" on Ann\'s page and follows back: 互相关注')

// ---- the lists: the star, the followers, a follower removed ----
await ann.p.goto(BASE + '/plaza/following')
await ann.p.click(tid('follow-list-link'))
await ann.p.waitForURL(u => u.pathname === '/plaza/following/list')
await ann.p.locator(`${tid('follow-tab-people')} small`, { hasText: /^2$/ }).waitFor()
expect((await ann.p.locator(`${tid('follow-tab-stores')} small`).innerText()) === '1' && (await ann.p.locator(`${tid('follow-tab-fans')} small`).innerText()) === '1',
  'the tabs count: 2 people, 1 store, 1 follower')
const bobRow = ann.p.locator(tid('follow-row'), { hasText: bob.name })
expect(await bobRow.locator(tid('follow-btn')).getAttribute('data-look') === 'mutual', 'Bob\'s line says 互相关注')
await bobRow.locator(tid('follow-row-star')).click()
await bobRow.locator(`${tid('follow-row-star')}[aria-pressed=true]`).waitFor()
expect((await ann.p.locator(tid('follow-list-note')).innerText()).includes('只有你能看到'), 'the lists are hers alone to begin with')
await shot(ann.p, 'fo-09-list')
await ann.p.click(tid('follow-tab-stores'))
await ann.p.locator(tid('follow-row'), { hasText: '马卡蒂小馆' }).waitFor()
await ann.p.click(tid('follow-tab-fans'))
const fan = ann.p.locator(tid('follow-row'), { hasText: bob.name })
await fan.locator(tid('follow-row-new')).waitFor()
await shot(ann.p, 'fo-10-fans')
// 特别关注 on the page: only Bob's
await ann.p.goto(BASE + '/plaza/following')
await ann.p.waitForSelector(tid('following-posts'))
expect(await ann.p.locator(`${tid('follow-face')}`).first().innerText().then(s => s.includes(bob.name)), 'the starred face first')
await ann.p.click(`${tid('follow-filters')} [data-filter=starred]`)
await shown(3, cat.name)
step('the lists: 2 people, 1 store, 1 follower with "新"; Bob starred, and 特别关注 shows only his posts')

await ann.p.goto(BASE + '/plaza/following/list?tab=fans')
await fan.locator(tid('follow-row-remove')).click()
await ann.p.waitForSelector(tid('follow-remove-sheet'))
await shot(ann.p, 'fo-11-remove')
await ann.p.click(tid('follow-remove-ok'))
await fan.waitFor({ state: 'detached' })
await ann.p.locator(`${tid('follow-tab-fans')} small`, { hasText: /^0$/ }).waitFor()
await bob.p.reload()
await bob.p.waitForSelector(tid('person-stats'))
expect(await look(bob.p).getAttribute('data-look') === 'back', 'removed, Bob follows Ann no more (and may again)')
step('Ann removes Bob from her followers: he follows her no more, and is not told')

// ---- 隐私设置: nobody new, the lists for others ----
await ann.p.goto(BASE + '/me/privacy')
await ann.p.waitForSelector(tid('privacy-follow'))
expect(await ann.p.isChecked(tid('privacy-follow-ok')) && !(await ann.p.isChecked(tid('privacy-lists'))), 'followed by anyone, the lists her own, to begin with')
await ann.p.uncheck(tid('privacy-follow-ok'))
await ann.p.waitForFunction(async () => (await (await fetch('/api/v1/customer/community/privacy')).json()).follow_ok === false)
await shot(ann.p, 'fo-12-privacy')
await bob.p.reload()
await bob.p.locator(`${tid('follow-btn')}[data-look=closed]`).waitFor()
expect(await look(bob.p).isDisabled(), 'the button is shut')
expect(await bob.p.locator(`a${tid('person-fans')}`).count() === 0, 'her numbers lead nowhere while the lists are hers alone')
// the two taps close together: the first held a little on its way, so it
// would land last and turn the lists back to hers alone were the saves not
// one after the other (PR #822)
await ann.p.route('**/api/v1/customer/community/privacy', async r => {
  if (r.request().method() === 'PUT' && /"lists_public":false/.test(r.request().postData() || '')) await new Promise(z => setTimeout(z, 600))
  await r.fallback()
})
await ann.p.check(tid('privacy-follow-ok'))
await ann.p.check(tid('privacy-lists'))
await ann.p.waitForFunction(async () => { const p = await (await fetch('/api/v1/customer/community/privacy')).json(); return p.follow_ok && p.lists_public })
// past the hold: the earlier tap has landed and turned nothing back
await ann.p.waitForTimeout(800)
await ann.p.unroute('**/api/v1/customer/community/privacy')
expect(await ann.p.evaluate(async () => { const p = await (await fetch('/api/v1/customer/community/privacy')).json(); return p.follow_ok && p.lists_public }), 'both taps kept, though the first landed last')
expect(await ann.p.isChecked(tid('privacy-lists')), 'and the switch stays on')
await bob.p.reload()
await bob.p.locator(`a${tid('person-following')}`).click()
await bob.p.waitForURL(u => u.pathname === `/u/${ann.handle}/follows`)
await bob.p.locator(tid('follow-row'), { hasText: cat.name }).waitFor()
expect(await bob.p.locator(tid('follow-row-star')).count() === 0 && await bob.p.locator(tid('follow-list-note')).count() === 0, 'another\'s list has no star and no note')
await shot(bob.p, 'fo-13-others-list')
await ann.p.goto(BASE + '/plaza/following/list')
await ann.p.locator(`${tid('follow-list-note')}[data-public]`).waitFor()
step('隐私设置: "允许别人关注我" off shuts Bob\'s button; the lists made public, Bob reads whom Ann follows')

// ---- unfollowing from the button's menu ----
await ann.p.goto(BASE + `/u/${cat.handle}`)
await ann.p.waitForSelector(tid('person-stats'))
await look(ann.p).click()
await ann.p.waitForSelector(tid('follow-menu'))
await shot(ann.p, 'fo-14-menu')
await ann.p.click(tid('follow-undo'))
await ann.p.locator(`${tid('follow-btn')}[data-look=follow]`).waitFor()
await ann.p.locator(`${tid('person-fans')} b`, { hasText: /^0$/ }).waitFor()
step('已关注 opens 特别关注 / 取消关注; Ann unfollows Cat, whose 粉丝 is 0 again')

// ---- 我的关注 under 我的 ----
await ann.p.goto(BASE + '/me')
await ann.p.click(tid('me-favorites'))
await ann.p.waitForSelector(tid('fav-store'))
expect(await ann.p.locator(tid('fav-store')).count() === 1, 'the store she follows')
await shot(ann.p, 'fo-15-me')
await ann.p.click(tid('fav-people'))
await ann.p.waitForURL(u => u.pathname === '/plaza/following/list')
step('我的 → 我的关注 lists the store and leads to the people and followers')

// ---- a computer ----
const pc = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', deviceScaleFactor: 2, storageState: await ann.p.context().storageState() }).then(c => c.newPage())
pc.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await pc.goto(BASE + '/plaza/following')
await pc.waitForSelector(tid('following-side'))
await pc.waitForSelector(tid('following-posts'))
expect(await pc.locator(`${tid('following-side')} .nums b`).first().innerText() === '2', 'Ann follows Bob and the store')
expect(await pc.locator(`${tid('follow-filters')}[role=tablist]`).count() === 1, 'the filters in the row under the channels')
await shot(pc, 'fo-16-pc')
await pc.click(tid('following-manage'))
await pc.waitForURL(u => u.pathname === '/plaza/following/list')
await pc.waitForSelector(tid('follow-row'))
await shot(pc, 'fo-17-pc-list')
step('on a computer the page keeps her numbers beside the posts, and 管理 opens the lists')

// ---- put things back ----
await api(ann.p, 'DELETE', '/customer/favorites/makati')
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('follow: all good')
})().catch(e => { console.error(e); process.exit(1) })
