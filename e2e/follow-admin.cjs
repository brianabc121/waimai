// 平台后台“社区 → 关注” in a real browser (docs/FOLLOW_DESIGN.md §15, GS80–GS85):
// 设置 refuses a number out of its range, saves, and keeps a line of what
// changed. Five customers with nothing but an account follow Star and the
// store 薯薯小食: "现在查一遍" lists both under 可疑的涨粉 with why, the
// followers it is about, and a number on the menu. 认定刷粉: Star's
// followers are 0, 社区记录 says so, she appeals and the platform's 申诉 page
// gives them back; the store's 粉丝 tab says how many are not counted, the
// owner appeals there, and the platform takes it back by itself. Pest follows
// Victim again and again; Victim reports the page for "反复关注骚扰我"; the
// platform stops Pest for 7 days, who then cannot follow and is told until
// when; 用户处罚 shows it and lets them follow again. 不进“推荐关注” is set
// and lifted. 数据 has the tiles, the two lines with a tooltip, and the days
// as a table.
// Usage: BASE_URL=http://localhost:8080 node e2e/follow-admin.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing five people would use one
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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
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
async function signIn(p, next) {
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next)
}
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await signIn(p, '/me')
  const me = await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return { p, handle: me.handle, name: nickname }
}
const fansOf = async c => (await api(c.p, 'GET', '/customer/follows?tab=fans')).fans

const phoneSize = { width: 390, height: 844 }
const STORE = 'fries', OWNER = 'owner8'
const A = '/admin/community/follows'
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const first = await api(admin, 'GET', `${A}/rules`)
const original = first.rules
// whatever an earlier run left: the defaults, and nobody's followers of this store held back
await api(admin, 'PUT', `${A}/rules`, { ...first.defaults, paused: false })
const tidy = async () => {
  for (const s of (await api(admin, 'GET', `${A}/suspects?status=done`)).rows ?? []) {
    if (s.status === 'fake' && s.face.slug === STORE) await api(admin, 'POST', `${A}/suspects/${s.id}/undo`, {})
  }
  for (const u of (await api(admin, 'GET', `${A}/unsuggested`)).rows ?? []) {
    if (u.face.slug === STORE && !u.until) await api(admin, 'PUT', `${A}/unsuggested`, { kind: 'store', key: STORE, off: false })
  }
}
await tidy()

