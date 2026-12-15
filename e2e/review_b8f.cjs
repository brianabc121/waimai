// Review 5b80f72, batch 8 (services, classes, tables by the time and
// parcels), the pages, in a real browser:
//  - 集运, the customer: the page opened on 认领 (a reload, the way back)
//    lists the parcels nobody has claimed (F08-2: only a tab change loaded
//    them); a store asking for at least 5 kg and no number of parcels: one
//    parcel of 2.5 kg picked says so and cannot be sent to pack (F08-3: the
//    page only stopped it when both were short, the server refuses either);
//    a line opened under 线路 shows all eight kinds of goods (F08-21: five);
//  - 集运, the store: asking for a member, the member picked and then
//    another mark typed: the member and their parcels go (F08-15: the
//    request went to the first member); a new batch on a computer far from
//    UTC starts on this computer's today (F08-13: the UTC day);
//  - 排班 → 房间和床位: a time price typed key by key as ".5", and "0.75"
//    over it, stays as typed (F08-22: "0" and "." were wiped as they
//    were typed);
//  - 课程表: a class planned with its time cleared is told so (F08-20: an
//    error thrown, nothing said);
//  - 预约: the booking page opened with a class (再约一次) leaves the class
//    out (F08-8: the class went in and no time could be found).
// The demo parcel forwarder's least is put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b8f.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'b8f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const stamp = Date.now().toString().slice(-8)

// ---- the parcel forwarder (owner15) and a customer of its ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner15')
const me = must(await api(owner, 'GET', '/auth/me'), 'who the owner is')
const bid = (me.roles ?? []).find(r => r.slug === 'parcel')?.branch_id
ok(bid, 'owner15 runs the parcel forwarder')
const pbase = `/merchant/branches/${bid}/parcel`
const wid = must(await api(owner, 'GET', `${pbase}/warehouses`), 'the warehouses').warehouses[0].id

const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/account/login?store=parcel&next=' + encodeURIComponent('/me/parcels/parcel'))
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/me/parcels/parcel')
await cust.fill(tid('ps-join-name'), 'E2E 审查八')
await cust.click(tid('ps-join-go'))
const mark = (await cust.locator(tid('ps-mark')).innerText()).trim()
// one parcel of theirs in the warehouse (2.5 kg) and one nobody claims
const MINE = 'SFB8' + stamp + '1', NOBODY = 'YTB8' + stamp + '2'
must(await api(owner, 'POST', `${pbase}/inbound`, { tracking: MINE, courier: '顺丰', warehouse_id: wid, mark, weight_g: 2500, shelf: 'B8-1' }), 'their parcel in')
must(await api(owner, 'POST', `${pbase}/inbound`, { tracking: NOBODY, courier: '圆通', warehouse_id: wid, mark: '', weight_g: 800, shelf: 'B8-2' }), 'a parcel nobody claims in')
step(`a customer of the parcel forwarder (${mark}) with a parcel of 2.5 kg in; one nobody claims`)

// ---- the claim tab opened as it is ----
await part('F08-2 the page opened on 认领 lists the parcels nobody claimed', async () => {
  await cust.goto(BASE + '/me/parcels/parcel?tab=claim')
  const card = cust.locator(`${tid('ps-unknown')}:has-text("${NOBODY.slice(-4)}")`)
  await card.waitFor()
  await shot(cust, 'b8f01-claim')
  step(`认领 opened as it is: …${NOBODY.slice(-4)} there to claim`)
})

// ---- at least 5 kg ----
await part('F08-3 one parcel short of the weight cannot be sent to pack', async () => {
  const was = must(await api(owner, 'GET', `${pbase}/settings`), 'the settings')
  must(await api(owner, 'PUT', `${pbase}/settings`, { ...was, min_parcels: 0, min_weight_g: 5000 }), 'at least 5 kg')
  try {
    await cust.goto(BASE + '/me/parcels/parcel?tab=parcels')
    await cust.click('[data-ptab="stored"]')
    const card = cust.locator(`${tid('ps-parcel')}[data-tracking="${MINE}"]`)
    await card.waitFor()
    await card.locator('input[type=checkbox]').check()
    await cust.locator(tid('ps-min-kg')).waitFor()
    ok(await cust.locator(tid('ps-pack')).isDisabled(), 'the pack button is off at 2.5 kg of 5 kg')
    expect(await cust.locator(tid('ps-min-n')).count(), 0, 'nothing said about the number of parcels')
    await shot(cust, 'b8f02-least')
    step('at least 5 kg: 2.5 kg picked is told so and cannot be sent to pack')
  } finally {
    must(await api(owner, 'PUT', `${pbase}/settings`, was), 'the least put back')
  }
})

