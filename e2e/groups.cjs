// Customer groups in a real browser (docs/CUSTOMER_GROUP_DESIGN.md, first
// batch): the owner makes a group and writes a notice; a customer with an
// order finds it on the store page, joins, passes the community gate and
// speaks, @-ing the store; the desk sees "@me", answers with a quote and an
// @, mutes the customer and lets them speak again; the customer finds the
// group in their messages, sends a sticker and reports a message; the
// platform sees the report with the messages around it, and pauses the
// group's offers from its "客户群" tab, which the desk then shows.
// Usage: BASE_URL=http://localhost:8080 node e2e/groups.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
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
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
const stamp = Date.now() % 100000

// ---- the owner makes a group ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
// a group left by another run goes first, so this one is the brand's default
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
await owner.goto(BASE + '/merchant/groups')
await owner.waitForSelector(tid('group-desk'))
await owner.waitForSelector(tid('nav-groups'))
// nothing open: the empty side, as on the customer messages page
await owner.waitForSelector(tid('gd-empty'))
await owner.click(tid('gd-new'))
await owner.waitForSelector(tid('gd-make'))
const name = `粉丝群 e2e${stamp}`
await owner.fill(tid('gd-make-name'), name)
await owner.click(tid('gd-make-go'))
await owner.waitForSelector(`${tid('gd-name')}:has-text("${name}")`)
const code = (await owner.locator(tid('gd-code')).innerText()).trim()
expect(/^[a-z0-9]+$/.test(code), `a group code: ${code}`)
// no slow mode, so the customer may write twice in a row; a notice
await owner.selectOption(tid('gd-slow'), '0')
await owner.fill(tid('gd-notice'), `本周满 300 减 30 e2e${stamp}`)
await owner.click(tid('gd-save'))
await owner.waitForSelector(`${tid('gd-note')}:has-text("已保存")`)
// the title's "⋯" holds the notice and "mute everyone"
await owner.click(tid('gd-more'))
await owner.waitForSelector(tid('gd-mute-all'))
await owner.click('.dk-menu-mask')
await owner.waitForSelector(tid('gd-more-menu'), { state: 'detached' })
await shot(owner, 'grp-01-desk-new')
step(`the owner makes "${name}" (code ${code}), no slow mode, with a notice; "⋯" holds "mute everyone"`)

// ---- a customer with an order finds it on the store page and joins ----
const deskOrder = async (no) => {
  for (const scope of ['active', 'history']) {
    const l = await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)
    const o = l.orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
    if (o) return o
  }
  throw new Error(`order ${no} is not on the desk`)
}
async function finish(no) {
  let o = await deskOrder(no)
  o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
  o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
}
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '群友小林')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
await cust.waitForSelector(tid('group-order-card'))
await finish((await cust.locator(tid('order-no')).innerText()).trim())
step('the order page offers the group; the order is picked up')

await cust.goto(BASE + '/s/makati')
await cust.waitForSelector(tid('group-entry'))
await shot(cust, 'grp-02-store-entry')
await cust.click(tid('group-entry'))
await cust.waitForURL(/\/g\/[a-z0-9]+\?from=store$/)
await cust.waitForSelector(`${tid('gj-name')}:has-text("${name}")`)
await shot(cust, 'grp-03-join')
await cust.click(tid('gj-join'))
await cust.waitForURL(/\/groups\/\d+$/)
const gid = Number(new URL(cust.url()).pathname.split('/').pop())
await cust.waitForSelector(tid('gc-welcome'))
expect((await cust.locator(tid('gc-notice')).innerText()).includes(`e2e${stamp}`), 'the notice under the bar')
step(`the store page leads to the code's page; one tap and the customer is in group #${gid}, with the welcome and the notice`)

// the desk leaves the group: what comes is not on its screen, so not read (docs/READ_RECEIPT_DESIGN.md §4)
await owner.goto(BASE + '/merchant/groups')
await owner.waitForSelector(tid('gd-empty'))
// ---- speaking: the community gate the first time, then an @ of the store ----
const said = `今天还有卤肉饭吗 e2e${stamp}`
await cust.click(tid('gc-plus'))
await cust.click(tid('gc-at-store'))
await cust.waitForSelector(tid('gc-answering'))
await cust.fill(tid('gc-input'), said)
await cust.click(tid('gc-send'))
const gate = cust.locator(tid('community-gate'))
await gate.or(cust.locator(`${tid('gm')}[data-mine=true]:has-text("${said}")`)).first().waitFor()
if (await gate.isVisible()) {
  await cust.check(tid('gate-age'))
  await cust.check(tid('gate-rules'))
  await cust.fill(tid('gate-name'), '群友小林')
  await cust.click(tid('gate-ok'))
}
const mineMsg = cust.locator(`${tid('gm')}[data-mine=true]:has-text("${said}")`)
await mineMsg.waitFor()
expect((await mineMsg.locator('.gm-at').innerText()).startsWith('@'), 'the @ of the store shows')
await shot(cust, 'grp-04-chat')
step('the first words go through the community gate; the message @-ing the store is in the group')

