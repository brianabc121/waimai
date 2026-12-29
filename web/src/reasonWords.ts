// The words of ReasonSheet: why staff cancel, reject or close an order.
// No commas inside a reason: the box keeps several of them between commas.
import { extend } from './i18n'

extend({
  'rs.r.customer_asked': ['顾客要求取消', 'Customer asked to cancel'],
  'rs.r.sold_out': ['商品卖完了', 'Sold out'],
  'rs.r.too_busy': ['店里太忙做不过来', 'Too busy to make it'],
  'rs.r.far': ['地址太远送不到', 'Too far to deliver'],
  'rs.r.closing': ['快打烊了', 'Closing soon'],
  'rs.r.no_answer': ['联系不上顾客', 'Cannot reach the customer'],
  'rs.r.duplicate': ['重复下单', 'Ordered twice'],
  'rs.r.wrong_address': ['地址找不到', 'Address not found'],
  'rs.r.refused': ['顾客拒收', 'Customer refused it'],
  'rs.r.not_wanted': ['顾客不要了', 'Customer no longer wants it'],
  'rs.r.guests_left': ['客人走了', 'The guests left'],
  'rs.r.wrong_table': ['开错桌', 'Wrong table'],
  'rs.picks': ['常用原因', 'Common reasons'],
  'rs.required': ['必填', 'Required'], 'rs.optional': ['选填', 'Optional'],
  'rs.ph': ['点上面的常用原因，或者自己写', 'Tap a reason above, or write your own'],
  'rs.ph_own': ['写在这里', 'Write it here'],
  'rs.seen': ['顾客在订单里能看到这个原因', 'The customer sees this reason on their order'],
  'rs.keep': ['再想想', 'Not now'],
  'rs.go_cancel': ['确认取消订单', 'Cancel the order'],
  'rs.go_platform': ['记为平台已取消', 'Mark as cancelled on the platform'],
  'rs.go_reject': ['确认拒单', 'Reject the order'],
  'rs.go_close': ['确认结束订单', 'Close the order'],
  'rs.go_save': ['保存', 'Save'],
  'rs.go_decline': ['确认拒绝', 'Decline'],
  'rs.go_approve': ['下一步：请经理授权', 'Next: ask a manager'],
  'rs.t_resolve': ['售后已处理', 'Settle the request'],
  'rs.t_decline': ['拒绝售后申请', 'Decline the request'],
})
