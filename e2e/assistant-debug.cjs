// The message assistant's models tab and debug page in a real browser
// (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5), on the stand-in models: "stub-x"
// answers like "stub" with "（x）" after it, so the sets can be told apart, and
// no key or chat server is needed. The admin types a model for a step, saves,
// goes back to an earlier version; compares one conversation under three sets
// blind, rates them, sees the names and keeps it as an evaluation case; runs
// the whole evaluation set with the judge, filters the conversations answered
// differently, picks one blind and puts a set onto the models tab; finds the
// comparisons in the history and on the token usage page, and back; asks about
// a product and sees the store's offers looked up, the product's card and the
// one offer brought up. What was there is put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/assistant-debug.cjs   (needs seed data and EMBED_WORKER=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = id => `[data-testid="${id}"]`
const errors = []

const browser = await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', deviceScaleFactor: Number(process.env.SHOTS_SCALE) || 1,
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const admin = await ctx.newPage()
admin.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
admin.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
admin.on('dialog', d => d.accept())
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))

const HA = { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }
const api = async (method, path, data) => {
  const res = await admin.request.fetch(BASE + '/api/v1' + path, { method, headers: HA, data })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`)
  return res.json()
}

// ---- the stand-in models everywhere, remembering what was there ----
const before = await api('GET', '/admin/assistant')
const modelsBefore = await api('GET', '/admin/assistant/models')
const evalsBefore = new Set((await api('GET', '/admin/assistant/eval-cases')).cases.map(c => c.id))
await api('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: 'stub' } })
const stub = JSON.parse(JSON.stringify(modelsBefore.config))
for (const k of ['route', 'summary', 'learn', 'compress']) stub[k].model = 'stub'
for (const k of ['s', 'm', 'l']) stub.reply[k].model = 'stub'
stub.trial.model = ''; stub.judge.model = 'stub-judge'; stub.tiers = 1
const base = await api('PUT', '/admin/assistant/models', { models: stub, note: 'e2e 替身' })

const restore = async () => {
  await api('PUT', '/admin/assistant/models', { models: modelsBefore.config, note: 'e2e 还原' })
  await api('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: before.settings?.ASSISTANT_MODEL ?? '' } })
  for (const c of (await api('GET', '/admin/assistant/eval-cases')).cases) if (!evalsBefore.has(c.id)) await api('DELETE', `/admin/assistant/eval-cases/${c.id}`)
}

// type a model name into a drop-down
const pickModel = async (testid, model) => {
  await admin.click(tid(testid))
  await admin.fill(`${tid(testid + '-pop')} ${tid('mp-typed')}`, model)
  await admin.click(`${tid(testid + '-pop')} ${tid('mp-use')}`)
}

try {
  // ---- the models tab ----
  await admin.goto(BASE + '/admin/assistant?tab=models')
  await admin.waitForSelector(tid('aa-models'))
  await admin.waitForSelector(tid('am-model-route'))
  expect(!(await admin.isVisible(tid('aa-model'))), 'the old model field is gone from the settings')
  await pickModel('am-model-route', 'stub-r')
  expect((await admin.textContent(tid('am-model-route'))).includes('stub-r'), 'the typed model is shown')
  await admin.click(tid('am-tiers-2'))
  await admin.waitForSelector(tid('am-model-reply_l'))
  await admin.fill(tid('am-note'), 'e2e 分两档')
  await admin.click(tid('am-save'))
  await admin.waitForSelector(tid('am-saved'))
  const saved = await api('GET', '/admin/assistant/models')
  expect(saved.version > base.version && saved.config.route.model === 'stub-r' && saved.config.tiers === 2, 'saved: ' + JSON.stringify(saved.config.route))
  await admin.screenshot({ path: `${SHOTS}/assistant-models.png`, fullPage: true })
  await admin.click(tid('am-revert-' + base.version))
  await admin.waitForFunction(v => document.querySelector('[data-testid="am-saved"]')?.textContent?.includes(String(v)), saved.version + 1)
  const back = await api('GET', '/admin/assistant/models')
  expect(back.config.route.model === 'stub' && back.config.tiers === 1 && back.version === saved.version + 1, 'back to the stand-in: ' + JSON.stringify(back.config.route))
  step('the models tab: a typed model for a step and two tiers saved as a version, then back to the earlier one')

  // ---- one conversation, three sets, blind ----
  await admin.click(tid('aa-tab-debug'))
  await admin.waitForSelector(tid('aa-debug'))
  await admin.waitForSelector(tid('dbg-cfg-route-1'))
  const branches = (await api('GET', '/admin/branches')).branches
  const store = branches.find(b => b.slug === 'makati') ?? branches[0]
  await admin.selectOption(tid('dbg-store'), String(store.id))
  await admin.fill(tid('dbg-line-0'), '你们今天营业到几点？')
  await pickModel('dbg-cfg-route-1', 'stub-b')
  await pickModel('dbg-cfg-reply-1-m', 'stub-b')
  await admin.click(tid('dbg-cfg-add'))
  await pickModel('dbg-cfg-reply-2-m', 'stub-c')
  await admin.check(tid('dbg-blind'))
  expect((await admin.textContent(tid('dbg-est'))).includes('$0'), 'the stand-ins cost nothing')
  await admin.click(tid('dbg-run'))
  await admin.waitForFunction(() => document.querySelectorAll('.dbg-answers .dbg-ans').length === 3, null, { timeout: 30000 })
  expect(await admin.locator('.dbg-answers .dbg-ans[data-cfg]').count() === 0, 'blind: which set answered is hidden')
  expect(await admin.locator('.dbg-answers .mp-chip').count() === 0, 'blind: no model names')
  expect(await admin.isVisible(tid('dbg-lookup')), 'what was looked up is shown once')
  const answers = admin.locator('.dbg-answers .dbg-ans')
  for (let i = 0; i < 3; i++) await answers.nth(i).locator(tid(['dbg-rate-good', 'dbg-rate-ok', 'dbg-rate-bad'][i])).click()
  await admin.waitForFunction(() => document.querySelectorAll('.dbg-answers .dbg-ans[data-cfg]').length === 3)
  const replies = await admin.locator('.dbg-answers [data-testid=dbg-reply]').allTextContents()
  expect(replies.length === 3 && replies.some(r => r.endsWith('（b）')) && replies.some(r => r.endsWith('（c）')), 'three answers: ' + replies.join(' | '))
  expect((await admin.textContent('.dbg-answers')).includes('stub-b') || await admin.locator('.dbg-answers .mp-chip').count() > 0, 'the names shown after rating')
  await admin.screenshot({ path: `${SHOTS}/assistant-debug-one.png`, fullPage: true })
  await admin.click(tid('dbg-keep'))
  await admin.waitForSelector(tid('dbg-note'))
  const kept = (await api('GET', '/admin/assistant/eval-cases')).cases.filter(c => !evalsBefore.has(c.id))
  expect(kept.length === 1 && kept[0].source === 'debug' && kept[0].reference, 'kept with the good answer as the reference: ' + JSON.stringify(kept))
  step('one conversation under three sets, side by side and blind; rated, the names shown, kept as an evaluation case')

  // ---- the whole set, with the judge ----
  await admin.click(tid('dbg-mode-batch'))
  await admin.waitForSelector(tid('dbg-brun'))
  await admin.click(tid('dbg-brun'))
  await admin.waitForSelector(tid('dbg-totals'))
  await admin.waitForFunction(() => /跑完/.test(document.querySelector('[data-testid="dbg-totals"] h3')?.textContent ?? ''), null, { timeout: 180000 })
  expect(await admin.locator('.dbg-ttable tbody tr').count() === 3, 'one line per set')
  const judged = await admin.locator('.dbg-ttable tbody tr').first().locator('td').nth(7).textContent()
  expect(/\d/.test(judged), 'the judge scored: ' + judged)
  await admin.click(tid('dbg-f-differs'))
  await admin.waitForFunction(() => document.querySelector('[data-testid="dbg-f-differs"]')?.classList.contains('on'))
  await admin.click(tid('dbg-f-blind'))
  await admin.waitForSelector(tid('dbg-pick'))
  const todo = await admin.textContent(tid('dbg-totals'))
  await admin.locator(tid('dbg-pick')).first().locator('button', { hasText: '一样好' }).click()
  await admin.waitForFunction(t => document.querySelector('[data-testid="dbg-totals"]')?.textContent !== t, todo)
  await admin.locator('.dbg-row').first().locator('button', { hasText: '并排看' }).first().click()
  await admin.waitForSelector('.dbg-row .dbg-answers .dbg-ans[data-cfg]')
  await admin.screenshot({ path: `${SHOTS}/assistant-debug-batch.png`, fullPage: true })
  step('the whole evaluation set under three sets: the totals with the judge, the ones answered differently, a blind pick')

  // ---- a set onto the models tab ----
  await admin.click(tid('dbg-use-2'))
  await admin.waitForSelector(tid('am-filled'))
  await admin.click(tid('am-save'))
  await admin.waitForSelector(tid('am-saved'))
  const used = await api('GET', '/admin/assistant/models')
  expect(used.config.reply.m.model === 'stub-c', 'the set from the debug page is in use: ' + used.config.reply.m.model)
  step('a set from the results is filled into the models tab and saved there')

  // ---- the history, and the token usage page back to the comparison ----
  await admin.click(tid('aa-tab-debug'))
  await admin.click(tid('dbg-mode-history'))
  await admin.waitForSelector('[data-testid="dbg-history"] [data-run]')
  expect(await admin.locator('[data-testid="dbg-history"] [data-run]').count() >= 2, 'both comparisons in the history')
  await admin.locator('[data-testid="dbg-history"] [data-run]').nth(1).click()
  await admin.waitForFunction(() => document.querySelectorAll('.dbg-answers .dbg-ans').length === 3)
  step('the history lists the comparisons and opens one again')

  await admin.goto(BASE + '/admin/ai-usage?feature=assistant_debug')
  await admin.waitForSelector(tid('ai-steps'))
  expect(await admin.locator('[data-testid="ai-steps"] [data-step=judge]').count() === 1, 'the judge is a step of its own')
  await admin.locator('[data-testid="ai-call-list"] tr[data-call]').first().click()
  await admin.waitForSelector(tid('ai-ref-link'))
  await admin.screenshot({ path: `${SHOTS}/assistant-debug-usage.png`, fullPage: true })
  await admin.click(tid('ai-ref-link'))
  await admin.waitForURL(u => u.pathname === '/admin/assistant' && u.searchParams.get('tab') === 'debug')
  await admin.waitForSelector(tid('dbg-totals'))
  step('the token usage page: the debug calls by step, traced back to their comparison')

  // ---- the store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5): what was looked up,
  // the product's card written by the code, and the one offer brought up ----
  await admin.goto(BASE + '/admin/assistant?tab=debug')
  await admin.waitForSelector(tid('dbg-cfg-route-1'))
  await admin.selectOption(tid('dbg-store'), String(store.id))
  await admin.fill(tid('dbg-line-0'), '冰柠檬茶')
  await admin.click(tid('dbg-run'))
  await admin.waitForSelector(`.dbg-answers ${tid('chat-card')}[data-kind=item]`, { timeout: 30000 })
  const offerChips = await admin.locator(tid('dbg-offer')).allTextContents()
  expect(offerChips.some(s => s.includes('满₱200减₱20')), 'the store\'s offers, in the pages\' words: ' + offerChips.join(' | '))
  const offerReply = await admin.locator(`.dbg-answers ${tid('dbg-reply')}`).first().textContent()
  expect(offerReply.includes('冰柠檬茶 标价 ₱69') && offerReply.includes('另外，本店有活动'), 'the product, and one offer brought up: ' + offerReply)
  expect(await admin.isVisible(tid('dbg-mentioned')), 'the offer brought up is marked')
  expect((await admin.locator(`.dbg-answers ${tid('chat-card')}[data-kind=item]`).first().textContent()).includes('₱69'), 'the card shows the price')
  await admin.screenshot({ path: `${SHOTS}/assistant-debug-offers.png`, fullPage: true })
  step('the debug page shows the offers looked up, the product\'s card and the one offer brought up')

  expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
} finally {
  await restore()
  await browser.close()
}
console.log('assistant debug: all good')
})().catch(e => { console.error(e); process.exit(1) })
