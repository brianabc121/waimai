// The blocks of a store template's page and the owner's words in them
// (docs/STORE_THEME_DESIGN.md §7.3, STORE_THEME_API.md §6.2), on the starter
// template, which only a server run with THEME_DEV=true offers (CI's is): the
// owner's blocks drawn in the owner's order (a block left out of the look
// comes in off), the owner's picks of goods added to the cart from their
// block, the owner's words read as written and, once translated by hand in
// the look's language window, in English; the store's page put back after.
// Usage: BASE_URL=http://localhost:8080 node e2e/theme_blocks.cjs   (needs seed data, THEME_DEV=true)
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
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: expected ${JSON.stringify(want)}, got ${JSON.stringify(got)}`) }
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body])

const owner = await open({ width: 1366, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const bid = String((await api(owner, 'GET', '/auth/me')).roles[0].branch_id)
const base = `/merchant/branches/${bid}/themes`
const had = await api(owner, 'GET', base)
const was = had.channels.find(c => c.channel === 'delivery').published
const starter = had.themes.find(d => d.key === 'starter')
if (!starter) throw new Error('the starter template is not offered: run the server with THEME_DEV=true')
expect([starter.dev, starter.home, starter.sections.map(s => s.type)], [true, ['hello', 'goods'], ['hello', 'picks', 'banner', 'goods']], 'the starter template')
step('a server with THEME_DEV=true offers the starter template and its four blocks')

// the owner's page: a word from the store, two picks, the goods; the picture is left out
const store = await owner.evaluate(() => fetch('/api/v1/stores/makati').then(r => r.json()))
const goods = store.categories.flatMap(c => c.items).filter(i => i.delivery_available && !i.sold_out && !(i.groups ?? []).length && !(i.notes ?? []).some(n => !n.free && n.tags.length))
const picks = [goods[1].id, goods[0].id]
await api(owner, 'PUT', `${base}/delivery`, { theme: 'starter', version: '', preset: 'default', settings: {}, sections: [
  { id: 'hello', type: 'hello', settings: { title: '本店招牌', body: '每天现做，欢迎品尝', align: 'center' } },
  { id: 'picks', type: 'picks', settings: { title: '店长推荐', items: picks } },
  { id: 'goods', type: 'goods' },
] })
const draft = (await api(owner, 'GET', base)).channels.find(c => c.channel === 'delivery').draft
expect(draft.sections.map(s => s.id + (s.off ? '(off)' : '')), ['hello', 'picks', 'goods', 'banner(off)'], 'the draft\'s blocks')
await api(owner, 'POST', `${base}/delivery/publish`)
step('the owner\'s blocks are kept in order, the one left out put in off, and published')

const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('[data-hm-section=goods] [data-hm=item]')
expect(await cust.$$eval('[data-hm-section]', els => els.map(e => e.getAttribute('data-hm-section'))), ['hello', 'picks', 'goods'], 'the blocks on the page')
expect(await cust.textContent('[data-hm-section=hello] h2'), '本店招牌', 'the word from the store')
expect(await cust.$$eval('[data-hm-section=picks] [data-hm=item]', els => els.map(e => Number(e.getAttribute('data-id')))), picks, 'the picks')
await cust.click(`[data-hm-section=picks] [data-hm=item][data-id="${picks[0]}"] [data-hm=add]`)
await cust.waitForSelector('[data-hm=cart] [data-testid=open-cart]:not(.empty)')
await shot(cust, 'tb1-blocks')
step('the page draws the blocks in the owner\'s order with the owner\'s words, and a pick goes into the cart')

// the owner's words in the look's language window, translated by hand
const win = await api(owner, 'GET', `/merchant/branches/${bid}/translations?scope=theme/delivery`)
expect(win.fields.map(f => f.text).sort(), ['店长推荐', '本店招牌', '每天现做，欢迎品尝'].sort(), 'the look\'s words to translate')
const title = win.fields.find(f => f.text === '本店招牌')
await api(owner, 'PUT', `/merchant/branches/${bid}/translations`, { edits: [{ entity: title.entity, entity_id: title.entity_id, field: title.field, lang: 'en', text: 'Our signature' }] })
await cust.goto(BASE + '/s/makati?lang=en')
await cust.waitForSelector('[data-hm-section=hello] h2')
expect(await cust.textContent('[data-hm-section=hello] h2'), 'Our signature', 'the word from the store in English')
step('the owner\'s words are in the language window of the look and an English reader gets the English')

// the store's page as it was
await api(owner, 'PUT', `${base}/delivery`, was)
await api(owner, 'POST', `${base}/delivery/publish`)
expect((await owner.evaluate(() => fetch('/api/v1/stores/makati').then(r => r.json()))).theme.key, was.theme, 'the page put back')
step('the store\'s page is put back')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('THEME BLOCKS E2E OK')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
