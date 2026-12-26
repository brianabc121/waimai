// Tapping a picture in a real browser (docs/PROFILE_MOMENTS_DESIGN.md, first
// batch; brian 2026-12-20: "点击用户头像，点击群头像。可以查看用户的信息和动态
// …类似微信朋友圈"): a customer sets a cover and a line about themselves on
// 我的资料 and writes two posts; in the fans' group another customer taps
// their picture: a card with the name, the line, the last posts as squares,
// "不看 TA 的消息", 举报, 拉黑 and 私聊 (group mates write to each other,
// docs/USER_GROUP_DESIGN.md §21; e2e/member-chat.cjs); "看 TA 的主页"
// opens the page as an album with the cover; the store's picture in the
// group opens the store's card (open, rating, its posts, "你在群里",
// 进店点单); in the chat with the store the title's picture opens the same
// card without "私聊店铺", and the conversation's information lists the
// store's posts; the platform's support opens the official card; one's own
// card leads to editing. The page on a computer.
// Usage: BASE_URL=http://localhost:8080 node e2e/profile-card.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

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
const api = async (page, method, path, data, headers = {}) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a picture drawn in the page, different every run (the same picture twice
// in a day reads as copying)
async function picture(page, type, seed) {
  const b64 = await page.evaluate(([type, seed]) => {
    const c = document.createElement('canvas'); c.width = 600; c.height = 450
    const g = c.getContext('2d'); g.fillStyle = '#8a1f1f'; g.fillRect(0, 0, 600, 450)
    for (let i = 0; i < 14; i++) { g.fillStyle = `hsl(${(seed * 37 + i * 53) % 360} 70% 60%)`; g.fillRect((seed * 13 + i * 71) % 520, (seed * 7 + i * 97) % 380, 80, 70) }
    return c.toDataURL(type, 0.85).split(',')[1]
  }, [type, seed])
  return Buffer.from(b64, 'base64')
}
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL('**/me')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}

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

// ---- the store: a post and a fresh fans' group ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: `本周新品 卤肉饭加量 e2e${stamp}`, media: [], cards: [], plaza: false },
  { 'Idempotency-Key': `pf-${stamp}` })
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const groupName = `头像群 e2e${stamp}`
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name: groupName, speak: 'all', slow_secs: 0, is_default: true })).id
const code = (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === gid).code
step(`the store writes a post and opens the group ${groupName}`)

// ---- Ann: the cover and the line on 我的资料, two posts, a word in the group ----
const phoneSize = { width: 390, height: 844 }
const annName = `阿安${stamp}`
const ann = await customer(phoneSize, annName)
const handle = (await api(ann, 'GET', '/customer/community')).handle
await ann.goto(BASE + '/me/profile')
await ann.waitForSelector(tid('profile-bio'))
const line = `爱吃卤肉饭 e2e${stamp % 1000}`
await ann.fill(tid('profile-bio'), line)
await ann.click(tid('profile-bio-save'))
await ann.waitForFunction((l) => document.querySelector('[data-testid=profile-bio-save]')?.disabled && document.querySelector('[data-testid=profile-bio]')?.value === l, line)
await ann.locator(tid('profile-cover-file')).setInputFiles({ name: 'cover.png', mimeType: 'image/png', buffer: await picture(ann, 'image/png', stamp) })
await ann.waitForSelector(`${tid('crop-stage')}.ready`)
await ann.click(tid('crop-save'))
await ann.waitForSelector(tid('profile-cover-img'))
expect(!(await ann.locator(tid('look-error')).count()), 'no error saving the cover')
const me = await api(ann, 'GET', '/customer/community')
expect(me.bio === line && /^\/api\/v1\/images\//.test(me.cover) && me.bio_left === 2, `the line and the cover are kept: ${JSON.stringify({ bio: me.bio, cover: me.cover, left: me.bio_left })}`)
await shot(ann, 'pf-01-my-profile')
step('Ann sets a cover (cropped 3:2) and a line on 我的资料; two more changes of the line this week')

const jpeg = await picture(ann, 'image/jpeg', stamp + 1)
const photo = await api(ann, 'POST', '/customer/post-photos?w=600&h=450', jpeg, { 'Content-Type': 'application/octet-stream' })
const p1 = await api(ann, 'POST', '/customer/posts', { body: `今天的午饭 e2e${stamp}`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, at: null })
const p2 = await api(ann, 'POST', '/customer/posts', { body: `带图的一条 e2e${stamp}`, photos: [photo], topic: 'show', order_no: '', items: [], plaza_id: makati.id, at: null })
for (const id of [p1.id, p2.id]) expect((await api(ann, 'GET', `/posts/${id}`)).status === 'published', `post ${id} is out`)
await api(ann, 'POST', '/customer/groups/join', { code, source: 'store' })
await api(ann, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: `大家好 e2e${stamp}` })
await api(owner, 'POST', `/merchant/branches/${bid}/groups/${gid}/messages`, { kind: 'text', body: `欢迎各位 e2e${stamp}` })
step('Ann writes two posts (one with a picture) and says hello in the group; the store says welcome')

