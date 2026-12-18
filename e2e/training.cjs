// Training manuals in a real browser (docs/TRAINING_DESIGN.md, first batch):
// the owner writes a manual step by step (a picture, key points, a timer), a
// video is turned and taken off again, a PDF becomes one step a page, it is
// published; the cook finds it under "学习" on the workbench, reads it with
// the watermark and learns it; the order taker sees only "我的学习"; the
// owner reads who looked at it and switches it off.
// Usage: BASE_URL=http://localhost:8080 node e2e/training.cjs   (needs seed data,
// a running media process with ffmpeg and poppler)
const { chromium } = require('playwright')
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
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`

// files to upload: a picture and a short video made by ffmpeg, a two-page PDF written here
const dir = tmpdir()
let picture = { name: 'dot.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64') }
let video = null
try {
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'lavfi', '-i', 'testsrc=size=640x360:rate=1', '-frames:v', '1', join(dir, 'trn.png')])
  picture = { name: '成品.png', mimeType: 'image/png', buffer: readFileSync(join(dir, 'trn.png')) }
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'lavfi', '-i', 'testsrc=size=320x240:rate=15', '-t', '2', '-pix_fmt', 'yuv420p', join(dir, 'trn.mp4')])
  video = { name: '示范.mp4', mimeType: 'video/mp4', buffer: readFileSync(join(dir, 'trn.mp4')) }
} catch { /* no ffmpeg here: a tiny picture, and no video */ }
function pdf(pages) {
  const objs = ['<< /Type /Catalog /Pages 2 0 R >>', `<< /Type /Pages /Kids [${pages.map((_, i) => `${3 + i * 2} 0 R`).join(' ')}] /Count ${pages.length} >>`]
  const font = 3 + pages.length * 2
  pages.forEach((text, i) => {
    const content = `BT /F1 40 Tf 72 680 Td (${text}) Tj ET`
    objs.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 ${font} 0 R >> >> /Contents ${4 + i * 2} 0 R >>`)
    objs.push(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`)
  })
  objs.push('<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>')
  let out = '%PDF-1.4\n'
  const offs = []
  objs.forEach((o, i) => { offs.push(out.length); out += `${i + 1} 0 obj\n${o}\nendobj\n` })
  const xref = out.length
  out += `xref\n0 ${objs.length + 1}\n0000000000 65535 f \n` + offs.map(o => String(o).padStart(10, '0') + ' 00000 n \n').join('')
  out += `trailer\n<< /Size ${objs.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`
  return { name: '员工守则.pdf', mimeType: 'application/pdf', buffer: Buffer.from(out, 'latin1') }
}

// ---- the owner writes a manual
const owner = await open({ width: 1440, height: 960 })
await login(owner, 'owner1')
// 员工 starts folded: its arrow shows the pages under it
await owner.waitForSelector(tid('nav-staff-fold'))
if (!(await owner.locator(tid('nav-training')).isVisible())) await owner.click(tid('nav-staff-fold'))
await owner.click(tid('nav-training'))
await owner.waitForSelector(tid('training-page'))
await owner.waitForSelector('.ox-cat[data-cat=trash]')
if (await owner.locator('.ox-rail .ox-cat').count() < 9) throw new Error('a new library starts with its seven shelves')
step('owner opens 员工 → 培训手册: the library with its shelves')

await owner.click(tid('training-new'))
await owner.fill(tid('new-title'), '珍珠奶茶做法 ' + Date.now() % 100000)
const title = await owner.inputValue(tid('new-title'))
await owner.selectOption(tid('new-cat'), { label: '岗位操作' })
await owner.click('.trn-start[data-start=steps]')
await owner.click(tid('new-go'))
await owner.waitForSelector(tid('manual-editor'))
const id = Number(await owner.getAttribute(tid('manual-editor'), 'data-id'))
step('a new manual, written step by step, opens in the editor')

await owner.fill(tid('ed-step-title'), '煮珍珠')
await owner.fill(tid('ed-step-body'), '水开后下珍珠，中火煮。')
await owner.click('[data-act=add-point]')
await owner.fill(tid('ed-point'), '水要完全开了再下')
await owner.fill(tid('ed-timer-min'), '1')
await owner.fill(tid('ed-timer-sec'), '30')
await owner.setInputFiles(tid('ed-pic'), picture)
await owner.waitForSelector(tid('ed-img'))
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.click('[data-act=add-step]')
await owner.fill(tid('ed-step-title'), '摇杯 15 下')
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
step('step 1 with a picture, a key point and a 1:30 timer; step 2 added; saved by itself')

if (video) {
  await owner.setInputFiles(tid('ed-video'), video)
  await owner.waitForSelector(tid('ed-processing'))
  await owner.waitForSelector(`${tid('ed-step')} video`, { timeout: 90000 })
  await owner.click(`${tid('ed-step')} [data-act=remove-media]`)
  await owner.waitForSelector(tid('ed-pic'), { state: 'attached' })
  step('a video is turned into 720p by the media process, then taken off the step')
}

await owner.locator('[data-act=add-doc] input[type=file]').setInputFiles(pdf(['Page one', 'Page two']))
await owner.waitForFunction(() => document.querySelectorAll('.tre-list li').length === 3)
await owner.waitForFunction(() => document.querySelectorAll('.tre-list li').length === 4 && !document.querySelector('.tre-list .busy'), null, { timeout: 90000 })
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
step('a PDF after step 2 becomes two steps, one a page')

await owner.click('.tre-list li[data-step="3"]')
await owner.fill(tid('ed-step-title'), '员工守则第一页')
await owner.waitForSelector(`${tid('ed-saved')}[data-state=saved]`)
await owner.screenshot({ path: `${SHOTS}/training-editor.png` })
await owner.click(tid('ed-publish'))
await owner.waitForSelector(`${tid('ed-status')}:has-text("已发布")`)
step('published')

// ---- the cook reads it on the workbench
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '/work')
await cook.waitForSelector(tid('tab-learn'))
await cook.click(tid('tab-learn'))
await cook.waitForSelector(tid('my-learning'))
const item = cook.locator(`.trl-item[data-id="${id}"]`)
await item.waitFor()
if ((await item.getAttribute('data-state')) !== 'new') throw new Error('the cook has not read it yet')
await cook.screenshot({ path: `${SHOTS}/training-learn.png` })
await item.click()
await cook.waitForSelector(`${tid('manual-reader')} .trd-step[data-step="1"]`)
await cook.waitForSelector(tid('watermark'))
await cook.waitForSelector(tid('reader-img'))
if (!(await cook.locator('.trd-points li').first().innerText()).includes('水要完全开了')) throw new Error('the key point shows')
await cook.click('[data-act=timer]')
await cook.waitForSelector('.trd-timer.run')
await cook.screenshot({ path: `${SHOTS}/training-reader.png` })
for (let i = 2; i <= 4; i++) {
  await cook.click('[data-act=next]')
  await cook.waitForSelector(`.trd-step[data-step="${i}"]`)
}
await cook.waitForSelector(`.trd-step[data-step="4"] ${tid('reader-img')}`)
await cook.waitForTimeout(400)
await cook.click('[data-act=done]')
await cook.waitForSelector(tid('learned'))
step('kitchen1 finds it under 学习, reads the four steps with the watermark and the timer, and learns it')

await cook.click('[data-act=back]')
await cook.waitForSelector(`.trl-item[data-id="${id}"][data-state=done]`)
step('back on the list it says 学会了')

// ---- the order taker may read, not write
const cashier = await open({ width: 1280, height: 860 })
await login(cashier, 'cashier1')
await cashier.goto(BASE + '/merchant/training')
await cashier.waitForSelector(tid('my-learning'))
if (await cashier.locator(tid('training-tab-lib')).count()) throw new Error('an order taker does not manage manuals')
if (await cashier.locator(tid('training-new')).count()) throw new Error('an order taker does not write manuals')
await cashier.click(`.trl-item[data-id="${id}"]`)
await cashier.waitForURL(u => u.pathname === `/merchant/training/read/${id}`)
await cashier.waitForSelector('.trd.office .trd-list')
const edit = await api(cashier, 'GET', `/merchant/branches/1/training/manuals/${id}`)
if (edit.status !== 403) throw new Error(`an order taker opened the editor's copy: ${edit.status}`)
step('cashier1 sees only 我的学习, reads it on the computer layout, and cannot open it for writing')

// ---- the owner sees who read it, then switches it off
await owner.goto(BASE + '/merchant/training')
const row = owner.locator(`${tid('training-row')}[data-id="${id}"]`)
await row.waitFor()
if (!(await row.innerText()).includes(title)) throw new Error('the row shows the title')
await row.locator('[data-act=views]').click()
await owner.waitForSelector(tid('view-row'))
await owner.screenshot({ path: `${SHOTS}/training-views.png` })
await owner.keyboard.press('Escape')
await owner.click(`${tid('views-sheet')} .sheet-foot button`)
await owner.screenshot({ path: `${SHOTS}/training-library.png` })
await row.locator('[data-act=off]').click()
await owner.waitForSelector(`${tid('training-row')}[data-id="${id}"][data-status=off]`)
const shelf = await api(cook, 'GET', '/work/training')
if (shelf.body.manuals.some(m => m.id === id)) throw new Error('a manual switched off is still on the cook\'s list')
step('the owner reads the views, switches it off, and the cook no longer has it')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('training: all good')
})().catch(e => { console.error(e); process.exit(1) })
