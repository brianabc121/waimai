// 连锁店模式 · 效果图 08–14（接着 index.html 里的 S[1]–S[7]，用同一套小工具和示意数据 ST）
const stBy = k => ST.find(s => s.k === k)
const ttl = (t, sub) => `<div style="display:flex;align-items:baseline;gap:8px"><b style="font-size:15px">${t}</b>${sub ? `<span class="l-muted">${sub}</span>` : ''}</div>`
const chipS = (k, t) => { const s = stBy(k); return `<span class="l-chipx"><i class="l-dot" style="background:${s.c}"></i>${s.n}${t ? ' · ' + t : ''}</span>` }

// ===================== 08 品牌升到总部、每家店开通品牌（分店） =====================
S[8] = () => {
  const orow = (k, name, url, hrs, plat, stt) => `<div class="l-outlet" style="grid-template-columns:minmax(0,1.5fr) minmax(0,1fr) 110px 76px">${sName(stBy(k), `<span style="font-family:ui-monospace,Menlo,monospace">${url}</span>`).replace(`<b>${stBy(k).n}</b>`, `<b>${name}</b>`)}<span style="font-size:12.5px">${hrs}</span><span class="l-chips">${plat}</span>${st(stt[0], stt[1])}</div>`
  const pf = (t) => `<span class="l-chipx">${t}</span>`
  const ypx = `<div class="l-brand"><div class="top"><span class="logo" style="background:linear-gradient(150deg,#a02c20,#6f1d15)">湘</span><div class="grow"><h3>一品湘 <span class="code">YPX</span>${src('hq', '属于总部')}</h3><div class="meta">湘菜 · 堂食 + 外卖 + 自取 · 会员 3,412 位 · 品牌页 /yipinxiang</div></div><span class="ob sm">编辑品牌</span></div>
    <div class="bd"><div class="row"><b>分店 6 家</b><span class="sp"></span><span class="l-muted">开通一个品牌 = 在这家店开一个分店</span></div>
      <div class="l-outlet l-muted" style="grid-template-columns:minmax(0,1.5fr) minmax(0,1fr) 110px 76px;font-size:11.5px;padding:2px 0"><span>分店 · 店铺号网址</span><span>营业时间</span><span>外卖平台店</span><span>状态</span></div>
      ${orow('mk', '一品湘（马卡蒂店）', '/yipinxiang-makati', '跟门店 10:00–22:00', pf('Grab') + pf('foodpanda'), ['ok', '营业中'])}
      ${orow('bgc', '一品湘（BGC 店）', '/yipinxiang-bgc', '跟门店 10:00–22:00', pf('Grab'), ['ok', '营业中'])}
      ${orow('ort', '一品湘（Ortigas 店）', '/yipinxiang-ortigas', '跟门店 10:00–22:00', pf('Grab'), ['low', '暂停'])}
      ${orow('t3', '一品湘（机场 T3 店）', '/yipinxiang-t3', '<b>06:00–23:00</b> 本店改过', '<span class="l-muted">—</span>', ['ok', '营业中'])}
      ${orow('ceb', '一品湘（宿务 IT Park 店）', '/yipinxiang-cebu', '跟门店 10:00–21:30', pf('Grab'), ['ok', '营业中'])}
      ${orow('sg', '一品湘（新加坡牛车水店）', '/yipinxiang-sg', '跟门店 11:00–22:00', '<span class="l-muted">—</span>', ['ok', '营业中'])}
      <div class="k-kv" style="border-top:1px solid var(--o-line);padding-top:7px"><span>品牌菜单</span><b style="font-weight:600">总部商品库全部 42 件，原名原价</b></div>
      <div class="k-kv"><span>会员</span><b style="font-weight:600">一个品牌一个会员号（6 家分店通用）</b></div>
    </div></div>`
  const hcd = `<div class="l-brand"><div class="top"><span class="logo" style="background:linear-gradient(150deg,#e0782a,#b4471a)">好</span><div class="grow"><h3>好吃党 <span class="code">HCD</span>${src('hq', '属于总部')}</h3><div class="meta">外卖品牌 · 只做外卖和自取 · 会员 1,208 位 · 品牌页 /haochidang</div></div><span class="ob sm">编辑品牌</span></div>
    <div class="bd"><div class="row"><b>分店 2 家</b><span class="sp"></span><span class="ob sm">${I.plus(12)} 开通到别的店</span></div>
      ${orow('mk', '好吃党（马卡蒂店）', '/haochidang-makati', '跟门店 10:00–22:00', pf('Grab') + pf('foodpanda'), ['ok', '营业中'])}
      ${orow('bgc', '好吃党（BGC 店）', '/haochidang-bgc', '<b>10:00–02:00</b> 本店改过', pf('Grab'), ['ok', '营业中'])}
      <div class="l-outlet" style="grid-template-columns:minmax(0,1.5fr) minmax(0,1fr) 110px 76px;opacity:.75">${sName(stBy('ort'), '/haochidang-ortigas').replace('<b>Ortigas 店</b>', '<b>好吃党（Ortigas 店）</b>')}<span style="font-size:12.5px">跟门店</span><span class="l-muted">—</span>${st('off', '开通中')}</div>
      <div class="k-kv" style="border-top:1px solid var(--o-line);padding-top:7px"><span>品牌菜单</span><b style="font-weight:600">从总部商品挑 18 件，改名改价 6 件</b></div>
      <div class="k-kv"><span>例子</span><b style="font-weight:600">小炒黄牛肉 → “湘味黄牛肉”，按各店的价算再 −₱20</b></div>
      <div class="k-kv"><span>会员</span><b style="font-weight:600">和一品湘分开（一店多品牌的规则照旧）</b></div>
    </div></div>`
  const who = `<div class="k-card"><div class="hd"><h3>品牌和分店各管什么</h3></div><div class="bd" style="display:grid;grid-template-columns:1fr 1fr;gap:10px 18px">
      <div style="display:grid;gap:4px"><b style="font-size:13px">${src('hq', '品牌（总部管）')}</b>${['名字、标志、品牌代码（代客单号 YPX000112）、颜色、简介', '品牌菜单和品牌价（从总部商品库挑）', '会员和会员号、品牌页、商城里的那张卡', '收藏（收藏品牌 = 所有分店）、评价合计分'].map(t => `<div class="k-note" style="color:#4b3a2f">· ${t}</div>`).join('')}</div>
      <div style="display:grid;gap:4px"><b style="font-size:13px">${src('loc', '分店（每家店）')}</b>${['店铺号网址、桌上的二维码、专属页面', '营业时间（默认跟门店）、暂停营业', '外卖平台店（Grab、foodpanda 按分店）', '评价、客户消息（总部和区域经理能只读看全部）', '配送范围、厨房、钱箱跟着门店走（一店多品牌照旧）'].map(t => `<div class="k-note" style="color:#4b3a2f">· ${t}</div>`).join('')}</div>
    </div></div>`
  const inner = `${head('品牌', '2 个品牌 · 品牌属于总部，每家门店开通哪些品牌', `<span class="ob">${I.plus(14)} 新建品牌</span>`)}
    <div class="k-grid2" style="align-items:start">${ypx}${hcd}</div>${who}`
  const drawer = `<div class="drawer" style="width:420px;position:relative;flex:none;box-shadow:-6px 0 18px rgba(0,0,0,.10)"><div class="hd"><h3>开通品牌</h3><span class="sp"></span>${I.x()}</div>
    <div class="bd" style="gap:10px">
      <div class="k-row"><span class="l">品牌</span><span class="l-chips"><span class="l-chipx" style="background:#fdeee3;border-color:#f3c9a6">好吃党 HCD</span></span></div>
      <div class="k-row"><span class="l">开在哪家店</span><div class="oin grow" style="justify-content:space-between">${sName(stBy('ort'), 'Pasig · 马尼拉区')}${I.chev}</div></div>
      <div class="k-row"><span class="l">分店名</span><div class="oin grow">好吃党（Ortigas 店）</div></div>
      <div class="k-row"><span class="l">店铺号网址</span><div class="oin grow" style="font-family:ui-monospace,Menlo,monospace;font-size:12.5px">/haochidang-ortigas</div></div>
      <div class="k-row"><span class="l">营业时间</span><span>${rdo(true)} 跟门店 10:00–22:00　${rdo(false)} 自己设</span></div>
      <div class="k-row"><span class="l">经营方式</span><span>${cbx(true)} 外卖　${cbx(true)} 自取　${cbx(false)} <span class="l-muted">堂食（外卖品牌不开）</span></span></div>
      <div class="k-row" style="align-items:flex-start"><span class="l">品牌菜单</span><span>跟总部“好吃党”菜单下发 <b>18 件</b>，价格按 Ortigas 店的价格方案算<div class="l-muted">Ortigas 店下架了的商品，好吃党里也不卖</div></span></div>
      <div class="oinfo">${I.info(14)}<span>会员号跟品牌走：在 Ortigas 店下单的好吃党会员，和马卡蒂、BGC 是同一个号。</span></div>
      <div class="k-note">外卖平台店开通以后在门店“平台”里设（照旧）；配送范围、厨房、钱箱用 Ortigas 店的。</div>
    </div><div style="padding:10px 14px;border-top:1px solid var(--o-line);display:flex;gap:8px;background:#fbf6ee"><span class="ob">取消</span><span class="sp"></span><span class="ob pri">开通</span></div></div>`
  return board('08 · 品牌升到总部，每家店“开通”品牌就是开一个分店', '品牌（名字、代码、会员、品牌菜单）属于总部；一家店开通一个品牌就多一个分店，分店有自己的网址、营业时间、外卖平台店和评价。一店多品牌照旧：马卡蒂店同时开“一品湘”和“好吃党”（Q11）。',
    `<div class="frames">${col(`<div class="pc" style="width:1820px;height:900px">${hqSide('品牌')}<div class="pcwrap" style="flex-direction:row"><div class="main">${inner}</div>${drawer}</div></div>`, '右边：把“好吃党”开到 Ortigas 店。只有一个品牌、一家店的商户，品牌页和现在一样。')}</div>`)
}

