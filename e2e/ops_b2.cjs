// 平台运营接口第二批的页面 in a real browser (docs/OPS_API_DESIGN.md §23.7).
// The platform registers a source on 冷启动 › 来源; a script with an ops key
// writes a post as an account naming it, with AI's help: Ann reads under it
// “经 … 授权（2026-12-20）”, the original's link and “AI 辅助生成，平台已核对”,
// the plaza's card says AI too. A batch of two is done by the worker: 冷启动 ›
// 批量任务 shows it and what came of each, 运营内容 lists the posts, 总览 counts
// the city's day, 运营号 the account's week, 来源 the posts naming it. Someone
// not signed in asks from the post's “⋯” that it be taken down: the form is
// filled in with which post, a post of a customer is not taken, and the request
// waits on 冷启动 › 删除请求. On 运营密钥 the key gets a webhook address, its
// secret shown once, taken away again; 接口说明 lists /ops/v1. 社区 › 用户 marks
// the account 平台运营号.
// Usage: BASE_URL=http://localhost:8080 node e2e/ops_b2.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data, headers = {}) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
const stamp = Date.now() % 100000
// the script: the key in the header, every write with its Idempotency-Key
let token = ''
let writes = 0
async function ops(method, path, body) {
  const headers = { Authorization: 'Bearer ' + token }
  if (method !== 'GET') { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = `e2e-ops2-${stamp}-${++writes}` }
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
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const phoneSize = { width: 390, height: 844 }
const until = async (what, fn, ms = 10000) => {
  for (const end = Date.now() + ms; Date.now() < end;) { if (await fn()) return; await new Promise(r => setTimeout(r, 300)) }
  throw new Error('waited in vain: ' + what)
}

// ---- the platform: customers write in Makati, an account's posts not held first ----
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
const opsRulesBefore = (await api(admin, 'GET', '/admin/ops/rules')).rules
await api(admin, 'PUT', '/admin/ops/rules', { ...opsRulesBefore, check_first: 0, check_share: 0, check_day: 0, comment_gap: 0, off: false })
const made = await api(admin, 'POST', '/admin/ops/keys', { name: `E2E 第二批 ${stamp}`, perms: ['accounts', 'feed', 'comment', 'post'], account_ids: [], plaza_ids: [],
  allowed_ips: ['127.0.0.1', '::1'], expires_at: new Date(Date.now() + 30 * 86400000).toISOString(), note: '', password: 'demo1234' })
token = made.token
const keyId = made.key.id
const acct = (await opsOK('POST', '/accounts/batch', { accounts: [{ ref: `e2e2-${stamp}`, name: `河马新闻速递 ${stamp}`, plaza_id: makati.id,
  topic: '本地新闻', intro: '整理马尼拉的本地新闻，每条写了来源。' }] })).results[0].account
expect(acct?.id, 'the account is made')
step(`the platform: Makati open, nothing held first, key #${keyId}, account ${acct.name}`)

// ---- 冷启动 › 来源: a licensed source ----
await admin.goto(BASE + '/admin/community/cold-start')
await admin.locator(tid('ocs-overview')).waitFor()
await admin.click(tid('ocs-t-sources'))
await admin.locator(tid('ocs-source-list')).waitFor()
const srcName = `菲华日报 e2e${stamp}`
await admin.click(tid('ocs-s-new'))
await admin.fill(tid('ocs-s-name'), srcName)
await admin.fill(tid('ocs-s-url'), 'https://news.example.com')
await admin.selectOption(tid('ocs-s-kind'), 'licensed')
await admin.selectOption(tid('ocs-s-uses'), 'summary')
expect(await admin.locator(tid('ocs-s-domains')).count() === 0, 'no domains unless pictures are pulled')
await admin.fill(tid('ocs-s-credit'), '菲华日报')
await admin.fill(tid('ocs-s-license'), `e2e 授权书 ${stamp}，合同在共享盘`)
await admin.click(tid('ocs-s-save'))
const srow = admin.locator(`[data-source="${srcName}"]`)
await srow.waitFor()
expect(await srow.locator(tid('ocs-s-state')).innerText() === '能用', 'the source is in use')
const src = (await api(admin, 'GET', '/admin/ops/sources')).sources.find(s => s.name === srcName)
expect(src && src.credit === '菲华日报' && src.kind === 'licensed', `the source is saved: ${JSON.stringify(src)}`)
step(`冷启动 › 来源: ${srcName} registered as licensed, a summary and a link`)

// ---- the script writes a post naming it, with AI's help ----
const one = await opsOK('POST', '/posts', { as: acct.id, body: `马卡蒂市政府下周一起换发新的居住证明，带护照和租约。e2e${stamp}`, kind: 'info', ai: true,
  source: { id: src.id, url: `https://news.example.com/2026/12/20/${stamp}`, date: '2026-12-20' } })
expect(one.post.status === 'published', `the post is out: ${JSON.stringify(one.post)}`)
const postId = one.post.id

const ann = await open(phoneSize)
await ann.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
await ann.waitForURL(u => u.pathname === '/account/login')
await ann.fill(tid('login-phone'), phone())
await ann.check(tid('login-agree'))
await ann.click(tid('login-send'))
await ann.waitForURL(u => u.pathname === '/me')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `安妮${stamp}`, age_min: 0 })
const annPost = (await api(ann, 'POST', '/customer/posts', { body: `Makati 哪里有好吃的早餐？ e2e${stamp}`, photos: [], topic: 'ask', order_no: '', items: [], plaza_id: makati.id })).id

