// 切换城市 效果图：在真页面（黄页，演示数据）上画出新的小窗。
// 用法：服务起在 BASE_URL，node render.cjs <输出文件夹>
const { chromium } = require('playwright')
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const OUT = process.argv[2] || '.'

const I = {
  pin: (s = 20) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z"/><circle cx="12" cy="10" r="2.6"/></svg>`,
  find: `<svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5"/><path d="m15.5 15.5 5 5"/></svg>`,
  ok: `<svg class="ok" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>`,
  x: `<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg>`,
}
const CSS = `
.cz { --g1: #f4cf73; --g2: #e6c584; --cream: #fbf3e5; color: var(--ink); text-align: start; font-size: 14px; line-height: 1.45; background: var(--cream); overflow: hidden; }
.cz * { box-sizing: border-box; }
.cz button { font: inherit; min-height: 0; cursor: pointer; color: inherit; }
.cz svg { flex: none; }
/* 红色头：七宝纹 + 楼群剪影 */
.cz-top { position: relative; background: var(--red-bg); color: #fff; padding: 16px 18px 18px; display: grid; gap: 14px; }
.cz-top::after { content: ""; position: absolute; inset-inline: 0; bottom: 0; height: 3px; background: linear-gradient(90deg, #f4cf73, #d9a441 50%, #f4cf73); }
.cz-sky { position: absolute; inset-inline-end: 0; bottom: 3px; color: #f4cf73; opacity: .34; pointer-events: none; -webkit-mask-image: linear-gradient(90deg, transparent, #000 38%); mask-image: linear-gradient(90deg, transparent, #000 38%); }
.cz-h { position: relative; display: flex; align-items: center; gap: 14px; }
.cz-h > b { font-size: 17px; font-weight: 700; white-space: nowrap; letter-spacing: .5px; }
.cz-h .sp { flex: 1; }
.cz-x { width: 30px; height: 30px; border: 0; border-radius: 50%; background: rgba(255,246,227,.16); color: #fff !important; display: grid; place-items: center; padding: 0; }
.cz-now { position: relative; display: grid; gap: 3px; justify-items: start; }
.cz-now small { color: #f6d98e; font-size: 13px; display: inline-flex; align-items: center; gap: 4px; }
.cz-now > div { display: flex; align-items: center; gap: 10px; }
.cz-now > div b { font-size: 27px; font-weight: 800; line-height: 1.2; }
.cz-tag { font-size: 12px; font-weight: 700; line-height: 1; padding: 5px 9px 5px 7px; border-radius: 999px; background: linear-gradient(180deg, #fbe2a0, #f0c462); color: #7c2016; display: inline-flex; gap: 3px; align-items: center; white-space: nowrap; }
.cz-find { position: relative; display: flex; align-items: center; gap: 8px; height: 38px; padding: 0 14px; border-radius: 999px; background: #fffaf2; color: #8d7868; font-size: 14px; }
.cz-find.on { color: var(--ink); box-shadow: 0 0 0 2px #f4cf73; }
.cz-find.on svg { color: var(--red); }
.cz-find i { width: 1.5px; height: 17px; background: var(--red); margin-inline-start: -6px; }
.cz-quick { position: relative; display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.cz-quick small { color: #f3d9b4; font-size: 12.5px; margin-inline-start: 8px; }
.cz-quick button { height: 32px; border: 0; border-radius: 999px; padding: 0 13px; background: rgba(255,246,227,.14); box-shadow: inset 0 0 0 1px rgba(244,207,115,.45); color: #fff6e3; display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
.cz-quick .me { background: linear-gradient(180deg, #fbe2a0, #f0c462); color: #7c2016 !important; box-shadow: none; font-weight: 700; padding-inline-start: 9px; }
/* 下半部分 */
.cz-b { padding: 16px 18px; display: grid; gap: 12px; }
.cz-sec { display: flex; align-items: center; gap: 8px; font-size: 14.5px; font-weight: 700; }
.cz-sec::before { content: ""; width: 4px; height: 15px; border-radius: 2px; background: var(--red); }
.cz-sec em { margin-inline-start: auto; font-style: normal; font-weight: 400; color: var(--muted); font-size: 13px; }
.cz-sec em b { color: var(--red); font-size: 16px; }
.cz-places { display: flex; flex-wrap: wrap; gap: 7px; }
.cz-places span { background: #fffdf8; box-shadow: inset 0 0 0 1px #ecd6a6, 0 1px 3px rgba(120,70,20,.07); border-radius: 9px; padding: 6px 10px; font-size: 14px; color: #4b2c1c; }
.cz-none { display: flex; align-items: center; gap: 12px; border: 1px dashed #dfc28c; border-radius: 12px; padding: 12px 14px; color: #6f5848; font-size: 13px; background: rgba(251,231,179,.22); }
.cz-none svg { color: #c08a2c; }
.cz-foot { color: #7b6657; font-size: 12.5px; background: #f4e8d3; padding: 10px 18px 11px; display: flex; align-items: center; gap: 6px; }
.cz-foot svg { color: #b98a3c; }
.cz-cols { display: grid; grid-template-columns: 136px 178px minmax(0, 1fr); align-items: stretch; }
.cz-cols > div { padding-bottom: 14px; min-width: 0; }
.cz-cols h4 { margin: 0; height: 38px; display: flex; align-items: center; font-size: 12.5px; font-weight: 600; color: #8f6d4a; letter-spacing: 1px; }
.cz-k1 { background: #f1e2c8; } .cz-k2 { background: #f7ecd9; } .cz-k3 { background: var(--cream); }
.cz-k1 h4, .cz-k2 h4 { padding: 0 16px 0 18px; } .cz-k3 h4 { padding: 0 16px; }
.cz-i { position: relative; width: 100%; border: 0; background: none; min-height: 42px !important; padding: 6px 14px 6px 18px; display: flex; align-items: center; justify-content: space-between; gap: 8px; text-align: start; color: #5b4232 !important; font-size: 14.5px !important; line-height: 1.3; }
.cz-i small { flex: none; color: #a0846a; font-size: 12.5px; }
.cz-i.on { color: var(--red) !important; font-weight: 700 !important; }
.cz-k1 .cz-i.on { background: #f7ecd9; } .cz-k2 .cz-i.on { background: var(--cream); }
.cz-i.on::before { content: ""; position: absolute; inset-inline-start: 0; top: 10px; bottom: 10px; width: 4px; border-radius: 0 3px 3px 0; background: var(--red); }
.cz-i.on small { color: var(--red); font-weight: 400; }
.cz-i .go { color: var(--red); font-weight: 400; }
.cz-g { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; padding: 0 16px; align-content: start; }
.cz-c { border: 0; background: #fffdf8; box-shadow: inset 0 0 0 1px #eddcbd, 0 2px 6px rgba(120,70,20,.06); border-radius: 12px; padding: 9px 11px 9px 13px; text-align: start; display: flex; align-items: center; gap: 8px; min-height: 58px !important; }
.cz-c > span { flex: 1; display: grid; gap: 1px; min-width: 0; }
.cz-c b { font-size: 15.5px; font-weight: 700; line-height: 1.3; }
.cz-c small { color: var(--muted); font-size: 12.5px; display: flex; align-items: center; gap: 3px; }
.cz-c small.me { color: #a8661d; font-weight: 600; }
.cz-c > i { flex: none; width: 24px; height: 24px; border-radius: 50%; display: grid; place-items: center; background: var(--red); color: #ffe9b0; }
.cz-c > i svg { width: 14px; height: 14px; }
.cz-c.hov { box-shadow: inset 0 0 0 1.5px #dba94a, 0 6px 14px rgba(120,70,20,.14); }
.cz-c.on { background: linear-gradient(135deg, #fdeec6, #f8d98c); box-shadow: inset 0 0 0 1.5px #dba94a; }
.cz-c.on b { color: var(--red-deep); } .cz-c.on small { color: #7b4a2a; }
.cz-c.more { cursor: default; background: rgba(251,231,179,.2); box-shadow: none; border: 1px dashed #dfc28c; } .cz-c.more b { font-size: 13.5px; font-weight: 600; color: #8a6a3c; }
.cz-c em { font-style: normal; color: #8a6a4c; font-size: 12.5px; white-space: nowrap; } .cz-c em b { color: var(--red); font-size: 15px; }

.cz-list { display: grid; gap: 10px; align-content: start; }
.cz-mid { position: relative; display: flex; align-items: flex-end; gap: 12px; }
.cz-mid .cz-quick { margin-inline-start: auto; }
.cz-c mark { background: #fbe2a0; color: #7c2016; font-weight: 700; border-radius: 3px; padding: 0 2px; }
/* 电脑：挂在城市按钮下面 */
.cz.pop { position: absolute; z-index: 60; border-radius: 18px; box-shadow: 0 18px 48px rgba(70,25,10,.34), 0 0 0 1px rgba(143,37,27,.25); }
.cz-tip { position: absolute; z-index: 61; width: 16px; height: 16px; background: #94281d; transform: rotate(45deg); border-radius: 3px 0 0 0; }
/* 手机：从底下升起 */
.czm { position: fixed; inset: 0; z-index: 90; background: rgba(40,16,8,.5); display: flex; align-items: flex-end; }
.czm .cz { width: 100%; border-radius: 22px 22px 0 0; display: flex; flex-direction: column; }
.czm .cz-top { padding: 9px 16px 17px; }
.czm .grab { width: 38px; height: 4px; border-radius: 2px; background: rgba(255,246,227,.45); margin: 0 auto -6px; }
.czm .cz-find { height: 42px; }
.czm .cz-b { padding: 16px; }
.czm .cz-foot { padding: 12px 16px 24px; }
.czm .cz-list { padding: 12px 16px 24px; }
.czm .cz-c { min-height: 64px !important; } .czm .cz-c b { font-size: 16px; }
.czm .cz-cols { flex: 1; min-height: 0; grid-template-columns: 88px 124px minmax(0, 1fr); }
.czm .cz-cols h4 { padding: 0 12px; }
.czm .cz-i { padding: 7px 10px 7px 12px; min-height: 46px !important; }
.czm .cz-k1 .cz-i small { display: none; }
.czm .cz-g { grid-template-columns: 1fr; padding: 0 12px; gap: 9px; }
.czm .cz-c { min-height: 56px !important; }
.czm .cz-c b { font-size: 15px; }
.czm .cz-foot { align-items: flex-start; line-height: 1.5; } .czm .cz-foot svg { margin-top: 2px; }
.cz-tabs { display: flex; gap: 8px; overflow: hidden; padding: 14px 0 2px 16px; }
.cz-tabs button { flex: none; height: 34px; padding: 0 14px; border: 0; border-radius: 999px; background: #fffdf8; box-shadow: inset 0 0 0 1px #e6d0a4; color: #5b4636; }
.cz-tabs button.on { background: var(--red); box-shadow: none; color: #fff; font-weight: 700; }
`
const sky = (w = 250) => `<svg class="cz-sky" viewBox="0 0 250 84" width="${w}" height="${w * 84 / 250}" fill="currentColor"><path d="M0 84V60h14V46h16v38zM34 84V34l9-6 9 6v50zM56 84V52h18v32zM78 84V24h6V12h3V2h2v10h3v12h6v60zM102 84V44h16V36h8v48zM130 84V20c0-6 20-6 20 0v64zM154 84V50h16v34zM174 84V30l18-10v64zM196 84V56h16v28zM216 84V40h6v-8h8v8h6v44zM240 84V58h10v26z" opacity=".55"/><g stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.4 4" opacity=".9"><path d="M40 40v40M46 40v40M84 30v50M92 30v50M136 26v54M144 26v54M181 32v48M187 32v48M223 46v34M229 46v34"/></g></svg>`
const clock = `<svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/></svg>`
const info = `<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.6v.1"/></svg>`
const shop = `<svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"><path d="M4 10v10h16V10M3 10l2-6h14l2 6a3 3 0 0 1-6 0 3 3 0 0 1-6 0 3 3 0 0 1-6 0zM9.500 20v-5h5v5"/></svg>`
const item = (name, k, on) => `<button class="cz-i ${on ? 'on' : ''}">${name}<small>${k}</small></button>`
const city = (name, k, o = {}) => `<button class="cz-c ${o.on ? 'on' : ''} ${o.hov ? 'hov' : ''}"><span><b>${name}</b><small class="${o.me ? 'me' : ''}">${o.me ? I.pin(12) + '你在这里 · ' : ''}${k} 家店</small></span>${o.on ? `<i>${I.ok}</i>` : ''}</button>`
const more = `<div class="cz-c more"><span><b>更多城市</b><small>有店入驻后自动出现</small></span></div>`
const x = `<button class="cz-x">${I.x}</button>`
const head = (right = '') => `<div class="cz-h"><b>切换城市</b><span class="sp"></span>${right}${x}</div>`
const foot = `<div class="cz-foot">${info}<span>看的是所选城市附近 100 公里，不会改收货地址</span></div>`
const now = (name, path, tag) => `<div class="cz-now"><small>正在看 · ${path}</small><div><b>${name}</b>${tag ? `<span class="cz-tag">${I.pin(13)}你在这里</span>` : ''}</div></div>`
const back = `<div class="cz-quick"><button class="me">${I.pin(16)}回到我所在的 Makati</button></div>`
const find = `<div class="cz-find" style="flex:1;max-width:270px">${I.find}搜国家、省、市</div>`
const findPh = `<div class="cz-find">${I.find}搜国家、省、市</div>`
const cols = (k1, k2, k3) => `<div class="cz-cols"><div class="cz-k1"><h4>国家</h4>${k1}</div><div class="cz-k2"><h4>省</h4>${k2}</div><div class="cz-k3"><h4>市</h4><div class="cz-g">${k3}</div></div></div>`

