// What went wrong with a meetup, in words (docs/MEETUP_DESIGN.md): apart from
// meetups.ts, because it also says what a group and a class say, and with it
// every channel's cards carried the code of both (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP17).
import { ApiError } from './api'
import { classErr } from './classes'
import { extend, t } from './i18n'
import { blockedText } from './meetups'
import { ownError } from './ownGroups'
import { plazaError } from './plaza'

export function meetupError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'MEETUP_NOT_FOUND': case 'NOT_FOUND': return t('hz.e.gone')
    case 'MEETUP_GROUPS_ONLY': return t('hz.e.groups')
    case 'MEETUP_NOT_HOST': return t('hz.e.not_host')
    case 'MEETUP_OVER': return t('hz.e.over')
    case 'MEETUP_CLOSED': return t('hz.e.closed')
    case 'MEETUP_STARTED': return t('hz.e.started')
    case 'MEETUP_NOTES': return t('hz.e.notes')
    case 'MEETUP_OFF': return t('hz.e.off')
    case 'MEETUP_ASK_CONTACT': return t('hz.e.ask')
    case 'MEETUP_LIMIT': return t(d.newbie ? 'hz.e.limit_new' : 'hz.e.limit', { n: d.max ?? 0 })
    case 'MEETUP_BLOCKED': return d.until ? blockedText(String(d.until)) : t('hz.e.blocked')
    case 'KINDNESS': return t('fd.kind_title')
    case 'MEETUP_FORBIDDEN': return t('hz.e.forbidden', { word: String(d.word ?? '') })
    case 'MEETUP_STORE': return t('hz.e.store')
    case 'MEETUP_HOST': return t('hz.e.host')
    case 'MEETUP_NOT_LET_IN': return t('hz.e.not_let_in')
    case 'MEETUP_ANSWERS': return t('hz.e.answers')
    case 'MEETUP_PERSON': return t('hz.e.person')
    case 'MEETUP_FULL': return t('hz.e.full')
    case 'MEETUP_FIXED': return t('hz.e.fixed')
    case 'MEETUP_NARROWER': return t('hz.e.narrower')
    case 'MEETUP_FEWER': return t('hz.e.fewer')
    case 'MEETUP_MORE_NEEDED': return t('hz.e.more_needed')
    case 'MEETUP_EARLIER': return t('hz.e.earlier')
    case 'MEETUP_TOO_LATE': return t('hz.e.too_late')
    case 'MEETUP_MOVES': return t('hz.e.moves')
    case 'MEETUP_ON': return t('hz.e.on')
    case 'MEETUP_TOO_FEW': return t('hz.e.too_few')
    case 'MEETUP_EXTENDED': return t('hz.e.extended')
    case 'MEETUP_NOT_LINK': return t('hz.e.not_link')
    case 'MEETUP_POST': return t('hz.e.post')
    case 'MEETUP_CHECKIN_SHUT': return t('hz.e.checkin_shut')
    case 'MEETUP_CHECKIN_OFF': return t('hz.e.checkin_off')
    case 'MEETUP_CHECKIN_CODE': return t('hz.e.checkin_code')
    case 'MEETUP_NOT_GOING': return t('hz.e.not_going')
    case 'MEETUP_NOSHOW_SHUT': return t('hz.e.noshow_shut')
    case 'MEETUP_ARRIVED': return t('hz.e.arrived')
    case 'MEETUP_PASS': return t('hz.e.pass')
    case 'MEETUP_NOSHOW_DONE': return t('hz.e.noshow_done')
    case 'MEETUP_NOSHOW_SAID': return t('hz.e.noshow_said')
    case 'MEETUP_SHOTS': return t('hz.e.shots', { n: d.max ?? 0 })
    case 'MEETUP_NO_SHOT': return t('hz.e.no_shot')
    case 'MEETUP_AGAIN': return t('hz.e.again')
    case 'MEETUP_SERIES_DONE': return t('hz.e.series_done')
    case 'MEETUP_GROUP_STORE': return t('hz.e.group_store')
    case 'MEETUP_GROUP_LINK': case 'MEETUP_GROUP_OWNER': return t('hz.e.group_fixed')
    case 'MEETUP_GROUP_KEEP': return t('hz.e.group_keep')
    case 'MEETUP_GROUP_NONE': return t('hz.e.group_none')
    case 'MEETUP_PRE_OUT': return t('hz.e.pre_out')
    case 'MEETUP_PRE_FULL': return t('hz.e.pre_full')
    case 'MEETUP_PRE_MANY': return t('hz.e.pre_many', { n: d.limit ?? 0 })
    case 'MEETUP_CHECKIN_TAKEN': return t('hz.e.checkin_taken')
    case 'MEETUP_COUPON_CHECKIN': return t('hz.e.coupon_checkin')
    case 'JOIN_WAIT': case 'GROUP_BANNED': case 'NOT_MEMBER': return ownError(e)
    case 'OWN_GROUP_LIMIT': case 'GROUPS_CLOSED': case 'GROUP_BLOCKED': return ownError(e)
    case 'DAILY_LIMIT': if (d.what === 'meetups') return t('hz.e.daily', { n: d.limit ?? 0 }); break
    // a store's (§9)
    case 'MEETUP_PROMO': return t('hz.e.promo')
    case 'MEETUP_STORE_PLACE': return t('hz.e.store_place')
    case 'MEETUP_GOODS': return t('hz.e.goods')
    case 'MEETUP_COUPON': return t('hz.e.coupon')
    case 'MEETUP_GO_CODE': return t('hz.e.go_code')
    case 'MEETUP_NO_FANS': return t('hz.e.no_fans')
    case 'MEETUP_CLASS': return t('hz.e.class_fixed')
    case 'MEETUP_CLASS_HERE': return t('hz.e.class_here')
    case 'MEETUP_CLASS_TAKEN': return t('hz.e.class_taken')
    case 'MEETUP_CLASS_UNKNOWN': return t('hz.e.class_unknown')
    case 'MEETUP_CLASS_OFF': return t('hz.e.class_off')
    case 'MEETUP_CLASS_DESK': return t('hz.e.class_desk')
    case 'CHECKIN_CLASS': return t('hz.e.checkin_class')
    case 'BRAND_UNKNOWN': return t('hz.e.brand')
  }
  // a class's seat (HZ51): the class's own words
  if (e.code.startsWith('CLASS_') || e.code === 'ITEM_UNAVAILABLE' || e.code === 'TOO_MANY_BOOKINGS' || e.code === 'TOO_FAR') return classErr(e)
  return plazaError(e)
}

