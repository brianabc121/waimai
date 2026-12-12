// 库存出入库填表优化 · 效果图 16–19：电脑版改成表格录入（接 index.html 的工具函数）

const kb = (k) => k.split(' ').map(x => `<kbd>${x}</kbd>`).join('')

// ===================== 16 现在的电脑版（真截图） =====================
S[16] = () => {
  const pins = [[1, 825, 45], [2, 637, 268], [3, 480, 288], [4, 604, 322], [5, 340, 509], [6, 340, 409], [7, 540, 566]]
  const notes = [
    '<b>弹窗只有 760 px 宽</b>，电脑屏幕两边空着；一行 64 px 高，放 5 行就要往下滚，合计和“确认入库”上面的金额看不到。',
    '<b>没有栏名</b>：数量、单价、小计三个框长得一样，填了数，框里的浅色提示就没了，单价和小计容易填反。',
    '<b>库存品是下拉框</b>：要在全部库存品里翻，不能打字搜，没有拼音首字母、没有编号；几十上百样的超市、批发店找起来很慢。',
    '<b>每行要点 4–5 下</b>：选库存品 → 数量 → 选单位 → 单价；Tab 会停在单位框和 ✕ 上；回车不会跳到下一格，也没有快捷键入库。',
    '<b>一次只能加一行</b>：不能一次勾好几样，也不能从送货单的 Excel、微信里的表格复制粘贴。',
    '<b>上次价写在行下面的小字</b>，比上次贵多少要交了以后才在后台标黄。',
    '<b>没有合计行</b>：数量合计、金额合计、杂费、应付不在同一处，也看不到这张单一共几样。',
  ]
  return board('16 · 现在的电脑版：手机表单放大成弹窗，录多一点就很慢', '这是现在后台“库存 → 收货入库”在 1440 × 900 屏幕上的样子（真实截图，演示店马卡蒂小馆，填了 4 行）。报损、订货、调拨、退回供应商的电脑版都是同一种弹窗加一行一行的卡片。手机上这样没问题，电脑上录单是财务、店长在做，要的是一屏看完、键盘不离手。',
    `<div class="g-now"><div class="g-pins"><img src="now-receive.png" alt="" />${pins.map(([n, x, y]) => `<span class="g-pin" style="left:${x - 13}px;top:${y - 13}px">${n}</span>`).join('')}</div>
      <div class="g-notes">${notes.map((t2, i) => `<div class="g-note"><i>${i + 1}</i><span>${t2}</span></div>`).join('')}</div></div>`)
}

