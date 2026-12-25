// 手机版四张：关注页、动态页、主页和店铺页、列表和隐私。

// 关注页顶上的头像行
const strip = () => `<div class="f-strip">${who(U.mk, { new: 1, star: 1, nm: '马卡蒂小馆' })}${who(U.maria, { new: 1 })}${who(U.jie, { new: 1 })}${who(U.xiang, { nm: '一品湘' })}
  <span class="f-who"><span class="all">全部</span><b>128</b></span></div>`
const chips = (on = 0) => `<div class="f-chipbar">${['全部', '人', '店铺', '特别关注'].map((t, i) => `<span class="${i === on ? 'on' : ''}">${t}</span>`).join('')}<span class="r">关注列表${I.chev(12)}</span></div>`
const P = {
  mk: () => post(U.mk, { star: 1, when: '12 分钟前 · Makati · 0.8 公里', tx: '周五卤肉饭加量不加价！今天的肉比上周多一倍 😋 晚上 8 点前下单送例汤。', med: cv('🍛', 'or'), att: `<span class="ic">券</span><span>满 300 减 30<small>今天 23:59 前 · 还剩 46 张</small></span><span class="go f-btn sm">领取</span>`, likes: 86, cms: 12, liked: 1 }),
  maria: () => post(U.maria, { when: '1 小时前 · Makati', tag: '求推荐', tx: '有人知道马卡蒂附近哪家奶茶不太甜吗？三分糖还是齁，求推荐～', likes: 9, cms: 5, cm: [['小雨', '茶里的茉莉奶绿可以做无糖'], ['阿杰', 'Legaspi 那家手打柠檬茶，酸的']], cmMore: 5 }),
  jie: () => post(U.jie, { when: '今天 15:20 · BGC', tag: '晒单 · 老街烧烤', tagc: 'rd', tx: '周末和朋友去 BGC 吃了一圈，这家的炸鸡排是我心中第一。', g: 'g3', med: cv('🍗', 'br') + cv('🍢', 'or') + cv('🍺', 'cr'), likes: 31, cms: 4 }),
  may: () => post(U.may, { when: '昨天 21:05 · Cebu · 572 公里', tx: '剁椒鱼头真的绝了！辣得很香，鱼肉超嫩，剩下的汤汁拌面一绝。', med: cv('🐟', 'red', 'height:150px'), likes: 128, cms: 41 }),
}

