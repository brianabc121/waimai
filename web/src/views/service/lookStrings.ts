// The words of a service store's page (docs/SERVICE_STORE_STYLE_DESIGN.md):
// its head, the first free times, the cards of services and people. Texts are
// [zh, en]; the other languages are in locales/*.json.
import { extend } from '../../i18n'

extend({
  'bk.s.tab': ['项目', 'Services'], 'bk.s.tab_classes': ['课表', 'Timetable'], 'bk.s.tab_tables': ['场地', 'Tables'],
  // the head
  'bk.s.times': ['约过 {n} 次', '{n} booked'], 'bk.s.reviews': ['{n} 条评价', '{n} reviews'],
  'bk.s.until': ['到 {time}', 'until {time}'], 'bk.s.hours': ['营业时间 {from}–{to}', 'Hours {from}–{to}'],
  'bk.s.licensed': ['执照已核对', 'Licence checked'], 'bk.s.gender': ['男女{word}可选', 'Choose a man or a woman'],
  'bk.s.at_home': ['上门服务', 'Comes to you'], 'bk.s.pay_after': ['做完再付', 'Pay when it is done'],
  'bk.s.away': ['离你 {d}', '{d} away'], 'bk.s.km': ['{n} 公里', '{n} km'], 'bk.s.m': ['{n} 米', '{n} m'], 'bk.s.call': ['电话', 'Call'], 'bk.s.ask': ['问商家', 'Ask the store'],
  'bk.s.chosen_fee': ['指定{word} +{fee}', 'Choosing your {word} +{fee}'],
  // the first free times
  'bk.s.soonest': ['最早可约', 'Earliest free'], 'bk.s.any_day': ['先挑哪天也行', 'You can pick the day first'],
  'bk.s.from': ['{time} 起', 'from {time}'], 'bk.s.week_full': ['最近 7 天都约满了', 'Fully booked for the next 7 days'],
  // services
  'bk.s.all': ['全部', 'All'], 'bk.s.popular': ['最多人约', 'Most booked'], 'bk.s.h': ['{h} 小时', '{h} h'],
  'bk.s.pick': ['选', 'Pick'], 'bk.s.picked': ['已选', 'Picked'], 'bk.s.more_about': ['看“{name}”的详情', 'More about {name}'],
  'bk.s.length': ['时长', 'Length'], 'bk.s.optional': ['可以不选', 'Optional'], 'bk.s.details': ['详情', 'Details'],
  'bk.s.who': ['谁能做', 'Who does it'], 'bk.s.two': ['{n} 位{word}一起做', '{n} people serve you together'],
  'bk.s.look_on': ['再看看', 'Keep looking'], 'bk.s.pick_this': ['选这个', 'Pick this'], 'bk.s.drop': ['不选了', 'Remove'], 'bk.s.keep': ['就这样', 'Done'],
  'bk.s.search': ['搜项目、{word}', 'Search services or people'], 'bk.s.not_found': ['没有找到“{q}”，换个词试试。', 'Nothing found for “{q}”. Try other words.'],
  // people
  'bk.s.people_n': ['全部 {n} 位', 'All {n}'], 'bk.s.book_them': ['约 TA', 'Book'], 'bk.s.book_name': ['约{name}', 'Book {name}'],
  'bk.s.n_reviews': ['{n} 条', '({n})'], 'bk.s.free': ['最近空档', 'Next free times'], 'bk.s.by_length': ['按 {len}算', 'for {len}'],
  'bk.s.more_times': ['更多', 'More'], 'bk.s.does': ['{name}能做的', 'What {name} does'],
  'bk.s.pick_first': ['先选一个{name}能做的项目。', 'Pick something {name} does first.'],
  'bk.s.not_by': ['“{item}”不是{name}做的，到时候由店里安排别人。', '{name} does not do “{item}”; the store will assign someone else for it.'],
  'bk.s.said': ['顾客怎么说', 'What guests say'],
  // under them
  'bk.s.reviews_h': ['评价', 'Reviews'], 'bk.s.all_n': ['全部 {n} 条', 'All {n}'],
  'bk.s.place': ['店内环境', 'Inside the store'], 'bk.s.photos_n': ['全部 {n} 张', 'All {n} photos'], 'bk.s.photo_at': ['店内照片 {i} / {n}', 'Photo {i} / {n}'],
  'bk.s.know': ['到店须知', 'Before you come'], 'bk.s.know_home': ['上门须知', 'Before we come'],
  'bk.s.k_note': ['提醒', 'Please note'], 'bk.s.k_change': ['改约取消', 'Changes'], 'bk.s.k_pay': ['付款', 'Payment'], 'bk.s.k_room': ['房间', 'Rooms'], 'bk.s.k_confirm': ['确认', 'Confirming'],
  'bk.s.rooms': ['{names}，约的时候可以选。', '{names}. You choose when you book.'],
  // what was picked
  'bk.s.est': ['预计 {amt}，到店付', 'About {amt}, paid at the store'], 'bk.s.est_home': ['预计 {amt}，做完付', 'About {amt}, paid when it is done'],
  'bk.s.side_empty': ['先在左边选项目，再选时间。', 'Pick a service on the left, then a time.'],
  'bk.s.side_note': ['选好时间后再算优惠，不合适随时能改。', 'Offers are worked out once you pick a time.'],
  // a store that only comes to homes (FD21)
  'bk.h.where': ['上门到哪里', 'Where to'], 'bk.h.change': ['换地址', 'Change address'],
  'bk.h.can': ['能上门', 'We can come'], 'bk.h.cannot': ['这里还上不了门，换个地址试试。', 'We do not come here yet. Try another address.'],
  'bk.h.fee': ['上门费 {amt}', 'Visit fee {amt}'], 'bk.h.fee_from': ['上门费 {amt} 起', 'Visit fee from {amt}'], 'bk.h.no_fee': ['不收上门费', 'No visit fee'], 'bk.h.look': ['看看能不能到你那里', 'See if we come to you'],
  'bk.h.area': ['服务 {city} 一带', 'Serves {city} and nearby'],
  // tables, rooms and courts charged by the time (FD23)
  'bk.v.tag_time': ['按时间收钱', 'Charged by the time'], 'bk.v.tag_walk': ['直接来就能开台', 'Just walk in'],
  'bk.v.n_table': ['{n} 张', '{n} tables'], 'bk.v.n_room': ['{n} 间', '{n} rooms'], 'bk.v.n': ['{n} 个', '{n} places'],
  'bk.v.block': ['每 {len}算一次', 'charged every {len}'], 'bk.v.least': ['最少 {len}', 'at least {len}'],
  'bk.v.plain': ['平时', 'Standard'], 'bk.v.peak': ['高峰', 'Peak'],
  'bk.v.every': ['每天', 'Every day'], 'bk.v.workdays': ['工作日', 'Weekdays'], 'bk.v.weekend': ['周末', 'Weekends'],
  'bk.v.grace': ['最后超出 {n} 分钟以内不收', 'Up to {n} min over is free'],
  'bk.v.free': ['现在空 {n}', 'Free now: {n}'], 'bk.v.none_free': ['现在没有空的', 'None free now'],
  'bk.v.ask': ['问店里现在有没有空台', 'Ask the store if one is free'], 'bk.v.ask_hold': ['问店里能不能留位', 'Ask the store to keep one for you'],
  'bk.v.book': ['约时间', 'Book a time'], 'bk.v.by_time': ['按时间收', 'by the time used'], 'bk.v.est': ['按实际用时收，到店付', 'By the time used, paid at the store'],
  'bk.v.k_open': ['开台', 'How it works'], 'bk.v.open': ['到店找店员开台，走的时候按实际用时结账。', 'Ask the staff to open one when you arrive. You pay for the time used when you leave.'],
  'bk.v.k_goods': ['台上可点', 'To order there'],
  // choosing who and when, and confirming (the booking page, and the panel on a computer)
  'bk.p.confirm': ['确认', 'Confirm'], 'bk.p.edit': ['改', 'Change'], 'bk.p.fold': ['收起', 'Close'], 'bk.p.optional': ['可以不填', 'optional'],
  'bk.p.same': ['价钱都一样', 'Same price for everyone'], 'bk.p.none': ['近期约满', 'Fully booked'], 'bk.p.of': ['{name}的空档', 'When {name} is free'],
  'bk.p.soonest': ['最早{when}', 'Earliest {when}'], 'bk.p.n': ['{n} 个', '{n} free'], 'bk.p.left': ['剩 {n} 个', '{n} left'], 'bk.p.still': ['还有 {n} 个', '{n} free'],
  'bk.p.more_days': ['更多日期', 'More days'], 'bk.p.all_full': ['最近两周都约满了。', 'Fully booked for the next two weeks.'],
  'bk.p.night': ['凌晨', 'After midnight'], 'bk.p.am': ['上午', 'Morning'], 'bk.p.pm': ['下午', 'Afternoon'], 'bk.p.eve': ['晚上', 'Evening'],
  'bk.p.gone': ['{time} 没空了，请换一个时间。', '{time} is no longer free. Pick another time.'],
  'bk.p.need': ['还差：{what}', 'Still needed: {what}'], 'bk.p.need_item': ['选一个项目', 'a service'], 'bk.p.need_time': ['选一个时间', 'a time'], 'bk.p.need_address': ['上门地址', 'the address'],
  'bk.p.what': ['约了什么', 'Your booking'], 'bk.p.fill': ['填一下', 'Your details'], 'bk.p.name_need': ['写一个称呼，店里好叫你', 'Write a name the store can call you by'],
  'bk.p.note_ph': ['比如：力道轻一点', 'e.g. a lighter touch'], 'bk.p.go': ['去确认', 'Review and book'], 'bk.p.home_fee': ['上门费看地址，下一步选。', 'The fee for coming depends on the address, chosen next.'],
})