// ---- the desk: "@me", a quote with an @, then a mute and back ----
await owner.waitForSelector(`${tid('gd-row')}[data-id="${gid}"] ${tid('gd-row-ats')}`, { timeout: 40000 })
await owner.waitForSelector(`${tid('nav-group-ats')}`, { timeout: 70000 })
expect(await mineMsg.locator(`${tid('msg-meta')}[data-tick=sent]`).count() === 1, 'one ✓: the store has not seen it yet')
await owner.click(`${tid('gd-row')}[data-id="${gid}"]`)
const theirs = owner.locator(`${tid('gm')}:not([data-staff=true]):has-text("${said}")`)
await theirs.waitFor({ timeout: 40000 })
await theirs.locator('.gm-bub').click()
await owner.click(tid('gd-quote'))
await theirs.locator('.gm-bub').click()
await owner.click(tid('gd-at'))
const answer = `有的，还剩 6 份 e2e${stamp}`
await owner.fill(tid('gd-input'), answer)
await owner.click(tid('gd-send'))
const ours = owner.locator(`${tid('gm')}[data-staff=true]:has-text("${answer}")`)
await ours.waitFor()
expect(await ours.locator(tid('gm-quote')).count() === 1, 'the answer quotes the question')
await shot(owner, 'grp-05-desk-answer')
const back = cust.locator(`${tid('gm')}[data-staff=true]:has-text("${answer}")`)
await back.waitFor({ timeout: 40000 })
expect((await back.locator('.gm-at').innerText()).includes('群友小林'), 'the customer sees the @ of them')
// the staff carry the "商家" badge, the customers never (docs/IM_UX_DESIGN.md §12.5)
expect(await cust.locator(`${tid('gm')}[data-staff=true] ${tid('merchant-badge')}`).count() > 0, 'the staff speak with the merchant badge')
expect(await cust.locator(`${tid('gm')}:not([data-staff=true]) ${tid('merchant-badge')}`).count() === 0, 'no customer has the merchant badge')
step('the desk shows "@me", answers with a quote and an @; the customer sees it')

// ---- read receipts (docs/READ_RECEIPT_DESIGN.md §7): the store saw the
// question, ✓✓ and "店员已看过", never who; the desk sees who saw it, and how
// many of the members read its answer (the customer is the only one) ----
await mineMsg.locator(`${tid('msg-meta')}[data-tick=read]`).waitFor({ timeout: 40000 })
await mineMsg.locator('.gm-bub').click({ button: 'right' })
const receipt = await cust.locator(tid('msg-receipt')).innerText()
expect(receipt.includes('店员已看过') && receipt.includes('群里谁看过不显示') && !/owner|看过 \d/.test(receipt), `the customer sees only that the store saw it: ${receipt}`)
await cust.keyboard.press('Escape')
await cust.waitForSelector(tid('msg-receipt'), { state: 'detached' })
const seenLine = owner.locator(tid('gd-seen'))
await seenLine.waitFor({ timeout: 40000 })
expect(/看过/.test(await seenLine.innerText()), 'under the question: who at the store saw it, and when')
// the customer looks at the answer: read once it is on screen and they are looking (§4)
await cust.bringToFront()
await cust.hover(tid('gc-list'))
await ours.locator(`${tid('gm-views')}[data-of="1"][data-read="1"]`).waitFor({ timeout: 60000 })
expect((await ours.locator(tid('gm-views')).innerText()).includes('1/1 已读'), 'the answer: 1/1 read')
expect(await cust.locator(tid('gm-views')).count() === 0, 'the customer never sees the count')
await shot(owner, 'grp-05c-desk-read')
// 标为未读: the whole store sees a dot on the group; opening it takes it away
await owner.click(tid('gd-more'))
await owner.click(tid('gd-mark'))
const markedRow = `${tid('gd-row')}[data-id="${gid}"]`
await owner.waitForSelector(`${markedRow} ${tid('gd-row-marked')}`, { timeout: 20000 })
await owner.click(markedRow)
await owner.waitForSelector(`${markedRow}[data-marked]`, { state: 'detached', timeout: 20000 })
step('read receipts: the customer\'s question is ✓✓ "店员已看过" (never who); the desk sees who saw it and "1/1 已读" under its answer; 标为未读 puts a dot on the group until it is opened')

