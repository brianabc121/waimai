const I = {
  s:'<circle cx="10.5" cy="10.5" r="6.5"/><path d="m15.5 15.5 5 5"/>', plus:'<path d="M12 5v14M5 12h14"/>', back:'<path d="M15 5l-7 7 7 7"/>',
  gear:'<circle cx="12" cy="12" r="3.2"/><path d="M12 3v2.5M12 18.500V21M3 12h2.500M18.500 12H21M5.600 5.600l1.800 1.800M16.600 16.600l1.800 1.800M5.600 18.400l1.800-1.800M16.600 7.400l1.800-1.800"/>',
  arch:'<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10h14V9M10 13h4"/>',
  str:'<circle cx="10" cy="8.500" r="3.500"/><path d="M3.500 19.500c.8-3.400 3.300-5.200 6.500-5.200 1.200 0 2.300.250 3.200.700"/><path d="M15.800 15.300a2 2 0 1 1 2.700 1.900c-.6.250-.8.650-.8 1.300M17.700 20.700v.1"/>',
  talk:'<path d="M4 5.500h16v11H9.500L5.500 20v-3.500H4z"/>', home:'<path d="M4 11 12 4l8 7v8a1 1 0 0 1-1 1h-4v-6h-6v6H5a1 1 0 0 1-1-1z"/>',
  plaza:'<circle cx="12" cy="12" r="8.500"/><path d="m15.500 8.500-2 5-5 2 2-5z"/>', msg:'<path d="M12 4.500c4.700 0 8.500 3.100 8.500 7s-3.800 7-8.500 7c-1 0-2-.150-2.900-.400L5 20l1-3.200c-1.600-1.300-2.500-3.200-2.500-5.300 0-3.900 3.800-7 8.500-7z"/>',
  ord:'<rect x="5" y="4.500" width="14" height="16" rx="2.500"/><path d="M9 3v3M15 3v3M9 11h6M9 15h4"/>', me:'<circle cx="12" cy="8.500" r="3.800"/><path d="M4.500 20c1.200-3.600 4-5.400 7.500-5.400s6.300 1.800 7.500 5.400"/>',
  bell:'<path d="M6 16.500V11a6 6 0 0 1 12 0v5.500l1.500 2h-15zM10 20.500h4"/>', bike:'<circle cx="6.500" cy="16" r="3"/><circle cx="17.500" cy="16" r="3"/><path d="M6.500 16l4-6h4l3 6M9 7h3"/>',
  mute:'<path d="M6 16.500V11a6 6 0 0 1 9-5.200M18 11v5.500H8M10 20.500h4M4 4l16 16"/>', ppl:'<circle cx="9" cy="8" r="3.500"/><path d="M2.500 20c.8-3.400 3.200-5.200 6.500-5.200s5.700 1.800 6.500 5.200M16 4.800a3.500 3.500 0 0 1 0 6.400M18.200 15.200c1.700.8 2.800 2.400 3.300 4.800"/>',
  dots:'<path d="M5 12h.01M12 12h.01M19 12h.01"/>', book:'<rect x="5" y="3.500" width="14" height="17" rx="2"/><circle cx="12" cy="10" r="2.300"/><path d="M8.500 16.500c.5-1.800 1.800-2.700 3.500-2.700s3 .9 3.500 2.700M3 8h3M3 12h3M3 16h3"/>',
}
const ic = (n, z = 20, w = 1.8) => `<svg viewBox="0 0 24 24" width="${z}" height="${z}" fill="none" stroke="currentColor" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round">${I[n]}</svg>`
const P = { 杰:['阿杰','t5'], May:['阿May','t2'], Ben:['Ben Santos','t1'], 陈:['陈太太','t4'], 熊:['大熊','t3'], Ken:['Ken','t1'], 雨:['林小雨','t2'], Maria:['Maria 爱吃辣','t4'], 吴:['吴先生','t0'], 周:['小周','t3'] }
const ava = (k, tone, c = '') => `<span class="ava ${tone} ${c}">${k}</span>`
const gav = (...xs) => `<span class="gav">${xs.map(([a, t]) => `<span class="${t}">${a}</span>`).join('')}</span>`
const st = (l = '') => `<div class="st ${l}"><span>18:30</span><span>5G ▮▮▮</span></div>`
const tabs = on => `<div class="tabs">${['聊天', '联系人', '群聊'].map(x => `<span class="${x === on ? 'on' : ''}">${x}</span>`).join('')}</div>`
const head = (on, ph, plus = true) => `<div class="hd"><div class="bar">${tabs(on)}${plus ? `<span class="ic">${ic('plus', 20, 2.2)}</span>` : ''}<span class="ic">${ic('gear', 19)}</span></div><div class="srch">${ic('s', 16, 2.1)}${ph}</div></div>`
const chips = (xs, on) => `<div class="chips">${xs.map(([a, n, g]) => `<span class="${a === on ? 'on' : ''}">${a}${n ? (g ? `<small>${n}</small>` : `<i>${n}</i>`) : ''}</span>`).join('')}</div>`
const tb = () => `<div class="tb">${[['home', '首页'], ['plaza', '广场'], ['msg', '消息', 3], ['ord', '订单'], ['me', '我的']].map(([i, t, n]) => `<span class="${t === '消息' ? 'on' : ''}">${ic(i, 22)}${t}${n ? `<i>${n}</i>` : ''}</span>`).join('')}</div>`
const row = o => `<div class="row ${o.c || ''}">${o.a}<span class="mid"><span class="nm"><b>${o.n}</b>${o.t || ''}</span>${o.l ? `<span class="last">${o.l}</span>` : ''}${o.g ? `<span class="tg">${o.g}</span>` : ''}</span>${o.s || ''}</div>`
const side = (tm, n, g) => `<span class="side"><span class="tm ${n && !g ? 'hot' : ''}">${tm}</span>${n ? `<span class="bd ${g ? 'g' : ''}">${n}</span>` : '<span style="height:19px"></span>'}</span>`
const arch = (i, t, sub, n) => `<div class="arch">${ic(i, 20, 1.7)}<span class="mid">${t}${sub ? `<small>${sub}</small>` : ''}</span>${n}</div>`
const talk = off => `<span class="talk ${off ? 'off' : ''}">${ic('talk', 18, 1.9)}</span>`

