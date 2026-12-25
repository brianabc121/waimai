// 宽图五张：总图、电脑版关注页、电脑版动态页、商家后台粉丝、平台后台关注。

// ================= 第 1 张：总图 =================
function s1() {
  const it = (ic, t, s, r = '') => `<div class="it"><span class="ic">${ic}</span><span class="g">${t}${s ? `<small>${s}</small>` : ''}</span>${r}</div>`
  const a = `<div class="f-mbox"><h3><i>1</i>哪里能点“关注”</h3>
    ${it(I.me(18), '个人主页', '头像下面整行的按钮', fb('add', 'sm'))}
    ${it(I.shop(17), '店铺页、品牌页', '原来的“收藏”改叫“关注”，是同一个按钮', fb('add', 'sm'))}
    ${it(I.users(18), '点头像出来的资料卡', '评论区、群聊、二手、招聘、活动、房屋里的头像都一样')}
    ${it(I.plaza(18), '动态详情', '作者一行的右边')}
    ${it(I.heart(17), '粉丝列表', '别人关注了我，点“回关”', fb('back', 'sm'))}
    ${it(I.star(17), '推荐关注', '每个写为什么推荐；不读通讯录')}
    ${it(I.search(17), '广场搜索', '第二批：搜用户、搜店铺')}</div>`
  const b = `<div class="f-mbox"><h3><i>2</i>关注关系</h3>
    <div style="display:grid;gap:8px;padding:6px 0 2px">
      <div style="display:flex;align-items:center;gap:10px;justify-content:center">${av(U.jie, 46)}<span style="color:#a02c20;display:grid;justify-items:center;font-size:12px;font-weight:700">关注${I.arrow(30)}</span>${av(U.maria, 46)}<span style="font-size:13px;color:#5b4638;width:130px">顾客关注顾客<br><small style="color:#7b6657">这次新加的</small></span></div>
      <div style="display:flex;align-items:center;gap:10px;justify-content:center">${av(U.jie, 46)}<span style="color:#a02c20;display:grid;justify-items:center;font-size:12px;font-weight:700">关注${I.arrow(30)}</span>${av(U.mk, 46)}<span style="font-size:13px;color:#5b4638;width:130px">顾客关注店铺<br><small style="color:#7b6657">= 原来的“收藏”</small></span></div></div>
    ${it(I.check(16), '单向，不用对方同意', '点一下关注，再点取消；互相关注有标记，可以私聊')}
    ${it(I.shop(17), '店铺只被关注', '第一版店铺不主动关注别人')}
    ${it(I.starf(16), '特别关注，最多 20 个', '排最前、发新动态可以提醒；对方不知道')}
    ${it(I.info(17), '上限', '最多关注 2000 个；每天 100 个，新号每天 20 个')}
    ${it(I.x(16), '拉黑、移除粉丝', '拉黑解除双方的关注；移除粉丝不通知对方')}</div>`
  const c = `<div class="f-mbox"><h3><i>3</i>关注以后，内容出现在三个地方</h3>
    <div class="f-out"><b>广场 → 关注 <em>新频道，排第一</em></b><p>我关注的人和店<b>全部</b>公开动态，只按时间排，新的在上面；最近 30 天；不看地区和国家。顶上一排头像，有“上次看到这里”“都看完了”。</p></div>
    <div class="f-out"><b>广场 → 动态 → 推荐 <em>混进来</em></b><p>关注的人和店最近 <b>72 小时</b>发的，每 6 条最多 2 条，<b>不看地区</b>，卡片左上角标“关注”。本城的内容至少占一半；“最新”“热门”不混。</p></div>
    <div class="f-out"><b>提醒</b><p>关注的人发了新动态：“关注”两个字上亮一个点，不推送。只有<b>特别关注</b>的账号发新动态才推送，每天最多 3 条，晚上 10 点到早上 8 点不推。新粉丝合并成一条通知。</p></div>
    <div style="border-top:1px dashed #e6d8c4;padding-top:10px;display:grid;gap:6px"><b style="font-size:14px;color:#1f2328">另外，主页上多三个数字</b>
      <div style="display:flex;gap:10px;align-items:center">${av(U.maria, 34)}<div class="f-nums"><span><b>128</b>关注</span><span><b>1,024</b>粉丝</span><span><b>3,560</b>获赞</span></div></div>
      <div style="display:flex;gap:10px;align-items:center">${av(U.mk, 34)}<div class="f-nums"><span><b>2,345</b>粉丝</span><span><b>86</b>动态</span><span><b>5,210</b>获赞</span></div></div></div></div>`
  const see = `<div class="f-see"><table><tr><th style="width:230px">谁能看到什么</th><th>我自己</th><th>别的顾客</th><th>我关注的店铺</th><th>平台</th></tr>
    <tr><td><b>关注数、粉丝数、获赞数</b></td><td class="y">能</td><td class="y">能<small>（能看我主页的人）</small></td><td class="y">能</td><td class="y">能</td></tr>
    <tr><td><b>我关注了谁</b>（关注列表）</td><td class="y">能</td><td class="n">默认不能<small>（我打开“公开列表”以后才能）</small></td><td class="n">不能<small>（店铺看不到粉丝还关注了哪些别的店）</small></td><td>查看要留痕</td></tr>
    <tr><td><b>谁关注了我</b>（粉丝列表）</td><td class="y">能</td><td class="n">默认不能</td><td>只看到自己的粉丝：昵称、头像、等级、哪天关注、从哪来<small>（没有手机号，不能导出）</small></td><td>查看要留痕</td></tr>
    <tr><td><b>特别关注了谁</b></td><td class="y">能</td><td class="n">不能</td><td class="n">不能</td><td>只有总数</td></tr>
    <tr><td><b>取消关注、被移除</b></td><td colspan="4">不通知任何人。对方那边的按钮变回“关注”，数字少 1</td></tr></table></div>`
  return board('总图：在哪关注、关注了什么、内容出现在哪',
    '人和店用同一个“关注”按钮、同一个列表。关注以后，对方的新动态出现在三个地方：新的“关注”频道、“动态”的推荐里、提醒。',
    `<div class="f-map">${a}<div class="f-arrow">${I.arrow(40)}</div>${b}<div class="f-arrow">${I.arrow(40)}</div>${c}</div>
    <div class="f-rules"><div><b>不读通讯录，不自动关注</b>推荐关注只用站内公开的信息，不写“你可能认识”。大众点评 2018 年自动关注微信好友、Venmo 公开好友列表，都出过事。</div>
      <div><b>数字公开，列表默认只有自己看</b>粉丝数是给别人参考的；我关注了谁能看出我的口味、住哪一带，默认不给别人看。</div>
      <div><b>关注页只按时间</b>没有算法、没有广告位、没有“关注的人赞过”。想看推荐去“动态 · 推荐”，两边分开，各有各的用处。</div>
      <div><b>粉丝能看到店铺的每一条动态</b>进广场仍然每家店每天 1 条；关注页不受这个限制。店铺有了攒粉丝的理由，顾客不想看就取消关注。</div></div>${see}`)
}

