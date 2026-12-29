// Manuals on goods in a real browser (docs/TRAINING_DESIGN.md §7, second
// batch): the owner begins a recipe card from a good's form, fills its
// ingredient table and a right / wrong pair, publishes it; the goods page
// shows the book and filters by it, and makes empty recipe cards for several
// goods at once; a customer orders the good, and the cook opens the card from
// the task on the workbench, the kitchen screen opens it in big type.
// Usage: BASE_URL=http://localhost:8080 node e2e/training_items.cjs   (needs seed data)
const { chromium } = require('playwright')
const { customerLogin, ksTurnTo } = require('./lib.cjs')
const { mkdirSync, readFileSync } = require('node:fs')
const { execFileSync } = require('node:child_process')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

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

// two pictures: the right way and the wrong one
const dir = tmpdir()
let right = { name: '对.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64') }
let wrong = { ...right, name: '错.png' }
let video = null
try {
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'lavfi', '-i', 'color=c=green:size=320x240', '-frames:v', '1', join(dir, 'trn-right.png')])
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'lavfi', '-i', 'color=c=red:size=320x240', '-frames:v', '1', join(dir, 'trn-wrong.png')])
  right = { name: '对.png', mimeType: 'image/png', buffer: readFileSync(join(dir, 'trn-right.png')) }
  wrong = { name: '错.png', mimeType: 'image/png', buffer: readFileSync(join(dir, 'trn-wrong.png')) }
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'lavfi', '-i', 'testsrc=size=320x240:rate=15', '-t', '4', '-pix_fmt', 'yuv420p', join(dir, 'trn-4s.mp4')])
  video = { name: '炸地瓜条.mp4', mimeType: 'video/mp4', buffer: readFileSync(join(dir, 'trn-4s.mp4')) }
} catch { /* no ffmpeg here: tiny pictures */ }

const GOOD = '无盐地瓜条'
const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
const menu = await must(owner, 'GET', '/merchant/branches/1/menu')
const goods = menu.categories.flatMap(c => c.items.map(i => ({ ...i, cat: c.name })))
const good = goods.find(i => i.name === GOOD)
if (!good) throw new Error(`the seed has ${GOOD}`)
const inCat = (page) => page.click(`[data-testid="cat-${good.cat}"]`)   // the good's shelf, so paging never hides it
// a run before this one left its manuals on the good: take them off
await must(owner, 'PUT', `/merchant/branches/1/training/items/${good.id}`, { manuals: [] })

// ---- the owner begins a recipe card from the good's form
await owner.goto(BASE + '/merchant/menu')
await inCat(owner)
const row = owner.locator(tid('item-row-' + good.id))
await row.waitFor()
if (await row.locator(tid('item-books')).count()) throw new Error('no manual on the good yet')
await row.locator('.op.red').click()
await owner.click(tid('item-tab-operations'))
await owner.waitForSelector(`${tid('item-form')} ${tid('item-training')}`)
await owner.click(`${tid('item-training')} [data-act=new-card]`)
await owner.waitForSelector(`${tid('item-training')} .itr-row.fresh`)
await owner.screenshot({ path: `${SHOTS}/training-item-form.png` })
const linked = await must(owner, 'GET', `/merchant/branches/1/training/items/${good.id}`)
if (linked.manuals.length !== 1 || linked.manuals[0].template !== 'recipe') throw new Error('a recipe card on the good: ' + JSON.stringify(linked.manuals))
const id = linked.manuals[0].id
step(`the good's form makes a recipe card for ${GOOD} and hangs it on the good`)

await owner.goto(BASE + `/merchant/training/edit/${id}`)
await owner.waitForSelector(tid('manual-editor'))
await owner.waitForFunction(() => document.querySelectorAll('.tre-list li').length === 5)
if ((await owner.inputValue(tid('ed-step-title'))) !== '成品') throw new Error('a recipe card starts with the finished good')
await owner.locator(`${tid('ed-goods')}:has-text("${GOOD}")`).waitFor()
await owner.click('.tre-list li[data-step="2"]')
await owner.waitForSelector(tid('ed-row-name'))
if ((await owner.inputValue(tid('ed-step-title'))) !== '用料') throw new Error('then the ingredients')
await owner.locator(tid('ed-row-name')).first().fill('地瓜条')
await owner.locator(tid('ed-row-qty')).first().fill('200 克')
await owner.locator(tid('ed-row-name')).nth(1).fill('海盐')
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
step('the template gave five steps; the ingredient table is filled in')

await owner.click('.tre-list li[data-step="4"]')
if ((await owner.inputValue(tid('ed-step-title'))) !== '常见错误') throw new Error('step 4 is the common mistakes')
await owner.click('[data-act=add-pair]')
await owner.waitForSelector(tid('ed-pairing'))
await owner.setInputFiles(tid('ed-pair-right'), right)
await owner.waitForFunction(() => !document.querySelector('.tre-list .busy'))
await owner.setInputFiles(tid('ed-pair-wrong'), wrong)
await owner.waitForSelector(`.tre-phone ${tid('step-pair')}`)
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.screenshot({ path: `${SHOTS}/training-item-editor.png` })

