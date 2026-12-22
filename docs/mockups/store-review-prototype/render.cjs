// Exports the mockups of docs/STORE_REVIEW_DESIGN.md: node render.cjs
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../store-review-screens')
const names = {
  f1: '01-write-review', f2: '02-delete-review', f3: '03-store-reviews-phone', f4: '04-store-reviews-pc',
  f5: '05-template-colours', f6: '06-my-reviews', f7: '07-rules', f8: '08-admin-removed',
}
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1800, height: 900 }, deviceScaleFactor: 2 })
  await p.goto('file://' + path.join(__dirname, 'index.html'))
  for (const [id, name] of Object.entries(names)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  await b.close()
})()
