// Putting goods on and off sale in bulk (docs/BULK_OFFSALE_DESIGN.md, first
// batch) on the merchant's goods page: what is picked stays picked through the
// categories and 只看已选 shows them; 下架 three in one go, 上架 telling the one
// already on sale; 选中全部 22 件 after the page is picked; a good deleted
// behind the page's back is skipped with its reason; 删除 with the new words,
// 已删除 lists who deleted when, 恢复 one and two, back as 已下架.
// Usage: BASE_URL=http://localhost:8080 node e2e/bulk_offsale.cjs  (needs new demo data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
const owner = await ctx.newPage()
owner.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
owner.on('dialog', d => d.accept())
const shot = (name) => owner.screenshot({ path: `${SHOTS}/${name}.png` })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', 'owner1')
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL(u => !/\/login$/.test(u.pathname))
const api = (method, path, body) => owner.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body])
const B = '/merchant/branches/1'
const menu = async () => (await api('GET', B + '/menu')).categories
const itemOf = async (id) => (await menu()).flatMap(c => c.items).find(i => i.id === id)
const rowIds = async () => (await owner.locator('tr.mx-row').evaluateAll(rs => rs.map(r => Number(r.dataset.testid.replace('item-row-', '')))))
const pick = (id) => owner.locator(`${tid('item-row-' + id)} input[type=checkbox]`).check()
// the result line, and with all its skipped goods
const result = async (has) => { await owner.waitForSelector(`${tid('menu-bulk-result')}:has-text("${has}")`); return (await owner.locator(`${tid('menu-bulk-result')} b`).first().innerText()).trim() }
const resultAll = async () => (await owner.locator(tid('menu-bulk-result')).innerText()).trim()
const picked = async () => (await owner.locator(tid('menu-picked')).innerText()).trim()

// twelve more goods in 饮品, so 全部商品 is two pages (20 a page); deleted at the end
const cats = await menu()
const drinks = cats.find(c => c.name === '饮品')
const extra = []
for (let i = 1; i <= 12; i++) {
  extra.push((await api('POST', B + '/items', { category_id: drinks.id, name: `批量测试${i}号`, price: 1000 + i, published: true,
    pickup_available: true, delivery_available: true })).id)
}
const total = (await menu()).flatMap(c => c.items).length
await owner.goto(BASE + '/merchant/menu')
await owner.waitForSelector('table.data')

// ---- picks stay through categories; 只看已选; 下架 three at once ----
await owner.click(tid('cat-炸物'))
const fried = await rowIds()
await pick(fried[0]); await pick(fried[1])
await owner.click(tid('cat-主食'))
await owner.waitForSelector(`${tid('menu-picked-out')}:has-text("其中 2 件不在当前列表")`)
const mains = await rowIds()
await pick(mains[0])
expect(await picked() === '已选 3 件', 'three picked over two categories')
await owner.click(`${tid('menu-picked-out')} ${tid('menu-only-picked')}`)
await owner.waitForFunction(() => document.querySelectorAll('tr.mx-row').length === 3)
await shot('bo1-only-picked')
await owner.click(`${tid('menu-bulk')} button[data-act="unpublish"]`)
expect((await result('已下架 3 件')) === '已下架 3 件。', 'the result says three went off sale')
await owner.waitForSelector(tid('menu-bulk'), { state: 'detached' })
for (const id of [fried[0], fried[1], mains[0]]) expect((await itemOf(id)).published === false, `${id} is off sale`)
await owner.click(tid('cat-all'))
await owner.waitForSelector(`${tid('item-row-' + mains[0])} .pill.draft:has-text("已下架")`)
step('picks stay over two categories, 只看已选 shows the three, 下架 takes them off sale in one go (已下架)')

// ---- 上架: the one already on sale is told, not skipped ----
for (const id of [fried[0], fried[1], mains[0], mains[1]]) await pick(id)
await owner.click(`${tid('menu-bulk')} button[data-act="publish"]`)
expect((await result('已上架 3 件')).startsWith('已上架 3 件。 1 件本来就在售。'), 'three on sale, one already was')
await owner.waitForSelector(`${tid('item-row-' + mains[0])} .pill.on:has-text("在售")`)
step('上架 puts the three back on sale and says one already was')

