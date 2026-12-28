// The platform's side of the people's 个人推广金 and 推一推
// (docs/LISTING_ADS_DESIGN.md TG94–TG99, §20.3, §20.4): the shapes the
// /admin/tgc/… answers have. The pages are AdminTgc.vue (the money) and
// AdminTgcBoosts.vue (the 推一推, clicks, appeals, bars).

export interface TgcLimits { currency: string; topup_min: number; topup_max: number; cap: number; min_daily: number }
export interface TgcWalletRow {
  customer_id: number; name?: string; phone?: string; currency: string
  available: number; balance: number; pending: number; paid_in: number; spent: number; paid_back: number
}
export interface TgcLineRow { id: number; journal_id: number; kind: string; amount: number; after: number; note: string; by?: string; at: string; of: number }
export interface TgcBoard { wallets: TgcWalletRow[]; lines?: TgcLineRow[]; lines_more?: boolean; limits: TgcLimits[]; currencies?: string[]; topups_waiting: number; refunds_waiting: number }
export interface TgcTopupRow {
  id: number; customer_id: number; currency: string; amount: number; account_id: number; method: string; paid_at: string
  ref_tail: string; payer_tail: string; note: string; status: string; confirmed?: number; decided_at?: string; decide_note: string
  revoked_at?: string; revoke_note: string; created_at: string; name?: string; phone?: string; decided_by?: string
}
export interface TgcTopupPage { topups: TgcTopupRow[]; more: boolean; waiting: number }
export interface TgcRefundRow {
  id: number; customer_id: number; currency: string; amount: number; topup_id: number; payer_tail: string; note: string; status: string
  paid?: number; paid_on?: string; transfer_ref: string; decided_at?: string; decide_note: string; revoked_at?: string; revoke_note: string
  created_at: string; name?: string; phone?: string; decided_by?: string
}
export interface TgcRefundPage { refunds: TgcRefundRow[]; more: boolean; waiting: number }
export interface TgcBoostRow {
  id: number; customer_id?: number; channel: string; target_kind: string; target_id: number; ref: string; title: string; kind: string
  country: string; currency: string; daily: number; days: number; bid: number; suggested: number; starts_at: string; ends_at: string
  status: string; stopped_at?: string; stopped_by?: string; stop_note?: string; created_at: string
  today: number; spent: number; clicks: number; shows: number; name?: string; phone?: string
}
export interface TgcClickRow {
  id: number; boost_id: number; channel: string; kind: string; title: string; currency: string; slot: number; bid: number
  e: number; c: number; r: number; quality: number; next_score: number | null; floor: number; price: number; charged: boolean
  reason: string; booked: boolean; backed_at?: string; back_note: string; day: string; at: string
  appeal?: { status: string; note: string; answer: string }; can_appeal: boolean
  customer_id?: number; viewer?: string; net?: string
}
export interface TgcAppealRow { id: number; click_id: number; customer_id: number; name: string; note: string; status: string; answer: string; at: string; decided_at?: string; click: TgcClickRow }
export interface TgcBlockRow { id: number; customer_id: number; name: string; phone: string; note: string; until?: string; by: string; at: string; lifted_at?: string; lift_note: string; standing: boolean }
// who a number is, before they are barred
export interface TgcPersonRow { id: number; name: string; phone: string; on: number; barred: boolean }
export interface TgMarketCat { category: string; rule: string; note: string }

// a list's query: what was picked, from whom, after which
export function tgcQuery(path: string, p: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(p)) if (v !== undefined && v !== '' && v !== 0) q.set(k, String(v))
  const s = q.toString()
  return path + (s ? '?' + s : '')
}
