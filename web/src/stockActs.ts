// 员工库存权限拆开 (docs/INVENTORY_FORM_DESIGN.md §12, Q15): what a workbench
// person may do with the stock, a tick each on the staff page
import { extend } from './i18n'
import type { BranchRole } from './types'

export type StockAct = 'view' | 'receive' | 'waste' | 'count' | 'make' | 'return'
// the ticks on the staff page, in their order (申请退货 comes with the returns)
export const STAFF_ACTS: StockAct[] = ['view', 'receive', 'waste', 'count', 'make']

// what the role may do with the stock on the workbench
export const stockCan = (r: BranchRole | null | undefined, act: StockAct) => !!r?.stock_acts?.includes(act)

extend({
  'kc.sa.title': ['库存（工作台）', 'Stock (workbench)'],
  'kc.sa.hint': ['勾了的才能做，工作台“我的”里会有“库存”', 'Only what is ticked; the workbench shows 库存 under 我的'],
  'kc.sa.view': ['查库存（只看数量）', 'See how much is left'],
  'kc.sa.receive': ['收货', 'Take goods in'],
  'kc.sa.waste': ['报损', 'Write off'],
  'kc.sa.count': ['盘点', 'Count'],
  'kc.sa.make': ['做了一批', 'Made a batch'],
  'kc.sa.return': ['申请退货', 'Ask to return goods'],
  'kc.sa.all': ['全勾', 'All'],
  'kc.sa.pay_needs': ['先勾“收货”才能从钱箱付', 'Tick 收货 first to pay from the drawer'],
})
