// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）
// 环境变量：OUT 输出目录（默认 ../inventory-form-screens），DSF 缩放（默认 2），RAW=1 不压缩
const path = require('path')
const { mkdirSync } = require('fs')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')

const names = ['research', 'entry', 'receive-order', 'receive-check', 'receive-direct', 'receipts', 'waste', 'count', 'count-sheet', 'make', 'return', 'perms', 'templates', 'template-use', 'template-when', 'pc-now', 'pc-receive', 'pc-tools', 'pc-docs']
const widths = { 1: 1720, 2: 1000, 3: 1000, 4: 1000, 5: 1000, 6: 1720, 7: 1000, 8: 1000, 9: 1720, 10: 1300, 11: 1320, 12: 1720, 13: 1720, 14: 1320, 15: 1720, 16: 1720, 17: 1720, 18: 1720, 19: 1720 }
const only = process.argv.slice(2).map(Number)
const out = process.env.OUT || path.resolve(__dirname, '../inventory-form-screens')
mkdirSync(out, { recursive: true })

;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1420, height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  page.on('pageerror', e => console.error('page error', e.message))
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    await page.setViewportSize({ width: widths[i] || 1420, height: 400 })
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
