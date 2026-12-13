// 供应商票据拍照识别 · 效果图 05–08（接 index.html 的工具函数）

// ===================== 05 电脑核对：左图右表 =====================
S[5] = () => {
  const note = HF({ 1: 'g', 2: 'y', 3: 'y', 4: 'y', 5: 'r cur', 6: 'g', sub: 'bx r', fee: 'bx', tot: 'bx r' })
  const left = `<div class="k-card" style="align-self:start"><div class="hd"><h3>${I.cam(15)} 照片 · 第 1 / 2 页</h3><span class="sp"></span><span class="ob sm">−</span><span class="k-hint">100%</span><span class="ob sm">＋</span><span class="ob sm">⟲ 转一下</span></div>
    <div class="bd" style="background:#e9e4dc;padding:18px 14px 14px 34px">${paper({ ...note, st: 'transform:rotate(-.6deg)' })}</div>
    <div class="bd" style="padding-top:0;background:#e9e4dc"><div class="row" style="gap:8px">${mini(HF(), 44, 54, .11, '1', true)}${mini(HF(), 44, 54, .11, '2', false, 3)}<span class="k-hint" style="flex:1">框是认出来的每一行。点照片上的框，表格跳到那一行；表格里换行，照片跟着高亮、滚过去。</span></div></div></div>`
  const hf = (l, v) => `<div class="g-hf"><span>${l}</span><b>${v}</b></div>`
  const headbox = `<div class="g-head" style="grid-template-columns:repeat(4,minmax(0,1fr))">
    ${hf('供应商', '鸿发干货 <span class="n-ok">' + I.check(12) + '</span>')}${hf('单号', 'HF-88213')}${hf('日期', '2026-12-14')}${hf('订货单', '不按订货单')}
    ${hf('经手人', '阿明（手机拍的）')}${hf('付款', '现结 · <small>没点“从钱箱付”</small>')}${hf('票据', I.cam(13) + ' 2 页')}${hf('备注', '<small>—</small>')}</div>`
  const R = [
    ['生珍珠 Tapioca Pearl 1kg · 2 袋 · 240.00', '⚫ 生珍珠 <span class="n-tag mem">记住的</span>', '袋', '2', '120.00', '240.00', '120.00', 0, {}],
    ['Fresh Milk 1L · 12 pc · 1,104.00', '🥛 鲜奶？<span class="n-tag ai">猜的</span>', '盒？', '12', '92.00', '1,104.00', '90.00', 0, { i: 'warn', u: 'warn' }],
    ['黑糖 1kg · 1 包 · 115.00', '🟤 黑糖', '袋？', '1', '115.00', '115.00', '115.00', 0, { u: 'warn' }],
    ['椰果 Nata de Coco · 2 CS · 400.00', '🥥 椰果', '箱', '2', '200.00', '400.00', '180.00', 0, { p: 'warn' }],
    ['芋圆粉 Taro Powder · 3 袋 · 258.00', '🟣 芋圆粉', '袋', '3', '95.00', '258.00<span class="g-caret"></span>', '95.00', 0, { a: 'bad cur' }, 'act'],
    ['吸管 Straw · 1 pk · FOC', '🥤 吸管', '包', '1', '0.00', '0.00', '30.00', 1, { p: 'gift' }],
  ]
  const row = (r, i) => `<tr class="${r[9] || ''}"><td class="no">${i + 1}</td><td class="ro n-raw">${r[0]}</td><td class="${r[8].i || 'ed'}">${r[1]}</td><td class="${r[8].u || 'ed'}">${r[2]}</td><td class="r ed">${r[3]}</td><td class="r ${r[8].p || 'ed'}">${r[4]}</td><td class="r ${r[8].a || 'ed'}">${r[5]}</td><td class="r ro">${r[6]}</td><td style="text-align:center"><span class="cb ${r[7] ? 'on' : ''}">${r[7] ? '✓' : ''}</span></td></tr>`
  const grid = `<table class="g-grid">
    <colgroup><col style="width:32px"><col style="width:236px"><col style="width:150px"><col style="width:62px"><col style="width:54px"><col style="width:76px"><col style="width:90px"><col style="width:70px"><col style="width:46px"></colgroup>
    <tr><th></th><th>票据上（认出来的原文）</th><th>库存品</th><th>单位</th><th class="r">数量</th><th class="r">单价 ₱</th><th class="r">小计 ₱</th><th class="r">上次价</th><th>送的</th></tr>
    ${R.map(row).join('')}
    <tr class="sum"><td></td><td colspan="5">合计 · 6 样 · 杂费 ₱50.00（票据 Delivery charge）</td><td class="r">2,117.00</td><td colspan="2" style="color:#b3261e;font-weight:700">差 ₱27.00</td></tr>
  </table>`
  const look = (c, n, t2, m) => `<div class="g-chk"><div class="t">${dot(c)}<span style="color:#8a7b6f;font-weight:600">第 ${n} 行</span>${t2}</div><div class="m">${m}</div></div>`
  const right = `<div style="display:grid;gap:10px;align-content:start;min-width:0">${headbox}
    <div class="g-bar"><span class="ob sm">${I.plus(12)} 加一行</span><span class="ob sm">重读这张</span><span class="sp" style="flex:1"></span><span class="k-hint">${kb('Alt ↓')} 下一处要看的 · ${kb('Enter')} 下一格 · ${kb('Ctrl Enter')} 确认入库</span></div>
    <div class="k-card" style="overflow:visible"><div class="bd np">${grid}</div></div>
    <div style="display:grid;grid-template-columns:minmax(0,1.25fr) minmax(0,1fr);gap:10px">
      <div class="k-card"><div class="hd"><h3>${I.warn(15)} 要看的 <span class="navn">4</span></h3><span class="sp"></span><span class="k-hint">点一条跳过去</span></div><div class="bd" style="gap:0;padding-top:0">
        ${look('r', 5, '芋圆粉 · 算不对', '3 × 95.00 = 285.00，认出来的小计 258.00。照片上是 285.00（左边蓝框）。')}
        ${look('y', 2, 'Fresh Milk 1L · 猜的鲜奶', '小模型猜：“Fresh Milk = 鲜奶，1L = 1 盒”。点一下才算，确认后记住。')}
        ${look('y', 3, '黑糖 · 单位', '票据写“包”，黑糖的包装单位叫“袋”：1 包 = 1 袋？')}
        ${look('y', 4, '椰果 · 贵 11%', '上次 ₱180.00 一箱，超过店里的涨价线 10%。入库后告诉店主。')}</div></div>
      <div class="n-tot bad" style="align-content:start"><h5 style="color:#b3261e">${I.warn(14)} 合计核对</h5>
        <div class="r"><span>6 行加起来</span><b>₱2,117.00</b></div><div class="r"><span>票据小计 SUB-TOTAL</span><b>₱2,144.00</b></div>
        <div class="r"><span>运费 Delivery charge</span><b>₱50.00 → 杂费</b></div><div class="r"><span>票据合计 TOTAL</span><b>₱2,194.00</b></div>
        <div class="r s2"><span>差</span><b style="color:#b3261e">₱27.00 · 多半是第 5 行</b></div>
        <div class="row" style="gap:6px;flex-wrap:wrap;margin-top:4px"><span class="ob sm">加一行</span><span class="ob sm">记成运费</span><span class="ob sm">记成整单折扣</span></div></div>
    </div></div>`
  const inner = `${head('核对票据 · 鸿发干货 HF-88213', '库存 / 票据 / 待核对 · 阿明 10:31 用手机拍的，可以在电脑上接着核对', '<span class="ob">不要了</span><span class="ob">存着</span><span class="ob pri" style="opacity:.5">确认入库 ' + kb('Ctrl Enter') + '</span>')}
    <div style="display:grid;grid-template-columns:500px minmax(0,1fr);gap:14px;flex:1;min-height:0">${left}${right}</div>`
  return board('05 · 电脑核对：左边原图框出每一行，右边是收货表格，多一列“票据上”', '店主在电脑上打开阿明拍的票据（手机和电脑是同一张）。左边原图，认出来的每一行画框，颜色和右边一致；光标在第 5 行，原图上那一行变蓝框，一眼看出照片上是 285.00 不是 258.00。右边就是现有的收货表格（回车路线、F7、Ctrl+Enter 照旧），多一列“票据上”；底下列出要看的和合计核对，Alt+↓ 跳到下一处。',
    `<div class="frames">${pc('票据', inner, 'width:1640px;height:900px')}</div>`)
}