// ---- a reaction, counted, and a recall (docs/IM_UX_DESIGN.md §6.8, §6.9) ----
await back.click({ button: 'right' })
await cust.click(`${tid('msg-react')}[data-e="👍"]`)
await back.locator(`${tid('msg-react-pill')}[data-e="👍"][aria-pressed=true]`).waitFor()
const slip = `明天还有吗 e2e${stamp}`
await cust.fill(tid('gc-input'), slip)
await cust.click(tid('gc-send'))
const slipMsg = cust.locator(`${tid('gm')}[data-mine=true]:has-text("${slip}")`)
await slipMsg.waitFor()
await cust.waitForFunction(s => [...document.querySelectorAll('[data-testid=gm][data-mine=true]')].some(e => e.textContent.includes(s) && Number(e.dataset.seq) < 9e15), slip)
await slipMsg.locator('.gm-bub').click()
await cust.click(tid('gc-recall'))
await cust.waitForSelector(`${tid('gm-deleted')}[data-recalled=true]`)
await cust.click(tid('gm-reedit'))
expect((await cust.inputValue(tid('gc-input'))).includes(slip), 'the recalled words are back in the box')
await cust.fill(tid('gc-input'), '')
await owner.waitForSelector(`${tid('gm-deleted')}[data-recalled=true]`, { timeout: 40000 })
await shot(cust, 'grp-05b-actions')
step('the customer reacts to the answer (counted) and takes a message back; the desk sees it was recalled')

await theirs.locator('.gm-bub').click()
await owner.click(tid('gd-mute'))
await owner.click(`${tid('gd-mute-menu')} [data-min="10"]`)
await cust.waitForSelector(`${tid('gc-closed')}[data-why=muted]`, { timeout: 40000 })
await shot(cust, 'grp-06-muted')
await owner.click(tid('gd-t-members'))
const member = owner.locator(tid('gd-member')).first()
await member.locator('.gd-mem-row').click()
await member.locator(tid('gd-member-mute')).selectOption('0')
await cust.waitForSelector(tid('gc-input'), { timeout: 40000 })
step('a mute of 10 minutes closes the customer\'s box with the time; the member page lets them speak again')

// ---- the customer: the group in their messages, a sticker, a report ----
await cust.goto(BASE + '/messages')
const groupRow = cust.locator(`${tid('group-row')}[data-id="${gid}"]`)
await groupRow.waitFor()
expect((await groupRow.innerText()).includes(name), 'the group is in the list')
await shot(cust, 'grp-07-messages')
await groupRow.click()
await cust.waitForSelector(tid('gc-list'))
await cust.click(tid('gc-stickers'))
await cust.click(tid('sticker-tab-static'))
await cust.locator(`${tid('sticker-cell')}[data-kind=static]`).first().click()
await cust.waitForSelector(`${tid('gm')}[data-mine=true][data-kind=sticker]`)
await back.locator('.gm-bub').click()
await cust.click(tid('gc-report'))
await cust.click('[data-reason=spam]')
await cust.click(tid('grp-report-send'))
await cust.waitForSelector(`${tid('gc-notice-line')}:has-text("已收到举报")`)
step('the group is in the customer\'s messages; a sticker goes in; a message is reported')

// ---- the platform: the report with what was around it, and the group's tab ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/community')
await admin.waitForSelector(tid('community-queue'))
await admin.selectOption('.cyq-bar select >> nth=0', 'gmsg')
const kase = admin.locator(tid('cyq-case'), { hasText: answer })
await kase.first().click()
await admin.waitForSelector(tid('cyq-around'))
expect((await admin.locator(tid('cyq-body')).innerText()).includes(answer), 'the reported words')
expect((await admin.locator(tid('cyq-around')).innerText()).includes(said), 'the messages around it')
await shot(admin, 'grp-08-queue')
await admin.click(tid('cyq-group'))
// the platform says why it opens the group's messages (docs/SECURITY_DESIGN.md SEC-8)
await admin.click(tid('view-reason-report'))
await admin.click(tid('view-reason-open'))
await admin.waitForSelector(tid('cyg-detail'))
await admin.click(tid('cyg-pause7'))
await admin.waitForSelector(`${tid('cyg-note')}:has-text("已处理")`)
await admin.waitForSelector(tid('cyg-unpause'))
await shot(admin, 'grp-09-admin')
await owner.reload()
await owner.waitForSelector('.gd-banner:has-text("暂停")')
step('the platform sees the report with the messages around it, and pauses the group\'s offers; the desk shows it')

// the store's phone: one column, the group list first
await owner.setViewportSize({ width: 390, height: 844 })
await owner.goto(BASE + '/merchant/groups')
await owner.waitForSelector(tid('gd-row'))
await shot(owner, 'grp-10-desk-phone')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('groups: all good')
})().catch(e => { console.error(e); process.exit(1) })
