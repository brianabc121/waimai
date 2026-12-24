// The names of an order's details that can change after it was placed
// (docs/ORDER_EDIT_DESIGN.md §5): the store's panel and change log, the
// rider's task and the customer's message say them the same way as the
// server's texts (sys.order.field.*).
import { extend, shown, t } from './i18n'

extend({
  'of.customer_name': ['联系人', 'Contact name'],
  'of.contact_phone': ['联系电话', 'Contact phone'],
  'of.contact_wechat': ['微信', 'WeChat'],
  'of.contact_telegram': ['Telegram', 'Telegram'],
  'of.contact_line': ['LINE', 'LINE'],
  'of.contact_whatsapp': ['WhatsApp', 'WhatsApp'],
  'of.address_line': ['送货地址', 'Delivery address'],
  'of.address_unit': ['门牌', 'Unit'],
  'of.address_note': ['怎么走', 'Directions'],
  'of.note': ['订单备注', 'Order note'],
  'of.scheduled_for': ['预约时间', 'Scheduled time'],
  'of.parcel_point': ['自提点', 'Pickup point'],
  // a discount after the rider set off (docs/CASH_CHANGE_DESIGN.md §4.3)
  'of.amount': ['门口要收', 'To collect at the door'],
  // what a delivery platform changes of an order the store delivers (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6)
  'of.deliver_by': ['平台答应的送达时间', 'Time the platform promised'],
  'of.delivery_fee': ['配送费', 'Delivery fee'],
})

export const EDIT_FIELDS = ['customer_name', 'contact_phone', 'contact_wechat', 'contact_telegram', 'contact_line', 'contact_whatsapp',
  'address_line', 'address_unit', 'address_note', 'parcel_point', 'note', 'scheduled_for'] as const

// what changes without the store's panel: a discount on the way, a delivery platform's own changes
const OTHER_FIELDS = ['amount', 'deliver_by', 'delivery_fee']
// the ones whose change is said as money on a line of its own, not as from → to
export const MONEY_FIELDS = ['amount', 'delivery_fee']

// fieldName is one field's name; a field this page does not know shows as it is.
export const fieldName = (f: string) => (EDIT_FIELDS as readonly string[]).includes(f) || OTHER_FIELDS.includes(f) ? t('of.' + f) : f

// fieldNames lists fields (codes, or one comma-separated string of them) the
// way the language lists things.
export function fieldNames(fields: string[] | string): string {
  const list = (typeof fields === 'string' ? fields.split(',') : fields).map(s => s.trim()).filter(Boolean)
  const l = shown.value
  const sep = l === 'zh' || l === 'zh-Hant' || l === 'ja' ? '、' : l === 'ar' ? '، ' : ', '
  return list.map(fieldName).join(sep)
}