// ================= 第 6 张：电脑版关注页 =================
function s6() {
  const stripPc = `<div class="f-strip">${who(U.mk, { new: 1, star: 1, nm: '马卡蒂小馆' })}${who(U.maria, { new: 1 })}${who(U.jie, { new: 1 })}${who(U.may, { new: 1 })}${who(U.xiang, { nm: '一品湘' })}${who(U.chen)}${who(U.cha, { nm: '茶里' })}${who(U.yu)}${who(U.bbq, { nm: '老街烧烤' })}
    <span class="f-who"><span class="all">全部</span><b>128</b></span></div>`
  const main = `<div class="f-pcmain"><div style="position:relative">${mka(1, 'left:-14px;top:-12px')}${stripPc}</div>
    <div style="position:relative">${mka(2, 'left:-22px;top:4px')}${chips()}</div>
    <div style="position:relative">${mka(6, 'left:-14px;top:-12px')}${P.mk()}</div>
    <div style="position:relative">${mka(3, 'left:-14px;top:-12px')}${P.jie()}</div><div class="f-fold">${av(U.jie, 20)}阿杰 今天还发了 2 条 ${I.chev(12)}</div>
    <div class="f-line">上次看到这里</div></div>`
  const side = `<div class="f-side">
    <div class="f-box" style="position:relative">${mka(4, 'right:-12px;left:auto;top:-12px')}<h5>我的关注<span class="r">关注列表 ${I.chev(11)}</span></h5>
      <div class="f-nums" style="padding:6px 0 4px"><span><b>128</b>关注</span><span><b>1,024</b>粉丝</span><span><b>3,560</b>获赞</span></div>
      <span style="font-size:12px;color:var(--muted)">新粉丝 <b style="color:#a02c20">3</b> 位 · 关注的人 86 · 关注的店 42</span></div>
    <div class="f-box"><h5>${`<span style="color:#e2a93b;display:inline-flex">${I.starf(15)}</span>`}特别关注 <small>3 / 20 · 发新动态会提醒</small></h5>
      ${li(U.mk, '12 分钟前发了新动态', `<span style="color:#a02c20;font-size:12px;font-weight:700">新</span>`, { z: 36 })}${li(U.maria, '1 小时前发了新动态', `<span style="color:#a02c20;font-size:12px;font-weight:700">新</span>`, { z: 36 })}${li(U.jie, '今天发了 3 条', '', { z: 36 })}</div>
    <div class="f-box" style="position:relative">${mka(5, 'right:-12px;left:auto;top:-12px')}<h5>推荐关注<span class="r">换一批</span></h5>
      ${li(U.chen, '本城 · 最近常发探店', fb('add', 'sm'), { z: 36 })}${li(U.bbq, '你下过 3 次单', fb('add', 'sm'), { z: 36 })}${li(U.cha, '你在它的粉丝群里', fb('add', 'sm'), { z: 36 })}${li(U.ken, '关注了你', fb('back', 'sm'), { z: 36 })}
      <span style="font-size:11.5px;color:var(--quiet);padding-top:4px">不读通讯录，不替你关注；每个都可以点“不感兴趣”</span></div>
    <div class="f-why" style="margin:0"><span class="ic">${I.info(16)}</span><span>这一页<b>只按发布时间排</b>，没有算法、没有广告位。想看推荐，去左边第二个频道“动态”。</span></div></div>`
  return board('电脑版“关注”页',
    '广场顶栏变成八个频道，“关注”排第一。中间一栏时间线（680 像素宽，和朋友圈、微博一样一条条往下看），右边是我的数字、特别关注、推荐关注。',
    `<div style="display:flex;justify-content:center">${win('order.hippo.example/plaza/following', `${pcTop('fo')}<div class="f-pc">${main}${side}</div>`)}</div>` +
    notes(['<b>头像行</b>：有新动态的排前面、带金色的圈，特别关注带星。点一个头像只看 TA 的，再点一次回到全部（GS23）。',
      '<b>筛选</b>：全部 · 人 · 店铺 · 特别关注；右边进关注列表（GS24、GS33）。',
      '<b>同一个人连着发</b>最多连着显示 3 条，其余折成“还发了 N 条”；下面一条线写“上次看到这里”（GS28、GS29）。',
      '<b>我的关注</b>：三个数字和新粉丝数，点了进列表。数字别人也看得到，列表默认只有自己能看（GS15、GS17）。',
      '<b>推荐关注</b>：每次 5 个以内，写为什么推荐；来源都是站内公开的信息（GS55–GS58）。',
      '店铺的动态卡上有券卡和“进店”；外地的店写“不在配送范围”，照常能看、能赞、能评论（GS27、GS31）。']))
}

