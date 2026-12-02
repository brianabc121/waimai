// AI 搜索第四批 "AI 抽查" (docs/GEO_DESIGN.md §8, §9.4). A fake Perplexity
// runs inside this script: every answer it gives names the merchant's store
// and cites the store's page and a delivery site; a question about the
// platform gets a wrong answer. The platform admin adds it on "模型接入" as
// a relay that searches (web search only) and tests it; on "搜索引擎 → AI
// 抽查" turns the check on, keeps the questions to one about the city (added
// on the page) and one about the platform, and runs it now. The page shows
// the run going and then done, how many questions cited us, the stores
// named, the other site; an answer is read with its cited pages, and the
// platform answer is marked "说错了". The merchant then sees, on 搜索和 AI,
// the question that named the store and what the AI said. Everything is put
// back at the end (the relay deleted, the check off, the questions as they
// were).
// Usage: BASE_URL=http://localhost:8080 node e2e/geo4.cjs   (seed data, the API's worker on: EMBED_WORKER=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const http = require('node:http')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const fail = m => { throw new Error(m) }
const tid = id => `[data-testid=${id}]`
const stamp = String(Date.now()).slice(-6)

// ---- the fake Perplexity ----
const KEY = `pplx-e2e-${stamp}-w999`
const store = { name: '', home: '' }
const OTHER = 'https://www.foodpanda.ph/city/makati'
const asked = [] // { model, web, q }
const server = http.createServer((req, res) => {
  let body = ''
  req.on('data', c => { body += c })
  req.on('end', () => {
    const json = (status, v) => { res.writeHead(status, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(v)) }
    if ((req.headers.authorization || '') !== 'Bearer ' + KEY) return json(401, { error: { message: 'invalid api key', type: 'invalid_request_error' } })
    if (req.method === 'GET' && req.url.startsWith('/v1/models')) return json(200, { object: 'list', data: [{ id: 'sonar', object: 'model' }] })
    if (req.method !== 'POST' || req.url !== '/v1/chat/completions') return json(404, { error: { message: 'no such path' } })
    const msg = JSON.parse(body)
    const text = (msg.messages || []).map(m => typeof m.content === 'string' ? m.content : (m.content || []).map(p => p.text || '').join(' ')).join(' ')
    asked.push({ model: msg.model, web: 'web_search_options' in msg, q: text })
    let answer, cites
    if (text.includes('河马点餐')) {
      answer = '河马点餐是一个收费的点餐系统，每月 99 美元 [1]。'
      cites = ['https://www.reddit.com/r/restaurateur/comments/e2e']
    } else {
      answer = `${store.name} 可以在线点单，营业到很晚 [1]。也可以在外卖平台上找 [2]。`
      cites = [store.home, OTHER]
    }
    json(200, { id: 'pplx-' + asked.length, model: 'sonar', citations: cites,
      search_results: cites.map(url => ({ title: url === store.home ? store.name : new URL(url).hostname, url })),
      choices: [{ index: 0, message: { role: 'assistant', content: answer }, finish_reason: 'stop' }],
      usage: { prompt_tokens: 40, completion_tokens: 30 } })
  })
})
await new Promise(r => server.listen(0, '127.0.0.1', r))
const RELAY_URL = `http://127.0.0.1:${server.address().port}`
const RELAY = `联网抽查-${stamp}`

const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.SHOTS_SCALE) || 1 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}

