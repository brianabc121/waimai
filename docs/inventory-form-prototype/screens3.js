// 库存出入库填表优化 · 效果图 13–15：出入库模板（接 index.html 的工具函数）

// ===================== 13 后台：模板页 =====================
S[13] = () => {
  const mode = (m) => ({ par: '<span class="f-mode par">补到标准量</span>', fix: '<span class="f-mode fix">固定数</span>', blk: '<span class="f-mode nil">空着每次填</span>', mix: '<span class="f-mode par">补到标准量</span> <span class="f-mode fix">固定</span>' })[m] || '—'
  const kind = (k) => ({ 订货: 'b', 收货: 'g', 要货: 'p', 报损: 'r', 盘点表: 'y' })[k]
  const rows = [
    ['鸿发干货 · 周一、四订', '订货', '鸿发干货', 7, 'mix', '跟供应商：周二、五送，前一天 10:00 前订', '本店', '12-10 09:12 · 23 次', 1],
    ['马尼拉乳业 · 每天', '订货', '马尼拉乳业', 3, 'par', '跟供应商：每天送，前一天 16:00 前订', '<span class="f-lock">🔒 总部 · 全部门店</span>', '昨天 15:40 · 41 次'],
    ['菜市场早上', '收货', '菜市场', 6, 'fix', '每日清单“开店清单”07:30', '本店', '今天 07:41 · 30 次'],
    ['便利店补货', '收货', '7-Eleven', 4, 'blk', '—', '本店', '12-10 · 5 次'],
    ['向 BGC 店要半成品', '要货', 'BGC 店', 5, 'par', '每日清单“午市后”15:00', '本店', '昨天 15:06 · 18 次'],
    ['收档报损 · 吧台', '报损', '原因：当天没用完', 6, 'blk', '每日清单“收档清单”21:30', '本店', '昨天 21:40 · 26 次'],
    ['收档报损 · 厨房', '报损', '原因：当天没用完', 5, 'blk', '每日清单“收档清单”21:30', '本店', '昨天 21:52 · 25 次'],
    ['每天收档：贵的几样', '盘点表', '冷藏柜 → 吧台 → 干货架', 8, '', '每日清单“收档清单”21:30', '本店', '昨天 21:44 · <a style="color:var(--red)">去盘点表</a>'],
  ]
  const tb = `<table class="ot"><tr><th>模板</th><th>种类</th><th>给谁 / 原因</th><th class="r">几样</th><th>数量怎么定</th><th>什么时候用</th><th>用在</th><th>上次用</th></tr>
    ${rows.map(r => `<tr class="${r[8] ? 'k-hl' : ''}"><td><b>${r[0]}</b></td><td><span class="f-pill ${kind(r[1])}">${r[1]}</span></td><td>${r[2]}</td><td class="r">${r[3]}</td><td>${mode(r[4])}</td><td style="font-size:12.5px">${r[5]}</td><td style="font-size:12.5px">${r[6]}</td><td style="font-size:12.5px;color:var(--o-muted)">${r[7]}</td></tr>`).join('')}</table>`
  const el = (e, n, u, m, calc, off) => `<div class="f-edl ${off ? 'off' : ''}"><span class="hd">⋮⋮</span><span>${e} <b>${n}</b></span><span>${u}</span><span>${m}</span><span class="f-calc">${calc}</span></div>`
  const ed = `<div class="k-card"><div class="hd"><h3>鸿发干货 · 周一、四订</h3><span class="f-pill b">订货</span><span class="sp"></span><span class="ob sm">复制到别的店</span></div><div class="bd" style="gap:10px">
    <div class="k-grid2" style="gap:10px">
      <div class="k-kv" style="display:grid;gap:2px"><span>供应商</span><b>鸿发干货</b><span class="k-hint">周二、五送 · 前一天 10:00 前订 · 最低 ₱1,000</span></div>
      <div class="k-kv" style="display:grid;gap:2px"><span>用在</span><b>本店</b><span class="k-hint">BGC 店也向它订？点右上“复制到别的店”</span></div></div>
    <div class="row" style="gap:8px;font-size:13px"><b>新加的一样默认</b><span class="k-seg"><span class="on">补到标准量</span><span>固定数</span><span>空着每次填</span></span><span class="k-hint">每一样也能单独改</span></div>
    <div style="display:grid;gap:5px">
      <div class="f-edl th"><span></span><span>库存品（照仓库货架的顺序拖）</span><span>单位</span><span>数量怎么定</span><span>今天点开会填</span></div>
      ${el('⚫', '生珍珠', '袋', mode('par') + ' <span class="k-hint">8</span>', '8 − 3.5 = 4.5 → <b>5</b>')}
      ${el('🟤', '黑糖', '袋', mode('par') + ' <span class="k-hint">6</span>', '6 − 4 = <b>2</b>')}
      ${el('🥥', '椰果', '箱', mode('fix') + ' <span class="k-hint">2</span>', '<b>2</b>')}
      ${el('🟣', '芋圆粉', '袋', mode('par') + ' <span class="k-hint">4</span>', '现有 4.2，够了 → <b>0</b>')}
      ${el('🥤', '杯子 · 大', '箱', mode('par') + ' <span class="k-hint">3</span>', '3 − 1.4 = 1.6 → <b>2</b>')}
      ${el('🥢', '吸管', '包', mode('blk'), '空着')}
      ${el('🫖', '红茶叶（已停用）', '包', mode('blk'), '不填', 1)}
    </div>
    <div class="row" style="gap:6px"><span class="ob sm">${I.plus(12)} 加库存品</span><span class="ob sm">${I.plus(12)} 按分类加</span><span class="ob sm">${I.scan(13)} 扫码加</span><span class="sp"></span><span class="k-hint">补到标准量 = 标准量 − 现有 − 在途，按进货单位向上取整</span></div>
    <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.clock(14)}<span><b>什么时候提醒</b>：订货模板跟着供应商的订货时间走（周一、周四 09:00 推给有“进货”权限的人，草稿已经按模板填好）。收货、报损、要货要定时，挂到每日清单上。</span></div>
    <div class="kp">${I.coin(14)}<span><b>模板不存价钱</b>：订货单按这家上次的进价估算金额，收货单价默认上次的价（第 6 节）。</span></div>
    <div class="row" style="gap:8px"><span class="ob sm" style="color:#b3261e">删除</span><span class="sp"></span><span class="ob">取消</span><span class="ob pri">保存</span></div>
  </div></div>`
  const inner = `${head('模板', '常用的单子存成模板：点一下整张单就填好，只改不一样的几行。', '<span class="ob">' + I.plus(14) + ' 新建模板</span>')}
    <div class="f-sug">💡<span><b>系统发现</b>：最近 4 周你向<b>马尼拉乳业</b>订了 12 次，每次都是鲜奶、果糖、奶精这 3 样。</span><span class="sp" style="flex:1"></span><span class="ob sm pri">存成模板</span><span class="ob sm">不用</span></div>
    ${tabs([['全部', 8], ['订货', 2], ['收货', 2], ['要货和调拨', 1], ['报损', 2], ['盘点表', 1]], '全部')}
    <div class="k-two" style="grid-template-columns:minmax(0,1fr) 640px;align-items:start"><div class="k-card"><div class="bd np">${tb}</div>
      <div class="hd" style="border-top:1px solid var(--o-line);border-bottom:0"><span class="k-hint">盘点表就是盘点的模板，照旧在“盘点”里改（第 9 节），这里一起列出来。总部的模板门店只能用，要改点“复制一份”。</span></div></div>
      ${ed}</div>`
  return board('13 · 后台“库存 → 模板”：常用的单子存起来，数量按标准量自动算', '左：本店的全部模板，按种类分：订货、收货（没订货单的，比如菜市场）、要货和调拨、报损，盘点表也列在这里。每张写着给谁、几样、数量怎么定、什么时候用、上次用。上面是系统发现的“你每次都订这几样”，一点就存成模板。右：改一张订货模板：照货架顺序拖，每样选“补到标准量 / 固定数 / 空着每次填”，右边直接显示今天点开会填多少。',
    `<div class="frames">${pc('模板', inner, 'width:1640px;height:930px')}</div>`)
}

