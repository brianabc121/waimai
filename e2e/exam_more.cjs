// Exams, the third batch, in a real browser (docs/TRAINING_EXAM_DESIGN.md
// §6.4, §6.5, §10): owner1 turns "每日 3 题" off and on in the settings and
// sends kitchen1 an exam of a manual's three questions (pass 60, 2 tries).
// kitchen1 starts work and finds "今天 3 道题" on top, does them, and the line
// is gone for the day; on 学习 → 练习 the exam waits, a mock exam of it is done
// on the phone (no try used, the score kept for the person); the real exam,
// leaving the page four times, a second phone turned away; owner1 sees the
// cell marked and the mock exam in the practice column.
// Usage: BASE_URL=http://localhost:8080 node e2e/exam_more.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 1, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => {
    // the second phone is turned away with a 409 on purpose
    if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED|Failed to fetch/.test(m.text())) errors.push(`console: ${m.text()}`)
  })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next) {
  await page.goto(BASE + (next ? '/login?next=' + next : '/login'))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => u.pathname !== '/login')
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
async function must(page, method, path, body) {
  const r = await api(page, method, path, body)
  if (r.status >= 300) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const B = '/merchant/branches/1/training'

const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/work')
const cookMe = await must(cook, 'GET', '/auth/me')

// ---- a manual of three yes-or-no questions (对 is right for the first two,
// 错 for the third), and an exam of them for kitchen1
const tag = Date.now() % 100000
const title = '收档检查手册 ' + tag
let m = await must(owner, 'POST', `${B}/manuals`, { title, start: 'steps', category_id: null, template: 'none' })
const base = { title, category_id: null, all_branches: true, branches: [], see_all: true, rules: [], owner_id: m.owner_id }
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev, steps: [{ id: m.steps[0].id, title: '关火', body: '收档先关总火。' }] })
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev, steps: m.steps,
  quiz: { pass: 60, questions: [
    { id: 0, kind: 'yesno', text: `收档先关总火 ${tag}`, answer: [0] },
    { id: 0, kind: 'yesno', text: `冰箱门要关严 ${tag}`, answer: [0] },
    { id: 0, kind: 'yesno', text: `垃圾可以留到明天 ${tag}`, answer: [1] },
  ] } })
await must(owner, 'POST', `${B}/manuals/${m.id}/publish`)
const rightOf = { [`收档先关总火 ${tag}`]: 0, [`冰箱门要关严 ${tag}`]: 0, [`垃圾可以留到明天 ${tag}`]: 1 }
const exTitle = '收档考试 ' + tag
const ex = await must(owner, 'POST', `${B}/exams`, { title: exTitle, scope: [{ manual: m.id, n: 3 }], all_bank: false, questions: 3, minutes: 10,
  pass: 60, tries: 2, review: 'all', all_branches: true, branches: [], rules: [{ target: 'user', ref: String(cookMe.id) }], due_days: 7,
  due_date: null, valid_months: 12, learn_first: false })
await must(owner, 'POST', `${B}/exams/${ex.id}/publish`)
step('a manual of three questions, an exam of them for kitchen1')

// ---- owner1: 每日 3 题 off and on again in the settings
await owner.goto(BASE + '/merchant/training?tab=settings')
const daily = owner.locator(tid('daily-on'))
await daily.waitFor()
if (!(await daily.isChecked())) await daily.check()
await daily.uncheck()
await owner.waitForResponse(r => r.url().endsWith('/practice-settings') && r.status() === 200)
if ((await must(owner, 'GET', B)).daily !== false) throw new Error('off')
if ((await must(cook, 'GET', '/work/practice/daily')).daily !== null) throw new Error('off: no three today')
await daily.check()
await owner.waitForResponse(r => r.url().endsWith('/practice-settings') && r.status() === 200)
if ((await must(owner, 'GET', B)).daily !== true) throw new Error('on again')
await owner.screenshot({ path: `${SHOTS}/exam-settings.png` })
step('owner1 turned 每日 3 题 off and on')

// ---- kitchen1 starts work: "今天 3 道题" on top; done, gone for the day
await cook.goto(BASE + '/work')
const card = cook.locator(tid('shift'))
await card.waitFor()
if ((await card.getAttribute('data-on')) === 'true') { await card.locator('[data-act=shift]').click(); await cook.waitForSelector(`${tid('shift')}[data-on=false]`) }
await card.locator('[data-act=shift]').click()
await cook.waitForSelector(`${tid('shift')}[data-on=true]`)
await cook.waitForSelector(tid('daily-strip'))
await cook.screenshot({ path: `${SHOTS}/exam-daily-strip.png` })
await cook.locator('[data-act=daily-go]').click()
await cook.waitForURL(u => u.pathname === '/work/practice')
await cook.waitForSelector(tid('run-count'))
const n = Number((await cook.locator(tid('run-count')).innerText()).split('/')[1])
if (n < 1 || n > 3) throw new Error('up to three: ' + n)
for (let i = 0; i < n; i++) {
  const body = cook.locator('.trq-body[data-key]')
  const want = rightOf[(await body.locator('h2').innerText()).trim()]
  await body.locator(`[data-opt="${want ?? 0}"]`).click()
  if (await cook.locator('[data-act=confirm]').count()) await cook.click('[data-act=confirm]')
  await cook.waitForSelector(tid('run-result'))
  await cook.click('[data-act=next]')
}
await cook.waitForSelector(tid('run-done'))
if (!/错题明天再出/.test(await cook.locator(tid('run-done')).innerText())) throw new Error('the day done: the wrong ones come tomorrow')
await cook.screenshot({ path: `${SHOTS}/exam-daily-done.png` })
await cook.click('[data-act=daily-done]')
await cook.waitForURL(u => u.pathname === '/work')
await cook.waitForSelector(`${tid('shift')}[data-on=true]`)
await cook.waitForTimeout(500)
if (await cook.locator(tid('daily-strip')).count()) throw new Error('done: gone for the day')
step(`kitchen1 started work, did the day's ${n} and the line went`)

