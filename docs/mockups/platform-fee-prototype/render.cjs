// Exports the mockups of docs/PLATFORM_FEE_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../platform-fee-screens')
const names = {
  f1: '01-admin-rates', f2: '02-admin-merchants', f3: '03-admin-confirm', f4: '04-merchant-fees',
  f5: '05-merchant-pay', f6: '06-merchant-locked', f7: '07-warnings', f8: '08-customer', f9: '09-flow',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1800, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
