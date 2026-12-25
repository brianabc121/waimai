// 河马新闻, the third batch, in a real browser (docs/NEWS_DESIGN.md §14):
// the desk puts out an important local story and a safety alert ticked
// "推送" (another editor who may review lets it go); the mall's home shows
// the story in "今日要闻", which the × hides for a week. A signed-in reader
// with reminders on is pushed the alert. They pass the story on: the copied
// link carries a code of its own, the share picture and WeChat's draw one
// with a QR code, WhatsApp opens with the link, and the fan group they are in
// gets the story's card (the owner then keeps the news out of the group).
// A newcomer opens the link with its code, signs up and reads to the end; a
// reader in Singapore is counted against its licence. The data page shows
// the reads the code brought, the sign-up, the ways, the push and Singapore.
// WeChat's browser gets its line; the story ends with Google's favorites
// button; the reader switches the morning news on in 推送设置.
// Usage: BASE_URL=http://localhost:8080 node e2e/news3.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const stamp = Date.now() % 100000
const UA = 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36'
// Manila: the mall's place, so the news is the Philippines'
const HERE = { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, ...more })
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
const api = async (page, method, path, data, session = 'admin') => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...(session ? { 'X-Session': session } : {}) } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function adminLogin(p, user, password = 'demo1234', path = '/admin/login') {
  await p.goto(BASE + path)
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  // the second step fills itself in (OTP_DEV_ECHO); a first sign-in of a
  // platform account sets it up and shows the backup codes once
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
async function signUp(p) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname !== '/account/login')
}
const sleep = (ms) => new Promise(ok => setTimeout(ok, ms))

// ---- the desk: an important local story, a safety alert to push ----
const admin = await open({ width: 1440, height: 900 })
await adminLogin(admin, 'admin')
await admin.goto(BASE + '/admin/news/new')
await admin.waitForSelector(tid('news-edit'))
await admin.click('[data-side=settings]')
await admin.selectOption(tid('nf-section'), { label: '本地' })
await admin.selectOption(tid('nf-scope'), 'country')
await admin.selectOption(tid('nf-country'), 'PH')
const title = `移民局年度报告一月二日开始办理 ${stamp}`
await admin.fill(tid('nf-title'), title)
await admin.fill(tid('nf-dek'), '在菲律宾持有 ACR I-Card 的外国人每年都要做，逾期会被罚款。')
await admin.fill(tid('nf-p'), '菲律宾移民局今天发布公告，2027 年度报告从一月二日开始办理，三月一日截止。持有 ACR I-Card 的外国人都要本人到场办理，' +
  '逾期每人罚款五百比索。移民局说今年可以在网上预约，也可以直接去各地办公室办理，马尼拉总部周六也开门，时间是早上八点到下午五点。' +
  `办理时要带护照原件和复印件、ACR I-Card，以及去年的年度报告收据。本报道编号 ${stamp}。`)
const impact = admin.locator(tid('nf-impact'))
await impact.nth(0).fill('三月一日前去移民局报到，逾期要罚款')
await impact.nth(1).fill('带护照、ACR I-Card 和去年的收据')
await admin.fill(tid('nf-src-name'), '菲律宾移民局')
await admin.fill(tid('nf-src-url'), 'https://immigration.gov.ph/')
await admin.click(tid('nf-title-cover'))
await admin.waitForSelector(tid('nf-cover'))
await admin.click('[data-side=check]')
for (const k of ['sources', 'no_names']) await admin.check(`[data-check=${k}]`)
// a draft saves itself (docs/NEWS_DESK_DESIGN.md §10.3): its address once it has one, "已自动保存" once all is in
await admin.waitForURL(/\/admin\/news\/\d+$/)
await admin.waitForSelector(`${tid('nf-saved')}[data-st=saved]`)
const storyId = Number(new URL(admin.url()).pathname.split('/').pop())
// 重要, then out (the weight by the API: the page sets it the same way)
const draft = await api(admin, 'GET', `/admin/news/articles/${storyId}`)
await api(admin, 'PUT', `/admin/news/articles/${storyId}`, { ...draft, weight: 'important' })
await api(admin, 'POST', `/admin/news/articles/${storyId}/publish`, {})
step(`the desk puts out the important story #${storyId}`)

