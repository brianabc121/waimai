// 仍然卖 (docs/INVENTORY_DESIGN.md §7.3): staff who may set items sold out
// can still sell what sold out by its stock, on the order pages.
import { extend } from './i18n'

extend({
  'kc.force.ask': ['“{name}”因为库存自动售罄了。仍然卖？账面会变成负数，流水上会记下是你点的。', '"{name}" sold out by its stock. Sell it anyway? The book goes below zero, and the record shows it was you.'],
  'kc.force.again': ['有商品刚刚因为库存卖完了。仍然卖？账面会变成负数，流水上会记下是你点的。', 'Something just sold out by its stock. Sell it anyway? The book goes below zero, and the record shows it was you.'],
  'kc.force.tag': ['售罄 · 仍然卖', 'Sold out · sell anyway'],
  'kc.force.on': ['仍然卖', 'Selling anyway'],
})
