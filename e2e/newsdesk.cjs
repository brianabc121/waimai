// The news writing page as redone (docs/NEWS_DESK_DESIGN.md, first batch)
// in a real browser: the menu folds into a drawer; the editor types the
// story straight onto the paper — Enter from the title to the lead to the
// text, "## " a heading, "- " a list, Enter twice out of it, "/bg" a table,
// a sheet's cells pasted as another — and the draft saves itself; Ctrl+Z
// takes the last typing back. Another editor saves in between: the page says
// so instead of writing over them, opens the newest and offers back what was
// typed, which saves. The AI helper writes three titles, one goes in. The
// check tab's red rows go to their places; once all is green, "发布…" opens
// the panel, set for a time: "定时发布" schedules it. Under 1100 wide the
// side is a drawer behind "检查 n".
// Usage: BASE_URL=http://localhost:8080 node e2e/newsdesk.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
    // the save another editor got in before is answered 409, on purpose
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

const ed = await open({ width: 1440, height: 900 })
await adminLogin(ed, 'admin')
// the AI helper's stand-in (as news2.cjs)
const community = await api(ed, 'GET', '/admin/community/settings')
await api(ed, 'PUT', '/admin/community/settings', { ...community, ai_model: 'stub', ai_write_model: 'stub' })

// ---- the page: the menu folded, the paper and its side ----
await ed.goto(BASE + '/admin/news/new')
await ed.waitForSelector(tid('news-edit'))
expect(await ed.locator('.adm.drawer').count() === 1, 'the menu is a drawer on the writing page')
await ed.click(tid('nav-open'))
await ed.waitForSelector('.adm.drawer.open')
await ed.locator('.shell-mask').click({ position: { x: 1300, y: 400 } })
await ed.waitForSelector('.adm.drawer:not(.open)')
expect(await ed.locator(tid('nf-missing')).isVisible(), 'the check tab says what is missing')
step('the writing page: the menu folds into a drawer, the side says what is missing')

// ---- typing straight onto the paper ----
await ed.click('[data-side=settings]')
await ed.selectOption(tid('nf-section'), { label: '本地' })
await ed.selectOption(tid('nf-country'), 'PH')
const title = `春运加班机：马尼拉至厦门 1 月新增 12 班 ${stamp}`
await ed.click(tid('nf-title'))
await ed.keyboard.type(title)
await ed.keyboard.press('Enter')
await ed.keyboard.type('厦门航空、南方航空在春运期间加开马尼拉往返厦门、广州的航班。')
await ed.keyboard.press('Enter')
const p1 = '厦门航空和南方航空今天宣布，春运期间加开马尼拉往返厦门、广州的航班，一月共新增 12 班，加班机已经可以在两家航空公司的官网订票。'
await ed.keyboard.type(p1)
await ed.keyboard.press('Enter')
await ed.keyboard.type('## 怎么买票')
await ed.keyboard.press('Enter')
await ed.keyboard.type('- 两家航空公司的官网和手机应用')
await ed.keyboard.press('Enter')
await ed.keyboard.type('机场售票柜台')
await ed.keyboard.press('Enter')
await ed.keyboard.press('Enter')
await ed.keyboard.type('/bg')
await ed.waitForSelector(`${tid('nf-insert-menu')} [data-add=table]`)
expect(await ed.locator(`${tid('nf-insert-menu')} [data-add]`).count() === 1, '"/bg" leaves 表格 alone in the menu')
await ed.keyboard.press('Enter')
await ed.locator(tid('nf-table')).last().fill('航线 | 加开班次\n马尼拉—厦门 | 8\n马尼拉—广州 | 4')
await ed.locator(tid('nf-table')).last().press('Tab')
// the paragraph after the table, then a sheet's cells pasted: a table of their own
await ed.locator(tid('nf-p')).last().click()
await ed.keyboard.type('去年同期单程票价约一万八千比索，今年航空公司说价格基本持平，建议尽早订票。')
await ed.evaluate(() => {
  const el = [...document.querySelectorAll('[data-testid=nf-p]')].pop()
  const dt = new DataTransfer()
  dt.setData('text/plain', '月份\t班次\n一月\t12\n二月\t6\n')
  el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
})
await ed.waitForFunction(() => document.querySelectorAll('[data-testid=nf-table]').length === 2)
await ed.waitForURL(/\/admin\/news\/\d+$/)
await saved(ed)
const id = Number(new URL(ed.url()).pathname.split('/').pop())
let art = await api(ed, 'GET', `/admin/news/articles/${id}`)
const kinds = art.body.map(b => b.t).join(',')
expect(kinds === 'p,h,ul,table,p,table', `the blocks as typed: ${kinds}`)
expect(art.body[2].items.join('|') === '两家航空公司的官网和手机应用|机场售票柜台', 'the list\'s two lines')
expect(art.body[3].rows.length === 2 && art.body[5].head.join('|') === '月份|班次', 'the tables')
expect(art.dek.startsWith('厦门航空、南方航空') && art.title === title, 'Enter went from the title to the lead')
await shot(ed, 'nd-01-typed')
step(`typed onto the paper: a heading, a list, "/bg" a table, pasted cells another; the draft #${id} saved itself`)

