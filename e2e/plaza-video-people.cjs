// Customers' videos in the plaza (docs/PLAZA_VIDEO_DESIGN.md §6, §10, §11), in
// a real browser on a phone: pictures or one video side by side; the first
// time, the age and the rules are asked after the video is picked, and it goes
// on by itself; left for another page, the pill leads back to what was
// written. Posted, it waits for the platform, as a customer's first ones do,
// and only its writer sees it.
// The platform's 视频 tab: the frames of it, a press on one plays from there,
// and it is let out; the next one goes out by itself. Another customer
// reports it as not their own work; the platform opens it by its link, takes
// it down as copied: the post and the file are gone, and the writer reads
// why. The second one stops their videos, said on the writing page, where
// words and pictures still work. A country switched off takes no customers'
// videos, and says nothing of them.
// Needs seed data, ffmpeg, OTP_DEV_ECHO=true and an S3-compatible server with
// its two buckets made (MinIO: "admin buckets"):
//   BASE_URL=http://localhost:8080 E2E_S3_ENDPOINT=http://127.0.0.1:9000 E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin \
//     E2E_S3_PUBLIC=e2e-public E2E_S3_PRIVATE=e2e-private node e2e/plaza-video-people.cjs
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync, mkdtempSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const S3 = process.env.E2E_S3_ENDPOINT
if (!S3) { console.log('skipped: E2E_S3_ENDPOINT is not set'); return }
const PUB = process.env.E2E_S3_PUBLIC || 'e2e-public', PRIV = process.env.E2E_S3_PRIVATE || 'e2e-private'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const files = mkdtempSync(join(tmpdir(), 'plaza-video-people-'))
const errors = []
const t0 = Date.now(), stamp = t0 % 100000
const step = (s) => console.log(`✓ ${s} (${Math.round((Date.now() - t0) / 1000)} s)`)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
function clip(name, secs, size, tone) {
  const to = join(files, name)
  execFileSync('ffmpeg', ['-v', 'error', '-y', '-f', 'lavfi', '-i', `testsrc2=s=${size}:r=30:d=${secs}`, '-f', 'lavfi', '-i', `sine=frequency=${tone}:d=${secs}`,
    '-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '23', '-g', '60', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '96k', to])
  return to
}

const browser = await chromium.launch()
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.setDefaultTimeout(20000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|net::ERR/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const shot = (page, name, fullPage = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage })
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', 'Idempotency-Key': randomUUID() } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.status() === 204 ? null : r.json()
}
// the card is at one of the steps; a failure says why at once
async function at(page, steps, ms = 60000) {
  await page.waitForFunction(l => { const s = document.querySelector('[data-testid=video-card]')?.dataset.step; return s && (l.includes(s) || s === 'failed') }, steps, { timeout: ms })
  const s = await page.getAttribute(tid('video-card'), 'data-step')
  if (!steps.includes(s)) throw new Error(`the video is at "${s}": ${await page.innerText(tid('video-card'))}`)
}
// a new customer signs in on the way to the page that writes a post
async function writer(city) {
  const page = await open({ width: 390, height: 844 })
  await page.addInitScript(id => { try { localStorage.setItem('plaza_city', String(id)) } catch { /* not a page of ours */ } }, city)
  await page.goto(`${BASE}/plaza/write?city=${city}`)
  await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname === '/plaza/write')
  await page.waitForSelector(tid('compose-body'))
  return page
}

const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const settings = await api(admin, 'GET', '/admin/community/settings'), vrules = (await api(admin, 'GET', '/admin/community/video-rules')).rules
const places = await api(admin, 'GET', '/admin/community/plazas')
const makati = places.plazas.find(p => p.country === 'PH' && p.name === 'Makati'), ph = places.countries.find(c => c.code === 'PH')
await api(admin, 'PUT', '/admin/community/settings', { ...settings, ai_on: true, ai_model: 'stub', sample_pct: 0, new_held: 0, post_gap_minutes: 0, new: { ...settings.new, posts: 20 } })
await api(admin, 'PUT', '/admin/community/video-rules', { ...vrules, off: false, new_count: 5, new_mins: 60, held_first: 1 })
await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names, open: 'on' })
await api(admin, 'PUT', '/admin/storage', { driver: 's3', provider: 'minio', endpoint: S3, access_key_id: process.env.E2E_S3_KEY || 'minioadmin', secret: process.env.E2E_S3_SECRET || 'minioadmin',
  public_bucket: PUB, private_bucket: PRIV, cdn_base: `${S3}/${PUB}` })
