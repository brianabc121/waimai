// A store's long video in a real browser (docs/PLAZA_VIDEO_DESIGN.md): made to
// one standard on this computer a minute at a time, sent piece by piece while
// the post is written, joined by the server and out by itself.
// Files in the database to begin with: a video of a minute at most, made here
// and sent through the server; a longer one asks for a part to be chosen. Its
// comments fly over the top fifth of it, and one written while it plays at
// that second (docs/VIDEO_DANMAKU_DESIGN.md).
// Then an object store (MinIO): 75 seconds at 60 frames a second go in two
// pieces; paused and gone on; the cover changed; posted before it is all
// there ("视频准备中" in the list, on this computer's pill on another page),
// and out by itself with its length on the picture; a customer plays it at
// 1.5 times and is asked nothing. A part of 20 seconds chosen before posting.
// The browser closed half way: the post and its pieces are there again, a
// different file is refused, the same one goes on with what is missing. The
// platform's "社区 → 视频" lists them, and "暂停收新视频" is said to the store.
// The page that tries how fast a phone is gives a result to copy.
// Needs seed data, ffmpeg, OTP_DEV_ECHO=true and for all but the first part an
// S3-compatible server with its two buckets made (MinIO: "admin buckets"):
//   BASE_URL=http://localhost:8080 E2E_S3_ENDPOINT=http://127.0.0.1:9000 E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin \
//     E2E_S3_PUBLIC=e2e-public E2E_S3_PRIVATE=e2e-private node e2e/plaza-video.cjs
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
const files = mkdtempSync(join(tmpdir(), 'plaza-video-'))
const errors = []
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const t0 = Date.now()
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
async function open(viewport = { width: 1280, height: 900 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, permissions: ['clipboard-read', 'clipboard-write'] })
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
// the card is at one of the steps; a failure says why at once
async function at(page, steps, ms = 90000) {
  const list = [].concat(steps)
  await page.waitForFunction(l => { const s = document.querySelector('[data-testid=video-card]')?.dataset.step; return s && (l.includes(s) || s === 'failed') }, list, { timeout: ms })
  const s = await page.getAttribute(tid('video-card'), 'data-step')
  if (!list.includes(s)) throw new Error(`the video is at "${s}": ${await page.innerText(tid('video-card'))}`)
  return s
}
const stamp = Date.now() % 100000

const admin = await open()
await login(admin, 'admin')
const owner = await open()
await login(owner, 'owner1')
const compose = async () => {
  await owner.goto(BASE + '/merchant/posts')
  await owner.click(tid('post-new'))
  await owner.waitForSelector(tid('pc-add-video'))
  // the page asks how long a video may be once it is shown: until it knows, it says no minutes and takes no file
  await owner.locator(tid('pc-video-short')).or(owner.getByText(/最长 \d+ 分钟/)).first().waitFor()
}
const row = (text) => owner.locator(tid('store-post'), { hasText: text })
const rowState = (text, state, ms = 60000) => owner.waitForFunction(([x, s]) => [...document.querySelectorAll('[data-testid=store-post]')].some(r => r.innerText.includes(x) && r.dataset.status === s), [text, state], { timeout: ms })