// ---- 左边 / 手机的三个列表 ----
const chatRows = () => arch('str', '陌生消息', 'Dave、Liza 等 3 人', '<span class="g">3</span>') + arch('arch', '已归档', '', '<span class="n">2</span>')
  + row({ c:'pin', a:ava('湘','store'), n:'一品湘', t:'<span class="merb">商家</span>', l:'不好意思，可乐卖完了，换成雪碧可以吗？', g:'<em>#A123 备餐中</em>', s:side('18:28', 1) })
  + row({ a:ava('杰','t5'), n:'阿杰', l:'周六那家羊肉粉去不去？', g:'<em>私聊</em>互相关注', s:side('18:25', 2) })
  + row({ a:gav(['杰','t5'],['M','t4'],['K','t1'],['雨','t2']), n:'BGC 周末羽毛球', l:'Ken：场地订好了，周日 3 点', g:'<em>群聊</em>28 人', s:side('17:50', 12, 1) })
  + row({ a:`<span class="ava rider">${ic('bike', 24)}</span>`, n:'骑手 Jun', l:'我到楼下了，在哪个门？', g:'<em class="r">骑手</em>茶语奶茶 · #B208', s:side('16:12') })
  + row({ a:ava('客','sup'), n:'平台客服', t:'<span class="offb">官方</span>', l:'好的，已经帮你退回店铺余额', s:side('昨天') })
