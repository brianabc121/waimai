// Splits what was chosen with a cart line into specs and extras, for the
// short one-line lists (OutletSwitch). An extra is a choice of an optional
// priced option template (加料, 加项), or a priced choice in an optional group
// (the same rule as the server's LineOption.Topping). The rows under an item
// on every page are itemRows.ts.
import { mn } from './i18n'
import type { Item } from './types'

export interface ExtraRow { title: string; items: { name: string; price: number }[] }
// base is the price of one before its extras (null when not known).
export interface Extras { specs: string[]; adds: ExtraRow[]; base: number | null }

function put(rows: ExtraRow[], title: string, name: string, price: number) {
  const r = rows.find(x => x.title === title)
  if (r) r.items.push({ name, price }); else rows.push({ title, items: [{ name, price }] })
}

// fromCart names a cart line's choices from the item as it is on the menu
// now; one choice taken twice shows as "珍珠 ×2".
export function fromCart(it: Item | undefined, ids: number[]): Extras {
  const out: Extras = { specs: [], adds: [], base: null }
  if (!it) return out
  out.base = it.price
  for (const g of it.groups) for (const o of g.options) {
    const k = ids.filter(x => x === o.id).length
    if (!k) continue
    const name = k > 1 ? `${mn(o)} ×${k}` : mn(o)
    if (g.min_select === 0 && (g.template_id || o.price_delta > 0)) put(out.adds, mn(g), name, o.price_delta * k)
    else { out.specs.push(name); out.base! += o.price_delta * k }
  }
  return out
}