// ===================== 09 顾客端：品牌页选分店、换分店、商城一个品牌一张卡 =====================
S[9] = () => {
  const otl = (cls, n, km, d) => `<div class="l-otl ${cls}"><b>${n}</b><span class="km">${km}</span><div class="d">${d}</div></div>`
  const brandPage = phone(`${sb()}<div class="shead"><div class="top">${I.back()}<b></b>${I.copy(18)}</div></div>
    <div class="scard"><div class="hd"><span class="logo" style="background:linear-gradient(150deg,#a02c20,#6f1d15)">湘</span><div style="flex:1"><h3>一品湘</h3><div class="meta">湘菜 · 6 家分店 · <span class="stars">★4.7</span> 2,310 条评价（各分店合计）</div></div></div>
      <div class="row" style="gap:6px;flex-wrap:wrap"><span class="chip gd">储值各分店通用</span><span class="chip">会员一个号</span><span class="chip rd">满 500 减 60</span></div></div>
    <div class="pb">
      <div class="row" style="display:flex;align-items:center;gap:6px"><b style="font-size:16px">选分店</b><span style="flex:1"></span><span style="font-size:12px;color:var(--muted);display:inline-flex;gap:3px;align-items:center">${I.pin(13)} 送到 Bonifacio Global City</span></div>
      ${otl('on', 'BGC 店', '1.2 km', `<span class="chip ok">营业中</span>配送费 ₱49 · 起送 ₱300 · 约 30 分钟<span class="chip gd">帮你选的</span>`)}
      ${otl('', '马卡蒂店', '2.8 km', `<span class="chip ok">营业中</span>配送费 ₱69 · 起送 ₱300 · 约 40 分钟`)}
      ${otl('off', 'Ortigas 店', '6.5 km', `<span class="chip">暂停营业</span>15:40 恢复 · 现在可以预约`)}
      ${otl('off', '机场 T3 店', '9.8 km', `<span class="chip ok">营业中</span>太远送不到 · 可以自取`)}
      <div class="note">${I.info(14)}<span>默认选“最近、能送到、营业中”的那家。宿务、新加坡的 2 家分店离你太远，没列出来。</span></div>
    </div>
    <div class="foot"><div class="sum">BGC 店 · 约 30 分钟送到<br><b>配送费 ₱49</b></div><span class="cta">进 BGC 店点单</span></div>`)
  const item = (e, bg, n, sm, p) => `<div class="l-item"><span class="ph" style="background:${bg}">${e}</span><div><b>${n}</b><small>${sm}</small></div><span class="p">${p}</span></div>`
  const switchPage = phone(`${sb()}<div class="shead" style="padding-bottom:30px"><div class="top">${I.back()}<b></b>${I.search(18)}</div></div>
    <div class="scard"><div class="hd"><span class="logo" style="background:linear-gradient(150deg,#a02c20,#6f1d15)">湘</span><div style="flex:1"><h3>一品湘（BGC 店）</h3><div class="meta">1.2 km · 约 30 分钟 · 配送费 ₱49</div></div><span class="btnw" style="display:inline-flex;gap:3px;align-items:center">${I.swap(13)} 换分店</span></div></div>
    <div class="pb">
      ${item('🥩', '#fbe3d6', '小炒黄牛肉', '招牌 · 月售 590', '₱380')}
      ${item('🌶️', '#fde7cf', '农家小炒肉', '小炒 · 月售 340', '₱320')}
      ${item('🥥', '#eef3e1', '椰子鸡', 'BGC 店自己的商品', '₱520')}
      ${item('🐟', '#fbe3d6', '剁椒鱼头', '招牌 · 月售 380', '₱680')}
      <div class="l-dim"></div>
      <div class="l-sheet"><div class="grab"></div><h4>换到哪家分店</h4>
        ${otl('', 'BGC 店（现在）', '1.2 km', '配送费 ₱49 · 约 30 分钟')}
        ${otl('on', '马卡蒂店', '2.8 km', '配送费 ₱69 · 约 40 分钟')}
        <div class="cc" style="padding:8px 12px"><b style="font-size:13.5px">购物车按马卡蒂店重新算</b>
          <div class="lrow"><div><b>小炒黄牛肉 ×1</b><div class="s">同一个价格方案，价格不变</div></div><span class="p">₱380</span></div>
          <div class="lrow"><div><b>农家小炒肉 ×1</b></div><span class="p">₱320</span></div>
          <div class="lrow"><div><b style="color:var(--red)">椰子鸡 ×1</b><div class="s" style="color:var(--red)">马卡蒂店没有，会从购物车拿掉</div></div><span class="p" style="color:var(--faint);text-decoration:line-through">₱520</span></div>
          <div class="lrow"><div><b>商品</b><div class="s">配送费 ₱49 → ₱69，优惠到结算页再算</div></div><span class="p"><span style="color:var(--faint);text-decoration:line-through;font-weight:500">₱1,220</span> ₱700</span></div></div>
        <span class="cta">换到马卡蒂店</span></div>
    </div>`)
  const mcard = (e, bg, n, m1, m2, more, tag) => `<div class="l-mcard"><span class="img" style="background:${bg}">${e}</span><div><b>${n}</b><div class="m">${m1}</div><div class="m">${m2}</div>${tag || ''}${more ? `<div><span class="more">${more} ›</span></div>` : ''}</div></div>`
  const mall = phone(`${sb()}<div class="askbar"><div class="row" style="display:flex;gap:8px;align-items:center"><b style="font-size:18px">河马商城</b></div>
      <div class="q">${I.pin(16)}<div style="flex:1"><small>送到</small><b>Bonifacio Global City</b></div>${I.chev}</div>
      <div class="q" style="background:#fffaf2;color:var(--muted)">${I.search(15)}搜店铺、商品</div></div>
    <div class="pb">
      <div class="seg"><span class="on">综合</span><span>距离</span><span>销量</span><span>评分</span></div>
      ${mcard('🌶️', 'linear-gradient(150deg,#f6d2c4,#f0b9a6)', '一品湘 <span class="stars">★4.7</span>', '湘菜 · 离你 <b style="color:var(--red)">1.2 km</b> · BGC 店', '配送费 ₱49 · 约 30 分钟 · 月售 4,800', '还有 4 家分店', '<div class="m"><span class="chip rd">满 500 减 60</span><span class="chip gd">储值通用</span></div>')}
      ${mcard('🍱', 'linear-gradient(150deg,#fde3c8,#f7c79b)', '好吃党 <span class="stars">★4.6</span>', '湘味快餐 · 离你 <b style="color:var(--red)">1.2 km</b> · BGC 店', '配送费 ₱39 · 约 25 分钟 · 只外卖', '还有 1 家分店', '')}
      ${mcard('🍜', 'linear-gradient(150deg,#f3e1c4,#e8c99a)', '老四川面馆 <span class="stars">★4.5</span>', '川菜 · 离你 0.9 km', '配送费 ₱49 · 约 25 分钟', '', '')}
      ${mcard('🧋', 'linear-gradient(150deg,#e9e2f6,#d6c9ef)', '椰林奶茶 <span class="stars">★4.8</span>', '奶茶 · 离你 1.5 km', '配送费 ₱29 · 约 20 分钟', '', '')}
      <div class="note">${I.info(14)}<span>以前一家分店一张卡，一品湘在马尼拉的 4 家分店会占 4 行；现在一个品牌一张卡，显示离你最近、能送到的那家，点进去就是品牌页。</span></div>
    </div>`)
  return board('09 · 顾客端：品牌页自动选分店，可以换；商城一个品牌一张卡', '顾客打开品牌页（或从商城点进来）时，默认帮他选“最近、能送到、营业中”的分店，直接进那家的点单页；在点单页顶上可以“换分店”，购物车按新分店重新算。扫桌上的码、分店网址照旧直接进那家店（Q12）。',
    `<div class="frames">${col(brandPage, '<b>品牌页</b>：分店按距离排，能送到的在前；写距离、配送费、起送、营业状态。')}${col(switchPage, '<b>换分店</b>：新分店没有的商品标出来；同一个价格方案的店价格一样。')}${col(mall, '<b>商城</b>：一品湘、好吃党各一张卡，“还有几家分店”。')}</div>`)
}

