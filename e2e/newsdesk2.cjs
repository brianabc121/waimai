// The news desk with more than one editor (docs/NEWS_DESK_DESIGN.md, third
// batch) in a real browser: a writer and a reviewer, both news editors.
// One writes at a time: the list says who is writing, the other's page
// reads, "接手编辑" takes it over, and the one taken over from is told, what
// they typed kept on their device. A note quotes a sentence and @s the
// writer, who sees "@1" on 稿件 and "@你" on the row; the quote goes back to
// its words. Sent for review, sent back with a reason (kept in the notes),
// sent again: the reviewer sees "第 2 次提交，和上次比改了 n 处" and what
// changed, and approves. Out, the writer's change is a 修改稿 the readers do
// not see; a preview link shows it to anyone for 24 hours, kept out of
// search engines; "更新…" with a fact changed and its correction goes to
// review again, out only once approved. An older version is compared and
// brought back as the 修改稿, then thrown away. On a phone a brief is six
// fields and one button at the bottom; the list is cards.
// Usage: BASE_URL=http://localhost:8080 node e2e/newsdesk2.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['clipboard-read', 'clipboard-write'] })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => {
    // a save refused because another took the story over is answered 409, on purpose
    if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`)
  })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const stamp = Date.now() % 100000
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': 'admin' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function adminLogin(p, user, password = 'demo1234') {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const saved = (p) => p.waitForSelector(`${tid('nf-saved')}[data-st=saved]`, { timeout: 15000 }).catch(async e => {
  throw new Error(`not saved: "${await p.locator(tid('nf-saved')).innerText()}" (${await p.locator(tid('nf-saved')).getAttribute('data-st')})`)
})
const status = async (p, st) => p.waitForSelector(`${tid('news-edit-status')}:has-text("${st}")`)
// the story as readers get it
const live = async (p, id) => {
  const r = await p.request.get(`${BASE}/api/v1/news/${id}?lang=zh`)
  return r.ok() ? r.json() : null
}
const text = (n) => (n?.body ?? []).map(b => b.x ?? '').join('')

// ---- a writer and a reviewer ----
const admin = await open({ width: 1440, height: 900 })
await adminLogin(admin, 'admin')
const wName = `写稿${stamp}`, rName = `复核${stamp}`
const w = await api(admin, 'POST', '/admin/news/editors', { username: `wr${stamp}`, name: wName, slug: `wr-${stamp}`, bio: '', avatar: '', can_review: false })
const r = await api(admin, 'POST', '/admin/news/editors', { username: `rv${stamp}`, name: rName, slug: `rv-${stamp}`, bio: '', avatar: '', can_review: true })
const W = await open({ width: 1440, height: 900 })
await adminLogin(W, w.editor.username, w.password)
const R = await open({ width: 1440, height: 900 })
await adminLogin(R, r.editor.username, r.password)

// a brief in 中国, a section that is reviewed
const info = await api(W, 'GET', '/admin/news/me')
const china = info.sections.find(s => s.review && s.scope === 'global')
expect(china, 'a section that is reviewed')
const first = `中国驻菲律宾大使馆提醒，春节前后护照换发要提前预约，1 月 5 日起每周六加开窗口，现场不接受没有预约的申请。编号 ${stamp}。`
const art = await api(W, 'POST', '/admin/news/articles', {
  kind: 'brief', lang: 'zh', title: `大使馆春节前加开护照窗口 ${stamp}`, dek: '', body: [{ t: 'p', x: first }], impact: [], cover: null,
  section_id: china.id, scope: 'global', country: '', plaza_id: 0, weight: 'normal', pinned_until: null, sensitive: [], comment_mode: '',
  comment_days: 7, push: false, used_ai: false, sources: [{ name: '中国驻菲律宾大使馆', url: 'https://ph.china-embassy.gov.cn/', title: '领事提醒', use: 'ref' }],
  checks: { sources: true, no_names: true }, refs: '', publish_at: null, correction: '', note: '', topic_id: 0, license_id: 0, link_url: '',
  facts: [], expires_at: null, style_skip: [], rev: 0,
})
const id = art.id
const page = `${BASE}/admin/news/${id}`

// ---- one writes at a time ----
await W.goto(page)
await status(W, '草稿')
await W.waitForFunction(async (id) => (await (await fetch(`/api/v1/admin/news/articles/${id}`, { headers: { 'X-Requested-With': 'e2e', 'X-Session': 'admin' } })).json()).editing?.mine === true, id)
await R.goto(BASE + '/admin/news')
await R.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-editing')}:has-text("${wName}")`)
await R.goto(page)
await R.waitForSelector(`${tid('nf-locked')}:has-text("${wName} 正在编辑")`)
expect(await R.locator(`${tid('nf-body')}.ro`).count() === 1, 'the other\'s page only reads')
await shot(R, 'nd2-01-locked')
await R.click(tid('nf-takeover'))
await R.waitForSelector(tid('nf-locked'), { state: 'detached' })
// the writer types on: refused, told, what was typed kept on this device
await W.click(tid('nf-title'))
await W.keyboard.press('End')
await W.keyboard.type('（新）')
await W.waitForSelector(`${tid('nf-locked')}:has-text("${rName} 接手编辑了")`, { timeout: 15000 })
await shot(W, 'nd2-02-taken')
step(`one at a time: the list says ${wName} is writing #${id}, ${rName}'s page reads, takes it over, and ${wName} is told`)

