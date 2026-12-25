// The second to fourth gates of a store template (docs/STORE_THEME_DESIGN.md
// §8.4): each template drawn in a real browser on the test stores
// (src/themes/fixtures) on a phone, a tablet and a computer in each of its
// colour schemes, with no database (scripts/theme-lab.mjs); its quality
// scores (Lighthouse); a screenshot of each, compared with an earlier run's;
// and a report of it all.
//
//   npm run build && node scripts/theme-render.mjs            every template
//   node scripts/theme-render.mjs gallery classic             these
//   … --quick              the standard and the empty store, on a phone, each template's first scheme
//   … --quick-only a,b     only these quickly, the others in full
//   … --only T01,T12       these test stores
//   … --no-lighthouse      without the quality scores (they take a minute a template)
//   … --base <dir>         compare the screenshots with an earlier report's (a copy of its folder elsewhere)
//   … --since <git ref>    the first gate's MB14 (versions) against the templates there
//   … --out <dir>          where the report goes (theme-report/)
//
// It writes <out>/theme-report.json, <out>/report.html and the screenshots,
// and fails when a rule that must pass does not (MB3–MB6, MB8–MB11).
// `make theme-check` runs it after the first gate (scripts/theme-check.mjs).
import { execFileSync } from 'node:child_process'
import { existsSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { join, resolve, dirname } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { FIXTURES, T01_ADD } from '../src/themes/fixtures/stores.mjs'
import { checkTheme, THEMES_DIR } from './theme-check.mjs'
import { labSlug, manifest, startLab, themeKeys } from './theme-lab.mjs'
import { money } from '../src/moneyFmt.ts'

const here = dirname(fileURLToPath(import.meta.url))

export const DEVICES = {
  phone: { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true },
  tablet: { viewport: { width: 820, height: 1180 }, isMobile: true, hasTouch: true },
  desktop: { viewport: { width: 1440, height: 900 }, isMobile: false, hasTouch: false },
}
// MB9's bars (§8.2), and how far a score may fall below the classic one's
const BARS = { perf: 60, a11y: 90, bp: 90, lcp: 2500, cls: 0.1, below: 10 }
// the networks Lighthouse plays: a phone on 4G with a mid-range phone's speed
// (75 ms, 9 Mbps, a quarter of this computer), a computer on broadband
const PHONE_NET = { rttMs: 75, throughputKbps: 9000, cpuSlowdownMultiplier: 4, requestLatencyMs: 0, downloadThroughputKbps: 0, uploadThroughputKbps: 0 }
const DESKTOP_NET = { rttMs: 40, throughputKbps: 10240, cpuSlowdownMultiplier: 1, requestLatencyMs: 0, downloadThroughputKbps: 0, uploadThroughputKbps: 0 }
// how long a store may take to show on the lab before it counts as broken
const READY_MS = 10000

// ---- the browser ----

async function playwright() {
  let pw
  try { pw = await import('playwright') } catch {
    // CI and the e2e put it at the repository's root; NODE_PATH finds one installed for all
    const req = createRequire(resolve(here, '../../package.json'))
    let at
    try { at = req.resolve('playwright') } catch {
      throw new Error('the browser checks need Playwright: npm install --no-save playwright@1.63.0 && npx playwright install chromium (at the repository\'s root, as CI does)')
    }
    pw = await import(pathToFileURL(at).href)
  }
  return pw.chromium ? pw : pw.default
}

// Lighthouse, downloaded once into a folder of its own when not there
async function lighthouse() {
  try { return (await import('lighthouse')).default } catch { /* not installed */ }
  const dir = join(tmpdir(), 'hm-theme-lighthouse')
  const entry = join(dir, 'node_modules', 'lighthouse', 'core', 'index.js')
  if (!existsSync(entry)) {
    mkdirSync(dir, { recursive: true })
    execFileSync('npm', ['install', '--prefix', dir, '--no-save', '--no-package-lock', '--no-audit', '--no-fund', 'lighthouse@13.9.1'], { stdio: 'ignore' })
  }
  return (await import(pathToFileURL(entry).href)).default
}

// ---- one page ----

const pageUrl = (lab, f, key, preset, blocks = false) => {
  const q = new URLSearchParams({ lang: f.lang ?? 'zh' })
  if (f.query) for (const [k, v] of new URLSearchParams(f.query)) q.set(k, v)
  // a tablet on a table: the owner's preview of the ipad channel (a table of two, nothing sent)
  if (f.channel === 'ipad') { q.set('channel', 'ipad'); return `${lab.url}/t/preview/${encodeURIComponent(labSlug(f.id, key, preset, blocks))}?${q}` }
  return `${lab.url}${f.channel === 'qr' ? '/t/' : '/mall/s/'}${encodeURIComponent(labSlug(f.id, key, preset, blocks))}?${q}`
}

// what the page shows, read in the browser; W is the screen's width (a phone
// zooms out over a page wider than it, which makes innerWidth grow)
function readPage(W) {
  const vis = el => { const r = el.getBoundingClientRect(); const s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none' }
  const scrolls = el => { for (let p = el.parentElement; p; p = p.parentElement) if (/auto|scroll/.test(getComputedStyle(p).overflowX) && p.scrollWidth > p.clientWidth) return true; return false }
  const items = [...document.querySelectorAll('[data-hm="item"]')]
  const shown = items.filter(vis)
  const out = {
    dir: document.documentElement.dir || getComputedStyle(document.documentElement).direction,
    overflow: document.documentElement.scrollWidth - W,
    // anything drawn past the screen's sides that nothing scrolls or clips
    // (a page whose body hides what overflows cuts it off instead)
    past: (() => {
      const out = []
      for (const el of document.body.querySelectorAll('*')) {
        const r = el.getBoundingClientRect()
        if (r.width === 0 || r.height === 0 || (r.left >= -1 && r.right <= W + 1)) continue
        let held = false
        for (let p = el.parentElement; p && p !== document.body && p !== document.documentElement; p = p.parentElement) {
          const s = getComputedStyle(p)
          if (s.overflowX !== 'visible' || s.position === 'fixed') { const pr = p.getBoundingClientRect(); if (pr.left >= -1 && pr.right <= W + 1) { held = true; break } }
        }
        const st = getComputedStyle(el)
        if (held || st.visibility === 'hidden' || el.classList.contains('hm-skip')) continue
        out.push(`${el.tagName.toLowerCase()}${el.className && typeof el.className === 'string' ? '.' + el.className.trim().split(/\s+/)[0] : ''} (${Math.round(r.left)}–${Math.round(r.right)})`)
        if (out.length >= 3) break
      }
      return out
    })(),
    h1: [...document.querySelectorAll('h1')].filter(vis).map(h => h.textContent.trim()),
    items: items.length, shownItems: shown.length,
    cats: document.querySelectorAll('[data-hm="cat"]').length, adds: document.querySelectorAll('[data-hm="add"]').length,
    cart: document.querySelectorAll('[data-hm="cart"]').length,
    lang: !!document.querySelector('[data-testid="lang-btn"]'),
    skip: !!document.querySelector('.hm-skip'), bill: !!document.querySelector('[data-hm="bill"]'),
    state: [...document.querySelectorAll('[data-testid="store-state"],[data-testid="store-soon"],[data-testid="try-mode"]')].filter(vis).map(e => e.textContent.trim()),
    // goods the page draws out of the screen's sides or cut inside their card
    // (not those in a row that scrolls sideways)
    outside: shown.filter(el => { const r = el.getBoundingClientRect(); return (r.left < -1 || r.right > W + 1) && !scrolls(el) }).map(el => el.dataset.id).slice(0, 5),
    clipped: shown.filter(el => el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).overflowX !== 'auto').map(el => el.dataset.id).slice(0, 5),
    noAlt: [...document.querySelectorAll('img')].filter(i => !i.hasAttribute('alt')).map(i => i.getAttribute('src')).slice(0, 5),
    // the add buttons too small to tap (24×24, 40×40 suggested)
    small: [...document.querySelectorAll('[data-hm="add"]')].filter(vis).map(el => el.getBoundingClientRect()).filter(r => r.width < 24 || r.height < 24).length,
    smallish: [...document.querySelectorAll('[data-hm="add"]')].filter(vis).map(el => el.getBoundingClientRect()).filter(r => r.width < 40 || r.height < 40).length,
    // the prices the goods show, by item
    prices: Object.fromEntries(shown.slice(0, 40).map(el => [el.dataset.id, el.textContent.replace(/\s+/g, '')])),
    soldOut: Object.fromEntries(items.map(el => [el.dataset.id, { text: el.textContent, add: [...el.querySelectorAll('[data-hm="add"]')].some(b => !b.disabled && vis(b)) }])),
    nodes: document.getElementsByTagName('*').length,
  }
  return out
}

// what a price may be shown as: the platform's money(), its digits as they
// are (a template may set the symbol apart), and the deal's price
function priceShown(text, it, cur) {
  const m = money(it.price, cur)
  const digits = m.replace(/[^\d.,]/g, '')
  return text.includes(m.replace(/\s+/g, '')) || text.includes(digits)
}

async function onePage(ctx, lab, run, f, key, preset, blocks, outDir, opt) {
  const page = await ctx.newPage()
  // a table's page (qr, ipad): no store h1 or "skip" needed, the cart once something is in it
  const atTable = f.channel === 'qr' || f.channel === 'ipad'
  const name = f.channel === 'ipad' ? `${f.id}·iPad` : f.id
  const errors = [], outside = [], fellBack = []
  page.on('pageerror', e => errors.push(String(e.message ?? e)))
  page.on('console', m => {
    const text = m.text()
    if (m.type() === 'error' && !/Failed to load resource/.test(text)) errors.push(text.slice(0, 300))
    if (m.type() === 'warning' && /fell back to classic/.test(text)) fellBack.push(text.slice(0, 200))
  })
  page.on('request', r => {
    const u = r.url()
    if (!u.startsWith(lab.url) && !/^(data|blob):/.test(u)) outside.push(u.slice(0, 160))
  })
  const s = f.build()
  const t0 = Date.now()
  const found = []
  const bad = (rule, text) => found.push({ rule, text })
  const note = (rule, text) => run.notes.push({ rule, text, fixture: name, device: run.device, preset })
  try {
    await page.goto(pageUrl(lab, f, key, preset, blocks), { waitUntil: 'domcontentloaded' })
    const ready = atTable ? '[data-hm="cart"],[data-hm="item"],[data-hm="bill"],h1' : 'h1'
    await page.waitForSelector(ready, { timeout: READY_MS })
    await page.waitForLoadState('networkidle', { timeout: 4000 }).catch(() => null)
    await page.evaluate(() => document.fonts?.ready)
    await page.waitForTimeout(150)
  } catch (e) {
    bad('MB8', `the page did not show within ${READY_MS / 1000} s: ${String(e.message).split('\n')[0]}`)
  }
  const ms = Date.now() - t0
  const shot = `shots/${key}/${f.id}${f.channel === 'ipad' ? '.ipad' : ''}.${run.device}.${preset}${blocks ? '.blocks' : ''}.png`
  await page.screenshot({ path: join(outDir, shot) }).catch(() => null)
  let r = null
  try { r = await page.evaluate(readPage, DEVICES[run.device].viewport.width) } catch (e) { bad('MB8', `could not read the page: ${e.message}`) }
  const goods = s.categories.flatMap(c => c.items)
  const cur = s.branch.currency
  if (r) {
    if (r.overflow > 1) bad('MB8', `the page is ${r.overflow}px wider than the screen`)
    else if (r.past.length) bad('MB8', `drawn past the screen's side: ${r.past.join(', ')}`)
    if (r.outside.length) bad('MB8', `goods drawn past the screen's side: ${r.outside.join(', ')}`)
    if (r.clipped.length) bad('MB8', `goods whose words are cut inside their card: ${r.clipped.join(', ')}`)
    if (f.lang === 'ar' && r.dir !== 'rtl') bad('MB8', 'Arabic is not drawn right to left')
    if (!atTable) {
      if (r.h1.length !== 1) bad('MB10', `${r.h1.length} h1 on the page; one, the store's name`)
      else if (!r.h1[0].includes(s.branch.name.slice(0, 8)) && !r.h1[0].includes(s.branch.name_en.slice(0, 8))) bad('MB5', `the h1 "${r.h1[0].slice(0, 40)}" is not the store's name`)
      if (!r.lang) bad('MB5', 'no language button')
      if (!r.skip) bad('MB10', 'no "skip to the goods"')
    } else if (!r.bill && !r.cart && !r.items) bad('MB5', 'the table\'s page shows nothing of the menu')
    const sells = goods.some(i => i.kind !== 'service')
    // the cart bar: always on a store's page that sells goods; at a table once something is in it
    if (!r.cart && sells && !atTable) bad('MB5', 'no cart bar')
    if (sells) {
      if (!r.items) bad('MB6', 'no data-hm="item"')
      if (!r.cats && s.categories.length > 1) bad('MB6', 'no data-hm="cat"')
      if (!r.adds && goods.some(i => !i.sold_out)) bad('MB6', 'no data-hm="add"')
      if (r.items && !r.shownItems && !atTable) bad('MB5', 'no goods in sight')
    }
    // the store's state: closed, paused, getting ready, ordering to try
    const shut = !s.branch.open_now || s.branch.paused || s.branch.preparing || s.try_mode
    if (shut && !r.state.length) bad('MB5', 'the store\'s state is not shown')
    // the prices are the platform's
    const byId = new Map(goods.map(i => [String(i.id), i]))
    const dealt = new Set((s.promotions ?? []).flatMap(p => p.item_ids ?? []).map(String))
    for (const [id, text] of Object.entries(r.prices)) {
      const it = byId.get(id)
      if (!it || dealt.has(id) || it.kind === 'service') continue
      if (!priceShown(text, it, cur)) { bad('MB4', `item ${id} does not show its price ${money(it.price, cur)}`); break }
    }
    for (const it of goods.filter(i => i.sold_out)) {
      const so = r.soldOut[String(it.id)]
      if (!so) continue
      if (so.add) { bad('MB5', `sold-out item ${it.id} can still be added`); break }
      if (f.lang === undefined && !so.text.includes('售罄')) { bad('MB5', `sold-out item ${it.id} does not say 已售罄`); break }
    }
    if (r.noAlt.length) bad('MB10', `pictures with no alt: ${r.noAlt.join(', ')}`)
    if (r.small) bad('MB11', `${r.small} add buttons smaller than 24×24`)
    else if (r.smallish && f.id === 'T01' && preset === run.first) note('MB11', `${r.smallish} add buttons smaller than 40×40 (suggested)`)
  }
  if (errors.length) bad('MB8', `errors: ${[...new Set(errors)].slice(0, 3).join(' | ')}`)
  if (fellBack.length) bad('MB8', `the shell fell back to the classic template: ${fellBack[0]}`)
  if (outside.length) bad('MB3', `asked for something elsewhere: ${[...new Set(outside)].slice(0, 3).join(', ')}`)

  // a store this size scrolls to its last category (T04)
  if (r && f.id === 'T04' && r.cats) {
    try {
      const t1 = Date.now()
      const last = page.locator('[data-hm="cat"]').last()
      await last.scrollIntoViewIfNeeded({ timeout: 3000 })
      await last.click({ timeout: 3000 })
      const id = await last.getAttribute('data-id')
      await page.waitForFunction(i => { const el = document.querySelector(`[data-hm="cat-items"][data-id="${i}"]`); if (!el) return true; const b = el.getBoundingClientRect(); return b.top < innerHeight && b.bottom > 0 }, id, { timeout: 4000 })
      if (Date.now() - t1 > 3000) bad('MB8', 'the last category took over 3 s to reach')
    } catch (e) { bad('MB8', `the last category cannot be reached: ${String(e.message).split('\n')[0]}`) }
  }
  if (r && opt.interact) await interact(page, f, s, bad)
  await page.close()
  return { fixture: name, device: run.device, preset, blocks, shot, ms, nodes: r?.nodes ?? 0, found }
}

// Adding to the cart and going to checkout, choosing on a good with choices
async function interact(page, f, s, bad) {
  const cur = s.branch.currency
  const cartTotal = () => page.locator('[data-testid="cart-total"]:visible, .hm-side .now:visible').first().textContent({ timeout: 3000 })
  const addOf = id => page.locator(`[data-hm="item"][data-id="${id}"] [data-hm="add"], [data-hm="add"][data-id="${id}"]`).first()
  try {
    if (f.id === 'T01') {
      // MB4: the standard store's ₱45.00 good, twice: ₱90 on the bar
      await addOf(T01_ADD.id).click({ timeout: 4000 })
      await addOf(T01_ADD.id).click({ timeout: 4000 })
      await page.waitForTimeout(200)
      const want = money(T01_ADD.price * 2, cur)
      const shown = (await cartTotal())?.trim()
      if (shown !== want) bad('MB4', `two of the ₱45.00 good show ${shown} on the cart bar, not ${want}`)
      const go = page.locator('[data-testid="go-checkout-bar"]:visible, [data-testid="go-checkout"]:visible').first()
      await go.click({ timeout: 4000 })
      // to the checkout, or first to log in and back to it
      await page.waitForURL(u => u.pathname.endsWith('/checkout') || (u.pathname.endsWith('/login') && decodeURIComponent(u.search).includes('/checkout')), { timeout: 5000 })
    }
    if (f.id === 'T13') {
      // a good with choices opens the platform's sheet
      const [first] = s.categories[0].items
      await addOf(first.id).click({ timeout: 4000 })
      await page.locator('[data-testid="choice-sheet"]').waitFor({ timeout: 4000 })
    }
    if (f.id === 'T15') {
      // at a table: this round's bar once something is in it
      await page.locator('[data-hm="add"]:visible').first().click({ timeout: 4000 })
      await page.locator('[data-hm="cart"]:visible').first().waitFor({ timeout: 4000 })
    }
    if (f.id === 'T12') {
      // a good of another category, the required one asked for
      const it = s.categories[2].items[1]
      await addOf(it.id).click({ timeout: 4000 })
      await page.locator('[data-testid="required-missing"]:visible').first().waitFor({ timeout: 4000 })
    }
  } catch (e) { bad('MB8', `${f.id}: ${String(e.message).split('\n')[0]}`) }
}

// MB10: Tab reaches the categories and the goods, and shows where it is
async function keyboard(ctx, lab, key, preset) {
  const page = await ctx.newPage()
  const f = FIXTURES.find(x => x.id === 'T01')
  const found = []
  try {
    await page.goto(pageUrl(lab, f, key, preset), { waitUntil: 'domcontentloaded' })
    await page.waitForSelector('h1', { timeout: READY_MS })
    await page.waitForLoadState('networkidle', { timeout: 4000 }).catch(() => null)
    const seen = { skip: -1, cat: -1, add: -1, item: -1, unseen: [] }
    for (let i = 0; i < 80 && (seen.cat < 0 || (seen.add < 0 && seen.item < 0)); i++) {
      await page.keyboard.press('Tab')
      const at = await page.evaluate(() => {
        const el = document.activeElement
        if (!el || el === document.body) return null
        const s = getComputedStyle(el)
        const ring = (s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0) || s.boxShadow !== 'none'
        return { skip: el.classList.contains('hm-skip'), hm: el.getAttribute('data-hm') ?? el.closest('[data-hm]')?.getAttribute('data-hm') ?? '', ring, tag: el.tagName }
      })
      if (!at) continue
      if (at.skip && seen.skip < 0) seen.skip = i
      if (at.hm === 'cat' && seen.cat < 0) seen.cat = i
      if (at.hm === 'add' && seen.add < 0) seen.add = i
      if (at.hm === 'item' && seen.item < 0) seen.item = i
      if (!at.ring && seen.unseen.length < 3) seen.unseen.push(`${at.tag}${at.hm ? `[${at.hm}]` : ''}`)
    }
    if (seen.skip !== 0) found.push({ rule: 'MB10', text: seen.skip < 0 ? 'Tab never reaches "skip to the goods"' : '"skip to the goods" is not the first thing Tab reaches' })
    if (seen.cat < 0) found.push({ rule: 'MB10', text: 'Tab does not reach the categories' })
    if (seen.add < 0 && seen.item < 0) found.push({ rule: 'MB10', text: 'Tab does not reach the goods' })
    if (seen.unseen.length) found.push({ rule: 'MB10', text: `focus not shown on ${seen.unseen.join(', ')}` })
  } catch (e) { found.push({ rule: 'MB10', text: `keyboard: ${String(e.message).split('\n')[0]}` }) }
  await page.close()
  return found
}

// MB9: Lighthouse on the standard store's page, on a phone and a computer
async function qualityOnce(lab, chromium, key, preset) {
  const lh = await lighthouse()
  const port = 9300 + Math.floor(Math.random() * 500)
  const browser = await chromium.launch({ args: [`--remote-debugging-port=${port}`, ...lab.chromeArgs] })
  const f = FIXTURES.find(x => x.id === 'T01')
  const out = {}
  try {
    for (const ff of ['mobile', 'desktop']) {
      const desktop = ff === 'desktop'
      const r = await lh(pageUrl(lab, f, key, preset), { port, output: 'json', logLevel: 'error', onlyCategories: ['performance', 'accessibility', 'best-practices'] },
        { extends: 'lighthouse:default', settings: desktop ? { formFactor: 'desktop', screenEmulation: { mobile: false, width: 1350, height: 940, deviceScaleFactor: 1, disabled: false }, throttling: DESKTOP_NET } : { throttling: PHONE_NET } })
      const c = r.lhr.categories, a = r.lhr.audits
      const sc = k => Math.round((c[k]?.score ?? 0) * 100)
      out[ff] = { perf: sc('performance'), a11y: sc('accessibility'), bp: sc('best-practices'),
        lcp: Math.round(a['largest-contentful-paint']?.numericValue ?? 0), cls: Number((a['cumulative-layout-shift']?.numericValue ?? 0).toFixed(3)),
        failed: Object.values(a).filter(x => x.score === 0 && ['accessibility', 'best-practices'].some(g => (c[g]?.auditRefs ?? []).some(ref => ref.id === x.id))).map(x => x.id).slice(0, 8) }
    }
  } finally { await browser.close() }
  return out
}

// Lighthouse's scores move from run to run (the same template scored 83 to
// 99 on CI), so the scores that count are the median of three runs: always for
// the classic template, which the others are held against, and for another
// template when its first run falls under a bar.
const median = xs => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)]
async function quality(lab, chromium, key, preset, n = 1) {
  const all = []
  for (let i = 0; i < n; i++) all.push(await qualityOnce(lab, chromium, key, preset))
  return medians(all)
}
function medians(all) {
  const out = { runs: all.length }
  for (const ff of ['mobile', 'desktop']) {
    const rs = all.map(r => r[ff])
    out[ff] = { failed: rs[0].failed }
    for (const k of ['perf', 'a11y', 'bp', 'lcp', 'cls']) out[ff][k] = median(rs.map(r => r[k]))
  }
  return out
}
// They move even more with the computer: a phone is played as a quarter of its
// speed at that moment, and on CI that changes from minute to minute (one
// commit's starter scored 99 in one run and 86 in another). A template under a
// bar is therefore scored again turn by turn with the classic one, so that
// both had the same minutes; the scores from before no longer count.
async function sideBySide(lab, chromium, key) {
  const one = k => qualityOnce(lab, chromium, k, manifest(k).presets[0])
  const mine = [], classic = []
  for (let i = 0; i < 3; i++) { classic.push(await one('classic')); mine.push(await one(key)) }
  return { mine: medians(mine), classic: medians(classic) }
}

