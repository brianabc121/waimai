// A fans' group's home and its own posts in a real browser
// (docs/PROFILE_MOMENTS_DESIGN.md §7, third batch; brian 2026-12-20:
// "点击群头像…可以查看…群组的信息和动态…类似微信朋友圈"): the store writes a
// post on 店铺动态 with 发到哪里 → 只发到粉丝群, picks its group and 在群里提醒;
// the list marks it 群专享 with the group. In the group a member sees the
// line "📌 …发了群动态" and taps it: the group's home at that post, gold
// 群专享, with the cover, 进入群聊 · 分享群 · 私聊店铺, the notice and the tabs;
// they like it and comment. The chat's title picture opens the home, "⋯" is
// 群设置. One not in the group cannot open the post, the store's page and the
// plaza do not list it, and the join page shows the public posts and "进群后能看
// 1 条群专享动态". The home on a computer. Then 精华 (§7.5, §9): the desk picks
// Ann's message (设为精华); its 群动态 tab lists it with the posts, 精华 1/200,
// pins the public post, opens a post's comments and writes to the group; Ann
// sees the line under her message and a dot on the group's picture; Cat, new,
// sees the pick on the home (red 精华) after the pinned post; the join page says
// 1 条精华; Ann says no, it leaves the home, and the desk cannot pick it again.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-home.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const call = async (page, method, path, data, headers = {}) =>
  page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers = {}) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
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

// ---- the platform: posts out at once ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0, brand_posts_day: Math.max(rulesBefore.brand_posts_day, 100),
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20), comments: Math.max(rulesBefore.new.comments, 50) },
})
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')

// ---- the store: a public post, a fresh group with a notice ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
const pubText = `本周营业时间照常 e2e${stamp}`
const pub = (await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { body: pubText, media: [], cards: [], plaza: false },
  { 'Idempotency-Key': `gh-pub-${stamp}` })).ids[0]
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const groupName = `群主页 e2e${stamp}`
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name: groupName, speak: 'all', slow_secs: 0, is_default: true,
  intro: '马卡蒂小馆的老朋友都在这。每周五新品群友先尝，群专享券不定时发，订单问题请私聊店铺。' })).id
const group = (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === gid)
await api(owner, 'PATCH', `/merchant/branches/${bid}/groups/${gid}`, { notice: `周五新品试吃，群友先尝 e2e${stamp}`, notice_cards: [] })
step(`the store writes a public post and opens the group ${groupName} with a notice`)

// ---- Ann in the group ----
const phoneSize = { width: 390, height: 844 }
const ann = await customer(phoneSize, `阿安${stamp}`)
await api(ann, 'POST', '/customer/groups/join', { code: group.code, source: 'store' })
await api(ann, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: `周五几点开始呀 e2e${stamp}` })

// ---- 店铺动态 → 写动态 → 发到哪里: this group only, told in the chat ----
const grpText = `周五新品试吃！台式牛肉面，群友先尝 e2e${stamp}`
await owner.goto(BASE + '/merchant/posts')
await owner.click(tid('post-new'))
await owner.waitForSelector(tid('pc-to'))
await owner.fill(tid('pc-text'), grpText)
await owner.check(tid('pc-to-groups'))
expect(await owner.locator(tid('pc-plaza')).count() === 0 && await owner.locator(tid('pc-pin')).count() === 0, 'no plaza and no pin for a group\'s own post')
await owner.locator(`${tid('pc-group')}[data-id="${gid}"] input`).check()
await owner.waitForSelector(tid('pc-room'))
expect((await owner.locator(tid('pc-room')).innerText()).includes('还能发 3 条、提醒 1 次'), 'what the group may still get today')
expect(await owner.locator(tid('pc-ping')).isChecked(), '在群里提醒 on by default')
await owner.locator(`${tid('post-compose')} ${tid('post-group-only')}`).waitFor()
await shot(owner, 'gh-01-compose')
expect((await owner.locator(tid('pc-publish')).innerText()).includes('发到 1 个群'), 'the button says where it goes')
await owner.click(tid('pc-publish'))
await owner.waitForSelector(tid('posts-note'))
const row = owner.locator(`${tid('store-post')}:has-text("${grpText}")`)
await row.waitFor()
expect((await row.locator(tid('post-groups')).innerText()).includes(groupName), 'the list marks it 群专享 with the group')
expect(await row.locator(tid('post-pin')).count() === 0, 'not pinned on the store page')
const gp = Number(await row.getAttribute('data-id'))
step('店铺动态: 发到哪里 → 只发到粉丝群, the group picked, 还能发 3 条、提醒 1 次; the list marks it 群专享 · ' + groupName)

