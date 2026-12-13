// 供应商票据拍照识别 · 效果图 09–12（接 index.html 的工具函数）

const nst = (c, t2) => `<span class="n-st ${c}">${t2}</span>`

// ===================== 09 后台“票据”页 =====================
S[9] = () => {
  const R = [
    ['今天 10:31', '明', '鸿发干货', 'HF-88213', '12-14', '₱2,194.00', '6', nst('y', '待核对 · 4 处'), '<span class="ob sm pri">核对</span>', 'k-hl'],
    ['今天 10:20', '店', '<span class="k-hint">识别中…</span>', '', '', '', '', nst('b', '识别中 · 第 3 / 12 张'), ''],
    ['今天 09:58', '红', '马尼拉乳业', 'DR-5602', '12-14', '<span class="k-hint">没写价钱</span>', '5', nst('y', '待核对 · 按订货单 DH-0033'), '<span class="ob sm">核对</span>'],
    ['今天 09:40', '明', '鸿发干货', 'HF-88240', '12-10', '₱785.00', '3', nst('r', '重复 · RK-0123 已入过'), '<span class="ob sm">看</span>', 'k-bad'],
    ['今天 09:12', '店', '马尼拉乳业', 'SI-10241', '12-13', '₱4,500.00', '2', nst('b', '补票据 · 是 RK-0120 的？'), '<span class="ob sm">对一下</span>'],
    ['昨天 16:20', '店', '菜市场', '<span class="k-hint">手写，没单号</span>', '12-13', '₱1,284.00', '5', nst('g', '已入库 RK-0124'), ''],
    ['12-12 10:02', '红', '马尼拉乳业', 'SI-10233', '12-12', '₱3,420.00', '2', nst('g', '已入库 RK-0121'), ''],
    ['12-11 20:14', '店', '马尼拉乳业', '11 月对账单', '11-30', '₱22,980.00', '9 张', nst('p', '对账单 · 对上 6 张'), '<span class="ob sm">去对账</span>'],
    ['12-10 15:02', '明', '—', '—', '', '', '', nst('n', '不要了 · 拍错了'), ''],
  ]
  const tb = `<table class="ot"><tr><th>拍 / 传的时间</th><th>谁</th><th>供应商</th><th>单号</th><th>票据日期</th><th class="r">合计</th><th class="r">行</th><th>状态</th><th></th></tr>
    ${R.map(r => `<tr class="${r[9] || ''}"><td style="white-space:nowrap">${r[0]}</td><td>${av(r[1], 1)}</td><td><b>${r[2]}</b></td><td>${r[3]}</td><td>${r[4]}</td><td class="r num">${r[5]}</td><td class="r">${r[6]}</td><td>${r[7]}</td><td>${r[8]}</td></tr>`).join('')}</table>`
  const file = (t2, m, s2, ic2 = 'JPG') => `<div class="n-file"><span class="ic">${ic2}</span><span>${t2}<small>${m}</small></span>${s2}</div>`
  const right = `<div style="display:grid;gap:12px;align-content:start">
    <div class="k-card"><div class="hd"><h3>电脑批量上传</h3><span class="sp"></span><span class="k-hint">今天已用 14 / 30 页</span></div><div class="bd">
      <div class="n-drop"><span style="font-size:24px">⤓</span><b>把照片、PDF 拖到这里</b><span>一次几十张都行 · 一个 PDF 最多 5 页，每页算 1 页 · 默认一个文件一张票据</span></div>
      <div>
        ${file('IMG_2231.jpg', '鸿发干货 HF-88199 · 6 行', nst('y', '待核对 · 1 处'))}
        ${file('IMG_2232.jpg + IMG_2233.jpg', '勾了“同一张票据的两页”', nst('b', '识别中'))}
        ${file('马尼拉乳业 SI-10241.pdf', '1 页 · 像是 RK-0120 的票据', nst('b', '补票据'), 'PDF')}
        ${file('WhatsApp 2026-12-13 at 18.02.jpeg', '', nst('n', '排队'))}
        ${file('菜市场.jpg', '太糊、看不清', nst('r', '请重拍'))}
      </div>
      <div class="row" style="gap:8px;font-size:12.5px">${cbx(1)} 选中的几张是同一张票据的几页</div>
      <div class="k-hint">后台排队识别，好了这里变“待核对”。可以先传完，晚上一张一张核对；同一张照片 7 天内再传不花次数。</div></div></div>
    <div class="n-dup"><div class="t">${I.warn(16)} 可能重复：这张 12-10 已经入过库</div>
      <div>鸿发干货 <b>HF-88240</b> → <b>RK-0123</b>（阿明 12-10 入库，₱785.00）。今天 09:40 阿明又拍了一次。</div>
      <div class="row" style="gap:6px"><span class="ob sm">看那张</span><span class="ob sm">这是另一张（要写原因）</span><span class="ob sm">不要了</span></div>
      <div class="k-hint" style="color:#8a2b1d">一张票据最多变成一张入库单；两个人同时点、手机点两次也只入一次。没有单号的：同一家、同一天、同样合计只提醒、不拦。</div></div>
  </div>`
  const inner = `${head('票据', '拍的、传的供应商票据都在这里：识别、核对、入库。手机上拍的，电脑上可以接着核对。', '<span class="ob">供应商货品对照</span><span class="ob">' + I.cam(14) + ' 拍票据</span><span class="ob pri">上传票据（照片、PDF）</span>')}
    ${tabs([['待核对', 3], ['识别中', 2], ['补票据', 1], ['已入库', 41], ['对账单', 1], ['不要了', 2], ['全部', 50]], '全部')}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 430px"><div class="k-card"><div class="bd np">${tb}</div></div>${right}</div>`
  return board('09 · 后台“票据”页：收件箱、电脑批量上传、重复的拦下来', '左侧“库存”下新的“票据”（在“收货入库”下面），有待核对的显示数字。列表里每张票据一个状态：识别中、待核对几处、已入库哪张单、补票据、对账单、重复、不要了。电脑上一次拖进几十张照片和 PDF，后台排队识别。阿明把 12-10 那张又拍了一次，同一家同一个单号，拦下来。',
    `<div class="frames">${pc('票据', inner, 'width:1640px;height:880px')}</div>`)
}