// ---- files in the database: a minute at most ----
const short = clip('short.mp4', 8, '640x360', 60), long = clip('long.mp4', 75, '960x540', 60)
const was = await api(admin, 'GET', '/admin/storage')
if (was.driver === 's3') await api(admin, 'PUT', '/admin/storage', { driver: 'db' })
await compose()
expect(/60 秒|1 分钟/.test(await owner.innerText(tid('pc-video-short'))), 'the page says a minute is the most')
await owner.setInputFiles(tid('pc-video-input'), long)
await at(owner, 'cut')
await owner.click(tid('video-drop'))
await owner.waitForSelector(tid('pc-add-video'))
await owner.setInputFiles(tid('pc-video-input'), short)
await at(owner, 'ready')
await owner.fill(tid('pc-text'), `短视频 ${stamp}`)
await owner.click(tid('pc-publish'))
await row(`短视频 ${stamp}`).waitFor()
expect(await row(`短视频 ${stamp}`).getAttribute('data-status') === 'published', 'the short one is out at once')
expect(await row(`短视频 ${stamp}`).locator('img').count() === 1, 'with a cover')
step('with files in the database: a longer video asks for a part, one of 8 seconds goes out at once')
// ---- its comments fly over the top fifth of it (弹幕, docs/VIDEO_DANMAKU_DESIGN.md) ----
const flying = (page) => page.evaluate(() => {
  const box = document.querySelector('[data-testid=player-talk]')
  if (!box) return null
  const v = document.querySelector('[data-testid=player-video]'), f = v.getBoundingClientRect(), b = box.getBoundingClientRect(), k = Math.min(f.width / v.videoWidth, f.height / v.videoHeight), h = v.videoHeight * k
  return { t: v.currentTime, over: b.top - (f.top + (f.height - h) / 2), high: b.height / h, wide: b.width / (v.videoWidth * k), w: b.width,
    list: [...box.children].map(e => { const r = e.getBoundingClientRect(); return { s: e.textContent, x: r.left - b.left, w: r.width, top: r.top - b.top, end: r.bottom - b.top, room: b.height, at: Number(e.dataset.at) } }) }
})
const rules = await api(admin, 'GET', '/admin/community/settings'), vrules = (await api(admin, 'GET', '/admin/community/video-rules')).rules
await api(admin, 'PUT', '/admin/community/settings', { ...rules, ai_on: false, new_held: 0, comment_gap_secs: 0 })
try {
  const shop = await owner.evaluate(() => localStorage.getItem('branch_id'))
  const told = (await api(owner, 'GET', `/merchant/branches/${shop}/posts?status=all`)).posts.find(p => p.body.includes(`短视频 ${stamp}`)).id
  const fan = await open({ width: 390, height: 844 })
  const phone = '+639' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
  const { dev_code } = await api(fan, 'POST', '/otp/request', { phone })
  await api(fan, 'POST', '/otp/verify', { phone, code: dev_code })
  await api(fan, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `看客${stamp}`, age_min: 18 })
  for (const body of ['这个看着好香', '想去', '想去！', '0:05 那一下是什么']) await api(fan, 'POST', `/posts/${told}/comments`, { body })
  const anyone = await open({ width: 390, height: 844 })
  await anyone.goto(`${BASE}/p/${told}`)
  await anyone.waitForSelector(tid('player-video'))
  expect(await anyone.locator(tid('player-talk')).count() === 0, 'nothing over it before it plays')
  await anyone.locator(tid('player-big')).click()
  await anyone.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 4.6)
  await anyone.evaluate(() => document.querySelector('[data-testid=player-video]').pause())
  await anyone.waitForTimeout(300)
  const one = await flying(anyone)
  expect(Math.abs(one.over) < 1.5 && Math.abs(one.high - 0.2) < 0.01 && Math.abs(one.wide - 1) < 0.01, 'the top fifth of the picture: ' + JSON.stringify(one))
  expect(one.list.some(c => c.s === '这个看着好香') && one.list.some(c => c.s === '想去 ×2'), 'the same words are one: ' + JSON.stringify(one.list))
  for (const c of one.list) {
    expect(c.top >= -0.5 && c.end <= c.room + 0.5, 'none lower than that: ' + JSON.stringify(c))
    // eight seconds from the right edge to the left one, by the video's own time
    expect(Math.abs(c.x - (one.w - Math.max(0, one.t - c.at) * one.w / 8)) < 16, 'where it is at this second: ' + JSON.stringify([one.t, c]))
  }
  await shot(anyone, 'pv0-danmaku')
  await anyone.waitForTimeout(400)
  expect(JSON.stringify((await flying(anyone)).list.map(c => c.x)) === JSON.stringify(one.list.map(c => c.x)), 'paused, they stand still')
  // dragged on: what was written about 0:05 is there, at its second
  await anyone.locator(tid('player-seek')).fill('6')
  // (they are put there anew as the seeking begins and once more as it ends: where it is is read as it is found)
  const c = await (await anyone.waitForFunction(() => {
    const e = [...document.querySelectorAll('[data-testid=player-talk] span')].find(e => e.textContent.startsWith('0:05')), r = e?.getBoundingClientRect()
    return r && r.width > 0 && r.left < 380 && { x: r.left, y: r.top }
  })).jsonValue()
  // a press on one is a press on the video
  await anyone.mouse.click(Math.min(380, c.x + 10), c.y + 8)
  await anyone.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return !v.paused || v.ended })
  // off, and off it stays on this device; on again with the key
  await anyone.locator(tid('player-talk-on')).click()
  await anyone.waitForSelector(tid('player-talk'), { state: 'detached' })
  await anyone.reload()
  await anyone.waitForSelector(`${tid('player-talk-on')}[aria-pressed=false]`)
  await anyone.locator(tid('player-big')).click()
  await anyone.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 1)
  expect(await flying(anyone) === null, 'off, it stays off')
  await anyone.keyboard.press('d')
  await anyone.waitForFunction(() => document.querySelectorAll('[data-testid=player-talk] span').length > 0)
  // written while it plays: the second is kept, one's own flies at once with a frame of its own, and the comments say nothing of it
  const second = (page) => page.evaluate(() => document.querySelector('[data-testid=player-video]').currentTime)
  const kept = async (text) => (await api(fan, 'GET', `/posts/${told}`)).comments.find(c => c.body === text)?.video_at
  await fan.goto(`${BASE}/p/${told}`)
  await fan.locator(tid('player-big')).click()
  await fan.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 1.2)
  await fan.locator(tid('detail-write')).click()
  const chip = await fan.locator(tid('comment-fly')).innerText()
  expect(/^会在 0:0[1-4] 飘过\s*✕$/.test(chip), 'it says when it flies: ' + chip)
  await fan.fill(tid('comment-box'), '老板娘好热情')
  await fan.locator(tid('comment-send')).click()
  await fan.waitForFunction(() => [...document.querySelectorAll('[data-testid=player-talk] .mine')].some(e => e.textContent === '老板娘好热情' && e.getBoundingClientRect().left < 360))
  await shot(fan, 'pv0-danmaku-mine')
  expect(await kept('老板娘好热情') === Number(chip.match(/0:0(\d)/)[1]), 'the second it was opened at: ' + await kept('老板娘好热情'))
  expect(await fan.getByText(/▶ ?0:/).count() === 0, 'no second among the comments')
  // a press on it: among the comments only. A time in the words goes before the one it was opened at
  await fan.locator(tid('player-seek')).fill('2')
  await fan.locator(tid('detail-write')).click()
  await fan.fill(tid('comment-box'), '0:07 收尾了')
  expect(/0:07/.test(await fan.locator(tid('comment-fly')).innerText()), 'the time in the words')
  await fan.locator(tid('comment-fly')).click()
  expect(/只留在评论区/.test(await fan.locator(tid('comment-fly')).innerText()), 'it stays there only')
  await fan.locator(tid('comment-send')).click()
  await fan.waitForSelector(tid('comment-sheet'), { state: 'detached' })
  expect(await kept('0:07 收尾了') === -1, 'kept among the comments: ' + await kept('0:07 收尾了'))
  // others: at that second, with no frame
  await anyone.reload()
  await anyone.locator(tid('player-big')).click()
  await anyone.waitForFunction(() => document.querySelector('[data-testid=player-video]').readyState > 1)
  await anyone.locator(tid('player-seek')).fill('6')
  await anyone.waitForFunction(() => [...document.querySelectorAll('[data-testid=player-talk] span')].some(e => e.textContent === '老板娘好热情'))
  expect(await anyone.locator(`${tid('player-talk')} .mine`).count() === 0, 'the frame is for its writer')
  expect(!(await flying(anyone)).list.some(c => c.s.includes('收尾')), 'the one kept back does not fly')
  // a computer in full screen writes in the bar
  const desk = watch(await (await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', deviceScaleFactor: 1, storageState: await fan.context().storageState() })).newPage())
  await desk.goto(`${BASE}/p/${told}`)
  await desk.locator(tid('player-big')).click()
  expect(await desk.locator(tid('player-say')).count() === 0, 'there is a box beside it')
  await desk.locator(tid('player-full')).click()
  await desk.locator(tid('player-say')).fill('全屏里写的')
  await desk.keyboard.press('Enter')
  await desk.waitForFunction(() => [...document.querySelectorAll('[data-testid=player-talk] .mine')].some(e => e.textContent === '全屏里写的' && e.getBoundingClientRect().left < innerWidth - 40))
  expect(await desk.evaluate(() => !!document.fullscreenElement) && await kept('全屏里写的') >= 0, 'written without leaving it')
  await shot(desk, 'pv0-danmaku-full')
  // what is typed while the one before is still going stays, and that one flies though its post is read again slowly (review 1184f67 F20…-2, -5)
  const once = async (text) => (await api(fan, 'GET', `/posts/${told}`)).comments.filter(c => c.body === text).length
  const reread = u => u.pathname.endsWith(`/api/v1/posts/${told}`)
  await desk.route(reread, async r => { await new Promise(f => setTimeout(f, 1300)); await r.continue() })
  const again = async () => {
    await desk.locator(tid('player-seek')).fill('1')
    await desk.evaluate(() => { const v = document.querySelector('[data-testid=player-video]'); if (v.paused) return v.play() })
    await desk.locator(tid('player-say')).focus()
  }
  await again()
  await desk.locator(tid('player-say')).fill('汤头真浓')
  await desk.keyboard.press('Enter')
  await desk.locator(tid('player-say')).pressSequentially('这家在哪')
  await desk.waitForFunction(() => [...document.querySelectorAll('[data-testid=player-talk] .mine')].some(e => e.textContent === '汤头真浓' && e.getBoundingClientRect().left < innerWidth - 40))
  expect(await desk.inputValue(tid('player-say')) === '这家在哪', 'typed while the first was sent: ' + await desk.inputValue(tid('player-say')))
  await desk.unroute(reread)
  // its answer lost: it is out, and not sent again (F20…-6)
  const send = u => u.pathname.endsWith(`/api/v1/posts/${told}/comments`)
  let sends = 0
  await desk.route(send, async r => { sends++; await r.fetch(); await r.abort() })
  await again()
  await desk.keyboard.press('Enter')
  await desk.waitForFunction(() => [...document.querySelectorAll('[data-testid=player-talk] .mine')].some(e => e.textContent === '这家在哪'))
  expect(sends === 1 && await once('这家在哪') === 1 && await desk.locator(tid('comment-sheet')).count() === 0, `sent ${sends} times, there ${await once('这家在哪')} times`)
  await desk.context().close()
  // an iPhone gives a page no whole screen: the player fills it, and goes on
  const apple = await open({ width: 390, height: 844 })
  await apple.addInitScript(() => { delete Element.prototype.requestFullscreen; delete Element.prototype.webkitRequestFullscreen })
  await apple.goto(`${BASE}/p/${told}`)
  await apple.locator(tid('player-big')).click()
  await apple.waitForFunction(() => document.querySelectorAll('[data-testid=player-talk] span').length > 0)
  const before = await second(apple)
  await apple.locator(tid('player-full')).click()
  await apple.waitForFunction(() => { const r = document.querySelector('[data-testid=video-player]').getBoundingClientRect(); return r.left === 0 && r.top === 0 && r.width === innerWidth && r.height === innerHeight })
  await apple.waitForFunction(() => { const b = document.querySelector('[data-testid=player-talk]').getBoundingClientRect(); return b.width === innerWidth && b.top > 100 && document.querySelectorAll('[data-testid=player-talk] span').length > 0 })
  const big = await flying(apple)
  expect(Math.abs(big.over) < 1.5 && Math.abs(big.high - 0.2) < 0.01 && big.t >= before, 'over the picture there too, and it went on: ' + JSON.stringify(big))
  expect(await apple.evaluate(() => { const b = document.querySelector('[data-testid=player-full]').getBoundingClientRect(); return document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)?.closest('[data-testid=player-full]') !== null }), 'nothing of the page is over its bar')
  await shot(apple, 'pv0-danmaku-iphone')
  await apple.locator(tid('player-full')).click()
  await apple.waitForFunction(() => document.querySelector('[data-testid=video-player]').getBoundingClientRect().height < innerHeight / 2 && !document.documentElement.style.overflow)
  await apple.context().close()
  step('written while it plays it flies at that second, at once for its writer; kept back with a press; in full screen on a computer from the bar; an iPhone\'s whole screen has them too')
  // the platform's switch takes them, and the button, away from everyone
  await admin.goto(BASE + '/admin/community/videos')
  await admin.uncheck(tid('vd-danmaku'))
  await admin.click(tid('vd-save'))
  await admin.waitForSelector(tid('vd-saved'))
  await anyone.reload()
  await anyone.waitForSelector(tid('player-video'))
  expect(await anyone.locator(tid('player-talk-on')).count() === 0, 'switched off by the platform, no button')
  step('its comments fly over the top fifth: at their second, still while it is paused, off and on, and the platform\'s switch')
  await fan.context().close(); await anyone.context().close()
} finally {
  await api(admin, 'PUT', '/admin/community/settings', rules)
  await api(admin, 'PUT', '/admin/community/video-rules', vrules)
}
if (!S3) { console.log('skipped the rest: E2E_S3_ENDPOINT is not set'); await browser.close(); rmSync(files, { recursive: true }); return }

