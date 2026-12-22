// Exports the mockups of docs/CHANGE_TO_BALANCE_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../change-to-balance-screens')
const names = {
  f1: '01-customer-checkout', f2: '02-customer-after', f3: '03-delivery-desk', f4: '04-rider-door',
  f5: '05-finish-recon', f6: '06-settings', f7: '07-flow',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1800, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
