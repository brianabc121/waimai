// Store rules, warnings and praise, in a real browser (docs/STAFF_REQUEST_DESIGN.md
// §8, fourth batch first half): the owner starts the store rules from the
// food template and changes rule 1's wording; the cook reads them on the
// workbench ("我的 → 奖惩和店规"), rule 1 again after the change. The owner
// writes the cook a written warning on rule 1 — the form shows the cook read
// it — with the letter in Chinese and English; the cook signs ("签收只表示你
// 收到了") and writes their side. A final warning on the cash rule waits for
// the cook's side (opened from the push's link), and the owner lessens it to a
// written warning on review. The owner praises the cook, who taps 知道了; a
// reminder to the cashier is given in person and refused, the cook as
// witness; the first warning is revoked. The cook cannot open the back
// office's list.
// Usage: BASE_URL=http://localhost:8080 node e2e/discipline.cjs   (needs seed data)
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
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const base = '/merchant/branches/1'

const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const cookId = ok(await api(cook, 'GET', '/auth/me'), 'me').id
const people = ok(await api(owner, 'GET', `${base}/staff-actions`), 'the box').people
const cashier = people.find(p => p.role === 'cashier')
if (!cashier) throw new Error('no cashier in the seed data')

// ---- the store rules: from the food template, the first time ----
await owner.goto(BASE + '/merchant/requests')
await owner.click('[data-tab=settings]')
await owner.waitForSelector('[data-testid=jg-rules]')
let rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
if (!rules.some(r => r.cat === 'attendance') || !rules.some(r => r.cat === 'cash')) {
  await owner.click('[data-tpl=food]')
  await owner.waitForSelector('[data-testid=jg-set-notice]')
  rules = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.filter(r => r.here && r.active)
}
const late = rules.find(r => r.cat === 'attendance')
const cash = rules.find(r => r.cat === 'cash')
step(`store rules: ${rules.length}, late is rule ${late.no}, cash is rule ${cash.no}`)

// change the late rule's wording: a new version, to be read again
await owner.click(`[data-edit="${late.no}"]`)
await owner.waitForSelector('[data-testid=jg-rule-form]')
const body = late.body.replace(/ \(E2E \d+\)$/, '') + ` (E2E ${tag})`
await owner.fill('[data-testid=jg-rule-body]', body)
await owner.click('[data-testid=jg-rule-save]')
await owner.waitForFunction(([no, text]) => document.querySelector(`.jg-srule[data-no="${no}"]`)?.textContent.includes(text), [late.no, tag])
const late2 = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.find(r => r.id === late.id)
expect(late2.version, late.version + 1, 'a new wording is a new version')
await shot(owner, 'discipline-rules')
step(`rule ${late.no} reworded: version ${late2.version}`)

// ---- the cook reads them on the workbench ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=my-discipline] [data-testid=jg-w-rules]')
await cook.waitForFunction(() => /条要读/.test(document.querySelector('[data-testid=jg-w-rules]').textContent))
await cook.click('[data-testid=jg-w-rules]')
await cook.waitForSelector('[data-testid=jg-sheet][data-view=rules]')
const one = `[data-testid=jg-w-rule][data-no="${late.no}"]`
await cook.waitForSelector(`${one}[data-read="0"]`)
await shot(cook, 'discipline-work-rules')
await cook.click(`${one} [data-testid=jg-w-read]`)
await cook.waitForSelector(`${one}[data-read="1"]`)
if (await cook.$('[data-testid=jg-w-read-all]')) await cook.click('[data-testid=jg-w-read-all]')
await cook.waitForFunction(() => [...document.querySelectorAll('[data-testid=jg-w-rule]')].every(x => x.dataset.read === '1'))
expect(ok(await api(cook, 'GET', '/work/actions?branch=1'), 'mine').unread, 0, 'nothing left to read')
await cook.click('[data-testid=jg-sheet] .sheet-head button[aria-label]')
await cook.waitForFunction(() => /都读过了/.test(document.querySelector('[data-testid=jg-w-rules]').textContent))
const read = ok(await api(owner, 'GET', `${base}/store-rules`), 'rules').rules.find(r => r.id === late.id)
if (read.read < 1) throw new Error('the owner should see the cook read rule ' + late.no)
step(`the cook read every rule; the owner sees ${read.read}/${read.staff} read rule ${late.no}`)

