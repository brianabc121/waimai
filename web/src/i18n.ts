import { computed, ref, watch } from 'vue'
import { detect, isLocale, langInfo, readCookie, urlLang, writeCookie, type Locale } from './langs'
import { promoText, type PromoRule } from './offerText.ts'

export type { Locale } from './langs'

// The page's language. index.html already picked it (the address's language,
// link ?lang=, cookie, then the browser's languages) and put it on <html data-lang> before the
// page painted; a language other than Chinese or English has its texts in
// src/locales/<code>.json. The build deals them out to files by the page that
// uses them (scripts/texts.mjs): initLocale() loads those of every page before
// the app mounts, withTexts() those of a page along with its script.
const first = document.documentElement.dataset.lang
export const locale = ref<Locale>(isLocale(first) ? first : readCookie() ?? detect(navigator.languages ?? [navigator.language]))

// Whether the visitor chose the language themselves (the cookie is set) or it
// follows the browser.
export const chosen = ref(readCookie() !== null)

// The platform back office speaks Chinese and English only; anyone reading
// it in another language sees English there.
export const adminScope = ref(false)
export const shown = computed<Locale>(() => adminScope.value && locale.value !== 'zh' && locale.value !== 'en'
  ? (locale.value === 'zh-Hant' ? 'zh' : 'en') : locale.value)

// Where each language's files are, told by the entry (main.ts). Not written
// here: this file is in core.js, which would then change, for everyone, with
// every translation corrected (scripts/core.mjs).
type Texts = Record<string, string>
export const langFiles = {
  lists: '', // each language's list of its files ("th-1a2b3c4d …"), see scripts/texts.mjs
  first: '', // the files every page needs ("0f3a9c.77b1d2")
  whole: {} as Record<string, () => Promise<{ default: Texts }>>,
}
const texts: Partial<Record<Locale, Record<string, string>>> = {}
// Corrections made in the back office (see the language page); they win over
// the texts that ship with the build.
const fixes: Partial<Record<Locale, Record<string, string>>> = {}

const wanted = new Set<string>()
const using = new Set<Locale>()

async function load(l: Locale) {
  void loadFixes(l)
  if (l === 'zh' || l === 'en') return
  using.add(l)
  if (import.meta.env.DEV) return whole(l)
  await Promise.all([langFiles.first, ...wanted].map(list => want(l, list)))
}

// whole loads a language in one piece: while developing, for the language
// page, and when one of its files cannot be had.
async function whole(l: Locale) {
  const f = langFiles.whole[`./locales/${l}.json`]
  if (f) texts[l] = (await f()).default
}

// want loads some of a language's files ("0f3a9c.77b1d2"), each once.
const got: Record<string, Promise<unknown>> = {}
const want = (l: Locale, list: string) => Promise.all(list.split('.').map(n => got[l + n] ??= part(l, n)))
async function part(l: Locale, n: string) {
  try {
    const hash = (await listOf(l))[n]
    if (!hash) throw new Error('texts: no ' + n)
    Object.assign(texts[l] ??= {}, await fetched(`${l}/${n}-${hash}`))
  } catch {
    await whole(l).catch(() => { delete got[l + n] }) // tried again with the next page
  }
}
// listOf is a language's list: which version of each of its files is the
// newest. A file's name changes only when a text in it does.
const lists: Partial<Record<Locale, Promise<Texts>>> = {}
const listOf = (l: Locale) => lists[l] ??= fetched(langFiles.lists.split(' ').find(d => d.startsWith(l + '-')) ?? l)
  .catch(e => { delete lists[l]; throw e })
async function fetched(name: string): Promise<Texts> {
  const r = await fetch(`${import.meta.env.BASE_URL}assets/texts/${name}.json`)
  if (!r.ok) throw new Error('texts: ' + r.status)
  return r.json()
}

// withTexts loads a page or a part of one together with its texts. The build
// puts it around every import() (scripts/texts.mjs); nothing else calls it.
export function withTexts<T>(script: () => Promise<T>, list: string): Promise<T> {
  if (!list) return script()
  wanted.add(list)
  const ready = Promise.all([...using].map(l => want(l, list)))
  return script().then(m => ready.then(() => m))
}

// loadFixes fetches the back office's corrections once per language; the page
// works without them.
const fixing: Partial<Record<Locale, Promise<void>>> = {}
function loadFixes(l: Locale): Promise<void> {
  // the language page's preview asks past the cache, to show a correction just saved
  const fresh = /[?&]i18nfresh=/.test(location.search)
  return fixing[l] ??= fetch(`/api/v1/i18n/${l}`, { credentials: 'same-origin', cache: fresh ? 'no-store' : 'default' })
    .then(r => r.ok ? r.json() : null)
    .then(d => { if (d?.texts && !fixes[l]) { fixes[l] = d.texts; fixVer.value++ } }, () => {})
}
// fixVer makes texts already on screen follow corrections that arrive later.
const fixVer = ref(0)

// textsOf is a language's shipped texts, for the language page.
export async function textsOf(l: Locale): Promise<Record<string, string>> {
  if (l === 'zh' || l === 'en') return {}
  await whole(l).catch(() => {})
  return texts[l] ?? {}
}

function apply(l: Locale) {
  const html = document.documentElement
  html.lang = langInfo(l).tag
  html.dir = 'rtl' in langInfo(l) ? 'rtl' : 'ltr'
  html.dataset.lang = l
}

export async function initLocale() {
  await load(locale.value).catch(() => {})
  apply(shown.value)
  watch(shown, apply)
}

// setLocale switches the page without a reload and remembers the choice in a
// cookie (one year). null goes back to following the browser.
export async function setLocale(l: Locale | null) {
  const next = l ?? detect(navigator.languages ?? [navigator.language])
  if (urlLang && next !== urlLang) {
    // the address says the language: the same page in the new one, or
    // without one when the visitor goes back to following the browser
    writeCookie(l)
    await Promise.race([Promise.all(listeners.map(f => f(l))), new Promise(r => setTimeout(r, 1500))])
    // one leading slash: /th//evil.com must not become //evil.com, another site (review R39)
    const rest = '/' + location.pathname.slice(urlLang.length + 1).replace(/^[/\\]+/, '')
    location.assign((l ? `/${l}${rest}` : rest) + location.search + location.hash)
    return
  }
  await load(next).catch(() => {})
  writeCookie(l)
  try { localStorage.removeItem('locale') } catch { /* private mode */ }
  chosen.value = l !== null
  locale.value = next
  for (const f of listeners) f(l)
}
const listeners: ((l: Locale | null) => unknown)[] = []
// onLocaleChosen lets the signed-in customer's account remember the choice.
export function onLocaleChosen(f: (l: Locale | null) => unknown) { listeners.push(f) }

