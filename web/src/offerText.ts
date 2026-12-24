// The words for a store's offers: promotions, coupons, top-up tiers, gifts
// and purchase limits. The ordering pages and the message assistant say them
// the same way (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.2): this file for the
// pages, internal/app/offer_text.go for the assistant, which reads the same
// texts (internal/app/systexts/offer_texts.json, written by
// `node scripts/i18n.mjs offers`), and web/tests/offertext.test.mjs with
// internal/app/offer_text_test.go check both against the same samples.
//
// Nothing here is worked out: the amounts are the store's own settings, as
// they are; what an order would cost is the checkout's.
import { money } from './moneyFmt.ts'

// tr is a text in the language shown: i18n's t on the pages.
export type Tr = (key: string, vars?: Record<string, string | number>) => string

// offerKeys are the texts these use; the server gets them in every language.
export const offerKeys = [
  'pr.amount_off', 'pr.percent_off', 'pr.cap', 'pr.free_delivery', 'pr.dish_percent', 'pr.dish_second', 'pr.dish_half', 'pr.dish_free',
  'pr.limit_order', 'pr.limit_day', 'pr.over',
  'cp.over_off', 'cp.fee_off', 'cp.fee_over_off', 'cp.fee_free', 'cp.fee_over_free', 'cp.free_off',
  'sv.t.pay', 'sv.t.give', 'sv.t.coupon', 'sv.t.coupon_th',
  'gf.with', 'sf.promo_hours', 'sf.promo_paused',
]

export interface PromoRule { kind: string; threshold: number; value: number; max_discount: number | null }

// promoText is a promotion's rule: "满₱300减₱30", "第二件半价", "每单限购 2 件".
export function promoText(p: PromoRule, currency: string, tr: Tr): string {
  if (p.kind === 'dish_limit_order') return tr('pr.limit_order', { n: p.value })
  if (p.kind === 'dish_limit_day') return tr('pr.limit_day', { n: p.value })
  const th = p.threshold > 0 ? money(p.threshold, currency) : ''
  let what = ''
  if (p.kind === 'amount_off') what = tr('pr.amount_off', { amt: money(p.value, currency) })
  else if (p.kind === 'percent_off') {
    const pct = p.value / 100
    what = tr('pr.percent_off', { pct, zhe: (100 - pct) / 10 })
    if (p.max_discount) what += tr('pr.cap', { amt: money(p.max_discount, currency) })
  } else if (p.kind === 'dish_percent' || p.kind === 'dish_second') {
    const pct = p.value / 100, zhe = (100 - pct) / 10
    what = p.kind === 'dish_percent' ? tr('pr.dish_percent', { pct, zhe })
      : p.value === 5000 ? tr('pr.dish_half') : p.value === 10000 ? tr('pr.dish_free') : tr('pr.dish_second', { pct, zhe })
  } else what = tr('pr.free_delivery')
  if (!th) return what
  return tr('pr.over', { th, what })
}

// offerParts is a promotion in two parts, as a customer's offers list shows
// it: what it gives ("减 ₱20", "第二件半价") and when ("满 ₱200 可用"). A
// product promotion says its own rule: only a free-delivery promotion reads
// "免配送费" (review 5b80f72 F01-1: a second-one-half-price promotion used to).
export function offerParts(p: PromoRule, currency: string, tr: Tr): { gives: string; when: string } {
  let gives = tr('pr.free_delivery')
  if (p.kind === 'amount_off') gives = tr('pr.amount_off_sp', { amt: money(p.value, currency) })
  else if (p.kind === 'percent_off') gives = tr('pr.percent_off_sp', { pct: p.value / 100, zhe: (100 - p.value / 100) / 10 })
  else if (p.kind !== 'free_delivery') gives = promoText({ ...p, threshold: 0 }, currency, tr)
  let when = p.threshold > 0 ? tr('mo.over', { amt: money(p.threshold, currency) }) : tr('mo.any')
  if (p.kind === 'percent_off' && p.max_discount) when += tr('pr.cap_sp', { amt: money(p.max_discount, currency) })
  return { gives, when }
}

// dishTag is a product promotion as the product shows it: "8折" says it all
// on the product itself; "second one half price" stays whole.
export function dishTag(p: PromoRule, currency: string, tr: Tr): string {
  if (p.kind === 'dish_percent') {
    const pct = p.value / 100
    return tr('pr.percent_off', { pct, zhe: (100 - pct) / 10 })
  }
  return promoText({ ...p, threshold: 0 }, currency, tr)
}

// promoHours is a promotion's daily window, "每天 11:00–14:00", or "".
export function promoHours(p: { daily_start?: string; daily_end?: string }, tr: Tr): string {
  const a = p.daily_start ?? '', b = p.daily_end ?? ''
  return a && b && a !== b ? tr('sf.promo_hours', { from: a.slice(0, 5), to: b.slice(0, 5) }) : ''
}

// limitTexts are an item's purchase limits: "每单限购 2 件".
export function limitTexts(l: { per_order?: number | null; per_day?: number | null } | undefined, tr: Tr): string[] {
  return [l?.per_order ? tr('pr.limit_order', { n: l.per_order }) : '', l?.per_day ? tr('pr.limit_day', { n: l.per_day }) : ''].filter(Boolean)
}

// couponText says what a coupon takes off: "满₱400减₱40", "配送费减₱30".
export function couponText(c: { kind: string; value: number; threshold: number }, currency: string, tr: Tr): string {
  const amt = money(c.value, currency), th = money(c.threshold, currency)
  switch (c.kind) {
    case 'store_threshold': return tr('cp.over_off', { th, amt })
    // a platform coupon with a minimum spend: the level coupons (USER_LEVEL_DESIGN §8.2)
    case 'platform_free': if (c.threshold > 0) return tr('cp.over_off', { th, amt }); break
    case 'store_delivery':
      if (c.value === 0) return c.threshold > 0 ? tr('cp.fee_over_free', { th }) : tr('cp.fee_free')
      return c.threshold > 0 ? tr('cp.fee_over_off', { th, amt }) : tr('cp.fee_off', { amt })
  }
  return tr('cp.free_off', { amt })
}

export interface TierRule { pay: number; bonus: number; coupon_kind: string; coupon_value: number; coupon_min: number; coupon_qty: number }

// tierCouponText is what comes with a top-up tier: "再送 2 张满 ₱200 减 ₱20 券".
export function tierCouponText(x: Omit<TierRule, 'pay' | 'bonus'>, currency: string, tr: Tr): string {
  if (!x.coupon_qty) return ''
  const v = money(x.coupon_value, currency)
  return x.coupon_kind === 'store_threshold' ? tr('sv.t.coupon_th', { n: x.coupon_qty, min: money(x.coupon_min, currency), v }) : tr('sv.t.coupon', { n: x.coupon_qty, v })
}

// tierText is a whole tier in one line: "充 ₱500 · 送 ₱50 · 再送 2 张 ₱10 无门槛券".
export function tierText(x: TierRule, currency: string, tr: Tr): string {
  return [tr('sv.t.pay', { amt: money(x.pay, currency) }), x.bonus > 0 ? tr('sv.t.give', { amt: money(x.bonus, currency) }) : '',
    tierCouponText(x, currency, tr)].filter(Boolean).join(' · ')
}

// giftText is what buying an item comes with: "买就送 白米饭 ×1".
export const giftText = (name: string, n: number, tr: Tr) => tr('gf.with', { name, n })
