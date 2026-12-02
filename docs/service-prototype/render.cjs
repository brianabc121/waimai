// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）
// 环境变量：OUT 输出目录（默认 ../service-screens），DSF 缩放（默认 2），RAW=1 不压缩
const path = require('path')
const { mkdirSync } = require('fs')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')

const names = [
  'industry-template', 'massage-book', 'massage-board', 'massage-visit', 'service-setup',
  'intake-cards', 'class-booking', 'home-service', 'timed-venue', 'model-map',
  'massage-options', 'options-setup',
]
const widths = { 1: 1340, 2: 1340, 3: 1420, 4: 1180, 5: 1420, 6: 1340, 7: 1840, 8: 1340, 9: 1420, 10: 1620, 11: 1340, 12: 1420 }
const only = process.argv.slice(2).map(Number)
const out = process.env.OUT || path.resolve(__dirname, '../service-screens')
mkdirSync(out, { recursive: true })

;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1340, height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    await page.setViewportSize({ width: widths[i] || 1340, height: 400 })
    await page.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i)
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(200)
    const file = path.join(out, String(i).padStart(2, '0') + '-' + names[i - 1] + '.png')
    await page.screenshot({ path: file, fullPage: true })
    if (!process.env.RAW) {
      try {
        execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f, optimize=True)', file])
      } catch (e) {}
    }
    console.log(file)
  }
  await browser.close()
})()