// ===================== 10 会员一个号、钱包全连锁通用、店间往来 =====================
S[10] = () => {
  const mem = [
    ['YPX000112', 'Carlo D.', '0917 ••• 4412', 'bgc', '12-12 Ortigas 店', 23, '₱770', 1],
    ['YPX000087', 'Grace L.', '0918 ••• 2290', 'mk', '12-11 马卡蒂店', 41, '₱0'],
    ['YPX000203', '王先生', '0917 ••• 8861', 't3', '12-10 机场 T3 店', 6, '₱1,350'],
    ['YPX000311', 'Ana P.', '0919 ••• 1047', 'ort', '12-09 BGC 店', 12, '₱120'],
    ['YPX000356', '小李', '0920 ••• 6635', 'ceb', '12-12 宿务 IT Park 店', 9, '₱0'],
    ['YPX000402', 'Jessa M.', '0917 ••• 3318', 'mk', '12-08 BGC 店', 4, '₱300'],
  ]
  const list = `<div class="ocard" style="padding:0;overflow:hidden"><table class="ot" style="width:100%"><tr><th>会员号</th><th>会员</th><th>常去</th><th>最近下单</th><th class="r">订单</th><th class="r">钱包余额</th></tr>
    ${mem.map(([no, n, ph, k, last, c, bal, on]) => `<tr class="${on ? 'k-hl' : ''}"><td class="l-num"><b>${no}</b></td><td><b style="font-size:13px">${n}</b><div class="l-muted">${ph}</div></td><td>${chipS(k)}</td><td style="font-size:12.5px">${last}</td><td class="r l-num">${c}</td><td class="r l-num"><b>${bal}</b></td></tr>`).join('')}</table></div>`
  const ord = (d, k, no, kind, amt) => `<div class="l-ord"><span class="l-num l-muted">${d}</span><span>${chipS(k)} <span class="l-muted">${no}</span></span><span style="font-size:12px">${kind}</span><b class="l-num" style="text-align:right">${amt}</b></div>`
  const detail = `<div class="drawer" style="width:470px;position:relative;flex:none;box-shadow:-6px 0 18px rgba(0,0,0,.10)"><div class="hd"><h3>YPX000112 · Carlo D.</h3><span class="sp"></span>${I.x()}</div>
    <div class="bd" style="gap:9px">
      <div class="l-chips"><span class="l-chipx g">在马卡蒂店注册 · 10-03</span><span class="l-chipx g">常去 BGC 店</span><span class="l-chipx">标签：公司订餐</span></div>
      <div class="k-kv"><span>备注（马卡蒂店写的，各分店都看得到）</span><b>不吃香菜</b></div>
      <b style="font-size:13.5px">在一品湘各分店的订单</b>
      <div>${ord('12-12 12:30', 'ort', 'YPX000112-2', '代客 · 外卖', '₱455')}${ord('12-12 11:40', 'bgc', 'YPX000112', '代客 · 外卖 · 储值付', '₱330')}${ord('12-06 18:05', 't3', 'YPX000112', '自取', '₱940')}${ord('11-28 19:20', 'mk', 'DineIn-88', '堂食', '₱1,180')}</div>
      <div class="k-note">同一天在不同分店的第二单加 “-2”（样例 LS-S3）。店员能看别的分店的订单和地址（只读）。</div>
      <b style="font-size:13.5px">钱包 <span class="l-chipx g" style="margin-left:4px">全连锁通用 · 菲律宾 5 家店</span></b>
      <div class="c-kpis" style="grid-template-columns:repeat(3,1fr)"><div class="c-kpi"><span>储值本金</span><b>₱700</b></div><div class="c-kpi"><span>充值赠送</span><b>₱70</b></div><div class="c-kpi"><span>退款余额</span><b>₱0</b></div></div>
      <div class="k-kv"><span>12-10 马卡蒂店 · 充值</span><b>+₱1,000 送 ₱100</b></div>
      <div class="k-kv"><span>12-12 BGC 店 · 用掉 ₱330</span><b>本金 −₱300 · 赠送 −₱30</b></div>
      <div class="k-note">新加坡店是另一种币种，钱包另算。</div>
    </div></div>`
  const memberPc = `<div class="pc" style="width:1500px;height:720px">${hqSide('会员')}<div class="pcwrap" style="flex-direction:row"><div class="main">
    ${head('会员', '一品湘 · 3,412 位 · 会员属于品牌，所有分店一个会员号', `<div class="oseg"><span class="on">一品湘</span><span>好吃党</span></div>`)}
    <div class="fltr"><span class="pill">常去：全部分店 ${I.chev}</span><span class="pill">最近下单：全部分店 ${I.chev}</span><span class="pill">有余额</span><span class="sp"></span><span class="osearch">${I.search(14)} 会员号、名字、电话</span></div>
    ${list}
    <div class="oinfo">${I.info(14)}<span>代客下单时输入会员号或电话，在哪家分店都找得到同一位会员；地址簿、标签、备注全品牌一份。好吃党的会员和一品湘分开。</span></div>
  </div>${detail}</div></div>`

  const rows = [['mk', 48000, 21300, 0, 120], ['bgc', 12000, 26800, 670, 260], ['ort', 6000, 9400, 0, 40], ['t3', 0, 3100, 0, 0], ['ceb', 9500, 6200, 1000, 0]]
  const fmt = v => (v < 0 ? '−' : '') + '₱' + Math.abs(v).toLocaleString('en-US')
  let tin = 0, tuse = 0, tout = 0, tclaw = 0, tnet = 0
  const tr = rows.map(([k, inn, use, out, claw]) => {
    const net = use + out + claw - inn
    tin += inn; tuse += use; tout += out; tclaw += claw; tnet += net
    return `<tr><td>${sName(stBy(k))}</td><td class="r l-num">${fmt(inn)}</td><td class="r l-num">${fmt(use)}</td><td class="r l-num">${fmt(out)}</td><td class="r l-num">${fmt(claw)}</td>
      <td class="r"><b class="l-num" style="color:${net >= 0 ? '#1f7a35' : '#b3261e'}">${net >= 0 ? '+' : ''}${fmt(net)}</b><div class="l-muted">${net >= 0 ? '别的店欠本店' : '替别的店拿着'}</div></td></tr>`
  }).join('')
  const begin = 182300, end = 188910
  const table = `<div class="k-card"><div class="hd"><h3>店间往来</h3><span class="l-muted">12-01 – 12-11 · 比索 · 菲律宾 5 家店</span><span class="sp"></span><div class="oseg"><span class="on">₱</span><span>S$</span></div></div>
    <div class="bd np"><table class="ot" style="width:100%"><tr><th>门店</th><th class="r">本店收进的</th><th class="r">本店用掉的</th><th class="r">本店退出去的</th><th class="r">分给本店的扣回</th><th class="r">往来</th></tr>${tr}
    <tr class="tot"><td>门店合计</td><td class="r">${fmt(tin)}</td><td class="r">${fmt(tuse)}</td><td class="r">${fmt(tout)}</td><td class="r">${fmt(tclaw)}</td><td class="r">${fmt(tnet)}</td></tr>
    <tr><td>顾客手里还有的（本金 + 退款余额）</td><td colspan="4" class="l-muted" style="font-size:12.5px">期初 ${fmt(begin)} → 期末 ${fmt(end)}，本期多了</td><td class="r"><b class="l-num">+${fmt(end - begin)}</b></td></tr>
    <tr class="tot"><td>门店往来 + 顾客手里多的</td><td colspan="4" class="l-muted" style="font-size:12.5px;font-weight:500">${fmt(tnet)} + ${fmt(end - begin)}</td><td class="r" style="color:#1f7a35">${fmt(tnet + end - begin).replace('−', '')} ${I.check(12)}</td></tr></table></div></div>`
  const how = `<div class="k-grid3">
      <div class="ocard" style="display:grid;gap:4px"><h3>往来怎么算</h3><div class="k-note">往来 = 用掉的 + 退出去的 + 分给的扣回 − 收进的。<br>正数：别的店欠本店（出了货没收到钱）；负数：本店替别的店拿着钱。</div></div>
      <div class="ocard" style="display:grid;gap:4px"><h3>扣回分给谁</h3><div class="k-note">顾客退储值时扣回的赠送，按各店用掉的赠送分给用的那家店（谁送出了赠送的货，谁拿回这部分）。</div></div>
      <div class="ocard" style="display:grid;gap:4px"><h3>一个顾客的例子（B-S37）</h3><div class="k-note">马卡蒂充 ₱1,000 送 ₱100 → BGC 用 ₱330 → Ortigas 退 ₱670：马卡蒂 −₱1,000、BGC +₱330、Ortigas +₱670，合计 0。</div></div></div>`
  const wallet = `<div class="k-card"><div class="hd"><h3>设置 · 钱包</h3></div><div class="bd" style="gap:7px">
      <div class="l-opt">${rdo(true)}<div><b>全连锁通用（推荐）</b><small>同一种币种的门店一个钱包：在哪家店充、用、退都行</small></div></div>
      <div class="l-opt off">${rdo(false)}<div><b>各店分开</b><small>和现在一样。要商户账里所有顾客余额都是 0 才能改回来</small></div></div>
      <div class="k-kv"><span>比索 ₱</span><b>菲律宾 5 家店 · 一个钱包</b></div>
      <div class="k-kv"><span>新加坡元 S$</span><b>新加坡 1 家店 · 单独</b></div>
      <b style="font-size:13px;margin-top:4px">储值方案（总部统一定）</b>
      <div class="k-kv"><span>充 ₱1,000</span><b>送 ₱100</b></div><div class="k-kv"><span>充 ₱3,000</span><b>送 ₱400</b></div><div class="k-kv"><span>充 S$100</span><b>送 S$8</b></div>
      <div class="k-note">门店不能自己定储值方案，免得顾客专挑送得多的店充。充值的钱进收钱那家店的钱箱。</div>
      <div class="k-note">从“各店分开”改成通用时，每位顾客在各店的余额合进一个钱包（B-S38）。</div>
    </div></div>`
  const ioPc = `<div class="pc" style="width:1500px;height:740px">${hqSide('店间往来')}<div class="main">
    ${head('店间往来', '全连锁通用的储值和退款余额：哪家店收的钱、哪家店出的货 · 只出表，不在门店之间转钱', `<span class="ob">${I.dl(14)} 导出 Excel</span><span class="ob">标“本月已结”</span>`)}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 340px"><div style="display:grid;gap:12px;align-content:start">${table}${how}</div>${wallet}</div>
  </div></div>`
  return board('10 · 会员一个号，钱包全连锁通用，总部看店间往来', '会员属于品牌：在马卡蒂店注册的 YPX000112 到哪家分店都是这个号，店员能看他在别的分店的订单。储值和退款余额默认全连锁通用（同币种），储值方案总部定；老板在“店间往来”看每家店替别的店收了多少、出了多少货（Q13–Q17）。',
    `<div style="display:grid;gap:30px;justify-items:center;padding-top:16px">${col(memberPc, '<b>总部 · 会员</b>：右边是会员详情：订单来自 4 家分店，钱包是同一个。')}${col(ioPc, '<b>报表 · 店间往来</b>：5 家店的往来加上顾客手里多出来的钱，正好是 0（规则 W48）。')}</div>`)
}