// ---- Bob taps Ann's picture in the group ----
const bob = await customer(phoneSize, `小柏${stamp}`)
await api(bob, 'POST', '/customer/groups/join', { code, source: 'store' })
await bob.goto(BASE + `/groups/${gid}`)
const annMsg = bob.locator(`.gm:has-text("大家好 e2e${stamp}")`)
await annMsg.waitFor()
await annMsg.locator(tid('gm-who')).click()
const card = bob.locator(tid('person-card'))
await card.waitFor()
await card.locator(`${tid('pf-name')}:has-text("${annName}")`).waitFor()
await card.locator(`${tid('pf-thumb')}[data-t=image]`).waitFor()
expect((await card.locator(tid('pf-bio')).innerText()).includes(line), 'the card has the line')
expect(await card.locator(tid('pf-thumb')).count() === 2, 'two posts as squares')
expect((await card.locator(tid('pf-sub')).innerText()).includes('粉丝群群友'), 'a member of the group')
for (const id of ['pf-page', 'pf-hide', 'pf-report', 'pf-block']) expect(await card.locator(tid(id)).count() === 1, `${id} on the card`)
expect(await card.locator(tid('pf-chat')).count() === 1 && (await card.innerText()).includes('同一个群的群友、互相关注的人才能私聊'), '私聊 for a group mate, and it says who may write')
await shot(bob, 'pf-02-person-card')
step('in the group, Ann\'s picture opens her card: the name, the line, two posts as squares, 不看 TA 的消息 · 举报 · 拉黑, 私聊 for a group mate')

// the name opens it too; "看 TA 的主页" opens the album
await bob.click(tid('pf-close'))
await card.waitFor({ state: 'detached' })
await annMsg.locator(tid('gm-who-name')).click()
await card.waitFor()
await card.locator(tid('pf-page')).click()
await bob.waitForURL(u => u.pathname === `/u/${handle}`)
await bob.waitForSelector(`${tid('person-cover')} img`)
expect((await bob.locator(tid('person-bio')).innerText()).includes(line), 'the page has the line')
await bob.locator(`${tid('person-grid')} ${tid('person-post')}`).nth(1).waitFor()
expect(await bob.locator(`${tid('person-grid')} .mo-day`).count() === 1, 'one day: today')
expect((await bob.locator(`${tid('person-grid')} .mo-day`).first().innerText()).includes('今天'), 'the day reads 今天')
await shot(bob, 'pf-03-person-page')
await bob.locator(`${tid('person-post')}[data-id="${p2.id}"]`).click()
await bob.waitForURL(u => u.pathname === `/p/${p2.id}`)
step('"看 TA 的主页" opens her page as an album under her cover; a post opens from it')