// ===================== 10 补票据、对账单 =====================
S[10] = () => {
  const cmp = `<table class="ot n-cmpt"><tr><th>库存品</th><th class="r">入库单数量</th><th class="r">入库单价</th><th class="r">入库金额</th><th class="r">票据数量</th><th class="r">票据单价</th><th class="r">票据金额</th><th class="r">差</th></tr>
    <tr><td><b>🥛 鲜奶</b></td><td class="r">36 盒</td><td class="r">₱92.00</td><td class="r">₱3,312.00</td><td class="r">36 盒</td><td class="r"><b>₱95.00</b></td><td class="r">₱3,420.00</td><td class="r d">+₱108.00</td></tr>
    <tr><td><b>🍯 果糖</b></td><td class="r">6 盒</td><td class="r">₱180.00</td><td class="r">₱1,080.00</td><td class="r">6 盒</td><td class="r">₱180.00</td><td class="r">₱1,080.00</td><td class="r"><span class="g-ok">${I.check(12)}</span></td></tr>
    <tr class="tot"><td>合计</td><td></td><td></td><td class="r">₱4,392.00</td><td></td><td></td><td class="r">₱4,500.00</td><td class="r d">+₱108.00</td></tr></table>`
  const opt = (on, t2, m) => `<div class="f-opt ${on ? 'on' : ''}" style="border-radius:10px"><div class="h"><span class="f-radio" style="padding:0"><i class="${on ? 'on' : ''}"></i></span>${t2}</div><div style="font-size:12.5px;color:#57534e;line-height:1.55;padding-left:26px">${m}</div></div>`
  const left = `<div class="k-card"><div class="hd"><h3>补票据 · 马尼拉乳业 SI-10241（发票）</h3><span class="sp"></span>${nst('b', '货先到、票据后到')}</div><div class="bd" style="gap:10px">
    <div class="kp">${I.info(14)}<span><b>这是 RK-0120 的票据吗？</b>12-12 小红按送货单 DR-5590 收的货。送货单没写价钱，当时按这家上次的价入库。票据和这张入库单 2 / 2 样一样。</span></div>
    ${cmp}
    ${opt(1, '按票据更正 RK-0120 <span class="k-hint" style="margin-left:6px">还在 7 天更正期内（12-19 前）</span>', '冲掉 RK-0120，按票据重入一张（现有的更正）。欠马尼拉乳业 ₱4,392.00 → <b>₱4,500.00</b>（冲正重记）；鲜奶的平均成本跟着改。要“库存管理”权限。')}
    ${opt(0, '只挂上，记下差异', '照片和单号挂到 RK-0120，差 ₱108.00 提醒店主在供应商账本里处理。超过 7 天只能选这个。')}
    ${opt(0, '不是这张', '换一张入库单，或者当作新到的货收。')}
    <div class="row" style="gap:8px"><span class="sp"></span><span class="ob">取消</span><span class="ob pri">按票据更正 RK-0120</span></div></div></div>`
  const grp = (h, rows) => `<div class="n-grp"><div class="h">${h}</div><table class="ot">${rows}</table></div>`
  const right = `<div class="k-card"><div class="hd"><h3>对账单 · 马尼拉乳业 11 月</h3><span class="sp"></span><span class="k-hint">12-11 店主拍的 · 要“进货付款”权限</span></div><div class="bd" style="gap:10px">
    <div class="row" style="gap:18px;font-size:13px"><span>对账单上 <b>9 张 · ₱22,980.00</b></span><span>我们 11 月入库 <b>9 张 · ₱23,670.00</b></span><span class="k-hint">按单号对，没单号的按日期 + 金额</span></div>
    ${grp(`<span class="g-ok">${I.check(14)}</span> 对上了 6 张 · ₱18,240.00<span class="sp"></span><span class="k-hint">已预勾</span>`, `
      <tr><td>${cbx(1)}</td><td>RK-0096</td><td>11-03</td><td>SI-10112</td><td class="r">₱3,040.00</td></tr>
      <tr><td>${cbx(1)}</td><td>RK-0099</td><td>11-07</td><td>SI-10140</td><td class="r">₱2,880.00</td></tr>
      <tr class="sub"><td></td><td colspan="4">还有 4 张，点开看</td></tr>`)}
    ${grp(`<span class="g-bad">${I.warn(14)}</span> 金额不一样 1 张`, `<tr><td>${cbx(0)}</td><td>RK-0104 · 11-14 · SI-10171</td><td>我们 ₱3,230.00 · 对账单 ₱3,420.00</td><td class="r" style="color:#b45309;font-weight:800">差 ₱190.00</td></tr>
      <tr class="sub"><td></td><td colspan="3">那次少送 1 盒、拒收 1 盒（有照片）· <u>发给供应商</u></td></tr>`)}
    ${grp(`<span style="color:#2f5f8a">?</span> 对账单上有、我们没有 1 张`, `<tr><td>SI-10198 · 11-18</td><td class="r">₱1,320.00</td><td>可能漏收、漏录 · <u>找一找</u></td></tr>`)}
    ${grp(`<span style="color:#2f5f8a">?</span> 我们有、对账单上没有 1 张`, `<tr><td>RK-0110 · 11-26 · SI-10215</td><td class="r">₱2,200.00</td><td>可能供应商漏算</td></tr>`)}
    <div class="kp">${I.info(14)}<span><b>勾只是预选：</b>付多少、付哪几张还是你点（现有的付款、部分付、折让）。</span></div>
    <div class="row"><span class="sp"></span><span class="ob pri">去付款 · 已勾 6 张 ₱18,240.00</span></div></div></div>`
  const inner = `${head('票据 · 补票据和对账单', '库存 / 票据', '')}
    <div style="display:grid;grid-template-columns:minmax(0,1.05fr) minmax(0,1fr);gap:14px;align-items:start">${left}${right}</div>`
  return board('10 · 货先到、票据后到（补票据），和月底对账单拍照自动勾', '左：菲律宾常见的是先给没价钱的送货单（DR），发票过几天才来。发票拍进来，系统找到这家最近 7 天没挂票据、货品一样的入库单，问“是 RK-0120 的票据吗”，逐行比；有差就按票据更正（现有的更正规则），超过 7 天只挂上、记差异。右：供应商月底的对账单拍进来不收货，去对账：对上的预先勾好，对不上的分三组列出来，付钱照旧由人点。',
    `<div class="frames">${pc('票据', inner, 'width:1640px;height:780px')}</div>`)
}