function s2() {
  const a = `${ptop('fo')}${col(`${strip()}${chips()}<div class="f-feed">${P.mk()}${P.maria()}</div><span class="z-fab" style="bottom:20px">${I.pen(15)}发言</span>`)}${tabbar(1)}`
  const b = `${ptop('fo')}${col(`<div class="f-feed" style="padding-top:0">${post(U.jie, { when: '今天 15:20 · BGC', tag: '晒单 · 老街烧烤', tagc: 'rd', tx: '周末和朋友去 BGC 吃了一圈，这家的炸鸡排是我心中第一。', likes: 31, cms: 4, st: 'border-top:0' })}<div class="f-fold">${av(U.jie, 20)}阿杰 今天还发了 2 条 ${I.chev(12)}</div>
      <div class="f-line">上次看到这里</div>
      <div class="f-post" style="padding-bottom:8px"><div class="hd">${av(U.xiang, 40)}<span class="nm"><b>一品湘 ${lv(U.xiang)}</b><small>12 月 23 日 · Makati · 2.1 公里</small></span></div><div class="tx" style="color:#7b6657">圣诞套餐今天开始预订……</div></div>
      <div class="f-done"><span class="ck">${I.check(20)}</span><b>都看完了</b><span>你关注的人和店最近 30 天的动态就这些</span></div>
      <div style="padding:6px 12px 0"><div class="f-box"><h5>推荐关注 <small>不读通讯录</small><span class="r">换一批</span></h5>
        ${li(U.chen, '本城 · 最近常发探店', fb('add', 'sm'), { z: 38 })}${li(U.bbq, '你下过 3 次单', fb('add', 'sm'), { z: 38 })}${li(U.ken, '关注了你', fb('back', 'sm'), { z: 38 })}</div></div></div>`)}${tabbar(1)}`
  const c = `${ptop('fo')}${col(`<div style="display:grid;justify-items:center;gap:6px;padding:22px 26px 12px;text-align:center"><span style="width:64px;height:64px;border-radius:50%;background:#fbe7b3;color:#8a5a12;display:grid;place-items:center">${I.users(32)}</span>
      <b style="font-size:16.5px;color:#2f1810">还没有关注任何人</b><span style="font-size:13px;color:var(--muted);line-height:1.6">关注喜欢的人和店，他们的新动态会按时间出现在这里，不管在哪个城市。</span></div>
      <div style="padding:0 12px"><div class="f-box"><h5>推荐关注<span class="r">换一批</span></h5>
        ${li(U.mk, '你下过 5 次单 · 粉丝 2,345', fb('add', 'sm'))}${li(U.maria, '本城 · 最近常发探店 · 粉丝 1,024', fb('add', 'sm'))}${li(U.cha, '你在它的粉丝群里', fb('add', 'sm'))}${li(U.chen, '你赞过 TA 的动态', fb('add', 'sm'))}${li(U.ken, '关注了你', fb('back', 'sm'))}</div></div>
      <div class="f-hint">${I.lock(13)}<span>我们不会读你的通讯录，也不会替你关注任何人。推荐只看站内公开的信息；每个都可以点“不感兴趣”。</span></div>
      <div style="padding:2px 12px"><span class="cbtn" style="height:40px;font-size:14px">去“动态”逛逛</span></div>`)}${tabbar(1)}`
  return board('手机版“关注”页（广场第一个频道）',
    '我关注的人和店发的动态，只按时间排，不看地区。顶上一排头像（有新动态的带金圈、特别关注带星），下面单列大卡：全文、大图、视频、券卡，点赞评论就在卡片下面。',
    `<div class="f-row3">${phone(a, '<b>① 有新动态</b>：头像行、筛选“全部 · 人 · 店铺 · 特别关注”，右边进关注列表；店铺的动态带券卡和“进店”（GS21–GS27）。')}
      ${phone(b, '<b>② 往下翻</b>：同一个人连发折成“还发了 2 条”；一条线“上次看到这里”；30 天内看完了就写“都看完了”，下面接推荐关注（GS28、GS29）。')}
      ${phone(c, '<b>③ 还没关注任何人</b>：一句说明加推荐关注，每个写为什么推荐；不读通讯录、不自动关注（GS30、GS55、GS56）。')}</div>`)
}

// ================= 第 3 张：动态页 =================
const feedHead = () => `<div style="display:flex;align-items:center;gap:8px;padding:10px 12px 0"><div class="f-seg"><span class="on">推荐</span><span>最新</span><span>${I.flame(11)} 热门</span></div><span style="margin-left:auto;font-size:11.5px;color:#8a5a12">◎ 中心 100 公里内</span></div>`
const ministrip = () => `<div class="f-strip mini"><span class="lb">关注的人<br>有新动态</span>${who(U.mk, { new: 1, z: 34, nm: '小馆' })}${who(U.maria, { new: 1, z: 34 })}${who(U.jie, { new: 1, z: 34 })}${who(U.may, { new: 1, z: 34 })}<span class="go">全部 4 ${I.chev(11)}</span></div>`
const topics = () => `<div class="f-chipbar" style="padding:8px 12px 0">${['全部', '晒单', '求推荐', '新店', '优惠', '商家动态'].map((t, i) => `<span class="${i ? '' : 'on'}" style="${i ? 'border:0;background:none;padding:4px 6px' : ''}">${t}</span>`).join('')}</div>`
const detailBody = (btn, extra = '') => `<div class="f-post" style="border-top:0;gap:10px"><div class="hd">${av(U.chen, 42)}<span class="nm"><b>陈太太 ${lv(U.chen)}</b><small>3 小时前 · Makati · 粉丝 318</small></span>${btn}</div>
    <div class="tx">周末带家人去吃海鲜，蒜蓉虾很新鲜，老板还送了一碟花生。人均 600 左右，四个人吃得很饱。</div>
    <div class="f-med g1">${cv('🦐', 'bl', 'height:170px')}</div>
    <div class="f-att">${av(U.sea, 34)}<span>海港海鲜 · 已下单<small>Makati 分店 · 1.6 公里</small></span><span class="go f-btn on sm">进店看看</span></div>
    <div class="f-act"><span>${I.heart(17)}34</span><span>${I.cmt(17)}6</span><span>${I.share(17)}分享</span></div></div>${extra}
  <div style="padding:8px 14px 4px;font-size:13px;color:#2f1810;font-weight:700;display:flex">TA 的其他动态<span style="margin-left:auto;font-weight:400;color:var(--muted)">${go('看主页')}</span></div>
  <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:6px;padding:0 14px">${cv('🥟', 'cr', 'height:84px;border-radius:8px;font-size:36px')}${cv('🍲', 'or', 'height:84px;border-radius:8px;font-size:36px')}${cv('🍰', 'pk', 'height:84px;border-radius:8px;font-size:36px')}</div>`

