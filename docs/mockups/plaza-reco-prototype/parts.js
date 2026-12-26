// 推荐系统效果图多出来的小零件。图标、头像、手机外框在 ../follow-prototype/parts.js。
Object.assign(I, {
  tune: (s = 18) => sv('<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2.2"/><circle cx="9" cy="17" r="2.2"/>', s, 1.9),
  up: (s = 12) => sv('<path d="M12 19V6M6 11l6-6 6 6"/>', s, 2.6),
  down: (s = 12) => sv('<path d="M12 5v13M6 13l6 6 6-6"/>', s, 2.6),
  book: (s = 16) => sv('<path d="M6 4h12v16l-6-4-6 4z"/>', s, 1.9),
  off: (s = 16) => sv('<circle cx="12" cy="12" r="8.5"/><path d="m6 6 12 12"/>', s, 1.9),
  flag: (s = 16) => sv('<path d="M6 21V4M6 5h11l-2 4 2 4H6"/>', s, 1.9),
  cam: (s = 20) => sv('<rect x="3.5" y="7" width="17" height="12" rx="2"/><circle cx="12" cy="13" r="3.2"/><path d="M8.5 7 10 4.5h4L15.5 7"/>', s, 1.8),
  clock: (s = 14) => sv('<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>', s, 2),
  globe: (s = 16) => sv('<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17M12 3.5c3 3 3 14 0 17M12 3.5c-3 3-3 14 0 17"/>', s, 1.7),
  filter: (s = 16) => sv('<path d="M4 6h16l-6 7v5l-4 2v-7z"/>', s, 1.9),
})
Object.assign(U, {
  lin: { c: '#3f7f6a', l: '林', name: '小林', lv: 1, bio: '刚到达沃' },
  sg: { c: '#a8632a', l: '慧', name: '慧姐的厨房', lv: 5, bio: '新加坡 · 家常做法' },
  amy: { c: '#5a6fb0', l: 'A', name: 'Amy 在宿务', lv: 4, bio: '' },
  dv1: { c: '#7a5a3a', l: '黄', name: '黄姐', lv: 2, bio: '' },
  dv2: { c: '#4a7a8c', l: 'T', name: 'Tony', lv: 2, bio: '' },
  hot: { s: 1, c: '#b3261e', l: '渝', name: '渝味老火锅', bio: '营业中 · 1.2 公里' },
  zhou2: { s: 1, c: '#8a6a2a', l: '粥', name: '潮汕砂锅粥', bio: '达沃' },
  qing: { c: '#3d7a5a', l: '晴', name: '晴天去哪玩', lv: 3, bio: '' },
  lily: { c: '#7a6a9a', l: 'L', name: 'Lily', lv: 2, bio: '' },
})
// 手机红色顶栏：可以换城市
const rtop = (city = 'Makati', on = 'fd') => `${sbar()}<div class="z-ptop qibao"><div class="r1"><span class="ct">${I.pin(16)}${city} <small>100 公里内</small>${I.dn(13)}</span><span class="sr">${I.search(19)}</span><span class="sr" style="margin-left:0">${I.me(20)}</span></div>
  <div class="f-chs">${CH.map(([k, t]) => `<span class="${k === on ? 'on' : ''}">${t}</span>`).join('')}</div></div>`
