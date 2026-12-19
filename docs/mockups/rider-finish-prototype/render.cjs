// Exports the mockups of docs/RIDER_FINISH_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../rider-finish-screens')
const names = { f1: '01-assign-change', f2: '02-finish-pick', f3: '03-finish-list', f4: '04-finish-not-delivered', f5: '05-finish-diff', f6: '06-money-flow' }
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1100, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