// ===================== 11 平台：票据识别 =====================
S[11] = () => {
  const set = (k, v, m = '') => `<div class="n-set"><span>${k}</span><div style="display:grid;gap:3px">${v}${m ? `<small>${m}</small>` : ''}</div></div>`
  const settings = `<div class="k-card"><div class="hd"><h3>设置</h3><span class="sp"></span><span class="k-hint">从“库存起步模板”页挪出来</span></div><div class="bd" style="gap:0;padding-top:2px">
    ${set('票据识别', `<span class="row" style="gap:8px">${sw(1)} 打开</span>`, '默认开；平台配了图片识别模型才真的能用。关了店里只能手填')}
    ${set('每店每天', '<span><span class="n-sel">30</span> 页</span>', '0–500，0 = 关；按门店算（现在是按商户 20 次）。重读算；同一张照片 7 天内再传不算；拍照前的清晰度检查不算')}
    ${set('读票据的模型', `<span class="n-sel">Claude Opus 5.5 ${I.chev}</span>`, 'STOCK_NOTE_MODEL · 没设时跟图片识别导入（MENU_VISION_MODEL）')}
    ${set('猜库存品的模型', `<span class="n-sel">Claude Haiku 5.5 ${I.chev}</span>`, 'STOCK_NOTE_MATCH_MODEL · 只发品名和本店库存品名称、单位')}
    ${set('单独调某家店', '<span class="ob sm" style="justify-self:start">＋ 加一家</span>', '先给几家店试用，或者给量大的店多一点')}
    ${set('留多久', '<span style="font-size:13px">入库了的跟入库单一起留；没用上的 30 天删照片；原始识别结果 90 天后只留摘要</span>')}</div></div>`
  const T = [
    ['Claude Opus 5.5', '98.1%', '94.8%', '0.5', '$0.085', '21 秒'],
    ['Claude Sonnet 5.5', '96.9%', '90.6%', '0.9', '$0.043', '15 秒'],
    ['Claude Haiku 5.5', '91.2%', '78.1%', '2.3', '$0.002', '8 秒'],
  ]
  const test = `<div class="k-card"><div class="hd"><h3>上线前测试集 · 64 张真实票据</h3><span class="sp"></span><span class="n-demo">数字示意</span></div><div class="bd" style="gap:8px">
    <div class="k-hint" style="font-size:12.5px">brian 店里攒的：印好的送货单、手写单、热敏小票、复写联、DR、发票、中文的、两页的、皱的、有运费折扣税押金的。照片放项目文件，不进代码仓库。</div>
    <table class="ot"><tr><th>模型</th><th class="r">数字认对</th><th class="r">合计对得上</th><th class="r">平均要改</th><th class="r">每页费用</th><th class="r">用时</th></tr>
    ${T.map((t2, i) => `<tr class="${i === 0 ? 'sel' : ''}"><td><b>${t2[0]}</b></td><td class="r">${t2[1]}</td><td class="r">${t2[2]}</td><td class="r">${t2[3]} 处</td><td class="r">${t2[4]}</td><td class="r">${t2[5]}</td></tr>`).join('')}</table>
    <div class="row" style="gap:8px"><span class="ob sm">上传测试票据</span><span class="ob sm">三档都跑一遍</span><span class="k-hint">标注页就是核对页；按结果定默认模型和提示词</span></div></div></div>`
  const A = [
    ['印好的送货单 / 发票', '2,140', 99.2, 97.6, '0.3'],
    ['热敏小票', '510', 97.4, 95.2, '0.6'],
    ['手写单（菜市场）', '470', 93.8, 88.1, '1.4'],
    ['没价钱的送货单（DR）', '300', 98.7, 96.4, '0.4'],
  ]
  const acc = `<div class="k-card"><div class="hd"><h3>认对率（上线后自动算）</h3><span class="sp"></span><span class="n-demo">数字示意</span></div><div class="bd np">
    <table class="ot"><tr><th>票据种类</th><th class="r">页数</th><th>数字认对</th><th>品名第一推荐对</th><th class="r">平均要改</th></tr>
    ${A.map(a => `<tr><td><b>${a[0]}</b></td><td class="r">${a[1]}</td><td><span class="n-bar2"><i style="width:${a[2]}%"></i></span>${a[2]}%</td><td><span class="n-bar2"><i style="width:${a[3]}%"></i></span>${a[3]}%</td><td class="r">${a[4]} 处</td></tr>`).join('')}</table></div>
    <div class="bd" style="border-top:1px solid var(--o-line)"><div class="k-hint" style="font-size:12.5px">店员确认入库时，每个字段改没改就是“认对没认对”。也能按模型、按供应商看；换模型、改提示词前后对比。</div></div></div>`
  const kpis = `<div class="n-kpis">
    <div class="n-kpi"><span>本月识别</span><b>3,420 页</b><small>412 家门店 · 1,630 张票据</small></div>
    <div class="n-kpi"><span>本月费用</span><b>US$291</b><small>平均每页 $0.085 · 进 Token 用量页</small></div>
    <div class="n-kpi"><span>平均用时</span><b>18 秒</b><small>九成在 31 秒内</small></div>
    <div class="n-kpi"><span>每张平均要改</span><b>0.6 处</b><small>重复拦下 23 张 · 不是票据 41 张</small></div></div>`
  const inner = `${head('票据识别', '店里拍供应商票据，自动填收货单。平台出费用，按门店算页数。', '<span class="ob">导出 CSV</span><span class="ob">Token 用量 ' + I.right + '</span>')}
    ${kpis}
    <div style="display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1.1fr);gap:12px;align-items:start"><div style="display:grid;gap:12px">${settings}</div><div style="display:grid;gap:12px">${acc}${test}</div></div>`
  return board('11 · 平台后台“票据识别”：开关、每店页数、模型、用量和认对率', '平台管理员一页看完：开关默认开、按门店算每天 30 页、读票据和猜库存品各用哪个模型；本月用了多少页、多少钱、多快、每张要改几处；按票据种类的认对率；上线前用真实票据做的测试集，三档模型并排比。页面上的数字都是示意，上线前用 brian 店里的真票据跑出来。',
    `<div class="frames">${ppc('票据识别', inner, 'width:1640px;height:860px')}</div>`)
}

