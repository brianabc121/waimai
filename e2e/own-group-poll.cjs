// 自建群里的投票 in a real browser (docs/USER_GROUP_DESIGN.md §11.1, 第二批):
// in a group customers made, any member starts a poll from "+": a question,
// answers that are words or a store they keep, whether it names who chose
// what, when it ends. The others see no counts until they vote; a vote is
// changed; a poll of several answers that names nobody; its starter ends it
// early; three open at most; nobody outside the group votes; the platform
// reads a reported poll as words.
// Usage: BASE_URL=http://localhost:8080 node e2e/own-group-poll.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  let r
  // the scripts run back to back from one address, which may write 60 times a
  // minute; what is turned away for that (429) was not handled: asked again
  for (let i = 0; ; i++) {
    r = await call(page, method, path, data)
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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `周五饭搭子 ${stamp}`
const texts = (loc) => loc.evaluateAll(els => els.map(e => e.textContent.trim()))

// ---- a group of three; its owner keeps a store ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小安${stamp}`, age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
const ben = await customer('/messages')
await api(ben, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小贝${stamp}`, age_min: 0 })
const cat = await customer('/messages')
await api(cat, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小猫${stamp}`, age_min: 0 })
for (const p of [ben, cat]) expect((await api(p, 'POST', '/customer/own-groups/join', { code })).group_id === gid, 'a friend is in')
await api(ann, 'PUT', '/customer/favorites/makati', {})
const polls = async (page) => (await api(page, 'GET', `/customer/groups/${gid}`)).messages.filter(m => m.kind === 'poll').map(m => m.poll)

// ---- the owner starts one from "+": what it needs, a store she keeps, words ----
await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gc-input'))
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-poll'))
await ann.waitForSelector(tid('poll-form'))
await ann.fill(tid('poll-q'), '中午吃哪家')
await ann.click(tid('poll-send'))
expect((await ann.innerText(tid('poll-error'))).includes('至少 2 个选项'), 'a poll without answers says what it needs')
await ann.click(tid('poll-add-store'))
await ann.waitForSelector(tid('poll-store'))
const store = ann.locator(tid('poll-store')).first()
const storeName = (await store.locator('.tx').innerText()).trim()
expect(storeName.length > 0, 'the store she keeps is offered')
await store.click()
expect((await ann.innerText(tid('poll-stores-ok'))).includes('1'), 'the button says how many were picked')
await ann.click(tid('poll-stores-ok'))
await ann.waitForSelector(tid('poll-card'))
expect((await ann.innerText(tid('poll-card'))).includes(storeName), 'the store is an answer')
await ann.locator(tid('poll-opt')).first().fill('随便')
// the same answer twice is said in the form
await ann.click(tid('poll-add'))
await ann.locator(tid('poll-opt')).nth(1).fill('随便')
await ann.click(tid('poll-send'))
expect((await ann.innerText(tid('poll-error'))).includes('一样'), 'the same answer twice is refused in the form')
await ann.locator(tid('poll-opt')).nth(1).fill('都行，你们定')
expect(await ann.isChecked(tid('poll-named')) && !(await ann.isChecked(tid('poll-multi'))), 'it names who chose what unless turned off, one answer each')
await ann.click(`${tid('poll-hours')}[data-h="3"]`)
await shot(ann, 'ugp-01-form')
await ann.click(tid('poll-send'))
await ann.waitForSelector(tid('poll-form'), { state: 'detached' })
const first = ann.locator(tid('own-poll')).first()
await first.waitFor()
const p1 = (await polls(ann))[0]
expect(p1 && p1.question === '中午吃哪家' && p1.named && !p1.multi && p1.state === 'open' && p1.options.length === 3 && p1.options[0].card && p1.options[0].card.k === 'store' &&
  p1.options[0].text === storeName && p1.can_end, `the poll as the server keeps it: ${JSON.stringify(p1)}`)
const hoursLeft = (Date.parse(p1.ends_at) - Date.now()) / 3600e3
expect(hoursLeft > 2.9 && hoursLeft < 3.1, `open for three hours: ${hoursLeft}`)
expect((await first.innerText()).includes('中午吃哪家') && await first.locator(tid('own-poll-named')).count() === 1, 'the card: its question, and that it is public')
expect((await texts(first.locator(`${tid('own-poll-option')} .tx`))).join('|') === `${storeName}|随便|都行，你们定`, `its answers: ${await texts(first.locator(`${tid('own-poll-option')} .tx`))}`)
expect(await first.locator(tid('own-poll-count')).count() === 0 && (await first.innerText()).includes('投完才看到结果'), 'no counts before voting')
expect((await first.locator(tid('own-poll-foot')).innerText()).includes('0 人投了'), 'nobody voted yet')
await shot(ann, 'ugp-02-card')
step('the owner starts a poll from "+": the form says what is missing, a store she keeps and words are its answers, the card is in the group')

