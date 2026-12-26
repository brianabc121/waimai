// 宽图五张：总图、热度、后台三张。

// ================= 第 1 张：总图 =================
function s1() {
  const v = (k, o, n) => `<div class="k">${k}</div><div class="o">${o}</div><div class="a">${I.arrow(22)}</div><div class="n">${n}</div>`
  const vs = `<div class="r-box"><h3><i>1</i>现在和以后差在哪</h3>
    <div class="r-vs"><div class="h k"></div><div class="h o">现在</div><div class="h a"></div><div class="h n">以后</div>
      ${v('内容从哪来', '所选城市 100 公里内的，加上关注的人发的。外地的只有热度过了 100 的少数几条', '三圈：<b>本城永远优先，至少一半</b>；不够的时候用本国和各地的好内容补，页面不会空')}
      ${v('怎么排', '新不新 + 互动多不多 + 离得近不近。同一个城市的人看到的一模一样', '质量 × 喜欢 × 新鲜 × 远近。<b>千人千面</b>：按每个人的兴趣排，爱看火锅的和带孩子的看到的不一样')}
      ${v('点了赞以后', '没有变化，下次打开还是那一页', '<b>边刷边调</b>：行为当场记进兴趣，往下翻 10 条以内就变，还补一两条相似的')}
      ${v('看过的', '还在。每次打开，顶上是同样几条', '看到过 2 次或者点开过的，<b>14 天内不再推</b>')}
      ${v('新发的动态', '没人互动，很快沉下去', '24 小时内<b>保底 50 个人看到</b>，再按大家的反应决定推不推')}
      ${v('热度', '数人头：7 天里多少人点赞评论。门槛固定 100 / 300 / 1000', '互动分 × 质量系数；门槛自动跟着平台长；<b>每走远一步先看那边的人</b>')}
      ${v('读者能做的', '屏蔽、举报', '不感兴趣、为什么推荐这条、看和改自己的兴趣、整个关掉')}</div></div>`
  const rings = `<div class="r-box"><h3><i>2</i>内容分三圈，每条动态有一个“能走多远”</h3>
    <div style="display:grid;grid-template-columns:250px 1fr;gap:14px;align-items:center">
      <div class="r-rings" style="width:250px;height:250px"><div class="c3">各地 · 别的国家</div><div class="c2" style="inset:36px">本国 · 圈外面的</div><div class="c1" style="inset:78px"><span>本城<small>城市圈 100 公里</small></span></div></div>
      <table class="r-trv"><tr><th>能走多远</th><th>是哪些内容</th><th>谁能看到</th></tr>
        <tr><td><b>本地</b></td><td>探店、晒单、商家动态、活动、拼单</td><td>本城；够热才往外走</td></tr>
        <tr><td><b>本地，不出城</b></td><td>求推荐、失物招领、问路问事</td><td>只在本城</td></tr>
        <tr><td><b>本国</b></td><td>签证办事、本国的攻略、集运和网店</td><td>试水合格后，本国感兴趣的人</td></tr>
        <tr><td><b>各地</b></td><td>家常做法、生活分享、通用的经验</td><td>试水合格后，各地读得懂、感兴趣的人</td></tr></table></div>
    <span style="font-size:12.5px;color:#6b7280;line-height:1.6">发布时系统判断（规则 + 审核那一次 AI 调用顺手判断），作者不用选，可以收紧成“只给附近的人看”。拿不准一律算“本地”。</span>
    <div style="border-top:1px dashed #e6d8c4;padding-top:10px;display:grid;gap:8px"><b style="font-size:14px;color:#1f2328;display:flex;align-items:center;gap:12px">同一套规则，两个城市的“推荐”里各占多少 <span class="r-legend"><span><i></i>本城的</span><span><i class="b"></i>外面补的</span></span></b>
      <div class="r-two"><span>Makati<small>7 天 1,860 条新动态</small></span><div class="r-split" style="width:auto"><i style="width:68%"></i><i style="width:32%"></i></div><span class="v">68% · 32%</span>
        <span>达沃<small>7 天 21 条新动态</small></span><div class="r-split" style="width:auto"><i style="width:12%"></i><i style="width:88%"></i></div><span class="v">12% · 88%</span></div>
      <span style="font-size:12.5px;color:#6b7280;line-height:1.6">本城有多少排多少，至少占一半；排完了，后面的位置自动给外面的。不用按城市单独设。</span></div></div>`
  const post = `<div class="r-box"><h3><i>3</i>一条动态发出以后<small>决定它能被多少人、多远的人看到</small></h3>
    <div class="r-flow">
      <div class="r-step"><b><i>1</i>审核，顺手打标签</b><p>现有的 AI 审核那一次调用多返回几样，不多花钱；没开 AI 审核时用规则。</p><div class="r-chips"><span class="g">兴趣标签 1–3 个</span><span class="g">能走多远</span><span class="g">时效</span><span class="g">内容分</span></div></div>
      <div class="r-step"><b><i>2</i>试水：保底 50 人</b><p>24 小时内保证被 <b>50 个人</b>看到，先给本城的人和粉丝。</p><p>“推荐”里每 10 条留 1 条新动态位，本城内容少的城市留 2 条。</p></div>
      <div class="r-step"><b><i>3</i>算热度<small style="font-weight:400;font-size:12px;color:#6b5a4c">每 5 分钟</small></b><div class="r-fx">热度 <em>=</em> 互动分 <em>×</em> 质量系数</div><p>看到的人里互动的比例高，热度就高。只有 120 个人看到的好内容也能上热门（效果图 02）。</p></div>
      <div class="r-step"><b><i>4</i>走多远</b><p>本城的人一直能看到。出城有两条路：</p><div class="r-chips"><span class="k">够热 → 周边 → 全国 → 各地</span><span class="b">内容本身能走远 → 给兴趣对得上的人</span></div><p>每走远一步，先看那边 50 个人的反应，不买账就退回来。</p></div></div></div>`
  const mini = (em, g, t) => `<span style="background:${G[g]}">${em}<small>${t}</small></span>`
  const read = `<div class="r-box"><h3><i>4</i>一个读者打开“推荐”时<small>四步，不到一秒；往下翻的时候边刷边调</small></h3>
    <div class="r-flow f5">
      <div class="r-step"><b><i>1</i>找候选</b><p>九个来源，各取一两百条：</p><div class="r-chips"><span class="k">本城 · 新的</span><span class="k">本城 · 好的</span><span>关注的人和店</span><span>外地热门</span><span class="b">本国 · 能走远的</span><span class="b">各地 · 能走远的</span><span class="g">试水中的新动态</span><span class="g">换换口味</span><span class="g">喜欢这条的人还喜欢</span></div></div>
      <div class="r-step"><b><i>2</i>过滤</b><p>去掉：</p><div class="r-chips"><span>看过的（14 天）</span><span>拉黑的</span><span>点过不感兴趣的</span><span>读不懂的语言</span><span>群专享、审核中的</span></div></div>
      <div class="r-step"><b><i>3</i>打分</b><div class="r-fx">质量 <em>×</em> 喜欢 <em>×</em> 新鲜 <em>×</em> 远近</div><p><b>质量</b>：看到的人里互动的比例　<b>喜欢</b>：按这个人的兴趣档案　<b>新鲜</b>：越新越高　<b>远近</b>：本城 1.5，各地 0.8</p></div>
      <div class="r-step"><b><i>4</i>混排</b><div class="r-chips"><span class="k">本城至少一半</span><span>同一作者不挨着</span><span>同类最多连 2 条</span><span>商家最多一半</span><span class="g">新动态位</span><span class="g">换换口味位</span></div>
        <div class="r-mini">${mini('🍲', 'red', '本城')}${mini('🍢', 'or', '本城')}${mini('🦀', 'bl', '关注')}${mini('🎒', 'gr', '本城')}${mini('🐟', 'or', '热门')}${mini('🥘', 'br', '各地')}</div></div>
      <div class="r-step live"><b><i>5</i>边刷边调</b><p>一次只排 <b>10 条</b>。每翻 10 条，用这一刻的兴趣把没出过的重新排。</p><div class="r-chips"><span class="k">行为当场记进兴趣</span><span class="k">刚赞过的，补 1–2 条相似的</span><span>出过的不重复</span></div><p>效果图 10。</p></div></div></div>`
  return board('一张图看懂：广场的“推荐”以后怎么来',
    '两件事一起改：人少的城市也有东西看（本城优先，不够就用本国和各地的好内容补）；千人千面（按每个人的兴趣排，点了赞往下翻就变）。热度值跟着重做，并进同一套规则。没有总开关，合并就生效。',
    `<div class="r-wide"><div style="display:grid;grid-template-columns:1.12fr 1fr;gap:16px;align-items:stretch">${vs}${rings}</div>${post}${read}
      <div class="f-rules" style="width:auto;margin:0"><div><b>本城永远优先</b>外面的内容是“不够才补”，不来抢本城的位置。读者还能自己选“多看本地”。</div>
        <div><b>先用规则，数据够了再上模型</b>没上线就没有数据可以训练。每个数都看得懂、后台能调，改之前能试算。</div>
        <div><b>读者能管，规则公开</b>不感兴趣、为什么推荐、看和删自己的兴趣、整个关掉。不设健康、宗教这类敏感的标签。</div>
        <div><b>不卖推荐位</b>商家不能花钱买推荐、买热度；刷赞、互刷会被清零。人工推荐的写明“平台推荐”。</div></div></div>`)
}

