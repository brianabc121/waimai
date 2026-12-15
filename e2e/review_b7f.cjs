// Review 5b80f72, batch 7 (goods, imports, accounts and the platform's
// back office), the pages (PR 下), in a real browser:
//  - 设置: the tax rate typed and not saved, then a kitchen station added:
//    the tax typed stays (F04-10: the whole page was read again);
//  - 商品管理: three goods picked, one deleted on its own row: two picked
//    (F04-4: the deleted one stayed in the picked ones);
//  - the relay pool: a relay that searches the web, paused and back: its
//    web model, 只用于联网 and 接顾客聊天 stay (F07a-1: the switch sent
//    none of them and the server cleared them);
//  - 密钥设置: a key of one group typed, another group saved: what was
//    typed stays (F07a-4: every box went back to what is saved);
//  - 外卖平台: one platform's form open and changed, another switched on
//    its row: the form stays with what was typed (F07a-10);
//  - 二手和招聘设置: a country added and not saved, a minimum wage saved:
//    the country stays (F07b-7); the last 谁可以发 box cannot be unticked
//    (F07b-14); a code starting "_" cannot be added (F07b-16);
//  - 新闻专题: an address with spaces and capitals is not sent (F07b-20);
//  - 广场城市 in English: the countries in English (F07b-22).
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b7f.cjs   (needs seed data, OTP_DEV_ECHO)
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

