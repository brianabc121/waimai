// Review 5b80f72, batch 11 (the plaza, news, the mall, jobs and second-hand,
// addresses and maps), the pages, in a real browser:
//  - 品牌页 and 城市页: a line that drops says so and offers 重试, not "没有这个
//    品牌" / "没有找到" (F11a-23: every failure read as "it does not exist");
//  - 找工作 on a phone: a filter ticked in the sheet and the sheet closed by a
//    tap beside it reads the list again (F11b-7: the badge said 筛选 1 over a
//    list that was not filtered);
//  - one post's page, then another's by a link: the second post shows (F11a-6:
//    the address changed, the first post stayed, likes went to it);
//  - 我的新闻 opened on a narrow window that is then made wide: the page shows
//    (F11a-12: "加载中" for good);
//  - a page in Thai (/th/…) whose split file is gone after an update reloads
//    on /th/… (F12-2: it lost the language);
//  - the back office where the browser refuses its storage still draws (F12-17:
//    the whole layout failed);
//  - 送餐地址 → 排行 that failed to load offers 重试 and loads (F12-4: the tab
//    stayed empty until a filter changed).
// The failures are made with page.route. The two posts are the demo store's,
// made here and deleted at the end; nothing else is changed.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b11f.cjs   (needs seed data, OTP_DEV_ECHO)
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

