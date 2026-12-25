// A store's meetups in the back office, 市场营销 → 活动召集 (docs/MEETUP_DESIGN.md
// §9, 效果图 07): its list by tab, what may hang on one (coupons, a class's
// sessions, its group orders, its fans' group), starting and changing one,
// what it brought, and customers' meetups held at the store (HZ49). The
// host's tools (its list of people, checking in, calling off) are the
// customer's with the store's path (meetups.ts, bid). Texts are hz.sm.*.
import { ref } from 'vue'
import { get, newKey, post, put } from './api'
import { extend } from './i18n'
import type { MeetupCard, MeetupGroupPeople, MeetupIn, SavedMeetup } from './meetups'
import type { OwnRequest } from './ownGroups'

export const STORE_MEETUP_TABS = ['open', 'on', 'done', 'cancelled', 'here'] as const
export type StoreMeetupTab = typeof STORE_MEETUP_TABS[number]
export interface StoreMeetupList { meetups: MeetupCard[]; here_new: number }
// HZ48: read now, nothing kept
export interface MeetupStats {
  views: number; opens: number; going: number; interested: number; arrived: number; coupons: number; used: number
  buyers: number; orders: number; amount: number; currency: string
}
export interface MeetupPickBatch { id: number; name: string; kind: string; value: number; threshold: number; currency: string; valid_days: number; source: string }
export interface MeetupPickClass { session_id: number; name: string; starts_at: string; ends_at: string; online_seats: number; online: number; price: number; currency: string; staff?: string }
export interface MeetupPickRun { code: string; place_name: string; serve_at: string }
export interface MeetupPicks { brand_id: number; batches: MeetupPickBatch[]; classes: MeetupPickClass[]; runs: MeetupPickRun[]; fans: boolean }

const S = (bid: number) => `/merchant/branches/${bid}`
const B = (bid: number) => `${S(bid)}/meetups`
export const storeMeetups = (bid: number, tab: StoreMeetupTab) => get<StoreMeetupList>(`${B(bid)}?tab=${tab}`)
export const storeMeetupPicks = (bid: number, brand = 0) => get<MeetupPicks>(`${S(bid)}/meetup-picks?brand=${brand}`)
export const storeCreateMeetup = (bid: number, m: MeetupIn, key = newKey()) => post<SavedMeetup>(B(bid), m, { 'Idempotency-Key': key })
export const storeEditMeetup = (bid: number, id: number, m: MeetupIn) => put(`${B(bid)}/${id}`, m)
export const storeMeetupStats = (bid: number, id: number) => get<MeetupStats>(`${B(bid)}/${id}/stats`)
export const storeMeetupFeed = (bid: number, id: number) => post<{ feed: string }>(`${B(bid)}/${id}/feed`, {}, { 'Idempotency-Key': newKey() })
export const storeReportMeetup = (bid: number, id: number, reason: string, note: string) =>
  post(`${B(bid)}/${id}/report`, { reason, note }, { 'Idempotency-Key': newKey() })
// the dot on the menu (HZ49): customers' meetups at the store since it last looked
export const meetupsHereNew = ref(0)
export const storeMeetupBadge = (bid: number) => get<{ here_new: number }>(`${S(bid)}/meetup-badge`)
// its group, the brand's (docs/MEETUP_GROUP_DESIGN.md HZ89)
export const setStoreMeetupGroup = (bid: number, id: number, on: boolean, how: { ask?: boolean; hours?: number } = {}) =>
  post(`${B(bid)}/${id}/group`, { on, ...how }, { 'Idempotency-Key': newKey() })
export const storeMeetupGroupPeople = (bid: number, id: number) => get<MeetupGroupPeople>(`${B(bid)}/${id}/group/people`)
export const storeMeetupGroupAsks = (bid: number, id: number) => get<{ asks: OwnRequest[] }>(`${B(bid)}/${id}/group/asks`)
export const storeDecideMeetupGroupAsk = (bid: number, id: number, rid: number, approve: boolean) =>
  post(`${B(bid)}/${id}/group/asks/${rid}/${approve ? 'approve' : 'decline'}`, {}, { 'Idempotency-Key': newKey() })
export const storeMeetupsSeen = (bid: number) => post(`${S(bid)}/meetup-seen`, {})

