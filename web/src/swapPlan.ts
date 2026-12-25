// What the "换骑手" sheet starts with and what it keeps when the server refuses and the choices are read again
// (docs/RIDER_SWAP_DESIGN.md §4.3; review R11 F17-1, F17-2). Nothing here is sent: the sheet sends what staff see.
import type { SwapOptions, SwapRider } from './riderSwap'

export interface SwapRow { mode: 'meet' | 'back' | 'remake'; rider: number; float: boolean; old: 'bring' | 'toss' }
export interface SwapPlan { rider: number; split: boolean; note: string; tell: boolean; waitTo: number }
export interface SwapChoice { plan: SwapPlan; rows: Record<number, SwapRow> }

// who the orders not collected yet can go to: the riders at the store, the ones the sheet lists
export const waitRiders = (o: SwapOptions | null | undefined): SwapRider[] => (o?.riders ?? []).filter(r => r.where === 'in')

// the sheet as first opened: who comes is the next in turn (else the first listed); the orders not collected yet go
// to the next in turn at the store (else the first there), and stay where they are when no one is at the store
export function firstChoice(o: SwapOptions): SwapChoice {
  const riders = o.riders ?? [], at = waitRiders(o)
  const rider = (riders.find(r => r.next) ?? riders[0])?.rider_id ?? 0
  const plan: SwapPlan = { rider, split: false, note: o.trouble.place_note, tell: true, waitTo: (at.find(r => r.next) ?? at[0])?.rider_id ?? 0 }
  // spilled or damaged: made again at the store (§4.9); nobody to come: back to the store
  const damaged = o.trouble.food === 'damaged'
  const rows: Record<number, SwapRow> = {}
  for (const x of o.orders ?? []) {
    rows[x.order_id] = { mode: damaged && x.remake ? 'remake' : riders.length > 0 && !damaged ? 'meet' : 'back', rider, float: true, old: 'bring' }
  }
  return { plan, rows }
}

// keptChoice is the sheet after the choices were read again: what staff had set stays for every order and rider
// still there; a rider no longer offered gives way to the first choice, and the orders not collected yet stay with
// the rider when the one picked for them has left the store (never to someone staff did not pick).
export function keptChoice(o: SwapOptions, was: SwapChoice): SwapChoice {
  const now = firstChoice(o)
  const riders = o.riders ?? []
  const has = (id: number) => riders.some(r => r.rider_id === id)
  const plan: SwapPlan = {
    rider: has(was.plan.rider) ? was.plan.rider : now.plan.rider,
    split: was.plan.split && riders.length > 1 && (o.orders ?? []).filter(x => !x.going).length > 1,
    note: was.plan.note, tell: was.plan.tell,
    waitTo: waitRiders(o).some(r => r.rider_id === was.plan.waitTo) ? was.plan.waitTo : 0,
  }
  const rows: Record<number, SwapRow> = {}
  for (const x of o.orders ?? []) {
    const first = now.rows[x.order_id], had = was.rows[x.order_id]
    if (!had) { rows[x.order_id] = { ...first, rider: plan.rider }; continue }
    const mode = had.mode === 'remake' && !x.remake ? first.mode : had.mode === 'meet' && !riders.length ? 'back' : had.mode
    rows[x.order_id] = { mode, rider: has(had.rider) ? had.rider : plan.rider, float: had.float, old: had.old }
  }
  // one order is left of those that went each their way: nobody splits one,
  // and the rider picked for it is the rider (review d70f746 F17-1: it went
  // to the one picked for all before the split)
  const left = (o.orders ?? []).filter(x => !x.going)
  if (was.plan.split && !plan.split && left.length === 1) plan.rider = rows[left[0].order_id].rider
  return { plan, rows }
}
