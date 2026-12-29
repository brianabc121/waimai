// The head office of a chain (docs/CHAIN_DESIGN.md §5, §6, §11, §12): its
// texts ([zh, en]; the other languages are in locales/), what its pages read,
// and small helpers they share.
import { ApiError } from './api'
import { extend, has, t } from './i18n'

extend({
  'ls.hq': ['总部', 'HQ'],
  'ls.n_stores': ['{n} 家门店', '{n} stores'],
  'ls.role.boss': ['老板', 'Boss'],
  'ls.role.admin': ['总部管理员', 'HQ admin'],
  'ls.role.area': ['区域经理', 'Area manager'],
  'ls.role.finance': ['财务', 'Finance'],
  'ls.enter': ['进入门店', 'Go to a store'],
  'ls.enter_hint': ['进去是“{role}”身份，侧栏顶上点“返回总部”回来，不用再输密码', 'You go in as “{role}”; “Back to HQ” at the top of the menu brings you back, no password needed'],
  'ls.back': ['返回总部', 'Back to HQ'],
  'ls.from_hq': ['从总部进入', 'from HQ'],
  'ls.nav.home': ['首页', 'Home'],
  'ls.nav.stores': ['门店', 'Stores'],
  'ls.nav.staff': ['员工', 'Staff'],
  'ls.nav.roles': ['总部角色', 'HQ roles'],
  // home (§12.1)
  'ls.h.title': ['总部首页', 'HQ home'],
  'ls.h.sub': ['{day} · 截至 {time} · {n} 家门店', '{day} · as of {time} · {n} stores'],
  'ls.h.cur_note': ['几种币种分开算，不换算', 'Each currency on its own, not converted'],
  'ls.p.today': ['今天', 'Today'],
  'ls.p.yesterday': ['昨天', 'Yesterday'],
  'ls.p.week': ['本周', 'This week'],
  'ls.p.month': ['本月', 'This month'],
  'ls.h.all_stores': ['全部门店', 'All stores'],
  'ls.k.sales': ['营业额 · {n} 家店', 'Takings · {n} stores'],
  'ls.k.orders': ['单数', 'Orders'],
  'ls.k.avg': ['客单价', 'Average order'],
  'ls.k.refunds': ['退款', 'Refunds'],
  'ls.k.doing': ['在做的单', 'Orders in progress'],
  'ls.k.timeouts': ['接单超时 {n}', '{n} not accepted in time'],
  'ls.k.vs': ['比上周同期 {pct}', '{pct} on last week so far'],
  'ls.k.vs_month': ['比上月同期 {pct}', '{pct} on last month so far'],
  'ls.k.vs_none': ['上一期同期没有营业额', 'Nothing taken in the same stretch before'],
  'ls.k.refund_n': ['{n} 笔', '{n} refund(s)'],
  'ls.k.avg_of': ['{n} 单 · 客单价 {avg}', '{n} orders · average {avg}'],
  'ls.rank.title': ['门店排行', 'Stores'],
  'ls.rank.hint': ['按营业额 · 点一行进那家店', 'By takings · click a row to open the store'],
  'ls.c.store': ['门店', 'Store'],
  'ls.c.sales': ['营业额', 'Takings'],
  'ls.c.change': ['比上周', 'vs last week'],
  'ls.c.change_month': ['比上月', 'vs last month'],
  'ls.c.orders': ['单数', 'Orders'],
  'ls.c.avg': ['客单价', 'Average'],
  'ls.c.doing': ['在做', 'In progress'],
  'ls.c.timeout': ['超时', 'Timed out'],
  'ls.c.bad': ['差评', 'Poor reviews'],
  'ls.c.status': ['状态', 'Status'],
  'ls.c.total': ['{cur} {n} 家店合计', '{cur} total of {n} stores'],
  'ls.st.open': ['营业中', 'Open'],
  'ls.st.paused': ['暂停 {time}', 'Paused {time}'],
  'ls.st.paused0': ['暂停', 'Paused'],
  'ls.st.preparing': ['筹备中', 'Getting ready'],
  'ls.st.suspended': ['平台停用', 'Suspended by the platform'],
  'ls.hours.title': ['每小时单量', 'Orders by the hour'],
  'ls.hours.hint': ['几家店叠在一起', 'The stores stacked'],
  'ls.todo.title': ['要处理的', 'To look at'],
  'ls.todo.mine': ['只列你管的店', 'Your stores only'],
  'ls.todo.none': ['现在没有要处理的事', 'Nothing to look at now'],
  'ls.todo.paused': ['{store} 暂停营业 {time}', '{store} paused for {time}'],
  'ls.todo.drop': ['{store} 营业额比上周同期跌 {n}%', '{store} takings {n}% below last week so far'],
  'ls.todo.voids': ['{store} 今天退货 {n} 单', '{store}: goods taken off {n} orders today'],
  'ls.todo.checklist': ['{store} 每日清单逾期 {n} 项', '{store}: {n} checklist item(s) late'],
  'ls.todo.requests': ['{store} 待批的申请 {n} 张', '{store}: {n} request(s) waiting'],
  'ls.todo.stock': ['{store} 库存不够 {n} 种：{names}', '{store}: {n} item(s) running low: {names}'],
  'ls.todo.transfer_loss': ['{store} 发出的调拨单有 {n} 张少收、它不认，等总部定算谁的', '{store}: {n} transfer(s) it sent came short and it does not agree; the head office says who bears it'],
  'ls.todo.go': ['进门店看', 'Open the store'],
  'ls.dur': ['{h} 小时 {m} 分', '{h} h {m} min'],
  'ls.dur_m': ['{m} 分钟', '{m} min'],
  // stores and groups (§6.1, §6.2)
  'ls.s.title': ['门店', 'Stores'],
  'ls.s.sub': ['{n} 家门店 · 门店组定区域经理管哪些店', '{n} stores · store groups decide which stores an area manager runs'],
  'ls.s.search': ['搜门店', 'Search stores'],
  'ls.s.all': ['全部', 'All'],
  'ls.s.c.groups': ['门店组', 'Groups'],
  'ls.s.c.brands': ['开通的品牌', 'Brands'],
  'ls.s.c.leader': ['店主 / 店长', 'Owner / manager'],
  'ls.s.c.today': ['今天营业额', 'Takings today'],
  'ls.s.enter': ['进入', 'Open'],
  'ls.s.no_leader': ['还没有店长', 'No manager yet'],
  'ls.s.empty': ['没有找到门店', 'No store found'],
  'ls.g.title': ['门店组', 'Store groups'],
  'ls.g.hint': ['一家店可以在几个组里，比如同时在“马尼拉区”和“机场店”。', 'A store can be in several groups, say “Manila” and “Airport” at once.'],
  'ls.g.new': ['新建门店组', 'New group'],
  'ls.g.edit': ['改门店组', 'Edit group'],
  'ls.g.name': ['组名', 'Name'],
  'ls.g.kind': ['按什么分', 'Grouped by'],
  'ls.g.kind.area': ['区域', 'Area'],
  'ls.g.kind.type': ['类型', 'Kind'],
  'ls.g.stores': ['选门店', 'Stores'],
  'ls.g.areas': ['区域经理 {names}', 'Area manager {names}'],
  'ls.g.del': ['删除', 'Delete'],
  'ls.g.del_q': ['删除门店组“{name}”？门店不受影响。', 'Delete the group “{name}”? The stores stay as they are.'],
  'ls.g.empty': ['还没有门店组', 'No groups yet'],
  'ls.g.n': ['{n} 家', '{n} stores'],
  // roles (§5.1, §11.2)
  'ls.r.sub': ['老板定谁在总部做什么。区域经理在组里每家店相当于“经理”，权限照那家店的经理权限表。', 'The boss decides who does what at HQ. An area manager is a manager in each store of their groups, with that store’s manager permissions.'],
  'ls.r.add': ['加入', 'Add'],
  'ls.r.who': ['人', 'Person'],
  'ls.r.reach': ['管哪些店', 'Stores'],
  'ls.r.can': ['能做什么', 'May'],
  'ls.r.d.boss': ['全部，包括开关店、总部角色', 'Everything, opening and closing stores and HQ roles too'],
  'ls.r.d.area': ['在组里每家店相当于经理；首页只看自己的店；可以把人加到组里别的店', 'A manager in each store of the groups; sees those stores only; may add people to another store of the groups'],
  'ls.r.d.finance': ['只看：总部首页、对账、账单', 'Looks only: HQ home, reconciliation, bills'],
  'ls.r.all': ['全部 {n} 家', 'All {n}'],
  'ls.r.groups': ['{names}（{n} 家）', '{names} ({n})'],
  'ls.r.pick': ['选人', 'Person'],
  'ls.r.pick_hint': ['从各家门店的人里选', 'Choose from the people of the stores'],
  'ls.r.or_new': ['或者新建一个账号（不在门店的人，比如财务）', 'Or open an account (someone at no store, finance say)'],
  'ls.r.username': ['登录名', 'Sign-in name'],
  'ls.r.password': ['密码', 'Password'],
  'ls.r.name': ['姓名', 'Name'],
  'ls.r.phone': ['电话', 'Phone'],
  'ls.r.role_pick': ['总部角色', 'HQ role'],
  'ls.r.area_groups': ['管哪些门店组', 'Groups they run'],
  'ls.r.finance_groups': ['只看这几个组（不选 = 全部门店）', 'Only these groups (none = every store)'],
  'ls.r.perms_pick': ['能做什么', 'What they may do'],
  'ls.r.remove': ['取消总部角色', 'Remove HQ role'],
  'ls.r.remove_q': ['取消 {name} 的总部角色？在门店原来的角色会恢复。', 'Remove {name}’s HQ role? Their own role at the stores comes back.'],
  'ls.r.you': ['你', 'you'],
  'ls.r.no_groups': ['先在“门店”页建门店组', 'Make a store group on “Stores” first'],
  'ls.r.where': ['现在在 {where}', 'Now at {where}'],
  'ls.r.nowhere': ['不在门店', 'At no store'],
  'ls.r.search': ['名字、登录名、电话', 'Name, sign-in, phone'],
  'ls.perm.hq.stores': ['门店和门店组', 'Stores and groups'],
  'ls.perm.hq.open': ['开分店、关店', 'Open and close stores'],
  'ls.perm.hq.items': ['商品库、价格方案、下发', 'Goods, price plans, handing down'],
  'ls.perm.hq.brands': ['品牌、分店、会员', 'Brands, outlets, members'],
  'ls.perm.hq.staff': ['人员（加到别的店）', 'People (add to another store)'],
  'ls.perm.hq.perms': ['门店权限表', 'Store role permissions'],
  'ls.perm.hq.finance': ['对账、账单', 'Reconciliation, bills'],
  'ls.perm.hq.wallet': ['钱包（全连锁通用还是各店分开）', 'Wallet (shared by the chain or one per store)'],
  'ls.perm.hq.settings': ['下发设置（税、服务费、接单、付款方式等）', 'Store settings handed down (tax, service charge, orders, payment…)'],
  'ls.perm.hq.promos': ['活动、优惠券和储值方案', 'Promotions, coupons and top-up offers'],
  'ls.admin_viewing': ['平台只读查看总部：可以看这个商户的总部，但不能替商家操作。', 'Platform view, read-only: you can look at this head office but not act for the merchant.'],
  // the store's staff page (§11)
  'ls.via.tag': ['总部', 'HQ'],
  'ls.via.hint': ['这个角色是总部给的，要在总部改', 'This role comes from HQ: change it there'],
  // opening a store (§6.3, mockup 03)
  'ls.o.open': ['开分店', 'Open a store'],
  'ls.o.step1': ['基本信息', 'Details'],
  'ls.o.step2': ['复制什么', 'What to copy'],
  'ls.o.step3': ['人', 'People'],
  'ls.o.name': ['门店名', 'Store name'],
  'ls.o.name_ph': ['比如 Alabang 店', 'Alabang, say'],
  'ls.o.place': ['门店在哪', 'Where it is'],
  'ls.o.place_pick': ['在地图上选', 'Pick it on the map'],
  'ls.o.place_change': ['改', 'Change'],
  'ls.o.unit': ['门牌、楼层（选填）', 'Unit, floor (optional)'],
  'ls.o.where': ['币种 {cur} · 时区 {tz}（跟着地址定）', 'Money {cur} · time zone {tz} (from the address)'],
  'ls.o.country': ['国家', 'Country'],
  'ls.o.city': ['城市', 'City'],
  'ls.o.address': ['地址', 'Address'],
  'ls.o.phone': ['门店电话（选填）', 'Store phone (optional)'],
  'ls.o.modes': ['经营方式', 'Ways of selling'],
  'ls.o.m.delivery': ['外卖', 'Delivery'],
  'ls.o.m.pickup': ['自取', 'Pickup'],
  'ls.o.m.dine_in': ['堂食', 'Dine-in'],
  'ls.o.m.visit': ['到店服务', 'At the store'],
  'ls.o.m.home': ['上门服务', 'At the customer’s'],
  'ls.o.m.parcel': ['集运', 'Parcels'],
  'ls.o.from': ['从哪家店复制', 'Copy from'],
  'ls.o.c.settings': ['店铺设置', 'Store settings'],
  'ls.o.c.settings_d': ['税 {tax}{incl}、服务费 {svc}、包装费 {pack}、接单设置、付款方式、营业时间 {open}–{close}', 'Tax {tax}{incl}, service {svc}, packaging {pack}, order taking, payment methods, hours {open}–{close}'],
  'ls.o.tax_in': [' 含税', ' included'],
  'ls.o.tax_out': [' 另加', ' added'],
  'ls.o.c.items': ['商品：复制 {name} 的商品', 'Goods: copy {name}’s goods'],
  'ls.o.c.items_d': ['{n} 件商品，连规格、单品改价、配方一起；复制过去就是新店自己的商品，以后各改各的', '{n} goods with their sizes, own prices and recipes; the copies are the new store’s own from then on'],
  'ls.o.c.templates': ['选项模板、口味和加料', 'Option templates'],
  'ls.o.c.templates_d': ['{n} 个模板（复制商品时一起带上）', '{n} templates (they come with the goods)'],
  'ls.o.c.perms': ['门店角色权限表', 'Role permissions'],
  'ls.o.c.perms_own': ['{name} 改过的那张', '{name}’s own table'],
  'ls.o.c.perms_hq': ['用总部下发的那张（门店权限表）', 'The one HQ sends down (store permissions)'],
  'ls.o.c.perms_def': ['默认那张', 'The default table'],
  'ls.o.c.tables': ['桌台图', 'Tables'],
  'ls.o.c.tables_d': ['{n} 张桌（新店格局不同时不要勾）', '{n} tables (leave it when the new store is laid out differently)'],
  'ls.o.nocopy': ['不复制：配送范围（地址不同，开店引导里自己画）、宣传物料、品牌、会员、订单、余额。员工在第 3 步选（一个人可以同时在两家店）。', 'Not copied: delivery areas (draw them in the opening guide), promotional media, brands, members, orders, balances. People are chosen in step 3 (one person can work at two stores).'],
  'ls.o.cur_off': ['新店用 {cur}，{name} 用 {from}：价格不能照搬，店铺设置、模板和商品不复制', 'The new store uses {cur}, {name} {from}: prices do not carry over, so settings, templates and goods are not copied'],
  'ls.o.prep_note': ['新店照样是“筹备中”，开店引导里已经复制好的步骤自动打勾，自己点“开始营业”才接单。', 'The new store starts “getting ready”; the opening guide ticks what was copied, and it takes orders once someone presses “Open for business”.'],
  'ls.o.groups': ['放进哪些门店组', 'Store groups'],
  'ls.o.manager': ['店长', 'Store manager'],
  'ls.o.mgr_pick': ['从已有的人里选', 'Someone of the stores'],
  'ls.o.mgr_new': ['新建账号', 'A new account'],
  'ls.o.mgr_none': ['先不定', 'Later'],
  'ls.o.people': ['带哪些人过去', 'Who comes along'],
  'ls.o.people_hint': ['他们在原来的店照旧，新店多一个身份；骑手和打包的岗位跟着过去', 'They stay at their stores and work here too; riders and packers keep their posts'],
  'ls.o.hq_note': ['老板、总部管理员和组里的区域经理自动在新店', 'The bosses, HQ admins and the groups’ area managers are at the new store already'],
  'ls.o.prev': ['上一步', 'Back'],
  'ls.o.next': ['下一步：{s}', 'Next: {s}'],
  'ls.o.create': ['开分店', 'Open the store'],
  'ls.o.done': ['{name} 开好了，现在是“筹备中”', '{name} is set up and getting ready'],
  'ls.o.done_d': ['复制了 {items} 件商品、{tpl} 个模板、{tables} 张桌，带过去 {people} 人', 'Copied {items} goods, {tpl} templates, {tables} tables; {people} people came along'],
  'ls.o.go': ['进新店看开店引导', 'Open the new store’s guide'],
  'ls.o.e.name': ['写上门店名', 'Enter the store’s name'],
  'ls.o.e.place': ['在地图上选门店在哪', 'Pick where the store is'],
  'ls.o.e.manual': ['选国家，写上城市和地址', 'Choose the country and enter the city and address'],
  'ls.o.e.modes': ['至少选一种经营方式', 'Choose at least one way of selling'],
  'ls.o.e.from': ['选一家店复制', 'Choose a store to copy from'],
  'ls.o.e.mgr': ['新账号要写登录名、密码（至少 8 位）和姓名', 'A new account needs a sign-in name, a password (8 or more) and a name'],
  'ls.o.e.mgr_pick': ['选一个人做店长', 'Choose the store manager'],
  'ls.o.limit': ['平台给的上限 {n} 家，已开 {m} 家', 'The platform allows {n} stores; {m} open'],
  // closing a store (§6.4)
  'ls.x.close': ['关店', 'Close'],
  'ls.x.title': ['关掉 {name}？', 'Close {name}?'],
  'ls.x.d': ['关店后不再接单、顾客端看不到，数据留着；店里的人在别的店的身份照旧。', 'A closed store takes no orders and customers no longer see it; its records stay, and its people keep their places at other stores.'],
  'ls.x.ok': ['没有没结清的，可以关', 'Nothing left open: it can close'],
  'ls.x.first': ['先在门店处理完这些再关：', 'Settle these at the store first:'],
  'ls.x.orders': ['没做完的订单 {n} 单', '{n} order(s) not finished'],
  'ls.x.credit': ['顾客在这家店的余额 {amt}', 'Customers hold {amt} at this store'],
  'ls.x.staff': ['员工往来没结清（借钱、报销、罚款、奖金）', 'Money with staff not settled (loans, expenses, fines, bonuses)'],
  'ls.x.supplier': ['欠供应商 {amt}', '{amt} owed to suppliers'],
  'ls.x.supplier_over': ['供应商那里还有店里多付的 {amt}', '{amt} paid ahead or too much is still with suppliers'],
  'ls.x.transfers': ['在途的调拨单 {n} 张：对方收货或撤回后再关', '{n} transfer(s) on the way: taken in or called back first'],
  'ls.x.loss_open': ['少收还没认的调拨单 {n} 张', '{n} transfer(s) came short and are not settled'],
  'ls.x.stock': ['店里还有库存 {n} 种，共 {amt}', '{n} stock item(s) still on the book, {amt}'],
  'ls.x.move_to': ['剩货全部调到', 'Send what is left to'],
  'ls.x.move': ['全部调走', 'Send it all'],
  'ls.x.move_pick': ['选门店', 'Choose a store'],
  'ls.x.move_confirm': ['把 {from} 能用的库存全部调到 {to}？会开调拨单，{to} 确认收货后才从 {from} 扣', 'Send all {from} has to use to {to}? Transfers are written; the goods leave {from} when {to} takes them in'],
  'ls.x.moved': ['已发出 {nos}，{store} 确认收货后就能关', '{nos} sent; the store can close once {store} takes them in'],
  'ls.x.move_none': ['没有能调去的门店（要同币种、开了库存）：在门店报损或盘点清零', 'No store to send it to (the same money, stock on): write it off or count it to zero at the store'],
  'ls.x.move_rest': ['调不走的（商品自带的库存等）在门店报损或盘点清零', 'What cannot be sent (a good’s own stock and such): write it off or count it to zero at the store'],
  'ls.x.confirm': ['确认关店', 'Close the store'],
  'ls.x.panel': ['关店', 'Closing'],
  'ls.x.panel_d': ['关店后不再接单、顾客端看不到，数据留着。关之前先列出没结清的：没做完的订单、顾客余额、员工往来、欠供应商、在途调拨和剩下的库存。', 'A closed store takes no orders and customers no longer see it; its records stay. What is still open comes first: unfinished orders, customer balances, money with staff, money owed to suppliers, transfers on the way and the stock left.'],
  'ls.x.closed_at': ['{date} 关', 'closed {date}'],
  'ls.x.none': ['还没有关过店', 'No store closed'],
  // the platform's rules for opening (§15, Q3)
  'ls.ru.title': ['开店规则', 'Opening rules'],
  'ls.ru.d': ['平台可以对某个商户关掉“自己开分店”或限定家数；默认不限。', 'The platform can stop a merchant opening stores itself or cap how many; no cap by default.'],
  'ls.ru.self': ['自己开分店', 'Opening stores yourselves'],
  'ls.ru.on': ['已开', 'On'],
  'ls.ru.off': ['平台关了，请联系平台开店', 'Off: the platform opens your stores'],
  'ls.ru.max': ['最多几家', 'At most'],
  'ls.ru.nolimit': ['不限', 'No limit'],
  'ls.ru.newstore': ['新分店的新店期', 'New-store period'],
  'ls.ru.newstore_d': ['跟着商户：商户过了新店期，新分店也不受限制', 'Follows the merchant: once it is past, new stores are too'],
  'ls.ru.watch': ['平台新店巡检', 'Platform new-store check'],
  'ls.ru.watch_d': ['照旧，每家新分店都巡', 'As before, every new store'],
  // errors
  'ls.e.SELF_OPEN_OFF': ['平台关掉了“自己开分店”，请联系平台开店', 'The platform opens this merchant’s stores: ask the platform'],
  'ls.e.MAX_STORES': ['门店数到了平台给的上限，请联系平台', 'You have as many stores as the platform allows: ask the platform'],
  'ls.e.COPY_CURRENCY': ['币种不同，店铺设置、模板和商品不能复制', 'Different money: settings, templates and goods cannot be copied'],
  'ls.e.PLACE_NEEDED': ['这个国家有好几个时区，要在地图上选好店址，才知道新店按哪个时区营业', 'This country has several time zones: pick the store on the map so the store keeps the right clock'],
  'ls.e.CLOSE_BLOCKED': ['还有没结清的，先在门店处理', 'Something is still open: settle it at the store first'],
  'ls.e.LAST_STORE': ['商户至少要留一家店', 'A merchant keeps at least one store'],
  'ls.e.MERCHANT_SUSPENDED': ['平台停用了这个商户', 'The platform has suspended this merchant'],
  'ls.e.LAST_BOSS': ['总部至少要有一个老板', 'HQ needs at least one boss'],
  'ls.e.HQ_AREA_GROUPS': ['区域经理至少要管一个门店组', 'An area manager needs at least one store group'],
  'ls.e.BOSS_ONLY': ['只有老板能做这件事', 'Only the boss can do this'],
  'ls.e.GROUP_IN_USE': ['有区域经理或财务只管这一个组，先给他们换个组（财务也可以改成看全部门店）', 'An area manager or finance is kept to this group alone: give them another one first (finance can be given every store)'],
  'ls.e.GROUP_HAS_RULES': ['这个门店组还有价格方案、只给它的商品、活动或券在用，删掉会改变这些门店的价格和优惠。先把它们改到别的范围再删', 'A price plan, goods, promotions or coupons are still set for this group, and deleting it would change those stores’ prices and offers. Move them elsewhere first'],
  'ls.e.GROUP_NAME_TAKEN': ['已经有同名的门店组', 'A group of that name exists already'],
  'ls.e.HQ_ROLE': ['这个人的角色是总部给的，要在总部改', 'This person’s role comes from HQ: change it there'],
  'ls.e.USERNAME_TAKEN': ['这个登录名已经有人用了', 'That sign-in name is taken'],
})