// ===================== 06 对上库存品和单位 =====================
S[6] = () => {
  const N = HF().rows
  const bg = (t2) => `<div class="wpb" style="opacity:.55">
    <div class="n-sum">6 行<span class="sp"></span>${dot('g')} 2<span style="width:6px"></span>${dot('y')} 3<span style="width:6px"></span>${dot('r')} 1</div>
    <div class="n-card y"><div class="raw">${dot('y')}${t2}</div>${crop(N[1])}</div></div>`
  const cand = (on, n, tag, m) => `<div class="n-cand ${on ? 'on' : ''}"><span class="rd"></span><b>${n}</b>${tag}<small>${m}</small></div>`
  const p1 = phone(`${sb()}${rtop('核对票据 · 鸿发干货', '<span class="k-hint">HF-88213</span>')}${bg('第 2 行 · Fresh Milk 1L')}
    <div class="f-mask"><div class="f-sheet" style="gap:8px">
      <div class="grab"></div>
      <h4>第 2 行是哪样库存品？</h4>
      <div class="raw" style="font-size:12px;color:#6b7280;margin-top:-4px">票据上：<b style="color:#44403c">Fresh Milk 1L · 12 pc · @92.00 · 1,104.00</b></div>
      ${crop(N[1], 2, 'y')}
      <div class="wsec" style="margin:0">可能是</div>
      ${cand(1, '🥛 鲜奶 · 盒（1,000 ml）', '<span class="n-tag ai">猜的</span>', '鸿发干货第一次这样写。小模型从本店库存品里挑的：“Fresh Milk 就是鲜奶，1L = 1 盒”')}
      ${cand(0, '🥫 淡奶 · 罐', '<span class="n-tag ai">猜的</span>', 'Evaporated Milk 也是奶，但 1L 不像罐装')}
      ${cand(0, '🧋 奶精 · 包', '<span class="n-tag nr">相近</span>', '名字里都有“奶”')}
      <div class="f-in" style="font-size:13px;font-weight:500;color:#a8a29e;min-height:36px">${I.scan(14)} 搜别的：名称、拼音首字母、编号</div>
      <div class="row" style="gap:8px"><span class="wbtn sm" style="flex:1">＋ 新建库存品</span><span class="wbtn sm" style="flex:1">这行不入库 ${I.chev}</span></div>
      <div class="k-hint" style="margin-top:-3px">新建要“库存管理”权限；没有的话选“先不入这一行，告诉店主”。不入库还能选：是运费 / 是押金 / 不要。</div>
      <div class="row" style="gap:8px;font-size:13px">${cbx(1)} 记住：鸿发干货的“Fresh Milk 1L”就是鲜奶</div>
      <div class="row" style="gap:10px"><span class="wbtn" style="flex:1">取消</span><span class="wbtn pri" style="flex:2">是鲜奶</span></div>
    </div></div>`)
  const p2 = phone(`${sb()}${rtop('核对票据 · 鸿发干货', '<span class="k-hint">HF-88213</span>')}${bg('第 2 行 · 鲜奶 · 12 pc')}
    <div class="f-mask"><div class="f-sheet">
      <div class="grab"></div>
      <h4>${ic('🥛')}鲜奶 · 票据写“12 pc”</h4>
      <div class="n-unit">鸿发干货的 1 pc 鲜奶 = <span class="f-step"><span>−</span><b>1</b><span>+</span></span> <span class="n-sel" style="font-size:14px">盒 ${I.chev}</span></div>
      <div class="f-tip" style="margin:0">${I.info(14)}<span>从品名里的“<b>1L</b>”猜的：鲜奶 1 盒 = 1,000 ml。</span></div>
      <div class="f-sum" style="gap:3px"><div class="r"><span class="l">入库</span><b>12 pc = 12 盒 = 12,000 ml</b></div><div class="r"><span class="l">单价</span><b>₱92.00 / 盒</b><span class="k-hint">上次 ₱90.00</span></div></div>
      <div class="row" style="gap:8px;font-size:13px">${cbx(1)} 记住，以后鸿发干货的“pc”鲜奶都按 1 盒</div>
      <div style="border-top:1px dashed #e7e5e4;padding-top:8px;display:grid;gap:6px">
        <div style="font-size:12.5px;font-weight:700;color:#57534e">要是库存品上没有这个包装单位</div>
        <div class="f-sum" style="gap:4px;background:#fafaf9"><div style="font-size:13px;line-height:1.5">马尼拉乳业 · 炼乳 · 票据写“<b>1 CTN</b> Condensed Milk 390g<b>×48</b>”</div>
          <div class="n-unit" style="font-size:14px">1 CTN = <span class="f-step"><span>−</span><b>48</b><span>+</span></span> 罐</div>
          <div class="k-hint">炼乳已经有“箱”= 24 罐，点“对”就新建包装单位“<b>箱·48</b>”，记进对照，下次不问。</div></div>
      </div>
      <div class="row" style="gap:10px"><span class="wbtn" style="flex:1">取消</span><span class="wbtn pri" style="flex:2">对</span></div>
    </div></div>`)
  const L = [
    ['这家供应商的<b>货号</b>', '票据上印了货号', '<span class="f-pill g">绿</span>'],
    ['这家供应商的<b>叫法</b>', '记住的；大小写、空格、全半角、标点不算', '<span class="f-pill g">绿</span>'],
    ['<b>别家</b>这样叫过', '同一个商户里别的供应商', '<span class="f-pill y">黄 · 别家这样叫</span>'],
    ['本店的<b>编号、条码</b>', '票据上印了条码数字', '<span class="f-pill g">绿</span>'],
    ['库存品<b>同名</b>', '去掉“1kg、1L、24s”这些规格词也算', '<span class="f-pill g">绿</span> 单位不对 <span class="f-pill y">黄</span>'],
    ['<b>相近</b>（程序算）', '包含、拼音、差一两个字，最多 3 个', '<span class="f-pill y">黄 · 可能是</span>'],
    ['<b>让小模型猜</b>', '中英文不同名、缩写（Chx Thigh Bnls）；只发品名和本店库存品名称单位，不发照片、数量、价钱', '<span class="f-pill y">黄 · 猜的</span>'],
    ['<b>都没有</b>', '选库存品 / 新建库存品 / 这行不入库', '<span class="f-pill r">红</span>'],
  ]
  const M = [
    ['鸿发干货', '生珍珠 Tapioca Pearl 1kg', '袋', '⚫ 生珍珠', '1 袋', '14 次', '阿明 · 12-10'],
    ['鸿发干货', 'Fresh Milk 1L', 'pc', '🥛 鲜奶', '1 盒', '<span class="f-pill g">刚记</span>', '阿明 · 今天'],
    ['鸿发干货', '黑糖 1kg', '包', '🟤 黑糖', '1 袋', '<span class="f-pill g">刚记</span>', '阿明 · 今天'],
    ['鸿发干货', 'Delivery charge', '—', '运费 → 进货杂费', '—', '9 次', '店主 · 11-28'],
    ['马尼拉乳业', 'Condensed Milk 390g×48', 'CTN', '🥫 炼乳', '箱·48 = 48 罐', '3 次', '小红 · 12-02'],
    ['菜市场', '鸡腿肉', 'kg', '🍗 鸡腿肉', '按重量', '21 次', '阿明 · 12-13'],
  ]
  const panel = `<div style="width:780px;display:grid;gap:12px">
    <div class="k-card"><div class="hd"><h3>每一行一层层找，找到就停</h3><span class="sp"></span><span class="k-hint">1–6 层是程序，第 7 层才用模型</span></div><div class="bd n-layers" style="padding-top:2px;padding-bottom:4px">
      ${L.map((l, i) => `<div><i>${i + 1}</i><span>${l[0]}<small>${l[1]}</small></span><span style="text-align:right">${l[2]}</span></div>`).join('')}</div></div>
    <div class="k-card"><div class="hd"><h3>记住的对照（后台：供应商 → 货品对照）</h3><span class="sp"></span><span class="k-hint">能看、改、删；改了以后按改的对</span></div><div class="bd np">
      <table class="ot"><tr><th>供应商</th><th>票据上的叫法</th><th>单位</th><th>对到</th><th>换算</th><th class="r">用过</th><th>谁确认的</th></tr>
      ${M.map(m => `<tr><td>${m[0]}</td><td style="font-family:'Liberation Mono','WenQuanYi Zen Hei Mono',monospace;font-size:12.5px">${m[1]}</td><td>${m[2]}</td><td><b>${m[3]}</b></td><td>${m[4]}</td><td class="r">${m[5]}</td><td style="font-size:12.5px;color:#6b5a4e">${m[6]}</td></tr>`).join('')}</table></div></div>
    <div class="kp">${I.info(14)}<span>单位按顺序：记住的 → 标准换算（kg、斤、L、打…）→ 同名包装单位 → 常见别名（CS = 箱、pk = 包、pc = 个）→ <b>问一次</b>。称重的货（“鸡 3 只 4.2 kg”）按库存品的基本单位收实重。确认过的对照用上、但价钱和这家上次差一半以上，标黄（可能当初挂错了）。</span></div></div>`
  return board('06 · 对上库存品和单位：程序先找，小模型猜的要人点，点过就记住', '左：Fresh Milk 1L 在 1–6 层都没对上，小模型从本店库存品里猜了三个，阿明点“是鲜奶”，勾着“记住”，下次鸿发干货这样写直接是绿的。中：票据写“pc”，先从品名里的“1L”猜好 1 pc = 1 盒，点“对”记住；库存品上没有的包装（1 CTN = 48 罐）当场建一个。右：一层层找的顺序和后台的对照表。',
    `<div class="frames">${col(p1, '<b>是哪样库存品</b>：三个“可能是”，猜的要点')}${col(p2, '<b>单位不认识</b>：问一次，记住')}${panel}</div>`)
}

