// The plaza's channel 房屋 on its bar (docs/HOMES_DESIGN.md FY1): its name,
// "我的房源", whether a country has it, and the short names a phone's red bar
// gives 二手闲置 and 求职招聘 so seven channels fit one line. Kept apart
// from homes.ts so the bar of every channel does not carry the channel's
// words.
import { get } from './api'
import { extend, t } from './i18n'
import { money } from './moneyFmt'

export type HouseMode = 'open' | 'view' | 'off'
// a home pinned on its conversation: "₱38,000/月"
export const pinPrice = (p: { deal: string; price: number; currency: string }) =>
  p.deal === 'rent' ? t('fy.pin.month', { p: money(p.price, p.currency) }) : money(p.price, p.currency)
export const houseMode = (country: string) =>
  get<{ mode: HouseMode }>('/homes/mode?country=' + encodeURIComponent(country)).then(r => r.mode)

extend({
  'fy.nav': ['房屋', 'Homes'], 'fy.mine': ['我的房源', 'My homes'],
  'fy.new': ['发布房源', 'List a home'],
  // a phone's red bar (FY1): the long names elsewhere
  'fy.short_market': ['二手', 'Second-hand'], 'fy.short_jobs': ['招聘', 'Jobs'],
  // a home's conversation in the inbox and its page (docs/HOMES_DESIGN.md FY33)
  'fy.pin.rent': ['租房', 'To rent'], 'fy.pin.sale': ['买房', 'For sale'], 'fy.pin.biz': ['商铺写字楼', 'Shop or office'], 'fy.you_lister': ['你发的房源', 'Your home'],
  'fy.pin.month': ['{p}/月', '{p}/mo'], 'fy.pin.gone': ['房源已删除', 'The home was deleted'], 'fy.pin.about': ['房源', 'The home'],
  'fy.pin.ph.open': ['可以谈', 'Open'], 'fy.pin.ph.talking': ['有人在谈', 'Being talked about'], 'fy.pin.ph.done': ['已结束', 'Ended'],
  'fy.pin.ph.off': ['已下架', 'Taken off'], 'fy.pin.ph.expired': ['已到期', 'Expired'],
  // the warning in a home's conversation (FY35)
  'dl.risk.abroad': ['“人在国外、寄钥匙给你、先付看房费或定金”是常见的租房骗局：没看过房、没见过本人之前，不要付任何钱。', '“I am abroad, I will mail the keys, pay a viewing fee or a deposit first” is a common rental scam: pay nothing before you see the home and meet them.'],
})