extend({
  'hz.sm.nav': ['活动召集', 'Events'],
  'hz.sm.intro': ['大家到点一起来，人够了就办', 'People come together at a time; it is on once enough sign up'],
  'hz.sm.new': ['发起活动', 'Start an event'], 'hz.sm.edit': ['改活动', 'Change the event'], 'hz.sm.copy': ['复制一个', 'Copy'],
  'hz.sm.crumb': ['活动召集', 'Events'],
  'hz.sm.tab.open': ['报名中', 'Taking sign-ups'], 'hz.sm.tab.on': ['已成行', 'On'], 'hz.sm.tab.done': ['已结束', 'Over'],
  'hz.sm.tab.cancelled': ['已取消', 'Called off'], 'hz.sm.tab.here': ['在本店办的', 'Held here'],
  'hz.sm.none.open': ['还没有报名中的活动。试吃会、新品品鉴、体验课都可以发起一个', 'No events taking sign-ups. A tasting, a launch or a class could be one'],
  'hz.sm.none.on': ['没有已成行的活动', 'No events on'], 'hz.sm.none.done': ['还没有结束的活动', 'No events over yet'],
  'hz.sm.none.cancelled': ['没有取消的活动', 'No events called off'],
  'hz.sm.none.here': ['还没有顾客选本店当活动地点', 'No customer has picked the store for an event yet'],
  'hz.sm.here_note': ['顾客选了本店当地点的活动。能看、能用店铺身份留言（比如“已为大家留好 8 人桌”），不能改、不能取消别人的活动，觉得不合适可以举报', 'Events customers hold at the store. You may look and comment as the store (say, "a table for 8 is ready"), not change or call them off; report one that is not right'],
  'hz.sm.by': ['{name} 发起', 'By {name}'],
  'hz.sm.look': ['看活动', 'View'], 'hz.sm.manage': ['管理', 'Manage'], 'hz.sm.comment': ['以店铺身份留言', 'Comment as the store'],
  'hz.sm.report': ['举报', 'Report'], 'hz.sm.report_send': ['提交举报', 'Send the report'], 'hz.sm.report_done': ['已举报，平台会看', 'Reported. The platform will look'],
  'hz.sm.comment_ph': ['比如：已为大家留好 8 人桌', 'For example: a table for 8 is ready'], 'hz.sm.comment_send': ['发出', 'Send'],
  'hz.sm.comment_done': ['已留言', 'Comment posted'],
  // the form (HZ44–HZ53)
  'hz.sm.f.brand': ['品牌', 'Brand'], 'hz.sm.f.title': ['标题', 'Title'], 'hz.sm.f.cat': ['分类', 'Kind'],
  'hz.sm.f.cat_store_sub': ['试吃、开业、品鉴、体验课', 'Tastings, openings, classes'],
  'hz.sm.f.photos': ['图片', 'Pictures'], 'hz.sm.f.photo_add': ['加图片', 'Add'], 'hz.sm.f.photos_note': ['第一张是封面，不放就用分类的颜色', 'The first is the cover; without one the kind\'s colour shows'],
  'hz.sm.f.when': ['时间', 'When'],
  'hz.sm.f.place': ['地点', 'Where'], 'hz.sm.f.pk.store': ['本店', 'This store'], 'hz.sm.f.pk.public': ['别的地点', 'Somewhere else'],
  'hz.sm.f.pk.public_sub': ['商场快闪、公园', 'A mall pop-up, a park'],
  'hz.sm.f.place_name_ph': ['具体在哪（选填，比如 2 楼包间）', 'Where exactly (optional, say the room upstairs)'],
  'hz.sm.f.place_pub_ph': ['地点名称，比如 Salcedo 周六市集', 'The place\'s name, say Salcedo Saturday Market'],
  'hz.sm.f.people': ['人数', 'People'], 'hz.sm.f.max': ['最多', 'At most'], 'hz.sm.f.min': ['至少几人成行', 'On with at least'],
  'hz.sm.f.plus': ['每人带朋友', 'Friends each'], 'hz.sm.f.close': ['报名截止', 'Sign-ups close'],
  'hz.sm.f.close_at': ['开始前 {n}', '{n} before'],
  'hz.sm.f.fee': ['费用', 'Cost'], 'hz.sm.f.fee_class_sub': ['挂一节课程', 'A class\'s session'],
  'hz.sm.f.fee_note': ['平台不收钱。要收费又要管名额，选“报名就是约名额”，挂一节课程', 'The platform takes no money. To charge and keep places, pick "Booking a place" with a class\'s session'],
  'hz.sm.f.fee_ph': ['费用说明，比如 每人 ₱300，到店付', 'The cost, say ₱300 each, paid at the store'],
  'hz.sm.f.class_pick': ['选一节课程场次', 'Pick a session'],
  'hz.sm.f.class_none': ['还没有能在网上约的课程场次，先去“服务 → 课程”加一节', 'No session to book online yet. Add one in Services → Classes'],
  'hz.sm.f.class_line': ['{when} · {price} · 网上 {seats} 个名额', '{when} · {price} · {seats} online places'],
  'hz.sm.f.class_note': ['顾客点“报名 {price}”就是约这节课的名额，生成服务订单，到店签到后结账。时间、人数跟着这节课；取消、候补、签到照课程现有的规则，活动本身不算钱',
    '"Sign up · {price}" books a place in this class: a service order, paid at the store after checking in. Its time and places are the session\'s; cancelling, the waitlist and checking in go by the class, the event itself takes no money'],
  'hz.sm.f.coupon': ['签到送券', 'Coupon at check-in'], 'hz.sm.f.coupon_on': ['签到时送一张', 'Give one at check-in'],
  'hz.sm.f.coupon_none': ['本品牌还没有进行中的领券活动或粉丝群券，先去“市场营销 → 优惠券”加一张', 'No coupon of the brand is being given out. Add one in Marketing → Coupons'],
  'hz.sm.f.coupon_note': ['只能选本店已有的券；到了才发，每人每个活动一次。券怎么用照券自己的规则，活动不改券、不改订单算钱', 'Only the store\'s own coupons; given on arriving, once each. The coupon keeps its own rules; the event changes no coupon and no order'],
  'hz.sm.f.items': ['挂商品', 'Goods shown'], 'hz.sm.f.items_note': ['活动页“本店推荐”，最多 {n} 件', 'On the event\'s page as the store\'s picks, {n} at most'],
  'hz.sm.f.go': ['挂拼单', 'Group order'], 'hz.sm.f.go_none': ['不挂', 'None'],
  'hz.sm.f.go_note': ['报名的人点进去照拼单的规矩一起点；只能挂本店开着的拼单', 'Those going order together by the group order\'s own rules; only the store\'s open ones'],
  'hz.sm.f.audience': ['谁能看到', 'Who sees it'], 'hz.sm.f.au.public': ['公开', 'Everyone'], 'hz.sm.f.au.groups': ['只发到粉丝群', 'Fans\' groups only'],
  'hz.sm.f.au.link': ['拿到链接的人', 'Those with the link'],
  'hz.sm.f.groups_none': ['本店还没有粉丝群', 'The store has no fans\' group yet'],
  'hz.sm.f.to_feed': ['同时发到动态', 'Also post it in the feed'],
  'hz.sm.f.to_feed_sub': ['不占店铺每天那一条，每品牌每天最多 2 条活动帖', 'Not the store\'s one post a day; 2 event posts a brand a day at most'],
  'hz.sm.f.words': ['发到动态时配的话（选填）', 'Words for the feed (optional)'],
  'hz.sm.f.fans': ['报名成功页给“进店铺粉丝群”', 'Offer the store\'s fans\' group once signed up'],
  'hz.sm.f.fans_none': ['本品牌还没有粉丝群', 'The brand has no fans\' group'],
  'hz.sm.f.checkin': ['当天签到', 'Check in on the day'], 'hz.sm.f.checkin_sub': ['店里出示签到码，顾客扫一下', 'Show a code at the store for those coming to scan'],
  'hz.sm.f.checkin_coupon': ['送券要签到，签到跟着打开', 'The coupon is given at check-in, so check-in is on'],
  // its group (docs/MEETUP_GROUP_DESIGN.md HZ89)
  'hz.sm.f.group': ['活动群', 'Event group'],
  'hz.sm.f.group_on': ['给这场活动开一个群', 'Open a group for this event'],
  'hz.sm.f.group_sub': ['报名的人自动进群，想来的人也能先进群问问；店员在“客户消息”里用店铺身份回', 'Those signed up are in it, and those who want to come may join first to ask; staff answer as the store in Customer messages'],
  'hz.sm.f.group_ask': ['进群要店里同意', 'The store lets people in'],
  'hz.sm.f.group_note': ['活动群不算品牌的粉丝群：没有群码、进群礼和群专享券，活动结束 7 天后解散，不能留下。想长期留住顾客，就勾上面的“进店铺粉丝群”', 'An event group is none of the brand\'s fan groups: no group code, joining gift or group coupons, and it closes 7 days after the event; it cannot be kept. To keep customers for good, tick "Join the store\'s fan group" above'],
  // its group on the manage page
  'hz.sm.g.chat': ['去群里聊', 'Open the chat'],
  'hz.sm.g.count': ['{signed} 人报了名在群里 · {pre} 人还没报名', '{signed} signed up in it · {pre} not yet'],
  'hz.sm.g.ask_on': ['进群要店里同意，没报名的 {h} 小时后移出', 'The store lets people in; those not signed up go after {h} h'],
  'hz.sm.g.ask_off': ['想来的人直接进群，没报名的 {h} 小时后移出', 'Those who want to come join straight in; those not signed up go after {h} h'],
  'hz.sm.g.new': ['新号', 'New'], 'hz.sm.g.no_note': ['没写留言', 'No note'],
  'hz.sm.g.pre': ['还没报名的', 'Not signed up yet'],
  'hz.sm.g.until': ['{at} 前没报名就移出', 'Let go at {at} unless they sign up'],
  'hz.sm.g.ask_to_off': ['改成直接进', 'Let them straight in'], 'hz.sm.g.ask_to_on': ['改成要同意', 'Ask the store first'],
  'hz.sm.g.off': ['关掉活动群', 'Close the group'],
  'hz.sm.g.off_ok': ['关掉以后群就解散了，群里的人都会出群。确定吗？', 'Closing it dissolves the group and everyone leaves it. Close it?'],
  'hz.sm.g.on': ['开活动群', 'Open a group'],
  'hz.sm.g.on_done': ['活动群开好了，报了名的人已经在群里', 'The group is open; those signed up are in it'],
  'hz.sm.g.off_done': ['活动群已关掉', 'The group is closed'],
  'hz.sm.f.intro': ['介绍', 'About'], 'hz.sm.f.intro_ph': ['做什么、适合谁、要带什么', 'What happens, who it suits, what to bring'],
  'hz.sm.f.publish': ['发出活动', 'Publish'], 'hz.sm.f.save': ['保存', 'Save'], 'hz.sm.f.cancel': ['取消', 'Cancel'],
  'hz.sm.f.promo_ask': ['这看起来是优惠。“满减”“第二杯半价”请到“优惠活动”里发。还要发成活动吗？', 'This looks like an offer: those go in Offers. Publish it as an event anyway?'],
  'hz.sm.f.anyway': ['还是发成活动', 'Publish anyway'],
  'hz.sm.f.fixed': ['已经有人报名：时间只能推后、地点只能改近、人数只能加、费用不能改', 'People signed up: the time may move later, the place nearer, places grow; the cost stays'],
  'hz.sm.f.class_fixed': ['课程活动的时间和人数跟着课程场次，要改请到课表里改', 'A class\'s event follows its session: change it in the timetable'],
  'hz.sm.f.preview': ['顾客看到的样子', 'As customers see it'], 'hz.sm.f.preview_sub': ['广场、动态、群里的活动卡', 'Its card in the plaza, the feed and groups'],
  'hz.sm.f.saved': ['已保存', 'Saved'], 'hz.sm.f.published': ['活动已发出', 'The event is out'],
  'hz.sm.f.published_out': ['活动已发出，但没有发到动态：这个品牌今天的活动动态用完了，或者店铺、城市现在不能发。之后可以在这里再点“发到动态”',
    'The event is out, but not in the feed: the brand has used today\'s event posts, or the store or its city cannot post now. Try again here later'],
  'hz.sm.f.published_held': ['活动已发出，动态要等平台先看一下', 'The event is out; the platform checks its post in the feed first'],
  'hz.sm.f.copy_note': ['从“{title}”复制：时间要重新选', 'Copied from "{title}": pick a new time'],
  // its page in the back office
  'hz.sm.m.stats': ['活动数据', 'What it brought'], 'hz.sm.m.views': ['看过', 'Seen'], 'hz.sm.m.opens': ['点开', 'Opened'],
  'hz.sm.m.going': ['报名', 'Signed up'], 'hz.sm.m.interested': ['感兴趣', 'Interested'], 'hz.sm.m.arrived': ['签到', 'Checked in'],
  'hz.sm.m.coupons': ['领券 {got} · 用了 {used}', '{got} coupons · {used} used'],
  'hz.sm.m.buyers_l': ['去了的人下单', 'Went and ordered'],
  'hz.sm.m.buyers': ['{n} 人', '{n} people'], 'hz.sm.m.buyers_sub': ['{days} 天内 {orders} 单 · {amount}', '{orders} orders in {days} days · {amount}'],
  'hz.sm.m.stats_note': ['“下单”是去了的人从活动开始到结束后 7 天在本品牌完成的订单（课程活动不算那节课自己的单），只读不改订单', 'Orders: those who went, at the brand, from its start to 7 days after, finished (not the class\'s own); read only'],
  'hz.sm.m.class': ['收费活动：报名就是约名额', 'Booking a place'],
  'hz.sm.m.class_desk': ['名单和签到在“服务 → 课程”里管：前台给课程签到就是活动签到，取消这节课活动跟着取消', 'Its people and check-in are the class\'s, in Services → Classes; cancelling the session calls the event off'],
  'hz.sm.m.feed_in': ['已发到动态', 'In the feed'], 'hz.sm.m.feed_put': ['发到动态', 'Post in the feed'],
  'hz.sm.m.feed_done': ['已发到动态', 'Posted in the feed'], 'hz.sm.m.feed_held': ['发到动态了，平台先看一下', 'Posted; the platform checks it first'],
  'hz.sm.m.feed_out': ['没有发到动态：这个品牌今天的活动动态用完了，或者店铺、城市现在不能发',
    'Not in the feed: the brand has used today\'s event posts, or the store or its city cannot post now'],
})
