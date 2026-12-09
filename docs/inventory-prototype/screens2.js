// 库存管理 · 效果图原型第 7–12 张（接 index.html 里的工具函数）。数字都是示意数据，和第 1–6 张对得上。

// ===================== 07 损耗 =====================
S[7] = () => {
  const reasons = ['过期', '变质', '做坏了', '掉了洒了', '员工餐', '试吃送人', '领用', '其他']
  const p = phone(`${sb('wht', '14:06')}${rtop('报损', `<span class="k-hint">吧台</span>`)}
    <div class="wpb" style="gap:8px">
      <div class="k-seg" style="align-self:flex-start"><span>库存品</span><span class="on">商品（按配方展开）</span></div>
      <div class="k-wrow on"><div class="t"><span class="k-ic" style="width:26px;height:26px;font-size:15px">🧋</span>鲜奶茶 · 大杯<span class="sp"></span><span class="k-step"><span class="b"><i>1</i><span>杯</span></span></span></div>
        <div class="m">展开扣：红茶叶 10 g · 鲜奶 120 ml · 果糖 30 ml · 杯子·大 1 · 杯盖 1 · 吸管 1</div></div>
      <div class="k-wsec">原因</div>
      <div class="k-chips2">${reasons.map(r => `<span class="${r === '做坏了' ? 'on' : ''}">${r}</span>`).join('')}</div>
      <div class="k-wsec">照片 <span style="font-weight:500;color:#78716c;font-size:11.5px">做坏了可以不拍；过期、变质必须拍</span></div>
      <div style="display:flex;gap:8px">${pho('🧋', '', 'width:68px;height:68px')}<div class="pho" style="width:68px;height:68px;background:#fff;border:1.5px dashed #d6d3d1;color:#a8a29e">${I.cam(18)}</div></div>
      <div class="k-wsec">说明</div>
      <div class="k-wrow" style="font-size:13.5px">摇杯时盖子没盖紧，洒了一半</div>
      <div class="k-wrow"><div class="t" style="font-size:13.5px">成本<span class="sp"></span>₱25.60</div><div class="m">₱500 以下直接生效；超过 ₱500 要经理批，批之前账面不减。</div></div>
    </div>
    <div class="rfoot"><span class="wbtn">取消</span><span class="wbtn pri" style="flex:2">确认报损</span></div>`)
  const rb = (t, amt, pct, w, c = '') => `<div class="k-rb"><span>${t}</span><span class="tr"><i class="${c}" style="width:${w}%"></i></span><b>₱${amt}</b><em>${pct}</em></div>`
  const bars = `<div class="k-card"><div class="hd"><h3>按原因</h3><span class="sp"></span><span class="k-hint">本周 12-07 周一 至今</span></div><div class="bd" style="gap:2px">
    ${rb('过期', '412.60', '33.3%', 100)}
    ${rb('变质', '286.40', '23.1%', 69)}
    ${rb('员工餐', '180.00', '14.5%', 44, 'g')}
    ${rb('做坏了', '148.80', '12.0%', 36)}
    ${rb('掉了洒了', '92.10', '7.4%', 22)}
    ${rb('退货损耗', '76.80', '6.2%', 19, 'p')}
    ${rb('试吃送人', '43.60', '3.5%', 11, 'g')}
    <div class="k-kv" style="border-top:1px dashed #e3d3bb;margin-top:4px;padding-top:6px"><span>合计</span><b>₱1,240.30</b></div>
    <div class="k-hint">紫色的“退货损耗”是系统自动记的：订单退货里已经做了的（3 杯大杯鲜奶茶 × ₱25.60）。员工餐、试吃送人是灰色，算损耗但不算“浪费”。</div></div></div>`
  const items = `<div class="k-card"><div class="hd"><h3>按库存品（前 5）</h3></div><div class="bd np"><table class="ot">
    <tr><td>${nm('🥬', '青菜')}</td><td class="r">2.7 kg</td><td class="r"><b>₱243.00</b></td></tr>
    <tr><td>${nm('🥛', '鲜奶')}</td><td class="r">2 盒 120 ml</td><td class="r"><b>₱206.07</b></td></tr>
    <tr><td>${nm('🍗', '鸡腿')}</td><td class="r">6 个</td><td class="r"><b>₱111.60</b></td></tr>
    <tr><td>${nm('⚫', '熟珍珠', '半成品 · 4 小时到了倒掉')}</td><td class="r">1,500 g</td><td class="r"><b>₱90.00</b></td></tr>
    <tr><td>${nm('🥩', '五花肉')}</td><td class="r">0.25 kg</td><td class="r"><b>₱80.00</b></td></tr></table></div></div>`
  const appr = `<div class="k-card" style="border-color:#ecc97a"><div class="hd" style="background:#fff8e6"><h3>${I.warn(15)} 等你批 · BS-0032</h3><span class="sp"></span>${st('low', '超过 ₱500')}</div><div class="bd">
    <div style="display:flex;gap:10px">${pho('🥩', 'g2', 'width:74px;height:74px')}<div style="display:grid;gap:3px;font-size:13px"><b style="font-size:14.5px">五花肉 2 kg · 变质 · ₱640.00</b><span class="k-hint">${av('成', 1)} 阿成 今天 14:02 · 冷冻柜</span><span>“冷冻柜门昨晚没关严，最上面两袋软了、有味道”</span></div></div>
    <div class="k-hint">批之前不生效：账面、损耗报表都还没算这一笔。驳回要写原因，阿成手机上能看到。</div>
    <div class="row"><span class="sp"></span><span class="ob sm">驳回</span><span class="ob sm pri">批准</span></div></div></div>`
  const list = `<div class="k-card"><div class="hd"><h3>报损单</h3><span class="sp"></span><span class="k-hint">全部 ${I.right}</span></div><div class="bd np"><table class="ot">
    <tr><th>单号</th><th>时间</th><th>东西</th><th>原因</th><th class="r">成本</th><th>谁</th></tr>
    <tr class="k-hl"><td>BS-0032</td><td class="num">12-09 14:02</td><td>五花肉 2 kg</td><td>变质 ${I.cam(12)}</td><td class="r">₱640.00</td><td>${st('low', '待批')}</td></tr>
    <tr><td>BS-0031</td><td class="num">12-09 13:52</td><td>青菜 0.6 kg</td><td>变质 ${I.cam(12)}</td><td class="r">₱54.00</td><td>${av('林', 1)}</td></tr>
    <tr><td style="color:#6d28d9">退货 #45</td><td class="num">12-09 13:40</td><td>鲜奶茶 · 大杯 × 1</td><td>退货损耗</td><td class="r">₱25.60</td><td><span class="k-hint">DineIn-58</span></td></tr>
    <tr><td>BS-0030</td><td class="num">12-08 21:30</td><td>鲜奶 2 盒</td><td>过期 ${I.cam(12)}</td><td class="r">₱194.67</td><td>${av('林', 1)}</td></tr>
    <tr><td>BS-0029</td><td class="num">12-08 13:10</td><td>员工餐 · 鸡腿饭 × 4</td><td>员工餐</td><td class="r">₱180.00</td><td>${av('王', 1)}</td></tr></table></div></div>`
  const set = `<div class="k-card"><div class="hd"><h3>原因设置</h3><span class="sp"></span><span class="k-hint">店主改</span></div><div class="bd" style="gap:0">
    <div class="k-row"><span class="l">必须拍照</span><span>过期、变质</span></div>
    <div class="k-row"><span class="l">要经理批</span><span>单张超过 <b>₱500</b></span></div>
    <div class="k-row"><span class="l">原因</span><span class="k-hint">可以改名、加新的；退货损耗是系统的，不能删</span></div>
    <div class="k-row"><span class="l">赠品</span><span class="k-hint">买赠送出去的算“赠送成本”，不算损耗</span></div></div></div>`
  const kpis = `<div class="c-kpis" style="grid-template-columns:repeat(4,minmax(0,1fr))">
    <div class="c-kpi"><span>本周损耗（3 天）</span><b>₱1,240.30</b><em>占进货 5.2%（本周进货 ₱23,850）</em></div>
    <div class="c-kpi"><span>上周（7 天）</span><b>₱1,580.00</b><em>日均 ₱226 · 本周日均 ₱413，<b style="color:#b3261e">偏高</b></em></div>
    <div class="c-kpi"><span>待批</span><b style="color:#b45309">1 张</b><em>₱640.00 · 批了才算</em></div>
    <div class="c-kpi"><span>退货损耗</span><b>3 杯</b><em>₱76.80 · 系统自动</em></div></div>`
  const doc = `<div class="ocard" style="width:1080px;display:grid;gap:12px">
    <div class="row"><h3 style="font-size:18px">损耗</h3><span class="k-hint">马卡蒂小馆</span><span class="sp"></span>${tabs([['报损单'], ['损耗报表'], ['原因设置']], '损耗报表')}</div>
    ${kpis}
    <div style="display:grid;grid-template-columns:minmax(0,1fr) 400px;gap:12px">
      <div style="display:grid;gap:12px;align-content:start">${bars}${list}</div>
      <div style="display:grid;gap:12px;align-content:start">${appr}${items}${set}</div></div></div>`
  return board('07 · 损耗：手机上报损，后台按原因看、审批（第二批）', '左：小林把做坏的一杯大杯鲜奶茶报损，选“商品”就按配方展开扣原料，成本 ₱25.60 直接生效。右：后台本周损耗 ₱1,240.30，按原因排；阿成报的五花肉 ₱640 超过 ₱500，要经理批了才算。订单退货里已经做了的，系统自动记“退货损耗”。',
    `<div class="frames">${col(p, '<b>员工工作台</b>：选商品自动展开、选原因、拍照')}${col(doc, '<b>后台“库存 → 损耗”</b>：按原因、待批、按库存品')}</div>`)
}

