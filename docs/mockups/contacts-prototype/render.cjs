// 导出效果图：node render.cjs（全部）或 node render.cjs 1 3。环境变量：OUT 输出目录，FONT 额外的字体样式文件
const path = require('path'), { mkdirSync } = require('fs'), { chromium } = require('playwright')
const shots = { 1: ['01-phone-three-tabs'], 2: ['02-phone-strangers'], 3: ['03-pc-contacts-1707', 1707, 900], 4: ['04-pc-groups-1707', 1707, 900], 5: ['05-pc-strangers-2560', 2560, 1300], 6: ['06-phone-cards'], 7: ['07-phone-privacy-empty'], 8: ['08-entry-a-b'] }
const only = process.argv.slice(2), out = process.env.OUT || path.resolve(__dirname, '../contacts-screens')
mkdirSync(out, { recursive: true })
;(async () => {
  const b = await chromium.launch()
  for (const [k, [name, w, h]] of Object.entries(shots)) {
    if (only.length && !only.includes(k)) continue
    const p = await b.newPage({ viewport: { width: w || ([6, 7].includes(+k) ? 910 : 1340), height: h || 400 }, deviceScaleFactor: w ? 1 : 1.5 })
    p.on('pageerror', e => console.error('page error', e.message))
    await p.goto('file://' + path.join(__dirname, 'index.html') + `?s=${k}&w=${w || ''}&h=${h || ''}`)
    if (process.env.FONT) await p.addStyleTag({ url: 'file://' + process.env.FONT })
    await p.waitForTimeout(400); await p.evaluate(() => document.fonts.ready)
    await p.screenshot({ path: path.join(out, name + '.png'), fullPage: true })
    await p.close(); console.log(name)
  }
  await b.close()
})()