// ===================== 11 总部活动和连锁券 =====================
S[11] = () => {
  const acts = [
    ['满 500 减 60', '全部门店（菲律宾 5 家）', '一品湘', 'hq', '12-01 – 12-31', ['ok', '进行中']],
    ['酸梅汤第二杯半价', '马尼拉区 4 家', '一品湘', 'hq', '每周三', ['ok', '进行中']],
    ['宿务开业月 满 300 减 30', '宿务区 1 家', '一品湘', 'st', '12-01 – 12-31', ['ok', '进行中']],
    ['满 ₱400 免配送费', '马卡蒂店、BGC 店', '好吃党', 'hq', '12-10 – 12-20', ['ok', '进行中']],
    ['新年满 800 减 100', '全部门店（菲律宾 5 家）', '一品湘', 'hq', '01-01 – 01-03', ['way', '没开始']],
  ]
  const payer = p => p === 'hq' ? src('hq', '总部出') : src('loc', '门店出')
  const actT = `<div class="k-card"><div class="hd"><h3>总部活动</h3><span class="l-muted">和门店自己的活动一起挑，一单只用一个整单活动</span><span class="sp"></span><span class="ob sm pri">${I.plus(12)} 新建总部活动</span></div>
    <div class="bd np"><table class="ot" style="width:100%"><tr><th>活动</th><th>适用门店</th><th>品牌</th><th>谁出钱</th><th>时间</th><th>状态</th></tr>
    ${acts.map(([n, sc, b, p, t, s]) => `<tr><td><b style="font-size:13px">${n}</b></td><td style="font-size:12.5px">${sc}</td><td><span class="l-chipx">${b}</span></td><td>${payer(p)}</td><td style="font-size:12.5px" class="l-num">${t}</td><td>${st(s[0], s[1])}</td></tr>`).join('')}</table></div></div>`
  const own = `<div class="k-card"><div class="hd"><h3>门店自己的活动</h3><span class="l-muted">只读 · 门店后台“优惠”页也能看到总部活动（标“总部”）</span></div>
    <div class="bd np"><table class="ot" style="width:100%"><tr><th>门店</th><th>活动</th><th>谁出钱</th><th>时间</th></tr>
    ${[['bgc', '满 500 减 50', '12-01 – 12-31'], ['ort', '午市 9 折（11:00–14:00）', '周一到周五'], ['mk', '新会员首单减 ₱30', '一直']].map(([k, n, t]) => `<tr><td>${chipS(k)}</td><td><b style="font-size:13px">${n}</b></td><td>${payer('st')}</td><td style="font-size:12.5px">${t}</td></tr>`).join('')}</table></div></div>`
  const cps = `<div class="k-card"><div class="hd"><h3>连锁券</h3><span class="l-muted">总部发的券在适用的分店都能用；门店发的券仍然只限本店</span></div>
    <div class="bd np"><table class="ot" style="width:100%"><tr><th>券</th><th>适用门店</th><th>怎么发</th><th class="r">已领</th><th class="r">已用</th><th>谁出钱</th></tr>
    ${[['满 300 减 40', '马尼拉区 4 家', '领券中心、粉丝群', '1,280', '412'], ['复购券 满 200 减 20', '全部门店（菲律宾 5 家）', '下单后发', '3,020', '1,146'], ['满 S$40 减 S$5', '新加坡 1 家', '领券中心', '210', '64']].map(([n, sc, how, g, u]) => `<tr><td><b style="font-size:13px">${n}</b></td><td style="font-size:12.5px">${sc}</td><td style="font-size:12.5px">${how}</td><td class="r l-num">${g}</td><td class="r l-num">${u}</td><td>${payer('hq')}</td></tr>`).join('')}</table></div></div>`
  const set = `<div class="k-card"><div class="hd"><h3>门店能不能自己做</h3></div><div class="bd">
      <div class="k-row"><span class="grow">门店可以自己做活动<div class="l-muted">关掉以后门店只用总部的活动</div></span>${sw(true)}</div>
      <div class="k-row"><span class="grow">门店可以自己发券<div class="l-muted">只能在本店用，门店出钱</div></span>${sw(true)}</div>
      <div class="oinfo">${I.info(14)}<span>“谁出钱”只影响报表：门店营业额算不算这部分优惠。订单上照旧都是“店铺出资”（同一个老板）。</span></div>
    </div></div>`
  const inner = `${head('活动', '总部活动 5 个 · 门店自己的活动 3 个 · 连锁券 3 种', '')}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 300px"><div style="display:grid;gap:12px;align-content:start">${actT}${cps}${own}</div><div style="display:grid;gap:12px;align-content:start">${set}</div></div>`
  const bill = phone(`${sb('', '12:10')}<div class="bar">${I.back()}<b>结算</b><span class="r"></span></div>
    <div class="pb">
      <div class="cc" style="display:grid;gap:3px"><b style="font-size:15px">一品湘（BGC 店）</b><span style="font-size:12.5px;color:var(--muted)">自取 · 12-16 周二 12:30</span></div>
      <div class="cc"><div class="lrow"><div><b>小炒黄牛肉 ×1</b></div><span class="p">₱400.00</span></div><div class="lrow"><div><b>农家小炒肉 ×1</b></div><span class="p">₱320.00</span></div></div>
      <div class="cc"><div class="l-bill">
        <div class="r"><span>商品小计</span><span>₱720.00</span></div>
        <div class="r m"><span>满 500 减 60 <span class="chip gd">总部活动</span></span><span>−₱60.00</span></div>
        <div class="r m"><span>优惠券 满 300 减 40</span><span>−₱40.00</span></div>
        <div class="r t"><span>应付</span><span style="color:var(--red)">₱620.00</span></div>
        <div class="r g"><span>BGC 店自己的“满 500 减 50”没用上：一单只用一个整单活动，帮你挑了减得多的。</span></div></div></div>
      <div class="l-coupon"><div class="v"><div><small>₱</small><b>40</b><small>满 300 可用</small></div></div><div class="t"><b>一品湘 满 300 减 40</b><small>马尼拉区 4 家店可用</small><small>在马卡蒂店领的 · 12-31 到期</small></div></div>
      <div class="note">${I.info(14)}<span>这张券拿到宿务店：不能用，“这张券只能在马尼拉区的门店用”（样例 LS-S2）。</span></div>
    </div>
    <div class="foot"><div class="sum">应付<br><b>₱620.00</b></div><span class="cta">提交订单</span></div>`)
  return board('11 · 总部活动和连锁券', '总部能做现在门店能做的所有活动，多选“适用门店”和“品牌”；总部活动和门店活动一起挑，一单只用一个整单活动，照现在的规则。总部发的券在适用的分店都能用（Q18、Q19）。',
    `<div class="frames">${col(pc(hqSide('活动'), inner, 'height:860px;width:1300px'), '<b>总部 · 活动</b>：每个活动写适用门店、品牌、谁出钱；门店自己的活动在下面只读列出。')}${col(bill, '<b>顾客结算</b>：BGC 店，用总部活动和在马卡蒂店领的连锁券，应付 ₱620.00。')}</div>`)
}