// a safety alert ticked "推送": the admin may tick it, another who may review lets it go
const info = await api(admin, 'GET', '/admin/news/me')
const safety = info.sections.find(s => s.alert)
expect(safety, 'a safety section')
const { id: alertId } = await api(admin, 'POST', `/admin/news/articles/${storyId}/copy`, {})
const copy = await api(admin, 'GET', `/admin/news/articles/${alertId}`)
const alertTitle = `台风停课通知 ${stamp}`
await api(admin, 'PUT', `/admin/news/articles/${alertId}`, { ...copy, title: alertTitle, section_id: safety.id, weight: 'normal', push: true,
  checks: { facts: true, sources: true, no_names: true } })
await admin.goto(`${BASE}/admin/news/${alertId}`)
// the page is there before the story is: its status shows once it is read
await admin.waitForSelector(tid('news-edit-status'))
await admin.click('[data-side=settings]')
expect(await admin.locator(tid('nf-push')).isChecked(), '"推送" is ticked on the alert')
await shot(admin, 'nw3-01-push')
await api(admin, 'POST', `/admin/news/articles/${alertId}/submit`, {})
step(`the safety alert #${alertId} is ticked "推送" and waits for another editor`)

// ---- a reader: 今日要闻 on the mall's home ----
const reader = await open({ width: 390, height: 844 }, { ...HERE, userAgent: UA + ` reader${stamp}`, permissions: ['geolocation', 'clipboard-read', 'clipboard-write'] })
await reader.goto(BASE + '/')
await reader.waitForSelector(tid('news-today'))
const today = await api(reader, 'GET', '/news/today?cc=PH&lang=zh', undefined, null)
expect(today.items.some(x => x.id === storyId), `"今日要闻" has the story: ${today.items.map(x => x.id)}`)
await shot(reader, 'nw3-02-today')
await reader.click(tid('news-today-off'))
await reader.waitForSelector(tid('news-today'), { state: 'detached' })
await reader.reload()
await reader.waitForSelector(tid('mall-banners'))
await sleep(800)
expect(await reader.locator(tid('news-today')).count() === 0, 'the × hides "今日要闻"')
step('the mall\'s home shows the story in "今日要闻"; the × hides it')

// signed in, with reminders in this browser, reading the Philippines' news
await reader.goto(`${BASE}/news/${storyId}`)
await reader.waitForSelector(tid('news-article'))
expect((await reader.locator(tid('news-google')).getAttribute('href')).includes('/preferences/favorites?q='), 'Google\'s favorites button')
await reader.click(tid('news-like'))
await signUp(reader)
await reader.waitForSelector(tid('news-article'))
await api(reader, 'POST', '/customer/devices', { token: JSON.stringify({ endpoint: `https://fcm.googleapis.com/fcm/send/e2e-news-${stamp}`, keys: { p256dh: 'x', auth: 'y' } }) }, null)
// the country whose news a reader reads is kept by the home's first page of
// news; the page's frame (news-home) shows before it comes back
const homeRead = reader.waitForResponse(r => /\/api\/v1\/news\/home\?.*offset=0/.test(r.url()) && r.ok())
await reader.goto(BASE + '/news')
await reader.waitForSelector(tid('news-home'))
await homeRead
let prefs = await api(reader, 'GET', '/customer/news/prefs', undefined, null)
expect(prefs.country === 'PH' && prefs.alert && !prefs.daily && prefs.devices === 1, `the reader's pushes: ${JSON.stringify(prefs)}`)
step('the reader signs up, has reminders on and reads the Philippines\' news: safety alerts on, morning news off')