export function hqError(e: unknown): string {
  if (e instanceof ApiError) {
    const k = 'ls.e.' + e.code
    if (has(k)) return t(k)
  }
  return (e as Error).message
}

export interface HQBrand { id: number; name: string; code: string; color: string; is_main: boolean }
export interface HQLeader { user_id: number; name: string; role: string; via?: string }
export interface HQStore {
  id: number; name: string; slug: string; city: string; province: string; country: string; country_code: string
  currency: string; timezone: string; status: 'open' | 'paused' | 'preparing' | 'suspended'; paused_at: string | null; opened_at: string | null
  brands: HQBrand[]; groups: number[]; leaders: HQLeader[]; staff: number
}
export interface HQGroup { id: number; name: string; kind: 'area' | 'type'; position: number; branches: number[]; areas: string[] }
export interface HQMerchant { id: number; name: string; status: string; self_open: boolean; max_stores: number | null; stores: number }
export interface HQClosedStore { id: number; name: string; city: string; closed_at: string }
export interface HQStores { merchant: HQMerchant; stores: HQStore[]; groups: HQGroup[]; closed?: HQClosedStore[] }
export interface HQCopyFrom {
  branch_id: number; currency: string; tax_rate_bp: number; tax_inclusive: boolean; service_charge_bp: number; packaging_fee: number
  open_time: string; close_time: string; items: number; templates: number; tables: number; perms_own: boolean; hq_perms?: boolean
}
export interface HQOpened { branch_id: number; slug: string; currency: string; items: number; templates: number; tables: number; people: number }
// transfers on the way, loss_open of transfers whose loss is not settled, the stock left (movable of it can be sent to targets) (G2)
export interface HQCloseBlock {
  orders: number; credit: number; staff: boolean; supplier: number; supplier_over?: number; currency: string
  transfers?: number; loss_open?: number; stock_items?: number; stock_amount?: number; movable?: number
  targets?: { id: number; name: string }[]
}