// ===================== 08 报表：理论 vs 实际 =====================
S[8] = () => {
  const kpis = `<div class="c-kpis" style="grid-template-columns:repeat(5,minmax(0,1fr))">
    <div class="c-kpi"><span>销售额（不含税）</span><b>₱184,300</b><em>订单里分摊好的金额，不另算</em></div>
    <div class="c-kpi"><span>理论成本</span><b>₱52,120</b><em>成本率 28.3% · 按销量 × 配方</em></div>
    <div class="c-kpi"><span>实际成本</span><b style="color:#b3261e">₱55,860</b><em>成本率 30.3% · 期初 + 进 − 期末</em></div>
    <div class="c-kpi"><span>登记的损耗</span><b>₱1,580</b><em>报损、退货损耗</em></div>
    <div class="c-kpi"><span>说不清的差异</span><b style="color:#b3261e">₱2,160</b><em>不见了：偷、多给、收货少了…</em></div></div>`
  // 瀑布图：理论 → + 登记损耗 → + 不明 → 实际（纵轴从 50k 起，只看差的部分）
  const H = 150, base = 50000, top = 56600, y = (v) => 22 + (top - v) / (top - base) * H
  const bar = (x, v0, v1, c, l1, l2, amt) => `<rect x="${x}" y="${y(v1)}" width="68" height="${y(v0) - y(v1)}" rx="4" fill="${c}"/><text x="${x + 34}" y="${y(v1) - 6}" text-anchor="middle" font-size="12" font-weight="700" fill="#2b211c">${amt}</text><text x="${x + 34}" y="${H + 40}" text-anchor="middle" font-size="12" fill="#6b5a4e">${l1}</text><text x="${x + 34}" y="${H + 55}" text-anchor="middle" font-size="11" fill="#8a7b6f">${l2}</text>`
  const link = (x, v) => `<line x1="${x}" x2="${x + 20}" y1="${y(v)}" y2="${y(v)}" stroke="#8a7b6f" stroke-dasharray="2 2"/>`
  const wf = `<svg width="100%" viewBox="0 0 370 ${H + 62}">
    ${[50000, 52000, 54000, 56000].map(v => `<line x1="34" x2="366" y1="${y(v)}" y2="${y(v)}" stroke="#f1e8da" stroke-dasharray="3 3"/><text x="0" y="${y(v) + 4}" font-size="11" fill="#8a7b6f">${(v / 1000).toFixed(0)}k</text>`).join('')}
    ${bar(42, base, 52120, '#b9a58c', '理论', '该用的', '₱52,120')}${link(110, 52120)}
    ${bar(130, 52120, 53700, '#7c3aed', '+ 损耗', '登记过的', '₱1,580')}${link(198, 53700)}
    ${bar(218, 53700, 55860, '#c0392b', '+ 说不清', '不见了', '₱2,160')}${link(286, 55860)}
    ${bar(298, base, 55860, '#2b211c', '= 实际', '用掉的', '₱55,860')}</svg>
    <div class="k-hint">纵轴从 ₱50,000 起，放大差的部分。</div>`
  const R = [
    ['🥩', '五花肉', '22.4 kg', '₱7,168.00', '25.6 kg', '₱8,192.00', '0.5 kg · ₱160.00', '2.7 kg', '₱864.00', '11.8%', 'bad'],
    ['🥛', '鲜奶', '118,400 ml', '₱11,248.00', '124,000 ml', '₱11,780.00', '2,000 ml · ₱190.00', '3,600 ml', '₱342.00', '3.0%', ''],
    ['🦐', '虾仁', '6.0 kg', '₱3,600.00', '6.5 kg', '₱3,900.00', '—', '0.5 kg', '₱300.00', '8.3%', 'bad'],
    ['🫖', '红茶叶', '6,800 g', '₱5,440.00', '7,150 g', '₱5,720.00', '100 g · ₱80.00', '250 g', '₱200.00', '3.6%', ''],
    ['🍗', '鸡腿', '410 个', '₱7,626.00', '421 个', '₱7,830.60', '4 个 · ₱74.40', '7 个', '₱130.20', '1.7%', ''],
    ['🥤', '杯子 · 大', '1,180 个', '₱3,776.00', '1,220 个', '₱3,904.00', '10 个 · ₱32.00', '30 个', '₱96.00', '2.5%', ''],
    ['🥬', '青菜', '38 kg', '₱3,420.00', '44 kg', '₱3,960.00', '5 kg · ₱450.00', '1 kg', '₱90.00', '2.3%', ''],
  ]
  const tb = `<table class="ot"><tr><th>库存品</th><th class="r">理论用量（该用的）</th><th class="r">实际用量</th><th class="r">登记的损耗</th><th class="r">说不清的</th><th class="r">金额</th><th class="r">占该用的</th></tr>
    ${R.map(r => `<tr class="${r[10] === 'bad' ? 'k-bad' : ''}"><td>${nm(r[0], r[1])}</td><td class="r num">${r[2]}<span class="k-hint" style="display:block">${r[3]}</span></td><td class="r num">${r[4]}<span class="k-hint" style="display:block">${r[5]}</span></td><td class="r num" style="font-size:12.5px">${r[6]}</td><td class="r num k-negt">${r[7]}</td><td class="r num"><b>${r[8]}</b></td><td class="r">${r[10] === 'bad' ? `<span class="k-st out">${r[9]}</span>` : r[9]}</td></tr>`).join('')}
    <tr><td style="color:#8a7b6f">其他 121 样</td><td class="r num">₱9,842.00</td><td class="r num">₱10,573.40</td><td class="r num">₱593.60</td><td></td><td class="r num"><b>₱137.80</b></td><td></td></tr>
    <tr class="k-sum"><td>合计</td><td class="r">₱52,120.00</td><td class="r">₱55,860.00</td><td class="r">₱1,580.00</td><td></td><td class="r">₱2,160.00</td><td></td></tr></table>`
  const left = `<div class="k-card"><div class="hd"><h3>说不清的差异，按金额排</h3><span class="sp"></span><span class="k-hint">占该用的超过 5% 标红 · 点一行看这件的流水</span></div><div class="bd np">${tb}</div></div>`
  const weeks = `<div class="k-card"><div class="hd"><h3>每周成本率</h3></div><div class="bd np"><table class="ot">
    <tr><th>周</th><th class="r">理论</th><th class="r">实际</th><th class="r">差</th></tr>
    <tr><td>11-09</td><td class="r">28.1%</td><td class="r">29.6%</td><td class="r">1.5</td></tr>
    <tr><td>11-16</td><td class="r">28.4%</td><td class="r">30.8%</td><td class="r k-negt">2.4</td></tr>
    <tr><td>11-23</td><td class="r">28.0%</td><td class="r">29.5%</td><td class="r">1.5</td></tr>
    <tr class="k-hl"><td>11-30</td><td class="r">28.3%</td><td class="r">30.3%</td><td class="r">2.0</td></tr></table>
    <div class="k-hint" style="padding:8px 12px">差 = 实际 − 理论（百分点）。理论成本率高，就是配方或售价的问题；差得多，就是店里管的问题。</div></div></div>`
  const next = `<div class="k-card"><div class="hd"><h3>${I.info(15)} 五花肉怎么查</h3><span class="sp"></span><span class="k-hint">差得最多的一样，系统给的查法</span></div><div class="bd" style="gap:6px;font-size:13px">
    <div>1. 看流水：这 7 天收了 3 次货，有一次 <b>照订货单写了 8 kg，没过秤</b></div>
    <div>2. 看做法卡：红烧肉一份 120 g，<b>出成率</b>写的是 75%，实测可能更低</div>
    <div>3. 每天收档盘点加上五花肉，盯一周</div>
    <div class="row"><span class="ob sm">看流水</span><span class="ob sm">加进收档盘点</span></div></div></div>`
  const inner = `${head('报表', '两次全盘之间，该用多少、实际用了多少、登记了多少损耗、还有多少说不清。只读，不改任何订单金额。', `${storeSel()}<span class="ob">${I.dl(14)} 导出 Excel</span>`)}
    ${tabs([['理论 vs 实际'], ['进销存汇总'], ['商品成本和毛利'], ['损耗'], ['进货和进价']], '理论 vs 实际')}
    <div class="row" style="gap:8px;font-size:13px"><span class="pill">11-30 08:00 全盘 PD-0010 ${I.chev}</span><span style="color:#8a7b6f">到</span><span class="pill">12-07 08:00 全盘 PD-0012 ${I.chev}</span><span class="k-hint">上周一到这周一，7 天</span></div>
    ${kpis}
    <div style="display:grid;grid-template-columns:minmax(0,1fr) 400px;gap:12px;min-height:0">
      <div style="display:grid;gap:12px;align-content:start">${left}${next}</div>
      <div style="display:grid;gap:12px;align-content:start"><div class="k-card"><div class="hd"><h3>差在哪</h3></div><div class="bd">${wf}</div></div>${weeks}</div></div>`
  return board('08 · 报表“理论 vs 实际”：该用多少、用了多少、说不清的有多少（第四批）', '上周卖了 ₱184,300（不含税）。按销量和配方，原料该用 ₱52,120（成本率 28.3%）；按两次全盘算，实际用掉 ₱55,860（30.3%）。差的 ₱3,740 里，₱1,580 是登记过的损耗，₱2,160 说不清。按金额排，五花肉和虾仁差得最多，标红让店主去查。',
    `<div class="frames">${pc('报表', inner, 'width:1580px;height:960px')}</div>`)
}