// ---- a written warning on the late rule ----
async function write(kind, userId, ruleId, level, facts, expectText) {
  await owner.goto(BASE + '/merchant/requests?tab=discipline')
  await owner.waitForSelector('[data-testid=jg-tab]')
  await owner.click(kind === 'warning' ? '[data-testid=jg-new-warning]' : '[data-testid=jg-new-praise]')
  await owner.waitForSelector(`[data-testid=jg-form][data-kind=${kind}]`)
  await owner.selectOption('[data-testid=jg-person]', String(userId))
  if (ruleId) await owner.selectOption('[data-testid=jg-rule]', String(ruleId))
  if (level) await owner.click(`[data-level=${level}]`)
  await owner.fill('[data-testid=jg-facts]', facts)
  if (expectText) await owner.fill('[data-testid=jg-expect]', expectText)
}
async function send() {
  await owner.click('[data-testid=jg-send]')
  await owner.waitForSelector('[data-testid=jg-one]')
  return owner.$eval('[data-testid=jg-one]', el => ({ no: el.dataset.no, state: el.dataset.state }))
}
const findOne = async (no) => ok(await api(owner, 'GET', `${base}/staff-actions`), 'the box').items.find(x => x.no === no)

await write('warning', cookId, late.id, 'written', `E2E ${tag}：本月 3 次迟到，最长 25 分钟。`, '以后按排班准时到店。')
await owner.waitForSelector('[data-testid=jg-read]')
const readLine = await owner.textContent('[data-testid=jg-read]')
if (!readLine.includes('读过这一条')) throw new Error('the form should say the cook read the rule: ' + readLine)
await owner.selectOption('[data-testid=jg-form] [data-testid=jg-lang2]', 'en')
await owner.waitForSelector('[data-testid=jg-letter][data-langs="zh,en"]')
const letter = await owner.textContent('[data-testid=jg-letter]')
if (!letter.includes('书面警告') || !letter.includes('Written warning')) throw new Error('the letter should be in Chinese and English')
await shot(owner, 'discipline-write')
const w1 = await send()
expect(w1.state, 'effective', 'a written warning counts once sent')
if (!/^JG-/.test(w1.no)) throw new Error('a warning is numbered JG-: ' + w1.no)
step(`written warning ${w1.no} sent, the letter in two languages`)

// ---- the cook signs it and writes their side ----
await cook.goto(BASE + '/work?tab=me')
await cook.waitForSelector('[data-testid=tab-me] .wk-dot')
await cook.click(`[data-testid=jg-w-sign][data-no="${w1.no}"]`)
await cook.waitForSelector('[data-testid=jg-sheet][data-view=one]')
expect((await cook.textContent('[data-testid=jg-w-facts]')).includes(tag), true, 'the cook sees the facts')
await shot(cook, 'discipline-work-letter')
await cook.click('[data-testid=jg-w-ack]')
await cook.waitForFunction(() => document.querySelector('[data-testid=jg-w-state]')?.textContent.includes('已签收'))
await cook.fill('[data-testid=jg-w-explain]', '那几天公交改线，以后会早点出门。')
await cook.click('[data-testid=jg-w-explain-send]')
await cook.waitForSelector('[data-testid=jg-w-explained]')
let x1 = await findOne(w1.no)
if (!x1.ack_at || !x1.explain) throw new Error('signed and explained: ' + JSON.stringify(x1))
step(`the cook signed ${w1.no} and wrote their side`)

