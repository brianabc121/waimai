// The writing help and the platform's templates in a real browser
// (docs/TRAINING_DESIGN.md §14, §15, fifth batch): the platform turns the
// writing help on (with the stand-in model) and writes a template for the
// Philippines; owner1 begins a manual from 洗手和个人卫生, which opens as a
// draft of its own; in another manual, AI turns pasted words into steps and
// writes quiz questions with their answers; the platform's page shows the
// template copied, the merchant's space, and more space given on the
// merchant's page.
// Usage: BASE_URL=http://localhost:8080 node e2e/training_platform.cjs   (needs seed data)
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
async function login(page, user) {
  const admin = /^admin/.test(user)
  await page.goto(BASE + (admin ? '/admin/login' : '/login'))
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

const admin = await open({ width: 1440, height: 960 })
await login(admin, 'admin')
const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const before = await must(admin, 'admin', 'GET', '/admin/training/settings')

// ---- the platform: the writing help on, with the stand-in model
await admin.goto(BASE + '/admin/training')
await admin.waitForSelector(tid('trn-templates'))
for (const title of ['洗手和个人卫生', '食品安全和保存温度', '过敏原', '顾客投诉怎么处理']) await admin.waitForSelector(`${tid('trn-templates')} tr[data-tpl="${title}"]`)
await admin.click(tid('trn-ai-edit'))
await admin.check(`${tid('trn-ai-form')} input[type=checkbox]`)
await admin.fill(tid('trn-ai-model'), 'stub')
await admin.fill(tid('trn-ai-day'), '5')
await admin.click(tid('trn-ai-save'))
await admin.waitForSelector(`${tid('trn-ai-state')}:has-text("stub · 每商户每天 5 次")`)
step('the platform turns the writing help on: stub, 5 a merchant a day')

// ---- the platform writes a template for the Philippines
const tplTitle = '收货验收 ' + Date.now() % 100000
await admin.click(tid('trn-tpl-new'))
const f = admin.locator(tid('trn-tpl-form'))
await f.locator('[data-f=title]').fill(tplTitle)
await f.locator('[data-f=icon]').fill('📦')
await f.locator('[data-f=summary]').fill('供应商送货时怎么验收')
await f.locator('[data-f=countries]').fill('ph')
await f.locator('[data-f=status]').selectOption('published')
await f.locator('[data-step="1"] [data-f=step-title]').fill('看温度')
await f.locator('[data-step="1"] [data-f=step-body]').fill('冷藏货 5°C 以下，冷冻货 -18°C 以下，超出就拒收。')
await f.locator('[data-step="1"] [data-f=step-points]').fill('量中心温度\n写进收货记录')
await f.locator('[data-act=add-step]').click()
await f.locator('[data-step="2"] [data-f=step-title]').fill('看日期和包装')
await admin.screenshot({ path: `${SHOTS}/training-admin-template.png` })
await admin.click(tid('trn-tpl-save'))
await admin.waitForSelector(`${tid('trn-templates')} tr[data-tpl="${tplTitle}"]:has-text("菲律宾")`)
await admin.screenshot({ path: `${SHOTS}/training-admin.png` })
step('a template for the Philippines, published')

// ---- owner1 begins a manual from 洗手和个人卫生
await owner.goto(BASE + '/merchant/training')
await owner.click(tid('training-new'))
await owner.click('[data-start=platform]')
await owner.waitForSelector(`${tid('new-platform')} .trn-ptpl:has-text("洗手和个人卫生")`)
const tpls = await must(owner, 'staff', 'GET', `${B}/templates`)
const wash = tpls.templates.find(x => x.title === '洗手和个人卫生')
const mine = tpls.templates.find(x => x.title === tplTitle)
if (!wash || wash.steps.length !== 5) throw new Error('洗手和个人卫生 has its 5 steps: ' + JSON.stringify(wash))
const country = (await must(admin, 'admin', 'GET', '/admin/merchants/1')).branches.find(b => b.id === 1)?.country_code
if ((country === 'PH') !== !!mine) throw new Error(`the template for the Philippines is offered only there (store 1: ${country})`)
await owner.screenshot({ path: `${SHOTS}/training-platform-pick.png` })
await owner.click(`${tid('new-platform')} [data-tpl="${wash.id}"]`)
await owner.click(tid('new-go'))
await owner.waitForURL(/\/merchant\/training\/edit\/\d+/)
await owner.waitForSelector(`${tid('ed-steps')} [data-step="5"]`)
const copyId = Number(owner.url().match(/edit\/(\d+)/)[1])
const copy = await must(owner, 'staff', 'GET', `${B}/manuals/${copyId}`)
if (copy.status !== 'draft' || copy.title !== '洗手和个人卫生' || copy.steps[1].title !== '洗手六步' || copy.steps[1].timer !== 20) {
  throw new Error('the copy: ' + JSON.stringify(copy).slice(0, 300))
}
step('用平台模板: 洗手和个人卫生 opens as owner1’s own draft of 5 steps')

// ---- AI turns pasted words into steps
const m = await must(owner, 'staff', 'POST', `${B}/manuals`, { title: '煎蛋 ' + Date.now() % 100000, start: 'steps', category_id: null, template: 'none' })
await owner.goto(BASE + `/merchant/training/edit/${m.id}`)
await owner.waitForSelector(tid('ed-steps'))
// 5 a day; an earlier run on the same day (the database's date) used some
const left0 = (await must(owner, 'staff', 'GET', `${B}/manuals/${m.id}`)).ai.left
if (left0 < 2) throw new Error(`only ${left0} AI asks left today: run it on a fresh database or tomorrow`)
await owner.click('[data-act=ai-steps]')
await owner.waitForSelector(tid('ai-sheet'))
await owner.waitForSelector(`${tid('ai-left')}:has-text("${left0}")`)
await owner.fill(tid('ai-text'), '打两个鸡蛋，加盐搅匀。\n锅里放油，小火煎 2 分钟。\n翻面再煎一会儿，出锅装盘。')
await owner.click(tid('ai-go'))
await owner.waitForSelector(`${tid('ai-got')} li >> nth=2`)
await owner.screenshot({ path: `${SHOTS}/training-ai-steps.png` })
await owner.click(tid('ai-add'))
await owner.waitForSelector(`${tid('ed-note')}:has-text("加了 3 步")`)
if (await owner.locator(`${tid('ed-steps')} li`).count() !== 3) throw new Error('the drafts take the empty first step’s place')
await owner.waitForSelector(`${tid('ed-steps')} [data-step="2"]:has-text("锅里放油")`)
step('AI 整理成步骤: three steps from the words, in place of the empty one')

// ---- and writes the quiz
await owner.click('[data-act=ai-quiz]')
await owner.waitForSelector(tid('ed-quiz'))
await owner.waitForSelector(`${tid('ed-note')}:has-text("AI 出了")`)
const qn = await owner.locator(tid('ed-question')).count()
if (qn < 3) throw new Error('questions written: ' + qn)
if ((await owner.inputValue(`${tid('ed-question')}[data-q="1"] textarea[data-f=text]`)) !== '第一步是什么？') throw new Error('the first question')
await owner.screenshot({ path: `${SHOTS}/training-ai-quiz.png` })
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
const saved = await must(owner, 'staff', 'GET', `${B}/manuals/${m.id}`)
if (!saved.quiz || saved.quiz.questions.length !== qn || saved.ai.left !== left0 - 2) throw new Error('saved with the quiz, two asks fewer left: ' + JSON.stringify({ q: saved.quiz, ai: saved.ai }))
await owner.click(tid('ed-publish'))
await owner.waitForSelector(`${tid('ed-note')}:has-text("已发布")`)
step('AI 出小测题: questions with their answers, saved; it publishes')

// ---- the platform's page: the copy counted, the space, more space on the merchant's page
await admin.reload()
await admin.waitForSelector(`${tid('trn-templates')} tr[data-tpl="洗手和个人卫生"]`)
const copies = Number(await admin.locator(`${tid('trn-templates')} tr[data-tpl="洗手和个人卫生"] [data-f=copies]`).innerText())
if (copies < 1) throw new Error('the copy is counted')
// the seed's first merchant owns store 1
const merchant = 1
if (!(await must(admin, 'admin', 'GET', `/admin/merchants/${merchant}`)).branches.some(b => b.id === 1)) throw new Error('merchant 1 owns store 1')
await admin.goto(BASE + `/admin/merchants/${merchant}`)
await admin.waitForSelector(tid('merchant-training'))
await admin.click(`${tid('merchant-training')} [data-act=more-space]`)
await admin.fill(`${tid('merchant-quota')} input`, '30')
await admin.click(`${tid('merchant-quota')} button.primary`)
await admin.waitForSelector(`${tid('merchant-training')} [data-f=space]:has-text("30 GB")`)
await admin.screenshot({ path: `${SHOTS}/training-admin-merchant.png` })
const lib = await must(owner, 'staff', 'GET', B)
if (lib.usage.quota !== 30 * (1 << 30)) throw new Error('the merchant’s space: ' + JSON.stringify(lib.usage))
step('the template copied is counted; 30 GB given on the merchant’s page, the store sees it')

// leave it as it was
await must(admin, 'admin', 'PUT', `/admin/training/quota/${merchant}`, { gb: null })
await must(admin, 'admin', 'PUT', '/admin/training/settings', { ai_on: before.ai_on, ai_model: before.ai_model, ai_day: before.ai_day })
if (mine) await must(admin, 'admin', 'DELETE', `/admin/training/templates/${mine.id}`)
else {
  const all = (await must(admin, 'admin', 'GET', '/admin/training/templates')).templates
  const t = all.find(x => x.title === tplTitle)
  if (t) await must(admin, 'admin', 'DELETE', `/admin/training/templates/${t.id}`)
}
for (const id of [copyId, m.id]) {
  await must(owner, 'staff', 'POST', `${B}/manuals/${id}/off`).catch(() => null)
  await must(owner, 'staff', 'DELETE', `${B}/manuals/${id}`).catch(() => null)
}

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('training_platform: all good')
})().catch(e => { console.error(e); process.exit(1) })