extend({
  'hz.e.gone': ['活动不存在或已删除', 'No such event'], 'hz.e.groups': ['这是群里的活动，你看不到', 'This event is for some groups only'],
  'hz.e.not_host': ['只有发起人能这么做', 'Only its host can do this'], 'hz.e.over': ['活动已结束或已取消', 'The event is over or called off'],
  'hz.e.closed': ['报名已截止', 'Sign-ups are closed'], 'hz.e.started': ['活动已经开始了', 'It has started'],
  'hz.e.notes': ['先看一遍发起人须知', 'Read “Before you host” first'], 'hz.e.off': ['这里暂时不能发起活动', 'Events cannot be started here'],
  'hz.e.ask': ['报名问题不要问联系方式和证件', 'Do not ask for numbers or ID papers'], 'hz.e.limit': ['同时最多 {n} 个还没结束的活动', 'At most {n} events to come at once'],
  'hz.e.limit_new': ['新号同时最多 {n} 个活动', 'A new account hosts {n} event at a time'],
  'hz.e.forbidden': ['这类活动不能在这里办（{word}）', 'This kind of event may not be held here ({word})'], 'hz.e.store': ['这家店不能选', 'That store cannot be picked'],
  'hz.e.host': ['你是发起人', 'You host it'], 'hz.e.not_let_in': ['发起人没有通过你的报名', 'The host did not let you in'],
  'hz.e.answers': ['先回答发起人的问题', 'Answer the host\'s questions first'], 'hz.e.person': ['这个人不在活动里', 'They are not in this event'],
  'hz.e.full': ['人满了，先把人数加大', 'It is full; take more people first'],
  'hz.e.fixed': ['有人报名以后，分类、地点类型、带朋友不能改', 'With people signed up, the kind, the kind of place and friends stay'],
  'hz.e.narrower': ['谁能看到只能放宽', 'Who sees it can only get wider'], 'hz.e.fewer': ['最多几人只能加大', 'It can only take more people'],
  'hz.e.more_needed': ['至少几人只能减小', 'It can only need fewer people'], 'hz.e.earlier': ['截止时间只能延后', 'The deadline can only be put off'],
  'hz.e.too_late': ['开始前 2 小时内不能改时间地点', 'Time and place stay within 2 hours of the start'],
  'hz.e.moves': ['时间地点已经改过 2 次', 'Time and place were changed twice already'], 'hz.e.on': ['已经成行了', 'It is on already'],
  'hz.e.too_few': ['至少要 3 人', 'An event is for 3 people at least'], 'hz.e.extended': ['截止时间已经延长过一次', 'The deadline was put off once already'],
  'hz.e.not_link': ['只有“拿到链接的人”的活动能换链接', 'Only an event for those with its link gets a new link'],
  'hz.e.post': ['活动帖跟着活动走，要改就改活动', 'The event\'s post goes with it; change the event'],
  'hz.e.daily': ['今天发起的活动到上限了（{n} 个）', 'You started {n} events today, the most'],
  'hz.e.checkin_shut': ['签到时间是开始前 1 小时到结束后 24 小时', 'Check-in is from an hour before the start to a day after the end'],
  'hz.e.checkin_off': ['这个活动没开签到', 'This event has no check-in'],
  'hz.e.checkin_code': ['签到码过期了，再扫一次发起人的码', 'The code is old. Scan the host\'s code again'],
  'hz.e.not_going': ['只有已报名的人能签到', 'Only people going can check in'],
  'hz.e.noshow_shut': ['结束后 24 小时内才能标“没来”', 'No-shows are marked within a day after the end'], 'hz.e.arrived': ['这个人已经签到了', 'They checked in'],
  'hz.e.pass': ['没有人是这个签到码', 'Nobody going has this code'], 'hz.e.noshow_said': ['已经说明过了，或者超过了 7 天', 'Said already, or 7 days went by'],
  'hz.e.noshow_done': ['平台已经处理过这一条“没来”了，不能再改', 'The platform has already looked at this no-show; it stays as decided'],
  'hz.e.shots': ['一场活动每人最多发 {n} 条照片，先删掉一条再发', 'One person shares at most {n} photo posts of an event. Delete one first'],
  'hz.e.no_shot': ['去了的人和发起人才能晒，结束后 30 天内', 'Those who went and the host share photos, within 30 days of the end'],
  'hz.e.again': ['只能再办一次自己发起的、已经结束或取消的活动', 'Only one of yours that is over or called off can be held again'],
  'hz.e.series_done': ['每周重复的场次都开完了', 'All the weeks are out'],
  'hz.e.group_store': ['活动群只给这场活动用：不能设成默认群，也没有群码', "An event group is the event's alone: it cannot be the default and has no group code"],
  'hz.e.group_fixed': ['活动群不能发邀请链接，也不能转让', 'An event group has no invite links and is not handed over'],
  'hz.e.group_keep': ['活动结束后、群解散前才能留下这个群', 'The group is kept after the event and before it closes'],
  'hz.e.group_none': ['这个活动没有活动群', 'This event has no group'], 'hz.e.promo': ['这看起来是优惠，请到“优惠活动”里发', 'This looks like an offer: post it in Offers'],
  'hz.e.store_place': ['商家的活动只能在本店或公共地点', 'A store\'s event is at the store or a public place'],
  'hz.e.goods': ['只能挂本品牌在卖的商品，最多 6 件', 'Only goods the brand sells, 6 at most'],
  'hz.e.coupon': ['这张券不能用：只能选本品牌进行中的领券或粉丝群券', 'Pick a coupon of the brand still being given out'],
  'hz.e.go_code': ['这个拼单不能挂：只能挂自己开着的拼单', 'Only an open group order of your own'], 'hz.e.no_fans': ['本品牌还没有粉丝群', 'The brand has no fan group'],
  'hz.e.class_fixed': ['课程活动的名额到开课前都占着，不能提前成行或延长截止', 'A class\'s places stay taken until it starts'],
  'hz.e.class_taken': ['这节课已经挂在另一个活动上了', 'This session is on another event already'], 'hz.e.class_unknown': ['找不到这节课程场次', 'No such session'],
  'hz.e.class_here': ['你已经到店签到了，要取消名额请找店员', 'You are checked in at the store already: ask its staff to give the seat up'],
  'hz.e.class_off': ['课程活动要在课表里取消那一节，活动会跟着取消', 'Cancel the session in the timetable; the event follows'],
  'hz.e.class_desk': ['课程活动的名单在“服务 → 课程”里管', 'A class\'s people are managed in Services → Classes'],
  'hz.e.checkin_class': ['课程活动在前台给课程签到', 'A class\'s check-in is at the class desk'], 'hz.e.brand': ['这个品牌不能发活动', 'This brand cannot hold events'],
  'hz.e.pre_out': ['你被移出过这个活动群，报名后会自动进群', 'You were let go from this group: sign up and you are in it'],
  'hz.e.pre_full': ['群里还没报名的人满了，报名就能进群', 'The group has as many not signed up as it takes: sign up to come in'],
  'hz.e.pre_many': ['你已经在 {n} 个活动群里还没报名，先报名或退出别的活动群', 'You are in {n} event groups without signing up: sign up or leave one first'],
  'hz.e.checkin_taken': ['已经有人签到了，签到不能关', 'People checked in already: check-in stays on'],
  'hz.e.coupon_checkin': ['送券要签到，先去掉签到送券才能关', 'The coupon is given at check-in: take the coupon off first'],
})
