// The platform's tab "黄页" (docs/YELLOW_PAGES_DESIGN.md §13, HY56–HY62): what
// it reads and sends, and its texts, [zh, en]. An entry's case is its post's,
// decided in the queue (taken down, kept); here are the list (to look at,
// reported, put away, all), one entry with its numbers and its keeper,
// moving it to another category, 平台核实, putting it away or back, keeping
// its keeper from listing, the categories, the numbers and each country's
// switch.
import { del, get, patch, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { FeedPost } from '../../../posts'
import type { YpCard, YpCategory, YpHours, YpPhone, YpSame } from '../../../yp'

// flagged: 报错多的, flags open or the yellow bar (HY56)
// platform: its own entries (HY61), the longest not checked first
// imported: 待核实, put in by the platform's keys, not checked yet or not for 180 days (YY63, YY67)
export type AdminYpTab = 'review' | 'reported' | 'flagged' | 'folded' | 'all' | 'platform' | 'imported'
export const ADMIN_YP_TABS: AdminYpTab[] = ['review', 'reported', 'flagged', 'folded', 'all', 'platform', 'imported']
export interface AdminYpWho { id: number; handle: string; nickname: string; removed: number; blocked_until?: string }
export interface AdminYp extends Omit<YpCard, 'phones'> {
  id: number; state: string; fold_why?: string; intro: string; price_note?: string; address?: string
  phones: YpPhone[]; messengers: Record<string, string>; website?: string; country: string; verified: boolean
  post_id: number; post_status: string; held: boolean; created_at: string; changed_at?: string
  keeper?: AdminYpWho; adder?: AdminYpWho
  case_id?: number; sources: string[]; reports: number
  // what people said is wrong, open, by reason; the yellow bar's end (HY33)
  flag_counts?: Record<string, number>; flag_until?: string
  // the platform's own (HY61); due: not checked for 90 days; confirmed_at: last said to be still there
  by_platform?: boolean; due?: boolean; confirmed_at: string
  // put in by the platform's key, nobody claimed it (YY63): due then when not checked yet or not for 180 days; ops: where it is from
  imported?: boolean
}
export interface AdminYpPage extends AdminYp { hours: YpHours; lat: number; lng: number; post?: FeedPost; extra: string[] }
// platform, hotlines: its own entries and 常用电话 due to be checked again (HY60, HY61)
export interface AdminYpList {
  entries: AdminYp[]; more: boolean; review: number; reported: number; folded: number; flagged: number; numbers: number; claims: number
  platform: number; hotlines: number
  // 待核实 and 导入 (YY63, YY65)
  imported: number; imports: number
}
// 黄页 › 导入 (YY65): one a key put in that may be an entry there already, as it came, with the ones it may be
export interface AdminYpHeldIn {
  kind: string; category: string; name: string; tagline?: string; phones?: string[]; website?: string; address?: string; at?: [number, number] | null
  source: { id: number; url?: string; by?: string; date?: string }; ref?: string
}
export interface AdminYpHeld {
  id: number; key_id: number; key_name: string; job_id?: number; ref?: string; input: AdminYpHeldIn; same: YpSame[]
  status: 'pending' | 'merged' | 'created' | 'dropped'; code?: string; note?: string; decided_by?: string; decided_at?: string; created_at: string
}
// an entry the platform lists or changes (HY61): a business or an institution, at a point on the map
export interface AdminYpEntryIn {
  kind: 'business' | 'org'; category: string; extra: string[]; name: string; tagline: string; intro: string
  phones: string[]; messengers: Record<string, string>; website: string
  place_mode: 'shop' | 'visit' | 'online'; address: string; at: [number, number] | null; visit_km: number
  hours: YpHours; langs: string[]; price_note: string; note: string
}
// 常用电话 (HY60) as the platform keeps them: source where it was checked, due after 90 days
export interface AdminYpHotline {
  id: number; country: string; plaza_id?: number; city?: string; names: Record<string, string>; notes: Record<string, string>
  phone: string; source?: string; sort: number; checked_at: string; due?: boolean
}
export interface YpHotlineIn {
  country: string; plaza_id: number; names: Record<string, string>; notes: Record<string, string>; phone: string; source: string; sort: number; checked: boolean
}
// 认领申请 (HY40, HY43, HY58): photos (its number changed or takes no texts; the photos are in 平台客服) or an appeal;
// for an appeal, who keeps it now and how they came to
export interface AdminYpClaim {
  id: number; kind: 'photos' | 'appeal'; role: 'owner' | 'manager'; phone?: string; note?: string; status: string; why?: string; created_at: string
  entry: YpCard; state: string; phones: string[]; address?: string; who: AdminYpWho | null
  keeper?: AdminYpWho; kept_from?: string; kept_by?: { kind: string; role: string; phone?: string; at: string }
}
// 号码投诉 (HY34): one proved with our code that a number on an entry is theirs; verified: its keeper had checked it too
export interface AdminYpNumber {
  id: number; phone: string; status: string; why?: string; created_at: string; entry: YpCard
  who?: AdminYpWho; keeper?: AdminYpWho; adder?: AdminYpWho; verified: boolean
}
export interface YpRules {
  max_own: number; newbie_own: number; newbie_days: number; adds_day: number; adds_max: number; new_day: number
  phone_max: number; codes_day: number; reveals_day: number; reveals_hour: number; reveal_stop_hours: number
  confirm_days: number; stale_days: number; fold_days: number; flag_min: number; flag_days: number; held_recs: number
  age_min: number; new_days: number; reserved_words: string[]; banned_words: string[]; held_words: string[]
  homes_words: string[] // a home to rent or sell, sent to 房屋 (docs/HOMES_DESIGN.md, HY50)
}
export type YpRuleNumber = Exclude<keyof YpRules, 'reserved_words' | 'banned_words' | 'held_words' | 'homes_words'>
export const YP_RULE_KEYS: YpRuleNumber[] = ['max_own', 'newbie_own', 'newbie_days', 'adds_day', 'adds_max', 'new_day', 'phone_max', 'codes_day',
  'reveals_day', 'reveals_hour', 'reveal_stop_hours', 'confirm_days', 'stale_days', 'fold_days', 'flag_min', 'flag_days', 'held_recs', 'age_min', 'new_days']
export const YP_WORD_KEYS = ['reserved_words', 'banned_words', 'held_words', 'homes_words'] as const
export type YpCountryMode = 'open' | 'view' | 'off'
export const YP_COUNTRY_MODES: YpCountryMode[] = ['open', 'view', 'off']
export interface YpCountry { code: string; mode: YpCountryMode; entries: number }
export const YP_CAT_MODES = ['open', 'held', 'platform', 'banned'] as const
export interface YpCategoryIn { parent: string; slug: string; names: Record<string, string>; mode: string; kinds: string[]; icon: string; sort: number; hidden: boolean }

const A = '/admin/community'
export const adminYps = (f: { tab: AdminYpTab; q: string; country: string; offset: number }) =>
  get<AdminYpList>(`${A}/yp?tab=${f.tab}&q=${encodeURIComponent(f.q)}&country=${encodeURIComponent(f.country)}&offset=${f.offset}`)
export const adminYp = (id: number) => get<AdminYpPage>(`${A}/yp/${id}`)
export const setAdminYp = (id: number, v: { category?: string; verified?: boolean; fold?: boolean; note: string }) => patch(`${A}/yp/${id}`, v)
// days: 1–365, -1 for good, 0 to lift it
export const blockYpKeeper = (id: number, days: number, note: string) => post(`${A}/yp/${id}/block`, { days, note })
export const adminYpClaims = (status = 'pending') => get<{ claims: AdminYpClaim[] }>(`${A}/yp-claims?status=${status}`).then(r => r.claims)
export const decideYpClaim = (id: number, yes: boolean, why: string) => post(`${A}/yp-claims/${id}`, { yes, why })
export const adminYpNumbers = (status = 'open') => get<{ complaints: AdminYpNumber[] }>(`${A}/yp-numbers?status=${status}`).then(r => r.complaints)
export const decideYpNumber = (id: number, yes: boolean, why: string) => post(`${A}/yp-numbers/${id}`, { yes, why })
export const adminYpCategories = () => get<{ categories: YpCategory[] }>(`${A}/yp-categories`).then(r => r.categories)
export const saveYpCategory = (id: number, c: YpCategoryIn) => id ? put<YpCategory>(`${A}/yp-categories/${id}`, c) : post<YpCategory>(`${A}/yp-categories`, c)
export const deleteYpCategory = (id: number) => del(`${A}/yp-categories/${id}`)
export const ypRules = () => get<YpRules>(`${A}/yp-rules`)
export const saveYpRules = (r: YpRules) => put<YpRules>(`${A}/yp-rules`, r)
export const ypCountries = () => get<{ countries: YpCountry[] }>(`${A}/yp-countries`).then(r => r.countries)
export const setYpCountry = (code: string, mode: YpCountryMode) => put(`${A}/yp-countries`, { country_code: code, mode })
// the shops' map (HY45, HY59): source type:<business type>, cat:<mall category> or default; category '' not mapped
export interface YpStoreMapRow { source: string; category: string; name?: string }
export const ypStoreMap = () => get<{ map: YpStoreMapRow[] }>(`${A}/yp-store-map`).then(r => r.map)
export const setYpStoreMap = (source: string, category: string) => put(`${A}/yp-store-map`, { source, category })
// the platform's own entries (HY61)
export const createAdminYp = (v: AdminYpEntryIn) => post<{ id: number; code: string }>(`${A}/yp`, v)
export const editAdminYp = (id: number, v: AdminYpEntryIn) => put<{ id: number; code: string }>(`${A}/yp/${id}`, v)
export const confirmAdminYp = (id: number) => post(`${A}/yp/${id}/confirm`, {})
export const deleteAdminYp = (id: number, note: string) => del(`${A}/yp/${id}?note=${encodeURIComponent(note)}`)
// 黄页 › 导入 (YY65): merge into the entry it is (filling in what that lacks), put it in as its own, or drop it
export const adminYpHeld = (status: string, offset: number) => get<{ held: AdminYpHeld[]; more: boolean }>(`${A}/yp-imports?status=${status}&offset=${offset}`)
export const mergeYpHeld = (id: number, code: string, note: string) => post<{ merged: { code: string; filled: string[] } }>(`${A}/yp-imports/${id}/merge`, { code, note })
export const createYpHeld = (id: number, note: string) => post<{ entry: { id: number; code: string; status: string } }>(`${A}/yp-imports/${id}/create`, { note })
export const dropYpHeld = (id: number, note: string) => post(`${A}/yp-imports/${id}/drop`, { note })
// 常用电话 (HY60)
export const adminYpHotlines = (country = '') => get<{ hotlines: AdminYpHotline[] }>(`${A}/yp-hotlines?country=${encodeURIComponent(country)}`).then(r => r.hotlines)
export const saveYpHotline = (id: number, h: YpHotlineIn) => id ? put<AdminYpHotline>(`${A}/yp-hotlines/${id}`, h) : post<AdminYpHotline>(`${A}/yp-hotlines`, h)
export const checkYpHotline = (id: number) => post<AdminYpHotline>(`${A}/yp-hotlines/${id}/check`, {})
export const deleteYpHotline = (id: number) => del(`${A}/yp-hotlines/${id}`)

extend({
  'ad.yp.nav': ['黄页', 'Directory'],
  'ad.yp.intro': ['大家登记的商家、个人服务和机构。审核和举报跟着背后的帖子在审核队列里处理；这里看列表、改分类、挂“平台核实”、收起来、停用登记人，管分类、数字和各国开关。',
    'Businesses, personal services and organisations people list. Checking and reports follow each entry\'s post in the queue; here are the list, moving categories, “verified by us”, putting away, stopping a lister, the categories, the numbers and each country\'s switch.'],
  'ad.yp.t.review': ['待审核', 'To look at'], 'ad.yp.t.reported': ['举报', 'Reported'], 'ad.yp.t.folded': ['收起来的', 'Put away'], 'ad.yp.t.all': ['全部', 'All'],
  'ad.yp.t.flagged': ['报错多的', 'Flagged'], 'ad.yp.t.numbers': ['号码投诉', 'Number complaints'], 'ad.yp.t.claims': ['认领申请', 'Claims'],
  'ad.yp.t.platform': ['平台登的', 'The platform\'s'], 'ad.yp.t.hotlines': ['常用电话', 'Useful numbers'],
  'ad.yp.t.cats': ['分类', 'Categories'], 'ad.yp.t.rules': ['设置', 'Numbers'], 'ad.yp.t.countries': ['各国开关', 'Countries'],
  'ad.yp.q': ['搜名称、黄页码、电话或登记人 @账号', 'Name, code, number or the lister\'s handle'],
  'ad.yp.country': ['国家代码（空 = 全部）', 'Country code (empty: all)'],
  'ad.yp.none': ['这里没有黄页', 'No entries here'], 'ad.yp.more': ['再看 {n} 条', 'Next {n}'],
  'ad.yp.pick_one': ['点左边一条看详情', 'Pick one on the left'],
  'ad.yp.c_name': ['条目', 'Entry'], 'ad.yp.c_why': ['为什么在这里', 'Why here'], 'ad.yp.c_who': ['登记人', 'Lister'], 'ad.yp.c_state': ['状态', 'State'],
  'ad.yp.held': ['先审', 'Checked first'], 'ad.yp.reports': ['举报 {n}', '{n} reports'],
  'ad.yp.st.live': ['已发布', 'Live'], 'ad.yp.st.review': ['待审核', 'To look at'], 'ad.yp.st.paused': ['登记人暂停', 'Paused'],
  'ad.yp.st.folded': ['收起来了', 'Put away'], 'ad.yp.st.removed': ['已拿掉', 'Taken down'], 'ad.yp.st.deleted': ['已删除', 'Deleted'],
  'ad.yp.to_page': ['打开黄页', 'Open its page'], 'ad.yp.to_case': ['去审核队列处理', 'Handle it in the queue'],
  'ad.yp.d.kind': ['种类', 'Type'], 'ad.yp.d.cat': ['分类', 'Category'], 'ad.yp.d.where': ['在哪', 'Where'], 'ad.yp.d.phones': ['电话', 'Numbers'],
  'ad.yp.d.msg': ['社交账号', 'Messaging'], 'ad.yp.d.web': ['网站', 'Website'], 'ad.yp.d.price': ['价钱', 'Prices'], 'ad.yp.d.intro': ['介绍', 'About'],
  'ad.yp.d.made': ['登记于', 'Listed'], 'ad.yp.d.changed': ['改名称或电话', 'Name or number changed'],
  'ad.yp.checked': ['已验证', 'checked'], 'ad.yp.unchecked': ['没验证', 'not checked'],
  'ad.yp.keeper': ['登记人', 'Lister'], 'ad.yp.adder': ['推荐的人', 'Recommended by'],
  'ad.yp.who_line': ['被拿掉 {n} 条', '{n} taken down'],
  'ad.yp.blocked_until': ['{d} 前不能登记', 'May not list before {d}'], 'ad.yp.blocked_forever': ['永久不能登记', 'May never list'],
  'ad.yp.move': ['改分类', 'Move to'], 'ad.yp.verify': ['挂“平台核实”', 'Mark verified by us'], 'ad.yp.unverify': ['取消“平台核实”', 'Unmark verified'],
  'ad.yp.fold': ['收起来', 'Put away'], 'ad.yp.unfold': ['恢复', 'Show again'],
  'ad.yp.why': ['原因（会告诉登记人）', 'Why (the lister is told)'], 'ad.yp.need_why': ['先写原因', 'Say why first'],
  'ad.yp.block7': ['停用 7 天', 'Stop 7 days'], 'ad.yp.block30': ['停用 30 天', 'Stop 30 days'], 'ad.yp.block_forever': ['永久停用', 'Stop for good'],
  'ad.yp.unblock': ['解除停用', 'Lift the stop'], 'ad.yp.block_note': ['停用只是不能登记和修改黄页，点单照常。', 'A stop is from listing and editing only; orders go on.'],
  'ad.yp.block_confirm': ['停用 {name} 的黄页登记？', 'Stop {name} from listing?'],
  'ad.yp.store_entry': ['门店的条目归门店管', 'A store\'s entry is the store\'s'],
  'ad.yp.saved': ['已保存', 'Saved'], 'ad.yp.done': ['好了', 'Done'], 'ad.yp.save': ['保存', 'Save'],
  'ad.yp.talk': ['评论 {n}', '{n} comments'],
  // 报错多的, 号码投诉, 认领申请 (HY33, HY34, HY56, HY58)
  'ad.yp.bar_until': ['黄条挂到 {d}', 'Yellow bar until {d}'],
  'ad.yp.d.flags': ['报错', 'Flags'],
  'ad.yp.status': ['状态', 'Status'],
  'ad.yp.cs.pending': ['等处理', 'Waiting'], 'ad.yp.cs.approved': ['通过了', 'Agreed'], 'ad.yp.cs.rejected': ['没通过', 'Refused'], 'ad.yp.cs.gone': ['被别人认领了', 'Claimed by another'],
  'ad.yp.ns.open': ['等处理', 'Waiting'], 'ad.yp.ns.upheld': ['已拿掉', 'Taken off'], 'ad.yp.ns.rejected': ['没拿掉', 'Kept'],
  'ad.yp.claims_h': ['交照片的认领和“被人抢认领”的申诉。照片和证据在平台客服里，和申请人的会话并排看。', 'Claims with photos and appeals that someone else claimed a place. The photos and proof are in Support, beside each person’s chat.'],
  'ad.yp.numbers_h': ['有人用验证码证明条目上的号码是他的私人号码，号码已经先藏起来。拿掉号码，或者核实不是再显示。', 'Someone proved with our code that a number on an entry is their private one; it is hidden already. Take it off, or show it again if it is not.'],
  'ad.yp.ck.photos': ['交照片认领', 'Claim with photos'], 'ad.yp.ck.appeal': ['申诉被人抢认领', 'Appeal: claimed by another'],
  'ad.yp.role.owner': ['老板', 'Owner'], 'ad.yp.role.manager': ['店长', 'Manager'],
  'ad.yp.claimer_cant': ['现在不能通过：{why}。可以先等一等，或者写原因拒绝。', 'Not to be agreed now: {why}. Wait, or refuse with why.'],
  'ad.yp.cant.YP_BLOCKED': ['申请人被停用了黄页', 'the one who asks is stopped in the directory'],
  'ad.yp.cant.YP_LIMIT': ['申请人自己的条目已经到上限', 'the one who asks keeps as many entries as one may'],
  'ad.yp.cant.YP_OFF': ['这个国家的黄页没开放', 'the directory is not open in its country'],
  'ad.yp.cant.COMMUNITY_GATE': ['申请人还没确认年龄或社区规则', 'the one who asks has not said their age or agreed to the rules'],
  'ad.yp.cant.COMMUNITY_OFF': ['申请人的社区被关掉了', 'the community is switched off for the one who asks'],
  'ad.yp.cant.COMMUNITY_PAUSED': ['社区现在暂停', 'the community is paused'],
  'ad.yp.cant.MUTED': ['申请人被禁言', 'the one who asks is muted'],
  'ad.yp.claimant': ['申请人', 'Asked by'], 'ad.yp.claim_phone': ['店里现在的电话', 'Its number now'], 'ad.yp.claim_note': ['留言', 'Note'],
  'ad.yp.entry_phones': ['条目上的电话', 'Numbers on it'],
  'ad.yp.kept_by': ['现在由 {who} 管，{d} 起', 'Kept by {who} since {d}'],
  'ad.yp.kept_how': ['当时：{how}', 'How: {how}'],
  'ad.yp.ck_how.code': ['用条目上的电话收验证码', 'A code to its number'], 'ad.yp.ck_how.photos': ['交照片', 'Photos'], 'ad.yp.ck_how.appeal': ['申诉', 'An appeal'],
  'ad.yp.to_support': ['看平台客服里的照片', 'See the photos in Support'],
  'ad.yp.approve': ['通过', 'Agree'], 'ad.yp.reject': ['不通过', 'Refuse'],
  'ad.yp.claim_why': ['不通过的原因（会告诉申请人）', 'Why refused (they are told)'],
  'ad.yp.claims_none': ['没有认领申请', 'No claims'], 'ad.yp.numbers_none': ['没有号码投诉', 'No number complaints'],
  'ad.yp.num_who': ['投诉人', 'Complained by'], 'ad.yp.num_verified': ['登记人也验证过这个号码', 'Its lister checked this number too'],
  'ad.yp.uphold': ['拿掉号码', 'Take it off'], 'ad.yp.keep_num': ['不拿掉，再显示', 'Keep and show it again'],
  'ad.yp.num_why': ['原因（不拿掉时会告诉投诉人）', 'Why (told to them if kept)'],
  // categories (HY59)
  // the shops' map (HY45, HY59)
  'ad.yp.map_h': ['店铺分类对照表', 'Stores → categories'],
  'ad.yp.map_note': ['平台门店自动的那一条按这里放进黄页的分类：先看经营类型，再看商城分类，都没对上用最后一行。改了只影响以后新建的，已有的门店在自己后台能改。', 'Where a store\'s automatic listing goes: by its business type, else its mall category, else the last row. A change applies to listings made after; stores move their own in their back office.'],
  'ad.yp.map_next': ['不指定（往下看）', 'Not set (next rule)'],
  'ad.yp.src.type.quick': ['经营类型：快餐小吃', 'Type: fast food'], 'ad.yp.src.type.full': ['经营类型：正餐', 'Type: restaurant'],
  'ad.yp.src.type.tea': ['经营类型：奶茶咖啡', 'Type: tea & coffee'], 'ad.yp.src.type.bakery': ['经营类型：烘焙甜品', 'Type: bakery'],
  'ad.yp.src.type.mart': ['经营类型：超市便利', 'Type: grocery'], 'ad.yp.src.type.hair': ['经营类型：理发', 'Type: hair'],
  'ad.yp.src.type.nails': ['经营类型：美甲美睫', 'Type: nails'], 'ad.yp.src.type.skin': ['经营类型：美容护肤', 'Type: skincare'],
  'ad.yp.src.type.massage': ['经营类型：按摩足疗', 'Type: massage'], 'ad.yp.src.type.pet': ['经营类型：宠物', 'Type: pets'],
  'ad.yp.src.type.photo': ['经营类型：摄影', 'Type: photo'], 'ad.yp.src.type.car': ['经营类型：洗车汽修', 'Type: car care'],
  'ad.yp.src.type.venue': ['经营类型：计时场地', 'Type: timed venue'], 'ad.yp.src.type.fitness': ['经营类型：健身', 'Type: fitness'],
  'ad.yp.src.type.tutor': ['经营类型：课程', 'Type: classes'], 'ad.yp.src.type.service': ['经营类型：上门服务', 'Type: home services'],
  'ad.yp.src.type.parcel': ['经营类型：集运', 'Type: parcel forwarding'],
  'ad.yp.src.cat': ['商城分类：{name}', 'Mall category: {name}'], 'ad.yp.src.default': ['都没对上的', 'Anything else'],
  'ad.yp.cat_h': ['两级分类：小类的“先审 / 只能平台登 / 禁止”决定怎么登。有条目的分类不能删，只能隐藏。', 'Two levels: a category\'s mode says how it is listed. One with entries is hidden, not deleted.'],
  'ad.yp.cm.open': ['正常', 'Open'], 'ad.yp.cm.held': ['先审', 'Checked first'], 'ad.yp.cm.platform': ['只能平台登', 'Platform only'], 'ad.yp.cm.banned': ['禁止', 'Banned'],
  'ad.yp.cat_slug': ['英文代号', 'Slug'], 'ad.yp.cat_zh': ['中文名', 'Chinese name'], 'ad.yp.cat_en': ['英文名', 'English name'],
  'ad.yp.cat_icon': ['图标', 'Icon'], 'ad.yp.cat_sort': ['顺序', 'Order'], 'ad.yp.cat_kinds': ['收哪些', 'Takes'], 'ad.yp.cat_hidden': ['隐藏', 'Hidden'],
  'ad.yp.cat_add': ['加小类', 'Add a category'], 'ad.yp.cat_add_top': ['加大类', 'Add a group'],
  'ad.yp.cat_del': ['删除', 'Delete'], 'ad.yp.cat_del_confirm': ['删除分类 {name}？', 'Delete {name}?'],
  // numbers (HY62)
  'ad.yp.r.max_own': ['顾客同时最多几条自己的', 'Own entries at once'], 'ad.yp.r.newbie_own': ['新号同时最多几条', 'A new account\'s at once'],
  'ad.yp.r.newbie_days': ['注册几天内算新号（没完成过订单）', 'Days an account is new (no order)'],
  'ad.yp.r.adds_day': ['推荐一家每天几家', 'Recommendations a day'], 'ad.yp.r.adds_max': ['推荐一家一共几家', 'Recommendations in all'],
  'ad.yp.r.new_day': ['每个账号每天新登几条', 'New entries a day'], 'ad.yp.r.phone_max': ['同一个电话最多几条', 'Entries per number'],
  'ad.yp.r.codes_day': ['每个号码每天发几次验证码', 'Codes per number a day'], 'ad.yp.r.reveals_day': ['每人每天看几个电话', 'Numbers shown a day'],
  'ad.yp.r.reveals_hour': ['一小时看几个就先停', 'Numbers in an hour before a stop'], 'ad.yp.r.reveal_stop_hours': ['停几小时', 'Hours stopped'],
  'ad.yp.r.confirm_days': ['每几天问一次还在营业', 'Days between “still open?”'], 'ad.yp.r.stale_days': ['不回答几天后排到后面', 'Days unanswered before going last'],
  'ad.yp.r.fold_days': ['再几天收起来', 'More days before put away'], 'ad.yp.r.flag_min': ['几个人报错挂黄条', 'Reports before the yellow bar'],
  'ad.yp.r.flag_days': ['黄条几天不理收起来', 'Days to answer the yellow bar'], 'ad.yp.r.held_recs': ['几个推荐以上改名要先审', 'Recommendations before a new name is checked'],
  'ad.yp.r.age_min': ['登记要满几岁', 'Minimum age to list'], 'ad.yp.r.new_days': ['“附近新登记”算几天', 'Days of “new nearby”'],
  'ad.yp.r.reserved_words': ['冒充词（名称里有就只能平台登，一行一个）', 'Reserved words in a name (one a line)'],
  'ad.yp.r.banned_words': ['不能登的词（一行一个）', 'Banned words (one a line)'],
  'ad.yp.r.held_words': ['先审的词（一行一个）', 'Words checked first (one a line)'],
  'ad.yp.r.homes_words': ['出租出售房子的词，引到“房屋”（一行一个，房产中介分类不管）', 'Words of a home to rent or sell, sent to Homes (one a line; not for agencies)'],
  // countries (HY62)
  'ad.yp.countries_h': ['按国家开放、只能看或关闭黄页。关闭后广场不显示这个频道。', 'Open, read-only or off per country. Off hides the channel.'],
  'ad.yp.k_country': ['国家', 'Country'], 'ad.yp.k_mode': ['黄页', 'Directory'], 'ad.yp.k_entries': ['条目', 'Entries'],
  'ad.yp.m.open': ['开放', 'Open'], 'ad.yp.m.view': ['只能看', 'Read-only'], 'ad.yp.m.off': ['关闭', 'Off'],
  'ad.yp.add_country': ['国家代码', 'Country code'], 'ad.yp.add': ['添加', 'Add'],
  // the platform's own (HY60, HY61)
  'ad.yp.by_platform': ['平台登记', 'Listed by the platform'], 'ad.yp.due_h': ['超过 90 天没核对', 'Not checked for 90 days'],
  'ad.yp.pf.new': ['平台登记', 'List as the platform'],
  'ad.yp.pf.tab_note': ['平台自己登的机构和商家（使领馆、政府机构等），自动挂“平台核实”。每 90 天照官方网站核对一次，最久没核对的排在前面。',
    'Entries the platform listed itself (consulates, government offices…), marked 平台核实. Check each on the official site every 90 days; the longest unchecked come first.'],
  'ad.yp.pf.due': ['超过 90 天没核对', 'Due for a check'], 'ad.yp.pf.checked': ['{d} 核对过', 'Checked {d}'],
  'ad.yp.pf.edit': ['改资料', 'Edit'], 'ad.yp.pf.confirm': ['核对过了，还在', 'Checked: still there'],
  'ad.yp.pf.confirmed': ['已记下今天核对过', 'Marked as checked today'], 'ad.yp.pf.delete': ['删除这条', 'Delete it'],
  'ad.yp.pf.del_confirm': ['删除「{name}」？它的页面会显示已不存在。', 'Delete “{name}”? Its page will say it is gone.'],
  'ad.yp.pf.del_note': ['删除前先在下面“原因”里写上为什么（记进操作记录）。只能删平台自己登的。', 'Write why below first (it goes in the record). Only the platform\'s own can be deleted here.'],
  'ad.yp.pf.new_h': ['平台登记一条', 'List an entry as the platform'], 'ad.yp.pf.edit_h': ['改平台登的资料', 'Edit the platform\'s entry'],
  'ad.yp.pf.cancel': ['取消', 'Cancel'],
  'ad.yp.pf.intro': ['只登机构和商家（个人服务只能本人登）。号码照官方网站核对后再填；保存后自动挂“平台核实”，直接出现，不用审核。',
    'Institutions and businesses only (a person lists their own services). Check the numbers on the official site first; it is marked 平台核实 and out at once.'],
  'ad.yp.pf.kind': ['类型', 'Kind'], 'ad.yp.pf.extra': ['另外的分类', 'Also in'], 'ad.yp.pf.name': ['名称', 'Name'], 'ad.yp.pf.tagline': ['一句话', 'One line'],
  'ad.yp.pf.where': ['在哪儿办', 'Where'], 'ad.yp.pf.pm.shop': ['有地址', 'At an address'], 'ad.yp.pf.pm.visit': ['上门', 'Goes to people'],
  'ad.yp.pf.pm.online': ['线上办', 'Online'], 'ad.yp.pf.visit': ['上门范围', 'How far'], 'ad.yp.pf.visit_city': ['全城', 'The whole city'],
  'ad.yp.pf.at': ['地图上的位置（纬度, 经度）', 'On the map (lat, lng)'], 'ad.yp.pf.pick': ['地图上选', 'Pick on the map'],
  'ad.yp.pf.at_note': ['城市按这个位置定；有地址的会显示在地图上。', 'The city comes from it; one at an address is shown on the map.'],
  'ad.yp.pf.at_bad': ['位置要写成“纬度, 经度”，或者在地图上选', 'Type the place as “lat, lng”, or pick it on the map'],
  'ad.yp.pf.same_week': ['周一到周五一样', 'Same Monday to Friday'], 'ad.yp.pf.langs': ['会说的语言', 'Languages'],
  'ad.yp.pf.note_ph': ['比如：照使馆官网核对', 'e.g. checked on the embassy\'s site'], 'ad.yp.pf.create': ['登记并发布', 'List it'],
  'ad.yp.pf.verified': ['保存后挂“平台核实”，今天算核对过。', 'It is marked 平台核实, checked today.'],
  'ad.yp.hl.intro': ['按国家（或某个城市）编的报警、急救、使领馆领事保护电话，显示在黄页首页（全国的在前）。每 90 天照官方网站核对一次，到期的标红。',
    'Police, ambulance and consular numbers for a country (or one city), shown on the directory\'s first page, the country\'s first. Check each on the official site every 90 days; due ones are red.'],
  'ad.yp.hl.add': ['加一个电话', 'Add a number'], 'ad.yp.hl.city': ['城市', 'City'], 'ad.yp.hl.whole': ['全国', 'Whole country'],
  'ad.yp.hl.name_zh': ['名称（中文）', 'Name (Chinese)'], 'ad.yp.hl.name_en': ['名称（英文）', 'Name (English)'],
  'ad.yp.hl.note_zh': ['说明（中文）', 'Note (Chinese)'], 'ad.yp.hl.note_en': ['说明（英文）', 'Note (English)'],
  'ad.yp.hl.phone': ['电话（照拨的写）', 'Number (as dialled)'], 'ad.yp.hl.source': ['在哪儿核对的（官方网页）', 'Where it was checked (official page)'],
  'ad.yp.hl.source_link': ['来源', 'Source'], 'ad.yp.hl.checked_box': ['我刚照官方网站核对过', 'I just checked it on the official site'],
  'ad.yp.hl.checked': ['核对日期', 'Checked'], 'ad.yp.hl.due': ['超过 90 天，该核对了', 'Over 90 days: check it'],
  'ad.yp.hl.check': ['核对过了', 'Checked'], 'ad.yp.hl.checked_now': ['已记下今天核对过', 'Marked as checked today'],
  'ad.yp.hl.edit': ['改', 'Edit'], 'ad.yp.hl.del_confirm': ['删除「{name}」？', 'Delete “{name}”?'],
  // put in by the platform's keys (docs/OPS_API_DESIGN.md YY63–YY67)
  'ad.yp.t.imported': ['待核实', 'To check'], 'ad.yp.t.imports': ['导入', 'Imports'],
  'ad.yp.im.tab_note': ['运营接口导入、还没人认领的条目：还没核实的，和核实过但超过 180 天的。打电话或去现场核对后点“核实无误”，页面上就从“平台整理 · 待商家确认”变成“平台核实”。',
    'Entries the operations API put in that nobody claimed: those not checked yet, and those checked over 180 days ago. Call or visit, then tap “Checked”: the page then says “Verified by us” instead of “Put together by us · owner to confirm”.'],
  'ad.yp.im.by': ['接口导入', 'Put in by the API'],
  'ad.yp.im.h': ['接口导入 · 平台整理', 'Put in by the API'],
  'ad.yp.im.unchecked': ['还没人核实，页面上标“平台整理 · 待商家确认”', 'Not checked yet: its page says “Put together by us · owner to confirm”'],
  'ad.yp.im.due': ['超过 180 天没核实', 'Not checked for over 180 days'],
  'ad.yp.im.checked': ['{d} 核实过，页面上挂“平台核实”', 'Checked {d}: its page says “Verified by us”'],
  'ad.yp.im.confirm': ['核实无误', 'Checked'], 'ad.yp.im.again': ['又核实了一次', 'Checked again'],
  'ad.yp.im.confirmed': ['已核实，页面上挂“平台核实”', 'Checked: its page says “Verified by us”'],
  'ad.yp.im.note': ['核实是打电话或去现场确认名称、地址、电话都对。老板认领后归老板管，这里就不再出现。', 'Checking means calling or going there to see the name, address and number are right. Once its owner claims it, it is theirs and leaves this tab.'],
  // 黄页 › 导入 (YY65)
  'ad.yp.ip.note': ['运营接口导入时查到可能已经有了的（同一个电话，或名称相近而且在 100 米内）：合并进已有的那一条只补它缺的资料，不改已有的；不是同一家就照样导入；不要了就丢掉。',
    'What the operations API put in that may be there already (the same number, or a like name within 100 m): merging fills in only what that entry lacks and changes nothing it has; if it is not the same place, put it in as its own; or drop it.'],
  'ad.yp.ip.st.pending': ['等你看', 'Waiting'], 'ad.yp.ip.st.merged': ['合并了', 'Merged'], 'ad.yp.ip.st.created': ['照样导入了', 'Put in'], 'ad.yp.ip.st.dropped': ['丢掉了', 'Dropped'],
  'ad.yp.ip.c_in': ['导入的', 'Put in'], 'ad.yp.ip.c_same': ['可能就是这一条', 'May be this one'], 'ad.yp.ip.c_why': ['为什么像', 'Why'],
  'ad.yp.ip.why.phone': ['同一个电话', 'Same number'], 'ad.yp.ip.why.name': ['名称相近，100 米内', 'A like name within 100 m'],
  'ad.yp.ip.claimed': ['已认领', 'Claimed'], 'ad.yp.ip.unclaimed': ['没人认领', 'Unclaimed'],
  'ad.yp.ip.merge': ['合并补资料', 'Merge in'], 'ad.yp.ip.create': ['不是同一家，照样导入', 'Not the same: put it in'], 'ad.yp.ip.drop': ['丢掉', 'Drop'],
  'ad.yp.ip.note_ph': ['备注（可不填，记进操作记录）', 'A note (may be empty; it goes in the record)'],
  'ad.yp.ip.merged': ['合并进 {code}，补上了：{what}', 'Merged into {code}; filled in: {what}'], 'ad.yp.ip.merged_none': ['合并进 {code}，它的资料都有了，没补什么', 'Merged into {code}; it had it all, nothing filled in'],
  'ad.yp.ip.created': ['照样导入了，黄页码 {code}', 'Put in as {code}'], 'ad.yp.ip.dropped': ['丢掉了', 'Dropped'],
  'ad.yp.ip.drop_q': ['丢掉「{name}」？接口那边这一条就算没导入。', 'Drop “{name}”? For the API it was never put in.'],
  'ad.yp.ip.f.phones': ['电话', 'number'], 'ad.yp.ip.f.website': ['网站', 'website'], 'ad.yp.ip.f.tagline': ['一句话', 'one line'], 'ad.yp.ip.f.intro': ['介绍', 'about'],
  'ad.yp.ip.f.hours': ['营业时间', 'hours'], 'ad.yp.ip.f.langs': ['语言', 'languages'], 'ad.yp.ip.f.messengers': ['聊天软件', 'messengers'],
  'ad.yp.ip.f.price_note': ['价格说明', 'prices'], 'ad.yp.ip.f.address': ['地址', 'address'], 'ad.yp.ip.f.extra': ['另外的分类', 'other categories'],
  'ad.yp.ip.key': ['密钥：{name}', 'Key: {name}'], 'ad.yp.ip.job': ['任务 #{id}', 'Job #{id}'],
  'ad.yp.ip.decided': ['{who} {d}', '{who} {d}'],
  'ad.yp.ip.none': ['没有等你看的。', 'Nothing waiting.'], 'ad.yp.ip.none_done': ['还没有。', 'None yet.'],
})
