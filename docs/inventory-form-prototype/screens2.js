// 库存出入库填表优化 · 效果图 07–12（接 index.html 的工具函数）

// ===================== 07 报损 =====================
S[7] = () => {
  const tile = (e, n, sub, on, pin) => `<div class="f-tile ${on ? 'on' : ''}">${pin ? '<span class="pin">📌</span>' : ''}<span class="e">${e}</span>${n}<small>${sub}</small></div>`
  const p1 = phone(`${sb('wht', '15:02')}${rtop('报损')}
    <div class="wpb" style="gap:9px">
      <div class="wsec">常报的 <span class="k-hint" style="font-weight:500">这家店最近 30 天报得最多的 + 店主钉住的</span></div>
      <div class="f-tiles">
        ${tile('🥛', '鲜奶', '原料', 1, 1)}${tile('🧋', '珍珠奶茶', '商品 · 大杯')}${tile('⚫', '熟珍珠', '半成品')}${tile('🥤', '杯子 · 大', '包材')}
        ${tile('🍱', '员工餐', '便当', 0, 1)}${tile('🍯', '果糖', '原料')}${tile('🫖', '红茶叶', '原料')}${tile('🔍', '找别的', '搜索 / 扫码')}
      </div>
      <div class="f-line" style="gap:8px"><div class="t">${ic('🥛')}鲜奶 <span class="k-hint" style="font-weight:500">账面 57 盒</span></div>
        <div class="f-qty"><span>100 ml</span><span class="on">300 ml</span><span>半盒</span><span>1 盒</span><span>其他…</span></div>
        <div class="k-hint">常用份量照这家店以前报的鲜奶排</div></div>
      <div class="wsec">为什么</div>
      <div class="f-rs"><span>过期 📷</span><span>变质 📷</span><span>做坏了</span><span class="on">掉了洒了</span><span>员工餐</span><span>试吃送人</span><span>领用</span><span>其他</span></div>
      <div class="f-g2">${fl('说明（可不写）', '<span style="font-weight:500;font-size:13px;color:#a8a29e">摇杯盖子没盖紧</span>')}${fl('照片（这个原因可不拍）', `${I.cam(15)}`, { c: 'ro' })}</div>
    </div>
    <div class="rfoot"><span class="wbtn">取消</span><span class="wbtn pri" style="flex:2">报损 · 鲜奶 300 ml</span></div>`)
  const p2 = phone(`${sb('wht', '15:03')}${rtop('报损')}
    <div class="wpb">
      <div class="f-done"><b>${I.check(16)} BS-0004 已报损</b><span style="font-size:13px">鲜奶 300 ml · 掉了洒了</span></div>
      <div class="f-undo">${I.back2(15)}<span>报错了？<b>10 分钟内</b>你自己能撤</span><span class="sp" style="flex:1"></span><span class="wbtn sm" style="background:transparent;color:#fff;border-color:#8a7b6f">撤销 · 9:42</span></div>
      <div class="wsec">我今天报的</div>
      <div class="f-mini dn">${ic('🥛', 24)}鲜奶 300 ml · 掉了洒了<span class="q" style="font-weight:600;color:#6b7280;font-size:12px">15:02</span></div>
      <div class="f-mini dn">${ic('🧋', 24)}珍珠奶茶 · 大杯 × 2 · 做坏了<span class="q" style="font-weight:600;color:#6b7280;font-size:12px">11:20</span></div>
      <div class="f-mini">${ic('🥛', 24)}鲜奶 6 盒 · 变质 📷<span class="q"><span class="f-pill y">待经理批</span></span></div>
      <div class="f-tip">${I.info(14)}<span>过了 10 分钟要撤，找经理（7 天内）。超过店里那条线的报损（默认 ₱500）还是要经理批了才扣。</span></div>
      <div class="wsec">临期和过期</div>
      <div class="f-mini">${ic('🥛', 24)}鲜奶 4 盒 · 12-15 到期<span class="q"><span class="wbtn sm">一键报损</span></span></div>
    </div>${wt('我的')}`)
  return board('07 · 报损：常报的点一下、份量点一下、原因点一下', '左：阿明洒了一杯鲜奶：在“常报的”里点鲜奶，份量点 300 ml，原因点“掉了洒了”，三下报完。常报的 8 格按这家店最近 30 天报得最多的排，店主可以钉住员工餐这类。现在要从全部库存品的下拉里找，再手写数量、选单位。右：报完 10 分钟内自己能撤；超线仍要经理批。',
    `<div class="frames">${col(p1, '<b>报损</b>：常报的 → 份量 → 原因')}${col(p2, '<b>报完</b>：10 分钟内自己撤')}</div>`)
}