// intlTag is what Intl and toLocale*() should be given: Arabic keeps 0–9.
export function intlTag(): string {
  const l = shown.value
  return l === 'ar' ? 'ar-u-nu-latn' : langInfo(l).tag
}

// isZh is true for both Chinese scripts (texts that only exist in Chinese and
// English show the Chinese one).
export const isZh = () => shown.value === 'zh' || shown.value === 'zh-Hant'

// [zh, en]
const dict: Record<string, [string, string]> = {
  // in every kind of chat
  'ch.send': ['发送', 'Send'],
  'ch.guest': ['顾客', 'Customer'],
  'ch.you': ['你：', 'You: '],
  delivery: ['外卖', 'Delivery'], pickup: ['自取', 'Pickup'],
  pick_order: ['点左边的订单查看详情', 'Choose an order on the left to see it'],
  nav_menu: ['导航', 'Menu'], nav_fold: ['收起导航', 'Hide navigation'], close: ['关闭', 'Close'],
  menu: ['点单', 'Order'], store_info: ['门店', 'Store'],
  closed: ['休息中', 'Closed'], paused: ['暂停接单', 'Not taking orders'], open: ['营业中', 'Open'],
  hours: ['营业时间', 'Hours'], all_day: ['全天', 'All day'], address: ['地址', 'Address'], phone: ['电话', 'Phone'],
  sold_out: ['已售罄', 'Sold out'], add: ['加入', 'Add'], choose: ['选规格', 'Options'],
  required: ['必选', 'Required'], optional: ['可选', 'Optional'], pick_n: ['选 {n} 项', 'Choose {n}'], up_to_n: ['最多 {n} 项', 'Up to {n}'],
  note: ['备注', 'Note'], note_ph: ['口味、忌口等', 'Allergies, preferences…'],
  add_to_cart: ['加入购物车', 'Add to cart'], cart: ['购物车', 'Cart'], cart_empty: ['购物车是空的', 'Your cart is empty'],
  clear: ['清空', 'Clear'], clear_confirm: ['确定清空购物车？', 'Clear the cart?'], checkout: ['去结算', 'Checkout'],
  unavailable: ['已下架或售罄', 'No longer available'], remove: ['移除', 'Remove'],
  subtotal: ['商品小计', 'Subtotal'], packaging_fee: ['包装费', 'Packaging'], delivery_fee: ['配送费', 'Delivery fee'],
  service_charge: ['服务费', 'Service charge'], tax: ['税', 'Tax'], tax_included: ['含税', 'Tax included'],
  total: ['应付', 'Total'], deliver_to: ['配送区域', 'Delivery area'], choose_zone: ['请选择配送区域', 'Choose a delivery area'],
  min_order: ['起送', 'Min. order'], below_min: ['还差 {amt} 起送', '{amt} more to reach the minimum'],
  your_name: ['联系人', 'Name'], street: ['详细地址', 'Street address'], unit: ['门牌 / 楼层', 'Unit / floor'],
  address_note: ['配送说明', 'Delivery instructions'], order_note: ['订单备注', 'Order note'],
  pay_method: ['付款方式', 'Payment'], cod: ['货到付款（现金）', 'Cash on delivery'], pay_at_pickup: ['到店付款', 'Pay at pickup'],
  verify_phone: ['验证手机号', 'Verify your phone'], verify_hint: ['下单前需要验证手机号，方便骑手联系你。', 'We verify your number so the rider can reach you.'],
  phone_number: ['手机号', 'Phone number'], send_code: ['发送验证码', 'Send code'], code: ['验证码', 'Code'], verify: ['验证', 'Verify'],
  verified_as: ['已验证', 'Verified'], dev_code: ['演示模式验证码', 'Demo code'],
  review_amount: ['核对金额', 'Review amount'], place_order: ['提交订单', 'Place order'], placing: ['提交中…', 'Placing…'],
  amount_changed: ['价格或费用有变化，请核对新的金额后再提交。', 'Prices or fees changed. Please review the new amount.'],
  back_to_menu: ['返回商品列表', 'Back to items'], back: ['返回', 'Back'],
  order_no: ['订单号', 'Order'], pickup_code: ['取餐号', 'Pickup code'], order_summary: ['订单明细', 'Order summary'],
  cancel_order: ['取消订单', 'Cancel order'], cancel_confirm: ['确定取消这张订单？', 'Cancel this order?'],
  contact_store: ['联系门店', 'Call the store'], rider: ['骑手', 'Rider'], unpaid: ['未付款', 'Unpaid'], paid: ['已付款', 'Paid'],
  offline: ['连接已断开，显示的内容可能不是最新', 'Connection lost. This may be out of date.'],
  logout_failed: ['没有退出成功：网络不通或服务器出错，你现在仍是登录状态。请再试一次', 'Sign-out did not go through (network or server problem). You are still signed in: please try again'],
  synced: ['同步于', 'Synced'], loading: ['加载中…', 'Loading…'], not_found: ['没有找到', 'Not found'], retry: ['重试', 'Retry'],
  load_failed: ['没能加载，请检查网络后重试', 'Could not load. Check the connection and try again'],
  // display status
  's.pending_acceptance': ['等待商家接单', 'Waiting for the store to accept'], 's.preparing': ['备餐中', 'Preparing'],
  's.awaiting_rider': ['已打包，等待骑手取餐', 'Packed, waiting for the rider'], 's.out_for_delivery': ['配送中', 'Out for delivery'],
  's.rider_arrived': ['骑手已到达', 'Rider has arrived'], 's.delivered': ['已送达', 'Delivered'],
  's.ready_for_pickup': ['可以取餐了', 'Ready for pickup'], 's.picked_up': ['已取餐', 'Picked up'],
  's.delivery_failed': ['配送异常，门店会联系你', 'Delivery problem. The store will contact you.'],
  's.rejected': ['商家未接单', 'The store declined the order'], 's.cancelled': ['已取消', 'Cancelled'],
  'r.customer_cancelled': ['顾客取消', 'Cancelled by customer'], 'r.accept_timeout': ['商家超时未接单', 'Not accepted in time'], 'r.pay_ask_expired': ['朋友没在时间内付款，没有收钱', 'No friend paid in time; nothing was charged'],
  // staff
  sign_in: ['登录', 'Sign in'], username: ['用户名', 'Username'], password: ['密码', 'Password'], sign_out: ['退出', 'Sign out'],
  shift_on: ['上班中', 'At work'], shift_start: ['上班', 'Clock on'], shift_end: ['点一下下班', 'Click to clock off'],
  shift_failed: ['上下班没打上：{e}', 'Clocking on or off did not go through: {e}'],
  bad_login: ['用户名或密码不对', 'Wrong username or password'],
  orders: ['订单', 'Orders'], menu_admin: ['商品', 'Items'], settings: ['设置', 'Settings'], cash: ['核款', 'Cash'], kitchen: ['后厨', 'Kitchen'],
  // 点单: the two ordering pages of the back office (dine-in, delivery and pickup)
  'pos.nav': ['点单', 'Ordering'], 'pos.dine': ['堂食下单', 'Dine-in order'], 'pos.delivery': ['外卖下单', 'Delivery order'],
  'pos.new_delivery': ['＋ 外卖下单', '+ Delivery order'], 'pos.delivery_hint': ['外卖和自取', 'Delivery and pickup'],
  'pos.platform': ['平台下单', 'Platform order'], 'pos.platform_hint': ['录入 Grab、foodpanda 等平台的订单', 'Enter orders from Grab, foodpanda and other platforms'],
  // 消息: customers' chats and the platform's support, two pages under one group
  'msg.nav': ['消息', 'Messages'], 'msg.customer': ['客户消息', 'Customer messages'], 'msg.platform': ['平台消息', 'Platform messages'],
  // more groups of the back office menu
  'cm.nav': ['客户管理', 'Customers'], 'cm.members': ['会员列表', 'Member list'], 'cm.addresses': ['送餐地址', 'Delivery addresses'],
  'deco.nav': ['店铺装修', 'Store design'], 'fin.nav': ['财务', 'Finance'],
  'nav.expand': ['展开', 'Expand'], 'nav.collapse': ['收起', 'Collapse'],
  'dlv.nav': ['配送管理', 'Delivery'],
  active: ['进行中', 'Active'], history: ['历史', 'History'], no_orders: ['暂无订单', 'No orders'],
  accept: ['接单', 'Accept'], reject: ['拒单', 'Reject'], cancel: ['取消', 'Cancel'], reason: ['原因', 'Reason'],
  reason_required: ['请填写原因', 'Please give a reason'], assign_rider: ['指派骑手', 'Assign rider'], reassign: ['改派', 'Reassign'],
  handoff_rider: ['确认交给骑手', 'Hand to rider'], handoff_customer: ['确认顾客取餐并收款', 'Customer picked up & paid'],
  print: ['打印小票', 'Print ticket'], waiting: ['已等', 'Waiting'], min: ['分钟', 'min'], customer: ['顾客', 'Customer'],
  'a.pending': ['待接单', 'Pending'], 'a.accepted': ['已接单', 'Accepted'], 'a.rejected': ['已拒单', 'Rejected'], 'a.cancelled': ['已取消', 'Cancelled'],
  'p.none': ['—', '—'], 'p.waiting_items': ['待齐', 'Waiting for items'], 'p.ready_to_pack': ['待打包', 'Ready to pack'], 'p.packed': ['已打包', 'Packed'],
  'f.none': ['未出餐', 'In store'], 'f.awaiting_handoff': ['待交骑手', 'Awaiting rider'], 'f.out_for_delivery': ['配送中', 'Out for delivery'],
  'f.arrived': ['骑手已到达', 'Rider arrived'], 'f.delivered': ['已送达', 'Delivered'], 'f.delivery_failed': ['配送异常', 'Delivery failed'],
  'f.awaiting_pickup': ['待顾客取餐', 'Awaiting pickup'], 'f.picked_up': ['已取餐', 'Picked up'],
  'i.pending': ['待制作', 'To do'], 'i.preparing': ['制作中', 'Cooking'], 'i.ready': ['已备好', 'Ready'], 'i.cancelled': ['已取消', 'Cancelled'],
  start: ['开始', 'Start'], ready: ['备好', 'Ready'], undo: ['撤回', 'Undo'], no_prep: ['免制作', 'No prep'],
  bags: ['袋数', 'Bags'], confirm_pack: ['确认打包完成', 'Confirm packed'], check_all: ['请逐项核对后再确认', 'Tick every line first'],
  missing: ['缺', 'Missing'], cancelled_notice: ['此单已取消，请停止制作', 'Order cancelled. Stop preparing.'], kitchen_empty: ['没有待处理的订单', 'Nothing to prepare'],
  to_cook: ['制作', 'Cooking'], to_pack: ['打包', 'Packing'], new_order_sound: ['新单提示音', 'New order sound'],
  my_tasks: ['我的配送', 'My deliveries'], no_tasks: ['暂无配送任务', 'No deliveries'], not_packed: ['门店还在备餐', 'Still being prepared'],
  confirm_pickup: ['确认取餐', 'Confirm pickup'], arrived: ['已到达', 'Arrived'], navigate: ['导航', 'Navigate'], call: ['拨打', 'Call'],
  collect: ['应收现金', 'Cash to collect'], collected: ['实收', 'Collected'], confirm_delivered: ['确认送达', 'Confirm delivered'],
  report_problem: ['配送异常', 'Report a problem'], finished: ['已完成', 'Finished'],
  // what screen readers and AI browser agents call the order page's buttons (docs/GEO_DESIGN.md §6.6)
  'ax.add': ['加一份 {name}', 'Add one {name}'], 'ax.less': ['减一份 {name}', 'One less {name}'],
  save: ['保存', 'Save'], saved: ['已保存', 'Saved'], edit: ['编辑', 'Edit'], new_item: ['新增商品', 'New item'], new_category: ['新增分类', 'New category'],
  name_zh: ['中文名', 'Name (Chinese)'], name_en: ['英文名', 'Name (English)'], price: ['价格', 'Price'], category: ['分类', 'Category'],
  description: ['描述', 'Description'], image_url: ['图片链接', 'Image URL'],
  stock: ['限量库存', 'Limited stock'], unlimited: ['不限', 'Unlimited'], needs_prep: ['需要后厨制作', 'Needs kitchen prep'],
  option_groups: ['规格组', 'Option groups'], add_group: ['添加规格组', 'Add group'], add_option: ['添加选项', 'Add option'],
  min_sel: ['最少选', 'Min'], max_sel: ['最多选', 'Max'], extra: ['加价', 'Extra'], delete: ['删除', 'Delete'],
  mark_sold_out: ['标记售罄', 'Mark sold out'], restore: ['恢复供应', 'Back in stock'], publish: ['发布', 'Publish'],
  deliver_where: ['送到', 'Deliver to'], pin_needed: ['请先在地图上选送餐位置', 'Pin your delivery address on the map first'], eta_min: ['约 {n} 分钟', '~{n} min'],
  near_zone: ['你的位置在配送区边界附近，按“{name}”配送。', 'Your pin is just outside the delivery areas; "{name}" applies.'],
  view_on_map: ['在地图上看', 'View on map'],
  outside_zone: ['圈外约 {n} 米', '~{n} m outside the area'],
  delivery_map: ['配送地图', 'Delivery map'], zones_moved: ['配送区、店铺位置和配送范围在“配送地图”页面管理。', 'Delivery areas, the store location and outlines are managed on the Delivery map page.'],
  map_stub: ['测试底图，没有连接 Google 地图', 'Test map, not connected to Google Maps'], map_auth_failed: ['Google 地图拒绝了密钥，请检查密钥、域名限制和结算账号。', 'Google Maps rejected the key. Check the key, its referrer restriction and billing.'], map_load_failed: ['地图加载失败，请检查网络后刷新。', 'The map failed to load. Check the connection and reload.'],
  zones: ['配送区', 'Delivery areas'], fee: ['配送费', 'Fee'], enabled: ['启用', 'Enabled'], new_zone: ['新增配送区', 'New area'],
  store_settings: ['门店设置', 'Store settings'], tax_rate: ['税率 %', 'Tax rate %'], tax_inclusive: ['商品价已含税', 'Item prices include tax'],
  service_rate: ['服务费 %', 'Service charge %'], accept_timeout: ['接单超时（分钟）', 'Accept timeout (min)'],
  open_time: ['开始营业', 'Opens'], close_time: ['结束营业', 'Closes'], pause_orders: ['暂停接单', 'Pause ordering'],
  staff: ['员工', 'Staff'], role: ['角色', 'Role'], add_staff: ['添加员工', 'Add staff'], display_name: ['姓名', 'Name'],
  disable: ['停用', 'Disable'], enable: ['启用', 'Enable'], disabled: ['已停用', 'Disabled'],
  'role.owner': ['店主', 'Owner'], 'role.manager': ['经理', 'Manager'], 'role.cashier': ['接单员', 'Order taker'], 'role.staff': ['员工', 'Staff'], 'role.kitchen': ['后厨 / 打包', 'Kitchen'], 'role.rider': ['骑手', 'Rider'],
  my_workbench: ['我的工作台', 'My workbench'], riders: ['骑手', 'Riders'], staff_moved: ['员工和岗位在单独的页面管理', 'People and posts have their own page'],
  returned: ['交回金额', 'Returned'], reconcile: ['确认核款', 'Reconcile'], due: ['应收', 'Due'], diff: ['差额', 'Difference'],
  'c.pending': ['待核款', 'Pending'], 'c.reconciled': ['已核款', 'Reconciled'], 'c.discrepancy': ['有差异', 'Discrepancy'], no_cash: ['暂无代收记录', 'No collections yet'],
  admin_viewing: ['平台管理员只读查看：可以看这家店的后台，但不能替商家操作。', 'Platform view, read-only: you can look at this store but not act for the merchant.'],
  admin_back: ['返回平台后台', 'Back to the platform'],
  share_link: ['顾客点餐链接', 'Customer link'], merchants: ['商户', 'Merchants'], new_merchant: ['创建商户', 'New merchant'],
  merchant_name: ['商户名', 'Merchant name'], branch_name: ['门店名', 'Store name'], slug: ['链接标识', 'Link slug'], owner_account: ['店主账号', 'Owner account'], create: ['创建', 'Create'],
  stations: ['后厨工作台', 'Kitchen stations'], station: ['工作台', 'Station'], new_station: ['新增工作台', 'New station'],
  stations_hint: ['接单时商品按这里的归属分到各工作台。停用的工作台不再接新任务，已有任务仍可处理。', 'Items are routed to stations when an order is accepted. A disabled station gets no new work but can finish what it has.'],
  items_n: ['{n} 个商品', '{n} items'], tasks_n: ['{n} 个在制', '{n} in progress'],
  unassigned: ['未分台', 'Unassigned'], all_stations: ['全部', 'All'],
  unassigned_warn: ['有 {n} 个待制作的商品没有分到工作台，请在这里处理或改派。', '{n} items to prepare have no station. Handle them here or move them.'],
  move_to: ['改派到', 'Move to'],
  notify_sms: ['订单状态短信通知顾客', 'Text customers about order status'],
  redeliver: ['重新配送', 'Send out again'], close_failed: ['结束订单（不再配送）', 'Close order (no redelivery)'],
  failed_hint: ['配送异常：请联系顾客后选择重新配送或结束订单。', 'Delivery failed. Contact the customer, then send it out again or close the order.'],
  choose_rider: ['选择骑手', 'Choose rider'],
  promo_media: ['宣传物料', 'Promo media'],
  promos: ['优惠', 'Offers'], new_promo: ['新建活动', 'New promotion'], no_promos: ['还没有活动', 'No promotions yet'],
  promos_hint: ['一张订单只用一个活动，系统自动选对顾客最划算的那个。已下的订单保留当时的优惠，不受之后修改影响。', 'One promotion per order: the system picks the one that saves the customer the most. Existing orders keep the discount they got.'],
  promo_name: ['活动', 'Promotion'], promo_rule: ['规则', 'Rule'], promo_when: ['时间', 'When'], promo_usage: ['已用', 'Used'],
  promo_name_ph: ['例如：满300减30', 'e.g. Spend 300, save 30'], promo_kind: ['类型', 'Type'],
  'kind.amount_off': ['满减', 'Amount off'], 'kind.percent_off': ['折扣', 'Percent off'], 'kind.free_delivery': ['免配送费', 'Free delivery'],
  'kind.dish_percent': ['指定商品打折', 'Items at a discount'], 'kind.dish_second': ['第二件优惠', 'Second one off'],
  'kind.dish_limit_order': ['每单限购', 'Limit per order'], 'kind.dish_limit_day': ['每日限购', 'Limit per day'],
  'promo.limit_n': ['最多可买（件）', 'At most (pieces)'],
  'promo.limit_hint': ['每单限购：一张订单里这件商品最多买这么多，加单也算在内。每日限购：同一位顾客（按手机号）当天在本店最多买这么多，取消的订单和退掉的不算；堂食没有手机号时只按每单限购。限购不减钱，可以和第二件半价一起用。', 'Per order: at most this many of the item on one order, add-ons included. Per day: at most this many for one customer (by phone number) at this store in a day; cancelled orders and returned items do not count, and a table without a phone number is held to the limit per order only. A limit takes no money off and works together with second one half price.'],
  'ip.page': ['商品营销', 'Item marketing'], 'ip.sub': ['给指定商品设置活动：每单限购、每日限购、第二件半价、指定商品打折', 'Deals and limits on chosen items: limit per order, limit per day, second one half price, items at a discount'],
  'ip.new': ['新建商品活动', 'New item deal'], 'ip.none': ['还没有商品活动', 'No item deals yet'],
  'ip.second_note': ['每两件一组：第 2、4、6 件优惠，第 3、5 件原价；规格不同时便宜的那件优惠。', 'Counted in pairs: the 2nd, 4th and 6th get the discount, the 3rd and 5th are at full price; with different options the cheaper ones get it.'],
  'promo.second_pct': ['第二件减（%，50 为半价，100 为买一送一）', 'Off the second one (%: 50 is half price, 100 is free)'],
  'promo.dishes': ['参加的商品', 'Items in the promotion'], 'promo.dishes_n': ['已选 {n} 件', '{n} chosen'],
  'promo.dish_search': ['搜索商品名或编号', 'Search by name or code'],
  'promo.dish_hint': ['商品活动可以和满减一起用，满减按商品优惠后的金额算门槛；同一件商品参加多个商品活动时，自动用最省的那个。', 'Item promotions add to a promotion on the whole order, whose minimum spend counts what the items cost after them. An item in several item promotions gets the one that saves the most.'],
  promo_threshold: ['商品满多少可用', 'Minimum spend'], promo_amount: ['减多少', 'Amount off'], promo_percent: ['优惠百分比（10 表示九折）', 'Percent off (10 = 10% off)'],
  promo_cap: ['最多减', 'Maximum discount'], promo_starts: ['开始日期时间', 'Starts'], promo_ends: ['结束日期时间', 'Ends'],
  promo_daily_start: ['每天开始', 'Daily from'], promo_daily_end: ['每天结束', 'Daily until'],
  promo_quota: ['总名额（单）', 'Total uses'], promo_per_phone: ['每个手机号限用次数', 'Uses per phone number'],
  promo_time_hint: ['每天的开始和结束相同表示全天。结束早于开始表示跨午夜（例如 22:00 到 02:00），按门店当地时间计算。', 'Equal daily times mean all day. An end before the start crosses midnight (e.g. 22:00 to 02:00), in the store\'s local time.'],
  promo_end_confirm: ['结束后不能再启用，确定结束这个活动？', 'An ended promotion cannot be reactivated. End it?'],
  'promo.draft': ['草稿', 'Draft'], 'promo.active': ['进行中', 'Live'], 'promo.paused': ['已暂停', 'Paused'], 'promo.ended': ['已结束', 'Ended'],
  'promo.not_live': ['已发布，当前不在时段或名额已满', 'Published, not live right now'],
  pause: ['暂停', 'Pause'], resume: ['恢复', 'Resume'], end: ['结束', 'End'], daily: ['每天', 'Daily'], always: ['长期', 'Always'],
  per_customer_n: ['每人限 {n} 次', '{n} per customer'],
  trial: ['试算', 'Trial calculation'], trial_run: ['试算', 'Calculate'], trial_wins: ['采用', 'Applied'],
  trial_hint: ['输入一张单的金额，看现在会用哪个活动。草稿和暂停的活动也会参与试算，方便发布前检查。', 'Enter an order amount to see which promotion would apply now. Drafts and paused promotions are included so you can check before publishing.'],
  'why.outside_time': ['不在活动时间', 'Outside its time'], 'why.service_type': ['不适用这种取餐方式', 'Not for this service type'],
  'why.below_threshold': ['未达到门槛', 'Below the minimum spend'], 'why.quota_used_up': ['名额已用完', 'No uses left'],
  'why.customer_limit': ['顾客已达上限', 'Customer limit reached'], 'why.not_active': ['未启用', 'Not active'],
  discount: ['优惠', 'Discount'], more_for_promo: ['再买 {amt} 可享「{name}」', 'Add {amt} more for "{name}"'],
  when: ['时间', 'When'], asap: ['尽快', 'As soon as possible'], today: ['今天', 'Today'], tomorrow: ['明天', 'Tomorrow'],
  deliver_at: ['预约送达', 'Deliver at'], pickup_at: ['预约取餐', 'Pick up at'], scheduled: ['预约', 'Scheduled'],
  schedule_invalid: ['这个时间已经不能预约，请重新选择', 'That time is no longer available. Please choose another.'],
  closed_can_schedule: ['现在休息中，可以预约稍后的时间', 'Closed right now. You can order ahead for later.'],
  pick_time: ['请选择时间', 'Choose a time'],
  's.scheduled': ['已接单，会按预约时间准备', 'Accepted. It will be prepared for your chosen time.'],
  scheduling_enabled: ['接受预约单', 'Take scheduled orders'], prep_minutes: ['备餐提前量（分钟）', 'Preparation lead time (min)'],
  'set.slow_minutes': ['一件商品超过几分钟算超时（工作汇总）', 'An item is slow after (min, work summary)'],
  'set.detour_percent': ['骑手多走超过百分之几算偏离', 'A trip is a detour beyond (%)'], 'set.detour_km': ['并且多走超过几公里', '...and beyond (km)'],
  kitchen_from: ['后厨开始', 'Kitchen starts'],
  import_excel: ['导入 Excel', 'Import Excel'], download_template: ['下载模板', 'Download template'], upload: ['上传', 'Upload'],
  import_hint: ['按模板一行填一个商品，上传后先看预览，确认后才写入。同一分类里商品名相同的商品会被更新，留空的格子保持原样；没有的分类会自动新建。新商品默认不上架，“上架”填“是”会直接上架。', 'One item per row. You see a preview before anything is saved. An item with the same category and name is updated and blank cells keep what it has; missing categories are created. New items are off sale unless 上架 says 是.'],
  import_export: ['导出现有商品', 'Export current items'], import_export_hint: ['想批量改价、改图：先导出现有商品，改完再导入。', 'To change many items at once, export them, edit the file and import it back.'],
  import_syntax: ['规格和图片怎么填', 'How to fill in options and pictures'],
  import_syntax_body: ['规格一行一组：组名：选项，选项+加价。组名后加 [可选] [多选] [选1-3] 改变选法，不加就是必选一项。例如“辣度：不辣，小辣，大辣”“加料[多选]：加蛋+10，芝士+15”。图片填 https:// 开头的网址，更多图片最多 8 张，每行一个。更新时填“无”清空规格或图片。', 'Options: one group per line, "name: option, option+price". Add [可选] (optional), [多选] (any) or [选1-3] after the group name; without a tag exactly one must be picked. Pictures: https:// links, up to 8 more pictures, one per line. Write 无 to clear options or pictures of an existing item.'],
  import_specs: ['规格', 'Options'], import_channels: ['供应', 'Offered'], import_new_cat: ['新分类', 'New'],
  import_keep: ['不变', 'unchanged'], import_none: ['无', 'none'], import_pick: ['选择文件', 'Choose file'],
  import_dish: ['商品', 'Item'], 'ich.dine_in': ['堂', 'Dine'], 'ich.delivery': ['外', 'Deliv'], 'ich.pickup': ['取', 'Pick'],
  import_parsing: ['正在解析…', 'Parsing…'], import_failed: ['文件无法导入', 'The file could not be imported'],
  import_summary: ['共 {total} 行，{valid} 行可导入，{bad} 行有错误', '{total} rows: {valid} can be imported, {bad} have errors'],
  import_apply: ['导入 {n} 行', 'Import {n} rows'], import_done: ['已导入：新增 {c} 个，更新 {u} 个', 'Imported: {c} new, {u} updated'],
  import_line: ['行', 'Row'], import_result: ['结果', 'Result'], 'act.create': ['新增', 'New'], 'act.create_draft': ['新增（不上架）', 'New (off sale)'], 'act.update': ['更新', 'Update'],
  'ie.category_required': ['缺少分类', 'Category missing'], 'ie.name_required': ['缺少商品名', 'Name missing'],
  'ie.price_required': ['缺少价格', 'Price missing'], 'ie.price_invalid': ['价格格式不对', 'Invalid price'],
  'ie.timed_price': ['计时台的服务不单独收费，价格要填 0', "A timed table's service is free: enter 0 as its price"],
  'ie.station_unknown': ['工作台不存在或已停用', 'Unknown or disabled station'], 'ie.yes_no_invalid': ['是/否 填写不对', 'Use yes or no'],
  'ie.stock_invalid': ['库存格式不对', 'Invalid stock'],
  'ie.stock_recipe': ['按配方扣库存的商品不能填限量库存，这一格留空', 'This item takes stock by recipe: leave the stock limit blank'],
  'ie.text_too_long': ['文字太长', 'Text too long'],
  'ie.duplicate_of_line': ['和第 {n} 行重复', 'Duplicate of row {n}'],
  'ie.platform_price_invalid': ['平台价格式不对（填数字，或“无”清除）', 'Invalid platform price (a number, or "none" to clear)'],
  'ie.platform_unknown': ['没有这个外卖平台：{n}', 'No delivery platform with prefix {n}'],
  'ie.template_unknown': ['没有这个选项模板：{n}', 'No option template named {n}'], 'ie.templates_too_many': ['选项模板最多 {n} 个', 'At most {n} option templates'],
  'ie.image_invalid': ['图片链接不对，要 https:// 开头', 'Picture links must start with https://'],
  'ie.image_unreachable': ['图片链接打不开或不是图片', 'A picture link could not be opened or is not a picture'],
  'ie.image_no_room': ['店铺的图片空间用完了（新店有上传额度），图片没存下', 'The store has no room left for pictures (a new store’s upload allowance): the picture was not kept'],
  'ie.photos_too_many': ['更多图片最多 {n} 张', 'At most {n} more pictures'], 'ie.details_too_long': ['商品详情最多 {n} 字', 'Details: at most {n} characters'],
  'ie.spec_invalid': ['规格“{n}”写法不对', 'Options "{n}" are not in the right form'],
  // dine-in
  dine_in: ['堂食', 'Dine-in'], tables: ['桌台', 'Tables'], table: ['桌', 'Table'], free: ['空闲', 'Free'], occupied: ['用餐中', 'Occupied'],
  open_table: ['开台', 'Open table'], n_guests: ['{n} 人', '{n} guests'], guests: ['人数', 'Guests'], bill: ['账单', 'Bill'], add_dishes: ['加单', 'Add items'],
  batch_n: ['第 {n} 批', 'Round {n}'], 'src.qr': ['手机扫码', 'Phone'], 'src.ipad': ['平板', 'Tablet'], 'src.staff': ['店员', 'Staff'], 'src.platform': ['平台改单', 'Platform change'],
  served: ['已上桌', 'Served'], serve: ['上桌', 'Serve'], to_serve: ['上桌', 'Serving'], void_item: ['退货', 'Void'], voided: ['已退', 'Voided'],
  void_reason: ['退货原因', 'Reason for voiding'], close_table: ['结账关台', 'Pay & close'], amount_received: ['实收金额', 'Amount received'],
  change_due: ['找零', 'Change'], payment_note: ['收款备注', 'Payment note'], confirm_close: ['确认收款并关台', 'Confirm payment & close'],
  items_in_progress: ['还有 {n} 件商品在制作，请先完成或退货', '{n} items are still being prepared. Finish or void them first.'],
  bill_changed: ['账单刚有变化，请核对最新金额后再收款', 'The bill just changed. Check the new amount before taking payment.'],
  amount_short: ['实收金额少于应付', 'Amount received is less than the bill'],
  not_served_n: ['{n} 道未上', '{n} not served'], no_tables: ['还没有桌台', 'No tables yet'], new_table: ['新增桌台', 'New table'],
  table_name: ['桌号', 'Table name'], rename: ['改名', 'Rename'],
  qr_code: ['桌码', 'Table QR'], qr_hint: ['把这个二维码打印后贴在桌上。开台后顾客扫码即可点单。', 'Print this code for the table. Guests can scan it once the table is open.'],
  copy_link: ['复制链接', 'Copy link'], copied: ['已复制', 'Copied'],
  pair_tablet: ['配对平板', 'Pair a tablet'], pair_code: ['配对码', 'Pairing code'],
  pair_hint: ['在平板上打开 {url}，输入配对码。10 分钟内有效，只能用一次。', 'Open {url} on the tablet and enter this code. Valid for 10 minutes, single use.'],
  tablets: ['已配对平板', 'Paired tablets'], unpair: ['解绑', 'Unpair'], pending_pair: ['等待配对', 'Waiting to pair'],
  recent_bills: ['最近结账', 'Recently closed'], closed_at: ['结账时间', 'Closed'], opened_at: ['开台时间', 'Opened'],
  empty_bill: ['还没有点单', 'Nothing ordered yet'], ordered: ['已点', 'Ordered'],
  send_to_kitchen: ['下单送厨', 'Send to kitchen'], confirm_send: ['确认下单', 'Confirm order'], this_round: ['本次下单', 'This round'],
  sent_ok: ['已下单，后厨开始准备', 'Sent to the kitchen'], pay_at_counter: ['用餐后请到柜台结账', 'Please pay at the counter after your meal'],
  table_not_open: ['这张桌还没有开台，请联系店员', 'This table is not open yet. Please ask the staff.'],
  table_closed: ['本桌已结束，谢谢光临', 'This table has been closed. Thank you!'], rescan: ['重新进入', 'Enter again'],
  bad_table_code: ['桌码无效，请联系店员', 'This table code is not valid. Please ask the staff.'],
  enter_pair_code: ['输入店员提供的配对码', 'Enter the pairing code from the staff'], pair: ['配对', 'Pair'],
  bad_pair_code: ['配对码不对或已过期', 'The code is wrong or has expired'],
  waiting_open: ['欢迎光临，请稍候，店员开台后即可点单', 'Welcome! You can order as soon as the staff opens this table.'],
  submit_failed: ['没有收到结果，请再点一次，不会重复下单', 'No response received. Tap again; the order will not be duplicated.'],
  's.completed': ['已完成', 'Completed'], 'f.dined': ['已结账', 'Closed'],
  // templates
  signature: ['招牌推荐', 'Signature items'], templates: ['模板', 'Templates'],
  'ch.delivery': ['外卖和自取', 'Delivery & pickup'], 'ch.qr': ['扫码堂食', 'Table QR'], 'ch.ipad': ['平板堂食', 'Table tablet'],
  logo_url: ['店标图片链接', 'Logo image URL'], cover_url: ['封面图片链接', 'Cover image URL'],
  https_only: ['只接受 https 链接，留空则不显示', 'https links only. Leave empty to hide.'],
  preview: ['预览', 'Preview'],
  conflict: ['订单已被其他人更新，已刷新', 'Someone else updated this order. Refreshed.'],
  basket_n: ['购物篮{n}', 'Basket {n}'], basket_short: ['篮{n}', 'B{n}'],
  'set.notice': ['门店公告（显示在点餐页店名下方，最多 300 字）', 'Store notice (under the store name on the ordering page, up to 300 characters)'],
  'set.intro': ['商家信息（点餐页“商家”里的介绍，最多 500 字）', 'About the store (shown on the Store tab, up to 500 characters)'],
  'set.baskets': ['允许顾客分购物篮下单', 'Let customers split an order into baskets'],
  'set.contact_fields': ['收货地址页让顾客填写的联系方式', 'Contact names asked for on the address form'],
  'set.contact_fields_hint': ['勾选的项目会出现在顾客的“新增收货地址”页（选填），并随订单显示给门店和骑手。都不勾选就不显示。', 'The ticked ones appear on the customer\'s address form (optional) and come with the order for the store and the rider. Tick none and none are shown.'],
  cat_required: ['必选', 'Required'], cat_required_on: ['设为必选', 'Make required'], cat_required_off: ['取消必选', 'Not required'],
  cat_required_hint: ['必选分类：顾客至少要从里面选一样才能下单', 'Required: a customer must choose at least one item from it'],
  'pr.amount_off': ['减{amt}', '{amt} off'], 'pr.percent_off': ['{zhe}折', '{pct}% off'], 'pr.cap': ['（最多减{amt}）', ' (up to {amt})'],
  'pr.free_delivery': ['免配送费', 'Free delivery'],
  'pr.dish_percent': ['指定商品{zhe}折', 'Chosen items {pct}% off'], 'pr.dish_second': ['第二件{zhe}折', 'Second one {pct}% off'],
  'pr.dish_half': ['第二件半价', 'Second one half price'],
  'pr.limit_order': ['每单限购 {n} 件', 'Max {n} per order'], 'pr.limit_day': ['每人每天限购 {n} 件', 'Max {n} per person per day'], 'pr.dish_free': ['买一送一', 'Buy one, get one free'], 'pr.over': ['满{th}{what}', '{what} over {th}'],
  'pr.amount_off_sp': ['减 {amt}', '{amt} off'], 'pr.percent_off_sp': ['{zhe} 折', '{pct}% off'], 'pr.cap_sp': ['，最多减 {amt}', ', up to {amt}'],
  lang: ['语言', 'Language'], lang_auto: ['跟随浏览器', 'Same as browser'], lang_remember: ['选好后这个浏览器会记住', 'This browser will remember your choice'],
  'ago.s': ['{n} 秒前', '{n}s ago'], 'ago.m': ['{n} 分钟前', '{n}m ago'], 'ago.h': ['{n} 小时前', '{n}h ago'],
  'ic.bag': ['袋', 'B'], 'ic.ride': ['送', 'D'], 'ic.store': ['店', 'S'], 'ic.rider': ['骑', 'R'],
}

