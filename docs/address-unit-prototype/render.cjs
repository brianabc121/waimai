// 把效果图原型导出成 PNG：node render.cjs [编号…]，输出到 OUT（默认 ../address-unit-screens）。
const path = require('path')
const { mkdirSync } = require('fs')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')
const names = ['now', 'rules', 'desk-typing', 'desk-picked', 'customer']
const widths = { 1: 1340, 2: 1260, 5: 980 }
const only = process.argv.slice(2).map(Number)
const out = process.env.OUT || path.resolve(__dirname, '../address-unit-screens')
mkdirSync(out, { recursive: true })
;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1300, height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    await page.setViewportSize({ width: widths[i] || 1300, height: 400 })
    await page.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i)
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(300)
    const file = path.join(out, String(i - 1).padStart(2, '0') + '-' + names[i - 1] + '.png')
    await page.screenshot({ path: file, fullPage: true })
    if (!process.env.RAW) try { execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f, optimize=True)', file]) } catch (e) {}
    console.log(file)
  }
  await browser.close()
})()