// ---- a line's goods ----
await part('F08-21 a line shows all eight kinds of goods', async () => {
  await cust.goto(BASE + '/me/parcels/parcel?tab=lines')
  await cust.locator(tid('ph-line')).first().click()
  const tags = cust.locator(`${tid('ph-line-sheet')} .tags .tg`)
  await tags.first().waitFor()
  expect(await tags.count(), 8, 'kinds of goods on the line')
  await shot(cust, 'b8f03-goods')
  step('a line opened: eight kinds of goods, each marked')
})

// ---- asking for a member: another mark typed ----
await part('F08-15 another mark typed lets the member go', async () => {
  await owner.goto(BASE + '/merchant/parcel/orders')
  await owner.click(tid('ask-for-member'))
  await owner.fill(tid('ask-mark'), mark)
  await owner.locator(`${tid('ask-hint')}:has-text("${mark}")`).click()
  await owner.locator(tid('ask-line')).waitFor()
  await owner.fill(tid('ask-mark'), 'ZZ' + mark.slice(2))
  await owner.locator(tid('ask-line')).waitFor({ state: 'detached' })
  await shot(owner, 'b8f04-ask')
  await owner.locator(`${tid('ask-sheet')} .sheet-head button`).click()
  step(`为会员申请: ${mark} picked, another mark typed, the member and their parcels gone`)
})

// ---- a new batch far from UTC ----
await part('F08-13 a new batch starts on this computer\'s today', async () => {
  // a clock whose day is not UTC's now: 14 hours ahead from 10:00 UTC, 11 behind before
  const tz = new Date().getUTCHours() >= 10 ? 'Pacific/Kiritimati' : 'Pacific/Pago_Pago'
  const far = await open({ width: 1440, height: 900 }, { timezoneId: tz })
  await login(far, 'owner15')
  await far.goto(BASE + '/merchant/parcel/batches')
  await far.click(tid('batch-new'))
  const day = far.locator('.sheet input[type=date]')
  await day.waitFor()
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
  expect(await day.inputValue(), today, `the day a new batch leaves (${tz})`)
  await shot(far, 'b8f05-batch')
  await far.context().close()
  step(`新建批次 on a computer in ${tz}: ${today}`)
})

// ---- the time price, typed key by key ----
await part('F08-22 a time price typed key by key stays as typed', async () => {
  const hall = await open({ width: 1440, height: 900 })
  await login(hall, 'owner12')
  await hall.goto(BASE + '/merchant/schedule?tab=rooms')
  await hall.click(tid('sch-add-kind'))
  await hall.check(tid('sch-kind-timed-on'))
  const price = hall.locator(tid('tp-price'))
  await price.fill('')
  await price.pressSequentially('.5', { delay: 60 })
  expect(await price.inputValue(), '.5', 'the price typed from "."')
  // over a price there: "0" first
  await price.press('ControlOrMeta+a')
  await price.pressSequentially('0.75', { delay: 60 })
  expect(await price.inputValue(), '0.75', 'the price typed over 0.5')
  await shot(hall, 'b8f06-timed')
  await hall.context().close()
  step('房间和床位 → 计时: ".5" and then "0.75" over it stay as typed')
})

// ---- a class planned without its time ----
await part('F08-20 a class without its time is told so', async () => {
  const yoga = await open({ width: 1440, height: 900 })
  await login(yoga, 'owner14')
  await yoga.goto(BASE + '/merchant/classes')
  await yoga.click(tid('cl-plan'))
  await yoga.locator(tid('cl-form')).waitFor()
  await yoga.fill(tid('cl-form-time'), '')
  await yoga.click(tid('cl-save'))
  await yoga.locator(tid('cl-error')).waitFor()
  await shot(yoga, 'b8f07-class')
  await yoga.context().close()
  step('课程表: a class without its time says so')
})

// ---- 再约一次 a class ----
await part('F08-8 the booking page leaves a class out', async () => {
  const guest = await open({ width: 390, height: 844 })
  await guest.goto(BASE + '/mall')
  const sf = must(await api(guest, 'GET', '/stores/yoga'), 'the yoga studio')
  const cls = (sf.categories ?? []).flatMap(c => c.items).find(i => i.kind === 'service' && i.service?.book_shape === 'class')
  ok(cls, 'the yoga studio has a class')
  const shown = guest.waitForResponse(r => /\/stores\/yoga\/booking$/.test(r.url()))
  await guest.goto(BASE + `/mall/s/yoga/book?s=${cls.id}`)
  await shown
  await guest.locator(tid('book-page')).waitFor()
  await guest.waitForTimeout(1200)
  expect(await guest.locator(tid('book-line')).count(), 0, 'lines on the booking page')
  await shot(guest, 'b8f08-book')
  await guest.context().close()
  step(`预约 opened with the class ${cls.name}: left out`)
})

await browser.close()
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
const bad = errors.filter(e => !/401|403|404|409|422/.test(e))
if (bad.length) { console.log(bad.join('\n')); process.exit(1) }
console.log('review b8f e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
