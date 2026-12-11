// Exams, the third batch's second half, in a real browser
// (docs/TRAINING_EXAM_DESIGN.md §5.1, §8.2): the platform turns the writing
// help on (the stand-in model); owner1 imports questions of a manual from an
// Excel sheet in 题库 (each row shown first: three new, one of an unknown
// kind, one twice), drafts AI questions of the manual, keeps one after a look
// and then the rest; kitchen1 hands in an exam of them with nothing answered;
// owner1 opens the exam's analysis (the bands, the questions most got wrong
// with the manual's step) and exports the scores.
// Usage: BASE_URL=http://localhost:8080 node e2e/exam_tools.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { sheet } = require('./xlsx.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 1, acceptDownloads: true,
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => {
    if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED|Failed to fetch/.test(m.text())) errors.push(`console: ${m.text()}`)
  })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next) {
  const admin = /^admin/.test(user)
  await page.goto(BASE + (admin ? '/admin/login' : next ? '/login?next=' + next : '/login'))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => /\/auth\/(admin\/)?login$/.test(r.url()))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, session, method, path, body) => page.evaluate(async ([session, method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'X-Session': session, 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [session, method, path, body])
async function must(page, session, method, path, body) {
  const r = await api(page, session, method, path, body)
  if (r.status >= 300) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const B = '/merchant/branches/1/training'

// ---- the platform turns the writing help on (the stand-in), put back at the end
const admin = await open({ width: 1280, height: 900 })
await login(admin, 'admin')
const before = await must(admin, 'admin', 'GET', '/admin/training/settings')
await must(admin, 'admin', 'PUT', '/admin/training/settings', { ai_on: true, ai_model: 'stub', ai_day: 50 })

const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/work')
const cookMe = await must(cook, 'staff', 'GET', '/auth/me')

// ---- a manual of three steps
const tag = Date.now() % 100000
const title = '炸鸡做法卡 ' + tag
let m = await must(owner, 'staff', 'POST', `${B}/manuals`, { title, start: 'steps', category_id: null, template: 'none' })
const base = { title, category_id: null, all_branches: true, branches: [], see_all: true, rules: [], owner_id: m.owner_id }
m = await must(owner, 'staff', 'PUT', `${B}/manuals/${m.id}`, { ...base, rev: m.rev, steps: [
  { id: m.steps[0].id, title: '腌制', body: '鸡腿用盐和胡椒腌 30 分钟。', points: [`腌 30 分钟 ${tag}`] },
  { id: 0, title: '裹粉', body: '先蘸蛋液再裹粉，抖掉多余的粉。', points: [`先蛋液后裹粉 ${tag}`] },
  { id: 0, title: '油炸', body: '油温 170 度，炸 6 分钟。', points: [`油温 170 度 ${tag}`] },
] })
await must(owner, 'staff', 'POST', `${B}/manuals/${m.id}/publish`)
step('a manual of three steps')

// ---- 题库 → Excel 导入: read first, then three taken
await owner.goto(BASE + '/merchant/training?tab=exam&part=bank')
await owner.waitForSelector(tid('bank'))
await owner.click(tid('bank-import-open'))
await owner.waitForSelector(tid('bank-import'))
if (!(await owner.locator(tid('bank-template')).getAttribute('href')).includes('/bank/template')) throw new Error('the template link')
const rows = [
  ['章节', '题型', '题目', '选项A', '选项B', '选项C', '选项D', '选项E', '选项F', '答案', '解析', '只考不练'],
  [title, '判断', `鸡腿要腌 30 分钟 ${tag}`, '', '', '', '', '', '', '对', '腌够了才入味', ''],
  [title, '单选', `油温多少度 ${tag}`, '150 度', '170 度', '200 度', '', '', '', 'B', '', ''],
  [title, '多选', `裹粉前要做什么 ${tag}`, '蘸蛋液', '抖掉多余的粉', '冲水', '', '', '', 'AB', '', ''],
  [title, '填空', `写一个数 ${tag}`, '', '', '', '', '', '', '6', '', ''],
  [title, '判断', `鸡腿要腌 30 分钟 ${tag}`, '', '', '', '', '', '', '对', '', ''],
]
await owner.setInputFiles(tid('bank-import-file'), { name: 'questions.xlsx', mimeType: XLSX, buffer: sheet(rows) })
await owner.waitForSelector(tid('bank-import-sum'))
const got = await owner.locator(tid('bank-import-row')).evaluateAll(rs => rs.map(r => r.dataset.result))
if (got.filter(r => r === 'new').length !== 3 || got.filter(r => r === 'error').length !== 2) throw new Error('three new, two not: ' + got)
if (!/题型写/.test(await owner.locator(`${tid('bank-import-row')}[data-row="5"]`).innerText())) throw new Error('why row 5 cannot be taken')
await owner.screenshot({ path: `${SHOTS}/exam-bank-import.png` })
await owner.click('[data-act=import]')
await owner.waitForSelector(tid('bank-import-done'))
await owner.locator(tid('bank-import')).locator('.sheet-foot .btn').first().click()
await owner.locator(`.ox-cat[data-ch="${m.id}"]`).click()
await owner.waitForSelector(`${tid('bank-row')}[data-source="excel"]`)
if (await owner.locator(`${tid('bank-row')}[data-source="excel"]`).count() !== 3) throw new Error('three from Excel in the manual')
step('three questions imported from Excel (an unknown kind and one twice were not)')

// ---- AI 出题: drafts first, kept after a look
await owner.click(tid('bank-ai-open'))
await owner.waitForSelector(tid('bank-ai'))
await owner.locator(`${tid('bank-ai-manual')}[data-id="${m.id}"] input`).check()
await owner.screenshot({ path: `${SHOTS}/exam-bank-ai.png` })
await owner.click('[data-act=ai-go]')
await owner.waitForSelector(tid('bank-ai-done'))
if (!/出了 3 道/.test(await owner.locator(tid('bank-ai-done')).innerText())) throw new Error('three drafted')
await owner.locator(tid('bank-ai')).locator('.sheet-foot .btn').first().click()
await owner.waitForSelector('.ox-cat[data-ch="drafts"].on')
const drafts = owner.locator(`${tid('bank-row')}[data-source="ai"]`)
if (await drafts.count() < 3) throw new Error('the drafts listed')
await owner.screenshot({ path: `${SHOTS}/exam-bank-drafts.png` })
const p0 = await must(cook, 'staff', 'GET', '/work/practice')
if (p0.questions.some(q => q.text.startsWith('AI：') && q.text.includes(String(tag)))) throw new Error('drafts are not practised')
await drafts.first().click()
await owner.waitForSelector(tid('bank-editor'))
await owner.click('[data-act=keep]')
await owner.waitForSelector(`${tid('bank-note')}:has-text("收进题库 1 道")`)
await owner.click('[data-act=keep-all]')
await owner.waitForSelector(`${tid("bank-note")}:has-text("收进题库 2 道")`)
const bank = await must(owner, 'staff', 'GET', `${B}/bank`)
if (bank.drafts !== 0 || bank.questions.filter(q => q.chapter === m.id && q.source === 'ai').length !== 3) throw new Error('all three kept')
step('three AI drafts of the manual, one kept after a look, the rest at once')

// ---- an exam of the six; kitchen1 hands it in with nothing answered
const ex = await must(owner, 'staff', 'POST', `${B}/exams`, { title: '炸鸡考试 ' + tag, scope: [{ manual: m.id, n: 6 }], all_bank: false, questions: 6,
  minutes: 10, pass: 90, tries: 1, review: 'all', all_branches: true, branches: [], rules: [{ target: 'user', ref: String(cookMe.id) }],
  due_days: 7, due_date: null, valid_months: 12, learn_first: false })
await must(owner, 'staff', 'POST', `${B}/exams/${ex.id}/publish`)
const v = await must(cook, 'staff', 'POST', `/work/exams/${ex.id}/start?lang=zh`)
await must(cook, 'staff', 'POST', `/work/exam-tries/${v.id}/submit`)
step('kitchen1 handed in the exam of six with nothing answered')

// ---- 成绩: the exam's analysis, and the sheet
await owner.goto(BASE + '/merchant/training?tab=exam&part=scores')
await owner.waitForSelector(tid('exam-scores'))
await owner.click(`[data-act=analysis][data-exam="${ex.id}"]`)
await owner.waitForSelector(tid('exam-analysis'))
await owner.waitForSelector(tid('analysis-worst'))
if (await owner.locator(tid('analysis-worst')).count() !== 5) throw new Error('the five most wrong')
const worst = await owner.locator(tid('analysis-worst')).allInnerTexts()
if (!worst.every(w => w.includes('1 个人里错了 1 个') && w.includes(title))) throw new Error('each: 1 of 1 wrong, the manual: ' + worst)
if (!worst.some(w => /第 \d 步/.test(w))) throw new Error('an AI question tells its step')
await owner.screenshot({ path: `${SHOTS}/exam-analysis.png` })
const [dl] = await Promise.all([owner.waitForEvent('download'), owner.click(tid('scores-export'))])
if (!/\.xlsx$/.test(dl.suggestedFilename())) throw new Error('an Excel file: ' + dl.suggestedFilename())
await owner.locator(tid('analysis-worst')).filter({ hasText: '第' }).first().locator('[data-act=see-step]').click()
await owner.waitForURL(u => u.pathname === `/merchant/training/preview/${m.id}`)
step('the analysis: the five most wrong with the manual and its step; the scores as an Excel sheet')

await must(owner, 'staff', 'POST', `${B}/exams/${ex.id}/end`)
await must(admin, 'admin', 'PUT', '/admin/training/settings', { ai_on: before.ai_on, ai_model: before.ai_model, ai_day: before.ai_day })
await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('exams, Excel, AI and the analysis: all good')
})().catch(e => { console.error(e); process.exit(1) })