// the store's picture in the group: its card
await bob.goto(BASE + `/groups/${gid}`)
const storeMsg = bob.locator(`.gm:has-text("欢迎各位 e2e${stamp}")`)
await storeMsg.waitFor()
await storeMsg.locator(tid('gm-who')).click()
const store = bob.locator(tid('store-card'))
await store.waitFor()
await store.locator(`${tid('pf-group')}[data-in="1"]`).waitFor()
await store.locator(`${tid('pf-store-strip')} ${tid('pf-thumb')}`).first().waitFor()
for (const id of ['pf-order', 'pf-dm']) expect(await store.locator(tid(id)).count() === 1, `${id} on the store's card`)
await shot(bob, 'pf-04-store-card')
await store.locator(tid('pf-order')).click()
await bob.waitForURL(u => u.pathname.startsWith('/mall/s/makati') || u.pathname.startsWith('/s/makati'))
step('the store\'s picture in the group opens its card: its posts, 你在群里, 进店点单 to the store')

// ---- the chat with the store: the title's picture ----
await bob.goto(BASE + '/chat/makati')
await bob.fill(tid('chat-input'), `你好 e2e${stamp}`)
await bob.click(tid('chat-send'))
await bob.waitForSelector(`${tid('chat-msg')}:has-text("你好 e2e${stamp}")`)
// opened again, the title leads to the conversation's information
await bob.reload()
await bob.waitForSelector(`${tid('chat-msg')}:has-text("你好 e2e${stamp}")`)
await bob.click(tid('chat-ava'))
await store.waitFor()
await store.locator(tid('pf-order')).waitFor()
expect(await store.locator(tid('pf-dm')).count() === 0, 'no 私聊店铺 in the chat with the store')
await bob.click(tid('pf-close'))
await store.waitFor({ state: 'detached' })
// the message may still be on its way when the page is opened again (it waits in the outbox and the
// conversation is made when it gets there): the title leads to the information once the page knows it
await bob.waitForSelector(`${tid('chat-who')}[href*="/messages/about/store/"]`)
await bob.click(tid('chat-who'))
await bob.waitForURL(u => u.pathname.startsWith('/messages/about/store/'))
await bob.waitForSelector(tid('about-feed'))
await shot(bob, 'pf-05-about-feed')
step('in the chat with the store the title\'s picture opens its card (no 私聊店铺); the information lists the store\'s posts')

// ---- the platform's support: the official card ----
await bob.goto(BASE + '/me/support/chat')
await bob.click(tid('chat-ava'))
const official = bob.locator(tid('official-card'))
await official.waitFor()
await official.locator(tid('pf-official-tip')).waitFor()
await shot(bob, 'pf-06-official-card')
await official.locator(tid('pf-news')).click()
await bob.waitForURL(u => u.pathname.startsWith('/news'))
step('support\'s picture opens the official card: never asks for a password, notices and news, no posts')

// ---- Ann's own card: to editing and privacy ----
await ann.goto(BASE + `/groups/${gid}`)
await api(bob, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: `我是小柏 e2e${stamp}` })
const bobMsg = ann.locator(`.gm:has-text("我是小柏 e2e${stamp}")`)
await bobMsg.waitFor()
await bobMsg.locator(tid('gm-who')).click()
// the sheet opens before the card is read: wait for the empty strip itself
await ann.locator(`${tid('person-card')} .pf-none`).waitFor()
expect((await ann.locator(tid('person-card')).innerText()).includes('还没有动态'), 'Bob has no posts yet')
await ann.click(tid('pf-close'))
await ann.goto(BASE + `/u/${handle}`)
await ann.waitForSelector(tid('person-edit'))
await ann.click(tid('person-edit'))
await ann.waitForURL(u => u.pathname === '/me/profile')
step('Bob\'s card says he has no posts yet; Ann\'s own page leads to 编辑资料')

// ---- the page on a computer ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + `/u/${handle}`)
await pc.waitForSelector(`${tid('person-cover')} img`)
await pc.locator(`${tid('person-grid')} ${tid('person-post')}`).nth(1).waitFor()
expect(await pc.locator(tid('person-back')).count() === 1, '"返回广场" on a computer')
await shot(pc, 'pf-07-person-pc')
step('on a computer the page keeps its card on the left, the album on the right')

// ---- put things back ----
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min, phone_prefix: phBefore.phone_prefix })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, open: makati.open, names: makati.names ?? {} })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('profile cards: all good')
})().catch(e => { console.error(e); process.exit(1) })
