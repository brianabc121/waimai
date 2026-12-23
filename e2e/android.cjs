// The Android app on an emulator: the real APK, opened on the device, driven
// through the app's own web view. Customer and desk run in a browser on the
// computer. It checks what a browser tab cannot show: the app shell, the
// position read by the phone itself, and that it keeps coming while the app
// is in the background.
// Needs: seed data, the API on :8080, an emulator with the APK installed and
// built with WORKBENCH_URL=http://10.0.2.2:8080, adb on PATH.
// Usage: node e2e/android.cjs   (.github/workflows/android-emulator.yml runs it)
const { chromium, _android: android } = require('playwright')
const { customerLogin, checkTicket, customerOrderNo } = require('./lib.cjs')
const { mkdirSync, writeFileSync } = require('node:fs')
const { execFileSync } = require('node:child_process')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
// the package is fixed (mobile/capacitor.config.js); WORKBENCH_APP_ID is no longer read there,
// and one still set made every step look for a package that is not built (review 21f1e0c X1-9)
const PKG = 'app.waimai.workbench'
mkdirSync(SHOTS, { recursive: true })
const adb = (...args) => execFileSync('adb', args, { encoding: 'utf8' })
const sleep = (ms) => new Promise(r => setTimeout(r, ms))
const step = (s) => console.log('✓ ' + s)

const browser = await chromium.launch()
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN' })
  return ctx.newPage()
}
async function login(page, user, base = BASE) {
  if (!/\/login/.test(page.url())) await page.goto(base + (/^admin/.test(user) ? '/admin/login' : /^((kitchen|rider|zhang|wang)\d|e2e\d+$)/.test(user) ? '/login?next=/work' : '/login'))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, path) => page.evaluate(async (path) => (await fetch('/api/v1' + path)).json(), path)

