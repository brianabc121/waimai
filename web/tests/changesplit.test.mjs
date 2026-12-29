// Run with: node --test tests/changesplit.test.mjs
// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.2, LQ14): the
// page's split of the change of a note, with the examples of the design and
// of TestPricingCheckChange worked out by hand (not copied from the program).
import test from 'node:test'
import assert from 'node:assert/strict'
import { changeChoices, changePlan, changeSplit, doorPlans, notesUpTo, planAtDoor, storesMore, wayOut } from '../src/changeSplit.ts'

// notes in cents: the Philippines ₱50–₱1,000 (₱20 is a coin now), the US $1–$100,
// Singapore S$2–S$1,000 (no S$1 note), Malaysia RM1–RM100, Japan ¥1,000–¥10,000
const PH = [5000, 10000, 20000, 50000, 100000]
const US = [100, 200, 500, 1000, 2000, 5000, 10000]
const SG = [200, 500, 1000, 5000, 10000, 100000]
const MY = [100, 500, 1000, 2000, 5000, 10000]
const JP = [100000, 500000, 1000000]
const rule = (notes, over = {}) => ({ allowed: true, max: 99900, notes, cash_unit: 100, cash_mode: 'down', ...over })

test('the most the notes make', () => {
  assert.equal(notesUpTo(57000, PH), 55000) // ₱570 → 500 + 50
  assert.equal(notesUpTo(13700, PH), 10000) // ₱137 → 100
  assert.equal(notesUpTo(7000, PH), 5000) // ₱70 → 50
  assert.equal(notesUpTo(60900, PH), 60000) // ₱609 → 500 + 100
  assert.equal(notesUpTo(19000, PH), 15000) // ₱190 → 100 + 50
  assert.equal(notesUpTo(192000, PH), 190000) // ₱1,920 → 1,000 + 500 + 200 + 200
  assert.equal(notesUpTo(4900, PH), 0) // ₱49: under the smallest note
  assert.equal(notesUpTo(735, US), 700) // $7.35 → 5 + 2
  assert.equal(notesUpTo(330, SG), 200) // S$3.30 → 2
  assert.equal(notesUpTo(300, SG), 200) // S$3.00: no S$1 note, S$2
  assert.equal(notesUpTo(730, SG), 700) // S$7.30 → 5 + 2
  assert.equal(notesUpTo(345, MY), 300) // RM3.45 → 1 + 1 + 1
  assert.equal(notesUpTo(62000, JP), 0) // ¥620: all coins
  assert.equal(notesUpTo(0, PH), 0)
  assert.equal(notesUpTo(57000, []), 0)
  // the same hand samples as the server's TestPricingCheckChange: a note typed with zeros too many
  // (review bea0966 B01…B08-2: the page asked for a table of less than nothing, or left change over)
  assert.equal(notesUpTo(60_000_000, [3, 50_000_000]), 60_000_000)
  assert.equal(notesUpTo(60_000_001, [3, 50_000_000]), 60_000_000)
  assert.equal(notesUpTo(50_000_002, [3, 50_000_000]), 50_000_001)
  assert.equal(notesUpTo(50_000_005, [7, 50_000_000]), 50_000_000)
  assert.equal(notesUpTo(9_000_010, [2_000_003, 5_000_002]), 9_000_008) // 5,000,002 + 2 × 2,000,003
  assert.equal(notesUpTo(4_000_002, [2_000_001, 3_000_001]), 4_000_002) // 2 × 2,000,001
  assert.equal(notesUpTo(7_000_005, [2_000_001, 3_000_001]), 7_000_003) // 2 × 2,000,001 + 3,000,001
})

test('the three ways', () => {
  assert.deepEqual(changeSplit(57000, 'cash', PH), { back: 57000, store: 0 })
  assert.deepEqual(changeSplit(57000, 'credit', PH), { back: 0, store: 57000 })
  assert.deepEqual(changeSplit(57000, 'notes', PH), { back: 55000, store: 2000 })
  assert.deepEqual(changeSplit(62000, 'notes', JP), { back: 0, store: 62000 })
  assert.deepEqual(changeSplit(0, 'credit', PH), { back: 0, store: 0 })
  assert.deepEqual(changeSplit(57000, 'gold', PH), { back: 57000, store: 0 }) // any other way is cash
})