function qualityFindings(q, base) {
  const found = []
  if (!q) return found
  const perf = (q.mobile.perf + q.desktop.perf) / 2
  if (perf < BARS.perf) found.push({ rule: 'MB9', text: `performance ${perf} on average, under ${BARS.perf}` })
  for (const ff of ['mobile', 'desktop']) {
    if (q[ff].a11y < BARS.a11y) found.push({ rule: 'MB9', text: `${ff} accessibility ${q[ff].a11y}, under ${BARS.a11y} (${q[ff].failed.join(', ')})` })
    if (q[ff].bp < BARS.bp) found.push({ rule: 'MB9', text: `${ff} best practices ${q[ff].bp}, under ${BARS.bp} (${q[ff].failed.join(', ')})` })
    if (base) for (const k of ['perf', 'a11y', 'bp']) if (base[ff][k] - q[ff][k] > BARS.below) found.push({ rule: 'MB9', text: `${ff} ${k} ${q[ff][k]}, more than ${BARS.below} under the classic template's ${base[ff][k]}` })
  }
  if (q.mobile.lcp > BARS.lcp) found.push({ rule: 'MB9', text: `the phone's largest content shows after ${(q.mobile.lcp / 1000).toFixed(1)} s, over ${BARS.lcp / 1000} s` })
  if (q.mobile.cls > BARS.cls) found.push({ rule: 'MB9', text: `the layout shifts ${q.mobile.cls} on a phone, over ${BARS.cls}` })
  return found
}

