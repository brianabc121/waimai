// 手机版五张：三个人的“推荐”、读者能管的、附近和热门和详情、发的人看到的、边刷边调。

// 几条在各张图里反复出现的动态（数字和方案第 7.2、8.3 节的例子一致）
const C = {
  hotpot: (o = {}) => rcard(U.ken, { em: '🍲', g: 'red', h: 118, t: 'Poblacion 新开的重庆火锅，毛肚七上八下刚刚好', loc: 'Makati · 6 公里', n: 64, ...o }),
  fish: (o = {}) => rcard(U.maria, { em: '🐟', g: 'or', h: 112, t: '剁椒鱼头真的绝了！辣得很香，鱼肉超嫩', loc: 'Makati · 2 公里', hot: 674, n: 128, ...o }),
  may: (o = {}) => rcard(U.may, { fo: 1, em: '🦀', g: 'bl', h: 104, t: '宿务这家海鲜大排档，螃蟹按斤卖', loc: '来自 宿务 · 572 公里', far: 1, n: 37, ...o }),
  buffet: (o = {}) => rcard(U.zhou, { em: '🥩', g: 'br', h: 100, t: 'BGC 这家烤肉自助 599，肉很新鲜', loc: 'BGC · 4 公里', n: 2, ...o }),
  bbq: (o = {}) => rcard(U.bbq, { em: '🍢', g: 'or', h: 96, t: '周六烤串买十送二，晚上 9 点前', loc: 'Makati · 3.4 公里', why: '你点过这家店', wk: 'shop', n: 18, ...o }),
  trip: (o = {}) => rcard(U.chen, { em: '⛰️', g: 'gr', h: 96, t: '带娃去 Tagaytay 一日游，路线和停车', loc: 'Makati · 2.4 公里', why: '换换口味', wk: 'new', n: 45, ...o }),
  school: (o = {}) => rcard(U.wu, { em: '🎒', g: 'bl', h: 104, t: 'Makati 哪家国际幼儿园还有名额？附学费对比', loc: 'Makati · 2.4 公里', n: 21, ...o }),
  pork: (o = {}) => rcard(U.sg, { em: '🥘', g: 'br', h: 118, t: '红烧肉不放一滴水的做法，新手也不会翻车', loc: '来自 新加坡', far: 1, why: '你常看 家常做法', n: 312, ...o }),
  enrol: (o = {}) => rcard(U.amy, { t: '菲律宾小学入学要哪些材料？我整理了一张清单', loc: '来自 宿务 · 572 公里', far: 1, why: '你常看 育儿上学', n: 58, ...o }),
  tea: (o = {}) => rcard(U.cha, { em: '🧋', g: 'cr', h: 92, t: '新品桂花乌龙，第二杯半价到周日', loc: 'Makati · 0.9 公里', n: 26, ...o }),
  visa: (o = {}) => rcard(U.amy, { t: '9G 工签续签新流程，自己办了一遍的记录', loc: '来自 宿务', far: 1, n: 96, ...o }),
}

