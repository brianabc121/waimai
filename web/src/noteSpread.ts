// A supplier note's whole-note discount (negative) or tax added below its
// lines (positive), shared among the lines taken in, in proportion to their
// amounts (KC17, docs/INVOICE_SCAN_DESIGN.md §7.3; the server's
// stock.Spread, which is what counts: the page only shows it). Only the lines
// in take part (given for nothing, all refused or at 0: not). Each gets
// d × aᵢ ÷ Σa rounded toward zero; the cents left go one each to the lines of
// the largest fractions (the same: the larger amount, then the earlier
// line). What is shared adds up to d to the cent; null when no line takes
// part or a line would go below 0. Cents, whole numbers; BigInt for d × aᵢ.
export function spread(d: number, a: number[], inn: boolean[]): number[] | null {
  const out = a.map(() => 0)
  if (d === 0) return out
  let sum = 0n
  a.forEach((x, i) => { if (inn[i] && x > 0) sum += BigInt(x) })
  if (sum === 0n) return null
  const parts: { i: number; frac: bigint }[] = []
  let left = d
  a.forEach((x, i) => {
    if (!inn[i] || x <= 0) return
    const n = BigInt(d) * BigInt(x)
    const q = n / sum // BigInt division rounds toward zero
    const r = n % sum
    out[i] = Number(q)
    left -= out[i]
    parts.push({ i, frac: r < 0n ? -r : r })
  })
  parts.sort((p, q) => p.frac !== q.frac ? (q.frac > p.frac ? 1 : -1) : a[q.i] !== a[p.i] ? a[q.i] - a[p.i] : p.i - q.i)
  const one = left < 0 ? -1 : 1
  for (let k = 0; left !== 0; k++) {
    out[parts[k % parts.length].i] += one
    left -= one
  }
  for (let i = 0; i < a.length; i++) if (inn[i] && a[i] > 0 && a[i] + out[i] < 0) return null
  return out
}