await ann.goto(BASE + `/p/${postId}`)
const line = ann.locator(tid('post-ops-src'))
await line.waitFor()
const lineText = await line.innerText()
expect(lineText.includes('经 菲华日报 授权（2026-12-20）'), `the source under the post: ${lineText}`)
const orig = line.locator('a', { hasText: '原文' })
expect(await orig.getAttribute('href') === `https://news.example.com/2026/12/20/${stamp}` && /nofollow/.test(await orig.getAttribute('rel') ?? ''), 'the original, not followed')
expect(await ann.locator(tid('post-ops-ai')).innerText() === 'AI 辅助生成，平台已核对', 'the AI label')
await shot(ann, 'ops-b2-source')
await ann.goto(BASE + '/plaza/ph/makati?tab=new')
await until('its card in the city', async () => await ann.locator(`${tid('plaza-card')}[data-id="${postId}"]`).count() > 0)
expect(await ann.locator(`${tid('plaza-card')}[data-id="${postId}"] ${tid('card-ai')}`).innerText() === 'AI 辅助生成', 'the card says AI too')
step(`Ann reads under post #${postId}: 经 菲华日报 授权（2026-12-20）· 原文, and AI 辅助生成，平台已核对; the card says AI`)

// ---- a batch of two, done by the worker ----
const job = (await opsOK('POST', '/jobs', { note: `e2e ${stamp}`, items: [1, 2].map(n => ({ as: acct.id, kind: 'info', ref: `e2e2-${stamp}-${n}`,
  body: `第 ${n} 条：马尼拉轻轨 ${n} 号线本周末停运检修，改坐巴士。e2e${stamp}`, source: { id: src.id, url: `https://news.example.com/lrt/${stamp}/${n}`, date: '2026-12-21' } })) })).job
await until('the batch is done', async () => (await opsOK('GET', `/jobs/${job.id}`)).job.status === 'done', 90000)
await admin.click(tid('ocs-t-jobs'))
const jrow = admin.locator(`[data-job="${job.id}"]`)
await jrow.waitFor()
expect(await jrow.locator(tid('ocs-job-state')).innerText() === '做完', 'the batch is done on the page')
await jrow.click()
await admin.locator(tid('ocs-job-items')).waitFor()
await until('its two items', async () => await admin.locator(`${tid('ocs-job-items')} [data-item=ok]`).count() === 2)
await shot(admin, 'ops-b2-job')
step(`冷启动 › 批量任务: batch #${job.id} done, both items posted`)