// ================= 第 3 张：三个人的“推荐” =================
function s3() {
  const a = `${rtop('Makati')}${col(`${rseg(0, rset())}${rtopics()}${wf(
    C.hotpot({ why: '你常看 火锅烧烤', h: 100 }) + C.buffet({ h: 88, mk: mka(1, 'left:-9px;top:-9px') }) + C.fish(),
    C.bbq({ h: 84 }) + C.may({ h: 90 }) + C.trip({ em: '' }))}`)}${tabbar(1)}`
  const b = `${rtop('Makati')}${col(`${rseg(0, rset())}${rtopics()}${wf(
    C.school({ why: '你常看 育儿上学', h: 92 }) + C.pork({ h: 100, mk: mka(2, 'right:-7px;top:-9px;left:auto') }) + C.hotpot({ h: 80 }),
    C.enrol() + C.fish() + C.tea())}`)}${tabbar(1)}`
  const c = `${rtop('Davao')}${col(`${rseg(0, rset())}${wf(
    rcard(U.dv1, { em: '🥬', g: 'gr', h: 86, t: '达沃哪里能买到豆腐和韭菜？', loc: 'Davao · 3 公里', n: 6 }),
    rcard(U.dv2, { t: '周日下午羽毛球，华人场还差两位', loc: 'Davao · 5 公里', n: 4 }) + rcard(U.zhou2, { t: '今晚砂锅粥开到凌晨 2 点', loc: 'Davao · 1.8 公里', n: 9 }), 'padding-bottom:6px')}
    <div class="r-bridge" style="position:relative">${mka(3, 'left:-8px;top:-10px')}<p><b>达沃附近的新动态都看过了</b>，下面是菲律宾和各地华人的精选。</p><div class="bt"><span class="pri">${I.pen(13)}发一条动态</span><span>${I.share(13)}邀请朋友来达沃广场</span></div></div>
    ${wf(C.fish({ far: 1, loc: '来自 Makati · 960 公里', h: 96 }) + C.visa(),
    C.pork({ why: '', h: 96 }) + rcard(U.may, { em: '🤿', g: 'tl', h: 84, t: '薄荷岛三天两晚怎么玩不踩坑', loc: '来自 宿务', far: 1, n: 143 }), 'padding-top:6px')}`)}${tabbar(1)}`
  return board('手机版“推荐”：同一个城市的人看到的不一样，人少的城市也有东西看',
    '标签页变成 推荐 · 附近 · 热门。“推荐”里本城的内容至少占一半，剩下的位置给关注的人、外地热门和兴趣对得上的外面的内容；每张卡片最多带一句为什么推荐，外面来的一定写来处。',
    `<div class="f-row3">${phone(a, `${reader(U.jie, '阿杰 · 住 Makati', '常看 火锅烧烤、探店、夜宵小吃')}<span><b>① 爱吃火锅的阿杰</b>：前面是本城的火锅和烧烤；点过单的店带“你点过这家店”；${il(mk(1))}是试水中的新动态，卡片上不写；每 10 条有 1 条“换换口味”（RC29、RC62、RC63、RC67）。</span>`)}
      ${phone(b, `${reader(U.chen, '陈太太 · 也住 Makati', '常看 家常做法、育儿上学')}<span><b>② 带孩子的陈太太</b>：同一个城市，第一页不一样。${il(mk(2))}新加坡的红烧肉做法排在本城的火锅探店前面（方案第 8.3 节算的那个例子）；本城内容仍然占一半以上（RC10）。</span>`)}
      ${phone(c, `${reader(U.lin, '小林 · 刚到达沃，还没有兴趣记录', '达沃最近 7 天只有 21 条新动态')}<span><b>③ 人少的城市</b>：本城的 3 条排最前面；${il(mk(3))}看完了插一张过渡卡，后面接菲律宾和各地的精选，页面不会空。两个按钮：发一条、邀请朋友（没有奖励）（RC11、RC14）。</span>`)}</div>`)
}
// ================= 第 4 张：读者能管的 =================
const dimFeed = (city = 'Makati') => `${rtop(city)}${col(`${rseg(0, rset())}${rtopics()}${wf(C.school({ h: 92 }) + C.pork({ h: 100 }), C.enrol() + C.fish() + C.tea())}`)}${tabbar(1)}`
function s4() {
  const pick = ['探店', '家常做法', '奶茶咖啡甜品', '火锅烧烤', '超市好物', '优惠', '签证办事', '租房安家', '找工作', '育儿上学', '周末去哪', '旅行']
  const on = [1, 6, 9]
  const a = `${dimFeed()}<div class="r-mask"></div><div class="r-sheet"><h4>选几个你感兴趣的<small>推荐会更合你口味。以后可以在“我的 → 隐私设置 → 推荐设置”里改。</small></h4>
    <div class="tags">${pick.map((t, i) => rtag((on.includes(i) ? il(I.check(13)).replace('<svg', '<svg style="color:#a02c20"') : '') + t, on.includes(i) ? 'on' : '')).join('')}</div>
    <div style="display:grid;grid-template-columns:1fr 2fr;gap:10px;margin-top:4px"><span class="cbtn" style="border-color:#d9c9b4;color:#7b6657;font-weight:600">跳过</span><span class="cbtn pri">选好了（3）</span></div></div>`
  const gone = `<div class="f-card txt" style="background:#f4ece0;box-shadow:none;border:1px dashed #d9c9b4"><div class="tt" style="font-size:12.5px;font-weight:400;color:#6b5a4c;padding:12px 10px 4px">好的，会少推荐「火锅烧烤」这类内容</div><div style="padding:0 10px 11px;font-size:12.5px;color:#a02c20;font-weight:800">撤销</div></div>`
  const b = `${rtop('Makati')}${col(`${rseg(0, rset())}${rtopics()}${wf(`<div class="r-wrap">${mka(1, 'left:-8px;top:-9px')}${gone}</div>` + C.pork({ h: 100, hl: 1 }) + C.school({ h: 80 }), C.enrol() + C.fish() + C.tea())}
    <div class="f-menu" style="left:118px;top:236px;width:226px">${mka(2, 'left:-10px;top:-10px')}
      <span style="font-weight:800">${I.off(16)}不感兴趣</span>
      <span style="padding-left:38px;border-top:0;padding-top:4px">这条</span>
      <span style="padding-left:38px">不看这位作者</span>
      <span style="padding-left:38px">少看「家常做法」这类内容</span>
      <span>${I.info(16)}为什么推荐这条<span style="margin-left:auto;color:#b3a291;display:inline-flex">${I.chev(13)}</span></span>
      <span>${I.flag(16)}举报</span><span class="bad">${I.x(15)}屏蔽这位用户</span></div>`)}${tabbar(1)}`
  const c = `${dimFeed()}<div class="r-mask"></div><div class="r-sheet"><h4>为什么推荐这条<small>红烧肉不放一滴水的做法 · 慧姐的厨房 · 来自 新加坡</small></h4>
    <ul><li><i>1</i><span>你常看「家常做法」<small>最近 30 天你点开、收藏过 9 条这类动态</small></span></li>
      <li><i>2</i><span>这条在新加坡很受欢迎<small>看到的人里互动的比平均多 60%</small></span></li>
      <li><i>3</i><span>做法这类内容哪里的人都能看<small>先在当地试过，大家喜欢才给更远的人</small></span></li></ul>
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:2px"><span class="cbtn" style="height:38px;font-size:13.5px">少看这类内容</span><span class="cbtn" style="height:38px;font-size:13.5px;border-color:#d9c9b4;color:#5b4638">去推荐设置 ${I.chev(13)}</span></div></div>`
  const d = `${wbar('推荐设置')}${col(`<div class="r-how"><b>推荐是怎么来的</b>：内容本身好不好（看到的人里有多少人互动）、你可能有多喜欢、新不新、离你近不近。四样乘在一起排先后，本城的内容优先。</div>
    <div class="f-sh">按兴趣</div>
    <div class="f-set"><div><span class="g">按我的兴趣推荐<small>关掉以后人人看到的一样，已经记下的兴趣马上清掉</small></span>${sw(true)}</div>
      <div style="position:relative">${mka(3, 'left:auto;right:-8px;top:8px')}<span class="g">我的兴趣<small>按强弱排，小字是你最常看的；不对的点 × 删掉</small></span></div>
      ${rint('家常做法', '红烧肉 · 辅食 · 电饭煲')}${rint('育儿上学', '幼儿园 · 入学材料')}${rint('超市好物', 'Landers · 老干妈')}
      <div style="flex-wrap:wrap;gap:6px">${rtag(il(I.add(11)).replace('<svg', '<svg style="color:#a02c20"') + '添加', 'sm add')}<span style="display:flex;align-items:center;gap:6px;font-size:12px;color:var(--muted);margin-left:auto">少看：${rtag('火锅烧烤 · 还有 22 天', 'sm less')}<b style="color:#a02c20;font-weight:700">恢复</b></span></div>
      <div><span class="g">用我的点单记录来推荐<small>只用到店铺的大类，不用具体买了什么、花了多少</small></span>${sw(true)}</div></div>
    <div class="f-sh">本地和各地</div>
    <div class="f-set"><div style="flex-wrap:wrap"><span class="g" style="flex-basis:100%">想多看哪里的<small>均衡：每 6 条里至少 3 条是本城的</small></span><div class="r-seg3" style="margin-top:0"><span>多看本地</span><span class="on">均衡</span><span>多看各地</span></div></div></div>
    <div class="f-sh">记录</div>
    <div class="f-set"><div><span class="g" style="color:#b42318">清空推荐记录<small>兴趣、看过的、不感兴趣的记录全部清掉，从头开始</small></span><span class="v">${I.chev(13)}</span></div></div>`)}`
  return board('读者能管的：选兴趣、不感兴趣、为什么推荐、推荐设置',
    '推荐猜得不对的时候，读者能自己改；想知道为什么看到一条动态，点一下就有答案；不想被按兴趣推荐，可以整个关掉。',
    `<div class="r-row4">${phone(a, '<b>① 第一次进“推荐”</b>：选几个感兴趣的，12 个常见的标签，可以跳过；只弹一次（RC48）。')}
      ${phone(b, `<b>② 卡片右上角“…”</b>：${il(mk(2))}不感兴趣分三种：这条、不看这位作者、少看这类内容；还有“为什么推荐这条”。${il(mk(1))}点完卡片收起来，可以撤销（RC68）。`)}
      ${phone(c, '<b>③ 为什么推荐这条</b>：用大白话列原因，不写分数；底下能直接“少看这类内容”或者去设置（RC68）。')}
      ${phone(d, `<b>④ 我的 → 隐私设置 → 推荐设置</b>：能关掉按兴趣推荐；${il(mk(3))}能看到并删掉系统记的兴趣；能选多看本地还是各地；能清空（RC69）。“推荐”标签页右上角的小图标也进这里。`)}</div>`)
}

