// An order sent back to the kitchen or to packing (退回备餐, 退回到待打包; docs/ORDER_ACTIONS_DESIGN.md §9) is marked on the
// kitchen screen and the workbench until it is packed again, and what was made once already says so: nobody makes
// it twice by mistake. Texts are [zh, en].
import { extend, t, whenText } from './i18n'
import type { Order, OrderItem } from './types'

extend({
  'kb.kitchen': ['退回备餐', 'Sent back'],
  'kb.pack': ['退回重新打包', 'Pack again'],
  'kb.made': ['已做过一次', 'Made once already'],
  'kb.hint_kitchen': ['{s} 退回。标“已做过一次”的先看成品还在不在，别重复做。', 'Sent back {s}. Check whether the dishes marked "made once already" are still there before making them again.'],
  'kb.hint_pack': ['{s} 退回。商品都做好了，只要重新核对打包。', 'Sent back {s}. Everything is made: only check and pack it again.'],
})

export const backTag = (o: Order) => o.sent_back ? t('kb.' + o.sent_back.to) : ''
export const backHint = (o: Order) => o.sent_back
  ? t('kb.hint_' + o.sent_back.to, { s: [whenText(o.sent_back.at, o.timezone), o.sent_back.by].filter(Boolean).join(' ') }) : ''
/** Made once before the order came back, and not ready again yet. */
export const madeBefore = (o: Order, it: OrderItem) => it.prep_status !== 'ready' && !!o.sent_back?.dishes?.includes(it.id)
