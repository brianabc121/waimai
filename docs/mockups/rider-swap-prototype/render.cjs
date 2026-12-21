// Exports the mockups of docs/RIDER_SWAP_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../rider-swap-screens')
const names = {
  f1: '01-rider-report', f2: '02-dispatch-alert', f3: '03-swap-dialog', f4: '04-new-rider',
  f5: '05-customer', f6: '06-dispatch-after', f7: '07-record', f8: '08-flow',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1200, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
