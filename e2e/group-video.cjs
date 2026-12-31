// Videos in groups in a real browser (docs/CHAT_VIDEO_DESIGN.md 第 2 批②,
// 第 26 节): in a group customers made, Ann picks a video from “+” → 视频,
// looks at it and sends it; the model (the stub: the file's name says what it
// answers) lets it out, so Ben reads [视频] in his inbox and plays it. Her
// next one it keeps back: only she sees “这个视频没发出去” with the minute and
// why, and Ben's page never has it. She appeals; the platform's queue names
// it 群视频申诉, plays it and lets it out, and Ben sees it at once. Ben
// reports her first as 不是自己拍的、搬运影视剧. The platform's 社区 → 视频 →
// 聊天 lists 粉丝群 and 自建群 with 先看画面 on, and “用了多少” counts the
// day's videos, numbers only.
// Files in the database: videos of a minute at most.
// Needs seed data, ffmpeg and OTP_DEV_ECHO=true:
//   BASE_URL=http://localhost:8080 node e2e/group-video.cjs
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync, mkdtempSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const files = mkdtempSync(join(tmpdir(), 'group-video-'))
const errors = []
const t0 = Date.now()
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

// the name of the file is what the stub model answers to
function clip(name, secs) {
  const to = join(files, name)
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', `testsrc2=s=640x360:r=30:d=${secs}`, '-f', 'lavfi', '-i', `sine=frequency=440:beep_factor=4:d=${secs}`,
    '-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '23', '-g', '60', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '96k', to])
  return to
}

const browser = await chromium.launch()
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource|net::ERR/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const call = (page, method, path, data) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
const api = async (page, method, path, data) => {
  const r = await call(page, method, path, data)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
async function customer(next) {
  const p = await open()
  await p.goto(BASE + `/account/login?next=${encodeURIComponent(next)}`)
  await p.waitForURL(u => u.pathname === '/account/login')
  await p.fill(tid('login-phone'), phone())
  await p.check(tid('login-agree'))
  await p.click(tid('login-send'))
  await p.waitForURL(u => u.pathname === next.split('?')[0])
  return p
}
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
async function member(name) {
  const p = await customer('/messages')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return p
}
const videos = (page, mine) => page.locator(`${tid('gm')}[data-kind=video]${mine ? '[data-mine]' : ':not([data-mine])'}`)
// send picks a video from “+”, looks at it and sends it; it is in the group
// (or, kept back, in its sender's list alone) once the server sent it
async function send(page, file, before) {
  await page.click(tid('gc-plus'))
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), page.click(tid('gc-video'))])
  await chooser.setFiles(file)
  await page.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
  await page.click(tid('cv-send'))
  await page.locator(tid('cv-pick')).waitFor({ state: 'detached' })
  await page.waitForFunction(n => document.querySelectorAll('[data-testid=gm][data-kind=video][data-mine]').length > n, before, { timeout: 90000 })
  await page.locator(tid('gc-video-going')).waitFor({ state: 'detached', timeout: 30000 })
}

const admin = await open({ width: 1366, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
// the stub model looks at a group's videos; the rules as they come (an earlier run may have left them changed)
const settings = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...settings, ai_on: true, ai_model: 'stub' })
const rules = await api(admin, 'GET', '/admin/community/video-rules')
await api(admin, 'PUT', '/admin/community/video-rules', { ...rules.rules, chat: rules.defaults.chat })

// ---- a group customers made: Ann's video goes out, Ben plays it ----
const ann = await member('小安'), ben = await member('小贝')
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: `周末聚餐 ${stamp}`, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
await api(ben, 'POST', '/customer/own-groups/join', { code })
await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gc-input'))
const dinner = clip('dinner.mp4', 5)
await send(ann, dinner, 0)
const first = videos(ann, true).first()
expect(/0:0[45]/.test(await first.locator(tid('gm-video')).innerText()), 'it says how long it is')
expect(await first.locator(tid('gm-video-held')).count() === 0, 'let out: no note under it')
await shot(ann, 'gv1-sent')
step('“+” → 视频 in a group customers made: looked at, sent through the server and in the group')

await ben.goto(BASE + '/messages')
const row = ben.locator(`.ib-row[data-kind=group][data-id="${gid}"]`)
// the page shows the list it kept first, then the one of now
await row.filter({ hasText: '[视频]' }).waitFor()
expect((await row.innerText()).includes('[视频]'), 'his inbox says [视频]: ' + await row.innerText())
await ben.goto(`${BASE}/groups/${gid}`)
const hers = videos(ben, false).first()
await hers.locator(tid('gm-video')).click()
await ben.locator(`${tid('cv-view')} ${tid('player-video')}`).waitFor()
await ben.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 2, null, { timeout: 20000 })
await ben.click(tid('cv-view-close'))
await ben.locator(tid('cv-view')).waitFor({ state: 'detached' })
step('Ben reads [视频] in his inbox and plays it full screen')

