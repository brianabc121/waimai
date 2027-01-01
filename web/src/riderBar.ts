// The rider bar on top of the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md): how the riders the server put in lanes
// are lined up in each, what is written after a name, and the tags on the orders on their hands. Plain functions,
// no words: each line is a key under "orb." and its values, which OrdersRiderBar.vue puts into words. No money (§12).
import type { QueuedRider, RiderBarOrder, RiderLane } from './types'

export const LANES: RiderLane[] = ['out', 'wait', 'free', 'off']

// a line after a rider's name: the text's key (orb.<k>) and its values; bad is red, mute grey
export interface Line { k: string; v?: Record<string, string | number>; bad?: boolean; mute?: boolean }
// an order's tag: at the door (door, n minutes), past the promise (late, n minutes over), waiting for the
// rider to type the ticket's digits (verify; packed where nothing is checked), back in the kitchen after an add-on (repack);
// a courier written down and not here yet (coming, n minutes since it was called)
export interface Chip { o: RiderBarOrder; tag: '' | 'door' | 'late' | 'verify' | 'packed' | 'repack' | 'coming'; n: number }

const mins = (iso: string | null | undefined, now: number) => iso ? Math.max(0, Math.floor((now - new Date(iso).getTime()) / 60000)) : 0
const ms = (iso: string | null | undefined) => iso ? new Date(iso).getTime() : NaN

export const hhmm = (iso: string | null | undefined, tz?: string) =>
  iso ? new Date(iso).toLocaleTimeString('en-GB', { timeZone: tz, hour: '2-digit', minute: '2-digit' }) : ''

// a distance in words: to the nearest 10 m, and from 995 m on in km (996 m is "1.0 km", never "1000 m")
export function km(m: number | null | undefined): string {
  if (m == null) return ''
  const r = Math.round(m / 10) * 10
  return r < 1000 ? `${r} m` : `${(m / 1000).toFixed(1)} km`
}

// on the way: collected and not delivered (at the door counts); the rest were given and are still to collect
export const carried = (r: QueuedRider) => (r.orders ?? []).filter(o => o.status === 'picked_up' || o.status === 'arrived')
export const toCollect = (r: QueuedRider) => (r.orders ?? []).filter(o => o.status === 'assigned')

// past the time promised to the customer and not at the door yet
export const isLate = (o: RiderBarOrder, now: number) => o.status !== 'assigned' && o.status !== 'arrived' && o.status !== 'courier_booked' &&
  !!o.promise && now > ms(o.promise)
// the outside couriers on the road, and those written down and not here yet (docs/COURIER_PICKUP_DESIGN.md §5.1)
export const couriersOut = (os: RiderBarOrder[]) => os.filter(o => o.status !== 'courier_booked')
export const couriersComing = (os: RiderBarOrder[]) => os.filter(o => o.status === 'courier_booked')

export function chipOf(o: RiderBarOrder, now: number): Chip {
  if (o.status === 'assigned') return { o, tag: o.repacking ? 'repack' : o.verify ? 'verify' : 'packed', n: 0 }
  if (o.status === 'courier_booked') return { o, tag: 'coming', n: mins(o.assigned_at, now) }
  if (o.status === 'arrived') return { o, tag: 'door', n: mins(o.arrived_at, now) }
  if (isLate(o, now)) return { o, tag: 'late', n: Math.max(1, mins(o.promise, now)) }
  return { o, tag: '', n: 0 }
}

// when the rider set out: left the store, else the first order collected
function setOut(r: QueuedRider): number {
  if (r.left_at) return ms(r.left_at)
  const picked = carried(r).map(o => ms(o.picked_up_at)).filter(x => !Number.isNaN(x))
  return picked.length ? Math.min(...picked) : NaN
}
const firstGiven = (r: QueuedRider) => Math.min(...toCollect(r).map(o => ms(o.assigned_at)).filter(x => !Number.isNaN(x)), Infinity)

// the off-duty rider's day on the rota (§4): late first, then by the time their shift starts, the shift over,
// on leave, none today
export function offRank(r: QueuedRider, now: number): [number, number] {
  if (r.leave) return [3, 0]
  const s = r.shift
  if (!s) return [4, 0]
  const a = ms(s.starts_at), b = ms(s.ends_at)
  // one who was on in this shift and went off part way through is not late: with those whose shift is still to come
  if (now >= a && now < b) return s.went_off_at ? [1, a] : [0, a]
  if (now < a) return [1, a]
  return [2, a]
}

// lanes puts the riders in their lanes, each lined up (§3.4): on the road, who set out first (back first) and one
// on another store's trip after them; waiting, who was given first; free, the dispatch queue as the server sent it;
// off duty, by the rota.
export function lanes(riders: QueuedRider[], now: number): Record<RiderLane, QueuedRider[]> {
  const by: Record<RiderLane, QueuedRider[]> = { out: [], wait: [], free: [], off: [] }
  for (const r of riders) by[r.lane ?? (r.on_duty ? 'free' : 'off')].push(r)
  const key = (x: number) => Number.isNaN(x) ? Infinity : x
  by.out.sort((x, y) => key(setOut(x)) - key(setOut(y)))
  by.wait.sort((x, y) => firstGiven(x) - firstGiven(y))
  by.off.sort((x, y) => {
    const a = offRank(x, now), b = offRank(y, now)
    return a[0] - b[0] || a[1] - b[1] || x.display_name.localeCompare(y.display_name)
  })
  return by
}