function s3() {
  const L = card(U.maria, { fo: 1, em: '🧋', g: 'cr', h: 120, t: '马卡蒂哪家奶茶不太甜？求推荐～', loc: 'Makati · 0.6 公里', n: 9 })
    + card(U.may, { fo: 1, hl: 1, em: '🐟', g: 'red', h: 150, t: '剁椒鱼头真的绝了！辣得很香，鱼肉超嫩', loc: '来自 Cebu · 572 公里', far: 1, n: 128 })
    + card(U.wu, { em: '🍢', g: 'or', h: 110, t: '夜市新开的烤串摊，羊肉串 25 比索一串', loc: 'Makati · 3 公里', n: 21 })
  const R = card(U.jie, { t: 'Makati 哪里能买到老干妈和火锅底料？', loc: 'Makati · 1.2 公里', n: 12 })
    + card(U.xiang, { em: '🍲', g: 'br', h: 126, t: '圣诞套餐今天开始预订，四人份送甜品', loc: 'Makati · 2.1 公里', n: 52 })
    + card(U.yu, { hot: 1, em: '🍓', g: 'pk', h: 132, t: '碧瑶草莓园 12 月开园，附上山路线', loc: '来自碧瑶 · 250 公里', far: 1, n: 365 })
  const a = `${ptop('fd', true)}${col(`${feedHead()}${ministrip()}${topics()}<div class="f-wf"><div>${L}</div><div>${R}</div></div><span class="z-fab" style="bottom:20px">${I.pen(15)}发言</span>`)}${tabbar(1)}`
  const b = `${wbar('动态', `<span class="ic">${I.dots()}</span>`)}${col(detailBody(fb('add')) + '', 'background:#fffdf8')}
    <div style="flex:none;display:flex;gap:10px;align-items:center;padding:8px 14px 26px;border-top:1px solid var(--line);background:#fffdf8"><span style="flex:1;height:36px;border-radius:18px;background:#f2e9db;color:#a8927f;display:flex;align-items:center;padding:0 14px;font-size:13.5px">说点什么…</span><span style="color:#6b5a4c;display:flex;gap:4px;align-items:center">${I.heart(20)}34</span></div>`
  const c = `${wbar('动态', `<span class="ic">${I.dots()}</span>`)}${col(detailBody(`<span class="f-btn on">已关注 ${I.dn(12)}</span>`) + `
    <div class="f-menu" style="right:12px;top:54px"><span><span style="color:#e2a93b;display:inline-flex">${I.starf(16)}</span>设为特别关注</span><span class="bad">${I.x(15)}取消关注</span></div>`, 'background:#fffdf8')}
    <div class="f-toast"><span>已关注，TA 的新动态会出现在“关注”里。可以设成特别关注，发新动态会提醒你。</span></div>
    <div style="flex:none;display:flex;gap:10px;align-items:center;padding:8px 14px 26px;border-top:1px solid var(--line);background:#fffdf8"><span style="flex:1;height:36px;border-radius:18px;background:#f2e9db;color:#a8927f;display:flex;align-items:center;padding:0 14px;font-size:13.5px">说点什么…</span><span style="color:#6b5a4c;display:flex;gap:4px;align-items:center">${I.heart(20)}34</span></div>`
  return board('手机版“动态 · 推荐”：关注的人混在本城内容里',
    '“动态”的标签变成 推荐 · 最新 · 热门（“关注”成了左边的频道，有新动态时亮一个点）。“推荐”里每 6 条最多 2 条是我关注的人和店最近 72 小时发的，不看地区，左上角标“关注”；“最新”“热门”不混。',
    `<div class="f-row3">${phone(a, '<b>① 推荐</b>：顶上一行“关注的人有新动态”（没有新的就不出现）；带“关注”标记的卡片有本城的，也有 572 公里外的；“热门”是原来的外地热门（GS38–GS44）。')}
      ${phone(b, '<b>② 动态详情</b>：作者一行右边是关注按钮，旁边写粉丝数；下面多“TA 的其他动态”（GS45）。')}
      ${phone(c, '<b>③ 点了关注</b>：按钮变“已关注”，底部提示一句；点“已关注”出小菜单：设为特别关注、取消关注（GS46、GS49）。')}</div>`)
}

