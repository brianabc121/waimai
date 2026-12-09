// The question bank and practice in a real browser (docs/TRAINING_EXAM_DESIGN.md
// §5, §6, the exams' first batch): the owner publishes a manual with a quiz
// (an explanation, the step that tells it), and in 培训手册 → 题库 sees it,
// read-only, and writes a question of several answers, and one asked in exams
// only; kitchen1 practises on the workbench (学习 → 练习): a wrong answer shows
// the right one, the explanation and "去看手册这一步", and goes in the wrong
// book; several answers are checked together; a question is starred; reciting
// shows the answers; without signal the answers wait on the phone and go once
// it is back; a question is taken out of the wrong book by hand. The bank then
// counts the answers.
// Usage: BASE_URL=http://localhost:8080 node e2e/exam_bank.cjs   (needs seed data)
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
async function waitFor(f, what, ms = 15000) {
  const end = Date.now() + ms
  for (;;) {
    if (await f()) return
    if (Date.now() > end) throw new Error('timed out: ' + what)
    await new Promise(r => setTimeout(r, 300))
  }
}

const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/work')

// ---- a manual of two steps with a quiz: an explanation, the step that tells it
const title = '炸鸡腿考题 ' + Date.now() % 100000
let m = await must(owner, 'POST', `${B}/manuals`, { title, start: 'steps', category_id: null, template: 'none' })
const base = { title, category_id: null, all_branches: true, branches: [], see_all: true, rules: [], owner_id: m.owner_id }
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev,
  steps: [{ id: m.steps[0].id, title: '热油', body: '油温 170 度。' }, { id: 0, title: '下锅', body: '炸 6 分钟，中间翻一次。' }] })
const [s1, s2] = m.steps.map(s => s.id)
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev, steps: m.steps,
  quiz: { pass: 80, questions: [{ id: 0, kind: 'one', text: '鸡腿炸几分钟？', options: ['3 分钟', '6 分钟', '10 分钟'], answer: [1],
    explain: '6 分钟外脆里嫩，少了不熟，多了发柴。', step: s2 }] } })
await must(owner, 'POST', `${B}/manuals/${m.id}/publish`)
const manual = m.id
const ch = 'm' + manual
step('a manual with a quiz published')

// ---- the bank: the quiz's question, read-only; a question of several answers
await owner.goto(BASE + '/merchant/training?tab=bank')
await owner.waitForSelector(tid('bank'))
await owner.click(`.ox-cat[data-ch="${manual}"]`)
const quizRow = owner.locator(`${tid('bank-row')}[data-source=quiz]`, { hasText: '鸡腿炸几分钟' })
await quizRow.click()
await owner.waitForSelector(tid('bank-from-quiz'))
if (await owner.locator(`${tid('bank-editor')} [data-act=save]`).count()) throw new Error('a quiz question is changed in its manual, not here')
step('the quiz question is in the bank, read-only')

await owner.click(tid('bank-add'))
const ed = owner.locator(tid('bank-editor'))
await ed.locator('select[data-f=chapter]').selectOption(String(manual))
await ed.locator('[data-kind=many]').click()
await ed.locator('textarea[data-f=text]').fill('下锅前要做哪些事？')
const opts = ed.locator('input[data-f=opt]')
await opts.nth(0).fill('擦干鸡腿表面的水')
await opts.nth(1).fill('确认油温到了')
await ed.locator('[data-act=add-opt]').click()
await opts.nth(2).fill('把火开到最大')
await ed.locator('input[data-f=right]').nth(0).check()
await ed.locator('input[data-f=right]').nth(1).check()
await ed.locator('textarea[data-f=explain]').fill('水会让油溅起来；油温不够鸡腿吸油。')
await ed.locator('select[data-f=step]').selectOption(String(s1))
await ed.locator('[data-act=save]').click()
await owner.waitForSelector(tid('bank-note'))
const handRow = owner.locator(`${tid('bank-row')}[data-source=hand]`, { hasText: '下锅前要做哪些事' })
await handRow.waitFor()
await owner.screenshot({ path: `${SHOTS}/exam-bank.png` })
// a question asked in exams only: never in practice
const secret = await must(owner, 'POST', `${B}/bank`, { chapter: manual, kind: 'yesno', text: '只考不练的题', answer: [0], exam_only: true })
step('a question of several answers written in the bank, one asked in exams only')

