// Videos in the conversations of two people in a real browser
// (docs/CHAT_VIDEO_DESIGN.md 第 2 批): two group mates in private, a listing's
// conversation and an application's take videos the way a store's chat does.
// Ann picks a video in her private chat with Ben, looks at it and sends it;
// Ben never wrote to her, so it comes covered (对方发来一个视频 · 点了才显示):
// a tap shows it, the next plays it; his inbox says [视频]. He reports it as
// 视频内容不当; the platform's queue has it and opens it there. Once Ben
// answers, her next video shows at once. The platform's 社区 → 视频 → 聊天
// lists the three new chats with 陌生人先模糊; turned off for 群友私聊, the
// same first video shows plain.
// Files in the database: videos of a minute at most.
// Needs seed data, ffmpeg and OTP_DEV_ECHO=true:
//   BASE_URL=http://localhost:8080 node e2e/deal-video.cjs
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync, mkdtempSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const files = mkdtempSync(join(tmpdir(), 'deal-video-'))
const errors = []
const t0 = Date.now()
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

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
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const stamp = [...String(Date.now() % 1e6).padStart(6, '0')].map(d => 'abcdefghij'[Number(d)]).join('')
async function member(name) {
  const p = await customer('/messages')
  await api(p, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `${name}${stamp}`, age_min: 0 })
  return p
}
const say = async (page, text) => {
  await page.fill(tid('deal-input'), text)
  await page.click(tid('deal-send'))
  await page.waitForSelector(`${tid('deal-msg')}[data-mine=true]:has-text("${text}")`)
}
// send picks a video in the chat's box, looks at it and sends it; the
// video is in the chat as one's own once the server sent it
async function send(page, file, before) {
  await page.setInputFiles(tid('deal-video-file'), file)
  await page.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
  await page.click(tid('cv-send'))
  await page.locator(tid('cv-pick')).waitFor({ state: 'detached' })
  await page.waitForFunction(n => document.querySelectorAll('[data-testid=deal-msg][data-mine=true] [data-testid=deal-video]').length > n, before, { timeout: 90000 })
  await page.locator(tid('deal-video-going')).waitFor({ state: 'detached', timeout: 30000 })
}

const admin = await open({ width: 1366, height: 900 })
await login(admin, 'admin')
// the rules as they come: an earlier run may have left them changed
const rules = await api(admin, 'GET', '/admin/community/video-rules')
await api(admin, 'PUT', '/admin/community/video-rules', { ...rules.rules, chat: rules.defaults.chat })

// ---- two group mates: Ann sends Ben a video before he ever wrote, once he has taken her chat ----
const ann = await member('小安'), ben = await member('小贝')
const gid = (await api(ann, 'POST', '/customer/own-groups', { name: `楼下邻居 ${stamp}`, intro: '', notes_ok: true, anyway: true })).id
const code = (await api(ann, 'GET', `/customer/own-groups/${gid}/link`)).code
await api(ben, 'POST', '/customer/own-groups/join', { code })
const benHandle = (await api(ben, 'GET', '/customer/community')).handle
const chat = (await api(ann, 'POST', '/customer/dms', { handle: benHandle })).id
await ann.goto(`${BASE}/me/chats/${chat}`)
await ann.waitForSelector(tid('deal-input'))
await say(ann, '你好，我是三楼的小安')
// words alone go until he has taken the chat (docs/CONTACTS_DESIGN.md §6); he takes it and writes nothing
expect(await ann.locator(tid('deal-video-pick')).count() === 0, 'no video before he has taken the chat')
await api(ben, 'POST', `/customer/dms/${chat}/accept`)
const short = clip('short.mp4', 5)
await ann.locator(tid('deal-video-pick')).waitFor()
await send(ann, short, 0)
expect(/0:0[45]/.test(await ann.locator(`${tid('deal-msg')}[data-mine=true] ${tid('deal-video')}`).first().innerText()), 'it says how long it is')
expect(await ann.locator(`${tid('deal-video')}[data-blur]`).count() === 0, 'her own is not covered')
await shot(ann, 'dv1-sent')
step('a video picked in a private chat is looked at, sent through the server and in the chat')