// ===================== 09 调拨和要货 =====================
S[9] = () => {
  const L = [
    ['DB-0005', '马卡蒂小馆 → BGC 店', '3 样 · ₱1,350.00', st('low', '已收 · 少 200 g'), 1],
    ['DB-0004', '马卡蒂小馆 → BGC 店 · 今天 13:30 发', '2 样 · ₱820.00', st('way', '在途'), 0],
    ['DB-0003', 'BGC 店 → 马卡蒂小馆', '1 样 · ₱240.00', st('out', '在途 4 天'), 0],
    ['YH-0004', 'BGC 店 向 马卡蒂小馆 要货', '4 样', st('off', '等发货'), 0],
    ['DB-0002', '马卡蒂小馆 → BGC 店', '5 样 · ₱2,118.40', st('ok', '已收'), 0],
  ]
  const list = `<div class="k-card"><div class="hd"><div class="k-fil">${[['全部', 5], ['调出', 3], ['调入', 1], ['要货', 1]].map(([t, n], i) => `<span class="k-chip ${i === 0 ? 'on' : ''}">${t}<small>${n}</small></span>`).join('')}</div></div><div class="bd np"><table class="ot">
    ${L.map(r => `<tr class="${r[4] ? 'k-hl' : ''}"><td><b>${r[0]}</b><span class="k-hint" style="display:block">${r[1]}</span></td><td class="r" style="font-size:12.5px">${r[2]}</td><td class="r">${r[3]}</td></tr>`).join('')}</table></div>
    <div class="hd" style="border-top:1px solid var(--o-line);border-bottom:0"><span class="k-hint">只在同一个老板的门店之间。中央厨房就是一家不开顾客点单的门店，做好半成品再调出去。</span></div></div>`
  const warn = `<div class="kp">${I.warn(14)}<span><b>DB-0003 在途 4 天还没收货</b>：BGC 店 12-05 发出的打包盒。超过 3 天两边都提醒。<span class="ob sm" style="margin-left:4px">提醒马卡蒂小馆收货</span></span></div>`
  const tl = `<div class="k-tl">
    <div><b>要货 YH-0003</b><small>12-08 15:10 · BGC 店 ${av('M', 1)} Mia</small><span>生珍珠 5 kg、黑糖 3 kg、杯盖 500 个</span></div>
    <div><b>发出</b><small>12-09 09:30 · 马卡蒂小馆 ${av('王', 1)} 王</small><span>照要货单发，可以改数量；马卡蒂小馆账面马上减，记“在途”</span></div>
    <div class="w"><b>收货</b><small>12-09 11:05 · BGC 店 ${av('M', 1)} Mia</small><span>生珍珠破了一袋，实收 4,800 g，拍了照</span></div></div>`
  const tb = `<table class="ot"><tr><th>库存品</th><th class="r">要</th><th class="r">发出</th><th class="r">实收</th><th class="r">调出金额</th><th class="r">调入金额</th><th class="r">途中损耗</th></tr>
    <tr class="k-hl"><td>${nm('⚫', '生珍珠', '马卡蒂平均 ₱0.12 / g')}</td><td class="r">5 kg</td><td class="r">5,000 g</td><td class="r"><b>4,800 g</b></td><td class="r">₱600.00</td><td class="r">₱576.00</td><td class="r k-negt">200 g · ₱24.00</td></tr>
    <tr><td>${nm('🟫', '黑糖', '₱0.10 / g')}</td><td class="r">3 kg</td><td class="r">3,000 g</td><td class="r"><b>3,000 g</b></td><td class="r">₱300.00</td><td class="r">₱300.00</td><td class="r">—</td></tr>
    <tr><td>${nm('⭕', '杯盖', '₱0.90 / 个')}</td><td class="r">500 个</td><td class="r">500 个</td><td class="r"><b>500 个</b></td><td class="r">₱450.00</td><td class="r">₱450.00</td><td class="r">—</td></tr>
    <tr class="k-sum"><td colspan="4">合计</td><td class="r">₱1,350.00</td><td class="r">₱1,326.00</td><td class="r">₱24.00</td></tr></table>`
  const two = `<div class="k-grid2">
    <div class="k-card"><div class="hd"><h3>马卡蒂小馆（调出）</h3></div><div class="bd" style="gap:2px">
      <div class="k-kv"><span>09:30 调出 生珍珠</span><b class="k-negt">−5,000 g · −₱600.00</b></div>
      <div class="k-kv"><span>11:05 途中损耗（算调出店）</span><b>200 g · ₱24.00 进本店损耗</b></div>
      <div class="k-hint">按调出店当时的平均成本调，不加价，都是同一个老板的钱。</div></div></div>
    <div class="k-card"><div class="hd"><h3>BGC 店（调入）</h3></div><div class="bd" style="gap:2px">
      <div class="k-kv"><span>11:05 调入 生珍珠</span><b class="k-pos">+4,800 g · +₱576.00</b></div>
      <div class="k-kv"><span>原有 2,000 g · ₱260.00</span><b>→ 6,800 g · ₱836.00</b></div>
      <div class="k-kv"><span>平均成本</span><b>₱0.13 → ₱0.1229 / g</b></div></div></div></div>`
  const det = `<div class="k-card"><div class="hd"><h3 style="font-size:17px">调拨单 DB-0005</h3>${st('low', '已收货 · 少 200 g')}<span class="sp"></span><span class="k-hint">来源 要货单 YH-0003</span></div><div class="bd" style="gap:12px">
    ${tl}${tb}${two}
    <div class="row"><span class="k-hint">${I.lock(12)} 收货以后不能撤销。收错了开一张反向调拨（BGC 店 → 马卡蒂小馆）。途中损耗默认算调出店，设置里可以改成算调入店。</span><span class="sp"></span><span class="ob sm">开反向调拨</span></div></div></div>`
  const inner = `${head('调拨', '同一个老板的门店之间调货和要货：发出 → 在途 → 收货。按调出店的平均成本调，不加价。', `${storeSel('全部门店')}<span class="ob">要货</span><span class="ob pri">${I.plus(14)} 新建调拨</span>`)}
    ${tabs([['调拨单'], ['要货单', '!1'], ['在途', '2']], '调拨单')}
    <div style="display:grid;grid-template-columns:440px minmax(0,1fr);gap:12px;min-height:0">
      <div style="display:grid;gap:12px;align-content:start">${warn}${list}</div>
      <div style="display:grid;gap:12px;align-content:start">${det}</div></div>`
  return board('09 · 调拨和要货：分店向总店要货，路上少了记途中损耗（第五批）', 'BGC 店昨天向马卡蒂小馆要生珍珠、黑糖、杯盖（要货单 YH-0003）；马卡蒂小馆今天 09:30 照单发出，账面马上减、记在途；BGC 店 11:05 收货，生珍珠破了一袋只收到 4,800 g。₱600 里 ₱576 进了 BGC 店，₱24 记途中损耗，算调出店。',
    `<div class="frames">${pc('调拨', inner, 'width:1580px;height:860px')}</div>`)
}

