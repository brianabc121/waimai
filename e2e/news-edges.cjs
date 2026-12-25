// The edges of the news writing page, in a real browser (review d70f746 F24):
// facts that follow whatever changes the words; a mark's card while the text
// is typed on; what a reviewer approves, when and how heavy; a published
// story's change with AI's help; what the device kept, offered back; the net
// lost in the middle; a pasted sheet; a picture on its way while the words
// are undone; the comments' tab; the desk's list and the style page.
// Usage: BASE_URL=http://localhost:8080 node e2e/news-edges.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const ONLY = process.env.ONLY ? new RegExp(process.env.ONLY) : null
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = [], failed = []
const t0 = Date.now()
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const stamp = Date.now() % 1000000
const watch = (page) => {
  page.setDefaultTimeout(12000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|net::ERR/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function open(viewport = { width: 1440, height: 900 }) {
  // no worker of the site between the page and the net: what is held back here is
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, serviceWorkers: 'block' })
  return watch(await ctx.newPage())
}
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'X-Session': 'admin' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.status() === 204 ? null : r.json()
}
async function login(p, user, password = 'demo1234') {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// each part on stories of its own; all are run, and what failed is said at the end
async function part(name, f) {
  if (ONLY && !ONLY.test(name)) return
  const n = errors.length
  try {
    await f()
    if (errors.length > n) throw new Error(errors.slice(n).join('\n'))
    console.log(`✓ ${name} (${Math.round((Date.now() - t0) / 1000)} s)`)
  } catch (e) {
    failed.push(name)
    console.log(`✗ ${name}\n    ${String(e.message ?? e).split('\n').slice(0, 5).join('\n    ')}`)
    for (const p of [ed, W, R]) await p.unrouteAll({ behavior: 'ignoreErrors' }).catch(() => {})
  }
}
const until = async (what, f, ms = 12000) => {
  for (const end = Date.now() + ms; ;) {
    const v = await f()
    if (v) return v
    if (Date.now() > end) throw new Error(what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const ed = await open()
await login(ed, 'admin')
const w = await api(ed, 'POST', '/admin/news/editors', { username: `we${stamp}`, name: `写稿${stamp}`, slug: `we-${stamp}`, bio: '', avatar: '', can_review: false })
const r = await api(ed, 'POST', '/admin/news/editors', { username: `re${stamp}`, name: `复核${stamp}`, slug: `re-${stamp}`, bio: '', avatar: '', can_review: true })
const W = await open(), R = await open()
await login(W, w.editor.username, w.password)
await login(R, r.editor.username, r.password)
const community = await api(ed, 'GET', '/admin/community/settings')
await api(ed, 'PUT', '/admin/community/settings', { ...community, ai_model: 'stub', ai_write_model: 'stub' })
const info = await api(ed, 'GET', '/admin/news/me')
const local = info.sections.find(s => s.code === 'local'), china = info.sections.find(s => s.code === 'china'), visa = info.sections.find(s => s.code === 'visa')

const words = '马卡蒂市今天公布，市中心三个区的供水管道本周末更换，居民请提前一天存水，周一早上恢复正常。'
let made = 0
// a brief that may go out as it is
const make = (page, over = {}) => api(page, 'POST', '/admin/news/articles', {
  kind: 'brief', lang: 'zh', title: `停水 ${stamp}-${++made}`, dek: '', body: [{ t: 'p', x: words }], impact: [], cover: null,
  section_id: local.id, scope: 'country', country: 'PH', plaza_id: 0, weight: 'normal', pinned_until: null, sensitive: [], comment_mode: 'open',
  comment_days: 7, push: false, used_ai: false, sources: [{ name: '马卡蒂市政府', url: 'https://www.makati.gov.ph/', title: '', use: 'ref' }],
  checks: { sources: true, no_names: true }, refs: '', publish_at: null, correction: '', note: '', topic_id: 0, license_id: 0, link_url: '',
  facts: [], expires_at: null, style_skip: [], rev: 0, ...over,
})
const step = (page, id, s, body = {}) => api(page, 'POST', `/admin/news/articles/${id}/${s}`, body)
const read = (page, id) => api(page, 'GET', `/admin/news/articles/${id}`)
const save = async (page, id, over) => api(page, 'PUT', `/admin/news/articles/${id}`, { ...await read(page, id), ...over })
const goto = async (page, id) => { await page.goto(`${BASE}/admin/news/${id}`); await page.waitForSelector(`${tid('news-edit-status')}`) }
const saved = (p) => p.waitForSelector(`${tid('nf-saved')}[data-st=saved]`).catch(async () => { throw new Error(`not saved: "${await p.innerText(tid('nf-saved'))}"`) })
const side = (p, x) => p.click(`[data-side=${x}]`)
// words of a paragraph selected
const select = (p, text, n = 0) => p.evaluate(([text, n]) => {
  const el = document.querySelectorAll('[data-testid=nf-p]')[n]
  el.focus()
  const node = document.createTreeWalker(el, NodeFilter.SHOW_TEXT).nextNode(), at = node.textContent.indexOf(text)
  document.getSelection().setBaseAndExtent(node, at, node, at + text.length)
}, [text, n])
const paste = (p, text, picture = false, n = 0) => p.evaluate(([text, picture, n]) => {
  const el = document.querySelectorAll('[data-testid=nf-p]')[n], dt = new DataTransfer()
  dt.setData('text/plain', text)
  if (picture) dt.items.add(new File([new Uint8Array([137, 80, 78, 71])], 'image.png', { type: 'image/png' }))
  el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
}, [text, picture, n])
const facts = (p) => p.locator(tid('nf-fact')).evaluateAll(l => l.map(b => b.querySelector('span').textContent + ':' + b.dataset.state).join('|'))
const para = (p, n = 0) => p.locator(tid('nf-p')).nth(n).innerText().then(s => s.replace(/\u00a0/g, ' '))
// the notice that another has the story, half a minute on
const later = (p) => p.clock.fastForward(31000)

try {

// ---- the facts follow the words ----
const facty = { title: `补偿 5000 比索 ${stamp}`, body: [{ t: 'p', x: '每户补偿 5000 比索，十二月二十三日起发放，共三个区的居民可以领取，请带好身份证明去区公所办理手续。' }],
  refs: '市政府公告：每户补偿 5000 比索，十二月二十三日起发放。', facts: [{ x: '5000 比索', ok: true, how: 'ok' }, { x: '十二月二十三日', ok: true, how: 'ok' }] }
await part('a fact pasted over is to check again; undone, it is as it was (F24-2)', async () => {
  const a = await make(ed, { ...facty, title: `每户都有 ${stamp}` })
  await goto(ed, a.id)
  await until('both are ticked', async () => await facts(ed) === '5000 比索:ok|十二月二十三日:ok')
  await select(ed, '5000')
  await paste(ed, '8000')
  await until(`the fact is the new words, to check: ${await facts(ed)}`, async () => /^8000 比索:(open|bad)\|十二月二十三日:ok$/.test(await facts(ed)))
  await ed.locator(tid('nf-p')).first().press('Control+z')
  await until(`undone, ticked again: ${await facts(ed)}`, async () => await facts(ed) === '5000 比索:ok|十二月二十三日:ok')
})
await part('a fact changed in the title is to check again (F24-3)', async () => {
  const a = await make(ed, { ...facty, body: [{ t: 'p', x: words }], facts: [{ x: '5000 比索', ok: true, how: 'ok' }] })
  await goto(ed, a.id)
  await until('ticked', async () => await facts(ed) === '5000 比索:ok')
  await ed.fill(tid('nf-title'), `补偿 9000 比索 ${stamp}`)
  await until('to check again', async () => /^9000 比索:(open|bad)$/.test(await facts(ed)))
})
await part('put right as the source says, a fact is kept so; checked as it was, it is not (F24-23)', async () => {
  const a = await make(ed, { ...facty, title: `发钱了 ${stamp}`, refs: '', body: [{ t: 'p', x: facty.body[0].x.replace('5000', '500') }], facts: [{ x: '500 比索', ok: false }, { x: '十二月二十三日', ok: false }] })
  await goto(ed, a.id)
  const fact = x => ed.locator(tid('nf-fact'), { hasText: x })
  await fact('500 比索').click()
  await ed.click(tid('nf-mk-fix-src'))
  await ed.keyboard.type('5000 比索')
  await until(`the fact is what was typed: ${await facts(ed)}`, async () => (await facts(ed)).startsWith('5000:open'))
  await fact('5000').click()
  await ed.click(tid('nf-mk-ok'))
  await fact('十二月二十三日').click()
  await ed.click(tid('nf-mk-fix-src'))
  await fact('十二月二十三日').click()
  await ed.click(tid('nf-mk-ok'))
  const how = await until('both ticked and saved', async () => { const f = (await read(ed, a.id)).facts; return f.every(x => x.ok) && f.map(x => x.x + ':' + x.how).join('|') })
  expect(how === '5000:fixed|十二月二十三日:ok', `how each was checked: ${how}`)
})

// ---- a mark's card while the text is typed on ----
await part('a card stays with its fact when the marks before it change (F24-4)', async () => {
  const a = await make(ed, { ...facty, title: `三个区 ${stamp}`, facts: facty.facts.map(x => ({ x: x.x, ok: false })) })
  await goto(ed, a.id)
  await ed.locator(tid('nf-fact'), { hasText: '十二月二十三日' }).click()
  await ed.waitForSelector(tid('nf-mark-card'))
  await ed.evaluate(() => { const el = document.querySelector('[data-testid=nf-p]'); el.focus(); document.getSelection().collapse(document.createTreeWalker(el, NodeFilter.SHOW_TEXT).nextNode(), 0) })
  // a style note (据悉) comes before it
  await ed.keyboard.type('据悉，')
  await ed.waitForSelector(tid('nf-style'))
  await ed.waitForTimeout(300)
  expect(await ed.innerText(`${tid('nf-mark-card')} .w`) === '十二月二十三日', `the card is of another: ${await ed.innerText(`${tid('nf-mark-card')} .w`)}`)
  await ed.click(tid('nf-mk-ok'))
  await until(`the right one is ticked: ${await facts(ed)}`, async () => await facts(ed) === '5000 比索:open|十二月二十三日:ok')
})
await part('"改" puts right the words of its mark, wherever they are by now; a rule reported is said, with the line it was in (F24-5, -27, -28)', async () => {
  const a = await make(ed, { body: [{ t: 'ul', items: ['第一条写在这里，和下一条没有关系', 'Maynilad说周一早上恢复供水，居民请提前一天存水，注意用水安全'] }, { t: 'p', x: words }] })
  await goto(ed, a.id)
  const list = () => ed.locator(tid('nf-body') + ' li').allInnerTexts()
  await ed.locator(tid('nf-style'), { hasText: 'Maynilad说' }).click()
  await ed.waitForSelector(tid('nf-mk-fix'))
  await ed.evaluate(() => { const el = [...document.querySelectorAll('[data-testid=nf-body] li')][1]; const ed = el.closest('[contenteditable=true]') ?? el; ed.focus(); document.getSelection().collapse(document.createTreeWalker(el, NodeFilter.SHOW_TEXT).nextNode(), 0) })
  await ed.keyboard.type('通知：')
  await ed.click(tid('nf-mk-fix'))
  await until(`the second line is right: ${await list()}`, async () => (await list())[1]?.replace(/\u00a0/g, ' ').startsWith('通知：Maynilad 说周一'))
  await ed.evaluate(() => { const el = [...document.querySelectorAll('[data-testid=nf-body] li')][1]; const ed = el.closest('[contenteditable=true]') ?? el; ed.focus(); document.getSelection().collapse(document.createTreeWalker(el, NodeFilter.SHOW_TEXT).nextNode(), 0) })
  await ed.keyboard.type('据悉，')
  await ed.locator(tid('nf-style'), { hasText: '据悉' }).click()
  await ed.click(tid('nf-mk-report'))
  await ed.waitForSelector(`${tid('nf-said')}:has-text("已发给")`)
  const rep = (await api(ed, 'GET', '/admin/news/style')).reports.find(x => x.article_id === a.id || x.title === a.title)
  expect(rep?.context.startsWith('据悉，通知：Maynilad'), `the line it was in: ${rep?.context}`)
})
await part('the check that could not be made is said, and made again (F24-15)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await ed.waitForSelector(tid('nf-ready'))
  await ed.route('**/admin/news/check', x => x.fulfill({ status: 422, contentType: 'application/json', body: '{"error":{"code":"VALIDATION","message":"no"}}' }))
  await ed.fill(tid('nf-title'), '')
  await ed.waitForSelector(tid('nf-check-failed'))
  await ed.waitForSelector(tid('nf-missing'))
  await ed.unroute('**/admin/news/check')
  await ed.click(`${tid('nf-check-failed')} button`)
  await ed.waitForSelector(tid('nf-check-failed'), { state: 'detached' })
})

// ---- the reviewer ----
const sent = (over = {}) => make(W, { section_id: china.id, scope: 'global', country: '', title: `使馆提醒 ${stamp}-${made + 1}`, ...over })
await part('approved: not what the reviewer has not read; then at the time and weight they chose (F24-1, -7, -29)', async () => {
  const a = await sent()
  await goto(W, a.id)
  await W.click(tid('nf-publish'))
  await W.click(tid('nf-go'))
  await W.waitForSelector(`${tid('news-edit-status')}:has-text("待复核")`)
  await goto(R, a.id)
  await R.waitForSelector(tid('nf-review'))
  // its writer writes on
  await W.fill(tid('nf-p'), words.replace('周一早上', '周二晚上'))
  await until('the writer\'s words are kept', async () => (await read(W, a.id)).body[0].x.includes('周二晚上'))
  await R.click(tid('nf-review-approve'))
  await R.click('[data-weight=top]')
  await R.click('[data-when=later]')
  const at = new Date(Date.now() + 2 * 86400e3), pad = n => String(n).padStart(2, '0')
  const when = `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}T09:00`
  await R.fill(tid('nf-publish-at'), when)
  await R.click(tid('nf-go'))
  await R.waitForSelector(tid('nf-moved'))
  expect((await read(R, a.id)).status === 'review', 'nothing went out')
  await shot(R, 'ne-01-moved')
  await R.click(tid('nf-moved-see'))
  await R.waitForSelector(`${tid('nf-diff')} ins:has-text("二晚")`)
  await R.keyboard.press('Escape')
  await R.click(tid('nf-review-approve'))
  await R.click('[data-weight=top]')
  await R.click('[data-when=later]')
  await R.fill(tid('nf-publish-at'), when)
  await R.click(tid('nf-go'))
  await R.waitForSelector(`${tid('news-edit-status')}:has-text("定时")`)
  const x = await read(R, a.id)
  expect(x.weight === 'top' && new Date(x.publish_at).getTime() === new Date(when).getTime(), `as the reviewer chose: ${x.weight} ${x.publish_at}`)
  await R.waitForSelector(tid('nf-review'), { state: 'detached' })
  await W.goto(BASE + '/admin/news')
})
await part('a cover changed is a change the reviewer is shown; a reason typed is there after a look at another tab (F24-8, -22)', async () => {
  const pic = async () => {
    const png = await ed.evaluate(n => { const c = document.createElement('canvas'); c.width = 1200; c.height = 675; const g = c.getContext('2d'); g.fillStyle = `hsl(${n} 60% 50%)`; g.fillRect(0, 0, 1200, 675); return c.toDataURL('image/png').split(',')[1] }, Math.floor(Math.random() * 360))
    await goto(W, cov.id)
    await W.setInputFiles(tid('nf-cover-file'), { name: 'cover.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') })
    await W.waitForSelector(tid('nf-cover'))
  }
  const cov = await sent()
  await pic()
  await W.locator('.cvs select').selectOption('own')
  await saved(W)
  await W.click(tid('nf-publish'))
  await W.click(tid('nf-go'))
  await W.waitForSelector(`${tid('news-edit-status')}:has-text("待复核")`)
  await step(R, cov.id, 'return', { note: '换一张封面' })
  await pic()
  await W.locator('.cvs select').selectOption('own')
  await saved(W)
  await W.click(tid('nf-publish'))
  await W.click(tid('nf-go'))
  await W.waitForSelector(`${tid('news-edit-status')}:has-text("待复核")`)
  await W.goto(BASE + '/admin/news')
  await goto(R, cov.id)
  await R.fill(tid('nf-review-reason'), '封面还是不清楚')
  await side(R, 'check')
  await side(R, 'review')
  expect(await R.inputValue(tid('nf-review-reason')) === '封面还是不清楚', 'the reason is still there')
  await R.click(tid('nf-review-diff'))
  await R.waitForSelector(`${tid('nf-diff')} img >> nth=1`)
  await shot(R, 'ne-02-cover')
  await R.keyboard.press('Escape')
})
await part('who only reads keeps the marks, half a minute on too (F24-6)', async () => {
  const a = await make(W, facty)
  await goto(W, a.id)
  await until('the writer holds it', async () => (await read(R, a.id)).editing?.by)
  await R.clock.install()
  await goto(R, a.id)
  await R.waitForSelector(tid('nf-locked'))
  await R.waitForSelector(`${tid('nf-mark')}[data-kind=fact_ok]`)
  await later(R)
  await R.waitForTimeout(3500)
  expect(await R.locator(`${tid('nf-mark')}[data-kind=fact_ok]`).count() > 0, 'the marks are there')
  await W.goto(BASE + '/admin/news')
})
await part('taken down, a story is not said to be taken over by nobody (F24-11)', async () => {
  const a = await make(ed)
  await step(ed, a.id, 'publish')
  const page = watch(await ed.context().newPage())
  await page.clock.install()
  await goto(page, a.id)
  page.removeAllListeners('dialog')
  page.on('dialog', d => d.accept('发错了'))
  await page.click(tid('nf-more'))
  await page.click(tid('nf-remove'))
  await page.waitForSelector(`${tid('news-edit-status')}:has-text("已下架")`)
  await later(page)
  await page.waitForTimeout(1500)
  expect(await page.locator(tid('nf-locked')).count() === 0, `said: ${await page.locator(tid('nf-locked')).innerText().catch(() => '')}`)
  await page.close()
})
await part('@-ed in a note: the story opens on its notes, and on a small screen the button says so (F24-38)', async () => {
  const a = await make(W)
  await api(R, 'POST', `/admin/news/articles/${a.id}/notes`, { body: '这句再查一下', quote: '', mentions: [w.editor.user_id ?? w.editor.id] })
  await W.setViewportSize({ width: 1000, height: 800 })
  await goto(W, a.id)
  await W.waitForSelector(`${tid('nf-side-toggle')}:has-text("@1")`)
  await W.click(tid('nf-side-toggle'))
  await W.waitForSelector(`${tid('nf-note')}:has-text("这句再查一下")`)
  await W.setViewportSize({ width: 1440, height: 900 })
  await api(R, 'POST', `/admin/news/articles/${a.id}/notes`, { body: '还有标题', quote: '', mentions: [w.editor.user_id ?? w.editor.id] })
  await goto(W, a.id)
  await W.waitForSelector(`${tid('nf-note')}:has-text("还有标题")`)
  await until('read', async () => (await api(W, 'GET', '/admin/news/me')).mentions === 0)
  await W.goto(BASE + '/admin/news')
})

// ---- one that is out ----
await part('AI helped with one that is out: the change is saved, its box asked for at "更新" (F24-9); settings alone are nothing to update (F24-33)', async () => {
  const a = await make(ed)
  await step(ed, a.id, 'publish')
  await goto(ed, a.id)
  await side(ed, 'settings')
  await ed.selectOption(tid('nf-weight'), 'top')
  await saved(ed)
  expect(await ed.isDisabled(tid('nf-update')), 'nothing to update')
  await side(ed, 'ai')
  await ed.click(tid('nf-ai-titles'))
  await ed.locator(tid('nf-ai-use-title')).first().click()
  await until('the change is saved', async () => (await read(ed, a.id)).pending)
  await ed.click(tid('nf-update'))
  await ed.waitForSelector(`${tid('nf-sheet')} .bad-row`)
  await ed.click('[data-fact=no]')
  expect(await ed.isDisabled(tid('nf-go')), 'not out before the AI\'s words are read')
  await ed.keyboard.press('Escape')
  await side(ed, 'check')
  await ed.check('[data-check=ai]')
  await saved(ed)
  await ed.click(tid('nf-update'))
  await ed.click('[data-fact=no]')
  await ed.click(tid('nf-go'))
  await ed.waitForSelector(tid('nf-pending'), { state: 'detached' })
  expect((await read(ed, a.id)).used_ai, 'said to be written with AI')
})
await part('the comments: when they close (F24-10, -21), one answer for two presses (F24-20), the filter picked last (F24-32)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await ed.click('[data-tab=comments]')
  await ed.waitForSelector(`${tid('nc-days')}:has-text("7 天")`)
  expect(await ed.locator(tid('nc-until')).count() === 0, 'no time of its own before it is out')
  await step(ed, a.id, 'publish')
  await goto(ed, a.id)
  await ed.click('[data-tab=comments]')
  const until6 = `${new Date(Date.now() + 200 * 86400e3).toISOString().slice(0, 10)}T07:08`
  await ed.fill(tid('nc-until'), until6)
  await ed.click(tid('nc-mode-save'))
  await until('set', async () => (await read(ed, a.id)).comments_until && new Date((await read(ed, a.id)).comments_until).getTime() === new Date(until6).getTime())
  await ed.click('[data-tab=write]')
  await ed.click('[data-tab=comments]')
  expect(await ed.inputValue(tid('nc-until')) === until6, `coming back: ${await ed.inputValue(tid('nc-until'))}`)
  await ed.route('**/comments', async x => { if (x.request().method() === 'POST') await new Promise(f => setTimeout(f, 800)); await x.continue() })
  await ed.fill(tid('nc-answer'), '编辑部：周一已经恢复供水。')
  await ed.locator(tid('nc-send')).dblclick()
  await ed.waitForSelector(tid('nc-row'))
  await ed.waitForTimeout(1500)
  expect(await ed.locator(tid('nc-row')).count() === 1, `answers: ${await ed.locator(tid('nc-row')).count()}`)
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
  // the folded ones are none; their answer comes last
  await ed.route('**/comments?status=folded', async x => { const got = await x.fetch(); await new Promise(f => setTimeout(f, 1500)); await x.fulfill({ response: got }) })
  await ed.selectOption(tid('nc-filter'), 'folded')
  await ed.selectOption(tid('nc-filter'), 'published')
  await ed.waitForTimeout(2200)
  expect(await ed.locator(tid('nc-row')).count() === 1, 'the list is of the filter that is on')
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
})

// ---- what the device kept ----
const off = (p) => p.route('**/admin/news/articles/**', x => x.request().method() === 'PUT' ? x.abort() : x.continue())
await part('a setting changed offline is offered back (F24-18), the comments as they were set (F24-24)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await off(ed)
  await side(ed, 'settings')
  await ed.selectOption(tid('nf-section'), { value: String(china.id) }).catch(() => ed.selectOption(tid('nf-section'), { label: china.name }))
  await ed.locator('[data-group=talk] select').selectOption('off')
  await ed.selectOption(tid('nf-weight'), 'top')
  await ed.waitForSelector(`${tid('nf-saved')}[data-st=offline]`)
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
  await goto(ed, a.id)
  await ed.click(tid('nf-kept-use'))
  await until('saved now', async () => (await read(ed, a.id)).weight === 'top')
  await saved(ed)
  const x = await read(ed, a.id)
  expect(x.comment_mode === 'off' && x.section_id === china.id, `the comments: ${x.comment_mode}, the section: ${x.section_id}`)
})
await part('a copy offered back stays until it is answered, and what is typed meanwhile is kept too (F24-16, -17)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await off(ed)
  await ed.fill(tid('nf-title'), `离线写的 ${stamp}`)
  await ed.waitForSelector(`${tid('nf-saved')}[data-st=offline]`)
  await goto(ed, a.id)
  await ed.waitForSelector(tid('nf-kept'))
  await ed.fill(tid('nf-dek'), '又写了一句导语，还没有存上。')
  await ed.waitForSelector(`${tid('nf-saved')}[data-st=offline]`)
  await goto(ed, a.id)
  await ed.waitForSelector(tid('nf-kept'))
  const kept = await ed.evaluate(id => Object.keys(localStorage).filter(k => k.includes('nwdesk:' + id)).map(k => localStorage[k]).join('\n'), a.id)
  expect(kept.includes(`离线写的 ${stamp}`) && kept.includes('又写了一句导语'), 'both are kept')
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
  // back on the net: something typed is saved, and the copies are still offered
  await ed.fill(tid('nf-src-name'), '市政府')
  await saved(ed)
  await goto(ed, a.id)
  await ed.waitForSelector(tid('nf-kept'))
  await ed.click(tid('nf-kept-use'))
  await saved(ed)
  await until('the last typed first', async () => (await read(ed, a.id)).dek.startsWith('又写了一句'))
  await ed.waitForSelector(tid('nf-kept'))
  await ed.click(tid('nf-kept-use'))
  await until('then the one before', async () => (await read(ed, a.id)).title === `离线写的 ${stamp}`)
})
await part('a new story whose answers were lost is one story (F24-19)', async () => {
  let lost = 0
  await ed.route('**/admin/news/articles', async x => {
    if (x.request().method() !== 'POST') return x.continue()
    await x.fetch()
    if (++lost < 3) return x.abort()
    await x.continue()
  })
  const title = `信号不好 ${stamp}`
  await ed.goto(BASE + '/admin/news/new')
  await ed.waitForSelector(tid('news-edit'))
  await side(ed, 'settings')
  await ed.selectOption(tid('nf-section'), { label: local.name })
  await ed.fill(tid('nf-title'), title)
  await ed.waitForURL(/\/admin\/news\/\d+$/, { timeout: 40000 })
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
  const n = (await api(ed, 'GET', `/admin/news/articles?q=${encodeURIComponent(title)}`)).items.filter(x => x.title === title).length
  expect(n === 1, `${n} stories were made`)
})

