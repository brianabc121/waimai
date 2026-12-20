// Exports the mockups of docs/STORE_THEME_DESIGN.md: node render.cjs [ids...]
// Pass 1 draws the seven template phones into thumbs/ (the market, preview
// and editor pages show them); pass 2 exports every frame.
const fs = require('fs')
const path = require('path')
const { chromium } = require('playwright')
const out = path.join(__dirname, '../store-theme-screens')
const thumbs = path.join(__dirname, 'thumbs')
const names = {
  f1: '01-overview', f2: '02-api-levels', f3: '03-market', f4: '04-preview', f5: '05-editor', f6: '06-mine',
  f7: '07-classic', f8: '08-gallery', f9: '09-quick', f10: '10-story', f11: '11-mart', f12: '12-night', f13: '13-tablet',
  f14: '14-pipeline', f15: '15-review', f16: '16-guard',
}
const phones = ['classic', 'gallery', 'quick', 'story', 'mart', 'night', 'tablet']
const only = process.argv.slice(2)
;(async () => {
  fs.mkdirSync(out, { recursive: true })
  fs.mkdirSync(thumbs, { recursive: true })
  const b = await chromium.launch()
  const file = 'file://' + path.join(__dirname, 'index.html')
  const p1 = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 2 })
  await p1.goto(file)
  await p1.waitForLoadState('networkidle')
  for (const k of phones) await p1.locator('#ph-' + k).screenshot({ path: path.join(thumbs, k + '.png') })
  const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 2 })
  await p.goto(file)
  await p.waitForLoadState('networkidle')
  for (const [id, name] of Object.entries(names)) {
    if (only.length && !only.includes(id)) continue
    if (await p.locator('#' + id).count() === 0) continue
    await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  }
  await b.close()
})()
