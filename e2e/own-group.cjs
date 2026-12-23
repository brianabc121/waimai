// 顾客自己建群 in a real browser (docs/USER_GROUP_DESIGN.md, 第一批上): a new
// customer makes a group from 消息's “+” (the community's first words and
// what an owner answers for asked once), lands on the invitation with its
// link and QR; a friend opens the link, signs in and is in without a second
// tap; they talk, @ each other and @所有人; with 进群要审批 on a third asks
// with a line by the friend's own link and the owner lets them in from the
// bar over the chat; the owner makes the friend an admin, who deletes a
// message; a member is muted, let speak again, then removed and blocked and
// cannot come back; the links are reset and the old one says nothing of the
// group; the group is handed over, the old owner leaves and the new one
// closes it.
// Usage: BASE_URL=http://localhost:8080 node e2e/own-group.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync, statSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const refuseNext = new Set()
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, acceptDownloads: true })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  // every question is answered yes, but one a step asks to refuse (leaving the site)
  page.on('dialog', d => refuseNext.delete(page) ? d.dismiss() : d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a new customer, signed in from the login page they are on
async function signIn(p) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
}
async function say(p, words) {
  await p.fill(tid('gc-input'), words)
  await p.click(tid('gc-send'))
  await p.waitForSelector(`${tid('gm')}[data-mine]:has-text("${words}")`)
}
// the first words in any group: the community's age and rules, then the words go
async function sayFirst(p, words) {
  await p.fill(tid('gc-input'), words)
  await p.click(tid('gc-send'))
  await p.waitForSelector(tid('community-gate'))
  await p.check(tid('gate-age'))
  await p.check(tid('gate-rules'))
  await p.click(tid('gate-ok'))
  await p.waitForSelector(`${tid('gm')}[data-mine]:has-text("${words}")`)
}
const sees = (p, words) => p.waitForSelector(`${tid('gm')}:has-text("${words}")`, { timeout: 40000 })
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `周末饭搭子 ${stamp}`

// ---- 小安 makes a group from 消息's “+” ----
const ann = await open()
await ann.goto(BASE + `/account/login?next=${encodeURIComponent('/messages')}`)
await signIn(ann)
await ann.waitForURL(u => u.pathname === '/messages')
await ann.click(tid('inbox-plus'))
await ann.waitForSelector(tid('inbox-plus-menu'))
await shot(ann, 'ug-01-plus')
await ann.click(tid('inbox-new-group'))
await ann.waitForURL(u => u.pathname === '/groups/new')
await ann.waitForSelector(tid('ug-new'))
expect((await ann.innerText(tid('ug-new-size'))).includes('20'), 'a new account is told its group holds 20')
await ann.fill(tid('ug-name'), groupName)
await ann.fill(tid('ug-intro'), '周末一起找好吃的')
// the community's first words, once
await ann.click(tid('ug-create'))
await ann.waitForSelector(tid('community-gate'))
await ann.check(tid('gate-age'))
await ann.check(tid('gate-rules'))
await ann.fill(tid('gate-name'), `小安${stamp}`)
await ann.click(tid('gate-ok'))
await ann.waitForSelector(tid('community-gate'), { state: 'detached' })
// what an owner answers for, once
await ann.click(tid('ug-create'))
await ann.waitForSelector(tid('ug-notes'))
await shot(ann, 'ug-02-notes')
await ann.click(tid('ug-notes-ok'))
await ann.waitForURL(u => /^\/groups\/\d+\/invite$/.test(u.pathname))
const gid = Number(new URL(ann.url()).pathname.split('/')[2])
await ann.waitForSelector(tid('ug-inv-new'))
await ann.waitForSelector(tid('ug-inv-qr'))
const code = await ann.getAttribute(tid('ug-invite'), 'data-code')
expect(/^[a-z0-9]{8,}$/.test(code || ''), `the invitation's code: ${code}`)
expect(await ann.getAttribute(tid('ug-invite'), 'data-link') === `${BASE}/j/${code}`, 'the card leads to /j/<code>')
expect((await ann.innerText(tid('ug-inv-until'))).includes('有效'), 'the link says until when it works')
const [card] = await Promise.all([ann.waitForEvent('download'), ann.click(tid('ug-inv-save'))])
expect(statSync(await card.path()).size > 5000, 'the invitation saved as a picture')
await shot(ann, 'ug-03-invite')
step(`a new customer makes “${groupName}” from 消息's “+”: the community's first words and 群主须知 asked once, then the invitation with its QR and link /j/${code}, saved as a picture`)