// ---- an object store: half an hour, in pieces ----
await api(admin, 'PUT', '/admin/storage', { driver: 's3', provider: 'minio', endpoint: S3, access_key_id: process.env.E2E_S3_KEY || 'minioadmin', secret: process.env.E2E_S3_SECRET || 'minioadmin',
  public_bucket: PUB, private_bucket: PRIV, cdn_base: `${S3}/${PUB}` })
try {
await compose()
expect(/30 分钟/.test(await owner.innerText('body')), 'the page says half an hour')
const puts = []
owner.on('request', r => { if (r.method() === 'PUT' && r.url().startsWith(S3) && r.url().includes('/tmp/v')) puts.push(r.url()) })
await owner.setInputFiles(tid('pc-video-input'), long)
await at(owner, 'run')
await owner.click(tid('video-pause'))
expect(/暂停/.test(await owner.innerText(tid('video-title'))), 'it says it is paused')
await shot(owner, 'pv1-paused')
await owner.click(tid('video-go'))
// a cover of one's own choice
await owner.waitForSelector(`${tid('video-thumb')} img`)
await owner.click(tid('video-cover'))
await owner.locator(tid('cover-pick')).nth(3).click()
await shot(owner, 'pv2-cover')
await owner.click(tid('cover-done'))
await owner.fill(tid('pc-text'), `一分多钟的视频 ${stamp}`)
await shot(owner, 'pv3-compose')
await owner.click(tid('pc-publish'))
await rowState(`一分多钟的视频 ${stamp}`, 'preparing')
expect((await row(`一分多钟的视频 ${stamp}`).innerText()).includes('视频准备中'), 'the list says the video is being prepared')
await shot(owner, 'pv4-list')
// on another page it goes on, in the pill
await owner.click('a[href="/merchant/menu"]')
await owner.waitForSelector(tid('video-pill'))
await shot(owner, 'pv5-pill')
await owner.click(tid('video-pill-open'))
await rowState(`一分多钟的视频 ${stamp}`, 'published', 90000)
expect(puts.length >= 2 && new Set(puts.map(u => u.split('?')[0])).size === 2, `two pieces went straight to the store: ${puts.length}`)
step('75 seconds at 60 frames go in two pieces: paused, gone on, posted before it is there, and out by itself')

// ---- a customer plays it ----
const bid = await owner.evaluate(() => localStorage.getItem('branch_id'))
const posts = async () => (await api(owner, 'GET', `/merchant/branches/${bid}/posts?status=all`)).posts
const post = (await posts()).find(p => p.body.includes(`一分多钟的视频 ${stamp}`))
expect(post.media[0].secs === 75 && post.media[0].w === 960 && post.media[0].h === 540, `the post has the video's own numbers: ${JSON.stringify(post.media[0])}`)
const reader = await open({ width: 390, height: 844 })
await reader.goto(`${BASE}/p/${post.id}`)
await reader.waitForSelector(tid('player-video'))
expect(/\/ 1:15$/.test((await reader.innerText(tid('player-time'))).trim()), 'its length is under the picture')
await reader.click(tid('player-big'))
await reader.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return v && v.videoWidth === 960 && v.duration > 74.5 && v.duration < 75.5 })
await reader.click(tid('player-speed'))
await reader.locator('[data-speed="1.5"]').click()
await reader.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return !v.paused && v.currentTime > 0.5 && v.playbackRate === 1.5 })
await reader.locator(tid('player-seek')).fill('60')
await reader.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime >= 60)
await shot(reader, 'pv6-player')
step('a customer opens it: 1:15 long, played at 1.5 times, and on from 1:00')