// extend adds the texts of a lazily loaded area (the platform back office).
export function extend(more: Record<string, [string, string]>) { Object.assign(dict, more) }

// fixTexts puts the language page's corrections in use right away.
export function fixTexts(l: Locale, m: Record<string, string>) { fixes[l] = m; fixVer.value++ }

// has reports whether a key exists (some lists fall back to the raw code).
export const has = (key: string) => key in dict

export function t(key: string, vars: Record<string, string | number> = {}): string {
  return tIn(shown.value, key, vars)
}

// tIn is a text in a given language, for a screen that shows two at once
// (the queue screen's second language); loadLocale fetches its texts first.
export async function loadLocale(l: Locale) { await load(l).catch(() => {}); textsVer.value++ }
const textsVer = ref(0)
export function tIn(l: Locale, key: string, vars: Record<string, string | number> = {}): string {
  void textsVer.value
  const e = dict[key]
  void fixVer.value
  let s = fixes[l]?.[key] ?? (l === 'zh' ? e?.[0] : l === 'en' ? e?.[1] : texts[l]?.[key] ?? (e && untranslated(l, key, e[1]))) ?? key
  if (s.includes(', plural,')) s = plural(s, vars, l)
  if (pseudo.value) s = pseudoText(s)
  for (const k in vars) s = s.split(`{${k}}`).join(String(vars[k]))
  return s
}