// ===================== 07 有订货单 =====================
S[7] = () => {
  const MN = {
    co: '马尼拉乳业 MANILA DAIRY SUPPLY', addr: 'Pasig City · VAT Reg. TIN 008-555-201-000', kind: 'SALES INVOICE', no: 'SI-10251', date: '12/14/2026', terms: 'PO# DH-0031',
    rows: [['34', 'box', 'Fresh Milk 1L', '92.00', '3,128.00', 'y'], ['6', 'box', 'Fructose Syrup 2.5kg', '195.00', '1,170.00', 'y'], ['2', 'can', 'Condensed Milk 390g', '68.00', '136.00', 'y'], ['2', 'btl', 'Brown Sugar Syrup 1L', '150.00', '300.00', 'g']],
    foot: [['TOTAL SALES', '4,734.00'], ['VATable Sales', '4,226.79', 's'], ['VAT 12%', '507.21', 's'], ['TOTAL AMOUNT DUE', '4,734.00', 't']],
    extra: `<div style="margin-top:10px;font-size:10.5px">Terms: 30 days · Received by: ${ink('小红', 'font-size:14px')}</div>`,
  }
  const line = (cls, e, n, ord, got, right, m, acts) => `<div class="f-line ${cls}" style="gap:5px"><div class="t">${ic(e)}${n}<span class="sp"></span>${right}</div>
    <div class="n-ord">${ord}${got ? `<span style="margin-left:auto">你点到</span><span class="f-step" style="transform:scale(.85);transform-origin:right;margin:-4px 0"><span>−</span><b>${got}</b><span>+</span></span>` : ''}</div>${m ? `<div class="m">${m}</div>` : ''}${acts ? `<div class="f-acts">${acts}</div>` : ''}</div>`
  const p1 = phone(`${sb()}${rtop('核对票据 · 马尼拉乳业', '<span class="k-hint">SI-10251</span>')}
    <div class="wpb" style="gap:8px">
      <div class="f-done" style="gap:6px"><b style="font-size:14px">${I.check(15)} 按订货单 DH-0031 收</b><span style="font-size:12.5px;line-height:1.5">票据上印了 PO# DH-0031，这张今天 10:00 前送，还没到齐。和订货单不一样的预先标好了。</span><div class="row" style="gap:6px"><span class="wbtn sm">换一张订货单</span><span class="wbtn sm">不按订货单收</span></div></div>
      ${line('warn', '🥛', '鲜奶', '<span>订</span><b>36 盒</b><span>·</span><span>票据</span><b>34 盒</b><span class="f-pill y">少送 2</span>', 34, '<span class="n-tag nr">别家这样叫</span>', '<b>你点一下是不是 34 盒</b>；有坏的照样“拒收”，要拍照。')}
      ${line('warn', '🍯', '果糖', '<span>订</span><b>₱180.00</b><span>·</span><span>票据</span><b>₱195.00</b><span class="f-pill y">价钱不一样</span>', '', '<span class="k-hint">6 盒 照单</span>', '单价照票据，入库后告诉店主和管进货的。')}
      ${line('warn', '🧋', '奶精', '<span>订</span><b>4 包</b><span>·</span><span>票据</span><b style="color:#b45309">没有这一样</b>', '', '', '真的没送？', '<span class="on">没送（少送 4）</span><span>送了，我点到 _ 包</span>')}
      ${line('warn', '🥫', '炼乳', '<span>订</span><b>没订</b><span>·</span><span>票据</span><b>2 罐 @68.00</b><span class="f-pill p">没订的</span>', '', '', '', '<span class="on">收下</span><span>不要，退给送货的</span>')}
      ${line('ok', '🟤', '黑糖糖浆', '<span>订</span><b>2 瓶</b><span>·</span><span>票据</span><b>2 瓶</b><span class="f-ok">' + I.check(12) + ' 照单</span>', '', '', '', '')}
    </div>
    <div class="rfoot"><span class="wbtn pri">下一步：核对 · 5 样</span></div>`)
  const T = [
    ['数量一样', '照单', '<span class="f-pill g">绿</span>'],
    ['票据比订的少', '“不对 → 少送了”，实际送来 = 票据数', '<span class="f-pill y">黄</span> 店员点数确认'],
    ['票据比订的多', '“多送了 N”', '<span class="f-pill y">黄</span> 收下多的 / 退回多的（默认收下，金额照票据）'],
    ['单价不一样', '“不对 → 价钱和订货单不一样”，单价 = 票据的', '<span class="f-pill y">黄</span> 入库后照现有规则推店主'],
    ['订货单有、票据没有', '“不对 → 少送了”，送来 0', '<span class="f-pill y">黄</span> “票据上没有这一样，真的没送？”'],
    ['票据有、订货单没有', '“没订的”', '<span class="f-pill y">黄</span> 收下（加一行）/ 不要（拒收，退给送货的）'],
  ]
  const tb = `<div class="k-card" style="width:560px"><div class="hd"><h3>票据 vs 订货单，预先标成什么</h3></div><div class="bd np"><table class="ot">
    <tr><th>票据 vs 订货单</th><th>预先标成</th><th>默认</th></tr>${T.map(t2 => `<tr><td><b>${t2[0]}</b></td><td style="font-size:12.5px">${t2[1]}</td><td style="font-size:12.5px">${t2[2]}</td></tr>`).join('')}</table></div>
    <div class="bd" style="border-top:1px solid var(--o-line);gap:8px">
      <div style="font-size:13px;line-height:1.55"><b>怎么找订货单：</b>票据上印了 DH 号就用它；没印就找这家已发出、没到齐、送货日最近的那张；两张以上让店员选，也可以“不按订货单收”。</div>
      <div class="kp">${I.info(14)}<span><b>点数还是要店员自己点：</b>票据是供应商说送了多少，店员看到的才算。收完照现有规则：没到的问“还会补 / 不要了”，有不对推送店主。</span></div>
      <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(14)}<span>这张是价内税（VATable Sales + VAT = 合计），各行已含税，不用处理。</span></div></div></div>`
  return board('07 · 有订货单：自动找到这家没到齐的订货单，差异预先标好', '小红拍马尼拉乳业的发票。票据上印了我们的订货单号 DH-0031，这张票据直接变成“按订货单收货”（出入库填表那一页），每行和订货单对：鲜奶少送 2、果糖价钱不一样、奶精票据上没有、炼乳是没订的，都按现有“不对”的四种预先标好；照单的黑糖糖浆是绿的。店员只要点数、点几下。',
    `<div class="frames" style="align-items:flex-start">${col(paper({ ...MN, st: 'width:400px;transform:rotate(.8deg);margin-top:20px' }), '<b>票据</b>：马尼拉乳业发票，印了 PO# DH-0031')}${col(p1, '<b>按订货单收</b>：少送、价钱、没有、没订的')}${tb}</div>`)
}

