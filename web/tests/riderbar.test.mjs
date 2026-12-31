// The rider bar on the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md): how each lane is lined up, what follows a
// rider's name, and the tags on their orders. Now is 18:26 Manila time on 2026-12-18 (10:26 UTC).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { chipOf, counts, couriersComing, couriersOut, km, lanes, lines } from '../src/riderBar.ts'

const now = Date.parse('2026-12-18T10:26:00Z')
const tz = 'Asia/Manila'
const at = (m) => new Date(now + m * 60000).toISOString() // m minutes from now
const order = (id, status, more = {}) => ({ id, public_no: 'MAK00000' + id, day_seq: id, seq_today: true, brand_color: '#c7402d',
  zone_name: 'CBD', address_line: 'Ayala Ave', customer_name: 'Ann', status, repacking: false,
  assigned_at: at(-20), seen_at: at(-19), picked_up_at: status === 'assigned' ? null : at(-15), arrived_at: null, promise: at(10), ...more })
const rider = (id, name, more = {}) => ({ id, username: 'r' + id, display_name: name, phone: '', role: 'rider', active: true, posts: [],
  open_tasks: 0, active_deliveries: 0, on_duty: true, lat: null, lng: null, accuracy: null, battery: null, located_at: at(-1), contact: 'ok',
  distance_m: 20, state: 'in', since: null, left_at: null, back_at: null, carrying: 0, waiting: 0, next: false, cash_held: 0, cash_taken: 0,
  float: 0, float_back: 0, float_short: 0, orders: [], trip: '', shift: null, leave: null, ...more })

test('tags: at the door, late, packed, back in the kitchen', () => {
  assert.deepEqual(chipOf(order(18, 'arrived', { arrived_at: at(-1), promise: at(-3) }), now).tag, 'door')
  const late = chipOf(order(20, 'picked_up', { promise: at(-4) }), now)
  assert.equal(late.tag, 'late'); assert.equal(late.n, 4)
  assert.equal(chipOf(order(19, 'picked_up'), now).tag, '')
  assert.equal(chipOf(order(24, 'assigned'), now).tag, 'packed')
  assert.equal(chipOf(order(27, 'assigned', { repacking: true }), now).tag, 'repack')
  // a courier's order past its promise is late too
  assert.equal(chipOf(order(23, 'courier', { promise: at(-1) }), now).tag, 'late')
})

test('on the road: who set out first comes first, one on another store last', () => {
  const jun = rider(1, 'Jun', { lane: 'out', state: 'out', left_at: at(-14), back_at: at(15), trip: 'out',
    orders: [order(18, 'arrived', { arrived_at: at(-1) }), order(19, 'picked_up'), order(20, 'picked_up', { promise: at(-4) })] })
  const mark = rider(2, 'Mark', { lane: 'out', state: 'out', left_at: at(-6), back_at: at(26), trip: 'out', orders: [order(21, 'picked_up'), order(22, 'picked_up')] })
  const away = rider(3, 'Nico', { lane: 'out', state: 'elsewhere', elsewhere: 'BGC 分店' })
  const by = lanes([away, mark, jun], now)
  assert.deepEqual(by.out.map(r => r.display_name), ['Jun', 'Mark', 'Nico'])
  assert.deepEqual(lines(jun, now, true, tz), [{ k: 'on_way', v: { n: 3, m: 14 } }, { k: 'back_at', v: { time: '18:41' } }])
  assert.deepEqual(lines(away, now, true, tz), [{ k: 'elsewhere', v: { store: 'BGC 分店' }, mute: true }])
  const c = counts([jun, mark, away], [order(23, 'courier')], now)
  assert.equal(c.out, 3); assert.equal(c.outOrders, 5); assert.equal(c.late, 1); assert.equal(c.couriers, 1)
})

// docs/COURIER_PICKUP_DESIGN.md §5.1: a courier written down and not here yet goes in "to collect", how long since it
// was called on its tag; not late (it has not left), not counted with the couriers on the road
test('a courier coming for the bag', () => {
  const coming = order(25, 'courier_booked', { courier: 'Lalamove', courier_rider: 'Rico', assigned_at: at(-9), picked_up_at: null, promise: at(-2) })
  const x = chipOf(coming, now)
  assert.equal(x.tag, 'coming'); assert.equal(x.n, 9)
  const c = counts([], [order(23, 'courier'), coming], now)
  assert.equal(c.couriers, 1); assert.equal(c.late, 0)
  assert.deepEqual(couriersOut([order(23, 'courier'), coming]).map(o => o.id), [23])
  assert.deepEqual(couriersComing([order(23, 'courier'), coming]).map(o => o.id), [25])
})

test('collecting, on the way back, off duty with an order', () => {
  assert.deepEqual(lines(rider(4, 'Joy', { lane: 'out', trip: 'loading', orders: [order(30, 'picked_up'), order(31, 'picked_up')] }), now, true, tz),
    [{ k: 'loading', v: { n: 2 } }])
  assert.deepEqual(lines(rider(5, 'Leo', { lane: 'out', trip: 'returning', back_at: at(5) }), now, true, tz),
    [{ k: 'returning' }, { k: 'back_at', v: { time: '18:31' } }])
  assert.deepEqual(lines(rider(6, 'Ben', { lane: 'wait', on_duty: false, state: 'off', orders: [order(32, 'assigned')] }), now, true, tz),
    [{ k: 'gone', v: { n: 1 }, bad: true }, { k: 'given', v: { m: 20 } }])
})