test('the rule: the most of an order, the room left, off', () => {
  // ₱430 paid with ₱1,000: ₱570, under ₱999
  assert.deepEqual(changePlan(rule(PH), 'credit', 57000), { back: 0, store: 57000 })
  // ₱430 paid with ₱2,000: ₱1,570 is more than one order stores; the notes back leaves ₱20
  assert.deepEqual(changePlan(rule(PH), 'credit', 157000), { back: 157000, store: 0, err: 'CHANGE_TOO_BIG', max: 99900 })
  assert.deepEqual(changePlan(rule(PH), 'notes', 157000), { back: 155000, store: 2000 })
  // the customer may hold ₱300 more
  assert.deepEqual(changePlan(rule(PH, { room: 30000 }), 'credit', 57000), { back: 57000, store: 0, err: 'STORED_CAP', room: 30000 })
  assert.deepEqual(changePlan(rule(PH, { room: 30000 }), 'notes', 57000), { back: 55000, store: 2000 })
  assert.deepEqual(changePlan(rule(PH, { room: 57000 }), 'credit', 57000), { back: 0, store: 57000 })
  // not here
  assert.deepEqual(changePlan({ ...rule(PH), allowed: false, why: 'store' }, 'credit', 57000), { back: 57000, store: 0, err: 'CHANGE_OFF', why: 'store' })
  assert.deepEqual(changePlan(null, 'notes', 57000), { back: 57000, store: 0, err: 'CHANGE_OFF', why: 'country' })
  // the country turned "the notes back" off
  assert.deepEqual(changePlan(rule([]), 'notes', 57000), { back: 57000, store: 0, err: 'CHANGE_OFF', why: 'notes' })
  // cash is never refused
  assert.deepEqual(changePlan(null, 'cash', 57000), { back: 57000, store: 0 })
})

test('at the door: what was really handed over', () => {
  const r = rule(PH)
  // said ₱1,000, chose to store it all, and handed over ₱1,000: ₱570 stored
  assert.deepEqual(planAtDoor(100000, 43000, 'credit', '', r), { kept: 43000, change: 57000, to: 'credit', back: 0, store: 57000 })
  // said ₱1,000 and handed over ₱500: ₱70 stored
  assert.deepEqual(planAtDoor(50000, 43000, 'credit', '', r), { kept: 43000, change: 7000, to: 'credit', back: 0, store: 7000 })
  // exactly ₱430: nothing either way
  assert.deepEqual(planAtDoor(43000, 43000, 'credit', '', r), { kept: 43000, change: 0, to: 'credit', back: 0, store: 0 })
  // ₱400: ₱30 short, nothing stored
  assert.deepEqual(planAtDoor(40000, 43000, 'credit', '', r), { kept: 40000, change: 0, to: 'credit', back: 0, store: 0 })
  // ₱500 and wants the ₱70 in cash after all
  assert.deepEqual(planAtDoor(50000, 43000, 'credit', 'cash', r), { kept: 43000, change: 7000, to: 'cash', back: 7000, store: 0 })
  // ₱500, the notes back: ₱50 back, ₱20 stored
  assert.deepEqual(planAtDoor(50000, 43000, 'credit', 'notes', r), { kept: 43000, change: 7000, to: 'notes', back: 5000, store: 2000 })
  // chose the notes back with ₱1,000: ₱550 back, ₱20 stored
  assert.deepEqual(planAtDoor(100000, 43000, 'notes', '', r), { kept: 43000, change: 57000, to: 'notes', back: 55000, store: 2000 })
  // chose cash (or nothing): the door does not store without the customer's word
  assert.deepEqual(planAtDoor(100000, 43000, 'cash', 'credit', r), { kept: 43000, change: 57000, to: 'credit', back: 57000, store: 0, err: 'CHANGE_NOT_ASKED' })
  assert.deepEqual(planAtDoor(100000, 43000, undefined, 'notes', r), { kept: 43000, change: 57000, to: 'notes', back: 57000, store: 0, err: 'CHANGE_NOT_ASKED' })
  assert.deepEqual(planAtDoor(100000, 43000, 'notes', 'credit', r), { kept: 43000, change: 57000, to: 'credit', back: 57000, store: 0, err: 'CHANGE_NOT_ASKED' })
  // a ₱2,000 note at the door: ₱1,570 cannot all be stored
  assert.deepEqual(planAtDoor(200000, 43000, 'credit', '', r), { kept: 43000, change: 157000, to: 'credit', back: 157000, store: 0, err: 'CHANGE_TOO_BIG', max: 99900 })
  assert.equal(storesMore('credit', 'notes'), true)
  assert.equal(storesMore('notes', 'credit'), false)
  assert.equal(storesMore('cash', 'cash'), false)
})

