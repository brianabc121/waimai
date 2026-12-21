// Exports the mockups of docs/DELIVERY_FAIL_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../delivery-fail-screens')
const names = {
  f1: '01-rider-wait', f2: '02-customer', f3: '03-dispatch-failed', f4: '04-close-dialog',
  f5: '05-courier-failed', f6: '06-fail-record', f7: '07-flow',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1200, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