test('waiting: given first comes first; not seen after two minutes is flagged', () => {
  const arnel = rider(7, 'Arnel', { lane: 'wait', orders: [order(24, 'assigned', { assigned_at: at(-3), seen_at: null })] })
  const kim = rider(8, 'Kim', { lane: 'wait', state: 'away', distance_m: 1240, orders: [order(25, 'assigned', { assigned_at: at(-1), seen_at: null })] })
  assert.deepEqual(lanes([kim, arnel], now).wait.map(r => r.display_name), ['Arnel', 'Kim'])
  assert.deepEqual(lines(arnel, now, true, tz), [{ k: 'at_store' }, { k: 'given', v: { m: 3 } }, { k: 'unseen', bad: true }])
  assert.deepEqual(lines(kim, now, true, tz), [{ k: 'away', v: { d: '1.2 km' } }, { k: 'given', v: { m: 1 } }])
})

test('free: the queue as the server sent it', () => {
  const a = rider(9, 'Rommel', { lane: 'free', next: true, since: at(-14) })
  const b = rider(10, 'Ben', { lane: 'free', state: 'lost', located_at: at(-4), since: at(-31) })
  assert.deepEqual(lanes([a, b], now).free.map(r => r.display_name), ['Rommel', 'Ben'])
  assert.deepEqual(lines(a, now, true, tz), [{ k: 'at_store' }, { k: 'waited', v: { n: 14 }, mute: false }])
  assert.deepEqual(lines(b, now, true, tz), [{ k: 'lost', v: { n: 4 }, mute: true }, { k: 'waited', v: { n: 31 }, mute: true }])
})

test('off duty: late first, then by the shift, leave, none', () => {
  const shift = (a, b, label = '') => ({ starts_at: at(a), ends_at: at(b), label })
  const mia = rider(11, 'Mia', { lane: 'off', on_duty: false, state: 'off', shift: shift(-26, 240) })
  const paolo = rider(12, 'Paolo', { lane: 'off', on_duty: false, state: 'off', shift: shift(34, 300, '晚班') })
  const done = rider(13, 'Dan', { lane: 'off', on_duty: false, state: 'off', shift: shift(-500, -260) })
  const kim = rider(14, 'Kim', { lane: 'off', on_duty: false, state: 'off', leave: { ends_at: at(3000), last_day: '2026-12-20', unit: 'day' } })
  const none = rider(15, 'Ana', { lane: 'off', on_duty: false, state: 'off' })
  assert.deepEqual(lanes([none, kim, done, paolo, mia], now).off.map(r => r.display_name), ['Mia', 'Paolo', 'Dan', 'Kim', 'Ana'])
  assert.deepEqual(lines(mia, now, true, tz), [{ k: 'late', v: { time: '18:00', n: 26 }, bad: true }])
  assert.deepEqual(lines(paolo, now, true, tz), [{ k: 'shift_at_l', v: { label: '晚班', time: '19:00' } }])
  assert.deepEqual(lines(done, now, true, tz), [{ k: 'shift_done', v: { a: '10:06', b: '14:06' } }])
  assert.deepEqual(lines(kim, now, true, tz), [{ k: 'leave_day', v: { day: '2026-12-20' } }])
  assert.deepEqual(lines(none, now, true, tz), [{ k: 'no_shift' }])
  // a store without a rota this week: the name alone
  assert.deepEqual(lines(none, now, false, tz), [])
})

// review R11 F17-15: a rider who was on in the shift and went off part way through (a rest) is not "late" for it
test('off duty part way through the shift: not late, after the late ones', () => {
  const off = { lane: 'off', on_duty: false, state: 'off' }
  const mia = rider(11, 'Mia', { ...off, shift: { starts_at: at(-26), ends_at: at(240), label: '' } })
  // 14:00–22:00 by the rota, on from 14:00, off at 18:00
  const rest = rider(16, 'Rest', { ...off, shift: { starts_at: at(-266), ends_at: at(214), label: '', went_off_at: at(-26) } })
  const paolo = rider(12, 'Paolo', { ...off, shift: { starts_at: at(34), ends_at: at(300), label: '' } })
  assert.deepEqual(lines(rest, now, true, tz), [{ k: 'went_off', v: { time: '18:00', b: '22:00' } }])
  assert.deepEqual(lanes([paolo, rest, mia], now).off.map(r => r.display_name), ['Mia', 'Rest', 'Paolo'])
  // never on in it: late since 14:00
  const never = rider(17, 'Never', { ...off, shift: { starts_at: at(-266), ends_at: at(214), label: '', went_off_at: null } })
  assert.deepEqual(lines(never, now, true, tz), [{ k: 'late', v: { time: '14:00', n: 266 }, bad: true }])
})

// review R11 F17-18: rounded first, so just under a kilometre is not "1000 m"
test('a distance in words', () => {
  assert.equal(km(null), '')
  assert.equal(km(20), '20 m')
  assert.equal(km(994), '990 m')
  assert.equal(km(995), '1.0 km')
  assert.equal(km(996), '1.0 km')
  assert.equal(km(1000), '1.0 km')
  assert.equal(km(1240), '1.2 km')
})
