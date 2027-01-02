// How wide the customer's pages are on a computer (docs/PAGE_WIDTH.md): the
// red bar on top and what is under it have the same two edges on every page,
// 1680 apart at 2560, the window less 48 a side at 1707, 1192 at 1440, the
// window less 20 a side at 1024; nothing wide stands out of them, and no page
// scrolls sideways there, on an iPad held upright or on a phone. Going from
// one page to another the bar stays where it is. One customer, every page in
// five tabs at once, each opened once, made narrower, and opened again on a
// phone: about a minute.
// A new kind of page (a frame of its own) goes into PAGES.
// Usage: BASE_URL=http://localhost:8080 node e2e/pagewidth.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = [], wrong = []
const tid = (id) => `[data-testid=${id}]`
const step = (s) => console.log('✓ ' + s)

// the page, and the box whose inside has to be as wide as the bar's
const ME = '.cframe', PLAZA = '.pz-pc, .pzp-pc'
const PAGES = [
  ['/', '.mbody'], ['/mall/ph/makati', ME], ['/mall/s/makati', '.shop-cols'], ['/services', '.mbody'], ['/ship', '.ship .body, .pc .body'], ['/mall/s/salon', '.shop-cols'], ['/mall/s/salon/book', ME],
  ['/orders', ME], ['/me', ME], ['/me/profile', ME], ['/me/addresses', ME], ['/me/favorites', ME], ['/me/coupons', ME],
  ['/me/support', ME], ['/me/help', ME], ['/me/level', ME], ['/mall/s/makati/offers', ME],
  ['/messages', '.mlx-body'],
  ['/plaza', PLAZA], ['/plaza/following', PLAZA], ['/events', PLAZA], ['/news', PLAZA], ['/market', PLAZA],
  ['/homes', PLAZA], ['/homes/wanted', PLAZA], ['/jobs', PLAZA], ['/directory', PLAZA],
  ['/news/ph', PLAZA], ['/market/ph/makati', PLAZA], ['/jobs/ph/makati', PLAZA],
  ['/me/listings', PLAZA], ['/me/events', PLAZA], ['/me/homes', PLAZA], ['/me/community', PLAZA], ['/me/directory', PLAZA],
  ['/rates', '.xr-cols'],
]
const SIZES = [[2560, 1300], [1707, 900], [1440, 900], [1024, 768], [820, 1180], [390, 844]]
// bar: the scrollbar's room. From 1600 up the page is the window less 96
// (100vw); a newer browser leaves the scrollbar's room out of 100vw
const inside = (w, bar) => w >= 1600 ? [Math.min(1680, w - 96), Math.min(1680, w - bar - 96)] : [Math.min(1192, w - bar - 40)]

// ---- what a page looks like at this size, read in the page ----
const look = (frame) => {
  const content = (sel) => {
    const el = [...document.querySelectorAll(sel)].find(x => x.getClientRects().length)
    if (!el) return null
    const r = el.getBoundingClientRect(), s = getComputedStyle(el)
    return { l: r.left + parseFloat(s.paddingLeft), r: r.right - parseFloat(s.paddingRight) }
  }
  const root = document.documentElement, wide = root.getBoundingClientRect().width
  const bar = content('.cnav-in, .mtop-in'), at = content(frame)
  const out = []
  if (bar) {
    const clipped = (el) => { for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) { const s = getComputedStyle(p); if (s.overflowX !== 'visible' || s.position === 'fixed') return true } return false }
    for (const el of document.querySelectorAll('#app *')) {
      const r = el.getBoundingClientRect()
      if (r.width < 200 || r.height < 8 || r.width >= wide - 2 || (r.left >= bar.l - 2 && r.right <= bar.r + 2)) continue
      const s = getComputedStyle(el)
      if (s.position === 'fixed' || s.visibility === 'hidden' || clipped(el)) continue
      const in2 = { l: r.left + parseFloat(s.paddingLeft), r: r.right - parseFloat(s.paddingRight) }
      // a box with the page's own room at its sides: what it holds is looked at by itself
      if (in2.l >= bar.l - 2 && in2.r <= bar.r + 2) continue
      out.push(`${el.tagName.toLowerCase()}.${String(el.className.baseVal ?? el.className).split(' ')[0]} ${Math.round(r.left)}–${Math.round(r.right)}`)
      if (out.length > 2) break
    }
  }
  return { bar, at, out, gone: innerWidth - wide, over: root.scrollWidth - root.clientWidth }
}

