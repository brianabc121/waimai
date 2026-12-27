// 广场推荐 第三批下 (docs/PLAZA_RECO_DESIGN.md §12.2, §12.3, §12.5, §25.8): the
// platform's 推荐规则, 推荐试算 and 查一查.
// Three customers write seven posts in Makati: one of hot pot, one of cooking,
// five more. The platform opens 推荐和热度 → 推荐规则: a box emptied cannot be
// saved; "每次给读者几条" set to 6 says one number is changed; 推荐试算 shows the
// first page by the saved rules beside the same by the number on the page (six
// posts), and for a reader who picked 火锅烧烤 the hot pot is liked 1.88; saved,
// the plaza gives six at once, the change is in the log, and 填回默认值 puts ten
// back. 查一查 of a reader who picked 火锅烧烤 and liked the cooking: both kinds
// with their strengths (0.80 and 0.66) and the page 推荐 would give her. 查一查
// of the hot pot: its tags set by hand (家常做法 60%, 火锅烧烤 40%), kept longer,
// then kept out of 推荐: the plaza's 推荐 no longer has it, 附近 has. 总览 has its
// seventh number, 兴趣标签 says how many are into 火锅烧烤.
// Usage: BASE_URL=http://localhost:8080 node e2e/plaza-look.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// everybody here comes from their own address, as people do: customers' writes
// are limited by address, and one machine playing several people would use one
// person's share up (the server takes the address a proxy on this machine names)
const net = `${1 + Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}`
let seat = 0
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, extraHTTPHeaders: { 'X-Forwarded-For': `10.${net}.${++seat}` } })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
// customers' writes are limited by address (60 a minute), and the scripts
// run before this one may have used them up: such a refusal is waited out
const api = async (page, method, path, data) => {
  for (let i = 0; ; i++) {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
    const t = await r.text()
    if (r.status() === 429 && /RATE_LIMITED/.test(t) && i < 6) { await page.waitForTimeout(10000); continue }
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${t}`)
    return t ? JSON.parse(t) : {}
  }
}
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const stamp = Date.now() % 100000
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function customer(viewport, nickname) {
  const p = await open(viewport)
  await p.goto(BASE + `/account/login?next=${encodeURIComponent('/me')}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === '/me')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: 0 })
  return p
}
const phoneSize = { width: 390, height: 844 }
const near = (a, b) => Math.abs(a - b) < 0.006

// ---- the platform: customers write at once, in Makati; the design's rules ----
const admin = await open({ width: 1440, height: 1000 })
await login(admin, 'admin')
const settingsBefore = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', {
  ...settingsBefore, ai_on: false, new_held: 0, post_gap_minutes: 0, comment_gap_secs: 0,
  new: { ...settingsBefore.new, posts: Math.max(settingsBefore.new.posts, 20) },
})
const listBefore = await api(admin, 'GET', '/admin/community/plazas')
const phBefore = listBefore.countries.find(c => c.code === 'PH') ?? { mode: 'open', age_min: 0, phone_prefix: '' }
const makati = listBefore.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
await api(admin, 'PUT', '/admin/community/countries/PH', { mode: 'open', age_min: phBefore.age_min ?? 0, phone_prefix: phBefore.phone_prefix ?? '' })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on' })
const rulesBefore = await api(admin, 'GET', '/admin/community/reco/rules')
await api(admin, 'PUT', '/admin/community/reco/rules', rulesBefore.defaults)
const tagList = (await api(admin, 'GET', '/admin/community/reco/tags')).tags
const tagOf = (code) => tagList.find(x => x.code === code)
const hotpot = tagOf('hotpot'), cooking = tagOf('cooking')
expect(hotpot && cooking && !hotpot.off && !cooking.off, 'the tags 火锅烧烤 and 家常做法 are in use')

