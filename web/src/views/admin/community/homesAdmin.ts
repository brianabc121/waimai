// The platform's tab "房屋" (docs/HOMES_DESIGN.md §15, FY61–FY70): what it
// reads and sends, and its texts, [zh, en]. A home's case (held first,
// reported, taken down) is decided in the community's queue; here are the
// list by state, sending one to the queue, the numbers and each country's
// switch and caps on months ahead and of deposit.
import { blob, get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { PostPhoto } from '../../../plaza'

export const ADMIN_HOUSE_TABS = ['pending', 'published', 'folded', 'removed', ''] as const
export type AdminHouseTab = typeof ADMIN_HOUSE_TABS[number]
export interface AdminHouse {
  id: number; code: string; deal: string; kind: string; role: string; title: string; price: number; currency: string
  status: string; phase: string; held: boolean; flags: string[]; area: string; building: string; country: string
  cover?: PostPhoto; photos: number; videos: number; customer_id: number; nickname: string
  views: number; chats: number; reveals: number; favs: number; reports: number; case_id?: number
  created_at: string; published_at?: string; expires_at: string
  // a store's: the store, who handles it
  branch_id?: number; store?: string; agent?: string
  // a shop's: rent, transfer (both by the month) or sale
  biz_deal?: string
}
export interface HouseRules {
  live_max: number; newbie_live: number; newbie_days: number; new_day: number; new_held: number; low_pct: number; low_min: number; same_bits: number
  rent_days: number; sale_days: number; talking_days: number; done_days: number; relist_days: number; price_up_days: number
  reveals_day: number; reveals_hour: number; reveal_stop_hours: number; chats_day: number; chats_new: number; fold_reports: number; age_min: number
  photos_min: number; photos_max: number; plans_max: number; videos_max: number
  // a store's, 求租求购, 约看房, 已经租出了 and the alerts
  store_live: number; store_day: number; store_new_held: number
  want_days: number; want_answers_day: number; want_person_day: number; want_brand_day: number
  viewings_open: number; viewing_no_shows: number; viewing_stop_days: number
  gone_votes: number; gone_days: number; alerts_max: number; alerts_day: number
  held_words: string[]; banned_words: string[]; discrim_words: string[]; gender_words: string[]
}
export type HouseRuleNumber = Exclude<keyof HouseRules, 'held_words' | 'banned_words' | 'discrim_words' | 'gender_words'>
export const HOUSE_RULE_KEYS: HouseRuleNumber[] = ['live_max', 'newbie_live', 'newbie_days', 'new_day', 'new_held', 'low_pct', 'low_min', 'same_bits',
  'rent_days', 'sale_days', 'talking_days', 'done_days', 'relist_days', 'price_up_days', 'reveals_day', 'reveals_hour', 'reveal_stop_hours',
  'chats_day', 'chats_new', 'fold_reports', 'age_min', 'photos_min', 'photos_max', 'plans_max', 'videos_max',
  'store_live', 'store_day', 'store_new_held', 'want_days', 'want_answers_day', 'want_person_day', 'want_brand_day',
  'viewings_open', 'viewing_no_shows', 'viewing_stop_days', 'gone_votes', 'gone_days', 'alerts_max', 'alerts_day']
// ADMIN_HOUSE_PAGE is what the server gives at a time, of each list here
export const ADMIN_HOUSE_PAGE = 50
export const HOUSE_WORD_KEYS = ['held_words', 'banned_words', 'discrim_words', 'gender_words'] as const
export const HOUSE_COUNTRY_MODES = ['open', 'view', 'off'] as const
export interface HouseCountry {
  code: string; mode: string; advance_max: number; deposit_max: number; rent_line: number; line_advance: number; line_deposit: number
  sale_note: Record<string, string>; area_unit: string; currency?: string; homes?: number
}

const A = '/admin/community'
export const adminHouses = (f: { status: string; q: string; country: string; customer?: number; store?: number; offset: number }) =>
  get<{ homes: AdminHouse[] }>(`${A}/homes?status=${f.status}&q=${encodeURIComponent(f.q)}&country=${encodeURIComponent(f.country)}&offset=${f.offset}${f.customer ? '&customer=' + f.customer : ''}${f.store ? '&store=' + f.store : ''}`).then(r => r.homes)
// a store stopped listing homes (FY68): 1, 7, 30 days or for ever (-1), and the rule
export const houseOffStore = (bid: number, days: number, rule: number, note: string) => post(`${A}/homes-stores/${bid}/house-off`, { days, rule, note })
export const houseOnStore = (bid: number) => post(`${A}/homes-stores/${bid}/house-on`, {})
export const houseToQueue = (id: number) => post<{ case_id: number }>(`${A}/homes/${id}/queue`, {}).then(r => r.case_id)
export const houseRules = () => get<HouseRules>(`${A}/homes-rules`)
export const saveHouseRules = (r: HouseRules) => put<HouseRules>(`${A}/homes-rules`, r)
export const houseCountries = () => get<{ countries: HouseCountry[] }>(`${A}/homes-countries`).then(r => r.countries)
export const saveHouseCountry = (c: HouseCountry) => put<HouseCountry>(`${A}/homes-countries`, c)
// stopping a person in homes is on their page (community.ts houseOff)

// 楼盘 (FY75, FY76): the buildings made from listers' names, renamed and merged
export interface AdminHouseBuilding { id: number; code: string; name: string; alias: string; area: string; country: string; lat: number; lng: number
  homes: number; live: number; merged_into?: string; created_at: string }
export const houseBuildings = (q: string, country: string, merged: boolean, offset = 0) =>
  get<{ buildings: AdminHouseBuilding[] | null; more: boolean }>(`${A}/homes-buildings?q=${encodeURIComponent(q)}&country=${encodeURIComponent(country)}${merged ? '&merged=1' : ''}&offset=${offset}`)
    .then(r => ({ list: r.buildings ?? [], more: r.more }))
export const saveHouseBuilding = (id: number, name: string, alias: string) => put(`${A}/homes-buildings/${id}`, { name, alias })
export const mergeHouseBuilding = (id: number, into: number) => post(`${A}/homes-buildings/${id}/merge`, { into })

// 产权核验 (FY59, §23.10): the papers listers sent, beside the home as listed
export interface AdminHouseCheck {
  id: number; kind: string; note: string; status: string; reason?: string; files: number[]; files_gone?: boolean
  sent_at?: string; decided_at?: string; decider?: string
  house_id: number; code: string; deal: string; house_kind: string; title: string; role: string
  building: string; tower: string; street: string; area: string; country: string; house_status: string
  customer_id?: number; nickname?: string; branch_id?: number; store?: string; staff?: string; refused_before: number
}
export const HOUSE_CHECK_TABS = ['pending', 'ok', 'refused'] as const
export const houseChecks = (status: string, offset = 0) =>
  get<{ checks: AdminHouseCheck[]; waiting: number }>(`${A}/homes-checks?status=${status}&offset=${offset}`)
// a photo of the papers: each look is written down
export const houseCheckFile = (id: number, n: number) => blob(`${A}/homes-checks/${id}/files/${n}`)
export const decideHouseCheck = (id: number, ok: boolean, reason = '') => post(`${A}/homes-checks/${id}/decide`, { ok, reason })
// 执照核对 (FY56, FY60): the numbers the stores wrote, looked up in the official list
export interface AdminHouseLicense {
  id: number; of: 'brand' | 'staff' | 'presale'; number: string; checked_at?: string; fresh: boolean; checked_by?: string; updated_at: string
  branch_id: number; store: string; brand?: string; person?: string; country: string; no_name: string; check_url?: string; homes: number
  // a presale's license to sell (FY58): the home, id being the home's
  code?: string; title?: string; status?: string
}
export const houseLicenses = (f: { todo: boolean; presale?: boolean; country: string; q: string; offset?: number }) =>
  get<{ licenses: AdminHouseLicense[] }>(`${A}/homes-licenses?todo=${f.todo ? 1 : 0}${f.presale ? '&of=presale' : ''}&country=${encodeURIComponent(f.country)}&q=${encodeURIComponent(f.q)}&offset=${f.offset ?? 0}`)
    .then(r => r.licenses)
export const checkHouseLicense = (l: Pick<AdminHouseLicense, 'id' | 'of' | 'number'>, on: boolean) => post(`${A}/homes-licenses/${l.id}/check`, { on, of: l.of, number: l.number })

extend({
  'ad.fy.nav': ['房屋', 'Homes'],
  'ad.fy.intro': ['大家发的出租和出售的房子。先审、举报和拿掉都在审核队列里处理；这里按状态看列表、把一套送进队列，管数字、话术词和各国开关（押金预付上限）。',
    'Homes people list to rent and to sell. Checking first, reports and taking down are handled in the queue; here are the list by state, sending one to the queue, the numbers, the words and each country\'s switch with its caps on deposits.'],
  'ad.fy.t.pending': ['待审核', 'To look at'], 'ad.fy.t.published': ['在架', 'Up'], 'ad.fy.t.folded': ['收起来的', 'Put away'],
  'ad.fy.t.removed': ['已拿掉', 'Taken down'], 'ad.fy.t.': ['全部', 'All'], 'ad.fy.t.rules': ['设置', 'Numbers'], 'ad.fy.t.countries': ['各国开关', 'Countries'],
  'ad.fy.t.buildings': ['楼盘', 'Buildings'], 'ad.fy.t.checks': ['核验申请', 'Papers'], 'ad.fy.t.licenses': ['执照核对', 'Licences'],
  // 产权核验 (FY59)
  'ad.fy.ck.intro': ['发布人自愿交的产权证、租约或委托书。对照房源核对人名和地址；每看一张都会记录，核完 30 天自动删掉。',
    'Papers listers chose to send: match the names and the address with the home. Each photo you open is written down; they are deleted 30 days after.'],
  'ad.fy.ck.t.pending': ['待核对', 'To check'], 'ad.fy.ck.t.ok': ['已通过', 'Passed'], 'ad.fy.ck.t.refused': ['没通过', 'Refused'],
  'ad.fy.ck.none': ['没有', 'None'], 'ad.fy.ck.waiting': ['待核对 {n}', '{n} to check'],
  'ad.fy.ck.kind.title': ['产权证和房东证件', 'Title and owner\'s ID'], 'ad.fy.ck.kind.lease': ['租约和房东同意书', 'Lease and owner\'s yes'],
  'ad.fy.ck.kind.mandate': ['独家委托书', 'Exclusive mandate'],
  'ad.fy.ck.home': ['房源', 'Home'], 'ad.fy.ck.where': ['位置', 'Where'], 'ad.fy.ck.who': ['谁交的', 'Sent by'], 'ad.fy.ck.note': ['说明', 'Note'],
  'ad.fy.ck.before': ['之前没通过 {n} 次', 'Refused {n} times before'], 'ad.fy.ck.sent': ['{d} 交', 'Sent {d}'],
  'ad.fy.ck.decided': ['{who} · {d}', '{who} · {d}'], 'ad.fy.ck.gone': ['资料已删', 'Papers deleted'],
  'ad.fy.ck.look': ['看资料（{n} 张）', 'Open the papers ({n})'], 'ad.fy.ck.ok': ['核对通过', 'Pass'], 'ad.fy.ck.no': ['不通过', 'Refuse'],
  'ad.fy.ck.partly': ['只打开了 {n}/{all} 张，全部看到才能通过', '{n} of {all} opened: pass it only when all are seen'], 'ad.fy.ck.again': ['重新打开', 'Open them again'],
  'ad.fy.ck.reason': ['不通过的原因（发布人会看到）', 'Why not (the lister sees it)'], 'ad.fy.ck.reason_ph': ['比如：产权证上的地址是 12 楼，房源写的是 20 楼', 'e.g. the title says the 12th floor, the home the 20th'],
  'ad.fy.ck.ok_q': ['确认通过？房源会挂“已核验”标记 180 天。', 'Pass? The home shows the mark for 180 days.'], 'ad.fy.ck.done': ['已处理', 'Done'],
  'ad.fy.ck.st.house': ['房源状态：{s}', 'Home: {s}'], 'ad.fy.ck.page': ['房源页', 'Page'],
  // 执照核对 (FY56)
  'ad.fy.lc.changed': ['号码刚被改成 {n}，没有标记。请照新号码再查一次。', 'The number was just changed to {n}; nothing was marked. Look the new one up.'],
  'ad.fy.lc.intro': ['商家填的中介执照号和经纪人号。到官方名单（菲律宾是 PRC）查到了就点“核对过”，一年后要重新核对；号码改了自动变回没核对。',
    'Numbers stores wrote for the agency and its agents. Found in the official list (PRC in the Philippines): mark it; it lasts a year, and a changed number is not checked.'],
  'ad.fy.lc.todo': ['只看没核对的', 'Only to check'], 'ad.fy.lc.q': ['号码、店名、经纪人', 'Number, store, agent'],
  'ad.fy.lc.of.brand': ['门店', 'Agency'], 'ad.fy.lc.of.staff': ['经纪人', 'Agent'], 'ad.fy.lc.of.presale': ['期房', 'Presale'],
  'ad.fy.lc.k.agent': ['门店和经纪人的执照号', 'Agency and agent numbers'], 'ad.fy.lc.k.presale': ['期房的预售许可', 'Presales\' licenses to sell'],
  'ad.fy.lc.intro_presale': ['商家发的期房写的预售许可号（菲律宾是 DHSUD 的 License to Sell）。到官方查到了点“核对过”，房源页那个号旁边写“平台查过”；号码改了自动变回没核对。', 'The license to sell a store wrote on a presale (DHSUD\'s in the Philippines). Found with the authority, mark it checked: the home says Looked up by us beside it; a number changed is not checked any more.'],
  'ad.fy.lc.c_home': ['房源', 'Home'],
  'ad.fy.lc.c_no': ['号码', 'Number'], 'ad.fy.lc.c_who': ['门店 / 经纪人', 'Agency / agent'], 'ad.fy.lc.c_homes': ['在架房源', 'Homes up'], 'ad.fy.lc.c_state': ['核对', 'Checked'],
  'ad.fy.lc.lookup': ['去官方查', 'Look it up'], 'ad.fy.lc.check': ['核对过', 'Mark checked'], 'ad.fy.lc.uncheck': ['撤销', 'Undo'],
  'ad.fy.lc.fresh': ['{d} 核对 · {who}', 'Checked {d} · {who}'], 'ad.fy.lc.stale': ['{d} 核对过，已过一年', 'Checked {d}, over a year ago'], 'ad.fy.lc.never': ['没核对', 'Not checked'],
  'ad.fy.lc.none': ['没有要核对的号码', 'No numbers to check'],
  'ad.fy.bd.intro': ['房源填的楼盘名会自动建一个楼盘页（/homes/b/<码>）。同一栋楼有两种写法（Palm Grove、棕榈园）就合并：房源都挪过去，旧名字和旧网址都会找到合并后的那栋。改名后旧名字也照样认得。',
    'A building page (/homes/b/<code>) is made from the names listers give. Two names of one building (Palm Grove, 棕榈园) are merged: its homes move, and the old names and address lead to the one it is now. A renamed building still answers to its old names.'],
  'ad.fy.bd.q': ['楼名、别名或楼盘码', 'Name, other name or code'],
  'ad.fy.bd.show_merged': ['也看已合并的', 'Merged ones too'],
  'ad.fy.bd.c_name': ['楼盘', 'Building'], 'ad.fy.bd.c_homes': ['在架 / 全部房源', 'Up / all homes'], 'ad.fy.bd.c_where': ['位置', 'Where'],
  'ad.fy.bd.rename': ['改名', 'Rename'], 'ad.fy.bd.name': ['楼名', 'Name'], 'ad.fy.bd.alias': ['另一个名字（中文或英文）', 'Its other name'],
  'ad.fy.bd.merge': ['合并到…', 'Merge into…'], 'ad.fy.bd.merge_ph': ['要并进去的那栋的楼盘码', 'The code of the building it is'],
  'ad.fy.bd.merge_go': ['合并', 'Merge'],
  'ad.fy.bd.merge_q': ['把“{a}”合并到“{b}”？它的房源都会挪过去，不能撤销。', 'Merge "{a}" into "{b}"? Its homes move there; this cannot be undone.'],
  'ad.fy.bd.no_code': ['没有这个楼盘码', 'No building has that code'],
  'ad.fy.bd.merged': ['已并到 {code}', 'Merged into {code}'], 'ad.fy.bd.done': ['已合并', 'Merged'], 'ad.fy.bd.saved': ['已保存', 'Saved'],
  'ad.fy.bd.none': ['没有楼盘', 'No buildings'], 'ad.fy.bd.open': ['打开', 'Open'], 'ad.fy.bd.save': ['保存', 'Save'], 'ad.fy.bd.cancel': ['取消', 'Cancel'],
  'ad.fy.q': ['搜标题、楼盘、区或房源码', 'Title, building, area or code'], 'ad.fy.country': ['国家代码（空 = 全部）', 'Country code (empty: all)'],
  'ad.fy.none': ['这里没有房子', 'No homes here'], 'ad.fy.more': ['加载更多', 'Load more'],
  'ad.fy.c_home': ['房子', 'Home'], 'ad.fy.c_who': ['发布人', 'Lister'], 'ad.fy.c_nums': ['看过 · 聊 · 看电话 · 举报', 'Views · chats · numbers · reports'], 'ad.fy.c_state': ['状态', 'State'],
  'ad.fy.held': ['先审', 'Checked first'], 'ad.fy.per_month': [' /月', ' a month'], 'ad.fy.rent': ['出租', 'Rent'], 'ad.fy.sale': ['出售', 'Sale'], 'ad.fy.biz': ['商铺写字楼', 'Shop or office'],
  'ad.fy.biz.rent': ['商铺写字楼出租', 'Shop or office to rent'], 'ad.fy.biz.transfer': ['商铺写字楼转让', 'Shop or office, lease transfer'], 'ad.fy.biz.sale': ['商铺写字楼出售', 'Shop or office for sale'],
  'ad.fy.st.pending': ['待审核', 'To look at'], 'ad.fy.st.published': ['在架', 'Up'], 'ad.fy.st.folded': ['收起来了', 'Put away'],
  'ad.fy.st.removed': ['已拿掉', 'Taken down'], 'ad.fy.st.deleted': ['已删除', 'Deleted'],
  'ad.fy.ph.open': ['开放', 'Open'], 'ad.fy.ph.talking': ['有人在谈', 'Talking'], 'ad.fy.ph.done': ['已租出/已卖出', 'Let or sold'], 'ad.fy.ph.off': ['下架', 'Taken off'], 'ad.fy.ph.expired': ['到期', 'Expired'],
  'ad.fy.open': ['打开房源 ↗', 'Open ↗'], 'ad.fy.to_case': ['去审核队列', 'To the queue'], 'ad.fy.queue': ['送进审核队列', 'Send to the queue'],
  'ad.fy.queued': ['已送进审核队列', 'Sent to the queue'], 'ad.fy.expires': ['{d} 到期', 'Ends {d}'],
  'ad.fy.flag.low_price': ['价钱偏低', 'Low price'], 'ad.fy.flag.same_photo': ['同图', 'Same photos'], 'ad.fy.flag.words': ['话术', 'Scam words'],
  'ad.fy.flag.new_seller': ['新号', 'New account'], 'ad.fy.flag.struck': ['以前被拿掉过', 'Taken down before'], 'ad.fy.flag.strict': ['受限账号', 'Limited account'],
  'ad.fy.flag.presale': ['期房', 'Presale'], 'ad.fy.flag.transfer': ['转让', 'Lease transfer'],
  'ad.fy.flag.gone': ['有人说已租出或卖了，没回“还在”', 'Said to be gone, not kept'],
  'ad.fy.saved': ['已保存', 'Saved'], 'ad.fy.save': ['保存', 'Save'],
  'ad.fy.r.live_max': ['一个人最多同时在架几套', 'Homes up at once a person'], 'ad.fy.r.newbie_live': ['新号最多在架几套', 'Up at once, new accounts'],
  'ad.fy.r.newbie_days': ['注册几天内算新号', 'Days an account is new'], 'ad.fy.r.new_day': ['一个人每天最多发几套', 'Homes listed a day'],
  'ad.fy.r.new_held': ['新号前几套先审', 'A new account\'s first homes checked'], 'ad.fy.r.low_pct': ['价钱低于附近同户型中位数的百分之几先审', 'Under this % of the middle price: checked first'],
  'ad.fy.r.low_min': ['附近同户型至少几套才比价钱', 'Homes alike needed to compare'], 'ad.fy.r.same_bits': ['同图判断（越小越严）', 'Same photo threshold (smaller: stricter)'],
  'ad.fy.r.rent_days': ['出租在架几天', 'Days a rental stays up'], 'ad.fy.r.sale_days': ['出售在架几天', 'Days a sale stays up'],
  'ad.fy.r.talking_days': ['“有人在谈”最多几天', 'Days “talking” lasts'], 'ad.fy.r.done_days': ['租出/卖出后列表里留几天', 'Days a let or sold home stays greyed'],
  'ad.fy.r.relist_days': ['删了几天内重发算老房', 'Relisted within days: same home'], 'ad.fy.r.price_up_days': ['涨价要等几天', 'Days before a price may go up'],
  'ad.fy.r.reveals_day': ['每人每天看几个电话', 'Numbers a person sees a day'], 'ad.fy.r.reveals_hour': ['一小时看这么多就停', 'Numbers in an hour that stop one'],
  'ad.fy.r.reveal_stop_hours': ['停几小时', 'Hours stopped'], 'ad.fy.r.chats_day': ['每人每天开几个聊一聊', 'Conversations started a day'],
  'ad.fy.r.chats_new': ['新号每天开几个聊一聊', 'Conversations a day, new accounts'], 'ad.fy.r.fold_reports': ['30 天几个人报“假房/先收钱/中介”就收起来', 'People reporting fake, fees or agent in 30 days that fold it'],
  'ad.fy.r.age_min': ['发布人至少几岁', 'Lister\'s age at least'], 'ad.fy.r.photos_min': ['至少几张照片', 'Photos at least'],
  'ad.fy.r.photos_max': ['最多几张照片', 'Photos at most'], 'ad.fy.r.plans_max': ['最多几张户型图', 'Floor plans at most'], 'ad.fy.r.videos_max': ['最多几段视频', 'Videos at most'],
  'ad.fy.r.store_live': ['一家店最多同时在架几套', 'Homes up at once a store'], 'ad.fy.r.store_day': ['一家店每天最多发几套', 'Homes a store lists a day'],
  'ad.fy.r.store_new_held': ['新店前几套先审', 'A new store\'s first homes checked'],
  'ad.fy.r.want_days': ['求租求购留几天', 'Days a want stays up'], 'ad.fy.r.want_answers_day': ['一条求租求购每天最多几个人回', 'People answering one want a day'],
  'ad.fy.r.want_person_day': ['一个人每天最多回几条求租求购', 'Wants a person answers a day'], 'ad.fy.r.want_brand_day': ['一个品牌每天最多回几条求租求购', 'Wants a brand answers a day'],
  'ad.fy.r.viewings_open': ['一个人最多同时约几个看房', 'Visits asked at once a person'], 'ad.fy.r.viewing_no_shows': ['30 天内约了没来几次就停约', 'Missed visits in 30 days that stop one asking'],
  'ad.fy.r.viewing_stop_days': ['停约几天', 'Days one may not ask'],
  'ad.fy.r.gone_votes': ['30 天几个人说“已经没了”就挂黄条', 'People saying it is gone in 30 days that put the yellow bar up'], 'ad.fy.r.gone_days': ['发布人几天内要回“还在”', 'Days the lister has to say it is still there'],
  'ad.fy.r.alerts_max': ['一个人最多存几个找房提醒', 'Home alerts kept a person'], 'ad.fy.r.alerts_day': ['一个找房提醒每天最多提醒几套', 'Homes one alert tells of a day'],
  'ad.fy.w.held_words': ['先审的话术词（定金、看房费、人在国外…）', 'Words held first (deposit first, viewing fee, abroad…)'],
  'ad.fy.w.banned_words': ['不能发的（短租日租、换汇…）', 'Never listed (daily rentals, money exchange…)'],
  'ad.fy.w.discrim_words': ['不能写的限制（限某国籍、民族、宗教）', 'Limits never written (nationality, people, faith)'],
  'ad.fy.w.gender_words': ['限男女的词（只有合租和床位能写）', 'Women or men only (rooms and beds only)'],
  'ad.fy.w.hint': ['一行一个', 'One a line'],
  'ad.fy.cn.code': ['国家', 'Country'], 'ad.fy.cn.mode': ['开关', 'Switch'], 'ad.fy.cn.homes': ['在架', 'Up'],
  'ad.fy.cn.caps': ['预付/押金上限（月）', 'Months ahead / deposit at most'], 'ad.fy.cn.line': ['月租在这以下（{c}）', 'Rent up to ({c})'],
  'ad.fy.cn.line_caps': ['…的上限', '…its caps'], 'ad.fy.cn.unit': ['面积单位', 'Area unit'], 'ad.fy.cn.note': ['出售页的提示（中文 / 英文）', 'Note on homes for sale (Chinese / English)'],
  'ad.fy.cn.add': ['加一个国家', 'Add a country'], 'ad.fy.cn.new': ['两个字母，比如 TH', 'Two letters, like TH'],
  'ad.fy.store': ['门店：{name}', 'Store: {name}'], 'ad.fy.agent': ['经纪人 {name}', 'Agent {name}'], 'ad.fy.store_all': ['看全部', 'All'],
  'ad.fy.store_off': ['停用本店发房源', 'Stop this store listing homes'], 'ad.fy.store_on': ['恢复', 'Let it list again'],
  'ad.fy.store_off_q': ['停用后本店在架的房源都下架，到期前不能再发。确定吗？', 'Its homes up are taken off and it lists none until then. Sure?'],
  'ad.fy.store_done': ['已停用', 'Stopped'], 'ad.fy.store_back': ['已恢复', 'It may list again'],
  'ad.fy.store_hint': ['门店在“房源”页能看到停用到哪天、违反第几条，可以申诉；停用时下架的房源不会自己回来。', 'The store sees until when and which rule on its Homes page, and may appeal; homes taken off do not come back by themselves.'],
  'ad.fy.mode.open': ['开放', 'Open'], 'ad.fy.mode.view': ['只能看', 'View only'], 'ad.fy.mode.off': ['关闭', 'Off'],
})
