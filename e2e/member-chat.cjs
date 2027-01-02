// 群友私聊 in a real browser (docs/USER_GROUP_DESIGN.md §21): in a group
// customers made, one taps another's picture on a message, 私聊 on the card
// opens the chat with the group the two share on top; three messages go
// before the other answers and the box closes with the reason; the other,
// whose contact she is not, finds it in 陌生消息 (docs/CONTACTS_DESIGN.md §6),
// takes it, has it in 消息 marked 私聊, answers, and the box opens again; a
// message is reported from the chat and the platform's queue shows that
// message only, marked 群友私聊; 屏蔽 stops the other's messages and is
// taken back; 谁都不行 under 谁能主动私聊我 in 隐私设置 leaves
// “TA 关闭了私聊” on the card. Two fans of a store's group write to each other the same way,
// the chat saying which fan group they share.
// Usage: BASE_URL=http://localhost:8080 node e2e/member-chat.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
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
const call = (page, method, path, data) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
const api = async (page, method, path, data) => {
  const r = await call(page, method, path, data)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
// what the server refuses, by its code
const refused = async (page, method, path, data) => {
  const r = await call(page, method, path, data)
  return r.ok() ? '' : (JSON.parse(await r.text()).error?.code ?? String(r.status()))
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a new customer signs in and lands on next
async function customer(next) {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next.split('?')[0])
  return p
}
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `楼下邻居 ${stamp}`
// a customer of the community, with the name others see
async function member(name) {
  const p = await customer('/messages')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return p
}
const say = async (page, text) => {
  await page.fill(tid('deal-input'), text)
  await page.click(tid('deal-send'))
  await page.waitForSelector(`${tid('deal-msg')}[data-mine=true]:has-text("${text}")`)
}

// ---- a group of three; Ben says hello in it ----
const ann = await member('小安'), ben = await member('小贝'), cat = await member('小西')
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
for (const p of [ben, cat]) expect((await api(p, 'POST', '/customer/own-groups/join', { code })).group_id === gid, 'in the group')
await api(ben, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: '大家好，我是小贝' })
await api(cat, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: '我是小西' })

// ---- Ann taps Ben's picture: 私聊 on his card opens the chat ----
await ann.goto(`${BASE}/groups/${gid}`)
const hello = ann.locator(`${tid('gm')}:has-text("大家好，我是小贝")`)
await hello.waitFor()
await hello.locator(tid('gm-who')).click()
const card = ann.locator(tid('person-card'))
await card.locator(tid('pf-chat')).waitFor()
expect((await card.innerText()).includes('同一个群的群友、互相关注的人才能私聊'), 'the card says who may write')
await shot(ann, 'dm-01-card')
await card.locator(tid('pf-chat')).click()
await ann.waitForURL(u => /^\/me\/chats\/\d+$/.test(u.pathname))
const chat = Number(new URL(ann.url()).pathname.split('/').pop())
await ann.waitForSelector(`${tid('dm-name')}:has-text("小贝${stamp}")`)
expect((await ann.innerText(tid('dm-group'))).includes(groupName), 'the group the two share is named')
expect((await ann.innerText(tid('dm-left'))).includes('最多能发 3 条'), 'three before an answer')
await ann.waitForSelector(tid('dm-hello'))
// nothing was sent: Ben's list has no chat yet
expect(!(await api(ben, 'GET', '/customer/inbox')).rows.some(r => r.kind === 'dm'), 'an empty chat is not listed')
step('私聊 on a group mate\'s card opens the chat: the group on top, three messages before an answer, nothing listed for him yet')

// ---- three messages, then the box closes ----
await say(ann, '你好，我是三楼的小安')
expect((await ann.innerText(tid('dm-left'))).includes('还能发 2 条'), 'two left')
await say(ann, '周末团购水果你参加吗')
await say(ann, '微信 annlou88 也可以找我 https://example.com/fruit')
await ann.waitForSelector(`${tid('dm-wait')}[data-why=wait]`)
expect((await ann.innerText(tid('dm-wait'))).includes('已经发了 3 条'), 'why the box is closed')
expect(await ann.locator(tid('deal-input')).count() === 0, 'no box to write in')
expect(await refused(ann, 'POST', `/customer/dms/${chat}/messages`, { body: '在吗', client_id: 'e2e-4th' }) === 'DM_WAIT', 'a fourth is refused')
await shot(ann, 'dm-02-wait')
step('three messages go, a contact and a link among them; the box closes saying to wait for the answer, a fourth refused')