// ---- its copy at 480p, made after it is out ----
const light = async () => (await (await reader.request.get(`${BASE}/api/v1/posts/${post.id}`)).json()).media[0]
for (let i = 0; !(await light()).small; i++) { if (i > 120) throw new Error('no copy at 480p'); await reader.waitForTimeout(500) }
const sizes = await light()
expect(sizes.small < sizes.size * 0.8, `the copy is lighter: ${JSON.stringify(sizes)}`)
await reader.goto(`${BASE}/p/${post.id}`)
await reader.waitForSelector(`${tid('player-quality')}[data-now=full]`)
await reader.click(tid('player-big'))
await reader.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 0.5)
await reader.locator(tid('player-seek')).fill('20')
await reader.click(tid('player-quality'))
expect(/540p[\s\S]*MB[\s\S]*480p[\s\S]*MB/.test(await reader.innerText('.menu.q')), 'both with what they take: ' + await reader.innerText('.menu.q'))
await shot(reader, 'pv7-quality')
await reader.click('[data-quality=small]')
await reader.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return v.videoHeight === 480 && v.currentTime >= 20 && v.currentTime < 40 && !v.paused })
await reader.reload()
await reader.waitForSelector(`${tid('player-quality')}[data-now=small]`)
await reader.click(tid('player-quality'))
await reader.click('[data-quality=auto]')
await reader.waitForSelector(`${tid('player-quality')}[data-now=full]`)
// somebody who asked their phone to save data gets the lighter one by itself
await reader.addInitScript(() => Object.defineProperty(navigator, 'connection', { value: { saveData: true, effectiveType: '4g', downlink: 10 }, configurable: true }))
await reader.reload()
await reader.waitForSelector(`${tid('player-quality')}[data-now=small]`)
expect((await reader.innerText(tid('player-quality'))).trim() === '自动', 'by itself')
step('a copy at 480p for a slow network: picked by hand it goes on from the same second, and "自动" takes it to save data')
// an iPhone does not say how fast its network is: the lighter one first, and
// once it has played well for twenty seconds the full one from where it is
await reader.addInitScript(() => Object.defineProperty(navigator, 'connection', { value: undefined, configurable: true }))
await reader.reload()
await reader.waitForSelector(`${tid('player-quality')}[data-now=small]`)
await reader.click(tid('player-big'))
await reader.click(tid('player-speed'))
await reader.locator('[data-speed="2"]').click()
await reader.waitForFunction(() => document.querySelector('[data-testid=player-video]').videoHeight === 480)
await reader.waitForSelector(`${tid('player-quality')}[data-now=full]`, { timeout: 45000 })
await reader.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return v.videoHeight === 540 && v.currentTime >= 20 && v.currentTime < 60 && !v.paused })
step('where nothing is said of the network it starts at 480p, and goes up after twenty seconds without a stop')