// A text of the page that its language does not have shows in English, and
// says so in the console: e2e/langs.cjs fails on that.
const told = new Set<string>()
function untranslated(l: Locale, key: string, en: string): string {
  if (!told.has(l + key)) { told.add(l + key); console.warn(`no ${l} text: ${key}`) }
  return en
}

// Pseudo-localisation, for testing layouts (docs/I18N_DESIGN.md §15): a link
// with ?pseudo=1 makes every text on the page about 40% longer (short ones
// longer still), with accents and brackets, "⟦Šéáŕçĥ šţöŕéš ŵŵŵŵ⟧", so the
// places where a long translation would break the layout show up in any
// language, and a cut-off end shows as a missing ⟧. Dish and store names are
// lengthened too. ?pseudo=0 turns it off; it lasts for the tab only. Nobody
// sees it without the link.
export const pseudo = ref(readPseudo())
function readPseudo(): boolean {
  try {
    const q = new URLSearchParams(location.search).get('pseudo')
    // the language page's preview shares the tab's storage: it asks without remembering
    if (/[?&]i18nfresh=/.test(location.search)) return q === '1'
    if (q !== null) sessionStorage.setItem('pseudo', q === '0' ? '' : '1')
    return !!sessionStorage.getItem('pseudo')
  } catch { return false }
}
const ACCENTS: Record<string, string> = {
  a: 'á', b: 'ƀ', c: 'ç', d: 'ð', e: 'é', f: 'ƒ', g: 'ĝ', h: 'ĥ', i: 'î', j: 'ĵ', k: 'ķ', l: 'ļ', m: 'ɱ',
  n: 'ñ', o: 'ö', p: 'þ', q: 'ǫ', r: 'ŕ', s: 'š', t: 'ţ', u: 'û', v: 'ṽ', w: 'ŵ', x: 'ẋ', y: 'ý', z: 'ž',
  A: 'Å', B: 'Ɓ', C: 'Ç', D: 'Ð', E: 'É', F: 'Ƒ', G: 'Ĝ', H: 'Ĥ', I: 'Î', J: 'Ĵ', K: 'Ķ', L: 'Ļ', M: 'Ṁ',
  N: 'Ñ', O: 'Ö', P: 'Þ', Q: 'Ǫ', R: 'Ŕ', S: 'Š', T: 'Ţ', U: 'Û', V: 'Ṽ', W: 'Ŵ', X: 'Ẋ', Y: 'Ý', Z: 'Ž',
}
// pseudoText lengthens one text. {placeholders} stay as they are; a CJK
// character counts as two letters.
export function pseudoText(s: string): string {
  if (!s || s === '—' || s.startsWith('⟦')) return s
  const out = s.replace(/\{[^{}]*\}|[A-Za-z]/g, c => ACCENTS[c] ?? c)
  let n = 0
  for (const ch of s) n += /[\u2E80-\u9FFF\uAC00-\uD7AF\uF900-\uFAFF\uFF00-\uFFEF]/.test(ch) ? 2 : 1
  const extra = n <= 4 ? n + 2 : n <= 10 ? Math.ceil(n * 0.7) : Math.ceil(n * 0.4)
  return `⟦${out} ${'ŵŵŵŵŵŵŵŵ ŵŵŵŵŵŵ ŵŵŵŵŵŵŵŵŵŵ ŵŵŵŵ '.repeat(Math.ceil(extra / 32) + 1).slice(0, extra).trim()}⟧`
}
const pz = (s: string) => pseudo.value ? pseudoText(s) : s

