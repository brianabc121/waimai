// The texts of the system's suggestion and the common sets (docs/
// MERCHANT_FEATURES_DESIGN.md §8, GJ9, GJ10): gjt.* and gjc.*. gjt.w.<why>
// is the reason the server found (internal/app/features_tips.go tipRules),
// {n} and {m} its numbers.
import { extend, t } from '../../i18n'
import { featureName } from '../../officeNav'
import type { FeatureTip } from '../../types'

extend({
  'gjt.title': ['建议打开：{name}', 'Suggested: {name}'],
  'gjt.try': ['{why}：试试{name}', '{why}: try {name}'],
  'gjt.body': ['{why}。{does}', '{why}. {does}'],
  'gjt.look': ['看看', 'Take a look'],
  'gjt.no': ['不用了', 'No thanks'],
  'gjt.gone': ['好的，30 天内不再提这一项。', 'OK. We won’t suggest this again for 30 days.'],
  'gjt.w.deliveries': ['最近 7 天每天约 {n} 张外卖单', 'About {n} delivery orders a day in the last 7 days'],
  'gjt.w.riders': ['最近 7 天有一天 {n} 个骑手出门送单', '{n} riders were out delivering on one day in the last 7 days'],
  'gjt.w.pickups': ['最近 7 天自取单最忙的半小时有 {n} 张', '{n} pickup orders in the busiest half hour of the last 7 days'],
  'gjt.w.tea': ['奶茶咖啡店出单快、等取餐的人多', 'Tea and coffee shops serve fast, and many people wait to pick up'],
  'gjt.w.kitchen': ['有 {n} 件商品、{m} 个后厨员工', '{n} goods and {m} kitchen staff'],
  'gjt.w.sold_out': ['最近 7 天手动设了 {n} 次售罄', 'Marked sold out by hand {n} times in the last 7 days'],
  'gjt.w.staff': ['店里有 {n} 个员工', '{n} people work in your store'],
  'gjt.w.regulars3': ['30 天里下过 3 单以上的回头客有 {n} 位', '{n} regulars ordered 3 times or more in 30 days'],
  'gjt.w.regulars2': ['30 天里下过 2 单以上的顾客有 {n} 位', '{n} customers ordered twice or more in 30 days'],
  'gjt.w.platform_orders': ['最近 30 天有 {n} 张外卖平台来的单', '{n} orders came from delivery platforms in the last 30 days'],
  'gjt.w.platform_names': ['设置里填了外卖平台', 'You listed delivery platforms in your settings'],
  'gjt.w.opened': ['已经开始营业了', 'Your store is open for orders'],
  'gjc.head': ['常用组合（一次打开几项，之后每项照样单独关）', 'Common sets (turn on several at once; each still turns off on its own)'],
  'gjc.riders': ['我有自己的骑手队伍', 'I have my own riders'],
  'gjc.staff': ['员工多了要管', 'More staff to manage'],
  'gjc.stock': ['要管原料和成本', 'Track ingredients and costs'],
  'gjc.regulars': ['想多做回头客', 'Win more regulars'],
  'gjc.packs': ['卖套餐卡和提成', 'Sell packs and pay commission'],
  'gjc.go': ['一次打开', 'Turn them on'],
  'gjc.on': ['已打开', 'All on'],
  'gjc.card': ['一次打开：{name}', 'Turn on: {name}'],
  'gjc.card_sub': ['下面 {n} 项一起打开，之后每项照样单独关。', 'These {n} turn on together. Each still turns off on its own.'],
  'gjc.first': ['先做这几步（{name}）', 'First steps ({name})'],
  'gjc.skip': ['{name}没打开：{why}', '{name} was not turned on: {why}'],
})

// the icons of the sets (图 02)
export const COMBO_ICON: Record<string, string> = { riders: '🛵', staff: '👥', stock: '📦', regulars: '💳', packs: '🎫' }

// tipWhy: what the store's numbers say; tipLine: that, and the feature to try
export const tipWhy = (tip: FeatureTip) => t('gjt.w.' + tip.why, { n: tip.nums[0] ?? 0, m: tip.nums[1] ?? 0 })
export const tipLine = (tip: FeatureTip) => t('gjt.try', { why: tipWhy(tip), name: featureName(tip.feature) })
