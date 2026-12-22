// 外卖下单 → 复制订单图片 (brian 2026-12-19): the button puts a picture of the
// order on the clipboard, not words: a table of what was put in, the amounts
// as the server priced them, who it is for. A delivery not yet located still
// copies (its total "—"); a browser that cannot copy pictures downloads it.
// Once placed (brian 2026-12-20) the picture of the order itself is copied,
// with the QR code of its page to follow it; 复制告诉客户 copies it again.
// The pictures are kept in e2e/shots to look at.
// Usage: BASE_URL=http://localhost:8080 node e2e/orderpicture.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync, writeFileSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const has = (got, want, what) => { if (!String(got).includes(want)) throw new Error(`${what}: ${JSON.stringify(got)} lacks ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`

const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, locale: 'zh-CN',
  permissions: ['clipboard-read', 'clipboard-write'], ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
// what the picture says: every text drawn on a canvas is noted
await ctx.addInitScript(() => {
  window.__drawn = []
  const fill = CanvasRenderingContext2D.prototype.fillText
  CanvasRenderingContext2D.prototype.fillText = function (s, ...rest) { window.__drawn.push(String(s)); return fill.call(this, s, ...rest) }
  // and every picture drawn in (the QR code is a data: PNG)
  window.__pics = []
  const draw = CanvasRenderingContext2D.prototype.drawImage
  CanvasRenderingContext2D.prototype.drawImage = function (img, ...rest) { window.__pics.push(String(img?.src ?? '').slice(0, 22)); return draw.call(this, img, ...rest) }
})
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })

await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))

await page.goto(BASE + '/merchant/order/delivery')
await page.waitForSelector(tid('manual-order'))
const copyBtn = page.locator(tid('mo-copy-pic'))
has(await copyBtn.innerText(), '复制订单图片', 'the button says it copies a picture')
expect(await copyBtn.isDisabled(), true, 'nothing to copy before an item is in')

// two 卤肉饭, a 盐酥鸡 with a note; a new member with a name and a phone
const pick = page.locator(tid('mo-pick'))
await pick.fill('b1')
await page.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
await pick.press('Enter')
await page.waitForSelector(`${tid('mo-line')}:has-text("卤肉饭")`)
await page.click(`${tid('mo-line')}:has-text("卤肉饭") ${tid('mo-plus')}`)
await pick.fill('a1')
await page.locator(`${tid('mo-pick-drop')} .it`).filter({ hasText: '盐酥鸡' }).click()
await page.waitForSelector(`${tid('mo-line')}:has-text("盐酥鸡")`)
await page.locator(`${tid('mo-line')}:has-text("盐酥鸡")`).locator(tid('mo-line-toggle')).click()
await page.getByRole('textbox', { name: '商品备注', exact: true }).fill('不要葱')
// two portions of basil: the server's name says "×2" once
const addons = page.locator(tid('mo-option-group')).filter({ hasText: '加料' })
await addons.locator(tid('mo-expand-options')).click()
await addons.locator(tid('mo-addon-dropdown')).click()
await addons.getByRole('button', { name: /加九层塔/ }).click()
await addons.locator(tid('mo-addon-q')).fill('九层塔')
await addons.locator(tid('mo-addon-q')).press('Enter')
await page.waitForFunction(() => [...document.querySelectorAll('[data-testid=mo-line]')].some(l => l.textContent.includes('盐酥鸡') && l.querySelector('.line-subtotal')?.textContent.includes('189')))
await page.click(tid('mo-new-member'))
await page.waitForSelector(tid('mo-temp'))
await page.fill(tid('mo-phone'), '917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'))
await page.click(tid('mo-src-wechat'))
await page.fill(tid('mo-name'), '王先生')
expect(await copyBtn.isDisabled(), false, 'an item in: the button works')

