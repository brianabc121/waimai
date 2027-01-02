// The head office's people, store role permissions and reconciliation
// (docs/CHAIN_DESIGN.md §11.1, §11.3, §12.3): texts ([zh, en]; the other
// languages are in locales/) and what the pages read.
import { extend } from './i18n'

extend({
  'ls.nav.people': ['人员', 'People'],
  'ls.nav.perms': ['门店权限表', 'Store permissions'],
  'ls.nav.finance': ['财务', 'Finance'],
  'ls.nav.recon': ['对账和账单', 'Takings and bills'],
  'ls.nav.reports': ['报表', 'Reports'],
  'ls.nav.sales': ['营业报表', 'Sales report'],
  'ls.nav.ops': ['各店共用', 'Shared by the stores'],
  'ls.nav.stock': ['库存', 'Stock'],
  'ls.nav.training': ['培训手册', 'Training'],
  'ls.nav.checklists': ['每日清单', 'Daily checklists'],
  'ls.nav.ops_hint': ['进 {store} 看全部门店', 'Opens in {store}, with every store'],
  // people (§11.1, mockup 12)
  'ls.pp.sub': ['全部门店 {n} 人 · 一个人一个账号，在每家店有自己的角色和岗位', '{n} people in every store · one account each, with a role and posts in each store'],
  'ls.pp.f.all': ['全部', 'All'],
  'ls.pp.f.multi': ['在几家店', 'In several stores'],
  'ls.pp.f.hq': ['总部角色', 'HQ roles'],
  'ls.pp.f.store': ['门店：全部', 'Store: all'],
  'ls.pp.search': ['名字、登录名、电话', 'Name, sign-in or number'],
  'ls.pp.col.who': ['人', 'Person'],
  'ls.pp.col.where': ['在哪几家店（后台角色 · 工作台岗位）', 'Stores (back office role · workbench posts)'],
  'ls.pp.col.hq': ['总部角色', 'HQ role'],
  'ls.pp.col.shifts': ['本月班次', 'Shifts this month'],
  'ls.pp.shifts_n': ['{n} 班', '{n}'],
  'ls.pp.all_n': ['全部 {n} 家 · {role}', 'All {n} stores · {role}'],
  'ls.pp.some_n': ['{n} 家 · {role}（总部给的）', '{n} stores · {role} (from HQ)'],
  'ls.pp.nowhere': ['不在门店', 'In no store'],
  'ls.pp.add': ['加到别的店', 'Add to a store'],
  'ls.pp.new': ['新建员工', 'New person'],
  'ls.pp.none': ['没有找到人', 'Nobody found'],
  'ls.pp.post.rider': ['骑手', 'Rider'],
  'ls.pp.post.packing': ['打包', 'Packing'],
  'ls.pp.post.station': ['后厨', 'Kitchen'],
  'ls.pp.post.warehouse': ['仓库', 'Warehouse'],
  'ls.pp.post.pickup_point': ['自提点', 'Pickup point'],
  'ls.pp.post.custom': ['门店岗位', 'Store post'],
  'ls.pp.d.now': ['现在在 {where}', 'Now at {where}'],
  'ls.pp.d.store': ['加到哪家店', 'Add to'],
  'ls.pp.d.pick_store': ['选一家店', 'Pick a store'],
  'ls.pp.d.role': ['后台角色', 'Back office role'],
  'ls.pp.d.role.manager': ['经理', 'Manager'],
  'ls.pp.d.role.cashier': ['接单员', 'Order taker'],
  'ls.pp.d.role.staff': ['只用员工工作台', 'Workbench only'],
  'ls.pp.d.manager_off': ['经理由老板、总部管理员加', 'Managers are added by the boss or an HQ admin'],
  'ls.pp.d.posts': ['工作台岗位', 'Workbench posts'],
  'ls.pp.d.posts_hint': ['后厨工位和门店自己起名的岗位到那家店的员工页再定', 'Kitchen stations and the store\'s own posts are set on that store\'s staff page'],
  'ls.pp.d.move': ['同时从 {store} 移走（调店）', 'Also take off {store} (move)'],
  'ls.pp.d.move_from': ['从哪家店移走', 'Take off'],
  'ls.pp.d.move_none': ['不移走，两家店都在', 'Keep both'],
  'ls.pp.d.move_hint': ['调店：那家店的员工往来要先结清；总部给的角色在“总部角色”里改', 'Moving: what the store and the person owe each other is settled first; roles from HQ change on “HQ roles”'],
  'ls.pp.d.info': ['不用新建账号。{name} 下次登录，“选择身份”里多一行“{store} · {role}”。两家店的班时间重叠会标红；假期额度按商户算，跟着人走。', 'No new account. Next time {name} signs in, “Choose identity” has “{store} · {role}”. Overlapping shifts in the two stores show in red; leave goes with the person.'],
  'ls.pp.d.who_can': ['谁能加：老板、总部管理员、管这两家店的区域经理。门店的店主、经理只能在本店新建人（和现在一样）。', 'Who may: the boss, HQ admins, the area manager of both stores. A store\'s owner and managers add people in their own store only, as now.'],
  'ls.pp.d.go': ['加到 {store}', 'Add to {store}'],
  'ls.pp.d.go_move': ['调到 {store}', 'Move to {store}'],
  'ls.pp.d.new_hint': ['在一家店新建账号；以后可以再加到别的店', 'A new account in one store; add it to others later'],
  'ls.pp.d.name': ['名字', 'Name'],
  'ls.pp.d.username': ['登录名', 'Sign-in name'],
  'ls.pp.d.password': ['密码（至少 8 位）', 'Password (8 or more)'],
  'ls.pp.d.phone': ['电话（可不填）', 'Phone (optional)'],
  'ls.pp.d.create': ['建好放进 {store}', 'Create in {store}'],
  'ls.pp.done': ['{name} 已加到 {store}', '{name} is now at {store}'],
  'ls.pp.moved': ['{name} 已调到 {store}', '{name} moved to {store}'],
  'ls.e.FEATURE_OFF': ['这家店没打开“员工”，先在它的进阶功能里打开', 'This store has Staff off: turn it on in its Advanced features first'],
  'ls.e.ALREADY_THERE': ['这个人已经在那家店了', 'This person is already at that store'],
  'ls.e.STAFF_UNSETTLED': ['这个人和老店的往来还没结清，先在老店结清再调店', 'The old store and this person still owe each other: settle it there first'],
  'ls.e.OWNER_ONLY': ['经理和店主只有老板、总部管理员能加或移走', 'Only the boss or an HQ admin adds or moves managers and owners'],
  'ls.e.HQ_PERMS': ['这张表由总部下发，门店不能改', 'HQ sets this table: the store cannot change it'],
  // store role permissions (§11.3, Q22)
  'ls.pm.sub': ['总部定一张（经理、接单员各有哪些权限），下发到全部门店；店主什么都能做', 'One table from HQ (what managers and order takers may do), for every store; owners may do everything'],
  'ls.pm.from': ['先从这家店的表开始', 'Start from this store\'s table'],
  'ls.pm.first': ['总部还没下发过。下面是 {store} 现在的表，改好点“下发到全部门店”。', 'HQ has not sent a table yet. Below is {store}\'s table; change it and send it to every store.'],
  'ls.pm.last': ['上次下发 {at} · {who}', 'Last sent {at} · {who}'],
  'ls.pm.own': ['门店店主能不能自己改', 'May store owners change theirs'],
  'ls.pm.own_no': ['不能改（推荐）', 'No (recommended)'],
  'ls.pm.own_yes': ['可以改', 'Yes'],
  'ls.pm.own_no_hint': ['各店一样；门店的“角色权限”页只能看', 'Every store the same; a store\'s role permissions page is read only'],
  'ls.pm.own_yes_hint': ['门店可以改自己的；下次下发会换回总部这张', 'Stores may change theirs; the next send puts this one back'],
  'ls.pm.area_note': ['区域经理在组里的店照“经理”这一列的权限；总部管理员在每家店也是', 'Area managers and HQ admins work by the “Manager” column in the stores'],
  'ls.pm.stores': ['各店现在', 'The stores now'],
  'ls.pm.same': ['和这张一样', 'Same'],
  'ls.pm.diff': ['不一样 {n} 项', '{n} differ'],
  'ls.pm.push': ['下发到全部门店', 'Send to every store'],
  'ls.pm.push_q': ['{n} 家店的表会换成这一张，门店的改动日志会记下是你改的。确定下发？', 'The table of {n} stores becomes this one; each store\'s change log says it was you. Send it?'],
  'ls.pm.pushed': ['已下发到 {n} 家店', 'Sent to {n} stores'],
  'ls.pm.counts': ['经理 {m} 项 · 接单员 {c} 项', 'Manager {m} · Order taker {c}'],
  // the store's own page, when HQ keeps its table
  'rp.hq_locked': ['这张表由总部下发（{at}），门店不能改；要改请找老板或总部管理员。', 'HQ sent this table ({at}); the store cannot change it. Ask the boss or an HQ admin.'],
  'rp.hq_own': ['总部 {at} 下发过这张表；门店可以自己改，总部下次下发会换掉。', 'HQ sent this table {at}; the store may change it, and HQ\'s next send replaces it.'],
  // reconciliation and bills together (§12.3, mockup 13)
  'ls.fn.title': ['对账和账单', 'Takings and bills'],
  'ls.fn.sub': ['选一家店，或几家店合起来看；合起来 = 各店相加（规则 LS6），不同币种分开、不换算', 'One store or several together; together = the stores added up (rule LS6), each currency on its own'],
  'ls.fn.custom': ['自定义', 'Custom'],
  'ls.fn.stores': ['门店', 'Stores'],
  'ls.fn.all': ['全部', 'All'],
  'ls.fn.export': ['导出 Excel', 'Export Excel'],
  'ls.fn.recon': ['对账', 'Takings'],
  'ls.fn.recon_hint': ['按付款那天算，和门店“对账”页同一个数', 'By the day orders were paid, as the store\'s takings page'],
  'ls.fn.bill': ['账单', 'Bills'],
  'ls.fn.bill_hint': ['外卖、自取、服务订单，按下单那天算，和门店“账单”页同一个数', 'Delivery, pickup and service orders by the day placed, as the store\'s bills page'],
  'ls.fn.col.store': ['门店', 'Store'],
  'ls.fn.col.count': ['单数', 'Orders'],
  'ls.fn.col.total': ['收款合计', 'Takings'],
  'ls.fn.col.avg': ['客单价', 'Average'],
  'ls.fn.col.discounts': ['优惠', 'Discounts'],
  'ls.fn.col.refunds': ['退款', 'Refunds'],
  'ls.fn.col.net': ['净收', 'Net'],
  'ls.fn.col.stored_in': ['储值收进', 'Stored value in'],
  'ls.fn.col.stored_spent': ['储值用掉', 'Stored value spent'],
  'ls.fn.col.commission': ['平台佣金', 'Platform commission'],
  'ls.fn.col.done': ['完成单数', 'Completed'],
  'ls.fn.col.food': ['商品原价', 'Goods at full price'],
  'ls.fn.col.store_disc': ['店铺优惠', 'Store discounts'],
  'ls.fn.col.platform_disc': ['平台优惠', 'Platform discounts'],
  'ls.fn.col.paid': ['顾客实付', 'Customers paid'],
  'ls.fn.col.takings': ['实收', 'Received'],
  'ls.fn.sum': ['{n} 家店合计', '{n} stores together'],
  'ls.fn.cur_n': ['{cur} · {n} 家', '{cur} · {n} stores'],
  'ls.fn.methods': ['按付款方式（合起来）', 'By way of paying (together)'],
  'ls.fn.pt.cash': ['现金', 'Cash'],
  'ls.fn.pt.card': ['刷卡', 'Card'],
  'ls.fn.pt.online': ['在线支付', 'Online'],
  'ls.fn.pt.platform': ['外卖平台', 'Delivery platform'],
  'ls.fn.pt.store_credit': ['店铺余额', 'Store balance'],
  'ls.fn.pt.stored_value': ['储值', 'Stored value'],
  'ls.fn.pt.pack': ['次卡', 'Session cards'],
  'ls.fn.problems': ['在线付款有 {n} 笔标了有问题', '{n} online payments marked wrong'],
  'ls.fn.open': ['进店看明细', 'Open in the store'],
  'ls.fn.note': ['钱箱、交班点钞、班次报表只在门店做；点一行进那家店看明细。', 'The cash drawer, shift counts and shift reports stay with each store; a row opens that store.'],
  'ls.fn.empty': ['选的门店这段时间没有数', 'Nothing in these days'],
})

