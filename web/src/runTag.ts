// "拼单 07": a 商家拼单's order marked with its number on the kitchen screen
// and its ticket (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ21, SJ26), so the
// bag the kitchen packs is the one its label is for. Small on purpose: the
// kitchen screen and the ticket do not load the run pages' texts.
import { extend, t } from './i18n'
import { seqText, type SeqOrder } from './seq'

extend({
  'rk.tag': ['拼单 {no}', 'Group order {no}'],
  // the dispatch desk: a run sent to one place goes out as one (SJ27)
  'rk.desk': ['拼单 · {place} · 打包好 {ready}/{total}', 'Group order · {place} · packed {ready}/{total}'],
  'rk.pick': ['选这一批', 'Pick this batch'],
  'rk.split': ['一个骑手拿不下，就勾一部分号派给一个，剩下的派给另一个', 'Too many for one rider? Tick some numbers for one, the rest for another'],
  // the rider at the place (SJ29, SJ30)
  'rk.r.hand': ['顾客报取餐号，对上袋子上的大字就交给他，再点“确认送达”', 'A customer says their number: hand over the bag that shows it, then tap "Confirm delivered"'],
  'rk.r.shelf': ['等满 {n} 分钟还没人来：放到 {shelf}，拍张照，点“放好了”', 'Nobody after {n} minutes: leave it at {shelf}, take a photo, tap "Left it"'],
  'rk.r.wait': ['还要等 {time}', '{time} to wait'],
  'rk.r.photo': ['先拍一张放好的照片', 'Take a photo of it first'],
  'rk.r.leave': ['放好了', 'Left it'],
  'rk.r.back': ['等满 {n} 分钟还没人来：带回店里，点下面“送不了”', 'Nobody after {n} minutes: bring it back and tap "Can\'t deliver" below'],
  'rk.r.no_shelf': ['这个拼单没写放餐处', 'This group order names no place to leave bags'],
  'rk.wait': ['这个拼单还有 {n} 单没打包好（{ready}/{total}），全部打包好才能派', '{n} orders of this group order are not packed yet ({ready}/{total}): it goes out once all are'],
})
// a run that goes to one place: the dispatch desk keeps its orders together
export const dropRun = (o: { group_run_id?: number; run_mode?: string }) => o.run_mode === 'drop' ? o.group_run_id ?? 0 : 0
export const runTag = (o: { run_no?: number | null }) =>
  o.run_no ? t('rk.tag', { no: String(o.run_no).padStart(2, '0') }) : ''
// bagText is what a bag is called on the desk, and in all it says of it: its
// number in the 商家拼单, else the day's (review d70f746 F14-7: the row said
// "拼单 07" and the change dialog "#23" of the same bag)
export const bagText = (o: SeqOrder & { run_no?: number | null }) => runTag(o) || seqText(o)