// ---- 小贝 opens the link, signs in, is in ----
const ben = await open()
await ben.goto(`${BASE}/j/${code}`)
await ben.waitForSelector(`${tid('ugj-name')}:has-text("${groupName}")`)
expect((await ben.innerText(tid('ugj-line'))).includes('建群不到 1 天'), 'a day-old group says so')
expect((await ben.innerText(tid('ugj-inviter'))).includes(`小安${stamp}`), 'who invites')
expect((await ben.getAttribute(tid('ugj-warn'), 'class')).includes('red'), 'the warning of a new group is red')
expect((await ben.innerText(tid('ugj-join'))).includes('登录后加入'), 'signing in first')
await shot(ben, 'ug-04-join')
await ben.click(tid('ugj-join'))
await signIn(ben)
await ben.waitForURL(u => u.pathname === `/groups/${gid}`)
await ben.waitForSelector(tid('gc-own-tip'))
await ben.waitForSelector(`${tid('gm-sys')}[data-type=join]`)
// a name of his own in this group
await ben.click(tid('gc-info'))
await ben.waitForURL(u => u.pathname === `/groups/${gid}/settings`)
await ben.waitForSelector(`${tid('ug-settings')}[data-role=member]`)
await ben.click(tid('ugs-nick'))
await ben.fill(tid('ugs-nick-in'), '小贝')
await ben.click(tid('ugs-nick-save'))
await ben.waitForSelector(`${tid('ugs-nick')}:has-text("小贝")`)
expect(await ben.locator(tid('ugs-keep')).count() === 0 && await ben.locator(tid('ugs-dissolve')).count() === 0, 'a member has nothing to manage')
await ben.goto(`${BASE}/groups/${gid}`)
await sayFirst(ben, '大家好，我是小贝')
step('a friend opening the link sees the group (new, who invites, a red warning), taps 登录后加入 and, signed in, is in without a second tap; names himself 小贝 in this group and, the community\'s age and rules ticked, says hello')

// ---- they talk: @ one, @ everyone ----
await ann.goto(`${BASE}/groups/${gid}`)
await sees(ann, '大家好，我是小贝')
await ann.waitForSelector(`${tid('gm')}:has-text("大家好，我是小贝") ${tid('gm-who-name')}:has-text("小贝")`)
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-at'))
await ann.waitForSelector(tid('gc-at-sheet'))
await shot(ann, 'ug-05-at')
await ann.click(`${tid('gc-at-one')}:has-text("小贝")`)
await ann.waitForSelector(`${tid('gc-at-chip')}:has-text("小贝")`)
await say(ann, '周六中午吃什么')
await ben.waitForSelector(`${tid('gm')}:has-text("周六中午吃什么") .gm-at:has-text("小贝")`, { timeout: 40000 })
await ben.waitForSelector(`${tid('gm')}:has-text("周六中午吃什么") ${tid('gm-role')}`)
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-at'))
await ann.click(tid('gc-at-all'))
await say(ann, '周六 12 点老地方见')
await ben.waitForSelector(`${tid('gm')}:has-text("周六 12 点老地方见") ${tid('gm-at-all')}`, { timeout: 40000 })
// brian 2026-12-23: a customers' group lets links and contacts through; a link is tapped and asks before leaving the site
await say(ben, '加我微信 hema_ben88，电话 09171234567，店在 https://example.com/menu。')
const link = ben.locator(`${tid('gm')}[data-mine] ${tid('gm-link')}`)
expect((await link.innerText()) === 'https://example.com/menu', `the address is a link, without the full stop: ${await link.innerText()}`)
refuseNext.add(ben)
const [asked] = await Promise.all([ben.waitForEvent('dialog'), link.click({ noWaitAfter: true })])
expect(asked.message().includes('example.com'), 'tapping a link asks before leaving the site')
await sees(ann, 'hema_ben88')
await shot(ben, 'ug-06-chat')
step('the owner sees 小贝, @s him from the “+” and then @所有人; he sees both, and 群主 beside her name; his WeChat id, phone number and a web address go through, the address a link that asks before leaving the site')