// ---- a member: "[投票]" on the list, votes, changes the vote ----
await ben.goto(`${BASE}/messages`)
const row = ben.locator(`.ib-row[data-kind=group][data-id="${gid}"]`)
// the page shows the list it kept first, then the one of now
await row.filter({ hasText: '[投票]' }).waitFor()
expect((await row.innerText()).includes('[投票] 中午吃哪家'), `the list says it is a poll: ${await row.innerText()}`)
await row.click()
await ben.waitForURL(u => u.pathname === `/groups/${gid}`)
const bens = ben.locator(`${tid('own-poll')}[data-id="${p1.id}"]`)
await bens.waitFor()
expect(await bens.locator(tid('own-poll-count')).count() === 0 && await bens.locator(tid('own-poll-end')).count() === 0, 'a member who has not voted: no counts, and it is not theirs to end')
await bens.locator(tid('own-poll-option')).nth(0).click()
await bens.and(ben.locator('[data-voted]')).waitFor()
expect((await texts(bens.locator(tid('own-poll-count')))).join(',') === '1,0,0', `after voting: ${await texts(bens.locator(tid('own-poll-count')))}`)
expect((await bens.locator(tid('own-poll-who')).innerText()).includes(`小贝${stamp}`), 'a public poll names who chose the answer')
expect(await ben.locator(tid('gc-acts')).count() === 0, 'voting does not open the message\'s actions')
await bens.locator(tid('own-poll-change')).click()
await bens.locator(tid('own-poll-option')).nth(1).click()
await ben.waitForFunction(([sel, want]) => [...document.querySelectorAll(sel)].map(e => e.textContent.trim()).join(',') === want,
  [`${tid('own-poll')}[data-id="${p1.id}"] ${tid('own-poll-count')}`, '0,1,0'])
step('a member reads [投票] on the list, sees no counts before voting, votes, is named under the answer, and changes the vote')

// ---- the counts move on an open page; the owner votes and sees everyone ----
await api(cat, 'POST', `/customer/own-polls/${p1.id}/vote`, { choices: [1] })
await ben.waitForFunction(([sel, want]) => [...document.querySelectorAll(sel)].map(e => e.textContent.trim()).join(',') === want,
  [`${tid('own-poll')}[data-id="${p1.id}"] ${tid('own-poll-count')}`, '0,2,0'], { timeout: 40000 })
expect((await bens.locator(tid('own-poll-foot')).innerText()).includes('2 人投了'), 'two voted')
await ann.reload()
await first.waitFor()
expect(await first.locator(tid('own-poll-count')).count() === 0 && (await first.locator(tid('own-poll-foot')).innerText()).includes('2 人投了'), 'its starter has not voted: how many voted, no counts')
await first.locator(tid('own-poll-option')).nth(0).click()
await first.and(ann.locator('[data-voted]')).waitFor()
expect((await texts(first.locator(tid('own-poll-count')))).join(',') === '1,2,0', 'the owner sees the counts once she voted')
const who = (await texts(first.locator(tid('own-poll-who')))).join('|')
expect(who.includes(`小安${stamp}`) && who.includes(`小贝${stamp}`) && who.includes(`小猫${stamp}`), `who chose what: ${who}`)
await shot(ann, 'ugp-03-voted')
// the store's card opens the store
await first.locator(tid('own-poll-go')).click()
await ann.waitForURL(u => u.pathname.includes('makati'))
await ann.goBack()
await first.waitFor()
step('the counts move on an open page; the owner sees them once she voted, with who chose what; the store\'s answer opens the store')

