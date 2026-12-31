// The daily checklists' second batch in a real browser (docs/CHECKLIST_DESIGN.md
// §20): templates; a number out of range with what was done and a retest; ok
// or not; an item skipped; the owner sends a photo back and the cook retakes
// it; the abnormal answer looked at; a day off; the order taker does the
// retest at the desk; the owner's "全店" on the phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/checklist2.cjs   (needs seed data)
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
  // prompts get a reason, confirms a yes
  page.on('dialog', d => d.accept(d.type() === 'prompt' ? 'E2E 原因' : undefined))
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
const ok = (yes, what) => { if (!yes) throw new Error(what) }
const change = (page, sel, value) => page.locator(sel).evaluate((el, v) => { el.value = v; el.dispatchEvent(new Event('input')); el.dispatchEvent(new Event('change')) }, value)

// a new name each run: an earlier run's times (kept, they were done) are not this one's
const tag = String(Date.now()).slice(-5)
const NAME = `E2E2 巡查 ${tag}`
const base = '/merchant/branches/1'

// ---- owner: a clean slate ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
for (const c of (await api(owner, 'GET', `${base}/checklists`)).body.lists) {
  if (!c.name.startsWith('E2E')) continue
  const d = await api(owner, 'DELETE', `${base}/checklists/${c.id}`)
  if (d.status !== 204 && d.status !== 200) await api(owner, 'POST', `${base}/checklists/${c.id}/status`, { on: false })
}
const tomorrow = new Date(Date.now() + 36 * 3600e3).toISOString().slice(0, 10)
await api(owner, 'DELETE', `${base}/checklists/day-off?day=${tomorrow}`)
step('clean slate')

// ---- templates: one copied into the editor ----
await owner.goto(BASE + '/merchant/checklists?tab=templates')
await owner.waitForSelector('[data-testid=ck-templates] [data-tpl=food_open]')
await shot(owner, 'checklist2-templates')
await owner.click('[data-tpl=food_open] [data-act=use]')
const first = await owner.inputValue('[data-testid=ck-item-0]')
if (!first) throw new Error('the template\'s items are not in the editor')
expect(await owner.inputValue('[data-testid=ck-name]'), '开店清单', 'the template\'s name')
await owner.click('button:has-text("取消")')
step('a template opens in the editor')

// ---- the editor: a number with its range, ok or not, an item that may be skipped ----
await owner.click('[data-testid=ck-new]')
await owner.fill('[data-testid=ck-name]', NAME)
await owner.fill('[data-testid=ck-start]', '00:00')
await owner.fill('[data-testid=ck-due]', '1439')
await owner.selectOption('[data-testid=ck-add-target]', { label: '全体员工' })
await owner.fill('[data-testid=ck-item-0]', '冷藏柜温度')
await owner.click('[data-item="0"] [data-method=number]')
await owner.fill('[data-item="0"] [data-f=unit]', '°C')
await change(owner, '[data-item="0"] [data-f=low]', '0')
await change(owner, '[data-item="0"] [data-f=high]', '5')
await change(owner, '[data-item="0"] [data-f=fixes]', '调低温度、移到 2 号柜')
await owner.check('[data-item="0"] [data-f=retest]')
await owner.click('[data-testid=ck-add-item]')
await owner.fill('[data-testid=ck-item-1]', '燃气有没有气味')
await owner.click('[data-item="1"] [data-method=okfail]')
await change(owner, '[data-item="1"] [data-f=fixes]', '开窗通风')
await owner.click('[data-testid=ck-add-item]')
await owner.fill('[data-testid=ck-item-2]', '门口地面')
await owner.click('[data-item="2"] [data-method=photo]')
await owner.click('[data-testid=ck-add-item]')
await owner.fill('[data-testid=ck-item-3]', '清洗烤箱')
await owner.click('[data-item="3"] button[aria-label="更多设置"]')
await owner.check('[data-item="3"] [data-f=skippable]')
await change(owner, '[data-item="3"] [data-f=skips]', '今天没开烤箱、停电')
await shot(owner, 'checklist2-editor')
await owner.click('[data-testid=ck-save]')
await owner.waitForSelector(`[data-list="${NAME}"]`)
const list = (await api(owner, 'GET', `${base}/checklists`)).body.lists.find(c => c.name === NAME)
expect(JSON.stringify([list.items[0].unit, list.items[0].low, list.items[0].high, list.items[0].fixes, list.items[0].retest_min]),
  JSON.stringify(['°C', 0, 5, ['调低温度', '移到 2 号柜'], 30]), 'the number\'s settings')