// ---- Ben finds it in 消息 and answers ----
await ben.goto(BASE + '/messages')
await ben.click(tid('inbox-strangers'))
const asks = ben.locator(`${tid('stranger-row')}[data-id="${chat}"]`)
await asks.waitFor()
const said = await asks.innerText()
expect(said.includes(`小安${stamp}`) && said.includes(groupName) && /(^|\n)3$/.test(said.trim()), 'who, the group of both, three unread: ' + said)
await shot(ben, 'dm-03-stranger')
await asks.click()
await ben.waitForURL(u => u.pathname === `/me/chats/${chat}`)
await ben.click(tid('dm-stranger-take'))
await ben.waitForSelector(tid('deal-input'))
await ben.goto(BASE + '/messages')
const row = ben.locator(`${tid('dm-row')}[data-id="${chat}"]`)
await row.waitFor()
expect((await row.innerText()).includes(`小安${stamp}`) && (await row.innerText()).includes('私聊'), 'the row: who, and that it is a private chat')
await row.click()
await ben.waitForURL(u => u.pathname === `/me/chats/${chat}`)
await ben.waitForSelector(`${tid('deal-msg')}[data-mine=false]:has-text("周末团购水果")`)
expect(await ben.locator(tid('dm-left')).count() === 0 && await ben.locator(tid('dm-wait')).count() === 0, 'the one written to answers freely')
await say(ben, '参加，算我一份')
// Ann's page hears it: the box is back
await ann.waitForSelector(`${tid('deal-msg')}[data-mine=false]:has-text("参加，算我一份")`)
await ann.waitForSelector(tid('deal-input'))
expect(await ann.locator(tid('dm-wait')).count() === 0 && await ann.locator(tid('dm-left')).count() === 0, 'no limit once answered')
await say(ann, '好，周六上午到')
await shot(ann, 'dm-04-talking')
step('he finds it in 陌生消息 with 3 unread, takes it, has it in 消息 marked 私聊 and answers; her box opens again with no limit')

// ---- a message reported from the chat: the platform sees that one only ----
const theirs = ben.locator(`${tid('deal-msg')}[data-mine=false]:has-text("annlou88")`)
await theirs.locator(tid('deal-report')).click()
await ben.waitForSelector(tid('job-report'))
await ben.click('[data-reason=harass]')
await ben.fill(tid('job-report-note'), '一直发联系方式')
// one address sends three reports a minute, and the scripts before this one share it
for (let i = 0; ; i++) {
  await ben.click(tid('job-report-send'))
  if (await ben.waitForSelector(tid('job-report'), { state: 'detached', timeout: 7000 }).then(() => true, () => false)) break
  if (i >= 8) throw new Error('the report did not go')
}
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
// the case of that message: the queue's cases about conversations, each read as the page reads it
let mine = null
for (const c of (await api(admin, 'GET', '/admin/community/queue?status=open&kind=deal')).cases) {
  const d = await api(admin, 'GET', `/admin/community/cases/${c.id}`)
  if (d.content?.dm && d.content.body.includes('annlou88')) { mine = d; break }
}
expect(mine, 'the case is in the queue')
expect(mine.content.thread.length === 1 && mine.content.thread[0].body.includes('annlou88'), 'the platform reads the reported message only')
await admin.goto(`${BASE}/admin/community?case=${mine.id}`)
await admin.waitForSelector(tid('cyq-dm'))
expect((await admin.innerText(tid('cyq-dm'))).includes('群友私聊'), 'marked a private chat')
expect((await admin.innerText(tid('cyq-thread'))).includes('被举报的人') && !(await admin.innerText(tid('cyq-thread'))).includes('周末团购水果'), 'nothing else of the chat')
await shot(admin, 'dm-05-admin')
step('a message reported from the chat reaches the platform\'s queue marked 群友私聊, with that message alone')

