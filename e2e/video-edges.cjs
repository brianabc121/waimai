// The edges of a video on its way, in a real browser (review d70f746 F22,
// B49-11): what the chat and the post say and do when an answer is lost, a
// page is left, a file is chosen twice, a cover does not get there.
// Needs seed data, ffmpeg, OTP_DEV_ECHO=true and an S3-compatible server with
// its two buckets made (MinIO: "admin buckets"); without one only the first
// part runs:
//   BASE_URL=http://localhost:8080 E2E_S3_ENDPOINT=http://127.0.0.1:9000 E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin \
//     E2E_S3_PUBLIC=e2e-public E2E_S3_PRIVATE=e2e-private node e2e/video-edges.cjs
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
const files = mkdtempSync(join(tmpdir(), 'video-edges-'))
const errors = []
const t0 = Date.now()
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

// clip draws a video as a phone would film it: frames a second, a tone
function clip(name, secs, size, fps, hue = 0) {
  const to = join(files, name)
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', `testsrc2=s=${size}:r=${fps}:d=${secs}`, '-f', 'lavfi', '-i', `sine=frequency=440:beep_factor=4:d=${secs}`,
    '-vf', `hue=h=${hue}`, '-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '23', '-g', String(fps * 2), '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '96k', to])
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
  // no worker of the site between the page and the net: what is held back here is
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, serviceWorkers: 'block' })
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
const card = async (page, steps, ms = 60000) => {
  const list = [].concat(steps)
  await page.waitForFunction(l => { const s = document.querySelector('[data-testid=video-card]')?.dataset.step; return s && (l.includes(s) || s === 'failed') }, list, { timeout: ms })
  const s = await page.getAttribute(tid('video-card'), 'data-step')
  if (!list.includes(s)) throw new Error(`the video is at "${s}": ${await page.innerText(tid('video-card'))}`)
}

const admin = await open({ width: 1280, height: 900 })
await login(admin, 'admin')
const was = await api(admin, 'GET', '/admin/storage')
if (was.driver === 's3') await api(admin, 'PUT', '/admin/storage', { driver: 'db' })
const rules = (await api(admin, 'GET', '/admin/community/video-rules')).rules
await api(admin, 'PUT', '/admin/community/video-rules', { ...rules, off: false, store_count: 50, person_count: 50, chat: { ...rules.chat, off: false, kinds: { ...rules.chat.kinds, store: { ...rules.chat.kinds.store, on: true } } } })
const short = clip('short.mp4', 5, '640x360', 30), two = clip('two.mp4', 4, '640x360', 30, 90), long = clip('long.mp4', 64, '480x270', 60)

// ---- the store's posts ----
const owner = await open({ width: 1280, height: 900 })
await login(owner, 'owner1')
const compose = async () => {
  await owner.goto(BASE + '/merchant/posts')
  await owner.click(tid('post-new'))
  await owner.waitForSelector(tid('pc-add-video'))
  await owner.locator(tid('pc-video-short')).or(owner.getByText(/最长 \d+ 分钟/)).first().waitFor()
}
// "视频" pressed: the phone's videos open at once, whatever the server is at
await compose()
await owner.route(/\/branches\/\d+\/videos$/, async r => { if (r.request().method() === 'GET') await new Promise(f => setTimeout(f, 6500)); await r.continue().catch(() => {}) })
const [chooser] = await Promise.all([owner.waitForEvent('filechooser', { timeout: 3000 }), owner.click(tid('pc-add-video'))])
expect(chooser, 'the chooser is open')
await owner.unrouteAll({ behavior: 'ignoreErrors' })
step('"视频" opens the phone\'s videos at once, though the server is slow (F22-12)')

if (!S3) { console.log('skipped the rest: E2E_S3_ENDPOINT is not set'); await browser.close(); rmSync(files, { recursive: true }); return }
await api(admin, 'PUT', '/admin/storage', { driver: 's3', provider: 'minio', endpoint: S3, access_key_id: process.env.E2E_S3_KEY || 'minioadmin', secret: process.env.E2E_S3_SECRET || 'minioadmin',
  public_bucket: PUB, private_bucket: PRIV, cdn_base: `${S3}/${PUB}` })
