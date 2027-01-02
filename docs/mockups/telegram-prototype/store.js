// 店铺版（第二批）效果图：客户消息页接上 Telegram。后台外框照 customer-messages-prototype 的样子。
const sv = (d, s = 16, w = 2) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="none" stroke="currentColor" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`
const I = {
  search: (s = 16) => sv('<circle cx="11" cy="11" r="6.5"/><path d="m20 20-4.2-4.2"/>', s, 2),
  dots: (s = 18) => sv('<circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/>', s, 2.6),
  bolt: (s = 14) => sv('<path d="M13 3 5 13.5h6L10 21l8-10.5h-6z"/>', s, 2),
  bell: (s = 15) => sv('<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 20a2 2 0 0 0 4 0"/>', s, 2),
  gear: (s = 14) => sv('<circle cx="12" cy="12" r="3"/><path d="M12 3v2.5M12 18.5V21M3 12h2.5M18.5 12H21M5.6 5.6l1.8 1.8M16.6 16.6l1.8 1.8M5.6 18.4l1.8-1.8M16.6 7.4l1.8-1.8"/>', s, 2),
  info: (s = 14) => sv('<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/>', s, 2.2),
  smile: (s = 22) => sv('<circle cx="12" cy="12" r="8.5"/><path d="M8.5 14.5a4.2 4.2 0 0 0 7 0"/><path d="M9 9.8h.01M15 9.8h.01" stroke-width="2.4"/>', s, 1.8),
  clip: (s = 22) => sv('<path d="m20 11.5-7.8 7.8a5 5 0 0 1-7.1-7.1l8.3-8.3a3.4 3.4 0 0 1 4.8 4.8l-8.2 8.2a1.7 1.7 0 0 1-2.4-2.4l7.5-7.5"/>', s, 1.8),
  send: (s = 22) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="currentColor"><path d="M3.4 20.4 21 12 3.4 3.6 3.4 10l12.6 2-12.6 2z"/></svg>`,
  mic: (s = 22) => sv('<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21"/>', s, 1.9),
  ticks: (s = 14) => sv('<path d="M2 12.5l4 4L14 8.5M10 16.5l1 0L22 8.5"/>', s, 2),
  chat: (s = 40) => sv('<path d="M4 5h12v8H8l-4 3z"/><path d="M9 16v1h7l4 3v-9h-3"/>', s, 1.7),
  back: (s = 22) => sv('<path d="m15 5-7 7 7 7"/>', s, 2.4),
  menu: (s = 22) => sv('<path d="M4 7h16M4 12h16M4 17h16"/>', s, 2.2),
  user: (s = 18) => sv('<circle cx="12" cy="8.5" r="3.5"/><path d="M5 20a7 7 0 0 1 14 0"/>', s, 2),
  ban: (s = 15) => sv('<circle cx="12" cy="12" r="8.5"/><path d="m6 6 12 12"/>', s, 2),
  flag: (s = 15) => sv('<path d="M5 21V4h11l-2 4 2 4H5"/>', s, 2),
  chev: (s = 12) => sv('<path d="m6 9 6 6 6-6"/>', s, 2.6),
  wifi: (s = 15) => sv('<path d="M2 9a15 15 0 0 1 20 0M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M12 19.5h.01"/>', s, 2.2),
}
const board = (title, lead, inner) => `<div class="board"><h2>${title}</h2><p class="lead">${lead}</p>${inner}</div>`
// 头像颜色按顾客固定（取自后台暖色），有名字用名字第一个字，没名字用尾号后两位
const C = {
  chen: { name: '陈小姐', tail: '4567', color: '#b5532a', online: true, time: '12:36', last: '<span class="me">你：</span>好的陈小姐，已经帮您改好地址，骑手到楼下会打给您', chips: [['ord', 'MAK000012', '已打包'], ['hand', '小林处理中']] },
  g33: { name: '', tail: '4433', color: '#2f6b4f', online: true, time: '12:35', last: '请问今天还有卤肉饭吗？', unread: 1 },
  maria: { name: 'Maria', tg: '@maria_s', color: '#7a4a8c', time: '12:36', last: 'For 20 people, Saturday lunch. Can you deliver?', chips: [['t', 'Telegram']] },
  ramon: { name: 'Ramon', tg: '@ramon88', color: '#2f6ea3', time: '11:20', last: 'How much is the beef noodle?', unread: 2, chips: [['t', 'Telegram']] },
  g71: { name: '', tail: '9171', color: '#3b5b8c', online: false, time: '11:52', last: '地址是 Trump Tower 4001 一楼大堂，到了打我电话就行，谢谢您，麻烦快一点', unread: 1, chips: [['ord', 'MAK000011', '配送中'], ['need', '需求待处理']] },
  wang: { name: '王先生', tail: '3080', color: '#9a6a1c', online: false, time: '昨天', last: '[图片]', chips: [['ord', 'MAK000009', '已送达', true]] },
  g12: { name: '', tail: '7712', color: '#a8456b', online: false, time: '12-18', last: '<span class="me">你：</span>不客气，欢迎下次再来～' },
  jun: { name: 'Jun', tail: '2290', color: '#4f6b7a', online: false, time: '12-17', last: '可以开发票吗？' },
}
const ORDER = ['maria', 'chen', 'g33', 'g71', 'ramon', 'wang', 'g12']
const PL = z => sv('<path d="M20.5 4 3.5 10.7l5 1.9M20.5 4l-2.8 15-9.2-6.4M20.5 4 8.500 12.6v6l3-3.700"/>', z, 2.4)
const avaTxt = c => c.name ? c.name[0] : c.tail.slice(-2)
const ava = (c, extra = '') => `<span class="ava ${c.name ? '' : 'dg'}" style="background:${c.color}">${avaTxt(c)}${c.tg ? `<i class="tgb">${PL(10)}</i>` : c.online ? '<i class="on"></i>' : ''}${extra}</span>`
const nameOf = c => c.tg ? `${c.name}<small>${c.tg}</small>` : c.name ? `${c.name}<small>尾号 ${c.tail}</small>` : `尾号 ${c.tail}`
const chip = ([k, a, b, done]) => k === 'ord' ? `<span class="chip ord ${done ? 'done' : ''}"><i class="dot"></i><b>#${a}</b>${b}</span>` : `<span class="chip ${k}">${a}</span>`
const row = (id, on) => {
  const c = C[id]
  return `<div class="crow ${on ? 'on' : ''} ${c.unread ? 'unread' : ''}">${ava(c)}<div style="min-width:0">
    <div class="cr1"><span class="nm">${nameOf(c)}</span><time>${c.time}</time></div>
    <div class="cr2"><span class="last">${c.last}</span>${c.unread ? `<span class="badge">${c.unread}</span>` : ''}</div>
    ${c.chips ? `<div class="cr3">${c.chips.map(chip).join('')}</div>` : ''}</div></div>`
}
const tabs = (on = 0) => `<div class="tabs">${[['全部'], ['未读', '4'], ['待处理', '1', 'am'], ['有订单'], ['Telegram']].map(([t, n, c], i) => `<span class="${i === on ? 'on' : ''}">${t}${n ? `<b class="${c || ''}">${n}</b>` : ''}</span>`).join('')}</div>`
const list = (sel, n = 7) => `<div class="list"><div class="search">${I.search()}搜索顾客、手机尾号、订单号</div>${tabs()}<div class="rows">${ORDER.slice(0, n).map(id => row(id, id === sel)).join('')}</div></div>`