async function open(viewport, locale = 'zh-CN') {
  const ctx = await browser.newContext({ viewport, locale, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|ERR_CONNECTION/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
async function adminIn(page) {
  await page.goto(BASE + '/admin/login')
  const first = must(await api(page, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
  must(await api(page, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b7f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eb7${tag}`

// ---- a store of its own, with three goods ----
const admin = await open({ width: 1440, height: 900 })
await adminIn(admin)
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查七 ${tag}`, branch_name: '总店', slug: `e2eb7-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
const cat = must(await api(owner, 'POST', `${base}/categories`, { name: '饮品' }), 'a category').id
const goods = []
for (const name of ['柠檬茶', '红茶', '绿茶']) {
  goods.push(must(await api(owner, 'POST', `${base}/items`, { category_id: cat, name: `${name} ${tag}`, price: 9000, published: true, pickup_available: true }), name).id)
}
step(`a store of its own with three goods (${OWNER})`)

// ---- 设置: the tax typed stays when a station is added ----
await part('F04-10 a station added keeps the settings typed', async () => {
  await owner.goto(BASE + '/merchant/settings')
  const tax = owner.locator('input[name=tax]')
  await tax.waitFor()
  await tax.fill('7.5')
  const form = owner.locator('#set-stations form')
  await form.locator('input[required]').fill(`冷饮台 ${tag}`)
  const added = owner.waitForResponse(r => r.url().endsWith(`${base}/stations`) && r.request().method() === 'POST')
  await form.locator('button.primary').click()
  await added
  await owner.locator(`#set-stations tr:has-text("冷饮台 ${tag}")`).waitFor()
  await owner.waitForTimeout(500)
  expect(await tax.inputValue(), '7.5', 'the tax typed and not saved')
  await shot(owner, 'b7f01-settings')
  step('设置: a station added, the tax typed (7.5) still there')
})

// ---- 商品管理: a good deleted on its own row leaves the picked ones ----
await part('F04-4 a good deleted on its row is no longer picked', async () => {
  await owner.goto(BASE + '/merchant/menu')
  for (const id of goods) await owner.locator(`${tid('item-row-' + id)} td.c-ck input`).check()
  await owner.locator(`${tid('menu-picked')}:has-text("3")`).waitFor()
  await owner.locator(tid('item-more-' + goods[0])).click()
  const gone = owner.waitForResponse(r => r.url().endsWith(`${base}/items/bulk`) && r.request().method() === 'POST')
  await owner.locator('[data-act=archive-one]').click()
  await gone
  await owner.locator(tid('item-row-' + goods[0])).waitFor({ state: 'detached' })
  await owner.locator(`${tid('menu-picked')}:has-text("2")`).waitFor()
  await shot(owner, 'b7f02-menu')
  step('商品管理: three picked, one deleted on its row, two picked')
})

// ---- the relay pool: paused and back, a web relay keeps what it is for ----
await part('F07a-1 a relay paused and back keeps its web model', async () => {
  const NAME = `E2E 联网 ${tag}`
  const pool = must(await api(admin, 'POST', '/admin/ai/relays', { name: NAME, kind: 'relay', protocol: 'openai', base_url: 'https://relay.example.invalid/v1',
    tier: 3, weight: 1, models_mode: 'list', models: ['gpt-test'], model_map: {}, price_ratio: 1, enabled: false, note: '',
    web_model: 'sonar', web_only: true, chat_ok: true, keys: [{ key: 'sk-e2e-' + tag + '-0000000000' }] }), 'the relay')
  const id = pool.relays.find(r => r.name === NAME).id
  try {
    await admin.goto(BASE + '/admin/ai-relays')
    const card = admin.locator(`[data-relay="${NAME}"]`)
    await card.locator(tid('rp-web-tag')).waitFor()
    for (let i = 0; i < 2; i++) {
      const put = admin.waitForResponse(r => r.url().endsWith(`/admin/ai/relays/${id}`) && r.request().method() === 'PUT')
      await card.locator(tid('rp-toggle')).click()
      await put
      await admin.waitForTimeout(300)
    }
    const r = (await api(admin, 'GET', '/admin/ai/relays')).body.relays.find(x => x.id === id)
    expect(r.enabled, false, 'paused again')
    expect(r.web_model, 'sonar', 'its web model')
    expect(r.web_only, true, '只用于联网')
    expect(r.chat_ok, true, '接顾客聊天')
    await shot(admin, 'b7f03-relay')
    step('the relay pool: switched on and off on its row, still sonar, web only, customer chats')
  } finally { await api(admin, 'DELETE', `/admin/ai/relays/${id}`) }
})

// ---- 密钥设置: one group saved, another's typed box stays ----
await part('F07a-4 a group saved keeps another group typed', async () => {
  const items = must(await api(admin, 'GET', '/admin/settings'), 'the settings').items
  const hours = items.find(s => s.key === 'RIDER_CHAT_HOURS')
  const was = hours?.value ?? ''
  const next = was === '4' ? '5' : '4'
  try {
    await admin.goto(BASE + '/admin/settings')
    const site = admin.locator('[data-group=turnstile] [data-key=TURNSTILE_SITE_KEY] input')
    await site.fill('zz-not-saved')
    const chat = admin.locator('[data-group=rider_chat]')
    await chat.locator('[data-key=RIDER_CHAT_HOURS] input').fill(next)
    const put = admin.waitForResponse(r => r.url().endsWith('/admin/settings') && r.request().method() === 'PUT')
    await chat.locator(tid('save')).click()
    await put
    await chat.locator(tid('set-saved')).waitFor()
    expect(await site.inputValue(), 'zz-not-saved', 'the turnstile key typed and not saved')
    await shot(admin, 'b7f04-settings')
    step('密钥设置: 骑手会话 saved, the 人机验证 key typed still there')
  } finally { await api(admin, 'PUT', '/admin/settings', { values: { RIDER_CHAT_HOURS: was } }) }
})

// ---- 外卖平台: a row switched leaves the form being written ----
await part('F07a-10 a platform switched on its row keeps the form', async () => {
  const mk = async (p) => must(await api(admin, 'POST', '/admin/platforms', { name: `E2E ${p}`, names: {}, prefix: p, countries: ['XA'], color: '#00b14f',
    logo_url: '', no_hint: '', no_pattern: '', commission_bp: 0, commission_base: 'after_merchant', markup_bp: 0, active: false, sort: 0 }), p)
  const A = `R7A${tag}`, B = `R7B${tag}`
  await mk(A); await mk(B)
  await admin.goto(BASE + '/admin/platforms')
  await admin.locator(`[data-platform="${A}"] ${tid('pf-edit')}`).click()
  await admin.locator(tid('pf-name')).fill(`E2E ${A} 改名`)
  const put = admin.waitForResponse(r => /\/admin\/platforms\/\d+$/.test(r.url()) && r.request().method() === 'PUT')
  await admin.locator(`[data-platform="${B}"] input[type=checkbox]`).click()
  await put
  await admin.waitForTimeout(400)
  ok(await admin.locator(tid('pf-form')).isVisible(), 'the form of the other platform still open')
  expect(await admin.locator(tid('pf-name')).inputValue(), `E2E ${A} 改名`, 'the name typed in it')
  await shot(admin, 'b7f05-platforms')
  const list = must(await api(admin, 'GET', '/admin/platforms'), 'the platforms').platforms
  const b = list.find(p => p.prefix === B)
  expect(b.active, true, `${B} switched on`)
  must(await api(admin, 'PUT', `/admin/platforms/${b.id}`, { ...b, active: false }), `${B} off again`)
  step('外卖平台: another platform switched on its row, the form being written still open with its name')
})

// ---- 二手和招聘设置 ----
await part('F07b-7 a wage saved keeps a country added', async () => {
  // XQ is no country: its wage, from a run before, goes first and at the end
  const clear = async () => {
    for (const w of must(await api(admin, 'GET', '/admin/channels'), 'the channels').min_wages.filter(w => w.country === 'XQ')) {
      await api(admin, 'DELETE', `/admin/channels/min-wages/${w.id}`)
    }
  }
  await clear()
  try {
    await admin.goto(BASE + '/admin/channels')
    await admin.locator(tid('channel-settings')).waitFor()
    const add = admin.locator('input[placeholder=SG]')
    await add.fill('XQ')
    await add.press('Enter')
    await admin.locator(tid('chs-country-XQ')).waitFor()
    await admin.locator(tid('chs-wage-add')).click()
    await admin.locator(tid('chs-wage-country')).fill('XQ')
    await admin.locator(tid('chs-wage-amount')).fill('500')
    await admin.locator(`${tid('chs-wage-form')} input[placeholder=PHP]`).fill('PHP')
    const saved = admin.waitForResponse(r => r.url().includes('/admin/channels/min-wages') && r.request().method() === 'POST')
    await admin.locator(tid('chs-wage-save')).click()
    expect((await saved).status(), 200, 'the wage saved')
    await admin.locator(tid('chs-wage-form')).waitFor({ state: 'detached' })
    await admin.waitForTimeout(400)
    ok(await admin.locator(tid('chs-country-XQ')).isVisible(), 'XQ, added and not saved, is still there')
    await shot(admin, 'b7f06-channels')
    step('二手和招聘设置: a wage saved, the country XQ added and not saved still there')
  } finally { await clear() }
})
await part('F07b-14 the last who-may-post box stays ticked', async () => {
  const s = must(await api(admin, 'GET', '/admin/channels'), 'the channels')
  const only = s.hire_categories.find(c => c.who.length === 1 && c.who[0] === 'merchant')
  ok(only, 'a kind of job only businesses post')
  await admin.goto(BASE + '/admin/channels')
  const ind = admin.locator(tid('chs-ind-pick-' + only.industry))
  await ind.click()
  // the row's boxes: 启用, 商家, 个人, … (the second one is 商家)
  const box = admin.locator(`${tid('chs-cat-' + only.code)} input[type=checkbox]`).nth(1)
  await box.uncheck({ force: true }).catch(() => {})
  await admin.waitForTimeout(300)
  ok(await box.isChecked(), `${only.code}: 商家 still ticked`)
  step(`二手和招聘设置: ${only.code}'s only 商家 box ticks again`)
})
await part('F07b-16 a code starting "_" is not taken', async () => {
  await admin.locator(tid('chs-ind-code')).fill('_misc')
  await admin.locator(tid('chs-ind-zh')).fill('杂项')
  ok(await admin.locator(tid('chs-ind-add')).isDisabled(), 'the add button stays off')
  await admin.locator(tid('chs-ind-code')).fill('misc_x')
  ok(await admin.locator(tid('chs-ind-add')).isEnabled(), 'misc_x may be added')
  step('二手和招聘设置: "_misc" cannot be added, "misc_x" can')
})

// ---- 新闻专题: a bad address is told here, not sent ----
await part('F07b-20 a topic address with spaces is not sent', async () => {
  let sent = 0
  admin.on('request', r => { if (/\/admin\/news\/topics/.test(r.url()) && ['POST', 'PUT'].includes(r.method())) sent++ })
  await admin.goto(BASE + '/admin/news/topics')
  await admin.locator(tid('topic-new')).click()
  await admin.locator(tid('topic-name')).fill(`专题 ${tag}`)
  await admin.locator(tid('topic-slug')).fill('Annual Report 2026')
  await admin.locator(tid('topic-save')).click()
  await admin.locator(`${tid('topics-error')}:has-text("小写字母")`).waitFor()
  expect(sent, 0, 'nothing sent')
  step('新闻专题: "Annual Report 2026" told to use small letters, digits and dashes, nothing sent')
})

// ---- 广场城市 in English ----
await part('F07b-22 the countries in the page language', async () => {
  const en = await open({ width: 1440, height: 900 }, 'en-US')
  await adminIn(en)
  await en.goto(BASE + '/admin/community/plazas')
  const h = en.locator('section h4').first()
  await h.waitFor()
  const names = await en.locator('section h4').allInnerTexts()
  ok(names.some(x => /Philippines/.test(x)), 'Philippines in English: ' + names.join(', '))
  ok(!names.some(x => /菲律宾/.test(x)), 'not 菲律宾: ' + names.join(', '))
  await shot(en, 'b7f07-plazas')
  await en.context().close()
  step('广场城市 in English: ' + names.slice(0, 3).join(', '))
})

await browser.close()
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
const bad = errors.filter(e => !/401|403|404|409|422/.test(e))
if (bad.length) { console.log(bad.join('\n')); process.exit(1) }
console.log('review b7f e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