// ---- 进群要审批: 小西 asks by 小贝's own link ----
await ann.click(tid('gc-info'))
await ann.waitForSelector(`${tid('ug-settings')}[data-role=owner]`)
await shot(ann, 'ug-07-settings')
await ann.click(tid('ugs-invite'))
await ann.waitForSelector(tid('ug-link-set'))
await ann.check(tid('ug-approval'))
await ann.waitForSelector(`${tid('ug-approval')}:checked:not(:disabled)`)
await ben.goto(`${BASE}/groups/${gid}/invite`)
await ben.waitForSelector(tid('ug-inv-qr'))
const benCode = await ben.getAttribute(tid('ug-invite'), 'data-code')
expect(benCode && benCode !== code, `a member has a link of his own: ${benCode}`)
expect(await ben.locator(tid('ug-link-set')).count() === 0, 'a member does not set the links')

const cat = await open()
await cat.goto(BASE + `/account/login?next=${encodeURIComponent('/j/' + benCode)}`)
await signIn(cat)
await cat.waitForURL(u => u.pathname === `/j/${benCode}`)
await api(cat, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小西${stamp}`, age_min: 0 })
await cat.waitForSelector(tid('ugj-note'))
expect((await cat.innerText(tid('ugj-inviter'))).includes('小贝'), 'the friend invites')
await cat.fill(tid('ugj-note'), '我是小贝的同事')
expect((await cat.innerText(tid('ugj-join'))).includes('申请加入'), 'asking, not joining')
await cat.click(tid('ugj-join'))
await cat.waitForSelector(tid('ugj-pending'))
await shot(cat, 'ug-08-asked')

await ann.goto(`${BASE}/messages`)
await ann.waitForSelector(`${tid('group-row')}:has-text("${groupName}") ${tid('group-row-requests')}`)
await shot(ann, 'ug-09-inbox')
await ann.click(`${tid('group-row')}:has-text("${groupName}")`)
await ann.click(tid('gc-requests'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}/requests`)
await ann.waitForSelector(`${tid('ugr-one')}:has-text("小西${stamp}")`)
expect((await ann.innerText(tid('ugr-note'))).includes('我是小贝的同事'), 'the line they wrote')
expect((await ann.innerText(tid('ugr-one'))).includes('小贝 邀请'), 'whose link they came by')
expect(await ann.locator(tid('ugr-new')).count() === 1, 'a new account is marked')
await shot(ann, 'ug-10-requests')
await ann.click(tid('ugr-yes'))
await ann.waitForSelector(tid('ugr-none'))
await cat.reload()
await cat.click(tid('ugj-open'))
await cat.waitForURL(u => u.pathname === `/groups/${gid}`)
await say(cat, '谢谢通过')
step('with 进群要审批 on, a third customer asks with a line by 小贝\'s own link; the owner\'s list says [1 人申请], the bar over the chat opens the request (the line, whose link, 新账号) and 同意 lets them in')