const contactRows = () => `<div class="recent">${[['杰','t5','阿杰'],['M','t4','Maria 爱…'],['雨','t2','林小雨'],['K','t1','Ken'],['陈','t4','陈太太']].map(([a, t, n]) => `<span>${ava(a, t)}${n}</span>`).join('')}</div>`
  + `<div class="sec">A</div>` + row({ a:ava('杰','t5','s40'), n:'阿杰', t:'<span class="tag y">互相关注</span>', l:'周末到处找吃的', s:talk() }) + row({ a:ava('阿','t2','s40'), n:'阿May', t:'<span class="tag y">互相关注</span>', l:'宿务生活 · 海鲜和潜水', s:talk() })
  + `<div class="sec">B</div>` + row({ a:ava('B','t1','s40'), n:'Ben 房东', t:'<small>昵称 Ben Santos</small>', l:'群友 · Makati 合租互助群', s:talk() })
  + `<div class="sec">C</div>` + row({ a:ava('陈','t4','s40'), n:'陈太太', t:'<span class="tag y">互相关注</span>', l:'两个娃的妈，会做饭也爱探店', s:talk() })
  + `<div class="sec">K</div>` + row({ a:ava('K','t1','s40'), n:'Ken', t:'<span class="tag y">互相关注</span>', l:'BGC 上班', s:talk() })
  + `<div class="sec">L</div>` + row({ a:ava('雨','t2','s40'), n:'林小雨', l:'群友 · BGC 周末羽毛球', s:talk() })
  + `<div class="sec">M</div>` + row({ a:ava('M','t4','s40'), n:'Maria 爱吃辣', t:'<span class="tag y">互相关注</span>', l:'辣不怕，只怕不够辣', s:talk() })
  + `<div class="sec">W</div>` + row({ a:ava('吴','t0','s40'), n:'吴先生', l:'已经不在同一个群，现在不能私聊', s:talk(1) })
const idx = '<div class="idx"><b>A</b><span>B</span><span>C</span><span>K</span><span>L</span><span>M</span><span>W</span><span>#</span></div>'
const mi = `<span style="color:#b3a393">${ic('mute', 16)}</span>`
const groupRows = () => `<div class="sec">我管理的 2</div>`
  + row({ a:gav(['杰','t5'],['M','t4'],['K','t1'],['雨','t2']), n:'BGC 周末羽毛球', t:'<span class="tag r">群主</span>', l:'28 人 · 今天 17:50 有新消息', s:'<span class="bd g">12</span>' })
  + row({ a:gav(['陈','t4'],['吴','t0'],['周','t3'],['林','t2']), n:'Makati 合租互助群', t:'<span class="tag y">管理员</span>', l:'136 人 · 昨天有新消息', s:'<span class="tag r">2 人申请</span>' })
  + `<div class="sec">我加入的 2</div>`
  + row({ a:gav(['M','t4'],['阿','t2'],['熊','t3'],['K','t1']), n:'周五吃辣小队', l:'9 人 · 周三有新消息', s:mi })
  + row({ a:gav(['雨','t2'],['杰','t5'],['吴','t0'],['陈','t4']), n:'12/28 沙滩烧烤', t:'<span class="tag n">活动群</span>', l:'17 人 · 12 月 29 日有新消息' })
  + `<div class="sec">店铺粉丝群 2</div>`
  + row({ a:'<span class="ava red">湘<span class="q">群</span></span>', n:'一品湘粉丝福利群', l:'312 人 · 今天 12:04 有新消息', s:'<span class="bd g">40</span>' })
  + row({ a:'<span class="ava store">粥<span class="q">群</span></span>', n:'老张粥铺老客群', t:'<span class="tag n">已归档</span>', l:'88 人 · 11 月 20 日有新消息', s:mi })