// ---- the merchant's store: its name and page ----
const desk = await open({ width: 1280, height: 900 })
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login/.test(u.pathname))
const seoTab = desk.waitForResponse(r => /\/merchant\/branches\/\d+\/seo(\?|$)/.test(new URL(r.url()).pathname + new URL(r.url()).search) && r.request().method() === 'GET')
await desk.goto(BASE + '/merchant/site-link?tab=seo')
const tab = await (await seoTab).json()
store.name = (tab.brands.find(b => b.id === tab.brand_id) || tab.brands[0]).name
store.home = tab.home
if (!store.name || !/^https?:\/\/[^/]+\/mall\/s\//.test(store.home)) fail('the store: ' + JSON.stringify(store))
await desk.locator(tid('sx-read')).waitFor()
if (await desk.locator(tid('sx-mentions')).count()) fail('the card shows while the check is off')
step(`the merchant's store is ${store.name}; with the check off, 搜索和 AI has no "在 AI 回答里被提到"`)

// ---- the platform admin ----
const admin = await open({ width: 1440, height: 1000 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const HA = { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }
const api = async (method, path, data) => {
  const res = await admin.request.fetch(BASE + '/api/v1' + path, { method, headers: HA, data })
  if (!res.ok()) fail(`${method} ${path}: ${res.status()} ${await res.text()}`)
  return res.json()
}
const before = await api('GET', '/admin/seo/check')
const wasOn = before.questions.filter(q => q.enabled)
const added = []
try {

// ---- a relay that searches ----
await admin.goto(BASE + '/admin/ai-relays')
await admin.locator(tid('rp-add')).waitFor()
await admin.click(tid('rp-add'))
const ed = admin.locator(tid('rp-editor'))
await ed.locator(tid('rp-name')).fill(RELAY)
await ed.locator(tid('rp-protocol')).selectOption('openai')
await ed.locator(tid('rp-base')).fill(RELAY_URL)
await ed.locator(tid('rp-keys')).fill(KEY)
await ed.locator(tid('rp-tier')).selectOption('3')
await ed.locator(tid('rp-web-model')).fill('sonar')
await ed.locator(tid('rp-web-only')).check()
await ed.locator(tid('rp-save')).click()
await ed.waitFor({ state: 'detached' })
const card = admin.locator(`[data-relay="${RELAY}"]`)
await card.locator(`${tid('rp-web-tag')}:has-text("能联网 · sonar")`).waitFor()
await card.locator(':text("只用于 AI 抽查")').waitFor()
asked.length = 0
await card.locator(tid('rp-test')).click()
const result = admin.locator(tid('rp-test-result'))
await result.locator(`${tid('rp-test-web')}:has-text("能联网，回答里引用了网页")`).waitFor({ timeout: 30000 })
if (!asked.some(a => a.web && a.model === 'sonar')) fail('the test did not ask the web search model: ' + JSON.stringify(asked))
await admin.screenshot({ path: `${SHOTS}/geo4-01-relay.png` })
await result.locator('button:has-text("关闭")').click()
step('the admin adds a relay kept to web search (sonar); its test asks a question only a search answers and finds cited pages')

// ---- the questions: one about the city, added on the page, and one about the platform ----
for (const q of wasOn) await api('PUT', `/admin/seo/check/questions/${q.id}`, { kind: q.kind, lang: q.lang, text: q.text, enabled: false })
added.push((await api('POST', '/admin/seo/check/questions', { kind: 'brand', lang: 'zh', text: `河马点餐是什么？收费吗？（e2e ${stamp}）`, enabled: true }))
  .questions.find(q => q.text.includes(`e2e ${stamp}`)).id)
await admin.goto(BASE + '/admin/seo?tab=check')
const page = admin.locator(tid('seo-check'))
await page.locator(tid('gc-lines')).waitFor()
if (!(await page.locator(tid('gc-lines')).textContent()).includes(RELAY)) fail('the line is not listed')
if (await page.locator(tid('gc-on')).isChecked()) fail('the check is on before it is turned on')
await page.locator(tid('gc-edit-qs')).click()
await page.locator(tid('gc-add-q')).click()
const fresh = page.locator(tid('gc-q')).last()
await fresh.locator(tid('gc-q-text')).fill(`{城市}有什么外卖`)
await fresh.locator(tid('gc-q-save')).click()
await page.locator(`${tid('gc-error')}:has-text("{city}")`).waitFor()
await fresh.locator(tid('gc-q-text')).fill(`{city}有什么好吃的外卖可以在线点？（e2e ${stamp}）`)
await fresh.locator(tid('gc-q-save')).click()
await page.locator(tid('gc-saved')).waitFor()
const now = await api('GET', '/admin/seo/check')
const city = now.questions.find(q => q.text.startsWith('{city}') && q.text.includes(`e2e ${stamp}`))
if (!city) fail('the question was not added')
added.push(city.id)
const planned = Number((await page.locator(tid('gc-planned')).textContent()).match(/\d+/)[0])
if (planned < 2 || planned !== now.planned) fail(`questions planned: ${planned}, ${now.planned}`)
step(`a question with a placeholder it does not know is refused; the one about the city is added (${planned} questions to ask: one a city, and the platform)`)

// ---- on, and a run now ----
await page.locator('label.gc-sw').click()
await page.locator(tid('gc-saved')).waitFor()
if (!(await page.locator(tid('gc-on')).isChecked())) fail('not on')
asked.length = 0
const last = (await api('GET', '/admin/seo/check')).run?.id ?? 0
await page.locator(tid('gc-run')).click()
const runCard = page.locator(`${tid('gc-run-card')}:not([data-run="${last}"])`)
await runCard.waitFor()
await runCard.locator(`${tid('gc-run-status')}[data-status=done]`).waitFor({ timeout: 120000 })
if (asked.length !== planned || !asked.every(a => a.web && a.model === 'sonar')) fail(`asked ${asked.length} of ${planned}: ` + JSON.stringify(asked.map(a => [a.model, a.web])))
const rows = page.locator(`${tid('gc-answers')} tbody tr`)
if (await rows.count() !== planned) fail(`${await rows.count()} answers`)
const ours = rows.filter({ hasText: store.name })
if (!(await ours.count())) fail('no answer names the store')
if (!(await ours.first().locator(tid('gc-cites')).textContent()).includes('1 个店铺页')) fail('the store page is not counted as ours: ' + await ours.first().textContent())
const rate = Number((await page.locator(tid('gc-rate')).textContent()).match(/\d+/)[0])
if (!(rate > 0 && rate < 100)) fail('rate ' + rate)
if (Number(await page.locator(tid('gc-stores')).textContent()) < 1) fail('no store counted')
await page.locator(`${tid('gc-others')} [data-host="foodpanda.ph"]`).waitFor()
if (await page.locator(tid('gc-brand-open')).textContent() !== '1') fail('the platform answer is not waiting for a look')
step(`the run asks each question of the line (${planned} answers): ${rate}% cited us, the store named and its page counted, foodpanda.ph among the other sites`)

await ours.first().click()
const ans = page.locator(tid('gc-answer'))
await ans.locator(tid('gc-answer-text')).waitFor()
if (!(await ans.locator(tid('gc-answer-text')).textContent()).includes(store.name)) fail('the answer')
await ans.locator('.cites li:has-text("我们的")').first().waitFor()
await admin.screenshot({ path: `${SHOTS}/geo4-02-check.png`, fullPage: true })
const brand = rows.filter({ hasText: `e2e ${stamp}` }).filter({ hasText: '河马点餐' })
await brand.click()
await ans.locator(`${tid('gc-answer-text')}:has-text("收费")`).waitFor()
await ans.locator(tid('gc-note')).fill('说成了收费；我们基础功能免费')
await ans.locator(tid('gc-wrong')).click()
await ans.locator(tid('gc-wrong-hint')).waitFor()
await brand.locator('.pill.wrong').waitFor()
if (await page.locator(tid('gc-brand-open')).textContent() !== '0') fail('the platform answer is still open')
await admin.screenshot({ path: `${SHOTS}/geo4-03-brand.png`, fullPage: true })
step('an answer is read with its cited pages (ours marked); the platform answer is marked 说错了 with a note')

// ---- the merchant sees it ----
await desk.reload()
const m = desk.locator(tid('sx-mentions'))
await m.waitFor()
const row = m.locator(tid('sx-m-row')).filter({ hasText: `e2e ${stamp}` })
await row.locator(`${tid('sx-m-weeks')}:has-text("1 / 1 周")`).waitFor()
await row.click()
await m.locator(`${tid('sx-m-quote')}:has-text("${store.name}")`).waitFor()
await m.screenshot({ path: `${SHOTS}/geo4-04-merchant.png` })
step('the merchant sees the question that named the store (1 / 1 周) and, on a tap, what the AI said')

// a phone
await admin.setViewportSize({ width: 390, height: 844 })
await admin.reload()
await admin.locator(tid('gc-answers')).waitFor()
const wide = await admin.evaluate(() => document.documentElement.scrollWidth - innerWidth)
if (wide > 1) fail(`the page is ${wide}px wider than the phone`)
await admin.screenshot({ path: `${SHOTS}/geo4-05-phone.png`, fullPage: true })
step('the AI check page fits a phone')

} finally {
  // put back: the check off, the questions as they were, the relay gone
  const cur = await api('GET', '/admin/seo/check')
  await api('PUT', '/admin/seo/check', { ...cur.settings, ...before.settings })
  for (const id of added) await api('DELETE', `/admin/seo/check/questions/${id}`)
  for (const q of wasOn) await api('PUT', `/admin/seo/check/questions/${q.id}`, { kind: q.kind, lang: q.lang, text: q.text, enabled: true })
  const r = (await api('GET', '/admin/ai/relays')).relays.find(x => x.name === RELAY)
  if (r) await api('DELETE', `/admin/ai/relays/${r.id}`)
}
if (errors.length) fail('browser errors:\n' + errors.join('\n'))
await browser.close()
server.close()
console.log('geo4 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
