// The daily checklists' third batch in a real browser (docs/CHECKLIST_DESIGN.md
// §9, §12, §16): an item done by scanning its code; a tick far from the store
// marked for the manager only; a tick done without signal, kept on the phone
// and sent later; the records with their marks, the photo wall and the Excel
// export; the numbers; the platform's templates (one written, a built-in one
// turned off and restored); a training manual's step hung on an item as its
// "怎么做", opened from the item at that step.
// Usage: BASE_URL=http://localhost:8080 node e2e/checklist3.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport, extra = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...extra })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept(d.type() === 'prompt' ? 'E2E 原因' : undefined))
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login' + next))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => /\/auth\/(admin\/)?login$/.test(r.url()))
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

const tag = String(Date.now()).slice(-5)
const NAME = `E2E3 巡店 ${tag}`
const base = '/merchant/branches/1'

// ---- owner: a checklist with an item done by scanning ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
for (const c of (await api(owner, 'GET', `${base}/checklists`)).body.lists) {
  if (!c.name.startsWith('E2E3')) continue
  const d = await api(owner, 'DELETE', `${base}/checklists/${c.id}`)
  if (d.status !== 204 && d.status !== 200) await api(owner, 'POST', `${base}/checklists/${c.id}/status`, { on: false })
}
const item = (name, method) => ({ id: 0, name, note: '', at_min: null, method, min_photos: 1, max_photos: 3, album: false, selfie: false, refs: [],
  unit: '', low: null, high: null, fixes: [], retest_min: 0, tell_boss: false, skippable: false, skip_reasons: [] })
const made = await api(owner, 'POST', `${base}/checklists`, { id: 0, branch_id: 1, name: NAME, icon: '🔒', status: 'on', split: 'shared',
  days_kind: 'daily', weekdays: [], monthdays: [], once_day: '', start_anchor: 'fixed', start_at: '00:00', start_offset: 0, start_shift: '',
  times: [], every_min: 0, every_until: '', due_min: 1439, due_anchor: false, close_min: 0, grace_min: 10, remind_start: false, remind_at: false,
  remind_before: 0, remind_late: false, escalate_min: 0, branches: [1], targets: [{ kind: 'all' }],
  items: [item('后门锁好', 'scan'), item('擦桌子', 'tick'), item('关灯', 'tick')] })
expect(made.status, 200, 'the checklist saved')
const code = made.body.items[0].scan_code
if (!/^[A-Z0-9]{8}$/.test(code || '')) throw new Error('the scan item\'s code: ' + code)
// the editor shows the code with "print"
await owner.goto(BASE + '/merchant/checklists?tab=lists')
await owner.click(`[data-list="${NAME}"] [data-act=edit]`)
await owner.waitForSelector(`[data-testid=ck-scan] code:has-text("${code}")`)
await owner.waitForSelector('[data-testid=ck-scan] [data-act=print-scan]')
await shot(owner, 'checklist3-scan-code')
await owner.click('button:has-text("取消")')
step('the owner wrote an item done by scanning: its code ' + code)

// ---- the cook, far from the store ----
const far = { permissions: ['geolocation'], geolocation: { latitude: 14.75, longitude: 121.2, accuracy: 10 } }
const cook = await open({ width: 390, height: 844 }, far)
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work')
// the code scanned with the phone's camera opens the workbench and does the item
await cook.goto(BASE + '/work?tab=checklist&scan=' + code)
await cook.waitForSelector('[data-testid=ck-scanned]')
await cook.waitForSelector('[data-mark="后门锁好"][data-state=done]')
await shot(cook, 'checklist3-scanned')
step('the cook scanned the code: the item is done')
// a tick, far from the store: marked, but the cook only sees "the manager will look"
await cook.click('[data-mark="擦桌子"] [data-act=tap]')
await cook.waitForSelector('[data-mark="擦桌子"][data-state=done]')
const line = await cook.locator('[data-mark="擦桌子"]').innerText()
if (!line.includes('经理会查看') || line.includes('不在店里')) throw new Error('the cook\'s line: ' + line)
step('far from the store: the cook sees "经理会查看", not the mark')
// no signal: kept on the phone, sent once it is back
await cook.context().setOffline(true)
await cook.click('[data-mark="关灯"] [data-act=tap]')
await cook.waitForSelector('[data-testid=ck-offline]')
await cook.waitForSelector('[data-mark="关灯"][data-state=done]')
await shot(cook, 'checklist3-offline')
await cook.context().setOffline(false)
await cook.waitForSelector('[data-testid=ck-offline]', { state: 'detached', timeout: 15000 })
const run = (await api(owner, 'GET', `${base}/checklists/today`)).body.runs.find(r => r.name === NAME)
const light = run.marks.find(m => m.name === '关灯'), table = run.marks.find(m => m.name === '擦桌子')
expect(light.status, 'done', 'the item done offline reached the server')
expect(light.offline, true, 'sent later')
if (!(table.flags ?? []).includes('away')) throw new Error('the far tick\'s marks: ' + JSON.stringify(table.flags))
step('without signal: kept on the phone, sent once back, marked "离线补交"')

