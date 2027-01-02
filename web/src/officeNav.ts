// What the frame of the back office (views/StaffLayout.vue) says: the names in
// its menu and the menu's red numbers. The frame is on every page of the back
// office, so it brings no page's words with it; a page's own words stay in
// that page's file (stock.ts, hiring.ts …), and one that also uses a name of
// the menu has it from here. A head office's frame, the platform's and the
// workbench use some of the same names.
//
// Before, the frame imported 41 files for these words and brought the whole
// text of stock, hiring, posts … to every page: 577 KB, now under 200
// (docs/MERCHANT_PERF_DESIGN.md SD4). tests/officenav.test.mjs keeps it so.
import { ref } from 'vue'
import { extend, t } from './i18n'

// the menu's numbers (GET badges): comments under the store's posts, events
// held here, entries of the directory people said are wrong, applications
export const postsNew = ref(0), meetupsHereNew = ref(0), ypFlagged = ref(0), hireNew = ref(0)
// and homes: conversations not read, homes that end in three days, homes
// waiting for the platform
export const homesBadge = ref({ unread: 0, ending: 0, pending: 0 })

export const intentName = (k: string) => k ? t('ast.i.' + k) : ''

extend({
  // refusals that pages of several kinds get: the head office keeps it, a good sold by its recipe
  'ls.e.HQ_STOCK': ['这件商品的用料由总部定：门店只能填有几份；总部配方在本店扣库存时，不能自己限量', 'HQ sets what this good takes from stock: the store only says how many it has, and cannot limit it while HQ’s recipe is taken here'],
  'ls.e.HQ_TEMPLATE': ['这个模板来自总部，只有总部能改，也不能套在本店自己的商品上', 'This template comes from the head office: only it changes it, and the store’s own goods cannot use it'],
  'kc.err.STOCK_LIMIT_RECIPE': ['这个商品按配方扣库存，在商品的“用料”里改', 'This item takes stock by recipe; change it under its stock settings'],
  // a parcel store's posts for its people (员工, 考勤, the workbench)
  'jy.post.warehouse': ['仓库', 'Warehouse'],
  'jy.post.pickup_point': ['自提点', 'Pickup point'],
  'jy.posts': ['集运岗位', 'Parcel posts'],
  'jy.posts_hint': ['仓库：入库、打包、扫箱进批次；自提点：到货扫描、取件核销。只开岗位不开角色也能用这几页。', 'Warehouse: intake, packing, loading batches. Pickup point: arrivals and handing over. A post alone opens these pages.'],
  // the staff's own on a computer, whose store it is, signing in and out
  'dk.desk.mine': ['我的清单', 'My checklist'],
  'dk.desk.hint': ['发给你的清单在这里做；要拍照的项用手机扫码拍。', 'Do your checklists here; items with photos are taken on your phone by scanning the code.'],
  'rq.desk.mine': ['我的申请', 'My requests'],
  'rq.desk.hint': ['你自己的请假、补卡和其他申请；经理的申请由店主批。', 'Your own leave, missed clockings and other requests; a manager\'s go to the owner.'],
  'ls.back': ['返回总部', 'Back to HQ'], 'ls.from_hq': ['从总部进入', 'from HQ'], 'lg.switch': ['切换身份', 'Switch identity'], 'ap.my': ['授权码', 'Approval code'],
  'ap.not_set': ['未设置', 'Not set'], 'ts.menu': ['两步验证', 'Two-step sign-in'], 'ts.suggest': ['建议开启', 'Recommended'],
  // 点单, 订单
  'qu.nav': ['排队叫号', 'Queue'], 'bl.state': ['状态', 'Status'], 'bl.f.all': ['全部订单', 'All orders'], 'kp.nav': ['烹饪进度', 'Cooking progress'], 'vd.log.title': ['退货记录', 'Voids'],
  'qu.held': ['留给 {no}', 'Held for {no}'],
  // 服务订单
  'bk.dk.title': ['排钟板', 'Service board'], 'vn.nav': ['场地状态', 'Tables'], 'hv.d.nav': ['上门行程', 'Home visits'], 'cl.d.nav': ['课表', 'Timetable'],
  'bk.cal.nav': ['预约日历', 'Booking calendar'], 'bk.sch.nav': ['排班', 'Schedule'],
  // 集运
  'jy.n.claims': ['理赔', 'Claims'], 'jy.n.desk': ['入库台', 'Intake desk'], 'jy.n.pack': ['打包台', 'Packing'], 'jy.n.orders': ['集运单', 'Shipments'],
  'jy.n.batches': ['出货批次', 'Batches'], 'jy.n.arrivals': ['到货和取件', 'Arrivals and pickup'], 'jy.n.unknown': ['无主包裹', 'Unclaimed parcels'],
  'jy.n.settings': ['集运设置', 'Parcel settings'],
  // 消息
  'grpd.nav': ['客户群', 'Groups'], 'rcd.nav': ['骑手会话', 'Rider chats'], 'ast.nav': ['消息助手', 'Message assistant'],
  'ch.new_msg': ['有新的顾客消息', 'New message from a customer'], 'ch.new_msg_go': ['去查看', 'Open'],
  'ast.toast': ['新的顾客需求：{kind}', 'New customer request: {kind}'], 'ast.toast_urgent': ['紧急顾客需求：{kind}', 'Urgent customer request: {kind}'],
  // what a customer asks the assistant, for the notice of a new request (intentName)
  'ast.i.order_status': ['订单进度', 'Order status'], 'ast.i.aftersale': ['售后', 'After-sales'], 'ast.i.change_order': ['改单', 'Change an order'],
  'ast.i.product': ['商品咨询', 'Products'], 'ast.i.booking': ['预订和大单', 'Bookings and large orders'], 'ast.i.invoice': ['发票', 'Invoices'],
  'ast.i.store_info': ['门店信息', 'Store information'], 'ast.i.other': ['其他', 'Other'],
  // 库存 (docs/INVENTORY_DESIGN.md)
  'kc.nav': ['库存', 'Stock'], 'kc.n.home': ['库存总览', 'Stock overview'], 'kc.n.receive': ['收货入库', 'Goods in'], 'kc.n.count': ['盘点', 'Counts'],
  'kc.n.waste': ['损耗', 'Waste'], 'kc.n.templates': ['模板', 'Templates'], 'kc.n.moves': ['库存流水', 'Stock moves'],
  'kc.n.settings': ['库存设置', 'Stock settings'], 'kc.n.buy': ['进货', 'Buying'], 'kc.n.make': ['加工', 'Prep batches'], 'kc.n.report': ['报表', 'Reports'],
  // 市场营销
  'mk.nav': ['市场营销', 'Marketing'], 'mk.campaigns': ['营销活动', 'Campaigns'], 'sv.desk': ['会员充值', 'Top up'], 'pk.title': ['次卡 / 课包', 'Session cards'],
  'gr.nav': ['拼单', 'Group orders'], 'sd.nav': ['发送记录', 'Sent'], 'ps.nav': ['店铺动态', 'Store posts'], 'hz.sm.nav': ['活动召集', 'Events'],
  'yp.sm.nav': ['黄页', 'Directory'], 'tg.nav': ['竞价推广', 'Sponsored listings'], 'tj.nav': ['店铺统计', 'Store statistics'],
  // 财务, 配送管理
  'bl.nav': ['账单', 'Bills'], 'rc.nav': ['对账', 'Reconciliation'], 'pc.title': ['业绩提成', 'Commission'], 'sc.p.title': ['店铺余额', 'Store balances'],
  'fw.nav': ['平台服务费', 'Platform service fee'], 'dsp.nav': ['配送调度', 'Dispatch'],
  // 员工, 设置
  'hr.nav': ['招聘', 'Hiring'], 'trn.nav': ['培训手册', 'Training'], 'dk.nav': ['每日清单', 'Daily checklists'], 'ro.nav': ['排班', 'Rota'],
  'rq.nav': ['申请审批', 'Requests'], 'br.nav': ['品牌', 'Brands'], 'oa.nav': ['开放接口', 'Open API'],
  // a real estate agent's slim menu (docs/HOMES_DESIGN.md FY52, FY55): 房源 → 推广 and the helper's names (docs/LISTING_ADS_DESIGN.md §9.3)
  'fy.sm.guide': ['开店引导', 'Getting started'], 'fy.sm.nav': ['房源', 'Homes'], 'fy.sm.nav_list': ['房源列表', 'All homes'],
  'fy.sm.nav_talks': ['房源会话', 'Conversations'], 'fy.sm.nav_stats': ['数据', 'Numbers'], 'fy.sm.profile': ['店铺资料', 'Business details'],
  'fy.sm.bar': ['房产中介门店：不进商城、不卖东西，房源在广场的“房屋”频道里。', 'Real estate store: not in the marketplace and sells nothing; your homes are in the plaza\'s Homes channel.'],
  'tg.ch.nav_homes': ['推广房源', 'Promote homes'], 'tg.ch.nav_yp': ['推广黄页', 'Promote the directory entry'], 'tg.ch.nav_jobs': ['推广招聘', 'Promote jobs'],
})

