// Exports the mockups of docs/MERCHANT_FEATURES_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../merchant-features-screens')
const names = {
  f0: '00-now-menu', f1: '01-basic-menu', f2: '02-features-page', f3: '03-turn-on', f4: '04-turn-off',
  f5: '05-suggest', f6: '06-staff-side', f7: '07-hq', f8: '08-admin', f9: '09-phone', f10: '10-flow', f11: '11-settings',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  await p.waitForLoadState('networkidle')
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