// plural picks the form for a count: "{n, plural, one {# заказ} few {# заказа} other {# заказов}}".
// the plural forms of the language the text is in, not the page's (review
// 5b80f72 F04-11)
function plural(s: string, vars: Record<string, string | number>, l: Locale): string {
  return s.replace(/\{(\w+), plural,((?:\s*[=\w]+\s*\{[^{}]*\})+)\s*\}/g, (_, name: string, body: string) => {
    const n = Number(vars[name] ?? 0)
    const forms: Record<string, string> = {}
    for (const m of body.matchAll(/([=\w]+)\s*\{([^{}]*)\}/g)) forms[m[1]] = m[2]
    let cat = 'other'
    try { cat = new Intl.PluralRules(langInfo(l).tag).select(n) } catch { /* old browser */ }
    return (forms['=' + n] ?? forms[cat] ?? forms.other ?? '').split('#').join(String(n))
  })
}

// pick shows a name kept in Chinese and English: Chinese readers get the
// Chinese one, everyone else the English one, each falling back to the other.
export function pick(zh: string, en: string): string {
  return isZh() ? zh || en : en || zh
}

// menuOriginal shows the store's menu as the merchant wrote it ("查看原文").
export const menuOriginal = ref(false)

// mn names a dish, category, option or offer for the customer: in their
// language when the server sent it (name_tr), else as pick does.
export function mn(o: { name: string; name_en?: string; name_tr?: string }): string {
  if (menuOriginal.value) return pz(o.name)
  return pz(o.name_tr || pick(o.name, o.name_en ?? ''))
}

