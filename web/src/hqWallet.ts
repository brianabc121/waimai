// The chain's one wallet (docs/CHAIN_DESIGN.md §9.2, §24.17): the boss picks,
// per currency, whether the stores keep their customers' balances apart or
// share one wallet. Putting them together moves every customer's balances
// at each store into the shared wallet; going back is only for a shared
// wallet nobody holds anything in. Texts ([zh, en]; the other languages are
// in locales/) and what the pages read.
import { extend } from './i18n'

export interface ChainWallet { merchant_id: number; name: string; stores: number }
export interface HQWalletStore { branch_id: number; name: string; customers: number; credit: number; principal: number; bonus: number; parcel: boolean; frozen: boolean }
export interface HQWalletMove { id: number; mode: 'store' | 'chain'; customers: number; moved: number; by: string; at: string }
export interface HQWalletCurrency {
  currency: string; mode: 'store' | 'chain'; stores: HQWalletStore[]
  holders: number; customers: number; credit: number; principal: number; bonus: number
  blocked: '' | 'WALLET_PARCEL' | 'WALLET_FROZEN' | 'WALLET_HELD'; moves: HQWalletMove[]
}
export interface HQWallet { currencies: HQWalletCurrency[] }

extend({
  'ls.nav.settings': ['设置', 'Settings'],
  'ls.nav.wallet': ['钱包', 'Wallet'],
  'ls.perm.hq.wallet': ['钱包（全连锁通用还是各店分开）', 'Wallet (shared by the chain or one per store)'],
  'ls.wl.title': ['钱包', 'Wallet'],
  'ls.wl.sub': ['顾客的储值和退款余额：各店分开，还是全部门店通用一个钱包', 'Customers\' stored value and refund balances: kept per store, or one wallet for every store'],
  'ls.wl.cur': ['{cur} · {n} 家门店', '{cur} · {n} stores'],
  'ls.wl.mode.store': ['各店分开', 'One per store'],
  'ls.wl.mode.chain': ['全连锁通用', 'Shared by the chain'],
  'ls.wl.store_hint': ['顾客在哪家店充的、退进去的余额只能在那家店用，和单店一样。', 'What a customer tops up or is refunded at a store is spent at that store only, as with one store.'],
  'ls.wl.chain_hint': ['顾客在这些门店只有一个钱包：在哪家店充、在哪家店用、在哪家店退都行。充值的钱进收钱那家店的钱箱，退的现金从办理那家店出。', 'Customers have one wallet at these stores: top up at one, pay at another, get it back at a third. Top-ups go into the till of the store that took them; paybacks come out of the store that does them.'],
  'ls.wl.c.store': ['门店', 'Store'],
  'ls.wl.c.customers': ['顾客', 'Customers'],
  'ls.wl.c.credit': ['退款余额', 'Refund balance'],
  'ls.wl.c.principal': ['储值本金', 'Stored principal'],
  'ls.wl.c.bonus': ['赠送金', 'Bonus'],
  'ls.wl.parcel': ['集运', 'Parcels'],
  'ls.wl.frozen': ['已冻结', 'Frozen'],
  'ls.wl.shared': ['全连锁钱包里顾客的钱', 'What customers hold in the shared wallet'],
  'ls.wl.to_chain': ['改成全连锁通用', 'Share one wallet'],
  'ls.wl.to_store': ['改回各店分开', 'Back to one per store'],
  'ls.wl.b.WALLET_PARCEL': ['有集运门店：集运理赔要存进门店自己的余额，这个币种不能全连锁通用。', 'A store forwards parcels: its claims are paid into its own balances, so this currency cannot share one wallet.'],
  'ls.wl.b.WALLET_FROZEN': ['有门店的顾客余额被平台冻结了，要平台先解冻才能合并。', 'The platform froze balances at a store: it has to free them before they can be put together.'],
  'ls.wl.b.WALLET_HELD': ['还有顾客在全连锁钱包里有钱，合起来的钱分不回各店；等顾客都用完或退完才能改回。', 'Customers still hold money in the shared wallet, which cannot be split back between the stores: it goes back only when they have spent it or been paid back.'],
  'ls.wl.confirm_chain': ['改成全连锁通用？', 'Share one wallet?'],
  'ls.wl.confirm_chain_1': ['每位顾客在各店的余额合成一个钱包：{n} 位顾客，合计 {amt}。', 'Each customer\'s balances at the stores become one wallet: {n} customers, {amt} in all.'],
  'ls.wl.confirm_chain_2': ['以后在任何一家 {cur} 门店都能用、都能退；各店自己的储值方案会暂停，改由总部在“市场营销 → 储值方案”统一定。', 'From now on they are spent and paid back at any {cur} store; each store\'s own top-up offers are paused and the head office sets them under Marketing → Top-up offers.'],
  'ls.wl.confirm_chain_3': ['合起来的钱分不回去：改回各店分开要等全部顾客余额用完或退完。', 'The money cannot be split back: going back to one per store waits until every customer holds nothing.'],
  'ls.wl.confirm_store': ['改回各店分开？以后顾客在哪家店充的只能在那家店用。', 'Back to one per store? From now on what is topped up at a store is spent there only.'],
  'ls.wl.do_chain': ['合并钱包', 'Put them together'],
  'ls.wl.do_store': ['改回', 'Go back'],
  'ls.wl.done_chain': ['已改成全连锁通用，合并了 {n} 位顾客的余额 {amt}', 'Now one wallet: {n} customers\' balances put together, {amt}'],
  'ls.wl.done_store': ['已改回各店分开', 'Back to one wallet per store'],
  'ls.wl.moves': ['改动记录', 'Changes'],
  'ls.wl.m.at': ['时间', 'When'],
  'ls.wl.m.mode': ['改成', 'To'],
  'ls.wl.m.customers': ['合并的顾客', 'Customers moved'],
  'ls.wl.m.moved': ['合并的金额', 'Amount moved'],
  'ls.wl.m.by': ['谁改的', 'By'],
  'ls.wl.m.none': ['还没改过', 'No changes yet'],
  'ls.wl.boss_only': ['只有老板（或老板勾了“钱包”的总部管理员）能改', 'Only the boss (or an HQ admin given “Wallet”) changes this'],
  'ls.wl.packs_note': ['次卡、课包还是按门店，不进全连锁钱包。', 'Session cards stay with their store, outside the shared wallet.'],
  'ls.e.WALLET_PARCEL': ['有集运门店，这个币种不能全连锁通用', 'A store forwards parcels: this currency cannot share one wallet'],
  'ls.e.WALLET_FROZEN': ['有门店的顾客余额被平台冻结了，要平台先解冻', 'The platform froze balances at a store: it frees them first'],
  'ls.e.WALLET_HELD': ['还有顾客在全连锁钱包里有钱，不能改回各店分开', 'Customers still hold money in the shared wallet: it cannot go back to one per store'],
  // the stores' pages and the customer's
  'ls.wl.banner': ['全连锁通用：顾客余额是 {chain} 全部 {n} 家门店共用的；这里的顾客和合计是全部门店的，明细是本店办的。', 'Shared by the chain: customers\' balances are good at all {n} {chain} stores; the customers and totals here are every store\'s, the entries what was done here.'],
  'ls.wl.tag': ['{n} 家门店通用', 'Good at {n} stores'],
  'ls.wl.me_sub': ['连锁店的余额各家门店通用，其他店只能在那家用；点一家看明细', "A chain's balance is good at all its stores, others only at that store; tap one for its history"],
  'ls.wl.me_rule': ['{chain} 全部 {n} 家门店都能用，不能转给别人。', 'Good at all {n} {chain} stores; cannot be passed on.'],
  'ls.wl.offer_rule': ['{chain} 全部 {n} 家门店都能用，不能转给别人，不能提现。', 'Good at all {n} {chain} stores; it cannot be passed on or cashed out.'],
  'ls.wl.co_have': ['余额 {amt}，{chain} 全部门店都能用', 'You have {amt}, good at every {chain} store'],
  'sv.k.merge_in': ['合进全连锁钱包', 'Into the shared wallet'],
  'sv.k.merge_out': ['转进全连锁钱包', 'Moved to the shared wallet'],
})
