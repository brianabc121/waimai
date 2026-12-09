// The quiz, the trainer's check and important updates in a real browser
// (docs/TRAINING_DESIGN.md §6.6–§6.8, §8.3, fourth batch): the owner writes a
// quiz in the editor, asks for a trainer's check and a review every 3 months,
// and makes zhang1 a trainer; kitchen1 reads the manual, fails the quiz, sees
// the right answers, passes it and waits for a trainer, by name; zhang1 sends
// him back on the workbench with why; he learns it again, and the owner checks
// him off in 实操确认; the table shows ✓✓. An important update marks the step
// changed "新" for him; the versions show it, and the first version goes back
// into the draft.
// Usage: BASE_URL=http://localhost:8080 node e2e/training_check.cjs   (needs seed data)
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
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
const trainer = await open({ width: 390, height: 844 })
await login(trainer, 'zhang1', '/work')
const trainerMe = await must(trainer, 'GET', '/auth/me')
const trainerName = trainerMe.display_name || trainerMe.username

// ---- a manual of two steps with key points, a must for the cook
let m = await must(owner, 'POST', `${B}/manuals`, { title: '炸鸡腿 ' + Date.now() % 100000, start: 'steps', category_id: null, template: 'none' })
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { title: m.title, category_id: null, rev: m.rev, all_branches: true, branches: [], see_all: true,
  rules: [{ target: 'user', ref: String(cookMe.id), must: true }], owner_id: m.owner_id,
  steps: [{ id: 0, title: '热油', body: '油温 170 度。', points: ['油要冒小泡'] }, { id: 0, title: '下锅', body: '炸 6 分钟。', points: ['一次不超过 6 块', '中间翻一次'] }] })
const id = m.id

// ---- the owner writes the quiz, asks for a check and a review, in the editor
await owner.goto(BASE + `/merchant/training/edit/${id}`)
await owner.waitForSelector(tid('ed-steps'))
await owner.click('[data-act=add-quiz]')
await owner.waitForSelector(tid('ed-quiz'))
const q1 = owner.locator(`${tid('ed-question')}[data-q="1"]`)
await q1.locator('textarea[data-f=text]').fill('鸡腿炸几分钟？')
await q1.locator('[data-act=add-opt]').click()
const opts = q1.locator('input[data-f=opt]')
await opts.nth(0).fill('3 分钟')
await opts.nth(1).fill('6 分钟')
await opts.nth(2).fill('10 分钟')
await q1.locator('input[data-f=right]').nth(1).check()
await owner.click('[data-act=add-q]')
const q2 = owner.locator(`${tid('ed-question')}[data-q="2"]`)
await q2.locator('select[data-f=kind]').selectOption('yesno')
await q2.locator('textarea[data-f=text]').fill('一锅可以放 10 块')
await q2.locator('input[data-f=no]').check()
await owner.check(tid('ed-signoff'))
await owner.selectOption(tid('ed-review'), '3')
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.screenshot({ path: `${SHOTS}/training-quiz-editor.png` })
await owner.click(tid('ed-publish'))
await owner.waitForSelector(`${tid('ed-status')}:has-text("已发布")`)
m = await must(owner, 'GET', `${B}/manuals/${id}`)
if (m.quiz?.questions.length !== 2 || m.quiz.pass !== 80 || String(m.quiz.questions[0].answer) !== '1' || m.quiz.questions[1].kind !== 'yesno'
  || String(m.quiz.questions[1].answer) !== '1' || !m.signoff || m.review_months !== 3 || !m.review_due)
  throw new Error('the quiz, the check and the review saved: ' + JSON.stringify({ quiz: m.quiz, signoff: m.signoff, review: m.review_months }))
step('the editor writes a quiz of a choice and a true-or-false, asks for a trainer\'s check and a review every 3 months; published')

// ---- zhang1 becomes a trainer of the store
await owner.goto(BASE + '/merchant/training?tab=settings')
await owner.waitForSelector(tid('training-trainers'))
const existing = owner.locator(`${tid('trainer-row')}[data-user="${trainerMe.id}"]`)
if (!(await existing.count())) {
  await owner.selectOption(tid('trainer-add'), String(trainerMe.id))
  await owner.click('[data-act=add-trainer]')
}
await existing.waitFor()
step(`${trainerName} is a trainer of the store, for every manual`)

