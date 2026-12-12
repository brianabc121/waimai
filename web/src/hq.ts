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
  'ls.perm.hq.staff': ['人员（加到别的店）', 'People (add to another store)'],
  'ls.perm.hq.perms': ['门店权限表', 'Store role permissions'],
  'ls.perm.hq.finance': ['对账、账单', 'Reconciliation, bills'],
  // the store's staff page (§11)
  'ls.via.tag': ['总部', 'HQ'],
  'ls.via.hint': ['这个角色是总部给的，要在总部改', 'This role comes from HQ: change it there'],
  // errors
  'ls.e.LAST_BOSS': ['总部至少要有一个老板', 'HQ needs at least one boss'],
  'ls.e.HQ_AREA_GROUPS': ['区域经理至少要管一个门店组', 'An area manager needs at least one store group'],
  'ls.e.BOSS_ONLY': ['只有老板能做这件事', 'Only the boss can do this'],
  'ls.e.GROUP_IN_USE': ['有区域经理只管这一个组，先给这位区域经理换个组', 'An area manager runs only this group: give them another one first'],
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
export interface HQStores { merchant: HQMerchant; stores: HQStore[]; groups: HQGroup[] }

export interface HQStoreDay {
  branch_id: number; name: string; city: string; currency: string; status: HQStore['status']; paused_at: string | null; groups: number[]
  from: string; to: string; sales: number; orders: number; avg: number; refunds: number; refund_count: number; change_bp: number | null
  in_progress: number; timeouts: number; bad_reviews: number; voids: number; hours?: number[]
}
export interface HQTotal {
  currency: string; stores: number; sales: number; orders: number; avg: number; refunds: number; refund_count: number
  change_bp: number | null; in_progress: number; timeouts: number; bad_reviews: number
}
export interface HQTodo { kind: 'paused' | 'drop' | 'voids' | 'checklist' | 'requests' | 'stock'; branch_id: number; store: string; n: number; minutes?: number; names?: string[]; warn: boolean }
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
export function mark(name: string): string {
  const s = name.replace(/店$/, '').trim()
  const latin = s.match(/^[A-Za-z0-9]+/)
  return latin ? latin[0].slice(0, 2).toUpperCase() : [...s][0] ?? '·'
}
const MARKS = ['#a63a1f', '#c2410c', '#a16207', '#0f766e', '#1d4ed8', '#7c3aed', '#be185d', '#4d7c0f']
export const markColor = (id: number) => MARKS[id % MARKS.length]
