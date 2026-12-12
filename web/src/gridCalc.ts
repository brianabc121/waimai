// A quantity typed in a grid cell (docs/INVENTORY_FORM_DESIGN.md §14.3): a
// number, or a sum of products with + − and × (x, X, * too): "3×12",
// "2+0.5", "3x12+2", "10-1.5". The number it makes, at most three decimals
// (what a quantity keeps); null when it is not one or comes out below zero.
// Whole thousandths all the way, no floats.
export function calcQty(text: string): number | null {
  const s = text.replace(/\s+/g, '').replace(/[xX*]/g, '×').replace(/−/g, '-')
  if (!s || !/^[0-9.+\-×]+$/.test(s)) return null
  let total = 0
  let sign = 1
  for (const term of s.split(/(?=[+-])/)) {
    let t = term
    if (t[0] === '+' || t[0] === '-') { sign = t[0] === '-' ? -1 : 1; t = t.slice(1) }
    if (!t) return null
    // a product of numbers, in thousandths, rounded half up at each step
    let v = 1000
    for (const f of t.split('×')) {
      const m = milli(f)
      if (m == null) return null
      v = Math.round(v * m / 1000)
    }
    total += sign * v
  }
  return total < 0 ? null : total / 1000
}

// "2.5" → 2500; null when it is not a plain number with at most three decimals
function milli(f: string): number | null {
  if (!/^(\d+(\.\d{0,3})?|\.\d{1,3})$/.test(f)) return null
  const [w, d = ''] = f.split('.')
  return Number(w || 0) * 1000 + Number((d + '000').slice(0, 3))
}