// ================= 第 4 张：个人主页、店铺页、资料卡 =================
function s4() {
  const nums = (a, b, c, la = '关注', lb = '粉丝', lc = '获赞') => `<div class="f-nums"><span><b>${a}</b>${la}</span><span><b>${b}</b>${lb}</span><span><b>${c}</b>${lc}</span></div>`
  const a = `${sbar('onimg')}
    <span style="position:absolute;left:12px;top:46px;color:#fff;z-index:6">${I.back()}</span><span style="position:absolute;right:14px;top:48px;color:#fff;z-index:6">${I.dots(20)}</span>
    ${col(`<div class="f-cover" style="background:${G.cr}"><span style="position:relative">🧋</span></div>
    <div style="background:#fffdf8;padding:0 16px 12px;display:grid;gap:9px;position:relative">
      <span style="position:absolute;right:16px;top:-36px;box-shadow:0 0 0 3px #fffdf8;border-radius:16px;display:inline-grid;z-index:2">${av({ ...U.maria, s: 1 }, 68)}</span>
      <div style="padding-top:12px;display:grid;gap:4px"><b style="font-size:18px;color:#2f1810;display:flex;gap:6px;align-items:center">Maria 爱吃辣 ${lv(U.maria)}</b><span style="font-size:12.5px;color:var(--muted);display:flex;gap:4px;align-items:center">辣不怕，只怕不够辣 🌶 · ${I.pin(11)}马尼拉</span></div>
      ${nums('128', '1,024', '3,560')}
      <div style="display:grid;grid-template-columns:1fr 96px;gap:8px">${fb('add', 'lg')}<span class="f-btn qt lg">私聊</span></div>
      <span style="font-size:11.5px;color:var(--quiet)">TA 的关注和粉丝列表没有公开，只能看到数字</span></div>
    <div class="f-tabs" style="background:#fffdf8"><span class="on">动态<small>12</small></span><span>二手闲置<small>2</small></span></div>
    <div style="background:#fffdf8;flex:1">
      <div class="f-day"><b>今天</b><div class="it t">有人知道马卡蒂附近哪家奶茶不太甜吗？求推荐～</div></div>
      <div class="f-day"><b>18<small>12月</small></b><div class="it">${cv('🍗', 'br')}<span>周末和朋友去 BGC 吃了一圈，这家的炸鸡排是我心中第一<small>共 6 张</small></span></div></div>
      <div class="f-day"><b>12<small>12月</small></b><div class="it">${cv('🍜', 'or', '', vid('0:24'))}<span>牛肉面的汤底熬了 8 小时，看这个颜色就知道<small>视频</small></span></div></div>
      <div class="f-day"><b>5<small>12月</small></b><div class="it t">Legaspi 周日市集的烤玉米摊又回来了，早上 9 点前去不用排队。</div></div>
      <div class="f-day"><b>28<small>11月</small></b><div class="it">${cv('🌶', 'red')}<span>自己做的剁椒酱，辣度五颗星，想要的群里说<small>共 3 张</small></span></div></div></div>`, 'background:#fffdf8')}`
  const b = `${sbar()}<div class="qibao" style="flex:none;padding:6px 14px 12px;color:#fff6e3;display:flex;align-items:center;gap:10px"><span>${I.back()}</span><span style="flex:1;height:32px;border-radius:16px;background:rgba(255,246,227,.16);display:flex;align-items:center;gap:6px;padding:0 12px;font-size:13px">${I.search(15)}搜商品</span><span>${I.share(19)}</span></div>
    ${col(`<div style="background:#fffdf8;margin:10px 12px 0;border-radius:14px;padding:12px;display:grid;gap:9px;box-shadow:0 1px 3px rgba(80,40,10,.08)">
      <div style="display:flex;gap:10px;align-items:center">${av(U.mk, 54)}<span style="flex:1;display:grid;gap:2px"><b style="font-size:17px;color:#2f1810;display:flex;gap:6px;align-items:center">马卡蒂小馆 ${lv(U.mk)}</b><span style="font-size:12px;color:var(--muted)">★ 4.8 · 月售 1,200+ · <span style="color:#1f7a46;font-weight:700">营业中</span></span></span><span class="f-btn on">${I.check(13)}已关注</span></div>
      ${nums('2,345', '86', '5,210', '粉丝', '动态', '获赞')}
      <span style="font-size:11.5px;color:var(--quiet)">原来的“收藏”就是这个按钮；关注以后，这家店的每条动态都在“关注”里</span></div>
    <div class="f-tabs" style="margin-top:10px"><span>点单</span><span>评价<small>312</small></span><span class="on">动态<small>86</small></span></div>
    <div class="f-feed">${post(U.mk, { when: '12 分钟前', tx: '周五卤肉饭加量不加价！今天的肉比上周多一倍 😋', med: cv('🍛', 'or', 'height:150px'), likes: 86, cms: 12, st: 'border-top:0', noshop: 1 })}</div>`)}
    <div style="flex:none;display:flex;align-items:center;gap:10px;padding:8px 14px 24px;background:#2f1810;color:#fff6e3;font-size:13px"><span style="flex:1">购物篮是空的</span><span class="f-btn dis" style="height:34px">去结算</span></div>`
  const chat = `${sbar()}<div class="qibao" style="flex:none;padding:6px 14px 12px;color:#fff6e3;display:flex;align-items:center;gap:10px"><span>${I.back()}</span><b style="flex:1;font-size:15.5px">马卡蒂小馆粉丝福利群 <small style="font-weight:400;opacity:.8">128 人</small></b>${I.dots()}</div>
    <div style="flex:1;background:#f4ece0;padding:12px;display:grid;gap:12px;align-content:start;font-size:14px">
      <div style="display:flex;gap:8px">${av(U.mk, 36)}<span style="background:#fffdf8;border-radius:12px;padding:8px 11px;max-width:230px">大家中午好～今天卤肉饭加量不加价！</span></div>
      <div style="display:flex;gap:8px"><span style="box-shadow:0 0 0 2.5px #e2572b;border-radius:50%;display:inline-grid">${av(U.jie, 36)}</span><span style="background:#fffdf8;border-radius:12px;padding:8px 11px">周五试吃几点开始呀？</span></div></div>`
  const c = `${chat}<div class="mask"></div><div class="sheet" style="gap:11px;grid-template-columns:minmax(0,1fr)"><span class="grip"></span>
      <div style="display:flex;gap:11px;align-items:center">${av(U.jie, 54)}<span style="flex:1;display:grid;gap:3px"><b style="font-size:17px;color:#2f1810;display:flex;gap:6px;align-items:center">阿杰 ${lv(U.jie)}</b><span style="font-size:12px;color:var(--muted);display:flex;gap:6px;align-items:center">粉丝 56 <i class="f-tag rd">关注了你</i></span></span><span style="color:#b3a291">${I.x(18)}</span></div>
      <div style="background:#fff;border:1px solid var(--line);border-radius:10px;padding:8px 11px;font-size:13px;color:#5b4638">“周末到处找吃的”</div>
      <div style="display:flex;gap:6px;align-items:center"><span style="font-size:12px;color:var(--muted);width:56px;flex:none;line-height:1.3">TA 的动态<br>23 条</span>${cv('🍗', 'br', 'width:52px;height:52px;border-radius:8px;font-size:26px')}${cv('🍢', 'or', 'width:52px;height:52px;border-radius:8px;font-size:26px')}${cv('🍺', 'cr', 'width:52px;height:52px;border-radius:8px;font-size:26px')}${cv('🍜', 'pk', 'width:52px;height:52px;border-radius:8px;font-size:26px', '<span class="play" style="transform:scale(.6)"></span>')}<span style="color:#b3a291">${I.chev(14)}</span></div>
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px"><span class="cbtn">看 TA 的主页</span><span class="cbtn pri">回关</span></div>
      <div style="display:flex;justify-content:center;gap:14px;font-size:13px;color:#6b5a4c"><span>私聊</span><span style="color:#d9c9b4">|</span><span>不看 TA 的消息</span><span style="color:#d9c9b4">|</span><span>举报</span><span style="color:#d9c9b4">|</span><span style="color:#b42318">拉黑</span></div>
      <span style="text-align:center;font-size:11.5px;color:var(--quiet)">拉黑会同时解除你们之间的关注，不会通知对方</span></div>`
  return board('个人主页、店铺页、资料卡：数字和关注按钮',
    '个人主页一行“关注 · 粉丝 · 获赞”，店铺是“粉丝 · 动态 · 获赞”。数字谁都能看；关注列表和粉丝列表默认只有本人能看。店铺原来的“收藏”改叫“关注”，是同一个按钮。',
    `<div class="f-row3">${phone(a, '<b>① 个人主页</b>：封面、签名、时间线不变；加三个数字和整行的关注按钮；互相关注或同在一个群才有“私聊”（GS15–GS17、GS48）。', 'dk')}
      ${phone(b, '<b>② 店铺页</b>：“收藏”改成“关注”，店铺信息里写粉丝数；“动态”标签顶上是粉丝 · 动态 · 获赞（GS3、GS50）。', 'lt')}
      ${phone(c, '<b>③ 资料卡</b>：点任何头像弹出来的卡上多粉丝数和关注按钮；对方已经关注了我，按钮写“回关”（GS51、GS52）。')}</div>`)
}

