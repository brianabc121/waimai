// The plaza's channel 房屋 on its bar (docs/HOMES_DESIGN.md FY1): its name,
// "我的房源", whether a country has it, and the short names a phone's red bar
// gives 二手闲置 and 求职招聘 so seven channels fit one line. Kept apart
// from homes.ts so the bar of every channel does not carry the channel's
// words.
import { get } from './api'
import { extend, intlTag, t } from './i18n'
import { money } from './moneyFmt'

export type HouseMode = 'open' | 'view' | 'off'
// a home pinned on its conversation: "₱38,000/月"; a shop's rented or handed
// over is by the month too, as monthly() of homes.ts
export const pinPrice = (p: { deal: string; biz_deal?: string; price: number; currency: string }) =>
  p.deal === 'rent' || p.deal === 'biz' && p.biz_deal !== 'sale' ? t('fy.pin.month', { p: money(p.price, p.currency) }) : money(p.price, p.currency)
// a home's visit in its conversation (docs/HOMES_DESIGN.md FY35): what a
// side does to its card, and the line of what was done
export type ViewingDo = 'confirm' | 'offer' | 'decline' | 'accept' | 'cancel'
export function viewingEvent(d: Record<string, any>): string {
  const at = d.at ? new Date(String(d.at)).toLocaleString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' }) : ''
  const differs = Array.isArray(d.differs) ? d.differs.map((x: string) => t('fy.vd.' + x)).join('、') : ''
  return t('dl.ev.' + d.event, { at, d: differs })
}
// a home's card (FY18): in a chat, on its post in the feed (FY29); the
// server's words for it, short: "1 房 · 52㎡", "合租单间 · 18㎡", "商铺 · 80㎡"
export interface HouseCardBit { deal: string; kind: string; biz_deal?: string; beds: number; size_sqm: number }
const ROOMS_OF_KIND = ['room', 'bed', 'shop', 'office', 'warehouse']
export function houseCardShape(h: HouseCardBit): string {
  const rooms = ROOMS_OF_KIND.includes(h.kind) ? t('fy.kind.' + h.kind) : h.beds ? t('fy.card.beds', { n: h.beds }) : t('fy.studio')
  return [rooms, h.size_sqm > 0 ? t('fy.sqm', { n: +h.size_sqm.toFixed(1) }) : ''].filter(Boolean).join(' · ')
}
// its tag: 租房, 买房, 商铺写字楼
export const houseCardTag = (h: HouseCardBit) => t('fy.pin.' + (h.deal === 'sale' || h.deal === 'biz' ? h.deal : 'rent'))
// its price: "₱38,000/月" for a month's rent
export const houseCardPrice = (v: { price?: number; currency?: string; unit?: string }) =>
  v.price == null ? '' : v.unit === 'month' ? t('fy.pin.month', { p: money(v.price, v.currency ?? '') }) : money(v.price, v.currency ?? '')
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
  // its card and its shape (FY18), here so a chat has them without the channel's words
  'fy.kind.whole': ['整租', 'Whole home'], 'fy.kind.room': ['合租单间', 'Room'], 'fy.kind.bed': ['床位', 'Bed'], 'fy.kind.ready': ['现房', 'Ready'],
  'fy.kind.presale': ['期房', 'Pre-selling'], 'fy.kind.shop': ['商铺', 'Shop'], 'fy.kind.office': ['写字楼', 'Office'], 'fy.kind.warehouse': ['仓库厂房', 'Warehouse'],
  'fy.studio': ['单间', 'Studio'], 'fy.sqm': ['{n}㎡', '{n} m²'], 'fy.card.beds': ['{n} 房', '{n} bed'],
  // a visit's card and what was done to it (FY35, FY37)
  'fy.vc.title': ['约看房', 'Viewing'], 'fy.vc.at': ['时间', 'When'], 'fy.vc.people': ['人数', 'People'], 'fy.vc.n': ['{n} 人', '{n}'],
  'fy.vc.note': ['留言', 'Note'], 'fy.vc.st.asked': ['等房东确认', 'Waiting for the lister'], 'fy.vc.st.offered': ['房东提议了这个时间', 'The lister offered this time'],
  'fy.vc.st.confirmed': ['✓ 约好了', '✓ Confirmed'], 'fy.vc.st.declined': ['房东婉拒了', 'Declined'], 'fy.vc.st.cancelled': ['已取消', 'Called off'],
  'fy.vc.st.lapsed': ['没有答复，已过期', 'Not answered in time'], 'fy.vc.st.ended': ['房源已下架或租出，看房取消了', 'The home is gone: called off'], 'fy.vc.confirm': ['确认', 'Confirm'], 'fy.vc.offer': ['换个时间', 'Another time'],
  'fy.vc.decline': ['婉拒', 'Decline'], 'fy.vc.accept': ['就这个时间', 'Take this time'], 'fy.vc.cancel': ['取消', 'Call off'], 'fy.vc.back': ['返回', 'Back'],
  'fy.vc.offer_send': ['提议这个时间', 'Offer this time'], 'fy.vc.cancel_send': ['取消看房', 'Call it off'],
  'fy.vc.why': ['说一下为什么取消（必填）', 'Why (needed)'], 'fy.vc.why_opt': ['说一下为什么（可以不写）', 'Why (optional)'],
  'fy.vc.note_ask': ['确认之后在会话里给具体地址。', 'The address is given in the chat once confirmed.'],
  'fy.vc.note_ok': ['到了先看房、见本人，签之前别付钱。', 'See it and meet them first; pay nothing before you sign.'],
  'dl.ev.viewing_confirmed': ['确认了看房：{at}', 'confirmed the viewing: {at}'], 'dl.ev.viewing_offered': ['提议改到 {at} 看房', 'offered {at} instead'],
  'dl.ev.viewing_declined': ['婉拒了看房', 'declined the viewing'], 'dl.ev.viewing_cancelled': ['取消了看房', 'called off the viewing'],
  'dl.ev.viewing_differs': ['看完说房子和房源有点不一样：{d}', 'said after the viewing it was a bit different: {d}'],
  'fy.vd.older': ['比照片旧', 'older than the photos'], 'fy.vd.size': ['面积不对', 'the size'], 'fy.vd.furniture': ['家具不一样', 'the furniture'],
  'fy.vd.price': ['价钱不一样', 'the price'], 'fy.vd.other': ['其他', 'something else'],
  // the warning in a home's conversation (FY35)
  'dl.risk.abroad': ['“人在国外、寄钥匙给你、先付看房费或定金”是常见的租房骗局：没看过房、没见过本人之前，不要付任何钱。', '“I am abroad, I will mail the keys, pay a viewing fee or a deposit first” is a common rental scam: pay nothing before you see the home and meet them.'],
})