// ---- the owner: the records ----
await owner.goto(BASE + '/merchant/checklists?tab=records')
await owner.waitForSelector(`[data-testid=ck-records] tr[data-list="${NAME}"]`)
await owner.click(`[data-testid=ck-records] tr[data-list="${NAME}"]`)
await owner.waitForSelector('[data-testid=ck-rec-run]')
const detail = await owner.locator('[data-testid=ck-rec-run]').innerText()
for (const w of ['不在店里', '离线补交']) if (!detail.includes(w)) throw new Error(`the run's detail without ${w}: ${detail}`)
await shot(owner, 'checklist3-records')
// only the ones that look wrong
await owner.click('[data-testid=ck-records] [data-state=flagged]')
await owner.waitForSelector(`[data-testid=ck-records] tr[data-list="${NAME}"]`)
// the export, an item a row
const [dl] = await Promise.all([owner.waitForEvent('download'), owner.click('[data-testid=ck-rec-export]')])
if (!/\.xlsx$/.test(dl.suggestedFilename())) throw new Error('the export: ' + dl.suggestedFilename())
// the photo wall opens
await owner.click('[data-testid=ck-records] [data-mode=wall]')
await owner.waitForSelector('[data-testid=ck-wall]')
step('the records show the marks; filtered; exported to Excel')

// ---- the numbers ----
await owner.goto(BASE + '/merchant/checklists?tab=stats')
await owner.waitForSelector('[data-testid=ck-stats] [data-kpi=rate]')
await owner.waitForSelector('[data-testid=ck-stat-people] tr[data-person]')
await owner.waitForSelector(`[data-testid=ck-stat-lists] tr[data-list="${NAME}"]`)
await shot(owner, 'checklist3-stats')
const stores = await api(owner, 'GET', '/merchant/checklists/stores')
expect(stores.status, 200, 'the stores\' numbers')
if (!stores.body.stores?.some(s => s.id === 1)) throw new Error('this store in the stores\' numbers: ' + JSON.stringify(stores.body))
step('the numbers: by person, by checklist and day, all stores')