// ===================== 10 售罄联动 =====================
S[10] = () => {
  const ci = (e, n, d, pr, tag = '', off = false) => `<div class="k-ci ${off ? 'off' : ''}"><div class="im">${e}${off ? '<div class="so">今日售完</div>' : ''}</div><div><b>${n}</b><div class="d">${d}</div><div class="pr"><em>₱${pr}</em>${tag}<span class="sp"></span>${off ? '<span class="k-so">售完</span>' : `<span class="add">${I.plus(14)}</span>`}</div></div></div>`
  const c1 = phone(`${sb()}<div class="k-chd"><b>马卡蒂小馆</b><small>奶茶 · 正餐 · 30 分钟送达 · 满 ₱200 减 ₱20</small></div>
    <div class="k-cbody"><div class="k-ccat"><div>热卖</div><div class="on">奶茶</div><div>果茶</div><div>饭</div><div>小吃</div></div>
      <div class="k-clist">
        ${ci('🧋', '鲜奶茶', '红茶 + 鲜奶，可加珍珠', '100 起')}
        ${ci('🥭', '芒果冰沙', '新鲜芒果现打', '130', '<span class="chip gd">仅剩 3 份</span>')}
        ${ci('🧋', '珍珠奶茶', '招牌黑糖珍珠', '110', '', true)}
        ${ci('🥛', '黑糖珍珠鲜奶', '鲜奶 + 黑糖珍珠', '125', '', true)}
        ${ci('🍠', '芋圆珍珠', '芋圆、珍珠、奶茶', '130', '', true)}
        ${ci('🍋', '柠檬红茶', '现切柠檬', '90')}
      </div></div>`)
  const c2 = phone(`${sb()}<div style="flex:none;height:170px;background:#f1dfc4;display:grid;place-items:center;font-size:72px">🧋</div>
    <div class="k-csheet">
      <div><b style="font-size:18px;color:var(--ink)">鲜奶茶</b><div style="font-size:12px;color:var(--muted)">红茶 + 鲜奶，可加珍珠</div></div>
      <div class="k-cg"><b>规格<small>必选</small></b><div class="k-copts"><span>中杯 ₱100</span><span class="on">大杯 ₱120</span></div></div>
      <div class="k-cg"><b>加料<small>可多选</small></b><div class="k-copts"><span class="off">加珍珠 +₱15 <i>售完</i></span><span class="on">加椰果 +₱15</span><span>加布丁 +₱20</span></div></div>
      <div class="k-cg"><b>甜度</b><div class="k-copts"><span>正常</span><span class="on">少糖</span><span>无糖</span></div></div>
      <div class="k-cg"><b>冰量</b><div class="k-copts"><span class="on">正常冰</span><span>少冰</span><span>去冰</span></div></div>
      <div style="font-size:12px;color:var(--muted);background:#fff3d6;border-radius:8px;padding:6px 9px">“加珍珠”自动停了，奶茶本身照卖；必选的选项全部售完，商品才跟着售完。</div>
      <div style="display:flex;gap:10px;align-items:center;margin-top:auto"><b style="color:var(--red);font-size:18px">₱135</b><span class="sp" style="flex:1"></span><span class="cta">加入购物车</span></div></div>`)
  const tile = (n, p, left, so = '', c = '') => `<div class="k-tile ${so ? 'so' : ''}"><b>${n}</b><span class="p">₱${p}</span>${so ? `<span style="font-size:11.5px;color:#b3261e;font-weight:700">${so}</span>` : `<span><span class="k-left">还能做 ${left}</span></span>`}${c ? `<span class="c">${c}</span>` : ''}</div>`
  const pos = `<div class="ocard" style="width:780px;display:grid;gap:12px">
    <div class="k-banner"><span class="ic">⚠️</span><div style="flex:1"><b>熟珍珠不够了：3 件商品、1 个选项自动售罄</b><p>珍珠奶茶、黑糖珍珠鲜奶、芋圆珍珠，选项“加珍珠”。<b>记得在外卖平台也关掉</b>：Grab（马卡蒂小馆、好吃党外卖）、foodpanda（马卡蒂小馆）。煮好一批、做完加工单，会自动恢复，到时再提醒你去平台打开。</p></div><span class="ob sm">已在平台关掉</span></div>
    <div class="row"><h3 style="font-size:16px">堂食点单 · 3 号桌</h3><span class="sp"></span>${tabs([['热卖'], ['奶茶'], ['果茶'], ['饭'], ['小吃']], '奶茶')}</div>
    <div class="k-gridpos">
      ${tile('鲜奶茶 · 中杯', '100', 330)}${tile('鲜奶茶 · 大杯', '120', 220)}${tile('芒果冰沙', '130', 3)}${tile('柠檬红茶', '90', 40)}
      ${tile('珍珠奶茶', '110', 0, '自动售罄 · 熟珍珠 0 g', st('out', '自动'))}${tile('黑糖珍珠鲜奶', '125', 0, '自动售罄 · 熟珍珠 0 g', st('out', '自动'))}${tile('芋圆珍珠', '130', 0, '自动售罄 · 熟珍珠 0 g', st('out', '自动'))}${tile('桂花乌龙', '95', 0, '手动售罄 · 店员点的', st('off', '手动'))}</div>
    <div class="k-grid2" style="gap:12px">
      <div class="k-card"><div class="hd"><h3>“还能做”怎么算</h3></div><div class="bd" style="gap:4px;font-size:12.5px">
        <div>只看开了<b>卖完就停</b>的库存品：账面 ÷ 一份用量，取最小的、向下取整。</div>
        <div class="k-kv"><span>芒果冰沙：芒果 1,050 g ÷ 300 g</span><b>3.5 → 3</b></div><div class="k-kv"><span>鲜奶茶大杯：鲜奶 26,400 ml ÷ 120</span><b>220</b></div><div class="k-kv"><span>杯子·大（卖完就停关着）</span><b>不算</b></div>
        <div class="k-hint">手动售罄优先：桂花乌龙是店员点的，库存回来也不会自动恢复。</div></div></div>
      <div class="k-card"><div class="hd"><h3>门店设置</h3></div><div class="bd" style="gap:0">
        <div class="k-row"><span class="l" style="width:150px">顾客端显示“仅剩 N 份”</span>${sw(1)}<span class="k-hint">剩 <b>5</b> 份以内</span></div>
        <div class="k-row"><span class="l" style="width:150px">店员端显示“还能做”</span>${sw(1)}</div>
        <div class="k-row"><span class="l" style="width:150px">售罄、恢复时提醒平台</span>${sw(1)}<span class="k-hint">推送给店主、经理</span></div>
        <div class="k-hint" style="padding-top:6px">点单页、商城、代客下单、堂食、录平台单、消息助手都读同一个“还能卖几份”。</div></div></div></div></div>`
  return board('10 · 售罄联动：原料不够，商品和选项自动售罄；顾客“仅剩 3 份”，店员“还能做 3”（第一批）', '熟珍珠用完了（卖完就停开着）：三件带珍珠的商品自动售罄，鲜奶茶的“加珍珠”选项也停了，奶茶本身照卖。芒果只够 3 份，顾客端显示“仅剩 3 份”。店员点单页每件商品显示还能做几份。后台顶部提醒去 Grab、foodpanda 也关掉。',
    `<div class="frames">${col(c1, '<b>顾客点单页</b>：售完、仅剩 3 份')}${col(c2, '<b>选规格和加料</b>：“加珍珠”售完')}${col(pos, '<b>店员堂食点单</b>：还能做几份、自动和手动售罄、提醒去平台关掉')}</div>`)
}

