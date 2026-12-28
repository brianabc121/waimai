// Where the 竞价推广 pages read and write (docs/MALL_ADS_DESIGN.md §18.7): a
// store's own page, or its head office's, whose plans are the head office
// brands' and whose 推广金 is the merchant's one book, read through one of
// its stores. The page (TgView) provides it; its parts take it.
import { inject, type InjectionKey, provide } from 'vue'
import { adminView, currentHQ, isOwner, session } from './session'

export interface TgWhere {
  // the ads' API: /merchant/branches/:bid/tg or /hq/:mid/tg
  base: string
  // where the transfer's accounts and the screenshot go (the fees')
  fees: string
  // the head office's merchant, null at a store
  hq: number | null
  // may open and change the plans, pay in and ask back: the owner at a
  // store, the boss at the head office (TG14); never the platform
  owner: boolean
}

const KEY: InjectionKey<TgWhere> = Symbol('tg-where')

export function tgWhereFor(hq?: number | null): TgWhere {
  if (hq) {
    return { base: `/hq/${hq}/tg`, fees: `/hq/${hq}/fees`, hq, owner: !session.user?.is_platform_admin && currentHQ()?.role === 'boss' }
  }
  const store = `/merchant/branches/${session.branchId!}`
  return { base: `${store}/tg`, fees: `${store}/fees`, hq: null, owner: isOwner() && !(session.user?.is_platform_admin && adminView()) }
}

export function provideTgWhere(w: TgWhere) { provide(KEY, w) }
export function useTgWhere(): TgWhere { return inject(KEY, () => tgWhereFor(null), true) }
