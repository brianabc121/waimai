// Chain stores, fifth batch, lower ① (docs/CHAIN_DESIGN.md §13, §24.20; rule
// LS14), in a real browser. A merchant of its own with two stores in the
// Philippines. The head office's 设置 → 下发设置 shows what each store has
// now; the boss locks the tax at 12% included, the packaging fee at ₱15 and
// payment to cash only, suggests a 5% service charge, saves (nothing at the
// stores yet), previews and hands it down. At BGC 店 the settings page shows
// 总部锁定 on the tax and the packaging fee with their boxes greyed, the pay
// card locked, and the service charge changed to 8% there shows what the head
// office suggests. Back at the head office the next preview keeps BGC 店's 8%
// unless the boss ticks putting it back; handed down that way, BGC 店 has 5%
// again. Lower ②: the head office writes a question every store's message
// assistant uses (live at once, no hand-down) and locks the assistant off;
// BGC 店's assistant page shows the switch locked and its knowledge tab the
// head office's question, read-only. 店铺模板第二批下 (docs/STORE_THEME_DESIGN.md
// §17.9): the head office locks the delivery page's look "as 总店 has it";
// at BGC 店 the templates page marks it 总部统一 with no other template to
// pick, and the editor keeps the colours and blocks as they are but lets
// BGC 店 pick its own goods into the 推荐商品 block and publish them; any
// other look is refused. 商家端普通版和进阶功能第二批④ (docs/MERCHANT_FEATURES_DESIGN.md
// §10): the 进阶功能 panel folds what is left to the stores; 排队叫号 locked
// off and 会员管理 off, previewed (会员管理 skipped while 定向发送 needs it)
// and handed down; at BGC 店 the 进阶功能 page greys 排队叫号 off and has
// 店铺装修 locked on with the look. The records, and a phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_settings.cjs   (needs seed data)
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
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'lsg-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsg${tag}`
const CHAIN = `E2E 设置下发 ${tag}`

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elsg-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2elsg-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.close()
async function signIn(user, viewport = { width: 1440, height: 900 }) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await page.waitForTimeout(10000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
  return page
}

const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
// the two stores start different: 总店 no tax, BGC 店 10% on top
for (const [id, name, tax, incl] of [[mainID, '总店', 0, true], [bgcID, 'BGC 店', 1000, false]]) {
  must(await api(boss, 'PUT', `/merchant/branches/${id}/settings`, { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
    open_time: '00:00', close_time: '00:00', tax_rate_bp: tax, tax_inclusive: incl, prep_minutes: 30 }), `${name} settings`)
}

// ---- 设置 → 下发设置: what the stores have now ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-settings'))
await boss.locator(tid('hq-settings')).waitFor()
await boss.locator(`${tid('hq-st-row')}[data-key="assist"]`).waitFor()
ok(await boss.locator(tid('hq-st-row')).count() === 15, `fifteen settings: ${await boss.locator(tid('hq-st-row')).count()}`)
const rowOf = (k) => boss.locator(`${tid('hq-st-row')}[data-key="${k}"]`)
const now = await text(boss, `${tid('hq-st-row')}[data-key="tax"] ${tid('hq-st-now')}`)
ok(/0%（含税）/.test(now) && /10%（另加）/.test(now), `each store's tax now: ${now}`)
ok(await boss.locator(`${tid('hq-st-records')} .ox-empty`).count() === 1, 'nothing handed down yet')
await shot(boss, 'lsg01-page')
step('下发设置: 15 项 (另有进阶功能一块), 各店现在 (税率 0% 含税 · 1 家, 10% 另加 · 1 家), 还没下发过')