// ===================== 12 员工跨店、总部角色、门店权限表 =====================
S[12] = () => {
  const ppl = [
    ['林老板', '0917 ••• 0001', '全部 6 家 · 店主', '老板', '—', ''],
    ['王总监', '0917 ••• 2210', '<span class="l-muted">不在门店</span>', '总部管理员', '—', ''],
    ['Mark Cruz', '0918 ••• 7730', '<span class="l-muted">马尼拉区 4 家，权限照经理</span>', '区域经理 · 马尼拉区', '—', ''],
    ['Anna Lim', '0919 ••• 5521', '<span class="l-muted">不在门店</span>', '财务', '—', ''],
    ['Mia Santos', '0917 ••• 3368', chipS('bgc', '经理 · 前台') + ' ' + chipS('ort', '接单员 · 前台') + ' <span class="l-src chg">12-14 起</span>', '', '22 班', 'sel'],
    ['Rico Bautista', '0915 ••• 9082', chipS('mk', '骑手') + ' ' + chipS('bgc', '骑手'), '', '26 班', ''],
    ['阿成', '0916 ••• 4120', chipS('ort', '经理 · 炒锅'), '', '24 班', ''],
    ['小张', '0917 ••• 6604', chipS('mk', '厨师 · 油炸炉、炒锅'), '', '24 班', ''],
    ['Joy Reyes', '0918 ••• 3007', chipS('t3', '经理 · 前台'), '', '23 班', ''],
  ]
  const tbl = `<div class="ocard" style="padding:0;overflow:hidden"><table class="ot" style="width:100%"><tr><th>人</th><th>在哪几家店（后台角色 · 工作台岗位）</th><th>总部角色</th><th class="r">本月班次</th></tr>
    ${ppl.map(([n, ph, where, hq, sh, cls]) => `<tr class="${cls === 'sel' ? 'k-hl' : ''}"><td><b style="font-size:13px">${n}</b><div class="l-muted">${ph}</div></td><td><div class="l-chips">${where}</div></td><td>${hq ? `<span class="rl ${hq === '老板' ? 'boss' : 'mgr'}" style="font-size:12px;font-weight:700;border-radius:10px;padding:1px 8px">${hq === '老板' ? I.crown(11) + ' ' : ''}${hq}</span>` : '<span class="l-muted">—</span>'}</td><td class="r l-num">${sh}</td></tr>`).join('')}</table></div>`
  const roles = `<div class="k-card"><div class="hd"><h3>总部角色</h3><span class="sp"></span><span class="ob sm">${I.plus(12)} 加人</span></div><div class="bd" style="gap:5px">
      ${[['老板', '林老板', '全部，包括开关店、总部角色、钱包模式'], ['总部管理员', '王总监', '商品库、下发、活动、会员、员工、报表；默认不能开关店、改总部角色和钱包'], ['区域经理', 'Mark Cruz', '马尼拉区 4 家：在组里每家店相当于经理；首页和报表只看这 4 家'], ['财务', 'Anna Lim', '只看：总部首页、报表、对账、账单、店间往来、储值']].map(([r, n, d]) => `<div class="k-row" style="align-items:flex-start"><span class="l"><b style="color:var(--o-ink)">${r}</b><div class="l-muted">${n}</div></span><span class="k-note" style="color:#4b3a2f">${d}</span></div>`).join('')}</div></div>`
  const perm = `<div class="k-card"><div class="hd"><h3>门店角色权限表</h3><span class="sp"></span><span class="l-muted">上次下发 12-08</span></div><div class="bd" style="gap:8px">
      <div class="k-note">总部定一张（店主、经理、接单员各有哪些权限），下发到全部门店。</div>
      <div class="k-row" style="display:grid;gap:6px"><span>门店店主能不能自己改</span><div class="k-seg"><span class="on">不能改（推荐）</span><span>可以改</span></div></div>
      <div class="k-kv"><span>经理</span><b>58 项权限</b></div><div class="k-kv"><span>接单员</span><b>14 项权限</b></div>
      <div class="oinfo">${I.info(14)}<span>区域经理在组里的店照“经理”这一列的权限。</span></div></div></div>`
  const inner = `${head('人员', '全部门店 38 人 · 一个人一份资料，在每家店有自己的角色和岗位', `<span class="ob">${I.dl(14)} 导出</span><span class="ob pri">${I.plus(14)} 新建员工</span>`)}
    <div class="fltr"><span class="pill ron">全部 <span class="n">38</span></span><span class="pill">在几家店 <span class="n">3</span></span><span class="pill">总部角色 <span class="n">4</span></span><span class="pill">门店：全部 ${I.chev}</span><span class="sp"></span><span class="osearch">${I.search(14)} 名字、电话</span></div>
    ${tbl}
    <div class="k-grid2">${roles}${perm}</div>`
  const drawer = `<div class="drawer" style="width:430px;position:relative;flex:none;box-shadow:-6px 0 18px rgba(0,0,0,.10)"><div class="hd"><h3>加到别的店</h3><span class="sp"></span>${I.x()}</div>
    <div class="bd" style="gap:10px">
      <div class="l-idrow"><span class="ic" style="background:#8a5a3c">M</span><div><b>Mia Santos</b><small>现在在 BGC 店 · 经理</small></div></div>
      <div class="k-row"><span class="l">加到哪家店</span><div class="oin grow" style="justify-content:space-between">${sName(stBy('ort'), 'Pasig · 马尼拉区')}${I.chev}</div></div>
      <div class="k-row" style="align-items:flex-start"><span class="l">后台角色</span><div style="display:grid;gap:5px"><span>${rdo(false)} 经理</span><span>${rdo(true)} <b>接单员</b></span><span>${rdo(false)} 只用员工工作台</span></div></div>
      <div class="k-row"><span class="l">工作台岗位</span><span class="l-chips"><span class="pill on">前台</span><span class="pill">打包</span><span class="pill">骑手</span></span></div>
      <div class="k-row"><span class="l">从哪天开始</span><div class="oin grow">12-14 周一 ${I.clock(13)}</div></div>
      <div class="k-row"><span class="grow">同时从 BGC 店移走（调店）<div class="l-muted">打开就是调店：BGC 店的员工往来要先结清</div></span>${sw(false)}</div>
      <div class="oinfo">${I.info(14)}<span>不用新建账号。Mia 下次登录，“选择身份”里多一行“Ortigas 店 · 接单员”。两家店的班时间重叠会标红；假期额度按商户算，跟着人走。</span></div>
      <div class="k-note">谁能加：老板、总部管理员、管这两家店的区域经理。门店的店主、经理只能在本店新建人（和现在一样）。</div>
    </div><div style="padding:10px 14px;border-top:1px solid var(--o-line);display:flex;gap:8px;background:#fbf6ee"><span class="ob">取消</span><span class="sp"></span><span class="ob pri">加到 Ortigas 店</span></div></div>`
  return board('12 · 员工：一个人可以在几家店，总部角色和门店权限表', '员工资料在总部一份，在每家店有自己的后台角色和工作台岗位；老板、总部管理员、区域经理能把人“加到”别的店，不用新建账号。总部角色有老板、总部管理员、区域经理、财务四种；门店权限表总部定一张下发（Q20–Q22）。',
    `<div class="frames">${col(`<div class="pc" style="width:1720px;height:960px">${hqSide('人员')}<div class="pcwrap" style="flex-direction:row"><div class="main">${inner}</div>${drawer}</div></div>`, '右边：把 BGC 店的经理 Mia Santos 加到 Ortigas 店当接单员，12-14 周一起。')}</div>`)
}

