// Object storage and CDN in a real browser (docs/OBJECT_STORAGE_DESIGN.md):
// the back office page refuses a store that cannot be reached, tests and
// saves one that can and sets its buckets up; then a merchant's picture goes
// from the browser straight to the store and is served from its public
// address; with the store's domain out of reach the same upload goes through
// the server; and back on the database everything still shows.
//
// Needs seed data and an S3-compatible server with the two buckets made, the
// public one readable (MinIO: "admin buckets"):
//   BASE_URL=http://localhost:8080 E2E_S3_ENDPOINT=http://127.0.0.1:9000 E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin \
//     E2E_S3_PUBLIC=e2e-public E2E_S3_PRIVATE=e2e-private node e2e/storage.cjs
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const S3 = process.env.E2E_S3_ENDPOINT
if (!S3) { console.log('skipped: E2E_S3_ENDPOINT is not set'); return }
const PUB = process.env.E2E_S3_PUBLIC || 'e2e-public', PRIV = process.env.E2E_S3_PRIVATE || 'e2e-private'
const CDN = `${S3}/${PUB}`
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const open = async () => {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|net::ERR_FAILED|CORS/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: expected ${want}, got ${got}`) }
let png = ''

// ---- the platform back office ----
const admin = await open()
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL('**/admin/dashboard')
await admin.click(tid('nav-storage'))
await admin.waitForSelector(tid('st-driver'))
const state = async (id) => admin.locator(`[data-check=${id}]`).getAttribute('data-state')
const fill = async (endpoint, secret) => {
  await admin.selectOption(tid('st-provider'), 'minio')
  await admin.fill(tid('st-endpoint'), endpoint)
  await admin.fill(tid('st-key'), process.env.E2E_S3_KEY || 'minioadmin')
  await admin.fill(tid('st-secret'), secret)
  await admin.fill(tid('st-pub'), PUB)
  await admin.fill(tid('st-priv'), PRIV)
  await admin.fill(tid('st-cdn'), CDN)
}
// start from the database, whatever an earlier run left
if (await admin.inputValue(tid('st-driver')) !== 'db') {
  await admin.selectOption(tid('st-driver'), 'db')
  await admin.click(tid('st-save'))
  await admin.waitForSelector(tid('st-saved'))
}
expect((await admin.innerText(tid('st-active'))).includes('数据库'), true, 'files are in the database to begin with')
step('the page opens from the side menu; files are in the database')

// a store that cannot be reached is not switched to
await admin.selectOption(tid('st-driver'), 's3')
await fill('http://127.0.0.1:1', 'wrong-secret-0000')
await admin.click(tid('st-save'))
await admin.waitForSelector(tid('st-error'))
expect(await state('connect'), 'bad', 'the test says it cannot connect')
expect((await admin.innerText(tid('st-active'))).includes('数据库'), true, 'still the database')
await admin.screenshot({ path: `${SHOTS}/st1-refused.png`, fullPage: true })
step('switching to a store that cannot be reached is refused, with the reason')

// the real one: test, save, set the buckets up
await fill(S3, process.env.E2E_S3_SECRET || 'minioadmin')
await admin.click(tid('st-test'))
await admin.waitForSelector('[data-check=cdn]')
for (const id of ['connect', 'readwrite', 'ticket', 'private', 'cdn']) expect(await state(id), 'ok', 'check ' + id)
expect((await admin.innerText(tid('st-active'))).includes('数据库'), true, 'a test saves nothing')
await admin.click(tid('st-save'))
await admin.waitForSelector(tid('st-saved'))
expect((await admin.innerText(tid('st-active'))).includes('对象存储'), true, 'now the object store')
expect(await admin.inputValue(tid('st-secret')), '', 'the secret box is empty again')
expect((await admin.innerText(tid('st-mask'))).startsWith('••••••••'), true, 'the secret is masked')
await admin.click(tid('st-setup'))
await admin.waitForFunction(() => document.querySelector('[data-check=lifecycle_tmp]')?.getAttribute('data-state') === 'ok')
expect(await state('lifecycle_trash'), 'ok', 'the trash has a lifetime')
await admin.screenshot({ path: `${SHOTS}/st2-settings.png`, fullPage: true })
step('the real store passes the test, is saved with the secret masked, and its buckets are set up')

// ---- a merchant uploads a picture ----
const owner = await open()
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner2')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
png = await owner.evaluate(async () => {
  const c = document.createElement('canvas'); c.width = 400; c.height = 300
  const g = c.getContext('2d'); g.fillStyle = '#c0392b'; g.fillRect(0, 0, 400, 300); g.fillStyle = '#f5d76e'; g.beginPath(); g.arc(200, 150, 100, 0, 7); g.fill()
  const b = new Uint8Array(await (await new Promise(r => c.toBlob(r, 'image/png'))).arrayBuffer()); let s = ''; for (const x of b) s += String.fromCharCode(x); return btoa(s)
})
const editItem = async () => {
  await owner.goto(BASE + '/merchant/menu')
  await owner.locator('tr', { has: owner.locator('b', { hasText: /^盐酥鸡$/ }) }).locator('button', { hasText: '编辑' }).click()
  await owner.waitForSelector(tid('item-form'))
}
// adds one more picture and answers its address as the form holds it
const addPhoto = async () => {
  const had = await owner.locator(`${tid('item-photos')} [data-role=photo]`).count()
  await owner.setInputFiles(`${tid('item-photos')} [data-role=add-file]`, { name: 'more.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') })
  await owner.click(tid('crop-save'))
  await owner.waitForSelector(tid('cropper'), { state: 'detached' })
  const img = owner.locator(`${tid('item-photos')} [data-role=photo]:nth-child(${had + 1}) img[src^="/api/v1/images/"]`)
  await img.waitFor()
  await owner.waitForFunction(el => el.complete && el.naturalWidth > 0, await img.elementHandle())
  return img.getAttribute('src')
}
const save = async () => {
  await owner.click(`${tid('item-form')} .sheet-foot .btn.primary`)
  await owner.waitForSelector(tid('item-form'), { state: 'detached' })
}
const tokenOf = (src) => src.split('/').pop()
// where the picture's address leads, and what is there
const follow = async (src) => {
  const res = await owner.request.get(BASE + src, { maxRedirects: 0 })
  return { status: res.status(), to: res.headers()['location'] || '' }
}

await editItem()
const puts = []
owner.on('request', r => { if (r.method() === 'PUT' && r.url().startsWith(S3)) puts.push(r.url()) })
const direct = await addPhoto()
expect(tokenOf(direct).length, 32, 'a picture in the object store has a 32-character token')
expect(puts.length, 1, 'the browser sent the file straight to the store')
expect(puts[0].includes(`/${PRIV}/tmp/`), true, 'to the temporary place in the private bucket')
let at = await follow(direct)
expect(at.status, 302, 'the picture address redirects')
expect(at.to, `${CDN}/p/${tokenOf(direct)}.jpg`, 'to the public address')
const served = await owner.request.get(at.to)
expect(served.status(), 200, 'the public address serves it')
expect(served.headers()['content-type'], 'image/jpeg', 'as a JPEG')
expect(/immutable/.test(served.headers()['cache-control'] || ''), true, 'cached for good')
expect((await owner.request.get(`${S3}/${PRIV}/tmp/${tokenOf(direct)}`)).status() >= 400, true, 'the temporary file is not public')
await owner.screenshot({ path: `${SHOTS}/st3-item-form.png` })
await save()
step('a product picture goes from the browser straight to the store and is served from the public address')

// the store's domain out of reach from this browser: through the server instead
await editItem()
await owner.route(u => u.href.startsWith(S3) , r => r.request().method() === 'PUT' ? r.abort() : r.continue())
const proxied = await addPhoto()
await owner.unroute(u => u.href.startsWith(S3))
expect(tokenOf(proxied).length, 32, 'it is in the object store all the same')
at = await follow(proxied)
expect(at.to, `${CDN}/p/${tokenOf(proxied)}.jpg`, 'and served from the public address')
expect((await owner.request.get(at.to)).status(), 200, 'the public address serves it')
await save()
step('when the browser cannot reach the store, the upload goes through the server by itself')

// the customer sees the pictures
const customer = await open()
await customer.goto(BASE + '/s/bgc')
await customer.waitForSelector('img')
step('the store page still opens for a customer')

// ---- the other files: a banner of the marketplace, and the "files and clean-up" tab ----
await admin.goto(BASE + '/admin/mall')
await admin.waitForSelector('[data-testid=banner-row]')
const bannerPuts = []
admin.on('request', r => { if (r.method() === 'PUT' && r.url().startsWith(S3)) bannerPuts.push(r.url()) })
const firstBanner = admin.locator('[data-testid=banner-row]').first()
const oldBanner = await firstBanner.locator('img.thumb').getAttribute('src').catch(() => '')
const [bannerSaved] = await Promise.all([
  admin.waitForResponse(r => /\/admin\/mall\/banners\/\d+\/image\?upload=/.test(r.url()) && r.request().method() === 'POST'),
  firstBanner.locator('[data-testid=banner-file]').setInputFiles({ name: 'banner.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') }),
])
expect(bannerSaved.status(), 200, 'the banner takes the uploaded file by its ticket')
expect(bannerPuts.length, 1, 'the banner went from the browser straight to the store')
await admin.waitForFunction((old) => { const i = document.querySelector('[data-testid=banner-row] img.thumb'); return i && i.getAttribute('src') !== old && i.complete && i.naturalWidth > 0 }, oldBanner)
const bannerSrc = await firstBanner.locator('img.thumb').getAttribute('src')
const bannerAt = await admin.request.get(BASE + bannerSrc, { maxRedirects: 0 })
expect(bannerAt.status(), 302, 'the banner address redirects')
expect((bannerAt.headers()['location'] || '').startsWith(`${CDN}/p/`), true, 'to the public address')
step('a marketplace banner goes straight to the store and shows from the public address')

await admin.click(tid('nav-storage'))
await admin.click(tid('st-tab-files'))
await admin.waitForSelector('[data-kind=banner]')
expect(Number((await admin.innerText(tid('sf-ready'))).replace(/,/g, '')) >= 3, true, 'the files kept are counted')
await admin.waitForSelector('[data-kind=image]')
await admin.click(tid('sf-reconcile'))
await admin.waitForSelector(tid('sf-note'))
await admin.screenshot({ path: `${SHOTS}/st4-files.png`, fullPage: true })
step('the files tab counts the files by use and compares the buckets with the records')

// ---- the old files move out of the database ----
await admin.click(tid('st-tab-move'))
await admin.waitForSelector(tid('sm-steps'))
const moveStep = () => admin.getAttribute(tid('sm-steps'), 'data-step')
if (['ready', 'paused'].includes(await moveStep())) {
  await admin.screenshot({ path: `${SHOTS}/st5-move-ready.png`, fullPage: true })
  await admin.click(tid('sm-start'))
}
await admin.waitForFunction(() => ['observing', 'done'].includes(document.querySelector('[data-testid=sm-steps]')?.getAttribute('data-step')), null, { timeout: 120000 })
if (await moveStep() === 'observing') {
  expect((await admin.innerText(tid('sm-read'))).includes('对象存储'), true, 'moved files are read from the store')
  // a picture from the seed data keeps its address and now leads to the store
  const old = await customer.evaluate(async () => {
    const r = await fetch('/api/v1/stores/bgc'); const m = JSON.stringify(await r.json()).match(/\/api\/v1\/images\/[0-9a-f]{24}(?![0-9a-f])/)
    return m ? m[0] : ''
  })
  if (old) {
    expect((await admin.request.get(BASE + old, { maxRedirects: 0 })).status(), 302, 'an old picture is read from the store')
    await admin.click(tid('sm-read-db'))
    await admin.waitForSelector(tid('sm-read-store'))
    expect((await admin.request.get(BASE + old, { maxRedirects: 0 })).status(), 200, 'switched back, it is read from the database')
    await admin.click(tid('sm-read-store'))
    await admin.waitForSelector(tid('sm-read-db'))
  }
  await admin.screenshot({ path: `${SHOTS}/st6-move-observing.png`, fullPage: true })
  // clearing asks for a word first
  await admin.click(tid('sm-clear'))
  await admin.waitForSelector(tid('sm-confirm'))
  expect(await admin.isDisabled(tid('sm-clear-go')), true, 'clearing waits for the word')
  await admin.fill(tid('sm-word'), '清空')
  await admin.click(tid('sm-clear-go'))
  await admin.waitForFunction(() => document.querySelector('[data-testid=sm-steps]')?.getAttribute('data-step') === 'done', null, { timeout: 120000 })
  if (old) expect((await admin.request.get(BASE + old, { maxRedirects: 0 })).status(), 302, 'cleared, the old picture is in the store only')
}
await admin.waitForSelector(tid('sm-done'))
await admin.screenshot({ path: `${SHOTS}/st7-move-done.png`, fullPage: true })
step('the old files are copied to the store, read from there with a way back, and cleared from the database on a typed confirmation')

await admin.click(tid('st-tab-settings'))
await admin.waitForSelector(tid('st-driver'))

// ---- back to the database ----
await admin.selectOption(tid('st-driver'), 'db')
await admin.click(tid('st-save'))
await admin.waitForSelector(tid('st-saved'))
expect((await admin.innerText(tid('st-active'))).includes('数据库'), true, 'the database again')
await editItem()
const inDb = await addPhoto()
expect(tokenOf(inDb).length, 24, 'a new picture is in the database again')
expect((await follow(inDb)).status, 200, 'and served by the server')
expect((await follow(direct)).status, 302, 'the pictures in the object store still show')
await save()
step('switched back, new pictures go to the database and the ones in the store still show')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('ALL OK')

})().catch(e => { console.error(e); process.exit(1) })
