// Opening a page of the store's desk reads each address once
// (docs/MERCHANT_PERF_DESIGN.md SD10), and the pages that only need the
// store's settings or the names of its goods do not read the whole catalogue
// (SD11).
// Usage: BASE_URL=http://localhost:8080 node e2e/readonce.cjs   (needs seed data)
const { chromium } = require('playwright')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }

const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN', serviceWorkers: 'block',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
const errors = []
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => /^\/merchant/.test(u.pathname))
// 班次 is off in the demo store (docs/MERCHANT_FEATURES_DESIGN.md F14): on
// for the shift report, off again at the end (it never had times, so
// nothing else changes)
const shifts = on => page.evaluate(async ([on]) => {
  const bid = localStorage.getItem('branch_id')
  const r = await fetch(`/api/v1/merchant/branches/${bid}/features/work_shifts`, { method: 'POST',
    headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: JSON.stringify({ on }) })
  return r.status
}, [on])
expect(await shifts(true) === 200, '班次 on')

let reads = [], last = 0
page.on('request', r => {
  const u = new URL(r.url())
  if (!u.pathname.startsWith('/api/v1/')) return
  last = Date.now()
  reads.push({ m: r.method(), u: u.pathname.slice(7) + u.search })
})
// quiet: nothing asked for a while (the event stream never ends, so not networkidle)
async function open(path) {
  reads = []; last = Date.now()
  await page.goto(BASE + path)
  while (Date.now() - last < 700) await page.waitForTimeout(100)
  return reads.filter(r => r.m === 'GET')
}

// the pages that read something twice before
const pages = ['settings', 'reconcile', 'commission', 'shifts', 'staff/attendance', 'staff/kitchen', 'staff/riders', 'homes/talks',
  'promos', 'delivery-map', 'order/platform', 'group-runs/new', 'bills', 'start', 'membership', 'order/delivery', 'riders', 'messages']
const whole = []
for (const p of pages) {
  const got = await open('/merchant/' + p)
  const seen = new Map()
  for (const r of got) seen.set(r.u, (seen.get(r.u) ?? 0) + 1)
  const twice = [...seen].filter(([, n]) => n > 1).map(([u, n]) => `${u} ×${n}`)
  expect(got.length > 3, `/merchant/${p} read nothing: ${JSON.stringify(got)}`)
  expect(!twice.length, `/merchant/${p} read twice: ${twice.join(', ')}`)
  if (got.some(r => /^\/merchant\/branches\/\d+\/menu(\?|$)/.test(r.u))) whole.push(p)
}
step(`${pages.length} pages opened, each address read once`)
expect(!whole.length, `the whole catalogue read on: ${whole.join(', ')}`)
step('none of them reads the whole catalogue')

expect(await shifts(false) === 200, '班次 off again')
expect(!errors.length, errors.join('\n'))
await browser.close()
console.log('readonce: all good')

})().catch(e => { console.error(e); process.exit(1) })