// ---------- 后台外框 ----------
const nav = () => `<div class="nav"><div class="store">马卡蒂小馆</div><div class="who"><i>店主</i>店长 owner1</div>
  ${['点单', '订单列表', '客户管理', '桌台', '后厨'].map(t => `<a>${t}<span class="cv">${I.chev()}</span></a>`).join('')}
  <a>消息<span class="cv" style="transform:rotate(180deg)">${I.chev()}</span></a>
  <a class="sub on">客户消息<span class="n">4</span></a><a class="sub">客户群</a><a class="sub">骑手会话</a><a class="sub">平台消息</a><a class="sub">消息助手</a>
  ${['商品', '库存', '店铺装修', '市场营销', '财务', '配送管理', '员工'].map(t => `<a>${t}<span class="cv">${I.chev()}</span></a>`).join('')}</div>`
const phead = () => `<div class="phead"><h1>客户消息</h1><span class="sub">${I.info(13)}全店共用一个收件箱，顾客只看到店名</span><span class="sp"></span>
  <span class="pill red"><i class="d"></i>4 条未读</span><span class="pill amber"><i class="d"></i>1 个需求待处理</span>
  <span class="hbtn">${I.bolt()}快捷回复和自动回复</span><span class="hbtn">${I.bell()}新消息提醒 <span class="on">已开</span></span>
  <span class="pill gold">商家会员 · 到 2027/12/20</span></div>`