// ================= 第 7 张：电脑版动态页 =================
function s7() {
  const cols = [
    card(U.maria, { fo: 1, em: '🧋', g: 'cr', h: 150, t: '马卡蒂哪家奶茶不太甜？求推荐～', loc: 'Makati · 0.6 公里', n: 9 }) + card(U.wu, { em: '🍢', g: 'or', h: 170, t: '夜市新开的烤串摊，羊肉串 25 比索一串', loc: 'Makati · 3 公里', n: 21 }),
    card(U.jie, { t: 'Makati 哪里能买到老干妈和火锅底料？跑了两家超市都没有', loc: 'Makati · 1.2 公里', n: 12 }) + card(U.may, { fo: 1, hl: 1, em: '🐟', g: 'red', h: 200, t: '剁椒鱼头真的绝了！辣得很香，鱼肉超嫩', loc: '来自 Cebu · 572 公里', far: 1, n: 128 }),
    card(U.xiang, { em: '🍲', g: 'br', h: 180, t: '圣诞套餐今天开始预订，四人份送甜品', loc: 'Makati · 2.1 公里', n: 52 }) + card(U.ken, { t: 'BGC 写字楼附近有没有 150 以内能吃饱的午饭？', loc: 'BGC · 3.4 公里', n: 7 }),
    card(U.yu, { hot: 1, em: '🍓', g: 'pk', h: 160, t: '碧瑶草莓园 12 月开园，附上山路线', loc: '来自碧瑶 · 250 公里', far: 1, n: 365 }) + card(U.chen, { em: '🦐', g: 'bl', h: 150, t: '周末带家人去吃海鲜，蒜蓉虾很新鲜', loc: 'Makati · 1.6 公里', n: 34 }),
    card(U.mk, { fo: 1, em: '🍛', g: 'or', h: 170, t: '周五卤肉饭加量不加价！今天的肉比上周多一倍', loc: 'Makati · 0.8 公里', n: 86 }) + card(U.zhou, { em: '🍰', g: 'pu', h: 140, t: '自己在家做的巴斯克蛋糕，第三次终于没塌', loc: 'Pasig · 6 公里', n: 18 }),
  ]
  const bar = `<div style="display:flex;align-items:center;gap:14px"><div class="f-seg"><span class="on">推荐</span><span>最新</span><span>${I.flame(11)} 热门</span></div>${mk(6)}
    <div class="f-chipbar" style="padding:0">${['全部', '晒单', '求推荐', '新店', '优惠', '商家动态'].map((t, i) => `<span class="${i ? '' : 'on'}">${t}</span>`).join('')}</div><span style="margin-left:auto;font-size:13px;color:#8a5a12">◎ Makati 中心 100 公里内</span></div>`
  const mini = `<div style="position:relative">${mka(2, 'left:-12px;top:-12px')}<div class="f-strip mini" style="margin:0"><span class="lb" style="width:auto">关注的人有新动态</span>${who(U.mk, { new: 1, z: 34, nm: '小馆' })}${who(U.maria, { new: 1, z: 34 })}${who(U.jie, { new: 1, z: 34 })}${who(U.may, { new: 1, z: 34 })}<span class="go">去“关注”看全部 4 位 ${I.chev(11)}</span></div></div>`
  const modal = `<div class="f-modal">${cv('🐟', 'red')}<div class="rt">
      <div style="display:flex;gap:10px;align-items:center">${av(U.may, 44)}<span style="flex:1;display:grid;gap:1px"><b style="font-size:15.5px;color:#2f1810;display:flex;gap:6px;align-items:center">阿May ${lv(U.may)}</b><small style="font-size:12px;color:var(--quiet)">昨天 21:05 · Cebu · 粉丝 2,180</small></span><span class="f-btn on">已关注 ${I.dn(12)}</span><span style="color:#b3a291">${I.x(18)}</span></div>
      <div class="f-why" style="margin:0"><span class="ic">${I.check(15)}</span><span><b>你关注了阿May</b>，所以在这里看到 · 来自 Cebu，572 公里</span></div>
      <div style="font-size:15px;line-height:1.7;color:#2f1810">剁椒鱼头真的绝了！辣得很香，鱼肉超嫩，剩下的汤汁拌面一绝。四个人点了一条大的刚好，记得提前订位。</div>
      <div class="f-att">${av(U.sea, 36)}<span>海港海鲜（宿务）<small>Cebu · 粉丝 860 · <span style="color:#7b6657">不在配送范围</span></small></span><span class="go">${fb('add', 'sm')}</span></div>
      <div class="f-act"><span>${I.heart(17)}128</span><span>${I.cmt(17)}41</span><span>${I.share(17)}分享</span></div>
      <div class="f-cm"><span><b>Maria 爱吃辣：</b>下次去宿务一定要吃这家！</span><span><b>小雨：</b>辣度能选吗？</span><small>查看全部 41 条评论</small></div>
      <div style="display:flex;align-items:center;justify-content:space-between;font-size:13px;color:#2f1810;font-weight:700">TA 的其他动态<span style="font-weight:400;color:var(--muted)">${go('看主页')}</span></div>
      <div style="display:grid;grid-template-columns:repeat(4,1fr);gap:6px">${['🤿|tl', '🦀|or', '🥭|cr', '🏝|bl'].map(x => { const [e, g] = x.split('|'); return cv(e, g, 'height:76px;min-height:0;border-radius:8px;font-size:34px') }).join('')}</div></div></div>`
  return board('电脑版“动态 · 推荐”：关注的人混在本城内容里',
    '顶栏上“关注”有新动态时亮一个红点。“推荐”里带“关注”标记的卡片来自我关注的人和店，每 6 条最多 2 条、不看地区；下面是点开 572 公里外那一条的大窗口。',
    `<div style="display:flex;justify-content:center">${win('order.hippo.example/plaza', `${pcTop('fd', { dot: true, mk: 1 })}${bar}${mini}<div class="f-grid5" style="position:relative">${mka(3, 'left:-12px;top:-12px')}${cols.map(c => `<div>${c}</div>`).join('')}</div>`)}</div>` +
    `<p class="f-cap2">点开那条带“关注”标记、来自 Cebu 的动态（大窗口，网址变成 /plaza/p/…，和现在一样）：</p><div style="position:relative;width:1040px;margin:0 auto">${mka(4, 'left:507px;top:84px')}${mka(5, 'right:-12px;left:auto;top:222px')}${modal}</div>` +
    notes(['<b>红点</b>：我上次打开“关注”以后，关注的人或店发了新动态（GS22）。动态的标签只剩 推荐 · 最新 · 热门（GS38）。',
      '<b>“关注的人有新动态”</b>：有没看过的才出现，最多 8 个头像，点了进关注页；没有新的这一行就不占地方（GS43）。',
      '<b>混排</b>：10 张卡里 3 张带“关注”（2 张本城、1 张外地），1 张是原来的外地热门；本城内容至少占一半；同一个账号一页最多 1 条（GS39–GS41）。',
      '<b>为什么看到</b>：外地的关注动态点开后顶上写一句“你关注了 TA，所以在这里看到”，和外地热门的“热度高”说明是同一个位置（GS45）。',
      '<b>晒单里的店</b>也带关注按钮和粉丝数；外地的店写“不在配送范围”，可以关注，等去了那边再点单（GS50）。',
      '“最新”“热门”不混关注的内容：“最新”就是本城按时间排，不看个人（GS42）。']))
}

