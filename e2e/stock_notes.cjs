// A supplier's note photographed at a receipt (供应商票据拍照识别, first
// batch, docs/INVOICE_SCAN_DESIGN.md v0.2), in a real browser on a phone.
// The stand-in reader (MENU_VISION_MODEL=stub) reads the words put after
// the picture. On the workbench the cook photographs 鸿发's note DR-<tag>:
// 2 盘 of eggs ₱360.00 (the same name), 3 pc of "Fresh Milk" ₱285.00 (the
// reader picked the milk, a unit not its own), 1 "Mystery" ₱50.00 (nothing
// fits), delivery ₱50.00, ₱20.00 off the whole note, total ₱725.00. The cook
// goes away and comes back to it; the eggs need nothing, the milk is said to
// be the milk (1 pc = 1 盒), the mystery line is left out; the total is
// ₱675.00, ₱50.00 off the note's, taken in anyway. The ₱20.00 is shared
// into the lines (KC17: the eggs ₱348.84, the milk ₱276.16) and 鸿发 is owed
// ₱675.00 more. In the back office (a phone) the owner photographs another
// note numbered "dr <tag>": the milk is remembered, the number is the one
// taken in already, so it is stopped until the owner says it is another
// note (Q5, W54). Then 鸿发 has an order due (3 盘 of eggs at ₱180.00,
// 4 盒 of milk): the cook photographs a note without it and is asked to take
// it in against the order; the note's 3 盘 at ₱570.00 fill the eggs, the
// milk is not on the note (4 盒 short), the straws not ordered are left out
// (second batch, §8). A photo that is not a note is to be taken again.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_notes.cjs   (needs seed data, MENU_VISION_MODEL=stub)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'kn-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

// a photo of a note: a white card drawn in the page; what the stand-in reads
// goes after the picture, put in on the way out (the page makes every photo
// smaller before it is sent)
const words = new Map()
async function reader(page) {
  await page.route(u => u.pathname.endsWith('/stock/photos'), async (route) => {
    const req = route.request()
    const w = words.get(page)
    if (req.method() !== 'POST' || !w) return route.continue()
    return route.continue({ postData: Buffer.concat([req.postDataBuffer(), Buffer.from(' ' + w)]) })
  })
}
const card = async (page, title) => {
  const url = await page.evaluate((title) => {
    const c = document.createElement('canvas'); c.width = 600; c.height = 800
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 600, 800)
    g.fillStyle = '#000'; g.font = '26px sans-serif'; g.fillText(title, 30, 60)
    for (let i = 0; i < 4; i++) g.fillRect(30, 220 + i * 100, 540, 2)
    return c.toDataURL('image/jpeg', 0.9)
  }, title)
  return { name: 'note.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(url.split(',')[1], 'base64') }
}
// a note photographed and read: the receipt filled from it
async function shoot(page, form, w, title) {
  words.set(page, w)
  const box = form.locator(tid('note-box'))
  await box.locator(tid('note-input')).setInputFiles(await card(page, title))
  await box.locator(tid('note-shot')).first().waitFor()
  await box.locator(tid('note-go')).click()
}

