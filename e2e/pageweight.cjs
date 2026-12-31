// How much a page downloads at the first visit (docs/PERFORMANCE_DESIGN.md P17):
// the mall's home, a store in Chinese and in Thai, and the order desk, each
// against its limits in e2e/pageweight.json, with the helper on as people get it. The program's files (JS, CSS, the
// texts of the language, fonts) are counted as gzip sends them, whatever this
// server does; pictures as they are. A page over its limit fails. When it
// really has to grow, raise the limit in that file and say why in the pull
// request; when it got lighter, lower it (the script says so).
// Usage: BASE_URL=http://localhost:8080 node -r ./e2e/patient-login.cjs e2e/pageweight.cjs   (needs seed data)
const { chromium } = require('playwright')
const { gzipSync } = require('node:zlib')
const limits = require('./pageweight.json')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()

async function weigh({ path, lang, storageState }) {
  const ctx = await browser.newContext({ viewport: storageState ? { width: 1440, height: 900 } : { width: 390, height: 844 },
    locale: 'zh-CN', serviceWorkers: 'block', storageState })
  if (lang) await ctx.addCookies([{ name: 'lang', value: lang, url: BASE }])
  const page = await ctx.newPage(), got = []
  page.on('requestfinished', r => got.push(r))
  await page.goto(BASE + path, { waitUntil: 'load' })
  // the page is there once nothing more came for a second
  for (let n = -1; n !== got.length;) { n = got.length; await page.waitForTimeout(1000) }
  const sum = { files: 0, files_kb: 0, pictures_kb: 0 }, counted = new Set()
  for (const r of got) {
    if (counted.has(r.url())) continue // a part's file comes down once and is opened from the browser's cache (web/scripts/parts.mjs)
    counted.add(r.url())
    const u = new URL(r.url()), res = await r.response()
    if (u.origin !== new URL(BASE).origin || !res || res.status() !== 200) continue
    const body = await res.body().catch(() => null)
    if (!body) continue
    if (/^\/assets\//.test(u.pathname) && !/\.(png|jpe?g|webp|gif|avif)$/.test(u.pathname)) { sum.files++; sum.files_kb += /\.woff2$/.test(u.pathname) ? body.length : gzipSync(body, { level: 5 }).length }
    else if (/^image\//.test(res.headers()['content-type'] || '')) sum.pictures_kb += body.length
  }
  sum.files_kb = Math.round(sum.files_kb / 1024); sum.pictures_kb = Math.round(sum.pictures_kb / 1024)
  await ctx.close()
  return sum
}

async function signIn(user) {
  const ctx = await browser.newContext({ locale: 'zh-CN' }), page = await ctx.newPage()
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => u.pathname !== '/login')
  const state = await ctx.storageState()
  await ctx.close()
  return state
}

// measured as people get it: with the helper on (the platform's default; the
// e2e server has it off for the other scripts), put back as it was after
const admin = await browser.newContext({ locale: 'zh-CN' }), ap = await admin.newPage()
await ap.goto(BASE + '/admin/login')
await ap.fill('input[autocomplete=username]', 'admin')
await ap.fill('input[type=password]', 'demo1234')
await ap.click('button.primary')
await ap.waitForURL(u => !/\/login$/.test(u.pathname))
const settings = async (method, data) => {
  const res = await ap.request.fetch(BASE + '/api/v1/admin/settings', { method, data, headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' } })
  if (!res.ok()) throw new Error(`${method} /admin/settings: ${res.status()} ${await res.text()}`)
  return res.json()
}
const KEYS = ['HELPER_CUSTOMER_ON', 'HELPER_MERCHANT_ON']
const was = (await settings('GET')).items.filter(i => KEYS.includes(i.key))
const back = Object.fromEntries(KEYS.map(k => { const i = was.find(x => x.key === k); return [k, i?.source === 'admin' ? i.value : ''] }))
await settings('PUT', { values: { HELPER_CUSTOMER_ON: 'true', HELPER_MERCHANT_ON: 'true' } })

const over = []
let owner
try {
  for (const [name, l] of Object.entries(limits.pages)) {
    if (l.user) owner ??= await signIn(l.user)
    const w = await weigh({ path: l.path, lang: l.lang, storageState: l.user ? owner : undefined })
    console.log(`${name}: ${w.files_kb} KB in ${w.files} files (limit ${l.files_kb})` + (l.pictures_kb ? `, ${w.pictures_kb} KB of pictures (limit ${l.pictures_kb})` : ''))
    for (const k of ['files_kb', 'pictures_kb']) {
      if (l[k] && w[k] > l[k]) over.push(`${name}: ${w[k]} KB ${k === 'files_kb' ? 'of program files' : 'of pictures'}, the limit is ${l[k]} KB`)
      else if (l[k] && w[k] < l[k] * 0.8) console.log(`  lighter than its limit by more than a fifth: lower ${k} in e2e/pageweight.json`)
    }
  }
} finally {
  await settings('PUT', { values: back })
}
await browser.close()
if (over.length) throw new Error(over.join('\n  ') + '\n  Make the page lighter, or raise the limit in e2e/pageweight.json and say why in the pull request.')
console.log('pageweight: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
