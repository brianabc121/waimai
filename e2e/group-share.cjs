// 分享群二维码 in a real browser (brian 2026-12-20: "为商家群组新增一个分享二维码
// 的功能，用户可以扫码识别打开加入群组"): the owner opens a group's QR card from
// the chat's title (this group's code, or the brand's), saves it as a
// picture, copies the link; a customer opens the link (what a scan opens),
// taps 登录后加入 and, signed in, is put in without a second tap; in the
// group's info the member opens 群二维码 and passes it on; a friend opening
// that link joins too and the member list says they came by a member's share.
// The code's page opened by a scan has nothing behind it: back goes to the
// store.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-share.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync, statSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, acceptDownloads: true })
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
async function login(p, user) {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// a new customer signing in from the login page they were sent to
async function signIn(p) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
}
const stamp = Date.now() % 100000

// ---- the owner: a fresh group, its QR card from the chat's title ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const bid = (await api(owner, 'GET', '/stores/makati')).branch.id
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {})
}
const name = `分享群 e2e${stamp}`
const gid = (await api(owner, 'POST', `/merchant/branches/${bid}/groups`, { name, speak: 'all', slow_secs: 0, is_default: true })).id
// the brand's joining gift: ₱20 off, on every card
const brandID = (await api(owner, 'GET', `/merchant/branches/${bid}/group-gift`)).brand_id
await api(owner, 'PUT', `/merchant/branches/${bid}/group-gift`, { brand_id: brandID, on: true, kind: 'store_free', value: 2000, threshold: 0, valid_days: 7, total: null })
const desk = await api(owner, 'GET', `/merchant/branches/${bid}/groups`)
const code = desk.groups.find(g => g.id === gid).code
const brandCode = desk.brand_codes[String(desk.groups.find(g => g.id === gid).brand_id)]
expect(code && brandCode && code !== brandCode, `the group's code ${code} and the brand's ${brandCode}`)

await owner.goto(`${BASE}/merchant/groups?g=${gid}`)
await owner.waitForSelector(`${tid('gd-name')}:has-text("${name}")`)
await owner.click(tid('gd-share'))
await owner.waitForSelector(`${tid('gsh-img')}[data-code="${code}"][data-gift*="20"]`)
expect(await owner.getAttribute(tid('gsh-img'), 'data-link') === `${BASE}/g/${code}`, 'the store\'s card leads to the code\'s page')
expect((await owner.innerText(tid('gsh-link'))).trim() === `${BASE}/g/${code}`, 'the link under the card')
await shot(owner, 'gsh-01-desk')
// the brand's code: the default group first, then the next with room
await owner.click(tid('gsh-pick-1'))
await owner.waitForSelector(`${tid('gsh-img')}[data-code="${brandCode}"]`)
await owner.click(tid('gsh-pick-0'))
await owner.waitForSelector(`${tid('gsh-img')}[data-code="${code}"]`)
const [pic] = await Promise.all([owner.waitForEvent('download'), owner.click(tid('gsh-save'))])
expect(pic.suggestedFilename() === `group-${code}.png`, `the picture's name: ${pic.suggestedFilename()}`)
const saved = `${SHOTS}/gsh-card-${code}.png`
await pic.saveAs(saved)
expect(statSync(saved).size > 20000, 'the saved card is a picture')
await owner.click(tid('gsh-copy'))
await owner.waitForSelector(tid('gsh-note'))
// the posters for the counter are on the card too
await owner.waitForSelector(tid('gsh-poster-a5'))
await owner.click(tid('gsh-close'))
await owner.waitForSelector(tid('gsh'), { state: 'detached' })
// and from the group's info, 分享二维码 under its code
await owner.click(tid('gd-qr'))
await owner.waitForSelector(`${tid('gsh-img')}[data-code="${code}"]`)
await owner.click(tid('gsh-close'))
step(`the owner turns the joining gift on and opens group #${gid}'s QR card from the title (code ${code}, the brand's ${brandCode}), saves it as group-${code}.png, copies the link; 分享二维码 in the info opens it too`)