export interface HQStaffPlace { branch_id: number; branch_name: string; role: string; via?: string; posts: string[]; reach: boolean }
export interface HQStaffPerson { user_id: number; display_name: string; username: string; phone: string; hq_role: string; hq_groups: string[]; where: HQStaffPlace[]; shifts: number }
export interface HQStaffStore { id: number; name: string; city: string; currency: string }
export interface HQStaffList { people: HQStaffPerson[]; stores: HQStaffStore[]; managers: boolean }

export interface PermDef { code: string; group: string; cashier: boolean; manager: boolean; locked_cashier?: boolean; requires?: string[] }
export interface HQPermsStore { branch_id: number; name: string; same: boolean; diff: number }
export interface HQPerms { catalog: PermDef[]; cashier: string[]; manager: string[]; set: boolean; from: number; store_own: boolean
  updated_by?: string; pushed_at?: string; stores: HQPermsStore[] }

export interface HQFinRecon { count: number; total: number; refunds: number; net: number; discounts: number; hq_discounts: number; stored_in: number; stored_spent: number; commission: number; problems: number }
export interface HQFinBill { orders: number; cancelled: number; food: number; merchant_discount: number; platform_discount: number; paid: number; takings: number; refunded: number }
export interface HQFinMethod { pay_type: string; name: string; names: Record<string, string>; count: number; amount: number }
export interface HQFinStore { branch_id: number; name: string; currency: string; recon: HQFinRecon; bill: HQFinBill; methods: HQFinMethod[] }
export interface HQFinSum { currency: string; stores: number; recon: HQFinRecon; bill: HQFinBill; methods: HQFinMethod[] }
export interface HQFinance { from: string; to: string; stores: HQFinStore[]; sums: HQFinSum[] }

// a number shown to the head office: the last four digits only
export { maskPhone } from './maskPhone'