// ===================== 08 盘点：键盘和分工 =====================
S[8] = () => {
  const p1 = phone(`${sb('wht', '21:36')}${rtop('每天收档：贵的几样', '<span class="k-hint">2 / 8</span>')}
    <div class="wpb" style="gap:8px">
      <div class="f-loc"><span class="dn">${I.check(11)} 冷藏柜 2/2</span><span class="on">吧台 0/3</span><span>干货架 0/3</span></div>
      <div class="k-blind">${I.eyeoff(15)} <span><b>盲盘</b>：看不到账面数，照实际数写。</span></div>
      <div class="wsec">🧋 吧台 · 照货架从左到右</div>
      <div class="f-big"><div class="t">${ic('🥤', 28)}杯盖<span class="sp"></span><span class="k-hint" style="font-weight:500">1 包 = 100 个</span></div>
        <div class="f-g2">${fl('几包', '9', { u: '包', c: 'on' })}${fl('零头', '93', { u: '个' })}</div>
        <div class="f-expr">刚才按的：<b style="color:#1f2328">3×3</b> 包（三摞，一摞 3 包）= 9 包 · 合计 993 个</div></div>
      <div class="f-mini" style="opacity:.7">${ic('🍯', 24)}果糖<span class="q" style="color:#a8a29e;font-weight:500">下一个</span></div>
    </div>
    <div class="f-kb"><span>7</span><span>8</span><span>9</span><span class="op">＋</span><span>4</span><span>5</span><span>6</span><span class="op">×</span><span>1</span><span>2</span><span>3</span><span class="op">−</span><span class="z">没有了</span><span>0</span><span class="op">⌫</span><span class="go">下一个</span></div>`)
  const area = (e, n, who, prog, st2, btn) => `<div class="f-area"><div class="h">${e} ${n}<span class="sp" style="flex:1"></span>${st2}</div><div class="m">${who}</div><div class="k-prog"><i style="width:${prog}%;background:${prog === 100 ? '#15803d' : 'var(--wk)'}"></i></div>${btn || ''}</div>`
  const p2 = phone(`${sb('wht', '21:36')}${rtop('每天收档：贵的几样', '<span class="k-hint">PD-0002</span>')}
    <div class="wpb">
      <div class="f-tip">${I.users(14)}<span>店主把这张盘点表按位置分了人，<b>几个人可以同时盘</b>，各盘各的。全部盘完再一起交。</span></div>
      ${area('🧊', '冷藏柜', `${av('明', 1)} 阿明 · 鲜奶、熟珍珠 · 21:31 盘完`, 100, '<span class="f-pill g">盘完</span>')}
      ${area('🧋', '吧台', `${av('红', 1)} 小红 · 杯盖、果糖、红茶叶 · 正在盘第 1 样`, 8, '<span class="f-pill b">在盘</span>')}
      ${area('📦', '干货架', '没分人 · 生珍珠、黑糖、杯子 · 谁有空谁盘', 0, '<span class="f-pill y">没人盘</span>', '<span class="wbtn sm pri" style="justify-self:start">我来盘这里</span>')}
      <div class="k-hint" style="padding:0 2px">交的时候没盘的位置会提醒；没盘的不改账面。</div>
    </div>
    <div class="rfoot"><span class="wbtn" style="opacity:.5">交上（还有 2 处没盘完）</span></div>`)
  return board('08 · 盘点：带计算的键盘、“没有了”一键、按位置分给几个人同时盘', '左：小红在吧台盘杯盖：三摞、一摞 3 包，直接按“3×3”；空了按“没有了”记 0。现在只能用手机自带键盘一个个数好再填。顶上按位置切换、看每处盘了几样。右：这张盘点表店主按位置分了人：阿明盘冷藏柜、小红盘吧台，干货架没人分，谁有空谁点“我来盘这里”。',
    `<div class="frames">${col(p1, '<b>盘点键盘</b>：＋ × − 和“没有了”')}${col(p2, '<b>按位置分工</b>：几个人同时盘')}</div>`)
}