// ================= 第 5 张：关注列表、粉丝列表、隐私设置 =================
function s5() {
  const tabs = on => `<div class="f-tabs">${[['关注的人', 86], ['关注的店', 42], ['粉丝', '1,024']].map(([t, n], i) => `<span class="${i === on ? 'on' : ''}">${t}<small>${n}</small></span>`).join('')}</div>`
  const star = on => `<span class="star ${on ? 'on' : ''}">${on ? I.starf(19) : I.star(19)}</span>`
  const both = '<i class="f-tag ok">互相关注</i>'
  const a = `${wbar('关注列表')}${tabs(0)}${col(`<div class="f-search">${I.search(15)}搜名字</div>
      <div style="display:flex;gap:14px;padding:8px 16px 4px;font-size:12.5px;color:var(--muted)"><b style="color:#a02c20">最近关注</b><span>最近发过动态</span><span style="margin-left:auto">特别关注 3 / 20</span></div>
      <div class="f-list">${li(U.maria, '辣不怕，只怕不够辣 🌶 · 1 小时前发过', `${star(1)}${fb('both', 'sm')}`, { tag: '' })}
        ${li(U.may, '宿务生活 · 海鲜和潜水 · 昨天发过', `${star(0)}${fb('on', 'sm')}`)}
        ${li(U.jie, '周末到处找吃的 · 今天发过 3 条', `${star(1)}${fb('both', 'sm')}`)}
        ${li(U.chen, '两个娃的妈，会做饭也爱探店', `${star(0)}${fb('on', 'sm')}`)}
        ${li(U.yu, '奶茶三分糖 · 12 月 20 日发过', `${star(0)}${fb('on', 'sm')}`)}
        ${li(U.zhou, 'TA 没有公开主页，看不到动态', `${star(0)}${fb('on', 'sm')}`, { dim: 1 })}</div>
      <div class="f-hint">${I.lock(13)}<span>这个列表只有你能看到。想让别人也能看，到“隐私设置”里打开。</span></div>`)}`
  const b = `${wbar('关注列表')}${tabs(2)}${col(`<div class="f-search">${I.search(15)}搜名字</div>
      <div class="f-list" style="margin-top:8px">${li(U.ken, 'BGC 上班 · 今天关注了你', `<span class="x">移除</span>${fb('back', 'sm')}`, { tag: '<i class="f-tag rd">新</i>' })}
        ${li(U.wu, '今天关注了你', `<span class="x">移除</span>${fb('back', 'sm')}`, { tag: '<i class="f-tag rd">新</i>' })}
        ${li(U.jie, '周末到处找吃的', `<span class="x">移除</span>${fb('both', 'sm')}`)}
        ${li(U.maria, '辣不怕，只怕不够辣 🌶', `<span class="x">移除</span>${fb('both', 'sm')}`)}
        ${li(U.yu, '奶茶三分糖', `<span class="x">移除</span>${fb('on', 'sm')}`)}</div>`)}
    <div class="mask"></div><div class="sheet" style="gap:10px"><span class="grip"></span><h4>移除这位粉丝？</h4>
      <div style="display:flex;gap:10px;align-items:center;justify-content:center">${av(U.wu, 40)}<b style="font-size:15px;color:#2f1810">吴先生</b></div>
      <span style="text-align:center;font-size:13px;color:var(--muted);line-height:1.6">移除以后 TA 不再关注你，<b style="color:#2f1810">不会通知 TA</b>。<br>TA 以后还能再关注；不想被 TA 关注可以拉黑。</span>
      <div class="cbtns"><span class="cbtn">取消</span><span class="cbtn pri">移除</span></div><span style="text-align:center;font-size:13px;color:#b42318">拉黑 TA</span></div>`
  const row = (t, s, r, nw = 1) => `<div><span class="g">${t}${nw ? '<i class="nw">新</i>' : ''}<small>${s}</small></span>${r}</div>`
  const c = `${wbar('隐私设置')}${col(`<div class="f-sh">谁能看我的主页</div>
      <div class="f-set">${row('谁能看我的主页', '设成“仅自己”就不能被关注', `<span class="v">所有人 ${I.chev(11)}</span>`, 0)}${row('显示城市', '', sw(true), 0)}</div>
      <div class="f-sh">关注</div>
      <div class="f-set">${row('允许别人关注我', '关了以后没人能新关注你，已有的粉丝不变', sw(true))}
        ${row('公开我的关注和粉丝列表', '关着的时候别人只看得到数字', sw(false))}
        ${row('把我推荐给别人', '只有发过公开动态的人才会被推荐', sw(true))}
        ${row('新粉丝通知', '合并成一条，不推送', sw(true))}</div>
      <div class="f-sh">特别关注的新动态</div>
      <div class="f-set">${row('发新动态时提醒我', '每天最多 3 条，晚上 10 点到早上 8 点不提醒', sw(true))}</div>
      <div class="f-sh">其他</div>
      <div class="f-set">${row('让店铺看我的动态', '', sw(true), 0)}${row('允许群友和互相关注的人私聊我', '', sw(true), 0)}${row('黑名单', '', `<span class="v">2 人 ${I.chev(11)}</span>`, 0)}</div>`)}`
  return board('关注列表、粉丝列表、隐私设置',
    '列表从关注页右上角进：关注的人 · 关注的店 · 粉丝。能搜索、设特别关注、取消关注；粉丝能回关、移除（不通知对方）。隐私设置里加四项，列表默认只有自己能看。',
    `<div class="f-row3">${phone(a, '<b>① 关注的人</b>：星标是特别关注（最多 20 个）；“互相关注”有标记；主页“仅自己”的灰着（GS33、GS34、GS6）。')}
      ${phone(b, '<b>② 粉丝</b>：新来的带“新”；每行能回关、移除。移除不通知对方（GS35、GS8）。')}
      ${phone(c, '<b>③ 隐私设置</b>：带“新”的是这次加的。允许别人关注我、公开列表（默认关）、把我推荐给别人、新粉丝通知；特别关注的提醒（GS62、GS66）。')}</div>`)
}