try {
  // ---- 设置 ----
  await admin.goto(BASE + '/admin/community/follows')
  await admin.waitForSelector(tid('community-follows'))
  await admin.locator(tid('nav-community-follows')).waitFor()
  await admin.click(tid('cyf-tab-rules'))
  await admin.waitForSelector(tid('cyf-limits'))
  expect(await admin.inputValue(tid('cyf-r-max')) === '2000' && await admin.inputValue(tid('cyf-r-mix')) === '2', 'the defaults are on the page')
  expect(await admin.locator(tid('cyf-save')).isDisabled(), 'nothing to save yet')
  await admin.fill(tid('cyf-r-suspect_day'), '5')
  await admin.fill(tid('cyf-r-suspect_share'), '60')
  await admin.fill(tid('cyf-r-mix'), '4')
  await admin.locator(tid('cyf-dirty')).waitFor()
  await admin.click(tid('cyf-save'))
  const refused = await admin.locator(tid('cyf-error')).innerText()
  expect(refused.includes('0 到 3'), `a number out of its range is refused by its name: ${refused}`)
  await admin.fill(tid('cyf-r-mix'), '2')
  await admin.click(tid('cyf-save'))
  await admin.locator(tid('cyf-saved')).waitFor()
  const logged = await admin.locator(tid('cyf-log')).first().innerText()
  expect(logged.includes('一天新增多少粉丝才看') && logged.includes('30 → 5') && logged.includes('60'), `the change is kept: ${logged}`)
  await shot(admin, 'fa-01-rules')
  step('设置: 4 条 is refused by the field\'s name; 5 个 and 60% are saved, and the record says what changed')

  // ---- five with nothing but an account follow Star and the store ----
  const owner = await open({ width: 1440, height: 900 })
  await login(owner, OWNER)
  const bid = (await api(owner, 'GET', `/stores/${STORE}`)).branch.id
  const storeBefore = (await api(owner, 'GET', `/merchant/branches/${bid}/fans`)).followers
  const star = await customer(phoneSize, `涨粉星${stamp}`)
  const hollow = []
  for (let i = 0; i < 5; i++) {
    const c = await customer(phoneSize, `空号${i}x${stamp}`)
    await api(c.p, 'PUT', `/customer/follows/people/${star.handle}`, {})
    await api(c.p, 'PUT', `/customer/favorites/${STORE}?source=store`, {})
    hollow.push(c)
  }
  expect(await fansOf(star) === 5, 'Star has five followers')
  await admin.click(tid('cyf-tab-suspect'))
  await admin.waitForSelector(tid('cyf-suspects'))
  await admin.click(tid('cyf-scan'))
  const starRow = admin.locator(`${tid('cyf-sus')}[data-who="${star.handle}"]`)
  const storeRow = admin.locator(`${tid('cyf-sus')}[data-who="${STORE}"]`)
  await starRow.waitFor()
  await storeRow.waitFor()
  expect((await starRow.locator(tid('cyf-sus-fresh')).innerText()).includes('+5'), 'five in a day')
  const why = await starRow.locator(tid('cyf-sus-why')).innerText()
  expect(why.includes('100%') && why.includes('5 / 5'), `why it looks made up: ${why}`)
  expect(await storeRow.getAttribute('data-kind') === 'store' && (await storeRow.innerText()).includes('商家'), 'the store is marked a store')
  await admin.locator(tid('follow-waiting-badge')).waitFor()
  expect(Number(await admin.locator(tid('cyf-waiting')).innerText()) >= 2, 'the tab counts what waits')
  await starRow.locator(tid('cyf-sus-sample')).click()
  await admin.locator(tid('cyf-sample')).waitFor()
  expect(await admin.locator(`${tid('cyf-fan')}[data-hollow=true]`).count() === 5, 'the five it is about, none of whom ordered or wrote')
  await shot(admin, 'fa-02-suspects')
  step('可疑: Star and the store are listed after "现在查一遍", with why, the five followers, and a number on the menu')

  // ---- 认定刷粉 ----
  await starRow.locator(tid('cyf-sus-note')).fill(`同一批设备 e2e${stamp}`)
  await starRow.locator(tid('cyf-sus-fake')).click()
  await starRow.waitFor({ state: 'detached' })
  await storeRow.locator(tid('cyf-sus-fake')).click()
  await storeRow.waitFor({ state: 'detached' })
  expect(await fansOf(star) === 0, 'Star\'s five are no longer counted')
  // they still follow her: nobody was unfollowed
  expect((await api(hollow[0].p, 'GET', '/customer/follows?tab=people')).people === 1, 'a follower still follows her')
  await star.p.goto(BASE + '/me/community')
  const act = star.p.locator(tid('community-action')).first()
  await act.waitFor()
  const said = await act.innerText()
  expect(said.includes('部分粉丝不计入粉丝数') && said.includes('5 位粉丝') && said.includes('不是真实关注') && said.includes('30 天'), `社区记录 says so: ${said}`)
  await act.locator(tid('appeal-open')).click()
  await act.locator(tid('appeal-text')).fill(`都是我的同学 e2e${stamp}`)
  await act.locator(tid('appeal-send')).click()
  await star.p.locator(`${tid('community-action')} [data-appeal=open]`).first().waitFor()
  await shot(star.p, 'fa-03-record')
  step('认定刷粉: Star has 0 followers, nobody was unfollowed, 社区记录 says why and she appeals')

  // the store's page
  await owner.goto(BASE + '/merchant/posts?tab=fans')
  await owner.waitForSelector(tid('sf-fake'))
  const banner = await owner.locator(tid('sf-fake')).innerText()
  expect(banner.includes('5 位粉丝不是真实关注') && banner.includes('没有下过单也没有发过言') && banner.includes('30 天'), `the store reads why: ${banner}`)
  expect(Number((await owner.locator(tid('sf-followers')).innerText()).replace(/\D/g, '')) === storeBefore, `the five are not in the store's number: ${storeBefore}`)
  await owner.click(tid('sf-fake-appeal'))
  await owner.fill(tid('sf-fake-text'), `开业活动来的客人 e2e${stamp}`)
  await owner.click(tid('sf-fake-send'))
  await owner.locator(tid('sf-fake-open')).waitFor()
  await shot(owner, 'fa-04-store')
  step('the store\'s 粉丝 tab says five are not counted and why; the owner appeals there')

  // ---- taken back: by the appeal, and by the platform itself ----
  await admin.click(tid('cyf-view-done'))
  const starDone = admin.locator(`${tid('cyf-sus')}[data-who="${star.handle}"][data-status=fake]`)
  const storeDone = admin.locator(`${tid('cyf-sus')}[data-who="${STORE}"][data-status=fake]`)
  await starDone.waitFor()
  expect((await starDone.locator(tid('cyf-sus-state')).innerText()).includes('5 个粉丝不算'), 'decided, with how many')
  expect((await starDone.locator(tid('cyf-sus-appeal')).innerText()).includes('已申诉'), 'and that she appealed')
  await shot(admin, 'fa-05-done')
  await storeDone.locator(tid('cyf-sus-undo')).click()
  await admin.locator(`${tid('cyf-sus')}[data-who="${STORE}"][data-status=undone]`).first().waitFor()
  const back = await api(owner, 'GET', `/merchant/branches/${bid}/fans`)
  expect(back.followers === storeBefore + 5 && !back.fake, `the store's five count again: ${back.followers}`)
  await admin.goto(BASE + '/admin/community/appeals')
  const appeal = admin.locator(tid('cya-appeal'), { hasText: `都是我的同学 e2e${stamp}` })
  await appeal.waitFor()
  expect((await appeal.innerText()).includes('认定刷粉'), 'the appeal says what it is about')
  await appeal.locator(tid('cya-overturn')).click()
  await appeal.waitFor({ state: 'detached' })
  expect(await fansOf(star) === 5, 'the appeal won: five again')
  step('撤销认定 gives the store its five back; Star\'s appeal is upheld under 申诉 and hers are back')

  // ---- following to pester ----
  const pest = await customer(phoneSize, `烦人精${stamp}`), vic = await customer(phoneSize, `被烦的${stamp}`)
  for (let i = 0; i < 3; i++) {
    await api(pest.p, 'PUT', `/customer/follows/people/${vic.handle}`, {})
    if (i < 2) await api(pest.p, 'DELETE', `/customer/follows/people/${vic.handle}`, {})
  }
  await vic.p.goto(BASE + '/u/' + pest.handle)
  await vic.p.waitForSelector(tid('person-page'))
  // the page is there before what it shows: "⋯" comes with the person, so wait for the name
  await vic.p.locator(tid('person-name')).first().waitFor()
  const cities = vic.p.locator(tid('cities-close'))
  if (await cities.count()) await cities.click()
  if (await vic.p.locator(tid('person-more')).isVisible()) await vic.p.click(tid('person-more'))
  await vic.p.locator(`${tid('person-report')}:visible`).first().click()
  await vic.p.waitForSelector(tid('report-sheet'))
  expect(await vic.p.locator(`${tid('report-sheet')} input[type=radio]`).first().getAttribute('data-reason') === 'follow_spam', 'the reason of a person\'s page comes first')
  await vic.p.locator(`${tid('report-sheet')} label`, { hasText: '反复关注骚扰我' }).click()
  await vic.p.fill(tid('report-note'), `一直关注又取消 e2e${stamp}`)
  await shot(vic.p, 'fa-06-report')
  await vic.p.click(tid('report-send'))
  await vic.p.locator(tid('report-sheet')).waitFor({ state: 'detached' })
  const pestID = (await api(admin, 'GET', `${A}/reports`)).rows.find(r => r.face.handle === pest.handle).customer_id
  await admin.goto(BASE + '/admin/community/follows')
  const rep = admin.locator(`${tid('cyf-rep')}[data-who="${pest.handle}"]`)
  await rep.waitFor()
  const did = await rep.innerText()
  expect(did.includes('最多关注了 3 次') && did.includes('被 1 个人举报') && did.includes(`一直关注又取消 e2e${stamp}`), `what they did, and what was said: ${did}`)
  await shot(admin, 'fa-07-reports')
  await rep.locator(tid('cyf-rep-stop-7')).click()
  await rep.waitFor({ state: 'detached' })
  // Pest cannot follow anyone new, and is told until when
  await pest.p.goto(BASE + '/u/' + star.handle)
  await pest.p.waitForSelector(tid('person-page'))
  const c2 = pest.p.locator(tid('cities-close'))
  if (await c2.count()) await c2.click()
  await pest.p.locator(`${tid('follow-btn')}:visible`).first().click()
  const told = pest.p.locator(tid('feed-note'), { hasText: '暂时不能关注别人' })
  await told.waitFor()
  await shot(pest.p, 'fa-08-stopped')
  expect((await api(pest.p, 'GET', '/customer/follows?tab=people')).people === 1, 'whom they follow already stays')
  await pest.p.goto(BASE + '/me/community')
  const stop = await pest.p.locator(tid('community-action')).first().innerText()
  expect(stop.includes('不能关注别人') && stop.includes('第 2 条'), `Pest's record: ${stop}`)
  step('举报“反复关注骚扰我”: the platform sees what Pest did and stops them for 7 days; they cannot follow and are told')

  // ---- 用户处罚 ----
  await admin.goto(BASE + `/admin/community/people?id=${pestID}`)
  await admin.waitForSelector(tid('cyp-person'))
  expect((await admin.locator(tid('cyp-follow-state')).innerText()).includes('不能关注别人'), 'the person\'s page says so')
  await admin.click(tid('cyp-unsug'))
  await admin.locator(tid('cyp-unsug-state')).waitFor()
  await shot(admin, 'fa-09-person')
  await admin.click(tid('cyp-follow-go'))
  await admin.locator(tid('cyp-follow-state')).waitFor({ state: 'detached' })
  await api(pest.p, 'PUT', `/customer/follows/people/${star.handle}`, {})
  step('用户处罚: 不能关注别人 shows with its day, 恢复关注 lets Pest follow again, and they are kept out of 推荐关注')

  // ---- 不进“推荐关注” ----
  await admin.goto(BASE + '/admin/community/follows')
  const outPest = admin.locator(`${tid('cyf-uns')}[data-who="${pest.handle}"]`)
  await outPest.waitFor()
  await outPest.locator(tid('cyf-uns-back')).click()
  await outPest.waitFor({ state: 'detached' })
  await admin.selectOption(tid('cyf-uns-kind'), 'store')
  await admin.fill(tid('cyf-uns-key'), STORE)
  await admin.click(tid('cyf-uns-add'))
  const outStore = admin.locator(`${tid('cyf-uns')}[data-who="${STORE}"]`)
  await outStore.waitFor()
  expect((await outStore.innerText()).includes('一直'), 'kept out until someone lets it back')
  await outStore.locator(tid('cyf-uns-back')).click()
  await outStore.waitFor({ state: 'detached' })
  step('不进“推荐关注”: Pest is let back, the store is kept out by its address and let back')

  // ---- 数据 ----
  await admin.click(tid('cyf-tab-data'))
  await admin.waitForSelector(tid('cyf-tiles'))
  const total = Number((await admin.locator(`${tid('cyf-t-total')} b`).innerText()).replace(/\D/g, ''))
  expect(total >= 11, `the follows that stand: ${total}`)
  expect((await admin.locator(tid('cyf-sum')).innerText()).includes('关注关系'), 'the line under the title')
  const svg = admin.locator(`${tid('cyf-chart')} ${tid('trend-svg')}`)
  await svg.waitFor()
  const box = await svg.boundingBox()
  await admin.mouse.move(box.x + box.width - 60, box.y + box.height / 2)
  const tip = await admin.locator(tid('trend-tip')).innerText()
  expect(tip.includes('新关注') && tip.includes('取消关注'), `the day under the pointer: ${tip}`)
  await shot(admin, 'fa-10-data')
  await admin.click(tid('cyf-by-day'))
  expect(await admin.locator(`${tid('cyf-days')} tbody tr`).count() === 30, 'thirty days as a table')
  const today = (await admin.locator(`${tid('cyf-days')} tbody tr`).first().locator('td').allInnerTexts()).map(x => Number(x))
  expect(today[1] >= 14 && today[2] >= 2, `today's follows and unfollows: ${today}`)
  expect((await admin.locator(tid('cyf-lock')).innerText()).includes('不能改任何账号的数字'), 'the platform cannot write the numbers')
  step('数据: the tiles, the two lines with a tooltip, the days as a table, and the promise under them')
} finally {
  await tidy().catch(() => null)
  await api(admin, 'PUT', `${A}/rules`, original).catch(() => null)
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('all good')
})().catch(e => { console.error(e); process.exit(1) })
