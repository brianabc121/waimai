// 自建群的举报和平台处理 in a real browser (docs/USER_GROUP_DESIGN.md §9,
// §10, 第一批下): in a group customers made a member reports a message from
// its bubble; with three people reporting, the others read “这条消息被举报
// 了，等平台处理” in its place while its writer still reads it; the group
// stops taking people in (a small group: two reporters), its link's page says
// so with the red line that it was reported, and one who only looks at that
// page reports the group too. The platform's 自建群 page lists the group
// with its reports, shows the reported message, opens what is around it only
// after a reason, lets people in again, pauses and resumes, takes the writer
// out, closes the group and gives it back; the numbers and each country's
// switch have their tabs.
// Usage: BASE_URL=http://localhost:8080 node e2e/own-group-guard.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
// One address sends three reports a minute (the limiter every report shares),
// and every browser here has this machine's address: a report that is told to
// wait goes again, from the sheet as from the API.
const reportApi = async (page, path, data) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method: 'POST', data, headers: { 'X-Requested-With': 'e2e' } })
    if (r.ok()) return
    if (r.status() !== 429 || i >= 8) throw new Error(`POST ${path}: ${r.status()} ${await r.text()}`)
    await new Promise(f => setTimeout(f, 7000))
  }
}
const sendReport = async (page, done) => {
  for (let i = 0; ; i++) {
    await page.click(tid('grp-report-send'))
    if (await page.waitForSelector(done, { timeout: 7000 }).catch(() => null)) return
    expect((await page.innerText(tid('grp-report'))).includes('太频繁'), 'the sheet says why the report did not go')
    if (i >= 8) throw new Error('the report did not go')
  }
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
const groupName = `小区团购 ${stamp}`
const bad = `稳赚项目日入三千 ${stamp}`

// ---- a group of four, made and joined; one of them writes what the others report ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小安${stamp}`, age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
const people = {}
for (const [who, name] of [['ben', '小贝'], ['cat', '小西'], ['dan', '小丁']]) {
  const p = people[who] = await customer('/messages')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  expect((await api(p, 'POST', '/customer/own-groups/join', { code })).group_id === gid, `${who} is in`)
}
const { ben, cat, dan } = people
await api(ann, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: '欢迎大家' })
const badMsg = await api(ben, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: bad })
await api(cat, 'POST', `/customer/groups/${gid}/messages`, { kind: 'text', body: '这是什么' })

// ---- a member reports it from its bubble ----
await cat.goto(`${BASE}/groups/${gid}`)
const bubble = cat.locator(`${tid('gm')}:has-text("${bad}")`)
await bubble.waitFor()
await bubble.locator('.gm-bub').click()
await cat.click(tid('gc-report'))
await cat.waitForSelector(tid('grp-report'))
await cat.click('[data-reason=scam]')
await cat.fill(tid('grp-report-note'), '拉人投资')
await sendReport(cat, `${tid('gc-notice-line')}:has-text("已收到举报")`)
// one reporter: nothing changes for the group
expect(await bubble.count() === 1, 'one report leaves the message')
// two more people report it: it is folded for the others, not for its writer
await reportApi(dan, `/customer/groups/${gid}/report`, { seq: badMsg.seq, reason: 'scam', note: '' })
await reportApi(ann, `/customer/groups/${gid}/report`, { seq: badMsg.seq, reason: 'spam', note: '' })
const folded = `${tid('gm-deleted')}[data-by=reported][data-seq="${badMsg.seq}"]`
await cat.reload()
await cat.waitForSelector(folded)
expect((await cat.innerText(folded)).includes('等平台处理'), 'the others read that it waits for the platform')
await shot(cat, 'ugg-01-folded')
await ben.goto(`${BASE}/groups/${gid}`)
await ben.waitForSelector(`${tid('gm')}[data-mine]:has-text("${bad}")`)
step('a member reports a message from its bubble; with three people reporting, the group reads “等平台处理” in its place and its writer still reads it')

