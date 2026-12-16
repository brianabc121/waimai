// Texts of the platform-wide order number (docs/ORDER_NO_DESIGN.md §8).
// The number itself is never translated: 0–9 in every language.
import { extend } from './i18n'

extend({
  'on.id': ['订单编号', 'Order ID'], 'on.store_no': ['店内单号', 'Store order no.'],
  'on.copy': ['复制', 'Copy'], 'on.copied': ['已复制', 'Copied'],
  'on.search': ['订单编号或尾号 6 位', 'Order ID or its last 6 digits'],
  'on.wrong': ['号码有误，请核对', 'That number is not right. Please check it.'],
  'on.none_whole': ['本店没有这个订单编号', 'No order in this store has this ID'],
  'on.none_tail': ['本店最近 31 天没有这个尾号的订单', 'No order of the last 31 days ends in these digits'],
})
