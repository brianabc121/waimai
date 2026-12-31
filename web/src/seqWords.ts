// Texts of the store's number of the day (docs/ORDER_SEQ_DESIGN.md): the
// number itself is #23 in every language and is never translated.
import { extend } from './i18n'

extend({
  'sq.seq': ['序号', 'No.'],
  'sq.pickup_no': ['取餐号', 'Pickup number'],
  'sq.pickup_wait': ['接单后给你取餐号', 'You get a pickup number once the store accepts'],
  'sq.no_seq': ['还没有序号', 'No number yet'],
  'sq.sort_seq': ['按序号', 'By number'],
  'sq.sort_new': ['按时间', 'By time'],
  'sq.search': ['搜序号、订单号、电话、跑腿的名字或车牌', 'Number, order no., phone, courier or plate'],
  'sq.biz_day': ['营业日 {day}', 'Business day {day}'],
  'sq.set.seq_title': ['每日序号', 'Number of the day'],
  'sq.set.seq_hint': ['店里所有订单（各品牌、平台、商城、代客、堂食）共用一个序号 #1、#2……，接单时拿号，每天这个时间回到 #1；之前的单算前一天',
    'All orders of the store (every brand, platform, mall, staff and table) share one number, #1, #2…, taken when accepted, back to #1 at this time each day; earlier orders count for the day before'],
  'sq.set.next': ['从 {day} 起按 {time} 清零，今天还按 {now}', 'From {day} the count restarts at {time}; today it is still {now}'],
  'sq.set.saved_next': ['已保存：改了清零时间从下一个营业日开始生效，今天的序号接着往下排', 'Saved: the new reset time applies from the next business day, today\'s numbers run on'],
  'sq.set.warn_open': ['{from}–{to} 还在营业，这段时间下的单会从 #1 重新排，建议改到 {to} 以后（最晚 08:00）',
    'The store is still open from {from} to {to}: orders then start again from #1. Better reset after {to} (08:00 at the latest)'],
  'sq.set.open': ['营业', 'Open'],
  'sq.set.reset_at': ['清零 {time}', 'Reset {time}'],
})