// ===================== 14 工作台：用模板 + 存成模板 =====================
S[14] = () => {
  const tpl = (cls, n, m) => `<div class="f-tpl ${cls}"><b>${n}</b><small>${m}</small></div>`
  const tile = (e, n, sub) => `<div class="f-tile"><span class="e">${e}</span>${n}<small>${sub}</small></div>`
  const p1 = phone(`${sb('wht', '21:36')}${rtop('报损')}
    <div class="wpb" style="gap:9px">
      <div class="wsec">用模板 <span class="k-hint" style="font-weight:500">点一下整张单填好，只填有的</span></div>
      <div class="f-tpls">
        ${tpl('on', '📋 收档报损 · 吧台', '6 样 · 原因：当天没用完 · 昨天 21:40 用过')}
        ${tpl('', '📋 收档报损 · 厨房', '5 样 · 原因：当天没用完')}
        ${tpl('last', '↻ 照上次', '你昨天 21:41 报的 · 熟珍珠、奶盖 2 样')}
        ${tpl('blank', '＋ 一样一样报', '不用模板')}
      </div>
      <div class="wsec" style="opacity:.55">或者点常报的</div>
      <div class="f-tiles" style="opacity:.55">${tile('🥛', '鲜奶', '原料')}${tile('🧋', '珍珠奶茶', '商品')}${tile('⚫', '熟珍珠', '半成品')}${tile('🔍', '找别的', '搜索 / 扫码')}</div>
    </div>${wt('我的')}`)
  const tr = (e, n, sub, v, u, dn) => `<div class="f-trow ${dn ? 'dn' : ''}">${ic(e, 28)}<span>${n}<small>${sub}</small></span><div class="f-in ${v ? 'on' : 'e'}">${v || '0'}<span class="sp"></span><small>${u}</small></div></div>`
  const p2 = phone(`${sb('wht', '21:37')}${rtop('收档报损 · 吧台', '<span class="k-hint">模板</span>')}
    <div class="wpb" style="gap:7px">
      <div class="f-tip">${I.info(14)}<span><b>只填有剩的</b>，没填的不记。原因都是“当天没用完”，哪一样不是点它改。</span></div>
      ${tr('⚫', '熟珍珠', '账面约 420 g', '300', 'g', 1)}
      ${tr('🟢', '仙草', '账面 1 盒', '', '盒')}
      ${tr('🥛', '奶盖', '账面约 350 ml', '200', 'ml', 1)}
      ${tr('🟣', '芋圆', '账面约 150 g', '', 'g')}
      ${tr('🥛', '鲜奶（开了的）', '账面 57 盒', '', 'ml')}
      ${tr('🥥', '椰果', '账面约 800 g', '', 'g')}
      <div class="row" style="gap:6px"><span class="wbtn sm">${I.plus(13)} 加一样</span><span class="wbtn sm">${I.cam(13)} 拍照</span></div>
    </div>
    <div class="rfoot"><span class="wbtn">今天没有</span><span class="wbtn pri" style="flex:2">报损 2 样（没填的 4 样不记）</span></div>`)
  const opt = (on, t, s) => `<div class="f-radio"><i class="${on ? 'on' : ''}"></i><span><b>${t}</b>${s ? `<br><span class="k-hint">${s}</span>` : ''}</span></div>`
  const p3 = phone(`${sb('wht', '07:42')}${rtop('收货 · 菜市场')}
    <div class="wpb" style="opacity:.6"><div class="f-done"><b>${I.check(16)} RK-0013 已入库</b><span style="font-size:13px">菜市场 · 6 样 · ₱1,284.00 · 店主自己付</span></div></div>
    <div class="f-mask"><div class="f-sheet">
      <div class="grab"></div>
      <h4>📋 存成模板，下次点一下就填好</h4>
      ${fl('名字', '菜市场早上')}
      <div style="display:grid;gap:0"><span style="font-size:11.5px;color:#6b7280;font-weight:600">下次打开时每样填多少</span>
        ${opt(1, '照这次的数量', '青菜 3 kg、猪肉 5 kg、鸡蛋 2 板……')}
        ${opt(0, '空着，每次自己填')}
        ${opt(0, '补到标准量', '这 6 样只有 2 样设了标准量')}</div>
      <div class="f-tip" style="margin:0">${I.coin(14)}<span>模板不存价钱：下次收货单价还是默认这家上次的价。想每天 07:30 提醒，存好以后挂到每日清单。</span></div>
      <div class="row" style="gap:8px"><span class="wbtn" style="flex:1">不用</span><span class="wbtn pri" style="flex:2">存成模板</span></div>
    </div></div>`)
  return board('14 · 店员用模板：点一下整张单填好，只填有的；交完一张单可以存成模板', '左：小红 21:36 收档报损，打开报损先看到本店的报损模板和“照上次”。中：选了“收档报损 · 吧台”，6 样都列好、原因都是“当天没用完”，只填有剩的两样，没填的不记；什么都没剩点“今天没有”。现在要一样一样从下拉里找、每样选一次原因。右：店主在菜市场收完货，交完以后问一句“存成模板？”，数量可以照这次的、空着或补到标准量。',
    `<div class="frames">${col(p1, '<b>打开报损</b>：先选模板或“照上次”')}${col(p2, '<b>按模板报</b>：只填有剩的')}${col(p3, '<b>交完以后</b>：存成模板（有库存管理权限的人）')}</div>`)
}