// ---- the paper ----
await part('"用这个" goes to the paragraph asked about, wherever it is by now (F24-13)', async () => {
  const a = await make(ed, { body: [{ t: 'p', x: '第一段：' + words }, { t: 'p', x: '第二段：' + words }] })
  await goto(ed, a.id)
  await ed.locator(tid('nf-p')).nth(1).click()
  await side(ed, 'ai')
  await ed.click(tid('nf-ai-shorter'))
  await ed.waitForSelector(tid('nf-ai-shorter-result'))
  const short = await ed.innerText(`${tid('nf-ai-shorter-result')} .now`)
  // a paragraph put in before it
  await ed.locator(tid('nf-p')).first().click()
  await ed.keyboard.press('Control+End')
  await ed.keyboard.press('Enter')
  await ed.keyboard.type('中间加的一段。')
  await side(ed, 'ai')
  await ed.click(tid('nf-ai-use-shorter'))
  const all = await ed.locator(tid('nf-p')).allInnerTexts()
  expect(all.length === 3 && all[1] === '中间加的一段。' && all[2] === short, `the paragraphs: ${all.join(' / ')}`)
})
await part('a sheet\'s cells with a picture of them are a table, an empty cell and all (F24-14, -25); numbered lines stay numbered (F24-26)', async () => {
  const a = await make(ed, { body: [{ t: 'p', x: '' }] })
  await goto(ed, a.id)
  await paste(ed, '区\t天数\n圣安东尼奥\t\n贝尔艾尔\t2\n', true)
  await ed.waitForSelector(tid('nf-table'))
  const cells = await ed.inputValue(tid('nf-table'))
  expect(cells.split('\n').length === 3 && cells.includes('圣安东尼奥'), `the cells: ${cells}`)
  await ed.locator(tid('nf-p')).last().click()
  await paste(ed, '1. 先存水\n2. 关好水龙头\n3. 周一再开', false, await ed.locator(tid('nf-p')).count() - 1)
  await until('three lines, each with its number', async () => (await ed.locator(tid('nf-body')).innerText()).includes('3. 周一再开'))
  expect((await ed.locator(tid('nf-body')).innerText()).includes('1. 先存水') && await ed.locator(`${tid('nf-body')} li`).count() === 0, 'the first line kept its number')
})
await part('a picture that arrives after an undo is in the story (F24-36)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await ed.locator(tid('nf-p')).first().click()
  await ed.keyboard.press('Control+End')
  await ed.keyboard.type('这句会撤回。')
  await ed.waitForTimeout(1200)
  await ed.route('**/admin/news/images**', async x => { await new Promise(f => setTimeout(f, 2500)); await x.continue() })
  await ed.evaluate(async () => {
    const c = document.createElement('canvas'); c.width = 800; c.height = 600; c.getContext('2d').fillRect(0, 0, 800, 600)
    const file = new File([await new Promise(f => c.toBlob(f, 'image/png'))], 'photo.png', { type: 'image/png' }), dt = new DataTransfer()
    dt.items.add(file)
    document.querySelector('[data-testid=nf-p]').dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
  })
  await ed.locator(tid('nf-p')).first().click()
  await ed.keyboard.press('Control+End')
  await ed.keyboard.type('再写一句。')
  await ed.waitForTimeout(1200)
  await ed.keyboard.press('Control+z')
  await until('the picture is in the story', async () => (await read(ed, a.id)).body.some(b => b.t === 'img' && b.url), 15000)
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
})
await part('the days of the comments emptied do not stop the save (F24-30); a copy has what was just typed (F24-35)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await side(ed, 'settings')
  await ed.fill('[data-group=talk] input[type=number]', '')
  await ed.fill(tid('nf-title'), `天数空着 ${stamp}`)
  await until('saved', async () => (await read(ed, a.id)).title === `天数空着 ${stamp}`)
  await ed.fill(tid('nf-dek'), '复制前刚写的导语。')
  await ed.click(tid('nf-more'))
  await ed.click('.moremenu button:has-text("复制")')
  await ed.waitForURL(u => /\/admin\/news\/\d+$/.test(u.pathname) && !u.pathname.endsWith('/' + a.id))
  await until('the copy has it', async () => (await ed.inputValue(tid('nf-dek'))) === '复制前刚写的导语。')
})
await part('the preview has the store\'s card and the chart\'s title (F24-31)', async () => {
  const store = (await api(ed, 'GET', '/admin/branches')).items?.[0]?.id ?? 1
  const a = await make(ed, { body: [{ t: 'p', x: words }, { t: 'store', id: store }, { t: 'bars', x: '各区停水天数', rows: [['圣安东尼奥', '60'], ['贝尔艾尔', '40']] }] })
  await goto(ed, a.id)
  await ed.click(tid('nf-preview'))
  await ed.waitForSelector(tid('news-preview-store'))
  await ed.waitForSelector(`${tid('news-preview-bars')}:has-text("各区停水天数")`)
  await shot(ed, 'ne-03-preview')
})