if (video) {
  // one take of the whole thing, split into two steps where the second action starts
  await owner.click('.tre-list li[data-step="3"]')
  await owner.setInputFiles(tid('ed-video'), video)
  await owner.waitForSelector(`${tid('ed-step')} video`, { timeout: 90000 })
  await owner.waitForSelector(tid('ed-clip'))
  await owner.$eval(`${tid('ed-step')} video`, v => new Promise(ok => { v.addEventListener('seeked', ok, { once: true }); v.currentTime = 2 }))
  await owner.click('[data-act=split]')
  await owner.waitForFunction(() => document.querySelectorAll('.tre-list li').length === 6)
  await owner.waitForSelector(`${tid('ed-clip')}:has-text("0:02–0:04")`)
  await owner.click('.tre-list li[data-step="3"]')
  await owner.waitForSelector(`${tid('ed-clip')}:has-text("0:00–0:02")`)
  await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
  const parts = (await must(owner, 'GET', `/merchant/branches/1/training/manuals/${id}`)).steps.filter(s => s.media?.kind === 'video')
  if (parts.length !== 2 || parts[0].media.file !== parts[1].media.file || parts[0].media.to !== 2000 || parts[1].media.from !== 2000)
    throw new Error('one video in two parts: ' + JSON.stringify(parts.map(s => s.media)))
  step('a 4-second video split at 0:02: two steps play their own part of one file')
}
await owner.click(tid('ed-publish'))
// published on a good for the first time: a must for those who make it, within a week (Q7)
await owner.waitForSelector(tid('publish-sheet'))
if (!(await owner.isChecked(tid('publish-auto')))) throw new Error('the must for those who make the good is on by default')
await owner.click(tid('publish-go'))
await owner.waitForSelector(`${tid('ed-status')}:has-text("已发布")`)
const musts = (await must(owner, 'GET', `/merchant/branches/1/training/manuals/${id}`)).rules.filter(r => r.must)
if (!musts.length || musts.some(r => r.due_days !== 7 || !['post', 'all'].includes(r.target))) throw new Error('a must within 7 days: ' + JSON.stringify(musts))
step('a right / wrong pair on the common mistakes; published, a must for those who make it within 7 days')

// ---- the goods page: the book, the filter, recipe cards for several goods
await owner.goto(BASE + '/merchant/menu')
await inCat(owner)
await row.locator(tid('item-books')).waitFor()
await owner.selectOption(tid('menu-manuals'), 'none')
await row.waitFor({ state: 'detached' })
await owner.selectOption(tid('menu-manuals'), 'has')
await row.waitFor()
await owner.selectOption(tid('menu-manuals'), '')
const other = goods.find(i => i.id !== good.id && i.cat === good.cat && i.kind !== 'service')
await owner.locator(`${tid('item-row-' + other.id)} input[type=checkbox]`).check()
await owner.click(`${tid('menu-bulk')} [data-act=bulk-recipes]`)
await owner.waitForSelector(tid('menu-trn-note'))
const made = await must(owner, 'GET', `/merchant/branches/1/training/items/${other.id}`)
if (!made.manuals.length) throw new Error('the bulk recipe card is on the other good')
await owner.screenshot({ path: `${SHOTS}/training-item-menu.png` })
step('the goods page shows the book, filters by it, and makes empty recipe cards in bulk')

// ---- a customer orders the good
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click(`.item:has-text("${GOOD}") .stepper button.fill`)
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.fill('input[autocomplete=name]', '何先生')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
const no = (await cust.locator(tid('order-no')).innerText()).trim()
const o = (await must(owner, 'GET', '/merchant/branches/1/orders?scope=active')).orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]
await must(owner, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
step(`order ${no} with ${GOOD} placed and accepted`)

// ---- the cook opens the card from the task
const cook = await open({ width: 390, height: 844 })
await login(cook, 'zhang1', '/work')
const task = cook.locator(`[data-task="${GOOD}"]:has-text("${no}")`)
await task.waitFor()
await task.locator('[data-act=how-to]').click()
const card = cook.locator(`${tid('recipe-card')}[data-item="${good.id}"]`)
await card.locator(tid('step-table')).waitFor()
const table = await card.locator(tid('step-table')).innerText()
if (!table.includes('地瓜条') || !table.includes('200 克') || !table.includes('海盐')) throw new Error('the card shows the ingredients: ' + table)
await card.locator(tid('card-steps')).waitFor()
await cook.screenshot({ path: `${SHOTS}/training-item-card.png` })
await card.locator('[data-act=open-manual]').click()
await cook.waitForURL(u => u.pathname === `/work/training/${id}`)
await cook.waitForSelector(`${tid('manual-reader')} .trd-step[data-step="1"]`)
step('zhang1 taps 做法 on the task: the card shows the ingredients and opens the whole manual')

// ---- the kitchen screen
const screen = await open({ width: 1366, height: 900 })
await login(screen, 'kitchen1', '/work')
await screen.goto(BASE + '/kitchen')
const order = screen.locator(`[data-testid=ks-ticket][data-no="${no}"]`)
await ksTurnTo(screen, order)
await order.locator('[data-act=line-more]').first().click()   // the line's menu: 看做法
await screen.click('[data-testid=ks-menu] [data-act=how-to]')
await screen.waitForSelector(`${tid('recipe-card')}.big ${tid('step-table')}`)
await screen.screenshot({ path: `${SHOTS}/training-item-kitchen.png` })
await screen.keyboard.press('Escape')
await screen.waitForSelector(tid('recipe-card'), { state: 'detached' })
step('the kitchen screen opens the card in big type and Esc closes it')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('training_items: all good')
})().catch(e => { console.error(e); process.exit(1) })
