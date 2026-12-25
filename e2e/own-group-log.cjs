// 自建群的管理日志和“发到群聊” in a real browser (docs/USER_GROUP_DESIGN.md
// §8, §15, 第一批下（二）): the owner of a group customers made opens 管理日志
// from the group's settings and reads, the newest first, who came by whose
// link, what was changed (which setting, not its words), whose message an
// admin deleted, who was muted and for how long, who left (which the chat
// itself never says); a member has no such row and the page refuses them.
// From a product's page 发到群聊 lists the customer's groups, sends the
// product's card with a line of their own, says so and leads to the group,
// where the card is.
// Usage: BASE_URL=http://localhost:8080 node e2e/own-group-log.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const api = async (page, method, path, data) => {
  let r
  // the scripts run back to back from one address, which may write 60 times a
  // minute; what is turned away for that (429) was not handled: asked again
  for (let i = 0; ; i++) {
    r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
    if (r.status() !== 429 || i >= 6) break
    await page.waitForTimeout(10_000)
  }
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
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
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `楼下饭搭子 ${stamp}`
const annName = `小安${stamp}`, benName = `小贝${stamp}`

// ---- a group of two, and what its keepers do in it ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: annName, age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const g = `/customer/own-groups/${gid}`
const code = (await api(ann, 'GET', `${g}/link`)).code
const ben = await customer('/messages')
const benHandle = (await api(ben, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: benName, age_min: 0 })).handle
  || (await api(ben, 'GET', '/customer/community')).handle
expect(!!benHandle, 'the friend has a handle')
expect((await api(ben, 'POST', '/customer/own-groups/join', { code })).group_id === gid, 'the friend is in')
await api(ann, 'PATCH', g, { notice: '周五聚餐，楼下集合' })
const ad = await api(ben, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: `加我领红包 ${stamp}` })
await api(ann, 'POST', `${g}/messages/${ad.seq}/delete`, {})
await api(ann, 'POST', `${g}/members/${benHandle}/mute`, { minutes: 60 })

// ---- 管理日志, from the settings ----
await ann.goto(`${BASE}/groups/${gid}/settings`)
await ann.waitForSelector(tid('ug-settings'))
await ann.click(tid('ugs-log'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}/log`)
await ann.waitForSelector(tid('ugl-line'))
const lines = () => ann.locator(tid('ugl-line')).evaluateAll(els => els.map(e => ({ action: e.dataset.action, text: e.querySelector('.ugl-text').textContent.trim() })))
let log = await lines()
expect(log.map(l => l.action).join(',') === 'mute,delete,edit,join,own_create', `the record's lines, the newest first: ${JSON.stringify(log)}`)
expect(log[0].text === `${annName} 禁言了 ${benName}（1 小时）`, `the mute: ${log[0].text}`)
expect(log[1].text === `${annName} 删除了 ${benName} 的一条消息`, `the deleted message: ${log[1].text}`)
expect(log[2].text === `${annName} 改了：群公告`, `the edit names the setting, not its words: ${log[2].text}`)
expect(log[3].text === `${benName} 通过 ${annName} 的邀请链接进群`, `who came by whose link: ${log[3].text}`)
expect(log[4].text === `${annName} 建了群`, `who made it: ${log[4].text}`)
expect(!(await ann.innerText('body')).includes('楼下集合') && !(await ann.innerText('body')).includes('领红包'), 'the record carries no words of the notice or of the message')
expect((await ann.innerText('.note')).includes('最近 30 天'), 'it says how far back it reads')
await shot(ann, 'ugl-01-log')
step('the owner opens 管理日志 from the settings: who came by whose link, which setting changed, whose message was deleted, who was muted for how long, the newest first')

// ---- a member: no row, and the page refuses; leaving is in the record alone ----
await ben.goto(`${BASE}/groups/${gid}/settings`)
await ben.waitForSelector(`${tid('ug-settings')}[data-role=member]`)
expect(await ben.locator(tid('ugs-log')).count() === 0, 'a member has no 管理日志 row')
await ben.goto(`${BASE}/groups/${gid}/log`)
await ben.waitForSelector(tid('ugl-error'))
expect((await ben.innerText(tid('ugl-error'))).includes('只有群主和管理员'), 'the page says who reads it')
expect(await ben.locator(tid('ugl-line')).count() === 0, 'and shows a member nothing')
await api(ben, 'POST', `/customer/groups/${gid}/leave`, {})
await ann.reload()
await ann.waitForSelector(`${tid('ugl-line')}[data-action=leave]`)
log = await lines()
expect(log[0].action === 'leave' && log[0].text === `${benName} 退出了群`, `who left: ${JSON.stringify(log[0])}`)
await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gm-sys'))
expect(!(await ann.innerText('body')).includes('退出'), 'the chat says nothing of who left')
step('a member has no 管理日志 and its page refuses them; one who leaves is in the record, not in the chat')

// ---- 发到群聊 from a product's page ----
await ann.goto(BASE + '/s/makati')
await ann.waitForSelector('.item')
await ann.click('.item:has-text("瓶装水") .bold')
await ann.waitForSelector(tid('dish-detail'))
await ann.click(tid('dish-send-group'))
await ann.waitForSelector(tid('send-to-group'))
const row = `${tid('stg-group')}[data-id="${gid}"]`
await ann.waitForSelector(row)
expect((await ann.innerText(row)).includes(groupName), 'the sheet lists the group by its name')
expect(await ann.isDisabled(tid('stg-send')), 'nothing goes before a group is picked')
await shot(ann, 'ugl-02-send-sheet')
await ann.click(row)
await ann.fill(tid('stg-words'), '这个不错，明天一起点')
await ann.click(tid('stg-send'))
await ann.waitForSelector(tid('stg-done'))
expect((await ann.innerText(tid('stg-done'))).includes(`已发到“${groupName}”`), 'the sheet says where it went')
await ann.click(tid('stg-open'))
await ann.waitForURL(u => u.pathname === `/groups/${gid}`)
await ann.waitForSelector(`${tid('gm')}[data-kind=cards] ${tid('card-item')}`)
expect((await ann.innerText(`${tid('gm')}[data-kind=cards]`)).includes('瓶装水'), 'the product’s card is in the group')
await ann.waitForSelector(`${tid('gm')}:has-text("这个不错，明天一起点")`)
await shot(ann, 'ugl-03-card-in-group')
step('发到群聊 on a product’s page lists the customer’s groups, sends the card with a line of their own, says so and leads to the group, where the card is')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('own group log: all good')
})().catch(e => { console.error(e); process.exit(1) })