// ================= 第 2 张：热度值重做 =================
function s2() {
  const nw = '<i class="f-tag rd" style="margin-left:6px">新</i>'
  const tr = (t, n, m, w, v, c = '') => `<tr class="${c}"><td>${t}</td><td class="num">${n}</td><td class="num">${m}</td><td class="num">${w}</td><td class="num"><b>${v}</b></td></tr>`
  const top = `<div class="r-box" style="grid-template-columns:auto 1fr;align-items:center;gap:22px"><div class="r-formula"><span class="res">热度<small>一个整数，谁都看得懂</small></span><em>=</em><span>互动分<small>谁做了什么，加起来</small></span><em>×</em><span>质量系数<small>看到的人里互动的比例，和同类比</small></span></div>
    <div style="font-size:13.5px;color:#3d3530;line-height:1.75"><b style="color:#1f2328">旧算法只数人头</b>：最近 7 天多少人点赞、评论、分享、点开，加起来，过了固定的 100 / 300 / 1000 就多 100 / 300 / 1000 公里。<br><b style="color:#1f2328">新算法多做六件事</b>：多算几种互动 · 越新的越值钱 · 陌生人和外地读者的更算数 · 除以曝光 · 门槛自动跟着平台长 · 每走远一步先看那边的人。</div></div>`
  const calc = `<div class="r-box"><h3><i>1</i>互动分<small>例一：Maria 在 Makati 发的“剁椒鱼头真的绝了”，发出 3 天</small></h3>
    <table class="r-trv"><tr><th>互动</th><th class="num">人数</th><th class="num">折算后</th><th class="num">每人几分</th><th class="num">得分</th></tr>
      ${tr('点开详情', 472, 310, '× 0.2', 62)}${tr('认真看 <small style="display:inline">停 10 秒以上，或视频看过一半</small>' + nw, 260, 180, '× 0.5', 90)}${tr('点赞', 128, 96, '× 1', 96)}${tr('收藏' + nw, 35, 30, '× 2', 60)}
      ${tr('评论 <small style="display:inline">不到 5 个字的只算 1 分</small>', 41, 33, '× 3', 99)}${tr('分享', 18, 15, '× 2', 30)}${tr('看完关注了作者' + nw, 6, 5, '× 4', 20)}${tr('不感兴趣' + nw, 4, 4, '× −2', '−8', 'neg')}
      <tr class="sum"><td colspan="4">互动分</td><td class="num">449</td></tr></table>
    <div style="display:grid;grid-template-columns:1fr 310px;gap:16px;align-items:end">
      <div style="font-size:13px;color:#3d3530;line-height:1.7"><b style="color:#1f2328">“折算后”是什么</b>：每人每种互动只算一次，再乘三个系数。<div class="r-chips" style="margin-top:5px"><span>作者自己、运营号：不算</span><span>新顾客：0.5</span><span class="g">粉丝、群友：0.7</span><span class="g">外地读者：1.2</span><span class="k">越新越值钱：每 48 小时减一半</span></div></div>
      <div><div class="r-decay">${[['刚发生', 1], ['2 天前', .5], ['4 天前', .25], ['6 天前', .125], ['14 天后', 0]].map(([t, v]) => `<span><b>${v ? '× ' + v : '不算'}</b><span class="col"><i style="height:${v * 100}%"></i></span>${t}</span>`).join('')}</div></div></div></div>`
  const q = `<div class="r-box"><h3><i>2</i>质量系数<small>同样被 100 个人看到，互动的人越多越热</small></h3>
    <div style="font-size:13px;color:#3d3530;line-height:1.7">每 100 个看到的人带来多少互动分，和同类动态的平均比：</div>
    ${bars([['小林那条', 49, '达沃 · 120 人看到'], ['Maria 那条', 30, 'Makati · 1,480 人看到'], ['同类平均', 20, '菲律宾 · 顾客的图文 · 最近 30 天']], 62, ' 分 / 100 人', 170)}
    <div style="display:grid;gap:6px"><div class="r-fx" style="font-size:13.5px;justify-content:flex-start;padding:7px 12px">Maria：（449 + 0.20 × 50）÷（1,480 + 50）= 0.30　→　30 ÷ 20 = <em>1.5</em></div>
      <div class="r-fx" style="font-size:13.5px;justify-content:flex-start;padding:7px 12px">小林：（73.6 + 0.20 × 50）÷（120 + 50）= 0.49　→　49 ÷ 20 = 2.46，<em>取上限 2.0</em></div></div>
    <table class="r-trv"><tr><td style="white-space:nowrap"><b>0.5 到 2.0</b></td><td>最低打五折，最高翻一倍</td></tr>
      <tr><td style="white-space:nowrap"><b>先垫 50 个人</b></td><td>算的时候先放进 50 个“平均水平的人”，人少的时候不会乱跳</td></tr>
      <tr><td style="white-space:nowrap"><b>不到 30 人看到</b></td><td>一律 1.0，不奖不罚</td></tr>
      <tr><td style="white-space:nowrap"><b>不感兴趣</b></td><td>最多抵掉正分的 30%，免得组团把别人压下去</td></tr></table></div>`
  const cmp = `<div class="r-box"><h3><i>3</i>旧算法和新算法，算同样两条动态</h3>
    <div class="r-cmp">
      <div class="c"><div class="hd">${cv('🐟', 'or')}<span><b>Maria · Makati（人多的城市）</b><small>发出 3 天 · 1,480 人看到 · 128 个赞、41 条评论</small></span></div>
        <div class="ab"><div class="o"><small>旧算法</small><b>365</b><p>过了 300，多 300 公里。</p></div><i>→</i><div class="n"><small>新算法</small><b>674</b><p>449 × 1.5。现在<b>全国</b>能看到；够了“各地”的门槛，等平台放行。</p></div></div></div>
      <div class="c"><div class="hd">${cv('🍲', 'or')}<span><b>小林 · 达沃（人少的城市）</b><small>发出 1 天 · 只有 120 人看到 · 14 个赞、6 条评论</small></span></div>
        <div class="ab"><div class="o"><small>旧算法</small><b>46</b><p>离 100 差一半多，<b>永远出不了达沃</b>。</p></div><i>→</i><div class="n"><small>新算法</small><b>147</b><p>73.6 × 2.0（看到的人里互动的很多）。到了第 1 档，<b>周边 300 公里</b>能看到。</p></div></div></div></div></div>`
  const who = (u, t) => `<span class="who">${av(u, 22)}<span>${t}</span></span>`
  const lad = `<div class="r-box"><h3><i>4</i>档位：热度够了走多远<small>门槛每天夜里按国家自动算；今天菲律宾是 46 · 118 · 310。也可以改成固定的数，可以加档</small></h3>
    <div class="r-lad">
      <div class="t t0"><b>本城</b><span>城市圈 100 公里。所有动态都在。</span></div>
      <div class="t t1"><b>第 1 档 · 周边<small>圈外再多 300 公里</small></b><span class="r-th">46<small>本国最近 30 天的前 15%，不低于 30</small></span><span>还要至少 <b>10</b> 个人互动过 · 自动</span>${who(U.lin, '小林那条 <b>147</b>：到这一档。热度也过了 118，但只有 19 人互动，先停在这')}</div>
      <div class="t t2"><b>第 2 档 · 全国</b><span class="r-th">118<small>前 5%，不低于 80</small></span><span>还要至少 <b>30</b> 个人互动过 · 自动</span>${who(U.maria, 'Maria 那条 <b>674</b>：现在在这一档')}</div>
      <div class="t t3"><b>第 3 档 · 各地<small>出国，读得懂的语言</small></b><span class="r-th">310<small>前 1%，不低于 200</small></span><span>还要至少 <b>100</b> 个人互动过 · <b>先由平台放行</b></span>${who(U.maria, 'Maria 那条够了，等平台放行')}</div></div></div>`
  const val = `<div class="r-box"><h3><i>5</i>每走远一步，先看那边的人买不买账</h3>
    <div class="r-val"><div><b>到了新一档</b>新范围里的读者开始在“推荐”和“热门”里看到这条动态。</div><i>→</i><div><b>那里满 50 个人看到</b>单独算一次这些新读者的质量系数。</div><i>→</i>
      <div class="yn"><span class="y"><b>不低于 0.5：留下</b>继续按热度升降。</span><span class="n"><b>低于 0.5：退回上一档</b>不再自动升这一档。不算处罚、不通知，社区记录里如实写。</span></div></div>
    <span style="font-size:12.5px;color:#6b7280;line-height:1.6">本地人喜欢的，外地人不一定喜欢。抖音 2025 年公开的说明里也是：流量越高的内容，评估的次数越多、标准越严（方案第 3.6 节）。原有的防刷照旧：涨得太快、互相点赞、诱导互动的先停在原地等平台看；刷出来的清零。</span></div>`
  return board('热度值重做：热度 = 互动分 × 质量系数',
    '还是一个整数，显示的地方不变。算法从“数人头”改成“谁做了什么 × 看到的人里有多少人买账”，小城市的好内容不再吃亏；走多远由自动的门槛决定，每一步都要过那边读者的关。',
    `<div class="r-wide">${top}<div style="display:grid;grid-template-columns:1.25fr 1fr;gap:16px;align-items:stretch">${calc}${q}</div>${cmp}${lad}${val}</div>`)
}