// ===================== 13 合并报表 =====================
S[13] = () => {
  const php = ST.filter(s => !s.cur)
  const R = { mk: [552400, 1820, 18600, 4200, 2310, 21400, 48000, 21300], bgc: [518900, 1795, 17900, 6800, 3120, 19800, 12000, 26800], ort: [341200, 1212, 11300, 0, 1980, 9600, 6000, 9400], t3: [312600, 1034, 6200, 2100, 640, 0, 0, 3100], ceb: [268300, 1006, 9800, 3500, 1450, 8200, 9500, 6200] }
  const tot = Array(8).fill(0)
  const rows = php.map(s => {
    const r = R[s.k]; r.forEach((v, i) => { tot[i] += v })
    return `<tr><td>${sName(s)}</td><td class="r"><b class="l-num">${money(r[0])}</b></td><td class="r l-num">${r[1].toLocaleString('en-US')}</td><td class="r l-num">${money(Math.round(r[0] / r[1]))}</td><td class="r l-num">${money(r[2])}</td><td class="r l-num">${money(r[3])}</td><td class="r l-num">${money(r[4])}</td><td class="r l-num">${money(r[5])}</td><td class="r l-num">${money(r[6])}</td><td class="r l-num">${money(r[7])}</td></tr>`
  }).join('')
  const totRow = `<tr class="tot"><td>菲律宾 5 家店合计</td><td class="r">${money(tot[0])}</td><td class="r">${tot[1].toLocaleString('en-US')}</td><td class="r">${money(Math.round(tot[0] / tot[1]))}</td><td class="r">${money(tot[2])}</td><td class="r">${money(tot[3])}</td><td class="r">${money(tot[4])}</td><td class="r">${money(tot[5])}</td><td class="r">${money(tot[6])}</td><td class="r">${money(tot[7])}</td></tr>`
  const byStore = `<div class="k-card"><div class="hd"><h3>按店对比</h3><span class="l-muted">合并 = 各店相加（规则 LS6）</span></div>
    <div class="bd np"><table class="ot" style="width:100%"><tr><th>门店</th><th class="r">营业额</th><th class="r">单数</th><th class="r">客单价</th><th class="r">优惠 · 总部出</th><th class="r">优惠 · 门店出</th><th class="r">退款</th><th class="r">平台佣金</th><th class="r">储值收进</th><th class="r">储值用掉</th></tr>${rows}${totRow}</table></div></div>`
  const items = [['酸梅汤', 'hq', [820, 790, 520, 400, 330]], ['小炒黄牛肉', 'hq', [620, 590, 380, 310, 240]], ['剁椒鱼头', 'hq', [410, 380, 250, 190, 150]], ['农家小炒肉', 'hq', [350, 340, 240, 180, 150]], ['酸菜鱼', 'hq', [320, 300, 200, 160, 0]], ['登机快餐包', 'loc', [0, 0, 0, 460, 0]]]
  const max = 2860
  const itemRank = `<div class="k-card"><div class="hd"><h3>商品跨店排行</h3><span class="l-muted">份数 · 同一个总部商品各店合在一起</span><span class="sp"></span><div class="l-legend">${php.map(s => `<span><i class="l-dot" style="background:${s.c}"></i>${s.n}</span>`).join('')}</div></div>
    <div class="bd"><div class="l-hbars">${items.map(([n, s, v]) => { const t = v.reduce((a, b) => a + b, 0); return `<div class="l-hbar" style="grid-template-columns:150px minmax(0,1fr) 70px"><span>${n} ${src(s === 'hq' ? 'hq' : 'loc', s === 'hq' ? '总部' : 'T3 本地')}</span><div class="tr">${v.map((x, i) => x ? `<i style="width:${x / max * 100}%;background:${php[i].c}"></i>` : '').join('')}</div><b>${t.toLocaleString('en-US')}</b></div>` }).join('')}</div>
    <div class="k-note">点一行展开看每家店；本地商品按店单列。</div></div></div>`
  const ch = [['堂食', 735600], ['外卖（自己配送）', 612300], ['外卖平台', 286400], ['自取', 168900], ['代客下单', 142700], ['商城、网店', 47500]]
  const chMax = 735600
  const byCh = `<div class="k-card"><div class="hd"><h3>按渠道</h3><span class="l-muted">营业额</span></div><div class="bd"><div class="l-hbars">${ch.map(([n, v]) => `<div class="l-hbar" style="grid-template-columns:110px minmax(0,1fr) 84px"><span>${n}</span><div class="tr"><i style="width:${v / chMax * 100}%;background:#a02c20"></i></div><b>${money(v)}</b></div>`).join('')}</div>
    <div class="k-kv" style="border-top:1px solid var(--o-line);padding-top:6px"><span>合计</span><b>${money(ch.reduce((a, [, v]) => a + v, 0))}</b></div></div></div>`
  const fin = `<div class="k-card"><div class="hd"><h3>对账、账单也能合并</h3></div><div class="bd" style="gap:6px">
      <div class="k-note">财务 → 对账：选一家店，或勾几家店合并看（像现在品牌的合并或分开）。</div>
      <div class="l-chips">${php.map((s, i) => `<span class="pill ${i < 4 ? 'on' : ''}">${s.n}</span>`).join('')}</div>
      <div class="k-note">钱箱、交班点钞只在门店做；₱ 和 S$ 分开算，不换算。</div></div></div>`
  const inner = `${head('营业报表', '12-01 – 12-11 · 全部门店 · 全部品牌 · 全部渠道', `<div class="oseg"><span>今天</span><span>本周</span><span class="on">本月</span><span>自定义</span></div><span class="ob">${I.dl(14)} 导出 Excel</span>`)}
    <div class="fltr"><span class="pill">门店：全部门店 ${I.chev}</span><span class="pill">品牌：全部 ${I.chev}</span><span class="pill">渠道：全部 ${I.chev}</span><span class="sp"></span><div class="oseg"><span class="on">₱ 菲律宾 5 家</span><span>S$ 新加坡 1 家</span></div></div>
    ${tabs([['按店对比'], ['按商品'], ['按渠道'], ['按时段']], '按店对比')}
    ${byStore}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 380px"><div style="display:grid;gap:12px;align-content:start">${itemRank}${fin}</div><div style="display:grid;gap:12px;align-content:start">${byCh}</div></div>
    <div class="k-note">优惠 · 总部出 + 门店出 = 订单上的“店铺出资”优惠（规则 LS4）。储值收进、用掉和“店间往来”的数字是同一份（效果图 10）。</div>`
  return board('13 · 合并报表：几家店一起看，也能一家家比', '营业报表按店对比、按商品跨店排行、按渠道、按时段；门店范围可以选全部、门店组或几家店。合并就是各店相加；不同币种分开显示，不换算。',
    `<div class="frames">${col(pc(hqSide('营业'), inner, 'height:1000px;width:1560px'), '总部出的优惠和门店出的优惠分开列，老板能看出每家店自己让了多少利。')}</div>`)
}