const ph = (inner, cap) => `<div class="ph"><div class="dev">${inner}</div><p class="cap">${cap}</p></div>`
const CH = [['全部'], ['未读', 3], ['订单'], ['群'], ['闲置和招聘']]
const GC = [['全部', 6, 1], ['群聊', 3, 1], ['粉丝群', 2, 1], ['活动群', 1, 1]]
const board = (t, l, b) => `<div class="board"><h1>${t}</h1><p class="lead">${l}</p><div class="phones">${b}</div></div>`

// ---- 陌生消息 ----
const strangers = on => row({ c:on ? 'on' : '', a:ava('D','t1'), n:'Dave', l:'你好，我也在找周末的羽毛球搭子', g:'你们都在“BGC 周末羽毛球”', s:side('18:10', 2, 1) })
  + row({ a:ava('L','t2'), n:'Liza', l:'Hi! 合租的房间还在吗？', g:'你们都在“Makati 合租互助群”', s:side('15:32', 1, 1) })
  + row({ a:ava('代','t3'), n:'代购小李', t:'<span class="tag n">新账号</span>', l:'姐，需要国内零食可以找我', g:'你们都在“一品湘粉丝福利群”', s:side('昨天', 1, 1) })
const whoCard = c => `<div class="who" ${c || ''}><div class="top">${ava('D','t1','s64')}<span><b style="font-size:17px">Dave</b><br><span style="color:var(--muted);font-size:13px">还不是你的联系人</span></span></div>
  <dl><div><dt>共同的群</dt><dd>BGC 周末羽毛球</dd></div><div><dt>注册时间</dt><dd>2026 年 9 月</dd></div><div><dt>公开动态</dt><dd>6 条 · <span style="color:var(--red)">看 TA 的主页 ›</span></dd></div></dl></div>`
const warn = '<div class="warnl">不认识的人让你转账、给验证码、加别的软件聊，都不要照做。</div>'
const msgsS = `<span class="day">今天 18:08</span><div class="bub">你好，我在羽毛球群里看到你</div><div class="bub">我也在找周末的搭子，水平中等。之前的照片在这 <u>photos.example.com/dave</u></div>`
const acc = `<div class="acc"><p>接受之前，TA 看不到你读了没有，也不能发图片</p><div class="bt"><span class="b bad">拉黑</span><span class="b">不理会</span><span class="b p">接受，开始聊</span></div></div>`

const sheet = (a, who, rows, btns, links) => `<div class="mask"><div class="sheet"><div class="grip"></div><div class="pw">${a}<span>${who}</span></div><div class="rows">${rows}</div><div class="g3">${btns}</div><div class="lk">${links}</div></div></div>`
const groupBg = () => `${st('lt')}<div class="wh">${ic('back', 24, 2)}<b>BGC 周末羽毛球</b><span class="sl" style="display:grid;justify-items:end">${ic('dots', 22, 3)}</span></div><div class="msgs" style="padding-top:14px"><span class="day">今天 17:46</span><div class="bub"><small style="color:var(--muted)">Ken</small><br>场地订好了，周日 3 点</div><div class="bub"><small style="color:var(--muted)">大熊</small><br>收到，我带两筒球</div><div class="bub me">好，老地方见</div></div>`

