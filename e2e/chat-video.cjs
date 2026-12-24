// Videos in a store's chat in a real browser (docs/CHAT_VIDEO_DESIGN.md): a
// customer picks one, looks at it before it goes, it is made to one standard
// on this computer and goes through the server in pieces, and the server
// puts it in the chat once it is all there.
// Files in the database to begin with: a video of a minute at most; one of
// 70 seconds asks for a part, one of 6 seconds goes, the store plays it full
// screen and saves it. The platform turns videos of store chats off and on
// (社区 → 视频 → 聊天). Then an object store (MinIO): the 70 seconds go whole,
// in two pieces through this server, never to the bucket from the page;
// "正在发送视频…" at the store while it goes; paused and gone on; on another
// page the bar says how far it is and leads back; the page closed half way,
// the same file picked again sends only what is missing.
// Needs seed data, ffmpeg, OTP_DEV_ECHO=true and for all but the first part an
// S3-compatible server with its two buckets made (MinIO: "admin buckets"):
//   BASE_URL=http://localhost:8080 E2E_S3_ENDPOINT=http://127.0.0.1:9000 E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin \
//     E2E_S3_PUBLIC=e2e-public E2E_S3_PRIVATE=e2e-private node e2e/chat-video.cjs
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync, mkdtempSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const S3 = process.env.E2E_S3_ENDPOINT
const PUB = process.env.E2E_S3_PUBLIC || 'e2e-public', PRIV = process.env.E2E_S3_PRIVATE || 'e2e-private'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const files = mkdtempSync(join(tmpdir(), 'chat-video-'))
const errors = []
const t0 = Date.now()
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

// clip draws a video as a phone would film it: frames a second, a tone
function clip(name, secs, size, fps) {
  const to = join(files, name)
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', `testsrc2=s=${size}:r=${fps}:d=${secs}`, '-f', 'lavfi', '-i', `sine=frequency=440:beep_factor=4:d=${secs}`,
    '-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '23', '-g', String(fps * 2), '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '96k', to])
  return to
}

const browser = await chromium.launch()
const watch = (page) => {
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|net::ERR/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  return watch(await ctx.newPage())
}
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.status() === 204 ? null : r.json()
}
// the bubble of the video on its way is at one of the steps; a failure says why at once
async function at(page, steps, ms = 90000) {
  const list = [].concat(steps)
  await page.waitForFunction(l => { const s = document.querySelector('[data-testid=cv-bubble]')?.dataset.step; return s && (l.includes(s) || s === 'failed') }, list, { timeout: ms }).catch(async e => {
    const b = page.locator(tid('cv-bubble'))
    throw new Error(`waiting for ${list}: ${await b.count() ? `the video is at "${await b.getAttribute('data-step')}": ${await b.innerText()}` : 'no video on its way'} (${e.message})`)
  })
  const s = await page.getAttribute(tid('cv-bubble'), 'data-step')
  if (!list.includes(s)) throw new Error(`the video is at "${s}": ${await page.innerText(tid('cv-bubble'))}`)
}

const admin = await open({ width: 1280, height: 900 })
await login(admin, 'admin')
const was = await api(admin, 'GET', '/admin/storage')
if (was.driver === 's3') await api(admin, 'PUT', '/admin/storage', { driver: 'db' })
// videos of store chats on, whatever a run before left
const rules = (await api(admin, 'GET', '/admin/community/video-rules')).rules
if (rules.chat.off || !rules.chat.kinds.store.on) await api(admin, 'PUT', '/admin/community/video-rules', { ...rules, chat: { ...rules.chat, off: false, kinds: { ...rules.chat.kinds, store: { ...rules.chat.kinds.store, on: true } } } })

// ---- a customer writes to a store, which has the chat open ----
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const cust = await open({ width: 390, height: 844 })
let base = ''
const direct = []
cust.on('request', r => {
  const m = r.url().match(/\/api\/v1(\/customer\/im\/[^/?]+)\/videos$/)
  if (m && r.method() === 'POST') base = m[1]
  if (S3 && r.url().startsWith(S3)) direct.push(r.url())
})
await cust.goto(BASE + '/chat/makati')
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), local)
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/chat/makati')
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
const hello = '发个视频给你看 ' + local.slice(-4)
await cust.fill(tid('chat-input'), hello)
await cust.click(tid('chat-send'))
await cust.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)