// Ctrl+Z takes the last typing back
await ed.locator(tid('nf-p')).first().click()
await ed.keyboard.press('End')
await ed.keyboard.type('这是要撤回的一句。')
await ed.waitForTimeout(1200)
await ed.keyboard.press('Control+z')
expect(!(await ed.locator(tid('nf-p')).first().innerText()).includes('要撤回'), 'Ctrl+Z took the words back')
step('Ctrl+Z takes the last typing back')

// ---- another editor saves in between ----
await saved(ed)
art = await api(ed, 'GET', `/admin/news/articles/${id}`)
await api(ed, 'PUT', `/admin/news/articles/${id}`, { ...art, dek: '别人改过的导语。' })
await ed.locator(tid('nf-p')).first().click()
await ed.keyboard.press('End')
await ed.keyboard.type('另一位编辑看不到这一句。')
await ed.waitForSelector(tid('nf-conflict'), { timeout: 15000 })
art = await api(ed, 'GET', `/admin/news/articles/${id}`)
expect(art.dek === '别人改过的导语。' && !art.body[0].x.includes('看不到'), 'the other\'s save stays')
await shot(ed, 'nd-02-conflict')
await ed.click(`${tid('nf-conflict')} button`)
await ed.waitForSelector(tid('nf-kept'))
expect(await ed.inputValue(tid('nf-dek')) === '别人改过的导语。', 'the newest is open')
await ed.click(tid('nf-kept-use'))
await saved(ed)
art = await api(ed, 'GET', `/admin/news/articles/${id}`)
expect(art.body[0].x.includes('看不到这一句'), 'what was typed, offered back, saved')
step('another editor saved first: the page says so, opens the newest and offers back what was typed')

// ---- the AI helper: three titles, one goes in ----
await ed.click('[data-side=ai]')
await ed.fill(tid('nf-refs'), 'Xiamen Airlines and China Southern add 12 Manila flights to Xiamen and Guangzhou in January for the Spring Festival.')
await ed.click(tid('nf-ai-titles'))
await ed.waitForSelector(tid('nf-ai-titles-result'))
await ed.locator(tid('nf-ai-use-title')).first().click()
const aiTitle = await ed.inputValue(tid('nf-title'))
expect(aiTitle.length > 0 && aiTitle !== title, 'the title the AI wrote went in')
await ed.click('button:has-text("撤回")')
expect(await ed.inputValue(tid('nf-title')) === title, '撤回 puts the editor\'s title back')
await ed.click('[data-side=settings]')
expect(await ed.locator(tid('nf-used-ai')).isChecked(), 'AI helped: said so')
step('the AI helper writes three titles; one goes in and comes back out; "used AI" is ticked')

// ---- the checks: a red row goes to its place; all green, the panel ----
await ed.click('[data-side=check]')
await ed.click('[data-row=impact]')
expect(await ed.evaluate(() => document.activeElement?.getAttribute('data-testid')) === 'nf-impact', 'the red row went to "对你有什么影响"')
await ed.keyboard.type('一月去厦门、广州多了 12 个航班可以选')
await ed.keyboard.press('Enter')
await ed.keyboard.type('票价和去年差不多，越早订越好')
await ed.fill(tid('nf-src-name'), '厦门航空')
await ed.fill(tid('nf-src-url'), 'https://www.xiamenair.com/')
await ed.click(tid('nf-title-cover'))
await ed.waitForSelector(tid('nf-cover'))
for (const k of ['facts', 'sources', 'no_names', 'ai']) await ed.check(`[data-check=${k}]`)
await ed.waitForSelector(tid('nf-ready'))
await shot(ed, 'nd-03-ready')
await ed.click(tid('nf-publish'))
await ed.waitForSelector(tid('nf-sheet'))
await ed.waitForSelector(`${tid('nf-go')}:has-text("发布到")`)
await ed.click('[data-when=later]')
const at = new Date(Date.now() + 3 * 86400e3)
const pad = n => String(n).padStart(2, '0')
await ed.fill(tid('nf-publish-at'), `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}T09:00`)
await ed.waitForSelector(`${tid('nf-go')}:has-text("定时发布")`)
await shot(ed, 'nd-04-panel')
await ed.click(tid('nf-go'))
await ed.waitForSelector(`${tid('news-edit-status')}:has-text("定时")`)
expect(await ed.locator(tid('nf-reschedule')).isVisible(), 'a scheduled story\'s button moves its time')
step('all green: the panel, set for a time, schedules the story')

// ---- a narrower screen: the side is a drawer ----
await ed.setViewportSize({ width: 1024, height: 800 })
await ed.waitForSelector(tid('nf-side-toggle'))
expect(!(await ed.locator('.side').isVisible()) || (await ed.locator('.side').boundingBox()).x >= 1024, 'the side is out of the way')
await ed.click(tid('nf-side-toggle'))
await ed.waitForSelector('.side.open')
await ed.waitForTimeout(300)
await shot(ed, 'nd-05-ipad')
step('under 1100 wide the side opens from "检查"')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('newsdesk e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
