// 平台运营接口第四批下①的页面 in a real browser (docs/OPS_API_DESIGN.md §23.16).
// A script with an ops key puts a shop in the directory from an open-data
// source: its page says “平台整理 · 待商家确认” and “资料来源：Overture Maps
// 开放数据（2026-11-30）”, nobody checked it yet. On 黄页 › 待核实 the platform
// checks it: the page then says 平台核实, the purple label gone. The same shop
// again waits on 黄页 › 导入 beside the entry it may be: merged there; one more
// is dropped. 冷启动 › 黄页 lists what was put in, checked; 冷启动 › 新闻 lists
// the keys' news; 设置 has the directory's and the news's numbers; 记录 filters
// the directory's.
// Usage: BASE_URL=http://localhost:8080 node e2e/ops_b4a.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user) {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
let token = ''
let writes = 0
async function ops(method, path, body) {
  const headers = { Authorization: 'Bearer ' + token }
  if (method !== 'GET') { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = `e2e-ops4a-${stamp}-${++writes}` }
  for (let i = 0; ; i++) {
    const r = await fetch(BASE + '/ops/v1' + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
    const t = await r.text()
    if (r.status === 429 && /RATE_LIMITED/.test(t) && i < 6) { await new Promise(res => setTimeout(res, 1500)); continue }
    return { status: r.status, body: t ? JSON.parse(t) : {} }
  }
}
const opsOK = async (method, path, body) => {
  const r = await ops(method, path, body)
  if (r.status >= 300) throw new Error(`${method} /ops/v1${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}

// ---- the platform: Makati open, the directory open in PH, the first 50 of a kind not in the way ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const ypPH = (await api(admin, 'GET', '/admin/community/yp-countries')).countries.find(c => c.code === 'PH')
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
const opsRulesBefore = (await api(admin, 'GET', '/admin/ops/rules')).rules
await api(admin, 'PUT', '/admin/ops/rules', { ...opsRulesBefore, yp_trial: 2000, yp_day: 20000, off: false })
const made = await api(admin, 'POST', '/admin/ops/keys', { name: `E2E 黄页 ${stamp}`, perms: ['directory'], account_ids: [], plaza_ids: [],
  allowed_ips: ['127.0.0.1', '::1'], expires_at: new Date(Date.now() + 30 * 86400000).toISOString(), note: '', password: 'demo1234' })
token = made.token
const keyId = made.key.id
const src = (await api(admin, 'POST', '/admin/ops/sources', { name: `Overture e2e${stamp}`, url: 'https://overturemaps.example', kind: 'open', uses: 'summary',
  credit: 'Overture Maps 开放数据', license_note: 'CDLA-Permissive-2.0' })).source
const cats = (await opsOK('GET', '/directory/categories')).categories
const cat = cats.find(c => c.slug === 'chinese-restaurant') ?? cats.find(c => c.mode === 'open' && (c.kinds ?? ['business']).includes('business'))
expect(cat, `a category to put shops in: ${JSON.stringify(cats.slice(0, 3))}`)
step(`the platform: Makati and the directory open, key #${keyId}, source ${src.name}, category ${cat.slug}`)

// ---- the script puts a shop in ----
const at = [14.5547 + Math.random() * 0.01, 121.0244 + Math.random() * 0.01]
const tel = `+63 2 8${String(Math.floor(Math.random() * 1000)).padStart(3, '0')} ${String(Math.floor(Math.random() * 10000)).padStart(4, '0')}`
const item = (name, ref) => ({ kind: 'business', category: cat.slug, name, phones: [tel], address: 'Salcedo Village, Makati', at,
  source: { id: src.id, date: '2026-11-30' }, ref })
const name = `好运来中国超市 e2e${stamp}`
const entry = (await opsOK('POST', '/directory/entries', item(name, `e2e4a-${stamp}-1`))).entry
expect(entry.status === 'live', `put in: ${JSON.stringify(entry)}`)
const code = entry.code

const ann = await open({ width: 390, height: 844 })
await ann.goto(BASE + `/directory/${code}`)
const chip = ann.locator(tid('yp-entry-ops'))
await chip.waitFor()
expect(await chip.innerText() === '平台整理 · 待商家确认', 'the purple label')
const srcLine = await ann.locator(tid('yp-entry-src')).innerText()
expect(srcLine.includes('资料来源：Overture Maps 开放数据（2026-11-30）') && srcLine.includes('还没有人核实过'), `where it is from: ${srcLine}`)
expect(await ann.locator('[data-mark=platform]').count() === 0, 'not 平台核实 yet')
await shot(ann, 'ops-b4a-entry')
step(`the page of ${code}: 平台整理 · 待商家确认, 资料来源：Overture Maps 开放数据（2026-11-30）, nobody checked it`)

// ---- 黄页 › 待核实: the platform checks it ----
await admin.goto(BASE + '/admin/community/yp?tab=imported')
await admin.locator(tid('cyy-imported-n')).waitFor()
await admin.fill(tid('cyy-q'), code)
const row = admin.locator(`${tid('cyy-row')}[data-code="${code}"]`)
await row.waitFor()
expect((await row.locator(tid('cyy-imported-state')).innerText()).includes('还没人核实'), 'not checked yet, on the list')
await row.click()
await admin.locator(tid('cyy-imported')).waitFor()
expect((await admin.locator(tid('cyy-imported-src')).innerText()).includes('Overture Maps 开放数据'), 'the source in the back office')
await shot(admin, 'ops-b4a-check')
await admin.click(tid('cyy-im-confirm'))
await admin.locator(tid('cyy-note'), { hasText: '已核实' }).waitFor()
await ann.reload()
await ann.locator('[data-mark=platform]').waitFor()
expect(await ann.locator(tid('yp-entry-ops')).count() === 0, 'the purple label is gone')
expect((await ann.locator(tid('yp-entry-src')).innerText()).includes('平台的人核实过'), 'checked by the platform, its source still said')
step('黄页 › 待核实: checked; the page says 平台核实 and still where it is from')

// ---- the same shop again: 黄页 › 导入 ----
const twin = await ops('POST', '/directory/entries', item(`好运来超市 e2e${stamp}`, `e2e4a-${stamp}-2`))
expect(twin.status === 409 && twin.body.error?.code === 'DUPLICATE', `the same again: ${JSON.stringify(twin)}`)
const held = twin.body.error.details.held_id
const third = await ops('POST', '/directory/entries', item(`Lucky Star e2e${stamp}`, `e2e4a-${stamp}-3`))
expect(third.status === 409, `one more of the same number: ${JSON.stringify(third.body)}`)
const held3 = third.body.error.details.held_id
await admin.goto(BASE + '/admin/community/yp?tab=imports')
await admin.locator(tid('cyy-imports')).waitFor()
const hrow = admin.locator(`${tid('cyi-row')}[data-id="${held}"]`)
await hrow.waitFor()
expect((await hrow.innerText()).includes('同一个电话'), 'why it may be the same')
await shot(admin, 'ops-b4a-imports')
await hrow.locator(`${tid('cyi-merge')}[data-code="${code}"]`).click()
await admin.locator(tid('cyi-note'), { hasText: `合并进 ${code}` }).waitFor()
await admin.locator(`${tid('cyi-row')}[data-id="${held}"]`).waitFor({ state: 'detached' })
await admin.locator(`${tid('cyi-row')}[data-id="${held3}"] ${tid('cyi-drop')}`).click()
await admin.locator(tid('cyi-note'), { hasText: '丢掉了' }).waitFor()
await admin.click('[data-status=merged]')
await admin.locator(`${tid('cyi-row')}[data-id="${held}"]`).waitFor()
step(`黄页 › 导入: the same shop merged into ${code}, one more dropped`)

// ---- 冷启动 › 黄页, 新闻, 设置, 记录 ----
await admin.goto(BASE + '/admin/community/cold-start?tab=directory')
const yrow = admin.locator(`${tid('ocs-y-list')} [data-code="${code}"]`)
await yrow.waitFor()
expect(await yrow.locator(tid('ocs-y-verified')).innerText() === '平台核实', 'checked, on 冷启动 › 黄页')
expect((await yrow.innerText()).includes('Overture Maps 开放数据'), 'its source on 冷启动 › 黄页')
await shot(admin, 'ops-b4a-cold-yp')
await admin.click(tid('ocs-t-news'))
await admin.locator(tid('ocs-n-list')).waitFor()
await admin.click(tid('ocs-t-rules'))
const ypDay = admin.locator('[data-rule=yp_day]')
await ypDay.waitFor()
expect(await ypDay.inputValue() === '20000' && await admin.locator('[data-rule=news_draft_day]').count() === 1, 'the directory\'s and the news\'s numbers')
await admin.click(tid('ocs-t-log'))
await admin.click('[data-action=yp]')
await admin.locator(`${tid('ocs-log')} tr[data-action="yp.create"]`).first().waitFor()
expect(await admin.locator(`${tid('ocs-log')} tr[data-action="yp.verify"]`).count() > 0, 'the check in the record')
step('冷启动: 黄页 lists it checked with its source; 新闻 opens; 设置 has 黄页导入 and 新闻; 记录 filters 黄页')

await opsOK('DELETE', `/directory/entries/${code}`)
await api(admin, 'POST', `/admin/ops/sources/${src.id}/off`, {})
await api(admin, 'POST', `/admin/ops/keys/${keyId}/revoke`, { reason: 'e2e 用完了', password: 'demo1234' })
await api(admin, 'PUT', '/admin/ops/rules', opsRulesBefore)
if (ypPH) await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: ypPH.mode })

if (errors.length) {
  console.log(errors.join('\n'))
  throw new Error(`${errors.length} errors on the pages`)
}
await browser.close()
console.log('ops_b4a: all good')
})().catch(e => { console.error(e); process.exit(1) })