// ---- the template: tax, packaging and payment locked, the service charge suggested ----
await rowOf('tax').locator('[data-mode="lock"]').click()
await rowOf('tax').locator('[data-f="pct"]').fill('12')
await rowOf('tax').locator('[data-f="inclusive"]').check()
await rowOf('packaging').locator('[data-mode="lock"]').click()
await rowOf('packaging').locator('[data-f="amount"]').fill('15')
await rowOf('service').locator('[data-mode="suggest"]').click()
await rowOf('service').locator('[data-f="pct"]').fill('5')
await rowOf('pay').locator('[data-mode="lock"]').click()
await rowOf('pay').locator('[data-f="cash"]').check()
await rowOf('pay').locator('[data-f="card"]').uncheck()
ok(await rowOf('hours').locator('[data-mode="lock"]').count() === 0, 'opening hours cannot be locked')
await boss.click(tid('hq-st-save'))
await boss.locator(tid('hq-st-notice')).waitFor()
await boss.locator(tid('hq-st-unpublished')).waitFor()
const bgcNow = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/hq-settings`), 'BGC 店 hq settings')
ok(Object.keys(bgcNow.locks).length === 0, `saving changes no store: ${JSON.stringify(bgcNow)}`)
step('锁定 税率 12% 含税、包装费 ₱15、付款只收现金, 建议 服务费 5%; 营业时间只能建议; 保存后门店还没变 (改了还没下发)')

// ---- the preview and the hand-down ----
await boss.click(tid('hq-st-preview'))
await boss.locator(tid('hq-st-drawer')).waitFor()
const line = (store, k) => boss.locator(`${tid('hq-st-store')}[data-store="${store}"] ${tid('hq-st-line')}[data-key="${k}"]`)
ok(await line(bgcID, 'tax').getAttribute('data-action') === 'set', 'BGC 店 tax changes')
ok(/10%（另加）/.test(await line(bgcID, 'tax').innerText()) && /12%（含税）/.test(await line(bgcID, 'tax').innerText()), 'BGC 店 tax before and after')
ok(await line(mainID, 'pay').getAttribute('data-action') === 'set', '总店 payment changes')
ok(/2 家门店改 8 项/.test(await text(boss, tid('hq-st-sum'))), `the sum: ${await text(boss, tid('hq-st-sum'))}`)
await shot(boss, 'lsg02-preview')
await boss.click(tid('hq-st-publish'))
await boss.locator(`${tid('hq-st-notice')}:has-text("已下发")`).waitFor()
await boss.locator(tid('hq-st-record')).first().waitFor()
ok(await boss.locator(tid('hq-st-unpublished')).count() === 0, 'nothing left to hand down')
step('预览: BGC 店 税率 10% 另加 → 12% 含税; 2 家门店改 8 项; 下发, 记录一条')

// ---- at BGC 店: the locks greyed, the pay card locked, a suggestion changed ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/settings')
await boss.locator('[data-hq="tax"]').waitFor()
ok(/总部锁定/.test(await text(boss, '[data-hq="tax"]')) && /总部锁定/.test(await text(boss, '[data-hq="packaging"]')), 'tax and packaging locked')
ok(await boss.locator('input[name="tax"]').isDisabled() && await boss.locator('input[name="packaging"]').isDisabled(), 'their boxes greyed')
ok(await boss.locator('input[name="tax"]').inputValue() === '12' && await boss.locator('input[name="packaging"]').inputValue() === '15', '12% and ₱15 written in')
ok(await boss.locator('input[name="service"]').inputValue() === '5' && !(await boss.locator('input[name="service"]').isDisabled()), 'the suggested 5% may change')
await boss.locator(`${tid('pay-settings')} [data-hq="pay"]`).waitFor()
ok(await boss.locator(tid('pay-set-card')).isDisabled() && !(await boss.locator(tid('pay-set-card')).isChecked()), 'the card box locked off')
await boss.fill('input[name="service"]', '8')
await boss.click(tid('settings-save'))
await boss.locator('.banner.ok').first().waitFor()
await boss.locator('[data-hq="service"]').waitFor()
ok(/总部建议 5%/.test(await text(boss, '[data-hq="service"]')), `the head office's suggestion shown: ${await text(boss, '[data-hq="service"]')}`)
// the API turns a locked value away too
const s = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/menu`), 'BGC 店').branch
const tried = await api(boss, 'PUT', `/merchant/branches/${bgcID}/settings`, { name: s.name, accept_timeout_minutes: 10, delivery_enabled: true,
  pickup_enabled: true, open_time: '00:00', close_time: '00:00', tax_rate_bp: 0, tax_inclusive: true, packaging_fee: 1500, service_charge_bp: 800, prep_minutes: 30 })
ok(tried.status === 409 && tried.body?.error?.code === 'HQ_SETTING', `a locked tax refused: ${JSON.stringify(tried)}`)
await shot(boss, 'lsg03-store')
step('BGC 店 设置: 税率、包装费 “总部锁定” 灰着 (12%、₱15), 付款方式卡锁定不收刷卡; 服务费改 8% 能保存, 旁边显示“总部建议 5%”; 接口改税率报 HQ_SETTING')

// ---- the next preview keeps the store's 8% unless put back ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.goto(BASE + '/hq/settings')
await boss.locator(tid('hq-settings')).waitFor()
await rowOf('accept').locator('[data-mode="suggest"]').click()
await rowOf('accept').locator('[data-f="minutes"]').fill('8')
await boss.click(tid('hq-st-save'))
await boss.locator(tid('hq-st-unpublished')).waitFor()
await boss.click(tid('hq-st-preview'))
await boss.locator(tid('hq-st-drawer')).waitFor()
ok(await line(bgcID, 'service').getAttribute('data-action') === 'kept', 'BGC 店 service kept')
ok(/保留 1 项/.test(await text(boss, tid('hq-st-sum'))), `one kept: ${await text(boss, tid('hq-st-sum'))}`)
await shot(boss, 'lsg04-kept')
await boss.check(tid('hq-st-override'))
await boss.locator(`${tid('hq-st-store')}[data-store="${bgcID}"] ${tid('hq-st-line')}[data-key="service"][data-action="set"]`).waitFor()
await boss.click(tid('hq-st-publish'))
await boss.locator(`${tid('hq-st-notice')}:has-text("已下发")`).waitFor()
await boss.locator(tid('hq-st-record')).nth(1).waitFor()
ok(/改回门店改过的/.test(await text(boss, tid('hq-st-record'))), 'the latest record put the stores\' own back')
const after = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/menu`), 'BGC 店 after').branch
ok(after.service_charge_bp === 500 && after.accept_timeout_minutes === 8, `BGC 店 has 5% and 8 minutes: ${after.service_charge_bp} ${after.accept_timeout_minutes}`)
await boss.click(tid('hq-st-view'))
await boss.locator(`${tid('hq-st-drawer')} ${tid('hq-st-line')}`).first().waitFor()
await shot(boss, 'lsg05-record')
step('再下发: 接单超时建议 8 分钟; BGC 店 改过的服务费 8% 默认保留, 勾“门店改过的建议值也改回总部的”后改回 5%; 记录标“改回门店改过的”')