// ---- in the chat: the line, and the home at the post ----
await ann.goto(BASE + `/groups/${gid}`)
const line = ann.locator(`${tid('gm-post')}[data-post="${gp}"]`)
await line.waitFor()
expect((await line.innerText()).includes('发了群动态') && (await line.innerText()).includes('台式牛肉面'), 'the line tells of the post')
await shot(ann, 'gh-02-chat-line')
await line.click()
await ann.waitForURL(u => u.pathname === `/groups/${gid}/home` && u.searchParams.get('post') === String(gp))
const mine = ann.locator(`${tid('gh-posts')} ${tid('post')}[data-id="${gp}"]`)
await mine.waitFor()
await mine.locator(tid('post-group-only')).waitFor()
expect((await ann.locator(tid('gh-name')).innerText()) === groupName, 'the group\'s name')
expect((await ann.locator(tid('gh-notice')).innerText()).includes(`周五新品试吃，群友先尝 e2e${stamp}`), 'the notice')
expect((await ann.locator(tid('gh-intro')).innerText()).includes('老朋友'), 'the intro')
await ann.locator(`${tid('gh-posts')} ${tid('post')}[data-id="${pub}"]`).waitFor()
expect(await ann.locator(`${tid('gh-posts')} ${tid('post')}[data-id="${pub}"] ${tid('post-group-only')}`).count() === 0, 'the public one has no 群专享')
step('in the chat 📌 …发了群动态 opens the home at the post: 群专享, the name, the intro, the notice, the public post too')

// like and comment
await mine.locator(tid('post-like')).click()
await ann.waitForFunction((id) => document.querySelector(`[data-testid=gh-posts] [data-testid=post][data-id="${id}"] [data-testid=post-like]`)?.getAttribute('aria-pressed') === 'true', gp)
const said = `我也要两份 e2e${stamp}`
await api(ann, 'POST', `/posts/${gp}/comments`, { body: said, reply_to: 0 })
await ann.reload()
await mine.locator(`${tid('post-cm')}:has-text("${said}")`).waitFor()
await ann.evaluate(() => window.scrollTo(0, 0))
await shot(ann, 'gh-03-home')
step('Ann likes it and comments; the comment shows under it on the home')

// tabs
await ann.click(tid('gh-tab-photos'))
await ann.waitForSelector(tid('gh-photos'))
await ann.click(tid('gh-tab-shaidan'))
await ann.waitForSelector(tid('gh-shaidan'))
await ann.click(tid('gh-tab-posts'))
// the chat's title: the picture and the name open the home, ⋯ is 群设置
await ann.click(tid('gh-chat'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}`)
await ann.click(tid('gc-ava'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}/home`)
await ann.goBack()
await ann.click(tid('gc-info'))
const settings = ann.locator(tid('gc-info-sheet'))
await settings.waitFor()
expect((await settings.innerText()).includes('群设置'), 'the sheet is 群设置')
await settings.locator(tid('gc-home')).click()
await ann.waitForURL(u => u.pathname === `/groups/${gid}/home`)
step('照片 and 晒单 open; 进入群聊 back to the chat; the title\'s picture opens the home; ⋯ is 群设置 with a way to the home')