test('more than the customer chose, on their yes at the door', () => {
  // the rule for a new choice at the door; the order's customer chose cash, so the order came with no rule of its own
  const door = rule(PH)
  // ₱430 with ₱1,000, chose cash, says at the door "keep it": ₱570 stored, on their yes
  assert.deepEqual(planAtDoor(100000, 43000, 'cash', 'credit', undefined, true, door),
    { kept: 43000, change: 57000, to: 'credit', agreed: true, back: 0, store: 57000 })
  // the notes back on a yes: ₱550 back, ₱20 stored
  assert.deepEqual(planAtDoor(100000, 43000, undefined, 'notes', undefined, true, door),
    { kept: 43000, change: 57000, to: 'notes', agreed: true, back: 55000, store: 2000 })
  // chose the notes back, says "keep all of it": ₱570 stored
  assert.deepEqual(planAtDoor(100000, 43000, 'notes', 'credit', rule(PH), true, door),
    { kept: 43000, change: 57000, to: 'credit', agreed: true, back: 0, store: 57000 })
  // exactly ₱430: no change, nothing rests on the yes
  assert.deepEqual(planAtDoor(43000, 43000, 'cash', 'credit', undefined, true, door),
    { kept: 43000, change: 0, to: 'credit', agreed: false, back: 0, store: 0 })
  // a way that stores no more than chosen is not a yes: the rule the customer chose by
  assert.deepEqual(planAtDoor(50000, 43000, 'credit', 'notes', rule(PH), true, door),
    { kept: 43000, change: 7000, to: 'notes', back: 5000, store: 2000 })
  // the store turned its switch off: no new choice, at the door either
  assert.deepEqual(planAtDoor(100000, 43000, 'cash', 'credit', undefined, true, { ...door, allowed: false, why: 'store' }),
    { kept: 43000, change: 57000, to: 'credit', agreed: true, back: 57000, store: 0, err: 'CHANGE_OFF', why: 'store' })
  // no rule at all (the customer has no whole number to keep a balance under)
  assert.deepEqual(planAtDoor(100000, 43000, 'cash', 'credit', undefined, true, undefined),
    { kept: 43000, change: 57000, to: 'credit', agreed: true, back: 57000, store: 0, err: 'CHANGE_OFF', why: 'country' })
  // a ₱2,000 note: ₱1,570 is more than one order stores
  assert.deepEqual(planAtDoor(200000, 43000, 'cash', 'credit', undefined, true, door),
    { kept: 43000, change: 157000, to: 'credit', agreed: true, back: 157000, store: 0, err: 'CHANGE_TOO_BIG', max: 99900 })
  // the customer has room for ₱300 more: the door's rule has it as the most
  assert.deepEqual(planAtDoor(100000, 43000, 'cash', 'credit', undefined, true, rule(PH, { max: 30000 })),
    { kept: 43000, change: 57000, to: 'credit', agreed: true, back: 57000, store: 0, err: 'CHANGE_TOO_BIG', max: 30000 })
})

