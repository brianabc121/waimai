// 扫一扫 under the workbench's 我的 → 库存 (docs/INVENTORY_FORM_DESIGN.md §12, Q14)

// what a code scanned on 我的 → 库存 names: a purchase order (the code on
// its paper: a link to receive it, or its number DH-0031) or else a stock
// item's barcode
export type Scanned = { order: number } | { orderNo: string } | { code: string } | null
export function scanned(raw: string): Scanned {
  const s = raw.trim()
  if (!s) return null
  try {
    const u = new URL(s)
    const m = /^order:(\d+)$/.exec(u.searchParams.get('stock') ?? '')
    if (m) return { order: Number(m[1]) }
    return null
  } catch { /* not a link */ }
  const no = /^DH-?(\d{1,8})$/i.exec(s.replace(/\s+/g, ''))
  if (no) return { orderNo: 'DH-' + no[1].padStart(4, '0') }
  return /^[\w.-]{3,40}$/.test(s) ? { code: s } : null
}

// the link the paper's code opens: the workbench receives that order
export const orderLink = (origin: string, id: number) => `${origin}/work?tab=me&stock=order:${id}`