try {
const walk = clip('walk.mp4', 65, '480x270', 440), copy = clip('copy.mp4', 4, '320x180', 660)

// ---- a new customer's first video ----
const ann = await writer(makati.id)
await ann.waitForSelector(tid('compose-add-video'))
expect(await ann.locator(tid('compose-add-photo')).count() === 1, 'pictures and a video side by side')
expect(/30 分钟/.test(await ann.innerText(tid('compose-add-video'))), 'up to half an hour')
await shot(ann, 'pvp1-two')
await ann.fill(tid('compose-body'), `逛夜市 ${stamp}`)
await ann.setInputFiles(tid('compose-video-file'), walk)
await ann.waitForSelector(tid('community-gate'))
await ann.check(tid('gate-age'))
await ann.check(tid('gate-rules'))
await ann.fill(tid('gate-name'), `阿May${stamp}`)
await ann.click(tid('gate-ok'))
await ann.waitForSelector(tid('community-gate'), { state: 'detached' })
await at(ann, ['run', 'sent', 'ready'])
expect(/前 1 条/.test(await ann.innerText(tid('video-look'))), 'it says the first one is looked at first')
expect(/自己拍的/.test(await ann.innerText(tid('compose-video-note'))), 'and that it has to be their own')
await shot(ann, 'pvp2-sending')
// another page meanwhile, and back with what was written
await ann.click(tid('me-back'))
await ann.waitForSelector(tid('video-pill'))
await shot(ann, 'pvp3-pill')
await ann.click(tid('video-pill-open'))
await ann.waitForSelector(tid('video-card'))
expect((await ann.inputValue(tid('compose-body'))) === `逛夜市 ${stamp}`, 'what was written is there again')
await ann.click(tid('compose-publish'))
await ann.waitForURL(u => /^\/p\/\d+$/.test(u.pathname))
const first = Number(new URL(ann.url()).pathname.split('/')[2])
await ann.waitForSelector(`${tid('post-way')}, ${tid('post-checking')}`)
await shot(ann, 'pvp4-own')
// read again by itself as the video goes on
await ann.waitForSelector(tid('post-checking'), { timeout: 60000 })
expect(/平台先看/.test(await ann.innerText(tid('post-checking'))), 'it waits for the platform: ' + await ann.innerText(tid('post-checking')))
const ben = await writer(makati.id)
expect((await ben.request.get(`${BASE}/api/v1/posts/${first}`)).status() === 404, 'nobody else sees it yet')
step('a new customer picks a video, takes the rules, goes elsewhere and back, and posts it: it waits for the platform')

// ---- the platform looks through its frames ----
await admin.goto(BASE + '/admin/community')
await admin.click(tid('cyq-videos'))
await admin.locator(tid('cyq-case'), { hasText: `逛夜市 ${stamp}` }).click()
await admin.waitForSelector(tid('cyq-frame'))
await admin.locator(tid('cyq-content'), { hasText: `逛夜市 ${stamp}` }).waitFor()
expect(await admin.locator(tid('cyq-frame')).count() >= 6, 'a frame every ten seconds')
await admin.locator(`${tid('cyq-frame')}[data-at="30"]`).click()
await admin.waitForFunction(() => { const v = document.querySelector('[data-testid=cyq-player]'); return v && v.currentTime >= 30 && v.currentTime < 60 && v.playbackRate === 2 }, null, { timeout: 15000 })
await admin.evaluate(() => document.querySelector('[data-testid=cyq-player]').pause())
await shot(admin, 'pvp5-queue')
await admin.locator('[data-decision=keep]').check()
await admin.click(tid('cyq-go'))
for (let i = 0; (await ben.request.get(`${BASE}/api/v1/posts/${first}`)).status() !== 200; i++) { if (i > 40) throw new Error('it did not go out'); await ben.waitForTimeout(250) }
await ann.reload()
await ann.waitForSelector(tid('player-video'))
expect(await ann.locator(tid('post-checking')).count() === 0, 'its writer sees it is out')
await ann.click(tid('post-more'))
await ann.click(tid('post-edit'))
await ann.waitForSelector(tid('compose-had-video'))
expect(await ann.locator(tid('compose-video-out')).count() === 0, 'the video of a post that is out stays')
step('the platform presses a frame and it plays from there, at twice the speed; let out, everybody sees it')

// ---- her next one goes out by itself ----
await ann.goto(`${BASE}/plaza/write?city=${makati.id}`)
await ann.waitForSelector(tid('compose-add-video'))
await ann.setInputFiles(tid('compose-video-file'), copy)
await at(ann, ['sent', 'ready'])
await ann.waitForSelector(`${tid('video-thumb')} img`)
expect(await ann.locator(tid('community-gate')).count() === 0 && await ann.locator(tid('video-look')).count() === 0, 'asked once, looked at once')
await ann.fill(tid('compose-body'), `又一条 ${stamp}`)
await ann.click(tid('compose-publish'))
await ann.waitForURL(u => /^\/p\/\d+$/.test(u.pathname))
const second = Number(new URL(ann.url()).pathname.split('/')[2])
for (let i = 0; (await ben.request.get(`${BASE}/api/v1/posts/${second}`)).status() !== 200; i++) { if (i > 80) throw new Error('the second did not go out'); await ben.waitForTimeout(250) }
step('her next one goes out by itself')

// ---- watched with the comments ----
await api(ben, 'POST', '/customer/community/join', { age_ok: true, rules_ok: true, nickname: `老王${stamp}`, age_min: 18 })
await api(ben, 'POST', `/posts/${first}/comments`, { body: '面摊是哪一家？0:20 那个看着好香' })
await ben.goto(`${BASE}/plaza`)
await ben.click('.pz-chips [data-topic=video]')
await ben.locator(`${tid('plaza-card')}[data-id="${first}"]`).waitFor()
await shot(ben, 'pvp11-videos')
await ben.locator(`${tid('plaza-card')}[data-id="${first}"]`).click()
await ben.waitForSelector(tid('player-video'))
await ben.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 0.5)
await ben.locator(tid('time-jump')).first().scrollIntoViewIfNeeded()
await ben.locator(tid('time-jump')).first().click()
await ben.waitForFunction(() => { const v = document.querySelector('[data-testid=player-video]'); return v.currentTime >= 20 && v.currentTime < 30 && !v.paused })
expect(await ben.evaluate(() => { const r = document.querySelector('.pd-video').getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight }), 'the video stays in sight')
await shot(ben, 'pvp12-watch')
const pc = await open({ width: 1440, height: 900 })
for (let i = 0; !(await (await pc.request.get(`${BASE}/api/v1/posts/${first}`)).json()).comments.length; i++) { if (i > 80) throw new Error('the comment is not out'); await ben.waitForTimeout(250) }
await pc.addInitScript(id => { try { localStorage.setItem('plaza_city', String(id)) } catch { /* not a page of ours */ } }, makati.id)
await pc.goto(`${BASE}/plaza`)
await pc.click('.pz-chips [data-topic=video]')
await pc.locator(`${tid('plaza-card')}[data-id="${first}"]`).click()
await pc.waitForSelector(`${tid('post-panes')} ${tid('player-video')}`)
await pc.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime > 0.5)
await pc.locator(tid('time-jump')).first().click()
await pc.waitForFunction(() => document.querySelector('[data-testid=player-video]').currentTime >= 20)
await pc.locator(tid('player-video')).click()
await pc.waitForFunction(() => document.querySelector('[data-testid=player-video]').paused)
const was = await pc.evaluate(() => document.querySelector('[data-testid=player-video]').currentTime)
await pc.keyboard.press('ArrowRight')
await pc.waitForFunction(t => Math.abs(document.querySelector('[data-testid=player-video]').currentTime - t - 10) < 1, was)
expect(new URL(pc.url()).pathname === `/p/${first}`, 'the arrow moved the video, not to the next post')
await shot(pc, 'pvp13-window')
await pc.click(tid('post-back'))
await pc.waitForSelector(`${tid('plaza-card')}[data-id="${first}"]`)
step('"视频" lists videos; 0:20 in a comment goes there, the picture staying in sight; on a computer large on the post\'s page, the arrows ten seconds')