// ---- a poll of several answers that names nobody; its starter ends it early ----
await ben.click(tid('gc-plus'))
await ben.click(tid('gc-poll'))
await ben.waitForSelector(tid('poll-form'))
await ben.fill(tid('poll-q'), '周末去哪')
await ben.click(tid('poll-add'))
for (const [i, s] of ['爬山', '海边', '在家'].entries()) await ben.locator(tid('poll-opt')).nth(i).fill(s)
await ben.check(tid('poll-multi'))
await ben.uncheck(tid('poll-named'))
await ben.click(tid('poll-send'))
await ben.waitForSelector(tid('poll-form'), { state: 'detached' })
const p2 = (await polls(ben)).find(p => p.question === '周末去哪')
expect(p2 && p2.multi && !p2.named && p2.can_end, `the second poll: ${JSON.stringify(p2)}`)
const second = ben.locator(`${tid('own-poll')}[data-id="${p2.id}"]`)
await second.waitFor()
expect((await second.locator(tid('own-poll-foot')).innerText()).includes('匿名') && await second.locator(tid('own-poll-named')).count() === 0, 'it says it names nobody')
await second.locator(tid('own-poll-option')).nth(0).click()
await second.locator(tid('own-poll-option')).nth(2).click()
expect(await second.locator(tid('own-poll-count')).count() === 0, 'several answers go with the button, not with the first tap')
await second.locator(tid('own-poll-vote')).click()
await second.and(ben.locator('[data-voted]')).waitFor()
await api(cat, 'POST', `/customer/own-polls/${p2.id}/vote`, { choices: [2] })
await second.locator(tid('own-poll-end')).click() // the page's question is answered yes
await second.and(ben.locator('[data-state=ended]')).waitFor()
expect((await texts(second.locator(tid('own-poll-count')))).join(',') === '1,0,2', `the result: ${await texts(second.locator(tid('own-poll-count')))}`)
expect(await second.locator(tid('own-poll-who')).count() === 0, 'a poll that names nobody names nobody')
expect((await second.innerText()).includes('已截止') && (await second.locator(tid('own-poll-ended-by')).innerText()).includes('发起人提前结束'), 'it says it was ended early by its starter')
expect(await second.locator(tid('own-poll-change')).count() === 0 && await second.locator(tid('own-poll-end')).count() === 0, 'nothing more to do on an ended poll')
await shot(ben, 'ugp-04-ended')
// one who did not vote sees the result once it ended, and votes no more
await ann.reload()
const annSecond = ann.locator(`${tid('own-poll')}[data-id="${p2.id}"]`)
await annSecond.waitFor()
expect((await texts(annSecond.locator(tid('own-poll-count')))).join(',') === '1,0,2' && await annSecond.locator(`${tid('own-poll-option')}:not([disabled])`).count() === 0, 'ended: the result for everyone, no more votes')
expect((await call(ann, 'POST', `/customer/own-polls/${p2.id}/vote`, { choices: [0] })).status() === 409, 'a vote after the end is refused')
step('a poll of several answers that names nobody: voted with the button, ended early by its starter, the result for everyone')

// ---- three open at most: said in the form ----
for (const q of ['第二个', '第三个']) {
  await api(cat, 'POST', `/customer/groups/${gid}/messages`, { kind: 'poll', client_id: `e2e-${q}`, poll: { question: q, options: [{ text: '好' }, { text: '不好' }] } })
}
await ann.click(tid('gc-plus'))
await ann.click(tid('gc-poll'))
await ann.waitForSelector(tid('poll-form'))
await ann.fill(tid('poll-q'), '第四个')
for (const [i, s] of ['好', '不好'].entries()) await ann.locator(tid('poll-opt')).nth(i).fill(s)
await ann.click(tid('poll-send'))
await ann.waitForSelector(`${tid('poll-error')}:has-text("最多 3 个投票")`)
expect(await ann.locator(tid('poll-form')).count() === 1, 'the form stays, to be sent once one has ended')
await ann.locator(`${tid('poll-form')} .sheet-head button`).click()
step('a fourth open poll is refused in the form: three at a time')

// ---- nobody outside votes; reported, the platform reads it as words ----
const eve = await customer('/messages')
expect((await call(eve, 'POST', `/customer/own-polls/${p1.id}/vote`, { choices: [0] })).status() === 404, 'one who is not in the group cannot vote')
expect((await call(eve, 'GET', `/customer/own-groups/${gid}/polls?ids=${p1.id}`)).status() === 403, 'nor read it')
const seq1 = (await api(ben, 'GET', `/customer/groups/${gid}`)).messages.find(m => m.poll && m.poll.id === p1.id).seq
for (let i = 0; ; i++) {
  const r = await call(ben, 'POST', `/customer/groups/${gid}/report`, { seq: seq1, reason: 'spam' })
  if (r.ok()) break
  expect(r.status() === 429 && i < 8, `the report: ${r.status()} ${await r.text()}`)
  await ben.waitForTimeout(8000)
}
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
await admin.goto(`${BASE}/admin/community/own-groups?id=${gid}`)
await admin.waitForSelector(`${tid('cyo-detail')}[data-id="${gid}"]`)
const reported = admin.locator(`${tid('cyo-report')}[data-seq="${seq1}"]`).first()
await reported.waitFor()
const words = await reported.locator(tid('cyo-msg')).innerText()
expect(words.includes('[投票] 中午吃哪家') && words.includes(`1. ${storeName}`) && words.includes('2. 随便') && words.includes('3. 都行，你们定'), `the platform reads the poll as words: ${words}`)
expect(!words.includes(`小贝${stamp}`) && !words.includes(`小安${stamp}`), 'who chose what is not the platform\'s to read')
await reported.scrollIntoViewIfNeeded()
await shot(admin, 'ugp-05-platform')
step('an outsider neither votes nor reads it; reported, the platform\'s 自建群 page shows its question and answers as words')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('own group polls: all good')
})().catch(e => { console.error(e); process.exit(1) })