// ---- a part of it, and pieces kept while the browser is closed ----
const mid = clip('mid.mp4', 64, '480x270', 60), other = clip('other.mp4', 5, '480x270', 60)
await compose()
await owner.setInputFiles(tid('pc-video-input'), long)
await at(owner, 'run')
await owner.click(tid('video-recut'))
await owner.waitForSelector(tid('trim-secs'))
await owner.locator(tid('trim-start')).focus()
await owner.keyboard.press('Shift+ArrowRight')
await owner.locator(tid('trim-end')).focus()
for (let i = 0; i < 5; i++) await owner.keyboard.press('Shift+ArrowLeft')
expect((await owner.innerText(tid('trim-secs'))).trim() === '0:15', 'from 0:10 to 0:25: ' + await owner.innerText(tid('trim-secs')))
await shot(owner, 'pv7-trim')
await owner.click(tid('trim-use'))
await at(owner, 'run')
await owner.fill(tid('pc-text'), `只发 15 秒 ${stamp}`)
await at(owner, ['sent', 'ready'])
await owner.click(tid('pc-publish'))
await rowState(`只发 15 秒 ${stamp}`, 'published')
const cutPost = (await posts()).find(p => p.body.includes(`只发 15 秒 ${stamp}`))
expect(cutPost.media[0].secs === 15, `15 seconds of it: ${cutPost.media[0].secs}`)
step('a part of 15 seconds chosen before posting: only that goes out')