test('what the checkout page offers', () => {
  // ₱570: all three
  assert.deepEqual(changeChoices(57000, rule(PH)), [
    { to: 'cash', back: 57000, store: 0 }, { to: 'credit', back: 0, store: 57000 }, { to: 'notes', back: 55000, store: 2000 }])
  // ₱500 of change is all notes: "the notes back" is the same as cash
  assert.deepEqual(changeChoices(50000, rule(PH)).map(c => c.to), ['cash', 'credit'])
  // ₱20 of change has no note in it: the same as storing it all
  assert.deepEqual(changeChoices(2000, rule(PH)).map(c => c.to), ['cash', 'credit'])
  // ¥620 in Japan: coins only
  assert.deepEqual(changeChoices(62000, rule(JP, { max: 999900 })).map(c => c.to), ['cash', 'credit'])
  // over the most of one order: storing it all is shown, greyed with why
  assert.deepEqual(changeChoices(157000, rule(PH))[1], { to: 'credit', back: 157000, store: 0, err: 'CHANGE_TOO_BIG', max: 99900 })
  // nothing to choose
  assert.deepEqual(changeChoices(0, rule(PH)), [])
  assert.deepEqual(changeChoices(57000, { ...rule(PH), allowed: false, why: 'store' }), [])
  assert.deepEqual(changeChoices(57000, null), [])
})

test('the switch turned off after the way was chosen: that way and less, nothing more', () => {
  // review d70f746 B35…-9: up_to is the way the order keeps
  const kept = up_to => rule(PH, { allowed: false, why: 'store', up_to })
  assert.deepEqual(changePlan(kept('credit'), 'credit', 7000), { back: 0, store: 7000 })
  assert.deepEqual(changePlan(kept('credit'), 'notes', 57000), { back: 55000, store: 2000 })
  assert.deepEqual(changePlan(kept('notes'), 'notes', 57000), { back: 55000, store: 2000 })
  assert.deepEqual(changePlan(kept('notes'), 'credit', 57000), { back: 57000, store: 0, err: 'CHANGE_OFF', why: 'store' })
  assert.deepEqual(changeChoices(57000, kept('credit')).map(c => c.to), ['cash', 'credit', 'notes'])
  assert.deepEqual(changeChoices(57000, kept('notes')).map(c => c.to), ['cash', 'notes'])
})

test('two orders of one customer on a rider\'s sheet share what the customer may still hold', () => {
  // review d70f746 F14-2: ₱800 more may be held; each order is ₱430 paid with ₱1,000, ₱570 of change stored.
  // One by one both fit; together 1,140 is over: the first goes in, the second is given back in cash
  const ann = { who: '+639170000001', given: 100000, due: 43000, chosen: 'credit', rule: rule(PH, { room: 80000 }) }
  const [a, b, c] = doorPlans([ann, ann, { ...ann, who: '+639170000002' }])
  assert.equal(a.store, 57000)
  assert.equal(a.err, undefined)
  assert.deepEqual([b.store, b.back, b.err, b.room], [0, 57000, 'STORED_CAP', 23000]) // 800 − 570 = 230 left
  assert.equal(c.store, 57000) // another customer's own room
  // ₱100 stored of the first leaves ₱700, and the second's ₱570 fits
  const small = { ...ann, given: 50000, due: 40000 }
  assert.deepEqual(doorPlans([small, ann]).map(p => p.store), [10000, 57000])
  // no most: every one goes in
  assert.deepEqual(doorPlans([ann, ann].map(o => ({ ...o, rule: rule(PH) }))).map(p => p.store), [57000, 57000])
})

test('a way that cannot be done now is said with what it would come to (review d70f746 F18-17)', () => {
  // ₱570 of change, room for ₱10 more: both ways that store are refused
  const r = rule(PH, { room: 1000 })
  const ways = changeChoices(57000, r)
  assert.deepEqual(ways.map(c => [c.to, c.err]), [['cash', undefined], ['credit', 'STORED_CAP'], ['notes', 'STORED_CAP']])
  // keep it all is ₱570; by notes it is ₱550 back and ₱20 kept
  assert.deepEqual(wayOut('credit', 57000, r), { back: 0, store: 57000 })
  assert.deepEqual(wayOut('notes', 57000, r), { back: 55000, store: 2000 })
  assert.deepEqual(wayOut('cash', 57000, r), { back: 57000, store: 0 })
})
