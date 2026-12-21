// Exports the mockups of docs/FAIL_WASTE_STATS_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../fail-waste-stats-screens')
const names = { f1: '01-close-back', f2: '02-waste-list', f3: '03-stats-waste', f4: '04-stats-failed', f5: '05-stats-overview', f6: '06-phone' }
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1300, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