// ===================== 09 盘点表设置：路线和分人 =====================
S[9] = () => {
  const dr = (e, n, k, lift) => `<div class="f-drag ${lift ? 'lift' : ''}"><span class="hd">⋮⋮</span>${e} <b>${n}</b><span class="sp" style="flex:1"></span><span class="k-hint">${k}</span></div>`
  const locs = `<div class="k-card"><div class="hd"><h3>1. 位置的先后</h3><span class="sp"></span><span class="k-hint">拖动排成你走的路线</span></div><div class="bd">
    ${dr('🧊', '冷藏柜', '2 样')}${dr('🧋', '吧台', '3 样', 1)}${dr('📦', '干货架', '3 样')}
    <div class="k-hint">盘的人手机上照这个顺序一处一处走，不用来回跑。</div></div></div>`
  const it = (e, n, u) => `<div class="f-drag"><span class="hd">⋮⋮</span>${e} ${n}<span class="sp" style="flex:1"></span><span class="k-hint">${u}</span></div>`
  const items = `<div class="k-card"><div class="hd"><h3>2. 每处盘哪几样（照货架上的顺序）</h3><span class="sp"></span><span class="ob sm">${I.plus(12)} 加库存品</span></div><div class="bd">
    <div class="k-grid3" style="gap:10px">
      <div style="display:grid;gap:6px;align-content:start"><b style="font-size:13px">🧊 冷藏柜</b>${it('🥛', '鲜奶', '盒 + ml')}${it('⚫', '熟珍珠', 'g')}</div>
      <div style="display:grid;gap:6px;align-content:start"><b style="font-size:13px">🧋 吧台</b>${it('🥤', '杯盖', '包 + 个')}${it('🍯', '果糖', '盒 + ml')}${it('🫖', '红茶叶', '包 + g')}</div>
      <div style="display:grid;gap:6px;align-content:start"><b style="font-size:13px">📦 干货架</b>${it('⚫', '生珍珠', '袋 + g')}${it('🟤', '黑糖', '袋 + g')}${it('🥤', '杯子 · 大', '包 + 个')}</div></div>
    <div class="k-hint">盘的人在手机上也能拖：“我们货架其实是果糖在前”，拖完问一句“以后都照这个顺序？”，选是就改盘点表。</div></div></div>`
  const who = (e, n, p) => `<div class="k-row"><span class="l">${e} ${n}</span>${p}</div>`
  const people = `<div class="k-card"><div class="hd"><h3>3. 谁来盘</h3></div><div class="bd" style="gap:0">
    ${who('🧊', '冷藏柜', `${av('明', 1)} 阿明 <span class="k-hint">${I.chev}</span>`)}
    ${who('🧋', '吧台', `${av('红', 1)} 小红 <span class="k-hint">${I.chev}</span>`)}
    ${who('📦', '干货架', '<span class="k-hint">谁都可以 ' + I.chev + '</span>')}
    <div class="k-hint" style="padding-top:8px">分了人的位置，别人打开也能盘（请假时有人顶上），只是默认先给分到的人推提醒。</div></div></div>`
  const inner = `${head('盘点', '盘点表：盘什么、按什么顺序走、谁来盘。', '<span class="ob pri">保存</span>')}
    <div class="k-card" style="margin-bottom:12px"><div class="bd"><div class="row" style="gap:16px;font-size:13.5px"><b style="font-size:16px">每天收档：贵的几样</b><span>8 样 · A 类</span><span class="row" style="gap:6px">${sw(1)} 盲盘</span><span class="row" style="gap:6px">${sw(0)} 交了就生效</span><span class="row" style="gap:6px">${I.clock(14)} 每天 21:30 推提醒（挂在每日清单“收档清单”）</span></div></div></div>
    <div class="f-col3">${locs}${items}${people}</div>`
  return board('09 · 盘点表设置：按位置排路线、每处的先后照货架、按位置分人', '后台“盘点 → 改盘点表”多三块：位置的先后（拖动）、每处盘哪几样和先后（照货架上的顺序拖）、每处谁来盘。现在盘点表只能选盘哪些、谁都能盘，顺序按系统排。',
    `<div class="frames">${pc('盘点', inner, 'width:1640px;height:830px')}</div>`)
}

