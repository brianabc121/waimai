// 把效果图里的“河马小胖”导出成系统自带的表情和演示动图（docs/STICKER_DESIGN.md 第 16 节）。
//
//   node docs/mockups/sticker-prototype/render.cjs
//
// 输出：
//   internal/app/assets/stickers/hippo/NN.webp  自带表情 24 个，240×240 透明底 WebP
//   cmd/seed/assets/stickers/NN.gif              演示动图 22 个，240×240 GIF（演示数据上传用）
//
// 要 Playwright（Chromium）、ffmpeg（libwebp）和中文字体（文泉驿正黑或思源黑体）。
// 图形和动法都从 index.html、sticker.css 里读，改了效果图再跑一次就行。
const fs = require('fs')
const os = require('os')
const path = require('path')
const { execFileSync } = require('child_process')
const { chromium } = require('playwright')

const root = path.resolve(__dirname, '../..')
const html = fs.readFileSync(path.join(__dirname, 'index.html'), 'utf8')
const css = fs.readFileSync(path.join(__dirname, 'sticker.css'), 'utf8')
// hp()、B、G 三段代码
const code = html.slice(html.indexOf("const INK = '#3b1f14'"), html.indexOf('const BN = Object.keys(B)')) +
  html.slice(html.indexOf('const G = {'), html.indexOf('const gif = (n'))
const bg = {}
for (const m of css.matchAll(/\.(g[1-9]) \{ background:linear-gradient\(135deg,(#[0-9a-f]{6}),(#[0-9a-f]{6})\); \}/g)) bg[m[1]] = [m[2], m[3]]

// 动法：每一帧的变换（和 sticker.css 的 @keyframes 一样，缓动用正弦近似 ease-in-out）
const wave = (p) => (1 - Math.cos(2 * Math.PI * p)) / 2 // 0 → 1 → 0
const moves = {
  'a-bounce': { ms: 1000, at: (p) => `translateY(${-8 * wave(p)}%)` },
  'a-shake': { ms: 1000, at: (p) => { const q = (p * 2) % 1; return `rotate(${6 * Math.sin(2 * Math.PI * q) * -1}deg)` } },
  'a-pulse': { ms: 1200, at: (p) => `scale(${1 + 0.08 * wave(p)})` },
  'a-tilt': { ms: 1400, at: (p) => `rotate(${-4 + 8 * wave(p)}deg)` },
}
const fps = 12

function ffmpeg(args) {
  execFileSync('ffmpeg', ['-nostdin', '-v', 'error', '-y', ...args], { stdio: 'inherit' })
}

;(async () => {
  const browser = await chromium.launch()
  const page = await browser.newPage({ viewport: { width: 240, height: 240 }, deviceScaleFactor: 1 })
  await page.setContent(`<!doctype html><html><head><style>
    html,body{margin:0;background:transparent}
    #s{width:240px;height:240px;display:grid;place-items:center;overflow:hidden}
    #s svg{width:232px;height:240px;display:block;transform-origin:50% 60%}
  </style></head><body><div id="s"></div><script>${code}; window.B = B; window.G = G; window.hp = hp</script></body></html>`)
  await page.evaluate(() => document.fonts.ready)
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'hippo-'))

  // 自带表情
  const outS = path.join(root, 'internal/app/assets/stickers/hippo')
  fs.mkdirSync(outS, { recursive: true })
  const names = await page.evaluate(() => Object.keys(window.B))
  for (const [i, name] of names.entries()) {
    await page.evaluate((n) => { const s = document.getElementById('s'); s.style.background = 'transparent'; s.innerHTML = window.hp(window.B[n], n) }, name)
    const png = path.join(tmp, `s${i}.png`)
    await page.locator('#s').screenshot({ path: png, omitBackground: true })
    const out = path.join(outS, `${String(i + 1).padStart(2, '0')}.webp`)
    ffmpeg(['-i', png, '-map_metadata', '-1', '-c:v', 'libwebp', '-q:v', '88', '-f', 'webp', out])
    console.log(out, name, fs.statSync(out).size)
  }

  // 演示动图
  const outG = path.join(root, 'cmd/seed/assets/stickers')
  fs.mkdirSync(outG, { recursive: true })
  const gifs = await page.evaluate(() => Object.entries(window.G))
  const list = []
  for (const [i, [name, [g, move, look]]] of gifs.entries()) {
    const [c1, c2] = bg[g]
    const mv = moves[move]
    const n = Math.round((mv.ms / 1000) * fps)
    const dir = path.join(tmp, `g${i}`)
    fs.mkdirSync(dir)
    for (let f = 0; f < n; f++) {
      await page.evaluate(({ look, name, c1, c2, tf }) => {
        const s = document.getElementById('s')
        s.style.background = `linear-gradient(135deg,${c1},${c2})`
        s.innerHTML = window.hp(look, name)
        s.firstElementChild.style.transform = tf
      }, { look, name, c1, c2, tf: mv.at(f / n) })
      await page.locator('#s').screenshot({ path: path.join(dir, `${String(f).padStart(3, '0')}.png`) })
    }
    const file = `${String(i + 1).padStart(2, '0')}.gif`
    const out = path.join(outG, file)
    ffmpeg(['-framerate', String(fps), '-i', path.join(dir, '%03d.png'), '-vf',
      'split[a][b];[a]palettegen=max_colors=96[p];[b][p]paletteuse=dither=bayer:bayer_scale=4', '-loop', '0', '-f', 'gif', out])
    list.push({ file, name })
    console.log(out, name, fs.statSync(out).size)
  }
  fs.writeFileSync(path.join(outG, 'list.json'), JSON.stringify(list, null, 1) + '\n')
  await browser.close()
  fs.rmSync(tmp, { recursive: true, force: true })
})()