// ---- Ben: covered, [视频] in his inbox, shown, played ----
await ben.goto(BASE + '/messages')
const row = ben.locator(`${tid('dm-row')}[data-id="${chat}"]`)
// the page shows the list it kept first, then the one of now
await row.filter({ hasText: '[视频]' }).waitFor()
expect((await row.innerText()).includes('[视频]'), 'his inbox says [视频]: ' + await row.innerText())
await row.click()
await ben.waitForURL(u => u.pathname === `/me/chats/${chat}`)
const covered = ben.locator(`${tid('deal-msg')}[data-mine=false] ${tid('deal-video')}`).first()
await covered.waitFor()
expect(await covered.getAttribute('data-blur') !== null, 'covered for one who never wrote')
const words = await covered.innerText()
expect(words.includes('对方发来一个视频') && words.includes('点了才显示'), 'what the cover says: ' + words)
await shot(ben, 'dv2-covered')
await covered.click()
await ben.waitForFunction(() => !document.querySelector('[data-testid=deal-msg][data-mine=false] [data-testid=deal-video]')?.hasAttribute('data-blur'))
expect(await ben.locator(tid('cv-view')).count() === 0, 'the first tap only shows it')
await covered.click()
await ben.locator(`${tid('cv-view')} ${tid('player-video')}`).waitFor()
await ben.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 2, null, { timeout: 20000 })
await shot(ben, 'dv3-played')
await ben.click(tid('cv-view-close'))
await ben.locator(tid('cv-view')).waitFor({ state: 'detached' })
step('Ben never wrote: covered (对方发来一个视频 · 点了才显示), [视频] in his inbox; a tap shows it, the next plays it')

// ---- reported as 视频内容不当: the platform's queue opens it ----
await ben.locator(`${tid('deal-msg')}[data-mine=false]:has(${tid('deal-video')}) ${tid('deal-report')}`).click()
await ben.locator('label:has-text("视频内容不当")').click()
await ben.click(tid('job-report-send'))
await ben.locator(`${tid('deal-note')}:has-text("已收到")`).waitFor()
const token = (await api(ben, 'GET', `/customer/dms/${chat}`)).messages.find(m => m.kind === 'video').data.token
expect((await admin.request.get(`${BASE}/api/v1/chat-media/${token}`, { headers: { Range: 'bytes=0-99' } })).status() === 206, 'the platform opens the reported video')
await admin.goto(BASE + '/admin/community')
await admin.locator(`${tid('cyq-case')}:has(img[src="/api/v1/chat-media/${token}/poster"])`).click()
await admin.locator(`video[src="/api/v1/chat-media/${token}"]`).waitFor()
expect((await admin.innerText('body')).includes('视频内容不当'), 'the reason is named')
await shot(admin, 'dv4-queue')
step('reported as 视频内容不当: the platform\'s queue has it and opens the video')

// ---- Ben answers: her next one shows at once ----
await say(ben, '收到，谢谢')
// over the stream, not the page's read every 30 s
await ann.waitForSelector(`${tid('deal-msg')}[data-mine=false]:has-text("收到，谢谢")`, { timeout: 10000 })
step('Ben answers; Ann\'s page hears it at once')
await send(ann, short, 1)
await ben.waitForFunction(() => document.querySelectorAll('[data-testid=deal-msg][data-mine=false] [data-testid=deal-video]').length === 2, null, { timeout: 30000 })
expect(await ben.locator(`${tid('deal-msg')}[data-mine=false] ${tid('deal-video')}`).nth(1).getAttribute('data-blur') === null, 'sent after he wrote: shown at once')
step('Ann\'s next video shows at once')

// ---- the platform: the three chats, 陌生人先模糊 off for 群友私聊 ----
await admin.goto(BASE + '/admin/community/videos?tab=chat')
await admin.locator(tid('vc-rules')).waitFor()
for (const k of ['member', 'listing', 'application']) {
  expect(await admin.locator(`${tid('vc-on-' + k)}:checked`).count() === 1 && await admin.locator(`${tid('vc-blur-' + k)}:checked`).count() === 1, 'listed with its cover on: ' + k)
}
expect(await admin.locator(tid('vc-blur-store')).count() === 0, 'a store\'s chat covers nothing')
await admin.uncheck(tid('vc-blur-member'))
await shot(admin, 'dv5-rules')
await admin.click(tid('vc-save'))
await admin.locator(tid('vc-saved')).waitFor()
const cat = await member('小西')
await api(cat, 'POST', '/customer/own-groups/join', { code })
const catChat = (await api(ann, 'POST', '/customer/dms', { handle: (await api(cat, 'GET', '/customer/community')).handle })).id
await ann.goto(`${BASE}/me/chats/${catChat}`)
await say(ann, '你好')
await api(cat, 'POST', `/customer/dms/${catChat}/accept`)
await ann.locator(tid('deal-video-pick')).waitFor()
await send(ann, short, 0)
await cat.goto(`${BASE}/me/chats/${catChat}`)
await cat.locator(`${tid('deal-msg')}[data-mine=false] ${tid('deal-video')}`).waitFor()
expect(await cat.locator(`${tid('deal-video')}[data-blur]`).count() === 0, 'covering switched off: shown')
await api(admin, 'PUT', '/admin/community/video-rules', { ...rules.rules, chat: rules.defaults.chat })
step('社区 → 视频 → 聊天 lists the three new chats with 陌生人先模糊; turned off for 群友私聊, a first video shows plain')

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('deal-video: all good')
})().catch(e => { console.error(e); process.exit(1) })