// the counts on the bar's head (§3.2)
export interface Counts { on: number; all: number; out: number; outOrders: number; late: number; wait: number; waitOrders: number; free: number; off: number; couriers: number }
export function counts(riders: QueuedRider[], couriers: RiderBarOrder[], now: number): Counts {
  const c: Counts = { on: 0, all: riders.length, out: 0, outOrders: 0, late: 0, wait: 0, waitOrders: 0, free: 0, off: 0, couriers: couriersOut(couriers).length }
  for (const r of riders) {
    if (r.on_duty) c.on++
    const lane = r.lane ?? (r.on_duty ? 'free' : 'off')
    c[lane]++
    if (lane === 'out') c.outOrders += carried(r).length
    c.waitOrders += toCollect(r).length
    c.late += carried(r).filter(o => isLate(o, now)).length
  }
  c.late += couriers.filter(o => isLate(o, now)).length
  return c
}

// lines is what follows a rider's name in their lane (§3.4, §4)
export function lines(r: QueuedRider, now: number, rotaKept: boolean, tz?: string): Line[] {
  const lane = r.lane ?? (r.on_duty ? 'free' : 'off')
  const out: Line[] = []
  const held = (r.orders ?? []).length
  // went off duty with orders still on their hands: the server lets them (§3.3)
  if ((lane === 'out' || lane === 'wait') && !r.on_duty) out.push({ k: 'gone', v: { n: held }, bad: true })
  if (lane === 'out') {
    const n = carried(r).length
    if (r.state === 'elsewhere' && !n && !r.trip) out.push({ k: 'elsewhere', v: { store: r.elsewhere ?? '' }, mute: true })
    else if (r.trip === 'loading') out.push({ k: 'loading', v: { n } })
    else if (r.trip === 'returning') out.push({ k: 'returning' })
    else if (r.left_at) out.push({ k: 'on_way', v: { n, m: mins(r.left_at, now) } })
    else out.push({ k: 'carrying', v: { n } })
    if (r.back_at && r.trip !== 'loading') out.push({ k: 'back_at', v: { time: hhmm(r.back_at, tz) } })
    return out
  }
  if (lane === 'wait') {
    if (r.on_duty) out.push(where(r, now))
    const first = firstGiven(r)
    if (first !== Infinity) out.push({ k: 'given', v: { m: mins(new Date(first).toISOString(), now) } })
    if (toCollect(r).some(o => !o.seen_at && o.assigned_at && now - ms(o.assigned_at) > 120000)) out.push({ k: 'unseen', bad: true })
    return out
  }
  if (lane === 'free') {
    out.push(where(r, now))
    if (r.since) out.push({ k: 'waited', v: { n: mins(r.since, now) }, mute: r.state === 'lost' })
    return out
  }
  // off duty (§4)
  if (r.leave) {
    if (r.leave.unit === 'day') return [{ k: 'leave_day', v: { day: r.leave.last_day } }]
    return [{ k: 'leave_until', v: { time: hhmm(r.leave.ends_at, tz) } }]
  }
  const s = r.shift
  if (s) {
    const a = ms(s.starts_at), b = ms(s.ends_at)
    if (now < a) return [s.label ? { k: 'shift_at_l', v: { label: s.label, time: hhmm(s.starts_at, tz) } } : { k: 'shift_at', v: { time: hhmm(s.starts_at, tz) } }]
    if (now < b && s.went_off_at) return [{ k: 'went_off', v: { time: hhmm(s.went_off_at, tz), b: hhmm(s.ends_at, tz) } }]
    if (now < b) return [{ k: 'late', v: { time: hhmm(s.starts_at, tz), n: Math.max(1, mins(s.starts_at, now)) }, bad: true }]
    return [{ k: 'shift_done', v: { a: hhmm(s.starts_at, tz), b: hhmm(s.ends_at, tz) } }]
  }
  return rotaKept ? [{ k: 'no_shift' }] : []
}

// where an on-duty rider is: at the store, away from it, or no position for a while
function where(r: QueuedRider, now: number): Line {
  if (r.state === 'lost') return r.located_at ? { k: 'lost', v: { n: mins(r.located_at, now) }, mute: true } : { k: 'no_pos', mute: true }
  if (r.state === 'away') return { k: 'away', v: { d: km(r.distance_m) } }
  if (r.contact === 'none') return { k: 'no_pos', mute: true }
  return { k: 'at_store' }
}

// a colour for a rider's round mark, the same for the same person
const HUES = ['#2a78d6', '#c2255c', '#7c3aed', '#0f766e', '#b45309', '#db2777', '#4b5563', '#0891b2', '#65a30d', '#9333ea', '#0d9488', '#a16207']
export const riderColor = (id: number) => HUES[Math.abs(id) % HUES.length]