expect(JSON.stringify(list.items[3].skip_reasons), JSON.stringify(['今天没开烤箱', '停电']), 'the reasons to skip')
step('the owner wrote a number with a range, ok or not, an item to skip')

// ---- the cook ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work')
await cook.click('[data-testid=tab-checklist]')
await cook.click(`[data-testid=work-checklist] [data-name="${NAME}"]`)
// 8.5 °C: out of range, what was done must be said
await cook.click('[data-mark="冷藏柜温度"] [data-act=number]')
await cook.fill('[data-testid=ck-number]', '8.5')
await cook.waitForSelector('[data-testid=ck-abnormal]')
expect(await cook.locator('[data-testid=ck-done]').isDisabled(), true, 'done before saying what was done')
await cook.click('[data-testid=ck-abnormal] [data-fix="0"]')
await shot(cook, 'checklist2-number')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-mark="冷藏柜温度"][data-state=abnormal]')
// the retest is added, due in 30 minutes
await cook.waitForSelector('.ckmark:has-text("复测：冷藏柜温度")')
// ok
await cook.click('[data-mark="燃气有没有气味"] [data-act=okfail]')
await cook.click('[data-ok="1"]')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-mark="燃气有没有气味"][data-state=done]')
// skipped, for a reason
await cook.click('[data-mark="清洗烤箱"] .nm')
await cook.click('[data-testid=ck-skip]')
await cook.click('[data-testid=ck-skip-box] [data-reason="0"]')
await cook.waitForSelector('[data-mark="清洗烤箱"][data-state=skipped]')
// a photo
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await cook.click('[data-mark="门口地面"] [data-act=photo]')
await cook.setInputFiles('[data-testid=ck-shoot] input', { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-testid=ck-sheet] .pp img[src*="small=1"]')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-mark="门口地面"][data-state=done]')
await shot(cook, 'checklist2-work-run')
step('the cook: a number out of range with a retest, ok, skipped, a photo')

// ---- the owner: abnormal, the photo sent back ----
if (!(await owner.locator('[data-testid=nav-checklists]').isVisible())) await owner.click('[data-testid=nav-staff-fold]')
await owner.click('[data-testid=nav-checklists]')
await owner.click('[data-tab=today]')
await owner.waitForSelector('[data-testid=ck-attention] [data-kind=abnormal][data-mark="冷藏柜温度"]')
const ab = Number(await owner.locator('[data-k=abnormal]').innerText())
if (ab < 1) throw new Error('abnormal on top: ' + ab)
await owner.waitForSelector('[data-testid=nav-checklists-n]')
await owner.click('[data-testid=ck-attention] [data-kind=abnormal][data-mark="冷藏柜温度"] [data-act=look]')
await owner.waitForSelector('[data-testid=ck-review]')
const said = await owner.locator('[data-testid=ck-review-answer]').innerText()
if (!said.includes('8.5 °C') || !said.includes('调低温度')) throw new Error('the answer: ' + said)
await owner.click('[data-testid=ck-review-ok]')
await owner.waitForSelector('[data-testid=ck-board-notice]')
await owner.waitForSelector('[data-testid=ck-attention] [data-kind=abnormal][data-mark="冷藏柜温度"]', { state: 'detached' })
// the photo wall: the door's photo, sent back
await owner.click('[data-by=photos]')
// the wall brings the small copies down, 480 wide
// (docs/MERCHANT_PERF_DESIGN.md SD17)
const wide = sel => owner.waitForFunction(s => document.querySelector(s)?.naturalWidth, sel).then(h => h.jsonValue())
expect(await wide('[data-testid=ck-wall] [data-photo] img[src*="small=1"]'), 480, 'the width of a photo on the wall')
await shot(owner, 'checklist2-wall')
const run = (await api(owner, 'GET', `${base}/checklists/today`)).body.runs.find(r => r.name === NAME)
const door = run.marks.find(m => m.name === '门口地面')
await owner.click(`[data-testid=ck-wall] [data-photo="${door.photos[0]}"]`)
ok(await wide('[data-testid=ck-review-photo]') > 480, 'opened, the photo itself')
await owner.click('[data-testid=ck-review] [data-reason="dk.rv.r.dirty"]')
await owner.fill('[data-testid=ck-review-line]', '台阶上还有水渍')
await shot(owner, 'checklist2-review')
await owner.click('[data-testid=ck-review-redo]')
await owner.waitForSelector('[data-testid=ck-review]', { state: 'detached' })
await owner.reload()
await owner.click('[data-by=photos]')
await wide('[data-testid=ck-wall] [data-photo] img[src*="small=1"]')
// the browser keeps what it showed: the small copy a day, the photo five minutes
// (told by the header: with these scripts' own routes on, Chrome keeps nothing)
const kept = q => owner.evaluate(u => fetch(u).then(r => r.headers.get('cache-control')), `/api/v1${base}/checklist-photos/${door.photos[0]}${q}`)
expect(await kept('?small=1'), 'private, max-age=86400', 'the small copy is kept')
expect(await kept(''), 'private, max-age=300', 'the photo is kept')
step('the owner passed the abnormal answer and sent the photo back')

