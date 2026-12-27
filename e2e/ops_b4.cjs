// 平台运营接口第四批下②的页面 in a real browser (docs/OPS_API_DESIGN.md §23.17).
// A script with an ops key pushes a lead and writes a brief for an editor:
// the inbox marks the lead 接口; the editor's desk has 待我复核 · 来自接口 with
// the brief in it, marked 接口; its page says the API wrote it in their name,
// and the notes say what the API did. 系统 › 汇率 sets the riel to 接口推送
// with a source line; the script pushes a price (取数记录 says 接口推送) and
// reports a wrong one (待确认 says 接口改错 and why; discarded). The riel's
// page says where its price is from. A post of an account with a directory
// card says 平台整理的信息，不是广告; one with a rates card opens /rates/cny-khr.
// Usage: BASE_URL=http://localhost:8080 node e2e/ops_b4.cjs   (seed data, FX_SOURCE=stub)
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
async function login(p, user, password = 'demo1234') {
  await p.goto(BASE + '/admin/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', password)
  await p.click('button.primary')
  // a new editor is shown their backup codes first
  await p.waitForFunction(() => !/\/login$/.test(location.pathname) || document.querySelector('[data-testid=backup-codes-done]'))
  const done = p.locator('[data-testid=backup-codes-done]')
  if (await done.count()) await done.click()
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
  if (method !== 'GET') { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = `e2e-ops4-${stamp}-${++writes}` }
  for (let i = 0; ; i++) {
    const r = await fetch(BASE + '/ops/v1' + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
    const t = await r.text()
    // the fx calls go twice a minute at most (YY88)
    if (r.status === 429 && /RATE_LIMITED/.test(t) && i < 8) { await new Promise(res => setTimeout(res, /\/fx\//.test(path) ? 31000 : 1500)); continue }
    return { status: r.status, body: t ? JSON.parse(t) : {} }
  }
}
const opsOK = async (method, path, body) => {
  const r = await ops(method, path, body)
  if (r.status >= 300) throw new Error(`${method} /ops/v1${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}

// ---- the platform: Makati and the directory open, nothing held first, a key for it all ----
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const rulesBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...rulesBefore, ai_on: false, new_held: 0, post_gap_minutes: 0,
  new: { ...rulesBefore.new, posts: Math.max(rulesBefore.new.posts, 20), comments: Math.max(rulesBefore.new.comments ?? 0, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const ypPH = (await api(admin, 'GET', '/admin/community/yp-countries')).countries.find(c => c.code === 'PH')
await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: 'open' })
const opsRulesBefore = (await api(admin, 'GET', '/admin/ops/rules')).rules
await api(admin, 'PUT', '/admin/ops/rules', { ...opsRulesBefore, check_first: 0, check_share: 0, check_day: 0, yp_trial: 2000, yp_day: 20000,
  news_lead_day: Math.max(opsRulesBefore.news_lead_day ?? 0, 50), news_draft_day: Math.max(opsRulesBefore.news_draft_day ?? 0, 20), off: false })
const keyName = `E2E 第四批 ${stamp}`
const made = await api(admin, 'POST', '/admin/ops/keys', { name: keyName, perms: ['accounts', 'post', 'directory', 'news', 'fx'], account_ids: [], plaza_ids: [],
  allowed_ips: ['127.0.0.1', '::1'], expires_at: new Date(Date.now() + 30 * 86400000).toISOString(), note: '', password: 'demo1234' })
token = made.token
const keyId = made.key.id
step(`the platform: Makati and the directory open, key #${keyId} with news and fx`)

// ---- a lead through the API: the inbox says 接口 ----
const ed = await api(admin, 'POST', '/admin/news/editors', { username: `oe${stamp}`, name: `接口编辑${stamp}`, slug: `oe-${stamp}`, bio: '', avatar: '', can_review: false })
const W = await open({ width: 1440, height: 900 })
await login(W, ed.editor.username, ed.password)
const nsrc = await api(admin, 'POST', '/admin/news/sources', {
  name: `马尼拉公报 e2e${stamp}`, url: `https://bulletin.example/${stamp}/`, rss: '', kind: 'local', country: 'PH', plaza_id: 0, lang: 'en', use: 'link', trust: 'normal', every_min: 60, status: 'ok',
})
// a title of its own each run: one like another of the last two days joins it
const rw = () => Array.from({ length: 7 }, () => 'abcdefghijklmnopqrstuvwxyz'[Math.floor(Math.random() * 26)]).join('')
const leadTitle = `${rw()} ${rw()} ${rw()} ${rw()} ${rw()} e2e${stamp}`
const leads = (await opsOK('POST', '/news/leads', { leads: [{ source_id: nsrc.id, title: leadTitle, url: `https://bulletin.example/${stamp}/night-market`,
  published_at: new Date(Date.now() - 3600000).toISOString(), lang: 'en', summary: 'Stalls open Friday to Sunday, 6 pm to midnight.' }] })).leads
expect(leads[0].status === 'new' && leads[0].lead_id, `the lead: ${JSON.stringify(leads)}`)
await W.goto(BASE + '/admin/news/inbox')
await W.locator(tid('news-inbox')).waitFor()
await W.fill('.nwi form input[type=search]', `e2e${stamp}`)
await W.press('.nwi form input[type=search]', 'Enter')
const lead = W.locator(`${tid('lead')}[data-id="${leads[0].lead_id}"]`)
await lead.waitFor()
expect(await lead.locator(tid('ni-ops')).innerText() === '接口', 'the lead is marked 接口')
expect(await lead.locator(tid('ni-ops')).getAttribute('title') === `运营接口推来的（密钥：${keyName}）`, 'which key, on the mark')
await shot(W, 'ops-b4-inbox')
step(`the inbox: the lead #${leads[0].lead_id} is marked 接口 (key ${keyName})`)

// ---- a brief for the editor: 待我复核 · 来自接口 ----
const sections = (await opsOK('GET', '/news/sections')).sections
const sec = sections.find(s => s.scope === 'global') ?? sections.find(s => s.scope === 'country')
expect(sec, `a section: ${JSON.stringify(sections)}`)
const first = `马卡蒂市政府说，阿亚拉大道夜市本周五开张，每周五到周日晚上六点到午夜，摊位一百多个。编号 ${stamp}。`
const art = (await opsOK('POST', '/news/articles', {
  kind: 'brief', title: `阿亚拉大道夜市周五开张 ${stamp}`, body: [{ t: 'p', x: first }], section: sec.code,
  scope: sec.scope, country: sec.scope === 'country' ? 'PH' : '', editor: ed.editor.slug, lead_id: leads[0].lead_id, ref: `e2e4-${stamp}`,
  sources: [{ name: '马尼拉公报', url: `https://bulletin.example/${stamp}/night-market`, title: 'Night market', use: 'ref' }],
})).article
expect(art.status === 'draft' && art.editor === ed.editor.slug && !art.taken, `the brief: ${JSON.stringify(art)}`)
await opsOK('PUT', `/news/articles/${art.id}`, {
  kind: 'brief', title: `阿亚拉大道夜市本周五开张 ${stamp}`, body: [{ t: 'p', x: first }], section: sec.code,
  scope: sec.scope, country: sec.scope === 'country' ? 'PH' : '', editor: ed.editor.slug, rev: art.rev,
  sources: [{ name: '马尼拉公报', url: `https://bulletin.example/${stamp}/night-market`, title: 'Night market', use: 'ref' }],
})
await W.goto(BASE + '/admin/news')
const quick = W.locator('button.quick[data-view=ops_me]')
await quick.waitFor()
expect((await quick.innerText()).includes('待我复核 · 来自接口'), 'the quick pick')
await quick.click()
const row = W.locator(`${tid('news-desk-row')}[data-id="${art.id}"]`)
await row.waitFor()
expect(await row.locator(tid('news-row-ops')).innerText() === '接口', 'the row is marked 接口')
await shot(W, 'ops-b4-desk')
await W.goto(BASE + `/admin/news/${art.id}`)
const banner = W.locator(tid('nf-ops'))
await banner.waitFor()
const bt = await banner.innerText()
expect(bt.includes('运营接口按你的名字写的草稿') && bt.includes(keyName), `the banner: ${bt}`)
await W.click('[data-side=notes]')
const created = W.locator(`${tid('nf-note')}[data-kind=ops_create]`)
await created.waitFor()
const ct = await created.innerText()
expect(ct.includes(`运营接口 · ${keyName}`) && ct.includes('按你的名字建了这篇草稿'), `the note of the draft: ${ct}`)
expect((await W.locator(`${tid('nf-note')}[data-kind=ops_edit]`).innerText()).includes('改了这篇草稿'), 'the note of the change')
await shot(W, 'ops-b4-edit')
step(`the desk: 待我复核 · 来自接口 lists #${art.id} marked 接口; its page says the API wrote it in my name; the notes say 建稿 and 改稿`)

// ---- 系统 › 汇率: the riel set to 接口推送 ----
const curs = (await api(admin, 'GET', '/admin/fx/currencies')).currencies
const khrBefore = curs.find(c => c.code === 'KHR')
expect(khrBefore && khrBefore.day && khrBefore.per_usd > 0, `the riel: ${JSON.stringify(khrBefore)}`)
const note = `平台整理的参考价，来源：柬埔寨国家银行牌价 e2e${stamp}`
await admin.goto(BASE + '/admin/rates')
await admin.click(tid('fx-tab-currencies'))
await admin.fill(tid('fx-c-search'), 'KHR')
await admin.click(tid('fx-c-edit-KHR'))
await admin.selectOption(tid('fx-c-feed'), 'push')
await admin.fill(tid('fx-c-push-note'), note)
await shot(admin, 'ops-b4-fx-feed')
await admin.click(tid('fx-c-save'))
await admin.locator(tid('fx-c-push-KHR')).waitFor()
expect(await admin.locator(tid('fx-c-push-KHR')).innerText() === '接口推送', 'the riel says 接口推送')
step('系统 › 汇率 › 币种: the riel is 接口推送, with its source line')

// ---- the script pushes a price, and reports a wrong one ----
const v = Math.round(khrBefore.per_usd * 1.01 * 100) / 100
const pushed = await opsOK('PUT', '/fx/rates', { day: khrBefore.day, rates: [{ ccy: 'KHR', per_usd: v }], source_note: `e2e${stamp}` })
expect(pushed.saved === 1 && pushed.rates[0].status === 'saved', `the push: ${JSON.stringify(pushed)}`)
const reason = `e2e${stamp} 牌价抄错了一位`
const fix = (await opsOK('POST', '/fx/corrections', { ccy: 'KHR', day: khrBefore.day, per_usd: v * 1.3, reason }))
expect(fix.held?.status === 'pending' && fix.held.kind === 'fix', `the report: ${JSON.stringify(fix)}`)
await admin.click(tid('fx-tab-fetches'))
const frow = admin.locator(`${tid('fx-fetches')} tr`, { hasText: keyName })
await frow.first().waitFor()
expect((await frow.first().innerText()).includes('接口推送'), 'the push in 取数记录')
await admin.click(tid('fx-tab-held'))
const heldRow = admin.locator(tid('fx-held-KHR'), { hasText: reason })
await heldRow.waitFor()
const byText = await heldRow.locator(tid('fx-held-by-KHR')).innerText()
expect(byText.includes(`接口改错 · ${keyName}`) && byText.includes(`理由：${reason}`), `who held it: ${byText}`)
await shot(admin, 'ops-b4-fx-held')
await heldRow.locator(tid('fx-discard-KHR')).click()
await heldRow.locator('.tag', { hasText: '已丢弃' }).waitFor()
step('the push in 取数记录 (接口推送); the report held as 接口改错 with its reason, then discarded')

// ---- the riel's page says where its price is from ----
const anon = await open({ width: 390, height: 844 })
await anon.goto(BASE + '/rates/cny-khr')
const src = anon.locator(tid('rate-pushed-KHR'))
await src.waitFor()
expect((await src.innerText()).includes(note), `the source line: ${await src.innerText()}`)
await shot(anon, 'ops-b4-rates')
step('/rates/cny-khr: the source says the platform\'s line for the riel')

// ---- posts with cards: a directory entry says 不是广告, a rates card opens its page ----
const acct = (await opsOK('POST', '/accounts/batch', { accounts: [{ ref: `e2e4-${stamp}`, name: `河马生活指南 ${stamp}`, plaza_id: makati.id,
  topic: '本地生活', intro: '整理马卡蒂的店铺和生活信息，每条写了来源。' }] })).results[0].account
expect(acct?.id, 'the account is made')
const osrc = (await api(admin, 'POST', '/admin/ops/sources', { name: `Overture e2e4-${stamp}`, url: 'https://overturemaps.example', kind: 'open', uses: 'summary',
  credit: 'Overture Maps 开放数据', license_note: 'CDLA-Permissive-2.0' })).source
const cats = (await opsOK('GET', '/directory/categories')).categories
const cat = cats.find(c => c.slug === 'chinese-restaurant') ?? cats.find(c => c.mode === 'open' && (c.kinds ?? ['business']).includes('business'))
const tel = `+63 2 8${String(Math.floor(Math.random() * 1000)).padStart(3, '0')} ${String(Math.floor(Math.random() * 10000)).padStart(4, '0')}`
const entry = (await opsOK('POST', '/directory/entries', { kind: 'business', category: cat.slug, name: `四海中餐馆 e2e${stamp}`, phones: [tel],
  address: 'Legaspi Village, Makati', at: [14.5547 + Math.random() * 0.01, 121.0144 + Math.random() * 0.01], source: { id: osrc.id, date: '2026-12-01' }, ref: `e2e4-yp-${stamp}` })).entry
const ypPost = (await opsOK('POST', '/posts', { as: acct.id, body: `马卡蒂新开了一家中餐馆，电话和地址在下面。e2e${stamp}`, source: { id: osrc.id, date: '2026-12-01' },
  cards: [{ kind: 'yp', id: entry.id }] })).post
const fxPost = (await opsOK('POST', '/posts', { as: acct.id, body: `去柬埔寨出差前看一眼人民币换瑞尔的参考价。e2e${stamp}`, source: { id: osrc.id, date: '2026-12-01' },
  cards: [{ kind: 'fx', pair: 'CNY-KHR' }] })).post
expect(ypPost.status === 'published' && fxPost.status === 'published', `the posts: ${JSON.stringify([ypPost.status, fxPost.status])}`)
await anon.goto(BASE + `/p/${ypPost.id}`)
await anon.locator(tid('card-yp')).waitFor()
expect(await anon.locator(tid('post-ops-not-ad')).innerText() === '平台整理的信息，不是广告', 'the directory card\'s post says it is no advertisement')
await shot(anon, 'ops-b4-post-yp')
await anon.goto(BASE + `/p/${fxPost.id}`)
const fxCard = anon.locator(tid('card-fx'))
await fxCard.waitFor()
expect((await fxCard.innerText()).includes('人民币 → 柬埔寨瑞尔'), `the rates card: ${await fxCard.innerText()}`)
expect(await anon.locator(tid('post-ops-not-ad')).count() === 0, 'a rates card is no store\'s')
await shot(anon, 'ops-b4-post-fx')
await fxCard.click()
await anon.waitForURL(u => u.pathname === '/rates/cny-khr')
await anon.locator(tid('rate-pushed-KHR')).waitFor()
step(`post #${ypPost.id} with a directory card says 平台整理的信息，不是广告; post #${fxPost.id}'s rates card 人民币 → 柬埔寨瑞尔 opens /rates/cny-khr`)

// ---- put it all back ----
await opsOK('DELETE', `/posts/${ypPost.id}`)
await opsOK('DELETE', `/posts/${fxPost.id}`)
await opsOK('DELETE', `/directory/entries/${entry.code}`)
const khr = (await api(admin, 'GET', '/admin/fx/currencies')).currencies.find(c => c.code === 'KHR')
await api(admin, 'PUT', '/admin/fx/currencies/KHR', { shown: khr.shown, unit: khr.unit, short: khr.short ?? {}, note: khr.note ?? {}, amounts: khr.amounts ?? [],
  feed: khrBefore.feed, push_note: khrBefore.push_note ?? {} })
await api(admin, 'POST', `/admin/ops/accounts/${acct.id}/close`, { reason: 'e2e 用完了' })
await api(admin, 'POST', `/admin/ops/sources/${osrc.id}/off`, {})
await api(admin, 'POST', `/admin/ops/keys/${keyId}/revoke`, { reason: 'e2e 用完了', password: 'demo1234' })
await api(admin, 'PUT', '/admin/ops/rules', opsRulesBefore)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: phBefore.mode, age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
if (ypPH) await api(admin, 'PUT', '/admin/community/yp-countries', { country_code: 'PH', mode: ypPH.mode })

if (errors.length) {
  console.log(errors.join('\n'))
  throw new Error(`${errors.length} errors on the pages`)
}
await browser.close()
console.log('ops_b4: all good')
})().catch(e => { console.error(e); process.exit(1) })