try {
// the bar at the bottom leads to the writing; closed, it leads there again
const shut = () => owner.locator(`${tid('post-compose')} button`, { hasText: '取消' }).last().click()
await compose()
await owner.route(/\/tmp\/v[^/]+\/local\/2\?|\/videos\/\d+\/parts\/2$/, r => r.request().method() === 'PUT' ? r.abort() : r.continue())
await owner.setInputFiles(tid('pc-video-input'), long)
await card(owner, 'run')
for (let i = 0; i < 2; i++) {
  await shut()
  await owner.waitForSelector(tid('post-compose'), { state: 'detached' })
  await owner.click(tid('video-pill-open'))
  await owner.waitForSelector(tid('post-compose'), { timeout: 5000 })
}
await owner.unrouteAll({ behavior: 'ignoreErrors' })
// (taken off the card at once, told to the server after: leaving before it knows, the next one finds this one still on its way)
await Promise.all([owner.waitForResponse(x => x.request().method() === 'DELETE' && /\/videos\/\d+$/.test(x.url())), owner.click(tid('video-drop'))])
step('the bar at the bottom opens the writing again after it was closed (F22-31)')

// a cover of one's own: its upload fails, it is said, and tried again
await compose()
await owner.setInputFiles(tid('pc-video-input'), short)
await card(owner, ['sent', 'ready'])
await owner.waitForSelector(`${tid('video-thumb')} img`)
let refuse = true
await owner.route(/\/uploads|\/images|\/e2e-(public|private)\//, r => refuse && r.request().method() !== 'GET' ? r.abort() : r.continue())
await owner.click(tid('video-cover'))
await owner.setInputFiles(tid('cover-own'), { name: 'mine.png', mimeType: 'image/png', buffer: await admin.screenshot() })
await owner.locator(tid('video-cover-bad')).waitFor({ state: 'attached', timeout: 20000 })
const mine = await owner.getAttribute(tid('cover-now'), 'src')
await owner.click(tid('cover-done'))
await shot(owner, 've1-cover')
refuse = false
await owner.click(tid('video-cover-again'))
await owner.locator(tid('video-cover-bad')).waitFor({ state: 'detached' })
await owner.locator(tid('video-cover-saving')).waitFor({ state: 'detached' })
step('a cover that did not get there is said, and sent again (F22-16)')

// all sent, a part is chosen after all: on stills of the file; the cover of
// one's own stays
await owner.click(tid('video-recut'))
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=video-trim] .strip img').length >= 5, null, { timeout: 20000 })
await owner.locator(tid('trim-end')).focus()
await owner.keyboard.press('ArrowLeft')
await owner.click(tid('trim-use'))
await card(owner, ['sent', 'ready'])
expect(await owner.getAttribute(`${tid('video-thumb')} img`, 'src') === mine, 'the cover chosen is still there')
await owner.fill(tid('pc-text'), '剪过的 ' + Date.now() % 1e5)
await owner.click(tid('video-drop'))
await owner.waitForSelector(tid('pc-add-video'))
step('a part chosen once it is all sent: the stills are there, and the cover of one\'s own stays (F22-15, F22-25)')

// no worker to be had (an old browser): the file itself goes, asked for once
const old = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN', serviceWorkers: 'block', storageState: await owner.context().storageState() })
await old.addInitScript(() => { window.Worker = class { constructor() { throw new Error('no worker here') } } })
const page = watch(await old.newPage())
const begun = []
page.on('request', r => { if (r.method() === 'POST' && /\/branches\/\d+\/videos$/.test(r.url())) begun.push(r.url()) })
await page.goto(BASE + '/merchant/posts')
await page.click(tid('post-new'))
await page.getByText(/最长 \d+ 分钟/).first().waitFor()
await page.setInputFiles(tid('pc-video-input'), two)
await card(page, 'ask')
await page.evaluate(() => { const b = document.querySelector('[data-testid=video-raw]'); b.click(); b.click() })
await card(page, ['sent', 'ready'])
expect(begun.length === 1, `pressed twice, begun once: ${begun.length}`)
await page.click(tid('video-drop'))
await old.close()
step('a browser without a worker sends the file itself, once though pressed twice (F22-7, F22-9)')

// the day's limit is said, not taken for the net
await compose()
await owner.route(/\/videos\/\d+\/parts$/, r => r.fulfill({ status: 429, contentType: 'application/json', body: JSON.stringify({ error: { code: 'UPLOAD_LIMIT', message: 'too much today' } }) }))
await owner.setInputFiles(tid('pc-video-input'), short)
await owner.waitForFunction(() => document.querySelector('[data-testid=video-card]')?.dataset.step === 'failed', null, { timeout: 30000 })
expect(/今天/.test(await owner.innerText(tid('video-error'))), 'it says it is the day: ' + await owner.innerText(tid('video-error')))
await shot(owner, 've2-limit')
await owner.unrouteAll({ behavior: 'ignoreErrors' })
await owner.click(tid('video-drop'))
step('the day\'s limit is said at once, not as a lost connection (F22-10)')

// ---- a customer's chat with the store ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/chat/makati')
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/chat/makati')
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
const mineIn = cust.locator(`${tid('chat-msg')}[data-mine=true] ${tid('chat-video')}`)
const bubble = cust.locator(tid('cv-bubble'))
const pick = async (f) => { await cust.setInputFiles(tid('chat-video-file'), f); await cust.locator(tid('cv-pick')).waitFor() }
const sendIt = async () => { await cust.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 }); await cust.click(tid('cv-send')) }