export interface HQStoreDay {
  branch_id: number; name: string; city: string; currency: string; status: HQStore['status']; paused_at: string | null; groups: number[]
  from: string; to: string; sales: number; orders: number; avg: number; refunds: number; refund_count: number; change_bp: number | null
  in_progress: number; timeouts: number; bad_reviews: number; voids: number; hours?: number[]
}
export interface HQTotal {
  currency: string; stores: number; sales: number; orders: number; avg: number; refunds: number; refund_count: number
  change_bp: number | null; in_progress: number; timeouts: number; bad_reviews: number
}
export interface HQTodo { kind: 'paused' | 'drop' | 'voids' | 'checklist' | 'requests' | 'transfer_loss' | 'stock'; branch_id: number; store: string; n: number; minutes?: number; names?: string[]; warn: boolean }
export interface HQOverview { period: string; group: number; stores: HQStoreDay[]; totals: HQTotal[]; todos: HQTodo[]; groups: HQGroup[]; at: string }

export interface HQPerson { user_id: number; username: string; display_name: string; phone: string; active: boolean; role: string; group_ids: number[]; perms: string[]; stores: number }
export interface HQRoles { people: HQPerson[]; catalog: string[]; default: string[] }
export interface HQPlace { branch_id: number; branch_name: string; role: string; via: string }
export interface HQCandidate { user_id: number; display_name: string; username: string; phone: string; where: HQPlace[] }

