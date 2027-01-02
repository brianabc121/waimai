// 聊天和 Telegram 互通（docs/TELEGRAM_DESIGN.md）效果图：?s=1..6 每一张图。人名、机器人名、链接都是编的。
// 画消息页的几个小函数和 contacts-prototype/ct.js 是同一套。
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
  img:'<rect x="3.500" y="5" width="17" height="14" rx="2.500"/><circle cx="9" cy="10" r="1.600"/><path d="m4.500 17.500 5-4.500 3.500 3 3-2.500 4 3.500"/>', plane:'<path d="M20.5 4 3.500 10.700l5 1.900M20.500 4l-2.800 15-9.200-6.400M20.500 4 8.500 12.600v6l3-3.700"/>', ok:'<path d="m5 12.500 4.500 4.500L19 7.500"/>', warn:'<path d="M12 7v6M12 16.800v.1"/>', send:'<path d="M4 12h15M13 6l6 6-6 6"/>', clip:'<path d="m20 11.500-7.800 7.800a5 5 0 0 1-7.100-7.100l8.300-8.300a3.400 3.400 0 0 1 4.800 4.800l-8.200 8.200a1.700 1.700 0 0 1-2.400-2.400l7.500-7.500"/>', mic:'<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5.500 11a6.500 6.500 0 0 0 13 0M12 17.500V21"/>', srv:'<rect x="4" y="4" width="16" height="7" rx="2"/><rect x="4" y="13" width="16" height="7" rx="2"/><path d="M8 7.500h.01M8 16.500h.01"/>', bot:'<rect x="4.500" y="8" width="15" height="11" rx="3"/><path d="M12 8V4.500M9 13h.01M15 13h.01M9.500 16h5M2.500 12v3.500M21.500 12v3.500"/>', play:'<path d="M8 5.500v13l10.500-6.500z"/>', lock:'<rect x="5" y="10.500" width="14" height="9.500" rx="2"/><path d="M8 10.500V8a4 4 0 0 1 8 0v2.500"/>',
  dots:'<path d="M5 12h.01M12 12h.01M19 12h.01"/>', book:'<rect x="5" y="3.500" width="14" height="17" rx="2"/><circle cx="12" cy="10" r="2.300"/><path d="M8.500 16.500c.5-1.800 1.800-2.700 3.500-2.700s3 .9 3.500 2.700M3 8h3M3 12h3M3 16h3"/>',
}
const ic = (n, z = 20, w = 1.8) => `<svg viewBox="0 0 24 24" width="${z}" height="${z}" fill="none" stroke="currentColor" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round">${I[n]}</svg>`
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

const ph = (inner, cap) => `<div class="ph"><div class="dev">${inner}</div><p class="cap">${cap}</p></div>`
const board = (t, l, b) => `<div class="board"><h1>${t}</h1><p class="lead">${l}</p><div class="phones">${b}</div></div>`