// ================= 第 8 张：商家后台 → 店铺动态 → 粉丝 =================
// 30 天每天新增和取消（示意）。两条线同一个纵轴；颜色 #a02c20 和 #257de0 用 dataviz 的校验脚本验过（色弱也分得开）。
function trend() {
  const add = [6, 8, 5, 9, 7, 6, 11, 9, 8, 7, 10, 12, 9, 8, 7, 9, 11, 10, 8, 9, 12, 14, 11, 31, 19, 13, 11, 10, 12, 14]
  const cut = [1, 0, 2, 1, 1, 0, 1, 2, 1, 1, 0, 1, 2, 1, 1, 1, 0, 2, 1, 1, 1, 2, 1, 3, 4, 2, 1, 1, 2, 1]
  const W = 600, H = 190, L = 34, R = 78, T = 16, B = 26, max = 35
  const x = i => L + (W - L - R) * i / 29, y = v => T + (H - T - B) * (1 - v / max)
  const path = a => a.map((v, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join(' ')
  const grid = [0, 10, 20, 30].map(v => `<line x1="${L}" x2="${W - R}" y1="${y(v)}" y2="${y(v)}" stroke="#ece3d6" stroke-width="1"/><text x="${L - 8}" y="${y(v) + 4}" text-anchor="end" font-size="11" fill="#8a7a6c">${v}</text>`).join('')
  const xl = [[0, '11/26'], [9, '12/5'], [19, '12/15'], [29, '12/25']].map(([i, t]) => `<text x="${x(i)}" y="${H - 6}" text-anchor="middle" font-size="11" fill="#8a7a6c">${t}</text>`).join('')
  return `<svg viewBox="0 0 ${W} ${H}" width="100%" style="display:block">${grid}${xl}
    <path d="${path(cut)}" fill="none" stroke="#257de0" stroke-width="2" stroke-linejoin="round"/><path d="${path(add)}" fill="none" stroke="#a02c20" stroke-width="2" stroke-linejoin="round"/>
    <circle cx="${x(23)}" cy="${y(31)}" r="4.5" fill="#a02c20" stroke="#fff" stroke-width="2"/><text x="${x(23) - 10}" y="${y(31) + 4}" text-anchor="end" font-size="12" fill="#2f1810" font-weight="700">12/19 发了“圣诞套餐”，新增 31</text>
    <circle cx="${x(29)}" cy="${y(14)}" r="4" fill="#a02c20" stroke="#fff" stroke-width="2"/><text x="${x(29) + 9}" y="${y(14) + 4}" font-size="12" fill="#2f1810" font-weight="700">新增 14</text>
    <circle cx="${x(29)}" cy="${y(1)}" r="4" fill="#257de0" stroke="#fff" stroke-width="2"/><text x="${x(29) + 9}" y="${y(1) + 4}" font-size="12" fill="#2f1810" font-weight="700">取消 1</text></svg>`
}
function s8() {
  const nav = `<div class="nav"><div class="store">马卡蒂小馆</div><div class="who"><i>店主</i> 王老板 · Makati</div>
    <a>订单</a><a>点单</a><a>商品</a><a>消息</a><a>客户管理</a><a class="on">市场营销</a><a class="sub">营销活动</a><a class="sub">优惠券</a><a class="sub" style="color:#fff;font-weight:700">店铺动态 <i class="new">3</i></a><a class="sub">粉丝群</a><a>店铺装修</a><a>财务</a><a>设置</a></div>`
  const fan = (u, when, src, tag = '') => `<tr><td><span style="display:flex;gap:9px;align-items:center">${av(u, 32)}<b style="font-weight:600">${u.name}</b>${lv(u)}${tag}</span></td><td>${when}</td><td>${src}</td><td class="num"><span class="btn link" style="height:24px">看资料卡</span></td></tr>`
  const left = `<div style="display:grid;gap:12px;align-content:start;min-width:0">
    <div class="f-kpi" style="position:relative">${mka(1, 'left:-12px;top:-12px')}<div><b>2,345</b><span>粉丝（整个品牌）</span></div><div><b>312</b><span>最近 30 天新增</span></div><div><b>41</b><span>最近 30 天取消</span></div><div><b>8,120</b><span>30 天里在“关注”页看过动态的人次</span></div></div>
    <div style="display:grid;grid-template-columns:1.55fr 1fr;gap:12px">
      <div class="m-box" style="position:relative">${mka(2, 'left:-12px;top:-12px')}<h3>每天新增和取消 <small>最近 30 天 · 人</small></h3>${trend()}</div>
      <div class="m-box"><h3>从哪关注的 <small>最近 30 天新增 312 人</small></h3>
        <div class="f-bars">${[['店铺页', 46], ['广场动态', 31], ['资料卡', 9], ['推荐关注', 8], ['分享链接', 6]].map(([t, n]) => `<div>${t}<i><u style="width:${n * 2}%"></u></i><span>${n}%</span></div>`).join('')}</div>
        <span class="m-hint">“广场动态”是顾客在广场看到你的动态后点的关注。动态发得好，这一行会涨。</span></div></div>
    <div class="m-box" style="position:relative">${mka(3, 'left:-12px;top:-12px')}<h3>粉丝 <small>2,345 位 · 新的在上面</small><span class="r"><span class="m-in w3 ph">${I.search(14)} 搜昵称</span></span></h3>
      <table class="m-tb"><tr><th>粉丝</th><th>关注时间</th><th>从哪关注的</th><th></th></tr>
        ${fan(U.ken, '今天 17:42', '店铺页', ' <i class="f-tag rd">新</i>')}${fan(U.wu, '今天 12:05', '广场动态“周五卤肉饭加量不加价”', ' <i class="f-tag rd">新</i>')}${fan(U.yu, '昨天 20:31', '推荐关注')}${fan(U.maria, '12 月 19 日', '广场动态“圣诞套餐今天开始预订”')}${fan(U.jie, '12 月 2 日', '粉丝群里点头像（资料卡）')}</table>
      <span class="m-hint">${il(I.lock(12))} 只显示社区昵称、头像、等级。<b>没有手机号，不能导出</b>；看不到粉丝还关注了哪些别的店。</span></div></div>`
  const right = `<div style="display:grid;gap:12px;align-content:start">
    <div class="m-box" style="position:relative">${mka(4, 'right:-12px;left:auto;top:-12px')}<h3>写动态的时候</h3>
      <div class="m-in ta" style="min-height:70px;color:#2f1810">周五卤肉饭加量不加价！今天的肉比上周多一倍 😋</div>
      <div class="f-why" style="margin:0"><span class="ic">${I.users(16)}</span><span><b>粉丝 2,345 人</b>会在“关注”里看到这条，不占每天进广场的 1 条。</span></div>
      <div style="display:flex;gap:8px;justify-content:flex-end"><span class="btn">存草稿</span><span class="btn pri">发布</span></div></div>
    <div class="m-box" style="position:relative">${mka(5, 'right:-12px;left:auto;top:-12px')}<h3>${I.gift(16)} 关注礼 <span class="m-tag gr">第三批再做</span></h3>
      <div class="m-kv"><span>给新粉丝</span><b>满 200 减 20 的券 1 张</b><span>每位顾客</span><b>每个品牌只领一次</b><span>取消再关注</span><b>不再给</b></div>
      <span class="m-hint am">涉及优惠券，上线前按金额验算文档（PRICING_CHECK）验算。</span></div>
    <div class="m-box"><h3>每条动态的数据多一列</h3>
      <table class="m-tb"><tr><th>动态</th><th class="num">广场看过</th><th class="num">关注页看过</th><th class="num">带来订单</th></tr>
        <tr><td>周五卤肉饭加量不加价</td><td class="num">1,240</td><td class="num"><b>860</b></td><td class="num">37</td></tr>
        <tr><td>圣诞套餐今天开始预订</td><td class="num">3,480</td><td class="num"><b>1,120</b></td><td class="num">64</td></tr></table></div>
    <div class="m-box"><h3>店铺自己</h3><span class="m-hint" style="font-size:13px">第一版店铺<b>只被关注，不主动关注别人</b>。想关注别的店或顾客，用自己的顾客账号。</span></div></div>`
  return board('商家后台：店铺动态 → 粉丝',
    '店铺原来只知道“被收藏了多少次”。现在收藏并进关注，后台多一个“粉丝”标签：有多少粉丝、从哪来的、哪条动态带来的。',
    `<div style="display:flex;justify-content:center"><div class="screenwrap"><div class="desk" style="width:1640px;height:905px">${nav}<div class="main"><div class="phead"><h1>店铺动态</h1><span class="sub">马卡蒂小馆 · 这个品牌一共 2,345 位粉丝，其中 1,102 位是从本店关注的</span><span class="sp"></span><span class="hbtn" style="background:var(--red,#a02c20);color:#fff">${I.pen(14)} 写动态</span></div>
      <div class="tabs" style="padding:0;flex:none"><span>动态</span><span>数据</span><span class="on">粉丝 <b>3</b></span><span>群动态</span><span>设置</span></div>
      <div style="display:grid;grid-template-columns:minmax(0,1fr) 380px;gap:14px;flex:1;min-height:0">${left}${right}</div></div></div></div></div>` +
    notes(['<b>四个数</b>：粉丝总数按品牌算（连锁按总部品牌合计），30 天新增、取消，和“关注”页里看过动态的人次（GS73、GS76、GS78）。',
      '<b>折线</b>：每天新增和取消。哪天发了什么动态涨得多，一眼能看出来。',
      '<b>粉丝列表</b>：昵称、头像、等级、关注时间、从哪来；点开是现有的“商家看顾客”资料卡。没有手机号、不能导出（GS70、GS74）。',
      '<b>写动态时的提示</b>：告诉店主这条有多少粉丝会看到，而且不占每天进广场的 1 条（GS75）。',
      '<b>关注礼</b>放第三批：给新粉丝一张券，每人每个品牌只领一次。这是整个方案里唯一碰金额的地方，要按 PRICING_CHECK 验算（GS77）。',
      '新粉丝不逐个通知店主，标签上一个红点，每周汇总里写“本周新增粉丝 N、取消 N”（GS63）。'], 'max-width:1280px'))
}

// ================= 第 9 张：平台后台 → 社区管理 → 关注 =================
function s9() {
  const nav = `<div class="nav"><div class="store">平台后台</div><div class="who"><i>管理员</i> admin</div>
    <a>首页</a><a>商户</a><a>订单</a><a class="on">社区管理</a><a class="sub">待审</a><a class="sub">举报</a><a class="sub">热度和跨地区</a><a class="sub" style="color:#fff;font-weight:700">关注<i class="new">新</i></a><a class="sub">活动</a><a class="sub">房屋</a><a class="sub">广场城市</a><a>设置</a></div>`
  const r = (t, s, v, u = '') => `<span>${t}${s ? `<small>${s}</small>` : ''}</span><span class="m-in">${v}${u ? `<span class="u">${u}</span>` : ''}</span>`
  const set = `<div class="m-box" style="position:relative">${mka(1, 'left:-12px;top:-12px')}<h3>设置 <small>改了马上生效，每次修改留记录</small></h3>
    <div class="f-rule">${r('每人最多关注', '人和店合计', '2000', '个')}${r('每天最多新关注', '', '100', '个')}${r('新号每天最多新关注', '注册不满 7 天算新号', '20', '个')}${r('一小时最多新关注', '', '30', '个')}${r('特别关注最多', '', '20', '个')}</div>
    <div style="height:1px;background:var(--line2)"></div>
    <div class="f-rule">${r('“推荐”里每 6 条混几条关注的', '0 就是不混', '2', '条')}${r('混进来的动态最多多久以前发的', '', '72', '小时')}${r('“关注”页看多少天以内的', '', '30', '天')}${r('特别关注每天最多推送', '晚上 10 点到早上 8 点不推', '3', '条')}</div>
    <div style="height:1px;background:var(--line2)"></div>
    <div style="display:flex;align-items:center;gap:10px;font-size:13.5px;color:#2f1810"><span style="flex:1">暂停新的关注<small style="display:block;color:var(--muted);font-size:12px">紧急开关。已有的关系和“关注”页照常</small></span>${sw(false)}</div>
    <div style="display:flex;justify-content:flex-end"><span class="btn pri">保存</span></div></div>`
  const sus = `<div class="m-box" style="position:relative">${mka(2, 'left:-12px;top:-12px')}<h3>可疑的涨粉 <span class="m-tag am">2 个等处理</span><small>不告诉本人；数字先照常显示</small></h3>
    <table class="m-tb"><tr><th>账号</th><th>粉丝变化</th><th>为什么可疑</th><th style="width:210px"></th></tr>
      <tr><td><span style="display:flex;gap:8px;align-items:center">${av(U.bbq, 30)}<b style="font-weight:600">老街烧烤</b><i class="f-biz">商家</i></span></td><td>昨天 <b>+412</b><small>平时每天 +6 左右</small></td><td>新粉丝里 83% 注册不到 3 天，没发过言、没下过单</td><td class="num"><span class="btn">没问题</span> <span class="btn pri">认定刷粉</span></td></tr>
      <tr><td><span style="display:flex;gap:8px;align-items:center">${av({ c: '#6b7280', l: 'K' }, 30)}<b style="font-weight:600">小K探店</b><i class="f-lv">Lv1</i></span></td><td>今天 <b>+180</b><small>账号注册 2 天</small></td><td>62 个账号互相关注，都是同一小时内注册的</td><td class="num"><span class="btn">没问题</span> <span class="btn pri">认定刷粉</span></td></tr></table>
    <span class="m-hint">认定刷粉：这批粉丝不算进数字，这个账号 30 天不进推荐关注；记成平台处理记录，本人收到通知，可以申诉。</span>
    <h3 style="margin-top:4px">${mk(3)}被举报“反复关注骚扰我” <span class="m-tag red">1</span></h3>
    <table class="m-tb"><tr><th>账号</th><th>做了什么</th><th style="width:300px"></th></tr>
      <tr><td><span style="display:flex;gap:8px;align-items:center">${av({ c: '#8b5e3c', l: '匿' }, 30)}<b style="font-weight:600">用户 8821</b><i class="f-lv">Lv1</i></span></td><td>3 天里对同一个人关注又取消 7 次，被 2 个人举报</td><td class="num"><span class="btn">不处理</span> <span class="btn">7 天不能关注别人</span> <span class="btn pri">30 天</span></td></tr></table></div>`
  const data = `<div class="m-box" style="position:relative">${mka(4, 'left:-12px;top:-12px')}<h3>数据 <small>菲律宾 · 最近 7 天</small></h3>
    <div class="f-kpi" style="grid-template-columns:repeat(5,1fr)"><div><b>186,420</b><span>关注关系（条）</span></div><div><b>2,310</b><span>平均每天新增</span></div><div><b>9,840</b><span>每天打开“关注”页的人</span></div><div><b>18.4%</b><span>“推荐”里关注内容的点开率<br>（本城其他内容 11.2%）</span></div><div><b>1,264</b><span>关注后 7 天内在那家店下单的人</span></div></div>
    <span class="m-hint">${il(I.lock(12))} 平台<b>不能改任何账号的数字，不能替人加粉丝</b>，不卖推荐位。查看某个人的关注列表、粉丝列表要留痕。</span></div>`
  return board('平台后台：社区管理 → 关注',
    '平台能调上限和混排的数量、处理可疑的涨粉和骚扰、看整体数据。（设置、可疑、数据是三个标签，这里画在一张图上。）',
    `<div style="display:flex;justify-content:center"><div class="screenwrap"><div class="desk" style="width:1640px;height:770px">${nav}<div class="main"><div class="phead"><h1>关注</h1><span class="sub">菲律宾 · 关注关系 186,420 条 · 其中关注店铺 121,300 条、关注顾客 65,120 条</span></div>
      <div class="tabs" style="padding:0;flex:none"><span class="on">可疑 <b>3</b></span><span>设置</span><span>数据</span></div>
      <div style="display:grid;grid-template-columns:440px minmax(0,1fr);gap:14px;flex:1;min-height:0;align-items:start">${set}<div style="display:grid;gap:14px">${sus}${data}</div></div></div></div></div></div>` +
    notes(['<b>设置</b>：上限、每天和每小时的数量、特别关注的个数、“推荐”里混几条、多久以内的动态、关注页看多少天、每天推送几条，都能改（GS80）；紧急开关“暂停新的关注”（GS85）。',
      '<b>可疑的涨粉</b>：粉丝一天涨很多，而新粉丝大多是新号、没发过言、没下过单，或一批账号互相关注。写清楚为什么可疑；点“没问题”放过，点“认定刷粉”这批不算数（GS81、GS82）。',
      '<b>骚扰</b>：举报原因里多一条“反复关注骚扰我”；平台可以让一个账号 7 天或 30 天不能关注别人（GS72、GS83）。',
      '<b>数据</b>：关系总数、每天新增、关注页打开人数、关注内容在“推荐”里的点开率、关注后下单的人数。平台不能改数字（GS84）。'], 'max-width:1280px'))
}
