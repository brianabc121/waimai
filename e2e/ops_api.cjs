// 平台运营接口 in a real browser (docs/OPS_API_DESIGN.md, first batch; brian
// 2026-12-25: "能够批量创建用户 … 能够查看动态并控制用户账户去评价"; v0.2: whether
// the label shows everywhere is the administrator's choice, every account may
// comment and follow). The platform's administrator makes an ops key on
// 开放平台 › 运营密钥 (password again, the key shown once) and sets the gap
// between comments to 0 on 冷启动 › 设置. A script with the key makes an
// account in Makati and comments under Ann's post: Ann sees the purple label
// beside its name, which opens 关于运营号, and its page says it is run by the
// platform. On 冷启动 › 运营号 the administrator shows its label on its page and
// card only: the comment carries none, its page still does. Ann turns off
// "平台运营号可以评论、关注和私聊我" and the script's next comment is refused;
// 记录 lists what was done; the emergency switch refuses every write; the key
// is revoked and stops working; the account is closed.
// Usage: BASE_URL=http://localhost:8080 node e2e/ops_api.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
// the script: the key in the header, every write with its Idempotency-Key
let token = ''
let writes = 0
async function ops(method, path, body) {
  const headers = { Authorization: 'Bearer ' + token }
  if (method !== 'GET') { headers['Content-Type'] = 'application/json'; headers['Idempotency-Key'] = `e2e-ops-${stamp}-${++writes}` }
  const r = await fetch(BASE + '/ops/v1' + path, { method, headers, body: body ? JSON.stringify(body) : undefined })
  const t = await r.text()
  return { status: r.status, body: t ? JSON.parse(t) : {} }
}
const opsOK = async (method, path, body) => {
  const r = await ops(method, path, body)
  if (r.status >= 300) throw new Error(`${method} /ops/v1${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const codeOf = (r) => r.body?.error?.code ?? r.body?.code
// a comment waits out the community's pace (a writer's comments are spaced, an
// account's too) before its answer is looked at
async function comment(postId, body) {
  for (let i = 0; ; i++) {
    const r = await ops('POST', `/posts/${postId}/comments`, body)
    if (r.status !== 429 || codeOf(r) !== 'TOO_SOON' || i > 3) return r
    const wait = r.body?.error?.details?.wait_secs ?? r.body?.details?.wait_secs ?? 5
    await new Promise(res => setTimeout(res, wait * 1000 + 200))
  }
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const phoneSize = { width: 390, height: 844 }
const until = async (what, fn, ms = 10000) => {
  for (const end = Date.now() + ms; Date.now() < end;) { if (await fn()) return; await new Promise(r => setTimeout(r, 200)) }
  throw new Error('waited in vain: ' + what)
}

// ---- the platform: customers write in Makati, nothing held first ----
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
step(`the platform lets customers write in Makati (#${makati.id})`)

// ---- 冷启动 › 设置: no wait between two comments ----
await admin.goto(BASE + '/admin/community/cold-start?tab=rules')
await until('the limits are read', async () => (await admin.inputValue('[data-rule=max]')) !== '')
await admin.fill('[data-rule=comment_gap]', '0')
await admin.click(tid('ocs-rules-save'))
await admin.locator(tid('ocs-note')).waitFor()
expect((await api(admin, 'GET', '/admin/ops/rules')).rules.comment_gap === 0, 'the gap is saved as 0')
step('冷启动 › 设置: the gap between comments set to 0')

// ---- 开放平台 › 运营密钥: a key, shown once ----
await admin.click(tid('nav-ops-keys'))
await admin.waitForURL(u => u.pathname === '/admin/ops-keys')
await admin.click(tid('ops-key-new'))
await admin.fill(tid('ops-key-name'), `E2E 采集脚本 ${stamp}`)
for (const p of ['accounts', 'feed', 'comment']) await admin.check(`[data-perm=${p}] input`)
await admin.fill(tid('ops-key-ips'), '127.0.0.1\n::1')
expect(await admin.locator(tid('ops-key-save')).isDisabled(), 'no password, no key')
await admin.fill(tid('ops-key-password'), 'demo1234')
await admin.click(tid('ops-key-save'))
await admin.locator(tid('ops-key-token')).waitFor()
token = (await admin.locator(tid('ops-key-token')).innerText()).trim()
expect(/^hm_ops_(test_)?[A-Za-z0-9]{40}$/.test(token), `the key looks like one: ${token.slice(0, 12)}…`)
await shot(admin, 'ops-key-made')
await admin.click(tid('ops-key-shown-done'))
const row = admin.locator(`[data-key="E2E 采集脚本 ${stamp}"]`)
expect(await row.locator(tid('ops-key-state')).innerText() === '正常', 'the key works')
expect(!(await row.innerText()).includes(token), 'the list never shows the key')
const keyId = Number(new URL(admin.url()).searchParams.get('id'))
step(`开放平台 › 运营密钥: the key is made with the password again and shown once (#${keyId})`)

// ---- the script makes an account and comments under Ann's post ----
const me = await opsOK('GET', '/me')
expect(me.key.perms.join() === 'accounts,feed,comment', `the key's permissions: ${me.key.perms}`)
const made = await opsOK('POST', '/accounts/batch', { accounts: [{ ref: `e2e-${stamp}`, name: `河马生活小报 ${stamp}`, plaza_id: makati.id,
  topic: '生活提醒', intro: '马尼拉的生活小提醒，每条写了来源。' }] })
expect(made.ok === 1 && made.results[0].account, `the account is made: ${JSON.stringify(made.results[0])}`)
const acct = made.results[0].account
const notAllowed = await ops('POST', '/accounts/batch', { accounts: [{ ref: `e2e-${stamp}-x`, name: '小美', plaza_id: makati.id }] })
expect(notAllowed.status === 200 && notAllowed.body.failed === 1, 'a name that passes for a person is refused')

const ann = await open(phoneSize)
await ann.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
await ann.waitForURL(u => u.pathname === '/account/login')
await ann.fill(tid('login-phone'), phone())
await ann.check(tid('login-agree'))
await ann.click(tid('login-send'))
await ann.waitForURL(u => u.pathname === '/me')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `安妮${stamp}`, age_min: 0 })
const write = async (body) => (await api(ann, 'POST', '/customer/posts', { body: `${body} e2e${stamp}`, photos: [], topic: 'ask', order_no: '', items: [], plaza_id: makati.id })).id
const postId = await write('Makati 哪里办签证延期比较快？')
const c1 = await opsOK('POST', `/posts/${postId}/comments`, { account_id: acct.id, body: `移民局 Makati 分局周一人少，带护照复印件。来源：移民局公告 ${stamp}` })
expect(c1.comment.status === 'published', `the comment is up: ${c1.comment.status}`)
const twice = await comment(postId, { account_id: acct.id, body: `再补充一句 ${stamp}` })
expect(twice.status === 409 && codeOf(twice) === 'OPS_ONE_HERE', `one comment of its own under a post: ${twice.status} ${codeOf(twice)}`)
step(`the script makes ${acct.name} in Makati and comments once under Ann's post (#${postId})`)

// ---- Ann sees the label, which says why ----
await ann.goto(BASE + `/p/${postId}`)
const cm = ann.locator(`${tid('post-cm')}[data-id="${c1.comment.id}"]`)
await cm.waitFor()
const badge = cm.locator(tid('ops-badge'))
expect(await badge.innerText() === '平台运营' && await badge.getAttribute('data-label') === 'everywhere', 'the comment carries 平台运营')
await shot(ann, 'ops-comment')
await badge.click()
await ann.waitForURL(u => u.pathname === '/about/ops-accounts')
await ann.getByText('它们不做什么').waitFor()
step('Ann sees 平台运营 beside its name; tapped, it opens 关于运营号')

await ann.goto(BASE + `/u/${acct.handle}`)
await ann.locator(tid('person-ops')).waitFor()
expect((await ann.locator(tid('person-ops')).innerText()).includes('河马平台的运营账号'), 'its page says the platform runs it')
expect(await ann.locator(`${tid('person-name')} ${tid('ops-badge')}`).count() === 1, 'its page carries the label')
await shot(ann, 'ops-page')
step('its page says it is run by the Hippo platform')

// ---- 冷启动 › 运营号: the label on its page and card only ----
await admin.click(tid('nav-cold-start'))
await admin.waitForURL(u => u.pathname === '/admin/community/cold-start')
await admin.click(tid('ocs-t-accounts'))
const arow = admin.locator(`[data-account="${acct.handle}"]`)
await arow.waitFor()
expect(await arow.locator(tid('ocs-label')).innerText() === '处处显示', 'it shows everywhere at first')
await arow.click()
await admin.click(`${tid('ocs-label-pick')}[data-label=profile]`)
await admin.click(tid('ocs-save'))
await admin.locator(tid('ocs-note')).waitFor()
expect(await arow.locator(tid('ocs-label')).innerText() === '只在主页和资料卡', 'it now shows on its page and card only')
await shot(admin, 'ops-cold-start')
await ann.goto(BASE + `/p/${postId}`)
await cm.waitFor()
expect(await cm.locator(tid('ops-badge')).count() === 0, 'the comment carries no label now')
await ann.goto(BASE + `/u/${acct.handle}`)
await ann.locator(tid('person-ops')).waitFor()
expect(await ann.locator(`${tid('person-name')} ${tid('ops-badge')}`).count() === 1, 'its page still carries the label')
step('冷启动: shown on its page and card only, the comment carries no label, its page still does')

// ---- Ann says no to the platform's accounts ----
await ann.goto(BASE + '/me/privacy')
const sw = ann.locator(tid('privacy-ops-ok'))
await sw.waitFor()
expect(await sw.isChecked(), 'they may at first')
const saved = ann.waitForResponse(r => r.url().endsWith('/customer/community/privacy') && r.request().method() === 'PUT')
await sw.uncheck()
expect((await saved).ok(), 'the switch is saved')
const post2 = await write('周末 BGC 有什么市集？')
const refused = await comment(post2, { account_id: acct.id, body: `周六上午有农夫市集 ${stamp}` })
expect(refused.status === 403 && codeOf(refused) === 'OPS_TURNED_OFF', `refused after she turned it off: ${refused.status} ${codeOf(refused)}`)
step('Ann turns off 平台运营号可以评论、关注和私聊我: the next comment is refused')

// ---- 记录, and the emergency switch ----
await admin.click(tid('ocs-log-of'))
const logRows = admin.locator(`${tid('ocs-log')} tr[data-action]`)
const logged = async (a) => admin.locator(`${tid('ocs-log')} tr[data-action="${a}"]`).count()
await until('the log shows only this account', async () => {
  const ids = await logRows.evaluateAll(l => l.map(r => r.dataset.account))
  // (the list read with the page, before the label was changed, can have this account alone too)
  return ids.length > 0 && ids.every(x => x === String(acct.id)) && await logged('account.update') > 0
})
expect(await logged('comment.create') === 1, 'the log has the comment')
expect(await logged('account.create') === 1, 'the log has the account made')
expect(await logged('account.update') === 1, 'the log has the label changed')
step('冷启动 › 记录: the account made, the comment written')

await admin.click(tid('ocs-t-rules'))
await admin.check(tid('ocs-off-switch'))
await admin.click(tid('ocs-rules-save'))
await admin.locator(tid('ocs-off')).waitFor()
const off = await ops('POST', '/accounts/batch', { accounts: [{ ref: `e2e-${stamp}-off`, name: `河马吃喝 ${stamp}`, plaza_id: makati.id }] })
expect(off.status === 503 && codeOf(off) === 'OPS_OFF', `every write refused: ${off.status} ${codeOf(off)}`)
expect((await ops('GET', '/me')).status === 200, 'reads still work')
await admin.uncheck(tid('ocs-off-switch'))
await admin.click(tid('ocs-rules-save'))
await admin.locator(tid('ocs-off')).waitFor({ state: 'detached' })
step('冷启动 › 设置: the emergency switch refuses every write, reads still work; turned off again')

// ---- the key revoked; the account closed ----
await admin.goto(BASE + `/admin/ops-keys?id=${keyId}`)
await admin.locator(tid('ops-key-form')).waitFor()
await admin.fill(tid('ops-key-reason'), 'e2e 用完了')
await admin.fill(tid('ops-key-password'), 'demo1234')
await admin.click(tid('ops-key-revoke'))
await admin.locator(tid('ops-key-why')).waitFor()
await until('the list says revoked', async () => (await row.locator(tid('ops-key-state')).innerText()) === '已作废')
const gone = await ops('GET', '/me')
expect(gone.status === 401, `the revoked key does nothing: ${gone.status} ${codeOf(gone)}`)
await api(admin, 'POST', `/admin/ops/accounts/${acct.id}/close`, { reason: 'e2e 用完了' })
step('the key is revoked and refused; the account is closed')

await api(admin, 'PUT', '/admin/ops/rules', opsRulesBefore)
await api(admin, 'PUT', '/admin/community/settings', rulesBefore)

if (errors.length) {
  console.log(errors.join('\n'))
  throw new Error(`${errors.length} errors on the pages`)
}
await browser.close()
console.log('ops_api: all good')
})().catch(e => { console.error(e); process.exit(1) })
