// rateText writes a rate in basis points as a percentage: 500 → 5%, 50 → 0.5%.
// On its own, so a page that only says a rate (opening a store) does not
// carry the fee pages' words.
export function rateText(bp: number): string {
  return String(Math.round(bp) / 100) + '%'
}