// ===================== 11 超市、便利店 =====================
S[11] = () => {
  const sc = (e, n, q, pr, exp, cls = '') => `<div class="k-wrow ${cls}" style="padding:8px 10px"><div class="t" style="font-size:13.5px"><span class="k-ic" style="width:24px;height:24px;font-size:14px">${e}</span>${n}<span class="sp"></span><span style="font-weight:600;font-size:12.5px">${q}</span></div><div class="m">${pr} · 到期 <b style="color:#1f2328">${exp}</b></div></div>`
  const p = phone(`${sb('wht', '09:40')}${rtop('扫码收货', st('off', '福满多批发'))}
    <div class="wpb" style="gap:8px">
      <div class="k-scan"><div class="fr"><div class="bc"></div></div><div class="cap">对准箱子或商品上的条码</div></div>
      <div class="k-wrow on"><div class="t"><span class="k-ic" style="width:26px;height:26px;font-size:15px">🥤</span>可口可乐 330 ml 罐<span class="sp"></span>${st('ok', '箱码 = 1 箱 24 罐')}</div>
        <div class="k-step"><span class="b"><i>3</i><span>箱</span></span><span class="b e"><i></i><span>罐</span></span><span class="b"><span>₱</span><i style="min-width:40px">672</i><span>/ 箱</span></span></div>
        <div class="k-step"><span class="b"><span>到期</span><i style="min-width:92px">2027-06-30</i></span><span class="m">再扫一次同一个码 = +1 箱</span></div></div>
      <div class="k-wsec">这一单 · 4 样</div>
      ${sc('🥤', '可口可乐 330 ml 罐', '3 箱 · 72 罐', '₱672 / 箱', '2027-06-30', 'done')}
      ${sc('🧃', '维他奶 250 ml', '2 箱 · 48 盒', '₱540 / 箱', '2027-01-20', 'done')}
      ${sc('🍞', '吐司 · 白', '12 个', '₱48 / 个', '12-12', 'done')}
      ${sc('🥚', '鸡蛋 30 个装', '5 盒', '₱230 / 盒', '12-30', 'done')}
    </div>
    <div class="rfoot"><span class="wbtn">${I.cam(15)} 送货单</span><span class="wbtn pri" style="flex:2">确认入库 · ₱4,822.00</span></div>`)
  const R = [
    ['🥪', '三明治 · 火腿', 'RK-0214 · 12-07', '12-09 今天', '3 个', st('out', '今天到期'), '<span class="ob sm">报损</span>'],
    ['🍙', '饭团 · 金枪鱼', 'RK-0213 · 12-06', '12-08 已过期', '2 个', st('neg', '过期'), '<span class="ob sm pri">一键报损</span>'],
    ['🍞', '吐司 · 白', 'RK-0211 · 12-07', '12-10 明天', '5 个', st('exp', '临期'), ''],
    ['🥛', '鲜奶 1 L', 'RK-0205 · 12-04', '12-11', '8 盒', st('exp', '临期'), ''],
    ['🥤', '酸奶 · 杯装', 'RK-0205 · 12-04', '12-11', '14 杯', st('exp', '临期'), ''],
    ['🍮', '布丁 · 杯装', 'RK-0209 · 12-05', '12-12', '6 杯', st('exp', '临期'), ''],
  ]
  const tb = `<table class="ot"><tr><th>商品（就是库存品，按件）</th><th>批次（入库单）</th><th>到期</th><th class="r">这批还剩</th><th>状态</th><th></th></tr>
    ${R.map(r => `<tr class="${r[5].includes('neg') ? 'k-bad' : r[5].includes('out') ? 'k-hl' : ''}"><td>${nm(r[0], r[1])}</td><td class="k-mono">${r[2]}</td><td class="num"><b>${r[3]}</b></td><td class="r num">${r[4]}</td><td>${r[5]}</td><td>${r[6]}</td></tr>`).join('')}</table>`
  const fifo = `<div class="k-card"><div class="hd"><h3>先到期先出：鲜奶 1 L 的两个批次</h3><span class="sp"></span><span class="k-hint">卖出、报损、调出都自动先扣最早到期的</span></div><div class="bd" style="gap:8px">
    <div class="k-fifo"><span style="flex:8;background:#7c3aed">批次 A · 12-11 到期 · 8 盒</span><span style="flex:24;background:#2f7d4f">批次 B · 12-16 到期 · 24 盒</span></div>
    <div style="font-size:13px">顾客买 10 盒 → 先扣 <b>A 的 8 盒</b>，再扣 <b>B 的 2 盒</b>。货架上实际拿的可能是 B 的，盘点按总数盘，差异落在最早那批；要细的话可以按批次盘。</div>
    <div class="k-hint">成本还是平均成本，不按批次算。临期打折（一键做“指定商品打折”）以后再做。</div></div></div>`
  const side2 = `<div style="display:grid;gap:12px;align-content:start">
    <div class="k-card"><div class="hd"><h3>超市、便利店打开库存时</h3></div><div class="bd" style="gap:0">
      <div class="k-row"><span class="l">扣法</span><span>商品默认“<b>按件</b>”：卖 1 件扣 1 件</span></div>
      <div class="k-row"><span class="l">卖完就停</span>${sw(1)}<span class="k-hint">按件默认开</span></div>
      <div class="k-row"><span class="l">管保质期</span>${sw(1)}<span class="k-hint">超市、烘焙默认开</span></div>
      <div class="k-row"><span class="l">临期提醒</span><span>到期前 <b>3</b> 天 · 每件可改</span></div>
      <div class="k-row"><span class="l">条码</span><span class="k-hint">商品条码 = 1 件；箱码 = 1 箱（24 件）；同一件可以有多个码</span></div></div></div>
    <div class="k-card"><div class="hd"><h3>今天</h3></div><div class="bd" style="gap:2px">
      <div class="k-kv"><span>临期（3 天内）</span><b style="color:#7c3aed">5 批</b></div><div class="k-kv"><span>今天到期</span><b style="color:#b3261e">1 批</b></div><div class="k-kv"><span>已过期没处理</span><b style="color:#7a1f16">1 批 · ₱56.00</b></div>
      <div class="k-hint">过期的建议一键报损，原因自动填“过期”、要拍照。</div></div></div></div>`
  const inner = `${head('库存总览 · 临期和批次', '便利店的商品本身就是库存。进货扫箱码、填到期日；卖的时候先扣最早到期的批次。', `${storeSel('河马便利店 BGC')}<span class="ob">${I.scan(14)} 扫码收货</span><span class="ob">${I.box(14)} 盘点</span>`)}
    ${tabs([['全部库存', '1,286'], ['要补货', '24'], ['临期', '!5'], ['过期', '!1'], ['批次']], '临期')}
    <div style="display:grid;grid-template-columns:minmax(0,1fr) 330px;gap:12px;min-height:0">
      <div style="display:grid;gap:12px;align-content:start"><div class="k-card"><div class="bd np">${tb}</div></div>${fifo}</div>${side2}</div>`
  return board('11 · 超市、便利店：商品就是库存，扫箱码收货、批次和到期日、先到期先出（第一批按件，第四批保质期）', '左：河马便利店 BGC 的店员扫码收货：扫一次可乐的箱码就是 1 箱 24 罐，填进价和到期日。右：后台“临期”列出 3 天内到期的批次，过期的一键报损。卖出时系统先扣最早到期的那批。',
    `<div class="frames">${col(p, '<b>员工工作台</b>：扫箱码、填到期日')}${col(pc('库存总览', inner, 'width:1240px;height:820px', { shop: '河马便利店 BGC', sub: '超市 · BGC · 店主', mart: 1, buy: 1, cnt: 0, waste: 0 }), '<b>后台</b>：临期、过期、批次')}</div>`)
}

