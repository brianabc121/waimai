// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）
// 环境变量：OUT 输出目录（默认 ../service-store-screens），DSF 缩放（默认 2），RAW=1 不压缩
const path = require('path'), { mkdirSync } = require('fs'), { execFileSync } = require('child_process')
const { chromium } = require('playwright')
const names = ['now-problems', 'phone-store', 'phone-booking', 'pc-store', 'pc-confirm', 'other-industries']
const widths = [1640, 1340, 1340, 1520, 1520, 1780]
const only = process.argv.slice(2).map(Number), out = process.env.OUT || path.resolve(__dirname, '../service-store-screens')
mkdirSync(out, { recursive: true })
;(async () => {
  const browser = await chromium.launch()
  await Promise.all(names.map(async (n, k) => {
    const i = k + 1
    if (only.length && !only.includes(i)) return
    const page = await browser.newPage({ viewport: { width: widths[k], height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
    page.on('pageerror', e => console.log('图', i, e.message))
    await page.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i)
    await page.evaluate(() => document.fonts.ready)
    const file = path.join(out, `0${i}-${n}.png`)
    await page.screenshot({ path: file, fullPage: true })
    if (!process.env.RAW) execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f, optimize=True)', file])
    console.log(file)
  }))
  await browser.close()
})()