const oneCols = o => cols(item('菲律宾', 5, 1), item('Metro Manila', 5, 1),
  city('Makati', 12, { on: 1 }) + city('Pasay', 3, { hov: o }) + city('Manila', 2) + city('Quezon City', 2) + city('Taguig', 1) + more)
const manyCols = o => cols(item('菲律宾', 14, 1) + item('柬埔寨', 2) + item('泰国', 3) + item('缅甸', 2) + item('阿联酋', 1),
  item('Metro Manila', 5) + item('Cebu', 4, 1) + item('Pampanga', 2) + item('Davao del Sur', 1) + item('Benguet', 1) + item('Iloilo', 1),
  city('Cebu City', 8, { on: 1 }) + city('Mandaue', 3, { hov: o }) + city('Lapu-Lapu', 2) + city('Talisay', 1))

const popOne = `<div class="cz pop" style="width:690px"><div class="cz-top">${sky(215)}${head(find)}${now('Makati', '菲律宾 / Metro Manila', 1)}</div>${oneCols(1)}${foot}</div>`
const popMany = `<div class="cz pop" style="width:690px"><div class="cz-top">${sky(215).replace('<svg ', '<svg style="inset-inline-end:205px;-webkit-mask-image:linear-gradient(90deg,transparent,#000 30%,#000 75%,transparent)" ')}${head(find)}<div class="cz-mid">${now('Cebu City', '菲律宾 / Cebu')}${back}</div></div>${manyCols(1)}${foot}</div>`
const sheet = (top, body, h, w = 200) => `<div class="czm"><div class="cz" style="${h ? `height:${h}px` : ''}"><div class="cz-top">${w ? sky(w) : ''}<div class="grab"></div>${head()}${top}</div>${body}</div></div>`
const phOne = sheet(findPh + now('Makati', '菲律宾 / Metro Manila', 1), oneCols(0) + foot, 720)
const phMany = sheet(findPh + `<div style="position:relative;display:grid;gap:10px;justify-items:start">${now('Cebu City', '菲律宾 / Cebu')}${back}</div>`, manyCols(0) + foot, 720)
const hit = (name, path, k) => `<button class="cz-c"><span><b>${name}</b><small style="display:block">${path}</small></span><em><b>${k}</b> 家店</em></button>`
const phFind = sheet(`<div class="cz-find on">${I.find}Pa<i></i></div>`, `<div class="cz-list">${hit('<mark>Pa</mark>say', '菲律宾 / Metro Manila', 3)}${hit('<mark>Pa</mark>ttaya', '泰国 / Chon Buri', 4)}${hit('Angeles', '菲律宾 / <mark>Pa</mark>mpanga', 6)}${hit('San Fernando', '菲律宾 / <mark>Pa</mark>mpanga', 2)}</div>`, 720, 0)

