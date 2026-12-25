// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）
// 环境变量：OUT 输出目录（默认 ../helper-screens），DSF 缩放（默认 2），RAW=1 不压缩
const path = require('path')
const { mkdirSync } = require('fs')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')

const names = ['customer-phone', 'customer-guide', 'customer-close', 'merchant-pc', 'merchant-guide', 'merchant-phone', 'dock', 'flow', 'admin', 'catalog', 'hippo', 'customer-idle', 'merchant-idle', 'idle-rules']
const only = process.argv.slice(2).map(Number)
const out = process.env.OUT || path.resolve(__dirname, '../helper-screens')
mkdirSync(out, { recursive: true })

;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 1400, height: 400 }, deviceScaleFactor: Number(process.env.DSF || 2) })
  page.on('pageerror', e => console.error('page error', e.message))
  page.on('console', m => { if (m.type() === 'error') console.error('console', m.text()) })
  for (let i = 1; i <= names.length; i++) {
    if (only.length && !only.includes(i)) continue
    await page.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i)
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(300)
    const frame = await page.$('.frame.show')
    const box = await frame.boundingBox()
    await page.setViewportSize({ width: Math.ceil(box.width), height: 400 })
    await page.waitForTimeout(100)
    const file = path.join(out, String(i).padStart(2, '0') + '-' + names[i - 1] + '.png')
    await (await page.$('.frame.show')).screenshot({ path: file })
    if (!process.env.RAW) {
      try {
        execFileSync('python3', ['-c', 'import sys; from PIL import Image; f = sys.argv[1]; Image.open(f).convert("RGB").quantize(colors=256, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.FLOYDSTEINBERG).save(f)', file])
      } catch (e) {}
    }
    console.log(file)
  }
  await browser.close()
})()
