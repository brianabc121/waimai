// Store posts in a real browser (docs/FEED_PLAZA_DESIGN.md, first batch):
// the owner writes a post with a template, a picture and a product card; the
// store page grows a "动态" tab with a dot; a customer with an order likes and
// comments (the first time through the community gate); an unkind word brings
// the reminder and holds the comment; the platform lets it out from the queue;
// the owner answers and folds; a report takes the post to the platform, which
// takes it down; the owner appeals and the platform undoes it.
// Usage: BASE_URL=http://localhost:8080 node e2e/posts.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
const stamp = Date.now() % 100000
// words for the word list: letters only, as digits could read as a phone number
const letters = String(stamp).replace(/\d/g, d => 'abcdefghij'[d])
// a picture of 320×240, drawn in the page so no file is needed
async function picture(page) {
  const b64 = await page.evaluate(() => {
    const c = document.createElement('canvas'); c.width = 320; c.height = 240
    const g = c.getContext('2d'); g.fillStyle = '#c0392b'; g.fillRect(0, 0, 320, 240); g.fillStyle = '#f5d76e'; g.fillRect(80, 60, 160, 120)
    return c.toDataURL('image/png').split(',')[1]
  })
  return { name: 'new.png', mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}

const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}

// The model review stays off here (a relay left by another run would
// otherwise read every word); what is set is put back at the end.
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', { ...rulesBefore, ai_on: false })

// ---- the owner writes a post ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati')
const bid = store.branch.id
await owner.goto(BASE + '/merchant/posts')
await owner.waitForSelector(tid('nav-posts'))
await owner.click(tid('post-new'))
await owner.waitForSelector(tid('post-compose'))
expect((await owner.inputValue(tid('pc-text'))).includes('新品上架'), 'the "new item" template fills in a text')
await owner.click('[data-template=special]')
await owner.waitForSelector(tid('card-picker'))
await owner.locator(`${tid('card-pick')}[data-kind=item]:not(.dis)`).first().click()
await owner.click(tid('card-send'))
await owner.waitForSelector(tid('pc-card'))
const filled = await owner.inputValue(tid('pc-text'))
expect(filled.startsWith('今日特价：') && !filled.includes('（商品名）'), `the template takes the product's name: ${filled}`)
const text = `${filled} e2e${stamp}`
await owner.fill(tid('pc-text'), text)
await owner.setInputFiles(tid('pc-pic-input'), await picture(owner))
await owner.waitForSelector(tid('pc-media'))
await owner.waitForSelector('.pc-preview .fp img')
await shot(owner, 'ps-01-compose')
await owner.click(tid('pc-publish'))
await owner.waitForSelector(tid('posts-note'))
const row = owner.locator(tid('store-post'), { hasText: `e2e${stamp}` })
await row.waitFor()
expect((await row.getAttribute('data-status')) === 'published', 'the post is out')
const postId = Number(await row.getAttribute('data-id'))
await shot(owner, 'ps-02-list')
step(`the owner posts #${postId} with the "today's special" template, a picture and a product card`)

