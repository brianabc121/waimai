// "拼单 07": a 商家拼单's order marked with its number on the kitchen screen
// and its ticket (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ21, SJ26), so the
// bag the kitchen packs is the one its label is for. Small on purpose: the
// kitchen screen and the ticket do not load the run pages' texts.
import { extend, t } from './i18n'

extend({ 'rk.tag': ['拼单 {no}', 'Group order {no}'] })
export const runTag = (o: { group_run_id?: number; run_no?: number }) =>
  o.group_run_id && o.run_no ? t('rk.tag', { no: String(o.run_no).padStart(2, '0') }) : ''