const S = {
  1: () => board('消息页顶上三个标签：聊天、联系人、群聊', '手机上点底栏“消息”就到这里。联系人和群组各一个列表，不用再从聊天记录里翻。“陌生消息”单独收成一行，不和熟人的聊天混在一起。',
    ph(st() + head('聊天', '搜索聊天') + chips(CH, '全部') + `<div class="list">${chatRows()}</div>` + tb(), '<b>聊天</b>：和现在一样，只多了最上面“陌生消息”一行。数字是灰的，不算进底栏的红色数字。没有陌生消息时这一行不出现。')
    + ph(st() + head('联系人', '搜名字、备注') + `<div class="list az">${contactRows()}${idx}</div>` + tb(), '<b>联系人</b>：上面是最近聊过的人，下面按首字母排，右边能跳字母。点右边的气泡直接私聊，点人看资料卡。')
    + ph(st() + head('群聊', '搜群名') + chips(GC, '全部') + `<div class="list">${groupRows()}</div>` + tb(), '<b>群聊</b>：所有还在里面的群都在，包括归档的、很久没人说话的。写明我是群主还是管理员，有人申请进群也看得到。')),
  2: () => board('陌生消息：先看清是谁，再决定聊不聊', '不是联系人、你也没回过的人发来的私聊，都先放在这里。不会一条一条提醒，每天最多推送一次。',
    ph(st('lt') + `<div class="wh">${ic('back', 24, 2)}<b>陌生消息</b><span class="sl">全部不理会</span></div><div class="note">不在你联系人里的人发来的私聊。你接受之前，TA 不知道你看过。</div><div class="list">${strangers()}<div class="foot">30 天没处理的会自动清掉</div></div>`, '<b>列表</b>：写明在哪个群认识的。刚注册、没下过单的写“新账号”。')
    + ph(st('lt') + `<div class="wh">${ic('back', 24, 2)}<b>Dave</b><span class="sl">举报</span></div>${whoCard()}<div style="margin:0 12px 10px">${warn}</div><div class="msgs">${msgsS}</div>${acc}`, '<b>点开</b>：先看 TA 是谁。链接是灰字，点不开。三个选择：拉黑、不理会（不通知 TA）、接受。')
    + ph(st('lt') + `<div class="wh">${ic('back', 24, 2)}<b>Dave</b><span class="sl" style="display:grid;justify-items:end">${ic('dots', 22, 3)}</span></div><div class="strip">常联系的话，加到联系人<span class="go">加到联系人</span><span style="color:var(--muted);font-size:18px">×</span></div><div class="msgs">${msgsS.replace('<u>', '<span style="color:#1d5fa8">').replace('</u>', '</span>')}<div class="bub me">你好呀，我们周日 3 点在 BGC 打，来吗？</div><div class="bub">来！我自己带拍子</div></div><div class="inp"><span>说点什么</span><span class="talk" style="flex:none;width:38px;padding:0;color:var(--red);justify-content:center">${ic('plus', 20, 2)}</span></div>`, '<b>接受以后</b>：会话回到“聊天”，以后照常提醒。加不加联系人由你定，可以以后再加。')),
  6: () => board('点头像出来的资料卡：加联系人、写备注', '群里、聊天里、联系人里点头像，都是这一张。加联系人不用对方同意，也不通知对方，只有你自己看得到。',
    ph(groupBg() + sheet(ava('熊','t3','s64'), '<b>大熊</b><small>Lv2 · 马尼拉</small><small>“周末打球，平时加班”</small>', '<div>共同的群<small>BGC 周末羽毛球 ›</small></div><div>TA 的动态<small>11 条 ›</small></div>', '<span class="b ln">关注</span><span class="b ln">加到联系人</span><span class="b p">发消息</span>', '<span>不看 TA 的消息</span><span>举报</span><span class="bad">拉黑</span>'), '<b>还不是联系人</b>：在群里点头像，多一个“加到联系人”。点了马上加好，按钮变成“已是联系人”。')
    + ph(st() + head('联系人', '搜名字、备注') + `<div class="list az">${contactRows()}</div>` + sheet(ava('B','t1','s64'), '<b>Ben 房东</b><small>昵称 Ben Santos</small><small>“Poblacion 有两间房出租”</small>', '<div>备注名<small>Ben 房东 ›</small></div><div>共同的群<small>Makati 合租互助群 ›</small></div><div>TA 的动态<small>4 条 ›</small></div>', '<span class="b ln">关注</span><span class="b">已是联系人</span><span class="b p">发消息</span>', '<span>移出联系人</span><span>举报</span><span class="bad">拉黑</span>'), '<b>已经是联系人</b>：多一行“备注名”，联系人、私聊、消息列表里都显示备注。“移出联系人”不通知对方，聊天记录还在。')),
  7: () => board('隐私设置，和还没有联系人的时候', '谁能找我、怎么提醒，都由自己定。',
    ph(st('lt') + `<div class="wh">${ic('back', 24, 2)}<b>隐私设置</b><span class="sl"></span></div><div class="list" style="background:var(--bg)"><div class="card"><h3>谁能主动私聊我<i class="newt">改</i></h3>
      <div class="opt on"><i></i><span><b>群友和联系人</b><small>联系人的消息直接进“聊天”，其他群友的先进“陌生消息”</small></span></div><div class="opt"><i></i><span><b>只有联系人</b><small>不是联系人的群友，看到的是“TA 关闭了私聊”</small></span></div><div class="opt"><i></i><span><b>谁都不行</b><small>你回复过的人还能接着聊</small></span></div></div>
      <div class="card"><div style="display:flex;align-items:center;gap:10px"><span style="flex:1"><b style="font-size:14.5px">陌生消息每天提醒一次<i class="newt">新</i></b><small style="display:block;color:var(--muted);font-size:12.5px">关掉以后只在消息页里显示</small></span><span style="width:42px;height:25px;border-radius:13px;background:var(--red);position:relative"><i style="position:absolute;right:2.5px;top:2.5px;width:20px;height:20px;border-radius:50%;background:#fff"></i></span></div></div>
      <div class="card"><div style="display:flex;justify-content:space-between;font-size:14.5px"><b>黑名单</b><span style="color:var(--muted)">2 人 ›</span></div></div></div>`, '<b>隐私设置</b>：原来“允许群友和互相关注的人私聊我”是一个开关，改成三选一。原来开着的就是第一项，关着的就是第三项。')
    + ph(st() + head('联系人', '搜名字、备注') + `<div class="list"><div class="empty"><span style="display:grid;place-items:center;color:#c9b49a">${ic('book', 64, 1.2)}</span><b>还没有联系人</b>和你互相关注的人会自动出现在这里。<br>在群里点头像，也能把 TA 加到联系人。<div class="g2"><span class="b">看我的群</span><span class="b p">去广场找人</span></div></div></div>` + tb(), '<b>刚注册的人</b>：告诉 TA 联系人从哪里来，给两个去处。')),
  8: () => board('入口的两种放法', '推荐 A。B 是微信的放法，要多点一次才看得到群。',
    ph(st() + head('联系人', '搜名字、备注') + `<div class="list az">${contactRows()}${idx}</div>` + tb(), '<b>A 顶上三个标签（推荐）</b>：聊天、联系人、群聊并排，各点一下就到。')
    + ph(st() + `<div class="hd"><div class="bar"><div class="tabs"><span class="on" style="font-size:20px">消息</span></div><span class="ic" style="background:var(--gold);color:var(--red)">${ic('book', 20)}</span><span class="ic">${ic('plus', 20, 2.2)}</span><span class="ic">${ic('gear', 19)}</span></div><div class="srch">${ic('s', 16, 2.1)}搜索聊天</div></div>` + chips(CH, '全部') + `<div class="list">${chatRows()}</div>` + tb(), '<b>B 右上角一个“通讯录”图标</b>：消息页几乎不变。图标没有字，第一次用的人不容易发现。')
    + ph(st('lt') + `<div class="wh">${ic('back', 24, 2)}<b>通讯录</b><span class="sl"></span></div><div class="list az"><div class="srch" style="background:#fff;border:1px solid var(--line);margin:10px 14px">${ic('s', 16, 2.1)}搜名字、备注</div><div class="linkrow"><span class="sq">${ic('ppl', 20)}</span>群聊<small>6 个 ›</small></div><div class="linkrow"><span class="sq">${ic('str', 20)}</span>陌生消息<small>3 ›</small></div>${contactRows().replace(/<div class="recent">.*?<\/div>/s, '')}</div>`, '<b>B 点进去</b>：联系人在这一页，群聊还要再点一次。')),
}
// ---- 电脑 ----
const W = Number(new URLSearchParams(location.search).get('w')) || 1707, H = Number(new URLSearchParams(location.search).get('h')) || 900
const inner = Math.min(1680, W - 96)
const nav = `<div class="nav"><div class="in" style="width:${inner}px"><span class="br">河马点餐</span><div class="lks"><span>首页</span><span>广场</span><span>我的订单</span><span>个人中心</span></div><span class="gr"></span><span class="lg">中文</span><span class="ms">${ic('msg', 20, 1.7)}<i>3</i></span><span class="av">明</span></div></div>`
const leftHead = (on, p) => `<div class="bar">${tabs(on)}<span class="ic">${ic('plus', 20, 2.2)}</span><span class="ic">${ic('gear', 19)}</span></div><div class="srch">${ic('s', 16, 2.1)}${p}</div>`
const pc = (cls, l, r) => `<div class="pc" style="width:${W}px;height:${H}px">${nav}<div class="body ${cls}" style="width:${inner}px"><div class="left">${l}</div>${r}</div></div>`
const th = ['linear-gradient(135deg,#d98b4a,#8a3b1e)', 'linear-gradient(135deg,#7ea15a,#2f5b3a)', 'linear-gradient(135deg,#e5b567,#b4584a)', 'linear-gradient(135deg,#6fa3b8,#2c4c6b)'].map(b => `<i style="background:${b}"></i>`).join('')
S[3] = () => pc('', leftHead('联系人', '搜名字、备注') + `<div class="list az">${contactRows().replace('<div class="row ">', '<div class="row on">')}${idx.replace('top', 'top')}</div>`,
  `<div class="right"><div class="pcard"><div class="pw">${ava('杰','t5','s84')}<span><b>阿杰</b> <span class="tag y" style="vertical-align:4px">互相关注</span><small>周末到处找吃的</small><small>马尼拉 · Lv3</small></span></div>
   <div class="rows"><div>备注名<small>添加 ›</small></div><div>共同的群<small>BGC 周末羽毛球、周五吃辣小队 ›</small></div><div>TA 的动态<small>18 条 ›</small></div></div><div class="th">${th}</div>
   <div class="g2"><span class="b ln">看 TA 的主页</span><span class="b p">${ic('talk', 18, 2)}发消息</span></div><div class="lk"><span>移出联系人</span><span>举报</span><span class="bad">拉黑</span></div></div></div>`)
