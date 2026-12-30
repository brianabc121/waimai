// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）。环境变量 OUT 输出目录，DSF 缩放（默认 2）。
const path = require('path')
const { mkdirSync } = require('fs')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')
const names = ['how', 'phone', 'write', 'sizes', 'pc', 'looks', 'manage']
const only = process.argv.slice(2).map(Number)
const out = process.env.OUT || path.resolve(__dirname, '../video-danmaku-screens')
mkdirSync(out, { recursive: true })
;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1480, height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  page.on('pageerror', e => { console.error('page error', e.message); process.exitCode = 1 })
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    await page.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i)
    await page.waitForSelector('body[data-ready]')
    await page.waitForTimeout(150)
    const file = path.join(out, String(i).padStart(2, '0') + '-' + names[i - 1] + '.png')
    await page.screenshot({ path: file, fullPage: true })
    try { execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f, optimize=True)', file]) } catch (e) {}
    console.log(file)
  }
  await browser.close()
})()
