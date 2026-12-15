// The price a line of a receipt is taken in at
// (docs/INVENTORY_FORM_DESIGN.md §5): a line of an order comes at the
// order's price unless it was given one of its own (the delivery note's
// price, something else that came, an order that named no price).

export interface PricedLine {
  order_line?: number | null; sub?: boolean; priced?: boolean; noPrice?: boolean
  // as typed, in the store's money
  price: string; orderPrice: string
}

// ownPrice is whether the line's own price is the one sent; without it the
// receipt says 0 for the line and the server books the order's price.
export const ownPrice = (byOrder: boolean, l: PricedLine): boolean =>
  !byOrder || !l.order_line || !!l.sub || !!l.priced || !!l.noPrice

// priceIn is the price the line is counted at on the page, as the server
// will book it: the box of an order's line emptied (or made 0) is not a
// price of its own, and the line still costs the order's price (review
// 5b80f72 F05a-10: the page counted it at nothing, the total and the money
// paid on the spot came short by the line, and the rest stayed owed).
export const priceIn = (byOrder: boolean, l: PricedLine): string => ownPrice(byOrder, l) ? l.price : l.orderPrice