// ---- the cook reads it, fails the quiz, passes it, waits for a trainer
await cook.goto(BASE + `/work/training/${id}`)
await cook.waitForSelector('.trd-step[data-step="1"]')
await cook.click('[data-act=next]')
await cook.waitForSelector('.trd-step[data-step="2"]')
await cook.waitForTimeout(400)
if (await cook.locator('[data-act=done]').count()) throw new Error('with a quiz, the last step asks for the quiz, not 我学会了')
await cook.click('[data-act=quiz]')
await cook.waitForSelector(`${tid('quiz')} .trq-body[data-q="1"]`)
await cook.click('.trq-opt[data-opt="0"]')
await cook.click('[data-act=q-next]')
await cook.waitForSelector('.trq-body[data-q="2"]')
await cook.click('.trq-opt[data-opt="0"]')
await cook.click('[data-act=q-submit]')
await cook.waitForSelector(`${tid('quiz-score')}[data-passed="0"]`)
if (await cook.locator(`${tid('quiz-review')}[data-right="0"] .ans`).count() !== 2) throw new Error('both wrong, each with its right answer')
if (!(await cook.locator(tid('quiz-review')).first().innerText()).includes('6 分钟')) throw new Error('the right answer is shown')
await cook.screenshot({ path: `${SHOTS}/training-quiz-failed.png` })
await cook.click('[data-act=q-again]')
await cook.click('.trq-opt[data-opt="1"]')
await cook.click('[data-act=q-next]')
await cook.click('.trq-opt[data-opt="1"]')
await cook.click('[data-act=q-submit]')
await cook.waitForSelector(`${tid('quiz-score')}[data-passed="1"]`)
await cook.waitForSelector(tid('quiz-learned'))
await cook.click('[data-act=q-close]')
await cook.waitForSelector(`${tid('learned')}[data-check=wait]`)
await cook.waitForSelector(`${tid('reader-wait')}:has-text("${trainerName}")`)
await cook.screenshot({ path: `${SHOTS}/training-quiz-wait.png` })
step(`kitchen1 fails the quiz (0%, the right answers shown), passes it at once, and waits for a trainer: 可以找 ${trainerName}`)

// ---- zhang1 sends him back on the workbench, with why
await trainer.goto(BASE + '/work?tab=learn')
const row = trainer.locator(`${tid('signoff-row')}[data-manual="${id}"][data-user="${cookMe.id}"]`)
await row.waitFor()
await trainer.screenshot({ path: `${SHOTS}/training-signoff-list.png` })
await row.click()
await trainer.waitForSelector(tid('signoff-sheet'))
if (await trainer.locator(`${tid('signoff-sheet')} input[data-check]`).count() !== 3) throw new Error('the key points of every step are the checks')
if (!(await trainer.locator('[data-act=sign-ok]').isDisabled())) throw new Error('会了 waits for every point ticked')
await trainer.locator(`${tid('signoff-sheet')} input[data-check]`).first().check()
await trainer.click('[data-act=not-yet]')
await trainer.fill(tid('signoff-why'), '油还没冒泡就下锅')
await trainer.screenshot({ path: `${SHOTS}/training-signoff-sheet.png` })
await trainer.click('[data-act=send-not-yet]')
await trainer.waitForSelector(`${tid('signoff-note-sent')}`)
await row.waitFor({ state: 'detached' })
step(`${trainerName} opens the check on the workbench (3 key points), and says 还不会 with why`)

// ---- the cook hears why, learns it again; the owner checks him off in 实操确认
await cook.reload()
await cook.waitForSelector(`${tid('reader-not-yet')}:has-text("油还没冒泡就下锅")`)
await cook.goto(BASE + `/work/training/${id}`)
await cook.waitForSelector('.trd-step')
while (await cook.locator('[data-act=next]').count()) { await cook.click('[data-act=next]'); await cook.waitForTimeout(150) }
await cook.click('[data-act=done]')
await cook.waitForSelector(`${tid('learned')}[data-check=wait]`)

