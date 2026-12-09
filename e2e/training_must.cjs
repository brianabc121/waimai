// Musts and the store's table in a real browser (docs/TRAINING_DESIGN.md
// §6.3, §6.4, §8.1, third batch): the owner makes a manual a must for the
// cook within 3 days in the editor (a rule for new staff can only have days,
// and comes off again); the cook's "学习" carries the number and the must with
// its day, and a line when the shift starts; the owner's 学习进度 shows the
// cook has not started and reminds him, once a day; the cook learns it, the
// table says so, the cell opens his record, the manual view and the Excel
// come out.
// Usage: BASE_URL=http://localhost:8080 node e2e/training_must.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 1, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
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

// ---- a manual of two steps, written for the test
const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
let m = await must(owner, 'POST', `${B}/manuals`, { title: '收银交班 ' + Date.now() % 100000, start: 'steps', category_id: null, template: 'none' })
m = await must(owner, 'PUT', `${B}/manuals/${m.id}`, { title: m.title, category_id: null, rev: m.rev, all_branches: true, branches: [], see_all: true, rules: [], owner_id: m.owner_id,
  steps: [{ id: 0, title: '点钞', body: '先数大面额。' }, { id: 0, title: '填交班表', body: '写清楚差额。' }] })
const id = m.id

const cook = await open({ width: 390, height: 844 }, { permissions: ['geolocation'], geolocation: { latitude: 14.5547, longitude: 121.0244 } })
await login(cook, 'kitchen1', '/work')
const me = await must(cook, 'GET', '/auth/me')

// ---- the owner makes it a must for the cook in the editor
await owner.goto(BASE + `/merchant/training/edit/${id}`)
await owner.waitForSelector(tid('ed-must'))
const rows = owner.locator(`${tid('ed-must')} .tre-must`)
await owner.click(`${tid('ed-must')} [data-act=add-must]`)
await rows.first().locator('select[data-f=kind]').selectOption('user')
await rows.first().locator('select[data-f=ref]').selectOption(String(me.id))
await rows.first().locator('input[data-f=days]').fill('3')
// a rule for new staff has only days; it comes off again
await owner.click(`${tid('ed-must')} [data-act=add-must]`)
await rows.nth(1).locator('select[data-f=kind]').selectOption('new_hire')
if (await rows.nth(1).locator('select[data-f=due] option').count() !== 1) throw new Error('new staff learn it within days of joining, nothing else')
await rows.nth(1).locator('input[data-f=days]').waitFor()
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.screenshot({ path: `${SHOTS}/training-must-editor.png` })
await rows.nth(1).locator('[data-act=remove-must]').click()
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=ed-must] .tre-must').length === 1)
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
const saved = await must(owner, 'GET', `${B}/manuals/${id}`)
const rule = saved.rules.find(r => r.must)
if (saved.rules.filter(r => r.must).length !== 1 || rule.target !== 'user' || rule.ref !== String(me.id) || rule.due_days !== 3)
  throw new Error('one must, the cook within 3 days: ' + JSON.stringify(saved.rules))
await owner.click(tid('ed-publish'))
await owner.waitForSelector(`${tid('ed-status')}:has-text("已发布")`)
step('the editor makes it a must for kitchen1 within 3 days (a rule for new staff only takes days, and came off); published')

// ---- the cook: the number on 学习, the must with its day, the line on starting work
await cook.goto(BASE + '/work')
await cook.waitForSelector(`${tid('tab-learn')} em`)
const left = Number(await cook.locator(`${tid('tab-learn')} em`).innerText())
if (!(left >= 1)) throw new Error('学习 carries the number of musts')
const card = cook.locator(`${tid('shift')}`)
if (await card.count()) {
  if ((await card.getAttribute('data-on')) === 'true') { await card.locator('[data-act=shift]').click(); await cook.waitForSelector(`${tid('shift')}[data-on=false]`) }
  await card.locator('[data-act=shift]').click()
  await cook.waitForSelector(`${tid('shift')}[data-on=true]`)
  await cook.waitForSelector(tid('must-banner'))
  if (!(await cook.locator(tid('must-banner')).innerText()).includes(`你有 ${left} 份必学`)) throw new Error('the line says how many')
  await cook.screenshot({ path: `${SHOTS}/training-must-banner.png` })
  await cook.locator(`${tid('must-banner')} .grow`).click()
  await cook.locator(`${tid('shift')}`).waitFor({ state: 'hidden' })
  step(`starting the shift shows 你有 ${left} 份必学 on top; tapping it opens 学习`)
} else {
  await cook.click(tid('tab-learn'))
}
await cook.waitForSelector(tid('my-learning'))
const item = cook.locator(`${tid('learning-must')}[data-id="${id}"]`)
await item.waitFor()
if (!/前学完/.test(await item.locator('.trl-due').innerText())) throw new Error('the must shows its day')
await cook.screenshot({ path: `${SHOTS}/training-must-learn.png` })
step(`kitchen1's 学习 shows ${left} and the must, with the day to learn it by`)