const quick = (phone = false) => `<div class="quick"><span class="lb">${I.bolt(13)}${phone ? '' : '快捷回复'}</span>${['您好，已经收到您的消息，马上为您处理。', '您的餐正在制作中，请稍等。', '骑手已经出发，很快送到。', '不好意思让您久等了。'].map(q => `<span class="q">${q}</span>`).join('')}${phone ? '' : `<span class="mg">${I.gear(13)}管理</span>`}</div>`
const box = () => `<div class="box"><div class="pillbox"><span class="tool">${I.smile()}</span><span class="ph">输入消息，回车发送…</span><span class="tool">${I.clip()}</span></div><span class="send">${I.mic()}</span></div>`
const desk = (inner) => `<div class="screenwrap"><div class="desk">${nav()}<div class="main">${phead()}${inner}</div></div></div>`


const chat = `<div class="chat rel"><div class="chead">${ava(C.maria)}<div class="ttl"><b>Maria<small>@maria_s</small></b><div class="l2"><span>Telegram</span><span>扫店里的二维码来的</span></div></div><span class="ibtn">${I.dots()}</span></div>
  <div class="tghint">TA 在 Telegram 里聊，看到的是“马卡蒂小馆”的机器人。店员谁回都行，TA 只看到店名。</div>
  <div class="msgs"><span class="day">今天</span>
  <div class="m"><div class="bub">Hi, do you do catering?<span class="meta">12:31</span></div></div>
  <div class="m me"><div class="bub">Yes! For how many people?<span class="meta">12:33 · 已送到 Telegram</span><span class="staff">小林</span></div></div>
  <div class="m"><div class="bub">For 20 people, Saturday lunch. Can you deliver?<span class="meta">12:36</span></div></div>
  </div>${quick().replace('您好，已经收到您的消息，马上为您处理。', '您好，已经收到您的消息，马上为您处理。')}${box()}</div>`
const info = `<div class="info"><div class="ccard"><div class="top">${ava(C.maria)}<div><b>Maria</b><small>@maria_s</small></div></div>
  <div class="kv"><div><span>从哪来</span>店里的二维码</div><div><span>第一次来</span>今天 12:31</div><div><span>界面语言</span>英文</div></div></div>
  <div class="sec"><h4>是不是本店的顾客</h4><div class="bindc"><b>还不知道</b>Telegram 不给手机号。请 TA 点店铺链接登录一次，这里就能看到 TA 的订单和会员。<div style="margin-top:10px"><span class="btn">发店铺链接给 TA</span></div></div></div></div>`
document.getElementById('app').innerHTML = board('第二批：店铺的“客户消息”也能接', '店铺设一个自己的机器人，TG 顾客的消息进“客户消息”，店里的人一起看、一起回，回复记着是哪位店员。', `<div class="frames" style="justify-content:center">${desk(`<div class="panel">${list('maria')}${chat}${info}</div>`)}</div>`)