// ---- a customer, signed in once ----
const ctx = await browser.newContext({ viewport: { width: 2560, height: 1300 }, locale: 'zh-CN', deviceScaleFactor: 1 })
const first = await ctx.newPage()
// an order of theirs, a dish to add to it, and one more in the cart: the
// order's page, the page that adds to it and the checkout have something to show
await first.setViewportSize({ width: 390, height: 844 })
const add = async (name) => { await first.waitForSelector('.item'); await first.click(`.item:has-text("${name}") .stepper button.fill`) }
await first.goto(BASE + '/mall/s/makati')
await add('冰柠檬茶')
await add('冰柠檬茶')
await add('瓶装水')
await first.click('.bottombar .btn.primary')
await customerLogin(first, null, { name: '林小姐' })
await first.waitForSelector('.totals')
await first.locator('.bottombar .btn.primary').click()
await first.waitForURL('**/o/**')
const order = new URL(first.url()).pathname
await first.click(tid('act-addon'))
await first.waitForSelector(tid('addon-banner'))
await add('瓶装水')
await first.click('.bottombar .btn.primary')
await first.waitForURL('**/append')
await first.goto(BASE + '/mall/s/makati')
await add('冰柠檬茶')
await first.click('.bottombar .btn.primary')
await first.waitForURL('**/checkout')
const { handle } = await (await ctx.request.get(BASE + '/api/v1/customer/community')).json()
await first.close()
const person = `/u/${handle}`
PAGES.push([person, '.ph-wrap'], [order, ME], [order + '/append', '.ac-body'], ['/mall/s/makati/checkout', '.co-body'])
// kept to be looked at: what is beside what is not measured
const LOOK = new Set(['/', '/me', '/mall/s/makati', '/messages', '/rates', person, order, order + '/append', '/mall/s/makati/checkout'])

const left = [...PAGES], bars = {}
async function tab() {
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  for (let job; (job = left.shift());) {
    const [path, frame] = job
    await page.setViewportSize({ width: SIZES[0][0], height: SIZES[0][1] })
    const settle = () => page.waitForLoadState('networkidle', { timeout: 2000 }).catch(() => {})
    await page.goto(BASE + path)
    await page.waitForSelector(frame, { timeout: 15000 }).catch(() => {})
    await settle()
    for (const [width, height] of SIZES) {
      await page.setViewportSize({ width, height })
      // a phone opens the page as a phone: some choose what they draw as they open
      if (width < 768) { await page.reload(); await page.waitForSelector('#app > *'); await settle() }
      await page.waitForTimeout(150)
      let v = await page.evaluate(look, frame)
      // the page lays itself out again for the new width: looked at again before it counts
      for (let i = 0; i < 8 && (v.over > 1 || v.out.length); i++) { await page.waitForTimeout(250); v = await page.evaluate(look, frame) }
      const say = (s) => wrong.push(`${path} at ${width}: ${s}`)
      if (LOOK.has(path) && width !== 1024) await page.screenshot({ path: `${SHOTS}/pagewidth-${path.replace(order, 'order').replace(person, 'person').replace(/\W+/g, '-')}-${width}.png` })
      if (v.over > 1) say(`the page scrolls sideways by ${v.over}`)
      if (width < 1024) continue
      const want = inside(width, v.gone)
      if (!v.at) { say(`no ${frame} on the page`); continue }
      // a store's page has no bar of ours: its own box is measured
      const bar = v.bar ?? v.at
      if (!want.some(x => Math.abs(bar.r - bar.l - x) <= 1.5)) say(`the bar is ${Math.round(bar.r - bar.l)} wide, not ${want.join(' or ')}`)
      if (Math.abs(v.at.l - bar.l) > 1.5 || Math.abs(v.at.r - bar.r) > 1.5) say(`${frame} is ${Math.round(v.at.l)}–${Math.round(v.at.r)}, the bar ${Math.round(bar.l)}–${Math.round(bar.r)}`)
      for (const o of v.out) say(`${o} stands out of the bar (${Math.round(bar.l)}–${Math.round(bar.r)})`)
      if (v.bar) (bars[width] ??= new Set()).add(Math.round(bar.l))
    }
  }
}
await Promise.all([tab(), tab(), tab(), tab(), tab()])
for (const [w, at] of Object.entries(bars)) if (Math.max(...at) - Math.min(...at) > 1) wrong.push(`at ${w} the bar starts at ${[...at].join(', ')}: it jumps from page to page`)
if (wrong.length) throw new Error(`docs/PAGE_WIDTH.md:\n  ${wrong.join('\n  ')}`)
if (errors.length) throw new Error(errors.join('\n'))
step(`${PAGES.length} pages have the bar's two edges at 2560, 1707, 1440 and 1024, the bar in one place, and nothing scrolls sideways at 820 and 390 either`)

await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