// ---- 学习 → 练习: the exam waits; a mock exam of it
await cook.goto(BASE + '/work?tab=learn&seg=practice')
await cook.waitForSelector(tid('practice-home'))
await cook.locator(`${tid('practice-exam')}[data-id="${ex.id}"]`).waitFor()
await cook.screenshot({ path: `${SHOTS}/exam-practice-home.png`, fullPage: true })
await cook.click('[data-act=mock]')
await cook.waitForSelector(tid('mock-choose'))
await cook.screenshot({ path: `${SHOTS}/exam-mock-choose.png` })
await cook.locator(`[data-act=mock-exam][data-id="${ex.id}"]`).click()
await cook.waitForURL(u => u.pathname === '/work/mock')
await cook.waitForSelector(tid('mock-note'))
await cook.waitForSelector(tid('exam-clock'))
if ((await cook.locator(tid('run-count')).innerText()).trim() !== '1/3') throw new Error('the exam\'s three')
const textNow = async () => (await cook.locator('.trq-body[data-key] h2').innerText()).trim()
// two right, the third wrong
for (let i = 0; i < 3; i++) {
  const want = rightOf[await textNow()]
  if (want === undefined) throw new Error('a question not of the exam: ' + await textNow())
  const pick = i < 2 ? want : 1 - want
  await cook.locator(`.trq-body[data-key] [data-opt="${pick}"]`).click()
  await cook.click('[data-act=next]')
}
await cook.waitForSelector(tid('exam-confirm'))
await cook.click('[data-act=hand-in]')
await cook.waitForSelector(tid('mock-result'))
if (await cook.locator(tid('exam-result')).getAttribute('data-score') !== '67') throw new Error('2 of 3: 67')
if (await cook.locator(tid('exam-result')).getAttribute('data-passed') !== '1') throw new Error('67 passes 60')
await cook.screenshot({ path: `${SHOTS}/exam-mock-result.png`, fullPage: true })
const mine = await must(cook, 'GET', '/work/exams')
const pend = mine.pending.find(e => e.id === ex.id)
if (!pend || pend.left !== 2 || pend.history.length) throw new Error('a mock uses no try: ' + JSON.stringify(pend))
await cook.click('[data-act=done]')
await cook.waitForSelector(tid('practice-mock-line'))
if (!/67/.test(await cook.locator(tid('practice-mock-line')).innerText())) throw new Error('the last mock: 67')
step('a mock exam of it: 67, no try used, the score kept')

// ---- the real exam: leaving the page four times; a second phone turned away
await cook.locator(`${tid('practice-exam')}[data-id="${ex.id}"]`).click()
await cook.waitForSelector(tid('exam-notice'))
await cook.click('[data-act=start]')
await cook.click('[data-act=start-yes]')
await cook.waitForSelector(tid('exam-clock'))
for (let i = 0; i < 4; i++) {
  await cook.evaluate(() => {
    Object.defineProperty(document, 'hidden', { value: true, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))
    Object.defineProperty(document, 'hidden', { value: false, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))
  })
}
await cook.waitForSelector(tid('exam-left-page'))
if (!/4 次/.test(await cook.locator(tid('exam-left-page')).innerText())) throw new Error('left four times')
await cook.screenshot({ path: `${SHOTS}/exam-left-page.png` })
await cook.waitForTimeout(900) // saved
const phone2 = await open({ width: 390, height: 844 })
await login(phone2, 'kitchen1', `/work/exam/${ex.id}`)
await phone2.waitForSelector(tid('exam-run-error'))
if (!/另一台手机/.test(await phone2.locator(tid('exam-run-error')).innerText())) throw new Error('the second phone is turned away')
await phone2.screenshot({ path: `${SHOTS}/exam-other-phone.png` })
await phone2.context().close()
for (let i = 0; i < 3; i++) {
  await cook.locator(`.trq-body[data-key] [data-opt="${rightOf[await textNow()]}"]`).click()
  await cook.click('[data-act=next]')
}
await cook.waitForSelector(tid('exam-confirm'))
await cook.click('[data-act=hand-in]')
await cook.waitForSelector(`${tid('exam-result')}[data-passed="1"]`)
step('the real exam: left the page four times (noted), a second phone turned away, passed')

// ---- owner1: the cell marked, the leaves on the try, the mock in practice
await owner.goto(BASE + '/merchant/training?tab=exam&part=scores')
await owner.waitForSelector(tid('exam-scores'))
const row = owner.locator(`${tid('score-row')}[data-user="${cookMe.id}"]`)
const cell = row.locator(`${tid('score-cell')}[data-exam="${ex.id}"]`)
await cell.waitFor()
if (!(await cell.locator(tid('score-flag')).count())) throw new Error('left more than 3 times: marked')
if (!/模拟 \d+ 次 · 最高 \d+/.test(await row.locator(tid('score-practice')).innerText())) throw new Error('the mocks in practice')
await cell.click()
await owner.waitForSelector(tid('try-leaves'))
if (!/离开 4 次/.test(await owner.locator(tid('try-leaves')).first().innerText())) throw new Error('the try: left 4')
await owner.screenshot({ path: `${SHOTS}/exam-scores-flag.png` })
step('owner1 sees the cell marked, the try left 4 times, the mock exams')

await must(owner, 'POST', `${B}/exams/${ex.id}/end`)
await must(cook, 'POST', '/work/shift', { on_duty: false, branch_id: 1 })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('exams, the third batch: all good')
})().catch(e => { console.error(e); process.exit(1) })