// the picture on the clipboard: a PNG three times 440 wide
async function copied(name, press = () => copyBtn.click()) {
  await page.evaluate(() => { navigator.clipboard.writeText('before'); window.__drawn = []; window.__pics = [] })
  await page.waitForSelector('.toast', { state: 'detached' }) // the toast of the copy before
  await press()
  await page.waitForSelector('.toast:has-text("订单图片已复制")')
  const pic = await page.evaluate(async () => {
    const items = await navigator.clipboard.read()
    const item = items.find(i => i.types.includes('image/png'))
    if (!item) return { types: items.flatMap(i => i.types) }
    const blob = await item.getType('image/png')
    const bmp = await createImageBitmap(blob)
    const bytes = new Uint8Array(await blob.arrayBuffer())
    let bin = ''
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
    return { types: items.flatMap(i => i.types), w: bmp.width, h: bmp.height, b64: btoa(bin) }
  })
  if (!pic.b64) throw new Error(`no picture on the clipboard: ${pic.types.join(', ')}`)
  writeFileSync(`${SHOTS}/${name}.png`, Buffer.from(pic.b64, 'base64'))
  expect(pic.w, 1320, 'the picture is 440 laid out, three times over')
  // drawn twice (measured, then painted): the painted half
  const drawn = await page.evaluate(() => window.__drawn)
  pic.said = drawn.slice(drawn.length / 2)
  pic.pics = await page.evaluate(() => window.__pics)
  return pic
}

// 1. A delivery with no place yet is not priced: it copies all the same
expect((await page.locator(tid('mo-total')).innerText()).trim(), '—', 'no total before the place')
const unpriced = await copied('orderpic-1-unpriced')
const said = (pic, want, what) => { if (!pic.said.some(s => s.includes(want))) throw new Error(`${what}: the picture says ${JSON.stringify(pic.said)}`) }
const notSaid = (pic, bad, what) => { if (pic.said.some(s => s.includes(bad))) throw new Error(`${what}: the picture says ${JSON.stringify(pic.said)}`) }
said(unpriced, '马卡蒂小馆', 'the store on top')
for (const w of ['商品', '数量', '小计', 'B1', '卤肉饭', '×2', '₱318', 'A1', '盐酥鸡', '加九层塔 ×2', '不要葱', '王先生']) said(unpriced, w, 'the table and the customer')
notSaid(unpriced, '×2 ×2', 'two portions said once')
said(unpriced, '未知', 'a delivery fee not known yet')
expect(unpriced.said[unpriced.said.indexOf('总计') + 2], '—', 'no total before the place') // 总计, how it is paid, the total
step(`a delivery not yet located copies its picture (${unpriced.w}×${unpriced.h})`)

// 2. Picked up: priced by the server, the amounts under the table
await page.click(tid('mo-pickup'))
await page.waitForFunction(() => /₱/.test(document.querySelector('[data-testid=mo-total]')?.textContent || ''))
const priced = await copied('orderpic-2-pickup')
const shown = (await page.locator(tid('mo-total')).innerText()).replace(/\s+/g, '')
said(priced, '商品小计', 'the subtotal line')
said(priced, '到店自取', 'picked up')
said(priced, '到店付款', 'paid at the store')
notSaid(priced, '×2 ×2', 'two portions said once (the server\'s line)')
said(priced, '加九层塔 ×2', 'the server\'s line with its portions')
expect(priced.said[priced.said.indexOf('总计') + 2], shown, 'the total on the picture is the one on screen')
step(`picked up, priced: the picture with the amounts, total ${shown} (${priced.w}×${priced.h})`)

// 3. A third item makes the table one row longer
await pick.fill('a2')
await page.locator(`${tid('mo-pick-drop')} .it`).filter({ hasText: '无盐地瓜条' }).click()
await page.waitForSelector(`${tid('mo-line')}:has-text("无盐地瓜条")`)
const longer = await copied('orderpic-3-three-items')
if (!(longer.h > priced.h)) throw new Error(`a row more is taller: ${longer.h} vs ${priced.h}`)
step('a row more, a taller picture, asked again first (no wait for the quote)')

