// What the dispatch desk says and sends about each order's change when it gives orders to a rider
// (docs/RIDER_FINISH_DESIGN.md §4.1; PRICING_CHECK.md PS8, PS9). The amounts are the server's (the board's `change`):
// this only picks which of them goes with which order.

/**
 * An order's change as the board has it: `back` is what the rider brings back, the cash at the door and the change.
 * `store` is what of the customer's change goes into their balance at the store instead (docs/CHANGE_TO_BALANCE_DESIGN.md
 * §4.7): its cash comes back with the order's (LQ16) and is no change for the rider to carry (LQ15).
 */
export interface DeskChange { change: number; given: boolean; back: number; store?: number }

/** To take at the door, as the server has it: what comes back less the change and less what goes into the balance. */
export const doorOf = (c: DeskChange) => c.back - c.change - (c.store ?? 0)

/**
 * The change the rider is handed for the order now, out of the drawer. `shown` is the change the desk shows for it (the
 * server's, or the one typed over it), `holder` the rider who has the order (0: nobody), `rider` the one it goes to.
 *
 * None when the rider holds the order's change already, and none when nothing is to take at the door any more (paid
 * since its change was given, from the customer's balance: the first rider's change goes back into the drawer). The
 * desk said "hand ₱120 to Juan" for such an order and sent the ₱120, which the server refused together with every
 * other order of the tap (review 21f1e0c F14-4, B34+B35-6).
 */
export function changeToHand(c: DeskChange | undefined, shown: number, holder: number, rider: number): number {
  if (!c || doorOf(c) <= 0) return 0
  if (c.given && holder === rider) return 0
  return shown
}

/**
 * What goes to the server with the order: the change and what the desk showed was to take at the door. An order with
 * nothing to take is sent 0 and 0, so that the server still says so when something is to take by now (AMOUNT_CHANGED).
 */
export function changeToSend(c: DeskChange | undefined, shown: number): { change: number; due: number } | null {
  if (!c) return null
  const due = doorOf(c)
  return { change: due > 0 ? shown : 0, due }
}