// 推送设置
await reader.goto(BASE + '/me/news?tab=push')
await reader.waitForSelector(tid('news-prefs'))
await reader.check(tid('news-pref-daily'))
await reader.waitForFunction(async () => (await (await fetch('/api/v1/customer/news/prefs')).json()).daily === true)
await shot(reader, 'nw3-03-prefs')
step('推送设置: the morning news switched on')

// another who may review lets the alert go: the worker's next turn pushes it
const { editor, password } = await api(admin, 'POST', '/admin/news/editors',
  { username: `rev${stamp}`, name: `复核${stamp}`, slug: `rev-${stamp}`, bio: '', avatar: '', can_review: true })
const reviewer = await open({ width: 1280, height: 800 })
await adminLogin(reviewer, editor.username, password)
await api(reviewer, 'POST', `/admin/news/articles/${alertId}/approve`, {})
step('another editor who may review lets the alert go')

// ---- passing it on ----
await reader.goto(`${BASE}/news/${storyId}`)
await reader.waitForSelector(tid('news-article'))
await reader.click(tid('news-share'))
await reader.waitForSelector(tid('news-share-sheet'))
await shot(reader, 'nw3-04-share')
await reader.click(tid('share-link'))
await reader.waitForSelector(tid('news-share-sheet'), { state: 'detached' })
const copied = await reader.evaluate(() => navigator.clipboard.readText())
const code = copied.match(/\/news\/\d+\?s=([A-Za-z0-9]{8})$/)?.[1]
expect(code && copied.startsWith(title), `the copied link has the title and a code: ${copied}`)
// the share picture, and WeChat's
await reader.click(tid('news-share'))
await reader.click(tid('share-image'))
await reader.waitForSelector(`${tid('news-share-image')}[src^="data:image/png"]`)
await shot(reader, 'nw3-05-picture')
await reader.click(tid('share-back'))
await reader.click(tid('share-wechat'))
await reader.waitForSelector(`${tid('news-share-image')}[src^="data:image/png"]`)
expect((await reader.locator(tid('share-image-hint')).innerText()).includes('微信'), 'WeChat\'s hint')
await reader.click(`${tid('news-share-sheet')} .sheet-foot button`)
step(`the copied link carries the code ${code}; the share picture and WeChat's are drawn with the QR code`)

// on a computer: WhatsApp opens with the link and its own code
const desk = await open({ width: 1280, height: 860 })
await desk.goto(`${BASE}/news/${storyId}`)
await desk.waitForSelector(tid('news-article'))
await desk.click(tid('news-share'))
const [wa] = await Promise.all([desk.context().waitForEvent('page'), desk.click(tid('share-whatsapp'))])
const waURL = decodeURIComponent(wa.url())
expect(/wa\.me|whatsapp/.test(waURL) && /\?s=[A-Za-z0-9]{8}/.test(waURL) && !waURL.includes(code), `WhatsApp gets a code of its own: ${waURL}`)
await wa.close()
step('on a computer, WhatsApp opens with the link and a code of its own')

// ---- a fan group: the story's card; the owner keeps the news out ----
const owner = await open({ width: 1440, height: 900 })
await adminLogin(owner, 'owner1', 'demo1234', '/login')
const store = await api(owner, 'GET', '/stores/makati', undefined, null)
const bid = store.branch.id
for (const g of (await api(owner, 'GET', `/merchant/branches/${bid}/groups`, undefined, null)).groups.filter(x => x.status === 'active')) {
  await api(owner, 'POST', `/merchant/branches/${bid}/groups/${g.id}/dissolve`, {}, null)
}
await owner.goto(BASE + '/merchant/groups')
await owner.waitForSelector(tid('group-desk'))
await owner.click(tid('gd-new'))
await owner.waitForSelector(tid('gd-make'))
const groupName = `新闻群 e2e${stamp}`
await owner.fill(tid('gd-make-name'), groupName)
await owner.click(tid('gd-make-go'))
await owner.waitForSelector(`${tid('gd-name')}:has-text("${groupName}")`)
const groupCode = (await owner.locator(tid('gd-code')).innerText()).trim()
await owner.selectOption(tid('gd-speak'), 'all')
await owner.selectOption(tid('gd-slow'), '0')
expect(await owner.locator(tid('gd-news-on')).isChecked(), '"允许群员发新闻" is on by default')
await owner.click(tid('gd-save'))
await owner.waitForSelector(`${tid('gd-note')}:has-text("已保存")`)
const joined = await api(reader, 'POST', '/customer/groups/join', { code: groupCode, source: 'store', device: `e2e-${stamp}` }, null)