// ===================== 17 电脑版收货入库：整页表格 =====================
S[17] = () => {
  const hf = (l, v) => `<div class="g-hf"><span>${l}</span><b>${v}</b></div>`
  const headbox = `<div class="g-head">
    ${hf('供应商', '鸿发干货 <small>现结 · 周二、五送</small>')}${hf('日期', '2026-12-14 周一')}${hf('订货单', '不按订货单 <span class="sp" style="flex:1"></span>' + I.chev)}${hf('送货单号', 'HF-88213')}
    ${hf('经手人', '店主 owner1')}${hf('付款', '现结 · 当场付（钱箱）')}${hf('送货单照片', I.cam(13) + ' 2 张')}${hf('备注', '<small>—</small>')}</div>`
  const R = [
    ['A012', '⚫ 生珍珠', '袋', '5', '120.00', '600.00', '120.00', '—', 0, ''],
    ['A013', '🟤 黑糖', '袋', '2', '115.00', '230.00', '115.00', '—', 0, ''],
    ['A020', '🥥 椰果', '箱', '2', '200.00', '400.00', '180.00', '2027-03-01', 0, '送货单写 200', 'warn'],
    ['B005', '🥤 杯子 · 大', '箱', '2', '850.00', '1,700.00', '850.00', '—', 0, ''],
    ['B009', '🥢 吸管', '包', '1', '0.00', '0.00', '30.00', '—', 1, '送的'],
  ]
  const row = (r, i) => `<tr><td class="no">${i + 1}</td><td class="ro">${r[0]}</td><td class="ed">${r[1]}</td><td class="ed">${r[2]}</td><td class="r ed">${r[3]}</td><td class="r ${r[10] === 'warn' ? 'warn' : r[8] ? 'gift' : 'ed'}">${r[4]}</td><td class="r ed">${r[5]}</td><td class="r ro">${r[6]}</td><td class="ed">${r[7]}</td><td style="text-align:center"><span class="cb ${r[8] ? 'on' : ''}">${r[8] ? '✓' : ''}</span></td><td class="ed" style="color:#7b6d62">${r[9]}</td><td class="no">✕</td></tr>`
  const grid = `<div style="position:relative"><table class="g-grid">
    <colgroup><col style="width:34px"><col style="width:62px"><col style="width:200px"><col style="width:56px"><col style="width:70px"><col style="width:88px"><col style="width:100px"><col style="width:78px"><col style="width:100px"><col style="width:50px"><col><col style="width:30px"></colgroup>
    <tr><th></th><th>编号</th><th>库存品</th><th>单位</th><th class="r">数量</th><th class="r">单价 ₱</th><th class="r">小计 ₱</th><th class="r">上次价</th><th>到期日</th><th>送的</th><th>备注</th><th></th></tr>
    ${R.map(row).join('')}
    <tr class="act"><td class="no">6</td><td class="ro"></td><td class="cur">yyf<span class="g-caret"></span></td><td class="ro"></td><td class="r"></td><td class="r"></td><td class="r ro"></td><td class="r ro"></td><td></td><td></td><td></td><td class="no"></td></tr>
    <tr class="new"><td class="no">7</td><td colspan="11">输入名称、拼音首字母、编号，或者直接扫条码……</td></tr>
    ${[8, 9, 10, 11, 12].map(n => `<tr><td class="no">${n}</td><td colspan="11"></td></tr>`).join('')}
    <tr class="sum"><td></td><td colspan="3">合计 · 5 样</td><td class="r">12</td><td></td><td class="r">₱2,930.00</td><td colspan="5" style="font-weight:600;color:#6b5a4e">杂费 ₱0.00 · 应付 ₱2,930.00 · 当场从钱箱付</td></tr>
  </table>
  <div class="g-ac" style="left:96px;top:221px">
    <div class="h">yyf · 鸿发干货供应的排前面 · ${kb('↑ ↓')} 选 · ${kb('Enter')} 确定</div>
    <div class="o on"><span><b><em>芋圆</em>粉</b> · A031</span><span>袋</span><small>鸿发干货供应 · 现有 4.2 袋 · 标准量 4 · 上次 ₱95.00</small></div>
    <div class="o"><span><b><em>芋圆</em></b>（半成品）· S004</span><span>g</span><small>自己做的半成品，一般不收货 · 现有 150 g</small></div>
    <div class="o off"><span>＋ 新建库存品“yyf”</span><span>${kb('Alt N')}</span></div>
  </div></div>`
  const bar = `<div class="g-bar"><span class="ob sm">📋 用模板 ${I.chev}</span><span class="ob sm">↻ 照上次</span><span class="ob sm">${I.plus(12)} 批量选 ${kb('F7')}</span><span class="ob sm">从 Excel 粘贴 ${kb('Ctrl V')}</span><span class="ob sm">⚙ 列</span><span class="sp" style="flex:1"></span><span class="k-hint">6 行 · 草稿自动存在这台电脑 16:12</span></div>`
  const keys = `<div class="g-keys"><span>${kb('Enter')} 下一格（只停库存品 → 数量 → 单价，算出来的格跳过）</span><span>${kb('Shift Enter')} 上一格</span><span>${kb('↑ ↓')} 换行</span><span>最后一行 ${kb('Enter')} 自动加一行</span><span>${kb('F8')} 复制上一行这一格</span><span>${kb('Ctrl Del')} 删行</span><span>数量格能写 <b>3×12</b></span><span>${kb('Ctrl Enter')} 确认入库</span></div>`
  const chk = (tag, t2, m) => `<div class="g-chk"><div class="t">${tag}${t2}</div>${m ? `<div class="m">${m}</div>` : ''}</div>`
  const side2 = `<div class="g-side">
    <div class="k-card"><div class="hd"><h3>${I.warn(15)} 要注意的 <span class="navn">2</span></h3></div><div class="bd" style="gap:0;padding-top:0">
      ${chk('<span class="f-pill y">涨价</span>', '椰果 ₱180 → ₱200（+11%）', '超过店里的线 10%；入库后推给店主。点这一行跳过去。')}
      ${chk('<span class="f-pill p">送的</span>', '吸管 1 包按 ₱0 入库', '勾了“送的”才能 ₱0（第 6 节）。')}
      ${chk('<span class="g-ok">' + I.check(13) + '</span>', '单价都填了 · 送货单拍了 2 张', '')}</div></div>
    <div class="k-card"><div class="hd"><h3>这一行：芋圆粉</h3></div><div class="bd" style="gap:0">
      <div class="k-kv"><span>现有</span><b>4.2 袋</b></div><div class="k-kv"><span>标准量</span><b>4 袋</b></div><div class="k-kv"><span>在途</span><b>0</b></div>
      <div class="k-kv"><span>最近进价</span><b>₱95 · ₱95 · ₱92</b></div><div class="k-hint">12-07、11-30、11-23 都是鸿发干货</div></div></div>
    <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(14)}<span>手机上还是卡片（第 5、6 节）；屏幕够宽（电脑、横放的平板）自动换成表格，两边是同一张单。</span></div>
  </div>`
  const inner = `${head('收货入库 · 新建', '收货入库 / 草稿', '<span class="ob">打印</span><span class="ob">存为草稿</span><span class="ob pri">确认入库 ' + kb('Ctrl Enter') + '</span>')}
    ${headbox}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 300px;align-items:start"><div>${bar}<div class="k-card" style="overflow:visible"><div class="bd np">${grid}</div></div>${keys}</div>${side2}</div>`
  return board('17 · 电脑版收货入库：整页表格，像财务软件一样录单', '电脑上收货改成整页的单据：上面一排表头（供应商、日期、订货单、送货单号、付款），下面是表格，一行一样，栏名一直在。库存品格直接打字（名称、拼音首字母、编号、条码都行），下拉先列这家供应的和最近用过的；回车只停要填的格，最后一行回车自动加一行，Ctrl+Enter 入库。右边随时提示要注意的（涨价、送的）和当前这一行的现有、标准量、最近进价。',
    `<div class="frames">${pc('收货入库', inner, 'width:1640px;height:860px')}</div>`)
}