const TG = z => `<span class="tgb">${ic('plane', z || 11, 2.2)}</span>`
const tava = (k, tone, c = '') => `<span class="ava ${tone} ${c}">${k}${TG()}</span>`
const me = (x, m, c = '') => `<div class="bub me ${c}">${x}<span class="m">${m}</span></div>`
const it = (x, m, c = '') => `<div class="bub ${c}">${x}<span class="m">${m}</span></div>`
const SENT = t => `${t} · 已送到 Telegram`
const voice = (s, c = '') => `<span class="voice">${ic('play', 18, 2)}<i>${[7, 12, 18, 10, 15, 20, 9, 13, 17, 8, 12, 6].map(h => `<u style="height:${h}px"></u>`).join('')}</i>${s}</span>`
const bike = `<div class="ph1" style="background:linear-gradient(135deg,#8fb6c9,#3d6a82)">${ic('bike', 64, 1.3)}</div>`
// 示意二维码：只画样子，扫不出来
const qr = z => { let s = 7, o = ''; const n = 25, f = (x, y) => [[0, 0], [n - 7, 0], [0, n - 7]].some(([a, b]) => x >= a - 1 && x <= a + 7 && y >= b - 1 && y <= b + 7)
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) { s = (s * 1103515245 + 12345) % 2147483648; if (!f(x, y) && (s >> 16) % 100 < 47 && !(x > 9 && x < 15 && y > 9 && y < 15)) o += `<rect x="${x}" y="${y}" width="1.02" height="1.02"/>` }
  const eye = (x, y) => `<path d="M${x} ${y}h7v7h-7zM${x + 1} ${y + 1}v5h5v-5z" fill-rule="evenodd"/><rect x="${x + 2}" y="${y + 2}" width="3" height="3"/>`
  return `<svg viewBox="-1 -1 27 27" width="${z}" height="${z}" fill="#2b2f36" style="margin:0 auto">${o}${eye(0, 0)}${eye(18, 0)}${eye(0, 18)}<circle cx="12.5" cy="12.5" r="2.7" fill="#2a9bd6"/></svg>` }
const wh = (t, r = '') => `${st('lt')}<div class="wh">${ic('back', 24, 2)}<b>${t}</b><span class="sl">${r}</span></div>`
const sheet = x => `<div class="mask">${x}</div>`
const tgHead = (k, tone, n, s) => `<div class="st lt" style="background:#fff;color:#111"><span>18:30</span><span>5G ▮▮▮</span></div><div class="tgh">${ic('back', 24, 2)}<span class="ava s40 ${tone}">${k}</span><span style="flex:1"><b>${n}</b><small>${s}</small></span>${ic('dots', 22, 3)}</div>`
const CH = [['全部'], ['未读', 3], ['Telegram'], ['订单'], ['群'], ['闲置…']]

const rows = on => arch('str', '陌生消息', 'Rico、Dave 2 人', '<span class="g">2</span>')
  + row({ c:on ? 'on' : 'pin', a:tava('M', 't4'), n:'Maria Santos', l:'Great! Can I pick it up on Sunday?', g:'<em class="t">Telegram</em>@maria_s', s:side('18:28', on ? 0 : 1) })
  + row({ a:ava('杰', 't5'), n:'阿杰', l:'周六那家羊肉粉去不去？', g:'<em>私聊</em>互相关注', s:side('18:25', 2) })
  + row({ a:tava('B', 't1'), n:'Ben 房东', l:'[语音] 0:12', g:'<em class="t">Telegram</em>@ben_makati', s:side('17:52') })
  + row({ a:gav(['杰', 't5'], ['M', 't4'], ['K', 't1'], ['雨', 't2']), n:'BGC 周末羽毛球', l:'Ken：场地订好了，周日 3 点', g:'<em>群聊</em>28 人', s:side('17:50', 12, 1) })
  + row({ a:`<span class="ava rider">${ic('bike', 24)}</span>`, n:'骑手 Jun', l:'我到楼下了，在哪个门？', g:'<em class="r">骑手</em>茶语奶茶 · #B208', s:side('16:12') })
  + row({ a:ava('湘', 'store'), n:'一品湘', t:'<span class="merb">商家</span>', l:'好的，给您少放辣', s:side('昨天') })
const talkMsgs = (pc) => `<span class="day">今天 18:20</span>`
  + it('Hi! Is the bike still available?<span class="tr">你好！自行车还在吗？</span>', '18:20')
  + me('Yes, still here. I can send a photo.', SENT('18:22'))
  + me(bike, SENT('18:22'), 'pic')
  + (pc ? it(voice('0:09'), '18:25') + me('₱1,500, pick up in BGC.', SENT('18:26')) : '')
  + it('Great! Can I pick it up on Sunday?<span class="tr">太好了！我周日来拿可以吗？</span>', '18:28')