await reader.click(tid('news-share'))
await reader.click(tid('share-group'))
await reader.waitForSelector(tid('share-groups'))
await reader.click(`${tid('share-group-item')}:has-text("${groupName}")`)
await reader.fill(tid('share-group-words'), '大家记得去办')
await shot(reader, 'nw3-06-group')
await reader.click(tid('share-group-send'))
// what came of it: sent (the sheet closes), refused (it says why), or the community's gate the first time
const outcome = () => Promise.race([
  reader.waitForSelector(tid('news-share-sheet'), { state: 'detached' }).then(() => ''),
  reader.waitForSelector(tid('share-group-error')).then(e => e.innerText()),
  reader.waitForSelector(tid('community-gate')).then(() => 'gate'),
])
let why = await outcome()
if (why === 'gate') {
  await reader.check(tid('gate-age'))
  await reader.check(tid('gate-rules'))
  await reader.fill(tid('gate-name'), `新闻读者${stamp}`)
  await reader.click(tid('gate-ok'))
  await reader.waitForSelector(tid('community-gate'), { state: 'detached' })
  why = await Promise.race([
    reader.waitForSelector(tid('news-share-sheet'), { state: 'detached' }).then(() => ''),
    reader.waitForSelector(tid('share-group-error')).then(e => e.innerText()),
  ])
}
expect(!why, `the card to the group: ${why}`)
const page = await api(reader, 'GET', `/customer/groups/${joined.group_id}`, undefined, null)
const card = page.messages.find(m => m.kind === 'cards' && m.cards?.[0]?.k === 'news' && m.cards[0].id === storyId)
expect(card, 'the group has the story\'s card')
step(`the reader sends the story's card to the fan group "${groupName}"`)

// the card goes and their words do not: it is said, and only the words go again
const toGroup = `**/api/v1/customer/groups/${joined.group_id}/messages`
await reader.route(toGroup, async route => (route.request().postDataJSON()?.kind === 'text' ? route.abort('failed') : route.continue()))
const cardsNow = async () => (await api(reader, 'GET', `/customer/groups/${joined.group_id}`, undefined, null)).messages.filter(m => m.kind === 'cards').length
const cardsWere = await cardsNow()
await reader.click(tid('news-share'))
await reader.click(tid('share-group'))
await reader.click(`${tid('share-group-item')}:has-text("${groupName}")`)
await reader.fill(tid('share-group-words'), '周末一起去看')
await reader.click(tid('share-group-send'))
await reader.waitForSelector(tid('share-group-error'))
expect(await reader.inputValue(tid('share-group-words')) === '周末一起去看', 'the words are still in the box')
expect(await cardsNow() === cardsWere + 1, 'the card went')
await reader.unroute(toGroup)
await reader.click(tid('share-group-send'))
await reader.waitForSelector(tid('news-share-sheet'), { state: 'detached' })
const after = (await api(reader, 'GET', `/customer/groups/${joined.group_id}`, undefined, null)).messages
expect(after.filter(m => m.kind === 'cards').length === cardsWere + 1 && after.filter(m => m.body === '周末一起去看').length === 1, 'the words went alone, once')
step('the card goes and the words do not: the sheet says so and sends the words alone')

