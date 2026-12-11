// Paying suppliers in the reconciliation and the shifts' counts
// (docs/INVENTORY_DESIGN.md §20.4, PRICING_CHECK.md KC15): cash paid from
// the drawer leaves it, cash a supplier gives back comes in; transfers and
// the owner's own money are listed only.
import { extend } from './i18n'

export interface ReconSuppliers {
  count: number; pay_cash: number; pay_back: number; pay_bank: number; pay_owner: number
  refund_cash: number; refund_back: number; refund_bank: number; discount: number
}
// paid in the period, the drawer's net of what was undone
export const suppliersPaid = (s: ReconSuppliers) => s.pay_cash - s.pay_back + s.pay_bank + s.pay_owner
export const suppliersBack = (s: ReconSuppliers) => s.refund_cash - s.refund_back + s.refund_bank

extend({
  'kc.pr.title': ['进货付款', 'Paid for goods'],
  'kc.pr.n': ['{n} 笔', '{n} payments'],
  'kc.pr.cash': ['钱箱', 'Drawer'],
  'kc.pr.bank': ['转账', 'Transfer'],
  'kc.pr.owner': ['店主自付', 'Owner'],
  'kc.pr.back': ['供应商退钱', 'Money back'],
  'kc.pr.off': ['折让', 'Discounts'],
  'kc.pr.see': ['看欠供应商', 'What is owed'],
  'kc.pr.supplier_in': ['供应商退现金', 'Cash back from suppliers'],
})