// ---- an admin deletes a message; a member muted and let speak again ----
await ann.goto(`${BASE}/groups/${gid}/members`)
await ann.waitForSelector(`${tid('ug-members')}[data-role=owner]`)
expect(await ann.locator(tid('ugm-row')).count() === 3, 'three in the group')
const row = (name) => `${tid('ugm-row')}:has-text("${name}")`
await ann.click(`${row('小贝')} ${tid('ugm-more')}`)
await ann.waitForSelector(tid('ugm-sheet'))
await shot(ann, 'ug-11-member')
await ann.click(tid('ugm-role'))
await ann.waitForSelector(`${row('小贝')}[data-role=admin]`)
await ben.goto(`${BASE}/groups/${gid}`)
const theirs = ben.locator(`${tid('gm')}:has-text("谢谢通过")`)
await theirs.waitFor({ timeout: 40000 })
await theirs.locator('.gm-bub').click()
await ben.click(tid('gc-del'))
await ben.waitForSelector(`${tid('gm-deleted')}[data-by=admin]`)
await cat.waitForSelector(`${tid('gm-deleted')}[data-by=admin]:has-text("群主或管理员删除")`, { timeout: 40000 })
await ann.click(`${row('小西')} ${tid('ugm-more')}`)
await ann.click(tid('ugm-mute'))
await ann.click(`${tid('ugm-mute-for')}[data-minutes="60"]`)
await ann.waitForSelector(`${row('小西')}[data-muted]`)
await cat.reload()
await cat.waitForSelector(tid('gc-closed'))
expect(await cat.locator(tid('gc-input')).count() === 0, 'muted: nothing to type in')
await ann.click(`${row('小西')} ${tid('ugm-more')}`)
await ann.click(tid('ugm-unmute'))
await ann.waitForSelector(`${row('小西')}:not([data-muted])`)
await cat.reload()
await cat.waitForSelector(tid('gc-input'))
step('the owner makes 小贝 an admin, who deletes 小西\'s message (消息已被群主或管理员删除); 小西 muted for an hour has nothing to type in, then speaks again')

// ---- removed and blocked; the links reset ----
await ann.click(`${row('小西')} ${tid('ugm-more')}`)
await ann.click(tid('ugm-ban-btn'))
await ann.waitForSelector(`${tid('ugm-ban')}:has-text("小西${stamp}")`)
expect(await ann.locator(tid('ugm-row')).count() === 2, 'two left')
await cat.goto(`${BASE}/j/${benCode}`)
await cat.waitForSelector(`${tid('own-join')}[data-state=banned]`)
expect((await cat.innerText(tid('ugj-blocked'))).includes('不能加入'), 'blocked: no way back in')
await ann.goto(`${BASE}/groups/${gid}/invite`)
await ann.waitForSelector(tid('ug-link-set'))
await ann.click(tid('ug-link-reset'))
await ann.waitForSelector(`${tid('ug-invite')}:not([data-code="${code}"])`)
const stranger = await open()
await stranger.goto(`${BASE}/j/${code}`)
await stranger.waitForSelector(`${tid('own-join')}[data-state=gone]`)
expect(await stranger.locator(tid('ugj-name')).count() === 0, 'a dead link says nothing of the group')
await shot(stranger, 'ug-12-gone')
step('小西 removed and blocked is on the 黑名单 and cannot come back by the link; 重置全部链接 gives a new code and the old link says only that it no longer works')

// ---- handed over, left, closed ----
await ann.goto(`${BASE}/groups/${gid}/settings`)
await ann.click(tid('ugs-transfer'))
await ann.waitForSelector(tid('ugm-transfer'))
await ann.click(row('小贝'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}`)
await ann.waitForSelector(tid('gc-offer-back'))
await ben.reload()
await ben.waitForSelector(tid('gc-offer'))
await shot(ben, 'ug-13-offer')
await ben.click(tid('gc-offer-yes'))
await ben.waitForSelector(`${tid('gm-sys')}[data-type=owner]`)
await ben.click(tid('gc-info'))
await ben.waitForSelector(`${tid('ug-settings')}[data-role=owner]`)
await ann.goto(`${BASE}/groups/${gid}/settings`)
await ann.waitForSelector(`${tid('ug-settings')}[data-role=member]`)
await ann.click(tid('ugs-leave'))
await ann.waitForURL(u => u.pathname === '/messages')
// off the list of one who left
await ann.waitForSelector(tid('inbox'))
await ann.waitForSelector(`${tid('group-row')}:has-text("${groupName}")`, { state: 'detached' })
await ben.click(tid('ugs-dissolve'))
await ben.waitForURL(u => u.pathname === '/messages')
await ben.goto(`${BASE}/groups/${gid}`)
await ben.waitForSelector(tid('gc-closed'))
expect(await ben.locator(tid('gc-input')).count() === 0, 'closed: nothing to type in')
step('the owner hands the group to 小贝, who accepts from the bar over the chat; she leaves as a member and the group is off her list; he closes it and nobody can speak')

expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('own-group: all passed')

})().catch(e => { console.error(e); process.exit(1) })