// ===================== 12 流程和分批 =====================
S[12] = () => {
  const it = (t, d) => `<div class="it"><b>${t}</b><span>${d}</span></div>`
  const flow = `<div class="k-flow">
    <div class="k-fbox"><h4><span class="k-pos">＋</span> 进来</h4>
      ${it('收货入库 RK-', '按订货单 DH- 收，或直接收；员工采购申请 CG- 交收据时一并入库')}
      ${it('调入 DB-', '同一个老板的别家店发来的（要货单 YH-）')}
      ${it('加工 SC-', '做出管库存的半成品（熟珍珠、卤肉）')}
      ${it('盘盈 PD-', '实盘比账面多')}
      ${it('冲回', '拒单、取消、还没做就退的，按当时扣的原样退回')}</div>
    <div class="k-fbox core"><h4>${I.box(16)} 库存：每家门店 × 每件库存品</h4>
      ${it('账面数量', '基本单位（克、毫升、个）的千分之一，整数')}
      ${it('库存金额', '精确到分；平均成本 = 金额 ÷ 数量')}
      ${it('批次', '管保质期的，按到期日分批，先到期先出')}
      ${it('库存流水', '每一笔都记：时间、种类、单号、数量、金额、谁；只追加，更正用新的一条')}
      ${it('还能卖几份', '跟着每次变动一起算 → 自动售罄、还能做几份、仅剩 3 份')}</div>
    <div class="k-fbox"><h4><span class="k-negt">－</span> 出去</h4>
      ${it('销售出库', '顾客下单、代客下单、堂食、加单、录平台单：下单就扣')}
      ${it('退货损耗', '做好了才退的，不退回，改记损耗')}
      ${it('报损 BS-', '过期、变质、做坏了、员工餐…')}
      ${it('调出 DB- · 退回供应商 TG-', '路上少了记途中损耗')}
      ${it('盘亏 PD- · 加工用掉的原料', '')}</div></div>`
  const links = `<div class="k-grid3" style="gap:14px">
    <div class="k-fbox kmoney"><h4>💰 钱（按铁规则验算）</h4>
      ${it('入库单', '→ 欠供应商（余额账本，月结到期提醒）')}
      ${it('付款', '钱箱现金（进对账、交班点钞）/ 转账 / 店主自己付')}
      ${it('员工买的', '→ 员工往来（员工申请那边），不记欠供应商')}
      ${it('成本', '只进报表（毛利、理论 vs 实际），<b>不改任何订单金额</b>')}</div>
    <div class="k-fbox klink"><h4>🔗 接上现有功能</h4>
      ${it('订单', '下单、加单扣；取消、拒单退；退货里已做的记退货损耗')}
      ${it('商品', '售罄、今日限量（换掉现在的限量库存）、买赠“赠品没货不送”')}
      ${it('选项模板', '加料、甜度带用料；必选全售完 → 商品售完')}
      ${it('一店多品牌', '品牌商品跟着门店商品扣，库存只按门店')}</div>
    <div class="k-fbox klink"><h4>👥 员工</h4>
      ${it('工作台“库存”', '查库存、收货、盘点、报损')}
      ${it('每日清单', '收档盘点、早上收货挂成清单事项')}
      ${it('培训手册', '做法卡的用料从配方带出')}
      ${it('采购申请', '“让员工去买”生成申请；交收据一并入库')}</div></div>`
  const B = [
    ['1', '库存品和扣减', ['打开库存、起步模板、库存品、单位、条码', '三种扣法、配方（规格、选项、外卖才扣）、半成品展开', '下单扣、取消退、退货损耗', '卖完就停、还能做、自动售罄、仅剩 N 份', '直接入库、库存总览和流水、平均成本', '今日限量换掉现在的限量库存'], '金额验算 KC1–KC8'],
    ['2', '盘点和损耗', ['盘点表、盲盘、营业中盘', '差异、复盘、确认生效', '报损单、原因、拍照、审批', '挂每日清单；工作台盘点、报损'], '金额验算 KC9'],
    ['3', '进货', ['供应商、订货建议、订货单、发文字', '按单收货、短缺、拒收、涨价提醒', '退回供应商', '付款、欠供应商、月结对账', '采购申请一并入库、让员工去买'], '余额验算（欠供应商、钱箱）'],
    ['4', '报表、半成品、保质期', ['进销存、商品毛利、理论 vs 实际', '损耗报表、进价走势、导出', '半成品管库存、加工单、出成率', '批次、先到期先出、临期过期', '做法卡从配方带出'], '金额验算 KC11、KC13'],
    ['5', '多店和省事', ['调拨、要货、在途', '拍送货单识别（默认关）', '配方 Excel', '平台起步模板页、全部门店总览'], '金额验算 KC10'],
  ]
  const batches = `<div class="k-batches">${B.map(([n, t, li, v]) => `<div class="k-batch"><h4><span class="n">${n}</span>${t}</h4><ul>${li.map(x => `<li>${x}</li>`).join('')}</ul><span class="v">${v}</span></div>`).join('')}</div>`
  return board('12 · 库存怎么流动、和现有功能怎么接、分五批做', '中间是每家门店每件库存品的账：数量和金额。左边是进来的，右边是出去的，每一笔都记进库存流水。下面是钱怎么走、和订单、商品、员工这些现有功能怎么接上，以及分五批做（每批一个 PR、CI 过了合并）。',
    `<div style="width:1500px;margin:18px auto 0;display:grid;gap:16px">${flow}${links}${batches}</div>`)
}
