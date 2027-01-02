// Shared by the browser tests.

// customerLogin is called right after pressing "checkout". A customer who is
// not logged in lands on the login page: this logs in with a fresh number (the
// code fills itself in when the API runs with OTP_DEV_ECHO=true) and waits for
// the checkout page. Someone already logged in goes straight to checkout.
// A delivery goes to a saved address; a customer who has none adds one, which
// is filled in here (address: { name, unit, at }). { pickup: true } chooses
// "pick up at the store" on the checkout page instead.
async function customerLogin(page, phone, address) {
  await page.waitForURL(u => u.pathname === '/account/login' || u.pathname.endsWith('/checkout'))
  if (new URL(page.url()).pathname === '/account/login') {
    await page.fill('[data-testid=login-phone]', phone || '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
    await page.check('[data-testid=login-agree]')
    await page.click('[data-testid=login-send]')
  }
  await page.waitForURL(u => u.pathname.endsWith('/checkout'))
  await page.waitForSelector('.co[data-ready]')
  if (address && address.pickup) {
    if (!(await page.locator('[data-testid=checkout-pickup]').count())) await page.click('[data-testid=service-pickup]')
    await page.waitForSelector('[data-testid=checkout-pickup]')
    return
  }
  // The form opens by itself where delivery is all the store offers; otherwise
  // "add a delivery address" on the page leads to it.
  const form = page.locator('[data-testid=address-form]'), empty = page.locator('[data-testid=checkout-address][data-empty]')
  if (await form.isVisible() || await empty.count()) {
    if (!(await form.isVisible())) await empty.click()
    await addAddress(page, address || {})
    await page.waitForSelector('.totals')
  }
  await pickZone(page)
}

// A store whose customers pick their delivery area by name asks for it on the
// checkout page: take the first one, unless one is chosen already.
async function pickZone(page) {
  const zone = page.locator('[data-testid=checkout-zone]')
  if (!(await zone.count()) || await zone.evaluate(el => el.selectedIndex > 0)) return
  await zone.selectOption({ index: 1 })
  await page.waitForSelector('[data-testid=delivery-fee]')
}

// addAddress fills the open "new address" form and saves it. at is "lat, lng"
// for the pin; without it the pin stays where the map opened. photo: true adds
// a (tiny) photo of the door. A new address opens on its map first
// (docs/ADDRESS_PICK_DESIGN.md Q1): the place is chosen, then the rest filled in.
const DOT = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
async function addAddress(page, { name = '李小红', unit = '12F', at, wechat, photo } = {}) {
  const tid = (id) => `[data-testid=${id}]`
  await page.waitForSelector(tid('address-form'))
  const street = page.locator(tid('af-street'))
  // on a wide screen the map stands over the form until the place is chosen
  await page.waitForSelector(['af-place', 'af-street', 'pin-confirm'].map(id => tid(id) + ':visible').join(', '))
  if (await street.count()) await street.fill('12 Paseo de Roxas')
  else if (at || !(await page.locator(tid('af-place') + ' b').count())) await pinAddress(page, at)
  await page.fill(tid('af-name'), name)
  await page.fill(tid('af-unit'), unit)
  if (wechat || photo) await openExtra(page)
  if (wechat) await page.fill(tid('af-wechat'), wechat)
  if (photo) {
    await page.setInputFiles(tid('af-photo') + ' input[type=file]', { name: 'door.png', mimeType: 'image/png', buffer: DOT })
    await page.waitForSelector(tid('af-photo-img'))
  }
  await page.click(tid('af-save'))
  await page.waitForSelector(tid('address-form'), { state: 'detached' })
}

// openExtra unfolds "配送补充" (rider note, door photo, other contacts, default) on the form.
async function openExtra(page) {
  const head = page.locator('[data-testid=af-extra]')
  if ((await head.getAttribute('aria-expanded')) !== 'true') await head.click()
  await page.waitForSelector('[data-testid=af-note]')
}

// pinAddress chooses the place of the address on the form's map: the map a
// new address opens on, or the one "收货地址" opens. at is "lat, lng"; without
// it what the map chose by itself is kept.
async function pinAddress(page, at) {
  const tid = (id) => `[data-testid=${id}]`
  await page.waitForSelector(`${tid('af-place')}:visible, ${tid('pin-confirm')}:visible`)
  // beside the form on a wide screen, over it on a phone
  if (!(await page.locator(tid('pin-confirm')).isVisible())) await page.click(tid('af-place'))
  if (at) {
    await page.fill(tid('pin-search'), at)
    await page.click(`${tid('pin-results')} ${tid('pin-place')}:has-text("${at}")`)
  }
  await page.click(tid('pin-confirm') + ':not([disabled])')
  await page.waitForSelector(tid('af-place') + ' b')
}

// openAddressMap goes from the store page (with something in the cart) to the
// map of a new delivery address at checkout, logging in on the way. The store
// page itself has no "do you deliver to me" box: the address is chosen here.
async function openAddressMap(page) {
  const tid = (id) => `[data-testid=${id}]`
  await page.click('.bottombar .btn.primary')
  await page.waitForURL(u => u.pathname === '/account/login' || u.pathname.endsWith('/checkout'))
  if (new URL(page.url()).pathname === '/account/login') {
    await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
    await page.check(tid('login-agree'))
    await page.click(tid('login-send'))
  }
  await page.waitForSelector('.co[data-ready]')
  const form = page.locator(tid('address-form')), empty = page.locator(`${tid('checkout-address')}[data-empty]`)
  if (!(await form.isVisible())) {
    if (!(await empty.count())) await page.click(tid('service-delivery'))
    await empty.click()
  }
  await form.waitFor()
  if (!(await page.locator(tid('pin-confirm')).isVisible())) await page.click(tid('af-place'))
  await page.waitForSelector(tid('picker'))
}

// toPlaza goes from the mall's home to the plaza with the bottom tab (a phone),
// whose bar has the channels 动态 · 二手闲置 · 求职招聘. A plaza with no city
// open there first asks for a city: that is closed again, the bar is there either way.
async function toPlaza(page) {
  await page.click('[data-testid=tab-plaza]')
  await page.waitForURL(u => u.pathname === '/plaza')
  await page.waitForSelector('[data-testid=plaza][data-city], [data-testid=plaza-cities]')
  const close = page.locator('[data-testid=cities-close]')
  if (await close.isVisible()) await close.click()
  await page.waitForSelector('[data-testid=plaza-channels]')
}

// deskOrderId is the store's id of an order a customer's page shows: the
// customer knows it only by its order number (docs/ORDER_NO_DESIGN.md §5.2),
// the desk finds it with that. mine is the customer's order (branch_id, order_no).
async function deskOrderId(desk, base, mine) {
  const r = await desk.request.get(`${base}/api/v1/merchant/branches/${mine.branch_id}/order-lookup?q=${mine.order_no}`,
    { headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' } })
  const hit = r.ok() ? (await r.json()).orders?.[0] : null
  if (!hit) throw new Error(`the desk does not find order ${mine.order_no}: ${r.status()} ${await r.text()}`)
  return hit.id
}

// checkTicket is the rider at the counter (docs/RIDER_VERIFY_DESIGN.md §2):
// on the open delivery's page they type the last 3 digits of the order
// number on the bag's ticket, and are on their way: nothing more to press.
// no is that order number, in any form ("20261218 123104 583919" from a
// customer's page will do).
async function checkTicket(rider, no) {
  const box = rider.locator('[data-testid=hc-task] [data-testid=hc-input]')
  await box.waitFor()
  await box.fill(String(no).replace(/\D/g, '').slice(-3))
  await rider.waitForSelector('[data-act=arrive]')
}

// customerOrderNo is the order number on a customer's order page.
async function customerOrderNo(cust) {
  return ((await cust.locator('[data-testid=order-id]').first().textContent()) || '').replace(/\D/g, '')
}

// checkSheet is the desk's sheet of 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md
// §6.1, 图 05): "交给骑手" or "派单并出发" opens it; every bag's 3 digits are
// typed, each row checked at once, then the button. orders: { id, order_no }.
async function checkSheet(page, orders) {
  const sheet = page.locator('[data-testid=hc-sheet]')
  await sheet.waitFor()
  for (const o of orders) {
    await sheet.locator(`[data-hc-row="${o.id}"] [data-testid=hc-input]`).fill(String(o.order_no).slice(-3))
    await sheet.locator(`[data-hc-row="${o.id}"][data-state=ok]`).waitFor()
  }
  await sheet.locator('[data-testid=hc-sheet-go]').click()
  await sheet.waitFor({ state: 'detached' })
}

// The pages people browse allow about 120 reads a minute from one address
// (internal/httpapi, mallLimit), and in CI every script of a group reads from
// the same one, one after another: the scripts before can use the minute up,
// and a list or a map turned away with 429 stays as it was. A read of the
// homes, the mall or the directory turned away waits a little and goes
// again, as a person would try again; nothing else is touched (sign-ins:
// patient-login.cjs). The directory's too: homes-feed.cjs lists an entry,
// and its categories turned away left the form's first select empty (#822).
const READS = u => /^\/api\/v1\/(homes|mall|yp)\//.test(u.pathname)

async function patientReads(ctx) {
  await ctx.route(READS, async route => {
    // a read still on its way when the page or the browser closes is dropped;
    // one the server never answered fails as it would have
    try {
      if (route.request().method() !== 'GET') return await route.fallback()
      for (let i = 0; ; i++) {
        const res = await route.fetch()
        if (res.status() !== 429 || i >= 20) return await route.fulfill({ response: res })
        await new Promise(r => setTimeout(r, 3000))
      }
    } catch {
      await route.abort().catch(() => null)
    }
  })
  return ctx
}

// pickRider gives the order open on the desk to a rider: 更多 › 指派骑手 (or 更换骑手), then the name in the dialog
// (docs/ORDER_ACTIONS_DESIGN.md §1). The entry comes once the order is packed.
async function pickRider(desk, username) {
  await desk.locator('[data-testid=assign-rider]').waitFor({ state: 'attached' })
  await desk.click('[data-testid=detail-more]')
  await desk.click('[data-testid=assign-rider]')
  await desk.click(`[data-testid=rider-list] [data-rider=${username}]`)
}

// deskTab picks a filter over a list of conversations (DeskTabs.vue: customer
// messages, customer groups, rider chats). The row shows the tabs it has room
// for; the rest are under the button at its end (desk-tabs-more), each as
// "<testid>-more". Which ones fit changes as their numbers come and go, so it
// looks each time, and waits for the tab to be the chosen one (it then always
// shows in the row).
async function deskTab(page, testid, timeout = 30000) {
  const tab = page.locator(`[data-testid="${testid}"]`)
  await tab.waitFor({ state: 'attached', timeout })
  const end = Date.now() + timeout
  for (;;) {
    try {
      if (await tab.isVisible()) await tab.click({ timeout: 3000 })
      else {
        const item = page.locator(`[data-testid="${testid}-more"]`)
        if (!(await item.isVisible())) await page.click('[data-testid=desk-tabs-more]', { timeout: 3000 })
        await item.click({ timeout: 3000 })
      }
      await page.waitForSelector(`[data-testid="${testid}"][aria-selected=true]`, { timeout: 3000 })
      return
    } catch (e) {
      if (Date.now() > end) throw e
      await page.keyboard.press('Escape').catch(() => null) // a menu left open covers the row
    }
  }
}

// The kitchen screen turns pages instead of scrolling (docs/KITCHEN_SCREEN_DESIGN.md KS17): before tapping
// something on a ticket, turn to the page the ticket is on. ticket: a locator of [data-testid=ks-ticket].
async function ksTurnTo(page, ticket, timeout = 30000) {
  await ticket.first().waitFor({ timeout })
  const until = Date.now() + timeout
  for (;;) {
    const want = await ticket.first().getAttribute('data-page'), now = await page.locator('.ks-board').getAttribute('data-page')
    if (want !== null && want === now) return
    if (Date.now() > until) throw new Error(`the kitchen screen: page ${want} never came (on ${now})`)
    if (want === null) { await page.waitForTimeout(200); continue }
    await page.click(Number(want) > Number(now) ? '[data-testid=ks-next]' : '[data-testid=ks-prev]')
    await page.waitForTimeout(400) // the board slides over
  }
}

// "返回" over the page of one thing on a computer (docs/POST_PAGE_DESIGN.md §9,
// §10). The page shows a list with card in it; link (card itself when not
// given) opens its page, which starts at its top with 返回 at the left over
// what it shows (over); do: what one does there. 返回 leads to the list as it
// was left: the same one, at the same place. Opened by a link there is no list
// behind it: to the channel, home.
async function backKept(page, { card, link = card, over, home, do: act, shot }) {
  const must = (ok, what) => { if (!ok) throw new Error(what) }
  const back = page.locator('[data-testid=page-back]')
  await card.waitFor()
  const list = new URL(page.url()).pathname
  await card.evaluate(e => { e.__kept = true; e.closest('.pzf').style.minHeight = '3000px'; window.scrollTo(0, 60) })
  await link.scrollIntoViewIfNeeded() // a click would, and where the list is then is where it comes back to
  const y = await page.evaluate(() => scrollY)
  must(y > 0, 'the list is scrolled')
  await link.click()
  await page.waitForURL(u => u.pathname !== list)
  await back.waitFor()
  const first = page.locator(`[data-testid=${over}]`).first()
  await first.waitFor()
  must(await page.evaluate(() => scrollY) === 0, 'the page starts at its top')
  const [b, f] = [await back.boundingBox(), await first.boundingBox()]
  must(Math.abs(b.x - f.x) < 2 && b.y + b.height <= f.y, `返回 is at the left, over the page: ${JSON.stringify([b, f])}`)
  if (shot) await shot()
  const at = page.url()
  if (act) await act()
  await back.click()
  await page.waitForURL(u => u.pathname === list)
  await card.waitFor()
  must(await card.evaluate(e => e.__kept === true), 'the same list, not one read again')
  await page.waitForFunction(v => scrollY === v, y, { timeout: 5000 }).catch(async () => {
    throw new Error(`the list is where it was: ${y}, not ${await page.evaluate(() => JSON.stringify([scrollY, document.documentElement.scrollHeight, history.state]))}`)
  })
  if (!home) return
  await page.goto('about:blank')
  await page.goto(at)
  await back.waitFor()
  await page.evaluate(() => history.replaceState({ ...history.state, back: null }, ''))
  await back.click()
  await page.waitForURL(u => u.pathname === home)
}

module.exports = { backKept, ksTurnTo, deskTab, pickRider, customerLogin, addAddress, pinAddress, openExtra, pickZone, openAddressMap, toPlaza, deskOrderId, checkTicket, customerOrderNo, checkSheet, patientReads }