// ================= 第 5 张：附近、热门、详情 =================
function s5() {
  const sort = `<div class="f-chipbar" style="padding:8px 12px 0"><span class="on">按时间</span><span>离我最近</span><span class="r" style="color:#6b5a4c;font-weight:400">${I.filter(13)}话题</span></div>`
  const a = `${rtop('Makati')}${col(`${rseg(1, '<span class="rt">◎ 中心 100 公里内</span>')}${sort}${wf(
    C.tea({ h: 84, loc: '0.9 公里 · 8 分钟前' }) + C.hotpot({ h: 84, loc: '6 公里 · 6 小时前' }),
    rcard(U.yu, { t: '马卡蒂附近哪家奶茶不太甜？求推荐～', loc: '0.6 公里 · 30 分钟前', n: 3 }) + C.school({ h: 84, loc: '2.4 公里 · 2 小时前' }), 'padding-bottom:2px')}
    <div class="f-line" style="position:relative">${mka(1, 'left:4px;top:-2px')}更远的动态</div>
    ${wf(C.may({ fo: 0, h: 84 }), C.visa({ loc: '来自 宿务 · 572 公里' }), 'padding-top:2px')}<span class="z-fab" style="bottom:20px">${I.pen(15)}发言</span>`)}${tabbar(1)}`
  const rk = (i, em, g, t, heat, from, far, rise) => `<div class="r-rank ${i <= 3 ? 't' : ''}"><b>${i}</b>${cv(em, g)}<span class="tx"><b>${t}</b><small><em>${I.flame(11)}${heat}${rise ? ' ↑' : ''}</em><span class="${far ? 'far' : ''}">${from}</span></small></span></div>`
  const b = `${rtop('Makati')}${col(`${rseg(2)}<div class="f-chipbar" style="padding:8px 12px;position:relative">${mka(2, 'left:172px;top:9px')}<span>本城</span><span class="on">全国</span><span>各地</span><span class="r" style="color:#8a7a6c;font-weight:400;font-size:11.5px">每 5 分钟更新</span></div>
    ${rk(1, '🐟', 'or', '剁椒鱼头真的绝了！辣得很香，鱼肉超嫩', 674, 'Makati · 2 公里', 0, 1)}
    ${rk(2, '🤿', 'tl', '薄荷岛三天两晚怎么玩不踩坑', 512, '来自 宿务 · 572 公里', 1)}
    ${rk(3, '📄', 'bl', '9G 工签续签新流程，自己办了一遍的记录', 431, '来自 宿务 · 572 公里', 1)}
    ${rk(4, '🍓', 'pk', '碧瑶草莓园 12 月开园，附上山路线', 365, '来自 碧瑶 · 250 公里', 1)}
    ${rk(5, '🍲', 'red', 'Poblacion 新开的重庆火锅，毛肚七上八下刚刚好', 298, 'Makati · 6 公里')}
    ${rk(6, '🏮', 'red', '马尼拉华人春节庙会，时间地点定了', 276, 'Makati · 6 公里')}
    ${rk(7, '🏠', 'cr', '在菲律宾租房，押金和合同要注意这几条', 203, 'Angeles · 80 公里', 0)}`)}${tabbar(1)}`
  const c = `${wbar('动态', `<span class="ic">${I.dots()}</span>`)}${col(`<div class="f-post" style="border-top:0;gap:8px;padding-bottom:8px"><div class="hd">${av(U.maria, 38)}<span class="nm"><b>Maria 爱吃辣 ${lv(U.maria)}</b><small>3 天前 · Makati <i class="f-tag rd">${I.flame(10)} 热门 674</i></small></span>${fb('add', 'sm')}</div>
      <div class="tx" style="font-size:14px">剁椒鱼头真的绝了！辣得很香，鱼肉超嫩，剩下的汤汁拌面一绝。</div>
      <div class="f-med g1">${cv('🐟', 'or', 'height:118px')}</div>
      <div class="f-act"><span>${I.heart(17)}128</span><span>${I.cmt(17)}41</span><span>${I.book(16)}35</span><span>${I.share(17)}分享</span></div></div>
    <div class="r-cm"><div><b>阿杰：</b>上周刚去，鱼头确实大，记得加面</div><div><b>小雨：</b>辣度可以选吗？<span style="color:var(--quiet)">　查看全部 41 条</span></div></div>
    <div class="r-more" style="position:relative">${mka(3, 'left:-2px;top:2px')}<span style="padding-left:22px">更多推荐</span></div>
    ${wf(C.hotpot({ h: 84 }) + C.bbq({ why: '', h: 70 }), rcard(U.xiang, { em: '🌶️', g: 'red', h: 84, t: '一品湘本周新品：小炒黄牛肉', loc: 'Makati · 2.1 公里', n: 52 }) + C.pork({ why: '', h: 70 }))}`, 'background:#f8efe1')}
    <div class="r-login"><span class="cbtn pri">登录看更多</span><small>没登录能看 10 条推荐；登录以后按你的兴趣来</small></div>`
  return board('标签页“附近”和“热门”，动态详情底下的“更多推荐”',
    '“最新”改名“附近”，只放城市圈里的，想看纯本地的人点这里。“热门”分三张榜。朋友转来的链接打开以后不再是死胡同。',
    `<div class="f-row3">${phone(a, `<b>① 附近</b>：只有城市圈里的，按时间或者按离我多近排，不混外地热门、不按兴趣；${il(mk(1))}圈里的看完了接“更远的动态”（原来的规矩，从“推荐”挪到这里）（RC66）。`)}
      ${phone(b, `<b>② 热门</b>：${il(mk(2))}三张榜：本城、全国、各地，各自按热度排前 50 条；数字后面的“↑”是 6 小时内涨了一半以上（RC32、RC33、RC66）。`)}
      ${phone(c, `<b>③ 朋友转来的链接</b>：没登录也能看这条动态；${il(mk(3))}评论下面接“更多推荐”（同类的、同一个作者的、同一家店的），看 10 条以后请登录（RC70、RC71）。`)}</div>`)
}

