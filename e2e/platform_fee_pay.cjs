// Paying the platform's fee (docs/PLATFORM_FEE_DESIGN.md §13.2, the second
// batch): the platform sets an account to pay into; a store that owes a fee
// transfers the money and says so on 财务 → 平台服务费 with a screenshot;
// nothing changes until the platform confirms what arrived. Then the
// platform's own changes: what arrived was less than said, the rest is taken
// off, a receipt for cash, paying back what was paid ahead, a correction;
// the months of the book; a payment withdrawn, and one sent back.
// Every amount on a page is the server's (FW10).
// Usage: BASE_URL=http://localhost:8080 node e2e/platform_fee_pay.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// the amount a page shows, in cents, whatever the money's sign and separators
const cents = (s) => Math.round(parseFloat(s.replace(/[^0-9.]/g, '')) * 100)
const major = (c) => (c / 100).toFixed(2)
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return async (method, path, data, headers = {}) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
    return r.json()
  }
}
try {
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  owner.on('dialog', d => d.accept())
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const store = await ownerApi('GET', '/stores/makati')
  const bid = store.branch.id
  const book = async () => {
    const s = await ownerApi('GET', `/merchant/branches/${bid}/fees`)
    return { sum: s, ...(s.books.find(b => b.currency === s.currency) || { due: 0, waiting: 0 }) }
  }
  const mid = (await book()).sum.merchant_id
  const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
  const photo = { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture }

  // ---- the platform: an account to pay into ----
  const title = 'GCash ' + String(Date.now()).slice(-6)
  await admin.goto(BASE + '/admin/fees?tab=accounts')
  await admin.waitForSelector(tid('afee-accounts'))
  await admin.fill(tid('afee-a-country'), 'ph')
  await admin.fill(tid('afee-a-title'), title)
  await admin.click(tid('afee-a-save'))
  await admin.waitForSelector(tid('afee-a-error')) // neither a number nor a code
  await admin.fill(tid('afee-a-holder'), 'Hippo Order Inc.')
  await admin.fill(tid('afee-a-no'), '0917 000 1234')
  await admin.setInputFiles(tid('afee-a-qr'), photo)
  await admin.waitForSelector(tid('afee-a-shot'))
  await admin.click(tid('afee-a-save'))
  const acct = admin.locator(`${tid('afee-account')}:has-text("${title}")`)
  await acct.waitFor()
  expect((await acct.innerText()).includes('PHP') && (await acct.innerText()).includes('0917 000 1234'), true, 'the account listed')
  await acct.locator('img.code').waitFor()
  await shot(admin, 'feepay1-admin-accounts')
  step('the platform adds an account to pay into: a number or a code is needed, the country gives the currency')

  // ---- an order from the mall, picked up: a fee is owed ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  for (const d of ['卤肉饭', '卤肉饭', '冰柠檬茶']) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
  await cust.click('.cartbar .btn.primary')
  await customerLogin(cust, '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'), { pickup: true })
  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  const no = (await cust.locator(tid('order-no')).innerText()).trim()
  let o = (await ownerApi('GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
  o = await ownerApi('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await ownerApi('POST', `/kitchen/items/${it.id}/ready`, {})
  o = await ownerApi('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await ownerApi('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
  // what the book says before anything is paid: the checks below are on what changes
  const b0 = await book()
  const owed = b0.due
  if (!(owed > 100)) throw new Error('the store should owe a fee by now, owes ' + owed)
  const months = async () => (await ownerApi('GET', `/merchant/branches/${bid}/fees/statements?currency=${b0.currency}`)).statements
  const m0 = (await months()).find(m => m.open) || { paid: 0, waived: 0, adjusted: 0 }

  // ---- the owner pays ----
  await owner.goto(BASE + '/merchant/fees')
  await owner.waitForSelector(tid('fees-cards'))
  await owner.click(tid('fees-pay'))
  await owner.waitForSelector(tid('fee-pay-account'))
  await owner.locator(`${tid('fee-pay-way')}:has-text("${title}")`).click()
  const way = await text(owner, tid('fee-pay-account'))
  expect(way.includes('0917 000 1234') && way.includes('Hippo Order Inc.'), true, 'the account shown: ' + way)
  expect((await text(owner, tid('fee-pay-memo'))).includes('M-' + mid), true, 'the note to write on the transfer')
  await owner.waitForSelector(`${tid('fee-pay-qr')}[src^="blob:"]`)
  expect(cents(await text(owner, tid('fee-pay-owed'))), owed, 'the sheet: owed now')
  expect(await owner.inputValue(tid('fee-pay-amount')), major(owed), 'the amount offered is all that is owed')
  await owner.click(tid('fee-pay-submit'))
  await owner.waitForSelector(tid('fee-pay-error')) // no reference yet
  await owner.fill(tid('fee-pay-ref'), 'AB12')
  await owner.setInputFiles(tid('fee-pay-photo'), photo)
  await owner.waitForSelector(tid('fee-pay-shot'))
  await shot(owner, 'feepay2-merchant-pay')
  await owner.click(tid('fee-pay-submit'))
  await owner.waitForSelector(tid('fees-notice'))
  await owner.waitForSelector(tid('fees-waiting'))
  const mine = owner.locator(`${tid('fee-payment')}[data-status=submitted]:has-text("AB12")`).first()
  await mine.waitFor()
  expect(cents(await mine.locator('td').nth(1).innerText()), owed, 'the payment listed')
  let b = await book()
  expect(JSON.stringify([b.due, b.waiting, b.waiting_amount]), JSON.stringify([owed, b0.waiting + 1, b0.waiting_amount + owed]), 'sent in: nothing is booked, one more waits')
  await shot(owner, 'feepay3-merchant-waiting')
  step(`the owner says ${major(owed)} was transferred, with the reference and a screenshot: it waits, what is owed stays`)

  // ---- the platform confirms what arrived: 1.00 less than said ----
  await admin.goto(BASE + '/admin/fees?tab=payments')
  const row = admin.locator(`${tid('afee-payment')}[data-merchant="${mid}"][data-status=submitted]:has-text("${title}")`).first()
  await row.waitFor()
  await admin.waitForSelector(tid('fees-badge'))
  expect((await row.innerText()).includes('AB12') && (await row.innerText()).includes(title), true, 'the payment as the platform reads it')
  const pid = (await adminApi('GET', `/admin/fees/payments?status=submitted&merchant_id=${mid}`)).payments.find(p => p.method === title).id
  const proof = await admin.request.get(`${BASE}/api/v1/admin/fees/payments/${pid}/proof`, { headers: { 'X-Session': 'admin' } })
  expect(proof.ok() && /image\/jpeg/.test(proof.headers()['content-type'] || ''), true, 'the screenshot, to the platform')
  await shot(admin, 'feepay4-admin-payments')
  await row.locator(tid('afee-p-confirm')).click()
  await admin.waitForSelector(tid('afee-p-sheet'))
  await admin.fill(tid('afee-p-amount'), major(owed - 100))
  await admin.click(tid('afee-p-do'))
  await admin.waitForSelector(tid('afee-p-sheet-error')) // another amount needs its reason
  await admin.fill(tid('afee-p-note'), '到账少 1.00')
  await admin.click(tid('afee-p-do'))
  await admin.waitForSelector(tid('afee-p-notice'))
  b = await book()
  expect(JSON.stringify([b.due, b.waiting, b.last_paid]), JSON.stringify([100, b0.waiting, owed - 100]), 'confirmed: what arrived comes off')
  await admin.selectOption(tid('afee-p-status'), 'confirmed')
  await admin.waitForSelector(`${tid('afee-payment')}[data-merchant="${mid}"][data-status=confirmed]:has-text("${title}") ${tid('afee-p-arrived')}`)
  step('the platform confirms 1.00 less than was said, with the reason: 1.00 is still owed')

  // ---- the platform's own changes to the merchant's book ----
  await admin.goto(BASE + `/admin/fees?tab=lines&merchant=${mid}&currency=${b.currency}`)
  await admin.waitForSelector(tid('afee-book'))
  const hand = async (what, fill, wantDue) => {
    await admin.click(tid('afee-hand-' + what))
    await admin.waitForSelector(`${tid('afee-hand')}[data-what=${what}]`)
    await fill()
    await admin.click(tid('afee-hand-save'))
    if (wantDue === null) return admin.waitForSelector(tid('afee-hand-error'))
    await admin.waitForSelector(tid('afee-hand'), { state: 'detached' })
    expect((await book()).due, wantDue, 'owed after ' + what)
  }
  const amount = (v, why) => async () => { await admin.fill(tid('afee-hand-amount'), v); await admin.fill(tid('afee-hand-note'), why) }
  // taking off more than is owed is refused, with how far it may go
  await hand('waive', amount('2', '尾数不收了'), null)
  expect(cents(await text(admin, tid('afee-hand-error'))), 100, 'at most what is owed can be taken off')
  await admin.fill(tid('afee-hand-amount'), '1')
  await admin.click(tid('afee-hand-save'))
  await admin.waitForSelector(tid('afee-hand'), { state: 'detached' })
  expect((await book()).due, 0, 'owed after the rest is taken off')
  // cash in hand: a receipt, all of it paid ahead
  await hand('receipt', async () => { await amount('10', '当面收的现金')(); await admin.fill(tid('afee-hand-method'), '现金') }, -1000)
  // paying back: at most what is paid ahead
  await hand('refund', amount('20', '退回预存'), null)
  expect(cents(await text(admin, tid('afee-hand-error'))), 1000, 'at most what is paid ahead can be paid back')
  await admin.fill(tid('afee-hand-amount'), '4')
  await admin.click(tid('afee-hand-save'))
  await admin.waitForSelector(tid('afee-hand'), { state: 'detached' })
  expect((await book()).due, -600, 'owed after 4.00 is paid back')
  // a correction: 1.00 less has to say of which order (review d70f746 B44-3),
  // and then it is on that order's fee; 7.00 more was due, of no order
  await hand('adjust', amount('100000', '多收了 1.00'), null)
  expect((await text(admin, tid('afee-hand-error'))).includes('订单'), true, 'less: of which order')
  await admin.fill(tid('afee-hand-amount'), '1')
  await admin.fill(tid('afee-hand-order'), no)
  await admin.click(tid('afee-hand-save'))
  await admin.waitForSelector(tid('afee-hand'), { state: 'detached' })
  expect((await book()).due, -700, 'owed after 1.00 less on the order')
  await hand('adjust', async () => { await admin.click(tid('afee-hand-more')); await amount('7', '少记了一单')() }, 0)
  const waived = admin.locator(`${tid('afee-line')}[data-kind=fee_waive]`).first()
  await waived.waitFor()
  expect((await waived.innerText()).includes('尾数不收了'), true, 'the reason on the line')
  await admin.click(tid('afee-months'))
  await admin.waitForSelector(`${tid('afee-book')} ${tid('fee-statement')}`)
  await shot(admin, 'feepay5-admin-book')
  step('taken off 1.00, a receipt of 10.00, 4.00 paid back, 1.00 less on the order and 7.00 more: each as far as the book allows, the merchant owes 0')

  // ---- the owner reads it all ----
  await owner.goto(BASE + '/merchant/fees')
  await owner.waitForSelector(tid('fees-last-paid'))
  expect(cents(await text(owner, `${tid('fees-due')} .v`)), 0, 'the page: owed now')
  expect(await owner.locator(tid('fees-waiting')).count(), b0.waiting ? 1 : 0, 'nothing more waits')
  for (const k of ['fee_pay', 'fee_waive', 'fee_refund', 'fee_adjust']) await owner.waitForSelector(`${tid('fees-line')}[data-kind=${k}]`)
  const off = await text(owner, `${tid('fees-line')}[data-kind=fee_waive]`)
  expect(off.includes('平台减免') && off.includes('尾数不收了'), true, 'the store reads why: ' + off)
  await shot(owner, 'feepay6-merchant-lines')
  await owner.click(tid('fees-tab-statements'))
  const month = owner.locator(tid('fee-statement')).first()
  await month.waitFor()
  // paid: what was confirmed and the receipt, less what was paid back
  const m1 = (await months()).find(m => m.open)
  expect(JSON.stringify([m1.paid - m0.paid, m1.waived - m0.waived, m1.adjusted - m0.adjusted, m1.closing]), JSON.stringify([owed - 100 + 1000 - 400, 100, 600, 0]),
    'the month: paid, taken off, corrected, owed at the end')
  const cells = await month.locator('td').allInnerTexts()
  expect(JSON.stringify([4, 6, 7, 8].map(i => cents(cells[i]))), JSON.stringify([m1.paid, m1.waived, m1.adjusted, 0]), 'the month as the page shows it')
  await shot(owner, 'feepay7-merchant-statement')
  await owner.click(tid('fees-tab-payments'))
  const done = owner.locator(`${tid('fee-payment')}[data-status=confirmed]:has-text("${title}")`)
  await done.waitFor()
  expect(cents((await done.innerText()).split('平台确认到账')[1]), owed - 100, 'the store reads what the platform confirmed')
  step('the store reads the payment as confirmed, every change with its reason, and the month of its book')

  // ---- a payment withdrawn, and one sent back ----
  const tag = String(Date.now()).slice(-4)
  const pay = async (ref) => {
    await owner.click(tid('fees-pay'))
    await owner.waitForSelector(tid('fee-pay-account'))
    await owner.fill(tid('fee-pay-amount'), '5')
    await owner.fill(tid('fee-pay-ref'), ref)
    await owner.setInputFiles(tid('fee-pay-photo'), photo)
    await owner.waitForSelector(tid('fee-pay-shot'))
    await owner.click(tid('fee-pay-submit'))
    await owner.waitForSelector(`${tid('fee-payment')}[data-status=submitted]:has-text("${ref}")`)
  }
  await pay('WD' + tag)
  await owner.locator(`${tid('fee-payment')}:has-text("WD${tag}") ${tid('fee-payment-withdraw')}`).click()
  await owner.waitForSelector(`${tid('fee-payment')}[data-status=withdrawn]:has-text("WD${tag}")`)
  await pay('RJ' + tag)
  await admin.goto(BASE + '/admin/fees?tab=payments')
  const back = admin.locator(`${tid('afee-payment')}[data-merchant="${mid}"][data-status=submitted]:has-text("RJ${tag}")`)
  await back.waitFor()
  await back.locator(tid('afee-p-reject')).click()
  await admin.waitForSelector(tid('afee-p-sheet'))
  await admin.fill(tid('afee-p-note'), '没有查到这笔转账')
  await admin.click(tid('afee-p-do'))
  await admin.waitForSelector(tid('afee-p-notice'))
  await owner.reload()
  await owner.click(tid('fees-tab-payments'))
  const sentBack = owner.locator(`${tid('fee-payment')}[data-status=rejected]:has-text("RJ${tag}")`)
  await sentBack.waitFor()
  expect((await sentBack.innerText()).includes('没有查到这笔转账'), true, 'the store reads why it was sent back')
  b = await book()
  expect(JSON.stringify([b.due, b.waiting]), JSON.stringify([0, b0.waiting]), 'withdrawn and sent back: nothing booked, nothing more waits')
  await shot(owner, 'feepay8-merchant-payments')
  step('a payment the owner withdraws and one the platform sends back with the reason book nothing')

  // the account is switched off: stores are not offered it any more
  await admin.goto(BASE + '/admin/fees?tab=accounts')
  await admin.locator(`${tid('afee-account')}:has-text("${title}") ${tid('afee-a-edit')}`).click()
  await admin.uncheck(tid('afee-a-active'))
  await admin.click(tid('afee-a-save'))
  await admin.waitForSelector(`${tid('afee-account')}[data-active=false]:has-text("${title}")`)
  const offered = (await ownerApi('GET', `/merchant/branches/${bid}/fees/pay-accounts`)).accounts
  expect(offered.some(a => a.title === title), false, 'an account switched off is not offered')
  step('an account switched off keeps its code and is not offered to stores')
} finally {
  await browser.close()
}
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('platform fee pay: all good')
})().catch(e => { console.error(e); process.exit(1) })