await admin.click(tid('ocs-t-posts'))
await admin.locator(`${tid('ocs-post-list')} [data-post="${postId}"]`).waitFor()
await until('the three posts of the account', async () => await admin.locator(`${tid('ocs-post-list')} tr[data-post]`).filter({ hasText: acct.name }).count() >= 3)
step('冷启动 › 运营内容: the three posts listed')

await admin.click(tid('ocs-t-overview'))
const city = admin.locator(`${tid('ocs-ov-cities')} [data-plaza="Makati"]`)
await city.waitFor()
const today = Number((await city.locator(tid('ocs-ov-today')).innerText()).split('/')[0].trim())
expect(today >= 3, `the city's day counts the posts: ${today}`)
await city.click()
await admin.locator(tid('ocs-ov-days')).getByText('Makati').waitFor()
await shot(admin, 'ops-b2-overview')
step(`冷启动 › 总览: Makati ${today} posts of the accounts today, its 56 days drawn`)

await admin.click(tid('ocs-t-accounts'))
const arow = admin.locator(`[data-account="${acct.handle}"]`)
await arow.waitFor()
await until('the week of the account', async () => (await arow.innerText()).includes('3 / 0'))
expect((await arow.locator(tid('ocs-account-watch')).innerText()).trim() === '0 / 0', 'nobody reported or blocked it')
await admin.click(tid('ocs-t-sources'))
await until('the source names three posts', async () => (await srow.locator('td.num').innerText()).trim() === '3')
step('冷启动 › 运营号: 3 posts this week, nobody reported or blocked it; 来源: 3 posts name it')

// ---- someone not signed in asks it be taken down ----
const anon = await open(phoneSize)
await anon.goto(BASE + `/p/${postId}`)
await anon.locator(tid('post-more')).first().click()
await anon.click(tid('post-takedown'))
await anon.waitForURL(u => u.pathname === '/about/ops-accounts/takedown')
expect(await anon.inputValue(tid('ops-td-what')) === String(postId), 'the form knows which post')
await anon.check('[data-reason=work]')
await anon.fill(tid('ops-td-body'), `这是我写的新闻稿，没有授权给平台。e2e${stamp}`)
await anon.fill(tid('ops-td-email'), `writer${stamp}@example.com`)
await shot(anon, 'ops-b2-takedown')
await anon.click(tid('ops-td-send'))
await anon.locator(tid('ops-td-sent')).waitFor()
expect((await anon.locator(tid('ops-td-sent')).innerText()).includes(`writer${stamp}@example.com`), 'it says where the answer goes')
await anon.goto(BASE + `/about/ops-accounts/takedown?kind=post&id=${annPost}`)
await anon.check('[data-reason=mine]')
await anon.fill(tid('ops-td-body'), '这是我的帖子')
await anon.fill(tid('ops-td-email'), `writer${stamp}@example.com`)
await anon.click(tid('ops-td-send'))
await anon.locator(tid('ops-td-error')).waitFor()
expect((await anon.locator(tid('ops-td-error')).innerText()).includes('这里只收运营号发的东西'), 'a customer’s post is not taken here')
await anon.goto(BASE + '/about/ops-accounts')
await anon.locator(tid('ops-about-takedown')).waitFor()
step('someone not signed in asks from the post’s “⋯” that it be taken down; a customer’s post is not taken')

await admin.click(tid('ocs-t-takedowns'))
const trow = admin.locator(tid('ocs-takedown-list')).locator('tr[data-takedown]').filter({ hasText: `writer${stamp}@example.com` })
await trow.waitFor()
expect(await trow.locator(tid('ocs-t-state')).innerText() === '等处理', 'the request waits')
expect((await trow.innerText()).includes(`动态 #${postId}`), 'it names the post')
await shot(admin, 'ops-b2-takedowns')
step('冷启动 › 删除请求: the request waits, naming the post')