// ---- the cook retakes it ----
await cook.reload()
await cook.click('[data-testid=tab-checklist]')
await cook.click(`[data-testid=work-checklist] [data-name="${NAME}"]`)
await cook.waitForSelector('[data-testid=ck-returned]')
await cook.click('[data-testid=ck-returned]')
await cook.waitForSelector('[data-testid=ck-sent-back]')
expect((await cook.locator('[data-testid=ck-sent-back]').innerText()).includes('没做干净：台阶上还有水渍'), true, 'why it was sent back')
await cook.setInputFiles('[data-testid=ck-shoot] input', { name: 'p2.jpg', mimeType: 'image/jpeg', buffer: picture })
await cook.waitForSelector('[data-testid=ck-sheet] .pp img[src*="small=1"]')
await shot(cook, 'checklist2-retake')
await cook.click('[data-testid=ck-done]')
await cook.waitForSelector('[data-testid=ck-returned]', { state: 'detached' })
step('the cook retook the photo')

// ---- a day off tomorrow, and taken back ----
await owner.click('[data-by=list]')
await owner.fill('[data-testid=ck-day]', tomorrow)
await owner.click('[data-testid=ck-day-off-btn]')
await owner.waitForSelector('[data-testid=ck-day-off]')
await shot(owner, 'checklist2-day-off')
await owner.click('[data-testid=ck-day-on]')
await owner.waitForSelector('[data-testid=ck-day-off]', { state: 'detached' })
step('a day off, and open again')

// ---- the order taker: the retest at the desk ----
const cashier = await open({ width: 1280, height: 860 })
await login(cashier, 'cashier1')
await cashier.waitForURL('**/merchant/**')
await cashier.click('[data-testid=my-checklists]')
await cashier.waitForSelector(`[data-testid=desk-checklists] [data-name="${NAME}"]`)
await cashier.click(`[data-testid=desk-checklists] [data-name="${NAME}"]`)
await cashier.click('[data-testid=desk-checklists] .ckmark:has-text("复测：冷藏柜温度") [data-act=number]')
await cashier.fill('[data-testid=ck-number]', '3')
expect(await cashier.locator('[data-testid=ck-abnormal]').count(), 0, 'in range')
await cashier.click('[data-testid=ck-done]')
await cashier.waitForSelector('[data-testid=desk-checklists] .ckmark:has-text("复测：冷藏柜温度")[data-state=done]')
// a photo item shows a code for the phone
await shot(cashier, 'checklist2-desk')
const retest = (await api(owner, 'GET', `${base}/checklists/today`)).body.runs.find(r => r.name === NAME).marks.find(m => m.retest_of)
expect(retest.via, 'desk', 'the retest was done at the desk')
step('the order taker did the retest at the desk')

// ---- the owner's "全店" on the phone ----
const phone = await open({ width: 390, height: 844 })
await login(phone, 'owner1')
await phone.waitForURL('**/merchant/**')
await phone.goto(BASE + '/work?tab=checklist')
await phone.click('[data-testid=ck-view-store]')
await phone.waitForSelector('[data-testid=ck-store]')
await shot(phone, 'checklist2-store')
step('the owner sees the whole store on the phone')

// tidy up: the checklist stays, turned off
await api(owner, 'POST', `${base}/checklists/${list.id}/status`, { on: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('checklist2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