await owner.goto(BASE + '/merchant/training?tab=check')
await owner.waitForSelector(tid('signoffs'))
const orow = owner.locator(`${tid('signoff-row')}[data-manual="${id}"][data-user="${cookMe.id}"]`)
await orow.click()
for (const c of await owner.locator(`${tid('signoff-sheet')} input[data-check]`).all()) await c.check()
await owner.click('[data-act=sign-ok]')
await owner.waitForSelector(tid('signoff-note-sent'))
await orow.waitFor({ state: 'detached' })
await owner.goto(BASE + '/merchant/training?tab=progress')
const cell = owner.locator(`${tid('progress-row')}[data-user="${cookMe.id}"] .trp-cell[data-col="${id}"]`)
await cell.waitFor()
if ((await cell.getAttribute('data-state')) !== 'checked') throw new Error('learned and checked: ' + await cell.getAttribute('data-state'))
if (!(await cell.innerText()).includes('✓✓')) throw new Error('the cell shows ✓✓')
await owner.screenshot({ path: `${SHOTS}/training-progress-checked.png` })
await cook.reload()
await cook.waitForSelector('.trd-step')
while (await cook.locator('[data-act=next]').count()) { await cook.click('[data-act=next]'); await cook.waitForTimeout(150) }
await cook.waitForSelector(`${tid('learned')}[data-check=ok]`)
step('kitchen1 sees why, learns it again; owner1 checks him off in 实操确认; the table shows ✓✓, his reader 带教人已确认')

// ---- an important update: the step changed is "新" for him
await owner.goto(BASE + `/merchant/training/edit/${id}`)
await owner.click(`${tid('ed-steps')} [data-step="2"]`)
await owner.fill(tid('ed-step-body'), '炸 7 分钟。')
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.click(tid('ed-publish'))
await owner.waitForSelector(tid('publish-sheet'))
await owner.click('[data-kind=major]')
await owner.waitForSelector(tid('publish-resign'))
await owner.click(tid('publish-go'))
await owner.waitForSelector(tid('publish-error'))
await owner.fill(tid('publish-note'), '炸的时间改成 7 分钟')
await owner.screenshot({ path: `${SHOTS}/training-publish-major.png` })
await owner.click(tid('publish-go'))
await owner.waitForSelector(`${tid('ed-note')}:has-text("重要更新")`)

await cook.goto(BASE + '/work?tab=learn')
const mine = cook.locator(`${tid('learning-must')}[data-id="${id}"]`)
await mine.waitFor()
if (!(await mine.innerText()).includes('有更新')) throw new Error('the must says it was updated: ' + await mine.innerText())
await mine.click()
await cook.waitForSelector(`${tid('reader-again')}:has-text("炸的时间改成 7 分钟")`)
await cook.waitForSelector(`.trd-step[data-step="2"] ${tid('step-new')}`)
await cook.screenshot({ path: `${SHOTS}/training-update-reader.png` })
step('an important update with what changed: kitchen1 reads it again from step 2, marked 新')

// ---- the versions; the first back into the draft
await owner.click('[data-act=versions]')
await owner.waitForSelector(tid('versions-sheet'))
await owner.waitForSelector(`${tid('version-row')}[data-v="2"]:has-text("炸的时间改成 7 分钟")`)
if (await owner.locator(tid('version-row')).count() !== 2) throw new Error('two versions')
await owner.screenshot({ path: `${SHOTS}/training-versions.png` })
await owner.click(`${tid('version-row')}[data-v="1"] [data-act=put-back]`)
await owner.waitForSelector(`${tid('ed-note')}:has-text("第 1 版")`)
await owner.click(`${tid('ed-steps')} [data-step="2"]`)
if ((await owner.inputValue(tid('ed-step-body'))) !== '炸 6 分钟。') throw new Error('version 1 is the draft again')
step('历史版本 lists both, the important one with its line; version 1 goes back into the draft')

// leave it as it was: no trainer, the manual off
const trainers = (await must(owner, 'GET', `${B}/trainers`)).trainers.filter(x => x.user_id !== trainerMe.id)
await must(owner, 'PUT', `${B}/trainers`, { trainers })
await must(owner, 'POST', `${B}/manuals/${id}/off`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('training_check: all good')
})().catch(e => { console.error(e); process.exit(1) })