// ---- 选中全部 after the page is picked ----
await owner.locator('th.c-ck input[type=checkbox]').check()
expect(await picked() === '已选 20 件', 'the page picked')
await owner.click(tid('menu-pick-all'))
expect(await picked() === `已选 ${total} 件`, `all ${total} picked`)
await owner.locator('.mx-pager button:has-text("2")').click()
expect(await owner.locator('tr.mx-row input[type=checkbox]:checked').count() === total - 20, 'the second page is picked too')
await shot('bo2-pick-all')
await owner.click(tid('menu-pick-clear'))
await owner.waitForSelector(tid('menu-bulk'), { state: 'detached' })
step(`选中全部 ${total} 件 after the page, picks kept on the second page, 取消 clears them`)

// ---- a good deleted meanwhile is skipped with its reason; the other goes ----
await owner.locator('.mx-pager button:has-text("1")').click()
await pick(fried[2]); await pick(mains[2])
await api('POST', B + '/items/bulk', { ids: [mains[2]], action: 'archive' })
await owner.click(`${tid('menu-bulk')} button[data-act="unpublish"]`)
await result('跳过 1 件')
const r1 = await resultAll()
expect(r1.includes('已下架 1 件。') && r1.includes('今日限量便当') && r1.includes('找不到了'), 'the deleted one is skipped and named: ' + r1)
await owner.evaluate(() => window.scrollTo(0, 0))
await shot('bo3-skipped')
// put both back as they were
await api('POST', B + '/items/bulk', { ids: [mains[2]], action: 'restore' })
await api('POST', B + '/items/bulk', { ids: [fried[2], mains[2]], action: 'publish' })
step('a good deleted behind the page is skipped with its name and why, the other goes off sale')

// ---- 删除 the twelve; 已删除 says who and when; 恢复 one and two, back off sale ----
await owner.reload()
await owner.waitForSelector('table.data')
await owner.fill(tid('menu-search'), '批量测试')
await owner.waitForFunction(() => document.querySelectorAll('tr.mx-row').length === 12)
await owner.locator('th.c-ck input[type=checkbox]').check()
await owner.click(`${tid('menu-bulk')} button[data-act="archive"]`)
expect((await result('已删除 12 件')) === '已删除 12 件。', 'twelve deleted')
await owner.waitForSelector('.mx-none')
await owner.selectOption(tid('menu-status'), 'deleted')
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=menu-deleted] tr.mx-row').length === 12)
const when = (await owner.locator(`${tid('del-row-' + extra[0])} ${tid('del-when')}`).innerText()).trim()
expect(when.includes('店长 owner1') && when.endsWith('删除'), 'who deleted it: ' + when)
await shot('bo4-deleted')
await owner.click(`${tid('del-row-' + extra[0])} [data-act="undelete-one"]`)
expect((await result('已恢复 1 件')).startsWith('已恢复 1 件，现在是“已下架”'), 'one restored, off sale')
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=menu-deleted] tr.mx-row').length === 11)
await owner.locator(`${tid('del-row-' + extra[1])} input[type=checkbox]`).check()
await owner.locator(`${tid('del-row-' + extra[2])} input[type=checkbox]`).check()
await owner.click(`${tid('menu-del-bulk')} [data-act="undelete"]`)
expect((await result('已恢复 2 件')).startsWith('已恢复 2 件'), 'two restored')
await owner.waitForFunction(() => document.querySelectorAll('[data-testid=menu-deleted] tr.mx-row').length === 9)
for (const id of extra.slice(0, 3)) {
  const it = await itemOf(id)
  expect(it && it.published === false, `restored ${id} is off sale`)
}
await owner.selectOption(tid('menu-status'), 'draft')
await owner.waitForFunction(() => document.querySelectorAll('tr.mx-row').length === 3)
// one deleted again from its 更多 menu, with the new words
await owner.click(tid('item-more-' + extra[0]))
await owner.click(`${tid('item-menu')} [data-act="archive-one"]`)
expect((await result('已删除 1 件')) === '已删除 1 件。', 'one deleted from its menu')
await api('POST', B + '/items/bulk', { ids: extra, action: 'archive' })
step('删除 twelve, 已删除 says 店长 owner1 deleted them, 恢复 one and two brings them back as 已下架, 删除 from the 更多 menu')

expect(errors.length === 0, errors.join('\n'))
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
