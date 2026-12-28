// 关注 第三批下 in a real browser (docs/FOLLOW_DESIGN.md §23.8; GS32, GS86–GS88):
// the Makati store puts a job up; Ann, who follows the store, finds one line
// about it among the posts of 关注 ("… 发布了一个职位：…"), and the line opens
// the job. 发布 above the list puts such lines away, and the page remembers.
// Bob's privacy page has "把我发布的职位、房源、黄页告诉粉丝", off to begin
// with; he turns it on. 分享主页 on Bob's page draws the poster with his
// followers and the page's QR; the store's own 分享 draws the store's. 关注
// and the lists tell search engines to keep out.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-notes.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync, writeFileSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing several people would use one
// person's share up (the server takes the address a proxy on this machine names)
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const text = async (loc) => (await loc.first().innerText()).replace(/\s+/g, ' ').trim()
// customers' writes are limited by address (60 a minute), and the scripts
// run before this one may have used them up: such a refusal is waited out
const api = async (page, method, path, data, headers = {}) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  const me = await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return { p, handle: me.handle, name: nickname }
}
async function staff(user, viewport = { width: 1440, height: 900 }) {
  const p = await open(viewport)
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
  return p
}
const phoneSize = { width: 390, height: 844 }

// ---- the store puts a job up (the platform lets a new store's first one out) ----
const owner = await staff('owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id, storeName = store.branch.name
const title = `周末服务员 e2e${stamp}`
let job = await api(owner, 'POST', `/merchant/branches/${bid}/hire/posts`, { category: 'waiter', title, kind: 'part', headcount: 1, pay_min: 70000, pay_max: 85000, pay_unit: 'day',
  perks: ['meals'], langs: [{ code: 'zh', level: 'speak' }], experience: 'any', permit: 'have', body: '周六周日中午，招待客人、上餐、收台。' }, { 'Idempotency-Key': `fo-notes-${stamp}` })
if (job.status === 'pending') {
  const admin = await staff('admin')
  await admin.goto(BASE + '/admin/community')
  const kase = admin.locator(tid('cyq-case'), { hasText: title })
  await kase.waitFor()
  await kase.click()
  await admin.waitForSelector(`${tid('cyq-body')}:has-text("${title}")`)
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await kase.waitFor({ state: 'detached' })
  job = await api(owner, 'GET', `/merchant/branches/${bid}/hire/posts/${job.id}`)
}
expect(job.status === 'published', `the job is out: ${job.status}`)
step(`the Makati store puts job #${job.id} up`)

try {
  // ---- Ann follows the store: one line about the job among the posts of 关注 ----
  const ann = await customer(phoneSize, `安安${stamp}`)
  const bob = await customer(phoneSize, `阿杰${stamp}`)
  await api(ann.p, 'PUT', '/customer/favorites/makati?source=store', {})
  await api(ann.p, 'PUT', `/customer/follows/people/${bob.handle}?source=page`, {})
  await ann.p.goto(BASE + '/plaza/following')
  if (await ann.p.locator(tid('cities-close')).isVisible().catch(() => false)) await ann.p.click(tid('cities-close'))
  const line = ann.p.locator(`${tid('follow-note')}[data-kind=job]`, { hasText: title })
  await line.waitFor()
  const said = await text(line)
  expect(said.includes(`${storeName} 发布了一个职位：${title}`), `the line says who put what up: ${said}`)
  // the line is one line of the phone's width: its end is cut, never the page made wider
  const box = await line.evaluate(el => { const r = el.getBoundingClientRect(); return [Math.round(r.right), document.documentElement.clientWidth, document.documentElement.scrollWidth] })
  if (process.env.DEBUG_NOTES) console.log('box', box, await ann.p.evaluate(() => [...document.querySelectorAll('.fw-note, .fw-note > *, .fw-list, .fw-main, .post')].slice(0, 12).map(e => e.className + ':' + Math.round(e.getBoundingClientRect().left) + '-' + Math.round(e.getBoundingClientRect().right))))
  expect(box[0] <= box[1] && box[2] <= box[1], `the line fits the phone: ${box}`)
  await shot(ann.p, 'fo-40-note')
  await line.click()
  await ann.p.waitForURL(u => u.pathname === `/jobs/${job.id}`)
  step('关注 has one line for the job the store put up, and the line opens the job')

  // ---- 发布 puts such lines away, and the page remembers ----
  await ann.p.goto(BASE + '/plaza/following')
  await line.waitFor()
  const asked = ann.p.waitForRequest(r => /\/api\/v1\/plaza\/following$/.test(new URL(r.url()).pathname) && new URL(r.url()).searchParams.get('notes') === '0')
  await ann.p.click(tid('follow-notes-toggle'))
  await asked
  await line.waitFor({ state: 'detached' })
  expect(await ann.p.locator(tid('follow-note')).count() === 0, 'no lines once put away')
  await ann.p.reload()
  await ann.p.waitForSelector(tid('follow-notes-toggle'))
  await ann.p.waitForTimeout(800)
  expect(await ann.p.locator(tid('follow-note')).count() === 0, 'still away after a reload')
  await ann.p.click(tid('follow-notes-toggle'))
  await line.waitFor()
  step('发布 puts the lines away and brings them back; the page remembers which')

  // ---- Bob's privacy: telling followers of his jobs, homes and directory entries is his to turn on ----
  await bob.p.goto(BASE + '/me/privacy')
  await bob.p.waitForSelector(tid('privacy-tell-posted'))
  expect(!(await bob.p.isChecked(tid('privacy-tell-posted'))), 'off to begin with')
  await bob.p.check(tid('privacy-tell-posted'))
  await bob.p.waitForFunction(async () => (await (await fetch('/api/v1/customer/community/privacy')).json()).tell_posted === true)
  await shot(bob.p, 'fo-41-privacy')
  step('隐私设置: "把我发布的职位、房源、黄页告诉粉丝" is off until Bob turns it on')

  // ---- 分享主页: the poster with the followers and the page's QR ----
  await ann.p.goto(BASE + `/u/${bob.handle}`)
  await ann.p.waitForSelector(tid('person-stats'))
  await ann.p.click(tid('person-share'))
  const img = ann.p.locator(tid('profile-share-img'))
  await img.waitFor()
  const link = await img.getAttribute('data-link')
  // ?via=link: who follows from there is counted as "分享链接"
  expect(link === `${BASE}/u/${bob.handle}?via=link`, `the poster leads to the page: ${link}`)
  expect((await text(ann.p.locator(tid('profile-share-link')))) === link, 'the link is under the poster')
  const size = await img.evaluate(el => [el.naturalWidth, el.naturalHeight])
  expect(size[0] === 720 && size[1] > 900, `the poster is drawn: ${size}`)
  writeFileSync(`${SHOTS}/fo-42-poster-person.png`, Buffer.from((await img.getAttribute('src')).split(',')[1], 'base64'))
  await shot(ann.p, 'fo-42-share')
  await ann.p.click(tid('profile-share-close'))
  await ann.p.locator(tid('profile-share')).waitFor({ state: 'detached' })
  step(`分享主页 on ${bob.name}'s page draws the poster with the page's QR`)

  await ann.p.goto(BASE + '/mall/s/makati')
  await ann.p.locator(tid('share')).first().waitFor()
  await ann.p.locator(tid('share')).first().click()
  await img.waitFor()
  expect((await img.getAttribute('data-link')) === `${BASE}/mall/s/makati?via=link`, `the store's poster leads to the store: ${await img.getAttribute('data-link')}`)
  writeFileSync(`${SHOTS}/fo-43-poster-store.png`, Buffer.from((await img.getAttribute('src')).split(',')[1], 'base64'))
  await shot(ann.p, 'fo-43-share-store')
  await ann.p.click(tid('profile-share-close'))
  step("the store's 分享 draws the store's poster")

  // ---- search engines keep out of 关注 and the lists ----
  for (const path of ['/plaza/following', '/plaza/following/list', `/u/${bob.handle}/follows`]) {
    const r = await ann.p.request.get(BASE + path)
    expect(/noindex/.test(r.headers()['x-robots-tag'] || ''), `${path} says noindex: ${r.headers()['x-robots-tag']}`)
  }
  step('关注, its lists and a person\'s lists say noindex')
} finally {
  // the job is taken down: the next run's line is its own
  await api(owner, 'DELETE', `/merchant/branches/${bid}/hire/posts/${job.id}`).catch(() => null)
}

await browser.close()
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('follow notes: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
