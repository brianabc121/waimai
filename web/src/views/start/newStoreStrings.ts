// A new store's words (docs/MERCHANT_SIGNUP_DESIGN.md §8): its limits while
// it is new, opening when the platform has to agree, and a store archived
// because it never opened.
import { extend, intlTag } from '../../i18n'

extend({
  'ns.archived': ['店铺很久没有开始营业，已经自动归档，顾客看不到。恢复后接着准备开店就行。', 'The store never opened, so it was archived and customers cannot see it. Bring it back to carry on getting ready.'],
  'ns.archived_staff': ['店铺已归档，请店主恢复。', 'The store is archived. The owner can bring it back.'],
  'ns.restore': ['恢复店铺', 'Bring it back'],
  'ns.ask_btn': ['申请开始营业', 'Ask to open'],
  'ns.ask_hint': ['现在开始营业要平台同意。点下面的按钮申请，平台看过就替你打开，结果会发到“平台消息”。', 'Opening needs the platform\'s agreement for now. Ask below: once the platform has looked, it opens the store and tells you in Platform messages.'],
  'ns.asked': ['已申请开始营业，等平台同意。同意后顾客马上就能下单。', 'You asked to open. Customers can order as soon as the platform agrees.'],
  'ns.title': ['新店期，到 {day}', 'New store until {day}'],
  'ns.hint': ['新开的店有一段新店期，下面几项有限额。平台看过没问题会提前结束。', 'A new store has a few limits for its first weeks. They end early once the platform has looked at the store.'],
  'ns.l.sms': ['店铺发给顾客的短信每天 {n} 条，今天已发 {used} 条', 'Texts to customers: {n} a day, {used} sent today'],
  'ns.l.vision': ['拍价目表识别每天 {n} 张', 'Reading price lists from pictures: {n} a day'],
  'ns.l.staff': ['员工账号最多 {n} 个，已有 {used} 个', 'Staff accounts: up to {n}, {used} so far'],
  'ns.l.upload': ['上传的图片和视频共 {n} MB，已用 {used} MB', 'Pictures and videos: {n} MB in all, {used} MB used'],
  'ns.l.stored': ['不能开“充值送”，也不能给会员充值', 'No top-up offers or member top-ups'],
})

// newDay is the last day of a store's time as new, in the page's language.
export function newDay(iso: string): string {
  return new Date(iso).toLocaleDateString(intlTag())
}
