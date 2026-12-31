// 自建群里的语音消息 in a real browser (docs/USER_GROUP_DESIGN.md §7.4, Q13,
// 第一批下（三）): in a group customers made, the round button records when
// the box is empty (a fake microphone here); cancelled, nothing is sent; sent,
// the voice message is in the group with its length. The other member reads
// "[语音]" on the list, sees the red dot of one not played yet and plays it;
// one who is not in the group cannot fetch the recording, nor can the
// platform, until a member reports the message: then the platform's 自建群
// page plays that one.
// Usage: BASE_URL=http://localhost:8080 node e2e/own-group-voice.cjs   (needs seed data, OTP_DEV_ECHO=true and ffmpeg on the server)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
// a microphone that is always there and always allowed
const browser = await chromium.launch({ args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', '--autoplay-policy=no-user-gesture-required'] })
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['microphone'] })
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
const api = async (page, method, path, data) => {
  let r
  // the scripts run back to back from one address, which may write 60 times a
  // minute; what is turned away for that (429) was not handled: asked again
  for (let i = 0; ; i++) {
    r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
    if (r.status() !== 429 || i >= 6) break
    await page.waitForTimeout(10_000)
  }
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// a new customer signs in and lands on next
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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// letters only: a name with digits next to a store's can read like one
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
const groupName = `周末爬山 ${stamp}`

// ---- a group of two ----
const ann = await customer('/messages')
await api(ann, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小安${stamp}`, age_min: 0 })
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: groupName, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
const ben = await customer('/messages')
await api(ben, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `小贝${stamp}`, age_min: 0 })
expect((await api(ben, 'POST', '/customer/own-groups/join', { code })).group_id === gid, 'the friend is in')

await ann.goto(`${BASE}/groups/${gid}`)
await ann.waitForSelector(tid('gc-input'))
if (!(await api(ann, 'GET', `/customer/groups/${gid}`)).own.voice) {
  console.log('- this server has no ffmpeg: voice messages are not offered')
  expect(await ann.locator(tid('gc-mic')).count() === 0, 'no microphone button without the tools')
  await browser.close()
  return
}

// ---- the round button: a microphone while the box is empty, send once there are words ----
await ann.waitForSelector(tid('gc-mic'))
await ann.fill(tid('gc-input'), '明天几点')
expect(await ann.locator(tid('gc-mic')).count() === 0 && await ann.locator(tid('gc-send')).count() === 1, 'with words in the box the button sends them')
await ann.fill(tid('gc-input'), '')
await ann.waitForSelector(tid('gc-mic'))
// cancelled: nothing goes
await ann.click(tid('gc-mic'))
await ann.waitForSelector(tid('gc-recording'))
expect((await ann.innerText(tid('gc-recording'))).includes('最长 60 秒'), 'the bar says how long one may be')
await ann.waitForTimeout(1300)
await shot(ann, 'ugv-01-recording')
await ann.click(tid('gc-rec-cancel'))
await ann.waitForSelector(tid('gc-recording'), { state: 'detached' })
await ann.waitForTimeout(500)
expect(await ann.locator(tid('voice')).count() === 0, 'a cancelled recording sends nothing')
// recorded and sent
await ann.click(tid('gc-mic'))
await ann.waitForSelector(tid('gc-recording'))
await ann.waitForTimeout(2300)
await ann.click(tid('gc-rec-send'))
const mine = ann.locator(`${tid('gm')}[data-kind=voice][data-mine]`)
await mine.waitFor({ timeout: 30000 })
// it is the server's once its number is a real one
let sent
for (let i = 0; i < 60 && !sent; i++) {
  const page = await api(ann, 'GET', `/customer/groups/${gid}`)
  sent = page.messages.find(m => m.kind === 'voice')
  if (!sent) await ann.waitForTimeout(500)
}
expect(sent && sent.voice && sent.voice.sec >= 2 && sent.voice.sec <= 4 && /^\/api\/v1\/chat-media\/[0-9a-f]{32}$/.test(sent.voice.src), `the voice message as the server keeps it: ${JSON.stringify(sent)}`)
await ann.waitForSelector(`${tid('gm')}[data-seq="${sent.seq}"] ${tid('voice')}`)
expect(await ann.locator(tid('voice-new')).count() === 0, 'one\'s own voice message carries no red dot')
expect(/^0:0[2-4]$/.test((await mine.locator(tid('voice-time')).innerText()).trim()), 'it says how long it is')
await shot(ann, 'ugv-02-sent')
step('the owner records with the round button: cancelled, nothing goes; sent, a voice message of 2–4 seconds is in the group')

// ---- the other member: "[语音]" on the list, the red dot, playing it ----
await ben.goto(`${BASE}/messages`)
const row = ben.locator(`.ib-row[data-kind=group][data-id="${gid}"]`)
// the page shows the list it kept first, then the one of now
await row.filter({ hasText: '[语音]' }).waitFor()
expect((await row.innerText()).includes('[语音]'), `the list says it is a voice message: ${await row.innerText()}`)
await row.click()
await ben.waitForURL(u => u.pathname === `/groups/${gid}`)
const theirs = ben.locator(`${tid('gm')}[data-seq="${sent.seq}"] ${tid('voice')}`)
await theirs.waitFor()
expect(await theirs.locator(tid('voice-new')).count() === 1, 'not played yet: a red dot')
await theirs.locator(tid('voice-play')).click()
await theirs.and(ben.locator('[data-playing]')).waitFor({ timeout: 15000 })
await shot(ben, 'ugv-03-playing')
await ben.waitForFunction(sel => !document.querySelector(sel), `${tid('gm')}[data-seq="${sent.seq}"] ${tid('voice-new')}`, { timeout: 15000 })
expect(await ben.locator(tid('gc-acts')).count() === 0, 'playing it does not open the message\'s actions')
step('the other member reads [语音] on the list, sees the red dot and plays it')

// ---- who may fetch the recording: the members; not an outsider, not the platform before a report ----
const fetchIt = async (page) => (await page.request.fetch(BASE + sent.voice.src, { headers: { Range: 'bytes=4-7' } }))
const got = await fetchIt(ben)
expect(got.status() === 206 && got.headers()['content-type'] === 'audio/mp4' && (await got.body()).toString() === 'ftyp', `a member plays it from any point: ${got.status()}`)
const eve = await customer('/messages')
expect((await fetchIt(eve)).status() === 404, 'one who is not in the group cannot fetch it')
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
expect((await fetchIt(admin)).status() === 404, 'the platform cannot play what nobody reported')

// ---- reported from its menu: now the platform's page plays that one ----
await theirs.click({ button: 'right' })
await ben.locator(tid('msg-menu')).waitFor()
await ben.click(tid('msg-report'))
await ben.waitForSelector(tid('grp-report'))
await ben.click('[data-reason=harass]')
for (let i = 0; ; i++) {
  await ben.click(tid('grp-report-send'))
  if (await ben.waitForSelector(`${tid('gc-notice-line')}:has-text("已收到举报")`, { timeout: 7000 }).catch(() => null)) break
  expect((await ben.innerText(tid('grp-report'))).includes('太频繁'), 'the sheet says why the report did not go')
  if (i >= 8) throw new Error('the report did not go')
}
await admin.goto(`${BASE}/admin/community/own-groups?id=${gid}`)
await admin.waitForSelector(`${tid('cyo-detail')}[data-id="${gid}"]`)
const reported = admin.locator(`${tid('cyo-report')}[data-seq="${sent.seq}"]`).first()
await reported.waitFor()
const player = reported.locator(tid('cyo-voice'))
await player.waitFor()
expect((await player.getAttribute('src')) === sent.voice.src, 'the reported voice message, to play')
expect((await fetchIt(admin)).status() === 206, 'the platform plays the one that was reported')
await reported.scrollIntoViewIfNeeded()
await shot(admin, 'ugv-04-platform')
step('an outsider and the platform cannot fetch it; reported by a member, the platform\'s 自建群 page plays that one')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('own group voice: all good')
})().catch(e => { console.error(e); process.exit(1) })