// ---- the model keeps the next back: Ann alone sees why ----
await send(ann, clip('stubviolation.mp4', 4), 1)
const held = ann.locator(tid('gm-video-held'))
await held.waitFor()
const why = await held.innerText()
expect(why.includes('这个视频没发出去') && why.includes('0:01 前后的画面') && why.includes('群里的人看不到它') && why.includes('只有你自己看得到'), 'what she reads: ' + why)
await shot(ann, 'gv2-held')
await ben.waitForTimeout(2000)
expect(await videos(ben, false).count() === 1, 'Ben\'s page never has it')
const page = await api(ben, 'GET', `/customer/groups/${gid}`)
expect(page.messages.filter(m => m.kind === 'video').length === 1, 'nor what the server gives him')
step('the model keeps the next back: only Ann sees 这个视频没发出去, the minute and why; Ben neither sees nor fetches it')

// ---- she appeals; the platform lets it out; Ben sees it at once ----
await held.locator(tid('gm-video-appeal')).click()
await ann.fill(tid('gc-appeal-text'), '这是我们周末聚餐拍的')
await ann.click(tid('gc-appeal-send'))
await ann.locator(tid('gm-video-appealed')).waitFor()
expect((await ann.innerText(tid('gc-notice-line'))).includes('已提交申诉'), 'she is told it went')
const token = (await api(ann, 'GET', `/customer/groups/${gid}`)).messages.filter(m => m.kind === 'video').pop().video.src.split('/').pop()
await admin.goto(BASE + '/admin/community')
const kase = admin.locator(`${tid('cyq-case')}:has(img[src="/api/v1/chat-media/${token}/poster"])`)
await kase.waitFor()
expect((await kase.innerText()).includes('群视频申诉'), 'the queue names it: ' + await kase.innerText())
await kase.click()
await admin.locator(`video[src="/api/v1/chat-media/${token}"]`).waitFor()
expect((await admin.innerText('body')).includes('这是我们周末聚餐拍的'), 'her words are in the case')
await shot(admin, 'gv3-queue')
await admin.click(`${tid('cyq-decide')} input[data-decision=keep]`)
await admin.click(tid('cyq-go'))
// decided, the queue goes on to the next
await kase.waitFor({ state: 'detached' })
await ben.waitForFunction(() => document.querySelectorAll('[data-testid=gm][data-kind=video]:not([data-mine])').length === 2, null, { timeout: 15000 })
await ann.locator(tid('gm-video-held')).waitFor({ state: 'detached', timeout: 15000 })
step('she appeals; the platform\'s queue names it 群视频申诉, plays it and lets it out; Ben sees it at once')

// ---- Ben reports her first: a video's own reasons ----
await hers.locator('.gm-bub').click({ position: { x: 2, y: 2 } })
await ben.click(tid('gc-report'))
await ben.waitForSelector(tid('grp-report'))
const reasons = await ben.innerText(tid('grp-report'))
expect(reasons.includes('不是自己拍的、搬运影视剧') && reasons.includes('视频内容不当'), 'a video\'s reasons: ' + reasons)
await ben.click('[data-reason=copied]')
await shot(ben, 'gv4-report')
await ben.click(tid('grp-report-send'))
await ben.locator(`${tid('gc-notice-line')}:has-text("已收到举报")`).waitFor()
step('Ben reports her first as 不是自己拍的、搬运影视剧')

// ---- the platform: 先看画面 for the two groups, the day's numbers ----
await admin.goto(BASE + '/admin/community/videos?tab=chat')
await admin.locator(tid('vc-rules')).waitFor()
for (const k of ['fan', 'own']) {
  expect(await admin.locator(`${tid('vc-on-' + k)}:checked`).count() === 1 && await admin.locator(`${tid('vc-look-' + k)}:checked`).count() === 1, '先看画面 on: ' + k)
}
expect(await admin.locator(tid('vc-look-store')).count() === 0, 'a store\'s chat is not looked at')
const use = admin.locator(tid('vc-use'))
await use.waitFor()
expect(Number(await admin.locator(`${tid('vc-use-kind')}[data-kind=own]`).getAttribute('data-n')) >= 2, 'the groups\' videos are counted')
const look = await admin.innerText(tid('vc-use-look'))
expect(/没通过 [1-9]/.test(look), 'one kept back is counted: ' + look)
expect((await use.innerText()).includes('只有数字'), 'it says it shows numbers only')
await use.scrollIntoViewIfNeeded()
await shot(admin, 'gv5-use')
step('社区 → 视频 → 聊天: 粉丝群 and 自建群 with 先看画面 on, “用了多少” counts the day\'s videos')

await api(admin, 'PUT', '/admin/community/settings', settings)
expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-video: all good')
})().catch(e => { console.error(e); process.exit(1) })
