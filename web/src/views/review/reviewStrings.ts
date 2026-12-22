// The words of writing and deleting a review (docs/STORE_REVIEW_DESIGN.md).
// The names of the scores are the store page's (sf.taste …) and a shipment's
// (jy.rv.speed …): they come along, so that "my reviews" and the order's
// page have them without the store page.
import { extend } from '../../i18n'
import '../storeStrings'
import '../parcel/parcelBrief'

extend({
  'rv.w1': ['很差', 'Very poor'], 'rv.w2': ['较差', 'Poor'], 'rv.w3': ['一般', 'Okay'], 'rv.w4': ['满意', 'Good'], 'rv.w5': ['非常满意', 'Excellent'],
  'rv.tap': ['点星星写评价', 'Tap a star to review'], 'rv.days_left': ['还可以评 {n} 天', 'Days left to review: {n}'],
  'rv.done_on': ['{d} 完成', 'Completed {d}'],
  'rv.alias_note': ['评价显示为“{name}”，不显示你的名字和电话', 'Your review is shown as “{name}”, without your name or phone number'],
  'rv.rule': ['一单只能评价一次，提交后不能修改。之后可以删除，但删除后这一单不能再评价。', 'One review per order, and it cannot be changed once sent. You can delete it later, but then this order cannot be reviewed again.'],
  'rv.sent': ['评价已提交，谢谢', 'Review sent, thank you'],
  'rv.mine': ['我的评价', 'My review'], 'rv.fixed': ['不能修改', 'cannot be changed'],
  'rv.remove': ['删除评价', 'Delete review'], 'rv.remove_short': ['删除', 'Delete'],
  'rv.rm_title': ['删除这条评价？', 'Delete this review?'],
  'rv.rm_1': ['删除后不能恢复，店铺页不再显示这条评价', 'It cannot be brought back, and the store page will no longer show it'],
  'rv.rm_2': ['这一单不能再评价', 'This order cannot be reviewed again'],
  'rv.rm_3': ['店铺的评分会按剩下的评价重新计算', 'The store’s score will be worked out again from the reviews that remain'],
  'rv.rm_keep': ['先不删', 'Keep it'], 'rv.rm_go': ['确认删除', 'Delete it'],
  'rv.removed': ['评价已删除', 'Review deleted'],
  'rv.removed_note': ['你在 {d} 删除了这一单的评价。这一单不能再评价。', 'You deleted the review of this order on {d}. It cannot be reviewed again.'],
  'rv.no_text': ['只打了分，没有写文字', 'Stars only, no written comment'],
  'rv.n_items': ['共 {n} 样', '{n} in all'],
  'rv.about': ['评价来自在本店下过单的顾客，一单只能评一次，显示的是匿名代号。', 'Reviews come from customers who ordered here, one per order, shown under an anonymous name.'],
})