// ---- 屏蔽 and back ----
await ben.click(tid('deal-block'))
await ben.waitForSelector(`${tid('deal')} .banner:has-text("你已屏蔽对方")`)
expect(await refused(ann, 'POST', `/customer/dms/${chat}/messages`, { body: '还在吗', client_id: 'e2e-blocked' }) !== '', 'the blocked one cannot write')
await ann.reload()
await ann.waitForSelector(`${tid('deal')} .banner:has-text("对方已不再接收你的消息")`)
expect(await ann.locator(tid('deal-input')).count() === 0, 'no box for the blocked one')
await ben.click(tid('deal-block'))
await ben.waitForSelector(tid('deal-input'))
step('屏蔽 stops her messages and tells her so; taken back, the two write again')

// ---- 谁能主动私聊我: 谁都不行: the card says so ----
await cat.goto(BASE + '/me/privacy')
await cat.waitForSelector(tid('privacy-dm'))
expect(await cat.isChecked(tid('privacy-dm-mates')), 'group mates and contacts to begin with')
await cat.check(tid('privacy-dm-none'))
await cat.waitForSelector(tid('privacy-saved'))
await ann.goto(`${BASE}/groups/${gid}`)
const hers = ann.locator(`${tid('gm')}:has-text("我是小西")`)
await hers.waitFor()
await hers.locator(tid('gm-who')).click()
await ann.locator(`${tid('person-card')} ${tid('pf-chat-off')}`).waitFor()
expect(await ann.locator(`${tid('person-card')} ${tid('pf-chat')}`).count() === 0, 'no 私聊 on her card')
const catHandle = (await api(cat, 'GET', '/customer/community')).handle
expect(await refused(ann, 'POST', '/customer/dms', { handle: catHandle }) === 'DM_OFF', 'and none begun by the address')
await shot(ann, 'dm-06-off')
step('谁都不行 under 谁能主动私聊我 in 隐私设置: her card says TA 关闭了私聊 and no chat begins')

// ---- two fans of a store's group ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
const bid = (await api(desk, 'GET', '/stores/makati')).branch.id
const fanName = `老顾客群 ${stamp}`
let fan
try {
  fan = (await api(desk, 'POST', `/merchant/branches/${bid}/groups`, { name: fanName, speak: 'all', slow_secs: 0, is_default: false })).id
} catch (e) {
  // as many groups as the brand may have: one it has does as well
  expect(/GROUP_LIMIT/.test(String(e)), String(e))
  fan = (await api(desk, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active').sort((a, b) => b.id - a.id)[0].id
}
const fanGroup = (await api(desk, 'GET', `/merchant/branches/${bid}/groups`)).groups.find(g => g.id === fan)
const dan = await member('小丁'), eve = await member('小伊')
for (const p of [dan, eve]) await api(p, 'POST', '/customer/groups/join', { code: fanGroup.code, source: 'store' })
const eveHandle = (await api(eve, 'GET', '/customer/community')).handle
const fanChat = (await api(dan, 'POST', '/customer/dms', { handle: eveHandle })).id
await dan.goto(`${BASE}/me/chats/${fanChat}`)
await dan.waitForSelector(`${tid('dm-name')}:has-text("小伊${stamp}")`)
const shared = await dan.innerText(tid('dm-group'))
expect(shared.includes('粉丝群') && shared.includes(fanGroup.name), 'the fan group the two share: ' + shared)
await say(dan, '你也常来这家吗')
await eve.goto(BASE + '/messages')
await eve.click(tid('inbox-strangers'))
await eve.click(`${tid('stranger-row')}[data-id="${fanChat}"]`)
await eve.waitForSelector(`${tid('deal-msg')}[data-mine=false]:has-text("你也常来这家吗")`)
await eve.click(tid('dm-stranger-take'))
await say(eve, '每周都来')
await dan.waitForSelector(`${tid('deal-msg')}[data-mine=false]:has-text("每周都来")`)
// one who is in no group with her cannot begin
expect(await refused(ann, 'POST', '/customer/dms', { handle: eveHandle }) === 'DM_NO_GROUP', 'not a group mate, no chat')
await shot(dan, 'dm-07-fans')
step('two fans of a store\'s group write to each other, the chat naming the fan group; someone in no group with them cannot')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
console.log('member chat: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
