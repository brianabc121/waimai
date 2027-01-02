// 进阶功能 of the platform in a real browser (docs/MERCHANT_FEATURES_DESIGN.md
// §11, GJ18, §21.8): on 商户 → 自助开店设置 the platform ticks 排队叫号 for
// new stores that sell goods and makes 培训手册和考试 not offered (the stores
// that have it keep it). A tea shop that signs up itself then opens with
// 排队叫号 on and no 新 on it, has no line for 培训手册, and turning it on is
// refused (409 FEATURE_CLOSED); a demo store that has it keeps it, with the
// note. A merchant the platform adds with 从普通版开始 ticked (the default)
// begins the same way, and its page says so in one line. Everything is put
// back at the end, so the scripts after it see the platform as it was.
// Usage: BASE_URL=http://localhost:8080 node e2e/features_platform.cjs
//   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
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
const api = (page, method, path, body) => page.evaluate(async ([m, u, b]) => {
  const r = await fetch('/api/v1' + u, { method: m, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: b ? JSON.stringify(b) : undefined })
  return { status: r.status, body: await r.json().catch(() => ({})) }
}, [method, path, body])
const tid = id => `[data-testid="${id}"]`
const step = s => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const must = (r, what) => { expect(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const tag = local.slice(-5)
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}

// ---- the platform ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const putBack = () => api(admin, 'PUT', '/admin/features', { features: [{ key: 'queue', new_for: [] }, { key: 'training', closed: false }] })
try {
  const before = must(await api(admin, 'GET', '/admin/features'), 'the block')
  const was = k => before.features.find(f => f.key === k)
  expect(was('queue').new_for.length === 0 && !was('training').closed, 'the platform starts with every feature off for new stores and offered')

  await admin.goto(BASE + '/admin/merchants?tab=settings')
  const block = admin.locator(tid('gjp'))
  await block.waitFor()
  const line = k => block.locator(`${tid('gjp-row')}[data-key="${k}"]`)
  expect(await line('queue').locator(`${tid('gjp-new')}[data-kind="goods"]`).isChecked() === false, 'nothing is ticked out of the box')
  expect(await line('queue').locator(`${tid('gjp-new')}[data-kind="parcel"]`).count() === 0, 'a parcel shop has no queue')
  const use = (await line('training').locator(tid('gjp-use')).innerText()).match(/(\d+) \/ (\d+)/)
  expect(use && Number(use[1]) >= 1 && Number(use[2]) >= Number(use[1]), 'the demo stores use 培训手册: ' + (use && use[0]))
  await line('queue').locator(`${tid('gjp-new')}[data-kind="goods"]`).check()
  await line('training').locator(tid('gjp-open')).selectOption('keep')
  await admin.locator(`${tid('gjp-row')}[data-key="training"][data-open="keep"]`).waitFor()
  expect(await line('training').locator(`${tid('gjp-new')}`).first().isDisabled(), 'one not offered cannot be ticked for new stores')
  // “一起关掉” says what it will do before it is saved, and is not saved here
  await line('yp').locator(tid('gjp-open')).selectOption('off')
  await line('yp').locator(tid('gjp-warn')).waitFor()
  await line('yp').locator(tid('gjp-open')).selectOption('open')
  await line('yp').locator(tid('gjp-warn')).waitFor({ state: 'detached' })
  await shot(admin, 'gjp-01-block')
  const [saved] = await Promise.all([admin.waitForResponse(r => r.url().endsWith('/admin/features') && r.request().method() === 'PUT'),
    block.locator(tid('gjp-save')).click()])
  const body = await saved.json()
  expect(saved.ok() && body.features.find(f => f.key === 'yp').closed === false, 'only the lines changed are saved: ' + saved.status())
  await block.locator(tid('gjp-saved')).waitFor()
  expect(await block.locator(tid('gjp-save')).isDisabled(), 'nothing left to save')
  step('自助开店设置 → 进阶功能: 排队叫号 ticked for stores that sell goods, 培训手册 not offered (the stores that have it keep it), how many use each; 一起关掉 warns first')

  // ---- a tea shop that signs up itself ----
  const page = await open({ width: 1280, height: 900 })
  await page.goto(BASE + '/signup')
  await page.waitForSelector(tid('signup') + '[data-step="1"]')
  await page.fill(tid('su-phone'), '+63' + local)
  await page.locator(tid('su-phone')).blur()
  await page.click(tid('su-send'))
  await page.waitForSelector(tid('su-sent'))
  await page.fill(tid('su-password'), 'password1')
  await page.fill(tid('su-name'), '阿青')
  await page.check(tid('su-agree'))
  await page.click(tid('su-next'))
  await page.waitForSelector(tid('signup') + '[data-step="2"]')
  await page.fill(tid('su-store'), '阿青奶茶 ' + tag)
  await page.click(tid('su-type-quick'))
  await page.click(tid('su-next'))
  await page.waitForSelector(tid('signup') + '[data-step="3"]')
  await page.click(tid('su-place'))
  await page.waitForSelector(tid('picker'))
  await page.click(tid('pin-confirm') + ':not([disabled])')
  await page.waitForSelector(tid('picker'), { state: 'detached' })
  // a sign-up sent within 3 seconds of opening the page is a robot's
  await page.waitForTimeout(3000)
  await page.click(tid('su-create'))
  await page.waitForURL(u => u.pathname === '/merchant/start')
  const bid = await page.evaluate(() => Number(localStorage.getItem('branch_id') || 0))
  expect(bid > 0, 'the store is chosen')
  const feats = must(await api(page, 'GET', `/merchant/branches/${bid}/features`), 'its features')
  const on = feats.features.filter(f => f.on).map(f => f.key)
  // (a tea shop with a pin has 见面点 too when the platform ticks it; here 排队叫号, and the four modules every new store has)
  expect(on.sort().join() === 'delivery_orders,dine_orders,online_orders,own_riders,pay_ask,queue,scan_orders,staff' && feats.on === 8, 'the new store opens with 排队叫号 on: ' + on.join())
  expect(!feats.features.some(f => f.key === 'training'), 'a feature not offered is not on its page')
  expect(feats.log.length === 8 && feats.log.every(l => l.source === 'platform' && !l.by), 'the history has the platform\'s lines, nobody named: ' + JSON.stringify(feats.log))
  // 点单 is a group now (堂食下单, 外卖下单, 排队叫号); not opened by itself, as nothing is new
  await page.locator(tid('nav-pos')).waitFor()
  expect(await page.locator(tid('nav-pos')).getAttribute('aria-expanded') === 'false', 'the group stays shut: nothing in it is new')
  await page.click(tid('nav-pos'))
  await page.locator(tid('nav-queue')).waitFor()
  expect(await page.locator(tid('nav-queue') + ' .navnew').count() === 0, 'not marked 新: the owner did not turn it on')
  await page.locator(tid('nav-features-n'), { hasText: `8/${feats.total}` }).waitFor()
  await page.click(tid('nav-features'))
  await page.waitForURL(u => u.pathname === '/merchant/features')
  await page.locator(tid('feature-row') + '[data-feature="queue"][data-on="true"]').waitFor()
  expect(await page.locator(tid('feature-row') + '[data-feature="training"]').count() === 0, 'no line for 培训手册')
  const r = await api(page, 'POST', `/merchant/branches/${bid}/features/training`, { on: true })
  expect(r.status === 409 && r.body.error?.code === 'FEATURE_CLOSED', 'turning on one not offered: 409 FEATURE_CLOSED ' + JSON.stringify(r))
  await shot(page, 'gjp-02-new-store')
  step('a tea shop that signs up opens with 排队叫号 on (no 新, the history names nobody), 8/n; no line for 培训手册, turning it on is refused with FEATURE_CLOSED')

  // ---- a demo store that has it keeps it ----
  const owner = await open({ width: 1280, height: 900 })
  await owner.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await owner.fill('input[autocomplete=username]', 'owner1')
    await owner.fill('input[type=password]', 'demo1234')
    const res = owner.waitForResponse(x => x.url().includes('/auth/login') && x.request().method() === 'POST')
    await owner.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await owner.waitForTimeout(10000)
  }
  await owner.waitForURL(u => !u.pathname.endsWith('/login'))
  await owner.goto(BASE + '/merchant/features')
  const kept = owner.locator(tid('feature-row') + '[data-feature="training"][data-on="true"]')
  await kept.waitFor()
  expect((await kept.locator(tid('feature-closed')).innerText()).includes('平台'), 'the note says the platform no longer offers it')
  await owner.close()
  step('a demo store that has 培训手册 keeps it on, with the note that the platform no longer offers it')

  // ---- a merchant the platform adds ----
  await admin.goto(BASE + '/admin/merchants')
  await admin.click(tid('new-merchant'))
  const form = admin.locator('form.adm-drawer')
  expect(await form.locator(tid('merchant-basic')).isChecked(), '从普通版开始 is ticked')
  const NAME = 'E2E 平台加店 ' + tag
  await form.locator('input[name=merchant_name]').fill(NAME)
  await form.locator('input[name=branch_name]').fill('总店')
  await form.locator('input[name=slug]').fill('e2egjp-' + tag)
  await form.locator('input[name=username]').fill('e2egjp' + tag)
  await form.locator('input[name=display_name]').fill('平台加的店主')
  await form.locator('input[name=password]').fill('password1')
  await shot(admin, 'gjp-03-new-merchant')
  await Promise.all([admin.waitForResponse(x => x.url().endsWith('/admin/merchants') && x.request().method() === 'POST' && x.ok()), form.locator('button.primary').click()])
  await form.waitFor({ state: 'detached' })
  await admin.locator(`tr[data-merchant="${NAME}"] a`).click()
  const row = admin.locator(`${tid('branch-features')}[data-of="e2egjp-${tag}"]`)
  await row.waitFor()
  const said = await row.innerText()
  expect(/进阶功能：.*排队叫号.*（8\/\d+）/.test(said), 'the merchant\'s page says what its store has on: ' + said)
  await shot(admin, 'gjp-04-merchant-line')
  step('a merchant the platform adds (从普通版开始 ticked by default) begins with 排队叫号 on; its page says so, 8/n')
} finally {
  const back = await putBack()
  if (back.status !== 200) errors.push('putting the platform back: ' + JSON.stringify(back))
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('features_platform: all passed')
})().catch(e => { console.error(e); process.exit(1) })
