// Review 5b80f72, batch 9 (staff requests and letters, training manuals and
// exams, daily checklists), the pages, in a real browser at a merchant of its
// own:
//  - 每日清单: clock times typed as "9:00, 13.00, 18:00" say "13.00" was not
//    read and the list is not saved (F09b-8: saved with two times, nothing
//    said); a photo item asking for at least 3 sends 3 as the most (F09b-10:
//    the most left at 2); "⋯" opened on an item stays on it when it is
//    moved up (F09b-9: the panel stayed on the place, on another item);
//    a setting that could not be saved shows what is saved (F09b-11: the
//    kitchen bar box stayed as clicked);
//  - 培训考试: "几天内" emptied to type another number keeps its box (F09a-12:
//    the box went and the due became "不限期");
//  - 培训手册: a picture whose long name has an emoji at the 120th place
//    makes the manual (F09a-19: "URI malformed", nothing sent);
//  - 奖惩: a warning's draft saved with 2 months more than the store's
//    usual keeps them (F09b-1: put back to the usual);
//  - 申请审批: a transfer number typed and then the owner pays it himself:
//    the payment has no number (F09b-16: the bank number written on it);
//    a person's file opened from 奖惩 opens the request clicked in it
//    (F09b-4: the address moved, nothing opened).
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b9f.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// SOFT=1 goes on after a part fails and says which did (to show what the
// pages before the fix get wrong); without it the first failure stops the run
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|ERR_CONNECTION|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b9f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eb9${tag}`

// ---- a merchant of its own, with an order taker ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查九 ${tag}`, branch_name: '总店', slug: `e2eb9-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
const cashierID = must(await api(owner, 'POST', `${base}/staff`, { username: `e2eb9c${tag}`, password: 'demo1234', display_name: '小美', role: 'cashier' }), '小美').id
step('a merchant of its own, with 小美 taking orders')

// ---- 每日清单: the editor ----
await part('clock times not read are said and stop the saving', async () => {
  await owner.goto(BASE + '/merchant/checklists?tab=lists')
  await owner.click(tid('ck-new'))
  await owner.fill(tid('ck-name'), `三次检查 ${tag}`)
  await owner.click('[data-many=times]')
  await owner.fill(tid('ck-times'), '9:00, 13.00, 18:00')
  await owner.press(tid('ck-times'), 'Tab')
  await owner.waitForSelector(tid('ck-times-bad'))
  ok((await owner.textContent(tid('ck-times-bad'))).includes('13.00'), 'the piece not read is named')
  await owner.fill(tid('ck-item-0'), '看冰柜')
  await owner.click(tid('ck-save'))
  await owner.waitForSelector(tid('ck-edit-error'))
  ok((await owner.textContent(tid('ck-edit-error'))).includes('13.00'), 'the saving says why')
  const lists = must(await api(owner, 'GET', `${base}/checklists`), 'the lists')
  ok(!(lists.checklists ?? lists.lists ?? []).some(c => c.name === `三次检查 ${tag}`), 'nothing saved with two of the three times')
  step('"13.00" is said, the list not saved with 9:00 and 18:00 only')
})

await part('a photo item asking for 3 sends 3 as the most', async () => {
  if (!await owner.$(tid('ck-editor'))) {
    await owner.goto(BASE + '/merchant/checklists?tab=lists')
    await owner.click(tid('ck-new'))
    await owner.fill(tid('ck-name'), `三次检查 ${tag}`)
    await owner.fill(tid('ck-item-0'), '看冰柜')
  }
  await owner.click(tid('ck-add-item'))
  await owner.fill(tid('ck-item-1'), '拍冰柜')
  await owner.click('[data-item="1"] [data-method=photo]')
  const sels = owner.locator('[data-item="1"] .itmore select')
  // 1 to 2 photos, then at least 3
  await sels.nth(1).selectOption('2')
  await sels.nth(0).selectOption('3')
  expect(await sels.nth(1).inputValue(), '3', 'the most photos shown')
  // once a day, so that it can be sent: what goes to the server
  await owner.click('[data-many=once]')
  const sent = owner.waitForRequest(r => /\/checklists$/.test(new URL(r.url()).pathname) && r.method() === 'POST')
  await owner.click(tid('ck-save'))
  const body = JSON.parse((await sent).postData())
  const it = body.items.find(x => x.name === '拍冰柜')
  expect(it.min_photos, 3, 'the least sent')
  expect(it.max_photos, 3, 'the most sent')
  step('at least 3 photos: 3 is the most, on the page and sent')
})

await part('"⋯" stays on its item when the item is moved up', async () => {
  await owner.goto(BASE + '/merchant/checklists?tab=lists')
  await owner.click(tid('ck-new'))
  await owner.fill(tid('ck-item-0'), '看冰柜')
  await owner.click(tid('ck-add-item'))
  await owner.fill(tid('ck-item-1'), '拍冰柜')
  await owner.click('[data-item="1"] .ops button:nth-child(3)') // ⋯
  await owner.waitForSelector('[data-item="1"].on textarea')
  await owner.fill('[data-item="1"].on textarea', '拍门里面')
  await owner.click('[data-item="1"] .ops button:nth-child(1)') // ↑
  await owner.waitForFunction(() => document.querySelector('[data-item="0"] input[data-testid=ck-item-0]')?.value === '拍冰柜')
  const on = owner.locator('.it.on')
  expect(await on.count(), 1, 'one item open')
  expect(await on.getAttribute('data-item'), '0', 'the open item is the one moved')
  expect(await on.locator('[data-testid=ck-item-0]').inputValue(), '拍冰柜', 'the open item\'s name')
  step('the panel moved up with 拍冰柜')
})

await part('settings not saved show what is saved', async () => {
  await owner.goto(BASE + '/merchant/checklists?tab=settings')
  await owner.waitForSelector('[data-set=away_m]')
  await owner.waitForFunction(() => document.querySelector('[data-set=away_m]').value !== '')
  const was = await owner.inputValue('[data-set=away_m]')
  const bar = await owner.isChecked('[data-set=kitchen_bar]')
  // the server down for a moment: nothing saved
  await owner.route('**/checklist-settings', r => r.request().method() === 'PUT'
    ? r.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { code: 'UNAVAILABLE', message: 'try again' } }) })
    : r.continue())
  await owner.click('[data-set=kitchen_bar]')
  await owner.waitForSelector('.banner.bad')
  await owner.waitForTimeout(300)
  expect(await owner.isChecked('[data-set=kitchen_bar]'), bar, 'the kitchen bar box after a failed save')
  await owner.fill('[data-set=away_m]', '1000')
  await owner.press('[data-set=away_m]', 'Tab')
  await owner.waitForTimeout(500)
  expect(await owner.inputValue('[data-set=away_m]'), was, 'the distance box after a failed save')
  await owner.unroute('**/checklist-settings')
  step(`a failed save: the kitchen bar ${bar ? 'on' : 'off'} and ${was} m, as saved`)
})

// ---- 培训: an exam's due, a picture with a long name ----
await part('"几天内" emptied keeps its box', async () => {
  await owner.goto(BASE + '/merchant/training/exams/new')
  await owner.waitForSelector(tid('exam-due'))
  expect(await owner.inputValue(tid('exam-due')), 'days', 'a new exam is due within days')
  await owner.fill('.exe-num', '')
  await owner.waitForTimeout(200)
  expect(await owner.locator('.exe-num').count(), 1, 'the days box is still there')
  expect(await owner.inputValue(tid('exam-due')), 'days', 'still within days')
  await owner.fill('.exe-num', '14')
  step('the days emptied and typed again: 14 days, the box never went')
})

await part('a picture with an emoji at the 120th place makes the manual', async () => {
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
  await owner.goto(BASE + '/merchant/training')
  await owner.click(tid('training-new'))
  await owner.fill(tid('new-title'), `长名字 ${tag}`)
  await owner.click('.trn-start[data-start=doc]')
  await owner.locator(`${tid('new-file')} input[type=file]`).setInputFiles({ name: 'a'.repeat(119) + '🎬照片.png', mimeType: 'image/png', buffer: png })
  await owner.click(tid('new-go'))
  await Promise.race([owner.waitForSelector(tid('manual-editor')), owner.waitForSelector(tid('new-error')).then(async () => {
    throw new Error('refused: ' + await owner.textContent(tid('new-error')))
  })])
  step('the picture went up and the manual opened in the editor')
})

// ---- 奖惩: a warning's draft keeps its months ----
await owner.goto(BASE + '/merchant/requests')
await owner.click('[data-tab=settings]')
await owner.waitForSelector('[data-tpl=food]')
await owner.click('[data-tpl=food]')
await owner.waitForSelector('[data-testid=jg-set-notice]')
const rules = must(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
const late = rules.find(r => r.cat === 'attendance')
ok(late, 'a rule on being late')

let draftNo = ''
await part('a warning saved as a draft keeps its months', async () => {
  await owner.goto(BASE + '/merchant/requests?tab=discipline')
  await owner.waitForSelector(tid('jg-tab'))
  await owner.click(tid('jg-new-warning'))
  await owner.waitForSelector('[data-testid=jg-form][data-kind=warning]')
  const hinted = owner.waitForResponse(r => r.url().includes('/staff-actions/hint'))
  await owner.selectOption(tid('jg-person'), String(cashierID))
  await owner.selectOption(tid('jg-rule'), String(late.id))
  await hinted
  await owner.waitForFunction(() => document.querySelector('[data-testid=jg-months]')?.value !== '')
  await owner.waitForTimeout(300)
  const usual = Number(await owner.inputValue(tid('jg-months')))
  const mine = String(usual + 2)
  await owner.fill(tid('jg-months'), mine)
  await owner.fill(tid('jg-facts'), `连着三天迟到 ${tag}`)
  const reopened = owner.waitForResponse(r => /\/staff-actions\/\d+$/.test(new URL(r.url()).pathname) && r.request().method() === 'GET')
  await owner.click(tid('jg-save'))
  await reopened
  await owner.waitForSelector(tid('jg-notice'))
  await owner.waitForTimeout(800) // the hint read again after the draft opens
  expect(await owner.inputValue(tid('jg-months')), mine, `the months after saving (the usual is ${usual})`)
  const box = must(await api(owner, 'GET', `${base}/staff-actions`), 'the letters')
  const d = box.items.find(x => x.facts?.includes(tag))
  ok(d, 'the draft is there')
  draftNo = d.no
  step(`the draft keeps ${mine} months, not the usual ${usual}`)
})

// ---- 申请审批: a payment by the owner carries no transfer number ----
const adv = must(await api(owner, 'POST', `${base}/requests`, { user_id: cashierID, kind: 'advance', title: '', body: `借 500 ${tag}`,
  advance: { amount: 50000, repay: 'cash', per_month: 0, by_day: '' } }), 'the borrowing')
// filed by the owner it is approved as it is filed; else approve it
if (adv.status === 'pending') must(await api(owner, 'POST', `${base}/requests/${adv.id}/decide`, { action: 'approve', note: '', shifts: [], receipts: [] }), 'approved')

await part('a transfer number typed and left is not on the payment', async () => {
  await owner.goto(BASE + `/merchant/requests?id=${adv.id}`)
  await owner.waitForSelector(`${tid('rq-one')} [data-request="${adv.no}"] ${tid('rq-pay')}`)
  await owner.click(`${tid('rq-one')} ${tid('rq-pay')}`)
  await owner.waitForSelector('[data-testid=pay-sheet][data-mode=pay]')
  await owner.click('[data-testid=pay-sheet] [data-way=bank]')
  await owner.fill(tid('pay-ref'), 'GC-88213')
  await owner.click('[data-testid=pay-sheet] [data-way=owner]')
  const paid = owner.waitForResponse(r => r.url().includes('/staff-money/pay'))
  await owner.click(tid('pay-go'))
  expect((await paid).status(), 200, 'paid')
  const r = must(await api(owner, 'GET', `${base}/requests/${adv.id}`), 'the borrowing')
  const mv = (r.money?.moves ?? []).find(x => x.kind === 'advance' || x.kind === 'pay')
  ok(mv, 'the payment')
  expect(mv.way, 'owner', 'paid by the owner')
  expect(mv.ref, '', 'the payment\'s transfer number')
  step('paid by the owner himself, no GC-88213 on it')
})

await part('a request clicked in a person\'s file opens', async () => {
  await owner.goto(BASE + '/merchant/requests?tab=discipline')
  await owner.waitForSelector(tid('jg-tab'))
  if (draftNo) await owner.click(`[data-no="${draftNo}"]`)
  else {
    await owner.click(tid('jg-new-warning'))
    await owner.selectOption(tid('jg-person'), String(cashierID))
  }
  await owner.click(tid('jg-file'))
  await owner.waitForSelector(`${tid('staff-file')} [data-key="r${adv.id}"]`)
  await owner.click(`${tid('staff-file')} [data-key="r${adv.id}"]`)
  await owner.waitForSelector(`${tid('rq-one')} [data-request="${adv.no}"]`)
  expect(await owner.locator(tid('staff-file')).count(), 0, 'the file closed')
  step(`the file's line opened ${adv.no}`)
})

await shot(owner, 'review-b9f-end')
if (errors.length) console.log('page errors:\n' + errors.join('\n'))
await browser.close()
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
console.log(`review 5b80f72 batch 9 pages: ${parts} parts passed`)
})().catch(e => { console.error(e); process.exit(1) })
