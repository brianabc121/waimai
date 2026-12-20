// The words of a store page opened with the owner's preview link
// (docs/STORE_THEME_DESIGN.md §7.2): the store page's and the table's shells
// show them over the template. Chinese and English here; the other ten
// languages are in locales/*.json.
import { extend } from '../../i18n'

extend({
  'tm.pv.on': ['预览 · 顾客看不到', 'Preview · guests can’t see this'],
  'tm.pv.expired': ['预览链接过期了，这是顾客现在看到的样子', 'This preview link has expired: this is what guests see'],
  'tm.pv.no_order': ['预览里不能下单', 'You can’t order in a preview'],
  'tm.pv.table': ['预览', 'Preview'],
})
