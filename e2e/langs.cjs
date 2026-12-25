// The translations come with the pages that use them (docs/PERFORMANCE_DESIGN.md P13):
//   - the customers' pages in Thai, Arabic and Traditional Chinese, and the
//     store's back office and the staff workbench in Thai, show no text that
//     its language has and the page did not bring along (web/src/i18n.ts says
//     "no th text: key" in the console, which every e2e script fails on, see
//     patient-login.cjs);
//   - no page downloads a whole language;
//   - switching the language on the page translates all of it at once.
// Usage: BASE_URL=http://localhost:8080 node -r ./e2e/patient-login.cjs e2e/langs.cjs   (needs seed data)
const { chromium } = require('playwright')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const step = s => console.log('✓ ' + s)
const bad = []

async function open(lang, storageState) {
  const ctx = await browser.newContext({ viewport: storageState ? { width: 1440, height: 900 } : { width: 390, height: 844 }, locale: 'en-US', storageState })
  if (lang) await ctx.addCookies([{ name: 'lang', value: lang, url: BASE }])
  return ctx
}
// watch notes the texts a page is missing and what it downloads of a language.
function watch(page) {
  const seen = { files: new Set(), whole: [] }
  page.on('console', m => { if (/^no \S+ text: /.test(m.text())) bad.push(new URL(page.url()).pathname + ' ' + m.text()) })
  page.on('pageerror', e => bad.push(`${page.url()} pageerror: ${e.message}`))
  page.on('request', r => {
    const at = new URL(r.url()).pathname
    if (at.startsWith('/assets/texts/')) seen.files.add(at)
    if (/^\/assets\/(zh-Hant|th|vi|fr|ar|es|ru|ja|my|km)-[^/]*\.js$/.test(at)) seen.whole.push(at)
  })
  return seen
}
// walk opens the pages one after another in some tabs side by side.
async function walk(ctx, paths, tabs) {
  const left = [...paths]
  const all = await Promise.all(Array.from({ length: tabs }, async () => {
    const page = await ctx.newPage(), seen = watch(page)
    for (let p = left.shift(); p; p = left.shift()) {
      await page.goto(BASE + p, { waitUntil: 'load' })
      await page.waitForFunction(() => document.querySelector('#app')?.innerText.trim())
      await page.waitForTimeout(600)
    }
    await page.close()
    return seen
  }))
  return { files: all.reduce((n, s) => n + s.files.size, 0), whole: all.flatMap(s => s.whole) }
}
function good(what, seen) {
  if (bad.length) throw new Error(`${what}: ${bad.length} texts missing\n  ` + [...new Set(bad)].slice(0, 30).join('\n  '))
  if (seen.whole.length) throw new Error(`${what}: a whole language downloaded: ${seen.whole[0]}`)
  if (!seen.files) throw new Error(`${what}: no page brought any texts`)
  step(what)
}

// ---- customers ----
const CUSTOMER = ['/', '/s/makati', '/s/makati/checkout', '/orders', '/plaza', '/news', '/market', '/jobs', '/meetups', '/messages', '/me',
  '/me/addresses', '/me/coupons', '/me/settings', '/account/login', '/login', '/q/makati']
await Promise.all(['th', 'ar', 'zh-Hant'].map(async lang => {
  const ctx = await open(lang)
  good(`the customers' pages in ${lang}`, await walk(ctx, CUSTOMER, 2))
  await ctx.close()
}))

// ---- the language changed on the page ----
{
  const ctx = await open('en'), page = await ctx.newPage(), seen = watch(page)
  await page.goto(BASE + '/login')
  await page.locator('[data-testid=lang-btn]:visible').first().click()
  await page.click('[data-testid=lang-vi]')
  await page.waitForFunction(() => document.documentElement.lang === 'vi')
  await page.waitForTimeout(300)
  good('a page switched from English to Vietnamese where it stands', { files: seen.files.size, whole: seen.whole })
  await ctx.close()
}

// ---- the store and its staff ----
async function signIn(user, next) {
  const ctx = await open('en'), page = await ctx.newPage()
  await page.goto(BASE + '/login?next=' + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => u.pathname !== '/login')
  const state = await ctx.storageState()
  await ctx.close()
  return state
}
const STORE = ['orders', 'start', 'order/dine', 'order/delivery', 'order/platform', 'queue', 'progress', 'voids', 'members', 'addresses', 'tables',
  'messages', 'groups', 'rider-chats', 'assistant', 'support', 'menu', 'templates', 'media', 'brands', 'promos', 'item-promos', 'group-runs', 'posts',
  'meetups', 'marketing', 'cash', 'bills', 'fees', 'reconcile', 'stats', 'shifts', 'credit', 'delivery-map', 'staff', 'staff/roles', 'staff/attendance',
  'hiring', 'training', 'checklists', 'stock', 'requests', 'rota', 'dispatch', 'settings', 'open-api', 'membership'].map(p => '/merchant/' + p)
const [owner, rider] = await Promise.all([signIn('owner1', '/merchant'), signIn('rider1', '/work')])
const [desk, bag] = await Promise.all([open('th', owner), open('th', rider)])
const [a, b] = await Promise.all([walk(desk, STORE, 4), walk(bag, ['/work'], 1)])
good("the store's back office in th", a)
good('the staff workbench in th', b)

await browser.close()
console.log('langs: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