// ===================== 10 半成品：今天该做 =====================
S[10] = () => {
  const p1 = phone(`${sb('wkc', '16:10')}${wkh()}
    <div class="wpb">
      <div class="wsec">${I.box(13)} 库存待办</div>
      <div class="f-line warn"><div class="t">${ic('⚫', 30)}熟珍珠快不够了<span class="sp"></span><span class="f-pill r">该做了</span></div>
        <div class="m">剩约 <b style="color:#1f2328">300 g</b>（账面）· 最近 7 天 16:00–21:00 平均要用 <b style="color:#1f2328">1,800 g</b> · 1 批出 2,000 g</div>
        <div class="row" style="gap:8px"><span class="wbtn sm pri">做好了，记 1 批</span><span class="wbtn sm">做 2 批</span><span class="wbtn sm">已经够了</span></div></div>
      <div class="f-line ok"><div class="t">${ic('🍲', 30)}卤汁<span class="sp"></span><span class="f-ok">${I.check(13)} 够用</span></div><div class="m">剩 3.2 L · 今天预计用 2.1 L</div></div>
      <div class="f-tip">${I.info(14)}<span>“做好了”就是“做了一批”：按配方扣生珍珠 900 g、黑糖 120 g，加熟珍珠 2,000 g。实际做出的不一样再点进去改。</span></div>
    </div>${wt('任务', { 任务: 3 })}`)
  const rows = [['⚫', '熟珍珠', '管库存', '2,000 g / 批', '1,000 g（半批）', '<span class="f-pill g">默认给了</span>'], ['🍲', '卤汁', '管库存', '5 L / 批', '2.5 L', ''], ['🥣', '芋圆', '不管库存', '—', '—', '<span class="k-hint">卖的时候直接扣原料，店员不用点</span>']]
  const doc = `<div class="ocard" style="width:760px;display:grid;gap:10px">
    <div class="row"><h3 style="font-size:17px">半成品的“该做提醒”</h3><span class="sp"></span><span class="k-hint">库存设置 · 半成品</span></div>
    <table class="ot"><tr><th>半成品</th><th>怎么管</th><th>一批出多少</th><th>低于这个就提醒</th><th></th></tr>
      ${rows.map(r => `<tr><td>${nm(r[0], r[1])}</td><td>${r[2]}</td><td>${r[3]}</td><td><b>${r[4]}</b></td><td>${r[5]}</td></tr>`).join('')}</table>
    <div class="k-grid2" style="gap:10px">
      <div class="kp">${I.warn(14)}<span><b>设成“管库存”时</b>，提醒线默认填半批，不用店主自己想。也可以改成“够用几小时”。</span></div>
      <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(14)}<span><b>怎么算“该做”</b>：账面低于提醒线，或者照最近 7 天同一时段的用量，撑不到今天打烊。</span></div></div>
    <div class="k-hint">店里拿不准、员工记不住的，建议选“不管库存”：卖的时候直接按配比扣原料，什么都不用点。</div></div>`
  return board('10 · 半成品：系统提醒“该做了”，点一下就记一批', '左：16:10 熟珍珠剩 300 g，照最近 7 天晚高峰要 1,800 g，工作台“任务”页提醒“该做了”；做好了点“做好了，记 1 批”。现在要靠员工自己记得去“我的 → 库存 → 做了一批”，忘了熟珍珠就成负数或者奶茶被自动停售。右：设成“管库存”时提醒线默认半批。',
    `<div class="frames">${col(p1, '<b>任务页</b>：该做了 → 一键记一批')}${col(doc, '<b>后台</b>：提醒线默认半批')}</div>`)
}

