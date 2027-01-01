// The texts of 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §4–§7): gj.*
// gj.f.<key> a feature's name, gj.d.<key> what it does, gj.u.<key> whom it
// suits, gj.a.<key> what appears once it is on, gj.w.<key> what staff see.
import { extend, t } from '../../i18n'
import '../../officeNav'
export { featureName } from '../../officeNav'

extend({
  'gj.title': ['进阶功能', 'Advanced features'],
  'gj.sub': ['新店默认只有普通版。下面的功能都免费，按需要打开；关掉只是藏起来，数据留着。', 'New stores start with the basics. Everything below is free: turn on what you need. Turning one off only hides it; the data stays.'],
  'gj.read_only': ['只有店主能打开或关掉，你可以先看看有哪些。', 'Only the owner can turn these on or off. You can look through them.'],
  'gj.g.order': ['点单和订单', 'Ordering and orders'],
  'gj.g.delivery': ['配送', 'Delivery'],
  'gj.g.staff': ['员工', 'Staff'],
  'gj.g.stock': ['库存', 'Stock'],
  'gj.g.members': ['会员和营销', 'Members and marketing'],
  'gj.g.plaza': ['广场', 'Plaza'],
  'gj.g.store': ['店铺和接入', 'Store and connections'],
  'gj.g_on': ['开了 {n}/{m} 项', '{n} of {m} on'],
  'gj.fit': ['适合：{who}', 'Suits: {who}'],
  'gj.go': ['去设置', 'Set it up'],
  'gj.ask_owner': ['请店主打开', 'Ask the owner to turn it on'],
  'gj.locked_on': ['总部统一打开', 'Turned on by the head office'],
  'gj.locked_off': ['总部统一关闭', 'Turned off by the head office'],
  'gj.log': ['开关记录', 'Switch history'],
  'gj.log_none': ['还没有开关过。', 'Nothing has been switched yet.'],
  'gj.log_on': ['打开了「{name}」', 'turned on “{name}”'],
  'gj.log_off': ['关掉了「{name}」', 'turned off “{name}”'],
  'gj.src.owner': ['店主', 'Owner'],
  'gj.src.hq': ['总部', 'Head office'],
  'gj.src.platform': ['平台', 'Platform'],
  'gj.src.combo': ['常用组合', 'A set'],
  'gj.src.system': ['系统', 'System'],
  // the card of turning one on (§6)
  'gj.on.title': ['打开「{name}」', 'Turn on “{name}”'],
  'gj.on.adds': ['打开后会多出', 'What appears'],
  'gj.on.staff': ['员工会看到', 'What staff see'],
  'gj.on.roles': ['要改谁能做什么，在 员工 › 角色权限。', 'To change who may do what: Staff › Role permissions.'],
  'gj.on.needs': ['会一起打开：{names}', 'This turns on too: {names}'],
  'gj.on.first': ['先做这几步', 'First steps'],
  'gj.on.go': ['打开并带我做第一步', 'Turn on and show me the first step'],
  'gj.on.only': ['只打开', 'Just turn on'],
  'gj.on.just': ['打开', 'Turn on'],
  // the card of turning one off (§7)
  'gj.off.title': ['关掉「{name}」', 'Turn off “{name}”'],
  'gj.off.stop': ['先处理完下面这些才能关。', 'Finish these first, then turn it off.'],
  'gj.off.needed': ['先关掉要用它的：{names}', 'First turn off what uses it: {names}'],
  'gj.off.fix': ['去处理', 'Go'],
  'gj.off.hides': ['关掉后，菜单、页面和员工工作台里的这一项都藏起来，数据一条不删。', 'Turned off, it is hidden from the menu, the pages and the staff workbench. No data is deleted.'],
  'gj.off.again': ['关掉后可以随时再打开，数据都在。', 'You can turn it on again any time; everything will be there.'],
  'gj.off.go': ['关掉', 'Turn off'],
  // what keeps one on (GJ6); {items} the first few of them
  'gj.b.platform_orders': ['还有 {n} 张平台单没完成：{items}', '{n} platform orders not finished: {items}'],
  'gj.b.queue_waiting': ['还有 {n} 个号在排：{items}', '{n} numbers still in the queue: {items}'],
  'gj.b.stations_active': ['还有 {n} 个工作台在用：{items}。先停用工作台。', '{n} kitchen stations in use: {items}. Switch them off first.'],
  'gj.b.exams_running': ['有 {n} 人正在考试：{items}', '{n} people taking an exam now: {items}'],
  'gj.b.jobs_hiring': ['关掉时，在招的 {n} 个职位一起停招：{items}。投递和会话都留着。', 'Turning it off stops {n} open jobs: {items}. Applications and chats stay.'],
  'gj.b.roles_changed': ['改过的角色：{items}。先恢复默认权限，不然关了以后看不到却还在生效。', 'Changed roles: {items}. Set them back to the default permissions first, or the changes keep working where you can’t see them.'],
  'gj.b.stock_counts': ['还有 {n} 张盘点单没结束：{items}', '{n} stock counts not finished: {items}'],
  'gj.b.stock_transfers': ['还有 {n} 张调拨单没收：{items}', '{n} transfers not taken in: {items}'],
  'gj.b.card_sends': ['还有 {n} 次发送在进行：{items}', '{n} sends still going: {items}'],
  'gj.b.groups_active': ['还有 {n} 个群没解散：{items}', '{n} groups not closed: {items}'],
  'gj.b.meetups_going': ['还有 {n} 个活动没结束：{items}', '{n} meetups not over: {items}'],
  'gj.b.homes_listed': ['还有 {n} 套房源在架：{items}', '{n} homes still listed: {items}'],
  'gj.b.domains': ['还有 {n} 个自己的域名在用：{items}。先解绑，不然顾客手上的链接会打不开。', '{n} own domains in use: {items}. Remove them first, or customers’ links stop working.'],
  'gj.b.brands_active': ['主品牌以外还有 {n} 个品牌在用：{items}', '{n} brands besides the main one in use: {items}'],
  'gj.b.keys_live': ['还有 {n} 个密钥能用：{items}', '{n} API keys still working: {items}'],
  'gj.err.locked': ['总部锁了这一项，门店改不了。', 'The head office has locked this one.'],
  'gj.err.meet_place': ['先在配送地图上定好店铺位置。', 'Set where the store is on the delivery map first.'],
  // a page of a feature that is off (GJ8) and the helper (GJ13)
  // where a switch was before (GJ21)

  // 4.1 ordering and orders
  'gj.d.platform': ['在 Grab、foodpanda 这些外卖平台的订单也录进来，一起出餐、一起对账。', 'Enter your orders from delivery apps such as Grab and foodpanda, to cook and reconcile them with the rest.'],
  'gj.u.platform': ['也在外卖平台开店的', 'stores also on delivery apps'],
  'gj.a.platform': ['点单 › 平台下单；设置页多“外卖平台”一块；对账里有平台佣金和扣款。', 'Ordering › Platform order; a “Delivery platforms” part in Settings; platform commission and charges in Reconciliation.'],
  'gj.d.queue': ['顾客扫码或拿纸质号排队，门口的屏幕叫号。', 'Customers take a number by QR code or on paper, and a screen at the door calls them.'],
  'gj.u.queue': ['奶茶咖啡店、门口常排队的饭店', 'tea and coffee shops, restaurants with a line at the door'],
  'gj.a.queue': ['点单 › 排队叫号；叫号屏；顾客扫码取号的页面。', 'Ordering › Queue; the calling screen; the page customers take a number on.'],
  'gj.d.kitchen_plus': ['炸台、饮品台分开出票，各看各的；还能看每单做到哪了。', 'Split the kitchen into stations such as fryer and drinks, each with its own tickets, and see how far each order is.'],
  'gj.u.kitchen_plus': ['后厨有两个以上岗位的', 'kitchens with two or more stations'],
  'gj.a.kitchen_plus': ['设置页多“后厨工作台”一块；商品里能选工作台；订单列表 › 烹饪进度。', 'A “Kitchen stations” part in Settings; a station to pick for each item; Order list › Cooking progress.'],
  'gj.w.kitchen_plus': ['后厨员工按工作台分开接票。', 'Kitchen staff get the tickets of their own station.'],
  'gj.d.scheduled': ['顾客和店员下单时能选几点送、几点取。', 'Customers and staff can pick a time to deliver or collect when ordering.'],
  'gj.u.scheduled': ['常有人提前订的', 'stores that take orders ahead'],
  'gj.a.scheduled': ['下单时多“预约时间”；全部订单里多“预约”筛选。', 'A time to pick when ordering; a “Scheduled” filter in All orders.'],
  'gj.d.baskets': ['一单分几个购物篮，一家人、一群同事各点各的。', 'One order in several baskets, so that each person in a family or a team orders their own.'],
  'gj.u.baskets': ['常有团体单的', 'stores with group orders'],
  'gj.a.baskets': ['顾客点单页多“分购物篮”；后厨和小票按购物篮分开。', '“Baskets” on the ordering page; the kitchen and the receipt show each basket.'],
  'gj.d.voids_log': ['按天看退了什么、为什么、谁退的、谁授权的。', 'See by day what was voided, why, by whom and who approved it.'],
  'gj.u.voids_log': ['退货多、要查损耗的', 'stores with many voids or losses to check'],
  'gj.a.voids_log': ['订单列表 › 退货记录（按原因、员工、商品汇总）。退货本身照常在订单详情里做。', 'Order list › Voids, summed by reason, staff and item. Voiding itself stays in the order.'],
  'gj.d.stats': ['营业额、损耗、送失败，和前几天比，每块能导出 Excel。', 'Sales, losses and failed deliveries against the days before, each exported to Excel.'],
  'gj.u.stats': ['想看生意走势的', 'stores watching how business goes'],
  'gj.a.stats': ['左侧多“店铺统计”一页。', 'A “Store statistics” page in the menu.'],
  // 4.2 delivery
  'gj.d.dispatch': ['三栏看待配送、等骑手、配送中的单，骑手排队派单。', 'Three columns for orders to send, waiting for a rider and on the way, with the riders in a queue.'],
  'gj.u.dispatch': ['同时有三个以上骑手、外卖多的', 'stores with three or more riders at once'],
  'gj.a.dispatch': ['配送管理 › 配送调度（含骑手排队和调度设置）。', 'Delivery › Dispatch, with the rider queue and the dispatch settings.'],
  'gj.d.handoff_check': ['骑手出发前输小票上订单编号的后 3 位，输对才能出发，防拿错单。', 'Before leaving, riders type the last 3 digits of the order number on the receipt, so that no one takes the wrong bag.'],
  'gj.u.handoff_check': ['几个骑手同时取餐、拿错过单的', 'stores where riders have taken the wrong bag'],
  'gj.a.handoff_check': ['骑手出发前多一步输 3 位数；店员交出时逐袋核对；小票上后 3 位印大字。', 'One more step before riders leave; staff check each bag when handing over; the receipt prints the 3 digits large.'],
  'gj.w.handoff_check': ['骑手每单出发前要输 3 位数。', 'Riders type 3 digits before each trip.'],
  'gj.d.rider_chat': ['顾客在订单页直接给骑手发消息、打网络电话。', 'Customers message or call the rider from their order page.'],
  'gj.u.rider_chat': ['骑手多、顾客常找不到骑手的', 'stores where customers often can’t find the rider'],
  'gj.a.rider_chat': ['顾客订单页多“联系骑手”；消息 › 骑手会话（店里只能看）。', '“Contact rider” on the customer’s order; Messages › Rider chats, read-only for the store.'],
  'gj.w.rider_chat': ['骑手在工作台上收发顾客的消息。', 'Riders get and answer customers’ messages on the workbench.'],
  'gj.d.delivery_stats': ['看订单从哪来：地址排行、地图和热力图。', 'See where orders come from: top addresses, a map and a heat map.'],
  'gj.u.delivery_stats': ['想知道生意从哪来的', 'stores asking where business comes from'],
  'gj.a.delivery_stats': ['配送管理 › 送餐地址。', 'Delivery › Delivery addresses.'],
  'gj.d.riders': ['谁在上班、在哪、身上带着哪几单。', 'Who is on duty, where they are and which orders they carry.'],
  'gj.u.riders': ['骑手多、想看骑手在哪的', 'stores with many riders'],
  'gj.a.riders': ['配送管理 › 骑手。', 'Delivery › Riders.'],
  // 4.3 staff
  'gj.d.training': ['写手册和商品做法卡，出题考试、发合格证。', 'Write manuals and recipe cards for items, set exams and give certificates.'],
  'gj.u.training': ['常招新人的', 'stores that often take on new staff'],
  'gj.a.training': ['员工 › 培训手册；员工工作台多“学习”；后厨屏能看做法卡。', 'Staff › Training; “Learn” on the staff workbench; recipe cards on the kitchen screen.'],
  'gj.w.training': ['员工工作台底栏多“学习”。', 'The staff workbench gets a “Learn” tab.'],
  'gj.d.checklists': ['定好每天几点做什么，员工拍照打勾，逾期告诉经理。', 'Set what is done at what time each day. Staff tick with a photo; late ones go to the manager.'],
  'gj.u.checklists': ['开店、收店要检查的', 'stores with opening and closing checks'],
  'gj.a.checklists': ['员工 › 每日清单；员工工作台多“清单”；到点提醒。', 'Staff › Daily checklists; “Checklist” on the staff workbench; reminders on time.'],
  'gj.w.checklists': ['收到清单的员工，工作台多“清单”。', 'Staff given checklists get a “Checklist” tab on the workbench.'],
  'gj.d.rota': ['按周排员工的班，员工在工作台看自己的班。', 'Plan staff shifts by the week; staff see theirs on the workbench.'],
  'gj.u.rota': ['员工多、要轮班的', 'stores with many staff taking turns'],
  'gj.a.rota': ['员工 › 排班；员工工作台“我的”里多“我的排班”。', 'Staff › Rota; “My rota” under Me on the staff workbench.'],
  'gj.w.rota': ['员工在工作台“我的”里看自己的班。', 'Staff see their shifts under Me on the workbench.'],
  'gj.d.hiring': ['在广场的“招聘”发职位，收投递、约面试。', 'Post jobs in the plaza’s Jobs, get applications and set interviews.'],
  'gj.u.hiring': ['要招人的', 'stores hiring'],
  'gj.a.hiring': ['员工 › 招聘。', 'Staff › Hiring.'],
  'gj.d.attendance': ['看上下班记录、补卡，店内和骑手的工作汇总。', 'Clock-in records and fixes, and work reports for the store and the riders.'],
  'gj.u.attendance': ['按出勤算工资、要看谁做了多少的', 'stores paying by attendance'],
  'gj.a.attendance': ['员工页多“考勤”“店内工作汇总”“骑手工作汇总”。', '“Attendance”, “Store work” and “Rider work” on the Staff page.'],
  'gj.w.attendance': ['员工照常在工作台上下班。', 'Staff clock on and off on the workbench as before.'],
  'gj.d.roles': ['改店主、经理、接单员各能做什么。没打开时三个角色用默认权限。', 'Change what the owner, managers and order takers may do. Until then the three roles have the default permissions.'],
  'gj.u.roles': ['员工多、分工细的', 'stores with many staff and clear roles'],
  'gj.a.roles': ['员工页多“角色权限”。', 'A “Role permissions” tab on the Staff page.'],
  // 4.4 stock
  'gj.d.stock': ['管原料：进货、盘点、损耗、调拨，按配方扣，卖完自动售罄。', 'Manage ingredients: buying, counts, waste and transfers, used by recipe and sold out when gone.'],
  'gj.u.stock': ['要管原料、算成本的', 'stores tracking ingredients and costs'],
  'gj.a.stock': ['左侧多“库存”一组；商品多“用料”；员工工作台多“库存”。', 'A “Stock” group in the menu; ingredients on items; “Stock” on the staff workbench.'],
  'gj.w.stock': ['经理默认能管库存，接单员只能看。', 'Managers can manage stock by default; order takers can only look.'],
  // 4.5 members and marketing
  'gj.d.members': ['会员列表、资料、地址、备注，记住熟客。', 'A list of members with their details, addresses and notes, to remember regulars.'],
  'gj.u.members': ['想记住熟客、做回头客的', 'stores that want regulars back'],
  'gj.a.members': ['左侧多“会员列表”一页。不打开也照常按会员号找顾客、自动建会员号。', 'A “Member list” page in the menu. Without it, orders still find and make member numbers.'],
  'gj.d.card_sends': ['挑一批顾客发优惠卡片，召回老客。', 'Send offer cards to a chosen group of customers to win them back.'],
  'gj.u.card_sends': ['要召回老客的', 'stores winning back old customers'],
  'gj.a.card_sends': ['市场营销 › 发送记录；会员列表里能挑人发。', 'Marketing › Sent; choosing members to send to in the Member list.'],
  'gj.d.groups': ['店铺自己的顾客群：进群礼、群专享券、抢券、投票、接龙。', 'The store’s own customer group: welcome gifts, group coupons, flash coupons, polls and sign-ups.'],
  'gj.u.groups': ['有固定熟客的', 'stores with regulars'],
  'gj.a.groups': ['消息 › 客户群；顾客看到的店铺页多“粉丝群”。', 'Messages › Groups; a “Customer group” on the store page customers see.'],
  // 4.6 plaza
  'gj.d.posts': ['像朋友圈一样把店里的新鲜事发到广场，看评论和粉丝。', 'Post the store’s news to the plaza like a feed, with comments and followers.'],
  'gj.u.posts': ['想经营粉丝的', 'stores building a following'],
  'gj.a.posts': ['市场营销 › 店铺动态；店铺页多“动态”标签。', 'Marketing › Store posts; a “Posts” tab on the store page.'],
  'gj.d.meetups': ['在店里办活动，在广场召集人来。', 'Hold events at the store and gather people from the plaza.'],
  'gj.u.meetups': ['在店里办活动的', 'stores holding events'],
  'gj.a.meetups': ['市场营销 › 活动召集。', 'Marketing › Events.'],
  'gj.d.yp': ['管好本店在黄页的条目，看别人报的错。', 'Keep the store’s yellow pages entry right and see mistakes others report.'],
  'gj.u.yp': ['想在黄页露脸的', 'stores that want to be found there'],
  'gj.a.yp': ['市场营销 › 黄页。', 'Marketing › Directory.'],
  'gj.d.homes': ['顺带出租铺面、房间，发到房源频道。', 'Let a shop front or rooms on the homes channel.'],
  'gj.u.homes': ['有房出租的', 'stores with space to let'],
  'gj.a.homes': ['市场营销 › 房源。', 'Marketing › Homes.'],
  'gj.d.meet_spot': ['让附近的人约在店门口交接二手东西，店铺不参与买卖。', 'Let neighbours meet at the store’s door to hand over second-hand goods. The store takes no part in the sale.'],
  'gj.u.meet_spot': ['愿意让人来店门口交易的', 'stores happy to be a meeting place'],
  'gj.a.meet_spot': ['店铺出现在附近二手交易的见面点里。要先在配送地图上定好店铺位置。', 'The store shows up as a place to meet for second-hand deals nearby. Its place must be set on the delivery map first.'],
  // 4.7 store and connections
  'gj.d.decor': ['换店铺页的样式，上传宣传图和视频。', 'Change how the store page looks and add promo pictures and videos.'],
  'gj.u.decor': ['想让店铺页更好看的', 'stores wanting a nicer page'],
  'gj.a.decor': ['左侧多“店铺装修”一组：宣传物料、模板。', 'A “Store design” group in the menu: Promo media and Templates.'],
  'gj.d.site_link': ['用自己的域名打开店铺页，看搜索引擎收录。本店链接和二维码不用打开也有。', 'Open the store page on your own domain and see how search engines list it. The store’s link and QR code are there without it.'],
  'gj.u.site_link': ['有自己网站、域名的', 'stores with their own website or domain'],
  'gj.a.site_link': ['店铺链接页多“用自己的域名”和“搜索引擎”。', '“Own domain” and “Search engines” on the store link page.'],
  'gj.d.brands': ['一个厨房做几个外卖牌子，各有品牌代码、商品和价钱。', 'Run several delivery brands from one kitchen, each with its own code, items and prices.'],
  'gj.u.brands': ['一个厨房做几个牌子的', 'kitchens running several brands'],
  'gj.a.brands': ['左侧多“品牌”一页。', 'A “Brands” page in the menu.'],
  'gj.d.assistant': ['AI 先接待顾客消息，问清楚需求再交给店员。', 'AI answers customers’ messages first and hands clear requests to staff.'],
  'gj.u.assistant': ['消息多、回不过来的', 'stores with more messages than they can answer'],
  'gj.a.assistant': ['消息 › 消息助手。', 'Messages › Message assistant.'],
  'gj.d.open_api': ['用密钥和 Webhook 接自己的收银、ERP。', 'Connect your own POS or ERP with API keys and webhooks.'],
  'gj.u.open_api': ['要接自己系统的', 'stores connecting their own systems'],
  'gj.a.open_api': ['设置 › 开放接口。', 'Settings › Open API.'],
})


