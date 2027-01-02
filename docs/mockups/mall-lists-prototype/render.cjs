// Exports the mockups of docs/MALL_LISTS_DESIGN.md: node render.cjs [i0 i1 …]
const path = require('path')
const { chromium } = require('playwright')
const out = process.env.OUT || path.join(__dirname, '../mall-lists-screens')
const names = { i0: '00-now', i1: '01-before-after', i2: '02-service-phone', i3: '03-service-cards', i4: '04-service-pc', i5: '05-ship-phone', i6: '06-ship-pc', i7: '07-options' }
;(async () => {
  const b = await chromium.launch()
  const p = await b.newPage({ viewport: { width: 1400, height: 1000 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  p.on('pageerror', e => { console.error(e.message); process.exitCode = 1 })
  await p.goto('file://' + path.join(__dirname, 'index.html'), { waitUntil: 'load' })
  const pick = process.argv.slice(2)
  for (const [id, name] of Object.entries(names)) if (!pick.length || pick.includes(id)) await p.locator('#' + id).screenshot({ path: path.join(out, name + '.png') })
  // how much one screen shows (the numbers in §3 of the document)
  console.log(await p.evaluate(() => ['i2', 'i5'].map(id => { const s = document.querySelector(`#${id} .scr`), t = s.getBoundingClientRect().top
    return [...s.querySelectorAll('.list > div')].map(e => { const r = e.getBoundingClientRect(); return [Math.round(r.top - t), Math.round(r.height)] }) })))
  await b.close()
})()