// ---- 5下②: a head-office question for every store, the assistant switch locked off ----
await boss.click(`${tid('hq-st-drawer')} .ckdesk-h button`)
await boss.locator(tid('hq-st-drawer')).waitFor({ state: 'detached' })
await boss.click(tid('hq-af-add'))
await boss.fill(tid('hq-af-q'), '可以开发票吗')
await boss.fill(tid('hq-af-a'), '可以，下单时在备注写抬头和税号，各店都能开。')
await boss.click(tid('hq-af-save'))
await boss.locator(tid('hq-af-note')).waitFor()
await boss.locator(tid('hq-af-item')).first().waitFor()
ok(/1 \/ 100 条/.test(await text(boss, tid('hq-af-count'))), `one of 100: ${await text(boss, tid('hq-af-count'))}`)
const kb = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/assistant/knowledge`), 'BGC 店 knowledge')
ok(kb.hq?.length === 1 && kb.hq[0].question === '可以开发票吗', `live at the stores without a hand-down: ${JSON.stringify(kb.hq)}`)
await rowOf('assist').locator('[data-mode="lock"]').click()
await rowOf('assist').locator('[data-f="on"]').uncheck()
ok(await rowOf('assist').locator('[data-f="when"]').isDisabled(), 'no when for an assistant that is off')
// not saved first: the preview is of what is on screen, which it saves (review 5b80f72 F06-3)
await boss.click(tid('hq-st-preview'))
await boss.locator(tid('hq-st-drawer')).waitFor()
ok(await line(bgcID, 'assist').getAttribute('data-action') === 'set' && await line(mainID, 'assist').getAttribute('data-action') === 'set', 'both assistants change')
ok(/开启 · 立即接待/.test(await line(bgcID, 'assist').innerText()) && /关闭/.test(await line(bgcID, 'assist').innerText()), 'on → off')
await shot(boss, 'lsg06-assist')
await boss.click(tid('hq-st-publish'))
await boss.locator(tid('hq-st-record')).nth(2).waitFor()
step('总部通用问答写一条 (1 / 100 条), 门店不用下发就能读到; 消息助手开关锁定“关闭”, 预览 两家 开启 · 立即接待 → 关闭, 下发')

// ---- at BGC 店: the assistant locked off, the head office's question read-only ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/assistant')
await boss.locator('[data-hq="assist"]').waitFor()
ok(/总部锁定/.test(await text(boss, '[data-hq="assist"]')), 'the switch marked locked')
ok(await boss.locator(tid('as-enabled')).isDisabled() && !(await boss.locator(tid('as-enabled')).isChecked()), 'the switch greyed off')
await boss.fill(tid('as-name'), '小河')
await boss.click(tid('as-save'))
await boss.locator(tid('as-note')).waitFor()
const st = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/assistant`), 'BGC 店 assistant').settings
ok(st.enabled === false && st.name === '小河', `the name is the store's own: ${JSON.stringify(st)}`)
const turnOn = await api(boss, 'PUT', `/merchant/branches/${bgcID}/assistant`, { ...st, enabled: true })
ok(turnOn.status === 409 && turnOn.body?.error?.code === 'HQ_SETTING', `turning it on refused: ${JSON.stringify(turnOn)}`)
await shot(boss, 'lsg07-store-assist')
await boss.click(tid('as-tab-knowledge'))
await boss.click(tid('kb-view-faqs'))
await boss.locator(tid('kb-hq-item')).first().waitFor()
ok(/可以开发票吗/.test(await text(boss, tid('kb-hq'))) && /总部/.test(await text(boss, tid('kb-hq-item'))), 'the head office question listed, tagged')
ok(await boss.locator(`${tid('kb-hq')} button`).count() === 0, 'nothing to edit on it')
await shot(boss, 'lsg08-store-kb')
step('BGC 店 消息助手: 开关“总部锁定”灰着关闭, 名字改“小河”能保存, 接口打开报 HQ_SETTING; 知识库 问答里列出总部通用问答 (标“总部”, 不能改)')

