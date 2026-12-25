// 公用的小零件：图标、头像、手机外框、顶栏、关注按钮、动态卡片。
const sv = (d, s = 16, w = 2) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="none" stroke="currentColor" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`
const I = {
  heart: (s = 16) => sv('<path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z"/>', s, 1.9),
  heartf: (s = 16) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="currentColor"><path d="M12 20.5s-7.5-4.7-7.5-10.6a4.4 4.4 0 0 1 7.5-3 4.4 4.4 0 0 1 7.5 3c0 5.9-7.5 10.6-7.5 10.6z"/></svg>`,
  cmt: (s = 16) => sv('<path d="M5 6.5h14v9.5H10l-4 3v-3H5z"/>', s, 1.8),
  share: (s = 16) => sv('<path d="M5 12v7h14v-7M12 15V4M8 8l4-4 4 4"/>', s, 1.9),
  search: (s = 16) => sv('<circle cx="11" cy="11" r="6.5"/><path d="m20 20-4.2-4.2"/>', s, 2),
  dots: (s = 18) => sv('<circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/>', s, 2.6),
  add: (s = 16) => sv('<path d="M12 5v14M5 12h14"/>', s, 2.4),
  back: (s = 22) => sv('<path d="m15 5-7 7 7 7"/>', s, 2.4),
  wifi: (s = 15) => sv('<path d="M2 9a15 15 0 0 1 20 0M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M12 19.5h.01"/>', s, 2.2),
  check: (s = 14) => sv('<path d="m5 12.5 4.5 4.5L19 7.5"/>', s, 2.6),
  dn: (s = 14) => sv('<path d="m6 9 6 6 6-6"/>', s, 2.4),
  chev: (s = 14) => sv('<path d="m9 6 6 6-6 6"/>', s, 2.4),
  pin: (s = 14) => sv('<path d="M12 21s-6.5-5.6-6.5-11a6.5 6.5 0 0 1 13 0c0 5.4-6.5 11-6.5 11z"/><circle cx="12" cy="10" r="2.3"/>', s, 1.9),
  me: (s = 18) => sv('<circle cx="12" cy="8.5" r="3.8"/><path d="M4.5 20c1.2-3.6 4-5.4 7.5-5.4s6.3 1.8 7.5 5.4"/>', s, 1.9),
  users: (s = 18) => sv('<circle cx="9" cy="8.5" r="3.3"/><path d="M2.8 19.5c.9-3.2 3.2-4.8 6.2-4.8s5.3 1.6 6.2 4.8"/><path d="M16 5.6a3.2 3.2 0 0 1 0 6M18.2 15.2c1.6.7 2.6 2.1 3 4.3"/>', s, 1.8),
  msg: (s = 20) => sv('<path d="M5 6.5h14v9.5H10l-4 3v-3H5z"/>', s, 1.8),
  home: (s = 20) => sv('<path d="M4 11 12 4l8 7v9h-5v-5h-6v5H4z"/>', s, 1.8),
  plaza: (s = 20) => sv('<circle cx="12" cy="12" r="8.5"/><path d="m15.5 8.5-2 5-5 2 2-5z"/>', s, 1.7),
  bag: (s = 20) => sv('<rect x="5" y="4" width="14" height="16" rx="2"/><path d="M9 9h6M9 13h6"/>', s, 1.8),
  lock: (s = 13) => sv('<rect x="5" y="10.5" width="14" height="10" rx="2"/><path d="M8 10.5V8a4 4 0 0 1 8 0v2.5"/>', s, 2),
  bell: (s = 16) => sv('<path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15z"/><path d="M10 20a2 2 0 0 0 4 0"/>', s, 1.9),
  star: (s = 16) => sv('<path d="m12 4 2.4 5 5.4.6-4 3.7 1.1 5.4L12 16l-4.9 2.7 1.1-5.4-4-3.7 5.4-.6z"/>', s, 1.9),
  starf: (s = 16) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="currentColor"><path d="m12 3.2 2.6 5.5 6 .7-4.4 4.1 1.2 5.9L12 16.5l-5.4 2.9 1.2-5.9-4.4-4.1 6-.7z"/></svg>`,
  pen: (s = 15) => sv('<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="m13.5 6.5 4 4"/>', s, 2),
  info: (s = 15) => sv('<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>', s, 2.2),
  shop: (s = 16) => sv('<path d="M4 9.5 5.5 4h13L20 9.5M5 10v10h14V10M4 9.5a2.7 2.7 0 0 0 5.3 0 2.7 2.7 0 0 0 5.4 0 2.7 2.7 0 0 0 5.3 0M10 20v-5h4v5"/>', s, 1.8),
  flame: (s = 12) => `<span style="font-size:${s}px;line-height:1">🔥</span>`,
  arrow: (s = 34) => sv('<path d="M4 12h15M13 6l6 6-6 6"/>', s, 2.4),
  eye: (s = 16) => sv('<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z"/><circle cx="12" cy="12" r="2.8"/>', s, 1.8),
  x: (s = 14) => sv('<path d="M6 6l12 12M18 6 6 18"/>', s, 2.2),
  gift: (s = 16) => sv('<rect x="4" y="9" width="16" height="11" rx="1.5"/><path d="M3 9h18V6H3zM12 6v14M12 6c-1.5-3-5-3-5-.8C7 6.5 10 6 12 6zm0 0c1.5-3 5-3 5-.8C17 6.5 14 6 12 6z"/>', s, 1.8),
  chart: (s = 16) => sv('<path d="M4 20V5M4 20h16M8 16v-4M12 16V9M16 16v-6"/>', s, 2),
}
const board = (title, lead, inner) => `<div class="board"><h2>${title}</h2><p class="lead">${lead}</p>${inner}</div>`

// 人和店
const U = {
  maria: { c: '#7a4a8c', l: 'M', name: 'Maria 爱吃辣', lv: 5, bio: '辣不怕，只怕不够辣 🌶' },
  jie: { c: '#2f6b4f', l: '杰', name: '阿杰', lv: 3, bio: '周末到处找吃的' },
  chen: { c: '#2b5a8f', l: '陈', name: '陈太太', lv: 4, bio: '两个娃的妈，会做饭也爱探店' },
  yu: { c: '#8c3b5b', l: '雨', name: '小雨', lv: 2, bio: '奶茶三分糖' },
  ken: { c: '#4f6d7a', l: 'K', name: 'Ken', lv: 2, bio: 'BGC 上班' },
  may: { c: '#b5532a', l: '阿', name: '阿May', lv: 6, bio: '宿务生活 · 海鲜和潜水' },
  wu: { c: '#6d4c8a', l: '吴', name: '吴先生', lv: 1, bio: '' },
  zhou: { c: '#3b5b8c', l: '周', name: '小周', lv: 3, bio: '' },
  mk: { s: 1, c: '#a02c20', l: '马', name: '马卡蒂小馆', bio: '营业中 · 0.8 公里' },
  xiang: { s: 1, c: '#7f1d14', l: '湘', name: '一品湘', bio: '营业中 · 2.1 公里' },
  cha: { s: 1, c: '#2f7a55', l: '茶', name: '茶里 Chali', bio: '休息中 · 明天 10:00 开' },
  bbq: { s: 1, c: '#8a5c36', l: '烤', name: '老街烧烤', bio: '营业中 · 3.4 公里' },
  sea: { s: 1, c: '#2b6f8f', l: '海', name: '海港海鲜（宿务）', bio: 'Cebu · 不在配送范围' },
}
const av = (u, z = 36) => `<span class="f-av ${u.s ? 's' : ''}" style="background:${u.c};width:${z}px;height:${z}px;font-size:${Math.round(z * .42)}px">${u.l}</span>`
const lv = u => u.s ? '<i class="f-biz">商家</i>' : `<i class="f-lv">Lv${u.lv}</i>`
const G = {
  red: 'linear-gradient(135deg,#d9482b,#9c2a1c)', or: 'linear-gradient(135deg,#f0a64b,#d97a2b)', gr: 'linear-gradient(135deg,#8cc49a,#4d8c62)',
  bl: 'linear-gradient(135deg,#9cc0e2,#5a86b8)', cr: 'linear-gradient(135deg,#f6e2b8,#e6bf7a)', pk: 'linear-gradient(135deg,#f5c1b5,#e0806f)',
  br: 'linear-gradient(135deg,#c79a6e,#8a5c36)', pu: 'linear-gradient(135deg,#c2aae0,#7a5aa8)', tl: 'linear-gradient(135deg,#8fd0cf,#3f8f95)',
}
const cv = (em, g = 'cr', st = '', inner = '') => `<span class="f-cv" style="background:${G[g]};${st}"><span>${em}</span>${inner}</span>`
const vid = t => `<span class="play"></span><span class="dur">${t}</span>`

// 手机外框
const sbar = (cls = 'qibao', t = '18:30') => `<div class="cbar-s ${cls}"><span>${t}</span><span style="display:flex;gap:6px;align-items:center">${I.wifi()}<span style="width:24px;height:11px;border:1.5px solid currentColor;border-radius:3px;display:inline-block;position:relative"><i style="position:absolute;inset:1.5px;right:5px;background:currentColor;border-radius:1px"></i></span></span></div>`
const phone = (inner, cap, home = 'dk') => `<div class="colc"><div class="cphone"><div class="cscreen">${inner}<span class="homebar ${home}"></span></div></div>${cap ? `<div class="cap">${cap}</div>` : ''}</div>`
const wbar = (t, r = '', cls = 'cream') => `${sbar(cls)}<div class="wbar"><span class="ic">${I.back()}</span><b ${r ? 'style="margin-right:0"' : ''}>${t}</b>${r}</div>`
const tabbar = (on = 1) => `<div class="f-tabbar">${[[I.home(), '首页'], [I.plaza(), '广场'], [I.msg(), '消息', 2], [I.bag(), '订单'], [I.me(20), '我的']].map(([i, t, n], k) => `<span class="${k === on ? 'on' : ''}">${i}${t}${n ? `<em>${n}</em>` : ''}</span>`).join('')}</div>`
// 手机红色顶栏：八个频道，“关注”排第一
const CH = [['fo', '关注'], ['fd', '动态'], ['ev', '活动'], ['nw', '新闻'], ['mk', '二手'], ['hm', '房屋'], ['jb', '招聘'], ['yp', '黄页']]
const ptop = (on = 'fo', dot = false) => `${sbar()}<div class="z-ptop qibao"><div class="r1"><span class="ct">${I.pin(16)}Makati <small>100 公里内</small>${I.dn(13)}</span><span class="sr">${I.search(19)}</span><span class="sr" style="margin-left:0">${I.me(20)}</span></div>
  <div class="f-chs">${CH.map(([k, t]) => `<span class="${k === on ? 'on' : ''} ${k === 'fo' && dot ? 'dot' : ''}">${t}</span>`).join('')}</div></div>`
const col = (inner, st = '') => `<div class="f-col" style="${st}">${inner}</div>`
const mk = n => `<b class="z-mk" style="position:static;display:inline-block;vertical-align:middle;margin-right:6px">${n}</b>`
const mka = (n, st = 'left:-12px;top:-10px') => `<b class="z-mk" style="position:absolute;${st};z-index:12">${n}</b>`
const sw = (on = true) => `<span class="z-sw ${on ? 'on' : ''}"></span>`
// 行内的小图标（公用样式里 svg 是块级的）
const il = s => s.replace('<svg', '<svg style="display:inline-block;vertical-align:-2px"')
const go = (t, s = 11) => `<span class="f-go">${t}${I.chev(s)}</span>`
const notes = (arr, st = '') => `<div class="z-notes" style="${st}">${arr.map((t, i) => `<p><b class="n">${i + 1}</b><span>${t}</span></p>`).join('')}</div>`

// 关注按钮的四个样子
const fb = (k = 'add', cls = '') => ({
  add: `<span class="f-btn ${cls}">${I.add(13)}关注</span>`,
  back: `<span class="f-btn ${cls}">回关</span>`,
  on: `<span class="f-btn on ${cls}">已关注</span>`,
  both: `<span class="f-btn on ${cls}">互相关注</span>`,
  off: `<span class="f-btn dis ${cls}">不接受新的关注</span>`,
}[k])

// 头像行里的一个
const who = (u, o = {}) => `<span class="f-who ${o.new ? 'new' : ''} ${u.s ? 'sq' : ''}"><span class="rg">${av(u, o.z || 46)}</span>${o.star ? `<span class="st">${I.starf(11)}</span>` : ''}<b>${o.nm || u.name.split(' ')[0]}</b></span>`

// 关注页的单列大卡
function post(u, o) {
  const med = o.med ? `<div class="f-med ${o.g || 'g1'}">${o.med}</div>` : ''
  const att = o.att ? `<div class="f-att">${o.att}</div>` : ''
  const cm = o.cm ? `<div class="f-cm">${o.cm.map(([a, t]) => `<span><b>${a}：</b>${t}</span>`).join('')}${o.cmMore ? `<small>查看全部 ${o.cmMore} 条评论</small>` : ''}</div>` : ''
  return `<div class="f-post" ${o.st ? `style="${o.st}"` : ''}>
    <div class="hd">${av(u, 40)}<span class="nm"><b>${u.name} ${lv(u)}${o.star ? `<span style="color:#e2a93b;display:inline-flex">${I.starf(13)}</span>` : ''}</b><small>${o.when}${o.tag ? ` <i class="f-tag ${o.tagc || ''}">${o.tag}</i>` : ''}</small></span><span class="f-mo">${I.dots()}</span></div>
    ${o.tx ? `<div class="tx">${o.tx}</div>` : ''}${med}${att}
    <div class="f-act"><span class="${o.liked ? 'liked' : ''}">${o.liked ? I.heartf(17) : I.heart(17)}${o.likes}</span><span>${I.cmt(17)}${o.cms}</span><span>${I.share(17)}分享</span>${u.s && !o.noshop ? `<span class="f-sp">${o.far ? '<i class="f-tag gr" style="margin-right:6px">不在配送范围</i>' : ''}<span class="f-btn on sm">${I.shop(13)}进店</span></span>` : ''}</div>${cm}</div>`
}

// 动态页的双列小卡
function card(u, o) {
  const bd = o.fo ? `<span class="f-bdg fo">${I.check(10)}关注</span>` : o.hot ? `<span class="f-bdg hot">${I.flame(11)}热门</span>` : ''
  const body = o.em ? cv(o.em, o.g, `height:${o.h || 130}px`, o.v ? vid(o.v) : '') : ''
  return `<div class="f-card ${o.em ? '' : 'txt'} ${o.hl ? 'hl' : ''}">${bd}${body}<div class="tt" ${!o.em && bd ? 'style="padding-top:30px"' : ''}>${o.t}</div>
    <div class="lc ${o.far ? 'far' : ''}">${I.pin(11)}${o.loc}</div><div class="by">${av(u, 20)}<span>${u.name.split(' ')[0]}</span>${u.s ? '' : `<i class="f-lv">Lv${u.lv}</i>`}<span class="lk">${I.heart(12)}${o.n}</span></div></div>`
}

// 推荐关注、列表里的一行
const li = (u, sub, right, o = {}) => `<div class="f-li ${o.dim ? 'dim' : ''}">${av(u, o.z || 42)}<span class="nm"><b>${u.name} ${lv(u)}${o.tag || ''}</b><small>${sub}</small></span>${right}</div>`

// 电脑版的浏览器外框和广场顶栏
const pcTop = (on, o = {}) => `<div class="z-row1">${o.mk ? mk(o.mk) : ''}<span class="z-city">${I.pin(17).replace('<svg', '<svg class="p"')}Makati<small>100 公里内</small>${I.dn()}</span><span class="z-vsep"></span>
  <nav class="z-chans">${[['fo', '关注'], ['fd', '动态'], ['ev', '活动'], ['nw', '新闻'], ['mk', '二手闲置'], ['hm', '房屋'], ['jb', '求职招聘'], ['yp', '黄页']].map(([k, t]) => `<a class="${k === on ? 'on' : ''} ${k === 'fo' && o.dot ? 'dot' : ''}">${t}${k === 'nw' ? '<em>3</em>' : ''}</a>`).join('')}</nav>
  <span class="z-search" style="flex-basis:230px">${I.search(16)}${o.sr || '搜动态、用户、店铺'}</span><span class="z-wbtn">${I.pen(15)}发言</span><span class="z-mbtn">${I.me(17)}我的${I.dn(13)}</span></div>`
const win = (url, body) => `<div class="z-win"><div class="z-chrome"><i></i><i></i><i></i><div class="url">${url}</div></div>
  <div class="z-cnav qibao"><span class="brand">外卖商城</span><a>首页</a><a class="on">广场</a><a>我的订单</a><a>个人中心</a><span class="grow"></span><span class="lang">中文</span><span>${I.msg()}</span><span class="avc">${I.me(20)}</span></div>
  <div class="z-pcbody">${body}</div></div>`