// "1 小时 20 分"
export function duration(minutes: number): string {
  const h = Math.floor(minutes / 60), m = minutes % 60
  return h ? t('ls.dur', { h, m }) : t('ls.dur_m', { m })
}
// "+9%" / "−34%"
export function pct(bp: number | null): string {
  if (bp === null) return '—'
  const v = Math.round(bp / 100)
  return (v > 0 ? '+' : v < 0 ? '−' : '') + Math.abs(v) + '%'
}
// the first letter or two of a store, for its square mark
// the days of a period on the head office's clock (hqDays.ts)
export { hqSpan, type HQPeriod } from './hqDays'

export function mark(name: string): string {
  const s = name.replace(/店$/, '').trim()
  const latin = s.match(/^[A-Za-z0-9]+/)
  return latin ? latin[0].slice(0, 2).toUpperCase() : [...s][0] ?? '·'
}
const MARKS = ['#a63a1f', '#c2410c', '#a16207', '#0f766e', '#1d4ed8', '#7c3aed', '#be185d', '#4d7c0f']
export const markColor = (id: number) => MARKS[id % MARKS.length]
// the i-th colour of the marks, for the stores of one page (bars, legends):
// neighbours far apart, so two stores side by side tell apart
const APART = [0, 3, 4, 2, 5, 1, 6, 7]
export const markAt = (i: number) => MARKS[APART[i % APART.length]]