// ---- 店铺模板第二批下: the delivery page's look locked as 总店 has it ----
// 总店's page on the starter template (a test server's, THEME_DEV); BGC 店 has goods of its own
must(await api(boss, 'PUT', `/merchant/branches/${mainID}/themes/delivery`, { theme: 'starter', version: '', preset: 'default', settings: {}, sections: [
  { id: 'hello', type: 'hello', settings: { title: '全连锁同一个样子' } },
  { id: 'picks', type: 'picks', settings: { title: '本店推荐', items: [] } },
  { id: 'goods', type: 'goods' }] }), '总店 look')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/themes/delivery/publish`), '总店 publishes')
const bgcCat = must(await api(boss, 'POST', `/merchant/branches/${bgcID}/categories`, { name: '招牌' }), 'a category').id
const fried = must(await api(boss, 'POST', `/merchant/branches/${bgcID}/items`, { category_id: bgcCat, name: '招牌炒饭', price: 18000,
  published: true, delivery_available: true, pickup_available: true }), '招牌炒饭').id
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.goto(BASE + '/hq/settings')
await rowOf('theme_delivery').waitFor()
const looksNow = await text(boss, `${tid('hq-st-row')}[data-key="theme_delivery"] ${tid('hq-st-now')}`)
ok(/起步 · 默认/.test(looksNow) && /经典/.test(looksNow), `each store's look now: ${looksNow}`)
await rowOf('theme_delivery').locator('[data-mode="lock"]').click()
const lookSel = rowOf('theme_delivery').locator('[data-f="look"]')
const asMain = (await lookSel.locator('option').allInnerTexts()).find(o => o.startsWith('照 总店'))
ok(asMain && /起步 · 默认/.test(asMain), `the look as 总店 has it offered: ${asMain}`)
await lookSel.selectOption({ label: asMain })
await boss.click(tid('hq-st-preview'))
await boss.locator(tid('hq-st-drawer')).waitFor()
ok(await line(bgcID, 'theme_delivery').getAttribute('data-action') === 'set' && await line(mainID, 'theme_delivery').getAttribute('data-action') === 'same',
  'BGC 店 changes, 总店 has it')