// ================= 第 6 张：发的人看到的 =================
function s6() {
  const a = `${wbar('发动态', '<span class="f-btn sm" style="margin-left:auto">发布</span>')}${col(`<div class="r-compose"><div class="ta">这家潮汕砂锅粥，半夜也开。虾蟹粥料很足，两个人吃一锅刚好，人均 350。</div>
      <div class="ph">${cv('🍲', 'or')}${cv('🦐', 'bl')}<span class="add">${I.cam(24)}</span></div></div>
    <div class="f-set" style="margin-top:10px"><div><span class="g">话题</span><span class="v">晒单 ${I.chev(13)}</span></div><div><span class="g">标店铺</span><span class="v">潮汕砂锅粥 ${I.chev(13)}</span></div><div><span class="g">位置</span><span class="v">Davao · Poblacion ${I.chev(13)}</span></div></div>
    <div class="r-far" style="position:relative">${mka(1, 'left:-9px;top:-10px')}<p>${il(I.globe(15))}<span>先给附近的人看；大家喜欢的话，会给更远的人看。</span></p>
      <div class="r-swrow"><span style="flex:1">只给附近的人看<small>打开以后，这条只在达沃的广场里出现</small></span>${sw(false)}</div></div>`)}`
  const nums = (...a) => `<div class="r-nums">${a.map(([n, t]) => `<span><b>${n}</b>${t}</span>`).join('')}</div>`
  const b = `${wbar('社区记录')}<div class="f-tabs"><span class="on">动态 <small>8</small></span><span>评论</span><span>处理记录</span></div>${col(`<div style="display:grid;gap:8px;padding-top:8px">
    <div class="r-rec" style="position:relative">${mka(2, 'left:2px;top:-8px')}<div class="hd">${cv('🏝️', 'tl')}<span><b>周末去 Samal 岛，船票和酒店怎么订</b><small>3 小时前 · Davao</small></span></div>
      <div class="r-prog"><span>已经有 <b style="color:#2f1810">32</b> 人看到，24 小时内至少 50 人</span><i><u style="width:64%"></u></i></div>
      ${nums([32, '看到'], [9, '点开'], [3, '赞'], [1, '评论'])}</div>
    <div class="r-rec"><div class="hd">${cv('🍲', 'or')}<span><b>这家潮汕砂锅粥，半夜也开</b><small>昨天 19:10 · Davao <i class="f-tag rd">${I.flame(10)} 热门 147</i></small></span></div>
      <div style="display:flex;gap:6px;align-items:center;font-size:12.5px;color:#5b4638"><i class="f-tag ok">比同类动态受欢迎</i>达沃和周边 300 公里能看到</div>
      ${nums([120, '看到'], [40, '点开'], [14, '赞'], [6, '评论'])}<div style="font-size:12.5px;color:#a02c20;font-weight:700;text-align:right">${go('看明细')}</div></div>
    <div class="r-rec"><div class="hd"><span class="f-cv" style="background:#efe5d6;font-size:18px;color:#8a7a6c">文</span><span><b>达沃哪里换汇划算？</b><small>12 月 24 日 · Davao · 求推荐</small></span></div>
      <div style="display:flex;gap:6px;align-items:center;font-size:12.5px;color:#5b4638"><i class="f-tag gr">和同类差不多</i>只在达沃能看到（求推荐不出城）</div>
      ${nums([212, '看到'], [38, '点开'], [9, '赞'], [7, '评论'])}</div></div>`)}`
  const tr = (t, n, v) => `<tr><td>${t}</td><td>${n} 人</td><td>${v}</td></tr>`
  const c = `${wbar('动态数据')}${col(`<div class="r-rec" style="border-top:0"><div class="hd">${cv('🍲', 'or')}<span><b>这家潮汕砂锅粥，半夜也开</b><small>昨天 19:10 发的 · Davao</small></span></div></div>
    <div style="padding:10px 12px 0;display:grid;gap:10px">
    <div class="f-box" style="gap:7px;position:relative">${mka(3, 'left:-9px;top:-9px')}<h5>看到的人 <small>120 人</small><i class="f-tag ok" style="margin-left:auto">比同类动态受欢迎</i></h5>
      <div class="r-kv"><span>本城</span><span>达沃 102 人</span><span>外地</span><span>General Santos 11 人、Cagayan de Oro 7 人</span></div></div>
    <div class="f-box" style="gap:6px;position:relative">${mka(4, 'left:-9px;top:-9px')}<h5>${I.flame(13)} 热度 147 <small>每人每种互动只算一次</small></h5>
      <table class="r-tb">${tr('点开详情', 40, 7.6)}${tr('认真看', 32, 15)}${tr('点赞', 14, 13)}${tr('收藏', 5, 10)}${tr('评论', 6, 18)}${tr('分享', 3, 6)}${tr('看完关注了你', 1, 4)}
        <tr class="sum"><td>互动分</td><td></td><td>73.6</td></tr></table>
      <span style="font-size:12px;color:#1f7a46;line-height:1.5">看到的人里互动的比例比同类高，热度有加成：73.6 → 147</span></div>
    <div class="f-box" style="gap:6px"><h5>现在哪里能看到</h5>
      <div class="r-kv"><span>范围</span><span>达沃，加上周边 300 公里的城市</span><span>下一步</span><span>全国：热度已经够了，还差 <b>11</b> 个人互动（现在 19 人，要 30 人）</span></div></div></div>`)}`
  const d = `${wbar('通知')}${col(`<div style="display:grid;gap:10px;padding-top:18px">
    <div class="r-ntf" style="position:relative">${mka(5, 'left:-8px;top:-10px')}<span class="ic">${I.chart(20)}</span><span><b>昨天的动态数据<small>今天 09:00</small></b><p>昨天你的 2 条动态被 3 个城市的 186 人看到，收到 23 个赞、5 条评论。</p><span style="font-size:12.5px;color:#a02c20;font-weight:700;display:inline-flex;margin-top:4px">${go('看明细')}</span></span></div>
    <div class="r-ntf"><span class="ic gd">${I.flame(18)}</span><span><b>你的动态上热门了<small>昨天 22:14</small></b><p>“这家潮汕砂锅粥，半夜也开”热度到了 147，周边 300 公里的城市也能看到了。</p></span></div>
    <div class="r-ntf"><span class="ic">${I.users(20)}</span><span><b>3 位新粉丝<small>昨天 21:40</small></b><p>黄姐、Tony 等 3 人关注了你。</p></span></div>
    <div class="f-hint" style="padding:0 16px">${I.info(13)}<span>动态数据每天最多一条，只在站内，不推送到手机；昨天没有人看到新的就不发。</span></div></div>`)}`
  return board('发的人看到的：发出去有人看，看得到去了哪',
    '人少的城市要长起来，先得让发的人有回报。每条新动态 24 小时内保底 50 个人看到；发的人能看到有多少人看了、在哪些城市、热度怎么来的。（例子是方案第 7.2 节达沃小林的那一条。）',
    `<div class="r-row4">${phone(a, `<b>① 发布页</b>：${il(mk(1))}一行说明和一个开关“只给附近的人看”，默认关；作者不用选标签，也不用选范围（RC6、RC72）。`)}
      ${phone(b, `<b>② 社区记录</b>：${il(mk(2))}新发的动态显示保底的进度；每条写一句和同类比怎么样，只有三种说法，不写倍数（RC28、RC73）。`)}
      ${phone(c, `<b>③ 一条动态的数据</b>：${il(mk(3))}本城和外地各多少人看到，外地列出城市；${il(mk(4))}热度的明细、现在哪里能看到、离下一档差什么（RC34、RC73）。`)}
      ${phone(d, `<b>④ 通知</b>：${il(mk(5))}每天最多一条汇总；升档的通知照旧。试水没过、外地读者不买账退回来，都不通知，只在记录里如实写（RC74、RC75）。`)}</div>`)
}

