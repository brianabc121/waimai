// Exports the mockups of docs/BALANCE_FIRST_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../balance-first-screens')
const names = {
  f1: '01-customer-checkout', f2: '02-table-qr', f3: '03-dine-desk', f4: '04-delivery-desk',
  f5: '05-customer-consent', f6: '06-flow',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1800, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