// ---- a note quoting a sentence, @ the writer ----
await R.click('[data-side=notes]')
await R.waitForSelector(`${tid('nf-note')}[data-kind=takeover]`)
const quote = '现场不接受没有预约的申请'
await R.evaluate((q) => {
  const el = document.querySelector('[data-testid=nf-p]')
  const node = el.firstChild, at = node.textContent.indexOf(q)
  const range = document.createRange()
  range.setStart(node, at); range.setEnd(node, at + q.length)
  const sel = document.getSelection(); sel.removeAllRanges(); sel.addRange(range)
}, quote)
await R.click(tid('nf-note-use-quote'))
await R.fill(tid('nf-note-body'), '这句要写清楚：没预约的可以网上补约吗？')
await R.selectOption(tid('nf-note-at'), { label: wName })
await R.click(tid('nf-note-send'))
await R.waitForSelector(`${tid('nf-note')}[data-kind=note]:has-text("@${wName}")`)
// the reviewer leaves: the story is free
await R.goto(BASE + '/admin/news')
await W.goto(BASE + '/admin/news')
await W.waitForSelector(`${tid('news-at-badge')}:has-text("@1")`)
await W.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-at')}`)
await shot(W, 'nd2-03-at')
await W.goto(page)
await status(W, '草稿')
// what was typed before the takeover is offered back
await W.waitForSelector(tid('nf-kept'))
await W.click(tid('nf-kept-use'))
await saved(W)
await W.click('[data-side=notes]')
await W.waitForSelector(`${tid('nf-note')}[data-kind=note]`)
await W.waitForSelector(tid('news-at-badge'), { state: 'detached' })
await W.click(tid('nf-note-quote'))
expect(await W.evaluate(() => document.getSelection().toString()) === quote, 'the quote goes back to its words')
await shot(W, 'nd2-04-note')
step('a note quotes a sentence and @s the writer: "@1" on 稿件 and "@你" on the row until it is read; the quote goes back to its words')

// ---- sent, sent back with a reason, sent again ----
await W.fill(tid('nf-p'), first.replace('现场不接受没有预约的申请', '没有预约的可以在网上补约'))
await saved(W)
await W.click(tid('nf-publish'))
await W.waitForSelector(`${tid('nf-go')}:has-text("提交复核")`)
await W.click(tid('nf-go'))
await status(W, '待复核')
await W.goto(BASE + '/admin/news')
await R.goto(page)
await R.waitForSelector(tid('nf-review'))
expect(await R.locator(tid('nf-review-since')).count() === 0, 'nothing to compare the first time')
await R.fill(tid('nf-review-reason'), '日期要写星期几，读者好记')
await R.click(tid('nf-review-return'))
await status(R, '草稿')
await R.click('[data-side=notes]')
await R.waitForSelector(`${tid('nf-note')}[data-kind=return]:has-text("日期要写星期几")`)
await R.goto(BASE + '/admin/news')
await W.goto(page)
await W.waitForSelector('.banner:has-text("日期要写星期几")')
await W.fill(tid('nf-p'), first.replace('现场不接受没有预约的申请', '没有预约的可以在网上补约').replace('1 月 5 日起', '1 月 5 日（周六）起'))
await saved(W)
await W.click(tid('nf-publish'))
await W.click(tid('nf-go'))
await status(W, '待复核')
await W.goto(BASE + '/admin/news?view=mine')
await R.goto(BASE + '/admin/news?view=review_me')
await R.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-submits')}:has-text("第 2 次提交")`)
await R.goto(page)
await R.waitForSelector(`${tid('nf-review-since')}:has-text("第 2 次提交，和上次比改了")`)
await R.click(tid('nf-review-diff'))
await R.waitForSelector(`${tid('nf-diff')} ins:has-text("周六")`)
await shot(R, 'nd2-05-since')
await R.keyboard.press('Escape')
await R.waitForSelector(tid('nf-diff'), { state: 'detached' })
await R.click(tid('nf-review-approve'))
await R.click(tid('nf-go'))
await status(R, '已发布')
await R.goto(BASE + '/admin/news')
step('sent for review, sent back with a reason kept in the notes, sent again: "第 2 次提交，和上次比改了 n 处", the change shown, approved')