const desk = await open({ width: 1280, height: 800 })
await login(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: hello }).click()
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("${hello}")`)
step('a customer writes to a store, and the store has the chat open')

// ---- files in the database: a minute at most ----
const short = clip('short.mp4', 6, '640x360', 30), long = clip('long.mp4', 70, '960x540', 60)
await cust.setInputFiles(tid('chat-video-file'), long)
await cust.locator(tid('cv-must-cut')).waitFor({ timeout: 30000 })
expect(/1 分钟/.test(await cust.innerText(tid('cv-must-cut'))), 'without an object store a minute is the most: ' + await cust.innerText(tid('cv-must-cut')))
expect(await cust.locator(`${tid('cv-send')}[disabled]`).count() === 1, 'it cannot be sent before a part is chosen')
await shot(cust, 'cv1-must-cut')
await cust.click(tid('cv-cancel'))
await cust.locator(tid('cv-pick')).waitFor({ state: 'detached' })
await cust.setInputFiles(tid('chat-video-file'), short)
await cust.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
await cust.locator(`${tid('cv-preview')}`).waitFor()
await shot(cust, 'cv2-preview')
await cust.click(tid('cv-send'))
await cust.locator(tid('cv-pick')).waitFor({ state: 'detached' })
const got = desk.locator(`${tid('chat-msg')}[data-mine=false] ${tid('chat-video')}`)
await got.first().waitFor({ timeout: 90000 })
await cust.locator(tid('chat-video-going')).waitFor({ state: 'detached', timeout: 30000 })
await cust.locator(`${tid('chat-msg')}[data-mine=true] ${tid('chat-video')}`).waitFor()
expect(/0:0[56]/.test(await got.first().innerText()), 'it says how long it is: ' + await got.first().innerText())
step('without an object store 70 seconds ask for a part; 6 seconds are looked at, sent and in the store\'s chat')

await got.first().click()
const played = desk.locator(`${tid('cv-view')} ${tid('player-video')}`)
await played.waitFor()
await desk.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 2, null, { timeout: 20000 })
const src = new URL(await played.getAttribute('src'), BASE).href
const part = await desk.request.get(src, { headers: { Range: 'bytes=0-99' } })
expect(part.status() === 206, `the video answers range requests: ${part.status()}`)
await shot(desk, 'cv3-played')
const [kept] = await Promise.all([desk.waitForEvent('download'), desk.click(tid('cv-save'))])
expect(/\.mp4$/.test(kept.suggestedFilename()), 'saved as an MP4: ' + kept.suggestedFilename())
await desk.click(tid('cv-view-close'))
await desk.locator(tid('cv-view')).waitFor({ state: 'detached' })
step('the store plays it full screen and saves it')

// ---- the platform turns videos of store chats off, and on again ----
await admin.goto(BASE + '/admin/community/videos?tab=chat')
await admin.locator(tid('vc-rules')).waitFor()
await admin.uncheck(tid('vc-on-store'))
await admin.click(tid('vc-save'))
await admin.locator(tid('vc-saved')).waitFor()
await shot(admin, 'cv4-rules')
await cust.setInputFiles(tid('chat-video-file'), short)
await cust.locator(tid('chat-toast'), { hasText: '不能发视频' }).waitFor()
expect(!(await cust.locator(tid('cv-pick')).count()), 'no video is offered')
await admin.check(tid('vc-on-store'))
await admin.click(tid('vc-save'))
await admin.locator(tid('vc-saved')).waitFor()
step('社区 → 视频 → 聊天 turns videos of store chats off: the customer is told; and on again')

if (!S3) { console.log('skipped the rest: E2E_S3_ENDPOINT is not set'); await browser.close(); rmSync(files, { recursive: true }); return }

// ---- an object store: 70 seconds in two pieces ----
await api(admin, 'PUT', '/admin/storage', { driver: 's3', provider: 'minio', endpoint: S3, access_key_id: process.env.E2E_S3_KEY || 'minioadmin', secret: process.env.E2E_S3_SECRET || 'minioadmin',
  public_bucket: PUB, private_bucket: PRIV, cdn_base: `${S3}/${PUB}` })
try {
// a slow line: each piece takes a few seconds more to get there
await cust.route(/\/videos\/\d+\/parts\/\d+$/, async r => {
  if (r.request().method() === 'PUT') await new Promise(f => setTimeout(f, 4000))
  await r.continue().catch(() => { /* the page was closed meanwhile */ })
})
await cust.reload()
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
await cust.setInputFiles(tid('chat-video-file'), long)
await cust.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
expect(!(await cust.locator(tid('cv-must-cut')).count()), 'with an object store 70 seconds go whole')
// sent before it is made: it goes into the chat once it is all there
await cust.click(tid('cv-send'))
const bubble = cust.locator(tid('cv-bubble'))
await bubble.waitFor()
await desk.locator(tid('chat-typing'), { hasText: '正在发送视频' }).waitFor({ timeout: 20000 })
await shot(desk, 'cv5-typing')
await at(cust, 'run')
const id = await bubble.getAttribute('data-id')
expect(id && base, 'the video has its number')
await shot(cust, 'cv6-bubble')
await cust.click(tid('cv-pause'))
await cust.locator(tid('cv-go')).waitFor()
expect(/暂停/.test(await bubble.innerText()), 'it says it is paused: ' + await bubble.innerText())
await cust.click(tid('cv-go'))
await cust.locator(tid('cv-pause')).waitFor()
step('with an object store 70 seconds go whole; the store reads 正在发送视频…; paused and gone on')

// another page: the bar says how far, and leads back
await cust.click(tid('chat-back'))
await cust.waitForURL(u => u.pathname !== '/chat/makati')
await cust.locator(tid('cv-pill')).waitFor()
expect(/\d+%/.test(await cust.innerText(tid('cv-pill-pct'))), 'the bar says how far')
await shot(cust, 'cv7-pill')
await cust.click(tid('cv-pill-open'))
await cust.waitForURL(u => u.pathname === '/chat/makati')
await bubble.waitFor()
step('on another page the bar says how far it is and leads back to the chat')

// closed half way: the same file sends what is missing
await at(cust, ['run', 'sent'], 120000)
let first = await api(cust, 'GET', `${base}/videos/${id}`)
if (first.state === 'uploading' && first.got.length < first.parts) {
  await cust.reload()
  await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
  await at(cust, ['left', 'run', 'sent'], 30000)
  if (await cust.locator(tid('cv-again')).count()) {
    await shot(cust, 'cv8-left')
    await cust.setInputFiles(tid('cv-again-input'), long)
  }
  step('closed half way: the chat finds it again, and the same file goes on')
} else console.log('- it was all there before the page could be closed')

const second = got.nth(1)
await second.waitFor({ timeout: 240000 })
await cust.locator(tid('chat-video-going')).waitFor({ state: 'detached', timeout: 30000 })
expect(/1:10/.test(await second.innerText()), 'it says how long it is: ' + await second.innerText())
const v = await api(cust, 'GET', `${base}/videos/${id}`)
expect(v.state === 'ready' && v.parts === 2, `in two pieces: ${JSON.stringify(v)}`)
expect(!direct.length, 'the pieces go through this server, never to the bucket from the page: ' + direct[0])
await second.click()
await desk.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 2, null, { timeout: 20000 })
await shot(desk, 'cv9-long')
await desk.click(tid('cv-view-close'))
step('the 70 seconds are in the store\'s chat, in two pieces, and play')
} finally {
  await api(admin, 'PUT', '/admin/storage', { driver: 'db' }).catch(e => console.log(String(e)))
}

if (errors.length) throw new Error('errors on the pages:\n' + errors.join('\n'))
await browser.close()
rmSync(files, { recursive: true })
console.log('chat video: all good')

})().catch(e => { console.error(e); process.exit(1) })