const tag = String(Date.now()).slice(-5)
const EGG = `E2E 鸡蛋 ${tag}`
const MILK = `E2E 牛奶 ${tag}`
const HF = `E2E 鸿发 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

try {
  const owner = await open({ width: 390, height: 844 })
  await login(owner, 'owner1')
  await owner.waitForURL('**/merchant/**')
  const book = async (name) => (await api(owner, 'GET', `${base}/stock`)).body.items.find(x => x.name === name)
  const due = async () => (await api(owner, 'GET', `${base}/stock/suppliers`)).body.suppliers.find(s => s.name === HF).due ?? 0
  const egg = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: EGG, unit: 'pc',
    units: [{ name: '盘', factor: 30 * M, buy_default: true }] }), 'the eggs')
  const milk = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml',
    units: [{ name: '盒', factor: 1000 * M, buy_default: true }] }), 'the milk')
  must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: HF, terms: 'month', terms_days: 30 }), '鸿发')
  const owed = await due()
  // the cook takes goods in on the workbench
  const cookId = (await api(owner, 'GET', `${base}/staff`)).body.staff.find(x => x.username === 'kitchen1').id
  must(await api(owner, 'PATCH', `${base}/staff/${cookId}`, { stock_acts: ['view', 'receive', 'waste'] }), 'the cook takes goods in')
  step(`${EGG} by the 盘, ${MILK} by the 盒, ${HF} paid by the month; the cook takes goods in`)

  // ---- the cook, on the workbench: 拍票据 ----
  const cook = await open({ width: 390, height: 844 })
  await reader(cook)
  await login(cook, 'kitchen1', '?next=/work')
  await cook.waitForURL('**/work**')
  const receive = async () => {
    await cook.click(tid('tab-me'))
    const card = cook.locator(tid('work-stock'))
    await card.waitFor()
    await card.locator(tid('work-stock-receive')).click()
    // orders waiting: 收货 asks which one first
    await cook.locator(`${tid('receive-form')}, ${tid('work-stock-choose')}`).first().waitFor()
    if (await cook.locator(tid('work-stock-choose')).count()) await cook.click(`${tid('work-stock-choose')} [data-act=direct]`)
    const rf = cook.locator(tid('receive-form'))
    await rf.waitFor()
    return rf
  }
  let rf = await receive()
  await rf.locator(tid('note-shoot')).waitFor()
  await shot(cook, 'kn01-shoot')
  const NOTE1 = `SUP=${HF};NO=DR-${tag};DATE=2026-12-14;LINE=${EGG}|2|盘|180|360;LINE=Fresh Milk ${tag}|3|pc|95|285|${MILK};` +
    `LINE=Mystery ${tag}|1|pc|50|50;FEE=50;DISC=20;TOTAL=725`
  await shoot(cook, rf, NOTE1, `DELIVERY NOTE DR-${tag}`)
  await rf.locator(tid('note-head')).waitFor()
  step('the cook photographed the note and it was read')

  // away and back: the note waits at the top of the receipt
  await rf.locator('button:has-text("取消")').first().click()
  await rf.waitFor({ state: 'detached' })
  rf = await receive()
  const resume = rf.locator(tid('note-resume')).filter({ hasText: HF })
  await resume.waitFor()
  ok((await resume.innerText()).includes(`${HF}的票据认好了`) && (await resume.innerText()).includes('2 行要看'), 'the note waits: ' + await resume.innerText())
  await resume.locator(tid('note-resume-go')).click()
  const head = rf.locator(tid('note-head'))
  await head.waitFor()
  expect(await rf.locator(tid('note-no')).inputValue(), `DR-${tag}`, 'the note’s number')
  expect(await rf.locator(`${tid('receive-supplier-pick')} option:checked`).innerText(), HF, '鸿发 found by the name printed')
  step('away and back: “鸿发的票据认好了 · 2 行要看 · 接着看”')

  // what is to be looked at first; the eggs folded away
  const lines = rf.locator(tid('receive-line'))
  expect(await lines.count(), 2, 'two lines to look at')
  const post = rf.locator(tid('receive-post'))
  ok(await post.isDisabled() && (await post.innerText()).includes('还有 2 行要看'), 'not taken in till looked at: ' + await post.innerText())
  const lm = lines.nth(0), lx = lines.nth(1)
  expect(await lm.locator(tid('note-line')).getAttribute('data-look'), 'pick,unit', 'the milk: the reader’s pick, a unit not its own')
  expect(await lm.locator(tid('receive-item')).inputValue(), String(milk.id), 'the milk picked')
  await lm.locator(tid('note-crop')).waitFor()
  await lm.locator(`${tid('note-unit')}:has-text("1 pc =")`).waitFor()
  expect(await lm.locator(tid('note-ratio')).inputValue(), '1', '1 pc = 1 盒')
  expect(await lm.locator(tid('receive-amount')).inputValue(), '285.00', 'the line’s amount as on the note')
  expect(await lx.locator(tid('note-line')).getAttribute('data-look'), 'choose', 'the mystery: nothing fits')
  await rf.locator(tid('note-ok-toggle')).click()
  expect(await lines.count(), 3, 'the eggs shown')
  const le = lines.nth(2)
  expect(await le.locator(tid('receive-item')).inputValue(), String(egg.id), 'the eggs by the name')
  expect(await le.locator(tid('receive-qty')).inputValue(), '2', '2 盘')
  await shot(cook, 'kn02-look')

  await lm.locator(tid('note-ok')).click()
  await lm.locator(tid('note-seen')).waitFor()
  ok((await post.innerText()).includes('还有 1 行要看'), 'one more')
  await lx.locator(tid('note-skip')).click()
  await rf.locator(tid('note-skipped')).waitFor()
  ok(!(await post.isDisabled()) && (await post.innerText()).includes('确认入库'), 'all looked at')
  const tot = rf.locator(tid('note-total'))
  await tot.locator(`${tid('note-sum')}:has-text("₱675")`).waitFor()
  ok((await tot.locator(tid('note-total-check')).innerText()).includes('差 ₱50'), 'the mystery line is off the note’s total')
  expect(await tot.locator(tid('note-disc')).inputValue(), '20.00', '₱20.00 off the whole note')
  await shot(cook, 'kn03-total')
  // ₱50.00 off the note's total: asked once, taken in anyway
  await post.click()
  await cook.locator(tid('work-stock-notice') + ':has-text("已入库")').waitFor()
  const rk = (await cook.locator(tid('work-stock-notice')).innerText()).match(/RK-\d+/)[0]
  const d1 = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk)
  expect(d1.note_no, `DR-${tag}`, 'the note’s number kept')
  expect(d1.adjust, -2000, '₱20.00 off')
  // −2000 × 36000 ÷ 64500 = −1116.27…, × 28500 = −883.72…: −1116 and −883, the cent left to .72
  const de = d1.lines.find(l => l.stock_item_id === egg.id), dm = d1.lines.find(l => l.stock_item_id === milk.id)
  expect(de.amount, 34884, 'the eggs ₱360.00 − ₱11.16')
  expect(dm.amount, 27616, 'the milk ₱285.00 − ₱8.84')
  expect(de.alloc + dm.alloc, -2000, 'the ₱20.00 shared to the cent')
  expect(d1.lines.length, 2, 'the mystery line left out')
  expect((await book(EGG)).level.qty, 60 * M, '2 盘 are 60 eggs')
  expect((await book(MILK)).level.qty, 3000 * M, '3 pc of the milk are 3 盒, 3,000 ml')
  expect(await due(), owed + 67500, `${HF} is owed ₱625.00 + ₱50.00 delivery`)
  step(`${rk}: the milk said to be ${MILK} (1 pc = 1 盒), the mystery left out; ₱20.00 shared into the lines, ${HF} owed ₱675.00 more`)

  // ---- the owner, in the back office on a phone: the same number again ----
  await reader(owner)
  await owner.goto(BASE + '/merchant/stock/receive')
  await owner.click(tid('stock-receive'))
  const of = owner.locator(tid('receive-form'))
  await of.waitFor()
  await shoot(owner, of, `SUP=${HF};NO=dr ${tag};LINE=Fresh Milk ${tag}|2|pc|95|190;TOTAL=190`, `DELIVERY NOTE dr ${tag}`)
  await of.locator(tid('note-head')).waitFor()
  const dup = of.locator(tid('note-dup'))
  await dup.waitFor()
  ok((await dup.innerText()).includes(rk), 'the receipt it was taken in as: ' + await dup.innerText())
  await of.locator(tid('note-ok-toggle')).click()
  const ml = of.locator(tid('receive-line')).first()
  expect(await ml.locator(tid('receive-item')).inputValue(), String(milk.id), 'the milk remembered')
  expect(await ml.locator(tid('receive-qty')).inputValue(), '2', '2 盒')
  ok((await of.locator(tid('note-total-check')).innerText()).includes('和票据一样'), 'as the note says')
  await shot(owner, 'kn04-dup')
  await of.locator(tid('receive-post')).click()
  await of.locator(`${tid('receive-error')}:has-text("已经入过库")`).waitFor()
  await dup.locator(tid('note-dup-ok')).check()
  await of.locator(tid('receive-post')).click()
  await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).waitFor()
  const rk2 = (await owner.locator(tid('stock-notice')).innerText()).match(/RK-\d+/)[0]
  const d2 = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk2)
  expect(d2.total, 19000, 'the milk ₱190.00')
  ok(!!d2.dup_by, 'who said it is another note is kept')
  expect(await due(), owed + 67500 + 19000, `${HF} owed ₱190.00 more`)
  step(`${rk2}: “dr ${tag}” is DR-${tag} taken in already: stopped till the owner said it is another note; the milk remembered`)

  // ---- against an order (second batch, §8): read without one, its order due ----
  const eggItem = await book(EGG), milkItem = await book(MILK)
  const hfId = (await api(owner, 'GET', `${base}/stock/suppliers`)).body.suppliers.find(s => s.name === HF).id
  const dh = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: hfId, deliver_on: '2026-01-02', note: '', lines: [
    { stock_item_id: egg.id, unit_id: eggItem.units[0].id, unit_qty: 3 * M, price: 18000 },
    { stock_item_id: milk.id, unit_id: milkItem.units[0].id, unit_qty: 4 * M, price: 9500 }] }), 'the order')
  must(await api(owner, 'POST', `${base}/stock/orders/${dh.id}/send`, {}), 'the order sent')
  const owed3 = await due()
  rf = await receive()
  await shoot(cook, rf, `SUP=${HF};NO=DR3-${tag};LINE=${EGG}|3|盘|190|570;LINE=Straw ${tag}|1|pc|30|30;TOTAL=600`, `DELIVERY NOTE DR3-${tag}`)
  const ask = rf.locator(tid('note-order-ask'))
  await ask.waitFor()
  ok((await ask.innerText()).includes(dh.no), 'its order asked about: ' + await ask.innerText())
  await ask.locator(tid('note-order-yes')).click()
  await cook.locator(`${tid('receive-form')}[data-order="${dh.no}"]`).waitFor()
  const ol = rf.locator(`${tid('receive-line')}[data-order-line]`)
  expect(await ol.count(), 2, 'the order’s two lines')
  const oe = ol.nth(0), om = ol.nth(1)
  expect(await oe.locator(tid('receive-got')).innerText(), '3', 'the note’s 3 盘 filled in')
  ok((await oe.locator(tid('note-line')).innerText()).includes('点一下是不是 3 盘'), 'one counts them still')
  await oe.locator(tid('receive-price-pill')).waitFor()
  await om.locator(tid('note-missing')).waitFor()
  expect(await om.locator(tid('receive-got')).innerText(), '0', 'the milk not on the note: none came')
  await om.locator(tid('receive-short')).waitFor()
  const ox = rf.locator(tid('receive-line')).filter({ has: cook.locator(tid('note-look-extra')) })
  expect(await ox.count(), 1, 'the straws not on the order')
  await shot(cook, 'kn05-order')
  await rf.locator(tid('receive-next')).click()
  await rf.locator(`${tid('receive-error')}:has-text("还有 1 行要看")`).waitFor()
  await ox.locator(tid('note-skip')).click()
  await rf.locator(tid('note-skipped')).waitFor()
  await rf.locator(tid('receive-next')).click()
  await rf.locator(tid('receive-check')).waitFor()
  ok((await rf.locator(tid('receive-check-off')).innerText()).includes('2'), 'two lines off the order')
  await rf.locator(tid('receive-post')).click()
  await rf.locator(tid('receive-done')).waitFor()
  await rf.locator(tid('receive-done-ok')).click()
  await cook.locator(tid('work-stock-notice') + ':has-text("已入库")').waitFor()
  const rk3 = (await cook.locator(tid('work-stock-notice')).innerText()).match(/RK-\d+/)[0]
  const d3 = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk3)
  expect(d3.order_no, dh.no, 'taken in against the order')
  expect(d3.note_no, `DR3-${tag}`, 'the note’s number')
  const e3 = d3.lines.find(l => l.stock_item_id === egg.id), m3 = d3.lines.find(l => l.stock_item_id === milk.id)
  expect(e3.amount, 57000, 'the eggs at the note’s ₱570.00, not the order’s ₱540.00')
  expect(m3.short, 4000 * M, 'the milk: 4 盒 short')
  expect(d3.lines.length, 2, 'the straws not taken')
  expect(await due(), owed3 + 57000, `${HF} owed ₱570.00 more`)
  step(`${rk3} against ${dh.no}: the note’s 3 盘 at ₱570.00 (not ₱540.00), the milk not on it 4 盒 short, the straws not ordered left`)

  // ---- not a note: taken again ----
  await owner.click(tid('stock-receive'))
  await of.waitFor()
  await shoot(owner, of, 'NOT=1', 'A CAT')
  await of.locator(`${tid('note-fail')}:has-text("不像供应商的票据")`).waitFor()
  await of.locator(tid('note-shoot')).waitFor()
  step('a photo that is not a note: “请重拍”')
} catch (e) {
  console.error('FAILED:', e.message)
  for (const x of errors) console.error(x)
  await browser.close()
  process.exit(1)
}
if (errors.length) {
  console.error('page errors:'); for (const x of errors) console.error(x)
  await browser.close()
  process.exit(1)
}
await browser.close()
console.log('stock_notes ok')
})()