// the second piece cannot get through, neither to the store nor through the
// server; then the browser is closed, and what it kept of the piece is gone
const second = (u) => /\/tmp\/v[^/]+\/local\/2$/.test(u.pathname) || /\/videos\/\d+\/parts\/2$/.test(u.pathname)
await compose()
await owner.context().route(second, r => r.request().method() === 'PUT' ? r.abort() : r.continue())
await owner.setInputFiles(tid('pc-video-input'), mid)
await at(owner, 'run')
await owner.fill(tid('pc-text'), `关掉再接着传 ${stamp}`)
const videos = () => api(owner, 'GET', `/merchant/branches/${bid}/videos`)
for (let i = 0; ; i++) {
  const o = (await videos()).open
  if (o && o.got.length === 1 && /网/.test(await owner.innerText(tid('video-title')))) break
  if (i > 90) throw new Error('the first piece did not arrive: ' + JSON.stringify(o))
  await owner.waitForTimeout(500)
}
await shot(owner, 'pv8-offline')
await owner.evaluate(async () => { const d = await navigator.storage.getDirectory(); await d.removeEntry('post-videos', { recursive: true }) })
await owner.context().unroute(second)
await owner.goto(BASE + '/merchant/posts')
await owner.waitForSelector(tid('posts-unwritten'))
await owner.click(`${tid('posts-unwritten')} button`)
await at(owner, 'left')
expect((await owner.inputValue(tid('pc-text'))) === `关掉再接着传 ${stamp}`, 'what was written is there again')
await shot(owner, 'pv9-left')
await owner.setInputFiles(tid('video-again-input'), other)
await owner.waitForSelector(tid('video-wrong'))
puts.length = 0
await owner.setInputFiles(tid('video-again-input'), mid)
await at(owner, ['sent', 'ready'])
expect(puts.length === 1 && /\/2\?/.test(puts[0]), 'only the piece that was missing is sent: ' + puts.map(u => u.split('?')[0].slice(-4)))
await owner.click(tid('pc-publish'))
await rowState(`关掉再接着传 ${stamp}`, 'published')
step('closed half way: the words and the first piece are kept, a different file is refused, the same one sends only what is missing')