// ---- seven posts of Makati's own, by three writers ----
let wrote = 0
const write = async (p, body) => {
  const made = await api(p, 'POST', '/customer/posts', { body: `${body} 查${stamp}第${++wrote}条`, photos: [], topic: 'show', order_no: '', items: [], plaza_id: makati.id, anyway: true })
  expect(made.status === 'published', `the post is out: ${made.status}`)
  return made.id
}
const w1 = await customer(phoneSize, `阿宝${stamp}`), w2 = await customer(phoneSize, `阿丁${stamp}`), w3 = await customer(phoneSize, `阿青${stamp}`)
const hot = await write(w1, 'Poblacion 新开的重庆火锅，毛肚很新鲜')
const cook = await write(w2, '红烧肉不放一滴水的家常做法，附食谱')
const rest = []
rest.push(await write(w3, '周末市集的手工皂摊又来了'))
rest.push(await write(w1, '楼下的修鞋师傅手艺真好'))
rest.push(await write(w2, '雨季出门记得带伞'))
rest.push(await write(w3, '小区门口的流浪猫找到家了'))
rest.push(await write(w1, '今天的晚霞特别好看'))
for (const w of [w1, w2, w3]) await w.context().close()
// what the rules make of their words, now rather than within the minute
for (let i = 0; i < 20 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++);
step(`seven posts in Makati: the hot pot #${hot}, the cooking #${cook}, five more`)

// ---- 推荐规则 ----
await admin.goto(BASE + '/admin/community/heat?tab=reco')
await admin.waitForSelector(tid('reco-rules'))
expect(await admin.locator(`${tid('cyh-tab-reco')}.on`).count() === 1, '?tab=reco opens 推荐规则')
const batch = admin.locator(tid('rr-f-batch'))
await batch.waitFor()
expect(await batch.inputValue() === '10', `每次给读者几条 is 10 by the design: ${await batch.inputValue()}`)
expect(await admin.locator(tid('rr-dirty')).count() === 0 && await admin.locator(tid('rr-save')).isDisabled(), 'nothing changed: nothing to save')
const words = await admin.locator(tid('reco-rules')).innerText()
expect(['推荐分 = 质量 × 喜欢 × 新鲜 × 距离', '每一路最多找多少条候选', '外地热门', '兴趣怎么记、怎么用', '喜欢这条的人还喜欢', '不在这里改的', '修改记录'].every(w => words.includes(w)), 'the rules page has its cards')
expect(words.includes('没有总开关') && !/开启推荐|关闭推荐|停用推荐/.test(words), 'the page says there is no master switch, and has none')
// a box emptied: nothing is saved or tried until it is filled
await batch.fill('')
await admin.waitForSelector(tid('rr-bad'))
expect(await admin.locator(tid('rr-save')).isDisabled() && await admin.locator(tid('rr-try')).isDisabled(), 'an empty box: no saving, no trying')
// out of its range the same
await batch.fill('51')
expect(await admin.locator(tid('rr-bad')).count() === 1 && await admin.locator(tid('rr-save')).isDisabled(), '51 at a time is out of range')
await batch.fill('6')
await admin.waitForSelector(`${tid('rr-dirty')}[data-n="1"]`)
expect(await admin.locator(tid('rr-bad')).count() === 0 && await admin.locator(tid('rr-save')).isEnabled(), 'six at a time: one number changed, ready to save')
await admin.waitForTimeout(200)
await admin.screenshot({ path: `${SHOTS}/look-01-rules.png`, fullPage: true })
step('推荐规则: the design\'s numbers; an empty box and 51 cannot be saved; 6 at a time says one number changed')

