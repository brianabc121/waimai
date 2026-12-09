// Exams in a real browser (docs/TRAINING_EXAM_DESIGN.md §7, §8, the exams'
// second batch): owner1 writes an exam in 培训手册 → 考试 from a manual's quiz
// and a question asked in exams only (1 try, pass 100) for kitchen1 and
// publishes it; kitchen1 finds it in 学习 → 考试, reads the notice, starts,
// answers one wrong: it cannot pass any more and the answer given stays; the
// answer card, handing in, the wrong ones with the right answers; owner1 sees
// the failed cell in 成绩, the person's wrong answers, and gives another try;
// kitchen1 passes and has a certificate. The exam is ended at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/exam_take.cjs   (needs seed data)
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

const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/work')
const cookMe = await must(cook, 'GET', '/auth/me')

// ---- a manual with a quiz of three, and a question asked in exams only.
// The right answers by the question: yes/no by its place (对 0, 错 1), the
// others by the option's words (the options come in each paper's own order)
const tag = Date.now() % 100000
const title = '炸锅考试手册 ' + tag
let m = await must(owner, 'POST', `${B}/manuals`, { title, start: 'steps', category_id: null, template: 'none' })
const base = { title, category_id: null, all_branches: true, branches: [], see_all: true, rules: [], owner_id: m.owner_id }
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev,
  steps: [{ id: m.steps[0].id, title: '热油', body: '油温 170 度。' }, { id: 0, title: '下锅', body: '炸 6 分钟。' }] })
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev, steps: m.steps,
  quiz: { pass: 80, questions: [
    { id: 0, kind: 'yesno', text: `炸油每天收档要过滤 ${tag}`, answer: [0], explain: '残渣会让油变黑发苦。' },
    { id: 0, kind: 'one', text: `鸡腿炸几分钟 ${tag}`, options: ['3 分钟', '6 分钟', '10 分钟'], answer: [1], explain: '6 分钟外脆里嫩。' },
    { id: 0, kind: 'yesno', text: `生熟砧板可以混用 ${tag}`, answer: [1] },
  ] } })
await must(owner, 'POST', `${B}/manuals/${m.id}/publish`)
const manual = m.id
await must(owner, 'POST', `${B}/bank`, { chapter: manual, kind: 'one', text: `油温多少度下锅 ${tag}`, options: ['120 度', '170 度'], answer: [1], exam_only: true })
const right = { [`炸油每天收档要过滤 ${tag}`]: 0, [`鸡腿炸几分钟 ${tag}`]: '6 分钟', [`生熟砧板可以混用 ${tag}`]: 1, [`油温多少度下锅 ${tag}`]: '170 度' }
const wrong = { [`炸油每天收档要过滤 ${tag}`]: 1, [`鸡腿炸几分钟 ${tag}`]: '3 分钟', [`生熟砧板可以混用 ${tag}`]: 0, [`油温多少度下锅 ${tag}`]: '120 度' }
step('a manual with a quiz of three and an exam-only question')

// ---- owner1 writes the exam in 培训手册 → 考试
const exTitle = '炸锅上岗考试 ' + tag
await owner.goto(BASE + '/merchant/training?tab=exam')
await owner.waitForSelector(tid('exams-tab'))
await owner.click(tid('exam-new'))
await owner.waitForSelector(tid('exam-editor'))
await owner.fill(tid('exam-title'), exTitle)
const mc = owner.locator(`${tid('exam-manual')}[data-id="${manual}"]`)
await mc.locator('input[type=checkbox]').check()
if ((await mc.locator(tid('exam-n')).innerText()).trim() !== '4') throw new Error('4 questions of the manual by default')
await owner.selectOption(tid('exam-minutes'), '10')
await owner.fill(tid('exam-pass'), '100')
await owner.selectOption(tid('exam-tries'), '1')
const rule = owner.locator('.exe-rule').first()
await rule.locator('select[data-f=kind]').selectOption('user')
await rule.locator('select[data-f=ref]').selectOption(String(cookMe.id))
await owner.selectOption(tid('exam-valid'), '12')
const preview = await owner.locator(tid('exam-preview')).innerText()
if (!/4/.test(preview) || !/100/.test(preview)) throw new Error('the preview says 4 questions, 100 to pass: ' + preview)
await owner.screenshot({ path: `${SHOTS}/exam-editor.png` })
await owner.click('[data-act=publish]')
await owner.waitForURL(u => u.pathname === '/merchant/training' && u.search.includes('tab=exam'))
const row = owner.locator(tid('exam-row'), { hasText: exTitle })
await row.waitFor()
if (await row.getAttribute('data-status') !== 'live') throw new Error('published: live')
const examId = Number(await row.getAttribute('data-id'))
await owner.screenshot({ path: `${SHOTS}/exam-list.png` })
step('owner1 wrote and published the exam for kitchen1')

// ---- kitchen1: 学习 → 考试, the notice, start
await cook.goto(BASE + '/work?tab=learn')
await cook.click(tid('seg-exam'))
await cook.waitForSelector(tid('exams-home'))
const card = cook.locator(`${tid('exam-pending')}[data-id="${examId}"]`)
await card.waitFor()
await cook.screenshot({ path: `${SHOTS}/exam-home.png` })
await card.locator('[data-act=take]').click()
await cook.waitForSelector(tid('exam-notice'))
await cook.screenshot({ path: `${SHOTS}/exam-notice.png` })
await cook.click('[data-act=start]')
await cook.waitForSelector(tid('exam-ask'))
await cook.click('[data-act=start-yes]')
await cook.waitForSelector(tid('exam-clock'))
step('kitchen1 found the exam, read the notice and started it')