ok(/经典/.test(await line(bgcID, 'theme_delivery').innerText()) && /起步 · 默认/.test(await line(bgcID, 'theme_delivery').innerText()), 'BGC 店 classic → starter')
await shot(boss, 'lsg10-theme')
await boss.click(tid('hq-st-publish'))
await boss.locator(tid('hq-st-record')).nth(3).waitFor()
step('店铺页面模板: 外卖页面锁定“照 总店 的样子：起步 · 默认”; 预览 BGC 店 经典 → 起步, 总店 一样; 下发')

// ---- at BGC 店: 总部统一, only its own picks ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/templates')
const dcard = boss.locator('[data-card="0-delivery"]')
await dcard.locator('[data-hq="lock"]').waitFor()
ok(await dcard.locator('[data-test=hq-note]').count() === 1 && await dcard.locator('[data-test=change]').count() === 0, 'no other template for the delivery page')
ok(await boss.locator('[data-card="0-qr"] [data-test=change]').count() === 1, 'the QR menu is the store\'s own')
await shot(boss, 'lsg11-store-templates')
await dcard.locator('[data-test=edit]').click()
await boss.locator('[data-test=hq-locked]').waitFor()
ok(await boss.locator('[data-preset]').count() === 0 && await boss.locator('[data-tab=words]').count() === 0, 'no colours, no words to change')
await boss.click('[data-tab=blocks]')
await boss.locator('[data-block=picks]').waitFor()
ok(await boss.locator('[data-test=up], [data-test=block-on], [data-add]').count() === 0, 'the blocks stay as they are')
await boss.click('[data-block=picks] [data-test=block-head]')
ok(await boss.locator('[data-block=picks] [data-setting=title] input').isDisabled(), 'the head office\'s words greyed')
await boss.click('[data-block=picks] [data-test=pick-items]')
await boss.locator(`[data-block=picks] [data-goods="${fried}"] input`).check()
const bgcFrame = boss.frameLocator('iframe[data-test=frame]')
await bgcFrame.locator(`[data-hm-section=picks] [data-hm=item][data-id="${fried}"]`).waitFor()
await boss.waitForSelector('[data-test=draft-status].warn')
await shot(boss, 'lsg12-editor-locked')
await boss.click('[data-test=publish]')
await boss.click('[data-test=chk-publish]')
await boss.locator('[data-test=tpl-notice]').waitFor()
const bgcLook = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/themes`), 'BGC 店 looks').channels.find(c => c.channel === 'delivery')
ok(bgcLook.hq === 'lock' && bgcLook.published.theme === 'starter' && bgcLook.published.sections.find(x => x.id === 'hello').settings.title === '全连锁同一个样子' &&
  String(bgcLook.published.sections.find(x => x.id === 'picks').settings.items) === String(fried), `BGC 店's page: ${JSON.stringify(bgcLook.published)}`)
const classic = await api(boss, 'PUT', `/merchant/branches/${bgcID}/themes/delivery`, { theme: 'classic', version: '', preset: 'red', settings: {}, sections: [] })
ok(classic.status === 409 && classic.body?.error?.code === 'HQ_SETTING', `another look refused: ${JSON.stringify(classic)}`)
await boss.goto(BASE + '/merchant/templates?tab=market&channel=delivery')
await boss.locator('[data-test=market-locked]').waitFor()
step('BGC 店 模板: 外卖页面“总部统一”, 没有“换模板”, 扫码点单还是自己的; 装修页没有配色和文字, 区块不能排和关, 推荐商品里挑了自己的招牌炒饭并发布; 接口换经典报 HQ_SETTING; 模板市场提示总部统一了')