// ---- a customer scans it: one tap, signed in, in ----
const amy = await open({ width: 390, height: 844 })
await amy.goto(`${BASE}/g/${code}`)
await amy.waitForSelector(`${tid('gj-name')}:has-text("${name}")`)
expect((await amy.innerText(tid('gj-join'))).includes('登录后加入'), 'signing in first')
await amy.click(tid('gj-join'))
await signIn(amy)
await amy.waitForURL(u => u.pathname === `/groups/${gid}`)
step('a customer opening the link (what a scan opens) taps 登录后加入 and, signed in, is in the group without a second tap')

// ---- the member passes the group's QR card on ----
await amy.click(tid('gc-info'))
await amy.waitForSelector(tid('gc-info-sheet'))
await amy.click(tid('gc-share'))
// the gift a friend gets, though the member has had theirs
await amy.waitForSelector(`${tid('gsh-img')}[data-code="${code}"][data-gift*="20"]`)
const shared = await amy.getAttribute(tid('gsh-img'), 'data-link')
expect(shared === `${BASE}/g/${code}?from=share`, `a member's card says it is shared: ${shared}`)
expect(await amy.locator(tid('gsh-pick-1')).count() === 0, 'a member has the group\'s own code only')
await shot(amy, 'gsh-02-member')
await amy.click(tid('gsh-close'))
step('in the group\'s info, 群二维码 opens the card of the group\'s own code with the joining gift, marked as a member\'s share')

// ---- a friend scans the member's card ----
const ben = await open({ width: 390, height: 844 })
await ben.goto(shared)
await ben.waitForSelector(`${tid('gj-name')}:has-text("${name}")`)
await shot(ben, 'gsh-03-join')
await ben.click(tid('gj-join'))
await signIn(ben)
await ben.waitForURL(u => u.pathname === `/groups/${gid}`)
const members = (await api(owner, 'GET', `/merchant/branches/${bid}/groups/${gid}/members`)).members
const sources = members.map(m => m.source).sort()
expect(JSON.stringify(sources) === '["qr","share"]', `where the two came from: ${sources}`)
await owner.goto(`${BASE}/merchant/groups?g=${gid}`)
await owner.click(tid('gd-t-members'))
await owner.waitForSelector(`${tid('gd-members')}`)
const friend = members.find(m => m.source === 'share')
await owner.click(`${tid('gd-member')}[data-id="${friend.customer_id}"] .gd-mem-row`)
await owner.waitForSelector(`${tid('gd-member')}[data-id="${friend.customer_id}"]:has-text("群友分享")`)
step('a friend opening the member\'s link joins the same way; the member list says they came by 群友分享')

// ---- a link that says "join" joins nobody (review 21f1e0c F10b-2) ----
const dan = await open({ width: 390, height: 844 })
await dan.goto(`${BASE}/account/login`)
await signIn(dan)
await dan.waitForURL(u => u.pathname !== '/account/login')
await dan.goto(`${BASE}/g/${code}?join=1`)
await dan.waitForSelector(`${tid('gj-name')}:has-text("${name}")`)
await dan.waitForURL(u => !u.search.includes('join='))
await dan.waitForTimeout(800)
expect(new URL(dan.url()).pathname === `/g/${code}`, `a signed-in visitor of a ?join=1 link was moved: ${dan.url()}`)
const still = (await api(owner, 'GET', `/merchant/branches/${bid}/groups/${gid}/members`)).members
expect(still.length === 2, `a ?join=1 link put its visitor in the group: ${still.length} members`)
await dan.click(tid('gj-join'))
await dan.waitForURL(u => u.pathname === `/groups/${gid}`)
step('a link ending in ?join=1 opened by a signed-in customer joins nobody: the mark goes from the address and the button waits; pressed, they are in')

// ---- the code's page opened by a scan: back goes to the store ----
const carl = await open({ width: 390, height: 844 })
await carl.goto(`${BASE}/g/${code}`)
await carl.waitForSelector(tid('gj-name'))
await carl.click(tid('gj-back'))
await carl.waitForURL(u => !u.pathname.startsWith('/g/'))
expect(new URL(carl.url()).pathname.endsWith('/s/makati'), `back from a scan: ${carl.url()}`)
step('back on the code\'s page opened by a scan goes to the store')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group share: all good')
})().catch(e => { console.error(e); process.exit(1) })
