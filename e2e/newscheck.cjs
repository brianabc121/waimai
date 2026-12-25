// The news writing page's checks in the text (docs/NEWS_DESK_DESIGN.md,
// second batch) in a real browser. The administrator keeps the style rules:
// a word goes on the list, the model's check is turned on. An editor writes a
// story: the words too like the notes are red, the style notes a blue wavy
// line; a click on marked words opens their card — the list's word is
// changed as it says, a space note is let be ("这处不改", kept with the
// story), "这条规则不对？" goes to the administrators, the copied sentence is
// put in quotes; the model finds a typo and it is fixed. A brief from
// "写快讯" holds until a time already past: out, its page says it may be out
// of date, the list says 已过期; "我的草稿" lists the story with what it
// lacks.
// Usage: BASE_URL=http://localhost:8080 node e2e/newscheck.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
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
const saved = (p) => p.waitForSelector(`${tid('nf-saved')}[data-st=saved]`, { timeout: 15000 })
// the words of the text's blocks, as the page has them
const bodyText = (p) => p.evaluate(() => [...document.querySelectorAll('[data-testid=nf-body] .ed')].map(e => e.textContent).join('\n'))
// the style notes in the check tab
const styleList = (p) => p.locator(tid('nf-style')).allInnerTexts()
const pad = n => String(n).padStart(2, '0')
const local = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`

const ed = await open({ width: 1440, height: 900 })
await adminLogin(ed, 'admin')
const community = await api(ed, 'GET', '/admin/community/settings')
await api(ed, 'PUT', '/admin/community/settings', { ...community, ai_model: 'stub', ai_write_model: 'stub' })

// ---- the style rules and the word list (§6.3) ----
for (const w of (await api(ed, 'GET', '/admin/news/style')).words) if (w.word === '补偿') await api(ed, 'DELETE', `/admin/news/style-words/${w.id}`)
await ed.goto(BASE + '/admin/news/style')
await ed.waitForSelector(tid('news-style'))
for (const r of ['space', 'date', 'bait', 'money', 'vague', 'twice', 'punct', 'long', 'ai']) await ed.locator(`[data-rule=${r}]`).waitFor()
if (!(await ed.locator(`${tid('news-style-rule-ai')}.on`).count())) await ed.click(tid('news-style-rule-ai'))
await ed.waitForSelector(`${tid('news-style-rule-ai')}.on`)
await ed.fill(tid('news-style-word'), '补偿')
await ed.fill(tid('news-style-suggest'), '赔偿')
await ed.fill(tid('news-style-note'), '停电统一写赔偿')
await ed.click(tid('news-style-add'))
await ed.waitForSelector(`${tid('news-style-row')}[data-word="补偿"]`)
await shot(ed, 'nc-01-style')
step('写法词表: the rules on, the model\'s check turned on, 补偿 → 赔偿 on the list')

// ---- a story with the checks in its text ----
await ed.goto(BASE + '/admin/news/new')
await ed.waitForSelector(tid('news-edit'))
await ed.click('[data-side=settings]')
await ed.selectOption(tid('nf-section'), { label: '本地' })
await ed.selectOption(tid('nf-country'), 'PH')
await ed.click('[data-side=ai]')
await ed.fill(tid('nf-refs'), 'Meralco 公告：马卡蒂市三个区十二月二十三日全天停电，进行线路维修工作。')
await ed.click(tid('nf-title'))
await ed.keyboard.type(`马卡蒂三个区停电 ${stamp}`)
await ed.keyboard.press('Enter')
await ed.keyboard.type('据悉，十二月二十三日马卡蒂有三个区全天停电。')
await ed.keyboard.press('Enter')
await ed.keyboard.type('Meralco说每户补偿五百比索，马卡蒂市三个区十二月二十三日全天停电，进行线路维修。')
await ed.keyboard.press('Enter')
await ed.keyboard.type('维修队以经到了现场，居民可以先准备好照明和饮用水。')
await ed.waitForURL(/\/admin\/news\/\d+$/)
const id = Number(new URL(ed.url()).pathname.split('/').pop())
await ed.click('[data-side=check]')
// the server's check, 2 seconds after the typing stops: red, blue
await ed.waitForSelector(`${tid('nf-mark')}[data-kind=similar]`, { timeout: 15000 })
await ed.waitForSelector(`${tid('nf-mark')}[data-kind=style]`)
await ed.waitForSelector(`${tid('nf-similar')} button`)
let notes = await styleList(ed)
for (const w of ['据悉', 'Meralco说', '补偿']) expect(notes.some(n => n.startsWith(w)), `a style note on ${w}: ${notes}`)
await shot(ed, 'nc-02-marks')
step('the text is marked: the sentence like the notes in red, the style notes in blue, listed on the side')

// the list's word: its card changes it as the list says
await ed.click(`${tid('nf-style')}[data-rule=word]`)
let card = ed.locator(tid('nf-mark-card'))
await card.waitFor()
expect(await card.getAttribute('data-kind') === 'style' && (await card.innerText()).includes('赔偿'), 'the word\'s card says what to write')
await shot(ed, 'nc-03-card')
await card.locator(tid('nf-mk-fix')).click()
await card.waitFor({ state: 'detached' })
expect((await bodyText(ed)).includes('每户赔偿五百比索'), 'the word changed in the text')

// a click on the marked words opens their card: the space note is let be
const box = await ed.evaluate(() => {
  const p = [...document.querySelectorAll('[data-testid=nf-body] .ed')].find(e => e.textContent.startsWith('Meralco'))
  const q = p.getBoundingClientRect()
  const hit = [...document.querySelectorAll('[data-testid=nf-mark][data-kind=style]')].map(e => e.getBoundingClientRect())
    .find(r => r.top >= q.top - 2 && r.bottom <= q.bottom + 2 && r.left < q.left + 10)
  return hit ? { x: hit.left + 6, y: hit.top + hit.height / 2 } : null
})
expect(box, 'the space note is drawn under "Meralco说"')
await ed.mouse.click(box.x, box.y)
card = ed.locator(tid('nf-mark-card'))
await card.waitFor()
expect((await card.innerText()).includes('中英文之间加空格'), 'the card of the space rule')
await card.locator(tid('nf-mk-skip')).click()
await card.waitFor({ state: 'detached' })

// the lead's 据悉: "这条规则不对？" goes to the administrators
await ed.click(`${tid('nf-style')}[data-rule=vague]`)
card = ed.locator(tid('nf-mark-card'))
await card.waitFor()
await card.locator(tid('nf-mk-report')).click()
await card.waitFor({ state: 'detached' })

// the copied sentence goes in quotes
await ed.click(`${tid('nf-similar')} button`)
card = ed.locator(tid('nf-mark-card'))
await card.waitFor()
expect(await card.getAttribute('data-kind') === 'similar', 'the red sentence\'s card')
await card.locator(tid('nf-mk-quote')).click()
await card.waitFor({ state: 'detached' })
expect((await bodyText(ed)).includes('“马卡蒂市三个区十二月二十三日全天停电，进行线路维修”'), 'quoted')
await ed.waitForFunction(() => !document.querySelector('[data-testid=nf-similar]'), null, { timeout: 15000 })
await ed.waitForFunction(() => ![...document.querySelectorAll('[data-testid=nf-style]')].some(b => b.textContent.startsWith('Meralco说')), null, { timeout: 15000 })
step('a card for each mark: the word changed as the list says, the space let be, a rule reported, the copied sentence quoted')

// the model's check finds the typo
await ed.click(tid('nf-ai-style'))
await ed.waitForSelector(`${tid('nf-style')}[data-rule=ai]`)
await ed.click(`${tid('nf-style')}[data-rule=ai]`)
card = ed.locator(tid('nf-mark-card'))
await card.waitFor()
await card.locator(tid('nf-mk-fix')).click()
await card.waitFor({ state: 'detached' })
expect((await bodyText(ed)).includes('维修队已经到了现场'), 'the typo fixed')
await saved(ed)
const art = await api(ed, 'GET', `/admin/news/articles/${id}`)
expect(art.style_skip.includes('space||Meralco说'), `the place let be is kept with the story: ${art.style_skip}`)
expect(JSON.stringify(art.body).includes('赔偿') && JSON.stringify(art.body).includes('已经'), 'the fixes are saved')
step('the model\'s check (turned on) finds 以经, fixed to 已经; the story keeps the place let be')

// the report is on the style page
await ed.goto(BASE + '/admin/news/style')
await ed.waitForSelector(`${tid('news-style-reports')} :text("据悉")`)
step('the administrators see "这条规则不对？" with the story it came from')

// ---- a brief that holds until a time (§12.3), and the list's quick picks (§12.1) ----
await ed.goto(BASE + '/admin/news')
await ed.click(tid('news-new-brief'))
await ed.waitForSelector(tid('news-edit'))
await ed.click('[data-side=settings]')
expect(await ed.inputValue(tid('nf-kind')) === 'brief', '写快讯 opens a brief')
await ed.selectOption(tid('nf-section'), { label: '本地' })
await ed.selectOption(tid('nf-country'), 'PH')
await ed.fill(tid('nf-expires'), local(new Date(Date.now() - 3600e3)))
await ed.click(tid('nf-title'))
await ed.keyboard.type(`Ayala 大道今晚封路 ${stamp}`)
await ed.keyboard.press('Enter')
await ed.keyboard.press('Enter')
await ed.keyboard.type('马卡蒂市 Ayala 大道十二月二十二日晚上十点到第二天早上五点封路施工，开车的请绕行 EDSA 或 Buendia 大道。')
await ed.fill(tid('nf-src-name'), '马卡蒂市政府')
await ed.waitForURL(/\/admin\/news\/\d+$/)
const brief = Number(new URL(ed.url()).pathname.split('/').pop())
await ed.click('[data-side=check]')
for (const k of ['sources', 'no_names']) await ed.check(`[data-check=${k}]`)
// one past its time already would be out for nobody: it is said, and does not go out
await ed.waitForSelector(`${tid('side-check')} :text("“有效到”已经过了")`, { timeout: 15000 })
await ed.click('[data-side=settings]')
await ed.fill(tid('nf-expires'), local(new Date(Date.now() + 3600e3)))
await ed.click('[data-side=check]')
await ed.waitForSelector(tid('nf-ready'), { timeout: 15000 })
await ed.click(tid('nf-publish'))
await ed.waitForSelector(`${tid('nf-go')}:has-text("发布到")`)
await ed.click(tid('nf-go'))
await ed.waitForSelector(`${tid('news-edit-status')}:has-text("已发布")`)
// the road is open again: out of date from now on
await ed.click('[data-side=settings]')
await ed.fill(tid('nf-expires'), local(new Date(Date.now() - 60e3)))
for (let i = 0; !(await api(ed, 'GET', `/news/${brief}?lang=zh`)).expired; i++) { expect(i < 30, 'out of date once its time has passed'); await ed.waitForTimeout(500) }
const reader = await open({ width: 390, height: 844 })
await reader.goto(`${BASE}/news/${brief}`)
await reader.waitForSelector(tid('news-expired'))
expect((await reader.innerText(tid('news-expired'))).includes('可能已经过时'), 'the page says it may be out of date')
await shot(reader, 'nc-04-expired')
await ed.goto(BASE + '/admin/news')
await ed.waitForSelector(`${tid('news-desk-row')}[data-id="${brief}"] ${tid('news-row-expired')}`)
await ed.click('[data-view=mine]')
// the list of all goes first: the brief (published) leaves it
await ed.waitForSelector(`${tid('news-desk-row')}[data-id="${brief}"]`, { state: 'detached' })
await ed.waitForSelector(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-lack')}`)
expect(await ed.locator(`${tid('news-desk-row')}:not([data-status=draft])`).count() === 0, '我的草稿 lists drafts only')
const lack = await ed.innerText(`${tid('news-desk-row')}[data-id="${id}"] ${tid('news-row-lack')}`)
expect(lack.startsWith('还差：') && lack.includes('封面'), `the draft says what it lacks: ${lack}`)
await shot(ed, 'nc-05-list')
step('写快讯: a brief past its time does not go out; one out whose time has passed says so on its page and in the list; 我的草稿 says what each lacks')

// ---- back as it was ----
for (const w of (await api(ed, 'GET', '/admin/news/style')).words) if (w.word === '补偿') await api(ed, 'DELETE', `/admin/news/style-words/${w.id}`)
await api(ed, 'PUT', '/admin/news/style-rules/ai', { active: false, why: '' })
await api(ed, 'PUT', '/admin/community/settings', community)

expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('newscheck e2e ok')
})().catch(async e => { console.error(e); process.exit(1) })