// ---- somebody says it is not hers ----
await ben.goto(`${BASE}/p/${first}`)
await ben.click(tid('post-more'))
await ben.click(tid('post-report'))
await ben.check('[data-reason=copied]')
await shot(ben, 'pvp6-report')
await ben.click(tid('report-send'))
await ben.waitForSelector(tid('report-sheet'), { state: 'detached' })
const post = await api(ben, 'GET', `/posts/${first}`)
await admin.fill(tid('cyq-link'), `${BASE}/p/${first}`)
await admin.click(tid('cyq-link-go'))
await admin.locator(tid('cyq-reports'), { hasText: '不是 TA 自己拍的' }).waitFor()
await admin.locator('[data-decision=remove]').check()
await admin.check(tid('cyq-copied'))
expect(/不是自己拍的/.test(await admin.innerText('.cyq-side .notice')), 'the notice says why')
await shot(admin, 'pvp7-copied')
await admin.click(tid('cyq-go'))
for (let i = 0; (await ben.request.get(`${BASE}/api/v1/posts/${first}`)).status() !== 404; i++) { if (i > 40) throw new Error('it is still there'); await ben.waitForTimeout(250) }
expect((await ben.request.get(BASE + post.media[0].url, { maxRedirects: 0 })).status() >= 400, 'its file is closed too')
await ann.goto(BASE + '/me/community')
await ann.getByText('不是自己拍的视频').first().waitFor()
await shot(ann, 'pvp8-record')
await ann.click(tid('appeal-open'))
await ann.fill(tid('appeal-text'), '这是我自己在夜市拍的')
await ann.click(tid('appeal-send'))
await ann.waitForSelector(tid('appeal-send'), { state: 'detached' })
await admin.goto(BASE + '/admin/community/appeals')
const appeal = admin.locator(tid('cya-appeal'), { hasText: `逛夜市 ${stamp}` })
expect(/不是自己拍的/.test(await appeal.innerText()), 'the appeal says what it was found to be')
await appeal.locator(tid('cya-case')).click()
await admin.waitForFunction(() => document.querySelector('[data-testid=cyq-player]')?.readyState >= 1, null, { timeout: 15000 })
step('reported as not her own; the platform opens it by its link and takes it down, the file with it; she reads why')