// ================= 第 7 张：后台总览 =================
function s7() {
  const k = (v, t, d, c = 'up') => `<div><b>${v}</b><span>${t}</span><em class="${c}">${d}</em></div>`
  const kpi = `<div class="r-kpi" style="position:relative">${mka(1, 'left:-10px;top:-10px')}${k('12,480', '看“推荐”的人', '↑ 8%')}${k('23.6', '每人平均看几条', '↑ 2.1 条')}${k('14.2%', '点开的比例', '↑ 1.3 个点')}${k('4.8%', '互动的比例', '↑ 0.6 个点')}${k('1,126', '发动态的人', '↑ 12%')}${k('91%', '新动态保底完成', '↓ 2 个点', 'dn')}${k('0.6%', '被点“不感兴趣”', '和上周一样', 'eq')}</div>`
  const src = `<div class="m-box" style="position:relative">${mka(2, 'left:-12px;top:-12px')}<h3>内容从哪来 <small>“推荐”里看到的每 100 条</small></h3>
    ${bars([['本城', 52, '新的和好的'], ['关注的人和店', 12], ['本国 · 能走远的', 9], ['外地热门', 9], ['各地 · 能走远的', 6], ['试水中的新动态', 6], ['喜欢这条的人还喜欢', 4, '含点赞后追推的'], ['换换口味', 2]], 60, '%', 130)}
    <span class="m-hint">关注的、试水的、追推的、换换口味的里面也有本城的；连它们一起算，本城占 59%。</span></div>`
  const fair = `<div class="m-box"><h3>曝光分得匀不匀</h3>
    <div class="f-kpi" style="grid-template-columns:1fr 1fr"><div><b>94%</b><span>发过动态的 1,126 人里，1,058 人的动态有人看到</span></div><div><b>41%</b><span>最热的前 10% 的动态拿走的曝光</span></div></div>
    <span class="m-hint">只有少数人拿到曝光，其他人就不发了。第二个数越低越匀，超过 60% 这里会标黄。</span></div>`
  const st = { ok: '<span class="m-tag ok">充足</span>', am: '<span class="m-tag am">偏少</span>', red: '<span class="m-tag red">很少</span>' }
  const cr = (c, sub, a, b, x, s) => `<tr><td><b style="font-weight:600">${c}</b>${sub ? `<small>${sub}</small>` : ''}</td><td class="num">${a}</td><td class="num">${b}</td><td><span style="display:flex;align-items:center;gap:10px"><span class="r-split" style="width:190px"><i style="width:${x}%"></i><i style="width:${100 - x}%"></i></span><span class="r-fac">${x}% · ${100 - x}%</span></span></td><td>${st[s]}</td></tr>`
  const city = `<div class="m-box" style="position:relative">${mka(3, 'left:-12px;top:-12px')}<h3>每个城市内容够不够 <small>菲律宾 · 最近 7 天</small><span class="r-legend" style="margin-left:auto"><span><i></i>本城的</span><span><i class="b"></i>外面补的</span></span></h3>
    <table class="m-tb"><tr><th>城市</th><th class="num">看“推荐”的人</th><th class="num">新动态</th><th>“推荐”里本城的和外面补的</th><th>状态</th></tr>
      ${cr('Makati', '含 Pasay、Taguig 等 6 个市', '8,420', '1,860', 68, 'ok')}${cr('Cebu', '', '2,130', '312', 55, 'ok')}${cr('Angeles', '', '640', '58', 31, 'am')}${cr('Davao', '', '410', '21', 12, 'red')}${cr('Baguio', '', '280', '14', 9, 'red')}${cr('Iloilo', '', '190', '6', 4, 'red')}</table>
    <span class="m-hint"><b>充足</b>：“推荐”里本城的占一半以上。<b>偏少</b>：不到一半。<b>很少</b>：7 天不到 50 条新动态，这些城市每 10 条留 2 条新动态位。很少的城市可以用运营接口补内容，或者把城市半径调大。</span></div>`
  const th = `<div class="m-box" style="position:relative">${mka(4, 'left:-12px;top:-12px')}<h3>今天的档位门槛 <small>每天夜里自动算；一天最多变 20%</small></h3>
    <table class="m-tb"><tr><th>国家</th><th class="num">第 1 档 · 周边</th><th class="num">第 2 档 · 全国</th><th class="num">第 3 档 · 各地</th><th>按什么算的</th></tr>
      <tr><td>菲律宾</td><td class="num"><b>46</b></td><td class="num"><b>118</b></td><td class="num"><b>310</b></td><td>本国最近 30 天的 3,940 条动态</td></tr>
      <tr><td>马来西亚</td><td class="num"><b>41</b></td><td class="num"><b>105</b></td><td class="num"><b>268</b></td><td>本国最近 30 天的 1,210 条动态</td></tr>
      <tr><td>新加坡</td><td class="num"><b>44</b></td><td class="num"><b>112</b></td><td class="num"><b>296</b></td><td>本国不到 200 条，用全平台的</td></tr>
      <tr><td>泰国</td><td class="num"><b>44</b></td><td class="num"><b>112</b></td><td class="num"><b>296</b></td><td>本国不到 200 条，用全平台的</td></tr></table></div>`
  return board('平台后台：社区管理 → 推荐和热度 → 总览',
    '原来的“热度和跨地区”改名并扩成七个标签。总览回答三个问题：推荐有没有用、哪些城市内容不够、曝光是不是只给了少数人。',
    desk(1840, 870, 0, '菲律宾 · 最近 7 天，和上一个 7 天比', `${kpi}<div style="display:grid;grid-template-columns:470px minmax(0,1fr);gap:14px;flex:1;min-height:0;align-items:start"><div style="display:grid;gap:14px">${src}${fair}</div><div style="display:grid;gap:14px">${city}${th}</div></div>`) +
    notes(['<b>效果数字</b>：看的人、每人看几条、点开和互动的比例、发动态的人、新动态保底完成的比例、被点“不感兴趣”的比例，每个和上一个 7 天比（方案第 12.1、17 节）。',
      '<b>内容从哪来</b>：各个来源各占多少。本城的占比掉得厉害，或者某个来源占得太多，在这里先看到。',
      '<b>每个城市的体检表</b>：问题一在哪些城市最严重，一眼能看到。达沃、碧瑶的“推荐”九成靠外面的内容补，没有这一套的话那里只有十几条。',
      '<b>档位门槛</b>：自动算出来的，跟着平台长。动态不到 200 条的国家用全平台的；也可以在“热度规则”里改成固定的数（RC21、RC22）。'], 'max-width:1400px'))
}