// ===================== 18 批量选、Excel 粘贴、列设置 =====================
S[18] = () => {
  const B = [
    [1, '⚫ 生珍珠', 'A012', '袋', '3.5', '8', '120.00', '5'], [1, '🟤 黑糖', 'A013', '袋', '4', '6', '115.00', '2'], [1, '🥥 椰果', 'A020', '箱', '0.5', '2', '180.00', '2'],
    [0, '🟣 芋圆粉', 'A031', '袋', '4.2', '4', '95.00', ''], [1, '🥤 杯子 · 大', 'B005', '箱', '1.4', '3', '850.00', '2', 'on'], [0, '🥤 杯子 · 中', 'B004', '箱', '2.1', '3', '780.00', ''],
    [0, '🥤 杯盖', 'B006', '箱', '1.8', '2', '420.00', ''], [1, '🥢 吸管', 'B009', '包', '2', '4', '30.00', '1'], [0, '🫖 红茶叶', 'A001', '包', '6', '5', '260.00', ''],
  ]
  const pick = `<div class="ocard" style="width:1000px;display:grid;gap:10px">
    <div class="row"><h3 style="font-size:17px">批量选库存品 <span class="k-hint" style="font-weight:600">F7</span></h3><span class="k-hint" style="margin-left:8px">收货 · 鸿发干货</span><span class="sp"></span><span class="f-in" style="width:300px;min-height:32px;font-size:13px;font-weight:500;color:#a8a29e">${I.scan(14)} 搜名称、拼音首字母、编号、条码</span></div>
    <div style="display:grid;grid-template-columns:170px minmax(0,1fr);gap:12px">
      <div class="g-cat"><span class="on">鸿发供应的 <b>12</b></span><span>最近用过 <b>18</b></span><span>全部 <b>21</b></span><span>原料 <b>9</b></span><span>包材 <b>7</b></span><span>半成品 <b>3</b></span><span>设了标准量 <b>14</b></span></div>
      <table class="g-grid"><colgroup><col style="width:34px"><col><col style="width:64px"><col style="width:56px"><col style="width:64px"><col style="width:70px"><col style="width:84px"><col style="width:96px"></colgroup>
        <tr><th></th><th>库存品</th><th>编号</th><th>单位</th><th class="r">现有</th><th class="r">标准量</th><th class="r">上次价</th><th class="r">数量</th></tr>
        ${B.map(r => `<tr class="${r[8] === 'on' ? 'act' : ''}"><td style="text-align:center">${cbx(r[0])}</td><td>${r[1]}</td><td class="ro">${r[2]}</td><td>${r[3]} ${I.chev}</td><td class="r ro">${r[4]}</td><td class="r ro">${r[5]}</td><td class="r ro">${r[6]}</td><td class="r"><span class="g-qin ${r[7] ? '' : 'e'} ${r[8] === 'on' ? 'on' : ''}">${r[7] || '0'}</span></td></tr>`).join('')}
      </table></div>
    <div class="row" style="gap:8px"><span class="k-hint">数量填了就算选上 · ${kb('↓')} 下一样 · 单位能换</span><span class="sp" style="flex:1"></span><span class="ob sm">勾上的按标准量补齐</span><span class="k-hint" style="margin-left:6px">已选 5 样</span><span class="ob pri">带入表格</span></div>
  </div>`
  const P = [
    ['珍珠粉圆 1kg', '⚫ 生珍珠', '5', '袋', '120', '<span class="g-ok">上次这样对的</span>'],
    ['黑糖粉', '🟤 黑糖', '2', '袋', '115', '<span class="g-ok">名称相同</span>'],
    ['Coconut jelly', '🥥 椰果', '2', '箱', '200', '<span class="g-ok">上次这样对的</span>'],
    ['大吸管 6mm', `<span class="f-in bad" style="min-height:26px;font-size:12.5px;font-weight:600">选库存品 ${I.chev}</span>`, '1', '包', '0', '<span class="g-bad">没对上</span>'],
  ]
  const paste = `<div class="ocard" style="width:620px;display:grid;gap:9px">
    <div class="row"><h3 style="font-size:16px">从 Excel 粘贴 <span class="k-hint" style="font-weight:600">Ctrl+V</span></h3><span class="sp"></span><span class="k-hint">粘贴了 4 行</span></div>
    <div class="k-hint">从送货单的 Excel、对方在微信发来的表格里选几行复制，在表格任意一格按 Ctrl+V。按“上次这样入的”和名称对上库存品，记住以后下次自动对上（和送货单识别同一套）。</div>
    <table class="g-grid"><colgroup><col style="width:130px"><col style="width:160px"><col style="width:48px"><col style="width:44px"><col style="width:56px"><col></colgroup>
      <tr><th>粘贴的内容</th><th>对上的库存品</th><th class="r">数量</th><th>单位</th><th class="r">单价</th><th>怎么对上的</th></tr>
      ${P.map(r => `<tr><td class="ro">${r[0]}</td><td>${r[1]}</td><td class="r">${r[2]}</td><td>${r[3]}</td><td class="r">${r[4]}</td><td style="font-size:12px">${r[5]}</td></tr>`).join('')}</table>
    <div class="row" style="gap:8px"><span class="k-hint">3 行对上 · 1 行要你选，选完才能带入</span><span class="sp" style="flex:1"></span><span class="ob sm">取消</span><span class="ob sm pri" style="opacity:.5">带入 4 行</span></div>
    <div class="k-hint">反过来也行：选几行按 Ctrl+C，贴到 Excel 或发给供应商。</div></div>`
  const col2 = (on, n, note, lock) => `<div class="${on ? '' : 'off'}"><span class="hd">⋮⋮</span>${cbx(on)}<b style="font-weight:${on ? 700 : 500}">${n}</b>${lock ? '<span class="k-hint">必有</span>' : ''}<span class="sp" style="flex:1"></span><span class="k-hint">${note}</span></div>`
  const cols = `<div class="ocard" style="width:620px;display:grid;gap:9px">
    <div class="row"><h3 style="font-size:16px">⚙ 列 · 收货入库</h3><span class="sp"></span><span class="k-hint">只对我生效 · 每种单分开记</span></div>
    <div class="g-colset">
      ${col2(1, '编号', '')}${col2(1, '库存品', '', 1)}${col2(1, '单位', '')}${col2(1, '数量', '', 1)}${col2(1, '单价 / 小计', '没有“看进价”权限的人看不到')}
      ${col2(1, '上次价', '')}${col2(0, '到期日', '有管保质期的库存品时自动出现')}${col2(1, '送的', '')}${col2(0, '送货单上叫什么', '')}${col2(0, '备注', '')}</div>
    <div class="row" style="gap:8px"><span class="k-hint">拖动排顺序，拖列边调宽</span><span class="sp" style="flex:1"></span><span class="ob sm">恢复默认</span></div></div>`
  return board('18 · 一次加很多样：批量选、从 Excel 粘贴、列自己定', '左：按 F7 打开“批量选”，左边按分类（这家供应的、最近用过的、设了标准量的），右边直接在列表里填数量，填了就算选上，可以一键按标准量补齐，再带入表格。右上：从送货单的 Excel 或微信里的表格复制几行，直接粘进表格，按“上次这样入的”和名称对上库存品，对不上的标红让人选。右下：每个人自己定显示哪些列、顺序和宽度，每种单分开记。',
    `<div class="frames" style="align-items:flex-start">${col(pick, '<b>批量选</b>：列表里直接填数量')}<div class="col" style="display:grid;gap:18px">${paste}${cols}<div class="caption"><b>粘贴</b>和<b>列设置</b></div></div></div>`)
}

