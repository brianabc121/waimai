// Bills (docs/COUPON_DESIGN.md §8, §9): an order paid partly by a platform
// coupon shows on the store's bill with each discount, the summary sums each
// kind, the bill downloads as Excel, and the platform sees the store's line.
// The platform's coupon on an order goes into the merchant's balance the
// moment the order is completed (docs/PLATFORM_FEE_DESIGN.md §13.7), and the
// balance is kept apart from the platform service fees (§13.6): an
// administrator moves some of it to the merchant's fees with a note on each
// side, takes that back, and records a transfer.
// Usage: BASE_URL=http://localhost:8080 node e2e/bills.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : /^((kitchen|rider|zhang|wang)\d|e2e\d+$)/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return async (method, path, data) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
    return r.json()
  }
}
const cleanup = []
try {
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const store = await ownerApi('GET', '/stores/makati')
  const mid = (await ownerApi('GET', `/merchant/branches/${store.branch.id}/fees`)).merchant_id
  const none = { balance: 0, coupon_in: 0, taken_back: 0, paid_out: 0, to_fee: 0, fee_due: 0 }
  const board = async () => (await adminApi('GET', `/admin/merchant-balances?merchant=${mid}`)).balances.find(b => b.currency === 'PHP') ?? none
  const owed = async () => ((await ownerApi('GET', `/merchant/branches/${store.branch.id}/fees`)).books.find(b => b.currency === 'PHP') ?? { due: 0 }).due
  const before = await board(), owedBefore = await owed()

  // a platform coupon for a new customer, who orders with it
  const { id: batch } = await adminApi('POST', '/admin/coupons', { name: '账单测试券', value: 1000, valid_days: 7, source: 'manual', country_code: 'PH' })
  cleanup.push(() => adminApi('POST', `/admin/coupons/${batch}/status`, { status: 'ended' }))
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  for (const d of ['卤肉饭', '卤肉饭', '冰柠檬茶']) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
  await cust.click('.cartbar .btn.primary')
  const phone = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
  await customerLogin(cust, phone, { pickup: true })
  const given = await adminApi('POST', `/admin/coupons/${batch}/issue`, { phones: ['+63' + phone] })
  expect(given.given, 1, 'coupon given')
  await cust.reload()
  await cust.waitForSelector(tid('coupon-line'))
  await cust.fill('input[autocomplete=name]', '林先生')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  const no = (await cust.locator(tid('order-no')).innerText()).trim()
  // the store finishes it
  let o = (await ownerApi('GET', `/merchant/branches/${store.branch.id}/orders?scope=active`)).orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
  o = await ownerApi('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await ownerApi('POST', `/kitchen/items/${it.id}/ready`, {})
  o = await ownerApi('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await ownerApi('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
  step(`order ${no} used a ₱10 platform coupon and was picked up`)
  // its ₱10 is in the merchant's balance already, and took nothing off the fees
  const b0 = await board()
  expect([b0.balance - before.balance, b0.coupon_in - before.coupon_in].join(), '1000,1000', 'the coupon is in the balance as the order is picked up')
  expect(await owed() >= owedBefore, true, 'the coupon took something off the fees')
  step('the ₱10 is in the merchant\'s balance the moment the order is picked up; the fees owed did not go down')

  // ---- the store's bill ----
  await owner.goto(BASE + '/merchant/bills')
  await owner.waitForSelector(tid('bill-table'))
  await owner.selectOption(tid('bill-filter'), 'platform_free')
  const row = owner.locator(`${tid('bill-row')}[data-order="${o.id}"]`)
  await row.waitFor()
  expect((await row.innerText()).includes('+₱10'), true, 'platform coupon column')
  await row.click()
  await owner.waitForSelector(tid('bill-detail'))
  const detail = await text(owner, tid('bill-detail'))
  expect(detail.includes('平台券') && detail.includes('平台发放') && detail.includes('−₱10'), true, 'detail: ' + detail)
  await owner.selectOption(tid('bill-filter'), '')
  await row.waitFor()
  await row.click()
  await owner.waitForSelector(tid('bill-sum'))
  await shot(owner, 'c12-bill-orders')
  const href = await owner.getAttribute(tid('bill-export'), 'href')
  const x = await owner.request.get(BASE + href)
  expect(x.ok() && x.headers()['content-type'].includes('spreadsheet'), true, 'Excel download')
  step('the bill lists the order with each discount, filters by kind and downloads as Excel')

  await owner.click(tid('bill-tab-summary'))
  await owner.waitForSelector(tid('bill-kinds'))
  const plat = await text(owner, `${tid('bill-kinds')} [data-kind=platform_free]`)
  expect(/平台\s*\d+\s*₱/.test(plat), true, 'platform coupon row: ' + plat)
  await shot(owner, 'c13-bill-summary')
  const mine0 = owner.locator(`${tid('bill-balance')}[data-currency=PHP]`)
  await mine0.waitFor()
  const shown = await text(owner, `${tid('bill-balance')}[data-currency=PHP] ${tid('bill-balance-now')}`)
  expect(Math.round(Number(shown.replace(/[^0-9.]/g, '')) * 100), b0.balance, 'the balance on the store\'s bill: ' + shown)
  step('the summary sums each kind of discount and who pays for it, and shows the merchant\'s balance')

  // ---- the platform ----
  await admin.goto(BASE + '/admin/bills')
  await admin.waitForSelector(`${tid('abl-store')}:has-text("makati")`)
  await shot(admin, 'c14-admin-bills')
  await admin.click(tid('abl-tab-settle'))
  await admin.waitForSelector(tid('amb-balances'))
  await admin.waitForSelector(`${tid('abl-settlement')}, ${tid('abl-settlements')} td.muted`)
  await shot(admin, 'c15-admin-balances')
  step('the platform sees each store, the merchants\' balances and the coupon statements')

  // ---- the merchant's balance and its platform fees: two books ----
  const day = new Date().toISOString().slice(0, 10)
  {
    const mine = admin.locator(`${tid('amb-balance')}[data-merchant="${mid}"][data-currency=PHP]`)
    // moved by hand, with a note on each side
    await mine.locator(tid('amb-fee')).click()
    await admin.waitForSelector(`${tid('amb-form')}[data-kind=fee]`)
    expect(await admin.inputValue(tid('amb-note')), '用于充值商家服务费', 'the note on the balance\'s line')
    expect(await admin.inputValue(tid('amb-fee-note')), '商家余额充值', 'the note on the fee book\'s line')
    // the form starts at what is owed, or at the whole balance when nothing is
    const moved = b0.fee_due > 0 ? Math.min(b0.balance, b0.fee_due) : b0.balance
    expect(Math.round(Number(await admin.inputValue(tid('amb-amount'))) * 100), moved, 'the amount the form starts at')
    await shot(admin, 'c16-admin-balance-to-fee')
    await admin.click(tid('amb-save'))
    await admin.waitForSelector(tid('amb-form'), { state: 'detached' })
    const b1 = await board()
    expect([b1.balance, b1.to_fee, b1.fee_due].join(), [b0.balance - moved, b0.to_fee + moved, b0.fee_due - moved].join(), 'after the move')
    const w1 = admin.locator(`${tid('amb-withdrawal')}[data-kind=fee][data-status=done]`).first()
    await w1.waitFor()
    expect(await text(admin, `${tid('amb-withdrawal')}[data-kind=fee][data-status=done] ${tid('amb-w-note')}`), '商家余额：用于充值商家服务费', 'the balance\'s note')
    expect(await text(admin, `${tid('amb-withdrawal')}[data-kind=fee][data-status=done] ${tid('amb-w-fee-note')}`), '服务费：商家余额充值', 'the fee book\'s note')
    step(`an administrator moved ${moved / 100} of the balance to the merchant's fees: one line on each side, each with its note`)

    // the store reads both: its fee book has the payment in, its bill the withdrawal
    await owner.goto(BASE + '/merchant/fees')
    await owner.waitForSelector(tid('fees-lines'))
    const line = await text(owner, `${tid('fees-line')}[data-kind=fee_offset]`)
    expect(line.includes('商家余额充值'), true, 'the fee line: ' + line)
    await owner.goto(BASE + '/merchant/bills?tab=summary')
    await owner.waitForSelector(tid('bill-balance'))
    const out = await text(owner, `${tid('bill-withdrawal')}[data-kind=fee]`)
    expect(out.includes('提现充平台服务费') && out.includes('用于充值商家服务费'), true, 'the withdrawal on the bill: ' + out)
    await shot(owner, 'c17-bill-balance')
    step('the store sees the payment in its fee book and the withdrawal on its bill')

    // taken back: both books as before
    const id1 = await w1.getAttribute('data-id')
    await w1.locator(tid('amb-revoke')).click()
    await admin.fill(tid('amb-why'), 'e2e：转错了')
    await admin.click(tid('amb-revoke-save'))
    await admin.waitForSelector(`${tid('amb-withdrawal')}[data-id="${id1}"][data-status=revoked]`)
    const b2 = await board()
    expect([b2.balance, b2.to_fee, b2.fee_due].join(), [b0.balance, b0.to_fee, b0.fee_due].join(), 'after taking the move back')
    step('taken back with its reason: the balance and the fees are as before')

    // a transfer to the merchant, recorded with its reference, and taken back so the run can repeat
    await mine.locator(tid('amb-payout')).click()
    await admin.waitForSelector(`${tid('amb-form')}[data-kind=payout]`)
    await admin.fill(tid('amb-amount'), '1')
    await admin.fill(tid('amb-ref'), 'BDO-' + Date.now())
    await admin.click(tid('amb-save'))
    await admin.waitForSelector(tid('amb-form'), { state: 'detached' })
    const b3 = await board()
    expect([b3.balance, b3.paid_out, b3.fee_due].join(), [b0.balance - 100, b0.paid_out + 100, b0.fee_due].join(), 'after the transfer: the fees are not touched')
    const w2 = admin.locator(`${tid('amb-withdrawal')}[data-kind=payout][data-status=done]`).first()
    const id2 = await w2.getAttribute('data-id')
    await w2.locator(tid('amb-revoke')).click()
    await admin.fill(tid('amb-why'), 'e2e：流水号记错了')
    await admin.click(tid('amb-revoke-save'))
    await admin.waitForSelector(`${tid('amb-withdrawal')}[data-id="${id2}"][data-status=revoked]`)
    expect((await board()).balance, b0.balance, 'after taking the transfer back')
    await shot(admin, 'c18-admin-balance-log')
    step('a transfer out of the balance leaves the fees alone; taken back, the balance is whole again (' + day + ')')

    // moved to the ads credit (推广金, docs/MALL_ADS_DESIGN.md §9.2): a note on each side,
    // the store's ads credit up by as much, the fees not touched; taken back, all as before
    const tgPage = async () => (await ownerApi('GET', `/merchant/branches/${store.branch.id}/tg/wallet?currency=PHP`))
    const tgAvail = async () => ((await tgPage()).wallets.find(w => w.currency === 'PHP') ?? { available: 0 }).available
    const tg0 = await tgAvail()
    await mine.locator(tid('amb-tg')).click()
    await admin.waitForSelector(`${tid('amb-form')}[data-kind=tg]`)
    expect(await admin.inputValue(tid('amb-note')), '用于充值推广金', 'the note on the balance\'s line')
    expect(await admin.inputValue(tid('amb-tg-note')), '商家余额转入', 'the note on the ads credit\'s line')
    await admin.fill(tid('amb-amount'), '2')
    await admin.click(tid('amb-save'))
    await admin.waitForSelector(tid('amb-form'), { state: 'detached' })
    const b5 = await board()
    expect([b5.balance, b5.to_tg, b5.fee_due].join(), [b0.balance - 200, (b0.to_tg ?? 0) + 200, b0.fee_due].join(), 'after the move to the ads credit')
    expect(await tgAvail(), tg0 + 200, 'the ads credit, up by as much')
    const w3 = admin.locator(`${tid('amb-withdrawal')}[data-kind=tg][data-status=done]`).first()
    await w3.waitFor()
    expect(await text(admin, `${tid('amb-withdrawal')}[data-kind=tg][data-status=done] ${tid('amb-w-tg-note')}`), '推广金：商家余额转入', 'the ads credit\'s note')
    await owner.goto(BASE + '/merchant/tg?tab=wallet')
    await owner.waitForSelector(`${tid('tg-line')}[data-kind=tg_from_mb]`)
    expect((await text(owner, `${tid('tg-line')}[data-kind=tg_from_mb]`)).includes('商家余额转入'), true, 'the line on the store\'s ads credit')
    await shot(owner, 'c18b-tg-from-balance')
    const id3 = await w3.getAttribute('data-id')
    await w3.locator(tid('amb-revoke')).click()
    await admin.fill(tid('amb-why'), 'e2e：转错了')
    await admin.click(tid('amb-revoke-save'))
    await admin.waitForSelector(`${tid('amb-withdrawal')}[data-id="${id3}"][data-status=revoked]`)
    const b6 = await board()
    expect([b6.balance, b6.to_tg ?? 0, await tgAvail()].join(), [b0.balance, b0.to_tg ?? 0, tg0].join(), 'after taking the move to the ads credit back')
    step('2.00 of the balance moved to the ads credit, a note on each side, the fees not touched; taken back, both as before')
  }

  // ---- the order is given back afterwards: what the coupon no longer pays for comes back out of the balance ----
  {
    const b4 = await board(), owed4 = await owed()
    await owner.goto(BASE + '/merchant/orders')
    await owner.click('button:has-text("历史")')
    await owner.click(`.ord[data-order="${o.id}"]`)
    await owner.click(tid('refund-btn'))
    await owner.waitForSelector(tid('refund-sheet'))
    await owner.click(`${tid('refund-reason')} >> nth=-1`)
    // one bowl of rice: the ₱10 coupon still fits what is left, nothing is taken back
    const rice = `${tid('refund-line')}:has-text("卤肉饭") ${tid('refund-more')}`
    await owner.click(rice)
    await owner.locator(`${tid('refund-ok')}:not([disabled])`).waitFor()
    expect(await owner.locator(tid('refund-subsidy')).count(), 0, 'one dish back: the coupon still fits the rest')
    // everything: the coupon's ₱10 comes back out
    await owner.click(rice)
    await owner.click(`${tid('refund-line')}:has-text("冰柠檬茶") ${tid('refund-more')}`)
    await owner.waitForSelector(tid('refund-subsidy'))
    const told = await text(owner, tid('refund-subsidy'))
    expect(told.includes('₱10') && told.includes('商家余额'), true, 'the refund says what it takes back: ' + told)
    await shot(owner, 'c19-refund-subsidy-back')
    await owner.locator(`${tid('refund-ok')}:not([disabled])`).click()
    await owner.waitForSelector(tid('refund-sheet'), { state: 'detached' })
    const b5 = await board()
    expect([b5.balance, b5.taken_back, b5.coupon_in].join(), [b4.balance - 1000, b4.taken_back + 1000, b4.coupon_in].join(), 'the refund took the coupon back out of the balance')
    expect(await owed() <= owed4, true, 'the refund gave the order\'s fee back in its own book')
    step('the order given back whole: its ₱10 of platform coupon left the merchant\'s balance with the refund')

    await owner.goto(BASE + '/merchant/bills?tab=summary')
    const back = await text(owner, `${tid('bill-balance')}[data-currency=PHP] ${tid('bill-balance-back')}`)
    expect(back.includes('退款收回') && Math.round(Number(back.replace(/：.*$/, '').replace(/[^0-9.]/g, '')) * 100) === b5.taken_back, true, 'the store\'s bill: ' + back)
    await shot(owner, 'c20-bill-balance-back')
    await admin.goto(BASE + '/admin/bills')
    await admin.click(tid('abl-tab-settle'))
    const cell = await text(admin, `${tid('amb-balance')}[data-merchant="${mid}"][data-currency=PHP] ${tid('amb-back')}`)
    expect(Math.round(Number(cell.replace(/[^0-9.]/g, '')) * 100), b5.taken_back, 'the platform\'s page: ' + cell)
    await shot(admin, 'c21-admin-balance-back')
    step('the store\'s bill and the platform\'s page both show what refunds took back')
  }
} finally {
  for (const f of cleanup) await f().catch(e => errors.push('cleanup: ' + e.message))
}
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('bills: all good')
})().catch(e => { console.error(e); process.exit(1) })