// ================= 第 8 张：规则和试算 =================
function s8() {
  const f = (t, v, u = '', w = 62) => `<span class="r-f"><small>${t}</small>${inp(v, u, w)}</span>`
  const heat = `<div class="m-box" style="position:relative">${mka(1, 'left:-12px;top:-12px')}<h3>热度规则 <small>保存以后下一次计算生效，每次修改留记录</small><span class="r"><span class="btn">热度试算</span><span class="btn pri">保存</span></span></h3>
    <div class="r-sec">每种互动每人几分</div>
    <div class="r-fs">${f('点开详情', '0.2')}${f('认真看', '0.5')}${f('点赞', '1')}${f('收藏', '2')}${f('评论', '3')}${f('分享', '2')}${f('看完关注作者', '4')}${f('不感兴趣', '−2')}${f('举报', '−10')}</div>
    <div class="r-sec">谁的更算数，越新越值钱</div>
    <div class="r-fs">${f('新顾客', '0.5')}${f('粉丝和群友', '0.7')}${f('外地读者', '1.2')}${f('每过多久减一半', '48', '小时', 92)}${f('最多算多久', '14', '天', 76)}</div>
    <div class="r-sec">质量系数</div>
    <div class="r-fs">${f('最低', '0.5')}${f('最高', '2.0')}${f('先垫多少人', '50', '人', 76)}${f('满多少人才算', '30', '人', 76)}${f('不感兴趣最多抵', '30', '%', 76)}</div>
    <div class="r-sec">档位表</div>
    <table class="m-tb"><tr><th>档</th><th>范围</th><th>门槛</th><th>不低于</th><th>互动人数</th><th>怎么放</th></tr>
      <tr><td>1</td><td>周边：多 ${inp('300', '公里', 96)}</td><td>自动 · 前 ${inp('15', '%', 64)}</td><td>${inp('30', '', 56)}</td><td>${inp('10', '人', 68)}</td><td>自动</td></tr>
      <tr><td>2</td><td>全国</td><td>自动 · 前 ${inp('5', '%', 64)}</td><td>${inp('80', '', 56)}</td><td>${inp('30', '人', 68)}</td><td>自动</td></tr>
      <tr><td>3</td><td>各地</td><td>自动 · 前 ${inp('1', '%', 64)}</td><td>${inp('200', '', 56)}</td><td>${inp('100', '人', 68)}</td><td><span class="m-tag am">先由平台放行</span></td></tr></table>
    <span class="m-hint">门槛可以改成固定的数；范围可以改成“多 N 公里”；最多 6 档。<b style="color:#a02c20">+ 加一档</b></span>
    <div class="r-sec">试水，和每走远一步的验证</div>
    <div class="r-fs">${f('新动态保底', '50', '人', 76)}${f('多久以内', '24', '小时', 92)}${f('到新一档先看', '50', '人', 76)}${f('质量系数低于多少退回', '0.5')}</div></div>`
  const reco = `<div class="m-box" style="position:relative">${mka(2, 'left:-12px;top:-12px')}<h3>推荐规则 <small>推荐分 = 质量 × 喜欢 × 新鲜 × 远近</small><span class="r"><span class="btn">推荐试算</span><span class="btn pri">保存</span></span></h3>
    <div class="r-sec">质量</div>
    <div class="r-fs">${f('新动态最低', '0.6')}${f('新动态最高', '1.4')}${f('第 1 档 ×', '1.1')}${f('第 2 档 ×', '1.2')}${f('第 3 档 ×', '1.3')}</div>
    <div class="r-sec">喜欢</div>
    <div class="r-fs">${f('起步', '0.6')}${f('兴趣最多加', '1.6')}${f('关注的作者 +', '0.5')}${f('互动过、点过单 +', '0.3')}${f('喜欢的形式 +', '0.2')}${f('少看这类 ×', '0.3')}</div>
    <div class="r-sec">千人千面：兴趣怎么算对得上，边刷边调</div>
    <div class="r-fs">${f('兴趣标签占', '50', '%', 76)}${f('关键词占', '30', '%', 76)}${f('口味相近的人占', '20', '%', 76)}${f('长期占', '40', '%', 76)}${f('最近占', '40', '%', 76)}${f('此刻占', '20', '%', 76)}${f('每批排', '10', '条', 76)}${f('点赞后每批最多追', '2', '条', 76)}${f('同一条最多带出', '6', '条', 76)}</div>
    <div class="r-sec">新鲜：每过多久减一半</div>
    <div class="r-fs">${f('很快过期的', '12', '小时', 92)}${f('一般的', '48', '小时', 92)}${f('一直有用的', '7', '天', 76)}</div>
    <div class="r-sec">远近</div>
    <div class="r-fs">${f('本城', '1.5')}${f('周边', '1.2')}${f('本国', '1.0')}${f('各地', '0.8')}${f('5 公里内再 ×', '1.1')}</div>
    <div class="r-sec">混排</div>
    <div class="r-fs">${f('每 6 条本城至少', '3', '条', 76)}${f('同一作者一页最多', '2', '条', 76)}${f('同类最多连着', '2', '条', 76)}${f('每 6 条商家最多', '3', '条', 76)}${f('每 6 条关注的最多', '2', '条', 76)}${f('每 6 条外地热门最多', '2', '条', 76)}${f('每 10 条新动态位', '1', '条', 76)}${f('每 10 条换换口味位', '1', '条', 76)}</div>
    <div class="r-sec">看过的不再推，跨国</div>
    <div class="r-fs">${f('看到几次以后', '2', '次', 76)}${f('多少天内不再推', '14', '天', 76)}<span class="r-f" style="flex-direction:row;align-items:center;gap:8px;align-self:end;height:30px">${sw(true)}<span style="font-size:13px;color:#2f1810">能走远的内容和最高档的热门可以出国</span></span></div></div>`
  const src = (t, k = '') => `<span class="r-src ${k}">${t}</span>`
  const chg = (t, k) => `<span class="r-chg ${k}">${t}</span>`
  const o = (i, t, by, v) => `<tr><td>${i}</td><td>${t}<small>${by}</small></td><td class="num">${v}</td></tr>`
  const nrow = (i, t, by, s, q, l, fr, d, v, c) => `<tr><td>${i}</td><td>${t}<small>${by}</small></td><td>${s}</td><td class="num">${q}</td><td class="num">${l}</td><td class="num">${fr}</td><td class="num">${d}</td><td class="num"><b>${v}</b></td><td>${c}</td></tr>`
  const tryit = `<div class="m-box" style="position:relative">${mka(3, 'left:-12px;top:-12px')}<h3>推荐试算 <small>不保存，只看第一页会变成什么样</small>
      <span class="r" style="align-items:center;font-weight:400;font-size:13px;color:var(--muted)">城市 <span class="m-in" style="height:30px">Makati <span class="dd">${I.dn(13)}</span></span> 读者 <span class="m-in" style="height:30px">选兴趣标签 <span class="dd">${I.dn(13)}</span></span> ${rtag('火锅烧烤 ' + il(I.x(11)), 'sm on')}${rtag('探店 ' + il(I.x(11)), 'sm on')}<span class="btn pri">重新算</span></span></h3>
    <div style="display:grid;grid-template-columns:400px minmax(0,1fr);gap:16px;align-items:start">
      <div><div class="r-sec" style="margin:0 0 6px">读者现在看到的（旧排法，同一个城市人人一样）</div>
        <table class="m-tb"><tr><th>#</th><th>动态</th><th class="num">旧的分</th></tr>
          ${o(1, 'Makati 哪家国际幼儿园还有名额？', '吴先生 · 2 小时前 · 2.4 公里', 175)}${o(2, 'Poblacion 新开的重庆火锅', 'Ken · 6 小时前 · 6 公里', 173)}${o(3, '周六烤串买十送二', '老街烧烤 · 3 小时前 · 3.4 公里', 166)}
          ${o(4, '马卡蒂附近哪家奶茶不太甜？求推荐', '小雨 · 30 分钟前 · 0.6 公里', 161)}${o(5, '宿务这家海鲜大排档', '阿May · 20 小时前 · 关注的人，混进来的', '—')}${o(6, 'BGC 这家烤肉自助 599', '小周 · 1 小时前 · 4 公里', 137)}</table></div>
      <div><div class="r-sec" style="margin:0 0 6px">新排法（按上面的参数）· 常看 火锅烧烤、探店 的读者</div>
        <table class="m-tb"><tr><th>#</th><th>动态</th><th>来源</th><th class="num">质量</th><th class="num">喜欢</th><th class="num">新鲜</th><th class="num">远近</th><th class="num">推荐分</th><th>和旧的比</th></tr>
          ${nrow(1, 'Poblacion 新开的重庆火锅', 'Ken · 火锅烧烤、探店', src('本城 · 好的', 'loc'), '1.40', '1.88', '0.92', '1.5', '3.62', chg('↑ 1', 'up'))}
          ${nrow(2, '周六烤串买十送二', '老街烧烤 · 夜宵小吃、优惠', src('本城 · 新的', 'loc'), '1.10', '2.02', '0.84', '1.65', '3.08', chg('↑ 1', 'up'))}
          ${nrow(3, 'BGC 这家烤肉自助 599', '小周 · 火锅烧烤 · 才 12 个人看到', src('新动态位', 'new'), '1.00', '1.40', '0.99', '1.65', '2.28', chg('↑ 3', 'up'))}
          ${nrow(4, '宿务这家海鲜大排档', '阿May · 探店 · 来自 宿务', src('关注的', 'fo'), '1.20', '1.74', '0.75', '1.0', '1.56', chg('↑ 1', 'up'))}
          ${nrow(5, '剁椒鱼头真的绝了', 'Maria · 探店、家乡菜 · 热门 674', src('本城 · 好的', 'loc'), '1.80', '1.40', '0.35', '1.65', '1.47', chg('新进第一页', 'nw'))}
          ${nrow(6, '带娃去 Tagaytay 一日游', '陈太太 · 周末去哪、育儿上学', src('换换口味位', 'var'), '1.50', '0.60', '0.50', '1.65', '0.74', chg('新进第一页', 'nw'))}</table>
        <span class="m-hint" style="display:block;margin-top:6px">掉出第一页：幼儿园名额那条（这位读者的“喜欢”只有 0.60，推荐分 1.15，排第 7）；奶茶求推荐那条（0.89，排第 8）。换一个常看“育儿上学”的读者再算，幼儿园那条排第 1。</span></div></div></div>`
  return board('平台后台：热度规则、推荐规则、试算',
    '每个数都看得懂、能改；改之前先试算，看同一个读者的第一页会变成什么样。（三个标签画在一张图上。没有总开关：规则保存就生效，想先看效果用试算。）',
    desk(1840, 1445, [1, 2, 3], '菲律宾 · 规则存在平台设置里，可以按国家单独设', `<div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;align-items:stretch;flex:none">${heat}${reco}</div>${tryit}`) +
    notes(['<b>热度规则</b>：每种互动的分数、三个折算系数、质量系数的上下限、档位表（门槛自动还是固定、范围、要多少人互动、怎么放）、试水的人数、每走远一步的验证（方案第 7 节）。',
      '<b>推荐规则</b>：四个因子里的每个数、千人千面的几个比例（兴趣看哪几层、三本账各占多少、每批排几条、点赞后追几条）、混排的各种上限和位、看过不再推的次数和天数、跨国的开关（方案第 8.2–8.4、9.3 节）。',
      '<b>推荐试算</b>：选一个城市和一种读者（没有兴趣的新人、选几个兴趣标签、一个真实的账号），左边是现在的第一页，右边是按没保存的参数排出来的，每条写来源和四个因子（方案第 12.3 节）。图里的例子：旧排法把幼儿园名额排在第 1，爱看火锅的读者看到的也一样；新排法里火锅和烧烤排前面，试水的新动态拿到第 3 位，最后一位留给“换换口味”。'], 'max-width:1420px;grid-template-columns:1fr 1fr 1.5fr'))
}

