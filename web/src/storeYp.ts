// 市场营销 → 黄页 (docs/YELLOW_PAGES_DESIGN.md §11, HY41, HY44–HY49, 效果图
// 07): a store's entries in the directory. Each brand has one of its own
// (auto), kept from the shop; the store adds a line, its languages, a price
// note, pictures, an intro and a website, may switch it off, list up to
// three more of the same shop under other categories, and claim one someone
// else listed of it (the two become one). Its numbers are the last 7 and 30
// days'. Texts are [zh, en] under yp.sm.; the other languages in locales/.
import { del, get, newKey, post, put } from './api'
import { extend } from './i18n'
import type { PostMedia } from './posts'
import type { YpFeed, YpFlags, YpHours, YpSaved, YpState } from './yp'
import './storeYpNav'

export interface YpStats { views: number; reveals: number; navs: number; asks: number; enters: number; orders: number }
export interface StoreYp {
  id: number; code: string; brand_id: number; auto: boolean; name: string; tagline: string; intro: string; price_note: string
  category: string; extra: string[]; langs: string[]; photos: PostMedia[]; messengers: Record<string, string>; website: string
  logo?: string; cover?: string; address: string; phones: string[]; hours: YpHours
  state: YpState; store_paused?: boolean; marks: string[]; recs: number; comments: number; post_id: number
  week: YpStats; month: YpStats
  // the yellow bar and what people said is wrong (HY49)
  flags?: YpFlags
  // its post in the plaza's feed (HY26)
  feed: YpFeed
}
export interface StoreYpBrand { id: number; name: string; extras: number }
export interface StoreYpPage { entries: StoreYp[]; brands: StoreYpBrand[]; extras_max: number; mode: 'open' | 'view' | 'off'; open: boolean }
export interface StoreYpIn {
  brand_id?: number; name?: string; category: string; extra?: string[]; tagline: string; intro: string; price_note: string
  langs: string[]; photos: PostMedia[]; messengers: Record<string, string>; website: string; lang?: string
  to_feed?: boolean
}
// why: phone (the shop's number), near (beside the shop, a name alike), staff (one of the store's people listed it)
export interface StoreYpClaimable { code: string; name: string; address?: string; recs: number; why: 'phone' | 'near' | 'staff' }

const base = (bid: number) => `/merchant/branches/${bid}`
export const storeYps = (bid: number) => get<StoreYpPage>(`${base(bid)}/yp`)
export const setStoreYp = (bid: number, code: string, e: StoreYpIn) => put(`${base(bid)}/yp/${encodeURIComponent(code)}`, e)
export const createStoreYp = (bid: number, e: StoreYpIn, key = newKey()) => post<YpSaved>(`${base(bid)}/yp`, e, { 'Idempotency-Key': key })
export const pauseStoreYp = (bid: number, code: string, off: boolean) => put(`${base(bid)}/yp/${encodeURIComponent(code)}/pause`, { off })
export const deleteStoreYp = (bid: number, code: string) => del(`${base(bid)}/yp/${encodeURIComponent(code)}`)
export const storeYpClaimables = (bid: number, brand: number) =>
  get<{ entries: StoreYpClaimable[] }>(`${base(bid)}/yp-claimable?brand=${brand}`).then(r => r.entries)
export const claimStoreYp = (bid: number, brand: number, code: string) =>
  post<YpSaved>(`${base(bid)}/yp-claim`, { brand_id: brand, code })
// what people said is wrong (HY49): 还在营业, a flag set aside (a store's address and hours are its shop's); the menu's number
export const confirmStoreYp = (bid: number, code: string) => put(`${base(bid)}/yp/${encodeURIComponent(code)}/confirm`, {})
// 发到动态 after it was listed, once: the store's plaza post of the day (HY26)
export const storeYpToFeed = (bid: number, code: string) => post<{ feed: 'in' | 'held' }>(`${base(bid)}/yp/${encodeURIComponent(code)}/feed`, {})
export const settleStoreYpFlag = (bid: number, code: string, id: number) => put(`${base(bid)}/yp/${encodeURIComponent(code)}/flags/${id}`, {})
export { ypFlagged } from './storeYpNav'
// the link the store hands its regulars: the entry, its "推荐这家" at the bottom (HY46)
export const recLink = (code: string) => `${location.origin}/directory/${code}?rec=1`