// ---- a final warning on the cash rule: time to explain, then review ----
await write('warning', cookId, cash.id, 'final', `E2E ${tag}：收银后没把钱放进钱箱。`, '收钱当面点清，放进钱箱。')
const w2 = await send()
expect(w2.state, 'explaining', 'a final warning gives time to explain first')
const x2 = await findOne(w2.no)
// the push's link opens it on the workbench
await cook.goto(BASE + `/work?tab=me&action=${x2.id}`)
await cook.waitForSelector('[data-testid=jg-sheet][data-view=one] [data-testid=jg-w-until]')
await cook.fill('[data-testid=jg-w-explain]', '当时顾客催，钱先放在台面上，五分钟后放进去了。')
await cook.click('[data-testid=jg-w-explain-send]')
await cook.waitForSelector('[data-testid=jg-w-explained]')
await cook.waitForFunction(() => document.querySelector('[data-testid=jg-w-state]')?.textContent.includes('待复核'))
await shot(cook, 'discipline-work-explain')
step(`final warning ${w2.no}: the cook explained, it waits for review`)

await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${x2.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${w2.no}"] [data-testid=jg-review]`)
await owner.click('[data-testid=jg-review] [data-result=lessen]')
await owner.fill('[data-testid=jg-review-note]', '钱没有少，第一次，减轻。')
await owner.click('[data-testid=jg-review-go]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${w2.no}"][data-state=effective]`)
const r2 = await findOne(w2.no)
expect(r2.level, 'written', 'lessened to a written warning')
expect(r2.from_level, 'final', 'it was a final warning')
expect(r2.review, 'lessen', 'the review')
await shot(owner, 'discipline-review')
step(`${w2.no} reviewed: lessened to a written warning`)

// ---- praise ----
await write('reward', cookId, null, null, `E2E ${tag}：周六晚上主动帮顾客搬儿童椅，顾客点名表扬。`)
const p1 = await send()
if (!/^JL-/.test(p1.no)) throw new Error('praise is numbered JL-: ' + p1.no)
await cook.goto(BASE + '/work?tab=me')
await cook.click(`[data-testid=jg-w-sign][data-no="${p1.no}"]`)
await cook.waitForSelector('[data-testid=jg-sheet][data-view=one]')
await cook.click('[data-testid=jg-w-ack]')
await cook.waitForFunction(() => document.querySelector('[data-testid=jg-w-state]')?.textContent.includes('看过了'))
expect(!!(await findOne(p1.no)).seen_at, true, 'the cook saw the praise')
step(`praise ${p1.no}: the cook tapped 知道了`)

// ---- a reminder given in person, refused, the cook as witness ----
const grooming = rules.find(r => r.cat === 'grooming') ?? late
await write('warning', cashier.id, grooming.id, 'note', `E2E ${tag}：上班没戴帽子。`, '按要求戴帽子。')
const n1 = await send()
await owner.click('[data-testid=jg-refuse]')
await owner.selectOption('[data-testid=jg-witness]', String(cookId))
await owner.click('[data-testid=jg-refuse-go]')
await owner.waitForFunction(() => document.querySelector('[data-testid=jg-state]')?.textContent.includes('拒签'))
const r3 = await findOne(n1.no)
if (!r3.refused_at || !r3.witness) throw new Error('refused before a witness: ' + JSON.stringify(r3))
step(`${n1.no} to the cashier: refused to sign, witness ${r3.witness}`)

// ---- the first warning revoked ----
await owner.goto(BASE + `/merchant/requests?tab=discipline&action=${x1.id}`)
await owner.waitForSelector(`[data-testid=jg-one][data-no="${w1.no}"]`)
await owner.click('[data-testid=jg-revoke]')
await owner.fill('[data-testid=jg-revoke-note]', '查了排班，有两天是临时调班。')
await owner.click('[data-testid=jg-revoke-go]')
await owner.waitForSelector(`[data-testid=jg-one][data-no="${w1.no}"][data-state=revoked]`)
x1 = ok(await api(cook, 'GET', `/work/actions/${x1.id}`), 'the cook\'s letter')
expect(x1.state, 'revoked', 'the cook sees it revoked')
step(`${w1.no} revoked`)

// ---- the cook has no back office list ----
const no = await api(cook, 'GET', `${base}/staff-actions`)
if (no.status < 400) throw new Error('the cook should not see the store\'s warnings')
step('the cook cannot open the store\'s warnings')

if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
await browser.close()
console.log('discipline e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