// sn names a store for the customer: its name in their language when the
// server sent one (Simplified Chinese, English, Traditional Chinese, or the
// store's own language; English for everyone else), else as pick does.
export function sn(o: { name: string; name_en?: string; name_tr?: string }): string {
  return pz(o.name_tr || pick(o.name, o.name_en ?? ''))
}

// mt is a longer menu text (description, details) for the customer.
export function mt(orig: string | undefined, tr: string | undefined): string {
  return pz((!menuOriginal.value && tr) || orig || '')
}

// both shows "中文 / English" for staff screens where the team is mixed.
export function both(zh: string, en: string): string {
  return en && en !== zh ? `${zh} / ${en}` : zh
}

// How amounts are shown: moneyFmt.ts; the words for offers: offerText.ts.
export { currencySymbol, money } from './moneyFmt.ts'

// promoLabel describes a promotion's rule in the current language.
export const promoLabel = (p: PromoRule, currency: string): string => promoText(p, currency, t)

// whenText shows a scheduled time as "今天 18:30" / "Tomorrow 11:00", in the
// given time zone (the store's for customers; the device's for staff).
export function whenText(iso: string, timeZone?: string): string {
  const d = new Date(iso)
  const day = (x: Date) => x.toLocaleDateString('en-CA', { timeZone })
  const time = d.toLocaleTimeString('en-GB', { timeZone, hour: '2-digit', minute: '2-digit' })
  const today = day(new Date()), tomorrow = day(new Date(Date.now() + 86400000))
  const label = day(d) === today ? t('today') : day(d) === tomorrow ? t('tomorrow')
    : d.toLocaleDateString(intlTag(), { timeZone, month: 'short', day: 'numeric' })
  return `${label} ${time}`
}

// importError turns a row error code from the server into text.
export function importError(code: string): string {
  const at = code.indexOf(':')
  const [k, n] = at < 0 ? [code, undefined] : [code.slice(0, at), code.slice(at + 1)]
  return has('ie.' + k) ? t('ie.' + k, { n: n ?? '' }) : code
}

// Staff type amounts in major units; the API wants minor units.
export const toMinor = (v: number | string) => Math.round(Number(v || 0) * 100)
export const toMajor = (v: number) => v / 100

export function reasonText(r: string): string {
  const k = 'r.' + r
  return has(k) ? t(k) : r
}

export function minutesSince(iso: string): number {
  return Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 60000))
}