// ---- the cook practises on the workbench: 学习 → 练习 → 按章节
await cook.goto(BASE + '/work?tab=learn')
await cook.click(tid('seg-practice'))
await cook.waitForSelector(tid('practice-home'))
await cook.screenshot({ path: `${SHOTS}/exam-practice-home.png` })
await cook.click('[data-act=chapters]')
await cook.click(`${tid('practice-chapter')}[data-ch="${ch}"]`)
await cook.waitForSelector(tid('question-run'))
const run = cook.locator(tid('question-run'))
const key0 = await run.locator('.trq-body[data-key]').getAttribute('data-key')
if (await cook.locator(`.trq-body[data-key="b${secret.id}"]`).count()) throw new Error('an exam-only question in practice')
// wrong: 10 分钟
await run.locator('[data-opt="2"]').click()
await cook.waitForSelector(`${tid('run-result')}[data-right="0"]`)
const res = await cook.locator(tid('run-result')).innerText()
if (!/正确答案 B/.test(res) || !/6 分钟外脆里嫩/.test(res) || !/已加入错题本/.test(res) || !/第 2 步 下锅/.test(res)) throw new Error('the wrong answer says: ' + res)
await cook.screenshot({ path: `${SHOTS}/exam-practice-wrong.png` })
// "去看手册这一步" opens the manual at that step
await cook.click('[data-act=go-step]')
await cook.waitForSelector(`[data-testid=manual-reader][data-id="${manual}"]`)
await cook.waitForFunction(() => /下锅/.test(document.querySelector('.trd-text h2')?.textContent || ''))
await cook.goBack()
await cook.waitForSelector(tid('question-run'))
step('a wrong answer: the right one, why, the step, in the wrong book')

// several answers: picked, then 确定 (the answer card goes to the second)
await cook.waitForSelector(`.trq-body[data-key="${key0}"]`)
await cook.click('[data-act=card]')
await cook.locator(`${tid('answer-card')} [data-n="2"]`).click()
await run.locator('[data-opt="0"]').click()
await run.locator('[data-opt="1"]').click()
await cook.click('[data-act=confirm]')
await cook.waitForSelector(`${tid('run-result')}[data-right="1"]`)
await cook.click('[data-act=star]')
await cook.waitForSelector('.exr-star.on')
await cook.screenshot({ path: `${SHOTS}/exam-practice-many.png` })
step('several answers checked together, starred')

// ---- the wrong book: one in it; right once (of 2) stays, taken out by hand
await cook.goto(BASE + '/work?tab=learn')
await cook.waitForSelector(tid('practice-home'))
// it opens where the cook left it: the chapters
await cook.click('[data-act=home]')
await cook.click('[data-act=wrong]')
await cook.waitForSelector(`${tid('wrong-q')}[data-key="${key0}"]`)
await cook.screenshot({ path: `${SHOTS}/exam-wrong-book.png` })
await cook.locator('.exh-wch', { hasText: title }).locator('[data-act=wrong-chapter]').click()
await cook.waitForSelector(`.trq-body[data-key="${key0}"]`)
await run.locator('[data-opt="1"]').click()
await cook.waitForSelector(`${tid('book-note')}`)
const note = await cook.locator(tid('book-note')).innerText()
if (!/再答对 1 次/.test(note)) throw new Error('right once of two: ' + note)
await cook.goBack()
await cook.waitForSelector(tid('practice-home'))
await cook.locator(`${tid('wrong-q')}[data-key="${key0}"] [data-act=out]`).click()
await waitFor(async () => !(await cook.locator(`${tid('wrong-q')}[data-key="${key0}"]`).count()), 'taken out of the wrong book')
step('the wrong book: right once still in, taken out by hand')

// ---- reciting shows the answers straight away
await cook.goto(BASE + `/work/practice?mode=recite&chapter=${ch}`)
await cook.waitForSelector(`${tid('run-result')}`)
if (!(await cook.locator('.exr-opt.right').count())) throw new Error('reciting shows the right answer')
await cook.screenshot({ path: `${SHOTS}/exam-recite.png` })
step('reciting shows the answers')

// ---- without signal: judged at once, sent once it is back
await cook.goto(BASE + `/work/practice?mode=chapter&chapter=${ch}`)
await cook.waitForSelector(tid('question-run'))
const me = await must(cook, 'GET', '/auth/me')
await cook.context().setOffline(true)
await cook.click('[data-act=card]')
await cook.locator(`${tid('answer-card')} [data-n="1"]`).click()
await run.locator('[data-opt="1"]').click()
await cook.waitForSelector(`${tid('run-result')}[data-right="1"]`)
const waiting = await cook.evaluate(u => JSON.parse(localStorage.getItem('exm-ops:' + u) || '[]').length, me.id)
if (waiting < 1) throw new Error('the answer waits on the phone')
await cook.context().setOffline(false)
await cook.evaluate(() => window.dispatchEvent(new Event('online')))
await waitFor(async () => (await cook.evaluate(u => JSON.parse(localStorage.getItem('exm-ops:' + u) || '[]').length, me.id)) === 0, 'the answers sent')
const p = await must(cook, 'GET', '/work/practice?lang=zh')
if (p.questions.some(q => q.key === 'b' + secret.id)) throw new Error('an exam-only question in practice')
const mine = p.mine[key0]
if (!mine || mine.answered !== 3 || mine.book) throw new Error('the server counted 3 answers, out of the book: ' + JSON.stringify(mine))
step('answers given without signal are sent once it is back')

// ---- the bank counts them
await owner.reload()
await owner.waitForSelector(tid('bank'))
await owner.click(`.ox-cat[data-ch="${manual}"]`)
const tries = await owner.locator(`${tid('bank-row')}[data-key="${key0}"] td`).nth(3).innerText()
if (tries.trim() !== '3') throw new Error('the bank counts 3 answers: ' + tries)
step('the bank counts the answers')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('exam bank and practice: all good')
})().catch(e => { console.error(e); process.exit(1) })