// 动态频道的三个标签页：推荐 · 附近 · 热门
const rseg = (on = 0, right = '') => `<div class="r-head"><div class="f-seg">${['推荐', '附近', `${I.flame(11)} 热门`].map((t, i) => `<span class="${i === on ? 'on' : ''}">${t}</span>`).join('')}</div>${right}</div>`
const rset = () => `<span class="r-set">${I.tune(17)}</span>`
const rtopics = (arr = ['全部', '晒单', '求推荐', '新店', '优惠', '商家动态']) => `<div class="f-chipbar" style="padding:8px 12px 0">${arr.map((t, i) => `<span class="${i ? '' : 'on'}" style="${i ? 'border:0;background:none;padding:4px 6px' : ''}">${t}</span>`).join('')}</div>`
// 卡片上的一句理由
const why = (t, k = '') => `<span class="r-why ${k}">${t}</span>`
// 双列小卡，多了：理由、来处、右上角的“…”
function rcard(u, o) {
  const bd = o.fo ? `<span class="f-bdg fo">${I.check(10)}你关注的</span>`
    : o.hot ? `<span class="f-bdg hot">${I.flame(11)}${o.far ? '外地热门' : '热门'} ${o.hot}${o.rise ? ' ↑' : ''}</span>`
      : o.pick ? `<span class="f-bdg r-pick">平台推荐</span>` : ''
  const body = o.em ? cv(o.em, o.g, `height:${o.h || 120}px`, o.v ? vid(o.v) : '') : ''
  const card = `<div class="f-card ${o.em ? '' : 'txt'} ${o.hl ? 'hl' : ''} ${o.dim ? 'r-dim' : ''}" ${o.st ? `style="${o.st}"` : ''}>${bd}${body}<span class="r-dots ${o.em ? 'on' : ''}">${I.dots(15)}</span><div class="tt" ${!o.em && bd ? 'style="padding-top:30px"' : ''}>${o.t}</div>
    ${o.why ? `<div class="r-whyrow">${why(o.why, o.wk || '')}</div>` : ''}
    <div class="lc ${o.far ? 'far' : ''}">${I.pin(11)}${o.loc}</div><div class="by">${av(u, 20)}<span>${u.name.split(' ')[0]}</span>${u.s ? '<i class="f-biz">商家</i>' : `<i class="f-lv">Lv${u.lv}</i>`}<span class="lk ${o.liked ? 'on' : ''}">${I.heart(12)}${o.n}</span></div></div>`
  return o.mk ? `<div class="r-wrap">${o.mk}${card}</div>` : card
}
const wf = (L, R, st = '') => `<div class="f-wf" style="${st}"><div>${L}</div><div>${R}</div></div>`
// 读者是谁（手机底下的小牌子）
const reader = (u, t, tags) => `<div class="r-reader">${av(u, 38)}<span><b>${t}</b><small>${tags}</small></span></div>`
// 推荐设置里“我的兴趣”的一行：标签、最常看的关键词、删掉
const rint = (t, kw, nw) => `<div class="r-int"><span class="g"><b>${t}</b>${nw ? '<i class="f-tag rd">新</i>' : ''}<small>${kw}</small></span><span class="v">${I.x(14)}</span></div>`
const rtag = (t, k = '') => `<span class="r-tag ${k}">${t}</span>`
// 后台外框
const adminNav = () => `<div class="nav"><div class="store">平台后台</div><div class="who"><i>管理员</i> admin</div>
  <a>首页</a><a>商户</a><a>订单</a><a class="on">社区管理</a><a class="sub">待审</a><a class="sub">举报</a><a class="sub" style="color:#fff;font-weight:700">推荐和热度<i class="new">新</i></a><a class="sub">关注</a><a class="sub">活动</a><a class="sub">房屋</a><a class="sub">广场城市</a><a>设置</a></div>`
const adminTabs = on => `<div class="tabs" style="padding:0;flex:none">${['总览', '热度规则', '推荐规则', '试算', '热门动态 <b class="am">3</b>', '查一查', '兴趣标签'].map((t, i) => `<span class="${(Array.isArray(on) ? on.includes(i) : i === on) ? 'on' : ''}">${t}</span>`).join('')}</div>`
const desk = (w, h, on, sub, body) => `<div style="display:flex;justify-content:center"><div class="screenwrap"><div class="desk" style="width:${w}px;height:${h}px">${adminNav()}<div class="main"><div class="phead"><h1>推荐和热度</h1><span class="sub">${sub}</span></div>${adminTabs(on)}${body}</div></div></div></div>`
// 小输入框
const inp = (v, u = '', w = '') => `<span class="m-in r-in" ${w ? `style="width:${w}px"` : ''}>${v}${u ? `<span class="u">${u}</span>` : ''}</span>`
// 一行横条（一种颜色，数字写在条的末端）
const bars = (rows, max, unit = '%', lw = 150) => `<div class="r-bars" style="grid-template-columns:${lw}px 1fr">${rows.map(([t, v, s]) => `<span class="lb">${t}${s ? `<small>${s}</small>` : ''}</span><span class="tr"><i style="width:${(v / max * 100).toFixed(1)}%"></i><b>${v}${unit}</b></span>`).join('')}</div>`
