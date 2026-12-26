// What the hippo says when a person stops on a page (internal/help/tips/*.json,
// docs/HELPER_DESIGN.md §12.5): one or two sentences, at most 40 characters in
// Chinese; {n} is a count, {k} the keys that open the search, {@key} a button as
// the screen names it. The other languages are in src/locales; the tips come
// with the catalog in all twelve (internal/help/texts.json).
import { extend } from '../i18n'

extend({
  // == merchant ==
  'fh.tip.m.import': ['拍一张价目表，就能一次建好全部商品，试试图片识别导入。', 'Snap your price list and all your items are made at once. Try importing from a photo.'],
  'fh.tip.m.options': ['大小杯、加料、少冰这些，做一个选项模板，很多商品都能套用。', 'Sizes, toppings, less ice: make one option template and use it on many items.'],
  'fh.tip.m.channels': ['有的商品只想堂食卖？可以单独设它在哪里卖。', 'Some items only for dine-in? You can set where each item is sold.'],
  'fh.tip.m.print': ['小票没打出来？点开订单就能补打一张。', 'A receipt didn’t print? Open the order to print it again.'],
  'fh.tip.m.sound': ['想来新订单时响一声？勾上提示音，电脑音量也要开着。', 'Want a sound for each new order? Turn on the order sound and keep the volume up.'],
  'fh.tip.m.find': ['找一张单，输入序号、订单号或电话就行。', 'To find an order, type its number or the customer’s phone.'],
  'fh.tip.m.pause': ['临时忙不过来，可以先暂停接单，忙完记得打开。', 'Too busy for a while? Pause new orders, and turn them back on later.'],
  'fh.tip.m.table_qr': ['每张桌贴一个桌码，顾客扫码就能自己点单。', 'Put a table code on each table and guests can order by scanning it.'],
  'fh.tip.m.roles': ['经理、接单员各能做什么，可以在{@rp.nav}里勾。', 'What managers and order takers may do is ticked in {@rp.nav}.'],
  'fh.tip.m.pin': ['设一个授权码，接单员遇到没权限的操作，你输码就能放行。', 'Set an approval code: when an order taker lacks a permission, you type the code to let it through.'],
  'fh.tip.m.promo_try': ['活动发布前，可以先试算顾客实际能减多少。', 'Before publishing an offer, try it to see what customers would really save.'],
  'fh.tip.m.member_find': ['找会员，输入电话、会员号或名字就行。', 'To find a member, type their phone, member number or name.'],
  'fh.tip.m.stats_export': ['统计可以导出 Excel，发给会计或自己再算。', 'The statistics export to Excel, for your accountant or your own sums.'],
  'fh.tip.m.zone_fee': ['远一点的区域可以设不同的配送费和起送。', 'Farther areas can have their own delivery fee and minimum order.'],
  'fh.tip.m.quick': ['常回的话存成快捷回复，点一下就发出去。', 'Save the replies you send often and send them in one tap.'],
  'fh.tip.search': ['找不到某个功能？按 {k}，打几个字就能找到。', 'Can’t find something? Press {k} and type a few words.'],
  'fh.tip.m.ask': ['找不到按钮在哪？点我，说说想做什么。', 'Can’t find a button? Tap me and say what you want to do.'],
  'fh.tip.m.todo_guide': ['开店还差 {n} 步，做完就能开始营业。', 'Steps left before you open: {n}. Finish them to start selling.'],
  'fh.tip.m.todo_requests': ['有 {n} 个员工申请等你处理。', 'Staff requests waiting for you: {n}.'],
  'fh.tip.m.todo_checklists': ['今天的清单还有 {n} 项没做，点{@dk.desk.mine}看看。', 'Tasks left on today’s checklists: {n}. Open {@dk.desk.mine} to see them.'],
  // == customer ==
  'fh.tip.c.place': ['点最上面的地址就能换收货地址，附近的店跟着换。', 'Tap the address at the top to change where you get delivery; the stores nearby change with it.'],
  'fh.tip.c.again': ['想再点上次那些？在订单下面点{@ol.again}就行。', 'Want the same as last time? Select {@ol.again} under the order.'],
  'fh.tip.c.order_edit': ['地址或电话写错了，可以在订单里自己改。', 'Wrong address or phone? You can fix it in the order yourself.'],
  'fh.tip.c.contact': ['这单有问题，可以点{@ch.contact_store}直接和店铺说。', 'A problem with this order? Select {@ch.contact_store} to tell the store directly.'],
  'fh.tip.c.push': ['打开消息提醒，店铺回复、订单有进展马上知道。', 'Turn on notifications to know at once when a store replies or an order moves on.'],
  'fh.tip.c.home': ['把网站加到手机主屏幕，下次一点就打开。', 'Add the site to your home screen and open it in one tap next time.'],
  'fh.tip.c.language': ['想换显示语言？在个人资料里就能换。', 'Want another language? You can change it in your profile.'],
  'fh.tip.c.no_dm': ['不想被群友私聊？可以把私聊关掉。', 'Don’t want direct messages from group members? You can turn them off.'],
  'fh.tip.c.ask': ['不知道在哪改、在哪找？点我问一问。', 'Not sure where to find or change something? Tap me and ask.'],
  // == work ==
  'fh.tip.w.checklist': ['今天要做的事在清单里，到点一件件做，要拍照的照着拍。', 'Today’s tasks are on the checklist: do them as they come up, with a photo where asked.'],
  'fh.tip.w.request': ['请假、补卡、报销，在这里提申请，经理批了会告诉你。', 'Leave, a missed clock-in, expenses: ask here and you’ll hear once the manager approves.'],
  'fh.tip.w.learn': ['店里的培训手册和考试都在这里，必学的先学。', 'The store’s training and tests are here. Start with the required ones.'],
  'fh.tip.w.swap': ['那天有事？可以和同事换班，对方和经理同意就行。', 'Busy that day? Swap shifts with a colleague once they and the manager agree.'],
  'fh.tip.w.language': ['工作台的语言可以换成你最看得懂的。', 'You can switch the workbench to the language you read best.'],
})