// The names of the 进阶功能 and the lines the menu, a page of one that is off,
// the helper and the opening guide say (docs/MERCHANT_FEATURES_DESIGN.md §5,
// GJ8, GJ13, GJ14): gj.*. The rest of the features page's texts are in
// views/features/featureStrings.ts.
extend({
  'gj.nav': ['进阶功能', 'Advanced features'],
  'gj.new': ['新', 'New'],
  'gj.page_off': ['「{name}」是进阶功能，还没打开。', '“{name}” is an advanced feature and isn’t on yet.'],
  'gj.page_open': ['去进阶功能打开', 'Turn it on in Advanced features'],
  'gj.page_kept': ['「{name}」没打开：这一页留着，已有的钱照常能查、能退；要开始新的先打开。', '“{name}” is off: this page stays so the money already there can be looked at and paid back. Turn it on to start anything new.'],
  'gj.page_ask': ['请店主在 进阶功能 里打开。', 'Ask the owner to turn it on in Advanced features.'],
  'gj.moved': ['在进阶功能里开关', 'Switched in Advanced features'],
  'gj.is_on': ['已打开', 'on'], 'gj.is_off': ['没打开', 'off'],
  // 厨房 off: the order page makes and packs (§22)
  'gj.k.made': ['做好了', 'Mark ready'],
  'gj.k.after_made': ['点“做好了”以后才能派骑手', 'A rider can be assigned once it is marked ready'],
  // 堂食下单 off: guests order by the table's code, the tables page opens and checks out (§22.2)
  'gj.o.scan': ['顾客扫桌上的二维码自己点单', 'Guests order by scanning the code on the table'],
  'gj.o.desk': ['开台和结账', 'Open tables and check out'],
  'gj.o.open': ['开台', 'Open the table'],
  'gj.o.go_desk': ['开台和结账', 'Open tables and check out'],
  'gj.r.no_rider': ['还没交给跑腿，不能完成。先点“叫跑腿”，跑腿来了再交给他。', 'Not with a courier yet. Choose “Courier” first, then hand it over when they come.'],
  // the opening guide (GJ14)
  'gj.guide.look': ['看看进阶功能', 'Look at the advanced features'],
  'gj.guide.on': ['打开并去设置', 'Turn on and set up'],
  'gj.guide.look_w': ['库存、配送调度、培训手册……都在这里，按需要打开。已打开 {n}/{m}。', 'Stock, dispatch, training and more are here, to turn on when you need them. {n} of {m} on.'],
  'gj.guide.later': ['生意稳定后，可以在进阶功能里打开配送调度、库存、培训手册……', 'Once business is steady, you can turn on dispatch, stock, training and more in Advanced features.'],
  'gj.f.platform': ['外卖平台录单', 'Delivery app orders'],
  'gj.f.queue': ['排队叫号', 'Queue'],
  'gj.f.dine_orders': ['堂食下单', 'Dine-in order'],
  'gj.f.scan_orders': ['扫码下单', 'Scan to order'],
  'gj.f.delivery_orders': ['外卖下单', 'Delivery order'],
  'gj.f.online_orders': ['客户端下单', 'Online orders'],
  'gj.f.kitchen': ['厨房', 'Kitchen'],
  'gj.f.own_riders': ['配送（自己的骑手）', 'Own riders'],
  'gj.f.staff': ['员工', 'Staff'],
  'gj.f.kitchen_plus': ['后厨分工', 'Kitchen stations'],
  'gj.f.scheduled': ['预约单', 'Orders for later'],
  'gj.f.baskets': ['分购物篮下单', 'Order in baskets'],
  'gj.f.voids_log': ['退货记录', 'Voids'],
  'gj.f.stats': ['店铺统计', 'Store statistics'],
  'gj.f.dispatch': ['配送调度', 'Dispatch'],
  'gj.f.handoff_check': ['骑手核对订单后 3 位', 'Riders check the last 3 digits'],
  'gj.f.rider_chat': ['顾客联系骑手', 'Customers contact riders'],
  'gj.f.delivery_stats': ['送餐地址统计', 'Delivery address stats'],
  'gj.f.riders': ['骑手位置', 'Rider whereabouts'],
  'gj.f.training': ['培训手册和考试', 'Training and exams'],
  'gj.f.checklists': ['每日清单', 'Daily checklists'],
  'gj.f.rota': ['员工排班', 'Staff rota'],
  'gj.f.hiring': ['招聘', 'Hiring'],
  'gj.f.attendance': ['考勤和工作汇总', 'Attendance and work reports'],
  'gj.f.roles': ['角色权限', 'Role permissions'],
  'gj.f.stock': ['库存', 'Stock'],
  'gj.f.members': ['会员管理', 'Members'],
  'gj.f.promos': ['优惠活动和券', 'Offers and coupons'],
  'gj.f.item_promos': ['商品营销', 'Item marketing'],
  'gj.f.card_sends': ['定向发送', 'Targeted sends'],
  'gj.f.groups': ['粉丝群', 'Fan groups'],
  'gj.f.group_runs': ['拼单', 'Group orders'],
  'gj.f.pay_ask': ['让 TA 帮忙付款', 'Ask a friend to pay'],
  'gj.f.stored': ['充值送（储值）', 'Top-up offers (stored value)'],
  'gj.f.packs': ['次卡 / 课包', 'Session cards'],
  'gj.f.store_credit': ['退款和找零存店铺余额', 'Refunds and change as store balance'],
  'gj.f.tg': ['竞价推广', 'Sponsored listings'],
  'gj.f.requests': ['申请审批和奖惩', 'Requests and discipline'],
  'gj.f.work_shifts': ['班次和交班点钞', 'Shifts and handover counts'],
  'gj.f.commission': ['业绩提成', 'Commission'],
  'gj.f.posts': ['店铺动态', 'Store posts'],
  'gj.f.meetups': ['活动召集', 'Events'],
  'gj.f.yp': ['黄页', 'Directory'],
  'gj.f.homes': ['房源', 'Homes'],
  'gj.f.meet_spot': ['二手见面点', 'Second-hand meeting spot'],
  'gj.f.decor': ['店铺装修', 'Store design'],
  'gj.f.site_link': ['自己的域名和搜索引擎', 'Own domain and search engines'],
  'gj.f.brands': ['多品牌', 'Several brands'],
  'gj.f.assistant': ['消息助手', 'Message assistant'],
  'gj.f.open_api': ['商家 API（开放接口）', 'Merchant API (Open API)'],
})

export const featureName = (key: string) => t('gj.f.' + key)
