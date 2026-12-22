// What a table's checkout panel says about paying from a customer's store
// balance (docs/BALANCE_FIRST_DESIGN.md §4.5, Q5). No imports, so
// tests/deskpay.test.mjs runs it as it is.

// What the button says the balance pays: what it holds, no more than is
// still to pay. This is the amount sent with the payment (expect).
export const balancePays = (balance: number, due: number) => Math.max(0, Math.min(balance, due))

// May this customer's balance pay of the bill? Nobody's has yet, or theirs
// has: one bill, one customer's balance (W58). payer is who the server says
// paid, a guest at the table or a number the cashier looked up alike; a
// number that is no customer yet (no id) is never the one who paid.
export const mayPay = (payer: { customer_id: number } | null | undefined, customerID: number | undefined) =>
  !payer || (!!customerID && payer.customer_id === customerID)