// ---- 运营密钥: the webhook, and what /ops/v1 offers ----
await admin.goto(BASE + `/admin/ops-keys?id=${keyId}`)
await admin.locator(tid('ops-key-webhook')).waitFor()
await admin.fill(tid('ops-hook-url'), `https://hooks.example.com/e2e/${stamp}`)
expect(await admin.locator(tid('ops-hook-save')).isDisabled(), 'not without the password')
await admin.fill(tid('ops-key-password'), 'demo1234')
await admin.click(tid('ops-hook-save'))
await admin.locator(tid('ops-hook-secret')).waitFor()
expect(/whsec_/.test(await admin.locator(tid('ops-hook-secret')).innerText()), 'the signing secret, shown once')
// while 换密钥 waits for its answer another key does not open: the new secret,
// shown this once, came under whichever was open by then (review 1184f67 F26a-7)
const other = (await api(admin, 'POST', '/admin/ops/keys', { name: `e2e 另一把 ${stamp}`, perms: ['feed'], scope: 'all', account_ids: [], plaza_ids: [], allowed_ips: ['127.0.0.1'], note: '',
  expires_at: new Date(Date.now() + 86400000).toISOString(), password: 'demo1234' })).key
await admin.goto(BASE + `/admin/ops-keys?id=${keyId}`)
await admin.locator(tid('ops-hook-renew')).waitFor()
await admin.route('**/admin/ops/keys/*/webhook', async r => { await new Promise(ok => setTimeout(ok, 1500)); await r.continue() })
await admin.fill(tid('ops-key-password'), 'demo1234')
await admin.click(tid('ops-hook-renew'))
await admin.locator(`tr[data-key="${other.name}"]`).click()
await admin.locator(tid('ops-hook-secret')).waitFor()
await admin.unroute('**/admin/ops/keys/*/webhook')
expect(new URL(admin.url()).searchParams.get('id') === String(keyId) && await admin.locator(`tr.on[data-key="${other.name}"]`).count() === 0, 'the key the secret is of stays open')
await admin.locator(`tr[data-key="${other.name}"]`).click()
await admin.waitForURL(u => u.searchParams.get('id') === String(other.id))
expect(await admin.locator(tid('ops-hook-secret')).count() === 0 && await admin.inputValue(tid('ops-hook-url')) === '', 'nothing of the first key under the second')
await admin.locator(`tr.click`).filter({ hasNotText: other.name }).first().waitFor()
await admin.goto(BASE + `/admin/ops-keys?id=${keyId}`)
await admin.locator(tid('ops-key-webhook')).waitFor()
await admin.fill(tid('ops-key-password'), 'demo1234')
await admin.click(tid('ops-hook-clear'))
await admin.locator(tid('ops-hook-clear')).waitFor({ state: 'detached' })
expect(!(await api(admin, 'GET', `/admin/ops/keys/${keyId}`)).key.webhook_url, 'the address is taken away')
await admin.click(`${tid('ops-doc')} .head`)
await admin.locator(tid('ops-doc-routes')).getByText('/ops/v1/jobs/{id}/cancel').waitFor()
step('运营密钥: a webhook address with its secret shown once, another key not opened while it is renewed, taken away; 接口说明 lists /ops/v1')

await admin.goto(BASE + '/admin/community/people')
await admin.fill(tid('cyp-search'), acct.handle)
await admin.locator(`${tid('cyp-row')}`).filter({ hasText: acct.handle }).locator(tid('cy-ops-tag')).waitFor()
step('社区 › 用户: the account is marked 平台运营号')

await api(admin, 'POST', `/admin/ops/sources/${src.id}/off`, {})
await api(admin, 'POST', `/admin/ops/accounts/${acct.id}/close`, { reason: 'e2e 用完了' })
await api(admin, 'POST', `/admin/ops/keys/${keyId}/revoke`, { reason: 'e2e 用完了', password: 'demo1234' })
await api(admin, 'PUT', '/admin/ops/rules', opsRulesBefore)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)

if (errors.length) {
  console.log(errors.join('\n'))
  throw new Error(`${errors.length} errors on the pages`)
}
await browser.close()
console.log('ops_b2: all good')
})().catch(e => { console.error(e); process.exit(1) })
