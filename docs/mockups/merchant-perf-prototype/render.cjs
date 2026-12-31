// 导出效果图：node render.cjs（全部）或 node render.cjs 3 5（只导出第 3、5 张）；OUT 输出目录（默认 ../merchant-perf-screens），DSF 缩放（默认 2）
const path = require('path'), { chromium } = require('playwright')
const names = ['summary', 'open-film', 'release', 'bills', 'kitchen', 'photos', 'requests', 'stock-moves']
const only = process.argv.slice(2).map(Number), out = process.env.OUT || path.resolve(__dirname, '../merchant-perf-screens')
;(async () => { const b = await chromium.launch(), p = await b.newPage({ viewport: { width: 1400, height: 700 }, deviceScaleFactor: Number(process.env.DSF || 2) }); p.on('pageerror', e => console.error(e.message))
  for (let i = 1; i <= names.length; i++) { if (only.length && !only.includes(i)) continue
    await p.goto('file://' + path.join(__dirname, 'index.html') + '?s=' + i); await p.evaluate(() => document.fonts.ready); await p.waitForTimeout(250)
    await (await p.$('.frame.show')).screenshot({ path: path.join(out, String(i).padStart(2, '0') + '-' + names[i - 1] + '.jpg'), type: 'jpeg', quality: 82 }) }
  await b.close() })()