// ---- the group takes nobody in: its owner's pages and its link's page say so; a visitor reports it ----
await ann.goto(`${BASE}/groups/${gid}/settings`)
await ann.waitForSelector(`${tid('ugs-nojoin')}[data-how=reports]`)
expect(await ann.locator(tid('ugs-report')).count() === 0, 'its owner does not report the group')
await ann.goto(`${BASE}/groups/${gid}/invite`)
await ann.waitForSelector(tid('ug-inv-nojoin'))
const eve = await open()
await eve.goto(`${BASE}/j/${code}`)
await eve.waitForSelector(`${tid('own-join')}[data-state=nojoin]`)
await eve.waitForSelector(tid('ugj-reported'))
expect((await eve.innerText(tid('ugj-blocked'))).includes('暂时不进新人'), 'the page says nobody comes in for now')
expect(await eve.locator(tid('ugj-join')).count() === 0, 'no button to come in')
await shot(eve, 'ugg-02-join-reported')
// reporting needs an account: signed in, back on the page, then the sheet
await eve.click(tid('ugj-report'))
await eve.waitForURL(u => u.pathname === '/account/login')
await eve.fill(tid('login-phone'), phone())
await eve.check(tid('login-agree'))
await eve.click(tid('login-send'))
await eve.waitForURL(u => u.pathname === `/j/${code}`)
await eve.waitForSelector(tid('ugj-reported'))
await eve.click(tid('ugj-report'))
await eve.waitForSelector(tid('grp-report'))
await eve.click('[data-reason=scam]')
// (this machine has sent three reports in a minute: the sheet says to wait, and the next press goes)
await sendReport(eve, tid('ugj-report-done'))
// a member has 举报这个群 in its settings; its owner has not
await dan.goto(`${BASE}/groups/${gid}/settings`)
await dan.click(tid('ugs-report'))
await dan.waitForSelector(tid('grp-report'))
step('reported by enough of a small group, it takes nobody in: the owner\'s pages and the link\'s page say so, in red that it was reported; a visitor signs in and reports the group from that page; a member\'s settings have 举报这个群')

// ---- the platform: the list, the reported message, what is around it with a reason ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/community/own-groups')
await admin.waitForSelector(tid('community-own-groups'))
await admin.waitForSelector(`${tid('cyo-stats')} [data-key=reports]`)
await admin.selectOption(tid('cyo-pick'), 'reported')
const row = admin.locator(`${tid('cyo-row')}[data-id="${gid}"]`)
await row.waitFor()
expect(await row.getAttribute('data-state') === 'nojoin' && (await row.innerText()).includes(groupName), 'the group in the list, not taking people in')
await row.click()
await admin.waitForSelector(`${tid('cyo-detail')}[data-id="${gid}"]`)
expect((await admin.innerText(tid('cyo-how'))).includes('自动停止进新人'), 'why it takes nobody in')
const reports = admin.locator(tid('cyo-report'))
expect(await reports.count() === 4, `four reports: ${await reports.count()}`)
const reported = admin.locator(`${tid('cyo-report')}[data-seq="${badMsg.seq}"]`).first()
expect((await reported.locator(tid('cyo-msg')).innerText()).includes(bad), 'the reported message itself')
expect(!(await admin.innerText(tid('cyo-detail'))).includes('这是什么'), 'nothing else said in the group')
{
  const all = await admin.innerText(tid('cyo-reports'))
  expect(all.includes('诈骗或导流') && all.includes('广告刷屏') && !all.includes('fd.r.'), `the reasons by their names: ${all}`)
}
// what is around it: asked why first, and the answer is kept
await reported.locator(tid('cyo-around')).click()
await admin.waitForSelector(tid('view-reason'))
await admin.click(tid('view-reason-report'))
await admin.click(tid('view-reason-open'))
await admin.waitForSelector(tid('cyo-around-list'))
const around = await admin.innerText(tid('cyo-around-list'))
expect(around.includes('欢迎大家') && around.includes('这是什么') && around.includes(bad), `the messages around it: ${around}`)
expect(await admin.locator(`${tid('cyo-around-list')} [data-this]`).count() === 1, 'the reported one is marked')
await shot(admin, 'ugg-03-admin')
step('the platform\'s 自建群 lists the group with its four reports and shows the reported message, nothing else said; what is around it opens after a reason')