// ===================== 11 退货申请 =====================
S[11] = () => {
  const p1 = phone(`${sb('wht', '11:05')}${rtop('申请退货')}
    <div class="wpb" style="gap:9px">
      <div class="f-tip">${I.info(14)}<span>收了以后才发现有问题的，在这里拍照申请；店主确认了才出库、算钱。当场发现的直接在收货时拒收。</span></div>
      ${fl('哪次收的', 'RK-0012 · 马尼拉乳业 · 今天 10:14 <span class="sp" style="flex:1"></span>' + I.chev)}
      <div class="f-line"><div class="t">${ic('🥛')}鲜奶<span class="sp"></span><span class="k-hint">这次收了 34 盒</span></div>
        <div class="f-g2">${fl('退几盒', '2', { u: '盒', c: 'on' })}${fl('为什么', '漏了 <span class="sp" style="flex:1"></span>' + I.chev)}</div></div>
      <div class="f-line"><div class="t">${I.cam(15)} 照片 <span class="f-pill r" style="margin-left:4px">必拍</span></div><div style="display:flex;gap:8px">${pho('🥛', 'g1', 'width:60px;height:60px')}${pho('📦', 'g2', 'width:60px;height:60px')}</div></div>
      ${fl('说明（可不写）', '<span style="font-weight:500;font-size:13px">箱底两盒漏了，冷藏柜里发现的</span>')}
    </div>
    <div class="rfoot"><span class="wbtn">取消</span><span class="wbtn pri" style="flex:2">交给店主</span></div>`)
  const doc = `<div class="ocard" style="width:780px;display:grid;gap:10px">
    <div class="row"><h3 style="font-size:17px">进货 → 退回供应商</h3><span class="sp"></span><span class="ob sm pri">${I.plus(12)} 退回供应商</span></div>
    <div class="k-card" style="border-color:#f0b37e"><div class="hd" style="background:#fff8ef"><h3>${I.bell(15)} 店员申请 · 等你确认 <span class="navn" style="margin-left:2px">1</span></h3></div><div class="bd">
      <div class="row" style="gap:10px">${pho('🥛', 'g1', 'width:56px;height:56px')}<div style="display:grid;gap:3px;flex:1"><b style="font-size:14.5px">鲜奶 2 盒 · 漏了 · 马尼拉乳业</b><span class="k-hint">${av('明', 1)} 阿明 今天 11:05 · 来自 RK-0012（单价 ₱95）· “箱底两盒漏了，冷藏柜里发现的”</span></div>
        <div style="display:grid;gap:6px"><span class="ob sm pri">确认退回 → TG</span><span class="ob sm">不退，记报损</span><span class="ob sm">驳回</span></div></div>
      <div class="k-hint">确认退回时还能改数量、填“供应商认的金额”（默认 ₱190 = 2 × ₱95）、勾“供应商当场退钱”。不退就转成报损（原因“变质”，照片带过去）。</div></div></div>
    <table class="ot"><tr><th>单号</th><th>时间</th><th>供应商</th><th>东西</th><th class="r">供应商认的金额</th><th>来源</th></tr>
      <tr><td><b style="color:var(--red)">TG-0001</b></td><td>12-12 01:42</td><td>马尼拉乳业</td><td>鲜奶 1 盒 · 坏了</td><td class="r">₱95.00</td><td>店主后台</td></tr></table>
    <div class="k-hint">经理默认可以“确认退回”（新的细分权限），不用把整个“进货”权限给他。</div></div>`
  return board('11 · 退货：店员在手机上申请，店主或经理在后台一键确认', '左：阿明在冷藏柜发现两盒鲜奶漏了：选是哪次收的货、退几盒、原因、拍照，交给店主。现在店员没有入口，只能口头告诉店主，再由有“进货”权限的人在后台从头填一张退回单。右：后台“退回供应商”顶上多一块“店员申请”，确认就生成退回单 TG-，不退可以直接转报损。',
    `<div class="frames">${col(p1, '<b>工作台</b>：选哪次收的 → 退几盒 → 拍照')}${col(doc, '<b>后台</b>：确认退回 / 转报损 / 驳回')}</div>`)
}