// ================= 第 9 张：查一查 =================
function s9() {
  const src = (t, k = '') => `<span class="r-src ${k}">${t}</span>`
  const row = (i, t, by, s, q, l, fr, d, v, why) => `<tr><td>${i}</td><td>${t}<small>${by}</small></td><td>${s}</td><td class="num">${q}</td><td class="num">${l}</td><td class="num">${fr}</td><td class="num">${d}</td><td class="num"><b>${v}</b></td><td>${why}</td></tr>`
  const reader = `<div class="m-box" style="position:relative">${mka(1, 'left:-12px;top:-12px')}<h3>查一个读者 <span class="m-in w3 ph" style="height:30px;font-weight:400">${I.search(14)}昵称、手机号或编号</span><span class="r"><span class="m-hint" style="font-weight:400">${il(I.lock(12))} 查看会记进管理员操作记录</span></span></h3>
    <div style="display:flex;gap:10px;align-items:center">${av(U.jie, 40)}<span style="display:grid"><b style="font-size:15px;color:#2f1810;display:flex;gap:6px;align-items:center">阿杰 ${lv(U.jie)}</b><small style="color:var(--muted);font-size:12.5px">所选城市 Makati · 按兴趣推荐：开 · 本地和各地：均衡 · 用点单记录：开</small></span></div>
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:18px;align-items:start">
      <div><div class="r-sec" style="margin-bottom:8px">兴趣标签（长期那本账的分，每 30 天减一半）</div>${bars([['火锅烧烤', 32], ['探店', 27], ['夜宵小吃', 14], ['奶茶咖啡甜品', 9], ['家乡菜', 6]], 36, ' 分', 96)}
        <div style="font-size:12.5px;color:#5b4638;line-height:1.7;margin-top:8px"><b style="color:#2f1810">常看的关键词</b>　重庆火锅 22 · 烤串 17 · 毛肚 11 · Poblacion 9 · BGC 8<br><b style="color:#2f1810">最近 3 天</b>　火锅烧烤 12 · 探店 7　<b style="color:#2f1810;margin-left:8px">这一次打开</b>　还没有互动</div></div>
      <div style="display:grid;gap:8px"><div class="r-sec">亲近的作者和店</div>
        <div style="display:grid;gap:6px;font-size:13px;color:#2f1810"><span style="display:flex;gap:8px;align-items:center">${av(U.bbq, 24)}老街烧烤<small style="color:var(--muted)">点过 3 次单</small></span><span style="display:flex;gap:8px;align-items:center">${av(U.may, 24)}阿May<small style="color:var(--muted)">关注的</small></span><span style="display:flex;gap:8px;align-items:center">${av(U.maria, 24)}Maria 爱吃辣<small style="color:var(--muted)">赞过 4 次</small></span></div>
        <div class="r-sec">最近点的“不感兴趣”</div><span style="font-size:13px;color:#2f1810">12 月 24 日 · 不看这位作者：小K探店</span></div></div>
    <div class="r-sec">他现在打开“推荐”的第一页</div>
    <table class="m-tb"><tr><th>#</th><th>动态</th><th>来源</th><th class="num">质量</th><th class="num">喜欢</th><th class="num">新鲜</th><th class="num">远近</th><th class="num">推荐分</th><th>为什么在这</th></tr>
      ${row(1, 'Poblacion 新开的重庆火锅', 'Ken · 火锅烧烤、探店', src('本城 · 好的', 'loc'), '1.40', '1.88', '0.92', '1.5', '3.62', '兴趣对得上 0.8')}
      ${row(2, '周六烤串买十送二', '老街烧烤 · 夜宵小吃、优惠', src('本城 · 新的', 'loc'), '1.10', '2.02', '0.84', '1.65', '3.08', '点过单的店 +0.3')}
      ${row(3, 'BGC 这家烤肉自助 599', '小周 · 火锅烧烤', src('新动态位', 'new'), '1.00', '1.40', '0.99', '1.65', '2.28', '试水中，已有 12 人看到')}
      ${row(4, '宿务这家海鲜大排档', '阿May · 探店 · 来自 宿务', src('关注的', 'fo'), '1.20', '1.74', '0.75', '1.0', '1.56', '关注的作者 +0.5')}
      ${row(5, '剁椒鱼头真的绝了', 'Maria · 探店、家乡菜', src('本城 · 好的', 'loc'), '1.80', '1.40', '0.35', '1.65', '1.47', '第 2 档，质量 × 1.2；发了 3 天')}
      ${row(6, '带娃去 Tagaytay 一日游', '陈太太 · 周末去哪、育儿上学', src('换换口味位', 'var'), '1.50', '0.60', '0.50', '1.65', '0.74', '每 10 条 1 条兴趣之外的')}</table></div>`
  const tg = (t, k = 'gr') => `<span class="m-tag ${k}">${t}</span>`
  const post = `<div class="m-box" style="position:relative">${mka(2, 'left:-12px;top:-12px')}<h3>查一条动态 <span class="m-in w3 ph" style="height:30px;font-weight:400">${I.search(14)}动态编号或链接</span></h3>
    <div style="display:flex;gap:10px;align-items:center">${cv('🍲', 'or', 'width:52px;height:52px;border-radius:10px;font-size:28px;flex:none')}<span style="display:grid"><b style="font-size:15px;color:#2f1810">这家潮汕砂锅粥，半夜也开</b><small style="color:var(--muted);font-size:12.5px">小林 · Davao · 昨天 19:10 · 标了店铺：潮汕砂锅粥</small></span></div>
    <div class="r-kv" style="font-size:13px;gap:8px 14px;align-items:center">
      <span>兴趣标签</span><span style="display:flex;gap:6px;align-items:center;flex-wrap:wrap">${rtag('夜宵小吃 0.6', 'sm')}${rtag('探店 0.4', 'sm')}${tg('AI 定的', 'bl')}</span>
      <span>能走多远</span><span style="display:flex;gap:6px;align-items:center"><b>本地</b>${tg('规则定的：标了店铺的晒单')}</span>
      <span>时效</span><span style="display:flex;gap:6px;align-items:center"><b>一般</b>每 48 小时减一半${tg('AI 定的', 'bl')}</span>
      <span>内容分</span><span style="display:flex;gap:6px;align-items:center"><b>72</b>${tg('AI 定的', 'bl')}</span>
      <span>试水</span><span>已完成：50 个人看到用了 5 小时</span>
      <span>热度</span><span><b>147</b> = 互动分 73.6 × 质量系数 2.0 · 19 人互动过 · ${tg('第 1 档 · 周边', 'gd')}</span></div>
    <div class="r-sec">各个范围的读者</div>
    <table class="m-tb"><tr><th>范围</th><th class="num">看到的人</th><th class="num">质量系数</th><th></th></tr>
      <tr><td>本城（达沃）</td><td class="num">102</td><td class="num"><b>2.0</b></td><td>到了上限</td></tr>
      <tr><td>周边 300 公里</td><td class="num">18</td><td class="num">—</td><td>满 50 人时算一次，低于 0.5 退回本城</td></tr>
      <tr><td>全国</td><td class="num">—</td><td class="num">—</td><td>热度够了（门槛 118），还差 11 个人互动</td></tr>
      <tr><td>各地</td><td class="num">—</td><td class="num">—</td><td>没到（门槛 310）</td></tr></table>
    <div class="r-sec">推荐给了什么兴趣的人</div>
    ${bars([['常看 夜宵小吃的', 41], ['常看 探店的', 33], ['没有兴趣记录的', 26]], 50, '%', 130)}
    <div style="display:flex;gap:8px;flex-wrap:wrap"><span class="btn">改标签</span><span class="btn">改能走多远</span><span class="btn">改时效</span><span class="btn">不进推荐</span><span class="btn pri">手动推远</span></div></div>`
  return board('平台后台：推荐和热度 → 查一查',
    '有人问“为什么我看到这个”“为什么我的动态没人看”，在这里能查到原因。查一个读者：他的兴趣和现在的第一页；查一条动态：它的标签、走到哪了、给了谁。',
    desk(1840, 850, 5, '菲律宾', `<div style="display:grid;grid-template-columns:minmax(0,1.22fr) minmax(0,1fr);gap:14px;flex:1;min-height:0;align-items:start">${reader}${post}</div>`) +
    notes(['<b>查一个读者</b>：兴趣标签和关键词的分数（长期、最近、这一次打开三本账）、亲近的作者和店、他的设置、最近点的“不感兴趣”；他现在打开“推荐”的第一页，每条写来源、四个因子和为什么在这个位置。这是在看一个人的喜好，每次查看都留痕（方案第 12.5 节）。',
      '<b>查一条动态</b>：标签、能走多远、时效、内容分各是规则定的、AI 定的还是平台改的；试水和热度；每个范围多少人看到、那里的读者买不买账；推荐给了什么兴趣的人。可以改标签、改范围、不进推荐、手动推远（RC7、RC40）。'], 'max-width:1420px'))
}