// ---- 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §10): 排队叫号 locked off, 会员管理 off ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.goto(BASE + '/hq/settings')
await boss.locator(tid('hq-sf')).waitFor()
const fRow = (k) => boss.locator(`${tid('hq-sf-row')}[data-key="f.${k}"]`)
ok(await fRow('queue').count() === 0, 'features left to the stores are folded')
await boss.click(tid('hq-sf-more'))
await fRow('queue').waitFor()
ok(/2 \/ 2 家打开/.test(await text(boss, `${tid('hq-sf-row')}[data-key="f.queue"] ${tid('hq-sf-now')}`)), 'both stores have the queue on')
ok(await fRow('queue').locator('[data-f="lock"]').isDisabled(), 'nothing to lock while left to the stores')
await fRow('queue').locator('[data-f="tmpl"]').selectOption('off')
await fRow('queue').locator('[data-f="lock"]').check()
await fRow('members').locator('[data-f="tmpl"]').selectOption('off')
await boss.click(tid('hq-st-preview'))
await boss.locator(tid('hq-st-drawer')).waitFor()
ok(await line(bgcID, 'f.queue').getAttribute('data-action') === 'set' && /排队叫号/.test(await line(bgcID, 'f.queue').innerText()), 'BGC 店 queue turned off')
ok(await line(mainID, 'f.members').getAttribute('data-action') === 'skipped' && /定向发送要用到它/.test(await line(mainID, 'f.members').innerText()),
  `会员管理 skipped while 定向发送 needs it: ${await line(mainID, 'f.members').innerText()}`)
await shot(boss, 'lsg13-features-preview')
await boss.click(tid('hq-st-publish'))
await boss.locator(tid('hq-st-record')).nth(4).waitFor()
await fRow('members').waitFor()
ok(await fRow('members').locator(tid('hq-sf-skipped')).count() === 2, 'both stores skipped for 会员管理, on the row')
ok(/0 \/ 2 家打开/.test(await text(boss, `${tid('hq-sf-row')}[data-key="f.queue"] ${tid('hq-sf-now')}`)), 'the queue off at both')
await shot(boss, 'lsg14-features')
step('进阶功能: 各店自己定的收起来; 排队叫号 锁定关闭、会员管理 关闭; 预览 BGC 店 排队叫号 改, 会员管理 跳过“定向发送要用到它”; 下发后这一行标两家跳过, 排队叫号 0 / 2 家打开')

// ---- at BGC 店: 排队叫号 greyed off, 店铺装修 on with the look the head office locks ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/features')
const qRow = boss.locator(`${tid('feature-row')}[data-feature="queue"]`)
await qRow.waitFor()
ok(await qRow.getAttribute('data-on') === 'false' && /总部统一关闭/.test(await qRow.locator(tid('feature-locked')).innerText()), 'the queue locked off')
ok(await qRow.locator(tid('feature-switch')).isDisabled(), 'its switch greyed')
const dRow = boss.locator(`${tid('feature-row')}[data-feature="decor"]`)
ok(/总部统一打开/.test(await dRow.locator(tid('feature-locked')).innerText()), '店铺装修 locked on: the look is the head office\'s')
ok(await boss.locator(`${tid('feature-row')}[data-feature="members"] ${tid('feature-locked')}`).count() === 0, '会员管理 the store\'s own')
const qOn = await api(boss, 'POST', `/merchant/branches/${bgcID}/features/queue`, { on: true })
ok(qOn.status === 409 && qOn.body?.error?.code === 'FEATURE_LOCKED', `turning the queue on refused: ${JSON.stringify(qOn)}`)
await shot(boss, 'lsg15-store-features')
step('BGC 店 进阶功能: 排队叫号“总部统一关闭”开关灰着, 店铺装修“总部统一打开”(总部锁了外卖页面模板), 会员管理自己定; 接口打开排队叫号报 FEATURE_LOCKED')

// ---- on a phone ----
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.locator(tid('hq-home')).waitFor()
await phone.goto(BASE + '/hq/settings')
await phone.locator(`${tid('hq-st-row')}[data-key="tax"]`).waitFor()
await shot(phone, 'lsg09-phone')
step('手机上也能看')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain settings e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