// ---- 推荐试算, before saving ----
await admin.click(tid('rr-try'))
await admin.waitForSelector(tid('reco-try'))
expect(await admin.locator(`${tid('cyh-tab-try')}.on`).count() === 1 && await admin.locator(`${tid('cyh-try-reco')}.on`).count() === 1, '推荐试算 is under 试算')
await admin.selectOption(tid('ry-city'), String(makati.id))
await admin.click(tid('ry-go'))
await admin.waitForSelector(tid('ry-moved'))
const nowN = Number(await admin.locator(tid('rtl-now')).getAttribute('data-n')), thenN = Number(await admin.locator(tid('rtl-then')).getAttribute('data-n'))
expect(nowN >= 7 && nowN <= 10 && thenN === 6, `by the saved rules ${nowN} posts (7 to 10), by the page's 6: ${thenN}`)
const seenRows = await admin.locator(`${tid('rtl-now')} ${tid('rtl-row')}`).evaluateAll(trs => trs.map(tr => ({ id: Number(tr.dataset.id), src: tr.dataset.src, like: Number(tr.dataset.like) })))
expect(seenRows.every(r => r.like === 1 && r.src), `to a newcomer every post is liked 1 and has its source: ${JSON.stringify(seenRows)}`)
expect(await admin.locator(tid('ry-to-rules')).count() === 1, 'the trial says to save under 推荐规则')
// one who picked 火锅烧烤
await admin.click(tid('ry-reader-tags'))
await admin.click(`${tid('ry-tag')}[data-code=hotpot]`)
await admin.click(tid('ry-go'))
await admin.waitForSelector(`${tid('rtl-now')} ${tid('rtl-row')}[data-id="${hot}"]`)
const hotRow = admin.locator(`${tid('rtl-now')} ${tid('rtl-row')}[data-id="${hot}"]`)
await admin.waitForFunction(([sel]) => Number(document.querySelector(sel)?.dataset.like) > 1, [`${tid('rtl-now')} ${tid('rtl-row')}[data-id="${hot}"]`])
const hotLike = Number(await hotRow.getAttribute('data-like'))
// the rules may have given it a second tag (探店 for 新开): 0.6 + 1.6 × 0.8 × the share of 火锅烧烤
const hotTags = (await api(admin, 'GET', `/admin/community/reco/posts/${hot}`)).tags
const share = hotTags.find(x => x.id === hotpot.id)?.w ?? 0
expect(share > 0 && near(hotLike, 0.6 + 1.6 * 0.8 * share), `the hot pot for one who picked 火锅烧烤: liked ${hotLike}, want ${(0.6 + 1.6 * 0.8 * share).toFixed(3)} (火锅烧烤 is ${share} of it)`)
expect((await hotRow.innerText()).includes('火锅烧烤'), `its row names its tag: ${await hotRow.innerText()}`)
await admin.waitForTimeout(200)
await admin.screenshot({ path: `${SHOTS}/look-02-try.png`, fullPage: true })
step(`推荐试算: ${nowN} posts by the saved rules beside 6 by the page's; for one who picked 火锅烧烤 the hot pot is liked ${hotLike}`)

// ---- saved: at once ----
const feed = async () => api(admin, 'GET', `/plaza/${makati.id}/feed`)
expect((await feed()).posts.length >= 7, 'before the saving the plaza gives more than six at once')
await admin.click(tid('ry-to-rules'))
await admin.waitForSelector(tid('reco-rules'))
expect(await admin.locator(tid('rr-f-batch')).inputValue() === '6' && await admin.locator(`${tid('rr-dirty')}[data-n="1"]`).count() === 1, 'back on 推荐规则 the 6 is still there, not saved')
await admin.click(tid('rr-save'))
await admin.waitForSelector(tid('rr-saved'))
const page6 = await feed()
expect(page6.posts.length === 6 && page6.more === true, `after the saving the plaza gives six at once: ${page6.posts.length}, more ${page6.more}`)
const logLine = await admin.locator(tid('rr-log-line')).first().innerText()
expect(logLine.includes('每次给读者几条') && logLine.includes('10 → 6') && logLine.includes('admin'), `the log: ${logLine}`)
// the design's numbers put back
await admin.click(tid('rr-reset'))
await admin.waitForSelector(`${tid('rr-dirty')}[data-n="1"]`)
await admin.click(tid('rr-save'))
await admin.waitForSelector(tid('rr-saved'))
expect((await api(admin, 'GET', '/admin/community/reco/rules')).rules.batch === 10 && (await feed()).posts.length >= 7, 'the defaults filled in and saved: ten at a time again')
step('saved: the plaza gives six at once, the log says 10 → 6 and who; 填回默认值 and a saving put ten back')

// ---- 查一查: a reader ----
const reader = `读者甲${stamp}`
const ann = await customer(phoneSize, reader)
await api(ann, 'POST', '/customer/reco/tags', { ids: [hotpot.id] })
await api(ann, 'POST', `/posts/${cook}/like`, { on: true })
await admin.goto(BASE + '/admin/community/heat?tab=look')
await admin.waitForSelector(tid('reco-look'))
await admin.fill(tid('rl-q'), reader)
await admin.click(tid('rl-find'))
await admin.click(`${tid('rl-hit')}:has-text("${reader}")`)
await admin.waitForSelector(tid('rl-reader'))
expect(await admin.locator(tid('rl-reader')).getAttribute('data-on') === '1', 'her 按兴趣推荐 is on')
const line = (id) => admin.locator(`${tid('rl-tag')}[data-id="${id}"]`)
await line(hotpot.id).waitFor()
// 火锅烧烤: 10 points in both ledgers; the strongest tag counts as 0.4 of all
// (10 + what the like gave 家常做法), so it is at 1 in both: 0.4 + 0.4 = 0.8
expect(near(Number(await line(hotpot.id).getAttribute('data-strength')), 0.8) && (await line(hotpot.id).innerText()).includes('自己选的'),
  `火锅烧烤, picked, at 0.80: ${await line(hotpot.id).innerText()}`)