// ---- one not in the group ----
const bob = await customer(phoneSize, `小柏${stamp}`)
expect((await call(bob, 'GET', `/posts/${gp}`)).status() === 404, 'Bob cannot open it by its number')
expect((await call(bob, 'POST', `/posts/${gp}/like`, { on: true })).status() === 404, 'nor like it')
const feed = await api(bob, 'GET', '/stores/makati/posts?offset=0')
expect(feed.posts.some(p => p.id === pub) && !feed.posts.some(p => p.id === gp), 'the store page lists the public post only')
const plaza = await api(bob, 'GET', `/plaza/${makati.id}/feed?tab=new&offset=0&far=1`)
expect(!plaza.posts.some(p => p.id === gp), 'not in the plaza')
expect((await call(bob, 'GET', `/customer/groups/${gid}/home`)).status() === 403, 'the home is for members')
await bob.goto(BASE + `/p/${gp}`)
await bob.waitForTimeout(800)
expect(!(await bob.locator('body').innerText()).includes('台式牛肉面'), 'its page says nothing of it')
await bob.goto(BASE + `/g/${group.code}`)
await bob.waitForSelector(tid('gj-preview'))
await bob.locator(`${tid('gj-pv-post')}[data-id="${pub}"]`).waitFor()
expect(await bob.locator(`${tid('gj-pv-post')}[data-id="${gp}"]`).count() === 0, 'the join page has the public posts only')
expect((await bob.locator(tid('gj-lock')).innerText()).includes('进群后能看 1 条群专享动态'), 'and how many of the group\'s own')
await shot(bob, 'gh-04-join')
step('Bob (not in it) cannot open, like or find it (store page, plaza); the join page: the public posts and 进群后能看 1 条群专享动态')

// ---- the home on a computer ----
const pc = await open({ width: 1440, height: 900 })
await pc.context().addCookies(await ann.context().cookies())
await pc.goto(BASE + `/groups/${gid}/home`)
await pc.locator(`${tid('gh-posts')} ${tid('post')}[data-id="${gp}"]`).waitFor()
await shot(pc, 'gh-05-home-pc')
step('the home on a computer')

// ---- 精华: the desk picks Ann's message ----
const annWords = `周五几点开始呀 e2e${stamp}`
await owner.goto(BASE + `/merchant/groups?g=${gid}`)
const annMsg = owner.locator(`${tid('gm')}:has-text("${annWords}")`)
await annMsg.waitFor()
await annMsg.locator('.gm-bub').click()
await owner.click(tid('gd-pick'))
await owner.locator(`${tid('gd-note')}:has-text("已设为精华")`).waitFor()
await annMsg.locator(tid('gm-picked-mark')).waitFor()
step('the desk: 设为精华 on Ann\'s message, marked 精华')

// the desk's 群动态: the pick with the posts, the number, the pin
await owner.click(tid('gd-head-ava'))
const moments = owner.locator(tid('gd-moments'))
await moments.locator(`${tid('gd-mo')}[data-kind="pick"]`).waitFor()
await moments.locator(`${tid('gd-mo')}[data-kind="group"][data-id="${gp}"]`).waitFor()
expect((await moments.locator(tid('gd-mo-picks')).innerText()).includes('精华 1/200'), 'how many picks of how many')
await moments.locator(`${tid('gd-mo')}[data-kind="public"][data-id="${pub}"] ${tid('gd-mo-pin')}`).click()
await moments.locator(`${tid('gd-mo')}[data-kind="public"][data-id="${pub}"][data-pinned]`).waitFor()
await shot(owner, 'gh-06-desk-moments')
// a post's comments open on the posts page; 发群动态 writes to this group
await moments.locator(`${tid('gd-mo')}[data-id="${gp}"] ${tid('gd-mo-comments')}`).click()
await owner.locator(`${tid('post-drawer')} ${tid('drawer-comment')}:has-text("${said}")`).waitFor()
await owner.goto(BASE + `/merchant/groups?g=${gid}`)
await owner.click(tid('gd-head-ava'))
await owner.click(tid('gd-mo-new'))
await owner.waitForURL(u => u.pathname === '/merchant/posts' && u.searchParams.get('group') === String(gid))
expect(await owner.locator(tid('pc-to-groups')).isChecked(), 'to the fans\' groups')
await owner.locator(`${tid('pc-group')}[data-id="${gid}"] input:checked`).waitFor()
step('群动态 on the desk: the pick with the posts, 精华 1/200, the public post pinned; 评论 opens its comments; 发群动态 starts one to this group')