// ===================== 15 定时：每日清单 + 订货日 =====================
S[15] = () => {
  const todo = (e, t, m, btn, pri) => `<div class="wcard">${ic(e, 34)}<div style="flex:1;min-width:0"><div class="t" style="font-size:14.5px">${t}</div><div class="m">${m}</div></div><span class="wbtn sm ${pri ? 'pri' : ''}">${btn}</span></div>`
  const p1 = phone(`${sb('wkc', '07:26')}${wkh()}
    <div class="wpb">
      <div class="wsec">${I.box(13)} 库存待办 <span class="f-pill y" style="margin-left:4px">2</span></div>
      ${todo('🥬', '07:30 菜市场早上', '收货模板 · 6 样 · 开店清单的一项', '按模板收', 1)}
      ${todo('🚚', '马尼拉乳业 到货', 'DH-0032 · 鲜奶 30 盒、果糖 4 盒 · 10:00 前', '收货')}
      <div class="wsec" style="margin-top:6px">今天的清单</div>
      <div class="wcard">${ic('🧹', 34)}<div style="flex:1"><div class="t" style="font-size:14.5px">开店清单</div><div class="m">2 / 6 · 菜市场收货交了就自动打勾</div></div><span class="k-hint">${I.right}</span></div>
      <div class="wcard" style="opacity:.6">${ic('🌙', 34)}<div style="flex:1"><div class="t" style="font-size:14.5px">收档清单 · 21:30</div><div class="m">收档报损 · 吧台、厨房 · 收档盘点</div></div><span class="k-hint">${I.right}</span></div>
    </div>${wt('任务', { 任务: 4 })}`)
  const how = (on, t, nw) => `<span class="${on ? 'on' : ''}">${t}${nw ? ' <b style="color:#1f7a35;font-size:11px">新</b>' : ''}</span>`
  const ck = `<div class="ocard" style="width:470px;display:grid;gap:10px">
    <div class="row"><h3 style="font-size:16px">每日清单 · 收档清单 · 改一项</h3></div>
    ${fl('这一项', '吧台收档报损')}
    <div class="f-g2">${fl('几点', '21:30')}${fl('谁做', '吧台岗')}</div>
    <div style="display:grid;gap:5px"><span style="font-size:11.5px;color:#6b7280;font-weight:600">怎么算做完</span>
      <div class="k-chips2">${how(0, '打勾')}${how(0, '拍照')}${how(0, '写数字')}${how(0, '收档盘点')}${how(0, '收货')}${how(1, '按模板做一张单', 1)}</div></div>
    ${fl('用哪个模板', '📋 收档报损 · 吧台 <span class="sp" style="flex:1"></span>' + I.chev)}
    <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(14)}<span>到点在工作台“任务”页出现，点开就是按模板填好的报损单；交了这张单自动打勾。什么都没剩点“今天没有”也算做完。过了 15 分钟没做告诉经理，这些都是每日清单现成的。</span></div>
    <div class="k-hint">几家店共用一份清单时，按模板的名字找每家店自己的模板（和收档盘点找盘点表一样）。</div></div>`
  const L = [['⚫', '生珍珠', '补到标准量', '8', '3.5', '0', '<b>5</b> 袋', '₱600'], ['🟤', '黑糖', '补到标准量', '6', '4', '0', '<b>2</b> 袋', '₱230'], ['🥥', '椰果', '固定数', '—', '—', '—', '<b>2</b> 箱', '₱360'], ['🟣', '芋圆粉', '补到标准量', '4', '4.2', '0', '<span class="k-hint">够了，不订</span>', '—'], ['🥤', '杯子 · 大', '补到标准量', '3', '1.4', '0', '<b>2</b> 箱', '₱1,700'], ['🥢', '吸管', '空着', '—', '—', '—', '<span class="f-in e" style="min-height:26px;width:60px;font-size:13px">填</span>', '—']]
  const od = `<div class="ocard" style="width:690px;display:grid;gap:10px">
    <div class="k-banner" style="background:#eef4fb;border-color:#cfe0f3"><span class="ic">🔔</span><div><b>09:00 该向鸿发干货订货了</b><p>周二送货，今天 10:00 前订 · 按模板“鸿发干货 · 周一、四订”填好了草稿，推给了店主和有“进货”权限的人。</p></div></div>
    <div class="row"><h3 style="font-size:16px">订货单（草稿）· 鸿发干货</h3><span class="sp"></span><span class="k-hint">周二 12-15 送</span></div>
    <table class="ot"><tr><th>库存品</th><th>怎么定</th><th class="r">标准量</th><th class="r">现有</th><th class="r">在途</th><th>订多少</th><th class="r">估价</th></tr>
      ${L.map(r => `<tr><td>${nm(r[0], r[1])}</td><td style="font-size:12.5px">${r[2]}</td><td class="r">${r[3]}</td><td class="r">${r[4]}</td><td class="r">${r[5]}</td><td>${r[6]}</td><td class="r num">${r[7]}</td></tr>`).join('')}
      <tr><td colspan="6" class="r"><b>合计（按上次的进价估）</b> · 最低起订 ₱1,000 <span class="f-ok">${I.check(12)} 够了</span></td><td class="r num"><b>₱2,890</b></td></tr></table>
    <div class="row" style="gap:8px"><span class="ob">存为草稿</span><span class="sp"></span><span class="ob pri">复制文字发给供应商</span></div>
    <div class="k-hint">系统不会自己发给供应商：看一眼数量，再复制文字发到 WhatsApp / 微信（和现在一样）。过了 10:00 还没发，告诉店主一次。</div></div>`
  return board('15 · 模板什么时候用：收货、报损、要货挂在每日清单上，订货跟着供应商的订货时间', '左：阿明 07:26 打开工作台，“菜市场早上”这个收货模板挂在开店清单上，到点出现在“任务”页，交了就自动打勾。中：每日清单的一项多一种“按模板做一张单”，提醒、逾期告诉经理都用清单现成的。右：订货模板不用挂清单，按供应商的送货日和“几点前订”，到点生成草稿推给店主；补到标准量的按“标准量 − 现有 − 在途”算好，不会自动发给供应商。',
    `<div class="frames">${col(p1, '<b>工作台</b>：到点的模板单出现在任务页')}${col(ck, '<b>每日清单</b>：一项挂一个模板')}${col(od, '<b>订货</b>：按供应商订货时间生成草稿')}</div>`)
}