// ---- the platform: a template written, a built-in one off and back ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
await admin.goto(BASE + '/admin/checklist-templates')
await admin.waitForSelector('[data-testid=ckt-page] [data-key=food_open]')
await shot(admin, 'checklist3-admin-templates')
const TPL = `E2E 模板 ${tag}`
await admin.click('[data-testid=ckt-new]')
await admin.fill('[data-testid=ck-name]', TPL)
await admin.fill('[data-testid=ck-item-0]', '检查消防通道')
await shot(admin, 'checklist3-admin-editor')
await admin.click('[data-testid=ck-save]')
await admin.waitForSelector(`[data-testid=ckt-page] [data-name="${TPL}"]`)
const key = await admin.locator(`[data-testid=ckt-page] [data-name="${TPL}"]`).getAttribute('data-key')
// the built-in weekly clean turned off
await admin.click('[data-key=food_weekly] [data-act=toggle]')
await admin.waitForSelector('[data-key=food_weekly].off')
const seen = (await api(owner, 'GET', `${base}/checklist-templates`)).body.templates.map(x => x.key)
if (!seen.includes(key)) throw new Error('the store does not see the new template')
if (seen.includes('food_weekly')) throw new Error('the store still sees the template turned off')
await owner.goto(BASE + '/merchant/checklists?tab=templates')
await owner.waitForSelector(`[data-testid=ck-templates] [data-tpl="${key}"]`)
step('the platform wrote a template the store sees, and turned a built-in one off')
// restored, and the new one deleted
await admin.click('[data-key=food_weekly] [data-act=reset]')
await admin.waitForSelector('[data-key=food_weekly]:not(.off) [data-act=reset]', { state: 'detached' })
await admin.click(`[data-key="${key}"] [data-act=delete]`)
await admin.waitForSelector(`[data-key="${key}"]`, { state: 'detached' })
const after = (await api(owner, 'GET', `${base}/checklist-templates`)).body.templates.map(x => x.key)
if (!after.includes('food_weekly') || after.includes(key)) throw new Error('after restoring: ' + after.join(','))
step('the built-in one restored, the new one deleted')

// ---- "怎么做" (§5.4, Q20): a training manual's step hung on an item ----
const begun = await api(owner, 'POST', `${base}/training/manuals`, { title: `E2E3 擦桌子 ${tag}`, start: 'steps' })
expect(begun.status, 200, 'a training manual begun')
const mn = begun.body
const savedManual = await api(owner, 'PUT', `${base}/training/manuals/${mn.id}`, { title: mn.title, category_id: mn.category_id, all_branches: true,
  branches: [], see_all: true, rules: [], owner_id: null, rev: mn.rev, steps: [{ id: mn.steps[0].id, title: '准备抹布' }, { id: 0, title: '从里往外擦' }] })
expect(savedManual.status, 200, 'the manual saved')
const wipeStep = savedManual.body.steps[1].id
expect((await api(owner, 'POST', `${base}/training/manuals/${mn.id}/publish`)).status, 200, 'the manual published')
// the owner hangs its second step on "擦桌子" in the editor
await owner.goto(BASE + '/merchant/checklists?tab=lists')
await owner.click(`[data-list="${NAME}"] [data-act=edit]`)
await owner.click('[data-item="1"] .ops button[aria-label="更多设置"]')
await owner.selectOption('[data-item="1"] [data-f=manual]', String(mn.id))
await owner.selectOption('[data-item="1"] [data-f=manual-step]', String(wipeStep))
await shot(owner, 'checklist3-how-editor')
await owner.click('[data-testid=ck-save]')
await owner.waitForSelector('[data-testid=ck-save]', { state: 'detached' })
const hung = (await api(owner, 'GET', `${base}/checklists/${made.body.id}`)).body.items[1]
expect(hung.manual_id, mn.id, 'the manual on the item')
expect(hung.manual_step, wipeStep, 'its step')
step('the owner hung a training manual\'s step on an item')
// the cook opens the item: "怎么做" opens the manual at that step
await cook.goto(BASE + '/work?tab=checklist')
await cook.click(`[data-name="${NAME}"]`)
await cook.waitForSelector('[data-mark="擦桌子"] [data-f=has-how]')
await cook.click('[data-mark="擦桌子"] .nm')
const how = await cook.locator('[data-testid=ck-how]').innerText()
if (!how.includes('怎么做') || !how.includes('第 2 步：从里往外擦')) throw new Error('the item\'s 怎么做: ' + how)
await shot(cook, 'checklist3-how-sheet')
await cook.click('[data-testid=ck-how]')
await cook.waitForURL(u => u.pathname === `/work/training/${mn.id}` && u.searchParams.get('step') === String(wipeStep))
await cook.waitForSelector('[data-testid=manual-reader] article.trd-step[data-step="2"]')
await shot(cook, 'checklist3-how-reader')
step('the cook tapped "怎么做" and read the manual at its step')

// tidy up: the checklist stays, turned off; the manual off
await api(owner, 'POST', `${base}/training/manuals/${mn.id}/off`)
await api(owner, 'POST', `${base}/checklists/${made.body.id}/status`, { on: false })

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('checklist3 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
