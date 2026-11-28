// 原型用：注入左侧导航和顶栏。正式实现见 OBJECT_STORAGE_DESIGN.md 第 8 节。
(function () {
  var nav = [['监控'], ['#', '总览'], ['#', 'API 监控'], ['#', 'Worker 和任务'], ['商家'], ['#', '商户'], ['#', '商品'],
    ['系统'], ['#', '密钥设置'], ['storage', '对象存储和 CDN'], ['#', '操作记录']];
  var h = '<div class="brand">河马点餐系统<small>平台管理后台</small></div>';
  nav.forEach(function (n) {
    if (n.length === 1) h += '<div class="grp">' + n[0] + '</div>';
    else h += '<a class="' + (n[0] === 'storage' ? 'on' : '') + '">' + n[1] + '</a>';
  });
  document.querySelector('.side').innerHTML = h;
  document.querySelector('.top').innerHTML = '<h1>对象存储和 CDN</h1><span class="grow"></span><span class="tag">中文 / EN</span><span>admin</span><a class="btn link">退出</a>';
})();
