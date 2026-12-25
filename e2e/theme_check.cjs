// Store templates in a browser (docs/STORE_THEME_DESIGN.md §8.3, §8.4):
//   1. the test stores (web/src/themes/fixtures) keep the shape of the real
//      store page's answer: every field the server gives, no field it does not;
//   2. MB4 on the real server: two of a good on the demo store's page show on
//      the cart bar what the quote gives for the goods (its subtotal less its
//      discount), the platform's numbers whatever the template;
//   3. every template drawn on the test stores (web/scripts/theme-render.mjs,
//      no database): in full, with the quality scores, for a template whose
//      files a pull request changes (all of them when the SDK, the shells, the
//      test stores or the checks change, and on main); else quickly (the
//      standard and the empty store on a phone). The report goes to
//      e2e/shots/theme-report (CI keeps it).
// Usage: BASE_URL=http://localhost:8080 node e2e/theme_check.cjs   (needs seed data and npm run build)
//        THEME_FULL=1 … draws every template in full
const { chromium } = require('playwright')
const { execFileSync, spawnSync } = require('node:child_process')
const { mkdirSync, readdirSync } = require('node:fs')
const { join, resolve } = require('node:path')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const ROOT = resolve(__dirname, '..')
mkdirSync(SHOTS, { recursive: true })
const step = (s) => console.log('✓ ' + s)
const fail = (s) => { throw new Error(s) }

// ---- 1. the test stores' shape ----

const { fixtureStore } = await import(join(ROOT, 'web/src/themes/fixtures/stores.mjs'))
const browser = await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' })
const page = await ctx.newPage()
const errors = []
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await page.goto(BASE + '/mall/s/makati?lang=zh')
const real = await page.evaluate(() => fetch('/api/v1/stores/makati?lang=zh').then(r => r.json()))
const t01 = fixtureStore('T01'), t16 = fixtureStore('T16'), t14 = fixtureStore('T14')
const keys = list => new Set(list.flatMap(o => Object.keys(o ?? {})))
const realItems = real.categories.flatMap(c => c.items), fxItems = [...t01.categories, ...t16.categories].flatMap(c => c.items)
// what one store has and another need not: an outlet's chain, a service's terms, a preview's mark
const MAY = new Set(['chain', 'service', 'preview', 'left', 'hq', 'description_tr', 'name_tr', 'details_tr', 'title_tr', 'texts_tr'])
const parts = [
  ['the store', [real], [t01, t14]], ['branch', [real.branch], [t01.branch, t16.branch]], ['brand', [real.brand], [t01.brand]],
  ['a category', real.categories, t01.categories], ['a good', realItems, fxItems], ['a promotion', real.promotions, t01.promotions],
  ['the look', [real.theme], [t01.theme]], ['the rating', [real.rating], [t01.rating]],
]
for (const [what, r, f] of parts) {
  const rk = keys(r.map(x => Object.fromEntries(Object.entries(x).filter(([k]) => k !== 'texts_tr')))), fk = keys(f)
  const missing = [...rk].filter(k => !fk.has(k) && !MAY.has(k)), extra = [...fk].filter(k => !rk.has(k) && !MAY.has(k))
  if (missing.length || extra.length) fail(`${what}: the test stores lack ${JSON.stringify(missing)} and have ${JSON.stringify(extra)} the server does not give (web/src/themes/fixtures/stores.mjs)`)
}
step('the test stores have every field the store page\'s answer has, and none it does not')

// ---- 2. the cart bar's amount is the quote's ----

