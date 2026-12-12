// The head office's top-up offers (docs/CHAIN_DESIGN.md §9.2, §24.18; rule
// W52): while the stores of a currency share one wallet, customers top up by
// the head office's offer only, the same at every store; a tier's limits
// (per customer, how many in all, first top-up only) count over every store.
// Texts ([zh, en]; the other languages are in locales/) and what the page
// reads.
import { extend } from './i18n'
import type { StoredCampaign } from './stored'

export interface HQStoredStore { branch_id: number; name: string; count: number; paid: number; given: number }
export interface HQStoredCurrency {
  currency: string; mode: 'store' | 'chain'; stores: number; enabled: boolean; cap: number; terms_at: string | null; timezone: string
  campaigns: StoredCampaign[]; by_store: HQStoredStore[]
}
export interface HQStored { currencies: HQStoredCurrency[] }

extend({
  'ls.nav.stored': ['储值方案', 'Top-up offers'],
  'ls.hs.title': ['储值方案', 'Top-up offers'],
  'ls.hs.sub': ['全连锁通用的钱包，充值送由总部定一套，每家店照着卖；每人限充、总名额、仅限首充都按全部门店算', 'For the wallet the chain shares, the head office sets one set of top-up offers that every store sells; limits per customer, how many in all and first top-up only count over every store'],
  'ls.hs.cur': ['{cur} · {n} 家门店', '{cur} · {n} stores'],
  'ls.hs.store_mode': ['这个币种各店钱包分开，储值方案由各店在“市场营销 → 营销活动”自己定。改成全连锁通用以后才在这里定。', 'Each store of this currency keeps its own wallet and sets its own top-up offers (Marketing → Campaigns). Share one wallet to set them here.'],
  'ls.hs.to_wallet': ['去“设置 → 钱包”', 'Go to Settings → Wallet'],
  'ls.hs.terms_t': ['开通全连锁储值', 'Turn on stored value for the chain'],
  'ls.hs.terms': ['顾客充的钱是全部门店欠顾客的，哪家店都能用、都能退。每位顾客最多存 {cap}。各店原来的储值方案已经暂停，由总部统一定。', 'What customers top up is owed by every store: spent and paid back at any of them. A customer holds at most {cap}. The stores\' own offers are paused; the head office sets them now.'],
  'ls.hs.terms_ok': ['同意并开通', 'Agree and turn on'],
  'ls.hs.terms_boss': ['要老板先同意', 'The boss has to agree first'],
  'ls.hs.new': ['新建储值方案', 'New top-up offer'],
  'ls.hs.none': ['还没有储值方案：顾客现在在各店都充不了值', 'No top-up offer yet: customers cannot top up at any store'],
  'ls.hs.by_store': ['各店卖出', 'Sold by store'],
  'ls.hs.c.store': ['门店', 'Store'],
  'ls.hs.c.count': ['充值笔数', 'Top-ups'],
  'ls.hs.c.paid': ['实收', 'Paid'],
  'ls.hs.c.given': ['赠送', 'Given'],
  'ls.hs.limits_all': ['限制按全部门店算', 'Limits count over every store'],
  'ls.e.HQ_STORED_MODE': ['这个币种各店钱包分开，储值方案由各店自己定', 'Each store of this currency keeps its own wallet and sets its own top-up offers'],
  'ls.e.STORED_TERMS': ['请老板先在本页同意开通全连锁储值', 'The boss has to turn on stored value for the chain on this page first'],
})