// Ann: the line under her message, the dot on the group's picture
await ann.goto(BASE + `/groups/${gid}`)
const mineMsg = ann.locator(`${tid('gm')}[data-mine]:has-text("${annWords}")`)
await mineMsg.locator(tid('gm-picked')).waitFor()
await ann.locator(tid('gc-home-dot')).waitFor()
await shot(ann, 'gh-07-chat-picked')
step('Ann sees "店铺把你的这条消息设为精华…· 不同意" under her message, and a dot on the group\'s picture')

// Cat, new in the group: the pick on the home after the pinned post
const cat = await customer(phoneSize, `小猫${stamp}`)
await api(cat, 'POST', '/customer/groups/join', { code: group.code, source: 'store' })
await cat.goto(BASE + `/groups/${gid}/home`)
const pickEl = cat.locator(`${tid('gh-posts')} ${tid('gh-pick')}`)
await pickEl.waitFor()
expect((await pickEl.locator(tid('gh-pick-text')).innerText()).includes(annWords), 'the pick is Ann\'s words')
expect((await pickEl.locator(tid('gh-pick-tag')).innerText()) === '精华', 'a red 精华')
expect((await pickEl.locator(tid('gh-pick-by')).innerText()).includes('设为精华 · 来自群聊'), 'who picked it, from the chat')
await cat.locator(`${tid('gh-posts')} > :first-child ${tid('gh-pinned')}`).waitFor()
expect(await cat.locator(`${tid('gh-posts')} > :first-child ${tid('post')}[data-id="${pub}"]`).count() === 1, 'the pinned post first')
await shot(cat, 'gh-08-home-pick')
await bob.goto(BASE + `/g/${group.code}`)
await bob.waitForSelector(tid('gj-lock'))
expect((await bob.locator(tid('gj-lock')).innerText()).includes('1 条群专享动态、1 条精华'), 'the join page tells of the pick')
step('Cat (new) sees the pick on the home after the pinned post: Ann\'s words, 精华, 设为精华 · 来自群聊; the join page: 1 条精华')

// Ann says no: off the home, and never again
await mineMsg.locator(tid('gm-pick-no')).click()
await mineMsg.locator(tid('gm-picked')).waitFor({ state: 'detached' })
await cat.reload()
await cat.locator(`${tid('gh-posts')} ${tid('post')}[data-id="${gp}"]`).waitFor()
expect(await cat.locator(`${tid('gh-posts')} ${tid('gh-pick')}`).count() === 0, 'off the home')
await owner.goto(BASE + `/merchant/groups?g=${gid}`)
await annMsg.waitFor()
expect(await annMsg.locator(tid('gm-picked-mark')).count() === 0, 'no longer marked at the desk')
await annMsg.locator('.gm-bub').click()
await owner.click(tid('gd-pick'))
await owner.locator(`${tid('gd-note')}:has-text("顾客本人不同意")`).waitFor()
step('Ann says 不同意: the pick leaves the home, and the desk may not pick it again')

// ---- put things back ----
await api(owner, 'POST', `/merchant/branches/${bid}/groups/${gid}/dissolve`, {})
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('group home: all good')
})().catch(e => { console.error(e); process.exit(1) })
