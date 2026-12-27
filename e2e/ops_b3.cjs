// 平台运营接口第三批的页面 in a real browser (docs/OPS_API_DESIGN.md §23.11).
// A script with an ops key writes to Ann as an account, a model's words: her
// messages list has the conversation with the account's purple label; the
// page says at the top who it is, the model's first words say it is one,
// “AI 回复” under them. She answers; the script reads it. She taps 转人工:
// the script may no longer write, 冷启动 › 私聊 lists it as asked for, an
// administrator answers and hands it back. The account's page opens the same
// chat from 私聊. The account writes to the store Makati: the desk's list and
// the pane say 平台运营号, the store answers and the script reads it. Ann
// writes to the platform's support; the script answers as the platform with
// AI: her chat says what it is and marks it; handed over, the back office
// shows it with “程序交给了人工” and hands it back. The settings have the four
// numbers of messages; 不再接收运营号消息 turns off the switch.
// Usage: BASE_URL=http://localhost:8080 node e2e/ops_b3.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource|WebSocket/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
// the script: the key in the header, every write with its Idempotency-Key
let token = ''
let writes = 0
async function ops(method, path, body) {
  const headers = { Authorization: 'Bearer ' + token }
  if (method !== 'GET') { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = `e2e-ops3-${stamp}-${++writes}` }
  for (let i = 0; ; i++) {
    const r = await fetch(BASE + '/ops/v1' + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
    const t = await r.text()
    if (r.status === 429 && /RATE_LIMITED/.test(t) && i < 6) { await new Promise(res => setTimeout(res, 1500)); continue }
    return { status: r.status, body: t ? JSON.parse(t) : {} }
  }
}
const opsOK = async (method, path, body) => {
  const r = await ops(method, path, body)
  if (r.status >= 300) throw new Error(`${method} /ops/v1${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const phoneSize = { width: 390, height: 844 }
const until = async (what, fn, ms = 10000) => {
  for (const end = Date.now() + ms; Date.now() < end;) { if (await fn()) return; await new Promise(r => setTimeout(r, 300)) }
  throw new Error('waited in vain: ' + what)
}

// ---- the platform: an account in Makati, a key that may write messages and answer support ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const opsRulesBefore = (await api(admin, 'GET', '/admin/ops/rules')).rules
await api(admin, 'PUT', '/admin/ops/rules', { ...opsRulesBefore, off: false })
const made = await api(admin, 'POST', '/admin/ops/keys', { name: `E2E 第三批 ${stamp}`, perms: ['accounts', 'chat', 'support'], account_ids: [], plaza_ids: [],
  allowed_ips: ['127.0.0.1', '::1'], expires_at: new Date(Date.now() + 30 * 86400000).toISOString(), note: '', password: 'demo1234' })
token = made.token
const keyId = made.key.id
const acct = (await opsOK('POST', '/accounts/batch', { accounts: [{ ref: `e2e3-${stamp}`, name: `河马生活助手 ${stamp}`, plaza_id: makati.id,
  topic: '生活问答', intro: '回答马尼拉生活里的问题。' }] })).results[0].account
expect(acct?.id, 'the account is made')
step(`the platform: key #${keyId} with messages and support, account ${acct.name}`)

// ---- Ann, and the account writing to her as a model ----
const ann = await open(phoneSize)
await ann.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
await ann.waitForURL(u => u.pathname === '/account/login')
await ann.fill(tid('login-phone'), phone())
await ann.check(tid('login-agree'))
await ann.click(tid('login-send'))
await ann.waitForURL(u => u.pathname === '/me')
const annName = `安妮${stamp}`
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: annName, age_min: 0 })
const annHandle = (await api(ann, 'GET', '/customer/community')).handle
const annId = (await api(ann, 'GET', '/customer/me')).id
const hello = `你好，看到你在广场问 ACR I-Card，移民局各分局的地址整理在黄页里了。e2e${stamp}`
const started = await opsOK('POST', '/chats', { as: acct.id, handle: annHandle, body: hello, ai: true })
const chatId = started.chat_id
expect(chatId > 0, `the chat is begun: ${JSON.stringify(started)}`)

await ann.goto(BASE + '/messages')
const row = ann.locator(`${tid('ops-chat-row')}[data-id="${chatId}"]`)
await row.waitFor()
expect((await row.innerText()).includes(acct.name), 'the row names the account')
expect(await row.locator(tid('ops-badge')).count() === 1, 'with its purple label')
expect(await row.locator(tid('ops-chat-unread')).count() === 1, 'unread')
await row.click()
await ann.waitForURL(u => u.pathname === `/me/ops-chats/${chatId}`)
const page = ann.locator(tid('ops-chat-page'))
await page.waitFor()
expect((await ann.locator(tid('oc-note')).innerText()).includes('对方是河马平台的运营账号'), 'who it is, at the top')
await ann.locator(`${tid('deal-event')}[data-event=ops_ai]`).waitFor()
expect((await ann.locator(`${tid('deal-event')}[data-event=ops_ai]`).innerText()).includes('我是河马的 AI 助手'), 'the model says what it is')
await ann.locator(tid('deal-msg')).filter({ hasText: hello }).waitFor()
expect(await ann.locator(tid('deal-ai')).count() === 1, 'AI 回复 under its words')
expect((await ann.locator(tid('oc-sub')).innerText()).includes('回答不对可以说“转人工”'), 'how to ask for a person')
await shot(ann, 'ops-b3-chat')
step('Ann: the account’s message in her list with its label; the chat says who it is, AI 回复 and its first words')

const answer = `好啊，我在 Makati e2e${stamp}`
await ann.fill(tid('deal-input'), answer)
await ann.click(tid('deal-send'))
await ann.locator(`${tid('deal-msg')}[data-mine=true]`).filter({ hasText: answer }).waitFor()
await until('the script reads her answer', async () => (await opsOK('GET', `/chats/${chatId}/messages`)).messages.some(m => m.body === answer && !m.mine))
const second = `移民局 Makati 分局周一上午人最多，建议周二到周四早上去。e2e${stamp}`
await opsOK('POST', `/chats/${chatId}/messages`, { body: second, ai: true })
await ann.reload()
await ann.locator(tid('deal-msg')).filter({ hasText: second }).waitFor()
expect(await ann.locator(tid('deal-ai')).count() === 2, 'each of the model’s messages is marked')
step('Ann answers, the script reads it and answers again')

await ann.click(tid('oc-human'))
await ann.locator(`${tid('deal-event')}[data-event=ops_human]`).waitFor()
await until('the page says a person answers', async () => (await ann.locator(tid('oc-sub')).innerText()).includes('平台的工作人员在回复'))
expect(await ann.locator(tid('oc-human')).count() === 0, 'no 转人工 once asked')
const refused = await ops('POST', `/chats/${chatId}/messages`, { body: `我再补充一下 e2e${stamp}` })
expect(refused.status === 409 && refused.body.error?.code === 'OPS_CHAT_HUMAN', `the script may not write now: ${refused.status} ${JSON.stringify(refused.body)}`)
step('Ann taps 转人工: passed on, the script may only read')

// ---- 冷启动 › 私聊: the platform's people answer and hand it back ----
await admin.goto(BASE + '/admin/community/cold-start?tab=chats')
const crow = admin.locator(`${tid('occ-list')} tr[data-chat="${chatId}"]`)
await crow.waitFor()
expect((await crow.locator(tid('occ-human-tag')).innerText()) === '顾客要求转人工', 'it is asked for')
await crow.click()
await admin.locator(`${tid('occ-chat')}[data-human="1"]`).waitFor()
await admin.locator(tid('occ-chat')).getByText(answer).waitFor()
const human = `您好，我是平台的小林，ACR I-Card 换发要带护照原件。e2e${stamp}`
await admin.fill(tid('occ-body'), human)
await admin.click(tid('occ-send'))
await admin.locator(tid('occ-chat')).getByText(human).waitFor()
await shot(admin, 'ops-b3-admin-chats')
await ann.reload()
await ann.locator(tid('deal-msg')).filter({ hasText: human }).waitFor()
await admin.click(tid('occ-handback'))
await admin.locator(`${tid('occ-chat')}[data-human=""]`).waitFor()
await opsOK('POST', `/chats/${chatId}/messages`, { body: `还有别的问题随时问我。e2e${stamp}` })
step('冷启动 › 私聊: asked for, answered by the platform, handed back to the script')

// ---- the account's page opens the same chat ----
await ann.goto(BASE + `/u/${encodeURIComponent(acct.handle)}`)
await ann.click(tid('person-ops-chat'))
await ann.waitForURL(u => u.pathname === `/me/ops-chats/${chatId}`)
step('the account’s page: 私聊 opens the same chat')

// ---- the account writes to the store ----
const toStore = `你好，河马平台在整理 Makati 的黄页，想确认一下贵店的营业时间。e2e${stamp}`
const sc = await opsOK('POST', '/store-chats', { as: acct.id, store: 'makati', body: toStore })
const desk = await open({ width: 1280, height: 800 })
await login(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.waitForSelector(tid('messages-page'))
const srow = desk.locator(tid('chat-row'), { hasText: toStore })
await srow.waitFor()
expect(await srow.locator(tid('chat-row-ops')).innerText() === '平台运营号', 'the row says 平台运营号')
await srow.click()
await desk.locator(tid('chat-with-ops')).waitFor()
await desk.waitForSelector(tid('chat-pane') + '[data-state=on]')
const storeSays = `每天 10 点到 22 点 e2e${stamp}`
await desk.fill(tid('chat-input'), storeSays)
await desk.press(tid('chat-input'), 'Enter')
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
await shot(desk, 'ops-b3-store')
await until('the script reads the store’s answer', async () => (await opsOK('GET', `/store-chats/${sc.chat_id}/messages`)).messages.some(m => m.sender === 'store' && m.body === storeSays))
step('the store: 平台运营号 in its list and pane; it answers and the script reads it')

// ---- the platform's support, answered by the program ----
await ann.goto(BASE + '/me/support/chat')
await ann.waitForSelector(tid('chat-pane') + '[data-state=on]')
const asks = `昨天那单少送了一杯奶茶 e2e${stamp}`
await ann.fill(tid('chat-input'), asks)
await ann.click(tid('chat-send'))
await ann.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
let thread = null
await until('the script finds her conversation', async () => {
  thread = (await opsOK('GET', '/support/threads?unread=1')).threads.find(x => x.name === annName)
  return !!thread
})
expect(thread.kind === 'customer' && !thread.human, `her conversation: ${JSON.stringify(thread)}`)
const read = await opsOK('GET', `/support/threads/${thread.id}/messages`)
expect(read.can_write && read.messages.some(m => m.body === asks), 'the script reads her question')
const aiSays = `请问是哪一张订单？我帮你查一下。e2e${stamp}`
await opsOK('POST', `/support/threads/${thread.id}/messages`, { body: aiSays, ai: true })
await ann.locator(tid('chat-msg')).filter({ hasText: aiSays }).waitFor()
await ann.locator(tid('chat-ai-first')).waitFor()
expect((await ann.locator(tid('chat-ai')).innerText()) === 'AI 回复', 'AI 回复 in her support chat')
await shot(ann, 'ops-b3-support')
await opsOK('POST', `/support/threads/${thread.id}/handoff`)
await admin.goto(BASE + `/admin/support?party=c_${annId}`)
await admin.locator(`${tid('as-api-human')}[data-why=script]`).waitFor()
await admin.click(tid('as-handback'))
await admin.locator(tid('as-api-human')).waitFor({ state: 'detached' })
expect((await opsOK('GET', `/support/threads/${thread.id}/messages`)).can_write, 'the program has it again')
step('support: the program answers as the platform with AI marked; handed over, the back office hands it back')

// ---- the settings, and Ann turning them all off ----
await admin.goto(BASE + '/admin/community/cold-start?tab=rules')
await admin.locator(`${tid('ocs-rules')} input[data-rule=chat_day]`).waitFor()
for (const k of ['chat_key_day', 'chat_all_day', 'chat_first']) expect(await admin.locator(`input[data-rule=${k}]`).count() === 1, `the setting ${k}`)
await ann.goto(BASE + `/me/ops-chats/${chatId}`)
await ann.click(tid('oc-off'))
await until('she is told', async () => (await ann.locator(tid('oc-toast')).count()) === 1 && (await ann.locator(tid('oc-toast')).innerText()).includes('已关掉'))
const priv = await api(ann, 'GET', '/customer/community/privacy')
expect(priv.ops_ok === false, 'the switch is off')
step('冷启动 › 设置 has the four numbers of messages; 不再接收运营号消息 turns off the switch')

await api(admin, 'POST', `/admin/ops/accounts/${acct.id}/close`, { reason: 'e2e 用完了' })
await api(admin, 'POST', `/admin/ops/keys/${keyId}/revoke`, { reason: 'e2e 用完了', password: 'demo1234' })
await api(admin, 'PUT', '/admin/ops/rules', opsRulesBefore)

if (errors.length) {
  console.log(errors.join('\n'))
  throw new Error(`${errors.length} errors on the pages`)
}
await browser.close()
console.log('ops_b3: all good')
})().catch(e => { console.error(e); process.exit(1) })