// ---- what the platform does ----
const done = () => admin.waitForSelector(`${tid('cyo-note')}:has-text("已处理")`)
await admin.click(tid('cyo-joins-on'))
await done()
await admin.waitForSelector(`${tid('cyo-detail')}[data-state=active]`)
await eve.reload()
await eve.waitForSelector(`${tid('own-join')}[data-state=ok]`)
// pausing asks why
await admin.click(tid('cyo-note'))
await admin.click(tid('cyo-pause'))
await admin.waitForSelector(`${tid('cyo-error')}:has-text("请先写原因")`)
await admin.fill(tid('cyo-why'), '核实举报')
await admin.click(tid('cyo-pause'))
await done()
await admin.waitForSelector(`${tid('cyo-detail')}[data-state=paused]`)
await cat.reload()
await cat.waitForSelector(`${tid('gc-closed')}[data-why=platform]`)
await admin.click(tid('cyo-resume'))
await done()
await admin.waitForSelector(`${tid('cyo-detail')}[data-state=active]`)
// the writer is taken out of the group
await admin.fill(tid('cyo-why'), '发诈骗信息')
await admin.locator(`${tid('cyo-report')}[data-seq="${badMsg.seq}"]`).first().locator(tid('cyo-remove')).click()
await done()
const benPage = await api(ben, 'GET', `/customer/groups/${gid}`)
expect(benPage.me.member === false, 'the writer is out of the group')
// closed with a rule and a reason, and given back
await admin.fill(tid('cyo-why'), '诈骗群')
await admin.click(tid('cyo-dissolve'))
await admin.waitForSelector(`${tid('cyo-error')}:has-text("请先选依据哪条规则")`)
await admin.selectOption(tid('cyo-rule'), '3')
await admin.click(tid('cyo-dissolve'))
await done()
await admin.waitForSelector(`${tid('cyo-detail')}[data-state=dissolved]`)
await admin.waitForSelector(tid('cyo-past'))
expect((await api(cat, 'GET', `/customer/groups/${gid}`)).group.status === 'dissolved', 'closed for its members')
const told = (await api(ann, 'GET', '/customer/messages')).messages ?? []
expect(told.some(m => m.key === 'community.removed.group'), 'its owner is told, with how to appeal')
await shot(admin, 'ugg-04-admin-closed')
await admin.click(tid('cyo-restore'))
await done()
await admin.waitForSelector(`${tid('cyo-detail')}[data-state=active]`)
expect((await api(cat, 'GET', `/customer/groups/${gid}`)).me.member === true, 'given back with its people')
step('the platform lets people in again, pauses and resumes the group (why is asked), takes the writer out, closes it under a rule (its owner is told) and gives it back')

// ---- the queue leads to the group's page; the numbers and the countries ----
await admin.goto(BASE + '/admin/community')
await admin.waitForSelector(tid('community-queue'))
await admin.selectOption('.cyq-bar select >> nth=0', 'gmsg')
await admin.locator(tid('cyq-case'), { hasText: bad }).first().click()
await admin.waitForSelector(tid('cyq-own'))
await admin.click(tid('cyq-own-group'))
await admin.waitForSelector(`${tid('cyo-detail')}[data-id="${gid}"]`)
// the reason given for this group a moment ago still stands: what is around the message opens at once
await admin.waitForSelector(tid('cyo-around-list'))
await admin.click(tid('cyo-t-rules'))
await admin.waitForSelector(`${tid('cyo-rules')} input[data-key=fold_reports]`)
expect(await admin.inputValue(`${tid('cyo-rules')} input[data-key=fold_reports]`) === '3', 'three reporters fold a message')
await admin.click(tid('cyo-t-countries'))
await admin.waitForSelector(tid('cyo-country'))
await shot(admin, 'ugg-05-admin-countries')
step('a case in the queue is marked 自建群 and leads to the group\'s page; the numbers and each country\'s switch have their tabs')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('own-group-guard: all good')
})().catch(e => { console.error(e); process.exit(1) })