// ================= 第 10 张：千人千面，边刷边调（v0.2） =================
function s10() {
  const like = t => il(I.heart(10)).replace('<svg', '<svg fill="#a02c20"') + t
  const a = `${rtop('Makati')}${col(`${rseg(0, rset())}${rtopics()}${wf(
    C.bbq({ h: 84 }) + C.trip({ h: 104, liked: 1, n: 46, hl: 1, mk: mka(1, 'left:-9px;top:-9px') }),
    C.may({ h: 90 }) + C.fish({ h: 100 }))}`)}${tabbar(1)}`
  const b = `${rtop('Makati')}${col(`${rseg(0, rset())}${wf(
    rcard(U.qing, { em: '🌋', g: 'tl', h: 104, t: 'Tagaytay 看火山湖，这三家餐厅景最好', loc: 'Tagaytay · 58 公里', why: like('和你刚赞的相似'), wk: 'like', n: 30, mk: mka(2, 'left:-9px;top:-9px') })
      + rcard({ ...U.hot, name: '渝味火锅' }, { em: '🥘', g: 'red', h: 92, t: '冬至羊肉锅上新，前 50 桌送酸梅汤', loc: 'Makati · 1.2 公里', why: '你常看 火锅烧烤', n: 33 })
      + rcard(U.yu, { t: '周日 BGC 夜市，哪几摊值得排队？', loc: 'BGC · 4 公里', n: 12 }),
    rcard(U.xiang, { em: '🌶️', g: 'red', h: 84, t: '一品湘本周新品：小炒黄牛肉', loc: 'Makati · 2.1 公里', n: 52 })
      + rcard(U.lily, { em: '🏡', g: 'gr', h: 96, t: '大雅台这家民宿能看日出，带厨房', loc: 'Tagaytay · 61 公里', why: '喜欢那条的人也在看', wk: 'like', n: 22, mk: mka(3, 'left:-9px;top:-9px') })
      + C.tea({ h: 80 }), 'padding-top:10px')}`)}${tabbar(1)}`
  const c = `${wbar('推荐设置')}${col(`<div class="r-how"><b>推荐是怎么来的</b>：内容本身好不好、你可能有多喜欢、新不新、离你近不近。你点开、点赞、收藏过什么，会马上用来猜你接下来想看的。</div>
    <div class="f-sh">按兴趣</div>
    <div class="f-set"><div><span class="g">按我的兴趣推荐<small>关掉以后人人看到的一样，已经记下的兴趣马上清掉</small></span>${sw(true)}</div></div>
    <div class="f-set" style="position:relative;margin-top:10px">${mka(4, 'left:232px;top:182px')}<div><span class="g">我的兴趣<small>系统现在认为你喜欢这些，按强弱排；小字是你最常看的。不对的点 × 删掉</small></span></div>
      ${rint('火锅烧烤', '重庆火锅 · 烤串 · 毛肚')}${rint('探店', 'Poblacion · BGC')}${rint('夜宵小吃', '烧烤摊 · 砂锅粥')}${rint('周末去哪', 'Tagaytay · 一日游', 1)}${rint('奶茶咖啡甜品', '桂花乌龙')}
      <div>${rtag(il(I.add(11)).replace('<svg', '<svg style="color:#a02c20"') + '添加', 'sm add')}</div></div>`)}`
  const step = (i, t, body, k = '') => `<div class="r-step ${k}"><b><i>${i}</i>${t}</b>${body}</div>`
  const flow = `<div class="r-box"><h3>阿杰点赞的那一刻，系统做了什么<small>方案第 8.4 节算的例子</small></h3>
    <div class="r-flow">
      ${step(1, '当场记进兴趣', '<p>点开 +1、认真看 +2、点赞 +3，一共 <b>+6</b>，记在这条的标签和关键词上。</p><div class="r-chips"><span class="g">标签：周末去哪</span><span class="g">关键词：Tagaytay</span></div><p>和点赞是同一次请求，不等后台任务。</p>')}
      ${step(2, '找相似的，补进候选池', '<div class="r-chips"><span>关键词相同的</span><span>同一个标签里质量高的</span><span>喜欢它的人还喜欢的</span><span>同一位作者最新的</span></div><p>合起来最多 30 条。</p>')}
      ${step(3, '下一批 10 条现排', '<div class="r-fx">推荐分 0.92 <em>→</em> 2.11</div><p>“Tagaytay 看火山湖”那条：对得上 0 → <b>0.48</b>，喜欢 0.60 → <b>1.37</b>。池里没出过的几百条都按这一刻的兴趣重新算。</p>', 'live')}
      ${step(4, '管住，别一下全是一类', '<div class="r-chips"><span class="k">10 条里最多 2 条相似的</span><span class="k">同一条最多带出 6 条</span><span class="k">划过 2 条不点就停</span><span>同类最多连着 2 条</span></div><p>火锅、烧烤的分没有变，下一批里照样有。</p>')}</div></div>`
  const pct = (h, rows, note) => `<div class="r-box"><h3>${h}</h3><table class="r-trv r-pct">${rows.map(([a, b, c]) => `<tr><td style="white-space:nowrap"><b>${a}</b></td><td>${b}</td><td>${c}</td></tr>`).join('')}</table><span style="font-size:12.5px;color:#6b7280;line-height:1.6">${note}</span></div>`
  const two = `<div style="display:grid;grid-template-columns:1fr 1fr;gap:16px;align-items:stretch">
    ${pct('一条动态对不对得上，看三层', [['兴趣标签', '约 30 个大类：火锅烧烤、周末去哪', '50%'], ['关键词', 'AI 从正文里提的，细一层：重庆火锅、Tagaytay', '30%'], ['口味相近的人', '喜欢他最近互动过的那些动态的人，还喜欢什么', '20%']], '动态没有关键词，或者互动的人太少算不出来的时候，那一份分给另外两层。')}
    ${pct('每个人的兴趣记三本账', [['长期', '每 30 天减一半：他一直喜欢什么', '40%'], ['最近', '每 3 天减一半：这几天在看什么', '40%'], ['此刻', '这一次打开以来做过什么，过了就没有', '20%']], '比例平台能改。读者关掉“按我的兴趣推荐”，这些都不记、不用；没登录的人也不记。')}</div>`
  return board('千人千面：边刷边调，点了赞往下翻就变',
    '同一个人，点赞前后看到的不一样。行为当场记进兴趣；往下翻的下一批 10 条按新的兴趣现排，还补一两条和刚赞的那条相似的。兴趣记两层、三本账，再看口味相近的人喜欢什么。',
    `<div class="f-row3">${phone(a, `${reader(U.jie, '阿杰 · 住 Makati', '常看 火锅烧烤、探店、夜宵小吃')}<span><b>① 刷到一条“换换口味”，点了赞</b>：阿杰没看过“周末去哪”这类内容。${il(mk(1))}这是每 10 条 1 条的换换口味位，他点开看了一会儿，点了赞（RC63、RC78）。</span>`)}
      ${phone(b, `<b>② 往下翻，下一批 10 条是现排的</b>：${il(mk(2))}和刚赞的那条相似的，卡片上写明；${il(mk(3))}喜欢那条的人也喜欢的。10 条里最多 2 条，火锅和湘菜照样有（RC65、RC79、RC81）。`)}
      ${phone(c, `<b>③ “我的兴趣”里多了一个</b>：${il(mk(4))}“周末去哪”标着“新”，小字是最常看的关键词。觉得不对，点 × 删掉，后面就不再多推（RC69、RC77）。`)}</div>
    <div class="r-wide" style="width:1184px;margin-top:22px">${flow}${two}</div>`)
}