// 4. Back to delivery, the place from a pasted map link: the delivery fee and the address on it
await page.click(tid('mo-pickup')) // the same button goes back to delivery
const run = Date.now().toString(36).slice(-5).replace(/\d/g, d => 'abcdefghij'[d]) // letters only: digits read as a unit
await page.evaluate(t => navigator.clipboard.writeText(t), `https://www.google.com/maps/place/Salcedo+Park+${run}/@14.5600,121.0220,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d14.5601!4d121.0222\nUnit 1203`)
await page.locator(tid('mo-address')).focus()
await page.keyboard.press('Control+V')
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=paste]`)
await page.waitForFunction(() => /₱/.test(document.querySelector('[data-testid=mo-total]')?.textContent || ''))
const located = await copied('orderpic-4-delivery')
if (!(located.h > longer.h)) throw new Error(`the address and the delivery fee make it taller: ${located.h} vs ${longer.h}`)
said(located, 'Salcedo Park', 'the address')
said(located, '配送费', 'the delivery fee')
said(located, '货到付款', 'cash on delivery')
expect(located.said[located.said.indexOf('总计') + 2], (await page.locator(tid('mo-total')).innerText()).replace(/\s+/g, ''), 'the total is the screen\'s')
step(`a delivery placed on the map: the fee and the address on the picture (${located.w}×${located.h})`)

// 5. Placed: the order's own picture is copied at once, with the QR code of
// its page; 复制告诉客户 copies it again. The page the code opens is the order's.
await page.evaluate(() => { navigator.clipboard.writeText('before'); window.__drawn = []; window.__pics = [] })
await page.waitForSelector('.toast', { state: 'detached' })
const placed = await copied('orderpic-5-placed', async () => { await page.click(tid('mo-place')); await page.click(tid('mo-ask-ok')) })
const title = (await page.locator(`${tid('mo-done')} h2`).innerText()).trim()
const publicNo = title.match(/[A-Z][A-Za-z]*-?[0-9]+/)[0]
said(placed, '订单确认', 'placed: confirmed')
said(placed, `单号 ${publicNo}`, 'the order\'s number')
said(placed, '扫码查看订单进度', 'what the code is for')
said(placed, 'Salcedo Park', 'the address as saved')
notSaid(placed, '×2 ×2', 'two portions said once (the order\'s line)')
expect(placed.said[placed.said.indexOf('总计') + 2], located.said[located.said.indexOf('总计') + 2], 'the order\'s total is the quote\'s')
if (!placed.pics.some(p => p.startsWith('data:image/png'))) throw new Error('no QR code drawn: ' + JSON.stringify(placed.pics))
if (!(placed.h > located.h)) throw new Error(`the QR code makes it taller: ${placed.h} vs ${located.h}`)
const link = (await page.locator(tid('mo-done-text')).innerText()).match(/https?:\/\/\S+\/o\/\S+/)[0]
const again = await copied('orderpic-6-tell', () => page.click(tid('mo-copy-tell')))
// the picture drawn after placing, copied as it is (not drawn again)
if (again.b64 !== placed.b64) throw new Error(`复制告诉客户 copies another picture: ${again.w}×${again.h} vs ${placed.w}×${placed.h}`)
const track = await ctx.newPage()
await track.goto(link)
await track.waitForFunction(no => document.body.innerText.includes(no), publicNo)
await track.close()
step(`placed ${publicNo}: its picture with the QR code copied, and again; the code's page shows the order (${placed.w}×${placed.h})`)
await page.click(tid('mo-next'))
await page.waitForSelector(tid('mo-done'), { state: 'detached' })

// 6. A browser that cannot put pictures on the clipboard downloads it
await pick.fill('b1')
await page.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
await pick.press('Enter')
await page.waitForSelector(`${tid('mo-line')}:has-text("卤肉饭")`)
await page.evaluate(() => { delete window.ClipboardItem })
await page.waitForSelector('.toast', { state: 'detached' })
const [download] = await Promise.all([page.waitForEvent('download'), copyBtn.click()])
if (!/^order-\d{8}-\d{6}\.png$/.test(download.suggestedFilename())) throw new Error('downloaded as ' + download.suggestedFilename())
await page.waitForSelector('.toast:has-text("已下载订单图片")')
step(`no picture clipboard: downloaded as ${download.suggestedFilename()}`)

await page.screenshot({ path: `${SHOTS}/orderpic-7-desk.png` })
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('orderpicture: all good')
})().catch(e => { console.error(e); process.exit(1) })