const cookTags = (await api(admin, 'GET', `/admin/community/reco/posts/${cook}`)).tags
expect(cookTags.some(x => x.id === cooking.id), `the cooking post is tagged 家常做法: ${JSON.stringify(cookTags)}`)
expect(await line(cooking.id).count() === 1 && Number(await line(cooking.id).getAttribute('data-long')) === 3, `家常做法 has the 3 points of a like: ${await line(cooking.id).innerText()}`)
expect((await admin.locator(tid('rl-close')).count()) >= 1, 'the writer she liked is among those she is close to')
// the page she would be given: she read no city yet, so one is picked
await admin.selectOption(tid('rl-city'), String(makati.id))
await admin.waitForSelector(`${tid('rtl-reader')} ${tid('rtl-row')}`)
const hers = admin.locator(`${tid('rtl-reader')} ${tid('rtl-row')}[data-id="${hot}"]`)
expect(await hers.count() === 1 && Number(await hers.getAttribute('data-like')) > 1, `the hot pot is on her page, liked more than 1: ${await hers.getAttribute('data-like')}`)
await admin.waitForTimeout(200)
await admin.screenshot({ path: `${SHOTS}/look-03-reader.png`, fullPage: true })
step('查一查 a reader: 火锅烧烤 picked at 0.80, 家常做法 from a like, whom she is close to, and the page 推荐 would give her in Makati')

