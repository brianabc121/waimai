// 联系人、群聊列表、陌生消息 in a real browser (docs/CONTACTS_DESIGN.md): the
// messages have three tabs. 联系人 is empty at first and says how it fills;
// whom one follows and is followed by is there by itself, a group mate is put
// there from their card and given a name, found by it and by their own, and
// the bubble opens the chat. 群聊 lists every group by what one is in it, an
// archived one too. A group mate who is no contact writes: nothing in the
// chats and nothing red, a row 陌生消息 with a grey number; the chat says who
// they are and has no box until they are taken; pictures do not go before;
// one let be is gone and does not come back. 只有联系人 in 隐私设置 closes the
// chat for the others. On a computer the card opens beside the list, and a
// stranger taken on the right moves the left back to the chats.
// Usage: BASE_URL=http://localhost:8080 node e2e/contacts.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }, storageState) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: viewport.width > 1000 ? 1 : 2, storageState })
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
  let r = await call(page, method, path, data)
  // one address writes so many times a minute, and everyone here has the same one
  for (let i = 0; r.status() === 429 && i < 14; i++) { await page.waitForTimeout(5000); r = await call(page, method, path, data) }
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const refused = async (page, method, path, data) => {
  const r = await call(page, method, path, data)
  return r.ok() ? '' : (JSON.parse(await r.text()).error?.code ?? String(r.status()))
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
// a new customer of the community: their page and the address others know them by
async function member(name) {
  const p = await open()
  await p.goto(BASE + '/account/login?next=%2Fmessages')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/messages')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return { p, name: `${name}${stamp}`, handle: (await api(p, 'GET', '/customer/community')).handle }
}
const write = (who, to, body, n) => api(who.p, 'POST', `/customer/dms/${to}/messages`, { body, client_id: `e2e-${who.handle}-${n}` })
const tab = (page, t) => page.click(`${tid('inbox-tab')}[data-tab=${t}]`)
const row = (page, who) => page.locator(`${tid('contact-row')}[data-handle="${who.handle}"]`)

const ann = await member('安安'), ben = await member('贝贝'), cat = await member('曾西'), dan = await member('丁一'), eve = await member('伊伊'), fay = await member('菲菲')
const group = async (who, name, ...others) => {
  const id = (await api(who.p, 'POST', '/customer/own-groups', { name: `${name} ${stamp}`, intro: '', notes_ok: true, anyway: true })).id
  const code = (await api(who.p, 'GET', `/customer/own-groups/${id}/link`)).code
  for (const o of others) await api(o.p, 'POST', '/customer/own-groups/join', { code })
  return id
}

// ---- nothing yet ----
await ann.p.goto(BASE + '/messages')
await ann.p.waitForSelector(tid('inbox-tabs'))
await tab(ann.p, 'contacts')
await ann.p.waitForSelector(tid('contacts-none'))
expect(new URL(ann.p.url()).searchParams.get('tab') === 'contacts', 'the address says which tab')
await shot(ann.p, 'ct-01-none')
await ann.p.click(tid('contacts-to-groups'))
await ann.p.waitForSelector(tid('groups-none'))
step('three tabs; with nobody and no group each list says how it fills')

// ---- contacts: by following each other, and from a card ----
const mine = await group(ann, '楼下邻居', ben, cat, dan, eve, fay)
const bens = await group(ben, '周末羽毛球', ann)
await api(cat.p, 'POST', `/customer/groups/${mine}/messages`, { kind: 'text', body: '我是三楼的曾西' })
await api(ann.p, 'PUT', `/customer/follows/people/${ben.handle}?source=page`, {})
await api(ben.p, 'PUT', `/customer/follows/people/${ann.handle}?source=page`, {})
await ann.p.goto(`${BASE}/groups/${mine}`)
await ann.p.locator(`${tid('gm')}:has-text("我是三楼的曾西") ${tid('gm-who')}`).click()
const card = ann.p.locator(tid('person-card'))
await card.locator(tid('pf-contact-add')).click()
await card.locator(tid('pf-remark')).click()
await card.locator(tid('pf-remark-input')).fill('楼下送水果的')
await card.locator(tid('pf-remark-save')).click()
await card.locator(`${tid('pf-name')}:has-text("楼下送水果的")`).waitFor()
expect((await card.locator(tid('pf-groups')).innerText()).includes('楼下邻居'), 'the group of both is on the card')
await ann.p.waitForTimeout(300)
await shot(ann.p, 'ct-02-card')
await ann.p.goto(BASE + '/messages?tab=contacts')
await row(ann.p, ben).waitFor()
expect((await row(ann.p, ben).innerText()).includes('互相关注'), 'who follows and is followed is there by themselves')
const hers = await row(ann.p, cat).innerText()
expect(hers.includes('楼下送水果的') && hers.includes(cat.name), 'the name given, and her own beside it: ' + hers)
expect(await ann.p.locator('[data-letter=B]').count() === 1 && await ann.p.locator('[data-letter=L]').count() === 1, 'under the letters B (贝) and L (楼)')
expect(await ann.p.locator(tid('contact-row')).count() === 2, 'nobody else')
await ann.p.fill(tid('inbox-search'), '曾西')
await ann.p.waitForFunction(() => document.querySelectorAll('[data-testid=contact-row]').length === 1)
await ann.p.fill(tid('inbox-search'), '')
await row(ann.p, cat).locator(tid('contact-talk')).click()
await ann.p.waitForURL(u => /^\/me\/chats\/\d+$/.test(u.pathname))
await ann.p.waitForSelector(`${tid('dm-name')}:has-text("楼下送水果的")`)
await ann.p.fill(tid('deal-input'), '今天有芒果吗')
for (let i = 0; ; i++) { // refused by the minute's limit, the words are back in the box
  await ann.p.click(tid('deal-send'))
  if (await ann.p.waitForSelector(`${tid('deal-msg')}[data-mine=true]`, { timeout: 7000 }).then(() => true, () => false)) break
  if (i >= 9) throw new Error('the message did not go')
}
await ann.p.goto(BASE + '/messages?tab=contacts')
await ann.p.waitForSelector(tid('contacts-recent'))
await shot(ann.p, 'ct-03-contacts')
step('a mutual follow is a contact by itself; a group mate is added from the card and named, found by either name, and the bubble opens the chat')

// ---- every group ----
await api(ann.p, 'PUT', `/customer/inbox/group/${bens}`, { archive: true })
await tab(ann.p, 'groups')
await ann.p.waitForSelector(`${tid('group-part')}[data-part=g_manage] ${tid('group-item')}[data-id="${mine}"][data-role=owner]`)
const joined = ann.p.locator(`${tid('group-part')}[data-part=g_joined] ${tid('group-item')}[data-id="${bens}"]`)
expect((await joined.innerText()).includes('已归档'), 'an archived group is listed and says so')
await shot(ann.p, 'ct-04-groups')
await ann.p.fill(tid('inbox-search'), '羽毛球')
await ann.p.waitForFunction(() => document.querySelectorAll('[data-testid=group-item]').length === 1)
await joined.click()
await ann.p.waitForURL(u => u.pathname === `/groups/${bens}`)
step('every group is listed under what one is in it, the archived one too, and opens')

// ---- a stranger writes ----
const d = (await api(dan.p, 'POST', '/customer/dms', { handle: ann.handle })).id
await write(dan, d, '你好，我是五楼的，想拼一单', 1)
const red = (await api(ann.p, 'GET', '/customer/inbox')).unread
await write(dan, d, '在吗', 2)
await api(eve.p, 'POST', '/customer/dms', { handle: ann.handle }).then(r => write(eve, r.id, '加我微信领红包', 1))
expect((await api(ann.p, 'GET', '/customer/inbox')).unread === red, 'a stranger adds nothing to the red number')
await ann.p.goto(BASE + '/messages')
const strangers = ann.p.locator(tid('inbox-strangers'))
await strangers.waitFor()
expect(await strangers.getAttribute('data-new') === '2', 'two people wrote')
expect(await ann.p.locator(`${tid('dm-row')}[data-id="${d}"]`).count() === 0, 'not among the chats')
await shot(ann.p, 'ct-05-chats')
await strangers.click()
await ann.p.waitForSelector(`${tid('stranger-row')}[data-id="${d}"]`)
await ann.p.waitForTimeout(300)
await shot(ann.p, 'ct-06-strangers')
await ann.p.click(`${tid('stranger-row')}[data-id="${d}"]`)
await ann.p.waitForSelector(tid('dm-stranger'))
expect((await ann.p.innerText(tid('dm-stranger-groups'))).includes('楼下邻居'), 'the group of both')
expect(await ann.p.locator(tid('deal-input')).count() === 0, 'no box before taking them')
await ann.p.waitForTimeout(600)
await shot(ann.p, 'ct-07-stranger')
// the one who wrote: words alone, and not told that it was read
await dan.p.goto(`${BASE}/me/chats/${d}`)
await dan.p.waitForSelector(tid('dm-text-only'))
expect(await dan.p.locator(tid('dm-photo')).count() === 0, 'no pictures before they are taken')
expect(await dan.p.locator(tid('deal-read')).count() === 0, 'nor are they told it was read')
await shot(dan.p, 'ct-08-sender')
await ann.p.click(tid('dm-stranger-take'))
await ann.p.waitForSelector(tid('deal-input'))
await ann.p.waitForSelector(tid('dm-strip'))
await shot(ann.p, 'ct-09-taken')
await ann.p.click(tid('dm-strip-add'))
await ann.p.waitForSelector(tid('dm-strip'), { state: 'detached' })
await dan.p.waitForSelector(tid('dm-photo'))
await ann.p.goto(BASE + '/messages')
await ann.p.waitForSelector(`${tid('dm-row')}[data-id="${d}"]`)
await tab(ann.p, 'contacts')
await row(ann.p, dan).waitFor()
step('a stranger waits in 陌生消息, grey and apart; taken, they can send pictures, are a chat, and a contact by one tap')

// ---- let be, all of them ----
await ann.p.goto(BASE + '/messages?view=strangers')
await ann.p.click(tid('strangers-ignore-all'))
await ann.p.waitForSelector(tid('strangers-none'))
const e1 = (await api(eve.p, 'POST', '/customer/dms', { handle: ann.handle })).id
await write(eve, e1, '真的有红包', 2)
await ann.p.goto(BASE + '/messages')
await ann.p.waitForSelector(`${tid('inbox')}[data-ready=true]`)
expect(await ann.p.locator(tid('inbox-strangers')).count() === 0, 'one let be does not come back')
step('全部不理会 clears the list, and what they write after does not bring them back')

// ---- 只有联系人 ----
await ann.p.goto(BASE + '/me/privacy')
await ann.p.check(tid('privacy-dm-contacts'))
await ann.p.waitForSelector(tid('privacy-saved'))
await shot(ann.p, 'ct-10-privacy')
expect(await refused(fay.p, 'POST', '/customer/dms', { handle: ann.handle }) === 'DM_OFF', 'a group mate who is no contact cannot begin')
const kept = ann.p.waitForResponse(r => r.request().method() === 'PUT' && /privacy/.test(r.url()) && r.ok())
await ann.p.check(tid('privacy-dm-mates'))
await kept
step('只有联系人 in 隐私设置 closes the chat for a group mate who is none')

// ---- on a computer ----
const f = (await api(fay.p, 'POST', '/customer/dms', { handle: ann.handle })).id
await write(fay, f, '请问群里的水果怎么订', 1)
for (const [w, h] of [[1707, 960], [2560, 1300]]) {
  const pc = await open({ width: w, height: h }, await ann.p.context().storageState())
  await pc.goto(BASE + '/messages')
  await pc.waitForSelector(tid('inbox-tabs'))
  await tab(pc, 'contacts')
  await row(pc, cat).click()
  await pc.waitForURL(u => u.pathname === `/messages/contacts/${cat.handle}`)
  await pc.waitForSelector(`${tid('contact-page')} ${tid('pf-remark')}`)
  expect(await row(pc, cat).isVisible(), 'the list stays beside the card')
  await shot(pc, `ct-11-contacts-${w}`)
  await tab(pc, 'groups')
  await pc.click(`${tid('group-item')}[data-id="${mine}"]`)
  await pc.waitForURL(u => u.pathname === `/groups/${mine}`)
  expect(await pc.locator(tid('group-list')).isVisible(), 'the groups stay beside the group')
  await pc.waitForTimeout(500)
  await shot(pc, `ct-12-groups-${w}`)
  await tab(pc, 'chats')
  if (w === 1707) {
    await pc.click(tid('inbox-strangers'))
    await pc.click(`${tid('stranger-row')}[data-id="${f}"]`)
    await pc.waitForSelector(tid('dm-stranger'))
    await pc.waitForTimeout(500)
    await shot(pc, 'ct-13-stranger-1707')
    await pc.click(tid('dm-stranger-take'))
    await pc.waitForSelector(tid('deal-input'))
    await pc.waitForSelector(`${tid('dm-row')}[data-id="${f}"]`)
    await shot(pc, 'ct-14-taken-1707')
  }
  await pc.context().close()
}
step('on a computer the card and the group open beside their list; a stranger taken on the right is a chat on the left')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
console.log('contacts: all good')
await browser.close()

})().catch(e => { console.error(e); process.exit(1) })