// the features whose card says what staff see (gj.w.*)
export const STAFF_LINE: Record<string, true> = { kitchen_plus: true, handoff_check: true, rider_chat: true, training: true, checklists: true, rota: true,
  attendance: true, stock: true }

// 先做这几步: the helper's how-tos (internal/help/catalog/merchant.json), which
// take the owner there and light up the button (§6)
// (space-separated: a list of two would look like a [zh, en] text to scripts/i18n.mjs)
const STEPS: Record<string, string> = {
  queue: 'm.h.queue_settings m.h.queue_screen', kitchen_plus: 'm.h.station_add m.h.station',
  stock: 'm.h.stock_new m.h.recipe m.h.stock_opening', training: 'm.h.manual_new', checklists: 'm.h.checklist_new',
  rota: 'm.h.rota', hiring: 'm.h.job_new', roles: 'm.h.roles', groups: 'm.h.group_new', posts: 'm.h.post_new',
  brands: 'm.h.brand_add', decor: 'm.h.banner m.h.store_look',
}
export const FEATURE_STEPS: Record<string, string[]> = Object.fromEntries(Object.entries(STEPS).map(([k, v]) => [k, v.split(' ')]))

type Go = { path: string; hash?: string }
// 去设置: where a feature that is on is set up
export const FEATURE_GO: Record<string, Go> = {
  platform: { path: '/merchant/settings', hash: '#set-platforms' }, queue: { path: '/merchant/queue' },
  kitchen_plus: { path: '/merchant/settings', hash: '#set-stations' }, voids_log: { path: '/merchant/voids' }, stats: { path: '/merchant/stats' },
  dispatch: { path: '/merchant/dispatch' }, rider_chat: { path: '/merchant/rider-chats' }, delivery_stats: { path: '/merchant/addresses' },
  riders: { path: '/merchant/riders' }, training: { path: '/merchant/training' }, checklists: { path: '/merchant/checklists' },
  rota: { path: '/merchant/rota' }, hiring: { path: '/merchant/hiring' }, attendance: { path: '/merchant/staff/attendance' },
  roles: { path: '/merchant/staff/roles' }, stock: { path: '/merchant/stock' }, members: { path: '/merchant/members' },
  card_sends: { path: '/merchant/card-sends' }, groups: { path: '/merchant/groups' }, posts: { path: '/merchant/posts' },
  meetups: { path: '/merchant/meetups' }, yp: { path: '/merchant/yp' }, homes: { path: '/merchant/homes' },
  decor: { path: '/merchant/templates' }, site_link: { path: '/merchant/site-link' }, brands: { path: '/merchant/brands' },
  assistant: { path: '/merchant/assistant' }, open_api: { path: '/merchant/open-api' },
}
// 去处理: where what keeps a feature on is finished
export const BLOCK_GO: Record<string, Go> = {
  platform_orders: { path: '/merchant/orders' }, queue_waiting: { path: '/merchant/queue' },
  stations_active: { path: '/merchant/settings', hash: '#set-stations' }, exams_running: { path: '/merchant/training' },
  roles_changed: { path: '/merchant/staff/roles' }, stock_counts: { path: '/merchant/stock/count' },
  stock_transfers: { path: '/merchant/stock/transfer' }, card_sends: { path: '/merchant/card-sends' },
  groups_active: { path: '/merchant/groups' }, meetups_going: { path: '/merchant/meetups' }, homes_listed: { path: '/merchant/homes' },
  domains: { path: '/merchant/site-link' }, brands_active: { path: '/merchant/brands' }, keys_live: { path: '/merchant/open-api' },
}

export interface Block { kind: string; count: number; items: string[]; notice?: boolean }
export function blockText(b: Block): string {
  const items = b.kind === 'roles_changed' ? b.items.map(r => t('role.' + r)) : b.items
  return t('gj.b.' + b.kind, { n: b.count, items: items.join('、') + (b.count > items.length ? '…' : '') })
}