// answers a question by its words: right or wrong
const textNow = async () => (await cook.locator('.trq-body[data-key] h2').innerText()).trim()
async function answer(to) {
  const want = to[await textNow()]
  if (want === undefined) throw new Error('a question not of this exam: ' + await textNow())
  const run = cook.locator('.trq-body[data-key]')
  if (typeof want === 'number') await run.locator(`[data-opt="${want}"]`).click()
  else await run.locator('[data-opt]', { hasText: want }).click()
}
const count = async () => (await cook.locator(tid('run-count')).innerText()).trim()
if (await count() !== '1/4') throw new Error('4 questions: ' + await count())

// the first wrong: with pass 100 it cannot pass any more; the answer stays
const firstText = await textNow()
await answer(wrong)
await cook.waitForSelector(tid('exam-hope-sheet'))
await cook.screenshot({ path: `${SHOTS}/exam-hopeless.png` })
await cook.click('[data-act=go-on]')
await cook.waitForSelector(tid('exam-hopeless'))
if (await cook.locator('.trq-body[data-key] [data-opt]').first().isEnabled()) throw new Error('the answer given stays')
await cook.click('[data-act=next]')
await answer(right)
// the answer card: 2 of 4, then hand it in with two not answered
await cook.click('[data-act=card]')
await cook.waitForSelector(tid('answer-card'))
await cook.screenshot({ path: `${SHOTS}/exam-card.png` })
await cook.click('[data-act=card-hand-in]')
await cook.waitForSelector(tid('exam-confirm'))
const ask = await cook.locator(tid('exam-confirm')).innerText()
if (!/2 题没答/.test(ask)) throw new Error('two not answered: ' + ask)
await cook.click('[data-act=hand-in]')
await cook.waitForSelector(`${tid('exam-result')}[data-passed="0"]`)
const score = await cook.locator(tid('exam-result')).getAttribute('data-score')
if (score !== '25') throw new Error('1 right of 4: 25, not ' + score)
if (await cook.locator(tid('exam-wrong')).count() !== 3) throw new Error('three wrong (one wrong, two not answered)')
const firstWrong = await cook.locator(tid('exam-wrong'), { hasText: firstText }).innerText()
if (!/正确/.test(firstWrong)) throw new Error('the right answer is shown: ' + firstWrong)
if (await cook.locator('[data-act=again]').count()) throw new Error('one try: no 再考一次')
await cook.screenshot({ path: `${SHOTS}/exam-failed.png`, fullPage: true })
step('one wrong: it could not pass, the answer stayed; handed in, 25, the wrong ones with the right answers')

// ---- owner1: 成绩 shows it failed; the person's wrong answers; another try
await owner.goto(BASE + '/merchant/training?tab=exam&part=scores')
await owner.waitForSelector(tid('exam-scores'))
const cell = owner.locator(`${tid('score-row')}[data-user="${cookMe.id}"] ${tid('score-cell')}[data-exam="${examId}"]`)
await cell.waitFor()
if (await cell.getAttribute('data-state') !== 'failed') throw new Error('the cell: failed, not ' + await cell.getAttribute('data-state'))
await cell.click()
await owner.waitForSelector(tid('score-person'))
await owner.waitForSelector(tid('score-wrong'))
await owner.screenshot({ path: `${SHOTS}/exam-scores.png` })
await owner.locator(tid('score-person')).locator('[data-act=again]').click()
await owner.waitForSelector(tid('scores-note'))
step('owner1 saw the failed cell and the wrong answers, and gave another try')

// ---- kitchen1 passes it: a certificate
await cook.goto(BASE + '/work?tab=learn&seg=exam')
await cook.waitForSelector(tid('exams-home'))
await cook.locator(`${tid('exam-pending')}[data-id="${examId}"] [data-act=take]`).click()
await cook.click('[data-act=start]')
await cook.click('[data-act=start-yes]')
await cook.waitForSelector(tid('exam-clock'))
for (let i = 0; i < 4; i++) {
  await answer(right)
  await cook.click('[data-act=next]')
}
await cook.waitForSelector(tid('exam-confirm'))
await cook.click('[data-act=hand-in]')
await cook.waitForSelector(`${tid('exam-result')}[data-passed="1"]`)
if (await cook.locator(tid('exam-result')).getAttribute('data-score') !== '100') throw new Error('all right: 100')
await cook.waitForSelector(tid('exam-cert'))
await cook.screenshot({ path: `${SHOTS}/exam-passed.png`, fullPage: true })
await cook.click('[data-act=done]')
await cook.waitForSelector(tid('exams-home'))
await cook.locator(tid('exam-cert-item'), { hasText: exTitle }).waitFor()
if (await cook.locator(`${tid('exam-pending')}[data-id="${examId}"]`).count()) throw new Error('passed: not to take any more')
step('kitchen1 passed it: 100, a certificate')

// ---- the exam is ended (it asks nobody any more; the certificate stays)
await owner.goto(BASE + '/merchant/training?tab=exam')
await owner.locator(tid('exam-row'), { hasText: exTitle }).locator('[data-act=end]').click()
await owner.waitForSelector(`${tid('exam-row')}[data-id="${examId}"][data-status="ended"]`)
const mine = await must(cook, 'GET', '/work/exams')
if (!mine.certs.some(c => c.exam === examId)) throw new Error('ended: the certificate stays')
step('the exam ended, the certificate stays')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('exams: all good')
})().catch(e => { console.error(e); process.exit(1) })