// ===================== 12 员工权限 =====================
S[12] = () => {
  const pm = (on, t, d, n) => `<div class="f-perm">${cbx(on)}<span><b>${t}</b>${n ? '<span class="new">新</span>' : ''}</span><span></span><small>${d}</small></div>`
  const inner = `${head('员工', '阿明 · 后厨 · 工作台登录', '<span class="ob pri">保存</span>')}
    ${tabs([['资料'], ['岗位和排班'], ['工作台权限'], ['考勤']], '工作台权限')}
    <div class="k-grid2" style="grid-template-columns:minmax(0,1fr) 420px;align-items:start">
      <div class="k-card"><div class="hd"><h3>📦 库存</h3><span class="sp"></span><span class="k-hint">现在是一个勾“能收货、盘点、报损”，改成按动作分开勾</span></div><div class="bd" style="gap:0">
        ${pm(1, '查库存（只看数量）', '工作台“我的 → 库存”能看到每样还剩多少；看不到任何金额。')}
        ${pm(1, '收货', '按订货单收、没订货单直接收、收调拨。没订货单时要填单价（默认上次的价）。')}
        ${pm(1, '收货时从钱箱付现结货款', '收现结供应商的货时可以记“我从钱箱付了”，要拍收据，进钱箱和交班点钞。每次最多 <b>₱2,000</b>（可改）。', 1)}
        ${pm(1, '报损', '超过店里那条线（₱500）的要经理批了才扣；报的人 10 分钟内可以自己撤。')}
        ${pm(1, '盘点', '照盘点表盘；盲盘时看不到账面。')}
        ${pm(1, '做了一批（半成品）', '只有“管库存”的半成品有。', 1)}
        ${pm(0, '申请退货', '收了以后发现有问题，拍照申请退回供应商，店主或经理确认。', 1)}
      </div></div>
      <div style="display:grid;gap:12px">
        <div class="k-card"><div class="hd"><h3>经理的默认（后台）</h3></div><div class="bd" style="gap:0">
          <div class="k-kv"><span>管库存（批报损、确认盘点、更正）</span><b>有</b></div>
          <div class="k-kv"><span>确认店员的退货申请</span><b style="color:#1f7a35">有（新）</b></div>
          <div class="k-kv"><span>进货（订货、付款、自己开退回单）</span><b>没有</b></div>
          <div class="k-kv"><span>看进价和成本</span><b>没有</b></div></div></div>
        <div class="kp" style="background:#eef4fb;border-color:#cfe0f3;color:#24507a">${I.info(14)}<span>项目还没上线，不搬老数据：旧的那个勾直接换成这七个，演示数据跟着改（后厨阿明勾前六个）。</span></div>
      </div></div>`
  return board('12 · 员工权限：库存按动作分开勾，经理默认能确认退货', '员工页“工作台权限”里的库存一组，从一个勾拆成七个：查库存、收货、收货时从钱箱付现结货款（有上限）、报损、盘点、做了一批、申请退货。现在那个勾下面的说明只写了“查库存、收货、盘点”，漏了报损和做一批。经理默认多一项“确认店员的退货申请”。',
    `<div class="frames">${pc('员工', inner, 'width:1640px;height:830px')}</div>`)
}