// ---- out: the change is a 修改稿 the readers do not see ----
await W.goto(page)
await status(W, '已发布')
const out = text(await live(W, id))
expect(out.includes('1 月 5 日（周六）起'), `what is out: ${out}`)
await W.fill(tid('nf-p'), first.replace('现场不接受没有预约的申请', '没有预约的可以在网上补约').replace('1 月 5 日起', '1 月 6 日（周六）起'))
await saved(W)
await W.waitForSelector(`${tid('nf-pending')}:has-text("修改稿")`)
expect(text(await live(W, id)) === out, 'readers still read what is out')
// a preview link: anyone, for 24 hours, not for search engines
await W.click(tid('nf-preview'))
await W.click(tid('nf-preview-link'))
const link = await W.locator(tid('nf-preview-url')).inputValue()
expect(/\/news\/preview\/[A-Za-z0-9_-]{8,}$/.test(link), `the link: ${link}`)
await W.keyboard.press('Escape')
const guest = await open({ width: 390, height: 844 })
await guest.goto(link)
await guest.waitForSelector(tid('news-preview'))
expect((await guest.innerText(tid('news-body'))).includes('1 月 6 日（周六）起'), 'the preview shows the 修改稿')
expect(await guest.locator(tid('news-write')).count() === 0 && await guest.locator(tid('news-like')).count() === 0, 'nothing to comment or like on a preview')
await shot(guest, 'nd2-06-preview')
const head = await guest.request.get(link)
expect((head.headers()['x-robots-tag'] ?? '').includes('noindex'), 'the preview page is not for search engines')
expect((await (await guest.request.get(BASE + '/robots.txt')).text()).includes('Disallow: /news/preview/'), 'robots.txt keeps them out')
await guest.context().close()
// 更新… with a fact changed: a correction, and review again
await W.click(tid('nf-update'))
await W.click('[data-fact=yes]')
await W.fill(tid('nf-correction'), '加开窗口的日期由 1 月 5 日更正为 1 月 6 日')
await W.waitForSelector(tid('nf-update-review'))
await W.click(tid('nf-go'))
await W.waitForSelector(`${tid('nf-pending')}:has-text("修改稿在等复核")`)
expect(text(await live(W, id)) === out, 'in review, readers still read what is out')
await W.goto(BASE + '/admin/news')
await R.goto(BASE + '/admin/news?view=review_me')
await R.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-pending')}:has-text("修改稿等复核")`)
await R.goto(page)
await R.waitForSelector(`${tid('nf-review')}:has-text("更正说明：加开窗口的日期")`)
await R.waitForSelector(`${tid('nf-review-since')}:has-text("和线上比改了")`)
await shot(R, 'nd2-07-review-change')
await R.click(tid('nf-review-approve'))
await R.click(tid('nf-go'))
await R.waitForSelector(tid('nf-pending'), { state: 'detached' })
const now = await live(R, id)
expect(text(now).includes('1 月 6 日（周六）起') && now.corrections.some(c => c.note.includes('更正为 1 月 6 日')), 'out with its correction')
await R.goto(BASE + '/admin/news')
step('out, the writer\'s change is a 修改稿 readers do not see; a preview link shows it, not for search engines; 更新 with a fact changed goes to review and out with its correction')

// ---- versions: compared, brought back as the 修改稿, thrown away ----
await W.goto(page)
await status(W, '已发布')
await W.click('[data-side=versions]')
const older = W.locator(`${tid('nf-ver')}`).last()
await older.locator(tid('nf-ver-diff')).click()
await W.waitForSelector(`${tid('nf-diff')} ins:has-text("6")`)
await shot(W, 'nd2-08-version')
await W.locator(`${tid('nf-diff')} button`).first().click()
await older.locator(tid('nf-ver-restore')).click()
await W.waitForSelector(`${tid('nf-pending')}:has-text("修改稿"), ${tid('news-edit-error')}`)
expect(!(await W.locator(tid('news-edit-error')).count()), `brought back: ${await W.locator(tid('news-edit-error')).innerText().catch(() => '')}`)
expect(!(await W.innerText(tid('nf-p'))).includes('1 月 6 日'), 'the older words are the 修改稿')
expect(text(await live(W, id)).includes('1 月 6 日（周六）起'), 'and readers still read what is out')
await W.click(tid('nf-discard'))
await W.waitForSelector(tid('nf-pending'), { state: 'detached' })
expect((await W.innerText(tid('nf-p'))).includes('1 月 6 日（周六）起'), 'thrown away: the page is what is out')
await W.goto(BASE + '/admin/news')
step('an older version compared with what is out, brought back as the 修改稿, thrown away')

// ---- a phone: a brief in six fields, one button at the bottom; the list as cards ----
const phone = await open({ width: 390, height: 844 })
await adminLogin(phone, w.editor.username, w.password)
await phone.goto(BASE + '/admin/news')
await phone.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"]`)
expect(await phone.locator(`${tid('news-desk-row')}[data-id="${id}"] th, thead:visible`).count() === 0, 'the list is cards')
await phone.click(tid('news-new-brief'))
await phone.waitForSelector(tid('nf-brief6'))
expect(await phone.locator(`${tid('nf-brief6')} select`).count() === 2 && await phone.locator(tid('nf-brief-expires')).isVisible(), 'the section, the country and 有效到 above the title')
await phone.waitForSelector(`${tid('nf-phonebar')} ${tid('nf-phone-go')}`)
await shot(phone, 'nd2-09-phone-brief')
step('a phone: the list as cards; 写快讯 is the six fields with one button at the bottom')

expect(!errors.length, 'no page errors: ' + errors.join(' | '))
console.log('newsdesk2 e2e ok')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
