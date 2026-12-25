// 黄页 站内咨询 and 分享 in a real browser (docs/YELLOW_PAGES_DESIGN.md §22.5,
// the second batch's third part): a neighbour opens a removals company's
// entry, taps 咨询 and asks; the keeper finds it in 消息, opens it and asks
// for a deposit, and the asker reads the warning under it; the entry's page
// opens the same chat again. The asker shares the entry to a group of their
// own, where it is a card that opens the entry. The keeper deletes the entry
// and the chat is only read.
// Usage: BASE_URL=http://localhost:8080 node e2e/yp-ask.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation: MAKATI, permissions: ['geolocation'] })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const digits7 = () => String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': `e2e-${Date.now()}-${Math.random()}` } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function customer(name) {
  const page = await open()
  await page.goto(BASE + '/account/login?next=/me')
  await page.fill(tid('login-phone'), phone())
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  await api(page, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}` })
  return page
}

// ---- the platform: Makati's plaza open, the directory open in the Philippines ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const makati = (await api(admin, 'GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })

const lin = await customer('林老板')
const wu = await customer('小吴')
const name = `林记搬家 ${stamp}`
const e = await api(lin, 'POST', '/customer/yp', { kind: 'business', own: true, category: 'movers', name, phones: [`+63917${digits7()}`],
  place_mode: 'shop', address: 'Jupiter St 12, Makati', at: [MAKATI.latitude + 0.002, MAKATI.longitude], hours: { mode: '24h' }, notes_ok: true, not_same: true })
// a new account's waits for the platform
const r = await api(admin, 'GET', `/admin/community/yp?tab=review&q=${e.code}&country=&offset=0`)
const w = r.entries.find(x => x.code === e.code)
if (w?.case_id) await api(admin, 'POST', `/admin/community/cases/${w.case_id}/decide`, { decision: 'keep' })
const code = e.code

// ---- 咨询: the first message opens the chat ----
await wu.goto(`${BASE}/directory/${code}`)
await wu.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
expect((await wu.innerText(tid('yp-chat'))).includes('咨询'), 'its page offers 咨询')
await wu.click(tid('yp-chat'))
await wu.waitForSelector(tid('yp-chat-sheet'))
expect(await wu.isDisabled(tid('yp-chat-send')), 'nothing goes before words are written')
await wu.fill(tid('yp-chat-input'), '你好，周六上午能搬吗？两房一厅')
await shot(wu, 'yp-ask-01-first')
await wu.click(tid('yp-chat-send'))
await wu.waitForURL(u => /^\/me\/yp-chats\/\d+$/.test(u.pathname))
const chatPath = new URL(wu.url()).pathname
await wu.waitForSelector(`${tid('yp-chat-page')}[data-side=asker]`)
await wu.waitForSelector(`${tid('deal-msg')}:has-text("周六上午能搬吗")`)
expect((await wu.innerText(tid('yc-entry'))).includes(name), 'the entry is pinned on top')
step('咨询 on an entry: the first message opens the chat, the entry pinned on top')

// ---- the keeper: in 消息, the chat, a deposit asked ----
await lin.goto(BASE + '/messages')
const row = `${tid('yp-chat-row')}[data-id="${chatPath.split('/').pop()}"]`
await lin.waitForSelector(row)
expect((await lin.innerText(row)).includes('周六上午能搬吗'), 'the inbox says the last message')
expect((await lin.innerText(row)).includes(name), 'and the entry asked about')
await lin.click(row)
await lin.waitForURL(u => u.pathname === chatPath)
await lin.waitForSelector(`${tid('yp-chat-page')}[data-side=keeper]`)
await lin.fill(tid('deal-input'), '可以的，先付定金 300 我给你留车')
await lin.click(tid('deal-send'))
await lin.waitForSelector(`${tid('deal-msg')}:has-text("先付定金 300")`)
expect(!(await lin.$(tid('deal-tip'))), 'the keeper reads no warning under their own words')
await shot(lin, 'yp-ask-02-keeper')
step('the keeper finds it in 消息 and answers')

await wu.reload()
await wu.waitForSelector(`${tid('deal-msg')}:has-text("先付定金 300")`)
await wu.waitForSelector(tid('deal-tip'))
await shot(wu, 'yp-ask-03-asker-warned')
// a link does not go
await wu.fill(tid('deal-input'), '我发个地址 https://bit.ly/abc')
await wu.click(tid('deal-send'))
await wu.waitForSelector(tid('deal-error'))
expect(!(await wu.$(`${tid('deal-msg')}:has-text("bit.ly")`)), 'the link was not sent')
// the entry's page opens the same chat again
await wu.goto(`${BASE}/directory/${code}`)
await wu.waitForSelector(`${tid('yp-chat')}:has-text("继续咨询")`)
await wu.click(tid('yp-chat'))
await wu.waitForURL(u => u.pathname === chatPath)
step('the asker reads the warning under a deposit; a link does not go; 继续咨询 opens the same chat')

// ---- 分享: the link, the QR, a card in a group of one's own ----
const groupName = `邻居群 ${stamp}`
const gid = (await api(wu, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
await wu.goto(`${BASE}/directory/${code}`)
await wu.waitForSelector(`${tid('yp-entry')}[data-state=live]`)
await wu.click(tid('yp-menu'))
await wu.click(tid('yp-share-open'))
await wu.waitForSelector(tid('yp-share-qr'))
expect((await wu.inputValue(tid('yp-share-link'))).endsWith(`/directory/${code}`), 'its link')
await shot(wu, 'yp-ask-04-share')
await wu.click(tid('yp-share-group'))
const grow = `${tid('stg-group')}[data-id="${gid}"]`
await wu.waitForSelector(grow)
await wu.click(grow)
await wu.fill(tid('stg-words'), '搬家找这家')
await wu.click(tid('stg-send'))
await wu.waitForSelector(tid('stg-done'))
await wu.click(tid('stg-open'))
await wu.waitForURL(u => u.pathname === `/groups/${gid}`)
await wu.waitForSelector(`${tid('card-yp')}[data-state=ok]`)
expect((await wu.innerText(tid('card-yp'))).includes(name), 'the card names the entry')
await shot(wu, 'yp-ask-05-card')
await wu.click(tid('card-yp'))
await wu.waitForURL(u => u.pathname === `/directory/${code}`)
step('分享: the link and QR, and a card in one’s own group that opens the entry')

// ---- deleted: the chat is only read ----
await api(lin, 'DELETE', `/customer/yp/${code}`)
await wu.goto(BASE + chatPath)
await wu.waitForSelector(`${tid('yp-chat-page')}[data-gone="1"]`)
await wu.waitForSelector(tid('yc-gone'))
expect(!(await wu.$(tid('deal-input'))), 'no box once the entry is gone')
step('an entry deleted leaves its chat to be read')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('yp-ask: all good')

})().catch(e => { console.error(e); process.exit(1) })
