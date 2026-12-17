// 把效果图原型导出成 PNG（docs/IM_UX_DESIGN.md 开头的效果图表）。
//
//   node docs/mockups/im-ux-prototype/render.cjs [编号…]
//
// 输出 docs/mockups/im-ux-screens/NN-xxx.png，2 倍像素，再用 Python Pillow 压成 256 色（没装就保留原图）。
// 要 Playwright（Chromium）和中文字体。
const path = require('path')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')

const names = ['inbox', 'chat', 'menu-recall', 'photos', 'voice', 'info', 'search',
  'push-app', 'offline', 'desktop', 'same-shell', 'desk', 'architecture']
const only = process.argv.slice(2).map(Number)
const dsf = Number(process.env.DSF || 2)
const out = process.env.OUT || path.resolve(__dirname, '../im-ux-screens')

;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1460, height: 400 }, deviceScaleFactor: dsf })
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    const url = 'file://' + path.join(__dirname, 'index.html') + '?s=' + i
    await page.goto(url)
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(150)
    const file = path.join(out, String(i).padStart(2, '0') + '-' + names[i - 1] + '.png')
    await page.screenshot({ path: file, fullPage: true })
    try {
      execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f, optimize=True)', file])
    } catch (e) { /* 没有 Pillow 就保留原图 */ }
    console.log(file)
  }
  await browser.close()
})()