const good = realItems.find(i => i.pickup_available && i.delivery_available && !i.sold_out && !(i.groups ?? []).length && !(i.notes ?? []).some(n => !n.free && n.tags.length))
if (!good) fail('the demo store has no good without choices')
// a new cart for pickup, priced as the quote below: the bar's amount is the goods' (no fee in it)
await page.evaluate(() => localStorage.setItem('cart:makati', JSON.stringify({ slug: 'makati', service: 'pickup', zoneId: null, lines: [], basket: 1 })))
await page.reload()
await page.waitForSelector(`[data-hm="item"][data-id="${good.id}"]`)
const add = page.locator(`[data-hm="item"][data-id="${good.id}"] [data-hm="add"]`).first()
await add.click()
await add.click()
await page.waitForTimeout(300)
const shown = (await page.locator('[data-testid="cart-total"]').textContent()).trim()
const quote = await page.evaluate(async id => {
  const r = await fetch('/api/v1/stores/makati/quotes', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'waimai-web' },
    body: JSON.stringify({ service_type: 'pickup', items: [{ item_id: id, qty: 2, option_ids: [] }] }) })
  return r.json()
}, good.id)
const { money } = await import(join(ROOT, 'web/src/moneyFmt.ts'))
const want = quote.totals ? money(quote.totals.subtotal - quote.totals.discount, real.branch.currency) : ''
if (shown !== want) fail(`two of ${good.name} show ${shown} on the cart bar; the quote's goods come to ${want} (${JSON.stringify(quote.totals ?? quote)})`)
step(`MB4: two of ${good.name} show ${shown} on the cart bar, the quote's subtotal less its discount`)
await browser.close()
if (errors.length) fail(errors.join('\n'))

// ---- 3. the templates on the test stores ----

// what the pull request changed (CI checks out its merge commit alone)
let changed = null
if (process.env.GITHUB_EVENT_NAME === 'pull_request' && !process.env.THEME_FULL) {
  try {
    execFileSync('git', ['fetch', '--no-tags', '--quiet', '--deepen=1'], { cwd: ROOT, stdio: 'ignore' })
    changed = execFileSync('git', ['diff', '--name-only', 'HEAD^1', 'HEAD'], { cwd: ROOT }).toString().split('\n').filter(Boolean)
  } catch { changed = null }
}
const themes = readdirSync(join(ROOT, 'web/src/themes'), { withFileTypes: true }).filter(d => d.isDirectory() && !['sdk', 'fixtures'].includes(d.name)).map(d => d.name)
const shared = ['web/src/themes/sdk/', 'web/src/themes/fixtures/', 'web/src/themes/pick.ts', 'web/src/themes/registry.ts', 'web/src/views/StoreShell.vue',
  'web/src/views/TableShell.vue', 'web/scripts/theme-render.mjs', 'web/scripts/theme-lab.mjs', 'web/scripts/theme-check.mjs', 'e2e/theme_check.cjs', 'web/src/cart.ts', 'web/src/cartSums.ts']
let full = themes
if (changed) full = changed.some(f => shared.some(s => f.startsWith(s))) ? themes : themes.filter(k => changed.some(f => f.startsWith(`web/src/themes/${k}/`)))
// a whole path: the render below runs in web/, and CI keeps the report from e2e/shots
const out = resolve(SHOTS, 'theme-report')
const quick = themes.filter(k => !full.includes(k))
// MB14 (a changed template's version) against what the pull request starts from
const args = [...themes, ...(quick.length ? ['--quick-only', quick.join(',')] : []), ...(changed ? ['--since', 'HEAD^1'] : []), '--out', out]
console.log(`  node web/scripts/theme-render.mjs ${args.join(' ')}`)
const r = spawnSync(process.execPath, [join(ROOT, 'web/scripts/theme-render.mjs'), ...args], { cwd: join(ROOT, 'web'), stdio: 'inherit' })
if (r.status !== 0) fail(`the templates did not pass; the report is in ${out}/report.html`)
step(`every template drawn on the test stores: ${full.length ? `${full.join(', ')} in full` : ''}${full.length && quick.length ? '; ' : ''}${quick.length ? `${quick.join(', ')} quickly` : ''}`)
console.log('store templates: all passed')

})().catch(e => { console.error(e); process.exit(1) })