// ---- a customer with an order sees it on the store page ----
const deskOrder = async (no) => {
  for (const scope of ['active', 'history']) {
    const l = await api(owner, 'GET', `/merchant/branches/${bid}/orders?scope=${scope}`)
    const o = l.orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
    if (o) return o
  }
  throw new Error(`order ${no} is not on the desk`)
}
async function finish(no) {
  let o = await deskOrder(no)
  o = await api(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await api(owner, 'POST', `/kitchen/items/${it.id}/ready`, {})
  o = await api(owner, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  await api(owner, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
}
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.waitForSelector(tid('tab-feed'))
expect(await cust.locator(tid('feed-dot')).isVisible(), 'a dot on "动态" for a post not seen here')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '林小姐')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
await finish((await cust.locator(tid('order-no')).innerText()).trim())

await cust.goto(BASE + '/s/makati')
await cust.waitForSelector(tid('tab-feed'))
await cust.click(tid('tab-feed'))
const mine = cust.locator(`${tid('post')}[data-id="${postId}"]`)
await mine.waitFor()
expect(!(await cust.locator(tid('feed-dot')).count()), 'the dot goes once the tab is open')
expect((await mine.locator(tid('post-text')).innerText()).includes(`e2e${stamp}`), 'the text')
expect(await mine.locator(`${tid('post-pics')} img`).count() === 1, 'the picture')
// what a card looks like comes once a post has one, just after the words
await mine.locator(tid('card-item')).waitFor()
expect(await mine.locator(tid('card-item')).count() === 1, 'the product card')
await mine.locator(tid('post-like')).click()
await mine.locator(`${tid('post-like')}[aria-pressed=true]`).waitFor()
step('the store page has a "动态" tab with a dot; the post shows its picture and card; a like')

// the first comment goes through the gate
await mine.locator(tid('post-comment')).click()
await cust.fill(tid('comment-box'), `看着就香 ${stamp}`)
await cust.click(tid('comment-send'))
await cust.waitForSelector(tid('community-gate'))
await shot(cust, 'ps-03-gate')
await cust.check(tid('gate-age'))
await cust.check(tid('gate-rules'))
await cust.fill(tid('gate-name'), `小林${stamp}`)
await cust.click(tid('gate-ok'))
await mine.locator(tid('post-cm'), { hasText: `看着就香 ${stamp}` }).waitFor()
const firstAt = Date.now()
await shot(cust, 'ps-04-feed')
step('the first comment: old enough, the rules, a nickname; then it is under the post')

// ---- an unkind word: the reminder, then the platform lets it out ----
const rude = `坏话${letters}`
await admin.goto(BASE + '/admin/community/words')
await admin.fill(tid('cyw-words'), rude)
await admin.check('[data-kind=rude]')
await admin.click(tid('cyw-add'))
await admin.waitForSelector(`${tid('cyw-word')}[data-word="${rude}"]`)
step('the platform adds an unkind word')

// two comments are at least 10 seconds apart (§12.2)
await cust.waitForTimeout(Math.max(0, 10500 - (Date.now() - firstAt)))
await mine.locator(tid('post-comment')).click()
await cust.fill(tid('comment-box'), `真是${rude}`)
await cust.click(tid('comment-send'))
await cust.waitForSelector(tid('kindness'))
await shot(cust, 'ps-05-kindness')
await cust.click(tid('kind-send'))
const held = mine.locator(tid('post-cm'), { hasText: `真是${rude}` })
await held.waitFor()
expect((await held.innerText()).includes('审核中'), 'held: only the writer sees it, marked as being checked')
step('the reminder before an unkind comment; sent anyway, it waits for the platform')

await admin.goto(BASE + '/admin/community')
const kase = admin.locator(tid('cyq-case'), { hasText: `真是${rude}` })
await kase.waitFor()
await kase.click()
await admin.waitForSelector(`${tid('cyq-body')}:has-text("真是${rude}")`)
await shot(admin, 'ps-06-queue')
await admin.check('[data-decision=keep]')
await admin.click(tid('cyq-go'))
await kase.waitFor({ state: 'detached' })
await cust.reload()
await cust.click(tid('tab-feed'))
await mine.waitFor()
expect(!(await mine.locator(tid('post-cm'), { hasText: `真是${rude}` }).innerText()).includes('审核中'), 'let out')
step('the platform finds it in the queue and lets it out')

// ---- the owner answers and folds ----
await owner.reload()
await owner.waitForSelector(tid('posts-week'))
await row.locator(tid('post-comments')).click()
await owner.waitForSelector(tid('post-drawer'))
const first = owner.locator(tid('drawer-comment'), { hasText: `看着就香 ${stamp}` })
await first.locator(tid('dc-reply')).click()
await owner.fill(tid('dc-reply-box'), '谢谢支持，下次多放点')
await owner.click(tid('dc-reply-send'))
await first.locator('.ans', { hasText: '谢谢支持' }).waitFor()
await owner.locator(tid('drawer-comment'), { hasText: `真是${rude}` }).first().locator(tid('dc-fold')).click()
await owner.locator(`${tid('drawer-comment')}.folded`).first().waitFor()
await shot(owner, 'ps-07-drawer')
await owner.click(`${tid('post-drawer')} .sheet-head .btn`)
step('the owner answers in the brand\'s name and folds a comment (it cannot delete one)')

await cust.reload()
await cust.click(tid('tab-feed'))
await mine.waitFor()
expect((await mine.locator(tid('post-box')).innerText()).includes('谢谢支持'), 'the answer under the post')
expect(await mine.locator(tid('post-folded')).count() === 1, '"1 comment folded by the store"')
await mine.locator(tid('post-folded')).click()
await cust.waitForURL(`**/p/${postId}?from=store`)
await cust.waitForSelector(tid('post-comments'))
await cust.click(`${tid('post-comments')} ${tid('post-folded')}`)
await cust.locator(`${tid('post-comments')} .fmark`).first().waitFor()
await shot(cust, 'ps-08-detail')
step('the customer sees the answer, the folded comment behind "查看", and the post\'s own page')

// ---- a report; the platform takes it down; the owner appeals; undone ----
await cust.click(tid('post-more'))
await cust.click(tid('post-report'))
await cust.check('[data-reason=scam]')
await cust.click(tid('report-send'))
await cust.waitForSelector(tid('feed-note'))
const kase2 = admin.locator(tid('cyq-case'), { hasText: `e2e${stamp}` })
await admin.reload()
await kase2.waitFor()
await kase2.click()
await admin.waitForSelector(tid('cyq-reports'))
await admin.selectOption(tid('cyq-rule'), '3')
await admin.check('[data-decision=remove]')
await admin.click(tid('cyq-go'))
await kase2.waitFor({ state: 'detached' })
const gone = await cust.request.fetch(`${BASE}/api/v1/posts/${postId}`)
expect(gone.status() === 404, 'taken down: customers no longer see it')
step('a report takes the post to the platform, which takes it down for rule 3')

await owner.reload()
await row.waitFor()
expect((await row.getAttribute('data-status')) === 'removed', 'the owner sees it taken down')
expect((await row.locator(tid('post-removed')).innerText()).includes('第 3 条'), 'with the rule')
await row.locator(tid('post-appeal')).click()
await owner.fill(tid('post-appeal-text'), '这是我们自己的门店电话，不是导流')
await owner.click(tid('post-appeal-send'))
await row.locator(tid('post-removed')).locator('.ox-tag', { hasText: '申诉审核中' }).waitFor()
await shot(owner, 'ps-09-appeal')
await admin.goto(BASE + '/admin/community/appeals')
const ap = admin.locator(tid('cya-appeal'), { hasText: '不是导流' })
await ap.waitFor()
await ap.locator(tid('cya-note')).fill('确认是门店电话，已恢复')
await ap.locator(tid('cya-overturn')).click()
await ap.waitFor({ state: 'detached' })
const back = await cust.request.fetch(`${BASE}/api/v1/posts/${postId}`)
expect(back.ok(), 'undone: the post is back')
step('the owner appeals; the platform undoes it and the post is back')

// clean up: the word goes, the post goes
await admin.goto(BASE + '/admin/community/words')
await admin.locator(`${tid('cyw-word')}[data-word="${rude}"] .x`).click()
await admin.locator(`${tid('cyw-word')}[data-word="${rude}"]`).waitFor({ state: 'detached' })
await api(owner, 'DELETE', `/merchant/branches/${bid}/posts/${postId}`)
if (rulesBefore.ai_on) await api(admin, 'PUT', '/admin/community/settings', rulesBefore)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('posts: all good')
})().catch(e => { console.error(e); process.exit(1) })