// ===================== 12 流程总览 =====================
S[12] = () => {
  const node = (c, n, t2, who, li) => `<div class="n-node ${c}"><div class="row" style="gap:8px"><span class="no">${n}</span><h4>${t2}</h4></div><div class="who">${who}</div><ul>${li.map(x => `<li>${x}</li>`).join('')}</ul></div>`
  const flow = `<div class="n-flow">
    ${node('hum', 1, '拍', '店员 · 手机或电脑', ['收货第一个按钮', '1–5 页、相册、PDF', '先在手机上查清不清楚（不花次数）'])}
    ${node('ai', 2, '识别', '大模型 · 后台', ['照着抄：表头、每一行、底下的钱', '每行在照片上的位置', '不算数，看不清就空着'])}
    ${node('', 3, '认供应商和订货单', '程序', ['名字、电话、税号认出哪家', '这家没到齐的订货单', '同一家同一个单号：重复'])}
    ${node('', 4, '对库存品和单位', '程序 + 小模型猜', ['供应商货品对照 1–6 层', '第 7 层小模型猜，人点了才算', '单位换算问一次'])}
    ${node('', 5, '验算、标颜色', '程序', ['每行、小计、合计算得通吗', '和上次价、订货单比', '红必须改 · 黄看一眼 · 绿'])}
    ${node('hum', 6, '人核对', '店员 · 手机或电脑', ['只看黄的红的，旁边是照片那一行', '对着实物点数', '点“确认入库”（不自动入库）'])}
    ${node('mny', 7, '入库、记住', '现有收货接口', ['一张票据一张入库单', '欠供应商、钱箱照现有规则', '记住叫法、货号、单位'])}
  </div>`
  const lanes = `<div class="n-lanes">
    <div class="n-lane ok"><h4>${I.check(15)} 不动钱（不用验算）</h4><div>拍照、识别、核对页、供应商货品对照、单位换算的记录、重复提醒、票据页、认对率、对账单预先勾选（付钱还是人点）。</div></div>
    <div class="n-lane mny"><h4>${I.coin(15)} 动钱：照两条铁规则验算</h4><div>· 行金额用票据印的小计（现有“按小计入库”）<br>· 整单折扣、价外税摊进各行：<b>KC17、KC-S22</b>（草稿）<br>· 运费进杂费：现有 KC12<br>· 一张票据一张欠款：<b>W54、B-S46</b>（草稿）<br>· 补票据按票据更正：现有 KC-S16<br>· 订单金额一分不动（KC7）</div></div>
    <div class="n-lane"><h4>分三批，每批一个 PR</h4><div><b>一上</b>：票据、多页拍照、后台识别、验算三色、手机核对、对照 1–6 层、单位、运费折扣税、重复（动钱）<br><b>一下</b>：电脑左图右表、按订货单收时拍票据<br><b>二</b>：小模型猜、票据页、批量上传、对照管理、测试集和平台页<br><b>三</b>：补票据、对账单、Android 文档扫描</div></div>
  </div>`
  const key = `<div class="n-key"><span><i style="background:#fffaf2;border-color:#f0d38a"></i>人做的</span><span><i style="background:#faf7ff;border-color:#d9c9f5"></i>模型做的</span><span><i style="background:#fff"></i>程序做的</span><span><i style="background:#f3faf5;border-color:#b7e4c7"></i>动钱（走现有收货）</span></div>`
  return board('12 · 流程总览：拍 → 识别 → 对 → 验算 → 人核对 → 入库 → 记住', '模型只做两件事：照着抄票据、猜一个候选库存品。数字对不对、像不像重复、和订货单差多少，都是程序查；入库、成本、欠供应商、钱箱全走现有收货接口和规则。认出来只是草稿，人点了才入库；点过的记住，下次同一家同一个叫法直接对上。',
    `<div style="width:1640px;margin-top:14px">${flow}${lanes}${key}</div>`)
}
