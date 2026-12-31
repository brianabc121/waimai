// Exports the mockups of docs/COURIER_PICKUP_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../courier-pickup-screens')
const names = {
  f1: '01-book-sheet', f2: '02-dispatch', f3: '03-hand-over', f4: '04-orders-list',
  f5: '05-order-detail', f6: '06-kitchen-expo', f7: '07-flow', f8: '08-fee-and-take',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