// looked at and left without "send": it stands in nobody's way. The page is
// left as one leaves it there, without loading the site again
await cust.goto(BASE + '/me')
await cust.evaluate(() => { history.pushState(null, '', '/chat/makati'); history.pushState(null, '', '/me/x'); history.back() })
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
await pick(short)
await cust.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
await cust.evaluate(() => history.back())
await cust.waitForURL(u => u.pathname === '/me')
await cust.locator(tid('cv-pick')).waitFor({ state: 'detached' })
await cust.evaluate(() => history.forward())
await cust.waitForURL(u => u.pathname === '/chat/makati')
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
await pick(two)
await sendIt()
await mineIn.first().waitFor({ timeout: 60000 })
await bubble.waitFor({ state: 'detached', timeout: 30000 })
step('looked at and left without "发送", it holds up no other (F22-3)')

// the answer to the last piece is lost: it is in the chat, and says so
let lost = 0
const lose = async r => {
  if (r.request().method() !== 'PUT') return r.continue()
  await r.fetch()
  lost++
  await r.abort()
}
await cust.route(/\/videos\/\d+\/parts\/\d+$/, lose)
// "send" is pressed before the piece goes, so that it goes in by itself
await cust.route(/\/videos$/, async r => { if (r.request().method() === 'POST') await new Promise(f => setTimeout(f, 2500)); await r.continue() })
await pick(short)
await sendIt()
await mineIn.nth(1).waitFor({ timeout: 60000 })
await bubble.waitFor({ state: 'detached', timeout: 30000 })
expect(lost === 1, `sent once, and not begun again: ${lost}`)
step('the answer to the last piece is lost: it is in the chat all the same, and nothing says it failed (F22-1)')

// …and cancelled before the page has heard of it: too late, and that is said
await cust.route(/\/videos\/\d+\/parts$/, async r => { if (lost > 1) await new Promise(f => setTimeout(f, 40000)); await r.continue().catch(() => {}) })
await pick(two)
await sendIt()
await mineIn.nth(2).waitFor({ timeout: 60000 })
expect(await bubble.count() === 1, 'the page has not heard of it')
await cust.click(tid('cv-stop'))
await cust.locator(tid('cv-no'), { hasText: '已经发进聊天' }).waitFor({ timeout: 10000 })
await shot(cust, 've3-late')
await bubble.waitFor({ state: 'detached', timeout: 30000 })
await cust.unrouteAll({ behavior: 'ignoreErrors' })
step('cancelled when it was in the chat already: it says so, and stays (B49-11)')