// ===================== 19 同一个表格用在每一种单上 =====================
S[19] = () => {
  const tb = (cols, rows, sum) => `<table class="g-grid"><tr>${cols.map(c => `<th class="${c[1] || ''}" style="${c[2] ? 'width:' + c[2] + 'px' : ''}">${c[0]}</th>`).join('')}</tr>
    ${rows.map(r => `<tr class="${r.cls || ''}">${r.c.map((v, i) => `<td class="${cols[i][1] || ''} ${(r.k || [])[i] || ''}">${v}</td>`).join('')}</tr>`).join('')}${sum || ''}</table>`
  const q = (v, on) => `<span class="g-qin ${v === '' ? 'e' : ''} ${on ? 'on' : ''}">${v === '' ? '0' : v}</span>`
  const order = `<div class="ocard g-mini" style="width:790px">
    <h4><span class="f-pill b">订货</span>DH-0033 · 鸿发干货 <span class="k-hint" style="font-weight:500">按模板“周一、四订”</span></h4>
    ${tb([['库存品'], ['单位', '', 50], ['标准量', 'r', 64], ['现有', 'r', 56], ['在途', 'r', 50], ['订多少', 'r', 90], ['估价', 'r', 90]], [
      { c: ['⚫ 生珍珠', '袋', '8', '3.5', '0', q('5'), '₱600.00'], k: [, , 'ro', 'ro', 'ro'] },
      { c: ['🟤 黑糖', '袋', '6', '4', '0', q('2', 1), '₱230.00'], k: [, , 'ro', 'ro', 'ro'], cls: 'act' },
      { c: ['🥥 椰果', '箱', '固定', '0.5', '0', q('2'), '₱360.00'], k: [, , 'ro', 'ro', 'ro'] },
      { c: ['🟣 芋圆粉', '袋', '4', '4.2', '0', q(''), '—'], k: [, , 'ro', 'ro', 'ro'] },
      { c: ['🥤 杯子 · 大', '箱', '3', '1.4', '0', q('2'), '₱1,700.00'], k: [, , 'ro', 'ro', 'ro'] },
    ], '<tr class="sum"><td colspan="5">合计（按上次的进价估）· 最低起订 ₱1,000</td><td class="r">11</td><td class="r">₱2,890.00</td></tr>')}
    <div class="g-path">回车路线：只在“订多少”这一列上下走</div></div>`
  const waste = `<div class="ocard g-mini" style="width:790px">
    <h4><span class="f-pill r">报损</span>BS-0007 · 收档报损 · 吧台 <span class="k-hint" style="font-weight:500">原因默认“当天没用完”</span></h4>
    ${tb([['库存品'], ['数量', 'r', 64], ['单位', '', 50], ['原因', '', 150], ['批次', '', 80], ['成本', 'r', 80], ['说明']], [
      { c: ['⚫ 熟珍珠', '300', 'g', '当天没用完', '—', '₱18.00', ''] },
      { c: ['🥛 奶盖', '200', 'ml', '当天没用完', '—', '₱9.00', ''] },
      { c: ['🥛 鲜奶', '1', '盒', '过期 📷', '12-13', '₱95.00', '照片 1 张'], k: [, , , 'warn'], cls: 'act' },
      { c: ['🟢 仙草', '', '盒', '当天没用完', '—', '—', ''], cls: 'new' },
    ], '<tr class="sum"><td>合计 · 3 样</td><td colspan="4"></td><td class="r">₱122.00</td><td style="font-weight:600;color:#6b5a4e">没超过 ₱500，不用批</td></tr>')}
    <div class="g-path">回车路线：数量 → 下一行数量；原因要改按 ${kb('→')} 到原因格，选“过期”“变质”会要照片</div></div>`
  const count = `<div class="ocard g-mini" style="width:790px">
    <h4><span class="f-pill y">盘点</span>PD-0003 · 每天收档：贵的几样 <span class="k-hint" style="font-weight:500">纸上盘好，电脑上录 · 盲盘</span></h4>
    ${tb([['位置', '', 80], ['库存品'], ['几包 / 盒', 'r', 90], ['零头', 'r', 90], ['合计', 'r', 130]], [
      { c: ['🧊 冷藏柜', '🥛 鲜奶', '55 盒', '300 ml', '55 盒 300 ml'], k: ['ro', , , , 'ro'] },
      { c: ['🧊 冷藏柜', '⚫ 熟珍珠', '—', '420 g', '420 g'], k: ['ro', , 'ro', , 'ro'] },
      { c: ['🧋 吧台', '🥤 杯盖', '9 包', q('3×31', 1), '993 个'], k: ['ro', , , , 'ro'], cls: 'act' },
      { c: ['🧋 吧台', '🍯 果糖', '', '', ''], k: ['ro', , , , 'ro'], cls: 'new' },
    ], '')}
    <div class="g-path">回车路线：往下走（同一列），照纸上的顺序一行一行抄；盲盘的表不显示账面</div></div>`
  const tr = `<div class="ocard g-mini" style="width:790px">
    <h4><span class="f-pill p">调拨</span>DB-0006 · 发给 BGC 店 <span class="k-hint" style="font-weight:500">照要货单 YH-0006</span></h4>
    ${tb([['库存品'], ['单位', '', 50], ['对方要', 'r', 72], ['本店现有', 'r', 80], ['发出', 'r', 90], ['成本', 'r', 90], ['']], [
      { c: ['⚫ 熟珍珠', 'g', '2,000', '3,400', q('2,000'), '₱120.00', ''], k: [, , 'ro', 'ro'] },
      { c: ['🍲 卤汁', 'L', '5', '6.2', q('4', 1), '₱140.00', '比要的少 1'], k: [, , 'ro', 'ro', , , 'warn'], cls: 'act' },
      { c: ['🟣 芋圆', 'g', '1,000', '150', q('150'), '₱12.00', '本店只剩 150'], k: [, , 'ro', 'ro', , , 'warn'] },
    ], '<tr class="sum"><td colspan="5">合计 · 按本店平均成本出，不加价</td><td class="r">₱272.00</td><td></td></tr>')}
    <div class="g-path">回车路线：只在“发出”这一列上下走；默认等于对方要的，本店不够的按现有填</div></div>`
  return board('19 · 同一个表格用在每一种单上：订货、报损、盘点录入、调拨', '表格是一个组件，每种单只换列和回车路线：订货只在“订多少”一列上下走；报损原因默认带上，要改再到原因格；盘点录入照纸上的顺序一行一行往下（盲盘不显示账面）；调拨发出带着对方要的数和本店现有。金额列只给有“看进价和成本”权限的人；退回供应商、要货也是同一种表格。',
    `<div style="display:grid;grid-template-columns:790px 790px;gap:18px;justify-content:center">${order}${waste}${count}${tr}</div>`)
}
