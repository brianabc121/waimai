// A merchant that owes the platform's fee up to its limit can only look
// (docs/PLATFORM_FEE_DESIGN.md §4.8–§4.11): the words of the bar at the
// top of its pages and of the dialog a refused write opens. Which bar shows
// is feeBar.ts; the amounts are the server's (FW10).
import { extend, intlTag, money, t } from './i18n'
import type { FeeBar } from './feeBar'

extend({
  'fw.bar.locked_limit': ['平台服务费已欠 {due}，到了上限 {limit}。现在只能查看；手上的订单和已开的桌可以做完。付清后自动恢复。',
    'You owe {due} in platform service fees, which reached the limit of {limit}. The store can only be looked at now; orders in hand and open tables can be finished. It works again once the fees are paid off.'],
  'fw.bar.locked_overdue': ['有平台服务费拖欠太久没付（现在欠 {due}）。现在只能查看；手上的订单和已开的桌可以做完。付清后自动恢复。',
    'Platform service fees have stood unpaid too long ({due} owed now). The store can only be looked at now; orders in hand and open tables can be finished. It works again once the fees are paid off.'],
  'fw.bar.pass': ['平台已临时放行到 {time}。现在欠 {due}，到时还没付清会再次只能查看。',
    'The platform lets the store work until {time}. You owe {due}: unless it is paid off by then, the store can only be looked at again.'],
  'fw.bar.grace': ['欠费上限现在是 {limit}，你欠 {due}。请在 {time} 前付到上限以下，否则只能查看。',
    'The limit on unpaid fees is {limit} now and you owe {due}. Bring it under the limit before {time}, or the store can only be looked at.'],
  'fw.bar.late': ['最早一笔平台服务费再过 {n} 天还没付清，店铺就只能查看了。现在欠 {due}。',
    'In {n} day(s) the oldest unpaid platform service fee will have stood too long, and the store can only be looked at. You owe {due} now.'],
  'fw.bar.late0': ['最早一笔平台服务费今天就拖满期限了，付清前店铺随时会变成只能查看。现在欠 {due}。',
    'The oldest unpaid platform service fee has stood its full time today: until it is paid off the store may turn look-only at any moment. You owe {due} now.'],
  'fw.bar.warn2': ['平台服务费已欠 {due}，快到上限 {limit} 了。到上限后只能查看，请尽快付款。',
    'You owe {due} in platform service fees, close to the limit of {limit}. At the limit the store can only be looked at: please pay soon.'],
  'fw.bar.warn1': ['平台服务费已欠 {due}，上限是 {limit}。到上限后只能查看。',
    'You owe {due} in platform service fees; the limit is {limit}. At the limit the store can only be looked at.'],
  'fw.bar.go': ['去付款', 'Pay'],
  'fw.bar.ask': ['请联系店主付款', 'Ask the owner to pay'],
  'fw.bar.hq': ['请联系总部老板付款', 'Ask the head office boss to pay'],
  'fw.bar.hide': ['今天不再提醒', 'Hide for today'],
  'fw.bar.work': ['{store} 欠平台服务费，现在只能查看。手上的订单照常做完，新的单和打卡先停。',
    '{store} can only be looked at for unpaid platform service fees. Finish the orders in hand as usual; new orders and clocking in wait.'],
  'fw.dlg.title': ['现在只能查看', 'Look-only for now'],
  'fw.dlg.limit': ['平台服务费已欠 {due}，到了上限 {limit}，所以这一步做不了。', 'You owe {due} in platform service fees, which reached the limit of {limit}, so this cannot be done.'],
  'fw.dlg.overdue': ['有平台服务费拖欠太久没付（现在欠 {due}），所以这一步做不了。', 'Platform service fees have stood unpaid too long ({due} owed now), so this cannot be done.'],
  'fw.dlg.plain': ['商户欠平台服务费到了上限，所以这一步做不了。', 'The merchant owes platform service fees up to its limit, so this cannot be done.'],
  'fw.dlg.still': ['还能做的：查看和导出、把手上的订单和已开的桌做完、给顾客退款、用文字回复顾客、付平台服务费和联系平台。付清后自动恢复。',
    'What still works: looking and exporting, finishing the orders in hand and the open tables, refunding customers, answering customers in text, paying the fees and writing to the platform. Everything works again once the fees are paid off.'],
  'fw.dlg.ok': ['知道了', 'OK'],
})

// feeTime writes when a pass or a grace ends, by the clock the rest of the
// page goes by: the merchant's fee book's, Manila's on the platform's pages.
// By the reader's own, "until 18:00" typed by Manila time read 17:00 once
// saved (review d70f746 F18-24).
export function feeTime(iso: string | undefined, tz: string): string {
  if (!iso) return ''
  return new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: tz })
}

// feeBarText is the bar's sentence.
export function feeBarText(b: FeeBar, tz: string): string {
  const p = { due: money(b.due, b.currency), limit: money(b.limit, b.currency), time: feeTime(b.until, tz), n: b.left ?? 0 }
  switch (b.kind) {
    case 'locked': return t(b.why === 'overdue' ? 'fw.bar.locked_overdue' : 'fw.bar.locked_limit', p)
    case 'late': return t(b.left ? 'fw.bar.late' : 'fw.bar.late0', p)
    default: return t('fw.bar.' + b.kind, p)
  }
}