const HERE = { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|ERR_CONNECTION|EventSource|navigator.vibrate|dynamically imported module|Importing a module script/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
// a customer signs in with a new number (the code fills itself in with OTP_DEV_ECHO)
async function customerIn(page, next) {
  await page.goto(BASE + '/account/login?next=' + encodeURIComponent(next))
  await page.fill('[data-testid=login-phone]', '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await page.check('[data-testid=login-agree]')
  await page.click('[data-testid=login-send]')
  await page.waitForURL(u => u.pathname === next)
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b11f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const ok = (cond, what) => { if (!cond) throw new Error(what) }
// the app's own router: a link inside the app, without a page load
const goInApp = (page, path) => page.evaluate(p => document.querySelector('#app').__vue_app__.config.globalProperties.$router.push(p), path)

const tag = String(Date.now()).slice(-5)
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = must(await api(owner, 'GET', '/stores/makati'), 'the demo store')
const bid = store.branch.id
const made = []

try {
  // ---- 品牌页: a dropped line is not "no such brand" (F11a-23) ----
  await part('brand page', async () => {
    const page = await open({ width: 390, height: 844 })
    let drop = true
    await page.route('**/api/v1/mall/b/**', r => drop ? r.abort() : r.continue())
    await page.goto(BASE + `/mall/b/no-such-brand-${tag}`)
    await page.waitForSelector(tid('brand-failed'))
    ok(!(await page.locator(tid('brand-missing')).count()), 'a dropped line does not say there is no such brand')
    await shot(page, 'b11f-01-brand-failed')
    drop = false
    await page.click(tid('brand-retry'))
    await page.waitForSelector(tid('brand-missing'))
    step('品牌页: a dropped line offers 重试; read again, the brand that is not there says so')
    await page.context().close()
  })

  // ---- 城市页: the same (F11a-23) ----
  await part('city page', async () => {
    const page = await open({ width: 390, height: 844 })
    let drop = true
    await page.route('**/api/v1/mall/city**', r => drop ? r.abort() : r.continue())
    await page.goto(BASE + '/mall/ph')
    await page.waitForSelector(tid('city-failed'))
    ok(!(await page.locator(tid('city-missing')).count()), 'a dropped line is not "没有找到"')
    drop = false
    await page.click(tid('city-retry'))
    await page.waitForSelector(tid('city-page'))
    step('城市页: a dropped line offers 重试, and the city page loads on it')
    await page.context().close()
  })

  // ---- 找工作 on a phone: closing the filter sheet by a tap beside it (F11b-7) ----
  await part('jobs filter sheet', async () => {
    const page = await open({ width: 390, height: 844 }, HERE)
    await page.goto(BASE + '/jobs')
    await page.waitForSelector(tid('jobs-filter'))
    const close = page.locator(tid('cities-close'))
    if (await close.isVisible().catch(() => false)) await close.click()
    await page.click(tid('jobs-filter'))
    await page.waitForSelector(tid('jobs-filter-sheet'))
    await page.click('[data-fkind="part"]')
    const asked = page.waitForRequest(r => /\/api\/v1\/jobs\?/.test(r.url()) && /[?&]kind=part\b/.test(r.url()))
    await page.mouse.click(195, 12) // on the mask, above the sheet
    await asked
    await page.waitForSelector(tid('jobs-filter-sheet'), { state: 'detached' })
    await shot(page, 'b11f-02-jobs-filtered')
    step('找工作: 兼职 ticked and the sheet closed beside it, the list is read for 兼职')
    await page.context().close()
  })

  // ---- one post, then another by a link inside the app (F11a-6) ----
  await part('post to post', async () => {
    const mk = async (body) => {
      const r = must(await api(owner, 'POST', `/merchant/branches/${bid}/posts`, { brand_ids: [], template: '', body, media: [], cards: [], pin: false, comments_on: true, plaza: false }), 'a post')
      made.push(...r.ids)
      return r.ids[0]
    }
    const a = await mk(`第一条 ${tag}`), b = await mk(`第二条 ${tag}`)
    const page = await open({ width: 390, height: 844 })
    await page.goto(BASE + `/p/${a}`)
    await page.waitForSelector(`${tid('post')}[data-id="${a}"]`)
    await goInApp(page, `/p/${b}`)
    await page.waitForURL(u => u.pathname === `/p/${b}`)
    await page.waitForSelector(`${tid('post')}[data-id="${b}"]`)
    ok((await page.locator(tid('post')).innerText()).includes(`第二条 ${tag}`), 'the second post shows')
    await shot(page, 'b11f-03-second-post')
    step('动态: from one post to another by a link, the page shows the other')
    await page.context().close()
  })

  // ---- 我的新闻: narrow, then wide (F11a-12) ----
  await part('my news wider', async () => {
    const page = await open({ width: 600, height: 900 })
    await customerIn(page, '/me/news')
    await page.waitForSelector(tid('my-news-none'))
    await page.setViewportSize({ width: 1100, height: 900 })
    await page.waitForSelector(`.pzp ${tid('my-news-none')}`)
    await shot(page, 'b11f-04-my-news-wide')
    step('我的新闻: opened narrow, the window made wide, the page still shows')
    await page.context().close()
  })

  // ---- a page in Thai after an update (F12-2) ----
  await part('stale build keeps the language', async () => {
    // no service worker: it would hand out the old files itself
    const page = await open({ width: 390, height: 844 }, { serviceWorkers: 'block' })
    await page.goto(BASE + '/th/')
    await page.waitForSelector(tid('tab-home'))
    // the built files of before the update are gone; 二手闲置 was not opened yet
    await page.route('**/assets/**', r => r.fulfill({ status: 404, body: 'gone' }))
    const reload = page.waitForEvent('framenavigated', { predicate: f => f === page.mainFrame() && new URL(f.url()).pathname.endsWith('/market') })
    await goInApp(page, '/market').catch(() => null)
    await reload
    const at = new URL(page.url()).pathname
    ok(at === '/th/market', `the reload stays in Thai: ${at}`)
    step('an update while on /th/: the screen opened is loaded again at /th/market')
    await page.context().close()
  })

  // ---- the back office without storage (F12-17) ----
  await part('back office without storage', async () => {
    const page = await open({ width: 1440, height: 900 })
    await login(page, 'owner1')
    await page.context().addInitScript(() => {
      const was = Storage.prototype.getItem
      Storage.prototype.getItem = function (k) { if (String(k).startsWith('nav_folded:')) throw new DOMException('denied', 'SecurityError'); return was.call(this, k) }
    })
    await page.goto(BASE + '/merchant/orders')
    await page.waitForSelector(tid('nav-members'))
    step('后台: the browser refusing its storage, the menu still draws')
    await page.context().close()
  })

  // ---- 送餐地址 → 排行: failed, then 重试 (F12-4) ----
  await part('address ranking retry', async () => {
    const page = await open({ width: 1440, height: 900 })
    await login(page, 'owner1')
    let drop = true
    await page.route('**/delivery-stats/top?**', r => drop ? r.abort() : r.continue())
    await page.goto(BASE + '/merchant/addresses')
    await page.waitForSelector(tid('tab-top'))
    await page.click(tid('tab-top'))
    await page.waitForSelector(tid('addr-top-retry'))
    await shot(page, 'b11f-05-ranking-failed')
    drop = false
    await page.click(tid('addr-top-retry'))
    await page.waitForSelector(tid('dab-kpis'))
    await page.waitForSelector(tid('addr-top-retry'), { state: 'detached' })
    step('送餐地址: the ranking that failed offers 重试 and loads on it')
    await page.context().close()
  })
} finally {
  for (const id of made) await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${id}`).catch(() => null)
}

if (failed.length) { console.log(`\n${failed.length} of ${parts} parts failed: ${failed.join(', ')}`); await browser.close(); process.exit(1) }
// pages that failed on purpose log their failures; nothing else may
const bad = errors.filter(e => !/net::ERR_FAILED|404|network error|Failed to fetch/.test(e))
if (bad.length) { console.log(bad.join('\n')); await browser.close(); process.exit(1) }
console.log(`\nall ${parts} parts passed`)
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