S[5] = () => pc('three', `<div class="bar" style="gap:6px;padding-left:10px">${ic('back', 24, 2)}<b style="flex:1;font-size:20px">陌生消息</b><span style="font-size:13.5px;color:var(--red)">全部不理会</span></div><div class="note" style="background:none">不在你联系人里的人发来的私聊。你接受之前，TA 不知道你看过。</div><div class="list">${strangers(1)}<div class="foot">30 天没处理的会自动清掉</div></div>`,
  `<div class="right"><div class="chead">${ava('D','t1','s40')}<span><b>Dave</b><small>还不是你的联系人</small></span></div><div style="padding:14px 24px 0">${warn}</div><div class="msgs">${msgsS}</div>${acc}</div>
   <div class="about">${whoCard('style="margin:0"')}<h4>TA 的动态</h4><div class="th" style="margin:0">${th}</div><div class="lk" style="margin-top:18px"><span>举报</span></div></div>`)
S[4] = () => pc('', leftHead('群聊', '搜群名') + chips(GC, '全部') + `<div class="list">${groupRows()}</div>`,
  `<div class="right" style="align-items:center;justify-content:center;color:#c9b49a;text-align:center">${ic('ppl', 72, 1.2)}<b style="color:var(--ink);font-size:17px;margin-top:8px">选一个群开始聊</b><span style="color:var(--muted);font-size:13px">左边是你在的所有群</span></div>`)
const s = Number(new URLSearchParams(location.search).get('s')) || 1
document.getElementById('app').innerHTML = S[s]()