// ---- the platform's page ----
await admin.goto(BASE + '/admin/community/videos')
await admin.waitForSelector(tid('vd-row'))
expect(await admin.locator(`${tid('vd-row')}[data-state=ready]`).count() >= 3, 'the three are listed as ready')
await shot(admin, 'pv10-admin')
await admin.check(tid('vd-off'))
await admin.click(tid('vd-save'))
await admin.waitForSelector(tid('vd-saved'))
await compose()
await owner.click(tid('pc-add-video'))
await owner.waitForSelector(tid('pc-error'))
expect(/视频/.test(await owner.innerText(tid('pc-error'))), 'the store reads that no videos are taken')
await admin.uncheck(tid('vd-off'))
await admin.click(tid('vd-save'))
await admin.waitForSelector(tid('vd-saved'))
step('the platform sees how each was made; 暂停收新视频 is said to the store')

// ---- how much is used ----
await admin.reload()
await admin.waitForSelector(`${tid('vu-way')}[data-route=local]`)
expect(Number(await admin.innerText(tid('vu-n'))) >= 3, 'the videos are counted: ' + await admin.innerText(tid('vu-n')))
expect(/^\d+(\.\d)?%$/.test(await admin.innerText(tid('vu-ok'))) && /^\d+ [MG]B$/.test(await admin.innerText(tid('vu-kept'))), 'how many came out, and the room they take')
expect(await admin.locator(tid('vu-heavy')).count() >= 1 && await admin.locator(tid('vd-near')).count() === 0, 'who sent most; far from the limit')
await admin.click('[data-days="7"]')
await admin.waitForSelector('[data-days="7"].on')
await shot(admin, 'pv12-use', true)
step('用了多少: how many, how many came out, the room and about what it costs, which ways, who sent most')

// ---- how fast is this phone ----
await owner.goto(BASE + '/merchant/video-test')
await owner.setInputFiles(tid('vt-input'), mid)
await owner.waitForSelector(tid('vt-verdict'), { timeout: 60000 })
expect(await owner.getAttribute(tid('vt-verdict'), 'data-ok') === '1', 'this browser can: ' + await owner.innerText(tid('vt-lines')))
await owner.click(tid('vt-copy'))
expect(/piece 1: 1:00 in/.test(await owner.evaluate(() => navigator.clipboard.readText())), 'the result is on the clipboard')
await shot(owner, 'pv11-test')
step('the page that tries how fast a phone is gives a result to copy')
} finally {
  await api(admin, 'PUT', '/admin/storage', { driver: 'db' }).catch(e => console.log(String(e)))
}

if (errors.length) throw new Error('errors on the pages:\n' + errors.join('\n'))
await browser.close()
rmSync(files, { recursive: true })
console.log('plaza video: all good')

})().catch(e => { console.error(e); process.exit(1) })