// one left half sent waits for its file; another one asks to take its place
await cust.route(/\/videos\/\d+\/parts\/2$/, r => r.request().method() === 'PUT' ? r.abort() : r.continue())
await pick(long)
await sendIt()
await cust.waitForFunction(() => /网/.test(document.querySelector('[data-testid=cv-line]')?.textContent ?? ''), null, { timeout: 60000 })
await cust.evaluate(async () => { const d = await navigator.storage.getDirectory(); await d.removeEntry('post-videos', { recursive: true }) })
await cust.unrouteAll({ behavior: 'ignoreErrors' })
await cust.reload()
await cust.waitForSelector(`${tid('cv-bubble')}[data-step=left]`)
await pick(two)
await cust.locator(tid('cv-busy')).waitFor({ timeout: 30000 })
await cust.locator(`${tid('cv-pick')} ${tid('cv-takeover')}`).click()
await sendIt()
await mineIn.nth(3).waitFor({ timeout: 60000 })
await bubble.waitFor({ state: 'detached', timeout: 30000 })
step('one left half sent blocks nobody: the next asks to take its place, and it goes (F22-2)')

// ---- playing and saving it, as an iPhone does ----
let no = 500
const still = new URL(await mineIn.nth(3).locator('img').getAttribute('src'), BASE)
const { userAgent } = require('playwright').devices['iPhone 13']
const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, userAgent, locale: 'zh-CN', deviceScaleFactor: 2, serviceWorkers: 'block', storageState: await cust.context().storageState() })
await phone.addInitScript(() => { navigator.canShare = () => true; navigator.share = async () => { throw new DOMException('closed', 'AbortError') } })
const ip = watch(await phone.newPage())
// its picture does not come for once: the video is there all the same
let stills = 0
await ip.route(u => u.pathname === still.pathname, r => { stills++; return r.fulfill({ status: 500, body: 'no' }) })
await ip.goto(BASE + '/chat/makati')
const theirs = ip.locator(`${tid('chat-msg')}[data-mine=true] ${tid('chat-video')}`)
await theirs.nth(3).waitFor({ timeout: 30000 })
for (let i = 0; stills < 2; i++) { if (i > 40) throw new Error('the picture was not asked for'); await ip.waitForTimeout(250) }
await ip.waitForTimeout(300)
expect(!/过期/.test(await theirs.nth(3).innerText()), 'a picture that did not come does not mean it ran out')
await theirs.nth(3).click()
await ip.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 2, null, { timeout: 20000 })
const src = new URL(await ip.getAttribute(`${tid('cv-view')} ${tid('player-video')}`, 'src'), BASE)
await ip.route(u => u.pathname === src.pathname, r => no ? r.fulfill({ status: no, body: 'no' }) : r.continue())
let saved = 0
ip.on('download', () => saved++)
expect(await ip.evaluate(() => !document.activeElement?.classList.contains('cvv')), 'the keys are the player\'s')
await ip.click(tid('cv-save'))
await ip.locator(tid('cv-save-bad')).waitFor()
await shot(ip, 've4-save')
no = 0
await ip.click(tid('cv-save'))
await ip.locator(tid('cv-save-bad')).waitFor({ state: 'detached' })
await ip.waitForSelector(`${tid('cv-save')}:not([disabled])`)
await ip.waitForTimeout(500)
expect(saved === 0, 'put away in the sheet of the phone, it is not downloaded either')
no = 410
await ip.click(tid('cv-save'))
await ip.locator(tid('cv-view')).waitFor({ state: 'detached' })
await ip.locator(tid('chat-msg'), { hasText: '过期' }).waitFor()
step('a picture that did not come is no video gone; saving: a refusal is said, the sheet put away is no download, one that ran out is said (F22-19 to F22-21, F22-24)')
} finally {
  await api(admin, 'PUT', '/admin/storage', { driver: 'db' }).catch(e => console.log(String(e)))
  await api(admin, 'PUT', '/admin/community/video-rules', rules).catch(e => console.log(String(e)))
}

if (errors.length) throw new Error('errors on the pages:\n' + errors.join('\n'))
await browser.close()
rmSync(files, { recursive: true })
console.log('video edges: all good')

})().catch(e => { console.error(e); process.exit(1) })