;(async () => {
  const b = await chromium.launch()
  const open = async (vp, path) => {
    const c = await b.newContext({ viewport: vp, locale: 'zh-CN', deviceScaleFactor: 2 })
    await c.addInitScript(() => localStorage.setItem('plaza_city', '1'))
    const p = await c.newPage()
    await p.goto(BASE + path); await p.waitForSelector('.pzt-city, .pz-where'); await p.waitForTimeout(1500)
    await p.addStyleTag({ content: CSS })
    return p
  }
  const pc = { width: 1440, height: 900 }, ph = { width: 390, height: 844 }
  let p = await open(pc, '/directory')
  const put = html => p.evaluate(html => {
    document.querySelectorAll('.cz.pop, .cz-tip').forEach(e => e.remove())
    const btn = document.querySelector('.pzt-city'), r = btn.getBoundingClientRect()
    btn.style.boxShadow = 'inset 0 0 0 1.5px var(--ink)'
    const d = document.createElement('div'); d.innerHTML = html
    const e = d.firstElementChild; e.style.left = r.left + 'px'; e.style.top = r.bottom + 11 + 'px'
    const tip = document.createElement('i'); tip.className = 'cz-tip'; tip.style.left = r.left + 46 + 'px'; tip.style.top = r.bottom + 5 + 'px'
    ;(document.querySelector('.pzf') || document.body).append(tip)
    ;(document.querySelector('.pzf') || document.body).append(e)
  }, html)
  const rename = to => p.evaluate(to => {
    const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
    for (let n; (n = w.nextNode());) if (n.data.includes('Makati')) n.data = n.data.replaceAll('Makati', to)
  }, to)
  await put(popOne); await p.screenshot({ path: `${OUT}/01-电脑版.png` })
  await rename('Cebu City'); await put(popMany); await p.screenshot({ path: `${OUT}/02-电脑版-城市多了以后.png` })
  const shots = []
  for (const [html, name] of [[phOne, 'Makati'], [phMany, 'Cebu City'], [phFind, 'Cebu City']]) {
    p = await open(ph, '/directory')
    if (name !== 'Makati') await rename(name)
    await p.addStyleTag({ content: '.fh-fab { display: none !important }' })
    await p.evaluate(h => { const d = document.createElement('div'); d.innerHTML = h; (document.querySelector('.pzf') || document.body).append(d) }, html)
    shots.push((await p.screenshot()).toString('base64'))
  }
  const c = await b.newContext({ viewport: { width: 1330, height: 960 }, deviceScaleFactor: 2 })
  p = await c.newPage()
  await p.setContent(`<body style="margin:0;background:#efe6d8;font-family:system-ui,'Noto Sans CJK SC',sans-serif;color:#3b1f14"><div style="display:flex;gap:50px;padding:30px 30px">${
    ['现在：只有菲律宾', '城市多了以后', '搜索：国家、省、市都能搜'].map((t, i) => `<div><div style="font-size:19px;font-weight:700;margin:0 0 14px 4px">${t}</div><img style="width:390px;display:block;border-radius:30px;box-shadow:0 10px 30px rgba(60,30,10,.22)" src="data:image/png;base64,${shots[i]}"></div>`).join('')}</div>`)
  await p.waitForTimeout(300)
  await p.screenshot({ path: `${OUT}/03-手机版.png` })
  await b.close()
})()