// ---- a delivery order, accepted and given to 小王 ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '李小红' })
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
const expectStatus = (text) => cust.waitForFunction(t => document.querySelector('[data-testid=status]')?.textContent?.includes(t), text, { timeout: 20000 })
await expectStatus('等待商家接单')
const orderNo = (await cust.locator('[data-testid=order-no]').innerText()).trim()
const desk = await open({ width: 1280, height: 800 })
await login(desk, 'cashier1')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
await desk.waitForSelector('[data-testid=assign-after-pack]')   // a rider once it is packed (docs/DISPATCH_DESIGN.md §7.3)
step(`order ${orderNo} accepted`)
const owner = await open({ width: 1280, height: 860 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const wang = async () => (await api(owner, '/merchant/branches/1/riders')).riders.find(r => r.username === 'wang1')
async function until(what, fn, ms = 90000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(2000)) { const v = await fn(); if (v) return v }
  throw new Error('timed out: ' + what)
}

// ---- the app on the phone ----
const [device] = await android.devices()
globalThis.device = device
if (!device) throw new Error('no Android device: is the emulator running?')
device.setDefaultTimeout(120000)
const shot = async (name) => writeFileSync(`${SHOTS}/${name}.png`, await device.screenshot())
const fix = (lat, lng) => adb('emu', 'geo', 'fix', String(lng), String(lat))
fix(14.5547, 121.0244)
await device.shell(`monkey -p ${PKG} -c android.intent.category.LAUNCHER 1`)
const view = await device.webView({ pkg: PKG })
let app = await view.page()
app.setDefaultTimeout(60000)
await app.waitForURL('**/login**')
// The pages follow the phone's language and the emulator's is English, while
// this script reads the Chinese texts: pick Chinese the way a link would
// (?lang= is remembered in a cookie).
{
  const u = new URL(app.url())
  u.searchParams.set('lang', 'zh')
  await app.goto(u.toString())
  await app.waitForSelector('input[autocomplete=username]')
}
const ua = await app.evaluate(() => navigator.userAgent)
const isNative = await app.evaluate(() => !!window.Capacitor?.isNativePlatform?.())
if (!/WorkbenchApp\/1/.test(ua) || !isNative) throw new Error('not running inside the app shell: ' + ua)
await shot('a01-app-login')
step('the app opened the sign-in page of the server; ' + ua.match(/Android [\d.]+/)?.[0])

await login(app, 'wang1')
await app.waitForURL('**/work')
const pack = app.locator(`[data-pack="${orderNo}"]`)
await pack.locator('[data-act=pack]').click()
for (const box of await app.locator('[data-testid=pack-sheet] input[type=checkbox]').all()) await box.check()
await app.click('[data-act=confirm-pack]')
await pack.locator(':text("已打包")').waitFor()
await shot('a02-store-identity')
// packed: the desk gives it to 小王 (docs/DISPATCH_DESIGN.md §7.3)
await desk.waitForSelector('.detail select')
await desk.selectOption('.detail select', await desk.locator('.detail select option[data-rider=wang1]').getAttribute('value'))
await desk.waitForSelector('.detail :text("小王")')
step('signed in; packed the order in the in-store identity; the desk gave it to 小王')

// ---- rider identity: clock on, the phone reads the position ----
await app.click('[data-testid=identity]')
await app.click('[data-testid=switch-go]')
const duty = app.locator('[data-testid=duty]')
await duty.waitFor()
// Packing in the in-store identity already started the shift (one shift for
// the person, whichever identity is in front), so the switch is already on.
await app.waitForSelector('[data-testid=duty][data-on=true]')
// The emulator hands out a position only when it changes, so nudge it until one arrives.
let lat = 14.5547
const first = await until('first position on the server', async () => { fix(lat += 0.0003, 121.0244); await sleep(3000); const r = await wang(); return r?.lat != null && r })
  .catch(async e => {
    // Say what the app itself knows before giving up.
    console.error('duty card:', await duty.getAttribute('data-geo'), '|', await app.locator('[data-testid=geo-text]').innerText().catch(() => ''))
    console.error('points kept on the phone:', await app.evaluate(() => localStorage.getItem('work-points')))
    console.error('server:', JSON.stringify(await wang()))
    throw e
  })
if (Math.abs(first.lat - 14.555) > 0.01 || Math.abs(first.lng - 121.0244) > 0.01) throw new Error('position: ' + JSON.stringify(first))
await app.waitForSelector('[data-testid=duty][data-geo=ok]')
await shot('a03-on-duty')
// The notice in the status bar belongs to a foreground service; Android keeps the app alive for it.
const sharing = async () => /isForeground=true/.test((await device.shell(`dumpsys activity services ${PKG}`)).toString())
if (!(await sharing())) throw new Error('no status bar notice while sharing the position')
step(`clocked on: the phone's position reached the server (${first.lat.toFixed(4)}, ${first.lng.toFixed(4)}), the notice is in the status bar`)

// ---- the app in the background: the position keeps coming ----
await device.shell('input keyevent KEYCODE_HOME')
await sleep(20000)
const moved = await until('a position sent from the background', async () => {
  fix(lat += 0.002, 121.0300); await sleep(4000)
  const r = await wang(); return r && Math.abs(r.lng - 121.0300) < 0.0005 && r
}, 180000)
await device.shell('cmd statusbar expand-notifications')
await sleep(1500)
await shot('a04-background-notice')
await device.shell('cmd statusbar collapse')
step(`in the background the position still moved on the server (${moved.lat.toFixed(4)}, ${moved.lng.toFixed(4)})`)

// ---- back in the app: pick up, arrive, deliver ----
await device.shell(`monkey -p ${PKG} -c android.intent.category.LAUNCHER 1`)
// Coming back to the front can drop the test's connection to the web view
// (the page itself stays as it was): give it a moment, then take it again.
// The connection can also drop a few seconds later, in the middle of a step:
// then take the page again and repeat that step once.
// If the web view's debugging socket does not come back, bring the app to the
// front once more and wait again; say what the phone shows when it never does.
const retake = async () => {
  for (let i = 1; ; i++) {
    try {
      app = await (await device.webView({ pkg: PKG, timeout: 40000 })).page()
      app.setDefaultTimeout(60000)
      return
    } catch (e) {
      const sockets = (await device.shell('cat /proc/net/unix')).toString().split('\n').filter(l => /devtools/.test(l))
      console.error(`web view not found (try ${i}); devtools sockets:`, sockets.map(l => l.trim().split(/\s+/).pop()))
      if (i >= 3) throw e
      await device.shell(`monkey -p ${PKG} -c android.intent.category.LAUNCHER 1`)
      await sleep(3000)
    }
  }
}
const onApp = async f => {
  try { return await f() } catch (e) {
    if (!/has been closed/.test(String(e?.message))) throw e
    await sleep(2000); await retake(); return await f()
  }
}
await sleep(3000)
if (!(await app.evaluate(() => true).catch(() => false))) await retake()
await onApp(() => app.locator(`[data-delivery="${orderNo}"] [data-act=open]`).click())
// The rider types the last 3 digits on the ticket before "开始送餐".
const ticketNo = await customerOrderNo(cust)
await onApp(() => checkTicket(app, ticketNo))
await onApp(() => app.waitForSelector('[data-act=pickup]:not([disabled])'))
await shot('a05-pickup')
await onApp(() => app.click('[data-act=pickup]'))
await expectStatus('配送中')
await cust.locator('[data-testid=tracking][data-has-position=true]').waitFor()
await onApp(() => app.click('[data-act=arrive]'))
await expectStatus('骑手已到达')
await onApp(() => app.waitForSelector('[data-act=deliver]'))
await onApp(() => app.click('.quick button:has-text("刚好")'))
await shot('a06-at-the-door')
await onApp(() => app.click('[data-act=deliver]'))
await expectStatus('已送达')
await onApp(() => app.click('[data-testid=tab-done]'))
await onApp(() => app.locator(`[data-done="${orderNo}"]`).waitFor())
await shot('a07-delivered')
step('picked up, arrived and delivered from the app; the customer saw each step')

// ---- clock off: the position is forgotten and the notice goes away ----
await onApp(() => app.click('[data-testid=tab-tasks]'))
await onApp(() => app.locator('[data-testid=duty] [data-act=duty]').click())
await onApp(() => app.waitForSelector('[data-testid=duty][data-on=false]'))
await until('position forgotten', async () => (await wang())?.lat == null, 20000)
await until('the notice is gone', async () => !(await sharing()), 20000)
await shot('a08-off-duty')
step('clocked off: the position is forgotten and the status bar notice is gone')

await device.close()
await browser.close()
console.log('android e2e passed')

})().catch(async e => {
  console.error(e)
  // What the phone showed when it went wrong.
  try { writeFileSync(`${process.env.SHOTS_DIR || 'e2e/shots'}/a99-failed.png`, await globalThis.device.screenshot()) } catch {}
  process.exit(1)
})