const S = {
  1: () => board('给自己接一个 Telegram 机器人', '在“消息 → 右上角齿轮 → Telegram 机器人”里设置，只做一次。推荐一键创建，不用填任何东西。',
    ph(wh('Telegram 机器人') + `<div class="list" style="background:var(--bg)"><div class="intro"><span class="sq2">${ic('plane', 30, 1.8)}</span><h2>在这里和 Telegram 用户聊天</h2><p>给自己设一个机器人。别人在 Telegram 里发给它的消息，会进到你的“消息”。你在这里回，对方在 Telegram 里收到。</p></div>
      <div class="facts"><div><i>${ic('ok', 13, 3)}</i>对方不用装河马点餐，也看不到你的手机号和 Telegram 账号</div><div><i>${ic('ok', 13, 3)}</i>文字、图片、语音、视频都能收发</div><div class="no"><i>${ic('warn', 13, 3)}</i>Telegram 规定：对方先打开你的机器人，或者你在 Telegram 里邀请过 TA，才能发给 TA</div></div>
      <div class="acts"><span class="b p">一键创建机器人</span><small>会打开 Telegram，点两下就好</small><span class="b ln">我已经有机器人</span></div></div>`, '<b>① 还没接</b>：先说清楚能做什么、不能做什么，再让人动手。')
    + ph(tgHead('河', 'red', '河马助手', '机器人') + `<div class="tgm"><span class="day">今天</span><div class="bb me">/start<small>18:30 ✓✓</small></div><div class="bb">小明，你好。点下面的按钮，创建只属于你的机器人。<small>18:30</small></div><span class="tgbtn">创建我的机器人</span></div>`
      + sheet(`<div class="tsheet"><div class="grip" style="background:#d5dadf"></div><h3>创建机器人</h3><div class="f"><small>名字</small>小明 · 河马</div><div class="f"><small>用户名</small>@xiaoming_hema_bot</div><p>机器人归你所有，由河马助手代它收发消息。名字以后能改，用户名定了不能改。</p><span class="go">创建</span></div>`), '<b>② 在 Telegram 里点“创建”</b>：名字和用户名已经填好，能改。这一页是 Telegram 自己的，真实样子以它为准。')
    + ph(wh('Telegram 机器人') + `<div class="list" style="background:var(--bg)"><div class="card" style="padding:16px 14px"><div class="bot"><span class="ava t5">明${TG()}</span><span style="flex:1"><b>小明 · 河马</b><small>@xiaoming_hema_bot</small></span><span class="ok">正常</span></div><div class="lnk"><span>t.me/xiaoming_hema_bot?start=me</span><i>复制</i><i>二维码</i></div><span class="b p" style="margin-top:12px;height:44px">邀请 TG 用户来聊</span></div>
      <div class="set"><div class="two">新来的人放哪<small>从我的链接来的进“聊天”，自己搜到的进“陌生消息”</small></div><div>第一次来时自动说一句<small>已开 ›</small></div><div>机器人名字和头像<small>›</small></div><div>暂停接收<span style="width:42px;height:25px;border-radius:13px;background:#d8cbb9;position:relative"><i style="position:absolute;left:2.5px;top:2.5px;width:20px;height:20px;border-radius:50%;background:#fff"></i></span></div></div>
      <div class="set"><div class="bad">断开机器人<small>聊天记录还在 ›</small></div></div></div>`, '<b>③ 接好了</b>：回到这里就是这个样子。链接发给别人，对方点开就能找到你。')),
  2: () => board('聊天：我在河马里聊，对方在 Telegram 里聊', 'TG 来的会话和别的聊天排在一起，头像右下角有蓝色纸飞机，还能单独筛出来。',
    ph(st() + head('聊天', '搜索聊天') + chips(CH.slice(0, 5), '全部') + `<div class="list">${rows()}</div>` + tb(), '<b>我的消息页</b>：有新消息照常提醒。接了机器人的人才会看到“Telegram”这个筛选。')
    + ph(st('lt') + `<div class="chd">${ic('back', 24, 2)}${tava('M', 't4', 's40')}<span><b>Maria Santos</b><small>Telegram · @maria_s</small></span>${ic('dots', 22, 3)}</div><div class="hint">TA 看到的是机器人“小明 · 河马”，不是你的 Telegram 账号。</div><div class="msgs">${talkMsgs()}</div><div class="inp"><span>说点什么</span><span class="talk" style="flex:none;width:38px;padding:0;color:var(--red);justify-content:center">${ic('plus', 20, 2)}</span></div>`, '<b>我这边的聊天</b>：和平时一样聊，外文照旧能点翻译。TG 不告诉机器人对方读没读，所以只写“已送到”，没有“已读”。')
    + ph(tgHead('明', 't5', '小明 · 河马', '机器人') + `<div class="tgm"><span class="day">今天</span><div class="bb">你好，我是小明。这里的消息我在河马点餐里看和回。<br><a>隐私说明</a> · 发 /delete 可以删掉记录<small>18:20</small></div><div class="bb me">Hi! Is the bike still available?<small>18:20 ✓✓</small></div><div class="bb">Yes, still here. I can send a photo.<small>18:22</small></div><div class="bb" style="padding:4px">${bike.replace('ph1"', 'ph1x"').replace('style="', 'style="width:210px;height:128px;border-radius:10px;display:grid;place-items:center;color:#fff;')}<small style="padding:0 6px">18:22</small></div><div class="bb me">Great! Can I pick it up on Sunday?<small>18:28 ✓✓</small></div></div><div class="tgi">${ic('clip', 22)}<span>Message</span>${ic('mic', 22)}</div>`, '<b>Maria 那边</b>：就是在 Telegram 里和一个机器人聊天，不用装别的。第一次来会自动收到一句说明。')),
  3: () => board('怎么让 TG 用户来聊，和聊不了的时候', '不能只凭手机号或用户名就发给一个没联系过的人，这是 Telegram 防骚扰的规定，所有用机器人的产品都一样。',
    ph(wh('邀请 TG 用户来聊') + `<div class="list" style="background:var(--bg)"><div class="card"><h3>发给某一个人<em>推荐</em></h3><p>先写好备注，TA 一来你就知道是谁。这条链接只有第一个点开的人能用，7 天有效。</p><div class="fld"><small>备注</small>Ben 房东</div><span class="b p">生成链接并分享</span></div>
      <div class="card"><h3>公开的链接和二维码</h3><p>印在名片上、发到自己的社交账号，谁都能点。</p><div class="lnk" style="margin-top:10px"><span>t.me/xiaoming_hema_bot?start=me</span><i>复制</i><i>二维码</i></div></div>
      <div class="card"><h3>在 Telegram 里邀请</h3><p>打开 Telegram 勾选要邀请的人，一次最多 10 个。邀请以后，你可以先开口。</p><span class="b ln">去 Telegram 选人</span></div></div>`, '<b>三种办法</b>：前两种等 TA 点“开始”就能聊；第三种邀请完，你可以先开口。')
    + ph(wh('陌生消息', '全部不理会') + `<div class="note">不认识的人发来的私聊。你接受之前，TA 不知道你看过。</div><div class="list">${row({ a:tava('R', 't0'), n:'Rico', l:'Hello sir, looking for part time work', g:'<em class="t">Telegram</em>自己搜到你的机器人', s:side('18:02', 1, 1) })}${row({ a:ava('D', 't1'), n:'Dave', l:'你好，我也在找周末的羽毛球搭子', g:'你们都在“BGC 周末羽毛球”', s:side('15:32', 1, 1) })}<div class="foot">30 天没处理的会自动清掉</div></div>`, '<b>自己搜到机器人的人</b>：不是从你的链接来的，先进“陌生消息”，用联系人方案里的同一套：接受、不理会、拉黑。')
    + ph(st('lt') + `<div class="chd">${ic('back', 24, 2)}${tava('B', 't1', 's40')}<span><b>Ben 房东</b><small>Telegram · @ben_makati</small></span>${ic('dots', 22, 3)}</div><div class="msgs" style="padding-top:12px"><span class="day">今天 17:50</span>${it(voice('0:12'), '17:52')}${me('房子的视频 · 68 MB', '18:05', 'off')}<div class="fail">没有发：超过 Telegram 机器人的 50 MB 上限<br><span>压小再发</span></div>${me('周六下午我过去看房，可以吗？', '18:10', 'off')}<div class="fail">没送到：Ben 停用了你的机器人</div></div><div class="stop">Ben 停用了你的机器人，现在发不过去。<br>TA 在 Telegram 里重新打开，就能接着聊。</div>`, '<b>没送到</b>：每一条都写清楚为什么，不会装作发出去了。')),
}
// ---- 电脑 ----
const Q = new URLSearchParams(location.search), W = Number(Q.get('w')) || 1707, H = Number(Q.get('h')) || 900
const inner = Math.min(1680, W - 96)
const nav = n => `<div class="nav"><div class="in" style="width:${inner}px"><span class="br">河马点餐</span><div class="lks"><span>首页</span><span>广场</span><span>我的订单</span><span>个人中心</span></div><span class="gr"></span><span class="lg">中文</span><span class="ms">${ic('msg', 20, 1.7)}<i>${n}</i></span><span class="av">明</span></div></div>`
const leftHead = (on, p) => `<div class="bar">${tabs(on)}<span class="ic">${ic('plus', 20, 2.2)}</span><span class="ic">${ic('gear', 19)}</span></div><div class="srch">${ic('s', 16, 2.1)}${p}</div>`
const pc = (cls, l, r, x = '', n = 3) => `<div class="pc" style="position:relative;width:${W}px;height:${H}px">${nav(n)}<div class="body ${cls}" style="width:${inner}px"><div class="left">${l}</div>${r}</div>${x}</div>`
const left = on => leftHead('聊天', '搜索聊天') + chips(CH.slice(0, 5).map(c => c[1] && on ? [c[0], c[1] - 1] : c), '全部') + `<div class="list">${rows(on)}</div>`
S[4] = () => pc('three', left(1),
  `<div class="right"><div class="chead">${tava('M', 't4', 's40')}<span style="flex:1"><b>Maria Santos</b><small>Telegram · @maria_s</small></span>${ic('s', 20)}</div><div class="hint" style="margin:14px 24px 0">TA 看到的是机器人“小明 · 河马”，不是你的 Telegram 账号。</div><div class="pmsgs">${talkMsgs(1)}</div><div class="pinp"><span class="x">说点什么，回车发送<span style="display:flex;gap:14px;color:#8a6d4f">${ic('img', 21)}${ic('mic', 21)}</span></span><span class="snd">${ic('send', 20, 2.2)}</span></div></div>
   <div class="about"><div class="tgcard"><div class="t1">${tava('M', 't4', 's64')}<span><b style="font-size:17px">Maria Santos</b><br><span class="tag t">Telegram</span></span></div><dl><div><dt>用户名</dt><dd>@maria_s</dd></div><div><dt>界面语言</dt><dd>英文</dd></div><div><dt>从哪来</dt><dd>你的公开链接</dd></div><div><dt>第一次来</dt><dd>今天 18:20</dd></div></dl><div class="g2"><span class="b ln">加到联系人</span><span class="b">写备注</span></div></div>
   <h4>图片和视频</h4><div class="th" style="margin:0"><i style="background:linear-gradient(135deg,#8fb6c9,#3d6a82)"></i></div><h4>这个会话</h4><div class="rows"><div>免打扰<small>关 ›</small></div><div>在 Telegram 里打开 TA<small>›</small></div></div><div class="lk"><span>删除记录</span><span>举报</span><span class="bad">拉黑</span></div></div>`, '', 2)