// ===================== 08 合计里的其他钱 =====================
S[8] = () => {
  const H2 = {
    co: '鸿发干货 HUNG FAT TRADING', addr: '588 Ongpin St., Binondo, Manila · Tel 0917-555-0182', kind: 'DELIVERY RECEIPT', no: 'HF-88240', date: '12/10/2026', terms: 'COD',
    rows: [['2', '袋', '生珍珠 Tapioca Pearl 1kg', '120.00', '240.00'], ['1', '袋', '黑糖 1kg', '115.00', '115.00'], ['2', 'CS', '椰果 Nata de Coco', '200.00', '400.00']],
    foot: [['SUB-TOTAL', '755.00'], ['Delivery charge', '50.00'], ['Less: Discount', '(20.00)'], ['TOTAL', '785.00', 't'], ['VATable Sales', '700.89', 's'], ['VAT 12%', '84.11', 's']],
    extra: `<div class="n-stamp" style="left:40px;bottom:40px">PAID 12/10</div><div style="margin-top:44px;font-size:10.5px;text-align:right">Received by: ${ink('阿明', 'font-size:14px')}</div>`,
  }
  const mr = (k, v, m, c = '') => `<div class="n-mrow" style="${c}"><span>${k}</span><b>${v}</b><small>${m}</small></div>`
  const p1 = phone(`${sb()}${rtop('核对票据 · 鸿发干货', '<span class="k-hint">HF-88240</span>')}
    <div class="wpb" style="gap:7px">
      <div class="n-sum">3 行<span class="sp"></span>${dot('g')} 3 · 都对上了</div>
      <div class="wsec" style="margin:0">票据底下的钱</div>
      ${mr('运费 Delivery charge', '₱50.00', '<span class="n-arrow">→ 进货杂费</span> 不摊进单价，记进欠供应商（现有）')}
      ${mr('整单优惠 Discount', '−₱20.00', '<span class="n-arrow">→ 按金额摊进 3 行</span> 成本就是实际付的钱 · <u>看怎么摊</u>')}
      ${mr('VAT 12%（价内）', '₱84.11', '<span class="n-arrow">→ 不用处理</span> 各行已经含税')}
      ${mr('押金、上期欠款', '这张没有', '有的话不进这张入库单，只列出来', 'opacity:.6')}
      ${mr('印着 PAID', '只提醒', '鸿发干货是现结；“我从钱箱付了”要你自己打开，不会自动记付款')}
      <div class="n-tot good"><h5>${I.check(14)} 合计对上了</h5>
        <div class="r"><span>3 行（照票据小计）</span><b>₱755.00</b></div><div class="r"><span>摊进去的优惠</span><b>−₱20.00</b></div>
        <div class="r"><span>进货杂费（运费）</span><b>₱50.00</b></div><div class="r s2"><span>= 票据合计</span><b>₱785.00 ${I.check(13)}</b></div></div>
      <div class="n-eq">入库 <b>₱735.00</b> + 杂费 <b>₱50.00</b> = 这张欠鸿发干货 <b>₱785.00</b></div>
    </div>
    <div class="rfoot"><span class="wbtn pri">确认入库 · 3 样</span></div>`)
  const C = [
    ['生珍珠', '24000', '−635.76…', '−635', '−1', '−636', '₱233.64'],
    ['黑糖', '11500', '−304.63…', '−304', '−1', '−305', '₱111.95'],
    ['椰果', '40000', '−1059.60…', '−1059', '', '−1059', '₱389.41'],
  ]
  const W = [
    ['运费、送货费', '进这张入库单的“进货杂费”，不摊进单价', '欠供应商（现有 KC12）'],
    ['整单折扣、抹零、优惠', '<b>按各行金额摊进各行</b>', '行金额、成本（KC17 草稿）'],
    ['价外税（单价不含税，底下另加）', '同上，摊进各行（不抵扣进项税时税就是成本）', '行金额、成本'],
    ['价内税（VATable + VAT）', '各行已含，不用处理', '不动'],
    ['押金（煤气罐、桶）', '不进入库单，列在“不入库的钱”；要记自己加到杂费', '默认不动'],
    ['上期欠款', '不进入库单，供应商账本里已经有', '不动'],
    ['已付、PAID、现金', '只提醒；现结、有权限时才出现“我从钱箱付了”，不自动打开', '店员自己点才动（现有 W53）'],
  ]
  const right = `<div style="display:grid;gap:12px">
    <div class="k-card"><div class="hd"><h3>整单优惠怎么摊进各行</h3><span class="sp"></span><span class="k-hint">规则草稿 KC17 · 样例草稿 KC-S22 · 数字手算</span></div><div class="bd" style="gap:8px">
      <table class="n-calc"><tr><th>行</th><th>aᵢ（分）</th><th>−2000 × aᵢ ÷ 75500</th><th>向零取整</th><th>补一分</th><th>摊到</th><th>入库金额</th></tr>
      ${C.map(c => `<tr><td>${c[0]}</td><td>${c[1]}</td><td>${c[2]}</td><td>${c[3]}</td><td>${c[4]}</td><td class="al">${c[5]}</td><td><b>${c[6]}</b></td></tr>`).join('')}
      <tr class="tot"><td>合计</td><td>75500</td><td></td><td>−1998</td><td>−2</td><td>−2000</td><td>₱735.00</td></tr></table>
      <div style="font-size:12.5px;line-height:1.6;color:#3b2a20">① 参加摊的：要入库、不是“送的”、金额 &gt; 0 的行。② 每行先算 D × aᵢ ÷ Σa，向零取整。③ 剩下的几分按小数从大到小一分一分给（一样大给金额大的，再一样给前面的行）。④ Σ 摊到的 = D，一分不差；摊之前的各行金额和 D 记在票据上，能重放。</div>
      <div class="n-eq" style="font-size:12.5px">黑糖整行拒收时：只摊到生珍珠、椰果（Σa = 64000），−750、−1250 正好整除，入库 ₱232.50 + ₱387.50 = ₱620.00，+ 杂费 ₱50.00 = 欠 <b>₱670.00</b>（= ₱785.00 − 拒收 ₱115.00）。</div></div></div>
    <div class="k-card"><div class="hd"><h3>票据底下的钱，各去哪</h3></div><div class="bd np"><table class="ot">
      <tr><th>票据上</th><th>怎么处理（推荐）</th><th>动不动钱</th></tr>${W.map(w => `<tr><td><b>${w[0]}</b></td><td style="font-size:12.5px">${w[1]}</td><td style="font-size:12.5px">${w[2]}</td></tr>`).join('')}</table></div></div></div>`
  return board('08 · 合计里的其他钱：运费进杂费，整单优惠摊进各行，押金和上期欠款不进入库单', '左：12-10 鸿发干货的送货单，底下有运费、整单优惠、价内税和“PAID”章。中：核对页把票据底下的钱一样一样分开：各有去处，合计对上才能入库；入库单 + 杂费 = 票据合计。右：整单优惠按金额摊进各行的算法和手算样例（动钱，实现时按 PRICING_CHECK.md、BALANCE_CHECK.md 验算）。订单金额一分不动。',
    `<div class="n-money" style="width:1660px"><div style="padding-top:20px">${paper({ ...H2, st: 'transform:rotate(-1deg)' })}</div>${p1}${right}</div>`)
}