// ---- the second one stops her videos ----
const { id } = await api(admin, 'POST', '/admin/community/cases', { link: `/p/${second}` })
await admin.goto(`${BASE}/admin/community?case=${id}`)
await admin.waitForSelector(tid('cyq-copied'))
expect(/已经有 1 条/.test(await admin.innerText(tid('cyq-copied-n'))), 'the platform is told it is the second: ' + await admin.innerText(tid('cyq-copied-n')))
await api(admin, 'POST', `/admin/community/cases/${id}/decide`, { decision: 'remove', rule: 4, note: '', mute_days: 0, copied: true })
await ann.goto(`${BASE}/plaza/write?city=${makati.id}`)
await ann.click(tid('compose-add-video'))
await ann.waitForSelector(tid('compose-error'))
expect(/不是自己拍的/.test(await ann.innerText(tid('compose-error'))), 'she reads why she sends none: ' + await ann.innerText(tid('compose-error')))
expect(await ann.locator(tid('compose-add-photo')).count() === 1, 'pictures still work')
await shot(ann, 'pvp9-stopped')
step('the second one that is not hers: no videos for a while, words and pictures as before')

// ---- a country that takes none ----
await admin.goto(BASE + '/admin/community/plazas')
const row = admin.locator(`${tid('cyp-country')}[data-cc=PH]`)
await row.locator(tid('cyp-video-customer')).uncheck()
await row.locator(tid('cyp-country-save')).click()
await admin.waitForSelector(tid('cyp-note'))
const asked = ben.waitForResponse(r => /\/customer\/videos\?plaza_id=/.test(r.url()))
await ben.goto(`${BASE}/plaza/write?city=${makati.id}`)
await asked
await ben.waitForSelector(tid('compose-add-photo'))
await ben.waitForTimeout(300)
expect(await ben.locator(tid('compose-add-video')).count() === 0, 'no video there')
await row.locator(tid('cyp-video-customer')).check()
await row.locator(tid('cyp-country-save')).click()
await admin.goto(BASE + '/admin/community/videos')
await admin.locator(tid('vd-row'), { hasText: `阿May${stamp}` }).first().waitFor()
await shot(admin, 'pvp10-rules', true)
step('a country switched off takes no customers\' videos; the platform\'s list has hers with her name')
} finally {
  const back = (method, path, data) => api(admin, method, path, data).catch(e => console.log(String(e)))
  await back('PUT', '/admin/storage', { driver: 'db' })
  await back('PUT', '/admin/community/settings', settings)
  await back('PUT', '/admin/community/video-rules', vrules)
  await back('PUT', '/admin/community/countries/PH', { mode: ph.mode, age_min: ph.age_min, phone_prefix: ph.phone_prefix, radius_km: ph.radius_km, merge_km: ph.merge_km, customer_video: true, store_video: true })
  await back('PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names, open: makati.open })
}

if (errors.length) throw new Error('errors on the pages:\n' + errors.join('\n'))
await browser.close()
rmSync(files, { recursive: true })
console.log('plaza video, customers: all good')

})().catch(e => { console.error(e); process.exit(1) })
