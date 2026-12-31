// The daily checklists in a real browser (docs/CHECKLIST_DESIGN.md): the owner
// gives a cook an other post on the staff page and writes a checklist for it;
// the cook does it on the workbench (a tick, a photo, a line); the owner sees
// it on "today". An order taker with no post and a checklist sent to order
// takers uses the workbench for it alone.
// Usage: BASE_URL=http://localhost:8080 node e2e/checklist.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }

// a time keeps the name it was made with: a new name each run, so that an
// earlier run's times (kept, they were done) are not taken for this one's
const tag = String(Date.now()).slice(-5)
const NAME = `E2E 开店检查 ${tag}`, DESK = `E2E 交班检查 ${tag}`, POST = 'E2E 保洁'
const base = '/merchant/branches/1'

// ---- owner: start from a clean slate, so the script can run again ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
for (const c of (await api(owner, 'GET', `${base}/checklists`)).body.lists) {
  if (!c.name.startsWith('E2E')) continue
  const d = await api(owner, 'DELETE', `${base}/checklists/${c.id}`)
  if (d.status !== 204 && d.status !== 200) await api(owner, 'PUT', `${base}/checklists/${c.id}`, { ...c, name: 'old ' + c.name, status: 'off' })
}
for (const p of (await api(owner, 'GET', `${base}/post-names`)).body.posts) if (p.name === POST) await api(owner, 'DELETE', `${base}/post-names/${p.id}`)
step('clean slate')

// ---- the staff page: an other post, named right in the drawer ----
await owner.goto(BASE + '/merchant/staff')
await owner.click('[data-staff=kitchen1] button.op')
await owner.click('[data-testid=custom-new]')
await owner.fill('[data-testid=custom-name]', POST)
await owner.click('[data-testid=custom-add]')
await owner.waitForSelector(`[data-post="custom-${POST}"].on`)
await owner.click('[data-testid=staff-save]')
await owner.waitForSelector('[data-testid=staff-notice]')
expect(await owner.locator(`[data-staff=kitchen1] .post.custom`).innerText(), POST, 'the cook\'s other post')
await owner.waitForSelector(`[data-custom="${POST}"]`)
step('the cook has an other post')

// ---- the back office: write a checklist ----
// 员工 starts folded: its arrow shows the pages under it
if (!(await owner.locator('[data-testid=nav-checklists]').isVisible())) await owner.click('[data-testid=nav-staff-fold]')
await owner.click('[data-testid=nav-checklists]')
await owner.waitForSelector('[data-testid=ck-board]')
await owner.click('[data-testid=ck-new]')
await owner.fill('[data-testid=ck-name]', NAME)
await owner.fill('[data-testid=ck-start]', '00:00')
await owner.fill('[data-testid=ck-due]', '1439')
await owner.selectOption('[data-testid=ck-add-target]', { label: POST })
await owner.waitForSelector(`[data-target="custom//${POST}"]`)
await owner.fill('[data-testid=ck-item-0]', '拖地')
await owner.click('[data-testid=ck-add-item]')
await owner.fill('[data-testid=ck-item-1]', '洗手间')
await owner.click('[data-item="1"] [data-method=photo]')
await owner.click('[data-testid=ck-add-item]')
await owner.fill('[data-testid=ck-item-2]', '冷柜温度')
await owner.click('[data-item="2"] [data-method=text]')
expect(await owner.locator('.ckprev .pb-it:visible').count(), 3, 'the phone preview')
await shot(owner, 'checklist-editor')
await owner.click('[data-testid=ck-save]')
await owner.waitForSelector('[data-testid=ck-notice]')
await owner.waitForSelector(`[data-list="${NAME}"]`)
await shot(owner, 'checklist-lists')
step('the owner wrote a checklist for the post')

// one for order takers, who have no post
const desk = (await api(owner, 'POST', `${base}/checklists`, { name: DESK, icon: '🧾', status: 'on', split: 'shared', days_kind: 'daily',
  start_anchor: 'fixed', start_at: '00:00', due_min: 1439, close_min: 0, grace_min: 10, remind_at: true, branches: [1],
  targets: [{ kind: 'cashier' }], items: [{ name: '数钱箱', method: 'tick' }] }))
expect(desk.status, 200, 'the order takers\' checklist')

// ---- the cook's workbench ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work')
await cook.waitForSelector('[data-testid=tab-checklist] em')
// the number: items to do now (an earlier run's times, already started, carry on)
const left = (await api(cook, 'GET', '/work/checklists?branch=1')).body.left
if (left < 3) throw new Error(`items to do: ${left}`)
expect(await cook.locator('[data-testid=tab-checklist] em').innerText(), String(left), 'the tab\'s number')
await cook.click('[data-testid=ck-strip]')
await cook.waitForSelector(`[data-testid=work-checklist] [data-name="${NAME}"]`)
await shot(cook, 'checklist-work-day')
await cook.click(`[data-name="${NAME}"]`)
await cook.click('[data-mark="拖地"] [data-act=tap]')
await cook.waitForSelector('[data-mark="拖地"][data-state=done]')
// a photo: any picture will do, the page burns the watermark in
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await cook.click('[data-mark="洗手间"] [data-act=photo]')
await cook.waitForSelector('[data-testid=ck-sheet]')
expect(await cook.locator('[data-testid=ck-done]').isDisabled(), true, 'done before the photo')
await cook.setInputFiles('[data-testid=ck-shoot] input', { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-testid=ck-sheet] .pp img[src*="small=1"]')
await shot(cook, 'checklist-work-photo')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-mark="洗手间"][data-state=done]')
await cook.click('[data-mark="冷柜温度"] [data-act=text]')
await cook.fill('[data-testid=ck-text]', '3℃')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-mark="冷柜温度"][data-state=done]')
await shot(cook, 'checklist-work-run')
await cook.click('[data-testid=ck-back]')
await cook.waitForSelector(`[data-name="${NAME}"][data-state=done]`)
step('the cook did it: a tick, a photo, a line')

// ---- the owner's today ----
await owner.click('[data-tab=today]')
await owner.waitForSelector('[data-testid=ck-photos] [data-photo] img[src*="small=1"]')
const run = owner.locator(`[data-row="${NAME}"] .tl-blk[data-state=done]`)
await run.click()
await owner.waitForSelector('[data-testid=ck-run] [data-mark="洗手间"] img[src*="small=1"]')
expect((await owner.locator('[data-testid=ck-run]').innerText()).includes('3℃'), true, 'the line on today')
await shot(owner, 'checklist-today')
step('the owner sees it, the photo too')

// ---- an order taker with no post ----
const cashier = await open({ width: 390, height: 844 })
await login(cashier, 'cashier1')
await cashier.waitForURL('**/merchant/**')
await cashier.goto(BASE + '/work')
await cashier.waitForSelector(`[data-name="${DESK}"]`)
expect(await cashier.locator('[data-testid=no-posts]').isVisible(), false, 'no "no post"')
expect(await cashier.locator('[data-testid=tab-tasks]').count(), 0, 'no tasks tab')
await cashier.click(`[data-name="${DESK}"]`)
await cashier.click('[data-mark="数钱箱"] [data-act=tap]')
await cashier.waitForSelector('[data-mark="数钱箱"][data-state=done]')
await shot(cashier, 'checklist-work-desk')
step('an order taker with no post does theirs')

// tidy up: the checklists stay, turned off
for (const c of (await api(owner, 'GET', `${base}/checklists`)).body.lists)
  if (c.name.startsWith('E2E')) await api(owner, 'POST', `${base}/checklists/${c.id}/status`, { on: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('checklist e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