// ---- 查一查: a post, and the platform's hand on it ----
await admin.click(tid('rl-sub-post'))
await admin.fill(tid('rl-post-no'), String(hot))
await admin.click(tid('rl-post-go'))
await admin.waitForSelector(`${tid('rl-post')}[data-id="${hot}"]`)
expect(await admin.locator(tid('rl-p-tags')).getAttribute('data-by') === 'rule' && await admin.locator(`${tid('rl-p-tag')}[data-id="${hotpot.id}"]`).count() === 1, 'tagged 火锅烧烤 by the rules')
expect(await admin.locator(tid('rl-post')).getAttribute('data-off') === '0' && (await admin.locator(tid('rl-off-note')).innerText()).includes('会进推荐'), 'it may be recommended')
expect(await admin.locator(tid('rl-ring')).count() === 4, 'four distances')
// its tags by hand: what it has is taken off, then 家常做法 first and 火锅烧烤 second
await admin.click(tid('rl-tags-edit'))
while (await admin.locator(`${tid('rl-e-tag')}.on`).count() > 0) await admin.locator(`${tid('rl-e-tag')}.on`).first().click()
expect(await admin.locator(`${tid('rl-e-tag')}.on`).count() === 0 && await admin.locator(tid('rl-tags-save')).isDisabled(), 'no tag picked: nothing to save')
await admin.click(`${tid('rl-e-tag')}[data-code=cooking]`)
await admin.click(`${tid('rl-e-tag')}[data-code=hotpot]`)
await admin.click(tid('rl-tags-save'))
await admin.waitForSelector(`${tid('rl-p-tags')}[data-by=admin]`)
const set = await admin.locator(tid('rl-p-tag')).evaluateAll(els => els.map(e => `${e.dataset.id}:${e.dataset.w}`))
expect(set.join() === `${cooking.id}:0.6,${hotpot.id}:0.4`, `家常做法 60%, 火锅烧烤 40%: ${set}`)
expect(await admin.locator(tid('rl-saved')).count() === 1 && await admin.locator(tid('rl-tags-auto')).count() === 1, 'changed, and it can be given back')
// kept longer
await admin.click(tid('rl-life-edit'))
await admin.selectOption(tid('rl-e-life'), 'ever')
await admin.click(tid('rl-life-save'))
await admin.waitForSelector(`${tid('rl-post')}[data-life=ever]`)
expect(await admin.locator(tid('rl-p-life')).getAttribute('data-by') === 'admin', 'its life is set by hand')
// worked out again: what was set by hand stays
for (let i = 0; i < 20 && (await api(admin, 'POST', '/admin/community/reco/tags/run', {})).tagged > 0; i++);
const kept = await api(admin, 'GET', `/admin/community/reco/posts/${hot}`)
expect(kept.tags_by === 'admin' && kept.tags.map(x => x.id).join() === `${cooking.id},${hotpot.id}` && kept.life === 'ever', `after the rules ran again: ${JSON.stringify(kept.tags)} ${kept.life}`)
await admin.waitForTimeout(200)
await admin.screenshot({ path: `${SHOTS}/look-04-post.png`, fullPage: true })
// kept out of 推荐: read to its end, the plaza's 推荐 has it no more; 附近 has
const inRec = async () => {
  let cursor = ''
  for (let i = 0; i < 40; i++) {
    const p = await api(admin, 'GET', `/plaza/${makati.id}/feed${cursor ? '?cursor=' + cursor : ''}`)
    if (p.posts.some(x => x.id === hot)) return true
    if (!p.more || !p.posts.length) return false
    cursor = p.cursor
  }
  return false
}
const inNear = async () => (await api(admin, 'GET', `/plaza/${makati.id}/feed?tab=new`)).posts.some(x => x.id === hot)
expect(await inRec() && await inNear(), 'before: the hot pot is in 推荐 and under 附近')
await admin.click(tid('rl-off'))
await admin.waitForSelector(`${tid('rl-post')}[data-off="1"]`)
expect((await admin.locator(tid('rl-off-note')).innerText()).includes('不进推荐'), 'the page says it is kept out')
expect(!(await inRec()) && await inNear(), 'kept out: not in 推荐, still under 附近')
await admin.click(tid('rl-off'))
await admin.waitForSelector(`${tid('rl-post')}[data-off="0"]`)
expect(await inRec(), 'let in again: in 推荐')
// a link opens the post
await admin.goto(BASE + `/admin/community/heat?post=${hot}`)
await admin.waitForSelector(`${tid('rl-post')}[data-id="${hot}"]`)
expect(await admin.locator(`${tid('cyh-tab-look')}.on`).count() === 1, '?post= opens 查一查 on the post')
step(`查一查 a post: tags by hand 家常做法 60% / 火锅烧烤 40% and its life stay when the rules run again; kept out of 推荐 it is under 附近 alone; let in again`)

// ---- 总览's seventh number, and how many are into a tag ----
await admin.goto(BASE + '/admin/community/heat')
await admin.waitForSelector(tid('rb'))
await admin.waitForSelector(`${tid('rb-tile')}[data-key=no]`)
expect(await admin.locator(tid('rb-tile')).count() === 7 && (await admin.locator(`${tid('rb-tile')}[data-key=no]`).innerText()).includes('不感兴趣'), 'seven numbers, the seventh 被“不感兴趣”的比例')
await admin.click(tid('cyh-tab-tags'))
const tagRow = admin.locator(`${tid('rt-row')}[data-code=hotpot]`)
await tagRow.waitFor()
expect(Number(await tagRow.getAttribute('data-fans')) >= 1, `火锅烧烤 has the reader who picked it: ${await tagRow.getAttribute('data-fans')}`)
expect((await admin.locator(tid('rt-table')).innerText()).includes('多少人感兴趣'), 'the column 多少人感兴趣')
step(`总览 has seven numbers; 兴趣标签: ${await tagRow.getAttribute('data-fans')} into 火锅烧烤`)

// ---- as it was ----
await ann.context().close()
await api(admin, 'PUT', `/admin/community/reco/posts/${hot}`, { tags_auto: true, life_auto: true })
await api(admin, 'PUT', '/admin/community/reco/rules', rulesBefore.rules)
await api(admin, 'PUT', '/admin/community/settings', settingsBefore)

expect(errors.length === 0, `page errors: ${errors.join(' | ')}`)
await browser.close()
console.log('plaza-look: all good')

})().catch(e => { console.error(e); process.exit(1) })