S[5] = () => pc('', left(0), `<div class="right" style="align-items:center;justify-content:center;color:#c9b49a;text-align:center">${ic('talk', 72, 1.2)}<b style="color:var(--ink);font-size:17px;margin-top:8px">选一个聊天开始</b></div>`,
  `<div class="pmask"><div class="dlg"><h2><span class="sq2" style="width:38px;height:38px;border-radius:11px;color:#fff;margin:0">${ic('plane', 21, 1.9)}</span>接一个 Telegram 机器人<span>×</span></h2><div class="g"><div class="qr">${qr(202)}<div style="margin-top:8px">用手机扫，10 分钟有效</div></div>
   <ol class="stp"><li><span>用手机扫左边的码<small>手机上要装了 Telegram。这台电脑装了的话，直接点 <span style="color:var(--red)">打开 Telegram</span></small></span></li><li><span>在 Telegram 里点“开始”，再点“创建”<small>名字已经填好，可以改。机器人归你自己所有</small></span></li><li><span>回到这里，自动接好<small>不用复制粘贴任何东西</small></span></li></ol></div>
   <div class="or">已经有机器人？<span class="fld">粘贴 BotFather 给你的钥匙（token）</span><span class="b ln">接上</span></div></div></div>`)
// ---- 怎么转发 ----
const ar = `<span class="ar"><svg width="58" height="44" viewBox="0 0 58 44" fill="none" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h50M46 5l7 7-7 7" stroke="#2a9bd6"/><path d="M55 32H5M12 25l-7 7 7 7" stroke="#a02c20"/></svg></span>`
const bx = (c, i, b, s) => `<div class="bx ${c}"><span class="i">${ic(i, 30, 1.7)}</span><b>${b}</b><small>${s}</small></div>`
S[6] = () => `<div class="board" style="width:1460px"><h1>消息怎么转，谁能先开口</h1><p class="lead"><span style="color:#1c7fb5">蓝色箭头</span>是对方发来，<span style="color:#a02c20">红色箭头</span>是我回过去。中间只经过 Telegram 官方接口和我们自己的服务器。</p>
  <div class="flow"><div class="lane">${bx('t', 'me', 'Maria', '用自己的 Telegram')}${ar}${bx('t', 'bot', '小明的机器人', '在 Telegram 上<br>归小明所有')}${ar}${bx('h', 'srv', '河马服务器', '核对来源、去掉重复、加密保存<br>图片语音转好，按顺序发，记下送到没有')}${ar}${bx('u', 'msg', '小明的“消息”', '手机、电脑都行<br>小明不用开着 Telegram')}</div></div>
  <div class="cant"><div class="cn y"><h3>这些人可以聊</h3>
    <div><i>✓</i><span>点过你的链接或二维码的人<small>TA 先点“开始”，之后你随时能发</small></span></div><div><i>✓</i><span>自己搜到你机器人、发过消息的人<small>先进“陌生消息”</small></span></div><div><i>✓</i><span>你在 Telegram 里邀请过的人<small>一次最多 10 个，邀请以后你可以先开口（Telegram 2026 年 11 月新开放）</small></span></div></div>
   <div class="cn n"><h3>这些做不到</h3>
    <div><i>✗</i><span>只凭手机号或 @用户名，就发给没联系过的人<small>Telegram 规定机器人不能主动找人</small></span></div><div><i>✗</i><span>让对方看到你自己的 Telegram 账号<small>对方看到的是机器人；想用自己的账号回，是第三批</small></span></div><div><i>✗</i><span>知道对方读没读、在不在线<small>Telegram 不告诉机器人</small></span></div></div></div></div>`
document.getElementById('app').innerHTML = S[Number(Q.get('s')) || 1]()