// ---- the owner's table: not started; remind him once a day
await owner.goto(BASE + '/merchant/training?tab=progress')
await owner.waitForSelector(tid('training-progress'))
const cell = owner.locator(`${tid('progress-row')}[data-user="${me.id}"] .trp-cell[data-col="${id}"]`)
await cell.waitFor()
if ((await cell.getAttribute('data-state')) !== 'new') throw new Error('the cook has not started: ' + await cell.getAttribute('data-state'))
const head = owner.locator(`.trp-col[data-col="${id}"]`)
await head.locator('[data-act=nudge]').click()
await owner.waitForSelector(`${tid('progress-note')}:has-text("提醒了 1 人")`)
await owner.waitForSelector(`.trp-col[data-col="${id}"] [data-act=nudge]:disabled`)
const again = await api(owner, 'POST', `${B}/manuals/${id}/nudge`)
if (again.status !== 409) throw new Error('a second reminder the same day is refused: ' + again.status)
await owner.screenshot({ path: `${SHOTS}/training-progress.png` })
step('学习进度 shows kitchen1 has not started; 提醒没学完的人 reminds one person, and not twice a day')

// ---- the cook learns it
await item.click()
await cook.waitForSelector(`${tid('manual-reader')} .trd-step[data-step="1"]`)
await cook.click('[data-act=next]')
await cook.waitForSelector('.trd-step[data-step="2"]')
await cook.waitForTimeout(400)
await cook.click('[data-act=done]')
await cook.waitForSelector(tid('learned'))
// back on the workbench the page comes before its shelf (an empty list has
// no must either): wait for the shelf, then for 学习's number to settle
const shelfBack = cook.waitForResponse(r => r.url().includes('/api/v1/work/training?') && r.request().method() === 'GET')
await cook.click('[data-act=back]')
await shelfBack
await cook.waitForSelector(tid('my-learning'))
await cook.waitForSelector(`${tid('learning-must')}[data-id="${id}"]`, { state: 'detached' })
await cook.waitForFunction(n => { const e = document.querySelector('[data-testid=tab-learn] em'); return (e ? Number(e.textContent) : 0) === n }, left - 1, { timeout: 10000 }).catch(() => {})
const after = await cook.locator(`${tid('tab-learn')} em`).count() ? Number(await cook.locator(`${tid('tab-learn')} em`).innerText()) : 0
if (after !== left - 1) throw new Error(`one must fewer: ${left} → ${after}`)
step('kitchen1 learns it: off the musts, 学习 counts one fewer')

// ---- the table says so; his record; by manual; the Excel
await owner.reload()
await cell.waitFor()
if ((await cell.getAttribute('data-state')) !== 'done') throw new Error('learned: ' + await cell.getAttribute('data-state'))
await cell.locator('button').click()
await owner.waitForSelector(tid('detail-view'))
await owner.screenshot({ path: `${SHOTS}/training-progress-detail.png` })
await owner.click(`${tid('progress-detail')} .sheet-foot button`)
await owner.click('[data-view=manual]')
const byManual = owner.locator(`${tid('progress-manual')}[data-col="${id}"]`)
await byManual.waitFor()
if (!/100%/.test(await byManual.innerText())) throw new Error('the one person who must learn it did: ' + await byManual.innerText())
const href = await owner.getAttribute(tid('progress-export'), 'href')
const xlsx = await owner.request.get(BASE + href)
if (xlsx.status() !== 200 || !/spreadsheet/.test(xlsx.headers()['content-type'] ?? '')) throw new Error('the Excel: ' + xlsx.status())
step('the table says learned, the cell opens his record day by day, 按手册 shows 100%, and the Excel comes out')

// leave the cook off shift, as he was
if (await cook.locator(tid('tab-tasks')).count()) {
  await cook.click(tid('tab-tasks'))
  const c = cook.locator(tid('shift'))
  if (await c.count() && (await c.getAttribute('data-on')) === 'true') { await c.locator('[data-act=shift]').click(); await cook.waitForSelector(`${tid('shift')}[data-on=false]`) }
}
// and the manual off, so that the next run starts with one must fewer
await must(owner, 'POST', `${B}/manuals/${id}/off`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('training_must: all good')
})().catch(e => { console.error(e); process.exit(1) })