// ---- the list and the style page ----
await part('"待我复核" with "只看我的" on lists what waits (F24-34)', async () => {
  const a = await sent()
  await step(W, a.id, 'submit')
  await R.goto(BASE + '/admin/news')
  await R.check(tid('news-desk-mine'))
  await R.click('[data-view=review_me]')
  await R.waitForSelector(`${tid('news-desk-row')}[data-id="${a.id}"]`)
})
await part('a reason typed on the style page stays when a word is added (F24-37)', async () => {
  await ed.goto(BASE + '/admin/news/style')
  await ed.fill('[data-rule=twice] .whyin', '诗歌里常见')
  const word = `错字${stamp}`
  await ed.fill(tid('news-style-word'), word)
  await ed.fill(tid('news-style-suggest'), '对字')
  await ed.click(tid('news-style-add'))
  await ed.waitForSelector(`${tid('news-style-row')}[data-word="${word}"]`)
  const still = await ed.inputValue('[data-rule=twice] .whyin')
  for (const x of (await api(ed, 'GET', '/admin/news/style')).words) if (x.word === word) await api(ed, 'DELETE', `/admin/news/style-words/${x.id}`)
  expect(still === '诗歌里常见', `the reason: "${still}"`)
})
await part('a refusal is said in the editor\'s language (F24-33)', async () => {
  const a = await make(ed)
  await goto(ed, a.id)
  await ed.route('**/admin/news/articles/*/copy', x => x.fulfill({ status: 409, contentType: 'application/json', body: '{"error":{"code":"NEWS_REMOVED","message":"this news was taken down"}}' }))
  await ed.click(tid('nf-more'))
  await ed.click('.moremenu button:has-text("复制")')
  await ed.waitForSelector(`${tid('news-edit-error')}:has-text("撤下")`)
  await ed.unrouteAll({ behavior: 'ignoreErrors' })
})

} finally {
  await api(ed, 'PUT', '/admin/community/settings', community).catch(e => console.log(String(e)))
}

if (failed.length) throw new Error(`${failed.length} parts failed`)
expect(!errors.length, 'errors on the pages:\n' + errors.join('\n'))
await browser.close()
console.log('news edges: all good')

})().catch(e => { console.error(e); process.exit(1) })