extend({
  'yp.sm.intro': ['你的店在广场“黄页”里的样子', 'How your store shows in the plaza\'s directory'],
  'yp.sm.not_open': ['门店开始营业以后，每个品牌自动有一条黄页。', 'Once the store opens, each brand gets a directory listing of its own.'],
  'yp.sm.mode_off': ['你的店所在的国家暂时没有开放黄页。', 'The directory is not open in your store\'s country yet.'],
  'yp.sm.mode_view': ['这里的黄页暂时只能看，先不能另登和认领。', 'The directory here is read-only for now: no new listings or claims.'],
  // ① its own
  'yp.sm.own_h': ['自动的那一条', 'Your automatic listing'],
  'yp.sm.own_sub': ['{brand} · 开始营业那天自动有', '{brand} · made the day the store opened'],
  'yp.sm.show': ['在黄页显示', 'Show in the directory'],
  'yp.sm.f.name': ['名称', 'Name'], 'yp.sm.f.category': ['分类', 'Category'], 'yp.sm.f.address': ['地址', 'Address'],
  'yp.sm.f.hours': ['营业时间', 'Hours'], 'yp.sm.f.phone': ['电话', 'Phone'], 'yp.sm.f.marks': ['标记', 'Marks'],
  'yp.sm.synced': ['跟店铺资料同步', 'Follows the store\'s details'],
  'yp.sm.no_phone': ['没写电话（在“设置 → 店铺资料”里填）', 'No phone yet (add it in Settings → Store details)'],
  'yp.sm.hours_day': ['每天 {o}–{c}', 'Every day {o}–{c}'],
  'yp.sm.paused': ['店铺暂停营业时，黄页上写“暂停营业”', 'While the store is paused, the listing says so'],
  'yp.sm.marks_note': ['不用确认还在营业，关店就收起来', 'No need to confirm it is still open; it is put away if the store closes'],
  'yp.sm.sync_tip': ['上面这些在“设置 → 店铺资料”里改，黄页跟着变。下面这些只在黄页里用：', 'Change the above in Settings → Store details and the listing follows. The fields below are for the directory only:'],
  'yp.sm.f.tagline': ['一句话', 'One line'], 'yp.sm.f.langs': ['会说的语言', 'Languages spoken'],
  'yp.sm.f.price': ['价钱说明', 'Price note'], 'yp.sm.f.price_ph': ['比如：人均 ₱350', 'e.g. about ₱350 a person'],
  'yp.sm.f.photos': ['更多照片', 'More photos'], 'yp.sm.photos_max': ['最多 {n} 张', 'Up to {n}'],
  'yp.sm.f.intro': ['介绍', 'About'], 'yp.sm.f.website': ['网站', 'Website'],
  'yp.sm.uploading': ['上传中…', 'Uploading…'],
  'yp.sm.preview': ['预览', 'Preview'], 'yp.sm.save': ['保存', 'Save'],
  'yp.sm.saved': ['保存好了', 'Saved'],
  'yp.sm.saved_before': ['刚才那一次已经登记上了，在下面“另登的”里；要改就点它的“编辑”，不用再登一条。', 'The last try was listed after all: it is among the others below. Change it with its Edit, no need to list it again.'],
 
  'yp.sm.held': ['审核中：改的内容审核通过后大家才看得到', 'Being checked: your changes show once approved'],
  // ② the others
  'yp.sm.extras_h': ['另登的', 'More listings'],
  'yp.sm.extras_sub': ['每个品牌另外最多 {n} 条，要选不同的分类', 'Up to {n} more a brand, each in another category'],
  'yp.sm.extra_new': ['另登一条', 'Add a listing'], 'yp.sm.claim': ['认领一条已有的', 'Claim an existing one'],
  'yp.sm.extra_name': ['名称', 'Name'], 'yp.sm.extra_name_ph': ['比如：马卡蒂小馆 · 宴会和外烩', 'e.g. Makati Kitchen · Banquets & catering'],
  'yp.sm.extra_cat': ['分类', 'Category'], 'yp.sm.pick_cat': ['选一个分类', 'Pick a category'],
  'yp.sm.extra_note': ['地址、营业时间和电话用店铺的；名称、分类和介绍是这一条自己的。', 'It uses the store\'s address, hours and phone; its name, category and words are its own.'],
  'yp.sm.create': ['登记', 'List it'], 'yp.sm.cancel': ['取消', 'Cancel'],
  'yp.sm.extras_none': ['还没有另登的。做宴会外烩、批发这些，可以另登一条放在别的分类里。', 'None yet. Doing catering or wholesale too? List it again in that category.'],
  'yp.sm.st.live': ['已发布', 'Live'], 'yp.sm.st.review': ['审核中', 'Being checked'], 'yp.sm.st.paused': ['已关掉', 'Turned off'],
  'yp.sm.st.folded': ['收起来了', 'Put away'], 'yp.sm.st.removed': ['平台拿掉了', 'Taken down'],
  'yp.sm.folded_store': ['门店还没营业或停用了，黄页先收起来', 'The store is not open or is suspended, so the listing is put away'],
  'yp.sm.recs_comments': ['推荐 {r} · 评论 {c}', '{r} recommend · {c} comments'],
  'yp.sm.edit': ['编辑', 'Edit'], 'yp.sm.off': ['关掉', 'Turn off'], 'yp.sm.on': ['打开', 'Turn on'], 'yp.sm.delete': ['删除', 'Delete'],
  'yp.sm.feed_sub': ['算店铺今天那一条广场动态；今天已经发过的话，这一条先不发，明天可以在这里补发。', 'It is the store’s plaza post of the day; if today’s is out already, it waits and can be posted here tomorrow.'],
  'yp.sm.feed_tip': ['还没发到广场动态，可以补发一次（算店铺今天那一条广场动态）', 'Not in the plaza feed yet; it can be posted once (the store’s plaza post of the day)'],
  'yp.sm.feed_confirm': ['把“{name}”发到广场动态？算店铺今天那一条广场动态，每条只能发一次。', 'Post “{name}” to the plaza feed? It is the store’s plaza post of the day, and each listing goes once.'],
  'yp.sm.feed.in': ['已发到广场动态', 'Posted to the plaza feed'],
  'yp.sm.feed.held': ['店铺的广场动态现在要平台先看一下，看过就出现在动态里', 'The store’s plaza posts are checked first for now; it shows in the feed once checked'],
  'yp.sm.feed.full': ['今天的广场动态已经发过了，这一条明天可以补发', 'Today’s plaza post is out already; post this one tomorrow'],
  'yp.sm.feed.out': ['店铺现在上不了广场，这一条没有发到动态', 'The store cannot post to the plaza now; this one did not go to the feed'],
  'yp.sm.del_confirm': ['删除“{name}”？它的推荐和评论也看不到了。', 'Delete “{name}”? Its recommendations and comments go with it.'],
  'yp.sm.off_confirm': ['关掉以后这一条收起来，推荐和评论都留着，打开就恢复。', 'Turned off, it is put away; its recommendations and comments stay, and turning it on brings it back.'],
  // claiming (HY41)
  'yp.sm.claim_sub': ['网友登过的你们店：认领后和自动的那一条合成一条，推荐和评论都合在一起，资料以店铺为准。', 'Your store, listed by someone else: claimed, it becomes one with your automatic listing, its recommendations and comments joined, the store\'s details kept.'],
  'yp.sm.claim_why.phone': ['电话和店铺一样', 'Same phone as the store'],
  'yp.sm.claim_why.near': ['就在店旁边，名称相近', 'Right by the store, a similar name'],
  'yp.sm.claim_why.staff': ['你们店的人登的', 'Listed by your own staff'],
  'yp.sm.claim_go': ['合成一条', 'Merge'],
  'yp.sm.claim_confirm': ['把“{name}”和自动的那一条合成一条？合了就分不开了。', 'Merge “{name}” into your automatic listing? This cannot be undone.'],
  'yp.sm.claim_done': ['合成好了：“{name}”的推荐和评论都到了自动的那一条', 'Merged: the recommendations and comments of “{name}” are now on your listing'],
  'yp.sm.claim_none': ['没找到像你们店的。电话、位置都对不上的，在那一条的页面上点“这是我的店？认领”。', 'Nothing looks like your store. If the phone and place do not match, use “Is this yours? Claim it” on its page.'],
  'yp.sm.recs_n': ['{n} 推荐', '{n} recommend'],
  // the side: how it looks, its numbers, regulars, comments
  'yp.sm.look_h': ['顾客看到的样子', 'What customers see'], 'yp.sm.look_sub': ['黄页列表里的一行', 'One line of the directory'],
  'yp.sm.stats_h': ['数据', 'Numbers'], 'yp.sm.week': ['最近 7 天', 'Last 7 days'], 'yp.sm.month': ['最近 30 天', 'Last 30 days'],
  'yp.sm.s.views': ['看过', 'Views'], 'yp.sm.s.reveals': ['看电话', 'Saw the number'], 'yp.sm.s.navs': ['点导航', 'Directions'],
  'yp.sm.s.asks': ['咨询', 'Messages'], 'yp.sm.s.enters': ['点“在线点单”进店', 'Opened “Order online”'],
  'yp.sm.s.orders': ['进店后 24 小时内下单', 'Ordered within 24 hours'], 'yp.sm.s.recs': ['推荐', 'Recommend'],
  'yp.sm.stats_note': ['从黄页进店下的单和从广场、商城进店的一样算商城单，平台服务费照现在的规则，黄页本身不收钱。', 'Orders from the directory count as mall orders, like those from the plaza or the mall; the platform service fee follows the usual rules, and the directory itself is free.'],
  'yp.sm.rec_h': ['请老顾客推荐', 'Ask your regulars to recommend you'],
  'yp.sm.rec_note': ['打开就是这一条，底部是“推荐这家”。打印贴在店里、发到粉丝群都行。', 'It opens your listing with “Recommend” at the bottom. Print it for the counter or share it in your fans\' group.'],
  'yp.sm.rec_warn': ['不能给好处换推荐', 'Never reward recommendations'],
  'yp.sm.rec_warn_d': ['（送商品、返现、领券换推荐），查到会挂提醒 90 天、清掉推荐。', '(free goods, cash back or coupons for a recommendation): if found, a warning shows for 90 days and the recommendations are cleared.'],
  'yp.sm.copy': ['复制链接', 'Copy link'], 'yp.sm.copied': ['已复制', 'Copied'], 'yp.sm.qr': ['下载二维码', 'Download QR code'],
  'yp.sm.talk_h': ['评论', 'Comments'], 'yp.sm.talk_none': ['还没有评论', 'No comments yet'],
  'yp.sm.reply': ['以店名回复', 'Reply as the store'], 'yp.sm.reply_ph': ['以店名回复…', 'Reply as the store…'], 'yp.sm.send': ['发送', 'Send'],
  'yp.sm.fold': ['折叠', 'Fold'], 'yp.sm.unfold': ['取消折叠', 'Unfold'], 'yp.sm.report': ['举报', 'Report'],
  'yp.sm.reported': ['收到了，平台会尽快看', 'Thanks, the platform will look soon'],
  'yp.sm.talk_note': ['能回复、折叠、举报，不能删顾客的评论。', 'You can reply, fold and report, never delete a customer\'s comment.'],
  'yp.sm.store_reply': ['店家回复', 'Store reply'],
  // what people said is wrong (HY49)
  'yp.sm.flags_h': ['有人报错', 'People say something is wrong'],
  'yp.sm.flags_sub': ['只有你看得到，不知道是谁报的', 'Only you see these, never who sent them'],
  'yp.sm.bar': ['有人报“{what}”（{days}），顾客现在看到黄条。{d}前点“还在营业”，不然先收起来。', 'People said “{what}” ({days}) and customers see a yellow bar. Tap “Still open” by {d}, or it is folded.'],
  'yp.sm.bar_folded': ['有人报“{what}”没有处理，先收起来了。点“还在营业”马上恢复。', 'People said “{what}” and nobody answered, so it was folded. Tap “Still open” to bring it back.'],
  'yp.sm.still': ['还在营业', 'Still open'],
  'yp.sm.still_done': ['好的，黄条撤了', 'Done: the yellow bar is down'],
  'yp.sm.ignore': ['知道了', 'Got it'],
  'yp.sm.flag_sync': ['地址和营业时间跟着店铺设置，不对请去“店铺设置”里改。', 'The address and hours follow the shop settings: if wrong, change them there.'],
})