await owner.uncheck(tid('gd-news-on'))
await owner.click(tid('gd-save'))
await owner.waitForSelector(`${tid('gd-note')}:has-text("已保存")`)
await reader.click(tid('news-share'))
await reader.click(tid('share-group'))
await reader.click(`${tid('share-group-item')}:has-text("${groupName}")`)
await reader.click(tid('share-group-send'))
await reader.waitForSelector(`${tid('share-group-error')}:has-text("群主")`)
await reader.click(`${tid('news-share-sheet')} .sheet-foot button`)
await api(owner, 'POST', `/merchant/branches/${bid}/groups/${joined.group_id}/dissolve`, {}, null)
step('the owner keeps the news out of the group: the card is refused')

// ---- a newcomer by the link: signs up, reads to the end ----
const newcomer = await open({ width: 390, height: 844 }, { ...HERE, userAgent: UA + ` newcomer${stamp}` })
await newcomer.goto(`${BASE}/news/${storyId}?s=${code}`)
await newcomer.waitForSelector(tid('news-article'))
await newcomer.click(tid('news-like'))
await signUp(newcomer)
await newcomer.waitForSelector(tid('news-article'))
await newcomer.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
await sleep(1000)
step('a newcomer opens the link with its code, signs up and reads to the end')

// in Singapore (the network in front says where the address is); in WeChat's browser
const sg = await open({ width: 390, height: 844 }, { userAgent: UA + ` sg${stamp}`, extraHTTPHeaders: { 'CF-IPCountry': 'SG' } })
await sg.goto(`${BASE}/news/${storyId}`)
await sg.waitForSelector(tid('news-article'))
await sleep(500)
const wx = await open({ width: 390, height: 844 }, { userAgent: UA + ' MicroMessenger/8.0.47' })
await wx.goto(`${BASE}/news/${storyId}`)
await wx.waitForSelector(tid('news-wechat-hint'))
await wx.click(tid('news-share'))
expect(await wx.locator(tid('share-system')).count() === 0, 'WeChat\'s browser has no share sheet of the phone\'s')
await wx.click(tid('share-wechat'))
await wx.waitForSelector(`${tid('news-share-image')}[src^="data:image/png"]`)
expect(await wx.locator(tid('share-image-save')).count() === 0, 'in WeChat the picture is saved by holding it')
await shot(wx, 'nw3-07-wechat')
step('a reader in Singapore; WeChat\'s browser has its line and the share picture')

// ---- the data page ----
await admin.goto(BASE + '/admin/news/stats')
await admin.waitForSelector(tid('news-stats-kpis'))
expect(await admin.locator(tid('nav-news-stats')).count() === 1, 'the menu has 数据')
const row = admin.locator(`${tid('stat-article')}[data-id="${storyId}"]`)
await row.waitFor()
const num = async (id) => Number((await row.locator(tid(id)).innerText()).replace(/[^\d]/g, ''))
expect(await num('stat-article-from-share') >= 1, 'the reads the code brought')
expect(await num('stat-article-signups') === 1, 'the sign-up it brought')
expect(await num('stat-article-done') > 0, 'read to the end')
const ways = await row.locator(tid('stat-article-ways')).innerText()
for (const w of ['复制链接', '分享图', '微信分享图', 'WhatsApp', '粉丝群']) expect(ways.includes(w), `the ways: ${ways} (${w})`)
expect(/新加坡：本月 [1-9]/.test(await admin.locator(tid('news-stats-sg')).innerText()), 'Singapore\'s addresses')
// the push goes with the worker's next turn (each minute)
let pushed = null
for (let i = 0; i < 50 && !pushed; i++) {
  const s = await api(admin, 'GET', '/admin/news/stats?days=7')
  pushed = s.pushes.find(p => p.article_id === alertId && p.kind === 'alert' && p.sent >= 1)
  if (!pushed) await sleep(2000)
}
expect(pushed, 'the safety alert was pushed to the reader')
await admin.reload()
await admin.waitForSelector(`${tid('stat-push')}[data-kind=alert]`)
await shot(admin, 'nw3-08-data')
step(`the data page: the code brought reads and a sign-up, the ways it went, Singapore; the alert was pushed to ${pushed.sent}`)

if (errors.length) { console.error(errors.join('\n')); process.exitCode = 1 }
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
