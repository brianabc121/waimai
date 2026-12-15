// Review 5b80f72, batch 1 (order amounts), the pages (PR 下), in a real
// browser. The owner of the demo store:
//  - 商品营销: a limit of 5 a customer per order and a second-one at 30% off
//    are written and left as drafts; opened again with 编辑 each shows its own
//    number (F03-2: the limit showed 2 and the deal 50, and saving the name
//    alone made them so);
//  - 外卖下单, pickup: a round-off of ₱3 typed under 其他 and applied is still
//    ₱3 under 其他 when the sheet is opened again (F01-3: it came back as the
//    first round-off offered);
//  - 平台下单: "20,5" typed as the store's discount is told so and nothing is
//    priced (F02-5: it was sent as nothing and the order priced without it);
//    "20.5" prices it.
// Nothing is published or placed: the demo data stays as it was (the drafts
// are ended).
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b1f.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  const tid = s => `[data-testid="${s}"]`
  const step = s => console.log('✓ ' + s)
  const shot = name => page.screenshot({ path: `${SHOTS}/${name}.png` })
  const ok = (cond, what) => { if (!cond) throw new Error(what) }
  const money = s => Number(s.replace(/[^0-9.]/g, ''))

  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', 'owner1')
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await page.waitForTimeout(10000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))

  // ---- 商品营销: 编辑 shows each promotion's own number ----
  await page.goto(BASE + '/merchant/item-promos')
  await page.waitForSelector(tid('promo-new'))
  const stamp = Date.now() % 100000
  async function draft(name, kind, box, value) {
    await page.click(tid('promo-new'))
    await page.waitForSelector(tid('promo-kind'))
    await page.fill('.sheet input[required]', name)
    await page.selectOption(tid('promo-kind'), kind)
    await page.fill(tid(box), String(value))
    await page.waitForSelector(`${tid('dish-pick')} label.check`)
    await page.locator(`${tid('dish-pick')} label.check`, { hasText: '盐酥鸡' }).first().locator('input').check()
    await page.click('.sheet .btn.primary')
    await page.waitForSelector('.sheet', { state: 'detached' })
    return page.locator('tbody tr', { hasText: name })
  }
  const limit = await draft(`限购五件${stamp}`, 'dish_limit_order', 'limit-n', 5)
  const second = await draft(`第二件七折${stamp}`, 'dish_second', 'dish-second', 30)
  const edit = async row => { await row.locator('button.op.red', { hasText: '编辑' }).click(); await page.waitForSelector(tid('promo-kind')) }
  // the form last held the second-one deal: the limit opened after it is still 5
  await edit(limit)
  ok(await page.inputValue(tid('limit-n')) === '5', `the limit opened for editing reads ${await page.inputValue(tid('limit-n'))}, not 5`)
  await shot('b1f-01-limit-5')
  await page.fill('.sheet input[required]', `限购五件${stamp}改`)
  await page.click('.sheet .btn.primary')
  await page.waitForSelector('.sheet', { state: 'detached' })
  const renamed = page.locator('tbody tr', { hasText: `限购五件${stamp}改` })
  await renamed.waitFor()
  ok((await renamed.innerText()).includes('每单限购 5 件'), 'the name saved alone left the limit at 5: ' + await renamed.innerText())
  // and the other way round: the deal opened after the limit is still 30
  await edit(second)
  ok(await page.inputValue(tid('dish-second')) === '30', `the second-one deal opened for editing reads ${await page.inputValue(tid('dish-second'))}, not 30`)
  // changing the kind by hand still gives the new kind its usual number
  await page.selectOption(tid('promo-kind'), 'dish_limit_order')
  ok(await page.inputValue(tid('limit-n')) === '2', 'a kind chosen by hand starts from its own number')
  await page.click('.sheet .btn:not(.primary)')
  await page.waitForSelector('.sheet', { state: 'detached' })
  for (const row of [renamed, second]) {
    await row.locator('button.op.bad').click()
    await row.locator('button.op.bad').waitFor({ state: 'detached' })
  }
  step('商品营销: 限购 5 件、第二件 7 折 点“编辑”各显示自己的数, 只改名称保存后还是限购 5 件')

  // ---- 外卖下单 (自取): a round-off typed under 其他 comes back as typed ----
  await page.goto(BASE + '/merchant/order/delivery')
  await page.waitForSelector(tid('manual-order'))
  await page.click(tid('mo-pickup'))
  await page.fill(tid('mo-pick'), 'b1')
  await page.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
  // the total read once the store has priced it: before that the page shows
  // its own sum, without a promotion running now (夜宵九折 from 22:00)
  const priced = page.waitForResponse(r => r.url().includes('/staff-quotes') && r.request().method() === 'POST')
  await page.press(tid('mo-pick'), 'Enter')
  const quoted = (await (await priced).json()).totals.total / 100
  await page.waitForFunction(v => Math.abs(Number((document.querySelector('[data-testid=mo-total]')?.textContent || '').replace(/[^0-9.]/g, '')) - v) < 0.005, quoted)
  const before = money(await page.locator(tid('mo-total')).innerText())
  await page.click(tid('mo-adj'))
  await page.waitForSelector(tid('adj-sheet'))
  await page.click(tid('adj-mode-round'))
  await page.locator(tid('adj-round')).first().waitFor()
  await page.click(tid('adj-round-other'))
  await page.fill(tid('adj-round-input'), '3')
  await page.waitForSelector(`${tid('adj-apply')}:not([disabled])`)
  await page.click(tid('adj-apply'))
  await page.waitForSelector(tid('adj-sheet'), { state: 'detached' })
  await page.waitForFunction(v => Math.abs(Number((document.querySelector('[data-testid=mo-total]')?.textContent || '').replace(/[^0-9.]/g, '')) - v) < 0.005, before - 3)
  // opened again: still ₱3 under 其他, and still ₱3 after the sheet has priced it
  await page.click(tid('mo-adj'))
  await page.waitForSelector(tid('adj-sheet'))
  await page.waitForSelector(`${tid('adj-apply')}:not([disabled])`)
  await page.waitForSelector(tid('adj-round-input'))
  ok(await page.inputValue(tid('adj-round-input')) === '3', `the round-off typed came back as ${await page.inputValue(tid('adj-round-input'))}`)
  await shot('b1f-02-round-kept')
  await page.click(tid('adj-apply'))
  await page.waitForSelector(tid('adj-sheet'), { state: 'detached' })
  await page.waitForTimeout(600)
  const after = money(await page.locator(tid('mo-total')).innerText())
  ok(Math.abs(after - (before - 3)) < 0.005, `the total after confirming again is ${after}, not ${before} − 3`)
  step(`外卖下单 自取: 抹零“其他”填 3, 再打开还是 3, 应付 ${before} → ${after}`)

  // ---- 平台下单: an amount that is not a number is told so ----
  await page.goto(BASE + '/merchant/settings')
  const card = page.locator(tid('platforms-card'))
  await card.waitFor()
  const on = card.locator(tid('pf-on-Grab'))
  if (!(await on.isChecked())) {
    await on.check()
    await card.locator(tid('pf-markup-Grab')).fill('20')
    await card.locator(tid('pf-commission-Grab')).fill('25')
    await card.locator(tid('pf-save')).click()
    await card.locator('.banner.ok').waitFor()
  }
  await page.goto(BASE + '/merchant/order/platform')
  await page.locator(tid('po-platform') + '[data-platform=Grab]').click()
  await page.fill(tid('po-no'), 'GF-' + String(Date.now()).slice(-6))
  await page.fill(tid('po-dish'), 'b1')
  await page.locator(tid('po-hits')).waitFor()
  await page.press(tid('po-dish'), 'Enter')
  if (await page.locator(tid('po-spec')).isVisible().catch(() => false)) await page.click(tid('po-spec-add'))
  await page.waitForFunction(() => /\d/.test(document.querySelector('[data-testid=po-total]')?.textContent || ''))
  const total = money(await page.locator(tid('po-total')).innerText())
  await page.fill(tid('po-merchant'), '20,5')
  await page.locator(`${tid('po-quote-error')}:has-text("金额只能填数字")`).waitFor()
  ok((await page.locator(tid('po-unit')).first().innerText()).trim() === '—', 'nothing is priced while an amount is not a number')
  await page.click(tid('po-confirm'))
  await page.locator(`${tid('po-error')}:has-text("金额只能填数字")`).waitFor()
  await shot('b1f-03-not-an-amount')
  await page.fill(tid('po-merchant'), '20.5')
  await page.waitForFunction(v => Math.abs(Number((document.querySelector('[data-testid=po-total]')?.textContent || '').replace(/[^0-9.]/g, '')) - v) < 0.005, total - 20.5)
  step(`平台下单: 商家优惠填“20,5”提示金额只能填数字、不算价也不能确认; 改成 20.5 后顾客实付 ${total} → ${total - 20.5}`)

  if (errors.length) throw new Error(errors.join('\n'))
  console.log('review b1f e2e passed')
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}
})()
