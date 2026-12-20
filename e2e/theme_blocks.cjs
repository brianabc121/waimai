// The blocks of a store template's page and the owner's words in them
// (docs/STORE_THEME_DESIGN.md §7.3, STORE_THEME_API.md §6.2), on the starter
// template, which only a server run with THEME_DEV=true offers (CI's is): the
// owner's blocks drawn in the owner's order (a block left out of the look
// comes in off), the owner's picks of goods added to the cart from their
// block, the owner's words read as written and, once translated by hand in
// the look's language window, in English. Then the editor's 区块 and 文字 tabs:
// the blocks listed in order, one more put in and named (shown in the
// preview, outlined), one moved up, a block clicked in the preview opened on
// the left, a pick taken out, the words of all blocks in one tab, the draft
// kept and then dropped. The owner signs up in the market to try new
// templates first and takes it back. The store's page put back after.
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

// ---- the editor: the blocks and the words ----
await owner.goto(BASE + '/merchant/templates/edit/delivery')
await owner.click('[data-tab=blocks]')
const rows = () => owner.$$eval('[data-block]', els => els.map(e => e.getAttribute('data-block') + (e.classList.contains('off') ? '(off)' : '')))
expect(await rows(), ['hello', 'picks', 'goods', 'banner(off)'], 'the blocks in the editor')
expect(await owner.$$eval('[data-block=goods] [data-test=required], [data-block=goods] [data-test=block-on]', els => els.map(e => e.getAttribute('data-test'))), ['required'], 'the goods cannot be turned off')
const frame = owner.frameLocator('iframe[data-test=frame]')
await frame.locator('[data-hm-section=goods] [data-hm=item]').first().waitFor()
// one more "a word from the store", named, shown in the preview with an outline
await owner.click('[data-add=hello]')
expect(await rows(), ['hello', 'hello-2', 'picks', 'goods', 'banner(off)'], 'one more put in after the first of its kind')
await owner.fill('[data-block=hello-2] [data-setting=title] input', '新品上市')
await frame.locator('[data-hm-section="hello-2"] h2', { hasText: '新品上市' }).waitFor()
await frame.locator('.hm-focus[data-id="hello-2"]').waitFor({ state: 'attached' })
// the goods moved up above the picks
await owner.click('[data-block=goods] [data-test=up]')
expect(await rows(), ['hello', 'hello-2', 'goods', 'picks', 'banner(off)'], 'the goods moved up')
await owner.waitForFunction(() => {
  const f = document.querySelector('iframe[data-test=frame]')?.contentDocument
  return f && [...f.querySelectorAll('[data-hm-section]')].map(e => e.getAttribute('data-hm-section')).join() === 'hello,hello-2,goods,picks'
})
step('the editor lists the blocks; one more is put in and named, and one moved up, as the preview shows at once')

// a block clicked in the preview opens on the left; a pick taken out
await frame.locator('[data-hm-section=picks] h2').click()
await owner.waitForSelector('[data-block=picks].open')
await owner.click(`[data-block=picks] [data-item="${picks[0]}"] [data-test=unpick]`)
await owner.waitForFunction(() => document.querySelector('iframe[data-test=frame]')?.contentDocument?.querySelectorAll('[data-hm-section=picks] [data-hm=item]').length === 1)
await shot(owner, 'tb2-editor-blocks')
step('a block clicked in the preview opens on the left, and a pick taken out leaves the preview at once')

// the words tab: every block's words in one place, the same values
await owner.click('[data-tab=words]')
expect(await owner.$$eval('[data-place]', els => els.map(e => e.getAttribute('data-place'))),
  ['hello.title', 'hello.body', 'hello-2.title', 'hello-2.body', 'picks.title'], 'the words of the page')
expect(await owner.inputValue('[data-place="hello-2.title"] input'), '新品上市', 'the words written in the blocks tab')
await owner.fill('[data-place="picks.title"] input', '今日推荐')
await frame.locator('[data-hm-section=picks] h2', { hasText: '今日推荐' }).waitFor()
await shot(owner, 'tb3-editor-words')
await owner.waitForSelector('[data-test=draft-status].warn')
await owner.waitForFunction(async ([base]) => {
  const r = await fetch('/api/v1' + base, { headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' } }).then(r => r.json())
  const d = r.channels.find(c => c.channel === 'delivery').draft
  return d && d.sections.find(s => s.id === 'picks')?.settings.title === '今日推荐'
}, [base], { polling: 500, timeout: 10000 })
const kept = (await api(owner, 'GET', base)).channels.find(c => c.channel === 'delivery').draft
expect(kept.sections.map(s => s.id + (s.off ? '(off)' : '')), ['hello', 'hello-2', 'goods', 'picks', 'banner(off)'], 'the draft\'s blocks')
expect(kept.sections.find(s => s.id === 'picks').settings.items, [picks[1]], 'the picks kept')
step('the words tab has every block\'s words, and the draft keeps itself')

// the extra one taken out, then the draft dropped: guests still see the published page
await owner.click('[data-tab=blocks]')
await owner.click('[data-block="hello-2"] [data-test=block-head]')
owner.once('dialog', d => d.accept())
await owner.click('[data-block="hello-2"] [data-test=remove]')
expect(await rows(), ['hello', 'goods', 'picks', 'banner(off)'], 'the extra one taken out')
owner.once('dialog', d => d.accept())
await owner.click('[data-test=discard]')
await owner.waitForSelector('[data-test=draft-status].ok')
expect((await api(owner, 'GET', base)).channels.find(c => c.channel === 'delivery').draft, null, 'the draft dropped')
expect(await rows(), ['hello', 'picks', 'goods', 'banner(off)'], 'the published blocks back in the editor')
step('an extra block is taken out and the draft dropped')

// 抢先用新模板: the owner signs up in the market and takes it back (§17.14)
await owner.goto(BASE + '/merchant/templates?tab=market')
const volOn = owner.locator('[data-test=volunteer] [data-test=volunteer-on]')
await volOn.waitFor()
expect(await volOn.isChecked(), false, 'not signed up yet')
await Promise.all([owner.waitForResponse(r => r.url().includes('/theme-volunteer') && r.ok()), volOn.check()])
await owner.getByText('已报名，有新模板会通知你').waitFor()
expect((await api(owner, 'GET', base)).volunteer.on, true, 'signed up')
await owner.locator('[data-sort=new]').click()
await shot(owner, 'theme-market-volunteer')
await Promise.all([owner.waitForResponse(r => r.url().includes('/theme-volunteer') && r.ok()), volOn.uncheck()])
expect((await api(owner, 'GET', base)).volunteer.on, false, 'taken back')
step('the owner signs up in the market to try new templates first, and takes it back')

// the store's page as it was
await api(owner, 'PUT', `${base}/delivery`, was)
await api(owner, 'POST', `${base}/delivery/publish`)
expect((await owner.evaluate(() => fetch('/api/v1/stores/makati').then(r => r.json()))).theme.key, was.theme, 'the page put back')
step('the store\'s page is put back')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('THEME BLOCKS E2E OK')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