// ---- comparing screenshots ----

// The share of pixels that changed against the earlier run's screenshot, and
// a picture of where (red), worked out in the browser from the lab's files.
async function compare(ctx, lab, runs) {
  const page = await ctx.newPage()
  await page.goto(`${lab.url}/__report/blank.html`).catch(() => null)
  for (const run of runs) {
    const res = await page.evaluate(async shot => {
      const load = src => new Promise(ok => { const i = new Image(); i.onload = () => ok(i); i.onerror = () => ok(null); i.src = src })
      const [a, b] = await Promise.all([load('/__base/' + shot), load('/__report/' + shot)])
      if (!a || !b) return { diff: null }
      const w = Math.max(a.width, b.width), h = Math.max(a.height, b.height)
      const draw = img => { const c = new OffscreenCanvas(w, h); const x = c.getContext('2d'); x.drawImage(img, 0, 0); return x.getImageData(0, 0, w, h).data }
      const pa = draw(a), pb = draw(b)
      const out = new OffscreenCanvas(w, h), ox = out.getContext('2d'), od = ox.createImageData(w, h)
      let n = 0
      for (let i = 0; i < pa.length; i += 4) {
        const d = Math.abs(pa[i] - pb[i]) + Math.abs(pa[i + 1] - pb[i + 1]) + Math.abs(pa[i + 2] - pb[i + 2])
        if (d > 48) { n++; od.data[i] = 220; od.data[i + 3] = 200 } else { od.data[i] = od.data[i + 1] = od.data[i + 2] = pb[i] * .3 + 178; od.data[i + 3] = 255 }
      }
      ox.putImageData(od, 0, 0)
      const blob = await out.convertToBlob({ type: 'image/png' })
      const buf = new Uint8Array(await blob.arrayBuffer())
      let bin = ''
      for (let i = 0; i < buf.length; i += 0x8000) bin += String.fromCharCode(...buf.subarray(i, i + 0x8000))
      return { diff: n / (w * h), png: n ? btoa(bin) : '' }
    }, run.shot)
    run.diff = res.diff === null ? null : Number((res.diff * 100).toFixed(2))
    if (res.png) {
      run.diffShot = run.shot.replace(/^shots\//, 'diff/')
      mkdirSync(dirname(join(lab.out, run.diffShot)), { recursive: true })
      writeFileSync(join(lab.out, run.diffShot), Buffer.from(res.png, 'base64'))
    }
  }
  await page.close()
}

// ---- the command ----

export async function render(opt) {
  const outDir = resolve(opt.out ?? join(here, '..', 'theme-report'))
  rmSync(join(outDir, 'shots'), { recursive: true, force: true })
  rmSync(join(outDir, 'diff'), { recursive: true, force: true })
  mkdirSync(outDir, { recursive: true })
  writeFileSync(join(outDir, 'blank.html'), '<!doctype html><title>compare</title>')
  // over HTTP/2, as the platform's Caddy serves the pages (theme-lab.mjs labTls)
  const lab = await startLab({ h2: true, extra: { '/__report/': outDir, ...(opt.base ? { '/__base/': resolve(opt.base) } : {}) } })
  lab.out = outDir
  const { chromium } = await playwright()
  const browser = await chromium.launch({ args: lab.chromeArgs })
  const keys = opt.keys.length ? opt.keys : themeKeys()
  const report = { at: new Date().toISOString(), quick: !!opt.quick, base: opt.base ?? '', http: lab.http, themes: [] }
  let classicQ = null
  try {
    for (const key of keys) {
      const m = manifest(key)
      if (!m) { report.themes.push({ key, version: '', found: [{ rule: 'MB1', text: 'no such template' }], runs: [], notes: [] }); continue }
      const t0 = Date.now()
      const quick = opt.quick || !!opt.quickOnly?.includes(key)
      const fixtures = FIXTURES.filter(f => (!opt.only || opt.only.includes(f.id))
        && (quick ? ['T01', 'T02'].includes(f.id) : true)
        && (f.channel === 'qr' ? m.channels.includes('qr') : m.channels.includes('delivery'))
        && (f.kind === 'service' ? m.kinds.includes('service') : true))
      const devices = quick ? ['phone'] : Object.keys(DEVICES)
      const presets = quick ? [m.presets[0]] : m.presets
      const hasBlocks = Object.keys(m.sections ?? {}).length > 0
      // only, lighthouse: what a run left out is said in the report, which
      // the platform does not take for review then (--only draws a few
      // test stores, --no-lighthouse leaves MB9 unchecked; either could
      // say pass; review 21f1e0c B39-13)
      const theme = { key, version: m.version, quick, only: opt.only ?? null, lighthouse: !!opt.lighthouse || !m.channels.includes('delivery'),
        static: checkTheme(join(THEMES_DIR, key), { since: opt.since }), runs: [], notes: [], found: [], quality: null }
      for (const device of devices) {
        const ctx = await browser.newContext({ ...DEVICES[device], deviceScaleFactor: 1, locale: 'zh-CN', timezoneId: 'Asia/Manila' })
        const run = { device, notes: theme.notes, first: m.presets[0] }
        for (const preset of presets) {
          for (const f of fixtures) {
            // every scheme on the standard store, the first on the others
            if (preset !== m.presets[0] && f.id !== 'T01') continue
            const interact = preset === m.presets[0] && device === 'phone'
            theme.runs.push(await onePage(ctx, lab, run, f, key, preset, false, outDir, { interact }))
          }
          if (hasBlocks && preset === m.presets[0] && (!opt.only || opt.only.includes('T01'))) {
            theme.runs.push(await onePage(ctx, lab, run, FIXTURES[0], key, preset, true, outDir, { interact: false }))
          }
        }
        // a template for the tablets on the tables: the standard store on the ipad channel, every scheme
        if (device !== 'phone' && !quick && (!opt.only || opt.only.includes('T01')) && m.channels.includes('ipad')) {
          for (const preset of presets) theme.runs.push(await onePage(ctx, lab, run, { ...FIXTURES[0], channel: 'ipad' }, key, preset, false, outDir, { interact: false }))
        }
        if (device !== 'phone' && (!opt.only || opt.only.includes('T01')) && m.channels.includes('delivery')) {
          for (const x of await keyboard(ctx, lab, key, m.presets[0])) theme.found.push({ ...x, device })
        }
        await ctx.close()
      }
      if (opt.lighthouse && !quick && m.channels.includes('delivery')) {
        try {
          theme.quality = await quality(lab, chromium, key, m.presets[0], key === 'classic' ? 3 : 1)
          if (key === 'classic') classicQ = theme.quality
        } catch (e) { theme.found.push({ rule: 'MB9', text: `Lighthouse did not run: ${String(e.message).split('\n')[0]}` }) }
      }
      if (opt.base) await compare(await browser.newContext(), lab, theme.runs)
      theme.seconds = Math.round((Date.now() - t0) / 1000)
      report.themes.push(theme)
    }
    // MB9 against the bars and the classic template's scores, scored on this machine
    for (const th of report.themes) {
      if (!th.quality) continue
      if (th.key !== 'classic' && !classicQ) classicQ = await quality(lab, chromium, 'classic', manifest('classic').presets[0], 3)
      let base = th.key === 'classic' ? null : classicQ
      if (th.quality.runs < 3 && qualityFindings(th.quality, base).length) {
        const again = await sideBySide(lab, chromium, th.key)
        th.quality = again.mine; base = again.classic
      }
      th.found.push(...qualityFindings(th.quality, base))
    }
    report.classic = classicQ
  } finally {
    await browser.close()
    report.asked = [...lab.asked]
    await lab.close()
  }
  for (const th of report.themes) th.pass = !th.found.length && th.runs.every(r => !r.found.length) && !(th.static?.found.length)
  writeFileSync(join(outDir, 'theme-report.json'), JSON.stringify(report, null, 2))
  writeFileSync(join(outDir, 'report.html'), reportHtml(report))
  return report
}

// ---- the report's page ----

function reportHtml(report) {
  const data = JSON.stringify(report).replace(/</g, '\\u003c')
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>店铺模板检查报告</title>
<style>
body{font:14px/1.5 system-ui,-apple-system,"PingFang SC","Microsoft YaHei",sans-serif;margin:0;background:#f6f6f4;color:#1f2328}
header{padding:16px 24px;background:#fff;border-bottom:1px solid #e5e7eb;position:sticky;top:0;z-index:2;display:flex;gap:16px;align-items:center;flex-wrap:wrap}
h1{font-size:18px;margin:0}h2{font-size:16px;margin:24px 0 8px}main{padding:0 24px 40px}
.ok{color:#1a7f37}.bad{color:#cf222e}.muted{color:#636b78}
table{border-collapse:collapse;background:#fff;border:1px solid #e5e7eb;width:100%;margin:8px 0}td,th{padding:6px 10px;border-bottom:1px solid #eee;text-align:left;vertical-align:top}
.wall{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:12px}
figure{margin:0;background:#fff;border:1px solid #e5e7eb;border-radius:8px;padding:8px}figure img{width:100%;display:block;border-radius:4px;background:#eee}
figure.has-bad{border-color:#cf222e}figcaption{font-size:12px;margin-top:6px}select,label{font-size:13px}
.tag{display:inline-block;padding:0 6px;border-radius:4px;background:#eef;font-size:12px;margin-inline-end:4px}
</style></head><body>
<header><h1>店铺模板检查报告</h1><span class="muted" id="at"></span>
<label>模板 <select id="fTheme"></select></label><label>设备 <select id="fDev"><option value="">全部</option><option>phone</option><option>tablet</option><option>desktop</option></select></label>
<label>配色 <select id="fPre"><option value="">全部</option></select></label><label>测试店 <select id="fFix"><option value="">全部</option></select></label>
<label><input type="checkbox" id="fBad"> 只看有问题的</label><label><input type="checkbox" id="fDiff"> 显示差异图</label></header>
<main id="main"></main>
<script id="data" type="application/json">${data}</script>
<script>
const R = JSON.parse(document.getElementById('data').textContent)
const $ = id => document.getElementById(id)
const esc = s => String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))
$('at').textContent = R.at + (R.quick ? ' · 快速' : '') + (R.base ? ' · 对比 ' + R.base : '')
for (const th of R.themes) $('fTheme').add(new Option(th.key + ' ' + th.version, th.key))
const fill = (sel, vals) => { for (const v of [...new Set(vals)]) sel.add(new Option(v, v)) }
fill($('fPre'), R.themes.flatMap(t => t.runs.map(r => r.preset)))
fill($('fFix'), R.themes.flatMap(t => t.runs.map(r => r.fixture)))
function draw() {
  const th = R.themes.find(t => t.key === $('fTheme').value) ?? R.themes[0]
  if (!th) return
  const runs = th.runs.filter(r => (!$('fDev').value || r.device === $('fDev').value) && (!$('fPre').value || r.preset === $('fPre').value)
    && (!$('fFix').value || r.fixture === $('fFix').value) && (!$('fBad').checked || r.found.length))
  const all = [...(th.static?.found ?? []).map(f => ({...f, where: '文件'})), ...th.found.map(f => ({...f, where: f.device ?? ''})),
    ...th.runs.flatMap(r => r.found.map(f => ({...f, where: r.fixture + ' · ' + r.device + ' · ' + r.preset + (r.blocks ? ' · 区块全开' : '')})))]
  const q = th.quality
  let h = '<h2>' + esc(th.key) + ' ' + esc(th.version) + ' <span class="' + (th.pass ? 'ok">全部通过' : 'bad">有 ' + all.length + ' 处不过') + '</span> <span class="muted">' + th.runs.length + ' 个画面 · ' + (th.seconds ?? 0) + ' 秒</span></h2>'
  if (q) h += '<table><tr><th></th><th>性能</th><th>无障碍</th><th>最佳做法</th><th>最大内容</th><th>布局跳动</th></tr>' + ['mobile','desktop'].map(k => '<tr><td>' + (k === 'mobile' ? '手机' : '电脑') + '</td><td>' + q[k].perf + '</td><td>' + q[k].a11y + '</td><td>' + q[k].bp + '</td><td>' + (q[k].lcp/1000).toFixed(1) + ' 秒</td><td>' + q[k].cls + '</td></tr>').join('') + '</table>'
  if (all.length) h += '<table><tr><th>规则</th><th>在哪</th><th>问题</th></tr>' + all.map(f => '<tr><td class="bad">' + esc(f.rule) + '</td><td>' + esc(f.where) + '</td><td>' + esc(f.text) + '</td></tr>').join('') + '</table>'
  if (th.notes.length) h += '<details><summary>建议（不挡上架）' + th.notes.length + ' 条</summary><table>' + th.notes.map(n => '<tr><td>' + esc(n.rule) + '</td><td>' + esc(n.fixture + ' · ' + n.device + ' · ' + n.preset) + '</td><td>' + esc(n.text) + '</td></tr>').join('') + '</table></details>'
  h += '<div class="wall">' + runs.map(r => '<figure class="' + (r.found.length ? 'has-bad' : '') + '"><a href="' + esc(r.shot) + '" target="_blank"><img loading="lazy" src="' + esc($('fDiff').checked && r.diffShot ? r.diffShot : r.shot) + '" alt=""></a><figcaption><span class="tag">' + esc(r.fixture) + '</span><span class="tag">' + esc(r.device) + '</span><span class="tag">' + esc(r.preset) + '</span>' + (r.blocks ? '<span class="tag">区块全开</span>' : '') + (r.diff != null ? '<span class="tag">变了 ' + r.diff + '%</span>' : '') + (r.found.length ? '<div class="bad">' + r.found.map(f => esc(f.rule + ' ' + f.text)).join('<br>') + '</div>' : '') + '</figcaption></figure>').join('') + '</div>'
  $('main').innerHTML = h
}
for (const id of ['fTheme','fDev','fPre','fFix','fBad','fDiff']) $(id).addEventListener('change', draw)
draw()
</script></body></html>`
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2)
  const val = name => { const i = args.indexOf(name); return i >= 0 ? args.splice(i, 2)[1] : undefined }
  const flag = name => { const i = args.indexOf(name); if (i >= 0) args.splice(i, 1); return i >= 0 }
  const opt = { out: val('--out'), base: val('--base'), since: val('--since'), only: val('--only')?.split(','), quickOnly: val('--quick-only')?.split(','), quick: flag('--quick'),
    lighthouse: !flag('--no-lighthouse'), keys: [] }
  const json = flag('--json')
  opt.keys = args
  const report = await render(opt)
  let failed = 0
  for (const th of report.themes) {
    const runs = th.runs.filter(r => r.found.length)
    const q = th.quality ? ` · 手机 ${th.quality.mobile.perf}/${th.quality.mobile.a11y}/${th.quality.mobile.bp} 电脑 ${th.quality.desktop.perf}/${th.quality.desktop.a11y}/${th.quality.desktop.bp}` : ''
    if (!json) console.log(`${th.pass ? '✓' : '✗'} ${th.key} ${th.version} · ${th.runs.length} pages drawn in ${th.seconds ?? 0} s${q}`)
    if (!th.pass) failed++
    if (!json) {
      for (const f of th.found) console.log(`    ${f.rule}  ${f.device ? f.device + ': ' : ''}${f.text}`)
      for (const r of runs) for (const f of r.found) console.log(`    ${f.rule}  ${r.fixture} ${r.device} ${r.preset}${r.blocks ? ' blocks' : ''}: ${f.text}`)
    }
  }
  if (report.asked.length && !json) console.log(`  the pages also asked: ${report.asked.join(', ')}`)
  if (json) console.log(JSON.stringify(report, null, 2))
  else console.log(`  report: ${resolve(opt.out ?? join(here, '..', 'theme-report'), 'report.html')}`)
  process.exit(failed ? 1 : 0)
}