// ===================== 14 总览 =====================
S[14] = () => {
  const mini = (t, d) => `<div class="l-mini"><b>${t}</b>${d}</div>`
  const left = `<div style="display:grid;gap:8px;align-content:start">
    <div class="l-node hq"><h4>${I.crown(15)} 总部 · 一品湘餐饮（一个商户，一个老板）</h4>
      <div class="it">人：老板、总部管理员、区域经理、财务</div>
      <div class="it">商品库：总部商品、价格方案、选项模板、配方 → 下发（预览、立即或定时、记录、退回）</div>
      <div class="it">品牌：一品湘 YPX、好吃党 HCD；会员属于品牌</div>
      <div class="it">活动、连锁券、储值方案；门店权限表、下发设置</div>
      <div class="it">首页、合并报表、店间往来、对账账单合并</div></div>
    <div class="l-down">↓ 门店组：定价格方案、活动范围、区域经理管哪些店</div>
    <div class="l-row3" style="grid-template-columns:repeat(4,minmax(0,1fr))">${mini('马尼拉区', '4 家 · 区域经理 Mark')}${mini('宿务区', '1 家 · 价格方案 −5%')}${mini('机场店', 'T3 · 价格方案 +15%')}${mini('新加坡', '1 家 · S$ 逐个写价')}</div>
    <div class="l-down">↓ 门店（各自的钱箱、厨房、配送范围、员工排班）</div>
    <div class="l-row3">${ST.map(s => mini(`<span class="l-dot" style="background:${s.c};margin-right:5px"></span>${s.n}`, s.br.join('、') + (s.cur ? ' · S$' : ' · ₱'))).join('')}</div>
    <div class="l-down">↓ 开通品牌 = 分店（网址、营业时间、平台店、评价）</div>
    <div class="l-node cus"><h4>顾客</h4>
      <div class="it">品牌页自动选最近、能送到、营业中的分店，可以换；商城一个品牌一张卡</div>
      <div class="it">会员一个号（YPX000112 到哪家分店都一样）</div>
      <div class="it">钱包全连锁通用（同一种币种）；连锁券在适用的分店都能用</div></div>
  </div>`
  const who = [['商品名字、图片、选项、配方', '总部', ''], ['价格', '总部价 → 价格方案 → 门店 ±10%', ''], ['卖不卖（上下架）', '门店（总部可以设“必卖”）', ''], ['售罄、仅剩 N 份', '门店', ''], ['本地商品', '门店（总部可以关）', ''], ['活动', '总部 + 门店一起挑', ''], ['券', '连锁券跨店，门店券只限本店', ''], ['会员', '品牌', ''], ['储值、退款余额', '全连锁通用（同币种）', ''], ['员工', '一份资料，几家店各有角色', ''], ['钱箱、交班、配送范围、桌台', '门店', '']]
  const right = `<div style="display:grid;gap:10px;align-content:start">
    <div class="l-node st"><h4>谁管什么</h4><table class="ot" style="width:100%">${who.map(([a, b]) => `<tr><td style="font-size:12.5px;padding:4px 6px">${a}</td><td style="font-size:12.5px;padding:4px 6px"><b>${b}</b></td></tr>`).join('')}</table></div>
    <div class="l-node st"><h4>分五批，每批一个 PR</h4>
      ${[['一', '总部、门店和人', '总部身份和首页、门店组、开分店、员工跨店、总部角色、权限表下发'], ['二', '商品库和下发', '总部商品、价格方案、门店改价、下发预览和定时、门店目录'], ['三', '品牌、会员和顾客端', '品牌升到总部、分店、会员一个号、品牌页选分店、商城一张卡'], ['四', '活动和券', '总部活动、连锁券、谁出钱、报表里的优惠拆分'], ['五', '钱包和设置', '全连锁钱包、储值方案、合并钱包、店间往来、设置下发']].map(([n, t, d]) => `<div class="it"><b>第${n}批 ${t}</b>：${d}</div>`).join('')}</div>
    <div class="l-node mon"><h4>动钱的地方（按两条铁规则验算）</h4>
      <div class="it"><b>LS1–LS7</b>：门店价 = 按方案算的价（改价在范围里）；总部活动和门店活动一起挑；连锁券只在适用门店用；总部出 + 门店出 = 店铺出资；会员单号全品牌；合并 = 各店相加；下发不改旧单</div>
      <div class="it"><b>W45–W50</b>：账本加“商户账”；每本账相加 = 0；一张单只动一本账；店间往来之和 + 顾客手里的 = 0；合并钱包一进一出；充值按总部方案</div>
      <div class="it"><b>样例</b>：LS-S1 价格方案、LS-S2 总部活动和连锁券、LS-S3 会员单号、B-S37 马卡蒂充 BGC 用 Ortigas 退、B-S38 合并钱包</div></div>
    <div class="k-note" style="text-align:center">第一版只做直营（一个老板一份钱）；加盟以后另出方案（Q1）。</div>
  </div>`
  return board('14 · 总览：总部、门店组、门店、分店、顾客', '一个商户 = 一个总部；门店组用来定价格方案和管理范围；门店开通品牌就是分店。商品在总部建、下发到门店；会员跟品牌走；钱包同币种全连锁通用。',
    `<div class="frames"><div style="width:1480px;display:grid;grid-template-columns:minmax(0,1.05fr) minmax(0,1fr);gap:18px">${left}${right}</div></div>`)
}
