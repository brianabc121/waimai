// The platform's side of the assistant's learning in a real browser
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10; docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3),
// on the stand-in models: the "学习" tab with every store's week, the switches and the
// latest; the hard cases collected now; the evaluation of the fixed prompt and the
// learning rules run on a store and opened on the debug page; the models tab saying a
// set was never compared before saving; a new set tried on one store first and stopped;
// the token usage page leading back to the evaluation. Run e2e/assistant.cjs first for a
// store with something learnt. What was there is put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/assistant-learning.cjs   (needs seed data and EMBED_WORKER=true)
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
const dialogs = []
admin.on('dialog', d => { dialogs.push(d.message()); d.accept() })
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
await api('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: 'stub' } })
const stub = JSON.parse(JSON.stringify(modelsBefore.config))
for (const k of ['route', 'summary', 'learn', 'compress']) stub[k].model = 'stub'
for (const k of ['s', 'm', 'l']) stub.reply[k].model = 'stub'
stub.trial.model = ''; stub.judge.model = 'stub-judge'; stub.tiers = 1
await api('PUT', '/admin/assistant/models', { models: stub, note: 'e2e 替身' })
const trialBefore = (await api('GET', '/admin/assistant/models/trial')).trial
expect(!trialBefore || trialBefore.status !== 'running', 'no trial is running before the test')

const restore = async () => {
  const tr = (await api('GET', '/admin/assistant/models/trial')).trial
  if (tr && tr.status === 'running') await api('POST', `/admin/assistant/models/trial/${tr.id}/stop`, {})
  await api('PUT', '/admin/assistant/models', { models: modelsBefore.config, note: 'e2e 还原' })
  await api('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: before.settings?.ASSISTANT_MODEL ?? '', ASSISTANT_EVAL_WEEKLY: before.settings?.ASSISTANT_EVAL_WEEKLY ?? '' } })
}

try {
  const branches = (await api('GET', '/admin/branches')).branches
  const store = branches.find(b => b.slug === 'makati') ?? branches[0]

  // ---- the learning tab ----
  await admin.goto(BASE + '/admin/assistant?tab=learning')
  await admin.waitForSelector(tid('al-kpis'))
  await admin.waitForSelector(tid('al-switches'))
  expect(await admin.isChecked(tid('aa-learn-on')) && await admin.isChecked(tid('aa-memory-on')), 'learning and memory are on')
  expect((await admin.textContent(tid('aa-prompt'))).includes('v'), 'the versions of the prompt and the learning rules')
  // the switches moved here from the settings tab
  await admin.click(tid('aa-tab-settings'))
  await admin.waitForSelector(tid('aa-to-learning'))
  expect(!(await admin.isVisible(tid('aa-learn-on'))), 'the learning switch is no longer on the settings tab')
  await admin.click(tid('aa-to-learning'))
  await admin.waitForSelector(tid('al-switches'))
  // a switch saves at once
  await admin.click(tid('al-weekly'))
  await admin.waitForSelector(tid('al-note'))
  expect((await api('GET', '/admin/assistant')).settings.ASSISTANT_EVAL_WEEKLY === 'false', 'the weekly run is off')
  await admin.click(tid('al-weekly'))
  await admin.waitForFunction(() => document.querySelector('[data-testid="al-weekly"]')?.checked === true)
  step('the learning tab: the week\'s numbers, the switches moved from the settings, saved at once')

  // a store's week and log
  const row = admin.locator(`${tid('al-stores')} tr[data-store]`).first()
  if (await row.count()) {
    await row.click()
    await admin.waitForSelector(tid('al-store'))
    await admin.screenshot({ path: `${SHOTS}/assistant-learning-store.png`, fullPage: true })
    await admin.click(`${tid('al-store')} .dh button`)
    step('a store\'s week and its log of learning')
  } else console.log('  (no store learnt anything this week: run e2e/assistant.cjs first for the store\'s drawer)')

  // ---- the hard cases ----
  await admin.click(tid('al-h-collect'))
  await admin.waitForSelector(tid('al-note'))
  expect(/新收集 \d+ 条/.test(await admin.textContent(tid('al-note'))), 'collected now')
  await admin.click(tid('al-h-f-all'))
  const hard = admin.locator(`${tid('al-hard')} tr[data-hard]`).first()
  if (await hard.count()) {
    await hard.click()
    await admin.waitForSelector('.al-hard-open .aa-line')
    const shown = await admin.textContent(tid('al-hard'))
    expect(!/09\d{9}/.test(shown), 'no phone number in a hard case')
    step('the hard cases: collected, opened, names and numbers masked')
  } else console.log('  (no hard case in the last two days)')

  // ---- the evaluation ----
  await admin.selectOption(tid('al-eval-store'), String(store.id))
  await admin.click(tid('al-eval-run'))
  await admin.waitForSelector(tid('al-eval-rows'), { timeout: 120000 })
  await admin.waitForFunction(() => !document.querySelector('[data-testid="al-eval-run"]')?.disabled, null, { timeout: 120000 })
  const rows = await admin.locator(`${tid('al-eval-rows')} tr`).allTextContents()
  expect(rows.some(r => r.includes('学到不该学的')) && rows.some(r => r.includes('该学的学会了')), 'the learning\'s totals: ' + rows.join(' | '))
  await admin.screenshot({ path: `${SHOTS}/assistant-learning.png`, fullPage: true })
  await admin.setViewportSize({ width: 390, height: 844 })
  await admin.screenshot({ path: `${SHOTS}/assistant-learning-390.png`, fullPage: true })
  const wide = await admin.evaluate(() => document.documentElement.scrollWidth)
  expect(wide <= 392, 'no sideways scroll on a phone: ' + wide)
  await admin.setViewportSize({ width: 1440, height: 900 })
  await admin.click(tid('al-eval-open'))
  await admin.waitForSelector(tid('dbg-totals'))
  await admin.waitForSelector(`${tid('dbg-rows')} .dbg-row`)
  step('the evaluation runs on a store, the learning\'s cases with it, and opens on the debug page')

  // ---- the models tab: never compared, then tried on one store first ----
  await admin.goto(BASE + '/admin/assistant?tab=models')
  await admin.waitForSelector(tid('am-trial'))
  await admin.click(tid('am-model-route'))
  await admin.fill(`${tid('am-model-route-pop')} ${tid('mp-typed')}`, 'stub-x')
  await admin.click(`${tid('am-model-route-pop')} ${tid('mp-use')}`)
  await admin.selectOption(tid('mt-pick'), String(store.id))
  await admin.fill(tid('mt-note'), 'e2e 试用 x')
  await admin.click(tid('mt-start'))
  await admin.waitForSelector(tid('mt-adopt'))
  expect((await admin.textContent(tid('mt-state'))).includes('试用中'), 'on trial')
  expect(await admin.locator(`${tid('am-trial')} tr[data-side]`).count() === 2, 'the two sides')
  await admin.locator(tid('am-trial')).screenshot({ path: `${SHOTS}/assistant-trial.png` })
  dialogs.length = 0
  await admin.click(tid('am-save'))
  await admin.waitForSelector(tid('am-saved'))
  expect(dialogs.some(d => d.includes('还没在调试页比过')), 'saving says it was never compared: ' + dialogs.join(' | '))
  await admin.click(tid('mt-stop'))
  await admin.waitForSelector(tid('mt-start'))
  expect((await admin.textContent(tid('mt-state'))).includes('已停止'), 'stopped')
  step('the models tab: a set tried on one store first and stopped; saving says it was never compared')

  // ---- the token usage page leads back to the evaluation ----
  await admin.goto(BASE + '/admin/ai-usage?feature=assistant_debug')
  await admin.waitForSelector(`${tid('ai-call-list')} tr[data-call]`)
  await admin.locator(`${tid('ai-call-list')} tr[data-call]`).first().click()
  await admin.waitForSelector(tid('ai-ref-link'))
  await admin.click(tid('ai-ref-link'))
  await admin.waitForURL(u => u.pathname === '/admin/assistant' && u.searchParams.get('tab') === 'debug')
  await admin.waitForSelector(tid('dbg-totals'))
  step('the token usage page leads back to the evaluation')

  expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
} finally {
  await restore()
  await browser.close()
}
console.log('assistant learning: all good')
})().catch(e => { console.error(e); process.exit(1) })
